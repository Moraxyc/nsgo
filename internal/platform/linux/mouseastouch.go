//go:build linux && !android

package linux

import "github.com/nsgo-dev/nsgo/internal/driver"

// The mouse as a touchscreen's finger (driver.ItemMouseAsTouch). While mouseAsTouch, a press of the primary button goes where a touchscreen's goes (pointerDownAt): a drag scrolls the scroll views under it, it selects no text, presses no window edge and pans as a touch; it is a touch's finger (finger.Fingers.TouchDown under mouseTouchKey) rather than the mouse's finger 0; and the mouse hovers nothing and reports no moves or primary button, as a touchscreen does not. The other buttons, the wheel and touchpads stay the mouse's. Every window shares the setting, which the app's main thread alone touches.
var mouseAsTouch bool

// mouseTouchKey is the touch key the primary button's finger is known by while it is a touch: no GDK event sequence is this.
const mouseTouchKey = ^uintptr(0)

// setMouseAsTouch turns the mouse into a touch, or back, in every window, ending the touch or press the button holds and updating what the pointer hovers.
func setMouseAsTouch(on bool) {
	if mouseAsTouch == on {
		return
	}
	mouseAsTouch = on
	windowHandles.Range(func(_, v any) bool {
		w := v.(*window)
		if w.closing.Load() {
			return true
		}
		if w.mouseTouch {
			w.mouseTouch = false
			w.touch(w.fingers.TouchCancel(mouseTouchKey, w.lastTouch(mouseTouchKey)))
		} else {
			w.touch(w.fingers.Cancel(w.lastPointer))
		}
		w.hoverViews()
		w.hoverBars(w.lastPointer)
		return true
	})
}

// mouseTouches reports whether a press of button by device is the mouse's primary button as a touch.
func mouseTouches(button uint32, device uintptr) bool {
	return mouseAsTouch && button == 1 && !isTouch(device)
}

// mouseTouchDown reports the primary button going down at at as a touch's finger.
func (w *window) mouseTouchDown(at driver.Point) {
	w.mouseTouch = true
	w.touch(w.fingers.TouchDown(mouseTouchKey, w.listensTouches(), at))
}

// mouseTouchMove reports the primary button's touch moving to at.
func (w *window) mouseTouchMove(at driver.Point) {
	if w.mouseTouch {
		w.touch(w.fingers.TouchMove(mouseTouchKey, at))
	}
}

// mouseTouchUp reports the primary button's touch lifting at at.
func (w *window) mouseTouchUp(at driver.Point) {
	if w.mouseTouch {
		w.mouseTouch = false
		w.touch(w.fingers.TouchUp(mouseTouchKey, at))
	}
}

// hoversMouse reports whether the mouse hovers views and reports its moves and buttons: not while it is a touch.
func hoversMouse() bool { return !mouseAsTouch }

// leftAsTouch reports whether btn is the primary button as a touch, which reports no mouse button; one held since before the mouse became a touch is still reported as it goes up.
func (w *window) leftAsTouch(btn driver.MouseButton) bool {
	if btn != driver.MouseButtonLeft || !mouseAsTouch {
		return false
	}
	_, held := w.mouseHeld[btn]
	return !held
}
