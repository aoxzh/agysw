//go:build windows

package main

import (
	"math"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	wsPopup       = 0x80000000
	wsExToolWin   = 0x00000080
	wsExTopmost   = 0x00000008
	swHide        = 0
	swShowNoAct   = 4
	swpNoActivate = 0x0010
	swpShowWindow = 0x0040
	hwndTopmost   = ^uintptr(0) // (HWND)-1

	wmPaint       = 0x000F
	wmEraseBkgnd  = 0x0014
	wmActivate    = 0x0006
	wmMouseMove   = 0x0200
	wmMouseLeave  = 0x02A3
	wmSetCursor   = 0x0020
	waInactive    = 0
	tmeLeave      = 0x00000002
	idcArrow      = 32512
	idcHand       = 32649
	monitorDef    = 0x00000002
	dwmwaDarkMode = 20
	dwmwaCorner   = 33
	dwmwaBorder   = 34
	dwmwcpRound   = 2
)

var (
	dwmapi                  = syscall.NewLazyDLL("dwmapi.dll")
	procDwmSetWindowAttr    = dwmapi.NewProc("DwmSetWindowAttribute")
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procInvalidateRect      = user32.NewProc("InvalidateRect")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procTrackMouseEvent     = user32.NewProc("TrackMouseEvent")
	procLoadCursorW         = user32.NewProc("LoadCursorW")
	procSetCursor           = user32.NewProc("SetCursor")
	procMonitorFromPoint    = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	procSetDpiAwareCtx      = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procIsWindowVisiblePanel = user32.NewProc("IsWindowVisible")

	panelClassOnce sync.Once
)

type paintStruct struct {
	Hdc        uintptr
	FErase     int32
	RcPaint    winRect
	FRestore   int32
	FIncUpdate int32
	RgbRes     [32]byte
}

type trackMouseEventStruct struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type flyoutPanel struct {
	owner           *trayApp
	hwnd            uintptr
	visible         bool
	suppressDismiss atomic.Bool
	trackingMouse   bool
	dark            bool
	scale           float64
	canvas          *dibCanvas
	hits            []hitTarget
	hoverKind       hitKind
	hoverIndex      int
	curArrow        uintptr
	curHand         uintptr
}

func enablePerMonitorDPIAwareness() {
	if procSetDpiAwareCtx.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
		ctx := ^uintptr(3)
		procSetDpiAwareCtx.Call(ctx)
	}
}

func isWindowsDarkTheme() bool {
	var hKey syscall.Handle
	subKey, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, subKey, 0, syscall.KEY_QUERY_VALUE, &hKey); err != nil {
		return true
	}
	defer syscall.RegCloseKey(hKey)

	valName, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
	var typ uint32
	var val uint32
	size := uint32(unsafe.Sizeof(val))
	if err := syscall.RegQueryValueEx(hKey, valName, nil, &typ, (*byte)(unsafe.Pointer(&val)), &size); err != nil {
		return true
	}
	return val == 0
}

func newFlyoutPanel(owner *trayApp) *flyoutPanel {
	p := &flyoutPanel{
		owner:      owner,
		scale:      1.0,
		hoverIndex: -1,
	}
	p.curArrow, _, _ = procLoadCursorW.Call(0, idcArrow)
	p.curHand, _, _ = procLoadCursorW.Call(0, idcHand)

	hInst := getModuleHandle()
	className, _ := syscall.UTF16PtrFromString("AgyswFlyoutPanelClass")
	panelClassOnce.Do(func() {
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(flyoutWndProc),
			HInstance:     hInst,
			HCursor:       p.curArrow,
			LpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})

	title, _ := syscall.UTF16PtrFromString("Antigravity Accounts")
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWin,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		0, 0, 352, 240,
		owner.hwnd, 0, hInst, 0,
	)
	p.hwnd = hwnd
	p.applyDWM(isWindowsDarkTheme())
	return p
}

func (p *flyoutPanel) destroy() {
	if p == nil {
		return
	}
	if p.canvas != nil {
		p.canvas.destroy()
		p.canvas = nil
	}
	if p.hwnd != 0 {
		procDestroyWindow.Call(p.hwnd)
		p.hwnd = 0
	}
}

func (p *flyoutPanel) applyDWM(dark bool) {
	if p.hwnd == 0 || procDwmSetWindowAttr.Find() != nil {
		return
	}
	var darkVal uint32
	if dark {
		darkVal = 1
	}
	procDwmSetWindowAttr.Call(p.hwnd, dwmwaDarkMode, uintptr(unsafe.Pointer(&darkVal)), unsafe.Sizeof(darkVal))

	corner := uint32(dwmwcpRound)
	procDwmSetWindowAttr.Call(p.hwnd, dwmwaCorner, uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner))

	pal := paletteFor(dark)
	borderColor := uint32(pal.Border.colorref())
	procDwmSetWindowAttr.Call(p.hwnd, dwmwaBorder, uintptr(unsafe.Pointer(&borderColor)), unsafe.Sizeof(borderColor))
}

func (p *flyoutPanel) windowScale() float64 {
	if p.hwnd != 0 && procGetDpiForWindow.Find() == nil {
		dpi, _, _ := procGetDpiForWindow.Call(p.hwnd)
		if dpi >= 96 && dpi <= 480 {
			return float64(dpi) / 96.0
		}
	}
	return 1.0
}

func (p *flyoutPanel) toggle() {
	if p.visible {
		p.hide()
		return
	}
	p.showNearCursor()
}

func (p *flyoutPanel) hide() {
	if !p.visible || p.hwnd == 0 {
		return
	}
	p.visible = false
	p.hoverKind = hitNone
	p.hoverIndex = -1
	procShowWindow.Call(p.hwnd, swHide)
}

func (p *flyoutPanel) showNearCursor() {
	if p.hwnd == 0 {
		return
	}
	p.dark = isWindowsDarkTheme()
	p.applyDWM(p.dark)
	p.hoverKind = hitNone
	p.hoverIndex = -1

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	// Determine target monitor work area before sizing.
	var work winRect
	hMon, _, _ := procMonitorFromPoint.Call(packPoint(pt), monitorDef)
	if hMon != 0 {
		mi := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
		procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		work = mi.RcWork
	} else {
		scrW, _, _ := procGetSystemMetrics.Call(smCxScreen)
		scrH, _, _ := procGetSystemMetrics.Call(smCyScreen)
		work = winRect{0, 0, int32(scrW), int32(scrH) - 48}
	}

	p.rebuildCanvas()
	if p.canvas == nil {
		return
	}
	w, h := int32(p.canvas.w), int32(p.canvas.h)
	margin := int32(math.Round(12 * p.scale))

	// Center horizontally near tray icon, sit neatly above taskbar, clamp within work area.
	x := pt.X - w/2
	y := work.Bottom - h - margin
	if pt.Y < work.Top+48 {
		// Top taskbar edge case
		y = work.Top + margin
	}
	if x+w > work.Right-margin {
		x = work.Right - w - margin
	}
	if x < work.Left+margin {
		x = work.Left + margin
	}
	if y < work.Top+margin {
		y = work.Top + margin
	}

	procSetWindowPos.Call(p.hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpShowWindow)
	procSetForegroundWindow.Call(p.hwnd)
	p.visible = true
	procInvalidateRect.Call(p.hwnd, 0, 0)
}

func (p *flyoutPanel) redraw() {
	if !p.visible || p.hwnd == 0 {
		return
	}
	prevW, prevH := 0, 0
	if p.canvas != nil {
		prevW, prevH = p.canvas.w, p.canvas.h
	}
	p.dark = isWindowsDarkTheme()
	p.applyDWM(p.dark)
	p.rebuildCanvas()
	if p.canvas != nil && (p.canvas.w != prevW || p.canvas.h != prevH) {
		var rc winRect
		procGetWindowRect.Call(p.hwnd, uintptr(unsafe.Pointer(&rc)))
		// Anchor bottom edge so panel grows upward cleanly above taskbar.
		newY := rc.Bottom - int32(p.canvas.h)
		procSetWindowPos.Call(p.hwnd, hwndTopmost, uintptr(rc.Left), uintptr(newY), uintptr(p.canvas.w), uintptr(p.canvas.h), swpNoActivate)
	}
	procInvalidateRect.Call(p.hwnd, 0, 0)
}

func (p *flyoutPanel) rebuildCanvas() {
	p.scale = p.windowScale()
	model := p.owner.buildPanelModel()
	model.HoverKind = p.hoverKind
	model.HoverIndex = p.hoverIndex

	newCanvas, hits := renderPanel(model, p.dark, p.scale)
	if newCanvas == nil {
		return
	}
	if p.canvas != nil {
		p.canvas.destroy()
	}
	p.canvas = newCanvas
	p.hits = hits
}

func (p *flyoutPanel) hitTest(x, y int32) (hitKind, int) {
	for _, h := range p.hits {
		if x >= h.rect.Left && x < h.rect.Right && y >= h.rect.Top && y < h.rect.Bottom {
			return h.kind, h.index
		}
	}
	return hitNone, -1
}

func flyoutWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if app == nil || app.panel == nil || app.panel.hwnd != hwnd {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}
	p := app.panel

	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 && p.canvas != nil {
			procBitBlt.Call(hdc, 0, 0, uintptr(p.canvas.w), uintptr(p.canvas.h), p.canvas.hdc, 0, 0, srccopy)
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmActivate:
		if (wParam & 0xFFFF) == waInactive {
			if !p.suppressDismiss.Load() {
				p.hide()
			}
		}
		return 0
	case wmKeyDown:
		if wParam == vkEscape {
			p.hide()
			return 0
		}
	case wmMouseMove:
		if !p.trackingMouse {
			tme := trackMouseEventStruct{
				CbSize:    uint32(unsafe.Sizeof(trackMouseEventStruct{})),
				DwFlags:   tmeLeave,
				HwndTrack: hwnd,
			}
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			p.trackingMouse = true
		}
		x := int32(int16(lParam & 0xFFFF))
		y := int32(int16((lParam >> 16) & 0xFFFF))
		kind, idx := p.hitTest(x, y)
		if kind != p.hoverKind || idx != p.hoverIndex {
			p.hoverKind = kind
			p.hoverIndex = idx
			p.rebuildCanvas()
			procInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmMouseLeave:
		p.trackingMouse = false
		if p.hoverKind != hitNone {
			p.hoverKind = hitNone
			p.hoverIndex = -1
			p.rebuildCanvas()
			procInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmSetCursor:
		if p.hoverKind != hitNone {
			procSetCursor.Call(p.curHand)
		} else {
			procSetCursor.Call(p.curArrow)
		}
		return 1
	case wmLButtonUp:
		x := int32(int16(lParam & 0xFFFF))
		y := int32(int16((lParam >> 16) & 0xFFFF))
		kind, idx := p.hitTest(x, y)
		p.owner.handlePanelClick(kind, idx)
		return 0
	case wmRButtonUp:
		x := int32(int16(lParam & 0xFFFF))
		y := int32(int16((lParam >> 16) & 0xFFFF))
		kind, idx := p.hitTest(x, y)
		if kind == hitAccount {
			p.owner.showAccountContextMenu(idx)
		}
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func packPoint(pt point) uintptr {
	return uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
}
