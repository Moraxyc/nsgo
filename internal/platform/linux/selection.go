//go:build linux && !android

package linux

import (
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/textselect"
)

// A selection area (a view with SelectionArea, or a selectable text
// outside one) selects with the mouse as on macOS: drag, double click a
// word, triple click a whole text, Shift-click to extend. While it holds
// a selection, Ctrl+C copies it, Ctrl+A selects the area and Escape
// clears it; a press anywhere else clears it, so the window shows one.
// The model is driven in the points the layout gives the surface; a press
// or drag goes there through the plane of the text drawn under it.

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
	under, _ := viewsAt(root, p, func(*view) bool { return true }, nil)
	slices.Reverse(under)
	area, ok := textselect.AreaAt(under, func(v *view) textselect.Taker {
		switch {
		case v.linkText():
			if v.viewProps().Selectable == driver.SelectableOn {
				return textselect.SelectableText
			}
			return textselect.Passes
		case v.keepsPress():
			return textselect.Keeps
		case v.viewProps().SelectionArea:
			return textselect.Area
		case v.kind == driver.KindText && v.viewProps().Selectable == driver.SelectableOn:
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
		if v == area && v.viewProps().SelectionArea {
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
		!v.viewProps().TouchResponder && !v.events.Has(driver.EventPan) && !v.dragsFiles()
}

// linkAt reports whether p, in surface points, lands on a link span of v.
func (v *view) linkAt(p driver.Point) bool {
	if !v.linkText() {
		return false
	}
	l, ok := v.text.(*textLayout)
	if !ok || l == nil {
		return false
	}
	local := v.surfacePoint(p)
	return driver.PressesAt(v.spans, l.glyphAt(local.X-v.content.Origin.X, local.Y-v.content.Origin.Y))
}

// keepsPress reports whether v takes a press itself, so that it never
// selects: a field, a page, a pan, a file or value drag, or a touch
// responder. A pressable view passes (areaAt).
func (v *view) keepsPress() bool {
	return v.kind == driver.KindInput || v.kind == driver.KindWeb || v.native != nil ||
		v.viewProps().TouchResponder || v.events.Has(driver.EventPan) ||
		v.dragsFiles()
}

// selects reports whether text v shows the I-beam, as on macOS: it is in
// an area, or selectable on its own, with no pressable or pan ancestor
// between. A drag from under a pressable ancestor still selects (areaAt).
func (v *view) selects() bool {
	if v.kind != driver.KindText || v.viewProps().Selectable == driver.SelectableOff ||
		v.viewProps().TouchResponder || v.events.Has(driver.EventPan) || v.dragsFiles() {
		return false
	}
	for n := v.parent; n != nil; n = n.parent {
		if n.keepsPress() || n.presses() {
			return false
		}
		if n.viewProps().SelectionArea {
			return true
		}
	}
	return v.viewProps().Selectable == driver.SelectableOn
}

// selectionPlane returns the plane view v draws its texts in.
func (w *window) selectionPlane(v *view) *textselect.Plane {
	b, _ := w.surfaceBounds(v)
	return &textselect.Plane{Origin: b.Origin, Into: v.surfacePoint, Out: v.outOfView}
}

// listSelection finds the area's texts again, in document order, with
// their content boxes where the layout puts them in the surface and the
// planes they are drawn in.
func (w *window) listSelection() {
	sl := w.selecting
	area := w.view(sl.Area)
	sl.Texts = sl.Texts[:0]
	if area == nil {
		return
	}
	var walk func(v *view, plane *textselect.Plane)
	walk = func(v *view, plane *textselect.Plane) {
		if v.viewStyle().Hidden {
			return
		}
		if v.kind == driver.KindText {
			if l, ok := v.text.(*textLayout); ok && l != nil && v.viewProps().Selectable != driver.SelectableOff {
				b, _ := w.surfaceBounds(v)
				box := v.content
				box.Origin.X += b.Origin.X
				box.Origin.Y += b.Origin.Y
				sl.Texts = append(sl.Texts, textselect.Text{ID: v.id, Content: v.plain, Spans: v.spans, Box: box, Layout: l, Continues: v.viewProps().ContinuesText, Plane: plane})
			}
			return
		}
		for _, c := range v.children {
			in := plane
			if c.drawnAway() {
				in = w.selectionPlane(c)
			}
			walk(c, in)
		}
	}
	var plane *textselect.Plane
	for v := area; v != nil; v = v.parent {
		if v.drawnAway() {
			plane = w.selectionPlane(area)
			break
		}
	}
	walk(area, plane)
}

// showSelection has each text draw its part of the selection.
func (w *window) showSelection() {
	ranges := map[driver.NodeID]driver.SelectionRange{}
	if w.selecting != nil {
		ranges = w.selecting.Ranges()
		w.tellSelection(w.selecting, false)
	}
	for _, v := range w.selected {
		if _, ok := ranges[v.id]; !ok && !v.deleted {
			v.selStart, v.selEnd = 0, 0
			if v.widget != 0 {
				w.invalidateBlurCache(v)
				gtkWidgetQueueDraw(v.widget)
			}
		}
	}
	w.selected = w.selected[:0]
	for id, r := range ranges {
		if v := w.view(id); v != nil {
			if v.selStart != r.Start || v.selEnd != r.End {
				v.selStart, v.selEnd = r.Start, r.End
				if v.widget != 0 {
					w.invalidateBlurCache(v)
					gtkWidgetQueueDraw(v.widget)
				}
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
	b, _ := w.surfaceBoundsOf(area)
	if ev, ok := sl.Tell(b.Origin, cleared); ok {
		w.report(area, ev)
	}
}

// selectPress starts or extends a selection on a press of the first
// button at p, or clears the selection a press elsewhere leaves. took
// reports whether it took the press; onPress that it started a selection
// on a press target, which the press goes on to as well.
func (w *window) selectPress(p driver.Point, mods driver.Modifiers, clicks int) (took, onPress bool) {
	area, onPress := w.areaAt(p)
	if area == nil {
		w.clearSelection()
		return false, false
	}
	if w.selecting == nil || w.selecting.Area != area.id {
		w.clearSelection()
		w.selecting = &textselect.Selection{Area: area.id}
	}
	w.listSelection()
	w.selecting.Press(p, clicks, mods.Shift, onPress)
	w.stopSelectionAutoScroll()
	w.selectingActive = windowActive(w.rootWindow())
	w.selectionAutoScroll = &selectionAutoScroll{source: w.selectionSourceAt(p), point: p}
	w.showSelection()
	return !w.selecting.OnPress, w.selecting.OnPress
}

// selectDrag follows the drag of the press that started a selection. A
// drag from a press target that passes the slop selects, and the target's
// press is no press.
func (w *window) selectDrag(p driver.Point) bool {
	sl := w.selecting
	if sl == nil || !sl.Dragging {
		return false
	}
	w.listSelection()
	selects, endsPress := sl.Drag(p)
	if endsPress {
		w.pressConsumed = true
		w.cancelLongPress()
		if w.pressedDown {
			w.pressedDown = false
			w.pressEdge(driver.EventPressUp, p)
		}
	}
	if selects {
		w.showSelection()
		w.autoScrollSelection(p)
	}
	return true
}

// selectUp ends a selection's drag; the release of a press on a press
// target that never dragged goes on to it.
func (w *window) selectUp() {
	w.selectingActive = false
	w.stopSelectionAutoScroll()
	if w.selecting != nil {
		w.selecting.Release()
	}
}

// selectKey answers a selection's keys: Ctrl+C, Ctrl+A and Escape.
func (w *window) selectKey(keyval, state uint32) bool {
	sl := w.selecting
	if sl == nil || w.focus != nil {
		return false
	}
	mods := state & (gdkControl | gdkAlt | gdkShift | gdkSuper | gdkMeta)
	switch {
	case mods == gdkControl && (keyval == 'c' || keyval == 'C'):
		w.selectionEdit(driver.MenuCopy)
	case mods == gdkControl && (keyval == 'a' || keyval == 'A'):
		w.selectionEdit(driver.MenuSelectAll)
	case mods == 0 && keyval == gdkEscape && !sl.Model.IsEmpty():
		w.clearSelection()
	default:
		return false
	}
	return true
}

// selectionEdit copies the text selection or selects its whole area, as the Copy and Select All roles do, reporting whether it did: there is no selection, or nothing selected to copy, otherwise.
func (w *window) selectionEdit(role driver.MenuRole) bool {
	sl := w.selecting
	switch {
	case sl == nil:
		return false
	case role == driver.MenuCopy && !sl.Model.IsEmpty():
		w.listSelection()
		if item, ok := sl.Model.ClipboardItem(sl); ok && w.setClipboardItem(item) {
			return true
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
	sl := w.selecting
	if sl == nil {
		return
	}
	area := w.view(sl.Area)
	if _, shown := w.surfaceBoundsOf(area); !shown {
		w.clearSelection()
		return
	}
	w.listSelection()
	sl.Model.TextsChanged(sl)
	w.showSelection()
	if s := w.selectionAutoScroll; s != nil && s.ticking {
		if v, _ := w.selectionScrollTarget(s.source, s.point, textselect.AutoScrollProbeInterval); v == nil {
			s.ticking = false
			w.setSelectionAutoScrollActive(nil)
		}
	}
}

// surfaceBoundsOf is surfaceBounds for a view that may be gone.
func (w *window) surfaceBoundsOf(v *view) (driver.Bounds, bool) {
	if v == nil || v.deleted {
		return driver.Bounds{}, false
	}
	return w.surfaceBounds(v)
}

func (w *window) clearSelection() {
	w.selectingActive = false
	w.stopSelectionAutoScroll()
	w.cancelTouchSelect()
	hadTouch := w.touchSel
	w.touchSel = false
	w.touchSelDragging = false
	if w.selecting == nil {
		if hadTouch && w.surface != 0 && gtkWidgetQueueDraw != nil {
			gtkWidgetQueueDraw(w.surface)
		}
		return
	}
	w.tellSelection(w.selecting, true)
	w.selecting = nil
	w.showSelection()
	if hadTouch && w.surface != 0 && gtkWidgetQueueDraw != nil {
		gtkWidgetQueueDraw(w.surface)
	}
}

const (
	touchHandleSize      driver.Points = 20
	touchHandleTipRadius float32       = 1
	touchHandleHitRadius               = 32.0
)

func (w *window) cancelTouchSelect() { w.touchSelSeq++ }

func (w *window) touchSelectionHandles() (start, end driver.Bounds, ok bool) {
	sl := w.selecting
	if !w.touchSel || sl == nil || sl.Model.IsEmpty() {
		return driver.Bounds{}, driver.Bounds{}, false
	}
	w.listSelection()
	sPos, ePos, hasBounds := sl.Model.Bounds()
	if !hasBounds {
		return driver.Bounds{}, driver.Bounds{}, false
	}
	var okS, okE bool
	start, okS = sl.CaretBounds(sPos)
	end, okE = sl.CaretBounds(ePos)
	return start, end, okS && okE
}

func touchHandleCenter(h driver.SelectionHandle, caret driver.Bounds) driver.Point {
	half := touchHandleSize / 2
	x := caret.Origin.X + half
	if h == driver.HandleStart {
		x = caret.Origin.X - half
	}
	return driver.Point{
		X: x,
		Y: caret.Origin.Y + caret.Size.Height + half,
	}
}

func (w *window) hitTouchSelectionHandle(p driver.Point) (h driver.SelectionHandle, caret driver.Bounds, ok bool) {
	start, end, has := w.touchSelectionHandles()
	if !has {
		return 0, driver.Bounds{}, false
	}
	sc := touchHandleCenter(driver.HandleStart, start)
	ec := touchHandleCenter(driver.HandleEnd, end)
	ds := math.Hypot(float64(p.X-sc.X), float64(p.Y-sc.Y))
	de := math.Hypot(float64(p.X-ec.X), float64(p.Y-ec.Y))
	if ds > touchHandleHitRadius && de > touchHandleHitRadius {
		return 0, driver.Bounds{}, false
	}
	if ds <= de {
		return driver.HandleStart, start, true
	}
	return driver.HandleEnd, end, true
}

// touchSelectDown handles a touchscreen finger-down for text selection:
// grabbing an active selection handle consumes the touch immediately; otherwise
// an active touch selection is cleared, which consumes the touch too, and a
// touch on a SelectionArea (without a view claiming EventLongPress) arms a
// long-press timer to select a word, also after clearing a selection.
func (w *window) touchSelectDown(at driver.Point) (took bool) {
	w.cancelTouchSelect()
	clears := w.touchSel && w.selecting != nil
	if clears {
		if h, caret, ok := w.hitTouchSelectionHandle(at); ok {
			w.touchSelDragging = true
			w.touchSelHandle = h
			w.touchSelGrabOffset = driver.Point{
				X: caret.Origin.X - at.X,
				Y: caret.Origin.Y + caret.Size.Height/2 - at.Y,
			}
			return true
		}
		// Keep the selection alive through pointerDown when tapping an overlay
		// action button (such as a floating Copy pill) so its OnPress can read
		// and clear the selection.
		if pt := w.pressTarget(at); pt != nil && w.inOverlay(pt) {
			return false
		}
		w.clearSelection()
	}
	if w.hitEvent(at, driver.EventLongPress) != nil {
		return clears
	}
	area, _ := w.areaAt(at)
	if area == nil {
		return clears
	}
	w.touchSelSeq++
	seq := w.touchSelSeq
	time.AfterFunc(longPressDelay, func() {
		w.post(func() {
			if w.touchSelSeq != seq || w.closing.Load() || area.deleted {
				return
			}
			w.touchSelSeq++
			w.selectTouchWord(area, at)
		})
	})
	return clears
}

func (w *window) inOverlay(v *view) bool {
	root := w.view(w.root)
	if root == nil || len(root.children) < 2 || v == nil {
		return false
	}
	for cur := v; cur != nil; cur = cur.parent {
		if cur.parent == root {
			return cur != root.children[0]
		}
	}
	return false
}

func (w *window) selectTouchWord(area *view, at driver.Point) {
	if area == nil || area.deleted {
		return
	}
	if w.selecting == nil || w.selecting.Area != area.id {
		w.clearSelection()
		w.selecting = &textselect.Selection{Area: area.id}
	}
	w.listSelection()
	if !w.selecting.SelectWordAt(at) || w.selecting.Model.IsEmpty() {
		w.selecting = nil
		return
	}
	w.touchSel = true
	w.touchSelDragging = true
	w.touchSelHandle = driver.HandleEnd
	w.touchSelGrabOffset = driver.Point{}
	w.panning = nil
	w.touching = nil
	w.cancelTouches()
	w.endPress(at)
	w.showSelection()
	if w.surface != 0 && gtkWidgetQueueDraw != nil {
		gtkWidgetQueueDraw(w.surface)
	}
}

func (w *window) touchSelectDrag(p driver.Point) bool {
	if !w.touchSelDragging || w.selecting == nil {
		return false
	}
	w.listSelection()
	beforeStart, beforeEnd, had := w.selecting.Model.Bounds()
	target := driver.Point{X: p.X + w.touchSelGrabOffset.X, Y: p.Y + w.touchSelGrabOffset.Y}
	if w.selecting.MoveHandle(w.touchSelHandle, target) {
		if had {
			afterStart, afterEnd, ok := w.selecting.Model.Bounds()
			if ok {
				if w.touchSelHandle == driver.HandleStart && afterStart == beforeEnd && afterEnd != beforeEnd {
					w.touchSelHandle = driver.HandleEnd
				} else if w.touchSelHandle == driver.HandleEnd && afterEnd == beforeStart && afterStart != beforeStart {
					w.touchSelHandle = driver.HandleStart
				}
			}
		}
		w.showSelection()
		if w.surface != 0 && gtkWidgetQueueDraw != nil {
			gtkWidgetQueueDraw(w.surface)
		}
	}
	return true
}

func (w *window) touchSelectUp() {
	w.cancelTouchSelect()
	w.touchSelDragging = false
	w.touchSelGrabOffset = driver.Point{}
}

// snapshotSelectionHandles draws draggable start and end selection handles
// over the surface while a touch-initiated text selection is active.
func (w *window) snapshotSelectionHandles(snap uintptr) {
	if !w.touchSel || w.selecting == nil || w.selecting.Model.IsEmpty() {
		return
	}
	start, end, ok := w.touchSelectionHandles()
	if !ok {
		return
	}
	env := driver.Pinned(w.env, w.envPin)
	accent := env.AccentColor
	if accent == 0 {
		accent = driver.RGB(0x3584e4)
	}
	col := rgba(accent)
	if len(w.selected) > 0 {
		if sc := w.selected[0].viewProps().SelectionColor; sc != 0 {
			r, g, b, _ := sc.Components()
			col = gdkRGBA{float32(r), float32(g), float32(b), 1}
		}
	}
	shadow := gdkRGBA{0, 0, 0, 0.30}
	borderCol := gdkRGBA{1, 1, 1, 0.22}
	if !env.Dark {
		borderCol = gdkRGBA{0, 0, 0, 0.16}
	}
	d := float32(touchHandleSize)
	r := d / 2
	round := grapheneSize{r, r}
	tip := grapheneSize{touchHandleTipRadius, touchHandleTipRadius}
	drawHandle := func(h driver.SelectionHandle, caret driver.Bounds) {
		x := float32(caret.Origin.X)
		corners := [4]grapheneSize{tip, round, round, round}
		if h == driver.HandleStart {
			x = float32(caret.Origin.X - touchHandleSize)
			corners = [4]grapheneSize{round, tip, round, round}
		}
		y := float32(caret.Origin.Y + caret.Size.Height)
		rr := gskRoundedRect{
			bounds: grapheneRect{x, y, d, d},
			corner: corners,
		}
		gtkSnapshotAppendOutset(snap, &rr, &shadow, 0, 2, 0, 5)
		gtkSnapshotPushRoundedClip(snap, &rr)
		knob := grapheneRect{x: x, y: y, w: d, h: d}
		gtkSnapshotAppendColor(snap, &col, &knob)
		gtkSnapshotPop(snap)
		widths := [4]float32{1, 1, 1, 1}
		colors := [4]gdkRGBA{borderCol, borderCol, borderCol, borderCol}
		gtkSnapshotAppendBorder(snap, &rr, &widths, &colors)
	}
	drawHandle(driver.HandleStart, start)
	drawHandle(driver.HandleEnd, end)
}

// snapshotSelection fills the highlight of text v's selection behind its
// glyphs, its content box at x, y.
func snapshotSelection(w *window, v *view, l *textLayout, snap uintptr, x, y driver.Points) {
	if v.selEnd <= v.selStart {
		return
	}
	env := driver.Pinned(w.env, w.envPin)
	color := rgba(textSelectionColor(v.viewProps().SelectionColor, env.AccentColor, env.Dark))
	for _, r := range l.RangeRects(v.selStart, v.selEnd, nil) {
		g := grapheneRect{float32(x + r.Origin.X), float32(y + r.Origin.Y), float32(r.Size.Width), float32(r.Size.Height)}
		gtkSnapshotAppendColor(snap, &color, &g)
	}
}
