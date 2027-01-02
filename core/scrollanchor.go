package core

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// scrollAnchor is the view a Scroll with AnchorContent keeps in place through a commit's layout: the first one showing at the viewport's start, at where it stood in the content before the layout. revealed is set once a Reveal placed something in the scroll view in the same commit, which then decides where it is.
type scrollAnchor struct {
	scroll, view *node
	at           Points
	revealed     bool
}

// anchorScrolls notes, before a round's layout, the view each Scroll with AnchorContent keeps in place.
func (t *Tree) anchorScrolls() {
	t.scrollAnchors = t.scrollAnchors[:0]
	live := t.anchoredScrolls[:0]
	for _, n := range t.anchoredScrolls {
		if n.deleted {
			continue
		}
		live = append(live, n)
		if n.hidden || t.detached(n) || n.scroll.config.Zooms() {
			continue
		}
		off := t.visibleScrollOffset(n)
		if n.scroll.anchorPastStart {
			in := t.scrollInsets(n)
			start := -n.scroll.main(Point{X: in.Left, Y: in.Top})
			if n.scroll.main(off) == start {
				continue
			}
		}
		// Where the anchor starts is summed as keepAnchors sums it, from the anchor up: float32 sums in another order can differ in their last bit at a fractional pixel ratio, which would scroll the view by that difference every round.
		if v := n.firstShowing(n.scroll.main(off)); v != nil {
			if at, ok := n.contentAt(v); ok {
				t.scrollAnchors = append(t.scrollAnchors, scrollAnchor{scroll: n, view: v, at: at})
			}
		}
	}
	clear(t.anchoredScrolls[len(live):])
	t.anchoredScrolls = live
}

// keepAnchors scrolls each Scroll with AnchorContent by as much as the layout moved its anchor in its content, unless the round scrolls it to an offset already or reveals a view in it, which then decides where it is.
func (t *Tree) keepAnchors() {
	for _, a := range t.scrollAnchors {
		n, v := a.scroll, a.view
		if n.deleted || v.deleted || v.hidden || a.revealed || t.scrollsTo(n) {
			continue
		}
		at, ok := n.contentAt(v)
		if !ok {
			continue
		}
		moved := t.pixelsMoved(a.at, at)
		if moved == 0 {
			continue
		}
		sc := n.scroll
		d := sc.along(moved)
		sc.by.X += d.X
		sc.by.Y += d.Y
		t.mark(n)
	}
	clear(t.scrollAnchors)
	t.scrollAnchors = t.scrollAnchors[:0]
}

// pixelsMoved is how far a view moved from from to to, in whole device pixels as the layout rounds frames to: what is left of float32 sums below half a pixel is no move, and the scroll that follows keeps its offset on the pixel grid.
func (t *Tree) pixelsMoved(from, to Points) Points {
	ratio := float64(t.ratio)
	if ratio <= 0 {
		ratio = 1
	}
	px := math.Round(float64(to)*ratio) - math.Round(float64(from)*ratio)
	return Points(px / ratio)
}

// revealedIn notes that a Reveal placed what it shows in scroll view n, keeping n's anchor from moving it again: a reveal whose offset is the current one sends no scroll.
func (t *Tree) revealedIn(n *node) {
	for i := range t.scrollAnchors {
		if t.scrollAnchors[i].scroll == n {
			t.scrollAnchors[i].revealed = true
		}
	}
}

// scrollsTo reports whether a scroll to an offset of scroll view n waits to go out with this commit.
func (t *Tree) scrollsTo(n *node) bool {
	for _, c := range t.commands {
		if c.Kind == driver.ItemScrollTo && c.ID == n.id {
			return true
		}
	}
	return false
}

// firstShowing finds, from scroll view n's content down, the first view in each level that reaches past off along its axis, and returns the deepest. A view that starts past the viewport's end shows nothing, so a level whose first such view is one has none: anchoring on it would scroll by what changed out of view, as when a virtual list's rows replace the spacer that stood for them. It stops at a list or another scroll view, which keeps its own content in place. It passes over views made in this commit, which the layout has not placed yet: their empty frame at their parent's start would otherwise count as showing whenever off is before that start, as at the content's start with padding before the parent, or at a negative offset in the scroll view's inset.
func (n *node) firstShowing(off Points) *node {
	sc := n.scroll
	end := off + sc.main(Point{X: n.frame.Size.Width, Y: n.frame.Size.Height})
	var found *node
	var base Points
	for p := n; ; {
		var next *node
		for _, c := range p.flatChildren() {
			if c.hidden || !c.created || c.hoist != nil || c.style.Position == Absolute || c.noScrollAnchor {
				continue
			}
			start := base + sc.main(c.frame.Origin)
			if start+sc.main(Point{X: c.frame.Size.Width, Y: c.frame.Size.Height}) > off {
				if start < end {
					next, base = c, start
				}
				break
			}
		}
		if next == nil {
			return found
		}
		found = next
		if next.scroll != nil || next.list != nil {
			return found
		}
		p = next
	}
}

// contentAt is where v starts along scroll view n's axis in its content, and false when v is no longer inside it.
func (n *node) contentAt(v *node) (Points, bool) {
	var at Points
	for c := v; c != nil; c = c.nativeParent() {
		if c == n {
			return at, true
		}
		at += n.scroll.main(c.frame.Origin)
	}
	return 0, false
}
