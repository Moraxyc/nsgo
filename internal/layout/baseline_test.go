package layout

import "testing"

// line is a leaf w by h points whose first line's baseline is baseline below its top.
func line(style Style, w, h, baseline float32) *testNode {
	n := newLeaf(style)
	n.content = func(Size[Opt], Size[AvailableSpace]) Size[float32] { return Size[float32]{w, h} }
	n.baseline = Some(baseline)
	return n
}

func TestBaselineAlignedLeavesShareTheirFirstBaseline(t *testing.T) {
	row := Style{Display: DisplayFlex, AlignItems: alignOf(AlignBaseline)}
	column := Style{Display: DisplayFlex, FlexDirection: Column}
	padded := Style{Padding: Rect[Length]{Top: Px(3), Bottom: Px(5)}, Border: Rect[Length]{Top: Px(1)}}
	for _, tc := range []struct {
		name  string
		style Style
		// wrap puts the small line in the row.
		wrap func(small *testNode) *testNode
		// top is where the first baseline is in what the row holds.
		top   float32
		small Style
	}{
		{"leaf", row, func(n *testNode) *testNode { return n }, 7, Style{}},
		{"padding and border", row, func(n *testNode) *testNode { return n }, 11, padded},
		{"margin", row, func(n *testNode) *testNode { return n }, 7, Style{Margin: Rect[Length]{Top: Px(6)}}},
		{"in a column", row, func(n *testNode) *testNode { return newNode(column, n, line(Style{}, 10, 10, 2)) }, 7, Style{}},
		{"in a block", row, func(n *testNode) *testNode { return newNode(Style{Display: DisplayBlock}, n) }, 7, Style{}},
		{"grid", Style{Display: DisplayGrid, AlignItems: alignOf(AlignBaseline), GridTemplateColumns: []GridTemplateComponent{{Track: Track(MaxContent)}, {Track: Track(MaxContent)}}},
			func(n *testNode) *testNode { return n }, 7, Style{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			big := line(Style{}, 40, 38, 30)
			small := tc.wrap(line(tc.small, 20, 10, 7))
			root := newNode(tc.style, big, small)
			computeLayout(root, definiteSpace(300))
			if a, b := big.layout().Location.Y+30, small.layout().Location.Y+tc.top; a != b {
				t.Errorf("first baselines at %v and %v", a, b)
			}
		})
	}
}

func TestOnlyBaselineAlignmentAsksForBaselines(t *testing.T) {
	text := line(Style{}, 20, 10, 7)
	root := newNode(Style{Display: DisplayFlex, AlignItems: alignOf(AlignCenter)}, line(Style{}, 40, 38, 30), newNode(Style{Display: DisplayBlock}, text))
	computeLayout(root, definiteSpace(300))
	if text.baselines != 0 {
		t.Errorf("a centered row asked a text for its baseline %d times", text.baselines)
	}
	text.baseline = Some(5)
	if !MeasuresAsBefore(text) {
		t.Error("a text of another baseline lays a centered row out again")
	}
}

func TestABaselineAloneLaysItsRowOutAgain(t *testing.T) {
	text := line(Style{}, 20, 10, 7)
	root := newNode(Style{Display: DisplayFlex, AlignItems: alignOf(AlignBaseline)}, line(Style{}, 40, 38, 30), text)
	computeLayout(root, definiteSpace(300))
	if !MeasuresAsBefore(text) {
		t.Error("an unchanged text does not measure as before")
	}
	text.baseline = Some(5)
	if MeasuresAsBefore(text) {
		t.Fatal("a text of another baseline measures as before")
	}
	for _, n := range []*testNode{text, root} {
		n.state.Invalidate()
	}
	computeLayout(root, definiteSpace(300))
	if y := text.layout().Location.Y; y != 25 {
		t.Errorf("the text is at %v, want 25", y)
	}
}
