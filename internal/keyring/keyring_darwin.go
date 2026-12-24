//go:build darwin

package keyring

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	securityBin           = "/usr/bin/security"
	goKeyringBase64Prefix = "go-keyring-base64:"
	goKeyringHexPrefix    = "go-keyring-encoded:"
)

// DarwinBackend uses /usr/bin/security (matching agy's zalando/go-keyring) so neither
// side ever triggers a macOS Keychain ACL prompt.
type DarwinBackend struct {
	VaultDir string
}

// NewDefaultBackend creates the OS-native credential backend for macOS.
func NewDefaultBackend(vaultDir string) Backend {
	return &DarwinBackend{VaultDir: vaultDir}
}

func (b *DarwinBackend) DisplayName() string {
	return "macOS Keychain (gemini / antigravity-unified, antigravity)"
}

func (b *DarwinBackend) SlotDisplayName(slot LiveSlot) string {
	return fmt.Sprintf("macOS Keychain (%s / %s)", LiveService, AccountForSlot(slot))
}

func (b *DarwinBackend) BackupExtension() string {
	return ".enc"
}

func (b *DarwinBackend) ReadLiveSlot(slot LiveSlot) ([]byte, time.Time, error) {
	acct := AccountForSlot(slot)
	blob, err := macGet(LiveService, acct)
	if err != nil {
		return nil, time.Time{}, err
	}
	return blob, macModTime(LiveService, acct), nil
}

func (b *DarwinBackend) WriteLiveSlot(slot LiveSlot, blob []byte) error {
	return macSet(LiveService, AccountForSlot(slot), blob)
}

func (b *DarwinBackend) DeleteLiveSlot(slot LiveSlot) error {
	return macDelete(LiveService, AccountForSlot(slot))
}

func (b *DarwinBackend) ReadVault(accountID string) ([]byte, error) {
	return macGet(VaultService, accountID)
}

func (b *DarwinBackend) WriteVault(accountID string, blob []byte) error {
	return macSet(VaultService, accountID, blob)
}

func (b *DarwinBackend) DeleteVault(accountID string) error {
	return macDelete(VaultService, accountID)
}

func (b *DarwinBackend) getOrCreateBackupKey() ([]byte, error) {
	key, err := macGet(VaultService, backupKeyAccount)
	if err == nil && len(key) == backupKeySize {
		return key, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("read backup key from macOS Keychain: %w", err)
	}
	key, err = GenerateBackupKey()
	if err != nil {
		return nil, err
	}
	if err := macSet(VaultService, backupKeyAccount, key); err != nil {
		return nil, fmt.Errorf("store backup key in macOS Keychain: %w", err)
	}
	return key, nil
}

func (b *DarwinBackend) ProtectBackup(plain []byte) ([]byte, error) {
	key, err := b.getOrCreateBackupKey()
	if err != nil {
		return nil, err
	}
	return EncryptBackupAESGCM(key, plain)
}

func macGet(service, account string) ([]byte, error) {
	cmd := exec.Command(securityBin, "find-generic-password", "-s", service, "-a", account, "-w")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 44 {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("security find-generic-password: %s", strings.TrimSpace(stderr.String()))
	}
	raw := strings.TrimSpace(stdout.String())
	if strings.HasPrefix(raw, goKeyringBase64Prefix) {
		decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimPrefix(raw, goKeyringBase64Prefix))
		if decErr != nil {
			return nil, fmt.Errorf("decode go-keyring-base64: %w", decErr)
		}
		return decoded, nil
	}
	if strings.HasPrefix(raw, goKeyringHexPrefix) {
		decoded, decErr := hex.DecodeString(strings.TrimPrefix(raw, goKeyringHexPrefix))
		if decErr != nil {
			return nil, fmt.Errorf("decode go-keyring-encoded: %w", decErr)
		}
		return decoded, nil
	}
	return []byte(raw), nil
}

func macSet(service, account string, secret []byte) error {
	if strings.ContainsAny(service+account, "'\r\n") {
		return errors.New("unsupported character in keychain service/account name")
	}
	// Pass via stdin (-i) so the secret never shows up in `ps` process arguments.
	encoded := goKeyringBase64Prefix + base64.StdEncoding.EncodeToString(secret)
	script := fmt.Sprintf("add-generic-password -U -s '%s' -a '%s' -w '%s'\n", service, account, encoded)
	cmd := exec.Command(securityBin, "-i")
	cmd.Stdin = strings.NewReader(script)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("security add-generic-password: %s (%w)", strings.TrimSpace(stderr.String()), err)
	}
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return fmt.Errorf("security add-generic-password: %s", msg)
	}
	return nil
}

func macDelete(service, account string) error {
	cmd := exec.Command(securityBin, "delete-generic-password", "-s", service, "-a", account)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 44 {
			return nil
		}
		return fmt.Errorf("security delete-generic-password: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

func macModTime(service, account string) time.Time {
	out, err := exec.Command(securityBin, "find-generic-password", "-s", service, "-a", account).Output()
	if err != nil {
		return time.Time{}
	}
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.Contains(line, `"mdat"`) {
			continue
		}
		// Example: "mdat"<timedate>=0x32303236... "20261212080000Z\000"
		if idx := strings.LastIndex(line, `"`); idx > 0 {
			prefix := line[:idx]
			if start := strings.LastIndex(prefix, `"`); start >= 0 {
				ts := strings.TrimSuffix(prefix[start+1:], `\000`)
				if t, pErr := time.Parse("20060102150405Z", ts); pErr == nil {
					return t.UTC()
				}
			}
		}
	}
	return time.Time{}
}
