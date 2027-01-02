package layout

import "slices"

// Node is a box layout reads and writes. The caller implements it over its
// own tree; layout never keeps a Node beyond the call that received it
// except in the State of its containing block (see [State.Hoisted]).
type Node interface {
	// Style returns the node's style. Layout only reads it.
	Style() *Style
	// ChildCount returns the number of children, out-of-flow ones included.
	ChildCount() int
	// Child returns the child at index i.
	Child(i int) Node
	// Measure returns the size of a leaf's content box, given the
	// dimensions already known and the space available for the rest. Layout
	// calls it only for nodes without children; a node with no content
	// returns a zero size, or the known dimensions.
	Measure(known Size[Opt], available Size[AvailableSpace]) Size[float32]
	// FirstBaseline returns how far the first baseline of a leaf's content is
	// below the top of its content box, laid out in one of size content, or
	// none, which has its bottom edge stand in for it. Layout calls it only
	// where something aligns by it.
	FirstBaseline(content Size[float32]) Opt
	// LayoutState returns the storage layout keeps for the node. It must
	// return the same State every time.
	LayoutState() *State
	// LayoutStats returns the per-tree cache statistics sink, or nil when
	// statistics are not collected.
	LayoutStats() *Stats
}

// Stats counts layout cache lookups and uncached computations for a tree.
type Stats struct {
	Lookups  uint64
	Computed uint64
}

// stateExtra holds layout state needed only by nodes with out-of-flow
// children, grids, leaf measurement tracking, or work attribution.
type stateExtra struct {
	beginWork func() func()
	hoisted   []Node
	// spare is the buffer of the out-of-flow candidates its last layout
	// collected, which the next one collects into: a table's absolutely
	// placed cells allocated a list per row each layout.
	spare []oofCandidate
	// flexItems reuses the flex item slice for containers with more than 16 children so large lists avoid per-commit allocations and sync.Pool GC eviction without growing leaf nodes or small containers.
	flexItems []flexItem
	// grid is the detailed grid information of a grid container, which
	// positions its out-of-flow children against grid areas.
	grid *gridInfo
}

// leafAnswers stores a leaf's recorded layout answers for MeasuresAsBefore,
// kept separate from stateExtra so containers never pay for leaf answer slots
// and leaves never pay for container-only fields. Four inline slots cover the
// common flex/grid measure passes without spilling to a separate slice.
type leafAnswers struct {
	list []answer
	buf  [4]answer
}

// State is what layout keeps for a node: its results, its cache and the
// out-of-flow boxes it positions. The zero State is ready to use.
type State struct {
	// Unrounded is the layout Compute last stored.
	Unrounded Layout
	// Rounded is Unrounded snapped to whole pixels by Round.
	Rounded Layout

	cache cache

	// lastIn is what the parent's last full layout gave the node while
	// hasLast is set; the corresponding output lives in cache.final.
	lastIn answerIn

	extra *stateExtra
	asked *leafAnswers

	// performed is the pass (passes) that last laid the node's children
	// out, writing their Unrounded layouts. Round snaps the children again
	// only when that pass is not the one their Rounded layouts came of
	// (kidsPerformed), when the node's own position moved off its pixels
	// (kidsOrigin), or when the pixels changed (kidsRatio): a tree laid
	// out from its caches but for one path rounds that path.
	performed     uint64
	kidsPerformed uint64
	// rounds counts the times Round snapped the children.
	rounds     uint64
	kidsOrigin Point[float32]
	kidsRatio  float32

	// SkipAnswers disables recording leaf answers for MeasuresAsBefore on
	// nodes whose content never changes its intrinsic measurement.
	SkipAnswers bool
	hasLast     bool
	askedOver   bool
	kidsRounded bool
}

func (s *State) ensureExtra() *stateExtra {
	if s.extra == nil {
		s.extra = &stateExtra{}
	}
	return s.extra
}

// SetBeginWork optionally attributes this node's recursive layout work.
// Its returned function restores the caller's attribution.
func (s *State) SetBeginWork(fn func() func()) {
	if fn == nil {
		if s.extra != nil {
			s.extra.beginWork = nil
		}
		return
	}
	s.ensureExtra().beginWork = fn
}

func (s *State) beginWork() func() func() {
	if s.extra == nil {
		return nil
	}
	return s.extra.beginWork
}

func (s *State) gridInfo() *gridInfo {
	if s.extra == nil {
		return nil
	}
	return s.extra.grid
}

// Rounds is how many times Round has snapped the children: what walks
// the rounded tree need not go under a node whose count it saw, but for
// what is rounded through another containing block.
func (s *State) Rounds() uint64 { return s.rounds }

// leafOutput is the subset of layoutOutput that computeLeafLayout produces.
// computeLeafLayout always leaves scrollableOverflow.Left and .Top at 0.
type leafOutput struct {
	size                      Size[float32]
	overflowRight             float32
	overflowBottom            float32
	baseline                  float32 // where hasBaseline: an Opt would pad the answer
	hasBaseline               bool
	marginsCanCollapseThrough bool
}

// answerIn is a compact, branchless lossless packing of layoutInput for leaf
// answer caching and State.lastIn (36 bytes vs 72 bytes for layoutInput).
type answerIn struct {
	knownW, knownH       float32
	parentW, parentH     float32
	availW, availH       float32
	availMaxW, availMaxH float32
	flags                uint32
}

const (
	ansAvailWKindShift = 0 // 2 bits
	ansAvailHKindShift = 2 // 2 bits
	ansRunModeShift    = 4 // 2 bits
	ansSizingModeShift = 6 // 1 bit
	ansAxisShift       = 7 // 2 bits

	ansKnownWValid uint32 = 1 << 9
	ansKnownHValid uint32 = 1 << 10
	ansParentWVal  uint32 = 1 << 11
	ansParentHVal  uint32 = 1 << 12
	ansAvailWFit   uint32 = 1 << 13
	ansAvailHFit   uint32 = 1 << 14
	ansAvailWMaxV  uint32 = 1 << 15
	ansAvailHMaxV  uint32 = 1 << 16
	ansVMarginS    uint32 = 1 << 17
	ansVMarginE    uint32 = 1 << 18
	ansKnownWDef   uint32 = 1 << 19
	ansKnownHDef   uint32 = 1 << 20
	ansIgnoreConst uint32 = 1 << 21
	ansBaseline    uint32 = 1 << 22
)

func packAnswerIn(in *layoutInput) answerIn {
	flags := uint32(in.availableSpace.Width.Kind)<<ansAvailWKindShift |
		uint32(in.availableSpace.Height.Kind)<<ansAvailHKindShift |
		uint32(in.runMode)<<ansRunModeShift |
		uint32(in.sizingMode)<<ansSizingModeShift |
		uint32(in.axis)<<ansAxisShift
	if in.knownDimensions.Width.Valid {
		flags |= ansKnownWValid
	}
	if in.knownDimensions.Height.Valid {
		flags |= ansKnownHValid
	}
	if in.parentSize.Width.Valid {
		flags |= ansParentWVal
	}
	if in.parentSize.Height.Valid {
		flags |= ansParentHVal
	}
	if in.availableSpace.Width.Fit {
		flags |= ansAvailWFit
	}
	if in.availableSpace.Height.Fit {
		flags |= ansAvailHFit
	}
	if in.availableSpace.Width.Max.Valid {
		flags |= ansAvailWMaxV
	}
	if in.availableSpace.Height.Max.Valid {
		flags |= ansAvailHMaxV
	}
	if in.verticalMarginsAreCollapsible.Start {
		flags |= ansVMarginS
	}
	if in.verticalMarginsAreCollapsible.End {
		flags |= ansVMarginE
	}
	if in.knownDimensionsAreDefinite.Width {
		flags |= ansKnownWDef
	}
	if in.knownDimensionsAreDefinite.Height {
		flags |= ansKnownHDef
	}
	if in.ignoreSizeConstraints {
		flags |= ansIgnoreConst
	}
	if in.baseline {
		flags |= ansBaseline
	}
	return answerIn{
		knownW:    in.knownDimensions.Width.Value,
		knownH:    in.knownDimensions.Height.Value,
		parentW:   in.parentSize.Width.Value,
		parentH:   in.parentSize.Height.Value,
		availW:    in.availableSpace.Width.Value,
		availH:    in.availableSpace.Height.Value,
		availMaxW: in.availableSpace.Width.Max.Value,
		availMaxH: in.availableSpace.Height.Max.Value,
		flags:     flags,
	}
}

func (a answerIn) unpack() layoutInput {
	f := a.flags
	return layoutInput{
		knownDimensions: Size[Opt]{
			Width:  Opt{Value: a.knownW, Valid: f&ansKnownWValid != 0},
			Height: Opt{Value: a.knownH, Valid: f&ansKnownHValid != 0},
		},
		parentSize: Size[Opt]{
			Width:  Opt{Value: a.parentW, Valid: f&ansParentWVal != 0},
			Height: Opt{Value: a.parentH, Valid: f&ansParentHVal != 0},
		},
		availableSpace: Size[AvailableSpace]{
			Width: AvailableSpace{
				Value: a.availW,
				Kind:  SpaceKind((f >> ansAvailWKindShift) & 3),
				Fit:   f&ansAvailWFit != 0,
				Max:   Opt{Value: a.availMaxW, Valid: f&ansAvailWMaxV != 0},
			},
			Height: AvailableSpace{
				Value: a.availH,
				Kind:  SpaceKind((f >> ansAvailHKindShift) & 3),
				Fit:   f&ansAvailHFit != 0,
				Max:   Opt{Value: a.availMaxH, Valid: f&ansAvailHMaxV != 0},
			},
		},
		verticalMarginsAreCollapsible: Line[bool]{
			Start: f&ansVMarginS != 0,
			End:   f&ansVMarginE != 0,
		},
		knownDimensionsAreDefinite: Size[bool]{
			Width:  f&ansKnownWDef != 0,
			Height: f&ansKnownHDef != 0,
		},
		runMode:               runMode((f >> ansRunModeShift) & 3),
		sizingMode:            sizingMode((f >> ansSizingModeShift) & 1),
		axis:                  requestedAxis((f >> ansAxisShift) & 3),
		ignoreSizeConstraints: f&ansIgnoreConst != 0,
		baseline:              f&ansBaseline != 0,
	}
}

// answer is what a leaf gave back for an input.
type answer struct {
	in  answerIn
	out leafOutput
}

// maxAsked is how many answers a leaf keeps: layout asks a few, its sizes
// in measuring passes and its final one; more come of layouts at many
// sizes (a window resized), and are not worth measuring again.
const maxAsked = 8

// Invalidate drops the node's cached results, as it must be when the node's
// style, children or content change; its ancestors must be invalidated too.
// It reports whether there was anything to drop, so that a caller walking up
// the tree may stop at an ancestor already invalidated.
func (s *State) Invalidate() bool {
	if s.asked != nil {
		s.asked.list = s.asked.list[:0]
	}
	s.askedOver = false
	return s.cache.clear()
}

// ask records a leaf's answer to in.
func (s *State) ask(in *layoutInput, out *layoutOutput) {
	if s.SkipAnswers || s.askedOver {
		return
	}
	la := s.asked
	if la == nil {
		la = &leafAnswers{}
		la.list = la.buf[:0]
		s.asked = la
	}
	packed := packAnswerIn(in)
	for i := range la.list {
		if la.list[i].in == packed {
			return
		}
	}
	if len(la.list) == maxAsked {
		la.list = la.list[:0]
		s.askedOver = true
		return
	}
	if len(la.list) == cap(la.list) {
		grown := make([]answer, len(la.list), maxAsked)
		copy(grown, la.list)
		la.list = grown
	}
	la.list = append(la.list, answer{
		in: packed,
		out: leafOutput{
			size:                      out.size,
			overflowRight:             out.scrollableOverflow.Right,
			overflowBottom:            out.scrollableOverflow.Bottom,
			baseline:                  out.baselines.first.Value,
			hasBaseline:               out.baselines.first.Valid,
			marginsCanCollapseThrough: out.marginsCanCollapseThrough,
		},
	})
}

// Hoisted returns the out-of-flow (absolutely or fixed positioned) boxes for
// which the node was the containing block in the last layout. Their layouts
// are relative to this node rather than to their parent.
func (s *State) Hoisted() []Node {
	if s.extra == nil {
		return nil
	}
	return s.extra.hoisted
}

// Layout is a node's computed layout.
type Layout struct {
	// Order is the node's paint order among its siblings.
	Order uint32
	// Location is the position of the border box's top-left corner,
	// relative to the parent's border box, or for an out-of-flow box to its
	// containing block's.
	Location Point[float32]
	// Size is the border box size.
	Size Size[float32]
	// ScrollableOverflow is the extent of the content's scrollable overflow,
	// as edge coordinates relative to the padding box's start.
	ScrollableOverflow Rect[float32]
	// ScrollbarSize is the space taken by scrollbars: the width of a
	// vertical one and the height of a horizontal one.
	ScrollbarSize Size[float32]
	Border        Rect[float32]
	Padding       Rect[float32]
	Margin        Rect[float32]
}

// ScrollableBounds is the child's box and visible overflow reachable from a scroll container.
func (l *Layout) ScrollableBounds(style *Style) Rect[float32] {
	return scrollableOverflowContribution(l.Location, l.Size, l.ScrollableOverflow, style.Overflow, style.Contain, true)
}

// ContentBoxSize is the size inside the padding and border.
func (l *Layout) ContentBoxSize() Size[float32] {
	return Size[float32]{
		Width:  l.Size.Width - l.Padding.Left - l.Padding.Right - l.Border.Left - l.Border.Right,
		Height: l.Size.Height - l.Padding.Top - l.Padding.Bottom - l.Border.Top - l.Border.Bottom,
	}
}

// ScrollWidth is how far the content can scroll horizontally.
func (l *Layout) ScrollWidth() float32 {
	return fmax(0, l.ScrollableOverflow.Right+fmin(l.ScrollbarSize.Width, l.Size.Width)-l.Size.Width+
		l.Border.Left+l.Border.Right)
}

// ScrollHeight is how far the content can scroll vertically.
func (l *Layout) ScrollHeight() float32 {
	return fmax(0, l.ScrollableOverflow.Bottom+fmin(l.ScrollbarSize.Height, l.Size.Height)-l.Size.Height+
		l.Border.Top+l.Border.Bottom)
}

// runMode says what a layout call computes.
type runMode uint8

const (
	// performLayout computes the node's size and lays out its subtree.
	performLayout runMode = iota
	// computeSize computes only the node's size.
	computeSize
	// performHiddenLayout zeroes the layouts of a display: none subtree.
	performHiddenLayout
)

// sizingMode says whether a node's own size styles apply.
type sizingMode uint8

const (
	// contentSize ignores the node's preferred size styles, clamping the
	// content size by its min and max sizes unless ignoreSizeConstraints is
	// set.
	contentSize sizingMode = iota
	// inherentSize applies the node's size styles.
	inherentSize
)

// requestedAxis is the axis whose size a computeSize call needs.
type requestedAxis uint8

const (
	requestHorizontal requestedAxis = iota
	requestVertical
	requestBoth
)

func requestAxis(axis AbsoluteAxis) requestedAxis {
	if axis == Horizontal {
		return requestHorizontal
	}
	return requestVertical
}

// layoutInput is Taffy's LayoutInput: what a parent asks of a child.
type layoutInput struct {
	knownDimensions Size[Opt]
	parentSize      Size[Opt]
	availableSpace  Size[AvailableSpace]
	// verticalMarginsAreCollapsible says whether the node's top and bottom
	// margins may collapse with its children's (block layout).
	verticalMarginsAreCollapsible Line[bool]
	knownDimensionsAreDefinite    Size[bool]
	runMode                       runMode
	sizingMode                    sizingMode
	axis                          requestedAxis
	// ignoreSizeConstraints measures content ignoring its min and max sizes:
	// an intrinsic size measurement, or a flex item's flex base size.
	ignoreSizeConstraints bool
	// baseline asks a performLayout run for the first baseline of the node's
	// content too, which costs a text's lines being laid out: without it a
	// leaf reports none and a container's comes from its leaves' bottom edges.
	baseline bool
}

var hiddenInput = layoutInput{
	runMode:                    performHiddenLayout,
	knownDimensionsAreDefinite: Size[bool]{true, true},
	availableSpace:             maxContentSpaces,
	sizingMode:                 inherentSize,
	axis:                       requestBoth,
}

// collapsibleMarginSet tracks the largest positive and the most negative of
// a set of adjoining margins.
type collapsibleMarginSet struct {
	positive, negative float32
}

func marginSetFrom(margin float32) collapsibleMarginSet {
	if margin >= 0 {
		return collapsibleMarginSet{positive: margin}
	}
	return collapsibleMarginSet{negative: margin}
}

func (m collapsibleMarginSet) collapseWithMargin(margin float32) collapsibleMarginSet {
	if margin >= 0 {
		m.positive = fmax(m.positive, margin)
	} else {
		m.negative = fmin(m.negative, margin)
	}
	return m
}

func (m collapsibleMarginSet) collapseWithSet(o collapsibleMarginSet) collapsibleMarginSet {
	m.positive = fmax(m.positive, o.positive)
	m.negative = fmin(m.negative, o.negative)
	return m
}

func (m collapsibleMarginSet) resolve() float32 { return m.positive + m.negative }

// baselines holds a box's first baseline.
type baselines struct {
	first Opt
}

// layoutOutput is Taffy's LayoutOutput: what a child reports to its parent.
type layoutOutput struct {
	// oofCandidates are out-of-flow boxes in the subtree whose containing
	// block is further up, in document order.
	oofCandidates      []oofCandidate
	scrollableOverflow Rect[float32]
	baselines          baselines
	topMargin          collapsibleMarginSet
	bottomMargin       collapsibleMarginSet
	// oofArea is set by container algorithms in performLayout runs, when
	// hasOofArea is: the area against which the node positions the
	// out-of-flow boxes it contains.
	oofArea                   oofPositioningArea
	size                      Size[float32]
	marginsCanCollapseThrough bool
	hasOofArea                bool
}

func outputFromSizes(size Size[float32], overflow Rect[float32], b baselines) layoutOutput {
	return layoutOutput{size: size, scrollableOverflow: overflow, baselines: b}
}

func outputFromOuterSize(size Size[float32]) layoutOutput { return layoutOutput{size: size} }

// clone copies o so that its candidate list is not shared.
func (o layoutOutput) clone() layoutOutput {
	if len(o.oofCandidates) > 0 {
		o.oofCandidates = slices.Clone(o.oofCandidates)
	}
	return o
}

// oofPositioningArea is a containing block's inset-resolution area: its
// size, and its offset from the border box.
type oofPositioningArea struct {
	size   Size[float32]
	offset Point[float32]
}

// axisStaticEdge is an edge (or the center) an out-of-flow box aligns to.
type axisStaticEdge uint8

const (
	edgeStart axisStaticEdge = iota
	edgeCenter
	edgeEnd
)

// axisStaticAlign is how an out-of-flow box aligns within its static
// position area: by keyword, falling back when safe alignment overflows.
type axisStaticAlign struct {
	keyword  axisStaticEdge
	safety   AlignmentSafety
	fallback axisStaticEdge
}

func staticAlignOf(edge axisStaticEdge) axisStaticAlign {
	return axisStaticAlign{keyword: edge, fallback: edge}
}

// axisStaticPosition is an out-of-flow box's static position on one axis:
// the area it would occupy in flow, and how it aligns there.
type axisStaticPosition struct {
	area  Line[float32]
	align axisStaticAlign
}

func staticPositionFromEdge(anchor float32, edge axisStaticEdge) axisStaticPosition {
	return axisStaticPosition{area: Line[float32]{anchor, anchor}, align: staticAlignOf(edge)}
}

// staticPositionFromAlignment records an alignment whose self-start and
// self-end are already resolved.
func staticPositionFromAlignment(alignment Align, area Line[float32], axisIsRTL bool) axisStaticPosition {
	edgeFor := func(k AlignKeyword) axisStaticEdge {
		startPosition := !(k == AlignEnd || k == AlignFlexEnd) != axisIsRTL
		switch {
		case k == AlignCenter:
			return edgeCenter
		case startPosition:
			return edgeStart
		}
		return edgeEnd
	}
	fallback := alignment.Keyword
	if alignment.Safety == Safe {
		fallback = AlignStart
	}
	return axisStaticPosition{
		area: area,
		align: axisStaticAlign{
			keyword:  edgeFor(alignment.Keyword),
			safety:   alignment.Safety,
			fallback: edgeFor(fallback),
		},
	}
}

// oofCandidate is an out-of-flow box waiting for its containing block. Its
// static position is relative to the border box of the node holding it.
type oofCandidate struct {
	node           Node
	order          uint32
	position       Position
	staticPosition Point[axisStaticPosition]
}

// translateCandidates moves candidates' static positions by offset.
func translateCandidates(cs []oofCandidate, offset Point[float32]) {
	for i := range cs {
		sp := &cs[i].staticPosition
		sp.X.area.Start += offset.X
		sp.X.area.End += offset.X
		sp.Y.area.Start += offset.Y
		sp.Y.area.End += offset.Y
	}
}
