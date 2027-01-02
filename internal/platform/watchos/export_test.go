//go:build ios && nsgotest

package watchos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// UseRealServicesForTest disables nsgotest's in-memory clipboard and file-action
// interception for the next watchOS test app opened during t so service calls
// reach watchOS's surface and environment directly.
func UseRealServicesForTest(t *testing.T) {
	t.Helper()
	prev := testRealServices.Swap(true)
	t.Cleanup(func() { testRealServices.Store(prev) })
}

// AnimatedForTest returns the animated values the view with testID last took, read on the main thread, and whether it has any.
func AnimatedForTest(testID string) (driver.AnimatedValues, bool) {
	var (
		v  driver.AnimatedValues
		ok bool
	)
	onMainSync(func() {
		for _, vw := range s.views {
			if vw != nil && !vw.deleted && vw.viewProps().TestID == testID && vw.animated != nil {
				v, ok = *vw.animated, true
				return
			}
		}
	})
	return v, ok
}

// RotateCrownForTest drives a Digital Crown rotation sequence through hostCrown
// inside a scripted test scope: the first delta begins the gesture, subsequent
// deltas update it, and a trailing idle report ends it.
func RotateCrownForTest(deltas ...float64) {
	if len(deltas) == 0 {
		return
	}
	scriptedOnMain(func() {
		for i, d := range deltas {
			phase := crownChanged
			if i == 0 {
				phase = crownBegan
			}
			hostCrown(phase, d, d*60)
		}
		hostCrown(crownEnded, 0, 0)
	})
}

// WatchHIDAvailableForTest reports whether the watchOS simulator native HID
// touch path is active on the current test host.
func WatchHIDAvailableForTest() bool {
	return watchHIDReady()
}

// SendTextForTest delivers a hostText callback (textChanged or textSubmitted)
// for the field with testID inside a scripted test scope and returns whether
// the field was found.
func SendTextForTest(testID, text string, submit bool) bool {
	var found bool
	scriptedOnMain(func() {
		for _, vw := range s.views {
			v := viewOf(vw)
			if v != nil && !v.deleted && v.viewProps().TestID == testID && v.field != nil {
				found = true
				kind := textChanged
				if submit {
					kind = textSubmitted
				}
				var p *byte
				if len(text) > 0 {
					b := []byte(text)
					p = &b[0]
				}
				hostText(uint32(v.hostID), kind, p, len(text))
				return
			}
		}
	})
	return found
}

// MeasureSymbolForTest measures c as the core does before it mounts a
// native symbol.
func MeasureSymbolForTest(c driver.SymbolConfig) (driver.SymbolMetrics, bool) {
	var sf surface
	return sf.MeasureSymbol(c)
}

// SymbolForTest returns the SF Symbol the view with testID last sent the
// host, read on the main thread.
func SymbolForTest(testID string) (driver.SymbolConfig, bool) {
	var (
		c  driver.SymbolConfig
		ok bool
	)
	onMainSync(func() {
		for _, n := range s.views {
			if v := viewOf(n); v != nil && !v.deleted && v.viewProps().TestID == testID && v.symbol != nil {
				c, ok = *v.symbol, true
				return
			}
		}
	})
	return c, ok
}

// ActiveBackgroundTimeHoldsForTest returns the number of currently active
// background time holds tracked by the watchOS surface.
func ActiveBackgroundTimeHoldsForTest() int {
	return s.backgroundTime.activeCount()
}

// TotalBackgroundTimeActivitiesForTest returns the number of live expiring
// activities (active or within expiry grace) tracked by the watchOS surface.
func TotalBackgroundTimeActivitiesForTest() int {
	return s.backgroundTime.totalCount()
}

// SetLifecycleForTest delivers a hostLifecycle transition on the main thread
// (0 active, 1 inactive, 2 background) so simulator tests can exercise leaving
// and returning to the screen.
func SetLifecycleForTest(state uint8) {
	onMainSync(func() { hostLifecycle(state) })
}

// ExpireAllBackgroundTimeForTest triggers the expiry path on every currently
// held background time activity on the watchOS surface.
func ExpireAllBackgroundTimeForTest() {
	s.backgroundTime.mu.Lock()
	acts := make([]*watchExpiringActivity, 0, len(s.backgroundTime.holds))
	for _, a := range s.backgroundTime.holds {
		acts = append(acts, a)
	}
	s.backgroundTime.mu.Unlock()
	for _, a := range acts {
		a.run(true)
	}
}
