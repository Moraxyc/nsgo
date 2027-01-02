//go:build linux && !android

package linux

import (
	"hash/fnv"
	"math"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	pangoItemGetCharOffset       func(*pangoItem) int32
	pangoContextGetRoundGlyphs   func(uintptr) int32
	gtkWidgetGetPangoContext     func(uintptr) uintptr
	gtkTextViewGetLTRContext     func(uintptr) uintptr
	gtkTextViewGetRTLContext     func(uintptr) uintptr
	gskRenderReplayNew           func() uintptr
	gskRenderReplayFree          func(uintptr)
	gskRenderReplaySetFontFilter func(uintptr, uintptr, uintptr, uintptr)
	gskRenderReplaySetNodeFilter func(uintptr, uintptr, uintptr, uintptr)
	gskRenderReplayFilterNode    func(uintptr, uintptr) uintptr
	gskRenderReplayDefault       func(replay, node uintptr) uintptr
	gskRenderNodeGetNodeType     func(node uintptr) int32
	gskTextNodeGetGlyphs         func(node uintptr, n *uint32) uintptr
	gskTextNodeGetColor          func(node uintptr) uintptr
	pangoFontGetFontMap          func(uintptr) uintptr
	pangoFontMapReloadFont       func(uintptr, uintptr, float64, uintptr, uintptr) uintptr
	cbEditorFont                 = newCallback(editorFont)
	cbEditorNode                 = newCallback(editorNode)

	pangoCairoContextGetFontOptions func(context uintptr) uintptr
	cairoFontOptionsCopy            func(options uintptr) uintptr
	cairoFontOptionsGetHintMetrics  func(options uintptr) int32
	cairoFontOptionsDestroy         func(options uintptr)
)

// cursorSpace is the pixel GtkTextView keeps free for the caret beside its lines (SPACE_FOR_CURSOR), which wrap within the rest.
const cursorSpace = 1

func bindEditorFont() {
	if sym, err := purego.Dlsym(pangoLib, "pango_item_get_char_offset"); err == nil {
		purego.RegisterFunc(&pangoItemGetCharOffset, sym)
	}
	bindSyscall(&pangoContextGetRoundGlyphs, pangoLib, "pango_context_get_round_glyph_positions")
	bindSyscall(&gtkWidgetGetPangoContext, gtkLib, "gtk_widget_get_pango_context")
	bindSyscall(&gtkTextViewGetLTRContext, gtkLib, "gtk_text_view_get_ltr_context")
	bindSyscall(&gtkTextViewGetRTLContext, gtkLib, "gtk_text_view_get_rtl_context")
	// GTK 4.22 introduced render replay. Earlier versions draw the original widget snapshot.
	if !tryBindSyscall(&gskRenderReplayNew, gtkLib, "gsk_render_replay_new") {
		return
	}
	bindSyscall(&gskRenderReplayFree, gtkLib, "gsk_render_replay_free")
	purego.RegisterLibFunc(&gskRenderReplaySetFontFilter, gtkLib, "gsk_render_replay_set_font_filter")
	purego.RegisterLibFunc(&gskRenderReplaySetNodeFilter, gtkLib, "gsk_render_replay_set_node_filter")
	bindSyscall(&gskRenderReplayFilterNode, gtkLib, "gsk_render_replay_filter_node")
	bindSyscall(&gskRenderReplayDefault, gtkLib, "gsk_render_replay_default")
	bindSyscall(&gskRenderNodeGetNodeType, gtkLib, "gsk_render_node_get_node_type")
	purego.RegisterLibFunc(&gskTextNodeGetGlyphs, gtkLib, "gsk_text_node_get_glyphs")
	bindSyscall(&gskTextNodeGetColor, gtkLib, "gsk_text_node_get_color")
	bindSyscall(&pangoFontGetFontMap, pangoLib, "pango_font_get_font_map")
	if sym, err := purego.Dlsym(pangoLib, "pango_font_map_reload_font"); err == nil {
		purego.RegisterFunc(&pangoFontMapReloadFont, sym)
	}
}

// spaceEditorAsText keeps the fractional glyph advances of a Text (configureTextContext) in v's editor and placeholder. GTK 4.14 rounds each advance to a whole pixel at scale 1, which made an input's line wider than the same Text's and wrapped it elsewhere than its height was measured for, and rounds again whenever the editor's CSS, scale or font setting changes. No signal tells of that, but each such change lays out or draws the editor again, before which this runs.
func spaceEditorAsText(v *view) {
	if v.textView == 0 {
		if text := gtkEditableGetDelegate(v.entry); text != 0 {
			keepGlyphFractions(gtkWidgetGetPangoContext(text))
		}
		if label := entryPlaceholder(v.entry); label != 0 {
			keepGlyphFractions(gtkWidgetGetPangoContext(label))
		}
		return
	}
	spaceContextAsText(gtkWidgetGetPangoContext(v.hint))
	ltr, rtl := spaceContextAsText(gtkTextViewGetLTRContext(v.textView)), spaceContextAsText(gtkTextViewGetRTLContext(v.textView))
	if ltr || rtl {
		// Pango lays a line out again by itself, but GTK keeps the heights and wrapping of the lines it validated until the view's own style changes.
		gtkTextViewSetWrapMode(v.textView, gtkWrapWord)
		gtkTextViewSetWrapMode(v.textView, gtkWrapWordChar)
	}
}

// spaceContextAsText gives a multiline editor's Pango context a Text's glyph advances and line heights and reports whether either changed. The measuring contexts keep Cairo's default of whole-pixel font metrics, which GTK turns off, so without a LineHeight the editor's lines were a fraction of a pixel lower than those the field is measured with.
func spaceContextAsText(context uintptr) bool {
	const hintMetricsOn = 2 // CAIRO_HINT_METRICS_ON
	changed := keepGlyphFractions(context)
	if context == 0 {
		return changed
	}
	old := pangoCairoContextGetFontOptions(context)
	if old == 0 || cairoFontOptionsGetHintMetrics(old) != 1 /* CAIRO_HINT_METRICS_OFF */ {
		return changed
	}
	options := cairoFontOptionsCopy(old)
	cairoFontOptionsSetHintMetrics(options, hintMetricsOn)
	pangoCairoContextSetFontOptions(context, options)
	cairoFontOptionsDestroy(options)
	return true
}

// keepGlyphFractions stops a Pango context from rounding glyph positions and reports whether it did.
func keepGlyphFractions(context uintptr) bool {
	if context == 0 || pangoContextGetRoundGlyphs(context) == 0 {
		return false
	}
	pangoContextSetRoundGlyphPositions(context, false)
	return true
}

// GTK can rasterize hinted glyphs into unhinted bounds, cutting off the
// top of a capital at fractional scales. Keep its exact face and glyphs
// but reload with the same font options as a Text.
func editorFont(_, font, ctx uintptr) uintptr {
	if f := pangoFontMapReloadFont(pangoFontGetFontMap(font), font, 1, ctx, 0); f != 0 {
		return f
	}
	return gObjectRef(font)
}

// editorNode replays a node of an editor, a text's with a box reaching as far as its ink (boundInk), at the display scale whose bits are scale. An editor is drawn again as its caret blinks, so a text keeps its box until its glyphs or their color change.
func editorNode(replay, node, scale uintptr) uintptr {
	const textNode = 22 // GSK_TEXT_NODE
	result := gskRenderReplayDefault(replay, node)
	if result == 0 || gskRenderNodeGetNodeType(node) != textNode {
		return result
	}
	var n uint32
	h := fnv.New32a()
	if glyphs := gskTextNodeGetGlyphs(node, &n); n > 0 {
		h.Write(unsafe.Slice((*byte)(cPointer(glyphs)), uintptr(n)*unsafe.Sizeof(pangoGlyphInfo{})))
	}
	h.Write(unsafe.Slice((*byte)(cPointer(gskTextNodeGetColor(node))), unsafe.Sizeof(gdkRGBA{})))
	return boundInk(result, math.Float32frombits(uint32(scale)), h.Sum32())
}

// replayEditor returns node, an editor's, with a Text's fonts from ctx (editorFont) and room for their ink (editorNode), or 0.
func replayEditor(node, ctx uintptr, scale float32) uintptr {
	replay := gskRenderReplayNew()
	defer gskRenderReplayFree(replay)
	gskRenderReplaySetFontFilter(replay, cbEditorFont, ctx, 0)
	gskRenderReplaySetNodeFilter(replay, cbEditorNode, uintptr(math.Float32bits(scale)), 0)
	return gskRenderReplayFilterNode(replay, node)
}

// Replay only the native editor child, including GTK's caret and selection.
func (w *window) snapshotEditor(parent, c, snap uintptr) {
	sub := gtkSnapshotNew()
	gtkWidgetSnapshotChild(parent, c, sub)
	node := gtkSnapshotFreeToNode(sub)
	if node == 0 {
		return
	}
	defer gskRenderNodeUnref(node)
	result := replayEditor(node, w.measureContext(false), max(w.displayScale(), 1))
	if result == 0 {
		gtkSnapshotAppendNode(snap, node)
		return
	}
	gtkSnapshotAppendNode(snap, result)
	gskRenderNodeUnref(result)
}

// alignBuffer undoes in the text view's own layout, as alignRuns does in a Text's, the shifts Pango gives runs by their line's first script, so the caret, selection and line height follow the glyphs.
func (w *window) alignBuffer(v *view, text string, start, end *textIter) {
	for _, tag := range v.riseTags {
		gtkTextBufferRemoveTag(v.buffer, tag, start, end)
	}
	for _, r := range w.runRises(v.inputConfig(), text, textViewWidth(v.inputConfig())) {
		var a, b textIter
		gtkTextBufferGetIterAtOffset(v.buffer, &a, r.startChar)
		gtkTextBufferGetIterAtOffset(v.buffer, &b, r.startChar+r.charCount)
		gtkTextBufferApplyTag(v.buffer, v.riseTag(r.rise), &a, &b)
	}
}

// textViewBox is where a multiline input's text view goes, in the input's view, and its left and right margins, which leave its text the content's width in whole pixels. It reaches a pixel past the padding box where the right padding has no room for the caret's.
func textViewBox(in *driver.InputConfig) (box driver.Bounds, left, right int32) {
	box = editorBounds(in)
	width := int32(math.Ceil(float64(box.Size.Width)))
	left = int32(math.Round(float64(in.Padding.Left)))
	right = width - left - int32(textViewWidth(in)) - cursorSpace
	if right < 0 {
		width, right = width-right, 0
	}
	box.Size.Width = driver.Points(width)
	return box, left, right
}

// textViewWidth is the width a multiline input's text wraps at.
func textViewWidth(in *driver.InputConfig) driver.Points {
	return driver.Points(math.Ceil(float64(in.Content.Size.Width)))
}

// PrepareInput implements driver.InputTextEngine.
func (w *window) PrepareInput(t *driver.AttributedText, _ float32) driver.PreparedInput {
	return &preparedInput{w.Prepare(t).(*preparedText)}
}

// preparedInput measures a multiline input's value as GtkTextView lays it out.
type preparedInput struct{ *preparedText }

// Measure measures the value at the whole pixels textViewWidth wraps it at, with each paragraph's height in whole pixels, as GtkTextView gives each a layout of its own and rounds that.
func (p *preparedInput) Measure(maxWidth driver.Points) driver.Size {
	if maxWidth.IsAuto() {
		return p.preparedText.Measure(maxWidth)
	}
	width := driver.Points(math.Ceil(float64(maxWidth)))
	size := p.preparedText.Measure(width)
	size.Width = min(size.Width, max(maxWidth, 0))
	if !strings.ContainsAny(p.text, "\n\r\u2029") {
		size.Height = driver.Points(pangoPixels(toPango(size.Height)))
		return size
	}
	p.w.runPangoOp(textOpMeasure, func() {
		p.measureLocked(width)
		size.Height = driver.Points(p.paragraphPixels())
	})
	return size
}

// Height implements driver.PreparedInput.
func (p *preparedInput) Height(maxWidth driver.Points) driver.Points {
	return p.Measure(maxWidth).Height
}

// paragraphPixels adds up the heights of the measuring layout's paragraphs, each rounded to a pixel.
func (p *preparedText) paragraphPixels() (height int32) {
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	var paragraph int32
	for {
		line := pangoLayoutIterGetLine(iter)
		if from := int(*(*int32)(unsafe.Add(cPointer(line), 8))); startsParagraph(p.text, min(from, len(p.text))) {
			height += pangoPixels(paragraph)
			paragraph = 0
		}
		var ink, logical pangoRectangle
		pangoLayoutIterGetLineExtents(iter, &ink, &logical)
		paragraph += logical.Height
		if pangoLayoutIterNextLine(iter) == 0 {
			return height + pangoPixels(paragraph)
		}
	}
}

// pangoPixels is PANGO_PIXELS, which rounds to the nearest.
func pangoPixels(units int32) int32 { return (units + pangoScale/2) >> 10 }

func (v *view) riseTag(rise int32) uintptr {
	if tag := v.riseTags[rise]; tag != 0 {
		return tag
	}
	if v.riseTags == nil {
		v.riseTags = make(map[int32]uintptr)
	}
	tag := gtkTextTagNew(nil)
	gObjectSetBool(tag, cstr("rise"), rise, 0)
	gtkTextTagTableAdd(gtkTextBufferGetTagTable(v.buffer), tag)
	gObjectUnref(tag)
	v.riseTags[rise] = tag
	return tag
}
