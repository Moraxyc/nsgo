package layout

import "testing"

func TestGridMultiSpanBatcherAndUnnamedGridNamedPlacement(t *testing.T) {
	// Multiple batches of spans (1, 2, 3) plus flexible track batch to exercise
	// gridItemBatcher.next across indexOffset advances.
	c1 := newLeaf(Style{Size: pxSize(40, 20)})
	c2 := newLeaf(Style{Size: pxSize(120, 20), GridColumn: Line[GridPlacement]{Start: GridLine(1), End: GridSpan(2)}})
	c3 := newLeaf(Style{Size: pxSize(210, 20), GridColumn: Line[GridPlacement]{Start: GridLine(1), End: GridSpan(3)}})
	c4 := newLeaf(Style{Size: pxSize(80, 20), GridColumn: Line[GridPlacement]{Start: GridLine(4), End: GridSpan(1)}})
	// Missing named line on a grid with zero named lines or areas (nil maps).
	c5 := newLeaf(Style{
		Size:       pxSize(50, 20),
		GridColumn: Line[GridPlacement]{Start: GridPlacement{Kind: PlacementLine, Name: "missing"}},
	})
	root := newNode(Style{
		Display: DisplayGrid,
		Size:    Size[Length]{Width: Px(500)},
		GridTemplateColumns: []GridTemplateComponent{
			{Track: Track(Auto)},
			{Track: Track(Auto)},
			{Track: Track(Auto)},
			{Track: Track(Fr(1))},
		},
		Gap: Size[Length]{Width: Px(10), Height: Px(10)},
	}, c1, c2, c3, c4, c5)

	computeLayout(root, definiteSpace(500))
	if got := c3.layout().Size.Width; got < 210 {
		t.Fatalf("span-3 item width = %v, want >= 210", got)
	}
	if got := c4.layout().Size.Width; got < 80 {
		t.Fatalf("flex-column item width = %v, want >= 80", got)
	}
	if got := c5.layout().Size.Width; got != 50 {
		t.Fatalf("missing-named-line item width = %v, want 50", got)
	}
}

func TestFlexAndBlockFastPathWithHiddenAndBubbledOof(t *testing.T) {
	for _, display := range []Display{DisplayFlex, DisplayBlock} {
		oof := newLeaf(Style{
			Position: PositionAbsolute,
			Inset:    Rect[Length]{Left: Px(7), Top: Px(9)},
			Size:     pxSize(20, 15),
		})
		inner := newNode(Style{Display: display, Size: pxSize(100, 40)}, oof)
		hidden := newLeaf(Style{Display: DisplayNone, Size: pxSize(50, 50)})
		root := newNode(Style{
			Display:  display,
			Position: PositionRelative,
			Size:     pxSize(200, 100),
		}, inner, hidden)

		computeLayout(root, definiteSpace(200))
		if got := oof.layout().Location; got != (Point[float32]{7, 9}) {
			t.Errorf("display %d: bubbled oof location = %v, want {7 9}", display, got)
		}
		if got := hidden.layout().Size; got != (Size[float32]{0, 0}) {
			t.Errorf("display %d: hidden size = %v, want {0 0}", display, got)
		}
		if len(root.state.Hoisted()) != 1 || root.state.Hoisted()[0] != Node(oof) {
			t.Errorf("display %d: hoisted = %v, want [oof]", display, root.state.Hoisted())
		}
	}
}

func TestStyleEqualPointerIdentityAndGridSlices(t *testing.T) {
	s := Style{
		Display: DisplayGrid,
		GridTemplateColumns: []GridTemplateComponent{
			{Track: Track(Fr(1))},
		},
	}
	if !s.Equal(&s) {
		t.Fatal("pointer-identical Style.Equal returned false")
	}
	other := s
	other.GridTemplateColumns = []GridTemplateComponent{{Track: Track(Fr(2))}}
	if s.Equal(&other) {
		t.Fatal("differing GridTemplateColumns compared equal")
	}
}

func TestAnswerInPackUnpackRoundTrip(t *testing.T) {
	inputs := []layoutInput{
		{},
		{
			knownDimensions:               Size[Opt]{Some(120.5), None},
			parentSize:                    Size[Opt]{Some(800), Some(600)},
			availableSpace:                Size[AvailableSpace]{Definite(400), MaxContentSpace},
			verticalMarginsAreCollapsible: Line[bool]{Start: true, End: false},
			knownDimensionsAreDefinite:    Size[bool]{Width: true, Height: false},
			runMode:                       computeSize,
			sizingMode:                    inherentSize,
			axis:                          requestHorizontal,
			ignoreSizeConstraints:         true,
		},
		{
			knownDimensions: Size[Opt]{None, Some(44)},
			availableSpace: Size[AvailableSpace]{
				Width:  AvailableSpace{Value: 300, Kind: SpaceDefinite, Fit: true, Max: Some(500)},
				Height: MinContentSpace,
			},
			verticalMarginsAreCollapsible: Line[bool]{Start: false, End: true},
			knownDimensionsAreDefinite:    Size[bool]{Width: false, Height: true},
			runMode:                       performLayout,
			sizingMode:                    contentSize,
			axis:                          requestBoth,
		},
	}
	for i, in := range inputs {
		got := packAnswerIn(&in).unpack()
		if got != in {
			t.Errorf("case %d: unpack(pack(%+v)) = %+v", i, in, got)
		}
	}
}

func TestTrackIntervalsInlineAndSpill(t *testing.T) {
	var ti trackIntervals
	if !ti.isEmpty() {
		t.Fatal("new trackIntervals should be empty")
	}
	ti.paint(0, 2, cellAutoPlaced)
	ti.paint(2, 4, cellAutoPlaced) // merges into [0,4)
	if len(ti.slice()) != 1 || ti.slice()[0] != (occupiedInterval{0, 4, cellAutoPlaced}) {
		t.Fatalf("after merge: %+v", ti.slice())
	}
	ti.paint(6, 8, cellAutoPlaced)
	ti.paint(10, 12, cellAutoPlaced)
	if len(ti.slice()) != 3 {
		t.Fatalf("after spill: len=%d, want 3", len(ti.slice()))
	}
	if ext, ok := ti.collisionExtent(5, 11); !ok || ext != 11 {
		t.Fatalf("collisionExtent(5,11) = (%d,%v), want (11,true)", ext, ok)
	}
	ti.paint(3, 11, cellAutoPlaced) // overlaps all 3 -> collapses back into 1 inline interval [0,12)
	if len(ti.slice()) != 1 || ti.slice()[0] != (occupiedInterval{0, 12, cellAutoPlaced}) {
		t.Fatalf("after overlap merge: %+v", ti.slice())
	}
	ti.reset()
	if !ti.isEmpty() {
		t.Fatal("reset trackIntervals should be empty")
	}
}

func TestFlexSoleFlexibleItemFastPath(t *testing.T) {
	// Exercise the single-line definite-main sole-flexible-item fast path and
	// its fallbacks: known minimum (overflow scroll / min-size 0), automatic
	// min-content minimum, max-size clamping, max-size below padding+border,
	// negative remaining space, and flex-basis: content.
	t.Run("scroll container sole flexible item skips base measurement", func(t *testing.T) {
		content := leafWith(Style{Size: Size[Length]{Width: Px(80), Height: Px(120)}}, fixedContent(80, 120))
		fixed := newLeaf(Style{Size: pxSize(200, 48), FlexShrink: Some(0)})
		growing := newNode(Style{
			Display:       DisplayFlex,
			FlexDirection: Column,
			FlexGrow:      1,
			Overflow:      Point[Overflow]{Y: OverflowScroll},
		}, content)
		root := newNode(Style{
			Display:       DisplayFlex,
			FlexDirection: Column,
			Size:          pxSize(200, 300),
		}, fixed, growing)

		computeLayout(root, definiteSpace(200))
		if got := growing.layout().Size; got != (Size[float32]{200, 252}) {
			t.Fatalf("growing size = %v, want {200 252}", got)
		}
		if got := len(growing.state.cache.measure); got != 0 {
			t.Errorf("expected growing container to skip computeSize pre-measurements, got %d cache entries", got)
		}
	})

	t.Run("max size below remaining and below padding+border", func(t *testing.T) {
		fixed := newLeaf(Style{Size: pxSize(40, 20), FlexShrink: Some(0)})
		clamped := newLeaf(Style{
			FlexGrow: 1,
			MaxSize:  Size[Length]{Width: Px(100)},
			MinSize:  Size[Length]{Width: Px(0)},
		})
		root := newNode(Style{
			Display:       DisplayFlex,
			FlexDirection: Row,
			Size:          pxSize(300, 40),
		}, fixed, clamped)
		computeLayout(root, definiteSpace(300))
		if got := clamped.layout().Size.Width; got != 100 {
			t.Fatalf("clamped width = %v, want 100", got)
		}

		// maxMain < pbMain with styleMinMain < pbMain falls back to full flex
		// resolution and must match a container with an extra shrinking sibling.
		makePadded := func(extraSibling bool) *testNode {
			padded := newNode(Style{
				Display:  DisplayFlex,
				FlexGrow: 1,
				MinSize:  Size[Length]{Width: Px(0)},
				MaxSize:  Size[Length]{Width: Px(5)},
				Padding:  Rect[Length]{Left: Px(6), Right: Px(6)},
			}, newLeaf(Style{Size: pxSize(30, 10)}))
			children := []*testNode{newLeaf(Style{Size: pxSize(40, 20), FlexShrink: Some(0)}), padded}
			if extraSibling {
				children = append(children, newLeaf(Style{Size: pxSize(0, 20), FlexShrink: Some(1)}))
			}
			r := newNode(Style{
				Display:       DisplayFlex,
				FlexDirection: Row,
				Size:          pxSize(200, 40),
			}, children...)
			computeLayout(r, definiteSpace(200))
			return padded
		}
		got := makePadded(false).layout().Size.Width
		want := makePadded(true).layout().Size.Width
		if got != want {
			t.Fatalf("padded width = %v, want %v", got, want)
		}
	})

	t.Run("flex-basis content and overflow fallback", func(t *testing.T) {
		fixed := newLeaf(Style{Size: pxSize(180, 20), FlexShrink: Some(0)})
		child := newNode(Style{
			Display:   DisplayFlex,
			FlexGrow:  1,
			FlexBasis: Content,
			MinSize:   Size[Length]{Width: Px(0)},
			Padding:   Rect[Length]{Left: Px(20), Right: Px(20)},
		}, newLeaf(Style{Size: pxSize(50, 10)}))
		root := newNode(Style{
			Display:       DisplayFlex,
			FlexDirection: Row,
			Size:          pxSize(200, 40),
		}, fixed, child)
		computeLayout(root, definiteSpace(200))
		// remaining = 20 < pbMain (40): falls back cleanly to normal flex path.
		if got := child.layout().Size.Width; got != 20 {
			t.Fatalf("overflow fallback width = %v, want 20", got)
		}
	})
}

func TestVerticalComputeSizeShortCircuitAndGridLazyMinContent(t *testing.T) {
	// Vertical computeSize short-circuit for flex (column & row) and grid.
	row := newNode(Style{
		Display:       DisplayFlex,
		FlexDirection: Row,
		Size:          Size[Length]{Height: Px(60)},
		MinSize:       Size[Length]{Height: Px(80)},
	}, newLeaf(Style{Size: pxSize(50, 20)}))
	gotH := measureChildSize(row, Size[Opt]{Height: Some(60)}, noneSize, maxContentSpaces, inherentSize, Vertical, Line[bool]{})
	if gotH != 80 {
		t.Fatalf("row vertical measure with min-height=80 got %v, want 80", gotH)
	}

	grid := newNode(Style{
		Display: DisplayGrid,
		Size:    Size[Length]{Height: Px(90)},
		GridTemplateColumns: []GridTemplateComponent{
			{Track: Track(Auto)},
		},
	}, newLeaf(Style{Size: pxSize(40, 20)}))
	gotGridH := measureChildSize(grid, noneSize, noneSize, maxContentSpaces, inherentSize, Vertical, Line[bool]{})
	if gotGridH != 90 {
		t.Fatalf("grid vertical measure with height=90 got %v, want 90", gotGridH)
	}

	// Grid with auto column + minmax(20px, auto) row where a wrapping child
	// causes column sizing to re-run and must still snapshot row min-content.
	wrapping := newNode(Style{
		Display:       DisplayFlex,
		FlexDirection: Column,
		AspectRatio:   Some(2),
	}, newLeaf(Style{Size: pxSize(40, 20)}))
	gridRerun := newNode(Style{
		Display: DisplayGrid,
		Size:    Size[Length]{Width: Px(300)},
		GridTemplateColumns: []GridTemplateComponent{
			{Track: Track(Auto)},
			{Track: Track(Fr(1))},
		},
		GridAutoRows: []TrackSizing{MinMax(Px(20), Auto)},
	}, wrapping, newLeaf(Style{Size: pxSize(100, 60)}))
	computeLayout(gridRerun, definiteSpace(300))
	if got := wrapping.layout().Size; got.Width < 120 || got.Height != 60 {
		t.Fatalf("grid rerun wrapping size = %v, want width>=120 height=60", got)
	}
}

func TestPixelRoundingFastPathParity(t *testing.T) {
	ratios := []float64{1, 1.5, 2, 2.625, 3}
	vals := []float32{-100, -12.5, -0.5, float32(copysignZero()), 0, 0.25, 0.5, 1, 12, 28, 73.5, 1280}
	for _, r := range ratios {
		for _, v := range vals {
			got := pixel(v, r)
			want := pixelFractional(float64(v) * r)
			if got != want {
				t.Errorf("pixel(%v, %v) = %v, want %v", v, r, got, want)
			}
		}
	}
}

func copysignZero() float64 {
	var z float64
	return -z
}
