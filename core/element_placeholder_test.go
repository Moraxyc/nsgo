package core

import (
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// elementPlaceholderApp builds a view of count placeholder elements in a
// content element, inside a 300-point scroll view when scroll is true, or in a
// plain 300-point view when it is false. Each ask records its index and, unless
// releaseOnAsk names another index or releaseBefore names this one, inserts a
// 30-point row before the placeholder and releases it.
func elementPlaceholderApp(t *testing.T, count int, scroll bool,
	asked map[int]int, placeholders []*Element, releaseBefore map[int]bool, releaseOnAsk map[int]int, onAsk func()) func(cx *Scope) Node {
	return func(cx *Scope) Node {
		root := NewElement(cx, View{TestID: "root", Style: Style{Width: Pct(100), Height: Pt(300)}})
		var parent *Element
		if scroll {
			sc := NewElement(cx, Scroll{TestID: "scroll", Style: Style{Width: Pct(100), Height: Pt(300)}})
			parent = NewElement(cx, nil)
			sc.Insert(parent, nil)
			root.Insert(sc, nil)
		} else {
			parent = NewElement(cx, nil)
			root.Insert(parent, nil)
		}
		for i := range count {
			id := i
			var ph *Element
			ph = NewPlaceholder(cx, func() {
				asked[id]++
				if onAsk != nil {
					onAsk()
				}
				if other, ok := releaseOnAsk[id]; ok {
					placeholders[other].Release()
				}
				row := NewElement(cx, View{TestID: "row " + strconv.Itoa(id),
					Style: Style{Height: Pt(30), FlexShrink: NoShrink}})
				parent.Insert(row, ph)
				ph.Release()
			})
			placeholders[id] = ph
			parent.Insert(ph, nil)
			if releaseBefore[id] {
				ph.Release()
			}
		}
		return root
	}
}

func TestPlaceholderElementsInScrollAskOnlyNearTheViewport(t *testing.T) {
	const count = 1000
	asked := map[int]int{}
	placeholders := make([]*Element, count)
	h := newHost(t, Size{Width: 200, Height: 300}, elementPlaceholderApp(t, count, true, asked, placeholders, nil, nil, nil))
	h.commit()
	h.paced()
	if len(asked) == 0 || len(asked) > 40 {
		t.Fatalf("asked %d placeholders at mount, want only those near the viewport", len(asked))
	}
	for i := range 10 {
		if asked[i] == 0 {
			t.Fatalf("placeholder %d in sight was not asked", i)
		}
	}
	if asked[999] != 0 || asked[500] != 0 {
		t.Fatal("a placeholder far below the viewport was asked")
	}
	if got := placeholders[999].n.base.Height; got != Pt(30) {
		t.Fatalf("far placeholder height = %v, want 30 from the rows built beside it", got)
	}
	if !h.find("row 0").created {
		t.Fatal("the row inserted for placeholder 0 has no view")
	}

	askedBefore := len(asked)
	scrollTo(t, h, h.find("scroll").id, 9000)
	if asked[300] == 0 {
		t.Fatal("placeholder 300 near the scrolled viewport was not asked")
	}
	if len(asked) <= askedBefore {
		t.Fatal("scrolling asked no new placeholders")
	}
	if asked[999] != 0 {
		t.Fatal("placeholder 999 far below the scrolled viewport was asked")
	}
}

func TestPlaceholderElementsOutsideAScrollAllAskAtOnce(t *testing.T) {
	const count = 1000
	asked := map[int]int{}
	placeholders := make([]*Element, count)
	var counter *Signal[int]
	runs := 0
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		counter = NewSignal(cx, 0)
		cx.Effect(func() {
			counter.Get()
			runs++
		})
		return elementPlaceholderApp(t, count, false, asked, placeholders, nil, nil, func() {
			counter.Update(func(n int) int { return n + 1 })
		})(cx)
	})
	// The counter moves once per batch, so all 1000 asks in one batch
	// recompute the effect once.
	h.commit()
	h.paced()
	if len(asked) != count {
		t.Fatalf("asked %d placeholders outside a scroll view, want all %d", len(asked), count)
	}
	for i := range count {
		if asked[i] != 1 {
			t.Fatalf("placeholder %d asked %d times, want once", i, asked[i])
		}
	}
	if runs > 2 {
		t.Fatalf("effect ran %d times for one commit's asks, want at most twice", runs)
	}
	if !h.find("row 999").created {
		t.Fatal("the row inserted for placeholder 999 has no view")
	}
}

func TestReleasedPlaceholderElementIsNeverAsked(t *testing.T) {
	const count = 100
	asked := map[int]int{}
	placeholders := make([]*Element, count)
	releaseBefore := map[int]bool{2: true}
	releaseOnAsk := map[int]int{0: 1}
	h := newHost(t, Size{Width: 200, Height: 300},
		elementPlaceholderApp(t, count, true, asked, placeholders, releaseBefore, releaseOnAsk, nil))
	h.commit()
	h.paced()
	if asked[2] != 0 {
		t.Fatalf("placeholder 2, released before commit, asked %d times", asked[2])
	}
	if asked[0] != 1 {
		t.Fatalf("placeholder 0 asked %d times, want once", asked[0])
	}
	if asked[1] != 0 {
		t.Fatalf("placeholder 1, released by another ask before it was asked, asked %d times", asked[1])
	}
	if h.has("row 1") || h.has("row 2") {
		t.Fatal("a released placeholder built a row")
	}
	if !h.has("row 0") {
		t.Fatal("placeholder 0 did not build its row")
	}
}

func TestDetachedPlaceholderStillAsksAfterSetViewPacingOff(t *testing.T) {
	var parent, detached *Element
	asked := 0
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		root := NewElement(cx, View{Style: Style{Width: Pct(100), Height: Pt(300)}})
		sc := NewElement(cx, Scroll{TestID: "scroll", Style: Style{Width: Pct(100), Height: Pt(300)}})
		parent = NewElement(cx, nil)
		sc.Insert(parent, nil)
		root.Insert(sc, nil)
		detached = NewPlaceholder(cx, func() {
			asked++
			row := NewElement(cx, View{TestID: "late row", Style: Style{Height: Pt(30), FlexShrink: NoShrink}})
			parent.Insert(row, detached)
			detached.Release()
		})
		return root
	})
	h.commit()
	// Turning pacing off while the placeholder is still detached must not
	// mark it asked before it enters the tree.
	h.tree.SetViewPacing(false)
	h.commit()
	if asked != 0 {
		t.Fatalf("detached placeholder asked %d times before insertion, want 0", asked)
	}
	parent.Insert(detached, nil)
	h.commit()
	if asked != 1 {
		t.Fatalf("placeholder asked %d times after insertion, want 1", asked)
	}
	if !h.has("late row") || !h.find("late row").created {
		t.Fatal("inserted placeholder did not materialize its row")
	}
}

func TestReentrantPlaceholderAskDoesNotCorruptQueue(t *testing.T) {
	asked := map[int]int{}
	var hostRef *Tree
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		root := NewElement(cx, View{Style: Style{Width: Pct(100), Height: Pt(300)}})
		sc := NewElement(cx, Scroll{TestID: "scroll", Style: Style{Width: Pct(100), Height: Pt(300)}})
		parent := NewElement(cx, nil)
		sc.Insert(parent, nil)
		root.Insert(sc, nil)
		for i := range 60 {
			id := i
			var ph *Element
			ph = NewPlaceholder(cx, func() {
				asked[id]++
				if id == 0 && hostRef != nil {
					// Re-entrantly disable pacing while flushing placeholder asks.
					hostRef.SetViewPacing(false)
				}
				row := NewElement(cx, View{TestID: "row " + strconv.Itoa(id), Style: Style{Height: Pt(30), FlexShrink: NoShrink}})
				parent.Insert(row, ph)
				ph.Release()
			})
			parent.Insert(ph, nil)
		}
		return root
	})
	hostRef = h.tree
	h.commit()
	h.paced()
	for i := range 60 {
		if asked[i] != 1 {
			t.Fatalf("placeholder %d asked %d times, want 1", i, asked[i])
		}
		if !h.has("row " + strconv.Itoa(i)) {
			t.Fatalf("row %d was not built", i)
		}
	}
}

func TestPlaceholderElementsInNonVerticalParentMaterializeEagerly(t *testing.T) {
	cases := []struct {
		name       string
		horizontal bool
		direct     bool
		style      Style
		rowPos     Position
	}{
		{name: "HorizontalScrollDirect", horizontal: true, direct: true},
		{name: "HorizontalScrollRegion", horizontal: true},
		{name: "DirectionRow", style: Style{Direction: Row}},
		{name: "DirectionRowReverse", style: Style{Direction: RowReverse}},
		{name: "DirectionColumnReverse", style: Style{Direction: ColumnReverse}},
		{name: "Wrap", style: Style{Direction: Column, Wrap: Wrap, Height: Pt(300)}},
		{name: "WrapReverse", style: Style{Direction: Column, Wrap: WrapReverse, Height: Pt(300)}},
		{name: "DisplayGrid", style: Style{Display: DisplayGrid}},
		{name: "RowByDefault", style: Style{RowByDefault: true}},
		{name: "OutOfFlowRow", rowPos: Absolute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const count = 60
			asked := map[int]int{}
			h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
				root := NewElement(cx, View{Style: Style{Width: Pt(300), Height: Pt(300)}})
				sc := NewElement(cx, Scroll{
					TestID:     "scroll",
					Horizontal: tc.horizontal,
					Style:      Style{Width: Pt(300), Height: Pt(300)},
				})
				var parent *Element
				switch {
				case tc.direct:
					parent = sc
				case tc.horizontal || tc.rowPos != 0:
					parent = NewElement(cx, nil)
					sc.Insert(parent, nil)
				default:
					parent = NewElement(cx, View{Style: tc.style})
					sc.Insert(parent, nil)
				}
				root.Insert(sc, nil)
				for i := range count {
					id := i
					if id < 32 {
						row := NewElement(cx, View{
							TestID: "row " + strconv.Itoa(id),
							Style:  Style{Width: Pt(30), Height: Pt(30), FlexShrink: NoShrink, Position: tc.rowPos},
						})
						parent.Insert(row, nil)
						continue
					}
					var ph *Element
					ph = NewPlaceholder(cx, func() {
						asked[id]++
						row := NewElement(cx, View{
							TestID: "row " + strconv.Itoa(id),
							Style:  Style{Width: Pt(30), Height: Pt(30), FlexShrink: NoShrink, Position: tc.rowPos},
						})
						parent.Insert(row, ph)
						ph.Release()
					})
					parent.Insert(ph, nil)
				}
				return root
			})
			h.commit()
			h.paced()
			for i := range count {
				if !h.has("row " + strconv.Itoa(i)) {
					t.Fatalf("%s: row %d was not built eagerly", tc.name, i)
				}
				if i >= 32 && asked[i] != 1 {
					t.Fatalf("%s: placeholder %d asked %d times, want 1", tc.name, i, asked[i])
				}
			}
		})
	}
}

func TestPlaceholderElementsInHorizontalScrollWithInitialOffsetEmitContentBeforeScrollTo(t *testing.T) {
	const (
		total        = 71
		eagerRows    = 32
		pageW        = Points(400)
		initialIndex = 69
	)
	asked := 0
	h := newHost(t, Size{Width: pageW, Height: 600}, func(cx *Scope) Node {
		sc := NewElement(cx, Scroll{
			TestID:        "pager",
			Horizontal:    true,
			Behavior:      ScrollBehavior{Paging: true},
			ContentOffset: Point{X: Points(initialIndex) * pageW, Y: 0},
			Style:         Style{Width: Pt(pageW), Height: Pt(600)},
		})
		for i := range total {
			id := i
			if id < eagerRows {
				slide := NewElement(cx, View{
					TestID: "slide " + strconv.Itoa(id),
					Style:  Style{Width: Pt(pageW), Height: Pt(600), FlexShrink: NoShrink},
				})
				sc.Insert(slide, nil)
				continue
			}
			var ph *Element
			ph = NewPlaceholder(cx, func() {
				asked++
				slide := NewElement(cx, View{
					TestID: "slide " + strconv.Itoa(id),
					Style:  Style{Width: Pt(pageW), Height: Pt(600), FlexShrink: NoShrink},
				})
				sc.Insert(slide, ph)
				ph.Release()
			})
			sc.Insert(ph, nil)
		}
		return sc
	})
	batch := h.commit()
	h.paced()

	if asked != total-eagerRows {
		t.Fatalf("asked = %d, want %d", asked, total-eagerRows)
	}
	scrollID := h.find("pager").id
	wantWidth := Points(total) * pageW
	wantX := Points(initialIndex) * pageW
	var contentAtScrollTo Points
	sawScrollTo := false
	for _, it := range batch.Items {
		if it.ID != scrollID {
			continue
		}
		switch it.Kind {
		case driver.ItemScrollContent:
			contentAtScrollTo = it.Size.Width
		case driver.ItemScrollTo:
			sawScrollTo = true
			if it.Point.X != wantX {
				t.Fatalf("ItemScrollTo.X = %v, want %v", it.Point.X, wantX)
			}
			if contentAtScrollTo < wantWidth {
				t.Fatalf("ItemScrollTo emitted with content width %v < %v; platform would clamp offset", contentAtScrollTo, wantWidth)
			}
		}
	}
	if !sawScrollTo {
		t.Fatal("missing ItemScrollTo in initial commit batch")
	}
	if got := h.find("pager").scroll.content.Width; got != wantWidth {
		t.Fatalf("final scroll content width = %v, want %v", got, wantWidth)
	}
}

func TestPlaceholderElementsSwitchToRowMaterializesRemaining(t *testing.T) {
	const count = 60
	var parent *Element
	asked := map[int]int{}
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		root := NewElement(cx, View{Style: Style{Width: Pt(300), Height: Pt(300)}})
		sc := NewElement(cx, Scroll{TestID: "scroll", Style: Style{Width: Pt(300), Height: Pt(300)}})
		parent = NewElement(cx, View{Style: Style{Direction: Column, FlexShrink: NoShrink}})
		sc.Insert(parent, nil)
		root.Insert(sc, nil)
		for i := range count {
			id := i
			if id < 32 {
				row := NewElement(cx, View{
					TestID: "row " + strconv.Itoa(id),
					Style:  Style{Width: Pt(30), Height: Pt(30), FlexShrink: NoShrink},
				})
				parent.Insert(row, nil)
				continue
			}
			var ph *Element
			ph = NewPlaceholder(cx, func() {
				asked[id]++
				row := NewElement(cx, View{
					TestID: "row " + strconv.Itoa(id),
					Style:  Style{Width: Pt(30), Height: Pt(30), FlexShrink: NoShrink},
				})
				parent.Insert(row, ph)
				ph.Release()
			})
			parent.Insert(ph, nil)
		}
		return root
	})
	h.commit()
	h.paced()
	if h.has("row 59") {
		t.Fatal("row 59 should start as a placeholder while parent is a column")
	}
	parent.Set(View{Style: Style{Direction: Row, FlexShrink: NoShrink}})
	h.commit()
	h.paced()
	if !h.has("row 59") || asked[59] != 1 {
		t.Fatalf("row 59 was not materialized after parent switched to DirectionRow (asked=%d)", asked[59])
	}
}

func TestVerticalScrollInitialOffsetEmitsScrollToAfterPlaceholderReflow(t *testing.T) {
	const (
		total        = 71
		rowH         = Points(200)
		initialIndex = 69
	)
	h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
		return Scroll{
			TestID:        "scroll",
			ContentOffset: Point{Y: Points(initialIndex) * rowH},
			Style:         Style{Width: Pt(300), Height: Pt(400)},
			Children: []Node{
				Each(func() []int { return eachItems(total) }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
					return View{
						TestID: "row " + strconv.Itoa(item()),
						Style:  Style{Height: Pt(rowH), FlexShrink: NoShrink},
					}
				}),
			},
		}
	})
	batch := h.commit()
	h.paced()

	scrollID := h.find("scroll").id
	wantY := Points(initialIndex) * rowH
	wantHeight := Points(total) * rowH
	var contentHeightAtScrollTo Points
	sawScrollTo := false
	for _, it := range batch.Items {
		if it.ID != scrollID {
			continue
		}
		switch it.Kind {
		case driver.ItemScrollContent:
			contentHeightAtScrollTo = it.Size.Height
		case driver.ItemScrollTo:
			sawScrollTo = true
			if it.Point.Y != wantY {
				t.Fatalf("ItemScrollTo.Y = %v, want %v", it.Point.Y, wantY)
			}
			if contentHeightAtScrollTo < wantHeight {
				t.Fatalf("ItemScrollTo emitted with content height %v < %v; platform would clamp offset", contentHeightAtScrollTo, wantHeight)
			}
		}
	}
	if !sawScrollTo {
		t.Fatal("missing ItemScrollTo in initial commit batch")
	}
}
