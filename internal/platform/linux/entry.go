//go:build linux && !android

package linux

import (
	"runtime"
	"slices"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// setClipboard puts text on the clipboard.
func (w *window) setClipboard(text string) {
	clip := gdkDisplayGetClipboard(gdkDisplayGetDefault())
	if clip == 0 {
		return
	}
	gdkClipboardSetText(clip, cstr(text))
}

// clipboardWrite is the text the app last put on the clipboard with ItemSetClipboard and a reference to the content provider that holds it, so an expiry clears only that; on GTK's thread, shared by every window as the clipboard is.
var clipboardWrite struct {
	text    string
	content uintptr
}

// writeClipboardText answers an ItemSetClipboard, with its HTML unless "". A sensitive text goes with x-kde-passwordManagerHint set to secret, which KDE's Klipper and other clipboard managers read as a password manager's and leave out of their history. With primary set its text replaces the primary selection instead.
func (w *window) writeClipboardText(text, html string, sensitive, primary bool) {
	if primary {
		clip := displayPrimaryClipboard()
		if clip == 0 {
			return
		}
		if text == "" {
			gdkClipboardSetContent(clip, 0)
		} else {
			gdkClipboardSetText(clip, cstr(text))
		}
		return
	}
	clip := gdkDisplayGetClipboard(gdkDisplayGetDefault())
	if clip == 0 {
		return
	}
	forgetClipboardWrite()
	reps := []driver.ClipboardRepresentation{{Type: "text/plain", Data: []byte(text)}}
	if html != "" {
		reps = append(reps, driver.ClipboardRepresentation{Type: "text/html", Data: []byte(html)})
	}
	if sensitive {
		reps = append(reps, driver.ClipboardRepresentation{Type: "x-kde-passwordManagerHint", Data: []byte("secret")})
	}
	if len(reps) == 1 {
		gdkClipboardSetText(clip, cstr(text))
	} else if !w.setClipboardItem(driver.ClipboardItem{Representations: reps}) {
		return
	}
	// GDK answers the provider while this process owns the clipboard; the reference keeps its address from being reused by another.
	if content := gdkClipboardGetContent(clip); content != 0 {
		clipboardWrite.text, clipboardWrite.content = text, gObjectRef(content)
	}
}

// clearClipboard answers an ItemClearClipboard: it empties the clipboard if it still holds the provider writeClipboardText set for text.
func (w *window) clearClipboard(text string) {
	clip := gdkDisplayGetClipboard(gdkDisplayGetDefault())
	if clip == 0 || text == "" || clipboardWrite.text != text || clipboardWrite.content == 0 || gdkClipboardGetContent(clip) != clipboardWrite.content {
		return
	}
	gdkClipboardSetContent(clip, 0)
	forgetClipboardWrite()
}

func forgetClipboardWrite() {
	if clipboardWrite.content != 0 {
		gObjectUnref(clipboardWrite.content)
	}
	clipboardWrite.text, clipboardWrite.content = "", 0
}

// setClipboardItem writes a multi-representation item to the GDK clipboard as
// a union of MIME content providers.
func (w *window) setClipboardItem(item driver.ClipboardItem) bool {
	clip := gdkDisplayGetClipboard(gdkDisplayGetDefault())
	if clip == 0 || len(item.Representations) == 0 {
		return false
	}
	seen := make(map[string]bool, len(item.Representations)+1)
	var providers []uintptr
	add := func(mime string, data []byte) {
		if mime == "" || seen[mime] {
			return
		}
		seen[mime] = true
		var ptr unsafe.Pointer
		if len(data) > 0 {
			ptr = unsafe.Pointer(&data[0])
		}
		b := gBytesNew(ptr, uintptr(len(data)))
		if b == 0 {
			return
		}
		p := gdkContentProviderNewForBytes(cstr(mime), b)
		gBytesUnref(b)
		if p != 0 {
			providers = append(providers, p)
		}
	}
	for _, rep := range item.Representations {
		if rep.Type == "text/plain" {
			add("text/plain;charset=utf-8", rep.Data)
		}
		add(rep.Type, rep.Data)
	}
	if len(providers) == 0 {
		return false
	}
	var content uintptr
	if len(providers) == 1 {
		content = providers[0]
	} else {
		// gdk_content_provider_new_union takes ownership of each provider element.
		content = gdkContentProviderNewUnion(&providers[0], uintptr(len(providers)))
		runtime.KeepAlive(providers)
	}
	if content == 0 {
		return false
	}
	ok := gdkClipboardSetContent(clip, content) != 0
	gObjectUnref(content)
	return ok
}

// showAlert queues a native alert and shows the next one when the last
// has been answered.
func (w *window) showAlert(a *driver.AlertConfig) {
	w.alerts = append(w.alerts, *a)
	if !w.alerting {
		w.nextAlert()
	}
}

// nextAlert shows the first queued alert, if any.
func (w *window) nextAlert() {
	if w.alerting || len(w.alerts) == 0 {
		return
	}
	a := w.alerts[0]
	w.alerts = w.alerts[1:]
	w.alerting, w.alertingID, w.alertShown = true, a.ID, a
	// The constructor formats its message: a NULL format crashes GTK.
	dialog := gtkAlertDialogNew(cstr(""))
	if a.Title != "" {
		gtkAlertDialogSetMessage(dialog, cstr(a.Title))
	}
	if a.Message != "" {
		gtkAlertDialogSetDetail(dialog, cstr(a.Message))
	}
	labels := make([]string, len(a.Actions))
	cancel, def := -1, 0
	for i, act := range a.Actions {
		labels[i] = act.Label
		if act.Role == driver.AlertCancel && cancel < 0 {
			cancel = i
		}
		if act.Role == driver.AlertDefault {
			def = i
		}
	}
	if len(labels) > 0 {
		strs := stringArray(labels)
		gtkAlertDialogSetButtons(dialog, strs.array())
		runtime.KeepAlive(strs)
		gtkAlertDialogSetDefaultButton(dialog, int32(def))
		if cancel >= 0 {
			gtkAlertDialogSetCancelButton(dialog, int32(cancel))
		}
	}
	before := w.dialogs()
	gtkAlertDialogChoose(dialog, w.toplevel(), 0, cbAlertChosen, w.handle)
	for _, d := range w.dialogs() {
		if slices.Contains(before, d) {
			continue
		}
		// Escape and the window manager's close destroy the window GTK just made, and GTK then destroys it once more as the choice is read, though it held no reference to it. This one keeps it until then.
		gObjectSetData(dialog, cstr(alertWindowKey), gObjectRef(d))
		if !dismissible(&a) {
			// GTK's alerts close both ways with no way to say otherwise, so the window refuses to.
			gSignalConnect(d, "close-request", cbAlertStays, 0)
		}
		if a.Input != nil && !a.Sheet {
			w.addAlertField(d, &a)
		}
	}
}

// alertWindowKey names the window of a GtkAlertDialog in the dialog's data.
const alertWindowKey = "nsgo-alert-window"

// dismissible reports whether the user may close a without choosing one of its actions.
func dismissible(a *driver.AlertConfig) bool {
	return a.Cancelable || len(a.Actions) == 0 || slices.ContainsFunc(a.Actions, func(act driver.AlertAction) bool { return act.Role == driver.AlertCancel })
}

// alertStaysCallback keeps an alert open when something other than its buttons would close it.
func alertStaysCallback(dialog, data uintptr) int32 { return 1 }

// dialogs lists the windows GTK shows over w's.
func (w *window) dialogs() []uintptr {
	var out []uintptr
	tops := gtkWindowGetToplevels()
	for i := range gListModelGetNItems(tops) {
		win := gListModelGetItem(tops, i)
		if gtkWindowGetTransientFor(win) == w.toplevel() {
			out = append(out, win)
		}
		gObjectUnref(win) // GTK holds its toplevels
	}
	return out
}

func alertChosenCallback(dialog uintptr, result uintptr, data uintptr) {
	shown := gObjectGetData(dialog, cstr(alertWindowKey))
	index := int(gtkAlertDialogChooseFinish(dialog, result, 0))
	if shown != 0 {
		gObjectUnref(shown)
	}
	gObjectUnref(dialog)
	w := windowOf(data)
	if w == nil {
		return
	}
	ev := driver.Event{Kind: driver.EventAlert, Count: w.alertingID, Index: index}
	if f := w.alertField; f != nil {
		ev.Text, ev.Finished = f.text, true
		w.alertField = nil
	}
	if !w.closing.Load() {
		w.engine.Dispatch(ev)
	}
	w.alerting = false
	w.nextAlert()
}

// goString reads a NUL-terminated C string.
func goString(p uintptr) string {
	if p == 0 {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(cPointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(cPointer(p)), n))
}
