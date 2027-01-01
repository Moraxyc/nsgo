//go:build android && nsgotest

package android

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestItemsMoveOnTheirTransitions deletes a red box, adds a green one in its place and pushes a blue one down over a layout animation, beside an orange one that grows on its own faster transition: midway the first two show through and blue is on its way, while orange has arrived.
func TestItemsMoveOnTheirTransitions(t *testing.T) {
	var scope *core.Scope
	var on *core.Signal[bool]
	all := &core.Ref{}
	box := func(c driver.Color, height core.Points) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(40), Height: core.Pt(height), Background: c}}
	}
	surface, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		scope, on = cx, core.NewSignal(cx, false)
		return core.View{
			Ref:   all,
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGB(0xffffff)},
			Children: []core.Node{
				core.Show{When: on.Get, Then: func(*core.Scope) core.Node { return box(core.RGB(0x00aa00), 80) }, Else: func(*core.Scope) core.Node { return box(core.RGB(0xcc0000), 40) }},
				box(core.RGB(0x0000cc), 40),
				core.View{StyleFunc: func() core.Style {
					w := core.Points(20)
					if on.Get() {
						w = 60
					}
					return core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(60), Width: core.Pt(w), Height: core.Pt(20), Background: core.RGB(0xee8800),
						Transition: core.Transition{Properties: core.TransitionLayout, Duration: 100 * time.Millisecond}}
				}},
			},
		}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := surface.(*testSurface)
	ratio := float64(math.Float32frombits(s.s.ratio.Load()))
	shot := func() func(xPt, yPt float64) color.RGBA {
		t.Helper()
		s.Sync()
		data, err := s.Screenshot()
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return func(xPt, yPt float64) color.RGBA {
			at := img.Bounds().Min.Add(image.Pt(int(math.Round(xPt*ratio)), int(math.Round(yPt*ratio))))
			return color.RGBAModel.Convert(img.At(at.X, at.Y)).(color.RGBA)
		}
	}
	white, red, green := color.RGBA{255, 255, 255, 255}, color.RGBA{0xcc, 0, 0, 255}, color.RGBA{0, 0xaa, 0, 255}
	blue, orange := color.RGBA{0, 0, 0xcc, 255}, color.RGBA{0xee, 0x88, 0, 255}
	check := func(when string, at func(x, y float64) color.RGBA, x, y float64, want color.RGBA) {
		t.Helper()
		if got := at(x, y); !nearPixelColor(got, want) {
			t.Errorf("%s: (%v, %v) shows %v, want %v", when, x, y, got, want)
		}
	}
	for deadline := time.Now().Add(5 * time.Second); !nearPixelColor(shot()(20, 20), red); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the first frame did not show")
		}
	}
	scope.Post(func() {
		all.AnimateLayout(core.LayoutAnimation{
			Create: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 6 * time.Second},
			Update: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 6 * time.Second},
			Delete: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 6 * time.Second},
		})
		on.Set(true)
	})
	time.Sleep(time.Second)
	at := shot()
	if got := at(20, 20); nearPixelColor(got, white) || nearPixelColor(got, red) || nearPixelColor(got, green) {
		t.Errorf("midway: the box going shows %v over the one coming, want a mix", got)
	}
	check("midway", at, 20, 78, blue)
	check("midway", at, 20, 118, white)
	check("midway", at, 115, 10, orange)
	time.Sleep(6 * time.Second)
	at = shot()
	check("at the end", at, 20, 20, green)
	check("at the end", at, 20, 70, green)
	check("at the end", at, 20, 118, blue)
}
