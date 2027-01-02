package driver

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var (
	benchLucideIconSVG = []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>`)

	benchComplexSVG = []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="240" height="160" viewBox="0 0 240 160">
<defs>
  <linearGradient id="bg" x1="0%" y1="0%" x2="100%" y2="100%">
    <stop offset="0%" stop-color="#2563eb"/>
    <stop offset="100%" stop-color="#7c3aed"/>
  </linearGradient>
  <radialGradient id="glow" cx="50%" cy="50%" r="50%">
    <stop offset="0%" stop-color="#ffffff" stop-opacity="0.8"/>
    <stop offset="100%" stop-color="#ffffff" stop-opacity="0"/>
  </radialGradient>
</defs>
<style>
  .card { fill: url(#bg); stroke: #1e3a8a; stroke-width: 1.5; }
  .accent { fill: none; stroke: #e0e7ff; stroke-width: 2; stroke-linecap: round; }
</style>
<rect class="card" x="8" y="8" width="224" height="144" rx="16" ry="16"/>
<g transform="translate(24, 20) scale(1.05) rotate(2)">
  <path class="accent" d="M10 80 C 40 10, 65 10, 95 80 S 150 150, 180 80"/>
  <path fill="url(#glow)" d="M20 90 Q 60 20, 100 90 T 180 90 Z"/>
  <polygon fill="#93c5fd" fill-opacity="0.5" points="10,110 45,95 80,115 115,90 150,110 185,95 185,125 10,125"/>
  <circle cx="45" cy="95" r="4" fill="#ffffff"/>
  <circle cx="115" cy="90" r="4" fill="#ffffff"/>
  <line x1="10" y1="125" x2="185" y2="125" stroke="#cbd5e1" stroke-width="1"/>
</g>
</svg>`)
)

func BenchmarkParseSVG(b *testing.B) {
	b.Run("LucideIcon", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(benchLucideIconSVG)))
		var sink *SVG
		for range b.N {
			s, err := ParseSVG(benchLucideIconSVG)
			if err != nil {
				b.Fatal(err)
			}
			sink = s
		}
		_ = sink
	})
	b.Run("ComplexIllustration", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(benchComplexSVG)))
		var sink *SVG
		for range b.N {
			s, err := ParseSVG(benchComplexSVG)
			if err != nil {
				b.Fatal(err)
			}
			sink = s
		}
		_ = sink
	})
}

func BenchmarkSVGDraw(b *testing.B) {
	lucide, err := ParseSVG(benchLucideIconSVG)
	if err != nil {
		b.Fatal(err)
	}
	complexSVG, err := ParseSVG(benchComplexSVG)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("LucideIcon", func(b *testing.B) {
		d := NewDrawing(nil)
		lucide.Draw(d, Size{Width: 24, Height: 24}, RGB(0x111827))
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			d.Reset()
			lucide.Draw(d, Size{Width: 24, Height: 24}, RGB(0x111827))
		}
	})
	b.Run("ComplexIllustration", func(b *testing.B) {
		d := NewDrawing(nil)
		complexSVG.Draw(d, Size{Width: 240, Height: 160}, RGB(0x111827))
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			d.Reset()
			complexSVG.Draw(d, Size{Width: 240, Height: 160}, RGB(0x111827))
		}
	})
}

func BenchmarkCanvasDamagePartial(b *testing.B) {
	grad := CanvasLinear(0, 0, 0, 200,
		GradientStop{Offset: 0, Color: RGB(0x2563eb)},
		GradientStop{Offset: 1, Color: RGB(0x60a5fa)},
	)
	d := &Drawing{}
	recordRealisticScene(d, grad)
	after := make([]DrawOp, len(d.Ops))
	copy(after, d.Ops)
	// Mutate a late fill color and a coordinate to simulate a bound-slot update.
	for i := len(after) - 1; i >= 0; i-- {
		if after[i].Kind == DrawRect {
			after[i].X += 4
			break
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink Bounds
	for range b.N {
		box, ok := CanvasDamage(d, d.Ops, after)
		if !ok {
			b.Fatal("expected partial damage")
		}
		sink = box
	}
	_ = sink
}

func BenchmarkIsPointInPathAndStroke(b *testing.B) {
	d := NewDrawing(nil)
	d.Save().Translate(10, 15).Scale(1.25, 1.25).SetLineWidth(4).SetLineCap(CapSquare)
	d.BeginPath()
	for i := range 20 {
		x := float32(i * 15)
		d.MoveTo(x, 10).CubicTo(x+5, 0, x+10, 40, x+15, 20).QuadTo(x+12, 35, x+2, 30).ClosePath()
	}
	_ = d.IsPointInPath(55, 20, NonZero)

	b.Run("IsPointInPath", func(b *testing.B) {
		b.ReportAllocs()
		var hit bool
		for i := range b.N {
			hit = d.IsPointInPath(float32(i%300), float32(i%50), NonZero)
		}
		_ = hit
	})
	b.Run("IsPointInStroke", func(b *testing.B) {
		b.ReportAllocs()
		var hit bool
		for i := range b.N {
			hit = d.IsPointInStroke(float32(i%300), float32(i%50))
		}
		_ = hit
	})
}

func BenchmarkCurveAt(b *testing.B) {
	curves := [...]Curve{Ease, EaseIn, EaseOut, EaseInOut}
	b.ReportAllocs()
	var sink float64
	for i := range b.N {
		c := curves[i&3]
		sink += c.At(float64(i%99+1) / 100.0)
	}
	_ = sink
}

func BenchmarkMixStyles(b *testing.B) {
	from := ViewStyle{
		Opacity:      0.4,
		Background:   RGB(0x1f2937),
		CornerRadius: 6,
		BorderWidth:  1,
		BorderColor:  RGB(0x374151),
		Transform:    Transform{TranslateX: 0, TranslateY: 12, Scale: 0.95},
		Effects: &Effects{
			Shadows: []BoxShadow{
				{Offset: Point{Y: 2}, Blur: 4, Color: RGBA(0x000000, 0.2)},
				{Offset: Point{Y: 8}, Blur: 16, Color: RGBA(0x000000, 0.15)},
			},
		},
		Transition: Transition{Duration: 250 * time.Millisecond, Easing: EaseOut},
	}
	to := ViewStyle{
		Opacity:      1.0,
		Background:   RGB(0x2563eb),
		CornerRadius: 12,
		BorderWidth:  2,
		BorderColor:  RGB(0x60a5fa),
		Transform:    Transform{TranslateX: 0, TranslateY: 0, Scale: 1.0},
		Effects: &Effects{
			Shadows: []BoxShadow{
				{Offset: Point{Y: 4}, Blur: 8, Color: RGBA(0x000000, 0.3)},
				{Offset: Point{Y: 16}, Blur: 32, Color: RGBA(0x000000, 0.25)},
			},
		},
		Transition: Transition{Duration: 250 * time.Millisecond, Easing: EaseOut},
	}

	b.Run("MixStylesMid", func(b *testing.B) {
		b.ReportAllocs()
		var sink ViewStyle
		for range b.N {
			sink = MixStyles(from, to, 0.45, TransitionDrawn)
		}
		_ = sink
	})
	b.Run("MixStylesUnchangedShadows", func(b *testing.B) {
		sameShadow := to
		sameShadow.Effects = from.Effects
		b.ReportAllocs()
		var sink ViewStyle
		for range b.N {
			sink = MixStyles(from, sameShadow, 0.45, TransitionDrawn)
		}
		_ = sink
	})
	b.Run("StartTransitionKeepInFlight", func(b *testing.B) {
		tr := StartStyleTransition(nil, from, to, 0, TransitionDrawn, AnimatedValues{})
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			tr = StartStyleTransition(tr, from, to, 100*time.Millisecond, TransitionDrawn, AnimatedValues{})
		}
		_ = tr
	})
	b.Run("StartTransitionNoOp", func(b *testing.B) {
		b.ReportAllocs()
		var sink *StyleTransition
		for range b.N {
			sink = StartStyleTransition(nil, to, to, 100*time.Millisecond, TransitionDrawn, AnimatedValues{})
		}
		_ = sink
	})
}

func BenchmarkTransformMatrix(b *testing.B) {
	t2d := Transform{TranslateX: 12, TranslateY: -8, ScaleX: 1.1, ScaleY: 1.1, Rotate: 15}
	tSimple := Transform{TranslateX: 12, TranslateY: -8}
	t3d := Transform{Perspective: 800, TranslateX: 10, RotateY: 25, Scale: 0.9}
	origin := Point{X: 100, Y: 50}

	b.Run("TranslateOnly", func(b *testing.B) {
		b.ReportAllocs()
		var sink Matrix3D
		for range b.N {
			sink = tSimple.Matrix(origin)
		}
		_ = sink
	})
	b.Run("Affine2D", func(b *testing.B) {
		b.ReportAllocs()
		var sink Matrix3D
		for range b.N {
			sink = t2d.Matrix(origin)
		}
		_ = sink
	})
	b.Run("Perspective3D", func(b *testing.B) {
		b.ReportAllocs()
		var sink Matrix3D
		for range b.N {
			sink = t3d.Matrix(origin)
		}
		_ = sink
	})
}

func BenchmarkRasterCache(b *testing.B) {
	b.Run("GetHit", func(b *testing.B) {
		c := NewRasterCache[int, int](nil)
		for i := range 200 {
			c.Put(i, i+1, 1024)
		}
		b.ReportAllocs()
		b.ResetTimer()
		var sink int
		for i := range b.N {
			v, _ := c.Get(i % 200)
			sink += v
		}
		_ = sink
	})
	b.Run("PutEvictSteady", func(b *testing.B) {
		c := NewRasterCache[int, int](nil)
		for i := range MaxCachedRasters {
			c.Put(i, i+1, 1024)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := range b.N {
			c.Put(MaxCachedRasters+i, i, 1024)
		}
	})
}

func makeBenchCaretLayout(lines, cols int) CaretLayout {
	cl := make(CaretLayout, lines)
	off := 0
	for i := range lines {
		clusters := make([]CaretCluster, cols)
		for j := range cols {
			x := Points(j * 8)
			clusters[j] = CaretCluster{Start: off + j, End: off + j + 1, Left: x, Right: x + 8}
		}
		cl[i] = CaretLine{
			Start:    off,
			End:      off + cols + 1,
			Box:      Bounds{Origin: Point{Y: Points(i * 20)}, Size: Size{Width: Points(cols * 8), Height: 20}},
			Clusters: clusters,
		}
		off += cols + 1
	}
	return cl
}

func BenchmarkCaretLayout(b *testing.B) {
	cl := makeBenchCaretLayout(80, 60)
	b.Run("HitTest", func(b *testing.B) {
		b.ReportAllocs()
		var sink Caret
		for i := range b.N {
			sink = cl.HitTest(Point{X: Points((i * 13) % 480), Y: Points((i * 17) % 1600)})
		}
		_ = sink
	})
	b.Run("CaretRect", func(b *testing.B) {
		b.ReportAllocs()
		var sink Bounds
		for i := range b.N {
			r, _ := cl.CaretRect(Caret{Offset: (i * 37) % (80 * 61)})
			sink = r
		}
		_ = sink
	})
	b.Run("RangeRects", func(b *testing.B) {
		out := make([]Bounds, 0, 16)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			out = cl.RangeRects(61*20+10, 61*32+40, out[:0])
		}
		_ = out
	})
}

func BenchmarkInTreeOrder(b *testing.B) {
	type child struct{ id NodeID }
	children := make([]child, 64)
	ordered := make([]NodeID, 64)
	reversed := make([]NodeID, 64)
	for i := range children {
		children[i] = child{id: NodeID(i + 1)}
		ordered[i] = NodeID(i + 1)
		reversed[63-i] = NodeID(i + 1)
	}
	idOf := func(c child) NodeID { return c.id }

	b.Run("AlreadyOrdered", func(b *testing.B) {
		b.ReportAllocs()
		var sink []child
		for range b.N {
			sink = InTreeOrder(children, ordered, idOf)
		}
		_ = sink
	})
	b.Run("Reordered", func(b *testing.B) {
		b.ReportAllocs()
		var sink []child
		for range b.N {
			sink = InTreeOrder(children, reversed, idOf)
		}
		_ = sink
	})
}

func BenchmarkLineBreakWrapText(b *testing.B) {
	var sb strings.Builder
	for i := range 20 {
		fmt.Fprintf(&sb, "package driver implements fast line wrapping for item %d with long-token-0123456789abcdef ", i)
	}
	text := sb.String()
	adv := make([]Points, len(text))
	for i := range adv {
		adv[i] = 7.5
	}

	b.Run("Spaces", func(b *testing.B) {
		b.ReportAllocs()
		var sink []WrappedLine
		for range b.N {
			sink = WrapText(LineBreakSpaces, text, adv, 320, 0, 0, 0)
		}
		_ = sink
	})
	b.Run("AnywhereASCII", func(b *testing.B) {
		b.ReportAllocs()
		var sink []WrappedLine
		for range b.N {
			sink = WrapText(LineBreakAnywhere, text, adv, 320, 0, 0, 0)
		}
		_ = sink
	})
}
