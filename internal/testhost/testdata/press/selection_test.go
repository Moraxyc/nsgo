package press_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// selectionTarget skips where no pointer drives the platform's own text selection.
func selectionTarget(t *testing.T) {
	t.Helper()
	switch target := nsgotest.Target(); target {
	case "macos", "windows", "linux":
	default:
		t.Skipf("no mouse drives NSGo's own text selection on %q", target)
	}
}

// startSelection shows area in a pressable window, which lets a press on plain text be a step, and returns what it last heard selected.
func startSelection(t *testing.T, area func(core.View) core.Node) (*nsgotest.App, *core.TextSelection) {
	t.Helper()
	last := new(core.TextSelection)
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1}, OnPress: func(core.PressEvent) {}, Children: []core.Node{
			area(core.View{Selectable: true, OnTextSelection: func(s core.TextSelection) { *last = s }}),
		}}
	}, nsgotest.Size(500, 400))
	return app, last
}

// TestSelectionFollowsTheTextDrawn double-clicks and drags over texts drawn elsewhere than their layout puts them.
func TestSelectionFollowsTheTextDrawn(t *testing.T) {
	selectionTarget(t)
	line := func(s string) core.Node {
		return core.Text{Content: s, Style: core.Style{FontSize: 16, LineHeight: 20, AlignSelf: core.AlignStart, FlexShrink: core.NoShrink}}
	}
	at := func(x, y, w, h core.Points, tr core.Transform) core.Style {
		return core.Style{Position: core.Absolute, Left: core.Pt(x), Top: core.Pt(y), Width: core.Pt(w), Height: core.Pt(h), Transform: tr}
	}
	// The marks say where a drag from the first line's start to the second's end goes.
	mark := func(id string, x, y core.Points) core.Node {
		return core.View{TestID: id, PointerEvents: core.PointerEventsNone, Style: at(x, y, 2, 2, core.Transform{})}
	}
	lines := []core.Node{core.View{Style: core.Style{Width: core.Pt(160), Height: core.Pt(60), FlexShrink: core.NoShrink},
		Children: []core.Node{line("alpha beta gamma"), line("delta epsilon zeta"), mark("from", 0, 9), mark("to", 156, 29)}}}
	var scroll core.Ref
	for _, c := range []struct {
		name  string
		area  func(core.View) core.Node
		ready func()
	}{
		{name: "plain", area: func(v core.View) core.Node {
			v.Style, v.Children = at(40, 40, 200, 60, core.Transform{}), lines
			return v
		}},
		{name: "scaled inside", area: func(v core.View) core.Node {
			v.Style = at(0, 0, 500, 400, core.Transform{})
			v.Children = []core.Node{core.View{Style: at(150, 100, 160, 60, core.Transform{Scale: 2}), Children: lines}}
			return v
		}},
		{name: "scaled around", area: func(v core.View) core.Node {
			v.Children = lines
			return core.View{Style: at(150, 100, 160, 60, core.Transform{Scale: 2}), Children: []core.Node{v}}
		}},
		{name: "turned inside", area: func(v core.View) core.Node {
			v.Style = at(0, 0, 500, 400, core.Transform{})
			v.Children = []core.Node{core.View{Style: at(150, 150, 160, 60, core.Transform{Rotate: 30}), Children: lines}}
			return v
		}},
		{name: "turned around", area: func(v core.View) core.Node {
			v.Children = lines
			return core.View{Style: at(150, 150, 160, 60, core.Transform{Rotate: 90}), Children: []core.Node{v}}
		}},
		{name: "zoomed", area: func(v core.View) core.Node {
			v.Children = lines
			return core.Scroll{Ref: &scroll, MinZoomScale: 1, MaxZoomScale: 3, Style: at(20, 20, 460, 300, core.Transform{}), Children: []core.Node{v}}
		}, ready: func() { scroll.ZoomTo(2.5, nil, false); scroll.ScrollTo(core.Point{}, false) }},
		{name: "zoomed inside", area: func(v core.View) core.Node {
			v.Style = at(0, 0, 500, 400, core.Transform{})
			v.Children = []core.Node{core.Scroll{Ref: &scroll, MinZoomScale: 1, MaxZoomScale: 3, Style: at(20, 20, 460, 300, core.Transform{}), Children: lines}}
			return v
		}, ready: func() { scroll.ZoomTo(2.5, nil, false); scroll.ScrollTo(core.Point{}, false) }},
		{name: "scaled in a scrolled view", area: func(v core.View) core.Node {
			v.Style = at(20, 20, 460, 300, core.Transform{})
			v.Children = []core.Node{core.Scroll{Ref: &scroll, Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(300), FlexShrink: core.NoShrink}},
				core.View{Style: core.Style{Margin: core.Edges{Left: 100}, Width: core.Pt(160), Height: core.Pt(60), FlexShrink: core.NoShrink, Transform: core.Transform{Scale: 1.5}}, Children: lines},
				core.View{Style: core.Style{Height: core.Pt(600), FlexShrink: core.NoShrink}},
			}}}
			return v
		}, ready: func() { scroll.ScrollTo(core.Point{Y: 200}, false) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			app, last := startSelection(t, c.area)
			if c.ready != nil {
				app.Post(c.ready)
				app.Settle()
			}
			for _, w := range []struct {
				line, word string
				at         core.Points
			}{{"alpha beta gamma", "alpha", 0.1}, {"alpha beta gamma", "gamma", 0.9}, {"delta epsilon zeta", "epsilon", 0.5}} {
				p := core.Point{X: app.Find("text:"+w.line).Frame.Size.Width * w.at, Y: 10}
				app.PressAt("text:"+w.line, p)
				app.PressAt("text:"+w.line, p)
				app.Settle()
				if last.Text != w.word {
					t.Errorf("a double click on the drawn %q selected %q", w.word, last.Text)
				}
			}
			app.DragTo("id:from", "id:to")
			app.Settle()
			if want := "alpha beta gamma\ndelta epsilon zeta"; last.Text != want {
				t.Errorf("a drag over both lines selected %q", last.Text)
			}
		})
	}
}

// numberedLines are n texts 20 points high, "line 00" on.
func numberedLines(n int) []core.Node {
	var lines []core.Node
	for i := range n {
		lines = append(lines, core.Text{Content: fmt.Sprintf("line %02d", i), Style: core.Style{FontSize: 16, LineHeight: 20, FlexShrink: core.NoShrink}})
	}
	return lines
}

// restingAt is a drag's path to end, where it rests for 40 frames.
func restingAt(end core.Point) []core.Point {
	path := []core.Point{end}
	for i := range 40 {
		path = append(path, core.Point{X: end.X, Y: end.Y + core.Points(i%2)})
	}
	return path
}

// TestSelectionScrollsAtTheEdgeDrawn drags past the edges of scroll views drawn elsewhere than their layout puts them, resting there while they scroll.
func TestSelectionScrollsAtTheEdgeDrawn(t *testing.T) {
	selectionTarget(t)
	lines := numberedLines(40)
	for _, c := range []struct {
		name string
		tr   core.Transform
		// within ends a drag inside the viewport drawn, past the edge its layout has, and past one beyond the edge drawn.
		within, past core.Point
	}{
		{"scaled", core.Transform{Scale: 2}, core.Point{Y: 62}, core.Point{Y: 140}},
		{"turned", core.Transform{Rotate: 90}, core.Point{X: -30}, core.Point{X: -80}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var offset core.Points
			app, last := startSelection(t, func(v core.View) core.Node {
				v.Children = lines
				return core.Scroll{OnScroll: func(e core.ScrollEvent) { offset = e.Offset.Y }, Children: []core.Node{v},
					Style: core.Style{Position: core.Absolute, Left: core.Pt(180), Top: core.Pt(130), Width: core.Pt(120), Height: core.Pt(100), Transform: c.tr}}
			})
			start := core.Point{X: 4, Y: 10}
			app.DragAt("text:line 02", start, restingAt(c.within)...)
			app.Settle()
			if offset != 0 || last.Text == "" {
				t.Errorf("a drag inside the viewport scrolled to %v and selected %q", offset, last.Text)
			}
			app.DragAt("text:line 02", start, restingAt(c.past)...)
			app.Settle()
			if offset < 40 || !strings.Contains(last.Text, "line 07") {
				t.Errorf("a drag past the edge scrolled to %v and selected %q", offset, last.Text)
			}
		})
	}
}

// TestSelectionScrollsWhatItBeganIn drags past the edge of a scroll view inside the area, which scrolls before the one around it does.
func TestSelectionScrollsWhatItBeganIn(t *testing.T) {
	selectionTarget(t)
	var inner, outer core.Point
	app, last := startSelection(t, func(v core.View) core.Node {
		v.Style = core.Style{FlexGrow: 1}
		v.Children = []core.Node{core.Scroll{
			OnScroll: func(e core.ScrollEvent) { outer = e.Offset },
			Style:    core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(20), Width: core.Pt(300), Height: core.Pt(280)},
			Children: []core.Node{
				core.Scroll{TestID: "inner", OnScroll: func(e core.ScrollEvent) { inner = e.Offset },
					Style: core.Style{Height: core.Pt(100), FlexShrink: core.NoShrink}, Children: numberedLines(12)},
				core.View{Style: core.Style{Height: core.Pt(700), FlexShrink: core.NoShrink}},
			},
		}}
		return v
	})
	// The pointer rests past the inner view's edge, 130 points above the outer's.
	app.DragAt("text:line 01", core.Point{X: 4, Y: 10}, restingAt(core.Point{Y: 120})...)
	app.Settle()
	if inner.Y != 140 || outer.Y != 0 || !strings.Contains(last.Text, "line 11") {
		t.Errorf("a drag past the inner view's edge scrolled it to %v and the outer one to %v, and selected %q", inner.Y, outer.Y, last.Text)
	}
	app.DragAt("text:line 09", core.Point{X: 4, Y: 10}, restingAt(core.Point{Y: 280})...)
	app.Settle()
	if inner.Y != 140 || outer.Y < 40 {
		t.Errorf("a drag past the outer view's edge scrolled it to %v and the inner one to %v", outer.Y, inner.Y)
	}
}

// TestSelectionScrollsAZoomedViewBothWays drags past the corner of a zoomed scroll view inside the area.
func TestSelectionScrollsAZoomedViewBothWays(t *testing.T) {
	selectionTarget(t)
	var scroll core.Ref
	var offset core.Point
	app, last := startSelection(t, func(v core.View) core.Node {
		v.Style = core.Style{FlexGrow: 1}
		v.Children = []core.Node{core.Scroll{Ref: &scroll, MinZoomScale: 1, MaxZoomScale: 3, OnScroll: func(e core.ScrollEvent) { offset = e.Offset },
			Style:    core.Style{Position: core.Absolute, Left: core.Pt(60), Top: core.Pt(60), Width: core.Pt(240), Height: core.Pt(160)},
			Children: []core.Node{core.View{Style: core.Style{Width: core.Pt(400), AlignItems: core.AlignStart, FlexShrink: core.NoShrink}, Children: numberedLines(20)}},
		}}
		return v
	})
	app.Post(func() { scroll.ZoomTo(2, nil, false); scroll.ScrollTo(core.Point{}, false) })
	app.Settle()
	app.DragAt("text:line 01", core.Point{X: 4, Y: 10}, restingAt(core.Point{X: 270, Y: 140})...)
	app.Settle()
	if offset.X < 40 || offset.Y < 40 || !strings.Contains(last.Text, "line 05") {
		t.Errorf("a drag past the corner scrolled to %v and selected %q", offset, last.Text)
	}
	was := offset
	app.DragAt("text:line 01", core.Point{X: 4, Y: 10}, core.Point{X: 10})
	app.Settle()
	if offset.X > was.X || offset.Y > was.Y {
		t.Errorf("a drag inside the view scrolled from %v to %v", was, offset)
	}
}

// TestSelectionStartsFromWhatTakesPresses holds a press inside a selection area to what is under it until it drags past 10 points, which selects.
func TestSelectionStartsFromWhatTakesPresses(t *testing.T) {
	selectionTarget(t)
	pressed := map[string]int{}
	press := func(name string) func(core.PressEvent) { return func(core.PressEvent) { pressed[name]++ } }
	button := func(name string, disabled bool, children ...core.Node) core.View {
		v := core.View{TestID: name, Role: core.RoleButton, Style: core.Style{Width: core.Pt(80), Height: core.Pt(40), FlexShrink: core.NoShrink}, OnPress: press(name), Children: children}
		if disabled {
			v.Disabled = func() bool { return true }
		}
		return v
	}
	link := core.Text{Style: core.Style{FontSize: 16, FlexShrink: core.NoShrink}, Spans: []core.Span{{Content: "link", OnPress: press("link")}, {Content: " here"}}}
	beside := core.Text{Content: "words beside it", Style: core.Style{FontSize: 16, FlexShrink: core.NoShrink}}
	outer := button("outer", false, button("inner", false))
	outer.Style = core.Style{Padding: core.All(10), FlexShrink: core.NoShrink}
	for _, c := range []struct {
		name, id string
		y        core.Points
		start    core.Node
		// presses is what a press presses, "" for nothing.
		presses string
	}{
		{"button", "id:button", 20, button("button", false), "button"},
		{"disabled button", "id:disabled", 20, button("disabled", true), ""},
		{"nested pressables", "id:inner", 20, outer, "inner"},
		{"link", "text:link", 10, link, "link"},
		{"link drawn twice its size", "text:link", 10, core.View{Style: core.Style{FlexShrink: core.NoShrink, Transform: core.Transform{Scale: 2}}, Children: []core.Node{link}}, "link"},
	} {
		t.Run(c.name, func(t *testing.T) {
			app, last := startSelection(t, func(v core.View) core.Node {
				v.Style = core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 20, Padding: core.All(40)}
				v.Children = []core.Node{c.start, beside}
				return v
			})
			for _, d := range []struct {
				by      core.Points
				selects bool
			}{{6, false}, {200, true}} {
				clear(pressed)
				*last = core.TextSelection{}
				app.DragAt(c.id, core.Point{X: 6, Y: c.y}, core.Point{X: d.by})
				app.Settle()
				want := map[string]int{}
				if !d.selects && c.presses != "" {
					want[c.presses] = 1
				}
				if !maps.Equal(pressed, want) {
					t.Errorf("a drag of %v points pressed %v, want %v", d.by, pressed, want)
				}
				if got := last.Text != ""; got != d.selects {
					t.Errorf("a drag of %v points selected %q", d.by, last.Text)
				}
			}
		})
	}
}
