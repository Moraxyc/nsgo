package nsgotest

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// MenuItem records an application, Dock or context menu item as the test sees it, including the resolved label, symbol, icon and shortcut.
type MenuItem struct {
	Label     string
	Subtitle  string
	Symbol    string
	Icon      core.MenuIcon
	Shortcut  string
	Role      core.MenuRole
	Disabled  bool
	Checkable bool
	Checked   bool
	Radio     bool
	Separator bool
	NotInText bool
	// Destructive marks an item of a system's menu on iOS that it shows in red.
	Destructive bool
	// HasHandler reports whether the app supplied an OnSelect handler.
	HasHandler bool
	Items      []MenuItem
}

func menuItems(entries []driver.MenuEntry) []MenuItem {
	if entries == nil {
		return nil
	}
	items := make([]MenuItem, len(entries))
	for i, e := range entries {
		items[i] = MenuItem{
			Label: e.Label, Subtitle: e.Subtitle, Symbol: e.Symbol, Icon: e.Icon.Clone(), Shortcut: e.Shortcut, Role: e.Role, Disabled: e.Disabled,
			Checkable: e.Checkable, Checked: e.Checked, Radio: e.Radio, Separator: e.Separator,
			NotInText: e.NotInText, Destructive: e.Destructive, HasHandler: e.ID != 0, Items: menuItems(e.Items),
		}
	}
	return items
}

func (a *App) clearPopupMenu() {
	a.popupMenu, a.PopupMenu, a.popupID, a.popupView, a.popupTree = nil, nil, 0, 0, nil
}

// EditMenu records the system touch edit menu an input opened with Ref.OpenEditMenu, clear of Bounds in surface points, offering Actions.
type EditMenu struct {
	Input   *View
	Bounds  core.Bounds
	Actions core.EditAction
}

// TextLoupe records the native text selection magnifier a view opened with Ref.ShowTextLoupe, at Point with Caret in surface points.
type TextLoupe struct {
	View  *View
	Point core.Point
	Caret core.Bounds
}

// openViewMenu opens the menu of v or the view around it that has one (View.Menu), as iOS's button over that view takes the tap or keyboard activation, its press reaching none of the app's views, and reports whether one opened. ClosePopup reports EventMenuClosed for that view.
func (a *App) openViewMenu(v *View) bool {
	id, viewID, tree := a.popupID, a.popupView, a.popupTree
	if !a.recordViewMenu(v) {
		return false
	}
	if id != 0 {
		a.postTo(tree, driver.Event{Kind: driver.EventMenuClosed, Count: id})
	} else if viewID != 0 {
		a.postTo(tree, driver.Event{Kind: driver.EventMenuClosed, ID: viewID})
	}
	a.Settle()
	return true
}

// recordViewMenu makes the menu a press of v opens the one that shows, and reports whether it opens one.
func (a *App) recordViewMenu(v *View) bool {
	for ; v != nil; v = v.Parent {
		if len(v.menu) == 0 {
			continue
		}
		b := v.surfaceFrame()
		a.popupMenu, a.PopupMenu = v.menu, v.Menu
		a.PopupAt, a.popupID, a.popupView, a.popupTree = core.Point{X: b.Origin.X, Y: b.Origin.Y + b.Size.Height}, 0, v.ID, a.tree
		return true
	}
	return false
}

func spanContextMenuAt(v *View, index int) []driver.MenuEntry {
	if v == nil || v.Kind != KindText || index < 0 {
		return nil
	}
	for i := range v.Spans {
		if sp := &v.Spans[i]; !sp.Hidden && len(driver.SpanMenu(sp)) > 0 && index >= sp.Start && index < sp.End {
			return driver.SpanMenu(sp)
		}
	}
	return nil
}

// nativeContextMenu is the system's context menu a long press on v opens, for a step that named match in it: that of v's span at index, or of the nearest view around it with one. A text input keeps the press for its own edit menu.
func nativeContextMenu(v, match *View, index int) []driver.MenuEntry {
	if v.Kind == KindInput || match.Kind == KindInput {
		return nil
	}
	if span := spanContextMenuAt(v, index); len(span) > 0 {
		return span
	}
	for p := v; p != nil; p = p.Parent {
		if len(p.contextMenu) > 0 {
			return p.contextMenu
		}
	}
	return nil
}

func (a *App) openNativeContextMenu(entries []driver.MenuEntry, at core.Point) {
	if a.target == nil {
		if a.popupID != 0 {
			a.postTo(a.popupTree, driver.Event{Kind: driver.EventMenuClosed, Count: a.popupID})
		} else if a.popupView != 0 {
			a.postTo(a.popupTree, driver.Event{Kind: driver.EventMenuClosed, ID: a.popupView})
		}
	}
	a.popupMenu, a.PopupMenu = entries, menuItems(entries)
	a.PopupAt, a.popupID, a.popupView, a.popupTree = at, 0, 0, a.tree
}
