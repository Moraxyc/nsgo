//go:build darwin && !ios

package macos

import (
	"slices"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/viewtree"
)

// Keyboard focus for pressable views, as NSH's macOS backend gives it: a
// view that takes presses or is Focusable is in AppKit's key view loop
// with the text fields, unless it is disabled, hidden, NoFocus or under a
// newer modal;
// a click presses it without focusing it, and Return or Space press it
// once while it has the focus. A modal remembers what had the focus as it
// came and gives it back when it goes, if the focus fell to the window.

// focusMethods are the views' first responder methods.
func focusMethods() []objc.MethodDef {
	return []objc.MethodDef{
		// Only the view itself takes the focus: the holder of its children (an effect's or a clip's container) is no second Tab stop.
		{Cmd: sel("acceptsFirstResponder"), Fn: func(self objc.ID, _ objc.SEL) bool {
			v := views[self]
			if v == nil || v.native != self || !v.focusable() {
				return false
			}
			if v.surface.suppressImplicitFocus && self.Send(selWindow) == v.surface.window {
				return false
			}
			return v.surface.focusRequest || !v.surface.clicking()
		}},
		{Cmd: sel("canBecomeKeyView"), Fn: func(self objc.ID, _ objc.SEL) bool {
			v := views[self]
			return v != nil && v.native == self && v.focusable()
		}},
		{Cmd: sel("becomeFirstResponder"), Fn: func(self objc.ID, cmd objc.SEL) bool {
			if v := views[self]; v != nil {
				v.dispatch(driver.EventFocus)
			}
			return true
		}},
		{Cmd: sel("resignFirstResponder"), Fn: func(self objc.ID, cmd objc.SEL) bool {
			// A component moving the focus into its own views keeps the element's (nativefocus.go).
			if v := views[self]; v != nil && v.surface.nativeHanding != v {
				v.dispatch(driver.EventBlur)
			}
			return true
		}},
		{Cmd: sel("keyDown:"), Fn: func(self objc.ID, cmd objc.SEL, event objc.ID) {
			v := views[self]
			const tab, shift = 48, 1 << 17
			if v != nil && objc.Send[uint16](event, sel("keyCode")) == tab {
				// The surface around takes the keys that reach it; Tab moves
				// the focus here across focus scopes and popover panels.
				back := objc.Send[uint](event, sel("modifierFlags"))&shift != 0
				if v.surface.tab(self, back) {
					return
				}
				w := self.Send(selWindow)
				if w == 0 {
					w = v.surface.window
				}
				if back {
					w.Send(sel("selectPreviousKeyView:"), self)
				} else {
					w.Send(sel("selectNextKeyView:"), self)
				}
				return
			}
			if v == nil || !v.pressable() || !activates(event) {
				apple.Super(self, cmd, event)
				return
			}
			if !objc.Send[bool](event, sel("isARepeat")) {
				mods := apple.Modifiers(objc.Send[uint](event, sel("modifierFlags")))
				for _, k := range []driver.EventKind{driver.EventPressDown, driver.EventPressUp, driver.EventPress} {
					v.report(driver.Event{Kind: k, Index: -1, Count: 1, Modifiers: mods})
				}
			}
		}},
		{Cmd: sel("keyUp:"), Fn: func(self objc.ID, cmd objc.SEL, event objc.ID) {
			if v := views[self]; v == nil || !v.pressable() || !activates(event) {
				apple.Super(self, cmd, event)
			}
		}},
		// AppKit gives a view Control+Return here first, from macOS 15. A pressable view keeps it, as Return presses it with any modifiers.
		{Cmd: sel("contextMenuKeyDown:"), Fn: func(self objc.ID, cmd objc.SEL, event objc.ID) {
			if v := views[self]; v != nil && v.pressable() && activates(event) {
				self.Send(sel("keyDown:"), event)
				return
			}
			apple.Super(self, cmd, event)
		}},
		{Cmd: selShowContextMenu, Fn: func(self objc.ID, cmd objc.SEL, sender objc.ID) {
			if !contextMenuKey(self, currentKeyDown()) {
				apple.Super(self, cmd, sender)
			}
		}},
	}
}

// selShowContextMenu is what AppKit asks of the first responder for the context menu key, Control+Return from macOS 15, before it sends the key itself. AppKit's own answer looks for a menu around the view and, finding none, lets the key go on as keyDown:.
var selShowContextMenu = sel("showContextMenuForSelection:")

// contextMenuKey opens the menu of the view or input whose native view first has the focus, or of the nearest view around it that has one, once per press, and reports whether it took event, the key press asking for it, 0 when something else asks. App bindings and OnKeyDown have had the key by now (filterEvent).
func contextMenuKey(first, event objc.ID) bool {
	v := views[first]
	switch {
	case v != nil && v.input != nil:
		return v.input.reportMenuKey(event)
	case v == nil && objc.Send[bool](first, sel("isKindOfClass:"), apple.Class("NSTextView")):
		return pasteInput(first).reportMenuKey(event)
	}
	if v == nil || v.native != first || !v.focusable() || !v.offersContextMenu() {
		return false
	}
	if event == 0 || !objc.Send[bool](event, sel("isARepeat")) {
		v.surface.engine.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: v.id, Modifiers: keyModifiers(event), Keyboard: true})
	}
	return true
}

// passContextMenuKey is contextMenuKey for a key event that goes straight to first rather than through NSApplication, which would ask for the menu.
func passContextMenuKey(first, event objc.ID) bool {
	const returnKey, held = 36, flagShift | flagControl | flagOption | flagCommand
	if v := views[first]; v != nil && v.pressable() {
		return false // it presses the view
	}
	return objc.Send[bool](objc.ID(apple.Class("NSView")), sel("instancesRespondToSelector:"), selShowContextMenu) &&
		objc.Send[uint16](event, sel("keyCode")) == returnKey && objc.Send[uint](event, sel("modifierFlags"))&held == flagControl &&
		contextMenuKey(first, event)
}

// currentKeyDown is the key press AppKit is handling, 0 for none.
func currentKeyDown() objc.ID {
	event := nsApp().Send(sel("currentEvent"))
	if event == 0 || objc.Send[uint](event, sel("type")) != evKeyDown {
		return 0
	}
	return event
}

// keyModifiers are the modifiers held with key event event, none for 0.
func keyModifiers(event objc.ID) driver.Modifiers {
	if event == 0 {
		return driver.Modifiers{}
	}
	return apple.Modifiers(objc.Send[uint](event, sel("modifierFlags")))
}

// offersContextMenu is viewtree.OffersContextMenu of v.
func (v *view) offersContextMenu() bool {
	return viewtree.OffersContextMenu(v, func(v *view) *view { return v.up }, (*view).treeChildren,
		func(v *view) driver.Role { return v.viewProps().Role }, (*view).activeDescendantView, func(v *view) bool { return v.input == nil && v.events.Has(driver.EventContextMenu) })
}

// activates reports whether a key event is Return, the keypad's Enter or Space, with any modifiers: the keymap has already had the key.
func activates(event objc.ID) bool {
	code := objc.Send[uint16](event, sel("keyCode"))
	return code == 36 || code == 76 || code == 49
}

// focusable reports whether v may take the keyboard focus.
func (v *view) focusable() bool {
	return v.kind != driver.KindInput && v.viewProps().FocusStop(v.events) && !v.isDisabledInTree() && v.inFocusScope()
}

func (v *view) inFocusScope() bool {
	if v.native == 0 || objc.Send[bool](v.native, sel("isHiddenOrHasHiddenAncestor")) || v.native.Send(selWindow) == 0 {
		return false
	}
	if top := v.surface.newestModal(); top != nil {
		return v.isLogicalDescendantOf(top) || v.above(top)
	}
	return true
}

// isLogicalDescendantOf reports whether v is ancestor or lies below ancestor in
// NSGo's logical view tree (including overlays adopted into overlay panels).
func (v *view) isLogicalDescendantOf(ancestor *view) bool {
	if v == nil || ancestor == nil {
		return false
	}
	for p := v; p != nil; p = p.up {
		if p == ancestor {
			return true
		}
	}
	return false
}

// nsViewInLogicalScope reports whether native view n lies inside scope or above
// it logically (handling views in overlay panels whose logical parent is in the
// owner window).
func (s *surface) nsViewInLogicalScope(n objc.ID, scope *view) bool {
	if n == 0 || scope == nil || scope.native == 0 {
		return false
	}
	if objc.Send[bool](n, sel("isDescendantOf:"), scope.native) {
		return true
	}
	for cur := n; cur != 0; cur = cur.Send(selSuperview) {
		if v := views[cur]; v != nil && v.surface == s {
			return v.isLogicalDescendantOf(scope) || v.above(scope)
		}
	}
	return false
}

// isDisabledInTree reports whether v or any logical ancestor is disabled.
func (v *view) isDisabledInTree() bool {
	for p := v; p != nil; p = p.up {
		if p.viewProps().Disabled {
			return true
		}
	}
	return false
}

func (v *view) isTabStop() bool {
	if v.input != nil {
		return !v.input.fs.Config.Disabled && !v.isDisabledInTree() && v.inFocusScope()
	}
	return v.focusable()
}

// focusScopeOf returns the innermost visible FocusScope ancestor of v within the topmost modal or an overlay above it (or within the surface root), along with whether any ancestor above that scope is disabled, or nil when v is not inside one or is under the topmost modal.
func (s *surface) focusScopeOf(v *view) (*view, bool) {
	if v == nil || v.native == 0 {
		return nil, false
	}
	modal := s.newestModal()
	if modal != nil && !v.isLogicalDescendantOf(modal) && !v.above(modal) {
		return nil, false
	}
	var scope *view
	ancestorDisabled := false
	for p := v; p != nil; p = p.up {
		if p.native == 0 || objc.Send[bool](p.native, sel("isHidden")) {
			return nil, false
		}
		if scope != nil && p.viewProps().Disabled {
			ancestorDisabled = true
		}
		if scope == nil && p.viewProps().FocusScope {
			scope = p
		}
		// What is around the modal confines nothing.
		if modal != nil && modal.isLogicalDescendantOf(p.up) {
			break
		}
	}
	return scope, ancestorDisabled
}

// tabInFocusScope confines Tab and Shift+Tab to the innermost enclosing FocusScope around current when one exists, returning false to leave Tab to the joined key view loop otherwise. start, when set, is the view in it Tab goes on after, as no view of it has the focus.
func (s *surface) tabInFocusScope(current, start *view, backward bool) bool {
	scope, ancestorDisabled := s.focusScopeOf(current)
	if scope == nil {
		return false
	}
	var stops []*view
	from := -1 // the stops before start's place
	var collect func(v *view, disabled bool)
	collect = func(v *view, disabled bool) {
		if v == nil || v.native == 0 || objc.Send[bool](v.native, sel("isHidden")) {
			return
		}
		if v != scope && v.kind == driver.KindModal {
			return
		}
		dis := disabled || v.viewProps().Disabled
		if !dis && v.isTabStop() {
			stops = append(stops, v)
		}
		if v == start {
			from = len(stops)
		}
		// The subviews stack; Tab follows the tree's order.
		for _, c := range v.treeChildren() {
			collect(c, dis)
		}
	}
	collect(scope, ancestorDisabled)
	if len(stops) == 0 {
		return true
	}
	next := 0
	if backward {
		next = len(stops) - 1
	}
	switch i := slices.Index(stops, current); {
	case from >= 0 && backward:
		next = (from + len(stops) - 1) % len(stops)
	case from >= 0:
		next = from % len(stops)
	case i >= 0 && backward:
		next = (i + len(stops) - 1) % len(stops)
	case i >= 0:
		next = (i + 1) % len(stops)
	}
	stops[next].tabTo()
	return true
}

// buildKeyLoop joins AppKit's per-window key view loops (the owner window plus
// any open overlay panels) and repositions in-window overlays with TabAfter
// right after their trigger for one Tab traversal without mutating AppKit's
// own links.
func (s *surface) buildKeyLoop(activeWindow objc.ID) *keyLoop[objc.ID] {
	if activeWindow != 0 {
		activeWindow.Send(sel("recalculateKeyViewLoop"))
	}
	if s.window != 0 && s.window != activeWindow {
		s.window.Send(sel("recalculateKeyViewLoop"))
	}
	root := s.rootView()
	if root == nil {
		return &keyLoop[objc.ID]{rawNext: rawKeyViewNext}
	}
	var panels []*view
	for _, p := range overlayPanels {
		if p.s == s && p.v != nil && p.panel != 0 {
			if p.panel != activeWindow && p.panel != s.window {
				p.panel.Send(sel("recalculateKeyViewLoop"))
			}
			panels = append(panels, p.v)
		}
	}
	order := &keyLoop[objc.ID]{rawNext: rawKeyViewNext}
	// Collect visible overlays with TabAfter: both in-window overlays under root
	// (or in or above the topmost modal) and overlays adopted into overlay panels.
	scope := root
	if modal := s.newestModal(); modal != nil {
		scope = modal
	}
	var overlays []*view
	for host := scope; host != nil; host = host.up {
		subs := host.childHost().Send(selSubviews)
		for i := range objc.Send[uint](subs, sel("count")) {
			sub := subs.Send(sel("objectAtIndex:"), i)
			if v := views[sub]; v != nil && v.native == sub && v.up == host && v.viewProps().TabAfter != 0 && !v.viewStyle().Hidden && (host == scope || v.above(scope)) {
				overlays = append(overlays, v)
			}
		}
	}
	for _, v := range panels {
		if (v.isLogicalDescendantOf(scope) || v.above(scope)) && v.viewProps().TabAfter != 0 && !v.viewStyle().Hidden && !slices.Contains(overlays, v) {
			overlays = append(overlays, v)
		}
	}
	// Splice in reverse order so overlays sharing the same predecessor keep
	// their relative order.
	for _, overlay := range slices.Backward(overlays) {
		after := s.tabPredecessor(overlay)
		if after == 0 || after == overlay.native || objc.Send[bool](after, sel("isDescendantOf:"), overlay.native) {
			continue
		}
		if overlayPanelOf(overlay) != nil {
			order.spliceDisjoint(after, overlay.native)
			continue
		}
		// In-window overlay: find the last view in overlay's subtree along the loop.
		last := overlay.native
		for range 1 << 16 {
			next, ok := order.next(last, false)
			if !ok || next == overlay.native || !objc.Send[bool](next, sel("isDescendantOf:"), overlay.native) {
				break
			}
			last = next
		}
		order.spliceSameLoop(after, overlay.native, last)
	}
	return order
}

func rawKeyViewNext(at objc.ID, backward bool) (objc.ID, bool) {
	if at == 0 {
		return 0, false
	}
	var next objc.ID
	if backward {
		next = at.Send(sel("previousKeyView"))
	} else {
		next = at.Send(sel("nextKeyView"))
	}
	return next, next != 0
}

// tabPredecessor returns the NSView immediately before overlay in the key view
// loop according to overlay's ViewProps.TabAfter.
func (s *surface) tabPredecessor(overlay *view) objc.ID {
	id := overlay.viewProps().TabAfter
	if id == 0 || int(id) >= len(s.views) {
		return 0
	}
	v := s.views[id]
	if v == nil || v.native == 0 {
		return 0
	}
	if v.input != nil && v.input.field != 0 {
		return v.input.field
	}
	return v.native
}

// tab moves keyboard focus from from (an NSView, field editor, or input) to
// the next or previous Tab stop in logical Tab order (honoring FocusScope,
// topmost modal, and popover TabAfter across overlay panels).
func (s *surface) tab(from objc.ID, backward bool) bool {
	if s == nil || s.closed || from == 0 {
		return false
	}
	start := from
	if objc.Send[bool](start, sel("isKindOfClass:"), apple.Class("NSTextView")) &&
		objc.Send[bool](start, sel("isFieldEditor")) {
		if del := start.Send(sel("delegate")); del != 0 && objc.Send[bool](del, sel("isKindOfClass:"), apple.Class("NSView")) {
			start = del
		}
	}
	if cur := views[start]; cur != nil && cur.surface == s {
		if s.tabInFocusScope(cur, nil, backward) {
			return true
		}
	}
	return s.tabInKeyLoop(from, start, backward)
}

// tabInKeyLoop is tab outside a FocusScope, from start in the joined key view loop, which is from or the field from edits.
func (s *surface) tabInKeyLoop(from, start objc.ID, backward bool) bool {
	w := start.Send(selWindow)
	if w == 0 {
		return false
	}
	modal := s.newestModal()
	scope := s.rootView()
	if modal != nil {
		scope = modal
	}
	if scope == nil {
		return false
	}
	order := s.buildKeyLoop(w)
	at := start
	for range 1 << 16 {
		next, ok := order.next(at, backward)
		if !ok || next == start {
			if modal == nil {
				return false
			}
			// Keep Tab trapped inside an open modal rather than letting callers
			// fall back to AppKit's key view loop across covered views.
			if first := s.firstResponder(); first == from || first == start {
				return true
			}
			if s.focusKeyView(start, scope) {
				return true
			}
			return ok
		}
		at = next
		if next == from || objc.Send[bool](from, sel("isDescendantOf:"), next) || objc.Send[bool](start, sel("isDescendantOf:"), next) {
			continue
		}
		if s.focusKeyView(next, scope) {
			return true
		}
	}
	return modal != nil
}

// focusKeyView moves keyboard focus to next if it is a valid visible Tab stop
// inside scope, returning whether it focused next.
func (s *surface) focusKeyView(next objc.ID, scope *view) bool {
	if objc.Send[bool](next, sel("isHiddenOrHasHiddenAncestor")) || !s.nsViewInLogicalScope(next, scope) {
		return false
	}
	if v := views[next]; v != nil && v.surface == s {
		if v.input != nil {
			if next != v.input.field || !v.isTabStop() {
				return false
			}
			v.tabTo()
			return true
		}
		if next != v.native || !v.focusable() {
			return false
		}
		v.focus()
		return true
	}
	if objc.Send[bool](next, sel("canBecomeKeyView")) {
		s.makeFirstResponder(next)
		return true
	}
	return false
}

// tabWhenUnfocused handles Tab and Shift+Tab while nothing in the surface holds
// keyboard focus (firstResponder is nil, the window, or the content surface).
// Leaving Tab to AppKit while firstResponder is the window causes AppKit to
// select NsgoSurface (its initialFirstResponder) first, swallowing the first
// Tab press. When a focus starting point is active (from a removed view or a
// field blurred by Return), Tab continues from it; otherwise Tab enters the
// surface's key view loop directly.
func (s *surface) tabWhenUnfocused(event objc.ID) bool {
	const tab = 48
	flags := apple.Modifiers(objc.Send[uint](event, sel("modifierFlags")))
	if objc.Send[uint16](event, sel("keyCode")) != tab || flags.Platform || flags.Control || flags.Alt {
		return false
	}
	if first := s.firstResponder(); first != 0 && first != s.native && first != s.focusWindow() {
		return false
	}
	if s.tabFromFocusStart(flags.Shift) {
		return true
	}
	if s.focusWindow() != s.window {
		return false
	}
	s.tabFromSurface(flags.Shift)
	return true
}

// tabFromFocusStart has Tab and Shift+Tab go on from where the view with the
// focus was (driver.ItemFocusStart), while nothing has the focus and AppKit
// would start at the window's first key view. It reports whether it moved the
// focus.
func (s *surface) tabFromFocusStart(backward bool) bool {
	if s.focusStart == 0 {
		return false
	}
	var start, in *view
	if int(s.focusStart) < len(s.views) && int(s.focusStartIn) < len(s.views) {
		start, in = s.views[s.focusStart], s.views[s.focusStartIn]
	}
	if start == nil || start.native == 0 || in == nil {
		return false
	}
	if modal := s.newestModal(); modal != nil && !in.isLogicalDescendantOf(modal) && !in.above(modal) {
		return false
	}
	if s.tabInFocusScope(in, start, backward) {
		return true
	}
	if backward && start.isTabStop() {
		start.tabTo()
		return true
	}
	from := start.native
	if start.input != nil && start.input.field != 0 {
		from = start.input.field
	}
	if s.tabInKeyLoop(from, from, backward) {
		return true
	}
	if start.isTabStop() {
		start.tabTo()
		return true
	}
	return false
}

// tabFromSurface enters the key view loop from the app's root. The content view
// can hold a text selection but is no Tab stop; clearing it to the window and
// selecting next would select that content view again.
func (s *surface) tabFromSurface(backward bool) {
	root := s.rootView()
	if root == nil {
		return
	}
	if !backward && root.focusable() {
		root.focus()
		return
	}
	if s.tab(root.native, backward) {
		return
	}
	if backward && root.focusable() {
		root.focus()
		return
	}
	if !s.embedded || s.newestModal() != nil {
		return
	}
	// Fallback for an embedded surface with no focusable views of its own so
	// Tab can move into the host window's controls.
	s.window.Send(sel("recalculateKeyViewLoop"))
	action := "selectKeyViewFollowingView:"
	if backward {
		action = "selectKeyViewPrecedingView:"
	}
	s.window.Send(sel(action), root.native)
}

// focus moves the first responder to a field or a keyboard stop. Clearing the field editor first also lets a command issued by a mouse press move focus: acceptsFirstResponder otherwise keeps that click in the editor.
func (v *view) focus() {
	if !v.inFocusScope() {
		return
	}
	if v.input != nil {
		if !v.input.fs.Config.Disabled && !v.isDisabledInTree() {
			v.input.focus()
		}
		return
	}
	if v.web != nil {
		if !v.isDisabledInTree() {
			v.surface.makeFirstResponder(v.web.View())
		}
		return
	}
	if !v.focusable() {
		return
	}
	w := v.native.Send(selWindow)
	s := v.surface
	if w.Send(sel("firstResponder")) == v.native && w == s.focusWindow() &&
		(w == s.window || objc.Send[bool](w, sel("isKeyWindow")) || !objc.Send[bool](s.window, sel("isKeyWindow")) || !s.canOrderOverlay()) {
		return
	}
	if len(overlayPanels) != 0 && s.owns(w) {
		// In an overlay's panel or back from one.
		s.focusRequest = true
		defer func() { s.focusRequest = false }()
		s.makeFirstResponder(v.native)
		return
	}
	w.Send(selMakeFirstResponer, objc.ID(0))
	s.focusRequest = true
	defer func() { s.focusRequest = false }()
	w.Send(selMakeFirstResponer, v.native)
}

// tabTo focuses v as Tab reaches it, which selects a single-line field's whole text, as in any AppKit window, unless a selection set before waits for the focus.
func (v *view) tabTo() {
	in := v.input
	all := in != nil && !in.multiline && in.pendingSelection == nil
	v.focus()
	if all && in.editor() != 0 {
		in.selectRange(driver.TextRange{End: int(objc.Send[uint](in.editor().Send(selString), selLength))})
	}
}

// blur takes focus only from this view, leaving another responder alone.
func (v *view) blur() {
	if v.input != nil {
		v.input.unfocus()
	} else if w := v.native.Send(selWindow); w != 0 && w.Send(sel("firstResponder")) == v.native {
		w.Send(selMakeFirstResponer, objc.ID(0))
		if p := overlayPanelOfWindow(w); p != nil {
			// The keyboard focus goes back to the window.
			p.focused = false
			if objc.Send[bool](w, sel("isKeyWindow")) && p.s.window == p.owner {
				p.s.restoreOwnerKey()
			}
		}
	}
}

// blurWithin takes the focus from v and from the views and inputs in it, as it is disabled.
func (v *view) blurWithin() {
	v.unfocusLeavingInputs()
	if f := views[v.surface.firstResponder()]; f != nil && f.surface == v.surface && f.input == nil && f.isLogicalDescendantOf(v) {
		f.blur()
	}
}

// clicking reports whether the window is handling a mouse press, which
// presses a view without focusing it.
func (s *surface) clicking() bool {
	const leftDown, rightDown, otherDown = 1, 3, 25
	e := objc.ID(apple.Class("NSApplication")).Send(sel("sharedApplication")).Send(sel("currentEvent"))
	if e == 0 {
		return false
	}
	t := objc.Send[uint](e, sel("type"))
	return t == leftDown || t == rightDown || t == otherDown
}

// focusKeyUse returns the keys the view with the keyboard focus uses itself, which the keymap's bindings that yield them leave it (driver.FindKey): a field's or a page's editing keys, a pressable view's Return and Space, a slider's or a tab bar's arrows.
func (s *surface) focusKeyUse() driver.KeyUse {
	if s.editing() {
		return driver.KeyUseText
	}
	v := views[s.firstResponder()]
	if v == nil || v.surface != s {
		return 0
	}
	return driver.FocusKeyUse(v.kind, v.viewProps().Role, v.pressable())
}

// focusOnTyping gives the focus to the field that takes typed text (driver.MountItem.Field) as key event event starts some while nothing has it. AppKit then sends the event to the field's editor, so an input method composes there from the first key.
func (s *surface) focusOnTyping(event objc.ID) {
	v := s.viewOf(s.typing)
	if v == nil || v.input == nil || objc.Send[bool](event, sel("isARepeat")) {
		return
	}
	if first := s.firstResponder(); first != 0 && first != s.native && first != s.focusWindow() {
		return
	}
	code := driver.AppKitKeyCode(objc.Send[uint16](event, sel("keyCode")))
	if driver.KeyTypes(keyName(event), code, apple.Modifiers(objc.Send[uint](event, sel("modifierFlags"))), true) {
		v.focus()
	}
}

// observeResponder follows NSWindow's KVO-compliant firstResponder, including WebKit's descendants, native components' own views and windows belonging to an embedding host.
func (s *surface) observeResponder() {
	if s.stopResponder != nil {
		s.stopResponder()
		s.stopResponder = nil
	}
	w := s.window
	if w == 0 {
		s.responderChanged()
		return
	}
	key := apple.NSString("firstResponder").Send(sel("retain"))
	context := uintptr(s.native)
	w.Send(sel("addObserver:forKeyPath:options:context:"), appObserver, key, uint(0), context)
	s.stopResponder = func() {
		w.Send(sel("removeObserver:forKeyPath:context:"), appObserver, key, context)
		key.Send(selRelease)
	}
	s.responderChanged()
}

func (s *surface) reportWebFocus() {
	var focused *view
	for n := s.firstResponder(); n != 0 && objc.Send[bool](n, sel("isKindOfClass:"), apple.Class("NSView")); n = n.Send(selSuperview) {
		if v := views[n]; v != nil && v.surface == s && v.kind == driver.KindWeb {
			focused = v
			break
		}
	}
	if focused == s.webFocus {
		return
	}
	old := s.webFocus
	s.webFocus = focused
	if old != nil {
		old.dispatch(driver.EventBlur)
	}
	if focused != nil {
		focused.dispatch(driver.EventFocus)
	}
}

// newestModal returns the last modal that shows, or nil: one hidden with the page it is in covers nothing.
func (s *surface) newestModal() *view { return newestShown(s.modals) }

func newestShown(modals []*view) *view {
	for _, m := range slices.Backward(modals) {
		if !objc.Send[bool](m.native, sel("isHiddenOrHasHiddenAncestor")) {
			return m
		}
	}
	return nil
}

// modalCame remembers what had the focus as modal v came, a field's
// NSTextField rather than the shared field editor it edits in, and takes
// the focus off it.
func (s *surface) modalCame(v *view) {
	first := s.firstResponder()
	if objc.Send[bool](first, sel("isKindOfClass:"), apple.Class("NSTextView")) &&
		objc.Send[bool](first, sel("isFieldEditor")) {
		first = first.Send(sel("delegate"))
	}
	// A window, including an overlay's panel, can be its own first responder.
	if first != 0 && objc.Send[bool](first, sel("isKindOfClass:"), apple.Class("NSView")) {
		v.focusBefore = first.Send(sel("retain"))
	}
	s.modals = append(s.modals, v)
	// What the modal covers no longer hears the keys. The focus stays where it is in an embedding host's own views and in what shows above the modal, such as a Topmost overlay or an overlay's panel.
	if back := v.focusBefore; back != 0 && back != s.native && s.newestModal() == v && objc.Send[bool](back, sel("isDescendantOf:"), s.native) && !views[back].above(v) {
		s.makeFirstResponder(0)
	}
}

// modalGone gives the focus back to what had it as modal v came, if it
// fell to the window or the surface meanwhile and that can still take it.
// While a newer modal still covers that, the modal remembers it instead.
func (s *surface) modalGone(v *view) {
	i := slices.Index(s.modals, v)
	if i < 0 {
		return
	}
	s.modals = slices.Delete(s.modals, i, i+1)
	back := v.focusBefore
	v.focusBefore = 0
	if back == 0 {
		return
	}
	defer back.Send(selRelease)
	// A newer modal that remembered a view of v remembers v's instead.
	for _, m := range s.modals[i:] {
		if m.focusBefore != 0 && objc.Send[bool](m.focusBefore, sel("isDescendantOf:"), v.native) {
			m.focusBefore.Send(selRelease)
			m.focusBefore = back.Send(sel("retain"))
			return
		}
	}
	if m := newestShown(s.modals[i:]); m != nil {
		if m.focusBefore == 0 || m.focusBefore == s.native {
			m.focusBefore.Send(selRelease)
			m.focusBefore = back.Send(sel("retain"))
		}
		return
	}
	first := s.firstResponder()
	if first != 0 && first != s.window && first != s.native && first != s.focusWindow() {
		return
	}
	if back.Send(selWindow) != s.window || !objc.Send[bool](back, sel("acceptsFirstResponder")) {
		return
	}
	if b := views[back]; b != nil && b.isDisabledInTree() {
		return // disabled while the modal covered it
	}
	s.makeFirstResponder(back)
	// A field comes back with the caret at the end, its text unselected.
	if !objc.Send[bool](back, sel("respondsToSelector:"), sel("currentEditor")) {
		return
	}
	if editor := back.Send(sel("currentEditor")); editor != 0 {
		n := objc.Send[uint](editor.Send(sel("string")), sel("length"))
		editor.Send(sel("setSelectedRange:"), apple.NSRange{Location: n})
	}
}
