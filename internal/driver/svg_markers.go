package driver

import (
	"math"
	"strconv"
	"strings"
)

// svgVertex is a vertex of a marked path, with the directions of the segments that enter and leave it, which auto orientation reads. A direction is zero where no segment enters or leaves.
type svgVertex struct {
	x, y       float32
	inX, inY   float32
	outX, outY float32
}

// markable reports whether markers draw on elements named name: as in SVG 2, only paths, lines, polylines and polygons take them.
func markable(name string) bool {
	switch name {
	case "path", "line", "polyline", "polygon":
		return true
	}
	return false
}

// markers draws the markers style names on the shape in p.local: marker-start on the path's first vertex, marker-end on its last and marker-mid on every other one, inner subpaths' ends included.
func (p *svgParser) markers(el *svgNode, style svgStyle) error {
	if !markable(el.name) {
		return nil
	}
	start, mid, end := p.marker(style.markerStart), p.marker(style.markerMid), p.marker(style.markerEnd)
	if start == nil && mid == nil && end == nil {
		return nil
	}
	// p.local is the shape until the first marker draws, so its vertices and the paints its markers' context paints name are read first.
	vertices := svgVertices(p.local, p.joins)
	fill, stroke := p.context(style, style.fill), p.context(style, style.stroke)
	for i, v := range vertices {
		if i == 0 && start != nil {
			if err := p.paintMarker(start, v, true, style, fill, stroke); err != nil {
				return err
			}
		}
		if i > 0 && i < len(vertices)-1 && mid != nil {
			if err := p.paintMarker(mid, v, false, style, fill, stroke); err != nil {
				return err
			}
		}
		if i == len(vertices)-1 && end != nil {
			if err := p.paintMarker(end, v, false, style, fill, stroke); err != nil {
				return err
			}
		}
	}
	return nil
}

// marker returns the marker element id names, or nil.
func (p *svgParser) marker(id string) *svgNode {
	if m := p.ids[id]; m != nil && m.name == "marker" {
		return m
	}
	return nil
}

// svgMarkerRef reads a marker property: the id url(#id) names, or none. It reports false for a value it does not read, so the inherited marker stays.
func svgMarkerRef(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "none" {
		return "", true
	}
	id, _ := svgURL(v)
	return id, strings.HasPrefix(v, "url(")
}

// svgVertices lists the vertices of a path's operations: every segment's ends, closing segments' included. joins are the indices of the curves that continue an arc, whose starts are not vertices.
func svgVertices(ops []DrawOp, joins []int) []svgVertex {
	var out []svgVertex
	var x, y float32
	sub := -1 // the current subpath's first vertex
	for i, op := range ops {
		joined := len(joins) > 0 && joins[0] == i
		if joined {
			joins = joins[1:]
		}
		var outX, outY, inX, inY float32
		switch op.Kind {
		case DrawMoveTo:
			out = append(out, svgVertex{x: op.X, y: op.Y})
			x, y, sub = op.X, op.Y, len(out)-1
			continue
		case DrawLineTo:
			outX, outY = op.X-x, op.Y-y
			inX, inY = outX, outY
		case DrawQuadTo:
			outX, outY = svgDirection(op.X1-x, op.Y1-y, op.X-x, op.Y-y)
			inX, inY = svgDirection(op.X-op.X1, op.Y-op.Y1, op.X-x, op.Y-y)
		case DrawCubicTo:
			outX, outY = svgDirection(op.X1-x, op.Y1-y, op.X2-x, op.Y2-y)
			outX, outY = svgDirection(outX, outY, op.X-x, op.Y-y)
			inX, inY = svgDirection(op.X-op.X2, op.Y-op.Y2, op.X-op.X1, op.Y-op.Y1)
			inX, inY = svgDirection(inX, inY, op.X-x, op.Y-y)
		case DrawClosePath:
			if sub < 0 {
				continue
			}
			// The closing segment ends where the subpath started, which it enters, and leaves along the subpath's first segment.
			first := out[sub]
			dx, dy := first.x-x, first.y-y
			out[len(out)-1].outX, out[len(out)-1].outY = dx, dy
			out[sub].inX, out[sub].inY = dx, dy
			out = append(out, svgVertex{x: first.x, y: first.y, inX: dx, inY: dy, outX: first.outX, outY: first.outY})
			x, y, sub = first.x, first.y, len(out)-1
			continue
		default:
			continue
		}
		if sub < 0 {
			out = append(out, svgVertex{x: x, y: y})
			sub = len(out) - 1
		}
		last := &out[len(out)-1]
		if joined {
			last.x, last.y, last.inX, last.inY = op.X, op.Y, inX, inY
		} else {
			last.outX, last.outY = outX, outY
			out = append(out, svgVertex{x: op.X, y: op.Y, inX: inX, inY: inY})
		}
		x, y = op.X, op.Y
	}
	return out
}

// svgDirection returns (x, y), or (nx, ny) when (x, y) is zero: a curve's direction at an end is toward its first control point that is elsewhere.
func svgDirection(x, y, nx, ny float32) (float32, float32) {
	if x == 0 && y == 0 {
		return nx, ny
	}
	return x, y
}

// angle is the direction auto orientation turns a marker at v to, in radians: halfway between the directions entering and leaving it, or the one there is.
func (v svgVertex) angle() float64 {
	inX, inY, outX, outY := v.inX, v.inY, v.outX, v.outY
	if inX == 0 && inY == 0 {
		inX, inY = outX, outY
	}
	if outX == 0 && outY == 0 {
		outX, outY = inX, inY
	}
	in := math.Atan2(float64(inY), float64(inX))
	out := math.Atan2(float64(outY), float64(outX))
	if math.Abs(in-out) > math.Pi {
		in += 2 * math.Pi
	}
	return (in + out) / 2
}

// paintMarker draws marker at the vertex v of a shape drawn with parent, whose context-fill and context-stroke paint fill and stroke; start is set for the marker-start marker, which auto-start-reverse turns around.
func (p *svgParser) paintMarker(marker *svgNode, v svgVertex, start bool, parent svgStyle, fill, stroke svgPaint) error {
	if len(marker.children) == 0 || p.using[marker] || len(p.using) >= maxSVGUses {
		return nil
	}
	if p.visits++; p.visits > maxSVGVisits || len(p.ops) > maxSVGOps {
		return errSVGTooComplex
	}
	a := marker.attrs
	width, height := float32(3), float32(3)
	if mw := a.get("markerWidth"); strings.TrimSpace(mw) != "" {
		if n, err := svgLength(mw); err == nil {
			width = n
		}
	}
	if mh := a.get("markerHeight"); strings.TrimSpace(mh) != "" {
		if n, err := svgLength(mh); err == nil {
			height = n
		}
	}
	unit := float32(1)
	if strings.TrimSpace(a.get("markerUnits")) != "userSpaceOnUse" {
		unit = parent.width
	}
	if width <= 0 || height <= 0 || unit <= 0 {
		return nil
	}
	refX, refY := float32(0), float32(0)
	if n, err := svgLength(a.get("refX")); err == nil {
		refX = n
	}
	if n, err := svgLength(a.get("refY")); err == nil {
		refY = n
	}
	var angle float64
	switch orient := strings.TrimSpace(a.get("orient")); orient {
	case "auto":
		angle = v.angle()
	case "auto-start-reverse":
		angle = v.angle()
		if start {
			angle += math.Pi
		}
	default:
		angle = svgAngle(orient)
	}
	sin, cos := math.Sincos(angle)
	m := parent.ctm.mul(svgTranslate(v.x, v.y)).mul(svgMatrix{a: cos, b: sin, c: -sin, d: cos}).mul(svgMatrix{a: float64(unit), d: float64(unit)})
	// The viewBox maps into the marker's width and height, and the content moves so that the reference point, in the viewBox's units, lands on the vertex: a point P draws at scale × (P − ref), and the viewport, where the viewBox's alignment puts it, is the clip.
	sx, sy := float32(1), float32(1)
	clipX, clipY := -refX, -refY
	if vb, ok := a.lookup("viewBox"); ok {
		if nums, err := svgNumbers4(vb); err == nil {
			if nums[2] <= 0 || nums[3] <= 0 {
				return nil
			}
			sx, sy = width/nums[2], height/nums[3]
			var tx, ty float32
			if ax, ay, uniform, slice := svgAspect(a.get("preserveAspectRatio")); uniform {
				s := min(sx, sy)
				if slice {
					s = max(sx, sy)
				}
				sx, sy = s, s
				tx, ty = float32((width-float32(nums[2]*s))*ax), float32((height-float32(nums[3]*s))*ay)
			}
			clipX, clipY = -(tx + float32(sx*(refX-nums[0]))), -(ty + float32(sy*(refY-nums[1])))
		}
	}
	if overflow := strings.TrimSpace(a.get("overflow")); overflow != "visible" && overflow != "auto" {
		p.op(DrawOp{Kind: DrawSave})
		p.op(DrawOp{Kind: DrawBeginPath})
		p.emitOps([]DrawOp{{Kind: DrawRect, X: clipX, Y: clipY, W: width, H: height}}, m)
		p.op(DrawOp{Kind: DrawClip})
		defer p.op(DrawOp{Kind: DrawRestore})
	}
	style, err := p.markerStyle(marker)
	if err != nil {
		return err
	}
	style.ctm = m.mul(svgMatrix{a: float64(sx), d: float64(sy)}).mul(svgTranslate(-refX, -refY))
	style.opacity = parent.opacity
	style.contextFill, style.contextStroke = fill, stroke
	if p.using == nil {
		p.using = map[*svgNode]bool{}
	}
	p.using[marker] = true
	defer delete(p.using, marker)
	for _, child := range marker.children {
		if err := p.element(child, style, false); err != nil {
			return err
		}
	}
	return nil
}

// context resolves paint, a fill or stroke of the shape in p.local drawn with s, to what context-fill or context-stroke paints in the markers on that shape. A gradient is placed as it is on the shape, in the shape's coordinates and bounding box, not the marker content's.
func (p *svgParser) context(s svgStyle, paint svgPaint) svgPaint {
	switch paint.kind {
	case paintContextFill:
		return s.contextFill
	case paintContextStroke:
		return s.contextStroke
	case paintCurrent:
		if s.color.kind == paintFixed {
			return s.color
		}
	case paintURL:
		el := p.ids[paint.ref]
		if el == nil || el.name != "linearGradient" && el.name != "radialGradient" {
			return p.context(s, svgPaint{kind: paint.fall, color: paint.color})
		}
		g, solid, ok := p.gradient(el, s.ctm)
		switch {
		case !ok:
			return svgPaint{}
		case g == nil:
			return fixedPaint(solid)
		}
		return svgPaint{kind: paintURL, gradient: g}
	}
	return paint
}

// markerStyle returns the style a marker's content starts from: what the marker inherits from its ancestors, with its own properties.
func (p *svgParser) markerStyle(marker *svgNode) (svgStyle, error) {
	if s, ok := p.markerStyles[marker]; ok {
		return s, nil
	}
	s := defaultSVGStyle()
	for _, n := range p.ancestors[marker] {
		if err := s.apply(n.attrs); err != nil {
			return s, err
		}
	}
	if err := s.apply(marker.attrs); err != nil {
		return s, err
	}
	if p.markerStyles == nil {
		p.markerStyles = map[*svgNode]svgStyle{}
	}
	p.markerStyles[marker] = s
	return s, nil
}

// svgAngle reads an angle in degrees, or in grad, rad or turn units, as radians; one it cannot read is 0.
func svgAngle(v string) float64 {
	scale := math.Pi / 180
	for _, u := range []struct {
		unit  string
		scale float64
	}{{"deg", math.Pi / 180}, {"grad", math.Pi / 200}, {"rad", 1}, {"turn", 2 * math.Pi}} {
		if strings.HasSuffix(v, u.unit) {
			v, scale = strings.TrimSpace(v[:len(v)-len(u.unit)]), u.scale
			break
		}
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsInf(n, 0) || n != n {
		return 0
	}
	return n * scale
}
