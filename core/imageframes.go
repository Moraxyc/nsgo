package core

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"iter"
	"time"

	"github.com/nsgo-dev/nsgo/internal/exif"
	"github.com/nsgo-dev/nsgo/internal/imageframes"
	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

// DecodedFrames is an image whose frames decode as they are ranged over.
type DecodedFrames struct {
	// Width and Height are the upright source's size in pixels, before DecodeImageOptions.MaxEdge scales the frames.
	Width, Height int
	// Plays is how many times the animation plays: 0 for ever, and for a still image.
	Plays int
	// Delays holds how long each frame shows, as NSGo's players time them: 10ms or less is 100ms, as in browsers. A still image has one, of 0.
	Delays []time.Duration
	// Frames decodes the frames in order, each a whole picture in premultiplied sRGB and an image of its own, which the caller may keep and change. Only the frame being decoded is in memory. Each range starts again at the first frame, several may run at once, and one may stop early. A frame that fails, or an ended context, yields its error, without an image, as the last pair.
	Frames iter.Seq2[*image.RGBA, error]
}

// DecodeImageFrames reads every frame of an animated PNG (APNG), GIF or WebP, composited and upright by its EXIF orientation, and a still image as one frame. Like DecodeImage it needs no view and may be called from any goroutine.
//
// It decodes no pixels itself: it checks the file's structure and size, failing for a file cut short, and Frames decodes under ctx. data must not change while Frames is in use. opts apply to each frame as they do to DecodeImage's image: MaxPixels limits one canvas, not all the frames, since only one is held, so bound the time a long animation takes by Width, Height and len(Delays), by stopping the range or by ending ctx.
//
// Animations decode in Go, alike on every platform. A still image is the one DecodeImage gives, in each format it reads; where the backend has no decoder, a still PNG, GIF or WebP decodes in Go. An animated AVIF or HEIF fails with ErrImageDecodeUnsupported. Errors wrap as DecodeImage's do.
func DecodeImageFrames(ctx context.Context, data []byte, opts DecodeImageOptions) (DecodedFrames, error) {
	if err := ctx.Err(); err != nil {
		return DecodedFrames{}, err
	}
	opts = opts.normalized()
	if sequenceHEIF(data) {
		return DecodedFrames{}, decodeError(fmt.Errorf("an animated AVIF or HEIF: %w", ErrImageDecodeUnsupported))
	}
	a, err := imageframes.Parse(data, opts.MaxPixels)
	if err != nil && !errors.Is(err, imageframes.ErrFormat) {
		return DecodedFrames{}, decodeError(err)
	}
	if a == nil || len(a.Delays()) == 1 {
		d, err := stillFrame(ctx, data, opts)
		if a == nil || !errors.Is(err, ErrImageDecodeUnsupported) {
			return d, err
		}
	}
	d := DecodedFrames{Width: a.Width, Height: a.Height, Plays: a.Plays, Delays: a.Delays()}
	if a.Orientation >= 5 {
		d.Width, d.Height = d.Height, d.Width
	}
	d.Frames = func(yield func(*image.RGBA, error) bool) {
		player := a.Play()
		for range d.Delays {
			m, err := nextFrame(ctx, a, player, opts.MaxEdge)
			if err != nil {
				yield(nil, decodeError(err))
				return
			}
			if !yield(m, nil) {
				return
			}
		}
	}
	return d, nil
}

// nextFrame decodes player's next frame in one of the slots every decode waits for, upright and within maxEdge, as an image of its own.
func nextFrame(ctx context.Context, a *imageframes.Animation, player *imageframes.Player, maxEdge int) (m *image.RGBA, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	done, err := svgdecode.Wait(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	err = player.Next(func(canvas *image.RGBA) {
		m = canvas
		if a.Orientation > 1 {
			m = exif.Orient(m, a.Orientation)
		}
		if m = fitRGBA(m, maxEdge); m == canvas {
			m = &image.RGBA{Pix: append([]byte(nil), canvas.Pix...), Stride: canvas.Stride, Rect: canvas.Rect}
		}
	})
	return m, err
}

// stillFrame is a still image as DecodeImage decodes it.
func stillFrame(ctx context.Context, data []byte, opts DecodeImageOptions) (DecodedFrames, error) {
	w, h, err := ProbeImage(ctx, data)
	if err != nil {
		return DecodedFrames{}, err
	}
	if w > 0 && int64(h) > opts.MaxPixels/int64(w) {
		return DecodedFrames{}, decodeError(ErrImageTooLarge)
	}
	return DecodedFrames{Width: w, Height: h, Delays: []time.Duration{0}, Frames: func(yield func(*image.RGBA, error) bool) {
		d, err := DecodeImage(ctx, data, opts)
		yield(d.Image, err)
	}}, nil
}

// sequenceHEIF reports whether data is an ISO base media file of one of the brands that mark an image sequence: avis for AVIF, msf1, hevc and hevx for HEIF.
func sequenceHEIF(data []byte) bool {
	if len(data) < 16 || string(data[4:8]) != "ftyp" {
		return false
	}
	brands := data[8:min(uint64(len(data)), max(uint64(binary.BigEndian.Uint32(data)), 8))]
	for i := 0; i+4 <= len(brands); i += 4 {
		switch string(brands[i : i+4]) {
		case "avis", "msf1", "hevc", "hevx":
			if i != 4 { // the major brand's version
				return true
			}
		}
	}
	return false
}
