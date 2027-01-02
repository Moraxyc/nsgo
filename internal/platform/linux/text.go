//go:build linux && !android

package linux

import (
	"math"
	"slices"
	"strings"
	"structs"
	"sync/atomic"
	"unicode/utf8"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/icu"
)

const (
	pangoAlignLeft   = 0
	pangoAlignCenter = 1
	pangoAlignRight  = 2

	pangoDirectionLTR     = 0
	pangoDirectionRTL     = 1
	pangoDirectionNeutral = 6

	pangoWrapChar     = 1
	pangoWrapWordChar = 2

	pangoEllipsizeNone   = 0
	pangoEllipsizeStart  = 1
	pangoEllipsizeMiddle = 2
	pangoEllipsizeEnd    = 3

	pangoStyleNormal  = 0
	pangoStyleOblique = 1
	pangoStyleItalic  = 2

	pangoGravitySouth       = 0
	pangoGravityEast        = 1
	pangoGravityHintNatural = 0
)

// textSource is what a text is laid out from: plain data, so the engine
// thread and the main thread each build a PangoLayout of their own.
type textSource struct {
	text     string
	style    driver.TextStyle
	spans    []driver.TextSpan
	maxLines int
	// ui is the UI font when the text was prepared (uiFontFamily), which its system families take on both threads.
	ui string
	// ellipsize cuts what maxLines leaves out; a clipped text is laid out
	// whole, its first maxLines lines measured and drawn, clipped to its box.
	ellipsize driver.EllipsizeMode
	shadow    driver.TextShadow
	// atts are the text's attachments and fonts the metrics of the font
	// around each, which places it.
	atts  []driver.TextAttachment
	fonts []driver.FontExtent
	// advances are what lineAdvances read, nil before it did, and tab how
	// far apart the tab stops are, for addLineBreaks.
	advances []driver.Points
	tab      driver.Points
}

// textLayout is a prepared text laid out at its final width. In windowed mode
// Pango shapes and lays it out on the GTK main thread using GTK's default font
// map; in windowless mode it runs under headlessPangoMu.
type textLayout struct {
	extraRefs atomic.Int32
	textSource
	w      *window
	width  driver.Points
	height driver.Points

	// under are the spans' background boxes, from the content box's top
	// left; attachments are where the attachments went.
	under       []rect
	underColors []driver.Color
	attachments []attachmentBox
	// over are the decoration lines Pango cannot draw, drawn over the
	// glyphs.
	over []decorationLine

	// lines are the lines OnTextLayout reports.
	lines []driver.TextLine
	// carets hit-tests the lines, read when first asked.
	carets driver.LazyCarets

	// The main thread's PangoLayout, made lazily for Cairo drawing or
	// fallback rendering, and freed by Release.
	layout uintptr

	// Shaped glyph runs extracted during Layout so snapshot builds
	// GskTextNode directly without re-shaping with Pango/HarfBuzz.
	runs      []shapedRun
	runsBuilt bool

	// The main thread's cached GskRenderNode for snapshot, built once at
	// (nodeX, nodeY, nodeScale) and freed by Release.
	node      uintptr
	nodeReady bool
	nodeX     driver.Points
	nodeY     driver.Points
	nodeScale float32
	// mask is the cached render node of the glyphs in opaque black, the
	// mask of backgroundClip: text, built at (maskX, maskY) and freed by Release.
	mask      uintptr
	maskReady bool
	maskX     driver.Points
	maskY     driver.Points
}

// pangoGlyphGeometry, pangoGlyphInfo, pangoGlyphString and pangoGlyphItem
// match their public structs in <pango/pango-glyph.h> and
// <pango/pango-glyph-item.h>.
type pangoGlyphGeometry struct {
	_       structs.HostLayout
	width   int32
	xOffset int32
	yOffset int32
}

type pangoGlyphInfo struct {
	_        structs.HostLayout
	glyph    uint32
	geometry pangoGlyphGeometry
	attr     uint32
}

type pangoGlyphString struct {
	_           structs.HostLayout
	numGlyphs   int32
	glyphs      *pangoGlyphInfo
	logClusters *int32
	space       int32
}

type pangoGlyphItem struct {
	_       structs.HostLayout
	item    *pangoItem
	glyphs  *pangoGlyphString
	yOffset int32 // up from the line's baseline
}

// shapedRun is one shaped Pango glyph run ready to become a GskTextNode on the
// main thread. In windowed mode font holds a direct reference to the main-thread
// PangoFont from GTK's default font map; in windowless mode font is 0 and
// fontDesc names the font for mainFont.
type shapedRun struct {
	font     uintptr
	fontDesc string
	x        float32
	baseline float32
	endUnits int32 // pen x after the last glyph in Pango units, for coalescing adjacent runs
	color    driver.Color
	glyphs   []pangoGlyphInfo
}

// attachmentBox is an attachment's box in the content box, unless a line
// limit cut it off.
type attachmentBox struct {
	box   driver.Bounds
	shown bool
}

// preparedText is a text prepared for measurement and layout.
type preparedText struct {
	textSource
	w           *window
	layout      uintptr // PangoLayout reused across measures on GTK's main thread (or under headlessPangoMu)
	width       driver.Points
	height      driver.Points
	lastLimit   int32
	lastW       int32
	lastH       int32
	hasMeasured bool

	// Single-paragraph reflow cache: built on the first width change so
	// subsequent width changes re-wrap without Pango re-shaping.
	reflowTried bool
	reflow      *textReflow
	reflowLines []reflowLine
	reflowWidth int32
	reflowValid bool
	pangoShapes int // counts Pango layout/reshape calls (used by tests)
	reflowHits  int // counts pure-Go reflow hits (used by tests)
}

// WordRange implements driver.WordBreaker with ICU.
func (*window) WordRange(text string, offset int) (int, int) {
	return icu.WordRange(text, offset)
}

// NextWord implements driver.WordBreaker with ICU.
func (*window) NextWord(text string, offset int, dir int) int {
	return icu.NextWord(text, offset, dir)
}

// Prepare implements core.TextEngine.
func (w *window) Prepare(t *driver.AttributedText) driver.PreparedText {
	src := textSource{text: t.Text, style: t.Style, spans: t.Spans, maxLines: t.MaxLines, ellipsize: t.Ellipsize,
		shadow: t.Shadow, ui: uiFontFamily()}
	if len(t.Attachments) > 0 {
		src.atts = append([]driver.TextAttachment(nil), t.Attachments...)
		src.fonts = make([]driver.FontExtent, len(t.Attachments))
		var missing []int
		for i, at := range t.Attachments {
			if ext, ok := w.fontExtents.get(src.styleAt(at.Offset).Font, src.ui); ok {
				src.fonts[i] = ext
			} else {
				missing = append(missing, i)
			}
		}
		if len(missing) > 0 {
			w.runPangoOp(textOpPrepareAttachment, func() {
				for _, i := range missing {
					f := src.styleAt(t.Attachments[i].Offset).Font
					ext := w.fontExtentLocked(f, src.ui)
					src.fonts[i] = ext
					w.fontExtents.set(f, src.ui, ext)
				}
			})
		}
	}
	return &preparedText{w: w, textSource: src}
}

// styleAt is the style of the span at byte offset i: for an attachment,
// the font it is placed against.
func (s *textSource) styleAt(i int) driver.TextStyle {
	for _, sp := range s.spans {
		if sp.Start <= i && i < sp.End {
			return sp.Style
		}
	}
	return s.style
}

// hasHidden reports whether any span of s is hidden.
func (s *textSource) hasHidden() bool {
	for _, sp := range s.spans {
		if sp.Hidden {
			return true
		}
	}
	return false
}

// isHidden reports whether byte offset i falls inside a hidden span of s.
func (s *textSource) isHidden(i int) bool {
	for _, sp := range s.spans {
		if sp.Hidden && sp.Start <= i && i < sp.End {
			return true
		}
	}
	return false
}

// isAttachment reports whether a run at byte offset i of length n is an attachment placeholder.
func (s *textSource) isAttachment(i, n int) bool {
	if n != placeholderLen {
		return false
	}
	for _, at := range s.atts {
		if at.Offset == i {
			return true
		}
	}
	return false
}

// pangoAnalysis and pangoItem match PangoAnalysis and PangoItem in <pango/pango-item.h>.
type pangoAnalysis struct {
	_                             structs.HostLayout
	shapeEngine, langEngine, font uintptr
	level, gravity, flags, script uint8
	language, extraAttrs          uintptr
}

type pangoItem struct {
	_                        structs.HostLayout
	offset, length, numChars int32
	analysis                 pangoAnalysis
}

// measureContext returns the Pango context for direction rtl. In windowed mode
// it runs on the GTK main thread and shares GTK's default PangoCairoFontMap so
// measurement, direct GskTextNode rendering and hit-testing match GTK pixel for
// pixel. In windowless mode each context owns its own font map.
func (w *window) measureContext(rtl bool) uintptr {
	i := 0
	if rtl {
		i = 1
	}
	if w.measureMap[i] == 0 {
		if w.windowed {
			w.measureMap[i] = newDefaultTextContext(rtl)
		} else {
			w.measureMap[i] = newTextContext(rtl)
		}
	}
	return w.measureMap[i]
}

// measureContextFor returns the Pango context for direction rtl and writing mode.
func (w *window) measureContextFor(rtl, vertical bool) uintptr {
	if !vertical {
		return w.measureContext(rtl)
	}
	if w.measureVertical == 0 {
		if w.windowed {
			w.measureVertical = newDefaultTextContext(false)
		} else {
			w.measureVertical = newTextContext(false)
		}
		configureVerticalContext(w.measureVertical, true)
	}
	return w.measureVertical
}

// Keep fractional advances through shaping. Core rounds the final text box
// to device pixels, so rounding each glyph here would distort spacing.
func configureTextContext(context uintptr, rtl bool) {
	pangoContextSetBaseDir(context, textDirection(rtl))
	pangoContextSetRoundGlyphPositions(context, false)
}

func configureVerticalContext(context uintptr, vertical bool) {
	if pangoContextSetBaseGravity == nil {
		return
	}
	if vertical {
		pangoContextSetBaseGravity(context, pangoGravityEast)
		if pangoContextSetGravityHint != nil {
			pangoContextSetGravityHint(context, pangoGravityHintNatural)
		}
		return
	}
	pangoContextSetBaseGravity(context, pangoGravitySouth)
}

// newDefaultTextContext creates a PangoContext backed by GTK's default
// PangoCairoFontMap (which is borrowed, never unreffed) with base direction rtl.
func newDefaultTextContext(rtl bool) uintptr {
	fontMap := pangoCairoFontMapGetDefault()
	context := pangoFontMapCreateContext(fontMap)
	configureTextContext(context, rtl)
	return context
}

// newTextContext gives the context a font map of its own. The context retains the map, so the map's initial reference belongs here only.
func newTextContext(rtl bool) uintptr {
	fontMap := pangoCairoFontMapNew()
	context := pangoFontMapCreateContext(fontMap)
	gObjectUnref(fontMap)
	configureTextContext(context, rtl)
	return context
}

// releaseTextContextsLocked drops w's Pango contexts and cached font metrics.
// Callers must be on the GTK main thread (windowed) or hold headlessPangoMu.
func (w *window) releaseTextContextsLocked() {
	for font := range w.fontDescs {
		if font != 0 {
			gObjectUnref(font)
		}
	}
	clear(w.fontDescs)
	for i, context := range w.measureMap {
		if context != 0 {
			gObjectUnref(context)
			w.measureMap[i] = 0
		}
	}
	if w.measureVertical != 0 {
		gObjectUnref(w.measureVertical)
		w.measureVertical = 0
	}
	clear(w.extents)
	clear(w.capHeights)
	clear(w.lineMetrics)
	w.fontExtents.clear()
}

// releaseTextContexts drops w's Pango contexts and cached font metrics once
// their users have stopped, or before preparing text again with new fonts.
func (w *window) releaseTextContexts() {
	if w == nil {
		return
	}
	if !w.windowed {
		headlessPangoMu.Lock()
		defer headlessPangoMu.Unlock()
		w.releaseTextContextsLocked()
		return
	}
	if onGtkThread() {
		w.releaseTextContextsLocked()
		return
	}
	w.runPangoOp(textOpReleaseContexts, w.releaseTextContextsLocked)
}

// fontDescriptionString returns font's absolute-size Pango description string
// on the engine thread, retaining a bounded map of PangoFont refs so repeated
// runs in the same font pay one map lookup instead of allocating C strings.
// When reqSize > 0, it overrides the described size so Fontconfig-scaled
// bitmap fonts (such as Noto Color Emoji, whose pango_font_describe_with_absolute_size
// reports the native strike size rather than the FC_MATRIX-scaled size) reload
// at the requested size on the main thread.
func (w *window) fontDescriptionString(font uintptr, reqSize driver.Points) string {
	if s, ok := w.fontDescs[font]; ok {
		return s
	}
	desc := pangoFontDescribeWithAbsoluteSize(font)
	if desc == 0 {
		return ""
	}
	if reqSize > 0 {
		pangoFontDescriptionSetAbsoluteSize(desc, float64(reqSize*pangoScale))
	}
	cs := pangoFontDescriptionToString(desc)
	s := goString(cs)
	gFree(cs)
	pangoFontDescriptionFree(desc)
	if w.fontDescs == nil {
		w.fontDescs = map[uintptr]string{}
	} else if len(w.fontDescs) >= maxFontMetrics {
		for f := range w.fontDescs {
			if f != 0 {
				gObjectUnref(f)
			}
		}
		clear(w.fontDescs)
	}
	gObjectRef(font)
	w.fontDescs[font] = s
	return s
}

// textDirection is the PangoDirection of a base direction.
func textDirection(rtl bool) int32 {
	if rtl {
		return pangoDirectionRTL
	}
	return pangoDirectionLTR
}

// fontExtent returns the vertical metrics of f, from a line of "x" in
// it: its ascent and descent, and the top of the x's ink, its system families in the UI font ui.
func (w *window) fontExtent(f driver.Font, ui string) driver.FontExtent {
	if ext, ok := w.fontExtents.get(f, ui); ok {
		return ext
	}
	var e driver.FontExtent
	w.runPangoOp(textOpFontExtent, func() {
		e = w.fontExtentLocked(f, ui)
		w.fontExtents.set(f, ui, e)
	})
	return e
}

func (w *window) fontExtentLocked(f driver.Font, ui string) driver.FontExtent {
	key := fontKey{driver.FontKeyOf(f), ui}
	if e, ok := w.extents[key]; ok {
		return e
	}
	l := pangoLayoutNew(w.measureContext(false))
	attrs := pangoAttrListNew()
	addStyle(attrs, "x", 0, 1, driver.TextStyle{Font: f}, ui, nil, false, false)
	pangoLayoutSetAttributes(l, attrs)
	pangoAttrListUnref(attrs)
	pangoLayoutSetText(l, cstr("x"), 1)
	var ink, logical pangoRectangle
	pangoLayoutGetExtents(l, &ink, &logical)
	base := pangoLayoutGetBaseline(l)
	gObjectUnref(l)
	e := driver.FontExtent{
		Ascent:  fromPango(base - logical.Y),
		Descent: fromPango(logical.Y + logical.Height - base),
		XHeight: fromPango(base - ink.Y),
	}
	remember(&w.extents, key, e)
	return e
}

// pangoRectangle is PangoRectangle, in Pango units.
type pangoRectangle struct{ X, Y, Width, Height int32 }

// newLayout makes a PangoLayout on the current thread with the text and
// attributes of s, to measure.
func newLayout(context uintptr, s *textSource, width driver.Points) uintptr {
	l := pangoLayoutNew(context)
	applyLayout(l, s, width, false)
	return l
}

// applyLayout gives l its text, attributes and box; drawn, its context
// takes the text's direction, as the measuring contexts have it.
func applyLayout(l uintptr, s *textSource, width driver.Points, drawn bool) {
	text := s.text
	if text == "" {
		text = " "
	}
	setAttributes(l, text, s, width)
	pangoLayoutSetTextStr(l, text)
	pangoLayoutSetWidth(l, s.pangoWidth(width))
	// The text's own base direction, not its first letter's; start and
	// end follow it.
	pangoLayoutSetAutoDir(l, false)
	vertical := s.style.WritingMode.IsVertical()
	if drawn {
		ctx := pangoLayoutGetContext(l)
		configureTextContext(ctx, s.style.RTL && !vertical)
		configureVerticalContext(ctx, vertical)
		pangoLayoutContextChanged(l)
	}
	start, end := int32(pangoAlignLeft), int32(pangoAlignRight)
	if s.style.RTL && !vertical {
		start, end = end, start
	}
	switch s.style.Align {
	case driver.TextAlignCenter:
		if s.centersIndent() {
			pangoLayoutSetAlignment(l, start)
		} else {
			pangoLayoutSetAlignment(l, pangoAlignCenter)
		}
	case driver.TextAlignEnd:
		pangoLayoutSetAlignment(l, end)
	default:
		pangoLayoutSetAlignment(l, start)
	}
	pangoLayoutSetJustify(l, s.style.Align == driver.TextAlignJustify)
	// Pango starts each paragraph's first line in by it, except when
	// centered, which centersIndent covers.
	pangoLayoutSetIndent(l, s.indentUnits())
	if strings.IndexByte(text, '\t') >= 0 {
		setTabStops(l, s)
	}
	if s.maxLines != 1 {
		// A word wider than the box breaks between its characters.
		wrap := int32(pangoWrapWordChar)
		if s.breaksLines() {
			wrap = pangoWrapChar
		}
		pangoLayoutSetWrap(l, wrap)
	}
	if s.ellipsizes() {
		mode := int32(pangoEllipsizeEnd)
		switch s.ellipsize {
		case driver.EllipsizeHead:
			mode = pangoEllipsizeStart
		case driver.EllipsizeMiddle:
			mode = pangoEllipsizeMiddle
		}
		pangoLayoutSetEllipsize(l, mode)
		limitLines(l, s)
	}
}

// setAttributes gives l the attributes of text, s's own or the space an empty one is laid out as, wrapped at width.
func setAttributes(l uintptr, text string, s *textSource, width driver.Points) {
	attrs := textAttributes(text, s)
	s.addLineBreaks(l, attrs, width)
	pangoLayoutSetAttributes(l, attrs)
	pangoAttrListUnref(attrs)
}

// setTabStops puts l's tab stops every eight spaces of the text's own font, letter spacing included, as CSS does: Pango's default takes the font of the first span and leaves the spacing out. Pango repeats a lone stop.
func setTabStops(l uintptr, s *textSource) {
	stop := tabStop(l, s)
	if stop <= 0 {
		return
	}
	tabs := pangoTabArrayNew(1, 0)
	pangoTabArraySetTab(tabs, 0, 0 /* PANGO_TAB_LEFT */, stop)
	pangoLayoutSetTabs(l, tabs)
	pangoTabArrayFree(tabs)
}

// tabStop is how far apart setTabStops puts s's tab stops.
func tabStop(l uintptr, s *textSource) int32 {
	space := pangoLayoutNew(pangoLayoutGetContext(l))
	attrs := pangoAttrListNew()
	addStyle(attrs, " ", 0, 1, driver.TextStyle{Font: s.style.Font}, s.ui, nil, false, false)
	pangoLayoutSetAttributes(space, attrs)
	pangoAttrListUnref(attrs)
	pangoLayoutSetTextStr(space, " ")
	var width, height int32
	pangoLayoutGetSize(space, &width, &height)
	gObjectUnref(space)
	return 8 * (width + toPango(s.style.LetterSpacing))
}

// limitLines caps l at s.maxLines lines in all. Pango counts a negative
// height per paragraph, so a text of several paragraphs would keep that
// many lines of each; past the limit, a positive height ending halfway
// into the line after the last kept one cuts the layout as a whole, and
// Pango ellipsizes the last line that fits. It runs again whenever l's
// width changes, as the lines it keeps depend on it.
func limitLines(l uintptr, s *textSource) {
	n := int32(s.maxLines)
	pangoLayoutSetHeight(l, -n)
	if pangoLayoutGetLineCount(l) <= n {
		return
	}
	iter := pangoLayoutGetIter(l)
	defer pangoLayoutIterFree(iter)
	var ink, logical pangoRectangle
	for range n - 1 {
		pangoLayoutIterNextLine(iter)
	}
	pangoLayoutIterGetLineExtents(iter, &ink, &logical)
	pangoLayoutSetHeight(l, logical.Y+logical.Height+logical.Height/2)
}

// pangoWidth is the width Pango wraps and ellipsizes s at: none for a
// clipped line laid out whole, which its box cuts.
func (s *textSource) pangoWidth(width driver.Points) int32 {
	return pangoWrapWidth(width, s.clipsOneLine())
}

// placeholderLen is the length in bytes of an attachment's placeholder.
var placeholderLen = len(string(driver.AttachmentRune))

// hasKeepAll reports whether some of s is in a language whose words keep whole, which textReflow leaves to Pango.
func hasKeepAll(s *textSource) bool {
	if driver.KeepAllWords(s.style.Font.Language) {
		return true
	}
	for _, sp := range s.spans {
		if driver.KeepAllWords(sp.Style.Font.Language) {
			return true
		}
	}
	return false
}

// textAttributes returns the Pango attributes of text: the base style
// over all of it, then each span over its bytes, then the attachments'
// placeholders. A placeholder is a shape of the attachment's width that
// draws nothing: its logical rectangle is what its line reserves (the
// attachment's Extent), its ink the attachment, so its line grows where
// the attachment reaches past the font. Line heights leave placeholders
// out, as they would hold a line to them.
func textAttributes(text string, s *textSource) uintptr {
	var holes [][2]int
	for _, at := range s.atts {
		if at.Offset >= 0 && at.Offset+placeholderLen <= len(text) {
			holes = append(holes, [2]int{at.Offset, at.Offset + placeholderLen})
		}
	}
	list := pangoAttrListNew()
	baseKeepAll := driver.KeepAllWords(s.style.Font.Language)
	hasHidden := s.hasHidden()
	addStyle(list, text, 0, len(text), s.style, s.ui, holes, false, hasHidden)
	if s.maxLines != 1 {
		addNoHyphens(list, text)
	}
	for _, sp := range s.spans {
		addStyle(list, text, sp.Start, sp.End, sp.Style, s.ui, holes, baseKeepAll, hasHidden)
		if sp.Hidden {
			// Split PangoLayoutRun at hidden span boundaries without altering layout.
			start, end := min(max(sp.Start, 0), len(text)), min(max(sp.End, 0), len(text))
			if end > start {
				attr := pangoAttrForegroundAlphaNew(1)
				setAttributeRange(attr, uint32(start), uint32(end))
				pangoAttrListInsert(list, attr)
			}
		}
	}
	for i, at := range s.atts {
		if at.Offset < 0 || at.Offset+placeholderLen > len(text) {
			continue
		}
		top := at.Ascent(s.fonts[i])
		above, below := at.Extent(s.fonts[i])
		ink := pangoRectangle{0, -toPango(top), toPango(at.Size.Width), toPango(at.Size.Height)}
		logical := pangoRectangle{0, -toPango(above), toPango(at.Size.Width), toPango(above + below)}
		for _, attr := range []uintptr{
			pangoAttrShapeNew(&ink, &logical),
			// Lines are not drawn through an attachment.
			pangoAttrUnderlineNew(0),
			pangoAttrStrikethroughNew(0),
		} {
			setAttributeRange(attr, uint32(at.Offset), uint32(at.Offset+placeholderLen))
			pangoAttrListInsert(list, attr)
		}
	}
	return list
}

// addNoHyphens keeps Pango from drawing a hyphen the text does not have where it breaks a word wider than its box.
func addNoHyphens(list uintptr, text string) {
	for _, r := range unhyphenatedRanges(text) {
		attr := pangoAttrInsertHyphensNew(0)
		setAttributeRange(attr, uint32(r[0]), uint32(r[1]))
		pangoAttrListInsert(list, attr)
	}
}

// addStyle adds s's font, its system families in the UI font ui, and its color, spacing and decoration over start:end, clipped to text bytes. Its line height leaves out holes, which are in order. With skipDecorations, as for a text with hidden spans, Pango gets no underline or strikethrough and draw paints them itself, leaving out the hidden spans'.
func addStyle(list uintptr, text string, start, end int, s driver.TextStyle, ui string, holes [][2]int, undoKeepAll, skipDecorations bool) {
	start, end = min(max(start, 0), len(text)), min(max(end, 0), len(text))
	if end <= start {
		return
	}
	add := func(attr uintptr) {
		if attr == 0 {
			return
		}
		setAttributeRange(attr, uint32(start), uint32(end))
		pangoAttrListInsert(list, attr)
	}
	f := s.Font
	if f.Language != "" {
		add(pangoAttrLanguageNew(pangoLanguageFromString(cstr(f.Language))))
	}
	if driver.KeepAllWords(f.Language) {
		for _, r := range driver.KeepAllWordRanges(text[start:end]) {
			if attr := pangoAttrAllowBreaksNew(0); attr != 0 {
				setAttributeRange(attr, uint32(start+r[0]), uint32(start+r[1]))
				pangoAttrListInsert(list, attr)
			}
		}
	} else if undoKeepAll {
		add(pangoAttrAllowBreaksNew(1))
	}
	add(pangoAttrFamilyNew(cstr(pangoFamilies(f.Family, ui))))
	if f.Size > 0 {
		add(pangoAttrSizeNewAbsolute(toPango(f.Size)))
	}
	if f.Weight > 0 {
		add(pangoAttrWeightNew(int32(f.Weight)))
	}
	if f.Italic {
		add(pangoAttrStyleNew(pangoStyleItalic))
	}
	if vars := driver.FontPangoVariations(f); vars != "" {
		desc := pangoFontDescriptionNew()
		pangoFontDescriptionSetVariations(desc, cstr(vars))
		add(pangoAttrFontDescNew(desc))
		pangoFontDescriptionFree(desc)
	}
	if features := driver.FontPangoFeatures(f); features != "" {
		add(pangoAttrFontFeaturesNew(cstr(features)))
	}
	add(pangoAttrForegroundNew(rgb16(s.Color)))
	if s.LetterSpacing != 0 {
		add(pangoAttrLetterSpacingNew(int32(s.LetterSpacing * pangoScale)))
	}
	if s.BaselineShift != 0 {
		add(pangoAttrRiseNew(toPango(s.BaselineShift)))
	}
	if s.LineHeight > 0 && pangoAttrLineHeightAbsoluteNew != nil {
		from := start
		for _, h := range append(holes, [2]int{end, end}) {
			to := min(max(h[0], from), end)
			if to > from {
				attr := pangoAttrLineHeightAbsoluteNew(toPango(s.LineHeight))
				setAttributeRange(attr, uint32(from), uint32(to))
				pangoAttrListInsert(list, attr)
			}
			from = max(from, h[1])
		}
	}
	// placeDecorations owns underlines so their top clears descenders, plus strikes that need custom paint.
	if !skipDecorations && s.Decoration&driver.TextDecorationLineThrough != 0 && !drawsStrike(s) {
		add(pangoAttrStrikethroughNew(1))
		if s.DecorationColor != 0 {
			add(pangoAttrStrikethroughColorNew(rgb16(s.DecorationColor)))
		}
	}
}

// drawsStrike reports whether placeDecorations draws a custom strikethrough.
func drawsStrike(s driver.TextStyle) bool {
	return s.DecorationStyle > driver.DecorationSolid || s.DecorationThickness > 0
}

// rgb16 returns c's channels as Pango's 16-bit ones.
func rgb16(c driver.Color) (r, g, b uint16) {
	return uint16(c>>24&0xff) * 0x101, uint16(c>>16&0xff) * 0x101, uint16(c>>8&0xff) * 0x101
}

// setAttributeRange fills a PangoAttribute's byte range, the first three
// fields of its public struct.
func setAttributeRange(attr uintptr, start, end uint32) {
	*(*uint32)(unsafe.Add(cPointer(attr), 8)) = start
	*(*uint32)(unsafe.Add(cPointer(attr), 12)) = end
}

func (p *preparedText) measuredSize(w, h int32, maxExtent driver.Points, limit int32) driver.Size {
	sz := pangoMeasuredSize(w, h, maxExtent, limit)
	if p.style.WritingMode.IsVertical() {
		return driver.Size{Width: sz.Height, Height: sz.Width}
	}
	return sz
}

// measureLocked shapes and measures the text at width (or height for vertical
// text), in Pango units, keeping fractional points for the core to round up to
// a device pixel. Callers must be on the GTK main thread (windowed) or hold
// headlessPangoMu.
func (p *preparedText) measureLocked(width driver.Points) driver.Size {
	limit := pangoWrapWidth(width, false)
	if p.layout != 0 && p.hasMeasured && p.lastLimit == limit {
		return p.measuredSize(p.lastW, p.lastH, width, limit)
	}
	if p.layout != 0 && limit >= 0 && (p.reflowTried || p.hasMeasured) {
		if !p.reflowTried {
			p.reflowTried = true
			p.reflow = p.buildReflowLocked()
		}
		if p.reflow != nil {
			if lines, ok := p.reflow.wrap(limit, p.reflowLines); ok {
				p.reflowLines = lines
				p.reflowWidth = limit
				p.reflowValid = true
				p.reflowHits++
				var w, h int32
				for i := range lines {
					if lines[i].width > w {
						w = lines[i].width
					}
					h += lines[i].above + lines[i].below
				}
				p.lastLimit, p.lastW, p.lastH, p.hasMeasured = limit, w, h, true
				return p.measuredSize(w, h, width, limit)
			}
		}
	}
	p.reflowValid = false
	if p.layout == 0 {
		p.layout = newLayout(p.w.measureContextFor(p.style.RTL, p.style.WritingMode.IsVertical()), &p.textSource, width)
	} else {
		if p.breaksLines() {
			setAttributes(p.layout, p.text, &p.textSource, width)
		}
		pangoLayoutSetWidth(p.layout, p.pangoWidth(width))
		if p.ellipsizes() {
			limitLines(p.layout, &p.textSource)
		}
	}
	p.pangoShapes++
	alignRuns(p.layout, &p.textSource)
	var w, h int32
	if p.clipped() {
		w, h = p.clippedSize(limit)
	} else {
		pangoLayoutGetSize(p.layout, &w, &h)
	}
	if spaced := p.spacedWidth(limit); spaced > w {
		w = spaced
	}
	if indented := p.indentedWidth(limit); indented > w {
		w = indented
	}
	p.lastLimit, p.lastW, p.lastH, p.hasMeasured = limit, w, h, true
	return p.measuredSize(w, h, width, limit)
}

// indentedWidth returns, in Pango units, the width the measuring layout's lines take with the indent Pango gives the first line of each paragraph, which it leaves out of the layout's size but counts when it breaks lines. It is no wider than limit.
func (p *preparedText) indentedWidth(limit int32) int32 {
	if !(p.style.Indent > 0) {
		return 0
	}
	indent := p.indentUnits()
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	var need int32
	for n := 1; ; n++ {
		line := pangoLayoutIterGetLine(iter)
		from := min(int(*(*int32)(unsafe.Add(cPointer(line), 8))), len(p.text))
		var ink, logical pangoRectangle
		pangoLayoutIterGetLineExtents(iter, &ink, &logical)
		width := logical.Width
		if startsParagraph(p.text, from) {
			width += indent
		}
		need = max(need, width)
		if !p.nextLine(iter, n) {
			break
		}
	}
	return pangoSpacedWidth(need, limit)
}

// startsParagraph says whether the byte at i of text opens a paragraph, as Pango breaks them.
func startsParagraph(text string, i int) bool {
	if i <= 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(text[:i])
	return r == '\n' || r == '\r' || r == '\u2029'
}

// spacedWidth returns, in Pango units, the width at which the measuring layout breaks its lines as it has at limit: Pango leaves the letter spacing before a line's first cluster and after its last out of the line's width, but counts it when it breaks lines, so a text laid out again at its measured width would break once more (#489). A paragraph's first line takes the indent beside its spacing. It is no wider than limit, at which the lines already fit.
func (p *preparedText) spacedWidth(limit int32) int32 {
	if !p.letterSpaced() {
		return 0
	}
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	var need int32
	for n := 1; ; n++ {
		line := pangoLayoutIterGetLine(iter)
		from := int(*(*int32)(unsafe.Add(cPointer(line), 8)))
		to := min(from+int(*(*int32)(unsafe.Add(cPointer(line), 12))), len(p.text))
		if from < to {
			var ink, logical pangoRectangle
			pangoLayoutIterGetLineExtents(iter, &ink, &logical)
			_, last := utf8.DecodeLastRuneInString(p.text[from:to])
			before, _ := letterSpace(p.styleAt(from).LetterSpacing)
			_, after := letterSpace(p.styleAt(to - last).LetterSpacing)
			width := logical.Width + before + after
			if p.style.Indent > 0 && startsParagraph(p.text, from) {
				width += p.indentUnits()
			}
			need = max(need, width)
		}
		if !p.nextLine(iter, n) {
			break
		}
	}
	return pangoSpacedWidth(need, limit)
}

// letterSpaced reports whether any of the text has positive letter spacing.
func (p *preparedText) letterSpaced() bool {
	if p.text == "" {
		return false
	}
	if p.style.LetterSpacing > 0 {
		return true
	}
	for _, sp := range p.spans {
		if sp.Style.LetterSpacing > 0 {
			return true
		}
	}
	return false
}

// Measure implements core.PreparedText.
func (p *preparedText) Measure(maxWidth driver.Points) driver.Size {
	limit := pangoWrapWidth(maxWidth, false)
	if p.hasMeasured && p.lastLimit == limit {
		size := p.measuredSize(p.lastW, p.lastH, maxWidth, limit)
		p.width, p.height = size.Width, size.Height
		return size
	}
	var size driver.Size
	if !p.w.runPangoOp(textOpMeasure, func() {
		size = p.measureLocked(maxWidth)
	}) {
		return driver.Size{Width: p.width, Height: p.height}
	}
	p.width, p.height = size.Width, size.Height
	return size
}

func (l *textLayout) inlineLimit() driver.Points {
	if l.style.WritingMode.IsVertical() {
		return l.height
	}
	return l.width
}

// layoutLocked builds a textLayout at size on the GTK main thread (windowed)
// or under headlessPangoMu (windowless).
func (p *preparedText) layoutLocked(size driver.Size) *textLayout {
	src := p.textSource
	src.spans = append([]driver.TextSpan(nil), p.spans...)
	l := &textLayout{textSource: src, w: p.w, width: size.Width}
	if p.style.WritingMode.IsVertical() {
		measured := p.measureLocked(size.Height)
		l.width = max(size.Width, measured.Width)
		l.height = size.Height
		if l.height <= 0 {
			l.height = measured.Height
		}
		p.placeBackgrounds(l)
		p.placeDecorations(l)
		p.placeAttachments(l)
		p.placeLines(l)
		return l
	}
	// Measure once at the final width so layout and drawing agree on height.
	measured := p.measureLocked(size.Width)
	l.height = measured.Height
	limit := pangoWrapWidth(size.Width, false)
	if p.reflowValid && p.reflow != nil && p.reflowWidth == limit && !p.hasSpanBackgroundsOrDecorations() {
		p.layoutFromReflowLocked(l)
		return l
	}
	if p.reflowValid {
		// Backgrounds or decorations need Pango's wrapped layout line x-ranges.
		p.reflowValid = false
		pangoLayoutSetWidth(p.layout, limit)
		p.pangoShapes++
		alignRuns(p.layout, &p.textSource)
	}
	p.placeBackgrounds(l)
	p.placeDecorations(l)
	p.placeAttachments(l)
	p.placeLines(l)
	p.placeRuns(l)
	return l
}

// emptyLayout constructs a valid unpopulated textLayout matching the fallback
// Layout returns when a windowed surface closes or times out before execution.
func (p *preparedText) emptyLayout(size driver.Size) *textLayout {
	src := p.textSource
	src.spans = append([]driver.TextSpan(nil), p.spans...)
	w := p.w
	l := &textLayout{textSource: src, w: w, width: size.Width}
	l.carets.SetDetached(func() driver.CaretLayout { return l.caretLines(w) })
	return l
}

// Layout implements core.PreparedText.
func (p *preparedText) Layout(size driver.Size) driver.TextLayout {
	w := p.w
	var l *textLayout
	if !w.runPangoOp(textOpLayout, func() {
		l = p.layoutLocked(size)
	}) || l == nil {
		return p.emptyLayout(size)
	}
	// Detached: caretLines waits for the GTK main thread, which asks for
	// these lines itself while it draws a selection.
	l.carets.SetDetached(func() driver.CaretLayout { return l.caretLines(w) })
	return l
}

var _ driver.TextBatcher = (*window)(nil)

// MeasureBatch implements driver.TextBatcher by coalescing independent Pango
// measurements into bounded GTK main-thread dispatch slices (or one lock
// acquisition in windowless mode), preserving thread affinity, cancellation,
// wait-pump reentrancy, and per-surface MAIN work attribution.
func (w *window) MeasureBatch(reqs []driver.TextMeasureRequest) ([]driver.Size, int) {
	if len(reqs) == 0 {
		return nil, 0
	}
	out := make([]driver.Size, len(reqs))
	pending := make([]int, 0, len(reqs))
	for i, req := range reqs {
		p, ok := req.Prepared.(*preparedText)
		if !ok || p == nil || p.w != w {
			if req.Prepared != nil {
				out[i] = req.Prepared.Measure(req.MaxWidth)
			}
			continue
		}
		limit := pangoWrapWidth(req.MaxWidth, false)
		if p.hasMeasured && p.lastLimit == limit {
			size := p.measuredSize(p.lastW, p.lastH, req.MaxWidth, limit)
			p.width, p.height = size.Width, size.Height
			out[i] = size
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 {
		return out, len(reqs)
	}
	if w == nil || !w.windowed {
		headlessPangoMu.Lock()
		for _, idx := range pending {
			p := reqs[idx].Prepared.(*preparedText)
			size := p.measureLocked(reqs[idx].MaxWidth)
			p.width, p.height = size.Width, size.Height
			out[idx] = size
		}
		headlessPangoMu.Unlock()
		return out, len(reqs)
	}

	completedPending, _ := pangoDispatcher.runBatch(
		&w.textGate,
		textOpMeasure,
		pangoDispatchTimeout,
		len(pending),
		pangoBatchMaxOps,
		pangoBatchTimeBudget,
		func(start, limit int) textBatchSlice {
			buf := make([]driver.Size, limit)
			return textBatchSlice{
				step: func(i int) {
					idx := pending[i]
					p := reqs[idx].Prepared.(*preparedText)
					buf[i-start] = p.measureLocked(reqs[idx].MaxWidth)
				},
				commit: func(ran int) {
					for j := range ran {
						idx := pending[start+j]
						p := reqs[idx].Prepared.(*preparedText)
						sz := buf[j]
						p.width, p.height = sz.Width, sz.Height
						out[idx] = sz
					}
				},
			}
		},
	)
	if completedPending == len(pending) {
		return out, len(reqs)
	}
	return out, pending[completedPending]
}

// LayoutBatch implements driver.TextBatcher by coalescing independent Pango
// text layouts into bounded GTK main-thread dispatch slices (or one lock
// acquisition in windowless mode), preserving thread affinity, cancellation,
// ownership, wait-pump reentrancy, and per-surface MAIN work attribution.
func (w *window) LayoutBatch(reqs []driver.TextLayoutRequest) []driver.TextLayout {
	if len(reqs) == 0 {
		return nil
	}
	out := make([]driver.TextLayout, len(reqs))
	pending := make([]int, 0, len(reqs))
	for i, req := range reqs {
		p, ok := req.Prepared.(*preparedText)
		if !ok || p == nil || p.w != w {
			if req.Prepared != nil {
				out[i] = req.Prepared.Layout(req.Size)
			}
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 {
		return out
	}
	if w == nil || !w.windowed {
		headlessPangoMu.Lock()
		for _, idx := range pending {
			p := reqs[idx].Prepared.(*preparedText)
			l := p.layoutLocked(reqs[idx].Size)
			l.carets.SetDetached(func() driver.CaretLayout { return l.caretLines(w) })
			out[idx] = l
		}
		headlessPangoMu.Unlock()
		return out
	}

	completedPending, _ := pangoDispatcher.runBatch(
		&w.textGate,
		textOpLayout,
		pangoDispatchTimeout,
		len(pending),
		pangoBatchMaxOps,
		pangoBatchTimeBudget,
		func(start, limit int) textBatchSlice {
			buf := make([]*textLayout, limit)
			return textBatchSlice{
				step: func(i int) {
					idx := pending[i]
					p := reqs[idx].Prepared.(*preparedText)
					buf[i-start] = p.layoutLocked(reqs[idx].Size)
				},
				commit: func(ran int) {
					for j := range ran {
						idx := pending[start+j]
						l := buf[j]
						l.carets.SetDetached(func() driver.CaretLayout { return l.caretLines(w) })
						out[idx] = l
					}
				},
				discard: func(ran int) {
					for j := range ran {
						if buf[j] != nil {
							buf[j].Release()
						}
					}
				},
			}
		},
	)
	for i := completedPending; i < len(pending); i++ {
		idx := pending[i]
		p := reqs[idx].Prepared.(*preparedText)
		out[idx] = p.emptyLayout(reqs[idx].Size)
	}
	return out
}

// pangoDecorated reports whether Pango draws a strikethrough.
func (s *textSource) pangoDecorated() bool {
	has := func(st driver.TextStyle) bool {
		return st.Decoration&driver.TextDecorationLineThrough != 0 && !drawsStrike(st)
	}
	if has(s.style) {
		return true
	}
	for _, sp := range s.spans {
		if has(sp.Style) {
			return true
		}
	}
	return false
}

// placeRuns extracts the already-shaped glyph runs from p.layout on the engine
// thread so the main thread builds GskTextNode directly without re-shaping.
func (p *preparedText) placeRuns(l *textLayout) {
	if p.text == "" || p.hasHidden() || p.pangoDecorated() || p.clipped() {
		return
	}
	const pangoGlyphVisAttrMask = 0b11
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	for more := true; more; more = pangoLayoutIterNextRun(iter) != 0 {
		run := pangoLayoutIterGetRun(iter)
		if run == 0 {
			continue
		}
		gi := (*pangoGlyphItem)(cPointer(run))
		if gi.item == nil || gi.glyphs == nil || gi.glyphs.numGlyphs <= 0 || gi.glyphs.glyphs == nil {
			continue
		}
		offset, length := int(gi.item.offset), int(gi.item.length)
		ellipsis := gi.item.analysis.flags&pangoAnalysisIsEllipsis != 0
		if !ellipsis && p.isAttachment(offset, length) {
			continue
		}
		font := gi.item.analysis.font
		if font == 0 {
			continue
		}
		style := p.style
		if !ellipsis && len(p.spans) > 0 {
			style = p.styleAt(offset)
		}
		var (
			runFont uintptr
			desc    string
		)
		if p.w != nil && p.w.windowed {
			runFont = font
		} else {
			reqSize := style.Font.Size
			if reqSize <= 0 {
				reqSize = p.style.Font.Size
			}
			desc = p.w.fontDescriptionString(font, reqSize)
			if desc == "" {
				l.runs = nil
				return
			}
		}
		var logical pangoRectangle
		pangoLayoutIterGetRunExtents(iter, nil, &logical)
		logical.X += p.lineOffset(iter, l.width)
		baseline := runBaseline(iter)
		color := style.Color
		if color&0xff == 0 {
			continue
		}
		n := int(gi.glyphs.numGlyphs)
		src := unsafe.Slice(gi.glyphs.glyphs, n)
		var widthUnits int32
		for i := range src {
			widthUnits += src[i].geometry.width
		}
		basePt := float32(fromPango(baseline))
		if drawsNothing(src) {
			// A tab, whose advance GSK drops with its empty glyph: what
			// follows is a run of its own, placed past it.
			continue
		}
		// Pango splits CJK text into one run per character: coalesce
		// contiguous runs sharing font, color and baseline into one
		// GskTextNode.
		if k := len(l.runs); k > 0 {
			last := &l.runs[k-1]
			sameFont := (runFont != 0 && last.font == runFont) || (runFont == 0 && last.fontDesc == desc)
			if sameFont && last.color == color && last.baseline == basePt && last.endUnits == logical.X {
				start := len(last.glyphs)
				last.glyphs = slices.Grow(last.glyphs, n)[:start+n]
				for i := range src {
					g := src[i]
					g.attr &= pangoGlyphVisAttrMask
					last.glyphs[start+i] = g
				}
				last.endUnits = logical.X + widthUnits
				continue
			}
		}
		glyphs := make([]pangoGlyphInfo, n)
		for i := range src {
			g := src[i]
			g.attr &= pangoGlyphVisAttrMask
			glyphs[i] = g
		}
		if runFont != 0 {
			gObjectRef(runFont)
		}
		l.runs = append(l.runs, shapedRun{
			font:     runFont,
			fontDesc: desc,
			x:        float32(fromPango(logical.X)),
			baseline: basePt,
			endUnits: logical.X + widthUnits,
			color:    color,
			glyphs:   glyphs,
		})
	}
	l.runsBuilt = true
}

// drawsNothing reports whether glyphs are all Pango's empty glyph, as a tab's is.
func drawsNothing(glyphs []pangoGlyphInfo) bool {
	return !slices.ContainsFunc(glyphs, func(g pangoGlyphInfo) bool { return g.glyph != pangoGlyphEmpty })
}

// HitTest implements driver.TextHitTester.
func (l *textLayout) HitTest(p driver.Point) driver.Caret { return l.carets.HitTest(p) }

// CaretRect implements driver.TextHitTester.
func (l *textLayout) CaretRect(c driver.Caret) (driver.Bounds, bool) { return l.carets.CaretRect(c) }

// RangeRects implements driver.TextHitTester.
func (l *textLayout) RangeRects(start, end int, out []driver.Bounds) []driver.Bounds {
	from := len(out)
	out = l.carets.RangeRects(start, end, out)
	if !l.clipped() {
		return out
	}
	kept := out[:from]
	for _, r := range out[from:] {
		x0, x1 := l.shownRange(r.Origin.X, r.Origin.X+r.Size.Width)
		if r.Origin.X, r.Size.Width = x0, x1-x0; r.Size.Width > 0 {
			kept = append(kept, r)
		}
	}
	return kept
}

// caretLines reads where the lines' characters are from a PangoLayout of
// the text as the main thread draws it, dispatched onto the GTK main thread
// in windowed mode (or under headlessPangoMu in windowless mode) so either
// thread may ask safely.
func (l *textLayout) caretLines(w *window) driver.CaretLayout {
	var out driver.CaretLayout
	w.runPangoOp(textOpCaretLines, func() {
		out = l.caretLinesLocked(w)
	})
	return out
}

func (l *textLayout) caretLinesLocked(w *window) driver.CaretLayout {
	vertical := l.style.WritingMode.IsVertical()
	pl := pangoLayoutNew(w.measureContextFor(l.style.RTL, vertical))
	defer gObjectUnref(pl)
	applyLayout(pl, &l.textSource, l.inlineLimit(), true)
	alignRuns(pl, &l.textSource)
	text := l.text
	units := make([]int, len(text)+1) // UTF-16 offsets by byte offset
	for k, r := range text {
		n := 1
		if r >= 0x10000 {
			n = 2
		}
		for b := k + 1; b <= k+utf8.RuneLen(r) && b <= len(text); b++ {
			units[b] = units[k] + n
		}
	}
	unit := func(b int) int { return units[min(max(b, 0), len(text))] }

	// Read every Pango line shown, empty ones included, with the byte end its
	// clusters reach before its break is trimmed.
	lineCount := int(pangoLayoutGetLineCount(pl))
	out := make(driver.CaretLayout, 0, lineCount)
	lineTo := make([]int, 0, lineCount)
	lineAt := make(map[uintptr]int, lineCount)
	lines := pangoLayoutGetIter(pl)
	defer pangoLayoutIterFree(lines)
	for n := 1; ; n++ {
		at := pangoLayoutIterGetLine(lines)
		from := int(*(*int32)(unsafe.Add(cPointer(at), 8)))
		to := from + int(*(*int32)(unsafe.Add(cPointer(at), 12)))
		var ink, logical pangoRectangle
		pangoLayoutIterGetLineExtents(lines, &ink, &logical)
		logical.X += l.lineOffset(lines, l.inlineLimit())
		lineAt[at] = len(out)
		box := driver.Bounds{Origin: driver.Point{X: fromPango(logical.X), Y: fromPango(logical.Y)},
			Size: driver.Size{Width: fromPango(logical.Width), Height: fromPango(logical.Height)}}
		if vertical {
			box = driver.Bounds{Origin: driver.Point{X: l.width - fromPango(logical.Y+logical.Height), Y: fromPango(logical.X)},
				Size: driver.Size{Width: fromPango(logical.Height), Height: fromPango(logical.Width)}}
		}
		out = append(out, driver.CaretLine{Start: unit(from), End: unit(to), RTL: l.style.RTL && !vertical, Box: box})
		lineTo = append(lineTo, to)
		if !l.nextLine(lines, n) {
			break
		}
	}

	// The clusters come in visual order: each reaches to the next in
	// logical order, the last to its line's end.
	if text != "" {
		clusters := pangoLayoutGetIter(pl)
		defer pangoLayoutIterFree(clusters)
		for {
			at := pangoLayoutIterGetLine(clusters)
			k, shown := lineAt[at]
			if !shown {
				break
			}
			if pangoLayoutIterGetRun(clusters) != 0 {
				idx := pangoLayoutIterGetIndex(clusters)
				var ink, logical pangoRectangle
				pangoLayoutIterGetClusterExt(clusters, &ink, &logical)
				logical.X += l.lineOffset(clusters, l.width)
				var pos pangoRectangle
				pangoLayoutIndexToPos(pl, idx, &pos)
				cl := &out[k]
				cl.Clusters = append(cl.Clusters, driver.CaretCluster{Start: int(idx), End: lineTo[k],
					Left: fromPango(logical.X), Right: fromPango(logical.X + logical.Width), RTL: pos.Width < 0})
			}
			if pangoLayoutIterNextCluster(clusters) == 0 {
				break
			}
		}
	}
	for k := range out {
		cl := &out[k]
		cs := cl.Clusters
		slices.SortFunc(cs, func(a, b driver.CaretCluster) int { return a.Start - b.Start })
		for j := range cs {
			if j+1 < len(cs) {
				cs[j].End = cs[j+1].Start
			}
			end := pangoContentEnd(text, cs[j].Start, min(cs[j].End, len(text)))
			cs[j].Start, cs[j].End = unit(cs[j].Start), unit(end)
		}
		// The break itself takes no caret.
		for n := len(cs); n > 0 && cs[n-1].End <= cs[n-1].Start; n = len(cs) {
			cs = cs[:n-1]
		}
		cl.Clusters = cs
	}
	// Pango puts paragraph delimiters between its lines; close each line at
	// the next line's start so End includes the break, while a soft wrap or
	// U+2028 already ends there.
	closePangoCaretLines(out)
	return out
}

// placeLines lists the layout's lines for OnTextLayout, with the metrics
// of the font each starts in.
func (p *preparedText) placeLines(l *textLayout) {
	if p.text == "" {
		return
	}
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	vertical := p.style.WritingMode.IsVertical()
	inline := l.inlineLimit()
	for n := 1; ; n++ {
		line := pangoLayoutIterGetLine(iter)
		from := int(*(*int32)(unsafe.Add(cPointer(line), 8)))
		to := from + int(*(*int32)(unsafe.Add(cPointer(line), 12)))
		var ink, logical pangoRectangle
		pangoLayoutIterGetLineExtents(iter, &ink, &logical)
		logical.X += p.lineOffset(iter, inline)
		x0, x1 := l.shownRange(fromPango(logical.X), fromPango(logical.X+logical.Width))
		baseline := pangoLayoutIterGetBaseline(iter)
		font := p.styleAt(from).Font
		ext := p.w.fontExtentLocked(font, p.ui)
		box := driver.Bounds{Origin: driver.Point{X: x0, Y: fromPango(logical.Y)},
			Size: driver.Size{Width: x1 - x0, Height: fromPango(logical.Height)}}
		if vertical {
			box = driver.Bounds{Origin: driver.Point{X: l.width - fromPango(logical.Y+logical.Height), Y: x0},
				Size: driver.Size{Width: fromPango(logical.Height), Height: x1 - x0}}
		}
		l.lines = append(l.lines, driver.TextLine{Start: min(from, len(p.text)), End: min(to, len(p.text)),
			Bounds:   box,
			Ascender: fromPango(baseline - logical.Y), Descender: fromPango(logical.Y + logical.Height - baseline),
			CapHeight: p.w.capHeightLocked(font, p.ui), XHeight: ext.XHeight})
		if !p.nextLine(iter, n) {
			break
		}
	}
}

// TextLines implements core.LineLayout.
func (l *textLayout) TextLines() []driver.TextLine { return l.lines }

// capHeightLocked returns the height of f's capitals, from the ink of an "H", its system families in the UI font ui.
func (w *window) capHeightLocked(f driver.Font, ui string) driver.Points {
	key := fontKey{driver.FontKeyOf(f), ui}
	if h, ok := w.capHeights[key]; ok {
		return h
	}
	l := pangoLayoutNew(w.measureContext(false))
	attrs := pangoAttrListNew()
	addStyle(attrs, "H", 0, 1, driver.TextStyle{Font: f}, ui, nil, false, false)
	pangoLayoutSetAttributes(l, attrs)
	pangoAttrListUnref(attrs)
	pangoLayoutSetText(l, cstr("H"), 1)
	var ink, logical pangoRectangle
	pangoLayoutGetExtents(l, &ink, &logical)
	h := fromPango(pangoLayoutGetBaseline(l) - ink.Y)
	gObjectUnref(l)
	remember(&w.capHeights, key, h)
	return h
}

// blank reports whether c is a space or a line break, which a line's
// end hangs and a span's background leaves out.
func blank(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' }

// placeBackgrounds puts a box per line behind each span with a background, within its font's ascent and descent.
func (p *preparedText) placeBackgrounds(l *textLayout) {
	has := false
	for _, sp := range p.spans {
		has = has || !sp.Hidden && sp.Background.Color&0xff != 0
	}
	if !has || p.text == "" {
		return
	}
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	for n := 1; ; n++ {
		line := pangoLayoutIterGetLine(iter)
		from := int(*(*int32)(unsafe.Add(cPointer(line), 8)))
		to := from + int(*(*int32)(unsafe.Add(cPointer(line), 12)))
		baseline := fromPango(pangoLayoutIterGetBaseline(iter))
		offset := p.lineOffset(iter, l.inlineLimit())
		for _, sp := range p.spans {
			bg := sp.Background
			if sp.Hidden || bg.Color&0xff == 0 {
				continue
			}
			a, b := max(sp.Start, from), min(sp.End, to, len(p.text))
			for b > a && blank(p.text[b-1]) {
				b--
			}
			if a >= b {
				continue
			}
			font := p.w.fontExtentLocked(sp.Style.Font, p.ui)
			top, bottom := bg.VerticalBounds(font.Ascent + font.Descent)
			h := float64(bottom - top)
			if h <= 0 {
				continue
			}
			var ranges uintptr
			var n int32
			pangoLayoutLineGetXRanges(line, int32(a), int32(b), &ranges, &n)
			if ranges == 0 {
				continue
			}
			xs := unsafe.Slice((*int32)(cPointer(ranges)), 2*n)
			for i := range int(n) {
				x0, x1 := l.shownRange(fromPango(xs[2*i]+offset), fromPango(xs[2*i+1]+offset))
				if x1 <= x0 {
					continue
				}
				rx, ry, rw, rh := float64(x0), float64(baseline-sp.Style.BaselineShift-font.Ascent+top), float64(x1-x0), h
				if p.style.WritingMode.IsVertical() {
					rx, ry, rw, rh = float64(l.width)-(ry+rh), rx, rh, rw
				}
				l.under = append(l.under, rect{x: rx, y: ry,
					w: rw, h: rh, r: max(0, min(float64(bg.Radius), min(rw, rh)/2))})
				l.underColors = append(l.underColors, bg.Color)
			}
			gFree(ranges)
		}
		if !p.nextLine(iter, n) {
			break
		}
	}
}

// lineMetrics are where a font puts its decoration lines: each line's
// top above the baseline, and its thickness.
type lineMetrics struct {
	underline, underlineThickness driver.Points
	strike, strikeThickness       driver.Points
}

// fontLinesLocked returns f's decoration lines, its system families in the UI font ui.
func (w *window) fontLinesLocked(f driver.Font, ui string) lineMetrics {
	key := fontKey{driver.FontKeyOf(f), ui}
	if m, ok := w.lineMetrics[key]; ok {
		return m
	}
	desc := fontDescription(f, ui)
	metrics := pangoContextGetMetrics(w.measureContext(false), desc, 0)
	pangoFontDescriptionFree(desc)
	m := lineMetrics{
		underline: fromPango(pangoFontMetricsUnderlinePos(metrics)), underlineThickness: fromPango(pangoFontMetricsUnderlineThick(metrics)),
		strike: fromPango(pangoFontMetricsStrikePos(metrics)), strikeThickness: fromPango(pangoFontMetricsStrikeThick(metrics)),
	}
	pangoFontMetricsUnref(metrics)
	remember(&w.lineMetrics, key, m)
	return m
}

// decorationLine is a decoration line placed in the content box: its
// box's top left, width and thickness.
type decorationLine struct {
	x, y, w, t float64
	// wholeX and wholeW bound the line its dashes are laid out over, when a
	// span's text in several fonts makes one line; zero draws its own.
	wholeX, wholeW float64
	color          driver.Color
	style          driver.TextDecorationStyle
}

// placeDecorations draws underlines and custom strikethroughs, including all visible strokes in text with hidden spans.
func (p *preparedText) placeDecorations(l *textLayout) {
	type run struct {
		start, end int
		style      driver.TextStyle
	}
	hasHidden := p.hasHidden()
	var runs []run
	at := 0
	for _, sp := range p.spans {
		start, end := min(max(sp.Start, at), len(p.text)), min(max(sp.End, at), len(p.text))
		if start > at {
			runs = append(runs, run{at, start, p.style})
		}
		if !sp.Hidden && end > start {
			runs = append(runs, run{start, end, sp.Style})
		}
		at = max(at, end)
	}
	if at < len(p.text) {
		runs = append(runs, run{at, len(p.text), p.style})
	}
	runs = slices.DeleteFunc(runs, func(r run) bool {
		d := r.style.Decoration
		return !(d&driver.TextDecorationUnderline != 0 ||
			d&driver.TextDecorationLineThrough != 0 && (hasHidden || drawsStrike(r.style)))
	})
	if len(runs) == 0 || p.text == "" {
		return
	}
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	for n := 1; ; n++ {
		line := pangoLayoutIterGetLine(iter)
		from := int(*(*int32)(unsafe.Add(cPointer(line), 8)))
		to := from + int(*(*int32)(unsafe.Add(cPointer(line), 12)))
		baseline := float64(fromPango(pangoLayoutIterGetBaseline(iter)))
		fonts := lineRunDescents(line)
		offset := p.lineOffset(iter, l.inlineLimit())
		var pieces []decoPiece
		for ri, r := range runs {
			a, b := max(r.start, from), min(r.end, to, len(p.text))
			for b > a && blank(p.text[b-1]) {
				b--
			}
			if a >= b {
				continue
			}
			st := r.style
			m := p.w.fontLinesLocked(st.Font, p.ui)
			color := st.Color
			if st.DecorationColor != 0 {
				color = st.DecorationColor
			}
			var placed []decorationLine
			thick := func(font driver.Points) float64 {
				if st.DecorationThickness > 0 {
					return float64(st.DecorationThickness)
				}
				return float64(max(font, 1))
			}
			runBaseline := baseline - float64(st.BaselineShift)
			if st.Decoration&driver.TextDecorationUnderline != 0 {
				t := thick(m.underlineThickness)
				descent := runsDescent(fonts, a, b, p.w.fontExtentLocked(st.Font, p.ui).Descent)
				top := runBaseline + st.UnderlineTop(-float64(m.underline), t, float64(descent))
				placed = append(placed, decorationLine{y: top, t: t, color: color, style: st.DecorationStyle})
			}
			if st.Decoration&driver.TextDecorationLineThrough != 0 && (hasHidden || drawsStrike(st)) {
				t := thick(m.strikeThickness)
				// The font's line stays centered where it was.
				top := runBaseline - float64(m.strike) + float64(max(m.strikeThickness, 1))/2 - t/2
				placed = append(placed, decorationLine{y: top, t: t, color: color, style: st.DecorationStyle})
			}
			var ranges uintptr
			var n int32
			pangoLayoutLineGetXRanges(line, int32(a), int32(b), &ranges, &n)
			if ranges == 0 {
				continue
			}
			xs := unsafe.Slice((*int32)(cPointer(ranges)), 2*n)
			for i := range int(n) {
				left, right := l.shownRange(fromPango(xs[2*i]+offset), fromPango(xs[2*i+1]+offset))
				x0, x1 := float64(left), float64(right)
				if x1 <= x0 {
					continue
				}
				for _, d := range placed {
					d.x, d.w = x0, x1-x0
					pieces = append(pieces, decoPiece{d, ri})
				}
			}
			gFree(ranges)
		}
		l.appendDecorations(pieces)
		if !p.nextLine(iter, n) {
			break
		}
	}
}

// bounds returns the area d paints in the content box, with room for
// double lines, waves, zigzags and antialiasing.
func (d decorationLine) bounds() (x0, y0, x1, y1 float64) {
	pad := 0.0
	hpad := 1.0
	switch d.style {
	case driver.DecorationDouble:
		pad = d.t
	case driver.DecorationWavy:
		amp, _ := driver.DecorationWaveMetrics(driver.DecorationWavy, d.t)
		pad = amp
		hpad = max(d.t/2, 1) + 1
	case driver.DecorationZigzag:
		amp, _ := driver.DecorationWaveMetrics(driver.DecorationZigzag, d.t)
		// Extra 0.25*t covers the 90° miter tip (t*(sqrt(2)-1)/2 ≈ 0.207*t).
		pad = amp + 0.25*d.t
		hpad = max(d.t/2, 1) + 1
	}
	return d.x - hpad, d.y - pad - 1, d.x + d.w + hpad, d.y + d.t + pad + 1
}

// decorationBounds returns the whole-point box covering l's drawn
// decoration lines when placed at x, y, or false when there are none.
func (l *textLayout) decorationBounds(x, y driver.Points) (grapheneRect, bool) {
	if len(l.over) == 0 {
		return grapheneRect{}, false
	}
	ox, oy := float64(x), float64(y)
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	vertical := l.style.WritingMode.IsVertical()
	w := float64(l.width)
	for _, d := range l.over {
		a, b, c, e := d.bounds()
		if vertical {
			a, b, c, e = w-e, a, w-b, c
		}
		x0, y0 = min(x0, ox+a), min(y0, oy+b)
		x1, y1 = max(x1, ox+c), max(y1, oy+e)
	}
	x0, y0 = math.Floor(x0), math.Floor(y0)
	x1, y1 = math.Ceil(x1), math.Ceil(y1)
	return grapheneRect{float32(x0), float32(y0), float32(x1 - x0), float32(y1 - y0)}, true
}

// contentBounds returns the Cairo node bounds holding l's glyphs, span
// backgrounds and decoration lines when placed at x, y inside a view of
// size width by height.
func (l *textLayout) contentBounds(x, y, width, height float32) grapheneRect {
	x0 := float64(min(0, x) - textOverhang)
	y0 := float64(min(0, y) - textOverhang)
	x1 := float64(max(width, x+float32(l.width)) + textOverhang)
	y1 := float64(max(height, y+float32(l.height)) + textOverhang)
	ox, oy := float64(x), float64(y)
	for _, r := range l.under {
		x0, y0 = min(x0, ox+r.x-1), min(y0, oy+r.y-1)
		x1, y1 = max(x1, ox+r.x+r.w+1), max(y1, oy+r.y+r.h+1)
	}
	if dec, ok := l.decorationBounds(driver.Points(x), driver.Points(y)); ok {
		x0, y0 = min(x0, float64(dec.x)), min(y0, float64(dec.y))
		x1, y1 = max(x1, float64(dec.x+dec.w)), max(y1, float64(dec.y+dec.h))
	}
	x0, y0 = math.Floor(x0), math.Floor(y0)
	x1, y1 = math.Ceil(x1), math.Ceil(y1)
	return grapheneRect{float32(x0), float32(y0), float32(x1 - x0), float32(y1 - y0)}
}

// draw draws the line with the content box's top left at x, y: a box,
// two boxes a thickness apart, or a dotted, dashed, wavy or zigzag
// stroke along its middle.
func (d decorationLine) draw(cr uintptr, x, y float64) {
	x0, top, t := x+d.x, y+d.y, d.t
	x1, mid := x0+d.w, top+t/2
	cairoSave(cr)
	setColor(cr, d.color)
	switch d.style {
	case driver.DecorationDouble:
		cairoRectangle(cr, x0, top-t, d.w, t)
		cairoRectangle(cr, x0, top+t, d.w, t)
		cairoFill(cr)
	case driver.DecorationDotted, driver.DecorationDashed:
		dash := [2]float64{t, t}
		phase := 0.0
		if d.style == driver.DecorationDashed {
			whole, left := d.w, d.x
			if d.wholeW > 0 {
				whole, left = d.wholeW, d.wholeX
			}
			dash[0], dash[1] = driver.DecorationDashes(whole, t)
			phase = d.x - left
		}
		cairoSetLineWidth(cr, t)
		cairoSetDash(cr, &dash[0], 2, phase)
		cairoMoveTo(cr, x0, mid)
		cairoLineTo(cr, x1, mid)
		cairoStroke(cr)
	case driver.DecorationWavy:
		segs := driver.DecorationWavySegments(x0, x1, mid, t)
		if len(segs) > 0 {
			cairoSetLineWidth(cr, t)
			cairoSetLineCap(cr, int32(driver.CapButt))
			cairoSetLineJoin(cr, int32(driver.JoinMiter))
			cx, cy := x0, mid
			cairoMoveTo(cr, cx, cy)
			for _, s := range segs {
				// Degree-elevate the quadratic Bézier (cx,cy)-(s.CX,s.CY)-(s.X,s.Y) to cubic.
				c1x, c1y := cx+2*(s.CX-cx)/3, cy+2*(s.CY-cy)/3
				c2x, c2y := s.X+2*(s.CX-s.X)/3, s.Y+2*(s.CY-s.Y)/3
				cairoCurveTo(cr, c1x, c1y, c2x, c2y, s.X, s.Y)
				cx, cy = s.X, s.Y
			}
			cairoStroke(cr)
		}
	case driver.DecorationZigzag:
		pts := driver.DecorationZigzagPoints(x0, x1, mid, t)
		if len(pts) >= 2 {
			cairoSetLineWidth(cr, t)
			cairoSetLineCap(cr, int32(driver.CapButt))
			cairoSetLineJoin(cr, int32(driver.JoinMiter))
			cairoMoveTo(cr, pts[0][0], pts[0][1])
			for _, p := range pts[1:] {
				cairoLineTo(cr, p[0], p[1])
			}
			cairoStroke(cr)
		}
	default:
		cairoRectangle(cr, x0, top, d.w, t)
		cairoFill(cr)
	}
	cairoRestore(cr)
}

// placeAttachments finds each attachment's placeholder among the
// layout's runs: its top is its ascent above the baseline. One that is
// not a run of its own was cut off by the line limit or the ellipsis.
func (p *preparedText) placeAttachments(l *textLayout) {
	if len(p.atts) == 0 {
		return
	}
	l.attachments = make([]attachmentBox, len(p.atts))
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	for {
		if p.clipped() {
			var ink, logical pangoRectangle
			pangoLayoutIterGetLineExtents(iter, &ink, &logical)
			if fromPango(logical.Y) >= l.height {
				break
			}
		}
		if run := pangoLayoutIterGetRun(iter); run != 0 {
			item := *(**pangoItem)(cPointer(run))
			if item.analysis.flags&pangoAnalysisIsEllipsis != 0 {
				if pangoLayoutIterNextRun(iter) == 0 {
					break
				}
				continue
			}
			offset := int(item.offset)
			length := int(item.length)
			for i, at := range p.atts {
				if at.Offset != offset || length != placeholderLen {
					continue
				}
				var logical pangoRectangle
				pangoLayoutIterGetRunExtents(iter, nil, &logical)
				logical.X += p.lineOffset(iter, l.width)
				top := fromPango(pangoLayoutIterGetBaseline(iter)) - at.Ascent(p.fonts[i])
				l.attachments[i] = attachmentBox{shown: true, box: driver.Bounds{
					Origin: driver.Point{X: fromPango(logical.X), Y: top}, Size: at.Size}}
			}
		}
		if pangoLayoutIterNextRun(iter) == 0 {
			break
		}
	}
}

// Attachment implements core.AttachmentLayout.
func (l *textLayout) Attachment(i int) (driver.Bounds, bool) {
	if i < 0 || i >= len(l.attachments) {
		return driver.Bounds{}, false
	}
	return l.attachments[i].box, l.attachments[i].shown
}

// Release implements core.PreparedText.
func (p *preparedText) Release() {
	if p.reflow != nil {
		reflow := p.reflow
		p.reflow = nil
		p.reflowLines = nil
		p.reflowValid = false
		reflow.release(p.w)
	}
	if p.layout != 0 {
		layout := p.layout
		p.layout = 0
		p.hasMeasured = false
		p.w.deferRelease(pangoRelease{kind: releaseGObject, ptr: layout})
	}
}

// ensure makes the PangoLayout the main thread draws, once, within cr.
func (l *textLayout) ensure(cr uintptr) {
	if l.layout == 0 {
		l.layout = pangoCairoCreateLayout(cr)
		applyLayout(l.layout, &l.textSource, l.inlineLimit(), true)
	}
	pangoCairoUpdateLayout(cr, l.layout)
	alignRuns(l.layout, &l.textSource)
}

// snapshotBackgrounds paints the span boxes before the selection.
func (l *textLayout) snapshotBackgrounds(snap uintptr, x, y driver.Points, tint *driver.Color) {
	for i, r := range l.under {
		c := l.underColors[i]
		if tint != nil {
			c = tint.Faded(float32(c&0xff) / 255)
		}
		rr := roundedRect(float32(r.x)+float32(x), float32(r.y)+float32(y), float32(r.w), float32(r.h), float32(r.r))
		fillRounded(snap, &rr, c)
	}
}

// mainFonts caches main-thread PangoFont objects loaded from GTK's default
// PangoCairoFontMap by font description string, plus one reusable
// PangoGlyphString for building GskTextNode without per-run C allocations.
var mainFonts struct {
	context  uintptr
	fontMap  uintptr
	fonts    map[string]uintptr
	glyphStr uintptr
}

func mainFont(desc string) uintptr {
	if mainFonts.fonts != nil {
		if f, ok := mainFonts.fonts[desc]; ok {
			return f
		}
	}
	if mainFonts.fontMap == 0 {
		if onGtkThread() {
			if fm := pangoCairoFontMapGetDefault(); fm != 0 {
				gObjectRef(fm)
				mainFonts.fontMap = fm
			}
		} else {
			mainFonts.fontMap = pangoCairoFontMapNew()
		}
		if mainFonts.fontMap == 0 {
			return 0
		}
	}
	if mainFonts.context == 0 {
		mainFonts.context = pangoFontMapCreateContext(mainFonts.fontMap)
		if mainFonts.context == 0 {
			return 0
		}
	}
	if mainFonts.fonts == nil {
		mainFonts.fonts = map[string]uintptr{}
	} else if len(mainFonts.fonts) >= maxFontMetrics {
		for _, f := range mainFonts.fonts {
			if f != 0 {
				gObjectUnref(f)
			}
		}
		clear(mainFonts.fonts)
	}
	d := pangoFontDescriptionFromString(cstr(desc))
	if d == 0 {
		return 0
	}
	f := pangoFontMapLoadFont(mainFonts.fontMap, mainFonts.context, d)
	pangoFontDescriptionFree(d)
	mainFonts.fonts[desc] = f
	return f
}

func clearMainFonts() {
	for _, f := range mainFonts.fonts {
		if f != 0 {
			gObjectUnref(f)
		}
	}
	clear(mainFonts.fonts)
	if mainFonts.context != 0 {
		gObjectUnref(mainFonts.context)
		mainFonts.context = 0
	}
	if mainFonts.fontMap != 0 {
		gObjectUnref(mainFonts.fontMap)
		mainFonts.fontMap = 0
	}
}

// buildDirectNode constructs a cached GskRenderNode directly from the engine
// thread's shaped glyph runs via gsk_text_node_new, avoiding Pango/HarfBuzz
// re-shaping on the GTK main thread and snapping glyphs to whole device pixels.
func (l *textLayout) buildDirectNode(x, y driver.Points, scale float32) (uintptr, bool) {
	if !l.runsBuilt {
		return 0, false
	}
	if len(l.runs) == 0 && len(l.over) == 0 {
		return 0, true
	}
	fx, fy := float32(x), float32(y)
	if len(l.runs) == 1 && len(l.over) == 0 {
		run := &l.runs[0]
		font := run.font
		if font == 0 {
			font = mainFont(run.fontDesc)
		}
		if font == 0 {
			return 0, false
		}
		gs, origin := fillScratchGlyphStringSnapped(fx+run.x, run.glyphs, scale)
		c := rgba(run.color)
		pt := graphenePoint{origin, fy + run.baseline}
		return gskTextNodeNew(font, gs, &c, &pt), true
	}
	snap := gtkSnapshotNew()
	for i := range l.runs {
		run := &l.runs[i]
		font := run.font
		if font == 0 {
			font = mainFont(run.fontDesc)
		}
		if font == 0 {
			if n := gtkSnapshotFreeToNode(snap); n != 0 {
				gskRenderNodeUnref(n)
			}
			return 0, false
		}
		gs, origin := fillScratchGlyphStringSnapped(fx+run.x, run.glyphs, scale)
		c := rgba(run.color)
		pt := graphenePoint{origin, fy + run.baseline}
		if n := gskTextNodeNew(font, gs, &c, &pt); n != 0 {
			gtkSnapshotAppendNode(snap, n)
			gskRenderNodeUnref(n)
		}
	}
	if bounds, ok := l.decorationBounds(x, y); ok {
		cr := gtkSnapshotAppendCairo(snap, &bounds)
		for _, d := range l.over {
			d.draw(cr, float64(x), float64(y))
		}
		cairoDestroy(cr)
	}
	return gtkSnapshotFreeToNode(snap), true
}

// buildLayoutNode builds a cached GskRenderNode via a main-thread PangoLayout
// for cases the direct shaped-run path leaves to Pango (clipped ellipsis,
// hidden spans, Pango-drawn decorations, or missing font fallback).
func (l *textLayout) buildLayoutNode(x, y driver.Points) uintptr {
	snap := gtkSnapshotNew()
	l.appendGlyphs(snap, x, y)
	// The lines shown keep their decorations whole: an underline below the
	// last one's descenders reaches past the clip.
	if bounds, ok := l.decorationBounds(x, y); ok {
		cr := gtkSnapshotAppendCairo(snap, &bounds)
		l.drawDecorations(cr, x, y)
		cairoDestroy(cr)
	}
	return gtkSnapshotFreeToNode(snap)
}

func (l *textLayout) drawDecorations(cr uintptr, x, y driver.Points) {
	if l.style.WritingMode.IsVertical() {
		cairoSave(cr)
		cairoTranslate(cr, float64(x+l.width), float64(y))
		cairoRotate(cr, math.Pi/2)
		for _, d := range l.over {
			d.draw(cr, 0, 0)
		}
		cairoRestore(cr)
		return
	}
	for _, d := range l.over {
		d.draw(cr, float64(x), float64(y))
	}
}

// appendGlyphs appends the glyphs of l's PangoLayout to snap with their top left at x, y, cut at the box of a clipped text.
func (l *textLayout) appendGlyphs(snap uintptr, x, y driver.Points) {
	l.ensure(scratchCairo())
	if l.clipped() {
		box := grapheneRect{float32(x), float32(y), float32(l.width), float32(l.height)}
		gtkSnapshotPushClip(snap, &box)
		defer gtkSnapshotPop(snap)
	}
	if l.hasHidden() || l.placesLines() || l.style.WritingMode.IsVertical() {
		// Draw through Cairo what GTK would not draw as the text is: hidden runs, vertical gravity, or lines that belong elsewhere than Pango has them.
		bounds := l.contentBounds(float32(x), float32(y), float32(l.width), float32(l.height))
		cr := gtkSnapshotAppendCairo(snap, &bounds)
		l.drawGlyphs(cr, x, y)
		cairoDestroy(cr)
		return
	}
	if x != 0 || y != 0 {
		gtkSnapshotSave(snap)
		defer gtkSnapshotRestore(snap)
		pt := graphenePoint{float32(x), float32(y)}
		gtkSnapshotTranslate(snap, &pt)
	}
	// Every span sets its color; this is what none would.
	black := gdkRGBA{a: 1}
	gtkSnapshotAppendLayout(snap, l.layout, &black)
}

// maskStyle returns st opaque black without decorations, for glyph coverage.
func maskStyle(st driver.TextStyle) driver.TextStyle {
	st.Color = 0x000000ff
	st.Decoration = 0
	st.DecorationColor = 0
	st.DecorationStyle = 0
	st.DecorationThickness = 0
	return st
}

// maskNode returns the render node of l's visible glyphs in opaque colors,
// the alpha mask of backgroundClip: text, drawn at x, y and cached until
// release.
func (l *textLayout) maskNode(x, y driver.Points) uintptr {
	if l.maskReady && l.maskX == x && l.maskY == y {
		return l.mask
	}
	if l.mask != 0 {
		gskRenderNodeUnref(l.mask)
		l.mask = 0
	}
	src := l.textSource
	src.shadow = driver.TextShadow{}
	src.style = maskStyle(src.style)
	if len(src.spans) > 0 {
		src.spans = append([]driver.TextSpan(nil), src.spans...)
		for i := range src.spans {
			src.spans[i].Style = maskStyle(src.spans[i].Style)
		}
	}
	ml := &textLayout{textSource: src, width: l.width, height: l.height}
	snap := gtkSnapshotNew()
	ml.appendGlyphs(snap, x, y)
	node := boundInk(gtkSnapshotFreeToNode(snap), 1, inkNodes.Add(1))
	gObjectUnref(ml.layout)
	l.mask, l.maskX, l.maskY, l.maskReady = node, x, y, true
	return node
}

// snapshotClippedBackground paints the view's background color and
// gradients (the first on top) inside the glyphs of l, at content origin
// x, y, over a width by height view box.
func (l *textLayout) snapshotClippedBackground(snap uintptr, x, y driver.Points, width, height float32, bg driver.Color, gradients []driver.GradientPaint) {
	if width <= 0 || height <= 0 || (bg&0xff == 0 && len(gradients) == 0) {
		return
	}
	mask := l.maskNode(x, y)
	if mask == 0 {
		return
	}
	gtkSnapshotPushMask(snap, maskAlpha)
	gtkSnapshotAppendNode(snap, mask)
	gtkSnapshotPop(snap)
	if bg&0xff != 0 {
		c := rgba(bg)
		box := grapheneRect{0, 0, width, height}
		gtkSnapshotAppendColor(snap, &c, &box)
	}
	for i := len(gradients) - 1; i >= 0; i-- {
		appendGradient(snap, &gradients[i], width, height)
	}
	gtkSnapshotPop(snap)
}

// inkReach is how far, in device pixels, glyphs may be drawn past the bounds GTK gives their text node: FreeType's light hinting stretches a glyph by up to two pixels, and GSK moves a hinted font's baseline to the nearest whole one.
const inkReach = 3

// inkNodes counts the text layouts' nodes, each of which takes a box of its own (boundInk).
var inkNodes atomic.Uint32

// boundInk returns node, a text's glyphs, which it takes, over a clear box reaching as far as their ink may at display scale. Texts that look different need a different id.
//
// gsk_text_node_new bounds a text by its unhinted ink (GTK before 4.20 adds a pixel), while GSK draws hinted glyphs. It repaints what changed between two frames by the nodes' bounds, and sizes the image it draws a shadowed or tinted text into by them: the row past them of a text that changed stayed on screen (#7744), or was cut off. GSK repaints a color node whole when its color changed, so the box's color holds id, as the old and the new text may have the same bounds.
func boundInk(node uintptr, scale float32, id uint32) uintptr {
	if node == 0 {
		return 0
	}
	var box grapheneRect
	gskRenderNodeGetBounds(node, &box)
	reach := inkReach / scale
	box.x, box.y, box.w, box.h = box.x-reach, box.y-reach, box.w+2*reach, box.h+2*reach
	snap := gtkSnapshotNew()
	gtkSnapshotAppendColor(snap, &gdkRGBA{r: float32(id&0xffff) / 0xffff, g: float32(id>>16) / 0xffff}, &box)
	gtkSnapshotAppendNode(snap, node)
	gskRenderNodeUnref(node)
	return gtkSnapshotFreeToNode(snap)
}

// snapshot appends the glyphs with their top-left at x, y to snap from l's
// cached GskRenderNode: direct GskTextNodes built from the engine thread's
// shaped runs on the common path (avoiding main-thread Pango re-shaping), or a
// cached PangoLayout node for clipped ellipsis, hidden spans and Pango-drawn
// decorations. snapshotBackgrounds paints the spans' backgrounds first.
func (l *textLayout) snapshot(snap uintptr, x, y driver.Points, scale float32) {
	if scale <= 0 {
		scale = 1
	}
	if !l.nodeReady || l.nodeX != x || l.nodeY != y || l.nodeScale != scale {
		if l.node != 0 {
			gskRenderNodeUnref(l.node)
			l.node = 0
		}
		node, ok := l.buildDirectNode(x, y, scale)
		if !ok {
			node = l.buildLayoutNode(x, y)
		}
		node = boundInk(node, scale, inkNodes.Add(1))
		l.node, l.nodeReady, l.nodeX, l.nodeY, l.nodeScale = node, true, x, y, scale
	}
	if l.node != 0 {
		gtkSnapshotAppendNode(snap, l.node)
	}
}

// scratch is the Cairo context the main thread makes and updates text
// layouts with outside a drawing: an image's, as the nodes' were.
var scratch uintptr

func scratchCairo() uintptr {
	if scratch == 0 {
		scratch = cairoCreate(cairoImageSurfaceCreate(0, 1, 1))
	}
	return scratch
}

// drawBackgrounds paints the span boxes into a Cairo target.
func (l *textLayout) drawBackgrounds(cr uintptr, x, y driver.Points) {
	for i, r := range l.under {
		r.x += float64(x)
		r.y += float64(y)
		setColor(cr, l.underColors[i])
		roundRect(cr, r)
		cairoFill(cr)
	}
}

// draw paints the glyphs and their decorations at x, y.
func (l *textLayout) draw(cr uintptr, x, y driver.Points) {
	l.ensure(cr)
	clip := l.clipped()
	if clip {
		cairoSave(cr)
		cairoRectangle(cr, float64(x), float64(y), float64(l.width), float64(l.height))
		cairoClip(cr)
	}
	l.drawGlyphs(cr, x, y)
	if clip {
		cairoRestore(cr)
	}
	// The lines shown keep their decorations whole.
	l.drawDecorations(cr, x, y)
}

// drawGlyphs draws the glyphs of l's PangoLayout into cr, without the decorations NSGo draws.
func (l *textLayout) drawGlyphs(cr uintptr, x, y driver.Points) {
	if l.style.WritingMode.IsVertical() {
		cairoSave(cr)
		cairoTranslate(cr, float64(x+l.width), float64(y))
		cairoRotate(cr, math.Pi/2)
		pangoCairoUpdateLayout(cr, l.layout)
		switch {
		case l.hasHidden():
			l.drawRuns(cr, 0, 0)
		case l.placesLines():
			l.drawLines(cr, 0, 0)
		default:
			cairoMoveTo(cr, 0, 0)
			pangoCairoShowLayout(cr, l.layout)
		}
		cairoRestore(cr)
		return
	}
	switch {
	case l.hasHidden():
		l.drawRuns(cr, x, y)
	case l.placesLines():
		l.drawLines(cr, x, y)
	default:
		cairoMoveTo(cr, float64(x), float64(y))
		pangoCairoShowLayout(cr, l.layout)
	}
}

// drawRuns draws l's visible glyph runs into cr, skipping hidden runs and attachment placeholders so their glyphs, color emoji and shadow are not drawn.
func (l *textLayout) drawRuns(cr uintptr, x, y driver.Points) {
	if l.text == "" {
		return
	}
	cText := pangoLayoutGetText(l.layout)
	iter := pangoLayoutGetIter(l.layout)
	defer pangoLayoutIterFree(iter)
	for {
		if run := pangoLayoutIterGetRun(iter); run != 0 {
			item := *(**pangoItem)(cPointer(run))
			offset, length := int(item.offset), int(item.length)
			ellipsis := item.analysis.flags&pangoAnalysisIsEllipsis != 0
			if ellipsis || (!l.isHidden(offset) && !l.isAttachment(offset, length)) {
				var logical pangoRectangle
				pangoLayoutIterGetRunExtents(iter, nil, &logical)
				logical.X += l.lineOffset(iter, l.inlineLimit())
				baseline := runBaseline(iter)
				color := l.style.Color
				if !ellipsis {
					color = l.styleAt(offset).Color
				}
				cairoSave(cr)
				setColor(cr, color)
				cairoMoveTo(cr, float64(x)+float64(fromPango(logical.X)), float64(y)+float64(fromPango(baseline)))
				pangoCairoShowGlyphItem(cr, cText, run)
				cairoRestore(cr)
			}
		}
		if pangoLayoutIterNextRun(iter) == 0 {
			break
		}
	}
}

// glyphAt returns the byte offset of the character at x, y, in the text's points, or -1 off the glyphs. It makes the PangoLayout a text that has not drawn yet lacks, as snapshot does.
func (l *textLayout) glyphAt(x, y driver.Points) int {
	if l.text == "" {
		return -1
	}
	if l.layout == 0 {
		l.ensure(scratchCairo())
	}
	var index, trailing int32
	px, py := int32(x*pangoScale), int32(y*pangoScale)
	if l.style.WritingMode.IsVertical() {
		px, py = toPango(y), toPango(l.width-x)
	}
	if pangoLayoutXyToIndex(l.layout, px-l.lineOffsetAt(py), py, &index, &trailing) == 0 {
		return -1
	}
	return int(index)
}

// Height returns the height the text laid out at.
func (l *textLayout) Height() driver.Points { return l.height }

// Retain implements driver.SharedTextLayout.
func (l *textLayout) Retain() {
	if l != nil {
		l.extraRefs.Add(1)
	}
}

// Release implements core.TextLayout. It may be called on the GTK main thread
// (when a mounted view drops its layout) or on another goroutine (when a
// pending or fitted layout is discarded before mounting).
func (l *textLayout) Release() {
	if l == nil || l.extraRefs.Add(-1) >= 0 {
		return
	}
	node := l.node
	mask := l.mask
	layout := l.layout
	runs := l.runs
	l.node = 0
	l.nodeReady = false
	l.mask = 0
	l.maskReady = false
	l.layout = 0
	l.runs = nil

	if l.w != nil && l.w.windowed && !onGtkThread() {
		var objs []pangoRelease
		if node != 0 {
			objs = append(objs, pangoRelease{kind: releaseGskRenderNode, ptr: node})
		}
		if mask != 0 {
			objs = append(objs, pangoRelease{kind: releaseGskRenderNode, ptr: mask})
		}
		if layout != 0 {
			objs = append(objs, pangoRelease{kind: releaseGObject, ptr: layout})
		}
		for i := range runs {
			if runs[i].font != 0 {
				objs = append(objs, pangoRelease{kind: releaseGObject, ptr: runs[i].font})
			}
		}
		if len(objs) > 0 {
			l.w.deferRelease(objs...)
		}
		return
	}

	release := func() {
		if node != 0 {
			gskRenderNodeUnref(node)
		}
		if mask != 0 {
			gskRenderNodeUnref(mask)
		}
		if layout != 0 {
			gObjectUnref(layout)
		}
		for i := range runs {
			if runs[i].font != 0 {
				gObjectUnref(runs[i].font)
			}
		}
	}
	if l.w == nil || !l.w.windowed {
		headlessPangoMu.Lock()
		release()
		headlessPangoMu.Unlock()
		return
	}
	release()
}

// fontKey is what the engine thread's font metrics are cached by: a font, and the UI font its system families took.
type fontKey struct {
	font driver.FontKey
	ui   string
}

// maxFontMetrics bounds each cache of font metrics, which a font size
// slider or a change of text scale would otherwise grow without end.
const maxFontMetrics = 256

// remember caches v at key in m, emptying m first when it is full.
func remember[T any](m *map[fontKey]T, key fontKey, v T) {
	if *m == nil {
		*m = map[fontKey]T{}
	} else if len(*m) >= maxFontMetrics {
		clear(*m)
	}
	(*m)[key] = v
}
