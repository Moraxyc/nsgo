//go:build ios

package ios

import (
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// The focused input is kept clear of the software keyboard by the
// innermost vertical scroll view around it, as NSH's: what the keyboard
// covers of the scroll view adds to its bottom inset, and the view
// scrolls the input above the keyboard, on the keyboard's own duration.

// keyboardMargin is how far above the keyboard an input is kept.
const keyboardMargin = 8

const gameControllerPath = "/System/Library/Frameworks/GameController.framework/GameController"

// hardwareKeyboardAttached reports whether a physical keyboard is connected
// (GCKeyboard.coalescedKeyboard != nil).
func hardwareKeyboardAttached() bool {
	if apple.Global(gameControllerPath, "GCKeyboardDidConnectNotification") == 0 {
		return false
	}
	cls := apple.Class("GCKeyboard")
	if cls == 0 || !objc.Send[bool](objc.ID(cls), sel("respondsToSelector:"), sel("coalescedKeyboard")) {
		return false
	}
	return objc.ID(cls).Send(sel("coalescedKeyboard")) != 0
}

// keyboardWindow receives the window on the active responder chain, on the main thread.
var keyboardWindow objc.ID

// onWindowEvent is installed by testsurface.go (nsgotest/nsgoautomation) to observe completed window events on the main thread.
var onWindowEvent func(window, event objc.ID)

func activeKeyboardWindow() objc.ID {
	const foregroundActive = 0
	var active objc.ID
	for _, s := range scenes {
		w := s.window
		if w == 0 || objc.Send[int](w.Send(sel("windowScene")), sel("activationState")) != foregroundActive {
			continue
		}
		if active != 0 {
			return responderWindow()
		}
		active = w
	}
	return active
}

func responderWindow() objc.ID {
	// A window can be key in every scene, including a background scene.
	// When several scenes are active, ask UIKit which responder chain has input.
	keyboardWindow = 0
	app := objc.ID(apple.Class("UIApplication")).Send(sel("sharedApplication"))
	app.Send(sel("sendAction:to:from:forEvent:"), sel("nsgoKeyboardWindow:"), objc.ID(0), objc.ID(0), objc.ID(0))
	return keyboardWindow
}

func toKeyboardRect(r apple.CGRect) keyboardRect {
	return keyboardRect{X: r.Origin.X, Y: r.Origin.Y, Width: r.Size.Width, Height: r.Size.Height}
}

// touchKeyboardLayoutGuide touches UIView.keyboardLayoutGuide so UIKit starts
// tracking the docked keyboard before the first frame notification arrives.
func (s *surface) touchKeyboardLayoutGuide() {
	if s.native != 0 && objc.Send[bool](s.native, sel("respondsToSelector:"), sel("keyboardLayoutGuide")) {
		s.native.Send(sel("keyboardLayoutGuide"))
	}
}

func (s *surface) keyboardLayoutGuideFrame() keyboardRect {
	if s.native == 0 || !objc.Send[bool](s.native, sel("respondsToSelector:"), sel("keyboardLayoutGuide")) {
		return keyboardRect{}
	}
	guide := s.native.Send(sel("keyboardLayoutGuide"))
	if guide == 0 {
		return keyboardRect{}
	}
	return toKeyboardRect(objc.Send[apple.CGRect](guide, sel("layoutFrame")))
}

// screenPlace is where the surface is on its screen.
func (s *surface) screenPlace() apple.CGRect {
	w := s.uiWindow()
	if w == 0 || s.native == 0 {
		return apple.CGRect{}
	}
	return objc.Send[apple.CGRect](s.native, sel("convertRect:toCoordinateSpace:"), objc.Send[apple.CGRect](s.native, selBounds), w.Send(sel("screen")).Send(sel("coordinateSpace")))
}

func (s *surface) dockedGuideInset() driver.Points {
	if s.native == 0 {
		return 0
	}
	bounds := toKeyboardRect(objc.Send[apple.CGRect](s.native, selBounds))
	safeBottom := objc.Send[edgeInsets](s.native, sel("safeAreaInsets")).Bottom
	return dockedGuideInset(bounds, s.keyboardLayoutGuideFrame(), safeBottom)
}

// keyboardNote is a notification of the keyboard's, as keyboardChanged takes it.
type keyboardNote struct {
	note              objc.ID
	completed, hiding bool
}

// holdKeyboard keeps the page where it is while a tap that puts the keyboard away is delivered: the keyboard's room leaves the scroll view and the app hears the new height right after it, or a view near the end of the page would move from under the finger and its press end outside it.
func (s *surface) holdKeyboard() {
	if s.keyboardHeld {
		return
	}
	s.keyboardHeld = true
	apple.OnMain(func() {
		notes := s.keyboardNotes
		s.keyboardHeld, s.keyboardNotes = false, nil
		live := !s.closed && s.native != 0
		for _, n := range notes {
			if live && n.completed {
				s.keyboardChanged(n.note, true, n.hiding)
			} else if live {
				alongKeyboard(n.note, func() { s.keyboardChanged(n.note, false, n.hiding) })
			}
			n.note.Send(selRelease)
		}
		if live && len(notes) == 0 {
			s.keepFocusedClear()
		}
	})
}

// alongKeyboard runs change in the animation of the keyboard that note tells of, as UIKit posts note.
func alongKeyboard(note objc.ID, change func()) {
	const (
		curveLinear = 3 // UIViewAnimationCurveLinear
		curveShift  = 16
	)
	seconds, curve := 0.0, curveLinear
	if info := note.Send(sel("userInfo")); info != 0 {
		if n := info.Send(sel("objectForKey:"), apple.Global(uikitPath, "UIKeyboardAnimationDurationUserInfoKey")); n != 0 {
			seconds = objc.Send[float64](n, sel("doubleValue"))
		}
		if n := info.Send(sel("objectForKey:"), apple.Global(uikitPath, "UIKeyboardAnimationCurveUserInfoKey")); n != 0 {
			curve = objc.Send[int](n, sel("integerValue"))
		}
	}
	animations := objcblock.New(func(objc.Block) { change() })
	objc.ID(apple.Class("UIView")).Send(sel("animateWithDuration:delay:options:animations:completion:"), seconds, 0.0, uint(curve)<<curveShift, animations, objc.ID(0))
	animations.Release()
}

// keyboardChanged follows the software keyboard's frame, animation, and
// UIKeyboardLayoutGuide reconciliation in the window receiving input.
func (s *surface) keyboardChanged(note objc.ID, completed, hiding bool) {
	if s.keyboardHeld {
		s.keyboardNotes = append(s.keyboardNotes, keyboardNote{note.Send(sel("retain")), completed, hiding})
		return
	}
	if completed && s.keyboardState.phase == keyboardHidden {
		return
	}
	w := s.uiWindow()
	if w == 0 {
		return
	}
	info := note.Send(sel("userInfo"))
	get := func(key string) objc.ID {
		if info == 0 {
			return 0
		}
		return info.Send(sel("objectForKey:"), apple.Global(uikitPath, key))
	}
	frameObj := get("UIKeyboardFrameEndUserInfoKey")
	hasFrame := frameObj != 0
	seconds := 0.25
	if durObj := get("UIKeyboardAnimationDurationUserInfoKey"); durObj != 0 {
		seconds = objc.Send[float64](durObj, sel("doubleValue"))
	}
	duration := time.Duration(seconds * float64(time.Second))

	var (
		target driver.Points
		ok     bool
	)
	if hiding && duration == 0 && s.keyboardTurn.id != 0 {
		s.keyboardTurn.held = true
		return
	}
	s.keyboardAhead = false
	if !hiding && hasFrame && (s.embedded || len(scenes) < 2 || w == activeKeyboardWindow()) {
		screenFrame := objc.Send[apple.CGRect](frameObj, sel("CGRectValue"))
		screen := w.Send(sel("screen"))
		// Turning to landscape, UIKit can post the frame there before it turns the screen, which is then narrower than the keyboard.
		s.keyboardAhead = screenFrame.Origin.X+screenFrame.Size.Width > objc.Send[apple.CGRect](screen, selBounds).Size.Width+1
		// The surface's own controller hears of the turn, which reads the height as it ends. A host's does not pass it on.
		if s.keyboardAhead && !s.embedded {
			s.keyboardTurn.held = true
			return
		}
		space := screen.Send(sel("coordinateSpace"))
		localFrame := toKeyboardRect(objc.Send[apple.CGRect](s.native, sel("convertRect:fromCoordinateSpace:"), screenFrame, space))
		winBounds := objc.Send[apple.CGRect](w, selBounds)
		localWindow := toKeyboardRect(objc.Send[apple.CGRect](s.native, sel("convertRect:fromView:"), winBounds, w))
		bounds := toKeyboardRect(objc.Send[apple.CGRect](s.native, selBounds))
		safeBottom := objc.Send[edgeInsets](s.native, sel("safeAreaInsets")).Bottom
		if !s.keyboardTurn.takes(bounds, localFrame) {
			s.keyboardTurn.held = true
			return
		}
		guide := s.keyboardLayoutGuideFrame()
		if !s.keyboardTurn.takes(bounds, guide) {
			guide = keyboardRect{}
		}
		target, ok = keyboardInset(localWindow, bounds, localFrame, duration, guide, safeBottom)
	}

	if completed {
		if !hasFrame || ok {
			s.native.Send(sel("layoutIfNeeded"))
			s.reconcileKeyboard(true)
		} else {
			s.publishKeyboard(keyboardState{}, 0)
		}
		return
	}

	var next keyboardState
	switch {
	case !ok:
		next = keyboardState{phase: keyboardHidden}
	case duration == 0:
		next = keyboardState{phase: keyboardShown, inset: target}
	default:
		next = keyboardState{phase: keyboardTransitioning, inset: target, until: s.clock() + duration}
	}
	s.publishKeyboard(next, duration)
}

// reconcileKeyboard updates an open docked keyboard against keyboardLayoutGuide
// once its transition completes (or immediately on completion notifications).
func (s *surface) reconcileKeyboard(completed bool) bool {
	if !s.reconcileKeyboardState(completed) {
		return false
	}
	s.refresh()
	s.keepFocusedClear()
	return true
}

// reconcileKeyboardState updates s.keyboardState against keyboardLayoutGuide
// and reports whether the published inset changed.
func (s *surface) reconcileKeyboardState(completed bool) bool {
	now := s.clock()
	if !s.keyboardState.shouldReconcile(completed, now) {
		return false
	}
	if s.keyboardTurn.id != 0 && !s.keyboardTurn.takes(toKeyboardRect(objc.Send[apple.CGRect](s.native, selBounds)), s.keyboardLayoutGuideFrame()) {
		s.keyboardTurn.held = true
		return false
	}
	settled := s.keyboardState.settle(s.dockedGuideInset)
	place := s.screenPlace()
	if !completed && settled.height() == 0 && s.keyboardState.height() > 0 && place == s.keyboardPlace {
		// UIKit posts a notification for a keyboard that goes. With none, and the surface where it was, the guide has let go of one that comes back, as right before a turn.
		return false
	}
	s.keyboardPlace = place
	if settled.height() == s.keyboardState.height() {
		s.keyboardState = settled
		return false
	}
	s.keyboardState = settled
	s.keyboardDuration = 0
	s.keyboardStart = now
	return true
}

// turnKeyboard holds the keyboard's height while coordinator takes the surface to size, and reads it from the layout guide as that ends, when a keyboard was passed over on the way.
func (s *surface) turnKeyboard(size apple.CGSize, coordinator objc.ID) {
	if coordinator == 0 {
		return
	}
	s.keyboardTurns++
	id := s.keyboardTurns
	s.keyboardTurn = keyboardTurn{id: id, width: size.Width, height: size.Height, held: s.keyboardTurn.held}
	end := func() {
		if s.closed || s.native == 0 || s.keyboardTurn.id != id {
			return
		}
		held := s.keyboardTurn.held
		s.keyboardTurn = keyboardTurn{}
		if !held {
			return
		}
		next := keyboardState{}
		if inset := s.dockedGuideInset(); inset > 0 {
			next = keyboardState{phase: keyboardShown, inset: inset}
		}
		if next != s.keyboardState {
			s.publishKeyboard(next, 0)
		}
	}
	done := objcblock.New(func(objc.Block, objc.ID) { end() })
	if !objc.Send[bool](coordinator, sel("animateAlongsideTransition:completion:"), objc.ID(0), done) {
		end()
	}
	done.Release()
}

func (s *surface) publishKeyboard(state keyboardState, duration time.Duration) {
	if state.phase == keyboardHidden && s.keyboardState.phase == keyboardHidden {
		return
	}
	s.keyboardState = state
	s.keyboardDuration = duration
	s.keyboardStart = s.clock()
	s.keyboardPlace = s.screenPlace()
	s.refresh()
	s.keepFocusedClear()
}

// laidOut reports whether the core's layout is for the size the surface has, which its root view fills: not between a new size and the batch that answers it.
func (s *surface) laidOut() bool {
	root := s.viewOf(s.root)
	if root == nil || !root.framed {
		return true
	}
	size := objc.Send[apple.CGRect](s.native, selBounds).Size
	return root.frame.Size == driver.Size{Width: driver.Points(size.Width), Height: driver.Points(size.Height)}
}

// turnedScroll is the offset, from, at which the core's layout for a new size left the scroll view around the focused input, until the user or the app scrolls it. While a screen turns, UIKit posts frames the keyboard never takes, and a scroll for one must not stay: each measures from here.
type turnedScroll struct {
	field, scroll *view
	from          apple.CGPoint
}

// scrolled forgets the offset as the user or the app scrolls v.
func (t *turnedScroll) scrolled(v *view) {
	if t.scroll == v {
		*t = turnedScroll{}
	}
}

// clearResized keeps the focused input clear of the keyboard once the views, and any layout animation of it or a view around it, are where the core's layout for a new size puts them.
func (s *surface) clearResized() {
	if !s.rootResized || !s.laidOut() {
		return
	}
	if v := s.focusedInput(); v != nil {
		for n := v.native; n != 0 && n != s.native; n = n.Send(selSuperview) {
			if s.motions[views[n]] != nil {
				return
			}
		}
	}
	s.turned = turnedScroll{}
	if v := s.focusedInput(); v != nil {
		if scroll := s.scrollAround(v); scroll != nil {
			s.turned = turnedScroll{field: v, scroll: scroll, from: objc.Send[apple.CGPoint](scroll.native, selContentOffset)}
		}
	}
	s.rootResized = false
	s.keepFocusedClear()
}

// scrollAround is the innermost vertical scroll view around v, or nil.
func (s *surface) scrollAround(v *view) *view {
	for n := v.native.Send(selSuperview); n != 0 && n != s.native; n = n.Send(selSuperview) {
		if v := views[n]; v != nil && v.native == n && v.sc != nil && !v.sc.config.Horizontal {
			return v
		}
	}
	return nil
}

func (s *surface) focusedInput() *view {
	for _, v := range s.views {
		if v != nil && v.input != nil && v.input.focused {
			return v
		}
	}
	return nil
}

// keepFocusedClear follows the keyboard and the focus. From the keyboard's frame for a new size to the batch laid out for that size, the input is where the old size put it: clearResized measures it then.
func (s *surface) keepFocusedClear() {
	if s.keyboardHeld || s.keyboardAhead || s.rootResized || !s.laidOut() {
		return
	}
	var field *view
	if s.keyboardState.height() > 0 {
		field = s.focusedInput()
	}
	var scroll *view
	if field != nil {
		scroll = s.scrollAround(field)
	}
	if old := s.keyboardScroll; old != nil && old != scroll && s.views[old.id] == old {
		old.sc.keyboard = 0
		old.setInset(old.sc.config.Behavior.ContentInset)
	}
	s.keyboardScroll = scroll
	if scroll == nil {
		return
	}
	scroll.sc.keyboard = s.keyboardOver(scroll)
	scroll.setInset(scroll.sc.config.Behavior.ContentInset)
	r := objc.Send[apple.CGRect](scroll.native, sel("convertRect:fromView:"), objc.Send[apple.CGRect](field.native, selBounds), field.native)
	r.Size.Height += keyboardMargin
	if s.turned.field != field || s.turned.scroll != scroll {
		s.turned = turnedScroll{}
	}
	animations := objcblock.New(func(objc.Block) {
		if s.turned.scroll != nil && objc.Send[apple.CGPoint](scroll.native, selContentOffset) != s.turned.from {
			scroll.native.Send(sel("setContentOffset:"), s.turned.from)
		}
		scroll.native.Send(sel("scrollRectToVisible:animated:"), r, false)
	})
	objc.ID(apple.Class("UIView")).Send(sel("animateWithDuration:animations:"), s.keyboardDuration.Seconds(), animations)
	animations.Release()
}

// keyboardOver is how much of the scroll view v the open keyboard covers from below.
func (s *surface) keyboardOver(v *view) driver.Points {
	in := objc.Send[apple.CGRect](s.native, sel("convertRect:fromView:"), objc.Send[apple.CGRect](v.native, selBounds), v.native)
	top := objc.Send[apple.CGRect](s.native, selBounds).Size.Height - float64(s.keyboardState.height())
	return driver.Points(max(in.Origin.Y+in.Size.Height-top, 0))
}

// followKeyboardRoom gives the scroll view around the focused field the room the keyboard takes of it now. keepFocusedClear measures it as the keyboard comes up, before the app has laid out for the keyboard: a sheet that has moved above it since needs none.
func (s *surface) followKeyboardRoom() {
	v := s.keyboardScroll
	if v == nil || s.viewOf(v.id) != v || s.keyboardState.height() <= 0 {
		return
	}
	if over := s.keyboardOver(v); over != v.sc.keyboard {
		v.sc.keyboard = over
		v.setInset(v.sc.config.Behavior.ContentInset)
		s.resizedScrolls = append(s.resizedScrolls, v)
	}
}
