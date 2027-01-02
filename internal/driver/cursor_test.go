package driver

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

func testPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCustomCursorSelectSource(t *testing.T) {
	image := func(name string) ImageSource { return ImageSource{URI: name} }
	one, two, three := image("1x"), image("2x"), image("3x")
	for _, tc := range []struct {
		name   string
		cursor *CustomCursor
		want   map[float32]int
	}{
		{"1x and 2x", &CustomCursor{Image: one, Image2x: two}, map[float32]int{0: 1, 1: 1, 1.25: 1, 1.49: 1, 1.5: 2, 2: 2, 3: 2, 4: 2}},
		{"1x", &CustomCursor{Image: one}, map[float32]int{1: 1, 2: 1, 3: 1}},
		{"2x", &CustomCursor{Image2x: two}, map[float32]int{1: 2, 2: 2, 3: 2}},
		{"all", &CustomCursor{Image: one, Image2x: two, Image3x: three}, map[float32]int{1: 1, 1.5: 2, 2: 2, 2.25: 2, 2.5: 3, 3: 3, 4: 3}},
		{"1x and 3x", &CustomCursor{Image: one, Image3x: three}, map[float32]int{1: 1, 1.75: 1, 2: 3, 3: 3}},
		{"3x", &CustomCursor{Image3x: three}, map[float32]int{1: 3, 3: 3}},
		{"none", &CustomCursor{}, map[float32]int{1: 0, 3: 0}},
		{"nil", nil, map[float32]int{2: 0}},
	} {
		if empty := tc.cursor.Empty(); empty != (tc.want[3]+tc.want[2] == 0) {
			t.Errorf("%s: Empty() = %v", tc.name, empty)
		}
		for scale, want := range tc.want {
			src, density := tc.cursor.SelectSource(scale)
			uri := map[int]string{1: "1x", 2: "2x", 3: "3x"}[want]
			if density != want || src.URI != uri {
				t.Errorf("%s at %v: %q of density %d, want %q of %d", tc.name, scale, src.URI, density, uri, want)
			}
		}
	}
}

func TestClampHotspot(t *testing.T) {
	nan := Points(math.NaN())
	inf := Points(math.Inf(1))
	ninf := Points(math.Inf(-1))

	for _, tc := range []struct {
		name string
		hot  Point
		size Size
		want Point
	}{
		{"inside", Point{X: 8, Y: 12}, Size{Width: 32, Height: 32}, Point{X: 8, Y: 12}},
		{"negative clamped to zero", Point{X: -5, Y: -1}, Size{Width: 32, Height: 32}, Point{X: 0, Y: 0}},
		{"exceeding bounds clamped to size-1", Point{X: 32, Y: 99}, Size{Width: 32, Height: 24}, Point{X: 31, Y: 23}},
		{"1x1 clamps to 0,0", Point{X: 5, Y: 5}, Size{Width: 1, Height: 1}, Point{X: 0, Y: 0}},
		{"unknown size keeps positive and clamps negative", Point{X: -3, Y: 10}, Size{}, Point{X: 0, Y: 10}},
		{"nan and inf safe", Point{X: nan, Y: inf}, Size{Width: 16, Height: 16}, Point{X: 0, Y: 15}},
		{"neg inf safe", Point{X: ninf, Y: inf}, Size{}, Point{X: 0, Y: 0}},
	} {
		if got := ClampHotspot(tc.hot, tc.size); got != tc.want {
			t.Errorf("%s: ClampHotspot(%v, %v) = %v, want %v", tc.name, tc.hot, tc.size, got, tc.want)
		}
	}
}

func TestClampHotspotPixels(t *testing.T) {
	for _, tc := range []struct {
		hot     Point
		w, h    int
		density float32
		wantX   int
		wantY   int
	}{
		{Point{X: 8, Y: 4}, 32, 32, 1, 8, 4},
		{Point{X: 8, Y: 4}, 64, 64, 2, 16, 8},
		{Point{X: -4, Y: -2}, 32, 32, 1, 0, 0},
		{Point{X: 50, Y: 50}, 32, 24, 1, 31, 23},
		{Point{X: 32, Y: 32}, 64, 64, 2, 63, 63},
		{Point{X: 5, Y: 5}, 0, 0, 1, 0, 0},
	} {
		x, y := ClampHotspotPixels(tc.hot, tc.w, tc.h, tc.density)
		if x != tc.wantX || y != tc.wantY {
			t.Errorf("ClampHotspotPixels(%v, %d, %d, %g) = (%d, %d), want (%d, %d)",
				tc.hot, tc.w, tc.h, tc.density, x, y, tc.wantX, tc.wantY)
		}
	}
}

func TestCustomCursorEqualAndLogicalSize(t *testing.T) {
	png1x := testPNG(t, 24, 18, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	png1xCopy := append([]byte(nil), png1x...)
	png2x := testPNG(t, 48, 36, color.RGBA{R: 10, G: 20, B: 30, A: 255})

	a := &CustomCursor{Image: ImageSource{Data: png1x}, Hotspot: Point{X: 4, Y: 5}, Fallback: CursorCrosshair}
	b := &CustomCursor{Image: ImageSource{Data: png1xCopy}, Hotspot: Point{X: 4, Y: 5}, Fallback: CursorCrosshair}
	if !a.Equal(b) {
		t.Error("CustomCursors with equal byte slices should be Equal")
	}
	if got := a.LogicalSize(); got != (Size{Width: 24, Height: 18}) {
		t.Errorf("LogicalSize(1x PNG) = %v, want 24x18", got)
	}

	only2x := &CustomCursor{Image2x: ImageSource{Data: png2x}}
	if got := only2x.LogicalSize(); got != (Size{Width: 24, Height: 18}) {
		t.Errorf("LogicalSize(2x-only PNG) = %v, want 24x18", got)
	}

	px := image.NewRGBA(image.Rect(0, 0, 20, 12))
	fromPx := &CustomCursor{Image: ImageSource{Pixels: px, Version: 1}}
	if got := fromPx.LogicalSize(); got != (Size{Width: 20, Height: 12}) {
		t.Errorf("LogicalSize(Pixels) = %v, want 20x12", got)
	}
	if fromPx.Equal(&CustomCursor{Image: ImageSource{Pixels: px, Version: 2}}) {
		t.Error("CustomCursors with different pixel Versions must not be Equal")
	}

	// Image3x tells cursors apart as the other densities do, in their cache keys too.
	with3x := &CustomCursor{Image: a.Image, Image3x: ImageSource{Data: png2x}, Hotspot: a.Hotspot, Fallback: a.Fallback}
	if with3x.Equal(a) || with3x.Key() == a.Key() {
		t.Error("a CustomCursor with Image3x must differ from one without")
	}
	px3 := image.NewRGBA(image.Rect(0, 0, 96, 48))
	if sz := (&CustomCursor{Image3x: ImageSource{Pixels: px3}}).LogicalSize(); sz != (Size{Width: 32, Height: 16}) {
		t.Errorf("3x-only LogicalSize = %v, want 32x16", sz)
	}
}

func TestCursorCountAndNames(t *testing.T) {
	seen := make(map[string]Cursor, CursorCount)
	for c := range CursorCount {
		name := c.Name()
		if name == "" {
			t.Errorf("Cursor(%d).Name() is empty", c)
		}
		if prev, dup := seen[name]; dup {
			t.Errorf("Cursor(%d) and Cursor(%d) share name %q", prev, c, name)
		}
		seen[name] = c
	}
	if got := CursorNwseResize.Name(); got != "nwse-resize" {
		t.Errorf("CursorNwseResize.Name() = %q, want nwse-resize", got)
	}
	if got := CursorNeswResize.Name(); got != "nesw-resize" {
		t.Errorf("CursorNeswResize.Name() = %q, want nesw-resize", got)
	}
	if got := CursorCount.Name(); got != "auto" {
		t.Errorf("out-of-range CursorCount.Name() = %q, want auto", got)
	}
}
