package core

import "testing"

func TestRasterizeSVG(t *testing.T) {
	svg := MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#ff0000"/></svg>`))
	img, err := RasterizeSVG(svg, 32, 32, 0)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 32 {
		t.Fatalf("bounds = %v, want 32×32", b)
	}
	if r, g, b, a := img.RGBAAt(16, 16).R, img.RGBAAt(16, 16).G, img.RGBAAt(16, 16).B, img.RGBAAt(16, 16).A; r != 0xff || g != 0 || b != 0 || a != 0xff {
		t.Fatalf("center = %d,%d,%d,%d, want opaque red", r, g, b, a)
	}
	if _, err := RasterizeSVG(svg, 0, 32, 0); err == nil {
		t.Fatal("a zero-sized raster should fail")
	}
}
