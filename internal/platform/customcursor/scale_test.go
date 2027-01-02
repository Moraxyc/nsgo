package customcursor

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestScalePixels(t *testing.T) {
	makePix := func(side int) []byte {
		pix := make([]byte, side*side*4)
		for i := 0; i < len(pix); i += 4 {
			pix[i] = 0x10
			pix[i+1] = 0x20
			pix[i+2] = 0x30
			pix[i+3] = 0xff
		}
		return pix
	}

	// Acceptance cases from #7668: a 16x16 pt cursor at every scale measures
	// 16x16 points (within rounding to a pixel) with its hotspot on the same point.
	hot := driver.Point{X: 8, Y: 8}
	for _, tc := range []struct {
		name      string
		srcSide   int
		density   float32
		scale     float32
		wantSide  int
		wantHotX  int
		wantHotY  int
		unchanged bool
	}{
		{"1x at 1", 16, 1, 1, 16, 8, 8, true},
		{"2x at 2", 32, 2, 2, 32, 16, 16, true},
		{"3x at 3", 48, 3, 3, 48, 24, 24, true},
		{"1x at 1.25", 16, 1, 1.25, 20, 10, 10, false},
		{"2x at 1.5", 32, 2, 1.5, 24, 12, 12, false},
		{"3x at 2.5", 48, 3, 2.5, 40, 20, 20, false},
		{"1x alone at 2", 16, 1, 2, 32, 16, 16, false},
		{"2x alone at 1", 32, 2, 1, 16, 8, 8, false},
		{"2x at 3", 32, 2, 3, 48, 24, 24, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := makePix(tc.srcSide)
			got, w, h, effDensity := ScalePixels(src, tc.srcSide, tc.srcSide, tc.density, tc.scale)
			if tc.unchanged && &got[0] != &src[0] {
				t.Fatalf("expected unchanged pixel buffer when density == scale")
			}
			if !tc.unchanged && &got[0] == &src[0] {
				t.Fatalf("expected resampled pixels when density (%g) != scale (%g)", tc.density, tc.scale)
			}
			if w != tc.wantSide || h != tc.wantSide {
				t.Fatalf("size = %dx%d, want %dx%d", w, h, tc.wantSide, tc.wantSide)
			}
			hx, hy := driver.ClampHotspotPixels(hot, w, h, effDensity)
			if hx != tc.wantHotX || hy != tc.wantHotY {
				t.Fatalf("hotspot = (%d, %d), want (%d, %d)", hx, hy, tc.wantHotX, tc.wantHotY)
			}
		})
	}
}
