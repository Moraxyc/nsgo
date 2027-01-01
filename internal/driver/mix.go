package driver

import (
	"slices"
	"time"
)

// Backends that draw their own views (Windows, Linux) step a style transition themselves: each frame shows the style MixStyles returns. Apple and the web also use StyleTransition to step composite properties (transform, or box-shadow on the web) when some sub-properties are bound by AnimatedValues while others transition.

// StyleTransition steps a subset of ViewStyle properties on a backend's frame clock from one style to another.
type StyleTransition struct {
	from, to   ViewStyle
	start      time.Duration
	firstFrame bool
	delay      time.Duration
	duration   time.Duration
	curve      Curve
	props      TransitionProperty
}

// StartStyleTransition starts, keeps or retargets a transition over props from prevStyle to nextStyle at now, ignoring differences covered by anim. It returns nil when nextStyle carries no transition for props or no unbound property in props changed.
func StartStyleTransition(prev *StyleTransition, prevStyle, nextStyle ViewStyle, now time.Duration, props TransitionProperty, anim AnimatedValues) *StyleTransition {
	tr := nextStyle.Transition
	if tr.Duration <= 0 || props == 0 {
		return nil
	}
	if tr.Properties != 0 {
		props &= tr.Properties
		if props == 0 {
			return nil
		}
	}
	from := prevStyle
	if prev != nil {
		if now > prev.start {
			prev.firstFrame = false
		}
		done := now-prev.start-prev.delay >= prev.duration
		// Keep an in-flight transition running when its target for props did not change, updating non-props fields on to so At preserves them.
		if prev.props == props && !done {
			if sameTransitionProps(&prev.to, &nextStyle, props, anim) {
				prev.to = nextStyle
				return prev
			}
		}
		if done {
			from = prev.to
		} else {
			from, _ = prev.At(now)
		}
	}
	if sameTransitionProps(&from, &nextStyle, props, anim) {
		return nil
	}
	return &StyleTransition{
		from: from, to: nextStyle, start: now, firstFrame: true,
		delay: tr.Delay, duration: tr.Duration, curve: tr.Easing, props: props,
	}
}

// sameTransitionProps reports whether MixStyles(from, to, 0, props) and
// MixStyles(from, to, 1, props) match after applying anim, without allocating
// intermediate Effects/Shadows slices on the common path.
func sameTransitionProps(from, to *ViewStyle, props TransitionProperty, anim AnimatedValues) bool {
	if *from == *to {
		return true
	}
	if anim.Set != 0 {
		a, b := MixStyles(*from, *to, 0, props), MixStyles(*from, *to, 1, props)
		return sameStyleProps(anim.Apply(a), anim.Apply(b), props)
	}
	if props&TransitionOpacity != 0 && from.Opacity != to.Opacity {
		return false
	}
	if props&TransitionBackground != 0 && !sameMixedColor(from.Background, to.Background) {
		return false
	}
	if props&TransitionTransform != 0 {
		if from.Origin != to.Origin {
			return false
		}
		a, b := &from.Transform, &to.Transform
		if *a != *b {
			if a.TranslateX != b.TranslateX || a.TranslateY != b.TranslateY ||
				normScale(a.Scale) != normScale(b.Scale) ||
				normScale(a.ScaleX) != normScale(b.ScaleX) ||
				normScale(a.ScaleY) != normScale(b.ScaleY) ||
				a.Rotate != b.Rotate || a.RotateX != b.RotateX ||
				a.RotateY != b.RotateY || a.RotateZ != b.RotateZ ||
				a.SkewX != b.SkewX || a.SkewY != b.SkewY ||
				a.Perspective != b.Perspective ||
				normMatrix(a.Then) != normMatrix(b.Then) {
				return false
			}
		}
	}
	if props&TransitionBorder != 0 {
		if from.BorderWidth != to.BorderWidth ||
			!sameMixedColor(from.BorderColor, to.BorderColor) ||
			from.Borders != to.Borders ||
			!sameMixedColor(from.BorderColors.Top, to.BorderColors.Top) ||
			!sameMixedColor(from.BorderColors.Right, to.BorderColors.Right) ||
			!sameMixedColor(from.BorderColors.Bottom, to.BorderColors.Bottom) ||
			!sameMixedColor(from.BorderColors.Left, to.BorderColors.Left) {
			return false
		}
		if from.Corners != (Corners{}) || to.Corners != (Corners{}) {
			big := Size{Width: 1 << 20, Height: 1 << 20}
			if from.Radii(big) != to.Radii(big) {
				return false
			}
		} else if from.CornerRadius != to.CornerRadius {
			return false
		}
		if from.Outline.Width > 0 || to.Outline.Width > 0 {
			if from.Outline.Width != to.Outline.Width ||
				from.Outline.Offset != to.Outline.Offset ||
				!sameMixedColor(from.Outline.Color, to.Outline.Color) {
				return false
			}
		}
	}
	if props&TransitionShadow != 0 {
		if !sameMixedColor(from.ShadowColor, to.ShadowColor) ||
			from.ShadowRadius != to.ShadowRadius ||
			from.ShadowOffset != to.ShadowOffset {
			return false
		}
		if a, b := from.Effects, to.Effects; a != b && a != nil && b != nil && len(a.Shadows) == len(b.Shadows) && len(a.Shadows) > 0 {
			for i := range b.Shadows {
				f, s := &a.Shadows[i], &b.Shadows[i]
				if f.Inset != s.Inset {
					continue
				}
				if f.Offset != s.Offset || f.Blur != s.Blur || f.Spread != s.Spread || !sameMixedColor(f.Color, s.Color) {
					return false
				}
			}
		}
	}
	if props&(TransitionFilter|TransitionClipPath) != 0 && from.Effects != to.Effects && (from.Effects != nil || to.Effects != nil) {
		var fa, fb []Filter
		var ca, cb *ClipPath
		if from.Effects != nil {
			fa, ca = from.Effects.Filters, from.Effects.ClipPath
		}
		if to.Effects != nil {
			fb, cb = to.Effects.Filters, to.Effects.ClipPath
		}
		if props&TransitionFilter != 0 {
			if ra, okA := LoneBlur(fa); okA {
				if rb, okB := LoneBlur(fb); okB && ra != rb {
					return false
				}
			}
		}
		if props&TransitionClipPath != 0 && ca != nil && cb != nil && *ca != *cb {
			if ca.Insets != cb.Insets || ca.Fractions != cb.Fractions ||
				max(ca.Radii.TopLeft, 0) != max(cb.Radii.TopLeft, 0) ||
				max(ca.Radii.TopRight, 0) != max(cb.Radii.TopRight, 0) ||
				max(ca.Radii.BottomRight, 0) != max(cb.Radii.BottomRight, 0) ||
				max(ca.Radii.BottomLeft, 0) != max(cb.Radii.BottomLeft, 0) {
				return false
			}
		}
	}
	return true
}

func sameMixedColor(a, b Color) bool {
	if a == b {
		return true
	}
	return mixColor(a, b, 0) == mixColor(a, b, 1)
}

func normScale(v float32) float32 {
	if v == 0 {
		return 1
	}
	return v
}

func normMatrix(m Matrix3D) Matrix3D {
	if m == (Matrix3D{}) {
		return Identity3D
	}
	return m
}

// Props returns the transition property groups st steps.
func (st *StyleTransition) Props() TransitionProperty { return st.props }

// Deadline returns when st finishes on its current start time.
func (st *StyleTransition) Deadline() time.Duration {
	return st.start + max(st.delay, 0) + max(st.duration, 0)
}

// StepFrame returns the style shown on a display frame at now, shifting st's
// start once if the first display frame arrived after a stall (> 50 ms).
func (st *StyleTransition) StepFrame(now time.Duration) (ViewStyle, bool) {
	if st.firstFrame && now > st.start {
		st.firstFrame = false
		if shift, ok := FirstFrameStall(st.start, now, 0); ok {
			st.start += shift
		}
	}
	return st.At(now)
}

// At returns the style shown at now in real time and whether the transition has finished.
func (st *StyleTransition) At(now time.Duration) (ViewStyle, bool) {
	if now > st.start {
		st.firstFrame = false
	}
	elapsed := now - st.start - st.delay
	if elapsed <= 0 {
		return MixStyles(st.from, st.to, 0, st.props), false
	}
	if elapsed >= st.duration {
		return st.to, true
	}
	t := st.curve.At(float64(elapsed) / float64(st.duration))
	return MixStyles(st.from, st.to, t, st.props), false
}

// sameStyleProps reports whether a and b match on props, comparing Effects.Shadows by value rather than pointer.
func sameStyleProps(a, b ViewStyle, props TransitionProperty) bool {
	if props&TransitionShadow != 0 {
		var sa, sb []BoxShadow
		if a.Effects != nil {
			sa = a.Effects.Shadows
		}
		if b.Effects != nil {
			sb = b.Effects.Shadows
		}
		if !slices.Equal(sa, sb) {
			return false
		}
	}
	var ea, eb Effects
	if a.Effects != nil {
		ea = *a.Effects
	}
	if b.Effects != nil {
		eb = *b.Effects
	}
	if props&TransitionFilter != 0 && !slices.EqualFunc(ea.Filters, eb.Filters, Filter.Equal) {
		return false
	}
	if props&TransitionClipPath != 0 && !ea.ClipPath.Equal(eb.ClipPath) {
		return false
	}
	a.Effects, b.Effects = nil, nil
	return a == b
}

// MixStyles returns the style shown t of the way from from to to, moving
// only the properties props lists and taking to's for the rest.
func MixStyles(from, to ViewStyle, t float64, props TransitionProperty) ViewStyle {
	out := to
	if props&TransitionOpacity != 0 {
		out.Opacity = mixFloat(from.Opacity, to.Opacity, t)
	}
	if props&TransitionBackground != 0 {
		out.Background = mixColor(from.Background, to.Background, t)
	}
	if props&TransitionTransform != 0 {
		a, b := from.Transform, to.Transform
		if a != b {
			out.Transform = Transform{
				TranslateX: mixPoints(a.TranslateX, b.TranslateX, t), TranslateY: mixPoints(a.TranslateY, b.TranslateY, t),
				Scale: mixScale(a.Scale, b.Scale, t), ScaleX: mixScale(a.ScaleX, b.ScaleX, t), ScaleY: mixScale(a.ScaleY, b.ScaleY, t),
				Rotate: mixFloat(a.Rotate, b.Rotate, t), RotateX: mixFloat(a.RotateX, b.RotateX, t), RotateY: mixFloat(a.RotateY, b.RotateY, t),
				RotateZ: mixFloat(a.RotateZ, b.RotateZ, t),
				SkewX:   mixFloat(a.SkewX, b.SkewX, t), SkewY: mixFloat(a.SkewY, b.SkewY, t),
				Perspective: mixDepth(a.Perspective, b.Perspective, t), Then: mixMatrix(a.Then, b.Then, t),
			}
		}
		if from.Origin != to.Origin {
			out.Origin = Point{X: mixPoints(from.Origin.X, to.Origin.X, t), Y: mixPoints(from.Origin.Y, to.Origin.Y, t)}
		}
	}
	if props&TransitionBorder != 0 {
		if from.BorderWidth != to.BorderWidth {
			out.BorderWidth = mixPoints(from.BorderWidth, to.BorderWidth, t)
		}
		if from.BorderColor != to.BorderColor {
			out.BorderColor = mixColor(from.BorderColor, to.BorderColor, t)
		}
		if from.Borders != to.Borders {
			out.Borders = mixEdges(from.Borders, to.Borders, t)
		}
		if from.BorderColors != to.BorderColors {
			out.BorderColors = EdgeColors{Top: mixColor(from.BorderColors.Top, to.BorderColors.Top, t),
				Right:  mixColor(from.BorderColors.Right, to.BorderColors.Right, t),
				Bottom: mixColor(from.BorderColors.Bottom, to.BorderColors.Bottom, t),
				Left:   mixColor(from.BorderColors.Left, to.BorderColors.Left, t)}
		}
		if from.CornerRadius != to.CornerRadius {
			out.CornerRadius = mixPoints(from.CornerRadius, to.CornerRadius, t)
		}
		if from.Corners != (Corners{}) || to.Corners != (Corners{}) {
			a, b := from.Radii(Size{Width: 1 << 20, Height: 1 << 20}), to.Radii(Size{Width: 1 << 20, Height: 1 << 20})
			out.CornerRadius = 0
			out.Corners = Corners{mixPoints(a.TopLeft, b.TopLeft, t), mixPoints(a.TopRight, b.TopRight, t),
				mixPoints(a.BottomRight, b.BottomRight, t), mixPoints(a.BottomLeft, b.BottomLeft, t)}
		}
		if from.Outline.Width > 0 || to.Outline.Width > 0 {
			o := to.Outline
			if o.Width == 0 {
				o = from.Outline
			}
			o.Width = mixPoints(from.Outline.Width, to.Outline.Width, t)
			o.Offset = mixPoints(from.Outline.Offset, to.Outline.Offset, t)
			o.Color = mixColor(from.Outline.Color, to.Outline.Color, t)
			out.Outline = o
		}
	}
	if props&TransitionShadow != 0 {
		if from.ShadowColor != to.ShadowColor {
			out.ShadowColor = mixColor(from.ShadowColor, to.ShadowColor, t)
		}
		if from.ShadowRadius != to.ShadowRadius {
			out.ShadowRadius = mixPoints(from.ShadowRadius, to.ShadowRadius, t)
		}
		if from.ShadowOffset != to.ShadowOffset {
			out.ShadowOffset = Point{X: mixPoints(from.ShadowOffset.X, to.ShadowOffset.X, t),
				Y: mixPoints(from.ShadowOffset.Y, to.ShadowOffset.Y, t)}
		}
		// Box shadows move layer by layer when the layers match.
		if a, b := from.Effects, to.Effects; a != b && a != nil && b != nil && len(a.Shadows) == len(b.Shadows) && len(a.Shadows) > 0 && !slices.Equal(a.Shadows, b.Shadows) {
			var e *Effects
			if len(b.Shadows) <= 2 {
				box := &struct {
					e Effects
					s [2]BoxShadow
				}{e: *b}
				box.e.Shadows = box.s[:len(b.Shadows)]
				e = &box.e
			} else {
				cp := *b
				cp.Shadows = make([]BoxShadow, len(b.Shadows))
				e = &cp
			}
			for i, s := range b.Shadows {
				f := a.Shadows[i]
				if f.Inset != s.Inset {
					e.Shadows[i] = s
					continue
				}
				e.Shadows[i] = BoxShadow{Offset: Point{X: mixPoints(f.Offset.X, s.Offset.X, t), Y: mixPoints(f.Offset.Y, s.Offset.Y, t)},
					Blur: mixPoints(f.Blur, s.Blur, t), Spread: mixPoints(f.Spread, s.Spread, t),
					Color: mixColor(f.Color, s.Color, t), Inset: s.Inset}
			}
			out.Effects = e
		}
	}
	if props&(TransitionFilter|TransitionClipPath) != 0 && (from.Effects != nil || to.Effects != nil) {
		var fa, fb []Filter
		var ca, cb *ClipPath
		if from.Effects != nil {
			fa, ca = from.Effects.Filters, from.Effects.ClipPath
		}
		if out.Effects != nil {
			fb, cb = out.Effects.Filters, out.Effects.ClipPath
		}
		if len(fa) > 0 || len(fb) > 0 || ca != nil || cb != nil {
			nf, nc := fb, cb
			if props&TransitionFilter != 0 {
				nf = MixFilters(fa, fb, t)
			}
			if props&TransitionClipPath != 0 {
				nc = MixClipPaths(ca, cb, t)
			}
			if !slices.EqualFunc(nf, fb, Filter.Equal) || nc != cb {
				var e Effects
				if out.Effects != nil {
					e = *out.Effects
				}
				e.Filters = nf
				e.ClipPath = nc
				if e.Empty() {
					out.Effects = nil
				} else {
					out.Effects = &e
				}
			}
		}
	}
	return out
}

func mixPoints(a, b Points, t float64) Points { return a + (b-a)*Points(t) }

// mixDepth mixes two perspective depths, 0 for none, by their reciprocals,
// which are how strongly they bend a view, as CSS and Core Animation do.
// Mixing the depths themselves would pass near 0 on the way to or from
// none, throwing the view out of shape.
func mixDepth(a, b Points, t float64) Points {
	if a == b || t == 0 {
		return a
	}
	if t == 1 {
		return b
	}
	var from, to float64
	if a > 0 {
		from = 1 / float64(a)
	}
	if b > 0 {
		to = 1 / float64(b)
	}
	bend := from + (to-from)*t
	if bend <= 0 {
		return 0 // a curve overshooting past none
	}
	return Points(1 / bend)
}

func mixFloat(a, b float32, t float64) float32 { return a + (b-a)*float32(t) }

// mixScale mixes two scales, whose zero is unset and so 1: moving to or
// from a style that sets one shrinks or grows from the shown size, not
// from nothing.
func mixScale(a, b float32, t float64) float32 {
	if a == b {
		return a
	}
	if a == 0 {
		a = 1
	}
	if b == 0 {
		b = 1
	}
	return mixFloat(a, b, t)
}

func mixEdges(a, b Edges, t float64) Edges {
	return Edges{Top: mixPoints(a.Top, b.Top, t), Right: mixPoints(a.Right, b.Right, t),
		Bottom: mixPoints(a.Bottom, b.Bottom, t), Left: mixPoints(a.Left, b.Left, t)}
}

// mixColor blends two colors in straight alpha, taking the visible color
// of a transparent end rather than fading through black.
func mixColor(a, b Color, t float64) Color {
	if a == b {
		return a
	}
	if !a.IsDeferred() && !b.IsDeferred() {
		if t == 0 {
			if a&0xff == 0 {
				return 0
			}
			return a
		}
		if t == 1 {
			if b&0xff == 0 {
				return 0
			}
			return b
		}
	}
	return MixColors(a, b, float32(t), ColorSpaceSRGB)
}

// Matrix returns the step's transform for a box of size, around its
// center: translated, turned, then scaled.
func (k Keyframe) Matrix(size Size) Matrix3D {
	t := Transform{
		TranslateX: Points(k.TranslateX) * size.Width,
		TranslateY: Points(k.TranslateY) * size.Height,
		Rotate:     k.Rotate,
		Scale:      k.Scale,
	}
	return t.Matrix(Point{X: size.Width / 2, Y: size.Height / 2})
}

// mixMatrix mixes two Then matrices entry by entry, a zero one standing
// for the identity. That is exact for moves and scales and close for
// small turns; a CSS list's own functions are not matched one by one.
func mixMatrix(a, b Matrix3D, t float64) Matrix3D {
	if a == b {
		return a
	}
	if a == (Matrix3D{}) {
		a = Identity3D
	}
	if b == (Matrix3D{}) {
		b = Identity3D
	}
	var out Matrix3D
	for i := range out {
		out[i] = a[i] + (b[i]-a[i])*t
	}
	return out
}
