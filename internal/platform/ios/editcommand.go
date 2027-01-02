//go:build ios

package ios

import (
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

var classDocumentUndo objc.Class

// A custom editor's native field holds a moving window. Undoing an edit
// recorded in a different window could replace unrelated text or use a
// range outside the field. Give UIKit the document's history instead.
func documentUndoMethods() []objc.MethodDef {
	if onTV() {
		return nil
	}
	owner := func(manager objc.ID, action driver.EditAction) *input {
		in := inputOf(manager)
		if in == nil || !in.focused || in.fs.Config.DocumentHistory()&action == 0 {
			return nil
		}
		return in
	}
	perform := func(action driver.EditAction) func(objc.ID, objc.SEL) {
		return func(self objc.ID, _ objc.SEL) {
			if in := owner(self, action); in != nil {
				in.closeEditMenu()
				in.commitComposition()
				in.fs.Dispatch(driver.Event{Kind: driver.EventEditAction, ID: in.fs.ID, Count: uint32(action)})
			}
		}
	}
	classDocumentUndo = register("NsgoDocumentUndoManager", apple.Class("NSUndoManager"), nil, []objc.MethodDef{
		{Cmd: sel("canUndo"), Fn: func(self objc.ID, _ objc.SEL) bool { return owner(self, driver.EditUndo) != nil }},
		{Cmd: sel("canRedo"), Fn: func(self objc.ID, _ objc.SEL) bool { return owner(self, driver.EditRedo) != nil }},
		{Cmd: sel("undo"), Fn: perform(driver.EditUndo)},
		{Cmd: sel("undoNestedGroup"), Fn: perform(driver.EditUndo)},
		{Cmd: sel("redo"), Fn: perform(driver.EditRedo)},
	})
	return []objc.MethodDef{{Cmd: sel("undoManager"), Fn: func(self objc.ID, cmd objc.SEL) objc.ID {
		in := inputOf(self)
		if in == nil || !in.fs.Config.ReportHistory {
			return apple.SendSuper[objc.ID](self, cmd)
		}
		if in.undo == 0 {
			in.undo = objc.ID(classDocumentUndo).Send(selNew)
			// Only the document records steps, never edits of its temporary window.
			in.undo.Send(sel("disableUndoRegistration"))
			views[in.undo] = views[self]
		}
		return in.undo
	}}}
}

func (in *input) dropUndo() {
	if in.undo != 0 {
		delete(views, in.undo)
		in.undo.Send(selRelease)
		in.undo = 0
	}
}

// An input that asks for its context menus (EventContextMenu) has them in
// place of UIKit's edit menu, from iOS 16: as a long press, a tap on the
// selection or a pointer's secondary click asks the editor's delegate for
// the menu, it reports the menu with the selection's top as where it opens
// and gives UIKit an empty one, which shows nothing. Selecting and the
// selection's handles stay UIKit's.

// editMenuMethods are the input delegate's UITextFieldDelegate and
// UITextViewDelegate edit menu methods.
func editMenuMethods() []objc.MethodDef {
	menu := func(self objc.ID, cmd objc.SEL, editor objc.ID, r apple.NSRange, suggested objc.ID) objc.ID {
		if v := views[self]; v != nil && v.input != nil && v.input.reportMenu(v) {
			return objc.ID(apple.Class("UIMenu")).Send(sel("menuWithChildren:"), objc.ID(apple.Class("NSArray")).Send(sel("array")))
		}
		return 0 // UIKit's own
	}
	return []objc.MethodDef{
		{Cmd: sel("textField:editMenuForCharactersInRange:suggestedActions:"), Fn: menu},
		{Cmd: sel("textView:editMenuForTextInRange:suggestedActions:"), Fn: menu},
	}
}

// reportMenu reports the context menu UIKit is about to open on the input
// to the app, when it asks for it, and whether it did.
func (in *input) reportMenu(v *view) bool {
	if !v.events.Has(driver.EventContextMenu) || in.field == 0 {
		return false
	}
	f := in.field
	var rect apple.CGRect
	if r := f.Send(sel("selectedTextRange")); r != 0 {
		if objc.Send[bool](r, sel("isEmpty")) {
			rect = objc.Send[apple.CGRect](f, sel("nsgoCaretRectForPosition:"), r.Send(sel("start")))
		} else {
			rect = objc.Send[apple.CGRect](f, sel("firstRectForRange:"), r)
			end := objc.Send[apple.CGRect](f, sel("nsgoCaretRectForPosition:"), r.Send(sel("end")))
			if end.Size.Height > 0 {
				if rect.Size.Height <= 0 {
					rect = end
				} else {
					minX := min(rect.Origin.X, end.Origin.X)
					minY := min(rect.Origin.Y, end.Origin.Y)
					maxX := max(rect.Origin.X+rect.Size.Width, end.Origin.X+end.Size.Width)
					maxY := max(rect.Origin.Y+rect.Size.Height, end.Origin.Y+end.Size.Height)
					rect = apple.CGRect{Origin: apple.CGPoint{X: minX, Y: minY}, Size: apple.CGSize{Width: maxX - minX, Height: maxY - minY}}
				}
			}
		}
	}
	at := apple.CGPoint{X: rect.Origin.X + rect.Size.Width/2, Y: rect.Origin.Y}
	root := v.surface.native
	for n := v.native; n != 0 && n != root; n = n.Send(selSuperview) {
		if m := views[n]; m != nil && m.native == n && m.kind == driver.KindModal {
			root = n
			break
		}
	}
	p := objc.Send[apple.CGPoint](f, sel("convertPoint:toView:"), at, v.native)
	page := objc.Send[apple.CGPoint](f, sel("convertPoint:toView:"), at, root)
	var bounds driver.Bounds
	if rect.Size.Height > 0 {
		pr := objc.Send[apple.CGRect](f, sel("convertRect:toView:"), rect, root)
		if pr.Size.Height > 0 {
			bounds = driver.Bounds{
				Origin: driver.Point{X: driver.Points(pr.Origin.X), Y: driver.Points(pr.Origin.Y)},
				Size:   driver.Size{Width: max(driver.Points(pr.Size.Width), 1), Height: driver.Points(pr.Size.Height)},
			}
		}
	}
	v.report(driver.Event{Kind: driver.EventContextMenu, Point: driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)},
		Page: driver.Point{X: driver.Points(page.X), Y: driver.Points(page.Y)}, Bounds: bounds, Count: uint32(in.edits())})
	return true
}

// edits is the edit actions the input can take, as UIKit's menu offers
// them: Cut and Copy with a selection, Paste with something on the
// pasteboard it takes, checked without reading it so iOS shows no paste
// banner, Undo and Redo as its editor's undo manager has them, and Select
// All with text.
func (in *input) edits() driver.EditAction {
	c := &in.fs.Config
	editable := !c.Readonly && !c.Disabled
	var acts driver.EditAction
	set := func(a driver.EditAction, on bool) {
		if on {
			acts |= a
		}
	}
	r, ok := in.selection()
	copies := ok && r.Start != r.End && !c.Masked
	set(driver.EditCopy, copies)
	set(driver.EditCut, copies && editable)
	if pb := generalPasteboard(); editable && pb != 0 {
		has := objc.Send[bool](pb, sel("hasStrings"))
		if in.fs.Events.Has(driver.EventPaste) {
			has = has || objc.Send[bool](pb, sel("hasImages")) || objc.Send[bool](pb, sel("hasURLs"))
		}
		set(driver.EditPaste, has)
	}
	if um := in.field.Send(sel("undoManager")); um != 0 {
		set(driver.EditUndo, editable && objc.Send[bool](um, sel("canUndo")))
		set(driver.EditRedo, editable && objc.Send[bool](um, sel("canRedo")))
	}
	set(driver.EditSelectAll, in.text() != "")
	return acts
}

var editSelectors = map[driver.EditAction]objc.SEL{driver.EditCut: sel("cut:"), driver.EditCopy: sel("copy:"),
	driver.EditPaste: sel("paste:"), driver.EditSelectAll: sel("selectAll:")}

// editCommand is ItemEditCommand: the input's editor runs act as its edit
// menu would; Paste goes through its paste:, which reports it.
func (in *input) editCommand(act driver.EditAction) {
	if in == nil || in.field == 0 || in.edits()&act == 0 {
		return
	}
	switch act {
	case driver.EditUndo, driver.EditRedo:
		um := in.field.Send(sel("undoManager"))
		if um == 0 {
			return
		}
		if act == driver.EditUndo {
			um.Send(sel("undo"))
		} else {
			um.Send(sel("redo"))
		}
	default:
		if s, ok := editSelectors[act]; ok {
			in.field.Send(s, objc.ID(0))
		}
	}
}
