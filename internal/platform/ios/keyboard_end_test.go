//go:build ios && nsgotest

package ios_test

import (
	"fmt"
	"math"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

var (
	keyboardFill  = core.Style{FlexGrow: 1, FlexBasis: core.Pt(0)}
	keyboardField = core.Input{TestID: "field", Style: core.Style{Height: core.Pt(48)}}
	keyboardEnd   = core.View{TestID: "end", Style: core.Style{Height: core.Pt(20), Background: core.RGB(0x3366cc)}}
)

// noSoftwareKeyboard ends a test whose focused field shows no software keyboard. An iPhone with a hardware keyboard connected shows none, a simulator always does: a test left out there would go unseen.
func noSoftwareKeyboard(t *testing.T) {
	t.Helper()
	if ios.OnSimulatorForTest() {
		t.Fatal("the focused field shows no software keyboard")
	}
	t.Skip("the device shows no software keyboard")
}

// keyboardRowType keeps the last row from recycling another.
func keyboardRowType(row int) any { return row == 59 }

func keyboardRow(_ *core.Scope, r core.ListRow) core.Node {
	if r.Index() == 59 {
		return keyboardEnd
	}
	return core.View{Style: core.Style{Height: core.Pt(40)}}
}

// The keyboard adds to the content inset of the scroll view around the focused input, so the end the core asks for has to count it: short of that, ScrollToEnd leaves the last row behind the keyboard.
func TestScrollToEndStopsAboveKeyboard(t *testing.T) {
	testScrollToEndAboveKeyboard(t, false, func(ref, _ *core.Ref) core.Node {
		return core.Scroll{Ref: ref, Style: keyboardFill, Children: []core.Node{
			keyboardField, core.View{Style: core.Style{Height: core.Pt(2000)}}, keyboardEnd,
		}}
	})
}

func TestListScrollToEndStopsAboveKeyboard(t *testing.T) {
	testScrollToEndAboveKeyboard(t, false, func(ref, _ *core.Ref) core.Node {
		return core.List{Ref: ref, Style: keyboardFill, Header: keyboardField, Count: func() int { return 60 }, EstimatedSize: 25, RowType: keyboardRowType, Row: keyboardRow}
	})
}

func TestParentViewportListScrollToEndStopsAboveKeyboard(t *testing.T) {
	testScrollToEndAboveKeyboard(t, true, func(ref, view *core.Ref) core.Node {
		return core.Scroll{Ref: view, Style: keyboardFill, Children: []core.Node{
			keyboardField,
			core.List{Ref: ref, Viewport: core.ListViewportParent, Count: func() int { return 60 }, EstimatedSize: 40, RowType: keyboardRowType, Row: keyboardRow},
		}}
	})
}

// testScrollToEndAboveKeyboard shows page, with ref on what scrolls to its end and, when that is in its parent's viewport, view on the parent.
func testScrollToEndAboveKeyboard(t *testing.T, parent bool, page func(ref, view *core.Ref) core.Node) {
	t.Helper()
	var ref, view core.Ref
	var covered, height atomic.Uint32
	var dismiss func()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		dismiss = cx.DismissKeyboard
		cx.Effect(func() { covered.Store(math.Float32bits(float32(cx.Env().KeyboardHeight()))) })
		cx.Effect(func() { height.Store(math.Float32bits(float32(cx.Env().Window().Height))) })
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{page(&ref, &view)}}
	})
	app.WaitFor("id:field", 5*time.Second)
	keyboard := func() float32 { return math.Float32frombits(covered.Load()) }
	within := func(done func() bool) bool {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if app.Settle(); done() {
				return true
			}
		}
		return false
	}
	app.Press("id:field")
	if !within(func() bool { return keyboard() > 0 }) {
		noSoftwareKeyboard(t)
	}
	endsAboveKeyboard := func(what string) {
		t.Helper()
		var bottom, want float32
		if !within(func() bool {
			b, ok := ios.ViewBoundsForTest("end")
			bottom, want = float32(b.Origin.Y+b.Size.Height), math.Float32frombits(height.Load())-keyboard()
			return ok && math.Abs(float64(bottom-want)) <= 1
		}) {
			t.Errorf("%s, the last row ends at %v, want %v", what, bottom, want)
		}
	}
	scroller := &ref
	if parent {
		scroller = &view
	}
	top := func() {
		app.Post(func() { scroller.ScrollTo(core.Point{}, false) })
		app.Settle()
	}
	for _, animated := range []bool{false, true} {
		top()
		app.Post(func() { ref.ScrollToEnd(animated) })
		endsAboveKeyboard("scrolled to the end")
	}
	// UIKit holds the furthest scroll, as it does a drag, to the same place.
	top()
	app.Post(func() { scroller.ScrollTo(core.Point{Y: 100000}, false) })
	endsAboveKeyboard("scrolled as far as it goes")
	app.Post(dismiss)
	if !within(func() bool { return keyboard() == 0 }) {
		t.Fatal("the keyboard stayed up")
	}
	top()
	app.Post(func() { ref.ScrollToEnd(false) })
	endsAboveKeyboard("scrolled to the end without the keyboard")
}

// A tap that puts the keyboard away presses what it landed on too, also where the content moves down as the keyboard's room goes, and only after the field it takes the focus from has committed its value.
func TestTapPutsKeyboardAwayAndPresses(t *testing.T) {
	var ref core.Ref
	var covered atomic.Uint32
	var order []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		amount := core.NewSignal(cx, 0.0)
		cx.Effect(func() { covered.Store(math.Float32bits(float32(cx.Env().KeyboardHeight()))) })
		return core.Scroll{Ref: &ref, Style: keyboardFill, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(600)}},
			ui.NumberInput{TestID: "amount", Value: amount.Get, OnChange: func(v float64) {
				order = append(order, fmt.Sprintf("committed %v", v))
				amount.Set(v)
			}, Style: core.Style{Height: core.Pt(48)}},
			core.View{TestID: "save", OnPress: func(core.PressEvent) { order = append(order, fmt.Sprintf("saved %v", amount.Get())) }, Style: core.Style{Height: core.Pt(48), Background: core.RGB(0x3366cc)}},
		}}
	})
	app.WaitFor("id:amount", 5*time.Second)
	keyboard := func(up bool) bool {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if app.Settle(); (covered.Load() != 0) == up {
				return true
			}
		}
		return false
	}
	app.Type("id:amount", "42")
	if !keyboard(true) {
		noSoftwareKeyboard(t)
	}
	app.Post(func() { ref.ScrollToEnd(false) })
	app.Settle()
	app.Press("id:save")
	if !keyboard(false) {
		t.Error("the keyboard stayed up")
	}
	var got []string
	app.Post(func() { got = slices.Clone(order) })
	app.Settle()
	if want := []string{"committed 42", "saved 42"}; !slices.Equal(got, want) {
		t.Errorf("the tap ran %q, want %q", got, want)
	}
}

var placedStyle = core.Style{Height: core.Pt(40), Background: core.RGB(0x3366cc)}

// Scrolling a view to a place in the viewport puts it there in what the keyboard leaves in view.
func TestRevealStopsAboveKeyboard(t *testing.T) {
	var scroll core.Ref
	testPlacedAboveKeyboard(t, &scroll, func(target *core.Ref) core.Node {
		return core.Scroll{Ref: &scroll, TestID: "scroll", Style: keyboardFill, Children: []core.Node{
			keyboardField, core.View{Style: core.Style{Height: core.Pt(1500)}}, core.View{Ref: target, TestID: "target", Style: placedStyle}, core.View{Style: core.Style{Height: core.Pt(1500)}},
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
		return core.List{Ref: target, TestID: "scroll", Style: keyboardFill, Header: keyboardField, Count: func() int { return 60 }, EstimatedSize: 40, RowType: placedRowType, Row: placedRow}
	}, placeRow)
}

func TestParentViewportListRowStopsAboveKeyboard(t *testing.T) {
	testPlacedAboveKeyboard(t, nil, func(target *core.Ref) core.Node {
		return core.Scroll{TestID: "scroll", Style: keyboardFill, Children: []core.Node{
			keyboardField, core.List{Ref: target, Viewport: core.ListViewportParent, Count: func() int { return 60 }, EstimatedSize: 40, RowType: placedRowType, Row: placedRow},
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
	var covered atomic.Uint32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() { covered.Store(math.Float32bits(float32(cx.Env().KeyboardHeight()))) })
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{page(&target)}}
	})
	app.WaitFor("id:field", 5*time.Second)
	keyboard := func() float64 { return float64(math.Float32frombits(covered.Load())) }
	within := func(done func() bool) bool {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if app.Settle(); done() {
				return true
			}
		}
		return false
	}
	app.Press("id:field")
	if !within(func() bool { return keyboard() > 0 }) {
		noSoftwareKeyboard(t)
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
			app.Post(func() { scroller.ScrollBy(core.Point{Y: step.by}) })
			app.Settle()
		}
		app.Post(func() { place(&target, step.align) })
		var got, want float64
		if !within(func() bool {
			view, ok := ios.ViewBoundsForTest("scroll")
			row, shown := ios.ViewBoundsForTest("target")
			if !ok || !shown {
				got = math.NaN()
				return false
			}
			got, want = float64(row.Origin.Y), float64(view.Origin.Y)+(float64(view.Size.Height-row.Size.Height)-keyboard())*step.at
			return math.Abs(got-want) <= 1
		}) {
			t.Errorf("%s, the view starts at %v, want %v", step.name, got, want)
		}
	}
}
