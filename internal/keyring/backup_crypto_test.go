package keyring

import (
	"bytes"
	"testing"
)

func TestBackupAESGCMRoundTrip(t *testing.T) {
	key, err := GenerateBackupKey()
	if err != nil {
		t.Fatalf("GenerateBackupKey failed: %v", err)
	}
	plain := []byte(`{"token":{"access_token":"secret-token-123","refresh_token":"refresh-456"},"id_token_email":"alice@gmail.com"}`)

	enc, err := EncryptBackupAESGCM(key, plain)
	if err != nil {
		t.Fatalf("EncryptBackupAESGCM failed: %v", err)
	}
	if bytes.Contains(enc, []byte("secret-token-123")) || bytes.Contains(enc, []byte("alice@gmail.com")) {
		t.Fatalf("encrypted backup leaked plaintext content")
	}
	if !bytes.HasPrefix(enc, []byte(backupMagic)) {
		t.Fatalf("encrypted backup missing magic header")
	}

	got, err := DecryptBackupAESGCM(key, enc)
	if err != nil {
		t.Fatalf("DecryptBackupAESGCM failed: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("decrypted mismatch: got %q, want %q", got, plain)
	}

	// Nonce uniqueness: encrypting the same plaintext twice must yield distinct ciphertexts.
	enc2, err := EncryptBackupAESGCM(key, plain)
	if err != nil {
		t.Fatalf("second encrypt failed: %v", err)
	}
	if bytes.Equal(enc, enc2) {
		t.Fatalf("expected unique random nonces per backup encryption")
	}

	// Wrong key must fail authentication.
	otherKey, _ := GenerateBackupKey()
	if _, err := DecryptBackupAESGCM(otherKey, enc); err == nil {
		t.Fatalf("expected decryption with wrong key to fail")
	}

	// Tampered ciphertext must fail authentication.
	tampered := append([]byte(nil), enc...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, err := DecryptBackupAESGCM(key, tampered); err == nil {
		t.Fatalf("expected decryption of tampered payload to fail")
	}
}
