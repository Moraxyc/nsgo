//go:build js && wasm

package web

import (
	"cmp"
	"fmt"
	"slices"
	"syscall/js"
	"time"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// alert is an open alert: a dialog over the whole page, answered once.
type alert struct {
	id     uint32
	cancel int // the action Escape chooses, or -1
	// cancelable: Escape and a press outside close it without an action.
	cancelable bool
	// streak marks the presses it opened on, whose next one does not close it.
	streak  uint64
	layer   js.Value
	buttons []js.Value
	// input is its text field, undefined without one.
	input     js.Value
	order     []int    // the action of each button
	restore   js.Value // what had focus before
	listeners listeners
}

// showAlert draws c over the page and its app, which keep running.
func (s *surface) showAlert(c *driver.AlertConfig) {
	pal := alertPalette(s.env.Dark)
	ink, panel, line, muted, danger := pal.ink, pal.panel, pal.line, pal.muted, pal.danger
	add := func(tag string, parent js.Value, style map[string]string) js.Value {
		el := s.doc.Call("createElement", tag)
		setStyle(el, style)
		parent.Call("appendChild", el)
		return el
	}
	a := &alert{id: c.ID, cancel: -1, cancelable: c.Cancelable, streak: s.streak.Open(time.Now(), 0), restore: s.doc.Get("activeElement")}
	// An action sheet rises from the bottom with its actions stacked.
	align, direction, justify := "center", "row", "flex-end"
	if c.Sheet {
		align, direction, justify = "flex-end", "column", "stretch"
	}
	a.layer = add("div", s.doc.Get("body"), map[string]string{
		"position": "fixed", "inset": "0", "z-index": "2147483647", "box-sizing": "border-box",
		"display": "flex", "align-items": align, "justify-content": "center", "padding": "24px",
		"background": "rgba(0,0,0,0.35)", "font-family": fontFamily, "color": ink,
	})
	box := add("div", a.layer, map[string]string{
		"box-sizing": "border-box", "width": "100%", "max-width": "340px", "padding": "20px",
		"display": "flex", "flex-direction": "column", "gap": "8px",
		"background": panel, "border-radius": "14px", "box-shadow": "0 12px 40px rgba(0,0,0,0.3)",
	})
	if s.rtl {
		a.layer.Call("setAttribute", "dir", "rtl")
	}
	box.Call("setAttribute", "role", "alertdialog")
	box.Call("setAttribute", "aria-modal", "true")
	text := func(id, content string, style map[string]string) {
		if content == "" {
			return
		}
		el := add("div", box, style)
		el.Set("id", fmt.Sprintf("nsgo-alert-%d-%s", c.ID, id))
		el.Set("textContent", content)
		attr := map[string]string{"title": "aria-labelledby", "message": "aria-describedby"}[id]
		box.Call("setAttribute", attr, el.Get("id"))
	}
	// The text, and the room around the fields' and buttons', follow the
	// app's text size.
	px := func(n float32) string { return alertPx(n, c.FontScale) }
	text("title", c.Title, map[string]string{"font-size": px(17), "font-weight": "600"})
	text("message", c.Message, map[string]string{
		"font-size": px(14), "line-height": "1.4", "color": muted, "white-space": "pre-wrap",
	})
	if in := c.Input; in != nil && !c.Sheet {
		a.input = add("input", box, map[string]string{
			"font": "inherit", "font-size": px(14), "padding": px(6) + " " + px(8), "margin-top": "4px", "border-radius": "6px",
			"border": "1px solid " + line, "background": panel, "color": ink, "box-sizing": "border-box", "width": "100%",
		})
		kind := "text"
		if in.Secure {
			kind = "password"
		}
		a.input.Set("type", kind)
		a.input.Set("value", in.Value)
		a.input.Set("placeholder", in.Placeholder)
		a.input.Call("setAttribute", "aria-label", cmp.Or(in.Placeholder, c.Title))
	}
	row := add("div", box, map[string]string{
		"display": "flex", "flex-direction": direction, "flex-wrap": "wrap", "justify-content": justify,
		"gap": "8px", "margin-top": "12px",
	})
	// An alert without buttons still needs a way out: a dismissal.
	actions, dismiss := c.Actions, len(c.Actions) == 0
	if dismiss {
		actions = []driver.AlertAction{{Label: locales.In(s.language).Ok()}}
		a.cancelable = true
	}
	// order[i] is the action of button i: an action sheet's cancel
	// action goes last.
	order := make([]int, 0, len(actions))
	for i, act := range actions {
		if !c.Sheet || act.Role != driver.AlertCancel {
			order = append(order, i)
		}
	}
	for i, act := range actions {
		if c.Sheet && act.Role == driver.AlertCancel {
			order = append(order, i)
		}
	}
	a.order = order
	focus := -1
	for at, i := range order {
		act := actions[i]
		b := add("button", row, map[string]string{
			"font": "inherit", "font-size": px(14), "padding": px(8) + " " + px(16), "border-radius": "8px",
			"border": "1px solid " + line, "background": panel, "color": ink,
		})
		b.Set("type", "button")
		b.Set("textContent", act.Label)
		switch act.Role {
		case driver.AlertDefault:
			b.Get("style").Call("setProperty", "font-weight", "600")
			if focus < 0 {
				focus = at
			}
		case driver.AlertCancel:
			if a.cancel < 0 {
				a.cancel = i
				if focus < 0 {
					focus = -2 - at
				}
			}
		case driver.AlertDestructive:
			b.Get("style").Call("setProperty", "color", danger)
		}
		index := i
		if dismiss {
			index = -1
		}
		a.listeners.on(b, "click", func(js.Value) { s.answer(a, index) })
		a.buttons = append(a.buttons, b)
	}
	if focus < 0 {
		// The cancel button, else the first.
		focus = max(-2-focus, 0)
	}
	if a.input.Truthy() {
		s.alertField(a, c, actions)
	}
	// Presses stay in the alert, and so does focus, which Tab cycles
	// through its buttons.
	a.listeners.on(a.layer, "mousedown", func(e js.Value) {
		if tag := e.Get("target").Get("tagName").String(); tag != "BUTTON" && tag != "INPUT" {
			e.Call("preventDefault")
		}
	})
	a.listeners.on(a.layer, "click", func(e js.Value) {
		// A click with no detail is no pointer's.
		if e.Get("target").Equal(a.layer) && a.cancelable && (e.Get("detail").Int() == 0 || !s.streak.Carried(a.streak)) {
			s.answer(a, a.cancel)
		}
	})
	a.listeners.on(a.layer, "keydown", func(e js.Value) {
		if e.Get("key").String() != "Tab" {
			return
		}
		e.Call("preventDefault")
		step := 1
		if e.Get("shiftKey").Bool() {
			step = -1
		}
		// A disabled button takes no focus, as a required field's actions while it is empty.
		var stops []js.Value
		if a.input.Truthy() {
			stops = append(stops, a.input)
		}
		for _, b := range a.buttons {
			if !b.Get("disabled").Bool() {
				stops = append(stops, b)
			}
		}
		i := slices.IndexFunc(stops, func(b js.Value) bool { return b.Equal(s.doc.Get("activeElement")) })
		n := len(stops)
		stops[((i+step)%n+n)%n].Call("focus")
	})
	s.alerts = append(s.alerts, a)
	if a.input.Truthy() {
		a.input.Call("focus")
		if c.Input.SelectAll {
			a.input.Call("select")
		} else {
			// The caret after the text, counted in UTF-16 units as the DOM counts them: a JavaScript string has no properties to Get from Go.
			n := len(utf16.Encode([]rune(a.input.Get("value").String())))
			a.input.Call("setSelectionRange", n, n)
		}
	} else {
		a.buttons[focus].Call("focus")
	}
	if !s.motionReduced() {
		animate(a.layer, map[string]any{"opacity": 0}, 150, "ease-out")
	}
}

// answer closes a with the action at index, or -1, and tells the engine.
func (s *surface) answer(a *alert, index int) {
	i := slices.Index(s.alerts, a)
	if i < 0 {
		return
	}
	s.alerts = slices.Delete(s.alerts, i, i+1)
	a.listeners.release()
	a.layer.Call("remove")
	if r := a.restore; r.Truthy() && r.Get("isConnected").Bool() {
		r.Call("focus", map[string]any{"preventScroll": true})
	}
	text := ""
	if a.input.Truthy() {
		text = a.input.Get("value").String()
	}
	s.engine.Dispatch(driver.Event{Kind: driver.EventAlert, Count: a.id, Index: index, Text: text, Finished: a.input.Truthy()})
}

// alertField has Return in a's field choose its last default action, and
// a required field keep every action but the cancel ones disabled while
// it is empty.
func (s *surface) alertField(a *alert, c *driver.AlertConfig, actions []driver.AlertAction) {
	enter := -1
	for at, i := range a.order {
		if actions[i].Role == driver.AlertDefault {
			enter = at
		}
	}
	enable := func() {
		if !c.Input.Required {
			return
		}
		empty := a.input.Get("value").String() == ""
		for at, i := range a.order {
			if actions[i].Role != driver.AlertCancel {
				a.buttons[at].Set("disabled", empty)
			}
		}
	}
	enable()
	a.listeners.on(a.input, "input", func(js.Value) { enable() })
	a.listeners.on(a.input, "keydown", func(e js.Value) {
		if e.Get("key").String() != "Enter" || composingKey(e) || enter < 0 || a.buttons[enter].Get("disabled").Bool() {
			return
		}
		e.Call("preventDefault")
		a.buttons[enter].Call("click")
	})
}

func (s *surface) closeAlerts() {
	for _, a := range s.alerts {
		a.listeners.release()
		if a.layer.Truthy() {
			a.layer.Call("remove")
		}
	}
	s.alerts = nil
}
