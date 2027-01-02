package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// DWM draws the host backdrop brush solid dark, not blurred, with
// transparency effects off, in high contrast and under the battery saver.
func TestBlursBackdrops(t *testing.T) {
	for _, c := range []struct {
		name                       string
		transparency, highContrast bool
		saver                      driver.LowPowerMode
		want                       bool
	}{
		{"defaults", true, false, driver.LowPowerOff, true},
		{"no battery", true, false, driver.LowPowerUnknown, true},
		{"transparency effects off", false, false, driver.LowPowerOff, false},
		{"high contrast", true, true, driver.LowPowerOff, false},
		{"battery saver", true, false, driver.LowPowerOn, false},
	} {
		if got := blursBackdrops(c.transparency, c.highContrast, c.saver); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
