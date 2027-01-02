//go:build darwin && !ios

package macos

import (
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// An input that asks for its context menus (EventContextMenu) has them in
// place of AppKit's: its field, the field editor editing it, or its text
// view reports the secondary click, Control-click and Control+Return it hears
// and offers no menu.

// contextMenuMethods are the methods of a class whose instances find
// their input with find.
func contextMenuMethods(find func(objc.ID) *input) []objc.MethodDef {
	return []objc.MethodDef{
		{Cmd: sel("rightMouseDown:"), Fn: func(self objc.ID, cmd objc.SEL, event objc.ID) {
			if !find(self).reportMenu(event) {
				apple.Super(self, cmd, event)
			}
		}},
		{Cmd: sel("menuForEvent:"), Fn: func(self objc.ID, cmd objc.SEL, event objc.ID) objc.ID {
			if find(self).reportMenu(event) {
				return 0
			}
			return apple.SendSuper[objc.ID](self, cmd, event)
		}},
		{Cmd: selShowContextMenu, Fn: func(self objc.ID, cmd objc.SEL, sender objc.ID) {
			if !contextMenuKey(self, currentKeyDown()) {
				apple.Super(self, cmd, sender)
			}
		}},
	}
}

// menuView is the view of the input when it asks for its menus.
func (in *input) menuView() *view {
	if in == nil {
		return nil
	}
	if v := views[in.field]; v != nil && v.input == in && v.events.Has(driver.EventContextMenu) {
		return v
	}
	return nil
}

// reportMenuKey reports event, Control+Return (selShowContextMenu), at the caret or the selection's start to the input when it asks for its menus, once per press, and whether it does.
func (in *input) reportMenuKey(event objc.ID) bool {
	v := in.menuView()
	if v == nil {
		return false
	}
	if event != 0 && objc.Send[bool](event, sel("isARepeat")) {
		return true
	}
	ev := driver.Event{Kind: driver.EventContextMenu, ID: v.id, Bounds: in.selectionBounds(v), Count: uint32(in.edits()),
		Modifiers: keyModifiers(event), Keyboard: true}
	from, at := v.native, objc.Send[apple.CGRect](v.native, selBounds)
	if b := ev.Bounds; b.Size.Height > 0 {
		from, at = v.pageRoot(), apple.Rect(float64(b.Origin.X), float64(b.Origin.Y), float64(b.Size.Width), float64(b.Size.Height))
	}
	loc := objc.Send[apple.CGPoint](from, sel("convertPoint:toView:"), apple.CGPoint{X: at.Origin.X, Y: at.Origin.Y + at.Size.Height}, objc.ID(0))
	p := v.windowPoint(loc)
	ev.Point, ev.Page = driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)}, v.page(loc)
	v.surface.pressOutsideAt(loc)
	v.report(ev)
	return true
}

// reportMenu reports event, a secondary click, to the input when it asks
// for its menus, and whether it did. The input takes the focus first, as
// it does for AppKit's menu.
func (in *input) reportMenu(event objc.ID) bool {
	v := in.menuView()
	if v == nil {
		return false
	}
	if !in.focused || in.editor() == 0 {
		in.focus()
	}
	ev := v.pointer(driver.EventContextMenu, event)
	ev.Bounds = in.selectionBounds(v)
	ev.Count = uint32(in.edits())
	v.surface.askedForMenu()
	v.report(ev)
	return true
}

// selectionBounds returns the page-root bounding box of in's current selection
// (or caret line when collapsed) so an input context menu opens beside the
// selected text rather than over it.
func (in *input) selectionBounds(v *view) driver.Bounds {
	if in == nil || v == nil || v.surface == nil {
		return driver.Bounds{}
	}
	e := in.editor()
	w := v.native.Send(selWindow)
	if e == 0 || w == 0 {
		return driver.Bounds{}
	}
	r := objc.Send[apple.NSRange](e, selSelectedRange)
	if r.Location == nsNotFound {
		return driver.Bounds{}
	}
	root := v.pageRoot()
	rectAt := func(loc uint) (apple.CGRect, bool) {
		screen := objc.Send[apple.CGRect](e, selFirstRectForRange, apple.NSRange{Location: loc}, unsafe.Pointer(nil))
		if screen.Size.Height <= 0 {
			return apple.CGRect{}, false
		}
		inWin := objc.Send[apple.CGRect](w, sel("convertRectFromScreen:"), screen)
		return objc.Send[apple.CGRect](root, sel("convertRect:fromView:"), inWin, objc.ID(0)), true
	}
	rs, ok := rectAt(r.Location)
	if !ok {
		return driver.Bounds{}
	}
	minX, minY := rs.Origin.X, rs.Origin.Y
	maxX, maxY := rs.Origin.X+rs.Size.Width, rs.Origin.Y+rs.Size.Height
	if r.Length > 0 {
		if re, ok := rectAt(r.Location + r.Length); ok {
			minX = min(minX, re.Origin.X)
			minY = min(minY, re.Origin.Y)
			maxX = max(maxX, re.Origin.X+re.Size.Width)
			maxY = max(maxY, re.Origin.Y+re.Size.Height)
		}
	}
	if maxY <= minY {
		return driver.Bounds{}
	}
	return driver.Bounds{
		Origin: driver.Point{X: driver.Points(minX), Y: driver.Points(minY)},
		Size:   driver.Size{Width: max(driver.Points(maxX-minX), 1), Height: driver.Points(maxY - minY)},
	}
}

// edits is the edit actions the input can take, as AppKit's menu offers
// them: Cut and Copy with a selection, Paste with something on the
// pasteboard it takes, Undo and Redo as its editor's undo manager has
// them, and Select All with text.
func (in *input) edits() driver.EditAction {
	c := &in.fs.Config
	editable := !c.Readonly && !c.Disabled
	var acts driver.EditAction
	set := func(a driver.EditAction, on bool) {
		if on {
			acts |= a
		}
	}
	e := in.editor()
	selected := in.fs.Selection()
	if e != 0 {
		if r := objc.Send[apple.NSRange](e, selSelectedRange); r.Location != nsNotFound {
			selected = driver.TextRange{Start: int(r.Location), End: int(r.Location + r.Length)}
		}
		if um := e.Send(selUndoManager); um != 0 {
			set(driver.EditUndo, editable && objc.Send[bool](um, selCanUndo))
			set(driver.EditRedo, editable && objc.Send[bool](um, selCanRedo))
		}
	}
	copies := selected.Start != selected.End && !c.Masked
	set(driver.EditCopy, copies)
	set(driver.EditCut, copies && editable)
	if editable {
		pb := generalPasteboard()
		if in.fs.Events.Has(driver.EventPaste) {
			types := pb.Send(selPasteboardTypes)
			set(driver.EditPaste, types != 0 && objc.Send[uint](types, sel("count")) > 0)
		} else {
			set(driver.EditPaste, pb.Send(sel("stringForType:"), apple.NSString(pasteboardText)) != 0)
		}
	}
	set(driver.EditSelectAll, in.text() != "")
	return acts
}

var (
	selUndoManager     = sel("undoManager")
	selCanUndo         = sel("canUndo")
	selCanRedo         = sel("canRedo")
	selPasteboardTypes = sel("types")
	editSelectors      = map[driver.EditAction]objc.SEL{driver.EditCut: sel("cut:"), driver.EditCopy: sel("copy:"),
		driver.EditPaste: sel("paste:"), driver.EditSelectAll: sel("selectAll:")}
)

// editCommand is ItemEditCommand: the input's editor runs act as its menu
// would, a field taking the focus first, as a field edits only in the
// field editor. Paste goes through the editor's paste:, which reports it.
func (in *input) editCommand(act driver.EditAction) {
	if in == nil || in.edits()&act == 0 {
		return
	}
	if in.editor() == 0 {
		in.focus()
	}
	e := in.editor()
	if e == 0 {
		return
	}
	switch act {
	case driver.EditUndo, driver.EditRedo:
		um := e.Send(selUndoManager)
		if um == 0 {
			return
		}
		if act == driver.EditUndo {
			um.Send(sel("undo"))
		} else {
			um.Send(sel("redo"))
		}
		if !in.applying && in.text() != in.fs.Known() {
			in.changed()
		}
	default:
		if s, ok := editSelectors[act]; ok {
			e.Send(s, 0)
		}
	}
}
