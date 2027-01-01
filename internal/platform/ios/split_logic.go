package ios

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// This file builds on every system so host tests check UISplitViewController
// mode mapping and collapsed-split transition backdrop selection without UIKit.

// UISplitViewController's enumerations.
const (
	splitStyleDouble, splitStyleTriple = 1, 2

	splitColumnPrimary, splitColumnSupplementary, splitColumnSecondary, splitColumnCompact = 0, 1, 2, 3

	splitModeAutomatic, splitModeSecondaryOnly, splitModeOneBeside, splitModeOneOver = 0, 1, 2, 3
	splitModeTwoBeside, splitModeTwoOver, splitModeTwoDisplace                       = 4, 5, 6

	splitBehaviorAutomatic, splitBehaviorTile, splitBehaviorOverlay, splitBehaviorDisplace = 0, 1, 2, 3

	splitButtonNever = 1

	sizeClassCompact, sizeClassRegular = 1, 2
)

// The visibilities, as base.ColumnVisibility orders them, and their names
// in the component's props and events.
const (
	splitAll = iota
	splitDouble
	splitDetailOnly
)

var splitNames = []string{"all", "doubleColumn", "detailOnly"}

var splitColumnNames = []string{"sidebar", "content", "detail"}

// splitDisplayMode is the display mode that shows visibility with triple
// columns, as behavior lays them out: beside the detail where the columns
// tile, over it where they overlay, displacing it where they displace.
func splitDisplayMode(visibility int, triple bool, behavior int) int {
	switch {
	case visibility == splitDetailOnly:
		return splitModeSecondaryOnly
	case visibility == splitAll && triple:
		switch behavior {
		case splitBehaviorOverlay:
			return splitModeTwoOver
		case splitBehaviorDisplace:
			return splitModeTwoDisplace
		}
		return splitModeTwoBeside
	case behavior == splitBehaviorOverlay:
		// Two columns' all and three's double column: one column beside
		// or over the detail.
		return splitModeOneOver
	}
	return splitModeOneBeside
}

// splitColumnsOverlay reports whether a split width wide has room for its sidebar and content, of the widths the app gave as {min, ideal, max}, over the detail.
func splitColumnsOverlay(width float64, widths [2][]float64) bool {
	const system = 320 // UIKit's own for a column without a width.
	for _, w := range widths {
		if len(w) == 3 && w[1] > 0 {
			width -= w[1]
		} else {
			width -= system
		}
	}
	return width >= 0
}

// splitVisibilityOf is the visibility display mode mode shows with
// triple columns, -1 for automatic.
func splitVisibilityOf(mode int, triple bool) int {
	switch mode {
	case splitModeSecondaryOnly:
		return splitDetailOnly
	case splitModeOneBeside, splitModeOneOver:
		if triple {
			return splitDouble
		}
		return splitAll
	case splitModeTwoBeside, splitModeTwoOver, splitModeTwoDisplace:
		return splitAll
	}
	return -1
}

// splitCompactColumns is how many columns the collapsed split's stack
// shows for visibility: up to the first it shows.
func splitCompactColumns(visibility int, triple bool) int {
	switch visibility {
	case splitDouble:
		if triple {
			return 2
		}
		return 1
	case splitDetailOnly:
		if triple {
			return 3
		}
		return 2
	}
	return 1
}

// splitColumnsShown are the column indices present in a double or triple split.
func splitColumnsShown(triple bool) []int {
	if triple {
		return []int{0, 1, 2}
	}
	return []int{0, 2}
}

// splitColumnFor is the UISplitViewControllerColumn of column at.
func splitColumnFor(at int) int {
	switch at {
	case 0:
		return splitColumnPrimary
	case 1:
		return splitColumnSupplementary
	}
	return splitColumnSecondary
}

func splitFramesEqual(a, b map[string][]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, f := range a {
		if !slices.Equal(f, b[k]) {
			return false
		}
	}
	return true
}

// columnBackdropNode describes a view in a split column's tree so pure-Go logic
// can determine the opaque background color covering the column's corners.
type columnBackdropNode struct {
	Kind      driver.ViewKind
	Style     *driver.ViewStyle
	Frame     driver.Bounds
	TopScreen bool
	Children  []columnBackdropNode
}

// coversBounds reports whether frame covers viewport within half a point,
// matching opaqueRootBackdrop's rounding tolerance.
func coversBounds(frame, viewport driver.Bounds) bool {
	if viewport.Size.Width <= 0 || viewport.Size.Height <= 0 {
		return false
	}
	const eps driver.Points = 0.5
	return frame.Origin.X <= eps && frame.Origin.Y <= eps &&
		frame.Origin.X+frame.Size.Width >= viewport.Size.Width-eps &&
		frame.Origin.Y+frame.Size.Height >= viewport.Size.Height-eps
}

// columnBackdropColor returns the frontmost opaque solid background color that
// covers the entire column rooted at root, or 0 when the column's corners are
// see-through, blurred, glass, or covered by a gradient or translucent tint.
//
// A column's box may keep a non-zero Origin in core (for example, right after
// collapsing from an expanded layout) because splitView.follow shifts its
// container's bounds origin to match; root's local viewport starts at (0, 0).
func columnBackdropColor(root columnBackdropNode) driver.Color {
	at := driver.Bounds{Size: root.Frame.Size}
	if at.Size.Width <= 0 || at.Size.Height <= 0 {
		return 0
	}
	root.Frame = at
	return applyColumnBackdrop(0, root, at)
}

func applyColumnBackdrop(color driver.Color, n columnBackdropNode, viewport driver.Bounds) driver.Color {
	st := n.Style
	if st == nil {
		st = &driver.DefaultViewStyle
	}
	frame := n.Frame
	if n.TopScreen {
		frame = driver.Bounds{Size: frame.Size}
	}
	// The core may still mark a screen hidden when a swipe uncovers it.
	if (st.Hidden && !n.TopScreen) || st.Opacity <= 0 || !coversBounds(frame, viewport) {
		return color
	}
	inner := driver.Bounds{Size: frame.Size}
	if st.Opacity < 1 {
		if nodePaintsColumnBackdrop(n, inner) {
			return 0
		}
		return color
	}
	switch {
	case hasNonSolidColumnBackdrop(st):
		color = 0
	case st.Background&0xff == 0xff:
		color = st.Background
	case st.Background&0xff != 0:
		color = 0
	}
	if n.Kind != driver.KindView {
		return color
	}
	for _, child := range n.Children {
		color = applyColumnBackdrop(color, child, inner)
	}
	return color
}

func hasNonSolidColumnBackdrop(st *driver.ViewStyle) bool {
	if st == nil {
		return false
	}
	if st.Glass != driver.GlassNone {
		return true
	}
	return st.Effects != nil && (len(st.Effects.Gradients) > 0 || len(st.Effects.BackdropFilters) > 0)
}

func nodePaintsColumnBackdrop(n columnBackdropNode, viewport driver.Bounds) bool {
	st := n.Style
	if st == nil {
		st = &driver.DefaultViewStyle
	}
	if (st.Hidden && !n.TopScreen) || st.Opacity <= 0 {
		return false
	}
	if paintsBackground(st) || st.Glass != driver.GlassNone {
		return true
	}
	if n.Kind != driver.KindView {
		return false
	}
	for _, child := range n.Children {
		frame := child.Frame
		if child.TopScreen {
			frame = driver.Bounds{Size: frame.Size}
		}
		if coversBounds(frame, viewport) && nodePaintsColumnBackdrop(child, driver.Bounds{Size: frame.Size}) {
			return true
		}
	}
	return false
}

// compactSplitBackdrop returns the background color compactNav shows behind
// sliding columns: the arriving column's opaque background while a collapsed
// split is transitioning, and 0 (clear) when expanded or at rest.
func compactSplitBackdrop(collapsed, moving bool, arriving int, columnColor func(int) driver.Color) driver.Color {
	if !collapsed || !moving || arriving < 0 || columnColor == nil {
		return 0
	}
	return columnColor(arriving)
}
