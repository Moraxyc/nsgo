//go:build linux && !android

package linux

import "github.com/nsgo-dev/nsgo/internal/driver"

// offersPress reports whether assistive technology can press v: an enabled view with a role and a press of its own. A label forwards its press to a control that offers one itself, and a view with GTK's generic role, laying out others, is no stop of a screen reader.
func (v *view) offersPress() bool {
	if v.deleted || v.widget == 0 || v.role < 0 || v.kind == driver.KindInput || !v.events.Has(driver.EventPress) || v.viewProps().LabelPress {
		return false
	}
	for p := v; p != nil; p = p.parent {
		if p.viewProps().Disabled {
			return false
		}
	}
	return true
}

// syncPressAction gives v's widget the action view.press while v offers a press. GTK lists it to AT-SPI, by which Orca and UI automation press a view as they press GTK's own buttons.
func (v *view) syncPressAction() {
	offers := v.offersPress()
	if offers == v.pressAction {
		return
	}
	v.pressAction = offers
	if offers {
		insertAction(v.widget, "view", "press", cbAccessPress, v.widget)
	} else if v.widget != 0 {
		gtkWidgetInsertActionGroup(v.widget, cstr("view"), 0)
	}
}

// syncPressActions does it for v and the views in it, whose presses go with what disables v.
func (v *view) syncPressActions() {
	v.syncPressAction()
	for _, c := range v.children {
		c.syncPressActions()
	}
}

// accessPressCallback presses widget's view for assistive technology, as Return does, or reports the activate action that takes the press's place. It looks again whether the view takes one, as a modal may cover it meanwhile.
func accessPressCallback(action, parameter, widget uintptr) {
	r, ok := lookupWidget(widget)
	if !ok || r.w == nil || r.v == nil || r.w.closing.Load() || !r.v.offersPress() || !r.w.reachableIn(r.v, r.w.focusScope()) {
		return
	}
	if r.v.viewProps().HasAction(driver.ActionActivate) && r.v.events.Has(driver.EventAccessibilityAction) {
		r.w.engine.Dispatch(driver.Event{Kind: driver.EventAccessibilityAction, ID: r.v.id, Text: driver.ActionActivate})
		return
	}
	r.w.reportPress(r.v, driver.Modifiers{})
}
