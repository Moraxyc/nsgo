//go:build darwin && !ios

package macos

import (
	"math"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestNavSwipeProgress(t *testing.T) {
	if got := navSwipeProgress(60, 0); got != 0.5 {
		t.Fatalf("back half progress = %v, want 0.5", got)
	}
	if got := navSwipeProgress(180, 0); got != 1.0 {
		t.Fatalf("back clamped progress = %v, want 1.0", got)
	}
	if got := navSwipeProgress(-20, 0); got != 0 {
		t.Fatalf("back negative pullback = %v, want 0", got)
	}
	if got := navSwipeProgress(-120, 1); got != 1.0 {
		t.Fatalf("forward full progress = %v, want 1.0", got)
	}
	if got := navSwipeProgress(10, 1); got != 0 {
		t.Fatalf("forward opposite pullback = %v, want 0", got)
	}
}

func TestNavSwipeTouchMath(t *testing.T) {
	// Natural scrolling ON (inverted = true):
	// swiping fingers left -> right (dx > 0) navigates Back (dir = 0).
	if got := navSwipeTouchDirection(0.02, true); got != 0 {
		t.Fatalf("natural right swipe dir = %d, want 0 (back)", got)
	}
	if got := navSwipeTouchDirection(-0.02, true); got != 1 {
		t.Fatalf("natural left swipe dir = %d, want 1 (forward)", got)
	}
	if got := navSwipeTouchProgress(0.04, 0, true); math.Abs(float64(got)-0.5) > 1e-5 {
		t.Fatalf("natural back half progress = %v, want 0.5", got)
	}
	if got := navSwipeTouchProgress(0.08, 0, true); got != 1.0 {
		t.Fatalf("natural back full progress = %v, want 1.0", got)
	}
	if got := navSwipeTouchProgress(-0.01, 0, true); got != 0 {
		t.Fatalf("natural back pullback = %v, want 0", got)
	}
	if got := navSwipeTouchProgress(-0.08, 1, true); got != 1.0 {
		t.Fatalf("natural forward full progress = %v, want 1.0", got)
	}

	// Natural scrolling OFF (inverted = false):
	// swiping fingers right -> left (dx < 0) navigates Back (dir = 0).
	if got := navSwipeTouchDirection(-0.02, false); got != 0 {
		t.Fatalf("non-natural left swipe dir = %d, want 0 (back)", got)
	}
	if got := navSwipeTouchDirection(0.02, false); got != 1 {
		t.Fatalf("non-natural right swipe dir = %d, want 1 (forward)", got)
	}
	if got := navSwipeTouchProgress(-0.08, 0, false); got != 1.0 {
		t.Fatalf("non-natural back full progress = %v, want 1.0", got)
	}
	if got := navSwipeTouchProgress(0.08, 1, false); got != 1.0 {
		t.Fatalf("non-natural forward full progress = %v, want 1.0", got)
	}

	// Vertical cancellation rules (matching Chromium's HistorySwiper).
	if navSwipeTouchShouldCancel(0.04, 0.01) {
		t.Fatal("mostly horizontal swipe should not cancel")
	}
	if !navSwipeTouchShouldCancel(0.01, 0.025) {
		t.Fatal("clearly vertical swipe (totalY > 2*dx) should cancel")
	}
	if !navSwipeTouchShouldCancel(0.03, 0.025) {
		t.Fatal("diagonal swipe exceeding 1.3 ratio above lower threshold should cancel")
	}
	if !navSwipeTouchShouldCancel(0.50, 0.25) {
		t.Fatal("excessive vertical travel (> 0.24) should cancel")
	}
}

func TestNavSwipeTouchLifecycle(t *testing.T) {
	onMain(func() {
		loadAppKit()
		loadTestScrollCG()

		var backCount, forwardCount int
		var swipeEvents []core.SwipeNavEvent
		eng := engine.Start(actionEngine{}, func(cx *core.Scope) core.Node {
			cx.OnBackPress(func() bool { backCount++; return true })
			cx.OnForwardPress(func() bool { forwardCount++; return true })
			cx.OnSwipeNav(func(ev core.SwipeNavEvent) { swipeEvents = append(swipeEvents, ev) })
			return core.View{}
		}, engine.Options{})
		defer eng.Close()

		enabled := true
		s := &surface{engine: eng}
		s.wheels.navSwipeEnabledOverride = &enabled

		const cgBegan, cgChanged, cgEnded = 1, 2, 4
		makeTrackpad := func(dx, dy int32, cgPhase uint32) objc.ID {
			const unitPixel, fieldContinuous, fieldScrollPhase = 0, 88, 99
			cg := testCGCreateScrollWheel2(0, unitPixel, 2, dy, dx, 0)
			defer apple.Release(cg)
			testCGSetIntField(cg, fieldContinuous, 1)
			testCGSetIntField(cg, fieldScrollPhase, int64(cgPhase))
			return objc.ID(apple.Class("NSEvent")).Send(sel("eventWithCGEvent:"), cg)
		}

		// 1. Slow two-finger swipe: scrollingDeltaX is tiny (total +4pt, far below 120pt),
		// but physical NSTouch travel reaches 0.08 -> arms to 1.0 and commits Back on release,
		// with touchesEnded arriving before scrollWheel phaseEnded (no duplicate commit).
		s.handleTouchBegan(apple.CGPoint{X: 0.40, Y: 0.50}, 2)
		evBegan := makeTrackpad(0, 0, cgBegan)
		s.trackNavSwipe(evBegan, false)
		// Force natural scrolling ON so the test is independent of host macOS setting.
		s.wheels.nav.inverted = true

		s.handleTouchMoved(apple.CGPoint{X: 0.42, Y: 0.501})
		s.trackNavSwipe(makeTrackpad(2, 0, cgChanged), false)
		s.handleTouchMoved(apple.CGPoint{X: 0.485, Y: 0.502})
		s.handleTouchEnded(apple.CGPoint{X: 0.485, Y: 0.502}, 2, apple.CGPoint{}, 0)
		// Trailing scrollWheel phaseEnded must be a clean no-op (no double Back).
		s.trackNavSwipe(makeTrackpad(0, 0, cgEnded), false)

		eng.Sync()
		if backCount != 1 || forwardCount != 0 {
			t.Fatalf("after touch back swipe: back=%d forward=%d, want 1, 0", backCount, forwardCount)
		}
		if len(swipeEvents) == 0 || !swipeEvents[len(swipeEvents)-1].Committed || swipeEvents[len(swipeEvents)-1].Progress != 1.0 {
			t.Fatalf("unexpected swipeEvents: %+v", swipeEvents)
		}

		// 2. Pull past 0.08 then pull back before release -> cancels without navigation.
		swipeEvents = nil
		s.handleTouchBegan(apple.CGPoint{X: 0.40, Y: 0.50}, 2)
		s.trackNavSwipe(makeTrackpad(0, 0, cgBegan), false)
		s.wheels.nav.inverted = true
		s.handleTouchMoved(apple.CGPoint{X: 0.49, Y: 0.50})
		s.trackNavSwipe(makeTrackpad(2, 0, cgChanged), false)
		s.handleTouchMoved(apple.CGPoint{X: 0.42, Y: 0.50})
		// scrollWheel phaseEnded arrives before touchesEnded here.
		s.trackNavSwipe(makeTrackpad(0, 0, cgEnded), false)
		s.handleTouchEnded(apple.CGPoint{X: 0.42, Y: 0.50}, 2, apple.CGPoint{}, 0)

		eng.Sync()
		if backCount != 1 {
			t.Fatalf("pullback swipe should not commit: back=%d, want 1", backCount)
		}
		if len(swipeEvents) == 0 || swipeEvents[len(swipeEvents)-1].Committed {
			t.Fatalf("pullback swipe should end uncommitted: %+v", swipeEvents)
		}

		// 3. 1-finger cursor motion with large vertical travel followed by 2nd finger down
		// resets touch start and totalY so the subsequent horizontal swipe still commits.
		s.handleTouchBegan(apple.CGPoint{X: 0.20, Y: 0.10}, 1)
		s.handleTouchMoved(apple.CGPoint{X: 0.20, Y: 0.70})
		s.handleTouchBegan(apple.CGPoint{X: 0.50, Y: 0.50}, 2)
		s.trackNavSwipe(makeTrackpad(0, 0, cgBegan), false)
		s.wheels.nav.inverted = true
		s.handleTouchMoved(apple.CGPoint{X: 0.41, Y: 0.50})
		s.trackNavSwipe(makeTrackpad(-2, 0, cgChanged), false)
		s.handleTouchEnded(apple.CGPoint{X: 0.41, Y: 0.50}, 2, apple.CGPoint{}, 0)
		s.trackNavSwipe(makeTrackpad(0, 0, cgEnded), false)

		eng.Sync()
		if forwardCount != 1 {
			t.Fatalf("after 1->2 finger forward swipe: forward=%d, want 1", forwardCount)
		}
	})
}

// TestHorizontalSwipeDoesNotStealVerticalScroll verifies that a predominantly
// horizontal trackpad scroll (|dx| > |dy| with non-zero dy) over a vertical-only
// ScrollView is not claimed by the vertical ScrollView, while a vertical wheel
// over a standalone horizontal ScrollView still scrolls it.
func TestHorizontalSwipeDoesNotStealVerticalScroll(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		defer func() { s.closed = true }()

		vert := s.create(driver.KindScroll, 1)
		defer vert.native.Send(selRelease)
		defer delete(views, vert.native)
		vert.frame = driver.Bounds{Size: driver.Size{Width: 300, Height: 400}}
		vert.sc.content = driver.Size{Width: 300, Height: 2000}
		vert.sc.ticking = true
		vert.moveTo(500)

		s.views = []*view{nil, vert}
		s.wheels.chain = []*view{vert}

		// Predominantly horizontal swipe with slight vertical drift must NOT target vert.
		if got := s.scrollTarget(-10, -1); got != nil {
			t.Fatalf("scrollTarget(-10, -1) over vertical-only ScrollView = %v, want nil", got)
		}
		if got := s.gestureTarget(-10, 2); got != nil {
			t.Fatalf("gestureTarget(-10, 2) over vertical-only ScrollView = %v, want nil", got)
		}
		// Predominantly vertical swipe still targets vert.
		if got := s.scrollTarget(-1, -10); got != vert {
			t.Fatalf("scrollTarget(-1, -10) over vertical-only ScrollView = %v, want vert", got)
		}

		// Standalone horizontal ScrollView still accepts vertical wheel fallback.
		horiz := s.create(driver.KindScroll, 2)
		defer horiz.native.Send(selRelease)
		defer delete(views, horiz.native)
		horiz.sc.config.Horizontal = true
		horiz.frame = driver.Bounds{Size: driver.Size{Width: 300, Height: 120}}
		horiz.sc.content = driver.Size{Width: 1200, Height: 120}
		horiz.sc.ticking = true
		horiz.moveTo(200)

		s.views = []*view{nil, vert, horiz}
		s.wheels.chain = []*view{horiz}
		if got := s.scrollTarget(0, -40); got != horiz {
			t.Fatalf("scrollTarget(0, -40) over standalone horizontal ScrollView = %v, want horiz", got)
		}
	})
}
