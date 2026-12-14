package driver

import "fmt"

// rect adds a rect element's shape.
func (p *svgParser) rect(a map[string]string) error {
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
		p.lop(DrawOp{Kind: DrawRoundRect, X: x, Y: y, W: w, H: h, R: rx})
	default:
		p.local = roundRectPath(p.local, x, y, w, h, rx, ry)
	}
	return nil
}

// roundRectPath appends a rectangle with elliptical corners of radii rx
// and ry, as an elliptical arc each, to ops.
func roundRectPath(ops []DrawOp, x, y, w, h, rx, ry float32) []DrawOp {
	ops = append(ops, DrawOp{Kind: DrawMoveTo, X: x + rx, Y: y},
		DrawOp{Kind: DrawLineTo, X: x + w - rx, Y: y})
	ops = appendCorner(ops, x+w-rx, y+ry, rx, ry, -90, 0)
	ops = append(ops, DrawOp{Kind: DrawLineTo, X: x + w, Y: y + h - ry})
	ops = appendCorner(ops, x+w-rx, y+h-ry, rx, ry, 0, 90)
	ops = append(ops, DrawOp{Kind: DrawLineTo, X: x + rx, Y: y + h})
	ops = appendCorner(ops, x+rx, y+h-ry, rx, ry, 90, 180)
	ops = append(ops, DrawOp{Kind: DrawLineTo, X: x, Y: y + ry})
	ops = appendCorner(ops, x+rx, y+ry, rx, ry, 180, 270)
	return append(ops, DrawOp{Kind: DrawClosePath})
}

func (p *svgParser) circle(a map[string]string) error {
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
		p.lop(DrawOp{Kind: DrawEllipse, X: cx, Y: cy, R: r, RY: r})
	}
	return nil
}

func (p *svgParser) ellipse(a map[string]string) error {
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
		p.lop(DrawOp{Kind: DrawEllipse, X: cx, Y: cy, R: rx, RY: ry})
	}
	return nil
}

func (p *svgParser) line(a map[string]string) error {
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

func (p *svgParser) polygon(a map[string]string, closed bool) error {
	values, err := svgNumbers(a["points"], -1)
	if err != nil {
		return fmt.Errorf("svg: points: %w", err)
	}
	if len(values) < 4 || len(values)%2 != 0 {
		return nil
	}
	p.begin()
	p.lop(DrawOp{Kind: DrawMoveTo, X: values[0], Y: values[1]})
	for i := 2; i < len(values); i += 2 {
		p.lop(DrawOp{Kind: DrawLineTo, X: values[i], Y: values[i+1]})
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
