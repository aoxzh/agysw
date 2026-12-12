//go:build windows

package wincred

import (
	"bytes"
	"testing"
)

func TestDPAPIRoundTrip(t *testing.T) {
	secret := []byte(`{"token":{"access_token":"test-only","refresh_token":"fake-rt"}}`)
	cipher, err := ProtectDPAPI(secret)
	if err != nil {
		t.Fatalf("ProtectDPAPI failed: %v", err)
	}
	if bytes.Equal(cipher, secret) {
		t.Fatalf("ciphertext unexpectedly matched plaintext")
	}
	plain, err := UnprotectDPAPI(cipher)
	if err != nil {
		t.Fatalf("UnprotectDPAPI failed: %v", err)
	}
	if !bytes.Equal(plain, secret) {
		t.Fatalf("roundtrip mismatch: got %q, want %q", plain, secret)
	}
}
