//go:build windows

package windows

import "github.com/nsgo-dev/nsgo/internal/driver"

// The mouse as a touchscreen's finger (driver.ItemMouseAsTouch). While mouseAsTouch, the primary button's messages go where the mouse messages Windows makes from a touch go (touchMouse): its press is a touch's finger (finger.Fingers.TouchDown under mouseTouchKey) rather than the mouse's finger 0, it drags the scroll views under it as a touch's pointer messages do (touchscroll.go), its pan is a touch's, and it reports no primary mouse button; the mouse hovers nothing, shows no scroll bars and reports no moves. The other buttons, the wheel and touchpads stay the mouse's. Every window shares the setting, which the window thread alone touches.
var mouseAsTouch bool

const (
	// mouseTouchKey is the touch key the primary button's finger is known by while it is a touch: no pointer ID is this.
	mouseTouchKey = ^uintptr(0)
	// mouseTouchPointer is the pointer the primary button's touch drags scroll views as: no pointer ID is this.
	mouseTouchPointer = ^uint32(0)
)

// setMouseAsTouch turns the mouse into a touch, or back, in every window, ending what the primary button holds and updating what the pointer hovers.
func setMouseAsTouch(on bool) {
	if mouseAsTouch == on {
		return
	}
	mouseAsTouch = on
	for _, w := range windows {
		if w.engine == nil {
			continue
		}
		if w.mouseTouch {
			w.endMouseTouch(true, w.pointer)
		} else {
			w.touch(w.fingers.Cancel(w.pointer))
		}
		w.hoverViews()
		w.hoverBars(w.pointer)
	}
}

// touchMouseMessage reports whether the mouse message being handled is a touch's: one Windows made from a touch, or the primary button's while it is a touch.
func (w *window) touchMouseMessage() bool { return w.mouseTouch || touchMouse() }

// pointerKind is the kind of pointing device the mouse message being handled came from.
func (w *window) pointerKind() driver.PointerKind {
	if w.mouseTouch {
		return driver.PointerTouch
	}
	return mousePointerKind()
}

// mouseTouchDown reports the primary button going down at at as a touch's finger, when the mouse is a touch, and follows it for the scroll views under it; it reports whether a scroll view took the touch at once, braking its glide, so the press presses nothing.
func (w *window) mouseTouchDown(at driver.Point) (taken bool) {
	if !mouseAsTouch || touchMouse() {
		return false
	}
	w.mouseTouch = true
	w.touch(w.fingers.TouchDown(mouseTouchKey, w.listensTouches(), at))
	return w.touching == nil && w.touchDown(mouseTouchPointer, at)
}

// mouseTouchMove follows the primary button's touch to at; it reports whether a scroll view has it, so the move is no mouse's.
func (w *window) mouseTouchMove(at driver.Point) bool {
	if !w.mouseTouch {
		return false
	}
	w.touch(w.fingers.TouchMove(mouseTouchKey, at))
	return w.touching != nil && w.touching.pointer == mouseTouchPointer && w.touchMove(at)
}

// mouseTouchUp lets the primary button's touch go at at; it reports whether a scroll view had it, so the release presses nothing.
func (w *window) mouseTouchUp(at driver.Point) bool {
	if !w.mouseTouch {
		return false
	}
	return w.endMouseTouch(false, at)
}

// endMouseTouch ends the primary button's touch at at, lifted or cancelled; it reports whether a scroll view had it.
func (w *window) endMouseTouch(cancel bool, at driver.Point) bool {
	w.mouseTouch = false
	taken := false
	if w.touching != nil && w.touching.pointer == mouseTouchPointer {
		taken = w.touchUp()
	}
	if cancel {
		w.pressCancel()
		w.panLost()
		w.touch(w.fingers.TouchCancel(mouseTouchKey, at))
	} else {
		w.touch(w.fingers.TouchUp(mouseTouchKey, at))
	}
	w.releaseButtons(w.held) // not ReleaseCapture, whose WM_CAPTURECHANGED would cancel a tap's press
	return taken
}

// hoversMouse reports whether the mouse hovers views, shows scroll bars and reports its moves: not while it is a touch.
func hoversMouse() bool { return !mouseAsTouch }
