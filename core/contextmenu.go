package core

import "github.com/nsgo-dev/nsgo/internal/driver"

// contextMenuOf is the event a view hears for ev at its own point at.
func contextMenuOf(ev driver.Event, at Point, anchor Bounds, declined *bool) ContextMenuEvent {
	return ContextMenuEvent{Position: at, PagePosition: ev.Page, Modifiers: ev.Modifiers, Anchor: anchor,
		Keyboard: ev.Keyboard, Pointer: ev.Pointer, declined: declined}
}

// keyContextMenu returns the view a context menu request goes to first that a key makes on the focused view n or assistive technology on element n, or on part of it, a canvas's node, when that is not empty, the point its menu opens at, just inside the bottom leading corner so that a view finds what it draws there, and the band it opens beside: the leading edge of what shows of the view, or of its active row when it tells one. A view that shows nothing, scrolled away, has the band of the nearest view around it that does.
func (t *Tree) keyContextMenu(n *node, part Bounds) (from *node, at Point, band Bounds) {
	from = n
	if row := t.activeRow(n); row != nil && boundsEmpty(part) {
		from = row
	}
	box := part
	if boundsEmpty(box) {
		box = t.shownBounds(from)
	}
	for p := from; boundsEmpty(box); box = t.shownBounds(p) {
		if p = p.nativeParent(); p == nil {
			break
		}
	}
	if from != n || n.props.Role.IsRow() {
		from = t.rowMenu(from, Point{X: box.Origin.X + box.Size.Width/2, Y: box.Origin.Y + box.Size.Height/2})
	}
	at = Point{X: box.Origin.X + min(1, box.Size.Width/2), Y: box.Origin.Y + max(box.Size.Height-1, box.Size.Height/2)}
	band = Bounds{Origin: box.Origin, Size: Size{Height: box.Size.Height}}
	if n.rtl {
		at.X = box.Origin.X + max(box.Size.Width-1, box.Size.Width/2)
		band.Origin.X += box.Size.Width
	}
	return from, at, band
}

// activeRow is the row of focused view n or cell its keys act on, when one shows: its ActiveDescendant, else the topmost selected one in it, as lists, trees and tables keep the focus and select rows.
func (t *Tree) activeRow(n *node) *node {
	if l := n.labels; l != nil && l.activeID != 0 {
		if a := t.node(l.activeID); a != nil && inNative(a, n) && !boundsEmpty(t.shownBounds(a)) {
			return a
		}
	}
	if !n.props.Role.HoldsRows() {
		return nil
	}
	var row *node
	var top Points
	var visit func(*node)
	visit = func(p *node) {
		if p.hoist != nil || nodeHiddenForFocus(p) {
			return
		}
		if p.props.Role.IsRow() && p.props.Selected {
			if b := t.shownBounds(p); !boundsEmpty(b) && (row == nil || b.Origin.Y < top) {
				row, top = p, b.Origin.Y
			}
			return
		}
		for _, c := range p.children {
			visit(c)
		}
	}
	for _, c := range n.children {
		visit(c)
	}
	return row
}

// rowMenu is the outermost view in row that listens for context menus where a click in the middle of what shows of the row, at, would reach it, as a menu around a list row's content does, or else the row.
func (t *Tree) rowMenu(row *node, at Point) *node {
	var find func(*node) *node
	find = func(p *node) *node {
		if p.hoist != nil || nodeHiddenForFocus(p) {
			return nil
		}
		if p.h.contextMenu != nil && p.input == nil && t.shownBounds(p).Contains(at) {
			return p
		}
		for _, c := range p.children {
			if m := find(c); m != nil {
				return m
			}
		}
		return nil
	}
	if m := find(row); m != nil {
		return m
	}
	return row
}

// inNative reports whether n is view p or in it natively.
func inNative(n, p *node) bool {
	for ; n != nil; n = n.nativeParent() {
		if n == p {
			return true
		}
	}
	return false
}

// shownBounds is what the views around n that clip leave of its box in the surface, its transforms aside, empty when nothing shows.
func (t *Tree) shownBounds(n *node) Bounds {
	b := t.surfaceBounds(n)
	for p := n.nativeParent(); p != nil; p = p.nativeParent() {
		x, y := p.clips()
		if p.nativeParent() == nil {
			x, y = true, true // the surface
		}
		b = clipTo(b, t.surfaceBounds(p), x, y)
	}
	return b
}

func boundsEmpty(b Bounds) bool { return b.Size.Width <= 0 || b.Size.Height <= 0 }
