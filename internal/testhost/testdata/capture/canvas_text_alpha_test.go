package capture_test

import (
	"fmt"
	"image"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestCanvasTextAlphaFadesEmoji fills letters beside an emoji opaque, and
// under half a global alpha in the row below, and checks on the screen that
// each pixel of the emoji lies halfway from its opaque color to the white
// under it, and that the letters fade once (#6678).
func TestCanvasTextAlphaFadesEmoji(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("run with nsgo test -target")
	}
	const w, rowH = 120, 40
	// Keeps the text off the window's rounded corners, which a capture on macOS leaves transparent.
	const margin = 32
	font := core.Font{Size: 28}
	var scale, emojiX float32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scale = cx.Env().PixelRatio()
		return core.View{Style: core.Style{Background: core.RGB(0xffffff), Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(margin)},
			Children: []core.Node{core.Canvas{
				TestID: "text",
				Style:  core.Style{Width: core.Pt(w), Height: core.Pt(2 * rowH)},
				Draw: func(d *core.Drawing, _ core.Size) {
					emojiX = 8 + float32(d.MeasureText("Go ", font))
					d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, w, 2*rowH)
					d.SetFillColor(core.RGB(0)).FillText("Go \U0001F600", 8, 30, font)
					d.SetAlpha(0.5).FillText("Go \U0001F600", 8, 30+rowH, font)
				},
			}}}
	}, nsgotest.Size(w+2*margin, 2*rowH+2*margin))
	app.Settle()
	origin := app.Find("id:text").Bounds().Origin
	var failed []string
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		failed = checkFadedText(app.Capture(), origin, scale, emojiX, w, rowH)
		if len(failed) == 0 {
			return
		}
		if time.Now().After(deadline) {
			break
		}
	}
	for _, f := range failed {
		t.Error(f)
	}
}

// checkFadedText compares img's row of half-transparent text with the opaque
// one above it, letters left of emojiX and an emoji from there on.
func checkFadedText(img image.Image, origin core.Point, scale, emojiX float32, w, rowH int) []string {
	px := func(v float64) int { return int(math.Round(v * float64(scale))) }
	x0, y0 := px(float64(origin.X)), px(float64(origin.Y))
	split := x0 + px(float64(emojiX))
	at := func(x, y int) [3]int {
		r, g, b, _ := img.At(x, y).RGBA()
		return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
	}
	colored, off, letters := 0, 0, 255
	for y := y0; y < y0+px(float64(rowH)); y++ {
		for x := x0; x < x0+px(float64(w)); x++ {
			opaque, faded := at(x, y), at(x, y+px(float64(rowH)))
			if x < split {
				letters = min(letters, faded[0])
				continue
			}
			if max(opaque[0], opaque[1], opaque[2])-min(opaque[0], opaque[1], opaque[2]) <= 80 {
				continue
			}
			colored++
			for i := range opaque {
				if d := faded[i] - (opaque[i]+255)/2; d < -12 || d > 12 {
					off++
					break
				}
			}
		}
	}
	var failed []string
	if colored == 0 {
		failed = append(failed, "the opaque emoji drew no color")
	} else if off > colored/20 {
		failed = append(failed, fmt.Sprintf("%d of the emoji's %d colored pixels did not fade by half", off, colored))
	}
	if letters < 110 || letters > 145 {
		failed = append(failed, fmt.Sprintf("the faded letters' darkest pixel is %d, want about 128", letters))
	}
	return failed
}
