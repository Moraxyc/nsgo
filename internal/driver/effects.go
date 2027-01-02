package driver

import (
	"hash/maphash"
	"math"
	"slices"
	"time"
)

// BorderStyle is how a border or an outline is drawn. The zero value is
// solid.
type BorderStyle uint8

const (
	BorderSolid BorderStyle = iota + 1
	// BorderDashed draws dashes three widths long, three apart.
	BorderDashed
	// BorderDotted draws round dots a width across, a width apart.
	BorderDotted
	// BorderNone and BorderHidden draw no border, and layout gives it
	// no width, whatever the widths say.
	BorderNone
	BorderHidden
)

// Dashes returns the dash pattern of a line of width drawn in style, on
// then off, with round caps for dots; ok is false for solid lines.
func (s BorderStyle) Dashes(width Points) (on, off Points, round, ok bool) {
	switch s {
	case BorderDashed:
		return 3 * width, 3 * width, false, true
	case BorderDotted:
		return 0, 2 * width, true, true
	}
	return 0, 0, false, false
}

// BoxShadow is one shadow of a view's box, as one of CSS's box-shadow
// layers: its shape is the box's, grown by Spread, moved by Offset and
// blurred by Blur, CSS's blur radius (twice the Gaussian's standard
// deviation). An inset shadow falls inside the box, over its background,
// from the edges inwards.
type BoxShadow struct {
	Offset Point
	Blur   Points
	Spread Points
	Color  Color
	Inset  bool
}

// Equal reports whether s and o describe the same shadow.
func (s BoxShadow) Equal(o BoxShadow) bool {
	return s == o
}

// WriteHash writes a structural hash of s into h.
func (s BoxShadow) WriteHash(h *maphash.Hash) {
	maphash.WriteComparable(h, s.Offset)
	maphash.WriteComparable(h, s.Blur)
	maphash.WriteComparable(h, s.Spread)
	maphash.WriteComparable(h, s.Color)
	maphash.WriteComparable(h, s.Inset)
}

// Ring returns the shadow Tailwind's ring utilities draw: a solid line
// width wide around the box, outside its border, taking no space.
func Ring(width Points, c Color) BoxShadow { return BoxShadow{Spread: width, Color: c} }

// Outline is a line around a view's border box, outside layout, Offset
// away from it (inside when negative), following its corners.
type Outline struct {
	Width  Points
	Offset Points
	Color  Color
	// Style is solid when 0; none and hidden draw nothing.
	Style BorderStyle
}

// Visible reports whether the outline draws anything.
func (o Outline) Visible() bool {
	return o.Width > 0 && o.Color&0xff != 0 && o.Style != BorderNone && o.Style != BorderHidden
}

// Filter is one of CSS's filter functions. Filters apply in order; the
// constructors in core make them.
type Filter struct {
	Kind FilterKind
	// Amount is the function's argument: the blur's radius in points,
	// hue rotation's degrees, opacity's alpha, otherwise a factor, where
	// 1 leaves brightness, contrast and saturation as they are and gives
	// the full effect of grayscale, invert and sepia.
	Amount float32
	// Shadow is a drop shadow's offset, blur and color.
	Shadow BoxShadow
}

// Equal reports whether f and o describe the same filter.
func (f Filter) Equal(o Filter) bool {
	return f.Kind == o.Kind && f.Amount == o.Amount && f.Shadow.Equal(o.Shadow)
}

// WriteHash writes a structural hash of f into h.
func (f Filter) WriteHash(h *maphash.Hash) {
	maphash.WriteComparable(h, f.Kind)
	maphash.WriteComparable(h, f.Amount)
	f.Shadow.WriteHash(h)
}

// FilterKind is which filter function a Filter is.
type FilterKind uint8

const (
	FilterBlur FilterKind = iota + 1
	FilterBrightness
	FilterContrast
	FilterGrayscale
	FilterHueRotate
	FilterInvert
	FilterOpacity
	FilterSaturate
	FilterSepia
	// FilterDropShadow draws a shadow of what the view draws, in its
	// shape rather than its box's.
	FilterDropShadow
)

// ColorMatrix is a 4×5 color matrix in rows, over unpremultiplied red,
// green, blue and alpha from 0 to 1 and a constant 1, as SVG's
// feColorMatrix.
type ColorMatrix [20]float32

// IdentityColorMatrix changes nothing.
var IdentityColorMatrix = ColorMatrix{1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0}

// Then returns the matrix that applies m, then n.
func (m ColorMatrix) Then(n ColorMatrix) ColorMatrix {
	var out ColorMatrix
	for r := range 4 {
		for c := range 5 {
			var v float32
			for k := range 4 {
				// Rounded before the add, so arm64 cannot fuse the two and the matrix matches amd64's (#6079).
				v += float32(n[r*5+k] * m[k*5+c])
			}
			if c == 4 {
				v += n[r*5+4]
			}
			out[r*5+c] = v
		}
	}
	return out
}

// Matrix returns the color matrix of a color filter, as CSS's Filter
// Effects define them, and false for a blur or a drop shadow.
func (f Filter) Matrix() (ColorMatrix, bool) {
	// The float32 conversions below round each product before the add, so arm64 fuses none into a multiply-add and the matrices match amd64's (#6079).
	a := f.Amount
	rgb := func(r, g, b [3]float32) ColorMatrix {
		return ColorMatrix{r[0], r[1], r[2], 0, 0, g[0], g[1], g[2], 0, 0, b[0], b[1], b[2], 0, 0, 0, 0, 0, 1, 0}
	}
	switch f.Kind {
	case FilterBrightness:
		return rgb([3]float32{a, 0, 0}, [3]float32{0, a, 0}, [3]float32{0, 0, a}), true
	case FilterContrast:
		t := (1 - a) / 2
		return ColorMatrix{a, 0, 0, 0, t, 0, a, 0, 0, t, 0, 0, a, 0, t, 0, 0, 0, 1, 0}, true
	case FilterGrayscale:
		g := 1 - min(max(a, 0), 1)
		return rgb([3]float32{0.2126 + float32(0.7874*g), 0.7152 - float32(0.7152*g), 0.0722 - float32(0.0722*g)},
			[3]float32{0.2126 - float32(0.2126*g), 0.7152 + float32(0.2848*g), 0.0722 - float32(0.0722*g)},
			[3]float32{0.2126 - float32(0.2126*g), 0.7152 - float32(0.7152*g), 0.0722 + float32(0.9278*g)}), true
	case FilterSepia:
		s := 1 - min(max(a, 0), 1)
		return rgb([3]float32{0.393 + float32(0.607*s), 0.769 - float32(0.769*s), 0.189 - float32(0.189*s)},
			[3]float32{0.349 - float32(0.349*s), 0.686 + float32(0.314*s), 0.168 - float32(0.168*s)},
			[3]float32{0.272 - float32(0.272*s), 0.534 - float32(0.534*s), 0.131 + float32(0.869*s)}), true
	case FilterSaturate:
		return rgb([3]float32{0.213 + float32(0.787*a), 0.715 - float32(0.715*a), 0.072 - float32(0.072*a)},
			[3]float32{0.213 - float32(0.213*a), 0.715 + float32(0.285*a), 0.072 - float32(0.072*a)},
			[3]float32{0.213 - float32(0.213*a), 0.715 - float32(0.715*a), 0.072 + float32(0.928*a)}), true
	case FilterHueRotate:
		s64, c64 := math.Sincos(float64(a) * math.Pi / 180)
		s, c := float32(s64), float32(c64)
		return rgb([3]float32{0.213 + float32(c*0.787) - float32(s*0.213), 0.715 - float32(c*0.715) - float32(s*0.715), 0.072 - float32(c*0.072) + float32(s*0.928)},
			[3]float32{0.213 - float32(c*0.213) + float32(s*0.143), 0.715 + float32(c*0.285) + float32(s*0.140), 0.072 - float32(c*0.072) - float32(s*0.283)},
			[3]float32{0.213 - float32(c*0.213) - float32(s*0.787), 0.715 - float32(c*0.715) + float32(s*0.715), 0.072 + float32(c*0.928) + float32(s*0.072)}), true
	case FilterInvert:
		v := min(max(a, 0), 1)
		k := 1 - float32(2*v)
		return ColorMatrix{k, 0, 0, 0, v, 0, k, 0, 0, v, 0, 0, k, 0, v, 0, 0, 0, 1, 0}, true
	case FilterOpacity:
		m := IdentityColorMatrix
		m[18] = min(max(a, 0), 1)
		return m, true
	}
	return ColorMatrix{}, false
}

// SplitFilters returns what platforms that cannot chain filters draw of
// filters: their color filters as one matrix (ok false when there are
// none), the widest blur and the drop shadows.
func SplitFilters(filters []Filter) (m ColorMatrix, ok bool, blur Points, shadows []BoxShadow) {
	m = IdentityColorMatrix
	for _, f := range filters {
		switch f.Kind {
		case FilterBlur:
			blur = max(blur, Points(f.Amount))
		case FilterDropShadow:
			shadows = append(shadows, f.Shadow)
		default:
			if fm, isColor := f.Matrix(); isColor {
				m, ok = m.Then(fm), true
			}
		}
	}
	return m, ok, blur, shadows
}

// BlendMode is how a view's pixels mix with what is drawn behind it, as
// CSS's mix-blend-mode.
type BlendMode uint8

const (
	BlendNormal BlendMode = iota
	BlendMultiply
	BlendScreen
	BlendOverlay
	BlendDarken
	BlendLighten
	BlendColorDodge
	BlendColorBurn
	BlendHardLight
	BlendSoftLight
	BlendDifference
	BlendExclusion
	BlendHue
	BlendSaturation
	BlendColor
	BlendLuminosity
	BlendPlusLighter
	// BlendPlusDarker is a linear burn: the sum of the colors less white.
	BlendPlusDarker
)

var blendNames = [...]string{"normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge",
	"color-burn", "hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color",
	"luminosity", "plus-lighter", "plus-darker"}

// Name returns the blend mode's CSS name.
func (b BlendMode) Name() string {
	if int(b) < len(blendNames) {
		return blendNames[b]
	}
	return blendNames[0]
}

// BackdropMaterial is the system material iOS draws a backdrop blur with, from the thinnest. macOS draws its closest material for one other than BackdropUltraThin, and blurs by the radius for that.
type BackdropMaterial uint8

const (
	BackdropUltraThin BackdropMaterial = iota
	BackdropThin
	BackdropRegular
	BackdropThick
	BackdropChrome
)

// GlassEffect selects the glass material drawn in place of backdrop filters on supported platforms.
type GlassEffect uint8

const (
	GlassNone GlassEffect = iota
	GlassRegular
	GlassClear
)

// Effects are the rarer parts of a view's look. They travel behind a
// pointer, so ViewStyle stays comparable: the core sends the same
// pointer while they stay Equal.
type Effects struct {
	// Shadows are drawn under the box, or inside it over the background
	// when inset; the first on top, as CSS orders them.
	Shadows []BoxShadow
	// Gradients are drawn over the background, under the border, the
	// first on top.
	Gradients []GradientPaint
	// BackgroundClipText draws the background color and gradients only
	// inside the glyphs of a Text view's own text. On non-Text views, the
	// background color and gradients draw nothing rather than clipping onto
	// descendant text.
	BackgroundClipText bool
	// Filters change what the view and its children draw, in order.
	Filters []Filter
	// BackdropFilters change what is behind the view, under its
	// background; platforms draw their blur.
	BackdropFilters []Filter
	// Mask, when set, is drawn as much as its alpha says, backdrop
	// included.
	Mask *GradientPaint
	// ClipPath, when set, cuts the view, what it holds and where the
	// pointer reaches it to a rounded rectangle inside its border box.
	ClipPath *ClipPath
}

// Empty reports whether e has nothing to draw.
func (e *Effects) Empty() bool {
	return e == nil || len(e.Shadows) == 0 && len(e.Gradients) == 0 && !e.BackgroundClipText && len(e.Filters) == 0 &&
		len(e.BackdropFilters) == 0 && e.Mask == nil && e.ClipPath == nil
}

// Equal reports whether e and o draw the same.
func (e *Effects) Equal(o *Effects) bool {
	if e == o {
		return true
	}
	if e.Empty() || o.Empty() {
		return e.Empty() && o.Empty()
	}
	return e.BackgroundClipText == o.BackgroundClipText && slices.EqualFunc(e.Shadows, o.Shadows, BoxShadow.Equal) &&
		slices.EqualFunc(e.Filters, o.Filters, Filter.Equal) &&
		slices.EqualFunc(e.BackdropFilters, o.BackdropFilters, Filter.Equal) && e.Mask.Equal(o.Mask) &&
		e.ClipPath.Equal(o.ClipPath) &&
		slices.EqualFunc(e.Gradients, o.Gradients, func(a, b GradientPaint) bool { return a.Equal(&b) })
}

// BackdropBlur is the blur radius of the backdrop filters, 0 for none.
func (e *Effects) BackdropBlur() Points {
	if e == nil {
		return 0
	}
	var blur Points
	for _, f := range e.BackdropFilters {
		if f.Kind == FilterBlur {
			blur = max(blur, Points(f.Amount))
		}
	}
	return blur
}

// Opacity is a view's opacity from 0 to 1. Its zero value is unset,
// which is opaque; make one with Alpha.
type Opacity struct {
	value float32
	set   bool
}

// Alpha returns an opacity from 0 (invisible) to 1 (opaque).
func Alpha(a float32) Opacity {
	if math.IsNaN(float64(a)) {
		a = 1
	}
	return Opacity{min(max(a, 0), 1), true}
}

// IsSet reports whether the opacity was set explicitly.
func (o Opacity) IsSet() bool { return o.set }

// Value returns the opacity, 1 when unset.
func (o Opacity) Value() float32 {
	if !o.set {
		return 1
	}
	return o.value
}

// Keyframes are a keyframe animation's steps: Tailwind's animate-spin,
// animate-ping, animate-pulse and animate-bounce, or a custom set created
// with CustomKeyframes.
type Keyframes struct {
	builtin uint8
	custom  *customKeyframes
}

type customKeyframes struct {
	stops       []Keyframe
	movesBounds bool
}

var (
	// KeyframesSpin turns the view once a second, for loading indicators.
	KeyframesSpin = Keyframes{builtin: 1}
	// KeyframesPing scales the view to twice its size as it fades out, as
	// a radar ping or a notification badge's halo.
	KeyframesPing = Keyframes{builtin: 2}
	// KeyframesPulse fades the view to half and back every two seconds,
	// for skeleton loaders.
	KeyframesPulse = Keyframes{builtin: 3}
	// KeyframesBounce drops the view a quarter of its height and back.
	KeyframesBounce = Keyframes{builtin: 4}
)

// KeyframeStep is one stop of a custom Keyframes set: at Offset (from 0 to 1
// of each cycle) the view's opacity is multiplied by Opacity (1 when unset;
// use Alpha(0) for transparent), scaled by Scale (1 when 0), turned Rotate
// degrees and moved by TranslateX times its width and TranslateY times its
// height, on top of its own transform. Easing curves the segment to the next
// stop, overriding the KeyframeAnimation's Easing when set.
type KeyframeStep struct {
	Offset     float32
	Opacity    Opacity
	Scale      float32
	Rotate     float32
	TranslateX float32
	TranslateY float32
	Easing     Curve
}

// CustomKeyframes returns a Keyframes set from custom stops. When every stop
// leaves Offset at 0, two or more stops are spread evenly from 0 to 1. Stops
// with explicit offsets are clamped to [0, 1], sorted stably by offset, and
// padded with neutral endpoints (opacity 1, scale 1) at 0 or 1 when missing.
func CustomKeyframes(steps ...KeyframeStep) Keyframes {
	if len(steps) == 0 {
		return Keyframes{}
	}
	finite := func(v, fallback float32) float32 {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return fallback
		}
		return v
	}
	hasOffset := false
	for _, s := range steps {
		if o := finite(s.Offset, 0); o > 0 {
			hasOffset = true
			break
		}
	}
	stops := make([]Keyframe, len(steps))
	for i, s := range steps {
		offset := min(max(finite(s.Offset, 0), 0), 1)
		if !hasOffset && len(steps) > 1 {
			offset = float32(i) / float32(len(steps)-1)
		}
		scale := finite(s.Scale, 1)
		if scale == 0 {
			scale = 1
		}
		stops[i] = Keyframe{
			Offset:     offset,
			Opacity:    s.Opacity.Value(),
			Scale:      scale,
			Rotate:     finite(s.Rotate, 0),
			TranslateX: finite(s.TranslateX, 0),
			TranslateY: finite(s.TranslateY, 0),
			Easing:     sanitizeCurve(s.Easing),
		}
	}
	if hasOffset {
		slices.SortStableFunc(stops, func(a, b Keyframe) int {
			switch {
			case a.Offset < b.Offset:
				return -1
			case a.Offset > b.Offset:
				return 1
			default:
				return 0
			}
		})
	}
	if stops[0].Offset > 0 {
		stops = append([]Keyframe{{Offset: 0, Opacity: 1, Scale: 1}}, stops...)
	}
	if stops[len(stops)-1].Offset < 1 {
		stops = append(stops, Keyframe{Offset: 1, Opacity: 1, Scale: 1})
	}
	movesBounds := false
	for _, k := range stops {
		if k.Scale != 1 || k.Rotate != 0 || k.TranslateX != 0 || k.TranslateY != 0 {
			movesBounds = true
			break
		}
	}
	return Keyframes{custom: &customKeyframes{stops: stops, movesBounds: movesBounds}}
}

// Active reports whether k describes a non-empty keyframe set.
func (k Keyframes) Active() bool {
	return k.builtin != 0 || (k.custom != nil && len(k.custom.stops) > 0)
}

// Equal reports whether k and o describe the same keyframes.
func (k Keyframes) Equal(o Keyframes) bool {
	if k == o {
		return true
	}
	if k.builtin != o.builtin {
		return false
	}
	if k.custom == nil || o.custom == nil {
		return k.custom == nil && o.custom == nil
	}
	return slices.Equal(k.custom.stops, o.custom.stops)
}

// WriteHash writes k's value identity into h without allocating.
func (k Keyframes) WriteHash(h *maphash.Hash) {
	maphash.WriteComparable(h, k.builtin)
	if k.custom == nil {
		maphash.WriteComparable(h, 0)
		return
	}
	maphash.WriteComparable(h, len(k.custom.stops))
	for _, stop := range k.custom.stops {
		maphash.WriteComparable(h, stop)
	}
}

func sanitizeCurve(c Curve) Curve {
	if c == (Curve{}) {
		return Curve{}
	}
	for _, v := range [...]float32{c.X1, c.Y1, c.X2, c.Y2} {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return Curve{}
		}
	}
	c.X1 = min(max(c.X1, 0), 1)
	c.X2 = min(max(c.X2, 0), 1)
	return c
}

// MovesBounds reports whether any step of k changes the view's transform
// (scale, rotation or translation), rather than opacity alone.
func (k Keyframes) MovesBounds() bool {
	if k.custom != nil {
		return k.custom.movesBounds
	}
	return k == KeyframesSpin || k == KeyframesPing || k == KeyframesBounce
}

// KeyframeAnimation runs Keyframes over a view on the platform's frame
// clock, with no work for the engine per frame. Its zero Duration and
// Easing are the keyframes' own (Tailwind's, or 1s linear for custom sets);
// a zero Iterations repeats forever. Fill says what the view shows during
// Delay and after the last iteration: its own style when zero.
type KeyframeAnimation struct {
	Keyframes  Keyframes
	Duration   time.Duration
	Delay      time.Duration
	Easing     Curve
	Iterations int
	// FrameRate is how many times a second the animation updates its view at
	// most; 0 runs at the display's rate. Android, Windows, Linux and watchOS
	// hold it to that. On macOS, iOS and tvOS it is a preference, which Core
	// Animation may ignore while anything uncapped moves beside it. It has no
	// effect in browsers or mini programs.
	FrameRate float64
	Fill      KeyframeFill
}

// KeyframeFill is what a keyframe animation's view shows outside its
// iterations, as CSS's animation-fill-mode.
type KeyframeFill uint8

const (
	// FillNone shows the view's own style during Delay and after the
	// last iteration.
	FillNone KeyframeFill = iota
	// FillForwards keeps the last step after the last iteration.
	FillForwards
	// FillBackwards shows the first step during Delay.
	FillBackwards
	// FillBoth does both.
	FillBoth
)

// Forwards reports whether f keeps the last step after the last
// iteration.
func (f KeyframeFill) Forwards() bool { return f == FillForwards || f == FillBoth }

// Backwards reports whether f shows the first step during Delay.
func (f KeyframeFill) Backwards() bool { return f == FillBackwards || f == FillBoth }

// Active reports whether a runs a keyframe animation.
func (a KeyframeAnimation) Active() bool { return a.Keyframes.Active() }

// KeyframeRate returns a's positive finite frame-rate cap in Hz, or 0 when a
// runs at the display's full rate.
func KeyframeRate(a KeyframeAnimation) float64 {
	if !(a.FrameRate > 0) || math.IsInf(a.FrameRate, 0) {
		return 0
	}
	return a.FrameRate
}

// KeyframePacer paces style keyframe sampling and invalidation on drawn
// backends to KeyframeAnimation.FrameRate, always showing the initial and
// final settled frames of finite animations.
type KeyframePacer struct {
	elapsed   time.Duration
	period    int64
	sampled   bool
	hasPeriod bool
	settled   bool
}

// Reset prepares p for a newly started or restarted keyframe animation so
// immediate paints before the first frame tick sample elapsed = 0 and the
// first tick updates at the current clock time.
func (p *KeyframePacer) Reset() {
	*p = KeyframePacer{sampled: true}
}

// Wake updates p's sampled time when a parked or reduced-motion keyframe
// resumes, leaving hasPeriod clear so the next tick updates too.
func (p *KeyframePacer) Wake(elapsed time.Duration) {
	*p = KeyframePacer{elapsed: max(elapsed, 0), sampled: true}
}

// Step advances p to elapsed since the keyframe animation started, reporting
// whether the view must redraw at elapsed and whether the animation is still
// running.
func (p *KeyframePacer) Step(a KeyframeAnimation, elapsed time.Duration) (due, running bool) {
	if elapsed < 0 {
		elapsed = 0
	}
	_, running = a.At(elapsed)
	rate := KeyframeRate(a)
	if rate == 0 || rate >= 1e6 {
		p.sampled = false
		if !running {
			if p.settled {
				return false, false
			}
			p.settled = true
			return true, false
		}
		p.settled = false
		return true, true
	}
	if !running {
		if p.settled {
			return false, false
		}
		p.elapsed = elapsed
		p.sampled = true
		p.settled = true
		return true, false
	}
	p.settled = false
	var period int64
	delay := max(a.Delay, 0)
	if elapsed < delay {
		period = -1
	} else {
		active := elapsed - delay
		slack := min(0.0005*rate, 0.1)
		period = int64(math.Floor(active.Seconds()*rate + slack))
	}
	if p.hasPeriod && period == p.period {
		return false, true
	}
	p.period = period
	p.hasPeriod = true
	p.elapsed = elapsed
	p.sampled = true
	return true, true
}

// At samples a at p's last paced step when a is rate-capped and p has
// sampled a frame, or at time.Since(start) otherwise.
func (p *KeyframePacer) At(a KeyframeAnimation, start time.Time) (Keyframe, bool) {
	return p.AtElapsed(a, time.Since(start))
}

// AtElapsed samples a at p's last paced step when a is rate-capped and p has
// sampled a frame, or at elapsed otherwise.
func (p *KeyframePacer) AtElapsed(a KeyframeAnimation, elapsed time.Duration) (Keyframe, bool) {
	rate := KeyframeRate(a)
	if rate > 0 && rate < 1e6 && p.sampled {
		return a.At(p.elapsed)
	}
	return a.At(elapsed)
}

// KeyframeGate stops a view's keyframes under reduced motion for backends whose animations the platform runs: when the setting turns off again an endless one resumes, and a finite one is over, at what its fill holds then, instead of playing late.
type KeyframeGate struct {
	// skipped are the keyframes held back, nil for none: every view has a gate, and few ever hold any.
	skipped *KeyframeAnimation
}

// Pass returns the keyframes to run for a style's a, inactive when there are none now.
func (g *KeyframeGate) Pass(a KeyframeAnimation, reduced bool) KeyframeAnimation {
	switch {
	case !a.Active():
		g.skipped = nil
	case reduced:
		if g.skipped == nil || !a.Equal(*g.skipped) {
			held := a // a copy, so that a itself stays off the heap
			g.skipped = &held
		}
		return KeyframeAnimation{}
	case a.Iterations > 0 && g.skipped != nil && a.Equal(*g.skipped):
		if a.Fill.Forwards() {
			// Begun so long ago that it has ended.
			a.Delay = -a.TotalDuration()
			return a
		}
		return KeyframeAnimation{}
	default:
		g.skipped = nil
	}
	return a
}

// TotalDuration returns the total duration of a finite keyframe animation
// (delay plus iterations times cycle duration), or 0 when a is inactive or
// repeats forever (Iterations <= 0).
func (a KeyframeAnimation) TotalDuration() time.Duration {
	if !a.Active() || a.Iterations <= 0 {
		return 0
	}
	cycle, _ := a.Cycle()
	if cycle <= 0 {
		return 0
	}
	delay := max(a.Delay, 0)
	maxSpan := time.Duration(math.MaxInt64) - delay
	if time.Duration(a.Iterations) > maxSpan/cycle {
		return time.Duration(math.MaxInt64)
	}
	return delay + time.Duration(a.Iterations)*cycle
}

// StyleSettleTime returns how long s's transitions and finite keyframe
// animation run (delays included; endless keyframe animations count 0),
// whichever ends last.
func StyleSettleTime(s *ViewStyle) time.Duration {
	if s == nil {
		return 0
	}
	var trDur time.Duration
	if tr := s.Transition; tr.Duration > 0 {
		trDur = max(tr.Delay, 0) + tr.Duration
	}
	return max(trDur, s.Animation.TotalDuration())
}

// Equal reports whether a and o describe the same keyframe animation.
func (a KeyframeAnimation) Equal(o KeyframeAnimation) bool {
	return a.Duration == o.Duration && a.Delay == o.Delay && a.Easing == o.Easing &&
		a.Iterations == o.Iterations && a.FrameRate == o.FrameRate && a.Fill == o.Fill && a.Keyframes.Equal(o.Keyframes)
}

// Keyframe is one step of a keyframe animation: at Offset of each cycle
// the view's opacity is multiplied by Opacity, it is scaled by Scale,
// turned Rotate degrees and moved by TranslateX times its width and
// TranslateY times its height, on top of its own transform, and Easing
// takes it to the next step.
type Keyframe struct {
	Offset     float32
	Opacity    float32
	Scale      float32
	Rotate     float32
	TranslateX float32
	TranslateY float32
	Easing     Curve
}

// Cycle returns a's duration and steps, with their defaults filled in.
func (a KeyframeAnimation) Cycle() (time.Duration, []Keyframe) {
	d := a.Duration
	ease := sanitizeCurve(a.Easing)
	if a.Keyframes.custom != nil && len(a.Keyframes.custom.stops) > 0 {
		d = cmpOr(d, time.Second)
		src := a.Keyframes.custom.stops
		frames := make([]Keyframe, len(src))
		for i, k := range src {
			k.Easing = curveOr(k.Easing, ease)
			frames[i] = k
		}
		return d, frames
	}
	var frames []Keyframe
	still := Keyframe{Opacity: 1, Scale: 1}
	at := func(offset float32, k Keyframe) Keyframe { k.Offset = offset; return k }
	switch a.Keyframes {
	case KeyframesSpin:
		d = cmpOr(d, time.Second)
		end := still
		end.Rotate = 360
		frames = []Keyframe{at(0, still), at(1, end)}
	case KeyframesPing:
		d = cmpOr(d, time.Second)
		ease = curveOr(ease, Curve{0, 0, 0.2, 1})
		out := Keyframe{Opacity: 0, Scale: 2}
		frames = []Keyframe{at(0, still), at(0.75, out), at(1, out)}
	case KeyframesPulse:
		d = cmpOr(d, 2*time.Second)
		ease = curveOr(ease, Curve{0.4, 0, 0.6, 1})
		half := still
		half.Opacity = 0.5
		frames = []Keyframe{at(0, still), at(0.5, half), at(1, still)}
	case KeyframesBounce:
		d = cmpOr(d, time.Second)
		up := still
		up.TranslateY = -0.25
		// Falling speeds up and rising slows down, whatever Easing says.
		up.Easing = Curve{0.8, 0, 1, 1}
		down := still
		down.Easing = Curve{0, 0, 0.2, 1}
		return d, []Keyframe{at(0, up), at(0.5, down), at(1, up)}
	default:
		return 0, nil
	}
	for i := range frames {
		frames[i].Easing = ease
	}
	return d, frames
}

func cmpOr(d, or time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return or
}

func curveOr(c, or Curve) Curve {
	if c != (Curve{}) {
		return c
	}
	return or
}

// restKeyframe is the step that leaves a view as its own style has it.
var restKeyframe = Keyframe{Opacity: 1, Scale: 1}

// At returns the step a's view is at t into its run (Delay included),
// and false once it has finished. During Delay and after the last
// iteration the step is what Fill says: the first or the last, or one
// that leaves the view as it is.
func (a KeyframeAnimation) At(t time.Duration) (Keyframe, bool) {
	d, frames := a.Cycle()
	if d <= 0 || len(frames) == 0 {
		return restKeyframe, false
	}
	t -= a.Delay
	if t < 0 {
		if a.Fill.Backwards() {
			return frames[0], true
		}
		return restKeyframe, true
	}
	cycle := int(t / d)
	if a.Iterations > 0 && cycle >= a.Iterations {
		if a.Fill.Forwards() {
			return frames[len(frames)-1], false
		}
		return restKeyframe, false
	}
	x := float32(t%d) / float32(d)
	for i := 1; i < len(frames); i++ {
		a, b := frames[i-1], frames[i]
		if x > b.Offset {
			continue
		}
		f := float32(1)
		if b.Offset > a.Offset {
			f = float32(a.Easing.At(float64((x - a.Offset) / (b.Offset - a.Offset))))
		}
		lerp := func(p, q float32) float32 { return p + float32((q-p)*f) }
		return Keyframe{Offset: x, Opacity: lerp(a.Opacity, b.Opacity), Scale: lerp(a.Scale, b.Scale),
			Rotate: lerp(a.Rotate, b.Rotate), TranslateX: lerp(a.TranslateX, b.TranslateX),
			TranslateY: lerp(a.TranslateY, b.TranslateY)}, true
	}
	return frames[len(frames)-1], true
}
