package driver

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// parseSVGPaint reads a paint. It reports ok false for a paint it does not
// read, such as inherit or an unknown keyword, so the inherited one stays.
// A reference to an element is read whatever it names; what it names is
// looked up when a shape is painted, so it may come later in the document.
func parseSVGPaint(v string) (p svgPaint, ok bool, err error) {
	v = strings.TrimSpace(v)
	switch {
	case v == "none", strings.EqualFold(v, "transparent"):
		return svgPaint{kind: paintNone}, true, nil
	case strings.EqualFold(v, "currentColor"):
		return svgPaint{kind: paintCurrent}, true, nil
	case v == "context-fill":
		return svgPaint{kind: paintContextFill}, true, nil
	case v == "context-stroke":
		return svgPaint{kind: paintContextStroke}, true, nil
	case strings.HasPrefix(v, "url("):
		end := strings.IndexByte(v, ')')
		if end < 0 {
			return p, false, nil
		}
		id, _ := svgURL(v[:end+1])
		p = svgPaint{kind: paintURL, ref: id}
		if rest := strings.TrimSpace(v[end+1:]); rest != "" {
			if fb, ok, _ := parseSVGPaint(rest); ok && (fb.kind == paintNone || fb.kind == paintCurrent || fb.kind == paintFixed) {
				p.fall, p.color = fb.kind, fb.color
			}
		}
		return p, true, nil
	}
	c, ok, err := parseSVGColor(v)
	if err != nil || !ok {
		return p, false, err
	}
	return fixedPaint(c), true, nil
}

// svgURL reads the id in a url(#id) reference.
func svgURL(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "url(") || !strings.HasSuffix(v, ")") {
		return "", false
	}
	v = strings.Trim(strings.TrimSpace(v[4:len(v)-1]), `"'`)
	if !strings.HasPrefix(v, "#") || len(v) == 1 {
		return "", false
	}
	return v[1:], true
}

// svgHref reads the id an element's href or xlink:href names in the
// document; references to other documents name nothing.
func svgHref(a svgAttrList) string {
	v := strings.TrimSpace(a.get("href"))
	if !strings.HasPrefix(v, "#") {
		return ""
	}
	return v[1:]
}

// svgMatrix is an affine transform as SVG's matrix(a, b, c, d, e, f).
type svgMatrix struct{ a, b, c, d, e, f float64 }

var svgIdentity = svgMatrix{a: 1, d: 1}

func svgTranslate(x, y float32) svgMatrix {
	return svgMatrix{a: 1, d: 1, e: float64(x), f: float64(y)}
}

// mul returns the transform that applies n, then m.
func (m svgMatrix) mul(n svgMatrix) svgMatrix {
	return svgMatrix{
		a: float64(m.a*n.a) + float64(m.c*n.b),
		b: float64(m.b*n.a) + float64(m.d*n.b),
		c: float64(m.a*n.c) + float64(m.c*n.d),
		d: float64(m.b*n.c) + float64(m.d*n.d),
		e: float64(m.a*n.e) + float64(m.c*n.f) + m.e,
		f: float64(m.b*n.e) + float64(m.d*n.f) + m.f,
	}
}

func (m svgMatrix) apply(x, y float32) (float32, float32) {
	fx, fy := float64(x), float64(y)
	return float32(float64(m.a*fx) + float64(m.c*fy) + m.e), float32(float64(m.b*fx) + float64(m.d*fy) + m.f)
}

// parseSVGTransform reads a transform list. It reports false for one it
// cannot read, which leaves the element untransformed.
func parseSVGTransform(v string) (svgMatrix, bool) {
	m := svgIdentity
	s := v
	for {
		s = strings.TrimLeft(s, " \t\n\r\f,")
		if s == "" {
			return m, true
		}
		open := strings.IndexByte(s, '(')
		end := strings.IndexByte(s, ')')
		if open < 0 || end < open {
			return svgIdentity, false
		}
		var args [6]float32
		n := 0
		sc := svgScanner{s: s[open+1 : end]}
		for {
			sc.skip()
			if sc.eof() {
				break
			}
			f, ok := sc.number()
			if !ok || n >= len(args) {
				return svgIdentity, false
			}
			args[n] = f
			n++
		}
		var t svgMatrix
		switch strings.TrimSpace(s[:open]) {
		case "matrix":
			if n != 6 {
				return svgIdentity, false
			}
			t = svgMatrix{float64(args[0]), float64(args[1]), float64(args[2]),
				float64(args[3]), float64(args[4]), float64(args[5])}
		case "translate":
			if n != 1 && n != 2 {
				return svgIdentity, false
			}
			t = svgTranslate(args[0], 0)
			if n == 2 {
				t.f = float64(args[1])
			}
		case "scale":
			if n != 1 && n != 2 {
				return svgIdentity, false
			}
			t = svgMatrix{a: float64(args[0]), d: float64(args[0])}
			if n == 2 {
				t.d = float64(args[1])
			}
		case "rotate":
			if n != 1 && n != 3 {
				return svgIdentity, false
			}
			sin, cos := math.Sincos(float64(args[0]) * math.Pi / 180)
			t = svgMatrix{a: cos, b: sin, c: -sin, d: cos}
			if n == 3 {
				t = svgTranslate(args[1], args[2]).mul(t).mul(svgTranslate(-args[1], -args[2]))
			}
		case "skewX":
			if n != 1 {
				return svgIdentity, false
			}
			t = svgMatrix{a: 1, c: math.Tan(float64(args[0]) * math.Pi / 180), d: 1}
		case "skewY":
			if n != 1 {
				return svgIdentity, false
			}
			t = svgMatrix{a: 1, b: math.Tan(float64(args[0]) * math.Pi / 180), d: 1}
		default:
			return svgIdentity, false
		}
		m = m.mul(t)
		s = s[end+1:]
	}
}

// gradient resolves a linearGradient or radialGradient element for the
// shape in p.local, drawn through ctm. It returns a solid color instead
// for a gradient that paints one, and ok false for one that paints
// nothing: no stops, or bounding box units on a shape without area.
func (p *svgParser) gradient(el *svgNode, ctm svgMatrix) (g *CanvasGradient, solid Color, ok bool) {
	g, solid, _, ok = p.gradientWith(el, ctm, false)
	return g, solid, ok
}

// gradientWith resolves a linearGradient or radialGradient element. When
// deferredBBox is true, an objectBoundingBox gradient is returned in unit
// coordinates with isBBox true so text runs can map it onto their measured
// bounding box when drawn.
func (p *svgParser) gradientWith(el *svgNode, ctm svgMatrix, deferredBBox bool) (g *CanvasGradient, solid Color, isBBox, ok bool) {
	var chainBuf [maxSVGUses]*svgNode
	chainBuf[0] = el
	chain := chainBuf[:1]
	for cur := el; len(chain) < maxSVGUses; {
		next := p.ids[svgHref(cur.attrs)]
		if next == nil || next.name != "linearGradient" && next.name != "radialGradient" ||
			slices.Contains(chain, next) {
			break
		}
		chain = append(chain, next)
		cur = next
	}
	attr := func(name string) (string, bool) {
		for _, n := range chain {
			if v, ok := n.attrs.lookup(name); ok {
				return strings.TrimSpace(v), true
			}
		}
		return "", false
	}
	stops, cached := p.gradStops[el]
	if !cached {
		for _, n := range chain {
			last := float32(0)
			for _, c := range n.children {
				if c.name != "stop" {
					continue
				}
				off := float32(0)
				if v, ok := c.attrs.lookup("offset"); ok {
					off = svgOpacity(v)
				}
				off = max(off, last)
				last = off
				color := RGB(0x000000)
				if v, ok := c.attrs.lookup("stop-color"); ok {
					if c, ok, _ := parseSVGColor(v); ok {
						color = c
					}
				}
				if v, ok := c.attrs.lookup("stop-opacity"); ok {
					color = svgAlpha(color, svgOpacity(v))
				}
				stops = append(stops, GradientStop{Offset: off, Color: color})
			}
			if len(stops) > 0 {
				break
			}
		}
		if p.gradStops == nil {
			p.gradStops = map[*svgNode][]GradientStop{}
		}
		p.gradStops[el] = stops
	}
	p.visits += len(stops)
	if p.visits > maxSVGVisits {
		return nil, 0, false, false
	}
	switch len(stops) {
	case 0:
		return nil, 0, false, false
	case 1:
		return nil, stops[0].Color, false, true
	}
	lastColor := stops[len(stops)-1].Color
	units, _ := attr("gradientUnits")
	bbox := units != "userSpaceOnUse"
	m := ctm
	if bbox && !deferredBBox {
		b, ok := svgBounds(p.local)
		if !ok || b.w <= 0 || b.h <= 0 {
			return nil, 0, false, false
		}
		m = m.mul(svgMatrix{a: float64(b.w), d: float64(b.h), e: float64(b.x), f: float64(b.y)})
	}
	if v, ok := attr("gradientTransform"); ok {
		if t, ok := parseSVGTransform(v); ok {
			m = m.mul(t)
		}
	}
	diag := float32(math.Sqrt(float64(float32(p.vw*p.vw)+float32(p.vh*p.vh)) / 2))
	coord := func(name, def string, ref float32) float32 {
		v, ok := attr(name)
		if !ok || v == "" {
			v = def
		}
		if bbox {
			ref = 1
		}
		n, err := svgLengthOf(v, ref)
		if err != nil {
			n, _ = svgLengthOf(def, ref)
		}
		return n
	}
	g = &CanvasGradient{Stops: slices.Clone(stops)}
	switch v, _ := attr("spreadMethod"); v {
	case "reflect":
		g.Spread = SpreadReflect
	case "repeat":
		g.Spread = SpreadRepeat
	}
	if el.name == "radialGradient" {
		cx, cy := coord("cx", "50%", p.vw), coord("cy", "50%", p.vh)
		r := coord("r", "50%", diag)
		fx, fy := cx, cy
		if _, ok := attr("fx"); ok {
			fx = coord("fx", "50%", p.vw)
		}
		if _, ok := attr("fy"); ok {
			fy = coord("fy", "50%", p.vh)
		}
		fr := max(coord("fr", "0%", diag), 0)
		if r <= 0 {
			return nil, lastColor, false, true
		}
		// A focal point outside the circle moves onto it, as SVG 1.1 has it.
		if dx, dy := fx-cx, fy-cy; float32(dx*dx)+float32(dy*dy) > r*r*0.998 {
			s := r * 0.999 / float32(math.Sqrt(float64(float32(dx*dx)+float32(dy*dy))))
			fx, fy = cx+float32(dx*s), cy+float32(dy*s)
		}
		g.Radial = true
		g.X1, g.Y1, g.R1 = fx, fy, min(fr, r)
		g.X2, g.Y2, g.R2 = cx, cy, r
	} else {
		g.X1, g.Y1 = coord("x1", "0%", p.vw), coord("y1", "0%", p.vh)
		g.X2, g.Y2 = coord("x2", "100%", p.vw), coord("y2", "0%", p.vh)
		if g.X1 == g.X2 && g.Y1 == g.Y2 {
			return nil, lastColor, false, true
		}
	}
	g.Transform = [6]float32{float32(m.a), float32(m.b), float32(m.c), float32(m.d), float32(m.e), float32(m.f)}
	return g, 0, bbox && deferredBBox, true
}

// average returns the gradient's mean color over offsets 0 to 1, the
// fallback for players that paint no gradients.
func (g *CanvasGradient) average() Color {
	var sum [4]float64
	add := func(c0, c1 Color, w float64) {
		r0, g0, b0, a0 := c0.Components()
		r1, g1, b1, a1 := c1.Components()
		// Every product is rounded before it is added, so arm64 fuses none and the color matches amd64's (#6079).
		sum[0] += float64(w * (float64(r0*a0) + float64(r1*a1)) / 2)
		sum[1] += float64(w * (float64(g0*a0) + float64(g1*a1)) / 2)
		sum[2] += float64(w * (float64(b0*a0) + float64(b1*a1)) / 2)
		sum[3] += float64(w * (a0 + a1) / 2)
	}
	s := g.Stops
	first, last := s[0], s[len(s)-1]
	add(first.Color, first.Color, float64(first.Offset))
	for i := 1; i < len(s); i++ {
		add(s[i-1].Color, s[i].Color, float64(s[i].Offset-s[i-1].Offset))
	}
	add(last.Color, last.Color, float64(1-last.Offset))
	if sum[3] <= 0 {
		return 0
	}
	return packColor([4]float64{sum[0] / sum[3], sum[1] / sum[3], sum[2] / sum[3], sum[3]})
}

// svgBounds returns the bounding box of path operations: their geometry's,
// not their control points'.
func svgBounds(ops []DrawOp) (svgBox, bool) {
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	add := func(x, y float64) {
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	var cx, cy float64 // the current point
	for _, op := range ops {
		x, y := float64(op.X), float64(op.Y)
		switch op.Kind {
		case DrawMoveTo, DrawLineTo:
			add(x, y)
			cx, cy = x, y
		case DrawQuadTo:
			add(x, y)
			if t, ok := quadExtrema(cx, float64(op.X1), x); ok {
				add(quadAt(cx, float64(op.X1), x, t), quadAt(cy, float64(op.Y1), y, t))
			}
			if t, ok := quadExtrema(cy, float64(op.Y1), y); ok {
				add(quadAt(cx, float64(op.X1), x, t), quadAt(cy, float64(op.Y1), y, t))
			}
			cx, cy = x, y
		case DrawCubicTo:
			add(x, y)
			tx, nx := cubicExtrema(cx, float64(op.X1), float64(op.X2), x)
			for i := range nx {
				t := tx[i]
				add(cubicAt(cx, float64(op.X1), float64(op.X2), x, t),
					cubicAt(cy, float64(op.Y1), float64(op.Y2), y, t))
			}
			ty, ny := cubicExtrema(cy, float64(op.Y1), float64(op.Y2), y)
			for i := range ny {
				t := ty[i]
				add(cubicAt(cx, float64(op.X1), float64(op.X2), x, t),
					cubicAt(cy, float64(op.Y1), float64(op.Y2), y, t))
			}
			cx, cy = x, y
		case DrawRect, DrawRoundRect:
			add(x, y)
			add(x+float64(op.W), y+float64(op.H))
			cx, cy = x, y
		case DrawEllipse:
			add(x-float64(op.R()), y-float64(op.RY()))
			add(x+float64(op.R()), y+float64(op.RY()))
		}
	}
	if x0 > x1 {
		return svgBox{}, false
	}
	return svgBox{float32(x0), float32(y0), float32(x1 - x0), float32(y1 - y0)}, true
}

func quadAt(p0, p1, p2, t float64) float64 {
	u := 1 - t
	return float64(u*u*p0) + float64(2*u*t*p1) + float64(t*t*p2)
}

func cubicAt(p0, p1, p2, p3, t float64) float64 {
	u := 1 - t
	return float64(u*u*u*p0) + float64(3*u*u*t*p1) + float64(3*u*t*t*p2) + float64(t*t*t*p3)
}

// quadExtrema returns where in (0, 1) a quadratic curve's coordinate
// turns.
func quadExtrema(p0, p1, p2 float64) (float64, bool) {
	d := p0 - float64(2*p1) + p2
	if d == 0 {
		return 0, false
	}
	if t := (p0 - p1) / d; t > 0 && t < 1 {
		return t, true
	}
	return 0, false
}

// cubicExtrema returns where in (0, 1) a cubic curve's coordinate turns.
func cubicExtrema(p0, p1, p2, p3 float64) (ts [2]float64, n int) {
	d0, d1, d2 := p1-p0, p2-p1, p3-p2
	a, b, c := d0-float64(2*d1)+d2, float64(2*(d1-d0)), d0
	if math.Abs(a) < 1e-12 {
		if b != 0 {
			if t := -c / b; t > 0 && t < 1 {
				ts[0] = t
				return ts, 1
			}
		}
		return ts, 0
	}
	disc := float64(b*b) - float64(4*a*c)
	if disc < 0 {
		return ts, 0
	}
	sq := math.Sqrt(disc)
	if t := (-b + sq) / (2 * a); t > 0 && t < 1 {
		ts[n] = t
		n++
	}
	if t := (-b - sq) / (2 * a); t > 0 && t < 1 {
		ts[n] = t
		n++
	}
	return ts, n
}

// cssRule is a rule of a style sheet with one simple selector: a type, a
// class or an id, or a type with classes and an id.
type cssRule struct {
	tag, id     string
	classes     []string
	specificity int
	decls       [][2]string
}

// parseCSSRules reads the rules of style sheets that ParseSVG applies:
// those with simple selectors. Rules with combinators, attribute selectors
// or pseudo-classes, and at-rules, are skipped.
func parseCSSRules(sheets []string, strict bool) ([]cssRule, error) {
	var rules []cssRule
	for _, sheet := range sheets {
		s := sheet
		if strings.Contains(s, "/*") {
			var b strings.Builder
			b.Grow(len(s))
			for {
				i := strings.Index(s, "/*")
				if i < 0 {
					b.WriteString(s)
					break
				}
				b.WriteString(s[:i])
				j := strings.Index(s[i+2:], "*/")
				if j < 0 {
					if strict {
						return nil, fmt.Errorf("svg: unterminated CSS comment")
					}
					break
				}
				b.WriteByte(' ')
				s = s[i+2+j+2:]
			}
			s = b.String()
		}
		for {
			s = strings.TrimSpace(s)
			if s == "" {
				break
			}
			if s[0] == '@' {
				if strict {
					return nil, fmt.Errorf("svg: unsupported CSS at-rule %.40q", s)
				}
				s = skipCSSAtRule(s)
				continue
			}
			open := strings.IndexByte(s, '{')
			if open < 0 {
				if strict {
					return nil, fmt.Errorf("svg: invalid CSS rule %.40q", s)
				}
				break
			}
			end := strings.IndexByte(s[open:], '}')
			if end < 0 {
				if strict {
					return nil, fmt.Errorf("svg: unterminated CSS rule %.40q", s)
				}
				break
			}
			body := s[open+1 : open+end]
			if strict && strings.Contains(strings.ToLower(body), "!important") {
				return nil, fmt.Errorf("svg: unsupported CSS !important")
			}
			decls := parseCSSDeclarations(body)
			for sel := range strings.SplitSeq(s[:open], ",") {
				if r, ok := parseCSSSelector(strings.TrimSpace(sel)); ok {
					r.decls = decls
					rules = append(rules, r)
				} else if strict {
					return nil, fmt.Errorf("svg: unsupported CSS selector %.80q", sel)
				}
			}
			s = s[open+end+1:]
		}
	}
	return rules, nil
}

// skipCSSAtRule returns what follows the at-rule s starts with.
func skipCSSAtRule(s string) string {
	semi := strings.IndexByte(s, ';')
	open := strings.IndexByte(s, '{')
	if open < 0 || semi >= 0 && semi < open {
		if semi < 0 {
			return ""
		}
		return s[semi+1:]
	}
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return s[i+1:]
			}
		}
	}
	return ""
}

func parseCSSSelector(sel string) (cssRule, bool) {
	if sel == "" || strings.ContainsAny(sel, " \t\n>+~:[()") {
		return cssRule{}, false
	}
	var r cssRule
	i := strings.IndexAny(sel, ".#")
	if i < 0 {
		i = len(sel)
	}
	if tag := sel[:i]; tag != "*" {
		r.tag = tag
	}
	if r.tag != "" {
		r.specificity = 1
	}
	for rest := sel[i:]; rest != ""; {
		j := strings.IndexAny(rest[1:], ".#") + 1
		if j == 0 {
			j = len(rest)
		}
		name := rest[1:j]
		if name == "" {
			return cssRule{}, false
		}
		if rest[0] == '#' {
			r.id = name
			r.specificity += 100
		} else {
			r.classes = append(r.classes, name)
			r.specificity += 10
		}
		rest = rest[j:]
	}
	return r, true
}

func (r *cssRule) matches(n *svgNode) bool {
	if r.tag != "" && r.tag != n.name {
		return false
	}
	if r.id != "" && strings.TrimSpace(n.attrs.get("id")) != r.id {
		return false
	}
	if len(r.classes) > 0 {
		classAttr := n.attrs.get("class")
		if classAttr == "" {
			return false
		}
		for _, c := range r.classes {
			if !hasCSSClass(classAttr, c) {
				return false
			}
		}
	}
	return true
}

func hasCSSClass(classAttr, target string) bool {
	s := classAttr
	for len(s) > 0 {
		i := 0
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\f') {
			i++
		}
		s = s[i:]
		if len(s) == 0 {
			return false
		}
		j := 0
		for j < len(s) && s[j] != ' ' && s[j] != '\t' && s[j] != '\n' && s[j] != '\r' && s[j] != '\f' {
			j++
		}
		if s[:j] == target {
			return true
		}
		s = s[j:]
	}
	return false
}

// applyCSSRules sets the declarations of the rules that match n on its attributes, the more specific ones last.
func applyCSSRules(n *svgNode, rules []cssRule) {
	var matchedBuf [8]*cssRule
	matched := matchedBuf[:0]
	for i := range rules {
		if rules[i].matches(n) {
			matched = append(matched, &rules[i])
		}
	}
	if len(matched) == 0 {
		return
	}
	if len(matched) > 1 {
		slices.SortStableFunc(matched, func(a, b *cssRule) int { return a.specificity - b.specificity })
	}
	for _, r := range matched {
		for _, d := range r.decls {
			setCSSDeclaration(&n.attrs, d[0], d[1])
		}
	}
}

// setCSSDeclaration sets a style declaration on an element's attributes, over the presentation attribute of its name. The marker shorthand, which only CSS reads, sets marker-start, marker-mid and marker-end, so it and the longhands override each other in the order they are declared.
func setCSSDeclaration(attrs *svgAttrList, name, value string) {
	if name == "marker" {
		attrs.set("marker-start", value)
		attrs.set("marker-mid", value)
		attrs.set("marker-end", value)
		return
	}
	attrs.set(name, value)
}
