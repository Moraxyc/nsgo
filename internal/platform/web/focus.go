//go:build js && wasm

package web

import (
	"slices"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/viewtree"
)

// Keyboard focus for pressable views, as NSH's web runtime keeps it:
// they and Focusable views are Tab stops unless disabled, hidden or
// NoFocus, their focus state follows the keyboard focus, and a click never
// moves the focus; whether the focus shows is the core's, by the input
// modality the surface reports (Engine.InputModality). The views under the
// newest modal are inert, and the focus one took comes back when it
// closes.

// covers are the modals and what they cover.
type covers struct {
	modals []*view    // those mounted, shown or not
	inert  []js.Value // what the newest shown made inert
	focus  []covered  // what had the focus as a modal covered it, oldest first
	// stale is set as views come, go, move or hide, which may change the newest modal shown or what is under it.
	stale bool
}

// covered is an element that had the focus and its view, nil for one inside a view's own content, such as a page.
type covered struct {
	view *view
	el   js.Value
}

func (s *surface) listenFocus(ls *listeners) {
	ls.add(s.doc, "keydown", true, s.noteTab)
	ls.on(s.host, "focusin", func(e js.Value) {
		s.keyMatcher.Reset()
		target := e.Get("target")
		if s.nativeFocusIn(target) {
			return
		}
		s.tabbing = 0
		if v := s.viewOf(target); v != nil && v.kind != driver.KindInput {
			v.focused = true
			s.send(v, driver.Event{Kind: driver.EventFocus})
		}
	})
	ls.on(s.host, "focusout", func(e js.Value) {
		s.keyMatcher.Reset()
		target := e.Get("target")
		if s.nativeFocusOut(target, e.Get("relatedTarget")) {
			return
		}
		if v := s.viewOf(target); v != nil && v.focused {
			v.focused = false
			s.send(v, driver.Event{Kind: driver.EventBlur})
		}
	})
	// A click presses without focusing, as in native apps.
	ls.on(s.host, "mousedown", func(e js.Value) {
		s.tabbing = 0
		target := e.Get("target")
		if s.documentLink(target) != nil && browserLinkClick(e) {
			return
		}
		if s.nativeHost(target) != nil {
			return
		}
		v := s.target(target)
		if v != nil && v.kind != driver.KindInput && v.pressable() || s.pressedThrough(v) {
			if s.selectsIn(v, target) {
				s.unfocusable(v)
				return
			}
			e.Call("preventDefault")
			s.keepKeyboard()
			// Canceling the press also keeps the browser from moving keyboard focus into an embedded page, so its keys would keep going to the page around it.
			if !s.doc.Call("hasFocus").Bool() {
				js.Global().Call("focus")
			}
		}
	})
	ls.on(s.host, "keydown", s.tabFocusScope)
	s.listenRefocus(ls)
}

// keepKeyboard keeps the click of the mousedown being handled from showing the soft keyboard the user put away: Chrome for Android shows it after any tap that leaves an editable element focused, wherever the tap was. It stays up when it is up.
func (s *surface) keepKeyboard() {
	const policy = "virtualkeyboardpolicy"
	el := s.doc.Get("activeElement")
	if !el.Truthy() || !el.Call("matches", "input, textarea, [contenteditable]").Bool() {
		return
	}
	old := el.Call("getAttribute", policy)
	if !old.IsNull() && old.String() == "manual" {
		return
	}
	el.Call("setAttribute", policy, "manual")
	var restore js.Func
	restore = js.FuncOf(func(js.Value, []js.Value) any {
		restore.Release()
		if old.IsNull() {
			el.Call("removeAttribute", policy)
		} else {
			el.Call("setAttribute", policy, old)
		}
		return nil
	})
	js.Global().Call("setTimeout", restore, 0)
}

// selectsIn reports whether el is a text with SelectableOn inside the pressable view v, which a drag from there selects, as on the desktops, while a click presses v.
func (s *surface) selectsIn(v *view, el js.Value) bool {
	if v == nil || v.kind == driver.KindInput || v.kind == driver.KindText || v.touchResponder || v.hasGestures() {
		return false
	}
	for ; el.Truthy() && !el.Equal(v.el); el = el.Get("parentElement") {
		if t := s.viewOf(el); t != nil && t.kind == driver.KindText {
			return t.selectable == driver.SelectableOn
		}
	}
	return false
}

// unfocusable keeps v from taking the focus from the mousedown being handled, whose default starts a text selection too.
func (s *surface) unfocusable(v *view) {
	if v.el.Equal(s.doc.Get("activeElement")) {
		return
	}
	v.el.Call("removeAttribute", "tabindex")
	var restore js.Func
	restore = js.FuncOf(func(js.Value, []js.Value) any {
		restore.Release()
		if s.view(v.id) == v {
			v.setTabIndex()
		}
		return nil
	})
	js.Global().Call("setTimeout", restore, 0)
}

// refocus is, in a page inside another, the element that has the focus or is to have it. A page that gives an iframe the keyboard leaves it with the focus on none of its elements, and browsers may keep the iframe from focusing one until then, or until the user acts in it.
type refocus struct {
	embedded bool
	el       js.Value
	// lost is set as el loses the focus, until the page around this one turns out to have taken it.
	lost bool
}

func (s *surface) listenRefocus(ls *listeners) {
	g, r := js.Global(), &s.refocus
	if parent := g.Get("parent"); !parent.Truthy() || parent.Equal(g) {
		return
	}
	r.embedded = true
	ls.on(s.host, "focusin", func(e js.Value) { r.el, r.lost = e.Get("target"), false })
	ls.on(s.host, "focusout", func(js.Value) {
		r.lost = true
		s.settleFocus()
	})
	ls.on(g, "blur", func(js.Value) { r.lost = false })
	// Captured, as Firefox tells only the document when it gets the focus back.
	ls.add(g, "focus", true, func(js.Value) { s.settleFocus() })
	// Captured, so the element hears the key: WebKit lets the page focus nothing before the first.
	ls.add(s.doc, "keydown", true, func(js.Value) { s.takeFocus() })
}

// settleFocus forgets an element that lost the focus on purpose and gives another its focus back, in a task of its own: the browser sends the events of a click, a Tab or HTMLIFrameElement.focus together, and focuses what was clicked or tabbed to last.
func (s *surface) settleFocus() {
	var settle js.Func
	settle = js.FuncOf(func(js.Value, []js.Value) any {
		settle.Release()
		if r := &s.refocus; r.lost || !s.unfocused() && !r.el.Equal(s.doc.Get("activeElement")) {
			r.el, r.lost = js.Undefined(), false
		}
		s.takeFocus()
		return nil
	})
	js.Global().Call("setTimeout", settle, 0)
}

// takeFocus gives the element that is to have the focus it, if the page has it and no element does.
func (s *surface) takeFocus() {
	if r := &s.refocus; r.el.Truthy() && !r.lost && s.unfocused() && s.doc.Call("hasFocus").Bool() {
		r.el.Call("focus", map[string]any{"preventScroll": true})
	}
}

// unfocused reports whether no element has the focus.
func (s *surface) unfocused() bool {
	active := s.doc.Get("activeElement")
	return !active.Truthy() || active.Equal(s.doc.Get("body"))
}

// focus focuses el for the app, or once the browser lets the page.
func (s *surface) focus(el js.Value) {
	embedded := s.refocus.embedded
	if !embedded || !s.focusRefused() {
		el.Call("focus")
	}
	if embedded && s.unfocused() {
		s.refocus.el, s.refocus.lost = el, false
	}
}

// focusRefused reports whether a permissions policy keeps the page from taking the focus, which the browser would log as an error.
func (s *surface) focusRefused() bool {
	const feature = "focus-without-user-activation"
	policy := s.doc.Get("featurePolicy")
	return policy.Truthy() && policy.Call("features").Call("includes", feature).Bool() && !policy.Call("allowsFeature", feature).Bool() &&
		!s.doc.Call("hasFocus").Bool() && !js.Global().Get("navigator").Get("userActivation").Get("isActive").Bool()
}

// tabFocusScope confines Tab and Shift+Tab to the innermost enclosing
// FocusScope view when focus is inside one (in the topmost modal or above it, if one shows),
// leaving Tab outside every FocusScope to the browser.
func (s *surface) tabFocusScope(e js.Value) {
	if e.Get("key").String() != "Tab" || e.Get("defaultPrevented").Bool() || composingKey(e) ||
		e.Get("ctrlKey").Bool() || e.Get("altKey").Bool() || e.Get("metaKey").Bool() || s.covered() {
		return
	}
	active := s.doc.Get("activeElement")
	if !active.Truthy() {
		return
	}
	cur := s.fieldOf(active)
	if cur == nil {
		cur = s.viewOf(active)
	}
	if cur == nil {
		cur = s.nativeHost(active)
	}
	if cur == nil {
		return
	}
	root, scope, ancestorDisabled := s.focusContainer(cur)
	if scope == nil || !scope.viewProps().FocusScope {
		return
	}
	back := e.Get("shiftKey").Bool()
	if cur.kind == driver.KindNative && !active.Equal(cur.el) && s.nativeHasTabStop(cur.el, active, back) {
		return
	}
	stops := s.tabStops(root, scope, ancestorDisabled, nil)
	e.Call("preventDefault")
	if len(stops) == 0 {
		return
	}
	next := 0
	if back {
		next = len(stops) - 1
	}
	needle := active
	if cur.kind == driver.KindNative {
		needle = cur.el
	}
	if i := slices.IndexFunc(stops, func(el js.Value) bool { return el.Equal(needle) }); i >= 0 {
		if back {
			next = (i + len(stops) - 1) % len(stops)
		} else {
			next = (i + 1) % len(stops)
		}
	}
	s.focus(stops[next])
}

// inPage reports whether v is mounted under the root and neither it nor a view around it is hidden.
func (s *surface) inPage(v *view) bool {
	for ; v != nil; v = v.parent {
		if s.view(v.id) != v || v.viewStyle().Hidden {
			return false
		}
		if v == s.root {
			return true
		}
	}
	return false
}

func viewParent(v *view) *view     { return v.parent }
func viewChildren(v *view) []*view { return v.children }

// inModalOrAbove reports whether v is modal itself, inside modal, or visually above modal in stacking order.
func inModalOrAbove(v, modal *view) bool {
	for p := v; p != nil; p = p.parent {
		if p == modal {
			return true
		}
	}
	return viewtree.Above(v, modal, viewParent, viewChildren)
}

// newestModal is the topmost shown modal in stacking order, which every backend confines the focus to, or nil.
func (s *surface) newestModal() *view {
	var newest *view
	for _, v := range s.covers.modals {
		if s.inPage(v) && (newest == nil || inModalOrAbove(v, newest)) {
			newest = v
		}
	}
	return newest
}

// coverViews makes what is under the newest modal shown inert and nothing else (aria-modal would hide what shows above it from screen readers too), and takes the focus off an element that is, remembering it. A batch runs it before its focus commands, so a modal that focuses its own stop as it comes still gives the focus back to what it covered, and once it is in.
func (s *surface) coverViews() {
	c := &s.covers
	if !c.stale {
		return
	}
	c.stale = false
	modal := s.newestModal()
	if modal == nil && len(c.inert) == 0 {
		return
	}
	was := c.inert
	c.inert = nil
	has := func(els []js.Value, el js.Value) bool {
		return slices.ContainsFunc(els, func(e js.Value) bool { return e.Equal(el) })
	}
	if modal != nil {
		viewtree.Covered(modal, viewParent, viewChildren, func(v *view) {
			sib := v.outer()
			if !sib.Truthy() {
				return
			}
			if has(was, sib) {
				c.inert = append(c.inert, sib)
			} else if !sib.Get("inert").Bool() {
				sib.Set("inert", true)
				c.inert = append(c.inert, sib)
			}
		})
	}
	for _, el := range was {
		if !has(c.inert, el) {
			el.Set("inert", false)
		}
	}
	if active := s.doc.Get("activeElement"); s.isCovered(active) {
		v := s.viewOf(active)
		if v == nil {
			v = s.fieldOf(active)
		}
		if v == nil {
			v = s.nativeHost(active)
		}
		c.focus = append(c.focus, covered{view: v, el: active})
		active.Call("blur")
	}
}

// isCovered reports whether el is under the newest modal.
func (s *surface) isCovered(el js.Value) bool {
	return el.Truthy() && slices.ContainsFunc(s.covers.inert, func(under js.Value) bool { return under.Call("contains", el).Bool() })
}

// uncoverFocus runs once a batch is in: covered elements that went, hid or were disabled are forgotten, and those a closed modal uncovered get the focus back if it fell to the page, the newest first, so modals closing one after another each give back what they covered.
func (s *surface) uncoverFocus() {
	c := &s.covers
	if !c.stale {
		return
	}
	s.coverViews()
	fell := func() bool {
		active := s.doc.Get("activeElement")
		return !active.Truthy() || active.Equal(s.doc.Get("body")) || s.parked.Call("contains", active).Bool()
	}
	c.focus = slices.DeleteFunc(c.focus, func(f covered) bool {
		return !f.el.Get("isConnected").Bool() || s.parked.Call("contains", f.el).Bool() || f.view != nil && (!s.inPage(f.view) || f.view.disabled || f.view.inDisabledView())
	})
	for n := len(c.focus); n > 0 && !s.isCovered(c.focus[n-1].el); n-- {
		el := c.focus[n-1].el
		c.focus = c.focus[:n-1]
		if fell() {
			s.pressing.moving = true
			el.Call("focus", map[string]any{"preventScroll": true})
		}
	}
}
