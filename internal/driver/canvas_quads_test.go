package driver

import (
	"image"
	"math"
	"slices"
	"testing"
)

// unitQuad is two triangles over the parallelogram t maps the unit square to, showing a 16 by 16 image.
func unitQuad(t AtlasTransform, c Color) []CanvasVertex {
	at := func(u, v float32) CanvasVertex {
		return CanvasVertex{Position: Point{X: Points(t.A*u + t.C*v + t.TX), Y: Points(t.B*u + t.D*v + t.TY)}, TexCoord: Point{X: Points(16 * u), Y: Points(16 * v)}, Color: c}
	}
	return []CanvasVertex{at(0, 0), at(1, 0), at(1, 1), at(0, 0), at(1, 1), at(0, 1)}
}

func spun(x, y, w, h, angle float64) AtlasTransform {
	sin, cos := math.Sincos(angle)
	return AtlasTransform{A: float32(w * cos), B: float32(w * sin), C: float32(-h * sin), D: float32(h * cos), TX: float32(x), TY: float32(y)}
}

func TestVertexQuadsMapTheirCorners(t *testing.T) {
	src := ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 16, 16))}
	for _, m := range []AtlasTransform{
		{A: 16, D: 16}, spun(2000, 1200, 16, 24, .3), spun(-5, 7, -16, 16, 2), {A: 0, B: 30, C: -20, D: 0, TX: 9}, {A: 10, B: 4, C: 7, D: 12, TX: 1, TY: 2},
	} {
		v := append(unitQuad(m, RGBA(0xff0000, .5)), unitQuad(spun(1, 2, 3, 4, 5), 0)...)
		d := NewDrawing(nil).DrawVertices(src, v)
		sprites, ok := d.VertexQuads(&d.Ops[0], nil)
		if !ok || len(sprites) != 2 {
			t.Fatalf("%+v: VertexQuads = %v, %v", m, sprites, ok)
		}
		if sprites[0].Color != RGBA(0xff0000, .5) || sprites[1].Color != 0 {
			t.Errorf("%+v: colors %v and %v", m, sprites[0].Color, sprites[1].Color)
		}
		for i, p := range v {
			s := sprites[i/6]
			x, y := float32(p.TexCoord.X-s.Rect.Origin.X), float32(p.TexCoord.Y-s.Rect.Origin.Y)
			gx, gy := s.Transform.A*x+s.Transform.C*y+s.Transform.TX, s.Transform.B*x+s.Transform.D*y+s.Transform.TY
			if math.Abs(float64(gx-float32(p.Position.X))) > .001 || math.Abs(float64(gy-float32(p.Position.Y))) > .001 {
				t.Errorf("%+v: vertex %d at %v,%v, want %v", m, i, gx, gy, p.Position)
			}
		}
	}
}

func TestSpritesAbut(t *testing.T) {
	quads := func(m ...AtlasTransform) []AtlasSprite {
		var v []CanvasVertex
		for _, m := range m {
			v = append(v, unitQuad(m, 0)...)
		}
		d := NewDrawing(nil).DrawVertices(ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 16, 16))}, v)
		sprites, ok := d.VertexQuads(&d.Ops[0], nil)
		if !ok {
			t.Fatal("the mesh is no quads")
		}
		return sprites
	}
	// beside is a quad past the right edge of spun(x, y, w, h, angle).
	beside := func(x, y, w, h, angle, gap, down, w2, h2 float64) AtlasTransform {
		sin, cos := math.Sincos(angle)
		return spun(x+(w+gap)*cos-down*sin, y+(w+gap)*sin+down*cos, w2, h2, angle)
	}
	for angle := 0.; angle < 2*math.Pi; angle += .0731 {
		base := spun(1500, 900, 40, 30, angle)
		for _, tc := range []struct {
			name string
			with AtlasTransform
			want bool
		}{
			{"the same size", beside(1500, 900, 40, 30, angle, 0, 0, 40, 30), true},
			{"a smaller one halfway down", beside(1500, 900, 40, 30, angle, 0, 10, 20, 10), true},
			{"mirrored", beside(1500, 900, 40, 30, angle, 25, 0, -25, 30), true},
			{"only a corner", beside(1500, 900, 40, 30, angle, 0, 30, 40, 30), false},
			{"a gap", beside(1500, 900, 40, 30, angle, 1, 0, 40, 30), false},
			{"overlapping", beside(1500, 900, 40, 30, angle, -5, 0, 40, 30), false},
			{"on top", base, false},
			{"turned", spun(1500, 900, 40, 30, angle+math.Pi/2+.1), false},
		} {
			if got := SpritesAbut(quads(base, tc.with), 1./128); got != tc.want {
				t.Errorf("angle %.2f, %s: SpritesAbut = %v, want %v", angle, tc.name, got, tc.want)
			}
		}
	}
}

// TestSpritesAbutAmongMany looks for one pair of tiles among strewn particles, which by themselves are none.
func TestSpritesAbutAmongMany(t *testing.T) {
	for _, spin := range []float64{0, 1} {
		var v []CanvasVertex
		for i := range 1000 {
			f := float64(i)
			v = append(v, unitQuad(spun(700+.6*f*math.Cos(f*2.4), 600+.6*f*math.Sin(f*2.4), 16, 16, f*spin), 0)...)
		}
		abut := func(more ...CanvasVertex) bool {
			d := NewDrawing(nil).DrawVertices(ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 16, 16))}, append(slices.Clone(v), more...))
			sprites, ok := d.VertexQuads(&d.Ops[0], nil)
			if !ok {
				t.Fatal("the mesh is no quads")
			}
			return SpritesAbut(sprites, 1./128)
		}
		if abut() {
			t.Errorf("spin %v: strewn particles abut", spin)
		}
		for angle := 0.; angle < 6; angle += .37 {
			sin, cos := math.Sincos(angle)
			if !abut(append(unitQuad(spun(300, 200, 20, 20, angle), 0), unitQuad(spun(300+20*cos, 200+20*sin, 9, 20, angle), 0)...)...) {
				t.Errorf("spin %v, angle %v: two tiles among the particles do not abut", spin, angle)
			}
		}
	}
	// A burst that starts in one place.
	var v []CanvasVertex
	for range 500 {
		v = append(v, unitQuad(spun(5, 5, 16, 16, 0), 0)...)
	}
	d := NewDrawing(nil).DrawVertices(ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 16, 16))}, v)
	if sprites, _ := d.VertexQuads(&d.Ops[0], nil); !SpritesAbut(sprites, 1./128) {
		t.Error("500 quads in one place are compared each with each")
	}
}

func BenchmarkSpritesAbut(b *testing.B) {
	for _, tc := range []struct {
		name string
		spin float64
	}{{"upright", 0}, {"turned", 1}} {
		b.Run(tc.name, func(b *testing.B) {
			var v []CanvasVertex
			for i := range 300 {
				f := float64(i)
				v = append(v, unitQuad(spun(400+f*math.Cos(f*2.4), 300+f*math.Sin(f*2.4), 16, 16, f*tc.spin), 0)...)
			}
			d := NewDrawing(nil).DrawVertices(ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 16, 16))}, v)
			sprites, _ := d.VertexQuads(&d.Ops[0], nil)
			if SpritesAbut(sprites, 1./128) {
				b.Fatal("the quads abut")
			}
			for b.Loop() {
				sprites, _ = d.VertexQuads(&d.Ops[0], sprites[:0])
				SpritesAbut(sprites, 1./128)
			}
		})
	}
}
