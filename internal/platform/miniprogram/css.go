package miniprogram

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// The render layer is a web view, so a view's style is its inline CSS,
// written as the web backend's classes are: background, border, corners,
// shadows, gradients, filters, transforms, transitions, clipping and clip
// paths.

// css builds declarations.
type css struct{ strings.Builder }

// add writes name: value; for a value that is not empty.
func (c *css) add(name, value string) {
	if value != "" {
		c.WriteString(name)
		c.WriteByte(':')
		c.WriteString(value)
		c.WriteByte(';')
	}
}

// viewCSS is the CSS of v's style at its size, and what its props make of
// touches. A scroll view's overflow is the scroll view's own.
func viewCSS(v *view, parent *view) string {
	var c css
	vs := v.viewStyle()
	if vs.Hidden {
		c.add("display", "none")
	}
	clipText := vs.Effects != nil && vs.Effects.BackgroundClipText
	// BackgroundClipText applies to Text views only: non-Text views omit
	// their background and gradients rather than clipping onto descendants,
	// matching native backends.
	hideBg := clipText && v.kind != driver.KindText
	if !hideBg {
		c.add("background-color", webstyle.Fill(vs.Background))
	}
	c.add("opacity", webstyle.Opacity(vs.Opacity))
	c.add("transform", webstyle.Transform(vs.Transform))
	if t := webstyle.Transition(webstyle.ViewTransition(vs)); t != "" {
		c.add("transition", t)
	}
	c.add("border-radius", webstyle.Radius(vs))
	if o := vs.Outline; o.Visible() {
		c.add("outline", webstyle.Px(o.Width)+" "+webstyle.LineStyle(o.Style)+" "+webstyle.Color(o.Color))
		c.add("outline-offset", webstyle.Px(o.Offset))
	}
	c.add("box-shadow", webstyle.Shadow(vs))
	c.add("filter", webstyle.Filters(vs))
	if vs.BlendMode != driver.BlendNormal {
		c.add("mix-blend-mode", vs.BlendMode.Name())
	}
	if o := vs.Origin; o != (driver.Point{}) || vs.OriginZ != 0 {
		c.add("transform-origin", fmt.Sprintf("calc(50%% + %s) calc(50%% + %s) %s",
			webstyle.Px(o.X), webstyle.Px(o.Y), webstyle.Px(vs.OriginZ)))
	}
	if vs.ChildPerspective > 0 {
		c.add("perspective", webstyle.Px(vs.ChildPerspective))
	}
	if vs.BackfaceHidden {
		c.add("backface-visibility", "hidden")
	}
	if e := vs.Effects; e != nil {
		if clipText && v.kind == driver.KindText {
			c.add("background-clip", "text")
			c.add("-webkit-background-clip", "text")
		}
		if len(e.Gradients) > 0 && !hideBg {
			images := make([]string, len(e.Gradients))
			size := v.displayFrame().Size
			for i := range e.Gradients {
				images[i] = webstyle.Gradient(&e.Gradients[i], size)
			}
			c.add("background-image", strings.Join(images, ", "))
			c.add("background-origin", "border-box")
		}
		if f := webstyle.Filter(e.BackdropFilters); f != "" {
			c.add("backdrop-filter", f)
			c.add("-webkit-backdrop-filter", f)
		}
		// The clip path cuts what the view draws after its filters; CSS
		// moves it in the transition, and its filter only toward a lone
		// blur or none (webstyle.ViewTransition).
		if p := webstyle.ClipPath(e.ClipPath); p != "" {
			c.add("clip-path", p)
			c.add("-webkit-clip-path", p)
		}
		if e.Mask != nil {
			m := webstyle.Gradient(e.Mask, v.displayFrame().Size)
			c.add("mask-image", m)
			c.add("-webkit-mask-image", m)
		}
	}
	border, colors := v.border(), driver.AllColors(vs.BorderColor)
	if vs.Borders != (driver.Edges{}) {
		colors = vs.BorderColors
	}
	if border != (driver.Edges{}) {
		c.add("border-style", webstyle.LineStyle(vs.BorderStyle))
		if border == driver.All(border.Top) {
			c.add("border-width", webstyle.Px(border.Top))
		} else {
			c.add("border-width", webstyle.Px(border.Top)+" "+webstyle.Px(border.Right)+" "+
				webstyle.Px(border.Bottom)+" "+webstyle.Px(border.Left))
		}
		if colors == driver.AllColors(colors.Top) {
			c.add("border-color", webstyle.Color(colors.Top))
		} else {
			c.add("border-color", webstyle.Color(colors.Top)+" "+webstyle.Color(colors.Right)+" "+
				webstyle.Color(colors.Bottom)+" "+webstyle.Color(colors.Left))
		}
	}
	// A view with a hit slop clips its content in an element of its own
	// (clipWrapperCSS), since clipping on the view would cut the slop.
	if v.kind != driver.KindScroll && vs.Clip && hitSlopCSS(v) == "" {
		c.add("overflow", "hidden")
	}
	// Touches: a view that takes none passes them to what is under it;
	// box-none passes its own but not its children's, which CSS
	// inherits, so its children take theirs back unless a view further
	// out takes or passes them; box-only takes its children's.
	switch pe := v.viewProps().PointerEvents; {
	case pe == driver.PointerEventsNone || pe == driver.PointerEventsBoxNone:
		c.add("pointer-events", "none")
	case parent == nil || v.kind == driver.KindModal:
	case parent.viewProps().PointerEvents == driver.PointerEventsBoxOnly:
		c.add("pointer-events", "none")
	case parent.viewProps().PointerEvents == driver.PointerEventsBoxNone && !parent.covered():
		c.add("pointer-events", "auto")
	}
	return c.String()
}

// hitSlopCSS is where v's hit slop takes presses, around its padding box, or "" when v shows none.
func hitSlopCSS(v *view) string {
	p := v.viewProps()
	if p.HitSlop == (driver.Edges{}) || !v.events.Pressable() || v.kind == driver.KindScroll || v.kind == driver.KindInput ||
		p.PointerEvents == driver.PointerEventsNone || p.PointerEvents == driver.PointerEventsBoxNone {
		return ""
	}
	b, s := v.border(), p.HitSlop
	return "top:" + webstyle.Px(-s.Top-b.Top) + ";right:" + webstyle.Px(-s.Right-b.Right) +
		";bottom:" + webstyle.Px(-s.Bottom-b.Bottom) + ";left:" + webstyle.Px(-s.Left-b.Left) + ";"
}

// clipWrapperCSS is the style of the element that clips v's children in its place while v's own clip would cut its hit slop, or "" when v needs none.
func clipWrapperCSS(v *view) string {
	if !v.viewStyle().Clip || hitSlopCSS(v) == "" {
		return ""
	}
	b := v.border()
	var c css
	c.add("top", webstyle.Px(-b.Top))
	c.add("right", webstyle.Px(-b.Right))
	c.add("bottom", webstyle.Px(-b.Bottom))
	c.add("left", webstyle.Px(-b.Left))
	c.add("width", "auto")
	c.add("height", "auto")
	c.add("border-width", "inherit")
	c.add("overflow", "hidden")
	return c.String()
}

// animatedCSS is what v's animated values and sticky shift draw over its
// style, "" when nothing does.
func animatedCSS(v *view) string {
	vals := v.animated
	if vals.Set == 0 && v.shift == (driver.Point{}) {
		return ""
	}
	vs := vals.Apply(*v.viewStyle())
	var c css
	transform := webstyle.Transform(vs.Transform)
	if v.shift != (driver.Point{}) {
		transform = strings.TrimSpace("translate(" + webstyle.Px(v.shift.X) + ", " + webstyle.Px(v.shift.Y) + ") " + transform)
	}
	if transform == "" {
		transform = "none"
	}
	c.add("transform", transform)
	if vals.Set == 0 {
		return c.String()
	}
	opacity := webstyle.Opacity(vs.Opacity)
	if opacity == "" {
		opacity = "1"
	}
	c.add("opacity", opacity)
	// A bound value moves at once; the view's transition is for its
	// style's changes.
	c.add("transition", "none")
	if bg := webstyle.Fill(vs.Background); bg != "" {
		c.add("background-color", bg)
	}
	if sh := webstyle.Shadow(&vs); sh != "" {
		c.add("box-shadow", sh)
	}
	if vals.Has(driver.PropBorderColor) {
		c.add("border-color", webstyle.Color(vs.BorderColor))
	}
	// A bound color fills every glyph, the runs' too, which inherit the
	// fill color over their own.
	if vals.Has(driver.PropTextColor) {
		c.add("-webkit-text-fill-color", webstyle.Color(vals.TextColor))
	}
	return c.String()
}

// layoutTransitionCSS moves a view's frame as a timed tr says: CSS's
// transition of its box. LayoutSpring runs by physics on the frame clock
// instead (mount.go).
func layoutTransitionCSS(tr *driver.LayoutTransition) string {
	easing := "ease-in-out"
	switch tr.Curve {
	case driver.LayoutLinear:
		easing = "linear"
	case driver.LayoutEaseIn:
		easing = "ease-in"
	case driver.LayoutEaseOut:
		easing = "cubic-bezier(0.2, 0.8, 0.2, 1)"
	case driver.LayoutBezier:
		easing = webstyle.Easing(tr.Bezier)
	}
	delay := max(tr.Delay, 0)
	timing := fmt.Sprintf(" %gms %s %gms", float64(tr.End()-delay)/1e6, easing, float64(delay)/1e6)
	return "left" + timing + ",top" + timing + ",width" + timing + ",height" + timing
}

var maskURLEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\a `)

func maskURLValue(url string) string {
	return `url("` + maskURLEscaper.Replace(url) + `")`
}

func positionAxisCSS(a driver.PositionAxis) string {
	off := a.Resolve(0)
	pct := a.Resolve(100) - off
	switch {
	case off == 0:
		return fmt.Sprintf("%g%%", pct)
	case pct == 0:
		return webstyle.Px(off)
	default:
		return fmt.Sprintf("calc(%g%% + %s)", pct, webstyle.Px(off))
	}
}

// imageInlineCSS builds the inline CSS for an untinted <image> element.
func imageInlineCSS(c *driver.ImageConfig) string {
	var parts []string
	if c.BlurRadius > 0 {
		parts = append(parts, "filter:blur("+webstyle.Px(c.BlurRadius)+")")
	}
	if s := samplingCSS(c.Sampling); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, ";")
}

// imageTintCSS builds the inline CSS for a tinted image view's mask layer,
// painting TintColor through the image's alpha mask so no untinted pixels leak.
func imageTintCSS(v *view, maskURL string) string {
	c := v.image
	if c == nil || v.viewStyle().TintColor == 0 || maskURL == "" {
		return ""
	}
	var out css
	out.add("background-color", webstyle.Color(v.viewStyle().TintColor))
	u := maskURLValue(maskURL)
	out.add("mask-image", u)
	out.add("-webkit-mask-image", u)
	out.add("mask-repeat", "no-repeat")
	out.add("-webkit-mask-repeat", "no-repeat")

	natural := c.Source.Size
	if natural.Width <= 0 || natural.Height <= 0 {
		natural = v.imageNatural
	}
	border := v.border()
	size := v.displayFrame().Size
	box := driver.Size{
		Width:  max(0, size.Width-border.Left-border.Right),
		Height: max(0, size.Height-border.Top-border.Bottom),
	}
	if natural.Width > 0 && natural.Height > 0 && box.Width > 0 && box.Height > 0 {
		fit := c.ResizeMode.Fit(natural, box, c.Position)
		size := webstyle.Px(fit.Size.Width) + " " + webstyle.Px(fit.Size.Height)
		pos := webstyle.Px(fit.Origin.X) + " " + webstyle.Px(fit.Origin.Y)
		out.add("mask-size", size)
		out.add("-webkit-mask-size", size)
		out.add("mask-position", pos)
		out.add("-webkit-mask-position", pos)
	} else {
		size := "cover"
		switch c.ResizeMode {
		case driver.Contain, driver.ScaleDown:
			size = "contain"
		case driver.Stretch:
			size = "100% 100%"
		case driver.Center:
			size = "auto"
		}
		pos := positionAxisCSS(c.Position.X) + " " + positionAxisCSS(c.Position.Y)
		out.add("mask-size", size)
		out.add("-webkit-mask-size", size)
		out.add("mask-position", pos)
		out.add("-webkit-mask-position", pos)
	}
	if c.BlurRadius > 0 {
		out.add("filter", "blur("+webstyle.Px(c.BlurRadius)+")")
	}
	if c.Sampling == driver.ImageSamplingNearest {
		out.add("image-rendering", "pixelated")
	}
	return out.String()
}
