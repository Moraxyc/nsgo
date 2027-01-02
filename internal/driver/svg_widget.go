//go:build !(js && wasm) || nsgominiprogram || nsgoharmony

package driver

import (
	"encoding/binary"
	"fmt"
	"math"
)

// WidgetDrawingVersion is the first byte of EncodeWidgetSVG's drawings. An app's widgets outlive its updates, whose runtime may read a drawing an earlier version wrote, so it changes with the encoding of any op, and the runtime draws no other (WidgetSymbol.java).
const WidgetDrawingVersion = 1

// maxWidgetDrawing bounds a drawing, which the runtime reads whole; an icon takes a few hundred bytes.
const maxWidgetDrawing = 1 << 20

// EncodeWidgetSVG encodes s for an Android widget, whose runtime draws it while no Go runs: the version, the size as two floats, then the operations as CanvasNode plays them, a zero color standing for currentColor, which the widget resolves with its appearance. It leaves out text, as no text engine lays it out there, and returns nil for a document without a size.
func EncodeWidgetSVG(s *SVG) ([]byte, error) {
	w, h := s.Size()
	if w <= 0 || h <= 0 {
		return nil, nil
	}
	shapes := s.svgVector
	shapes.texts = nil
	d := NewDrawing(nil)
	// Drawn in two colors, the operations that differ are currentColor's.
	shapes.drawAt(d, 0, 0, float32(w), float32(h), RGB(0x000000))
	other := NewDrawing(nil)
	shapes.drawAt(other, 0, 0, float32(w), float32(h), RGB(0xffffff))
	for i := range d.Ops {
		if d.Ops[i].Color != other.Ops[i].Color {
			d.Ops[i].Color = 0
		}
	}
	b := []byte{WidgetDrawingVersion}
	floats := func(fs ...float32) {
		for _, f := range fs {
			b = binary.BigEndian.AppendUint32(b, math.Float32bits(f))
		}
	}
	u32 := func(v uint32) { b = binary.BigEndian.AppendUint32(b, v) }
	flag := func(v bool) {
		if v {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
	}
	floats(float32(w), float32(h))
	for i := range d.Ops {
		op := &d.Ops[i]
		b = append(b, byte(op.Kind))
		switch op.Kind {
		case DrawSave, DrawRestore, DrawBeginPath, DrawClosePath, DrawStroke:
		case DrawTranslate, DrawScale, DrawMoveTo, DrawLineTo:
			floats(op.X, op.Y)
		case DrawRotate, DrawAlpha:
			floats(op.A())
		case DrawQuadTo:
			floats(op.X1, op.Y1, op.X, op.Y)
		case DrawCubicTo, DrawTransform:
			floats(op.X1, op.Y1, op.X2, op.Y2, op.X, op.Y)
		case DrawArc:
			floats(op.X, op.Y, op.R(), op.A0(), op.A1())
			flag(op.CCW())
		case DrawRect:
			floats(op.X, op.Y, op.W, op.H)
		case DrawRoundRect:
			floats(op.X, op.Y, op.W, op.H, op.R())
		case DrawEllipse:
			floats(op.X, op.Y, op.R(), op.RY())
		case DrawFill, DrawClip:
			flag(op.EvenOdd())
		case DrawFillColor, DrawStrokeColor:
			u32(uint32(op.Color))
		case DrawFillGradient, DrawStrokeGradient:
			g := d.OpGradient(op)
			if g == nil {
				g = &CanvasGradient{}
			}
			switch {
			case g.Conic:
				b = append(b, 2)
			case g.Radial:
				b = append(b, 1)
			default:
				b = append(b, 0)
			}
			floats(g.X1, g.Y1, g.R1, g.X2, g.Y2, g.R2, g.Angle)
			floats(g.Transform[:]...)
			b = append(b, byte(g.Spread))
			u32(uint32(len(g.Stops)))
			for _, st := range g.Stops {
				floats(st.Offset)
				u32(uint32(st.Color))
			}
		case DrawLineWidth, DrawLineDashOffset, DrawMiterLimit:
			floats(op.W)
		case DrawLineCap:
			b = append(b, byte(op.Cap()))
		case DrawLineJoin:
			b = append(b, byte(op.Join()))
		case DrawLineDash:
			var dash LineDash
			if ld := d.OpDash(op); ld != nil {
				dash = *ld
			}
			u32(uint32(len(dash)))
			floats(dash...)
		default:
			return nil, fmt.Errorf("svg: a widget cannot draw operation %d", op.Kind)
		}
		if len(b) > maxWidgetDrawing {
			return nil, fmt.Errorf("svg: too large for a widget, over %d bytes; use an image", maxWidgetDrawing)
		}
	}
	return b, nil
}
