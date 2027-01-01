package driver

import (
	"math"
	"unicode/utf8"
)

// CanvasDamage returns the part of a canvas that playing after instead of
// before changes, in the canvas's points, as NSH's DamageScan: before and
// after are one drawing's ops with its bound arguments at two moments, so
// they differ only in those arguments. It replays both for their
// geometry (the transform and the path, line widths, joins and caps,
// shadows) and adds up the bounds of the painting ops that changed or
// paint with state that did (the transform, the path, the alpha, the
// paint, the line's settings, the shadow), under both. Bounds are
// conservative: curves by their control points, arcs by their circle,
// strokes by half their width times the transform's largest scale, times
// the miter limit at miter joins or √2 at square caps, shadows by twice
// their blur past their offset, text by 1.5 em per character and 1.5 em
// above and below its baseline. It reports false where only a full
// redraw is right: a changed clip, changed painting under a composite
// operation other than source-over, which changes pixels outside its
// shape, an image at its natural size, or bounds that are not finite.
// A platform that redraws the area replays the whole drawing clipped to
// it, so the pixels are those of a full redraw.
func CanvasDamage(drawing *Drawing, before, after []DrawOp) (Bounds, bool) {
	if len(before) != len(after) {
		return Bounds{}, false
	}
	var d damageScan
	d.drawing = drawing
	d.before = before
	d.reset()
	for i := range after {
		a, b := &before[i], &after[i]
		if !d.step(i, a, b, *a != *b) {
			return Bounds{}, false
		}
	}
	if d.empty {
		return Bounds{}, true
	}
	if !finite(d.box.x0) || !finite(d.box.y0) || !finite(d.box.x1) || !finite(d.box.y1) {
		return Bounds{}, false
	}
	return Bounds{Origin: Point{X: Points(d.box.x0), Y: Points(d.box.y0)},
		Size: Size{Width: Points(d.box.x1 - d.box.x0), Height: Points(d.box.y1 - d.box.y0)}}, true
}

// Equal reports whether a and b carry identical DrawOp fields.
func (a DrawOp) Equal(b DrawOp) bool {
	return a == b
}

func finite(v float64) bool { return !math.IsInf(v, 0) && !math.IsNaN(v) }

// box is a rectangle by its edges; an empty one has x0 > x1.
type box struct{ x0, y0, x1, y1 float64 }

var noBox = box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}

func (b *box) add(p cpoint) {
	b.x0, b.y0 = min(b.x0, p.x), min(b.y0, p.y)
	b.x1, b.y1 = max(b.x1, p.x), max(b.y1, p.y)
}

func (b *box) addXY(x, y float64) {
	b.x0, b.y0 = min(b.x0, x), min(b.y0, y)
	b.x1, b.y1 = max(b.x1, x), max(b.y1, y)
}

func (b *box) addRect(x0, y0, x1, y1 float64) {
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	b.x0, b.y0 = min(b.x0, x0), min(b.y0, y0)
	b.x1, b.y1 = max(b.x1, x1), max(b.y1, y1)
}

func (b box) union(o box) box {
	return box{min(b.x0, o.x0), min(b.y0, o.y0), max(b.x1, o.x1), max(b.y1, o.y1)}
}

func (b box) inflate(by float64) box {
	if b.x0 > b.x1 {
		return b
	}
	return box{b.x0 - by, b.y0 - by, b.x1 + by, b.y1 + by}
}

// damageState is the drawing state one replay paints with, and whether
// each part changed between the two replays.
type damageState struct {
	m                canvasMatrix
	width, miter     float64
	cap              LineCap
	join             LineJoin
	shadowX, shadowY float64
	shadowR          float64
	shadow           bool
	composite        CompositeOp
	// moved, painted and composed are set once the transform; the alpha,
	// paints, line or shadow; or the composite operation changed.
	moved, painted, composed bool
}

// damageScan replays two ops lists side by side.
type damageScan struct {
	drawing    *Drawing
	before     []DrawOp
	cur        [2]damageState
	savedBuf   [8][2]damageState
	savedTop   int
	savedExtra [][2]damageState
	// path is the current path's bounds in canvas points, per replay;
	// pathMoved whether it differs between them. When pathDeferred is true,
	// unchanged path ops in before[pathStart:idx] have not yet been added to
	// path and are materialized only if a transform, path change, or dirty
	// fill/stroke needs them.
	path             [2]box
	pathStart        int
	pathDeferred     bool
	pathMaterialized bool
	pathMoved        bool
	box              box
	empty            bool
}

func (d *damageScan) reset() {
	s := damageState{m: canvasIdentity, width: 1, miter: 10}
	d.cur = [2]damageState{s, s}
	d.savedTop = 0
	d.savedExtra = d.savedExtra[:0]
	d.path = [2]box{noBox, noBox}
	d.pathStart = 0
	d.pathDeferred = false
	d.pathMaterialized = false
	d.pathMoved = false
	d.box, d.empty = noBox, true
}

func (d *damageScan) flushDeferredPath(until int) {
	if !d.pathDeferred {
		return
	}
	d.pathDeferred = false
	d.pathMaterialized = true
	for j := d.pathStart; j < until; j++ {
		op := &d.before[j]
		switch op.Kind {
		case DrawMoveTo, DrawLineTo, DrawQuadTo, DrawCubicTo, DrawArc, DrawRect, DrawRoundRect, DrawEllipse:
			d.addPath(0, op)
		}
	}
	d.path[1] = d.path[0]
}

// step plays op a of the first replay and b of the second, which differ
// when changed, and reports false when only a full redraw is right.
func (d *damageScan) step(idx int, a, b *DrawOp, changed bool) bool {
	switch b.Kind {
	case DrawSave:
		if d.pathDeferred {
			d.flushDeferredPath(idx)
		}
		if d.savedTop < len(d.savedBuf) {
			d.savedBuf[d.savedTop] = d.cur
			d.savedTop++
		} else {
			d.savedExtra = append(d.savedExtra, d.cur)
		}
	case DrawRestore:
		if d.pathDeferred {
			d.flushDeferredPath(idx)
		}
		if n := len(d.savedExtra); n > 0 {
			d.cur, d.savedExtra = d.savedExtra[n-1], d.savedExtra[:n-1]
		} else if d.savedTop > 0 {
			d.savedTop--
			d.cur = d.savedBuf[d.savedTop]
		}
	case DrawTranslate, DrawScale, DrawRotate, DrawTransform, DrawSetTransform:
		if d.pathDeferred {
			d.flushDeferredPath(idx)
		}
		if !changed && !d.cur[1].moved {
			if b.Kind == DrawSetTransform {
				d.cur[0].m = opMatrix(b)
			} else {
				d.cur[0].m = d.cur[0].m.then(local(b))
			}
			d.cur[1].m = d.cur[0].m
			return true
		}
		if a.Kind == DrawSetTransform {
			d.cur[0].m = opMatrix(a)
		} else {
			d.cur[0].m = d.cur[0].m.then(local(a))
		}
		if b.Kind == DrawSetTransform {
			d.cur[1].m = opMatrix(b)
		} else {
			d.cur[1].m = d.cur[1].m.then(local(b))
		}
		if changed {
			d.cur[0].moved = true
			d.cur[1].moved = true
		}
	case DrawBeginPath:
		d.path, d.pathMoved = [2]box{noBox, noBox}, false
		d.pathStart = idx + 1
		d.pathDeferred = false
		d.pathMaterialized = false
	case DrawMoveTo, DrawLineTo, DrawQuadTo, DrawCubicTo, DrawArc, DrawRect, DrawRoundRect, DrawEllipse:
		if !changed && !d.cur[1].moved && !d.pathMoved {
			if !d.pathMaterialized {
				if !d.pathDeferred {
					d.pathStart = idx
					d.pathDeferred = true
				}
				return true
			}
			d.addPath(0, b)
			d.path[1] = d.path[0]
			return true
		}
		if d.pathDeferred {
			d.flushDeferredPath(idx)
		} else {
			d.pathMaterialized = true
		}
		d.addPath(0, a)
		d.addPath(1, b)
		d.pathMoved = d.pathMoved || changed || d.cur[1].moved
	case DrawClosePath:
	case DrawClip:
		if d.pathMoved || changed {
			return false
		}
	case DrawFillColor, DrawStrokeColor, DrawAlpha, DrawFillGradient, DrawStrokeGradient, DrawLineDash,
		DrawLineDashOffset:
		if changed {
			d.cur[0].painted = true
			d.cur[1].painted = true
		}
	case DrawLineWidth:
		d.cur[0].width = float64(a.W)
		d.cur[1].width = float64(b.W)
		if changed {
			d.cur[0].painted = true
			d.cur[1].painted = true
		}
	case DrawLineCap:
		d.cur[0].cap = a.Cap()
		d.cur[1].cap = b.Cap()
		if changed {
			d.cur[0].painted = true
			d.cur[1].painted = true
		}
	case DrawLineJoin:
		d.cur[0].join = a.Join()
		d.cur[1].join = b.Join()
		if changed {
			d.cur[0].painted = true
			d.cur[1].painted = true
		}
	case DrawMiterLimit:
		d.cur[0].miter = float64(a.W)
		d.cur[1].miter = float64(b.W)
		if changed {
			d.cur[0].painted = true
			d.cur[1].painted = true
		}
	case DrawShadow:
		d.cur[0].shadow = a.Color&0xff != 0
		d.cur[0].shadowX, d.cur[0].shadowY, d.cur[0].shadowR = float64(a.X), float64(a.Y), float64(a.R())
		d.cur[1].shadow = b.Color&0xff != 0
		d.cur[1].shadowX, d.cur[1].shadowY, d.cur[1].shadowR = float64(b.X), float64(b.Y), float64(b.R())
		if changed {
			d.cur[0].painted = true
			d.cur[1].painted = true
		}
	case DrawComposite:
		d.cur[0].composite = a.Composite()
		d.cur[1].composite = b.Composite()
		if changed {
			d.cur[0].composed = true
			d.cur[1].composed = true
		}
	case DrawFill:
		s := &d.cur[1]
		if !changed && !s.painted && !d.pathMoved && !s.moved && !s.composed {
			return true
		}
		if d.pathDeferred {
			d.flushDeferredPath(idx)
		}
		return d.paintBoxes(d.path[0], d.path[1])
	case DrawStroke:
		s := &d.cur[1]
		if !changed && !s.painted && !d.pathMoved && !s.moved && !s.composed {
			return true
		}
		if d.pathDeferred {
			d.flushDeferredPath(idx)
		}
		return d.paintBoxes(d.path[0].inflate(d.cur[0].strokeReach()), d.path[1].inflate(d.cur[1].strokeReach()))
	case DrawFillText, DrawStrokeText, DrawClear, DrawImage, DrawVertices, DrawAtlas, DrawShader:
		s := &d.cur[1]
		if !changed && !s.painted && !s.moved && !s.composed {
			return true
		}
		if b.Kind == DrawImage && (b.W == 0 || b.H == 0 || a.W == 0 || a.H == 0) {
			return false
		}
		return d.paintBoxes(d.cur[0].opBox(d.drawing, a), d.cur[1].opBox(d.drawing, b))
	}
	return true
}

// paintBoxes adds what a painting op covers in both replays, b0 and b1 being
// its bounds in each replay before its shadow.
func (d *damageScan) paintBoxes(b0, b1 box) bool {
	if d.cur[0].composite != CompositeSourceOver || d.cur[1].composite != CompositeSourceOver {
		return false
	}
	boxes := [2]box{b0, b1}
	for i := range d.cur {
		s := &d.cur[i]
		b := boxes[i]
		if s.shadow {
			reach := 2 * s.shadowR
			b = b.union(box{b.x0 + s.shadowX - reach, b.y0 + s.shadowY - reach, b.x1 + s.shadowX + reach,
				b.y1 + s.shadowY + reach})
		}
		if b.x0 > b.x1 {
			continue
		}
		d.box, d.empty = d.box.union(b), false
	}
	return true
}

// addPath adds what op adds to replay i's path.
func (d *damageScan) addPath(i int, op *DrawOp) {
	m, p := d.cur[i].m, &d.path[i]
	if m == canvasIdentity {
		switch op.Kind {
		case DrawMoveTo, DrawLineTo:
			p.addXY(float64(op.X), float64(op.Y))
		case DrawQuadTo:
			p.addXY(float64(op.X1), float64(op.Y1))
			p.addXY(float64(op.X), float64(op.Y))
		case DrawCubicTo:
			p.addXY(float64(op.X1), float64(op.Y1))
			p.addXY(float64(op.X2), float64(op.Y2))
			p.addXY(float64(op.X), float64(op.Y))
		case DrawArc:
			r := math.Abs(float64(op.R()))
			x, y := float64(op.X), float64(op.Y)
			p.addRect(x-r, y-r, x+r, y+r)
		case DrawRect, DrawRoundRect:
			x, y := float64(op.X), float64(op.Y)
			p.addRect(x, y, float64(op.X+op.W), float64(op.Y+op.H))
		case DrawEllipse:
			rx, ry := math.Abs(float64(op.R())), math.Abs(float64(op.RY()))
			x, y := float64(op.X), float64(op.Y)
			p.addRect(x-rx, y-ry, x+rx, y+ry)
		}
		return
	}
	switch op.Kind {
	case DrawMoveTo, DrawLineTo:
		p.add(m.apply(cpoint{float64(op.X), float64(op.Y)}))
	case DrawQuadTo:
		p.add(m.apply(cpoint{float64(op.X1), float64(op.Y1)}))
		p.add(m.apply(cpoint{float64(op.X), float64(op.Y)}))
	case DrawCubicTo:
		p.add(m.apply(cpoint{float64(op.X1), float64(op.Y1)}))
		p.add(m.apply(cpoint{float64(op.X2), float64(op.Y2)}))
		p.add(m.apply(cpoint{float64(op.X), float64(op.Y)}))
	case DrawArc:
		r := float32(math.Abs(float64(op.R())))
		addTransformedRect(p, m, op.X-r, op.Y-r, op.X+r, op.Y+r)
	case DrawRect, DrawRoundRect:
		addTransformedRect(p, m, op.X, op.Y, op.X+op.W, op.Y+op.H)
	case DrawEllipse:
		rx, ry := float32(math.Abs(float64(op.R()))), float32(math.Abs(float64(op.RY())))
		addTransformedRect(p, m, op.X-rx, op.Y-ry, op.X+rx, op.Y+ry)
	}
}

func addTransformedRect(p *box, m canvasMatrix, x0, y0, x1, y1 float32) {
	fx0, fy0, fx1, fy1 := float64(x0), float64(y0), float64(x1), float64(y1)
	p.add(m.apply(cpoint{fx0, fy0}))
	p.add(m.apply(cpoint{fx1, fy0}))
	p.add(m.apply(cpoint{fx0, fy1}))
	p.add(m.apply(cpoint{fx1, fy1}))
}

// scale is the largest factor m stretches a length by.
func (m canvasMatrix) scale() float64 {
	return max(hypotFast(m.a, m.b), hypotFast(m.c, m.d))
}

// strokeReach is how far a stroke reaches past its path.
func (s *damageState) strokeReach() float64 {
	reach := s.width / 2 * s.m.scale()
	switch {
	case s.join == JoinMiter:
		reach *= max(s.miter, 1)
	case s.cap == CapSquare:
		reach *= math.Sqrt2
	}
	return reach
}

// opBox is what a text, clear or image op covers.
func (s *damageState) opBox(d *Drawing, op *DrawOp) box {
	b := noBox
	switch op.Kind {
	case DrawAtlas:
		for _, sprite := range d.AtlasSprites(op) {
			t := sprite.Transform
			m := s.m.then(canvasMatrix{
				a: float64(t.A), b: float64(t.B),
				c: float64(t.C), d: float64(t.D),
				e: float64(t.TX), f: float64(t.TY),
			})
			w, h := float64(sprite.Rect.Size.Width), float64(sprite.Rect.Size.Height)
			b.add(m.apply(cpoint{}))
			b.add(m.apply(cpoint{w, 0}))
			b.add(m.apply(cpoint{0, h}))
			b.add(m.apply(cpoint{w, h}))
		}
	case DrawFillText, DrawStrokeText:
		em := float32(d.OpFont(op).Size)
		if em <= 0 {
			em = 10
		}
		x, y := op.X+op.X1, op.Y+op.Y1
		n := float32(utf8.RuneCountInString(d.OpText(op)))
		addTransformedRect(&b, s.m, x-1.5*em, y-1.5*em, x+1.5*em*max(n, 1), y+1.5*em)
		if op.Kind == DrawStrokeText {
			b = b.inflate(s.strokeReach())
		}
	default:
		addTransformedRect(&b, s.m, op.X, op.Y, op.X+op.W, op.Y+op.H)
	}
	return b
}
