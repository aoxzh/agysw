//go:build linux

package keyring

import (
	"bytes"
	"encoding/hex"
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
		return "Linux Secret Service (gemini / antigravity-unified, antigravity)"
	}
	return "Local 0600 token file (headless Linux)"
}

func (b *LinuxBackend) SlotDisplayName(slot LiveSlot) string {
	if secretToolAvailable() {
		return fmt.Sprintf("Linux Secret Service (%s / %s)", LiveService, AccountForSlot(slot))
	}
	return fmt.Sprintf("Local 0600 token file (%s, headless Linux)", slot)
}

func (b *LinuxBackend) BackupExtension() string {
	return ".enc"
}

func (b *LinuxBackend) vaultFile(accountID string) string {
	return filepath.Join(b.VaultDir, accountID+".json")
}

func (b *LinuxBackend) ReadLiveSlot(slot LiveSlot) ([]byte, time.Time, error) {
	if !secretToolAvailable() {
		return nil, time.Time{}, ErrNotFound
	}
	blob, err := linuxSecretLookup(LiveService, AccountForSlot(slot))
	if err != nil {
		return nil, time.Time{}, err
	}
	return blob, time.Time{}, nil
}

func (b *LinuxBackend) WriteLiveSlot(slot LiveSlot, blob []byte) error {
	if !secretToolAvailable() {
		return ErrNotFound
	}
	acct := AccountForSlot(slot)
	label := fmt.Sprintf("Password for '%s' on '%s'", acct, LiveService)
	return linuxSecretStore(label, LiveService, acct, blob)
}

func (b *LinuxBackend) DeleteLiveSlot(slot LiveSlot) error {
	if !secretToolAvailable() {
		return nil
	}
	return linuxSecretClear(LiveService, AccountForSlot(slot))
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

func (b *LinuxBackend) backupKeyFile() string {
	return filepath.Join(b.VaultDir, ".backup.key")
}

func (b *LinuxBackend) getOrCreateBackupKey() ([]byte, error) {
	if secretToolAvailable() {
		raw, err := linuxSecretLookup(VaultService, backupKeyAccount)
		if err == nil {
			if key, dErr := hex.DecodeString(strings.TrimSpace(string(raw))); dErr == nil && len(key) == backupKeySize {
				return key, nil
			}
		}
		if err == nil || errors.Is(err, ErrNotFound) {
			key, gErr := GenerateBackupKey()
			if gErr != nil {
				return nil, gErr
			}
			hexKey := []byte(hex.EncodeToString(key))
			if sErr := linuxSecretStore("agysw backup encryption key", VaultService, backupKeyAccount, hexKey); sErr == nil {
				return key, nil
			}
		}
	}

	// Headless Linux fallback: keep a random 256-bit key in a 0600 file inside VaultDir.
	keyPath := b.backupKeyFile()
	if raw, err := os.ReadFile(keyPath); err == nil {
		if key, dErr := hex.DecodeString(strings.TrimSpace(string(raw))); dErr == nil && len(key) == backupKeySize {
			return key, nil
		}
	}
	key, err := GenerateBackupKey()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(b.VaultDir, 0o700); err != nil {
		return nil, fmt.Errorf("create vault dir for backup key: %w", err)
	}
	if err := os.WriteFile(keyPath, []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("write headless backup key: %w", err)
	}
	return key, nil
}

func (b *LinuxBackend) ProtectBackup(plain []byte) ([]byte, error) {
	key, err := b.getOrCreateBackupKey()
	if err != nil {
		return nil, err
	}
	return EncryptBackupAESGCM(key, plain)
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
