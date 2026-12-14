package release

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
)

// IconSource is the logo the icon of FrankenManager.app is made from, the
// same as the mobile app's, relative to the root of the repository.
const IconSource = "web/mobile/assets/icon-only.png"

// The icon grid of macOS, which does not shape the icon itself: a rounded
// square centred on a transparent canvas, in pixels.
const (
	iconCanvas = 1024
	iconSquare = 824
	iconRadius = 185
)

// icnsTypes are the PNG entries of an .icns file, by size in pixels.
var icnsTypes = map[int]string{
	1024: "ic10", 512: "ic09", 256: "ic08", 128: "ic07", 64: "ic12", 32: "ic11",
}

// AppIcon returns the .icns icon made from the square PNG file source.
func AppIcon(source string) ([]byte, error) {
	f, err := os.Open(source)
	if err != nil {
		return nil, fmt.Errorf("app icon: %w", err)
	}
	defer func() { _ = f.Close() }()
	logo, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("app icon: %s: %w", source, err)
	}
	if b := logo.Bounds(); b.Dx() != b.Dy() || b.Dx() < iconSquare {
		return nil, fmt.Errorf("app icon: %s is %dx%d, want a square of at least %d px", source, b.Dx(), b.Dy(), iconSquare)
	}

	square := shrink(logo, iconSquare)
	img := image.NewRGBA(image.Rect(0, 0, iconCanvas, iconCanvas))
	margin := (iconCanvas - iconSquare) / 2
	draw.DrawMask(img, square.Bounds().Add(image.Pt(margin, margin)), square, image.Point{},
		roundedSquare(iconSquare, iconRadius), image.Point{}, draw.Src)

	var entries bytes.Buffer
	for size := iconCanvas; icnsTypes[size] != ""; size /= 2 {
		if size != iconCanvas {
			img = shrink(img, size)
		}
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			return nil, fmt.Errorf("app icon: %w", err)
		}
		icnsChunk(&entries, icnsTypes[size], data.Bytes())
	}
	var icns bytes.Buffer
	icnsChunk(&icns, "icns", entries.Bytes())
	return icns.Bytes(), nil
}

// icnsChunk writes a chunk of an .icns file: its type, its length with this
// header, its data.
func icnsChunk(w *bytes.Buffer, kind string, data []byte) {
	w.WriteString(kind)
	w.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data)+8)))
	w.Write(data)
}

// shrink scales a square image down to size pixels: each pixel is the mean
// of the area it covers in src.
func shrink(src image.Image, size int) *image.RGBA {
	b := src.Bounds()
	scale := float64(b.Dx()) / float64(size)
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		y0, y1 := float64(y)*scale, float64(y+1)*scale
		for x := range size {
			x0, x1 := float64(x)*scale, float64(x+1)*scale
			var sum [4]float64
			var area float64
			for sy := int(y0); sy < min(int(math.Ceil(y1)), b.Dy()); sy++ {
				h := min(y1, float64(sy+1)) - max(y0, float64(sy))
				for sx := int(x0); sx < min(int(math.Ceil(x1)), b.Dx()); sx++ {
					w := h * (min(x1, float64(sx+1)) - max(x0, float64(sx)))
					r, g, b, a := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					for i, v := range [4]uint32{r, g, b, a} {
						sum[i] += w * float64(v)
					}
					area += w
				}
			}
			mean := func(i int) uint8 { return uint8(math.Round(sum[i] / area / 0x101)) }
			dst.SetRGBA(x, y, color.RGBA{R: mean(0), G: mean(1), B: mean(2), A: mean(3)})
		}
	}
	return dst
}

// roundedSquare is the mask of a square of size pixels with round corners,
// antialiased.
func roundedSquare(size, radius int) *image.Alpha {
	mask := image.NewAlpha(image.Rect(0, 0, size, size))
	half, r := float64(size)/2, float64(radius)
	for y := range size {
		for x := range size {
			// Distance from the centre of the corner, 0 along the sides
			dx := max(0, math.Abs(float64(x)+0.5-half)-(half-r))
			dy := max(0, math.Abs(float64(y)+0.5-half)-(half-r))
			cover := min(1, max(0, r-math.Hypot(dx, dy)+0.5))
			mask.SetAlpha(x, y, color.Alpha{A: uint8(math.Round(cover * 255))})
		}
	}
	return mask
}
