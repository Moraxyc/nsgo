//go:build linux && !android

package linux

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// What the app sets while an asynchronous GTK input method has a key.
//
// IBus's GTK 4 module in asynchronous mode (IBUS_ENABLE_SYNC_MODE=0) sends the
// key over D-Bus and returns TRUE from gtk_im_context_filter_keypress at once,
// so the first preedit arrives milliseconds later while the main loop serves
// other batches. Setting the editor's text or selection in that gap has GTK
// reset the input method, which clears the preedit and drops the first letter
// (#7169).
//
// A key press that can start a composition marks a wait on the focused editor
// before GTK delivers it to the editor's GtkEventControllerKey:
//
//   - synchronous input methods (IBus default, Fcitx 5, GtkIMContextSimple)
//     and keys the input method leaves alone end the wait synchronously via
//     preedit-changed, an edit (or MaxLength rejection), or the editor's own
//     key-pressed signal, never arming a timer;
//   - an asynchronous preedit transfers any held Value and Selection into
//     field.State once composing begins;
//   - an asynchronous commit increments field.State.Count so stale held items
//     are dropped and rebased;
//   - a focus loss, editor change/command, or keyWaitTime flushes what waited.

type keyWait struct {
	v     *view
	state keyWaitState
	src   uint32
}

var (
	cbEditorKey      uintptr
	cbKeyWaitTimeout uintptr
)

func init() {
	cbEditorKey = newCallback(editorKeyCallback)
	cbKeyWaitTimeout = newCallback(keyWaitTimeoutCallback)
}

// editorKeyController returns the editor's own GtkEventControllerKey that
// carries its GtkIMContext, or 0 when none is attached. GTK emits key-pressed
// on it only when gtk_im_context_filter_keypress returned FALSE.
func editorKeyController(editor uintptr) uintptr {
	if editor == 0 || gtkWidgetObserveControllers == nil || gtkEventControllerKeyGetType == nil || gtkEventControllerKeyGetIM == nil {
		return 0
	}
	controllers := gtkWidgetObserveControllers(editor)
	if controllers == 0 {
		return 0
	}
	defer gObjectUnref(controllers)
	key := gtkEventControllerKeyGetType()
	for i := range gListModelGetNItems(controllers) {
		c := gListModelGetItem(controllers, i)
		if c == 0 {
			continue
		}
		found := gTypeIsA(c, key) != 0 && gtkEventControllerKeyGetIM(c) != 0
		gObjectUnref(c)
		if found {
			return c
		}
	}
	return 0
}

// watchEditorKeys connects to the editor's own IM-backed key controller so a
// key the input method declines ends keyWait synchronously.
func (w *window) watchEditorKeys(v *view, editor uintptr) {
	if ctrl := editorKeyController(editor); ctrl != 0 {
		gSignalConnect(ctrl, "key-pressed", cbEditorKey, w.handle)
		w.entries[ctrl] = v
	}
}

func editorKeyCallback(controller uintptr, keyval, keycode, state uint32, data uintptr) int32 {
	if w, v := editorOf(controller, data); v != nil {
		w.endKeyWait(v)
	}
	return 0
}

func keyWaitTimeoutCallback(data uintptr) int32 {
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return 0
	}
	w.keyWait.src = 0
	if w.keyWait.v != nil {
		w.endKeyWait(w.keyWait.v)
	}
	return 0 // G_SOURCE_REMOVE
}

// keyPressedForField notes that a key press that may start a composition is
// entering v's editor.
func (w *window) keyPressedForField(v *view) {
	if v == nil || v.deleted || v.entry == 0 || w.focus != v || w.closing.Load() {
		return
	}
	in := v.inputConfig()
	if in.Readonly || in.Disabled || v.preedit.active {
		return
	}
	if w.keyWait.v != nil && w.keyWait.v != v {
		w.endKeyWait(w.keyWait.v)
	}
	w.keyWait.v = v
	if w.keyWait.state.press(time.Now()) {
		w.armKeyWaitTimer(keyWaitTime)
	}
}

func (w *window) armKeyWaitTimer(d time.Duration) {
	w.cancelKeyWaitTimer()
	if w.closing.Load() || gTimeoutAdd == nil {
		return
	}
	ms := uint32(max(d.Milliseconds(), 1))
	w.keyWait.src = gTimeoutAdd(ms, cbKeyWaitTimeout, w.handle)
}

func (w *window) cancelKeyWaitTimer() {
	if w.keyWait.src != 0 {
		gSourceRemove(w.keyWait.src)
		w.keyWait.src = 0
	}
}

// cancelKeyWait drops any key wait on v (or on any view when v == nil) without
// applying held items, for editor and window teardown.
func (w *window) cancelKeyWait(v *view) {
	if v != nil && w.keyWait.v != v {
		return
	}
	w.cancelKeyWaitTimer()
	w.keyWait = keyWait{}
}

// endKeyWait ends an in-flight key wait on v and replays any held value and
// selection: into field.State if a composition started, dropped if the key
// edited the text, or applied to GTK if the key started nothing.
func (w *window) endKeyWait(v *view) {
	if v == nil || w.keyWait.v != v {
		return
	}
	w.cancelKeyWaitTimer()
	val, sel := w.keyWait.state.take()
	w.keyWait.v = nil
	if v.deleted || v.entry == 0 || w.closing.Load() {
		return
	}
	if val != nil {
		w.setValue(v, val.text, val.count)
	}
	if sel != nil {
		w.setSelection(v, sel.r, sel.count)
	}
}

func (w *window) holdKeyWaitValue(v *view, text string, count uint32) bool {
	if w.keyWait.v != v || v.fs.Composing() {
		return false
	}
	now := time.Now()
	if _, ok := w.keyWait.state.active(now); !ok {
		w.endKeyWait(v)
		return false
	}
	held, arm := w.keyWait.state.holdValue(text, count, now)
	if arm > 0 {
		w.armKeyWaitTimer(arm)
	}
	return held
}

func (w *window) holdKeyWaitSelection(v *view, r driver.TextRange, count uint32) bool {
	if w.keyWait.v != v || v.fs.Composing() {
		return false
	}
	now := time.Now()
	if _, ok := w.keyWait.state.active(now); !ok {
		w.endKeyWait(v)
		return false
	}
	held, arm := w.keyWait.state.holdSelection(r, count, v.fs.Count, now)
	if arm > 0 {
		w.armKeyWaitTimer(arm)
	}
	return held
}
