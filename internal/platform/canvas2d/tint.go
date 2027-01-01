//go:build js && wasm

package canvas2d

import (
	"slices"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// maxTints and maxTintPixels bound the tinted copies a tint cache keeps: 8M pixels (32 MiB) is the budget Apple's crop cache keeps (#2817).
const (
	maxTints      = 64
	maxTintPixels = 1 << 23
)

// tints keeps the tinted copies of loaded images across plays and players: a canvas gets a new player at every paint, and sprite games tint several things a frame, a hit flash on one enemy and poison on another, which a cache of one copy made again at every draw (#5388). The images it keys by belong to the page, as the cache does.
var tints tintCache

// tintCache keeps tinted copies of images, the least recently used going past maxTints or maxTintPixels. A copy is the whole image tinted, not a draw's source rectangle, so a smoothed draw samples the same neighbours at the rectangle's edges as it did, and each tint of a sheet costs its pixels once.
type tintCache struct {
	copies []tintCopy
	pixels int
	use    uint64
}

// tintCopy is source, w by h pixels, multiplied by color in space.
type tintCopy struct {
	source, canvas js.Value
	w, h           int
	color          driver.Color
	space          driver.ImageColorSpace
	used           uint64
}

// tintsOf returns the cache for src's tints: the shared one, except for an offscreen drawing, which renders into the same canvas again when it changes, so its tints last this play, as they did before the shared cache.
func (p *Player) tintsOf(src driver.ImageSource) *tintCache {
	if src.Offscreen != nil {
		return &p.tints
	}
	return &tints
}

// get returns source's copy tinted by color in space, or undefined when c has none.
func (c *tintCache) get(source js.Value, w, h int, color driver.Color, space driver.ImageColorSpace) js.Value {
	for i := range c.copies {
		t := &c.copies[i]
		if t.color == color && t.space == space && t.w == w && t.h == h && t.source.Equal(source) {
			c.use++
			t.used = c.use
			return t.canvas
		}
	}
	return js.Undefined()
}

// put keeps canvas as source's copy tinted by color in space and lets the least recently used copies go past the bounds, never the one it keeps. A copy that goes is only dropped, not emptied: a draw that already holds it, such as a DrawAtlas of many tints, still draws it.
func (c *tintCache) put(source, canvas js.Value, w, h int, color driver.Color, space driver.ImageColorSpace) {
	c.use++
	c.copies = append(c.copies, tintCopy{source: source, canvas: canvas, w: w, h: h, color: color, space: space, used: c.use})
	c.pixels += w * h
	for len(c.copies) > 1 && (len(c.copies) > maxTints || c.pixels > maxTintPixels) {
		oldest := 0
		for i, t := range c.copies[:len(c.copies)-1] {
			if t.used < c.copies[oldest].used {
				oldest = i
			}
		}
		c.drop(oldest, false)
	}
}

// drop lets copy i go, emptying its canvas so the browser frees its pixels at once when free is set.
func (c *tintCache) drop(i int, free bool) {
	t := c.copies[i]
	c.pixels -= t.w * t.h
	c.copies = slices.Delete(c.copies, i, i+1)
	if free {
		t.canvas.Set("width", 0)
		t.canvas.Set("height", 0)
	}
}

// ReleaseTints frees the tinted copies of source. A backend calls it when it lets a loaded image or pixel frame go, between plays, so the copies go with it rather than when the cache bounds push them out.
func ReleaseTints(source js.Value) {
	for i, t := range slices.Backward(tints.copies) {
		if t.source.Equal(source) {
			tints.drop(i, true)
		}
	}
}

// ClearTints frees every tinted copy and the layer of quads, as when the browser may have discarded the pixels of detached canvases.
func ClearTints() {
	if layer.Truthy() {
		layer.Set("width", 0)
		layer.Set("height", 0)
	}
	for i := range slices.Backward(tints.copies) {
		tints.drop(i, true)
	}
}
