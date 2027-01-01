//go:build js && wasm

package web

import (
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// A context menu follows its keys, keeps within the window, gives the focus back and closes with one press beside it. Run in a browser: nsgo test -target web.
func TestPopupMenuKeysPlaceAndFocus(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	e := engine.Start(alertTestPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	defer e.Close()
	host, button := doc.Call("createElement", "div"), doc.Call("createElement", "button")
	host.Call("appendChild", button)
	doc.Get("body").Call("appendChild", host)
	defer host.Call("remove")
	win := js.Global()
	for _, rtl := range []bool{false, true} {
		s := &surface{doc: doc, engine: e, host: host, rtl: rtl}
		button.Call("focus")
		open := func() *popup {
			it := driver.NewPopupMenuItem(1, driver.Bounds{Origin: driver.Point{X: 1e5, Y: 1e5}}, []driver.MenuEntry{
				{ID: 1, Label: "Open"}, {ID: 2, Label: "Paste", Disabled: true}, {Separator: true},
				{Label: "Share", Items: []driver.MenuEntry{{ID: 3, Label: "Mail"}, {ID: 4, Label: "Print", Checked: true, Checkable: true}}}})
			s.showPopup(&it)
			return s.popup
		}
		p := open()
		key := func(name string) {
			doc.Get("activeElement").Call("dispatchEvent", win.Get("KeyboardEvent").New("keydown", map[string]any{"key": name, "bubbles": true, "cancelable": true}))
		}
		focused := func(want string) {
			t.Helper()
			if got := doc.Get("activeElement").Call("getAttribute", "aria-label"); got.IsNull() || got.String() != want {
				t.Fatalf("rtl %v: the focus is on %v, want %q", rtl, got, want)
			}
		}
		inward, outward := "ArrowRight", "ArrowLeft"
		if rtl {
			inward, outward = outward, inward
		}
		key("ArrowDown")
		focused("Open")
		key("ArrowDown")
		focused("Share") // past the disabled row and the separator
		key("ArrowDown")
		focused("Open")
		key("ArrowUp")
		focused("Share")
		key(inward)
		focused("Mail")
		key("p")
		focused("Print")
		for i, panel := range p.panels {
			r := panel.el.Call("getBoundingClientRect")
			if r.Get("left").Float() < 0 || r.Get("top").Float() < 0 || r.Get("right").Float() > win.Get("innerWidth").Float() || r.Get("bottom").Float() > win.Get("innerHeight").Float() {
				t.Errorf("rtl %v: panel %d leaves the window", rtl, i)
			}
		}
		if got := p.panels[1].rows[1].el.Call("getAttribute", "aria-checked").String(); got != "true" {
			t.Errorf("aria-checked = %q", got)
		}
		key(outward)
		focused("Share")
		if len(p.panels) != 1 {
			t.Fatalf("rtl %v: %d panels after closing the submenu", rtl, len(p.panels))
		}
		key("Escape")
		if s.popup != nil || !doc.Get("activeElement").Equal(button) {
			t.Fatalf("rtl %v: Escape left the menu %v or the focus away", rtl, s.popup != nil)
		}
		p = open()
		p.layer.Call("dispatchEvent", win.Get("PointerEvent").New("pointerdown", map[string]any{"bubbles": true}))
		if s.popup != nil || p.layer.Get("isConnected").Bool() {
			t.Fatalf("rtl %v: a press beside the menu left it", rtl)
		}
	}
	if menus := doc.Call("querySelectorAll", "[role=menu]").Length(); menus != 0 {
		t.Fatalf("%d menus left", menus)
	}
}
