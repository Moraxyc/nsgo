//go:build darwin

package apple

import (
	"cmp"
	"context"
	"image"
	"math"
	"slices"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

var (
	cgContextRotateCTM           func(ctx uintptr, a float64)
	cgContextConcatCTM           func(ctx uintptr, m affine)
	cgContextGetCTM              func(ctx uintptr) affine
	cgContextBeginPath           func(ctx uintptr)
	cgContextMoveToPoint         func(ctx uintptr, x, y float64)
	cgContextAddLineToPoint      func(ctx uintptr, x, y float64)
	cgContextAddQuadCurve        func(ctx uintptr, cx, cy, x, y float64)
	cgContextAddCurve            func(ctx uintptr, x1, y1, x2, y2, x, y float64)
	cgContextAddArc              func(ctx uintptr, x, y, r, a0, a1 float64, clockwise int32)
	cgContextAddRect             func(ctx uintptr, r CGRect)
	cgContextAddEllipseInRect    func(ctx uintptr, r CGRect)
	cgContextAddPath             func(ctx, path uintptr)
	cgContextCopyPath            func(ctx uintptr) uintptr
	cgContextIsPathEmpty         func(ctx uintptr) bool
	cgContextClosePath           func(ctx uintptr)
	cgContextFillPath            func(ctx uintptr)
	cgContextEOFillPath          func(ctx uintptr)
	cgContextStrokePath          func(ctx uintptr)
	cgContextClip                func(ctx uintptr)
	cgContextEOClip              func(ctx uintptr)
	cgContextReplacePathStroked  func(ctx uintptr)
	cgContextSetFillColor        func(ctx, color uintptr)
	cgContextSetStrokeColor      func(ctx, color uintptr)
	cgContextSetLineWidth        func(ctx uintptr, w float64)
	cgContextSetLineCap          func(ctx uintptr, c int32)
	cgContextSetLineJoin         func(ctx uintptr, j int32)
	cgContextSetMiterLimit       func(ctx uintptr, l float64)
	cgContextSetAlpha            func(ctx uintptr, a float64)
	cgContextSetBlendMode        func(ctx uintptr, mode int32)
	cgContextClearRect           func(ctx uintptr, r CGRect)
	cgContextFillRect            func(ctx uintptr, r CGRect)
	cgContextSetTextMatrix       func(ctx uintptr, m affine)
	cgContextSetTextDrawingMode  func(ctx uintptr, mode int32)
	cgContextBeginTransparency   func(ctx, aux uintptr)
	cgContextBeginTransparencyIn func(ctx uintptr, r CGRect, aux uintptr)
	cgContextGetPathBoundingBox  func(ctx uintptr) CGRect
	cgContextEndTransparency     func(ctx uintptr)
	cgContextDrawImage           func(ctx uintptr, r CGRect, image uintptr)
	cgContextGetClipBoundingBox  func(ctx uintptr) CGRect
	cgContextClipToMask          func(ctx uintptr, r CGRect, mask uintptr)
	cgGradientCreate             func(space uintptr, components, locations *float64, count uintptr) uintptr
	cgImageCreateWithImageInRect func(image uintptr, r CGRect) uintptr
	cgPathCreateWithRoundedRect  func(r CGRect, rw, rh float64, transform uintptr) uintptr

	cgContextSetInterpolationQuality func(ctx uintptr, quality int32)
)

// Whether CoreGraphics may and should snap glyph positions: bools, 0 or 1.
var (
	cgContextSetAllowsFontSubpixelQuantization func(ctx uintptr, allows int32)
	cgContextSetShouldSubpixelQuantizeFonts    func(ctx uintptr, should int32)
)

// Runs of points and rectangles go by pointer, in one call. The
// gradients' CGPoints are their two fields, which arm64 and x86-64 pass
// as two floats, without the cost of a struct argument.
var (
	cgContextAddLines           func(ctx uintptr, points []CGPoint)
	cgContextAddRects           func(ctx uintptr, rects []CGRect)
	cgContextDrawLinearGradient func(ctx, gradient uintptr, x0, y0, x1, y1 float64, options uint32)
	cgContextDrawRadialGradient func(ctx, gradient uintptr, x0, y0, r0, x1, y1, r1 float64, options uint32)
	cgContextDrawConicGradient  func(ctx, gradient uintptr, x, y, angle float64)
)

// affine is CGAffineTransform.
type affine struct {
	_                structs.HostLayout
	A, B, C, D, X, Y float64
}

func (m affine) invert() affine {
	det := m.A*m.D - m.B*m.C
	if det == 0 {
		return affine{A: 1, D: 1}
	}
	return affine{A: m.D / det, B: -m.B / det, C: -m.C / det, D: m.A / det,
		X: (m.C*m.Y - m.D*m.X) / det, Y: (m.B*m.X - m.A*m.Y) / det}
}

var (
	canvasOnce sync.Once
)

// loadSharedCG registers the minimal CoreGraphics context functions used by
// text, inline backgrounds, picture snapshots and images so canvas.go's full
// drawing machinery only links when an app uses canvases.
func loadSharedCG(cg uintptr) {
	reg := purego.RegisterLibFunc
	registerSyscall(&cgContextBeginPath, cg, "CGContextBeginPath")
	reg(&cgContextMoveToPoint, cg, "CGContextMoveToPoint")
	reg(&cgContextAddLineToPoint, cg, "CGContextAddLineToPoint")
	reg(&cgContextAddQuadCurve, cg, "CGContextAddQuadCurveToPoint")
	reg(&cgContextAddRect, cg, "CGContextAddRect")
	registerSyscall(&cgContextAddPath, cg, "CGContextAddPath")
	registerSyscall(&cgContextFillPath, cg, "CGContextFillPath")
	registerSyscall(&cgContextStrokePath, cg, "CGContextStrokePath")
	registerSyscall(&cgContextClip, cg, "CGContextClip")
	registerSyscall(&cgContextSetFillColor, cg, "CGContextSetFillColorWithColor")
	registerSyscall(&cgContextSetStrokeColor, cg, "CGContextSetStrokeColorWithColor")
	reg(&cgContextSetLineWidth, cg, "CGContextSetLineWidth")
	reg(&cgContextClearRect, cg, "CGContextClearRect")
	reg(&cgContextFillRect, cg, "CGContextFillRect")
	reg(&cgContextDrawImage, cg, "CGContextDrawImage")
	reg(&cgContextGetClipBoundingBox, cg, "CGContextGetClipBoundingBox")
	reg(&cgContextSetInterpolationQuality, cg, "CGContextSetInterpolationQuality")
	reg(&cgContextClipToMask, cg, "CGContextClipToMask")
	reg(&cgImageCreateWithImageInRect, cg, "CGImageCreateWithImageInRect")
	reg(&cgPathCreateWithRoundedRect, cg, "CGPathCreateWithRoundedRect")
	reg(&cgBitmapContextCreateImage, cg, "CGBitmapContextCreateImage")
}

func ensureCanvas() {
	canvasOnce.Do(func() {
		cg := cgLib
		reg := purego.RegisterLibFunc
		reg(&cgContextRotateCTM, cg, "CGContextRotateCTM")
		reg(&cgContextConcatCTM, cg, "CGContextConcatCTM")
		reg(&cgContextGetCTM, cg, "CGContextGetCTM")
		reg(&cgContextAddCurve, cg, "CGContextAddCurveToPoint")
		reg(&cgContextAddArc, cg, "CGContextAddArc")
		reg(&cgContextAddEllipseInRect, cg, "CGContextAddEllipseInRect")
		registerSyscall(&cgContextCopyPath, cg, "CGContextCopyPath")
		registerSyscall(&cgContextIsPathEmpty, cg, "CGContextIsPathEmpty")
		registerSyscall(&cgContextClosePath, cg, "CGContextClosePath")
		registerSyscall(&cgContextEOFillPath, cg, "CGContextEOFillPath")
		registerSyscall(&cgContextEOClip, cg, "CGContextEOClip")
		registerSyscall(&cgContextReplacePathStroked, cg, "CGContextReplacePathWithStrokedPath")
		registerSyscall(&cgContextSetLineCap, cg, "CGContextSetLineCap")
		registerSyscall(&cgContextSetLineJoin, cg, "CGContextSetLineJoin")
		reg(&cgContextSetMiterLimit, cg, "CGContextSetMiterLimit")
		reg(&cgContextSetAlpha, cg, "CGContextSetAlpha")
		registerSyscall(&cgContextSetBlendMode, cg, "CGContextSetBlendMode")
		reg(&cgContextSetTextMatrix, cg, "CGContextSetTextMatrix")
		registerSyscall(&cgContextSetTextDrawingMode, cg, "CGContextSetTextDrawingMode")
		registerSyscall(&cgContextSetAllowsFontSubpixelQuantization, cg, "CGContextSetAllowsFontSubpixelQuantization")
		registerSyscall(&cgContextSetShouldSubpixelQuantizeFonts, cg, "CGContextSetShouldSubpixelQuantizeFonts")
		registerSyscall(&cgContextBeginTransparency, cg, "CGContextBeginTransparencyLayer")
		reg(&cgContextBeginTransparencyIn, cg, "CGContextBeginTransparencyLayerWithRect")
		reg(&cgContextGetPathBoundingBox, cg, "CGContextGetPathBoundingBox")
		registerSyscall(&cgContextEndTransparency, cg, "CGContextEndTransparencyLayer")
		addLines, addRects := symbol(cg, "CGContextAddLines"), symbol(cg, "CGContextAddRects")
		cgContextAddLines = func(ctx uintptr, points []CGPoint) {
			purego.SyscallN(addLines, ctx, uintptr(unsafe.Pointer(unsafe.SliceData(points))), uintptr(len(points)))
		}
		cgContextAddRects = func(ctx uintptr, rects []CGRect) {
			purego.SyscallN(addRects, ctx, uintptr(unsafe.Pointer(unsafe.SliceData(rects))), uintptr(len(rects)))
		}
		reg(&cgContextDrawLinearGradient, cg, "CGContextDrawLinearGradient")
		reg(&cgContextDrawRadialGradient, cg, "CGContextDrawRadialGradient")
		// macOS 14 and iOS 17 draw conic gradients; earlier systems draw
		// them as wedges.
		if _, err := purego.Dlsym(cg, "CGContextDrawConicGradient"); err == nil {
			reg(&cgContextDrawConicGradient, cg, "CGContextDrawConicGradient")
		}
		reg(&cgGradientCreate, cg, "CGGradientCreateWithColorComponents")
		ensureOffscreen()
	})
}

// DrawTopDown runs draw with ctx's state saved and its y axis pointing
// down over a layer height tall; flip turns a y-up context, which Core
// Animation gives a layer whose contents are not flipped, top down. Core
// Graphics offsets shadows in the context's base space, which points down
// when Core Animation flipped the context and up when flip did: draw
// learns which as baseUp.
func DrawTopDown(ctx uintptr, height float64, flip bool, draw func(baseUp bool)) {
	cgContextSaveGState(ctx)
	defer cgContextRestoreGState(ctx)
	if flip {
		cgContextTranslateCTM(ctx, 0, height)
		cgContextScaleCTM(ctx, 1, -1)
	}
	draw(flip)
}

// shadowOffset is a top-down offset in a base space that points up when
// baseUp is set.
func shadowOffset(x, y float64, baseUp bool) CGSize {
	if baseUp {
		y = -y
	}
	return CGSize{Width: x, Height: y}
}

// CGBlendMode of each CompositeOp.
var blendModes = [...]int32{
	driver.CompositeSourceOver:      0,
	driver.CompositeSourceIn:        18,
	driver.CompositeSourceOut:       19,
	driver.CompositeSourceAtop:      20,
	driver.CompositeDestinationOver: 21,
	driver.CompositeDestinationIn:   22,
	driver.CompositeDestinationOut:  23,
	driver.CompositeDestinationAtop: 24,
	driver.CompositeLighter:         27,
	driver.CompositeCopy:            17,
	driver.CompositeXor:             25,
	driver.CompositeMultiply:        1,
	driver.CompositeScreen:          2,
	driver.CompositeOverlay:         3,
	driver.CompositeDarken:          4,
	driver.CompositeLighten:         5,
	driver.CompositeColorDodge:      6,
	driver.CompositeColorBurn:       7,
	driver.CompositeHardLight:       9,
	driver.CompositeSoftLight:       8,
	driver.CompositeDifference:      10,
	driver.CompositeExclusion:       11,
	driver.CompositeHue:             12,
	driver.CompositeSaturation:      13,
	driver.CompositeColor:           14,
	driver.CompositeLuminosity:      15,
}

// textStroke is the CGTextDrawingMode that strokes glyphs.
const textStroke = 1

// canvasState is what Save keeps besides Core Graphics' own state: the
// paints, which text and gradients need, and whether a shadow or an
// operator that clears outside the shape is on.
type canvasState struct {
	fill, stroke         driver.Color
	fillGrad, strokeGrad *driver.CanvasGradient
	shadow               bool
	cast                 driver.DrawOp // DrawShadow, for ditheredShadow
	shadowColor          driver.Color
	shadowOffset         CGSize
	shadowBlur           float64
	clipped              bool
	alpha                float64
	composite            driver.CompositeOp
	// The line style, which a dithered shadow's mask takes.
	width, miter float64
	cap, join    int32
	// dash and phase are the dash pattern, which an offset sets again.
	dash  []float64
	phase float64
}

// CanvasHost is the view a drawing plays in: the screen's pixels a point,
// what draws it again once an image it waits for loads, which Owner
// names so it waits once, and whether the context's base space points up
// (DrawTopDown).
type CanvasHost struct {
	Ratio  float64
	Redraw func()
	Owner  any
	BaseUp bool
	// shadowScale is the units of the context's base space a point, which
	// Core Graphics measures shadows in whatever the transform: 0 for 1, as
	// Core Animation scales a content layer's base space to points, and the
	// pixels a point in a bitmap or CGLayer, whose base space is its pixels.
	shadowScale float64
	// image resolves a windowless render's images without the view cache.
	image func(driver.ImageSource, float64) *loadedImage
}

// Play draws ops into ctx, a view's context with its y axis pointing
// down, as a web canvas would: CoreGraphics adds path points through the
// transform current when they are added, as the canvas does, and a fill,
// stroke or clip keeps the path. d supplies image and atlas buffers when
// ops reference them.
func Play(ctx uintptr, d *driver.Drawing, ops []driver.DrawOp, host CanvasHost) {
	PlayOver(ctx, d, ops, driver.CanvasSplit{}, host)
}

// PlayOver plays ops as Play does, but over their static part drawn
// already (a CanvasLayer): the ops before split.At that split skips set
// only the state.
func PlayOver(ctx uintptr, d *driver.Drawing, ops []driver.DrawOp, split driver.CanvasSplit, host CanvasHost) {
	if ctx == 0 {
		return
	}
	SweepCanvasShadows()
	newPlayer(ctx, d, ops, split, host).run()
}

func newPlayer(ctx uintptr, d *driver.Drawing, ops []driver.DrawOp, split driver.CanvasSplit, host CanvasHost) *player {
	ensureCanvas()
	return &player{ctx: ctx, drawing: d, ops: ops, split: split, base: cgContextGetCTM(ctx), host: host,
		stack: []canvasState{{fill: 0x000000ff, stroke: 0x000000ff, alpha: 1, width: 1, miter: 10}}}
}

func (p *player) run() {
	ctx, ops := p.ctx, p.ops
	cgContextSaveGState(ctx)
	defer cgContextRestoreGState(ctx)
	defer p.releaseColors()
	cgContextBeginPath(ctx)
	p.color(cgContextSetFillColor, 0x000000ff)
	p.color(cgContextSetStrokeColor, 0x000000ff)
	for i := 0; i < len(ops); i++ {
		if p.split.Skips(i, &ops[i]) {
			continue
		}
		if n := p.lines(i); n > 0 {
			i += n - 1
			continue
		}
		p.play(i)
	}
	// What the drawing saved and never restored.
	for range len(p.stack) - 1 {
		cgContextRestoreGState(ctx)
	}
}

// A player calls Core Graphics as few times as it can, as a call can
// cost more than the op it plays draws: a run of lines in one call
// (lines), each color made once (cgColor), whether the path is empty
// asked only where the ops cannot tell (open), and the path the web's
// fill, stroke and clip keep copied only when a later op uses it (keep).
type player struct {
	ctx     uintptr
	drawing *driver.Drawing
	ops     []driver.DrawOp
	split   driver.CanvasSplit // what PlayOver leaves out
	// waited is set when an image the ops draw had not loaded.
	waited bool
	base   affine // the canvas's own coordinates
	host   CanvasHost
	stack  []canvasState
	path   pathState
	// colors are the CGColors made for the drawing, released at its end.
	colors map[driver.Color]uintptr
	// points and rects hold what one call adds.
	points []CGPoint
	rects  []CGRect
	// atlasSlice overrides Drawing.AtlasSprites(op) while ditheredShadow
	// renders one sprite at a time.
	atlasSlice driver.AtlasSprites
}

func (p *player) atlasSprites(op *driver.DrawOp) driver.AtlasSprites {
	if p.atlasSlice != nil {
		return p.atlasSlice
	}
	return p.drawing.AtlasSprites(op)
}

// pathState is what the player knows of the current path.
type pathState uint8

const (
	pathEmpty pathState = iota
	pathOpen
	// pathUnknown follows ops that may add nothing, such as an arc or a
	// rounded rectangle of no size: Core Graphics is asked.
	pathUnknown
)

// open reports whether the current path holds anything.
func (p *player) open() bool {
	if p.path == pathUnknown {
		p.path = pathEmpty
		if !cgContextIsPathEmpty(p.ctx) {
			p.path = pathOpen
		}
	}
	return p.path == pathOpen
}

func (p *player) st() *canvasState { return &p.stack[len(p.stack)-1] }

func (p *player) color(set func(ctx, color uintptr), c driver.Color) { set(p.ctx, p.cgColor(c)) }

// cgColor returns c's CGColor, made once for the drawing. The context
// keeps the colors it is given.
func (p *player) cgColor(c driver.Color) uintptr {
	ref, ok := p.colors[c]
	if !ok {
		if p.colors == nil {
			p.colors = map[driver.Color]uintptr{}
		}
		ref = CGColor(c)
		p.colors[c] = ref
	}
	return ref
}

func (p *player) releaseColors() {
	for _, ref := range p.colors {
		Release(ref)
	}
}

// keep runs fn, a call that uses up the path, at op at, and adds the path
// back when a later op builds on it or uses it.
func (p *player) keep(at int, fn func()) {
	if !p.open() {
		return
	}
	later := false
	for i := at + 1; i < len(p.ops) && p.ops[i].Kind != driver.DrawBeginPath; i++ {
		if p.ops[i].Kind.UsesPath() {
			later = true
			break
		}
	}
	if !later {
		fn()
		p.path = pathEmpty
		return
	}
	path := cgContextCopyPath(p.ctx)
	fn()
	cgContextAddPath(p.ctx, path)
	Release(path)
}

// lines adds the run of lines starting at op at in one call and returns
// how many ops it took, or 0: a MoveTo and the LineTos after it, or
// LineTos from one that starts the path, which moves there. Every
// MoveTo goes this way.
func (p *player) lines(at int) int {
	op := &p.ops[at]
	if op.Kind != driver.DrawMoveTo && (op.Kind != driver.DrawLineTo || p.open()) {
		return 0
	}
	pts := append(p.points[:0], CGPoint{X: float64(op.X), Y: float64(op.Y)})
	n := 1
	for ; at+n < len(p.ops) && p.ops[at+n].Kind == driver.DrawLineTo; n++ {
		o := &p.ops[at+n]
		pts = append(pts, CGPoint{X: float64(o.X), Y: float64(o.Y)})
	}
	cgContextAddLines(p.ctx, pts)
	p.points, p.path = pts, pathOpen
	return n
}

// moveTo starts a subpath at (x, y) without a registered call.
func (p *player) moveTo(x, y float64) {
	p.points = append(p.points[:0], CGPoint{X: x, Y: y})
	cgContextAddLines(p.ctx, p.points)
	p.path = pathOpen
}

// play plays op at; lines takes MoveTos and the LineTos that start a
// path.
func (p *player) play(at int) {
	op := &p.ops[at]
	ctx := p.ctx
	if op.Dither() && p.st().shadow && p.st().composite == driver.CompositeSourceOver &&
		op.Kind != driver.DrawClear && p.ditheredShadow(at) {
		return
	}
	f := func(v float32) float64 { return float64(v) }
	switch op.Kind {
	case driver.DrawSave:
		cgContextSaveGState(ctx)
		p.stack = append(p.stack, *p.st())
	case driver.DrawRestore:
		if len(p.stack) > 1 {
			cgContextRestoreGState(ctx)
			p.stack = p.stack[:len(p.stack)-1]
		}
	case driver.DrawTranslate:
		cgContextTranslateCTM(ctx, f(op.X), f(op.Y))
	case driver.DrawScale:
		cgContextScaleCTM(ctx, f(op.X), f(op.Y))
	case driver.DrawRotate:
		cgContextRotateCTM(ctx, f(op.A()))
	case driver.DrawTransform:
		cgContextConcatCTM(ctx, affine{A: f(op.X1), B: f(op.Y1), C: f(op.X2), D: f(op.Y2), X: f(op.X), Y: f(op.Y)})
	case driver.DrawSetTransform:
		cgContextConcatCTM(ctx, cgContextGetCTM(ctx).invert())
		cgContextConcatCTM(ctx, p.base)
		cgContextConcatCTM(ctx, affine{A: f(op.X1), B: f(op.Y1), C: f(op.X2), D: f(op.Y2), X: f(op.X), Y: f(op.Y)})
	case driver.DrawBeginPath:
		cgContextBeginPath(ctx)
		p.path = pathEmpty
	case driver.DrawLineTo:
		// The path holds points, or lines would have taken the op.
		cgContextAddLineToPoint(ctx, f(op.X), f(op.Y))
	case driver.DrawQuadTo:
		if !p.open() {
			p.moveTo(f(op.X1), f(op.Y1))
		}
		cgContextAddQuadCurve(ctx, f(op.X1), f(op.Y1), f(op.X), f(op.Y))
	case driver.DrawCubicTo:
		if !p.open() {
			p.moveTo(f(op.X1), f(op.Y1))
		}
		cgContextAddCurve(ctx, f(op.X1), f(op.Y1), f(op.X2), f(op.Y2), f(op.X), f(op.Y))
	case driver.DrawArc:
		// With y pointing down, CoreGraphics' clockwise is the
		// canvas's counterclockwise.
		var clockwise int32
		if op.CCW() {
			clockwise = 1
		}
		cgContextAddArc(ctx, f(op.X), f(op.Y), max(f(op.R()), 0), f(op.A0()), f(op.A1()), clockwise)
		p.path = pathUnknown
	case driver.DrawRect:
		p.rects = append(p.rects[:0], Rect(f(op.X), f(op.Y), f(op.W), f(op.H)))
		cgContextAddRects(ctx, p.rects)
		p.moveTo(f(op.X), f(op.Y))
	case driver.DrawRoundRect:
		// From the top edge clockwise on screen, as the web's roundRect
		// goes, so dashes start where they do on the other targets.
		x, y := f(op.X), f(op.Y)
		w, h := max(f(op.W), 0), max(f(op.H), 0)
		r := min(max(f(op.R()), 0), w/2, h/2)
		cgContextMoveToPoint(ctx, x+r, y)
		cgContextAddArc(ctx, x+w-r, y+r, r, -math.Pi/2, 0, 0)
		cgContextAddArc(ctx, x+w-r, y+h-r, r, 0, math.Pi/2, 0)
		cgContextAddArc(ctx, x+r, y+h-r, r, math.Pi/2, math.Pi, 0)
		cgContextAddArc(ctx, x+r, y+r, r, math.Pi, 3*math.Pi/2, 0)
		cgContextClosePath(ctx)
		p.path = pathUnknown
	case driver.DrawEllipse:
		cgContextAddEllipseInRect(ctx, Rect(f(op.X-op.R()), f(op.Y-op.RY()), 2*f(op.R()), 2*f(op.RY())))
		p.path = pathUnknown
	case driver.DrawClosePath:
		if p.open() {
			cgContextClosePath(ctx)
		}
	case driver.DrawFill:
		p.keep(at, func() { p.fillPath(op.EvenOdd()) })
	case driver.DrawStroke:
		p.keep(at, p.strokePath)
	case driver.DrawClip:
		p.st().clipped = true
		p.keep(at, func() {
			if op.EvenOdd() {
				cgContextEOClip(ctx)
			} else {
				cgContextClip(ctx)
			}
		})
	case driver.DrawFillColor:
		p.st().fill, p.st().fillGrad = op.Color, nil
		p.color(cgContextSetFillColor, op.Color)
	case driver.DrawStrokeColor:
		p.st().stroke, p.st().strokeGrad = op.Color, nil
		p.color(cgContextSetStrokeColor, op.Color)
	case driver.DrawFillGradient:
		if g := p.drawing.OpGradient(op); g != nil && len(g.Stops) > 0 {
			p.st().fillGrad = g
		}
	case driver.DrawStrokeGradient:
		if g := p.drawing.OpGradient(op); g != nil && len(g.Stops) > 0 {
			p.st().strokeGrad = g
		}
	case driver.DrawLineWidth:
		p.st().width = f(op.W)
		cgContextSetLineWidth(ctx, f(op.W))
	case driver.DrawLineCap:
		p.st().cap = int32(op.Cap())
		cgContextSetLineCap(ctx, int32(op.Cap()))
	case driver.DrawLineJoin:
		p.st().join = int32(op.Join())
		cgContextSetLineJoin(ctx, int32(op.Join()))
	case driver.DrawMiterLimit:
		p.st().miter = f(op.W)
		cgContextSetMiterLimit(ctx, f(op.W))
	case driver.DrawLineDash:
		var dash []float64
		if d := p.drawing.OpDash(op); d != nil {
			for _, l := range *d {
				dash = append(dash, float64(l))
			}
		}
		p.setDash(dash, -1)
	case driver.DrawLineDashOffset:
		p.setDash(nil, f(op.W))
	case driver.DrawAlpha:
		p.st().alpha = min(max(f(op.A()), 0), 1)
		cgContextSetAlpha(ctx, p.st().alpha)
	case driver.DrawComposite:
		if c := op.Composite(); int(c) < len(blendModes) {
			p.st().composite = c
			cgContextSetBlendMode(ctx, blendModes[c])
		}
	case driver.DrawShadow:
		k := cmp.Or(p.host.shadowScale, 1)
		cgContextSetShadowWithColor(ctx, shadowOffset(f(op.X)*k, f(op.Y)*k, p.host.BaseUp), f(op.R())*k, p.cgColor(op.Color))
		st := p.st()
		st.shadow, st.cast = op.Color&0xff != 0, *op
		st.shadowColor = op.Color
		st.shadowOffset = CGSize{Width: f(op.X), Height: f(op.Y)}
		st.shadowBlur = f(op.R())
	case driver.DrawClear:
		cgContextClearRect(ctx, Rect(f(op.X), f(op.Y), f(op.W), f(op.H)))
	case driver.DrawFillText, driver.DrawStrokeText:
		p.text(op)
	case driver.DrawImage:
		if !p.shaded(op) {
			if draw, ok := canvasImageOp.Get(); ok {
				draw(p, op)
			}
		}
	case driver.DrawVertices:
		if !p.shaded(op) {
			if draw, ok := canvasVerticesOp.Get(); ok {
				draw(p, op)
			}
		}
	case driver.DrawAtlas:
		if !p.shaded(op) {
			if draw, ok := canvasAtlasOp.Get(); ok {
				draw(p, op)
			}
		}
	case driver.DrawShader:
		p.shaded(op)
	}
}

// setDash sets the dash pattern to lengths, or its phase when phase is
// not negative.
func (p *player) setDash(lengths []float64, phase float64) {
	st := p.st()
	if phase >= 0 {
		st.phase = phase
	} else {
		st.dash = lengths
	}
	if len(st.dash) == 0 {
		cgContextSetLineDash(p.ctx, 0, nil, 0)
		return
	}
	cgContextSetLineDash(p.ctx, st.phase, &st.dash[0], uintptr(len(st.dash)))
}

// drawing lets one canvas at a time draw what takes state Core Graphics
// shares across contexts, which draws in other contexts on other threads
// at the same time corrupt: a solid color blended into partly covered
// pixels, unless it is opaque and drawn plainly, takes their colors along
// antialiased edges, as shapes, strokes and glyphs in a translucent color
// or under alpha do (#3036); a shadow loses rows or takes their colors
// (#3030), a transparency layer's as it ends too; and so may other
// operators than source-over. Gradients, images, opaque fills, strokes and
// text, and what a transparency layer holds, draw in parallel (#3182).
var drawing sync.Mutex

// A paint is what a draw paints, for whether it takes Core Graphics'
// shared state.
type paint uint8

const (
	// paintShaded is a gradient or an image.
	paintShaded paint = iota
	// paintOpaque is an opaque solid color.
	paintOpaque
	// paintShared always takes the shared state, as a translucent solid
	// color does.
	paintShared
)

// solid returns the paint of a draw in c.
func solid(c driver.Color) paint {
	if c&0xff != 0xff {
		return paintShared
	}
	return paintOpaque
}

// shares reports whether a draw of pt takes Core Graphics' shared state.
func (p *player) shares(pt paint) bool {
	st := p.st()
	return pt == paintShared || st.shadow || st.composite != driver.CompositeSourceOver ||
		pt == paintOpaque && st.alpha < 1
}

// draw runs fn, which draws into the player's context, alone across
// threads when shared. It never nests.
func (p *player) draw(shared bool, fn func()) {
	if shared {
		drawing.Lock()
		defer drawing.Unlock()
	}
	fn()
}

// layered runs draw, which paints pt, in a transparency layer when what
// it draws must be composited as a whole: under an operator that clears
// outside the shape, or a gradient under a shadow. The layer takes the
// shadow, alpha and operator; inside, drawing is plain. When draw paints
// only inside the current path, a gradient's layer under a shadow covers
// only the path's bounds rather than the whole canvas, which gives the
// same pixels.
func (p *player) layered(gradient bool, pt paint, inPath bool, draw func()) {
	st := p.st()
	unbounded := st.composite.Unbounded()
	if !unbounded && !(gradient && st.shadow) {
		p.draw(p.shares(pt), draw)
		return
	}
	var box CGRect
	inPath = inPath && !unbounded
	if inPath {
		box = cgContextGetPathBoundingBox(p.ctx)
	}
	// Inside, the draw is plain and shares only what it paints; ending the
	// layer composites it under the shadow and operator.
	p.draw(pt == paintShared, func() {
		if inPath {
			cgContextBeginTransparencyIn(p.ctx, box, 0)
		} else if unbounded {
			p.beginUnbounded()
		} else {
			cgContextBeginTransparency(p.ctx, 0)
		}
		cgContextSaveGState(p.ctx)
		cgContextSetBlendMode(p.ctx, 0)
		cgContextSetAlpha(p.ctx, 1)
		cgContextSetShadowWithColor(p.ctx, CGSize{}, 0, 0)
		draw()
		cgContextRestoreGState(p.ctx)
	})
	p.draw(st.shadow || st.composite != driver.CompositeSourceOver, func() { cgContextEndTransparency(p.ctx) })
}

// beginUnbounded begins the transparency layer of an operator that clears around what is drawn, and clears the clip in it. A window records a layer's drawing before it paints and cuts the layer to what was drawn in it, so without that the operator would not reach the rest of the clip. The path being built survives.
func (p *player) beginUnbounded() {
	cgContextBeginTransparency(p.ctx, 0)
	var kept uintptr
	if !cgContextIsPathEmpty(p.ctx) {
		kept = cgContextCopyPath(p.ctx)
	}
	cgContextClearRect(p.ctx, cgContextGetClipBoundingBox(p.ctx))
	if kept != 0 {
		cgContextBeginPath(p.ctx)
		cgContextAddPath(p.ctx, kept)
		Release(kept)
	}
}

// fillGlyphOutlines fills the glyphs of line, at the context's origin, as
// their outlines in color, which the path rasterizer covers as it covers
// the outlines StrokeText draws: at small sizes on 1x screens, Core
// Graphics' glyph masks move unevenly by up to a tenth of a pixel down, off
// their stroke. A run in a font of color glyphs, such as emoji, draws as
// glyphs. The path being built survives the fill.
func (p *player) fillGlyphOutlines(line uintptr, color driver.Color) {
	var kept uintptr
	if !cgContextIsPathEmpty(p.ctx) {
		kept = cgContextCopyPath(p.ctx)
		cgContextBeginPath(p.ctx)
	}
	p.color(cgContextSetFillColor, color)
	runs := ctLineGetGlyphRuns(line)
	var glyphs []uint16
	var at []CGPoint
	for i := range cfArrayGetCount(runs) {
		run := cfArrayGetValueAtIndex(runs, i)
		n := ctRunGetGlyphCount(run)
		if n == 0 {
			continue
		}
		glyphs, at = slices.Grow(glyphs[:0], n)[:n], slices.Grow(at[:0], n)[:n]
		ctRunGetGlyphs(run, cfRange{}, &glyphs[0])
		ctRunGetPositions(run, cfRange{}, &at[0])
		font := cfDictionaryGetValue(ctRunGetAttributes(run), attrFont)
		if font == 0 || ctFontGetSymbolicTraits(font)&ctFontColorGlyphsTrait != 0 {
			ctRunDraw(run, p.ctx, 0, 0)
			continue
		}
		for j := range n {
			// A blank glyph, such as a space's, has no outline.
			m := affine{A: 1, D: 1, X: at[j].X, Y: at[j].Y}
			if path := ctFontCreatePathForGlyph(font, glyphs[j], &m); path != 0 {
				cgContextAddPath(p.ctx, path)
				cgPathRelease(path)
			}
		}
		cgContextFillPath(p.ctx)
	}
	if kept != 0 {
		cgContextAddPath(p.ctx, kept)
		Release(kept)
	}
}

// fillPaint returns the paint of a fill or stroke in color or g.
func fillPaint(color driver.Color, g *driver.CanvasGradient) paint {
	switch {
	case g == nil:
		return solid(color)
	case g.Conic && cgContextDrawConicGradient == nil:
		// conicWedges fills each wedge in a color of its own.
		return paintShared
	case g.Conic && opaqueStops(g.Stops):
		// Opaque conic gradients draw into a transparency layer.
		return paintShared
	}
	return paintShaded
}

// opaqueStops reports whether stops has any stops and every one is opaque.
func opaqueStops(stops []driver.GradientStop) bool {
	for _, s := range stops {
		if s.Color&0xff != 0xff {
			return false
		}
	}
	return len(stops) > 0
}

func (p *player) fillPath(evenOdd bool) {
	st := p.st()
	g := st.fillGrad
	if g == nil && st.shadow && st.shadowBlur > 0 &&
		(st.composite == driver.CompositeSourceOver || st.composite == driver.CompositeLighter) {
		if path := cgContextCopyPath(p.ctx); path != 0 {
			drawn := fillCachedShadow(p.ctx, path, p.base, evenOdd, p.cgColor(st.shadowColor), uint8(st.fill&0xff), st.shadowBlur, st.shadowOffset)
			if drawn {
				// Fill the shape itself without re-blurring its shadow; p.keep
				// restores the path afterward when a later op uses it.
				pt := solid(st.fill)
				shared := pt == paintShared || st.composite != driver.CompositeSourceOver || (pt == paintOpaque && st.alpha < 1)
				p.draw(shared, func() {
					cgContextSaveGState(p.ctx)
					cgContextSetShadowWithColor(p.ctx, CGSize{}, 0, 0)
					cgContextBeginPath(p.ctx)
					cgContextAddPath(p.ctx, path)
					if evenOdd {
						cgContextEOFillPath(p.ctx)
					} else {
						cgContextFillPath(p.ctx)
					}
					cgContextRestoreGState(p.ctx)
				})
				Release(path)
				return
			}
			Release(path)
		}
	}
	p.layered(g != nil, fillPaint(st.fill, g), true, func() {
		if g == nil {
			if evenOdd {
				cgContextEOFillPath(p.ctx)
			} else {
				cgContextFillPath(p.ctx)
			}
			return
		}
		cgContextSaveGState(p.ctx)
		if evenOdd {
			cgContextEOClip(p.ctx)
		} else {
			cgContextClip(p.ctx)
		}
		p.gradient(g)
		cgContextRestoreGState(p.ctx)
	})
}

func (p *player) strokePath() {
	st := p.st()
	g := st.strokeGrad
	p.layered(g != nil, fillPaint(st.stroke, g), false, func() {
		if g == nil {
			cgContextStrokePath(p.ctx)
			return
		}
		cgContextSaveGState(p.ctx)
		cgContextReplacePathStroked(p.ctx)
		cgContextClip(p.ctx)
		p.gradient(g)
		cgContextRestoreGState(p.ctx)
	})
}

// Options of CGContextDrawLinearGradient and its radial one: the end
// colors continue past the ends.
const padEnds = 1 | 2

// gradient paints g over the clip, in its own transform.
func (p *player) gradient(g *driver.CanvasGradient) {
	m := g.Matrix()
	cgContextConcatCTM(p.ctx, affine{A: float64(m[0]), B: float64(m[1]), C: float64(m[2]), D: float64(m[3]),
		X: float64(m[4]), Y: float64(m[5])})
	stops := g.Stops
	x1, y1, x2, y2 := float64(g.X1), float64(g.Y1), float64(g.X2), float64(g.Y2)
	r1, r2 := max(float64(g.R1), 0), max(float64(g.R2), 0)
	if g.Spread != driver.SpreadPad && !g.Conic {
		// Repeats as more of the same stops, far enough to cover what
		// the canvas shows.
		const periods = 24
		stops = repeatStops(g, periods)
		dx, dy := x2-x1, y2-y1
		if g.Radial {
			r2 = r1 + (r2-r1)*float64(periods)
			x2, y2 = x1+dx*float64(periods), y1+dy*float64(periods)
		} else {
			x1, y1 = x1-dx*float64(periods/2), y1-dy*float64(periods/2)
			x2, y2 = x2+dx*float64(periods/2-1), y2+dy*float64(periods/2-1)
		}
	}
	grad := cgGradient(stops)
	if grad == 0 {
		return
	}
	defer Release(grad)
	switch {
	case g.Conic:
		if cgContextDrawConicGradient != nil {
			if opaqueStops(stops) {
				p.conicOpaque(grad, x1, y1, float64(g.Angle))
			} else {
				cgContextDrawConicGradient(p.ctx, grad, x1, y1, float64(g.Angle))
			}
		} else {
			p.conicWedges(g)
		}
	case g.Radial:
		cgContextDrawRadialGradient(p.ctx, grad, x1, y1, r1, x2, y2, r2, padEnds)
	default:
		cgContextDrawLinearGradient(p.ctx, grad, x1, y1, x2, y2, padEnds)
	}
}

// conicOpaque draws an opaque conic gradient through a transparency layer.
// Core Graphics draws conic gradients at 255/256 alpha (#5499), so drawing
// one once leaves it translucent; compositing it twice there makes it
// opaque, while the layer keeps the clip's antialiased edge coverage applied
// once.
func (p *player) conicOpaque(grad uintptr, x, y, angle float64) {
	cgContextBeginTransparency(p.ctx, 0)
	cgContextSaveGState(p.ctx)
	cgContextSetBlendMode(p.ctx, blendModes[driver.CompositeSourceOver])
	cgContextSetAlpha(p.ctx, 1)
	cgContextSetShadowWithColor(p.ctx, CGSize{}, 0, 0)
	cgContextDrawConicGradient(p.ctx, grad, x, y, angle)
	cgContextDrawConicGradient(p.ctx, grad, x, y, angle)
	cgContextRestoreGState(p.ctx)
	cgContextEndTransparency(p.ctx)
}

// repeatStops lays g's stops out over periods copies, mirrored every
// other one for a reflecting gradient, on offsets from 0 to 1.
func repeatStops(g *driver.CanvasGradient, periods int) []driver.GradientStop {
	var out []driver.GradientStop
	for k := range periods {
		flip := g.Spread == driver.SpreadReflect && k%2 == 1
		for i := range g.Stops {
			s := g.Stops[i]
			if flip {
				s = g.Stops[len(g.Stops)-1-i]
				s.Offset = 1 - s.Offset
			}
			s.Offset = (float32(k) + s.Offset) / float32(periods)
			out = append(out, s)
		}
	}
	return out
}

// conicWedges paints a conic gradient as thin wedges, a degree each, for
// systems without CGContextDrawConicGradient.
func (p *player) conicWedges(g *driver.CanvasGradient) {
	const n = 360
	cx, cy := float64(g.X1), float64(g.Y1)
	r := 1e5
	for i := range n {
		a0 := float64(g.Angle) + 2*math.Pi*float64(i)/n
		a1 := float64(g.Angle) + 2*math.Pi*float64(i+1)/n + 0.01
		p.color(cgContextSetFillColor, g.At((float64(i)+0.5)/n))
		cgContextBeginPath(p.ctx)
		cgContextMoveToPoint(p.ctx, cx, cy)
		cgContextAddArc(p.ctx, cx, cy, r, a0, a1, 0)
		cgContextClosePath(p.ctx)
		cgContextFillPath(p.ctx)
	}
}

// cgGradient returns a CGGradient of stops in sRGB, or 0 without stops.
func cgGradient(stops []driver.GradientStop) uintptr {
	if len(stops) == 0 {
		return 0
	}
	comps := make([]float64, 0, 4*len(stops))
	locs := make([]float64, 0, len(stops))
	for _, s := range stops {
		r, g, b, a := s.Color.Components()
		comps = append(comps, r, g, b, a)
		locs = append(locs, min(max(float64(s.Offset), 0), 1))
	}
	return cgGradientCreate(srgb, &comps[0], &locs[0], uintptr(len(stops)))
}

// text draws one line of text at the op's point, moved by its alignment:
// filled with the fill color, or a gradient through the glyphs, or
// stroked with the stroke settings.
func (p *player) text(op *driver.DrawOp) {
	text := p.drawing.OpText(op)
	if text == "" {
		return
	}
	st := p.st()
	stroke := op.Kind == driver.DrawStrokeText
	color, grad := st.fill, st.fillGrad
	if stroke {
		color, grad = st.stroke, st.strokeGrad
	}
	t := driver.AttributedText{Text: text, Style: driver.TextStyle{Font: p.drawing.OpFont(op), Color: color}}
	str := attributed(&t, t.Text, nil, nil)
	line := ctLineCreateWithAttrString(str)
	Release(str)
	defer Release(line)
	precise := op.TextRendering() == driver.TextRenderingGeometricPrecision
	show := func() {
		// Glyphs draw upright in a context whose y axis points up. Flipping the text matrix instead would turn the lean of a font's own matrix, such as syntheticObliqueMatrix, to the left.
		cgContextSaveGState(p.ctx)
		defer cgContextRestoreGState(p.ctx)
		cgContextConcatCTM(p.ctx, affine{A: 1, D: -1, X: float64(op.X + op.X1), Y: float64(op.Y + op.Y1)})
		cgContextSetTextMatrix(p.ctx, affine{A: 1, D: 1})
		cgContextSetTextPosition(p.ctx, 0, 0)
		if stroke {
			cgContextSetTextDrawingMode(p.ctx, textStroke)
		}
		if precise {
			// Filled glyphs otherwise snap to quarter pixels across and
			// whole pixels down, where stroked ones never do.
			cgContextSetAllowsFontSubpixelQuantization(p.ctx, 0)
			cgContextSetShouldSubpixelQuantizeFonts(p.ctx, 0)
			if stroke {
				ctLineDraw(line, p.ctx)
			} else {
				p.fillGlyphOutlines(line, color)
			}
		} else {
			ctLineDraw(line, p.ctx)
		}
	}
	// Glyphs under a gradient draw in the color, then the gradient blends
	// over them source-in.
	pt := paintShared
	if grad == nil {
		pt = solid(color)
	}
	p.layered(grad != nil, pt, false, func() {
		if grad == nil {
			show()
			return
		}
		// The glyphs drawn plain, then the gradient over them alone.
		cgContextBeginTransparency(p.ctx, 0)
		show()
		cgContextSaveGState(p.ctx)
		cgContextSetBlendMode(p.ctx, blendModes[driver.CompositeSourceIn])
		p.gradient(grad)
		cgContextRestoreGState(p.ctx)
		cgContextEndTransparency(p.ctx)
	})
}

// image draws op's image once it is loaded.
func (p *player) image(op *driver.DrawOp) {
	imgSrc := p.drawing.Image(op)
	if imgSrc == nil {
		return
	}
	effSrc := *imgSrc
	effSrc.ColorSpace = p.drawing.ImageColorSpace(op)
	var cgImg uintptr
	var imgWidth, imgHeight float64
	var points driver.Size
	var loaded *loadedImage
	if p.host.image != nil {
		img := p.host.image(effSrc, p.host.Ratio)
		if !img.ready() {
			return
		}
		if img.image == 0 && img.metal != 0 {
			p.drawCompressedMetal(op, effSrc, img)
			return
		}
		cgImg, points, loaded = img.image, img.pointsAs(effSrc), img
	} else if effSrc.Offscreen != nil {
		var waited bool
		cgImg, imgWidth, imgHeight, points, waited = offscreenImage(effSrc, p.host)
		p.waited = p.waited || waited
		if cgImg == 0 {
			return
		}
		defer Release(cgImg)
	} else {
		img := canvasImage(effSrc, p.host)
		if !img.ready() {
			p.waited = p.waited || img == nil || !img.failed
			return
		}
		if img.image == 0 && img.metal != 0 {
			p.drawCompressedMetal(op, effSrc, img)
			return
		}
		cgImg, points, loaded = img.image, img.pointsAs(effSrc), img
	}
	f := func(v float32) float64 { return float64(v) }
	w, h := f(op.W), f(op.H)
	if w == 0 && h == 0 {
		w, h = float64(points.Width), float64(points.Height)
	}
	tint := untinted
	if op.Tinted() {
		tint = op.Color
	}
	part := op.X2 != 0 || op.Y2 != 0
	// The part named in points of the image.
	crop := driver.Bounds{Origin: driver.Point{X: driver.Points(op.X1), Y: driver.Points(op.Y1)}, Size: driver.Size{Width: driver.Points(op.X2), Height: driver.Points(op.Y2)}}
	if part && loaded != nil {
		// A sprite-sheet frame drawn again reuses its crop rather than cutting a new CGImage at every draw (#2814).
		kx, ky := loaded.pixelScales(effSrc)
		tile, temporary := loaded.crop(pixelRect(crop, kx, ky), tint)
		if tile == 0 {
			return
		}
		if temporary {
			defer Release(tile)
		}
		p.drawImage(tile, f(op.X), f(op.Y), w, h, op.Sampling())
		return
	}
	src := cgImg
	if tint != untinted {
		if loaded != nil {
			src = loaded.tinted(op.Color)
		} else if src = tintedImage(cgImg, op.Color); src != 0 {
			defer Release(src)
		}
		if src == 0 {
			return
		}
	}
	if part {
		kx, ky := effSrc.PixelScales(imgWidth, imgHeight, imgWidth/max(float64(points.Width), 1e-9))
		src = cgImageCreateWithImageInRect(src, pixelRect(crop, kx, ky))
		if src == 0 {
			return
		}
		defer Release(src)
	}
	p.drawImage(src, f(op.X), f(op.Y), w, h, op.Sampling())
}

func (p *player) drawImage(src uintptr, x, y, w, h float64, sampling driver.ImageSampling) {
	p.layered(false, paintShaded, false, func() {
		cgContextSaveGState(p.ctx)
		// Images draw bottom up: flip them into the top-down space.
		cgContextTranslateCTM(p.ctx, x, y+h)
		cgContextScaleCTM(p.ctx, 1, -1)
		setImageSampling(p.ctx, sampling)
		cgContextDrawImage(p.ctx, Rect(0, 0, w, h), src)
		cgContextRestoreGState(p.ctx)
	})
}

// canvasImages are the images canvases draw, decoded once each for the
// process at their full size, by ImageSource.Key; main thread only.
var canvasImages = map[string]*loadedImage{}

// canvasKept counts active pins per ImageSource.Key across all surfaces, and
// canvasKeptByOwner tracks each surface's pins so closing a surface releases
// only its own; main thread only.
var (
	canvasKept        = map[string]int{}
	canvasKeptByOwner = map[any]map[string]int{}
)

// loadedImage is an image canvases draw, or one loading.
type loadedImage struct {
	// tints are the tinted copies drawn lately, the least recently drawn first.
	tints         []imageTint
	image         uintptr
	width, height float64 // pixels
	points        driver.Size
	bytes         int64  // encoded image bytes
	meshPixels    []byte // BGRA, fetched only when a mesh uses the image
	failed        bool
	waiting       map[any]func()
	crops         map[cropKey]uintptr // parts of the image drawn by DrawImageFrom and DrawAtlas
	cropPixels    int
	// metal is the image's Metal texture, made once a shaded op reads it or directly uploaded for a compressed image.
	metal            objc.ID
	compressedFormat driver.GPUTextureFormat
	premultiplied    bool
	used             uint64
	cancel           context.CancelFunc
}

func (im *loadedImage) ready() bool {
	return im != nil && (im.image != 0 || im.metal != 0)
}

type imageTint struct {
	color driver.Color
	image uintptr
}

// An image keeps the tinted copies drawn lately, so a sprite drawn in a few colors, such as team colors, hit flashes and effects, tints its bitmap once per color rather than at every draw: as many as fit in maxImageTintPixels, between minImageTints for large images and maxImageTints for small ones (#2814).
const (
	minImageTints      = 4
	maxImageTints      = 16
	maxImageTintPixels = 4 << 20
)

// tinted returns a premultiplied sRGB copy of the image multiplied by tint, or 0, which the image owns: it keeps the last few drawn, and drops the crops of one it lets go.
func (img *loadedImage) tinted(tint driver.Color) uintptr {
	for i, t := range img.tints {
		if t.color == tint {
			img.tints = append(append(img.tints[:i], img.tints[i+1:]...), t)
			return t.image
		}
	}
	tinted := tintedImage(img.image, tint)
	if tinted == 0 {
		return 0
	}
	limit := min(maxImageTints, max(minImageTints, maxImageTintPixels/max(cgImageGetWidth(img.image)*cgImageGetHeight(img.image), 1)))
	for len(img.tints) >= limit {
		Release(img.tints[0].image)
		img.dropCrops(img.tints[0].color)
		img.tints = append(img.tints[:0], img.tints[1:]...)
	}
	img.tints = append(img.tints, imageTint{tint, tinted})
	return tinted
}

// tintedImage returns a new premultiplied copy of image in image's color space (falling back to sRGB) with its channels multiplied by tint, or 0; the caller releases it.
func tintedImage(image uintptr, tint driver.Color) uintptr {
	w, h := cgImageGetWidth(image), cgImageGetHeight(image)
	bitmapsLoaded.Do(loadBitmaps)
	const premultipliedLast = 1
	space := cgImageGetColorSpace(image)
	if space == 0 {
		space = srgb
	}
	ctx := cgBitmapContextCreate(0, uintptr(w), uintptr(h), 8, uintptr(w*4), space, premultipliedLast)
	if ctx == 0 && space != srgb {
		space = srgb
		ctx = cgBitmapContextCreate(0, uintptr(w), uintptr(h), 8, uintptr(w*4), space, premultipliedLast)
	}
	if ctx == 0 {
		return 0
	}
	defer Release(ctx)
	cgContextDrawImage(ctx, Rect(0, 0, float64(w), float64(h)), image)
	data := cgBitmapContextGetData(ctx)
	pix := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&data))), w*h*4)
	driver.TintImagePixels(pix, pix, tint, false, true)
	return rgbaImageWithSpace(pix, w, h, space)
}

// canvasImageUse counts the images drawn; canvasPass is its value when the last pass of drawing ended, so images used since are the current pass's, which eviction keeps, and canvasLastPass its value when the pass before ended; canvasPassPosted says an endCanvasPass is posted.
var (
	canvasImageUse        uint64
	canvasPass            uint64
	canvasLastPass        uint64
	canvasPassPosted      bool
	canvasImageBytesLimit int64 = driver.DefaultImageCacheLimit
)

var (
	canvasImageOp     driver.Service[func(*player, *driver.DrawOp)]
	canvasAtlasOp     driver.Service[func(*player, *driver.DrawOp)]
	canvasVerticesOp  driver.Service[func(*player, *driver.DrawOp)]
	canvasImageLoader driver.Service[func(driver.ImageSource, CanvasHost) *loadedImage]
)

// EnableCanvasImages links DrawImage and DrawAtlas canvas image loading and decoding.
func EnableCanvasImages() {
	canvasImageOp.Enable((*player).image)
	canvasAtlasOp.Enable((*player).atlas)
	canvasImageLoader.Enable(canvasImage)
}

// EnableCanvasVertices links DrawVertices triangle-mesh rasterization (canvasmesh).
func EnableCanvasVertices() {
	canvasVerticesOp.Enable((*player).vertices)
}

// maxCanvasImages bounds the unkept images kept, loaded or failed, and is exceeded only by loads under way, which are never evicted; the least recently drawn go first, but never one kept via KeepCanvasImage or drawn by the pass under way, so a pass drawing more keeps them all until a later pass draws others.
const maxCanvasImages = 64

// SetImageCacheLimit sets the byte budget for imageload's shared byte cache, Apple's canvas image cache, and Apple's decoded image view cache, clamping negative values to zero and evicting excess unkept entries immediately; main thread only.
func SetImageCacheLimit(maxBytes int64) {
	if maxBytes < 0 {
		maxBytes = 0
	}
	imageload.SetCacheLimit(maxBytes)
	decodedCache.setLimit(maxBytes)
	canvasImageBytesLimit = maxBytes
	canvasPass = canvasImageUse
	evictCanvasImages(0)
}

// TrimCanvasImages drops every unkept, non-in-flight entry from Apple's canvas
// image cache without changing the configured byte budget; main thread only.
func TrimCanvasImages() {
	canvasPass = canvasImageUse
	for k, im := range canvasImages {
		if canvasKept[k] == 0 && im.cancel == nil {
			im.release()
			delete(canvasImages, k)
		}
	}
}

// endCanvasPass ends the pass of drawing that used the images so far: they may be evicted from now on.
func endCanvasPass() {
	canvasPassPosted = false
	canvasLastPass, canvasPass = canvasPass, canvasImageUse
	trimCanvasFrames(0, 0)
}

// KeepCanvasImage pins key in the canvas and encoded image caches on behalf of owner so it is never evicted while kept; main thread only.
func KeepCanvasImage(owner any, key string) {
	if key == "" {
		return
	}
	imageload.Keep(owner, key)
	canvasKept[key]++
	if owner != nil {
		m := canvasKeptByOwner[owner]
		if m == nil {
			m = map[string]int{}
			canvasKeptByOwner[owner] = m
		}
		m[key]++
	}
}

// ReleaseCanvasImage releases one pin of key held by owner, trimming excess
// unkept entries once key is no longer pinned; main thread only.
func ReleaseCanvasImage(owner any, key string) {
	if key == "" {
		return
	}
	imageload.Release(owner, key)
	if owner != nil {
		m := canvasKeptByOwner[owner]
		if m == nil || m[key] == 0 {
			return
		}
		if m[key]--; m[key] == 0 {
			delete(m, key)
			if len(m) == 0 {
				delete(canvasKeptByOwner, owner)
			}
		}
	} else if canvasKept[key] == 0 {
		return
	}
	if canvasKept[key] <= 1 {
		delete(canvasKept, key)
	} else {
		canvasKept[key]--
	}
	evictCanvasImages(0)
}

// ReleaseCanvasImages releases every pin held by owner as its surface closes;
// main thread only.
func ReleaseCanvasImages(owner any) {
	if owner == nil {
		return
	}
	imageload.ReleaseOwner(owner)
	m := canvasKeptByOwner[owner]
	if len(m) == 0 {
		return
	}
	delete(canvasKeptByOwner, owner)
	for key, n := range m {
		if canvasKept[key] <= n {
			delete(canvasKept, key)
		} else {
			canvasKept[key] -= n
		}
	}
	evictCanvasImages(0)
}

func unkeptCanvasImages() int {
	n, _ := unkeptCanvasStats()
	return n
}

func unkeptCanvasStats() (count int, bytes int64) {
	for k, im := range canvasImages {
		if canvasKept[k] == 0 {
			count++
			bytes += im.bytes
		}
	}
	return count, bytes
}

// evictCanvasImages evicts the least recently drawn unkept entries until unkept+reserve <= maxCanvasImages and unkeptBytes <= canvasImageBytesLimit, never evicting loads under way or entries drawn by the current pass.
func evictCanvasImages(reserve int) {
	unkept, unkeptBytes := unkeptCanvasStats()
	for unkept+reserve > maxCanvasImages || unkeptBytes > canvasImageBytesLimit || (canvasImageBytesLimit == 0 && unkept > 0) {
		var oldest string
		var at uint64 = math.MaxUint64
		for k, im := range canvasImages {
			// A kept image stays out of eviction; a load under way stays too: cancelling it would leave what waits for it, a canvas or a shader that draws only when its images arrive, without the image until it draws again, and canvases drawn in passes of their own would then cancel each other's loads forever.
			if canvasKept[k] == 0 && im.cancel == nil && im.used < at {
				oldest, at = k, im.used
			}
		}
		if at > canvasPass {
			// Every unkept image loaded was drawn by the pass under way, or none has loaded: evicting one would load it again at the next pass, forever.
			break
		}
		old := canvasImages[oldest]
		unkeptBytes -= old.bytes
		old.release()
		delete(canvasImages, oldest)
		unkept--
	}
}

// useCanvasImage counts an image drawn, in the pass under way.
func useCanvasImage() {
	canvasImageUse++
	if !canvasPassPosted {
		// Core Animation draws the layers a transaction changed before the main queue runs posted work.
		canvasPassPosted = true
		OnMain(endCanvasPass)
	}
}

// canvasImage returns src's image, or nil while it loads, and has the
// host draw again once it has loaded.
func canvasImage(src driver.ImageSource, host CanvasHost) *loadedImage {
	if src.Pixels != nil {
		return canvasFrame(src)
	}
	key := src.Key()
	useCanvasImage()
	if im := canvasImages[key]; im != nil {
		im.used = canvasImageUse
		if !im.ready() && !im.failed && host.Redraw != nil {
			im.waiting[host.Owner] = host.Redraw
		}
		return im
	}
	reserve := 0
	if canvasKept[key] == 0 {
		reserve = 1
	}
	evictCanvasImages(reserve)
	if src.Compressed != nil {
		im := &loadedImage{used: canvasImageUse}
		if err := loadCompressedCanvas(im, src.Compressed, 1); err != nil {
			im.failed = true
			logging.Errorf("nsgo: canvas: compressed image %s: %v", key, err)
		}
		canvasImages[key] = im
		if _, unkeptBytes := unkeptCanvasStats(); unkeptBytes > canvasImageBytesLimit {
			evictCanvasImages(0)
		}
		return im
	}
	ctx, cancel := context.WithCancel(context.Background())
	im := &loadedImage{used: canvasImageUse, waiting: map[any]func(){}, cancel: cancel}
	if host.Redraw != nil {
		im.waiting[host.Owner] = host.Redraw
	}
	canvasImages[key] = im
	go func() {
		var d decoded
		var comp *driver.CompressedImage
		var nbytes int64
		lf, isLocal, err := imageload.ResolveLocalFile(ctx, src)
		if err == nil && isLocal {
			nbytes = lf.Size
			var hdr [16]byte
			head, herr := lf.PeekHeader(hdr[:])
			if herr != nil {
				err = herr
			} else if driver.IsKTX2(head) {
				var data []byte
				data, err = lf.Read(ctx, nil)
				if err == nil {
					nbytes = int64(len(data))
					comp, err = driver.ParseKTX2(data)
				}
			} else {
				WithPool(func() {
					d, err = decodeFile(ctx, lf, request{mode: driver.Stretch, ratio: max(host.Ratio, 1), scale: uriScale(src.URI)}, nil)
					if err == nil && d.image != 0 && src.ColorSpace != driver.ImageColorSpaceSRGB {
						d.image = retagColorSpace(d.image, src.ColorSpace)
					}
				})
			}
		} else if err == nil {
			var data []byte
			data, err = imageload.Load(ctx, src, nil)
			if err == nil {
				nbytes = int64(len(data))
				if driver.IsKTX2(data) {
					comp, err = driver.ParseKTX2(data)
				}
			}
			if err == nil && comp == nil {
				WithPool(func() {
					d, err = decode(ctx, data, request{mode: driver.Stretch, ratio: max(host.Ratio, 1), scale: uriScale(src.URI)})
					if err == nil && d.image != 0 && src.ColorSpace != driver.ImageColorSpaceSRGB {
						d.image = retagColorSpace(d.image, src.ColorSpace)
					}
				})
			}
		}
		var compLoaded *loadedImage
		if err == nil && comp != nil {
			WithPool(func() {
				compLoaded = &loadedImage{}
				err = loadCompressedCanvas(compLoaded, comp, uriScale(src.URI))
			})
		}
		OnMain(func() {
			cancel()
			if canvasImages[key] != im {
				d.release()
				if compLoaded != nil {
					compLoaded.release()
				}
				return
			}
			im.cancel = nil
			if compLoaded != nil {
				if err != nil || !compLoaded.ready() {
					compLoaded.release()
					im.failed = true
					logging.Errorf("nsgo: canvas: image %s: %v", key, err)
				} else {
					im.image = compLoaded.image
					im.metal = compLoaded.metal
					im.width = compLoaded.width
					im.height = compLoaded.height
					im.points = compLoaded.points
					im.bytes = nbytes
					im.compressedFormat = compLoaded.compressedFormat
					im.premultiplied = compLoaded.premultiplied
				}
			} else if err != nil || d.image == 0 {
				d.release()
				im.failed = true
				logging.Errorf("nsgo: canvas: image %s: %v", key, err)
			} else {
				im.image, im.width, im.height, im.points, im.bytes = d.image, d.width, d.height, d.points, nbytes
				for _, f := range d.frames[min(len(d.frames), 1):] {
					Release(f)
				}
			}
			waiting := im.waiting
			im.waiting = nil
			for _, fn := range waiting {
				fn()
			}
			if _, unkeptBytes := unkeptCanvasStats(); unkeptBytes > canvasImageBytesLimit {
				evictCanvasImages(0)
			}
		})
	}()
	return nil
}

// canvasFrames are the images canvases drew from pixels, by the core's copy, the least recently drawn first: those the last two passes of drawing drew all stay, so a canvas that draws again at the same versions makes none anew however many it draws, and of the others only a few, as each version is a copy of its own; main thread only.
var canvasFrames []pixelFrame

type pixelFrame struct {
	pixels     *image.RGBA
	colorSpace driver.ImageColorSpace
	image      *loadedImage
	// used is canvasImageUse as it was last drawn.
	used uint64
}

// maxCanvasFrames and maxCanvasFramePixels bound the images kept from pixels, but for those the last two passes drew, by count and by the pixels of all of them together (8 Mi, four 1920x1080 frames): a stream's older versions are never drawn again. The bounds do not cap what the last two passes drew, so a canvas drawing more than they hold in a pass keeps two passes of its copies.
const (
	maxCanvasFrames      = 8
	maxCanvasFramePixels = 1 << 23
)

// canvasFramePixels counts the pixels of canvasFrames.
var canvasFramePixels int

func pixelCount(p *image.RGBA) int { return p.Rect.Dx() * p.Rect.Dy() }

// canvasFrame returns the image of src's pixels, made at once.
func canvasFrame(src driver.ImageSource) *loadedImage {
	useCanvasImage()
	for i, f := range canvasFrames {
		if f.pixels == src.Pixels && f.colorSpace == src.ColorSpace {
			f.used = canvasImageUse
			copy(canvasFrames[i:], canvasFrames[i+1:])
			canvasFrames[len(canvasFrames)-1] = f
			return f.image
		}
	}
	d := pixelsImage(src, request{})
	im := &loadedImage{image: d.image, width: d.width, height: d.height, points: d.points, failed: d.image == 0}
	trimCanvasFrames(1, pixelCount(src.Pixels))
	canvasFramePixels += pixelCount(src.Pixels)
	canvasFrames = append(canvasFrames, pixelFrame{src.Pixels, src.ColorSpace, im, canvasImageUse})
	return im
}

// trimCanvasFrames releases the least recently drawn frames until frames more of pixels more fit the bounds, keeping those the last two passes drew: evicting one would make it again at the next pass, every pass, for a canvas that draws more than the bounds hold (#2743).
func trimCanvasFrames(frames, pixels int) {
	for len(canvasFrames) > 0 && canvasFrames[0].used <= canvasLastPass &&
		(len(canvasFrames)+frames > maxCanvasFrames || canvasFramePixels+pixels > maxCanvasFramePixels) {
		canvasFramePixels -= pixelCount(canvasFrames[0].pixels)
		canvasFrames[0].image.release()
		canvasFrames = slices.Delete(canvasFrames, 0, 1)
	}
}

// Tint paints c over what ctx holds in r, where it holds anything: a
// text's bound color over all of its glyphs.
func Tint(ctx uintptr, r CGRect, c driver.Color) {
	cgContextSaveGState(ctx)
	cgContextSetBlendMode(ctx, blendModes[driver.CompositeSourceIn])
	ref := CGColor(c)
	cgContextSetFillColor(ctx, ref)
	Release(ref)
	cgContextFillRect(ctx, r)
	cgContextRestoreGState(ctx)
}

// Damaged is the area of a canvas to draw again after its animated
// arguments played before now play after (driver.CanvasDamage), 2 points
// wider for anti-aliasing and rounded out to whole points; whole is set
// where only drawing all of it is right. An empty area draws nothing.
func Damaged(drawing *driver.Drawing, before, after []driver.DrawOp) (area CGRect, whole bool) {
	d, ok := driver.CanvasDamage(drawing, before, after)
	if !ok {
		return CGRect{}, true
	}
	if d.Size.Width <= 0 || d.Size.Height <= 0 {
		return CGRect{}, false
	}
	const aa = 2
	x0, y0 := math.Floor(float64(d.Origin.X)-aa), math.Floor(float64(d.Origin.Y)-aa)
	x1 := math.Ceil(float64(d.Origin.X+d.Size.Width) + aa)
	y1 := math.Ceil(float64(d.Origin.Y+d.Size.Height) + aa)
	return Rect(x0, y0, x1-x0, y1-y0), false
}

// RasterStep is how many times its pixels a layer scaled by scale draws
// its content at: 1 up to its own size, then in steps of a half up to 4,
// so its text and drawings stay sharp while a zoom redraws them only as
// it passes a step.
func RasterStep(scale float32) float64 { return driver.RasterStep(scale) }
