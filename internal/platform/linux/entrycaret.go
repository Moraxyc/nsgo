//go:build linux && !android

package linux

import (
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// GtkText always scrolls to its caret, so a one-line field would show wherever the caret is, the end of a value the app set, while the other desktops show its start. A field without the focus therefore rests: GTK's caret stands at the text's start, and window.resting keeps the one the app and the user know, which goes back to GTK as the field takes the focus or edits.

// entryCaret is a one-line field's selection in characters: from bound to the caret at.
type entryCaret struct{ bound, at int }

// entryPress is the press being handled: its button, 0 for none, and whether Shift was held.
type entryPress struct {
	button uint32
	shift  bool
}

var (
	gtkWidgetGetAncestor    func(uintptr, uintptr) uintptr
	gtkPopoverMenuGetType   func() uintptr
	gdkSeatGetKeyboard      func(uintptr) uintptr
	gdkDeviceGetDirection   func(uintptr) int32
	watchKeyboardDirections sync.Once

	cbEntryFocus, cbEntryAlign, cbKeyboardDirection uintptr
)

func init() {
	cbEntryFocus = newCallback(entryFocusCallback)
	cbEntryAlign = newCallback(entryAlignCallback)
	cbKeyboardDirection = newCallback(keyboardDirectionCallback)
}

// entryRests reports whether v is a one-line field that is not its window's focus widget. One keeps that place while its window is not active, and with it its caret.
func (w *window) entryRests(v *view) bool {
	if v.entry == 0 || v.buffer != 0 {
		return false
	}
	top := w.toplevel()
	return top == 0 || gtkWindowGetFocus(top) != gtkEditableGetDelegate(v.entry)
}

// selectEntry selects from bound to at in GTK, as no edit of the user's.
func (v *view) selectEntry(bound, at int) {
	setting := v.setting
	v.setting = true
	gtkEditableSelectRegion(v.entry, int32(bound), int32(at))
	v.setting = setting
}

// placeCaret sets one-line field v's selection, from bound to the caret at, which a field at rest only remembers.
func (w *window) placeCaret(v *view, bound, at int) {
	if !w.entryRests(v) {
		delete(w.resting, v)
		v.selectEntry(bound, at)
		return
	}
	if w.resting == nil {
		w.resting = map[*view]*entryCaret{}
	}
	w.resting[v] = &entryCaret{bound, at}
	if bound == at {
		v.selectEntry(0, 0)
	} else {
		// GTK shows the selection without the focus too: only its caret goes to the selection's start.
		v.selectEntry(max(bound, at), min(bound, at))
	}
	if accessText.fields[v.entry] == v {
		entryTextNotify(gtkEditableGetDelegate(v.entry), 0, v.entry)
	}
}

// restCaret puts one-line field v at rest once it is without the focus.
func (w *window) restCaret(v *view) {
	if v.deleted || w.resting[v] != nil || !w.entryRests(v) {
		return
	}
	s, e := w.selection(v)
	at := int(gtkEditableGetPosition(v.entry))
	w.placeCaret(v, s+e-at, at)
}

// wakeCaret gives GTK the caret of a field at rest, which takes the focus or an edit.
func (w *window) wakeCaret(v *view) {
	r := w.resting[v]
	if r == nil {
		return
	}
	delete(w.resting, v)
	w.awake = v
	v.selectEntry(r.bound, r.at)
	w.caretMoved(v)
	w.scheduleIMCursor(true)
}

// entryFocusCallback follows a window's focus widget, which GTK names after the focus left the one before.
func entryFocusCallback(root, pspec, data uintptr) {
	windowHandles.Range(func(_, value any) bool {
		if w := value.(*window); !w.closing.Load() && w.toplevel() == root {
			w.focusWidgetChanged(gtkWindowGetFocus(root))
		}
		return true
	})
}

func (w *window) focusWidgetChanged(focus uintptr) {
	v := w.entries[focus]
	if v != nil && (v.deleted || v.entry == 0 || v.buffer != 0) {
		v = nil
	}
	if old := w.awake; old != nil && old != v {
		if v == nil && focus != 0 && (w.inMenu(focus) || gtkWidgetGetAncestor(focus, gtkPopoverMenuGetType()) != 0) {
			return // a menu, whose items may act on the field
		}
		w.awake = nil
		// Posted, as an input method may still commit what the focus left.
		w.post(func() { w.restCaret(old) })
	}
	if v == nil {
		return
	}
	w.awake = v
	if w.resting[v] == nil {
		return
	}
	if w.pressing.button == 0 {
		w.wakeCaret(v)
		return
	}
	// GtkText takes the focus before it looks for the letter pressed, so the text stays where it is until then.
	r, press := w.resting[v], w.pressing
	w.post(func() { w.entryPressed(v, r, press) })
}

// entryPressed follows GtkText's answer to the press that gave v, at rest with r, the focus.
func (w *window) entryPressed(v *view, r *entryCaret, press entryPress) {
	if v.deleted || w.awake != v {
		return
	}
	switch {
	case press.button != 1:
		// GtkText's menu, which has the focus by now, and a paste of the primary selection leave the caret.
		if w.resting[v] == r {
			w.wakeCaret(v)
		}
		return
	case w.entryRests(v):
		return
	case press.shift:
		// The selection goes on from the caret the user knows, not the one at rest.
		delete(w.resting, v)
		gtkEditableSelectRegion(v.entry, int32(r.bound), gtkEditableGetPosition(v.entry))
	case w.resting[v] == r:
		delete(w.resting, v) // pressed where GTK's caret stood
	default:
		return
	}
	w.reportSelection(v)
}

// GtkText's letters gave the side it aligns to until 4.18, its widget's direction since.
const minGTKMinorForEntryDirection = 18

func entryFollowsLetters() bool { return gtkGetMinorVersion() < minGTKMinorForEntryDirection }

// alignEntry aligns a one-line field holding text by the input's direction.
func (w *window) alignEntry(v *view, text string) {
	in := v.inputConfig()
	x := float32(0)
	switch in.Style.Align {
	case driver.TextAlignCenter:
		x = 0.5
	case driver.TextAlignEnd:
		x = 1
	}
	if !entryFollowsLetters() {
		gtkEntrySetAlignment(v.entry, x)
		return
	}
	letters := int32(pangoDirectionNeutral)
	if !in.Masked { // it shows bullets
		letters = pangoFindBaseDir(text, int32(len(text)))
	}
	keyboard := int32(pangoDirectionNeutral)
	if letters == pangoDirectionNeutral && gtkWidgetHasFocus(gtkEditableGetDelegate(v.entry)) != 0 {
		keyboard = keyboardDirection()
	}
	gtkEntrySetAlignment(v.entry, entryXalign(x, letters, keyboard, in.Style.RTL))
	if label := entryPlaceholder(v.entry); label != 0 {
		gtkLabelSetXalign(label, x) // a label follows its widget's direction
	}
}

// entryXalign is the xalign that puts a one-line field at x of the direction rtl, 0 its start, where GTK turns xalign around by its letters: by the first with a direction, else the keyboard's in the field with the focus (neutral in others), else the widget's.
func entryXalign(x float32, letters, keyboard int32, rtl bool) float32 {
	resolved := rtl
	switch {
	case letters != pangoDirectionNeutral:
		resolved = letters == pangoDirectionRTL
	case keyboard != pangoDirectionNeutral:
		resolved = keyboard == pangoDirectionRTL
	}
	if resolved != rtl {
		return 1 - x
	}
	return x
}

// keyboardDevice is the default seat's keyboard, or 0.
func keyboardDevice() uintptr {
	if seat := gdkDisplayGetDefaultSeat(gdkDisplayGetDefault()); seat != 0 {
		return gdkSeatGetKeyboard(seat)
	}
	return 0
}

// keyboardDirection is the direction GtkText takes from the keyboard's layout: left to right unless it is right to left.
func keyboardDirection() int32 {
	if keyboard := keyboardDevice(); keyboard != 0 && gdkDeviceGetDirection(keyboard) == pangoDirectionRTL {
		return pangoDirectionRTL
	}
	return pangoDirectionLTR
}

// watchEntryAlign follows what turns the alignment of text, a field's GtkText, around besides its letters: the focus and the keyboard's layout.
func (w *window) watchEntryAlign(text uintptr) {
	if !entryFollowsLetters() {
		return
	}
	gSignalConnect(text, "notify::has-focus", cbEntryAlign, w.handle)
	watchKeyboardDirections.Do(func() {
		if keyboard := keyboardDevice(); keyboard != 0 {
			gSignalConnect(keyboard, "notify::direction", cbKeyboardDirection, 0)
		}
	})
}

func entryAlignCallback(text, pspec, data uintptr) {
	if w, v := editorOf(text, data); v != nil && v.entry != 0 {
		w.alignEntry(v, w.editorText(v))
	}
}

func keyboardDirectionCallback(keyboard, pspec, data uintptr) {
	windowHandles.Range(func(_, value any) bool {
		if w := value.(*window); !w.closing.Load() && w.focus != nil && w.focus.entry != 0 && w.focus.buffer == 0 {
			w.alignEntry(w.focus, w.editorText(w.focus))
		}
		return true
	})
}
