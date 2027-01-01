package driver

import (
	"math"
	"testing"
)

// refClipStops is the unoptimized reference implementation of clipStops.
func refClipStops(stops []GradientStop) []GradientStop {
	out := stops[:0:0]
	for i, s := range stops {
		if i > 0 {
			prev := stops[i-1]
			for _, edge := range [2]float32{0, 1} {
				if prev.Offset < edge && s.Offset > edge {
					t := (edge - prev.Offset) / (s.Offset - prev.Offset)
					out = append(out, GradientStop{Color: MixColors(prev.Color, s.Color, t, ColorSpaceSRGB), Offset: edge})
				}
			}
		}
		if s.Offset >= 0 && s.Offset <= 1 {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		c := stops[len(stops)-1].Color
		if stops[0].Offset > 1 {
			c = stops[0].Color
		}
		return []GradientStop{{0, c}, {1, c}}
	}
	if out[0].Offset > 0 {
		out = append([]GradientStop{{0, out[0].Color}}, out...)
	}
	if out[len(out)-1].Offset < 1 {
		out = append(out, GradientStop{1, out[len(out)-1].Color})
	}
	return out
}

// refMixStops is the unoptimized reference implementation of mixStops + bisect.
func refMixStops(stops []GradientStop, space ColorSpace) []GradientStop {
	out := make([]GradientStop, 0, len(stops))
	for i, s := range stops {
		if i > 0 {
			prev := stops[i-1]
			if prev.Color != s.Color && s.Offset > prev.Offset {
				budget := 32
				out = refBisect(out, prev, s, 0, 1, space, &budget)
			}
		}
		out = append(out, s)
	}
	return out
}

func refBisect(out []GradientStop, a, b GradientStop, t0, t1 float32, space ColorSpace, budget *int) []GradientStop {
	c0, c1 := MixColors(a.Color, b.Color, t0, space), MixColors(a.Color, b.Color, t1, space)
	mid := (t0 + t1) / 2
	want := MixColors(a.Color, b.Color, mid, space)
	if *budget <= 0 || colorDistance(want, MixColors(c0, c1, 0.5, blendChannels)) <= 1 {
		return out
	}
	*budget--
	out = refBisect(out, a, b, t0, mid, space, budget)
	out = append(out, GradientStop{Color: want, Offset: a.Offset + float32((b.Offset-a.Offset)*mid)})
	return refBisect(out, a, b, mid, t1, space, budget)
}

// refGradientPaint runs the reference clipStops + mixStops pipeline for g.
func refGradientPaint(g *Gradient, size Size) (GradientPaint, bool) {
	if len(g.Stops) == 0 {
		return GradientPaint{}, false
	}
	w, h := float64(size.Width), float64(size.Height)
	p := GradientPaint{Kind: g.Kind}
	var line float64
	reach := 1.0
	switch g.Kind {
	case GradientLinear:
		angle := float64(g.Angle) * math.Pi / 180
		if g.ToCorner != 0 {
			angle = cornerAngle(g.ToCorner, w, h)
		}
		s, c := math.Sincos(angle)
		line = math.Abs(w*s) + math.Abs(h*c)
		dx, dy := s*line/2, -c*line/2
		p.X0, p.Y0 = fraction(w/2-dx, w), fraction(h/2-dy, h)
		p.X1, p.Y1 = fraction(w/2+dx, w), fraction(h/2+dy, h)
	case GradientRadial:
		at := g.Center.Place(size, Size{})
		cx, cy := float64(at.X), float64(at.Y)
		rx, ry := radialRadii(g.Circle, g.Extent, cx, cy, w, h)
		line = rx
		p.CX, p.CY = fraction(cx, w), fraction(cy, h)
		p.RX, p.RY = fraction(rx, w), fraction(ry, h)
		if rx > 0 && ry > 0 {
			for _, corner := range [4][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}} {
				reach = max(reach, math.Hypot((corner[0]-cx)/rx, (corner[1]-cy)/ry))
			}
		}
	case GradientConic:
		at := g.Center.Place(size, Size{})
		p.CX, p.CY = fraction(float64(at.X), w), fraction(float64(at.Y), h)
		p.Angle = g.Angle
	}
	stops := resolveStops(g.Stops, line)
	first, last := stops[0].Offset, stops[len(stops)-1].Offset
	if period := last - first; g.Repeating && period > 0 {
		stops = repeatStops(stops, period, float32(reach))
	}
	if g.Kind == GradientRadial {
		end := min(max(stops[len(stops)-1].Offset, 1), float32(reach))
		p.RX, p.RY = p.RX*end, p.RY*end
		for i := range stops {
			stops[i].Offset /= end
		}
	}
	p.Stops = refMixStops(refClipStops(stops), g.Space)
	return p, true
}

func TestGradientPaintParity(t *testing.T) {
	spaces := []ColorSpace{
		ColorSpaceOklab,
		ColorSpaceOklch,
		ColorSpaceLinearSRGB,
		ColorSpaceSRGB,
		blendChannels,
	}
	stopSets := []struct {
		name  string
		stops []ColorStop
	}{
		{"empty", nil},
		{"single", []ColorStop{{Color: RGB(0x2563eb)}}},
		{"contrasting_2stop", []ColorStop{{Color: RGB(0x2563eb)}, {Color: RGB(0xf97316)}}},
		{"complementary_2stop", []ColorStop{{Color: RGB(0x0000ff)}, {Color: RGB(0xffff00)}}},
		{"close_2stop", []ColorStop{{Color: RGB(0x2563eb)}, {Color: RGB(0x2664ec)}}},
		{"identical_2stop", []ColorStop{{Color: RGB(0x2563eb)}, {Color: RGB(0x2563eb)}}},
		{"achromatic_2stop", []ColorStop{{Color: RGB(0x000000)}, {Color: RGB(0xffffff)}}},
		{"grey_to_color", []ColorStop{{Color: RGB(0x808080)}, {Color: RGB(0xec4899)}}},
		{"same_rgb_fade", []ColorStop{{Color: RGBA(0x2563eb, 0.85)}, {Color: RGBA(0x2563eb, 0.15)}}},
		{"same_rgb_zero_alpha_start", []ColorStop{{Color: RGBA(0x2563eb, 0)}, {Color: RGBA(0x2563eb, 0.5)}}},
		{"same_rgb_zero_alpha_end", []ColorStop{{Color: RGBA(0x2563eb, 0.5)}, {Color: RGBA(0x2563eb, 0)}}},
		{"transparent_to_accent", []ColorStop{{Color: Transparent}, {Color: RGBA(0x2563eb, 0.12)}}},
		{"accent_to_transparent", []ColorStop{{Color: RGBA(0x2563eb, 0.12)}, {Color: Transparent}}},
		{"zero_to_zero", []ColorStop{{Color: Transparent}, {Color: 0}}},
		{"semi_equal_alpha", []ColorStop{{Color: 0x2563eb80}, {Color: 0xf9731680}}},
		{"semi_diff_alpha", []ColorStop{{Color: 0x2563eb40}, {Color: 0xf97316c0}}},
		{"multi_3stop", []ColorStop{{Color: RGB(0x2563eb)}, {Color: RGB(0x10b981)}, {Color: RGB(0xec4899)}}},
		{"out_of_range_both", []ColorStop{{Color: RGB(0x2563eb), At: Pct(-25)}, {Color: RGB(0xf97316), At: Pct(125)}}},
		{"out_of_range_neg_only", []ColorStop{{Color: RGB(0x2563eb), At: Pct(-50)}, {Color: RGB(0xf97316), At: Pct(-10)}}},
		{"out_of_range_pos_only", []ColorStop{{Color: RGB(0x2563eb), At: Pct(110)}, {Color: RGB(0xf97316), At: Pct(160)}}},
		{"partial_interior", []ColorStop{{Color: RGB(0x2563eb), At: Pct(20)}, {Color: RGB(0xf97316), At: Pct(80)}}},
		{"hard_stop_and_lengths", []ColorStop{
			{Color: RGB(0xff0000), At: Pt(0)},
			{Color: RGB(0xff0000), At: Pt(40)},
			{Color: RGB(0x00ff00), At: Pt(40)},
			{Color: RGB(0x0000ff), At: Pct(100)},
		}},
		{"repeating_stripes", []ColorStop{
			{Color: RGB(0x2563eb), At: Pct(0)},
			{Color: RGB(0x10b981), At: Pct(15)},
			{Color: RGB(0xf97316), At: Pct(25)},
		}},
	}

	templates := []struct {
		name string
		g    Gradient
	}{
		{"linear_90", Gradient{Kind: GradientLinear, Angle: 90}},
		{"linear_135", Gradient{Kind: GradientLinear, Angle: 135}},
		{"linear_to_top_right", Gradient{Kind: GradientLinear, ToCorner: ToTopRight}},
		{"linear_repeating", Gradient{Kind: GradientLinear, Angle: 45, Repeating: true}},
		{"radial_default", Gradient{Kind: GradientRadial}},
		{"radial_circle_closest", Gradient{Kind: GradientRadial, Circle: true, Extent: ExtentClosestSide}},
		{"radial_ellipse_farthest_side", Gradient{Kind: GradientRadial, Extent: ExtentFarthestSide}},
		{"radial_repeating", Gradient{Kind: GradientRadial, Circle: true, Extent: ExtentClosestSide, Repeating: true}},
		{"conic_0", Gradient{Kind: GradientConic, Angle: 0}},
		{"conic_90_repeating", Gradient{Kind: GradientConic, Angle: 90, Repeating: true}},
	}

	size := Size{Width: 320, Height: 120}
	for _, tmpl := range templates {
		for _, sp := range spaces {
			for _, ss := range stopSets {
				g := tmpl.g
				g.Space = sp
				g.Stops = ss.stops

				got, gotOK := g.Paint(size)
				want, wantOK := refGradientPaint(&g, size)
				if gotOK != wantOK {
					t.Fatalf("%s/%d/%s: ok = %v, want %v", tmpl.name, sp, ss.name, gotOK, wantOK)
				}
				if !got.Equal(&want) {
					t.Fatalf("%s/%d/%s: GradientPaint mismatch:\ngot  (%d stops): %+v\nwant (%d stops): %+v",
						tmpl.name, sp, ss.name, len(got.Stops), got, len(want.Stops), want)
				}
			}
		}
	}
}

func TestClipStopsParity(t *testing.T) {
	cases := [][]GradientStop{
		{{0, RGB(0xff0000)}, {1, RGB(0x0000ff)}},
		{{0, RGB(0xff0000)}, {0.5, RGB(0x00ff00)}, {1, RGB(0x0000ff)}},
		{{-0.5, RGB(0xff0000)}, {1.5, RGB(0x0000ff)}},
		{{-0.5, RGB(0xff0000)}, {-0.1, RGB(0x0000ff)}},
		{{1.1, RGB(0xff0000)}, {1.5, RGB(0x0000ff)}},
		{{0.2, RGB(0xff0000)}, {0.8, RGB(0x0000ff)}},
		{{0, RGB(0xff0000)}, {1.2, RGB(0x00ff00)}, {1, RGB(0x0000ff)}},
		{{0, RGB(0xff0000)}, {-0.2, RGB(0x00ff00)}, {1, RGB(0x0000ff)}},
	}
	for i, stops := range cases {
		got := clipStops(stops)
		want := refClipStops(stops)
		if len(got) != len(want) {
			t.Fatalf("case %d: len = %d, want %d\ngot:  %v\nwant: %v", i, len(got), len(want), got, want)
		}
		for j := range got {
			if got[j] != want[j] {
				t.Fatalf("case %d stop %d: got %+v, want %+v", i, j, got[j], want[j])
			}
		}
	}
}

func TestGradientPaintAllocs(t *testing.T) {
	size := Size{Width: 320, Height: 64}
	cases := []struct {
		name      string
		g         Gradient
		minStops  int
		wantAlloc float64
	}{
		{
			name: "srgb_opaque_2stop",
			g: Gradient{
				Kind:  GradientLinear,
				Angle: 90,
				Space: ColorSpaceSRGB,
				Stops: []ColorStop{{Color: RGB(0x2563eb)}, {Color: RGB(0xf97316)}},
			},
			minStops:  2,
			wantAlloc: 0,
		},
		{
			name: "srgb_equal_semi_alpha_2stop",
			g: Gradient{
				Kind:  GradientLinear,
				Angle: 90,
				Space: ColorSpaceSRGB,
				Stops: []ColorStop{{Color: 0x2563eb80}, {Color: 0xf9731680}},
			},
			minStops:  2,
			wantAlloc: 0,
		},
		{
			name: "oklab_same_rgb_fade_2stop",
			g: Gradient{
				Kind:  GradientLinear,
				Angle: 180,
				Space: ColorSpaceOklab,
				Stops: []ColorStop{{Color: RGBA(0x2563eb, 0.85)}, {Color: RGBA(0x2563eb, 0.15)}},
			},
			minStops:  2,
			wantAlloc: 0,
		},
		{
			name: "oklab_close_colors_2stop",
			g: Gradient{
				Kind:  GradientLinear,
				Angle: 90,
				Space: ColorSpaceOklab,
				Stops: []ColorStop{{Color: RGB(0x2563eb)}, {Color: RGB(0x2664ec)}},
			},
			minStops:  2,
			wantAlloc: 0,
		},
		{
			name: "oklab_contrasting_2stop_cached",
			g: Gradient{
				Kind:  GradientLinear,
				Angle: 135,
				Space: ColorSpaceOklab,
				Stops: []ColorStop{{Color: RGB(0x2563eb)}, {Color: RGB(0xf97316)}},
			},
			minStops:  3,
			wantAlloc: 0,
		},
		{
			name: "oklab_out_of_range_2stop_cached",
			g: Gradient{
				Kind:  GradientLinear,
				Angle: 90,
				Space: ColorSpaceOklab,
				Stops: []ColorStop{{Color: RGB(0x2563eb), At: Pct(-25)}, {Color: RGB(0xf97316), At: Pct(125)}},
			},
			minStops:  3,
			wantAlloc: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			allocs := testing.AllocsPerRun(50, func() {
				p, ok := tc.g.Paint(size)
				if !ok || len(p.Stops) < tc.minStops {
					t.Fatal("unexpected paint result")
				}
			})
			if allocs != tc.wantAlloc {
				t.Fatalf("%s allocated %.2f times, want %.0f", tc.name, allocs, tc.wantAlloc)
			}
		})
	}
}
