//go:build linux && !android

package linux

import "testing"

func TestQuantizeScaleBoundsAnimatedScales(t *testing.T) {
	seen := map[float64]bool{}
	for i := range 100_000 {
		s := 0.92 + 0.08*float64(i)/100_000
		q := quantizeScale(s)
		if d := q - s; d > 0.5/scaleSteps || d < -0.5/scaleSteps {
			t.Fatalf("quantizeScale(%v) = %v, off by %v", s, q, d)
		}
		seen[q] = true
	}
	steps := scaleSteps
	if want := int(0.08*steps) + 2; len(seen) > want {
		t.Errorf("an animation from 0.92 to 1 meets %d scales, want at most %d", len(seen), want)
	}
	for _, s := range []float64{0, 1, 2, -1} {
		if q := quantizeScale(s); q != s {
			t.Errorf("quantizeScale(%v) = %v, want it unchanged", s, q)
		}
	}
}
