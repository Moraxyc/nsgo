//go:build linux && !android

package linux

import (
	"sync"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/menutext"
)

// GTK moves the keyboard focus into a menu it opens and does not give it back, so the window remembers what had it: the editing roles are validated against, and carried out on, that widget (restoreMenuFocus). GMenu has no hook before a menu shows, so the roles' actions are validated as each menu of the bar emits "show", before GTK draws it.
//
// The bar takes the focus only while one of its menus shows (setBarFocus): up to 4.16 GTK focuses the bar's item the pointer enters, which it also does as a menu goes from under the pointer, after the focus was given back.

var (
	gtkPopoverGetType            func() uintptr
	gtkWidgetChildFocus          func(uintptr, int32) int32
	gtkWindowSetMnemonicsVisible func(window uintptr, visible int32)
	bindMenuValidation           = sync.OnceFunc(func() {
		purego.RegisterLibFunc(&gtkPopoverGetType, gtkLib, "gtk_popover_get_type")
		purego.RegisterLibFunc(&gtkWidgetChildFocus, gtkLib, "gtk_widget_child_focus")
		purego.RegisterLibFunc(&gtkWindowSetMnemonicsVisible, gtkLib, "gtk_window_set_mnemonics_visible")
	})
)

// focusWidgetCallback follows the window's focused widget: as the focus enters a menu, what had it is kept for restoreMenuFocus, and a focus the user or the app moves elsewhere while a menu is open is not taken back.
func focusWidgetCallback(_, _, data uintptr) {
	w := windowOf(data)
	if w == nil || w.closing.Load() || w.win == 0 {
		return
	}
	f := gtkWindowGetFocus(w.win)
	switch {
	case w.inMenu(f):
		if !w.menuFocusPending {
			w.menuFocus, w.menuFocusPending = w.lastFocus, true
			w.lastFocus = 0
		}
	case f == 0 && w.menuFocusPending:
		// GTK leaves nothing focused as the menu goes.
	default:
		if f != 0 && w.menuFocusPending {
			w.dropMenuFocus()
			if w.controlFocus != nil && (w.controlFocus.deleted || w.controlFocus.widget != f) {
				w.setControlFocus(nil)
			}
			if w.menuBar != 0 && !w.barMenuOpen() {
				w.setBarFocus(false)
			}
		}
		w.keepLastFocus(f)
	}
}

// inMenu reports whether widget is in the menu bar or the popup menu shown.
func (w *window) inMenu(widget uintptr) bool {
	for p := widget; p != 0 && p != w.win; p = gtkWidgetGetParent(p) {
		if p == w.menuBar || p == w.popover {
			return true
		}
	}
	return false
}

// keepLastFocus holds a reference to widget, the focus outside menus, until the next.
func (w *window) keepLastFocus(widget uintptr) {
	if widget == w.lastFocus {
		return
	}
	if widget != 0 {
		gObjectRefSink(widget)
	}
	if w.lastFocus != 0 {
		gObjectUnref(w.lastFocus)
	}
	w.lastFocus = widget
}

// dropMenuFocus forgets the focus to give back.
func (w *window) dropMenuFocus() {
	if w.menuFocus != 0 {
		gObjectUnref(w.menuFocus)
	}
	w.menuFocus, w.menuFocusPending = 0, false
}

// setBarFocus lets the menu bar take the focus or not.
func (w *window) setBarFocus(on bool) { gtkWidgetSetCanFocus(w.menuBar, boolInt(on)) }

// watchBarMenus connects the menus of the menu bar GTK made since the last sync.
func (w *window) watchBarMenus() {
	bindMenuValidation()
	bindMenuTitles()
	popover := gtkPopoverGetType()
	key := cstr("nsgo-menu-watched")
	// Each top-level item holds its menu; submenus are popovers further down, validated with it.
	for item := gtkWidgetGetFirstChild(w.menuBar); item != 0; item = gtkWidgetGetNextSibling(item) {
		w.watchBarTitle(item)
		for child := gtkWidgetGetFirstChild(item); child != 0; child = gtkWidgetGetNextSibling(child) {
			if gTypeIsA(child, popover) == 0 || gObjectGetData(child, key) != 0 {
				continue
			}
			gObjectSetData(child, key, 1)
			w.dropTokenOnPress(child)
			gSignalConnect(child, "show", cbBarMenuShow, w.handle)
			gSignalConnect(child, "closed", cbBarMenuClosed, w.handle)
		}
	}
	if w.barMenuOpen() {
		w.holdBarTitles(true)
	}
}

// barMenuShowCallback validates the bar's editing roles as one of its menus shows. The focus enters the menu first, which keeps the editor that had it, and then goes to the first enabled item, which may be another now.
func barMenuShowCallback(popover, data uintptr) {
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return
	}
	const tabForward = 0 // GTK_DIR_TAB_FORWARD
	if w.win != 0 && w.menuBar != 0 {
		w.holdBarTitles(true)
		w.setBarFocus(true)
		if !w.inMenu(gtkWindowGetFocus(w.win)) {
			gtkWidgetChildFocus(popover, tabForward)
		}
	}
	w.validateMenuBar()
	if w.win != 0 && w.inMenu(gtkWindowGetFocus(w.win)) {
		gtkWindowSetFocus(w.win, 0)
		gtkWidgetChildFocus(popover, tabForward)
	}
}

// barMenuClosedCallback gives the focus back and hides an auto-hiding bar once the bar's menu is gone, unless the bar went on to another.
func barMenuClosedCallback(_, data uintptr) {
	w := windowOf(data)
	if w == nil || w.closing.Load() || w.menuBar == 0 || w.barMenuOpen() {
		return
	}
	w.setBarFocus(false)
	w.post(func() {
		if w.closing.Load() || w.barMenuOpen() {
			return
		}
		if w.menuBar != 0 {
			w.holdBarTitles(false)
			// The open menu had the keyboard, so GTK's window did not hear Alt released and would go on underlining the titles' letters.
			gtkWindowSetMnemonicsVisible(w.win, 0)
		}
		if w.popover == 0 {
			w.restoreMenuFocus()
		}
		w.hideMenuBar()
	})
}

// barMenuOpen reports whether a menu of the bar shows.
func (w *window) barMenuOpen() bool {
	if w.menuBar == 0 {
		return false
	}
	popover := gtkPopoverGetType()
	for item := gtkWidgetGetFirstChild(w.menuBar); item != 0; item = gtkWidgetGetNextSibling(item) {
		for child := gtkWidgetGetFirstChild(item); child != 0; child = gtkWidgetGetNextSibling(child) {
			if gTypeIsA(child, popover) != 0 && gtkWidgetGetVisible(child) != 0 {
				return true
			}
		}
	}
	return false
}

// validateMenuBar enables the bar's editing roles that can be carried out now and disables the others.
func (w *window) validateMenuBar() {
	var st *menutext.EditState
	eachGTKMenuLeaf(w.menuTree, func(n *gtkMenuNode) {
		if n.action != 0 && menutext.IsEditingRole(n.role) {
			gSimpleActionSetEnabled(n.action, boolInt(!n.disabled && w.validEditingRole(&st, n.role, n.id != 0)))
		}
	})
}

// validEditingRole reports whether an editing role can be carried out in the editor with the focus, or the one that had it before a menu opened, or else by the item's own OnSelect (fallback). st keeps the editor's state for the menu's other items.
func (w *window) validEditingRole(st **menutext.EditState, role driver.MenuRole, fallback bool) bool {
	if *st == nil {
		*st = w.editState()
	}
	s := **st
	if !s.FieldFocused && !s.WebFocused {
		_, s.HasBinding = w.editBinding(role)
	}
	return menutext.ValidateEditingRole(role, fallback, s)
}

// editState is what the editing roles can do now, but for the key bindings, which differ by role.
func (w *window) editState() *menutext.EditState {
	st := &menutext.EditState{}
	switch v := w.menuEditor(); {
	case v == nil:
		if sl := w.selecting; sl != nil {
			st.HasSelectionArea, st.HasSelectedText = true, !sl.Model.IsEmpty()
		}
	case v.kind == driver.KindWeb:
		st.WebFocused = true
	default:
		st.FieldFocused, st.FieldActions = true, w.menuEdits(v)
		c := v.inputConfig()
		editable := !c.Readonly && !c.Disabled
		start, end := w.selection(v)
		st.FieldCanDelete = editable && start != end
	}
	return st
}

// menuEditor is the input or web view with the keyboard focus, or that had it before a menu took it, nil for none. In an inactive window, where no input has the focus, it is the input the window's focus is in, which gets it back from the menu.
func (w *window) menuEditor() *view {
	if w.focus != nil {
		return w.focus
	}
	if !w.menuFocusPending {
		if v := w.editorWith(w.lastFocus); v != nil {
			return v
		}
		return w.focusedWeb()
	}
	if w.menuFocus == 0 {
		return nil
	}
	if v := w.editorWith(w.menuFocus); v != nil {
		return v
	}
	for p := w.menuFocus; p != 0; p = gtkWidgetGetParent(p) {
		if v := w.natives[p]; v != nil && v.kind == driver.KindWeb {
			return v
		}
	}
	return nil
}

// editorWith is the input whose editor is widget, nil for none.
func (w *window) editorWith(widget uintptr) *view {
	if widget == 0 {
		return nil
	}
	for _, v := range w.entries {
		if v.kind == driver.KindInput && !v.deleted && editorWidget(v) == widget {
			return v
		}
	}
	return nil
}

// menuControlFocus returns the non-input focused control view, or the one that
// owned focus before a native menu took GTK's window focus.
func (w *window) menuControlFocus() *view {
	if w.controlFocus != nil && !w.controlFocus.deleted {
		return w.controlFocus
	}
	if w.menuFocusPending && w.menuFocus != 0 {
		if r, ok := lookupWidget(w.menuFocus); ok && r.w == w && r.v != nil && !r.v.deleted {
			return r.v
		}
	}
	return nil
}

// editBinding is the app's key binding for an editing role's shortcut that takes it where the focus is, outside editors.
func (w *window) editBinding(role driver.MenuRole) (uint32, bool) {
	var focus driver.KeyUse
	if v := w.menuControlFocus(); v != nil {
		focus = driver.FocusKeyUse(v.kind, v.viewProps().Role, v.events.Pressable())
	}
	return menutext.MatchEditBinding(w.keys, role, focus, false, false)
}

// entryHistory reports what the one-line entry v can undo and redo. GtkText tells its history to no one, neither by a property nor by the state of its actions, so it is asked by doing: a step that changes the text is there, and the opposite one takes it back before anything is drawn or reported.
func (w *window) entryHistory(v *view) (undo, redo bool) {
	text := gtkEditableGetDelegate(v.entry)
	if text == 0 || v.setting || v.preedit.Active() {
		return true, true
	}
	var start, end int32
	gtkEditableGetSelectionBounds(v.entry, &start, &end)
	if caret := gtkEditableGetPosition(v.entry); caret == start {
		start, end = end, start
	}
	v.setting = true
	defer func() { v.setting = false }()
	was := w.editorText(v)
	step := func(action, back string) bool {
		gtkWidgetActivateAction(text, cstr(action), 0)
		if w.editorText(v) == was {
			return false
		}
		gtkWidgetActivateAction(text, cstr(back), 0)
		return true
	}
	undo, redo = step("text.undo", "text.redo"), step("text.redo", "text.undo")
	if undo || redo {
		gtkEditableSelectRegion(v.entry, start, end)
	}
	return undo, redo
}
