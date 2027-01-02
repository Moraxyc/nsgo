package linux

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// wheelNotch is how far the content under a view taking the wheel moves
// for a discrete wheel notch: three lines of 33 points, as browsers scroll
// about 100.
const wheelNotch = 99.0

// touchpadScrollFactor is GtkScrolledWindow's MAGIC_SCROLL_FACTOR
// (gtk/gtkscrolledwindow.c): GTK reports GDK_SCROLL_UNIT_SURFACE touchpad
// deltas and decelerate velocities in surface points, and GtkScrolledWindow
// multiplies both by 2.5.
const touchpadScrollFactor = 2.5

// touchpadDecelerationFriction is GtkScrolledWindow's DECELERATION_FRICTION
// (4 per second in GtkKineticScrolling), and touchpadDecelerationRate is its
// per-millisecond velocity retention factor exp(-4/1000).
const (
	touchpadDecelerationFriction         = 4.0
	touchpadDecelerationRate     float32 = 0.9960079893439915
)

// touchpadGlideRate returns the per-millisecond deceleration rate for a Linux
// touchpad glide: an explicit valid ScrollBehavior.DecelerationRate is kept,
// while the default (0) uses GtkScrolledWindow's DECELERATION_FRICTION.
func touchpadGlideRate(rate float32) float32 {
	if rate > 0 && rate < 1 {
		return rate
	}
	return touchpadDecelerationRate
}

// wheelNotchStep is how far a wheel notch scrolls a viewport extent points
// long, as GtkScrolledWindow's get_wheel_detent_scroll_step does:
// extent^(2/3), about 86 points for 800. Whole points keep eased offsets exact.
func wheelNotchStep(extent driver.Points) driver.Points {
	return driver.Points(math.Round(math.Pow(float64(max(extent, 1)), 2.0/3)))
}

// wheelScrollUnits reports whether a GTK scroll event's deltas are discrete
// wheel notches (true) or surface points from a touchpad (false). When GTK 4.8+
// reports the scroll unit authoritatively (unitKnown), inPoints decides
// directly; on older GTK, deltas of at most 3 units are taken as notches.
func wheelScrollUnits(dx, dy float64, inPoints, unitKnown bool) bool {
	if unitKnown {
		return !inPoints
	}
	return !inPoints && math.Abs(dx) <= 3 && math.Abs(dy) <= 3
}

// wheelShiftAxis maps a vertical scroll to the horizontal axis when Shift is
// held and no horizontal delta is already present.
func wheelShiftAxis(dx, dy float64, shift bool) (float64, float64) {
	if shift && dx == 0 {
		return dy, 0
	}
	return dx, dy
}

// wheelPhase returns the gesture phase for a wheel or touchpad scroll step:
// a touchpad gesture begins on its first event and changes on subsequent ones;
// a discrete wheel always reports GestureChanged.
func wheelPhase(touchpad, began bool) driver.GesturePhase {
	if touchpad && began {
		return driver.GestureBegan
	}
	return driver.GestureChanged
}

// ctrlWheelPinches reports whether a Ctrl+scroll event should be synthesized
// into a pinch gesture. Only continuous touchpad surface-point deltas are
// treated as emulated pinch gestures; discrete mouse wheel notches go to
// wheelZoom or OnWheel with their full notch delta.
func ctrlWheelPinches(units bool) bool {
	return !units
}

// wheelContentDelta converts GTK scroll deltas (positive down and right) into
// WheelEvent.Delta (how far content moves, positive down and right).
func wheelContentDelta(dx, dy float64, units bool) driver.Point {
	if units {
		dx *= wheelNotch
		dy *= wheelNotch
	}
	return driver.Point{X: driver.Points(-dx), Y: driver.Points(-dy)}
}
