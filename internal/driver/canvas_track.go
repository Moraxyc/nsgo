package driver

import "math"

// drawTrack replays a recording for its geometry: the transform with its
// saves, the current path in the canvas's own points and the line style,
// for the operations that read them and for the queries, as NSH's
// point_in_path replays what was recorded.
type drawTrack struct {
	at    int // the ops replayed
	st    trackState
	stack []trackState
	segs  []trackSeg
	// pathOps are the ops that built the current path, with the
	// transform each was recorded under.
	pathOps    []pathOp
	cur, start cpoint // in the canvas's points
	has        bool
	// expanded holds the plain ops an arc, ellipse or round rect expands to while add replays them, reused so tracking a shape does not allocate.
	expanded []DrawOp
}

type trackState struct {
	m        canvasMatrix
	fill     Color
	width    float64
	miter    float64
	cap      LineCap
	join     LineJoin
	align    TextAlign
	baseline TextBaseline
}

type pathOp struct {
	op int
	m  canvasMatrix
}

const (
	segMoveTo uint8 = iota
	segLineTo
	segCubicTo
	segClose
)

// trackSeg is a piece of the current path in the canvas's points.
type trackSeg struct {
	kind uint8
	p    [3]cpoint
}

func newTrack() *drawTrack {
	return &drawTrack{st: trackState{m: canvasIdentity, fill: RGB(0x000000), width: 1, miter: 10, align: TextAlignStart}}
}

func (t *drawTrack) reset() {
	t.at = 0
	t.st = trackState{m: canvasIdentity, fill: RGB(0x000000), width: 1, miter: 10, align: TextAlignStart}
	t.stack = t.stack[:0]
	t.segs = t.segs[:0]
	t.pathOps = t.pathOps[:0]
	t.cur, t.start, t.has = cpoint{}, cpoint{}, false
}

// tracked replays the ops recorded since the last call.
func (d *Drawing) tracked() *drawTrack {
	if d.track == nil {
		d.track = newTrack()
	}
	t := d.track
	for ; t.at < len(d.Ops); t.at++ {
		t.replay(&d.Ops[t.at], t.at)
	}
	return t
}

// tracked replays the path's ops in its own coordinates.
func (p *Path) tracked() *drawTrack {
	if p.track == nil {
		p.track = newTrack()
	}
	t := p.track
	for ; t.at < len(p.ops); t.at++ {
		t.replay(&p.ops[t.at], t.at)
	}
	return t
}

func (t *drawTrack) replay(op *DrawOp, at int) {
	switch op.Kind {
	case DrawSave:
		t.stack = append(t.stack, t.st)
	case DrawRestore:
		if n := len(t.stack); n > 0 {
			t.st = t.stack[n-1]
			t.stack = t.stack[:n-1]
		}
	case DrawTranslate, DrawScale, DrawRotate, DrawTransform:
		t.st.m = t.st.m.then(local(op))
	case DrawSetTransform:
		t.st.m = opMatrix(op)
	case DrawFillColor:
		t.st.fill = op.Color
	case DrawLineWidth:
		t.st.width = float64(op.W)
	case DrawLineCap:
		t.st.cap = op.Cap()
	case DrawLineJoin:
		t.st.join = op.Join()
	case DrawMiterLimit:
		t.st.miter = float64(op.W)
	case DrawTextAlign:
		t.st.align = op.TextAlign()
	case DrawTextBaseline:
		t.st.baseline = op.TextBaseline()
	case DrawBeginPath:
		t.segs, t.pathOps, t.has = t.segs[:0], t.pathOps[:0], false
	case DrawMoveTo, DrawLineTo, DrawQuadTo, DrawCubicTo, DrawArc, DrawRect, DrawRoundRect, DrawEllipse,
		DrawClosePath:
		t.pathOps = append(t.pathOps, pathOp{op: at, m: t.st.m})
		t.add(op, t.st.m)
	}
}

// add adds a path op to the current path through m.
func (t *drawTrack) add(op *DrawOp, m canvasMatrix) {
	pt := func(x, y float32) cpoint { return m.apply(cpoint{float64(x), float64(y)}) }
	switch op.Kind {
	case DrawMoveTo:
		t.moveTo(pt(op.X, op.Y))
	case DrawLineTo:
		t.lineTo(pt(op.X, op.Y))
	case DrawQuadTo:
		q := pt(op.X1, op.Y1)
		if !t.has {
			t.moveTo(q)
		}
		e := pt(op.X, op.Y)
		c1 := cpoint{t.cur.x + 2.0/3*(q.x-t.cur.x), t.cur.y + 2.0/3*(q.y-t.cur.y)}
		c2 := cpoint{e.x + 2.0/3*(q.x-e.x), e.y + 2.0/3*(q.y-e.y)}
		t.cubic(c1, c2, e)
	case DrawCubicTo:
		if !t.has {
			t.moveTo(pt(op.X1, op.Y1))
		}
		t.cubic(pt(op.X1, op.Y1), pt(op.X2, op.Y2), pt(op.X, op.Y))
	case DrawArc:
		t.expanded = appendEllipseArc(t.expanded[:0], t.has, op.X, op.Y, op.R(), op.R(), 0, op.A0(), op.A1(), op.CCW())
		t.addAll(t.expanded, m)
	case DrawRect:
		x, y, w, h := op.X, op.Y, op.W, op.H
		t.moveTo(pt(x, y))
		t.lineTo(pt(x+w, y))
		t.lineTo(pt(x+w, y+h))
		t.lineTo(pt(x, y+h))
		t.closePath()
		t.moveTo(pt(x, y))
	case DrawRoundRect:
		r := op.R()
		t.expanded = appendRoundRect(t.expanded[:0], op.X, op.Y, op.W, op.H, [4]float32{r, r, r, r})
		t.addAll(t.expanded, m)
	case DrawEllipse:
		t.expanded = appendEllipse(t.expanded[:0], op.X, op.Y, op.R(), op.RY())
		t.addAll(t.expanded, m)
	case DrawClosePath:
		t.closePath()
	}
}

// addAll adds ops through m, by index so no op is copied to the heap. Given t.expanded, they are only moves, lines, cubics and closes, which never expand again, so t.expanded stays as it is while they are added.
func (t *drawTrack) addAll(ops []DrawOp, m canvasMatrix) {
	for i := range ops {
		t.add(&ops[i], m)
	}
}

func (t *drawTrack) moveTo(p cpoint) {
	t.cur, t.start, t.has = p, p, true
	t.segs = append(t.segs, trackSeg{kind: segMoveTo, p: [3]cpoint{p}})
}

func (t *drawTrack) lineTo(p cpoint) {
	if !t.has {
		t.moveTo(p)
		return
	}
	t.cur = p
	t.segs = append(t.segs, trackSeg{kind: segLineTo, p: [3]cpoint{p}})
}

func (t *drawTrack) cubic(c1, c2, e cpoint) {
	t.cur = e
	t.segs = append(t.segs, trackSeg{kind: segCubicTo, p: [3]cpoint{c1, c2, e}})
}

func (t *drawTrack) closePath() {
	if t.has {
		t.segs = append(t.segs, trackSeg{kind: segClose})
		t.cur = t.start
	}
}

// IsPointInPath reports whether the point (x, y), in the canvas's own
// points, is inside the current path by rule, as the web's
// isPointInPath. After Draw returns, a kept drawing answers from all it
// recorded, so press handlers can hit-test its shapes. Bound arguments
// count as recorded.
func (d *Drawing) IsPointInPath(x, y float32, rule FillRule) bool {
	return insideSegs(d.tracked().segs, cpoint{float64(x), float64(y)}, rule)
}

// IsPointInStroke reports whether the point is on the current path's
// stroke with the line width, caps and transform in effect; joins count
// as round and dashes as solid.
func (d *Drawing) IsPointInStroke(x, y float32) bool {
	t := d.tracked()
	return onStrokeSegs(t.segs, cpoint{float64(x), float64(y)}, t.st)
}

// PathContains reports whether the point is inside p under the current
// transform, by rule.
func (d *Drawing) PathContains(p *Path, x, y float32, rule FillRule) bool {
	if p == nil {
		return false
	}
	m := d.tracked().st.m
	var segBuf [32]trackSeg
	t := drawTrack{segs: segBuf[:0]}
	for i := range p.ops {
		t.add(&p.ops[i], m)
	}
	return insideSegs(t.segs, cpoint{float64(x), float64(y)}, rule)
}

// StrokeContains reports whether the point is on p's stroke under the
// current transform and line style.
func (d *Drawing) StrokeContains(p *Path, x, y float32) bool {
	if p == nil {
		return false
	}
	st := d.tracked().st
	var segBuf [32]trackSeg
	t := drawTrack{segs: segBuf[:0]}
	for i := range p.ops {
		t.add(&p.ops[i], st.m)
	}
	return onStrokeSegs(t.segs, cpoint{float64(x), float64(y)}, st)
}

// pathSegs returns p's segments in the canvas's points under the current
// transform.
func (d *Drawing) pathSegs(p *Path) []trackSeg {
	if p == nil {
		return nil
	}
	m := d.tracked().st.m
	t := &drawTrack{}
	for i := range p.ops {
		t.add(&p.ops[i], m)
	}
	return t.segs
}

func cubicSubdivSteps(p0, p1, p2, p3 cpoint) int {
	l := hypotFast(p1.x-p0.x, p1.y-p0.y) + hypotFast(p2.x-p1.x, p2.y-p1.y) + hypotFast(p3.x-p2.x, p3.y-p2.y)
	return min(max(int(math.Ceil(l/2)), 2), 64)
}

func windingEdge(a, b, p cpoint) int {
	if a.y <= p.y {
		if b.y > p.y && cross(a, b, p) > 0 {
			return 1
		}
	} else if b.y <= p.y && cross(a, b, p) < 0 {
		return -1
	}
	return 0
}

// insideSegs tests p against every subpath in segs closed, by rule,
// streaming segments directly without allocating intermediate polylines.
func insideSegs(segs []trackSeg, p cpoint, rule FillRule) bool {
	winding := 0
	var start, last cpoint
	has := false
	for i := range segs {
		s := &segs[i]
		switch s.kind {
		case segMoveTo:
			if has {
				winding += windingEdge(last, start, p)
			}
			start, last, has = s.p[0], s.p[0], true
		case segLineTo:
			if has {
				end := s.p[0]
				winding += windingEdge(last, end, p)
				last = end
			}
		case segCubicTo:
			if !has {
				continue
			}
			p0, p1, p2, p3 := last, s.p[0], s.p[1], s.p[2]
			n := cubicSubdivSteps(p0, p1, p2, p3)
			invN := 1.0 / float64(n)
			prev := p0
			for k := 1; k <= n; k++ {
				u := float64(k) * invN
				v := 1 - u
				a, b, c, e := v*v*v, 3*v*v*u, 3*v*u*u, u*u*u
				cur := cpoint{a*p0.x + b*p1.x + c*p2.x + e*p3.x, a*p0.y + b*p1.y + c*p2.y + e*p3.y}
				winding += windingEdge(prev, cur, p)
				prev = cur
			}
			last = p3
		case segClose:
			if has {
				winding += windingEdge(last, start, p)
				last = start
			}
		}
	}
	if has {
		winding += windingEdge(last, start, p)
	}
	if rule == EvenOdd {
		return winding%2 != 0
	}
	return winding != 0
}

func cross(a, b, p cpoint) float64 { return (b.x-a.x)*(p.y-a.y) - (p.x-a.x)*(b.y-a.y) }

func hitStrokeEdge(a, b, p cpoint, hw2 float64, capStyle LineCap, isFirst, isLast bool) bool {
	dx, dy := b.x-a.x, b.y-a.y
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return false
	}
	u := ((p.x-a.x)*dx + (p.y-a.y)*dy) / l2
	if (isFirst && u < 0) || (isLast && u > 1) {
		switch capStyle {
		case CapButt:
			return false
		case CapSquare:
			du := u - min(max(u, 0), 1)
			cr := dx*(p.y-a.y) - dy*(p.x-a.x)
			return du*du*l2 <= hw2 && cr*cr <= hw2*l2
		}
	}
	u = min(max(u, 0), 1)
	qx := p.x - (a.x + u*dx)
	qy := p.y - (a.y + u*dy)
	return qx*qx+qy*qy <= hw2
}

// onStrokeSegs tests p against the stroke of segs in the user space of st:
// within half the line width of a segment, with st's caps at the ends of
// open subpaths and round joins, without allocating intermediate polylines.
func onStrokeSegs(segs []trackSeg, p cpoint, st trackState) bool {
	inv, ok := st.m.invert()
	if !ok || st.width <= 0 {
		return false
	}
	p = inv.apply(p)
	hw := st.width / 2
	hw2 := hw * hw

	var start, startInv cpoint
	hasSub := false
	i := 0
	for i < len(segs) {
		if segs[i].kind == segMoveTo {
			start = segs[i].p[0]
			startInv = inv.apply(start)
			hasSub = true
			i++
		} else if !hasSub {
			i++
			continue
		}
		// Scan to the end of this subpath (next MoveTo, Close, or end).
		s0 := i
		lastDraw := -1
		for i < len(segs) && segs[i].kind != segMoveTo && segs[i].kind != segClose {
			if segs[i].kind == segLineTo || segs[i].kind == segCubicTo {
				lastDraw = i
			}
			i++
		}
		closed := i < len(segs) && segs[i].kind == segClose
		if closed {
			i++
		}
		if lastDraw < 0 {
			continue
		}
		last := start
		lastInv := startInv
		firstEdge := !closed
		for j := s0; j <= lastDraw; j++ {
			s := &segs[j]
			isLastSeg := !closed && j == lastDraw
			switch s.kind {
			case segLineTo:
				end := s.p[0]
				endInv := inv.apply(end)
				if hitStrokeEdge(lastInv, endInv, p, hw2, st.cap, firstEdge, isLastSeg) {
					return true
				}
				firstEdge = false
				last, lastInv = end, endInv
			case segCubicTo:
				p0, p1, p2, p3 := last, s.p[0], s.p[1], s.p[2]
				n := cubicSubdivSteps(p0, p1, p2, p3)
				invN := 1.0 / float64(n)
				prevInv := lastInv
				for k := 1; k <= n; k++ {
					u := float64(k) * invN
					v := 1 - u
					a, b, c, e := v*v*v, 3*v*v*u, 3*v*u*u, u*u*u
					cur := cpoint{a*p0.x + b*p1.x + c*p2.x + e*p3.x, a*p0.y + b*p1.y + c*p2.y + e*p3.y}
					curInv := inv.apply(cur)
					if hitStrokeEdge(prevInv, curInv, p, hw2, st.cap, firstEdge, isLastSeg && k == n) {
						return true
					}
					firstEdge = false
					prevInv = curInv
				}
				last, lastInv = p3, prevInv
			}
		}
		if closed {
			if hitStrokeEdge(lastInv, startInv, p, hw2, st.cap, false, false) {
				return true
			}
		}
	}
	return false
}
