//go:build windows

package windows

import (
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// What the app sets while an input method has a key.
//
// TSF hands a key to the input method as the message loop takes it from the queue, and the composition the key starts comes some milliseconds later: Microsoft Pinyin takes about five, in which the loop serves other messages. A text or selection set in the field then cancels the start, and the letter is lost without a trace (#7064). So the field hears of each key from TSF (ITfKeyTraceEventSink), before the input method does, and what the app sets waits until what the key does is known:
//
//   - a composition starts: field.State holds both until it ends;
//   - the text is edited, as by a punctuation mark the input method inserts at once: both are stale;
//   - the input method leaves the key, whose WM_KEYDOWN comes: both are set before the key types;
//   - the key's release comes, which TSF tells of only once the input method is done with its press: the key started nothing, and both are set;
//   - the field loses the focus, or keyWaitTime passes, as with a key held down.

const (
	keyWaitTimer = 11
	keyWaitTime  = 500 * time.Millisecond
)

// keyWait is a field's key that the input method may have, and what waits for it.
type keyWait struct {
	key       uintptr // the virtual key, 0 for none
	value     *waitingValue
	selection *waitingSelection // set after value
}

// waitingValue is an ItemInputValue.
type waitingValue struct {
	text  string
	count uint32
}

// waitingSelection is an ItemSelection.
type waitingSelection struct {
	r     driver.TextRange
	count uint32
}

func (k *keyWait) empty() bool { return k.value == nil && k.selection == nil }

// keyPressed notes that the input method is about to get a key, unless it composes: one that has ended counts as over before wmTSFComposition reports it.
func (in *textInput) keyPressed(vk uintptr) {
	if re := in.re; re != nil && re.tsfCurrent == nil && (!re.composing || re.tsfComposing) {
		in.wait.key = vk
	}
}

// keyReleased notes that the input method is done with a key. The loop is still taking a message, so what waited is set as wmTSFComposition is served.
func (in *textInput) keyReleased(vk uintptr) {
	if in.wait.key != vk {
		return
	}
	in.wait.key = 0
	if !in.wait.empty() {
		postMessageW.Call(in.w.hwnd, wmTSFComposition, 0, 0)
	}
}

// waitsForKey reports whether what the app sets now must wait: the input method has a key and shows no composition yet.
func (in *textInput) waitsForKey() bool {
	if in.wait.key == 0 || in.fs.Composing() {
		return false
	}
	if in.wait.empty() {
		setTimer.Call(in.w.hwnd, keyWaitTimer, uintptr(keyWaitTime/time.Millisecond), 0)
	}
	return true
}

// endKeyWait sets what waited for a key, the value and then the selection, unless the user edited the text since, or has field.State hold it for a composition that has started.
func (in *textInput) endKeyWait() {
	k := in.wait
	in.wait = keyWait{}
	if k.empty() {
		return
	}
	killTimer.Call(in.w.hwnd, keyWaitTimer)
	if k.value != nil {
		in.setValue(k.value.text, k.value.count)
	}
	if k.selection != nil {
		in.setSelection(k.selection.r, k.selection.count)
	}
}

// keyArrived ends the wait for a key message that came to the window, which the input method left alone. IMM32 marks the ones it takes as processKey.
func (w *window) keyArrived(message uint32, vk uintptr) {
	if message != wmKeyDown && message != wmSysKeyDown || vk == processKey {
		return
	}
	if in := w.focusedField(); in != nil {
		in.endKeyWait()
	}
}

// tsfKeySink is the key trace sink a focused field has on the thread's TSF manager. It stays pinned as tsfSink does.
type tsfKeySink struct {
	vtbl *[5]uintptr
	refs atomic.Int32
	pin  runtime.Pinner

	host   *richEditHost
	source *comObject // the thread manager's ITfSource
	cookie uint32
}

func tsfKeySinkQueryInterface(s *tsfKeySink, iid *guid, out *unsafe.Pointer) uintptr {
	if out == nil {
		return ePointer
	}
	if iid != nil && (*iid == iidUnknown || *iid == iidTfKeyTraceEventSink) {
		*out = unsafe.Pointer(s)
		s.refs.Add(1)
		return sOK
	}
	*out = nil
	return eNoInterface
}

func tsfKeySinkAddRef(s *tsfKeySink) uintptr { return uintptr(s.refs.Add(1)) }

func tsfKeySinkRelease(s *tsfKeySink) uintptr {
	n := s.refs.Add(-1)
	if n == 0 {
		tsfSinksMu.Lock()
		delete(tsfKeySinks, s)
		tsfSinksMu.Unlock()
		s.pin.Unpin()
	}
	return uintptr(n)
}

func tsfKeySinkOnKeyTraceDown(s *tsfKeySink, vk, lParam uintptr) uintptr {
	if s.host != nil && s.host.in != nil {
		s.host.in.keyPressed(vk)
	}
	return sOK
}

func tsfKeySinkOnKeyTraceUp(s *tsfKeySink, vk, lParam uintptr) uintptr {
	if s.host != nil && s.host.in != nil {
		s.host.in.keyReleased(vk)
	}
	return sOK
}

// adviseKeys has the field hear of the keys TSF gives the input method.
func (h *richEditHost) adviseKeys() {
	if h.tsfKeys != nil {
		return
	}
	threadMgr := tsfThreadMgr()
	if threadMgr == nil {
		return
	}
	source := threadMgr.query(&iidTfSource)
	threadMgr.release()
	if source == nil {
		return
	}
	s := &tsfKeySink{vtbl: &tsfKeySinkVtbl, host: h, source: source}
	s.refs.Store(1)
	s.pin.Pin(s)
	tsfSinksMu.Lock()
	tsfKeySinks[s] = struct{}{}
	tsfSinksMu.Unlock()
	if failed(source.call(sourceAdviseSink, uintptr(unsafe.Pointer(&iidTfKeyTraceEventSink)), uintptr(unsafe.Pointer(s)),
		uintptr(unsafe.Pointer(&s.cookie)))) {
		releaseAll(&source)
		tsfKeySinkRelease(s)
		return
	}
	h.tsfKeys = s
}

// unadviseKeys stops hearing of them.
func (h *richEditHost) unadviseKeys() {
	s := h.tsfKeys
	if s == nil {
		return
	}
	h.tsfKeys = nil
	s.host = nil
	s.source.call(sourceUnadviseSink, uintptr(s.cookie))
	releaseAll(&s.source)
	tsfKeySinkRelease(s)
}
