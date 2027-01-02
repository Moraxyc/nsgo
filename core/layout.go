package core

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/layout"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// Layout runs NSGo's port of Taffy (core/internal/layout): CSS flexbox,
// grid and block layout. Each shadow node with a native view is a layout
// node whose children are its native children, regions flattened and
// overlays and modals left out; those are layout roots of their own, sized
// against their host. Styles map onto CSS with React Native's defaults, as
// NSH maps its styles onto Taffy's.

// ceil rounds a text's size up to a device pixel of ratio pixels per
// point, as NSH's ceil_to_pixel does, so that rendering never truncates a
// glyph. A size that is a whole pixel but for float32 (56 / 2.625 * 2.625
// is 56.000004) stays that pixel; one really over it takes the next.
func ceil(p Points, ratio float32) Points {
	if ratio <= 0 {
		ratio = 1
	}
	v := float32(p)
	up := max(float32(math.Ceil(float64(v*ratio-1e-3))), 0) / ratio
	if up < v {
		up += 1 / ratio
	}
	return Points(up)
}

// roundPixel rounds a width to a device pixel of ratio pixels per point using
// layout.Round's half-up rule so a growing input at a whole-pixel position is
// measured at its final rounded content width on the first layout pass.
func roundPixel(p Points, ratio float32) Points {
	if ratio <= 0 {
		ratio = 1
	}
	r := float64(ratio)
	px := float64(p) * r
	if t := math.Trunc(px); t != px {
		px = math.Floor(math.Round(px*64)*(1.0/64.0) + 0.5)
	}
	return Points(float32(px / r))
}

// borders returns the border widths layout uses.
func (s *Style) borders() Edges {
	if s.BorderStyle == BorderNone || s.BorderStyle == BorderHidden {
		return Edges{}
	}
	if s.Borders != (Edges{}) {
		return validEdges(s.Borders, false)
	}
	return All(validEdge(s.BorderWidth, false))
}

// The layout.Node methods.

func (n *node) ChildCount() int { return len(n.flatChildren()) }

func (n *node) Child(i int) layout.Node { return n.flatChildren()[i] }

var zeroLayout layout.Layout

func (n *node) LayoutState() *layout.State {
	if n.lstate == nil {
		st := &layout.State{SkipAnswers: n.text == nil}
		if n.owner != nil && n.owner.rt.workObserved {
			st.SetBeginWork(n.owner.BeginWork)
		}
		n.lstate = st
	}
	return n.lstate
}

func (n *node) roundedLayout() *layout.Layout {
	if n.lstate == nil {
		return &zeroLayout
	}
	return &n.lstate.Rounded
}

func (n *node) unroundedLayout() *layout.Layout {
	if n.lstate == nil {
		return &zeroLayout
	}
	return &n.lstate.Unrounded
}

func (n *node) invalidateLayout() bool {
	return n.lstate != nil && n.lstate.Invalidate()
}

func (n *node) layoutRounds() uint64 {
	if n.lstate == nil {
		return 0
	}
	return n.lstate.Rounds()
}

func (n *node) Style() *layout.Style {
	if n.lstyle == nil {
		ls := n.layoutStyle()
		if n.owner != nil {
			n.reportIgnoredMinimum()
			n.lstyle = n.owner.rt.internLayoutStyle(&ls)
		} else {
			cp := ls
			n.lstyle = &cp
		}
	}
	return n.lstyle
}

// Measure measures a leaf's content: its text, a field's line, an image's declared size or an em canvas's measured box. Views have none.
func (n *node) Measure(known layout.Size[layout.Opt], available layout.Size[layout.AvailableSpace]) layout.Size[float32] {
	var m Size
	switch {
	case n.text != nil:
		// available is the content box: a known size is the border box,
		// so measuring at it would ignore the text's own padding.
		// Unwrapped lines extend as far as they need, whatever the space.
		limit := Auto
		if n.text.writingMode.IsVertical() {
			switch {
			case n.text.noWrap:
			case available.Height.Kind == layout.SpaceDefinite:
				limit = Points(available.Height.Value)
				if available.Height.Fit && !known.Height.Valid {
					limit = n.text.fitContent(limit, available.Height.Max)
				}
			case known.Height.Valid:
				limit = Points(known.Height.Value)
			case available.Height.Kind == layout.SpaceMinContent:
				limit = n.text.minContent()
			}
		} else {
			switch {
			case n.text.noWrap:
			case available.Width.Kind == layout.SpaceDefinite:
				limit = Points(available.Width.Value)
				if available.Width.Fit && !known.Width.Valid {
					limit = n.text.fitContent(limit, available.Width.Max)
				}
			case known.Width.Valid:
				limit = Points(known.Width.Value)
			case available.Width.Kind == layout.SpaceMinContent:
				limit = n.text.minContent()
			}
		}
		if !limit.IsAuto() {
			limit = max(limit, 0)
		}
		if n.text.resolved {
			m = n.text.size(limit)
		}
		m = Size{Width: ceil(m.Width, n.text.ratio), Height: ceil(m.Height, n.text.ratio)}
	case n.input != nil:
		m = n.input.measure(known, available)
	case n.image != nil:
		if nat := n.image.naturalSize(); nat.Width > 0 && nat.Height > 0 {
			m = fitNatural(nat, known)
		}
	case n.icon != nil:
		m = fitNatural(n.icon.naturalSize(), known)
	case n.canvas != nil && n.canvas.em != nil:
		em := n.canvas.em
		if em.measure == nil {
			m = fitNatural(em.naturalSize(), known)
			break
		}
		width := Auto
		switch {
		case available.Width.Kind == layout.SpaceDefinite:
			width = Points(max(available.Width.Value, 0))
		case known.Width.Valid:
			width = Points(max(known.Width.Value, 0))
		case available.Width.Kind == layout.SpaceMinContent:
			width = 0
		}
		fs := em.fontSize
		if fs <= 0 {
			fs = DefaultFontSize
		}
		box := em.boxAt(width, fs)
		m = Size{Width: Points(max(box.Width, 0)) * fs, Height: Points(max(box.Ascent, 0)+max(box.Descent, 0)) * fs}
	case n.native != nil:
		m = n.native.size
		if !n.native.control {
			m = fitNatural(m, known)
		}
	default:
		return layout.Size[float32]{}
	}
	return layout.Size[float32]{
		Width:  known.Width.Or(float32(m.Width)),
		Height: known.Height.Or(float32(m.Height)),
	}
}

// FirstBaseline returns the first baseline of a text laid out in content, on the device pixel its glyphs are drawn on, so that texts of other sizes beside it are on the same one. Other leaves have none and align by their bottom edge.
func (n *node) FirstBaseline(content layout.Size[float32]) layout.Opt {
	if n.text == nil {
		return layout.None
	}
	y, ok := n.text.firstBaseline(Size{Width: Points(content.Width), Height: Points(content.Height)})
	if !ok {
		return layout.None
	}
	ratio := n.text.ratio
	if ratio <= 0 {
		ratio = 1
	}
	return layout.Some(float32(math.Round(float64(y)*float64(ratio)) / float64(ratio)))
}

// fitNatural fits a leaf's natural size to the sizes layout already knows.
func fitNatural(nat Size, known layout.Size[layout.Opt]) Size {
	w, h := known.Width, known.Height
	switch {
	case !w.Valid && !h.Valid:
		return nat
	// A size with one dimension 0 asks for the other alone, as a bar as
	// wide as it is placed.
	case !h.Valid && nat.Width <= 0:
		return Size{Height: nat.Height}
	case !w.Valid && nat.Height <= 0:
		return Size{Width: nat.Width}
	case !w.Valid && nat.Height > 0:
		return Size{Width: Points(h.Value) * nat.Width / nat.Height}
	case !h.Valid && nat.Width > 0:
		return Size{Height: Points(w.Value) * nat.Height / nat.Width}
	}
	return Size{}
}

// markLayout marks n and its ancestors for layout, dropping their cached
// results, up to the first relayout boundary on the way, n included,
// which the next layout lays out on its own. Regions are never laid out
// themselves, so they pass the mark on. Overlays and modals are placed
// by the root's layout, and a text sizes its attachments as it resolves,
// so the mark goes on from them. The fast text path lays nothing out, so
// a mark keeps the next commit off it.
func (t *Tree) markLayout(n *node) {
	t.fastTextsOverflow = true
	stops := true
	for p := n; p != nil; p = p.parent {
		p.layoutDirty = true
		p.invalidateLayout()
		if p.hoist != nil {
			stops = false
		}
		if p.attach != nil && p.parent != nil {
			t.markResolve(p.parent)
		}
		if stops && t.boundary(p) {
			if !p.queued {
				p.queued = true
				t.boundaries = append(t.boundaries, p)
			}
			return
		}
	}
}

// boundary reports whether n is a relayout boundary (layout.Boundary):
// a view in its parent's flow whose size nothing inside can change. A
// view whose style changed is none: its own size may have.
func (t *Tree) boundary(n *node) bool {
	if n.kind == 0 || n.isRoot || n.lstyle == nil || n.deleted || n.hoist != nil || n.attach != nil || n.accessory != nil || n.pip != nil ||
		n.headerView || n.inputBar {
		return false
	}
	p := n.nativeParent()
	return p != nil && p.lstyle != nil && !p.deleted && layout.Boundary(n, p.lstyle)
}

// relayoutBoundaries lays out again the boundaries a change inside
// marked, each with what its parent gave it last; one that gives back
// what it gave before leaves its parent's layout standing and only its
// subtree's frames change, another marks its parent, as a change of its
// own would. It reports whether it laid any out.
func (t *Tree) relayoutBoundaries() (relaid, cullDirty bool) {
	// The deepest first, popped from the end: an outer boundary laid out
	// from its caches leaves an inner one's subtree as it was, and its
	// frames would clear the inner one's mark unlaid.
	if len(t.boundaries) > 1 {
		depth := func(n *node) int {
			d := 0
			for p := n.parent; p != nil; p = p.parent {
				d++
			}
			return d
		}
		slices.SortStableFunc(t.boundaries, func(a, b *node) int { return depth(a) - depth(b) })
	}
	for len(t.boundaries) > 0 {
		last := len(t.boundaries) - 1
		b := t.boundaries[last]
		t.boundaries[last] = nil // the array outlives the pop; a slot left set keeps a removed subtree
		t.boundaries = t.boundaries[:last]
		b.queued = false
		if b.deleted || !b.layoutDirty {
			continue
		}
		// Moved or restyled since, it is no longer one on its own.
		origin, ok := t.layoutOrigin(b)
		if !ok || !t.boundary(b) {
			if p := b.nativeParent(); p != nil {
				t.markLayout(p)
			}
			continue
		}
		syncScrollAxes(b)
		if bs := b.unroundedLayout().Size; bs.Width > 0 {
			t.batchMeasureTexts(b, Size{Width: Points(bs.Width), Height: Points(bs.Height)}, true)
		}
		if !layout.Relayout(b) {
			if p := b.nativeParent(); p != nil {
				t.markLayout(p)
			}
			continue
		}
		layout.RoundFrom(b, origin, t.ratio)
		t.syncFrames(b)
		relaid = true
		inList := false
		for q := b; q != nil; q = q.nativeParent() {
			if q.list != nil {
				inList = true
				break
			}
		}
		if inList {
			t.cullScrolled(b)
		} else {
			cullDirty = true
		}
	}
	return relaid, cullDirty
}

// layoutOrigin is where the box n's layout is relative to is in n's
// layout root, unrounded, as Round carries it down: the sum of its
// ancestors' locations up to the root. It reports false where an
// ancestor is out of flow in a parent that does not contain it.
func (t *Tree) layoutOrigin(n *node) (layout.Point[float32], bool) {
	var o layout.Point[float32]
	for a := n.nativeParent(); a != nil; a = a.nativeParent() {
		l := a.unroundedLayout()
		o.X += l.Location.X
		o.Y += l.Location.Y
		if a.isRoot {
			return o, true
		}
		if p := a.nativeParent(); a.style.Position == Absolute && (p == nil || p.style.Position == Static) {
			return o, false
		}
	}
	return o, false
}

var overlayTracks = []layout.GridTemplateComponent{{Track: layout.Track(layout.Auto)}}

var overlayLine = layout.Line[layout.GridPlacement]{
	Start: layout.GridPlacement{Kind: layout.PlacementLine, Line: 1},
	End:   layout.GridPlacement{Kind: layout.PlacementLine, Line: 2},
}

// layoutStyle maps n's style onto a CSS style with React Native's
// defaults, as NSH does.
func (n *node) layoutStyle() layout.Style {
	s := n.style
	var l layout.Style

	switch s.Display {
	case DisplayNone:
		// A covered screen keeps its place in the layout: only its view hides.
		if !n.covered {
			l.Display = layout.DisplayNone
		}
	case DisplayGrid, DisplayOverlay:
		l.Display = layout.DisplayGrid
	case DisplayBlock:
		l.Display = layout.DisplayBlock
	}
	l.Position = layout.PositionRelative
	switch s.Position {
	case Absolute:
		l.Position = layout.PositionAbsolute
	case Static:
		l.Position = layout.PositionStatic
	case Fixed:
		// A fixed node is a layout root, placed absolutely in its host.
		l.Position = layout.PositionAbsolute
	}
	direction := s.Direction
	if direction == 0 && s.RowByDefault {
		direction = Row
	}
	switch direction {
	case Row:
		l.FlexDirection = layout.Row
	case RowReverse:
		l.FlexDirection = layout.RowReverse
	case ColumnReverse:
		l.FlexDirection = layout.ColumnReverse
	default:
		l.FlexDirection = layout.Column
	}
	switch s.Wrap {
	case Wrap:
		l.FlexWrap = layout.Wrap
	case WrapReverse:
		l.FlexWrap = layout.WrapReverse
	}
	if s.FlexGrow > 0 && isFinite32(s.FlexGrow) {
		l.FlexGrow = s.FlexGrow
	} else if n.scroll != nil {
		l.FlexGrow = n.scroll.contentGrow
	}
	l.FlexShrink = layout.Some(n.defaultFlexShrink())
	l.FlexBasis = sizeLayout(s.FlexBasis)

	l.Size = layout.Size[layout.Length]{Width: sizeLayout(s.Width), Height: sizeLayout(s.Height)}
	// Yoga has no automatic minimum size: an unset minimum is 0.
	l.MinSize = layout.Size[layout.Length]{Width: lengthMinLayout(s.MinWidth), Height: lengthMinLayout(s.MinHeight)}
	l.MaxSize = layout.Size[layout.Length]{Width: sizeLayout(s.MaxWidth), Height: sizeLayout(s.MaxHeight)}
	if s.AspectRatio > 0 && isFinite32(s.AspectRatio) {
		l.AspectRatio = layout.Some(s.AspectRatio)
	}
	if s.BoxSizing == ContentBox {
		l.BoxSizing = layout.ContentBox
	}

	l.Inset = layout.Rect[layout.Length]{Left: lengthLayout(s.Left), Right: lengthLayout(s.Right),
		Top: lengthLayout(s.Top), Bottom: lengthLayout(s.Bottom)}
	if s.Position == Sticky {
		// Its insets are where it sticks, not offsets.
		l.Inset = layout.Rect[layout.Length]{}
	}
	l.Margin = edgesLayout(s.Margin, s.MarginPercent, true)
	for _, side := range [...]struct {
		bit Sides
		dst *layout.Length
	}{{SideTop, &l.Margin.Top}, {SideRight, &l.Margin.Right}, {SideBottom, &l.Margin.Bottom}, {SideLeft, &l.Margin.Left}} {
		if s.AutoMargin&side.bit != 0 {
			*side.dst = layout.Auto
		}
	}
	l.Padding = edgesLayout(s.Padding, s.PaddingPercent, false)
	if sc := n.screen; sc != nil && sc.pad > 0 {
		// The content goes below the system header.
		l.Padding.Top = layout.Px(float32(validEdge(s.Padding.Top, false) + sc.pad))
	}
	if tb := n.table; tb != nil {
		// The views in its rows are as wide as its cards, one under the other until it reports where they are.
		l.Padding = layout.Rect[layout.Length]{Left: layout.Px(float32(tb.left)), Right: layout.Px(float32(tb.right)), Top: layout.Px(0), Bottom: layout.Px(0)}
	}
	l.Border = edgesLayout(s.borders(), 0, false)
	rowGap, colGap := s.Gap, s.Gap
	if s.RowGap != 0 {
		rowGap = s.RowGap
	}
	if s.ColumnGap != 0 {
		colGap = s.ColumnGap
	}
	l.Gap = layout.Size[layout.Length]{Width: layout.Px(float32(colGap)), Height: layout.Px(float32(rowGap))}

	l.AlignItems = s.AlignItems.items()
	if n.attach != nil && s.AlignItems == 0 {
		// An attachment takes its content's size: stretched across the space it is laid out in, a leaf sized by its aspect, as an icon or an Em canvas, would fill it.
		l.AlignItems = AlignStart.items()
	}
	l.AlignSelf = s.AlignSelf.items()
	l.JustifyItems = s.JustifyItems.items()
	l.JustifySelf = s.JustifySelf.items()
	l.AlignContent = s.AlignContent.content()
	l.JustifyContent = s.JustifyContent.layout()
	if s.Display == DisplayOverlay {
		// ZStack maps horizontal JustifyContent onto JustifyItems when
		// JustifyItems is unset so .Center(), .JustifyStart(), .JustifyEnd()
		// align children within the shared cell while the single auto track
		// still stretches to fill an explicit container size.
		if s.JustifyItems == 0 && s.JustifyContent != 0 {
			switch s.JustifyContent {
			case JustifyStart:
				l.JustifyItems = AlignStart.items()
			case JustifyCenter:
				l.JustifyItems = AlignCenter.items()
			case JustifyEnd:
				l.JustifyItems = AlignEnd.items()
			}
			l.JustifyContent.Keyword = layout.ContentNormal
		}
	}
	// An unset align-content is React Native's flex-start outside grids,
	// where CSS's normal would stretch wrapped lines; grids keep normal, so
	// their auto tracks stretch.
	if l.Display != layout.DisplayGrid && l.AlignContent.Keyword == layout.ContentNormal {
		l.AlignContent.Keyword = layout.ContentFlexStart
	}

	// Hidden clips in layout as well as in paint: what a box clips away
	// must not reach an enclosing scroll view's content. Clip, not Hidden,
	// which would also make the box a scroll container with no automatic
	// minimum size.
	x, y := s.overflow()
	l.Overflow = layout.Point[layout.Overflow]{X: x.layout(), Y: y.layout()}
	if n.input != nil {
		// Text inputs clip/scroll their own text internally and must not
		// propagate scrollable overflow into an enclosing scroll view.
		l.Overflow = layout.Point[layout.Overflow]{X: layout.OverflowClip, Y: layout.OverflowClip}
	}

	if t := s.GridTemplateColumns; t != "" {
		if g, err := n.owner.rt.parseTemplate(t); err == nil {
			l.GridTemplateColumns, l.GridTemplateColumnNames = g.tracks, g.names
		}
	} else if s.Display == DisplayOverlay {
		l.GridTemplateColumns = overlayTracks
	}
	if t := s.GridTemplateRows; t != "" {
		if g, err := n.owner.rt.parseTemplate(t); err == nil {
			l.GridTemplateRows, l.GridTemplateRowNames = g.tracks, g.names
		}
	} else if s.Display == DisplayOverlay {
		l.GridTemplateRows = overlayTracks
	}
	if t := s.GridAutoColumns; t != "" {
		if g, err := n.owner.rt.parseTemplate(t); err == nil {
			l.GridAutoColumns = g.auto
		}
	}
	if t := s.GridAutoRows; t != "" {
		if g, err := n.owner.rt.parseTemplate(t); err == nil {
			l.GridAutoRows = g.auto
		}
	}
	switch s.GridAutoFlow {
	case FlowColumn:
		l.GridAutoFlow = layout.FlowColumn
	case FlowRowDense:
		l.GridAutoFlow = layout.FlowRowDense
	case FlowColumnDense:
		l.GridAutoFlow = layout.FlowColumnDense
	}
	l.GridRow = layout.Line[layout.GridPlacement]{Start: s.GridRow.Start.layout(), End: s.GridRow.End.layout()}
	l.GridColumn = layout.Line[layout.GridPlacement]{Start: s.GridColumn.Start.layout(), End: s.GridColumn.End.layout()}
	if p := n.nativeParent(); p != nil && p.style.Display == DisplayOverlay {
		if s.GridRow == (GridLines{}) {
			l.GridRow = overlayLine
		}
		if s.GridColumn == (GridLines{}) {
			l.GridColumn = overlayLine
		}
	}

	// A scroll view's content may overflow along its axis; a horizontal one
	// lays its content out in a row.
	horizontalScroll := n.scroll != nil && n.scroll.config.Horizontal
	if n.scroll != nil {
		if horizontalScroll {
			l.FlexDirection = layout.Row
			l.Overflow.X = layout.OverflowScroll
		} else {
			l.Overflow.Y = layout.OverflowScroll
		}
	}

	// Right to left, left and right swap, as in React Native. A horizontal
	// scroll view lays its content out left to right with its own sides as
	// written, and its children's frames are mirrored: that swaps the
	// children's sides already, so layout gets each on the other one.
	if n.rtl {
		l.Margin.Left, l.Margin.Right = mirroredOr(l.Margin.Left, l.Margin.Right, layout.Px(0), s.PhysicalEdges.Margin)
		l.Inset.Left, l.Inset.Right = mirroredOr(l.Inset.Left, l.Inset.Right, layout.Auto, s.PhysicalEdges.Inset)
	}
	if !n.isRoot {
		if p := n.nativeParent(); p != nil && p.mirrorsContent() {
			l.Margin.Left, l.Margin.Right = l.Margin.Right, l.Margin.Left
		}
		if b := n.insetParent(); b != nil && b.mirrorsContent() {
			l.Inset.Left, l.Inset.Right = l.Inset.Right, l.Inset.Left
		}
	}
	if n.rtl {
		if !horizontalScroll {
			l.Direction = layout.RTL
			l.Padding.Left, l.Padding.Right = mirroredOr(l.Padding.Left, l.Padding.Right, layout.Px(0), s.PhysicalEdges.Padding)
			l.Border.Left, l.Border.Right = mirrored(l.Border.Left, l.Border.Right, n.style.PhysicalBorders.Widths)
		}
	}

	// Roots are placed by core: the root view and modals fill their host, overlays size to their content. A fixed view keeps its position and insets, which layout.Compute resolves against its host as for an absolute child.
	if n.isRoot {
		if n.hoist == nil || !n.hoist.fixed {
			l.Position = layout.PositionRelative
			l.Inset = layout.Rect[layout.Length]{}
		}
		if n.fill != nil {
			l.Size = layout.Size[layout.Length]{Width: layout.Px(float32(n.fill.Width)), Height: layout.Px(float32(n.fill.Height))}
			l.MinSize, l.MaxSize = layout.Size[layout.Length]{}, layout.Size[layout.Length]{}
		}
		if h := n.hoist; h != nil && h.held > 0 {
			// A max height of its own below the room stays.
			if m := l.MaxSize.Height; m.Unit != layout.UnitPx || m.Value > float32(h.held) {
				l.MaxSize.Height = layout.Px(float32(h.held))
			}
		}
		if h := n.hoist; h != nil && h.heldWidth > 0 {
			// A max width of its own within the room stays.
			if m := l.MaxSize.Width; m.Unit != layout.UnitPx || m.Value > float32(h.heldWidth) {
				l.MaxSize.Width = layout.Px(float32(h.heldWidth))
			}
		}
		if a := n.accessory; a != nil {
			l.Size.Width = layout.Px(float32(a.width))
			l.MinSize.Width, l.MaxSize.Width = layout.Auto, layout.Auto
		}
		if n.headerView && n.parent != nil && n.parent.screen != nil && n.parent.screen.view == n {
			sn := n.parent.screen
			if sn.titleLaidWidth > 0 {
				if sn.titleFills {
					l.Size.Width = layout.Px(float32(sn.titleLaidWidth))
					l.MinSize.Width, l.MaxSize.Width = layout.Auto, layout.Auto
				} else {
					l.MaxSize.Width = layout.Px(float32(sn.titleLaidWidth))
				}
			}
		}
	}
	return l
}

func lengthLayout(l Length) layout.Length {
	if p, ok := l.Points(); ok {
		return layout.Px(float32(p))
	}
	if pct, ok := l.Percent(); ok {
		return layout.Percent(pct / 100)
	}
	return layout.Auto
}

// sizeLayout maps a size (width, height, min/max sizes, flex-basis), which
// may be intrinsic. Negative or non-finite values are dropped as unset, as
// CSS drops them.
func sizeLayout(l Length) layout.Length {
	switch l {
	case MinContent:
		return layout.MinContent
	case MaxContent:
		return layout.MaxContent
	case FitContent:
		return layout.FitContent
	}
	if p, ok := l.Points(); ok {
		if p < 0 || !isFinite32(float32(p)) {
			return layout.Auto
		}
		return layout.Px(float32(p))
	}
	if pct, ok := l.Percent(); ok {
		if pct < 0 || !isFinite32(pct) {
			return layout.Auto
		}
		return layout.Percent(pct / 100)
	}
	return layout.Auto
}

// reportIgnoredMinimum logs once that a minimum size is an intrinsic keyword where layout measures none, outside flex items.
func (n *node) reportIgnoredMinimum() {
	s := n.style
	intrinsic := func(l Length) bool { return l == MinContent || l == MaxContent || l == FitContent }
	if !intrinsic(s.MinWidth) && !intrinsic(s.MinHeight) {
		return
	}
	p := n.nativeParent()
	if !n.isRoot && s.Position != Absolute && s.Position != Fixed && p != nil && (p.style.Display == 0 || p.style.Display == DisplayFlex) {
		return
	}
	const key = "minimum\x00intrinsic"
	if _, seen := n.owner.rt.reported.Get(key); !seen {
		n.owner.rt.reported.Put(key, true)
		logging.Warnf("core: MinWidth and MinHeight ignore MinContent, MaxContent and FitContent on views that are not flex items, such as a grid's children and absolute views")
	}
}

// lengthMinLayout maps a minimum size: unset (and invalid negative/non-finite
// values) is 0, as in Yoga, and AutoMinimum is CSS's automatic minimum.
func lengthMinLayout(l Length) layout.Length {
	if l.IsAuto() {
		return layout.Px(0)
	}
	if l == AutoMinimum {
		return layout.Auto
	}
	if res := sizeLayout(l); res != layout.Auto {
		return res
	}
	return layout.Px(0)
}

// validEdge is a side of a margin, padding or border, or 0 for one CSS drops:
// a non-finite one, such as Auto, or a negative one unless negative allows it,
// as margins do.
func validEdge(p Points, negative bool) Points {
	if !isFinite32(float32(p)) || p < 0 && !negative {
		return 0
	}
	return p
}

func validEdges(e Edges, negative bool) Edges {
	return Edges{
		Top:    validEdge(e.Top, negative),
		Right:  validEdge(e.Right, negative),
		Bottom: validEdge(e.Bottom, negative),
		Left:   validEdge(e.Left, negative),
	}
}

func edgesLayout(e Edges, percent Sides, negative bool) layout.Rect[layout.Length] {
	length := func(p Points, side Sides) layout.Length {
		p = validEdge(p, negative)
		if percent&side != 0 {
			return layout.Percent(float32(p) / 100)
		}
		return layout.Px(float32(p))
	}
	return layout.Rect[layout.Length]{Left: length(e.Left, SideLeft), Right: length(e.Right, SideRight),
		Top: length(e.Top, SideTop), Bottom: length(e.Bottom, SideBottom)}
}

func (o Overflow) layout() layout.Overflow {
	switch o {
	case Hidden:
		return layout.OverflowClip
	case OverflowScroll:
		return layout.OverflowScroll
	}
	return layout.OverflowVisible
}

// items maps an align-items, align-self, justify-items or justify-self
// value; start and end are flex-start and flex-end.
func (a Align) items() layout.Align {
	var k layout.AlignKeyword
	switch a {
	case AlignStretch:
		k = layout.AlignStretch
	case AlignStart:
		k = layout.AlignFlexStart
	case AlignCenter:
		k = layout.AlignCenter
	case AlignEnd:
		k = layout.AlignFlexEnd
	case AlignBaseline:
		k = layout.AlignBaseline
	}
	return layout.Align{Keyword: k}
}

// content maps an align-content value.
func (a Align) content() layout.AlignContent {
	k := layout.ContentNormal
	switch a {
	case AlignStretch:
		k = layout.ContentStretch
	case AlignStart:
		k = layout.ContentFlexStart
	case AlignCenter:
		k = layout.ContentCenter
	case AlignEnd:
		k = layout.ContentFlexEnd
	case AlignSpaceBetween:
		k = layout.ContentSpaceBetween
	case AlignSpaceAround:
		k = layout.ContentSpaceAround
	case AlignSpaceEvenly:
		k = layout.ContentSpaceEvenly
	}
	return layout.AlignContent{Keyword: k}
}

func (j Justify) layout() layout.AlignContent {
	k := layout.ContentNormal
	switch j {
	case JustifyStart:
		k = layout.ContentFlexStart
	case JustifyCenter:
		k = layout.ContentCenter
	case JustifyEnd:
		k = layout.ContentFlexEnd
	case JustifySpaceBetween:
		k = layout.ContentSpaceBetween
	case JustifySpaceAround:
		k = layout.ContentSpaceAround
	case JustifySpaceEvenly:
		k = layout.ContentSpaceEvenly
	case JustifyStretch:
		k = layout.ContentStretch
	}
	return layout.AlignContent{Keyword: k}
}

// layout lays the root view out at the surface size, then the overlays
// and modals it hosts, then those its frames host.
func (t *Tree) layout() {
	relaid, cullDirty := t.relayoutBoundaries()
	if relaid {
		t.layoutRuns++
		if cullDirty {
			t.cull.dirty = true
			t.cull.clearCols()
		}
		if !t.view.layoutDirty {
			if t.hoistedDirty || anchored(t.view) {
				t.hoistedDirty = false
				t.placeHoisted(t.view) // anchors or hidden states may have changed
			}
			if len(t.frames) > 0 {
				t.placeFrames() // so may frames
			}
		}
	}
	if !t.view.layoutDirty {
		t.placeFollowers(relaid)
		t.layoutPictureInPictures()
		t.layoutAccessories()
		if t.nav != nil {
			t.nav.layoutHeaderViews(t)
		}
		t.layoutInputBars()
		return
	}
	t.layoutRuns++
	t.cull.dirty = true
	t.cull.clearCols()
	if t.fit != (Size{}) {
		t.fitted()
	} else {
		t.layoutRoot(t.view, t.size, true)
	}
	t.setFrame(t.view, Bounds{Size: t.size})
	t.syncFrames(t.view)
	t.placeFollowers(true)
	t.hoistedDirty = false
	t.placeHoisted(t.view)
	if len(t.frames) > 0 {
		t.placeFrames()
	}
	t.layoutPictureInPictures()
	t.layoutAccessories()
	if t.nav != nil {
		t.nav.layoutHeaderViews(t)
	}
	t.layoutInputBars()
}

// layoutRoot lays root out in space, which it fills when fill is set.
func (t *Tree) layoutRoot(root *node, space Size, fill bool) {
	root.isRoot = true
	var want *Size
	if fill {
		want = &space
	}
	if (want == nil) != (root.fill == nil) || (want != nil && *want != *root.fill) {
		if want != nil || root.nodeExtra != &zeroExtra {
			root.ownExtra().fill = want
		}
		root.lstyle = nil
		root.invalidateLayout()
	}
	syncScrollAxes(root)
	if space.Width != maxContentWidth {
		t.batchMeasureTexts(root, space, fill)
	}
	available := layout.Size[layout.AvailableSpace]{
		Width:  rootWidth(space.Width),
		Height: layout.Definite(float32(space.Height)),
	}
	if root.hoist != nil && root.hoist.fixed {
		// Its parent's direction places it, whatever its own, as an absolute child's.
		direction := layout.LTR
		if root.parent.rtl {
			direction = layout.RTL
		}
		layout.ComputeIn(root, available, direction)
	} else {
		layout.Compute(root, available)
	}
	layout.Round(root, t.ratio)
}

// maxContentWidth lays a root out at its max-content width, as nothing
// gives it one: its percentages are then of nothing.
const maxContentWidth Points = -1

// rootWidth is the width a root is laid out in.
func rootWidth(p Points) layout.AvailableSpace {
	if p == maxContentWidth {
		return layout.MaxContentSpace
	}
	return layout.Definite(float32(p))
}

// syncFrames sets the frames of n's children from their layouts, and
// what depends on them, through n's subtree. n's own frame is set.
func (t *Tree) syncFrames(n *node) {
	t.syncFramesWalk(n, false)
}

func (t *Tree) syncFramesWalk(n *node, ancestorMoved bool) {
	if end := n.owner.BeginWork(); end != nil {
		defer end()
	}
	t.syncContent(n)
	if n.contentBox != nil {
		box := n.layoutContentBox()
		if n.contentBox.GetUntracked() != box {
			t.within(n.owner, func() { n.contentBox.Set(box) })
		}
	}
	n.layoutDirty = false
	n.synced = n.layoutRounds()
	if n.style.Position != Static {
		ancestorMoved = false
	}
	mirror := n.mirrorsContent()
	if n.table != nil {
		// Its rows hold these views at their sizes.
		t.mark(n)
	}
	for _, c := range n.flatChildren() {
		l := c.roundedLayout()
		f := Bounds{
			Origin: Point{X: Points(l.Location.X), Y: Points(l.Location.Y)},
			Size:   Size{Width: Points(l.Size.Width), Height: Points(l.Size.Height)},
		}
		if mirror {
			f.Origin.X = n.scroll.content.Width - f.Origin.X - f.Size.Width
		}
		if n.table != nil {
			f = n.table.tableFrame(c, f)
		}
		if c.style.Position == Absolute {
			// Layout placed it in its containing block, past the static
			// views around it; its frame is in its parent's.
			p := n
			var past Point
			for ; p.style.Position == Static && !p.isRoot && p.parent != nil; p = p.nativeParent() {
				past.X += p.frame.Origin.X
				past.Y += p.frame.Origin.Y
			}
			if p != n && p.mirrorsContent() {
				f.Origin.X = p.scroll.content.Width - f.Origin.X - f.Size.Width
			}
			f.Origin.X -= past.X
			f.Origin.Y -= past.Y
		}
		// As NSH's frame walk does, a hidden subtree gets empty frames and
		// content boxes, whatever its layout kept.
		hidden := n.hidden || c.style.Display == DisplayNone && !c.covered
		shown := hidden != c.hidden
		if shown {
			c.hidden = hidden
			t.mark(c)
			if !hidden && !c.created {
				t.reorder(n)
			}
			if len(t.view.hosted) > 0 {
				t.hoistedDirty = true
			}
		}
		if c.hidden {
			f = Bounds{}
		}
		if c.follow != nil {
			f = t.laidFollower(c, f)
		}
		originMoved := f.Origin != c.frame.Origin
		t.setFrame(c, f)
		if len(c.children) == 0 && c.contentBox == nil {
			if c.text != nil || c.input != nil || c.scroll != nil {
				t.syncContent(c)
			}
			c.layoutDirty = false
			c.synced = c.layoutRounds()
			continue
		}
		// A positioned view is the containing block of what is absolute inside it, so all of its subtree is rounded through it: when layout rounded nothing under it since, its children's frames relative to it stand, wherever it moved, as NSH's frame walk skips a subtree moved by whole pixels. A static one's absolute views are placed past it, by its ancestors' frames, so it can skip only when neither it nor any static ancestor moved.
		if !shown && !c.layoutDirty && c.contentBox == nil && c.synced == c.layoutRounds() &&
			(c.style.Position != Static || !ancestorMoved && !originMoved) &&
			!t.syncContent(c) {
			continue
		}
		t.syncFramesWalk(c, ancestorMoved || originMoved)
	}
}

// mirrorsContent reports whether n is a horizontal scroll view right to
// left, whose content layout places left to right and syncFrames mirrors.
func (n *node) mirrorsContent() bool {
	return n.rtl && n.scroll != nil && n.scroll.config.Horizontal
}

// insetParent is the view n's insets are from the sides of: its parent, or
// for an absolute view its containing block, past the static views around it.
func (n *node) insetParent() *node {
	p := n.nativeParent()
	if n.style.Position == Absolute {
		for p != nil && p.style.Position == Static && !p.isRoot {
			p = p.nativeParent()
		}
	}
	return p
}

// syncContent sets what n's layout decides inside it: where its text goes
// and how far its content scrolls. It reports whether that changed.
func (t *Tree) syncContent(n *node) bool {
	l := n.roundedLayout()
	if n.hidden {
		l = &layout.Layout{}
	}
	switch {
	case n.text != nil:
		if b := contentBox(l); b != n.text.box {
			if n.text.attachments > 0 && b.Size.Width != n.text.box.Size.Width {
				t.attachRefit = append(t.attachRefit, n)
			}
			n.text.box = b
			n.text.dropTextLayout()
			t.mark(n)
			return true
		}
	case n.input != nil:
		p := Edges{Top: Points(l.Padding.Top), Right: Points(l.Padding.Right), Bottom: Points(l.Padding.Bottom), Left: Points(l.Padding.Left)}
		if b := contentBox(l); b != n.input.config.Content || p != n.input.config.Padding {
			n.input.config.Content, n.input.config.Padding = b, p
			n.input.platformScroll = Size{}
			t.mark(n)
			return true
		}
	case n.scroll != nil:
		var c Size
		switch {
		case n.table != nil:
			c = Size{Width: Points(l.Size.Width), Height: n.table.content.Height}
		case n.scroll.config.Zooms():
			c = Size{Width: Points(l.Size.Width + l.ScrollWidth()), Height: Points(l.Size.Height + l.ScrollHeight())}
			if n.scroll.config.CenterContent && !n.hidden {
				c = n.centeredZoomContent(l)
			}
		case n.scroll.config.Horizontal:
			c = Size{Width: Points(l.Size.Width + l.ScrollWidth()), Height: Points(l.Size.Height)}
		default:
			c = Size{Width: Points(l.Size.Width), Height: Points(l.Size.Height + l.ScrollHeight())}
		}
		end := Points(l.ScrollableOverflow.Bottom + l.Border.Top + l.Border.Bottom)
		if n.table != nil {
			end = c.Height
		}
		if c != n.scroll.content || end != n.scroll.contentEnd {
			n.scroll.content, n.scroll.contentEnd = c, end
			t.invalidatePageOrigins()
			t.mark(n)
			return true
		}
	}
	return false
}

// centeredZoomContent is the content size of a zooming scroll view n with
// CenterContent, laid out as l: its children's margin boxes and visible
// overflow, without the viewport's empty space, which would join the zoomed
// area. Platforms center content from its origin, so the trailing side gets
// the free space layout left before the children, and content its own style
// centers stays where layout put it; when that passes the viewport, as for
// content placed at the end, the viewport's size keeps layout's places too.
func (n *node) centeredZoomContent(l *layout.Layout) Size {
	var first, end layout.Point[float32]
	found := false
	for _, child := range n.flatChildren() {
		cl := child.roundedLayout()
		b := cl.ScrollableBounds(child.Style())
		if b == (layout.Rect[float32]{}) {
			continue
		}
		b.Left = min(b.Left, cl.Location.X-cl.Margin.Left)
		b.Top = min(b.Top, cl.Location.Y-cl.Margin.Top)
		b.Right = max(b.Right, cl.Location.X+cl.Size.Width+cl.Margin.Right)
		b.Bottom = max(b.Bottom, cl.Location.Y+cl.Size.Height+cl.Margin.Bottom)
		if !found {
			first, end, found = layout.Point[float32]{X: b.Left, Y: b.Top}, layout.Point[float32]{X: b.Right, Y: b.Bottom}, true
			continue
		}
		first.X, first.Y = min(first.X, b.Left), min(first.Y, b.Top)
		end.X, end.Y = max(end.X, b.Right), max(end.Y, b.Bottom)
	}
	if !found {
		return Size{}
	}
	axis := func(first, end, lead, trail, viewport float32) Points {
		size := end + trail
		if centered := size + max(first-lead, 0); centered <= viewport {
			return Points(centered)
		}
		return Points(max(size, viewport))
	}
	return Size{
		Width:  axis(first.X, end.X, l.Border.Left+l.Padding.Left, l.Padding.Right+l.Border.Right, l.Size.Width),
		Height: axis(first.Y, end.Y, l.Border.Top+l.Padding.Top, l.Padding.Bottom+l.Border.Bottom, l.Size.Height),
	}
}

// contentBox is the box inside a layout's padding and border.
func contentBox(l *layout.Layout) Bounds {
	return Bounds{
		Origin: Point{X: Points(l.Border.Left + l.Padding.Left), Y: Points(l.Border.Top + l.Padding.Top)},
		Size: Size{
			Width:  Points(max(l.Size.Width-l.Border.Left-l.Border.Right-l.Padding.Left-l.Padding.Right, 0)),
			Height: Points(max(l.Size.Height-l.Border.Top-l.Border.Bottom-l.Padding.Top-l.Padding.Bottom, 0)),
		},
	}
}

// setRTL lays every node out again in the new direction.
func (t *Tree) setRTL(rtl bool) {
	t.rtl = rtl
	for _, n := range t.nodes {
		if n != nil {
			n.rtl = rtl
			if n.env != nil {
				t.restyle(n)
			}
		}
	}
	t.relayoutAll()
}

const (
	scrollAxisX     uint8 = 1 << iota // subtree has an unconstrained horizontal Scroll
	scrollAxisY                       // subtree has an unconstrained vertical Scroll
	scrollParentRow                   // container's flex main axis was horizontal on last sync
	scrollMirrored                    // container mirrored its content on last sync
	scrollSynced                      // scrollAxes has been synced at least once
)

// flexMainIsRow reports whether flex container n's main axis is horizontal.
func (n *node) flexMainIsRow() bool {
	if n.scroll != nil && n.scroll.config.Horizontal {
		return true
	}
	d := n.style.Direction
	if d == 0 && n.style.RowByDefault {
		return true
	}
	return d.row()
}

// syncScrollAxes refreshes n's cached scrollAxes bitmask across dirty nodes
// before layout runs, dropping lstyle where a node's propagated scroll axes or
// its container's main axis changed. It returns the unconstrained scroll axes
// (scrollAxisX / scrollAxisY) that n exposes to its parent.
func syncScrollAxes(n *node) uint8 {
	if !n.layoutDirty {
		return n.scrollAxes & (scrollAxisX | scrollAxisY)
	}
	row := n.flexMainIsRow()
	wasSynced := n.scrollAxes&scrollSynced != 0
	wasRow := n.scrollAxes&scrollParentRow != 0
	axisFlipped := wasSynced && row != wasRow
	mirrored := n.mirrorsContent()
	mirrorFlipped := mirrored != (n.scrollAxes&scrollMirrored != 0)

	var childAxes uint8
	for _, c := range n.flatChildren() {
		if (axisFlipped && !c.style.FlexShrink.set || mirrorFlipped) && c.lstyle != nil {
			c.lstyle = nil
			c.invalidateLayout()
		}
		childAxes |= syncScrollAxes(c)
	}
	n.syncContentGrow()

	var own uint8
	s := n.style
	inFlow := (s.Display != DisplayNone || n.covered) &&
		s.Position != Absolute && s.Position != Fixed &&
		n.hoist == nil && n.attach == nil && n.accessory == nil && n.pip == nil
	if inFlow {
		own = childAxes
		if n.scroll != nil {
			if n.scroll.config.Horizontal {
				own |= scrollAxisX
			} else {
				own |= scrollAxisY
			}
		}
		if !s.Width.IsAuto() {
			own &^= scrollAxisX
		}
		if !s.Height.IsAuto() {
			own &^= scrollAxisY
		}
	}

	next := own | scrollSynced
	if row {
		next |= scrollParentRow
	}
	if mirrored {
		next |= scrollMirrored
	}
	if prev := n.scrollAxes & (scrollAxisX | scrollAxisY); prev != own {
		n.lstyle = nil
		n.invalidateLayout()
	}
	n.scrollAxes = next
	return own
}

// syncContentGrow refreshes the growth scroll view n takes from its children while it has FlexContent and its style gives it no size along its scroll axis: the sum of theirs, at least 1 while one is a percentage of the room.
func (n *node) syncContentGrow() {
	if n.scroll == nil {
		return
	}
	horizontal := n.scroll.config.Horizontal
	along := func(s *Style) Length {
		if horizontal {
			return s.Width
		}
		return s.Height
	}
	var grow float32
	if n.scroll.flexContent && horizontal == n.flexMainIsRow() && along(n.style).IsAuto() {
		for _, c := range n.flatChildren() {
			s := c.style
			if s.Display == DisplayNone && !c.covered || s.Position == Absolute || s.Position == Fixed {
				continue
			}
			if s.FlexGrow > 0 && isFinite32(s.FlexGrow) {
				grow += s.FlexGrow
			} else if _, percent := along(s).Percent(); percent {
				grow = max(grow, 1)
			}
		}
	}
	if n.scroll.contentGrow != grow {
		n.scroll.contentGrow = grow
		n.lstyle = nil
		n.invalidateLayout()
	}
}

// defaultFlexShrink resolves n's flex-shrink factor: explicit values always
// win; direct children of a Scroll along its scroll axis default to 0 so
// scrollable content keeps its size; growing items, Scroll views along their
// scroll axis, and auto-sized wrappers around them default to 1, those two in
// a Scroll with FlexContent too; everything else defaults to 0.
func (n *node) defaultFlexShrink() float32 {
	s := n.style
	if s.FlexShrink.set && isFinite32(s.FlexShrink.value) && s.FlexShrink.value >= 0 {
		return s.FlexShrink.value
	}
	p := n.nativeParent()
	scrolled := p != nil && p.scroll != nil && p.scroll.config.Horizontal == p.flexMainIsRow()
	if scrolled && !p.scroll.flexContent {
		return 0
	}
	if !scrolled && s.FlexGrow > 0 && isFinite32(s.FlexGrow) {
		return 1
	}
	if p == nil {
		return 0
	}
	if p.flexMainIsRow() {
		if (n.scroll != nil && n.scroll.config.Horizontal) || n.scrollAxes&scrollAxisX != 0 {
			return 1
		}
	} else {
		if (n.scroll != nil && !n.scroll.config.Horizontal) || n.scrollAxes&scrollAxisY != 0 {
			return 1
		}
	}
	return 0
}

// dropLayoutStyles clears cached layout styles on n (or its direct native
// children when n is a region) after reparenting, since default shrink depends
// on the parent's main axis and whether it is a scroll view.
func dropLayoutStyles(n *node) {
	if n.kind != 0 {
		n.lstyle = nil
		n.invalidateLayout()
		return
	}
	for _, c := range n.children {
		dropLayoutStyles(c)
	}
}

// relayoutAll drops every node's layout and lays the tree out again.
func (t *Tree) relayoutAll() {
	for _, n := range t.nodes {
		if n != nil {
			n.lstyle = nil
			n.invalidateLayout()
		}
	}
	t.markLayout(t.view)
	t.markAll()
}
