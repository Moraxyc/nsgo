package layout

import "testing"

type benchNode struct {
	style    Style
	children []*benchNode
	state    State
	textLen  float32 // > 0 simulates a wrapping text leaf
	lineH    float32
}

func (n *benchNode) Style() *Style { return &n.style }
func (n *benchNode) ChildCount() int {
	return len(n.children)
}
func (n *benchNode) Child(i int) Node { return n.children[i] }
func (n *benchNode) LayoutState() *State {
	return &n.state
}
func (n *benchNode) LayoutStats() *Stats { return nil }

func (n *benchNode) FirstBaseline(Size[float32]) Opt { return None }

func (n *benchNode) Measure(known Size[Opt], available Size[AvailableSpace]) Size[float32] {
	if n.textLen == 0 {
		return Size[float32]{
			Width:  known.Width.Or(0),
			Height: known.Height.Or(0),
		}
	}
	w := n.textLen
	if known.Width.Valid {
		w = known.Width.Value
	} else if available.Width.Kind == SpaceDefinite {
		if available.Width.Value < w {
			w = available.Width.Value
		}
	} else if available.Width.Kind == SpaceMinContent {
		w = fmin(n.textLen, 48)
	}
	if w < 1 {
		w = 1
	}
	lines := ceil32(n.textLen / w)
	if lines < 1 {
		lines = 1
	}
	h := lines * n.lineH
	if known.Height.Valid {
		h = known.Height.Value
	}
	return Size[float32]{Width: w, Height: h}
}

func resetBenchTree(n *benchNode) {
	n.state = State{}
	for _, c := range n.children {
		resetBenchTree(c)
	}
}

// buildFlexAppTree builds an ~1000-node realistic flex UI tree:
// app root (row) -> sidebar (column, 20 nav items) + main (column) -> header + list (180 cards x 5 nodes).
func buildFlexAppTree() (*benchNode, []*benchNode) {
	var leaves []*benchNode

	sidebar := &benchNode{
		style: Style{
			Display:       DisplayFlex,
			FlexDirection: Column,
			Size:          Size[Length]{Width: Px(220), Height: Percent(1)},
			Padding:       Rect[Length]{Left: Px(12), Right: Px(12), Top: Px(12), Bottom: Px(12)},
			Gap:           Size[Length]{Height: Px(4)},
			FlexShrink:    Some(0),
		},
	}
	for i := range 20 {
		item := &benchNode{
			style: Style{
				Display:       DisplayFlex,
				FlexDirection: Row,
				AlignItems:    alignOf(AlignCenter),
				Padding:       Rect[Length]{Left: Px(8), Right: Px(8), Top: Px(6), Bottom: Px(6)},
				Gap:           Size[Length]{Width: Px(8)},
			},
			children: []*benchNode{
				{style: Style{Size: Size[Length]{Width: Px(16), Height: Px(16)}, FlexShrink: Some(0)}},
				{style: Style{FlexGrow: 1}, textLen: float32(60 + (i%5)*16), lineH: 18},
			},
		}
		sidebar.children = append(sidebar.children, item)
	}

	header := &benchNode{
		style: Style{
			Display:        DisplayFlex,
			FlexDirection:  Row,
			AlignItems:     alignOf(AlignCenter),
			JustifyContent: contentOf(ContentSpaceBetween),
			Size:           Size[Length]{Height: Px(48)},
			Padding:        Rect[Length]{Left: Px(16), Right: Px(16)},
			Border:         Rect[Length]{Bottom: Px(1)},
			FlexShrink:     Some(0),
		},
		children: []*benchNode{
			{style: Style{}, textLen: 140, lineH: 22},
			{
				style: Style{Display: DisplayFlex, FlexDirection: Row, Gap: Size[Length]{Width: Px(8)}},
				children: []*benchNode{
					{style: Style{Size: Size[Length]{Width: Px(80), Height: Px(32)}}},
					{style: Style{Size: Size[Length]{Width: Px(80), Height: Px(32)}}},
				},
			},
		},
	}

	list := &benchNode{
		style: Style{
			Display:       DisplayFlex,
			FlexDirection: Column,
			FlexGrow:      1,
			Overflow:      Point[Overflow]{X: OverflowHidden, Y: OverflowScroll},
			Padding:       Rect[Length]{Left: Px(16), Right: Px(16), Top: Px(12), Bottom: Px(12)},
			Gap:           Size[Length]{Height: Px(8)},
		},
	}
	for i := range 180 {
		title := &benchNode{style: Style{}, textLen: float32(120 + (i%7)*35), lineH: 20}
		body := &benchNode{style: Style{}, textLen: float32(280 + (i%9)*60), lineH: 18}
		leaves = append(leaves, body)
		card := &benchNode{
			style: Style{
				Display:       DisplayFlex,
				FlexDirection: Row,
				AlignItems:    alignOf(AlignStart),
				Padding:       Rect[Length]{Left: Px(12), Right: Px(12), Top: Px(10), Bottom: Px(10)},
				Border:        Rect[Length]{Left: Px(1), Right: Px(1), Top: Px(1), Bottom: Px(1)},
				Gap:           Size[Length]{Width: Px(12)},
			},
			children: []*benchNode{
				{style: Style{Size: Size[Length]{Width: Px(36), Height: Px(36)}, FlexShrink: Some(0)}},
				{
					style: Style{
						Display:       DisplayFlex,
						FlexDirection: Column,
						FlexGrow:      1,
						Gap:           Size[Length]{Height: Px(4)},
					},
					children: []*benchNode{title, body},
				},
				{style: Style{Size: Size[Length]{Width: Px(52), Height: Px(24)}, FlexShrink: Some(0)}},
			},
		}
		list.children = append(list.children, card)
	}

	mainCol := &benchNode{
		style: Style{
			Display:       DisplayFlex,
			FlexDirection: Column,
			FlexGrow:      1,
		},
		children: []*benchNode{header, list},
	}

	root := &benchNode{
		style: Style{
			Display:       DisplayFlex,
			FlexDirection: Row,
			Size:          Size[Length]{Width: Percent(1), Height: Percent(1)},
		},
		children: []*benchNode{sidebar, mainCol},
	}
	return root, leaves
}

// buildGridTree builds a 500-item CSS Grid dashboard with mixed fr, px, auto, minmax tracks and spans.
func buildGridTree(items int) *benchNode {
	root := &benchNode{
		style: Style{
			Display: DisplayGrid,
			Size:    Size[Length]{Width: Percent(1)},
			Padding: Rect[Length]{Left: Px(16), Right: Px(16), Top: Px(16), Bottom: Px(16)},
			Gap:     Size[Length]{Width: Px(12), Height: Px(12)},
			GridTemplateColumns: []GridTemplateComponent{
				{Track: Track(Px(160))},
				{Track: MinMax(Px(120), Fr(1))},
				{Track: Track(Fr(2))},
				{Track: Track(Auto)},
			},
			GridAutoRows: []TrackSizing{MinMax(Px(32), Auto)},
		},
	}
	for i := range items {
		child := &benchNode{
			style: Style{
				Display:       DisplayFlex,
				FlexDirection: Column,
				Padding:       Rect[Length]{Left: Px(8), Right: Px(8), Top: Px(6), Bottom: Px(6)},
			},
			children: []*benchNode{
				{style: Style{}, textLen: float32(70 + (i%8)*30), lineH: 18},
			},
		}
		if i%17 == 0 {
			child.style.GridColumn = Line[GridPlacement]{Start: GridSpan(2)}
		}
		root.children = append(root.children, child)
	}
	return root
}

// buildGridNamedTree builds a grid with named lines, template areas, and out-of-flow positioned items.
func buildGridNamedTree() *benchNode {
	cols, colNames, _ := ParseGridTemplate("[outer-start] 180px [main-start] 1fr [main-end] 240px [outer-end]")
	rows, rowNames, _ := ParseGridTemplate("[top] 56px [body-start] 1fr [body-end] 40px [bottom]")
	root := &benchNode{
		style: Style{
			Display:                 DisplayGrid,
			Position:                PositionRelative,
			Size:                    Size[Length]{Width: Px(1200), Height: Px(800)},
			Gap:                     Size[Length]{Width: Px(8), Height: Px(8)},
			GridTemplateColumns:     cols,
			GridTemplateColumnNames: colNames,
			GridTemplateRows:        rows,
			GridTemplateRowNames:    rowNames,
			GridTemplateAreas: GridTemplateAreas{
				Columns: 3,
				Rows:    3,
				Areas: []GridTemplateArea{
					{Name: "header", RowStart: 1, RowEnd: 2, ColumnStart: 1, ColumnEnd: 4},
					{Name: "nav", RowStart: 2, RowEnd: 3, ColumnStart: 1, ColumnEnd: 2},
					{Name: "main", RowStart: 2, RowEnd: 3, ColumnStart: 2, ColumnEnd: 3},
					{Name: "aside", RowStart: 2, RowEnd: 3, ColumnStart: 3, ColumnEnd: 4},
					{Name: "footer", RowStart: 3, RowEnd: 4, ColumnStart: 1, ColumnEnd: 4},
				},
			},
		},
	}
	for _, area := range []string{"header", "nav", "main", "aside", "footer"} {
		root.children = append(root.children, &benchNode{
			style: Style{
				GridRow:    Line[GridPlacement]{Start: GridPlacement{Kind: PlacementLine, Name: area}, End: GridPlacement{Kind: PlacementLine, Name: area}},
				GridColumn: Line[GridPlacement]{Start: GridPlacement{Kind: PlacementLine, Name: area}, End: GridPlacement{Kind: PlacementLine, Name: area}},
				Padding:    Rect[Length]{Left: Px(8), Right: Px(8), Top: Px(8), Bottom: Px(8)},
			},
			textLen: 200,
			lineH:   18,
		})
	}
	// Out-of-flow overlay anchored to main area.
	root.children = append(root.children, &benchNode{
		style: Style{
			Position:   PositionAbsolute,
			GridRow:    Line[GridPlacement]{Start: GridPlacement{Kind: PlacementLine, Name: "body-start", Line: 1}, End: GridPlacement{Kind: PlacementLine, Name: "body-end", Line: 1}},
			GridColumn: Line[GridPlacement]{Start: GridPlacement{Kind: PlacementLine, Name: "main-start", Line: 1}, End: GridPlacement{Kind: PlacementLine, Name: "main-end", Line: 1}},
			Inset:      Rect[Length]{Top: Px(12), Right: Px(12)},
			Size:       Size[Length]{Width: Px(200), Height: Px(80)},
		},
	})
	return root
}

// buildBlockTree builds a 500-node nested block container tree with margin collapsing and text leaves.
func buildBlockTree() *benchNode {
	root := &benchNode{
		style: Style{
			Display: DisplayBlock,
			Padding: Rect[Length]{Left: Px(16), Right: Px(16), Top: Px(16), Bottom: Px(16)},
		},
	}
	for i := range 100 {
		section := &benchNode{
			style: Style{
				Display: DisplayBlock,
				Margin:  Rect[Length]{Top: Px(12), Bottom: Px(16)},
			},
		}
		for j := range 4 {
			p := &benchNode{
				style: Style{
					Display: DisplayBlock,
					Margin:  Rect[Length]{Top: Px(4), Bottom: Px(8)},
				},
				textLen: float32(180 + ((i+j)%6)*55),
				lineH:   20,
			}
			section.children = append(section.children, p)
		}
		root.children = append(root.children, section)
	}
	return root
}

func BenchmarkLayoutFlexTree1000Cold(b *testing.B) {
	root, _ := buildFlexAppTree()
	avail := Size[AvailableSpace]{Definite(1280), Definite(800)}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		resetBenchTree(root)
		b.StartTimer()
		Compute(root, avail)
		Round(root, 2)
	}
}

func BenchmarkLayoutFlexTree1000WarmCache(b *testing.B) {
	root, _ := buildFlexAppTree()
	avail := Size[AvailableSpace]{Definite(1280), Definite(800)}
	Compute(root, avail)
	Round(root, 2)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		Compute(root, avail)
		Round(root, 2)
	}
}

func BenchmarkLayoutFlexTree1000IncrementalDirty(b *testing.B) {
	root, leaves := buildFlexAppTree()
	avail := Size[AvailableSpace]{Definite(1280), Definite(800)}
	Compute(root, avail)
	Round(root, 2)

	// Path from root -> mainCol -> list -> card[90] -> textCol -> body
	mainCol := root.children[1]
	list := mainCol.children[1]
	card := list.children[90]
	textCol := card.children[1]
	target := leaves[90]

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		target.textLen = float32(280 + (i%5)*40)
		target.state.Invalidate()
		textCol.state.Invalidate()
		card.state.Invalidate()
		list.state.Invalidate()
		mainCol.state.Invalidate()
		root.state.Invalidate()
		Compute(root, avail)
		Round(root, 2)
	}
}

func BenchmarkLayoutFlexTree1000Resize(b *testing.B) {
	root, _ := buildFlexAppTree()
	a1 := Size[AvailableSpace]{Definite(1280), Definite(800)}
	a2 := Size[AvailableSpace]{Definite(960), Definite(720)}
	Compute(root, a1)
	Round(root, 2)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		avail := a1
		if i&1 == 1 {
			avail = a2
		}
		Compute(root, avail)
		Round(root, 2)
	}
}

func BenchmarkLayoutGrid500Cold(b *testing.B) {
	root := buildGridTree(500)
	avail := Size[AvailableSpace]{Definite(1280), MaxContentSpace}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		resetBenchTree(root)
		b.StartTimer()
		Compute(root, avail)
		Round(root, 2)
	}
}

func BenchmarkLayoutGridNamedAreas(b *testing.B) {
	root := buildGridNamedTree()
	avail := Size[AvailableSpace]{Definite(1200), Definite(800)}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		resetBenchTree(root)
		b.StartTimer()
		Compute(root, avail)
		Round(root, 2)
	}
}

func BenchmarkLayoutBlockTree500Cold(b *testing.B) {
	root := buildBlockTree()
	avail := Size[AvailableSpace]{Definite(800), MaxContentSpace}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		b.StopTimer()
		resetBenchTree(root)
		b.StartTimer()
		Compute(root, avail)
		Round(root, 2)
	}
}

func BenchmarkLayoutStyleEqual(b *testing.B) {
	a := Style{
		Display:       DisplayFlex,
		FlexDirection: Row,
		AlignItems:    alignOf(AlignCenter),
		Padding:       Rect[Length]{Left: Px(12), Right: Px(12), Top: Px(8), Bottom: Px(8)},
		Gap:           Size[Length]{Width: Px(8)},
		Size:          Size[Length]{Width: Percent(1), Height: Px(44)},
	}
	c := a
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if !a.Equal(&c) {
			b.Fatal("unexpected unequal")
		}
	}
}

func BenchmarkParseGridTemplate(b *testing.B) {
	const tmpl = "[start] 200px [content-start] repeat(3, minmax(120px, 1fr)) [content-end] fit-content(300px) [end]"
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_, _, err := ParseGridTemplate(tmpl)
		if err != nil {
			b.Fatal(err)
		}
	}
}
