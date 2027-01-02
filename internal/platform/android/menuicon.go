package android

import (
	"context"
	"image"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

// menuIconPoints is the side of the square a menu entry's icon is fitted in, the size of Material's menu icons (NsgoView.MENU_ICON).
const menuIconPoints = 24

// encodeMenuIcon encodes icon as notifications' images are, a parsed SVG drawn in black at its size on a screen of ratio pixels a point. An image from the network is left out, as on desktops, since the menu does not wait for it.
func encodeMenuIcon(icon driver.MenuIcon, ratio float32) []byte {
	if icon.SVG != nil {
		side := int(math.Ceil(menuIconPoints * float64(max(ratio, 1))))
		pix, err := svgdecode.Rasterize(icon.SVG, side, side, driver.RGB(0x000000))
		if err != nil {
			return nil
		}
		data, _ := encodeArtworkPixels(&image.RGBA{Pix: pix, Stride: 4 * side, Rect: image.Rect(0, 0, side, side)})
		return data
	}
	src := icon.Source
	if len(icon.Data) > 0 {
		src = driver.ImageSource{Data: icon.Data}
	}
	if uri := strings.ToLower(src.URI); len(src.Data) == 0 && (strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://")) {
		return nil
	}
	return encodeNotificationImage(context.Background(), src)
}
