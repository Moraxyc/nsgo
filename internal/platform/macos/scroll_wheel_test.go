//go:build darwin && !ios

package macos

import (
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

// TestPhaselessMouseWheelMovesDirectly verifies that phaseless mouse-wheel
// events in a macOS scroll view — both discrete line turns and precise
// pixel-delta streams — move the offset directly without artificial easing,
// matching AppKit's native scroll feel, and settle once idle.
func TestPhaselessMouseWheelMovesDirectly(t *testing.T) {
	onMain(func() {
		loadAppKit()
		loadTestScrollCG()
		window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(40, 40, 100, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.stopTicking()
			invalidate(&s.link)
			window.Send(sel("close"))
			window.Send(selRelease)
			s.native.Send(selRelease)
		}()
		defer func() { s.closed = true }() // what the moves put off stays undone
		v := s.create(driver.KindScroll, 1)
		defer v.native.Send(selRelease)
		defer delete(views, v.native)
		s.native.Send(selAddSubview, v.native)
		s.views = []*view{nil, v}
		s.wheels.chain = []*view{v}
		v.frame = driver.Bounds{Size: driver.Size{Width: 100, Height: 200}}
		v.sc.content = driver.Size{Width: 100, Height: 2000}
		v.sc.ticking = true // the test steps the frames
		v.moveTo(300)

		makePhaseless := func(dy int32, continuous bool) objc.ID {
			const unitPixel, unitLine = 0, 1
			const fieldContinuous = 88
			unit := uint32(unitLine)
			if continuous {
				unit = unitPixel
			}
			cg := testCGCreateScrollWheel2(0, unit, 2, dy, 0, 0)
			defer apple.Release(cg)
			if continuous {
				testCGSetIntField(cg, fieldContinuous, 1)
			}
			return objc.ID(apple.Class("NSEvent")).Send(sel("eventWithCGEvent:"), cg)
		}

		// Precise pixel-delta events (negative CG dy scrolls down) move directly.
		for _, step := range []struct {
			dy   int32
			want driver.Points
		}{
			{-12, 312},
			{-10, 322},
			{6, 316},
		} {
			ev := makePhaseless(step.dy, true)
			if !objc.Send[bool](ev, sel("hasPreciseScrollingDeltas")) {
				t.Fatal("pixel scroll event reported hasPreciseScrollingDeltas = false")
			}
			if !s.wheelEvent(ev) {
				t.Fatalf("wheelEvent(precise dy=%d) = false, want true", step.dy)
			}
			if p := v.sc.phase; v.pos() != step.want || p.kind != wheeling || p.duration != 0 {
				t.Fatalf("after precise dy=%d: offset %v, phase %+v; want %v direct (duration 0)", step.dy, v.pos(), p, step.want)
			}
		}

		// Discrete line turns also move directly (40 pt per line) without easing.
		for _, step := range []struct {
			dy   int32
			want driver.Points
		}{
			{-1, 356},
			{-2, 436},
			{1, 396},
		} {
			ev := makePhaseless(step.dy, false)
			if objc.Send[bool](ev, sel("hasPreciseScrollingDeltas")) {
				t.Fatal("line scroll event reported hasPreciseScrollingDeltas = true")
			}
			if !s.wheelEvent(ev) {
				t.Fatalf("wheelEvent(line dy=%d) = false, want true", step.dy)
			}
			if p := v.sc.phase; v.pos() != step.want || p.kind != wheeling || p.duration != 0 {
				t.Fatalf("after line dy=%d: offset %v, phase %+v; want %v direct (duration 0)", step.dy, v.pos(), p, step.want)
			}
		}

		last := v.sc.phase.last
		v.tickScroll(last + scrollbar.WheelIdle/2)
		if v.pos() != 396 || v.sc.phase.kind != wheeling {
			t.Fatalf("drifted before idle: offset %v, phase %v; want 396 still wheeling", v.pos(), v.sc.phase.kind)
		}
		v.tickScroll(last + scrollbar.WheelIdle + 1)
		if v.pos() != 396 || v.sc.phase.kind != atRest {
			t.Fatalf("after wheel idle: offset %v, phase %v; want 396 atRest", v.pos(), v.sc.phase.kind)
		}
	})
}

// TestMultilineInputWheelBubblesToEnclosingScroll verifies that wheel and
// trackpad events over a multiline text input bubble to an enclosing Scroll
// view when the textarea does not overflow, is at its scroll edge in that
// direction, or receives a horizontal wheel event, while scrolling the
// textarea itself when it has room to move in that direction.
func TestMultilineInputWheelBubblesToEnclosingScroll(t *testing.T) {
	onMain(func() {
		loadAppKit()
		loadTestScrollCG()
		const width, height = 260, 220
		window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(40, 40, width, height), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
		defer eng.Close()

		s := newSurface(Options{Width: width, Height: height}, false)
		s.engine = eng
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		window.Send(sel("orderFrontRegardless"))
		pump := func(cond func() bool) bool {
			app := nsApp()
			mode := apple.NSString("kCFRunLoopDefaultMode")
			for deadline := time.Now().Add(500 * time.Millisecond); time.Now().Before(deadline); {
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
		defer func() {
			// Stop the frame clock's stall watcher before the surface's view goes.
			s.stopTicking()
			invalidate(&s.link)
			s.close()
			window.Send(sel("close"))
			window.Send(selRelease)
			delete(views, s.native)
			s.native.Send(selRelease)
		}()

		style := driver.DefaultViewStyle
		vCfg := driver.ScrollConfig{ZoomScale: 1}
		shortBox := driver.Bounds{Origin: driver.Point{X: 10, Y: 220}, Size: driver.Size{Width: 220, Height: 70}}
		longBox := driver.Bounds{Origin: driver.Point{X: 10, Y: 310}, Size: driver.Size{Width: 220, Height: 70}}
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: height}}},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindScroll},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: height}}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemScrollConfig, ID: 2, Payload: &vCfg},
			{Kind: driver.ItemCreate, ID: 3, View: driver.KindInput},
			{Kind: driver.ItemInsert, ID: 3, Parent: 2},
			{Kind: driver.ItemFrame, ID: 3, Frame: shortBox},
			{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &style},
			{Kind: driver.ItemInput, ID: 3, Payload: &driver.InputConfig{
				Multiline: true,
				Style:     driver.TextStyle{Font: driver.Font{Size: 14}, Color: driver.RGB(0), LineHeight: 18},
				Content:   driver.Bounds{Size: shortBox.Size},
			}},
			{Kind: driver.ItemCreate, ID: 4, View: driver.KindInput},
			{Kind: driver.ItemInsert, ID: 4, Parent: 2},
			{Kind: driver.ItemFrame, ID: 4, Frame: longBox},
			{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &style},
			{Kind: driver.ItemInput, ID: 4, Payload: &driver.InputConfig{
				Multiline: true,
				Style:     driver.TextStyle{Font: driver.Font{Size: 14}, Color: driver.RGB(0), LineHeight: 18},
				Content:   driver.Bounds{Size: longBox.Size},
			}},
			{Kind: driver.ItemScrollContent, ID: 2, Size: driver.Size{Width: width, Height: 1200}},
		}})

		sc, shortIn, longIn := s.views[2], s.views[3], s.views[4]
		shortIn.input.replaceText("short")
		longIn.input.replaceText(strings.Repeat("line of text\n", 30))
		shortIn.native.Send(sel("layoutSubtreeIfNeeded"))
		longIn.native.Send(sel("layoutSubtreeIfNeeded"))
		sc.moveTo(200)
		sc.commit()

		makeMouseWheel := func(at driver.Point, linesY, linesX int32) objc.ID {
			const unitLine = 1
			cg := testCGCreateScrollWheel2(0, unitLine, 2, linesY, linesX, 0)
			defer apple.Release(cg)
			winPt := apple.CGPoint{X: float64(at.X), Y: height - float64(at.Y)}
			return eventFromCG(cg, window, winPt, 0)
		}
		screenPtOf := func(at driver.Point) apple.CGPoint {
			winPt := apple.CGPoint{X: float64(at.X), Y: height - float64(at.Y)}
			sp := objc.Send[apple.CGPoint](window, sel("convertPointToScreen:"), winPt)
			screens := objc.ID(apple.Class("NSScreen")).Send(sel("screens"))
			main := screens.Send(sel("objectAtIndex:"), uint(0))
			h := objc.Send[apple.CGRect](main, sel("frame")).Size.Height
			return apple.CGPoint{X: sp.X, Y: h - sp.Y}
		}
		makeTrackpad := func(at driver.Point, dy, dx int32, phase uint32) objc.ID {
			const unitPixel, fieldContinuous, fieldScrollPhase = 0, 88, 99
			cg := testCGCreateScrollWheel2(0, unitPixel, 2, dy, dx, 0)
			defer apple.Release(cg)
			testCGSetIntField(cg, fieldContinuous, 1)
			testCGSetIntField(cg, fieldScrollPhase, int64(phase))
			testCGSetLocation(cg, screenPtOf(at))
			return objc.ID(apple.Class("NSEvent")).Send(sel("eventWithCGEvent:"), cg)
		}

		// 1. Non-overflowing textarea: wheel down and up both bubble to outer Scroll.
		shortPt := driver.Point{X: 100, Y: 55} // shortBox Y=220..290 at scroll=200 => viewport Y=20..90
		shortIn.input.field.Send(sel("scrollWheel:"), makeMouseWheel(shortPt, -1, 0))
		if got := sc.pos(); got <= 200 {
			t.Fatalf("downward wheel over non-overflowing textarea trapped outer scroll (pos=%v, want > 200)", got)
		}
		afterDown := sc.pos()
		shortIn.input.field.Send(sel("scrollWheel:"), makeMouseWheel(shortPt, 1, 0))
		if got := sc.pos(); got >= afterDown {
			t.Fatalf("upward wheel over non-overflowing textarea trapped outer scroll (pos=%v, want < %v)", got, afterDown)
		}

		// Reset outer scroll to 200 and clear mouse-wheel latch so the overflowing textarea is tested fresh.
		sc.moveTo(200)
		sc.commit()
		s.wheels.latch = nil

		// 2. Overflowing textarea at top (offset 0):
		//    - Upward wheel bubbles to outer Scroll.
		longPt := driver.Point{X: 100, Y: 145} // longBox Y=310..380 at scroll=200 => viewport Y=110..180
		longIn.input.field.Send(sel("scrollWheel:"), makeMouseWheel(longPt, 1, 0))
		if got := sc.pos(); got >= 200 {
			t.Fatalf("upward wheel at top of overflowing textarea did not bubble to outer scroll (pos=%v, want < 200)", got)
		}

		//    - Downward wheel scrolls the textarea itself, leaving outer Scroll unchanged.
		sc.moveTo(200)
		sc.commit()
		s.wheels.latch = nil
		longIn.input.field.Send(sel("scrollWheel:"), makeMouseWheel(longPt, -2, 0))
		if got := sc.pos(); got != 200 {
			t.Fatalf("downward wheel over overflowing textarea moved outer scroll to %v, want 200", got)
		}
		if !pump(func() bool { off, _ := longIn.input.scrollMetrics(); return off.Y > 0 }) {
			off, maxY := longIn.input.scrollMetrics()
			t.Fatalf("downward wheel did not scroll overflowing textarea (offset=%v, maxY=%v)", off, maxY)
		}

		// 3. Overflowing textarea at bottom: downward wheel bubbles to outer Scroll.
		longIn.scrollInputTo(driver.Point{Y: 1e6}, false)
		s.wheels.latch = nil
		longIn.input.field.Send(sel("scrollWheel:"), makeMouseWheel(longPt, -1, 0))
		if got := sc.pos(); got <= 200 {
			off, curMaxY := longIn.input.scrollMetrics()
			t.Fatalf("downward wheel at bottom of overflowing textarea did not bubble to outer scroll (pos=%v, off=%v, maxY=%v)", got, off, curMaxY)
		}

		// dispatchTrackpad posts a full trackpad gesture through NSApp's event
		// queue and delivers each scroll event through filterEvent + hitTest,
		// matching real macOS delivery so NSScrollView's tracking loop receives
		// phaseChanged and phaseEnded in order.
		dispatchTrackpad := func(at driver.Point, deltas [][2]int32, mayBegin bool) int {
			const cgMayBegin, cgBegan, cgChanged, cgEnded = 128, 1, 2, 4
			app := nsApp()
			add := func(dx, dy int32, phase uint32) {
				ev := makeTrackpad(at, dy, dx, phase)
				app.Send(sel("postEvent:atStart:"), ev, false)
			}
			if mayBegin {
				add(0, 0, cgMayBegin)
			}
			add(0, 0, cgBegan)
			for _, d := range deltas {
				add(d[0], d[1], cgChanged)
			}
			add(0, 0, cgEnded)
			// Leave unrelated events from earlier tests queued: sending them
			// through AppKit can enter other tracking loops during this gesture.
			const scrollWheelMask = uint64(1 << 22)
			mode := apple.NSString("kCFRunLoopDefaultMode")
			past := objc.ID(apple.Class("NSDate")).Send(sel("distantPast"))
			winPt := apple.CGPoint{X: float64(at.X), Y: height - float64(at.Y)}
			delivered := 0
			for {
				ev := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), scrollWheelMask, past, mode, true)
				if ev == 0 {
					break
				}
				delivered++
				if s.filterEvent(ev) == 0 {
					continue
				}
				hit := s.hitTestAt(winPt, false)
				if hit == 0 {
					hit = s.native
				}
				hit.Send(sel("scrollWheel:"), ev)
			}
			return delivered
		}

		// 4. Trackpad gesture over non-overflowing textarea bubbles cleanly to outer Scroll.
		sc.interrupt()
		sc.sc.resampled.Reset()
		sc.moveTo(200)
		sc.commit()
		s.wheels.latch = nil
		// Leave an unrelated application event ahead of the gesture, as earlier
		// tests can do. Dispatching the gesture must not send it through AppKit.
		const applicationDefined = 15
		app := nsApp()
		marker := objc.ID(apple.Class("NSEvent")).Send(
			sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
			uint(applicationDefined), apple.CGPoint{}, uint(0), uptime(), 0, objc.ID(0), int16(6352), 0, 0)
		app.Send(sel("postEvent:atStart:"), marker, true)
		if got := dispatchTrackpad(shortPt, [][2]int32{{0, -24}, {0, -24}}, true); got != 5 {
			t.Fatalf("delivered %d trackpad events over non-overflowing textarea, want 5", got)
		}
		past := objc.ID(apple.Class("NSDate")).Send(sel("distantPast"))
		if got := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), uint64(1<<applicationDefined), past,
			apple.NSString("kCFRunLoopDefaultMode"), true); got == 0 || objc.Send[int16](got, sel("subtype")) != 6352 {
			t.Fatal("trackpad dispatch consumed an unrelated application event")
		}
		if !pump(func() bool { return sc.pos() > 200 }) {
			t.Fatalf("trackpad gesture over non-overflowing textarea did not scroll outer Scroll (pos=%v, want > 200)", sc.pos())
		}

		// 5. Trackpad gesture over overflowing textarea at top:
		//    - Swiping up bubbles to outer Scroll.
		sc.interrupt()
		sc.sc.resampled.Reset()
		sc.moveTo(200)
		sc.commit()
		s.wheels.latch = nil
		longIn.scrollInputTo(driver.Point{Y: 0}, false)
		dispatchTrackpad(longPt, [][2]int32{{0, 24}, {0, 24}}, true)
		if !pump(func() bool { return sc.pos() < 200 }) {
			off, maxY := longIn.input.scrollMetrics()
			t.Fatalf("upward trackpad gesture at top of overflowing textarea did not scroll outer Scroll (pos=%v, off=%v, maxY=%v, state=%d)",
				sc.pos(), off, maxY, longIn.input.wheelState)
		}

		//    - Swiping down scrolls the textarea itself (leaving outer Scroll at 200).
		sc.interrupt()
		sc.sc.resampled.Reset()
		sc.moveTo(200)
		sc.commit()
		s.wheels.latch = nil
		longIn.scrollInputTo(driver.Point{Y: 0}, false)
		dispatchTrackpad(longPt, [][2]int32{{0, -24}, {0, -24}}, true)
		if got := sc.pos(); got != 200 {
			t.Fatalf("downward trackpad gesture over overflowing textarea moved outer scroll to %v, want 200", got)
		}
		if !pump(func() bool { off, _ := longIn.input.scrollMetrics(); return off.Y > 0 }) {
			off, _ := longIn.input.scrollMetrics()
			t.Fatalf("downward trackpad gesture did not scroll overflowing textarea (offset=%v)", off)
		}

		// 6. Scroll wheel arriving on the enclosing Scroll (e.g. from a custom
		//    scrollbar overlay over a non-overflowing textarea) also bubbles.
		sc.interrupt()
		sc.sc.resampled.Reset()
		sc.moveTo(200)
		sc.commit()
		s.wheels.latch = nil
		sc.native.Send(sel("scrollWheel:"), makeMouseWheel(shortPt, -1, 0))
		if got := sc.pos(); got <= 200 {
			t.Fatalf("wheel routed through enclosing Scroll over non-overflowing textarea did not move outer Scroll (pos=%v, want > 200)", got)
		}
	})
}
