//go:build darwin && !ios

package macos

import (
	"math"
	"slices"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

// Wheel and trackpad events reach the surface through the responder
// chain. AppKit latches them to the view a scroll began on, past where
// the pointer moved since, so the surface finds the scroll views under
// the pointer itself, picks the one they scroll, as NSH's macOS input
// does, and keeps a scroll on its view. A view of a virtualized list can
// be where AppKit latches a scroll, and what scrolls out of it unmounts:
// the rest of the gesture and its momentum would go to a view in no
// window and be lost, so the window's monitor takes them instead
// (wheelContinues). Presses on a scroll view's
// indicator drag it, and a press that stops a snap is no press.

// wheelGesture is a trackpad scroll gesture under way.
type wheelGesture struct {
	// view is the scroll view it moves, none until a delta finds one.
	view *view
	// total is how far it moved, for its velocity.
	total    driver.Point
	velocity scrollbar.Velocity
	// held is set while it began with fingers resting and has not
	// scrolled yet.
	held bool
	// owned is set once a scroll view of this surface took the gesture.
	owned bool
	// passed is set once a delta found no scroll view to take the gesture, so the rest of it goes to the host around an embedded surface.
	passed bool
	// began keeps a zero-delta phaseBegan event until the first delta decides whether the surface or its host takes the gesture.
	began objc.ID
}

func (g *wheelGesture) clearBegan() {
	if g != nil && g.began != 0 {
		g.began.Send(selRelease)
		g.began = 0
	}
}

// navTouch tracks indirect trackpad touches (NSTouch.normalizedPosition in
// [0, 1] across the trackpad surface) so two-finger navigation swipes follow
// physical finger travel independent of macOS scroll acceleration curves.
type navTouch struct {
	receiving bool
	start     apple.CGPoint
	current   apple.CGPoint
	totalY    float64
}

func (t *navTouch) reset() {
	*t = navTouch{}
}

// navSwipe tracks an unconsumed two-finger horizontal trackpad scroll gesture
// with Chrome-style continuous progress in [0, 1] and release-to-commit
// semantics: pulling past the commit threshold arms the gesture, pulling back
// cancels smoothly, and releasing while armed commits Back or Forward.
// On trackpads delivering NSTouch events, progress is measured from physical
// normalized finger position (matching Chromium's HistorySwiper); touchless
// devices (Magic Mouse, synthetic scroll events) fall back to scrollingDeltaX.
type navSwipe struct {
	active     bool
	rejected   bool
	engaged    bool
	useTouch   bool
	unconsumed bool
	inverted   bool
	dir        int // 0 = back (left edge), 1 = forward (right edge)
	dx, dy     float64
	progress   float32
}

func (n *navSwipe) reset() {
	*n = navSwipe{}
}

const (
	// Touchless (Magic Mouse / synthetic scroll) thresholds in points.
	navSwipeEngage          = 8.0
	navSwipeCommit          = 120.0
	navSwipeMaxProgress     = 1.0
	navSwipeHorizontalRatio = 1.3
	navSwipeVerticalReject  = 16.0

	// Indirect trackpad NSTouch.normalizedPosition [0, 1] thresholds aligned
	// with Chromium's chrome_render_widget_host_view_mac_history_swiper.mm.
	navSwipeTouchEngage        = 0.002
	navSwipeTouchCommit        = 0.08
	navSwipeTouchVerticalMax   = 0.24
	navSwipeTouchVerticalLower = 0.01
	navSwipeTouchVerticalRatio = 1.3

	nsTouchPhaseTouching = uint(1<<0 | 1<<1 | 1<<2)
	nsTouchPhaseAny      = ^uint(0)
)

// wheels is what a surface's wheel events are doing.
type wheels struct {
	gesture *wheelGesture
	// touch tracks live indirect trackpad touches across scrollWheel: phases.
	touch navTouch
	// nav tracks two-finger horizontal navigation swipes from scrollWheel: and NSTouch.
	nav navSwipe
	// navSwipeEnabledOverride lets unit tests override NSEvent.isSwipeTrackingFromScrollEventsEnabled.
	navSwipeEnabledOverride *bool
	// momentum is the view the system's momentum after a gesture goes to.
	momentum *view
	// momentumSwallowed is set when a gesture the surface took ended in a snap, spring back or unmounted view, so the system's momentum for that gesture is dropped rather than passed on to an enclosing host.
	momentumSwallowed bool
	// latch is the view mouse wheel notches go to while they come within
	// wheelLatch of last along the same axis and the pointer is over it.
	latch      *view
	horizontal bool
	last       time.Duration
	// chain is the scroll views an event is over, innermost first.
	chain []*view
	// taker is the view with OnWheel a gesture and its momentum go to.
	taker *view
	// undecided is a gesture that began without moving, over a view whose
	// WheelActivation tells by the way it moves: its first move asks.
	undecided bool
}

// alive reports whether v is a scroll view still mounted.
func (s *surface) alive(v *view) bool {
	return v != nil && v.sc != nil && int(v.id) < len(s.views) && s.views[v.id] == v
}

// scrollWheel routes a wheel or trackpad event, which reaches any of
// the surface's views, to the scroll views under the pointer.
func scrollWheel(self objc.ID, cmd objc.SEL, event objc.ID) {
	v := views[self]
	if v == nil || v.surface == nil || v.surface.engine == nil {
		apple.Super(self, cmd, event)
		return
	}
	s := v.surface
	defer s.measuring(true)()
	if s.wheelTaken(event) {
		s.trackNavSwipe(event, true)
		return
	}
	if in := s.multilineInputAt(v, event); in != nil && in.shouldConsumeWheel(s, event) {
		s.trackNavSwipe(event, true)
		in.sendWheelToHost(cmd, event)
		return
	}
	s.wheels.chain = s.scrollsAt(event)
	taken := s.wheelEvent(event)
	owned := s.wheels.gesture != nil && s.wheels.gesture.owned
	s.trackNavSwipe(event, owned)
	if !taken {
		// What no view takes goes to the host's views around the surface.
		s.forwardScroll(cmd, event)
	}
}

// inputScrollWheel routes a wheel or trackpad event arriving at a multiline
// input's NSTextView ahead of its plain NSScrollView (leaving NSScrollView
// unsubclassed so AppKit's responsive trackpad scrolling stays intact): events
// the input can consume go to its NSScrollView, while events on a
// non-overflowing input, at an edge in that direction, or along the horizontal
// axis bubble to enclosing scroll views.
func inputScrollWheel(self objc.ID, cmd objc.SEL, event objc.ID) {
	v := views[self]
	if v == nil || v.input == nil || v.surface == nil || v.surface.engine == nil {
		apple.Super(self, cmd, event)
		return
	}
	in := v.input
	s := v.surface
	defer s.measuring(true)()
	if s.wheelTaken(event) {
		s.trackNavSwipe(event, true)
		return
	}
	if in.shouldConsumeWheel(s, event) {
		s.trackNavSwipe(event, true)
		in.sendWheelToHost(cmd, event)
		return
	}
	s.wheels.chain = s.scrollsAt(event)
	taken := s.wheelEvent(event)
	owned := s.wheels.gesture != nil && s.wheels.gesture.owned
	s.trackNavSwipe(event, owned)
	if !taken {
		s.forwardScroll(cmd, event)
	}
}

func (s *surface) swipeTrackingEnabled() bool {
	if s.wheels.navSwipeEnabledOverride != nil {
		return *s.wheels.navSwipeEnabledOverride
	}
	return objc.Send[bool](objc.ID(apple.Class("NSEvent")), sel("isSwipeTrackingFromScrollEventsEnabled"))
}

func (s *surface) cancelNavSwipe() {
	nav := &s.wheels.nav
	if nav.engaged && s.engine != nil {
		s.engine.Dispatch(driver.Event{
			Kind:     driver.EventSwipeNav,
			Phase:    driver.GestureCancelled,
			Index:    nav.dir,
			Value:    0,
			Finished: false,
		})
	}
	nav.reset()
}

func (s *surface) finishNavSwipe(phase uint) {
	nav := &s.wheels.nav
	if !nav.active {
		nav.reset()
		return
	}
	if nav.engaged && s.engine != nil {
		committed := phase&phaseCancelled == 0 && nav.progress >= 1.0
		outPhase := driver.GestureEnded
		if phase&phaseCancelled != 0 {
			outPhase = driver.GestureCancelled
		}
		dir := nav.dir
		prog := nav.progress
		if !committed && outPhase == driver.GestureCancelled {
			prog = 0
		}
		nav.reset()
		s.engine.Dispatch(driver.Event{
			Kind:     driver.EventSwipeNav,
			Phase:    outPhase,
			Index:    dir,
			Value:    prog,
			Finished: committed,
		})
		if committed {
			if dir == 0 {
				s.engine.Dispatch(driver.Event{Kind: driver.EventBack})
			} else {
				s.engine.Dispatch(driver.Event{Kind: driver.EventForward})
			}
		}
		return
	}
	nav.reset()
}

// averageTouchPosition returns the mean NSTouch.normalizedPosition and count
// of touches in event matching phase.
func averageTouchPosition(event objc.ID, phase uint) (apple.CGPoint, int) {
	touches := event.Send(sel("touchesMatchingPhase:inView:"), phase, objc.ID(0))
	if touches == 0 {
		return apple.CGPoint{}, 0
	}
	all := touches.Send(sel("allObjects"))
	if all == 0 {
		return apple.CGPoint{}, 0
	}
	n := int(objc.Send[uint](all, sel("count")))
	if n == 0 {
		return apple.CGPoint{}, 0
	}
	var sumX, sumY float64
	for i := range n {
		touch := all.Send(sel("objectAtIndex:"), uint(i))
		pos := objc.Send[apple.CGPoint](touch, sel("normalizedPosition"))
		sumX += pos.X
		sumY += pos.Y
	}
	return apple.CGPoint{X: sumX / float64(n), Y: sumY / float64(n)}, n
}

func touchesBegan(self objc.ID, cmd objc.SEL, event objc.ID) {
	v := views[self]
	if v == nil || v.surface == nil || v.surface.embedded {
		apple.Super(self, cmd, event)
		return
	}
	s := v.surface
	pos, count := averageTouchPosition(event, nsTouchPhaseAny)
	if count == 0 {
		return
	}
	s.handleTouchBegan(pos, count)
}

func touchesMoved(self objc.ID, cmd objc.SEL, event objc.ID) {
	v := views[self]
	if v == nil || v.surface == nil || v.surface.embedded {
		apple.Super(self, cmd, event)
		return
	}
	s := v.surface
	pos, count := averageTouchPosition(event, nsTouchPhaseAny)
	if count == 0 {
		return
	}
	s.handleTouchMoved(pos)
}

func touchesEnded(self objc.ID, cmd objc.SEL, event objc.ID) {
	v := views[self]
	if v == nil || v.surface == nil || v.surface.embedded {
		apple.Super(self, cmd, event)
		return
	}
	s := v.surface
	pos, count := averageTouchPosition(event, nsTouchPhaseAny)
	remPos, remCount := averageTouchPosition(event, nsTouchPhaseTouching)
	s.handleTouchEnded(pos, count, remPos, remCount)
}

func touchesCancelled(self objc.ID, cmd objc.SEL, event objc.ID) {
	v := views[self]
	if v == nil || v.surface == nil || v.surface.embedded {
		apple.Super(self, cmd, event)
		return
	}
	v.surface.handleTouchCancelled()
}

func (s *surface) handleTouchBegan(pos apple.CGPoint, count int) {
	t := &s.wheels.touch
	t.receiving = true
	// If a third finger joins an active two-finger swipe (e.g. transitioning
	// into a system three-finger gesture), cancel cleanly rather than jumping.
	if s.wheels.nav.engaged && count >= 3 {
		s.cancelNavSwipe()
		s.wheels.nav.rejected = true
	}
	t.start = pos
	t.current = pos
	t.totalY = 0
}

func (s *surface) handleTouchMoved(pos apple.CGPoint) {
	t := &s.wheels.touch
	if !t.receiving {
		t.receiving = true
		t.start = pos
		t.current = pos
		t.totalY = 0
		return
	}
	t.totalY += math.Abs(pos.Y - t.current.Y)
	t.current = pos
	s.updateNavSwipeFromTouch()
}

func (s *surface) handleTouchEnded(pos apple.CGPoint, count int, remPos apple.CGPoint, remCount int) {
	t := &s.wheels.touch
	if t.receiving && count > 0 {
		t.totalY += math.Abs(pos.Y - t.current.Y)
		t.current = pos
	}
	nav := &s.wheels.nav
	if nav.active && !nav.rejected && nav.useTouch && nav.engaged {
		dx := t.current.X - t.start.X
		if navSwipeTouchShouldCancel(dx, t.totalY) {
			s.cancelNavSwipe()
		} else {
			nav.progress = navSwipeTouchProgress(dx, nav.dir, nav.inverted)
			s.finishNavSwipe(phaseEnded)
		}
	}
	if remCount > 0 {
		t.receiving = true
		t.start = remPos
		t.current = remPos
		t.totalY = 0
	} else {
		t.reset()
	}
}

func (s *surface) handleTouchCancelled() {
	s.wheels.touch.reset()
	if s.wheels.nav.active && s.wheels.nav.useTouch {
		s.finishNavSwipe(phaseCancelled)
	}
}

func (s *surface) updateNavSwipeFromTouch() {
	nav := &s.wheels.nav
	t := &s.wheels.touch
	if s.embedded || s.engine == nil || !nav.active || nav.rejected || !nav.useTouch || !t.receiving {
		return
	}
	dx := t.current.X - t.start.X
	if navSwipeTouchShouldCancel(dx, t.totalY) {
		s.cancelNavSwipe()
		nav.rejected = true
		return
	}
	if !nav.engaged {
		if !nav.unconsumed || math.Abs(dx) < navSwipeTouchEngage {
			return
		}
		nav.engaged = true
		nav.dir = navSwipeTouchDirection(dx, nav.inverted)
		nav.progress = navSwipeTouchProgress(dx, nav.dir, nav.inverted)
		s.engine.Dispatch(driver.Event{
			Kind:  driver.EventSwipeNav,
			Phase: driver.GestureBegan,
			Index: nav.dir,
			Value: nav.progress,
		})
		return
	}
	nav.progress = navSwipeTouchProgress(dx, nav.dir, nav.inverted)
	s.engine.Dispatch(driver.Event{
		Kind:  driver.EventSwipeNav,
		Phase: driver.GestureChanged,
		Index: nav.dir,
		Value: nav.progress,
	})
}

// trackNavSwipe observes trackpad scrollWheel phases after scroll/wheel routing,
// emitting continuous EventSwipeNav progress while fingers move and committing
// EventBack or EventForward on release when progress >= 1.0.
func (s *surface) trackNavSwipe(event objc.ID, owned bool) {
	if s.embedded || s.engine == nil {
		return
	}
	phase := objc.Send[uint](event, sel("phase"))
	momentum := objc.Send[uint](event, sel("momentumPhase"))
	nav := &s.wheels.nav
	// Never trigger navigation during momentum or non-trackpad notched wheel events.
	if momentum != 0 || phase == 0 {
		return
	}
	if phase&phaseMayBegin != 0 {
		s.cancelNavSwipe()
		return
	}
	if phase&phaseBegan != 0 {
		s.cancelNavSwipe()
		if !objc.Send[bool](event, sel("hasPreciseScrollingDeltas")) || !s.swipeTrackingEnabled() {
			nav.rejected = true
			return
		}
		nav.active = true
		nav.inverted = objc.Send[bool](event, sel("isDirectionInvertedFromDevice"))
		nav.useTouch = s.wheels.touch.receiving
	}
	if phase&(phaseEnded|phaseCancelled) != 0 {
		s.finishNavSwipe(phase)
		return
	}
	if !nav.active || nav.rejected {
		return
	}
	if owned {
		s.cancelNavSwipe()
		nav.rejected = true
		return
	}
	sdx := objc.Send[float64](event, sel("scrollingDeltaX"))
	sdy := objc.Send[float64](event, sel("scrollingDeltaY"))
	if sdx == 0 && sdy == 0 {
		return
	}
	if nav.useTouch && s.wheels.touch.receiving {
		if !nav.engaged && math.Abs(sdy) > math.Abs(sdx) {
			return
		}
		nav.unconsumed = true
		s.updateNavSwipeFromTouch()
		return
	}
	nav.unconsumed = true
	nav.dx += sdx
	nav.dy += sdy
	adx, ady := math.Abs(nav.dx), math.Abs(nav.dy)

	if !nav.engaged {
		if ady >= navSwipeVerticalReject && ady > adx {
			nav.rejected = true
			return
		}
		if adx < navSwipeEngage || adx < ady*navSwipeHorizontalRatio {
			return
		}
		nav.engaged = true
		if nav.dx > 0 {
			nav.dir = 0 // back (left edge)
		} else {
			nav.dir = 1 // forward (right edge)
		}
		nav.progress = navSwipeProgress(nav.dx, nav.dir)
		s.engine.Dispatch(driver.Event{
			Kind:  driver.EventSwipeNav,
			Phase: driver.GestureBegan,
			Index: nav.dir,
			Value: nav.progress,
		})
		return
	}

	nav.progress = navSwipeProgress(nav.dx, nav.dir)
	s.engine.Dispatch(driver.Event{
		Kind:  driver.EventSwipeNav,
		Phase: driver.GestureChanged,
		Index: nav.dir,
		Value: nav.progress,
	})
}

func navSwipeProgress(dx float64, dir int) float32 {
	signed := dx
	if dir == 1 {
		signed = -dx
	}
	if signed <= 0 {
		return 0
	}
	p := signed / navSwipeCommit
	if p > navSwipeMaxProgress {
		p = navSwipeMaxProgress
	}
	return float32(p)
}

func navSwipeTouchDirection(dx float64, inverted bool) int {
	if (dx > 0) == inverted {
		return 0 // back (left edge)
	}
	return 1 // forward (right edge)
}

func navSwipeTouchProgress(dx float64, dir int, inverted bool) float32 {
	signed := dx
	if dir == 0 {
		signed = -signed
	}
	if inverted {
		signed = -signed
	}
	if signed <= 0 {
		return 0
	}
	p := signed / navSwipeTouchCommit
	if p > navSwipeMaxProgress {
		p = navSwipeMaxProgress
	}
	return float32(p)
}

func navSwipeTouchShouldCancel(dx, totalY float64) bool {
	adx := math.Abs(dx)
	if totalY > 2*adx {
		return true
	}
	if totalY*navSwipeTouchVerticalRatio > adx && totalY > navSwipeTouchVerticalLower {
		return true
	}
	if totalY > navSwipeTouchVerticalMax {
		return true
	}
	return false
}

func (in *input) clearPendingBegan() {
	if in != nil && in.pendingBegan != 0 {
		in.pendingBegan.Send(selRelease)
		in.pendingBegan = 0
	}
}

// sendWheelToHost hands event to the multiline input's plain NSScrollView,
// replaying any deferred zero-delta phaseBegan event first so AppKit's
// trackpad tracking loop processes the gesture in order.
func (in *input) sendWheelToHost(cmd objc.SEL, event objc.ID) {
	if saved := in.pendingBegan; saved != 0 {
		in.pendingBegan = 0
		app := nsApp()
		app.Send(sel("postEvent:atStart:"), event, true)
		in.host.Send(cmd, saved)
		saved.Send(selRelease)
		const scrollWheelMask = uint64(1 << 22)
		mode := apple.NSString("kCFRunLoopDefaultMode")
		past := objc.ID(apple.Class("NSDate")).Send(sel("distantPast"))
		if app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), scrollWheelMask, past, mode, false) == event {
			app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), scrollWheelMask, past, mode, true)
			in.host.Send(cmd, event)
		}
		return
	}
	in.host.Send(cmd, event)
}

// multilineInputAt returns the innermost multiline input over event's pointer
// (or enclosing v) ahead of any scroll view, or nil when none applies.
func (s *surface) multilineInputAt(v *view, event objc.ID) *input {
	for p := v.up; p != nil; p = p.up {
		if p.input != nil && p.input.multiline && p.input.host != 0 {
			return p.input
		}
		if p.sc != nil {
			break
		}
	}
	for _, hit := range s.viewsAt(event) {
		if hit.sc != nil {
			break
		}
		if hit.input != nil && hit.input.multiline && hit.input.host != 0 {
			return hit.input
		}
	}
	return nil
}

// wheelLatched reports whether an enclosing scroll view currently holds a
// mouse-wheel latch along horizontal at time at for event's pointer location.
func (s *surface) wheelLatched(event objc.ID, horizontal bool, at time.Duration) bool {
	w := &s.wheels
	v := w.latch
	return s.alive(v) && w.horizontal == horizontal && at-w.last < wheelLatch && slices.Contains(s.scrollsAt(event), v)
}

// shouldConsumeWheel reports whether multiline input in should consume event
// rather than letting it bubble to an enclosing scroll view.
func (in *input) shouldConsumeWheel(s *surface, event objc.ID) bool {
	if in == nil || !in.multiline || in.host == 0 || in.field == 0 {
		return false
	}
	if in.text() != "" {
		if clip := in.host.Send(sel("contentView")); clip != 0 {
			clipH := objc.Send[apple.CGRect](clip, selBounds).Size.Height
			docFrame := objc.Send[apple.CGRect](in.field, selFrame)
			if docFrame.Size.Height <= clipH+0.5 {
				ensureTextLayout(in.field)
			}
		}
	}
	offset, maxY := in.scrollMetrics()
	if maxY > 0.5 {
		if clip := in.host.Send(sel("contentView")); clip != 0 {
			clipH := objc.Send[apple.CGRect](clip, selBounds).Size.Height
			docFrame := objc.Send[apple.CGRect](in.field, selFrame)
			if needH := clipH + float64(maxY); docFrame.Size.Height < needH {
				in.field.Send(sel("setFrameSize:"), apple.CGSize{Width: docFrame.Size.Width, Height: needH})
			}
		}
	}
	dx := -objc.Send[float64](event, sel("scrollingDeltaX"))
	dy := -objc.Send[float64](event, sel("scrollingDeltaY"))
	phase, momentum := objc.Send[uint](event, sel("phase")), objc.Send[uint](event, sel("momentumPhase"))
	outerLatched := false
	if phase == 0 && momentum == 0 {
		outerLatched = s.wheelLatched(event, math.Abs(dx) > math.Abs(dy), eventTime(event))
	}
	consume := decideInputWheel(&in.wheelState, float64(offset.Y), float64(maxY), dx, dy, phase, momentum, outerLatched)
	if consume {
		s.endGesture(false)
		s.wheels.latch = nil
		return true
	}
	if momentum == 0 && phase&phaseBegan != 0 && dx == 0 && dy == 0 && maxY > 0.5 {
		in.clearPendingBegan()
		in.pendingBegan = event.Send(sel("retain"))
	} else if momentum != 0 || phase == 0 || phase&(phaseMayBegin|phaseEnded|phaseCancelled) != 0 || in.wheelState == inputWheelPassed {
		in.clearPendingBegan()
	}
	return false
}

// forwardScroll passes a scroll event this surface did not take up the responder chain past its root view, so an enclosing host view scrolls.
func (s *surface) forwardScroll(cmd objc.SEL, event objc.ID) {
	if s.native == 0 {
		return
	}
	if next := s.native.Send(sel("nextResponder")); next != 0 {
		next.Send(cmd, event)
	}
}

// hostScrolls reports whether a responder enclosing an embedded surface scrolls along the horizontal or vertical axis: an enclosing NSScrollView whose document overflows its visible area along that axis, an enclosing NSGo scroll view along that axis, or a custom host responder overriding scrollWheel:.
func (s *surface) hostScrolls(horizontal bool) bool {
	if !s.embedded || s.native == 0 {
		return false
	}
	scrollSel := sel("scrollWheel:")
	scrollViewClass := objc.ID(apple.Class("NSScrollView"))
	clipViewClass := objc.ID(apple.Class("NSClipView"))
	windowClass := objc.ID(apple.Class("NSWindow"))
	for r := s.native.Send(sel("nextResponder")); r != 0; r = r.Send(sel("nextResponder")) {
		if v := views[r]; v != nil {
			if v.sc != nil && !v.sc.config.Behavior.NoScroll && v.along(horizontal) {
				return true
			}
			continue
		}
		if objc.Send[bool](r, sel("isKindOfClass:"), scrollViewClass) {
			if clip := r.Send(sel("contentView")); clip != 0 {
				doc := objc.Send[apple.CGRect](clip, sel("documentRect"))
				vis := objc.Send[apple.CGRect](clip, sel("documentVisibleRect"))
				if horizontal {
					if doc.Size.Width > vis.Size.Width+0.5 {
						return true
					}
				} else if doc.Size.Height > vis.Size.Height+0.5 {
					return true
				}
			}
			if objc.ID(scrollViewClass).Send(sel("instanceMethodForSelector:"), scrollSel) != r.Send(sel("methodForSelector:"), scrollSel) {
				return true
			}
			continue
		}
		if objc.Send[bool](r, sel("isKindOfClass:"), clipViewClass) {
			continue
		}
		isWin := objc.Send[bool](r, sel("isKindOfClass:"), windowClass)
		if hostOverridesScrollWheel(r, scrollSel) {
			return true
		}
		if isWin {
			break
		}
	}
	return false
}

func hostOverridesScrollWheel(r objc.ID, scrollSel objc.SEL) bool {
	imp := r.Send(sel("methodForSelector:"), scrollSel)
	if imp == 0 {
		return false
	}
	for _, name := range []string{"NSResponder", "NSView", "NSWindow", "NSViewController", "NSWindowController", "NSApplication"} {
		if cls := apple.Class(name); cls != 0 && objc.ID(cls).Send(sel("instanceMethodForSelector:"), scrollSel) == imp {
			return false
		}
	}
	return true
}

// wheelStarts reports whether a wheel event looks for a view to scroll,
// which AppKit's hit testing finds: a gesture beginning or a wheel no
// view under the pointer latches.
func (s *surface) wheelStarts(event objc.ID) bool {
	phase, momentum := objc.Send[uint](event, sel("phase")), objc.Send[uint](event, sel("momentumPhase"))
	switch {
	case momentum != 0:
		return false
	case phase != 0:
		return phase&(phaseBegan|phaseMayBegin) != 0
	}
	latch := s.wheels.latch
	return !s.alive(latch) || eventTime(event)-s.wheels.last >= wheelLatch || !slices.Contains(s.scrollsAt(event), latch)
}

// wheelContinues reports whether an event of the phases carries on a
// scroll that has its view, so that it needs neither AppKit's routing nor
// the chain.
func (s *surface) wheelContinues(phase, momentum uint) bool {
	w := &s.wheels
	if momentum != 0 {
		return w.momentumSwallowed || s.alive(w.momentum)
	}
	g := w.gesture
	if g == nil {
		return false
	}
	if g.passed {
		return phase&(phaseEnded|phaseCancelled) != 0
	}
	return phase&(phaseEnded|phaseCancelled) != 0 || phase&phaseChanged != 0 && !g.held && s.alive(g.view)
}

// wheelEvent follows a wheel or trackpad event over the chain's views,
// and reports whether one took it.
func (s *surface) wheelEvent(event objc.ID) bool {
	// AppKit's deltas move the content; ours move the offset.
	dx := -driver.Points(objc.Send[float64](event, sel("scrollingDeltaX")))
	dy := -driver.Points(objc.Send[float64](event, sel("scrollingDeltaY")))
	phase, momentum := objc.Send[uint](event, sel("phase")), objc.Send[uint](event, sel("momentumPhase"))
	at := eventTime(event)
	switch {
	case momentum != 0:
		return s.momentumEvent(momentum, dx, dy, at)
	case phase == 0:
		dx, dy = wheelPoints(dx, dy, objc.Send[bool](event, sel("hasPreciseScrollingDeltas")))
		return s.wheelStep(dx, dy, at)
	}
	return s.gestureEvent(event, phase, dx, dy, at)
}

// wheelPoints returns a wheel event's deltas in points: a mouse wheel's lines count wheelLine each, while a trackpad's and a smooth wheel's precise deltas are points already.
func wheelPoints(dx, dy driver.Points, precise bool) (driver.Points, driver.Points) {
	if precise {
		return dx, dy
	}
	return dx * wheelLine, dy * wheelLine
}

// scrollTarget returns the innermost scroll view of the chain that can
// move by (dx, dy): nested views fall through to outer ones at their
// edges. Views along the wheel's axis take it, so a vertical wheel over
// a carousel scrolls the page around it, as in browsers; horizontal views
// take vertical wheels only where nothing around scrolls vertically.
func (s *surface) scrollTarget(dx, dy driver.Points) *view {
	horizontal := abs(dx) > abs(dy)
	along := s.hostScrolls(horizontal)
	for _, v := range s.wheels.chain {
		along = along || v.along(horizontal)
	}
	for _, v := range s.wheels.chain {
		if (v.along(horizontal) || (!horizontal && !along)) && v.canScroll(dx, dy) {
			return v
		}
	}
	return nil
}

// gestureTarget returns the view a trackpad gesture by (dx, dy) moves: scrollTarget's, else, at the edges, the innermost along the gesture that bounces, which stretches as on macOS unless an enclosing host view scrolls along that axis.
func (s *surface) gestureTarget(dx, dy driver.Points) *view {
	if v := s.scrollTarget(dx, dy); v != nil {
		return v
	}
	if s.hostScrolls(abs(dx) > abs(dy)) {
		return nil
	}
	for _, v := range s.wheels.chain {
		if v.canBounce(dx, dy) {
			return v
		}
	}
	return nil
}

// wheelStep follows a mouse wheel's notch, or a precise scroll outside a
// gesture, of (dx, dy) points, and reports whether a view took it. One
// scroll stays on its view while the pointer is over it, as in browsers:
// an inner view passing under the pointer does not take it over, and its
// view reaching an edge does not hand the rest to an outer one.
func (s *surface) wheelStep(dx, dy driver.Points, at time.Duration) bool {
	if dx == 0 && dy == 0 {
		return true
	}
	w := &s.wheels
	horizontal := abs(dx) > abs(dy)
	v := w.latch
	if !s.alive(v) || w.horizontal != horizontal || at-w.last >= wheelLatch || !slices.Contains(w.chain, v) {
		v = s.scrollTarget(dx, dy)
	}
	if v == nil {
		w.latch = nil
		return false
	}
	w.latch, w.horizontal, w.last = v, horizontal, at
	v.wheelBy(dx, dy, at)
	return true
}

// gestureEvent follows a trackpad gesture's event in phase, and reports whether the surface took it.
func (s *surface) gestureEvent(event objc.ID, phase uint, dx, dy driver.Points, at time.Duration) bool {
	w := &s.wheels
	if phase&phaseMayBegin != 0 {
		// Fingers resting on the trackpad stop what moves; lifting them
		// without scrolling ends that, as phaseCancelled.
		s.endMomentum()
		s.endGesture(false)
		if len(w.chain) == 0 {
			return false
		}
		v := w.chain[0]
		v.wheelBegin()
		w.gesture = &wheelGesture{view: v, held: true}
		w.gesture.velocity.Add(at, driver.Point{})
		return !s.embedded
	}
	if phase&phaseBegan != 0 {
		s.endMomentum()
		if w.gesture == nil || !w.gesture.held {
			s.endGesture(false)
			if len(w.chain) == 0 {
				w.gesture = &wheelGesture{passed: true}
				return false
			}
			w.gesture = &wheelGesture{}
			w.gesture.velocity.Add(at, driver.Point{})
		}
		if dx == 0 && dy == 0 {
			w.gesture.clearBegan()
			if s.embedded {
				w.gesture.began = event.Send(sel("retain"))
			}
			return true
		}
	}
	if phase&(phaseBegan|phaseChanged) != 0 {
		g := w.gesture
		if g == nil {
			return s.wheelStep(dx, dy, at) // changes without a beginning: synthesized
		}
		if g.passed {
			return false
		}
		if dx == 0 && dy == 0 {
			return true
		}
		if g.held {
			// After resting fingers the scroll goes where it points: the
			// view they rested on keeps it only if it scrolls that way.
			if s.gestureTarget(dx, dy) == g.view {
				g.held = false
				g.owned = true
				g.clearBegan()
			} else {
				began := g.began
				g.began = 0
				s.endGesture(false)
				g = &wheelGesture{began: began}
				g.velocity.Add(at, driver.Point{})
				w.gesture = g
			}
		}
		if !s.alive(g.view) {
			g.view = s.gestureTarget(dx, dy)
			if g.view == nil {
				if g.owned {
					return true
				}
				g.passed = true
				if g.began != 0 {
					saved := g.began
					g.began = 0
					if s.native.Send(sel("enclosingScrollView")) != 0 {
						// Post this first delta event at the front of NSApp's queue so an enclosing NSScrollView's tracking loop (entered from saved) sees it in order before later phaseChanged and phaseEnded events.
						app := nsApp()
						app.Send(sel("postEvent:atStart:"), event, true)
						s.forwardScroll(sel("scrollWheel:"), saved)
						saved.Send(selRelease)
						// If a responder ahead of NSScrollView handled saved without entering a tracking loop, dequeue event back and forward it now.
						const scrollWheelMask = uint64(1 << 22)
						mode := apple.NSString("kCFRunLoopDefaultMode")
						past := objc.ID(apple.Class("NSDate")).Send(sel("distantPast"))
						if app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), scrollWheelMask, past, mode, false) == event {
							app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), scrollWheelMask, past, mode, true)
							return false
						}
						// The host's tracking loop consumed the gesture through phaseEnded.
						if w.gesture == g {
							w.gesture = nil
						}
						return true
					}
					s.forwardScroll(sel("scrollWheel:"), saved)
					saved.Send(selRelease)
					return false
				}
				return false
			}
			g.owned = true
			g.clearBegan()
			g.view.wheelBegin()
		}
		g.owned = true
		g.total.X, g.total.Y = g.total.X+dx, g.total.Y+dy
		g.velocity.Add(at, g.total)
		g.view.wheelBy(dx, dy, at)
		return true
	}
	if phase&(phaseEnded|phaseCancelled) != 0 {
		g := w.gesture
		if g == nil {
			return false
		}
		if g.passed {
			g.clearBegan()
			w.gesture = nil
			return false
		}
		held, owned := g.held, g.owned
		g.velocity.Add(at, g.total)
		v := s.endGesture(!held && phase&phaseEnded != 0)
		if owned {
			if v != nil {
				w.momentum = v
			} else {
				w.momentumSwallowed = true
			}
			return true
		}
		// A held gesture in an embedded view forwarded phaseMayBegin to the host too, so pass the matching phaseCancelled on as well.
		return !(s.embedded && held)
	}
	return true
}

// endGesture ends the trackpad gesture under way, let go at its velocity
// when released, else at rest, and returns the view it moved.
func (s *surface) endGesture(released bool) *view {
	g := s.wheels.gesture
	s.wheels.gesture = nil
	if g == nil {
		return nil
	}
	g.clearBegan()
	if !s.alive(g.view) {
		return nil
	}
	var vx, vy float32
	if released {
		vx, vy = g.velocity.Speed()
	}
	g.view.wheelEnd(vx, vy)
	return g.view
}

// momentumEvent follows the system's momentum after a gesture, which goes to the gesture's view, and reports whether the surface took it.
func (s *surface) momentumEvent(phase uint, dx, dy driver.Points, at time.Duration) bool {
	w := &s.wheels
	if w.momentumSwallowed {
		if phase&(phaseEnded|phaseCancelled) != 0 {
			w.momentumSwallowed = false
		}
		return true
	}
	v := w.momentum
	if !s.alive(v) {
		w.momentum = nil
		return false
	}
	if phase&phaseBegan != 0 && !v.momentumBegin() {
		w.momentum = nil // it springs back or snaps instead
		w.momentumSwallowed = phase&(phaseEnded|phaseCancelled) == 0
		return true
	}
	if phase&(phaseBegan|phaseChanged) != 0 && (dx != 0 || dy != 0) {
		v.momentumBy(dx, dy, at)
	}
	if phase&(phaseEnded|phaseCancelled) != 0 {
		s.endMomentum()
	}
	return true
}

// endMomentum ends the system's momentum on its view: it ended, or the
// fingers touched the trackpad again.
func (s *surface) endMomentum() {
	v := s.wheels.momentum
	s.wheels.momentum = nil
	s.wheels.momentumSwallowed = false
	if s.alive(v) {
		v.momentumEnd()
	}
}

// Presses on scroll views.

// thumbDrag is the mouse dragging a scroll view's indicator.
type thumbDrag struct {
	view *view
	from driver.Point // where it was grabbed, in the view
}

// wheelTaken sends a wheel or trackpad event to the view with OnWheel under the pointer, unless a scroll view inside it is there, and reports whether one took it. A notch, and a trackpad gesture's first event, ask the views with OnWheel from the innermost out for their answers, and one that declines passes the event on, as though it had no OnWheel; the rest of a gesture and the system's momentum after it stay on the view that took its first event, or go on with the scroll views when none did.
func (s *surface) wheelTaken(event objc.ID) bool {
	phase, momentum := objc.Send[uint](event, sel("phase")), objc.Send[uint](event, sel("momentumPhase"))
	w := &s.wheels
	precise := phase != 0 || momentum != 0
	if momentum != 0 || phase&(phaseEnded|phaseCancelled) != 0 {
		w.undecided = false
	}
	if momentum == 0 && (phase == 0 || phase&(phaseBegan|phaseMayBegin) != 0 || w.undecided) {
		w.taker, w.undecided = nil, false
		for _, v := range s.viewsAt(event) {
			if v.sc != nil {
				break
			}
			if !driver.TakesWheel(v.events, v.viewProps(), precise) {
				continue
			}
			activation := v.viewProps().WheelActivation
			if phase&phaseMayBegin != 0 && activation.MinHorizontalRatio > 0 {
				// The scroll views around it hear the fingers rest, which stops their glide.
				continue
			}
			if phase&phaseMayBegin != 0 {
				// Resting fingers move nothing: the gesture's first move asks again, and a lift without one ends here.
				w.taker = v
				return true
			}
			ev := s.wheelEventOf(v, event, phase, momentum)
			ev.ID = v.id
			if !activation.Matches(precise, float64(ev.Delta.X), float64(ev.Delta.Y)) {
				if precise && ev.Delta == (driver.Point{}) {
					w.undecided = true
					break
				}
				continue
			}
			if phase != 0 {
				ev.Phase = driver.GestureBegan
			}
			if s.engine.DispatchWheel(ev, apple.KeyDownWait) {
				if phase != 0 {
					w.taker = v
				}
				return true
			}
		}
		return false
	}
	v := w.taker
	if v == nil || int(v.id) >= len(s.views) || s.views[v.id] != v {
		w.taker = nil
		return false
	}
	ev := s.wheelEventOf(v, event, phase, momentum)
	if momentum&(phaseEnded|phaseCancelled) != 0 {
		w.taker = nil
	}
	v.report(ev)
	return true
}

// wheelEventOf is the EventWheel a wheel or trackpad event of the phases makes over v.
func (s *surface) wheelEventOf(v *view, event objc.ID, phase, momentum uint) driver.Event {
	ev := v.pointer(driver.EventWheel, event)
	// AppKit's deltas move the content, as the event's do. Only touch surfaces report phases.
	ev.Delta.X, ev.Delta.Y = wheelPoints(driver.Points(objc.Send[float64](event, sel("scrollingDeltaX"))),
		driver.Points(objc.Send[float64](event, sel("scrollingDeltaY"))), objc.Send[bool](event, sel("hasPreciseScrollingDeltas")))
	ev.Precise = phase != 0 || momentum != 0
	switch {
	case phase&phaseBegan != 0:
		ev.Phase = driver.GestureBegan
	case momentum&(phaseEnded|phaseCancelled) != 0, phase&(phaseEnded|phaseCancelled) != 0:
		// A gesture's end keeps its view for the momentum that may follow.
		ev.Phase = driver.GestureEnded
	default:
		ev.Phase = driver.GestureChanged
	}
	return ev
}

// viewsAt returns the views under a mouse event, innermost first.
func (s *surface) viewsAt(event objc.ID) []*view {
	up := s.native.Send(selSuperview)
	if up == 0 {
		return nil
	}
	loc := eventLocation(event)
	if event.Send(selWindow) == 0 {
		loc = objc.Send[apple.CGPoint](s.window, sel("convertPointFromScreen:"), loc)
	}
	hit := s.hitTestAt(loc, true)
	var out []*view
	for n := hit; n != 0 && n != up; n = n.Send(selSuperview) {
		if v := views[n]; v != nil && v.native == n && int(v.id) < len(s.views) && s.views[v.id] == v {
			out = append(out, v)
		}
	}
	return out
}

// scrollsAt returns the scroll views under a mouse event, innermost first.
func (s *surface) scrollsAt(event objc.ID) []*view {
	up := s.native.Send(selSuperview)
	if up == 0 {
		return nil
	}
	loc := eventLocation(event)
	if event.Send(selWindow) == 0 {
		// A test's wheel event, made in no window, is on the screen.
		loc = objc.Send[apple.CGPoint](s.window, sel("convertPointFromScreen:"), loc)
	}
	hit := s.hitTestAt(loc, true)
	var out []*view
	var seen map[*view]bool
	for n := hit; n != 0 && n != up; {
		if v := views[n]; v != nil && v.native == n && int(v.id) < len(s.views) && s.views[v.id] == v {
			if seen[v] {
				break
			}
			if seen == nil {
				seen = map[*view]bool{}
			}
			seen[v] = true
			if s.alive(v) {
				out = append(out, v)
			} else if tid := v.scrollTarget; tid != 0 && int(tid) < len(s.views) {
				if target := s.views[tid]; target != nil && s.alive(target) && !seen[target] {
					n = target.native
					continue
				}
			}
		}
		n = n.Send(selSuperview)
	}
	return out
}

// pressScrolls follows a left mouse down: a press on a scroll view's
// indicator drags it, and a press that stops a snap after a release is
// no press, as a finger catching a glide on iOS. It reports whether it
// took the press, and the release that follows.
func (s *surface) pressScrolls(event objc.ID) bool {
	s.caught = false
	scrolls := s.scrollsAt(event)
	if len(scrolls) == 0 {
		return false
	}
	loc := eventLocation(event)
	for _, v := range scrolls {
		p := fromWindow(v.native, loc)
		at := driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)}
		if v.grabsThumb(at) {
			s.thumb = &thumbDrag{view: v, from: at}
			v.thumbBegin()
			s.updateCursor(0, 0, loc, true)
			return true
		}
	}
	for _, v := range scrolls {
		s.caught = v.catch() || s.caught
	}
	return s.caught
}

// dragScrolls follows a left mouse drag of a press pressScrolls took.
func (s *surface) dragScrolls(event objc.ID) bool {
	if d := s.thumb; d != nil {
		if s.alive(d.view) {
			loc := eventLocation(event)
			p := fromWindow(d.view.native, loc)
			d.view.thumbMove(driver.Point{X: driver.Points(p.X) - d.from.X, Y: driver.Points(p.Y) - d.from.Y})
		}
		return true
	}
	return s.caught
}

// releaseScrolls follows the left mouse up of a press pressScrolls took.
func (s *surface) releaseScrolls() bool {
	if d := s.thumb; d != nil {
		s.thumb = nil
		if s.alive(d.view) {
			d.view.thumbEnd()
		}
		s.pickHere()
		return true
	}
	caught := s.caught
	s.caught = false
	return caught
}

// forgetScroll drops what the surface's input keeps of scroll view v,
// which goes away.
func (s *surface) forgetScroll(v *view) {
	delete(s.armed, v)
	delete(s.scrollFollows, v)
	v.sc.follow.cancel()
	for i := range v.sc.edges {
		if v.sc.edges[i].holder != 0 {
			v.sc.edges[i].paint.Release()
		}
	}
	w := &s.wheels
	if w.gesture != nil && w.gesture.view == v {
		w.gesture.view = nil
	}
	if w.momentum == v {
		w.momentum = nil
		w.momentumSwallowed = true
	}
	if w.latch == v {
		w.latch = nil
	}
	if s.thumb != nil && s.thumb.view == v {
		s.thumb = nil
	}
}
