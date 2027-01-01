//go:build darwin && !ios

package macos

import (
	"math"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func newScrollFollowTestSurface(t *testing.T, width, height driver.Points, onEvent func(driver.Event)) (*surface, func()) {
	t.Helper()
	loadAppKit()
	eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, e driver.Event) {
			if onEvent != nil {
				onEvent(e)
			}
		},
	})
	window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(40, 40, float64(width), float64(height)), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	s := newSurface(Options{Width: width, Height: height}, false)
	s.envPin = func(env driver.Environment) driver.Environment {
		env.ReduceMotion = false
		return env
	}
	s.engine = eng
	s.window = window
	window.Send(sel("setContentView:"), s.native)
	cleanup := func() {
		s.close()
		window.Send(sel("setContentView:"), objc.ID(0))
		window.Send(sel("close"))
		window.Send(selRelease)
		delete(views, s.native)
		s.native.Send(selRelease)
		eng.Close()
	}
	return s, cleanup
}

func waitScrollEvent(t *testing.T, ch <-chan driver.Event, want driver.EventKind, what string) driver.Event {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Kind == want {
				return ev
			}
		case <-deadline:
			t.Fatalf("%s: timed out waiting for %v", what, want)
			return driver.Event{}
		}
	}
}

func drainScrollEvents(ch <-chan driver.Event) []driver.Event {
	var out []driver.Event
	for {
		select {
		case ev := <-ch:
			out = append(out, ev)
		default:
			return out
		}
	}
}

func TestScrollToFollowsShrinkingLayoutAnimation(t *testing.T) {
	events := make(chan driver.Event, 32)
	onMain(func() {
		const width, startH, endH, contentH = 800, 776, 456, 2000
		s, cleanup := newScrollFollowTestSurface(t, width, startH, func(e driver.Event) {
			if e.ID == 2 && (e.Kind == driver.EventScroll || e.Kind == driver.EventScrollEnd) {
				events <- e
			}
		})
		defer cleanup()

		style := driver.DefaultViewStyle
		cfg := driver.ScrollConfig{ZoomScale: 1}
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: startH}}},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindScroll},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: startH}}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemEvents, ID: 2, Events: driver.EventMask(1<<driver.EventScroll | 1<<driver.EventScrollEnd)},
			{Kind: driver.ItemScrollConfig, ID: 2, Payload: &cfg},
			{Kind: driver.ItemScrollContent, ID: 2, Size: driver.Size{Width: width, Height: contentH}},
			{Kind: driver.ItemScrollTo, ID: 2, Point: driver.Point{Y: contentH - startH}},
		}})
		waitScrollEvent(t, events, driver.EventScrollEnd, "initial ScrollToEnd")
		drainScrollEvents(events)

		v := s.views[2]
		if v.pos() != contentH-startH || v.sc.applied != 1 {
			t.Fatalf("before shrink: pos=%v applied=%d, want %v and 1", v.pos(), v.sc.applied, contentH-startH)
		}

		// Shrink viewport from 776 to 456 over 200ms linear layout animation while ScrollToEnd asks for 1544.
		tr := driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 200 * time.Millisecond}
		s.apply(&driver.MountBatch{
			Root: 1,
			Items: []driver.MountItem{
				{Kind: driver.ItemFrame, ID: 2, Payload: &tr, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: endH}}},
				{Kind: driver.ItemScrollTo, ID: 2, Point: driver.Point{Y: contentH - endH}},
			},
		})
		s.stopTicking() // step the layout motion deterministically below

		if !v.sc.follow.active() || !s.scrollFollows[v] {
			t.Fatalf("after shrinking batch: follow active=%v in map=%v, want true", v.sc.follow.active(), s.scrollFollows[v])
		}
		if v.sc.applied != 1 {
			t.Fatalf("after shrinking batch: applied=%d, want 1 (deferred until shrink settles)", v.sc.applied)
		}
		if v.sc.alpha != 0 {
			t.Fatalf("indicator alpha=%v during programmatic shrink follow, want 0", v.sc.alpha)
		}

		m := s.motions[v]
		if m == nil || m.Frame == nil {
			t.Fatal("expected active layout frame motion on scroll view")
		}
		// Step halfway through the 200ms linear animation.
		midNow := s.clock() + 100*time.Millisecond
		apple.WithoutAnimation(func() {
			s.stepMotions(midNow, false)
			s.advanceScrollFollows()
		})
		wantMid := contentH - v.frame.Size.Height
		if math.Abs(float64(v.pos()-wantMid)) > 1 || v.pos() <= contentH-startH+50 {
			t.Fatalf("mid-animation: frameH=%v pos=%v, want ~%v (> old end %v)", v.frame.Size.Height, v.pos(), wantMid, contentH-startH)
		}
		if !v.sc.follow.active() || v.sc.applied != 1 {
			t.Fatalf("mid-animation: follow active=%v applied=%d, want true and 1", v.sc.follow.active(), v.sc.applied)
		}
		midEv := waitScrollEvent(t, events, driver.EventScroll, "mid-animation EventScroll")
		if midEv.Count != 1 {
			t.Fatalf("mid-animation EventScroll Count=%d, want 1", midEv.Count)
		}
		if v.sc.alpha != 0 {
			t.Fatalf("mid-animation indicator alpha=%v, want 0", v.sc.alpha)
		}

		// Step past end of animation: viewport lands at 456 and offset lands at 1544 with applied=2.
		drainScrollEvents(events)
		endNow := midNow + 200*time.Millisecond
		apple.WithoutAnimation(func() {
			s.stepMotions(endNow, false)
			s.advanceScrollFollows()
		})
		if v.frame.Size.Height != endH {
			t.Fatalf("settled frame height=%v, want %v", v.frame.Size.Height, endH)
		}
		if math.Abs(float64(v.pos()-(contentH-endH))) > 0.5 {
			t.Fatalf("settled pos=%v, want %v", v.pos(), contentH-endH)
		}
		if v.sc.follow.active() || len(s.scrollFollows) != 0 {
			t.Fatalf("settled follow still active: active=%v mapLen=%d", v.sc.follow.active(), len(s.scrollFollows))
		}
		if v.sc.applied != 2 {
			t.Fatalf("settled applied=%d, want 2", v.sc.applied)
		}
		endScroll := waitScrollEvent(t, events, driver.EventScroll, "settled EventScroll")
		if math.Abs(float64(endScroll.Point.Y-(contentH-endH))) > 0.5 || endScroll.Count != 2 {
			t.Fatalf("settled EventScroll = (%v, count=%d), want (Y=%v, count=2)", endScroll.Point, endScroll.Count, contentH-endH)
		}
		endEv := waitScrollEvent(t, events, driver.EventScrollEnd, "settled EventScrollEnd")
		if math.Abs(float64(endEv.Point.Y-(contentH-endH))) > 0.5 || endEv.Count != 2 {
			t.Fatalf("settled EventScrollEnd = (%v, count=%d), want (Y=%v, count=2)", endEv.Point, endEv.Count, contentH-endH)
		}
	})
}

func TestScrollToFollowHorizontalAndScrollBy(t *testing.T) {
	onMain(func() {
		const startW, endW, height, contentW = 600, 300, 400, 1500
		s, cleanup := newScrollFollowTestSurface(t, startW, height, nil)
		defer cleanup()

		style := driver.DefaultViewStyle
		cfg := driver.ScrollConfig{Horizontal: true, ZoomScale: 1}
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: startW, Height: height}}},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindScroll},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: startW, Height: height}}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemScrollConfig, ID: 2, Payload: &cfg},
			{Kind: driver.ItemScrollContent, ID: 2, Size: driver.Size{Width: contentW, Height: height}},
		}})

		v := s.views[2]
		tr := driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 200 * time.Millisecond}
		s.apply(&driver.MountBatch{
			Root: 1,
			Items: []driver.MountItem{
				{Kind: driver.ItemFrame, ID: 2, Payload: &tr, Frame: driver.Bounds{Size: driver.Size{Width: endW, Height: height}}},
				{Kind: driver.ItemScrollTo, ID: 2, Point: driver.Point{X: contentW - endW}},
			},
		})
		s.stopTicking()

		if !v.sc.follow.active() || v.sc.applied != 0 {
			t.Fatalf("after horizontal shrink: active=%v applied=%d, want true and 0", v.sc.follow.active(), v.sc.applied)
		}

		// Mid-animation content growth + anchoring ItemScrollBy shifts the follow target.
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemScrollContent, ID: 2, Size: driver.Size{Width: contentW + 60, Height: height}},
			{Kind: driver.ItemScrollBy, ID: 2, Point: driver.Point{X: 60}},
		}})
		s.stopTicking()

		if !v.sc.follow.active() || v.sc.applied != 0 {
			t.Fatalf("after ScrollBy during shrink: active=%v applied=%d, want true and 0", v.sc.follow.active(), v.sc.applied)
		}

		endNow := s.clock() + 300*time.Millisecond
		apple.WithoutAnimation(func() {
			s.stepMotions(endNow, false)
			s.advanceScrollFollows()
		})
		if math.Abs(float64(v.pos()-(contentW+60-endW))) > 0.5 {
			t.Fatalf("settled horizontal pos=%v, want %v", v.pos(), contentW+60-endW)
		}
		if v.sc.applied != 2 || v.sc.follow.active() || len(s.scrollFollows) != 0 {
			t.Fatalf("settled horizontal state: applied=%d active=%v mapLen=%d, want 2, false, 0", v.sc.applied, v.sc.follow.active(), len(s.scrollFollows))
		}
	})
}

func TestScrollToFollowCancelsOnInputScrollToAndUnmount(t *testing.T) {
	setup := func(t *testing.T, onEvent func(driver.Event)) (*surface, *view, func()) {
		t.Helper()
		const width, startH, endH, contentH = 800, 776, 456, 2000
		s, cleanup := newScrollFollowTestSurface(t, width, startH, onEvent)
		style := driver.DefaultViewStyle
		cfg := driver.ScrollConfig{ZoomScale: 1}
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: startH}}},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindScroll},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: startH}}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemEvents, ID: 2, Events: driver.EventMask(1<<driver.EventScroll | 1<<driver.EventScrollEnd | 1<<driver.EventScrollDragStart)},
			{Kind: driver.ItemScrollConfig, ID: 2, Payload: &cfg},
			{Kind: driver.ItemScrollContent, ID: 2, Size: driver.Size{Width: width, Height: contentH}},
		}})
		tr := driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 200 * time.Millisecond}
		s.apply(&driver.MountBatch{
			Root: 1,
			Items: []driver.MountItem{
				{Kind: driver.ItemFrame, ID: 2, Payload: &tr, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: endH}}},
				{Kind: driver.ItemScrollTo, ID: 2, Point: driver.Point{Y: contentH - endH}},
			},
		})
		s.stopTicking()
		v := s.views[2]
		if !v.sc.follow.active() || v.sc.applied != 0 {
			cleanup()
			t.Fatalf("setup: active=%v applied=%d, want true and 0", v.sc.follow.active(), v.sc.applied)
		}
		return s, v, cleanup
	}

	t.Run("trackpad drag cancels follow", func(t *testing.T) {
		events := make(chan driver.Event, 16)
		onMain(func() {
			s, v, cleanup := setup(t, func(e driver.Event) {
				if e.ID == 2 {
					events <- e
				}
			})
			defer cleanup()
			drainScrollEvents(events)

			v.wheelBegin()
			if v.sc.follow.active() || len(s.scrollFollows) != 0 || v.sc.applied != 1 {
				t.Fatalf("after wheelBegin: active=%v mapLen=%d applied=%d, want false, 0, 1", v.sc.follow.active(), len(s.scrollFollows), v.sc.applied)
			}
			dragEv := waitScrollEvent(t, events, driver.EventScrollDragStart, "drag start after cancel")
			if dragEv.Count != 1 {
				t.Fatalf("EventScrollDragStart Count=%d, want 1", dragEv.Count)
			}
			posBefore := v.pos()
			apple.WithoutAnimation(func() {
				s.stepMotions(s.clock()+300*time.Millisecond, false)
				s.advanceScrollFollows()
			})
			if v.pos() != posBefore {
				t.Fatalf("shrink after drag cancel moved offset from %v to %v", posBefore, v.pos())
			}
		})
	})

	t.Run("mouse wheel cancels follow", func(t *testing.T) {
		onMain(func() {
			s, v, cleanup := setup(t, nil)
			defer cleanup()

			v.wheelBy(0, -40, mediaTime())
			if v.sc.follow.active() || len(s.scrollFollows) != 0 || v.sc.applied != 1 {
				t.Fatalf("after wheelBy: active=%v mapLen=%d applied=%d, want false, 0, 1", v.sc.follow.active(), len(s.scrollFollows), v.sc.applied)
			}
			posAfterWheel := v.pos()
			apple.WithoutAnimation(func() {
				s.stepMotions(s.clock()+300*time.Millisecond, false)
				s.advanceScrollFollows()
			})
			if v.pos() != posAfterWheel {
				t.Fatalf("shrink after wheel cancel moved offset from %v to %v", posAfterWheel, v.pos())
			}
		})
	})

	t.Run("thumb drag cancels follow", func(t *testing.T) {
		onMain(func() {
			s, v, cleanup := setup(t, nil)
			defer cleanup()

			v.thumbBegin()
			if v.sc.follow.active() || len(s.scrollFollows) != 0 || v.sc.applied != 1 {
				t.Fatalf("after thumbBegin: active=%v mapLen=%d applied=%d, want false, 0, 1", v.sc.follow.active(), len(s.scrollFollows), v.sc.applied)
			}
			v.thumbEnd()
		})
	})

	t.Run("subsequent in-range ScrollTo supersedes follow", func(t *testing.T) {
		onMain(func() {
			s, v, cleanup := setup(t, nil)
			defer cleanup()

			v.scrollTo(driver.Point{Y: 100}, false)
			if v.sc.follow.active() || len(s.scrollFollows) != 0 || v.sc.applied != 2 || v.pos() != 100 {
				t.Fatalf("after superseding ScrollTo: active=%v mapLen=%d applied=%d pos=%v, want false, 0, 2, 100",
					v.sc.follow.active(), len(s.scrollFollows), v.sc.applied, v.pos())
			}
			apple.WithoutAnimation(func() {
				s.stepMotions(s.clock()+300*time.Millisecond, false)
				s.advanceScrollFollows()
			})
			if v.pos() != 100 {
				t.Fatalf("shrink after superseding ScrollTo moved offset to %v, want 100", v.pos())
			}
		})
	})

	t.Run("retarget to grow settles follow and emits EventScrollEnd", func(t *testing.T) {
		events := make(chan driver.Event, 16)
		onMain(func() {
			s, v, cleanup := setup(t, func(e driver.Event) {
				if e.ID == 2 && (e.Kind == driver.EventScroll || e.Kind == driver.EventScrollEnd) {
					events <- e
				}
			})
			defer cleanup()
			drainScrollEvents(events)

			// Setup started at 0 and moved to 1224 while shrinking 776 -> 456.
			// Retargeting the layout animation to grow back to 776 settles follow at 1224.
			tr := driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 200 * time.Millisecond}
			s.apply(&driver.MountBatch{
				Root: 1,
				Items: []driver.MountItem{
					{Kind: driver.ItemFrame, ID: 2, Payload: &tr, Frame: driver.Bounds{Size: driver.Size{Width: 800, Height: 776}}},
				},
			})
			s.stopTicking()

			apple.WithoutAnimation(func() {
				s.stepMotions(s.clock()+50*time.Millisecond, false)
				s.advanceScrollFollows()
			})
			if v.sc.follow.active() || len(s.scrollFollows) != 0 || v.sc.applied != 1 {
				t.Fatalf("after retarget to grow: active=%v mapLen=%d applied=%d, want false, 0, 1",
					v.sc.follow.active(), len(s.scrollFollows), v.sc.applied)
			}
			endEv := waitScrollEvent(t, events, driver.EventScrollEnd, "retarget to grow EventScrollEnd")
			if endEv.Count != 1 {
				t.Fatalf("retarget to grow EventScrollEnd Count=%d, want 1", endEv.Count)
			}
		})
	})

	t.Run("unmount clears follow cleanly", func(t *testing.T) {
		onMain(func() {
			s, v, cleanup := setup(t, nil)
			defer cleanup()

			s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
				{Kind: driver.ItemDelete, ID: 2},
			}})
			if v.sc.follow.active() || len(s.scrollFollows) != 0 {
				t.Fatalf("after delete: active=%v mapLen=%d, want false, 0", v.sc.follow.active(), len(s.scrollFollows))
			}
			apple.WithoutAnimation(func() {
				s.stepMotions(s.clock()+300*time.Millisecond, false)
				s.advanceScrollFollows()
			})
		})
	})
}

func TestScrollToUnderReduceMotionLandsImmediately(t *testing.T) {
	events := make(chan driver.Event, 16)
	onMain(func() {
		const width, startH, endH, contentH = 800, 776, 456, 2000
		s, cleanup := newScrollFollowTestSurface(t, width, startH, func(e driver.Event) {
			if e.ID == 2 && (e.Kind == driver.EventScroll || e.Kind == driver.EventScrollEnd) {
				events <- e
			}
		})
		defer cleanup()
		s.envPin = func(env driver.Environment) driver.Environment {
			env.ReduceMotion = true
			return env
		}

		style := driver.DefaultViewStyle
		cfg := driver.ScrollConfig{ZoomScale: 1}
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: startH}}},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindScroll},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: startH}}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemEvents, ID: 2, Events: driver.EventMask(1<<driver.EventScroll | 1<<driver.EventScrollEnd)},
			{Kind: driver.ItemScrollConfig, ID: 2, Payload: &cfg},
			{Kind: driver.ItemScrollContent, ID: 2, Size: driver.Size{Width: width, Height: contentH}},
		}})
		drainScrollEvents(events)

		// The core gives the frame no transition under reduced motion.
		s.apply(&driver.MountBatch{
			Root: 1,
			Items: []driver.MountItem{
				{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: endH}}},
				{Kind: driver.ItemScrollTo, ID: 2, Point: driver.Point{Y: contentH - endH}},
			},
		})
		v := s.views[2]
		if v.frame.Size.Height != endH {
			t.Fatalf("reduced-motion frame height = %v, want %v", v.frame.Size.Height, endH)
		}
		if v.sc.follow.active() || len(s.scrollFollows) != 0 {
			t.Fatalf("reduced-motion follow active=%v mapLen=%d, want false and 0", v.sc.follow.active(), len(s.scrollFollows))
		}
		if math.Abs(float64(v.pos()-(contentH-endH))) > 0.5 || v.sc.applied != 1 {
			t.Fatalf("reduced-motion pos=%v applied=%d, want %v and 1", v.pos(), v.sc.applied, contentH-endH)
		}
		endEv := waitScrollEvent(t, events, driver.EventScrollEnd, "reduced-motion EventScrollEnd")
		if math.Abs(float64(endEv.Point.Y-(contentH-endH))) > 0.5 || endEv.Count != 1 {
			t.Fatalf("reduced-motion EventScrollEnd = (%v, count=%d), want (Y=%v, count=1)", endEv.Point, endEv.Count, contentH-endH)
		}
	})
}
