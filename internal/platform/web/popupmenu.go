//go:build js && wasm

package web

import (
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/menutext"
)

// popup is the context menu that shows (ItemPopupMenu), drawn over the page as alerts are, since browsers open no menu of a page's own.
type popup struct {
	id      uint32
	entries []driver.MenuEntry
	// layer covers the page and takes the presses outside the menu.
	layer js.Value
	// panels are the menu and the submenus open from it, each from a row of the one before.
	panels    []*popupPanel
	restore   js.Value // what had focus before
	listeners listeners
}

type popupPanel struct {
	el     js.Value
	rows   []popupRow
	active int // the highlighted row, or -1
}

type popupRow struct {
	el    js.Value
	entry driver.MenuEntry
}

// takes reports whether the row can be chosen or opens a submenu.
func (r *popupRow) takes() bool {
	return !r.entry.Separator && !r.entry.Disabled && (r.entry.ID != 0 || len(r.entry.Items) > 0)
}

// covered reports whether an alert or a context menu is over the app, taking its keys and presses.
func (s *surface) covered() bool { return len(s.alerts) > 0 || s.popup != nil }

// showPopup shows it's menu at its point, in place of the one before, whose closing the core already reported.
func (s *surface) showPopup(it *driver.MountItem) {
	restore := s.doc.Get("activeElement")
	if s.popup != nil {
		restore = s.popup.restore
		s.closePopup()
	}
	if len(popupEntries(it.Menu())) == 0 {
		s.engine.Dispatch(driver.Event{Kind: driver.EventMenuClosed, Count: it.Count})
		return
	}
	p := &popup{id: it.Count, entries: it.Menu(), restore: restore, layer: s.doc.Call("createElement", "div")}
	setStyle(p.layer, map[string]string{
		"position": "fixed", "inset": "0", "z-index": "2147483647", "font-family": fontFamily,
		"user-select": "none", "-webkit-user-select": "none", "touch-action": "none",
	})
	if s.rtl {
		p.layer.Call("setAttribute", "dir", "rtl")
	}
	s.doc.Get("body").Call("appendChild", p.layer)
	s.popup = p

	p.listeners.on(p.layer, "pointerdown", func(e js.Value) {
		if e.Get("target").Equal(p.layer) {
			s.dismissPopup(p, 0)
		}
	})
	// The rows keep the focus, which a press on a separator or a disabled one would take.
	p.listeners.on(p.layer, "mousedown", func(e js.Value) { e.Call("preventDefault") })
	p.listeners.on(p.layer, "contextmenu", func(e js.Value) { e.Call("preventDefault") })
	p.listeners.on(p.layer, "pointermove", func(e js.Value) {
		if depth, row := p.at(e.Get("target")); row >= 0 && (p.panels[depth].active != row || len(p.panels) > depth+2) {
			s.highlightPopup(p, depth, row)
			s.openSubmenu(p, depth)
		}
	})
	p.listeners.on(p.layer, "click", func(e js.Value) {
		if depth, row := p.at(e.Get("target")); row >= 0 {
			s.highlightPopup(p, depth, row)
			s.choosePopup(p, depth)
		}
	})
	p.listeners.on(p.layer, "keydown", func(e js.Value) { s.popupKey(p, e) })
	// As a native menu, it goes with the window's focus and size.
	p.listeners.on(js.Global(), "blur", func(e js.Value) {
		if e.Get("target").Equal(js.Global()) {
			s.dismissPopup(p, 0)
		}
	})
	p.listeners.on(js.Global(), "resize", func(js.Value) { s.dismissPopup(p, 0) })

	// pagePoint's way back.
	client := func(at driver.Point) (x, y float64) {
		return clientMatrix(s.host).Apply(float64(at.X)+s.host.Get("clientLeft").Float(), float64(at.Y)+s.host.Get("clientTop").Float())
	}
	left, bottom := client(it.Point)
	right, top := left, bottom
	if from := it.Frame; from.Size.Height > 0 {
		// Under or above the frame it opens from, from its leading edge, or against its trailing one where that leaves the window.
		right, top = client(driver.Point{X: from.Origin.X + from.Size.Width, Y: from.Origin.Y})
	}
	s.openPopupPanel(p, p.entries, right, left, bottom, top)
	p.panels[0].el.Call("focus", map[string]any{"preventScroll": true})
}

// openPopupPanel opens entries after p's panels: beside the span from before to after across the page, past its trailing edge or else its leading one, and down from top or else up from bottom.
func (s *surface) openPopupPanel(p *popup, entries []driver.MenuEntry, before, after, top, bottom float64) {
	pal := alertPalette(s.env.Dark)
	px := func(n float32) string { return alertPx(n, s.env.FontScale) }
	add := func(parent js.Value, text string, style map[string]string) js.Value {
		el := s.doc.Call("createElement", "div")
		setStyle(el, style)
		if text != "" {
			el.Set("textContent", text)
		}
		parent.Call("appendChild", el)
		return el
	}
	panel := &popupPanel{active: -1}
	panel.el = add(p.layer, "", map[string]string{
		"position": "absolute", "left": "0", "top": "0", "box-sizing": "border-box", "padding": "4px",
		"min-width": "120px", "max-width": "calc(100% - 8px)", "max-height": "calc(100% - 8px)", "overflow-y": "auto",
		"background": pal.panel, "color": pal.ink, "border": "1px solid " + pal.line, "border-radius": "8px",
		"box-shadow": "0 8px 24px rgba(0,0,0,0.25)", "font-size": px(13), "outline": "none",
	})
	panel.el.Call("setAttribute", "role", "menu")
	panel.el.Set("tabIndex", -1)
	entries = popupEntries(entries)
	checks := false
	for _, e := range entries {
		checks = checks || e.Checkable
	}
	for _, e := range entries {
		if e.Separator {
			el := add(panel.el, "", map[string]string{"height": "1px", "margin": "4px 8px", "background": pal.line})
			el.Call("setAttribute", "role", "separator")
			panel.rows = append(panel.rows, popupRow{el, e})
			continue
		}
		row := popupRow{entry: e}
		row.el = add(panel.el, "", map[string]string{
			"display": "flex", "align-items": "center", "gap": "8px", "padding": px(5) + " " + px(8),
			"border-radius": "5px", "white-space": "nowrap", "outline": "none",
		})
		role := "menuitem"
		if e.Checkable {
			role = "menuitemcheckbox"
			if e.Radio {
				role = "menuitemradio"
			}
			checked := "false"
			if e.Checked {
				checked = "true"
			}
			row.el.Call("setAttribute", "aria-checked", checked)
		}
		row.el.Call("setAttribute", "role", role)
		row.el.Set("tabIndex", -1)
		label := menutext.Label(s.language, &e, "")
		row.el.Call("setAttribute", "aria-label", label)
		if checks {
			mark := ""
			if e.Checked {
				mark = "✓"
			}
			add(row.el, mark, map[string]string{"width": "1em", "flex": "none"})
		}
		add(row.el, label, map[string]string{"flex": "1", "overflow": "hidden", "text-overflow": "ellipsis"})
		trail := ""
		if len(e.Items) > 0 {
			row.el.Call("setAttribute", "aria-haspopup", "menu")
			row.el.Call("setAttribute", "aria-expanded", "false")
			trail = "›"
			if s.rtl {
				trail = "‹"
			}
		}
		if trail != "" {
			add(row.el, trail, map[string]string{"color": pal.muted, "margin-inline-start": "16px"})
		}
		if !row.takes() {
			row.el.Call("setAttribute", "aria-disabled", "true")
			row.el.Get("style").Call("setProperty", "opacity", "0.45")
		}
		panel.rows = append(panel.rows, row)
	}
	p.panels = append(p.panels, panel)
	// From the layer's box, which is the window without its scroll bars.
	room, size := p.layer.Call("getBoundingClientRect"), panel.el.Call("getBoundingClientRect")
	w, h := size.Get("width").Float(), size.Get("height").Float()
	width := room.Get("width").Float()
	left := popupPlace(after, before, w, width)
	if s.rtl {
		// The same, measured from the right edge.
		left = width - w - popupPlace(width-before, width-after, w, width)
	}
	setStyle(panel.el, map[string]string{
		"left": alertPx(float32(left), 1), "top": alertPx(float32(popupPlace(top, bottom, h, room.Get("height").Float())), 1),
	})
}

// at returns the panel and the row el is in, or a row of -1.
func (p *popup) at(el js.Value) (depth, row int) {
	for depth, panel := range p.panels {
		for i := range panel.rows {
			if panel.rows[i].el.Call("contains", el).Bool() {
				return depth, i
			}
		}
	}
	return 0, -1
}

// highlightPopup puts the highlight and the focus on a row of the panel at depth, or on none for a row that takes no press, and closes the submenus open from others.
func (s *surface) highlightPopup(p *popup, depth, row int) {
	panel := p.panels[depth]
	if row >= 0 && !panel.rows[row].takes() {
		row = -1
	}
	if row != panel.active || row < 0 {
		s.closeSubmenus(p, depth)
	}
	if panel.active >= 0 {
		panel.rows[panel.active].el.Get("style").Call("removeProperty", "background")
	}
	panel.active = row
	focus := panel.el
	if row >= 0 {
		focus = panel.rows[row].el
		setStyle(focus, map[string]string{"background": popupHighlight(s.env.Dark)})
	}
	focus.Call("focus")
}

// closeSubmenus closes the submenus open from the panel at depth.
func (s *surface) closeSubmenus(p *popup, depth int) {
	for _, panel := range p.panels[depth+1:] {
		panel.el.Call("remove")
	}
	p.panels = p.panels[:depth+1]
	if panel := p.panels[depth]; panel.active >= 0 && len(panel.rows[panel.active].entry.Items) > 0 {
		panel.rows[panel.active].el.Call("setAttribute", "aria-expanded", "false")
	}
}

// openSubmenu opens the submenu of the highlighted row of the panel at depth beside it, and reports whether it has one.
func (s *surface) openSubmenu(p *popup, depth int) bool {
	panel := p.panels[depth]
	if panel.active < 0 || len(panel.rows[panel.active].entry.Items) == 0 {
		return false
	}
	if len(p.panels) > depth+1 {
		return true
	}
	row := &panel.rows[panel.active]
	r := row.el.Call("getBoundingClientRect")
	row.el.Call("setAttribute", "aria-expanded", "true")
	// Its first row lines up with this one, past the panel's border and padding.
	s.openPopupPanel(p, row.entry.Items, r.Get("left").Float(), r.Get("right").Float(), r.Get("top").Float()-5, r.Get("bottom").Float()+5)
	return true
}

// choosePopup chooses the highlighted row of the panel at depth, or opens its submenu.
func (s *surface) choosePopup(p *popup, depth int) {
	panel := p.panels[depth]
	if panel.active < 0 || s.openSubmenu(p, depth) {
		return
	}
	s.dismissPopup(p, panel.rows[panel.active].entry.ID)
}

// popupKey moves p's highlight with the arrows, Home, End and a row's first letter, chooses with Enter and Space, and closes a submenu with the arrow toward its parent, and one layer with Escape. The keys stay in the menu.
func (s *surface) popupKey(p *popup, e js.Value) {
	e.Call("stopPropagation")
	if composingKey(e) {
		return
	}
	depth := len(p.panels) - 1
	panel := p.panels[depth]
	// step highlights the next row from, stepping by, that takes a press and ok.
	step := func(from, by int, ok func(r *popupRow) bool) {
		n := len(panel.rows)
		for i := range n {
			if at := ((from+by*i)%n + n) % n; panel.rows[at].takes() && ok(&panel.rows[at]) {
				s.highlightPopup(p, depth, at)
				return
			}
		}
	}
	every := func(*popupRow) bool { return true }
	enter := func() {
		if s.openSubmenu(p, depth) {
			depth++
			panel = p.panels[depth]
			step(0, 1, every)
		}
	}
	key := e.Get("key").String()
	if s.rtl {
		switch key {
		case "ArrowLeft":
			key = "ArrowRight"
		case "ArrowRight":
			key = "ArrowLeft"
		}
	}
	switch key {
	case "ArrowDown":
		step(panel.active+1, 1, every)
	case "ArrowUp":
		step(max(panel.active, 0)-1, -1, every)
	case "Home":
		step(0, 1, every)
	case "End":
		step(-1, -1, every)
	case "ArrowRight":
		enter()
	case "ArrowLeft":
		if depth > 0 {
			parent := p.panels[depth-1]
			s.closeSubmenus(p, depth-1)
			parent.rows[parent.active].el.Call("focus")
		}
	case "Enter", " ":
		if e.Get("repeat").Bool() || panel.active < 0 {
			break
		}
		if len(panel.rows[panel.active].entry.Items) > 0 {
			enter()
		} else {
			s.choosePopup(p, depth)
		}
	case "Escape", "Tab":
		if !e.Get("repeat").Bool() {
			s.dismissPopup(p, 0)
		}
	default:
		if e.Get("ctrlKey").Bool() || e.Get("metaKey").Bool() || e.Get("altKey").Bool() {
			return // the browser's shortcut
		}
		if r := []rune(strings.ToLower(key)); len(r) == 1 {
			step(panel.active+1, 1, func(row *popupRow) bool {
				return menutext.Mnemonic(menutext.Label(s.language, &row.entry, "")) == r[0]
			})
		}
	}
	e.Call("preventDefault")
}

// dismissPopup closes p, gives the focus back and tells the engine, with the item chosen before it when id is not 0.
func (s *surface) dismissPopup(p *popup, id uint32) {
	if s.popup != p {
		return
	}
	s.closePopup()
	if r := p.restore; r.Truthy() && r.Get("isConnected").Bool() {
		r.Call("focus", map[string]any{"preventScroll": true})
	}
	if id != 0 {
		s.engine.Dispatch(driver.Event{Kind: driver.EventMenu, Count: id})
	}
	s.engine.Dispatch(driver.Event{Kind: driver.EventMenuClosed, Count: p.id})
}

// closePopup takes the menu away without telling the engine.
func (s *surface) closePopup() {
	p := s.popup
	if p == nil {
		return
	}
	s.popup = nil
	p.listeners.release()
	p.layer.Call("remove")
}
