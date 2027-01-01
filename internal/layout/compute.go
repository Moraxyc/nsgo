package layout

import (
	"math"
	"sync/atomic"
)

// Compute lays out the tree under root in the available space, which is
// usually the viewport, and stores every node's [State.Unrounded] layout.
// Nodes whose cache still holds a result for their inputs are not laid out
// again. Call [Round] afterwards to snap the layouts to whole pixels.
//
// The root's margin box is placed at the origin of the initial containing
// block, which has the available size; out-of-flow boxes with no positioned
// ancestor are positioned against it.
func Compute(root Node, available Size[AvailableSpace]) {
	ComputeIn(root, available, root.Style().Direction)
}

// ComputeIn is [Compute] with an initial containing block that reads in direction, which an out-of-flow root is placed by, rather than in the root's own.
func ComputeIn(root Node, available Size[AvailableSpace], direction Direction) {
	passes.Add(1)
	style := root.Style()
	position := style.Position

	icb := spacesOpts(available)

	// When the root's layout is served from the cache its layout algorithm
	// does not run, so the hoisted children it recorded on a previous run
	// (including those the root positioning pass below added) are still in
	// place and must not be added again.
	rootIsCached := false

	var layout Layout
	var candidates []oofCandidate
	if position.isOutOfFlow() && icb.Width.Valid && icb.Height.Valid {
		area := Size[float32]{icb.Width.Value, icb.Height.Value}
		// The static position of the root places its margin box at the origin
		// of the initial containing block.
		start, edge := float32(0), edgeStart
		if direction.isRTL() {
			start, edge = area.Width, edgeEnd
		}
		candidate := oofCandidate{
			node:     root,
			position: position,
			staticPosition: Point[axisStaticPosition]{
				X: axisStaticPosition{area: Line[float32]{start, start}, align: staticAlignOf(edge)},
				Y: staticPositionFromEdge(0, edgeStart),
			},
		}
		box := layoutOofBox(candidate, area, Point[float32]{}, direction,
			// The initial containing block is not a scroll container.
			Point[Overflow]{}, nil, func(in *layoutInput) {
				rootIsCached = root.LayoutState().cache.hasFinalFor(in)
			})
		layout, candidates = box.layout, box.surfaced
	} else {
		layout, candidates = computeInFlowRootLayout(root, available, &rootIsCached)
	}

	// The initial containing block is the containing block for fixed boxes,
	// and for absolute boxes with no positioned ancestor.
	if len(candidates) == 0 {
		return
	}
	overflow := style.Overflow

	// The initial containing block has the size of the viewport (the
	// available space) and is anchored at the canvas origin. On an axis
	// where the available space is indefinite, fall back to the root's
	// padding box.
	areaInset := rectAdd(layout.Border, Rect[float32]{Right: layout.ScrollbarSize.Width, Bottom: layout.ScrollbarSize.Height})
	paddingBox := sizeSub(layout.Size, rectSumAxes(areaInset))
	var areaSize Size[float32]
	var areaOffset Point[float32]
	if icb.Width.Valid {
		areaSize.Width = fmax(icb.Width.Value-layout.ScrollbarSize.Width, 0)
		areaOffset.X = -layout.Location.X
	} else {
		areaSize.Width = paddingBox.Width
		areaOffset.X = areaInset.Left
	}
	if icb.Height.Valid {
		areaSize.Height = fmax(icb.Height.Value-layout.ScrollbarSize.Height, 0)
		areaOffset.Y = -layout.Location.Y
	} else {
		areaSize.Height = paddingBox.Height
		areaOffset.Y = areaInset.Top
	}

	var hoisted []Node
	var unclaimed []oofCandidate
	performOofLayout(root, candidates, areaSize, areaOffset, direction, claimAll, overflow, &hoisted, &unclaimed)
	if !rootIsCached && len(hoisted) > 0 {
		ex := root.LayoutState().ensureExtra()
		ex.hoisted = append(ex.hoisted, hoisted...)
	}
}

// MaxContentSize returns n's intrinsic max-content size from its content,
// ignoring n's own size styles and leaving laid-out frames unchanged.
func MaxContentSize(n Node) Size[float32] {
	return computeChildLayout(n, layoutInput{
		availableSpace:        maxContentSpaces,
		sizingMode:            contentSize,
		axis:                  requestBoth,
		runMode:               computeSize,
		ignoreSizeConstraints: true,
	}).size
}

func computeInFlowRootLayout(root Node, available Size[AvailableSpace], rootIsCached *bool) (Layout, []oofCandidate) {
	style := root.Style()
	var known Size[Opt]

	// The available space passed to the root excludes the root's margins.
	availableWidth := available.Width.intoOption()
	margin := rectResolveOrZero(style.margin(), availableWidth)
	rootAvailable := spacesMaxF(spacesSubF(available, rectSumAxes(margin)), Size[float32]{})

	parentSize := spacesOpts(available)
	if style.isBlock() {
		aspectRatio := style.AspectRatio
		padding := rectResolveOrZero(style.padding(), parentSize.Width)
		border := rectResolveOrZero(style.border(), parentSize.Width)
		paddingBorder := rectSumAxes(rectAdd(padding, border))
		var boxSizingAdjustment Size[float32]
		if style.BoxSizing == ContentBox {
			boxSizingAdjustment = paddingBorder
		}

		minSize := optsAddF(optsAspectRatio(sizeMaybeResolve(style.MinSize, parentSize), aspectRatio), boxSizingAdjustment)
		maxSize := optsAddF(optsAspectRatio(sizeMaybeResolve(style.MaxSize, parentSize), aspectRatio), boxSizingAdjustment)
		clampedStyleSize := optsClamp(
			optsAddF(resolveSize(style.Size, style.MinSize, style.MaxSize, parentSize, aspectRatio), boxSizingAdjustment),
			minSize, maxSize)

		// If both min and max on an axis are set and max <= min then they
		// determine the size on that axis.
		minMaxDefinite := minMaxDefiniteSize(minSize, maxSize)

		// Block nodes stretch to fill definite available width.
		availableBased := Size[Opt]{Width: rootAvailable.Width.intoOption()}

		known = optsMaxF(optsOr(optsOr(optsOr(known, minMaxDefinite), clampedStyleSize), availableBased), paddingBorder)
	} else if style.Size.Width.isSizingKeyword() {
		// As a flex item, the root takes the width its keyword asks for first and is laid out at it, so its children's percentages are of that width.
		known.Width = Some(computeChildLayout(root, layoutInput{
			parentSize:     parentSize,
			availableSpace: rootAvailable,
			sizingMode:     inherentSize,
			axis:           requestHorizontal,
			runMode:        computeSize,
		}).size.Width)
	}

	in := layoutInput{
		knownDimensions:            known,
		knownDimensionsAreDefinite: Size[bool]{true, true},
		parentSize:                 parentSize,
		availableSpace:             rootAvailable,
		sizingMode:                 inherentSize,
		axis:                       requestBoth,
		runMode:                    performLayout,
	}
	st := root.LayoutState()
	cacheMode := cacheModeOf(&in)
	key := newCacheKey(&in)
	*rootIsCached = st.cache.mode == cacheMode && st.cache.matchesFinal(key)

	var output layoutOutput
	if *rootIsCached && (st.extra == nil || st.extra.beginWork == nil) {
		if stats := root.LayoutStats(); stats != nil {
			stats.Lookups++
		}
		output = st.cache.final.clone()
		st.lastIn, st.hasLast = packAnswerIn(&in), true
	} else {
		output = computeChildLayout(root, in)
	}

	padding := rectResolveOrZero(style.padding(), availableWidth)
	border := rectResolveOrZero(style.border(), availableWidth)
	var scrollbar Size[float32]
	if style.Overflow.Y == OverflowScroll {
		scrollbar.Width = style.ScrollbarWidth
	}
	if style.Overflow.X == OverflowScroll {
		scrollbar.Height = style.ScrollbarWidth
	}
	rtl := style.Direction.isRTL()

	// The root's margin box is placed at the origin of the initial
	// containing block.
	location := Point[float32]{X: margin.Left, Y: margin.Top}
	if rtl && availableWidth.Valid {
		location.X = availableWidth.Value - output.size.Width - margin.Right
	}

	// A relatively positioned root is offset by its insets, resolved against
	// the initial containing block.
	if style.Position == PositionRelative {
		left := style.Inset.Left.maybeResolve(parentSize.Width)
		right := style.Inset.Right.maybeResolve(parentSize.Width)
		top := style.Inset.Top.maybeResolve(parentSize.Height)
		bottom := style.Inset.Bottom.maybeResolve(parentSize.Height)
		negRight := Opt{-right.Value, right.Valid}
		if rtl {
			location.X += negRight.OrOpt(left).Or(0)
		} else {
			location.X += left.OrOpt(negRight).Or(0)
		}
		location.Y += top.OrOpt(Opt{-bottom.Value, bottom.Valid}).Or(0)
	}

	layout := Layout{
		Location:           location,
		Size:               output.size,
		ScrollableOverflow: output.scrollableOverflow,
		ScrollbarSize:      scrollbar,
		Padding:            padding,
		Border:             border,
		Margin:             margin,
	}
	root.LayoutState().Unrounded = layout
	return layout, output.oofCandidates
}

// minMaxDefiniteSize returns, per axis, the min size when both min and max
// are set and max <= min.
func minMaxDefiniteSize(min, max Size[Opt]) Size[Opt] {
	var s Size[Opt]
	if min.Width.Valid && max.Width.Valid && max.Width.Value <= min.Width.Value {
		s.Width = min.Width
	}
	if min.Height.Valid && max.Height.Valid && max.Height.Value <= min.Height.Value {
		s.Height = min.Height
	}
	return s
}

// hasSizeConstraints reports whether a node's style sets any min or max
// size.
func hasSizeConstraints(style *Style) bool {
	return !style.MinSize.Width.IsAuto() || !style.MinSize.Height.IsAuto() ||
		!style.MaxSize.Width.IsAuto() || !style.MaxSize.Height.IsAuto()
}

// hasFinalFor reports whether the cache holds the final layout for in.
func (c *cache) hasFinalFor(in *layoutInput) bool {
	return in.runMode == performLayout && c.mode == cacheModeOf(in) && c.matchesFinal(newCacheKey(in))
}

// computeChildLayout lays out or measures a node: Taffy's
// compute_child_layout with the dispatch of its TaffyTree.
func computeChildLayout(n Node, in layoutInput) layoutOutput {
	return computeNodeLayout(n, in, nil)
}

// computeNodeLayout is computeChildLayout for a block child, which shares
// its parent's block formatting context when bctx is set.
func computeNodeLayout(n Node, in layoutInput, bctx *blockContext) layoutOutput {
	st := n.LayoutState()
	var end func()
	if st.extra != nil && st.extra.beginWork != nil {
		end = st.extra.beginWork()
	}
	// An ancestor is display: none.
	if in.runMode == performHiddenLayout {
		st.hasLast = false
		st.cache.final.oofCandidates = nil
		out := computeHiddenLayout(n)
		if end != nil {
			end()
		}
		return out
	}
	childCount := -1
	var style *Style
	// Ignoring size constraints only changes a leaf with min or max sizes, so
	// share cache entries with the clamped measurement everywhere else.
	if in.ignoreSizeConstraints {
		childCount = n.ChildCount()
		if childCount != 0 {
			in.ignoreSizeConstraints = false
		} else {
			style = n.Style()
			if !hasSizeConstraints(style) {
				in.ignoreSizeConstraints = false
			}
		}
	}

	stats := n.LayoutStats()
	if stats != nil {
		stats.Lookups++
	}
	cacheMode := cacheModeOf(&in)
	key := newCacheKey(&in)
	out, ok := st.cache.getKey(in.runMode, cacheMode, key)
	if !ok {
		if stats != nil {
			stats.Computed++
		}
		out = computeUncachedLayout(n, st, style, childCount, in, bctx, cacheMode, key)
		if in.runMode == performLayout {
			st.performed = passes.Load()
		}
	}
	if in.runMode == performLayout {
		st.lastIn, st.hasLast = packAnswerIn(&in), true
	}
	if end != nil {
		end()
	}
	return out
}

// computeUncachedLayout is computeNodeLayout on a cache miss.
func computeUncachedLayout(n Node, st *State, style *Style, childCount int, in layoutInput, bctx *blockContext,
	cacheMode uint8, key cacheKey) layoutOutput {
	if style == nil {
		style = n.Style()
	}
	if childCount < 0 && style.Display != DisplayNone {
		childCount = n.ChildCount()
	}
	var out layoutOutput
	switch {
	case style.Display == DisplayNone:
		out = computeHiddenLayout(n)
	case childCount == 0:
		out = computeLeafLayout(in, style, n)
		st.ask(&in, &out)
	case style.Display == DisplayBlock:
		out = computeBlockLayout(n, in, bctx)
	case style.Display == DisplayFlowRoot:
		out = computeBlockLayout(n, in, nil)
	case style.Display == DisplayFlex:
		out = computeFlexboxLayout(n, in)
	case style.Display == DisplayGrid:
		out = computeGridLayout(n, in)
	}

	// Lay out the out-of-flow candidates this node is the containing block
	// for; the rest bubble up in out.oofCandidates. This runs before the
	// result is cached, so that cached outputs hold the processed list, and
	// only in full layout passes: measure passes must not write layouts of
	// hoisted boxes, which a cached final pass would not rewrite.
	if in.runMode == performLayout {
		computeOofLayout(n, &out)
	}

	ignoresParentHeight := !style.Size.Height.usesPercentage() &&
		!style.MinSize.Height.usesPercentage() &&
		!style.MaxSize.Height.usesPercentage()
	st.cache.storeKey(in.runMode, cacheMode, key, &out, ignoresParentHeight)
	return out
}

// computeHiddenLayout zeroes the layout of a display: none node and its
// subtree, and drops their caches.
func computeHiddenLayout(n Node) layoutOutput {
	st := n.LayoutState()
	st.Invalidate()
	st.Unrounded = Layout{}
	st.performed = passes.Load()
	for i, count := 0, n.ChildCount(); i < count; i++ {
		computeChildLayout(n.Child(i), hiddenInput)
	}
	return layoutOutput{}
}

// measureChildSize returns a child's size on one axis.
func measureChildSize(n Node, known, parentSize Size[Opt], available Size[AvailableSpace], mode sizingMode,
	axis AbsoluteAxis, collapsible Line[bool]) float32 {
	return measureChildSizeWith(n, known, parentSize, available, mode, axis, collapsible, false)
}

// measureChildSizeIgnoringConstraints is measureChildSize ignoring the
// node's min and max sizes, for a flex item's flex base size.
func measureChildSizeIgnoringConstraints(n Node, known, parentSize Size[Opt], available Size[AvailableSpace],
	axis AbsoluteAxis, collapsible Line[bool]) float32 {
	return measureChildSizeWith(n, known, parentSize, available, contentSize, axis, collapsible, true)
}

func measureChildSizeWith(n Node, known, parentSize Size[Opt], available Size[AvailableSpace], mode sizingMode,
	axis AbsoluteAxis, collapsible Line[bool], ignoreSizeConstraints bool) float32 {
	st := n.LayoutState()
	var end func()
	if st.extra != nil && st.extra.beginWork != nil {
		end = st.extra.beginWork()
	}
	childCount := -1
	var style *Style
	if ignoreSizeConstraints {
		childCount = n.ChildCount()
		if childCount != 0 {
			ignoreSizeConstraints = false
		} else {
			style = n.Style()
			if !hasSizeConstraints(style) {
				ignoreSizeConstraints = false
			}
		}
	}
	stats := n.LayoutStats()
	if stats != nil {
		stats.Lookups++
	}
	var cacheMode uint8
	if mode == inherentSize {
		cacheMode |= cacheInherentSize
	}
	if collapsible.Start {
		cacheMode |= cacheCollapsibleStart
	}
	if collapsible.End {
		cacheMode |= cacheCollapsibleEnd
	}
	axisBits := signBit1
	if axis == Vertical {
		axisBits = signBit2
	}
	parent := uint64(optionCacheKey(parentSize.Width))<<32 | uint64(optionCacheKey(parentSize.Height))
	flags := keyDefiniteWidth | keyDefiniteHeight
	if ignoreSizeConstraints {
		flags |= keyIgnoreSizeConstraints
	}
	key := cacheKey{
		kdAvailableSpace: uint64(mixedCacheKey(known.Width, available.Width))<<32 | uint64(mixedCacheKey(known.Height, available.Height)),
		parentSize:       parent&nonSignBitsMask | axisBits,
		flags:            flags,
	}
	if sz, ok := st.cache.getMeasure(cacheMode, key); ok {
		if end != nil {
			end()
		}
		return sz.get(axis)
	}
	if stats != nil {
		stats.Computed++
	}
	out := computeUncachedLayout(n, st, style, childCount, layoutInput{
		knownDimensions:               known,
		knownDimensionsAreDefinite:    Size[bool]{true, true},
		parentSize:                    parentSize,
		availableSpace:                available,
		sizingMode:                    mode,
		axis:                          requestAxis(axis),
		runMode:                       computeSize,
		verticalMarginsAreCollapsible: collapsible,
		ignoreSizeConstraints:         ignoreSizeConstraints,
	}, nil, cacheMode, key)
	if end != nil {
		end()
	}
	return out.size.get(axis)
}

// measureChildSizeDefinite returns a child's size on one axis with explicit
// known-dimension definiteness flags (used by flex cross-size measurement).
func measureChildSizeDefinite(n Node, known Size[Opt], definite Size[bool], parentSize Size[Opt],
	available Size[AvailableSpace], mode sizingMode, axis AbsoluteAxis) float32 {
	st := n.LayoutState()
	var end func()
	if st.extra != nil && st.extra.beginWork != nil {
		end = st.extra.beginWork()
	}
	stats := n.LayoutStats()
	if stats != nil {
		stats.Lookups++
	}
	var cacheMode uint8
	if mode == inherentSize {
		cacheMode = cacheInherentSize
	}
	axisBits := signBit1
	if axis == Vertical {
		axisBits = signBit2
	}
	parent := uint64(optionCacheKey(parentSize.Width))<<32 | uint64(optionCacheKey(parentSize.Height))
	var flags uint8
	if definite.Width || !known.Width.Valid {
		flags |= keyDefiniteWidth
	}
	if definite.Height || !known.Height.Valid {
		flags |= keyDefiniteHeight
	}
	key := cacheKey{
		kdAvailableSpace: uint64(mixedCacheKey(known.Width, available.Width))<<32 | uint64(mixedCacheKey(known.Height, available.Height)),
		parentSize:       parent&nonSignBitsMask | axisBits,
		flags:            flags,
	}
	if sz, ok := st.cache.getMeasure(cacheMode, key); ok {
		if end != nil {
			end()
		}
		return sz.get(axis)
	}
	if stats != nil {
		stats.Computed++
	}
	out := computeUncachedLayout(n, st, nil, -1, layoutInput{
		knownDimensions:            known,
		knownDimensionsAreDefinite: definite,
		parentSize:                 parentSize,
		availableSpace:             available,
		sizingMode:                 mode,
		axis:                       requestAxis(axis),
		runMode:                    computeSize,
	}, nil, cacheMode, key)
	if end != nil {
		end()
	}
	return out.size.get(axis)
}

// measureChildSizeBoth returns a child's size on both axes.
func measureChildSizeBoth(n Node, known, parentSize Size[Opt], available Size[AvailableSpace], mode sizingMode) Size[float32] {
	st := n.LayoutState()
	var end func()
	if st.extra != nil && st.extra.beginWork != nil {
		end = st.extra.beginWork()
	}
	stats := n.LayoutStats()
	if stats != nil {
		stats.Lookups++
	}
	var cacheMode uint8
	if mode == inherentSize {
		cacheMode = cacheInherentSize
	}
	parent := uint64(optionCacheKey(parentSize.Width))<<32 | uint64(optionCacheKey(parentSize.Height))
	key := cacheKey{
		kdAvailableSpace: uint64(mixedCacheKey(known.Width, available.Width))<<32 | uint64(mixedCacheKey(known.Height, available.Height)),
		parentSize:       parent&nonSignBitsMask | bothSignBitsMask,
		flags:            keyDefiniteWidth | keyDefiniteHeight,
	}
	if sz, ok := st.cache.getMeasure(cacheMode, key); ok {
		if end != nil {
			end()
		}
		return sz
	}
	if stats != nil {
		stats.Computed++
	}
	out := computeUncachedLayout(n, st, nil, -1, layoutInput{
		knownDimensions:            known,
		knownDimensionsAreDefinite: Size[bool]{true, true},
		parentSize:                 parentSize,
		availableSpace:             available,
		sizingMode:                 mode,
		axis:                       requestBoth,
		runMode:                    computeSize,
	}, nil, cacheMode, key)
	if end != nil {
		end()
	}
	return out.size
}

// performChildLayout lays out a child's subtree, with its first baseline when
// baseline asks for it.
func performChildLayout(n Node, known, parentSize Size[Opt], available Size[AvailableSpace], mode sizingMode, baseline bool) layoutOutput {
	return computeChildLayout(n, layoutInput{
		knownDimensions:            known,
		knownDimensionsAreDefinite: Size[bool]{true, true},
		parentSize:                 parentSize,
		availableSpace:             available,
		sizingMode:                 mode,
		axis:                       requestBoth,
		runMode:                    performLayout,
		baseline:                   baseline,
	})
}

// Round snaps the Unrounded layouts of the tree under root to device
// pixels of ratio pixels per point (0 is 1), storing them as
// [State.Rounded]. It rounds edges' cumulative positions rather than each
// size, so that adjacent boxes stay adjacent.
func Round(root Node, ratio float32) { roundLayout(root, 0, 0, 0, 0, pixels(ratio)) }

// pixels is ratio, with 0 and less meaning one pixel per point.
func pixels(ratio float32) float64 {
	if ratio <= 0 {
		return 1
	}
	return float64(ratio)
}

// pixel is the device pixel Round puts v on, counted from the root's
// origin. v is a float32 sum of offsets, a hair off the position it
// stands for, and dividing by a fractional ratio is never exact: snapped
// to a 64th of a pixel first, an edge on a half pixel (a 28 point row at
// 2.625 is 73.5 pixels) rounds the same way wherever a scroll puts it.
func pixel(v float32, ratio float64) float64 {
	p := float64(v) * ratio
	if t := math.Trunc(p); t == p {
		return t + 0
	}
	return pixelFractional(p)
}

//go:noinline
func pixelFractional(p float64) float64 {
	return math.Floor(math.Round(p*64)*(1.0/64.0) + 0.5)
}

// sameSnap reports whether children carried from a and from b snap to
// the same pixels relative to them: a and b are equal, or a whole number
// of device pixels apart, as a box scrolled by whole pixels is
// (pixel(x+k) is pixel(x)+k).
func sameSnap(a, b Point[float32], ratio float64) bool {
	return a == b || wholePixels(a.X, b.X, ratio) && wholePixels(a.Y, b.Y, ratio)
}

// wholePixels reports whether v and w are an exact whole number of device
// pixels apart. A move shorter than that can cross a pixel boundary for a
// child whose own offset is fractional, so it cannot keep the children's
// rounding.
func wholePixels(v, w float32, ratio float64) bool {
	d := (float64(w) - float64(v)) * ratio
	return d == math.Trunc(d)
}

// exactSums reports whether the edges under a box at x, y with layout u are float32 sums whose rounding error stays far below the 64th of a pixel pixel snaps to, so that moving the box by whole pixels moves them by the same pixels, as sameSnap assumes. Below 2^14 pixels from the root a float32 step is at most a 512th of a pixel; past that the steps grow until a box 3,000,000 points tall, a DataTable's scroll extent, has its far edge on quarter points, which a move of whole pixels can round to another pixel (#809).
func exactSums(x, y float32, u *Layout, ratio float64) bool {
	right := max(u.Size.Width, u.ScrollableOverflow.Right)
	bottom := max(u.Size.Height, u.ScrollableOverflow.Bottom)
	far := max(abs32(x)+abs32(right), abs32(y)+abs32(bottom))
	return float64(far)*ratio < 1<<14
}

// passes counts layout passes (Compute, Relayout) across the process'
// engines; a node keeps the pass that last laid its children out.
var passes atomic.Uint64

func roundLayout(n Node, cumulativeX, cumulativeY float32, parentPX, parentPY, ratio float64) {
	st := n.LayoutState()
	var end func()
	if st.extra != nil && st.extra.beginWork != nil {
		end = st.extra.beginWork()
	}
	u := &st.Unrounded
	l := *u

	cumulativeX += u.Location.X
	cumulativeY += u.Location.Y

	x, y := cumulativeX, cumulativeY
	right, bottom := x+u.Size.Width, y+u.Size.Height
	px, py := pixel(x, ratio), pixel(y, ratio)
	pr, pb := pixel(right, ratio), pixel(bottom, ratio)
	l.Location.X = float32((px - parentPX) / ratio)
	l.Location.Y = float32((py - parentPY) / ratio)
	l.Size.Width = float32((pr - px) / ratio)
	l.Size.Height = float32((pb - py) / ratio)
	if u.ScrollbarSize.Width != 0 {
		l.ScrollbarSize.Width = float32(pixel(u.ScrollbarSize.Width, ratio) / ratio)
	}
	if u.ScrollbarSize.Height != 0 {
		l.ScrollbarSize.Height = float32(pixel(u.ScrollbarSize.Height, ratio) / ratio)
	}
	if u.Border != (Rect[float32]{}) {
		if u.Border.Left != 0 {
			l.Border.Left = float32((pixel(x+u.Border.Left, ratio) - px) / ratio)
		}
		if u.Border.Right != 0 {
			l.Border.Right = float32((pr - pixel(right-u.Border.Right, ratio)) / ratio)
		}
		if u.Border.Top != 0 {
			l.Border.Top = float32((pixel(y+u.Border.Top, ratio) - py) / ratio)
		}
		if u.Border.Bottom != 0 {
			l.Border.Bottom = float32((pb - pixel(bottom-u.Border.Bottom, ratio)) / ratio)
		}
	}
	if u.Padding != (Rect[float32]{}) {
		if u.Padding.Left != 0 {
			l.Padding.Left = float32((pixel(x+u.Padding.Left, ratio) - px) / ratio)
		}
		if u.Padding.Right != 0 {
			l.Padding.Right = float32((pr - pixel(right-u.Padding.Right, ratio)) / ratio)
		}
		if u.Padding.Top != 0 {
			l.Padding.Top = float32((pixel(y+u.Padding.Top, ratio) - py) / ratio)
		}
		if u.Padding.Bottom != 0 {
			l.Padding.Bottom = float32((pb - pixel(bottom-u.Padding.Bottom, ratio)) / ratio)
		}
	}

	o := u.ScrollableOverflow
	if o != (Rect[float32]{}) {
		if o.Left != 0 {
			l.ScrollableOverflow.Left = float32((pixel(x+o.Left, ratio) - px) / ratio)
		}
		if o.Right != 0 {
			l.ScrollableOverflow.Right = float32((pixel(x+o.Right, ratio) - px) / ratio)
		}
		if o.Top != 0 {
			l.ScrollableOverflow.Top = float32((pixel(y+o.Top, ratio) - py) / ratio)
		}
		if o.Bottom != 0 {
			l.ScrollableOverflow.Bottom = float32((pixel(y+o.Bottom, ratio) - py) / ratio)
		}
	}

	st.Rounded = l

	count := n.ChildCount()
	var hoisted []Node
	if st.extra != nil {
		hoisted = st.extra.hoisted
	}
	if count == 0 && len(hoisted) == 0 {
		if end != nil {
			end()
		}
		return
	}

	// The children's layouts and where they are carried from are those
	// they were snapped with: their rounding stands.
	origin := Point[float32]{cumulativeX, cumulativeY}
	ratio32 := float32(ratio)
	if st.kidsRounded && st.kidsPerformed == st.performed && st.kidsRatio == ratio32 &&
		sameSnap(st.kidsOrigin, origin, ratio) && exactSums(x, y, u, ratio) {
		if end != nil {
			end()
		}
		return
	}
	st.kidsRounded, st.kidsPerformed, st.kidsOrigin, st.kidsRatio = true, st.performed, origin, ratio32
	st.rounds++

	// In-flow children are rounded relative to this node. Out-of-flow ones
	// are rounded through their containing block's hoisted list instead, so
	// that each node is visited once and relative to the box its location is
	// relative to.
	for i := range count {
		child := n.Child(i)
		cs := child.Style()
		if !(cs.Position.isOutOfFlow() && cs.Display != DisplayNone) {
			roundLayout(child, cumulativeX, cumulativeY, px, py, ratio)
		}
	}
	for _, child := range hoisted {
		roundLayout(child, cumulativeX, cumulativeY, px, py, ratio)
	}
	if end != nil {
		end()
	}
}
