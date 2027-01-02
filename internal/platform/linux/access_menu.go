//go:build linux && !android

package linux

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/viewtree"
)

// GTK lists the enabled actions of a widget to AT-SPI, by which Orca opens a view's context menu as it opens the menu of GTK's own widgets: "menu.popup".

func viewParent(v *view) *view { return v.parent }

func listensForMenus(v *view) bool {
	return v.kind != driver.KindInput && v.events.Has(driver.EventContextMenu)
}

// syncMenuActions gives the menu.popup action to each view of the subtrees in roots that has a context menu, and takes it from the others. It costs nothing until a view listens for one.
func (w *window) syncMenuActions(roots []*view) {
	if !w.contextMenus {
		return
	}
	done, holders := map[*view]bool{}, map[*view]bool{}
	var sync func(*view)
	sync = func(v *view) {
		if done[v] {
			return
		}
		done[v] = true
		w.syncMenuAction(v)
		for _, c := range v.children {
			sync(c)
		}
	}
	for _, v := range roots {
		if v.deleted {
			continue
		}
		sync(v)
		// A row, what holds it and a view with an active descendant have the menu a view in them listens for.
		for p := v.parent; p != nil; p = p.parent {
			if r := p.viewProps().Role; r.IsRow() || r.HoldsRows() || p.viewProps().ActiveDescendant != 0 {
				holders[p] = true
			}
		}
	}
	for p := range holders {
		w.syncMenuAction(p)
	}
}

// syncFieldMenu gives v's text view, when v listens for context menus, an action that reports its menu, and takes it back when v stops. A GtkTextView has a menu.popup of its own that opens GTK's menu, which it lists to AT-SPI. GTK looks an action up in the widget's class before its groups, so no menu.popup of ours could replace it: GTK's is disabled, which leaves it out of the list, and ours is called context.menu beside it. A GtkEntry offers none: GTK lists a fixed set of actions for it.
func (w *window) syncFieldMenu(v *view) {
	offers := v.textView != 0 && v.events.Has(driver.EventContextMenu)
	if offers == v.menuAction {
		return
	}
	v.menuAction = offers
	if v.textView == 0 {
		return
	}
	bindWindowLimits()
	gtkWidgetActionSetEnabled(v.textView, cstr("menu.popup"), boolInt(!offers))
	if offers {
		insertAction(v.textView, "context", "menu", cbAccessMenu, v.widget)
	} else {
		gtkWidgetInsertActionGroup(v.textView, cstr("context"), 0)
	}
}

// syncMenuAction does it for v. A view with GTK's generic role, laying out others, is no stop of a screen reader and gets none, as each action costs memory.
func (w *window) syncMenuAction(v *view) {
	if v.kind == driver.KindInput {
		w.syncFieldMenu(v)
		return
	}
	offers := v.widget != 0 && v.role >= 0 && viewtree.OffersContextMenu(v, viewParent, func(v *view) []*view { return v.children },
		func(v *view) driver.Role { return v.viewProps().Role }, func(v *view) *view { return w.view(v.viewProps().ActiveDescendant) }, listensForMenus)
	if offers == v.menuAction {
		return
	}
	if !offers {
		if v.widget != 0 {
			gtkWidgetInsertActionGroup(v.widget, cstr("menu"), 0)
		}
		v.menuAction = false
		return
	}
	insertAction(v.widget, "menu", "popup", cbAccessMenu, v.widget)
	v.menuAction = true
}

// insertAction gives widget the action prefix.name, which calls callback for the view whose widget is host.
func insertAction(widget uintptr, prefix, name string, callback, host uintptr) {
	action, group := gSimpleActionNew(cstr(name), 0), gSimpleActionGroupNew()
	gSignalConnect(action, "activate", callback, host)
	gActionMapAddAction(group, action)
	gtkWidgetInsertActionGroup(widget, cstr(prefix), group)
	gObjectUnref(action)
	gObjectUnref(group)
}

// accessMenuCallback opens the context menu assistive technology asked widget's view for.
func accessMenuCallback(action, parameter, widget uintptr) {
	r, ok := lookupWidget(widget)
	if !ok || r.w == nil || r.v == nil || r.v.deleted || r.w.closing.Load() {
		return
	}
	if r.v.kind == driver.KindInput {
		for p := r.v; p != nil; p = p.parent {
			if p.viewProps().Disabled || p == r.v && p.inputConfig().Disabled {
				return
			}
		}
		if r.w.focus != r.v {
			r.w.focusEntry(r.v)
		}
		r.w.inputMenuAtCaret(r.v, driver.Modifiers{})
		return
	}
	r.w.engine.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: r.v.id, Keyboard: true})
}
