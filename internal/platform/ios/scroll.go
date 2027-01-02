//go:build ios

package ios

import (
	"math"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// Nested scroll views: a drag scrolls the innermost scroll view that can
// move its content the way the finger goes. One at its edge that way lets
// its pan fail, so the scroll views around it take the drag, and those
// wait only for the pans of scroll views inside them that share a pan
// axis, so orthogonal inner scroll views never hold up outer scrolling and
// two views on the same axis never scroll together. Horizontal drags that
// reach an inner scroll view's edge mid-gesture hand off to an enclosing
// horizontal scroll view (scrollhandoff.go).

var (
	selPanRecognizer = sel("panGestureRecognizer")
	selTranslation   = sel("translationInView:")
	selVelocity      = sel("velocityInView:")
	selIsKindOf      = sel("isKindOfClass:")
	selIsDescendant  = sel("isDescendantOfView:")
)

var classZoomPanYield objc.Class

func registerScrollGestures() {
	no := func(objc.ID, objc.SEL, objc.ID) bool { return false }
	classZoomPanYield = register("NsgoZoomPanYield", apple.Class("UIPanGestureRecognizer"),
		[]*objc.Protocol{objc.GetProtocol("UIGestureRecognizerDelegate")}, []objc.MethodDef{
			{Cmd: sel("shouldBeRequiredToFailByGestureRecognizer:"), Fn: zoomPanYieldRequired},
			{Cmd: sel("gestureRecognizerShouldBegin:"), Fn: zoomPanYieldShouldBegin},
			{Cmd: sel("canPreventGestureRecognizer:"), Fn: no},
			{Cmd: sel("canBePreventedByGestureRecognizer:"), Fn: no},
			{Cmd: sel("nsgoZoomPanYielded:"), Fn: zoomPanYielded},
		})
}

// A zooming UIScrollView's pan can stay possible until lift rather than
// ask to begin when it can't move along the drag. Its ancestors would
// wait for it the entire time. A plain pan knows the direction at its
// own native slop, even when the scroll pan never asks. It recognizes
// only to fail its own scroll pan, never to scroll or cancel touches.
func addZoomPanYield(scroll objc.ID) objc.ID {
	r := objc.ID(classZoomPanYield).Send(selAlloc).Send(sel("initWithTarget:action:"), objc.ID(0), objc.SEL(0))
	r.Send(sel("addTarget:action:"), r, sel("nsgoZoomPanYielded:"))
	r.Send(selSetDeleg, r)
	r.Send(sel("setMaximumNumberOfTouches:"), 1)
	r.Send(sel("setCancelsTouchesInView:"), false)
	r.Send(sel("setDelaysTouchesEnded:"), false)
	scroll.Send(sel("addGestureRecognizer:"), r)
	r.Send(selRelease)
	return r
}

func zoomPanYieldRequired(self objc.ID, _ objc.SEL, other objc.ID) bool {
	// UIKit can establish failure dependencies before either recognizer
	// has a translation. Link the two pans without deciding who wins yet.
	s := self.Send(selView)
	return s != 0 && other == s.Send(selPanRecognizer) && anyScrollableAncestor(s, nil)
}

func zoomPanYieldShouldBegin(self objc.ID, _ objc.SEL, r objc.ID) bool {
	return scrollPanYields(self.Send(selView), r, true)
}

// zoomPanYielded fails the scroll view's own pan for this drag. The dependency alone does not: UIKit can leave the pan possible until the finger lifts, as in content zoomed out to fit, and the scroll views around it wait that long.
func zoomPanYielded(self objc.ID, _ objc.SEL, r objc.ID) {
	const stateBegan, statePossible = 1, 0
	s := self.Send(selView)
	if s == 0 || objc.Send[int](r, sel("state")) != stateBegan {
		return
	}
	if pan := s.Send(selPanRecognizer); objc.Send[bool](pan, sel("isEnabled")) && objc.Send[int](pan, sel("state")) == statePossible {
		pan.Send(sel("setEnabled:"), false)
		pan.Send(sel("setEnabled:"), true)
	}
}

func scrollMethods() []objc.MethodDef {
	return []objc.MethodDef{
		{Cmd: sel("gestureRecognizerShouldBegin:"), Fn: scrollPanShouldBegin},
		{Cmd: sel("gestureRecognizer:shouldRequireFailureOfGestureRecognizer:"), Fn: scrollPanWaits},
		{Cmd: selCanBecomeFocused, Fn: scrollCanBecomeFocused},
		{Cmd: sel("didUpdateFocusInContext:withAnimationCoordinator:"), Fn: scrollDidUpdateFocus},
		{Cmd: sel("accessibilityElements"), Fn: accessibilityElements},
	}
}

// scrollPanShouldBegin lets a scroll view's pan begin unless the drag
// goes past its edge and a scroll view around it can move that way, and
// refuses a UINavigationBar's long-press recognizer over custom header views.
func scrollPanShouldBegin(self objc.ID, cmd objc.SEL, r objc.ID) bool {
	if headerBarLongPress(self, r) {
		return false
	}
	if r != self.Send(selPanRecognizer) {
		return apple.SendSuper[bool](self, cmd, r)
	}
	return !scrollPanYields(self, r, false) && apple.SendSuper[bool](self, cmd, r)
}

func scrollPanYields(s, r objc.ID, horizontalOnly bool) bool {
	d := objc.Send[apple.CGPoint](r, selTranslation, s)
	if d == (apple.CGPoint{}) {
		d = objc.Send[apple.CGPoint](r, selVelocity, s)
	}
	if math.Abs(d.Y) > math.Abs(d.X) && !canScroll(s, false, d.Y) {
		for parent := s.Send(selSuperview); parent != 0; parent = parent.Send(selSuperview) {
			if overlay := views[parent]; overlay != nil && overlay.native == parent && overlay.hand != nil && overlay.scrollTarget() != nil {
				return true
			}
		}
	}
	sInfo := scrollPanInfoOf(s)
	return panYieldsToAncestor(d.X, d.Y, horizontalOnly, func(horizontal bool, delta float64) bool {
		return canScroll(s, horizontal, delta)
	}, func(horizontal bool, delta float64) bool {
		orthogonal := !horizontalOnly && !sInfo.pansAlong(horizontal)
		return anyScrollableAncestor(s, func(p objc.ID) bool {
			if orthogonal {
				return scrollPanInfoOf(p).pansAlong(horizontal)
			}
			return canScroll(p, horizontal, delta)
		})
	})
}

func anyScrollableAncestor(s objc.ID, accepts func(objc.ID) bool) bool {
	scrollClass := apple.Class("UIScrollView")
	for p := s.Send(selSuperview); p != 0; p = p.Send(selSuperview) {
		if objc.Send[bool](p, selIsKindOf, scrollClass) && objc.Send[bool](p, sel("isScrollEnabled")) &&
			(accepts == nil || accepts(p)) {
			return true
		}
	}
	return false
}

// scrollPanWaits makes a scroll view's pan wait for the pans of the
// scroll views inside it that share a pan axis, and for the swipe back of
// the screen around it, which fails at once away from the screen's edge:
// an edge drag goes back instead of scrolling.
func scrollPanWaits(self objc.ID, cmd objc.SEL, r, other objc.ID) bool {
	if r == self.Send(selPanRecognizer) {
		inner := other.Send(selView)
		if inner != 0 && inner != self && objc.Send[bool](inner, selIsKindOf, apple.Class("UIScrollView")) &&
			inner.Send(selPanRecognizer) == other && objc.Send[bool](inner, selIsDescendant, self) &&
			scrollSharesPanAxis(scrollPanInfoOf(self), scrollPanInfoOf(inner)) {
			return true
		}
		if inner != 0 && objc.Send[bool](other, selIsKindOf, apple.Class("UIScreenEdgePanGestureRecognizer")) &&
			!isContentPopGesture(other) && objc.Send[bool](self, selIsDescendant, inner) {
			return true
		}
	}
	if objc.Send[bool](objc.ID(apple.Class("UIScrollView")), sel("instancesRespondToSelector:"), cmd) {
		return apple.SendSuper[bool](self, cmd, r, other)
	}
	return false
}

func scrollPanInfoOf(s objc.ID) scrollPanInfo {
	if s == 0 || !objc.Send[bool](s, sel("isScrollEnabled")) {
		return scrollPanInfo{}
	}
	size := objc.Send[apple.CGSize](s, sel("contentSize"))
	in := objc.Send[edgeInsets](s, sel("adjustedContentInset"))
	seen := objc.Send[apple.CGRect](s, selBounds).Size
	info := scrollPanInfo{
		enabled:           true,
		bounces:           objc.Send[bool](s, sel("bounces")),
		alwaysBounceHoriz: objc.Send[bool](s, sel("alwaysBounceHorizontal")),
		alwaysBounceVert:  objc.Send[bool](s, sel("alwaysBounceVertical")),
		contentW:          size.Width,
		contentH:          size.Height,
		insetTop:          in.Top,
		insetLeft:         in.Left,
		insetBottom:       in.Bottom,
		insetRight:        in.Right,
		viewportW:         seen.Width,
		viewportH:         seen.Height,
	}
	if v := scrollView(s); v != nil {
		info.nsgoScroll = true
		info.noScroll = v.sc.config.Behavior.NoScroll
		info.horizontal = v.sc.config.Horizontal
		info.zooms = v.sc.config.Zooms()
		info.hasRefreshControl = v.sc.refresh != 0
	} else {
		if classTextView != 0 && objc.Send[bool](s, selIsKindOf, classTextView) {
			info.textView = true
		}
		if !onTV() && objc.Send[bool](s, sel("respondsToSelector:"), sel("refreshControl")) {
			info.hasRefreshControl = s.Send(sel("refreshControl")) != 0
		}
	}
	return info
}

// canScroll reports whether s can move its content as a finger moves by
// delta along the chosen axis.
func canScroll(s objc.ID, horizontal bool, delta float64) bool {
	if s == 0 || !objc.Send[bool](s, sel("isScrollEnabled")) {
		return false
	}
	if v := scrollView(s); v != nil {
		if v.sc.config.Behavior.NoScroll || (!v.sc.config.Zooms() && v.sc.config.Horizontal != horizontal) {
			return false
		}
	} else if horizontal && classTextView != 0 && objc.Send[bool](s, selIsKindOf, classTextView) {
		return false
	}
	at := objc.Send[apple.CGPoint](s, selContentOffset)
	size := objc.Send[apple.CGSize](s, sel("contentSize"))
	in := objc.Send[edgeInsets](s, sel("adjustedContentInset"))
	seen := objc.Send[apple.CGRect](s, selBounds).Size
	if horizontal {
		return scrollAxisCanMove(at.X, -in.Left, size.Width+in.Right-seen.Width, delta)
	}
	return scrollAxisCanMove(at.Y, -in.Top, size.Height+in.Bottom-seen.Height, delta)
}
