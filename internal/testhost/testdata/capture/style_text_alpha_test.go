package capture_test

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A translucent color lets as much of what is behind it through in a text, a span and a link as in a view, over light, dark and color.
func TestStyleTextKeepsItsAlpha(t *testing.T) {
	kinds := []struct {
		name string
		node func(core.Color) core.Node
	}{
		{"view", func(c core.Color) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(30), Height: core.Pt(24), Background: c}}
		}},
		{"text", func(c core.Color) core.Node {
			return core.Text{Content: "███", Style: core.Style{FontSize: 16, LineHeight: 24, Color: c}}
		}},
		{"span", func(c core.Color) core.Node {
			return core.Text{Style: core.Style{FontSize: 16, LineHeight: 24}, Spans: []core.Span{{Content: "███", Style: core.Style{Color: c}}}}
		}},
		{"link", func(c core.Color) core.Node {
			return core.Text{Style: core.Style{FontSize: 16, LineHeight: 24}, Spans: []core.Span{{Content: "███", Style: core.Style{Color: c}, OnPress: func(core.PressEvent) {}}}}
		}},
	}
	colors := []core.Color{core.RGBA(0xff0000, 0.5), core.RGBA(0xffffff, 0.5), core.RGBA(0x1c1c1c, 0.55), core.RGBA(0x0000ff, 0.3)}
	at := textAlphaPixels(t, colors, len(kinds), func(_ *core.Scope, c core.Color, kind int) core.Node { return kinds[kind].node(c) })
	for back := range textAlphaBacks {
		for i := range colors {
			want := at(back, i, 0)
			for k := 1; k < len(kinds); k++ {
				if got := at(back, i, k); !near(got, want) {
					t.Errorf("color %d over ground %d: a %s shows %v, want the view's %v", i, back, kinds[k].name, got, want)
				}
			}
		}
	}
}

// An animated color shows as itself whatever the alpha of the color it replaces, on a text and its spans.
func TestStyleAnimatedTextColorKeepsItsAlpha(t *testing.T) {
	if nsgotest.Target() != "android" {
		t.Skip("checks how Android fills a text with an animated color")
	}
	colors := []core.Color{core.RGB(0xff0000), core.RGBA(0xff0000, 0.5), core.RGBA(0x0000ff, 0.3)}
	const under = 0.4 // the alpha of the color animated over
	at := textAlphaPixels(t, colors, 3, func(cx *core.Scope, c core.Color, kind int) core.Node {
		if kind == 0 {
			return core.View{Style: core.Style{Width: core.Pt(30), Height: core.Pt(24), Background: c}}
		}
		style := core.Style{FontSize: 16, LineHeight: 24, Color: core.RGBA(0x00ff00, under), Animated: &core.AnimatedStyle{
			TextColor: core.Interpolate(core.NewAnimatedValue(cx, 0), core.Interpolation{Input: []float64{0, 1}, Colors: []core.Color{c, c}})}}
		if kind == 1 {
			return core.Text{Content: "███", Style: style}
		}
		return core.Text{Style: style, Spans: []core.Span{{Content: "███", Style: core.Style{Color: core.RGBA(0x00ff00, under)}}}}
	})
	for back := range textAlphaBacks {
		for i := range colors {
			want := at(back, i, 0)
			for k, name := range []string{"text", "span"} {
				if got := at(back, i, k+1); !near(got, want) {
					t.Errorf("color %d over ground %d: a %s shows %v, want the view's %v", i, back, name, got, want)
				}
			}
		}
	}
}

// textAlphaBacks are the grounds textAlphaPixels draws on: light, dark and a color.
var textAlphaBacks = []core.Color{core.RGB(0xffffff), core.RGB(0x000000), core.RGB(0x40c040)}

func near(a, b color.RGBA) bool {
	off := func(a, b uint8) bool { return max(int(a)-int(b), int(b)-int(a)) > 12 }
	return !off(a.R, b.R) && !off(a.G, b.G) && !off(a.B, b.B)
}

// textAlphaPixels draws build's node for each color and kind on each ground, and answers with the pixel in the middle of one.
func textAlphaPixels(t *testing.T, colors []core.Color, kinds int, build func(cx *core.Scope, c core.Color, kind int) core.Node) func(back, color, kind int) color.RGBA {
	t.Helper()
	if nsgotest.Target() == "" {
		t.Skip("needs a target")
	}
	id := func(back, color, kind int) string { return fmt.Sprintf("alpha-%d-%d-%d", back, color, kind) }
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		var grounds []core.Node
		for b, back := range textAlphaBacks {
			var nodes []core.Node
			for i, c := range colors {
				for k := range kinds {
					nodes = append(nodes, core.View{TestID: id(b, i, k), Style: core.Style{Position: core.Absolute, Left: core.Pt(core.Points(10 + 60*k)), Top: core.Pt(core.Points(3 + 30*i))},
						Children: []core.Node{build(cx, c, k)}})
				}
			}
			grounds = append(grounds, core.View{Style: core.Style{Height: core.Pt(core.Points(30 * len(colors))), Background: back}, Children: nodes})
		}
		return core.View{Style: core.Style{FlexGrow: 1}, Children: grounds}
	}, nsgotest.Size(260, 360), nsgotest.Environment(core.Environment{}))
	app.Settle()
	time.Sleep(300 * time.Millisecond)
	var width core.Points
	app.Post(func() { width = scope.Env().Window().Width })
	img := captureWindow(t, app, scope)
	s := stylePixels{img, float64(img.Bounds().Dx()) / float64(width)}
	return func(back, color, kind int) color.RGBA {
		b := app.Find("id:" + id(back, color, kind)).Bounds()
		// at takes points from 40, 40.
		return s.at(float64(b.Origin.X+b.Size.Width/2)-40, float64(b.Origin.Y+b.Size.Height/2)-40)
	}
}
