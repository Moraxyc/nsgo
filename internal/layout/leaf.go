package layout

// computeLeafLayout sizes a node without children around its measured
// content: Taffy's compute_leaf_layout.
func computeLeafLayout(in layoutInput, style *Style, n Node) layoutOutput {
	known, parentSize := in.knownDimensions, in.parentSize

	// Both horizontal and vertical percentage padding and borders resolve
	// against the containing block's inline size (width), as CSS specifies.
	var padding, border, paddingBorder Rect[float32]
	var pbSum, boxSizingAdjustment Size[float32]
	hasBoxAdj := false
	if style.Padding != (Rect[Length]{}) || style.Border != (Rect[Length]{}) {
		padding = rectResolveOrZero(style.Padding, parentSize.Width)
		border = rectResolveOrZero(style.Border, parentSize.Width)
		paddingBorder = rectAdd(padding, border)
		pbSum = rectSumAxes(paddingBorder)
		if style.BoxSizing == ContentBox && pbSum != (Size[float32]{}) {
			boxSizingAdjustment = pbSum
			hasBoxAdj = true
		}
	}

	// Resolve the node's preferred, min and max sizes against the available
	// space. In content-size mode the preferred size styles are ignored, but
	// min and max still clamp the content size unless measuring an intrinsic
	// size or flex base size.
	var nodeSize, nodeMinSize, nodeMaxSize Size[Opt]
	var aspectRatio Opt
	if in.sizingMode == contentSize {
		ratio := style.AspectRatio
		transferredMin, transferredMax := noneSize, noneSize
		if !in.ignoreSizeConstraints {
			if style.MinSize != (Size[Length]{}) {
				minStyle := sizeMaybeResolve(style.MinSize, parentSize)
				nodeMinSize = minStyle
				transferredMin = minStyle
				if ratio.Valid {
					transferredMin = optsAspectRatio(minStyle, ratio)
				}
				if hasBoxAdj {
					nodeMinSize = optsAddF(nodeMinSize, boxSizingAdjustment)
					transferredMin = optsAddF(transferredMin, boxSizingAdjustment)
				}
			}
			if style.MaxSize != (Size[Length]{}) {
				maxStyle := sizeMaybeResolve(style.MaxSize, parentSize)
				nodeMaxSize = maxStyle
				transferredMax = maxStyle
				if ratio.Valid {
					transferredMax = optsAspectRatio(maxStyle, ratio)
				}
				if hasBoxAdj {
					nodeMaxSize = optsAddF(nodeMaxSize, boxSizingAdjustment)
					transferredMax = optsAddF(transferredMax, boxSizingAdjustment)
				}
			}
		}
		nodeSize = transferAspectRatio(known, in.knownDimensionsAreDefinite, ratio, transferredMin, transferredMax)
	} else {
		aspectRatio = style.AspectRatio
		var styleSize Size[Opt]
		if style.Size != (Size[Length]{}) || aspectRatio.Valid {
			styleSize = resolveSize(style.Size, style.MinSize, style.MaxSize, parentSize, aspectRatio)
			if hasBoxAdj {
				styleSize = optsAddF(styleSize, boxSizingAdjustment)
			}
		}
		if style.MinSize != (Size[Length]{}) {
			nodeMinSize = sizeMaybeResolve(style.MinSize, parentSize)
			if aspectRatio.Valid {
				nodeMinSize = optsAspectRatio(nodeMinSize, aspectRatio)
			}
			if hasBoxAdj {
				nodeMinSize = optsAddF(nodeMinSize, boxSizingAdjustment)
			}
		}
		if style.MaxSize != (Size[Length]{}) {
			nodeMaxSize = sizeMaybeResolve(style.MaxSize, parentSize)
			if hasBoxAdj {
				nodeMaxSize = optsAddF(nodeMaxSize, boxSizingAdjustment)
			}
		}
		nodeSize = optsOr(known, styleSize)
	}

	// Scrollbar gutters are reserved on the axis opposite the scrolling one.
	gutter := style.scrollbarGutter()
	contentBoxInset := paddingBorder
	contentBoxInset.Right += gutter.X
	contentBoxInset.Bottom += gutter.Y

	preventsCollapseThrough := !style.isBlock() ||
		style.Overflow.X.isScrollContainer() ||
		style.Overflow.Y.isScrollContainer() ||
		style.Position.isOutOfFlow() ||
		style.Contain.establishesIndependentFormattingContext() ||
		padding.Top > 0 || padding.Bottom > 0 || border.Top > 0 || border.Bottom > 0 ||
		(nodeSize.Height.Valid && nodeSize.Height.Value > 0) ||
		(nodeMinSize.Height.Valid && nodeMinSize.Height.Value > 0)

	// Return early if both width and height are known.
	if in.runMode == computeSize && preventsCollapseThrough && optsBoth(nodeSize) {
		size := sizeMax(sizeClamp(optsUnwrapOr(nodeSize, Size[float32]{}), nodeMinSize, nodeMaxSize), pbSum)
		return layoutOutput{size: size}
	}

	// Compute the available space. Content-size measurements keep the space
	// unclamped by the min and max that clamp their result.
	availableMin, availableMax := nodeMinSize, nodeMaxSize
	if in.sizingMode == contentSize {
		availableMin, availableMax = noneSize, noneSize
	}
	available := Size[AvailableSpace]{
		Width: leafAvailable(in.availableSpace.Width, known.Width, nodeSize.Width, availableMin.Width,
			availableMax.Width, rectHSum(contentBoxInset)),
		Height: leafAvailable(in.availableSpace.Height, known.Height, nodeSize.Height, availableMin.Height,
			availableMax.Height, rectVSum(contentBoxInset)),
	}

	// Measure the node.
	measureKnown := known
	if in.runMode == performLayout {
		measureKnown = noneSize
	}
	measured := n.Measure(measureKnown, available)
	clamped := sizeClamp(optsUnwrapOr(optsOr(known, nodeSize), sizeAdd(measured, rectSumAxes(contentBoxInset))),
		nodeMinSize, nodeMaxSize)
	size := Size[float32]{
		Width:  clamped.Width,
		Height: fmax(clamped.Height, aspectHeight(clamped.Width, aspectRatio)),
	}
	size = sizeMax(size, pbSum)

	// A scroll container's own end padding is part of its scrollable
	// overflow; other boxes don't extend their overflow by their padding.
	isScrollContainer := style.Overflow.X.isScrollContainer() || style.Overflow.Y.isScrollContainer()
	startPadding, endPadding := padding.Left, padding.Right
	if style.Direction.isRTL() {
		startPadding, endPadding = padding.Right, padding.Left
	}
	overflow := Rect[float32]{
		Right:  startPadding + measured.Width,
		Bottom: padding.Top + measured.Height,
	}
	if isScrollContainer {
		overflow.Right += endPadding
		overflow.Bottom += padding.Bottom
	}

	var first baselines
	if in.baseline {
		content := sizeMax(sizeSub(size, rectSumAxes(contentBoxInset)), Size[float32]{})
		if b := n.FirstBaseline(content); b.Valid {
			first.first = Some(paddingBorder.Top + b.Value)
		}
	}

	return layoutOutput{
		size:                      size,
		baselines:                 first,
		scrollableOverflow:        overflow,
		marginsCanCollapseThrough: !preventsCollapseThrough && size.Height == 0 && measured.Height == 0,
	}
}

// leafAvailable is the space a leaf's content may use on one axis.
func leafAvailable(available AvailableSpace, known, nodeSize, min, max Opt, inset float32) AvailableSpace {
	if known.Valid {
		available = Definite(known.Value)
	} else if nodeSize.Valid {
		available = Definite(nodeSize.Value)
	}
	if available.isDefinite() {
		available.Value = fclamp(available.Value, min, max) - inset
		if !known.Valid && !nodeSize.Valid {
			available.Fit = true
			if max.Valid {
				available.Max = Some(fmax(max.Value-inset, 0))
			}
		}
	}
	return available
}

// aspectHeight is the height an aspect ratio gives a width, or 0 without a
// ratio.
func aspectHeight(width float32, ratio Opt) float32 {
	if ratio.Valid {
		return width / ratio.Value
	}
	return 0
}
