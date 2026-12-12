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
	failBackup  bool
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
	if m.failBackup {
		return nil, errors.New("simulated backup encryption failure")
	}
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

func TestReSelectingActiveAccountRefreshesWithoutOverwriteOrRestart(t *testing.T) {
	st, be, _, relaunched := newTestStore(t)

	credV1 := makeCred("alice@gmail.com", "sub-a", "at-v1", "rt-v1")
	_ = be.WriteLive(credV1)
	acctA, _, err := st.CaptureLive("work")
	if err != nil {
		t.Fatalf("CaptureLive failed: %v", err)
	}

	// Simulate official Antigravity refreshing A's token in the live keyring.
	credV2 := makeCred("alice@gmail.com", "sub-a", "at-v2-refreshed", "rt-v2")
	_ = be.WriteLive(credV2)

	res, err := st.Switch("work", SwitchOptions{StopTimeout: time.Second})
	if err != nil {
		t.Fatalf("Switch to already-active account failed: %v", err)
	}
	if !res.AlreadyActive {
		t.Fatalf("expected AlreadyActive=true, got %+v", res)
	}
	if *relaunched || res.DesktopRelaunched {
		t.Fatalf("re-selecting already-active account must not restart Desktop")
	}

	// Live slot must still contain refreshed v2 token, NOT stale v1!
	liveNow, _, err := be.ReadLive()
	if err != nil || string(liveNow) != string(credV2) {
		t.Fatalf("live token was overwritten: got %s, want %s", liveNow, credV2)
	}
	// Vault snapshot should also be refreshed to v2.
	vaultNow, err := be.ReadVault(acctA.ID)
	if err != nil || string(vaultNow) != string(credV2) {
		t.Fatalf("expected vault snapshot to be refreshed to v2")
	}

	// Explicit Force re-apply should write vault snapshot and relaunch Desktop.
	_ = be.WriteVault(acctA.ID, credV1)
	resForce, err := st.Switch("work", SwitchOptions{Force: true, StopTimeout: time.Second})
	if err != nil {
		t.Fatalf("Switch --force failed: %v", err)
	}
	if resForce.AlreadyActive || !resForce.CredentialSwitched || !*relaunched {
		t.Fatalf("expected Force switch to re-apply and relaunch, got %+v", resForce)
	}
	liveAfterForce, _, _ := be.ReadLive()
	if string(liveAfterForce) != string(credV1) {
		t.Fatalf("expected Force switch to apply vault snapshot")
	}
}

func TestAddViaOfficialLoginBlocksConcurrentWatchTick(t *testing.T) {
	st, be, _, _ := newTestStore(t)
	credA := makeCred("alice@gmail.com", "sub-a", "at-a", "rt-a")
	credB := makeCred("bob@gmail.com", "sub-b", "at-b1", "rt-b")
	credB2 := makeCred("bob@gmail.com", "sub-b", "at-b2", "rt-b")

	_ = be.WriteLive(credA)
	_, _, _ = st.CaptureLive("a")
	_ = be.WriteLive(credB)
	acctB, _, _ := st.CaptureLive("b")
	_, _ = st.SetPinned("a")
	_ = be.WriteLive(credA)

	// Separate Store instance pointing at the same HomeDir & Backend simulates a background
	// daemon process polling WatchTick while `agysw add` is running.
	daemonStore := &Store{
		HomeDir: st.HomeDir,
		Backend: be,
		Desktop: st.Desktop,
	}
	var ws WatchState
	if _, err := daemonStore.WatchTick(&ws); err != nil {
		t.Fatalf("init WatchTick failed: %v", err)
	}

	gotAcct, err := st.AddViaOfficialLogin("", func() error {
		// User signs in as B, then daemon WatchTick fires BEFORE AddViaOfficialLogin completes.
		if err := be.WriteLive(credB2); err != nil {
			return err
		}
		ev, wErr := daemonStore.WatchTick(&ws)
		if wErr != nil {
			t.Errorf("concurrent WatchTick returned error: %v", wErr)
		}
		if ev != nil {
			t.Errorf("concurrent WatchTick should skip while opLock is held, got %+v", ev)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("AddViaOfficialLogin failed: %v", err)
	}
	if gotAcct.ID != acctB.ID {
		t.Fatalf("expected AddViaOfficialLogin to return B (%s), got %s", acctB.ID, gotAcct.ID)
	}
	liveNow, _, _ := be.ReadLive()
	if string(liveNow) != string(credB2) {
		t.Fatalf("expected live credential to stay B, not be restored to A")
	}
	cfg, _ := st.LoadConfig()
	if cfg.PinnedID != acctB.ID {
		t.Fatalf("expected PinnedID to become B, got %q", cfg.PinnedID)
	}
}

func TestPreSwitchBackupFailureAbortsSwitch(t *testing.T) {
	st, be, _, relaunched := newTestStore(t)
	credA := makeCred("alice@gmail.com", "sub-a", "at-a", "rt-a")
	credB := makeCred("bob@gmail.com", "sub-b", "at-b", "rt-b")

	_ = be.WriteLive(credA)
	_, _, _ = st.CaptureLive("a")
	_ = be.WriteLive(credB)
	_, _, _ = st.CaptureLive("b")

	be.failBackup = true
	if _, err := st.Switch("a", SwitchOptions{StopTimeout: time.Second}); err == nil {
		t.Fatalf("expected Switch to abort when backup fails")
	}
	if *relaunched {
		t.Fatalf("Desktop must not be restarted when backup fails")
	}
	liveNow, _, _ := be.ReadLive()
	if string(liveNow) != string(credB) {
		t.Fatalf("live credential must remain untouched when backup fails")
	}
}

func TestRemovedAccountNotAutoReimportedByWatchTick(t *testing.T) {
	st, be, _, _ := newTestStore(t)
	credA1 := makeCred("alice@gmail.com", "sub-a", "at-a1", "rt-a")
	credA2 := makeCred("alice@gmail.com", "sub-a", "at-a2-refreshed", "rt-a")

	_ = be.WriteLive(credA1)
	acctA, _, err := st.CaptureLive("a")
	if err != nil {
		t.Fatalf("CaptureLive failed: %v", err)
	}

	var ws WatchState
	_, _ = st.WatchTick(&ws)

	// User manually removes A while A is still signed in officially.
	if _, err := st.Remove("a"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}

	// Official client refreshes A's token in background.
	_ = be.WriteLive(credA2)
	ev, err := st.WatchTick(&ws)
	if err != nil {
		t.Fatalf("WatchTick failed: %v", err)
	}
	if ev != nil {
		t.Fatalf("removed account must not be auto-reimported, got event %+v", ev)
	}
	cfg, _ := st.LoadConfig()
	if len(cfg.Accounts) != 0 || cfg.PinnedID != "" {
		t.Fatalf("expected removed account to stay removed and unpinned, got cfg=%+v", cfg)
	}

	// Explicit CaptureLive clears dismissed state and re-imports A.
	reimported, created, err := st.CaptureLive("a-back")
	if err != nil || !created || reimported.ID != acctA.ID {
		t.Fatalf("explicit CaptureLive failed: acct=%+v created=%v err=%v", reimported, created, err)
	}
}

func TestSwitchReportsPartialCLISettingsSyncFailure(t *testing.T) {
	st, be, _, _ := newTestStore(t)
	credA := makeCred("alice@gmail.com", "sub-a", "at-a", "rt-a")
	credB := makeCred("bob@gmail.com", "sub-b", "at-b", "rt-b")

	_ = be.WriteLive(credA)
	_, _, _ = st.CaptureLive("a")
	_ = be.WriteLive(credB)
	_, _, _ = st.CaptureLive("b")

	// Corrupt CLI settings.json so SyncCLISettings fails cleanly.
	_ = os.WriteFile(filepath.Join(st.Desktop.CLIConfigDir, "settings.json"), []byte("{not-json"), 0o600)

	res, err := st.Switch("a", SwitchOptions{StopTimeout: time.Second})
	if err != nil {
		t.Fatalf("expected partial failure to return SwitchResult, got fatal err: %v", err)
	}
	if !res.CredentialSwitched {
		t.Fatalf("expected CredentialSwitched=true")
	}
	if res.CLISettingsErr == nil || !res.HasPartialFailure() {
		t.Fatalf("expected CLISettingsErr and HasPartialFailure=true, got %+v", res)
	}
}
