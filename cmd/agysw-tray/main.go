//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"agysw/internal/autostart"
	"agysw/internal/desktop"
	"agysw/internal/i18n"
	"agysw/internal/store"
	"agysw/internal/token"
	"agysw/internal/updater"
)

// version is overridden at build time via -ldflags "-X main.version=0.2.3".
var version = "0.2.3"

const (
	wmApp         = 0x8000
	wmTrayIcon    = wmApp + 1
	wmShowBalloon = wmApp + 2
	wmRefreshTray = wmApp + 3
	wmQuitApp     = wmApp + 4
	wmNull        = 0x0000
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmContextMenu = 0x007B

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo  = 0x00000001
	niifError = 0x00000003

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfChecked   = 0x00000008
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002
	mfPopup     = 0x00000010

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100
	tpmNonotify    = 0x0080
	tpmBottomAlign = 0x0020
	tpmLeftAlign   = 0x0000

	errorAlreadyExists = 183

	// Menu command IDs
	cmdSwitchBase     = 1000
	cmdOpenPanel      = 4000
	cmdCaptureLive    = 4001
	cmdAddOfficial    = 4002
	cmdToggleRelaunch = 4003
	cmdTogglePin      = 4004
	cmdToggleMask     = 4005
	cmdToggleLogin    = 4006
	cmdOpenConfigDir  = 4007
	cmdRefreshNow     = 4008
	cmdCheckUpdate    = 4009
	cmdLangAuto       = 4010
	cmdLangEN         = 4011
	cmdLangZH         = 4012
	cmdQuit           = 4099

	// Account card context menu commands
	cmdCardSwitch      = 5001
	cmdCardForceSwitch = 5005
	cmdCardAlias       = 5002
	cmdCardPin         = 5003
	cmdCardRemove      = 5004
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procCreateMutexW        = kernel32.NewProc("CreateMutexW")
	user32                  = syscall.NewLazyDLL("user32.dll")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procRegisterWindowMsgW  = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	uxtheme                 = syscall.NewLazyDLL("uxtheme.dll")
	procSetPreferredAppMode = uxtheme.NewProc("#135")
	procFlushMenuThemes     = uxtheme.NewProc("#136")
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type point struct {
	X int32
	Y int32
}

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

// notifyIconDataW matches Win32 NOTIFYICONDATAW (Vista+ layout, 976 bytes on amd64).
type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

type balloonMsg struct {
	title   string
	body    string
	isError bool
}

type trayApp struct {
	st               *store.Store
	hwnd             uintptr
	panel            *flyoutPanel
	iconSignedIn     uintptr
	iconSignedOut    uintptr
	wmTaskbarCreated uint32
	busy             atomic.Bool
	watchStop        chan struct{}

	mu          sync.Mutex
	hMutex      uintptr
	busyText    string
	flashText   string
	balloon     *balloonMsg
	cachedAccs  []store.Account
	updateInfo  *updater.Info
	postUpdated bool
}

var app *trayApp

func main() {
	postUpdate := false
	for i := 1; i < len(os.Args); i++ {
		if os.Args[i] == "--render-preview" && i+1 < len(os.Args) {
			if err := renderAllPreviews(os.Args[i+1]); err != nil {
				fmt.Fprintf(os.Stderr, "render-preview failed: %v\n", err)
				os.Exit(1)
			}
			return
		}
		if os.Args[i] == "--post-update" {
			postUpdate = true
		}
	}

	if self, err := os.Executable(); err == nil {
		dir := filepath.Dir(self)
		updater.CleanupOld(dir)
		if postUpdate {
			// Outgoing pre-update process may still be finishing exit for a moment; retry cleanup cleanly.
			go func(d string) {
				for i := 0; i < 24; i++ {
					time.Sleep(250 * time.Millisecond)
					updater.CleanupOld(d)
					if _, statErr := os.Stat(filepath.Join(d, "agysw-tray.exe.old")); os.IsNotExist(statErr) {
						return
					}
				}
			}(dir)
		}
	}

	runtime.LockOSThread()
	enablePerMonitorDPIAwareness()

	hMutex := acquireTrayMutex(postUpdate)
	if hMutex == 0 {
		return
	}

	enableWindowsDarkMenus()

	app = &trayApp{
		st:          store.NewDefault(),
		watchStop:   make(chan struct{}),
		hMutex:      hMutex,
		postUpdated: postUpdate,
	}
	defer app.releaseSingletonMutex()
	if err := app.run(); err != nil {
		os.Exit(1)
	}
}

func acquireTrayMutex(waitForHandoff bool) uintptr {
	mutexName, _ := syscall.UTF16PtrFromString(`Local\agysw-tray-singleton`)
	attempts := 1
	if waitForHandoff {
		attempts = 60 // wait up to ~9s if outgoing pre-update tray instance is still winding down
	}
	for i := 0; i < attempts; i++ {
		h, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(mutexName)))
		if h != 0 && lastErr != syscall.Errno(errorAlreadyExists) {
			return h
		}
		if h != 0 {
			syscall.CloseHandle(syscall.Handle(h))
		}
		if i+1 < attempts {
			time.Sleep(150 * time.Millisecond)
		}
	}
	return 0
}

func (a *trayApp) releaseSingletonMutex() {
	a.mu.Lock()
	h := a.hMutex
	a.hMutex = 0
	a.mu.Unlock()
	if h != 0 {
		syscall.CloseHandle(syscall.Handle(h))
	}
}

func renderAllPreviews(outDir string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	sampleAccounts := []store.Account{
		{ID: "acct_work", Email: "alex.chen@gmail.com", Alias: "work", AuthMethod: token.AuthMethodConsumer},
		{ID: "acct_personal", Email: "personal.dev@gmail.com", Alias: "personal", AuthMethod: token.AuthMethodConsumer},
		{ID: "acct_gcp", Email: "cloud.team@company.com", Alias: "gcp-paygo", AuthMethod: token.AuthMethodGCP, ProjectID: "prod-ai-01"},
	}

	variants := []struct {
		name string
		lang i18n.Lang
		dark bool
	}{
		{"panel-dark.png", i18n.LangEN, true},
		{"panel-light.png", i18n.LangEN, false},
		{"panel-zh-dark.png", i18n.LangZH, true},
		{"panel-zh-light.png", i18n.LangZH, false},
	}

	for _, v := range variants {
		m := panelModel{
			Lang:             v.lang,
			Accounts:         sampleAccounts,
			LiveID:           "acct_work",
			LiveEmail:        "alex.chen@gmail.com",
			PinnedID:         "acct_work",
			KeepPinned:       true,
			MaskEmails:       true,
			DesktopInstalled: true,
			DesktopRunning:   true,
			HoverKind:        hitAccount,
			HoverIndex:       1, // Show subtle hover "Switch" pill on second card
		}
		if err := renderShowcasePNG(m, v.dark, filepath.Join(outDir, v.name)); err != nil {
			return err
		}
	}
	return nil
}

func enableWindowsDarkMenus() {
	if procSetPreferredAppMode.Find() == nil {
		procSetPreferredAppMode.Call(1)
	}
	if procFlushMenuThemes.Find() == nil {
		procFlushMenuThemes.Call()
	}
}

func getModuleHandle() uintptr {
	h, _, _ := procGetModuleHandleW.Call(0)
	return h
}

func (a *trayApp) currentLang() i18n.Lang {
	cfg, err := a.st.LoadConfig()
	if err != nil {
		return i18n.Resolve("")
	}
	return i18n.Resolve(cfg.Settings.Language)
}

func (a *trayApp) run() error {
	hInst := getModuleHandle()
	className, _ := syscall.UTF16PtrFromString("AgyswTrayHiddenWindow")

	tbMsg, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	rMsg, _, _ := procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(tbMsg)))
	a.wmTaskbarCreated = uint32(rMsg)

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(trayWndProc),
		HInstance:     hInst,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	winTitle, _ := syscall.UTF16PtrFromString("agysw-tray")
	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winTitle)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %w", err)
	}
	a.hwnd = hwnd
	a.iconSignedIn = createTrayIcon(true)
	a.iconSignedOut = createTrayIcon(false)
	a.panel = newFlyoutPanel(a)
	defer func() {
		a.panel.destroy()
		a.removeTrayIcon()
		if a.iconSignedIn != 0 {
			procDestroyIcon.Call(a.iconSignedIn)
		}
		if a.iconSignedOut != 0 {
			procDestroyIcon.Call(a.iconSignedOut)
		}
	}()

	a.addTrayIcon()
	a.refreshTrayVisuals()

	if a.postUpdated {
		lang := a.currentLang()
		a.notify(
			i18n.Pick(lang, "Update Complete", "更新完成"),
			i18n.Pick(lang, "agysw updated seamlessly to v"+version, "agysw 已无感更新至 v"+version),
			false,
		)
	}

	go a.watcherLoop()
	go a.updateCheckLoop()

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	close(a.watchStop)
	return nil
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if app != nil && app.wmTaskbarCreated != 0 && msg == app.wmTaskbarCreated {
		app.addTrayIcon()
		app.refreshTrayVisuals()
		return 0
	}
	switch msg {
	case wmTrayIcon:
		ev := uint32(lParam & 0xFFFF)
		if ev == wmLButtonUp {
			app.panel.toggle()
		} else if ev == wmRButtonUp || ev == wmContextMenu {
			app.panel.hide()
			app.showQuickTrayMenu()
		}
		return 0
	case wmRefreshTray:
		app.refreshTrayVisuals()
		if app.panel != nil && app.panel.visible {
			app.panel.redraw()
		}
		return 0
	case wmShowBalloon:
		app.flushBalloon()
		return 0
	case wmQuitApp:
		if app.panel != nil {
			app.panel.hide()
		}
		app.removeTrayIcon()
		procDestroyWindow.Call(hwnd)
		procPostQuitMessage.Call(0)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (a *trayApp) addTrayIcon() {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayIcon
	nid.HIcon = a.iconSignedOut
	copyUTF16(nid.SzTip[:], "Antigravity Switcher (agysw)")
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (a *trayApp) removeTrayIcon() {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.hwnd
	nid.UID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (a *trayApp) buildPanelModel() panelModel {
	cfg, cfgErr := a.st.LoadConfig()
	lang := i18n.Resolve(cfg.Settings.Language)
	live, liveErr := a.st.ReadLiveState()

	a.mu.Lock()
	busyTxt := a.busyText
	flashTxt := a.flashText
	a.cachedAccs = cfg.Accounts
	updVer := ""
	if a.updateInfo != nil && a.updateInfo.Available {
		updVer = a.updateInfo.LatestVersion
	}
	a.mu.Unlock()

	var loadErrStr string
	if cfgErr != nil {
		loadErrStr = cfgErr.Error()
	}

	var liveID, liveEmail string
	liveUnknown := false
	if liveErr == nil && live != nil {
		liveID = live.Identity.AccountID
		liveEmail = live.Identity.Email
		known := false
		for _, acc := range cfg.Accounts {
			if acc.ID == liveID {
				known = true
				break
			}
		}
		liveUnknown = !known && liveEmail != ""
	}

	deskInstalled := false
	deskRunning := false
	if a.st.Desktop != nil {
		deskInstalled = a.st.Desktop.DesktopInstalled()
		if deskInstalled {
			deskRunning, _ = a.st.Desktop.IsRunning()
		}
	}

	return panelModel{
		Lang:             lang,
		Accounts:         cfg.Accounts,
		LiveID:           liveID,
		LiveEmail:        liveEmail,
		LiveUnknown:      liveUnknown,
		PinnedID:         cfg.PinnedID,
		KeepPinned:       cfg.Settings.KeepPinned,
		MaskEmails:       cfg.Settings.MaskEmails,
		DesktopInstalled: deskInstalled,
		DesktopRunning:   deskRunning,
		UpdateVersion:    updVer,
		LoadError:        loadErrStr,
		BusyText:         busyTxt,
		FlashText:        flashTxt,
	}
}

func (a *trayApp) refreshTrayVisuals() {
	cfg, _ := a.st.LoadConfig()
	lang := i18n.Resolve(cfg.Settings.Language)
	live, liveErr := a.st.ReadLiveState()

	tip := i18n.Pick(lang, "Antigravity · Not signed in", "Antigravity · 当前未登录")
	icon := a.iconSignedOut
	if liveErr == nil && live != nil {
		icon = a.iconSignedIn
		label := live.Identity.Email
		if cfg.Settings.MaskEmails {
			label = token.MaskEmail(label)
		}
		for _, acc := range cfg.Accounts {
			if acc.ID == live.Identity.AccountID {
				if acc.Alias != "" {
					label = fmt.Sprintf("%s (%s)", acc.Alias, acc.DisplayEmail(cfg.Settings.MaskEmails))
				} else {
					label = acc.DisplayEmail(cfg.Settings.MaskEmails)
				}
				break
			}
		}
		tip = "Antigravity · " + label
	}
	if a.busy.Load() {
		a.mu.Lock()
		bt := a.busyText
		a.mu.Unlock()
		if bt != "" {
			tip = "Antigravity · " + bt
		} else {
			tip = i18n.Pick(lang, "Antigravity · Working...", "Antigravity · 正在处理...")
		}
	}

	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.hwnd
	nid.UID = 1
	nid.UFlags = nifIcon | nifTip
	nid.HIcon = icon
	copyUTF16(nid.SzTip[:], tip)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (a *trayApp) setFlash(text string) {
	a.mu.Lock()
	a.flashText = text
	a.mu.Unlock()
	procPostMessageW.Call(a.hwnd, wmRefreshTray, 0, 0)
	go func(expected string) {
		time.Sleep(2500 * time.Millisecond)
		a.mu.Lock()
		if a.flashText == expected {
			a.flashText = ""
		}
		a.mu.Unlock()
		procPostMessageW.Call(a.hwnd, wmRefreshTray, 0, 0)
	}(text)
}

func (a *trayApp) notify(title, body string, isError bool) {
	a.mu.Lock()
	a.balloon = &balloonMsg{title: title, body: body, isError: isError}
	a.mu.Unlock()
	procPostMessageW.Call(a.hwnd, wmShowBalloon, 0, 0)
}

func (a *trayApp) flushBalloon() {
	a.mu.Lock()
	msg := a.balloon
	a.balloon = nil
	a.mu.Unlock()
	if msg == nil {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = a.hwnd
	nid.UID = 1
	nid.UFlags = nifInfo
	copyUTF16(nid.SzInfoTitle[:], msg.title)
	copyUTF16(nid.SzInfo[:], msg.body)
	if msg.isError {
		nid.DwInfoFlags = niifError
	} else {
		nid.DwInfoFlags = niifInfo
	}
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (a *trayApp) watcherLoop() {
	var state store.WatchState
	_, _ = a.st.WatchTick(&state)
	ticker := time.NewTicker(8 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-a.watchStop:
			return
		case <-ticker.C:
			if a.busy.Load() {
				continue
			}
			ev, err := a.st.WatchTick(&state)
			if err != nil || ev == nil {
				continue
			}
			procPostMessageW.Call(a.hwnd, wmRefreshTray, 0, 0)
			cfg, _ := a.st.LoadConfig()
			lang := i18n.Resolve(cfg.Settings.Language)
			label := ev.Account.Label(cfg.Settings.MaskEmails)
			switch ev.Kind {
			case "imported":
				a.notify(i18n.Pick(lang, "Account Imported", "已自动导入新账号"), label, false)
			case "restored":
				a.notify(i18n.Pick(lang, "Pinned Account Restored", "已恢复锁定账号"), label, false)
			}
		}
	}
}

func (a *trayApp) handlePanelClick(kind hitKind, index int) {
	switch kind {
	case hitRefresh:
		a.refreshTrayVisuals()
		a.panel.redraw()
	case hitMore:
		a.showOptionsMenu()
	case hitAccount:
		a.mu.Lock()
		var acc store.Account
		valid := index >= 0 && index < len(a.cachedAccs)
		if valid {
			acc = a.cachedAccs[index]
		}
		a.mu.Unlock()
		if valid {
			a.asyncSwitch(acc, false)
		}
	case hitCaptureUnknown, hitCaptureBtn:
		a.doCaptureLive()
	case hitAddAccount:
		a.asyncAddOfficial()
	case hitUpdateBanner:
		a.promptAndApplyUpdate(false)
	}
}

func (a *trayApp) showOptionsMenu() {
	cfg, _ := a.st.LoadConfig()
	lang := i18n.Resolve(cfg.Settings.Language)

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	appendCheckItem(hMenu, cmdToggleRelaunch, i18n.Pick(lang, "Auto-relaunch Desktop on switch", "切换时自动重启桌面端"), cfg.Settings.RelaunchDesktop)
	appendCheckItem(hMenu, cmdTogglePin, i18n.Pick(lang, "Keep chosen account pinned", "锁定所选账号 (防后台覆写)"), cfg.Settings.KeepPinned)
	appendCheckItem(hMenu, cmdToggleMask, i18n.Pick(lang, "Hide email addresses", "隐藏完整邮箱地址"), cfg.Settings.MaskEmails)
	appendCheckItem(hMenu, cmdToggleLogin, i18n.Pick(lang, "Open at Windows login", "开机自动启动"), autostart.IsEnabled())
	appendMenuSeparator(hMenu)

	hLang, _, _ := procCreatePopupMenu.Call()
	appendCheckItem(hLang, cmdLangAuto, i18n.Pick(lang, "Auto (System)", "跟随系统"), cfg.Settings.Language == "" || cfg.Settings.Language == "auto")
	appendCheckItem(hLang, cmdLangEN, "English", cfg.Settings.Language == "en")
	appendCheckItem(hLang, cmdLangZH, "简体中文", cfg.Settings.Language == "zh")
	appendSubMenu(hMenu, hLang, i18n.Pick(lang, "Language / 语言", "语言 / Language"))

	appendMenuItem(hMenu, mfString, cmdOpenConfigDir, i18n.Pick(lang, "Open config folder", "打开配置目录"))
	appendMenuSeparator(hMenu)
	updLabel := i18n.Pick(lang, "Check for updates...", "检查更新...")
	a.mu.Lock()
	if a.updateInfo != nil && a.updateInfo.Available {
		updLabel = i18n.Pick(lang, "Update to v"+a.updateInfo.LatestVersion+"...", "更新到 v"+a.updateInfo.LatestVersion+"...")
	}
	a.mu.Unlock()
	appendMenuItem(hMenu, mfString, cmdCheckUpdate, updLabel)
	appendMenuItem(hMenu, mfString|mfDisabled|mfGrayed, 0, "agysw v"+version)
	appendMenuItem(hMenu, mfString, cmdQuit, i18n.Pick(lang, "Quit agysw", "退出 agysw"))

	a.panel.suppressDismiss.Store(true)
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(a.panel.hwnd)
	cmdID, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmReturnCmd|tpmNonotify|tpmRightButton,
		uintptr(pt.X), uintptr(pt.Y),
		0, a.panel.hwnd, 0,
	)
	a.panel.suppressDismiss.Store(false)
	if cmdID != 0 {
		a.handleMenuCommand(int(cmdID))
	}
}

func (a *trayApp) showAccountContextMenu(index int) {
	a.mu.Lock()
	if index < 0 || index >= len(a.cachedAccs) {
		a.mu.Unlock()
		return
	}
	acc := a.cachedAccs[index]
	a.mu.Unlock()

	lang := a.currentLang()
	live, liveErr := a.st.ReadLiveState()
	isActive := liveErr == nil && live != nil && live.Identity.AccountID == acc.ID

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	if isActive {
		appendMenuItem(hMenu, mfString, cmdCardSwitch, i18n.Pick(lang, "Refresh active snapshot", "刷新当前账号状态"))
		appendMenuItem(hMenu, mfString, cmdCardForceSwitch, i18n.Pick(lang, "Re-apply saved credentials", "强制重新应用凭据"))
	} else {
		appendMenuItem(hMenu, mfString, cmdCardSwitch, i18n.Pick(lang, "Switch to this account", "切换到此账号"))
	}
	appendMenuItem(hMenu, mfString, cmdCardAlias, i18n.Pick(lang, "Set alias...", "设置别名..."))
	appendMenuItem(hMenu, mfString, cmdCardPin, i18n.Pick(lang, "Pin this account", "锁定此账号"))
	appendMenuSeparator(hMenu)
	appendMenuItem(hMenu, mfString, cmdCardRemove, i18n.Pick(lang, "Remove from agysw...", "从 agysw 移除..."))

	a.panel.suppressDismiss.Store(true)
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(a.panel.hwnd)
	cmdID, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmReturnCmd|tpmNonotify|tpmRightButton,
		uintptr(pt.X), uintptr(pt.Y),
		0, a.panel.hwnd, 0,
	)
	a.panel.suppressDismiss.Store(false)

	switch int(cmdID) {
	case cmdCardSwitch:
		a.asyncSwitch(acc, false)
	case cmdCardForceSwitch:
		a.asyncSwitch(acc, true)
	case cmdCardAlias:
		a.editAlias(acc)
	case cmdCardPin:
		if _, err := a.st.SetPinned(acc.ID); err != nil {
			a.notify(i18n.Pick(lang, "Pin failed", "锁定失败"), err.Error(), true)
		} else {
			a.setFlash(i18n.Pick(lang, "Pinned "+acc.Label(true), "已锁定 "+acc.Label(true)))
		}
	case cmdCardRemove:
		a.removeAccount(acc)
	}
}

func (a *trayApp) showQuickTrayMenu() {
	cfg, _ := a.st.LoadConfig()
	lang := i18n.Resolve(cfg.Settings.Language)
	live, liveErr := a.st.ReadLiveState()
	liveID := ""
	if liveErr == nil && live != nil {
		liveID = live.Identity.AccountID
	}

	a.mu.Lock()
	a.cachedAccs = cfg.Accounts
	a.mu.Unlock()

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	appendMenuItem(hMenu, mfString, cmdOpenPanel, i18n.Pick(lang, "Open Antigravity Switcher", "打开 Antigravity 切换面板"))
	appendMenuSeparator(hMenu)
	for i, acc := range cfg.Accounts {
		flags := uintptr(mfString)
		if acc.ID == liveID {
			flags |= mfChecked
		}
		label := acc.DisplayEmail(cfg.Settings.MaskEmails)
		if acc.Alias != "" {
			label = fmt.Sprintf("%s (%s)", acc.Alias, acc.DisplayEmail(cfg.Settings.MaskEmails))
		}
		appendMenuItem(hMenu, flags, uintptr(cmdSwitchBase+i), label)
	}
	if len(cfg.Accounts) > 0 {
		appendMenuSeparator(hMenu)
	}
	appendMenuItem(hMenu, mfString, cmdCaptureLive, i18n.Pick(lang, "Capture current account", "导入当前已登录账号"))
	appendMenuItem(hMenu, mfString, cmdAddOfficial, i18n.Pick(lang, "Add account (official agy)...", "添加新账号 (官方 agy)..."))
	appendMenuSeparator(hMenu)
	appendMenuItem(hMenu, mfString, cmdQuit, i18n.Pick(lang, "Quit agysw", "退出 agysw"))

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(a.hwnd)
	cmdID, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmReturnCmd|tpmNonotify|tpmRightButton|tpmBottomAlign|tpmLeftAlign,
		uintptr(pt.X), uintptr(pt.Y),
		0, a.hwnd, 0,
	)
	procPostMessageW.Call(a.hwnd, wmNull, 0, 0)
	if cmdID != 0 {
		a.handleMenuCommand(int(cmdID))
	}
}

func (a *trayApp) handleMenuCommand(id int) {
	lang := a.currentLang()
	switch {
	case id >= cmdSwitchBase && id < cmdSwitchBase+len(a.cachedAccs):
		a.asyncSwitch(a.cachedAccs[id-cmdSwitchBase], false)
	case id == cmdOpenPanel:
		a.panel.showNearCursor()
	case id == cmdCaptureLive:
		a.doCaptureLive()
	case id == cmdAddOfficial:
		a.asyncAddOfficial()
	case id == cmdToggleRelaunch:
		if _, err := a.st.UpdateSettings(func(s *store.Settings) { s.RelaunchDesktop = !s.RelaunchDesktop }); err != nil {
			a.notify(i18n.Pick(lang, "Setting update failed", "保存设置失败"), err.Error(), true)
		}
	case id == cmdTogglePin:
		if _, err := a.st.UpdateSettings(func(s *store.Settings) { s.KeepPinned = !s.KeepPinned }); err != nil {
			a.notify(i18n.Pick(lang, "Setting update failed", "保存设置失败"), err.Error(), true)
		}
		a.panel.redraw()
	case id == cmdToggleMask:
		if _, err := a.st.UpdateSettings(func(s *store.Settings) { s.MaskEmails = !s.MaskEmails }); err != nil {
			a.notify(i18n.Pick(lang, "Setting update failed", "保存设置失败"), err.Error(), true)
		}
		a.refreshTrayVisuals()
		a.panel.redraw()
	case id == cmdToggleLogin:
		if self, err := os.Executable(); err == nil {
			if err := autostart.SetEnabled(!autostart.IsEnabled(), self); err != nil {
				a.notify(i18n.Pick(lang, "Startup setting failed", "开机自启设置失败"), err.Error(), true)
			}
		}
	case id == cmdLangAuto:
		_, _ = a.st.UpdateSettings(func(s *store.Settings) { s.Language = "auto" })
		a.refreshTrayVisuals()
		a.panel.redraw()
	case id == cmdLangEN:
		_, _ = a.st.UpdateSettings(func(s *store.Settings) { s.Language = "en" })
		a.refreshTrayVisuals()
		a.panel.redraw()
	case id == cmdLangZH:
		_, _ = a.st.UpdateSettings(func(s *store.Settings) { s.Language = "zh" })
		a.refreshTrayVisuals()
		a.panel.redraw()
	case id == cmdOpenConfigDir:
		_ = os.MkdirAll(a.st.HomeDir, 0o700)
		_ = exec.Command("explorer.exe", a.st.HomeDir).Start()
	case id == cmdRefreshNow:
		a.refreshTrayVisuals()
		a.panel.redraw()
	case id == cmdCheckUpdate:
		a.promptAndApplyUpdate(true)
	case id == cmdQuit:
		procPostQuitMessage.Call(0)
	}
}

func (a *trayApp) doCaptureLive() {
	lang := a.currentLang()
	acct, created, err := a.st.CaptureLive("")
	if err != nil {
		a.notify(i18n.Pick(lang, "Capture failed", "导入失败"), err.Error(), true)
		return
	}
	cfg, _ := a.st.LoadConfig()
	label := acct.Label(cfg.Settings.MaskEmails)
	msg := i18n.Pick(lang, "Updated "+label, "已更新 "+label)
	if created {
		msg = i18n.Pick(lang, "Saved "+label, "已保存 "+label)
	}
	a.refreshTrayVisuals()
	a.setFlash(msg)
}

func (a *trayApp) asyncSwitch(acc store.Account, force bool) {
	if !a.busy.CompareAndSwap(false, true) {
		return
	}
	lang := a.currentLang()
	a.mu.Lock()
	a.busyText = i18n.Pick(lang, "Switching account...", "正在切换账号...")
	a.mu.Unlock()
	a.refreshTrayVisuals()
	a.panel.redraw()

	go func() {
		defer func() {
			a.busy.Store(false)
			a.mu.Lock()
			a.busyText = ""
			a.mu.Unlock()
			procPostMessageW.Call(a.hwnd, wmRefreshTray, 0, 0)
		}()

		res, err := a.st.Switch(acc.ID, store.SwitchOptions{Force: force})
		if err != nil {
			a.notify(i18n.Pick(lang, "Switch failed", "切换账号失败"), err.Error(), true)
			return
		}
		cfg, _ := a.st.LoadConfig()
		label := res.Account.Label(cfg.Settings.MaskEmails)
		if res.AlreadyActive {
			a.setFlash(i18n.Pick(lang, "Already active · refreshed", "当前已是生效账号 · 已刷新"))
			return
		}
		if res.HasPartialFailure() {
			var parts []string
			if res.CLISettingsErr != nil {
				parts = append(parts, fmt.Sprintf(i18n.Pick(lang, "CLI settings sync failed: %v", "CLI 设置同步失败: %v"), res.CLISettingsErr))
			}
			if res.DesktopSyncErr != nil {
				parts = append(parts, fmt.Sprintf(i18n.Pick(lang, "Desktop state sync failed: %v", "桌面端状态同步失败: %v"), res.DesktopSyncErr))
			}
			if res.DesktopRelaunchErr != nil {
				parts = append(parts, fmt.Sprintf(i18n.Pick(lang, "Desktop relaunch failed: %v", "桌面端重启失败: %v"), res.DesktopRelaunchErr))
			}
			a.setFlash(i18n.Pick(lang, "Switched with warnings", "已切换但部分步骤失败"))
			a.notify(
				i18n.Pick(lang, "Account Switched (Partial Failure)", "账号已切换（部分步骤失败）"),
				label+": "+strings.Join(parts, "; "),
				true,
			)
			return
		}

		msg := i18n.Pick(lang, "Switched to "+label, "已切换至 "+label)
		if force {
			msg = i18n.Pick(lang, "Re-applied "+label, "已重新应用 "+label)
		}
		a.setFlash(msg)

		detail := msg
		if res.DesktopRelaunched {
			detail += i18n.Pick(lang, " (Desktop relaunched)", "（桌面端已重启生效）")
		} else if res.DesktopNeedsRestart {
			detail += i18n.Pick(lang, " (restart Desktop to apply)", "（请手动重启桌面端生效）")
		} else {
			detail += i18n.Pick(lang, " (CLI & Desktop synced)", "（CLI 与桌面端已同步）")
		}
		a.notify(i18n.Pick(lang, "Account Switched", "切换成功"), detail, false)
	}()
}

func (a *trayApp) asyncAddOfficial() {
	if !a.busy.CompareAndSwap(false, true) {
		return
	}
	lang := a.currentLang()
	a.panel.hide()
	a.mu.Lock()
	a.busyText = i18n.Pick(lang, "Waiting for official agy sign-in...", "等待官方 agy 登录...")
	a.mu.Unlock()
	a.refreshTrayVisuals()

	go func() {
		defer func() {
			a.busy.Store(false)
			a.mu.Lock()
			a.busyText = ""
			a.mu.Unlock()
			procPostMessageW.Call(a.hwnd, wmRefreshTray, 0, 0)
		}()

		const createNewConsole = 0x00000010
		self, _ := os.Executable()
		cliExe := filepath.Join(filepath.Dir(self), "agysw.exe")
		if _, err := os.Stat(cliExe); err == nil {
			cmd := exec.Command(cliExe, "add")
			cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewConsole}
			if err := cmd.Run(); err != nil {
				a.notify(
					i18n.Pick(lang, "Sign-in cancelled", "添加账号未完成"),
					i18n.Pick(lang, "Previous account was preserved.", "已取消或登录未完成，原账号已无损保留。"),
					false,
				)
				return
			}
			a.notify(
				i18n.Pick(lang, "Account Added", "添加成功"),
				i18n.Pick(lang, "New account saved via official agy sign-in.", "新账号已通过官方 agy 登录并保存。"),
				false,
			)
			return
		}

		agyBin := desktop.FindAgyBinary()
		if agyBin == "" {
			a.notify(
				i18n.Pick(lang, "Cannot add account", "无法添加账号"),
				i18n.Pick(lang, "agy.exe not found. Sign in via Desktop App, then click Capture.", "未找到官方 agy.exe，请先在桌面端登录后点击「导入当前」。"),
				true,
			)
			return
		}
		acct, err := a.st.AddViaOfficialLogin("", func() error {
			c := exec.Command(agyBin)
			c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewConsole}
			return c.Run()
		})
		if err != nil {
			a.notify(i18n.Pick(lang, "Sign-in cancelled", "添加账号未完成"), err.Error(), false)
			return
		}
		cfg, _ := a.st.LoadConfig()
		a.notify(
			i18n.Pick(lang, "Account Added", "添加成功"),
			acct.Label(cfg.Settings.MaskEmails),
			false,
		)
	}()
}

func (a *trayApp) editAlias(acc store.Account) {
	cfg, _ := a.st.LoadConfig()
	lang := i18n.Resolve(cfg.Settings.Language)
	a.panel.suppressDismiss.Store(true)
	newAlias, ok := showInputDialog(
		lang,
		i18n.Pick(lang, "Set Account Alias", "设置账号别名"),
		i18n.Pick(lang,
			fmt.Sprintf("Short name for %s (empty to clear):", acc.DisplayEmail(cfg.Settings.MaskEmails)),
			fmt.Sprintf("为 %s 设置简称（留空则清除）：", acc.DisplayEmail(cfg.Settings.MaskEmails)),
		),
		acc.Alias,
	)
	a.panel.suppressDismiss.Store(false)
	if !ok {
		return
	}
	if _, err := a.st.SetAlias(acc.ID, newAlias); err != nil {
		a.notify(i18n.Pick(lang, "Alias update failed", "设置别名失败"), err.Error(), true)
		return
	}
	a.refreshTrayVisuals()
	a.panel.redraw()
}

func (a *trayApp) removeAccount(acc store.Account) {
	cfg, _ := a.st.LoadConfig()
	lang := i18n.Resolve(cfg.Settings.Language)
	label := acc.Label(cfg.Settings.MaskEmails)
	a.panel.suppressDismiss.Store(true)
	confirmed := showConfirmBox(
		i18n.Pick(lang, "Remove Account", "移除账号"),
		i18n.Pick(lang,
			fmt.Sprintf("Forget %q from agysw?\n\nYour active official Antigravity session will not be signed out.", label),
			fmt.Sprintf("确定从 agysw 移除「%s」吗？\n\n这不会登出官方客户端当前的会话。", label),
		),
	)
	a.panel.suppressDismiss.Store(false)
	if !confirmed {
		return
	}
	if _, err := a.st.Remove(acc.ID); err != nil {
		a.notify(i18n.Pick(lang, "Remove failed", "移除失败"), err.Error(), true)
		return
	}
	a.refreshTrayVisuals()
	a.panel.redraw()
	a.setFlash(i18n.Pick(lang, "Removed "+label, "已移除 "+label))
}

func (a *trayApp) updateCheckLoop() {
	// Initial silent check after 6s, then every 24h (strictly aoxzh/agysw GitHub Releases only).
	select {
	case <-a.watchStop:
		return
	case <-time.After(6 * time.Second):
	}
	a.silentCheckUpdate()

	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-a.watchStop:
			return
		case <-ticker.C:
			a.silentCheckUpdate()
		}
	}
}

func (a *trayApp) silentCheckUpdate() {
	info, err := updater.Check(version)
	if err != nil || info == nil || !info.Available {
		return
	}
	a.mu.Lock()
	alreadyNotified := a.updateInfo != nil && a.updateInfo.LatestVersion == info.LatestVersion
	a.updateInfo = info
	a.mu.Unlock()
	procPostMessageW.Call(a.hwnd, wmRefreshTray, 0, 0)
	if !alreadyNotified {
		lang := a.currentLang()
		a.notify(
			i18n.Pick(lang, "Update Available", "发现新版本"),
			i18n.Pick(lang,
				"agysw v"+info.LatestVersion+" is available. Open the tray panel to update.",
				"agysw v"+info.LatestVersion+" 已发布，点击托盘图标即可选择无感更新。",
			),
			false,
		)
	}
}

func (a *trayApp) promptAndApplyUpdate(manualCheck bool) {
	if !a.busy.CompareAndSwap(false, true) {
		return
	}
	lang := a.currentLang()
	a.mu.Lock()
	cached := a.updateInfo
	a.busyText = i18n.Pick(lang, "Checking GitHub Releases...", "正在检查 GitHub 新版本...")
	a.mu.Unlock()
	a.panel.redraw()

	go func() {
		releaseBusy := true
		defer func() {
			if releaseBusy {
				a.busy.Store(false)
				a.mu.Lock()
				a.busyText = ""
				a.mu.Unlock()
				procPostMessageW.Call(a.hwnd, wmRefreshTray, 0, 0)
			}
		}()

		info := cached
		if manualCheck || info == nil {
			var err error
			info, err = updater.Check(version)
			if err != nil {
				a.notify(i18n.Pick(lang, "Update check failed", "检查更新失败"), err.Error(), true)
				return
			}
			a.mu.Lock()
			a.updateInfo = info
			a.mu.Unlock()
		}

		if !info.Available {
			a.setFlash(i18n.Pick(lang, "Up to date (v"+info.CurrentVersion+")", "已是最新版本 (v"+info.CurrentVersion+")"))
			return
		}

		a.panel.suppressDismiss.Store(true)
		confirmed := showConfirmBox(
			i18n.Pick(lang, "Update agysw", "更新 agysw"),
			i18n.Pick(lang,
				fmt.Sprintf("A new version v%s is available (current: v%s).\n\nDownload from GitHub Releases, verify SHA-256, and update seamlessly now?\nYour saved accounts and logins will not be affected.", info.LatestVersion, info.CurrentVersion),
				fmt.Sprintf("发现新版本 v%s（当前版本: v%s）。\n\n是否从 GitHub Releases 下载、校验 SHA-256 并立即无感更新重启？\n您已保存的账号和登录凭证不会受任何影响。", info.LatestVersion, info.CurrentVersion),
			),
		)
		a.panel.suppressDismiss.Store(false)
		if !confirmed {
			return
		}

		a.mu.Lock()
		a.busyText = i18n.Pick(lang, "Updating to v"+info.LatestVersion+"...", "正在无感更新至 v"+info.LatestVersion+"...")
		a.mu.Unlock()
		procPostMessageW.Call(a.hwnd, wmRefreshTray, 0, 0)

		self, err := os.Executable()
		if err != nil {
			a.notify(i18n.Pick(lang, "Update failed", "更新失败"), err.Error(), true)
			return
		}
		if resolved, rErr := filepath.EvalSymlinks(self); rErr == nil {
			self = resolved
		}
		targetDir := filepath.Dir(self)
		if _, err := updater.ApplyToDir(info, targetDir); err != nil {
			a.notify(i18n.Pick(lang, "Update failed", "更新失败"), err.Error(), true)
			return
		}

		// Resolve canonical tray binary name (strip .old if self was renamed earlier).
		baseName := strings.TrimSuffix(filepath.Base(self), ".old")
		if baseName == "" {
			baseName = "agysw-tray.exe"
		}
		newTray := filepath.Join(targetDir, baseName)

		// Verify the freshly updated CLI binary runs cleanly if bundled alongside the tray.
		cliPath := filepath.Join(targetDir, "agysw.exe")
		if _, statErr := os.Stat(cliPath); statErr == nil {
			vCmd := exec.Command(cliPath, "--version")
			vCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
			if out, vErr := vCmd.CombinedOutput(); vErr != nil || !strings.HasPrefix(strings.TrimSpace(string(out)), "agysw ") {
				a.notify(i18n.Pick(lang, "Update verification failed", "更新校验失败"), fmt.Sprintf("agysw --version failed: %v %s", vErr, strings.TrimSpace(string(out))), true)
				return
			}
		}

		// Release singleton mutex BEFORE spawning the updated binary so the new instance
		// acquires ownership immediately without waiting or racing against our shutdown.
		a.releaseSingletonMutex()

		cmd := exec.Command(newTray, "--post-update")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000200 | 0x00000008}
		if err := cmd.Start(); err != nil {
			// Re-acquire singleton mutex if restart failed so this instance keeps running cleanly.
			a.mu.Lock()
			a.hMutex = acquireTrayMutex(false)
			a.mu.Unlock()
			a.notify(i18n.Pick(lang, "Restart failed", "重启失败"), err.Error(), true)
			return
		}

		releaseBusy = false
		// Ask UI thread to tear down cleanly via dedicated wmQuitApp message, plus a hard
		// failsafe exit timer so an open popup menu or modal loop can never trap this
		// outgoing process on "Updating...".
		procPostMessageW.Call(a.hwnd, wmQuitApp, 0, 0)
		time.AfterFunc(1500*time.Millisecond, func() {
			a.removeTrayIcon()
			os.Exit(0)
		})
	}()
}

func appendMenuItem(hMenu, flags, id uintptr, text string) {
	p, _ := syscall.UTF16PtrFromString(text)
	procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(p)))
}

func appendCheckItem(hMenu, id uintptr, text string, checked bool) {
	flags := uintptr(mfString)
	if checked {
		flags |= mfChecked
	}
	appendMenuItem(hMenu, flags, id, text)
}

func appendMenuSeparator(hMenu uintptr) {
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
}

func appendSubMenu(parent, sub uintptr, text string) {
	p, _ := syscall.UTF16PtrFromString(text)
	procAppendMenuW.Call(parent, mfPopup, sub, uintptr(unsafe.Pointer(p)))
}

func copyUTF16(dst []uint16, s string) {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}
