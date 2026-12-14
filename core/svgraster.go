package core

import (
	"image"

	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

// RasterizeSVG draws svg into a width × height bitmap of premultiplied RGBA
// pixels, fitted according to its preserveAspectRatio (fitted and centered
// with its aspect ratio kept by default) and painting currentColor with color
// (black when zero). It runs in plain Go with no platform involved, so it may
// run on any goroutine: an app turns an SVG it shows at a fixed size, such as
// an avatar, into pixels once, off the main thread, and shows them through
// ImageSource.Pixels instead of replaying the document's paths on every draw.
// Vector shapes, strokes, gradients and clips are drawn; <text> elements are
// omitted. Both width and height must be positive, at most 8192 pixels on each
// side, and at most 16,777,216 pixels in total.
func RasterizeSVG(svg *SVG, width, height int, color Color) (*image.RGBA, error) {
	pix, err := svgdecode.Rasterize(svg, width, height, color)
	if err != nil {
		return nil, err
	}
	return &image.RGBA{Pix: pix, Stride: 4 * width, Rect: image.Rect(0, 0, width, height)}, nil
}
