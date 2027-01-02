//go:build android && nsgotest

package android

import (
	"encoding/json"
	"math"
	"sync/atomic"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func keyboardField() core.Node {
	return core.Input{TestID: "field", AutoFocus: true, Style: core.Style{Height: core.Pt(48)}}
}

func keyboardEnd() core.Node {
	return core.View{TestID: "end", Style: core.Style{Height: core.Pt(20), Background: core.RGB(0x3366cc)}}
}

// keyboardRowType keeps the last row from recycling another.
func keyboardRowType(row int) any { return row == 59 }

func keyboardRow(_ *core.Scope, r core.ListRow) core.Node {
	if r.Index() == 59 {
		return keyboardEnd()
	}
	return core.View{Style: core.Style{Height: core.Pt(40)}}
}

var fillStyle = core.Style{FlexGrow: 1, FlexBasis: core.Pt(0)}

// The runtime adds what the keyboard covers to the end of the scroll view around the focused field, so the end the core asks for has to count it: short of that, ScrollToEnd leaves the last row behind the keyboard.
func TestScrollToEndStopsAboveKeyboard(t *testing.T) {
	testScrollToEndAboveKeyboard(t, false, func(ref, _ *core.Ref) core.Node {
		return core.Scroll{Ref: ref, Style: fillStyle, Children: []core.Node{
			keyboardField(), core.View{Style: core.Style{Height: core.Pt(2000)}}, keyboardEnd(),
		}}
	})
}

func TestListScrollToEndStopsAboveKeyboard(t *testing.T) {
	testScrollToEndAboveKeyboard(t, false, func(ref, _ *core.Ref) core.Node {
		return core.List{Ref: ref, Style: fillStyle, Header: keyboardField(), Count: func() int { return 60 }, EstimatedSize: 25, RowType: keyboardRowType, Row: keyboardRow}
	})
}

func TestParentViewportListScrollToEndStopsAboveKeyboard(t *testing.T) {
	testScrollToEndAboveKeyboard(t, true, func(ref, view *core.Ref) core.Node {
		return core.Scroll{Ref: view, Style: fillStyle, Children: []core.Node{
			keyboardField(),
			core.List{Ref: ref, Viewport: core.ListViewportParent, Count: func() int { return 60 }, EstimatedSize: 40, RowType: keyboardRowType, Row: keyboardRow},
		}}
	})
}

// testScrollToEndAboveKeyboard shows page, with ref on what scrolls to its end and, when that is in its parent's viewport, view on the parent.
func testScrollToEndAboveKeyboard(t *testing.T, parent bool, page func(ref, view *core.Ref) core.Node) {
	t.Helper()
	var ref, view core.Ref
	var covered, height atomic.Uint64
	var post func(func())
	var dismiss func()
	live, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		post, dismiss = cx.Post, cx.DismissKeyboard
		cx.Effect(func() { covered.Store(math.Float64bits(float64(cx.Env().KeyboardHeight()))) })
		cx.Effect(func() { height.Store(math.Float64bits(float64(cx.Env().Window().Height))) })
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{page(&ref, &view)}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := live.(*testSurface)
	keyboard := func() float64 { return math.Float64frombits(covered.Load()) }
	if !waitKeyboard(func() bool { return keyboard() > 0 }) {
		t.Skip("the device shows no keyboard")
	}
	var bottom float64
	endsAt := func(what string, want func() float64) {
		t.Helper()
		if !waitKeyboard(func() bool {
			data, err := s.ask(map[string]any{"op": "view-metrics", "testID": "end"})
			if err != nil {
				t.Fatal(err)
			}
			var boxes []struct{ Y, Height float64 }
			if err := json.Unmarshal([]byte(data), &boxes); err != nil {
				t.Fatal(err)
			}
			bottom = math.NaN()
			if len(boxes) == 1 {
				bottom = boxes[0].Y + boxes[0].Height
			}
			return math.Abs(bottom-want()) <= 1
		}) {
			t.Errorf("%s, the last row ends at %v, want %v", what, bottom, want())
		}
	}
	aboveKeyboard := func() float64 { return math.Float64frombits(height.Load()) - keyboard() }
	scroller := &ref
	if parent {
		scroller = &view
	}
	for _, animated := range []bool{false, true} {
		post(func() { scroller.ScrollTo(core.Point{}, false) })
		s.Sync()
		post(func() { ref.ScrollToEnd(animated) })
		endsAt("scrolled to the end", aboveKeyboard)
	}
	// The platform holds the furthest scroll, as it does a drag, to the same place.
	post(func() { scroller.ScrollTo(core.Point{}, false) })
	s.Sync()
	post(func() { scroller.ScrollTo(core.Point{Y: 100000}, false) })
	s.Sync()
	endsAt("scrolled as far as it goes", aboveKeyboard)
	post(dismiss)
	if !waitKeyboard(func() bool { return keyboard() == 0 }) {
		t.Fatal("the keyboard stayed up")
	}
	post(func() { scroller.ScrollTo(core.Point{}, false) })
	s.Sync()
	post(func() { ref.ScrollToEnd(false) })
	endsAt("scrolled to the end without the keyboard", aboveKeyboard)
}

var placedStyle = core.Style{Height: core.Pt(40), Background: core.RGB(0x3366cc)}

// Scrolling a view to a place in the viewport puts it there in what the keyboard leaves in view.
func TestRevealStopsAboveKeyboard(t *testing.T) {
	var scroll core.Ref
	testPlacedAboveKeyboard(t, &scroll, func(target *core.Ref) core.Node {
		return core.Scroll{Ref: &scroll, TestID: "scroll", Style: fillStyle, Children: []core.Node{
			keyboardField(), core.View{Style: core.Style{Height: core.Pt(1500)}}, core.View{Ref: target, TestID: "target", Style: placedStyle}, core.View{Style: core.Style{Height: core.Pt(1500)}},
		}}
	}, func(target *core.Ref, align core.ScrollAlignment) { target.Reveal(core.RevealOptions{Vertical: align}) })
}

// placedRowType keeps the target from recycling another row.
func placedRowType(row int) any { return row == 30 }

func placedRow(_ *core.Scope, r core.ListRow) core.Node {
	if r.Index() == 30 {
		return core.View{TestID: "target", Style: placedStyle}
	}
	return core.View{Style: core.Style{Height: core.Pt(40)}}
}

func placeRow(list *core.Ref, align core.ScrollAlignment) {
	switch align {
	case core.ScrollAlignNearest:
		list.RevealIndex(30, false)
	case core.ScrollAlignCenter:
		list.ScrollToIndexAt(30, 0.5, 0, false)
	default:
		list.ScrollToIndexAt(30, 1, 0, false)
	}
}

func TestListRowStopsAboveKeyboard(t *testing.T) {
	testPlacedAboveKeyboard(t, nil, func(target *core.Ref) core.Node {
		return core.List{Ref: target, TestID: "scroll", Style: fillStyle, Header: keyboardField(), Count: func() int { return 60 }, EstimatedSize: 40, RowType: placedRowType, Row: placedRow}
	}, placeRow)
}

func TestParentViewportListRowStopsAboveKeyboard(t *testing.T) {
	testPlacedAboveKeyboard(t, nil, func(target *core.Ref) core.Node {
		return core.Scroll{TestID: "scroll", Style: fillStyle, Children: []core.Node{
			keyboardField(), core.List{Ref: target, Viewport: core.ListViewportParent, Count: func() int { return 60 }, EstimatedSize: 40, RowType: placedRowType, Row: placedRow},
		}}
	}, placeRow)
}

// testPlacedAboveKeyboard shows page, which scrolls by scroller or, when that is nil, by its list target, and has place put the view with the ID target in it.
func testPlacedAboveKeyboard(t *testing.T, scroller *core.Ref, page func(target *core.Ref) core.Node, place func(target *core.Ref, align core.ScrollAlignment)) {
	t.Helper()
	var target core.Ref
	if scroller == nil {
		scroller = &target
	}
	var covered atomic.Uint64
	var post func(func())
	live, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		post = cx.Post
		cx.Effect(func() { covered.Store(math.Float64bits(float64(cx.Env().KeyboardHeight()))) })
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{page(&target)}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := live.(*testSurface)
	keyboard := func() float64 { return math.Float64frombits(covered.Load()) }
	if !waitKeyboard(func() bool { return keyboard() > 0 }) {
		t.Skip("the device shows no keyboard")
	}
	type box struct{ Y, Height float64 }
	find := func(id string) (box, bool) {
		data, err := s.ask(map[string]any{"op": "view-metrics", "testID": id})
		if err != nil {
			t.Fatal(err)
		}
		var boxes []box
		if err := json.Unmarshal([]byte(data), &boxes); err != nil {
			t.Fatal(err)
		}
		if len(boxes) != 1 {
			return box{}, false
		}
		return boxes[0], true
	}
	for _, step := range []struct {
		name  string
		align core.ScrollAlignment
		// by scrolls first, from where the step before left the view.
		by core.Points
		// at is how far down what shows of the viewport the target is.
		at float64
	}{
		{"at the end", core.ScrollAlignEnd, 0, 1},
		{"at the center", core.ScrollAlignCenter, 0, 0.5},
		{"nearest, from there", core.ScrollAlignNearest, 0, 0.5},
		{"nearest, from behind the keyboard", core.ScrollAlignNearest, -350, 1},
	} {
		if step.by != 0 {
			post(func() { scroller.ScrollBy(core.Point{Y: step.by}) })
			s.Sync()
		}
		post(func() { place(&target, step.align) })
		var got, want float64
		if !waitKeyboard(func() bool {
			view, ok := find("scroll")
			row, shown := find("target")
			if !ok || !shown {
				got = math.NaN()
				return false
			}
			// Everything is in the surface, whose end the keyboard is at.
			got, want = row.Y, view.Y+(view.Height-keyboard()-row.Height)*step.at
			return math.Abs(got-want) <= 1
		}) {
			t.Errorf("%s, the view starts at %v, want %v", step.name, got, want)
		}
	}
}
