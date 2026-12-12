//go:build windows

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
	"syscall"
	"unsafe"

	"agysw/internal/assets"
)

var (
	gdi32                = syscall.NewLazyDLL("gdi32.dll")
	procCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	procCreateBitmap     = gdi32.NewProc("CreateBitmap")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procCreateIconIndir  = user32.NewProc("CreateIconIndirect")
	procDestroyIcon      = user32.NewProc("DestroyIcon")

	icon64Once sync.Once
	icon64Img  *image.NRGBA
	icon32Once sync.Once
	icon32Img  *image.NRGBA
)

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type bitmapInfo struct {
	BmiHeader bitmapInfoHeader
	BmiColors [1]uint32
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

func decodeNRGBA(data []byte) *image.NRGBA {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	if nrgba, ok := img.(*image.NRGBA); ok {
		return nrgba
	}
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.SetNRGBA(x, y, color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
		}
	}
	return dst
}

func getEmbeddedIcon64() *image.NRGBA {
	icon64Once.Do(func() {
		icon64Img = decodeNRGBA(assets.Icon64PNG)
	})
	return icon64Img
}

func getEmbeddedIcon32() *image.NRGBA {
	icon32Once.Do(func() {
		icon32Img = decodeNRGBA(assets.Icon32PNG)
	})
	return icon32Img
}

// createTrayIcon builds a crisp 32x32 Win32 HICON from the embedded Nano Banana icon
// with an optional subtle status dot in the bottom-right corner.
func createTrayIcon(signedIn bool) uintptr {
	const size = 32
	bmi := bitmapInfo{
		BmiHeader: bitmapInfoHeader{
			BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			BiWidth:       size,
			BiHeight:      -size, // top-down DIB
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: 0,
		},
	}

	var bits unsafe.Pointer
	hColor, _, _ := procCreateDIBSection.Call(
		0,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hColor == 0 || bits == nil {
		return 0
	}
	defer procDeleteObject.Call(hColor)

	pixels := unsafe.Slice((*byte)(bits), size*size*4)

	if src := getEmbeddedIcon32(); src != nil && src.Bounds().Dx() == size && src.Bounds().Dy() == size {
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				c := src.NRGBAAt(x, y)
				idx := (y*size + x) * 4
				pixels[idx+0] = c.B
				pixels[idx+1] = c.G
				pixels[idx+2] = c.R
				pixels[idx+3] = c.A
			}
		}
	}

	// Overlay subtle status indicator badge in bottom-right corner.
	blend := func(x, y int, r, g, b, a float64) {
		if x < 0 || x >= size || y < 0 || y >= size || a <= 0 {
			return
		}
		a = clamp01(a)
		idx := (y*size + x) * 4
		dstB := float64(pixels[idx+0]) / 255.0
		dstG := float64(pixels[idx+1]) / 255.0
		dstR := float64(pixels[idx+2]) / 255.0
		dstA := float64(pixels[idx+3]) / 255.0
		outA := a + dstA*(1-a)
		if outA <= 0 {
			return
		}
		outR := (r*a + dstR*dstA*(1-a)) / outA
		outG := (g*a + dstG*dstA*(1-a)) / outA
		outB := (b*a + dstB*dstA*(1-a)) / outA
		pixels[idx+0] = uint8(math.Round(outB * 255))
		pixels[idx+1] = uint8(math.Round(outG * 255))
		pixels[idx+2] = uint8(math.Round(outR * 255))
		pixels[idx+3] = uint8(math.Round(outA * 255))
	}

	for y := 18; y < size; y++ {
		for x := 18; x < size; x++ {
			d := math.Hypot(float64(x)-25.5, float64(y)-25.5)
			if ring := clamp01(5.1 - d); ring > 0 {
				blend(x, y, 0.06, 0.09, 0.16, ring)
			}
			if dot := clamp01(3.6 - d); dot > 0 {
				if signedIn {
					blend(x, y, 0.16, 0.86, 0.50, dot)
				} else {
					blend(x, y, 0.58, 0.64, 0.72, dot)
				}
			}
		}
	}

	maskBits := make([]byte, (size/8)*size)
	hMask, _, _ := procCreateBitmap.Call(size, size, 1, 1, uintptr(unsafe.Pointer(&maskBits[0])))
	if hMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hMask)

	ii := iconInfo{FIcon: 1, HbmMask: hMask, HbmColor: hColor}
	hIcon, _, _ := procCreateIconIndir.Call(uintptr(unsafe.Pointer(&ii)))
	return hIcon
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
