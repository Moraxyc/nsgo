//go:build linux && !android

package linux

import (
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	// PangoAnalysisFlag centered baseline bit (bit 0).
	pangoAnalysisCenteredBaseline = 1 << 0
	// PangoLogAttr bit 0 is is_line_break on little-endian targets.
	pangoLogAttrLineBreak = 1 << 0
	// PangoGlyph constants from <pango/pango-glyph.h>.
	pangoGlyphEmpty       = 0x0fffffff
	pangoGlyphUnknownFlag = 0x10000000
)

// textReflow keeps a single-paragraph LTR text (including multi-font and
// multi-size paragraphs) shaped once on a single line so subsequent width
// changes break lines directly from the cached glyphs and break opportunities
// without re-itemizing or re-shaping with Pango.
type textReflow struct {
	runs    []reflowRun
	glyphs  []reflowGlyph
	breaks  []reflowBreak
	endX    int32 // pen x after all glyphs (Pango units)
	textLen int32
}

type reflowRun struct {
	font     uintptr // retained main-thread PangoFont in windowed mode, 0 in windowless mode
	fontDesc string  // font description in windowless mode
	color    driver.Color
	end      uint32 // exclusive end index in textReflow.glyphs
	above    int32  // ascent above line baseline (Pango units)
	below    int32  // descent below line baseline (Pango units)
	yOffset  int32  // run baseline shift (Pango units)
}

type reflowGlyph struct {
	info pangoGlyphInfo
	byte uint32 // byte offset of cluster in text
}

type reflowBreak struct {
	bytePos uint32 // byte offset where a line may break
	glyph   uint32 // index of first glyph at or after bytePos
	x       int32  // pen x at glyph
	trail   int32  // advance of a single trailing whitespace glyph zeroed at line end
}

type reflowLine struct {
	glyphStart uint32
	glyphEnd   uint32
	byteStart  uint32
	byteEnd    uint32
	width      int32 // line width excluding trailing space (Pango units)
	above      int32 // max run ascent above baseline (Pango units)
	below      int32 // max run descent below baseline (Pango units)
}

// singleSpaces reports whether text contains no consecutive whitespace runes.
// Pango hangs only one space a line breaks after, so longer runs stay with Pango.
func singleSpaces(text string) bool {
	prevSpace := false
	for _, r := range text {
		space := unicode.IsSpace(r)
		if space && prevSpace {
			return false
		}
		prevSpace = space
	}
	return true
}

// wrap breaks r's shaped glyphs into lines at maxWidth (Pango units), reusing
// dst. It returns false when a word does not fit on its own line (so Pango
// performs emergency character breaking).
func (r *textReflow) wrap(maxWidth int32, dst []reflowLine) ([]reflowLine, bool) {
	lines := dst[:0]
	var (
		glyph uint32
		bPos  uint32
		x     int32
		has   bool
		lb    uint32
		lg    uint32
		lx    int32
		lTr   int32
	)
	i := 0
	for {
		var (
			b   uint32
			g   uint32
			at  int32
			tr  int32
			end bool
		)
		if i < len(r.breaks) {
			brk := r.breaks[i]
			b, g, at, tr = brk.bytePos, brk.glyph, brk.x, brk.trail
		} else {
			b, g, at, tr, end = uint32(r.textLen), uint32(len(r.glyphs)), r.endX, 0, true
		}
		if b <= bPos {
			if end {
				break
			}
			i++
			continue
		}
		if at-tr-x <= maxWidth {
			if end {
				lines = append(lines, reflowLine{
					glyphStart: glyph,
					glyphEnd:   g,
					byteStart:  bPos,
					byteEnd:    b,
					width:      at - x,
				})
				break
			}
			has, lb, lg, lx, lTr = true, b, g, at, tr
			i++
			continue
		}
		if !has {
			return lines[:0], false
		}
		lines = append(lines, reflowLine{
			glyphStart: glyph,
			glyphEnd:   lg,
			byteStart:  bPos,
			byteEnd:    lb,
			width:      lx - x - lTr,
		})
		has = false
		glyph, bPos, x = lg, lb, lx
	}
	// Each line's vertical box is the union of its runs' boxes around the baseline.
	first := 0
	for i := range lines {
		line := &lines[i]
		if line.glyphEnd <= line.glyphStart {
			return lines[:0], false
		}
		for first < len(r.runs) && r.runs[first].end <= line.glyphStart {
			first++
		}
		for k := first; k < len(r.runs); k++ {
			run := &r.runs[k]
			if run.above > line.above {
				line.above = run.above
			}
			if run.below > line.below {
				line.below = run.below
			}
			if run.end >= line.glyphEnd {
				break
			}
		}
	}
	return lines, true
}

// release drops any retained PangoFont references held by r.
func (r *textReflow) release(w *window) {
	if r == nil {
		return
	}
	if w != nil && w.windowed && !onGtkThread() {
		var objs []pangoRelease
		for i := range r.runs {
			if r.runs[i].font != 0 {
				objs = append(objs, pangoRelease{kind: releaseGObject, ptr: r.runs[i].font})
				r.runs[i].font = 0
			}
		}
		if len(objs) > 0 {
			w.deferRelease(objs...)
		}
		return
	}
	release := func() {
		for i := range r.runs {
			if r.runs[i].font != 0 {
				gObjectUnref(r.runs[i].font)
				r.runs[i].font = 0
			}
		}
	}
	if w == nil || !w.windowed {
		headlessPangoMu.Lock()
		release()
		headlessPangoMu.Unlock()
		return
	}
	release()
}

// buildReflowLocked shapes p once on a single unwrapped line and captures its
// runs, glyphs and line-break opportunities when p qualifies for pure-Go reflow.
// Callers must be on the GTK main thread (windowed) or hold headlessPangoMu.
func (p *preparedText) buildReflowLocked() *textReflow {
	if p.layout == 0 || p.text == "" || p.style.RTL || p.style.WritingMode.IsVertical() || p.maxLines > 0 ||
		(p.style.Align != 0 && p.style.Align != driver.TextAlignStart && p.style.Align != driver.TextAlignLeft) ||
		p.style.Indent != 0 || p.style.LineBreak != 0 ||
		p.letterSpaced() || len(p.atts) > 0 || p.hasHidden() ||
		p.pangoDecorated() || hasKeepAll(&p.textSource) ||
		pangoLayoutGetLogAttrsReadonly == nil {
		return nil
	}
	if strings.ContainsAny(p.text, "\n\r\t\u00ad\u2028\u2029") || !singleSpaces(p.text) {
		return nil
	}
	// Trailing whitespace hangs differently at paragraph end; keep those on Pango.
	if r, _ := utf8.DecodeLastRuneInString(p.text); unicode.IsSpace(r) {
		return nil
	}

	pangoLayoutSetWidth(p.layout, -1)
	alignRuns(p.layout, &p.textSource)
	if pangoLayoutGetLineCount(p.layout) != 1 {
		return nil
	}
	linesList := pangoLayoutGetLinesReadonly(p.layout)
	if linesList == 0 {
		return nil
	}
	linePtr := *(*uintptr)(cPointer(linesList))
	if linePtr == 0 {
		return nil
	}
	lineStart := *(*int32)(unsafe.Add(cPointer(linePtr), 8))
	lineLen := *(*int32)(unsafe.Add(cPointer(linePtr), 12))
	if lineStart != 0 || int(lineLen) != len(p.text) {
		return nil
	}

	const pangoGlyphVisAttrMask = 0b11
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	baseline := pangoLayoutIterGetBaseline(iter)

	var (
		runs    []reflowRun
		glyphs  []reflowGlyph
		ok      = true
		lastOff uint32
	)
	for more := true; more; more = pangoLayoutIterNextRun(iter) != 0 {
		runPtr := pangoLayoutIterGetRun(iter)
		if runPtr == 0 {
			continue
		}
		gi := (*pangoGlyphItem)(cPointer(runPtr))
		if gi.item == nil || gi.glyphs == nil || gi.glyphs.numGlyphs <= 0 ||
			gi.glyphs.glyphs == nil || gi.glyphs.logClusters == nil {
			ok = false
			break
		}
		analysis := gi.item.analysis
		if analysis.level%2 == 1 ||
			analysis.flags&(pangoAnalysisIsEllipsis|pangoAnalysisCenteredBaseline) != 0 ||
			analysis.font == 0 {
			ok = false
			break
		}
		offset := int(gi.item.offset)
		style := p.styleAt(offset)
		wantYOff := toPango(style.BaselineShift)
		if gi.yOffset != wantYOff {
			ok = false
			break
		}

		var logical pangoRectangle
		pangoLayoutIterGetRunExtents(iter, nil, &logical)
		y := logical.Y - baseline
		h := logical.Height
		if style.LineHeight > 0 {
			lh := toPango(style.LineHeight)
			leading := lh - h
			y -= leading / 2
			h += leading
		}

		var (
			runFont uintptr
			desc    string
		)
		if p.w != nil && p.w.windowed {
			runFont = analysis.font
		} else {
			reqSize := style.Font.Size
			if reqSize <= 0 {
				reqSize = p.style.Font.Size
			}
			desc = p.w.fontDescriptionString(analysis.font, reqSize)
			if desc == "" {
				ok = false
				break
			}
		}

		n := int(gi.glyphs.numGlyphs)
		gSlice := unsafe.Slice(gi.glyphs.glyphs, n)
		cSlice := unsafe.Slice(gi.glyphs.logClusters, n)
		startGlyphs := len(glyphs)
		for i := range n {
			g := gSlice[i]
			g.attr &= pangoGlyphVisAttrMask
			if (g.glyph == pangoGlyphEmpty && g.geometry.width != 0) ||
				(g.glyph != pangoGlyphEmpty && g.glyph&pangoGlyphUnknownFlag != 0) {
				ok = false
				break
			}
			bOff := uint32(offset + int(cSlice[i]))
			if len(glyphs) > 0 && bOff < lastOff {
				ok = false
				break
			}
			lastOff = bOff
			glyphs = append(glyphs, reflowGlyph{info: g, byte: bOff})
		}
		if !ok || len(glyphs) == startGlyphs {
			ok = false
			break
		}
		if runFont != 0 {
			gObjectRef(runFont)
		}
		runs = append(runs, reflowRun{
			font:     runFont,
			fontDesc: desc,
			color:    style.Color,
			end:      uint32(len(glyphs)),
			above:    -y,
			below:    y + h,
			yOffset:  gi.yOffset,
		})
	}
	if !ok || len(runs) == 0 {
		for i := range runs {
			if runs[i].font != 0 {
				gObjectUnref(runs[i].font)
			}
		}
		return nil
	}

	var nAttrs int32
	attrsPtr := pangoLayoutGetLogAttrsReadonly(p.layout, &nAttrs)
	if attrsPtr == 0 || nAttrs <= 0 {
		for i := range runs {
			if runs[i].font != 0 {
				gObjectUnref(runs[i].font)
			}
		}
		return nil
	}
	attrs := unsafe.Slice((*uint32)(cPointer(attrsPtr)), int(nAttrs))

	var (
		breaks []reflowBreak
		gi     int
		x      int32
		ci     int
	)
	for bytePos := range p.text {
		b := uint32(bytePos)
		for gi < len(glyphs) && glyphs[gi].byte < b {
			x += glyphs[gi].info.geometry.width
			gi++
		}
		boundary := gi == len(glyphs) || glyphs[gi].byte >= b
		if ci > 0 && ci < len(attrs) && attrs[ci]&pangoLogAttrLineBreak != 0 &&
			boundary && (gi == len(glyphs) || glyphs[gi].byte == b) {
			var trail int32
			if gi > 0 {
				prevRune, prevSize := utf8.DecodeLastRuneInString(p.text[:bytePos])
				if unicode.IsSpace(prevRune) &&
					prevRune != '\n' && prevRune != '\r' && prevRune != '\u2028' && prevRune != '\u2029' &&
					glyphs[gi-1].byte == b-uint32(prevSize) &&
					(gi-1 == 0 || glyphs[gi-2].byte != glyphs[gi-1].byte) {
					trail = glyphs[gi-1].info.geometry.width
				}
			}
			breaks = append(breaks, reflowBreak{
				bytePos: b,
				glyph:   uint32(gi),
				x:       x,
				trail:   trail,
			})
		}
		ci++
	}
	var total int32
	for i := range glyphs {
		total += glyphs[i].info.geometry.width
	}
	return &textReflow{
		runs:    runs,
		glyphs:  glyphs,
		breaks:  breaks,
		endX:    total,
		textLen: int32(len(p.text)),
	}
}

// hasSpanBackgroundsOrDecorations reports whether layout needs Pango line x-range queries.
func (p *preparedText) hasSpanBackgroundsOrDecorations() bool {
	if p.style.Decoration != 0 {
		return true
	}
	for _, sp := range p.spans {
		if sp.Style.Decoration != 0 || (!sp.Hidden && sp.Background.Color&0xff != 0) {
			return true
		}
	}
	return false
}

// layoutFromReflowLocked populates l.lines and l.runs directly from p's
// cached textReflow and reflowLines without asking Pango to reshape at width.
func (p *preparedText) layoutFromReflowLocked(l *textLayout) {
	r := p.reflow
	var yUnits int32
	firstRun := 0
	l.lines = make([]driver.TextLine, 0, len(p.reflowLines))
	for _, line := range p.reflowLines {
		from := min(int(line.byteStart), len(p.text))
		to := min(int(line.byteEnd), len(p.text))
		lineH := line.above + line.below
		font := p.styleAt(from).Font
		ext := p.w.fontExtentLocked(font, p.ui)
		l.lines = append(l.lines, driver.TextLine{
			Start: from,
			End:   to,
			Bounds: driver.Bounds{
				Origin: driver.Point{X: 0, Y: fromPango(yUnits)},
				Size:   driver.Size{Width: fromPango(line.width), Height: fromPango(lineH)},
			},
			Ascender:  fromPango(line.above),
			Descender: fromPango(line.below),
			CapHeight: p.w.capHeightLocked(font, p.ui),
			XHeight:   ext.XHeight,
		})

		baseUnits := yUnits + line.above
		for firstRun < len(r.runs) && r.runs[firstRun].end <= line.glyphStart {
			firstRun++
		}
		var penX int32
		for k := firstRun; k < len(r.runs); k++ {
			run := &r.runs[k]
			runStart := uint32(0)
			if k > 0 {
				runStart = r.runs[k-1].end
			}
			g0 := max(line.glyphStart, runStart)
			g1 := min(line.glyphEnd, run.end)
			if g1 <= g0 {
				if run.end >= line.glyphEnd {
					break
				}
				continue
			}
			n := int(g1 - g0)
			runX := penX
			glyphs := make([]pangoGlyphInfo, n)
			for j := range n {
				g := r.glyphs[int(g0)+j].info
				glyphs[j] = g
				penX += g.geometry.width
			}
			if run.color&0xff != 0 {
				basePt := float32(fromPango(baseUnits - run.yOffset))
				if m := len(l.runs); m > 0 {
					last := &l.runs[m-1]
					sameFont := (run.font != 0 && last.font == run.font) || (run.font == 0 && last.fontDesc == run.fontDesc)
					if sameFont && last.color == run.color && last.baseline == basePt && last.endUnits == runX {
						last.glyphs = append(last.glyphs, glyphs...)
						last.endUnits = penX
						if run.end >= line.glyphEnd {
							break
						}
						continue
					}
				}
				if run.font != 0 {
					gObjectRef(run.font)
				}
				l.runs = append(l.runs, shapedRun{
					font:     run.font,
					fontDesc: run.fontDesc,
					x:        float32(fromPango(runX)),
					baseline: basePt,
					endUnits: penX,
					color:    run.color,
					glyphs:   glyphs,
				})
			}
			if run.end >= line.glyphEnd {
				break
			}
		}
		yUnits += lineH
	}
	l.runsBuilt = true
}
