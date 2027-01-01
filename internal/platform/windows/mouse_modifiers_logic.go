package windows

import "github.com/nsgo-dev/nsgo/internal/driver"

// mouseMessageModifiers adds the Shift and Control bits of a mouse message's
// wParam to mods. GetKeyState can lag behind those bits across activation and
// input-hook transitions, so mouse events trust both.
func mouseMessageModifiers(mods driver.Modifiers, wParam uintptr) driver.Modifiers {
	if wParam&winMKControl != 0 {
		mods.Control = true
	}
	if wParam&winMKShift != 0 {
		mods.Shift = true
	}
	return mods
}
