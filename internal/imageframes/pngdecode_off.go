//go:build nsgo_noimageframes && !windows && !(linux && !android)

package imageframes

import (
	"errors"
	"image"
	"io"
)

// decodePNG is inactive in release builds of apps that call no core.DecodeImageFrames and show no custom cursor (nsgo_noimageframes): image/png registers itself in an init, which keeps its decoder in every app that imports it. Windows and Linux keep it, as their image views decode with it.
func decodePNG(io.Reader) (image.Image, error) {
	return nil, errors.New("image frames: this build decodes no PNG")
}
