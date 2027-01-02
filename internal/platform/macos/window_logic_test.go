package macos

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestOverlayAreaRect(t *testing.T) {
	frame := rectBox{0, 0, 1512, 982}
	visible := rectBox{0, 70, 1512, 888}

	// Up to kCGDockWindowLevel: stays clear of Dock and menu bar.
	for _, level := range []int{0, 3, cgDockWindowLevel} {
		if got := overlayAreaRect(frame, visible, edgeInsetsBox{}, level); got != visible {
			t.Fatalf("level %d: got %+v, want visible %+v", level, got, visible)
		}
	}

	// Above Dock and menu bar: reaches whole screen.
	for _, level := range []int{25, 1000, 1001} {
		if got := overlayAreaRect(frame, visible, edgeInsetsBox{}, level); got != frame {
			t.Fatalf("level %d: got %+v, want frame %+v", level, got, frame)
		}
	}

	// Above Dock only (up to menu bar): reaches Dock's sides, stays clear of menu bar.
	for _, level := range []int{cgDockWindowLevel + 1, cgMainMenuWindowLevel} {
		want := rectBox{0, 0, 1512, 958}
		if got := overlayAreaRect(frame, visible, edgeInsetsBox{}, level); got != want {
			t.Fatalf("level %d: got %+v, want %+v", level, got, want)
		}
	}

	// Notch (safe area top 37pt) stays out of a window above the menu bar.
	notchVisible := rectBox{0, 70, 1512, 875}
	if got := overlayAreaRect(frame, notchVisible, edgeInsetsBox{Top: 37}, 25); got != (rectBox{0, 0, 1512, 945}) {
		t.Fatalf("notch: got %+v, want {0 0 1512 945}", got)
	}

	// Side Dock on a secondary display.
	secFrame := rectBox{1512, -200, 1920, 1080}
	secVisible := rectBox{1576, -200, 1856, 1055}
	if got := overlayAreaRect(secFrame, secVisible, edgeInsetsBox{}, 0); got != secVisible {
		t.Fatalf("secondary normal: got %+v, want %+v", got, secVisible)
	}
	if got := overlayAreaRect(secFrame, secVisible, edgeInsetsBox{}, 25); got != secFrame {
		t.Fatalf("secondary status: got %+v, want %+v", got, secFrame)
	}
}

func TestLaunchState(t *testing.T) {
	if !launchStillPending(true, false, 0) {
		t.Fatal("Launch Services launch while inactive must stay pending")
	}
	if launchStillPending(true, true, 0) {
		t.Fatal("active app must no longer be pending")
	}
	if launchStillPending(true, false, launchServicesWindow) {
		t.Fatal("past launchServicesWindow must no longer be pending")
	}
	if launchStillPending(false, false, 0) {
		t.Fatal("direct-launched app must not be pending")
	}

	t0 := time.Unix(1000, 0)
	var ls launchState
	ls.note(true, t0)
	if !ls.leftToSystem(false, t0.Add(time.Second)) {
		t.Fatal("expected pending within launch window")
	}
	ls.activityChanged(true, t0.Add(2*time.Second))
	if ls.leftToSystem(false, t0.Add(3*time.Second)) {
		t.Fatal("becoming active must end launch pending state")
	}

	var ls2 launchState
	ls2.note(true, t0)
	ls2.end()
	if ls2.leftToSystem(false, t0.Add(time.Millisecond)) {
		t.Fatal("end() must clear launch pending state")
	}
}

func TestWindowCommandLeavesBatchAndQueue(t *testing.T) {
	animBounds := &driver.WindowCommand{Action: driver.WindowSetFrame, Frame: driver.WindowFrame{Height: 480, Animated: true}}
	plainBounds := &driver.WindowCommand{Action: driver.WindowSetFrame, Frame: driver.WindowFrame{Height: 300}}
	maximize := &driver.WindowCommand{Action: driver.WindowSetMaximized, On: true}
	fullScreen := &driver.WindowCommand{Action: driver.WindowSetFullScreen, On: true}
	orderFront := &driver.WindowCommand{Action: driver.WindowOrderFront}

	if !windowCommandLeavesBatch(animBounds, driver.SurfaceWindow) {
		t.Fatal("animated WindowSetFrame on normal window must leave batch")
	}
	if windowCommandLeavesBatch(animBounds, driver.SurfacePanel) {
		t.Fatal("panel WindowSetFrame uses panelMotion and stays in batch")
	}
	if windowCommandLeavesBatch(plainBounds, driver.SurfaceWindow) {
		t.Fatal("non-animated WindowSetFrame should stay in batch")
	}
	if !windowCommandLeavesBatch(maximize, driver.SurfaceWindow) || !windowCommandLeavesBatch(fullScreen, driver.SurfaceWindow) {
		t.Fatal("maximize and fullscreen commands must leave batch")
	}
	if !windowCommandLeavesBatch(orderFront, driver.SurfaceWindow) {
		t.Fatal("WindowOrderFront on normal window must leave batch so deminiaturize: runs outside CATransaction")
	}
	if windowCommandLeavesBatch(orderFront, driver.SurfacePanel) {
		t.Fatal("panel WindowOrderFront should stay in batch")
	}

	// Queue keeps executing command at front so nested commands stay ordered behind it.
	var q windowCmdQueue
	if !q.enqueue(*animBounds) {
		t.Fatal("first enqueue should report first=true")
	}
	if q.enqueue(*plainBounds) {
		t.Fatal("second enqueue should report first=false")
	}
	front, ok := q.front()
	if !ok || front.Frame.Height != 480 {
		t.Fatalf("front = (%+v, %v), want height 480", front, ok)
	}
	// Nested command arrives while front is still executing.
	nested := driver.WindowCommand{Action: driver.WindowSetFrame, Frame: driver.WindowFrame{Height: 200}}
	if q.enqueue(nested) {
		t.Fatal("nested enqueue while front is running must not report first=true")
	}
	q.pop()
	front, ok = q.front()
	if !ok || front.Frame.Height != 300 {
		t.Fatalf("second = (%+v, %v), want height 300", front, ok)
	}
	q.pop()
	front, ok = q.front()
	if !ok || front.Frame.Height != 200 {
		t.Fatalf("third = (%+v, %v), want height 200", front, ok)
	}
	q.pop()
	if !q.empty() {
		t.Fatal("queue should be empty")
	}
}

func TestNonActivatingPanelDragMath(t *testing.T) {
	if !followsPointerItself(styleNonactivatingMask) || !followsPointerItself(1|styleNonactivatingMask) {
		t.Fatal("NonactivatingPanel style mask must follow pointer itself")
	}
	if followsPointerItself(0) || followsPointerItself(1|2|4|8) {
		t.Fatal("regular window style masks must use performWindowDragWithEvent:")
	}

	area := rectBox{0, 70, 1440, 806}
	check := func(ox, oy, sw, sh, wantX, wantY float64) {
		t.Helper()
		gx, gy := belowMenuBarOrigin(ox, oy, sw, sh, area)
		if gx != wantX || gy != wantY {
			t.Fatalf("belowMenuBar(%v,%v, %vx%v) = (%v,%v), want (%v,%v)", ox, oy, sw, sh, gx, gy, wantX, wantY)
		}
	}
	check(100, 100, 300, 200, 100, 100)
	// Up into menu bar: stops below it (70 + 806 - 200 = 676).
	check(100, 800, 300, 200, 100, 676)
	// Sideways and down follow freely.
	check(-150, 10, 300, 200, -150, 10)
	// Taller than area keeps top edge below menu bar (876 - 1000 = -124).
	check(0, 0, 300, 1000, 0, -124)

	// Screen edge containment includes edges.
	r := rectBox{-100, 0, 100, 50}
	if !rectContainsPoint(r, -100, 0) || !rectContainsPoint(r, 0, 50) || !rectContainsPoint(r, -0.5, 49.5) {
		t.Fatal("rectContainsPoint must include boundary edges")
	}
	if rectContainsPoint(r, 0.5, 10) || rectContainsPoint(r, -50, 50.5) {
		t.Fatal("rectContainsPoint must reject points outside rect")
	}
}

func TestShouldShowGrabbingCursor(t *testing.T) {
	// Stationary press requesting grabbing shows closed hand.
	if !shouldShowGrabbingCursor(true, driver.CursorGrabbing, false, driver.CursorAuto, false, driver.CursorAuto) {
		t.Fatal("stationary press with grabbing target must show grabbing cursor")
	}
	// Nested child with its own cursor keeps precedence over pressed grabbing ancestor.
	if shouldShowGrabbingCursor(true, driver.CursorPointer, false, driver.CursorAuto, false, driver.CursorAuto) {
		t.Fatal("nested child cursor must win over pressed grabbing ancestor")
	}
	// Active native pan whose view switched to grabbing shows closed hand even away from view.
	if !shouldShowGrabbingCursor(false, driver.CursorAuto, true, driver.CursorGrabbing, false, driver.CursorDefault) {
		t.Fatal("active pan with grabbing view must show grabbing cursor")
	}
	// Active pan without grabbing keeps current cursor.
	if shouldShowGrabbingCursor(false, driver.CursorAuto, true, driver.CursorDefault, false, driver.CursorGrabbing) {
		t.Fatal("pan without grabbing must not switch to grabbing")
	}
	// Active value drag over grabbing target shows closed hand.
	if !shouldShowGrabbingCursor(false, driver.CursorAuto, false, driver.CursorAuto, true, driver.CursorGrabbing) {
		t.Fatal("active drag over grabbing target must show grabbing cursor")
	}
}
