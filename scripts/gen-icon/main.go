//go:build ignore

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "usage: go run scripts/gen-icon/main.go <input.jpg> <repo-root>\n")
		os.Exit(1)
	}
	inPath := os.Args[1]
	root := os.Args[2]

	f, err := os.Open(inPath)
	if err != nil {
		panic(err)
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		panic(err)
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()

	// Sample outer corner background color so we detect the exact squircle bounds.
	bgR, bgG, bgB := sampleRGB(src, b.Min.X+4, b.Min.Y+4)
	isIconPixel := func(x, y int) bool {
		r, g, bl := sampleRGB(src, x, y)
		d := math.Abs(r-bgR) + math.Abs(g-bgG) + math.Abs(bl-bgB)
		return d > 28
	}

	// Scan middle row and middle column to find the exact squircle edges.
	midX := b.Min.X + w/2
	midY := b.Min.Y + h/2
	left, right := b.Min.X, b.Max.X-1
	top, bottom := b.Min.Y, b.Max.Y-1

	for x := b.Min.X; x < midX; x++ {
		if isIconPixel(x, midY) {
			left = x
			break
		}
	}
	for x := b.Max.X - 1; x > midX; x-- {
		if isIconPixel(x, midY) {
			right = x
			break
		}
	}
	for y := b.Min.Y; y < midY; y++ {
		if isIconPixel(midX, y) {
			top = y
			break
		}
	}
	for y := b.Max.Y - 1; y > midY; y-- {
		if isIconPixel(midX, y) {
			bottom = y
			break
		}
	}

	// Trim 2px inward from outer edge to remove JPEG anti-alias halo against dark bg.
	left += 2
	top += 2
	right -= 2
	bottom -= 2
	side := min(right-left+1, bottom-top+1)
	cx := (left + right) / 2
	cy := (top + bottom) / 2
	cropRect := image.Rect(cx-side/2, cy-side/2, cx-side/2+side, cy-side/2+side)
	fmt.Printf("Detected squircle crop: %v (source %dx%d)\n", cropRect, w, h)

	// Extract cropped square with clean superellipse / rounded-square transparent alpha mask.
	cropped := image.NewNRGBA(image.Rect(0, 0, side, side))
	half := float64(side) / 2.0
	rad := float64(side) * 0.225 // standard modern squircle corner radius

	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			c := color.NRGBAModel.Convert(src.At(cropRect.Min.X+x, cropRect.Min.Y+y)).(color.NRGBA)
			fx := float64(x) + 0.5 - half
			fy := float64(y) + 0.5 - half
			dx := math.Abs(fx) - (half - rad - 0.5)
			dy := math.Abs(fy) - (half - rad - 0.5)
			dist := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - rad
			cov := clamp01(0.5 - dist)
			c.A = uint8(math.Round(cov * 255.0))
			cropped.SetNRGBA(x, y, c)
		}
	}

	// Save master 512x512 transparent PNG for README & docs.
	assetsDir := filepath.Join(root, "assets")
	embedDir := filepath.Join(root, "internal", "assets")
	_ = os.MkdirAll(assetsDir, 0o755)
	_ = os.MkdirAll(embedDir, 0o755)

	icon512 := resizeArea(cropped, 512)
	writePNG(filepath.Join(assetsDir, "icon.png"), icon512)

	// Embedded crisp PNGs for Flyout header (64x64) and Tray icon (32x32).
	icon64 := resizeArea(cropped, 64)
	icon32 := resizeArea(cropped, 32)
	writePNG(filepath.Join(embedDir, "icon_64.png"), icon64)
	writePNG(filepath.Join(embedDir, "icon_32.png"), icon32)

	// Build multi-resolution PNG-in-ICO file (16, 24, 32, 48, 64, 128, 256).
	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	icoBytes := buildICO(cropped, sizes)
	if err := os.WriteFile(filepath.Join(assetsDir, "icon.ico"), icoBytes, 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("Generated assets/icon.png, assets/icon.ico (%d bytes), internal/assets/icon_{64,32}.png\n", len(icoBytes))
}

func sampleRGB(img image.Image, x, y int) (float64, float64, float64) {
	r, g, b, _ := img.At(x, y).RGBA()
	return float64(r >> 8), float64(g >> 8), float64(b >> 8)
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

// resizeArea performs high-quality premultiplied box/area downsampling for razor-sharp icons.
func resizeArea(src *image.NRGBA, dstSize int) *image.NRGBA {
	srcSize := src.Bounds().Dx()
	dst := image.NewNRGBA(image.Rect(0, 0, dstSize, dstSize))
	scale := float64(srcSize) / float64(dstSize)

	for dy := 0; dy < dstSize; dy++ {
		sy0 := float64(dy) * scale
		sy1 := float64(dy+1) * scale
		iy0 := int(math.Floor(sy0))
		iy1 := int(math.Ceil(sy1))
		if iy1 > srcSize {
			iy1 = srcSize
		}
		for dx := 0; dx < dstSize; dx++ {
			sx0 := float64(dx) * scale
			sx1 := float64(dx+1) * scale
			ix0 := int(math.Floor(sx0))
			ix1 := int(math.Ceil(sx1))
			if ix1 > srcSize {
				ix1 = srcSize
			}

			var sumR, sumG, sumB, sumA, sumW float64
			for sy := iy0; sy < iy1; sy++ {
				wy := math.Min(float64(sy+1), sy1) - math.Max(float64(sy), sy0)
				if wy <= 0 {
					continue
				}
				for sx := ix0; sx < ix1; sx++ {
					wx := math.Min(float64(sx+1), sx1) - math.Max(float64(sx), sx0)
					if wx <= 0 {
						continue
					}
					w := wx * wy
					c := src.NRGBAAt(sx, sy)
					a := float64(c.A) / 255.0
					sumR += float64(c.R) * a * w
					sumG += float64(c.G) * a * w
					sumB += float64(c.B) * a * w
					sumA += a * w
					sumW += w
				}
			}
			var out color.NRGBA
			if sumW > 0 {
				outA := sumA / sumW
				out.A = uint8(math.Round(clamp01(outA) * 255.0))
				if sumA > 0 {
					out.R = uint8(math.Round(clamp01(sumR/(sumA*255.0)) * 255.0))
					out.G = uint8(math.Round(clamp01(sumG/(sumA*255.0)) * 255.0))
					out.B = uint8(math.Round(clamp01(sumB/(sumA*255.0)) * 255.0))
				}
			}
			dst.SetNRGBA(dx, dy, out)
		}
	}
	return dst
}

func encodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func writePNG(path string, img image.Image) {
	if err := os.WriteFile(path, encodePNG(img), 0o644); err != nil {
		panic(err)
	}
}

func buildICO(src *image.NRGBA, sizes []int) []byte {
	pngs := make([][]byte, len(sizes))
	for i, s := range sizes {
		pngs[i] = encodePNG(resizeArea(src, s))
	}
	var buf bytes.Buffer
	// ICONDIR header (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // type = ICO
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(sizes)))

	offset := uint32(6 + 16*len(sizes))
	for i, s := range sizes {
		w := uint8(s)
		h := uint8(s)
		if s >= 256 {
			w = 0
			h = 0
		}
		buf.WriteByte(w)
		buf.WriteByte(h)
		buf.WriteByte(0) // color count
		buf.WriteByte(0) // reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))  // planes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32)) // bpp
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngs[i])))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(pngs[i]))
	}
	for _, p := range pngs {
		buf.Write(p)
	}
	return buf.Bytes()
}
