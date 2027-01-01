package ios

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestColumnBackdropColor(t *testing.T) {
	vp := driver.Bounds{Size: driver.Size{Width: 390, Height: 844}}
	boxBg := driver.RGB(0x1f201f)
	stackBg := driver.RGB(0x252627)
	pageBg := driver.RGB(0x304050)
	childBg := driver.RGB(0x506070)

	styleWithBg := func(bg driver.Color) *driver.ViewStyle {
		st := driver.DefaultViewStyle
		st.Background = bg
		return &st
	}

	t.Run("zero or empty column is clear", func(t *testing.T) {
		if got := columnBackdropColor(columnBackdropNode{Kind: driver.KindView}); got != 0 {
			t.Fatalf("empty column = %#x, want 0", got)
		}
		if got := columnBackdropColor(columnBackdropNode{Kind: driver.KindView, Frame: vp}); got != 0 {
			t.Fatalf("unstyled column = %#x, want 0", got)
		}
	})

	t.Run("unstyled box and stack take top screen background", func(t *testing.T) {
		tree := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: vp,
			Children: []columnBackdropNode{{
				Kind:  driver.KindView,
				Frame: vp,
				Children: []columnBackdropNode{{
					Kind:      driver.KindView,
					TopScreen: true,
					Frame:     vp,
					Style:     styleWithBg(pageBg),
				}},
			}},
		}
		if got := columnBackdropColor(tree); got != pageBg {
			t.Fatalf("got %#x, want %#x", got, pageBg)
		}
	})

	t.Run("top screen covering child supplies background while partial overlays do not clobber it", func(t *testing.T) {
		edgeBar := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 98}},
			Style: styleWithBg(driver.RGBA(0xffffff, 0.2)),
		}
		fadeTop := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 24}},
			Style: &driver.ViewStyle{Opacity: 1, Effects: &driver.Effects{Gradients: make([]driver.GradientPaint, 1)}},
		}
		scrollWithDifferentContent := columnBackdropNode{
			Kind:  driver.KindScroll,
			Frame: vp,
			Children: []columnBackdropNode{{
				Kind:  driver.KindView,
				Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 1600}},
				Style: styleWithBg(driver.RGB(0x990000)),
			}},
		}
		tree := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: vp,
			Children: []columnBackdropNode{{
				Kind:  driver.KindView,
				Frame: vp,
				Children: []columnBackdropNode{{
					Kind:      driver.KindView,
					TopScreen: true,
					Frame:     vp,
					Children: []columnBackdropNode{
						{
							Kind:     driver.KindView,
							Frame:    vp,
							Style:    styleWithBg(childBg),
							Children: []columnBackdropNode{scrollWithDifferentContent, fadeTop},
						},
						edgeBar,
					},
				}},
			}},
		}
		if got := columnBackdropColor(tree); got != childBg {
			t.Fatalf("got %#x, want %#x", got, childBg)
		}
	})

	t.Run("padded child under non-transparent header does not cover top corners", func(t *testing.T) {
		tree := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: vp,
			Children: []columnBackdropNode{{
				Kind:      driver.KindView,
				TopScreen: true,
				Frame:     vp,
				Children: []columnBackdropNode{{
					Kind:  driver.KindView,
					Frame: driver.Bounds{Origin: driver.Point{Y: 98}, Size: driver.Size{Width: 390, Height: 746}},
					Style: styleWithBg(childBg),
				}},
			}},
		}
		if got := columnBackdropColor(tree); got != 0 {
			t.Fatalf("padded child got %#x, want 0", got)
		}
	})

	t.Run("styled column box shows through transparent stack and page", func(t *testing.T) {
		// ui.SplitView sets Background on ContentStyle and DetailStyle while a
		// page or plain view inside may leave its own background unset or driver.Transparent.
		tree := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: driver.Bounds{Origin: driver.Point{X: 580, Y: 0}, Size: vp.Size}, // shifted from expanded layout
			Style: styleWithBg(boxBg),
			Children: []columnBackdropNode{{
				Kind:  driver.KindView,
				Frame: vp,
				Children: []columnBackdropNode{{
					Kind:      driver.KindView,
					TopScreen: true,
					Frame:     vp,
					Style:     styleWithBg(driver.Transparent),
				}},
			}},
		}
		if got := columnBackdropColor(tree); got != boxBg {
			t.Fatalf("styled box with transparent page = %#x, want %#x", got, boxBg)
		}
	})

	t.Run("frontmost opaque layer overrides box and stack backgrounds", func(t *testing.T) {
		withStackOnly := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: vp,
			Style: styleWithBg(boxBg),
			Children: []columnBackdropNode{{
				Kind:  driver.KindView,
				Frame: vp,
				Style: styleWithBg(stackBg),
			}},
		}
		if got := columnBackdropColor(withStackOnly); got != stackBg {
			t.Fatalf("stack over box = %#x, want %#x", got, stackBg)
		}

		withPage := withStackOnly
		withPage.Children = []columnBackdropNode{{
			Kind:  driver.KindView,
			Frame: vp,
			Style: styleWithBg(stackBg),
			Children: []columnBackdropNode{{
				Kind:      driver.KindView,
				TopScreen: true,
				Frame:     vp,
				Style:     styleWithBg(pageBg),
			}},
		}}
		if got := columnBackdropColor(withPage); got != pageBg {
			t.Fatalf("page over stack and box = %#x, want %#x", got, pageBg)
		}
	})

	t.Run("hidden top screen uncovered by swipe still supplies its color while hidden child does not", func(t *testing.T) {
		hiddenScreen := driver.DefaultViewStyle
		hiddenScreen.Hidden = true
		hiddenScreen.Background = pageBg

		hiddenChild := driver.DefaultViewStyle
		hiddenChild.Hidden = true
		hiddenChild.Background = childBg

		tree := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: vp,
			Children: []columnBackdropNode{{
				Kind:      driver.KindView,
				TopScreen: true,
				Frame:     vp,
				Style:     &hiddenScreen,
				Children: []columnBackdropNode{{
					Kind:  driver.KindView,
					Frame: vp,
					Style: &hiddenChild,
				}},
			}},
		}
		if got := columnBackdropColor(tree); got != pageBg {
			t.Fatalf("hidden top screen = %#x, want %#x", got, pageBg)
		}
	})

	t.Run("full-viewport translucent, gradient, blur, glass, or reduced-opacity page clears underlying box", func(t *testing.T) {
		cases := []struct {
			name  string
			style driver.ViewStyle
		}{
			{"translucent background", driver.ViewStyle{Opacity: 1, Background: driver.RGBA(0xffffff, 0.4)}},
			{"reduced opacity with paint", driver.ViewStyle{Opacity: 0.6, Background: pageBg}},
			{"gradient", driver.ViewStyle{Opacity: 1, Background: pageBg, Effects: &driver.Effects{Gradients: make([]driver.GradientPaint, 1)}}},
			{"backdrop blur", driver.ViewStyle{Opacity: 1, Effects: &driver.Effects{BackdropFilters: []driver.Filter{{Kind: driver.FilterBlur, Amount: 12}}}}},
			{"liquid glass", driver.ViewStyle{Opacity: 1, Glass: driver.GlassRegular}},
		}
		for _, tc := range cases {
			st := tc.style
			tree := columnBackdropNode{
				Kind:  driver.KindView,
				Frame: vp,
				Style: styleWithBg(boxBg),
				Children: []columnBackdropNode{{
					Kind:      driver.KindView,
					TopScreen: true,
					Frame:     vp,
					Style:     &st,
				}},
			}
			if got := columnBackdropColor(tree); got != 0 {
				t.Errorf("%s: got %#x, want 0", tc.name, got)
			}
		}

		// A reduced-opacity wrapper that paints nothing at all leaves the box untouched.
		emptyHalfOpacity := driver.ViewStyle{Opacity: 0.5}
		tree := columnBackdropNode{
			Kind:  driver.KindView,
			Frame: vp,
			Style: styleWithBg(boxBg),
			Children: []columnBackdropNode{{
				Kind:  driver.KindView,
				Frame: vp,
				Style: &emptyHalfOpacity,
			}},
		}
		if got := columnBackdropColor(tree); got != boxBg {
			t.Errorf("empty reduced-opacity wrapper: got %#x, want %#x", got, boxBg)
		}
	})
}

func TestCompactSplitBackdrop(t *testing.T) {
	colors := [3]driver.Color{0, driver.RGB(0x1f201f), driver.RGB(0x2a2b2c)}
	calls := 0
	lookup := func(at int) driver.Color {
		calls++
		return colors[at]
	}

	// Expanded or at rest never queries column backgrounds and stays clear.
	if got := compactSplitBackdrop(false, true, 2, lookup); got != 0 || calls != 0 {
		t.Fatalf("expanded = (%#x, %d calls), want (0, 0)", got, calls)
	}
	if got := compactSplitBackdrop(true, false, 2, lookup); got != 0 || calls != 0 {
		t.Fatalf("resting = (%#x, %d calls), want (0, 0)", got, calls)
	}
	if got := compactSplitBackdrop(true, true, -1, lookup); got != 0 || calls != 0 {
		t.Fatalf("negative arriving = (%#x, %d calls), want (0, 0)", got, calls)
	}
	if got := compactSplitBackdrop(true, true, 1, nil); got != 0 {
		t.Fatalf("nil lookup = %#x, want 0", got)
	}

	// Moving in collapsed mode returns the arriving column's color (0 for a see-through sidebar).
	if got := compactSplitBackdrop(true, true, 0, lookup); got != 0 {
		t.Fatalf("see-through sidebar = %#x, want 0", got)
	}
	if got := compactSplitBackdrop(true, true, 1, lookup); got != colors[1] {
		t.Fatalf("content = %#x, want %#x", got, colors[1])
	}
	if got := compactSplitBackdrop(true, true, 2, lookup); got != colors[2] {
		t.Fatalf("detail = %#x, want %#x", got, colors[2])
	}
}

func TestSplitCompactColumnsAndModes(t *testing.T) {
	if got := splitColumnsShown(false); !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("double columns = %v, want [0 2]", got)
	}
	if got := splitColumnsShown(true); !slices.Equal(got, []int{0, 1, 2}) {
		t.Fatalf("triple columns = %v, want [0 1 2]", got)
	}
	for _, tc := range []struct {
		vis    int
		triple bool
		count  int
	}{
		{splitAll, false, 1},
		{splitDouble, false, 1},
		{splitDetailOnly, false, 2},
		{splitAll, true, 1},
		{splitDouble, true, 2},
		{splitDetailOnly, true, 3},
	} {
		if got := splitCompactColumns(tc.vis, tc.triple); got != tc.count {
			t.Errorf("splitCompactColumns(%d, %v) = %d, want %d", tc.vis, tc.triple, got, tc.count)
		}
	}
	for _, behavior := range []int{splitBehaviorTile, splitBehaviorOverlay, splitBehaviorDisplace} {
		for _, triple := range []bool{false, true} {
			for _, vis := range []int{splitAll, splitDouble, splitDetailOnly} {
				if !triple && vis == splitDouble {
					continue
				}
				mode := splitDisplayMode(vis, triple, behavior)
				if got := splitVisibilityOf(mode, triple); got != vis {
					t.Errorf("triple=%v behavior=%d vis=%d -> mode=%d -> vis=%d", triple, behavior, vis, mode, got)
				}
			}
		}
	}
}

func TestSplitColumnsOverlay(t *testing.T) {
	const phone, tablet = 393, 744
	given := [2][]float64{{240, 280, 360}, {0, 300, 0}}
	for _, c := range []struct {
		width  float64
		widths [2][]float64
		want   bool
	}{
		{phone, given, false},
		{tablet, given, true},
		{phone, [2][]float64{{100, 150, 150}, {100, 150, 150}}, true},
		{phone, [2][]float64{}, false},
		{639, [2][]float64{}, false},
		{640, [2][]float64{}, true},
	} {
		if got := splitColumnsOverlay(c.width, c.widths); got != c.want {
			t.Errorf("a split %v wide with columns %v overlays them: %v, want %v", c.width, c.widths, got, c.want)
		}
	}
}
