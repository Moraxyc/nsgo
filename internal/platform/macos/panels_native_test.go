//go:build darwin && !ios

package macos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// panelTestInApp says the test runs as an app Launch Services started, which alone can hide itself and take the foreground: a test binary run from a shell cannot count on either. Then the app-hidden cases run as well, and every standalone dialog must bring the app, left behind another one, to the front. In a signed-in desktop session on a Mac, with nobody using it:
//
//	go test -c -tags nsgotest -o macos.test ./internal/platform/macos
//	mkdir -p Panels.app/Contents/MacOS && cp macos.test Panels.app/Contents/MacOS/Panels
//	plutil -create xml1 Panels.app/Contents/Info.plist
//	plutil -insert CFBundleIdentifier -string dev.nsgo.test.panels Panels.app/Contents/Info.plist
//	plutil -insert CFBundleExecutable -string Panels Panels.app/Contents/Info.plist
//	plutil -insert CFBundlePackageType -string APPL Panels.app/Contents/Info.plist
//	codesign --force --sign - Panels.app
//	lsregister -f Panels.app
//	T=TestPanelsRemainVisibleWithoutAnOnscreenOwnerNative
//	open -n -W --stdout "$PWD/panels.log" --stderr "$PWD/panels.log" --env NSGO_TEST_PANELS_PROCESS=$T --env NSGO_TEST_PANELS_APP_HIDDEN=1 Panels.app --args -test.run "^$T\$" -test.v
//	lsregister -u Panels.app
//
// lsregister is in LaunchServices.framework's Support directory, within CoreServices.framework. open tells nothing of the result, which panels.log ends with.
var panelTestInApp = os.Getenv("NSGO_TEST_PANELS_APP_HIDDEN") == "1"

func TestPanelsRemainVisibleWithoutAnOnscreenOwnerNative(t *testing.T) {
	if os.Getenv("NSGO_TEST_PANELS_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_PANELS_PROCESS="+t.Name(), "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		nsApp().Send(sel("setActivationPolicy:"), policyRegular)
		nsApp().Send(sel("finishLaunching"))
		states := []string{"visible", "hidden", "minimized", "offscreen", "windowless"}
		if panelTestInApp {
			states = append(states, "app-hidden")
		} else {
			t.Log("hiding the app and taking the foreground need the app of panelTestInApp")
		}
		for _, state := range states {
			for _, kind := range []string{"open", "save", "alert"} {
				t.Log(state + "/" + kind)
				testNativePanel(t, state, kind, false)
			}
		}
		for _, kind := range []string{"images", "directories", "open", "alert"} {
			t.Log("close/" + kind)
			testNativePanel(t, "hidden", kind, true)
		}
		testQueuedNativeAlerts(t)
		testAlertActivation(t)
		testScannerOwner(t)
		if panelTestInApp {
			testAlertStaysBehind(t)
		}
	})
}

func panelTestPump(until func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for !until() && time.Now().Before(deadline) {
		date := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
		if panelTestInApp {
			// AppKit follows the app's activation from its event queue.
			if event := nsApp().Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint(0), date, apple.NSString("kCFRunLoopDefaultMode"), true); event != 0 {
				nsApp().Send(sel("sendEvent:"), event)
			}
			continue
		}
		objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(sel("runMode:beforeDate:"), apple.NSString("kCFRunLoopDefaultMode"), date)
	}
	return until()
}

func panelTestOwner(t *testing.T, state string) (*surface, <-chan driver.Event, func()) {
	t.Helper()
	frame := screenFrames("visibleFrame")[0]
	w := objc.ID(unconstrainedTestWindow()).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(frame.Origin.X+80, frame.Origin.Y+80, 320, 180), uint(styleTitled|styleMiniaturizable|styleClosable), uint(2), false)
	w.Send(sel("setReleasedWhenClosed:"), false)
	w.Send(sel("setTitle:"), apple.NSString("NSGo 1395 owned fixture"))
	s := &surface{window: w}
	events := make(chan driver.Event, 16)
	s.engine = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, e driver.Event) { events <- e },
	})
	cleanup := func() {
		s.close()
		nsApp().Send(sel("unhideWithoutActivation"))
		w.Send(sel("close"))
		w.Send(selRelease)
	}
	if state != "hidden" && state != "windowless" {
		w.Send(sel("orderFrontRegardless"))
	}
	switch state {
	case "minimized":
		w.Send(sel("miniaturize:"), objc.ID(0))
		if !panelTestPump(func() bool { return objc.Send[bool](w, sel("isMiniaturized")) }, 3*time.Second) {
			cleanup()
			t.Fatal("fixture did not minimize its own window")
		}
	case "offscreen":
		w.Send(sel("setFrame:display:"), apple.Rect(100000, 100000, 320, 180), true)
	case "windowless":
		s.window = 0
	case "app-hidden":
		nsApp().Send(sel("hide:"), objc.ID(0))
		if !panelTestPump(func() bool { return objc.Send[bool](nsApp(), sel("isHidden")) }, time.Second) {
			cleanup()
			t.Fatal("fixture could not hide its own app")
		}
	}
	return s, events, cleanup
}

// panelTestForeground reports whether the app is the one in front, to itself and to the desktop.
func panelTestForeground() bool {
	front := objc.ID(apple.Class("NSWorkspace")).Send(sel("sharedWorkspace")).Send(sel("frontmostApplication"))
	return objc.Send[bool](nsApp(), sel("isActive")) && front != 0 && objc.Send[int32](front, sel("processIdentifier")) == int32(os.Getpid())
}

// panelTestLeaveForeground puts the app behind another one, hidden still when hidden. AppKit has the app active for a moment after it hides.
func panelTestLeaveForeground(t *testing.T, hidden bool) {
	t.Helper()
	left := func() bool {
		return objc.Send[bool](nsApp(), sel("isHidden")) && !objc.Send[bool](nsApp(), sel("isActive"))
	}
	for range 5 {
		// An activation still on its way undoes a hide, so ask again.
		nsApp().Send(sel("hide:"), objc.ID(0))
		if panelTestPump(left, time.Second) {
			break
		}
	}
	if !left() {
		t.Fatal("fixture did not leave the foreground")
	}
	if hidden {
		return
	}
	nsApp().Send(sel("unhideWithoutActivation"))
	if !panelTestPump(func() bool { return !objc.Send[bool](nsApp(), sel("isHidden")) }, 3*time.Second) || panelTestForeground() {
		t.Fatal("fixture did not show again behind the app in front")
	}
}

func testNativePanel(t *testing.T, state, kind string, closeOwner bool) {
	t.Helper()
	s, events, cleanup := panelTestOwner(t, state)
	defer cleanup()
	wantSheet := state == "visible"
	wantFront := panelTestInApp && !wantSheet
	if wantFront {
		panelTestLeaveForeground(t, state == "app-hidden")
	}
	if got := s.panelWindow() != 0; got != wantSheet {
		t.Fatalf("%s: sheet eligibility %v, want %v", state, got, wantSheet)
	}
	var observed, finished bool
	var failure error
	var inspect func()
	deadline := time.Now().Add(8 * time.Second)
	inspect = func() {
		if finished {
			return
		}
		var window objc.ID
		for panel := range s.filePanels {
			window = panel
		}
		if shown, ok := s.alerts[1]; ok {
			window = shown.alert.Send(selWindow)
			if nsApp().Send(sel("modalWindow")) != window && window.Send(sel("sheetParent")) == 0 {
				window = 0
			}
		}
		if window != 0 && objc.Send[bool](window, sel("isVisible")) && (!wantFront || panelTestForeground()) {
			observed = true
			if wantFront {
				t.Logf("%s/%s: visible, app in front", state, kind)
			}
			if got := window.Send(sel("sheetParent")); (got != 0) != wantSheet || wantSheet && got != s.window {
				failure = fmt.Errorf("%s/%s: sheet parent %x, owner %x, want sheet %v", state, kind, got, s.window, wantSheet)
			}
			if closeOwner {
				s.close()
			} else if kind == "alert" {
				s.alerts[1].alert.Send(sel("buttons")).Send(sel("objectAtIndex:"), uint(0)).Send(sel("performClick:"), objc.ID(0))
			} else {
				window.Send(sel("cancel:"), objc.ID(0))
			}
			return
		}
		if time.Now().After(deadline) {
			shown := window != 0 && objc.Send[bool](window, sel("isVisible"))
			failure = fmt.Errorf("%s/%s never became visible in front: visible %v, app in front %v", state, kind, shown, panelTestForeground())
			s.closeDialogs()
			finished = true
			return
		}
		time.AfterFunc(10*time.Millisecond, func() { apple.OnMain(inspect) })
	}
	switch kind {
	case "open":
		s.pickFiles(driver.FilesRequest{Title: "NSGo 1395 open"}, 1)
	case "directories":
		s.pickDirectories(driver.DirectoriesRequest{Title: "NSGo 1395 directories"}, 1)
	case "images":
		s.pickImages(driver.PickRequest{Limit: 1}, 1)
	case "save":
		s.saveFile(driver.SaveRequest{Name: "nsgo1395.txt"}, 1)
	case "alert":
		s.alert(&driver.AlertConfig{ID: 1, Title: "NSGo 1395 alert", Actions: []driver.AlertAction{{Label: "Close"}}})
	}
	apple.OnMain(inspect)
	var response driver.Event
	if !panelTestPump(func() bool {
		if closeOwner && observed && len(s.filePanels) == 0 && len(s.alerts) == 0 {
			finished = true
		}
		select {
		case response = <-events:
			finished = true
		default:
		}
		return finished
	}, 10*time.Second) {
		t.Fatal("dialog did not complete; a modal loop may have blocked the main dispatch queue")
	}
	finished = true
	if failure != nil || !observed {
		t.Fatalf("visible=%v: %v", observed, failure)
	}
	if !closeOwner && (response.Count != 1 || kind == "alert" && response.Index != 0) {
		t.Fatalf("unexpected dialog response %+v", response)
	}
	if len(s.filePanels) != 0 || len(s.alerts) != 0 {
		t.Fatal("completed dialog remains registered")
	}
}

// testQueuedNativeAlerts answers two standalone alerts, which show one after the other. An alert's modal loop ends some time after the click that answers it, longer on a busy machine, so the inspector finds an answered alert still modal and must click it only once: an alert that shows again stays unanswered, and fails the test.
func testQueuedNativeAlerts(t *testing.T) {
	s, events, cleanup := panelTestOwner(t, "hidden")
	defer cleanup()
	windows := map[objc.ID]uint32{}
	buttons := map[uint32]objc.ID{}
	for _, id := range []uint32{1, 2} {
		s.alert(&driver.AlertConfig{ID: id, Title: fmt.Sprintf("NSGo 1395 queued %d", id), Actions: []driver.AlertAction{{Label: "Close"}}})
		// Retained past its answer, so a window that shows again is known.
		alert := s.alerts[id].alert.Send(sel("retain"))
		defer alert.Send(selRelease)
		windows[alert.Send(selWindow)] = id
		buttons[id] = alert.Send(sel("buttons")).Send(sel("objectAtIndex:"), uint(0))
	}
	const answerWait = 10 * time.Second
	var finished bool
	var inspect func()
	var order []uint32
	var last, stuck objc.ID // the modal window the inspector saw last, and one its click did not close
	deadline := time.Now().Add(answerWait)
	inspect = func() {
		if finished {
			return
		}
		modal := nsApp().Send(sel("modalWindow"))
		if id, ok := windows[modal]; ok && modal != last {
			order = append(order, id)
			if button := buttons[id]; button != 0 {
				delete(buttons, id)
				deadline = time.Now().Add(answerWait)
				button.Send(sel("performClick:"), objc.ID(0))
			}
		}
		last = modal
		if modal != 0 && time.Now().After(deadline) {
			// Its modal loop runs inside the pump below, which cannot time out meanwhile.
			stuck = modal
			nsApp().Send(sel("abortModal"))
		}
		time.AfterFunc(10*time.Millisecond, func() { apple.OnMain(inspect) })
	}
	apple.OnMain(inspect)
	if !panelTestPump(func() bool { return len(s.alerts) == 0 && !standaloneAlerts.running }, 2*answerWait) {
		t.Fatalf("standalone alerts did not drain: modal order %v", order)
	}
	finished = true
	if stuck != 0 || len(order) != 2 || order[0] != 1 || order[1] != 2 || len(events) != 2 {
		t.Fatalf("modal order %v, responses %d, alert %d shown again or not closed by its click", order, len(events), windows[stuck])
	}
}

// testAlertActivation counts what standalone alerts ask of a stand-in for activateApp, with each alert clicked at the first work its modal loop runs: one request an alert, while it is modal and before its answer. macOS ignores a request made before the loop (testNativePanel shows that only as panelTestInApp).
func testAlertActivation(t *testing.T) {
	if panelTestInApp {
		panelTestLeaveForeground(t, false)
	}
	if objc.Send[bool](nsApp(), sel("isActive")) {
		t.Fatal("the test needs its app behind another one")
	}
	activate := activateApp
	defer func() { activateApp = activate }()
	for _, c := range []struct {
		name   string
		test   *testWindow
		alerts int
		cancel int // the alert whose surface closes: 1 before it shows, 2 while 1 is up
		want   []string
	}{
		{name: "alone", alerts: 1, want: []string{"activate 1", "click 1"}},
		{name: "queued", alerts: 2, want: []string{"activate 1", "click 1", "activate 2", "click 2"}},
		{name: "canceled before it shows", alerts: 1, cancel: 1},
		{name: "canceled in the queue", alerts: 2, cancel: 2, want: []string{"activate 1", "click 1"}},
		{name: "test host", test: &testWindow{}, alerts: 1, want: []string{"click 1"}},
		{name: "test host with -activate", test: &testWindow{activate: true}, alerts: 1, want: []string{"activate 1", "click 1"}},
	} {
		func() {
			var did []string
			windows := map[objc.ID]int{}
			surfaces := map[int]*surface{}
			activateApp = func() {
				did = append(did, fmt.Sprintf("activate %d", windows[nsApp().Send(sel("modalWindow"))]))
			}
			for i := 1; i <= c.alerts; i++ {
				s, _, cleanup := panelTestOwner(t, "hidden")
				defer cleanup()
				s.test = c.test
				defer func() { s.test = nil }()
				s.alert(&driver.AlertConfig{ID: 1, Title: fmt.Sprintf("NSGo 5661 %d", i), Actions: []driver.AlertAction{{Label: "Close"}}})
				windows[s.alerts[1].alert.Send(selWindow)] = i
				surfaces[i] = s
			}
			if c.cancel == 1 {
				surfaces[1].close()
			}
			clicked := map[int]bool{}
			finished := false
			var inspect func()
			inspect = func() {
				if finished {
					return
				}
				if i := windows[nsApp().Send(sel("modalWindow"))]; i != 0 && !clicked[i] {
					clicked[i] = true
					if c.cancel == 2 {
						surfaces[2].close()
					}
					did = append(did, fmt.Sprintf("click %d", i))
					surfaces[i].alerts[1].alert.Send(sel("buttons")).Send(sel("objectAtIndex:"), uint(0)).Send(sel("performClick:"), objc.ID(0))
				}
				time.AfterFunc(time.Millisecond, func() { apple.OnMain(inspect) })
			}
			apple.OnMain(inspect)
			if !panelTestPump(func() bool { return !standaloneAlerts.running }, 10*time.Second) {
				t.Fatalf("%s: alerts did not drain: %q", c.name, did)
			}
			// A request left over would come with a later loop.
			panelTestPump(func() bool { return false }, 50*time.Millisecond)
			finished = true
			if !slices.Equal(did, c.want) {
				t.Errorf("%s: did %q, want %q", c.name, did, c.want)
			}
		}()
	}
}

// testScannerOwner shows the camera's window, without a camera, as a sheet of an owner on screen only, and else on its own in front.
func testScannerOwner(t *testing.T) {
	scannerOnce.Do(registerScanner)
	states := []string{"visible", "hidden", "minimized", "offscreen", "windowless"}
	if panelTestInApp {
		states = append(states, "app-hidden")
	}
	for _, state := range states {
		func() {
			s, _, cleanup := panelTestOwner(t, state)
			defer cleanup()
			wantSheet := state == "visible"
			if panelTestInApp && !wantSheet {
				panelTestLeaveForeground(t, state == "app-hidden")
			}
			// A stop of its own keeps start from running a session.
			sc := &scanner{s: s, stop: func() {}}
			sc.delegate = objc.ID(scannerDelegate).Send(selNew)
			defer sc.delegate.Send(selRelease)
			sc.showWindow()
			defer func() {
				if sc.parent != 0 {
					sc.parent.Send(sel("endSheet:"), sc.window)
				}
				sc.window.Send(selSetDelegate, objc.ID(0))
				sc.window.Send(sel("close"))
				sc.window.Send(selRelease)
			}()
			if got := sc.parent != 0; got != wantSheet {
				t.Errorf("%s: the camera's window is a sheet %v, want %v", state, got, wantSheet)
			}
			if panelTestInApp && !wantSheet && !panelTestPump(panelTestForeground, 3*time.Second) {
				t.Errorf("%s: the camera's window did not bring the app to the front", state)
			}
		}()
	}
}

// testAlertStaysBehind switches to the Finder while an alert that came to the front is up: the app stays behind until the alert is answered, and after.
func testAlertStaysBehind(t *testing.T) {
	s, _, cleanup := panelTestOwner(t, "hidden")
	defer cleanup()
	panelTestLeaveForeground(t, false)
	s.alert(&driver.AlertConfig{ID: 1, Title: "NSGo 5661 left", Actions: []driver.AlertAction{{Label: "Close"}}})
	shown := s.alerts[1].alert
	var step int // 0 until the app is in front, 1 until the Finder is, 2 while it must stay there, 3 answered
	var back bool
	var inspect func()
	began := time.Now()
	deadline := began.Add(8 * time.Second)
	inspect = func() {
		front := panelTestForeground()
		switch {
		case step == 0 && front && nsApp().Send(sel("modalWindow")) == shown.Send(selWindow):
			step = 1
			finders := objc.ID(apple.Class("NSRunningApplication")).Send(sel("runningApplicationsWithBundleIdentifier:"), apple.NSString("com.apple.finder"))
			finders.Send(sel("firstObject")).Send(sel("activateWithOptions:"), uint(0))
		case step == 1 && !front:
			step, began = 2, time.Now()
		case step == 2 && front:
			back = true
		}
		if step == 2 && time.Since(began) > 2*time.Second || step < 2 && time.Now().After(deadline) {
			if step == 2 {
				step = 3
			}
			shown.Send(sel("buttons")).Send(sel("objectAtIndex:"), uint(0)).Send(sel("performClick:"), objc.ID(0))
			return
		}
		time.AfterFunc(10*time.Millisecond, func() { apple.OnMain(inspect) })
	}
	apple.OnMain(inspect)
	if !panelTestPump(func() bool { return len(s.alerts) == 0 && !standaloneAlerts.running }, 15*time.Second) {
		t.Fatal("the alert did not close")
	}
	if step != 3 {
		t.Fatalf("the Finder did not take over from the alert: step %d", step)
	}
	if back || panelTestPump(panelTestForeground, time.Second) {
		t.Fatalf("the app came back in front of the Finder: while the alert was up %v", back)
	}
	t.Log("left alert: stayed behind")
}
