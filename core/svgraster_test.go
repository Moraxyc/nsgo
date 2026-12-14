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
	if px := img.RGBAAt(16, 16); px.R != 0xff || px.G != 0 || px.B != 0 || px.A != 0xff {
		t.Fatalf("center = %v, want opaque red", px)
	}

	// currentColor uses color, or black when color is zero.
	cur := MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="currentColor"/></svg>`))
	black, err := RasterizeSVG(cur, 8, 8, 0)
	if err != nil {
		t.Fatal(err)
	}
	if px := black.RGBAAt(4, 4); px.R != 0 || px.G != 0 || px.B != 0 || px.A != 0xff {
		t.Fatalf("currentColor(0) = %v, want opaque black", px)
	}
	tinted, err := RasterizeSVG(cur, 8, 8, RGBA(0xff0000, 0.5))
	if err != nil {
		t.Fatal(err)
	}
	px := tinted.RGBAAt(4, 4)
	if px.A < 0x7e || px.A > 0x82 || px.R != px.A || px.G != 0 || px.B != 0 {
		t.Fatalf("currentColor(RGBA(0xff0000, 0.5)) = %v, want premultiplied ~50%% red", px)
	}

	// Non-square viewBox is fitted and centered with aspect ratio kept by default.
	wide := MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 10"><rect width="20" height="10" fill="#00ff00"/></svg>`))
	fitted, err := RasterizeSVG(wide, 40, 40, 0)
	if err != nil {
		t.Fatal(err)
	}
	if top := fitted.RGBAAt(20, 2); top.A != 0 {
		t.Fatalf("top letterbox pixel = %v, want transparent", top)
	}
	if mid := fitted.RGBAAt(20, 20); mid.R != 0 || mid.G != 0xff || mid.B != 0 || mid.A != 0xff {
		t.Fatalf("middle pixel = %v, want opaque green", mid)
	}

	// preserveAspectRatio="none" stretches to fill the target bounds.
	stretchedSVG := MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 10" preserveAspectRatio="none"><rect width="20" height="10" fill="#0000ff"/></svg>`))
	stretched, err := RasterizeSVG(stretchedSVG, 40, 40, 0)
	if err != nil {
		t.Fatal(err)
	}
	if top := stretched.RGBAAt(20, 2); top.R != 0 || top.G != 0 || top.B != 0xff || top.A != 0xff {
		t.Fatalf("stretched top pixel = %v, want opaque blue", top)
	}

	// Zero-value SVG returns an empty transparent bitmap without panicking.
	blank, err := RasterizeSVG(&SVG{}, 8, 8, 0)
	if err != nil {
		t.Fatalf("zero-value SVG error = %v, want nil", err)
	}
	if px := blank.RGBAAt(4, 4); px.A != 0 {
		t.Fatalf("zero-value SVG pixel = %v, want transparent", px)
	}
}

func TestRasterizeSVGBounds(t *testing.T) {
	svg := MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#ff0000"/></svg>`))
	cases := []struct {
		name string
		svg  *SVG
		w, h int
	}{
		{"nil svg", nil, 32, 32},
		{"zero width", svg, 0, 32},
		{"zero height", svg, 32, 0},
		{"negative width", svg, -1, 32},
		{"negative height", svg, 32, -1},
		{"width over max side", svg, 8193, 1},
		{"height over max side", svg, 1, 8193},
		{"over max pixels square", svg, 4097, 4097},
		{"over max pixels wide", svg, 8192, 4096},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := RasterizeSVG(tc.svg, tc.w, tc.h, 0); err == nil {
				t.Fatalf("RasterizeSVG(%d, %d) succeeded, want error", tc.w, tc.h)
			}
		})
	}
}
