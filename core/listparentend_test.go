package core

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// parentList is a list of 60 rows of 40 points, each estimated at estimate, under a header of 48 points and before tail points of other content in one scroll view 800 points high.
func parentList(t *testing.T, ref *Ref, estimate, tail Points) *host {
	return newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node {
		return Scroll{TestID: "scroll", Style: Style{Height: Pt(800)}, Children: []Node{
			View{Style: Style{Height: Pt(48), FlexShrink: NoShrink}},
			List{Ref: ref, Viewport: ListViewportParent, Count: func() int { return 60 }, EstimatedSize: estimate,
				Row: func(_ *Scope, r ListRow) Node {
					return View{TestID: fmt.Sprint("row ", r.Index()), Style: Style{Height: Pt(40)}}
				}},
			View{Style: Style{Height: Pt(tail), FlexShrink: NoShrink}},
		}}
	})
}

// parentScroller is the scroll view of parentList: it takes a commit's items in their order, so a scroll stops at the end of the content the view has by then, and content that shrinks takes the view back with it.
type parentScroller struct {
	animatedScroller
	limit Points
}

func (p *parentScroller) take(b *driver.MountBatch, id NodeID) {
	for i := range b.Items {
		if it := &b.Items[i]; it.ID == id && it.Kind == driver.ItemScrollContent {
			p.limit = max(it.Size.Height-800, 0)
		}
		p.apply(&driver.MountBatch{Items: b.Items[i : i+1]}, id, p.limit)
		if !p.gliding {
			p.offset = min(max(p.offset, 0), p.limit)
		}
	}
}

// settleParentList has p take what the commits send until nothing moves, calling each frame.
func settleParentList(h *host, p *parentScroller, each func(frame int) bool) {
	scroll := h.find("scroll")
	for frame := range 200 {
		b := h.commit()
		p.take(b, scroll.id)
		if each != nil && !each(frame) {
			return
		}
		if p.gliding {
			p.step(h, scroll.id)
		} else {
			h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scroll.id, Point: Point{Y: p.offset}, Count: p.applied})
		}
		h.drain()
	}
}

// lastRowEnd is how far into the viewport the last row ends, or NaN when it is not there.
func lastRowEnd(h *host) Points {
	for _, n := range h.tree.nodes {
		if n == nil || n.deleted || n.list == nil {
			continue
		}
		if c := n.list.byIndex[59]; c != nil {
			return h.tree.surfaceBounds(c.node).Origin.Y + c.node.frame.Size.Height
		}
	}
	return nan
}

// ScrollToEnd of a list in its parent's viewport ends at the end of its rows, however far the estimate is from their size: the view's content was laid out with the estimates, and grows or shrinks as the rows on the way are measured (#7527).
func TestParentViewportListScrollsToItsMeasuredEnd(t *testing.T) {
	easeOut := func(t float64) float64 { return 1 - (1-t)*(1-t)*(1-t) }
	for _, estimate := range []Points{10, 25, 40, 80, 200} {
		for _, tail := range []Points{0, 200, 1500} {
			for _, animated := range []bool{false, true} {
				t.Run(fmt.Sprintf("estimate %v tail %v animated %v", estimate, tail, animated), func(t *testing.T) {
					var ref Ref
					h := parentList(t, &ref, estimate, tail)
					p := parentScroller{frames: 18, curve: easeOut}
					settleParentList(h, &p, nil)
					ref.ScrollToEnd(animated)
					settleParentList(h, &p, nil)
					if got := lastRowEnd(h); !(abs32(got-800) <= 1) {
						t.Errorf("the last row ends %v into the viewport, want its end at 800 (offset %v of %v)", got, p.offset, h.find("scroll").scroll.content.Height)
					}
				})
			}
		}
	}
}

// A drag takes a list in its parent's viewport off its way to the end, and rows measured after it leave it where the user put it.
func TestParentViewportListScrollToEndStopsForADrag(t *testing.T) {
	easeOut := func(t float64) float64 { return 1 - (1-t)*(1-t)*(1-t) }
	var ref Ref
	h := parentList(t, &ref, 25, 0)
	p := parentScroller{frames: 18, curve: easeOut}
	settleParentList(h, &p, nil)
	ref.ScrollToEnd(true)
	scroll := h.find("scroll")
	settleParentList(h, &p, func(frame int) bool { return frame < 4 })
	p.gliding = false
	p.offset = 300
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollDragStart, ID: scroll.id, Point: Point{Y: p.offset}, Count: p.applied})
	settleParentList(h, &p, func(int) bool {
		if p.gliding {
			t.Fatal("the list took the view on to its end after the drag")
		}
		return true
	})
	if p.offset > 600 {
		t.Errorf("the view came to rest at %v, away from where the drag put it at 300", p.offset)
	}
}
