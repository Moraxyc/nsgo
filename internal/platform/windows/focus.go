//go:build windows

package windows

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// focusedView is the keyboard's field or ordinary view. Windows gives the native focus to the surface; the backend routes it within the tree.
func (w *window) focusedView() *view {
	if in := w.focusedField(); in != nil {
		return in.v
	}
	return w.controlFocus
}

// focusableView reports whether v is a keyboard stop: an enabled field, a live web view or a stop view, in no disabled view, that shows within the newest modal or above it.
func (w *window) focusableView(v *view) bool { return w.focusableIn(v, w.focusScope()) }

// focusableIn is focusableView for a focus scope the caller found once, as Tab does for every view.
func (w *window) focusableIn(v, scope *view) bool {
	if !w.reachableIn(v, scope) {
		return false
	}
	if v.field != nil {
		return v.field.focusable()
	}
	if v.web != nil {
		return v.web.focusable()
	}
	return v.viewProps().FocusStop(v.events)
}

// reachableIn reports whether v shows in the window, in no disabled view, within scope or above it.
func (w *window) reachableIn(v, scope *view) bool {
	if v == nil || v.deleted || !w.shown(v) || !reaches(scope, v) {
		return false
	}
	for p := v; p != nil; p = p.parent {
		if p.viewProps().Disabled {
			return false
		}
	}
	return true
}

// reaches reports whether the focus may go to v while scope is the newest modal: v is in it or above it.
func reaches(scope, v *view) bool { return isAncestor(scope, v) || above(v, scope) }

// focusView handles Ref.Focus and accessibility focus for either kind of stop, without moving to an invalid target or through a modal.
func (w *window) focusView(v *view) {
	if v != nil && v.web != nil {
		// An alert's field keeps the keyboard.
		if w.alertField() == nil && w.focusableView(v) && (!v.web.focused || w.focusDir != driver.NativeFocusProgrammatic) {
			w.clearCanvasFocus()
			w.setFocus(nil)
			w.revealView(v)
			v.web.takeFocusWith(w.focusDir)
		}
		return
	}
	if !w.focusableView(v) {
		return
	}
	// A page keeps the keyboard until the window takes it back.
	if wh := webViews.Load(); wh != nil {
		wh.blurFocused(w)
	}
	if w.heldView() == v {
		return
	}
	if v.field != nil {
		w.setFocus(v.field)
		return
	}
	w.clearCanvasFocus()
	w.setFocus(nil)
	w.controlFocus = v
	w.keyMatcher.Reset()
	w.report(v, driver.Event{Kind: driver.EventFocus, ID: v.id})
	w.uiaFocusChanged(v)
	w.revealView(v)
	if v.kind == driver.KindNative {
		w.focusComponent(v, w.focusDir)
	}
}

func (w *window) blurControl() {
	if v := w.controlFocus; v != nil {
		w.controlFocus = nil
		w.keyMatcher.Reset()
		w.blurComponent(v)
		if !v.deleted {
			w.report(v, driver.Event{Kind: driver.EventBlur, ID: v.id})
		}
	}
}

// keyboardStop reports whether v is a keyboard stop whatever modal shows: in the window, not hidden, an enabled field, a live web view or a stop view.
func (w *window) keyboardStop(v *view) bool { return w.focusableIn(v, w.view(w.root)) }

// coverFocus takes the focus off a field or stop that is no longer a keyboard stop. One a modal covers is kept in covered to get it back as the modal goes. A batch runs it before its focus requests, so a modal that focuses its own stop as it comes still gives the focus back to the stop it covered.
func (w *window) coverFocus() {
	if wv := w.focusedWeb(); wv != nil && !w.focusableView(wv.v) {
		wv.focusWindow()
		if w.keyboardStop(wv.v) {
			w.covered = append(w.covered, wv.v)
		}
	}
	v := w.heldView()
	if v == nil || w.focusableView(v) {
		return
	}
	w.blurAll()
	if w.keyboardStop(v) {
		w.covered = append(w.covered, v)
	}
}

// checkFocus runs after each batch's focus requests. Covered views that went, hid or stopped being stops are forgotten; one a closed modal uncovered gets the focus back if nothing has it by then, else it is forgotten too. The newest is checked first, so modals closing one after another each give back what they covered.
func (w *window) checkFocus() {
	w.coverFocus()
	if len(w.covered) == 0 {
		return
	}
	w.covered = slices.DeleteFunc(w.covered, func(v *view) bool { return !w.keyboardStop(v) })
	scope := w.focusScope()
	for n := len(w.covered); n > 0 && w.focusableIn(w.covered[n-1], scope); n-- {
		v := w.covered[n-1]
		w.covered = w.covered[:n-1]
		if w.heldView() == nil && w.focusedWeb() == nil {
			w.focusView(v)
		}
	}
}

// focusKeyUse returns the keys the view with the keyboard focus uses itself, which the keymap's bindings that yield them leave it (driver.FindKey).
func (w *window) focusKeyUse() driver.KeyUse {
	if w.editing() {
		return driver.KeyUseText
	}
	if v := w.controlFocus; v != nil && !v.deleted {
		return driver.FocusKeyUse(v.kind, v.viewProps().Role, v.events.Pressable())
	}
	return 0
}

const processKey = 0xe5 // VK_PROCESSKEY: an input method pre-processed the key

// originalVirtualKey recovers the virtual key an active IMM32 input method replaced with VK_PROCESSKEY.
func (w *window) originalVirtualKey(vk, lParam uintptr) uintptr {
	if vk != processKey {
		return vk
	}
	if w.hwnd != 0 {
		if orig, _, _ := immGetVirtualKey.Call(w.hwnd); orig != 0 && orig != processKey {
			return orig
		}
	}
	if scan := (lParam >> 16) & 0x1ff; scan&0xff != 0 {
		if scan&0x100 != 0 {
			scan = 0xe000 | (scan & 0xff)
		}
		layout, _, _ := activeKeyboardLayout.Call(0)
		const scanToVirtualKeyEx = 3
		if orig, _, _ := keyCodeVirtualKey.Call(scan, scanToVirtualKeyEx, layout); orig != 0 && orig != processKey {
			if u, ok := unsidedKeys[orig]; ok {
				return u
			}
			return orig
		}
	}
	return vk
}

// focusOnTyping, for a key that nextMessage did not see in the queue, as in a host's own message loop, gives the focus to the field that takes typed text (driver.MountItem.Field) as a key message starts some while nothing has it, and reports whether the input method took the key there. Else the message goes on, and its character to the field.
func (w *window) focusOnTyping(vk, lParam uintptr) bool {
	v := w.typingField(vk, lParam)
	if v == nil {
		return false
	}
	w.setFocus(v.field)
	if vk == processKey {
		return false
	}
	vk = w.originalVirtualKey(vk, lParam)
	v.field.keyPressed(vk) // TSF tells only of the keys the loop takes
	if !tsfKeyDown(vk, lParam) {
		v.field.endKeyWait()
		return false
	}
	return true
}

// typingField returns the view of the field that a key message starts typing into while nothing has the focus, nil when it starts none.
func (w *window) typingField(vk, lParam uintptr) *view {
	v := w.view(w.typing)
	realVK := w.originalVirtualKey(vk, lParam)
	if v == nil || v.field == nil || realVK == processKey || repeated(lParam) || w.editing() || w.focusedView() != nil || w.alert != nil || !w.focusableView(v) {
		return nil
	}
	name, _ := heldName(realVK)
	mods := keyMessageModifiers(lParam)
	mods.AltGraph = mods.Control && mods.Alt && !mods.Platform && altGraphTypes(realVK, lParam)
	if !driver.KeyTypes(name, positionOfKey(realVK, lParam), mods, false) {
		return nil
	}
	return v
}

// controlKey presses the focused pressable stop on Return or Space, once per physical press, after the keymap has had the key. A focusable view without press handlers leaves the key alone.
func (w *window) controlKey(vk, lParam uintptr) bool {
	v := w.controlFocus
	if !w.focusableView(v) || !v.events.Pressable() ||
		(vk != vkReturn && vk != vkSpace) {
		return false
	}
	if !repeated(lParam) {
		mods := modifiers()
		for _, kind := range []driver.EventKind{driver.EventPressDown, driver.EventPressUp, driver.EventPress} {
			w.report(v, driver.Event{Kind: kind, ID: v.id, Index: -1, Count: 1, Modifiers: mods})
		}
	}
	return true
}
