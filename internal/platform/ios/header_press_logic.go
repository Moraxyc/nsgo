package ios

import "github.com/nsgo-dev/nsgo/internal/driver"

// This file builds on every system so unit tests verify the header navigation
// bar long-press filtering rules on any host without UIKit.

// headerViewHandlesTouches reports whether a custom header view handles its own
// touches, gestures, input, or menus and therefore must not have its touches
// cancelled by an ancestor UINavigationBar long-press recognizer (such as
// UIKit's 0.15 s accessibility HUD recognizer in accessibility text sizes).
func headerViewHandlesTouches(events driver.EventMask, touchResponder, hasInput, hasMenu, hasContextMenu, hasLongPress bool) bool {
	return events.Has(driver.EventPress) ||
		events.Has(driver.EventLongPress) ||
		events.Has(driver.EventPressDown) ||
		events.Has(driver.EventPressUp) ||
		events.Has(driver.EventPan) ||
		events.Has(driver.EventTouch) ||
		touchResponder ||
		hasInput ||
		hasMenu ||
		hasContextMenu ||
		hasLongPress
}

// shouldIgnoreHeaderBarLongPress reports whether a UINavigationBar-owned
// UILongPressGestureRecognizer should ignore or decline recognition for a touch
// landing on a custom header view. System bar items (Back, HeaderRightSymbols,
// HeaderRightSystemItem) are not inside NSGo views (handlesTouches == false),
// so UIKit's accessibility HUD continues to work for them unchanged.
func shouldIgnoreHeaderBarLongPress(isLongPress, ownerIsNavBar, ownerIsTarget, handlesTouches bool) bool {
	return isLongPress && ownerIsNavBar && !ownerIsTarget && handlesTouches
}
