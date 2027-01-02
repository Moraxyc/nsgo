package windows

import "github.com/nsgo-dev/nsgo/internal/driver"

// blursBackdrops reports whether the user's settings let DWM blur what is
// behind a window: transparency effects on, no high contrast and no battery
// saver.
func blursBackdrops(transparency, highContrast bool, saver driver.LowPowerMode) bool {
	return transparency && !highContrast && saver != driver.LowPowerOn
}
