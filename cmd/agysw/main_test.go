package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agysw/internal/desktop"
	"agysw/internal/i18n"
	"agysw/internal/keyring"
	"agysw/internal/store"
)

type cliMockBackend struct {
	live  map[keyring.LiveSlot][]byte
	vault map[string][]byte
}

func (m *cliMockBackend) DisplayName() string { return "mock" }
func (m *cliMockBackend) SlotDisplayName(slot keyring.LiveSlot) string {
	return "mock (" + string(slot) + ")"
}
func (m *cliMockBackend) BackupExtension() string { return ".bak" }
func (m *cliMockBackend) ReadLiveSlot(slot keyring.LiveSlot) ([]byte, time.Time, error) {
	b := m.live[slot]
	if len(b) == 0 {
		return nil, time.Time{}, keyring.ErrNotFound
	}
	return append([]byte(nil), b...), time.Now().UTC(), nil
}
func (m *cliMockBackend) WriteLiveSlot(slot keyring.LiveSlot, blob []byte) error {
	if m.live == nil {
		m.live = make(map[keyring.LiveSlot][]byte)
	}
	m.live[slot] = append([]byte(nil), blob...)
	return nil
}
func (m *cliMockBackend) DeleteLiveSlot(slot keyring.LiveSlot) error {
	delete(m.live, slot)
	return nil
}
func (m *cliMockBackend) WriteLive(blob []byte) error {
	return m.WriteLiveSlot(keyring.SlotLegacy, blob)
}
func (m *cliMockBackend) ReadVault(id string) ([]byte, error) {
	b, ok := m.vault[id]
	if !ok {
		return nil, keyring.ErrNotFound
	}
	return append([]byte(nil), b...), nil
}
func (m *cliMockBackend) WriteVault(id string, blob []byte) error {
	m.vault[id] = append([]byte(nil), blob...)
	return nil
}
func (m *cliMockBackend) DeleteVault(id string) error {
	delete(m.vault, id)
	return nil
}
func (m *cliMockBackend) ProtectBackup(plain []byte) ([]byte, error) {
	return append([]byte("ENC:"), plain...), nil
}

func makeCLICred(email, sub string) []byte {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`))
	pay, _ := json.Marshal(map[string]string{"email": email, "sub": sub})
	jwt := hdr + "." + base64.RawURLEncoding.EncodeToString(pay) + ".sig"
	raw, _ := json.Marshal(map[string]any{
		"token": map[string]string{
			"access_token":  "at-" + sub,
			"token_type":    "Bearer",
			"refresh_token": "rt-" + sub,
		},
		"auth_method":    "consumer",
		"id_token":       jwt,
		"id_token_email": email,
	})
	return raw
}

func TestCmdPinNumericIndexVsOnOff(t *testing.T) {
	tmp := t.TempDir()
	be := &cliMockBackend{vault: make(map[string][]byte)}
	st := &store.Store{
		HomeDir: filepath.Join(tmp, "agysw"),
		Backend: be,
		Desktop: &desktop.Manager{
			CLIConfigDir: filepath.Join(tmp, "cli"),
		},
	}

	_ = be.WriteLive(makeCLICred("first@gmail.com", "sub-1"))
	acct1, _, err := st.CaptureLive("first")
	if err != nil {
		t.Fatal(err)
	}
	_ = be.WriteLive(makeCLICred("second@gmail.com", "sub-2"))
	acct2, _, err := st.CaptureLive("second")
	if err != nil {
		t.Fatal(err)
	}

	// Pin #2 first.
	if err := cmdPin(st, i18n.LangEN, []string{"2"}); err != nil {
		t.Fatalf("cmdPin 2 failed: %v", err)
	}
	cfg, _ := st.LoadConfig()
	if cfg.PinnedID != acct2.ID || !cfg.Settings.KeepPinned {
		t.Fatalf("expected acct2 pinned, got pinned=%q keep=%v", cfg.PinnedID, cfg.Settings.KeepPinned)
	}

	// `agysw pin 1` MUST pin account #1, NOT merely enable keep_pinned on #2!
	if err := cmdPin(st, i18n.LangEN, []string{"1"}); err != nil {
		t.Fatalf("cmdPin 1 failed: %v", err)
	}
	cfg, _ = st.LoadConfig()
	if cfg.PinnedID != acct1.ID || !cfg.Settings.KeepPinned {
		t.Fatalf("expected `pin 1` to pin acct1 (%s), got pinned=%q keep=%v", acct1.ID, cfg.PinnedID, cfg.Settings.KeepPinned)
	}

	// `agysw pin off` disables keep_pinned without losing pinned_id.
	if err := cmdPin(st, i18n.LangEN, []string{"off"}); err != nil {
		t.Fatalf("cmdPin off failed: %v", err)
	}
	cfg, _ = st.LoadConfig()
	if cfg.Settings.KeepPinned {
		t.Fatalf("expected keep_pinned=false after `pin off`")
	}

	// `agysw pin on` re-enables keep_pinned.
	if err := cmdPin(st, i18n.LangEN, []string{"on"}); err != nil {
		t.Fatalf("cmdPin on failed: %v", err)
	}
	cfg, _ = st.LoadConfig()
	if !cfg.Settings.KeepPinned || cfg.PinnedID != acct1.ID {
		t.Fatalf("expected keep_pinned=true on acct1 after `pin on`, got %+v", cfg)
	}

	// `agysw pin 0` is an out-of-range account index, not a boolean toggle.
	if err := cmdPin(st, i18n.LangEN, []string{"0"}); err == nil {
		t.Fatalf("expected `pin 0` to return an out-of-range index error")
	}
}

func TestCmdSwitchReturnsErrorOnPartialSyncFailure(t *testing.T) {
	tmp := t.TempDir()
	cliDir := filepath.Join(tmp, "cli")
	_ = os.MkdirAll(cliDir, 0o700)
	be := &cliMockBackend{vault: make(map[string][]byte)}
	st := &store.Store{
		HomeDir: filepath.Join(tmp, "agysw"),
		Backend: be,
		Desktop: &desktop.Manager{
			CLIConfigDir: cliDir,
		},
	}

	_ = be.WriteLive(makeCLICred("first@gmail.com", "sub-1"))
	_, _, _ = st.CaptureLive("first")
	_ = be.WriteLive(makeCLICred("second@gmail.com", "sub-2"))
	_, _, _ = st.CaptureLive("second")

	// Break settings.json so CLI settings sync fails during switch.
	_ = os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte("{invalid"), 0o600)

	err := cmdSwitch(st, i18n.LangEN, "first", nil)
	if err == nil {
		t.Fatalf("expected cmdSwitch to return non-nil error when CLI settings sync fails")
	}
	if errors.Is(err, store.ErrNoAccounts) {
		t.Fatalf("unexpected error: %v", err)
	}
}
