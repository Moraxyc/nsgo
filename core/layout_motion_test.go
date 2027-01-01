package core

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestLayoutAnimationItems checks which items of a commit a layout animation gives what: Create goes to the top view of an added subtree, Delete to that of a deleted one, Update to frames of views that stay and to matches, and nothing to the views inside, those a match replaces, or modals.
func TestLayoutAnimationItems(t *testing.T) {
	create := &LayoutTransition{Curve: LayoutLinear, Duration: 100 * time.Millisecond}
	update := &LayoutTransition{Curve: LayoutLinear, Duration: 200 * time.Millisecond}
	leave := &LayoutTransition{Curve: LayoutLinear, Duration: 300 * time.Millisecond}
	box := func(id, match string, height Points, children ...Node) Node {
		return View{TestID: id, MatchID: match, Style: Style{Height: Pt(height), FlexShrink: NoShrink}, Children: children}
	}
	for _, reduced := range []bool{false, true} {
		all := &Ref{}
		var on *Signal[bool]
		h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
			on = NewSignal(cx, false)
			show := func(when bool, n Node) Node {
				return Show{When: func() bool { return on.Get() == when }, Then: func(*Scope) Node { return n }}
			}
			return View{Ref: all, Children: []Node{
				show(false, box("old", "", 20, box("old child", "", 10))),
				show(false, box("source", "hero", 20)),
				show(false, Modal{Children: []Node{box("old dialog", "", 10)}}),
				show(true, box("new", "", 30, box("new child", "", 10))),
				show(true, box("target", "hero", 40)),
				show(true, Modal{Children: []Node{box("new dialog", "", 10)}}),
				box("stays", "", 50),
			}}
		})
		h.commit()
		ids := map[string]NodeID{}
		note := func() {
			for _, n := range h.tree.nodes {
				if n != nil && !n.deleted && n.props.TestID != "" {
					ids[n.props.TestID] = n.id
				}
			}
		}
		note()
		var modals []NodeID
		for _, n := range h.tree.nodes {
			if n != nil && !n.deleted && n.kind == driver.KindModal {
				modals = append(modals, n.id)
			}
		}
		if reduced {
			h.tree.SetEnvironment(Environment{ReduceMotion: true})
			h.commit()
		}
		all.AnimateLayout(LayoutAnimation{Create: create, Update: update, Delete: leave})
		on.Set(true)
		b := h.commit()
		gone := map[string]NodeID{"old": ids["old"], "old child": ids["old child"], "source": ids["source"]}
		note()
		type want struct {
			kind driver.ItemKind
			id   NodeID
			tr   *LayoutTransition
		}
		wants := []want{
			{driver.ItemDelete, gone["old"], leave},
			{driver.ItemDelete, gone["source"], nil},
			{driver.ItemInsert, ids["new"], create},
			{driver.ItemInsert, ids["new child"], nil},
			{driver.ItemInsert, ids["target"], create},
			{driver.ItemMatch, ids["target"], update},
			{driver.ItemFrame, ids["new"], nil},
			{driver.ItemFrame, ids["target"], nil},
			{driver.ItemFrame, ids["stays"], update},
		}
		for _, w := range wants {
			i := slices.IndexFunc(b.Items, func(it driver.MountItem) bool { return it.Kind == w.kind && it.ID == w.id })
			if i < 0 {
				t.Errorf("reduced %v: no item %d of view %d", reduced, w.kind, w.id)
				continue
			}
			tr := w.tr
			if reduced {
				tr = nil
			}
			if got := b.Items[i].Transition(); got == nil != (tr == nil) || got != nil && *got != *tr {
				t.Errorf("reduced %v: item %d of view %d animates on %+v, want %+v", reduced, w.kind, w.id, got, tr)
			}
		}
		for i := range b.Items {
			it := &b.Items[i]
			if it.Transition() == nil {
				continue
			}
			if n := h.tree.node(it.ID); slices.Contains(modals, it.ID) && it.Kind == driver.ItemDelete || n != nil && n.kind == driver.KindModal && it.Kind != driver.ItemDelete {
				t.Errorf("modal %d animates on %+v", it.ID, it.Transition())
			}
			if it.Kind == driver.ItemDelete && it.ID == gone["old child"] {
				t.Error("a view inside the deleted subtree leaves on its own")
			}
		}
	}
}
