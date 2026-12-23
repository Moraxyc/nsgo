package desktop

import "github.com/nsgo-dev/nsgo/core"

type (
	// PointerEventKind names the kind of a global pointer event observed across apps.
	PointerEventKind = core.PointerEventKind
	// PointerEvent is a pointer event observed globally outside the app's windows.
	// Point is in desktop screen points (matching Monitors and CursorPoint).
	// Delta is the scroll delta for PointerScroll and zero otherwise.
	// Time is monotonic in the platform's event clock.
	PointerEvent = core.PointerEvent
)

const (
	// PointerMove is the pointer moving with no mouse button held.
	PointerMove = core.PointerMove
	// PointerDown is a mouse button pressed.
	PointerDown = core.PointerDown
	// PointerUp is a mouse button released.
	PointerUp = core.PointerUp
	// PointerDrag is the pointer moving while a mouse button is held.
	PointerDrag = core.PointerDrag
	// PointerScroll is a mouse wheel or touchpad scroll.
	PointerScroll = core.PointerScroll
)

// CanWatchPointer reports whether WatchPointer observes pointer events across
// other apps, tracked: true on macOS, Windows, and Linux under X11; false on
// Wayland (including Xwayland, where the protocol does not allow it), on phones
// and the web, in simulated environments, and for code whose Access refuses
// core.AccessWatchPointer.
func CanWatchPointer(cx *core.Scope) bool { return cx.CanWatchPointer() }

// WatchPointer calls fn for pointer events (moves, drags, button presses and
// releases, and scrolls) delivered outside the app's own windows, until stop
// runs or the current owner is disposed. Moves and drags are coalesced to at
// most the display refresh rate; clicks and scrolls are delivered immediately
// with monotonic timestamps from the platform's event clock (NSEvent.timestamp
// on macOS, QueryPerformanceCounter on Windows, CLOCK_MONOTONIC on X11).
//
// All active observers share a single platform hook, which is removed once the
// last observer stops. Call stop on the engine goroutine. Where CanWatchPointer
// is false, WatchPointer installs no hook and returns a no-op stop function.
// Tests inject events with nsgotest.App.PointerEvent.
func WatchPointer(cx *core.Scope, fn func(PointerEvent)) (stop func()) {
	return cx.WatchPointer(fn)
}

// CanUseMouseAsTouch reports whether SetMouseAsTouch makes the mouse's primary
// button a touchscreen's finger here, tracked: true on macOS, Windows, Linux
// and the web.
func CanUseMouseAsTouch(cx *core.Scope) bool { return cx.CanUseMouseAsTouch() }

// MouseAsTouch reports whether SetMouseAsTouch turned the mouse into a touch,
// tracked.
func MouseAsTouch(cx *core.Scope) bool { return cx.MouseAsTouch() }

// SetMouseAsTouch makes the mouse's primary button a touchscreen's finger in
// every window while on, for trying an app's touch input on a desktop: its
// presses, drags and releases are a finger's going down, moving and lifting,
// so a drag scrolls the scroll views under it and selects no text, and the
// mouse hovers nothing. Env.Pointer reports a coarse pointer meanwhile, so
// what follows touch input (ui.Touch) shows as on a touchscreen. The other
// buttons, the wheel and touchpads stay as they are. It lasts until turned off
// or the app quits; where CanUseMouseAsTouch is false nothing changes.
func SetMouseAsTouch(cx *core.Scope, on bool) { cx.SetMouseAsTouch(on) }
