package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/nsgo-dev/nsgo/internal/exif"
)

// decode returns the picture in data, which is base64, at the size it shows, or nil when it is none or takes more than limit bytes.
func (f fileArgs) decode(data []byte, limit uint64, room int, screen, cell image.Point) *image.RGBA {
	data = bytes.TrimRight(bytes.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return r
	}, data), "=")
	file, err := base64.RawStdEncoding.AppendDecode(nil, data)
	if err != nil {
		return nil
	}
	// The size is the program's to claim, so it is looked at before anything is decoded.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(file))
	if err != nil || !imageFits(cfg.Width, cfg.Height) || uint64(4*cfg.Width*cfg.Height) > limit {
		return nil
	}
	turn := exif.Orientation(bytes.NewReader(file))
	cfg.Width, cfg.Height = exif.UprightSize(cfg.Width, cfg.Height, turn)
	w, h := f.size(cfg.Width, cfg.Height, room, screen, cell)
	if !imageFits(w, h) || uint64(4*w*h) > limit {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(file))
	if err != nil || img.Bounds().Empty() {
		return nil
	}
	if turn > 1 {
		img = exif.Orient(img, turn)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if img.Bounds().Dx() == w && img.Bounds().Dy() == h {
		draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
	} else {
		draw.BiLinear.Scale(out, out.Rect, img, img.Bounds(), draw.Src, nil)
	}
	return out
}
