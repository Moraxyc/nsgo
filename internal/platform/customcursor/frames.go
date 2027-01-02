// Package customcursor keeps and plays the cursors the backends make of custom cursor images (Style.CursorImage): a bounded cache of them and, for APNG, GIF and WebP animations, the timing of their frames, each decoded and made a system cursor once, as it first shows.
package customcursor

import (
	"bytes"
	"image"
	"time"

	"github.com/nsgo-dev/nsgo/internal/exif"
	"github.com/nsgo-dev/nsgo/internal/imageframes"
)

const (
	// maxFrames and maxBytes bound the frames a cursor keeps, as imagedecode bounds an animated image's: a longer file plays those that fit.
	maxFrames = 600
	maxBytes  = 48 << 20
	// maxPixels is the most pixels of a frame, far over what any system shows as a cursor.
	maxPixels = 1024 * 1024
)

// Frames reads an animated file's frames in order.
type Frames struct {
	// Width and Height are the frames' size in pixels, upright.
	Width, Height int
	// Delays is how long each frame shows.
	Delays []time.Duration
	// Plays is how many times the animation plays: 0 for ever.
	Plays int

	player *imageframes.Player
	turn   int
}

// Open reads the structure of data, decoding no pixels, and returns nil unless it is an animation of several frames.
func Open(data []byte) *Frames {
	a, err := imageframes.Parse(data, maxPixels)
	if err != nil {
		return nil
	}
	delays := a.Delays()
	n := min(len(delays), maxFrames, maxBytes/(a.Width*a.Height*4))
	if n < 2 {
		return nil
	}
	f := &Frames{Delays: delays[:n], Plays: a.Plays, player: a.Play(), turn: a.Orientation}
	f.Width, f.Height = exif.UprightSize(a.Width, a.Height, a.Orientation)
	return f
}

// Next decodes the next frame, premultiplied RGBA without padding, or returns nil where the file is damaged.
func (f *Frames) Next() []byte {
	var pix []byte
	err := f.player.Next(func(canvas *image.RGBA) {
		if f.turn <= 1 {
			pix = bytes.Clone(canvas.Pix)
			return
		}
		b := canvas.Rect
		pix = make([]byte, len(canvas.Pix))
		exif.OrientPixels(pix, canvas.Pix, b.Dx(), b.Dy(), canvas.Stride, f.turn)
	})
	if err != nil {
		return nil
	}
	return pix
}
