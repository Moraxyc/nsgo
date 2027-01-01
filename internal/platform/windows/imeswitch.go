//go:build windows

package windows

import (
	"time"
	"unsafe"
)

// The keys right after a focus. The first time a window with the input method detached gets it back (updateIME), Windows opens the input method some time after ImmAssociateContextEx, on messages it posts to the thread, and until then loses what is typed: it ends a composition a key has started, keeping its letter, and lets a key that types into a field through as a plain letter. So the message loop (nextMessage) leaves the keys in the queue for that long. FocusOnTyping's key too stays there until its field has the focus, as Windows' own input methods take a key only as it leaves the queue, never one offered later (#6737).

const (
	pmRemove   = 0x0001
	wmKeyFirst = 0x0100
	wmKeyLast  = 0x0109

	// imeSwitchTime is how long the keys wait. Microsoft Pinyin opens within 23 to 76 ms, but the wait does not end there: some 70 ms after opening it at times commits what is composed by then (14 of 852 tries in embedded views, against none of 1,260 after the whole wait).
	imeSwitchTime = 150 * time.Millisecond

	qsAllButKeys = 0x04ff &^ 0x0001 // QS_ALLINPUT without QS_KEY
	qsPosted     = 0x0008           // QS_POSTMESSAGE
	qsTimer      = 0x0010           // QS_TIMER
	qsSent       = 0x0040           // QS_SENDMESSAGE

	profileMgrGetActiveProfile = 10 // ITfInputProcessorProfileMgr
	profileTextService         = 1  // TF_PROFILETYPE_INPUTPROCESSOR
)

var (
	clsidTFInputProcessorProfiles = parseGUID("33c53a50-f456-4884-b049-85fd643ecfed")
	iidTfInputProcessorProfileMgr = parseGUID("71c6e74c-0f28-11d8-a82a-00065b84435c")
	guidTFCatTipKeyboard          = parseGUID("34745c63-b2f0-4784-8b67-5e12c8701a31")

	immGetDefaultIMEWnd         = imm32.NewProc("ImmGetDefaultIMEWnd")
	immGetOpenStatus            = imm32.NewProc("ImmGetOpenStatus")
	msgWaitForMultipleObjectsEx = user32.NewProc("MsgWaitForMultipleObjectsEx")
	waitMessage                 = user32.NewProc("WaitMessage")
	findWindowExW               = user32.NewProc("FindWindowExW")
)

// imeSwitch is the window whose input method Windows is opening.
var imeSwitch struct {
	w     *window // nil when none is
	until time.Time
}

// tfInputProcessorProfile is TF_INPUTPROCESSORPROFILE.
type tfInputProcessorProfile struct {
	Type                     uint32
	Language                 uint16
	Class, Profile, Category guid
	Substitute               uintptr
	Caps                     uint32
	Layout                   uintptr
	Flags                    uint32
}

// inputMethodActive reports whether the thread types with an input method, not a plain keyboard layout, for which ImmIsIME says yes as well.
func inputMethodActive() bool {
	layout, profile := activeInput()
	return layout>>28&0xf == 0xe || profile == profileTextService // IMM32's own, or a text service
}

// activeInput returns the thread's keyboard layout and the type of its active input profile, 0 when Windows does not say. Tests replace it.
var activeInput = func() (layout uintptr, profile uint32) {
	layout, _, _ = activeKeyboardLayout.Call(0)
	var profiles *comObject
	if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidTFInputProcessorProfiles)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidTfInputProcessorProfileMgr)), uintptr(unsafe.Pointer(&profiles))); failed(hr) || profiles == nil {
		return layout, 0
	}
	defer profiles.release()
	var active tfInputProcessorProfile
	if hr := profiles.call(profileMgrGetActiveProfile, uintptr(unsafe.Pointer(&guidTFCatTipKeyboard)), uintptr(unsafe.Pointer(&active))); hr != sOK {
		return layout, 0
	}
	return layout, active.Type
}

// awaitIME makes the keys wait until Windows has opened w's input method, if w has the keyboard and types with one that is not open yet, once for each window: Windows opens it then, or the user keeps it closed.
func (w *window) awaitIME() {
	if focus, _, _ := getFocus.Call(); w.imeWaited || focus != w.hwnd {
		return
	}
	var open uintptr
	w.withContext(func(himc uintptr) { open, _, _ = immGetOpenStatus.Call(himc) })
	if open != 0 || !inputMethodActive() {
		return
	}
	imeSwitch.w, imeSwitch.until = w, time.Now().Add(imeSwitchTime)
	if w.embedded {
		// No loop of NSGo's ends the wait if no key comes.
		setTimer.Call(w.hwnd, imeSwitchTimer, uintptr(imeSwitchTime/time.Millisecond), 0)
	}
}

// imeReady lets the keys go on after the wait.
func (w *window) imeReady() {
	w.imeWaited = true
	w.imeSettled()
}

// imeSettled lets the keys go on, as the wait is over, or w has no input method or keyboard any more.
func (w *window) imeSettled() {
	if imeSwitch.w != w {
		return
	}
	imeSwitch.w = nil
	if w.embedded {
		if w.imeAhead && !w.imeState.enabled {
			immAssociateContextEx.Call(w.hwnd, 0, 0)
		}
		killTimer.Call(w.hwnd, imeSwitchTimer)
		w.followRawKeys()
	}
}

// nextMessage is GetMessageW, which leaves the keys in the queue while an input method opens and gives a key that types into FocusOnTyping's field the focus there first.
func nextMessage(m *msg, own func(t *window) bool) int32 {
	for {
		if imeSwitch.w != nil {
			if peekMessage(m, 0, wmKeyFirst-1, pmRemove) || peekMessage(m, wmKeyLast+1, 0xffffffff, pmRemove) {
				if m.Message == wmQuit {
					return 0
				}
				return 1
			}
			// What those peeks sent may have ended the wait.
			if imeSwitch.w == nil {
				continue
			}
			if left := time.Until(imeSwitch.until); left > 0 {
				msgWaitForMultipleObjectsEx.Call(0, 0, uintptr(left/time.Millisecond)+1, qsAllButKeys, 0)
				continue
			}
			imeSwitch.w.imeReady()
		}
		if !anyTyping() {
			break
		}
		if !peekMessage(m, 0, 0, pmNoRemove) {
			waitMessage.Call()
			continue
		}
		if t := windows[m.Hwnd]; t == nil || !own(t) || !t.typeInto(m) {
			break
		}
	}
	r, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(m)), 0, 0, 0)
	return int32(r)
}

func peekMessage(m *msg, first, last, flags uintptr) bool {
	r, _, _ := peekMessageW.Call(uintptr(unsafe.Pointer(m)), 0, first, last, flags)
	return r != 0
}

// anyTyping reports whether a window has a field that takes typed text.
func anyTyping() bool {
	for _, w := range windows {
		if w.typing != 0 {
			return true
		}
	}
	return false
}

// typeInto focuses FocusOnTyping's field for a key still in the queue that types into it, so the key leaves the queue as the field's, and reports whether it did. A key a shortcut takes is left to serveMessage.
func (w *window) typeInto(m *msg) bool {
	if m.Message != wmKeyDown || m.WParam == processKey || activePreview != nil || w.ignoreTestInput(m.Message) || w.shortcutTakes(m.WParam, m.LParam) {
		return false
	}
	v := w.typingField(m.WParam, m.LParam)
	if v == nil {
		return false
	}
	// What serveMessage does with the key before FocusOnTyping, while nothing has the focus yet: with no view to hear it, keyDown only reports it to a surface that asked for held keys.
	w.reportModality(m.Message, m.WParam, m.LParam)
	w.keyDown(m.WParam, m.LParam)
	w.typed = *m
	w.setFocus(v.field)
	return true
}

// typedInto reports whether m is the key typeInto focused the field for. An input method may have replaced its virtual key since.
func (w *window) typedInto(m *msg) bool {
	return m.Message == wmKeyDown && w.typed.Message == wmKeyDown && w.typed.Time == m.Time && w.typed.LParam == m.LParam
}
