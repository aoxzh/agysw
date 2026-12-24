package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"agysw/internal/desktop"
	"agysw/internal/keyring"
	"agysw/internal/token"
)

const backupRetention = 5

var (
	ErrNoAccounts   = errors.New("no saved accounts yet; run `agysw capture` or `agysw add`")
	ErrNoLiveCred   = errors.New("no signed-in Antigravity account found in system keyring")
	ErrLoginAborted = errors.New("sign-in cancelled or did not produce a new account")
	errLockBusy     = errors.New("operation lock is held by another process")
)

// Account holds non-secret metadata for a saved Antigravity account.
type Account struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	Alias      string `json:"alias,omitempty"`
	AuthMethod string `json:"auth_method,omitempty"`
	Unified    bool   `json:"unified,omitempty"`
	ProjectID  string `json:"project_id,omitempty"`
	Region     string `json:"region,omitempty"`
	AddedAt    string `json:"added_at,omitempty"`
	LastUsedAt string `json:"last_used_at,omitempty"`
}

// DisplayEmail returns either the masked or full email depending on mask.
func (a Account) DisplayEmail(mask bool) string {
	if a.Email == "" {
		return a.ID
	}
	if mask {
		return token.MaskEmail(a.Email)
	}
	return a.Email
}

// Label returns alias if present, otherwise DisplayEmail(mask).
func (a Account) Label(mask bool) string {
	if strings.TrimSpace(a.Alias) != "" {
		return a.Alias
	}
	return a.DisplayEmail(mask)
}

// Settings holds user preferences persisted in config.json.
type Settings struct {
	KeepPinned      bool   `json:"keep_pinned"`
	RelaunchDesktop bool   `json:"relaunch_desktop"`
	MaskEmails      bool   `json:"mask_emails"`
	Language        string `json:"language,omitempty"` // "auto", "en", "zh"
}

// Config is the non-secret index stored in config.json.
type Config struct {
	Version      int       `json:"version"`
	PinnedID     string    `json:"pinned_id,omitempty"`
	DismissedIDs []string  `json:"dismissed_ids,omitempty"`
	Settings     Settings  `json:"settings"`
	Accounts     []Account `json:"accounts"`
}

func defaultConfig() Config {
	return Config{
		Version: 1,
		Settings: Settings{
			KeepPinned:      true,
			RelaunchDesktop: true,
			MaskEmails:      true,
			Language:        "auto",
		},
		Accounts: []Account{},
	}
}

// Store manages saved accounts, live credentials, backups, and Desktop/CLI sync across OSes.
type Store struct {
	opMu                    sync.Mutex
	mu                      sync.Mutex
	HomeDir                 string
	CLITokenFile            string   // ~/.gemini/antigravity-cli/antigravity-oauth-token
	DesktopTokenFile        string   // ~/.gemini/jetski-standalone-oauth-token
	CLIUnifiedTokenFile     string   // ~/.gemini/antigravity-cli/antigravity-oauth-token-unified
	DesktopUnifiedTokenFile string   // ~/.gemini/jetski-standalone-oauth-token-unified
	UnifiedSessionFlagFiles []string // ~/.gemini/antigravity-unified-session, ~/.gemini/antigravity-cli/antigravity-unified-session
	Backend                 keyring.Backend
	Desktop                 *desktop.Manager
}

// DefaultHomeDir resolves the standard per-user config directory for agysw
// (%APPDATA%\agysw on Windows, ~/Library/Application Support/agysw on macOS,
// $XDG_CONFIG_HOME/agysw or ~/.config/agysw on Linux), overrideable via AGYSW_HOME.
func DefaultHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("AGYSW_HOME")); env != "" {
		return env
	}
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		return filepath.Join(base, "agysw")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "agysw")
}

// NewDefault creates a Store bound to the current platform's Antigravity paths & OS keyring.
func NewDefault() *Store {
	homeDir := DefaultHomeDir()
	userHome, _ := os.UserHomeDir()
	return &Store{
		HomeDir:                 homeDir,
		CLITokenFile:            filepath.Join(userHome, ".gemini", "antigravity-cli", "antigravity-oauth-token"),
		DesktopTokenFile:        filepath.Join(userHome, ".gemini", "jetski-standalone-oauth-token"),
		CLIUnifiedTokenFile:     filepath.Join(userHome, ".gemini", "antigravity-cli", "antigravity-oauth-token-unified"),
		DesktopUnifiedTokenFile: filepath.Join(userHome, ".gemini", "jetski-standalone-oauth-token-unified"),
		UnifiedSessionFlagFiles: []string{
			filepath.Join(userHome, ".gemini", "antigravity-unified-session"),
			filepath.Join(userHome, ".gemini", "antigravity-cli", "antigravity-unified-session"),
		},
		Backend: keyring.NewDefaultBackend(filepath.Join(homeDir, "vault")),
		Desktop: desktop.NewDefaultManager(),
	}
}

func (s *Store) configPath() string {
	return filepath.Join(s.HomeDir, "config.json")
}

func (s *Store) backupsDir() string {
	return filepath.Join(s.HomeDir, "backups")
}

func (s *Store) opLockPath() string {
	return filepath.Join(s.HomeDir, "operation.lock")
}

// acquireOpLock serializes mutating account operations across both goroutines and OS processes.
// Lock order is strictly opLock -> s.mu.
func (s *Store) acquireOpLock() (func(), error) {
	s.opMu.Lock()
	fl, err := lockOpFile(s.opLockPath(), false)
	if err != nil {
		s.opMu.Unlock()
		return nil, err
	}
	return func() {
		fl.Release()
		s.opMu.Unlock()
	}, nil
}

// tryOpLock attempts a non-blocking cross-process lock for background WatchTick calls.
func (s *Store) tryOpLock() (func(), bool, error) {
	if !s.opMu.TryLock() {
		return nil, false, nil
	}
	fl, err := lockOpFile(s.opLockPath(), true)
	if err != nil {
		s.opMu.Unlock()
		if errors.Is(err, errLockBusy) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() {
		fl.Release()
		s.opMu.Unlock()
	}, true, nil
}

// LoadConfig reads config.json, returning defaults if it does not exist yet.
func (s *Store) LoadConfig() (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadConfigLocked()
}

func (s *Store) loadConfigLocked() (Config, error) {
	raw, err := os.ReadFile(s.configPath())
	if errors.Is(err, os.ErrNotExist) {
		return defaultConfig(), nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read config.json: %w", err)
	}
	cfg := defaultConfig()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config.json: %w", err)
	}
	if cfg.Accounts == nil {
		cfg.Accounts = []Account{}
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if cfg.Settings.Language == "" {
		cfg.Settings.Language = "auto"
	}
	return cfg, nil
}

func (s *Store) saveConfigLocked(cfg Config) error {
	if err := os.MkdirAll(s.HomeDir, 0o700); err != nil {
		return err
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return desktop.WriteFileAtomic(s.configPath(), out, 0o600)
}

// UpdateSettings atomically updates user preferences in config.json.
func (s *Store) UpdateSettings(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.loadConfigLocked()
	if err != nil {
		return Settings{}, err
	}
	fn(&cfg.Settings)
	if err := s.saveConfigLocked(cfg); err != nil {
		return Settings{}, err
	}
	return cfg.Settings, nil
}

// LiveState represents the currently signed-in live Antigravity credential.
type LiveState struct {
	Raw         []byte
	Identity    *token.Identity
	LastWritten time.Time
	FromFile    bool
	Slot        keyring.LiveSlot
}

// ReadLiveState reads and parses the live Antigravity credential offline.
func (s *Store) ReadLiveState() (*LiveState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLiveLocked()
}

func (s *Store) fallbackFilesForSlot(slot keyring.LiveSlot) []string {
	if slot == keyring.SlotUnified {
		return []string{s.CLIUnifiedTokenFile, s.DesktopUnifiedTokenFile}
	}
	return []string{s.CLITokenFile, s.DesktopTokenFile}
}

func oppositeSlot(slot keyring.LiveSlot) keyring.LiveSlot {
	if slot == keyring.SlotUnified {
		return keyring.SlotLegacy
	}
	return keyring.SlotUnified
}

func slotForCredential(id *token.Identity, acct *Account) keyring.LiveSlot {
	if id != nil && id.Unified {
		return keyring.SlotUnified
	}
	if acct != nil && acct.Unified {
		return keyring.SlotUnified
	}
	return keyring.SlotLegacy
}

func (s *Store) readLiveSlotLocked(slot keyring.LiveSlot) (*LiveState, error) {
	blob, lw, err := s.Backend.ReadLiveSlot(slot)
	if err == nil && len(bytes.TrimSpace(blob)) > 0 {
		_, id, pErr := token.Parse(blob)
		if pErr != nil {
			return nil, fmt.Errorf("parse live %s credential: %w", slot, pErr)
		}
		return &LiveState{Raw: blob, Identity: id, LastWritten: lw, Slot: slot}, nil
	}
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return nil, err
	}

	for _, p := range s.fallbackFilesForSlot(slot) {
		if p == "" {
			continue
		}
		raw, fErr := os.ReadFile(p)
		if fErr != nil || len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		_, id, pErr := token.Parse(raw)
		if pErr != nil {
			continue
		}
		var mt time.Time
		if info, sErr := os.Stat(p); sErr == nil {
			mt = info.ModTime().UTC()
		}
		return &LiveState{Raw: raw, Identity: id, LastWritten: mt, FromFile: true, Slot: slot}, nil
	}
	return nil, ErrNoLiveCred
}

func (s *Store) readLiveLocked() (*LiveState, error) {
	// Antigravity 2.40+ / agy 1.5+ prioritizes the unified credential slot
	// (gemini:antigravity-unified) whenever present, falling back to legacy
	// (gemini:antigravity) for unmigrated or older installations.
	if live, err := s.readLiveSlotLocked(keyring.SlotUnified); err == nil {
		return live, nil
	} else if !errors.Is(err, ErrNoLiveCred) {
		return nil, err
	}
	return s.readLiveSlotLocked(keyring.SlotLegacy)
}

// CaptureLive captures the currently signed-in account into the managed vault.
func (s *Store) CaptureLive(alias string) (acct Account, created bool, err error) {
	unlockOp, err := s.acquireOpLock()
	if err != nil {
		return Account{}, false, err
	}
	defer unlockOp()

	s.mu.Lock()
	defer s.mu.Unlock()

	live, err := s.readLiveLocked()
	if err != nil {
		return Account{}, false, err
	}
	return s.upsertFromLiveLocked(live, alias, true, true)
}

func (s *Store) upsertFromLiveLocked(live *LiveState, alias string, forcePin bool, clearDismissed bool) (Account, bool, error) {
	cfg, err := s.loadConfigLocked()
	if err != nil {
		return Account{}, false, err
	}

	isUnified := live.Identity.Unified || live.Slot == keyring.SlotUnified
	idx := findByID(cfg.Accounts, live.Identity.AccountID)
	var migratedFromID string
	if idx < 0 && live.Identity.Email != "" {
		if matchIdx := findByEmailAndScope(cfg.Accounts, live.Identity.Email, live.Identity.AuthMethod, live.Identity.ProjectID); matchIdx >= 0 {
			idx = matchIdx
			migratedFromID = cfg.Accounts[idx].ID
		}
	}

	alias = strings.TrimSpace(alias)
	if alias != "" {
		selfID := live.Identity.AccountID
		if migratedFromID != "" {
			selfID = migratedFromID
		}
		if err := validateAliasAvailable(cfg.Accounts, alias, selfID); err != nil {
			return Account{}, false, err
		}
	}

	if err := s.Backend.WriteVault(live.Identity.AccountID, live.Raw); err != nil {
		return Account{}, false, fmt.Errorf("save credential to vault: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	created := idx < 0
	if created {
		acct := Account{
			ID:         live.Identity.AccountID,
			Email:      live.Identity.Email,
			Alias:      alias,
			AuthMethod: live.Identity.AuthMethod,
			Unified:    isUnified,
			ProjectID:  live.Identity.ProjectID,
			Region:     live.Identity.Region,
			AddedAt:    now,
			LastUsedAt: now,
		}
		cfg.Accounts = append(cfg.Accounts, acct)
		idx = len(cfg.Accounts) - 1
	} else {
		cfg.Accounts[idx].ID = live.Identity.AccountID
		if live.Identity.Email != "" {
			cfg.Accounts[idx].Email = live.Identity.Email
		}
		cfg.Accounts[idx].AuthMethod = live.Identity.AuthMethod
		cfg.Accounts[idx].Unified = isUnified
		cfg.Accounts[idx].ProjectID = live.Identity.ProjectID
		cfg.Accounts[idx].Region = live.Identity.Region
		if alias != "" {
			cfg.Accounts[idx].Alias = alias
		}
		cfg.Accounts[idx].LastUsedAt = now
		if migratedFromID != "" && cfg.PinnedID == migratedFromID {
			cfg.PinnedID = live.Identity.AccountID
		}
	}

	if clearDismissed {
		cfg.DismissedIDs = removeID(cfg.DismissedIDs, cfg.Accounts[idx].ID)
		if migratedFromID != "" {
			cfg.DismissedIDs = removeID(cfg.DismissedIDs, migratedFromID)
		}
	}
	if forcePin || cfg.PinnedID == "" {
		cfg.PinnedID = cfg.Accounts[idx].ID
	}
	if err := s.saveConfigLocked(cfg); err != nil {
		return Account{}, false, err
	}
	if migratedFromID != "" && migratedFromID != live.Identity.AccountID {
		_ = s.Backend.DeleteVault(migratedFromID)
	}
	return cfg.Accounts[idx], created, nil
}

// SwitchOptions controls how Switch applies the selected account.
type SwitchOptions struct {
	RelaunchDesktop *bool
	CLIOnly         bool
	Force           bool
	StopTimeout     time.Duration
}

// SwitchResult describes what happened during Switch, reporting each sync step separately.
type SwitchResult struct {
	Account             Account
	AlreadyActive       bool
	CredentialSwitched  bool
	CLISettingsSynced   bool
	CLISettingsErr      error
	DesktopWasRunning   bool
	DesktopRelaunched   bool
	DesktopNeedsRestart bool
	DesktopSynced       bool
	DesktopSyncErr      error
	DesktopRelaunchErr  error
	SyncedPreviousEmail string
}

// HasPartialFailure reports whether the live credential switched cleanly but a secondary sync step failed.
func (r *SwitchResult) HasPartialFailure() bool {
	return r != nil && (r.CLISettingsErr != nil || r.DesktopSyncErr != nil || r.DesktopRelaunchErr != nil)
}

// Switch switches the live Antigravity CLI & Desktop credentials to the selected account.
func (s *Store) Switch(selector string, opts SwitchOptions) (*SwitchResult, error) {
	unlockOp, err := s.acquireOpLock()
	if err != nil {
		return nil, err
	}
	defer unlockOp()

	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigLocked()
	if err != nil {
		return nil, err
	}
	if len(cfg.Accounts) == 0 {
		return nil, ErrNoAccounts
	}

	live, liveErr := s.readLiveLocked()
	var currentID string
	if liveErr == nil && live != nil {
		currentID = live.Identity.AccountID
	} else {
		currentID = cfg.PinnedID
	}

	idx, err := ResolveIndex(cfg.Accounts, selector, currentID)
	if err != nil {
		return nil, err
	}
	target := cfg.Accounts[idx]

	// Re-selecting the already-active account must not overwrite refreshed live tokens with
	// an older vault snapshot or trigger an unnecessary Desktop restart unless Force is set.
	if !opts.Force && liveErr == nil && live != nil && live.Identity.AccountID == target.ID {
		if err := s.Backend.WriteVault(target.ID, live.Raw); err != nil {
			return nil, fmt.Errorf("refresh saved snapshot for %s: %w", target.Label(false), err)
		}
		if live.Identity.Email != "" {
			cfg.Accounts[idx].Email = live.Identity.Email
		}
		cfg.Accounts[idx].AuthMethod = live.Identity.AuthMethod
		cfg.Accounts[idx].Unified = live.Identity.Unified || live.Slot == keyring.SlotUnified
		cfg.Accounts[idx].ProjectID = live.Identity.ProjectID
		cfg.Accounts[idx].Region = live.Identity.Region
		cfg.Accounts[idx].LastUsedAt = time.Now().UTC().Format(time.RFC3339)
		cfg.DismissedIDs = removeID(cfg.DismissedIDs, target.ID)
		cfg.PinnedID = target.ID
		if err := s.saveConfigLocked(cfg); err != nil {
			return nil, err
		}
		return &SwitchResult{
			Account:       cfg.Accounts[idx],
			AlreadyActive: true,
		}, nil
	}

	targetBlob, err := s.Backend.ReadVault(target.ID)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return nil, fmt.Errorf("saved credential for %s is missing; re-capture it", target.Label(false))
		}
		return nil, fmt.Errorf("read vault for %s: %w", target.Label(false), err)
	}
	_, targetID, err := token.Parse(targetBlob)
	if err != nil {
		return nil, fmt.Errorf("stored credential for %s is invalid: %w", target.Label(false), err)
	}

	res := &SwitchResult{Account: target}

	// 1. Back up the currently live credential and fail fast if recoverability cannot be guaranteed.
	var prevLiveRaw []byte
	var prevLiveSlot keyring.LiveSlot
	var otherLiveRaw []byte
	var otherLiveSlot keyring.LiveSlot
	if liveErr == nil && live != nil {
		prevLiveRaw = append([]byte(nil), live.Raw...)
		prevLiveSlot = live.Slot
		if err := s.backupLiveLocked(prevLiveRaw); err != nil {
			return nil, fmt.Errorf("pre-switch backup failed (switch aborted to protect current login): %w", err)
		}
		if prevIdx := findByID(cfg.Accounts, live.Identity.AccountID); prevIdx >= 0 && live.Identity.AccountID != target.ID {
			if err := s.Backend.WriteVault(live.Identity.AccountID, prevLiveRaw); err == nil {
				res.SyncedPreviousEmail = cfg.Accounts[prevIdx].Email
			}
		}
		// Also back up the inactive opposite slot if present so clearing it never risks credential loss.
		if other, oErr := s.readLiveSlotLocked(oppositeSlot(live.Slot)); oErr == nil && other != nil && len(other.Raw) > 0 {
			otherLiveRaw = append([]byte(nil), other.Raw...)
			otherLiveSlot = other.Slot
			if !bytes.Equal(otherLiveRaw, prevLiveRaw) {
				if err := s.backupLiveLocked(otherLiveRaw); err != nil {
					return nil, fmt.Errorf("pre-switch secondary slot backup failed (switch aborted): %w", err)
				}
			}
		}
	}

	// 2. Desktop process management.
	relaunchDesktop := cfg.Settings.RelaunchDesktop
	if opts.RelaunchDesktop != nil {
		relaunchDesktop = *opts.RelaunchDesktop
	}
	stopTimeout := opts.StopTimeout
	if stopTimeout <= 0 {
		stopTimeout = 5 * time.Second
	}

	desktopRunning := false
	desktopStopped := false
	if !opts.CLIOnly && s.Desktop != nil && s.Desktop.DesktopInstalled() {
		running, rErr := s.Desktop.IsRunning()
		if rErr == nil && running {
			desktopRunning = true
			res.DesktopWasRunning = true
			if relaunchDesktop {
				wasRun, stopErr := s.Desktop.StopGracefully(stopTimeout)
				if stopErr != nil {
					return nil, fmt.Errorf("could not close Antigravity Desktop cleanly before switching: %w", stopErr)
				}
				desktopStopped = wasRun
			} else {
				res.DesktopNeedsRestart = true
			}
		}
	}

	// 3. Write live credential to the target slot and clear the opposite slot (automatic rollback on failure).
	targetSlot := slotForCredential(targetID, &target)
	if err := s.writeLiveAllLocked(targetSlot, targetBlob); err != nil {
		if len(prevLiveRaw) > 0 {
			_ = s.writeLiveAllLocked(prevLiveSlot, prevLiveRaw)
			if len(otherLiveRaw) > 0 {
				_ = s.writeLiveSlotOnlyLocked(otherLiveSlot, otherLiveRaw)
			}
		}
		if desktopStopped {
			_ = s.Desktop.Relaunch()
		}
		return nil, fmt.Errorf("write live credential: %w", err)
	}
	res.CredentialSwitched = true

	// 4. Sync CLI settings.json (track result explicitly instead of ignoring failures).
	if s.Desktop != nil {
		if err := s.Desktop.SyncCLISettings(targetID.AuthMethod, targetID.ProjectID, targetID.Region); err != nil {
			res.CLISettingsErr = err
		} else {
			res.CLISettingsSynced = true
		}
	}

	// 5. Sync Desktop metadata safely when Desktop is stopped.
	if !opts.CLIOnly && s.Desktop != nil && s.Desktop.DesktopInstalled() && (!desktopRunning || desktopStopped) {
		if err := s.Desktop.SyncDesktopState(targetID.Email, targetID.AuthMethod == token.AuthMethodGCP); err != nil {
			res.DesktopSyncErr = err
		} else {
			res.DesktopSynced = true
		}
	}

	// 6. Update config metadata & pin chosen account.
	cfg.Accounts[idx].LastUsedAt = time.Now().UTC().Format(time.RFC3339)
	if targetID.Email != "" {
		cfg.Accounts[idx].Email = targetID.Email
	}
	cfg.Accounts[idx].Unified = targetSlot == keyring.SlotUnified
	cfg.DismissedIDs = removeID(cfg.DismissedIDs, target.ID)
	cfg.PinnedID = target.ID
	if err := s.saveConfigLocked(cfg); err != nil {
		return res, err
	}
	res.Account = cfg.Accounts[idx]

	// 7. Relaunch Desktop if we closed it.
	if desktopStopped && relaunchDesktop && s.Desktop != nil {
		if err := s.Desktop.Relaunch(); err != nil {
			res.DesktopNeedsRestart = true
			res.DesktopRelaunchErr = err
		} else {
			res.DesktopRelaunched = true
		}
	}

	return res, nil
}

// AddViaOfficialLogin safely backs up the active slot, clears it temporarily,
// invokes launchOfficial (official agy binary), captures the newly signed-in account,
// verifies the active live slot, and restores the previous slot if cancelled or failed.
// Holds the cross-process operation lock for the entire login flow so background WatchTick
// cannot restore a previously pinned account mid-login.
func (s *Store) AddViaOfficialLogin(alias string, launchOfficial func() error) (Account, error) {
	unlockOp, err := s.acquireOpLock()
	if err != nil {
		return Account{}, err
	}
	defer unlockOp()

	s.mu.Lock()
	cfg, err := s.loadConfigLocked()
	if err != nil {
		s.mu.Unlock()
		return Account{}, err
	}
	alias = strings.TrimSpace(alias)
	if alias != "" {
		if err := validateAliasAvailable(cfg.Accounts, alias, ""); err != nil {
			s.mu.Unlock()
			return Account{}, err
		}
	}

	prevLive, prevErr := s.readLiveLocked()
	var prevRaw []byte
	var prevSlot keyring.LiveSlot
	var otherRaw []byte
	var otherSlot keyring.LiveSlot
	if prevErr == nil && prevLive != nil {
		prevRaw = append([]byte(nil), prevLive.Raw...)
		prevSlot = prevLive.Slot
		if err := s.backupLiveLocked(prevRaw); err != nil {
			s.mu.Unlock()
			return Account{}, fmt.Errorf("pre-login backup failed (aborted to protect current login): %w", err)
		}
		if idx := findByID(cfg.Accounts, prevLive.Identity.AccountID); idx >= 0 {
			_ = s.Backend.WriteVault(prevLive.Identity.AccountID, prevRaw)
		}
		if other, oErr := s.readLiveSlotLocked(oppositeSlot(prevLive.Slot)); oErr == nil && other != nil && len(other.Raw) > 0 {
			otherRaw = append([]byte(nil), other.Raw...)
			otherSlot = other.Slot
			if !bytes.Equal(otherRaw, prevRaw) {
				if err := s.backupLiveLocked(otherRaw); err != nil {
					s.mu.Unlock()
					return Account{}, fmt.Errorf("pre-login secondary slot backup failed (aborted): %w", err)
				}
			}
		}
	}

	restorePrev := func() {
		if len(prevRaw) > 0 {
			_ = s.writeLiveAllLocked(prevSlot, prevRaw)
			if len(otherRaw) > 0 {
				_ = s.writeLiveSlotOnlyLocked(otherSlot, otherRaw)
			}
		}
	}

	if err := s.clearLiveAllLocked(); err != nil {
		s.mu.Unlock()
		return Account{}, fmt.Errorf("clear live slot before login: %w", err)
	}
	s.mu.Unlock()

	launchErr := launchOfficial()

	s.mu.Lock()
	defer s.mu.Unlock()

	after, afterErr := s.readLiveLocked()
	if launchErr != nil || afterErr != nil || after == nil {
		restorePrev()
		if launchErr != nil {
			return Account{}, fmt.Errorf("official agy sign-in failed: %w", launchErr)
		}
		return Account{}, ErrLoginAborted
	}

	acct, _, err := s.upsertFromLiveLocked(after, alias, true, true)
	if err != nil {
		restorePrev()
		return Account{}, err
	}

	// Verify the active live account still matches the newly captured account before reporting success.
	verifyLive, vErr := s.readLiveLocked()
	if vErr != nil || verifyLive == nil || verifyLive.Identity.AccountID != acct.ID {
		return Account{}, fmt.Errorf("active account changed unexpectedly while completing sign-in (expected %s)", acct.Email)
	}

	if s.Desktop != nil {
		if syncErr := s.Desktop.SyncCLISettings(after.Identity.AuthMethod, after.Identity.ProjectID, after.Identity.Region); syncErr != nil {
			return acct, fmt.Errorf("account %s saved, but CLI settings sync failed (run `agysw use %s --force` to retry): %w", acct.Label(false), acct.ID, syncErr)
		}
	}
	return acct, nil
}

// SetAlias sets or clears the alias of a saved account.
func (s *Store) SetAlias(selector, alias string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigLocked()
	if err != nil {
		return Account{}, err
	}
	idx, err := ResolveIndex(cfg.Accounts, selector, cfg.PinnedID)
	if err != nil {
		return Account{}, err
	}
	alias = strings.TrimSpace(alias)
	if alias != "" {
		if err := validateAliasAvailable(cfg.Accounts, alias, cfg.Accounts[idx].ID); err != nil {
			return Account{}, err
		}
	}
	cfg.Accounts[idx].Alias = alias
	if err := s.saveConfigLocked(cfg); err != nil {
		return Account{}, err
	}
	return cfg.Accounts[idx], nil
}

// Remove deletes an account from the managed vault without touching live sessions,
// and records its ID in dismissed_ids so background WatchTick will not auto-reimport it.
func (s *Store) Remove(selector string) (Account, error) {
	unlockOp, err := s.acquireOpLock()
	if err != nil {
		return Account{}, err
	}
	defer unlockOp()

	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigLocked()
	if err != nil {
		return Account{}, err
	}
	idx, err := ResolveIndex(cfg.Accounts, selector, cfg.PinnedID)
	if err != nil {
		return Account{}, err
	}
	removed := cfg.Accounts[idx]
	if err := s.Backend.DeleteVault(removed.ID); err != nil {
		return Account{}, fmt.Errorf("delete vault secret: %w", err)
	}
	cfg.Accounts = append(cfg.Accounts[:idx], cfg.Accounts[idx+1:]...)
	if cfg.PinnedID == removed.ID {
		cfg.PinnedID = ""
	}
	cfg.DismissedIDs = addUniqueID(cfg.DismissedIDs, removed.ID)
	if err := s.saveConfigLocked(cfg); err != nil {
		return Account{}, err
	}
	return removed, nil
}

// SetPinned pins a specific account and enables keep_pinned.
func (s *Store) SetPinned(selector string) (Account, error) {
	unlockOp, err := s.acquireOpLock()
	if err != nil {
		return Account{}, err
	}
	defer unlockOp()

	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigLocked()
	if err != nil {
		return Account{}, err
	}
	idx, err := ResolveIndex(cfg.Accounts, selector, cfg.PinnedID)
	if err != nil {
		return Account{}, err
	}
	cfg.PinnedID = cfg.Accounts[idx].ID
	cfg.Settings.KeepPinned = true
	if err := s.saveConfigLocked(cfg); err != nil {
		return Account{}, err
	}
	return cfg.Accounts[idx], nil
}

// WatchState tracks previous local keyring state for background watchers.
type WatchState struct {
	Initialized bool
	Present     bool
	Slot        keyring.LiveSlot
	LastWritten time.Time
	Fingerprint string
}

// WatchEvent describes a local credential event handled by WatchTick.
type WatchEvent struct {
	Kind    string // "imported", "followed", "restored", "refreshed"
	Account Account
}

// WatchTick checks the live OS keyring purely locally (zero network).
// Skips cleanly if another mutating operation (such as add or switch) holds the cross-process lock.
func (s *Store) WatchTick(state *WatchState) (*WatchEvent, error) {
	unlockOp, acquired, err := s.tryOpLock()
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, nil
	}
	defer unlockOp()

	s.mu.Lock()
	defer s.mu.Unlock()

	live, err := s.readLiveLocked()
	if errors.Is(err, ErrNoLiveCred) {
		state.Initialized = true
		state.Present = false
		state.Slot = ""
		state.LastWritten = time.Time{}
		state.Fingerprint = ""
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	if !state.Initialized {
		state.Initialized = true
		state.Present = true
		state.Slot = live.Slot
		state.LastWritten = live.LastWritten
		state.Fingerprint = live.Identity.Fingerprint
		return nil, nil
	}

	if state.Present && state.Slot == live.Slot && live.LastWritten.Equal(state.LastWritten) && live.Identity.Fingerprint == state.Fingerprint {
		return nil, nil
	}

	wasAbsent := !state.Present
	state.Present = true
	state.Slot = live.Slot
	state.LastWritten = live.LastWritten
	state.Fingerprint = live.Identity.Fingerprint

	cfg, err := s.loadConfigLocked()
	if err != nil {
		return nil, err
	}

	idx := findByID(cfg.Accounts, live.Identity.AccountID)
	if idx < 0 && live.Identity.Email != "" {
		if matchIdx := findByEmailAndScope(cfg.Accounts, live.Identity.Email, live.Identity.AuthMethod, live.Identity.ProjectID); matchIdx >= 0 {
			if _, _, upErr := s.upsertFromLiveLocked(live, "", false, false); upErr != nil {
				return nil, upErr
			}
			cfg, err = s.loadConfigLocked()
			if err != nil {
				return nil, err
			}
			idx = findByID(cfg.Accounts, live.Identity.AccountID)
		}
	}
	if idx < 0 {
		// Respect user's explicit removal until they manually run capture or add again.
		if containsID(cfg.DismissedIDs, live.Identity.AccountID) {
			return nil, nil
		}
		acct, _, upErr := s.upsertFromLiveLocked(live, "", true, false)
		if upErr != nil {
			return nil, upErr
		}
		return &WatchEvent{Kind: "imported", Account: acct}, nil
	}

	_ = s.Backend.WriteVault(live.Identity.AccountID, live.Raw)
	isUnified := live.Identity.Unified || live.Slot == keyring.SlotUnified
	if cfg.Accounts[idx].Unified != isUnified {
		cfg.Accounts[idx].Unified = isUnified
		_ = s.saveConfigLocked(cfg)
	}

	if wasAbsent {
		cfg.PinnedID = cfg.Accounts[idx].ID
		_ = s.saveConfigLocked(cfg)
		return &WatchEvent{Kind: "followed", Account: cfg.Accounts[idx]}, nil
	}

	if cfg.Settings.KeepPinned && cfg.PinnedID != "" && cfg.PinnedID != live.Identity.AccountID {
		pinIdx := findByID(cfg.Accounts, cfg.PinnedID)
		if pinIdx >= 0 {
			if pinBlob, vErr := s.Backend.ReadVault(cfg.PinnedID); vErr == nil {
				_, pinID, _ := token.Parse(pinBlob)
				pinSlot := slotForCredential(pinID, &cfg.Accounts[pinIdx])
				if wErr := s.writeLiveAllLocked(pinSlot, pinBlob); wErr == nil {
					if newLive, rErr := s.readLiveLocked(); rErr == nil {
						state.Slot = newLive.Slot
						state.LastWritten = newLive.LastWritten
						state.Fingerprint = newLive.Identity.Fingerprint
					}
					return &WatchEvent{Kind: "restored", Account: cfg.Accounts[pinIdx]}, nil
				}
			}
		}
	}

	return &WatchEvent{Kind: "refreshed", Account: cfg.Accounts[idx]}, nil
}

func (s *Store) ensureUnifiedSessionFlagLocked() error {
	if len(s.UnifiedSessionFlagFiles) == 0 || s.UnifiedSessionFlagFiles[0] == "" {
		return nil
	}
	p := s.UnifiedSessionFlagFiles[0]
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return desktop.WriteFileAtomic(p, []byte{}, 0o600)
}

func (s *Store) removeUnifiedSessionFlagsLocked() error {
	for _, p := range s.UnifiedSessionFlagFiles {
		if p == "" {
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Store) writeLiveSlotOnlyLocked(slot keyring.LiveSlot, blob []byte) error {
	err := s.Backend.WriteLiveSlot(slot, blob)
	wroteKeyring := err == nil
	if err != nil && !errors.Is(err, keyring.ErrNotFound) && !errors.Is(err, keyring.ErrDataTooBig) {
		return err
	}

	files := s.fallbackFilesForSlot(slot)
	wroteFallback := false
	for i, p := range files {
		if p == "" {
			continue
		}
		_, statErr := os.Stat(p)
		if statErr == nil || (!wroteKeyring && i == 0) {
			if fErr := desktop.WriteFileAtomic(p, blob, 0o600); fErr == nil {
				wroteFallback = true
			} else if !wroteKeyring {
				return fErr
			}
		}
	}
	if !wroteKeyring && !wroteFallback {
		return fmt.Errorf("could not write live %s credential to keyring or fallback file: %w", slot, err)
	}
	if slot == keyring.SlotUnified {
		_ = s.ensureUnifiedSessionFlagLocked()
	}
	return nil
}

func (s *Store) clearLiveSlotLocked(slot keyring.LiveSlot) error {
	if err := s.Backend.DeleteLiveSlot(slot); err != nil {
		return err
	}
	for _, p := range s.fallbackFilesForSlot(slot) {
		if p == "" {
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if slot == keyring.SlotUnified {
		if err := s.removeUnifiedSessionFlagsLocked(); err != nil {
			return err
		}
	}
	return nil
}

// writeLiveAllLocked writes blob to the target slot first, then clears the opposite slot
// so Antigravity 2.40+ / agy 1.5+ never sees a stale credential in the other slot.
func (s *Store) writeLiveAllLocked(slot keyring.LiveSlot, blob []byte) error {
	if err := s.writeLiveSlotOnlyLocked(slot, blob); err != nil {
		return err
	}
	if err := s.clearLiveSlotLocked(oppositeSlot(slot)); err != nil {
		return fmt.Errorf("clear opposite %s credential slot: %w", oppositeSlot(slot), err)
	}
	return nil
}

func (s *Store) clearLiveAllLocked() error {
	if err := s.clearLiveSlotLocked(keyring.SlotUnified); err != nil {
		return err
	}
	return s.clearLiveSlotLocked(keyring.SlotLegacy)
}

func (s *Store) backupLiveLocked(raw []byte) error {
	if len(raw) == 0 {
		return nil
	}
	payload, err := s.Backend.ProtectBackup(raw)
	if err != nil {
		return err
	}
	dir := s.backupsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ext := s.Backend.BackupExtension()
	if ext == "" {
		ext = ".bak"
	}
	name := fmt.Sprintf("live-%s%s", time.Now().UTC().Format("20060102T150405.000000000Z"), ext)
	if err := desktop.WriteFileAtomic(filepath.Join(dir, name), payload, 0o600); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "live-") {
			names = append(names, e.Name())
		}
	}
	if len(names) <= backupRetention {
		return nil
	}
	sort.Strings(names)
	for _, old := range names[:len(names)-backupRetention] {
		_ = os.Remove(filepath.Join(dir, old))
	}
	return nil
}

// ResolveIndex resolves a selector (1-based index, alias, email, ID, "next", or unique prefix).
func ResolveIndex(accounts []Account, selector, currentID string) (int, error) {
	if len(accounts) == 0 {
		return -1, ErrNoAccounts
	}
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return -1, errors.New("account selector is required")
	}
	if n, err := strconv.Atoi(sel); err == nil {
		if n < 1 || n > len(accounts) {
			return -1, fmt.Errorf("no account #%d (have %d)", n, len(accounts))
		}
		return n - 1, nil
	}
	low := strings.ToLower(sel)
	if low == "next" || low == "other" {
		curIdx := findByID(accounts, currentID)
		return (curIdx + 1) % len(accounts), nil
	}
	for i, a := range accounts {
		if strings.EqualFold(a.ID, sel) || strings.EqualFold(a.Email, sel) || (a.Alias != "" && strings.EqualFold(a.Alias, sel)) {
			return i, nil
		}
	}
	var hits []int
	for i, a := range accounts {
		if strings.HasPrefix(strings.ToLower(a.Email), low) ||
			strings.HasPrefix(strings.ToLower(a.Alias), low) ||
			strings.HasPrefix(strings.ToLower(a.ID), low) {
			hits = append(hits, i)
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	if len(hits) > 1 {
		return -1, fmt.Errorf("%q matches %d accounts; be more specific", sel, len(hits))
	}
	return -1, fmt.Errorf("no saved account matches %q", sel)
}

func findByID(accounts []Account, id string) int {
	if id == "" {
		return -1
	}
	for i, a := range accounts {
		if a.ID == id {
			return i
		}
	}
	return -1
}

func findByEmailAndScope(accounts []Account, email, authMethod, projectID string) int {
	if strings.TrimSpace(email) == "" {
		return -1
	}
	for i, a := range accounts {
		if strings.EqualFold(a.Email, email) && a.AuthMethod == authMethod && a.ProjectID == projectID {
			return i
		}
	}
	return -1
}

func containsID(ids []string, id string) bool {
	if id == "" {
		return false
	}
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func addUniqueID(ids []string, id string) []string {
	if id == "" || containsID(ids, id) {
		return ids
	}
	return append(ids, id)
}

func removeID(ids []string, id string) []string {
	if id == "" || len(ids) == 0 {
		return ids
	}
	out := ids[:0]
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func validateAliasAvailable(accounts []Account, alias, selfID string) error {
	reserved := map[string]bool{
		"next": true, "other": true, "ls": true, "list": true, "add": true,
		"capture": true, "import": true, "use": true, "switch": true,
		"alias": true, "rm": true, "remove": true, "status": true, "pin": true,
		"lang": true, "language": true, "tray": true,
	}
	if reserved[strings.ToLower(alias)] {
		return fmt.Errorf("alias %q is a reserved command name", alias)
	}
	if _, err := strconv.Atoi(alias); err == nil {
		return fmt.Errorf("alias %q cannot be a plain number", alias)
	}
	for _, a := range accounts {
		if a.ID != selfID && a.Alias != "" && strings.EqualFold(a.Alias, alias) {
			return fmt.Errorf("alias %q is already used by %s", alias, a.Email)
		}
	}
	return nil
}
