//go:build windows

package keyring

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"agysw/internal/wincred"
)

const vaultTargetPrefix = "agysw:acct:"

// WindowsBackend implements Backend using Win32 Credential Manager + DPAPI.
type WindowsBackend struct {
	VaultDir string
}

// NewDefaultBackend creates the OS-native credential backend for Windows.
func NewDefaultBackend(vaultDir string) Backend {
	return &WindowsBackend{VaultDir: vaultDir}
}

func (b *WindowsBackend) DisplayName() string {
	return "Windows Credential Manager (gemini:antigravity)"
}

func (b *WindowsBackend) BackupExtension() string {
	return ".dpapi"
}

func (b *WindowsBackend) liveTarget() string {
	return wincred.TargetName(LiveService, LiveAccount)
}

func (b *WindowsBackend) vaultTarget(accountID string) string {
	return vaultTargetPrefix + accountID
}

func (b *WindowsBackend) vaultFile(accountID string) string {
	return filepath.Join(b.VaultDir, accountID+".dpapi")
}

func (b *WindowsBackend) ReadLive() ([]byte, time.Time, error) {
	entry, err := wincred.ReadGeneric(b.liveTarget())
	if err != nil {
		if errors.Is(err, wincred.ErrNotFound) {
			return nil, time.Time{}, ErrNotFound
		}
		return nil, time.Time{}, err
	}
	return entry.Blob, entry.LastWritten, nil
}

func (b *WindowsBackend) WriteLive(blob []byte) error {
	err := wincred.WriteGeneric(b.liveTarget(), LiveAccount, blob)
	if errors.Is(err, wincred.ErrDataTooBig) {
		return ErrDataTooBig
	}
	return err
}

func (b *WindowsBackend) DeleteLive() error {
	return wincred.DeleteGeneric(b.liveTarget())
}

func (b *WindowsBackend) ReadVault(accountID string) ([]byte, error) {
	entry, err := wincred.ReadGeneric(b.vaultTarget(accountID))
	if err == nil {
		return entry.Blob, nil
	}
	if !errors.Is(err, wincred.ErrNotFound) {
		return nil, err
	}
	cipher, fErr := os.ReadFile(b.vaultFile(accountID))
	if errors.Is(fErr, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if fErr != nil {
		return nil, fErr
	}
	return wincred.UnprotectDPAPI(cipher)
}

func (b *WindowsBackend) WriteVault(accountID string, blob []byte) error {
	err := wincred.WriteGeneric(b.vaultTarget(accountID), accountID, blob)
	if err == nil {
		_ = os.Remove(b.vaultFile(accountID))
		return nil
	}
	if !errors.Is(err, wincred.ErrDataTooBig) {
		return err
	}
	cipher, pErr := wincred.ProtectDPAPI(blob)
	if pErr != nil {
		return fmt.Errorf("DPAPI vault encrypt: %w", pErr)
	}
	_ = wincred.DeleteGeneric(b.vaultTarget(accountID))
	if err := os.MkdirAll(b.VaultDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(b.vaultFile(accountID), cipher, 0o600)
}

func (b *WindowsBackend) DeleteVault(accountID string) error {
	err1 := wincred.DeleteGeneric(b.vaultTarget(accountID))
	err2 := os.Remove(b.vaultFile(accountID))
	if errors.Is(err2, os.ErrNotExist) {
		err2 = nil
	}
	if err1 != nil {
		return err1
	}
	return err2
}

func (b *WindowsBackend) ProtectBackup(plain []byte) ([]byte, error) {
	return wincred.ProtectDPAPI(plain)
}
