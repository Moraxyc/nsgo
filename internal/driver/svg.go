//go:build !(js && wasm) || nsgominiprogram || nsgoharmony

package driver

import "sync/atomic"

// SVG is a parsed SVG document: vector shapes and text that stay sharp at any
// size. An Icon or SVGView draws one as a view, Drawing.DrawSVG and
// Drawing.DrawSVGIn draw one on a canvas, and the image decoders rasterize SVG
// files with it.
//
// ParseSVG reads static drawings, icons, logos and illustrations: path, rect,
// circle, ellipse, line, polyline, polygon, text and tspan inside svg, g, a,
// switch and use elements, with fills, strokes, stroke widths, caps, joins and
// dashes, fill and clip rules, opacities, transforms, linear and radial
// gradients, clip paths, markers and preserveAspectRatio. A color may be none,
// currentColor, a hex color, rgb(), rgba(), hsl(), hsla() or a CSS color name.
// Groups pass these to their children, and presentation attributes, the style
// attribute and simple style sheets (type, class and id selectors) set them.
// Text elements emit native DrawFillText and DrawStrokeText operations, laid
// out and drawn by the platform's own text engine.
//
// Images, patterns, masks, filters and animations are not read: an SVG is a
// drawing, not a page. ParseSVG reads only the document, never a file or URL
// it names.
type SVG struct {
	svgVector
}

var (
	svgDrawHook atomic.Pointer[func(*SVG, *Drawing, float32, float32, float32, float32, Color)]
	svgDrawImpl = (*SVG).drawAt
)

// ParseSVG parses an SVG document.
func ParseSVG(data []byte) (*SVG, error) {
	svgDrawHook.CompareAndSwap(nil, &svgDrawImpl)
	v, err := parseSVGVector(data)
	if err != nil {
		return nil, err
	}
	return &SVG{svgVector: *v}, nil
}

// Size returns the document's intrinsic size: its width and height, one of
// them and the viewBox's aspect ratio, or its viewBox's size.
func (s *SVG) Size() (w, h Points) {
	if s == nil {
		return 0, 0
	}
	return s.width, s.height
}

// HasText reports whether the document contains any <text> elements.
func (s *SVG) HasText() bool {
	return s != nil && len(s.texts) > 0
}

// Draw records the document's shapes and text into d, fitted in box according
// to its preserveAspectRatio (centered uniformly by default) and painted in
// color: every currentColor becomes color, and a zero color is black.
func (s *SVG) Draw(d *Drawing, box Size, color Color) {
	if fn := svgDrawHook.Load(); fn != nil {
		(*fn)(s, d, 0, 0, float32(box.Width), float32(box.Height), color)
	}
}

// DrawVector records the document's vector operations into d for pure-Go
// rasterization, fitted in box according to its preserveAspectRatio and
// painted with color as currentColor (black when zero).
func (s *SVG) DrawVector(d *Drawing, box Size, color Color) error {
	if s == nil || d == nil {
		return nil
	}
	s.svgVector.drawAt(d, 0, 0, float32(box.Width), float32(box.Height), color)
	return nil
}

func (s *SVG) drawAtHooked(d *Drawing, x, y, w, h float32, color Color) {
	if fn := svgDrawHook.Load(); fn != nil {
		(*fn)(s, d, x, y, w, h, color)
	}
}

func (s *SVG) drawAt(d *Drawing, x, y, w, h float32, color Color) {
	if s == nil || d == nil {
		return
	}
	s.svgVector.drawAt(d, x, y, w, h, color)
}

func (s *SVG) modifiesPath() bool { return len(s.ops) > 0 || s.aspectSlice }

// Monochrome reports whether every painted operation in s uses currentColor (Color 0) with no gradients, as icon packs such as lucide do.
func (s *SVG) Monochrome() bool {
	if s == nil {
		return false
	}
	hasPaint := false
	for _, op := range s.ops {
		switch op.Kind {
		case DrawFillColor, DrawStrokeColor:
			hasPaint = true
			if op.Color != 0 {
				return false
			}
		case DrawFillGradient, DrawStrokeGradient:
			return false
		}
	}
	return hasPaint
}
