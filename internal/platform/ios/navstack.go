//go:build ios

package ios

import (
	"slices"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// Stacks of screens. A UINavigationController shows each stack, with a
// view controller per screen, so its one bar and its pushes, pops and
// swipes back are UIKit's own: the bar stays in place while the screens
// slide, and its items change into the next screen's as the system's do.
//
// The core stays the owner of the stack. The controller asks before it
// pops (NsgoNavController) and reports EventBack instead, and once a batch
// has changed a stack's screens, sync gives the controller the core's.
// Only the swipe back moves the controller first, and settle tells the
// core where it let go.
//
// UIKit takes the view of a covered controller out of the window, which
// would stop a page's videos and web views and cost each pop its return.
// So a controller's own view is a plain host that holds its screen's
// native only while it can be seen, on top or in a transition; a covered
// screen waits hidden in the stack's view, under the controller's (park).

// navStack is a stack's navigation controller.
type navStack struct {
	s    *surface
	view *view
	// holder, in the stack's view, holds nav's view, and bar is nav's bar.
	nav, holder, bar objc.ID
	// screens are the core's, the first at the bottom, and shown the one
	// it last showed. left is a screen the user swiped off that the core
	// has yet to pop.
	screens     []*view
	shown, left *view
	// base is the controller under the first screen of a collapsed split's
	// column, whose back button goes to the column before (split.go), and
	// baseTitle its title.
	base      objc.ID
	baseTitle string
	// moving: UIKit's transition runs, the genth; swiping: a finger drives
	// it; fading: the stack crossfades instead.
	// stale: the screens changed as it did, which sync takes up after it.
	moving, swiping, fading, stale bool
	gen                            int
	// syncing: nav changes its controllers as sync asks.
	syncing  bool
	requests []navRequest
	// gone are the screens the core deleted, shown until they slid off.
	gone []*goneScreen
	// extraTop is what nav adds to its safe area's top to place the bar
	// where the core has it.
	extraTop float64
	// drop is what UIKit leaves above the bar, as from iOS 26 in a sheet; an Apple TV's bar reaches up into the safe area instead, as one under a Dynamic Island does before iOS 26.
	drop driver.Points
	// taller is how much taller the bar is than headerHeights says, as before iOS 26 in a sheet, for a screen with a large title, whose bar navBar.fit does not measure.
	taller driver.Points
	closed bool
	// rehoming: the stack is on its way to another controller (rehome).
	rehoming bool
	// arriving is the screen a slide leaves on top, nil at rest, and behind
	// the color the holder shows around the sliding screens.
	arriving *view
	behind   driver.Color
	// contentPop is nav's iOS 26+ interactiveContentPopGestureRecognizer, and
	// contentPopDeleg the delegate UIKit gave it before navDelegate wrapped it.
	contentPop, contentPopDeleg objc.ID
}

// navRequest is a transition the engine waits for (EventAnimation).
type navRequest struct {
	gen int
	id  uint32
}

// goneScreen is a screen the core deleted while it showed: its controller,
// native and the views its header holds stay as they last drew.
type goneScreen struct {
	screen             *view
	controller, native objc.ID
	wraps              []objc.ID
}

var (
	classNavController, classNavHolder, classScreenController, classScreenView, classNavDelegate objc.Class

	navDelegate objc.ID
	// navStacks finds a stack by its controller, holder or bar, and
	// screenControllers a screen by its controller or its controller's view.
	navStacks         = map[objc.ID]*navStack{}
	screenControllers = map[objc.ID]*view{}

	setAssociated func(object objc.ID, key uintptr, value objc.ID, policy uintptr)
)

func retainAssociated(object objc.ID, key uintptr, value objc.ID) {
	if setAssociated == nil {
		libobjc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		purego.RegisterLibFunc(&setAssociated, libobjc, "objc_setAssociatedObject")
	}
	const retainNonatomic = 1
	setAssociated(object, key, value, retainNonatomic)
}

func registerNavStack() {

	const began, changed = 1, 2
	// asks reports whether a pop comes from the user, whom the core
	// answers, rather than from sync or a swipe back under way.
	asks := func(self objc.ID) *navStack {
		st := navStacks[self]
		if st == nil || st.syncing {
			return nil
		}
		for _, r := range []objc.ID{self.Send(selPopGesture), st.contentPop} {
			if r != 0 {
				if state := objc.Send[int](r, selState); state == began || state == changed {
					return nil
				}
			}
		}
		return st
	}
	classNavController = register("NsgoNavController", apple.Class("UINavigationController"), nil, []objc.MethodDef{
		// The back button, its menu of the screens below, and assistive
		// technology's way back.
		{Cmd: sel("popViewControllerAnimated:"), Fn: func(self objc.ID, cmd objc.SEL, animated bool) objc.ID {
			if st := asks(self); st != nil {
				st.goBack()
				return 0
			}
			return apple.SendSuper[objc.ID](self, cmd, animated)
		}},
		{Cmd: sel("popToViewController:animated:"), Fn: func(self objc.ID, cmd objc.SEL, to objc.ID, animated bool) objc.ID {
			if st := asks(self); st != nil {
				st.goBackTo(to)
				return 0
			}
			return apple.SendSuper[objc.ID](self, cmd, to, animated)
		}},
		// Before iOS 26 a split that collapses pushes the navigation controller of its next column over the screens of the stack in its sidebar. The split's compact column shows that column instead (split.go).
		{Cmd: sel("pushViewController:animated:"), Fn: func(self objc.ID, cmd objc.SEL, c objc.ID, animated bool) {
			if st := navStacks[self]; st != nil && !st.syncing && !hasGlass() && objc.Send[bool](c, sel("isKindOfClass:"), apple.Class("UINavigationController")) {
				return
			}
			apple.SendSuper[objc.ID](self, cmd, c, animated)
		}},
		{Cmd: sel("viewDidLayoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if st := navStacks[self]; st != nil && !st.moving {
				st.measureDrop()
			}
		}},
		{Cmd: sel("popToRootViewControllerAnimated:"), Fn: func(self objc.ID, cmd objc.SEL, animated bool) objc.ID {
			if st := asks(self); st != nil {
				if len(st.screens) > 0 {
					st.goBackTo(st.screens[0].bar.controller)
				}
				return 0
			}
			return apple.SendSuper[objc.ID](self, cmd, animated)
		}},
	})
	classNavHolder = register("NsgoNavHolder", apple.Class("UIView"), nil, []objc.MethodDef{
		{Cmd: sel("didMoveToWindow"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if st := navStacks[self]; st != nil {
				st.joinParent()
				if v := st.live(); v != nil && self.Send(sel("window")) != 0 {
					st.s.layoutBar(v)
				}
			}
		}},
		// The controller's own views take no touches: one that neither the
		// bar nor a screen takes is the stack's.
		{Cmd: sel("hitTest:withEvent:"), Fn: func(self objc.ID, cmd objc.SEL, p apple.CGPoint, event objc.ID) objc.ID {
			hit := apple.SendSuperPointEvent(self, cmd, p, event)
			st := navStacks[self]
			if hit == 0 || st == nil {
				return hit
			}
			if v := st.live(); hit == self || screenControllers[hit] != nil || v != nil && v.bar.hosted &&
				objc.Send[bool](v.bar.host(), selIsDescendant, hit) {
				return 0
			}
			return hit
		}},
	})
	classScreenView = register("NsgoScreenView", apple.Class("UIView"), nil, []objc.MethodDef{
		{Cmd: sel("willMoveToWindow:"), Fn: func(self objc.ID, cmd objc.SEL, window objc.ID) {
			apple.Super(self, cmd, window)
			// UIKit takes a covered screen away as its transition ends; its
			// native stays in the window.
			if v := screenControllers[self]; v != nil && window == 0 && v.bar.stack != nil && v.bar.stack.moving {
				v.bar.stack.park(v)
			}
		}},
	})
	classScreenController = register("NsgoScreenController", apple.Class("UIViewController"), nil, []objc.MethodDef{
		{Cmd: sel("loadView"), Fn: func(self objc.ID, _ objc.SEL) {
			host := objc.ID(classScreenView).Send(selNew)
			self.Send(sel("setView:"), host)
			if v := screenControllers[self]; v != nil {
				screenControllers[host] = v
				v.surface.direct(host)
			}
			host.Send(selRelease)
		}},
		// In the window, just before it is drawn: both screens of a
		// transition go in their controllers' views, which UIKit has put
		// where it moves them from.
		{Cmd: sel("viewIsAppearing:"), Fn: func(self objc.ID, cmd objc.SEL, animated bool) {
			apple.Super(self, cmd, animated)
			if v := screenControllers[self]; v != nil && v.bar.stack != nil {
				v.bar.stack.appearing(v)
			}
		}},
	})
	classNavDelegate = register("NsgoNavDelegate", apple.Class("NSObject"),
		[]*objc.Protocol{objc.GetProtocol("UINavigationControllerDelegate"), objc.GetProtocol("UIGestureRecognizerDelegate")}, []objc.MethodDef{
			{Cmd: sel("navigationController:willShowViewController:animated:"), Fn: func(_ objc.ID, _ objc.SEL, nav, controller objc.ID, animated bool) {
				if st := navStacks[nav]; st != nil {
					st.willShow(controller, animated)
				}
			}},
			{Cmd: selShouldBegin, Fn: func(_ objc.ID, _ objc.SEL, r objc.ID) bool {
				st := navStackForGesture(r)
				if st == nil {
					return false
				}
				if r == st.contentPop {
					return contentPopShouldBegin(r, st.contentPopDeleg, st.canSwipe(), st.s)
				}
				return st.canSwipe()
			}},
			{Cmd: selShouldReceive, Fn: func(_ objc.ID, _ objc.SEL, r, touch objc.ID) bool {
				st := navStackForGesture(r)
				if st != nil && r == st.contentPop {
					return contentPopShouldReceiveTouch(r, touch, st.contentPopDeleg)
				}
				return true
			}},
			{Cmd: selShouldRequireFail, Fn: func(_ objc.ID, _ objc.SEL, r, other objc.ID) bool {
				st := navStackForGesture(r)
				if st != nil && r == st.contentPop {
					return contentPopShouldRequireFailure(r, other, st.contentPopDeleg)
				}
				return false
			}},
			{Cmd: selShouldBeRequired, Fn: func(_ objc.ID, _ objc.SEL, r, other objc.ID) bool {
				st := navStackForGesture(r)
				if st != nil && r == st.contentPop {
					return contentPopForwardPair(st.contentPopDeleg, selShouldBeRequired, r, other)
				}
				return false
			}},
			{Cmd: selShouldSimul, Fn: func(_ objc.ID, _ objc.SEL, r, other objc.ID) bool {
				st := navStackForGesture(r)
				if st != nil && r == st.contentPop {
					return contentPopForwardPair(st.contentPopDeleg, selShouldSimul, r, other)
				}
				return false
			}},
		})
	navDelegate = objc.ID(classNavDelegate).Send(selNew)
}

// fadeSeconds is how long a screen that fades in or out takes.
const fadeSeconds = 0.35

var (
	selPopGesture        = sel("interactivePopGestureRecognizer")
	selContentPopGesture = sel("interactiveContentPopGestureRecognizer")
	selDelegate          = sel("delegate")
	selRespondsTo        = sel("respondsToSelector:")
	selShouldBegin       = sel("gestureRecognizerShouldBegin:")
	selShouldReceive     = sel("gestureRecognizer:shouldReceiveTouch:")
	selShouldRequireFail = sel("gestureRecognizer:shouldRequireFailureOfGestureRecognizer:")
	selShouldBeRequired  = sel("gestureRecognizer:shouldBeRequiredToFailByGestureRecognizer:")
	selShouldSimul       = sel("gestureRecognizer:shouldRecognizeSimultaneouslyWithGestureRecognizer:")
)

func navStackForGesture(r objc.ID) *navStack {
	if st := navStacks[r]; st != nil {
		return st
	}
	if v := r.Send(selView); v != 0 {
		return navStacks[v.Send(sel("nextResponder"))]
	}
	return nil
}

// isContentPopGesture reports whether r is a navigation controller's iOS 26+
// full-width interactiveContentPopGestureRecognizer (which subclasses
// UIScreenEdgePanGestureRecognizer on iOS 26+).
func isContentPopGesture(r objc.ID) bool {
	if r == 0 {
		return false
	}
	if st := navStacks[r]; st != nil && st.contentPop == r {
		return true
	}
	if sp := splitsOf[r]; sp != nil && sp.compactContentPop == r {
		return true
	}
	return false
}

// contentPopGesture returns nav's iOS 26+ full-width interactive content pop
// gesture recognizer, or 0 on earlier iOS versions and tvOS.
func contentPopGesture(nav objc.ID) objc.ID {
	if onTV() || nav == 0 || !objc.Send[bool](nav, selRespondsTo, selContentPopGesture) {
		return 0
	}
	return nav.Send(selContentPopGesture)
}

// isNativeHorizontalDragView reports whether native is a UIKit control or
// framework view that owns horizontal drags (sliders, web views, maps).
func isNativeHorizontalDragView(native objc.ID) bool {
	for _, name := range []string{"UISlider", "WKWebView", "MKMapView"} {
		if cls := apple.Class(name); cls != 0 && objc.Send[bool](native, selIsKindOf, cls) {
			return true
		}
	}
	return false
}

// contentPopShouldReceiveTouch keeps the iOS 26+ content swipe-back from
// claiming touches that belong to selection handles, touch responders
// (including sliders), active OnTouch views, web views, maps, or native
// sliders, then defers to UIKit's own delegate for everything else.
func contentPopShouldReceiveTouch(r, touch, origDeleg objc.ID) bool {
	stop := r.Send(selView)
	for n := touch.Send(selView); n != 0 && n != stop; n = n.Send(selSuperview) {
		if onHandle(n) || isNativeHorizontalDragView(n) {
			return false
		}
		if v := views[n]; v != nil && v.native == n {
			p := v.viewProps()
			if p.TouchResponder || (v.events.Has(driver.EventTouch) && !p.TouchPassive) || v.kind == driver.KindWeb {
				return false
			}
		}
	}
	if origDeleg != 0 && objc.Send[bool](origDeleg, selRespondsTo, selShouldReceive) {
		return objc.Send[bool](origDeleg, selShouldReceive, r, touch)
	}
	return true
}

// contentPopShouldBegin gates the iOS 26+ content swipe-back on canSwipe and
// active touch responders, then defers to UIKit's own delegate (which also
// enforces direction and layout direction).
func contentPopShouldBegin(r, origDeleg objc.ID, canSwipe bool, s *surface) bool {
	if !canSwipe || (s != nil && s.fingers.blockView != nil) {
		return false
	}
	if origDeleg != 0 && objc.Send[bool](origDeleg, selRespondsTo, selShouldBegin) {
		return objc.Send[bool](origDeleg, selShouldBegin, r)
	}
	return true
}

// contentPopShouldRequireFailure makes the iOS 26+ content swipe-back wait for
// NsgoPanGate recognizers (pan handlers, swipe actions, carousels) and
// selection handle drags inside the navigation stack before falling back to
// UIKit's own delegate.
func contentPopShouldRequireFailure(r, other, origDeleg objc.ID) bool {
	navView, otherView := r.Send(selView), other.Send(selView)
	if navView != 0 && otherView != 0 && (otherView == navView || objc.Send[bool](otherView, selIsDescendant, navView)) {
		if classPanGate != 0 && objc.Send[bool](other, selIsKindOf, classPanGate) {
			return true
		}
		if onHandle(otherView) {
			return true
		}
	}
	return contentPopForwardPair(origDeleg, selShouldRequireFail, r, other)
}

func contentPopForwardPair(origDeleg objc.ID, cmd objc.SEL, r, other objc.ID) bool {
	if origDeleg != 0 && objc.Send[bool](origDeleg, selRespondsTo, cmd) {
		return objc.Send[bool](origDeleg, cmd, r, other)
	}
	return false
}

// fade crossfades the stack, its bar too, from what it shows to what the
// change under way makes of it. purego has no callback returning the
// double UIKit asks an animator of the app's own for.
func (st *navStack) fade() {
	tx := objc.ID(apple.Class("CATransaction"))
	gen := st.gen
	done := objcblock.New(func(objc.Block) {
		if st.closed {
			return
		}
		if gen == st.gen {
			st.fading = false
		}
		st.answer(gen)
	})
	tx.Send(sel("begin"))
	tx.Send(sel("setCompletionBlock:"), done)
	fade := objc.ID(apple.Class("CATransition")).Send(sel("animation"))
	fade.Send(sel("setDuration:"), fadeSeconds)
	fade.Send(sel("setTimingFunction:"), objc.ID(apple.Class("CAMediaTimingFunction")).Send(sel("functionWithName:"), apple.NSString("default")))
	st.holder.Send(selLayer).Send(sel("addAnimation:forKey:"), fade, apple.NSString("nsgoFade"))
	tx.Send(sel("commit"))
	done.Release()
}

// host is the view of screen b's controller.
func (b *navBar) host() objc.ID { return b.controller.Send(sel("view")) }

// joinStack puts screen v in the stack parent is, before the screen that
// follows it, making the stack's controller with its first screen. next is
// the native child the stack's view shows after it, 0 for none.
func (s *surface) joinStack(v, parent, before *view, next objc.ID) {
	st := s.navs[parent]
	if st == nil {
		st = s.newNavStack(parent, next)
	}
	if old := v.bar.stack; old != nil {
		old.leave(v)
	}
	at := len(st.screens)
	if i := slices.Index(st.screens, before); before != nil && i >= 0 {
		at = i
	}
	st.screens = slices.Insert(st.screens, at, v)
	v.bar.stack = st
	st.park(v)
	s.touchStack(st)
}

// newNavStack makes the controller of the stack v is, under the child next
// of its view.
func (s *surface) newNavStack(v *view, next objc.ID) *navStack {
	st := &navStack{s: s, view: v}
	st.nav = objc.ID(classNavController).Send(selAlloc).Send(sel("initWithNibName:bundle:"), objc.ID(0), objc.ID(0))
	st.nav.Send(selSetDeleg, navDelegate)
	root := st.nav.Send(sel("view"))
	st.bar = st.nav.Send(sel("navigationBar"))
	st.holder = objc.ID(classNavHolder).Send(selNew)
	for _, o := range []objc.ID{st.nav, st.holder, st.bar} {
		navStacks[o] = st
	}
	if s.navs == nil {
		s.navs = map[*view]*navStack{}
	}
	s.navs[v] = st
	s.direct(st.holder)
	s.direct(root)
	s.direct(st.bar)
	if !onTV() {
		st.bar.Send(sel("setPrefersLargeTitles:"), true)
		if r := st.nav.Send(selPopGesture); r != 0 {
			navStacks[r] = st
			r.Send(selSetDeleg, navDelegate)
		}
		if r := contentPopGesture(st.nav); r != 0 {
			st.contentPop = r
			if d := r.Send(selDelegate); d != 0 && d != navDelegate {
				st.contentPopDeleg = d.Send(sel("retain"))
			}
			navStacks[r] = st
			r.Send(selSetDeleg, navDelegate)
		}
	}
	bounds := objc.Send[apple.CGRect](v.children(), selBounds)
	st.holder.Send(selSetFrame, apple.Rect(0, 0, bounds.Size.Width, bounds.Size.Height))
	const flexibleSize = 2 | 16
	root.Send(sel("setAutoresizingMask:"), uint(flexibleSize))
	root.Send(selSetFrame, objc.Send[apple.CGRect](st.holder, selBounds))
	st.holder.Send(selAddSubview, root)
	if next != 0 {
		v.children().Send(selInsertBelow, st.holder, next)
	} else {
		v.children().Send(selAddSubview, st.holder)
	}
	return st
}

// joinParent makes the controller a child of the one around the stack, for its appearance, traits and turns, and leaves it alone while that one stays the same. UIKit takes a split column's view out of the window and back as it lays the split out, and a child added to the column makes it lay out again: a stack that left its parent with the window, to join it again, would keep that going for ever.
func (st *navStack) joinParent() {
	if st.closed || st.rehoming {
		return
	}
	var parent objc.ID
	for r := st.holder.Send(sel("nextResponder")); r != 0; r = r.Send(sel("nextResponder")) {
		if objc.Send[bool](r, selIsKindOf, apple.Class("UIViewController")) {
			parent = r
			break
		}
	}
	if parent == st.nav.Send(sel("parentViewController")) {
		return
	}
	if sp := splitsOf[parent]; sp != nil && !sp.contained {
		// The split has it join once its columns stand (contain).
		return
	}
	st.leaveParent()
	if parent != 0 {
		parent.Send(sel("addChildViewController:"), st.nav)
		st.nav.Send(sel("didMoveToParentViewController:"), parent)
	}
}

func (st *navStack) leaveParent() {
	if st.nav.Send(sel("parentViewController")) != 0 {
		st.nav.Send(sel("willMoveToParentViewController:"), objc.ID(0))
		st.nav.Send(sel("removeFromParentViewController"))
	}
}

// rehome runs move, which takes view to where another controller may show it, with the stacks in view out of their parents: UIKit refuses a view whose controller has another parent than the one it enters a window under.
func (s *surface) rehome(view objc.ID, move func()) {
	left := s.leaveParents(view)
	move()
	joinParents(left)
}

// leaveParents takes the stacks in view out of their parents outside it, and returns them for joinParents. They have none until then: a stack hears of the window it leaves, as a column laying out for the child it lost leaves it too, while its view is still under the old parent. Those of a move this one is part of are that move's.
func (s *surface) leaveParents(view objc.ID) (left []*navStack) {
	within := sel("isDescendantOfView:")
	for _, st := range s.navs {
		if st.rehoming || !objc.Send[bool](st.holder, within, view) {
			continue
		}
		if parent := st.nav.Send(sel("parentViewController")); parent != 0 && objc.Send[bool](parent.Send(sel("view")), within, view) {
			continue
		}
		st.rehoming = true
		st.leaveParent()
		left = append(left, st)
	}
	return left
}

// joinParents gives stacks that leaveParents returned the parents they have now.
func joinParents(stacks []*navStack) {
	for _, st := range stacks {
		st.rehoming = false
		st.joinParent()
	}
}

// leave takes screen v out of the stack, whose controller sync takes away.
func (st *navStack) leave(v *view) {
	st.screens = slices.DeleteFunc(st.screens, func(o *view) bool { return o == v })
	if st.left == v {
		st.left = nil
	}
	v.bar.stack = nil
	st.s.touchStack(st)
}

// top is the last screen the core shows, but for one the user swiped off.
func (st *navStack) top() *view {
	if v := st.left; v != nil && v.viewStyle().Hidden {
		st.left = nil
	}
	for _, v := range slices.Backward(st.screens) {
		if v != st.left && !v.viewStyle().Hidden {
			return v
		}
	}
	return nil
}

// put puts screen v's native in its controller's view, where UIKit shows it.
func (st *navStack) put(v *view) {
	b := v.bar
	host := b.host()
	if !b.hosted || v.native.Send(selSuperview) != host {
		b.hosted = true
		// Under the scroll view that carries its large title.
		st.s.rehome(v.native, func() { host.Send(sel("insertSubview:atIndex:"), v.native, 0) })
		v.centerScreen()
	}
	v.native.Send(selSetHidden, false)
}

// park keeps screen v's native hidden in the stack's view.
func (st *navStack) park(v *view) {
	b := v.bar
	v.native.Send(selSetHidden, true)
	if under := st.view.children(); b.hosted || v.native.Send(selSuperview) != under {
		b.hosted = false
		st.s.rehome(v.native, func() { under.Send(sel("insertSubview:atIndex:"), v.native, 0) })
		v.centerScreen()
	}
}

// centerScreen places screen v's native at the origin of its controller's
// view, or at its frame in the stack's.
func (v *view) centerScreen() {
	size := v.frame.Size
	at := v.screenOrigin(driver.Point{X: v.frame.Origin.X + v.shift.X, Y: v.frame.Origin.Y + v.shift.Y})
	v.native.Send(sel("setCenter:"), apple.CGPoint{X: float64(at.X + size.Width/2), Y: float64(at.Y + size.Height/2)})
}

// screenOrigin is where v's native goes for its place at in its parent: a
// screen its controller shows takes the holder there instead.
func (v *view) screenOrigin(at driver.Point) driver.Point {
	if v.bar != nil && v.bar.hosted {
		return driver.Point{}
	}
	return at
}

// fit gives the controller the frame of the screen it shows.
func (st *navStack) fit(v *view) {
	f := v.frame
	if f.Size.Width <= 0 || f.Size.Height <= 0 {
		return
	}
	want := apple.Rect(float64(f.Origin.X+v.shift.X), float64(f.Origin.Y+v.shift.Y), float64(f.Size.Width), float64(f.Size.Height))
	if objc.Send[apple.CGRect](st.holder, sel("frame")) != want {
		st.holder.Send(selSetFrame, want)
	}
}

// Before iOS 26 UIKit puts a bar under the status bar, which ends 5 1/3 points above the safe area on an iPhone with a Dynamic Island, and makes a page sheet's 12 points taller than a window's. maxIslandOverlap and maxTallerBar tell those from a bar that UIKit has yet to lay out.
const (
	maxIslandOverlap = 6
	maxTallerBar     = 16
)

// measureDrop follows how far under the safe area's top UIKit laid the bar out, and how tall.
func (st *navStack) measureDrop() {
	v := st.live()
	if v == nil || v.bar.config.HeaderHidden || st.holder.Send(sel("window")) == 0 || objc.Send[bool](st.nav, sel("isNavigationBarHidden")) {
		return
	}
	in := objc.Send[edgeInsets](st.nav.Send(sel("view")), sel("safeAreaInsets"))
	drop := objc.Send[apple.CGRect](st.bar, sel("frame")).Origin.Y - in.Top
	switch {
	case onTV():
	case hasGlass():
		drop = max(drop, 0)
	default:
		drop = max(drop, -maxIslandOverlap)
	}
	taller := st.taller
	if !hasGlass() && v.bar.config.LargeTitle {
		// A title or search field that is collapsing makes a far larger difference.
		if by := driver.Points(objc.Send[apple.CGRect](st.bar, selBounds).Size.Height) - (st.s.shownBar(v) - st.drop - st.taller); by >= 0 && by <= maxTallerBar {
			taller = by
		}
	}
	// A nested stack can join the window before UIKit supplies its safe area. Once it does, let placeBar give back any top inset that the stack no longer needs.
	if drop := driver.Points(drop); drop != st.drop || taller != st.taller || (st.extraTop > 0 && in.Top > float64(st.s.barTop(v))) {
		st.drop, st.taller = drop, taller
		st.s.layoutBar(v)
	}
}

// placeBar has UIKit lay the bar out top points down the stack, where the
// core has it under the status bar, and keeps the bar's height out of
// screen v's safe area, as the core lays the screen out clear of it.
func (st *navStack) placeBar(v *view, top, height float64) {
	set := func(controller objc.ID, by float64) {
		in := objc.Send[edgeInsets](controller, sel("additionalSafeAreaInsets"))
		if in.Top != by {
			in.Top = by
			controller.Send(sel("setAdditionalSafeAreaInsets:"), in)
		}
	}
	if v.bar.config.HeaderHidden {
		set(v.bar.controller, 0)
		return
	}
	set(v.bar.controller, -height)
	if onTV() || st.holder.Send(sel("window")) == 0 {
		// An Apple TV's bar does not follow the safe area.
		return
	}
	in := objc.Send[edgeInsets](st.nav.Send(sel("view")), sel("safeAreaInsets"))
	// A bar that reaches up into the safe area is as far above top, also until the core knows.
	if extra := max(top+min(float64(st.drop), 0)-(in.Top-st.extraTop), 0); extra != st.extraTop {
		st.extraTop = extra
		set(st.nav, extra)
	}
}

// controllers are the controllers of the stack with now on top.
func (st *navStack) controllers(now *view) []objc.ID {
	var list []objc.ID
	if now == nil {
		return nil
	}
	if first := st.screens[0].bar; first.backShown && !first.config.CanGoBack {
		if st.base == 0 {
			st.base = objc.ID(classScreenController).Send(selNew)
		}
		list = append(list, st.base)
	}
	for _, v := range st.screens {
		if v != st.left {
			list = append(list, v.bar.controller)
		}
		if v == now {
			break
		}
	}
	return list
}

// titleBacks titles each screen's back button, which UIKit takes from the
// item below.
func (st *navStack) titleBacks() {
	if first := st.first(); st.base != 0 && first != nil && st.baseTitle != first.bar.backTitle {
		st.baseTitle = first.bar.backTitle
		st.base.Send(sel("navigationItem")).Send(sel("setTitle:"), apple.NSString(st.baseTitle))
	}
	for i := 1; i < len(st.screens); i++ {
		below, title := st.screens[i-1].bar, st.screens[i].bar.config.BackTitle
		if title == below.config.Title {
			title = ""
		}
		if below.backLabel == title {
			continue
		}
		below.backLabel = title
		label := objc.ID(0)
		if title != "" {
			label = apple.NSString(title)
		}
		below.item.Send(sel("setBackButtonTitle:"), label)
	}
}

func (st *navStack) first() *view {
	if len(st.screens) == 0 {
		return nil
	}
	return st.screens[0]
}

// sync shows the core's screens once a batch changed them: a new top
// screen slides in over the one that showed, or that one slides off it. A
// second change interrupts the transition of the first, as UIKit's own
// calls do, and one under a swipe back waits for the finger.
func (st *navStack) sync() {
	if st.closed {
		return
	}
	if st.swiping {
		st.stale = true
		return
	}
	s, was, now := st.s, st.shown, st.top()
	st.shown = now
	st.titleBacks()
	list := st.controllers(now)
	current := st.nav.Send(sel("viewControllers"))
	if objc.Send[uint](current, sel("count")) == uint(len(list)) && startsWith(list, current) {
		if now != nil && !st.moving {
			st.rest()
		}
		return
	}
	if now != nil {
		st.fit(now)
	}
	animation := driver.ScreenNone
	if now != nil && was != nil && now != was {
		animation = st.animation(was, now)
	}
	fades := animation == driver.ScreenFade || animation == driver.ScreenShared
	animated := animation != driver.ScreenNone && !fades
	if !animated && st.moving && now == was {
		// Only screens under the ones that move changed.
		st.stale = true
		return
	}
	// UIKit's own push and pop, which cost the main thread some 7 ms less
	// in the simulator than setting the controllers, but which it does not
	// expect during another.
	n, plain := int(objc.Send[uint](current, sel("count"))), animated && !st.moving && startsWith(list, current)
	st.gen++
	st.moving, st.fading, st.syncing = animated, fades, true
	if fades {
		st.fade()
	}
	st.arriving = now
	st.fill()
	switch {
	case plain && len(list) == n+1:
		st.nav.Send(sel("pushViewController:animated:"), list[n], true)
	case plain && len(list) < n:
		st.nav.Send(sel("popToViewController:animated:"), list[len(list)-1], true)
	default:
		array := objc.ID(apple.Class("NSMutableArray")).Send(selNew)
		for _, c := range list {
			array.Send(sel("addObject:"), c)
		}
		st.nav.Send(sel("setViewControllers:animated:"), array, animated)
		array.Send(selRelease)
	}
	st.syncing = false
	if animated {
		s.revisit()
		return
	}
	if !fades {
		st.answer(st.gen)
	}
	st.rest()
	if now != nil && st.holder.Send(sel("window")) != 0 {
		st.nav.Send(sel("view")).Send(sel("layoutIfNeeded"))
		s.layoutBar(now)
	}
}

// startsWith reports whether list and the NSArray of controllers are the
// same as far as the shorter goes.
func startsWith(list []objc.ID, controllers objc.ID) bool {
	for i := range min(len(list), int(objc.Send[uint](controllers, sel("count")))) {
		if controllers.Send(sel("objectAtIndex:"), i) != list[i] {
			return false
		}
	}
	return true
}

// animation is how the change from was to now shows: a push takes the
// pushed screen's animation, a pop the popped one's.
func (st *navStack) animation(was, now *view) driver.ScreenAnimation {
	// While a page's shader draws the change, nothing slides.
	if st.s.motionReduced() || st.s.navigating(st.view) || st.holder.Send(sel("window")) == 0 {
		return driver.ScreenNone
	}
	if objc.Send[bool](st.nav.Send(sel("viewControllers")), sel("containsObject:"), now.bar.controller) {
		return was.bar.config.Animation
	}
	return now.bar.config.Animation
}

// fill gives the holder the background of the screen a slide leaves on
// top, as UIKit rounds the corners of the screens while they slide and what
// lies behind the stack, such as the window's white, would show around
// them. At rest, and over a background of the app's own, it stays clear.
func (st *navStack) fill() {
	var color driver.Color
	if v := st.arriving; st.moving && v != nil && v.bar != nil && v.bar.stack == st && !st.view.onAppBackground() {
		color = v.screenBackground()
	}
	if color == st.behind {
		return
	}
	st.behind = color
	bg := objc.ID(0)
	if color != 0 {
		bg = uiColor(color)
	}
	st.holder.Send(sel("setBackgroundColor:"), bg)
}

// screenBackground is the opaque color screen v shows, its own or that of a
// child that covers it, or 0. The core may still hide the screen a swipe
// uncovers.
func (v *view) screenBackground() driver.Color {
	st := v.viewStyle()
	at := driver.Bounds{Size: v.frame.Size}
	if color := opaqueRootBackdrop(st.Background, st.Opacity, false, at, at); color != 0 {
		return color
	}
	for _, sub := range apple.Subviews(v.children()) {
		if child := views[sub]; child != nil && child.native == sub {
			st := child.viewStyle()
			if color := opaqueRootBackdrop(st.Background, st.Opacity, st.Hidden, child.frame, at); color != 0 {
				return color
			}
		}
	}
	return 0
}

// onAppBackground reports whether v or a view around it draws a background
// the app set, up to a container UIKit fills with a color of its own, such
// as a split's column.
func (v *view) onAppBackground() bool {
	for n := v.native; n != 0; n = n.Send(selSuperview) {
		if up := views[n]; up != nil && up.native == n {
			if paintsBackground(up.viewStyle()) {
				return true
			}
		} else if bg := n.Send(sel("backgroundColor")); bg != 0 {
			var r, g, b, a float64
			if objc.Send[bool](bg, sel("getRed:green:blue:alpha:"), &r, &g, &b, &a) && a > 0 {
				return false
			}
		}
	}
	return false
}

// rest puts the shown screen in its controller, the others away, and lets
// go of those that slid off.
func (st *navStack) rest() {
	st.arriving = nil
	st.fill()
	for _, v := range st.screens {
		if v != st.shown {
			st.park(v)
		}
	}
	for _, g := range st.gone {
		g.release()
	}
	st.gone = nil
	if v := st.live(); v != nil {
		st.fit(v)
		st.put(v)
		st.dress(v, false)
	}
}

// live is the shown screen, nil once the core deleted it.
func (st *navStack) live() *view {
	if v := st.shown; v != nil && v.bar.stack == st {
		return v
	}
	return nil
}

// dress gives the bar what is the bar's rather than the item's: whether it
// shows, and the tint of screen v.
func (st *navStack) dress(v *view, animated bool) {
	c := &v.bar.config
	if objc.Send[bool](st.nav, sel("isNavigationBarHidden")) != c.HeaderHidden {
		st.nav.Send(sel("setNavigationBarHidden:animated:"), c.HeaderHidden, animated)
	}
	tint := objc.ID(0)
	if c.TintColor != 0 {
		tint = uiColor(c.TintColor)
	}
	st.bar.Send(sel("setTintColor:"), tint)
	if onTV() {
		// tvOS refuses UINavigationBarAppearance but takes the title's attributes on the bar. Without them the title is in the system appearance's color, which need not show on the app's own background; without a TitleColor it goes back to that default.
		st.bar.Send(sel("setTitleTextAttributes:"), headerTitleAttributes(c.TitleColor, c.TitleFont, false))
	}
}

// willShow follows UIKit showing a controller: the start of a transition,
// a swipe's too, or its return as a swipe is cancelled.
func (st *navStack) willShow(controller objc.ID, animated bool) {
	v := screenControllers[controller]
	co := st.nav.Send(sel("transitionCoordinator"))
	if v == nil {
		return
	}
	if !animated || co == 0 || st.swiping {
		st.dress(v, animated && co != 0)
		return
	}
	if objc.Send[bool](co, sel("isInteractive")) {
		st.gen++
		st.moving, st.swiping = true, true
		st.arriving = v
		st.fill()
		// Let go early, the screen that showed comes back.
		gen := st.gen
		released := objcblock.New(func(_ objc.Block, context objc.ID) {
			if gen == st.gen && st.swiping && objc.Send[bool](context, sel("isCancelled")) {
				st.arriving = st.shown
				st.fill()
			}
		})
		co.Send(sel("notifyWhenInteractionChangesUsingBlock:"), released)
		released.Release()
		// The core lays the screen below out for the swipe to uncover.
		st.s.engine.Dispatch(driver.Event{Kind: driver.EventBackStarted})
	}
	// UIKit is about to take the screen that shows out of the window and
	// put it back in the transition's container, where appearing puts its
	// native again.
	if from := screenControllers[co.Send(sel("viewControllerForKey:"), apple.Global(uikitPath, "UITransitionContextFromViewControllerKey"))]; from != nil && from.bar.stack == st {
		st.park(from)
	}
	if hidden := v.bar.config.HeaderHidden; objc.Send[bool](st.nav, sel("isNavigationBarHidden")) != hidden {
		st.nav.Send(sel("setNavigationBarHidden:animated:"), hidden, true)
	}
	gen := st.gen
	along := objcblock.New(func(objc.Block, objc.ID) {
		if !st.closed && screenControllers[controller] == v {
			st.dress(v, true)
		}
	})
	done := objcblock.New(func(objc.Block, objc.ID) { st.settle(gen) })
	co.Send(sel("animateAlongsideTransition:completion:"), along, done)
	along.Release()
	done.Release()
}

// appearing puts the screens UIKit is about to draw in their controllers'
// views: v, and the one it covers or uncovers.
func (st *navStack) appearing(v *view) {
	if co := st.nav.Send(sel("transitionCoordinator")); co != 0 {
		from := screenControllers[co.Send(sel("viewControllerForKey:"), apple.Global(uikitPath, "UITransitionContextFromViewControllerKey"))]
		if from != nil && from != v && from.bar.stack == st {
			st.put(from)
		}
	}
	st.put(v)
	st.s.layoutBar(v)
	if v == st.shown {
		st.measureDrop()
	}
	st.s.revisit()
}

// settle ends the genth transition; a swipe tells the core where it let go.
// UIKit ends the one a newer interrupts as that one starts.
func (st *navStack) settle(gen int) {
	if st.closed {
		return
	}
	st.answer(gen)
	if gen != st.gen || !st.moving {
		return
	}
	s, swiped := st.s, st.swiping
	st.moving, st.swiping = false, false
	var event driver.Event
	if swiped {
		event.Kind = driver.EventBackCancelled
		if now := screenControllers[st.nav.Send(sel("topViewController"))]; now != nil && now != st.shown && now.bar.stack == st {
			if off := st.shown; off != nil && s.views[off.id] == off {
				event = driver.Event{Kind: driver.EventBack, ID: off.id}
				st.left = off
			}
			st.shown = now
		}
	}
	st.rest()
	if v := st.live(); v != nil {
		s.layoutBar(v)
		st.measureDrop()
	}
	s.revisit()
	if swiped {
		s.engine.Dispatch(event)
	}
	if st.stale && !st.closed {
		st.stale = false
		st.sync()
	}
}

// answer tells the engine the transitions up to the genth ended.
func (st *navStack) answer(gen int) {
	var ended []navRequest
	st.requests = slices.DeleteFunc(st.requests, func(r navRequest) bool {
		if r.gen <= gen {
			ended = append(ended, r)
		}
		return r.gen <= gen
	})
	for _, r := range ended {
		st.s.engine.Dispatch(driver.Event{Kind: driver.EventAnimation, Count: r.id, Finished: true})
	}
}

// canSwipe reports whether a swipe from the edge may start back.
func (st *navStack) canSwipe() bool {
	v := st.live()
	if v == nil || st.moving || st.fading || objc.Send[uint](st.nav.Send(sel("viewControllers")), sel("count")) < 2 {
		return false
	}
	c := &v.bar.config
	return c.CanGoBack && !c.NoPopOnSwipe && !c.NoPopOnBack
}

// goBack asks the core to pop the shown screen, or a split's column to go
// back to the one before.
func (st *navStack) goBack() {
	if onTV() {
		// The remote's Menu button, which the surface hears too (menuGoesBack).
		return
	}
	if v := st.live(); v != nil && !st.s.splitGoBack(v) {
		st.s.engine.Dispatch(driver.Event{Kind: driver.EventBack, ID: v.id})
	}
}

// goBackTo asks the core to pop each screen over the one controller has,
// from the top, as the back button's menu does.
func (st *navStack) goBackTo(controller objc.ID) {
	at := slices.IndexFunc(st.screens, func(v *view) bool { return v.bar.controller == controller })
	end := slices.Index(st.screens, st.shown)
	if at < 0 {
		// The column before, under the first screen.
		if end == 0 {
			st.goBack()
		}
		return
	}
	var ids []driver.NodeID
	for i := end; i > at; i-- {
		ids = append(ids, st.screens[i].id)
	}
	for _, id := range ids {
		st.s.engine.Dispatch(driver.Event{Kind: driver.EventBack, ID: id})
	}
}

// close lets go of the controller of a stack the core deleted. A stack
// going away in an animation still shows it, so the controller lives as
// long as its views do.
func (st *navStack) close() {
	if st.closed {
		return
	}
	st.answer(st.gen)
	st.closed = true
	st.leaveParent()
	st.nav.Send(selSetDeleg, objc.ID(0))
	if r := st.nav.Send(selPopGesture); r != 0 {
		delete(navStacks, r)
		r.Send(selSetDeleg, objc.ID(0))
	}
	if r := st.contentPop; r != 0 {
		delete(navStacks, r)
		r.Send(selSetDeleg, st.contentPopDeleg)
		st.contentPop = 0
	}
	if st.contentPopDeleg != 0 {
		st.contentPopDeleg.Send(selRelease)
		st.contentPopDeleg = 0
	}
	retainAssociated(st.holder, uintptr(classNavHolder), st.nav)
	for _, o := range []objc.ID{st.nav, st.holder, st.bar} {
		delete(navStacks, o)
	}
	delete(st.s.navs, st.view)
	for _, g := range st.gone {
		g.release()
	}
	st.gone = nil
	for _, v := range st.screens {
		v.bar.stack = nil
	}
	if st.base != 0 {
		st.base.Send(selRelease)
	}
	st.nav.Send(selRelease)
	st.holder.Send(selRelease)
}

// stackOf returns the stack screen v is in, or nil.
func (s *surface) stackOf(v *view) *navStack {
	if v == nil || v.bar == nil {
		return nil
	}
	return v.bar.stack
}

// touchStack notes that the batch changes the screens of st.
func (s *surface) touchStack(st *navStack) {
	if st != nil && !slices.Contains(s.changed, st) {
		s.changed = append(s.changed, st)
	}
}

// syncStacks shows what the batch did to the stacks' screens, and has the
// transitions the engine asks after answered as they end.
func (s *surface) syncStacks(requests map[*view]uint32) {
	for i := 0; i < len(s.changed); i++ {
		s.changed[i].sync()
	}
	clear(s.changed)
	s.changed = s.changed[:0]
	for _, st := range s.navs {
		if st.moving {
			// The batch may have changed the screen's color.
			st.fill()
		}
	}
	clear(s.covering)
	s.covering, s.leaving = s.covering[:0], nil
	for v, id := range requests {
		if st := s.stackOf(v); st != nil && (st.moving || st.fading) && !st.swiping {
			st.requests = append(st.requests, navRequest{gen: st.gen, id: id})
		} else {
			s.engine.Dispatch(driver.Event{Kind: driver.EventAnimation, Count: id, Finished: true})
		}
	}
}

// coverScreens notes the screens showing that items hide or delete, before
// any is applied: the core lays a hidden screen out at no size, while the
// screen slides under the one pushed over it, or off it, as it last drew.
func (s *surface) coverScreens(items []driver.MountItem) {
	if len(s.navs) == 0 {
		return
	}
	for i := range items {
		it := &items[i]
		hides := it.Kind == driver.ItemViewStyle && it.ViewStyle.Hidden
		if !hides && it.Kind != driver.ItemDelete || int(it.ID) >= len(s.views) {
			continue
		}
		v := s.views[it.ID]
		if v == nil || v.bar == nil || !v.bar.hosted {
			continue
		}
		s.covering = append(s.covering, v)
		if hides {
			continue
		}
		g := &goneScreen{screen: v, controller: v.bar.controller, native: v.native}
		ids := []driver.NodeID{v.bar.config.Left, v.bar.config.Right, v.bar.config.TitleView}
		for _, it := range v.bar.config.RightItems {
			ids = append(ids, it.View)
		}
		for _, id := range ids {
			if h := s.viewOf(id); h != nil && h.headerWrap != 0 {
				g.wraps = append(g.wraps, h.headerWrap)
			}
		}
		s.leaving = append(s.leaving, g)
	}
}

// covered reports whether v is a screen that showed before the batch hid
// it, or inside one, whose layout at no size it keeps until the core shows
// the screen again and lays it out.
func (s *surface) covered(v *view) bool {
	return slices.ContainsFunc(s.covering, func(c *view) bool {
		return v == c || c.native != 0 && objc.Send[bool](v.native, selIsDescendant, c.native)
	})
}

// leaves reports whether native is in a screen the batch deletes while it
// shows, or in its header, which keep their views until it slid off.
func (s *surface) leaves(native objc.ID) bool {
	return slices.ContainsFunc(s.leaving, func(g *goneScreen) bool {
		return objc.Send[bool](native, selIsDescendant, g.native) ||
			slices.ContainsFunc(g.wraps, func(w objc.ID) bool { return objc.Send[bool](native, selIsDescendant, w) })
	})
}

// dropScreen lets go of deleted screen v's controller, which its stack
// keeps until the screen slid off when it showed.
func (s *surface) dropScreen(v *view) {
	b := v.bar
	delete(screenControllers, b.controller)
	if view := b.controller.Send(sel("viewIfLoaded")); view != 0 {
		delete(screenControllers, view)
	}
	for sp := range s.splits {
		if sp.button == v {
			sp.button = nil
		}
	}
	st := b.stack
	if st != nil {
		st.leave(v)
		for _, g := range s.leaving {
			if g.screen == v {
				st.gone = append(st.gone, g)
				return
			}
		}
	}
	b.controller.Send(selRelease)
}

// release lets the screen's native and controller go.
func (g *goneScreen) release() {
	for _, w := range g.wraps {
		delete(titleWraps, w)
	}
	g.controller.Send(selRelease)
}
