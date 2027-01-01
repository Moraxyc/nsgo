package datatable

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
)

// cellTooltip is a cell's tooltip, shown above it while open says: the cell takes no pointer, so the table's hit layer, not the view's hover, opens it.
type cellTooltip struct {
	t    *dataTable
	open func() bool
	text func() string
}

// Render implements core.Node; a View mounts a cellTooltip through Hint only.
func (cellTooltip) Render(*core.Scope) core.Node { return nil }

// Hint implements core.HintTooltip.
func (c cellTooltip) Hint(_ *core.Scope, anchor *core.Ref) (core.Node, func(core.HintChange)) {
	return core.Overlay{Anchor: anchor, Placement: core.PlaceTop, Offset: 4, Margin: 4, PointerEvents: core.PointerEventsNone,
		Class: c.t.p.Classes.CellTooltip,
		StyleFunc: func() core.Style {
			if !c.open() {
				return core.Style{Display: core.DisplayNone}
			}
			return c.t.styles().CellTooltip
		}, Children: []core.Node{core.Text{ContentFunc: c.text}}}, func(core.HintChange) {}
}

// The table's view, in layers:
//
//   - the body, taking no pointer: the cells of the rows and columns in
//     view and a reach around them, placed where the table last scrolled
//     to, in three regions: the row numbers, the fixed columns (which move
//     with the rows only) and the scrolling columns;
//   - the hit layer over it: a vertical scroll view of a horizontal one of
//     an empty box of the content's size, scaled past a few million
//     points. The platforms scroll it, its box takes presses, hovers and
//     the context menu, and it draws nothing but its scroll bar, which so
//     lies over the rows' backgrounds;
//   - the header above them: group labels and titles in the same regions,
//     the columns' resize handles and the drop line of a column moved;
//   - on desktops, a horizontal scroll bar over the body's bottom edge
//     that moves the table's horizontal scroll view, whose own bar lies at
//     the end of a content as tall as all the rows.

const (
	// stripHeight is the desktops' horizontal scroll bar band.
	stripHeight = 12
	// dropLine is the drop line's width.
	dropLine = 2
	// stripEcho is how long after a move of one of the two horizontal
	// scroll views the other's moves are its echoes.
	stripEcho = 250 * time.Millisecond
)

// Render implements core.Node.
func (p DataTable) Render(cx *core.Scope) core.Node {
	t := newDataTable(cx, p)
	font := t.font()
	root := core.Style{Overflow: core.Hidden, FontSize: font.Size, FontFamily: font.Family}.Merge(p.Style)
	return core.View{
		Ref: t.focusRef, Role: t.role(), MultiSelectable: p.MultiSelect && !p.NoRowSelect, Label: p.Label, LabelFunc: p.LabelFunc, Focusable: func() bool { return true },
		OnFocus: func() { t.focused.Set(true) }, OnBlur: func() { t.focused.Set(false) },
		TestID: p.TestID, OnLayout: p.OnLayout, Tooltip: p.Tooltip, Class: parts.JoinClasses(p.Classes.Root, p.Class), Style: root, StyleFunc: p.StyleFunc,
		Children: []core.Node{core.View{
			// The frame is the padding box: the layers lie in it, and its
			// size is the viewport's.
			Style:    fill0(),
			OnLayout: func(b core.Bounds) { t.viewport.Set(b.Size) },
			Children: []core.Node{
				t.body(),
				t.hitLayer(),
				t.header(),
				t.strip(),
				t.overlays(),
				core.Show{When: t.focused.Get, Then: func(cx *core.Scope) core.Node {
					return t.keys(cx)
				}},
			},
		}},
	}
}

// fill0 is an absolute view over its parent.
func fill0() core.Style {
	z := core.Pt(0)
	return core.Style{Position: core.Absolute, Left: z, Top: z, Right: z, Bottom: z}
}

// px is a length of v points.
func px[T float32 | float64 | int](v T) core.Length { return core.Pt(core.Points(v)) }

// merge merges styles in order, later ones winning.
func merge(styles ...core.Style) core.Style {
	var out core.Style
	for _, s := range styles {
		if !s.IsZero() {
			out = out.Merge(s)
		}
	}
	return out
}

func mergeNonZero(base, over core.Style) core.Style {
	if over.IsZero() {
		return base
	}
	return base.Merge(over)
}

// styled reports whether a column's style is set to more than nothing.
func styled(s *core.Style) bool { return s != nil && !s.IsZero() }

// mergeColumn merges a column's style over base, when it has one.
func mergeColumn(base core.Style, over *core.Style) core.Style {
	if !styled(over) {
		return base
	}
	return base.Merge(*over)
}

// contentWidth is the scaled horizontal scroll bar's width, whole columns included.
func (t *dataTable) contentWidth() float32 {
	g := t.sizes.Get()
	return g.lead + g.fixed + float32(g.x.extent()) + g.right
}

// windowContentWidth is the 1:1 hit layer's box width, whole columns included.
func (t *dataTable) windowContentWidth() float32 {
	g := t.sizes.Get()
	return g.lead + g.fixed + float32(g.x.windowExtent()) + g.right
}

// below is an absolute view under the header.
func (t *dataTable) below() core.Style {
	z := core.Pt(0)
	return core.Style{Position: core.Absolute, Left: z, Right: z, Bottom: z, Top: px(t.sizes.Get().header)}
}

func (t *dataTable) hitLayer() core.Node {
	p := t.p
	behavior := core.ScrollBehavior{NoBounces: p.NoBounce}
	pressed := func(e core.PressEvent) {
		// A drag that selected a range ends in a press, which keeps the
		// keyboard and does not select again.
		if t.cellDrag.moved {
			t.cellDrag.moved = false
			t.hasLastPress = false
			t.focusRef.Focus()
			t.focused.Set(true)
			return
		}
		h := t.hitAt(e.Position)
		if c := t.disclosureAt(h, e.PagePosition); c != nil && t.pressDisclosure(c) {
			return
		}
		t.press(h, e.Clicks, e.Modifiers)
	}
	box := core.View{
		// The hit layer handles pointer presses but is neither an accessibility element nor a Tab stop; keyboard focus belongs to the named grid.
		ImportantForAccessibility: core.ImportantNo,
		NoFocus:                   true,
		StyleFunc: func() core.Style {
			return core.Style{MinWidth: core.Pct(100), Width: px(t.windowContentWidth()), Height: px(t.sizes.Get().y.windowExtent())}
		},
		OnPress:     pressed,
		OnMouseDown: t.cellDragDown,
		OnMouseUp:   func(core.MouseButtonEvent) { t.cellDrag.on = false },
		OnMouseMove: func(e core.MouseEvent) {
			if e.PressedButton == core.MouseButtonNone {
				t.hoverAt(e.Position)
			} else {
				t.cellDragMove(e)
			}
		},
		OnMouseLeave:  func(core.MouseEvent) { t.leave() },
		OnContextMenu: func(e core.ContextMenuEvent) { t.contextMenu(t.hitAt(e.Position), e.PagePosition) },
		TestID:        "data-table-hit",
	}
	return core.Scroll{
		Ref: t.vscroll, TestID: "data-table-scroll", Behavior: behavior, OffsetValues: core.AnimatedXY{Y: t.follow.offY},
		HideIndicator: p.NoScrollbar || p.NoVerticalScrollbar, Bar: p.Bar,
		VirtualRange: func() core.ScrollRange {
			g := t.sizes.Get()
			if !g.y.scaled() {
				return core.ScrollRange{}
			}
			return core.ScrollRange{Total: g.y.total, Origin: t.originY.Get()}
		},
		OnVirtualScroll: func(offset float64) { t.scrollToContentY(offset, false) },
		StyleFunc:       t.below,
		OnScroll: func(e core.ScrollEvent) {
			if e.Stale {
				return
			}
			g := t.untrackedGeo()
			if next, shift, ok := g.y.rebase(t.originY.GetUntracked(), float64(e.Offset.Y)); ok {
				t.cx.Batch(func() {
					t.originY.Set(next)
					t.scrollY.Set(core.Points(float64(e.Offset.Y) - shift))
				})
				t.vscroll.ScrollBy(core.Point{Y: core.Points(-shift)})
				return
			}
			t.scrollY.Set(e.Offset.Y)
		},
		Children: []core.Node{core.View{
			Style:     core.Style{Direction: core.Row, AlignItems: core.AlignStretch},
			StyleFunc: func() core.Style { return core.Style{Height: px(t.sizes.Get().y.windowExtent())} },
			Children: []core.Node{core.Scroll{
				Horizontal: true, Ref: t.hscroll, TestID: "data-table-columns", HideIndicator: true, Behavior: behavior,
				OffsetValues: core.AnimatedXY{X: t.follow.offX},
				Style:        core.Style{FlexGrow: 1},
				OnScroll: func(e core.ScrollEvent) {
					if e.Stale {
						return
					}
					g := t.untrackedGeo()
					origin := t.originX.GetUntracked()
					scroll := core.Untracked(t.cx, func() core.Points { return t.nativeX(e.Offset.X) })
					if next, shift, ok := g.x.rebase(origin, float64(scroll)); ok {
						origin = next
						scroll = core.Points(float64(scroll) - shift)
						t.cx.Batch(func() {
							t.originX.Set(next)
							t.scrollX.Set(scroll)
						})
						t.hscroll.ScrollBy(core.Point{X: t.nativeBy(core.Points(-shift))})
					} else {
						t.scrollX.Set(scroll)
					}
					// The desktops' bar follows, unless it leads.
					if t.hlead.take(false) {
						t.cx.Untrack(func() {
							t.stripRef.ScrollTo(core.Point{X: t.stripX(core.Points(g.x.scrollPoints(g.x.contentAt(origin, float64(scroll)))))}, false)
						})
					}
				},
				Children: []core.Node{box},
			}},
		}},
	}
}

// tableLead is which side of one axis moved last, so its follower's
// scroll events, which come after the moves that caused them, are echoes
// for a moment after each of the leader's moves and are not sent back.
type tableLead struct {
	side *bool
	at   time.Time
}

// take reports whether side leads: it moved last, or the other side has
// not moved for stripEcho.
func (l *tableLead) take(side bool) bool {
	now := time.Now()
	if l.side != nil && *l.side != side && now.Sub(l.at) < stripEcho {
		return false
	}
	l.side, l.at = &side, now
	return true
}

// strip is the desktops' horizontal scroll bar: a band over the body's
// bottom edge whose own scroll view the bar belongs to, moving the
// table's.
func (t *dataTable) strip() core.Node {
	p := t.p
	return core.Show{
		When: func() bool {
			g := t.sizes.Get()
			return t.cx.Env().Desktop() && !p.NoScrollbar && !p.NoHorizontalScrollbar && g.x.extent() > g.x.viewport
		},
		Then: func(cx *core.Scope) core.Node {
			z := core.Pt(0)
			return core.Scroll{
				Horizontal: true, Ref: t.stripRef, TestID: "data-table-scrollbar", Bar: p.Bar,
				Style: core.Style{Position: core.Absolute, Left: z, Right: z, Bottom: z, Height: px(stripHeight)},
				ContentOffset: core.Point{X: core.Untracked(cx, func() core.Points {
					return t.stripX(core.Points(t.sizes.Get().x.scrollPoints(t.geo().cx)))
				})},
				OnScroll: func(e core.ScrollEvent) {
					if e.Stale {
						return
					}
					g := t.untrackedGeo()
					cx := g.x.contentOffset(float64(core.Untracked(t.cx, func() core.Points { return t.stripX(e.Offset.X) })))
					if t.hlead.take(true) && math.Abs(cx-g.cx) > 0.5 {
						t.scrollToContentX(cx, false)
					}
				},
				Children: []core.Node{core.View{StyleFunc: func() core.Style {
					return core.Style{Height: px(1), Width: px(t.contentWidth())}
				}}},
			}
		},
	}
}

// tableSlots are views made once and kept while the table scrolls, each
// showing the item of the window whose index leaves its slot number when
// divided by their count, the most the window has held.
type tableSlots struct {
	count  *core.Memo[int]
	window *core.Memo[[2]int]
}

func newTableSlots(cx *core.Scope, window func() [2]int) tableSlots {
	w := core.NewMemo(cx, window)
	most := 0
	count := core.NewMemo(cx, func() int {
		r := w.Get()
		most = max(most, r[1]-r[0])
		return most
	})
	return tableSlots{count: count, window: w}
}

func (s tableSlots) list() []int {
	out := make([]int, s.count.Get())
	for i := range out {
		out[i] = i
	}
	return out
}

func (s tableSlots) item(cx *core.Scope, slot int) *core.Memo[int] {
	return core.NewMemo(cx, func() int {
		w := s.window.Get()
		return slotItem(slot, s.count.Get(), w[0], w[1])
	})
}

// tableWindows are what the body's and the header's regions share: the
// windows of rows and columns made and where they are placed from.
type tableWindows struct {
	rowSlots, colSlots tableSlots
	// scrollCols, fixedCols and rightCols are the defs of the scrolling
	// columns made and of those fixed at the left and the right.
	scrollCols, fixedCols, rightCols *core.Memo[[]int]
	// rowOrigin is the first row of the chunk rows are placed from;
	// colOrigin the display index of the first scrolling column of its
	// chunk, whence the scrolling columns are placed; span how far the made
	// scrolling columns reach from it.
	rowOrigin, colOrigin *core.Memo[int]
	span                 *core.Memo[float32]
	// shownCols are the scrolling columns' display indexes in view and one
	// each way, whose cells show their texts; the other cells made keep
	// what they showed, hidden.
	shownCols *core.Signal[[2]int]
	// colsRev is the defsRev the columns made are of: once the app's columns changed, the effect that says which are made is yet to run, and a title it still makes would go and come back, without the keyboard focus it had.
	colsRev *core.Signal[int]
	// sortStop is the key of the column whose title is a Tab stop (sortStop), nil in the body and where nothing sorts.
	sortStop *core.Memo[string]
}

func (t *dataTable) windows(cx *core.Scope) tableWindows {
	w := tableWindows{}
	// What the scroll offsets decide is set by one effect, as signals,
	// rather than read by memos: a signal that does not change reaches no
	// one, while a memo of the offsets has the reactive graph check every
	// cell under it at each scroll frame. Only the region boxes follow the
	// offsets themselves.
	rows := core.NewSignal(cx, [2]int{})
	cols := core.NewSignalFunc(cx, []int(nil), slices.Equal)
	rowOrigin, colOrigin := core.NewSignal(cx, 0), core.NewSignal(cx, 0)
	w.shownCols, w.colsRev = core.NewSignal(cx, [2]int{}), core.NewSignal(cx, 0)
	cx.Effect(func() {
		w.colsRev.Set(t.defsRev.Get())
		g := t.geo()
		rowTotal := t.rowCount()
		rh := float64(g.rowHeight)
		vs, ve := g.visibleRows(rowTotal)
		// As many rows as the viewport can show at any offset, so the
		// window keeps its length as a scroll moves a row in and out at
		// each edge and no slot is hidden and shown again.
		if g.rowHeight > 0 {
			ve = max(ve, min(vs+int(math.Ceil(g.y.viewport/rh))+1, rowTotal))
		}
		rows.Set(rowWindow(vs, ve, rowTotal))
		rowOrigin.Set(vs / rowChunk * rowChunk)
		c := t.st.columns
		fromX := c.fixedWidth() + g.cx
		cvs, cve := c.visible(fromX, fromX+g.x.viewport)
		colOrigin.Set(max(cvs/columnChunk*columnChunk, c.fixed))
		w.shownCols.Set([2]int{max(cvs-1, c.fixed), min(cve+1, c.scrollEnd())})
		var defs []int
		if cvs < cve {
			cs, ce := t.colsWin.Span(cvs, cve, c.scrollEnd())
			lo, hi := max(cs, c.fixed), min(ce, c.scrollEnd())
			if lo < hi {
				defs = make([]int, 0, hi-lo)
				for d := lo; d < hi; d++ {
					defs = append(defs, c.def(d))
				}
			}
		}
		cols.Set(defs)
	})
	w.rowSlots = newTableSlots(cx, rows.Get)
	w.scrollCols = core.NewMemoFunc(cx, cols.Get, slices.Equal)
	w.colSlots = newTableSlots(cx, func() [2]int {
		defs := w.scrollCols.Get()
		if len(defs) == 0 || !t.st.columns.hasDef(defs[0]) {
			return [2]int{}
		}
		first := t.st.columns.displayOf(defs[0])
		return [2]int{first, min(first+len(defs), t.st.columns.len())}
	})
	w.fixedCols = core.NewMemoFunc(cx, func() []int {
		t.layoutRev.Get()
		return slices.Clone(t.st.columns.order[:t.st.columns.fixed])
	}, slices.Equal)
	w.rightCols = core.NewMemoFunc(cx, func() []int {
		t.layoutRev.Get()
		return slices.Clone(t.st.columns.order[t.st.columns.scrollEnd():])
	}, slices.Equal)
	w.rowOrigin = core.NewMemo(cx, rowOrigin.Get)
	w.colOrigin = core.NewMemo(cx, colOrigin.Get)
	w.span = core.NewMemo(cx, func() float32 {
		t.layoutRev.Get()
		c := t.st.columns
		from := c.startOf(w.colOrigin.Get())
		end := 0.0
		for _, def := range w.scrollCols.Get() {
			if !c.hasDef(def) {
				continue
			}
			d := c.displayOf(def)
			end = math.Max(end, c.start(d)+float64(c.displayWidth(d)))
		}
		return float32(math.Max(end-from, 0))
	})
	return w
}

// rowWindow is the rows made with rows vs to ve in view, of count: half a
// viewport each way, as many more on one side as the other end cuts, so
// the window keeps its length and moves with every row that scrolls.
//
// NSH's window reaches a viewport and a half ahead and moves only near its
// edges, so a scroll inside it commits nothing. The cells here move with
// the scroll views on the main thread (tableFollow), so a commit per row
// costs nothing to see, and rows made ahead were work thrown away: a fast
// scroll replaced the whole window every frame, its rows ahead gone
// before they showed, and a slow one sent the window's next viewport at
// once.
func rowWindow(vs, ve, count int) [2]int {
	if ve <= vs {
		return [2]int{vs, min(vs+16, count)}
	}
	reach := max((ve-vs)/2, 4)
	s, e := vs-reach, ve+reach
	if s < 0 {
		e -= s
		s = 0
	}
	if e > count {
		s = max(s-(e-count), 0)
		e = count
	}
	return [2]int{s, e}
}

// tableRegion is which of the body's regions a row or a title is in.
type tableRegion uint8

const (
	regionLead tableRegion = iota
	regionFixed
	regionScroll
	// regionRight holds the columns fixed at the right.
	regionRight
)

// regionShown reports, tracked, whether the region has columns, or the
// row numbers.
func (t *dataTable) regionShown(which tableRegion) bool {
	switch which {
	case regionLead:
		return t.rowHeaderShown()
	case regionFixed:
		return t.layoutRev.Get() > 0 && t.st.columns.fixed > 0
	case regionRight:
		return t.layoutRev.Get() > 0 && t.st.columns.right > 0
	}
	return true
}

// regionOrigin is where the region's columns are placed from, in the
// unscrolled table.
func (t *dataTable) regionOrigin(which tableRegion, w tableWindows) float64 {
	c := t.st.columns
	switch which {
	case regionScroll:
		return c.startOf(w.colOrigin.Get())
	case regionRight:
		return c.startOf(c.scrollEnd())
	}
	return 0
}

// regionCols is the defs of the columns the region shows.
func (w tableWindows) regionCols(which tableRegion) *core.Memo[[]int] {
	switch which {
	case regionFixed:
		return w.fixedCols
	case regionRight:
		return w.rightCols
	}
	return w.scrollCols
}

func (t *dataTable) body() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		w := t.windows(cx)
		t.follow.track(cx, t, w)
		return core.View{
			StyleFunc:     func() core.Style { return t.below().Merge(core.Style{Overflow: core.Hidden}) },
			PointerEvents: core.PointerEventsNone,
			Children: []core.Node{
				t.region(regionScroll, w),
				t.edge(false),
				t.rightEdge(false),
				t.region(regionFixed, w),
				t.region(regionRight, w),
				t.region(regionLead, w),
			},
		}
	})
}

// edge is the line at the fixed columns' trailing edge.
func (t *dataTable) edge(inRow bool) core.Node {
	return core.Show{
		When: func() bool { return t.layoutRev.Get() > 0 && t.st.columns.fixed > 0 },
		Then: func(cx *core.Scope) core.Node {
			z := core.Pt(0)
			return core.View{Class: t.p.Classes.FixedEdge, StyleFunc: func() core.Style {
				g := t.sizes.Get()
				x := g.lead + g.fixed - 1
				if inRow {
					x = g.fixed - 1
				}
				return core.Style{Position: core.Absolute, Top: z, Bottom: z, Width: px(1), Left: px(x)}.Merge(t.styles().FixedEdge)
			}}
		},
	}
}

// rightEdge is the line at the leading edge of the columns fixed at the
// right.
func (t *dataTable) rightEdge(inRow bool) core.Node {
	return core.Show{
		When: func() bool { return t.layoutRev.Get() > 0 && t.st.columns.right > 0 },
		Then: func(cx *core.Scope) core.Node {
			z := core.Pt(0)
			return core.View{Class: t.p.Classes.FixedEdge, StyleFunc: func() core.Style {
				g := t.sizes.Get()
				x := g.lead + g.fixed + float32(g.x.viewport)
				if inRow {
					x = 0
				}
				return core.Style{Position: core.Absolute, Top: z, Bottom: z, Width: px(1), Left: px(x)}.Merge(t.styles().FixedEdge)
			}}
		},
	}
}

// regionBox is a region's clipped box, from its left edge.
// Its size is in points, so the rows moving inside it lay out it alone
// (layout.Boundary).
func (t *dataTable) regionBox(which tableRegion) core.Style {
	g := t.sizes.Get()
	z := core.Pt(0)
	s := core.Style{Position: core.Absolute, Top: z, Height: px(g.y.viewport), Overflow: core.Hidden}
	switch which {
	case regionLead:
		s.Left, s.Width = z, px(g.lead)
	case regionFixed:
		s.Left, s.Width = px(g.lead), px(g.fixed)
	case regionRight:
		s.Left, s.Width = px(g.lead+g.fixed+float32(g.x.viewport)), px(g.right)
	default:
		s.Left, s.Width = px(g.lead+g.fixed), px(g.x.viewport)
	}
	return s
}

// scrollOrigin is where the scrolling region's columns are placed from,
// scrolled, on whole device pixels as layout rounds frames: off them the
// cells' texts would round to another pixel as it changes, and every
// cell's frame would be sent again at each scroll frame.
func (t *dataTable) scrollOrigin(w tableWindows) float32 {
	g := t.geo()
	return float32(t.onPixel(t.scrollStart(w.colOrigin.Get()) - g.cx))
}

// rowsTop is where the rows' chunk is placed from in the body, scrolled,
// on whole device pixels, as scrollOrigin is for the columns.
func (t *dataTable) rowsTop(w tableWindows) float64 {
	g := t.geo()
	return t.onPixel(g.insetTop + float64(w.rowOrigin.Get())*float64(g.rowHeight) - g.cy)
}

// onPixel rounds points to the surface's device pixels.
func (t *dataTable) onPixel(points float64) float64 {
	ratio := float64(max(t.cx.Env().PixelRatio(), 1e-6))
	return math.Round(points*ratio) / ratio
}

// tableFollow moves the body with the scroll views in the frame they
// move, on the platform's main thread: a commit places the rows and
// columns where the table had scrolled to then, and each region's
// translation is how far the scroll views went since (shiftX, shiftY), so
// the cells move in step with the content whatever a commit costs and
// however late it lands. A commit sets the bases (baseX, baseY) with the
// places it lays out, so the two never show apart, and at rest the
// translation is what rounding the places to whole points left. The
// translation stops where the rows made and the columns shown end (madeX, madeY):
// a jump past them, a scroll bar dragged across a million rows, waits
// for the commit that brings the cells there rather than showing none.
type tableFollow struct {
	// offX and offY follow the scroll views' offsets.
	offX, offY *core.AnimatedValue
	// baseX and baseY are how far the scroll views were in the content
	// at the last commit, as its places have it.
	baseX, baseY *core.AnimatedValue
	// madeX and madeY are the content offsets the cells made cover, from
	// the first to the last at which they fill the view.
	madeX, madeY *core.Signal[[2]float64]
	// shiftX and shiftY are the regions' translations: the base less the
	// content offset the scroll views are at now.
	shiftX, shiftY *core.Memo[core.AnimatedNode]
}

func newTableFollow(cx *core.Scope, t *dataTable) tableFollow {
	f := tableFollow{offX: core.NewAnimatedValue(cx, 0), offY: core.NewAnimatedValue(cx, 0),
		baseX: core.NewAnimatedValue(cx, 0), baseY: core.NewAnimatedValue(cx, 0),
		madeX: core.NewSignal(cx, [2]float64{}), madeY: core.NewSignal(cx, [2]float64{})}
	clamp := func(in core.AnimatedNode, lo, hi float64) core.AnimatedNode {
		if hi <= lo {
			return core.Interpolate(in, core.Interpolation{Input: []float64{lo, lo + 1}, Output: []float64{lo, lo},
				Extrapolate: core.ExtrapolateClamp})
		}
		return core.Interpolate(in, core.Interpolation{Input: []float64{lo, hi}, Output: []float64{lo, hi},
			Extrapolate: core.ExtrapolateClamp})
	}
	// The scroll views always move 1:1 in content points over their
	// sliding window, clamped to the window's span and the cells made.
	content := func(off *core.AnimatedValue, a tableAxis, made [2]float64) core.AnimatedNode {
		span := math.Max(a.windowExtent()-a.viewport, 0)
		return clamp(clamp(off, 0, span), made[0], made[1])
	}
	f.shiftY = core.NewMemoFunc(cx, func() core.AnimatedNode {
		return core.Sub(f.baseY, content(f.offY, t.sizes.Get().y, f.madeY.Get()))
	}, nil)
	f.shiftX = core.NewMemoFunc(cx, func() core.AnimatedNode {
		x := t.sizes.Get().x
		if t.rtl.Get() {
			// The offset counts down from the columns' start at the right,
			// and they move left as it grows.
			span := math.Max(x.windowExtent()-x.viewport, 0)
			made := f.madeX.Get()
			lo := clampF(made[0], 0, span)
			hi := math.Max(math.Min(made[1], span), lo)
			in, out := []float64{span - hi, span - lo}, []float64{hi, lo}
			if hi == lo {
				in[1]++
			}
			return core.Sub(core.Interpolate(f.offX, core.Interpolation{Input: in, Output: out, Extrapolate: core.ExtrapolateClamp}), f.baseX)
		}
		return core.Sub(f.baseX, content(f.offX, x, f.madeX.Get()))
	}, nil)
	return f
}

// followYBounds returns the vertical scroll-offset bounds covered by the made
// row window rows = [first, end), including the top inset when row 0 is made
// and the bottom inset when the last row is made.
func (g tableGeo) followYBounds(rows [2]int, total int, originY float64) [2]float64 {
	rh := float64(g.rowHeight)
	firstY := 0.0
	if rows[0] > 0 {
		firstY = g.insetTop + float64(rows[0])*rh
	}
	blankBelow := 0.0
	if rows[1] == total {
		blankBelow = g.insetBottom
	}
	return [2]float64{firstY - originY, g.insetTop + float64(rows[1])*rh - g.y.viewport + blankBelow - originY}
}

// track sets the bases as the commit places the regions.
func (f tableFollow) track(cx *core.Scope, t *dataTable, w tableWindows) {
	cx.Effect(func() {
		g := t.geo()
		f.baseY.Set(g.insetTop + float64(w.rowOrigin.Get())*float64(g.rowHeight) - t.rowsTop(w) - t.originY.Get())
		f.baseX.Set(t.scrollStart(w.colOrigin.Get()) - float64(t.scrollOrigin(w)) - t.originX.Get())
	})
	// The cells that show their texts are those it may reach.
	cx.Effect(func() {
		g := t.sizes.Get()
		f.madeY.Set(g.followYBounds(w.rowSlots.window.Get(), t.rowCount(), t.originY.Get()))
		t.layoutRev.Get()
		ox := t.originX.Get()
		cols := w.shownCols.Get()
		f.madeX.Set([2]float64{t.scrollStart(cols[0]) - ox, t.scrollStart(cols[1]) - g.x.viewport - ox})
	})
}

func (t *dataTable) region(which tableRegion, w tableWindows) core.Node {
	return core.Show{When: func() bool { return t.regionShown(which) }, Then: func(cx *core.Scope) core.Node {
		return core.View{
			StyleFunc: func() core.Style { return t.regionBox(which) },
			Children: []core.Node{core.View{
				StyleFunc: func() core.Style {
					s := core.Style{Position: core.Absolute, Top: px(t.rowsTop(w)), Left: px(0),
						Animated: &core.AnimatedStyle{TranslateY: t.follow.shiftY.Get()}}
					if which == regionScroll {
						s.Left = px(t.scrollOrigin(w))
						s.Animated.TranslateX = t.follow.shiftX.Get()
					}
					return s
				},
				Children: []core.Node{core.Each(w.rowSlots.list, func(slot int) int { return slot },
					func(cx *core.Scope, slot func() int, _ func() int) core.Node {
						return t.bodyRow(cx, t.treeRow(cx, w.rowSlots.item(cx, core.Untracked(cx, slot))), which, w)
					})},
			}},
		}
	}}
}

// rowParts is a row's style and classes from its parts and its own
// RowStyle and RowClass.
func (t *dataTable) rowParts(cx *core.Scope, row *core.Memo[int]) (func() core.Style, func() string) {
	hovered := core.NewMemo(cx, func() bool { r := row.Get(); return r >= 0 && t.hover.Get() == r })
	selected := core.NewMemo(cx, func() bool { return t.rowSelected(row.Get()) })
	active := core.NewMemo(cx, func() bool {
		t.dataRev.Get()
		r := row.Get()
		return r >= 0 && t.st.active && t.st.activeRow == r && t.st.activeCol < 0
	})
	odd := func(r int) bool { return t.p.Stripe != nil && t.p.Stripe() && r%2 == 1 }
	style := func() core.Style {
		r := row.Get()
		ts := t.styles()
		out := ts.Row
		if odd(r) {
			out = merge(out, ts.RowOdd)
		}
		if hovered.Get() {
			out = merge(out, ts.RowHover)
		}
		if selected.Get() {
			out = merge(out, ts.RowSelected)
		}
		if active.Get() {
			out = merge(out, ts.RowActive)
		}
		if r >= 0 && t.p.RowStyle != nil {
			out = merge(out, t.p.RowStyle(r))
		}
		return out
	}
	class := func() string {
		r := row.Get()
		tc := &t.p.Classes
		out := tc.Row
		if odd(r) {
			out = parts.JoinClasses(out, tc.RowOdd)
		}
		if hovered.Get() {
			out = parts.JoinClasses(out, tc.RowHover)
		}
		if selected.Get() {
			out = parts.JoinClasses(out, tc.RowSelected)
		}
		if active.Get() {
			out = parts.JoinClasses(out, tc.RowActive)
		}
		if r >= 0 && t.p.RowClass != nil {
			out = parts.JoinClasses(out, t.p.RowClass(r))
		}
		return out
	}
	return style, class
}

// regionWidth is how wide the rows of a region are (untracked).
func (t *dataTable) regionWidth(which tableRegion, w tableWindows) core.Points {
	g := t.untrackedGeo()
	switch which {
	case regionLead:
		return core.Points(g.lead)
	case regionFixed:
		return core.Points(g.fixed)
	case regionRight:
		return core.Points(g.right)
	}
	return core.Points(w.span.GetUntracked())
}

// rowHit is the hit a press at x from the start of a row of which region names.
func (t *dataTable) rowHit(row int, which tableRegion, x core.Points, w tableWindows) tableHit {
	h := tableHit{row: row, col: -1, lead: which == regionLead}
	c := t.st.columns
	d := -1
	switch which {
	case regionFixed:
		d = c.displayAtTable(float64(x))
	case regionScroll:
		d = c.displayAtTable(c.startOf(w.colOrigin.GetUntracked()) + float64(x))
	case regionRight:
		d = c.displayAtTable(c.startOf(c.scrollEnd()) + float64(x))
	}
	if d >= 0 {
		h.col = c.def(d)
	}
	return h
}

func (t *dataTable) bodyRow(cx *core.Scope, row *core.Memo[int], which tableRegion, w tableWindows) core.Node {
	parts, classes := t.rowParts(cx, row)
	selected := core.NewMemo(cx, func() bool { return t.rowSelected(row.Get()) })
	var children []core.Node
	switch which {
	case regionLead:
		children = []core.Node{t.rowNumber(row)}
	case regionFixed:
		// Above the row's background, below its cells: a selected cell's
		// trailing border covers the fixed columns' edge.
		children = []core.Node{t.edge(true), core.Each(w.fixedCols.Get, func(def int) int { return def },
			func(cx *core.Scope, def func() int, _ func() int) core.Node {
				d := core.Untracked(cx, def)
				return t.cell(cx, row, core.NewMemo(cx, func() int { return d }), which, w)
			})}
	case regionRight:
		children = []core.Node{t.rightEdge(true), core.Each(w.rightCols.Get, func(def int) int { return def },
			func(cx *core.Scope, def func() int, _ func() int) core.Node {
				d := core.Untracked(cx, def)
				return t.cell(cx, row, core.NewMemo(cx, func() int { return d }), which, w)
			})}
	default:
		children = []core.Node{core.Each(w.colSlots.list, func(slot int) int { return slot },
			func(cx *core.Scope, slot func() int, _ func() int) core.Node {
				display := w.colSlots.item(cx, core.Untracked(cx, slot))
				def := core.NewMemo(cx, func() int {
					d := display.Get()
					t.layoutRev.Get()
					if d < 0 || d >= t.st.columns.len() {
						return -1
					}
					return t.st.columns.def(d)
				})
				return t.cell(cx, row, def, which, w)
			})}
	}
	return t.inTree(cx, row, core.View{
		ClassFunc: classes,
		StyleFunc: func() core.Style {
			r := row.Get()
			s := core.Style{Position: core.Absolute, Left: px(0), Height: px(t.rowHeight()),
				Top: px(float32(r-w.rowOrigin.Get()) * t.rowHeight())}
			if r < 0 {
				s.Display = core.DisplayNone
			}
			switch which {
			case regionLead:
				s.Width = px(t.sizes.Get().lead)
			case regionFixed:
				s.Width = px(t.sizes.Get().fixed)
			case regionRight:
				s.Width = px(t.sizes.Get().right)
			default:
				s.Width = px(w.span.Get())
			}
			return s.Merge(parts())
		},
		Role:          core.RoleRow,
		SelectionItem: func() bool { return t.selectable().rows },
		Selected:      selected.Get,
		// The table is one stop of Tab, its grid.
		NoFocus: true,
		// The views of the cells take presses from assistive technology
		// and tests; a pointer reaches the hit layer.
		OnPress: func(e core.PressEvent) {
			if r := row.GetUntracked(); r >= 0 {
				t.press(t.rowHit(r, which, t.inward(e.Position.X, t.regionWidth(which, w)), w), e.Clicks, e.Modifiers)
			}
		},
		// A row's cells ask for their own menus.
		OnContextMenu: func(e core.ContextMenuEvent) {
			if r := row.GetUntracked(); r >= 0 {
				t.contextMenu(tableHit{row: r, col: -1, lead: which == regionLead}, e.PagePosition)
			}
		},
		Children: children,
	})
}

// rowNumber is a row's number, in the row numbers' column.
func (t *dataTable) rowNumber(row *core.Memo[int]) core.Node {
	return core.View{
		Class:     t.p.Classes.RowHeader,
		Style:     fill0().Merge(core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}),
		StyleFunc: func() core.Style { return t.styles().RowHeader },
		Children: []core.Node{core.Text{MaxLines: 1, ContentFunc: func() string {
			if r := row.Get(); r >= 0 {
				return strconv.Itoa(r + 1)
			}
			return ""
		}}},
	}
}

// column is def's definition, the zero column for none.
func (t *dataTable) column(def int) Column {
	if def < 0 || def >= len(t.st.defs) {
		return Column{}
	}
	return t.st.defs[def]
}

func justify(a Align) core.Justify {
	switch a {
	case AlignCenterColumn:
		return core.JustifyCenter
	case AlignEndColumn:
		return core.JustifyEnd
	}
	return core.JustifyStart
}

// cell is a cell of row and column def. It reads its text while its
// column is among those shown, and keeps the last one, hidden, outside
// them: a horizontal window shift gives texts to the columns near the
// view.
func (t *dataTable) cell(cx *core.Scope, row, def *core.Memo[int], which tableRegion, w tableWindows) core.Node {
	colShown := core.NewMemo(cx, func() bool {
		if which != regionScroll {
			return true
		}
		d := def.Get()
		t.layoutRev.Get()
		c, b := t.st.columns, w.shownCols.Get()
		return c.hasDef(d) && c.displayOf(d) >= b[0] && c.displayOf(d) < b[1]
	})
	type flags struct{ selected, columnSelected, active bool }
	marks := core.NewMemo(cx, func() flags {
		t.dataRev.Get()
		r, d := row.Get(), def.Get()
		if r < 0 || d < 0 {
			return flags{}
		}
		sel := t.st.sel
		return flags{selected: t.rowSelected(r) || t.cellMarked(sel, r, d),
			columnSelected: sel == tableSel{kind: selColumn, col: d},
			active:         t.st.active && t.st.activeRow == r && t.st.activeCol == d}
	})
	// The text and its sign are memos: a tick that changes some texts
	// restyles only the cells whose sign changed.
	var last string
	text := core.NewMemo(cx, func() string {
		r, d := row.Get(), def.Get()
		if r >= 0 && d >= 0 && colShown.Get() {
			if t.p.Data != nil {
				t.defsRev.Get() // Data's cells are read by their columns' keys.
			}
			last = t.cellText(r, d)
		}
		return last
	}).Get
	sign := core.NewMemo(cx, func() int {
		t.layoutRev.Get()
		if d := def.Get(); d < 0 || d >= len(t.st.toned) || !t.st.toned[d] {
			return 0
		}
		return cellSign(text())
	})
	// The text fills the cell and aligns in it, so its box stays as a
	// new text takes it: a window shift sends the cells' texts, not their
	// frames too, as when the text's own width placed it.
	var content core.Node = core.Text{ContentFunc: text, MaxLines: 1, StyleFunc: func() core.Style {
		t.layoutRev.Get()
		align := core.TextAlignStart
		switch t.column(def.Get()).Align {
		case AlignCenterColumn:
			align = core.TextAlignCenter
		case AlignEndColumn:
			align = core.TextAlignEnd
		}
		return core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: px(0), MinWidth: px(0), TextAlign: align}
	}}
	tooltip := func() string { return "" }
	if t.p.CellTooltip != nil {
		tooltip = core.NewMemo(cx, func() string {
			r, d := row.Get(), def.Get()
			t.dataRev.Get()
			if r < 0 || d < 0 {
				return ""
			}
			return t.p.CellTooltip(r, d)
		}).Get
	}
	if t.p.RenderCell != nil {
		if t.p.RowTree != nil {
			treeCellKey.Provide(cx, &treeCell{t: t, row: row, def: def})
		}
		content = core.View{Style: core.Style{FlexGrow: 1, MinWidth: px(0)}, Children: []core.Node{t.p.RenderCell(cx, func() Cell {
			r, d := row.Get(), def.Get()
			t.dataRev.Get()
			sel := t.st.sel
			return Cell{Row: r, Column: d, Key: t.column(d).Key, Text: text(), Tooltip: tooltip(),
				Selected: t.rowSelected(r) || t.cellMarked(sel, r, d)}
		})}}
	}
	var tip core.Node
	var describe func() string
	if t.p.CellTooltip != nil {
		describe = tooltip
		tip = cellTooltip{t: t, text: tooltip, open: func() bool {
			return t.tip.Get() == tableHit{row: row.Get(), col: def.Get()} && tooltip() != ""
		}}
	}
	return core.View{
		Tooltip:                      tip,
		AccessibilityDescriptionFunc: describe,
		OnContextMenu: func(e core.ContextMenuEvent) {
			if r, d := row.GetUntracked(), def.GetUntracked(); r >= 0 && d >= 0 {
				t.contextMenu(tableHit{row: r, col: d}, e.PagePosition)
			}
		},
		Role:          core.RoleCell,
		SelectionItem: func() bool { return t.selectable().cells },
		Selected:      func() bool { f := marks.Get(); return f.selected || f.columnSelected },
		ClassFunc: func() string {
			t.layoutRev.Get()
			col := t.column(def.Get())
			f := marks.Get()
			tc := &t.p.Classes
			out := tc.Cell
			if f.columnSelected {
				out = parts.JoinClasses(out, tc.CellColumnSelected)
			}
			if f.selected {
				out = parts.JoinClasses(out, tc.CellSelected)
			}
			if f.active {
				out = parts.JoinClasses(out, tc.CellActive)
			}
			out = parts.JoinClasses(out, col.CellClass)
			switch sign.Get() {
			case 1:
				out = parts.JoinClasses(out, col.PositiveClass)
			case -1:
				out = parts.JoinClasses(out, col.NegativeClass)
			}
			return out
		},
		StyleFunc: func() core.Style {
			t.layoutRev.Get()
			d := def.Get()
			c := t.st.columns
			z := core.Pt(0)
			st := core.Style{Position: core.Absolute, Top: z, Bottom: z, Direction: core.Row, AlignItems: core.AlignCenter,
				Overflow: core.Hidden}
			if d < 0 || !c.hasDef(d) {
				st.Display = core.DisplayNone
				return st
			}
			if !colShown.Get() {
				st.Visibility = core.VisibilityHidden
			}
			origin := t.regionOrigin(which, w)
			col := t.column(d)
			st.Left, st.Width = px(c.start(c.displayOf(d))-origin), px(c.width(d))
			st.JustifyContent = justify(col.Align)
			f := marks.Get()
			ts := t.styles()
			st = mergeNonZero(st, ts.Cell)
			if f.columnSelected {
				st = mergeNonZero(st, ts.CellColumnSelected)
			}
			if f.selected {
				st = mergeNonZero(st, ts.CellSelected)
			}
			if f.active {
				st = mergeNonZero(st, ts.CellActive)
			}
			st = mergeColumn(st, col.CellStyle)
			switch sign.Get() {
			case 1:
				st = mergeColumn(st, col.PositiveStyle)
			case -1:
				st = mergeColumn(st, col.NegativeStyle)
			}
			return st
		},
		Children: []core.Node{content},
	}
}

// groupCell is a label over the columns from to to, placed by display
// index.
type groupCell struct {
	level    int
	label    string
	from, to int
}

// groupCells are the groups of every level the region shows: in the fixed
// region those starting among the fixed columns, in the scrolling one
// those overlapping the made columns.
func (t *dataTable) groupCells(scroll bool, window []int, origin int) []groupCell {
	if t.p.Groups == nil {
		return nil
	}
	c := t.st.columns
	fixed, n := c.fixed, c.len()
	first, last := -1, -1
	for _, def := range window {
		if !c.hasDef(def) {
			continue
		}
		d := c.displayOf(def)
		if first < 0 {
			first = d
		}
		last = max(last, d)
	}
	var out []groupCell
	for level, groups := range t.p.Groups() {
		at := 0
		for _, g := range groups {
			from, to := at, min(at+max(g.Span, 1), n)
			at = to
			if from >= n {
				break
			}
			keep := from < fixed
			if scroll {
				low := origin
				if first >= 0 {
					low = min(first, origin)
				}
				keep = to > max(fixed, low) && last >= 0 && from <= last
			}
			if keep {
				label := g.Label
				if g.LabelFunc != nil {
					label = g.LabelFunc()
				}
				out = append(out, groupCell{level, label, from, to})
			}
		}
	}
	return out
}

func (t *dataTable) header() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		w := t.windows(cx)
		w.sortStop = t.sortStop(cx, w)
		z := core.Pt(0)
		return core.View{
			Class:        t.p.Classes.Header,
			ScrollTarget: func() *core.Ref { return t.hscroll },
			StyleFunc: func() core.Style {
				return merge(core.Style{Position: core.Absolute, Top: z, Left: z, Right: z, Height: px(t.sizes.Get().header),
					Overflow: core.Hidden}, t.styles().Header)
			},
			Children: []core.Node{
				t.headerRegion(regionScroll, w),
				t.headerRegion(regionFixed, w),
				t.headerRegion(regionRight, w),
				core.Show{When: t.rowHeaderShown, Then: func(cx *core.Scope) core.Node {
					return core.View{Class: t.p.Classes.RowHeaderCorner, StyleFunc: func() core.Style {
						return merge(core.Style{Position: core.Absolute, Top: z, Bottom: z, Left: z, Width: px(t.sizes.Get().lead)},
							t.styles().RowHeaderCorner)
					}}
				}},
				t.moveLine(),
			},
		}
	})
}

func (t *dataTable) headerRowHeightNow() float32 {
	return t.sizes.Get().header / float32(t.headerLevels())
}

func (t *dataTable) headerRegion(which tableRegion, w tableWindows) core.Node {
	return core.Show{When: func() bool { return t.regionShown(which) }, Then: func(cx *core.Scope) core.Node {
		groups := core.NewMemoFunc(cx, func() []groupCell {
			t.layoutRev.Get()
			if which == regionRight {
				return nil
			}
			return t.groupCells(which == regionScroll, w.scrollCols.Get(), w.colOrigin.Get())
		}, slices.Equal)
		list := w.regionCols(which)
		var last []titleColumn
		titles := core.NewMemoFunc(cx, func() []titleColumn {
			if defs := list.Get(); w.colsRev.Get() == t.defsRev.Get() {
				last = t.titleColumns(defs)
			} else {
				last = t.keptTitles(last)
			}
			return last
		}, slices.Equal)
		z := core.Pt(0)
		return core.View{
			StyleFunc: func() core.Style {
				g := t.sizes.Get()
				s := core.Style{Position: core.Absolute, Top: z, Bottom: z, Overflow: core.Hidden, Left: px(g.lead)}
				switch which {
				case regionScroll:
					s.Left, s.Width = px(g.lead+g.fixed), px(g.x.viewport)
				case regionRight:
					s.Left, s.Width = px(g.lead+g.fixed+float32(g.x.viewport)), px(g.right)
				default:
					s.Width = px(g.fixed)
				}
				return s
			},
			Children: []core.Node{core.View{
				StyleFunc: func() core.Style {
					s := core.Style{Position: core.Absolute, Top: z, Bottom: z, Left: z}
					switch which {
					case regionFixed:
						s.Width = px(t.sizes.Get().fixed)
					case regionRight:
						s.Width = px(t.sizes.Get().right)
					case regionScroll:
						s.Width = px(w.span.Get())
						s.Left = px(t.scrollOrigin(w))
						s.Animated = &core.AnimatedStyle{TranslateX: t.follow.shiftX.Get()}
					}
					return s
				},
				Children: []core.Node{
					core.Each(groups.Get, func(g groupCell) [2]int { return [2]int{g.level, g.from} },
						func(_ *core.Scope, g func() groupCell, _ func() int) core.Node {
							return t.groupCell(g, which, w)
						}),
					core.Each(titles.Get, titleColumn.id,
						func(cx *core.Scope, col func() titleColumn, _ func() int) core.Node {
							return t.titleCell(cx, core.NewMemo(cx, func() int { return col().def }), which, w)
						}),
				},
			}},
		}
	}}
}

// keptTitles are the titles of was whose columns there are still, at their defs now.
func (t *dataTable) keptTitles(was []titleColumn) []titleColumn {
	var out []titleColumn
	for _, c := range was {
		if c.key != "" {
			c.def = t.defOf(c.key)
		}
		if t.st.columns.hasDef(c.def) {
			out = append(out, c)
		}
	}
	return out
}

func (t *dataTable) groupCell(cell func() groupCell, which tableRegion, w tableWindows) core.Node {
	return core.View{
		Class: t.p.Classes.GroupCell,
		StyleFunc: func() core.Style {
			g := cell()
			t.layoutRev.Get()
			levels := t.headerLevels()
			h := t.headerRowHeightNow()
			c := t.st.columns
			origin := 0.0
			if which == regionScroll {
				origin = c.startOf(w.colOrigin.Get())
			}
			// The lowest level first: it is the one above the titles.
			top := h * float32(levels-2-min(g.level, levels-2))
			return merge(core.Style{Position: core.Absolute, Top: px(top), Height: px(h),
				Left: px(c.startOf(g.from) - origin), Width: px(c.startOf(g.to) - c.startOf(g.from)),
				Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				Overflow: core.Hidden}, t.styles().GroupCell)
		},
		Children: []core.Node{core.Text{ContentFunc: func() string { return cell().label }, MaxLines: 1}},
	}
}

// titleColumn is a column whose title the header shows, with its def now.
type titleColumn struct {
	key string
	def int
}

// id keeps a title to its column as the app's columns change: by the column's key, or by its def without one.
func (c titleColumn) id() titleColumn {
	if c.key != "" {
		c.def = -1
	}
	return c
}

// titleColumns are the columns there are of defs (tracked).
func (t *dataTable) titleColumns(defs []int) []titleColumn {
	t.defsRev.Get()
	out := make([]titleColumn, 0, len(defs))
	for _, def := range defs {
		if t.st.columns.hasDef(def) {
			out = append(out, titleColumn{key: t.st.defs[def].Key, def: def})
		}
	}
	return out
}

// titleCell is the title of the column whose def is col, which moves as the app's columns change around it.
func (t *dataTable) titleCell(cx *core.Scope, col *core.Memo[int], which tableRegion, w tableWindows) core.Node {
	column := func() Column { t.defsRev.Get(); return t.column(col.Get()) }
	sortable := core.NewMemo(cx, func() bool { return column().Sortable })
	resizable := core.NewMemo(cx, func() bool { t.defsRev.Get(); return t.resizable(col.Get()) })
	sorted := core.NewMemo(cx, func() Sort {
		if t.p.Sort == nil {
			return Sort{}
		}
		if sort, key := t.p.Sort(), column().Key; sort.Key == key && key != "" {
			return sort
		}
		return Sort{}
	})
	selected := core.NewMemo(cx, func() bool { return t.selection() == tableSel{kind: selColumn, col: col.Get()} })
	dragging := core.NewMemo(cx, func() bool {
		d := t.drag.Get()
		if !d.moving {
			return false
		}
		t.layoutRev.Get()
		c, def := t.st.columns, col.Get()
		return c.hasDef(def) && c.displayOf(def) == d.from
	})
	moved := false
	responder := &core.Responder{
		Keep: true,
		Claims: []core.TouchClaim{{OnMove: true, Ask: func(e core.ResponderEvent) bool {
			def := col.GetUntracked()
			if !t.st.columns.hasDef(def) {
				return false
			}
			dx, dy := math.Abs(float64(e.Gesture.Delta.X)), math.Abs(float64(e.Gesture.Delta.Y))
			// A drag from the resize handle's band resizes.
			start := float32(t.inward(e.Position.X-e.Gesture.Delta.X, core.Points(t.st.columns.width(def))))
			if t.resizing == def || t.resizable(def) && start > t.st.columns.width(def)-float32(parts.HandleBand) {
				return false
			}
			slop := float64(moveSlop)
			if e.Pointer == core.PointerTouch {
				slop = touchMoveSlop
			}
			return dx > slop && dx > dy && t.movable(def)
		}}},
		OnGrant: func(core.ResponderEvent) {
			moved = true
			if def := col.GetUntracked(); t.st.columns.hasDef(def) {
				t.moveStart(t.st.columns.displayOf(def))
			}
		},
		OnMove: func(e core.ResponderEvent) {
			def := col.GetUntracked()
			if !t.st.columns.hasDef(def) {
				return
			}
			g := t.untrackedGeo()
			at := t.viewX(t.st.columns.displayOf(def), g)
			t.moveTo(at+float32(t.inward(e.Position.X, core.Points(t.st.columns.width(def)))), float32(e.Gesture.Delta.X))
		},
		OnRelease:   func(core.ResponderEvent) { t.moveEnd(true) },
		OnTerminate: func(core.ResponderEvent) { t.moveEnd(false) },
	}
	var label core.Node
	if t.p.RenderHeaderCell != nil {
		label = core.View{Style: core.Style{FlexGrow: 1, MinWidth: px(0)}, Children: []core.Node{t.p.RenderHeaderCell(cx, func() HeaderCell {
			sort, c := sorted.Get(), column()
			return HeaderCell{Column: col.Get(), Key: c.Key, Title: c.title(), Sorted: sort.Key != "",
				Descending: sort.Descending, Selected: selected.Get()}
		})}}
	} else {
		// The title takes the room the sort button leaves, aligned as the
		// column's cells, and passes hits through to the header cell or
		// the resize handle's touch slop.
		label = core.Text{ContentFunc: func() string { return column().title() }, MaxLines: 1, PointerEvents: core.PointerEventsNone,
			StyleFunc: func() core.Style {
				align := core.TextAlignStart
				switch column().Align {
				case AlignCenterColumn:
					align = core.TextAlignCenter
				case AlignEndColumn:
					align = core.TextAlignEnd
				}
				return core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: px(0), TextAlign: align}
			}}
	}
	content := []core.Node{label, core.Show{When: sortable.Get, Then: func(*core.Scope) core.Node { return t.sortButton(col, sorted) }}}
	// Above the resize handle (ZIndex 1) so the sort button and any custom
	// header controls take taps even where the handle's touch slop reaches
	// left, while keeping clear of the handle's own band and passing empty
	// space through to the handle and the header cell.
	children := []core.Node{core.View{
		Class:         t.p.Classes.HeaderContent,
		PointerEvents: core.PointerEventsBoxNone,
		Style:         core.Style{FlexGrow: 1, Direction: core.Row, AlignItems: core.AlignCenter, MinWidth: px(0), ZIndex: 2},
		StyleFunc: func() core.Style {
			s := t.styles().HeaderContent
			if resizable.Get() {
				// The cell's own padding already keeps the title off the
				// handle's band; only the rest of the band needs a margin.
				rtl := t.rtl.Get()
				pad := t.titleCellTrailingPadding(column(), sorted.Get().Key != "", selected.Get(), dragging.Get(), rtl)
				if need := parts.HandleBand - pad; need > 0 {
					if rtl && s.PhysicalEdges.Margin&(core.SideLeft|core.SideRight) != 0 {
						s.PhysicalEdges.Margin |= core.SideLeft
						s.Margin.Left = max(s.Margin.Left, need)
					} else if s.Margin.Right < need {
						s.Margin.Right = need
					}
				}
			}
			return s
		},
		Children: content,
	}}
	children = append(children, core.Show{When: resizable.Get, Then: func(cx *core.Scope) core.Node {
		return base.ResizeHandle{
			Axis: base.Horizontal, Edge: base.HandleTrailing, TestID: "resize:" + core.Untracked(cx, column).Key,
			LabelFunc:   func() string { return locales.ResizeColumn(t.cx, column().title()) },
			OnDragStart: func() { t.resizeStart(col.GetUntracked()) },
			OnDragMove:  t.resizeMove,
			OnDragEnd:   t.resizeEnd,
			Class:       t.p.Classes.ResizeHandle,
			Style:       core.Style{Width: px(1)},
			StyleFunc:   func() core.Style { return t.styles().ResizeHandle },
		}
	}})
	// An element of iOS hides what is inside it from VoiceOver, so the cell has the actions of its controls too.
	actions := func() (list []core.AccessibilityAction) {
		if sortable.Get() {
			list = append(list, core.AccessibilityAction{Name: "sort", Label: locales.SortBy(t.cx, column().title())})
		}
		if resizable.Get() {
			list = append(list, core.AccessibilityAction{Name: core.ActionIncrement}, core.AccessibilityAction{Name: core.ActionDecrement})
		}
		return list
	}
	act := func(name string) {
		def := col.GetUntracked()
		by := parts.HandleStep
		switch name {
		case "sort":
			t.sortNext(def)
			return
		case core.ActionDecrement:
			by = -by
		case core.ActionIncrement:
		default:
			return
		}
		if t.resizable(def) {
			t.resizeStart(def)
			t.resizeMove(by)
			t.resizeEnd(by)
		}
	}
	return t.sortTitle(cx, col, w.sortStop, core.View{
		Role:                     core.RoleColumnHeader,
		Selected:                 selected.Get,
		NoFocus:                  true,
		AccessibilityActionsFunc: actions, OnAccessibilityAction: act,
		ClassFunc: func() string {
			tc := &t.p.Classes
			out := tc.HeaderCell
			if sorted.Get().Key != "" {
				out = parts.JoinClasses(out, tc.HeaderCellSorted)
			}
			if selected.Get() {
				out = parts.JoinClasses(out, tc.HeaderCellSelected)
			}
			if dragging.Get() {
				out = parts.JoinClasses(out, tc.HeaderCellDragging)
			}
			return parts.JoinClasses(out, column().HeaderClass)
		},
		StyleFunc: func() core.Style {
			t.layoutRev.Get()
			c, def := t.st.columns, col.Get()
			if !c.hasDef(def) {
				return core.Style{Display: core.DisplayNone}
			}
			levels := t.headerLevels()
			h := t.headerRowHeightNow()
			origin := t.regionOrigin(which, w)
			st := core.Style{Position: core.Absolute, Top: px(h * float32(levels-1)), Height: px(h),
				Left: px(c.start(c.displayOf(def)) - origin), Width: px(c.width(def)), Direction: core.Row,
				AlignItems: core.AlignCenter, Overflow: core.Hidden, JustifyContent: justify(t.column(def).Align)}
			ts := t.styles()
			st = merge(st, ts.HeaderCell)
			if sorted.Get().Key != "" {
				st = merge(st, ts.HeaderCellSorted)
			}
			if selected.Get() {
				st = merge(st, ts.HeaderCellSelected)
			}
			if dragging.Get() {
				st = merge(st, ts.HeaderCellDragging)
			}
			return mergeColumn(st, t.column(def).HeaderStyle)
		},
		OnPress: func(e core.PressEvent) {
			// A drag that moved the column is not a press.
			if moved {
				moved = false
				return
			}
			t.headerPress(col.GetUntracked(), e.Clicks)
		},
		OnContextMenu: func(e core.ContextMenuEvent) {
			t.contextMenu(tableHit{row: -1, col: col.GetUntracked()}, e.PagePosition)
		},
		Responder: responder,
		Children:  children,
	})
}

// titleCellTrailingPadding is the trailing padding the column's title cell
// gets from the HeaderCell part styles and the title's state, as the resize
// handle and the title's margin measure it.
func (t *dataTable) titleCellTrailingPadding(col Column, sorted, selected, dragging, rtl bool) core.Points {
	ts := t.styles()
	st := ts.HeaderCell
	if sorted {
		st = st.Merge(ts.HeaderCellSorted)
	}
	if selected {
		st = st.Merge(ts.HeaderCellSelected)
	}
	if dragging {
		st = st.Merge(ts.HeaderCellDragging)
	}
	st = mergeColumn(st, col.HeaderStyle)
	if rtl {
		if st.PhysicalEdges.Padding&core.SideLeft != 0 {
			return st.Padding.Left
		}
		if st.PhysicalEdges.Padding&core.SideRight != 0 {
			return 0
		}
	}
	return st.Padding.Right
}

// sortButton is the button at the end of a sortable title, which asks for
// the next sort; the app styles it and its two chevrons.
func (t *dataTable) sortButton(def *core.Memo[int], sorted *core.Memo[Sort]) core.Node {
	const k = float32(12.0 / 24.0)
	chevron := func(pts [6]float32, descending bool, class string, style func() core.Style) core.Node {
		return core.View{
			Class: class, Style: fill0(), StyleFunc: style,
			Selected: func() bool {
				sort := sorted.Get()
				return sort.Key != "" && sort.Descending == descending
			},
			PointerEvents:             core.PointerEventsNone,
			ImportantForAccessibility: core.ImportantNoHideDescendants,
			Children: []core.Node{core.Canvas{Style: fill0(), Draw: func(d *core.Drawing, _ core.Size) {
				d.StrokeFromView(core.PaintCurrentColor).SetLineWidth(2*k).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).
					BeginPath().MoveTo(pts[0]*k, pts[1]*k).LineTo(pts[2]*k, pts[3]*k).LineTo(pts[4]*k, pts[5]*k).Stroke()
			}}},
		}
	}
	return core.View{
		Role: core.RoleButton, LabelFunc: func() string { t.defsRev.Get(); return locales.SortBy(t.cx, t.title(def.Get())) }, TestID: "sort:" + t.column(def.GetUntracked()).Key, NoFocus: true,
		Style: core.Style{FlexShrink: core.NoShrink, Width: px(sortWidth), Height: px(sortWidth), AlignItems: core.AlignCenter,
			JustifyContent: core.JustifyCenter},
		Class:     t.p.Classes.SortIndicator,
		StyleFunc: func() core.Style { return t.styles().SortIndicator },
		OnPress:   func(core.PressEvent) { t.sortNext(def.GetUntracked()) },
		Children: []core.Node{core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{Width: px(12), Height: px(12)}, Children: []core.Node{
			chevron([6]float32{7, 9, 12, 4, 17, 9}, false, t.p.Classes.SortAscending,
				func() core.Style { return t.styles().SortAscending }),
			chevron([6]float32{7, 15, 12, 20, 17, 15}, true, t.p.Classes.SortDescending,
				func() core.Style { return t.styles().SortDescending }),
		}}},
	}
}

// moveLine is the line where a dragged column will drop.
func (t *dataTable) moveLine() core.Node {
	return core.Show{When: func() bool { return t.drag.Get().moving }, Then: func(cx *core.Scope) core.Node {
		z := core.Pt(0)
		return core.View{Class: t.p.Classes.MoveIndicator, StyleFunc: func() core.Style {
			d := t.drag.Get()
			t.layoutRev.Get()
			g := t.geo()
			c := t.st.columns
			// At the target's trailing edge when moving right.
			display := d.to
			if d.to > d.from {
				display++
			}
			x := t.viewX(display, g)
			if display > c.fixed && display <= c.scrollEnd() {
				x = max(x, g.lead+g.fixed)
			}
			return merge(core.Style{Position: core.Absolute, Top: z, Bottom: z, Width: px(dropLine), Left: px(x - dropLine/2)},
				t.styles().MoveIndicator)
		}}
	}}
}

// overlays are Empty while there are no rows and LoadingView while
// loading, over the rows.
func (t *dataTable) overlays() core.Node {
	loading := func() bool { return t.p.Loading != nil && t.p.Loading() }
	var children []core.Node
	if t.p.Empty != nil {
		children = append(children, core.Show{When: func() bool { return t.rowCount() == 0 && !loading() },
			Then: func(cx *core.Scope) core.Node {
				return core.View{Class: t.p.Classes.Empty,
					Style:     merge(fill0(), core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}),
					StyleFunc: func() core.Style { return t.styles().Empty }, Children: []core.Node{t.p.Empty}}
			}})
	}
	if t.p.LoadingView != nil {
		children = append(children, core.Show{When: loading, Then: func(cx *core.Scope) core.Node {
			return core.View{Style: fill0(), Children: []core.Node{t.p.LoadingView}}
		}})
	}
	return core.View{StyleFunc: t.below, PointerEvents: core.PointerEventsBoxNone, Children: children}
}
