//go:build darwin && !ios

package macos

import (
	"fmt"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// The window server counts a quick click where a pushed page has replaced the view that took the one before as a double click; the window makes it the new view's first click, and counts that view's clicks after it from there (#900).
func TestClicksRestartOnAnotherView(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 200, 100), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s := newSurface(Options{Width: 200, Height: 100}, false)
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
			window.Send(sel("close"))
			window.Send(selRelease)
		}()
		// The pages are Go views: the Go pick does not enter plain NSViews, as NSH's root_hit.
		var sides []objc.ID
		for i, x := range []float64{0, 100} {
			side := objc.ID(classView).Send(selNew)
			side.Send(selSetFrame, apple.Rect(x, 0, 100, 100))
			s.native.Send(sel("addSubview:"), side)
			views[side] = &view{id: driver.NodeID(i + 1), kind: driver.KindView, native: side, content: side, surface: s,
				frame:  driver.Bounds{Origin: driver.Point{X: driver.Points(x)}, Size: driver.Size{Width: 100, Height: 100}},
				framed: true, style: &driver.ViewStyle{Opacity: 1}}
			sides = append(sides, side)
			side.Send(selRelease)
		}
		defer func() {
			for _, side := range sides {
				delete(views, side)
			}
		}()
		const left, right = 50, 150
		for i, c := range []struct {
			kind      uint
			x         float64
			reported  int
			delivered int
		}{
			{evLeftDown, left, 1, 1},
			{evLeftDown, right, 2, 1}, // the page changed under the pointer
			{evLeftUp, right, 2, 2},
			{evLeftDown, right, 3, 2}, // a double click of the new view
			{evLeftDown, right, 1, 1},
			{evLeftDown, right, 2, 2}, // a double click on one view stays one
			{evLeftDown, left, 3, 1},
		} {
			event := objc.ID(apple.Class("NSEvent")).Send(
				sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
				c.kind, apple.CGPoint{X: c.x, Y: 50}, uint(0), float64(i), objc.Send[int](window, sel("windowNumber")), objc.ID(0), 0, c.reported, float32(1))
			if got := objc.Send[int](s.restartClicks(event), sel("clickCount")); got != c.delivered {
				t.Errorf("event %d at %v: clickCount %d, want %d", i, c.x, got, c.delivered)
			}
		}
	})
}

// A view drawn outside its parent, as a card floating out of a collapsed sidebar's zero-width slot is, hears the
// pointer come, move and go where the hit test finds it: AppKit sends its tracking area no entry or move there.
func TestWindowHoversViewOutsideItsParent(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		var heard []driver.EventKind
		eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventMouseEnter || e.Kind == driver.EventMouseMove || e.Kind == driver.EventMouseLeave {
				heard = append(heard, e.Kind)
			}
		}})
		defer eng.Close()
		window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 300, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s := newSurface(Options{Width: 300, Height: 200}, false)
		s.engine = eng
		s.views = make([]*view, 3)
		s.animator = driver.NewAnimator(func(driver.Event) {})
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		slot := s.create(driver.KindView, 1)
		s.views[1] = slot
		slot.native.Send(selSetFrame, apple.Rect(0, 0, 0, 200))
		slot.frame, slot.framed = driver.Bounds{Size: driver.Size{Height: 200}}, true
		slot.overflow = driver.Bounds{Size: driver.Size{Width: 120, Height: 200}}
		s.native.Send(selAddSubview, slot.native)
		card := s.create(driver.KindView, 2)
		s.views[2], card.up = card, slot
		card.native.Send(selSetFrame, apple.Rect(0, 0, 120, 200))
		card.frame, card.framed = driver.Bounds{Size: driver.Size{Width: 120, Height: 200}}, true
		slot.content.Send(selAddSubview, card.native)
		card.setEvents(1<<driver.EventMouseEnter | 1<<driver.EventMouseMove | 1<<driver.EventMouseLeave)
		defer func() {
			s.delete(card, false)
			s.delete(slot, false)
		}()

		toWin := func(x, y float64) apple.CGPoint {
			return objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), apple.CGPoint{X: x, Y: y}, objc.ID(0))
		}
		on, off := toWin(60, 100), toWin(200, 100)
		if !covers(card, s.hitAt(on)) {
			t.Fatal("the hit test misses the card outside its slot")
		}
		s.pick(on, true, true)
		if fmt.Sprint(heard) != fmt.Sprint([]driver.EventKind{driver.EventMouseEnter, driver.EventMouseMove}) {
			t.Fatalf("the pointer coming onto the card reported %v, want an enter and a move", heard)
		}
		s.pick(toWin(70, 100), true, true)
		s.pick(off, true, true)
		want := []driver.EventKind{driver.EventMouseEnter, driver.EventMouseMove, driver.EventMouseMove, driver.EventMouseLeave}
		if fmt.Sprint(heard) != fmt.Sprint(want) {
			t.Fatalf("the pointer moving on and leaving the card reported %v, want %v", heard, want)
		}
		if _, in := s.inside[card]; in || card.over {
			t.Fatal("the card stayed hovered once the pointer left it")
		}
	})
}

// A view that stops hearing hovers while the pointer is over it, as a button whose selected look drops its hover
// style does, leaves at once: the core would otherwise keep the hover and show it again once the view hears
// hovers again, with the pointer gone.
func TestWindowViewLeavesWhenItStopsHearingHovers(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		var heard []driver.EventKind
		eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventMouseEnter || e.Kind == driver.EventMouseLeave {
				heard = append(heard, e.Kind)
			}
		}})
		defer eng.Close()
		window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 300, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s := newSurface(Options{Width: 300, Height: 200}, false)
		s.engine = eng
		s.views = make([]*view, 2)
		s.animator = driver.NewAnimator(func(driver.Event) {})
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		button := s.create(driver.KindView, 1)
		s.views[1] = button
		button.native.Send(selSetFrame, apple.Rect(0, 0, 120, 200))
		button.frame, button.framed = driver.Bounds{Size: driver.Size{Width: 120, Height: 200}}, true
		s.native.Send(selAddSubview, button.native)
		hovers := driver.EventMask(1<<driver.EventMouseEnter | 1<<driver.EventMouseLeave)
		button.setEvents(hovers)
		defer s.delete(button, false)

		on := objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), apple.CGPoint{X: 60, Y: 100}, objc.ID(0))
		s.pick(on, true, true)
		if fmt.Sprint(heard) != fmt.Sprint([]driver.EventKind{driver.EventMouseEnter}) {
			t.Fatalf("the pointer coming onto the button reported %v, want an enter", heard)
		}
		button.setEvents(0)
		want := []driver.EventKind{driver.EventMouseEnter, driver.EventMouseLeave}
		if fmt.Sprint(heard) != fmt.Sprint(want) {
			t.Fatalf("the button that stopped hearing hovers reported %v, want %v", heard, want)
		}
		if _, in := s.inside[button]; in || button.over {
			t.Fatal("the button stayed hovered once it stopped hearing hovers")
		}
		button.setEvents(hovers)
		s.pick(on, true, true)
		want = append(want, driver.EventMouseEnter)
		if fmt.Sprint(heard) != fmt.Sprint(want) {
			t.Fatalf("the pointer resting on the button once it heard hovers again reported %v, want %v", heard, want)
		}
	})
}

// A delayed overlay can reach the window after deactivation even if no
// more pointer events arrive. It must stay in the view tree, not order a panel.
func TestBackgroundWindowDoesNotOrderOverlay(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		window := newTestNSWindow()
		defer window.Send(selRelease)
		defer window.Send(sel("close"))
		s := newSurface(Options{Width: 200, Height: 100}, false)
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
		}()
		root := s.create(driver.KindView, 1)
		popup := s.create(driver.KindView, 2)
		s.views, s.root = []*view{nil, root, popup}, 1
		defer s.delete(root, false)
		defer s.delete(popup, false)
		defer s.closeOverlayPanels()
		s.native.Send(selAddSubview, root.native)
		popup.up = root
		popup.props = &driver.ViewProps{BeyondWindow: true}
		s.beyondCount = 1
		root.childHost().Send(selAddSubview, popup.native)
		for _, lc := range []driver.Lifecycle{driver.LifecycleInactive, driver.LifecycleBackground} {
			s.env.Lifecycle = lc
			s.syncOverlayPanels()
			if overlayPanelOf(popup) != nil || popup.native.Send(selSuperview) != root.childHost() {
				t.Fatalf("%v: the delayed overlay was promoted to a child panel", lc)
			}
		}
		if !objc.Send[bool](nsApp(), sel("isActive")) {
			// A batch queued while active can arrive before the resign notification
			// updates s.env; AppKit's live active state still blocks panel ordering.
			s.env.Lifecycle = driver.LifecycleActive
			s.syncOverlayPanels()
			if overlayPanelOf(popup) != nil || popup.native.Send(selSuperview) != root.childHost() {
				t.Fatal("in-flight active batch promoted a child panel while NSApp is inactive")
			}
		}
	})
}

// A secondary click opens its menu past the window without activating the
// app. The panel must not be a child window, which would raise the window,
// until the app becomes active, and what opens after the menu waits again.
func TestInactiveSecondaryClickOrdersMenuPanel(t *testing.T) {
	onMain(func() {
		loadAppKit()
		if objc.Send[bool](nsApp(), sel("isActive")) {
			t.Skip("the test's app is active")
		}
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		window := newTestNSWindow()
		defer window.Send(selRelease)
		defer window.Send(sel("close"))
		s := newSurface(Options{Width: 200, Height: 100}, false)
		s.engine = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
		}()
		window.Send(sel("orderFrontRegardless"))
		if !s.onScreen() {
			t.Skip("no space shows the window")
		}
		s.env.Lifecycle = driver.LifecycleInactive
		root := s.create(driver.KindView, 1)
		menu, submenu := s.create(driver.KindView, 2), s.create(driver.KindView, 3)
		s.views, s.root = []*view{nil, root, menu, submenu}, 1
		defer s.delete(root, false)
		defer s.delete(menu, false)
		defer s.delete(submenu, false)
		defer s.closeOverlayPanels()
		s.native.Send(selAddSubview, root.native)
		root.native.Send(selSetFrame, apple.Rect(0, 0, 200, 100))
		root.frame, root.framed = driver.Bounds{Size: driver.Size{Width: 200, Height: 100}}, true
		root.setEvents(1 << driver.EventContextMenu)
		show := func(v *view, on bool) {
			v.up = root
			v.props = &driver.ViewProps{BeyondWindow: on}
			if on {
				s.beyondCount++
			} else {
				s.beyondCount--
			}
			if v.native.Send(selSuperview) == 0 {
				root.childHost().Send(selAddSubview, v.native)
			}
			s.syncOverlayPanels()
		}
		click := func() {
			const rightMouseDownType = 3
			event := objc.ID(apple.Class("NSEvent")).Send(
				sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
				uint(rightMouseDownType), apple.CGPoint{X: 20, Y: 20}, uint(0), float64(0), objc.Send[int](window, sel("windowNumber")), objc.ID(0), 0, 1, float32(1))
			s.pressOutside(event)
			rightMouseDown(root.native, sel("rightMouseDown:"), event)
		}

		click()
		show(menu, true)
		show(submenu, true)
		for _, v := range []*view{menu, submenu} {
			p := overlayPanelOf(v)
			if p == nil {
				t.Fatal("the inactive app's menu stayed in its window")
			}
			if p.panel.Send(sel("parentWindow")) != 0 {
				t.Error("the inactive app's menu is a child window, which raises its window")
			}
			if !objc.Send[bool](p.panel, sel("isVisible")) || objc.Send[int](p.panel, sel("level")) <= objc.Send[int](window, sel("level")) {
				t.Error("the menu does not show over other windows")
			}
		}
		if objc.Send[bool](nsApp(), sel("isActive")) {
			t.Error("the menu activated the app")
		}

		// Active again, the panel is a child window at its window's level.
		p := overlayPanelOf(menu)
		p.attach()
		if p.panel.Send(sel("parentWindow")) != window || objc.Send[int](p.panel, sel("level")) != objc.Send[int](window, sel("level")) {
			t.Error("the attached panel did not join its window")
		}

		// The click allows its own menu only.
		show(submenu, false)
		show(menu, false)
		show(menu, true)
		if overlayPanelOf(menu) != nil {
			t.Error("an overlay after the menu took a panel without a click")
		}
		show(menu, false)

		// A window off screen takes its menu with it.
		click()
		show(menu, true)
		if overlayPanelOf(menu) == nil {
			t.Fatal("the second click's menu stayed in its window")
		}
		window.Send(sel("orderOut:"), objc.ID(0))
		s.syncOverlayPanels()
		if overlayPanelOf(menu) != nil {
			t.Error("the menu outlived its window on screen")
		}
	})
}

// Deleting a view while a mouse button is held on it must not message the released NSView on mouse-up.
func TestMouseUpAfterHeldViewDeleted(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		var heard []driver.Event
		eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventMouseDown || e.Kind == driver.EventMouseUp {
				heard = append(heard, e)
			}
		}})
		defer eng.Close()
		window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 300, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s := newSurface(Options{Width: 300, Height: 200}, false)
		s.engine = eng
		s.views = make([]*view, 2)
		s.animator = driver.NewAnimator(func(driver.Event) {})
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		button := s.create(driver.KindView, 1)
		s.views[1] = button
		button.native.Send(selSetFrame, apple.Rect(0, 0, 120, 200))
		button.frame, button.framed = driver.Bounds{Size: driver.Size{Width: 120, Height: 200}}, true
		s.native.Send(selAddSubview, button.native)
		button.setEvents(1 << driver.EventMouseDown)

		on := objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), apple.CGPoint{X: 60, Y: 100}, objc.ID(0))
		if !s.mouseButtonDownAt(driver.MouseButtonLeft, on, driver.Modifiers{}, 1) {
			t.Fatal("mouseButtonDownAt did not report press on mounted view")
		}
		if s.mouseHeld[driver.MouseButtonLeft].v != button {
			t.Fatal("mouseHeld did not record the pressed view")
		}
		s.delete(button, false)
		if !button.deleted || s.mouseHeld[driver.MouseButtonLeft].v != nil {
			t.Fatalf("delete left deleted=%v held=%+v", button.deleted, s.mouseHeld[driver.MouseButtonLeft])
		}
		s.mouseButtonUpAt(driver.MouseButtonLeft, on, driver.Modifiers{}, 1)
		if len(heard) != 2 || heard[0].Kind != driver.EventMouseDown || heard[1].Kind != driver.EventMouseUp || heard[1].ID != button.id {
			t.Fatalf("heard = %+v, want down + fallback up for node %d", heard, button.id)
		}
	})
}

func TestDeferredOverlayPressOutside(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		window := newTestNSWindow()
		defer window.Send(selRelease)
		defer window.Send(sel("close"))
		s := newSurface(Options{Width: 200, Height: 100}, false)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
		}()
		var heard []driver.NodeID
		s.engine = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventPressOutside {
				heard = append(heard, e.ID)
			}
		}})
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		s.env.Lifecycle = driver.LifecycleInactive
		root := s.create(driver.KindView, 1)
		first, second := s.create(driver.KindView, 2), s.create(driver.KindView, 3)
		s.views, s.root = []*view{nil, root, first, second}, 1
		s.native.Send(selAddSubview, root.native)
		for _, v := range []*view{first, second} {
			v.up = root
			v.props = &driver.ViewProps{BeyondWindow: true}
			s.beyondCount++
			root.childHost().Send(selAddSubview, v.native)
		}
		s.syncOverlayPanels()
		if len(overlayMonitors) != 0 {
			t.Fatal("overlays without listeners started monitoring the pointer")
		}
		const outside = 1 << driver.EventPressOutside
		first.setEvents(outside)
		second.setEvents(outside)
		s.syncOverlayPanels()
		s.syncOverlayPanels()
		if len(overlayMonitors) == 0 {
			t.Error("no monitor for a press in another app")
		}
		pressedBeyond(window)
		if len(heard) != 0 {
			t.Fatalf("the surface's own press was reported as outside: %v", heard)
		}
		pressedBeyond(0)
		if len(heard) != 2 || heard[0] != first.id || heard[1] != second.id {
			t.Fatalf("another app's press reached %v, want each waiting overlay once", heard)
		}
		if overlayPanelOf(first) != nil || overlayPanelOf(second) != nil {
			t.Fatal("a press promoted a waiting overlay")
		}
		first.setEvents(0)
		s.syncOverlayPanels()
		heard = nil
		pressedBeyond(0)
		if len(heard) != 1 || heard[0] != second.id {
			t.Fatalf("next press reached %v, want only the remaining listener", heard)
		}
		s.delete(second, false)
		s.syncOverlayPanels()
		if len(overlayMonitors) != 0 {
			t.Fatal("monitor survived the last listener")
		}
		first.setEvents(outside)
		s.syncOverlayPanels()
		s.close()
		if len(overlayMonitors) != 0 {
			t.Fatal("monitor survived the window")
		}
	})
}
