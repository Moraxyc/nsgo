//go:build darwin

package apple

import (
	"context"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

// DecodeMenuIcon decodes the encoded image or the source of a menu item's icon, an SVG covering side pixels, or returns nil without one it can read. An image from the network is left out, since the menu does not wait for it.
func DecodeMenuIcon(icon driver.MenuIcon, side int) *StillRGBA {
	data := icon.Data
	if len(data) == 0 {
		src := icon.Source
		if src.Pixels != nil && !src.Pixels.Rect.Empty() {
			pix, w, h := svgdecode.CopyPixels(src.Pixels)
			return &StillRGBA{Pix: pix, Width: w, Height: h, Size: driver.Size{Width: driver.Points(w), Height: driver.Points(h)}}
		}
		data = src.Data
		if len(data) == 0 && src.URI != "" && !strings.HasPrefix(src.URI, "http://") && !strings.HasPrefix(src.URI, "https://") {
			data, _ = imageload.Load(context.Background(), src, nil)
		}
	}
	img, err := DecodeStillRGBA(data, side, 0)
	if err != nil {
		return nil
	}
	return img
}
