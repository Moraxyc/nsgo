package driver

import (
	"math"
	"slices"
	"testing"
	"time"
)

func refCurveAt(c Curve, x float64) float64 {
	if c == (Curve{}) || x <= 0 || x >= 1 {
		return math.Min(math.Max(x, 0), 1)
	}
	x1, y1, x2, y2 := float64(c.X1), float64(c.Y1), float64(c.X2), float64(c.Y2)
	bez := func(t, p1, p2 float64) float64 {
		u := 1 - t
		return 3*u*u*t*p1 + 3*u*t*t*p2 + t*t*t
	}
	lo, hi := 0.0, 1.0
	for range 52 {
		mid := (lo + hi) / 2
		if bez(mid, x1, x2) < x {
			lo = mid
		} else {
			hi = mid
		}
	}
	return bez((lo+hi)/2, y1, y2)
}

func TestCurveAtParity(t *testing.T) {
	curves := []Curve{
		Linear, Ease, EaseIn, EaseOut, EaseInOut,
		{0, 0, 0, 1}, {1, 0, 1, 1}, {0.1, 1.5, 0.9, -0.5},
		{0.34, 1.56, 0.64, 1}, {0.68, -0.6, 0.32, 1.6},
	}
	for _, c := range curves {
		for i := -5; i <= 105; i++ {
			x := float64(i) / 100.0
			got, want := c.At(x), refCurveAt(c, x)
			if math.Abs(got-want) > 1e-10 {
				t.Fatalf("Curve%+v.At(%g) = %.15g, want %.15g", c, x, got, want)
			}
		}
	}
}

func refTransformMatrix(t Transform, origin Point) Matrix3D {
	ox, oy := float64(origin.X), float64(origin.Y)
	m := Translate3D(ox, oy, 0).Mul(Perspective3D(float64(t.Perspective)))
	m = m.Mul(Translate3D(float64(t.TranslateX), float64(t.TranslateY), 0))
	if t.Rotate != 0 {
		s, c := math.Sincos(float64(t.Rotate) * math.Pi / 180)
		m = m.Mul(Matrix3D{c, s, 0, 0, -s, c, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
	}
	if t.RotateX != 0 {
		s, c := math.Sincos(float64(t.RotateX) * math.Pi / 180)
		m = m.Mul(Matrix3D{1, 0, 0, 0, 0, c, s, 0, 0, -s, c, 0, 0, 0, 0, 1})
	}
	if t.RotateY != 0 {
		s, c := math.Sincos(float64(t.RotateY) * math.Pi / 180)
		m = m.Mul(Matrix3D{c, 0, -s, 0, 0, 1, 0, 0, s, 0, c, 0, 0, 0, 0, 1})
	}
	if t.RotateZ != 0 {
		s, c := math.Sincos(float64(t.RotateZ) * math.Pi / 180)
		m = m.Mul(Matrix3D{c, s, 0, 0, -s, c, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
	}
	if t.SkewX != 0 || t.SkewY != 0 {
		m = m.Mul(Matrix3D{1, math.Tan(float64(t.SkewY) * math.Pi / 180), 0, 0,
			math.Tan(float64(t.SkewX) * math.Pi / 180), 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
	}
	sx, sy := t.Scales()
	if sx != 1 || sy != 1 {
		m = m.Mul(Matrix3D{float64(sx), 0, 0, 0, 0, float64(sy), 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
	}
	if t.Then != (Matrix3D{}) {
		m = m.Mul(t.Then)
	}
	return m.Mul(Translate3D(-ox, -oy, 0))
}

func TestTransformMatrixParity(t *testing.T) {
	origins := []Point{{}, {X: 50, Y: 30}, {X: -12.5, Y: 77.25}}
	transforms := []Transform{
		{},
		{TranslateX: 12, TranslateY: -8},
		{Scale: 2},
		{TranslateX: 10, TranslateY: 20, ScaleX: 1.5, ScaleY: 0.75},
		{Rotate: 37, TranslateX: 5, TranslateY: -3},
		{Rotate: 20, RotateZ: -15, SkewX: 12, SkewY: -8, ScaleX: 1.2, ScaleY: 0.8},
		{Perspective: 600, RotateX: 30, RotateY: -20, TranslateX: 15, Scale: 0.9},
		{TranslateX: 4, Rotate: 10, Then: Matrix3D{1, 0.2, 0, 0, -0.1, 1, 0, 0, 0, 0, 1, 0, 3, 5, 0, 1}},
	}
	for _, o := range origins {
		for _, tr := range transforms {
			got, want := tr.Matrix(o), refTransformMatrix(tr, o)
			for i := range got {
				if math.Abs(got[i]-want[i]) > 1e-11 {
					t.Fatalf("Transform%+v.Matrix(%+v)[%d] = %g, want %g", tr, o, i, got[i], want[i])
				}
			}
		}
	}
}

func TestStartStyleTransitionAndMixParity(t *testing.T) {
	base := ViewStyle{
		Opacity:      1,
		Background:   RGB(0x112233),
		CornerRadius: 4,
		Transform:    Transform{Scale: 1},
		Effects: &Effects{
			Shadows: []BoxShadow{{Offset: Point{Y: 4}, Blur: 8, Color: RGBA(0x000000, 0.25)}},
		},
		Transition: Transition{Duration: 200 * time.Millisecond, Easing: EaseOut},
	}
	// Scale: 0 and Scale: 1 represent the same scale (1) -> no transition started.
	zeroScale := base
	zeroScale.Transform.Scale = 0
	if tr := StartStyleTransition(nil, zeroScale, base, 0, TransitionDrawn, AnimatedValues{}); tr != nil {
		t.Fatal("expected nil transition between Scale 0 and Scale 1")
	}
	// Transparent colors with different RGB normalize to 0 -> no transition started.
	a, b := base, base
	a.Background = RGBA(0xff0000, 0)
	b.Background = RGBA(0x00ff00, 0)
	if tr := StartStyleTransition(nil, a, b, 0, TransitionBackground, AnimatedValues{}); tr != nil {
		t.Fatal("expected nil transition between two fully transparent backgrounds")
	}
	// In-flight transition kept when target props unchanged, and zero-alloc.
	target := base
	target.Opacity = 0.5
	tr := StartStyleTransition(nil, base, target, 0, TransitionDrawn, AnimatedValues{})
	if tr == nil {
		t.Fatal("expected transition to start")
	}
	allocs := testing.AllocsPerRun(20, func() {
		kept := StartStyleTransition(tr, base, target, 50*time.Millisecond, TransitionDrawn, AnimatedValues{})
		if kept != tr {
			t.Fatal("expected in-flight transition to be kept")
		}
	})
	if allocs != 0 {
		t.Fatalf("StartStyleTransition keep in-flight allocated %v times, want 0", allocs)
	}
	// MixStyles with unchanged shadows does not allocate Effects/Shadows.
	mixAllocs := testing.AllocsPerRun(20, func() {
		_ = MixStyles(base, target, 0.5, TransitionDrawn)
	})
	if mixAllocs != 0 {
		t.Fatalf("MixStyles with unchanged shadows allocated %v times, want 0", mixAllocs)
	}
}

func TestStreamingPointInPathAndStrokeParity(t *testing.T) {
	// Closed subpath followed immediately by LineTo (continuing from subpath start) + degenerate MoveTo+ClosePath.
	d := NewDrawing(nil)
	d.Save().Translate(5, 7).Scale(2, 2).SetLineWidth(4).SetLineCap(CapSquare)
	d.BeginPath().
		MoveTo(0, 0).LineTo(20, 0).LineTo(20, 20).LineTo(0, 20).ClosePath().
		LineTo(-15, 0).
		MoveTo(50, 50).ClosePath().
		MoveTo(30, 10).CubicTo(35, 0, 45, 30, 50, 10)

	// Inside the 0..20 square in user space -> canvas (5..45, 7..47).
	if !d.IsPointInPath(25, 27, NonZero) {
		t.Fatal("expected center of closed square to be in path")
	}
	if d.IsPointInPath(100, 100, NonZero) {
		t.Fatal("expected far point to be outside path")
	}
	// On the post-close open segment from (0,0) to (-15,0) in user space -> canvas (-25..5, 7).
	if !d.IsPointInStroke(-10, 7) {
		t.Fatal("expected point on post-close LineTo to be on stroke")
	}
	// Square cap extends half lineWidth (2 user units = 4 canvas units) past (-15,0) -> canvas x=-25..-29.
	if !d.IsPointInStroke(-27, 7) {
		t.Fatal("expected point inside square cap to be on stroke")
	}
	if d.IsPointInStroke(-31, 7) {
		t.Fatal("expected point beyond square cap to miss stroke")
	}
	// Zero allocations on repeated hit-tests.
	if allocs := testing.AllocsPerRun(20, func() { _ = d.IsPointInPath(25, 27, NonZero) }); allocs != 0 {
		t.Fatalf("IsPointInPath allocated %v times, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(20, func() { _ = d.IsPointInStroke(-10, 7) }); allocs != 0 {
		t.Fatalf("IsPointInStroke allocated %v times, want 0", allocs)
	}
}

func TestRasterCacheSteadyEvictionZeroAlloc(t *testing.T) {
	c := NewRasterCache[int, int](nil)
	for i := range MaxCachedRasters {
		c.Put(i, i, 1024)
	}
	k := MaxCachedRasters
	allocs := testing.AllocsPerRun(50, func() {
		c.Put(k, k, 1024)
		k++
	})
	if allocs != 0 {
		t.Fatalf("steady-state RasterCache.Put allocated %v times, want 0", allocs)
	}
}

func TestInTreeOrderAlreadyOrderedZeroAlloc(t *testing.T) {
	ids := []NodeID{1, 2, 3, 4, 5, 6, 7, 8}
	self := func(id NodeID) NodeID { return id }
	allocs := testing.AllocsPerRun(20, func() {
		got := InTreeOrder(ids, ids, self)
		if len(got) != len(ids) {
			t.Fatal("unexpected len")
		}
	})
	if allocs != 0 {
		t.Fatalf("InTreeOrder already-ordered allocated %v times, want 0", allocs)
	}
}

func TestCaretLayoutLargeParity(t *testing.T) {
	cl := makeBenchCaretLayout(80, 60)
	// Above top, middle, below bottom.
	if got := cl.HitTest(Point{X: 0, Y: -10}); got != (Caret{Offset: 0}) {
		t.Fatalf("above top = %+v", got)
	}
	if got := cl.HitTest(Point{X: 8*25 + 1, Y: 20*40 + 5}); got != (Caret{Offset: 40*61 + 25}) {
		t.Fatalf("middle hit = %+v, want offset %d", got, 40*61+25)
	}
	if got := cl.HitTest(Point{X: 999, Y: 20*79 + 5}); got != (Caret{Offset: 79*61 + 60}) {
		t.Fatalf("end of last line with hard break = %+v", got)
	}
	// CaretRect on every line boundary.
	for _, off := range []int{0, 60, 61, 40*61 + 30, 79*61 + 60} {
		r, ok := cl.CaretRect(Caret{Offset: off})
		if !ok || r.Size.Height != 20 {
			t.Fatalf("CaretRect(%d) = %+v, %v", off, r, ok)
		}
	}
	// RangeRects spanning lines 20..22.
	rects := cl.RangeRects(20*61+5, 22*61+10, nil)
	if len(rects) != 3 {
		t.Fatalf("RangeRects len = %d, want 3", len(rects))
	}
	if rects[0].Origin.Y != 20*20 || rects[1].Origin.Y != 21*20 || rects[2].Origin.Y != 22*20 {
		t.Fatalf("RangeRects Ys = %+v", rects)
	}
}

func TestCanvasDamageZeroAlloc(t *testing.T) {
	d := &Drawing{}
	d.Save().SetFillColor(RGB(0xff0000)).FillRect(0, 0, 500, 300).Restore()
	d.BeginPath().Arc(100, 50, 10, 0, 6, false).Fill()
	after := slices.Clone(d.Ops)
	after[len(after)-2].X = 120
	allocs := testing.AllocsPerRun(20, func() {
		box, ok := CanvasDamage(d, d.Ops, after)
		if !ok || box.Size.Width != 40 {
			t.Fatalf("damage = %+v, %v", box, ok)
		}
	})
	if allocs != 0 {
		t.Fatalf("CanvasDamage allocated %v times, want 0", allocs)
	}
}

func TestSVGEdgeCasesAfterAttrSlice(t *testing.T) {
	// Duplicate attributes (last wins), odd polygon points (ignored), elliptical roundRect.
	v, err := parseSVGVector([]byte(`<svg viewBox="0 0 20 20" width="20" height="20">
		<rect x="1" y="2" width="10" height="8" rx="3" ry="2" fill="#f00"/>
		<polygon points="1,1 2,2 3"/>
		<polygon points="0,0 5,0 5,5"/>
	</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	cubics, closes := 0, 0
	for _, op := range v.ops {
		switch op.Kind {
		case DrawCubicTo:
			cubics++
		case DrawClosePath:
			closes++
		}
	}
	if cubics != 4 {
		t.Fatalf("elliptical roundRect cubics = %d, want 4", cubics)
	}
	if closes != 2 {
		t.Fatalf("close ops = %d, want 2 (roundRect + valid triangle)", closes)
	}
}
