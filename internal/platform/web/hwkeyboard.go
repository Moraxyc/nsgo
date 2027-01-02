package web

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// virtualKeyboardHeightThreshold is the visual-viewport bottom inset above
// which a full software keyboard is considered visible, distinct from an
// iPadOS shortcut bar shown while a physical keyboard is attached.
const virtualKeyboardHeightThreshold driver.Points = 120

// isHardwareKeyDown reports whether a browser keydown event came from a
// physical keyboard rather than a virtual (on-screen) keyboard or IME
// composition. Virtual keyboards on iOS Safari and Android Chrome leave
// KeyboardEvent.code empty or emit Unidentified/Process keys.
func isHardwareKeyDown(key, code string, isComposing bool, keyboardHeight driver.Points) bool {
	if isComposing || code == "" || key == "" || key == "Unidentified" || key == "Process" {
		return false
	}
	if keyboardHeight > virtualKeyboardHeightThreshold {
		return false
	}
	return true
}

// webHardwareKeyboard reports whether the browser should expose a connected
// hardware keyboard: true when navigator.keyboard is available or after a
// non-virtual keydown has been observed.
func webHardwareKeyboard(hasNavigatorKeyboard, sawHardwareKey bool) bool {
	return hasNavigatorKeyboard || sawHardwareKey
}

// coveredBottom is how much of the page's bottom the software keyboard covers: what the visual viewport, which is visible high and panned down by pan, leaves of the layout viewport. inner is window.innerHeight and root the height of the root element, in which WebKit on iOS differs: it takes the keyboard off innerHeight too.
func coveredBottom(inner, root, visible, pan float64) driver.Points {
	return driver.Points(math.Max(0, math.Round(math.Max(inner, root)-visible-pan)))
}
