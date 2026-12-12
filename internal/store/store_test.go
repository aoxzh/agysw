package store

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agysw/internal/desktop"
	"agysw/internal/keyring"
)

type memBackend struct {
	live        []byte
	liveWritten time.Time
	vault       map[string][]byte
	failWrite   bool
}

func newMemBackend() *memBackend {
	return &memBackend{vault: make(map[string][]byte)}
}

func (m *memBackend) DisplayName() string     { return "memory-mock" }
func (m *memBackend) BackupExtension() string { return ".bak" }

func (m *memBackend) ReadLive() ([]byte, time.Time, error) {
	if len(m.live) == 0 {
		return nil, time.Time{}, keyring.ErrNotFound
	}
	return append([]byte(nil), m.live...), m.liveWritten, nil
}

func (m *memBackend) WriteLive(blob []byte) error {
	if m.failWrite {
		return errors.New("simulated write failure")
	}
	m.live = append([]byte(nil), blob...)
	m.liveWritten = m.liveWritten.Add(time.Second)
	if m.liveWritten.IsZero() {
		m.liveWritten = time.Now().UTC()
	}
	return nil
}

func (m *memBackend) DeleteLive() error {
	m.live = nil
	return nil
}

func (m *memBackend) ReadVault(accountID string) ([]byte, error) {
	b, ok := m.vault[accountID]
	if !ok {
		return nil, keyring.ErrNotFound
	}
	return append([]byte(nil), b...), nil
}

func (m *memBackend) WriteVault(accountID string, blob []byte) error {
	m.vault[accountID] = append([]byte(nil), blob...)
	return nil
}

func (m *memBackend) DeleteVault(accountID string) error {
	delete(m.vault, accountID)
	return nil
}

func (m *memBackend) ProtectBackup(plain []byte) ([]byte, error) {
	// Test double: prefix bytes so tests don't depend on host DPAPI state.
	return append([]byte("MOCKENC:"), plain...), nil
}

func makeCred(email, sub, access, refresh string) []byte {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`))
	pay, _ := json.Marshal(map[string]string{"email": email, "sub": sub})
	jwt := hdr + "." + base64.RawURLEncoding.EncodeToString(pay) + ".sig"
	raw, _ := json.Marshal(map[string]any{
		"token": map[string]string{
			"access_token":  access,
			"token_type":    "Bearer",
			"refresh_token": refresh,
		},
		"auth_method":    "consumer",
		"id_token":       jwt,
		"id_token_email": email,
	})
	return raw
}

func newTestStore(t *testing.T) (*Store, *memBackend, *bool, *bool) {
	t.Helper()
	tmp := t.TempDir()
	deskDir := filepath.Join(tmp, "AppData", "Antigravity")
	cliDir := filepath.Join(tmp, ".gemini", "antigravity-cli")
	_ = os.MkdirAll(deskDir, 0o700)
	_ = os.MkdirAll(cliDir, 0o700)
	_ = os.WriteFile(filepath.Join(deskDir, "app_storage.json"), []byte(`{"theme":"dark"}`), 0o600)
	_ = os.WriteFile(filepath.Join(deskDir, "credential-user-scope"), []byte("scope-a"), 0o600)

	desktopRunning := true
	relaunched := false
	be := newMemBackend()
	st := &Store{
		HomeDir: filepath.Join(tmp, "agysw"),
		Backend: be,
		Desktop: &desktop.Manager{
			DesktopConfigDir: deskDir,
			DesktopBinPath:   filepath.Join(tmp, "fake-antigravity.exe"),
			CLIConfigDir:     cliDir,
			Ops: &desktop.ProcessOps{
				FindProcesses: func() ([]desktop.ProcessInfo, error) {
					if !desktopRunning {
						return nil, nil
					}
					return []desktop.ProcessInfo{{PID: 42, Name: "Antigravity.exe", IsMain: true}}, nil
				},
				CloseWindows: func(pids []uint32) error {
					desktopRunning = false
					return nil
				},
				StartDesktop: func(binPath string) error {
					relaunched = true
					desktopRunning = true
					return nil
				},
			},
		},
	}
	return st, be, &desktopRunning, &relaunched
}

func TestCaptureSwitchAndSyncRefreshedToken(t *testing.T) {
	st, be, _, relaunched := newTestStore(t)

	// Capture Account A
	_ = be.WriteLive(makeCred("alice@gmail.com", "sub-a", "at-a1", "rt-a"))
	acctA, created, err := st.CaptureLive("work")
	if err != nil || !created || acctA.Alias != "work" {
		t.Fatalf("CaptureLive A failed: acct=%+v created=%v err=%v", acctA, created, err)
	}

	// Capture Account B
	_ = be.WriteLive(makeCred("bob@gmail.com", "sub-b", "at-b1", "rt-b"))
	acctB, created, err := st.CaptureLive("personal")
	if err != nil || !created || acctB.Alias != "personal" {
		t.Fatalf("CaptureLive B failed: acct=%+v created=%v err=%v", acctB, created, err)
	}

	// Simulate agy refreshing Account B's live token before switching to A.
	refreshedB := makeCred("bob@gmail.com", "sub-b", "at-b2-refreshed", "rt-b")
	_ = be.WriteLive(refreshedB)

	res, err := st.Switch("work", SwitchOptions{StopTimeout: time.Second})
	if err != nil {
		t.Fatalf("Switch to work failed: %v", err)
	}
	if res.Account.Email != "alice@gmail.com" {
		t.Fatalf("switched to wrong account: %+v", res.Account)
	}
	if !res.DesktopRelaunched || !*relaunched || !res.DesktopSynced {
		t.Fatalf("expected desktop sync & relaunch, got %+v", res)
	}
	if res.SyncedPreviousEmail != "bob@gmail.com" {
		t.Fatalf("expected previous account bob to be synced back, got %q", res.SyncedPreviousEmail)
	}

	// Verify bob's refreshed token was saved in vault!
	savedB, err := be.ReadVault(acctB.ID)
	if err != nil || string(savedB) != string(refreshedB) {
		t.Fatalf("expected bob's refreshed token to be preserved in vault")
	}

	// Verify Desktop app_storage.json updated to alice@gmail.com
	if got := st.Desktop.LastDesktopLoginEmail(); got != "alice@gmail.com" {
		t.Fatalf("Desktop app_storage email = %q, want alice@gmail.com", got)
	}

	// Test "next" selector wraps to personal (bob).
	noRelaunch := false
	res2, err := st.Switch("next", SwitchOptions{RelaunchDesktop: &noRelaunch})
	if err != nil {
		t.Fatalf("Switch next failed: %v", err)
	}
	if res2.Account.Alias != "personal" || !res2.DesktopNeedsRestart {
		t.Fatalf("unexpected next switch result: %+v", res2)
	}
}

func TestAddViaOfficialLoginRollbackOnCancel(t *testing.T) {
	st, be, _, _ := newTestStore(t)
	orig := makeCred("alice@gmail.com", "sub-a", "at-a", "rt-a")
	_ = be.WriteLive(orig)
	_, _, _ = st.CaptureLive("work")

	// Simulate user closing agy without signing in.
	_, err := st.AddViaOfficialLogin("second", func() error {
		return nil
	})
	if !errors.Is(err, ErrLoginAborted) {
		t.Fatalf("expected ErrLoginAborted, got %v", err)
	}
	live, _, err := be.ReadLive()
	if err != nil || string(live) != string(orig) {
		t.Fatalf("expected original live credential to be restored after cancel")
	}

	// Simulate successful official agy sign-in as charlie.
	charlie := makeCred("charlie@gmail.com", "sub-c", "at-c", "rt-c")
	acct, err := st.AddViaOfficialLogin("second", func() error {
		return be.WriteLive(charlie)
	})
	if err != nil {
		t.Fatalf("AddViaOfficialLogin failed: %v", err)
	}
	if acct.Email != "charlie@gmail.com" || acct.Alias != "second" {
		t.Fatalf("unexpected added account: %+v", acct)
	}
}

func TestWatchTickPinRestoreAndAutoImport(t *testing.T) {
	st, be, _, _ := newTestStore(t)
	credA := makeCred("alice@gmail.com", "sub-a", "at-a1", "rt-a")
	credB := makeCred("bob@gmail.com", "sub-b", "at-b1", "rt-b")

	_ = be.WriteLive(credA)
	acctA, _, _ := st.CaptureLive("a")
	_ = be.WriteLive(credB)
	acctB, _, _ := st.CaptureLive("b")
	_, _ = st.SetPinned("a")
	_ = be.WriteLive(credA)

	var ws WatchState
	if ev, err := st.WatchTick(&ws); err != nil || ev != nil {
		t.Fatalf("initial WatchTick should initialize silently: ev=%+v err=%v", ev, err)
	}

	// Simulate background agy session for B refreshing its token and overwriting live slot.
	credB2 := makeCred("bob@gmail.com", "sub-b", "at-b2", "rt-b")
	_ = be.WriteLive(credB2)
	ev, err := st.WatchTick(&ws)
	if err != nil || ev == nil || ev.Kind != "restored" || ev.Account.ID != acctA.ID {
		t.Fatalf("expected pinned account A to be restored, got ev=%+v err=%v", ev, err)
	}
	// B's refreshed token should still be saved in B's vault!
	if gotB, _ := be.ReadVault(acctB.ID); string(gotB) != string(credB2) {
		t.Fatalf("expected B's refreshed token to be saved before restoring A")
	}

	// Simulate brand-new unknown account C signing in -> auto-import and pin C!
	credC := makeCred("carol@gmail.com", "sub-c", "at-c", "rt-c")
	_ = be.WriteLive(credC)
	ev2, err := st.WatchTick(&ws)
	if err != nil || ev2 == nil || ev2.Kind != "imported" || ev2.Account.Email != "carol@gmail.com" {
		t.Fatalf("expected unknown account C to be auto-imported, got ev=%+v err=%v", ev2, err)
	}
}
