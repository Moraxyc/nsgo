package core

import (
	"slices"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// eachRowNode is a 30-point row of a test Each, with one text.
func eachRowNode(i int) Node {
	id := strconv.Itoa(i)
	return View{TestID: "row " + id, Style: Style{Height: Pt(30), FlexShrink: NoShrink},
		Children: []Node{Text{TestID: "text " + id, Content: "row " + id}}}
}

// eachScrollApp builds a 300-point scroll view of one Each over items,
// calling built for each key whose row renders.
func eachScrollApp(items func() []int, built func(int)) func(cx *Scope) Node {
	return func(cx *Scope) Node {
		return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
			Each(items, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
				i := item()
				if built != nil {
					built(i)
				}
				return eachRowNode(i)
			}),
		}}
	}
}

func eachItems(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func TestEagerRowsBuildPendingRowsAndLetNewOnesWaitAgain(t *testing.T) {
	var all *Signal[bool]
	var items *Signal[[]int]
	built := map[int]int{}
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		all = NewSignal(cx, false)
		items = NewSignalFunc(cx, eachItems(100), nil)
		ProvideEagerRows(cx, all.Get)
		return eachScrollApp(items.Get, func(i int) { built[i]++ })(cx)
	})
	h.commit()
	h.paced()
	if built[99] != 0 {
		t.Fatal("the last row was built before the query")
	}
	all.Set(true)
	h.commit()
	h.paced()
	if len(built) != 100 || built[0] != 1 || built[99] != 1 {
		t.Fatalf("expected each row once, got %v", built)
	}
	all.Set(false)
	items.Set(eachItems(200))
	h.commit()
	h.paced()
	if built[199] != 0 || built[0] != 1 {
		t.Fatal("new rows should wait again and the first row should keep its state")
	}
}

func TestEachInScrollBuildsOnlyRowsNearTheViewport(t *testing.T) {
	items := eachItems(1000)
	var built []int
	h := newHost(t, Size{Width: 200, Height: 300}, eachScrollApp(func() []int { return items }, func(i int) { built = append(built, i) }))
	h.commit()
	h.paced()
	if len(built) == 0 || len(built) > 40 {
		t.Fatalf("built %d rows at mount, want only the first rows near the viewport", len(built))
	}
	keys := map[int]bool{}
	for _, i := range built {
		keys[i] = true
	}
	for i := range 10 {
		if !keys[i] {
			t.Fatalf("row %d in sight was not built", i)
		}
	}
	if h.has("row 999") || h.has("row 500") {
		t.Fatal("a row far below the viewport was built")
	}
	if !h.find("row 0").created || !h.find("text 0").created {
		t.Fatal("row 0 in sight has no native view")
	}
}

func TestEachInScrollMatchesFullyBuiltRows(t *testing.T) {
	const count = 1000
	items := eachItems(count)
	lazy := newHost(t, Size{Width: 200, Height: 300}, eachScrollApp(func() []int { return items }, nil))
	lazy.commit()
	lazy.paced()
	full := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		rows := make([]Node, count)
		for i := range rows {
			rows[i] = eachRowNode(i)
		}
		return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: rows}
	})
	full.commit()
	full.paced()

	scrollTo(t, lazy, lazy.find("scroll").id, 6000)
	scrollTo(t, full, full.find("scroll").id, 6000)

	inSight := 0
	for i := range count {
		f := full.find("row " + strconv.Itoa(i))
		if f.frame.Origin.Y < 6300 && f.frame.Origin.Y+f.frame.Size.Height > 6000 {
			inSight++
			if !lazy.has("row " + strconv.Itoa(i)) {
				t.Fatalf("row %d in sight after scrolling was not built", i)
			}
		}
		if !lazy.has("row " + strconv.Itoa(i)) {
			continue
		}
		l := lazy.find("row " + strconv.Itoa(i))
		if l.frame != f.frame {
			t.Fatalf("row %d frame = %v, want %v", i, l.frame, f.frame)
		}
		if got, want := lazy.find("text "+strconv.Itoa(i)).text.content, full.find("text "+strconv.Itoa(i)).text.content; got != want {
			t.Fatalf("row %d text = %q, want %q", i, got, want)
		}
	}
	if inSight < 8 {
		t.Fatalf("only %d rows were in sight at y=6000", inSight)
	}
	if lazy.has("row 999") {
		t.Fatal("row 999, far below the viewport, was built after scrolling")
	}
	if lazy.has("row 0") && lazy.find("row 0").created {
		t.Fatal("row 0, far above the viewport, kept its native view")
	}
	if got, want := lazy.find("scroll").scroll.content.Height, full.find("scroll").scroll.content.Height; got != want {
		t.Fatalf("scroll content height = %v, want %v", got, want)
	}
}

func TestEachInScrollBuildsNearRowsAgainAfterFilteringToNone(t *testing.T) {
	items := eachItems(1000)
	var query *Signal[string]
	var built int
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		query = NewSignal(cx, "")
		return eachScrollApp(func() []int {
			if query.Get() != "" {
				return nil
			}
			return items
		}, func(int) { built++ })(cx)
	})
	h.commit()
	h.paced()
	if built == 0 || built > 40 {
		t.Fatalf("built %d rows at mount, want only the first rows near the viewport", built)
	}
	query.Set("z")
	h.commit()
	h.paced()
	if h.has("row 0") || h.has("row 999") {
		t.Fatal("rows stayed after the filter removed them")
	}
	built = 0
	query.Set("")
	h.commit()
	h.paced()
	if built == 0 || built > 40 {
		t.Fatalf("built %d rows after the filter came back, want only the first rows near the viewport", built)
	}
	if !h.has("row 0") || h.has("row 999") {
		t.Fatal("the rows near the viewport did not come back, or a far row was built")
	}
}

func TestEachInScrollShowsUpdatedItemsOfPendingRows(t *testing.T) {
	type item struct {
		key  int
		name string
	}
	list := make([]item, 200)
	for i := range list {
		list[i] = item{i, "first " + strconv.Itoa(i)}
	}
	var names *Signal[[]item]
	var scroll *Ref
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		names = NewSignalFunc(cx, list, nil)
		scroll = &Ref{}
		return Scroll{Ref: scroll, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
			Each(names.Get, func(it item) int { return it.key },
				func(cx *Scope, it func() item, _ func() int) Node {
					key := strconv.Itoa(it().key)
					return View{TestID: "row " + key, Style: Style{Height: Pt(30), FlexShrink: NoShrink},
						Children: []Node{Text{TestID: "text " + key, ContentFunc: func() string { return it().name }}}}
				}),
		}}
	})
	h.commit()
	h.paced()
	if h.has("row 150") {
		t.Fatal("row 150, far below the viewport, was built before scrolling to it")
	}
	changed := make([]item, 200)
	for i := range changed {
		changed[i] = item{i, "changed " + strconv.Itoa(i)}
	}
	names.Set(changed)
	h.commit()
	h.paced()
	scroll.ScrollTo(Point{Y: 150 * 30}, false)
	h.commit()
	h.paced()
	if !h.has("row 150") {
		t.Fatal("row 150 was not built after scrolling to it")
	}
	if got := h.find("text 150").text.content; got != "changed 150" {
		t.Fatalf("row 150 says %q, want changed 150", got)
	}
}

func TestEachInScrollKeepsMaterializedRowState(t *testing.T) {
	items := eachItems(200)
	var inputRef *Ref
	var label *Signal[string]
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
			Each(func() []int { return items }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
				i := item()
				switch i {
				case 0:
					inputRef = &Ref{}
					return View{TestID: "row 0", Style: Style{Height: Pt(30), FlexShrink: NoShrink}, Children: []Node{
						Input{TestID: "input 0", Ref: inputRef, Style: Style{Height: Pt(30)}},
					}}
				case 1:
					label = NewSignal(cx, "first")
					return View{TestID: "row 1", Style: Style{Height: Pt(30), FlexShrink: NoShrink}, Children: []Node{
						Text{TestID: "text 1", ContentFunc: label.Get},
					}}
				default:
					return eachRowNode(i)
				}
			}),
		}}
	})
	h.commit()
	h.paced()
	if !h.has("row 1") || !h.find("row 0").created || !h.find("input 0").created {
		t.Fatal("the rows near the viewport were not built")
	}
	inputRef.Focus()
	b := h.commit()
	h.paced()
	if command(b, driver.ItemFocus) == nil {
		t.Fatal("no focus command for the input")
	}
	input := h.find("input 0")
	h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: input.id})
	if h.tree.focus != input {
		t.Fatal("the input did not take the focus")
	}
	h.commit()
	h.paced()
	scroll := h.find("scroll")
	scrollTo(t, h, scroll.id, 3000)
	if !h.has("row 1") {
		t.Fatal("materialized row 1 was thrown away far from the viewport")
	}
	if h.find("row 1").created {
		t.Fatal("row 1 kept its native view far from the viewport")
	}
	label.Set("changed")
	h.commit()
	if h.find("text 1").text.content != "changed" {
		t.Fatal("the Go state of row 1 did not update while away")
	}
	if !h.find("row 0").created || !h.find("input 0").created {
		t.Fatal("the input's row was released far from the viewport")
	}
	if h.tree.focus != input || inputRef.n != input {
		t.Fatal("the input lost its focus or ref far from the viewport")
	}
	scrollTo(t, h, scroll.id, 0)
	if !h.find("row 1").created || !h.find("text 1").created {
		t.Fatal("row 1 was not made again at the top")
	}
	if got := h.find("text 1").text.content; got != "changed" {
		t.Fatalf("row 1 came back saying %q, want changed", got)
	}
	if !h.find("input 0").created || inputRef.n != input {
		t.Fatal("the input's row came back without its ref")
	}
}

func TestEachOutsideScrollBuildsEveryRow(t *testing.T) {
	items := eachItems(100)
	var built int
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		return View{TestID: "column", Style: Style{Height: Pt(300)}, Children: []Node{
			Each(func() []int { return items }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
				built++
				return eachRowNode(item())
			}),
		}}
	})
	h.commit()
	h.paced()
	if built != 100 {
		t.Fatalf("built %d rows outside a scroll view, want all 100", built)
	}
	for i := range 100 {
		if !h.has("row " + strconv.Itoa(i)) {
			t.Fatalf("row %d outside a scroll view was not built", i)
		}
	}
}

func TestEachInScrollBuildsEveryRowWhenPacingTurnsOff(t *testing.T) {
	items := eachItems(1000)
	h := newHost(t, Size{Width: 200, Height: 300}, eachScrollApp(func() []int { return items }, nil))
	h.commit()
	h.paced()
	h.tree.SetViewPacing(false)
	h.commit()
	h.paced()
	for _, id := range []string{"row 0", "row 500", "row 999"} {
		if !h.has(id) {
			t.Fatalf("%s was not built with pacing off", id)
		}
		if !h.find(id).created {
			t.Fatalf("%s has no view with pacing off", id)
		}
	}
}

func TestEachRowBuiltByCullingKeepsItsScrollView(t *testing.T) {
	var scroll *Ref
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		scroll = &Ref{}
		return Scroll{Ref: scroll, Style: Style{Height: Pt(300)}, Children: []Node{
			Each(func() []int { return eachItems(200) }, func(i int) int { return i },
				func(cx *Scope, item func() int, _ func() int) Node {
					id := strconv.Itoa(item())
					return Scroll{TestID: "inner " + id, Style: Style{Height: Pt(30), FlexShrink: NoShrink},
						Children: []Node{eachRowNode(item())}}
				}),
		}}
	})
	h.commit()
	h.paced()
	scroll.ScrollTo(Point{Y: 150 * 30}, false)
	h.commit()
	h.paced()
	if !h.has("inner 150") {
		t.Fatal("row 150 was not built after scrolling to it")
	}
	if !slices.Contains(h.tree.scrolls, h.find("inner 150")) {
		t.Fatal("the scroll view of a row built by culling left the tree's scroll views")
	}
}

func TestEachInScrollWithAbsoluteRowsBuildsAndMaterializesAcrossScrolling(t *testing.T) {
	const (
		totalRows = 240
		rowH      = Points(18)
		viewH     = Points(800)
	)
	var scrollY *Signal[Points]
	h := newHost(t, Size{Width: 400, Height: viewH}, func(cx *Scope) Node {
		scrollY = NewSignal(cx, Points(0))
		window := NewMemo(cx, func() [2]int {
			y := scrollY.Get()
			first := max(int(y/rowH), 0)
			last := min(int((y+viewH)/rowH)+1, totalRows)
			reach := max((last-first)/2, 8)
			return [2]int{max(first-reach, 0), min(last+reach, totalRows)}
		})
		return Scroll{
			TestID: "scroll",
			Style:  Style{Height: Pt(viewH)},
			OnScroll: func(e ScrollEvent) {
				scrollY.Set(e.Offset.Y)
			},
			Children: []Node{
				View{
					Style: Style{Width: Pct(100), Height: Pt(Points(totalRows) * rowH)},
					Children: []Node{
						Each(func() []int {
							w := window.Get()
							out := make([]int, w[1]-w[0])
							for i := range out {
								out[i] = w[0] + i
							}
							return out
						}, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
							return Dynamic(func(cx *Scope) Node {
								i := item()
								id := strconv.Itoa(i)
								return View{
									TestID: "row " + id,
									Style: Style{
										Position: Absolute,
										Left:     Pt(0),
										Right:    Pt(0),
										Top:      Pt(Points(i) * rowH),
										Height:   Pt(rowH),
									},
									Children: []Node{
										Text{TestID: "text " + id, Content: "line " + id},
									},
								}
							})
						}),
					},
				},
			},
		}
	})
	h.commit()
	h.paced()

	scroll := h.find("scroll")
	checkAt := func(y Points) {
		t.Helper()
		scrollTo(t, h, scroll.id, y)
		// Every node in the tree must have zero unbuilt placeholders.
		for _, n := range h.tree.nodes {
			if n != nil && !n.deleted && n.placeholderRow() != nil {
				t.Fatalf("at scrollY=%v: found unbuilt placeholder node %d", y, n.id)
			}
		}
		first := max(int(y/rowH), 0)
		last := min(int((y+viewH)/rowH)+1, totalRows)
		for i := first; i < last; i++ {
			id := strconv.Itoa(i)
			if !h.has("row " + id) {
				t.Fatalf("at scrollY=%v: visible row %d was not built", y, i)
			}
			row := h.find("row " + id)
			if !row.created {
				t.Fatalf("at scrollY=%v: visible row %d has no native view", y, i)
			}
			text := h.find("text " + id)
			if !text.created {
				t.Fatalf("at scrollY=%v: visible text %d has no native view", y, i)
			}
		}
	}

	// Step down past >3 viewports.
	for y := Points(0); y <= Points(totalRows)*rowH-viewH; y += 180 {
		checkAt(y)
	}
	// Jump directly across viewports.
	for _, y := range []Points{0, 2200, 3400, 1200, 0} {
		checkAt(y)
	}
}

func TestEachInScrollWithInitiallyEmptyEagerRowsDisablesPlaceholdersWhenAbsolute(t *testing.T) {
	const count = 80
	const rowH = Points(20)
	const spacerH = Points(1000)
	var ready *Signal[bool]
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		ready = NewSignal(cx, false)
		return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
			View{Style: Style{Height: Pt(spacerH), FlexShrink: NoShrink}},
			View{Style: Style{Width: Pct(100), Height: Pt(Points(count) * rowH), FlexShrink: NoShrink}, Children: []Node{
				Each(func() []int { return eachItems(count) }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
					return Dynamic(func(cx *Scope) Node {
						if !ready.Get() {
							return Group{}
						}
						i := item()
						id := strconv.Itoa(i)
						return View{
							TestID: "row " + id,
							Style: Style{
								Position: Absolute,
								Left:     Pt(0),
								Right:    Pt(0),
								Top:      Pt(Points(i) * rowH),
								Height:   Pt(rowH),
							},
						}
					})
				}),
			}},
		}}
	})
	h.commit()
	h.paced()

	placeholders := 0
	for _, n := range h.tree.nodes {
		if n != nil && !n.deleted && n.placeholderRow() != nil {
			placeholders++
		}
	}
	if placeholders != count-eachEagerRows {
		t.Fatalf("expected %d unbuilt placeholders while eager rows are empty, got %d", count-eachEagerRows, placeholders)
	}

	// Switch rows to Absolute: settlePlaceholders must disable placeholders
	// and materialize all pending rows immediately even while offscreen.
	ready.Set(true)
	h.commit()
	h.paced()

	for i := range count {
		if !h.has("row " + strconv.Itoa(i)) {
			t.Fatalf("row %d was not materialized after eager rows became Absolute", i)
		}
	}

	scroll := h.find("scroll")
	scrollTo(t, h, scroll.id, spacerH+1000)
	for i := 50; i < 65; i++ {
		if !h.find("row " + strconv.Itoa(i)).created {
			t.Fatalf("visible row %d at y=%v has no native view", i, spacerH+1000)
		}
	}
}

func TestEachInScrollWithDynamicStyleSwitchDisablesPlaceholders(t *testing.T) {
	t.Run("parent switches to Row", func(t *testing.T) {
		var rowDir *Signal[bool]
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			rowDir = NewSignal(cx, false)
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				View{Style: Style{Height: Pt(1000), FlexShrink: NoShrink}},
				View{
					StyleFunc: func() Style {
						if rowDir.Get() {
							return Style{Direction: Row, FlexShrink: NoShrink}
						}
						return Style{Direction: Column, FlexShrink: NoShrink}
					},
					Children: []Node{
						Each(func() []int { return eachItems(60) }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
							return eachRowNode(item())
						}),
					},
				},
			}}
		})
		h.commit()
		h.paced()
		if h.has("row 59") {
			t.Fatal("row 59 should start as a placeholder while parent is Column")
		}
		rowDir.Set(true)
		h.commit()
		h.paced()
		for i := range 60 {
			if !h.has("row " + strconv.Itoa(i)) {
				t.Fatalf("row %d was not materialized after parent switched to Row", i)
			}
		}
	})

	t.Run("row switches to Absolute", func(t *testing.T) {
		var abs *Signal[bool]
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			abs = NewSignal(cx, false)
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				View{Style: Style{Width: Pct(100), Height: Pt(60 * 30)}, Children: []Node{
					Each(func() []int { return eachItems(60) }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
						i := item()
						id := strconv.Itoa(i)
						return View{
							TestID: "row " + id,
							StyleFunc: func() Style {
								if abs.Get() {
									return Style{Position: Absolute, Left: Pt(0), Right: Pt(0), Top: Pt(Points(i) * 30), Height: Pt(30)}
								}
								return Style{Height: Pt(30), FlexShrink: NoShrink}
							},
						}
					}),
				}},
			}}
		})
		h.commit()
		h.paced()
		if h.has("row 59") {
			t.Fatal("row 59 should start as a placeholder while rows are in-flow")
		}
		abs.Set(true)
		h.commit()
		h.paced()
		for i := range 60 {
			if !h.has("row " + strconv.Itoa(i)) {
				t.Fatalf("row %d was not materialized after rows switched to Absolute", i)
			}
		}
	})
}

func TestEachInScrollNonVerticalParentDisablesPlaceholders(t *testing.T) {
	cases := []struct {
		name       string
		horizontal bool
		style      Style
	}{
		{name: "DirectionRow", style: Style{Direction: Row}},
		{name: "DirectionRowReverse", style: Style{Direction: RowReverse}},
		{name: "DirectionColumnReverse", style: Style{Direction: ColumnReverse}},
		{name: "Wrap", style: Style{Direction: Column, Wrap: Wrap, Height: Pt(300)}},
		{name: "WrapReverse", style: Style{Direction: Column, Wrap: WrapReverse, Height: Pt(300)}},
		{name: "DisplayGrid", style: Style{Display: DisplayGrid}},
		{name: "RowByDefault", style: Style{RowByDefault: true}},
		{name: "HorizontalScroll", horizontal: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const count = 60
			h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
				list := Each(func() []int { return eachItems(count) }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
					id := strconv.Itoa(item())
					return View{TestID: "row " + id, Style: Style{Width: Pt(30), Height: Pt(30), FlexShrink: NoShrink}}
				})
				if tc.horizontal {
					return Scroll{TestID: "scroll", Horizontal: true, Style: Style{Width: Pt(300), Height: Pt(300)}, Children: []Node{list}}
				}
				return Scroll{TestID: "scroll", Style: Style{Width: Pt(300), Height: Pt(300)}, Children: []Node{
					View{Style: tc.style, Children: []Node{list}},
				}}
			})
			h.commit()
			h.paced()
			for i := range count {
				if !h.has("row " + strconv.Itoa(i)) {
					t.Fatalf("%s: row %d was not built eagerly", tc.name, i)
				}
			}
		})
	}
}

func TestEachRowsBuiltWhileSettlingKeepTheirNestedEachSizers(t *testing.T) {
	var rowDir *Signal[bool]
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		rowDir = NewSignal(cx, false)
		return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
			View{
				StyleFunc: func() Style {
					if rowDir.Get() {
						return Style{Direction: Row, FlexShrink: NoShrink}
					}
					return Style{Direction: Column, FlexShrink: NoShrink}
				},
				Children: []Node{
					Each(func() []int { return eachItems(40) }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
						outer := strconv.Itoa(item())
						return View{TestID: "outer " + outer, Style: Style{FlexShrink: NoShrink}, Children: []Node{
							Each(func() []int { return eachItems(100) }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
								return View{TestID: "inner " + outer + " " + strconv.Itoa(item()), Style: Style{Width: Pt(4), Height: Pt(30), FlexShrink: NoShrink}}
							}),
						}}
					}),
				},
			},
		}}
	})
	h.commit()
	h.paced()
	if h.has("outer 39") {
		t.Fatal("outer row 39 should start as a placeholder while the parent is a column")
	}
	// Switching the parent to a row builds the outer placeholders while the tree settles its sizers, mounting the inner Each of each row built then.
	rowDir.Set(true)
	h.commit()
	h.paced()
	if !h.has("outer 39") {
		t.Fatal("outer row 39 was not built after the parent switched to a row")
	}
	sized := map[*node]bool{}
	for _, s := range h.tree.placeholderSizers {
		if st, ok := s.(*eachState[int, int]); ok {
			sized[st.region] = true
		}
	}
	var region *node
	for _, c := range h.find("outer 39").children {
		if c.kind == 0 {
			region = c
		}
	}
	if region == nil {
		t.Fatal("outer row 39 has no inner Each region")
	}
	pending := 0
	for _, c := range region.children {
		if c.placeholderRow() != nil {
			pending++
		}
	}
	if pending == 0 {
		t.Fatal("the inner Each of outer row 39 has no placeholders, want rows past 32 waiting")
	}
	if !sized[region] {
		t.Fatal("the inner Each of outer row 39 lost its placeholder sizer")
	}
}

func TestEachRevealSettlesAfterPlaceholderReflow(t *testing.T) {
	rowStyle := Style{Height: Pt(44), Margin: Edges{Top: 6}, FlexShrink: NoShrink}

	t.Run("kept_row_after_unfilter", func(t *testing.T) {
		all := eachItems(100)
		var filtered *Signal[bool]
		var target Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			filtered = NewSignal(cx, true)
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				Each(func() []int {
					if filtered.Get() {
						return []int{99}
					}
					return all
				}, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
					i := item()
					v := View{TestID: "row " + strconv.Itoa(i), Style: rowStyle}
					if i == 99 {
						v.Ref = &target
					}
					return v
				}),
			}}
		})
		h.commit()
		h.paced()
		if !h.has("row 99") {
			t.Fatal("row 99 was not built while filtered to [99]")
		}

		filtered.Set(false)
		target.Reveal(RevealOptions{Vertical: ScrollAlignNearest})
		h.commit()
		h.paced()

		scroll := h.find("scroll").scroll
		if got, want := scroll.Offset.Y, scroll.content.Height-300; got != want {
			t.Fatalf("scroll offset Y = %v, want %v (content height %v)", got, want, scroll.content.Height)
		}
	})

	t.Run("sibling_after_each", func(t *testing.T) {
		all := eachItems(100)
		var footer Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				Each(func() []int { return all }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
					return View{TestID: "row " + strconv.Itoa(item()), Style: rowStyle}
				}),
				View{TestID: "footer", Ref: &footer, Style: rowStyle},
			}}
		})
		h.commit()
		h.paced()

		footer.Reveal(RevealOptions{Vertical: ScrollAlignNearest})
		h.commit()
		h.paced()

		scroll := h.find("scroll").scroll
		if got, want := scroll.Offset.Y, scroll.content.Height-300; got != want {
			t.Fatalf("scroll offset Y = %v, want %v (content height %v)", got, want, scroll.content.Height)
		}
	})
}

func TestEachRevealKeyAndFocusKeyUnderViewPacing(t *testing.T) {
	itemOrderCheck := func(t *testing.T, b *driver.MountBatch, id NodeID) {
		t.Helper()
		createIdx, focusIdx := -1, -1
		for i, it := range b.Items {
			if it.ID != id {
				continue
			}
			if it.Kind == driver.ItemCreate && createIdx < 0 {
				createIdx = i
			}
			if it.Kind == driver.ItemFocus {
				focusIdx = i
			}
		}
		if focusIdx < 0 {
			t.Fatalf("batch did not emit ItemFocus for view %d", id)
		}
		if createIdx >= 0 && createIdx > focusIdx {
			t.Fatalf("ItemCreate (%d) came after ItemFocus (%d) for view %d", createIdx, focusIdx, id)
		}
	}

	t.Run("reveal_and_focus_distant_keyed_row", func(t *testing.T) {
		items := eachItems(200)
		built := map[int]bool{}
		var scrollRef Ref
		rowStyle := Style{Height: Pt(44), Margin: Edges{Top: 6}, FlexShrink: NoShrink}
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return Scroll{Ref: &scrollRef, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
					i := item()
					built[i] = true
					return View{
						TestID:    "row " + strconv.Itoa(i),
						Focusable: func() bool { return true },
						Style:     rowStyle,
					}
				}),
			}}
		})
		h.commit()
		h.paced()
		if built[150] {
			t.Fatal("row 150 was built eagerly before reveal/focus")
		}

		scrollRef.RevealKey(150, RevealOptions{Vertical: ScrollAlignStart})
		scrollRef.FocusKey(150)
		b := h.commit()

		if !built[150] || !h.has("row 150") {
			t.Fatal("row 150 was not materialized by RevealKey/FocusKey")
		}
		if built[80] || built[195] {
			t.Fatalf("unrelated distant rows were materialized (built[80]=%v, built[195]=%v)", built[80], built[195])
		}
		row150 := h.find("row 150")
		if !row150.created {
			t.Fatal("row 150 native view was not created")
		}
		itemOrderCheck(t, b, row150.id)

		scroll := h.find("scroll").scroll
		if got, want := scroll.Offset.Y, row150.frame.Origin.Y; got != want {
			t.Fatalf("scroll offset Y = %v, want row 150 origin Y = %v", got, want)
		}

		// Platform reporting EventFocus must honor focusNoReveal and keep the reveal offset.
		h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: row150.id})
		h.commit()
		if h.tree.focus != row150 {
			t.Fatal("row 150 did not take focus")
		}
		if got, want := scroll.Offset.Y, row150.frame.Origin.Y; got != want {
			t.Fatalf("scroll offset moved after EventFocus: got %v, want %v", got, want)
		}
	})

	t.Run("focus_key_alone_materializes_and_focuses_without_scrolling", func(t *testing.T) {
		items := eachItems(200)
		built := map[int]bool{}
		var scrollRef Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return Scroll{Ref: &scrollRef, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
					i := item()
					built[i] = true
					return View{
						TestID:    "row " + strconv.Itoa(i),
						Focusable: func() bool { return true },
						Style:     Style{Height: Pt(30), FlexShrink: NoShrink},
					}
				}),
			}}
		})
		h.commit()
		h.paced()

		scrollRef.FocusKey(150)
		b := h.commit()
		h.paced()

		if !built[150] || !h.has("row 150") {
			t.Fatal("row 150 was not materialized by FocusKey")
		}
		if built[149] || built[151] || built[80] {
			t.Fatalf("FocusKey alone materialized unrelated distant rows (149=%v, 151=%v, 80=%v)", built[149], built[151], built[80])
		}
		row150 := h.find("row 150")
		if !row150.created {
			t.Fatal("row 150 was not kept created while awaiting EventFocus")
		}
		itemOrderCheck(t, b, row150.id)
		if got := h.find("scroll").scroll.Offset.Y; got != 0 {
			t.Fatalf("FocusKey alone scrolled to %v, want 0", got)
		}
	})

	t.Run("animated_reveal_key_uses_measured_row_height", func(t *testing.T) {
		items := eachItems(200)
		built := map[int]bool{}
		var scrollRef Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return Scroll{Ref: &scrollRef, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
					i := item()
					built[i] = true
					height := Points(30)
					if i == 150 {
						height = 120
					}
					return View{
						TestID:    "row " + strconv.Itoa(i),
						Focusable: func() bool { return true },
						Style:     Style{Height: Pt(height), FlexShrink: NoShrink},
					}
				}),
			}}
		})
		h.commit()
		h.paced()

		scrollRef.RevealKey(150, RevealOptions{Vertical: ScrollAlignCenter, Animated: true})
		scrollRef.FocusKey(150)
		b := h.commit()

		if !built[150] || !h.has("row 150") {
			t.Fatal("row 150 was not materialized for animated RevealKey")
		}
		if built[80] || built[149] || built[151] {
			t.Fatalf("unrelated distant rows were materialized (80=%v, 149=%v, 151=%v)", built[80], built[149], built[151])
		}
		row150 := h.find("row 150")
		if row150.frame.Size.Height != 120 {
			t.Fatalf("row 150 height = %v, want 120", row150.frame.Size.Height)
		}
		var scrollCmd *driver.MountItem
		for i := range b.Items {
			if b.Items[i].Kind == driver.ItemScrollTo && b.Items[i].ID == h.find("scroll").id {
				scrollCmd = &b.Items[i]
			}
		}
		if scrollCmd == nil || !scrollCmd.Animated {
			t.Fatalf("expected animated ItemScrollTo, got %+v", scrollCmd)
		}
		wantY := row150.frame.Origin.Y + row150.frame.Size.Height/2 - 300/2
		if scrollCmd.Point.Y != wantY {
			t.Fatalf("animated RevealKey target Y = %v, want %v (origin %v, height %v)", scrollCmd.Point.Y, wantY, row150.frame.Origin.Y, row150.frame.Size.Height)
		}
		itemOrderCheck(t, b, row150.id)
	})

	t.Run("multiple_independent_each_groups_and_overlapping_keys", func(t *testing.T) {
		items := eachItems(100)
		builtA, builtB := map[int]bool{}, map[int]bool{}
		var secARef, secBRef Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				View{TestID: "header", Style: Style{Height: Pt(40), FlexShrink: NoShrink}},
				View{Ref: &secARef, TestID: "secA", Children: []Node{
					Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
						i := item()
						builtA[i] = true
						return View{TestID: "a-" + strconv.Itoa(i), Focusable: func() bool { return true }, Style: Style{Height: Pt(30), FlexShrink: NoShrink}}
					}),
				}},
				View{TestID: "divider", Style: Style{Height: Pt(20), FlexShrink: NoShrink}},
				View{Ref: &secBRef, TestID: "secB", Children: []Node{
					Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
						i := item()
						builtB[i] = true
						return View{TestID: "b-" + strconv.Itoa(i), Focusable: func() bool { return true }, Style: Style{Height: Pt(30), FlexShrink: NoShrink}}
					}),
				}},
			}}
		})
		h.commit()
		h.paced()
		if builtA[80] || builtB[80] {
			t.Fatalf("distant rows were built eagerly (A80=%v, B80=%v)", builtA[80], builtB[80])
		}

		secBRef.RevealKey(80, RevealOptions{Vertical: ScrollAlignStart})
		secBRef.FocusKey(80)
		b := h.commit()

		if !builtB[80] || !h.has("b-80") {
			t.Fatal("section B row 80 was not materialized")
		}
		if builtA[80] {
			t.Fatal("section A row 80 should have remained a placeholder")
		}
		rowB80 := h.find("b-80")
		itemOrderCheck(t, b, rowB80.id)
		wantY := h.find("secB").frame.Origin.Y + rowB80.frame.Origin.Y
		if got := h.find("scroll").scroll.Offset.Y; got != wantY {
			t.Fatalf("scroll offset Y = %v, want %v", got, wantY)
		}
	})

	t.Run("same_turn_collapsible_show_and_focus", func(t *testing.T) {
		items := eachItems(150)
		var open *Signal[bool]
		var scrollRef Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			open = NewSignal(cx, false)
			return Scroll{Ref: &scrollRef, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				Show{When: open.Get, Then: func(*Scope) Node {
					return Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
						i := item()
						return View{TestID: "row " + strconv.Itoa(i), Focusable: func() bool { return true }, Style: Style{Height: Pt(30), FlexShrink: NoShrink}}
					})
				}},
			}}
		})
		h.commit()
		h.paced()

		h.root.Batch(func() {
			open.Set(true)
			scrollRef.RevealKey(120, RevealOptions{Vertical: ScrollAlignStart})
			scrollRef.FocusKey(120)
		})
		b := h.commit()
		if !h.has("row 120") {
			t.Fatal("row 120 was not built when section opened in the same batch")
		}
		row120 := h.find("row 120")
		itemOrderCheck(t, b, row120.id)
		if got, want := h.find("scroll").scroll.Offset.Y, row120.frame.Origin.Y; got != want {
			t.Fatalf("scroll offset Y = %v, want %v", got, want)
		}
	})

	t.Run("picks_first_enabled_stop_and_respects_later_focus_and_missing_keys", func(t *testing.T) {
		items := eachItems(100)
		var scrollRef, otherRef Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return View{Children: []Node{
				View{Ref: &otherRef, TestID: "other", Focusable: func() bool { return true }, Style: Style{Height: Pt(30)}},
				Scroll{Ref: &scrollRef, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
					Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
						i := item()
						return View{Style: Style{Height: Pt(30), FlexShrink: NoShrink}, Children: []Node{
							View{TestID: "dis-" + strconv.Itoa(i), Focusable: func() bool { return true }, Disabled: func() bool { return true }, Style: Style{Height: Pt(15)}},
							View{TestID: "btn-" + strconv.Itoa(i), Focusable: func() bool { return true }, Style: Style{Height: Pt(15)}},
						}}
					}),
				}},
			}}
		})
		h.commit()
		h.paced()

		// Missing and nil keys must be clean no-ops.
		scrollRef.RevealKey(nil, RevealOptions{})
		scrollRef.RevealKey(9999, RevealOptions{})
		scrollRef.FocusKey(9999)
		if b := h.commit(); b != nil && (command(b, driver.ItemFocus) != nil || command(b, driver.ItemScrollTo) != nil) {
			t.Fatalf("missing/nil key emitted commands: %+v", b.Items)
		}

		// FocusKey skips the disabled stop and focuses the first enabled stop in row 80.
		scrollRef.FocusKey(80)
		b := h.commit()
		btn80 := h.find("btn-80")
		itemOrderCheck(t, b, btn80.id)

		// A later explicit Ref.Focus in the same turn supersedes an earlier FocusKey.
		scrollRef.FocusKey(90)
		otherRef.Focus()
		b = h.commit()
		if cmd := command(b, driver.ItemFocus); cmd == nil || cmd.ID != h.find("other").id {
			t.Fatalf("expected later otherRef.Focus() to win, got %+v", cmd)
		}
		if h.has("btn-90") {
			t.Fatal("superseded FocusKey(90) should not have materialized row 90")
		}
	})

	t.Run("focus_key_recreates_previously_built_reclaimed_row", func(t *testing.T) {
		items := eachItems(200)
		var scrollRef Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return Scroll{Ref: &scrollRef, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
					i := item()
					return View{TestID: "row " + strconv.Itoa(i), Focusable: func() bool { return true }, Style: Style{Height: Pt(30), FlexShrink: NoShrink}}
				}),
			}}
		})
		h.commit()
		h.paced()

		scroll := h.find("scroll")
		scrollTo(t, h, scroll.id, 4500)
		if !h.has("row 150") || !h.find("row 150").created {
			t.Fatal("row 150 was not built and created when scrolled into view")
		}
		scrollTo(t, h, scroll.id, 0)
		if h.find("row 150").created {
			t.Fatal("row 150 was not reclaimed after scrolling back to top")
		}

		scrollRef.FocusKey(150)
		b := h.commit()
		row150 := h.find("row 150")
		if !row150.created {
			t.Fatal("FocusKey did not recreate reclaimed row 150")
		}
		itemOrderCheck(t, b, row150.id)
	})

	t.Run("hidden_display_none_section_does_not_shadow_visible_section", func(t *testing.T) {
		items := eachItems(100)
		builtHidden, builtVisible := map[int]bool{}, map[int]bool{}
		var scrollRef Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return Scroll{Ref: &scrollRef, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				View{TestID: "hidden-sec", Style: Style{Display: DisplayNone}, Children: []Node{
					Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
						i := item()
						builtHidden[i] = true
						return View{TestID: "hid-" + strconv.Itoa(i), Focusable: func() bool { return true }, Style: Style{Height: Pt(30), FlexShrink: NoShrink}}
					}),
				}},
				View{TestID: "visible-sec", Children: []Node{
					Each(func() []int { return items }, func(i int) int { return i }, func(_ *Scope, item func() int, _ func() int) Node {
						i := item()
						builtVisible[i] = true
						return View{TestID: "vis-" + strconv.Itoa(i), Focusable: func() bool { return true }, Style: Style{Height: Pt(30), FlexShrink: NoShrink}}
					}),
				}},
			}}
		})
		h.commit()
		h.paced()

		scrollRef.RevealKey(80, RevealOptions{Vertical: ScrollAlignStart})
		scrollRef.FocusKey(80)
		b := h.commit()

		if builtHidden[80] {
			t.Fatal("hidden DisplayNone section row 80 should not have been materialized")
		}
		if !builtVisible[80] || !h.has("vis-80") {
			t.Fatal("visible section row 80 was not materialized")
		}
		vis80 := h.find("vis-80")
		itemOrderCheck(t, b, vis80.id)
		if got, want := h.find("scroll").scroll.Offset.Y, vis80.frame.Origin.Y; got != want {
			t.Fatalf("scroll offset Y = %v, want %v", got, want)
		}
	})

	t.Run("effect_focus_in_row_materialized_during_sync_culled_emits_after_create", func(t *testing.T) {
		items := eachItems(200)
		var scrollRef Ref
		h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
			return Scroll{Ref: &scrollRef, TestID: "scroll", Style: Style{Height: Pt(300)}, Children: []Node{
				Each(func() []int { return items }, func(i int) int { return i }, func(cx *Scope, item func() int, _ func() int) Node {
					i := item()
					var rowRef Ref
					if i == 150 {
						cx.Effect(func() {
							rowRef.Focus()
						})
					}
					return View{
						Ref:       &rowRef,
						TestID:    "row " + strconv.Itoa(i),
						Focusable: func() bool { return true },
						Style:     Style{Height: Pt(30), FlexShrink: NoShrink},
					}
				}),
			}}
		})
		h.commit()
		h.paced()

		scrollRef.ScrollTo(Point{Y: 4500}, false)
		b := h.commit()
		if !h.has("row 150") {
			t.Fatal("row 150 was not materialized after ScrollTo")
		}
		row150 := h.find("row 150")
		if !row150.created {
			t.Fatal("row 150 was not created")
		}
		itemOrderCheck(t, b, row150.id)
	})
}
