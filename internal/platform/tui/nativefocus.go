package tui

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Keyboard focus for native components (driver.NativeFocuser) on the
// terminal backend. A Focusable component's view is a Tab stop like any
// focusable view; when focus lands on it, its component's Focus runs with
// the direction (forward for Tab, backward for Shift+Tab, programmatic for
// Ref.Focus, modal restore, FocusNext or FocusPrevious), and Blur runs
// when focus leaves it or the view goes. NativeContext.FocusNext and
// FocusPrevious move focus to the adjacent stop in the active modal or
// FocusScope, or blur the component when no other stop is in scope.

// nativeFocuser returns the component of v when it takes the keyboard focus.
func (v *view) nativeFocuser() driver.NativeFocuser {
	if v == nil || v.kind != driver.KindNative || v.native == nil || v.native.comp == nil || v.native.closed {
		return nil
	}
	f, _ := v.native.comp.(driver.NativeFocuser)
	return f
}

// focusNative notifies v's component that keyboard focus landed on v from dir.
func (t *tree) focusNative(v *view, dir driver.NativeFocusDirection) {
	f := v.nativeFocuser()
	if f == nil {
		return
	}
	t.nativeFocus = v
	f.Focus(dir)
}

// blurNative notifies v's component that keyboard focus left v.
func (t *tree) blurNative(v *view) {
	if t.nativeFocus != v {
		return
	}
	t.nativeFocus = nil
	if f := v.nativeFocuser(); f != nil {
		f.Blur()
	}
}

// nativeGone blurs v's component, which is closing, if it still holds focus.
func (t *tree) nativeGone(v *view) {
	if t.nativeFocus != v {
		return
	}
	t.nativeFocus = nil
	if f := v.nativeFocuser(); f != nil {
		f.Blur()
	}
}

// focusBeside moves the keyboard focus to the stop after v, or with back
// before it, within the active modal or enclosing FocusScope
// (NativeContext.FocusNext and FocusPrevious). With no other stop in
// scope, focus leaves v.
func (t *tree) focusBeside(v *view, back bool) {
	if v == nil || t.views[v.id] != v || !t.attached(v) || !enabled(v) {
		return
	}
	modalHost, scope := t.tabScope(v)
	if modalHost == nil || !within(v, modalHost) {
		return
	}
	var stops []*view
	var visit func(*view)
	visit = func(n *view) {
		if !visible(n) || (n != scope && n.kind == driver.KindModal) {
			return
		}
		if n == v || focusable(n) {
			stops = append(stops, n)
		}
		for _, c := range t.treeChildren(n) {
			visit(c)
		}
	}
	visit(scope)
	i := slices.Index(stops, v)
	if i < 0 || len(stops) < 2 {
		if t.focus == v {
			t.setFocus(nil)
		}
		return
	}
	next := (i + 1) % len(stops)
	if back {
		next = (i + len(stops) - 1) % len(stops)
	}
	t.setFocusDir(stops[next], driver.NativeFocusProgrammatic)
}
