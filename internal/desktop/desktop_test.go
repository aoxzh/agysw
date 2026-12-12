package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSyncDesktopStateAndCLISettings(t *testing.T) {
	tmp := t.TempDir()
	deskDir := filepath.Join(tmp, "AppData", "Antigravity")
	cliDir := filepath.Join(tmp, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(deskDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cliDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Seed desktop app_storage.json + credential-user-scope
	if err := os.WriteFile(filepath.Join(deskDir, appStorageFileName), []byte(`{"windowWidth":1280,"agy.onboarding.lastLoginUsername":"old@gmail.com"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	scopePath := filepath.Join(deskDir, scopeFileName)
	if err := os.WriteFile(scopePath, []byte("old-scope"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Seed CLI settings.json with unrelated keys + stale modelProvider & gcp
	cliSettingsPath := filepath.Join(cliDir, "settings.json")
	if err := os.WriteFile(cliSettingsPath, []byte(`{"colorScheme":"dark","modelProvider":"gemini","gcp":{"project":"old-proj","location":"us"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	m := &Manager{
		DesktopConfigDir: deskDir,
		CLIConfigDir:     cliDir,
	}

	if err := m.SyncDesktopState("new@gmail.com", false); err != nil {
		t.Fatalf("SyncDesktopState failed: %v", err)
	}
	if _, err := os.Stat(scopePath); !os.IsNotExist(err) {
		t.Fatalf("expected credential-user-scope to be deleted")
	}
	if got := m.LastDesktopLoginEmail(); got != "new@gmail.com" {
		t.Fatalf("LastDesktopLoginEmail = %q, want new@gmail.com", got)
	}
	rawApp, _ := os.ReadFile(filepath.Join(deskDir, appStorageFileName))
	var appDoc map[string]any
	_ = json.Unmarshal(rawApp, &appDoc)
	if appDoc["windowWidth"] != float64(1280) {
		t.Fatalf("unrelated app_storage key lost: %+v", appDoc)
	}

	// Consumer mode should clear modelProvider + gcp while keeping colorScheme.
	if err := m.SyncCLISettings("consumer", "", ""); err != nil {
		t.Fatalf("SyncCLISettings consumer failed: %v", err)
	}
	rawCLI, _ := os.ReadFile(cliSettingsPath)
	var cliDoc map[string]any
	_ = json.Unmarshal(rawCLI, &cliDoc)
	if cliDoc["colorScheme"] != "dark" {
		t.Fatalf("colorScheme lost: %+v", cliDoc)
	}
	if _, ok := cliDoc["modelProvider"]; ok {
		t.Fatalf("modelProvider should be removed")
	}
	if _, ok := cliDoc["gcp"]; ok {
		t.Fatalf("gcp should be removed for consumer")
	}

	// GCP mode should add gcp block back.
	if err := m.SyncCLISettings("gcp", "proj-99", "eu"); err != nil {
		t.Fatalf("SyncCLISettings gcp failed: %v", err)
	}
	rawCLI, _ = os.ReadFile(cliSettingsPath)
	cliDoc = nil
	_ = json.Unmarshal(rawCLI, &cliDoc)
	gcpObj, _ := cliDoc["gcp"].(map[string]any)
	if gcpObj["project"] != "proj-99" || gcpObj["location"] != "eu" {
		t.Fatalf("unexpected gcp block: %+v", gcpObj)
	}
}

func TestStopGracefullyMock(t *testing.T) {
	closed := false
	procs := []ProcessInfo{
		{PID: 1001, Name: "Antigravity.exe", IsMain: true},
		{PID: 1002, Name: "language_server.exe", IsMain: false},
	}
	m := &Manager{
		Ops: &ProcessOps{
			FindProcesses: func() ([]ProcessInfo, error) {
				if closed {
					return nil, nil
				}
				return procs, nil
			},
			CloseWindows: func(pids []uint32) error {
				if len(pids) == 1 && pids[0] == 1001 {
					closed = true
				}
				return nil
			},
		},
	}
	wasRunning, err := m.StopGracefully(1 * time.Second)
	if err != nil {
		t.Fatalf("StopGracefully failed: %v", err)
	}
	if !wasRunning || !closed {
		t.Fatalf("expected graceful close; wasRunning=%v closed=%v", wasRunning, closed)
	}
}
