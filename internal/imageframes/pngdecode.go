//go:build !nsgo_noimageframes || windows || (linux && !android)

package imageframes

import (
	"image"
	"image/png"
	"io"
)

func decodePNG(r io.Reader) (image.Image, error) { return png.Decode(r) }
