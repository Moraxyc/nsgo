package customcursor

import (
	"image"
	"math"

	xdraw "golang.org/x/image/draw"
)

// ScalePixels resamples premultiplied 32-bit pixels (RGBA or BGRA) of size w×h
// at density pixels per point to their size in points times the display's scale,
// returning the resulting pixels, dimensions, and effective pixel density for
// hotspot conversion. When density equals scale (or resampling yields the same
// dimensions), pix is returned unchanged without copying or resampling.
func ScalePixels(pix []byte, w, h int, density, scale float32) ([]byte, int, int, float32) {
	if w <= 0 || h <= 0 || len(pix) < w*h*4 {
		return pix, w, h, density
	}
	if density <= 0 {
		density = 1
	}
	if scale <= 0 {
		scale = 1
	}
	if density == scale {
		return pix, w, h, density
	}
	targetW := max(1, int(math.Round(float64(w)*float64(scale)/float64(density))))
	targetH := max(1, int(math.Round(float64(h)*float64(scale)/float64(density))))
	if targetW == w && targetH == h {
		return pix, w, h, scale
	}
	src := &image.RGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	xdraw.CatmullRom.Scale(dst, dst.Rect, src, src.Rect, xdraw.Src, nil)
	return dst.Pix, targetW, targetH, scale
}
