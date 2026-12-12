//go:build windows

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strings"
	"syscall"
	"unicode"
	"unsafe"

	"agysw/internal/i18n"
	"agysw/internal/store"
	"agysw/internal/token"
)

const (
	panelLogicalWidth = 352

	dtLeft        = 0x00000000
	dtCenter      = 0x00000001
	dtRight       = 0x00000002
	dtVCenter     = 0x00000004
	dtSingleLine  = 0x00000020
	dtNoPrefix    = 0x00000800
	dtEndEllipsis = 0x00008000
	dtCalcRect    = 0x00000400

	bkTransparent    = 1
	cleartypeQuality = 5
	srccopy          = 0x00CC0020
)

var (
	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procBitBlt             = gdi32.NewProc("BitBlt")
	procSetBkMode          = gdi32.NewProc("SetBkMode")
	procSetTextColor       = gdi32.NewProc("SetTextColor")
	procDrawTextW          = user32.NewProc("DrawTextW")
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type rgb struct {
	R, G, B uint8
}

func (c rgb) colorref() uintptr {
	return uintptr(uint32(c.R) | uint32(c.G)<<8 | uint32(c.B)<<16)
}

type themePalette struct {
	Dark           bool
	Bg             rgb
	Border         rgb
	CardBg         rgb
	CardHover      rgb
	CardActiveBg   rgb
	CardBorder     rgb
	CardActiveBdr  rgb
	TextPrimary    rgb
	TextSecondary  rgb
	TextMuted      rgb
	Divider        rgb
	IconBtnHover   rgb
	IconGlyph      rgb
	ActivePillBg   rgb
	ActivePillTxt  rgb
	SwitchPillBg   rgb
	SwitchPillTxt  rgb
	GCPPillBg      rgb
	GCPPillTxt     rgb
	PinStar        rgb
	PrimaryBtnBg   rgb
	PrimaryBtnHov  rgb
	PrimaryBtnTxt  rgb
	SecBtnBg       rgb
	SecBtnHov      rgb
	SecBtnBorder   rgb
	SecBtnTxt      rgb
	BannerBg       rgb
	BannerHover    rgb
	BannerBorder   rgb
	BannerText     rgb
	StatusGreen    rgb
	StatusGray     rgb
	StatusBlue     rgb
}

func paletteFor(dark bool) themePalette {
	if dark {
		return themePalette{
			Dark:          true,
			Bg:            rgb{22, 25, 34},
			Border:        rgb{46, 52, 68},
			CardBg:        rgb{31, 35, 47},
			CardHover:     rgb{38, 43, 58},
			CardActiveBg:  rgb{26, 39, 64},
			CardBorder:    rgb{46, 52, 69},
			CardActiveBdr: rgb{59, 130, 246},
			TextPrimary:   rgb{243, 246, 251},
			TextSecondary: rgb{156, 166, 188},
			TextMuted:     rgb{106, 117, 140},
			Divider:       rgb{40, 45, 60},
			IconBtnHover:  rgb{42, 48, 64},
			IconGlyph:     rgb{182, 192, 212},
			ActivePillBg:  rgb{17, 54, 42},
			ActivePillTxt: rgb{52, 211, 153},
			SwitchPillBg:  rgb{30, 58, 108},
			SwitchPillTxt: rgb{147, 197, 253},
			GCPPillBg:     rgb{48, 35, 74},
			GCPPillTxt:    rgb{196, 148, 255},
			PinStar:       rgb{250, 204, 21},
			PrimaryBtnBg:  rgb{37, 99, 235},
			PrimaryBtnHov: rgb{59, 130, 246},
			PrimaryBtnTxt: rgb{255, 255, 255},
			SecBtnBg:      rgb{33, 38, 52},
			SecBtnHov:     rgb{43, 49, 66},
			SecBtnBorder:  rgb{54, 62, 82},
			SecBtnTxt:     rgb{226, 232, 240},
			BannerBg:      rgb{25, 43, 72},
			BannerHover:   rgb{32, 54, 88},
			BannerBorder:  rgb{59, 130, 246},
			BannerText:    rgb{147, 197, 253},
			StatusGreen:   rgb{34, 197, 94},
			StatusGray:    rgb{118, 129, 150},
			StatusBlue:    rgb{96, 165, 250},
		}
	}
	return themePalette{
		Dark:          false,
		Bg:            rgb{248, 250, 253},
		Border:        rgb{216, 224, 236},
		CardBg:        rgb{255, 255, 255},
		CardHover:     rgb{241, 245, 251},
		CardActiveBg:  rgb{238, 245, 255},
		CardBorder:    rgb{226, 232, 240},
		CardActiveBdr: rgb{37, 99, 235},
		TextPrimary:   rgb{15, 23, 42},
		TextSecondary: rgb{71, 85, 105},
		TextMuted:     rgb{130, 145, 165},
		Divider:       rgb{226, 232, 240},
		IconBtnHover:  rgb{232, 238, 247},
		IconGlyph:     rgb{71, 85, 105},
		ActivePillBg:  rgb{220, 252, 231},
		ActivePillTxt: rgb{21, 128, 61},
		SwitchPillBg:  rgb{219, 234, 254},
		SwitchPillTxt: rgb{29, 78, 216},
		GCPPillBg:     rgb{243, 232, 255},
		GCPPillTxt:    rgb{126, 34, 206},
		PinStar:       rgb{217, 119, 6},
		PrimaryBtnBg:  rgb{37, 99, 235},
		PrimaryBtnHov: rgb{29, 78, 216},
		PrimaryBtnTxt: rgb{255, 255, 255},
		SecBtnBg:      rgb{255, 255, 255},
		SecBtnHov:     rgb{241, 245, 249},
		SecBtnBorder:  rgb{203, 213, 225},
		SecBtnTxt:     rgb{30, 41, 59},
		BannerBg:      rgb{239, 246, 255},
		BannerHover:   rgb{219, 234, 254},
		BannerBorder:  rgb{96, 165, 250},
		BannerText:    rgb{29, 78, 216},
		StatusGreen:   rgb{22, 163, 74},
		StatusGray:    rgb{148, 163, 184},
		StatusBlue:    rgb{37, 99, 235},
	}
}

type hitKind int

const (
	hitNone hitKind = iota
	hitRefresh
	hitMore
	hitAccount
	hitCaptureUnknown
	hitAddAccount
	hitCaptureBtn
	hitUpdateBanner
)

type hitTarget struct {
	kind  hitKind
	index int
	rect  winRect // in physical pixels
}

type panelModel struct {
	Lang             i18n.Lang
	Accounts         []store.Account
	LiveID           string
	LiveEmail        string
	LiveUnknown      bool
	PinnedID         string
	KeepPinned       bool
	MaskEmails       bool
	DesktopInstalled bool
	DesktopRunning   bool
	UpdateVersion    string // non-empty when a newer GitHub release is available
	LoadError        string // non-empty if config.json could not be read
	BusyText         string
	FlashText        string
	HoverKind        hitKind
	HoverIndex       int
}

type dibCanvas struct {
	w, h   int
	scale  float64
	hdc    uintptr
	hbm    uintptr
	oldBmp uintptr
	pixels []byte
}

func newDIBCanvas(w, h int, scale float64) *dibCanvas {
	hdc, _, _ := procCreateCompatibleDC.Call(0)
	if hdc == 0 {
		return nil
	}
	bmi := bitmapInfo{
		BmiHeader: bitmapInfoHeader{
			BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			BiWidth:       int32(w),
			BiHeight:      -int32(h), // top-down
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: 0,
		},
	}
	var bits unsafe.Pointer
	hbm, _, _ := procCreateDIBSection.Call(hdc, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		procDeleteDC.Call(hdc)
		return nil
	}
	oldBmp, _, _ := procSelectObject.Call(hdc, hbm)
	return &dibCanvas{
		w:      w,
		h:      h,
		scale:  scale,
		hdc:    hdc,
		hbm:    hbm,
		oldBmp: oldBmp,
		pixels: unsafe.Slice((*byte)(bits), w*h*4),
	}
}

func (c *dibCanvas) destroy() {
	if c == nil {
		return
	}
	procSelectObject.Call(c.hdc, c.oldBmp)
	procDeleteObject.Call(c.hbm)
	procDeleteDC.Call(c.hdc)
}

func (c *dibCanvas) sc(v float64) float64 { return v * c.scale }
func (c *dibCanvas) si(v float64) int     { return int(math.Round(v * c.scale)) }

func (c *dibCanvas) fillSolid(col rgb) {
	for i := 0; i < len(c.pixels); i += 4 {
		c.pixels[i+0] = col.B
		c.pixels[i+1] = col.G
		c.pixels[i+2] = col.R
		c.pixels[i+3] = 255
	}
}

func (c *dibCanvas) blendPixel(x, y int, col rgb, alpha float64) {
	if x < 0 || x >= c.w || y < 0 || y >= c.h || alpha <= 0 {
		return
	}
	if alpha >= 1 {
		idx := (y*c.w + x) * 4
		c.pixels[idx+0] = col.B
		c.pixels[idx+1] = col.G
		c.pixels[idx+2] = col.R
		c.pixels[idx+3] = 255
		return
	}
	idx := (y*c.w + x) * 4
	inv := 1 - alpha
	c.pixels[idx+0] = uint8(math.Round(float64(col.B)*alpha + float64(c.pixels[idx+0])*inv))
	c.pixels[idx+1] = uint8(math.Round(float64(col.G)*alpha + float64(c.pixels[idx+1])*inv))
	c.pixels[idx+2] = uint8(math.Round(float64(col.R)*alpha + float64(c.pixels[idx+2])*inv))
	c.pixels[idx+3] = 255
}

func (c *dibCanvas) drawRoundedRect(x, y, w, h, r float64, fill rgb, border *rgb, borderW float64) {
	x0 := max(0, int(math.Floor(x-2)))
	y0 := max(0, int(math.Floor(y-2)))
	x1 := min(c.w-1, int(math.Ceil(x+w+2)))
	y1 := min(c.h-1, int(math.Ceil(y+h+2)))
	cx, cy := x+w/2, y+h/2
	hx, hy := w/2-r, h/2-r
	if hx < 0 {
		hx = 0
	}
	if hy < 0 {
		hy = 0
	}
	for py := y0; py <= y1; py++ {
		fy := float64(py) + 0.5 - cy
		dy := math.Abs(fy) - hy
		for px := x0; px <= x1; px++ {
			fx := float64(px) + 0.5 - cx
			dx := math.Abs(fx) - hx
			dist := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
			outerCov := clamp01(0.5 - dist)
			if outerCov <= 0 {
				continue
			}
			if border != nil && borderW > 0 {
				innerCov := clamp01(0.5 - (dist + borderW))
				if innerCov < outerCov {
					// Draw border outer, fill inner smoothly.
					c.blendPixel(px, py, *border, outerCov)
					if innerCov > 0 {
						c.blendPixel(px, py, fill, innerCov)
					}
					continue
				}
			}
			c.blendPixel(px, py, fill, outerCov)
		}
	}
}

func (c *dibCanvas) drawCircleGradient(cx, cy, rad float64, topCol, botCol rgb) {
	x0 := max(0, int(math.Floor(cx-rad-2)))
	y0 := max(0, int(math.Floor(cy-rad-2)))
	x1 := min(c.w-1, int(math.Ceil(cx+rad+2)))
	y1 := min(c.h-1, int(math.Ceil(cy+rad+2)))
	for py := y0; py <= y1; py++ {
		fy := float64(py) + 0.5
		t := clamp01((fy - (cy - rad)) / (2 * rad))
		col := rgb{
			R: uint8(math.Round(float64(topCol.R)*(1-t) + float64(botCol.R)*t)),
			G: uint8(math.Round(float64(topCol.G)*(1-t) + float64(botCol.G)*t)),
			B: uint8(math.Round(float64(topCol.B)*(1-t) + float64(botCol.B)*t)),
		}
		for px := x0; px <= x1; px++ {
			fx := float64(px) + 0.5
			cov := clamp01(rad + 0.5 - math.Hypot(fx-cx, fy-cy))
			if cov > 0 {
				c.blendPixel(px, py, col, cov)
			}
		}
	}
}

func (c *dibCanvas) drawLine(x1, y1, x2, y2, thickness float64, col rgb) {
	pad := thickness + 2
	x0 := max(0, int(math.Floor(math.Min(x1, x2)-pad)))
	y0 := max(0, int(math.Floor(math.Min(y1, y2)-pad)))
	xm := min(c.w-1, int(math.Ceil(math.Max(x1, x2)+pad)))
	ym := min(c.h-1, int(math.Ceil(math.Max(y1, y2)+pad)))
	halfW := thickness / 2.0
	for py := y0; py <= ym; py++ {
		fy := float64(py) + 0.5
		for px := x0; px <= xm; px++ {
			fx := float64(px) + 0.5
			d := distSeg(fx, fy, x1, y1, x2, y2)
			cov := clamp01(halfW + 0.5 - d)
			if cov > 0 {
				c.blendPixel(px, py, col, cov)
			}
		}
	}
}

func (c *dibCanvas) drawArc(cx, cy, rad, thickness, startDeg, endDeg float64, col rgb) {
	pad := rad + thickness + 2
	x0 := max(0, int(math.Floor(cx-pad)))
	y0 := max(0, int(math.Floor(cy-pad)))
	x1 := min(c.w-1, int(math.Ceil(cx+pad)))
	y1 := min(c.h-1, int(math.Ceil(cy+pad)))
	halfW := thickness / 2.0
	for py := y0; py <= y1; py++ {
		fy := float64(py) + 0.5 - cy
		for px := x0; px <= x1; px++ {
			fx := float64(px) + 0.5 - cx
			ang := math.Atan2(fy, fx) * 180.0 / math.Pi
			if ang < 0 {
				ang += 360
			}
			inArc := false
			if startDeg <= endDeg {
				inArc = ang >= startDeg && ang <= endDeg
			} else {
				inArc = ang >= startDeg || ang <= endDeg
			}
			if !inArc {
				continue
			}
			d := math.Abs(math.Hypot(fx, fy) - rad)
			cov := clamp01(halfW + 0.5 - d)
			if cov > 0 {
				c.blendPixel(px, py, col, cov)
			}
		}
	}
}

func (c *dibCanvas) drawImageScaled(src *image.NRGBA, dstX, dstY, dstW, dstH int) {
	if src == nil || dstW <= 0 || dstH <= 0 {
		return
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for dy := 0; dy < dstH; dy++ {
		sy := (float64(dy) + 0.5) * float64(sh) / float64(dstH) - 0.5
		for dx := 0; dx < dstW; dx++ {
			sx := (float64(dx) + 0.5) * float64(sw) / float64(dstW) - 0.5
			col, a := bilinearSample(src, sx, sy)
			if a > 0 {
				c.blendPixel(dstX+dx, dstY+dy, col, a)
			}
		}
	}
}

func bilinearSample(src *image.NRGBA, sx, sy float64) (rgb, float64) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	x0 := int(math.Floor(sx))
	y0 := int(math.Floor(sy))
	fx := sx - float64(x0)
	fy := sy - float64(y0)
	sample := func(x, y int) (r, g, bl, a float64) {
		if x < 0 {
			x = 0
		} else if x >= w {
			x = w - 1
		}
		if y < 0 {
			y = 0
		} else if y >= h {
			y = h - 1
		}
		c := src.NRGBAAt(x, y)
		a = float64(c.A) / 255.0
		return float64(c.R) * a, float64(c.G) * a, float64(c.B) * a, a
	}
	r00, g00, b00, a00 := sample(x0, y0)
	r10, g10, b10, a10 := sample(x0+1, y0)
	r01, g01, b01, a01 := sample(x0, y0+1)
	r11, g11, b11, a11 := sample(x0+1, y0+1)

	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy
	a := a00*w00 + a10*w10 + a01*w01 + a11*w11
	if a <= 0.001 {
		return rgb{}, 0
	}
	r := (r00*w00 + r10*w10 + r01*w01 + r11*w11) / a
	g := (g00*w00 + g10*w10 + g01*w01 + g11*w11) / a
	bl := (b00*w00 + b10*w10 + b01*w01 + b11*w11) / a
	return rgb{
		R: uint8(math.Round(clamp01(r/255.0) * 255)),
		G: uint8(math.Round(clamp01(g/255.0) * 255)),
		B: uint8(math.Round(clamp01(bl/255.0) * 255)),
	}, a
}

func distSeg(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-x1, py-y1)
	}
	t := clamp01(((px-x1)*dx + (py-y1)*dy) / l2)
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

func (c *dibCanvas) makeFont(logicalPx float64, weight int, lang i18n.Lang) uintptr {
	px := -int32(math.Round(logicalPx * c.scale))
	face := "Segoe UI"
	if lang == i18n.LangZH {
		face = "Microsoft YaHei UI"
	}
	facePtr, _ := syscall.UTF16PtrFromString(face)
	h, _, _ := procCreateFontW.Call(
		uintptr(uint32(px)),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		1, 0, 0,
		cleartypeQuality,
		0,
		uintptr(unsafe.Pointer(facePtr)),
	)
	return h
}

func (c *dibCanvas) drawText(text string, x, y, w, h float64, font uintptr, col rgb, flags uint32) {
	if text == "" {
		return
	}
	u, err := syscall.UTF16FromString(text)
	if err != nil || len(u) <= 1 {
		return
	}
	old, _, _ := procSelectObject.Call(c.hdc, font)
	defer procSelectObject.Call(c.hdc, old)
	procSetBkMode.Call(c.hdc, bkTransparent)
	procSetTextColor.Call(c.hdc, col.colorref())

	rc := winRect{
		Left:   int32(math.Round(x)),
		Top:    int32(math.Round(y)),
		Right:  int32(math.Round(x + w)),
		Bottom: int32(math.Round(y + h)),
	}
	procDrawTextW.Call(c.hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&rc)), uintptr(flags|dtNoPrefix))
}

func (c *dibCanvas) measureTextWidth(text string, font uintptr) float64 {
	if text == "" {
		return 0
	}
	u, err := syscall.UTF16FromString(text)
	if err != nil || len(u) <= 1 {
		return 0
	}
	old, _, _ := procSelectObject.Call(c.hdc, font)
	defer procSelectObject.Call(c.hdc, old)
	var rc winRect
	procDrawTextW.Call(c.hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&rc)), uintptr(dtSingleLine|dtCalcRect|dtNoPrefix))
	return float64(rc.Right - rc.Left)
}

func (c *dibCanvas) fixOpaqueAlpha() {
	for i := 3; i < len(c.pixels); i += 4 {
		c.pixels[i] = 255
	}
}

func avatarPalette(seed string) (rgb, rgb) {
	pairs := [][2]rgb{
		{{59, 130, 246}, {37, 99, 235}},   // Cobalt
		{{16, 185, 129}, {5, 150, 105}},   // Emerald
		{{139, 92, 246}, {109, 40, 217}},  // Violet
		{{14, 165, 233}, {2, 132, 199}},   // Sky
		{{245, 158, 11}, {217, 119, 6}},   // Amber
		{{236, 72, 153}, {219, 39, 119}},  // Rose
	}
	var sum int
	for _, r := range seed {
		sum = sum*31 + int(r)
	}
	if sum < 0 {
		sum = -sum
	}
	p := pairs[sum%len(pairs)]
	return p[0], p[1]
}

func initialRune(a store.Account) string {
	src := strings.TrimSpace(a.Alias)
	if src == "" {
		src = strings.TrimSpace(a.Email)
	}
	for _, r := range src {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "A"
}

// computePanelLogicalHeight computes the exact dynamic logical height for the flyout panel.
func computePanelLogicalHeight(m panelModel) int {
	h := 16 + 44 + 12 // top pad + header + gap
	if len(m.Accounts) == 0 {
		h += 74 + 12
	} else {
		n := len(m.Accounts)
		if n > 6 {
			n = 6 // clean cap for extreme counts (remaining still available in CLI/menu)
		}
		h += n*62 + (n-1)*8 + 12
	}
	if m.LiveUnknown {
		h += 42 + 10
	}
	if m.UpdateVersion != "" {
		h += 38 + 10
	}
	h += 1 + 12 + 36 + 10 + 18 + 12 // divider + gap + footer buttons + gap + trust footer + bottom pad
	return h
}

// renderPanel renders the full Fluent Design flyout onto a newly allocated DIB and returns hit targets.
func renderPanel(m panelModel, dark bool, scale float64) (*dibCanvas, []hitTarget) {
	pal := paletteFor(dark)
	logW := float64(panelLogicalWidth)
	logH := float64(computePanelLogicalHeight(m))
	physW := int(math.Round(logW * scale))
	physH := int(math.Round(logH * scale))

	c := newDIBCanvas(physW, physH, scale)
	if c == nil {
		return nil, nil
	}
	c.fillSolid(pal.Bg)

	fTitle := c.makeFont(15.5, 600, m.Lang)
	fSub := c.makeFont(11.5, 400, m.Lang)
	fCardTitle := c.makeFont(13.5, 600, m.Lang)
	fCardSub := c.makeFont(11.5, 400, m.Lang)
	fAvatar := c.makeFont(14.5, 700, i18n.LangEN)
	fBadge := c.makeFont(11.0, 600, m.Lang)
	fBtn := c.makeFont(12.5, 600, m.Lang)
	fMicro := c.makeFont(10.5, 400, m.Lang)
	defer func() {
		for _, f := range []uintptr{fTitle, fSub, fCardTitle, fCardSub, fAvatar, fBadge, fBtn, fMicro} {
			if f != 0 {
				procDeleteObject.Call(f)
			}
		}
	}()

	var hits []hitTarget
	pad := 16.0
	y := 16.0

	// 1. Header Row
	iconSz := c.si(34)
	c.drawImageScaled(getEmbeddedIcon64(), c.si(pad), c.si(y+4), iconSz, iconSz)

	// Right header icon buttons: More (⋯) & Refresh (↻)
	btnSz := 28.0
	moreX := logW - pad - btnSz
	refX := moreX - 6 - btnSz
	btnY := y + 7

	drawIconBtn := func(kind hitKind, bx float64) {
		if m.HoverKind == kind {
			c.drawRoundedRect(c.sc(bx), c.sc(btnY), c.sc(btnSz), c.sc(btnSz), c.sc(7), pal.IconBtnHover, nil, 0)
		}
		hits = append(hits, hitTarget{
			kind: kind,
			rect: winRect{Left: int32(c.si(bx)), Top: int32(c.si(btnY)), Right: int32(c.si(bx + btnSz)), Bottom: int32(c.si(btnY + btnSz))},
		})
	}
	drawIconBtn(hitRefresh, refX)
	drawIconBtn(hitMore, moreX)

	// Draw crisp Refresh vector glyph
	rcx, rcy := c.sc(refX+btnSz/2), c.sc(btnY+btnSz/2)
	c.drawArc(rcx, rcy, c.sc(5.8), c.sc(1.6), 35, 325, pal.IconGlyph)
	// Tiny arrowhead on top-right of arc
	ax, ay := rcx+c.sc(4.4), rcy-c.sc(3.8)
	c.drawLine(ax, ay, ax-c.sc(3.2), ay-c.sc(0.4), c.sc(1.5), pal.IconGlyph)
	c.drawLine(ax, ay, ax-c.sc(0.2), ay-c.sc(3.2), c.sc(1.5), pal.IconGlyph)

	// Draw crisp More (⋯) three dots
	mcx, mcy := c.sc(moreX+btnSz/2), c.sc(btnY+btnSz/2)
	for _, off := range []float64{-4.6, 0, 4.6} {
		c.drawCircleGradient(mcx+c.sc(off), mcy, c.sc(1.45), pal.IconGlyph, pal.IconGlyph)
	}

	// Header title & subtitle
	titleX := pad + 44
	titleW := refX - 8 - titleX
	titleText := i18n.Pick(m.Lang, "Antigravity Accounts", "Antigravity 账号切换")
	c.drawText(titleText, c.sc(titleX), c.sc(y+1), c.sc(titleW), c.sc(22), fTitle, pal.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	// Subtitle status dot + text
	dotCol := pal.StatusGray
	var subText string
	switch {
	case m.BusyText != "":
		dotCol = pal.StatusBlue
		subText = m.BusyText
	case m.FlashText != "":
		dotCol = pal.StatusGreen
		subText = m.FlashText
	default:
		if m.DesktopRunning {
			dotCol = pal.StatusGreen
		}
		cntEn := fmt.Sprintf("%d accounts", len(m.Accounts))
		if len(m.Accounts) == 1 {
			cntEn = "1 account"
		}
		cntZh := fmt.Sprintf("%d 个账号", len(m.Accounts))
		deskEn := "Desktop stopped"
		deskZh := "桌面端未运行"
		if !m.DesktopInstalled {
			deskEn = "CLI mode"
			deskZh = "CLI 模式"
		} else if m.DesktopRunning {
			deskEn = "Desktop running"
			deskZh = "桌面端运行中"
		}
		subText = i18n.Pick(m.Lang, cntEn+" · "+deskEn, cntZh+" · "+deskZh)
	}
	c.drawCircleGradient(c.sc(titleX+4), c.sc(y+31.5), c.sc(3.4), dotCol, dotCol)
	c.drawText(subText, c.sc(titleX+12), c.sc(y+22), c.sc(titleW-12), c.sc(19), fSub, pal.TextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	y += 44 + 12

	// 2. Account Cards
	cardW := logW - pad*2
	if m.LoadError != "" && len(m.Accounts) == 0 {
		bdr := pal.BannerBorder
		c.drawRoundedRect(c.sc(pad), c.sc(y), c.sc(cardW), c.sc(74), c.sc(11), pal.CardBg, &bdr, c.sc(1))
		errTitle := i18n.Pick(m.Lang, "Failed to load account state", "读取账号状态失败")
		c.drawText(errTitle, c.sc(pad+14), c.sc(y+14), c.sc(cardW-28), c.sc(22), fCardTitle, pal.TextPrimary, dtCenter|dtVCenter|dtSingleLine)
		c.drawText(m.LoadError, c.sc(pad+14), c.sc(y+38), c.sc(cardW-28), c.sc(22), fCardSub, pal.TextSecondary, dtCenter|dtVCenter|dtSingleLine|dtEndEllipsis)
		y += 74 + 12
	} else if len(m.Accounts) == 0 {
		bdr := pal.CardBorder
		c.drawRoundedRect(c.sc(pad), c.sc(y), c.sc(cardW), c.sc(74), c.sc(11), pal.CardBg, &bdr, c.sc(1))
		emptyTitle := i18n.Pick(m.Lang, "No saved accounts yet", "暂无已保存账号")
		emptySub := i18n.Pick(m.Lang, "Click Capture to save your signed-in account, or Add.", "点击下方「导入当前」保存已登录账号，或点击「添加新账号」。")
		c.drawText(emptyTitle, c.sc(pad+14), c.sc(y+14), c.sc(cardW-28), c.sc(22), fCardTitle, pal.TextPrimary, dtCenter|dtVCenter|dtSingleLine)
		c.drawText(emptySub, c.sc(pad+14), c.sc(y+38), c.sc(cardW-28), c.sc(22), fCardSub, pal.TextSecondary, dtCenter|dtVCenter|dtSingleLine|dtEndEllipsis)
		y += 74 + 12
	} else {
		shown := len(m.Accounts)
		if shown > 6 {
			shown = 6
		}
		for i := 0; i < shown; i++ {
			acc := m.Accounts[i]
			active := acc.ID == m.LiveID
			hovered := m.HoverKind == hitAccount && m.HoverIndex == i
			pinned := m.KeepPinned && m.PinnedID == acc.ID

			bg := pal.CardBg
			bdr := pal.CardBorder
			bdrW := 1.0
			if active {
				bg = pal.CardActiveBg
				bdr = pal.CardActiveBdr
				bdrW = 1.4
			} else if hovered {
				bg = pal.CardHover
			}

			const cardH = 62.0
			c.drawRoundedRect(c.sc(pad), c.sc(y), c.sc(cardW), c.sc(cardH), c.sc(11), bg, &bdr, c.sc(bdrW))
			hits = append(hits, hitTarget{
				kind:  hitAccount,
				index: i,
				rect:  winRect{Left: int32(c.si(pad)), Top: int32(c.si(y)), Right: int32(c.si(pad + cardW)), Bottom: int32(c.si(y + cardH))},
			})

			// Avatar circle with smooth gradient
			avTop, avBot := avatarPalette(acc.ID + acc.Email)
			avCX := pad + 12 + 18
			avCY := y + cardH/2
			c.drawCircleGradient(c.sc(avCX), c.sc(avCY), c.sc(17.5), avTop, avBot)
			c.drawText(initialRune(acc), c.sc(avCX-18), c.sc(avCY-18), c.sc(36), c.sc(36), fAvatar, rgb{255, 255, 255}, dtCenter|dtVCenter|dtSingleLine)

			// Right pill badge (Active or Hover Switch)
			rightEdge := pad + cardW - 12
			pillReserved := 0.0
			if active {
				pillText := i18n.Pick(m.Lang, "Active", "当前")
				tw := c.measureTextWidth(pillText, fBadge) / c.scale
				pw := tw + 27 // check icon + balanced horizontal padding
				ph := 22.0
				px := rightEdge - pw
				py := y + (cardH-ph)/2
				c.drawRoundedRect(c.sc(px), c.sc(py), c.sc(pw), c.sc(ph), c.sc(ph/2), pal.ActivePillBg, nil, 0)
				// Crisp checkmark inside pill
				c.drawLine(c.sc(px+7.5), c.sc(py+11.2), c.sc(px+10.0), c.sc(py+13.8), c.sc(1.6), pal.ActivePillTxt)
				c.drawLine(c.sc(px+10.0), c.sc(py+13.8), c.sc(px+14.5), c.sc(py+8.4), c.sc(1.6), pal.ActivePillTxt)
				c.drawText(pillText, c.sc(px+19.5), c.sc(py), c.sc(tw+4), c.sc(ph), fBadge, pal.ActivePillTxt, dtLeft|dtVCenter|dtSingleLine)
				pillReserved = pw + 8
			} else if hovered {
				pillText := i18n.Pick(m.Lang, "Switch", "切换")
				tw := c.measureTextWidth(pillText, fBadge) / c.scale
				pw := tw + 18
				ph := 22.0
				px := rightEdge - pw
				py := y + (cardH-ph)/2
				c.drawRoundedRect(c.sc(px), c.sc(py), c.sc(pw), c.sc(ph), c.sc(ph/2), pal.SwitchPillBg, nil, 0)
				c.drawText(pillText, c.sc(px), c.sc(py), c.sc(pw), c.sc(ph), fBadge, pal.SwitchPillTxt, dtCenter|dtVCenter|dtSingleLine)
				pillReserved = pw + 8
			}

			// Text lines
			tx := pad + 58
			twAvail := rightEdge - pillReserved - tx

			primary := acc.DisplayEmail(m.MaskEmails)
			secondary := i18n.Pick(m.Lang, "Personal · Local vault", "个人账号 · 本地加密凭据")
			if acc.AuthMethod == token.AuthMethodGCP {
				secondary = i18n.Pick(m.Lang, "GCP PayGo · "+acc.ProjectID, "GCP 按量计费 · "+acc.ProjectID)
			}
			if acc.Alias != "" {
				primary = acc.Alias
				secondary = acc.DisplayEmail(m.MaskEmails)
			}

			// Draw primary name + optional inline [GCP] tag & pin dot
			nameW := c.measureTextWidth(primary, fCardTitle) / c.scale
			extraW := 0.0
			if acc.AuthMethod == token.AuthMethodGCP {
				extraW += 36
			}
			if pinned {
				extraW += 16
			}
			drawNameW := math.Min(nameW+2, math.Max(40, twAvail-extraW))
			c.drawText(primary, c.sc(tx), c.sc(y+12), c.sc(drawNameW), c.sc(20), fCardTitle, pal.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

			curX := tx + drawNameW + 5
			if acc.AuthMethod == token.AuthMethodGCP && curX+34 <= tx+twAvail {
				c.drawRoundedRect(c.sc(curX), c.sc(y+14.5), c.sc(32), c.sc(15), c.sc(4), pal.GCPPillBg, nil, 0)
				c.drawText("GCP", c.sc(curX), c.sc(y+14), c.sc(32), c.sc(16), fMicro, pal.GCPPillTxt, dtCenter|dtVCenter|dtSingleLine)
				curX += 36
			}
			if pinned && curX+12 <= tx+twAvail {
				// Clean subtle gold pin diamond/dot
				c.drawCircleGradient(c.sc(curX+4), c.sc(y+22), c.sc(3.0), pal.PinStar, pal.PinStar)
			}

			c.drawText(secondary, c.sc(tx), c.sc(y+33), c.sc(twAvail), c.sc(18), fCardSub, pal.TextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

			y += cardH
			if i < shown-1 {
				y += 8
			}
		}
		y += 12
	}

	// 3. Optional Unregistered Live Account Banner
	if m.LiveUnknown {
		bg := pal.BannerBg
		if m.HoverKind == hitCaptureUnknown {
			bg = pal.BannerHover
		}
		bdr := pal.BannerBorder
		const bh = 42.0
		c.drawRoundedRect(c.sc(pad), c.sc(y), c.sc(cardW), c.sc(bh), c.sc(10), bg, &bdr, c.sc(1))
		hits = append(hits, hitTarget{
			kind: hitCaptureUnknown,
			rect: winRect{Left: int32(c.si(pad)), Top: int32(c.si(y)), Right: int32(c.si(pad + cardW)), Bottom: int32(c.si(y + bh))},
		})
		disp := m.LiveEmail
		if m.MaskEmails {
			disp = token.MaskEmail(disp)
		}
		txt := i18n.Pick(m.Lang, "+ Save active account ("+disp+")", "+ 导入当前已登录账号 ("+disp+")")
		c.drawText(txt, c.sc(pad+12), c.sc(y), c.sc(cardW-24), c.sc(bh), fBtn, pal.BannerText, dtCenter|dtVCenter|dtSingleLine|dtEndEllipsis)
		y += bh + 10
	}

	// 3b. Optional GitHub Update Available Banner
	if m.UpdateVersion != "" {
		bg := pal.ActivePillBg
		bdr := pal.ActivePillTxt
		if m.HoverKind == hitUpdateBanner {
			bg = pal.BannerHover
			bdr = pal.BannerBorder
		}
		const uh = 38.0
		c.drawRoundedRect(c.sc(pad), c.sc(y), c.sc(cardW), c.sc(uh), c.sc(10), bg, &bdr, c.sc(1))
		hits = append(hits, hitTarget{
			kind: hitUpdateBanner,
			rect: winRect{Left: int32(c.si(pad)), Top: int32(c.si(y)), Right: int32(c.si(pad + cardW)), Bottom: int32(c.si(y + uh))},
		})
		updTxt := i18n.Pick(m.Lang,
			"↑  Update available: v"+m.UpdateVersion+" — Click to update",
			"↑  发现新版本 v"+m.UpdateVersion+" — 点击无感更新",
		)
		c.drawText(updTxt, c.sc(pad+12), c.sc(y), c.sc(cardW-24), c.sc(uh), fBtn, pal.ActivePillTxt, dtCenter|dtVCenter|dtSingleLine|dtEndEllipsis)
		y += uh + 10
	}

	// 4. Hairline Divider
	c.drawRoundedRect(c.sc(pad), c.sc(y), c.sc(cardW), c.sc(1), 0, pal.Divider, nil, 0)
	y += 1 + 12

	// 5. Footer Buttons: Primary (+ Add Account) & Secondary (Capture)
	const btnH = 36.0
	secW := 104.0
	primW := cardW - secW - 8

	pBg := pal.PrimaryBtnBg
	if m.HoverKind == hitAddAccount {
		pBg = pal.PrimaryBtnHov
	}
	c.drawRoundedRect(c.sc(pad), c.sc(y), c.sc(primW), c.sc(btnH), c.sc(9), pBg, nil, 0)
	hits = append(hits, hitTarget{
		kind: hitAddAccount,
		rect: winRect{Left: int32(c.si(pad)), Top: int32(c.si(y)), Right: int32(c.si(pad + primW)), Bottom: int32(c.si(y + btnH))},
	})
	addTxt := i18n.Pick(m.Lang, "+  Add Account", "+  添加新账号")
	c.drawText(addTxt, c.sc(pad), c.sc(y), c.sc(primW), c.sc(btnH), fBtn, pal.PrimaryBtnTxt, dtCenter|dtVCenter|dtSingleLine)

	secX := pad + primW + 8
	sBg := pal.SecBtnBg
	if m.HoverKind == hitCaptureBtn {
		sBg = pal.SecBtnHov
	}
	sBdr := pal.SecBtnBorder
	c.drawRoundedRect(c.sc(secX), c.sc(y), c.sc(secW), c.sc(btnH), c.sc(9), sBg, &sBdr, c.sc(1))
	hits = append(hits, hitTarget{
		kind: hitCaptureBtn,
		rect: winRect{Left: int32(c.si(secX)), Top: int32(c.si(y)), Right: int32(c.si(secX + secW)), Bottom: int32(c.si(y + btnH))},
	})
	capTxt := i18n.Pick(m.Lang, "Capture", "导入当前")
	c.drawText(capTxt, c.sc(secX), c.sc(y), c.sc(secW), c.sc(btnH), fBtn, pal.SecBtnTxt, dtCenter|dtVCenter|dtSingleLine)

	y += btnH + 10

	// 6. Micro Trust Bar
	trustTxt := i18n.Pick(m.Lang, "Offline Vault  ·  Zero Proxy  ·  CLI & Desktop Sync", "凭据层纯离线  ·  零反代  ·  同步 CLI 与桌面端")
	c.drawText(trustTxt, c.sc(pad), c.sc(y), c.sc(cardW), c.sc(18), fMicro, pal.TextMuted, dtCenter|dtVCenter|dtSingleLine)

	c.fixOpaqueAlpha()
	return c, hits
}

// renderShowcasePNG renders the panel at 2x HiDPI inside a sleek rounded card with soft shadow for README docs.
func renderShowcasePNG(m panelModel, dark bool, outPath string) error {
	const scale = 2.0
	panel, _ := renderPanel(m, dark, scale)
	if panel == nil {
		return fmt.Errorf("failed to allocate DIB canvas")
	}
	defer panel.destroy()

	margin := 56
	outW := panel.w + margin*2
	outH := panel.h + margin*2
	img := image.NewNRGBA(image.Rect(0, 0, outW, outH))

	// Backdrop fill
	bg := color.NRGBA{R: 234, G: 239, B: 247, A: 255}
	if dark {
		bg = color.NRGBA{R: 13, G: 16, B: 23, A: 255}
	}
	for y := 0; y < outH; y++ {
		for x := 0; x < outW; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}

	// Draw soft analytical drop shadow + rounded card mask + crisp border.
	cardR := 24.0 // 12dp * 2x
	cx := float64(margin) + float64(panel.w)/2.0
	cy := float64(margin) + float64(panel.h)/2.0
	hx := float64(panel.w)/2.0 - cardR
	hy := float64(panel.h)/2.0 - cardR
	pal := paletteFor(dark)

	for y := 0; y < outH; y++ {
		for x := 0; x < outW; x++ {
			// Smooth Gaussian drop shadow (offset down by 6px, zero plateau step).
			sfx := float64(x) + 0.5 - cx
			sfy := float64(y) + 0.5 - (cy + 6.0)
			sd := math.Hypot(math.Max(math.Abs(sfx)-hx, 0), math.Max(math.Abs(sfy)-hy, 0)) + math.Min(math.Max(math.Abs(sfx)-hx, math.Abs(sfy)-hy), 0) - cardR
			if sd > 0 && sd < 52 {
				sigma := 18.0
				shA := math.Exp(-(sd*sd)/(2*sigma*sigma)) * 0.30
				if !dark {
					shA *= 0.55
				}
				dst := img.NRGBAAt(x, y)
				inv := 1 - shA
				img.SetNRGBA(x, y, color.NRGBA{
					R: uint8(math.Round(float64(dst.R) * inv)),
					G: uint8(math.Round(float64(dst.G) * inv)),
					B: uint8(math.Round(float64(dst.B) * inv)),
					A: 255,
				})
			}

			// Card mask
			fx := float64(x) + 0.5 - cx
			fy := float64(y) + 0.5 - cy
			d := math.Hypot(math.Max(math.Abs(fx)-hx, 0), math.Max(math.Abs(fy)-hy, 0)) + math.Min(math.Max(math.Abs(fx)-hx, math.Abs(fy)-hy), 0) - cardR
			cov := clamp01(0.5 - d)
			if cov <= 0 {
				continue
			}
			px := x - margin
			py := y - margin
			if px < 0 {
				px = 0
			} else if px >= panel.w {
				px = panel.w - 1
			}
			if py < 0 {
				py = 0
			} else if py >= panel.h {
				py = panel.h - 1
			}
			idx := (py*panel.w + px) * 4
			srcR := float64(panel.pixels[idx+2])
			srcG := float64(panel.pixels[idx+1])
			srcB := float64(panel.pixels[idx+0])

			// Subtle 2px crisp border at edge
			innerCov := clamp01(0.5 - (d + 2.0))
			if innerCov < 1 {
				bMix := 1 - innerCov
				srcR = srcR*innerCov + float64(pal.Border.R)*bMix
				srcG = srcG*innerCov + float64(pal.Border.G)*bMix
				srcB = srcB*innerCov + float64(pal.Border.B)*bMix
			}

			dst := img.NRGBAAt(x, y)
			inv := 1 - cov
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(srcR*cov + float64(dst.R)*inv)),
				G: uint8(math.Round(srcG*cov + float64(dst.G)*inv)),
				B: uint8(math.Round(srcB*cov + float64(dst.B)*inv)),
				A: 255,
			})
		}
	}

	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
