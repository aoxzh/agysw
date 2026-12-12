//go:build windows

package main

import (
	"math"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"agysw/internal/i18n"
)

const (
	wsCaption          = 0x00C00000
	wsSysMenu          = 0x00080000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsTabStop          = 0x00010000
	wsBorder           = 0x00800000
	wsExDlgModalFrame  = 0x00000001
	wsExClientEdge     = 0x00000200
	wsExTopMost        = 0x00000008
	esAutoHScroll      = 0x0080
	bsDefPushButton    = 0x0001
	bsPushButton       = 0x0000

	wmSetFont     = 0x0030
	wmCommand     = 0x0111
	wmKeyDown     = 0x0100
	wmClose       = 0x0010
	wmDestroy     = 0x0002
	vkReturn      = 0x0D
	vkEscape      = 0x1B
	swShow        = 5
	colorBtnFace  = 15
	smCxScreen    = 0
	smCyScreen    = 1
	idBtnOK       = 1001
	idBtnCancel   = 1002
	idEditControl = 1003
)

var (
	procCreateFontW       = gdi32.NewProc("CreateFontW")
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procGetWindowTextLenW = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW    = user32.NewProc("GetWindowTextW")
	procSetFocus          = user32.NewProc("SetFocus")
	procSendMessageW      = user32.NewProc("SendMessageW")
	procIsDialogMessageW  = user32.NewProc("IsDialogMessageW")
	procShowWindow        = user32.NewProc("ShowWindow")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procMessageBoxW       = user32.NewProc("MessageBoxW")

	inputClassOnce sync.Once
	inputState     struct {
		mu       sync.Mutex
		editHwnd uintptr
		result   string
		accepted bool
		done     bool
	}
)

// showInputDialog displays a native DPI-scaled Windows dialog to input a short text value.
func showInputDialog(lang i18n.Lang, title, promptText, initial string) (string, bool) {
	className, _ := syscall.UTF16PtrFromString("AgyswInputDialogClass")
	hInst := getModuleHandle()

	inputClassOnce.Do(func() {
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(inputDialogWndProc),
			HInstance:     hInst,
			HbrBackground: colorBtnFace + 1,
			LpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})

	inputState.mu.Lock()
	inputState.editHwnd = 0
	inputState.result = ""
	inputState.accepted = false
	inputState.done = false
	inputState.mu.Unlock()

	scale := 1.0
	if app != nil && app.panel != nil {
		scale = app.panel.windowScale()
	}
	sc := func(v float64) uintptr { return uintptr(int(math.Round(v * scale))) }

	width := int(math.Round(390 * scale))
	height := int(math.Round(176 * scale))
	scrW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	scrH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	x := (int(scrW) - width) / 2
	y := (int(scrH) - height) / 2

	titlePtr, _ := syscall.UTF16PtrFromString(title)
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExDlgModalFrame|wsExTopMost,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsCaption|wsSysMenu|wsVisible,
		uintptr(x), uintptr(y), uintptr(width), uintptr(height),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return "", false
	}

	fontFace := "Segoe UI"
	if lang == i18n.LangZH {
		fontFace = "Microsoft YaHei UI"
	}
	facePtr, _ := syscall.UTF16PtrFromString(fontFace)
	fPx := -int32(math.Round(14.5 * scale))
	hFont, _, _ := procCreateFontW.Call(
		uintptr(uint32(fPx)),
		0, 0, 0, 400, 0, 0, 0, 1, 0, 0, cleartypeQuality, 0,
		uintptr(unsafe.Pointer(facePtr)),
	)
	if hFont != 0 {
		defer procDeleteObject.Call(hFont)
	}

	staticClass, _ := syscall.UTF16PtrFromString("STATIC")
	promptPtr, _ := syscall.UTF16PtrFromString(promptText)
	lbl, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(staticClass)), uintptr(unsafe.Pointer(promptPtr)),
		wsChild|wsVisible,
		sc(16), sc(14), sc(344), sc(22), hwnd, 0, hInst, 0,
	)

	editClass, _ := syscall.UTF16PtrFromString("EDIT")
	initPtr, _ := syscall.UTF16PtrFromString(initial)
	edit, _, _ := procCreateWindowExW.Call(
		wsExClientEdge, uintptr(unsafe.Pointer(editClass)), uintptr(unsafe.Pointer(initPtr)),
		wsChild|wsVisible|wsTabStop|wsBorder|esAutoHScroll,
		sc(16), sc(42), sc(344), sc(28), hwnd, idEditControl, hInst, 0,
	)

	btnClass, _ := syscall.UTF16PtrFromString("BUTTON")
	okText, _ := syscall.UTF16PtrFromString(i18n.Pick(lang, "Save", "保存"))
	cancelText, _ := syscall.UTF16PtrFromString(i18n.Pick(lang, "Cancel", "取消"))
	okBtn, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(btnClass)), uintptr(unsafe.Pointer(okText)),
		wsChild|wsVisible|wsTabStop|bsDefPushButton,
		sc(190), sc(84), sc(80), sc(30), hwnd, idBtnOK, hInst, 0,
	)
	cancelBtn, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(btnClass)), uintptr(unsafe.Pointer(cancelText)),
		wsChild|wsVisible|wsTabStop|bsPushButton,
		sc(280), sc(84), sc(80), sc(30), hwnd, idBtnCancel, hInst, 0,
	)

	if hFont != 0 {
		for _, ctl := range []uintptr{lbl, edit, okBtn, cancelBtn} {
			procSendMessageW.Call(ctl, wmSetFont, hFont, 1)
		}
	}

	inputState.mu.Lock()
	inputState.editHwnd = edit
	inputState.mu.Unlock()

	procShowWindow.Call(hwnd, swShow)
	procSetForegroundWindow.Call(hwnd)
	procSetFocus.Call(edit)
	procSendMessageW.Call(edit, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL(0, -1)

	var msg winMsg
	for {
		inputState.mu.Lock()
		done := inputState.done
		inputState.mu.Unlock()
		if done {
			break
		}
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		if msg.Message == wmKeyDown {
			if msg.WParam == vkReturn {
				procSendMessageW.Call(hwnd, wmCommand, idBtnOK, 0)
				continue
			}
			if msg.WParam == vkEscape {
				procSendMessageW.Call(hwnd, wmCommand, idBtnCancel, 0)
				continue
			}
		}
		handled, _, _ := procIsDialogMessageW.Call(hwnd, uintptr(unsafe.Pointer(&msg)))
		if handled == 0 {
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}

	inputState.mu.Lock()
	res := strings.TrimSpace(inputState.result)
	ok := inputState.accepted
	inputState.mu.Unlock()
	return res, ok
}

func inputDialogWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmCommand:
		cmdID := uint16(wParam & 0xFFFF)
		if cmdID == idBtnOK {
			inputState.mu.Lock()
			edit := inputState.editHwnd
			inputState.mu.Unlock()
			text := readWindowText(edit)
			inputState.mu.Lock()
			inputState.result = text
			inputState.accepted = true
			inputState.done = true
			inputState.mu.Unlock()
			procDestroyWindow.Call(hwnd)
			return 0
		}
		if cmdID == idBtnCancel {
			inputState.mu.Lock()
			inputState.accepted = false
			inputState.done = true
			inputState.mu.Unlock()
			procDestroyWindow.Call(hwnd)
			return 0
		}
	case wmClose:
		inputState.mu.Lock()
		inputState.accepted = false
		inputState.done = true
		inputState.mu.Unlock()
		procDestroyWindow.Call(hwnd)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func readWindowText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	n, _, _ := procGetWindowTextLenW.Call(hwnd)
	buf := make([]uint16, n+2)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func showConfirmBox(title, body string) bool {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	bPtr, _ := syscall.UTF16PtrFromString(body)
	const (
		mbYesNo       = 0x00000004
		mbIconWarning = 0x00000030
		mbTopMost     = 0x00040000
		idYes         = 6
	)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(bPtr)), uintptr(unsafe.Pointer(tPtr)), mbYesNo|mbIconWarning|mbTopMost)
	return r == idYes
}
