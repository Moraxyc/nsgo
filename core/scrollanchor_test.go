package core_test

import (
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// anchorStage is a scroll view of 40-point rows, 8 points into its content, keyed so rows keep their views as others come before them.
type anchorStage struct {
	app  *nsgotest.App
	rows *core.Signal[[]int]
	ref  *core.Ref
	refs map[int]*core.Ref
}

func startAnchorStage(t *testing.T, anchored bool) *anchorStage {
	t.Helper()
	return startAnchorStageWith(t, anchored, core.ScrollBehavior{})
}

func startAnchorStageWith(t *testing.T, anchored bool, behavior core.ScrollBehavior) *anchorStage {
	t.Helper()
	return startAnchorStageOptions(t, anchored, false, behavior)
}

func startAnchorStageOptions(t *testing.T, anchored, pastStart bool, behavior core.ScrollBehavior) *anchorStage {
	t.Helper()
	s := &anchorStage{ref: &core.Ref{}, refs: map[int]*core.Ref{}}
	s.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		first := make([]int, 30)
		for i := range first {
			first[i] = 100 + i
		}
		s.rows = core.NewSignalFunc(cx, first, nil)
		return core.Scroll{TestID: "page", Ref: s.ref, AnchorContent: anchored, AnchorContentPastStart: pastStart, Behavior: behavior, Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
			// The rows stand in a column inside the padding, as a transcript's turns do.
			core.View{Style: core.Style{Padding: core.All(8)}, Children: []core.Node{core.View{Children: []core.Node{
				core.Each(s.rows.Get, func(n int) int { return n }, func(cx *core.Scope, n func() int, _ func() int) core.Node {
					ref := &core.Ref{}
					s.refs[n()] = ref
					return core.View{Ref: ref, TestID: "row-" + strconv.Itoa(n()), Style: core.Style{Height: core.Pt(40)}}
				}),
			}}}},
		}}
	}, nsgotest.Size(300, 400))
	return s
}

// prepend puts n rows before the first.
func (s *anchorStage) prepend(n int) {
	s.app.Post(func() {
		s.rows.Update(func(rows []int) []int {
			older := make([]int, 0, n+len(rows))
			for i := n; i > 0; i-- {
				older = append(older, rows[0]-i)
			}
			return append(older, rows...)
		})
	})
	s.app.Settle()
}

// Rows prepended above the viewport leave the row read in place, and leave it to move without AnchorContent.
func TestScrollAnchorContentKeepsTheVisibleRow(t *testing.T) {
	s := startAnchorStage(t, true)
	s.app.Scroll("id:page", 500)
	before := s.app.Find("id:row-112").WindowFrame()
	s.prepend(5)
	if got := s.app.Find("id:row-112").WindowFrame(); got.Origin.Y != before.Origin.Y {
		t.Fatalf("row 112 moved from %v to %v as rows came before it", before.Origin.Y, got.Origin.Y)
	}
	if got := s.app.Find("id:page").Offset.Y; got != 700 {
		t.Fatalf("offset %v, want 700: 500 and the 200 points prepended", got)
	}

	plain := startAnchorStage(t, false)
	plain.app.Scroll("id:page", 500)
	plain.prepend(5)
	if got := plain.app.Find("id:page").Offset.Y; got != 500 {
		t.Fatalf("without AnchorContent the offset moved to %v", got)
	}
}

// Rows removed above the viewport and rows added after it leave the row read in place too.
func TestScrollAnchorContentFollowsRemovalsAndIgnoresGrowthBelow(t *testing.T) {
	s := startAnchorStage(t, true)
	s.app.Scroll("id:page", 500)
	before := s.app.Find("id:row-112").WindowFrame()
	s.app.Post(func() { s.rows.Update(func(rows []int) []int { return append(rows[3:], 200, 201) }) })
	s.app.Settle()
	if got := s.app.Find("id:row-112").WindowFrame(); got.Origin.Y != before.Origin.Y {
		t.Fatalf("row 112 moved from %v to %v", before.Origin.Y, got.Origin.Y)
	}
	if got := s.app.Find("id:page").Offset.Y; got != 380 {
		t.Fatalf("offset %v, want 380", got)
	}
}

// A scroll to an offset in the same commit as the change decides where the view is.
func TestScrollAnchorContentYieldsToScrollTo(t *testing.T) {
	s := startAnchorStage(t, true)
	s.app.Scroll("id:page", 500)
	s.app.Post(func() {
		s.rows.Update(func(rows []int) []int { return append([]int{1, 2, 3}, rows...) })
		s.ref.ScrollTo(core.Point{Y: 40}, false)
	})
	s.app.Settle()
	if got := s.app.Find("id:page").Offset.Y; got != 40 {
		t.Fatalf("offset %v, want the 40 scrolled to", got)
	}
}

// At the start, before the column's place past the content's padding or, scrolled to a negative offset, in the scroll view's inset, rows prepended in a commit, which have no frame yet as it begins, leave the row read in place.
func TestScrollAnchorContentAtTheStartPassesOverNewRows(t *testing.T) {
	for _, tc := range []struct {
		name  string
		inset core.Points
	}{{"padding", 0}, {"inset", 30}} {
		t.Run(tc.name, func(t *testing.T) {
			s := startAnchorStageWith(t, true, core.ScrollBehavior{ContentInset: core.Edges{Top: tc.inset}})
			s.ref.ScrollTo(core.Point{Y: -tc.inset}, false)
			s.app.Settle()
			start := s.app.Find("id:page").Offset.Y
			before := s.app.Find("id:row-100").WindowFrame()
			s.prepend(5)
			if got := s.app.Find("id:row-100").WindowFrame(); got.Origin.Y != before.Origin.Y {
				t.Fatalf("row 100 moved from %v to %v as rows came before it at offset %v", before.Origin.Y, got.Origin.Y, start)
			}
			if got := s.app.Find("id:page").Offset.Y; got != start+200 {
				t.Fatalf("offset %v, want %v and the 200 points prepended", got, start)
			}
		})
	}
}

// With AnchorContentPastStart, rows added above a view resting at its start
// stay below the viewport's start and the new row shows.
func TestScrollAnchorContentPastStartKeepsTheStart(t *testing.T) {
	t.Run("top", func(t *testing.T) {
		var rows *core.Signal[[]int]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			initial := make([]int, 21)
			for i := range initial {
				initial[i] = 100 + i
			}
			rows = core.NewSignalFunc(cx, initial, nil)
			return core.Scroll{TestID: "page", AnchorContent: true, AnchorContentPastStart: true, Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
				core.Each(rows.Get, func(n int) int { return n }, func(_ *core.Scope, n func() int, _ func() int) core.Node {
					return core.View{TestID: "row-" + strconv.Itoa(n()), Style: core.Style{Height: core.Pt(50)}}
				}),
			}}
		}, nsgotest.Size(300, 400))
		rows.Set(append([]int{99}, rows.Get()...))
		app.Settle()
		if got := app.Find("id:page").Offset.Y; got != 0 {
			t.Fatalf("offset %v, want 0", got)
		}
		if got, page := app.Find("id:row-99").WindowFrame().Origin.Y, app.Find("id:page").WindowFrame().Origin.Y; got != page {
			t.Fatalf("new row at %v, want the viewport's start %v", got, page)
		}
	})

	t.Run("inset", func(t *testing.T) {
		s := startAnchorStageOptions(t, true, true, core.ScrollBehavior{ContentInset: core.Edges{Top: 30}})
		s.ref.ScrollTo(core.Point{Y: -30}, false)
		s.app.Settle()
		start := s.app.Find("id:page").Offset.Y
		before := s.app.Find("id:row-100").WindowFrame().Origin.Y
		s.prepend(5)
		if got := s.app.Find("id:page").Offset.Y; got != start {
			t.Fatalf("offset %v, want the start %v", got, start)
		}
		if got := s.app.Find("id:row-95").WindowFrame().Origin.Y; got != before {
			t.Fatalf("new row at %v, want row 100's place %v", got, before)
		}
	})
}

// With AnchorContentPastStart at any other offset, the first row showing
// stays in place as it does without it.
func TestScrollAnchorContentPastStartAnchorsPastTheStart(t *testing.T) {
	s := startAnchorStageOptions(t, true, true, core.ScrollBehavior{})
	s.app.Scroll("id:page", 500)
	before := s.app.Find("id:row-112").WindowFrame()
	s.prepend(5)
	if got := s.app.Find("id:row-112").WindowFrame(); got.Origin.Y != before.Origin.Y {
		t.Fatalf("row 112 moved from %v to %v", before.Origin.Y, got.Origin.Y)
	}
	if got := s.app.Find("id:page").Offset.Y; got != 700 {
		t.Fatalf("offset %v, want 700", got)
	}
}

// A Reveal in the same commit as the change decides where the view is, even when it lands at the offset the scroll view already has and so scrolls nothing.
func TestScrollAnchorContentYieldsToReveal(t *testing.T) {
	s := startAnchorStage(t, true)
	s.app.Scroll("id:page", 488)
	s.app.Post(func() {
		// Row 109 comes to 488, where row 112 is now.
		s.rows.Update(func(rows []int) []int { return append([]int{1, 2, 3}, rows...) })
		s.refs[109].Reveal(core.RevealOptions{Vertical: core.ScrollAlignStart})
	})
	s.app.Settle()
	if got := s.app.Find("id:page").Offset.Y; got != 488 {
		t.Fatalf("offset %v, want the 488 revealed at", got)
	}
	if page, row := s.app.Find("id:page").WindowFrame(), s.app.Find("id:row-109").WindowFrame(); row.Origin.Y != page.Origin.Y {
		t.Fatalf("revealed row 109 at %v, want at the viewport's start %v", row.Origin.Y, page.Origin.Y)
	}
}

// At a fractional pixel ratio, where rounded frames are thirds of a point, the anchor's place in nested rows sums to the same float32 wherever it is read, so a scroll that moves nothing comes to rest instead of nudging itself by the last bit every round.
func TestScrollAnchorContentRestsAtAFractionalPixelRatio(t *testing.T) {
	var scrolls atomic.Int32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rows := make([]core.Node, 40)
		for i := range rows {
			rows[i] = core.View{Style: core.Style{Padding: core.Edges{Top: 2.5, Bottom: 2.5}}, Children: []core.Node{
				core.View{Style: core.Style{Padding: core.Edges{Top: 1.5, Bottom: 1.5}}, Children: []core.Node{
					core.View{Style: core.Style{Height: core.Pt(33.5)}},
				}},
			}}
		}
		return core.Scroll{TestID: "page", AnchorContent: true, Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)},
			OnScroll: func(core.ScrollEvent) { scrolls.Add(1) },
			Children: []core.Node{core.View{Style: core.Style{Padding: core.Edges{Top: 3.5}}, Children: rows}},
		}
	}, nsgotest.Size(300, 400), nsgotest.Environment(core.Environment{PixelRatio: 1.5}))
	app.Scroll("id:page", 450)
	if got := app.Find("id:page").Offset.Y; got != 450 {
		t.Fatalf("offset %v, want the 450 scrolled to", got)
	}
	scrolls.Store(0)
	app.Settle()
	if n := scrolls.Load(); n != 0 {
		t.Fatalf("the scroll view scrolled itself %d times at rest", n)
	}
}

// A row that comes before the first in content shorter than the viewport shows: the anchoring does not scroll past the content.
func TestScrollAnchorContentShorterThanTheViewport(t *testing.T) {
	var rows *core.Signal[[]int]
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rows = core.NewSignalFunc(cx, []int{2, 3}, nil)
		return core.Scroll{TestID: "page", AnchorContent: true, Style: core.Style{Height: core.Pt(250)}, Children: []core.Node{
			core.Each(rows.Get, func(n int) int { return n }, func(_ *core.Scope, n func() int, _ func() int) core.Node {
				return core.View{TestID: "row-" + strconv.Itoa(n()), Style: core.Style{Height: core.Pt(40)}}
			}),
		}}
	}, nsgotest.Size(300, 400))
	rows.Set([]int{1, 2, 3})
	a.Settle()
	if got := a.Find("id:page").Offset.Y; got != 0 {
		t.Errorf("offset %v, want 0", got)
	}
	if got := a.Find("id:row-1").WindowFrame().Origin.Y; got != 0 {
		t.Errorf("the new row is at %v, want 0", got)
	}
}

// An app's ScrollBy in the turn rows are prepended adds to the anchoring scroll.
func TestScrollByAddsToAnchoring(t *testing.T) {
	s := startAnchorStage(t, true)
	s.app.Scroll("id:page", 500)
	s.app.Post(func() {
		s.ref.ScrollBy(core.Point{Y: 10})
		s.rows.Update(func(rows []int) []int { return append([]int{rows[0] - 1}, rows...) })
	})
	s.app.Settle()
	if got := s.app.Find("id:page").Offset.Y; got != 550 {
		t.Fatalf("offset %v, want 550: 500, the 40 points prepended and the app's 10", got)
	}
}

// At the start, with the viewport showing only the padding that stands for rows not mounted yet, as a virtual list's does, rows mounted in its place leave the offset alone, however their heights differ from it: the first row past it is out of view, so nothing the reader sees moves.
func TestScrollAnchorContentIgnoresAViewOutOfView(t *testing.T) {
	var rows *core.Signal[[]int]
	var spacer *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		first := make([]int, 20)
		for i := range first {
			first[i] = 100 + i
		}
		rows = core.NewSignalFunc(cx, first, nil)
		spacer = core.NewSignal(cx, core.Points(994))
		return core.Scroll{TestID: "page", AnchorContent: true, Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
			core.View{StyleFunc: func() core.Style { return core.Style{Padding: core.Edges{Top: spacer.Get()}} }, Children: []core.Node{
				core.Each(rows.Get, func(n int) int { return n }, func(cx *core.Scope, n func() int, _ func() int) core.Node {
					return core.View{TestID: "row-" + strconv.Itoa(n()), Style: core.Style{Height: core.Pt(40)}}
				}),
			}},
		}}
	}, nsgotest.Size(300, 400))

	// The 25 rows mounted in the padding's place are 6 points taller than it.
	app.Post(func() {
		spacer.Set(0)
		rows.Update(func(rows []int) []int {
			older := make([]int, 0, 25+len(rows))
			for i := 25; i > 0; i-- {
				older = append(older, rows[0]-i)
			}
			return append(older, rows...)
		})
	})
	app.Settle()
	if got := app.Find("id:page").Offset.Y; got != 0 {
		t.Fatalf("offset %v, want 0: no row was in view to anchor on", got)
	}
}

func TestNoScrollAnchorSkipsTopHeaderOnPrepend(t *testing.T) {
	var rows *core.Signal[[]int]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		initial := make([]int, 20)
		for i := range initial {
			initial[i] = 100 + i
		}
		rows = core.NewSignalFunc(cx, initial, nil)
		return core.Scroll{
			TestID:        "page",
			AnchorContent: true,
			Style:         core.Style{Width: core.Pt(300), Height: core.Pt(400)},
			Children: []core.Node{
				core.View{
					NoScrollAnchor: true,
					Style:          core.Style{Height: core.Pt(44)},
				},
				core.Each(rows.Get, func(n int) int { return n }, func(cx *core.Scope, n func() int, _ func() int) core.Node {
					return core.View{TestID: "row-" + strconv.Itoa(n()), Style: core.Style{Height: core.Pt(40)}}
				}),
			},
		}
	}, nsgotest.Size(300, 400))

	// At scrollY == 0, prepending 5 rows (200pt) below the NoScrollAnchor header
	// must anchor on row-100 and shift scrollY by +200pt.
	cur := rows.Get()
	next := append([]int{95, 96, 97, 98, 99}, cur...)
	rows.Set(next)
	app.Settle()
	if got := app.Find("id:page").Offset.Y; got != 200 {
		t.Fatalf("offset after prepend at Y=0 = %v, want 200", got)
	}
}
