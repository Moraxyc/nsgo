package terminal

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

// scrollLayer is the layer of a view's rows, which moves by what the scroll
// view's offset is past the viewport's first row. Scrolling within a row moves
// it alone, in whole device pixels, and draws nothing; the canvas is drawn
// again as another row comes first. The emulator's viewport ends with its last
// row, so the row partly shown below it is read apart and has a canvas of its
// own under the screen's.
type scrollLayer struct {
	// past is how far the rows are moved up, in points: below 0 or, at the
	// end, above it while the scroll view stretches past an edge. clipped
	// says that the grid's edges clip the rows, as there are more of them or
	// they are not on a row.
	past    *core.Signal[core.Points]
	clipped *core.Signal[bool]
	// room is what the view leaves above and below the grid.
	room *core.Signal[[2]core.Points]
	// back is the color behind the grid, edges changes with the colors around
	// it.
	back  *core.Signal[core.Color]
	edges *core.Signal[int]

	// top is the viewport's row the rows were drawn at, end the last one the
	// scrollback has, total the rows it had with the screen as they were drawn,
	// and alt that the alternate screen shows.
	top, end, total int
	alt             bool
	// outputEnd is Viewport.EndRow, read when outputRead at outputGen.
	outputEnd  int
	outputGen  uint64
	outputRead bool
	// align asks the next frame to rest the scroll view on the viewport's row,
	// as scrolling by whole lines does.
	align bool

	// hasNext reports a row past the viewport: next is that row to draw, read
	// into nextCells; nextSel its selected columns when its y is the row's, and
	// nextCursorX the cursor's column in it, -1 without.
	hasNext     bool
	next        cachedRow
	nextCells   vt.GridRow
	nextSel     selSpan
	nextCursorX int
	// nextBox is its canvas's top and height, on device pixels, and nextRev
	// draws it again.
	nextBox *core.Signal[[2]core.Points]
	nextRev *core.Signal[int]
}

func newScrollLayer(cx *core.Scope) scrollLayer {
	return scrollLayer{
		past: core.NewSignal(cx, core.Points(0)), clipped: core.NewSignal(cx, false),
		room: core.NewSignal(cx, [2]core.Points{}), back: core.NewSignal(cx, core.Color(0)), edges: core.NewSignal(cx, 0),
		nextBox: core.NewSignal(cx, [2]core.Points{}), nextRev: core.NewSignal(cx, 0), nextCursorX: -1,
	}
}

// scrollRow returns the row the scroll view's offset is at and how far past it
// the offset is, in points on whole device pixels. An offset past an edge is at
// the edge's row.
func (v *view) scrollRow() (row int, past float64) {
	if v.layer.alt {
		return 0, 0
	}
	ch, ratio := float64(v.cellH), max(float64(v.ratio), 1)
	row = min(max(int(math.Floor(v.scrollY/ch)), 0), v.layer.end)
	past = math.Round((v.scrollY-float64(row)*ch)*ratio) / ratio
	if row < v.layer.end && past > ch-0.5/ratio {
		return row + 1, 0
	}
	return row, past
}

// setScrollEnd takes the last row the scroll view can be at, and reports
// whether its offset is past one that moved up.
func (v *view) setScrollEnd(end int) bool {
	shrunk := end < v.layer.end
	v.layer.end = end
	return shrunk && v.scrollY > float64(end)*float64(v.cellH)
}

// scrollByLocked moves the viewport by whole lines, from the row nearest to
// where it rests between two; t.mu is held.
func (v *view) scrollByLocked(lines int) {
	if lines == 0 {
		return
	}
	if _, past := v.scrollRow(); past > float64(v.cellH)/2 {
		lines++
	}
	v.t.term.ScrollBy(lines)
	v.layer.align = true
}

// viewRows is how many rows of the terminal the view may show.
func (v *view) viewRows() int {
	if v.layer.hasNext {
		return v.rows + 1
	}
	return v.rows
}

// cachedRow returns row y of those drawn, the one past the viewport's included.
func (v *view) cachedRow(y int) *cachedRow {
	if y < len(v.rowCache) {
		return &v.rowCache[y]
	}
	if v.layer.hasNext {
		return &v.layer.next
	}
	return &cachedRow{}
}

// moveLayer moves the rows to the scroll view's offset, once those drawn are
// the viewport's.
func (v *view) moveLayer() {
	if row, past := v.scrollRow(); row == v.layer.top {
		v.setPast(core.Points(past))
	}
}

func (v *view) setPast(past core.Points) {
	v.layer.past.Set(past)
	v.layer.clipped.Set(past != 0 || v.layer.hasNext)
	v.syncViewport()
}

// hoverScrolled finds the link under a still pointer after the rows moved.
func (v *view) hoverScrolled() {
	if !v.hovered {
		return
	}
	col, row, _, _ := v.cellAt(core.Point{X: v.hoverAt.X, Y: v.hoverAt.Y + core.Points(v.scrollY)})
	if v.hover == [2]int{col, row} {
		return
	}
	v.t.mu.Lock()
	draw := v.t.term != nil && v.findLink()
	v.t.mu.Unlock()
	if draw {
		v.t.redraw()
	}
}

// readNext reads the row past the viewport of a frame's snapshot; t.mu is held.
func (v *view) readNext(sb vt.Scrollbar, alt bool) {
	l, term := &v.layer, v.t.term
	cols, rows := term.Size()
	l.top, l.total, l.alt = int(sb.Offset), int(sb.Total), alt
	l.nextSel, l.nextCursorX = selSpan{}, -1
	l.hasNext = !alt && l.top+rows < int(sb.Total) && term.ReadRow(rows, &l.nextCells)
	if !l.hasNext {
		return
	}
	if x, y := term.Cursor(); term.ScrollbackRows()+y == l.top+rows {
		l.nextCursorX = x
	}
	sel, ok := term.Selection()
	if spans, _ := viewportSelectionSpans(term, sel, ok, cols, rows+1, v.selSpanScratch); len(spans) > 0 {
		l.nextSel = spans[len(spans)-1]
		v.selSpanScratch = spans
	}
}

// nextCursor returns a frame's cursor, in the row past the viewport when it is
// there.
func (v *view) nextCursor(cur vt.Cursor) vt.Cursor {
	l := &v.layer
	if cur.InView || !l.hasNext || l.nextCursorX < 0 {
		return cur
	}
	cells := l.nextCells.RowCells()
	_, rows := v.t.rs.Size()
	cur.InView, cur.X, cur.Y = true, l.nextCursorX, rows
	cur.WideTail = cur.X < len(cells) && cells[cur.X].Wide == vt.SpacerTail
	return cur
}

// nextMatches adds the search matches of the row past the viewport, which the
// library finds only in a viewport that has it; t.mu is held.
func (t *Terminal) nextMatches(spans []matchSpan, cols, rows int) []matchSpan {
	if !t.find.active {
		return spans
	}
	t.withNextRow(func() {
		moved, _ := t.viewportMatches(nil, nil, cols, rows)
		for _, m := range moved {
			if m.y == rows-1 {
				m.y = rows
				spans = append(spans, m)
			}
		}
	})
	return spans
}

// nextPlacements adds the image placements that begin in the row past the
// viewport; t.mu is held.
func (t *Terminal) nextPlacements(placements []vt.Placement) []vt.Placement {
	_, rows := t.term.Size()
	t.withNextRow(func() {
		t.term.Placements(func(p vt.Placement) {
			if !p.Virtual && p.Visible && p.Row == rows-1 {
				p.Row = rows
				placements = append(placements, p)
			}
		})
	})
	return placements
}

// withNextRow runs fn with the viewport a row further down, and brings it back.
func (t *Terminal) withNextRow(fn func()) {
	top := int(t.term.Scrollbar().Offset)
	t.term.ScrollBy(1)
	fn()
	t.term.ScrollToRow(top)
}

// placeLayer lays out the layer for the frame drawn, in the same commit.
func (v *view) placeLayer(size core.Size, updated, edges bool) {
	l := &v.layer
	if !v.p.Transparent {
		l.back.Set(color(v.lastColors.Background))
	}
	bottom := v.padY + float32(len(v.rowCache))*v.cellH
	l.room.Set([2]core.Points{core.Points(v.padY), max(size.Height-core.Points(bottom), 0)})
	var box [2]core.Points
	if l.hasNext {
		top := math.Floor(float64(bottom*v.ratio)) / float64(v.ratio)
		end := math.Ceil(float64((bottom+v.cellH)*v.ratio)) / float64(v.ratio)
		box = [2]core.Points{core.Points(top), core.Points(end - top)}
	}
	l.nextBox.Set(box)
	v.redrawNext()
	if edges {
		l.edges.Update(func(n int) int { return n + 1 })
	}
	if row, _ := v.scrollRow(); updated && row != l.top {
		// The scroll view follows after this commit.
		v.setPast(0)
		return
	}
	v.moveLayer()
}

// redrawNext draws the row past the viewport again.
func (v *view) redrawNext() {
	if v.layer.hasNext {
		v.layer.nextRev.Set(v.layer.nextRev.GetUntracked() + 1)
	}
}

// backStyle colors what is behind the rows, which shows around the grid while
// it clips them.
func (v *view) backStyle() core.Style { return core.Style{Background: v.layer.back.Get()} }

// edgesView draws the cells' colors in the room above and below the grid
// (View.PaddingColor), over the rows' own canvas, which fills it on the live
// screen.
func (v *view) edgesView(style core.Style) core.Node {
	if v.p.PaddingColor == PaddingBackground {
		return nil
	}
	return core.Canvas{Style: style, Draw: func(d *core.Drawing, _ core.Size) {
		v.layer.edges.Get()
		for i := range v.rowCache {
			for _, r := range v.rowCache[i].edges {
				pixelRect(d, r.c, r.x, r.y, r.w, r.h, v.ratio)
			}
		}
	}}
}

// scrollLayerView holds what moves with the rows. The grid's box clips it once
// rows can come and go at its edges; the live screen has the view's whole box.
func (v *view) scrollLayerView(children []core.Node) core.Node {
	room := func() [2]core.Points {
		if !v.layer.clipped.Get() {
			return [2]core.Points{}
		}
		return v.layer.room.Get()
	}
	return core.View{StyleFunc: func() core.Style {
		r := room()
		return core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(r[0]), Bottom: core.Pt(r[1]), Overflow: core.Hidden}
	}, Children: []core.Node{
		core.View{StyleFunc: func() core.Style {
			r := room()
			return core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(-r[0]), Bottom: core.Pt(-r[1]),
				Transform: core.Transform{TranslateY: -v.layer.past.Get()}}
		}, Children: children},
	}}
}

// nextStyle places the canvas of the row past the viewport, which the grid's
// edge hides until the layer moves: starting to scroll draws nothing.
func (v *view) nextStyle() core.Style {
	box := v.layer.nextBox.Get()
	if box[1] == 0 {
		return core.Style{Display: core.DisplayNone}
	}
	return core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(box[0]), Height: core.Pt(box[1]), PointerEvents: core.PointerEventsNone}
}

// drawNext draws the row past the viewport as draw does the others, with the
// selection over it that the selection's canvas draws over those.
func (v *view) drawNext(d *core.Drawing, size core.Size) {
	v.layer.nextRev.Get()
	l, y := &v.layer, len(v.rowCache)
	if !l.hasNext || !v.hasLastFrame || !l.next.valid {
		return
	}
	top := float32(l.nextBox.GetUntracked()[0])
	d.Translate(0, -top)
	if !v.p.Transparent {
		d.SetFillColor(color(v.lastColors.Background)).FillRect(0, top, float32(size.Width), float32(size.Height))
	}
	v.paintGraphicsTo(d, 0, y, y+1)
	v.paintRowBack(d, &l.next, y)
	var sel []selRect
	if n := len(v.selSpans); n > 0 && v.selSpans[n-1].y == y && !v.useNativeSelectionRects() {
		s := v.selSpans[n-1]
		sel = []selRect{{x0: s.x0, x1: s.x1, y0: y, y1: y}}
	}
	selection := v.selectionColor(v.lastTheme, v.lastColors)
	if sel != nil && v.selMode == selInline {
		v.addSelectionRectsPath(d, sel)
		d.SetFillColor(selection).Fill()
	}
	v.paintInkAbove(d, y, float32(size.Width), top, float32(size.Height))
	v.paintRowText(d, v.lastTheme, &l.next, y, v.lastMetrics, v.lastFonts, false)
	v.paintGraphicsTo(d, 2, y, y+1)
	if sel != nil && v.selMode != selInline {
		d.Save()
		v.addSelectionRectsPath(d, sel)
		if v.selMode == selOverlayRect {
			d.SetFillColor(selection).Fill()
		} else {
			d.Clip()
			// From the row above, for its ink that reaches into this one.
			v.paintSelectedScreen(d, v.lastSize, y-1, y)
		}
		d.Restore()
	}
	cur := v.lastCursor
	if !cur.Visible || !cur.InView || cur.Y != y {
		return
	}
	_, next := v.paintCursorAndComposition(d, cur, &v.lastCursorRun, v.lastColors, v.lastTheme, v.lastMetrics, v.lastFonts,
		v.lastFocused, v.lastComposing, v.lastClauses, v.lastComposeAt, true, true)
	if next > 0 && v.p.Style.Visibility != core.VisibilityHidden && !v.cx.Env().Minimized() {
		v.cx.AfterFunc(max(next, time.Millisecond), v.redrawNext)
	}
}

// paintInkAbove draws again what the text of the row above y reaches into it,
// as tall glyphs do, where the backgrounds of row y cover it.
func (v *view) paintInkAbove(d *core.Drawing, y int, width, top, height float32) {
	if y == 0 {
		return
	}
	above := v.cachedRow(y - 1)
	if !above.valid {
		return
	}
	d.Save()
	d.BeginPath()
	if v.p.Transparent {
		for _, sp := range v.layer.next.bgSpans {
			d.Rect(v.padX+float32(sp.x0)*v.cellW, top, float32(sp.x1-sp.x0)*v.cellW, height)
		}
	} else {
		d.Rect(0, top, width, height)
	}
	d.Clip()
	v.paintRowText(d, v.lastTheme, above, y-1, v.lastMetrics, v.lastFonts, false)
	d.Restore()
}
