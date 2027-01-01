package driver

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// svgVector is the parsed vector representation of an SVG document shared by
// native SVG rendering and pure-Go rasterization (including on js/wasm when
// core.RasterizeSVG is called).
type svgVector struct {
	// box is the viewBox, or the document's width and height when it has
	// none. It is the user space the operations are in.
	box svgBox
	// width and height are the document's intrinsic size.
	width, height Points
	// preserveAspectRatio alignment and meet/slice flags.
	aspectAX, aspectAY         float32
	aspectUniform, aspectSlice bool
	// ops draw the document in its viewBox; a Color of 0 is currentColor.
	ops       []DrawOp
	gradients []*CanvasGradient
	dashes    []*LineDash
	// texts hold parsed <text> elements in painter's order, interleaved
	// with ops at each entry's at index when drawn into a Drawing.
	texts []svgTextOp
}

// Bounds on what one document may take to parse, since SVG files come from the network: nesting deeper than maxSVGDepth fails, and so does a document whose use elements and markers draw more than maxSVGVisits elements or that records more than maxSVGOps operations.
const (
	maxSVGDepth = 256
	maxSVGUses  = 16
	// A quarter of a million elements is far past what a drawing draws, and refusing a document of nested uses or markers that asks for more takes a fifth of the time a million did.
	maxSVGVisits = 1 << 18
	maxSVGOps    = 1 << 21
)

var errSVGTooComplex = errors.New("svg: too complex to draw")

func parseSVGVector(data []byte) (*svgVector, error) {
	return readSVGVector(data, nil)
}

// Only asset generators need to reject unsupported features. Keep their
// validation out of binaries that just display SVGs.
func readSVGVector(data []byte, check func(*svgParser, *svgNode) error) (*svgVector, error) {
	root, hasIDs, hasMarkers, err := parseSVGTree(data, check != nil)
	if err != nil {
		return nil, err
	}
	v := &svgVector{}
	p := &svgParser{
		ops:   make([]DrawOp, 0, 16),
		local: make([]DrawOp, 0, 16),
	}
	if hasIDs || hasMarkers {
		if hasIDs {
			p.ids = make(map[string]*svgNode, 8)
		}
		p.index(root, nil)
	}
	if check != nil {
		if err := check(p, root); err != nil {
			return nil, err
		}
	}
	if err := p.root(root, v); err != nil {
		return nil, err
	}
	return v, nil
}

// drawAt records the document into d inside the rectangle (x, y, w, h).
func (s *svgVector) drawAt(d *Drawing, x, y, w, h float32, color Color) {
	if s == nil || d == nil {
		return
	}
	if color == 0 {
		color = RGB(0x000000)
	}
	ox, oy, sx, sy, ok := svgFit(s.box, s.aspectAX, s.aspectAY, s.aspectUniform, s.aspectSlice, x, y, w, h)
	if !ok {
		return
	}
	extra := 5
	if s.aspectSlice {
		extra += 3
	}
	d.Ops = slices.Grow(d.Ops, len(s.ops)+extra)
	d.Ops = append(d.Ops, DrawOp{Kind: DrawSave})
	if s.aspectSlice {
		d.Ops = append(d.Ops,
			DrawOp{Kind: DrawBeginPath},
			DrawOp{Kind: DrawRect, X: x, Y: y, W: w, H: h},
			DrawOp{Kind: DrawClip},
		)
	}
	d.Ops = append(d.Ops,
		DrawOp{Kind: DrawTranslate, X: ox, Y: oy},
		DrawOp{Kind: DrawScale, X: sx, Y: sy},
		DrawOp{Kind: DrawTranslate, X: -s.box.x, Y: -s.box.y},
	)
	if len(s.texts) == 0 && len(s.gradients) == 0 && len(s.dashes) == 0 {
		for _, op := range s.ops {
			if (op.Kind == DrawFillColor || op.Kind == DrawStrokeColor) && op.Color == 0 {
				op.Color = color
			}
			d.Ops = append(d.Ops, op)
		}
		d.Ops = append(d.Ops, DrawOp{Kind: DrawRestore})
		return
	}
	ti := 0
	for i, op := range s.ops {
		for ti < len(s.texts) && s.texts[ti].at == i {
			s.drawTextOp(d, &s.texts[ti], color)
			ti++
		}
		switch op.Kind {
		case DrawFillColor, DrawStrokeColor:
			if op.Color == 0 {
				op.Color = color
			}
		case DrawFillGradient, DrawStrokeGradient:
			if op.data > 0 && int(op.data) <= len(s.gradients) {
				op.data = d.addGradient(s.gradients[op.data-1])
			}
		case DrawLineDash:
			if op.data > 0 && int(op.data) <= len(s.dashes) {
				op.data = d.addDash(s.dashes[op.data-1])
			}
		}
		d.Ops = append(d.Ops, op)
	}
	for ; ti < len(s.texts); ti++ {
		s.drawTextOp(d, &s.texts[ti], color)
	}
	d.Ops = append(d.Ops, DrawOp{Kind: DrawRestore})
}

type svgAttr struct {
	name, value string
}

// svgAttrList stores an element's attributes in a flat slice, avoiding
// per-element hash map allocations during SVG parsing.
type svgAttrList []svgAttr

func (a svgAttrList) get(name string) string {
	for i := range a {
		if a[i].name == name {
			return a[i].value
		}
	}
	return ""
}

func (a svgAttrList) lookup(name string) (string, bool) {
	for i := range a {
		if a[i].name == name {
			return a[i].value, true
		}
	}
	return "", false
}

func (a *svgAttrList) set(name, value string) {
	s := *a
	for i := range s {
		if s[i].name == name {
			s[i].value = value
			return
		}
	}
	*a = append(s, svgAttr{name: name, value: value})
}

// svgNode is an element or character-data node of the document.
type svgNode struct {
	// name is the element's local name, empty for elements outside the
	// SVG namespace, which are never drawn.
	name     string
	isText   bool
	attrs    svgAttrList
	children []*svgNode
	text     string // a style element's sheet or a text node's characters
}

// parseSVGTree reads the document's elements, with each element's style
// sheet rules and style attribute folded into its attributes.
func parseSVGTree(data []byte, strict bool) (root *svgNode, hasIDs, hasMarkers bool, err error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	if !strict {
		// Exporters declare entities (Illustrator's xmlns="&ns_svg;") and
		// encodings Go does not read. Entities stay as written, never expanded,
		// and documents in other encodings read as their ASCII.
		dec.Strict = false
		dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	}
	var stackBuf [16]*svgNode
	stack := stackBuf[:0]
	var sheets []string
	attrArena := make([]svgAttr, 0, 32)
	hasInlineStyle := false
	for strict || root == nil || len(stack) > 0 {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			if root == nil {
				return nil, false, false, errors.New("svg: no svg element")
			}
			if len(stack) == 0 {
				break
			}
		}
		if err != nil {
			return nil, false, false, fmt.Errorf("svg: %w", err)
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			if root != nil && len(stack) == 0 {
				return nil, false, false, errors.New("svg: multiple root elements")
			}
			var attrs svgAttrList
			var idFound, styleFound bool
			attrs, attrArena, idFound, styleFound = appendSVGAttrs(attrArena, tok.Attr)
			if idFound {
				hasIDs = true
			}
			if styleFound {
				hasInlineStyle = true
			}
			n := &svgNode{name: tok.Name.Local, attrs: attrs}
			if space := tok.Name.Space; space != "" && space != "http://www.w3.org/2000/svg" && !strings.HasPrefix(space, "&") {
				n.name = ""
			}
			if n.name == "marker" {
				hasMarkers = true
			}
			if root == nil {
				if tok.Name.Local != "svg" {
					return nil, false, false, fmt.Errorf("svg: root element is %q, not svg", tok.Name.Local)
				}
				root = n
			} else {
				if len(stack) >= maxSVGDepth {
					return nil, false, false, errors.New("svg: elements nested too deeply")
				}
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			n := stack[len(stack)-1]
			if n.name == "style" {
				sheets = append(sheets, n.text)
			}
			stack = stack[:len(stack)-1]
		case xml.ProcInst:
			if strict && tok.Target == "xml-stylesheet" {
				return nil, false, false, errors.New("svg: unsupported external stylesheet")
			}
		case xml.CharData:
			if strict && len(stack) == 0 && len(bytes.TrimSpace(bytes.TrimPrefix(tok, []byte("\xef\xbb\xbf")))) != 0 {
				return nil, false, false, errors.New("svg: text outside the root element")
			}
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				switch top.name {
				case "style":
					top.text += string(tok)
				case "text", "tspan":
					if len(tok) > 0 {
						top.children = append(top.children, &svgNode{isText: true, text: string(tok)})
					}
				}
			}
		}
	}
	var rules []cssRule
	if len(sheets) > 0 {
		rules, err = parseCSSRules(sheets, strict)
		if err != nil {
			return nil, false, false, err
		}
	}
	if len(rules) > 0 || hasInlineStyle {
		var style func(n *svgNode)
		style = func(n *svgNode) {
			if n.isText {
				return
			}
			if len(rules) > 0 {
				applyCSSRules(n, rules)
			}
			if v, ok := n.attrs.lookup("style"); ok {
				for _, d := range parseCSSDeclarations(v) {
					setCSSDeclaration(&n.attrs, d[0], d[1])
				}
			}
			for _, c := range n.children {
				style(c)
			}
		}
		style(root)
	}
	return root, hasIDs, hasMarkers, nil
}

// appendSVGAttrs reads an element's attributes into arena, keeping their case.
// Of the namespaced ones, xlink:href is read as href and xml:space as xml:space.
func appendSVGAttrs(arena []svgAttr, src []xml.Attr) (attrs svgAttrList, nextArena []svgAttr, hasID, hasStyle bool) {
	if len(src) == 0 {
		return nil, arena, false, false
	}
	start := len(arena)
	for _, attr := range src {
		name := attr.Name.Local
		if attr.Name.Space != "" {
			if name == "href" && attr.Name.Space != "xmlns" {
				if _, ok := svgAttrList(arena[start:]).lookup("href"); !ok {
					arena = append(arena, svgAttr{name: "href", value: attr.Value})
				}
			} else if name == "space" && (attr.Name.Space == "xml" || attr.Name.Space == "http://www.w3.org/XML/1998/namespace") {
				updated := false
				for i := start; i < len(arena); i++ {
					if arena[i].name == "xml:space" {
						arena[i].value = attr.Value
						updated = true
						break
					}
				}
				if !updated {
					arena = append(arena, svgAttr{name: "xml:space", value: attr.Value})
				}
			}
			continue
		}
		if name == "id" {
			hasID = true
		} else if name == "style" {
			hasStyle = true
		}
		// Update in place if an earlier attribute had the same name (rare).
		updated := false
		for i := start; i < len(arena); i++ {
			if arena[i].name == name {
				arena[i].value = attr.Value
				updated = true
				break
			}
		}
		if !updated {
			arena = append(arena, svgAttr{name: name, value: attr.Value})
		}
	}
	end := len(arena)
	if end == start {
		return nil, arena, hasID, hasStyle
	}
	// Cap capacity so later CSS overrides on one node never overwrite a sibling's attributes.
	return svgAttrList(arena[start:end:end]), arena, hasID, hasStyle
}

// svgPaint is a fill or a stroke: none, the current color, a fixed color or
// a reference to a gradient.
type svgPaint struct {
	kind  svgPaintKind
	color Color
	// ref is a paintURL's element id; fall and color are what paints
	// when it names no gradient.
	ref  string
	fall svgPaintKind
	// gradient is a context paint's gradient, already placed in the coordinates of the shape the marker is drawn on.
	gradient *CanvasGradient
}

type svgPaintKind uint8

const (
	paintNone svgPaintKind = iota
	paintCurrent
	paintFixed
	paintURL
	// paintContextFill and paintContextStroke paint as the fill and the stroke of the shape a marker is drawn on.
	paintContextFill
	paintContextStroke
)

func fixedPaint(c Color) svgPaint { return svgPaint{kind: paintFixed, color: c} }

// svgStyle is what shapes inherit from the elements around them, with the
// transform and group opacity they are drawn with.
type svgStyle struct {
	fill, stroke svgPaint
	// color is what currentColor stands for: paintCurrent for the color
	// the document is drawn in, or a fixed color the color attribute set.
	color                      svgPaint
	fillOpacity, strokeOpacity float32
	width                      float32
	cap                        LineCap
	join                       LineJoin
	dash                       []float32
	dashOffset                 float32
	evenOdd, clipEvenOdd       bool
	hidden                     bool
	ctm                        svgMatrix
	opacity                    float32
	// contextFill and contextStroke are the paints of the shape the marker being drawn is on, which context-fill and context-stroke name; outside markers they are none.
	contextFill, contextStroke svgPaint
	// markerStart, markerMid and markerEnd are the ids of the markers shapes draw at their vertices.
	markerStart, markerMid, markerEnd string
	// text properties inherited by <text> and <tspan>.
	fontFamily    string
	fontSize      float32
	fontWeight    FontWeight
	fontItalic    bool
	fontVariant   FontVariant
	textAnchor    TextAlign
	textBaseline  TextBaseline
	preserveSpace bool
}

func defaultSVGStyle() svgStyle {
	return svgStyle{
		fill:          fixedPaint(RGB(0x000000)),
		color:         svgPaint{kind: paintCurrent},
		fillOpacity:   1,
		strokeOpacity: 1,
		width:         1,
		ctm:           svgIdentity,
		opacity:       1,
		fontSize:      16,
		fontWeight:    FontWeightNormal,
		textAnchor:    TextAlignStart,
		textBaseline:  BaselineAlphabetic,
	}
}

type svgParser struct {
	ids map[string]*svgNode
	// vw and vh are the viewBox's size, which percentages are of.
	vw, vh    float32
	ops       []DrawOp
	gradients []*CanvasGradient
	dashes    []*LineDash
	texts     []svgTextOp
	// local is the shape being read, in its own coordinates.
	local []DrawOp
	// joins are the indices in local of the curves that continue an arc, whose starts are not vertices for markers.
	joins []int
	// using holds the elements use elements and markers are drawing, which a use or a marker inside them may not draw again.
	using  map[*svgNode]bool
	visits int
	// ancestors holds each marker's ancestors, root first, which its content inherits from; markerStyles caches what that content starts from.
	ancestors    map[*svgNode][]*svgNode
	markerStyles map[*svgNode]svgStyle
	// gradStops caches the stops parsed for one gradient element, so
	// shapes referencing it parse them once; each use still charges
	// len(stops) against visits and clones the slice.
	gradStops map[*svgNode][]GradientStop
}

func (p *svgParser) index(n *svgNode, ancestors []*svgNode) {
	if n.isText {
		return
	}
	if p.ids != nil {
		if id := strings.TrimSpace(n.attrs.get("id")); id != "" {
			if _, ok := p.ids[id]; !ok {
				p.ids[id] = n
			}
		}
	}
	if n.name == "marker" {
		if p.ancestors == nil {
			p.ancestors = map[*svgNode][]*svgNode{}
		}
		p.ancestors[n] = slices.Clone(ancestors)
	}
	ancestors = append(ancestors, n)
	for _, c := range n.children {
		p.index(c, ancestors)
	}
}

// root reads the svg element's size and draws its children into s.
func (p *svgParser) root(el *svgNode, s *svgVector) error {
	attrs := el.attrs
	vb, hasBox := attrs.lookup("viewBox")
	wStr, hasW := attrs.lookup("width")
	hStr, hasH := attrs.lookup("height")
	box, width, height, ax, ay, uniform, slice, err := svgRootMetrics(vb, hasBox, wStr, hasW, hStr, hasH, attrs.get("preserveAspectRatio"))
	if err != nil {
		return err
	}
	s.box, s.width, s.height = box, width, height
	s.aspectAX, s.aspectAY, s.aspectUniform, s.aspectSlice = ax, ay, uniform, slice
	p.vw, p.vh = s.box.w, s.box.h
	style := defaultSVGStyle()
	if err := p.element(el, style, true); err != nil {
		return err
	}
	// A gradient charge can cross the budget on the final element,
	// whose paint then drops instead of failing the parse here.
	if p.visits > maxSVGVisits {
		return errSVGTooComplex
	}
	s.ops = p.ops
	s.gradients = p.gradients
	s.dashes = p.dashes
	s.texts = p.texts
	return nil
}

// drawable reports whether elements named name draw where they are.
func drawable(name string) bool {
	switch name {
	case "svg", "g", "a", "switch", "use",
		"path", "rect", "circle", "ellipse", "line", "polyline", "polygon",
		"text":
		return true
	}
	return false
}

// element draws one element and its children.
func (p *svgParser) element(el *svgNode, style svgStyle, root bool) error {
	if !drawable(el.name) {
		return nil
	}
	if p.visits++; p.visits > maxSVGVisits || len(p.ops) > maxSVGOps {
		return errSVGTooComplex
	}
	a := el.attrs
	if strings.TrimSpace(a.get("display")) == "none" {
		return nil
	}
	if err := style.apply(a); err != nil {
		return err
	}
	if v, ok := a.lookup("transform"); ok {
		if m, ok := parseSVGTransform(v); ok {
			style.ctm = style.ctm.mul(m)
		}
	}
	if v, ok := a.lookup("opacity"); ok {
		style.opacity *= svgOpacity(v)
	}
	if style.opacity <= 0 {
		return nil
	}
	if !root && el.name == "svg" {
		x, err := p.length(a, "x")
		if err != nil {
			return err
		}
		y, err := p.length(a, "y")
		if err != nil {
			return err
		}
		style.ctm = style.ctm.mul(svgTranslate(x, y))
	}
	if v, ok := a.lookup("clip-path"); ok {
		clipped, visible, err := p.clip(v, style)
		if err != nil || !visible {
			return err
		}
		if clipped {
			defer p.op(DrawOp{Kind: DrawRestore})
		}
	}
	switch el.name {
	case "svg", "g", "a":
		for _, c := range el.children {
			if err := p.element(c, style, false); err != nil {
				return err
			}
		}
		return nil
	case "switch":
		// Every test a child could ask for passes: the first child draws.
		for _, c := range el.children {
			if drawable(c.name) {
				return p.element(c, style, false)
			}
		}
		return nil
	case "use":
		return p.use(el, style)
	case "text":
		return p.text(el, style)
	}
	p.local, p.joins = p.local[:0], p.joins[:0]
	if err := p.shape(el); err != nil {
		return err
	}
	if err := p.paint(style); err != nil {
		return err
	}
	return p.markers(el, style)
}

// shape reads a shape element's geometry into p.local.
func (p *svgParser) shape(el *svgNode) error {
	a := el.attrs
	switch el.name {
	case "path":
		if d, ok := a.lookup("d"); ok {
			if err := p.path(d); err != nil {
				return fmt.Errorf("svg: path: %w", err)
			}
		}
	case "rect":
		return p.rect(a)
	case "circle":
		return p.circle(a)
	case "ellipse":
		return p.ellipse(a)
	case "line":
		return p.line(a)
	case "polyline", "polygon":
		return p.polygon(a, el.name == "polygon")
	}
	return nil
}

// use draws the element a use element refers to, moved by its x and y.
func (p *svgParser) use(el *svgNode, style svgStyle) error {
	target := p.ids[svgHref(el.attrs)]
	if target == nil || p.using[target] || len(p.using) >= maxSVGUses {
		return nil
	}
	x, err := p.length(el.attrs, "x")
	if err != nil {
		return err
	}
	y, err := p.length(el.attrs, "y")
	if err != nil {
		return err
	}
	style.ctm = style.ctm.mul(svgTranslate(x, y))
	if p.using == nil {
		p.using = map[*svgNode]bool{}
	}
	p.using[target] = true
	defer delete(p.using, target)
	if target.name != "symbol" {
		return p.element(target, style, false)
	}
	// A symbol draws as a group; its viewBox is not read.
	if strings.TrimSpace(target.attrs.get("display")) == "none" {
		return nil
	}
	if err := style.apply(target.attrs); err != nil {
		return err
	}
	if v, ok := target.attrs.lookup("opacity"); ok {
		style.opacity *= svgOpacity(v)
	}
	for _, c := range target.children {
		if err := p.element(c, style, false); err != nil {
			return err
		}
	}
	return nil
}

// clip starts clipping to the clip path v names, in a saved state the
// caller restores when clipped. A clip path without shapes hides what it
// clips: visible is false. Clip paths in objectBoundingBox units are not
// read.
func (p *svgParser) clip(v string, style svgStyle) (clipped, visible bool, err error) {
	id, ok := svgURL(v)
	if !ok {
		return false, true, nil
	}
	cp := p.ids[id]
	if cp == nil || cp.name != "clipPath" || strings.TrimSpace(cp.attrs.get("clipPathUnits")) == "objectBoundingBox" {
		return false, true, nil
	}
	base := defaultSVGStyle()
	base.ctm = style.ctm
	if t, ok := cp.attrs.lookup("transform"); ok {
		if m, ok := parseSVGTransform(t); ok {
			base.ctm = base.ctm.mul(m)
		}
	}
	if err := base.apply(cp.attrs); err != nil {
		return false, false, err
	}
	shapes := 0
	evenOdd := false
	for _, c := range cp.children {
		child := c
		cs := base
		if child.name == "use" {
			target := p.ids[svgHref(child.attrs)]
			if target == nil {
				continue
			}
			x, err := p.length(child.attrs, "x")
			if err != nil {
				return false, false, err
			}
			y, err := p.length(child.attrs, "y")
			if err != nil {
				return false, false, err
			}
			if err := cs.apply(child.attrs); err != nil {
				return false, false, err
			}
			if t, ok := child.attrs.lookup("transform"); ok {
				if m, ok := parseSVGTransform(t); ok {
					cs.ctm = cs.ctm.mul(m)
				}
			}
			cs.ctm = cs.ctm.mul(svgTranslate(x, y))
			child = target
		}
		switch child.name {
		case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		default:
			continue
		}
		if strings.TrimSpace(child.attrs.get("display")) == "none" {
			continue
		}
		if err := cs.apply(child.attrs); err != nil {
			return false, false, err
		}
		if t, ok := child.attrs.lookup("transform"); ok {
			if m, ok := parseSVGTransform(t); ok {
				cs.ctm = cs.ctm.mul(m)
			}
		}
		p.local = p.local[:0]
		if err := p.shape(child); err != nil {
			return false, false, err
		}
		if len(p.local) == 0 {
			continue
		}
		if shapes == 0 {
			p.op(DrawOp{Kind: DrawSave})
		}
		p.emitPath(cs.ctm, shapes == 0)
		shapes++
		evenOdd = cs.clipEvenOdd
	}
	if shapes == 0 {
		return false, false, nil
	}
	// Several shapes clip to their union, which nonzero comes closest to.
	p.op(DrawOp{Kind: DrawClip, flags: drawFlags(evenOdd && shapes == 1)})
	return true, true, nil
}

// paint records the shape in p.local with the fill and the stroke style
// asks for.
func (p *svgParser) paint(style svgStyle) error {
	if len(p.local) == 0 || style.hidden {
		return nil
	}
	fill, stroke := style.fill, style.stroke
	if style.width <= 0 {
		stroke = svgPaint{}
	}
	if fill.kind == paintNone && stroke.kind == paintNone {
		return nil
	}
	start := len(p.ops)
	p.emitPath(style.ctm, true)
	painted := false
	if ok, restore := p.setPaint(fill, style, style.fillOpacity, true); ok {
		p.op(DrawOp{Kind: DrawFill, flags: drawFlags(style.evenOdd)})
		if restore {
			p.op(DrawOp{Kind: DrawRestore})
		}
		painted = true
	}
	if ok, restore := p.setPaint(stroke, style, style.strokeOpacity, false); ok {
		det := float64(style.ctm.a*style.ctm.d) - float64(style.ctm.b*style.ctm.c)
		width := style.width
		if style.ctm != svgIdentity {
			width = float32(float64(width) * math.Sqrt(math.Abs(det)))
		}
		p.op(DrawOp{Kind: DrawLineWidth, W: width})
		p.op(DrawOp{Kind: DrawLineCap, attr: uint8(style.cap)})
		p.op(DrawOp{Kind: DrawLineJoin, attr: uint8(style.join)})
		dashed := len(style.dash) > 0
		if dashed {
			scale := width / style.width
			d := make(LineDash, len(style.dash))
			for i, l := range style.dash {
				d[i] = l * scale
			}
			p.dashes = append(p.dashes, &d)
			p.op(DrawOp{Kind: DrawLineDash, data: int32(len(p.dashes))})
			p.op(DrawOp{Kind: DrawLineDashOffset, W: style.dashOffset * scale})
		}
		p.op(DrawOp{Kind: DrawStroke})
		if dashed {
			p.op(DrawOp{Kind: DrawLineDash})
			p.op(DrawOp{Kind: DrawLineDashOffset})
		}
		if restore {
			p.op(DrawOp{Kind: DrawRestore})
		}
		painted = true
	}
	if !painted {
		p.ops = p.ops[:start]
	}
	return nil
}

// setPaint records the fill or stroke paint, at alpha times the group
// opacity. It reports false when nothing would show, and restore when it
// saved the state to lower the global alpha for currentColor, which the
// caller restores after painting.
func (p *svgParser) setPaint(paint svgPaint, style svgStyle, alpha float32, fill bool) (ok, restore bool) {
	alpha *= style.opacity
	colorKind, gradientKind := DrawStrokeColor, DrawStrokeGradient
	if fill {
		colorKind, gradientKind = DrawFillColor, DrawFillGradient
	}
	if alpha <= 0 {
		return false, false
	}
	switch paint.kind {
	case paintContextFill:
		paint = style.contextFill
	case paintContextStroke:
		paint = style.contextStroke
	}
	if paint.kind == paintURL {
		var g *CanvasGradient
		if paint.gradient != nil {
			// Every marker on a shape shares its context gradient, so this alpha goes on a copy.
			p.visits += len(paint.gradient.Stops)
			if p.visits > maxSVGVisits {
				return false, false
			}
			c := *paint.gradient
			c.Stops = slices.Clone(c.Stops)
			g = &c
		} else if el := p.ids[paint.ref]; el != nil && (el.name == "linearGradient" || el.name == "radialGradient") {
			var solid Color
			var ok bool
			if g, solid, ok = p.gradient(el, style.ctm); !ok {
				return false, false
			}
			if g == nil {
				paint = fixedPaint(solid)
			}
		} else {
			paint = svgPaint{kind: paint.fall, color: paint.color}
		}
		if g != nil {
			for i := range g.Stops {
				g.Stops[i].Color = svgAlpha(g.Stops[i].Color, alpha)
			}
			fallback := g.average()
			if fallback == 0 {
				fallback = 1 // transparent but not currentColor
			}
			p.op(DrawOp{Kind: colorKind, Color: fallback})
			p.gradients = append(p.gradients, g)
			p.op(DrawOp{Kind: gradientKind, data: int32(len(p.gradients))})
			return true, false
		}
	}
	if paint.kind == paintCurrent && style.color.kind == paintFixed {
		paint = style.color
	}
	switch paint.kind {
	case paintCurrent:
		if alpha < 1 {
			p.op(DrawOp{Kind: DrawSave})
			p.op(DrawOp{Kind: DrawAlpha, X1: alpha})
			restore = true
		}
		p.op(DrawOp{Kind: colorKind})
		return true, restore
	case paintFixed:
		c := svgAlpha(paint.color, alpha)
		if c&0xff == 0 {
			return false, false
		}
		p.op(DrawOp{Kind: colorKind, Color: c})
		return true, false
	}
	return false, false
}

// svgAlpha multiplies c's alpha by alpha.
func svgAlpha(c Color, alpha float32) Color {
	if alpha >= 1 {
		return c
	}
	// Rounded before the add, so arm64 cannot fuse the two and the alpha matches amd64's (#6079).
	a := float32(float32(c&0xff) * alpha)
	return Color(uint32(c)&^0xff | uint32(a+0.5))
}

func (p *svgParser) op(o DrawOp) { p.ops = append(p.ops, o) }

// begin starts a shape's path.
func (p *svgParser) begin() { p.local = append(p.local, DrawOp{Kind: DrawBeginPath}) }

// lop adds an operation to the shape being read.
func (p *svgParser) lop(o DrawOp) { p.local = append(p.local, o) }

// emitPath records the shape in p.local through m, starting a new path
// when begin is set. Rectangles and ellipses stay what they are under
// transforms that keep them axis-aligned and become curves under others.
func (p *svgParser) emitPath(m svgMatrix, begin bool) {
	identity := m == svgIdentity
	aligned := m.b == 0 && m.c == 0
	sx, sy := float32(math.Abs(m.a)), float32(math.Abs(m.d))
	for _, op := range p.local {
		if identity {
			if op.Kind != DrawBeginPath || begin {
				p.op(op)
			}
			continue
		}
		switch op.Kind {
		case DrawBeginPath:
			if begin {
				p.op(op)
			}
		case DrawMoveTo, DrawLineTo:
			op.X, op.Y = m.apply(op.X, op.Y)
			p.op(op)
		case DrawQuadTo:
			op.X1, op.Y1 = m.apply(op.X1, op.Y1)
			op.X, op.Y = m.apply(op.X, op.Y)
			p.op(op)
		case DrawCubicTo:
			op.X1, op.Y1 = m.apply(op.X1, op.Y1)
			op.X2, op.Y2 = m.apply(op.X2, op.Y2)
			op.X, op.Y = m.apply(op.X, op.Y)
			p.op(op)
		case DrawRect, DrawRoundRect:
			if aligned && (op.Kind == DrawRect || sx == sy) {
				x0, y0 := m.apply(op.X, op.Y)
				op.X, op.Y = min(x0, x0+float32(float32(m.a)*op.W)), min(y0, y0+float32(float32(m.d)*op.H))
				op.W, op.H, op.X1 = op.W*sx, op.H*sy, op.R()*sx
				p.op(op)
				continue
			}
			var path []DrawOp
			if op.Kind == DrawRect {
				path = []DrawOp{{Kind: DrawMoveTo, X: op.X, Y: op.Y},
					{Kind: DrawLineTo, X: op.X + op.W, Y: op.Y},
					{Kind: DrawLineTo, X: op.X + op.W, Y: op.Y + op.H},
					{Kind: DrawLineTo, X: op.X, Y: op.Y + op.H},
					{Kind: DrawClosePath}}
			} else {
				path = roundRectPath(nil, op.X, op.Y, op.W, op.H, op.R(), op.R())
			}
			p.emitOps(path, m)
		case DrawEllipse:
			if aligned {
				op.X, op.Y = m.apply(op.X, op.Y)
				op.X1, op.Y1 = op.R()*sx, op.RY()*sy
				p.op(op)
				continue
			}
			path := []DrawOp{{Kind: DrawMoveTo, X: op.X + op.R(), Y: op.Y}}
			path = appendCorner(path, op.X, op.Y, op.R(), op.RY(), 0, 360)
			path = append(path, DrawOp{Kind: DrawClosePath})
			p.emitOps(path, m)
		default:
			p.op(op)
		}
	}
}

// emitOps records path operations through m.
func (p *svgParser) emitOps(ops []DrawOp, m svgMatrix) {
	saved := p.local
	p.local = ops
	p.emitPath(m, false)
	p.local = saved
}

// apply reads the presentation attributes on an element.
func (s *svgStyle) apply(a svgAttrList) error {
	if len(a) == 0 {
		return nil
	}
	if v, ok := a.lookup("font"); ok {
		v = strings.TrimSpace(v)
		if v != "" && v != "inherit" {
			s.applyFontShorthand(v)
		}
	}
	for i := range a {
		name := a[i].name
		value := strings.TrimSpace(a[i].value)
		if value == "inherit" {
			continue
		}
		switch name {
		case "fill":
			v, ok, err := parseSVGPaint(value)
			if err != nil {
				return fmt.Errorf("svg: fill: %w", err)
			}
			if ok {
				s.fill = v
			}
		case "stroke":
			v, ok, err := parseSVGPaint(value)
			if err != nil {
				return fmt.Errorf("svg: stroke: %w", err)
			}
			if ok {
				s.stroke = v
			}
		case "color":
			if v, ok, _ := parseSVGPaint(value); ok && (v.kind == paintFixed || v.kind == paintCurrent) {
				s.color = v
			}
		case "fill-opacity":
			s.fillOpacity = svgOpacity(value)
		case "stroke-opacity":
			s.strokeOpacity = svgOpacity(value)
		case "stroke-width":
			n, err := svgLength(value)
			if err != nil {
				return fmt.Errorf("svg: stroke-width: %w", err)
			}
			s.width = n
		case "stroke-dasharray":
			s.dash = svgDashes(value)
		case "stroke-dashoffset":
			if n, err := svgLength(value); err == nil {
				s.dashOffset = n
			}
		case "stroke-linecap":
			switch value {
			case "butt":
				s.cap = CapButt
			case "round":
				s.cap = CapRound
			case "square":
				s.cap = CapSquare
			}
		case "stroke-linejoin":
			switch value {
			case "miter", "miter-clip", "arcs":
				s.join = JoinMiter
			case "round":
				s.join = JoinRound
			case "bevel":
				s.join = JoinBevel
			}
		case "fill-rule":
			s.evenOdd = value == "evenodd"
		case "clip-rule":
			s.clipEvenOdd = value == "evenodd"
		case "visibility":
			s.hidden = value == "hidden" || value == "collapse"
		case "marker-start":
			if id, ok := svgMarkerRef(value); ok {
				s.markerStart = id
			}
		case "marker-mid":
			if id, ok := svgMarkerRef(value); ok {
				s.markerMid = id
			}
		case "marker-end":
			if id, ok := svgMarkerRef(value); ok {
				s.markerEnd = id
			}
		case "font-family":
			if f := parseSVGFontFamily(value); f != "" {
				s.fontFamily = f
			}
		case "font-size":
			if sz, ok := parseSVGFontSize(value, s.fontSize); ok {
				s.fontSize = sz
			}
		case "font-weight":
			if w, ok := parseSVGFontWeight(value, s.fontWeight); ok {
				s.fontWeight = w
			}
		case "font-style":
			switch strings.ToLower(value) {
			case "normal":
				s.fontItalic = false
			case "italic", "oblique":
				s.fontItalic = true
			}
		case "font-variant", "font-variant-caps":
			switch strings.ToLower(value) {
			case "normal":
				s.fontVariant = 0
			case "small-caps":
				s.fontVariant = FontSmallCaps
			}
		case "text-anchor":
			switch strings.ToLower(value) {
			case "start":
				s.textAnchor = TextAlignStart
			case "middle":
				s.textAnchor = TextAlignCenter
			case "end":
				s.textAnchor = TextAlignEnd
			}
		case "dominant-baseline", "alignment-baseline":
			switch strings.ToLower(value) {
			case "auto", "alphabetic", "baseline":
				s.textBaseline = BaselineAlphabetic
			case "middle", "central":
				s.textBaseline = BaselineMiddle
			case "hanging":
				s.textBaseline = BaselineHanging
			case "text-before-edge", "text-top", "before-edge":
				s.textBaseline = BaselineTop
			case "text-after-edge", "text-bottom", "after-edge":
				s.textBaseline = BaselineBottom
			case "ideographic":
				s.textBaseline = BaselineIdeographic
			}
		case "xml:space":
			switch value {
			case "preserve":
				s.preserveSpace = true
			case "default":
				s.preserveSpace = false
			}
		case "white-space":
			switch strings.ToLower(value) {
			case "pre", "pre-wrap":
				s.preserveSpace = true
			case "normal", "nowrap":
				s.preserveSpace = false
			}
		}
	}
	return nil
}

// svgDashes reads stroke-dasharray, an odd list repeated, none for a
// solid line.
func svgDashes(v string) []float32 {
	if strings.TrimSpace(v) == "none" {
		return nil
	}
	var dash []float32
	total := float32(0)
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		n, err := svgLength(f)
		if err != nil || n < 0 {
			return nil
		}
		dash = append(dash, n)
		total += n
	}
	if total == 0 {
		return nil
	}
	if len(dash)%2 != 0 {
		dash = append(dash, dash...)
	}
	return dash
}

// svgOpacity reads an opacity, a number or a percentage from 0 to 1; one
// it cannot read is opaque.
func svgOpacity(v string) float32 {
	v = strings.TrimSpace(v)
	scale := float32(1)
	if strings.HasSuffix(v, "%") {
		v, scale = strings.TrimSpace(v[:len(v)-1]), 0.01
	}
	n, err := strconv.ParseFloat(v, 32)
	if err != nil || n != n {
		return 1
	}
	return min(max(float32(n)*scale, 0), 1)
}

// length reads a coordinate or length attribute, resolving percentages
// against the viewBox: its width for x coordinates and widths, its height
// for y coordinates and heights, and its normalized diagonal otherwise.
func (p *svgParser) length(a svgAttrList, name string) (float32, error) {
	v, ok := a.lookup(name)
	if !ok || strings.TrimSpace(v) == "" {
		return 0, nil
	}
	var ref float32
	switch name {
	case "x", "x1", "x2", "cx", "rx", "width", "fx":
		ref = p.vw
	case "y", "y1", "y2", "cy", "ry", "height", "fy":
		ref = p.vh
	default:
		ref = float32(math.Sqrt(float64(float32(p.vw*p.vw)+float32(p.vh*p.vh)) / 2))
	}
	n, err := svgLengthOf(v, ref)
	if err != nil {
		return 0, fmt.Errorf("svg: %s: %w", name, err)
	}
	return n, nil
}
