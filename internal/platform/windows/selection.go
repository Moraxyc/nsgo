//go:build windows

package windows

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/textselect"
)

// A selection area (a view with SelectionArea, or a selectable text
// outside one) selects with the mouse as on macOS: drag, double click a
// word, triple click a whole text, Shift-click to extend. While it holds
// a selection, Ctrl+C copies it, Ctrl+A selects the area and Escape
// clears it; a press anywhere else clears it, so the window shows one.
// The model is driven in surface points.

// areaAt returns the selection area a press at p goes to, unless a field,
// a page or a pan inside it keeps the press, and whether the press is on a
// press target, which it goes on to too: as on macOS, a text's link or a
// pressable view inside the area, or around a selectable text on its own,
// still presses on a click, and a drag from it selects.
func (w *window) areaAt(p driver.Point) (area *view, onPress bool) {
	root := w.view(w.root)
	if root == nil {
		return nil, false
	}
	var under []*view
	for v := pick(root, p); v != nil; v = v.parent {
		under = append(under, v)
	}
	area, ok := textselect.AreaAt(under, func(v *view) textselect.Taker {
		switch {
		case v.linkText():
			if v.props.Selectable == driver.SelectableOn {
				return textselect.SelectableText
			}
			return textselect.Passes
		case v.keepsPress():
			return textselect.Keeps
		case v.props.SelectionArea:
			return textselect.Area
		case v.kind == driver.KindText && v.props.Selectable == driver.SelectableOn:
			return textselect.SelectableText
		}
		return textselect.Passes
	})
	if !ok {
		return nil, false
	}
	for _, v := range under {
		if v.pressesAt(p) {
			return area, true
		}
		if v == area && v.props.SelectionArea {
			break
		}
	}
	return area, false
}

// presses reports whether v takes presses, as a button or a row does.
func (v *view) presses() bool {
	return v.events.Has(driver.EventPress) || v.events.Has(driver.EventLongPress) ||
		v.events.Has(driver.EventPressDown) || v.events.Has(driver.EventPressUp)
}

// pressesAt reports whether a press at p, in surface points, goes to v: a
// link of its text, or v itself when it takes presses, unless it is a text
// with links pressed outside them.
func (v *view) pressesAt(p driver.Point) bool {
	if v.linkText() {
		return v.linkAt(p)
	}
	return v.presses()
}

// linkText reports whether v is a text whose presses are its links', with
// no gesture of its own that keeps a press from selecting.
func (v *view) linkText() bool {
	return v.kind == driver.KindText && textselect.LinkText(v.spans) &&
		!v.props.TouchResponder && !v.events.Has(driver.EventPan) && !v.dragsFiles()
}

// keepsPress reports whether v takes a press itself, so that it never
// selects: a field, a page, a pan, a file drag, or a touch responder. A
// pressable view passes (areaAt).
func (v *view) keepsPress() bool {
	return v.kind == driver.KindInput || v.kind == driver.KindWeb || v.kind == driver.KindNative ||
		v.props.TouchResponder || v.events.Has(driver.EventPan) ||
		v.dragsFiles()
}

// linkAt reports whether p, in surface points, lands on a link span of v.
func (v *view) linkAt(p driver.Point) bool {
	if !v.linkText() {
		return false
	}
	l, ok := textOf(v)
	if !ok {
		return false
	}
	local := v.surfacePoint(p)
	return driver.PressesAt(v.spans, l.indexAt(float32(local.X-v.content.Origin.X), float32(local.Y-v.content.Origin.Y)))
}

// selects reports whether text v shows the I-beam, as on macOS: it is in
// an area, or selectable on its own, with no pressable or pan ancestor
// between. A drag from under a pressable ancestor still selects (areaAt).
func (v *view) selects() bool {
	if v.kind != driver.KindText || v.props.Selectable == driver.SelectableOff ||
		v.props.TouchResponder || v.events.Has(driver.EventPan) || v.dragsFiles() {
		return false
	}
	for n := v.parent; n != nil; n = n.parent {
		if n.keepsPress() || n.presses() {
			return false
		}
		if n.props.SelectionArea {
			return true
		}
	}
	return v.props.Selectable == driver.SelectableOn
}

// listSelection finds the area's texts again, in document order, with
// their content boxes in the surface.
func (w *window) listSelection() {
	sl := w.textSelection
	sl.Texts = sl.Texts[:0]
	var walk func(v *view)
	walk = func(v *view) {
		if v.style.Hidden {
			return
		}
		if v.kind == driver.KindText {
			if l, ok := v.text.(driver.TextHitTester); ok && v.props.Selectable != driver.SelectableOff {
				b, _ := w.surfaceBounds(v)
				box := v.content
				box.Origin.X += b.Origin.X
				box.Origin.Y += b.Origin.Y
				sl.Texts = append(sl.Texts, textselect.Text{ID: v.id, Content: v.plain, Spans: v.spans, Box: box, Layout: l})
			}
			return
		}
		for _, c := range v.children {
			walk(c)
		}
	}
	if area := w.view(sl.Area); area != nil {
		walk(area)
	}
}

// showSelection has each text draw its part of the selection.
func (w *window) showSelection() {
	ranges := map[driver.NodeID]driver.SelectionRange{}
	if w.textSelection != nil {
		ranges = w.textSelection.Ranges()
		if w.focus != nil && w.textSelection.Dragging && len(ranges) != 0 {
			w.setFocus(nil)
		}
		w.tellSelection(w.textSelection, false)
	}
	for _, v := range w.selected {
		if _, ok := ranges[v.id]; !ok && !v.deleted && v.selEnd > v.selStart {
			v.selStart, v.selEnd = 0, 0
			w.redrawView(v)
		}
	}
	w.selected = w.selected[:0]
	for id, r := range ranges {
		if v := w.view(id); v != nil {
			if v.selStart != r.Start || v.selEnd != r.End {
				v.selStart, v.selEnd = r.Start, r.End
				w.redrawView(v)
			}
			w.selected = append(w.selected, v)
		}
	}
}

// tellSelection reports the selection's extent to its area.
func (w *window) tellSelection(sl *textselect.Selection, cleared bool) {
	area := w.view(sl.Area)
	if area == nil {
		return
	}
	b, _ := w.surfaceBounds(area)
	if ev, ok := sl.Tell(b.Origin, cleared); ok {
		w.report(area, ev)
	}
}

// selectPress starts or extends a selection on a left press at p, or
// clears the selection a press elsewhere leaves. took reports whether it
// took the press; onPress that it started a selection on a press target,
// which the press goes on to as well.
func (w *window) selectPress(p driver.Point, clicks int, shift bool) (took, onPress bool) {
	area, onPress := w.areaAt(p)
	if area == nil {
		w.clearSelection()
		return false, false
	}
	if w.textSelection == nil || w.textSelection.Area != area.id {
		w.clearSelection()
		w.textSelection = &textselect.Selection{Area: area.id}
	}
	w.listSelection()
	w.textSelection.Press(p, clicks, shift, onPress)
	w.selectionAutoScroll = &selectionAutoScroll{source: pick(w.view(w.root), p), point: p}
	w.showSelection()
	setCapture.Call(w.hwnd)
	return !w.textSelection.OnPress, w.textSelection.OnPress
}

// selectDrag follows the drag of the press that started a selection. A
// drag from a press target that passes the slop selects, and the target's
// press is no press.
func (w *window) selectDrag(p driver.Point) bool {
	sl := w.textSelection
	if sl == nil || !sl.Dragging {
		return false
	}
	w.listSelection()
	selects, endsPress := sl.Drag(p)
	if endsPress {
		w.pressCancel()
	} else if !selects {
		w.pressMoved(p)
	}
	if selects {
		w.showSelection()
		w.autoScrollSelection(p)
	}
	return true
}

// selectUp ends a selection's drag, reporting whether it took the
// release: that of a press on a press target that never dragged goes on
// to it.
func (w *window) selectUp() bool {
	if w.textSelection == nil || !w.textSelection.Dragging {
		return false
	}
	took := w.textSelection.Release()
	w.selectionAutoScroll = nil
	releaseCapture.Call()
	return took
}

// selectKey answers a selection's keys: Ctrl+C, Ctrl+A and Escape.
func (w *window) selectKey(key uintptr) bool {
	sl := w.textSelection
	if sl == nil || w.focusedField() != nil || keyDown(vkMenu) || keyDown(vkShift) {
		return false
	}
	ctrl := keyDown(vkControl)
	switch {
	case ctrl && key == 'C':
		w.selectionEdit(driver.MenuCopy)
	case ctrl && key == 'A':
		w.selectionEdit(driver.MenuSelectAll)
	case !ctrl && key == vkEscape && !sl.Model.IsEmpty():
		w.clearSelection()
	default:
		return false
	}
	return true
}

// selectionEdit copies the text selection or selects its whole area, as the Copy and Select All roles do, reporting whether it did: there is no selection, or nothing selected to copy, otherwise.
func (w *window) selectionEdit(role driver.MenuRole) bool {
	sl := w.textSelection
	switch {
	case sl == nil:
		return false
	case role == driver.MenuCopy && !sl.Model.IsEmpty():
		w.listSelection()
		if item, ok := sl.Model.ClipboardItem(sl); ok {
			if err := w.writeClipboardItems([]driver.ClipboardItem{item}); err == nil {
				return true
			}
		}
		w.setClipboard(sl.Model.Text(sl))
	case role == driver.MenuSelectAll:
		w.listSelection()
		sl.Model.SelectAll(sl)
		w.showSelection()
	default:
		return false
	}
	return true
}

// refreshSelection follows the area's texts after a batch: the selection
// keeps to its texts, and goes with its area.
func (w *window) refreshSelection() {
	sl := w.textSelection
	if sl == nil {
		return
	}
	area := w.view(sl.Area)
	if area == nil || area.deleted {
		w.clearSelection()
		return
	}
	if _, shown := w.surfaceBounds(area); !shown {
		w.clearSelection()
		return
	}
	w.listSelection()
	sl.Model.TextsChanged(sl)
	w.showSelection()
}

func (w *window) clearSelection() {
	if w.textSelection == nil {
		return
	}
	w.tellSelection(w.textSelection, true)
	w.textSelection = nil
	w.selectionAutoScroll = nil
	w.showSelection()
}

// drawSelection fills the highlight of text v's selection behind its
// glyphs, its content box at x, y.
func (p *painter) drawSelection(v *view, x, y float32) {
	l, ok := v.text.(driver.TextHitTester)
	if !ok || v.selEnd <= v.selStart {
		return
	}
	c := v.props.SelectionColor
	if c == 0 {
		c = windowsSelectionColor(driver.Pinned(p.w.env, p.w.envPin).AccentColor)
	}
	for _, r := range l.RangeRects(v.selStart, v.selEnd, nil) {
		left, top := x+float32(r.Origin.X), y+float32(r.Origin.Y)
		p.fillRect(rectF{left, top, left + float32(r.Size.Width), top + float32(r.Size.Height)}, c)
	}
}
