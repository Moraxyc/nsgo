package driver

import (
	"slices"
	"testing"
)

type fakeCanvasDither struct{ enabled int }

func (f *fakeCanvasDither) EnableCanvasDither() { f.enabled++ }

// Only turning dithering on connects the backend's dithering, before the ops that need it, and a backend without one records them all the same.
func TestSetDitherConnectsTheBackend(t *testing.T) {
	old := CanvasDitherHost
	t.Cleanup(func() { CanvasDitherHost = old })
	fake := &fakeCanvasDither{}
	CanvasDitherHost = fake
	var d Drawing
	d.Save().SetLineWidth(2).FillRect(0, 0, 4, 4).SetDither(false).Restore()
	if fake.enabled != 0 {
		t.Fatalf("a drawing that does not dither connected the backend's dithering %d times", fake.enabled)
	}
	d.SetDither(true)
	if fake.enabled != 1 {
		t.Fatalf("SetDither(true) connected the backend's dithering %d times, want once", fake.enabled)
	}
	for _, host := range []any{nil, fake} {
		CanvasDitherHost = host
		var d Drawing
		d.SetDither(true).FillRect(0, 0, 4, 4)
		if !slices.ContainsFunc(d.Ops, DrawOp.Dither) {
			t.Errorf("host %T: the fill after SetDither(true) does not dither", host)
		}
	}
}
