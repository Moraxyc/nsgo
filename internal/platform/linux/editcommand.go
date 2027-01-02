//go:build linux && !android

package linux

import (
	"runtime"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	gtkTextBufferGetCanRedo func(uintptr) int32
	gdkMenuKey              uint32 = 0xff67
)

func bindEditCommands() {
	purego.RegisterLibFunc(&gtkTextBufferGetCanRedo, gtkLib, "gtk_text_buffer_get_can_redo")
}

// editorWidget is the widget of v's editor that holds GTK's editing
// actions: the text view, or the entry's GtkText.
func editorWidget(v *view) uintptr {
	if v.textView != 0 {
		return v.textView
	}
	if v.entry == 0 {
		return 0
	}
	if text := gtkEditableGetDelegate(v.entry); text != 0 {
		return text
	}
	return v.entry
}

// inputEdits is the edit actions v's editor can take: Cut and Copy with a selection, Paste with text
// on the clipboard, or files, an image or HTML for one that hears pastes, Undo and Redo as a text view's buffer has them, or
// whenever a one-line entry is editable, as GtkText does not say what its
// history holds (menuEdits), and Select All with text.
func (w *window) inputEdits(v *view) driver.EditAction {
	widget := editorWidget(v)
	if widget == 0 {
		return 0
	}
	c := v.inputConfig()
	editable := !c.Readonly && !c.Disabled
	var acts driver.EditAction
	set := func(a driver.EditAction, on bool) {
		if on {
			acts |= a
		}
	}
	start, end := w.selection(v)
	set(driver.EditCopy, start != end && !c.Masked)
	set(driver.EditCut, start != end && !c.Masked && editable)
	if clip := gtkWidgetGetClipboard(widget); editable && clip != 0 {
		formats := gdkClipboardGetFormats(clip)
		offers := func(typ uintptr) bool { return gdkContentFormatsContainGtype(formats, typ) }
		set(driver.EditPaste, formats != 0 && (offers(gTypeString) || v.events.Has(driver.EventPaste) &&
			(offers(gdkFileListGetType()) || offers(gdkTextureGetType()) || hasPasteHTMLFormat(func(mime string) bool {
				return gdkContentFormatsContainMimeType(formats, cstr(mime)) != 0
			}))))
	}
	if v.buffer != 0 {
		set(driver.EditUndo, editable && gtkTextBufferGetCanUndo(v.buffer) != 0)
		set(driver.EditRedo, editable && gtkTextBufferGetCanRedo(v.buffer) != 0)
	} else {
		set(driver.EditUndo|driver.EditRedo, editable)
	}
	set(driver.EditSelectAll, w.editorText(v) != "")
	return acts
}

// menuEdits is inputEdits for a menu to offer: Undo and Redo of a one-line entry only as its history has them (entryHistory).
func (w *window) menuEdits(v *view) driver.EditAction {
	acts := w.inputEdits(v)
	if v.buffer == 0 && acts&(driver.EditUndo|driver.EditRedo) != 0 {
		undo, redo := w.entryHistory(v)
		if !undo {
			acts &^= driver.EditUndo
		}
		if !redo {
			acts &^= driver.EditRedo
		}
	}
	return acts
}

// editActions are GTK's actions for each edit action, which GtkText and
// GtkTextView both install; Paste goes through paste-clipboard, which
// reports it (pasteClipboardCallback).
var editActions = map[driver.EditAction]string{
	driver.EditCut: "clipboard.cut", driver.EditCopy: "clipboard.copy", driver.EditPaste: "clipboard.paste",
	driver.EditSelectAll: "selection.select-all", driver.EditUndo: "text.undo", driver.EditRedo: "text.redo",
}

// editCommand is ItemEditCommand: v's editor runs act's GTK action.
func (w *window) editCommand(v *view, act driver.EditAction) {
	w.endKeyWait(v)
	widget := editorWidget(v)
	name := editActions[act]
	if widget == 0 || name == "" || w.inputEdits(v)&act == 0 {
		return
	}
	if act == driver.EditSelectAll && v.textView == 0 {
		w.placeCaret(v, 0, utf8.RuneCountInString(w.editorText(v)))
		w.reportSelection(v)
		return
	}
	w.wakeCaret(v)
	gtkWidgetActivateAction(widget, cstr(name), 0)
	if act != driver.EditPaste { // which reads the clipboard first and rests as it edits
		w.post(func() { w.restCaret(v) })
	}
}

// inputSelectionBounds returns the surface-coordinate bounding box of v's
// current selection (or caret line when collapsed) so an input context menu
// opens beside the selected text rather than over it.
func (w *window) inputSelectionBounds(v *view) driver.Bounds {
	if v == nil || v.entry == 0 || w.surface == 0 {
		return driver.Bounds{}
	}
	if v.textView != 0 && v.buffer != 0 {
		var s, e textIter
		gtkTextBufferGetSelectionBound(v.buffer, &s, &e)
		var rs, re, weak gdkRectangle
		gtkTextViewGetCursorLocations(v.textView, uintptr(unsafe.Pointer(&s)), &rs, &weak)
		gtkTextViewGetCursorLocations(v.textView, uintptr(unsafe.Pointer(&e)), &re, &weak)
		runtime.KeepAlive(&s)
		runtime.KeepAlive(&e)
		var sx, sy, ex, ey int32
		gtkTextViewBufferToWindowCoords(v.textView, 1, rs.x, rs.y, &sx, &sy)
		gtkTextViewBufferToWindowCoords(v.textView, 1, re.x, re.y, &ex, &ey)
		topY := min(sy, ey)
		botY := max(sy+rs.h, ey+re.h)
		if botY <= topY {
			return driver.Bounds{}
		}
		var topPt, botPt graphenePoint
		if gtkWidgetComputePoint(v.textView, w.surface, &graphenePoint{float32(min(sx, ex)), float32(topY)}, &topPt) == 0 ||
			gtkWidgetComputePoint(v.textView, w.surface, &graphenePoint{float32(max(sx+rs.w, ex+re.w)), float32(botY)}, &botPt) == 0 {
			return driver.Bounds{}
		}
		return driver.Bounds{
			Origin: driver.Point{X: driver.Points(topPt.x), Y: driver.Points(topPt.y)},
			Size:   driver.Size{Width: max(driver.Points(botPt.x-topPt.x), 1), Height: max(driver.Points(botPt.y-topPt.y), 0)},
		}
	}
	if text := gtkEditableGetDelegate(v.entry); text != 0 {
		s, e := w.selection(v)
		var rs, re, weak grapheneRect
		gtkTextComputeCursorExtents(text, uintptr(s), &rs, &weak)
		gtkTextComputeCursorExtents(text, uintptr(e), &re, &weak)
		topY := min(rs.y, re.y)
		botY := max(rs.y+rs.h, re.y+re.h)
		if botY <= topY {
			return driver.Bounds{}
		}
		var topPt, botPt graphenePoint
		if gtkWidgetComputePoint(text, w.surface, &graphenePoint{min(rs.x, re.x), topY}, &topPt) == 0 ||
			gtkWidgetComputePoint(text, w.surface, &graphenePoint{max(rs.x+rs.w, re.x+re.w), botY}, &botPt) == 0 {
			return driver.Bounds{}
		}
		return driver.Bounds{
			Origin: driver.Point{X: driver.Points(topPt.x), Y: driver.Points(topPt.y)},
			Size:   driver.Size{Width: max(driver.Points(botPt.x-topPt.x), 1), Height: max(driver.Points(botPt.y-topPt.y), 0)},
		}
	}
	return driver.Bounds{}
}

// inputMenuAt reports the secondary click at the input under at, in place
// of GTK's menu, when the input asks for its menus; the field takes the
// focus first, as it would for GTK's menu.
func (w *window) inputMenuAt(at driver.Point, mods driver.Modifiers, pointer driver.PointerKind) bool {
	root := w.view(w.root)
	if root == nil {
		return false
	}
	v := hit(root, at, func(*view) bool { return true })
	if v == nil || v.kind != driver.KindInput || !v.events.Has(driver.EventContextMenu) || v.entry == 0 {
		return false
	}
	if w.focus != v {
		w.focusEntry(v)
	}
	w.pressOutside(at)
	w.engine.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: v.id, Point: v.surfacePoint(at), Page: at,
		Bounds: w.inputSelectionBounds(v), Modifiers: mods, Count: uint32(w.menuEdits(v)), Pointer: pointer})
	return true
}

// contextMenuKey takes the menu key and Shift+F10, once what else uses keys left them: the focused input's menu, or the one of the view with the focus or the nearest around it, once per press. It reports whether it took the key.
func (w *window) contextMenuKey(keyval, state uint32, repeat bool) bool {
	other := uint32(gdkControl | gdkAlt | gdkSuper | gdkMeta)
	if !(keyval == gdkMenuKey && state&(other|gdkShift) == 0 || keyval == gdkF10 && state&gdkShift != 0 && state&other == 0) {
		return false
	}
	if w.inputMenuKey(state) {
		return true
	}
	v := w.controlFocus
	if !w.focusableView(v) {
		return false
	}
	if !repeat {
		w.engine.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: v.id, Modifiers: modifiers(state), Keyboard: true})
	}
	return true
}

// inputMenuKey reports the menu key or Shift+F10 in the focused input at
// its caret, in place of GTK's menu, when the input asks for its menus.
func (w *window) inputMenuKey(state uint32) bool {
	v := w.focus
	if v == nil || v.entry == 0 || !v.events.Has(driver.EventContextMenu) {
		return false
	}
	w.inputMenuAtCaret(v, modifiers(state))
	return true
}

// inputMenuAtCaret reports that the keyboard, or assistive technology, asked for the menu of the input v at its caret.
func (w *window) inputMenuAtCaret(v *view, mods driver.Modifiers) {
	var page driver.Point
	var caret graphenePoint
	if v.textView != 0 {
		var strong, weak gdkRectangle
		gtkTextViewGetCursorLocations(v.textView, 0, &strong, &weak)
		var x, y int32
		gtkTextViewBufferToWindowCoords(v.textView, 1, strong.x, strong.y+strong.h, &x, &y)
		gtkWidgetComputePoint(v.textView, w.surface, &graphenePoint{float32(x), float32(y)}, &caret)
	} else if text := gtkEditableGetDelegate(v.entry); text != 0 {
		var strong, weak grapheneRect
		gtkTextComputeCursorExtents(text, uintptr(gtkEditableGetPosition(v.entry)), &strong, &weak)
		gtkWidgetComputePoint(text, w.surface, &graphenePoint{strong.x, strong.y + strong.h}, &caret)
	}
	page = driver.Point{X: driver.Points(caret.x), Y: driver.Points(caret.y)}
	w.pressOutside(page)
	w.engine.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: v.id, Point: v.surfacePoint(page), Page: page,
		Bounds: w.inputSelectionBounds(v), Modifiers: mods, Count: uint32(w.menuEdits(v)), Keyboard: true})
}
