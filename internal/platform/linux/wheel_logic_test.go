package linux

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWheelNotchStepFollowsGTK(t *testing.T) {
	for extent, want := range map[driver.Points]driver.Points{0: 1, 100: 22, 400: 54, 800: 86} {
		if got := wheelNotchStep(extent); got != want {
			t.Errorf("wheelNotchStep(%v) = %v, want %v", extent, got, want)
		}
	}
}

func TestTouchpadGlideRateFollowsGTK(t *testing.T) {
	wantDefault := float32(math.Exp(-touchpadDecelerationFriction / 1000))
	if touchpadDecelerationRate != wantDefault {
		t.Fatalf("touchpadDecelerationRate = %v, want %v", touchpadDecelerationRate, wantDefault)
	}
	for _, invalid := range []float32{0, -0.5, 1, 1.5} {
		if got := touchpadGlideRate(invalid); got != touchpadDecelerationRate {
			t.Errorf("touchpadGlideRate(%v) = %v, want %v", invalid, got, touchpadDecelerationRate)
		}
	}
	for _, explicit := range []float32{driver.DecelerationFast, driver.DecelerationNormal, 0.994} {
		if got := touchpadGlideRate(explicit); got != explicit {
			t.Errorf("touchpadGlideRate(%v) = %v, want %v", explicit, got, explicit)
		}
	}
}

func TestWheelScrollUnits(t *testing.T) {
	// GTK 4.8+ authoritative unit reporting:
	if !wheelScrollUnits(0, 5, false, true) {
		t.Fatal("GTK 4.8+ wheel unit with fast spin (dy=5) must stay discrete units")
	}
	if wheelScrollUnits(0, 1, true, true) {
		t.Fatal("GTK 4.8+ surface unit with small delta (dy=1) must stay touchpad points")
	}

	// GTK < 4.8 fallback heuristic:
	if !wheelScrollUnits(0, 1, false, false) {
		t.Fatal("GTK < 4.8 dy=1 should be discrete units")
	}
	if wheelScrollUnits(0, 12, false, false) {
		t.Fatal("GTK < 4.8 dy=12 should be touchpad points")
	}
}

func TestWheelShiftAxis(t *testing.T) {
	dx, dy := wheelShiftAxis(0, 2, true)
	if dx != 2 || dy != 0 {
		t.Fatalf("Shift+vertical = (%v, %v), want (2, 0)", dx, dy)
	}
	// Preserve existing horizontal delta when Shift is held.
	dx, dy = wheelShiftAxis(5, 0, true)
	if dx != 5 || dy != 0 {
		t.Fatalf("Shift+horizontal = (%v, %v), want (5, 0)", dx, dy)
	}
}

func TestWheelPhaseAndDelta(t *testing.T) {
	if got := wheelPhase(true, true); got != driver.GestureBegan {
		t.Fatalf("touchpad first event phase = %v, want GestureBegan", got)
	}
	if got := wheelPhase(true, false); got != driver.GestureChanged {
		t.Fatalf("touchpad next event phase = %v, want GestureChanged", got)
	}
	if got := wheelPhase(false, true); got != driver.GestureChanged {
		t.Fatalf("mouse wheel phase = %v, want GestureChanged", got)
	}

	// GTK scroll down (+1 notch) moves content up (-99).
	if got := wheelContentDelta(0, 1, true); got != (driver.Point{Y: -99}) {
		t.Fatalf("notch down delta = %+v, want {0 -99}", got)
	}
	// GTK scroll right (+12pt touchpad) moves content left (-12pt).
	if got := wheelContentDelta(12, -8, false); got != (driver.Point{X: -12, Y: 8}) {
		t.Fatalf("touchpad delta = %+v, want {-12 8}", got)
	}
}

func TestCtrlWheelPinches(t *testing.T) {
	if ctrlWheelPinches(true) {
		t.Fatal("discrete mouse wheel notches must not be synthesized into EventPinch")
	}
	if !ctrlWheelPinches(false) {
		t.Fatal("continuous touchpad surface-point Ctrl+scroll should synthesize EventPinch")
	}
}
