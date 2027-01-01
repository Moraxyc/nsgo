package capture_test

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A multiline input with more lines than fit shows them in its padding box alone, under its top and bottom padding, at rest and scrolled, and Overflow: Hidden rounds that box.
func TestStyleInputClipsItsLines(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("needs a target")
	}
	// Each input is 100 by 58 inside a border of 3, in a cell that leaves 20 around it and 52 below. A line is 20 high, and its letters cross the padding box's edges in every input whatever the font: 40 to 60 or 34 to 54 of its 52 at rest, and -8 to 12 and 32 to 52 scrolled.
	const width, height, border, cellW, cellH = 100.0, 58.0, 3.0, 140.0, 130.0
	inputs := []struct {
		name  string
		style core.Style
		field core.Ref
	}{
		{name: "plain"},
		{name: "padded", style: core.Style{Padding: core.All(14)}},
		{name: "rounded", style: core.Style{Padding: core.All(14), CornerRadius: 12}},
		{name: "hidden", style: core.Style{Overflow: core.Hidden, CornerRadius: 25}},
	}
	cell := func(i int) (x, y float64) { return 20 + float64(i%2)*cellW, 20 + float64(i/2)*cellH }
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		var nodes []core.Node
		for i := range inputs {
			style := inputs[i].style
			x, y := cell(i)
			style.Position, style.Left, style.Top = core.Absolute, core.Pt(core.Points(x)), core.Pt(core.Points(y))
			style.Width, style.Height = core.Pt(width), core.Pt(height)
			style.BorderWidth, style.BorderColor = border, styleBlue
			style.Color, style.FontSize, style.FontWeight, style.LineHeight = styleRed, 20, 700, 20
			nodes = append(nodes, core.Input{Ref: &inputs[i].field, Multiline: true, DefaultValue: strings.Repeat("HHHHH\n", 8) + "HHHHH", Style: style})
		}
		return core.View{Style: core.Style{FlexGrow: 1, Background: core.RGB(0xffffff)}, Children: nodes}
	}, nsgotest.Size(300, 280), nsgotest.Environment(core.Environment{}))

	red := func(c color.RGBA) bool { return c.R > 180 && c.G < 120 && c.B < 120 }
	check := func(at string, scrolled bool) {
		t.Helper()
		app.Settle()
		time.Sleep(300 * time.Millisecond)
		// A phone's window is the screen's, whatever size the test asks for.
		var windowWidth core.Points
		app.Post(func() { windowWidth = scope.Env().Window().Width })
		img := captureWindow(t, app, scope)
		s := stylePixels{img, float64(img.Bounds().Dx()) / float64(windowWidth)}
		for i := range inputs {
			left, top := cell(i)
			var above, below, outside, corner int
			for y := -20.0; y < cellH-20; y += 1 / s.scale {
				for x := -20.0; x < cellW-20; x += 1 / s.scale {
					// at takes points from 40, 40.
					if !red(s.at(left+x-40, top+y-40)) {
						continue
					}
					switch {
					case x < border-1 || x > width-border+1 || y < border-1 || y > height-border+1:
						outside++
					case y < border+6:
						above++
					case y > height-border-6:
						below++
					}
					// The padding box's top left corner, past its radius of 22.
					if dx, dy := 25-x, 25-y; dx > 0 && dy > 0 && dx*dx+dy*dy > 23*23 {
						corner++
					}
				}
			}
			name := inputs[i].name
			if outside > 0 {
				t.Errorf("%s, %s: %d pixels of text outside the padding box", name, at, outside)
			}
			if below == 0 {
				t.Errorf("%s, %s: no text along the padding box's bottom edge", name, at)
			}
			if scrolled && above == 0 {
				t.Errorf("%s, %s: no text along the padding box's top edge", name, at)
			}
			if inputs[i].style.Overflow == core.Hidden && corner > 0 {
				t.Errorf("%s, %s: %d pixels of text in the corner its radius cuts away", name, at, corner)
			}
		}
	}
	check("at rest", false)
	app.Post(func() {
		for i := range inputs {
			inputs[i].field.ScrollTo(core.Point{Y: 28 + inputs[i].style.Padding.Top}, false)
		}
	})
	check("scrolled", true)
}
