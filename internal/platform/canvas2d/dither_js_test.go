//go:build js && wasm

package canvas2d

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestShadowBlurPlan(t *testing.T) {
	if s, sb, r, reach := ShadowBlurPlan(0); s != 1 || sb != 0 || r != 0 || reach != 0 {
		t.Errorf("sigma=0: got (%d, %v, %d, %d), want (1, 0, 0, 0)", s, sb, r, reach)
	}
	if s, sb, r, reach := ShadowBlurPlan(0.4); s != 1 || sb != 0 || r != 0 || reach != 0 {
		t.Errorf("sigma=0.4: got (%d, %v, %d, %d), want (1, 0, 0, 0)", s, sb, r, reach)
	}
	if s, _, r, reach := ShadowBlurPlan(6); s != 1 || r < 21 || reach != r {
		t.Errorf("sigma=6: got scale=%d radius=%d reach=%d", s, r, reach)
	}
	for _, sigma := range []float64{12, 24, 70, 160, 500} {
		s, sb, r, reach := ShadowBlurPlan(sigma)
		if s < 2 || s&(s-1) != 0 {
			t.Errorf("sigma=%v: scale=%d is not a power of two >= 2", sigma, s)
		}
		if sb <= 0 || r <= 0 || r > 45 {
			t.Errorf("sigma=%v: unexpected sigmaBlur=%v radius=%d", sigma, sb, r)
		}
		if reach < int(3*sigma) {
			t.Errorf("sigma=%v: reach=%d is narrower than 3*sigma", sigma, reach)
		}
	}
}

func TestIsTranslucentGradient(t *testing.T) {
	opaque := driver.CanvasLinear(0, 0, 100, 0,
		driver.GradientStop{Color: driver.RGB(0x111111)},
		driver.GradientStop{Offset: 1, Color: driver.RGB(0x222222)},
	)
	translucent := driver.CanvasLinear(0, 0, 100, 0,
		driver.GradientStop{Color: driver.RGBA(0x111111, 0.2)},
		driver.GradientStop{Offset: 1, Color: driver.RGBA(0x111111, 0.05)},
	)
	flat := driver.CanvasLinear(0, 0, 100, 0,
		driver.GradientStop{Color: driver.RGBA(0x111111, 0.2)},
		driver.GradientStop{Offset: 1, Color: driver.RGBA(0x111111, 0.2)},
	)
	if isTranslucentGradient(opaque, 1) {
		t.Error("opaque gradient at alpha 1 reported translucent")
	}
	if !isTranslucentGradient(opaque, 0.5) {
		t.Error("opaque gradient at alpha 0.5 not reported translucent")
	}
	if !isTranslucentGradient(translucent, 1) {
		t.Error("translucent stop gradient at alpha 1 not reported translucent")
	}
	if isTranslucentGradient(flat, 1) {
		t.Error("flat gradient reported translucent")
	}
	if isTranslucentGradient(translucent, 0) {
		t.Error("zero alpha reported translucent")
	}
}
