package driver

import "fmt"

// rect adds a rect element's shape.
func (p *svgParser) rect(a svgAttrList) error {
	x, err := p.length(a, "x")
	if err != nil {
		return err
	}
	y, err := p.length(a, "y")
	if err != nil {
		return err
	}
	w, err := p.length(a, "width")
	if err != nil {
		return err
	}
	h, err := p.length(a, "height")
	if err != nil {
		return err
	}
	if w <= 0 || h <= 0 {
		return nil
	}
	rx, err := p.length(a, "rx")
	if err != nil {
		return err
	}
	ry, err := p.length(a, "ry")
	if err != nil {
		return err
	}
	if rx > 0 && ry == 0 {
		ry = rx
	} else if ry > 0 && rx == 0 {
		rx = ry
	}
	rx, ry = min(rx, w/2), min(ry, h/2)
	p.begin()
	switch {
	case rx <= 0 || ry <= 0:
		p.lop(DrawOp{Kind: DrawRect, X: x, Y: y, W: w, H: h})
	case rx == ry:
		p.lop(DrawOp{Kind: DrawRoundRect, X: x, Y: y, W: w, H: h, X1: rx})
	default:
		p.local = roundRectPath(p.local, x, y, w, h, rx, ry)
	}
	return nil
}

// roundRectPath appends a rectangle with elliptical corners of radii rx
// and ry, as an elliptical arc each, to ops.
func roundRectPath(ops []DrawOp, x, y, w, h, rx, ry float32) []DrawOp {
	kx, ky := quarterArcAlpha*float64(rx), quarterArcAlpha*float64(ry)
	frx, fry := float64(rx), float64(ry)
	x1, y1 := x+w, y+h
	cxR, cxL := float64(x1-rx), float64(x+rx)
	cyT, cyB := float64(y+ry), float64(y1-ry)
	return append(ops,
		DrawOp{Kind: DrawMoveTo, X: x + rx, Y: y},
		DrawOp{Kind: DrawLineTo, X: x1 - rx, Y: y},
		DrawOp{Kind: DrawCubicTo,
			X1: float32(cxR + kx), Y1: float32(cyT - fry),
			X2: float32(cxR + frx), Y2: float32(cyT - ky),
			X: float32(cxR + frx), Y: float32(cyT)},
		DrawOp{Kind: DrawLineTo, X: x1, Y: y1 - ry},
		DrawOp{Kind: DrawCubicTo,
			X1: float32(cxR + frx), Y1: float32(cyB + ky),
			X2: float32(cxR + kx), Y2: float32(cyB + fry),
			X: float32(cxR), Y: float32(cyB + fry)},
		DrawOp{Kind: DrawLineTo, X: x + rx, Y: y1},
		DrawOp{Kind: DrawCubicTo,
			X1: float32(cxL - kx), Y1: float32(cyB + fry),
			X2: float32(cxL - frx), Y2: float32(cyB + ky),
			X: float32(cxL - frx), Y: float32(cyB)},
		DrawOp{Kind: DrawLineTo, X: x, Y: y + ry},
		DrawOp{Kind: DrawCubicTo,
			X1: float32(cxL - frx), Y1: float32(cyT - ky),
			X2: float32(cxL - kx), Y2: float32(cyT - fry),
			X: float32(cxL), Y: float32(cyT - fry)},
		DrawOp{Kind: DrawClosePath},
	)
}

func (p *svgParser) circle(a svgAttrList) error {
	cx, err := p.length(a, "cx")
	if err != nil {
		return err
	}
	cy, err := p.length(a, "cy")
	if err != nil {
		return err
	}
	r, err := p.length(a, "r")
	if err != nil {
		return err
	}
	if r > 0 {
		p.begin()
		p.lop(DrawOp{Kind: DrawEllipse, X: cx, Y: cy, X1: r, Y1: r})
	}
	return nil
}

func (p *svgParser) ellipse(a svgAttrList) error {
	cx, err := p.length(a, "cx")
	if err != nil {
		return err
	}
	cy, err := p.length(a, "cy")
	if err != nil {
		return err
	}
	rx, err := p.length(a, "rx")
	if err != nil {
		return err
	}
	ry, err := p.length(a, "ry")
	if err != nil {
		return err
	}
	if rx > 0 && ry > 0 {
		p.begin()
		p.lop(DrawOp{Kind: DrawEllipse, X: cx, Y: cy, X1: rx, Y1: ry})
	}
	return nil
}

func (p *svgParser) line(a svgAttrList) error {
	x1, err := p.length(a, "x1")
	if err != nil {
		return err
	}
	y1, err := p.length(a, "y1")
	if err != nil {
		return err
	}
	x2, err := p.length(a, "x2")
	if err != nil {
		return err
	}
	y2, err := p.length(a, "y2")
	if err != nil {
		return err
	}
	p.begin()
	p.lop(DrawOp{Kind: DrawMoveTo, X: x1, Y: y1})
	p.lop(DrawOp{Kind: DrawLineTo, X: x2, Y: y2})
	return nil
}

func (p *svgParser) polygon(a svgAttrList, closed bool) error {
	pts := a.get("points")
	if pts == "" {
		return nil
	}
	sc := svgScanner{s: pts}
	before := len(p.local)
	p.begin()
	pairs := 0
	for {
		sc.skip()
		if sc.eof() {
			break
		}
		x, ok := sc.number()
		if !ok {
			p.local = p.local[:before]
			return fmt.Errorf("svg: points: want -1 numbers in %q", pts)
		}
		sc.skip()
		if sc.eof() {
			// Odd number of coordinates: match prior behavior (ignore shape).
			p.local = p.local[:before]
			return nil
		}
		y, ok := sc.number()
		if !ok {
			p.local = p.local[:before]
			return fmt.Errorf("svg: points: want -1 numbers in %q", pts)
		}
		if pairs == 0 {
			p.lop(DrawOp{Kind: DrawMoveTo, X: x, Y: y})
		} else {
			p.lop(DrawOp{Kind: DrawLineTo, X: x, Y: y})
		}
		pairs++
	}
	if pairs < 2 {
		p.local = p.local[:before]
		return nil
	}
	if closed {
		p.lop(DrawOp{Kind: DrawClosePath})
	}
	return nil
}

// path reads path data and adds its shape, with the arcs' inner joins in p.joins.
func (p *svgParser) path(d string) error {
	p.begin()
	ops, err := appendPathData(p.local, d, &p.joins)
	p.local = ops
	return err
}
