// Package imageframes decodes an animated image one frame at a time: APNG, GIF and WebP, each frame composited on the canvas as browsers show it.
//
// core.DecodeImageFrames reads files with it, and imagedecode, whose players keep every frame at their own limits, shares its chunks and its Canvas.
//
// It decodes GIF and WebP pictures itself, on compress/lzw, vp8 and vp8l, rather than with image/gif and golang.org/x/image/webp: those register themselves with package image in an init, which the linker keeps, so core's importing them through imagedecode, with its image/jpeg and bmp, added 318 KB on macOS and 431 KB on Android to an app that decodes no frames. This package declares no init, and of such codecs imports only image/png, which release builds of that app leave out (nsgo_noimageframes), so it links none of it. Do not replace its decoders with those.
//
// Files are hostile. Parse trusts no count or size a file claims: it allocates in proportion to the file's length, and refuses a canvas over the caller's limit and a frame that leaves the canvas before any pixels are allocated.
package imageframes

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/exif"
)

var (
	// ErrFormat is Parse's error for bytes that are no PNG, GIF or WebP.
	ErrFormat = errors.New("image frames: not a PNG, GIF or WebP")
	// ErrCut is Parse's error for a file that ends before its structure does.
	ErrCut = errors.New("image frames: the file is cut short")
)

// Animation is a parsed file, none of whose pixels are decoded yet. It borrows the file's bytes.
type Animation struct {
	// Width and Height are the canvas's size in pixels, before Orientation turns it.
	Width, Height int
	// Plays is how many times the animation plays: 0 for ever.
	Plays int
	// Orientation is the EXIF orientation of the canvas, 1 to 8.
	Orientation int

	data   []byte
	frames []frame
	decode func(*Player, frame) (Picture, error)
}

// frame is one frame of an Animation, small as a hostile file may hold one in a dozen bytes: where its blocks are in the file, and what its header says.
type frame struct {
	start, end  int
	delay       time.Duration
	transparent int16 // a GIF's transparent index, -1 for none
	dispose     Disposal
	replace     bool
}

// Parse reads the structure of a PNG, GIF or WebP, checking it to its end. A canvas of more than maxPixels fails with driver.ErrImageTooLarge.
func Parse(data []byte, maxPixels int64) (*Animation, error) {
	a := &Animation{Orientation: exif.Orientation(bytes.NewReader(data)), data: data}
	var err error
	switch {
	case bytes.HasPrefix(data, pngSignature):
		err = a.parsePNG(maxPixels)
	case bytes.HasPrefix(data, gif87aSignature), bytes.HasPrefix(data, gif89aSignature):
		err = a.parseGIF(maxPixels)
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		err = a.parseWebP(maxPixels)
	default:
		return nil, ErrFormat
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

// setSize takes the canvas's size, refusing one without pixels or over maxPixels.
func (a *Animation) setSize(w, h int, maxPixels int64) error {
	if w <= 0 || h <= 0 {
		return errors.New("image frames: the image has no pixels")
	}
	if int64(w) > maxPixels/int64(h) {
		return driver.ErrImageTooLarge
	}
	a.Width, a.Height = w, h
	return nil
}

// Delays returns how long each frame shows, as FrameDelay times them; a single frame has no delay.
func (a *Animation) Delays() []time.Duration {
	delays := make([]time.Duration, len(a.frames))
	if len(delays) > 1 {
		for i, f := range a.frames {
			delays[i] = FrameDelay(f.delay)
		}
	}
	return delays
}

// Player composites an Animation's frames in order.
type Player struct {
	a         *Animation
	next      int
	canvas    *Canvas
	pngFrames *PNGFrames
	pngData   [][]byte
}

// Play returns a Player at the first frame.
func (a *Animation) Play() *Player { return &Player{a: a} }

// Next draws the next frame and calls show with the canvas, which is the Player's: show copies what it keeps.
func (p *Player) Next(show func(*image.RGBA)) error {
	picture, err := p.a.picture(p, p.next)
	if err != nil {
		return fmt.Errorf("image frames: frame %d: %w", p.next, err)
	}
	p.next++
	if p.canvas == nil {
		p.canvas = NewCanvas(p.a.Width, p.a.Height)
	}
	p.canvas.Draw(picture, func() { show(p.canvas.RGBA) })
	return nil
}

// picture decodes frame i on its own. A codec's panic is an error.
func (a *Animation) picture(pl *Player, i int) (p Picture, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the decoder panicked: %v", r)
		}
	}()
	f := a.frames[i]
	p, err = a.decode(pl, f)
	p.Replace, p.Dispose = f.replace, f.dispose
	return p, err
}

// FrameDelay returns how long a frame of an animation shows, as browsers time them: delays of 10ms or less, which tools write meaning "as fast as possible", are 100ms.
func FrameDelay(d time.Duration) time.Duration {
	if d <= 10*time.Millisecond {
		return 100 * time.Millisecond
	}
	return d
}
