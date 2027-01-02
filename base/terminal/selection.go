package terminal

import (
	"slices"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

// selectionMode chooses how a View paints its text selection.
type selectionMode uint8

const (
	// selOverlayRect paints 1–3 merged translucent rectangles on the dedicated
	// selection overlay canvas without touching the main text canvas.
	selOverlayRect selectionMode = iota
	// selOverlayOffscreen clips a lazily-cached selected-appearance OffscreenImage
	// (or direct selected-row fallback on targets without OffscreenImage) to 1–3
	// merged selection rectangles on the selection overlay canvas, without
	// touching the main text canvas.
	selOverlayOffscreen
	// selInline paints selection inside the main canvas. Used only when
	// View.Transparent is true, Selection is translucent, and text foreground
	// colors change under selection (SelectionText != 0 or MinimumContrast > 1),
	// so unselected text cannot bleed through beneath translucent selection.
	selInline
)

// selSpan is the inclusive selected column range on one viewport row.
type selSpan struct {
	y      int
	x0, x1 int
}

// selRect is a coalesced block of consecutive viewport rows sharing the same
// inclusive column range [x0, x1] across rows [y0, y1].
type selRect struct {
	x0, x1 int
	y0, y1 int
}

// coalesceSelectionSpans merges consecutive viewport rows with identical
// selected column ranges into rectangles. A normal multi-row selection emits
// at most 3 rectangles (top partial row, middle full-width block, bottom
// partial row), and a full-width or rectangular selection emits 1 rectangle.
func coalesceSelectionSpans(spans []selSpan, dst []selRect) []selRect {
	dst = dst[:0]
	for _, s := range spans {
		if n := len(dst); n > 0 && dst[n-1].y1+1 == s.y && dst[n-1].x0 == s.x0 && dst[n-1].x1 == s.x1 {
			dst[n-1].y1 = s.y
			continue
		}
		dst = append(dst, selRect{x0: s.x0, x1: s.x1, y0: s.y, y1: s.y})
	}
	return dst
}

// viewportSelectionSpans projects term's active selection onto viewport row
// spans without running RenderState.BeginUpdate. It returns ok=false when an
// endpoint cannot be mapped (caller falls back to a full redraw).
func viewportSelectionSpans(term *vt.Terminal, sel vt.Selection, hasSel bool, cols, rows int, dst []selSpan) ([]selSpan, bool) {
	dst = dst[:0]
	if !hasSel || cols <= 0 || rows <= 0 {
		return dst, true
	}
	start, end := sel.Ends()
	x0, y0, ok0 := term.ScreenPoint(start)
	x1, y1, ok1 := term.ScreenPoint(end)
	if !ok0 || !ok1 {
		return dst, false
	}
	sb := term.Scrollbar()
	top := int(sb.Offset)
	bottom := top + rows - 1
	if sel.Rectangle() {
		minY, maxY := min(y0, y1), max(y0, y1)
		minX, maxX := min(x0, x1), max(x0, x1)
		if maxY < top || minY > bottom {
			return dst, true
		}
		minX = max(0, min(minX, cols-1))
		maxX = max(minX, min(maxX, cols-1))
		for vy := max(0, minY-top); vy <= min(rows-1, maxY-top); vy++ {
			dst = append(dst, selSpan{y: vy, x0: minX, x1: maxX})
		}
		return dst, true
	}
	if y0 > y1 || (y0 == y1 && x0 > x1) {
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	if y1 < top || y0 > bottom {
		return dst, true
	}
	for vy := max(0, y0-top); vy <= min(rows-1, y1-top); vy++ {
		sy := top + vy
		c0, c1 := 0, cols-1
		if sy == y0 {
			c0 = x0
		}
		if sy == y1 {
			c1 = x1
		}
		c0 = max(0, min(c0, cols-1))
		c1 = max(c0, min(c1, cols-1))
		dst = append(dst, selSpan{y: vy, x0: c0, x1: c1})
	}
	return dst, true
}

func (v *view) selectionColor(th *Theme, colors vt.Colors) core.Color {
	if th != nil && th.Selection != 0 {
		return th.Selection
	}
	return color(colors.Foreground).Faded(0.3)
}

func (v *view) selectionModeFor(th *Theme, selection core.Color) selectionMode {
	recolor := (th != nil && th.SelectionText != 0) || v.p.MinimumContrast > 1
	opaque := uint8(selection) == 0xff
	if !opaque && !recolor {
		return selOverlayRect
	}
	if v.p.Transparent && !opaque && recolor {
		return selInline
	}
	return selOverlayOffscreen
}

// setSelectionLocked updates t.term's selection only when it actually differs
// from the current selection, avoiding unnecessary libghostty-vt render-state
// invalidation during sub-cell pointer jitter. Caller holds t.mu.
func (v *view) setSelectionLocked(s *vt.Selection) bool {
	term := v.t.term
	if term == nil {
		return false
	}
	prev, hadPrev := term.Selection()
	if s == nil {
		if !hadPrev {
			return false
		}
		term.SetSelection(nil)
		return true
	}
	if hadPrev && prev == *s {
		return false
	}
	term.SetSelection(s)
	return true
}

// syncSelectionLocked refreshes viewport selection spans after a selection-only
// mutation on the engine goroutine. It reports whether a main-canvas redraw or
// a selection-overlay redraw is required. Caller holds t.mu.
func (v *view) syncSelectionLocked() (needMain, needOverlay, selChanged, anySel bool) {
	if v.t == nil || v.t.term == nil {
		return false, false, false, false
	}
	if !v.hasLastFrame || v.cols <= 0 || v.rows <= 0 {
		return true, false, false, false
	}
	sel, hasSel := v.t.term.Selection()
	spans, ok := viewportSelectionSpans(v.t.term, sel, hasSel, v.cols, v.viewRows(), v.selSpanScratch)
	if !ok {
		return true, false, false, false
	}
	v.selSpanScratch = spans
	if slices.Equal(v.selSpans, spans) {
		return false, false, false, false
	}
	v.selSpans = append(v.selSpans[:0], spans...)
	v.selRects = coalesceSelectionSpans(v.selSpans, v.selRects)
	anySel = len(v.selSpans) > 0
	selChanged = true
	if v.selMode == selInline {
		return true, false, selChanged, anySel
	}
	return false, true, selChanged, anySel
}

// finishSelectionUpdate dispatches whichever overlay/canvas update
// syncSelectionLocked requested; must be called outside t.mu on the engine
// goroutine.
func (v *view) finishSelectionUpdate(needMain, needOverlay, selChanged, anySel bool) {
	if selChanged && anySel != v.selected.GetUntracked() {
		v.selected.Set(anySel)
	}
	if needMain {
		v.t.redraw()
	} else if needOverlay {
		v.bumpSelectionOverlay()
	}
}

func (v *view) useNativeSelectionRects() bool {
	return v.selMode == selOverlayRect && len(v.selRects) <= maxNativeSelRects
}

const maxNativeSelRects = 3

// bumpSelectionOverlay notifies the active selection layer: the 3 native solid
// rectangle views for translucent default themes (emitting zero ItemCanvas),
// or the selection overlay canvas for opaque / recolored themes.
func (v *view) bumpSelectionOverlay() {
	useNative := v.useNativeSelectionRects() && len(v.selRects) > 0
	useCanvas := !useNative && v.selMode != selInline && len(v.selRects) > 0
	if useNative || v.nativeSelActive {
		v.nativeSelActive = useNative
		v.selRev.Set(v.selRev.GetUntracked() + 1)
	}
	if useCanvas || v.canvasSelActive {
		v.canvasSelActive = useCanvas
		v.selCanvasRev.Set(v.selCanvasRev.GetUntracked() + 1)
		v.redrawNext()
	}
}

// selectionRectView returns one of the three pooled native overlay views used
// by selOverlayRect so translucent selection drags composite on the GPU with
// zero canvas rasterization and zero backing-bitmap memory.
func (v *view) selectionRectView(idx int) core.Node {
	return core.View{StyleFunc: func() core.Style {
		v.selRev.Get()
		if !v.hasLastFrame || !v.useNativeSelectionRects() || idx >= len(v.selRects) {
			return core.Style{Display: core.DisplayNone}
		}
		r := v.selRects[idx]
		cw, ch := v.cellW, v.cellH
		ox, oy := v.padX, v.padY
		x0, x1 := ox+float32(r.x0)*cw, ox+float32(r.x1+1)*cw
		y0, y1 := oy+float32(r.y0)*ch, oy+float32(r.y1+1)*ch
		return core.Style{
			Position:      core.Absolute,
			Left:          core.Pt(core.Points(x0)),
			Top:           core.Pt(core.Points(y0)),
			Width:         core.Pt(core.Points(x1 - x0)),
			Height:        core.Pt(core.Points(y1 - y0)),
			Background:    v.selectionColor(v.lastTheme, v.lastColors),
			PointerEvents: core.PointerEventsNone,
		}
	}}
}

// viewportSelRects returns the selection's rectangles without the row past the
// viewport, which draws its own (drawNext).
func (v *view) viewportSelRects() []selRect {
	n, rows := len(v.selRects)-1, len(v.rowCache)
	if n < 0 || v.selRects[n].y1 < rows {
		return v.selRects
	}
	rects := slices.Clone(v.selRects)
	if rects[n].y1 = rows - 1; rects[n].y1 < rects[n].y0 {
		return rects[:n]
	}
	return rects
}

func (v *view) addSelectionRectsPath(d *core.Drawing, rects []selRect) {
	cw, ch := v.cellW, v.cellH
	ox, oy := v.padX, v.padY
	d.BeginPath()
	for _, r := range rects {
		x0, x1 := ox+float32(r.x0)*cw, ox+float32(r.x1+1)*cw
		y0, y1 := oy+float32(r.y0)*ch, oy+float32(r.y1+1)*ch
		d.Rect(x0, y0, x1-x0, y1-y0)
	}
}

// drawSelection renders the decoupled selection overlay canvas for
// selOverlayOffscreen (opaque Selection, SelectionText, or MinimumContrast > 1)
// and any defensive >3-rect fallback. Dragging a selection bumps only
// v.selCanvasRev, leaving the main terminal text canvas cached on every platform.
func (v *view) drawSelection(d *core.Drawing, size core.Size) {
	v.selCanvasRev.Get()
	if !v.hasLastFrame || v.selMode == selInline || v.useNativeSelectionRects() || len(v.selRects) == 0 || size != v.lastSize {
		return
	}
	v.selDraws++
	th := v.lastTheme
	selection := v.selectionColor(th, v.lastColors)

	rects := v.viewportSelRects()
	if len(rects) == 0 {
		return
	}

	switch v.selMode {
	case selOverlayRect:
		v.addSelectionRectsPath(d, rects)
		d.SetFillColor(selection).Fill()
	case selOverlayOffscreen:
		d.Save()
		v.addSelectionRectsPath(d, rects)
		d.Clip()
		if v.cx.Env().CanRenderDrawings() && v.selOffscreen != nil {
			if v.selOffscreenDirty {
				v.selOffscreenDirty = false
				v.cx.Untrack(func() {
					v.selOffscreen.Resize(size, float64(v.ratio))
					v.selOffscreen.Invalidate()
				})
			}
			src := core.Untracked(v.cx, v.selOffscreen.Source)
			if src.Offscreen != nil {
				d.DrawImageIn(src, 0, 0, float32(size.Width), float32(size.Height))
			} else {
				v.paintSelectedScreen(d, size, rects[0].y0, rects[len(rects)-1].y1)
			}
		} else {
			v.paintSelectedScreen(d, size, rects[0].y0, rects[len(rects)-1].y1)
		}
		d.Restore()
	}

	// Keep the cursor and IME composition crisp above the selection overlay
	// whenever they intersect a selected cell.
	cur := v.lastCursor
	if cur.Visible && cur.InView && cur.Y < len(v.rowCache) {
		cursorCol := cur.X
		cursorCols := 1
		if v.lastCursorRun.width > 0 {
			cursorCol = v.lastCursorRun.col
			cursorCols = v.lastCursorRun.width
		}
		cursorOverlaps, imeOverlaps := v.selectionOverlapsCursor(cur.Y, cursorCol, cursorCols, v.lastComposing != "")
		if cursorOverlaps || imeOverlaps {
			v.paintCursorAndComposition(d, cur, &v.lastCursorRun, v.lastColors, th, v.lastMetrics, v.lastFonts,
				v.lastFocused, v.lastComposing, v.lastClauses, v.lastComposeAt, cursorOverlaps, imeOverlaps)
		}
	}
}

func (v *view) selectionOverlapsCursor(row, col, width int, composing bool) (cursorOverlaps, imeOverlaps bool) {
	end := col + max(width, 1) - 1
	for _, s := range v.selSpans {
		if s.y < row {
			continue
		}
		if s.y > row {
			break
		}
		if s.x0 <= end && s.x1 >= col {
			cursorOverlaps = true
		}
		if composing && s.x1 >= col {
			imeOverlaps = true
		}
		break
	}
	return cursorOverlaps, imeOverlaps
}

// paintSelectedScreen renders rows [rowStart, rowEnd] in their selected
// appearance (selection background, search matches, selected text foreground,
// selected decorations, and foreground Kitty graphics) using the cached rows
// alone.
func (v *view) paintSelectedScreen(d *core.Drawing, size core.Size, rowStart, rowEnd int) {
	if !v.hasLastFrame || len(v.rowCache) == 0 {
		return
	}
	th := v.lastTheme
	selection := v.selectionColor(th, v.lastColors)
	opaque := uint8(selection) == 0xff
	ch, oy := v.cellH, v.padY
	bg := color(v.lastColors.Background)

	rowStart = max(0, rowStart)
	rowEnd = min(len(v.rowCache), rowEnd)
	if rowStart > rowEnd {
		return
	}
	y0 := oy + float32(rowStart)*ch
	y1 := oy + float32(rowEnd+1)*ch

	if opaque {
		d.SetFillColor(selection).FillRect(0, y0, float32(size.Width), y1-y0)
	} else {
		d.SetFillColor(bg).FillRect(0, y0, float32(size.Width), y1-y0)
		v.paintGraphicsTo(d, 0, rowStart, rowEnd+1)
		for y := rowStart; y <= rowEnd; y++ {
			if cr := v.cachedRow(y); cr.valid {
				v.paintRowBack(d, cr, y)
			}
		}
		d.SetFillColor(selection).FillRect(0, y0, float32(size.Width), y1-y0)
	}
	for y := rowStart; y <= rowEnd; y++ {
		if cr := v.cachedRow(y); cr.valid {
			v.paintRowText(d, th, cr, y, v.lastMetrics, v.lastFonts, true)
		}
	}
	v.paintGraphicsTo(d, 2, rowStart, rowEnd+1)
}

// paintRowBack draws what is behind row y's text: the room beside it, its
// cells' backgrounds and the images under the text.
func (v *view) paintRowBack(d *core.Drawing, cr *cachedRow, y int) {
	for _, pr := range cr.padRects {
		pixelRect(d, pr.c, pr.x, pr.y, pr.w, pr.h, v.ratio)
	}
	ry := v.padY + float32(y)*v.cellH
	for _, sp := range cr.bgSpans {
		pixelRect(d, sp.c, v.padX+float32(sp.x0)*v.cellW, ry, float32(sp.x1-sp.x0)*v.cellW, v.cellH, v.ratio)
	}
	v.paintGraphicsTo(d, 1, y, y+1)
}

// paintRowText draws row y's search matches, text and decorations, in the
// colors they have under a selection when selected.
func (v *view) paintRowText(d *core.Drawing, th *Theme, cr *cachedRow, y int, m core.TextMetrics, fonts [2][2]core.Font, selected bool) {
	cw, ch := v.cellW, v.cellH
	base := (ch-(m.Ascent+m.Descent))/2 + m.Ascent
	ry := v.padY + float32(y)*ch
	v.paintRowMatches(d, th, cr.matches, y)
	for _, r := range cr.runs {
		x, fg := v.padX+float32(r.x)*cw, r.fg
		if selected {
			fg = r.selFg
		}
		if r.graphic != 0 {
			drawGraphics(d, r.graphic, x, ry, cw, ch, v.ratio, fg)
			continue
		}
		d.SetFillColor(fg).FillText(r.str, x, ry+base, fontFrom(fonts, r.bold, r.italic))
	}
	v.paintRowDecos(d, cr.decos, ry, cw, base, m.Ascent, selected)
}

func fontFrom(fonts [2][2]core.Font, bold, italic bool) core.Font {
	b, it := 0, 0
	if bold {
		b = 1
	}
	if italic {
		it = 1
	}
	return fonts[b][it]
}

func (v *view) paintRowMatches(d *core.Drawing, th *Theme, matches []matchSpan, y int) {
	for _, m := range matches {
		bg := th.Search
		if m.selected {
			bg = th.SearchSelected
		}
		if bg == 0 {
			bg = core.RGB(0xffe082)
			if m.selected {
				bg = core.RGB(0xf2a57e)
			}
		}
		d.SetFillColor(bg).FillRect(v.padX+float32(m.x0)*v.cellW, v.padY+float32(y)*v.cellH, float32(m.x1-m.x0+1)*v.cellW, v.cellH)
	}
}

func (v *view) paintRowDecos(d *core.Drawing, decos []deco, ry, cw, base, ascent float32, selected bool) {
	ox := v.padX
	for _, dc := range decos {
		x0, x1 := ox+float32(dc.x0)*cw, ox+float32(dc.x1)*cw
		c := dc.c
		if selected {
			c = dc.selC
		}
		d.SetFillColor(c)
		switch dc.kind {
		case decoStrike:
			d.FillRect(x0, ry+base-ascent*0.3, x1-x0, 1)
		case decoOverline:
			d.FillRect(x0, ry, x1-x0, 1)
		case vt.UnderlineDouble:
			d.FillRect(x0, ry+base+1, x1-x0, 1).FillRect(x0, ry+base+3, x1-x0, 1)
		default:
			d.FillRect(x0, ry+base+1, x1-x0, 1)
		}
	}
}

// paintGraphicsTo draws what rows from to to of the viewport show of one of the
// protocol's three stacking layers. Negative images above backgrounds are drawn
// row by row so later row backgrounds cannot cover a preceding row's image.
func (v *view) paintGraphicsTo(d *core.Drawing, layer, from, to int) {
	x, y, w, h := v.padX, v.padY+float32(from)*v.cellH, float32(v.cols)*v.cellW, float32(to-from)*v.cellH
	for _, g := range v.graphics {
		l := 2
		if g.z < -1<<30 {
			l = 0
		} else if g.z < 0 {
			l = 1
		}
		if l != layer {
			continue
		}
		if g, ok := g.crop(x, y, w, h); ok {
			d.DrawImageFrom(g.source, g.sx, g.sy, g.sw, g.sh, g.x, g.y, g.w, g.h)
		}
	}
}
