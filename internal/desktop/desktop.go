package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	scopeFileName              = "credential-user-scope"
	appStorageFileName         = "app_storage.json"
	appStorageLastLoginUserKey = "agy.onboarding.lastLoginUsername"
	appStorageLastLoginGCPKey  = "agy.onboarding.lastLoginIsGcpTos"
)

// ProcessInfo represents a discovered Antigravity Desktop or embedded language_server process.
type ProcessInfo struct {
	PID       uint32
	Name      string
	ImagePath string
	IsMain    bool
}

// ProcessOps abstracts OS process inspection and lifecycle for isolated cross-platform tests.
type ProcessOps struct {
	FindProcesses func() ([]ProcessInfo, error)
	CloseWindows  func(pids []uint32) error
	TerminatePID  func(pid uint32) error
	StartDesktop  func(binPath string) error
}

// Manager coordinates Antigravity Desktop & CLI local state synchronization across OSes.
type Manager struct {
	DesktopConfigDir string   // %APPDATA%\Antigravity | ~/Library/Application Support/Antigravity | ~/.config/Antigravity
	ExtraScopePaths  []string // Linux case-sensitive fallback ~/.config/antigravity/credential-user-scope
	DesktopBinPath   string
	CLIConfigDir     string // ~/.gemini/antigravity-cli
	CLIBinPath       string // agy / agy.exe
	Ops              *ProcessOps
}

// NewDefaultManager resolves standard platform-specific Antigravity Desktop and CLI paths.
func NewDefaultManager() *Manager {
	home, _ := os.UserHomeDir()
	deskCfg, extraScopes := defaultDesktopConfigDirs(home)
	return &Manager{
		DesktopConfigDir: deskCfg,
		ExtraScopePaths:  extraScopes,
		DesktopBinPath:   FindDesktopBinary(),
		CLIConfigDir:     filepath.Join(home, ".gemini", "antigravity-cli"),
		CLIBinPath:       FindAgyBinary(),
	}
}

// DesktopInstalled reports whether Antigravity Desktop config or binary exists on disk.
func (m *Manager) DesktopInstalled() bool {
	if m.DesktopBinPath != "" {
		if _, err := os.Stat(m.DesktopBinPath); err == nil {
			return true
		}
	}
	if m.DesktopConfigDir != "" {
		if _, err := os.Stat(m.DesktopConfigDir); err == nil {
			return true
		}
	}
	return false
}

// RunningProcesses returns running Antigravity Desktop and embedded language_server processes.
func (m *Manager) RunningProcesses() ([]ProcessInfo, error) {
	if m.Ops != nil && m.Ops.FindProcesses != nil {
		return m.Ops.FindProcesses()
	}
	return findAntigravityProcesses(m.DesktopBinPath)
}

// IsRunning reports whether Antigravity Desktop or its embedded language_server is running.
func (m *Manager) IsRunning() (bool, error) {
	procs, err := m.RunningProcesses()
	if err != nil {
		return false, err
	}
	return len(procs) > 0, nil
}

// StopGracefully requests a clean shutdown of Antigravity Desktop, waits up to timeout,
// and force-terminates remaining Desktop/language_server processes if still alive.
func (m *Manager) StopGracefully(timeout time.Duration) (wasRunning bool, err error) {
	procs, err := m.RunningProcesses()
	if err != nil {
		return false, err
	}
	if len(procs) == 0 {
		return false, nil
	}

	var mainPIDs []uint32
	for _, p := range procs {
		if p.IsMain {
			mainPIDs = append(mainPIDs, p.PID)
		}
	}
	if len(mainPIDs) == 0 {
		for _, p := range procs {
			mainPIDs = append(mainPIDs, p.PID)
		}
	}
	if m.Ops != nil && m.Ops.CloseWindows != nil {
		_ = m.Ops.CloseWindows(mainPIDs)
	} else {
		_ = gracefulClosePIDs(mainPIDs)
	}

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		rem, rErr := m.RunningProcesses()
		if rErr == nil && len(rem) == 0 {
			return true, nil
		}
		time.Sleep(150 * time.Millisecond)
	}

	rem, err := m.RunningProcesses()
	if err != nil {
		return true, err
	}
	for _, p := range rem {
		if m.Ops != nil && m.Ops.TerminatePID != nil {
			_ = m.Ops.TerminatePID(p.PID)
		} else {
			_ = forceKillPID(p.PID)
		}
	}

	forceDeadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(forceDeadline) {
		after, rErr := m.RunningProcesses()
		if rErr == nil && len(after) == 0 {
			return true, nil
		}
		time.Sleep(150 * time.Millisecond)
	}

	still, _ := m.RunningProcesses()
	if len(still) > 0 {
		return true, fmt.Errorf("Antigravity Desktop (%d process(es)) did not exit", len(still))
	}
	return true, nil
}

// Relaunch starts Antigravity Desktop detached from the current process.
func (m *Manager) Relaunch() error {
	if m.Ops != nil && m.Ops.StartDesktop != nil {
		return m.Ops.StartDesktop(m.DesktopBinPath)
	}
	if m.DesktopBinPath == "" {
		return errors.New("Antigravity Desktop binary not found")
	}
	if _, err := os.Stat(m.DesktopBinPath); err != nil {
		return fmt.Errorf("Antigravity Desktop not found at %s: %w", m.DesktopBinPath, err)
	}
	return launchDesktopDetached(m.DesktopBinPath)
}

// SyncDesktopState updates app_storage.json and removes stale credential-user-scope
// so Antigravity Desktop 2.x cleanly binds to the newly activated account.
func (m *Manager) SyncDesktopState(email string, isGCP bool) error {
	if m.DesktopConfigDir == "" {
		return nil
	}
	if _, err := os.Stat(m.DesktopConfigDir); errors.Is(err, os.ErrNotExist) {
		return nil
	}

	scopePaths := append([]string{filepath.Join(m.DesktopConfigDir, scopeFileName)}, m.ExtraScopePaths...)
	for _, sp := range scopePaths {
		if sp == "" {
			continue
		}
		if err := os.Remove(sp); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", scopeFileName, err)
		}
	}

	storagePath := filepath.Join(m.DesktopConfigDir, appStorageFileName)
	raw, err := os.ReadFile(storagePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", appStorageFileName, err)
	}

	var doc map[string]any
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		doc = make(map[string]any)
	} else if err := json.Unmarshal(trimmed, &doc); err != nil {
		return fmt.Errorf("parse %s: %w", appStorageFileName, err)
	}
	if doc == nil {
		doc = make(map[string]any)
	}
	if strings.TrimSpace(email) != "" {
		doc[appStorageLastLoginUserKey] = strings.TrimSpace(email)
	}
	if isGCP {
		doc[appStorageLastLoginGCPKey] = "true"
	} else {
		doc[appStorageLastLoginGCPKey] = "false"
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", appStorageFileName, err)
	}
	out = append(out, '\n')
	if err := WriteFileAtomic(storagePath, out, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", appStorageFileName, err)
	}
	return nil
}

// LastDesktopLoginEmail reads agy.onboarding.lastLoginUsername from app_storage.json if present.
func (m *Manager) LastDesktopLoginEmail() string {
	if m.DesktopConfigDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(m.DesktopConfigDir, appStorageFileName))
	if err != nil {
		return ""
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	val, _ := doc[appStorageLastLoginUserKey].(string)
	return strings.TrimSpace(val)
}

// SyncCLISettings synchronizes ~/.gemini/antigravity-cli/settings.json for consumer vs GCP accounts
// while preserving every other user setting untouched.
func (m *Manager) SyncCLISettings(authMethod, projectID, region string) error {
	if m.CLIConfigDir == "" {
		return nil
	}
	settingsPath := filepath.Join(m.CLIConfigDir, "settings.json")
	raw, err := os.ReadFile(settingsPath)
	if errors.Is(err, os.ErrNotExist) {
		if authMethod != "gcp" || strings.TrimSpace(projectID) == "" {
			return nil
		}
		if mkErr := os.MkdirAll(m.CLIConfigDir, 0o700); mkErr != nil {
			return mkErr
		}
		raw = []byte("{}")
	} else if err != nil {
		return fmt.Errorf("read CLI settings.json: %w", err)
	}

	var doc map[string]any
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		doc = make(map[string]any)
	} else if err := json.Unmarshal(trimmed, &doc); err != nil {
		return fmt.Errorf("parse CLI settings.json: %w", err)
	}
	if doc == nil {
		doc = make(map[string]any)
	}

	changed := false
	if mp, ok := doc["modelProvider"].(string); ok && strings.EqualFold(mp, "gemini") {
		delete(doc, "modelProvider")
		changed = true
	}

	if authMethod == "gcp" && strings.TrimSpace(projectID) != "" {
		loc := strings.TrimSpace(region)
		if loc == "" {
			loc = "global"
		}
		desired := map[string]any{
			"project":  strings.TrimSpace(projectID),
			"location": loc,
		}
		existing, _ := doc["gcp"].(map[string]any)
		if existing == nil || existing["project"] != desired["project"] || existing["location"] != desired["location"] {
			doc["gcp"] = desired
			changed = true
		}
	} else {
		if _, exists := doc["gcp"]; exists {
			delete(doc, "gcp")
			changed = true
		}
	}

	if !changed {
		return nil
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode CLI settings.json: %w", err)
	}
	out = append(out, '\n')
	return WriteFileAtomic(settingsPath, out, 0o600)
}

// WriteFileAtomic writes data via a temporary file in the same directory and renames it into place.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agysw-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpPath, perm)
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmpPath, path); err2 != nil {
			return err2
		}
	}
	cleanup = false
	return nil
}
