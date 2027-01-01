package core

import "slices"

// parentViewport is what Ref.ParentViewport reads of a view.
type parentViewport struct {
	at *Signal[viewportSpan]
	// in is the scroll view last found around it, nil for none.
	in *node
}

// viewportSpan is where a scroll view shows a view in it: from top, in the view's frame, height tall. ok is false without a scroll view.
type viewportSpan struct {
	top, height Points
	ok          bool
}

// ParentViewport returns what the nearest vertical scroll view around the element shows, in the element's own frame: its viewport starts top points below the element's top, negative while the element starts further down, and is height tall. The two need not overlap, as the element may be scrolled out of view. ok is false without such a scroll view, and before the element is mounted.
//
// It is tracked: a function that reads it runs again within the commit that scrolls, lays out or moves the element in the scroll view, before the commit reaches the platform. An element whose height is known from its data makes only the rows in view with it, inside a scroll view it shares with others, as a List does with ListViewportParent; its own height must not depend on it.
func (r *Ref) ParentViewport() (top, height Points, ok bool) {
	if r == nil || r.n == nil || r.n.deleted {
		return 0, 0, false
	}
	t, n := r.t, r.n
	if n.parentViewport == nil {
		p := &parentViewport{}
		p.at = NewSignal(n.owner, t.measureViewport(n, p, viewportSpan{}))
		n.ownExtra().parentViewport = p
		t.viewportReaders = append(t.viewportReaders, n)
		t.updateViewportsFn = t.updateViewports
	}
	at := n.parentViewport.at.Get()
	return at.top, at.height, at.ok
}

// measureViewport measures n in the scroll view around it, was while n does not show.
func (t *Tree) measureViewport(n *node, p *parentViewport, was viewportSpan) viewportSpan {
	if t.detached(n) || t.inDiscardedScreen(n) {
		return was
	}
	o, ok := t.outerOf(n, false)
	if !ok {
		return was
	}
	p.in = nil
	if !o.scrolls {
		return viewportSpan{}
	}
	p.in = o.view
	zoom := Points(zoomOr(o.view.scroll.zoom, 1))
	offset := min(max(o.offset, o.minOffset), o.maxOffset)
	return viewportSpan{top: offset/zoom - o.start, height: o.viewport / zoom, ok: true}
}

// updateViewports measures the views that read the viewport around them again, and reports whether what reads it needs another layout.
func (t *Tree) updateViewports() bool {
	t.viewportReaders = slices.DeleteFunc(t.viewportReaders, func(n *node) bool { return n.deleted })
	before := t.changed
	t.changed = false
	// By index: what runs may mount views that read theirs.
	for i := 0; i < len(t.viewportReaders); i++ {
		n := t.viewportReaders[i]
		if n.deleted {
			continue
		}
		p := n.parentViewport
		was := p.at.GetUntracked()
		if now := t.measureViewport(n, p, was); now != was {
			t.within(n.owner, func() { p.at.Set(now) })
		}
	}
	dirtied := t.changed
	t.changed = before || dirtied
	return dirtied
}

// viewportRead reports whether a view reads scroll view n's viewport.
func (t *Tree) viewportRead(n *node) bool {
	return slices.ContainsFunc(t.viewportReaders, func(r *node) bool { return !r.deleted && r.parentViewport.in == n })
}

// updateWindows has the lists, and once they stand the views that read the viewport around them, make the rows in view, and reports whether the tree needs another layout.
func (t *Tree) updateWindows() bool {
	if t.updateListsFn != nil && t.updateListsFn() {
		// They may move the views below them.
		return true
	}
	return t.updateViewportsFn != nil && t.updateViewportsFn()
}
