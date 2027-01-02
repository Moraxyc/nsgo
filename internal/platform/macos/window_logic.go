package macos

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// CoreGraphics window levels relevant to overlay placement (#6048).
const (
	cgDockWindowLevel     = 20
	cgMainMenuWindowLevel = 24
)

// NSWindowStyleMaskNonactivatingPanel (#4476).
const styleNonactivatingMask uint = 1 << 7

// launchServicesWindow is the maximum duration a Launch Services launch leaves
// activation to macOS before later window shows (such as from a tray click)
// ask to activate as usual (#5496).
const launchServicesWindow = 10 * time.Second

// rectBox is a portable screen-coordinate rectangle (origin at bottom-left, y up).
type rectBox struct {
	X, Y, W, H float64
}

// edgeInsetsBox mirrors NSEdgeInsets (top, left, bottom, right).
type edgeInsetsBox struct {
	Top, Left, Bottom, Right float64
}

// overlayAreaRect returns the screen-coordinate rectangle a window at level
// places its anchored overlays in:
//   - up to kCGDockWindowLevel: the screen's visible frame (clear of Dock and menu bar);
//   - above kCGDockWindowLevel: reaches the screen's left, bottom and right edges less safe area;
//   - above kCGMainMenuWindowLevel: also reaches the screen's top edge less safe area (camera housing).
func overlayAreaRect(frame, visible rectBox, safe edgeInsetsBox, level int) rectBox {
	left, bottom := visible.X, visible.Y
	right, top := visible.X+visible.W, visible.Y+visible.H
	frameLeft, frameBottom := frame.X, frame.Y
	frameRight, frameTop := frame.X+frame.W, frame.Y+frame.H
	if level > cgDockWindowLevel {
		left = frameLeft + safe.Left
		bottom = frameBottom + safe.Bottom
		right = frameRight - safe.Right
	}
	if level > cgMainMenuWindowLevel {
		top = frameTop - safe.Top
	}
	return rectBox{
		X: left,
		Y: bottom,
		W: max(right-left, 0),
		H: max(top-bottom, 0),
	}
}

// launchStillPending reports whether a Launch Services launch still owns the
// app's activation: launched by launchd, not yet active, and within launchServicesWindow.
func launchStillPending(launched, active bool, elapsed time.Duration) bool {
	return launched && !active && elapsed < launchServicesWindow
}

// launchState tracks whether the app was launched by Launch Services and its
// initial launch activation is still pending (#5496).
type launchState struct {
	noted   bool
	pending bool
	at      time.Time
}

func (l *launchState) note(byLaunchServices bool, now time.Time) {
	if l.noted {
		return
	}
	l.noted = true
	l.pending = byLaunchServices
	l.at = now
}

func (l *launchState) leftToSystem(active bool, now time.Time) bool {
	if !l.noted {
		return false
	}
	left := launchStillPending(l.pending, active, now.Sub(l.at))
	l.pending = left
	return left
}

func (l *launchState) end() {
	if l.noted {
		l.pending = false
	}
}

func (l *launchState) activityChanged(active bool, now time.Time) {
	if l.pending {
		l.leftToSystem(active, now)
	}
}

// windowCommandLeavesBatch reports whether c's AppKit call resizes or orders
// the window synchronously inside the call (running an animation or full-screen
// loop, or calling deminiaturize: outside BeginWithoutAnimation's
// CATransaction), so it must execute on the main queue's next turn outside the
// mount batch (#5258).
func windowCommandLeavesBatch(c *driver.WindowCommand, kind driver.SurfaceKind) bool {
	if c == nil {
		return false
	}
	switch c.Action {
	case driver.WindowToggleMaximize, driver.WindowSetMaximized,
		driver.WindowToggleFullScreen, driver.WindowSetFullScreen,
		driver.WindowOrderFront:
		return kind != driver.SurfacePanel
	case driver.WindowSetFrame:
		return c.Frame.Animated && kind != driver.SurfacePanel
	default:
		return false
	}
}

// windowCmdQueue holds deferred WindowCommands in FIFO order, keeping the
// currently executing command at index 0 until it completes so commands from
// nested batches wait behind it.
type windowCmdQueue struct {
	items []driver.WindowCommand
}

func (q *windowCmdQueue) empty() bool { return len(q.items) == 0 }

func (q *windowCmdQueue) enqueue(c driver.WindowCommand) (first bool) {
	first = len(q.items) == 0
	q.items = append(q.items, c)
	return first
}

func (q *windowCmdQueue) front() (driver.WindowCommand, bool) {
	if len(q.items) == 0 {
		return driver.WindowCommand{}, false
	}
	return q.items[0], true
}

func (q *windowCmdQueue) pop() {
	if len(q.items) == 0 {
		return
	}
	copy(q.items, q.items[1:])
	q.items[len(q.items)-1] = driver.WindowCommand{}
	q.items = q.items[:len(q.items)-1]
}

func (q *windowCmdQueue) clear() {
	clear(q.items)
	q.items = q.items[:0]
}

// followsPointerItself reports whether a window with styleMask must track
// pointer deltas directly instead of calling performWindowDragWithEvent: (#4476).
func followsPointerItself(styleMask uint) bool {
	return styleMask&styleNonactivatingMask != 0
}

// rectContainsPoint reports whether rect contains point (edges included).
func rectContainsPoint(r rectBox, px, py float64) bool {
	return px >= r.X && px <= r.X+r.W && py >= r.Y && py <= r.Y+r.H
}

// belowMenuBarOrigin lowers origin.Y so a window of size (sw, sh) keeps its
// top edge at or below area's top edge (below the menu bar).
func belowMenuBarOrigin(ox, oy, sw, sh float64, area rectBox) (float64, float64) {
	top := area.Y + area.H - sh
	return ox, min(oy, top)
}

// shouldShowGrabbingCursor reports whether macOS should switch to the closed
// hand cursor while a mouse button is held:
//   - a stationary press whose pressed chain asks for CursorGrabbing and whose
//     pressed target resolves to CursorGrabbing (a child with its own cursor keeps precedence);
//   - an active native pan whose view resolves to CursorGrabbing;
//   - an active in-app drag whose hovered target asks for CursorGrabbing.
func shouldShowGrabbingCursor(
	pressedHasGrabbing bool,
	pressedTargetCursor driver.Cursor,
	panActive bool,
	panViewCursor driver.Cursor,
	dragActive bool,
	hitCursor driver.Cursor,
) bool {
	pressedHand := pressedHasGrabbing && pressedTargetCursor == driver.CursorGrabbing
	panHand := panActive && panViewCursor == driver.CursorGrabbing
	dragHand := dragActive && hitCursor == driver.CursorGrabbing
	return pressedHand || panHand || dragHand
}
