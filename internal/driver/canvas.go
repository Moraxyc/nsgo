package driver

import (
	"cmp"
	"hash/maphash"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

// Drawing is a recording of 2D drawing operations, modeled on the web's
// CanvasRenderingContext2D: a current path, fill and stroke settings, and
// a transform, saved and restored as a stack. Once handed to the platform
// it never changes.
//
// Methods that need the path or the transform so far (ArcTo, EllipseArc,
// FillPath, the queries) replay the operations recorded since they last
// looked, so a drawing that never asks pays nothing for them.
type Drawing struct {
	Ops []DrawOp
	// Images holds the image sources drawn by DrawImage, DrawVertices and
	// DrawAtlas ops, referenced by DrawOp.ImageIndex (1-based; 0 means none).
	// Consecutive ops drawing the same image share one entry.
	Images []ImageSource
	// Sprites holds the sprite records drawn by DrawAtlas ops, referenced
	// by DrawOp.SpriteStart and DrawOp.SpriteLen.
	Sprites []AtlasSprite
	// Vertices holds the triangle vertices drawn by DrawVertices ops,
	// referenced by DrawOp.VertexStart and DrawOp.VertexLen.
	Vertices []CanvasVertex
	// Slots bind arguments of Ops to animated nodes: the platform plays
	// the ops with the nodes' values in their place, and plays them again
	// when one changes, with no work on the engine.
	Slots []DrawSlot
	// Nodes are named parts of what it draws, which assistive technology
	// and tests see as the canvas's children.
	Nodes []CanvasNode
	// ViewPaints name the ops whose value is their canvas view's paint
	// (FillFromView and the like), which the core sets before the platform
	// plays the drawing.
	ViewPaints []ViewPaint
	// Resolution multiplies the pixels per point the platform plays the
	// drawing at (core.Canvas.ResolutionScale), and Upscale is how it
	// stretches the fewer pixels to the canvas's box: ResolutionScale reads it.
	Resolution float32
	Upscale    ImageSampling

	// Side tables holding rare op payloads referenced by DrawOp.data (1-based;
	// 0 means none), keeping DrawOp compact (56 bytes).
	texts     []drawText
	gradients []*CanvasGradient
	dashes    []*LineDash
	spans     []drawSpan

	text    TextEngine        // measures text; nil approximates it
	metrics *TextMetricsCache // cached TextMetrics and mark widths; lazily created or shared
	track   *drawTrack
	// pathAside is set while the current path is only the track's,
	// after a FillPath, StrokePath or ClipPath (restorePath).
	pathAside bool
	// noBind is set when a drawing method skips recording an op, so a
	// chained Bind leaves the preceding op untouched.
	noBind bool

	sampling   ImageSampling
	colorSpace ImageColorSpace
	// shader shades the images drawn (SetShader).
	shader        *Shader
	shaded        bool
	textRendering TextRendering
	// dither marks later painting ops as dithered (SetDither).
	dither       bool
	textAlign    TextAlign
	textAlignSet bool
	textBaseline TextBaseline
	// saved keeps the settings above for Restore.
	saved []savedDrawing
	// lease counts active platform retains on a pooled drawing (nil for
	// unpooled drawings). Stored behind a pointer so shallow Drawing copies
	// (core's scaled/Painted/copyDrawingFrames) share the lease without
	// copying an atomic value.
	lease *atomic.Int32
	// fontFamilies records the distinct raw Font.Family strings drawn or
	// measured during this recording, used by core for scoped font invalidation.
	fontFamilies []string
	// usesCurrent and usesPalette track whether any recorded op, gradient stop,
	// atlas sprite, vertex, or view-paint initial color carries a deferred Color.
	usesCurrent bool
	usesPalette bool
}

// NewDrawing returns an empty drawing that measures text with text, as
// the core records a Canvas's: MeasureText, TextMetrics and the
// alignment of texts ask it.
func NewDrawing(text TextEngine) *Drawing { return &Drawing{text: text} }

// NewDrawingWithMetrics returns an empty drawing that measures text with text
// and shares metrics for caching TextMetrics across recordings.
func NewDrawingWithMetrics(text TextEngine, metrics *TextMetricsCache) *Drawing {
	return &Drawing{text: text, metrics: metrics}
}

// NewPooledDrawing returns an empty drawing with a reuse lease so core can
// reset and reuse its buffers across frames once platforms have released it.
func NewPooledDrawing(text TextEngine, metrics *TextMetricsCache) *Drawing {
	return &Drawing{text: text, metrics: metrics, lease: new(atomic.Int32)}
}

// Retain marks d as in use by a platform until a matching Release call.
func (d *Drawing) Retain() {
	if d != nil && d.lease != nil {
		d.lease.Add(1)
	}
}

// Release ends one platform retain of d.
func (d *Drawing) Release() {
	if d != nil && d.lease != nil {
		d.lease.Add(-1)
	}
}

// InUse reports whether any platform still holds a retain on d.
func (d *Drawing) InUse() bool {
	return d != nil && d.lease != nil && d.lease.Load() > 0
}

// Pooled reports whether d is backed by a reusable pool lease and may be
// reset in place once released.
func (d *Drawing) Pooled() bool {
	return d != nil && d.lease != nil
}

// SnapshotDrawing returns a read-only recording that does not keep a pool
// lease. While d and previous are retained, their shared buffers can reuse
// the corresponding owned slices of snapshot, the snapshot of previous.
// Resources referenced by the recording (pixel frames, etc.) are already
// immutable after handoff; the pool only reuses the recording slices.
func SnapshotDrawing(d, previous, snapshot *Drawing) *Drawing {
	if d == previous {
		return snapshot
	}
	if d.lease == nil {
		return d
	}
	if previous == nil {
		previous, snapshot = &Drawing{}, &Drawing{}
	}
	return &Drawing{
		Ops:         drawingSnapshotSlice(d.Ops, previous.Ops, snapshot.Ops),
		Images:      drawingSnapshotSlice(d.Images, previous.Images, snapshot.Images),
		Sprites:     drawingSnapshotSlice(d.Sprites, previous.Sprites, snapshot.Sprites),
		Vertices:    drawingSnapshotSlice(d.Vertices, previous.Vertices, snapshot.Vertices),
		Slots:       drawingSnapshotSlice(d.Slots, previous.Slots, snapshot.Slots),
		Nodes:       drawingSnapshotSlice(d.Nodes, previous.Nodes, snapshot.Nodes),
		ViewPaints:  drawingSnapshotSlice(d.ViewPaints, previous.ViewPaints, snapshot.ViewPaints),
		texts:       drawingSnapshotSlice(d.texts, previous.texts, snapshot.texts),
		gradients:   drawingSnapshotSlice(d.gradients, previous.gradients, snapshot.gradients),
		dashes:      drawingSnapshotSlice(d.dashes, previous.dashes, snapshot.dashes),
		spans:       drawingSnapshotSlice(d.spans, previous.spans, snapshot.spans),
		Resolution:  d.Resolution,
		Upscale:     d.Upscale,
		text:        d.text,
		shaded:      d.shaded,
		usesCurrent: d.usesCurrent,
		usesPalette: d.usesPalette,
	}
}

func drawingSnapshotSlice[T any](src, previous, snapshot []T) []T {
	if len(src) > 0 && len(src) == len(previous) && &src[0] == &previous[0] {
		return snapshot
	}
	return slices.Clone(src)
}

// RetainBatchDrawings retains every canvas drawing carried by b.
func RetainBatchDrawings(b *MountBatch) {
	if b == nil {
		return
	}
	for i := range b.Items {
		if b.Items[i].Kind == ItemCanvas {
			b.Items[i].Drawing.Retain()
		}
	}
}

// ReleaseBatchDrawings releases every canvas drawing carried by b.
func ReleaseBatchDrawings(b *MountBatch) {
	if b == nil {
		return
	}
	for i := range b.Items {
		if b.Items[i].Kind == ItemCanvas {
			b.Items[i].Drawing.Release()
		}
	}
}

// Reset clears d's recorded operations and state while retaining the capacity
// of its slices (Ops, Images, Sprites, Vertices, Slots, Nodes, ViewPaints, and
// internal stacks) so subsequent frames record without heap allocations. A
// drawing handed to a platform must not be reset while the platform still reads it.
func (d *Drawing) Reset() {
	if d.shaded {
		clear(d.Ops)
	}
	d.Ops = d.Ops[:0]
	if len(d.Images) > 0 {
		clear(d.Images)
		d.Images = d.Images[:0]
	}
	d.Sprites = d.Sprites[:0]
	d.Vertices = d.Vertices[:0]
	d.Slots = d.Slots[:0]
	if len(d.Nodes) > 0 {
		clear(d.Nodes)
		d.Nodes = d.Nodes[:0]
	}
	if len(d.ViewPaints) > 0 {
		clear(d.ViewPaints)
		d.ViewPaints = d.ViewPaints[:0]
	}
	if len(d.texts) > 0 {
		clear(d.texts)
		d.texts = d.texts[:0]
	}
	if len(d.gradients) > 0 {
		clear(d.gradients)
		d.gradients = d.gradients[:0]
	}
	if len(d.dashes) > 0 {
		clear(d.dashes)
		d.dashes = d.dashes[:0]
	}
	d.spans = d.spans[:0]
	d.Resolution = 0
	d.Upscale = 0
	if d.track != nil {
		d.track.reset()
	}
	d.pathAside = false
	d.noBind = false
	d.sampling = ImageSamplingSmooth
	d.colorSpace = ImageColorSpaceSRGB
	d.shader = nil
	d.shaded = false
	d.textRendering = TextRenderingAuto
	d.dither = false
	d.textAlign = 0
	d.textAlignSet = false
	d.textBaseline = BaselineAlphabetic
	if len(d.saved) > 0 {
		clear(d.saved)
		d.saved = d.saved[:0]
	}
	if len(d.fontFamilies) > 0 {
		clear(d.fontFamilies)
		d.fontFamilies = d.fontFamilies[:0]
	}
	d.usesCurrent = false
	d.usesPalette = false
}

// DrawingHasDeferredColors reports whether d recorded any deferred semantic
// theme color or CurrentColor expression.
func DrawingHasDeferredColors(d *Drawing) bool {
	return d != nil && (d.usesCurrent || d.usesPalette)
}

// DrawingUsesCurrentColor reports whether d recorded any deferred Color
// expression depending on the inherited text color (CurrentColor).
func DrawingUsesCurrentColor(d *Drawing) bool {
	return d != nil && d.usesCurrent
}

// DrawingInColor reports whether d paints in several colors that are not all gray, and draws no image. Its pixels need the 8 bits a channel that a Color has: images may have more, while one color alone needs only its coverage, and grays one channel.
func DrawingInColor(d *Drawing) bool {
	if d == nil || len(d.Images) > 0 {
		return false
	}
	var first Color
	seen, several, tinted := false, false, false
	paint := func(c Color) {
		c |= 0xff // whatever its alpha
		if !seen {
			first, seen = c, true
		}
		several = several || c != first
		tinted = tinted || uint8(c>>8) != uint8(c>>16) || uint8(c>>8) != uint8(c>>24)
	}
	for i := range d.Ops {
		switch op := &d.Ops[i]; op.Kind {
		case DrawShader:
			return true
		case DrawFillColor, DrawStrokeColor, DrawShadow:
			paint(op.Color)
		case DrawFillGradient, DrawStrokeGradient:
			if g := d.OpGradient(op); g != nil {
				for _, stop := range g.Stops {
					paint(stop.Color)
				}
			}
		}
		if several && tinted {
			return true
		}
	}
	return false
}

// DrawingUsesPalette reports whether d recorded any deferred Color expression
// depending on the active theme Palette.
func DrawingUsesPalette(d *Drawing) bool {
	return d != nil && d.usesPalette
}

func (d *Drawing) noteColor(c Color) {
	if !c.IsDeferred() {
		return
	}
	if ColorUsesPalette(c) {
		d.usesPalette = true
		if ColorUsesCurrent(c) {
			d.usesCurrent = true
		}
	} else {
		d.usesCurrent = true
	}
}

// DrawingFontFamilies returns the distinct raw Font.Family strings drawn or
// measured while recording d.
func DrawingFontFamilies(d *Drawing) []string {
	if d == nil {
		return nil
	}
	return d.fontFamilies
}

func (d *Drawing) recordFontFamily(family string) {
	if slices.Contains(d.fontFamilies, family) {
		return
	}
	d.fontFamilies = append(d.fontFamilies, family)
}

// savedDrawing is the state a Drawing keeps itself across Save and
// Restore, rather than recording it as an op.
type savedDrawing struct {
	sampling      ImageSampling
	colorSpace    ImageColorSpace
	shader        *Shader
	textRendering TextRendering
	dither        bool
	textAlign     TextAlign
	textAlignSet  bool
	textBaseline  TextBaseline
}

func (d *Drawing) currentTextAlign() TextAlign {
	if !d.textAlignSet {
		return TextAlignStart
	}
	return d.textAlign
}

// drawText stores the text string and font payload for a DrawFillText or
// DrawStrokeText op in Drawing.texts.
type drawText struct {
	text string
	font Font
}

// drawSpan stores the image index and slice range for a DrawVertices or
// DrawAtlas op in Drawing.spans.
type drawSpan struct {
	image int32
	start int32
	len   int32
}

// WithOps returns a shallow copy of d that replaces Ops with ops while
// sharing all side tables (Images, Sprites, Vertices, text, gradients, dashes, spans).
func (d *Drawing) WithOps(ops []DrawOp) *Drawing {
	if d == nil {
		return &Drawing{Ops: ops}
	}
	cp := *d
	cp.Ops = ops
	return &cp
}

// CloneDrawing returns a copy of d with its recorded slices (Ops, Images,
// Sprites, Vertices, and internal side tables) cloned so later mutations or
// Reset calls on d do not affect the copy.
func CloneDrawing(d *Drawing) *Drawing {
	if d == nil {
		return nil
	}
	cp := *d
	cp.Ops = slices.Clone(d.Ops)
	cp.Images = slices.Clone(d.Images)
	cp.Sprites = slices.Clone(d.Sprites)
	cp.Vertices = slices.Clone(d.Vertices)
	cp.texts = slices.Clone(d.texts)
	cp.gradients = slices.Clone(d.gradients)
	cp.dashes = slices.Clone(d.dashes)
	cp.spans = slices.Clone(d.spans)
	return &cp
}

// AppendDrawing appends all ops and side-table entries from src into d,
// remapping side-table indices so every text, gradient, dash, image, atlas,
// and mesh op from src resolves against d's tables.
func (d *Drawing) AppendDrawing(src *Drawing) *Drawing {
	if d == nil || src == nil || len(src.Ops) == 0 {
		return d
	}
	if d == src {
		src = CloneDrawing(src)
	}
	imgOff := int32(len(d.Images))
	spriteOff := int32(len(d.Sprites))
	vertOff := int32(len(d.Vertices))
	textOff := int32(len(d.texts))
	gradOff := int32(len(d.gradients))
	dashOff := int32(len(d.dashes))
	spanOff := int32(len(d.spans))

	d.Images = append(d.Images, src.Images...)
	d.Sprites = append(d.Sprites, src.Sprites...)
	d.Vertices = append(d.Vertices, src.Vertices...)
	d.texts = append(d.texts, src.texts...)
	d.gradients = append(d.gradients, src.gradients...)
	d.dashes = append(d.dashes, src.dashes...)
	for _, sp := range src.spans {
		if sp.image > 0 {
			sp.image += imgOff
		}
		d.spans = append(d.spans, sp)
	}
	// Adjust start offsets in newly appended spans based on op kind.
	// Spans are 1-to-1 with DrawVertices / DrawAtlas ops; remap their starts below.
	d.Ops = slices.Grow(d.Ops, len(src.Ops))
	for _, op := range src.Ops {
		switch op.Kind {
		case DrawSave:
			d.saved = append(d.saved, savedDrawing{d.sampling, d.colorSpace, d.shader, d.textRendering, d.dither, d.textAlign, d.textAlignSet, d.textBaseline})
		case DrawRestore:
			if n := len(d.saved); n != 0 {
				s := d.saved[n-1]
				d.saved[n-1] = savedDrawing{}
				d.saved = d.saved[:n-1]
				d.sampling, d.colorSpace, d.shader, d.textRendering, d.dither, d.textAlign, d.textAlignSet, d.textBaseline = s.sampling, s.colorSpace, s.shader, s.textRendering, s.dither, s.textAlign, s.textAlignSet, s.textBaseline
			}
		case DrawTextAlign:
			d.textAlign = op.TextAlign()
			d.textAlignSet = true
		case DrawTextBaseline:
			d.textBaseline = op.TextBaseline()
		}
		if op.data > 0 {
			switch op.Kind {
			case DrawImage:
				op.data += imgOff
			case DrawFillText, DrawStrokeText:
				op.data += textOff
			case DrawFillGradient, DrawStrokeGradient:
				op.data += gradOff
			case DrawLineDash:
				op.data += dashOff
			case DrawVertices:
				op.data += spanOff
				d.spans[op.data-1].start += vertOff
			case DrawAtlas:
				op.data += spanOff
				d.spans[op.data-1].start += spriteOff
			}
		}
		d.Ops = append(d.Ops, op)
	}
	d.shaded = d.shaded || src.shaded
	d.usesCurrent = d.usesCurrent || src.usesCurrent
	d.usesPalette = d.usesPalette || src.usesPalette
	return d
}

// OpEqual reports whether op a in da and op b in db carry identical fields and
// side-table payloads (comparing gradients, dashes, texts, fonts, and spans by
// value across distinct drawings).
func OpEqual(da *Drawing, a *DrawOp, db *Drawing, b *DrawOp) bool {
	if a == nil || b == nil {
		return a == b
	}
	ca, cb := *a, *b
	ca.data, cb.data = 0, 0
	if ca != cb {
		return false
	}
	switch a.Kind {
	case DrawFillText, DrawStrokeText:
		return da.OpText(a) == db.OpText(b) && da.OpFont(a).Equal(db.OpFont(b))
	case DrawFillGradient, DrawStrokeGradient:
		return canvasGradientsEqual(da.OpGradient(a), db.OpGradient(b))
	case DrawLineDash:
		return lineDashesEqual(da.OpDash(a), db.OpDash(b))
	case DrawImage:
		return da.OpImageIndex(a) == db.OpImageIndex(b)
	case DrawVertices:
		return da.OpImageIndex(a) == db.OpImageIndex(b) && slices.Equal(da.MeshVertices(a), db.MeshVertices(b))
	case DrawAtlas:
		return da.OpImageIndex(a) == db.OpImageIndex(b) && slices.Equal(da.AtlasSprites(a), db.AtlasSprites(b))
	}
	return a.data == b.data
}

func canvasGradientsEqual(a, b *CanvasGradient) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Radial == b.Radial &&
		a.Conic == b.Conic &&
		a.X1 == b.X1 && a.Y1 == b.Y1 && a.R1 == b.R1 &&
		a.X2 == b.X2 && a.Y2 == b.Y2 && a.R2 == b.R2 &&
		a.Angle == b.Angle &&
		a.Transform == b.Transform &&
		a.Spread == b.Spread &&
		slices.Equal(a.Stops, b.Stops)
}

func lineDashesEqual(a, b *LineDash) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return slices.Equal(*a, *b)
}

// OpText returns the text string drawn by a DrawFillText or DrawStrokeText op.
func (d *Drawing) OpText(op *DrawOp) string {
	if d == nil || op == nil || op.data <= 0 || int(op.data) > len(d.texts) {
		return ""
	}
	if op.Kind != DrawFillText && op.Kind != DrawStrokeText {
		return ""
	}
	return d.texts[op.data-1].text
}

// OpFont returns the font used by a DrawFillText or DrawStrokeText op.
func (d *Drawing) OpFont(op *DrawOp) Font {
	if d == nil || op == nil || op.data <= 0 || int(op.data) > len(d.texts) {
		return Font{}
	}
	if op.Kind != DrawFillText && op.Kind != DrawStrokeText {
		return Font{}
	}
	return d.texts[op.data-1].font
}

// OpGradient returns the gradient for a DrawFillGradient or DrawStrokeGradient op, or nil.
func (d *Drawing) OpGradient(op *DrawOp) *CanvasGradient {
	if d == nil || op == nil || op.data <= 0 || int(op.data) > len(d.gradients) {
		return nil
	}
	if op.Kind != DrawFillGradient && op.Kind != DrawStrokeGradient {
		return nil
	}
	return d.gradients[op.data-1]
}

// OpDash returns the line dash for a DrawLineDash op, or nil for a solid stroke.
func (d *Drawing) OpDash(op *DrawOp) *LineDash {
	if d == nil || op == nil || op.Kind != DrawLineDash || op.data <= 0 || int(op.data) > len(d.dashes) {
		return nil
	}
	return d.dashes[op.data-1]
}

// OpShader returns the shader paint of op.
func (d *Drawing) OpShader(op *DrawOp) ShaderPaint {
	if op == nil {
		return ShaderPaint{}
	}
	return op.Shader
}

// OpImageIndex returns the 1-based index into Drawing.Images for op (0 when none).
func (d *Drawing) OpImageIndex(op *DrawOp) int32 {
	if op == nil || op.data <= 0 {
		return 0
	}
	switch op.Kind {
	case DrawImage:
		return op.data
	case DrawVertices, DrawAtlas:
		if d != nil && int(op.data) <= len(d.spans) {
			return d.spans[op.data-1].image
		}
	}
	return 0
}

// AtlasSpriteImageOp builds a DrawImage op for one sprite of a DrawAtlas op,
// preserving the atlas op's image, sampling, color space, and dither flags.
func (d *Drawing) AtlasSpriteImageOp(op *DrawOp, sx, sy, sw, sh, x, y, w, h float32, tinted bool, color Color) DrawOp {
	out := DrawOp{
		Kind:  DrawImage,
		X:     x,
		Y:     y,
		W:     w,
		H:     h,
		X1:    sx,
		Y1:    sy,
		X2:    sw,
		Y2:    sh,
		Color: color,
		data:  d.OpImageIndex(op),
	}
	if op != nil {
		out.setSampling(op.Sampling())
		out.setColorSpace(op.ColorSpace())
		out.SetDither(op.Dither())
	}
	out.setBool(tinted)
	return out
}

func (d *Drawing) addText(text string, font Font) int32 {
	d.texts = append(d.texts, drawText{text: text, font: font})
	return int32(len(d.texts))
}

func (d *Drawing) addGradient(g *CanvasGradient) int32 {
	if g == nil {
		return 0
	}
	if n := len(d.gradients); n > 0 && d.gradients[n-1] == g {
		return int32(n)
	}
	d.gradients = append(d.gradients, g)
	return int32(len(d.gradients))
}

func (d *Drawing) addDash(dash *LineDash) int32 {
	if dash == nil || len(*dash) == 0 {
		return 0
	}
	d.dashes = append(d.dashes, dash)
	return int32(len(d.dashes))
}

func (d *Drawing) addSpan(image, start, length int32) int32 {
	d.spans = append(d.spans, drawSpan{image: image, start: start, len: length})
	return int32(len(d.spans))
}

// Image returns the image source op draws, or nil when op has none or its
// source is empty.
func (d *Drawing) Image(op *DrawOp) *ImageSource {
	idx := d.OpImageIndex(op)
	if d == nil || idx <= 0 || int(idx) > len(d.Images) {
		return nil
	}
	img := &d.Images[idx-1]
	if img.Empty() {
		return nil
	}
	return img
}

// ImageColorSpace returns the effective color space for op: op.ColorSpace()
// when non-zero, otherwise the referenced ImageSource's ColorSpace.
func (d *Drawing) ImageColorSpace(op *DrawOp) ImageColorSpace {
	if op != nil && op.ColorSpace() != ImageColorSpaceSRGB {
		return op.ColorSpace()
	}
	if src := d.Image(op); src != nil {
		return src.ColorSpace
	}
	return ImageColorSpaceSRGB
}

// AtlasSprites returns the sprite list recorded for a DrawAtlas op, or nil
// when op has none.
func (d *Drawing) AtlasSprites(op *DrawOp) AtlasSprites {
	if d == nil || op == nil || op.Kind != DrawAtlas || op.data <= 0 || int(op.data) > len(d.spans) {
		return nil
	}
	sp := d.spans[op.data-1]
	if sp.len <= 0 {
		return nil
	}
	start := int(sp.start)
	end := start + int(sp.len)
	if start < 0 || end < start || end > len(d.Sprites) {
		return nil
	}
	return AtlasSprites(d.Sprites[start:end])
}

// MeshVertices returns the triangle vertex list recorded for a DrawVertices
// op, or nil when op has none.
func (d *Drawing) MeshVertices(op *DrawOp) []CanvasVertex {
	if d == nil || op == nil || op.Kind != DrawVertices || op.data <= 0 || int(op.data) > len(d.spans) {
		return nil
	}
	sp := d.spans[op.data-1]
	if sp.len <= 0 {
		return nil
	}
	start := int(sp.start)
	end := start + int(sp.len)
	if start < 0 || end < start || end > len(d.Vertices) {
		return nil
	}
	return d.Vertices[start:end]
}

// addImage appends img to d.Images and returns its 1-based index, sharing
// the previous entry when consecutive image ops draw the same source.
// Returns 0 when img is empty.
func (d *Drawing) addImage(img ImageSource) int32 {
	if img.Empty() {
		return 0
	}
	if len(img.Headers) > 0 {
		img.Headers = NormalizeImageHeaders(img.Headers)
	}
	canvasImagesHook.CompareAndSwap(nil, &enableCanvasImagesFn)
	if n := len(d.Images); n > 0 && sameDrawingImage(d.Images[n-1], img) {
		return int32(n)
	}
	d.Images = append(d.Images, img)
	return int32(len(d.Images))
}

func sameDrawingImage(a, b ImageSource) bool {
	if a.URI != b.URI || !SameImageHeaders(a.Headers, b.Headers) || a.Size != b.Size || a.Scales != b.Scales ||
		len(a.Data) != len(b.Data) || (len(a.Data) > 0 && &a.Data[0] != &b.Data[0]) ||
		a.Pixels != b.Pixels || a.Offscreen != b.Offscreen || a.Version != b.Version ||
		a.ColorSpace != b.ColorSpace {
		return false
	}
	if len(a.Variants) == 0 && len(b.Variants) == 0 {
		return true
	}
	return maps.Equal(a.Variants, b.Variants)
}

// ResolutionScale is what d's Resolution multiplies the pixels per point a platform
// plays it at by: within (0, 1), or 1 for a nil d or any other value,
// which plays it at the screen's density.
func (d *Drawing) ResolutionScale() float64 {
	if d == nil || !(d.Resolution > 0 && d.Resolution < 1) {
		return 1
	}
	return float64(d.Resolution)
}

// Smooth reports whether the pixels of d, played below the screen's
// density, are stretched smoothly to the canvas's box rather than to
// their nearest (Upscale); a nil d is smooth.
func (d *Drawing) Smooth() bool { return d == nil || d.Upscale != ImageSamplingNearest }

// CanvasPixels is how many pixels length points take at scale pixels per
// point: rounded up, and at least 1 for a length above 0.
func CanvasPixels(length Points, scale float64) int {
	if !(length > 0) {
		return 0
	}
	return max(int(math.Ceil(float64(length)*scale-1e-6)), 1)
}

// DrawKind is a drawing operation.
type DrawKind uint8

const (
	DrawSave DrawKind = iota + 1
	DrawRestore
	DrawTranslate // X, Y
	DrawScale     // X, Y
	DrawRotate    // A radians
	DrawBeginPath
	DrawMoveTo    // X, Y
	DrawLineTo    // X, Y
	DrawQuadTo    // X1, Y1 (control), X, Y
	DrawCubicTo   // X1, Y1, X2, Y2 (controls), X, Y
	DrawArc       // X, Y (center), R, A0, A1 (radians), CCW
	DrawRect      // X, Y, W, H
	DrawRoundRect // X, Y, W, H, R
	DrawEllipse   // X, Y (center), RX, RY
	DrawClosePath
	DrawFill        // the current path with the fill paint, by EvenOdd's rule
	DrawStroke      // the current path with the stroke settings
	DrawClip        // to the current path, by EvenOdd's rule
	DrawFillColor   // Color, the fill until the next DrawFillGradient
	DrawStrokeColor // Color, the stroke until the next DrawStrokeGradient
	DrawLineWidth   // W
	DrawLineCap     // Cap
	DrawLineJoin    // Join
	DrawAlpha       // A, the global alpha
	// DrawFillText draws Text in Font with its baseline starting at X+X1,
	// Y+Y1: X, Y is the point the app gave and X1, Y1 how far the
	// recorder moved the text from it for TextAlign and TextBaseline.
	DrawFillText
	DrawClear // X, Y, W, H to transparent

	// DrawFillGradient makes Gradient the fill until the next
	// DrawFillColor. A recording always sets a fill color before it, the
	// gradient's first, so a player that does not paint gradients fills
	// with that color instead.
	DrawFillGradient
	// DrawStrokeGradient makes Gradient the stroke until the next
	// DrawStrokeColor, after a stroke color as DrawFillGradient is.
	DrawStrokeGradient

	// DrawTransform multiplies the transform by the matrix with columns
	// (X1, Y1), (X2, Y2) and (X, Y): the web's transform(a, b, c, d, e,
	// f) with a, b = X1, Y1, c, d = X2, Y2 and e, f = X, Y.
	DrawTransform
	// DrawSetTransform replaces the transform with that matrix, from the
	// canvas's own coordinates.
	DrawSetTransform
	// DrawComposite sets how later drawing mixes with the canvas
	// (Composite).
	DrawComposite
	// DrawLineDash sets the stroke's dashes (Dash; nil or empty is
	// solid) and DrawLineDashOffset where they start (W).
	DrawLineDash
	DrawLineDashOffset
	// DrawMiterLimit sets how far a miter join reaches, in line widths
	// (W).
	DrawMiterLimit
	// DrawShadow sets the shadow of later drawing: Color (transparent is
	// none), offset X, Y and blur R, in the canvas's own coordinates,
	// whatever the transform.
	DrawShadow
	// DrawStrokeText draws Text as DrawFillText does, stroked with the
	// stroke settings.
	DrawStrokeText
	// DrawImage draws Image into the rectangle X, Y, W, H, at its natural
	// size when W and H are 0, from the part X1, Y1, X2 (width), Y2
	// (height) of it in its own points, all of it when X2 and Y2 are 0.
	// The platform loads the image and draws again once it has it.
	DrawImage
	// DrawTextAlign and DrawTextBaseline record the TextAlign and
	// TextBaseline later texts take. The recorder places the texts with
	// them, so players skip these.
	DrawTextAlign
	DrawTextBaseline
	// DrawVertices draws Image through Drawing.Vertices[VertexStart:VertexStart+VertexLen],
	// with its bounds in X, Y, W, H.
	DrawVertices
	// DrawAtlas draws a list of sprites from Image, in Atlas's order.
	DrawAtlas
	// DrawShader runs Shader's program over the rectangle X, Y, W, H.
	DrawShader
)

// UsesPath reports whether an op of kind k builds on the current path or
// closes, fills, strokes or clips with it.
func (k DrawKind) UsesPath() bool {
	return k.BuildsPath() || k == DrawFill || k == DrawStroke || k == DrawClip
}

const (
	drawFlagBool        uint8 = 1 << 0 // CCW (DrawArc), EvenOdd (DrawFill/DrawClip), Tinted (DrawImage)
	drawFlagDither      uint8 = 1 << 1 // Dither (painting ops)
	drawFlagNearest     uint8 = 1 << 2 // ImageSamplingNearest (image/vertices/atlas ops)
	drawFlagPreciseText uint8 = 1 << 3 // TextRenderingGeometricPrecision (text ops)
)

// DrawOp is one operation; Kind says which fields it uses.
type DrawOp struct {
	// Shader shades a DrawShader's rectangle, or the image a DrawImage,
	// DrawVertices or DrawAtlas draws (SetShader); the zero paint draws it
	// plain. Its Lanes are the program's own, without the bridge's, and
	// the drawing's slots bind those its Nodes name, which players ignore.
	// Placed first so GC pointer scanning stops after byte 8.
	Shader ShaderPaint
	Color  Color
	// X, Y, X1, Y1, X2, Y2, W, H carry coordinates and scalar arguments:
	//   - DrawArc: X, Y (center), X1 (R), Y1 (A0), X2 (A1)
	//   - DrawRoundRect: X, Y, W, H, X1 (R)
	//   - DrawEllipse: X, Y (center), X1 (R/RX), Y1 (RY)
	//   - DrawShadow: X, Y (offset), X1 (blur R)
	//   - DrawRotate, DrawAlpha: X1 (A)
	X, Y, X1, Y1, X2, Y2, W, H float32
	// data is a 1-based side-table index on Drawing (0 means none):
	//   - DrawImage: Drawing.Images
	//   - DrawVertices, DrawAtlas: Drawing.spans
	//   - DrawFillText, DrawStrokeText: Drawing.texts
	//   - DrawFillGradient, DrawStrokeGradient: Drawing.gradients
	//   - DrawLineDash: Drawing.dashes
	data int32
	Kind DrawKind
	// flags packs per-op booleans and 1-bit enums (drawFlag*).
	flags uint8
	// attr packs mutually-exclusive 1-byte enum values: Cap, Join, Composite,
	// TextAlign, or ColorSpace.
	attr uint8
	// attr2 stores TextBaseline.
	attr2 uint8
}

// R returns the radius (DrawArc, DrawRoundRect, DrawEllipse X radius) or shadow blur (DrawShadow).
func (op DrawOp) R() float32 { return op.X1 }

// A returns the rotation angle (DrawRotate) or global alpha (DrawAlpha).
func (op DrawOp) A() float32 { return op.X1 }

// A0 returns the start angle in radians of a DrawArc op.
func (op DrawOp) A0() float32 { return op.Y1 }

// A1 returns the end angle in radians of a DrawArc op.
func (op DrawOp) A1() float32 { return op.X2 }

// RY returns the vertical radius of a DrawEllipse op.
func (op DrawOp) RY() float32 { return op.Y1 }

// CCW reports whether a DrawArc op sweeps counterclockwise.
func (op DrawOp) CCW() bool { return op.flags&drawFlagBool != 0 }

// EvenOdd reports whether a DrawFill or DrawClip op uses the even-odd rule.
func (op DrawOp) EvenOdd() bool { return op.flags&drawFlagBool != 0 }

// Tinted reports whether a DrawImage op multiplies source channels by Color.
func (op DrawOp) Tinted() bool { return op.flags&drawFlagBool != 0 }

// Dither reports whether a painting op dithers soft ramps.
func (op DrawOp) Dither() bool { return op.flags&drawFlagDither != 0 }

// Sampling returns the image sampling mode of an image, vertices, or atlas op.
func (op DrawOp) Sampling() ImageSampling {
	if op.flags&drawFlagNearest != 0 {
		return ImageSamplingNearest
	}
	return ImageSamplingSmooth
}

// TextRendering returns the glyph placement mode of a text op.
func (op DrawOp) TextRendering() TextRendering {
	if op.flags&drawFlagPreciseText != 0 {
		return TextRenderingGeometricPrecision
	}
	return TextRenderingAuto
}

// Cap returns the line cap of a DrawLineCap op.
func (op DrawOp) Cap() LineCap { return LineCap(op.attr) }

// Join returns the line join of a DrawLineJoin op.
func (op DrawOp) Join() LineJoin { return LineJoin(op.attr) }

// Composite returns the composite operator of a DrawComposite op.
func (op DrawOp) Composite() CompositeOp { return CompositeOp(op.attr) }

// TextAlign returns the text alignment of a text or DrawTextAlign op.
func (op DrawOp) TextAlign() TextAlign { return TextAlign(op.attr) }

// ColorSpace returns the color space set for the image of a DrawImage, DrawVertices or DrawAtlas op, and sRGB for any other op, whose attr is a cap, a join or the like.
func (op DrawOp) ColorSpace() ImageColorSpace {
	switch op.Kind {
	case DrawImage, DrawVertices, DrawAtlas:
		return ImageColorSpace(op.attr)
	}
	return ImageColorSpaceSRGB
}

// TextBaseline returns the text baseline of a text or DrawTextBaseline op.
func (op DrawOp) TextBaseline() TextBaseline { return TextBaseline(op.attr2) }

func (op *DrawOp) setBool(v bool) {
	if v {
		op.flags |= drawFlagBool
	} else {
		op.flags &^= drawFlagBool
	}
}

// SetDither sets whether op dithers soft ramps.
func (op *DrawOp) SetDither(v bool) {
	if v {
		op.flags |= drawFlagDither
	} else {
		op.flags &^= drawFlagDither
	}
}

func (op *DrawOp) setSampling(s ImageSampling) {
	if s == ImageSamplingNearest {
		op.flags |= drawFlagNearest
	} else {
		op.flags &^= drawFlagNearest
	}
}

func (op *DrawOp) setTextRendering(r TextRendering) {
	if r == TextRenderingGeometricPrecision {
		op.flags |= drawFlagPreciseText
	} else {
		op.flags &^= drawFlagPreciseText
	}
}

func (op *DrawOp) setColorSpace(cs ImageColorSpace) { op.attr = uint8(cs) }

func drawFlags(b bool) uint8 {
	if b {
		return drawFlagBool
	}
	return 0
}

// LineDash is the lengths of a stroke's dashes and gaps in turn, an even
// number of them.
type LineDash []float32

// DrawArg is an argument of a DrawOp that a DrawSlot binds.
type DrawArg uint8

const (
	ArgX DrawArg = iota
	ArgY
	ArgX1
	ArgY1
	ArgX2
	ArgY2
	ArgW
	ArgH
	ArgR
	ArgA
	ArgA0
	ArgA1
	ArgRY
	// ArgColor takes a color node, such as an interpolation to Colors.
	ArgColor
	// ArgLane is a lane of the op's shader, which only the drawing binds
	// (ShaderPaint).
	ArgLane
)

// DrawSlot binds argument Arg of operation Op to animated node Node.
type DrawSlot struct {
	Op   int
	Arg  DrawArg
	Node uint32
	// lane and channel are what an ArgLane slot sets.
	lane    int
	channel Channel
}

// Set returns op with the slot's argument set to num, or to col for
// ArgColor.
func (s DrawSlot) Set(op DrawOp, num float64, col Color) DrawOp {
	v := float32(num)
	switch s.Arg {
	case ArgX:
		op.X = v
	case ArgY:
		op.Y = v
	case ArgX1:
		op.X1 = v
	case ArgY1:
		op.Y1 = v
	case ArgX2:
		op.X2 = v
	case ArgY2:
		op.Y2 = v
	case ArgW:
		op.W = v
	case ArgH:
		op.H = v
	case ArgR:
		op.X1 = v
	case ArgA:
		op.X1 = v
	case ArgA0:
		op.Y1 = v
	case ArgA1:
		op.X2 = v
	case ArgRY:
		op.Y1 = v
	case ArgColor:
		op.Color = col
	case ArgLane:
		return setLane(op, s.lane, s.channel.Of(num, col))
	}
	return op
}

// AnimatedArg is an animated node a drawing binds an argument to.
type AnimatedArg interface {
	// AnimatedNodeID is the node's ID in the animation graph; 0 binds
	// nothing.
	AnimatedNodeID() uint32
}

// CanvasNode is a named part of a drawing, such as a chart's bar, a
// slider or a grid's cell: assistive technology and tests see it as a
// child of the canvas.
type CanvasNode struct {
	// ID is the node's stable identifier within the canvas for
	// accessibility actions and Ref.SetAccessibilityFocusNode. When empty,
	// TestID is used.
	ID string
	// Bounds is where it is in the canvas, in the canvas's own points,
	// whatever the transform.
	Bounds Bounds
	Role   Role
	Label  string
	// Hint describes what activating or operating the node does, read
	// after its label.
	Hint   string
	TestID string
	// Value, Min, Max and Step describe a numeric range when Max > Min
	// (such as RoleAdjustable or RoleProgressBar). Step is the increment
	// size; zero leaves it to the platform or app.
	Value float32
	Min   float32
	Max   float32
	Step  float32
	// ValueText is spoken instead of Value, or alone without a range.
	ValueText string
	Selected  bool
	Disabled  bool
	Expanded  ExpandedState
	Checked   CheckedState
	Busy      bool
	// Orientation is the axis the node runs along, as a vertical slider's
	// track, reported as a view's AccessibilityOrientation is. The zero
	// value reports none.
	Orientation AccessibilityOrientation
	// Live marks text or values that assistive technology should announce
	// as they change.
	Live LiveRegion
	// Actions lists the assistive-technology actions the node accepts.
	// When zero and not Disabled, defaults are inferred from Role,
	// Expanded and Checked.
	Actions CanvasAction
}

// NodeID returns n's stable identifier: ID when set, else TestID.
func (n CanvasNode) NodeID() string { return cmp.Or(n.ID, n.TestID) }

// HasRange reports whether n carries a numeric range (Max > Min).
func (n CanvasNode) HasRange() bool { return n.Max > n.Min }

// RangeStep returns n's step size when positive, or a tenth of its range when
// ranged, or 0 otherwise.
func (n CanvasNode) RangeStep() float32 {
	if n.Step > 0 {
		return n.Step
	}
	if n.HasRange() {
		return (n.Max - n.Min) / 10
	}
	return 0
}

// AccessibilityValue returns n's range and textual value as an
// AccessibilityValue.
func (n CanvasNode) AccessibilityValue() AccessibilityValue {
	if n.HasRange() {
		return AccessibilityValue{Min: n.Min, Max: n.Max, Now: n.Value, Text: n.ValueText}
	}
	return AccessibilityValue{Text: n.ValueText}
}

// IsCheckable reports whether n exposes a checked state by role or Checked.
func (n CanvasNode) IsCheckable() bool {
	if n.Checked != CheckedUnset {
		return true
	}
	switch n.Role {
	case RoleCheckbox, RoleSwitch, RoleRadio, RoleMenuItemCheckbox, RoleMenuItemRadio:
		return true
	}
	return false
}

// EffectiveActions returns the assistive-technology actions n offers,
// respecting Disabled and inferring role defaults when Actions is zero.
func (n CanvasNode) EffectiveActions() CanvasAction {
	if n.Disabled {
		return 0
	}
	if n.Actions != 0 {
		return n.Actions
	}
	var a CanvasAction
	switch n.Role {
	case RoleAdjustable, RoleSpinButton:
		a |= CanvasActionIncrement | CanvasActionDecrement
	case RoleButton, RoleLink, RoleCheckbox, RoleSwitch, RoleRadio, RoleTab,
		RoleMenuItem, RoleMenuItemCheckbox, RoleMenuItemRadio, RoleOption,
		RoleTreeItem, RoleCombobox:
		a |= CanvasActionActivate
	case RoleDialog, RoleAlertDialog:
		a |= CanvasActionDismiss
	}
	if n.Expanded != ExpandedUnset || n.Checked != CheckedUnset {
		a |= CanvasActionActivate
	}
	return a
}

// HasAction reports whether n offers the standard action named name.
func (n CanvasNode) HasAction(name string) bool {
	bit := CanvasActionByName(name)
	return bit != 0 && n.EffectiveActions().Has(bit)
}

// ActionList returns n's effective actions as AccessibilityAction values.
func (n CanvasNode) ActionList() []AccessibilityAction {
	a := n.EffectiveActions()
	if a == 0 {
		return nil
	}
	var out []AccessibilityAction
	for _, bit := range [...]CanvasAction{
		CanvasActionActivate, CanvasActionIncrement, CanvasActionDecrement,
		CanvasActionScroll, CanvasActionDismiss,
	} {
		if a.Has(bit) {
			out = append(out, AccessibilityAction{Name: bit.Name()})
		}
	}
	return out
}

// CanvasNodeViewProps converts n's accessibility fields into a ViewProps value
// for backends and test models that map ViewProps directly.
func CanvasNodeViewProps(n CanvasNode) ViewProps {
	p := ViewProps{
		Role:          n.Role,
		Label:         n.Label,
		Hint:          n.Hint,
		TestID:        n.TestID,
		Selected:      n.Selected,
		Disabled:      n.Disabled,
		Busy:          n.Busy,
		Expandable:    n.Expanded != ExpandedUnset,
		Expanded:      n.Expanded == ExpandedTrue,
		Checked:       n.Checked == CheckedTrue,
		Indeterminate: n.Checked == CheckedMixed,
		Value:         n.AccessibilityValue(),
		LiveRegion:    n.Live,
		Orientation:   n.Orientation,
	}
	if acts := n.ActionList(); len(acts) > 0 {
		p.Actions = &acts
	}
	return p
}

// LiveText returns what a live-region CanvasNode announces when it changes.
func (n CanvasNode) LiveText() string {
	val := n.ValueText
	if val == "" && n.HasRange() {
		val = strconv.FormatFloat(float64(n.Value), 'g', -1, 32)
	}
	switch {
	case n.Label != "" && val != "":
		return n.Label + ", " + val
	case n.Label != "":
		return n.Label
	default:
		return strings.TrimSpace(val)
	}
}

// CanvasLiveAnnouncement is one live-region update between two canvas frames.
type CanvasLiveAnnouncement struct {
	Index int
	Text  string
	Live  LiveRegion
}

// CanvasLiveChanges returns the live-region announcements for nodes in next
// whose Live is set and whose LiveText changed since prev (matched by NodeID,
// falling back to index when both lack an ID).
func CanvasLiveChanges(prev, next []CanvasNode) []CanvasLiveAnnouncement {
	if len(prev) == 0 || len(next) == 0 {
		return nil
	}
	var byID map[string]string
	for i := range prev {
		if id := prev[i].NodeID(); id != "" {
			if byID == nil {
				byID = make(map[string]string, len(prev))
			}
			byID[id] = prev[i].LiveText()
		}
	}
	var out []CanvasLiveAnnouncement
	for i := range next {
		n := &next[i]
		if n.Live == LiveRegionNone {
			continue
		}
		text := n.LiveText()
		if text == "" {
			continue
		}
		var old string
		var existed bool
		if id := n.NodeID(); id != "" {
			old, existed = byID[id]
		} else if i < len(prev) && prev[i].NodeID() == "" {
			old, existed = prev[i].LiveText(), true
		}
		if existed && old != text {
			out = append(out, CanvasLiveAnnouncement{Index: i, Text: text, Live: n.Live})
		}
	}
	return out
}

// FindCanvasNode returns the index of the first node in nodes whose NodeID
// equals id, or -1.
func FindCanvasNode(nodes []CanvasNode, id string) int {
	if id == "" {
		return -1
	}
	for i := range nodes {
		if nodes[i].NodeID() == id {
			return i
		}
	}
	return -1
}

// MatchCanvasNodes maps each node in next to the index in prev whose native
// accessibility element can be updated in place, or -1 when a new element is
// needed. Named nodes match by unique NodeID; unnamed nodes match by index
// when prev[i] is also unnamed. If canReuse is non-nil, a candidate match is
// accepted only when canReuse(prev[j], next[i]) returns true.
func MatchCanvasNodes(prev, next []CanvasNode, canReuse func(prev, next CanvasNode) bool) []int {
	if len(next) == 0 {
		return nil
	}
	matches := make([]int, len(next))
	for i := range matches {
		matches[i] = -1
	}
	if len(prev) == 0 {
		return matches
	}
	var byID map[string]int
	for i := range prev {
		if id := prev[i].NodeID(); id != "" {
			if byID == nil {
				byID = make(map[string]int, len(prev))
			}
			if _, dup := byID[id]; !dup {
				byID[id] = i
			}
		}
	}
	used := make([]bool, len(prev))
	for i := range next {
		cand := -1
		if id := next[i].NodeID(); id != "" {
			if j, ok := byID[id]; ok && !used[j] {
				cand = j
			}
		} else if i < len(prev) && prev[i].NodeID() == "" && !used[i] {
			cand = i
		}
		if cand >= 0 && (canReuse == nil || canReuse(prev[cand], next[i])) {
			matches[i] = cand
			used[cand] = true
		}
	}
	return matches
}

// ResolveCanvasFocusIndex returns the index in next that retains accessibility
// focus for a focused node previously at prevIndex with nodeID, or -1 if that
// node is no longer present.
func ResolveCanvasFocusIndex(prev, next []CanvasNode, prevIndex int, nodeID string) int {
	if nodeID == "" && prevIndex >= 0 && prevIndex < len(prev) {
		nodeID = prev[prevIndex].NodeID()
	}
	if nodeID != "" {
		return FindCanvasNode(next, nodeID)
	}
	if prevIndex >= 0 && prevIndex < len(next) && next[prevIndex].NodeID() == "" {
		return prevIndex
	}
	return -1
}

// CompositeOp is how drawing mixes with what the canvas holds, as the
// web's globalCompositeOperation: Porter and Duff's operators, then the
// blend modes.
type CompositeOp uint8

const (
	CompositeSourceOver CompositeOp = iota
	CompositeSourceIn
	CompositeSourceOut
	CompositeSourceAtop
	CompositeDestinationOver
	CompositeDestinationIn
	CompositeDestinationOut
	CompositeDestinationAtop
	CompositeLighter
	CompositeCopy
	CompositeXor
	CompositeMultiply
	CompositeScreen
	CompositeOverlay
	CompositeDarken
	CompositeLighten
	CompositeColorDodge
	CompositeColorBurn
	CompositeHardLight
	CompositeSoftLight
	CompositeDifference
	CompositeExclusion
	CompositeHue
	CompositeSaturation
	CompositeColor
	CompositeLuminosity
)

var compositeNames = [...]string{"source-over", "source-in", "source-out", "source-atop", "destination-over",
	"destination-in", "destination-out", "destination-atop", "lighter", "copy", "xor"}

// Name returns the operator's name on the web.
func (c CompositeOp) Name() string {
	if b, ok := c.Blend(); ok {
		return b.Name()
	}
	if int(c) < len(compositeNames) {
		return compositeNames[c]
	}
	return compositeNames[0]
}

// Blend returns the blend mode of a blend operator, which mixes colors
// and composites as source-over.
func (c CompositeOp) Blend() (BlendMode, bool) {
	if c >= CompositeMultiply && c <= CompositeLuminosity {
		return BlendMultiply + BlendMode(c-CompositeMultiply), true
	}
	return BlendNormal, false
}

// Unbounded reports whether the operator changes the canvas outside what
// is drawn, clearing it there: source-in, source-out, destination-in,
// destination-atop and copy. Players that composite only where a shape
// covers draw it into a layer of the whole canvas first.
func (c CompositeOp) Unbounded() bool {
	switch c {
	case CompositeSourceIn, CompositeSourceOut, CompositeDestinationIn, CompositeDestinationAtop, CompositeCopy:
		return true
	}
	return false
}

// TextBaseline is the line of a text that the point it is drawn at
// sits on, as the web's textBaseline.
type TextBaseline uint8

const (
	BaselineAlphabetic TextBaseline = iota
	BaselineTop
	BaselineHanging
	BaselineMiddle
	BaselineIdeographic
	BaselineBottom
)

// TextRendering is how a canvas text places its glyphs, as the web's
// textRendering.
type TextRendering uint8

const (
	// TextRenderingAuto lets the platform snap glyphs to the pixel grid,
	// as its text elsewhere does, for the crispest still text.
	TextRenderingAuto TextRendering = iota
	// TextRenderingGeometricPrecision places glyphs exactly where the
	// drawing puts them, for text that moves by fractions of a pixel.
	TextRenderingGeometricPrecision
)

// FillRule is how a fill or a clip decides what is inside a path.
type FillRule uint8

const (
	NonZero FillRule = iota
	EvenOdd
)

// TextMetrics are a text's measurements in a font: its advance width, and
// how far its font reaches above and below the baseline, as the line it
// is laid out on reports them.
type TextMetrics struct {
	Width, Ascent, Descent, LineHeight float32
}

// CanvasGradient is a linear, radial or conic color gradient that
// DrawFillGradient and DrawStrokeGradient paint with. Its points are in
// gradient space, which Transform maps into the coordinates of the fill
// or stroke that uses it.
type CanvasGradient struct {
	// Radial makes a radial gradient from the focal circle (X1, Y1, R1)
	// to the outer circle (X2, Y2, R2), as the web's
	// createRadialGradient. Conic makes one around (X1, Y1), offset 0 at
	// Angle radians from the x axis and the offsets turning clockwise, as
	// createConicGradient. Otherwise offset 0 is at (X1, Y1) and offset 1
	// at (X2, Y2).
	Radial, Conic bool
	X1, Y1, R1    float32
	X2, Y2, R2    float32
	Angle         float32
	// Transform is a, b, c, d, e, f, as SVG's matrix(): it maps (x, y) to
	// (a*x + c*y + e, b*x + d*y + f). All zeros is the identity.
	Transform [6]float32
	Spread    GradientSpread
	// Stops are in increasing offsets from 0 to 1, with unpremultiplied
	// colors; between them colors are interpolated.
	Stops []GradientStop
}

// CanvasLinear returns a gradient from (x0, y0) to (x1, y1).
func CanvasLinear(x0, y0, x1, y1 float32, stops ...GradientStop) *CanvasGradient {
	return &CanvasGradient{X1: x0, Y1: y0, X2: x1, Y2: y1, Stops: stops}
}

// CanvasRadial returns a gradient from the circle (x0, y0, r0) to the
// circle (x1, y1, r1).
func CanvasRadial(x0, y0, r0, x1, y1, r1 float32, stops ...GradientStop) *CanvasGradient {
	return &CanvasGradient{Radial: true, X1: x0, Y1: y0, R1: r0, X2: x1, Y2: y1, R2: r1, Stops: stops}
}

// CanvasConic returns a gradient around (x, y) starting at angle radians.
func CanvasConic(angle, x, y float32, stops ...GradientStop) *CanvasGradient {
	return &CanvasGradient{Conic: true, X1: x, Y1: y, Angle: angle, Stops: stops}
}

// Matrix returns g's transform, the identity for all zeros.
func (g *CanvasGradient) Matrix() [6]float32 {
	if g.Transform == ([6]float32{}) {
		return [6]float32{1, 0, 0, 1, 0, 0}
	}
	return g.Transform
}

// At returns g's color at offset t, its stops clamped and interpolated in
// unpremultiplied sRGB, for players that sample gradients themselves.
func (g *CanvasGradient) At(t float64) Color {
	s := g.Stops
	if len(s) == 0 {
		return 0
	}
	switch g.Spread {
	case SpreadRepeat:
		t -= math.Floor(t)
	case SpreadReflect:
		t = math.Mod(math.Abs(t), 2)
		if t > 1 {
			t = 2 - t
		}
	}
	if t <= float64(s[0].Offset) {
		return s[0].Color
	}
	for i := 1; i < len(s); i++ {
		if t <= float64(s[i].Offset) {
			span := float64(s[i].Offset - s[i-1].Offset)
			if span <= 0 {
				return s[i].Color
			}
			return lerpColor(s[i-1].Color, s[i].Color, (t-float64(s[i-1].Offset))/span)
		}
	}
	return s[len(s)-1].Color
}

// GradientStop is a color at an offset of a gradient.
type GradientStop struct {
	Offset float32
	Color  Color
}

// GradientSpread is how a CanvasGradient paints beyond offsets 0 and 1.
type GradientSpread uint8

const (
	SpreadPad     GradientSpread = iota // the end colors continue
	SpreadReflect                       // the gradient repeats, mirrored
	SpreadRepeat                        // the gradient repeats
)

// LineCap ends open strokes.
type LineCap uint8

const (
	CapButt LineCap = iota
	CapRound
	CapSquare
)

// LineJoin joins stroke segments.
type LineJoin uint8

const (
	JoinMiter LineJoin = iota
	JoinRound
	JoinBevel
)

// op records o, after the current path a FillPath left aside when o
// builds on it or uses it.
func (d *Drawing) op(o DrawOp) *Drawing {
	switch {
	case o.Kind == DrawBeginPath:
		d.pathAside = false
	case o.Kind.UsesPath():
		if d.pathAside {
			d.restorePath()
		}
	}
	switch o.Kind {
	case DrawFillColor, DrawStrokeColor, DrawShadow:
		d.noteColor(o.Color)
	case DrawImage:
		if o.Tinted() {
			d.noteColor(o.Color)
		}
		if o.data > 0 {
			o.setSampling(d.sampling)
			o.setColorSpace(d.colorSpace)
			if d.shader != nil {
				o.Shader = ShaderPaint{d.shader}
			}
		}
	case DrawFillGradient, DrawStrokeGradient:
		if g := d.OpGradient(&o); g != nil {
			for i := range g.Stops {
				d.noteColor(g.Stops[i].Color)
			}
		}
	case DrawAtlas:
		for _, sp := range d.AtlasSprites(&o) {
			d.noteColor(sp.Color)
		}
		if d.OpImageIndex(&o) > 0 {
			o.setSampling(d.sampling)
			o.setColorSpace(d.colorSpace)
			if d.shader != nil {
				o.Shader = ShaderPaint{d.shader}
			}
		}
	case DrawVertices:
		for _, v := range d.MeshVertices(&o) {
			d.noteColor(v.Color)
		}
		if d.OpImageIndex(&o) > 0 {
			o.setSampling(d.sampling)
			o.setColorSpace(d.colorSpace)
			if d.shader != nil {
				o.Shader = ShaderPaint{d.shader}
			}
		}
	case DrawFillText, DrawStrokeText:
		o.setTextRendering(d.textRendering)
		d.recordFontFamily(d.OpFont(&o).Family)
	}
	o.SetDither(d.dither && o.Kind.Paints())
	d.noBind = false
	d.Ops = append(d.Ops, o)
	if o.Shader.s != nil {
		d.bindLanes(o.Shader.s)
	}
	return d
}

// pathOp records a pure path op that carries no colors, images, gradients,
// shaders, or text, bypassing the general op switch while preserving
// pathAside restoration and Bind semantics.
func (d *Drawing) pathOp(o DrawOp) *Drawing {
	if d.pathAside {
		d.restorePath()
	}
	d.noBind = false
	d.Ops = append(d.Ops, o)
	return d
}

// stateOp records a state-only op that never touches the current path, never
// paints, and carries no colors, images, gradients, shaders, or text. It is
// not inlined: a drawing calls such methods hundreds of times, and each call
// would carry a copy of the append.
//
//go:noinline
func (d *Drawing) stateOp(o DrawOp) *Drawing {
	d.noBind = false
	d.Ops = append(d.Ops, o)
	return d
}

func (d *Drawing) Save() *Drawing {
	d.saved = append(d.saved, savedDrawing{d.sampling, d.colorSpace, d.shader, d.textRendering, d.dither, d.textAlign, d.textAlignSet, d.textBaseline})
	return d.stateOp(DrawOp{Kind: DrawSave})
}

func (d *Drawing) Restore() *Drawing {
	if n := len(d.saved); n != 0 {
		s := d.saved[n-1]
		d.saved[n-1] = savedDrawing{}
		d.saved = d.saved[:n-1]
		d.sampling, d.colorSpace, d.shader, d.textRendering, d.dither, d.textAlign, d.textAlignSet, d.textBaseline = s.sampling, s.colorSpace, s.shader, s.textRendering, s.dither, s.textAlign, s.textAlignSet, s.textBaseline
	}
	return d.stateOp(DrawOp{Kind: DrawRestore})
}

// SetImageSmoothing selects how subsequent image draws scale raster images.
// Smoothing is on by default. Save and Restore keep this setting.
func (d *Drawing) SetImageSmoothing(enabled bool) *Drawing {
	d.sampling = ImageSamplingSmooth
	if !enabled {
		d.sampling = ImageSamplingNearest
	}
	return d
}

// SetColorSpace selects the color space for subsequent image draws. When
// ImageColorSpaceSRGB (the zero value), each draw uses its ImageSource.ColorSpace;
// a non-zero value overrides the source's color space. Save and Restore keep
// this setting.
func (d *Drawing) SetColorSpace(cs ImageColorSpace) *Drawing {
	d.colorSpace = cs
	return d
}

func (d *Drawing) Translate(x, y float32) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawTranslate, X: x, Y: y})
}

func (d *Drawing) Scale(x, y float32) *Drawing { return d.stateOp(DrawOp{Kind: DrawScale, X: x, Y: y}) }

func (d *Drawing) Rotate(radians float32) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawRotate, X1: radians})
}

// Transform multiplies the transform by the matrix that maps (x, y) to
// (a*x + c*y + e, b*x + d*y + f), as the web's transform.
func (d *Drawing) Transform(a, b, c, dd, e, f float32) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawTransform, X1: a, Y1: b, X2: c, Y2: dd, X: e, Y: f})
}

// SetTransform replaces the transform with that matrix, as the web's
// setTransform.
func (d *Drawing) SetTransform(a, b, c, dd, e, f float32) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawSetTransform, X1: a, Y1: b, X2: c, Y2: dd, X: e, Y: f})
}

// ResetTransform goes back to the canvas's own coordinates.
func (d *Drawing) ResetTransform() *Drawing { return d.SetTransform(1, 0, 0, 1, 0, 0) }

//go:noinline
func (d *Drawing) BeginPath() *Drawing {
	d.pathAside = false
	d.noBind = false
	d.Ops = append(d.Ops, DrawOp{Kind: DrawBeginPath})
	return d
}

func (d *Drawing) MoveTo(x, y float32) *Drawing {
	return d.pathOp(DrawOp{Kind: DrawMoveTo, X: x, Y: y})
}

func (d *Drawing) LineTo(x, y float32) *Drawing {
	return d.pathOp(DrawOp{Kind: DrawLineTo, X: x, Y: y})
}

func (d *Drawing) ClosePath() *Drawing { return d.pathOp(DrawOp{Kind: DrawClosePath}) }

// Fill fills the current path by the nonzero rule.
func (d *Drawing) Fill() *Drawing {
	var flags uint8
	if d.dither {
		flags = drawFlagDither
	}
	return d.pathOp(DrawOp{Kind: DrawFill, flags: flags})
}

// FillEvenOdd fills the current path by the even-odd rule.
func (d *Drawing) FillEvenOdd() *Drawing {
	flags := drawFlagBool
	if d.dither {
		flags |= drawFlagDither
	}
	return d.pathOp(DrawOp{Kind: DrawFill, flags: flags})
}

func (d *Drawing) Stroke() *Drawing {
	var flags uint8
	if d.dither {
		flags = drawFlagDither
	}
	return d.pathOp(DrawOp{Kind: DrawStroke, flags: flags})
}

// Clip clips later drawing to the current path, by the nonzero rule.
func (d *Drawing) Clip() *Drawing { return d.pathOp(DrawOp{Kind: DrawClip}) }

// ClipEvenOdd clips by the even-odd rule.
func (d *Drawing) ClipEvenOdd() *Drawing {
	return d.pathOp(DrawOp{Kind: DrawClip, flags: drawFlagBool})
}

// QuadTo adds a quadratic curve through control point (cx, cy).
func (d *Drawing) QuadTo(cx, cy, x, y float32) *Drawing {
	return d.pathOp(DrawOp{Kind: DrawQuadTo, X1: cx, Y1: cy, X: x, Y: y})
}

// CubicTo adds a cubic curve through control points 1 and 2.
func (d *Drawing) CubicTo(x1, y1, x2, y2, x, y float32) *Drawing {
	return d.pathOp(DrawOp{Kind: DrawCubicTo, X1: x1, Y1: y1, X2: x2, Y2: y2, X: x, Y: y})
}

// Arc adds an arc of radius r around (x, y) from angle a0 to a1, joined
// to the path by a line. A negative radius adds nothing.
func (d *Drawing) Arc(x, y, r, a0, a1 float32, ccw bool) *Drawing {
	if r < 0 {
		d.noBind = true
		return d
	}
	return d.pathOp(DrawOp{Kind: DrawArc, X: x, Y: y, X1: r, Y1: a0, X2: a1, flags: drawFlags(ccw)})
}

// ArcTo adds an arc of radius r touching the line from the current point
// to (x1, y1) and the line from there to (x2, y2), joined to the path by
// a line, as the web's arcTo. A negative radius adds nothing.
func (d *Drawing) ArcTo(x1, y1, x2, y2, r float32) *Drawing {
	if r < 0 {
		d.noBind = true
		return d
	}
	t := d.tracked()
	if !t.has {
		return d.MoveTo(x1, y1)
	}
	inv, ok := t.st.m.invert()
	if !ok {
		d.noBind = true
		return d
	}
	p0 := inv.apply(t.cur)
	d.restorePath()
	d.noBind = false
	d.Ops = appendArcTo(d.Ops, p0, x1, y1, x2, y2, r)
	return d
}

// EllipseArc adds an arc of the ellipse around (x, y) with radii rx and
// ry turned by rotation, from angle a0 to a1, joined to the path by a
// line, as the web's ellipse. Its curves are cubic Béziers. If either
// radius is negative, it adds nothing.
func (d *Drawing) EllipseArc(x, y, rx, ry, rotation, a0, a1 float32, ccw bool) *Drawing {
	if rx < 0 || ry < 0 {
		d.noBind = true
		return d
	}
	has := d.tracked().has
	d.restorePath()
	d.noBind = false
	d.Ops = appendEllipseArc(d.Ops, has, x, y, rx, ry, rotation, a0, a1, ccw)
	return d
}

func (d *Drawing) Rect(x, y, w, h float32) *Drawing {
	return d.pathOp(DrawOp{Kind: DrawRect, X: x, Y: y, W: w, H: h})
}

// RoundRect adds a rectangle with corners of radius r.
func (d *Drawing) RoundRect(x, y, w, h, r float32) *Drawing {
	return d.pathOp(DrawOp{Kind: DrawRoundRect, X: x, Y: y, W: w, H: h, X1: r})
}

// RoundRectCorners adds a rectangle with a radius for each corner, from
// the top left one clockwise, scaled down together where they overlap,
// as the web's roundRect.
func (d *Drawing) RoundRectCorners(x, y, w, h, topLeft, topRight, bottomRight, bottomLeft float32) *Drawing {
	d.restorePath()
	d.noBind = false
	d.Ops = appendRoundRect(d.Ops, x, y, w, h, [4]float32{topLeft, topRight, bottomRight, bottomLeft})
	return d
}

// Ellipse adds the whole ellipse around (x, y) with radii rx and ry, as a
// subpath of its own. If either radius is negative, it adds nothing.
func (d *Drawing) Ellipse(x, y, rx, ry float32) *Drawing {
	if rx < 0 || ry < 0 {
		d.noBind = true
		return d
	}
	return d.pathOp(DrawOp{Kind: DrawEllipse, X: x, Y: y, X1: rx, Y1: ry})
}

// FillPath fills p by rule, leaving the current path as it is.
func (d *Drawing) FillPath(p *Path, rule FillRule) *Drawing {
	return d.withPath(p, DrawOp{Kind: DrawFill, flags: drawFlags(rule == EvenOdd)})
}

// StrokePath strokes p, leaving the current path as it is.
func (d *Drawing) StrokePath(p *Path) *Drawing { return d.withPath(p, DrawOp{Kind: DrawStroke}) }

// ClipPath clips later drawing to p by rule, leaving the current path as
// it is.
func (d *Drawing) ClipPath(p *Path, rule FillRule) *Drawing {
	return d.withPath(p, DrawOp{Kind: DrawClip, flags: drawFlags(rule == EvenOdd)})
}

// withPath runs use on p as the path. The current path stays the track's
// and leaves the recording until an op builds on it or uses it
// (restorePath), so a run of FillRects after a long line records each
// rectangle alone.
func (d *Drawing) withPath(p *Path, use DrawOp) *Drawing {
	t := d.tracked()
	d.noBind = false
	d.Ops = append(d.Ops, DrawOp{Kind: DrawBeginPath})
	if p != nil {
		d.Ops = append(d.Ops, p.ops...)
	}
	use.SetDither(d.dither && use.Kind.Paints())
	d.Ops = append(d.Ops, use, DrawOp{Kind: DrawBeginPath})
	// The track skips them: a path's ops change neither the transform
	// nor the current path.
	t.at = len(d.Ops)
	d.pathAside = len(t.pathOps) > 0
	return d
}

// restorePath records the current path a FillPath left aside again
// where it was built, under the transforms it was built in.
func (d *Drawing) restorePath() {
	if !d.pathAside {
		return
	}
	d.pathAside = false
	t := d.tracked()
	saved := t.pathOps
	// What follows builds the path again, in the track too.
	t.segs, t.pathOps, t.has = t.segs[:0], nil, false
	d.Save()
	m := t.st.m
	for _, po := range saved {
		if po.m != m {
			m = po.m
			d.op(DrawOp{Kind: DrawSetTransform, X1: float32(m.a), Y1: float32(m.b), X2: float32(m.c),
				Y2: float32(m.d), X: float32(m.e), Y: float32(m.f)})
		}
		at := len(d.Ops)
		d.op(d.Ops[po.op])
		for _, s := range d.Slots {
			if s.Op == po.op {
				s.Op = at
				d.Slots = append(d.Slots, s)
			}
		}
	}
	d.Restore()
}

func (d *Drawing) SetFillColor(c Color) *Drawing {
	if c.IsDeferred() {
		d.noteColor(c)
	}
	return d.stateOp(DrawOp{Kind: DrawFillColor, Color: c})
}

func (d *Drawing) SetStrokeColor(c Color) *Drawing {
	if c.IsDeferred() {
		d.noteColor(c)
	}
	return d.stateOp(DrawOp{Kind: DrawStrokeColor, Color: c})
}

// FillFromView fills with the canvas view's Fill style, inherited as CSS
// inherits it, or with initial where no view sets one.
func (d *Drawing) FillFromView(initial Paint) *Drawing {
	d.ViewPaints = append(d.ViewPaints, ViewPaint{Op: len(d.Ops), Kind: ViewFill, Initial: initial})
	if initial.kind == deferredPaint {
		d.noteColor(initial.color)
	}
	return d.SetFillColor(initial.Color(0))
}

// StrokeFromView strokes with the canvas view's Stroke style, or with
// initial where no view sets one.
func (d *Drawing) StrokeFromView(initial Paint) *Drawing {
	d.ViewPaints = append(d.ViewPaints, ViewPaint{Op: len(d.Ops), Kind: ViewStroke, Initial: initial})
	if initial.kind == deferredPaint {
		d.noteColor(initial.color)
	}
	return d.SetStrokeColor(initial.Color(0))
}

// LineWidthFromView sets the line width to the canvas view's
// StrokeWidth style, 1 where no view sets one.
func (d *Drawing) LineWidthFromView() *Drawing {
	d.ViewPaints = append(d.ViewPaints, ViewPaint{Op: len(d.Ops), Kind: ViewStrokeWidth})
	return d.SetLineWidth(1)
}

// LineDashFromView dashes lines as the canvas view's StrokeDash style
// says, solid where no view sets one.
func (d *Drawing) LineDashFromView() *Drawing {
	d.ViewPaints = append(d.ViewPaints, ViewPaint{Op: len(d.Ops), Kind: ViewStrokeDash})
	return d.SetLineDash()
}

// FillBackgroundFromView fills the current path with the canvas view's
// background, Background and Gradients, placed over area as over a box of
// that size, as CSS's clip-path shows a box's background. The view then
// draws no background of its own, so a canvas that takes it draws it once,
// inside its shapes; one with nothing to fill yet records this over an
// empty path, so its view never shows the background as a box.
func (d *Drawing) FillBackgroundFromView(area Bounds) *Drawing {
	d.Save().SetFillColor(0)
	d.ViewPaints = append(d.ViewPaints, ViewPaint{Op: len(d.Ops), Kind: ViewBackground, Area: area})
	return d.Fill().Restore()
}

// SetFillGradient fills with g until the next SetFillColor.
func (d *Drawing) SetFillGradient(g *CanvasGradient) *Drawing {
	d.SetFillColor(g.first())
	return d.op(DrawOp{Kind: DrawFillGradient, data: d.addGradient(g)})
}

// SetStrokeGradient strokes with g until the next SetStrokeColor.
func (d *Drawing) SetStrokeGradient(g *CanvasGradient) *Drawing {
	d.SetStrokeColor(g.first())
	return d.op(DrawOp{Kind: DrawStrokeGradient, data: d.addGradient(g)})
}

func (g *CanvasGradient) first() Color {
	if g == nil || len(g.Stops) == 0 {
		return 0
	}
	return g.Stops[0].Color
}

func (d *Drawing) SetLineWidth(w float32) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawLineWidth, W: w})
}

func (d *Drawing) SetLineCap(c LineCap) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawLineCap, attr: uint8(c)})
}

func (d *Drawing) SetLineJoin(j LineJoin) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawLineJoin, attr: uint8(j)})
}

// SetMiterLimit sets how far miter joins reach, in line widths; 10 by
// default.
func (d *Drawing) SetMiterLimit(limit float32) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawMiterLimit, W: limit})
}

// SetLineDash dashes strokes with lengths of dash and gap in turn, an odd
// list repeated to make it even; none is solid.
func (d *Drawing) SetLineDash(lengths ...float32) *Drawing {
	for _, l := range lengths {
		if l < 0 || l != l || math.IsInf(float64(l), 0) {
			return d
		}
	}
	if len(lengths) == 0 {
		return d.stateOp(DrawOp{Kind: DrawLineDash})
	}
	dash := LineDash(slices.Clone(lengths))
	if len(dash)%2 == 1 {
		dash = append(dash, dash...)
	}
	return d.stateOp(DrawOp{Kind: DrawLineDash, data: d.addDash(&dash)})
}

// SetLineDashOffset starts the dashes offset into their pattern.
func (d *Drawing) SetLineDashOffset(offset float32) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawLineDashOffset, W: offset})
}

// SetAlpha sets the global alpha applied to later drawing until the next
// SetAlpha or Restore, as the web's globalAlpha: calling it again replaces
// the current alpha rather than multiplying it. Alpha starts at 1, and Save
// and Restore keep this setting.
func (d *Drawing) SetAlpha(alpha float32) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawAlpha, X1: alpha})
}

// SetComposite sets how later drawing mixes with the canvas.
func (d *Drawing) SetComposite(c CompositeOp) *Drawing {
	return d.stateOp(DrawOp{Kind: DrawComposite, attr: uint8(c)})
}

// SetShadow shadows later drawing in color, offset by dx, dy and blurred
// by blur (twice the Gaussian's deviation), in the canvas's own points
// whatever the transform. A transparent color draws none.
func (d *Drawing) SetShadow(color Color, dx, dy, blur float32) *Drawing {
	if color.IsDeferred() {
		d.noteColor(color)
	}
	return d.stateOp(DrawOp{Kind: DrawShadow, Color: color, X: dx, Y: dy, X1: max(blur, 0)})
}

// SetTextAlign sets where later texts sit along the point they are drawn
// at: start and left put it at their left end, end and right at their
// right end, center at their middle.
func (d *Drawing) SetTextAlign(a TextAlign) *Drawing {
	d.textAlign = a
	d.textAlignSet = true
	return d.stateOp(DrawOp{Kind: DrawTextAlign, attr: uint8(a)})
}

// SetTextRendering sets how later texts' glyphs are placed, as the web's
// textRendering: TextRenderingGeometricPrecision keeps them at their exact
// positions, unsnapped to the pixel grid, so text that moves, scales or
// rotates by fractions of a pixel moves smoothly and its fill stays on its
// stroke. Save and Restore keep this setting.
func (d *Drawing) SetTextRendering(r TextRendering) *Drawing {
	d.textRendering = r
	return d
}

// SetDither sets whether later shadows, gradients and shader paints are
// dithered: a fixed pattern of less than one color level hides the steps of
// wide, faint ramps. Solid colors stay exact. It is off by default, which
// leaves gradients as the platform draws them. Save and Restore keep this
// setting.
func (d *Drawing) SetDither(on bool) *Drawing {
	if on {
		if h, ok := CanvasDitherHost.(CanvasDitherer); ok {
			h.EnableCanvasDither()
		}
	}
	d.dither = on
	return d
}

// SetTextBaseline sets which line of later texts the point they are
// drawn at sits on.
func (d *Drawing) SetTextBaseline(b TextBaseline) *Drawing {
	d.textBaseline = b
	return d.stateOp(DrawOp{Kind: DrawTextBaseline, attr2: uint8(b)})
}

// FillText draws text at (x, y), placed by the text alignment and
// baseline: its baseline's start, by default.
func (d *Drawing) FillText(text string, x, y float32, font Font) *Drawing {
	return d.drawText(DrawFillText, text, x, y, font)
}

// StrokeText draws text's outline with the stroke settings, placed as
// FillText places it.
func (d *Drawing) StrokeText(text string, x, y float32, font Font) *Drawing {
	return d.drawText(DrawStrokeText, text, x, y, font)
}

func (d *Drawing) drawText(kind DrawKind, text string, x, y float32, font Font) *Drawing {
	font = drawFont(font)
	align, baseline := d.currentTextAlign(), d.textBaseline
	op := DrawOp{Kind: kind, X: x, Y: y, data: d.addText(text, font), attr: uint8(align), attr2: uint8(baseline)}
	if align == TextAlignCenter || align == TextAlignEnd || align == TextAlignRight ||
		baseline != BaselineAlphabetic {
		m := d.TextMetrics(text, font)
		switch align {
		case TextAlignCenter:
			op.X1 = -m.Width / 2
		case TextAlignEnd, TextAlignRight:
			op.X1 = -m.Width
		}
		switch baseline {
		case BaselineTop:
			op.Y1 = m.Ascent
		case BaselineHanging:
			op.Y1 = m.Ascent * 0.8
		case BaselineMiddle:
			op.Y1 = (m.Ascent - m.Descent) / 2
		case BaselineIdeographic, BaselineBottom:
			op.Y1 = -m.Descent
		}
	}
	return d.op(op)
}

func drawFont(font Font) Font {
	font = metricsFont(font)
	if len(font.Axes) > 0 {
		font.Axes = maps.Clone(font.Axes)
	} else {
		font.Axes = nil
	}
	if len(font.Features) > 0 {
		font.Features = maps.Clone(font.Features)
	} else {
		font.Features = nil
	}
	return font
}

func metricsFont(font Font) Font {
	if font.Size == 0 {
		font.Size = DefaultFontSize
	}
	if font.Weight == 0 {
		font.Weight = FontWeightNormal
	}
	font.Variant &^= FontVariantNormal
	return font
}

// textKey is a text measured in a font.
type textKey struct {
	text string
	font FontKey
}

// textMetricsCacheLimit is how many entries one generation of
// TextMetricsCache holds before rotating older entries out.
const textMetricsCacheLimit = 1024

// TextMetricsCache caches Drawing.TextMetrics results and trailing-space mark
// widths across frames for one text engine. Two bounded generations keep
// repeated HUD labels hot without unbounded growth when dynamic text changes
// every frame. Callers reset it when available fonts change.
type TextMetricsCache struct {
	now, old map[textKey]TextMetrics
	marks    map[FontKey]float32 // widthMark's width, by font
	attr     AttributedText      // reused scratch for firstLine
}

// Reset drops cached measurements while keeping map capacity.
func (c *TextMetricsCache) Reset() {
	if c == nil {
		return
	}
	clear(c.now)
	clear(c.old)
	clear(c.marks)
}

func (c *TextMetricsCache) get(key textKey) (TextMetrics, bool) {
	if c == nil {
		return TextMetrics{}, false
	}
	if m, ok := c.now[key]; ok {
		return m, true
	}
	if m, ok := c.old[key]; ok {
		c.put(key, m)
		return m, true
	}
	return TextMetrics{}, false
}

func (c *TextMetricsCache) put(key textKey, m TextMetrics) {
	if c.now == nil {
		c.now = make(map[textKey]TextMetrics)
	}
	if len(c.now) >= textMetricsCacheLimit {
		if c.old == nil {
			c.old = make(map[textKey]TextMetrics)
		}
		c.old, c.now = c.now, c.old
		clear(c.now)
	}
	c.now[key] = m
}

func (c *TextMetricsCache) clearAttr() {
	if c != nil {
		c.attr = AttributedText{}
	}
}

// Measure measures text in font with engine, using c when non-nil.
func (c *TextMetricsCache) Measure(engine TextEngine, text string, font Font) TextMetrics {
	font = metricsFont(font)
	fk := FontKeyOf(font)
	key := textKey{text, fk}
	if m, ok := c.get(key); ok {
		return m
	}
	var m TextMetrics
	if engine != nil {
		// An empty line still has the font's extent.
		line := c.firstLine(engine, cmp.Or(text, " "), font)
		m.Ascent, m.Descent, m.LineHeight = float32(line.Ascender), float32(line.Descender),
			float32(line.Bounds.Size.Height)
		m.Width = c.advanceLine(engine, text, font, fk, line)
	} else {
		size := float32(font.Size)
		m = TextMetrics{Width: 0.6 * size * float32(utf8.RuneCountInString(text)), Ascent: 0.8 * size,
			Descent: 0.2 * size, LineHeight: 1.2 * size}
	}
	if c != nil {
		c.put(key, m)
	}
	return m
}

// MeasureText returns the advance width of text in font, its trailing
// white space included, as a browser's measureText counts it.
func (d *Drawing) MeasureText(text string, font Font) float32 {
	return d.TextMetrics(text, font).Width
}

// TextMetrics measures text in font with the platform's text engine, as
// its first line lays it out; without one it approximates: every
// character 0.6 of the font size wide, an ascent of 0.8 and a descent of
// 0.2 of it.
func (d *Drawing) TextMetrics(text string, font Font) TextMetrics {
	d.recordFontFamily(font.Family)
	if d.metrics == nil {
		d.metrics = &TextMetricsCache{}
	}
	return d.metrics.Measure(d.text, text, font)
}

// widthMark closes a text ending in white space while it is measured.
const widthMark = "x"

// advanceLine returns how far text advances on its first line in font, its
// trailing white space included, taking the width of line, which firstLine
// laid out for the same text. Measuring the text again to read its width
// would lay it out a second time, which on Windows builds another DirectWrite
// layout for every measurement.
//
// Engines lay a line out without the white space at its end, which hangs past
// the line as in CSS, so a text ending in it is measured with a mark after it,
// less the mark.
func (c *TextMetricsCache) advanceLine(engine TextEngine, text string, font Font, fk FontKey, line TextLine) float32 {
	if text == "" {
		return 0
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	if !unicode.IsSpace(last) || MandatoryBreak(last) {
		return float32(line.Bounds.Size.Width)
	}
	w := float32(c.firstLine(engine, text+widthMark, font).Bounds.Size.Width) - c.markWidth(engine, font, fk)
	return max(w, 0)
}

// markWidth returns how wide widthMark is in font. Every text ending in white
// space needs it, and it does not change until fonts do, so it is measured
// once per font rather than once per such text.
func (c *TextMetricsCache) markWidth(engine TextEngine, font Font, fk FontKey) float32 {
	if c != nil {
		if w, ok := c.marks[fk]; ok {
			return w
		}
	}
	w := float32(c.firstLine(engine, widthMark, font).Bounds.Size.Width)
	if c != nil {
		if c.marks == nil {
			c.marks = map[FontKey]float32{}
		} else if len(c.marks) >= textMetricsCacheLimit {
			clear(c.marks)
		}
		c.marks[fk] = w
	}
	return w
}

// firstLine lays text out unwrapped in font and returns its first line;
// an engine that reports no lines gives its measured size, the em box's
// split of the font size and no width past the box.
func (c *TextMetricsCache) firstLine(engine TextEngine, text string, font Font) TextLine {
	var attr *AttributedText
	if c != nil {
		attr = &c.attr
		defer c.clearAttr()
	} else {
		attr = &AttributedText{}
	}
	*attr = AttributedText{Text: text, Style: TextStyle{Font: font, Color: RGB(0x000000), Align: TextAlignStart}}
	p := engine.Prepare(attr)
	defer p.Release()
	fit := p.Measure(Auto)
	l := p.Layout(fit)
	defer l.Release()
	if ll, ok := l.(interface{ TextLines() []TextLine }); ok {
		if lines := ll.TextLines(); len(lines) > 0 {
			return lines[0]
		}
	}
	size := float32(font.Size)
	return TextLine{Bounds: Bounds{Size: fit}, Ascender: Points(0.8 * size), Descender: Points(0.2 * size)}
}

// FillRect fills a rectangle with the fill paint, leaving the current
// path as it is.
func (d *Drawing) FillRect(x, y, w, h float32) *Drawing {
	return d.withRect(x, y, w, h, DrawOp{Kind: DrawFill})
}

// StrokeRect strokes a rectangle, leaving the current path as it is.
func (d *Drawing) StrokeRect(x, y, w, h float32) *Drawing {
	return d.withRect(x, y, w, h, DrawOp{Kind: DrawStroke})
}

// withRect records use on the rectangle x, y, w, h as the path, leaving
// the current path as withPath does.
func (d *Drawing) withRect(x, y, w, h float32, use DrawOp) *Drawing {
	t := d.tracked()
	d.noBind = false
	use.SetDither(d.dither && use.Kind.Paints())
	d.Ops = append(d.Ops, DrawOp{Kind: DrawBeginPath}, DrawOp{Kind: DrawRect, X: x, Y: y, W: w, H: h}, use, DrawOp{Kind: DrawBeginPath})
	// The track skips them: a path's ops change neither the transform
	// nor the current path.
	t.at = len(d.Ops)
	d.pathAside = len(t.pathOps) > 0
	return d
}

// Clear makes a rectangle transparent.
func (d *Drawing) Clear(x, y, w, h float32) *Drawing {
	return d.op(DrawOp{Kind: DrawClear, X: x, Y: y, W: w, H: h})
}

// DrawImage draws img at (x, y) at its natural size.
func (d *Drawing) DrawImage(img ImageSource, x, y float32) *Drawing {
	return d.op(DrawOp{Kind: DrawImage, data: d.addImage(img), X: x, Y: y})
}

// DrawImageIn draws img stretched into the rectangle x, y, w, h.
func (d *Drawing) DrawImageIn(img ImageSource, x, y, w, h float32) *Drawing {
	if w == 0 && h == 0 {
		return d
	}
	return d.op(DrawOp{Kind: DrawImage, data: d.addImage(img), X: x, Y: y, W: w, H: h})
}

// DrawImageFrom draws the part sx, sy, sw, sh of img, in its own points,
// stretched into the rectangle x, y, w, h.
func (d *Drawing) DrawImageFrom(img ImageSource, sx, sy, sw, sh, x, y, w, h float32) *Drawing {
	if w == 0 && h == 0 || sw == 0 && sh == 0 {
		return d
	}
	return d.op(DrawOp{Kind: DrawImage, data: d.addImage(img), X1: sx, Y1: sy, X2: sw, Y2: sh, X: x, Y: y, W: w, H: h})
}

// DrawSVG draws svg at (x, y) at its intrinsic size, respecting its
// preserveAspectRatio and leaving the drawing's state and current path
// unchanged. Every currentColor takes the drawing's current fill color (or
// black when none is set), and <text> elements are measured and drawn by the
// platform's text engine.
func (d *Drawing) DrawSVG(svg *SVG, x, y float32) *Drawing {
	if svg == nil {
		d.noBind = true
		return d
	}
	w, h := svg.Size()
	return d.DrawSVGIn(svg, x, y, float32(w), float32(h))
}

// DrawSVGIn draws svg fitted into the rectangle (x, y, w, h), respecting its
// preserveAspectRatio and leaving the drawing's state and current path
// unchanged. Every currentColor takes the drawing's current fill color (or
// black when none is set), and <text> elements are measured and drawn by the
// platform's text engine.
func (d *Drawing) DrawSVGIn(svg *SVG, x, y, w, h float32) *Drawing {
	if svg == nil || w <= 0 || h <= 0 {
		d.noBind = true
		return d
	}
	t := d.tracked()
	hasPath := len(t.pathOps) > 0
	color := t.st.fill
	before := len(d.Ops)
	svg.drawAtHooked(d, x, y, w, h, color)
	if d.dither {
		for i := range d.Ops[before:] {
			op := &d.Ops[before+i]
			op.SetDither(op.Kind.Paints())
		}
	}
	if svg.modifiesPath() {
		d.Ops = append(d.Ops, DrawOp{Kind: DrawBeginPath})
	}
	d.noBind = len(d.Ops) == before
	if hasPath {
		d.pathAside = true
	}
	// The SVG drew inside Save/Restore and cleared its own path, so neither
	// the tracked state nor any saved current path changed.
	t.at = len(d.Ops)
	return d
}

// DrawTintedImage draws img at its natural size, multiplying each image
// channel by tint's corresponding sRGB or opacity channel before compositing.
func (d *Drawing) DrawTintedImage(img ImageSource, tint Color, x, y float32) *Drawing {
	return d.op(DrawOp{Kind: DrawImage, data: d.addImage(img), flags: drawFlagBool, Color: tint, X: x, Y: y})
}

// DrawTintedImageIn draws img into a rectangle with the same tint as DrawTintedImage.
func (d *Drawing) DrawTintedImageIn(img ImageSource, tint Color, x, y, w, h float32) *Drawing {
	if w == 0 && h == 0 {
		return d
	}
	return d.op(DrawOp{Kind: DrawImage, data: d.addImage(img), flags: drawFlagBool, Color: tint, X: x, Y: y, W: w, H: h})
}

// DrawTintedImageFrom draws a part of img with the same tint as DrawTintedImage.
func (d *Drawing) DrawTintedImageFrom(img ImageSource, tint Color, sx, sy, sw, sh, x, y, w, h float32) *Drawing {
	if w == 0 && h == 0 || sw == 0 && sh == 0 {
		return d
	}
	return d.op(DrawOp{Kind: DrawImage, data: d.addImage(img), flags: drawFlagBool, Color: tint,
		X1: sx, Y1: sy, X2: sw, Y2: sh, X: x, Y: y, W: w, H: h})
}

// Bind has the platform play the last operation's argument arg with the
// value of node, every frame it changes, in place of the one recorded.
// The queries and the text placement read the recorded value.
func (d *Drawing) Bind(arg DrawArg, node AnimatedArg) *Drawing {
	if node == nil || d.noBind || len(d.Ops) == 0 || d.Ops[len(d.Ops)-1].Kind == DrawVertices {
		return d
	}
	if id := node.AnimatedNodeID(); id != 0 {
		d.Slots = append(d.Slots, DrawSlot{Op: len(d.Ops) - 1, Arg: arg, Node: id})
	}
	return d
}

// Node names a part of the drawing for assistive technology and tests.
func (d *Drawing) Node(n CanvasNode) *Drawing {
	d.Nodes = append(d.Nodes, n)
	return d
}

// Paint is what SVG's paint properties, Fill and Stroke, paint with: a
// color, nothing or the text color. The zero Paint is unset, so the
// property inherits.
type Paint struct {
	kind  viewPaintKind
	color Color
}

type viewPaintKind uint8

const (
	unsetPaint viewPaintKind = iota
	noPaint
	currentPaint
	colorPaint
	deferredPaint
)

var (
	// PaintNone paints nothing.
	PaintNone = Paint{kind: noPaint}
	// PaintCurrentColor paints with the text color, CSS's currentColor.
	PaintCurrentColor = Paint{kind: currentPaint}
)

// PaintColor paints with c.
func PaintColor(c Color) Paint {
	if c == CurrentColor {
		return PaintCurrentColor
	}
	if c.IsDeferred() {
		return paintDeferred(c)
	}
	return Paint{kind: colorPaint, color: c}
}

func paintDeferred(c Color) Paint {
	if !c.IsDeferred() {
		return Paint{}
	}
	if c == CurrentColor {
		return PaintCurrentColor
	}
	return Paint{kind: deferredPaint, color: c}
}

// IsSet reports whether p is set.
func (p Paint) IsSet() bool { return p.kind != unsetPaint }

// Equal reports whether p and o describe the same paint.
func (p Paint) Equal(o Paint) bool {
	return p == o
}

// WriteHash writes a structural hash of p into h.
func (p Paint) WriteHash(h *maphash.Hash) {
	maphash.WriteComparable(h, p.kind)
	if p.kind == colorPaint || p.kind == deferredPaint {
		maphash.WriteComparable(h, p.color)
	}
}

// Color returns the color p paints with, current being the text color;
// nothing is transparent.
func (p Paint) Color(current Color) Color {
	switch p.kind {
	case currentPaint:
		return current
	case colorPaint:
		return p.color
	case deferredPaint:
		return ResolveColor(p.color, current, nil)
	}
	return 0
}

// PaintUsesPalette reports whether p carries a deferred color that depends on
// the active theme Palette.
func PaintUsesPalette(p Paint) bool {
	return p.kind == deferredPaint && ColorUsesPalette(p.color)
}

// ResolvePaintPalette returns p with any palette-dependent deferred color
// resolved to a concrete PaintColor against current and pal.
func ResolvePaintPalette(p Paint, current Color, pal ColorLookup) Paint {
	if p.kind == deferredPaint && ColorUsesPalette(p.color) {
		return PaintColor(ResolveColor(p.color, current, pal))
	}
	return p
}

// PaintStyle is the SVG paint properties a canvas view inherits.
type PaintStyle struct {
	Fill, Stroke Paint
	// StrokeWidth is the line width; 0 is unset, CSS's initial 1.
	StrokeWidth Points
	// StrokeDash is the dashes and gaps in turn, repeated when odd; nil is
	// unset and empty solid, as are lengths adding up to 0.
	StrokeDash []Points
	// Background and Gradients are the view's own background, which
	// FillBackgroundFromView fills with.
	Background Color
	Gradients  []Gradient
}

// ViewPaintKind is the paint property a ViewPaint takes.
type ViewPaintKind uint8

const (
	ViewFill ViewPaintKind = iota
	ViewStroke
	ViewStrokeWidth
	ViewStrokeDash
	// ViewBackground fills with the view's background: a fill the core
	// expands into one for its color and one for each gradient.
	ViewBackground
)

// ViewPaint is an op of a drawing whose value is its view's paint.
type ViewPaint struct {
	Op   int
	Kind ViewPaintKind
	// Initial is what a fill or stroke paints with where no view sets
	// one.
	Initial Paint
	// Area is the box a background is placed over.
	Area Bounds
}

// HasBackground reports whether d fills shapes with its view's
// background, which the view then does not draw.
func (d *Drawing) HasBackground() bool {
	for _, v := range d.ViewPaints {
		if v.Kind == ViewBackground {
			return true
		}
	}
	return false
}

// Painted returns d with its view paints set from p, current being the
// view's text color, and any CurrentColor values resolved against current, or
// d itself when it needs neither.
func (d *Drawing) Painted(p *PaintStyle, current Color) *Drawing {
	return PaintDrawing(d, p, current, nil)
}

// PaintDrawing returns d with its view paints set from p and any deferred
// semantic theme or CurrentColor values resolved against current and pal, or d
// itself when it needs neither.
func PaintDrawing(d *Drawing, p *PaintStyle, current Color, pal ColorLookup) *Drawing {
	if d == nil || (len(d.ViewPaints) == 0 && !DrawingHasDeferredColors(d)) {
		return d
	}
	var zeroPaint PaintStyle
	if p == nil {
		p = &zeroPaint
	}
	out := &Drawing{Ops: slices.Clone(d.Ops), Images: d.Images, Sprites: d.Sprites, Vertices: d.Vertices,
		Slots: d.Slots, Nodes: d.Nodes, ViewPaints: d.ViewPaints,
		texts: d.texts, gradients: d.gradients, dashes: d.dashes, spans: d.spans,
		Resolution: d.Resolution, Upscale: d.Upscale, text: d.text, shaded: d.shaded, lease: d.lease}
	dashesCloned := false
	for _, v := range d.ViewPaints {
		if v.Op >= len(out.Ops) {
			continue
		}
		op := &out.Ops[v.Op]
		switch v.Kind {
		case ViewFill:
			paint := v.Initial
			if p.Fill.IsSet() {
				paint = p.Fill
			}
			op.Color = ResolvePaintPalette(paint, current, pal).Color(current)
		case ViewStroke:
			paint := v.Initial
			if p.Stroke.IsSet() {
				paint = p.Stroke
			}
			op.Color = ResolvePaintPalette(paint, current, pal).Color(current)
		case ViewStrokeWidth:
			op.W = 1
			if p.StrokeWidth != 0 {
				op.W = float32(p.StrokeWidth)
			}
		case ViewStrokeDash:
			dash := strokeDash(p.StrokeDash)
			if dash == nil {
				op.data = 0
			} else {
				if !dashesCloned {
					out.dashes = slices.Clone(d.dashes)
					dashesCloned = true
				}
				op.data = out.addDash(dash)
			}
		}
	}
	gradsCloned := false
	if DrawingHasDeferredColors(d) {
		for i := range out.Ops {
			op := &out.Ops[i]
			if op.Color.IsDeferred() {
				op.Color = ResolveColor(op.Color, current, pal)
			}
		}
		var lastSrc, lastDst *CanvasGradient
		for i, g := range d.gradients {
			if g == nil {
				continue
			}
			var resolved *CanvasGradient
			if g == lastSrc {
				resolved = lastDst
			} else {
				resolved = resolveCanvasGradient(g, current, pal)
				lastSrc, lastDst = g, resolved
			}
			if resolved != g {
				if !gradsCloned {
					out.gradients = slices.Clone(d.gradients)
					gradsCloned = true
				}
				out.gradients[i] = resolved
			}
		}
		var sprites []AtlasSprite
		for i := range d.Sprites {
			if d.Sprites[i].Color.IsDeferred() {
				if sprites == nil {
					sprites = slices.Clone(d.Sprites)
				}
				sprites[i].Color = ResolveColor(d.Sprites[i].Color, current, pal)
			}
		}
		if sprites != nil {
			out.Sprites = sprites
		}
		var verts []CanvasVertex
		for i := range d.Vertices {
			if d.Vertices[i].Color.IsDeferred() {
				if verts == nil {
					verts = slices.Clone(d.Vertices)
				}
				verts[i].Color = ResolveColor(d.Vertices[i].Color, current, pal)
			}
		}
		if verts != nil {
			out.Vertices = verts
		}
	}
	if d.HasBackground() {
		if !gradsCloned && len(p.Gradients) > 0 {
			out.gradients = slices.Clone(out.gradients)
		}
		out.Ops, out.Slots = backgroundFills(out, out.Ops, d.Slots, d.ViewPaints, p)
	}
	return out
}

func resolveCanvasGradient(g *CanvasGradient, current Color, pal ColorLookup) *CanvasGradient {
	for i := range g.Stops {
		if g.Stops[i].Color.IsDeferred() {
			cp := *g
			cp.Stops = slices.Clone(g.Stops)
			for j := i; j < len(cp.Stops); j++ {
				if cp.Stops[j].Color.IsDeferred() {
					cp.Stops[j].Color = ResolveColor(cp.Stops[j].Color, current, pal)
				}
			}
			return &cp
		}
	}
	return g
}

// backgroundFills replaces each background fill of ops with fills of p's
// background, its color first and the gradients over it, the first on
// top, and moves slots past them along.
func backgroundFills(d *Drawing, ops []DrawOp, slots []DrawSlot, paints []ViewPaint, p *PaintStyle) ([]DrawOp, []DrawSlot) {
	out := make([]DrawOp, 0, len(ops)+2*len(p.Gradients))
	areas := map[int]Bounds{}
	for _, v := range paints {
		if v.Kind == ViewBackground {
			areas[v.Op] = v.Area
		}
	}
	// at[i] is where op i went.
	at := make([]int, len(ops))
	for i, op := range ops {
		at[i] = len(out)
		area, ok := areas[i]
		if !ok {
			out = append(out, op)
			continue
		}
		if p.Background&0xff != 0 {
			out = append(out, DrawOp{Kind: DrawFillColor, Color: p.Background}, op)
		}
		for g := len(p.Gradients) - 1; g >= 0; g-- {
			if cg, ok := backgroundGradient(&p.Gradients[g], area); ok {
				out = append(out, DrawOp{Kind: DrawFillColor, Color: cg.first()}, DrawOp{Kind: DrawFillGradient, data: d.addGradient(cg)}, op)
			}
		}
	}
	moved := make([]DrawSlot, len(slots))
	for i, s := range slots {
		s.Op = at[s.Op]
		moved[i] = s
	}
	return out, moved
}

// backgroundGradient is g placed over area, as a view of area's size
// draws it.
func backgroundGradient(g *Gradient, area Bounds) (*CanvasGradient, bool) {
	gp, ok := g.Paint(area.Size)
	if !ok {
		return nil, false
	}
	x, y := float32(area.Origin.X), float32(area.Origin.Y)
	w, h := float32(area.Size.Width), float32(area.Size.Height)
	switch gp.Kind {
	case GradientRadial:
		// A unit circle stretched to the ellipse's radii.
		cg := CanvasRadial(0, 0, 0, 0, 0, 1, gp.Stops...)
		cg.Transform = [6]float32{max(gp.RX*w, 1e-3), 0, 0, max(gp.RY*h, 1e-3), x + gp.CX*w, y + gp.CY*h}
		return cg, true
	case GradientConic:
		angle := (gp.Angle - 90) * math.Pi / 180
		return CanvasConic(angle, x+gp.CX*w, y+gp.CY*h, gp.Stops...), true
	}
	return CanvasLinear(x+gp.X0*w, y+gp.Y0*h, x+gp.X1*w, y+gp.Y1*h, gp.Stops...), true
}

// strokeDash is the line dash of dashes, solid for none, a negative
// length or lengths adding up to 0.
func strokeDash(dashes []Points) *LineDash {
	var sum Points
	for _, l := range dashes {
		if l < 0 || l != l {
			sum = 0
			break
		}
		sum += l
	}
	if sum <= 0 {
		return nil
	}
	dash := make(LineDash, 0, len(dashes))
	for _, l := range dashes {
		dash = append(dash, float32(l))
	}
	if len(dash)%2 == 1 {
		dash = append(dash, dash...)
	}
	return &dash
}
