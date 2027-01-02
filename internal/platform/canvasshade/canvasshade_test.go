package canvasshade

import (
	"image"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

func shader() driver.ShaderPaint {
	return driver.NewShaderPaint(&driver.Shader{Program: &driver.ShaderProgram{IR: &shaderir.Program{}}, Lanes: []float64{7}})
}

func TestPlanShaderRectUnderTransform(t *testing.T) {
	op := driver.DrawOp{Kind: driver.DrawShader, Shader: shader(), X: 10, Y: 20, W: 30, H: 40}
	// Two pixels a point, then moved by (5, 6) pixels.
	m := Affine{A: 2, D: 2, E: 5, F: 6}
	p, ok := Plan(nil, &op, m, image.Rect(0, 0, 1000, 1000), Image{})
	if !ok {
		t.Fatal("planned nothing")
	}
	if want := image.Rect(25, 46, 85, 126); p.Bounds != want {
		t.Fatalf("bounds %v, want %v", p.Bounds, want)
	}
	if p.Size != [2]float64{30, 40} || p.Scale != 2 {
		t.Fatalf("size %v scale %v", p.Size, p.Scale)
	}
	last := p.Vertices[4] // the far corner
	if last.X != 60 || last.Y != 80 || last.PosX != 30 || last.PosY != 40 || last.DstX != 60 || last.DstY != 80 {
		t.Fatalf("far corner %+v", last)
	}
	lanes := p.Lanes(1, func(int) (float64, float64) { return 3, 4 })
	if want := []float64{30, 40, 2, 3, 4, 7}; !equal(lanes, want) {
		t.Fatalf("lanes %v, want %v", lanes, want)
	}
}

func TestPlanClipsAndSkips(t *testing.T) {
	op := driver.DrawOp{Kind: driver.DrawShader, Shader: shader(), X: 0, Y: 0, W: 100, H: 100}
	p, ok := Plan(nil, &op, Affine{A: 1, D: 1}, image.Rect(10, 10, 20, 30), Image{})
	if !ok || p.Bounds != image.Rect(10, 10, 20, 30) {
		t.Fatalf("clipped to %v, %v", p.Bounds, ok)
	}
	if v := p.Vertices[0]; v.X != -10 || v.Y != -10 || v.PosX != 0 {
		t.Fatalf("first corner %+v", v)
	}
	if _, ok := Plan(nil, &op, Affine{A: 1, D: 1, E: 500}, image.Rect(0, 0, 100, 100), Image{}); ok {
		t.Fatal("planned a pass outside the clip")
	}
	plain := driver.DrawOp{Kind: driver.DrawShader, X: 0, Y: 0, W: 10, H: 10}
	if _, ok := Plan(nil, &plain, Affine{A: 1, D: 1}, image.Rect(0, 0, 100, 100), Image{}); ok {
		t.Fatal("planned an op with no shader")
	}
}

// TestPlanAnchorsDitheredPasses has the pass start on the pattern's period
// whatever the clip, with its shapes where they were.
func TestPlanAnchorsDitheredPasses(t *testing.T) {
	plan := func(dither bool, clip image.Rectangle) Pass {
		d := driver.NewDrawing(nil).SetDither(dither).DrawShader(shader(), 3, 5, 40, 30)
		p, ok := Plan(d, &d.Ops[0], Affine{A: 1, D: 1}, clip, Image{})
		if !ok {
			t.Fatal("no pass")
		}
		return p
	}
	clip := image.Rect(-5, 11, 29, 100)
	off, on := plan(false, clip), plan(true, clip)
	if want := image.Rect(3, 11, 29, 35); off.Bounds != want {
		t.Errorf("bounds %v, want %v", off.Bounds, want)
	}
	if want := image.Rect(0, 8, 32, 40); on.Bounds != want {
		t.Errorf("dithered, bounds %v, want %v", on.Bounds, want)
	}
	for i := range on.Vertices {
		if on.Vertices[i].X != off.Vertices[i].X+3 || on.Vertices[i].Y != off.Vertices[i].Y+3 {
			t.Errorf("vertex %d moved from %v to %v", i, off.Vertices[i], on.Vertices[i])
		}
	}
	if b := plan(true, image.Rect(-9000, -9000, 9000, 9000)).Bounds; b.Dx() > maxSide || b.Dy() > maxSide {
		t.Errorf("bounds %v are past the longest side", b)
	}
}

func TestPlanAtlasSprites(t *testing.T) {
	img := driver.ImageSource{URI: "atlas.png"}
	d := driver.NewDrawing(nil).SetShader(shader()).DrawAtlas(
		img,
		[]driver.AtlasSprite{{
			Rect:      driver.Bounds{Origin: driver.Point{X: 8, Y: 0}, Size: driver.Size{Width: 8, Height: 4}},
			Transform: driver.AtlasTransform{B: 2, C: -2, TX: 50, TY: 10},
			Color:     driver.Color(0xff008080),
		}},
	)
	p, ok := Plan(d, &d.Ops[0], Affine{A: 1, D: 1}, image.Rect(0, 0, 200, 200), Image{W: 16, H: 4, PixelsW: 32, PixelsH: 8})
	if !ok {
		t.Fatal("planned nothing")
	}
	if len(p.Images) != 1 || p.Images[0].URI != "atlas.png" || p.Size != [2]float64{16, 4} || p.Scale != 2 {
		t.Fatalf("images %v size %v scale %v", p.Images, p.Size, p.Scale)
	}
	// Rotated a quarter turn and doubled: the sprite's (8, 4) corner, its
	// right bottom, lands at (50 - 8, 10 + 16).
	far := p.Vertices[4]
	x, y := far.X+float32(p.Bounds.Min.X), far.Y+float32(p.Bounds.Min.Y)
	if math.Abs(float64(x-42)) > 1e-4 || math.Abs(float64(y-26)) > 1e-4 || far.PosX != 16 || far.PosY != 4 || far.DstX != 32 || far.DstY != 8 {
		t.Fatalf("far corner at %v, %v: %+v", x, y, far)
	}
	wantA := float32(128.0 / 255.0)
	if math.Abs(float64(far.A-wantA)) > 1e-5 || math.Abs(float64(far.R-wantA)) > 1e-5 || far.G != 0 || math.Abs(float64(far.B-wantA*wantA)) > 1e-5 {
		t.Fatalf("sprite color %+v", far)
	}
}

func TestPackFlipsForOpenGL(t *testing.T) {
	op := driver.DrawOp{Kind: driver.DrawShader, Shader: shader(), X: 0, Y: 0, W: 10, H: 10}
	p, _ := Plan(nil, &op, Affine{A: 1, D: 1}, image.Rect(0, 0, 10, 10), Image{})
	up, down := p.Pack(nil, false), p.Pack(nil, true)
	if len(up) != 6*Floats || up[0] != -1 || up[1] != 1 || down[1] != -1 {
		t.Fatalf("packed %v and %v", up[:2], down[:2])
	}
}

func TestAffineInvert(t *testing.T) {
	m := Affine{A: 0.8, B: 0.6, C: -1.2, D: 1.6, E: 3, F: -4}
	id := m.Then(m.Invert())
	for _, v := range [...][2]float64{{id.A, 1}, {id.B, 0}, {id.C, 0}, {id.D, 1}, {id.E, 0}, {id.F, 0}} {
		if math.Abs(v[0]-v[1]) > 1e-9 {
			t.Fatalf("m after its inverse is %+v", id)
		}
	}
}

func equal(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func BenchmarkPlanAndPackAtlas(b *testing.B) {
	img := driver.ImageSource{URI: "atlas.png"}
	sprites := make([]driver.AtlasSprite, 200)
	for i := range sprites {
		sprites[i] = driver.AtlasSprite{
			Rect:      driver.Bounds{Origin: driver.Point{X: driver.Points((i % 16) * 16), Y: driver.Points((i / 16) * 16)}, Size: driver.Size{Width: 16, Height: 16}},
			Transform: driver.AtlasTransform{A: 1.5, D: 1.5, TX: float32((i % 20) * 24), TY: float32((i / 20) * 24)},
			Color:     driver.Color(0xff8040ff),
		}
	}
	d := driver.NewDrawing(nil).SetShader(shader()).DrawAtlas(img, sprites)
	m := Affine{A: 2, D: 2, E: 10, F: 20}
	clip := image.Rect(0, 0, 1920, 1080)
	info := Image{W: 256, H: 256, PixelsW: 512, PixelsH: 512}
	b.Run("Plan", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			p, ok := Plan(d, &d.Ops[0], m, clip, info)
			if !ok {
				b.Fatal("planned nothing")
			}
			_ = p
		}
	})
	p, _ := Plan(d, &d.Ops[0], m, clip, info)
	buf := make([]float32, 0, len(p.Vertices)*Floats)
	b.Run("Pack", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			buf = p.Pack(buf[:0], false)
		}
	})
}
