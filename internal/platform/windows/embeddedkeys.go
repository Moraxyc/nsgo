//go:build windows

package windows

import (
	"time"
	"unsafe"
)

// The first keys of an embedded view. The host's message loop takes them, and an input method decides about a key as the loop takes it, before any message hook hears of it, so nextMessage's waits cannot be the host's and a hook comes too late. Raw input does not: Windows queues a key's WM_INPUT ahead of its WM_KEYDOWN, and dispatches it to the view however the loop takes messages. So while a key may meet an input method that is not open yet, or give FocusOnTyping's field the focus, the view hears the keyboard's raw input, and makes the field ready before the loop gets to the key (#6791).

const (
	rawKeyboardUsage = 6
	rawKeyboardType  = 1 // RIM_TYPEKEYBOARD
	rawKeyUp         = 1 // RI_KEY_BREAK
	rawKeyExtended   = 2 // RI_KEY_E0

	imeSwitchTimer = 10
)

type rawKeyboardInput struct {
	Header                 rawInputHeader
	MakeCode, Flags, _, VK uint16
	Message, Extra         uint32
}

// followRawKeys starts or stops hearing the keyboard's raw input as an embedded view with the keyboard has a use for it. A process has one such registration, so one the host made stays, and the view then goes without.
func (w *window) followRawKeys() {
	if !w.embedded {
		return
	}
	focus, _, _ := getFocus.Call()
	wanted := !w.destroyed && focus == w.hwnd && (imeSwitch.w == w || w.typing != 0 && w.focus == nil)
	if wanted == w.rawKeys {
		return
	}
	registration, ok := rawInputRegistration(rawKeyboardUsage)
	switch {
	case !ok:
	case wanted && registration.Target == 0 && registration.Flags == ridevRemove:
		w.rawKeys = setRawInput(rawInputDevice{UsagePage: rawInputPage, Usage: rawKeyboardUsage, Target: w.hwnd})
		if w.rawKeys && w.focus == nil {
			w.openIMEAhead()
		}
	case !wanted:
		w.rawKeys = false
		if registration.Target == w.hwnd {
			setRawInput(rawInputDevice{UsagePage: rawInputPage, Usage: rawKeyboardUsage, Flags: ridevRemove})
		}
	}
}

// rawKey hears a key ahead of its message: one that types into FocusOnTyping's field gives it the focus, and any waits for an input method that is opening.
func (w *window) rawKey(handle uintptr) {
	if !w.rawKeys {
		return
	}
	var raw rawKeyboardInput
	size := uint32(unsafe.Sizeof(raw))
	n, _, _ := getRawInput.Call(handle, ridInput, uintptr(unsafe.Pointer(&raw)), uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(raw.Header))
	if int32(n) <= 0 || raw.Header.Type != rawKeyboardType || raw.Flags&rawKeyUp != 0 || raw.Message != wmKeyDown {
		return
	}
	// Without an input method the key's own message does (focusOnTyping).
	if w.focus == nil && inputMethodActive() {
		vk, lParam := uintptr(raw.VK), 1|uintptr(raw.MakeCode&0xff)<<16
		if raw.Flags&rawKeyExtended != 0 {
			lParam |= 1 << 24
		}
		if keyDown(vk) {
			lParam |= 1 << 30 // a repeat
		}
		if !w.typeInto(&msg{Hwnd: w.hwnd, Message: wmKeyDown, WParam: vk, LParam: lParam}) {
			w.imeSettled() // a key that is no text for an input method opened ahead
		}
	}
	if imeSwitch.w == w {
		w.waitForInputMethod()
	}
}

// openIMEAhead opens the input method once for a view that has FocusOnTyping's field and nothing focused, and detaches it after the wait (imeSettled), so the first key finds one that is open and need not hold the host's loop: its letter shows after some 20 ms rather than 165.
func (w *window) openIMEAhead() {
	if w.imeAhead || w.imeWaited || w.imeState.enabled || !inputMethodActive() {
		return
	}
	w.imeAhead = true
	immAssociateContextEx.Call(w.hwnd, 0, iaceDefault)
	w.awaitIME()
	if imeSwitch.w != w {
		immAssociateContextEx.Call(w.hwnd, 0, 0)
	}
}

// waitForInputMethod holds the host's loop, which would take the key next, until the wait is over, serving only what opens the input method and what is sent to the thread's windows.
func (w *window) waitForInputMethod() {
	var m msg
	for imeSwitch.w == w {
		if w.nextInputMethodMessage(&m) {
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
			continue
		}
		left := time.Until(imeSwitch.until)
		if left <= 0 {
			w.imeReady()
			return
		}
		msgWaitForMultipleObjectsEx.Call(0, 0, uintptr(left/time.Millisecond)+1, qsPosted|qsTimer|qsSent, 0)
	}
}

// nextInputMethodMessage takes the next message an input method opens or starts over on, from the thread's dispatcher queue, on whose messages and timers Microsoft Pinyin opens, what the text services post to the thread, and what is posted to w's IME window. Served only once the host's loop runs again, they make the input method drop the keys taken by then.
func (w *window) nextInputMethodMessage(m *msg) bool {
	private, _, _ := registerWindowMessageW.Call(uintptr(unsafe.Pointer(wide("MSUIM.Msg.Private"))))
	if private != 0 && peekMessage(m, private, private, pmRemove) {
		return true
	}
	if ime, _, _ := immGetDefaultIMEWnd.Call(w.hwnd); ime != 0 {
		if took, _, _ := peekMessageW.Call(uintptr(unsafe.Pointer(m)), ime, 0, 0, pmRemove); took != 0 {
			return true
		}
	}
	const messageOnly = ^uintptr(2) // HWND_MESSAGE
	thread, _, _ := getCurrentThreadID.Call()
	class := uintptr(unsafe.Pointer(wide("SystemUserAdapterWindowClass")))
	for queue, _, _ := findWindowExW.Call(messageOnly, 0, class, 0); queue != 0; queue, _, _ = findWindowExW.Call(messageOnly, queue, class, 0) {
		if of, _, _ := getWindowThreadProcessID.Call(queue, 0); of != thread {
			continue
		}
		if took, _, _ := peekMessageW.Call(uintptr(unsafe.Pointer(m)), queue, 0, 0, pmRemove); took != 0 {
			return true
		}
	}
	return false
}

// typedRaw reports whether a key message is the one rawKey gave the field the focus for, whose stages before the field it has been through.
func (w *window) typedRaw(lParam uintptr) bool {
	typed := w.typed
	w.typed = msg{}
	return w.embedded && typed.Message == wmKeyDown && typed.LParam == lParam
}
