package keyring

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

const (
	backupMagic      = "AGYSWBAK1"
	backupKeySize    = 32 // AES-256
	backupKeyAccount = "backup-key"
)

// GenerateBackupKey creates a cryptographically random 256-bit key for local backup encryption.
func GenerateBackupKey() ([]byte, error) {
	key := make([]byte, backupKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate backup key: %w", err)
	}
	return key, nil
}

// EncryptBackupAESGCM encrypts plain with a 32-byte AES-256-GCM key using a random 96-bit nonce.
// Output layout: "AGYSWBAK1" (9 bytes) || nonce (12 bytes) || ciphertext+tag.
func EncryptBackupAESGCM(key, plain []byte) ([]byte, error) {
	if len(key) != backupKeySize {
		return nil, fmt.Errorf("invalid backup key length %d (want %d)", len(key), backupKeySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init GCM: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate backup nonce: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plain, []byte(backupMagic))
	out := make([]byte, 0, len(backupMagic)+len(nonce)+len(sealed))
	out = append(out, backupMagic...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// DecryptBackupAESGCM verifies and decrypts a payload produced by EncryptBackupAESGCM.
func DecryptBackupAESGCM(key, payload []byte) ([]byte, error) {
	if len(key) != backupKeySize {
		return nil, fmt.Errorf("invalid backup key length %d (want %d)", len(key), backupKeySize)
	}
	if !bytes.HasPrefix(payload, []byte(backupMagic)) {
		return nil, errors.New("unrecognized encrypted backup format")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init GCM: %w", err)
	}
	rest := payload[len(backupMagic):]
	if len(rest) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errors.New("encrypted backup payload is truncated")
	}
	nonce := rest[:gcm.NonceSize()]
	ciphertext := rest[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(backupMagic))
	if err != nil {
		return nil, fmt.Errorf("decrypt backup: %w", err)
	}
	return plain, nil
}
