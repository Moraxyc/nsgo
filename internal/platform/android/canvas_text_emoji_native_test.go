//go:build android && nsgotest

package android

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestTextRPCCanvasEmojiKeepsLetters draws geometric-precision text beside
// an emoji, then a reference, then the same text without geometric
// precision, a row for each way to paint it, and checks on the screen that
// the letters are where the reference has them and the emoji where ordinary
// text has it, in color (#6649). Rows step by 1/16 of a point, less than
// the quarter pixel Skia rounds glyphs to.
func TestTextRPCCanvasEmojiKeepsLetters(t *testing.T) {
	const (
		// Multiples of 8 points are whole pixels at every common density, such as 2.625.
		rowH, colW, left = 40, 104, 6 // within a phone emulator's narrow screen
		layeredFamily    = "NSGoTestLayered"
		thumb            = "\U0001F44D\U0001F3FD"
	)
	plain := core.Font{Size: 20}
	layered := core.Font{Size: 20, Family: layeredFamily}
	half := func(d *core.Drawing) { d.SetFillColor(core.RGB(0)).SetAlpha(0.5) }
	black := func(d *core.Drawing) { d.SetFillColor(core.RGB(0)) }
	stroked := func(d *core.Drawing) { d.SetStrokeColor(core.RGB(0)).SetLineWidth(1.5) }
	gradient := core.CanvasLinear(0, -20, 0, 5,
		core.GradientStop{Offset: 0, Color: core.RGB(0xcc2200)}, core.GradientStop{Offset: 1, Color: core.RGB(0x0022cc)})
	rows := []struct {
		name string
		text string
		// letters is what of text the reference draws alone, from the same
		// place; without it, as an emoji comes before them, the reference
		// is the whole text 1/16 of a point further right.
		letters string
		emoji   string // the part before the letters, or after them
		font    core.Font
		stroke  bool
		gray    bool // whether the emoji has no color
		setup   func(*core.Drawing)
	}{
		{name: "fill", text: "Go  " + thumb, letters: "Go", font: plain, setup: black},
		{name: "alpha", text: "Go  " + thumb, letters: "Go", font: plain, setup: half},
		{name: "kerned", text: "AVAT  " + thumb, letters: "AVAT", font: plain, setup: black},
		{name: "axes and features", text: "AV11  " + thumb, letters: "AV11", setup: black,
			font: core.Font{Size: 20, Axes: map[string]float32{"wght": 650}, Features: map[string]int{"tnum": 1}}},
		{name: "language", text: "骨直  " + thumb, letters: "骨直", setup: black, font: core.Font{Size: 20, Language: "ja"}},
		{name: "stroke", text: "Go  " + thumb, letters: "Go", font: plain, stroke: true, setup: stroked},
		{name: "gradient", text: "Go  " + thumb, letters: "Go", font: plain,
			setup: func(d *core.Drawing) { d.SetFillGradient(gradient) }},
		{name: "shadow", text: "Go    " + thumb, letters: "Go", font: plain,
			setup: func(d *core.Drawing) { black(d); d.SetShadow(core.RGBA(0x2266cc, 0.8), 2, 2, 3) }},
		{name: "emoji first", text: thumb + "  Go", emoji: thumb + " ", font: plain, setup: black},
		{name: "right to left", text: "שלום  " + thumb, emoji: thumb + " ", font: plain, setup: black},
		{name: "both directions", text: "אב Go  " + thumb, emoji: thumb + " ", font: plain, setup: black},
		// A font whose © has color layers, and an outline too.
		{name: "layered", text: "Go  ©", letters: "Go", font: layered, setup: black},
		// An emoji the text font draws, in one color, whose ink at half alpha would show it drawn twice.
		{name: "text style", text: "Go  ©", letters: "Go", font: plain, setup: half, gray: true},
		{name: "layered stroke", text: "Go  ©", letters: "Go", font: layered, stroke: true, setup: stroked},
	}
	// Android 9 draws the layered font in one color.
	if sdk, _ := exec.Command("/system/bin/getprop", "ro.build.version.sdk").Output(); strings.TrimSpace(string(sdk)) == "28" {
		for i := range rows {
			rows[i].gray = rows[i].gray || rows[i].font.Family == layeredFamily
		}
	}
	ttf, err := canvastest.ColorFont(goregular.TTF, layeredFamily, '©')
	if err != nil {
		t.Fatal(err)
	}
	split := make([]float32, len(rows)) // where the emoji ends or begins, in points from the text
	var added bool
	var addErr error
	live, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		if !added {
			added = true
			_, addErr = cx.RegisterFont(ttf)
		}
		return core.View{
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGB(0xffffff)},
			Children: []core.Node{core.Canvas{
				Style: core.Style{Width: core.Pt(3 * colW), Height: core.Pt(core.Points(rowH * len(rows)))},
				Draw: func(d *core.Drawing, size core.Size) {
					d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, float32(size.Width), float32(size.Height))
					for i, r := range rows {
						split[i] = d.MeasureText(r.letters+" ", r.font)
						if r.letters == "" {
							split[i] = d.MeasureText(r.emoji, r.font)
						}
						draw := func(s string, x float32, how core.TextRendering) {
							d.Save()
							r.setup(d)
							d.SetTextRendering(how)
							d.Translate(x+left+float32(i)/16, float32(i*rowH+28)+float32(i)/16)
							if r.stroke {
								d.StrokeText(s, 0, 0, r.font)
							} else {
								d.FillText(s, 0, 0, r.font)
							}
							d.Restore()
						}
						draw(r.text, 0, core.TextRenderingGeometricPrecision)
						if r.letters != "" {
							draw(r.letters, colW, core.TextRenderingGeometricPrecision)
						} else {
							draw(r.text, colW+1.0/16, core.TextRenderingGeometricPrecision)
						}
						draw(r.text, 2*colW, core.TextRenderingAuto)
					}
				},
			}},
		}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	live.Sync()
	if addErr != nil {
		t.Fatal(addErr)
	}
	s := live.(*testSurface)
	ratio := float64(math.Float32frombits(s.s.ratio.Load()))

	check := func(img image.Image) []string {
		px := func(pt float64) int { return int(math.Round(pt * ratio)) }
		rgb := func(x, y int) [3]int {
			r, g, b, _ := img.At(img.Bounds().Min.X+x, img.Bounds().Min.Y+y).RGBA()
			return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
		}
		// ink sums how far from white a row's column is from x0 to x1, in
		// points from its text, with the ink's middle and colored pixels.
		ink := func(row, col int, x0, x1 float64) (sum, midX, midY float64, colored int) {
			from := px(float64(col * colW))
			for y := px(float64(row * rowH)); y < px(float64((row+1)*rowH)); y++ {
				for x := from + px(max(left+x0, 0)); x < from+px(min(left+x1, colW)); x++ {
					c := rgb(x, y)
					v := float64(3*255 - c[0] - c[1] - c[2])
					sum, midX, midY = sum+v, midX+v*float64(x-from), midY+v*float64(y)
					if max(c[0], c[1], c[2])-min(c[0], c[1], c[2]) > 40 {
						colored++
					}
				}
			}
			return sum, midX / sum, midY / sum, colored
		}
		var failed []string
		failf := func(format string, args ...any) { failed = append(failed, fmt.Sprintf(format, args...)) }
		for i, r := range rows {
			at := float64(split[i])
			lettersFrom, lettersTo, emojiFrom, emojiTo := -float64(left), at, at, float64(colW)
			if r.letters == "" {
				lettersFrom, lettersTo, emojiFrom, emojiTo = at, float64(colW), -float64(left), at
			}
			sum, x, y, _ := ink(i, 0, lettersFrom, lettersTo)
			_, wantX, wantY, _ := ink(i, 1, lettersFrom, lettersTo)
			switch {
			case sum == 0:
				failf("%s: drew no letters", r.name)
			case r.letters == "":
				if step := wantX - x; math.Abs(step-ratio/16) > 0.05 || math.Abs(wantY-y) > 0.05 {
					failf("%s: letters 1/16 of a point apart moved by (%.3f, %.3f) pixels, want (%.3f, 0)", r.name, step, wantY-y, ratio/16)
				}
			default:
				differ := 0
				for py := px(float64(i * rowH)); py < px(float64((i+1)*rowH)); py++ {
					for p := range px(left + lettersTo) {
						// Rounding differs by a few levels from place to place, a snapped glyph by dozens.
						if got, want := rgb(p, py), rgb(px(colW)+p, py); max(got[0]-want[0], want[0]-got[0]) > 4 || max(got[1]-want[1], want[1]-got[1]) > 4 || max(got[2]-want[2], want[2]-got[2]) > 4 {
							differ++
						}
					}
				}
				if differ > 0 {
					failf("%s: %d pixels of the letters differ from the letters alone, whose middle is (%.3f, %.3f) pixels away", r.name, differ, wantX-x, wantY-y)
				}
			}
			sum, x, y, colored := ink(i, 0, emojiFrom, emojiTo)
			plainSum, plainX, plainY, plainColored := ink(i, 2, emojiFrom, emojiTo)
			if !r.gray && colored < 100 || colored < plainColored*9/10 {
				failf("%s: the emoji drew %d colored pixels, ordinary text's %d", r.name, colored, plainColored)
			}
			// Ordinary text rounds its baseline, and both round across to a quarter pixel.
			if math.Abs(x-plainX) > 0.5 || math.Abs(y-plainY) > 1 || math.Abs(sum/plainSum-1) > 0.05 {
				failf("%s: the emoji's middle is (%.2f, %.2f) with %.0f ink, ordinary text's (%.2f, %.2f) with %.0f", r.name, x, y, sum, plainX, plainY, plainSum)
			}
			if r.name == "alpha" {
				if full, _, _, _ := ink(i-1, 0, emojiFrom, emojiTo); math.Abs(sum/full-0.5) > 0.03 {
					failf("the emoji at half alpha has %.2f of its ink, want half", sum/full)
				}
			}
		}
		return failed
	}
	var failed []string
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		raw, err := s.Screenshot()
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if failed = check(img); len(failed) == 0 {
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
