package keyring

import (
	"errors"
	"time"
)

const (
	LiveService        = "gemini"
	LiveAccount        = "antigravity"
	LiveUnifiedAccount = "antigravity-unified"

	VaultService = "agysw"
)

// LiveSlot identifies which official Antigravity credential slot stores a token.
// Antigravity 2.40+ / agy 1.5+ uses SlotUnified ("antigravity-unified"), while older
// versions and unmigrated sessions use SlotLegacy ("antigravity").
type LiveSlot string

const (
	SlotUnified LiveSlot = "unified"
	SlotLegacy  LiveSlot = "legacy"
)

// AccountForSlot returns the OS keyring account name for the given live slot.
func AccountForSlot(slot LiveSlot) string {
	if slot == SlotUnified {
		return LiveUnifiedAccount
	}
	return LiveAccount
}

var (
	ErrNotFound   = errors.New("credential not found")
	ErrDataTooBig = errors.New("credential data exceeds keyring size limit")
)

// Backend abstracts OS-native credential storage across Windows, macOS, and Linux.
type Backend interface {
	DisplayName() string
	SlotDisplayName(slot LiveSlot) string
	BackupExtension() string

	ReadLiveSlot(slot LiveSlot) (blob []byte, lastWritten time.Time, err error)
	WriteLiveSlot(slot LiveSlot, blob []byte) error
	DeleteLiveSlot(slot LiveSlot) error

	ReadVault(accountID string) ([]byte, error)
	WriteVault(accountID string, blob []byte) error
	DeleteVault(accountID string) error

	ProtectBackup(plain []byte) ([]byte, error)
}
