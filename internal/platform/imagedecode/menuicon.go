//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"errors"
	"image"
	"image/png"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

// RasterizeSVG draws a parsed *driver.SVG into a width×height premultiplied bitmap in layout (BGRA or RGBA), painting currentColor with color (black when zero), fitted and centered while preserving aspect ratio.
func RasterizeSVG(s *driver.SVG, width, height int, color driver.Color, layout Layout) (*Image, error) {
	pix, err := svgdecode.Rasterize(s, width, height, color)
	if err != nil {
		return nil, err
	}
	if layout == BGRA {
		swapRB(pix)
	}
	pw, ph := s.Size()
	return &Image{
		Format: SVG,
		Width:  width,
		Height: height,
		Size:   driver.Size{Width: pw, Height: ph},
		Frames: []Frame{{Pix: pix}},
	}, nil
}

// FitPremultiplied fits a premultiplied 4-byte-per-pixel image (RGBA or BGRA) into a dstW×dstH buffer, centered with its aspect ratio preserved. Area averaging is used when downscaling and bilinear interpolation when upscaling.
func FitPremultiplied(pix []byte, srcW, srcH, dstW, dstH int) []byte {
	return svgdecode.FitPremultiplied(pix, srcW, srcH, dstW, dstH)
}

// TintPremultiplied replaces the RGB channels of a premultiplied bitmap with color scaled by each pixel's alpha, preserving alpha.
func TintPremultiplied(pix []byte, layout Layout, color driver.Color) {
	r := uint32((color >> 24) & 0xff)
	g := uint32((color >> 16) & 0xff)
	b := uint32((color >> 8) & 0xff)
	n := len(pix) &^ 3
	pix = pix[:n]
	if layout == BGRA {
		for i := 0; i < n; i += 4 {
			p := pix[i : i+4 : i+4]
			a := uint32(p[3])
			if a == 0 {
				p[0], p[1], p[2] = 0, 0, 0
				continue
			}
			tb := b*a + 127
			tg := g*a + 127
			tr := r*a + 127
			p[0] = byte((tb + 1 + (tb >> 8)) >> 8)
			p[1] = byte((tg + 1 + (tg >> 8)) >> 8)
			p[2] = byte((tr + 1 + (tr >> 8)) >> 8)
		}
		return
	}
	for i := 0; i < n; i += 4 {
		p := pix[i : i+4 : i+4]
		a := uint32(p[3])
		if a == 0 {
			p[0], p[1], p[2] = 0, 0, 0
			continue
		}
		tr := r*a + 127
		tg := g*a + 127
		tb := b*a + 127
		p[0] = byte((tr + 1 + (tr >> 8)) >> 8)
		p[1] = byte((tg + 1 + (tg >> 8)) >> 8)
		p[2] = byte((tb + 1 + (tb >> 8)) >> 8)
	}
}

// EncodePNG encodes a premultiplied RGBA or BGRA pixel buffer as a straight-alpha PNG.
func EncodePNG(pix []byte, width, height int, layout Layout) ([]byte, error) {
	if width <= 0 || height <= 0 || len(pix) < width*height*4 {
		return nil, errors.New("imagedecode: invalid bitmap for PNG")
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	n := width * height * 4
	dst := img.Pix[:n]
	src := pix[:n]
	if layout == BGRA {
		for i := 0; i < n; i += 4 {
			s := src[i : i+4 : i+4]
			a := s[3]
			if a == 0 {
				continue
			}
			b, g, r := s[0], s[1], s[2]
			if a < 255 {
				e := unpremulLUT[a]
				r = byte(min((uint64(r)*e.mul+e.bias)>>24, 255))
				g = byte(min((uint64(g)*e.mul+e.bias)>>24, 255))
				b = byte(min((uint64(b)*e.mul+e.bias)>>24, 255))
			}
			d := dst[i : i+4 : i+4]
			d[0], d[1], d[2], d[3] = r, g, b, a
		}
	} else {
		for i := 0; i < n; i += 4 {
			s := src[i : i+4 : i+4]
			a := s[3]
			if a == 0 {
				continue
			}
			r, g, b := s[0], s[1], s[2]
			if a < 255 {
				e := unpremulLUT[a]
				r = byte(min((uint64(r)*e.mul+e.bias)>>24, 255))
				g = byte(min((uint64(g)*e.mul+e.bias)>>24, 255))
				b = byte(min((uint64(b)*e.mul+e.bias)>>24, 255))
			}
			d := dst[i : i+4 : i+4]
			d[0], d[1], d[2], d[3] = r, g, b, a
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
