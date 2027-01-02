package core

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ScrollAlignment is where Reveal puts a view along a scroll view's axis.
type ScrollAlignment uint8

const (
	// ScrollAlignDefault is the axis's own: ScrollAlignStart vertically,
	// ScrollAlignNearest horizontally.
	ScrollAlignDefault ScrollAlignment = iota
	ScrollAlignStart
	ScrollAlignCenter
	ScrollAlignEnd
	// ScrollAlignNearest scrolls the least that shows it, and not at all
	// while it shows whole.
	ScrollAlignNearest
)

// RevealOptions say where Reveal puts a view along vertical and
// horizontal scroll views, and whether the scrolls animate.
type RevealOptions struct {
	Vertical, Horizontal ScrollAlignment
	Animated             bool
	// Margin is kept clear at the outermost scroll view's edges, for the bars that cover them, such as a find bar over a transcript.
	Margin Edges
}

// reveal is a Reveal waiting for its commit's layout: of n's whole box, or of box in n's frame. n is nil once the list row it was in went.
type reveal struct {
	n    *node
	opts RevealOptions
	box  *Bounds
	// key, when hasKey is true, names the row of an Each in n to reveal in its place.
	key    any
	hasKey bool
	// focused marks the reveal of a view that took the focus. The platform keeps a focused input clear of the keyboard by itself, with a margin and its own motion, which a scroll of the core's would cut short.
	focused bool
}

// focusKey is a FocusKey waiting for its commit's rows to build and lay out.
type focusKey struct {
	n   *node
	key any
	seq uint64
}

// Reveal scrolls every scroll view around the element until it shows,
// innermost first, each clamped to its content: at the commit, with that
// commit's layout, so a view made in the same turn is revealed where it
// lands. The word is NSH's (`reveal`), as GPUI Kit's `reveal_item`; the
// alignments are physical, as NSH's.
func (r *Ref) Reveal(opts RevealOptions) {
	if !r.placed() {
		return
	}
	r.t.reveals = append(r.t.reveals, reveal{n: r.n, opts: opts})
	r.t.changed = true
}

// RevealBox scrolls every scroll view around the element until box, in the element's frame as TextRangeBoxes gives a text's ranges, shows, as Reveal shows the whole element: a match in a long line of code reaches its column, not only the code's block.
func (r *Ref) RevealBox(box Bounds, opts RevealOptions) {
	if !r.placed() {
		return
	}
	r.t.reveals = append(r.t.reveals, reveal{n: r.n, opts: opts, box: &box})
	r.t.changed = true
}

// RevealKey scrolls every scroll view around the row whose key in an Each
// inside the element (a Scroll, SystemList, or any container holding the Each)
// is key until it shows, as Reveal shows an element, building the row first
// when view pacing kept it as a placeholder. A key no Each inside the element
// has scrolls nothing.
func (r *Ref) RevealKey(key any, opts RevealOptions) {
	if !r.placed() {
		return
	}
	r.t.reveals = append(r.t.reveals, reveal{n: r.n, opts: opts, key: key, hasKey: true})
	r.t.changed = true
}

// FocusKey moves keyboard focus to the first enabled focus stop in the row
// whose key in an Each inside the element (a Scroll or any container holding
// the Each) is key, building the row first when view pacing kept it as a
// placeholder. Like Ref.Focus, it does not scroll enclosing scroll views on
// its own; combine it with RevealKey to scroll the row into view as well. It
// does nothing when no Each inside the element has key, when the row has no
// enabled focus stop, or when focus cannot move there.
func (r *Ref) FocusKey(key any) {
	if !r.placed() {
		return
	}
	r.t.keyFocuses = append(r.t.keyFocuses, focusKey{n: r.n, key: key, seq: r.t.focusSeq})
	r.t.changed = true
}

// rowOfKey is the visible row in n of an Each with key, or nil.
func (t *Tree) rowOfKey(n *node, key any) *node {
	if n == nil || n.deleted || n.hidden {
		return nil
	}
	if rowOf := t.eachRows[n]; rowOf != nil {
		if row := rowOf(key); row != nil && !row.deleted && !row.hidden {
			return row
		}
	}
	for _, c := range n.children {
		if row := t.rowOfKey(c, key); row != nil {
			return row
		}
	}
	return nil
}

// enclosingTable returns n or its nearest enclosing SystemList table node,
// stopping at a hosted layer boundary.
func enclosingTable(n *node) *node {
	for p := n; p != nil && !p.deleted; p = p.parent {
		if p.table != nil {
			return p
		}
		if p.hoist != nil {
			break
		}
	}
	return nil
}

// materializeKeyTargets builds any unbuilt lazy Each placeholder rows named by
// pending RevealKey or FocusKey requests before layout, leaving unrelated
// distant rows as placeholders.
func (t *Tree) materializeKeyTargets() bool {
	if len(t.reveals) == 0 && len(t.keyFocuses) == 0 {
		return false
	}
	materialized := false
	for _, rv := range t.reveals {
		if !rv.hasKey || rv.n == nil || rv.n.deleted || t.detached(rv.n) || rv.n.hidden || enclosingTable(rv.n) != nil {
			continue
		}
		if row := t.rowOfKey(rv.n, rv.key); row != nil {
			if ph := row.placeholderRow(); ph != nil {
				ph.materializeRow(t)
				materialized = true
			}
		}
	}
	for _, fk := range t.keyFocuses {
		if fk.seq != t.focusSeq || fk.n == nil || fk.n.deleted || t.detached(fk.n) || fk.n.hidden || !t.mayMoveFocus(fk.n.owner) {
			continue
		}
		if row := t.rowOfKey(fk.n, fk.key); row != nil {
			if ph := row.placeholderRow(); ph != nil {
				ph.materializeRow(t)
				materialized = true
			}
		}
	}
	return materialized
}

// focusKeyViews moves keyboard focus to the first enabled focus stop in the
// latest queued FocusKey target row that has not been superseded by a later
// explicit focus.
func (t *Tree) focusKeyViews() {
	if len(t.keyFocuses) == 0 {
		return
	}
	fks := t.keyFocuses
	t.keyFocuses = nil
	curSeq := t.focusSeq
	for _, fk := range slices.Backward(fks) {
		if fk.seq != curSeq || fk.n == nil || fk.n.deleted || t.detached(fk.n) || !t.mayMoveFocus(fk.n.owner) {
			continue
		}
		row := t.rowOfKey(fk.n, fk.key)
		if row == nil || row.deleted {
			continue
		}
		for _, s := range t.focusStopsFrom(row) {
			stop := s.n
			if !t.mayMoveFocus(stop.owner) || !t.focusReaches(stop) {
				continue
			}
			t.focusNoReveal = stop
			t.command(driver.ItemFocus, stop)
			return
		}
	}
}

// revealViews turns the reveals asked for into scrolls of the scroll
// views around each view, from this commit's layout.
func (t *Tree) revealViews() {
	for _, rv := range t.reveals {
		if rv.n != nil && !rv.n.deleted && !t.detached(rv.n) {
			if rv.hasKey {
				within := rv.n
				if rv.n = t.rowOfKey(within, rv.key); rv.n == nil {
					continue
				}
				if table := enclosingTable(within); table != nil {
					t.revealRow(table, rv.n, rv.opts)
					continue
				}
				if rv.n.kind == 0 {
					kids := rv.n.flatChildren()
					if len(kids) == 0 {
						continue
					}
					rv.n = kids[0]
				}
			}
			box := Bounds{Size: rv.n.frame.Size}
			if rv.box != nil {
				box = *rv.box
			}
			t.revealNode(rv.n, box, rv.opts, rv.focused)
		}
	}
}

// revealNode scrolls the scroll views around n so box, in n's frame, shows: the box, in each one's content, goes where opts say, and on to the next one out as that scroll leaves it. The outermost one, up to an overlay, a modal or a fixed view, keeps opts.Margin clear around it. focused is reveal.focused.
func (t *Tree) revealNode(n *node, box Bounds, opts RevealOptions, focused bool) {
	var outer *node
	for c := n; c.parent != nil && c.hoist == nil; c = c.parent {
		if p := c.parent; p.scroll != nil && !p.deleted {
			outer = p
		}
	}
	for c := n; c.parent != nil; c = c.parent {
		if c.hoist != nil {
			// An overlay, a modal or a fixed view is laid out in its host, the surface or a modal, which no scroll view around it in the tree moves.
			return
		}
		box.Origin.X += c.frame.Origin.X
		box.Origin.Y += c.frame.Origin.Y
		p := c.parent
		sc := p.scroll
		if sc == nil || p.deleted {
			continue
		}
		z := Points(zoomOr(sc.zoom, 1))
		box.Origin.X *= z
		box.Origin.Y *= z
		box.Size.Width *= z
		box.Size.Height *= z
		// box is in p's zoomed content: scroll p so it shows, then follow it
		// into p's own box.
		in := t.scrollInsets(p)
		size, content := p.frame.Size, sc.content
		shownHeight := size.Height
		if !focused {
			// What the keyboard covers shows nothing.
			shownHeight = max(size.Height-t.keyboardRoom(p), 0)
		}
		xLo, xHi := scrollAxisRange(content.Width, size.Width, in.Left, in.Right, float32(z))
		yLo, yHi := scrollAxisRange(content.Height, size.Height, in.Top, in.Bottom, float32(z))
		at := t.projectedScrollOffset(p, xLo, xHi, yLo, yHi)
		to := at
		shown := box
		if p == outer {
			m := opts.Margin
			shown = Bounds{Origin: Point{X: box.Origin.X - m.Left, Y: box.Origin.Y - m.Top},
				Size: Size{Width: box.Size.Width + m.Left + m.Right, Height: box.Size.Height + m.Top + m.Bottom}}
		}
		if sc.config.Horizontal || sc.config.Zooms() {
			to.X = revealAtRange(shown.Origin.X, shown.Size.Width, at.X, size.Width, xLo, xHi,
				orDefault(opts.Horizontal, ScrollAlignNearest))
		}
		if !sc.config.Horizontal || sc.config.Zooms() {
			to.Y = revealAtRange(shown.Origin.Y, shown.Size.Height, at.Y, shownHeight, yLo, yHi,
				orDefault(opts.Vertical, ScrollAlignStart))
		}
		if to != at {
			t.scrollTo(p, to, opts.Animated)
		}
		if len(t.scrollAnchors) > 0 {
			t.revealedIn(p)
		}
		box.Origin.X -= to.X
		box.Origin.Y -= to.Y
	}
}

// projectedScrollOffset returns the offset scroll view p will reach after any
// pending ScrollTo in this commit (clamped to [xLo, xHi] / [yLo, yHi]), else
// p's current offset.
func (t *Tree) projectedScrollOffset(p *node, xLo, xHi, yLo, yHi Points) Point {
	for _, c := range slices.Backward(t.commands) {
		if c.Kind == driver.ItemScrollTo && c.ID == p.id {
			return Point{
				X: min(max(c.Point.X, xLo), xHi),
				Y: min(max(c.Point.Y, yLo), yHi),
			}
		}
	}
	if sc := p.scroll; sc.to != nil {
		return Point{
			X: min(max(sc.to.Point.X, xLo), xHi),
			Y: min(max(sc.to.Point.Y, yLo), yHi),
		}
	}
	if target, ok := p.scroll.LastTo(); ok {
		return Point{
			X: min(max(target.X, xLo), xHi),
			Y: min(max(target.Y, yLo), yHi),
		}
	}
	return p.scroll.Offset
}

func orDefault(a, or ScrollAlignment) ScrollAlignment {
	if a == ScrollAlignDefault {
		return or
	}
	return a
}

// revealAtRange is the offset along one axis that puts the span at start,
// length long, where align says in a viewport size long scrolled to at,
// clamped to [lo, hi] when the view moves. When already in place it stays
// unclamped so platform-only insets are preserved.
func revealAtRange(start, length, at, size, lo, hi Points, align ScrollAlignment) Points {
	var to Points
	switch align {
	case ScrollAlignStart:
		to = start
	case ScrollAlignCenter:
		to = start + length/2 - size/2
	case ScrollAlignEnd:
		to = start + length - size
	default:
		switch {
		case start >= at && start+length <= at+size:
			return at
		case start < at || length > size:
			to = start
		default:
			to = start + length - size
		}
	}
	if to == at {
		return at
	}
	return min(max(to, lo), hi)
}
