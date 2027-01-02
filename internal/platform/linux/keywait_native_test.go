//go:build linux && !android

package linux

import (
	"fmt"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// observeIMReset hooks GtkIMMulticontext's reset vfunc so tests can count
// whether GTK reset the focused editor's input method while a key was waiting.
func observeIMReset(t *testing.T, w *window) *atomic.Int32 {
	t.Helper()
	var newContext func() uintptr
	purego.RegisterLibFunc(&newContext, gtkLib, "gtk_im_multicontext_new")

	// GtkIMContextClass: GObjectClass (17 words), 6 signals, and 5 vfuncs
	// (set_client_widget, get_preedit_string, filter_keypress, focus_in,
	// focus_out) precede reset.
	const slot = (17 + 6 + 5) * unsafe.Sizeof(uintptr(0))
	var resets atomic.Int32
	var method *uintptr
	var original uintptr
	hook := purego.NewCallback(func(im uintptr) uintptr {
		resets.Add(1)
		if original != 0 {
			purego.SyscallN(original, im)
		}
		return 0
	})
	w.onLoop(t, func() {
		im := newContext()
		class := *(*uintptr)(cPointer(im))
		method = (*uintptr)(unsafe.Add(cPointer(class), slot))
		original, *method = *method, hook
		gObjectUnref(im)
	})
	t.Cleanup(func() { w.onLoop(t, func() { *method = original }) })
	return &resets
}

// TestValueAndSelectionWaitForAsyncIMKey verifies that when a key press is in
// flight to an editor's input method (as with IBus in asynchronous mode),
// Value and Selection updates wait without resetting GtkIMContext, transfer
// into field.State once preedit begins, drop as stale on a direct edit, or
// apply when the editor takes the key, blurs, or keyWaitTime expires (#7169).
func TestValueAndSelectionWaitForAsyncIMKey(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprintf("multiline=%t", multiline), func(t *testing.T) {
			for _, tc := range []struct {
				name     string
				resolve  func(w *window, v *view, ed uintptr)
				wantText string
				wantSel  [2]int
				wantComp bool
				endComp  string
			}{
				{
					name: "preedit starts then cancels",
					resolve: func(w *window, v *view, ed uintptr) {
						gSignalEmitByName(ed, cstr("preedit-changed"), cstr("日"))
					},
					wantText: "ab",
					wantSel:  [2]int{2, 2},
					wantComp: true,
					endComp:  "X",
				},
				{
					name: "direct commit drops stale value",
					resolve: func(w *window, v *view, ed uintptr) {
						if v.buffer != 0 {
							gtkTextBufferInsertAtCursor(v.buffer, cstr("n"), -1)
						} else {
							gSignalEmitByName(ed, cstr("insert-at-cursor"), cstr("n"))
						}
					},
					wantText: "abn",
					wantSel:  [2]int{3, 3},
				},
				{
					name: "editor key-pressed applies held value",
					resolve: func(w *window, v *view, ed uintptr) {
						ctrl := editorKeyController(ed)
						if ctrl == 0 {
							t.Error("editor has no IM-backed key controller")
							return
						}
						editorKeyCallback(ctrl, 'a', 38, 0, w.handle)
					},
					wantText: "X",
					wantSel:  [2]int{1, 1},
				},
				{
					name: "timeout applies held value",
					resolve: func(w *window, v *view, ed uintptr) {
						// Let keyWaitTimeoutCallback fire on its own.
					},
					wantText: "X",
					wantSel:  [2]int{1, 1},
				},
				{
					name: "blur applies held value",
					resolve: func(w *window, v *view, ed uintptr) {
						w.focusEntry(nil)
					},
					wantText: "X",
					wantSel:  [2]int{1, 1},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					title := "nsgo-keywait-" + tc.name
					w := startTestWindow(t, func(cx *core.Scope) core.Node {
						cx.SetTitle(title)
						return core.View{
							Style: core.Style{Width: driver.Pt(320), Height: driver.Pt(120), Background: driver.RGB(0xffffff)},
							Children: []core.Node{
								core.Input{
									DefaultValue: "ab",
									Multiline:    multiline,
									Style:        core.Style{Width: driver.Pt(300), Height: driver.Pt(80), FontSize: 16},
								},
							},
						}
					}, Options{Title: title, Width: 320, Height: 120})
					waitForTitle(t, w, title)
					v, ed, _ := waitFocusedEditor(t, w)
					resets := observeIMReset(t, w)

					w.onLoop(t, func() {
						w.selectRange(v, driver.TextRange{Start: 2, End: 2})
						resets.Store(0)
						// Simulate a key press taken asynchronously by the IM.
						w.keyPressedForField(v)
						w.setValue(v, "X", v.fs.Count)
						w.setSelection(v, driver.TextRange{Start: 1, End: 1}, 0)
						if got := w.editorText(v); got != "ab" {
							t.Errorf("text while key in flight = %q, want ab", got)
						}
						if s, e := w.selection(v); s != 2 || e != 2 {
							t.Errorf("selection while key in flight = %d-%d, want 2-2", s, e)
						}
						if n := resets.Load(); n != 0 {
							t.Errorf("gtk_im_context_reset called %d times while key in flight, want 0", n)
						}
						tc.resolve(w, v, ed)
					})

					waitFrameCondition(t, tc.name+" settled", func() bool {
						var ok bool
						w.onLoop(t, func() {
							s, e := w.selection(v)
							ok = w.keyWait.v == nil &&
								w.editorText(v) == tc.wantText &&
								s == tc.wantSel[0] && e == tc.wantSel[1] &&
								v.fs.Composing() == tc.wantComp
						})
						return ok
					})

					if tc.endComp == "" {
						return
					}
					w.onLoop(t, func() {
						gSignalEmitByName(ed, cstr("preedit-changed"), cstr(""))
					})
					waitFrameCondition(t, "held value applied after cancelled preedit", func() bool {
						var ok bool
						w.onLoop(t, func() {
							s, e := w.selection(v)
							ok = !v.fs.Composing() && w.editorText(v) == tc.endComp && s == 1 && e == 1
						})
						return ok
					})
				})
			}
		})
	}
}
