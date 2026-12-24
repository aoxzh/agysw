package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agysw/internal/desktop"
	"agysw/internal/i18n"
	"agysw/internal/store"
	"agysw/internal/updater"
)

type guiStateSnapshot struct {
	Version          string          `json:"version"`
	Lang             i18n.Lang       `json:"lang"`
	ConfigDir        string          `json:"config_dir"`
	LiveID           string          `json:"live_id"`
	LiveEmail        string          `json:"live_email"`
	LiveSlot         string          `json:"live_slot,omitempty"`
	LiveUnknown      bool            `json:"live_unknown"`
	PinnedID         string          `json:"pinned_id"`
	Settings         store.Settings  `json:"settings"`
	DesktopInstalled bool            `json:"desktop_installed"`
	DesktopRunning   bool            `json:"desktop_running"`
	Accounts         []store.Account `json:"accounts"`
}

func cmdStateJSON(st *store.Store) error {
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	live, liveErr := st.ReadLiveState()
	var liveID, liveEmail, liveSlot string
	liveUnknown := false
	if liveErr == nil && live != nil {
		liveID = live.Identity.AccountID
		liveEmail = live.Identity.Email
		liveSlot = string(live.Slot)
		known := false
		for _, a := range cfg.Accounts {
			if a.ID == liveID {
				known = true
				break
			}
		}
		liveUnknown = !known && liveEmail != ""
	}
	deskInstalled := false
	deskRunning := false
	if st.Desktop != nil {
		deskInstalled = st.Desktop.DesktopInstalled()
		if deskInstalled {
			deskRunning, _ = st.Desktop.IsRunning()
		}
	}

	snap := guiStateSnapshot{
		Version:          version,
		Lang:             i18n.Resolve(cfg.Settings.Language),
		ConfigDir:        st.HomeDir,
		LiveID:           liveID,
		LiveEmail:        liveEmail,
		LiveSlot:         liveSlot,
		LiveUnknown:      liveUnknown,
		PinnedID:         cfg.PinnedID,
		Settings:         cfg.Settings,
		DesktopInstalled: deskInstalled,
		DesktopRunning:   deskRunning,
		Accounts:         cfg.Accounts,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(snap)
}

func cmdConfig(st *store.Store, lang i18n.Lang, args []string) error {
	if len(args) != 3 || strings.ToLower(args[0]) != "set" {
		return errors.New(i18n.Pick(lang,
			"usage: agysw config set <keep_pinned|relaunch_desktop|mask_emails|language> <value>",
			"用法: agysw config set <keep_pinned|relaunch_desktop|mask_emails|language> <值>",
		))
	}
	key := strings.ToLower(strings.TrimSpace(args[1]))
	val := strings.ToLower(strings.TrimSpace(args[2]))
	parseBool := func(v string) (bool, error) {
		switch v {
		case "true", "1", "on", "yes":
			return true, nil
		case "false", "0", "off", "no":
			return false, nil
		default:
			return false, fmt.Errorf("invalid boolean value %q", v)
		}
	}

	var updateErr error
	_, err := st.UpdateSettings(func(s *store.Settings) {
		switch key {
		case "keep_pinned":
			b, e := parseBool(val)
			if e != nil {
				updateErr = e
				return
			}
			s.KeepPinned = b
		case "relaunch_desktop":
			b, e := parseBool(val)
			if e != nil {
				updateErr = e
				return
			}
			s.RelaunchDesktop = b
		case "mask_emails":
			b, e := parseBool(val)
			if e != nil {
				updateErr = e
				return
			}
			s.MaskEmails = b
		case "language":
			if val != "auto" && val != "en" && val != "zh" {
				updateErr = errors.New("language must be auto, en, or zh")
				return
			}
			s.Language = val
		default:
			updateErr = fmt.Errorf("unknown setting key %q", key)
		}
	})
	if updateErr != nil {
		return updateErr
	}
	return err
}

func cmdWatchOnce(st *store.Store) error {
	wsPath := filepath.Join(st.HomeDir, "watch_state.json")
	var ws store.WatchState
	if raw, err := os.ReadFile(wsPath); err == nil {
		_ = json.Unmarshal(raw, &ws)
	}
	ev, err := st.WatchTick(&ws)
	if data, mErr := json.Marshal(ws); mErr == nil {
		_ = desktop.WriteFileAtomic(wsPath, data, 0o600)
	}
	if err != nil {
		return err
	}
	if ev == nil {
		fmt.Println("{}")
		return nil
	}
	return json.NewEncoder(os.Stdout).Encode(ev)
}

func cmdUpdate(lang i18n.Lang, args []string) error {
	checkOnly := hasFlag(args, "--check")
	autoYes := hasFlag(args, "--yes") || hasFlag(args, "-y")
	asJSON := hasFlag(args, "--json")

	info, err := updater.Check(version)
	if err != nil {
		return err
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(info)
	}

	if !info.Available {
		fmt.Printf(i18n.Pick(lang,
			"Already up to date (v%s).\n",
			"当前已是最新版本 (v%s)。\n",
		), info.CurrentVersion)
		return nil
	}

	fmt.Printf(i18n.Pick(lang,
		"New version available: v%s (current: v%s)\nRelease: %s\n",
		"发现新版本: v%s（当前: v%s）\n发布页: %s\n",
	), info.LatestVersion, info.CurrentVersion, info.ReleaseURL)

	if checkOnly {
		return nil
	}

	if !autoYes {
		fmt.Print(i18n.Pick(lang,
			"Download, verify SHA-256, and update seamlessly now? [Y/n]: ",
			"是否立即下载、校验 SHA-256 并无感更新？[Y/n]: ",
		))
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "" && ans != "y" && ans != "yes" {
			fmt.Println(i18n.Pick(lang, "Update cancelled.", "已取消更新。"))
			return nil
		}
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	targetDir := filepath.Dir(self)

	fmt.Printf(i18n.Pick(lang,
		"Downloading and verifying %s...\n",
		"正在下载并校验 %s...\n",
	), info.AssetName)

	updated, err := updater.ApplyToDir(info, targetDir)
	if err != nil {
		return err
	}
	fmt.Printf(i18n.Pick(lang,
		"Updated seamlessly to v%s (%d binary files replaced in %s).\n",
		"已无感更新至 v%s（已更新 %d 个可执行文件，目录: %s）。\n",
	), info.LatestVersion, len(updated), targetDir)
	return nil
}
