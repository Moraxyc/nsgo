//go:build js && wasm

package web

import (
	"slices"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Keyboard focus for native components (driver.NativeFocuser) on the web.
// A Focusable component's element is a Tab stop like any focusable view
// (tabindex="0"); when focus lands on it, its component may move DOM focus
// into a control of its own inside the element, and the element keeps the
// engine's focus until focus leaves the element and all of its descendants.
// focusin and focusout on the surface host track focus entering, staying
// inside, and leaving the component's DOM tree, while NativeContext.FocusNext
// and FocusPrevious move focus along the engine's Tab order beside the element.

// nativeFocuser returns the component of v, a native view, when it takes
// the keyboard focus.
func (v *view) nativeFocuser() driver.NativeFocuser {
	if v == nil || v.kind != driver.KindNative || v.component == nil {
		return nil
	}
	f, _ := v.component.(driver.NativeFocuser)
	return f
}

// nativeFocusable reports whether v is a focusable native component view.
func (v *view) nativeFocusable() bool {
	if v == nil || v.kind != driver.KindNative || v.disabled || v.inDisabledView() {
		return false
	}
	p := v.viewProps()
	return !v.viewStyle().Hidden && !p.ElementsHidden && p.FocusStop(v.events)
}

// nativeContains reports whether el is v's element or a descendant of it.
func (s *surface) nativeContains(v *view, el js.Value) bool {
	return v != nil && v.el.Truthy() && el.Truthy() && el.Get("nodeType").Type() == js.TypeNumber && v.el.Call("contains", el).Bool()
}

// nativeHost returns the Focusable native view whose component holds DOM
// element el as a descendant of its element, or nil.
func (s *surface) nativeHost(el js.Value) *view {
	if !el.Truthy() || natives.Load() == nil {
		return nil
	}
	for p := el.Get("parentElement"); p.Truthy() && !p.Equal(s.host); p = p.Get("parentElement") {
		if v := s.viewOf(p); v != nil {
			if v.kind == driver.KindNative && v.nativeFocuser() != nil && v.nativeFocusable() {
				return v
			}
			return nil
		}
	}
	return nil
}

// tabDirection is the direction of the Tab being handled now, from noteTab,
// or a programmatic move otherwise.
func (s *surface) tabDirection() driver.NativeFocusDirection {
	switch s.tabbing {
	case 1:
		return driver.NativeFocusForward
	case 2:
		return driver.NativeFocusBackward
	}
	return driver.NativeFocusProgrammatic
}

// noteTab records a Tab key going down (backward for Shift+Tab) until the
// next macrotask, as the focus move the browser or tabFocusScope makes runs
// in the same event turn.
func (s *surface) noteTab(e js.Value) {
	if e.Get("key").String() != "Tab" || composingKey(e) ||
		e.Get("ctrlKey").Bool() || e.Get("altKey").Bool() || e.Get("metaKey").Bool() {
		return
	}
	s.tabbing = 1
	if e.Get("shiftKey").Bool() {
		s.tabbing = 2
	}
	if !s.tabTimer.Truthy() {
		if s.tabClear.IsUndefined() {
			s.tabClear = js.FuncOf(func(js.Value, []js.Value) any {
				s.tabTimer = js.Undefined()
				s.tabbing = 0
				return nil
			})
		}
		s.tabTimer = js.Global().Call("setTimeout", s.tabClear, 0)
	}
}

// closeNativeFocus cancels any pending Tab direction timer and releases its callback.
func (s *surface) closeNativeFocus() {
	if s.tabTimer.Truthy() && js.Global().Get("clearTimeout").Type() == js.TypeFunction {
		js.Global().Call("clearTimeout", s.tabTimer)
	}
	s.tabTimer = js.Undefined()
	s.tabbing = 0
	if !s.tabClear.IsUndefined() {
		s.tabClear.Release()
		s.tabClear = js.Func{}
	}
}

// nativeFocusIn handles focusin for a focusable native component's element or
// any descendant inside it, reporting whether the event was handled.
func (s *surface) nativeFocusIn(target js.Value) bool {
	if s.nativeFocus != nil && !s.nativeContains(s.nativeFocus, target) {
		s.nativeFocusLeft()
	}
	if natives.Load() == nil || !target.Truthy() {
		return false
	}
	if v := s.viewOf(target); v != nil && v.kind == driver.KindNative && v.nativeFocuser() != nil && v.nativeFocusable() {
		if s.nativeHanding == v {
			return true
		}
		dir := s.tabDirection()
		if s.nativeFocus == v {
			if s.nativeHanded && dir != driver.NativeFocusProgrammatic {
				// Shift+Tab (or Tab) moved from a descendant back onto the
				// host element itself: step on past the component.
				s.focusBeside(v, dir == driver.NativeFocusBackward)
				s.tabbing = 0
				return true
			}
			s.nativeHanded = false
			s.tabbing = 0
			return true
		}
		s.nativeFocus, s.nativeHanded = v, false
		if !v.focused {
			v.focused = true
			s.send(v, driver.Event{Kind: driver.EventFocus})
		}
		s.tabbing = 0
		s.handNativeFocus(v, dir)
		return true
	}
	if v := s.nativeHost(target); v != nil {
		if s.nativeFocus == v {
			s.nativeHanded = true
			s.tabbing = 0
			return true
		}
		// Shift+Tab landing on an inner control, a click, or the component's
		// own code focused a descendant inside v.el: the element takes the
		// engine's focus; a Tab move also hands the direction to Focus.
		dir := s.tabDirection()
		s.nativeFocus, s.nativeHanded = v, true
		if !v.focused {
			v.focused = true
			s.send(v, driver.Event{Kind: driver.EventFocus})
		}
		s.tabbing = 0
		if dir != driver.NativeFocusProgrammatic {
			s.handNativeFocus(v, dir)
		}
		return true
	}
	return false
}

// handNativeFocus asks v's component to move focus into a control of its own,
// focusing v.el itself when Focus returns false.
func (s *surface) handNativeFocus(v *view, dir driver.NativeFocusDirection) {
	f := v.nativeFocuser()
	if s.closed || s.nativeFocus != v || s.view(v.id) != v || f == nil {
		return
	}
	was := s.nativeHanding
	s.nativeHanding = v
	moved := f.Focus(dir)
	s.nativeHanding = was
	if s.closed || s.nativeFocus != v || s.view(v.id) != v {
		return
	}
	if !moved {
		if !v.el.Equal(s.doc.Get("activeElement")) {
			s.nativeHanding = v
			s.focus(v.el)
			s.nativeHanding = was
		}
		if s.nativeFocus == v {
			s.nativeHanded = false
		}
		return
	}
	s.nativeHanded = s.nativeHost(s.doc.Get("activeElement")) == v
}

// nativeFocusOut handles focusout while a native component holds focus: focus
// moving within v.el keeps the engine's focus on v; leaving v.el blurs v and
// notifies the component.
func (s *surface) nativeFocusOut(target, rel js.Value) bool {
	v := s.nativeFocus
	if v == nil || !s.nativeContains(v, target) {
		return false
	}
	if s.nativeContains(v, rel) {
		return true
	}
	s.nativeFocusLeft()
	return true
}

// nativeFocusLeft blurs the component currently holding focus and reports
// EventBlur on its element.
func (s *surface) nativeFocusLeft() {
	v := s.nativeFocus
	if v == nil {
		return
	}
	s.nativeFocus, s.nativeHanded = nil, false
	if f := v.nativeFocuser(); f != nil {
		f.Blur()
	}
	if v.focused {
		v.focused = false
		s.send(v, driver.Event{Kind: driver.EventBlur})
	}
}

// blurNative clears DOM focus from v or any descendant inside it and runs Blur.
func (s *surface) blurNative(v *view) {
	if active := s.doc.Get("activeElement"); s.nativeContains(v, active) {
		active.Call("blur")
	}
	if s.nativeFocus == v {
		s.nativeFocusLeft()
	}
}

// nativeGone blurs v's component, which is being removed or closed, if it holds
// the focus.
func (s *surface) nativeGone(v *view) {
	if s.nativeFocus != v {
		return
	}
	s.nativeFocus, s.nativeHanded = nil, false
	if f := v.nativeFocuser(); f != nil {
		f.Blur()
	}
}

// focusContainer returns the DOM subtree confining Tab navigation around cur
// (the innermost enclosing FocusScope, the active modal, or the host), along
// with its owning view (if any) and whether an ancestor above it is disabled.
func (s *surface) focusContainer(cur *view) (root js.Value, rootView *view, ancestorDisabled bool) {
	modal := s.newestModal()
	if modal != nil && !inModalOrAbove(cur, modal) {
		return js.Undefined(), nil, false
	}
	var scope *view
	for el := cur.el; el.Truthy(); el = el.Get("parentElement") {
		if modal != nil && !el.Equal(modal.el) && el.Call("contains", modal.el).Bool() {
			break // around the modal, confining nothing
		}
		if el.Get("inert").Truthy() {
			return js.Undefined(), nil, false
		}
		if v := s.viewOf(el); v != nil {
			if v.viewStyle().Hidden {
				return js.Undefined(), nil, false
			}
			p := v.viewProps()
			if scope != nil && p.Disabled {
				ancestorDisabled = true
			}
			if scope == nil && p.FocusScope {
				scope = v
			}
		}
		if el.Equal(s.host) {
			break
		}
	}
	if scope != nil {
		return scope.el, scope, ancestorDisabled
	}
	if modal != nil && modal.el.Call("contains", cur.el).Bool() {
		return modal.el, modal, false
	}
	return s.host, nil, false
}

// tabStops collects the engine's Tab stops under root in DOM (tree) order,
// omitting hidden, inert, disabled and nested modal subtrees as well as
// internal DOM descendants of native components. When include is non-nil, its
// element is always included at its place in the order.
func (s *surface) tabStops(root js.Value, rootView *view, ancestorDisabled bool, include *view) []js.Value {
	var stops []js.Value
	var collect func(el js.Value, disabled bool)
	collect = func(el js.Value, disabled bool) {
		if !el.Truthy() || el.Get("inert").Truthy() {
			return
		}
		dis := disabled
		if v := s.viewOf(el); v != nil && v.el.Equal(el) {
			if v.viewStyle().Hidden || (v != rootView && v.kind == driver.KindModal) {
				return
			}
			p := v.viewProps()
			dis = dis || p.Disabled
			if v == include {
				stops = append(stops, v.el)
			} else if !dis {
				if v.kind == driver.KindInput {
					if v.inner.Truthy() && (v.input == nil || v.input.config == nil || !v.input.config.Disabled) {
						stops = append(stops, v.inner)
					}
				} else if !p.ElementsHidden && (p.FocusStop(v.events) || (v.events.Has(driver.EventAccessibilityAction) && v.hasKeyAction())) {
					stops = append(stops, v.el)
				}
			}
			if v.kind == driver.KindNative {
				return
			}
		} else if !dis && el.Get("tagName").String() == "SPAN" && el.Call("getAttribute", "role").String() == "link" && el.Call("getAttribute", "tabindex").String() == "0" {
			stops = append(stops, el)
		}
		for child := el.Get("firstElementChild"); child.Truthy(); child = child.Get("nextElementSibling") {
			collect(child, dis)
		}
	}
	collect(root, ancestorDisabled)
	return stops
}

// nativeHasTabStop reports whether root (a native view's element) contains
// another tabbable descendant after active, or before active when back is true.
func (s *surface) nativeHasTabStop(root, active js.Value, back bool) bool {
	var items []js.Value
	var walk func(el js.Value)
	walk = func(el js.Value) {
		if !el.Truthy() || el.Get("inert").Truthy() {
			return
		}
		if el.Equal(active) {
			items = append(items, el)
		} else if !el.Get("disabled").Truthy() && el.Get("tabIndex").Type() == js.TypeNumber && el.Get("tabIndex").Int() >= 0 && el.Call("getClientRects").Get("length").Int() > 0 {
			items = append(items, el)
		}
		for child := el.Get("firstElementChild"); child.Truthy(); child = child.Get("nextElementSibling") {
			walk(child)
		}
	}
	for child := root.Get("firstElementChild"); child.Truthy(); child = child.Get("nextElementSibling") {
		walk(child)
	}
	i := slices.IndexFunc(items, func(el js.Value) bool { return el.Equal(active) })
	if i < 0 {
		return false
	}
	if back {
		return i > 0
	}
	return i+1 < len(items)
}

// focusBeside moves keyboard focus to the engine's Tab stop after v, or before
// v when back is true (NativeContext.FocusNext and FocusPrevious). With no
// other stop in scope, focus leaves v.
func (s *surface) focusBeside(v *view, back bool) {
	if s.closed || v == nil || s.view(v.id) != v || !s.inPage(v) || s.isCovered(v.el) {
		return
	}
	root, rootView, ancestorDisabled := s.focusContainer(v)
	if !root.Truthy() {
		return
	}
	stops := s.tabStops(root, rootView, ancestorDisabled, v)
	i := slices.IndexFunc(stops, func(el js.Value) bool { return el.Equal(v.el) })
	if i < 0 || len(stops) < 2 {
		s.blurNative(v)
		return
	}
	next := (i + 1) % len(stops)
	if back {
		next = (i + len(stops) - 1) % len(stops)
	}
	s.pressing.moving = true
	s.focus(stops[next])
}

// setNativeFocusBeside wires NativeContext.FocusNext and FocusPrevious on the
// next event-loop turn so components may call them from any goroutine or callback.
func (s *surface) setNativeFocusBeside(c *driver.NativeContext, id driver.NodeID) {
	driver.SetNativeFocusBeside(c, func(backward bool) {
		if s.closed {
			return
		}
		var fn js.Func
		fn = js.FuncOf(func(js.Value, []js.Value) any {
			fn.Release()
			if s.closed {
				return nil
			}
			if v := s.view(id); v != nil && v.el.Truthy() {
				was := s.tabbing
				s.tabbing = 0
				s.focusBeside(v, backward)
				s.tabbing = was
			}
			return nil
		})
		js.Global().Call("setTimeout", fn, 0)
	})
}
