//go:build linux && !android

package linux

import (
	"slices"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/viewtree"
)

// Focus stays in the newest modal and what is above it. Every active Tab stop keeps GTK focusable
// enabled so AT-SPI reports it as focusable to screen readers such as Orca;
// NsgoView's focus vfunc declines GTK's directional traversal so mapping a
// window does not focus a button or field on the app's behalf.
func (v *view) focusKind() driver.ViewKind { return v.kind }
func (v *view) focusHidden() bool          { return v.viewStyle().Hidden }
func (v *view) focusDisabled() bool        { return v.viewProps().Disabled }
func (v *view) focusDeleted() bool         { return v.deleted }
func (v *view) focusChildren() []*view     { return v.children }
func (v *view) focusParent() *view         { return v.parent }
func (v *view) focusIsScope() bool         { return v.viewProps().FocusScope }
func (v *view) focusStopSelf() bool {
	return viewCanFocusStop(v.kind, v.viewProps(), v.events, v.inputConfig().Disabled)
}

func (w *window) focusScope() *view {
	if w.focusScopeValid {
		return w.focusScopeCache
	}
	w.focusScopeCache = activeFocusScope(w.view(w.root))
	w.focusScopeValid = true
	return w.focusScopeCache
}

func (w *window) invalidateFocusScope() {
	w.focusScopeValid = false
	w.focusScopeCache = nil
}

// focusableView reports whether v is a keyboard stop: an enabled field or a stop view, in no disabled view, that shows within the newest modal or above it.
func (w *window) focusableView(v *view) bool { return w.focusableIn(v, w.focusScope()) }

// focusableIn is focusableView for a focus scope the caller found once, as Tab does for every view.
func (w *window) focusableIn(v, scope *view) bool {
	return w.reachableIn(v, scope) && v.focusStopSelf()
}

// reachableIn reports whether v shows in the window, in no disabled view, within scope or above it.
func (w *window) reachableIn(v, scope *view) bool {
	if v == nil || v.deleted {
		return false
	}
	inside := false
	for p := v; p != nil; p = p.parent {
		if p.viewStyle().Hidden || p.viewProps().Disabled {
			return false
		}
		inside = inside || p == scope
		if p == w.view(w.root) {
			return inside || above(v, scope)
		}
	}
	return false
}

// inputFocusWidget returns the native GTK widget that takes keyboard focus for
// a KindInput view: its GtkTextView when multiline, or its GtkEntry delegate.
func (w *window) inputFocusWidget(v *view) uintptr {
	if v == nil || v.entry == 0 {
		return 0
	}
	if v.textView != 0 {
		return v.textView
	}
	return gtkEditableGetDelegate(v.entry)
}

func (w *window) setViewFocusable(v *view, on bool) {
	if v == nil || v.widget == 0 || v.focusable == on {
		return
	}
	v.focusable = on
	gtkWidgetSetFocusable(v.widget, boolInt(on))
}

func (w *window) setEditorFocusable(v *view, on bool) {
	if v == nil || v.editorFocusable == on {
		return
	}
	editor := w.inputFocusWidget(v)
	if editor == 0 {
		v.editorFocusable = false
		return
	}
	v.editorFocusable = on
	gtkWidgetSetFocusable(editor, boolInt(on))
}

func (w *window) clearFocusableSubtree(v *view) {
	if v == nil || v.deleted {
		return
	}
	w.setViewFocusable(v, false)
	w.setEditorFocusable(v, false)
	for _, c := range v.children {
		w.clearFocusableSubtree(c)
	}
}

func (w *window) inRootTree(v *view) bool {
	root := w.view(w.root)
	if root == nil {
		return false
	}
	for p := v; p != nil; p = p.parent {
		if p == root {
			return true
		}
	}
	return false
}

// syncFocusable updates GTK's focusable flag across the mounted tree (and
// clears any views detached from it) so AT-SPI matches the active Tab stops.
func (w *window) syncFocusable(detached []*view) {
	for _, v := range detached {
		if v != nil && !v.deleted && !w.inRootTree(v) {
			w.clearFocusableSubtree(v)
		}
	}
	root := w.view(w.root)
	scope := activeFocusScope(root)
	w.focusScopeCache = scope
	w.focusScopeValid = true
	if root == nil {
		return
	}
	syncFocusSubtree(root, scope, false, false, func(v *view, viewFocus, editorFocus bool) {
		w.setViewFocusable(v, viewFocus)
		w.setEditorFocusable(v, editorFocus)
	})
}

// syncFocusableIncremental updates GTK's focusable flag only for views (and
// subtrees) touched by a batch that did not change the active modal focus
// scope, avoiding a full-tree walk on every tick or row-binding scroll batch.
func (w *window) syncFocusableIncremental(detached, singles, subtrees []*view) {
	for _, v := range detached {
		if v != nil && !v.deleted && !w.inRootTree(v) {
			w.clearFocusableSubtree(v)
		}
	}
	root := w.view(w.root)
	if root == nil {
		return
	}
	scope := w.focusScope()
	ancestorState := func(v *view) (inRoot, insideScope, parentOff bool) {
		for p := v.parent; p != nil; p = p.parent {
			if p.deleted {
				return false, false, false
			}
			if p.viewStyle().Hidden || p.viewProps().Disabled {
				parentOff = true
			}
			if p == scope {
				insideScope = true
			}
			if p == root {
				inRoot = true
				break
			}
		}
		if v == root {
			inRoot = true
		}
		return inRoot, insideScope || inRoot && above(v, scope), parentOff
	}
	set := func(v *view, viewFocus, editorFocus bool) {
		w.setViewFocusable(v, viewFocus)
		w.setEditorFocusable(v, editorFocus)
	}
	for _, v := range singles {
		if v == nil || v.deleted {
			continue
		}
		inRoot, inside, off := ancestorState(v)
		if !inRoot {
			set(v, false, false)
			continue
		}
		stop := !off && !v.viewStyle().Hidden && (inside || v == scope) && v.focusStopSelf()
		viewFocus, editorFocus := widgetFocusableTargets(v.kind, stop)
		set(v, viewFocus, editorFocus)
	}
	for _, v := range subtrees {
		if v == nil || v.deleted {
			continue
		}
		inRoot, inside, off := ancestorState(v)
		if !inRoot {
			w.clearFocusableSubtree(v)
			continue
		}
		syncFocusSubtree(v, scope, inside, off, set)
	}
}

func (w *window) focusedView() *view {
	if w.controlFocus != nil {
		return w.controlFocus
	}
	return w.focusedEntry()
}

// focusOnTyping gives the focus to the field that takes typed text (driver.MountItem.Field) as a key starts some while nothing has it, and reports whether it did.
func (w *window) focusOnTyping(keycode, keyval, state uint32) bool {
	v := w.view(w.typing)
	if v == nil || v.entry == 0 && v.textView == 0 || w.focus != nil || w.controlFocus != nil || w.focusedWeb() != nil {
		return false
	}
	name, mods, _ := w.keyEvent(keycode, keyval, state, true)
	if !driver.KeyTypes(name, keyCode(keycode), mods, false) {
		return false
	}
	w.focusCommand(v, false)
	return w.focus == v
}

// focusCommand applies ItemFocus. A single-line field is focused without GTK's select-on-focus: it keeps a selection set in the same batch, or else gets the caret at the end of its text.
func (w *window) focusCommand(v *view, selectionSet bool) {
	if v.entry == 0 || v.textView != 0 {
		w.focusView(v)
		return
	}
	if w.focus == v || !w.focusableView(v) {
		return
	}
	w.setControlFocus(nil)
	w.setEditorFocusable(v, true)
	grabbed := gtkEntryGrabFocusWithoutSelecting(v.entry) != 0
	if !w.entryRests(v) {
		w.wakeCaret(v)
	}
	if grabbed && !selectionSet {
		end := int32(utf8.RuneCountInString(w.editorText(v)))
		gtkEditableSelectRegion(v.entry, end, end)
	}
}

// focusView grabs the actual GTK widget; focus reports then drive the engine's focus and focus-visible styles as they do for text fields.
func (w *window) focusView(v *view) {
	if v.web != nil {
		if v.web.widget != 0 && w.reachableIn(v, w.focusScope()) {
			gtkWidgetGrabFocus(v.web.widget)
		}
		return
	}
	if !w.focusableView(v) {
		return
	}
	if v.entry != 0 {
		w.focusEntry(v)
		return
	}
	w.setViewFocusable(v, true)
	if gtkWidgetGrabFocus(v.widget) != 0 {
		w.setControlFocus(v)
	}
}

func (w *window) setControlFocus(v *view) {
	if v != nil {
		w.focusedPartCanvas, w.focusedPartID = nil, ""
	}
	old := w.controlFocus
	if old == v {
		return
	}
	w.controlFocus = v
	w.keyMatcher.Reset()
	if old != nil && !old.deleted {
		if old.events.Has(driver.EventBlur) {
			w.engine.Dispatch(driver.Event{Kind: driver.EventBlur, ID: old.id})
		}
	}
	if v != nil && v.events.Has(driver.EventFocus) {
		w.engine.Dispatch(driver.Event{Kind: driver.EventFocus, ID: v.id})
	}
	w.nativeFocusChanged(old, v)
}

func controlFocusCallback(widget, pspec, data uintptr) {
	r, ok := lookupWidget(widget)
	if !ok || r.v == nil {
		return
	}
	w, v := r.w, r.v
	top := w.toplevel()
	var cur uintptr
	if top != 0 {
		cur = gtkWindowGetFocus(top)
	}
	if top != 0 && cur == widget {
		w.setControlFocus(v)
	} else if w.controlFocus == v && (w.inMenu(cur) || cur == 0 && (w.menuFocusPending || w.barMenuOpen() || w.popover != 0)) {
		// Opening a native menu moves GTK's window focus into the menu popover
		// until restoreMenuFocus gives it back (GTK clears the old widget's
		// has-focus before updating the window's focus-widget); keep
		// controlFocus intact so a focused view does not blur and drop its key
		// bindings.
	} else if w.controlFocus == v && v.nativeFocuser() != nil {
		// A component that took the focus into its own widget keeps it:
		// GTK names the window's new focus widget after this.
		w.post(func() {
			if top := w.toplevel(); w.controlFocus == v && !w.componentHolds(v) && (top == 0 || gtkWindowGetFocus(top) != v.widget) {
				w.setControlFocus(nil)
			}
		})
	} else if w.controlFocus == v {
		w.setControlFocus(nil)
	}
}

// keyboardStop reports whether v is a keyboard stop whatever modal shows: in the window, not hidden, an enabled field or a stop view.
func (w *window) keyboardStop(v *view) bool { return w.focusableIn(v, w.view(w.root)) }

// coverFocus takes the focus off a field or stop that is no longer a keyboard stop. One a modal covers is kept in covered to get it back as the modal goes. A batch runs it before its focus requests, so a modal that focuses its own stop as it comes still gives the focus back to the stop it covered.
func (w *window) coverFocus() {
	v := w.focusedView()
	if v == nil || w.focusableView(v) {
		return
	}
	w.focusEntry(nil)
	if w.keyboardStop(v) {
		w.covered = append(w.covered, v)
	}
}

// checkFocus runs after each batch's focus requests. Covered views that went, hid or stopped being stops are forgotten; one a closed modal uncovered gets the focus back if nothing has it by then, else it is forgotten too. The newest is checked first, so modals closing one after another each give back what they covered.
func (w *window) checkFocus() {
	w.coverFocus()
	if len(w.covered) == 0 {
		return
	}
	w.covered = slices.DeleteFunc(w.covered, func(v *view) bool { return !w.keyboardStop(v) })
	scope := w.focusScope()
	for n := len(w.covered); n > 0 && w.focusableIn(w.covered[n-1], scope); n-- {
		v := w.covered[n-1]
		w.covered = w.covered[:n-1]
		if w.focusedView() == nil {
			w.focusView(v)
		}
	}
}

func (w *window) tab(back bool) bool {
	dir := driver.NativeFocusForward
	if back {
		dir = driver.NativeFocusBackward
	}
	return w.tabFrom(w.focusedView(), back, dir)
}

// tabFrom is tab from cur, a component's view handing the focus on
// included, moving the focus in direction dir.
func (w *window) tabFrom(cur *view, back bool, dir driver.NativeFocusDirection) bool {
	modalScope := w.focusScope()
	type tabStop struct {
		view *view
		part *canvasPart
	}
	current := tabStop{view: cur}
	if canvas, part := w.focusedCanvasPart(); part != nil && cur == w.focusedView() {
		current = tabStop{canvas, part}
	}
	// Without a focus, Tab goes on from where a view that had it was.
	in, start := current.view, (*view)(nil)
	if in == nil {
		in, start = w.view(w.focusStartIn), w.view(w.focusStart)
		for p := start; p != nil; p = p.parent {
			if p.viewProps().Disabled {
				start = p // the walk leaves out what is in it
			}
		}
	}
	root, bound := w.view(w.root), modalScope
	if in != nil && above(in, modalScope) {
		bound = root
	}
	scope := tabFocusScope(bound, in)
	for p := modalScope; p != nil; p = p.parent {
		if p == scope {
			scope = modalScope // around the modal, or none
		}
	}
	var raw []*view
	var walk func(*view)
	walk = func(v *view) {
		if v.deleted || v.viewStyle().Hidden || (v != scope && v.kind == driver.KindModal) {
			if v == start {
				raw = append(raw, v)
			}
			return
		}
		raw = append(raw, v)
		for _, c := range v.treeChildren() {
			walk(c)
		}
	}
	if scope != nil {
		walk(scope)
	}
	// Tab goes on from the modal's stops to those of what is above it.
	for p := scope; scope == modalScope && p != nil && p != root && p.parent != nil; p = p.parent {
		for _, c := range p.parent.treeChildren() {
			if above(c, modalScope) {
				walk(c)
			}
		}
	}
	ordered := viewtree.TabOrder(raw,
		func(v *view) driver.NodeID { return v.id },
		func(v *view) *view { return v.parent },
		func(v *view) driver.NodeID {
			if v.deleted || v.viewStyle().Hidden {
				return 0
			}
			return v.viewProps().TabAfter
		},
	)
	var stops []tabStop
	from := -1 // the stops before start's place
	for _, v := range ordered {
		if w.focusableIn(v, modalScope) {
			stops = append(stops, tabStop{view: v})
		}
		// Canvas parts have GTK widgets but are not children in the view tree.
		if len(v.parts) > 0 && w.reachableIn(v, modalScope) {
			for i := range v.parts {
				if v.parts[i].node.EffectiveActions() != 0 {
					stops = append(stops, tabStop{v, &v.parts[i]})
				}
			}
		}
		if v == start {
			from = len(stops)
		}
	}
	if len(stops) == 0 {
		return scope != nil && scope != modalScope
	}
	next := 0
	if back {
		next = len(stops) - 1
	}
	if i := slices.Index(stops, current); i >= 0 {
		if back {
			next = (i + len(stops) - 1) % len(stops)
		} else {
			next = (i + 1) % len(stops)
		}
	} else if from >= 0 {
		if back {
			next = (from + len(stops) - 1) % len(stops)
		} else {
			next = from % len(stops)
		}
	}
	// Keyboard traversal supersedes any earlier programmatic accessibility focus.
	w.focusedPartCanvas, w.focusedPartID = nil, ""
	if part := stops[next].part; part != nil {
		w.setControlFocus(nil)
		gtkWidgetGrabFocus(part.widget)
		return true
	}
	stop := stops[next].view
	if stop.entry != 0 && stop.textView == 0 {
		w.setControlFocus(nil)
		w.setEditorFocusable(stop, true)
		gtkWidgetGrabFocus(stop.entry)
		return true
	}
	w.focusDir = dir
	w.focusView(stop)
	w.focusDir = driver.NativeFocusProgrammatic
	return true
}

// controlKey presses the focused pressable stop on Return or Space, once per physical press, after the keymap has had the key. A focusable view without press handlers leaves the key alone.
func (w *window) controlKey(keyval, state uint32, repeat bool) bool {
	v := w.controlFocus
	if !w.focusableView(v) || !v.events.Pressable() ||
		(keyval != gdkReturn && keyval != gdkKPEnter && keyval != gdkSpace) {
		return false
	}
	if !repeat {
		w.reportPress(v, modifiers(state))
	}
	return true
}

// reportPress reports a press of v made without a pointer.
func (w *window) reportPress(v *view, mods driver.Modifiers) {
	for _, kind := range []driver.EventKind{driver.EventPressDown, driver.EventPressUp, driver.EventPress} {
		if v.events.Has(kind) {
			w.engine.Dispatch(driver.Event{Kind: kind, ID: v.id, Index: -1, Count: 1, Modifiers: mods})
		}
	}
}
