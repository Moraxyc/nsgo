package driver

import (
	"math"
	"testing"
	"time"
)

func segmentEnd(s Segment) [2]float64 {
	if s.Kind == SegmentCubic {
		return s.P[2]
	}
	return s.P[0]
}

func near(a, b [2]float64) bool { return math.Abs(a[0]-b[0]) < 1e-4 && math.Abs(a[1]-b[1]) < 1e-4 }

func TestCircularCornersAreQuarterCircles(t *testing.T) {
	v := RoundedRect(nil, 0, 0, 100, 60, AllCorners(10), false, false)
	// Move, then per corner a line and one arc, then close.
	if len(v) != 1+1+3*2+1 {
		t.Fatalf("%d segments", len(v))
	}
	if !near(segmentEnd(v[0]), [2]float64{90, 0}) || !near(segmentEnd(v[1]), [2]float64{100, 10}) {
		t.Fatalf("first corner = %v %v", v[0], v[1])
	}
	// The standard quarter circle's handles are 0.5523 r long.
	if c := v[1].P[0]; math.Abs(c[0]-(90+5.5228475)) > 1e-4 || math.Abs(c[1]) > 1e-6 {
		t.Errorf("handle = %v", c)
	}
}

func TestContinuousCornersSpreadAlongTheEdges(t *testing.T) {
	v := RoundedRect(nil, 0, 0, 100, 60, AllCorners(10), true, false)
	// The curve starts 1.6 r before the corner and ends 1.6 r after it.
	if !near(segmentEnd(v[0]), [2]float64{84, 0}) || !near(segmentEnd(v[3]), [2]float64{100, 16}) {
		t.Fatalf("corner from %v to %v", segmentEnd(v[0]), segmentEnd(v[3]))
	}
	// Its first handle lies on the edge, so the edge flows into it.
	if v[1].P[0][1] != 0 || v[3].P[1][0] != 100 {
		t.Errorf("handles leave the edges: %v, %v", v[1].P, v[3].P)
	}
	// A pill has no room to spread: its ends stay circular.
	pill := RoundedRect(nil, 0, 0, 100, 60, AllCorners(30), true, false)
	circle := RoundedRect(nil, 0, 0, 100, 60, AllCorners(30), false, false)
	if len(pill) != len(circle) {
		t.Fatalf("pill has %d segments, circle %d", len(pill), len(circle))
	}
	for i := range pill {
		for j := range 3 {
			if !near(pill[i].P[j], circle[i].P[j]) {
				t.Fatalf("segment %d differs: %v, %v", i, pill[i], circle[i])
			}
		}
	}
}

func TestReversedOutlinesAndFittedCorners(t *testing.T) {
	v := RoundedRect(nil, 0, 0, 100, 60, Corners{TopLeft: 10}, false, true)
	want := [][2]float64{{10, 0}, {0, 10}, {0, 60}, {100, 60}, {100, 0}}
	for i, w := range want {
		if !near(segmentEnd(v[i]), w) {
			t.Fatalf("segment %d ends at %v, want %v", i, segmentEnd(v[i]), w)
		}
	}
	if c := (Corners{TopLeft: 80, TopRight: 80}).Fit(Size{Width: 100, Height: 200}); c.TopLeft != 50 || c.TopRight != 50 {
		t.Errorf("fit = %+v, want both halved to the width", c)
	}
}

func TestLinearGradientLineReachesTheCorners(t *testing.T) {
	g := Gradient{Angle: 90, Stops: []ColorStop{{Color: RGB(0xff0000)}, {Color: RGB(0x0000ff)}}, Space: ColorSpaceSRGB}
	p, ok := g.Paint(Size{Width: 200, Height: 100})
	if !ok || p.X0 != 0 || p.X1 != 1 || p.Y0 != 0.5 || p.Y1 != 0.5 {
		t.Fatalf("to the right: %+v", p)
	}
	if len(p.Stops) != 2 || p.Stops[0] != (GradientStop{0, RGB(0xff0000)}) || p.Stops[1] != (GradientStop{1, RGB(0x0000ff)}) {
		t.Errorf("stops = %v", p.Stops)
	}
	// 45 degrees on a square: the line runs corner to corner.
	g.Angle = 45
	p, _ = g.Paint(Size{Width: 100, Height: 100})
	if math.Abs(float64(p.X0)) > 1e-5 || math.Abs(float64(p.Y0-1)) > 1e-5 || math.Abs(float64(p.X1-1)) > 1e-5 {
		t.Errorf("45 degrees: %+v", p)
	}
	// To a corner, the line is perpendicular to the other diagonal.
	g.ToCorner = ToTopRight
	p, _ = g.Paint(Size{Width: 200, Height: 100})
	dx, dy := float64(p.X1-p.X0)*200, float64(p.Y1-p.Y0)*100
	if dot := dx*200 + dy*100; math.Abs(dot) > 1e-2 {
		t.Errorf("to top right is not perpendicular to the diagonal: %v, %v", dx, dy)
	}
}

func TestStopsResolveAsCSS(t *testing.T) {
	red, green, blue := RGB(0xff0000), RGB(0x00ff00), RGB(0x0000ff)
	g := Gradient{Angle: 180, Space: ColorSpaceSRGB, Stops: []ColorStop{
		{Color: red}, {Color: green, At: Pt(50)}, {Color: blue, At: Pct(25)}}}
	p, _ := g.Paint(Size{Width: 100, Height: 100})
	// 50 points of a 100 point line is half; the blue stop before it
	// moves up to it.
	if got := []float32{p.Stops[0].Offset, p.Stops[1].Offset, p.Stops[2].Offset}; got[1] != 0.5 || got[2] != 0.5 {
		t.Errorf("offsets = %v", got)
	}
	// Repeating stripes lay out their copies over the whole line.
	g = Gradient{Angle: 180, Repeating: true, Space: ColorSpaceSRGB, Stops: []ColorStop{
		{Color: red, At: Pct(0)}, {Color: red, At: Pct(10)}, {Color: blue, At: Pct(10)}, {Color: blue, At: Pct(20)}}}
	p, _ = g.Paint(Size{Width: 100, Height: 100})
	if n := len(p.Stops); n < 20 || p.Stops[n-1].Offset != 1 {
		t.Errorf("%d stops, last at %v", n, p.Stops[n-1].Offset)
	}
	// Radial stops past the ending shape grow it.
	g = Gradient{Kind: GradientRadial, Circle: true, Extent: ExtentClosestSide, Space: ColorSpaceSRGB,
		Stops: []ColorStop{{Color: red}, {Color: blue, At: Pct(200)}}}
	p, _ = g.Paint(Size{Width: 100, Height: 100})
	// Its 200% reaches past the box, so it is cut at the corners, where
	// the color is halfway between.
	if math.Abs(float64(p.RX)-math.Sqrt2/2) > 1e-5 || p.Stops[1].Offset != 1 || p.Stops[1].Color == RGB(0x0000ff) {
		t.Errorf("radial = %+v", p)
	}
}

func TestOklabMixesWithoutGrey(t *testing.T) {
	blue, yellow := RGB(0x0000ff), RGB(0xffff00)
	srgb := MixColors(blue, yellow, 0.5, ColorSpaceSRGB)
	if srgb != RGB(0x808080) {
		t.Fatalf("sRGB middle = %08x", srgb)
	}
	lab := MixColors(blue, yellow, 0.5, ColorSpaceOklab)
	r, g, b, _ := lab.Components()
	if spread := max(r, g, b) - min(r, g, b); spread < 0.05 {
		t.Errorf("Oklab middle %08x is grey", lab)
	}
	// Sampled stops follow the curve.
	p, _ := (&Gradient{Angle: 90, Stops: []ColorStop{{Color: blue}, {Color: yellow}}}).Paint(Size{Width: 10, Height: 10})
	if len(p.Stops) < 4 {
		t.Errorf("Oklab gradient sampled into %d stops", len(p.Stops))
	}
	// A transparent end takes the other's color, premultiplied.
	if c := MixColors(0, RGB(0xff0000), 0.5, ColorSpaceSRGB); c != RGBA(0xff0000, 0.5) {
		t.Errorf("transparent to red = %08x", c)
	}
}

func TestColorMatrices(t *testing.T) {
	apply := func(m ColorMatrix, r, g, b float32) [3]float32 {
		return [3]float32{m[0]*r + m[1]*g + m[2]*b + m[4], m[5]*r + m[6]*g + m[7]*b + m[9], m[10]*r + m[11]*g + m[12]*b + m[14]}
	}
	m, _ := Filter{Kind: FilterGrayscale, Amount: 1}.Matrix()
	if c := apply(m, 1, 0, 0); math.Abs(float64(c[0]-0.2126)) > 1e-4 || c[0] != c[1] || c[1] != c[2] {
		t.Errorf("grey red = %v", c)
	}
	m, _ = Filter{Kind: FilterInvert, Amount: 1}.Matrix()
	if c := apply(m, 1, 0.25, 0); c != [3]float32{0, 0.75, 1} {
		t.Errorf("inverted = %v", c)
	}
	m, ok, blur, shadows := SplitFilters([]Filter{{Kind: FilterBrightness, Amount: 2}, {Kind: FilterBlur, Amount: 4},
		{Kind: FilterBrightness, Amount: 0.25}, {Kind: FilterDropShadow, Shadow: BoxShadow{Blur: 3}}})
	if !ok || blur != 4 || len(shadows) != 1 || math.Abs(float64(m[0]-0.5)) > 1e-6 {
		t.Errorf("split = %v %v %v %v", m, ok, blur, shadows)
	}
}

func TestKeyframesRunTheirCycles(t *testing.T) {
	spin := KeyframeAnimation{Keyframes: KeyframesSpin}
	if k, ok := spin.At(250 * time.Millisecond); !ok || math.Abs(float64(k.Rotate-90)) > 1e-3 {
		t.Errorf("spin at a quarter = %+v", k)
	}
	if k, _ := spin.At(10*time.Second + 500*time.Millisecond); math.Abs(float64(k.Rotate-180)) > 1e-3 {
		t.Errorf("spin repeats: %+v", k)
	}
	ping := KeyframeAnimation{Keyframes: KeyframesPing, Iterations: 1}
	if k, ok := ping.At(900 * time.Millisecond); !ok || k.Opacity != 0 || k.Scale != 2 {
		t.Errorf("ping past three quarters = %+v", k)
	}
	if _, ok := ping.At(2 * time.Second); ok {
		t.Error("ping runs past its one iteration")
	}
	bounce := KeyframeAnimation{Keyframes: KeyframesBounce}
	if k, _ := bounce.At(0); k.TranslateY != -0.25 {
		t.Errorf("bounce starts at %+v", k)
	}
	r30 := KeyframeAnimation{Keyframes: KeyframesPing, FrameRate: 30}
	r60 := KeyframeAnimation{Keyframes: KeyframesPing, FrameRate: 60}
	if !r30.Equal(KeyframeAnimation{Keyframes: KeyframesPing, FrameRate: 30}) {
		t.Error("equal FrameRate animations reported unequal")
	}
	if r30.Equal(r60) || r30.Equal(KeyframeAnimation{Keyframes: KeyframesPing}) {
		t.Error("different FrameRate animations reported equal")
	}
}

func TestCustomKeyframesCycleAtAndNormalize(t *testing.T) {
	// Recording dot pulsing opacity 1 -> 0.35 -> 1 over 1.2 s.
	pulse := KeyframeAnimation{
		Keyframes: CustomKeyframes(
			KeyframeStep{Offset: 0, Opacity: Alpha(1)},
			KeyframeStep{Offset: 0.5, Opacity: Alpha(0.35)},
			KeyframeStep{Offset: 1, Opacity: Alpha(1)},
		),
		Duration: 1200 * time.Millisecond,
	}
	if !pulse.Active() {
		t.Fatal("custom pulse animation reported inactive")
	}
	if pulse.Keyframes.MovesBounds() {
		t.Fatal("opacity-only custom keyframes reported MovesBounds = true")
	}
	d, frames := pulse.Cycle()
	if d != 1200*time.Millisecond || len(frames) != 3 {
		t.Fatalf("Cycle() = (%v, len %d), want (1.2s, 3)", d, len(frames))
	}
	if frames[0].Opacity != 1 || frames[0].Scale != 1 ||
		math.Abs(float64(frames[1].Opacity-0.35)) > 1e-6 || frames[1].Scale != 1 ||
		frames[2].Opacity != 1 || frames[2].Scale != 1 {
		t.Fatalf("Cycle() frames = %+v", frames)
	}
	for _, tc := range []struct {
		t    time.Duration
		want float32
	}{
		{0, 1},
		{300 * time.Millisecond, 0.675},
		{600 * time.Millisecond, 0.35},
		{900 * time.Millisecond, 0.675},
		{1200 * time.Millisecond, 1},
		{1800 * time.Millisecond, 0.35},
	} {
		k, running := pulse.At(tc.t)
		if !running || math.Abs(float64(k.Opacity-tc.want)) > 1e-5 || k.Scale != 1 {
			t.Errorf("pulse.At(%v) = (%+v, %v), want opacity %g, running true", tc.t, k, running, tc.want)
		}
	}

	// Countdown digit popping in from scale 1.3 and opacity 0 over 300 ms, once, with easing.
	pop := KeyframeAnimation{
		Keyframes: CustomKeyframes(
			KeyframeStep{Offset: 0, Opacity: Alpha(0), Scale: 1.3},
			KeyframeStep{Offset: 1, Opacity: Alpha(1), Scale: 1},
		),
		Duration:   300 * time.Millisecond,
		Easing:     EaseOut,
		Iterations: 1,
	}
	if !pop.Keyframes.MovesBounds() {
		t.Fatal("scale custom keyframes reported MovesBounds = false")
	}
	if k, running := pop.At(0); !running || k.Opacity != 0 || math.Abs(float64(k.Scale-1.3)) > 1e-6 {
		t.Errorf("pop.At(0) = (%+v, %v)", k, running)
	}
	if k, running := pop.At(150 * time.Millisecond); !running || k.Opacity <= 0.5 || k.Scale >= 1.15 {
		t.Errorf("pop.At(150ms) with EaseOut = (%+v, %v), want eased progress > 0.5", k, running)
	}
	if k, running := pop.At(300 * time.Millisecond); running || k.Opacity != 1 || k.Scale != 1 {
		t.Errorf("pop.At(300ms) = (%+v, %v), want final stop and running false", k, running)
	}

	// TranslateX, TranslateY, Rotate, Scale, and per-step easing overriding animation easing.
	slide := KeyframeAnimation{
		Keyframes: CustomKeyframes(
			KeyframeStep{Offset: 0, TranslateX: -0.5, TranslateY: 0.25, Rotate: -90, Scale: 0.5, Easing: Curve{0.8, 0, 1, 1}},
			KeyframeStep{Offset: 1},
		),
		Duration: time.Second,
		Easing:   EaseOut,
	}
	_, slideFrames := slide.Cycle()
	if slideFrames[0].Easing != (Curve{0.8, 0, 1, 1}) || slideFrames[1].Easing != EaseOut {
		t.Errorf("per-step easing = %v, %v", slideFrames[0].Easing, slideFrames[1].Easing)
	}
	m := slideFrames[0].Matrix(Size{Width: 100, Height: 40})
	// Center (50, 20) translates by (-50, +10) to (0, 30) around center.
	if cx, cy := m.Apply(50, 20); math.Abs(cx-0) > 1e-5 || math.Abs(cy-30) > 1e-5 {
		t.Errorf("Matrix center = (%v, %v), want (0, 30)", cx, cy)
	}

	// Normalization: omitted offsets spread evenly, missing endpoints pad with neutral stops, out-of-order sorts.
	even := KeyframeAnimation{Keyframes: CustomKeyframes(
		KeyframeStep{Opacity: Alpha(1)},
		KeyframeStep{Opacity: Alpha(0.2)},
		KeyframeStep{Opacity: Alpha(0.8)},
	)}
	d, evenFrames := even.Cycle()
	if d != time.Second || len(evenFrames) != 3 || evenFrames[0].Offset != 0 || evenFrames[1].Offset != 0.5 || evenFrames[2].Offset != 1 {
		t.Errorf("even spread = (%v, %+v)", d, evenFrames)
	}

	midOnly := KeyframeAnimation{Keyframes: CustomKeyframes(KeyframeStep{Offset: 0.5, Opacity: Alpha(0.35)})}
	_, midFrames := midOnly.Cycle()
	if len(midFrames) != 3 || midFrames[0].Offset != 0 || midFrames[0].Opacity != 1 ||
		midFrames[1].Offset != 0.5 || math.Abs(float64(midFrames[1].Opacity-0.35)) > 1e-6 ||
		midFrames[2].Offset != 1 || midFrames[2].Opacity != 1 {
		t.Errorf("middle-only padding = %+v", midFrames)
	}

	unsorted := KeyframeAnimation{Keyframes: CustomKeyframes(
		KeyframeStep{Offset: 1.5, Opacity: Alpha(0.9)},
		KeyframeStep{Offset: -0.2, Opacity: Alpha(0.1)},
		KeyframeStep{Offset: 0.4, Opacity: Alpha(0.4)},
	)}
	_, sortedFrames := unsorted.Cycle()
	if len(sortedFrames) != 3 || sortedFrames[0].Offset != 0 || math.Abs(float64(sortedFrames[0].Opacity-0.1)) > 1e-6 ||
		math.Abs(float64(sortedFrames[1].Offset-0.4)) > 1e-6 || sortedFrames[2].Offset != 1 || math.Abs(float64(sortedFrames[2].Opacity-0.9)) > 1e-6 {
		t.Errorf("clamped/sorted = %+v", sortedFrames)
	}

	if CustomKeyframes().Active() {
		t.Error("empty CustomKeyframes() reported active")
	}

	// Value equality across separately constructed custom sets.
	pulse2 := KeyframeAnimation{
		Keyframes: CustomKeyframes(
			KeyframeStep{Offset: 0, Opacity: Alpha(1)},
			KeyframeStep{Offset: 0.5, Opacity: Alpha(0.35)},
			KeyframeStep{Offset: 1, Opacity: Alpha(1)},
		),
		Duration: 1200 * time.Millisecond,
	}
	if !pulse.Equal(pulse2) {
		t.Error("equal custom KeyframeAnimations reported not Equal")
	}
	pulse3 := pulse2
	pulse3.Keyframes = CustomKeyframes(
		KeyframeStep{Offset: 0, Opacity: Alpha(1)},
		KeyframeStep{Offset: 0.5, Opacity: Alpha(0.5)},
		KeyframeStep{Offset: 1, Opacity: Alpha(1)},
	)
	if pulse.Equal(pulse3) {
		t.Error("different custom KeyframeAnimations reported Equal")
	}

	// Sanitize invalid per-step and animation-level easing curves (NaN/Inf -> linear, X1/X2 clamped to [0, 1]).
	badCurve := KeyframeAnimation{
		Keyframes: CustomKeyframes(
			KeyframeStep{Offset: 0, Opacity: Alpha(0), Easing: Curve{X1: -0.5, Y1: -0.2, X2: 1.4, Y2: 1.3}},
			KeyframeStep{Offset: 0.5, Opacity: Alpha(0.5), Easing: Curve{X1: float32(math.NaN()), Y1: 0, X2: 1, Y2: 1}},
			KeyframeStep{Offset: 1, Opacity: Alpha(1)},
		),
		Easing: Curve{X1: -1, Y1: 0.2, X2: 2, Y2: 0.8},
	}
	_, badFrames := badCurve.Cycle()
	if badFrames[0].Easing != (Curve{X1: 0, Y1: -0.2, X2: 1, Y2: 1.3}) {
		t.Errorf("clamped easing = %+v, want {0 -0.2 1 1.3}", badFrames[0].Easing)
	}
	if badFrames[1].Easing != (Curve{X1: 0, Y1: 0.2, X2: 1, Y2: 0.8}) {
		t.Errorf("NaN step easing fallback = %+v, want sanitized animation easing {0 0.2 1 0.8}", badFrames[1].Easing)
	}
	nanAnimCurve := KeyframeAnimation{
		Keyframes: CustomKeyframes(
			KeyframeStep{Offset: 0, Opacity: Alpha(0)},
			KeyframeStep{Offset: 1, Opacity: Alpha(1)},
		),
		Easing: Curve{X1: float32(math.Inf(1)), Y1: 0, X2: 1, Y2: 1},
	}
	if _, frames := nanAnimCurve.Cycle(); frames[0].Easing != (Curve{}) {
		t.Errorf("Inf animation easing = %+v, want linear Curve{}", frames[0].Easing)
	}

	// Duplicate offsets at 0 take the later stop at t=0, matching Android Keyframes.apply.
	dupZero := KeyframeAnimation{
		Keyframes: CustomKeyframes(
			KeyframeStep{Offset: 0, Opacity: Alpha(0.1)},
			KeyframeStep{Offset: 0, Opacity: Alpha(0.5)},
			KeyframeStep{Offset: 1, Opacity: Alpha(1)},
		),
		Duration: time.Second,
	}
	if k, running := dupZero.At(0); !running || math.Abs(float64(k.Opacity-0.5)) > 1e-6 {
		t.Errorf("dupZero.At(0) = (%+v, %v), want opacity 0.5", k, running)
	}
}

func TestTransformMatrices(t *testing.T) {
	m := Transform{Rotate: 90}.Matrix(Point{X: 50, Y: 50})
	if x, y := m.Apply(100, 50); math.Abs(x-50) > 1e-9 || math.Abs(y-100) > 1e-9 {
		t.Errorf("rotated (100, 50) = %v, %v; want (50, 100), clockwise around the center", x, y)
	}
	if _, _, _, _, _, _, ok := m.Affine(); !ok {
		t.Error("a rotation in the plane is not affine")
	}
	tilt := Transform{RotateY: 30, Perspective: 400}.Matrix(Point{X: 50, Y: 50})
	if _, _, _, _, _, _, ok := tilt.Affine(); ok {
		t.Error("a rotation out of the plane with perspective is affine")
	}
	flat := Transform{Rotate: 30, ScaleX: 2, TranslateX: 5}.Matrix(Point{X: 50, Y: 50})
	inv, ok := flat.Invert()
	if x, y := inv.Apply(flat.Apply(10, 20)); !ok || math.Abs(x-10) > 1e-6 || math.Abs(y-20) > 1e-6 {
		t.Errorf("inverse maps back to %v, %v", x, y)
	}
	skew := Transform{SkewX: 45}.Matrix(Point{})
	if x, _ := skew.Apply(0, 10); math.Abs(x-10) > 1e-9 {
		t.Errorf("skewed x = %v", x)
	}
}

func TestMixStylesFadeThroughTheVisibleColor(t *testing.T) {
	// A transparent start takes the target's hue, so it does not pass
	// through black.
	got := MixStyles(ViewStyle{Background: RGBA(0xff0000, 0)}, ViewStyle{Background: RGBA(0x0000ff, 1)}, 0.5,
		TransitionBackground).Background
	if got != RGBA(0x0000ff, 0.5) {
		t.Fatalf("mix = %08x", got)
	}
	shadow := func(blur Points) *Effects { return &Effects{Shadows: []BoxShadow{{Blur: blur, Color: RGB(0)}}} }
	mid := MixStyles(ViewStyle{Effects: shadow(0)}, ViewStyle{Effects: shadow(10)}, 0.5, TransitionShadow)
	if mid.Effects.Shadows[0].Blur != 5 {
		t.Errorf("box shadow blur = %v halfway", mid.Effects.Shadows[0].Blur)
	}
}

// TestMixStylesScalesFromUnsetAsOne moves a view that sets no scale to one
// that does, as a button's pressed style: the transition shrinks it from
// its shown size, not from nothing.
func TestMixStylesScalesFromUnsetAsOne(t *testing.T) {
	from, to := ViewStyle{}, ViewStyle{Transform: Transform{Scale: 0.97, ScaleX: 0.5}}
	mid := MixStyles(from, to, 0.5, TransitionTransform)
	if sx, sy := mid.Transform.Scales(); sx != 0.75 || sy != 0.985 {
		t.Fatalf("halfway scales = %v, %v; want 0.75, 0.985", sx, sy)
	}
	// And one that stops setting a scale grows back to its shown size.
	mid = MixStyles(to, ViewStyle{}, 0.5, TransitionTransform)
	if sx, sy := mid.Transform.Scales(); sx != 0.75 || sy != 0.985 {
		t.Fatalf("halfway scales back = %v, %v; want 0.75, 0.985", sx, sy)
	}
	// Two styles that set none keep none.
	if got := MixStyles(from, from, 0.5, TransitionTransform).Transform; got.Scale != 0 || got.ScaleX != 0 || got.ScaleY != 0 {
		t.Fatalf("unset scales = %+v", got)
	}
}

func TestStyleTransitionBesideBoundAnimatedProps(t *testing.T) {
	tr := Transition{Duration: 200 * time.Millisecond, Delay: 50 * time.Millisecond}
	anim := AnimatedValues{Set: 1 << PropTranslateX, TranslateX: 40}

	// Only the bound TranslateX changed: no transition needed.
	from := ViewStyle{Opacity: 1, Transform: Transform{TranslateX: 0, Scale: 1}, Transition: tr}
	onlyBound := ViewStyle{Opacity: 1, Transform: Transform{TranslateX: 99, Scale: 1}, Transition: tr}
	if got := StartStyleTransition(nil, from, onlyBound, 0, TransitionTransform, anim); got != nil {
		t.Fatal("a change only to a bound transform property started a StyleTransition")
	}

	// Unbound Scale changed alongside bound TranslateX: interpolates after Delay.
	scaled := ViewStyle{Opacity: 1, Transform: Transform{TranslateX: 99, Scale: 0.5}, Transition: tr}
	st := StartStyleTransition(nil, from, scaled, 0, TransitionTransform, anim)
	if st == nil {
		t.Fatal("unbound Scale change did not start a StyleTransition")
	}
	if at, done := st.At(25 * time.Millisecond); done || at.Transform.Scale != 1 {
		t.Fatalf("during delay: scale=%v done=%v, want 1 false", at.Transform.Scale, done)
	}
	if at, done := st.At(150 * time.Millisecond); done || math.Abs(float64(at.Transform.Scale-0.75)) > 1e-4 {
		t.Fatalf("halfway: scale=%v done=%v, want 0.75 false", at.Transform.Scale, done)
	}
	// An unrelated Opacity change keeps the in-flight transition without resetting its start time, while updating non-transform fields on to.
	faded := scaled
	faded.Opacity = 0.2
	kept := StartStyleTransition(st, scaled, faded, 150*time.Millisecond, TransitionTransform, anim)
	if kept != st {
		t.Fatal("unrelated Opacity change restarted the in-flight transform StyleTransition")
	}
	if at, done := kept.At(150 * time.Millisecond); done || at.Opacity != 0.2 || math.Abs(float64(at.Transform.Scale-0.75)) > 1e-4 {
		t.Fatalf("kept halfway: opacity=%v scale=%v done=%v, want 0.2 0.75 false", at.Opacity, at.Transform.Scale, done)
	}
	// Retargeting mid-flight starts from the shown 0.75.
	back := from
	back.Opacity = 0.2
	retargeted := StartStyleTransition(kept, faded, back, 150*time.Millisecond, TransitionTransform, anim)
	if retargeted == nil || retargeted == kept {
		t.Fatal("retargeting did not start a new StyleTransition")
	}
	if at, done := retargeted.At(150 * time.Millisecond); done || math.Abs(float64(at.Transform.Scale-0.75)) > 1e-4 {
		t.Fatalf("retargeted start: scale=%v done=%v, want 0.75 false", at.Transform.Scale, done)
	}
	if at, done := retargeted.At(400 * time.Millisecond); !done || at.Transform.Scale != 1 {
		t.Fatalf("retargeted end: scale=%v done=%v, want 1 true", at.Transform.Scale, done)
	}
	// Shadow group: unchanged box shadows by value (distinct pointers) do not trigger a no-op transition, while an unbound ShadowColor change does.
	shadowAnim := AnimatedValues{Set: 1 << PropShadowRadius, ShadowRadius: 6}
	s1 := ViewStyle{ShadowColor: RGB(0x000000), ShadowRadius: 2, Effects: &Effects{Shadows: []BoxShadow{{Blur: 4, Color: RGB(0x111111)}}}, Transition: tr}
	s2 := ViewStyle{ShadowColor: RGB(0x000000), ShadowRadius: 12, Effects: &Effects{Shadows: []BoxShadow{{Blur: 4, Color: RGB(0x111111)}}}, Transition: tr}
	if got := StartStyleTransition(nil, s1, s2, 0, TransitionShadow, shadowAnim); got != nil {
		t.Fatal("identical box shadows with only bound ShadowRadius changed started a StyleTransition")
	}
	s3 := s2
	s3.ShadowColor = RGB(0xff0000)
	if got := StartStyleTransition(nil, s1, s3, 0, TransitionShadow, shadowAnim); got == nil {
		t.Fatal("unbound ShadowColor change with bound ShadowRadius did not start a StyleTransition")
	}
}

// A one-shot animation's view shows what its fill says during Delay and
// after its last iteration: its own style without one, the first step
// backwards and the last forwards.
func TestKeyframeFillHoldsTheEnds(t *testing.T) {
	fall := CustomKeyframes(
		KeyframeStep{Offset: 0, Opacity: Alpha(1), Scale: 0.5},
		KeyframeStep{Offset: 1, Opacity: Alpha(0), TranslateY: 3},
	)
	rest := Keyframe{Opacity: 1, Scale: 1}
	first := Keyframe{Offset: 0, Opacity: 1, Scale: 0.5}
	last := Keyframe{Offset: 1, Opacity: 0, Scale: 1, TranslateY: 3}
	for _, tc := range []struct {
		fill         KeyframeFill
		delay, ended Keyframe
	}{
		{FillNone, rest, rest},
		{FillForwards, rest, last},
		{FillBackwards, first, rest},
		{FillBoth, first, last},
	} {
		a := KeyframeAnimation{Keyframes: fall, Duration: 900 * time.Millisecond, Delay: 500 * time.Millisecond, Iterations: 1, Fill: tc.fill}
		if k, running := a.At(200 * time.Millisecond); !running || k != tc.delay {
			t.Errorf("fill %d during the delay = (%+v, %v), want (%+v, true)", tc.fill, k, running, tc.delay)
		}
		if k, running := a.At(500*time.Millisecond + 450*time.Millisecond); !running || k.Opacity != 0.5 {
			t.Errorf("fill %d halfway = (%+v, %v), want opacity 0.5", tc.fill, k, running)
		}
		if k, running := a.At(5 * time.Second); running || k != tc.ended {
			t.Errorf("fill %d after the end = (%+v, %v), want (%+v, false)", tc.fill, k, running, tc.ended)
		}
		if tc.fill != FillNone && a.Equal(KeyframeAnimation{Keyframes: fall, Duration: 900 * time.Millisecond, Delay: 500 * time.Millisecond, Iterations: 1}) {
			t.Errorf("fill %d is equal to no fill", tc.fill)
		}
	}
}

func TestKeyframePacerCadenceAndFiniteSettle(t *testing.T) {
	steps := CustomKeyframes(
		KeyframeStep{Offset: 0, Opacity: Alpha(1), TranslateX: 0},
		KeyframeStep{Offset: 1, Opacity: Alpha(0.2), TranslateX: 1},
	)

	// Uncapped or invalid rates update every frame and settle once.
	for _, bad := range []float64{0, -15, math.NaN(), math.Inf(1), math.Inf(-1)} {
		a := KeyframeAnimation{Keyframes: steps, Duration: 100 * time.Millisecond, Iterations: 1, FrameRate: bad}
		if got := KeyframeRate(a); got != 0 {
			t.Fatalf("KeyframeRate(%v) = %v, want 0", bad, got)
		}
		var p KeyframePacer
		p.Reset()
		if due, running := p.Step(a, 10*time.Millisecond); !due || !running {
			t.Fatalf("uncapped (%v) at 10ms = (%v, %v), want (true, true)", bad, due, running)
		}
		if due, running := p.Step(a, 15*time.Millisecond); !due || !running {
			t.Fatalf("uncapped (%v) at 15ms = (%v, %v), want (true, true)", bad, due, running)
		}
		if due, running := p.Step(a, 120*time.Millisecond); !due || running {
			t.Fatalf("uncapped (%v) settle = (%v, %v), want (true, false)", bad, due, running)
		}
		if due, running := p.Step(a, 140*time.Millisecond); due || running {
			t.Fatalf("uncapped (%v) post-settle = (%v, %v), want (false, false)", bad, due, running)
		}
	}

	// 30 Hz and 45 Hz on a 60 Hz display keep their average update cadence.
	for _, tc := range []struct {
		rate     float64
		lo, hi   int
		timerHit bool
	}{
		{30, 29, 31, true},
		{45, 44, 46, false},
	} {
		a := KeyframeAnimation{Keyframes: steps, Duration: 2 * time.Second, FrameRate: tc.rate}
		var p KeyframePacer
		p.Reset()
		updates := 0
		for f := range 60 {
			at := time.Duration(math.Round(float64(f) * float64(time.Second) / 60))
			due, running := p.Step(a, at)
			if !running {
				t.Fatalf("%g Hz stopped early at frame %d", tc.rate, f)
			}
			if due {
				updates++
			}
		}
		if updates < tc.lo || updates > tc.hi {
			t.Errorf("%g Hz at 60 Hz updated %d times in 1s, want [%d, %d]", tc.rate, updates, tc.lo, tc.hi)
		}
		if tc.timerHit {
			// Exact integer-truncated timer ticks (time.Second / 30 = 33,333,333 ns) must update every tick.
			var tp KeyframePacer
			tp.Reset()
			pace := time.Duration(float64(time.Second) / tc.rate)
			for i := range 30 {
				if due, running := tp.Step(a, time.Duration(i)*pace); !due || !running {
					t.Fatalf("paced timer tick %d (%v) skipped: due=%v running=%v", i, time.Duration(i)*pace, due, running)
				}
			}
		}
	}

	// Initial, held intermediate, delayed start and final settled frames (FillNone and FillForwards).
	for _, fill := range []KeyframeFill{FillNone, FillForwards} {
		a := KeyframeAnimation{
			Keyframes:  steps,
			Delay:      50 * time.Millisecond,
			Duration:   250 * time.Millisecond,
			Iterations: 1,
			FrameRate:  10, // 100 ms period
			Fill:       fill,
		}
		var p KeyframePacer
		p.Reset()
		start := time.Now().Add(-75 * time.Millisecond)

		// Before Step, Reset pins At to elapsed = 0 (initial frame).
		if k, _ := p.At(a, start); k != (Keyframe{Opacity: 1, Scale: 1}) {
			t.Fatalf("fill %d initial frame before Step = %+v, want rest", fill, k)
		}
		// Delay ticks skip redundant updates after the first delay tick, then update immediately when Delay ends.
		if due, running := p.Step(a, 10*time.Millisecond); !due || !running {
			t.Fatalf("fill %d first delay tick = (%v, %v)", fill, due, running)
		}
		if due, running := p.Step(a, 30*time.Millisecond); due || !running {
			t.Fatalf("fill %d second delay tick = (%v, %v), want skipped", fill, due, running)
		}
		if due, running := p.Step(a, 50*time.Millisecond); !due || !running {
			t.Fatalf("fill %d delay-end tick = (%v, %v), want immediate active start", fill, due, running)
		}
		if k, _ := p.At(a, start); k.TranslateX != 0 || k.Opacity != 1 {
			t.Fatalf("fill %d at active start = %+v, want step 0", fill, k)
		}
		// Mid-period tick skips and holds the sampled step even if start is older.
		if due, running := p.Step(a, 100*time.Millisecond); due || !running {
			t.Fatalf("fill %d mid-period 100ms = (%v, %v), want skipped", fill, due, running)
		}
		if k, _ := p.At(a, start); k.TranslateX != 0 {
			t.Fatalf("fill %d mid-period At leaked unpacedTranslateX = %v, want held 0", fill, k.TranslateX)
		}
		// Period 1 at 50ms + 100ms = 150ms (40% progress) updates, period 2 at 250ms (80% progress) updates.
		if due, _ := p.Step(a, 150*time.Millisecond); !due {
			t.Fatalf("fill %d 150ms period 1 did not update", fill)
		}
		if due, _ := p.Step(a, 250*time.Millisecond); !due {
			t.Fatalf("fill %d 250ms period 2 did not update", fill)
		}
		if k, _ := p.At(a, start); math.Abs(float64(k.TranslateX-0.8)) > 1e-5 {
			t.Fatalf("fill %d at 250ms TranslateX = %v, want 0.8", fill, k.TranslateX)
		}
		// Final frame at 300ms (within period 2!) MUST still report due = true and leave settled state, not 0.8.
		if due, running := p.Step(a, 300*time.Millisecond); !due || running {
			t.Fatalf("fill %d final tick at 300ms = (%v, %v), want (true, false)", fill, due, running)
		}
		k, running := p.At(a, start)
		if running {
			t.Fatalf("fill %d still running after settle", fill)
		}
		wantX := float32(0)
		wantOp := float32(1)
		if fill == FillForwards {
			wantX = 1
			wantOp = 0.2
		}
		if math.Abs(float64(k.TranslateX-wantX)) > 1e-5 || math.Abs(float64(k.Opacity-wantOp)) > 1e-5 {
			t.Fatalf("fill %d settled keyframe = %+v, want TranslateX=%v Opacity=%v", fill, k, wantX, wantOp)
		}
	}

	// AtElapsed uses the caller's elapsed duration for uncapped or extreme rates instead of wall time.
	var high KeyframePacer
	high.Reset()
	fast := KeyframeAnimation{Keyframes: steps, Duration: 100 * time.Millisecond, Iterations: 1, FrameRate: 1e7}
	if due, running := high.Step(fast, 50*time.Millisecond); !due || !running {
		t.Fatalf("high-rate step = (%v, %v), want (true, true)", due, running)
	}
	if k, running := high.AtElapsed(fast, 50*time.Millisecond); !running || math.Abs(float64(k.TranslateX-0.5)) > 1e-5 {
		t.Fatalf("AtElapsed(50ms) = (%+v, %v), want TranslateX=0.5 running=true", k, running)
	}
}
