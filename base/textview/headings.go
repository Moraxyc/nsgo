package textview

import (
	"net/url"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// Headings are the headings of the TextView it is given to as TextView.Headings, for the outline an app shows beside a long document and for the links in it that lead to one of its headings.
type Headings struct {
	// all are the view's headings, nil while no view has them.
	all *core.Signal[*core.Memo[[]Heading]]
	// refs are the texts of the headings the view shows, by anchor.
	refs map[string]*core.Ref
	// root is the view that has them, nil while no view does.
	root *core.Ref
	// building says that Reveal waits for blocks the view has not built yet.
	building *core.Signal[bool]
}

// NewHeadings returns Headings of no view yet, owned by cx.
func NewHeadings(cx *core.Scope) *Headings {
	return &Headings{all: core.NewSignal[*core.Memo[[]Heading]](cx, nil), refs: map[string]*core.Ref{}, building: core.NewSignal(cx, false)}
}

// All returns, tracked, the document's headings in reading order, those in quotes, lists, details and custom containers too.
func (h *Headings) All() []Heading {
	if all := h.all.Get(); all != nil {
		return all.Get()
	}
	return nil
}

// Ref returns the view of the heading with anchor, for Ref.Reveal to scroll to it or Ref.Bounds to say where it is, and nil when the view shows none, as inside closed details, or has not built its block yet: in a scroll view, blocks far from the viewport wait until they come near. Reveal scrolls to those too. Links write an anchor as it is or percent-encoded; both find it.
func (h *Headings) Ref(anchor string) *core.Ref {
	if r := h.refs[anchor]; r != nil {
		return r
	}
	if plain, err := url.PathUnescape(anchor); err == nil {
		return h.refs[plain]
	}
	return nil
}

// Reveal scrolls to the heading with anchor as Ref.Reveal does, also when it is so far from the viewport that its block is not built yet. It reports whether the document has the heading; one inside closed details does not scroll. Anchors are found as in Ref.
func (h *Headings) Reveal(anchor string, opts core.RevealOptions) bool {
	if r := h.Ref(anchor); r != nil {
		r.Reveal(opts)
		return true
	}
	all := h.all.GetUntracked()
	if all == nil {
		return false
	}
	plain, err := url.PathUnescape(anchor)
	if err != nil {
		plain = anchor
	}
	if !slices.ContainsFunc(all.GetUntracked(), func(x Heading) bool { return x.Anchor == anchor || x.Anchor == plain }) {
		return false
	}
	h.building.Set(true)
	h.root.Measure(func(_, _ core.Bounds, _ bool) {
		h.building.Set(false)
		if r := h.Ref(anchor); r != nil {
			r.Reveal(opts)
		}
	})
	return true
}

// follow makes h the headings of the document doc gives in the view root, until cx goes.
func (h *Headings) follow(cx *core.Scope, doc func() parsedDoc, root *core.Ref) {
	all := core.NewMemoFunc(cx, func() []Heading {
		var out []Heading
		for _, b := range doc().blocks {
			out = appendHeadings(out, b.block)
		}
		return out
	}, equal[[]Heading])
	h.all.Set(all)
	h.root = root
	cx.Cleanup(func() {
		// Another view may have taken h over by now.
		if h.all.GetUntracked() == all {
			h.all.Set(nil)
			h.root = nil
		}
	})
}

// shows has h find ref under the anchor of the heading its text shows, which changes while the document is edited or streams in.
func (h *Headings) shows(cx *core.Scope, anchor func() string, ref *core.Ref) {
	at := ""
	drop := func() {
		if h.refs[at] == ref {
			delete(h.refs, at)
		}
	}
	cx.Effect(func() {
		a := anchor()
		drop()
		at = a
		h.refs[at] = ref
	})
	cx.Cleanup(drop)
}

func appendHeadings(out []Heading, blocks ...Block) []Heading {
	for _, b := range blocks {
		switch b := b.(type) {
		case Heading:
			out = append(out, b)
		case Blockquote:
			out = appendHeadings(out, b.Children...)
		case List:
			for _, it := range b.Items {
				out = appendHeadings(out, it.Children...)
			}
		case Details:
			out = appendHeadings(out, b.Children...)
		case Custom:
			out = appendHeadings(out, b.Children...)
		}
	}
	return out
}
