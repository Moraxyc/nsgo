package driver

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// DrawSVGAsset records a static asset for the pure-Go rasterizer on every
// target, including the web. Unlike ParseSVG, it rejects features that would
// disappear when baked into a bitmap.
func DrawSVGAsset(data []byte, d *Drawing, box Size) error {
	v, err := readSVGVector(data, (*svgParser).checkAsset)
	if err != nil {
		return err
	}
	v.drawAt(d, 0, 0, float32(box.Width), float32(box.Height), 0)
	return nil
}

// Check the tree after the cascade and indexing, so style sheets and forward
// references have the same meaning here as when drawing the shapes.
func (p *svgParser) checkAsset(n *svgNode) error {
	switch n.name {
	case "title", "desc", "metadata":
		return nil
	case "defs", "symbol", "style", "marker", "clipPath", "linearGradient", "radialGradient", "stop":
	case "text", "tspan":
		return fmt.Errorf("svg: unsupported <%s> in a raster asset; convert text to paths", n.name)
	case "":
		return fmt.Errorf("svg: unsupported element outside the SVG namespace")
	default:
		if !drawable(n.name) {
			return fmt.Errorf("svg: unsupported element <%s>", n.name)
		}
	}
	if value, ok := n.attrs.lookup("style"); ok && !p.assetAttribute(n, "style", strings.TrimSpace(value)) {
		return fmt.Errorf("svg: unsupported or invalid style=%.100q on <%s>", value, n.name)
	}
	sortedAttrs := slices.Clone(n.attrs)
	slices.SortFunc(sortedAttrs, func(a, b svgAttr) int { return cmp.Compare(a.name, b.name) })
	for _, attr := range sortedAttrs {
		if attr.name == "style" {
			continue
		}
		if !p.assetAttribute(n, attr.name, strings.TrimSpace(attr.value)) {
			return fmt.Errorf("svg: unsupported or invalid %s=%.100q on <%s>", attr.name, attr.value, n.name)
		}
	}
	for _, c := range n.children {
		if c.name == "svg" {
			return fmt.Errorf("svg: unsupported nested <svg> viewport")
		}
		if n.name == "clipPath" && !p.assetClipChild(c) {
			return fmt.Errorf("svg: unsupported <%s> inside <clipPath>", c.name)
		}
		if err := p.checkAsset(c); err != nil {
			return err
		}
	}
	return nil
}

func (p *svgParser) assetClipChild(c *svgNode) bool {
	switch c.name {
	case "title", "desc", "metadata":
		return true
	case "use":
		target := p.ids[svgHref(c.attrs)]
		return target != nil && assetBasicShape(target.name)
	default:
		return assetBasicShape(c.name)
	}
}

func assetBasicShape(name string) bool {
	switch name {
	case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		return true
	}
	return false
}

func (p *svgParser) assetAttribute(n *svgNode, name, value string) bool {
	switch name {
	case "xmlns", "version", "id", "class", "role", "focusable", "xml:space", "type":
		return true
	case "style":
		return !strings.Contains(strings.ToLower(value), "!important")
	case "viewBox", "preserveAspectRatio":
		return n.name == "svg" || n.name == "marker"
	case "x", "y", "width", "height":
		if n.name == "symbol" {
			return false
		}
		if n.name == "use" && (name == "width" || name == "height") {
			if target := p.ids[svgHref(n.attrs)]; target != nil && target.name == "symbol" {
				return false
			}
		}
		return !strings.Contains(value, "var(")
	case "rx", "ry", "r", "cx", "cy", "x1", "x2", "y1", "y2", "fx", "fy", "fr", "points", "d",
		"opacity", "display", "visibility", "fill-rule", "clip-rule", "fill-opacity", "stroke-opacity", "stroke-width", "stroke-linecap", "stroke-linejoin",
		"gradientUnits", "offset", "stop-opacity", "spreadMethod", "refX", "refY", "markerWidth", "markerHeight", "markerUnits", "orient", "overflow":
		return !strings.Contains(value, "var(")
	case "transform", "gradientTransform":
		if n.name == "symbol" {
			return false
		}
		_, ok := parseSVGTransform(value)
		return ok
	case "fill", "stroke", "color":
		if value == "inherit" {
			return true
		}
		paint, ok, _ := parseSVGPaint(value)
		if !ok || name == "color" && paint.kind != paintCurrent && paint.kind != paintFixed {
			return false
		}
		return paint.kind != paintURL || assetGradient(p.ids[paint.ref])
	case "stop-color":
		_, ok, _ := parseSVGColor(value)
		return ok
	case "href":
		target := p.ids[svgHref(n.attrs)]
		switch n.name {
		case "a":
			return true // Links do not affect the picture.
		case "use":
			return target != nil && (target.name == "symbol" || (drawable(target.name) && target.name != "svg"))
		default:
			return assetGradient(n) && assetGradient(target)
		}
	case "clipPathUnits":
		return value == "userSpaceOnUse"
	case "clip-path", "marker-start", "marker-mid", "marker-end":
		if name == "clip-path" && n.name == "symbol" {
			return false
		}
		if value == "none" {
			return true
		}
		id, ok := svgURL(value)
		if name == "clip-path" {
			return ok && p.ids[id] != nil && p.ids[id].name == "clipPath"
		}
		return ok && p.marker(id) != nil
	case "stroke-dasharray", "mask", "filter":
		return value == "none"
	case "stroke-dashoffset":
		n, err := svgLength(value)
		return err == nil && n == 0
	}
	return strings.HasPrefix(name, "aria-") || strings.HasPrefix(name, "data-")
}

func assetGradient(n *svgNode) bool {
	return n != nil && (n.name == "linearGradient" || n.name == "radialGradient")
}
