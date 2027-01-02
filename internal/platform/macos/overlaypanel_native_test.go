//go:build darwin && !ios && nsgotest

package macos

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// An anchored overlay taller than the room below its trigger shows past
// the window's bottom in a panel of its own, its rows there take presses,
// and the panel goes when the overlay does, as a press on the row closes
// it.
func TestOverlayShowsPastItsWindow(t *testing.T) {
	onMain(func() { overlayShowsPastItsWindow(t) })
}

func overlayShowsPastItsWindow(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var pressed atomic.Int32
	var open *core.Signal[bool]
	ev := NewView(func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30)}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
					Style: core.Style{Width: core.Pt(120), Height: core.Pt(150), Background: core.RGB(0xeeeeee)},
					Children: []core.Node{
						core.View{TestID: "row", Role: core.RoleButton, Label: "Row", OnPress: func(core.PressEvent) { pressed.Add(1); open.Set(false) },
							Style: core.Style{Position: core.Absolute, Top: core.Pt(100), Width: core.Pt(120), Height: core.Pt(30)}},
					}}
			}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))

	// pump turns the main run loop, handing out the events posted to the
	// app, until cond holds.
	pump := func(cond func() bool) bool {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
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
	if !pump(func() bool { return find("menu") != nil && overlayPanelOf(find("menu")) != nil }) {
		menu := find("menu")
		if menu == nil {
			t.Fatal("the menu did not mount")
		}
		t.Fatalf("the menu shows in its window (props %+v, area %v sent %v)", menu.props, ev.s.overlayArea, ev.s.overlayAreaSent)
	}
	menu, row := find("menu"), find("row")
	p := overlayPanelOf(menu)
	panelID := p.panel.Send(sel("retain"))
	defer panelID.Send(selRelease)
	if got := menu.nativeFrame().Origin; got != (driver.Point{X: 20, Y: 180}) {
		t.Errorf("the menu is at %v, want below its trigger", got)
	}
	// The panel reaches past the window's bottom, AppKit's y going up.
	panel := objc.Send[apple.CGRect](p.panel, selFrame)
	frame := objc.Send[apple.CGRect](window, selFrame)
	if panel.Origin.Y >= frame.Origin.Y {
		t.Errorf("the panel %v does not reach below the window %v", panel, frame)
	}
	if objc.Send[objc.ID](p.panel, sel("parentWindow")) != window {
		t.Error("the panel is no child window of the window")
	}

	// A press on the row, past the window's bottom, goes to it.
	ts := &testSurface{s: ev.s, fixed: true}
	ev.s.testPointer = &apple.CGPoint{}
	at := driver.Point{X: 80, Y: 295}
	if got := ts.hit(at); got != row.native {
		t.Errorf("a press at %v hits %v, want the row %v", at, got, row.native)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ts.Press(at, 0, driver.Modifiers{})
	}()
	if !pump(func() bool {
		select {
		case <-done:
			return pressed.Load() == 1
		default:
			return false
		}
	}) {
		t.Errorf("the row was pressed %d times, want once", pressed.Load())
	}

	// The press closed the menu.
	if !pump(func() bool { return len(overlayPanels) == 0 }) {
		t.Fatal("the panel stayed after its overlay went")
	}
	if p.panel != 0 {
		t.Error("closed overlayPanel kept its panel reference")
	}
	if objc.Send[bool](panelID, sel("isVisible")) {
		t.Error("the panel still shows")
	}
}

// Closing an overlay panel whose focused input made the panel key synchronously
// posts NSWindowDidBecomeKeyNotification for the owner window, which re-enters
// syncOverlayPanels; close must not double-release the NSPanel.
func TestOverlayPanelCloseFocusedInput(t *testing.T) {
	onMain(func() { overlayPanelCloseFocusedInput(t) })
}

func overlayPanelCloseFocusedInput(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var (
		scope    *core.Scope
		open     *core.Signal[bool]
		inputRef core.Ref
	)
	ev := NewView(func(cx *core.Scope) core.Node {
		scope = cx
		open = core.NewSignal(cx, true)
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30)}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
					Style: core.Style{Width: core.Pt(160), Height: core.Pt(150), Background: core.RGB(0xeeeeee)},
					Children: []core.Node{
						core.Input{Ref: &inputRef, AutoFocus: true, TestID: "search",
							Style: core.Style{Width: core.Pt(140), Height: core.Pt(30)}},
					}}
			}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))

	pump := func(cond func() bool) bool {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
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
	if !pump(func() bool { return find("menu") != nil && overlayPanelOf(find("menu")) != nil }) {
		t.Fatal("the overlay panel did not open")
	}
	p := overlayPanelOf(find("menu"))
	// Keep an inner autorelease pool around close without extra retains so a
	// double-release fails on drain.
	inner := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	scope.Post(inputRef.Focus)
	if !pump(func() bool { return p.focused && objc.Send[bool](p.panel, sel("isKeyWindow")) }) {
		// Headless test runners may not activate the app; force the key-panel state directly.
		p.focused = true
		p.panel.Send(sel("makeKeyWindow"))
	}
	// The graph belongs to the view's engine: a write from this thread would not reach the panel.
	scope.Post(func() { open.Set(false) })
	if !pump(func() bool { return len(overlayPanels) == 0 }) {
		inner.Send(sel("drain"))
		t.Fatal("the panel stayed after its overlay closed")
	}
	inner.Send(sel("drain"))
	if p.panel != 0 {
		t.Error("closed overlayPanel kept its panel reference")
	}
	// Closing again must be a no-op.
	p.close()
}

// A step's Command shortcut edits the field of an overlay's panel while the app is in the background, where neither the panel nor its window is key: selecting all and deleting, as nsgotest's Clear does, empties it.
func TestOverlayPanelInputTakesEditShortcuts(t *testing.T) {
	onMain(func() { overlayPanelInputTakesEditShortcuts(t) })
}

func overlayPanelInputTakesEditShortcuts(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var (
		scope    *core.Scope
		inputRef core.Ref
	)
	ev := NewView(func(cx *core.Scope) core.Node {
		scope = cx
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30)}},
			core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
				Style: core.Style{Width: core.Pt(160), Height: core.Pt(150), Background: core.RGB(0xeeeeee)},
				Children: []core.Node{
					core.Input{Ref: &inputRef, DefaultValue: "Beta", TestID: "search",
						Style: core.Style{Width: core.Pt(140), Height: core.Pt(30)}},
				}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))

	pump := func(cond func() bool) bool {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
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
	if !pump(func() bool { return find("menu") != nil && overlayPanelOf(find("menu")) != nil }) {
		t.Fatal("the overlay panel did not open")
	}
	p := overlayPanelOf(find("menu"))
	scope.Post(inputRef.Focus)
	if !pump(func() bool { return p.focused && windowEditingIn(p.panel) }) {
		t.Fatal("the panel's field did not take the focus")
	}
	text := func() string { return apple.GoString(p.panel.Send(sel("firstResponder")).Send(selString)) }
	if got := text(); got != "Beta" {
		t.Fatalf("the field holds %q, want its text", got)
	}

	ts := &testSurface{s: ev.s, fixed: true}
	done := make(chan error, 1)
	go func() {
		err := ts.Key("mod+a")
		if err == nil {
			err = ts.Key("Backspace")
		}
		done <- err
	}()
	var err error
	if !pump(func() bool {
		select {
		case err = <-done:
			return true
		default:
			return false
		}
	}) || err != nil {
		t.Fatalf("the keys were not sent: %v", err)
	}
	if !pump(func() bool { return text() == "" }) {
		t.Errorf("the field holds %q after selecting all and deleting, want nothing", text())
	}
}

// An anchored overlay with a menu backdrop material in an overlay panel uses
// NSVisualEffectMaterialMenu blending behind the panel, clipped by a rounded
// mask, and leaves its translucent tint to the tint view instead of painting
// its own layer behind the material.
func TestOverlayPanelUsesBehindWindowMenuMaterial(t *testing.T) {
	onMain(func() { overlayPanelUsesBehindWindowMenuMaterial(t) })
}

func overlayPanelUsesBehindWindowMenuMaterial(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var (
		scope *core.Scope
		open  *core.Signal[bool]
	)
	ev := NewView(func(cx *core.Scope) core.Node {
		scope = cx
		open = core.NewSignal(cx, true)
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30)}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
					Style: core.Style{
						Width:            core.Pt(160),
						Height:           core.Pt(120),
						CornerRadius:     10,
						BorderWidth:      1,
						BorderColor:      core.RGBA(0x000000, 0.16),
						Background:       core.RGBA(0xffffff, 0.45),
						BackdropFilters:  []core.Filter{core.Blur(24)},
						BackdropMaterial: core.BackdropRegular,
					}}
			}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))

	pump := func(cond func() bool) bool {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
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
	if !pump(func() bool { return find("menu") != nil && overlayPanelOf(find("menu")) != nil }) {
		t.Fatal("the overlay panel did not open")
	}
	menu := find("menu")
	if menu.backdrop == 0 || !objc.Send[bool](menu.backdrop, sel("isKindOfClass:"), classMaterial) {
		t.Fatalf("overlay backdrop = %v, want NSVisualEffectView", menu.backdrop)
	}
	if got := objc.Send[int](menu.backdrop, sel("material")); got != 5 {
		t.Errorf("overlay material = %d, want NSVisualEffectMaterialMenu (5)", got)
	}
	if got := objc.Send[int](menu.backdrop, sel("blendingMode")); got != blendingBehindWindow {
		t.Errorf("overlay blendingMode = %d, want behindWindow (%d)", got, blendingBehindWindow)
	}
	if got := objc.Send[int](menu.backdrop, sel("state")); got != effectStateActive {
		t.Errorf("overlay state = %d, want active (%d)", got, effectStateActive)
	}
	mask := menu.backdrop.Send(sel("maskImage"))
	if mask == 0 || objc.Send[apple.CGSize](mask, sel("size")).Width != 21 {
		t.Errorf("overlay maskImage = %v, want 21pt rounded mask for radius 10", mask)
	}
	if menu.native.Send(selLayer).Send(sel("backgroundColor")) != 0 {
		t.Error("overlay native layer painted a translucent background behind its behind-window material")
	}
	if menu.tint == 0 || menu.tint.Send(selLayer).Send(sel("backgroundColor")) == 0 {
		t.Error("overlay tint view did not paint the background above the material")
	}
	// The graph belongs to the view's engine: a write from this thread would not reach the panel.
	scope.Post(func() { open.Set(false) })
	if !pump(func() bool { return len(overlayPanels) == 0 }) {
		t.Fatal("the panel stayed after its overlay closed")
	}
}

// Opening an anchored overlay panel without AutoFocus must not spontaneously
// focus the first focusable child or emit EventFocus, while explicit focus,
// key-view navigation, and AutoFocus inputs inside the panel continue to work.
func TestOverlayPanelDoesNotAutoFocus(t *testing.T) {
	onMain(func() { overlayPanelDoesNotAutoFocus(t) })
}

func overlayPanelDoesNotAutoFocus(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var (
		scope             *core.Scope
		openPlain         *core.Signal[bool]
		openAutoFocus     *core.Signal[bool]
		rowRef, row2Ref   core.Ref
		plainInputRef     core.Ref
		autoRowFocused    atomic.Int32
		autoInputFocused  atomic.Int32
		rowFocused        atomic.Int32
		row2Focused       atomic.Int32
		plainInputFocused atomic.Int32
	)
	ev := NewView(func(cx *core.Scope) core.Node {
		scope = cx
		openPlain = core.NewSignal(cx, false)
		openAutoFocus = core.NewSignal(cx, false)
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{Ref: &trigger, TestID: "trigger", Role: core.RoleButton,
				OnPress: func(core.PressEvent) { openPlain.Set(true) },
				Style:   core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150), Width: core.Pt(80), Height: core.Pt(30)}},
			core.Show{When: openPlain.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "plain-menu",
					Style: core.Style{Width: core.Pt(160), Height: core.Pt(150), Background: core.RGB(0xeeeeee)},
					Children: []core.Node{
						core.View{Ref: &rowRef, TestID: "row", Role: core.RoleButton, Label: "First",
							OnPress: func(core.PressEvent) {},
							OnFocus: func() { rowFocused.Add(1) },
							Style:   core.Style{Width: core.Pt(140), Height: core.Pt(30)}},
						core.View{Ref: &row2Ref, TestID: "row2", Role: core.RoleButton, Label: "Second",
							OnPress: func(core.PressEvent) {},
							OnFocus: func() { row2Focused.Add(1) },
							Style:   core.Style{Width: core.Pt(140), Height: core.Pt(30)}},
						core.Input{Ref: &plainInputRef, TestID: "plain-input",
							OnFocus: func() { plainInputFocused.Add(1) },
							Style:   core.Style{Width: core.Pt(140), Height: core.Pt(30)}},
					}}
			}},
			core.Show{When: openAutoFocus.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "auto-menu",
					Style: core.Style{Width: core.Pt(160), Height: core.Pt(150), Background: core.RGB(0xeeeeee)},
					Children: []core.Node{
						core.View{TestID: "auto-row", Role: core.RoleButton, Label: "Action",
							OnPress: func(core.PressEvent) {},
							OnFocus: func() { autoRowFocused.Add(1) },
							Style:   core.Style{Width: core.Pt(140), Height: core.Pt(30)}},
						core.Input{AutoFocus: true, TestID: "auto-input",
							OnFocus: func() { autoInputFocused.Add(1) },
							Style:   core.Style{Width: core.Pt(140), Height: core.Pt(30)}},
					}}
			}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))

	pump := func(cond func() bool) bool {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
		}
		return cond()
	}
	drain := func(d time.Duration) {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(d); time.Now().Before(deadline); {
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
		}
	}
	find := func(id string) *view {
		for _, v := range ev.s.views {
			if v != nil && v.viewProps().TestID == id {
				return v
			}
		}
		return nil
	}

	if !pump(func() bool {
		if !ev.s.overlayAreaSent {
			return false
		}
		tr := find("trigger")
		if tr == nil {
			return false
		}
		f := tr.nativeFrame()
		return f.Size.Width > 0 && f.Size.Height > 0
	}) {
		t.Fatal("overlay area or trigger frame was not ready")
	}

	// Open the plain overlay by clicking the trigger through NSWindow directly
	// so the test does not depend on WindowServer translating posted mouse
	// events (which shifts coordinates on headless runners without a window
	// session, #2771). The overlay opens on mouseUp when clicking() is false.
	trigger := find("trigger")
	tb := objc.Send[apple.CGRect](trigger.native, selBounds)
	winPt := objc.Send[apple.CGPoint](trigger.native, sel("convertPoint:toView:"),
		apple.CGPoint{X: tb.Origin.X + tb.Size.Width/2, Y: tb.Origin.Y + tb.Size.Height/2}, objc.ID(0))
	if got := ev.s.hitTestAt(winPt, false); got != trigger.native {
		t.Fatalf("trigger hitTest at %v = %#x, want trigger %#x", winPt, got, trigger.native)
	}
	winNum := objc.Send[int](window, sel("windowNumber"))
	nsEvent := objc.ID(apple.Class("NSEvent"))
	makeMouse := func(kind uint) objc.ID {
		e := nsEvent.Send(
			sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
			kind, winPt, uint(0), uptime(), winNum, objc.ID(0), 1, 1, float32(1))
		rememberTestInput(e)
		return e
	}
	if down := ev.s.filter(makeMouse(evLeftDown)); down != 0 {
		window.Send(sel("sendEvent:"), down)
	}
	if up := ev.s.filter(makeMouse(evLeftUp)); up != 0 {
		window.Send(sel("sendEvent:"), up)
	}
	if !pump(func() bool {
		return find("plain-menu") != nil && overlayPanelOf(find("plain-menu")) != nil
	}) {
		menu := find("plain-menu")
		t.Fatalf("plain overlay panel did not open on trigger press (menu=%v, panel=%v, overlayAreaSent=%v)",
			menu != nil, menu != nil && overlayPanelOf(menu) != nil, ev.s.overlayAreaSent)
	}
	drain(50 * time.Millisecond)

	p := overlayPanelOf(find("plain-menu"))
	if got := p.panel.Send(sel("firstResponder")); got != p.panel {
		t.Errorf("plain overlay panel firstResponder = %#x, want panel %#x (no spontaneous focus)", got, p.panel)
	}
	if p.focused {
		t.Error("plain overlay panel marked focused without any focus request")
	}
	if rowFocused.Load() != 0 || row2Focused.Load() != 0 || plainInputFocused.Load() != 0 {
		t.Errorf("spontaneous EventFocus on open: row=%d row2=%d input=%d, want all 0",
			rowFocused.Load(), row2Focused.Load(), plainInputFocused.Load())
	}

	// Re-ordering the panel while unfocused must also not auto-focus a child.
	p.panel.Send(sel("orderFront:"), objc.ID(0))
	drain(30 * time.Millisecond)
	if got := p.panel.Send(sel("firstResponder")); got != p.panel {
		t.Errorf("after orderFront: panel firstResponder = %#x, want panel %#x", got, p.panel)
	}
	if rowFocused.Load() != 0 || row2Focused.Load() != 0 || plainInputFocused.Load() != 0 {
		t.Errorf("spontaneous EventFocus after re-order: row=%d row2=%d input=%d, want all 0",
			rowFocused.Load(), row2Focused.Load(), plainInputFocused.Load())
	}

	// Intentional programmatic focus and key-view navigation inside the panel must still work.
	scope.Post(rowRef.Focus)
	if !pump(func() bool { return rowFocused.Load() == 1 }) {
		t.Fatalf("explicit Ref.Focus on row in overlay panel did not emit EventFocus (firstResponder=%#x)", p.panel.Send(sel("firstResponder")))
	}
	if got, want := p.panel.Send(sel("firstResponder")), find("row").native; got != want {
		t.Errorf("after Ref.Focus(row), panel firstResponder = %#x, want row %#x", got, want)
	}
	if !p.focused {
		t.Error("after Ref.Focus(row), panel.focused = false, want true")
	}

	p.panel.Send(sel("recalculateKeyViewLoop"))
	p.panel.Send(sel("selectNextKeyView:"), find("row").native)
	if !pump(func() bool { return row2Focused.Load() == 1 }) {
		t.Errorf("selectNextKeyView: in overlay panel did not focus row2 (firstResponder=%#x)", p.panel.Send(sel("firstResponder")))
	}

	scope.Post(plainInputRef.Focus)
	if !pump(func() bool { return plainInputFocused.Load() == 1 }) {
		t.Errorf("explicit Ref.Focus on input in overlay panel did not emit EventFocus (firstResponder=%#x)", p.panel.Send(sel("firstResponder")))
	}

	scope.Post(func() { openPlain.Set(false) })
	if !pump(func() bool { return len(overlayPanels) == 0 }) {
		t.Fatal("plain overlay panel did not close")
	}

	// Opening an overlay with an AutoFocus input must focus that input and not the pressable sibling before it.
	scope.Post(func() { openAutoFocus.Set(true) })
	if !pump(func() bool {
		return find("auto-menu") != nil && overlayPanelOf(find("auto-menu")) != nil && autoInputFocused.Load() == 1
	}) {
		t.Fatalf("AutoFocus input in overlay panel did not receive EventFocus (autoInput=%d, autoRow=%d)",
			autoInputFocused.Load(), autoRowFocused.Load())
	}
	drain(50 * time.Millisecond)
	if autoRowFocused.Load() != 0 {
		t.Errorf("pressable sibling before AutoFocus input received EventFocus %d times, want 0", autoRowFocused.Load())
	}
	ap := overlayPanelOf(find("auto-menu"))
	if !ap.focused {
		t.Error("AutoFocus overlay panel.focused = false, want true")
	}

	scope.Post(func() { openAutoFocus.Set(false) })
	if !pump(func() bool { return len(overlayPanels) == 0 }) {
		t.Fatal("AutoFocus overlay panel did not close")
	}
}

// An overlay anchored near the top of a window right below the menu bar whose
// shadow margin extends into the menu bar and whose origin is fractional must
// not be clamped by AppKit or drift out of alignment with its owner window,
// so pressing a compact button inside it succeeds.
func TestOverlayPanelTopNearMenuBarPress(t *testing.T) {
	onMain(func() { overlayPanelTopNearMenuBarPress(t) })
}

func overlayPanelTopNearMenuBarPress(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	screens := screenFrames("visibleFrame")
	if len(screens) == 0 {
		t.Skip("no native display")
	}
	visible := screens[0]
	const winW, winH = 320.0, 220.0
	winY := visible.Origin.Y + visible.Size.Height - winH
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(visible.Origin.X+100, winY, winW, winH), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var pressed atomic.Int32
	var open *core.Signal[bool]
	ev := NewView(func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pt(winW), Height: core.Pt(winH)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(40.5), Top: core.Pt(10.5),
				Width: core.Pt(80), Height: core.Pt(24)}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
					Style: core.Style{
						Width:        core.Pt(160),
						Height:       core.Pt(260),
						Background:   core.RGB(0xeeeeee),
						ShadowRadius: 40,
						ShadowOffset: core.Point{Y: 16},
						ShadowColor:  core.RGBA(0x000000, 0.16),
					},
					Children: []core.Node{
						core.View{TestID: "row", Role: core.RoleButton, Label: "Row", OnPress: func(core.PressEvent) { pressed.Add(1); open.Set(false) },
							Style: core.Style{Position: core.Absolute, Left: core.Pt(8), Top: core.Pt(10), Width: core.Pt(140), Height: core.Pt(24)}},
					}}
			}},
		}}
	}, Options{Width: winW, Height: winH})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))

	pump := func(cond func() bool) bool {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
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
	if !pump(func() bool { return find("menu") != nil && overlayPanelOf(find("menu")) != nil }) {
		t.Fatal("the overlay panel did not open")
	}
	menu, row := find("menu"), find("row")
	p := overlayPanelOf(menu)
	panel := objc.Send[apple.CGRect](p.panel, selFrame)
	if top, visTop := panel.Origin.Y+panel.Size.Height, visible.Origin.Y+visible.Size.Height; top <= visTop {
		t.Errorf("overlay panel top %g was clamped to visibleFrame top %g (panel=%v)", top, visTop, panel)
	}
	ts := &testSurface{s: ev.s, fixed: true}
	ev.s.testPointer = &apple.CGPoint{}
	mf := menu.nativeFrame()
	rf := row.nativeFrame()
	at := driver.Point{
		X: mf.Origin.X + rf.Origin.X + rf.Size.Width/2,
		Y: mf.Origin.Y + rf.Origin.Y + rf.Size.Height/2,
	}
	if got := ts.hit(at); got != row.native {
		t.Errorf("a press at %v hits %v, want the row %v (panel=%v)", at, got, row.native, objc.Send[apple.CGRect](p.panel, selFrame))
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ts.Press(at, 0, driver.Modifiers{})
	}()
	if !pump(func() bool {
		select {
		case <-done:
			return pressed.Load() == 1
		default:
			return false
		}
	}) {
		t.Errorf("the row was pressed %d times, want once", pressed.Load())
	}
	if !pump(func() bool { return len(overlayPanels) == 0 }) {
		t.Fatal("the panel stayed after its overlay closed")
	}
}

// Closing an overlay panel whose focused input made the panel key returns key
// status to the owner window (which has autorecalculatesKeyViewLoop enabled)
// without spontaneously focusing an off-screen NSTextField near the top of an
// enclosing Scroll view or jumping its scroll offset back to the top. Explicit
// focus on that top text field still reveals it into view.
func TestOverlayPanelCloseDoesNotFocusTopInputOrScrollToTop(t *testing.T) {
	onMain(func() { overlayPanelCloseDoesNotFocusTopInputOrScrollToTop(t) })
}

func overlayPanelCloseDoesNotFocusTopInputOrScrollToTop(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 320, 220), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	window.Send(sel("setAutorecalculatesKeyViewLoop:"), true)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var (
		scope           *core.Scope
		open            *core.Signal[bool]
		scrollRef       core.Ref
		topFieldRef     core.Ref
		triggerRef      core.Ref
		topFieldFocused atomic.Int32
		panelFocused    atomic.Int32
	)
	ev := NewView(func(cx *core.Scope) core.Node {
		scope = cx
		open = core.NewSignal(cx, false)
		return core.Scroll{
			Ref: &scrollRef, TestID: "scroll",
			Style: core.Style{Width: core.Pt(320), Height: core.Pt(220)},
			Children: []core.Node{
				core.Input{
					Ref: &topFieldRef, TestID: "top-field", DefaultValue: "Top",
					OnFocus: func() { topFieldFocused.Add(1) },
					Style:   core.Style{Width: core.Pt(260), Height: core.Pt(30), Margin: core.Edges{Top: 10, Left: 20}},
				},
				core.View{Style: core.Style{Height: core.Pt(460)}},
				core.View{
					Ref: &triggerRef, TestID: "trigger", Role: core.RoleButton,
					OnPress: func(core.PressEvent) { open.Set(true) },
					Style:   core.Style{Width: core.Pt(100), Height: core.Pt(30), Margin: core.Edges{Left: 20}},
				},
				core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
					return core.Overlay{
						Anchor: &triggerRef, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "dropdown",
						Style: core.Style{Width: core.Pt(180), Height: core.Pt(160), Background: core.RGB(0xeeeeee)},
						Children: []core.Node{
							core.Input{
								AutoFocus: true, TestID: "panel-search",
								OnFocus: func() { panelFocused.Add(1) },
								Style:   core.Style{Width: core.Pt(160), Height: core.Pt(30)},
							},
						},
					}
				}},
				core.View{Style: core.Style{Height: core.Pt(400)}},
			},
		}
	}, Options{Width: 320, Height: 220})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))

	pump := func(cond func() bool) bool {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
		}
		return cond()
	}
	drain := func(d time.Duration) {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(d); time.Now().Before(deadline); {
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
		}
	}
	find := func(id string) *view {
		for _, v := range ev.s.views {
			if v != nil && v.viewProps().TestID == id {
				return v
			}
		}
		return nil
	}

	if !pump(func() bool { return find("scroll") != nil && find("top-field") != nil }) {
		t.Fatal("scroll or top-field did not mount")
	}
	window.Send(sel("recalculateKeyViewLoop"))
	window.Send(sel("setInitialFirstResponder:"), find("top-field").input.field)

	// Scroll down so top-field is off-screen above the viewport and trigger enters sight.
	scope.Post(func() { scrollRef.ScrollTo(core.Point{Y: 380}, false) })
	if !pump(func() bool { return find("scroll").pos() >= 379 && find("trigger") != nil }) {
		t.Fatalf("scroll did not move to 380 or trigger did not mount (at %v, trigger=%v)", find("scroll").pos(), find("trigger") != nil)
	}
	// Ensure no spontaneous focus happened on window show.
	if topFieldFocused.Load() != 0 {
		t.Fatalf("top-field spontaneously focused %d times before opening overlay", topFieldFocused.Load())
	}

	// Open the dropdown overlay panel and focus its search input.
	scope.Post(func() { open.Set(true) })
	if !pump(func() bool {
		return find("dropdown") != nil && overlayPanelOf(find("dropdown")) != nil && panelFocused.Load() >= 1
	}) {
		t.Fatalf("dropdown panel did not open/focus (panelFocused=%d)", panelFocused.Load())
	}
	p := overlayPanelOf(find("dropdown"))
	if !objc.Send[bool](p.panel, sel("isKeyWindow")) {
		p.focused = true
		p.panel.Send(sel("makeKeyWindow"))
	}
	// Owner window has no first responder while panel is key.
	window.Send(selMakeFirstResponer, objc.ID(0))

	// Close the overlay panel and restore focus to the trigger.
	scope.Post(func() {
		open.Set(false)
		triggerRef.Focus()
	})
	if !pump(func() bool { return len(overlayPanels) == 0 }) {
		t.Fatal("dropdown overlay panel did not close")
	}
	drain(100 * time.Millisecond)

	if topFieldFocused.Load() != 0 {
		t.Errorf("closing overlay panel spontaneously focused top-field %d times, want 0", topFieldFocused.Load())
	}
	sc := find("scroll")
	if sc.sc.phase.kind == easing {
		t.Errorf("closing overlay panel started unexpected scroll animation to %v", sc.sc.phase.to)
	}
	if got := sc.pos(); got < 375 || got > 385 {
		t.Errorf("closing overlay panel jumped scroll offset to %v, want ~380", got)
	}

	// Explicit focus on top-field must still work and reveal it back into view.
	scope.Post(topFieldRef.Focus)
	if !pump(func() bool { return topFieldFocused.Load() == 1 }) {
		t.Fatal("explicit Focus on top-field did not focus it")
	}
	if !pump(func() bool { return sc.pos() < 50 || (sc.sc.phase.kind == easing && sc.sc.phase.to < 50) }) {
		t.Errorf("explicit Focus on top-field did not reveal it (pos=%v, phase=%+v)", sc.pos(), sc.sc.phase)
	}
}

// A test's capture shows the overlays that have a panel of their own, as the user sees them over the window.
func TestScreenshotShowsOverlayPanels(t *testing.T) {
	onMain(func() { screenshotShowsOverlayPanels(t) })
}

func screenshotShowsOverlayPanels(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()
	ev := NewView(func(cx *core.Scope) core.Node {
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200), Background: core.RGB(0x0000ff)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(20), Width: core.Pt(80), Height: core.Pt(30)}},
			core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
				Style: core.Style{Width: core.Pt(160), Height: core.Pt(80), Background: core.RGB(0xff0000)}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))

	app, mode := nsApp(), apple.NSString("kCFRunLoopDefaultMode")
	at := func(img image.Image, x, y int) (r, b uint32) {
		scale := img.Bounds().Dx() / 300
		r, _, b, _ = img.At(x*scale, y*scale).RGBA()
		return r >> 8, b >> 8
	}
	opened := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.02)
		if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
			app.Send(sel("sendEvent:"), e)
		}
		if len(overlayPanels) == 0 {
			continue
		}
		opened = true
		data, _ := ev.s.compositedAttempt(objc.Send[apple.CGRect](ev.s.native, selBounds))
		if data == nil {
			continue
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		menuR, menuB := at(img, 100, 90)
		winR, winB := at(img, 280, 180)
		if menuR > 200 && menuB < 60 && winB > 200 && winR < 60 {
			return
		}
	}
	if !opened {
		t.Skip("the overlay panel did not open: the test app is not active")
	}
	if cgWindowListCreateImageFromArray == nil {
		t.Skip("this macOS has no CGWindowListCreateImageFromArray")
	}
	t.Fatal("the capture does not show the overlay's panel over the window")
}

// A hover over an exposed part of a background window must not bring
// that window in front of a dialog, even if the popup takes presses.
func TestOverlayPanelKeepsOwnerBehindDialog(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		owner, dialog := newTestNSWindow(), newTestNSWindow()
		defer func() {
			for _, w := range []objc.ID{dialog, owner} {
				w.Send(sel("close"))
				w.Send(selRelease)
			}
		}()
		const (
			tooltip = "tooltip"
			card    = "hover card"
		)
		var scope *core.Scope
		var show *core.Signal[string]
		ev := NewView(func(cx *core.Scope) core.Node {
			scope = cx
			show = core.NewSignal(cx, "")
			trigger := core.Text{Content: "Details"}
			content := []core.Node{core.Text{Content: "More information"}}
			return core.View{Children: []core.Node{
				base.Tooltip{Open: func() bool { return show.Get() == tooltip }, Trigger: trigger, Children: content},
				base.HoverCard{Open: func() bool { return show.Get() == card }, Trigger: trigger, Children: content},
			}}
		}, Options{Width: 200, Height: 100})
		defer ev.Close()
		owner.Send(sel("setContentView:"), objc.ID(ev.Handle()))
		owner.Send(sel("center"))
		owner.Send(sel("orderFrontRegardless"))
		if !pumpAppUntil(func() bool { return ev.s.rootView() != nil }, 3*time.Second) {
			t.Fatal("owner did not mount")
		}
		frame := objc.Send[apple.CGRect](owner, selFrame)
		dialog.Send(sel("setFrameOrigin:"), apple.CGPoint{X: frame.Origin.X + 100, Y: frame.Origin.Y})
		app := nsApp()
		policy := objc.Send[int](app, sel("activationPolicy"))
		app.Send(sel("setActivationPolicy:"), policyRegular)
		defer app.Send(sel("setActivationPolicy:"), policy)
		app.Send(sel("activateIgnoringOtherApps:"), true)
		dialog.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
		if !pumpAppUntil(func() bool {
			return objc.Send[bool](app, sel("isActive")) && objc.Send[bool](dialog, sel("isKeyWindow"))
		}, 2*time.Second) {
			t.Skip("a live session is needed to make the dialog key")
		}
		checkDialog := func(phase string) {
			t.Helper()
			if !objc.Send[bool](dialog, sel("isKeyWindow")) {
				t.Fatalf("%s: dialog lost keyboard focus", phase)
			}
			if objc.Send[int](dialog, sel("orderedIndex")) >= objc.Send[int](owner, sel("orderedIndex")) {
				t.Fatalf("%s: the owner is in front of the dialog", phase)
			}
		}
		checkDialog("before opening a popup")
		visible := func() bool {
			for _, p := range overlayPanels {
				if p.s == ev.s && objc.Send[bool](p.panel, sel("isVisible")) {
					return true
				}
			}
			return false
		}
		for _, popup := range []string{tooltip, card} {
			scope.Post(func() { show.Set(popup) })
			if !pumpAppUntil(visible, 3*time.Second) {
				t.Fatalf("%s did not appear", popup)
			}
			checkDialog("showing the " + popup)
			scope.Post(func() { show.Set("") })
			if !pumpAppUntil(func() bool { return !visible() }, 3*time.Second) {
				t.Fatalf("%s did not close", popup)
			}
			checkDialog("after closing the " + popup)
		}
	})
}

// TestTooltipOverlayPanelHiddenFromAccessibility checks that an overlay panel
// whose overlay hides its elements from assistive technology (as a tooltip
// does when keyboard focus moves to its trigger) is not exposed to VoiceOver
// as an empty AXSystemDialog window, while the trigger keeps its name and help
// text and non-hidden overlay panels remain accessible (#7845).
func TestTooltipOverlayPanelHiddenFromAccessibility(t *testing.T) {
	// Native accessibility and NSApplication activation policy are process-wide,
	// so inspect the accessibility tree in a clean subprocess.
	if os.Getenv("NSGO_TEST_TOOLTIP_ACCESS_PROCESS") != t.Name() {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=30s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_TOOLTIP_ACCESS_PROCESS="+t.Name())
		if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("\nPASS\n")) {
			t.Fatalf("tooltip overlay panel accessibility test did not pass (%v):\n%s", err, out)
		}
		return
	}
	onMain(func() { tooltipOverlayPanelHiddenFromAccessibility(t) })
}

func tooltipOverlayPanelHiddenFromAccessibility(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 480, 360), uint(styleTitled|styleClosable), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	window.Send(sel("setAutorecalculatesKeyViewLoop:"), true)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var (
		scope       *core.Scope
		firstRef    core.Ref
		showOverlay *core.Signal[bool]
		hideOverlay *core.Signal[bool]
		secondFocus atomic.Int32
	)
	ev := NewView(func(cx *core.Scope) core.Node {
		scope = cx
		showOverlay = core.NewSignal(cx, false)
		hideOverlay = core.NewSignal(cx, true)
		var anchor core.Ref
		return core.VStack(core.Style{Width: core.Pt(480), Height: core.Pt(360), Padding: core.All(40), Gap: 12},
			core.View{Ref: &firstRef, TestID: "first", Role: core.RoleButton, Label: "First", OnPress: func(core.PressEvent) {},
				Style:    core.Style{Width: core.Pt(100), Height: core.Pt(30)},
				Children: []core.Node{core.Text{Content: "First"}}},
			core.View{Ref: &anchor, TestID: "second", Role: core.RoleButton, Label: "Second",
				Tooltip: core.Text{Content: "Tip"}, OnPress: func(core.PressEvent) {},
				OnFocus:  func() { secondFocus.Add(1) },
				Style:    core.Style{Width: core.Pt(100), Height: core.Pt(30)},
				Children: []core.Node{core.Text{Content: "2"}}},
			core.Show{When: showOverlay.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{
					Anchor: &anchor, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "toggle-overlay",
					AccessibilityElementsHidden: hideOverlay.Get,
					Style:                       core.Style{Width: core.Pt(140), Height: core.Pt(60), Background: core.RGB(0xeeeeee)},
					Children: []core.Node{
						core.View{TestID: "inside", Role: core.RoleButton, Label: "Inside", OnPress: func(core.PressEvent) {},
							Style: core.Style{Width: core.Pt(120), Height: core.Pt(30)}},
					},
				}
			}},
		)
	}, Options{Width: 480, Height: 360})
	defer ev.Close()
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))
	window.Send(sel("makeKeyWindow"))

	find := func(id string) *view {
		for _, v := range ev.s.views {
			if v != nil && v.viewProps().TestID == id {
				return v
			}
		}
		return nil
	}
	if !pumpAppUntil(func() bool {
		return ev.s.overlayAreaSent && find("first") != nil && find("second") != nil
	}, 3*time.Second) {
		t.Fatal("views or overlay area did not mount")
	}

	// Move keyboard focus from First to Second via Tab so the tooltip shows.
	scope.Post(firstRef.Focus)
	if !pumpAppUntil(func() bool {
		return window.Send(sel("firstResponder")) == find("first").native
	}, 3*time.Second) {
		t.Fatal("first button did not receive focus")
	}
	ts := &testSurface{s: ev.s, fixed: true}
	tabDone := make(chan error, 1)
	go func() { tabDone <- ts.Key("Tab") }()
	var tabErr error
	if !pumpAppUntil(func() bool {
		select {
		case tabErr = <-tabDone:
			return true
		default:
			return false
		}
	}, 3*time.Second) || tabErr != nil {
		t.Fatalf("Tab key failed: %v", tabErr)
	}
	if !pumpAppUntil(func() bool {
		if secondFocus.Load() == 0 {
			return false
		}
		for _, p := range overlayPanels {
			if p.s == ev.s && objc.Send[bool](p.panel, sel("isVisible")) {
				return true
			}
		}
		return false
	}, 3*time.Second) {
		t.Fatalf("tooltip overlay panel did not open on keyboard focus (secondFocus=%d, panels=%d)", secondFocus.Load(), len(overlayPanels))
	}

	var tipPanel *overlayPanel
	for _, p := range overlayPanels {
		if p.s == ev.s {
			tipPanel = p
			break
		}
	}
	if tipPanel == nil {
		t.Fatal("no overlayPanel found for tooltip")
	}

	listContains := func(list objc.ID, target objc.ID) bool {
		for i := range objc.Send[int](list, sel("count")) {
			if list.Send(sel("objectAtIndex:"), i) == target {
				return true
			}
		}
		return false
	}
	app := nsApp()
	if objc.Send[bool](tipPanel.panel, sel("isAccessibilityElement")) {
		t.Error("tooltip overlay panel isAccessibilityElement = true, want false")
	}
	if !objc.Send[bool](tipPanel.panel, sel("accessibilityIsIgnored")) {
		t.Error("tooltip overlay panel accessibilityIsIgnored = false, want true")
	}
	if n := objc.Send[int](tipPanel.panel.Send(selAccessibilityChildren), sel("count")); n != 0 {
		t.Errorf("tooltip overlay panel accessibilityChildren count = %d, want 0", n)
	}
	if n := objc.Send[int](tipPanel.panel.Send(selAccessibilityChildrenInNavigationOrder), sel("count")); n != 0 {
		t.Errorf("tooltip overlay panel accessibilityChildrenInNavigationOrder count = %d, want 0", n)
	}
	if n := objc.Send[int](tipPanel.panel.Send(selAccessibilityAttributeValue, apple.NSString(axAttrChildren)), sel("count")); n != 0 {
		t.Errorf("tooltip overlay panel AXChildren count = %d, want 0", n)
	}
	if n := objc.Send[int](tipPanel.panel.Send(selAccessibilityAttributeValue, apple.NSString(axAttrChildrenInNavigationOrder)), sel("count")); n != 0 {
		t.Errorf("tooltip overlay panel AXChildrenInNavigationOrder count = %d, want 0", n)
	}
	if listContains(app.Send(sel("accessibilityWindows")), tipPanel.panel) {
		t.Error("tooltip overlay panel appears in NSApplication accessibilityWindows")
	}
	if listContains(app.Send(sel("accessibilityChildren")), tipPanel.panel) {
		t.Error("tooltip overlay panel appears in NSApplication accessibilityChildren")
	}
	panelFrame := objc.Send[apple.CGRect](tipPanel.panel, selFrame)
	panelCenter := apple.CGPoint{X: panelFrame.Origin.X + panelFrame.Size.Width/2, Y: panelFrame.Origin.Y + panelFrame.Size.Height/2}
	if hit := objc.Send[objc.ID](tipPanel.panel, sel("accessibilityHitTest:"), panelCenter); hit != 0 {
		t.Errorf("tooltip overlay panel accessibilityHitTest: = %#x, want 0", hit)
	}

	// The target view retains its role, name, and tooltip help text.
	second := find("second")
	if got := apple.GoString(second.native.Send(sel("accessibilityRole"))); got != "AXButton" {
		t.Errorf("second accessibilityRole = %q, want AXButton", got)
	}
	if got := apple.GoString(second.native.Send(sel("accessibilityLabel"))); got != "Second" {
		t.Errorf("second accessibilityLabel = %q, want Second", got)
	}
	if got := apple.GoString(second.native.Send(sel("accessibilityHelp"))); got != "Tip" {
		t.Errorf("second accessibilityHelp = %q, want Tip", got)
	}

	// Dismiss the tooltip by moving focus back to First.
	scope.Post(firstRef.Focus)
	if !pumpAppUntil(func() bool { return len(overlayPanels) == 0 }, 3*time.Second) {
		t.Fatal("tooltip overlay panel did not close when focus left Second")
	}

	// An overlay whose AccessibilityElementsHidden toggles dynamically hides
	// its panel (without leaking child controls into NSApplication) while true
	// and exposes its panel and children again once false.
	scope.Post(func() { showOverlay.Set(true) })
	if !pumpAppUntil(func() bool {
		return find("toggle-overlay") != nil && overlayPanelOf(find("toggle-overlay")) != nil
	}, 3*time.Second) {
		t.Fatal("toggle-overlay panel did not open")
	}
	op := overlayPanelOf(find("toggle-overlay"))
	inside := find("inside")
	if objc.Send[bool](op.panel, sel("isAccessibilityElement")) {
		t.Error("hidden overlay panel isAccessibilityElement = true, want false")
	}
	if listContains(app.Send(sel("accessibilityWindows")), op.panel) || listContains(app.Send(sel("accessibilityWindows")), inside.native) {
		t.Error("hidden overlay panel or its child leaked into NSApplication accessibilityWindows")
	}
	if listContains(app.Send(sel("accessibilityChildren")), op.panel) || listContains(app.Send(sel("accessibilityChildren")), inside.native) {
		t.Error("hidden overlay panel or its child leaked into NSApplication accessibilityChildren")
	}

	scope.Post(func() { hideOverlay.Set(false) })
	if !pumpAppUntil(func() bool {
		return !find("toggle-overlay").viewProps().ElementsHidden
	}, 3*time.Second) {
		t.Fatal("toggle-overlay did not clear ElementsHidden")
	}
	if !objc.Send[bool](op.panel, sel("isAccessibilityElement")) {
		t.Error("visible overlay panel isAccessibilityElement = false, want true")
	}
	if objc.Send[bool](op.panel, sel("accessibilityIsIgnored")) {
		t.Error("visible overlay panel accessibilityIsIgnored = true, want false")
	}
	if !listContains(app.Send(sel("accessibilityWindows")), op.panel) {
		t.Error("visible overlay panel missing from NSApplication accessibilityWindows")
	}
	if findAX(op.panel, axIs("AXButton", "Inside")) == 0 {
		t.Error("visible overlay panel does not expose its child button")
	}

	scope.Post(func() { showOverlay.Set(false) })
	if !pumpAppUntil(func() bool { return len(overlayPanels) == 0 }, 3*time.Second) {
		t.Fatal("toggle-overlay panel did not close")
	}
}
