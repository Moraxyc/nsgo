//go:build !nsgo_noimagedecode

package imagedecode

import (
	"image"

	xdraw "golang.org/x/image/draw"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// NotificationRGBA loads and decodes src into straight (unpremultiplied) RGBA
// pixels bounded to at most maxSide pixels per side (when maxSide > 0), for
// notification servers that take raw pixel buffers (such as Linux's
// org.freedesktop.Notifications image-data hint).
func NotificationRGBA(src driver.ImageSource, load func(driver.ImageSource) ([]byte, error), maxSide int) (width, height int, pix []byte) {
	if src.Empty() {
		return 0, 0, nil
	}
	var w, h int
	var straight []byte
	switch {
	case src.Pixels != nil:
		b := src.Pixels.Rect
		if b.Empty() {
			return 0, 0, nil
		}
		w, h = b.Dx(), b.Dy()
		img := FromPixels(src.Pixels, RGBA)
		if img == nil || len(img.Frames) == 0 {
			return 0, 0, nil
		}
		unpremultiplyFrames(img.Frames)
		straight = img.Frames[0].Pix
	case src.Compressed != nil:
		img, err := FromCompressed(src.Compressed, RGBA)
		if err != nil || img == nil || len(img.Frames) == 0 {
			return 0, 0, nil
		}
		unpremultiplyFrames(img.Frames)
		w, h, straight = img.Width, img.Height, img.Frames[0].Pix
	default:
		if load == nil {
			return 0, 0, nil
		}
		raw, err := load(src)
		if err != nil || len(raw) == 0 {
			return 0, 0, nil
		}
		opts := Options{Layout: RGBA, Straight: true, Still: true}
		if maxSide > 0 {
			opts.Cover = maxSide
		}
		img, err := Decode(raw, opts)
		if err != nil || img == nil || len(img.Frames) == 0 {
			return 0, 0, nil
		}
		w, h, straight = img.Width, img.Height, img.Frames[0].Pix
	}
	if w <= 0 || h <= 0 || len(straight) < w*h*4 {
		return 0, 0, nil
	}
	if maxSide > 0 && (w > maxSide || h > maxSide) {
		var dstW, dstH int
		if w >= h {
			dstW = maxSide
			dstH = max(1, (h*maxSide+w/2)/w)
		} else {
			dstH = maxSide
			dstW = max(1, (w*maxSide+h/2)/h)
		}
		srcImg := &image.NRGBA{Pix: straight, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		dstImg := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
		xdraw.BiLinear.Scale(dstImg, dstImg.Rect, srcImg, srcImg.Rect, xdraw.Src, nil)
		return dstW, dstH, dstImg.Pix
	}
	return w, h, straight
}

// NotificationEncoded loads src into encoded image bytes and its file extension
// (.png, .jpg, .gif, or .webp when allowWebP is true), transcoding Pixels,
// Compressed, SVG, KTX2 and other formats to PNG.
func NotificationEncoded(src driver.ImageSource, load func(driver.ImageSource) ([]byte, error), allowWebP bool) ([]byte, string) {
	if src.Empty() {
		return nil, ""
	}
	switch {
	case src.Pixels != nil:
		if src.Pixels.Rect.Empty() {
			return nil, ""
		}
		img := FromPixels(src.Pixels, RGBA)
		if img == nil || len(img.Frames) == 0 {
			return nil, ""
		}
		data, err := EncodePNG(img.Frames[0].Pix, img.Width, img.Height, RGBA)
		if err != nil {
			return nil, ""
		}
		return data, ".png"
	case src.Compressed != nil:
		img, err := FromCompressed(src.Compressed, RGBA)
		if err != nil || img == nil || len(img.Frames) == 0 {
			return nil, ""
		}
		data, err := EncodePNG(img.Frames[0].Pix, img.Width, img.Height, RGBA)
		if err != nil {
			return nil, ""
		}
		return data, ".png"
	default:
		if load == nil {
			return nil, ""
		}
		raw, err := load(src)
		if err != nil || len(raw) == 0 {
			return nil, ""
		}
		raw = Upright(raw)
		switch Sniff(raw) {
		case PNG:
			return raw, ".png"
		case JPEG:
			return raw, ".jpg"
		case GIF:
			return raw, ".gif"
		case WebP:
			if allowWebP {
				return raw, ".webp"
			}
		}
		img, err := Decode(raw, Options{Layout: RGBA, Still: true})
		if err != nil || img == nil || len(img.Frames) == 0 {
			return nil, ""
		}
		data, err := EncodePNG(img.Frames[0].Pix, img.Width, img.Height, RGBA)
		if err != nil {
			return nil, ""
		}
		return data, ".png"
	}
}
