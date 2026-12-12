package keyring

import (
	"errors"
	"time"
)

const (
	LiveService = "gemini"
	LiveAccount = "antigravity"

	VaultService = "agysw"
)

var (
	ErrNotFound   = errors.New("credential not found")
	ErrDataTooBig = errors.New("credential data exceeds keyring size limit")
)

// Backend abstracts OS-native credential storage across Windows, macOS, and Linux.
type Backend interface {
	DisplayName() string
	BackupExtension() string

	ReadLive() (blob []byte, lastWritten time.Time, err error)
	WriteLive(blob []byte) error
	DeleteLive() error

	ReadVault(accountID string) ([]byte, error)
	WriteVault(accountID string, blob []byte) error
	DeleteVault(accountID string) error

	ProtectBackup(plain []byte) ([]byte, error)
}
