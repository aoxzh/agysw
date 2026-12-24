package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"agysw/internal/desktop"
	"agysw/internal/i18n"
	"agysw/internal/store"
	"agysw/internal/token"
	"agysw/internal/updater"
)

// version is overridden at build time via -ldflags "-X main.version=0.2.3".
var version = "0.2.3"

func usageText(lang i18n.Lang) string {
	if lang == i18n.LangZH {
		return `agysw — 跨平台 Google Antigravity 账号切换工具 (Windows / macOS / Linux)
凭据层零网络请求 · 零外部依赖 · 不查配额 · 不走反代 · 不提取官方 OAuth 密钥

用法:
  agysw [ls] [--full] [--json]          列出已保存的账号 (* 为当前生效账号)
  agysw capture [--alias 别名]           导入当前已登录的 Antigravity 账号 (别名: import)
  agysw add [--alias 别名]               启动官方 agy 完成登录并保存为新账号 (取消会自动恢复原账号)
  agysw use <账号> [选项]                切换到指定账号，同步 CLI 与桌面端 (别名: switch)
  agysw <账号> [选项]                    同 agysw use <账号>
  agysw next [选项]                      快速切换到下一个已保存账号
  agysw alias <账号> [新别名]            设置或清除账号简称 (留空则清除)
  agysw rm <账号>                        移除已保存账号 (不影响当前官方登录会话)
  agysw status [--full]                 查看当前账号、锁定状态、桌面端运行状态与路径
  agysw pin [on|off|<账号>]             开关锁定 (on/off) 或按序号/别名锁定指定账号
  agysw lang [auto|en|zh]               设置界面与 CLI 语言
  agysw update [--check] [--yes]        检查 GitHub Releases 新版本并询问后无感更新
  agysw tray                            启动系统托盘 / 菜单栏界面
  agysw version                         显示版本号

<账号> 支持: 序号 (1, 2...)、别名、邮箱、唯一前缀或 next。

切换选项 (用于 use / switch / next):
  --relaunch       若桌面端正在运行，优雅关闭后自动重启生效
  --no-relaunch    只切换凭据，不关闭/重启正在运行的桌面端
  --cli-only       仅切换共享凭据与 CLI settings.json，不修改桌面端状态文件
  --force          即使目标已是当前生效账号，也强制重新应用保存的凭据
`
	}
	return `agysw — Cross-platform account switcher for Google Antigravity (Windows / macOS / Linux)
Offline credential engine · Zero external deps · No quota polling · No proxy · No OAuth extraction

Usage:
  agysw [ls] [--full] [--json]          List saved accounts (* = currently active)
  agysw capture [--alias NAME]          Save the currently signed-in Antigravity account (alias: import)
  agysw add [--alias NAME]              Launch official agy to sign in and save a new account
  agysw use <ACCOUNT> [OPTIONS]         Switch CLI & Desktop to ACCOUNT (alias: switch)
  agysw <ACCOUNT> [OPTIONS]             Shorthand for agysw use <ACCOUNT>
  agysw next [OPTIONS]                  Switch to the next saved account
  agysw alias <ACCOUNT> [NAME]          Set or clear a short alias
  agysw rm <ACCOUNT>                    Forget a saved account (does not sign out official clients)
  agysw status [--full]                 Show active account, pin state, Desktop state, and paths
  agysw pin [on|off|<ACCOUNT>]          Toggle keep-pinned (on/off) or pin ACCOUNT (1, 2, alias...)
  agysw lang [auto|en|zh]               Set display language (auto, en, zh)
  agysw update [--check] [--yes]        Check GitHub Releases and seamlessly update after confirmation
  agysw tray                            Launch native system tray / menu bar UI
  agysw version                         Print version

ACCOUNT accepts: 1-based index, alias, email, unique prefix, or "next".

Switch options (for use / switch / next):
  --relaunch       Gracefully close and relaunch Antigravity Desktop if running
  --no-relaunch    Switch credentials only; leave running Desktop untouched
  --cli-only       Update shared credential & CLI settings.json only
  --force          Re-apply saved credentials even if ACCOUNT is already active
`
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func resolveLang(st *store.Store) i18n.Lang {
	cfg, err := st.LoadConfig()
	if err != nil {
		return i18n.Resolve("")
	}
	return i18n.Resolve(cfg.Settings.Language)
}

func run(args []string) int {
	if self, err := os.Executable(); err == nil {
		updater.CleanupOld(filepath.Dir(self))
	}
	st := store.NewDefault()
	lang := resolveLang(st)

	if len(args) == 0 {
		return handleErr(cmdList(st, lang, nil))
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help", "help":
		fmt.Print(usageText(lang))
		return 0
	case "-v", "--version", "version":
		fmt.Printf("agysw %s (%s/%s, offline-only)\n", version, runtime.GOOS, runtime.GOARCH)
		return 0
	case "ls", "list":
		return handleErr(cmdList(st, lang, rest))
	case "capture", "import":
		return handleErr(cmdCapture(st, lang, rest))
	case "add", "login":
		return handleErr(cmdAdd(st, lang, rest))
	case "use", "switch":
		if len(rest) == 0 {
			return handleErr(errors.New(i18n.Pick(lang,
				"usage: agysw use <ACCOUNT> [--relaunch|--no-relaunch|--cli-only|--force]",
				"用法: agysw use <账号> [--relaunch|--no-relaunch|--cli-only|--force]",
			)))
		}
		return handleErr(cmdSwitch(st, lang, rest[0], rest[1:]))
	case "next", "other":
		return handleErr(cmdSwitch(st, lang, "next", rest))
	case "alias":
		return handleErr(cmdAlias(st, lang, rest))
	case "rm", "remove":
		return handleErr(cmdRemove(st, lang, rest))
	case "status":
		return handleErr(cmdStatus(st, lang, rest))
	case "pin":
		return handleErr(cmdPin(st, lang, rest))
	case "lang", "language":
		return handleErr(cmdLang(st, lang, rest))
	case "update":
		return handleErr(cmdUpdate(lang, rest))
	case "state":
		return handleErr(cmdStateJSON(st))
	case "config":
		return handleErr(cmdConfig(st, lang, rest))
	case "watch-once":
		return handleErr(cmdWatchOnce(st))
	case "tray":
		return handleErr(cmdTray(lang))
	default:
		if strings.HasPrefix(cmd, "-") {
			return handleErr(fmt.Errorf(i18n.Pick(lang,
				"unknown flag %q (run agysw --help)",
				"未知选项 %q (运行 agysw --help 查看用法)",
			), cmd))
		}
		return handleErr(cmdSwitch(st, lang, cmd, rest))
	}
}

func handleErr(err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintf(os.Stderr, "agysw: %v\n", err)
	return 1
}

func parseFlagValue(args []string, name string) (val string, remaining []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == name {
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("%s requires a value", name)
			}
			val = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(a, name+"=") {
			val = strings.TrimPrefix(a, name+"=")
			continue
		}
		remaining = append(remaining, a)
	}
	return val, remaining, nil
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

func cmdList(st *store.Store, lang i18n.Lang, args []string) error {
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	mask := cfg.Settings.MaskEmails && !hasFlag(args, "--full")
	live, liveErr := st.ReadLiveState()
	var liveID, liveEmail string
	if liveErr == nil && live != nil {
		liveID = live.Identity.AccountID
		liveEmail = live.Identity.Email
	}

	if hasFlag(args, "--json") {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(cfg.Accounts)
	}
	if len(cfg.Accounts) == 0 {
		fmt.Println(i18n.Pick(lang, "No saved accounts yet.", "暂无已保存账号。"))
		if liveEmail != "" {
			disp := liveEmail
			if mask {
				disp = token.MaskEmail(liveEmail)
			}
			fmt.Printf(i18n.Pick(lang,
				"Currently signed-in account: %s\nRun `agysw capture --alias name` to save it, or `agysw add` to add another.\n",
				"检测到当前已登录账号: %s\n运行 `agysw capture --alias 名称` 即可导入保存，或运行 `agysw add` 添加新账号。\n",
			), disp)
		} else {
			fmt.Println(i18n.Pick(lang,
				"Sign in with official Antigravity first, then run `agysw capture`, or run `agysw add`.",
				"请先使用官方 Antigravity 登录，再运行 `agysw capture` 导入；或直接运行 `agysw add`。",
			))
		}
		return nil
	}

	maxEmail := 0
	for _, a := range cfg.Accounts {
		if n := len(a.DisplayEmail(mask)); n > maxEmail {
			maxEmail = n
		}
	}

	liveKnown := false
	for i, a := range cfg.Accounts {
		mark := " "
		if a.ID == liveID {
			mark = "*"
			liveKnown = true
		}
		pinTag := ""
		if cfg.Settings.KeepPinned && cfg.PinnedID == a.ID {
			pinTag = i18n.Pick(lang, " [pinned]", " [锁定]")
		}
		modeTag := ""
		if a.AuthMethod == token.AuthMethodGCP {
			modeTag = fmt.Sprintf(" [GCP:%s]", a.ProjectID)
		}
		emailStr := a.DisplayEmail(mask)
		fmt.Printf("%s %d  %-*s  %-12s%s%s\n", mark, i+1, maxEmail, emailStr, a.Alias, modeTag, pinTag)
	}

	if liveEmail != "" && !liveKnown {
		disp := liveEmail
		if mask {
			disp = token.MaskEmail(liveEmail)
		}
		fmt.Printf(i18n.Pick(lang,
			"\nTip: active account %s is not saved yet. Run `agysw capture` to save it.\n",
			"\n提示: 当前生效账号 %s 尚未保存，可运行 `agysw capture` 导入。\n",
		), disp)
	}
	return nil
}

func cmdCapture(st *store.Store, lang i18n.Lang, args []string) error {
	alias, rest, err := parseFlagValue(args, "--alias")
	if err != nil {
		return err
	}
	if alias == "" && len(rest) == 1 && !strings.HasPrefix(rest[0], "-") {
		alias = rest[0]
	}
	acct, created, err := st.CaptureLive(alias)
	if err != nil {
		return err
	}
	cfg, _ := st.LoadConfig()
	disp := acct.DisplayEmail(cfg.Settings.MaskEmails)
	action := i18n.Pick(lang, "Updated", "已更新")
	if created {
		action = i18n.Pick(lang, "Saved", "已保存")
	}
	if acct.Alias != "" {
		fmt.Printf("%s: %s (%s)\n", action, acct.Alias, disp)
	} else {
		fmt.Printf("%s: %s\n", action, disp)
	}
	return nil
}

func cmdAdd(st *store.Store, lang i18n.Lang, args []string) error {
	alias, rest, err := parseFlagValue(args, "--alias")
	if err != nil {
		return err
	}
	if alias == "" && len(rest) == 1 && !strings.HasPrefix(rest[0], "-") {
		alias = rest[0]
	}

	agyBin := desktop.FindAgyBinary()
	if agyBin == "" {
		return errors.New(i18n.Pick(lang,
			"official agy.exe not found (check PATH, or sign in via Desktop App and run `agysw capture`)",
			"未找到官方 agy.exe (可检查 PATH，或先在桌面端登录后运行 `agysw capture`)",
		))
	}

	fmt.Println(i18n.Pick(lang,
		"Launching official Antigravity CLI (agy) for sign-in...\n1. Your current account is backed up safely and will be restored if you cancel.\n2. Complete Google sign-in in the browser, then type /exit (or Ctrl+D twice) in agy to finish.\n",
		"准备启动官方 Antigravity CLI (agy) 进行登录...\n1. 已安全备份当前登录态，若取消或未登录将自动恢复原账号。\n2. 请在弹出的浏览器中完成官方 Google 登录，进入 agy 后输入 /exit 或按两次 Ctrl+D 退出，即可自动保存。\n",
	))

	acct, err := st.AddViaOfficialLogin(alias, func() error {
		c := exec.Command(agyBin)
		c.Stdin = os.Stdin
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		return c.Run()
	})
	if err != nil {
		return err
	}
	cfg, _ := st.LoadConfig()
	fmt.Printf(i18n.Pick(lang,
		"\nAdded and switched to: %s (%s)\n",
		"\n已成功添加并切换至账号: %s (%s)\n",
	), acct.Label(cfg.Settings.MaskEmails), acct.DisplayEmail(cfg.Settings.MaskEmails))
	return nil
}

func cmdSwitch(st *store.Store, lang i18n.Lang, selector string, flags []string) error {
	var opts store.SwitchOptions
	for _, f := range flags {
		switch f {
		case "--relaunch":
			v := true
			opts.RelaunchDesktop = &v
		case "--no-relaunch":
			v := false
			opts.RelaunchDesktop = &v
		case "--cli-only":
			opts.CLIOnly = true
		case "--force":
			opts.Force = true
		default:
			return fmt.Errorf(i18n.Pick(lang, "unknown flag %q", "未知选项 %q"), f)
		}
	}

	res, err := st.Switch(selector, opts)
	if err != nil {
		return err
	}
	cfg, _ := st.LoadConfig()
	disp := res.Account.DisplayEmail(cfg.Settings.MaskEmails)
	targetLabel := disp
	if res.Account.Alias != "" {
		targetLabel = fmt.Sprintf("%s (%s)", res.Account.Alias, disp)
	}

	if res.AlreadyActive {
		fmt.Printf(i18n.Pick(lang,
			"Already active: %s (refreshed saved snapshot; Desktop untouched. Pass --force to re-apply saved credentials.)\n",
			"当前已是生效账号: %s（已刷新本地快照，未重启桌面端；如需强制重新应用凭据请加 --force）。\n",
		), targetLabel)
		return nil
	}

	fmt.Printf(i18n.Pick(lang, "Switched credential to: %s\n", "已切换共享凭据至: %s\n"), targetLabel)

	var partial []string
	if res.CLISettingsErr != nil {
		msg := fmt.Sprintf(i18n.Pick(lang,
			"CLI settings.json sync failed: %v (retry with `agysw use %s --force`)",
			"CLI settings.json 同步失败: %v（可运行 `agysw use %s --force` 重试）",
		), res.CLISettingsErr, res.Account.ID)
		fmt.Println("  [FAIL] " + msg)
		partial = append(partial, msg)
	} else {
		fmt.Println(i18n.Pick(lang,
			"  [OK] CLI (agy): settings synced; new sessions will use this account.",
			"  [OK] CLI (agy): 设置已同步，新启动的 agy 会话将使用该账号。",
		))
	}

	if res.DesktopSyncErr != nil {
		msg := fmt.Sprintf(i18n.Pick(lang,
			"Desktop state sync failed: %v (retry with `agysw use %s --force`)",
			"桌面端状态同步失败: %v（可运行 `agysw use %s --force` 重试）",
		), res.DesktopSyncErr, res.Account.ID)
		fmt.Println("  [FAIL] " + msg)
		partial = append(partial, msg)
	} else if res.DesktopRelaunchErr != nil {
		msg := fmt.Sprintf(i18n.Pick(lang,
			"Desktop relaunch failed: %v (please launch Antigravity Desktop manually)",
			"桌面端重启失败: %v（请手动启动 Antigravity 桌面端）",
		), res.DesktopRelaunchErr)
		fmt.Println("  [FAIL] " + msg)
		partial = append(partial, msg)
	} else if res.DesktopRelaunched {
		fmt.Println(i18n.Pick(lang,
			"  [OK] Antigravity Desktop: synced and relaunched.",
			"  [OK] Antigravity 桌面端: 已同步状态并自动重启生效。",
		))
	} else if res.DesktopNeedsRestart {
		fmt.Println(i18n.Pick(lang,
			"  [INFO] Antigravity Desktop is running. Restart Desktop manually or pass --relaunch.",
			"  [INFO] Antigravity 桌面端当前正在运行，请手动重启，或加上 --relaunch 自动重启。",
		))
	} else if res.DesktopSynced {
		fmt.Println(i18n.Pick(lang,
			"  [OK] Antigravity Desktop: synced for next launch.",
			"  [OK] Antigravity 桌面端: 已同步登录元数据，下次启动即生效。",
		))
	}

	if len(partial) > 0 {
		return errors.New(strings.Join(partial, "; "))
	}
	return nil
}

func cmdAlias(st *store.Store, lang i18n.Lang, args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New(i18n.Pick(lang, "usage: agysw alias <ACCOUNT> [NAME]", "用法: agysw alias <账号> [新别名]"))
	}
	newAlias := ""
	if len(args) == 2 && args[1] != "--clear" {
		newAlias = args[1]
	}
	acct, err := st.SetAlias(args[0], newAlias)
	if err != nil {
		return err
	}
	cfg, _ := st.LoadConfig()
	if acct.Alias == "" {
		fmt.Printf(i18n.Pick(lang, "Cleared alias for %s.\n", "已清除 %s 的别名。\n"), acct.DisplayEmail(cfg.Settings.MaskEmails))
	} else {
		fmt.Printf(i18n.Pick(lang, "Set alias for %s to %q.\n", "已将 %s 的别名设为 %q。\n"), acct.DisplayEmail(cfg.Settings.MaskEmails), acct.Alias)
	}
	return nil
}

func cmdRemove(st *store.Store, lang i18n.Lang, args []string) error {
	if len(args) != 1 {
		return errors.New(i18n.Pick(lang, "usage: agysw rm <ACCOUNT>", "用法: agysw rm <账号>"))
	}
	removed, err := st.Remove(args[0])
	if err != nil {
		return err
	}
	cfg, _ := st.LoadConfig()
	fmt.Printf(i18n.Pick(lang,
		"Removed saved account: %s (official live session untouched)\n",
		"已移除保存的账号: %s (未修改当前官方登录状态)\n",
	), removed.Label(cfg.Settings.MaskEmails))
	return nil
}

func cmdStatus(st *store.Store, lang i18n.Lang, args []string) error {
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	mask := cfg.Settings.MaskEmails && !hasFlag(args, "--full")
	live, liveErr := st.ReadLiveState()

	fmt.Printf(i18n.Pick(lang, "Config dir: %s\n", "配置目录: %s\n"), st.HomeDir)
	fmt.Printf(i18n.Pick(lang, "Saved accounts: %d\n", "已保存账号数: %d\n"), len(cfg.Accounts))
	if liveErr == nil && live != nil {
		disp := live.Identity.Email
		if mask {
			disp = token.MaskEmail(disp)
		}
		src := st.Backend.SlotDisplayName(live.Slot)
		if live.FromFile {
			src = fmt.Sprintf("%s (%s)", i18n.Pick(lang, "Local fallback token file", "本地回退凭据文件"), live.Slot)
		}
		fmt.Printf(i18n.Pick(lang, "Active account: %s [%s] (%s)\n", "当前生效账号: %s [%s] (%s)\n"), disp, live.Identity.AuthMethod, src)
	} else {
		fmt.Println(i18n.Pick(lang, "Active account: (not signed in)", "当前生效账号: (未登录)"))
	}

	pinnedLabel := i18n.Pick(lang, "(none)", "(无)")
	if cfg.PinnedID != "" {
		pinnedLabel = cfg.PinnedID
		for _, a := range cfg.Accounts {
			if a.ID == cfg.PinnedID {
				pinnedLabel = a.Label(mask)
				break
			}
		}
	}
	fmt.Printf(i18n.Pick(lang, "Pinned account: %s (keep_pinned=%v)\n", "锁定账号: %s (keep_pinned=%v)\n"), pinnedLabel, cfg.Settings.KeepPinned)
	fmt.Printf(i18n.Pick(lang, "Auto-relaunch Desktop: %v\n", "切号自动重启桌面端: %v\n"), cfg.Settings.RelaunchDesktop)
	fmt.Printf(i18n.Pick(lang, "Mask emails: %v\n", "隐藏完整邮箱: %v\n"), cfg.Settings.MaskEmails)
	fmt.Printf(i18n.Pick(lang, "Language: %s (resolved=%s)\n", "界面语言: %s (当前=%s)\n"), cfg.Settings.Language, lang)

	if st.Desktop != nil {
		running, _ := st.Desktop.IsRunning()
		stateStr := i18n.Pick(lang, "not running", "未运行")
		if running {
			stateStr = i18n.Pick(lang, "running", "运行中")
		}
		fmt.Printf(i18n.Pick(lang, "Antigravity Desktop: %s (%s)\n", "Antigravity 桌面端: %s (%s)\n"), stateStr, st.Desktop.DesktopBinPath)
		fmt.Printf("Antigravity CLI: %s\n", st.Desktop.CLIBinPath)
	}
	return nil
}

func cmdPin(st *store.Store, lang i18n.Lang, args []string) error {
	if len(args) == 0 {
		cfg, err := st.LoadConfig()
		if err != nil {
			return err
		}
		fmt.Printf("keep_pinned=%v, pinned_id=%q\n", cfg.Settings.KeepPinned, cfg.PinnedID)
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(args[0])) {
	case "on", "true":
		_, err := st.UpdateSettings(func(s *store.Settings) { s.KeepPinned = true })
		if err != nil {
			return err
		}
		fmt.Println(i18n.Pick(lang, "Keep-pinned enabled.", "已开启账号锁定 (keep_pinned=true)。"))
		return nil
	case "off", "false":
		_, err := st.UpdateSettings(func(s *store.Settings) { s.KeepPinned = false })
		if err != nil {
			return err
		}
		fmt.Println(i18n.Pick(lang, "Keep-pinned disabled.", "已关闭账号锁定 (keep_pinned=false)。"))
		return nil
	default:
		acct, err := st.SetPinned(args[0])
		if err != nil {
			return err
		}
		cfg, _ := st.LoadConfig()
		fmt.Printf(i18n.Pick(lang, "Pinned account: %s\n", "已锁定账号: %s\n"), acct.Label(cfg.Settings.MaskEmails))
		return nil
	}
}

func cmdLang(st *store.Store, lang i18n.Lang, args []string) error {
	if len(args) == 0 {
		cfg, err := st.LoadConfig()
		if err != nil {
			return err
		}
		fmt.Printf("language=%s (resolved=%s)\n", cfg.Settings.Language, lang)
		return nil
	}
	v := strings.ToLower(strings.TrimSpace(args[0]))
	switch v {
	case "auto", "en", "zh":
		_, err := st.UpdateSettings(func(s *store.Settings) { s.Language = v })
		if err != nil {
			return err
		}
		newLang := i18n.Resolve(v)
		fmt.Printf(i18n.Pick(newLang, "Language set to %s.\n", "已将界面语言设为 %s。\n"), v)
		return nil
	default:
		return errors.New(i18n.Pick(lang, "usage: agysw lang [auto|en|zh]", "用法: agysw lang [auto|en|zh]"))
	}
}
