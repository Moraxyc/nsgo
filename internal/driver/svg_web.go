//go:build js && wasm && !nsgominiprogram && !nsgoharmony

package driver

import (
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
)

var nextWebSVGID atomic.Uint64

// SVG is a parsed SVG document rendered natively by the browser on js/wasm
// without linking encoding/xml or the Go SVG path parser.
type SVG struct {
	id         uint64
	doc        webSVGDoc
	fixedBytes []byte
	fixedKey   string

	mu     sync.Mutex
	cache  []svgColorCacheEntry
	vector *svgVector
}

type svgColorCacheEntry struct {
	color Color
	bytes []byte
	key   string
}

// ParseSVG parses an SVG document's root metadata so Size, HasText, Draw and
// Drawing.DrawSVG render it natively through the browser.
func ParseSVG(data []byte) (*SVG, error) {
	doc, err := parseWebSVG(data)
	if err != nil {
		return nil, err
	}
	id := nextWebSVGID.Add(1)
	s := &SVG{id: id, doc: *doc}
	if doc.selfClosing || !doc.hasCurrentColor || doc.hasRootColor {
		s.fixedBytes = prepareWebSVG(doc, 0)
		s.fixedKey = "svg:" + strconv.FormatUint(id, 16)
	}
	return s, nil
}

// Size returns the document's intrinsic size: its width and height, one of
// them and the viewBox's aspect ratio, or its viewBox's size.
func (s *SVG) Size() (w, h Points) {
	if s == nil {
		return 0, 0
	}
	return s.doc.width, s.doc.height
}

// HasText reports whether the document contains any <text> elements.
func (s *SVG) HasText() bool {
	return s != nil && s.doc.hasText
}

// Monochrome reports whether s uses currentColor without a fixed root color.
func (s *SVG) Monochrome() bool {
	return s != nil && s.doc.hasCurrentColor && !s.doc.hasRootColor
}

// Draw records the document into d, fitted in box according to its
// preserveAspectRatio and painted with color as currentColor.
func (s *SVG) Draw(d *Drawing, box Size, color Color) {
	s.drawAt(d, 0, 0, float32(box.Width), float32(box.Height), color)
}

// DrawVector records the document's vector operations into d for pure-Go
// rasterization (core.RasterizeSVG), parsing the SVG XML on demand so web
// builds that render SVGs through the browser never link encoding/xml or the
// Go SVG parser.
func (s *SVG) DrawVector(d *Drawing, box Size, color Color) error {
	if s == nil || d == nil || s.doc.selfClosing || s.doc.box.w <= 0 || s.doc.box.h <= 0 {
		return nil
	}
	s.mu.Lock()
	v := s.vector
	s.mu.Unlock()
	if v == nil {
		parsed, err := parseSVGVector([]byte(s.doc.openTag + s.doc.rest))
		if err != nil {
			return err
		}
		parsed.box = s.doc.box
		parsed.aspectAX = s.doc.aspectAX
		parsed.aspectAY = s.doc.aspectAY
		parsed.aspectUniform = s.doc.aspectUniform
		parsed.aspectSlice = s.doc.aspectSlice
		s.mu.Lock()
		if s.vector == nil {
			s.vector = parsed
		}
		v = s.vector
		s.mu.Unlock()
	}
	v.drawAt(d, 0, 0, float32(box.Width), float32(box.Height), color)
	return nil
}

func (s *SVG) imageSource(color Color) ImageSource {
	if color == 0 {
		color = RGB(0x000000)
	}
	if s.fixedKey != "" {
		return ImageSource{Data: s.fixedBytes, svgKey: s.fixedKey}
	}
	s.mu.Lock()
	for i := range s.cache {
		if s.cache[i].color == color {
			entry := s.cache[i]
			s.mu.Unlock()
			return ImageSource{Data: entry.bytes, svgKey: entry.key}
		}
	}
	s.mu.Unlock()

	data := prepareWebSVG(&s.doc, color)
	key := "svg:" + strconv.FormatUint(s.id, 16) + ":" + strconv.FormatUint(uint64(color), 16)

	s.mu.Lock()
	const maxColorCache = 8
	if len(s.cache) >= maxColorCache {
		copy(s.cache, s.cache[1:])
		s.cache[len(s.cache)-1] = svgColorCacheEntry{color: color, bytes: data, key: key}
	} else {
		s.cache = append(s.cache, svgColorCacheEntry{color: color, bytes: data, key: key})
	}
	s.mu.Unlock()
	return ImageSource{Data: data, svgKey: key}
}

// drawAtHooked matches svg.go's hook entry point on native targets; web builds
// always render SVGs through drawAt without linking the Go SVG parser.
func (s *SVG) drawAtHooked(d *Drawing, x, y, w, h float32, color Color) {
	s.drawAt(d, x, y, w, h, color)
}

// drawAt records the document into d inside the rectangle (x, y, w, h) as a
// browser-rendered SVG image draw.
func (s *SVG) drawAt(d *Drawing, x, y, w, h float32, color Color) {
	if s == nil || d == nil {
		return
	}
	ox, oy, sx, sy, ok := svgFit(s.doc.box, s.doc.aspectAX, s.doc.aspectAY, s.doc.aspectUniform, s.doc.aspectSlice, x, y, w, h)
	if !ok {
		return
	}
	if s.doc.selfClosing {
		return
	}
	dw, dh := s.doc.box.w*sx, s.doc.box.h*sy
	src := s.imageSource(color)
	imgIdx := d.addImage(src)
	extra := 3
	if s.doc.aspectSlice {
		extra += 3
	}
	d.Ops = slices.Grow(d.Ops, extra)
	d.Ops = append(d.Ops, DrawOp{Kind: DrawSave})
	if s.doc.aspectSlice {
		d.Ops = append(d.Ops,
			DrawOp{Kind: DrawBeginPath},
			DrawOp{Kind: DrawRect, X: x, Y: y, W: w, H: h},
			DrawOp{Kind: DrawClip},
		)
	}
	d.Ops = append(d.Ops,
		DrawOp{Kind: DrawImage, ImageIndex: imgIdx, X: ox, Y: oy, W: dw, H: dh},
		DrawOp{Kind: DrawRestore},
	)
}

func (s *SVG) modifiesPath() bool { return s.doc.aspectSlice }
