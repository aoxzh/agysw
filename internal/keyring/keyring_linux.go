//go:build linux

package keyring

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LinuxBackend accesses Secret Service (GNOME Keyring / KWallet) via `secret-tool`
// using the exact attributes written by zalando/go-keyring (service, username),
// and falls back transparently to 0600 local files on headless systems.
type LinuxBackend struct {
	VaultDir string
}

// NewDefaultBackend creates the OS-native credential backend for Linux.
func NewDefaultBackend(vaultDir string) Backend {
	return &LinuxBackend{VaultDir: vaultDir}
}

func (b *LinuxBackend) DisplayName() string {
	if secretToolAvailable() {
		return "Linux Secret Service (gemini / antigravity)"
	}
	return "Local 0600 token file (headless Linux)"
}

func (b *LinuxBackend) BackupExtension() string {
	return ".json"
}

func (b *LinuxBackend) vaultFile(accountID string) string {
	return filepath.Join(b.VaultDir, accountID+".json")
}

func (b *LinuxBackend) ReadLive() ([]byte, time.Time, error) {
	if !secretToolAvailable() {
		return nil, time.Time{}, ErrNotFound
	}
	blob, err := linuxSecretLookup(LiveService, LiveAccount)
	if err != nil {
		return nil, time.Time{}, err
	}
	return blob, time.Time{}, nil
}

func (b *LinuxBackend) WriteLive(blob []byte) error {
	if !secretToolAvailable() {
		return ErrNotFound
	}
	label := fmt.Sprintf("Password for '%s' on '%s'", LiveAccount, LiveService)
	return linuxSecretStore(label, LiveService, LiveAccount, blob)
}

func (b *LinuxBackend) DeleteLive() error {
	if !secretToolAvailable() {
		return nil
	}
	return linuxSecretClear(LiveService, LiveAccount)
}

func (b *LinuxBackend) ReadVault(accountID string) ([]byte, error) {
	if secretToolAvailable() {
		if blob, err := linuxSecretLookup(VaultService, accountID); err == nil {
			return blob, nil
		}
	}
	data, err := os.ReadFile(b.vaultFile(accountID))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

func (b *LinuxBackend) WriteVault(accountID string, blob []byte) error {
	if secretToolAvailable() {
		label := fmt.Sprintf("agysw saved account %s", accountID)
		if err := linuxSecretStore(label, VaultService, accountID, blob); err == nil {
			_ = os.Remove(b.vaultFile(accountID))
			return nil
		}
	}
	if err := os.MkdirAll(b.VaultDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(b.vaultFile(accountID), blob, 0o600)
}

func (b *LinuxBackend) DeleteVault(accountID string) error {
	if secretToolAvailable() {
		_ = linuxSecretClear(VaultService, accountID)
	}
	err := os.Remove(b.vaultFile(accountID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (b *LinuxBackend) ProtectBackup(plain []byte) ([]byte, error) {
	return append([]byte(nil), plain...), nil
}

func secretToolAvailable() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return false
	}
	_, err := exec.LookPath("secret-tool")
	return err == nil
}

func linuxSecretLookup(service, username string) ([]byte, error) {
	cmd := exec.Command("secret-tool", "lookup", "service", service, "username", username)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.TrimSpace(stderr.String()) == "" {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("secret-tool lookup: %s", strings.TrimSpace(stderr.String()))
	}
	if stdout.Len() == 0 {
		return nil, ErrNotFound
	}
	return stdout.Bytes(), nil
}

func linuxSecretStore(label, service, username string, secret []byte) error {
	cmd := exec.Command("secret-tool", "store", "--label="+label, "service", service, "username", username)
	cmd.Stdin = bytes.NewReader(secret)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("secret-tool store: %s (%w)", strings.TrimSpace(stderr.String()), err)
	}
	return nil
}

func linuxSecretClear(service, username string) error {
	cmd := exec.Command("secret-tool", "clear", "service", service, "username", username)
	_ = cmd.Run()
	return nil
}
