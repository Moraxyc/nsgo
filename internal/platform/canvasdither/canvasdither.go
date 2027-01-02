// Package canvasdither draws the soft ramps a canvas player dithers itself:
// a shadow's blur and, where the platform draws gradients without, a
// gradient (driver.Drawing.SetDither).
//
// The pattern is an 8 by 8 ordered one at the target's own pixels, so that a
// drawing gives the same pixels each time and a part drawn again fits what is
// around it. It raises a value by less than one level before rounding it
// down: exact levels stay, and the average is the exact value. All channels
// of a pixel rise alike, so a premultiplied color stays within its alpha.
package canvasdither

import (
	"image"
	"runtime"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Side is the pattern's period in pixels.
const Side = 8

// Align returns r grown to whole periods of the pattern, for a pass whose
// shader reads the pattern at its own pixels.
func Align(r image.Rectangle) image.Rectangle {
	return image.Rect(r.Min.X&^(Side-1), r.Min.Y&^(Side-1), (r.Max.X+Side-1)&^(Side-1), (r.Max.Y+Side-1)&^(Side-1))
}

// rank is where pixel x, y comes in the pattern, 0 to 63.
func rank(x, y int) int {
	v := x ^ y
	return v&1<<5 | y&1<<4 | v&2<<2 | y&2<<1 | v&4>>1 | y&4>>2
}

// pattern holds what each pixel's value rises by before it is rounded down,
// in levels.
var pattern = func() (p [Side][Side]float64) {
	for y := range p {
		for x := range p[y] {
			p[y][x] = (float64(rank(x, y)) + 0.5) / (Side * Side)
		}
	}
	return p
}()

func runSplit(wg *sync.WaitGroup, fn func(from, to int), from, to int) {
	defer wg.Done()
	fn(from, to)
}

// split runs fn over ranges that make up 0 to n, on more processors the
// more pixels there are.
func split(n, pixels int, fn func(from, to int)) {
	workers := min(runtime.GOMAXPROCS(0), n, max(1, pixels/(64<<10)))
	if workers <= 1 {
		if n > 0 {
			fn(0, n)
		}
		return
	}
	var wg sync.WaitGroup
	wg.Add(workers - 1)
	for i := 1; i < workers; i++ {
		go runSplit(&wg, fn, n*i/workers, n*(i+1)/workers)
	}
	fn(0, n/workers)
	wg.Wait()
}

// literal returns c's channels.
func literal(c driver.Color) (r, g, b, a uint32) {
	return uint32(c >> 24 & 0xff), uint32(c >> 16 & 0xff), uint32(c >> 8 & 0xff), uint32(c & 0xff)
}
