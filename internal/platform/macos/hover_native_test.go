//go:build darwin && !ios && nsgotest

package macos

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// A test's hover enters every view under the pointer that follows hovers, as their tracking areas would, not only the pressable ancestor a press goes to: a view inside a button is entered and left with it, while a press still goes to the button (#3039).
func TestHoverEntersViewsInsidePressables(t *testing.T) {
	onMain(func() { hoverEntersViewsInsidePressables(t) })
}

func hoverEntersViewsInsidePressables(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(100, 100, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var rowIn, rowOut, iconIn, iconOut atomic.Int32
	ev := NewView(func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{TestID: "row", Role: core.RoleButton, Label: "Row", OnPress: func(core.PressEvent) {},
				OnMouseEnter: func(core.MouseEvent) { rowIn.Add(1) }, OnMouseLeave: func(core.MouseEvent) { rowOut.Add(1) },
				Style: core.Style{Width: core.Pt(200), Height: core.Pt(40), Direction: core.Row, Gap: 8, Padding: core.All(4)},
				Children: []core.Node{
					core.Text{Content: "Row", Style: core.Style{Width: core.Pt(60), Height: core.Pt(20)}},
					core.View{TestID: "icon", Style: core.Style{Width: core.Pt(16), Height: core.Pt(16)},
						OnMouseEnter: func(core.MouseEvent) { iconIn.Add(1) }, OnMouseLeave: func(core.MouseEvent) { iconOut.Add(1) }},
				}},
			core.View{TestID: "away", Style: core.Style{Width: core.Pt(200), Height: core.Pt(40)}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))

	pump := func(cond func() bool) bool {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(
				sel("runUntilDate:"), objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01))
		}
		return cond()
	}
	find := func(id string) *view {
		for _, v := range ev.s.views {
			if v != nil && v.viewProps().TestID == id {
				return v
			}
		}
		return nil
	}
	if !pump(func() bool { return find("row") != nil && find("icon") != nil && find("away") != nil }) {
		t.Fatal("the views did not mount")
	}
	row, icon, away := find("row"), find("icon"), find("away")
	middle := func(v *view) driver.Point {
		b := objc.Send[apple.CGRect](v.native, selBounds)
		p := objc.Send[apple.CGPoint](v.native, sel("convertPoint:toView:"),
			apple.CGPoint{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2}, ev.s.native)
		return driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)}
	}
	ts := &testSurface{s: ev.s, fixed: true}
	// Hover waits for the main thread, which this test holds: it runs on another goroutine while the main run loop turns.
	hover := func(at driver.Point) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = ts.Hover(at)
		}()
		if !pump(func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		}) {
			t.Fatal("Hover did not return")
		}
	}
	counts := func(ri, ro, ii, io int32) func() bool {
		return func() bool {
			return rowIn.Load() == ri && rowOut.Load() == ro && iconIn.Load() == ii && iconOut.Load() == io
		}
	}
	report := func(step string) {
		t.Errorf("%s: row entered %d left %d, icon entered %d left %d", step, rowIn.Load(), rowOut.Load(), iconIn.Load(), iconOut.Load())
	}

	at := middle(icon)
	if got := ts.hit(at); got != row.native {
		t.Errorf("a press on the icon hits %v, want the row %v", got, row.native)
	}
	hover(at)
	if !row.over || !icon.over {
		t.Errorf("hovering the icon: row over %v, icon over %v; want both", row.over, icon.over)
	}
	if !pump(counts(1, 0, 1, 0)) {
		report("hovering the icon")
	}
	hover(middle(away))
	if row.over || icon.over {
		t.Errorf("hovering elsewhere: row over %v, icon over %v; want neither", row.over, icon.over)
	}
	if !pump(counts(1, 1, 1, 1)) {
		report("hovering elsewhere")
	}
	hover(at)
	hover(driver.Point{X: -1, Y: -1})
	if row.over || icon.over {
		t.Errorf("hovering out: row over %v, icon over %v; want neither", row.over, icon.over)
	}
	if !pump(counts(2, 2, 2, 2)) {
		report("hovering out")
	}

	// A press picks the views under the pointer before the first explicit hover on a test surface.
	ts = &testSurface{s: ev.s, fixed: true}
	ev.s.pickHit(icon.native, ev.s.native.Send(selSuperview), ts.windowPoint(at), false, false)
	if !pump(counts(3, 2, 3, 2)) {
		report("picking the icon")
	}
	hover(driver.Point{X: -1, Y: -1})
	if !pump(counts(3, 3, 3, 3)) {
		report("leaving after a press")
	}
}

// A test's hover enters a view again that the window left since the last one, though the test hovered it then: a press elsewhere moves the test's pointer, and the window picks again from there when its content moves, as a sidebar a press opens moves it. The pointer coming back enters the view and its moves reach it.
func TestHoverEntersAViewThePickLeft(t *testing.T) {
	onMain(func() { hoverEntersAViewThePickLeft(t) })
}

func hoverEntersAViewThePickLeft(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(100, 100, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var in, out, moves atomic.Int32
	ev := NewView(func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{TestID: "stage", Style: core.Style{Width: core.Pt(200), Height: core.Pt(80)},
				OnMouseEnter: func(core.MouseEvent) { in.Add(1) },
				OnMouseMove:  func(core.MouseEvent) { moves.Add(1) },
				OnMouseLeave: func(core.MouseEvent) { out.Add(1) }},
			core.View{TestID: "away", Style: core.Style{Width: core.Pt(200), Height: core.Pt(40)}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	ev.s.testPointer = &apple.CGPoint{X: -1e6, Y: -1e6}
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))

	pump := func(cond func() bool) bool {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(
				sel("runUntilDate:"), objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01))
		}
		return cond()
	}
	find := func(id string) *view {
		for _, v := range ev.s.views {
			if v != nil && v.viewProps().TestID == id {
				return v
			}
		}
		return nil
	}
	if !pump(func() bool { return find("stage") != nil && find("away") != nil }) {
		t.Fatal("the views did not mount")
	}
	stage, away := find("stage"), find("away")
	middle := func(v *view) driver.Point {
		b := objc.Send[apple.CGRect](v.native, selBounds)
		p := objc.Send[apple.CGPoint](v.native, sel("convertPoint:toView:"),
			apple.CGPoint{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2}, ev.s.native)
		return driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)}
	}
	ts := &testSurface{s: ev.s, fixed: true}
	hover := func(at driver.Point) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = ts.Hover(at)
		}()
		if !pump(func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		}) {
			t.Fatal("Hover did not return")
		}
	}
	counts := func(i, o, m int32) func() bool {
		return func() bool { return in.Load() == i && out.Load() == o && moves.Load() == m }
	}
	report := func(step string) {
		t.Errorf("%s: stage entered %d left %d moved %d", step, in.Load(), out.Load(), moves.Load())
	}

	hover(middle(stage))
	if !pump(counts(1, 0, 1)) {
		report("hovering the stage")
	}
	// A press elsewhere leaves the test's pointer there, and the window picks from it when its content moves next.
	ev.s.setTestPointer(ts.windowPoint(middle(away)))
	ev.s.pickHere()
	if stage.over {
		t.Error("the pick left the stage hovered")
	}
	if !pump(counts(1, 1, 1)) {
		report("picking from elsewhere")
	}
	hover(middle(stage))
	if !stage.over {
		t.Error("hovering the stage again left it unhovered")
	}
	if !pump(counts(2, 1, 2)) {
		report("hovering the stage again")
	}
}
