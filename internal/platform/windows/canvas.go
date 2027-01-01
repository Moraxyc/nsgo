//go:build windows

package windows

import (
	"context"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// A canvas plays its drawing as the web's 2D context does: the player
// builds the path in the view's points, as each operation's transform
// maps it, and has Direct2D fill, stroke or clip to it. Shadows are what
// is drawn recorded on the second context and drawn again through the
// shadow effect. A drawing that clears or mixes with another operator
// than source-over plays into a bitmap of its own, so it mixes with what
// it drew rather than with the views behind it: each such operation is
// recorded and mixed with a copy of the bitmap by the composite or blend
// effect, the result copied over the bitmap inside the clip.

const (
	rtCreateBitmapBrush   = 7
	rtFlush               = 42
	dcSetPrimitiveBlend   = 78
	dcGetImageLocalBounds = 70
	brushSetOpacity       = 4
	brushSetTransform     = 5
	bitmapCopyFromBitmap  = 8
	bitmapCopyFromMemory  = 10
	layoutDraw            = 58
	fontFaceGlyphOutline  = 14

	d2dExtendWrap   = 1
	d2dExtendMirror = 2
	d2dPropertyEnum = 11
	d2dBlendCopy    = 1
	compositeCopy   = 10 // D2D1_COMPOSITE_MODE_SOURCE_COPY
	compositeIn     = 2  // SOURCE_IN
	compositeDstOut = 5  // DESTINATION_OUT
	compositePlus   = 9
)

var (
	clsidComposite = parseGUID("48fc9f51-f6ac-48f1-8b58-3b28ac46f76d")
	clsidBlend     = parseGUID("81c5b77b-13f8-4cdd-ad20-c890547ac65d")
)

// D2D1_COMPOSITE_MODE of each Porter-Duff CompositeOp.
var compositeModes = [...]uint32{
	driver.CompositeSourceOver: 0, driver.CompositeDestinationOver: 1, driver.CompositeSourceIn: 2,
	driver.CompositeDestinationIn: 3, driver.CompositeSourceOut: 4, driver.CompositeDestinationOut: 5,
	driver.CompositeSourceAtop: 6, driver.CompositeDestinationAtop: 7, driver.CompositeXor: 8,
	driver.CompositeLighter: 9, driver.CompositeCopy: 10,
}

// D2D1_BLEND_MODE of each blend CompositeOp, from CompositeMultiply.
var blendModes = [...]uint32{0, 1, 11, 2, 3, 9, 5, 13, 12, 18, 19, 20, 21, 22, 23}

// d2dBlendLinearBurn is D2D1_BLEND_MODE_LINEAR_BURN, CSS's plus-darker.
const d2dBlendLinearBurn = 6

// canvasState is what Save and Restore keep.
type canvasState struct {
	ctm                  matrix // the drawing's transform, to the view's points
	fill, stroke         driver.Color
	fillGrad, strokeGrad *driver.CanvasGradient
	width, miter         float32
	cap                  driver.LineCap
	join                 driver.LineJoin
	dash                 []float32
	dashOffset           float32
	alpha                float32
	composite            driver.CompositeOp
	shadow               driver.DrawOp // DrawShadow, zero for none
	clips                []clipShape   // the clips pushed since the canvas began
}

// clipShape is a clip the canvas pushed: its geometry in the view's
// points.
type clipShape struct{ g *comObject }

type segKind uint8

const (
	segMove segKind = iota
	segLine
	segCubic
	segClose
)

// segment is a piece of the path, in the view's points.
type segment struct {
	kind segKind
	pts  [3]pointF
}

// cachedWinFont holds a DirectWrite IDWriteTextFormat and optional
// IDWriteTypography cached per driver.FontKey for one canvasPlayer pass.
type cachedWinFont struct {
	format *comObject
	typo   *comObject
}

// canvasPlayer plays a Drawing into the painter.
type canvasPlayer struct {
	p       *painter
	v       *view
	drawing *driver.Drawing
	world   matrix // the view's, or the identity into a bitmap of its own
	width   float32
	height  float32
	st      canvasState
	stack   []canvasState
	path    []segment
	cur     pointF
	start   pointF
	has     bool
	strokes map[string]*comObject
	fonts   map[driver.FontKey]cachedWinFont
	// off is the bitmap the canvas plays into when it mixes.
	off *comObject
	// waited is set when an image drawn by ops is still loading.
	waited bool
	// split is what a list played over the static part leaves out
	// (canvascache.go).
	split driver.CanvasSplit
	// parts, when not nil, keeps what paint is given, for composed to paint as one, and held the bitmaps it draws.
	parts *[]func(dc *comObject, base matrix)
	held  []*comObject
	// pixelScale is the pixels a DIP of the context it plays on covers,
	// when not the painter's (canvasOffscreen).
	pixelScale float32
	// dither reports whether the op playing now dithers soft ramps (canvasdither.go).
	dither bool
}

// changedCanvases draws again what the bound arguments of canvases
// changed: the area driver.CanvasDamage bounds, as NSH's partial redraws,
// or the whole canvas where it bounds none.
func (w *window) changedCanvases() {
	w.animator.ChangedCanvases(func(id driver.NodeID) {
		v := w.view(id)
		if v == nil {
			return
		}
		c := &v.canvasCache
		c.argsChanged()
		ops := w.animator.CanvasOps(v.id, v.drawing)
		last := c.last
		c.last, c.spare = append(c.spare[:0], ops...), last
		if c.drawing != v.drawing || len(last) != len(ops) {
			w.redrawView(v)
			return
		}
		area, ok := driver.CanvasDamage(v.drawing, last, ops)
		switch {
		case !ok:
			w.redrawView(v)
		case area.Size.Width > 0 && area.Size.Height > 0:
			// 2 points wider for anti-aliasing, as apple.Damaged.
			o, s := area.Origin, area.Size
			w.redrawArea(v, rectF{float32(o.X) - 2, float32(o.Y) - 2, float32(o.X+s.Width) + 2, float32(o.Y+s.Height) + 2})
		}
	})
}

// changedNatives hands components the animated props that changed.
func (w *window) changedNatives() {
	w.animator.ChangedNatives(func(id driver.NodeID, b driver.NativeBinding, num float64, col driver.Color) {
		if v := w.view(id); v != nil && v.component != nil {
			driver.SetAnimatedProp(v.component.c, b, num, col)
		}
	})
}

func (p *painter) newCanvasPlayer(v *view, d *driver.Drawing, world matrix, width, height float32) *canvasPlayer {
	return &canvasPlayer{p: p, v: v, drawing: d, world: world, width: width, height: height,
		st:      canvasState{ctm: identity, fill: 0x000000ff, stroke: 0x000000ff, width: 1, miter: 10, alpha: 1},
		strokes: map[string]*comObject{}}
}

func (c *canvasPlayer) playAll(ops []driver.DrawOp) {
	for i := range ops {
		if !c.split.Skips(i, &ops[i]) {
			c.play(&ops[i])
		}
	}
	for _, s := range append(c.stack, c.st) {
		for _, cl := range s.clips {
			c.p.pop()
			cl.g.release()
		}
	}
	for _, s := range c.strokes {
		s.release()
	}
	for _, f := range c.fonts {
		if f.format != nil {
			f.format.release()
		}
		if f.typo != nil {
			f.typo.release()
		}
	}
	clear(c.fonts)
	c.p.setTransform(c.world)
}

// canvasOffscreen plays ops into a bitmap of the canvas's own at scale pixels per point and draws it; false when there is no bitmap.
func (p *painter) canvasOffscreen(v *view, ops []driver.DrawOp, width, height, scale float32) bool {
	pw, ph := uint32(math.Ceil(float64(width*scale))), uint32(math.Ceil(float64(height*scale)))
	if pw == 0 || ph == 0 || uint64(pw)*uint64(ph) > 1<<24 {
		return false
	}
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96 * scale,
		dpiY: 96 * scale, options: d2dBitmapTarget}
	var off *comObject
	if failed(p.dc.callSize(dcCreateBitmap, pw, ph, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&off)))) {
		return false
	}
	defer off.release()
	var dc *comObject
	if failed(p.g.device.call(d2dDeviceCreateDeviceContext, 0, uintptr(unsafe.Pointer(&dc)))) {
		return false
	}
	defer dc.release()
	dc.call(dcSetTarget, off.ptr())
	dc.callF(rtSetDpi, 0b11, f32(96*scale), f32(96*scale))
	setTextRenderingParams(dc, p.windowHWND(), scale)
	dc.call(rtBeginDraw)
	op := &painter{w: p.w, g: p.g, dc: dc, scale: scale, m: identity, alpha: 1, brush: p.brush}
	op.setTransform(identity)
	clear := colorF{}
	dc.call(rtClear, uintptr(unsafe.Pointer(&clear)))
	c := op.newCanvasPlayer(v, v.drawing, identity, width, height)
	c.off, c.pixelScale = off, scale
	c.playAll(ops)
	p.waited = p.waited || c.waited
	for len(op.pushed) > 0 {
		op.pop()
	}
	hr := dc.call(rtEndDraw, 0, 0)
	dc.call(dcSetTarget, 0)
	if failed(hr) {
		return false
	}
	drawM := p.m
	snapped := false
	if scale == p.scale {
		drawM, snapped = snapOffscreenMatrix(p.m, scale)
	}
	p.setTransform(drawM)
	dst := rectF{0, 0, float32(pw) / scale, float32(ph) / scale}
	p.dc.callF(rtDrawBitmap, 0b100, off.ptr(), uintptr(unsafe.Pointer(&dst)), f32(1), d2dInterpolationLinear, 0)
	if snapped {
		p.setTransform(p.m)
	}
	return true
}

// snapOffscreenMatrix snaps a pure 2D translation matrix onto the nearest
// device pixel at scale pixels per DIP so Direct2D maps an offscreen canvas
// bitmap 1:1 without bilinear resampling under fractional DPI scaling.
func snapOffscreenMatrix(m matrix, scale float32) (matrix, bool) {
	s := float64(scale)
	if !(s > 0) || math.IsNaN(s) || math.IsInf(s, 0) {
		return m, false
	}
	const tol = 1e-6
	if math.Abs(m.a-1) > tol || math.Abs(m.b) > tol || math.Abs(m.c) > tol || math.Abs(m.d-1) > tol {
		return m, false
	}
	dpx := math.Round(m.e*s) - m.e*s
	dpy := math.Round(m.f*s) - m.f*s
	const eps = 1e-4
	if math.Abs(dpx) < eps {
		dpx = 0
	}
	if math.Abs(dpy) < eps {
		dpy = 0
	}
	if dpx == 0 && dpy == 0 {
		return m, false
	}
	return matrix{a: m.a, b: m.b, c: m.c, d: m.d, e: m.e + dpx/s, f: m.f + dpy/s}, true
}

func (c *canvasPlayer) play(op *driver.DrawOp) {
	c.dither = op.Dither()
	x, y := float64(op.X), float64(op.Y)
	f := func(v float32) float64 { return float64(v) }
	switch op.Kind {
	case driver.DrawSave:
		c.stack = append(c.stack, c.st)
		c.st.clips = nil
	case driver.DrawRestore:
		if n := len(c.stack); n > 0 {
			for range c.st.clips {
				c.p.pop()
			}
			for _, cl := range c.st.clips {
				cl.g.release()
			}
			c.st = c.stack[n-1]
			c.stack = c.stack[:n-1]
		}
	case driver.DrawTranslate:
		c.st.ctm = translation(x, y).then(c.st.ctm)
	case driver.DrawScale:
		c.st.ctm = scaling(x, y).then(c.st.ctm)
	case driver.DrawRotate:
		sin, cos := math.Sincos(float64(op.A()))
		c.st.ctm = matrix{a: cos, b: sin, c: -sin, d: cos}.then(c.st.ctm)
	case driver.DrawTransform:
		c.st.ctm = matrix{f(op.X1), f(op.Y1), f(op.X2), f(op.Y2), x, y}.then(c.st.ctm)
	case driver.DrawSetTransform:
		c.st.ctm = matrix{f(op.X1), f(op.Y1), f(op.X2), f(op.Y2), x, y}
	case driver.DrawBeginPath:
		c.path, c.has = c.path[:0], false
	case driver.DrawMoveTo:
		c.moveTo(x, y)
	case driver.DrawLineTo:
		c.lineTo(x, y)
	case driver.DrawQuadTo:
		// The cubic with the same curve; affine maps keep it.
		if !c.has {
			c.moveTo(f(op.X1), f(op.Y1))
		}
		q := c.toView(f(op.X1), f(op.Y1))
		e := c.toView(x, y)
		c1 := pointF{c.cur.x + 2.0/3*(q.x-c.cur.x), c.cur.y + 2.0/3*(q.y-c.cur.y)}
		c2 := pointF{e.x + 2.0/3*(q.x-e.x), e.y + 2.0/3*(q.y-e.y)}
		c.cubic(c1, c2, e)
	case driver.DrawCubicTo:
		if !c.has {
			c.moveTo(f(op.X1), f(op.Y1))
		}
		c.cubic(c.toView(f(op.X1), f(op.Y1)), c.toView(f(op.X2), f(op.Y2)), c.toView(x, y))
	case driver.DrawArc:
		c.arc(op)
	case driver.DrawRect:
		w, h := f(op.W), f(op.H)
		c.moveTo(x, y)
		c.lineTo(x+w, y)
		c.lineTo(x+w, y+h)
		c.lineTo(x, y+h)
		c.closePath()
		c.moveTo(x, y)
	case driver.DrawRoundRect:
		w, h := f(op.W), f(op.H)
		r := max(min(f(op.R()), math.Abs(w)/2, math.Abs(h)/2), 0)
		c.moveTo(x+r, y)
		c.lineTo(x+w-r, y)
		c.ellipseArc(x+w-r, y+r, r, r, -math.Pi/2, math.Pi/2)
		c.lineTo(x+w, y+h-r)
		c.ellipseArc(x+w-r, y+h-r, r, r, 0, math.Pi/2)
		c.lineTo(x+r, y+h)
		c.ellipseArc(x+r, y+h-r, r, r, math.Pi/2, math.Pi/2)
		c.lineTo(x, y+r)
		c.ellipseArc(x+r, y+r, r, r, math.Pi, math.Pi/2)
		c.closePath()
	case driver.DrawEllipse:
		rx, ry := f(op.R()), f(op.RY())
		c.moveTo(x+rx, y)
		c.ellipseArc(x, y, rx, ry, 0, 2*math.Pi)
		c.closePath()
	case driver.DrawClosePath:
		c.closePath()
	case driver.DrawFill:
		if !c.unseen(c.st.fill, c.st.fillGrad) {
			c.fill(op.EvenOdd())
		}
	case driver.DrawStroke:
		if !c.unseen(c.st.stroke, c.st.strokeGrad) {
			c.stroke()
		}
	case driver.DrawClip:
		if g := c.geometry(op.EvenOdd()); g != nil {
			c.p.pushLayer(1, g)
			c.st.clips = append(c.st.clips, clipShape{g})
		}
	case driver.DrawFillColor:
		c.st.fill, c.st.fillGrad = op.Color, nil
	case driver.DrawStrokeColor:
		c.st.stroke, c.st.strokeGrad = op.Color, nil
	case driver.DrawFillGradient:
		if g := c.drawing.OpGradient(op); g != nil && len(g.Stops) > 0 {
			c.st.fillGrad = g
		}
	case driver.DrawStrokeGradient:
		if g := c.drawing.OpGradient(op); g != nil && len(g.Stops) > 0 {
			c.st.strokeGrad = g
		}
	case driver.DrawLineWidth:
		c.st.width = op.W
	case driver.DrawLineCap:
		c.st.cap = op.Cap()
	case driver.DrawLineJoin:
		c.st.join = op.Join()
	case driver.DrawMiterLimit:
		c.st.miter = op.W
	case driver.DrawLineDash:
		c.st.dash = nil
		if d := c.drawing.OpDash(op); d != nil {
			c.st.dash = *d
		}
	case driver.DrawLineDashOffset:
		c.st.dashOffset = op.W
	case driver.DrawAlpha:
		c.st.alpha = min(max(op.A(), 0), 1)
	case driver.DrawComposite:
		c.st.composite = op.Composite()
	case driver.DrawShadow:
		c.st.shadow = *op
	case driver.DrawFillText:
		if !c.unseen(c.st.fill, c.st.fillGrad) {
			c.text(op)
		}
	case driver.DrawStrokeText:
		if !c.unseen(c.st.stroke, c.st.strokeGrad) {
			c.text(op)
		}
	case driver.DrawImage:
		if !c.transparent() && !c.shaded(op) {
			if draw, ok := winCanvasImageOp.Get(); ok {
				draw(c, op)
			}
		}
	case driver.DrawVertices:
		if !c.transparent() && !c.shaded(op) {
			if draw, ok := winCanvasVerticesOp.Get(); ok {
				draw(c, op)
			}
		}
	case driver.DrawAtlas:
		if !c.transparent() && !c.shaded(op) {
			if draw, ok := winCanvasAtlasOp.Get(); ok {
				draw(c, op)
			}
		}
	case driver.DrawShader:
		if !c.transparent() {
			c.shaded(op)
		}
	case driver.DrawClear:
		c.clear(op)
	}
}

// transparent reports whether what paints now cannot change a pixel
// whatever it draws, as NSH's player: source-over at zero alpha, which
// hides its shadow too.
func (c *canvasPlayer) transparent() bool {
	return c.st.composite == driver.CompositeSourceOver && c.st.alpha <= 0
}

// unseen reports whether painting with col, or g when not nil, cannot
// change a pixel, so its geometry, layout or bitmap need not be made:
// transparent, or source-over in a transparent paint with no shadow to
// show.
func (c *canvasPlayer) unseen(col driver.Color, g *driver.CanvasGradient) bool {
	if c.transparent() {
		return true
	}
	if c.st.composite != driver.CompositeSourceOver {
		return false
	}
	if sh := c.st.shadow; visible(sh.Color) && (sh.X != 0 || sh.Y != 0 || sh.R() != 0) {
		return false
	}
	if g == nil {
		return !visible(col)
	}
	for _, s := range g.Stops {
		if visible(s.Color) {
			return false
		}
	}
	return true
}

func (c *canvasPlayer) toView(x, y float64) pointF {
	px, py := c.st.ctm.apply(x, y)
	return pointF{float32(px), float32(py)}
}

func (c *canvasPlayer) moveTo(x, y float64) {
	c.cur = c.toView(x, y)
	c.start, c.has = c.cur, true
	c.path = append(c.path, segment{kind: segMove, pts: [3]pointF{c.cur}})
}

func (c *canvasPlayer) lineTo(x, y float64) {
	if !c.has {
		c.moveTo(x, y)
		return
	}
	c.cur = c.toView(x, y)
	c.path = append(c.path, segment{kind: segLine, pts: [3]pointF{c.cur}})
}

func (c *canvasPlayer) cubic(c1, c2, end pointF) {
	c.cur = end
	c.path = append(c.path, segment{kind: segCubic, pts: [3]pointF{c1, c2, end}})
}

func (c *canvasPlayer) closePath() {
	if c.has {
		c.path = append(c.path, segment{kind: segClose})
		c.cur = c.start
	}
}

// ellipseArc adds Bézier curves along an ellipse around (cx, cy) from
// angle a0 by sweep, from where the path is.
func (c *canvasPlayer) ellipseArc(cx, cy, rx, ry, a0, sweep float64) {
	n := max(int(math.Ceil(math.Abs(sweep)/(math.Pi/2)-1e-6)), 1)
	step := sweep / float64(n)
	k := 4.0 / 3 * math.Tan(step/4)
	a := a0
	for range n {
		sin0, cos0 := math.Sincos(a)
		sin1, cos1 := math.Sincos(a + step)
		c.cubic(
			c.toView(cx+rx*(cos0-k*sin0), cy+ry*(sin0+k*cos0)),
			c.toView(cx+rx*(cos1+k*sin1), cy+ry*(sin1-k*cos1)),
			c.toView(cx+rx*cos1, cy+ry*sin1))
		a += step
	}
}

// arc adds an arc as the web's arc() does: joined to the path by a line.
func (c *canvasPlayer) arc(op *driver.DrawOp) {
	x, y, r := float64(op.X), float64(op.Y), max(float64(op.R()), 0)
	a0, a1 := float64(op.A0()), float64(op.A1())
	const full = 2 * math.Pi
	mod := func(v float64) float64 { return v - full*math.Floor(v/full) }
	var sweep float64
	switch {
	case !op.CCW() && a1-a0 >= full:
		sweep = full
	case !op.CCW():
		sweep = mod(a1 - a0)
	case a0-a1 >= full:
		sweep = -full
	default:
		sweep = -mod(a0 - a1)
	}
	sx, sy := x+r*math.Cos(a0), y+r*math.Sin(a0)
	if c.has {
		c.lineTo(sx, sy)
	} else {
		c.moveTo(sx, sy)
	}
	if sweep != 0 {
		c.ellipseArc(x, y, r, r, a0, sweep)
	}
}

// geometry returns the path as a Direct2D geometry filled by the nonzero
// rule, or the even-odd one, or nil when it is empty.
func (c *canvasPlayer) geometry(evenOdd bool) *comObject {
	if len(c.path) == 0 {
		return nil
	}
	mode := uintptr(d2dFillWinding)
	if evenOdd {
		mode = d2dFillAlternate
	}
	return c.p.pathGeometry(mode, func(sink *comObject) {
		open := false
		var start pointF
		for i := range c.path {
			s := &c.path[i]
			switch s.kind {
			case segMove:
				if open {
					sink.call(sinkEndFigure, d2dFigureOpen)
				}
				start = s.pts[0]
				sink.callPoint(sinkBeginFigure, start.x, start.y, d2dFigureFilled)
				open = true
			case segLine:
				if open {
					sink.call(sinkAddLines, uintptr(unsafe.Pointer(&s.pts[0])), 1)
				}
			case segCubic:
				if open {
					b := bezierSegment{s.pts[0], s.pts[1], s.pts[2]}
					sink.call(sinkAddBeziers, uintptr(unsafe.Pointer(&b)), 1)
				}
			case segClose:
				if open {
					sink.call(sinkEndFigure, d2dFigureClosed)
					open = false
					// What follows a close starts where the figure did.
					if i+1 < len(c.path) && c.path[i+1].kind != segMove {
						sink.callPoint(sinkBeginFigure, start.x, start.y, d2dFigureFilled)
						open = true
					}
				}
			}
		}
		if open {
			sink.call(sinkEndFigure, d2dFigureOpen)
		}
	})
}

// color applies the global alpha to col.
func (c *canvasPlayer) color(col driver.Color) driver.Color {
	return scaleColorAlpha(col, c.st.alpha)
}

func scaleColorAlpha(col driver.Color, alpha float32) driver.Color {
	a := math.Round(float64(col&0xff) * float64(alpha))
	return col&^0xff | driver.Color(a)
}

// brush returns a brush of col, or of g when not nil, under the global
// alpha, its space mapped to the render target's user space by to; the caller
// releases it. Nil paints nothing. brushToView maps that user space to canvas
// points (identity for paths, the text transform for text), and bounds, when
// non-nil, bounds the painted shape in canvas points for dithered gradients.
func (c *canvasPlayer) brush(col driver.Color, g *driver.CanvasGradient, to, brushToView matrix, bounds *rectF) *comObject {
	return c.brushWithAlpha(col, g, to, brushToView, c.st.alpha, bounds)
}

func (c *canvasPlayer) brushWithAlpha(col driver.Color, g *driver.CanvasGradient, to, brushToView matrix, alpha float32, bounds *rectF) *comObject {
	props := struct {
		opacity   float32
		transform matrix3x2
	}{opacity: alpha, transform: identity.d2d()}
	if g == nil {
		col = scaleColorAlpha(col, alpha)
		if !visible(col) {
			return nil
		}
		cf := colorOf(col)
		var b *comObject
		c.p.dc.call(rtCreateSolidColorBrush, uintptr(unsafe.Pointer(&cf)), 0, uintptr(unsafe.Pointer(&b)))
		return b
	}
	if c.dither {
		if b, ok := c.ditheredGradient(g, brushToView, alpha, bounds); ok {
			return b
		}
	}
	m := g.Matrix()
	gm := matrix{float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3]), float64(m[4]), float64(m[5])}
	props.transform = gm.then(to).d2d()
	if g.Conic {
		return c.conicBrush(g, gm.then(to), props.opacity)
	}
	stops := make([]gradientStop, len(g.Stops))
	r1, r2 := max(g.R1, 0), max(g.R2, 0)
	for i, s := range g.Stops {
		at := s.Offset
		if g.Radial && r2 > 0 {
			// Direct2D's radial gradients start at a point: the focal
			// circle moves the stops out.
			at = (r1 + s.Offset*(r2-r1)) / r2
		}
		stops[i] = gradientStop{min(max(at, 0), 1), colorOf(s.Color)}
	}
	extend := uintptr(d2dExtendClamp)
	switch g.Spread {
	case driver.SpreadRepeat:
		extend = d2dExtendWrap
	case driver.SpreadReflect:
		extend = d2dExtendMirror
	}
	var collection, b *comObject
	if failed(c.p.dc.call(rtCreateGradientStopCollection, uintptr(unsafe.Pointer(&stops[0])), uintptr(len(stops)),
		d2dGamma22, extend, uintptr(unsafe.Pointer(&collection)))) {
		return nil
	}
	defer collection.release()
	if g.Radial {
		radial := struct {
			center, offset pointF
			rx, ry         float32
		}{center: pointF{g.X2, g.Y2}, offset: pointF{g.X1 - g.X2, g.Y1 - g.Y2}, rx: max(r2, 1e-3), ry: max(r2, 1e-3)}
		c.p.dc.call(rtCreateRadialGradientBrush, uintptr(unsafe.Pointer(&radial)), uintptr(unsafe.Pointer(&props)),
			collection.ptr(), uintptr(unsafe.Pointer(&b)))
		return b
	}
	linear := struct{ start, end pointF }{pointF{g.X1, g.Y1}, pointF{g.X2, g.Y2}}
	c.p.dc.call(rtCreateLinearGradientBrush, uintptr(unsafe.Pointer(&linear)), uintptr(unsafe.Pointer(&props)),
		collection.ptr(), uintptr(unsafe.Pointer(&b)))
	return b
}

// conicBrush paints a conic gradient, which Direct2D has no brush for,
// as a bitmap of its pixels over the canvas, its space mapped to the
// view's points by to.
func (c *canvasPlayer) conicBrush(g *driver.CanvasGradient, to matrix, opacity float32) *comObject {
	scale := c.p.scale
	pw, ph := int(math.Ceil(float64(c.width*scale))), int(math.Ceil(float64(c.height*scale)))
	if pw <= 0 || ph <= 0 || pw*ph > 4<<20 {
		return nil
	}
	inv := to.invert()
	pix := make([]byte, pw*ph*4)
	for y := range ph {
		for x := range pw {
			gx, gy := inv.apply((float64(x)+0.5)/float64(scale), (float64(y)+0.5)/float64(scale))
			a := math.Atan2(gy-float64(g.Y1), gx-float64(g.X1)) - float64(g.Angle)
			t := math.Mod(a+4*math.Pi, 2*math.Pi) / (2 * math.Pi)
			r, gg, bl, al := g.At(t).Components()
			i := (y*pw + x) * 4
			pix[i], pix[i+1], pix[i+2], pix[i+3] = byte(bl*al*255+0.5), byte(gg*al*255+0.5), byte(r*al*255+0.5), byte(al*255+0.5)
		}
	}
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96, dpiY: 96}
	var bmp, b *comObject
	if failed(c.p.dc.callSize(dcCreateBitmap, uint32(pw), uint32(ph), uintptr(unsafe.Pointer(&pix[0])), uintptr(pw*4),
		uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&bmp)))) {
		return nil
	}
	defer bmp.release()
	brushProps := struct {
		opacity   float32
		transform matrix3x2
	}{opacity, scaling(1/float64(scale), 1/float64(scale)).d2d()}
	bitmapProps := struct{ x, y, interpolation uint32 }{d2dExtendClamp, d2dExtendClamp, d2dInterpolationLinear}
	c.p.dc.call(rtCreateBitmapBrush, bmp.ptr(), uintptr(unsafe.Pointer(&bitmapProps)), uintptr(unsafe.Pointer(&brushProps)),
		uintptr(unsafe.Pointer(&b)))
	return b
}

func (c *canvasPlayer) fill(evenOdd bool) {
	g := c.geometry(evenOdd)
	if g == nil {
		return
	}
	defer g.release()
	var bounds *rectF
	if c.dither && c.st.fillGrad != nil {
		var r rectF
		if !failed(g.call(geometryGetBounds, 0, uintptr(unsafe.Pointer(&r)))) {
			bounds = &r
		}
	}
	b := c.brush(c.st.fill, c.st.fillGrad, c.st.ctm, identity, bounds)
	if b == nil {
		return
	}
	defer b.release()
	c.paint(func(dc *comObject, base matrix) {
		c.setTransform(dc, base)
		dc.call(rtFillGeometry, g.ptr(), b.ptr(), 0)
	})
}

func (c *canvasPlayer) stroke() {
	width := float32(float64(c.st.width) * c.st.ctm.stretch())
	if width <= 0 {
		return
	}
	g := c.geometry(false)
	if g == nil {
		return
	}
	defer g.release()
	var bounds *rectF
	if c.dither && c.st.strokeGrad != nil {
		var r rectF
		if !failed(g.call(geometryGetBounds, 0, uintptr(unsafe.Pointer(&r)))) && r.left <= r.right && r.top <= r.bottom {
			// Miter joins reach furthest; square caps reach width/2 * sqrt(2).
			pad := width / 2 * max(c.st.miter, math.Sqrt2)
			r = rectF{r.left - pad, r.top - pad, r.right + pad, r.bottom + pad}
			bounds = &r
		}
	}
	b := c.brush(c.st.stroke, c.st.strokeGrad, c.st.ctm, identity, bounds)
	if b == nil {
		return
	}
	defer b.release()
	style := c.strokeStyle()
	c.paint(func(dc *comObject, base matrix) {
		c.setTransform(dc, base)
		dc.callF(rtDrawGeometry, 0b100, g.ptr(), b.ptr(), f32(width), style.ptr())
	})
}

// setTransform sets dc's transform to base, the view's points.
func (c *canvasPlayer) setTransform(dc *comObject, base matrix) {
	if dc == c.p.dc {
		c.p.setTransform(base)
		return
	}
	t := base.d2d()
	dc.call(rtSetTransform, uintptr(unsafe.Pointer(&t)))
}

// strokeStyle returns the stroke style of the line's ends, joins, miter
// limit and dashes, made once per pass.
func (c *canvasPlayer) strokeStyle() *comObject {
	lineCap := uint32(d2dCapFlat)
	switch c.st.cap {
	case driver.CapRound:
		lineCap = d2dCapRound
	case driver.CapSquare:
		lineCap = d2dCapSquare
	}
	join := uint32(d2dJoinMiterOrBevel)
	switch c.st.join {
	case driver.JoinRound:
		join = d2dJoinRound
	case driver.JoinBevel:
		join = d2dJoinBevel
	}
	// Direct2D's dashes are in line widths.
	var dashes []float32
	w := max(c.st.width, 1e-3)
	for _, d := range c.st.dash {
		dashes = append(dashes, d/w)
	}
	var key strings.Builder
	for _, v := range []float32{float32(lineCap), float32(join), c.st.miter, c.st.dashOffset / w} {
		key.WriteString(strconv.FormatFloat(float64(v), 'g', -1, 32))
		key.WriteByte(',')
	}
	for _, d := range dashes {
		key.WriteString(strconv.FormatFloat(float64(d), 'g', -1, 32))
		key.WriteByte(' ')
	}
	if s, ok := c.strokes[key.String()]; ok {
		return s
	}
	props := strokeStyleProperties{startCap: lineCap, endCap: lineCap, dashCap: lineCap, lineJoin: join,
		miterLimit: max(c.st.miter, 1)}
	var dashPtr uintptr
	if len(dashes) > 0 && dashes[0]+dashes[len(dashes)-1] > 0 {
		props.dashStyle, props.dashOffset = d2dDashCustom, c.st.dashOffset/w
		dashPtr = uintptr(unsafe.Pointer(&dashes[0]))
	} else {
		dashes = nil
	}
	var s *comObject
	if failed(c.p.g.factory.call(d2dFactoryCreateStrokeStyle, uintptr(unsafe.Pointer(&props)), dashPtr,
		uintptr(len(dashes)), uintptr(unsafe.Pointer(&s)))) {
		s = nil
	}
	c.strokes[key.String()] = s
	return s
}

// paint runs draw, which draws a shape on the context it is given with
// the view's points as base: after its shadow, through the effect, and
// mixed by the operator into a canvas bitmap of its own.
func (c *canvasPlayer) paint(draw func(dc *comObject, base matrix)) {
	if c.parts != nil {
		*c.parts = append(*c.parts, draw)
		return
	}
	if sh := c.st.shadow; visible(sh.Color) && (sh.X != 0 || sh.Y != 0 || sh.R() != 0) {
		if list := c.record(draw); list != nil {
			if !c.dither || !c.ditheredShadow(list, sh) {
				c.drawShadow(list, sh)
			}
			list.release()
		}
	}
	if c.off != nil && c.st.composite != driver.CompositeSourceOver {
		if list := c.record(draw); list != nil {
			c.mix(list)
			list.release()
		}
		return
	}
	draw(c.p.dc, c.world)
	c.p.setTransform(c.world)
}

// composed runs draw, which paints an atlas sprite by sprite. Under an operator that clears around what is drawn, the sprites are painted over each other as one draw. Under a shadow each sprite is mixed by itself.
func (c *canvasPlayer) composed(draw func()) {
	if sh := c.st.shadow; !c.st.composite.Unbounded() || visible(sh.Color) && (sh.X != 0 || sh.Y != 0 || sh.R() != 0) {
		draw()
		return
	}
	var parts []func(dc *comObject, base matrix)
	c.parts = &parts
	draw()
	c.parts = nil
	c.paint(func(dc *comObject, base matrix) {
		for _, part := range parts {
			part(dc, base)
		}
	})
	for _, bmp := range c.held {
		bmp.release()
	}
	c.held = nil
}

// hold keeps bmp, whose owner may replace it, until composed has painted it.
func (c *canvasPlayer) hold(bmp *comObject) {
	if c.parts != nil {
		bmp.addRef()
		c.held = append(c.held, bmp)
	}
}

// record records draw on the second context, in the view's points.
func (c *canvasPlayer) record(draw func(dc *comObject, base matrix)) *comObject {
	bake := c.p.g.bake
	var list *comObject
	if failed(bake.call(dcCreateCommandList, uintptr(unsafe.Pointer(&list)))) {
		return nil
	}
	scale := c.pixels()
	bake.call(dcSetTarget, list.ptr())
	bake.callF(rtSetDpi, 0b11, f32(96*scale), f32(96*scale))
	setTextRenderingParams(bake, c.p.windowHWND(), scale)
	bake.call(rtBeginDraw)
	draw(bake, identity)
	hr := bake.call(rtEndDraw, 0, 0)
	bake.call(dcSetTarget, 0)
	if failed(hr) || failed(list.call(commandListClose)) {
		list.release()
		return nil
	}
	return list
}

// drawShadow draws what list recorded through the shadow effect, offset
// in the canvas's points whatever its transform.
func (c *canvasPlayer) drawShadow(list *comObject, sh driver.DrawOp) {
	var e, out *comObject
	if failed(c.p.dc.call(dcCreateEffect, uintptr(unsafe.Pointer(&clsidShadow)), uintptr(unsafe.Pointer(&e)))) {
		return
	}
	defer e.release()
	sigma := max(sh.R(), 0) / 2
	e.call(effectSetValue, 0, d2dPropertyFloat, uintptr(unsafe.Pointer(&sigma)), 4)
	col := colorOf(sh.Color)
	e.call(effectSetValue, 1, d2dPropertyVector4, uintptr(unsafe.Pointer(&col)), 16)
	e.call(effectSetInput, 0, list.ptr(), 1)
	e.call(effectGetOutput, uintptr(unsafe.Pointer(&out)))
	if out == nil {
		return
	}
	defer out.release()
	c.p.setTransform(c.world)
	at := pointF{sh.X, sh.Y}
	c.p.dc.call(dcDrawImage, out.ptr(), uintptr(unsafe.Pointer(&at)), 0, d2dInterpolationLinear, 0)
}

// effect returns a new effect of clsid mixing source over destination
// by mode, or nil.
func (c *canvasPlayer) effect(clsid *guid, mode uint32, destination, source *comObject) (e, out *comObject) {
	if failed(c.p.dc.call(dcCreateEffect, uintptr(unsafe.Pointer(clsid)), uintptr(unsafe.Pointer(&e)))) {
		return nil, nil
	}
	e.call(effectSetValue, 0, d2dPropertyEnum, uintptr(unsafe.Pointer(&mode)), 4)
	e.call(effectSetInput, 0, destination.ptr(), 1)
	e.call(effectSetInput, 1, source.ptr(), 1)
	e.call(effectGetOutput, uintptr(unsafe.Pointer(&out)))
	if out == nil {
		e.release()
		return nil, nil
	}
	return e, out
}

// mix mixes what list recorded with the canvas's bitmap by the operator:
// the composite or blend effect of it over a copy of the bitmap, copied
// over the bitmap where the clips leave room.
func (c *canvasPlayer) mix(list *comObject) {
	p := c.p
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96 * p.scale,
		dpiY: 96 * p.scale}
	pw, ph := uint32(math.Ceil(float64(c.width*p.scale))), uint32(math.Ceil(float64(c.height*p.scale)))
	var dst *comObject
	if failed(p.dc.callSize(dcCreateBitmap, pw, ph, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&dst)))) {
		return
	}
	defer dst.release()
	var objects []*comObject
	defer func() {
		for _, o := range objects {
			o.release()
		}
	}()
	// Pop every active clip layer before flushing and copying c.off:
	// Direct2D refuses Flush while a PushLayer is open, and any prior draws
	// recorded inside an open clip layer only land in c.off once popped.
	p.flatten(func() {
		p.dc.call(rtFlush, 0, 0)
		dst.call(bitmapCopyFromBitmap, 0, c.off.ptr(), 0)
		var e, out *comObject
		if b, ok := c.st.composite.Blend(); ok {
			e, out = c.effect(&clsidBlend, blendModes[b-driver.BlendMultiply], dst, list)
		} else {
			e, out = c.effect(&clsidComposite, compositeModes[c.st.composite], dst, list)
		}
		if out == nil {
			return
		}
		objects = append(objects, e, out)
		p.setTransform(identity)
		area := rectF{0, 0, c.width, c.height}
		mask := c.clipMask(pw, ph)
		if mask == nil {
			p.dc.call(dcDrawImage, out.ptr(), 0, uintptr(unsafe.Pointer(&area)), d2dInterpolationLinear, compositeCopy)
			return
		}
		objects = append(objects, mask)
		// Bake out into a flat bitmap before masking it to the clip, rather
		// than chaining a second Composite effect over a Composite(PLUS) graph
		// that shares dst as an input.
		targetProps := props
		targetProps.options = d2dBitmapTarget
		var mixed *comObject
		if failed(p.dc.callSize(dcCreateBitmap, pw, ph, 0, 0, uintptr(unsafe.Pointer(&targetProps)), uintptr(unsafe.Pointer(&mixed)))) {
			return
		}
		objects = append(objects, mixed)
		p.dc.call(dcSetTarget, mixed.ptr())
		p.dc.call(dcDrawImage, out.ptr(), 0, uintptr(unsafe.Pointer(&area)), d2dInterpolationLinear, compositeCopy)
		p.dc.call(rtFlush, 0, 0)
		p.dc.call(dcSetTarget, c.off.ptr())
		e1, in := c.effect(&clsidComposite, compositeIn, mask, mixed)
		if in == nil {
			if e1 != nil {
				objects = append(objects, e1)
			}
			return
		}
		objects = append(objects, e1, in)
		// Cut the clip region out of c.off and add the masked mixed pixels back:
		// c.off = dst*(1 - mask.a) + mixed*mask.a.
		p.dc.call(dcDrawImage, mask.ptr(), 0, uintptr(unsafe.Pointer(&area)), d2dInterpolationLinear, compositeDstOut)
		p.dc.call(dcDrawImage, in.ptr(), 0, uintptr(unsafe.Pointer(&area)), d2dInterpolationLinear, compositePlus)
	})
	p.setTransform(c.world)
}

// clipMask returns the area the canvas's clips leave, opaque, as a
// bitmap, or nil when nothing clips.
func (c *canvasPlayer) clipMask(pw, ph uint32) *comObject {
	var clips []clipShape
	for _, s := range c.stack {
		clips = append(clips, s.clips...)
	}
	clips = append(clips, c.st.clips...)
	if len(clips) == 0 {
		return nil
	}
	p := c.p
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96 * p.scale,
		dpiY: 96 * p.scale, options: d2dBitmapTarget}
	var mask *comObject
	if failed(p.dc.callSize(dcCreateBitmap, pw, ph, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&mask)))) {
		return nil
	}
	bake := p.g.bake
	bake.call(dcSetTarget, mask.ptr())
	bake.callF(rtSetDpi, 0b11, f32(96*p.scale), f32(96*p.scale))
	bake.call(rtBeginDraw)
	t := identity.d2d()
	bake.call(rtSetTransform, uintptr(unsafe.Pointer(&t)))
	clear := colorF{}
	bake.call(rtClear, uintptr(unsafe.Pointer(&clear)))
	for _, cl := range clips {
		params := layerParameters1{contentBounds: infinite, maskAntialias: d2dAntialiasPerPrimitive,
			maskTransform: identity.d2d(), opacity: 1, mask: cl.g.ptr()}
		bake.call(dcPushLayer, uintptr(unsafe.Pointer(&params)), 0)
	}
	white := colorF{1, 1, 1, 1}
	var brush *comObject
	bake.call(rtCreateSolidColorBrush, uintptr(unsafe.Pointer(&white)), 0, uintptr(unsafe.Pointer(&brush)))
	if brush != nil {
		r := rectF{0, 0, c.width, c.height}
		bake.call(rtFillRectangle, uintptr(unsafe.Pointer(&r)), brush.ptr())
		brush.release()
	}
	for range clips {
		bake.call(rtPopLayer)
	}
	bake.call(rtEndDraw, 0, 0)
	bake.call(dcSetTarget, 0)
	return mask
}

// clear makes a rectangle of the canvas transparent: its own bitmap's
// pixels copied over by transparent ones.
func (c *canvasPlayer) clear(op *driver.DrawOp) {
	path, has, cur, start := c.path, c.has, c.cur, c.start
	c.path, c.has = nil, false
	c.play(&driver.DrawOp{Kind: driver.DrawRect, X: op.X, Y: op.Y, W: op.W, H: op.H})
	g := c.geometry(false)
	c.path, c.has, c.cur, c.start = path, has, cur, start
	if g == nil {
		return
	}
	defer g.release()
	p := c.p
	p.setTransform(c.world)
	if c.off == nil {
		// Without a bitmap of its own, clearing paints what is behind.
		p.fillGeometry(g, background(c.v)|0xff)
		return
	}
	p.dc.call(dcSetPrimitiveBlend, d2dBlendCopy)
	p.dc.call(rtFillGeometry, g.ptr(), p.solid(0).ptr(), 0)
	p.dc.call(dcSetPrimitiveBlend, 0)
}

// text draws op's text with its baseline at its point, moved by its alignment, in the drawing's transform: filled by DirectWrite in the fill paint, or stroked, and filled with geometric precision, as the outlines of its monochrome glyphs while color-glyph runs still draw through DirectWrite.
func (c *canvasPlayer) text(op *driver.DrawOp) {
	text := c.drawing.OpText(op)
	if text == "" {
		return
	}
	layout := c.plainLayout(text, c.drawing.OpFont(op))
	if layout == nil {
		return
	}
	defer layout.release()
	var line lineMetrics
	var count uint32
	layout.call(layoutGetLineMetrics, uintptr(unsafe.Pointer(&line)), 1, uintptr(unsafe.Pointer(&count)))
	x, y := op.X+op.X1, op.Y+op.Y1-line.baseline
	at := translation(float64(x), float64(y)).then(c.st.ctm)
	fill := op.Kind == driver.DrawFillText
	outlined := !fill || op.TextRendering() == driver.TextRenderingGeometricPrecision
	if fill && !outlined {
		b := c.brush(c.st.fill, c.st.fillGrad, translation(-float64(x), -float64(y)), at, nil)
		if b == nil {
			return
		}
		defer b.release()
		if c.st.alpha < 1 {
			if nonColor, color := monochromeRanges(layout); color {
				c.fadedColorText(layout, nonColor, at, x, y, b)
				return
			}
		}
		c.paint(func(dc *comObject, base matrix) {
			c.setTransform(dc, at.then(base))
			dc.callPoint(rtDrawTextLayout, 0, 0, layout.ptr(), b.ptr(), d2dDrawTextEnableColorFont)
		})
		return
	}
	// Stroked glyphs, and geometric-precision filled ones, are their outlines: a window's ClearType and DirectWrite's rendering modes put glyphs on whole or half pixels even with D2D1_DRAW_TEXT_OPTIONS_NO_SNAP. Outlines lose color glyphs' layers, so a fill keeps only those runs on DirectWrite.
	runs, nonColor, color := glyphOutlines(c.p.g.factory, layout, line.baseline, fill)
	defer func() {
		for _, r := range runs {
			r.release()
		}
	}()
	paint, grad := c.st.stroke, c.st.strokeGrad
	if fill {
		paint, grad = c.st.fill, c.st.fillGrad
	}
	b := c.brush(paint, grad, translation(-float64(x), -float64(y)), at, nil)
	if b == nil || (len(runs) == 0 && !(fill && color)) {
		return
	}
	defer b.release()
	drawnRuns := runs
	var colorBrush *comObject
	if fill && color {
		if len(nonColor) > 0 {
			clearBrush := c.clearTextBrush()
			if clearBrush == nil {
				drawnRuns = nil
			} else {
				defer clearBrush.release()
				for _, rng := range nonColor {
					layout.callRange(layoutSetDrawingEffect, 0, rng.start, rng.length, clearBrush.ptr())
				}
			}
		}
		colorBrush = c.colorRunBrush(at, x, y, b)
		if colorBrush != b {
			defer colorBrush.release()
		}
	}
	var style *comObject
	if !fill {
		style = c.strokeStyle()
	}
	c.drawTextRuns(layout, drawnRuns, fill, fill && color, at, b, colorBrush, style, d2dDrawTextNoSnap|d2dDrawTextEnableColorFont)
}

func (c *canvasPlayer) clearTextBrush() *comObject {
	var zero colorF
	props := struct {
		opacity   float32
		transform matrix3x2
	}{opacity: 0, transform: identity.d2d()}
	var b *comObject
	c.p.dc.call(rtCreateSolidColorBrush, uintptr(unsafe.Pointer(&zero)), uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&b)))
	return b
}

func (c *canvasPlayer) colorRunBrush(at matrix, x, y float32, b *comObject) *comObject {
	if c.st.alpha >= 1 {
		return b
	}
	return c.brushWithAlpha(c.st.fill, c.st.fillGrad, translation(-float64(x), -float64(y)), at, 1, nil)
}

func (c *canvasPlayer) drawTextRuns(layout *comObject, runs []*comObject, fill, color bool, at matrix, b, colorBrush, style *comObject, textOpts uintptr) {
	c.paint(func(dc *comObject, base matrix) {
		c.setTransform(dc, at.then(base))
		for _, r := range runs {
			if fill {
				dc.call(rtFillGeometry, r.ptr(), b.ptr(), 0)
			} else {
				dc.callF(rtDrawGeometry, 0b100, r.ptr(), b.ptr(), f32(max(c.st.width, 0)), style.ptr())
			}
		}
		if color {
			if c.st.alpha < 1 && colorBrush != nil {
				c.drawLayoutFaded(dc, layout, colorBrush, textOpts)
			} else {
				dc.callPoint(rtDrawTextLayout, 0, 0, layout.ptr(), b.ptr(), textOpts)
			}
		}
	})
}

// drawLayoutFaded draws layout in a layer of the global alpha, as Direct2D paints
// color glyphs in their own colors whatever the brush's opacity.
func (c *canvasPlayer) drawLayoutFaded(dc, layout, brush *comObject, textOpts uintptr) {
	params := layerParameters1{contentBounds: infinite, maskAntialias: d2dAntialiasPerPrimitive,
		maskTransform: identity.d2d(), opacity: c.st.alpha}
	dc.call(dcPushLayer, uintptr(unsafe.Pointer(&params)), 0)
	dc.callPoint(rtDrawTextLayout, 0, 0, layout.ptr(), brush.ptr(), textOpts)
	dc.call(rtPopLayer)
}

// fadedColorText fills layout, which has color glyphs, under a global alpha
// below 1: the letters in nonColor in b, which carries the alpha, as text
// without color glyphs draws, so they keep their antialiasing, then the
// color glyphs in a layer. Each pass hides the other's glyphs in a clear
// brush; without one, all of the text draws in the layer.
func (c *canvasPlayer) fadedColorText(layout *comObject, nonColor []textRange, at matrix, x, y float32, b *comObject) {
	colorBrush := c.colorRunBrush(at, x, y, b)
	if colorBrush == nil {
		return
	}
	defer colorBrush.release()
	var clearBrush *comObject
	if len(nonColor) > 0 {
		if clearBrush = c.clearTextBrush(); clearBrush != nil {
			defer clearBrush.release()
		}
	}
	setLetters := func(effect uintptr) {
		for _, r := range nonColor {
			layout.callRange(layoutSetDrawingEffect, 0, r.start, r.length, effect)
		}
	}
	c.paint(func(dc *comObject, base matrix) {
		c.setTransform(dc, at.then(base))
		if clearBrush != nil {
			layout.callRange(layoutSetDrawingEffect, 0, 0, math.MaxUint32, clearBrush.ptr())
			setLetters(0)
			// Color glyphs ignore the clear brush too, unless drawn without their colors.
			dc.callPoint(rtDrawTextLayout, 0, 0, layout.ptr(), b.ptr(), 0)
			layout.callRange(layoutSetDrawingEffect, 0, 0, math.MaxUint32, 0)
			setLetters(clearBrush.ptr())
		}
		c.drawLayoutFaded(dc, layout, colorBrush, d2dDrawTextEnableColorFont)
	})
}

// plainLayout returns text in font on one line, or nil, reusing DirectWrite
// text formats and typographies cached per FontKey for the duration of c.
func (c *canvasPlayer) plainLayout(text string, font driver.Font) *comObject {
	fk := driver.FontKeyOf(font)
	cf, ok := c.fonts[fk]
	if !ok {
		format := textFormat(font)
		if format == nil {
			return nil
		}
		format.call(formatSetWordWrapping, dwNoWrap)
		cf = cachedWinFont{format: format, typo: typography(font)}
		if c.fonts == nil {
			c.fonts = make(map[driver.FontKey]cachedWinFont, 4)
		}
		c.fonts[fk] = cf
	}
	var stack [64]uint16
	units := stack[:0]
	for _, r := range text {
		units = utf16.AppendRune(units, r)
	}
	if len(units) == 0 {
		return nil
	}
	var layout *comObject
	if failed(dwriteFactory().callF(dwCreateTextLayout, 0b11000, uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)),
		cf.format.ptr(), f32(unbounded), f32(unbounded), uintptr(unsafe.Pointer(&layout)))) {
		return nil
	}
	if cf.typo != nil {
		layout.callRange(layoutSetTypography, 0, 0, uint32(len(units)), cf.typo.ptr())
	}
	return layout
}

// image draws op's image once it has loaded, and the canvas again when
// it loads.
func (c *canvasPlayer) image(op *driver.DrawOp) {
	imgSrc := c.drawing.Image(op)
	if imgSrc == nil {
		return
	}
	if imgSrc.Offscreen != nil {
		e := c.offscreen(imgSrc.Offscreen)
		if e == nil || e.bitmap == nil {
			return
		}
		nat := e.points
		if imgSrc.Size.Width > 0 && imgSrc.Size.Height > 0 {
			nat = imgSrc.Size
		}
		w, h := op.W, op.H
		if w == 0 && h == 0 {
			w, h = float32(nat.Width), float32(nat.Height)
		}
		src := rectF{0, 0, float32(e.points.Width), float32(e.points.Height)}
		if op.X2 != 0 || op.Y2 != 0 {
			kx := float32(e.points.Width) / max(float32(nat.Width), 1e-3)
			ky := float32(e.points.Height) / max(float32(nat.Height), 1e-3)
			src = rectF{op.X1 * kx, op.Y1 * ky, (op.X1 + op.X2) * kx, (op.Y1 + op.Y2) * ky}
		}
		bmp := e.tinted(c.p, op)
		if bmp == nil {
			return
		}
		dst := rectF{op.X, op.Y, op.X + w, op.Y + h}
		alpha, ctm := c.st.alpha, c.st.ctm
		c.hold(bmp)
		c.paint(func(dc *comObject, base matrix) {
			c.setTransform(dc, ctm.then(base))
			dc.callF(rtDrawBitmap, 0b100, bmp.ptr(), uintptr(unsafe.Pointer(&dst)), f32(alpha), imageInterpolation(op.Sampling()),
				uintptr(unsafe.Pointer(&src)))
		})
		return
	}
	effSrc := *imgSrc
	effSrc.ColorSpace = c.drawing.ImageColorSpace(op)
	s := c.p.canvasImage(effSrc)
	if s == nil || s.pic == nil {
		c.waited = c.waited || (s != nil && s.load != nil)
		return
	}
	c.drawImage(op, s, effSrc)
}

// drawImage draws op's image, src, whose picture s holds.
func (c *canvasPlayer) drawImage(op *driver.DrawOp, s *imageSlot, src driver.ImageSource) {
	bmp := s.canvasBitmap(c.p.dc, op)
	if bmp == nil {
		return
	}
	nat := s.naturalAt(src.Size)
	w, h := op.W, op.H
	if w == 0 && h == 0 {
		w, h = float32(nat.Width), float32(nat.Height)
	}
	crop := rectF{0, 0, float32(s.pic.width), float32(s.pic.height)}
	if op.X2 != 0 || op.Y2 != 0 {
		kx, ky := s.pixelScales(src)
		crop = canvasImageCrop(op.X1, op.Y1, op.X2, op.Y2, kx, ky)
	}
	dst := rectF{op.X, op.Y, op.X + w, op.Y + h}
	c.paintBitmap(bmp, crop, dst, c.st.alpha, c.st.ctm, op.Sampling())
}

// pixelScales returns the pixels a point of src's picture, which s holds, has across and down.
func (s *imageSlot) pixelScales(src driver.ImageSource) (kx, ky float32) {
	density := float32(s.pic.width) / max(float32(s.naturalAt(driver.Size{}).Width), 1e-3)
	x, y := src.PixelScales(float64(s.pic.width), float64(s.pic.height), float64(density))
	return float32(x), float32(y)
}

func canvasImageCrop(x, y, w, h, kx, ky float32) rectF {
	return rectF{x * kx, y * ky, (x + w) * kx, (y + h) * ky}
}

func (c *canvasPlayer) paintBitmap(bmp *comObject, src, dst rectF, alpha float32, transform matrix, sampling driver.ImageSampling) {
	c.paint(func(dc *comObject, base matrix) {
		c.setTransform(dc, transform.then(base))
		dc.callF(rtDrawBitmap, 0b100, bmp.ptr(), uintptr(unsafe.Pointer(&dst)), f32(alpha), imageInterpolation(sampling),
			uintptr(unsafe.Pointer(&src)))
	})
}

// canvasBitmap keeps one tinted copy beside the original. A retained command
// list may still reference an older copy, so its pixels stay immutable.
func (s *imageSlot) canvasBitmap(dc *comObject, op *driver.DrawOp) *comObject {
	if !op.Tinted() || op.Color == 0xffffffff {
		return s.bitmapOf(dc, 0)
	}
	if s.canvasTint != nil && s.canvasTintColor == op.Color && s.canvasTintGeneration == gfxGeneration {
		return s.canvasTint
	}
	releaseAll(&s.canvasTint)
	src := s.pic.frames[0].Pix
	pix := make([]byte, len(src))
	driver.TintImagePixels(pix, src, op.Color, true, true)
	s.canvasTint = pictureBitmap(dc, s.pic, pix, s.src.ColorSpace)
	s.canvasTintColor, s.canvasTintGeneration = op.Color, gfxGeneration
	return s.canvasTint
}

// canvasImage returns src's slot, loading it the first time and painting
// the window again when it loads.
func (w *window) canvasImage(src driver.ImageSource) *imageSlot {
	if w.canvasClosed {
		return nil
	}
	w.canvasImageUse++
	if !w.canvasPassPosted {
		// The paint under way ends before the main thread runs posted work.
		w.canvasPassPosted = true
		w.post(w.endCanvasPass)
	}
	if src.Pixels != nil {
		return w.canvasFrame(src)
	}
	key := src.Key()
	if s := w.canvasImages[key]; s != nil {
		s.used = w.canvasImageUse
		return s
	}
	if w.canvasImages == nil {
		w.canvasImages = map[string]*imageSlot{}
	}
	reserve := 0
	if w.canvasKept[key] == 0 {
		reserve = 1
	}
	w.evictCanvasImages(reserve)
	s := &imageSlot{src: src, used: w.canvasImageUse}
	w.canvasImages[key] = s
	ctx, cancel := context.WithCancel(context.Background())
	s.load = &imageLoad{cancel: cancel}
	go func() {
		var pic *picture
		var nbytes int64
		var err error
		if src.Compressed != nil {
			pic, err = decodeCompressedPicture(src.Compressed)
			nbytes = src.Compressed.ByteSize()
		} else if lf, isLocal, rerr := imageload.ResolveLocalFile(ctx, src); rerr != nil {
			err = rerr
		} else if isLocal {
			pic, err = decodeImageFile(ctx, lf, false, nil)
			nbytes = lf.Size
		} else {
			var data []byte
			data, err = imageload.Load(ctx, src, nil)
			if err == nil {
				pic, err = decode(ctx, data)
				nbytes = int64(len(data))
			}
		}
		if ctx.Err() != nil {
			pic.free()
			return
		}
		w.post(func() {
			cancel()
			if w.canvasImages[key] != s {
				pic.free()
				return
			}
			s.load = nil
			if err != nil {
				pic.free()
				logging.Errorf("nsgo: canvas: image %s: %v", key, err)
				return
			}
			s.pic.free()
			s.pic = pic
			s.bytes = nbytes
			// Shaders and canvases that may draw it draw again.
			for _, v := range w.views {
				if v != nil && v.shaderView != nil {
					v.shaderView.dirty = true
				}
				if v != nil && v.fx != nil && v.fx.sv != nil {
					v.fx.sv.dirty = true
				}
				if v != nil && v.drawing != nil {
					v.canvasCache.release()
				}
			}
			w.canvasLists.Clear()
			w.redrawAll()
			if _, unkeptBytes := w.unkeptCanvasStats(); unkeptBytes > w.canvasImageBytesLimit() {
				w.evictCanvasImages(0)
			}
		})
	}()
	return s
}

// maxCanvasImages bounds the unkept encoded sources a window's canvases keep, loaded or failed, and is exceeded only by loads under way, which are never evicted; the least recently drawn go first, but never one kept via keepCanvasImage or drawn by the paint under way, so a paint drawing more keeps them all until a later paint draws others.
const maxCanvasImages = 64

func (w *window) isCanvasImageKept(key string) bool { return w.canvasKept[key] > 0 }

func (w *window) canvasImageBytesLimit() int64 {
	if !w.canvasImageLimitSet {
		return driver.DefaultImageCacheLimit
	}
	return w.canvasImageLimit
}

func (w *window) setCanvasImageCacheLimit(maxBytes int64) {
	imageload.SetCacheLimit(maxBytes)
	if maxBytes < 0 {
		maxBytes = 0
	}
	w.canvasImageLimit = maxBytes
	w.canvasImageLimitSet = true
	w.canvasPass = w.canvasImageUse
	w.evictCanvasImages(0)
	for _, v := range w.views {
		if v != nil && v.shaderView != nil {
			v.shaderView.images.setLimit(maxBytes, w.isCanvasImageKept)
		}
		if v != nil && v.fx != nil && v.fx.sv != nil {
			v.fx.sv.images.setLimit(maxBytes, w.isCanvasImageKept)
		}
	}
}

func (w *window) trimCanvasImages() {
	w.canvasPass = w.canvasImageUse
	for key, slot := range w.canvasImages {
		if w.canvasKept[key] == 0 && slot.load == nil {
			slot.reset(driver.ImageSource{})
			delete(w.canvasImages, key)
		}
	}
	for _, v := range w.views {
		if v != nil && v.shaderView != nil {
			v.shaderView.images.trimAllUnkept(w.isCanvasImageKept)
		}
		if v != nil && v.fx != nil && v.fx.sv != nil {
			v.fx.sv.images.trimAllUnkept(w.isCanvasImageKept)
		}
	}
}

func (w *window) keepCanvasImage(key string) {
	imageload.Keep(w, key)
	if w.canvasClosed || key == "" {
		return
	}
	if w.canvasKept == nil {
		w.canvasKept = map[string]int{}
	}
	w.canvasKept[key]++
}

func (w *window) releaseCanvasImage(key string) {
	imageload.Release(w, key)
	if w.canvasClosed || key == "" {
		return
	}
	n := w.canvasKept[key]
	if n <= 0 {
		return
	}
	if n == 1 {
		delete(w.canvasKept, key)
	} else {
		w.canvasKept[key] = n - 1
	}
	w.evictCanvasImages(0)
	for _, v := range w.views {
		if v != nil && v.shaderView != nil {
			v.shaderView.images.trim(w.isCanvasImageKept)
		}
		if v != nil && v.fx != nil && v.fx.sv != nil {
			v.fx.sv.images.trim(w.isCanvasImageKept)
		}
	}
}

func (w *window) unkeptCanvasImages() int {
	n, _ := w.unkeptCanvasStats()
	return n
}

func (w *window) unkeptCanvasStats() (count int, bytes int64) {
	for key, slot := range w.canvasImages {
		if w.canvasKept[key] == 0 {
			count++
			bytes += slot.bytes
		}
	}
	return count, bytes
}

func (w *window) evictCanvasImages(reserve int) {
	limit := w.canvasImageBytesLimit()
	unkept, unkeptBytes := w.unkeptCanvasStats()
	for unkept+reserve > maxCanvasImages || unkeptBytes > limit || (limit == 0 && unkept > 0) {
		var oldest string
		var at uint64 = math.MaxUint64
		for key, slot := range w.canvasImages {
			// A kept image stays out of eviction; a load under way stays too: cancelling it would leave the canvases drawing it without the image until they paint again.
			if w.canvasKept[key] == 0 && slot.load == nil && slot.used < at {
				oldest, at = key, slot.used
			}
		}
		if at > w.canvasPass {
			// Every unkept image loaded was drawn by the paint under way, or none has loaded: evicting one would load it again at the next paint, forever.
			break
		}
		old := w.canvasImages[oldest]
		unkeptBytes -= old.bytes
		old.reset(driver.ImageSource{})
		delete(w.canvasImages, oldest)
		unkept--
	}
}

// endCanvasPass ends the paint that drew the images used so far: they may be evicted from now on.
func (w *window) endCanvasPass() {
	w.canvasPassPosted = false
	w.canvasLastPass, w.canvasPass = w.canvasPass, w.canvasImageUse
	w.trimCanvasFrames(0, 0)
}

func (w *window) closeCanvasImages() {
	w.canvasClosed = true
	imageload.ReleaseOwner(w)
	w.closeOffscreen()
	for _, s := range w.canvasFrames {
		s.reset(driver.ImageSource{})
	}
	w.canvasFrames = nil
	w.canvasFramePixels = 0
	for key, s := range w.canvasImages {
		s.reset(driver.ImageSource{})
		delete(w.canvasImages, key)
	}
	clear(w.canvasKept)
}

// maxCanvasFrames and maxCanvasFramePixels bound the pictures a window keeps of the pixels its canvases draw, but for those the last two paints drew, by count and by their pixels together (8 Mi, four 1920x1080 frames): a stream's older versions are never drawn again. The bounds do not cap what the last two paints drew, so a window whose canvases draw more than they hold in a paint keeps two paints of its copies.
const (
	maxCanvasFrames      = 8
	maxCanvasFramePixels = 1 << 23
)

func pixelCount(p *image.RGBA) int { return p.Rect.Dx() * p.Rect.Dy() }

// canvasFrame returns the slot of src's pixels, made at once. The window keeps those the last two paints drew, and of older ones the latest few, by the core's copy, the most recently drawn last: a canvas that draws again at the same versions makes none anew however many it draws, and the rest go, as each version is a copy of its own.
func (w *window) canvasFrame(src driver.ImageSource) *imageSlot {
	for i, s := range w.canvasFrames {
		if s.src.Pixels == src.Pixels && s.src.ColorSpace == src.ColorSpace {
			s.used = w.canvasImageUse
			copy(w.canvasFrames[i:], w.canvasFrames[i+1:])
			w.canvasFrames[len(w.canvasFrames)-1] = s
			return s
		}
	}
	s := &imageSlot{used: w.canvasImageUse}
	s.showPixels(src)
	w.trimCanvasFrames(1, pixelCount(src.Pixels))
	w.canvasFramePixels += pixelCount(src.Pixels)
	w.canvasFrames = append(w.canvasFrames, s)
	return s
}

// trimCanvasFrames releases the least recently drawn frames until frames more of pixels more fit the bounds, keeping those the last two paints drew: releasing one would make it again at the next paint, every paint, for canvases that draw more than the bounds hold (#2743).
func (w *window) trimCanvasFrames(frames, pixels int) {
	for len(w.canvasFrames) > 0 && w.canvasFrames[0].used <= w.canvasLastPass &&
		(len(w.canvasFrames)+frames > maxCanvasFrames || w.canvasFramePixels+pixels > maxCanvasFramePixels) {
		w.canvasFramePixels -= pixelCount(w.canvasFrames[0].src.Pixels)
		w.canvasFrames[0].reset(driver.ImageSource{})
		w.canvasFrames = slices.Delete(w.canvasFrames, 0, 1)
	}
}

var clsidFlood = parseGUID("61c23c20-ae69-4d8e-94cf-50078df638f2")

// drawTinted draws what record draws in color c alone, where it drew
// anything: a text's bound color over all of its glyphs. It records into
// a command list, as drawFiltered does, and draws a flood of c through
// the composite effect's source-in.
func (p *painter) drawTinted(world matrix, c driver.Color, record func()) {
	var list *comObject
	if failed(p.dc.call(dcCreateCommandList, uintptr(unsafe.Pointer(&list)))) {
		record()
		return
	}
	defer list.release()
	p.flatten(func() {
		var target *comObject
		p.dc.call(dcGetTarget, uintptr(unsafe.Pointer(&target)))
		p.dc.call(dcSetTarget, list.ptr())
		pushed, split, m := p.pushed, p.split, p.m
		p.pushed, p.split = nil, nil
		p.setTransform(identity)
		record()
		for len(p.pushed) > 0 {
			p.pop()
		}
		p.pushed, p.split = pushed, split
		p.dc.call(dcSetTarget, target.ptr())
		target.release()
		p.m = m
	})
	if failed(list.call(commandListClose)) {
		return
	}
	var flood, floodOut *comObject
	if failed(p.dc.call(dcCreateEffect, uintptr(unsafe.Pointer(&clsidFlood)), uintptr(unsafe.Pointer(&flood)))) {
		return
	}
	defer flood.release()
	col := colorOf(c)
	flood.call(effectSetValue, 0, d2dPropertyVector4, uintptr(unsafe.Pointer(&col)), 16)
	flood.call(effectGetOutput, uintptr(unsafe.Pointer(&floodOut)))
	if floodOut == nil {
		return
	}
	defer floodOut.release()
	c2 := &canvasPlayer{p: p}
	e, out := c2.effect(&clsidComposite, compositeIn, list, floodOut)
	if out == nil {
		return
	}
	defer e.release()
	defer out.release()
	p.setTransform(world)
	var bounds rectF
	p.dc.call(dcGetImageLocalBounds, list.ptr(), uintptr(unsafe.Pointer(&bounds)))
	p.dc.call(dcDrawImage, out.ptr(), 0, uintptr(unsafe.Pointer(&bounds)), d2dInterpolationLinear, 0)
}
