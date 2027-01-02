//go:build linux && !android

package linux

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// TestNotificationPressReopensTheApp presses a notification of an app whose windows are its own: the app hears the press and is reopened, and its hidden root stays hidden.
func TestNotificationPressReopensTheApp(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	heard := make(chan string, 4)
	w := startTestWindow(t, core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.OnNotificationPress(func(id string) { heard <- "pressed " + id })
		cx.OnReopen(func() { heard <- "reopened" })
	}), Options{Title: "nsgo-notification-root", Width: 200, Height: 100, Hidden: true})
	defer w.onLoop(t, w.close)
	bindNotifications()
	w.onLoop(t, func() {
		notices.mu.Lock()
		window, app := notices.window, notices.app
		notices.window, notices.app = w, map[uint32]string{7: "chat:1"}
		notices.mu.Unlock()
		defer func() {
			notices.mu.Lock()
			notices.window, notices.app = window, app
			notices.mu.Unlock()
		}()
		signal := func(call func(conn, sender, path, iface, signal, params, data uintptr), value string) {
			args := []uintptr{gVariantNewUint32(7), gVariantNewString(cstr(value))}
			params := gVariantNewTuple(&args[0], 2)
			call(0, 0, 0, 0, 0, params, 0)
			gVariantUnref(params)
		}
		signal(notificationTokenCallback, "token-of-the-press")
		if activation.token != "token-of-the-press" {
			t.Errorf("the press's activation token is %q", activation.token)
		}
		activation.token = ""
		signal(notificationActionCallback, "default")
	})
	for _, want := range []string{"pressed chat:1", "reopened"} {
		select {
		case got := <-heard:
			if got != want {
				t.Errorf("heard %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("did not hear %q", want)
		}
	}
	w.onLoop(t, func() {
		if gtkWidgetGetVisible(w.win) != 0 {
			t.Error("the press shows the app's hidden root as a blank window")
		}
	})
}

// TestASecondLaunchBringsTheWindowForwardWithItsToken hands the running app launches and reads the activation token GTK gets for its window.
func TestASecondLaunchBringsTheWindowForwardWithItsToken(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-activation", Width: 200, Height: 100})
	var token atomic.Value
	var setWindow, setToplevel func(uintptr, *byte)
	waitFrameCondition(t, "the window did not show", func() (ok bool) {
		w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) != 0 })
		return
	})
	w.onLoop(t, func() {
		setWindow = gtkWindowSetStartupID
		setToplevel = gdkToplevelSetStartupID
		gtkWindowSetStartupID = func(win uintptr, id *byte) {
			if win == w.win {
				token.Store(goString(uintptr(unsafe.Pointer(id))))
			}
		}
		gdkToplevelSetStartupID = func(surface uintptr, id *byte) {
			if surface == gtkNativeGetSurface(w.win) {
				token.Store(goString(uintptr(unsafe.Pointer(id))))
			}
		}
	})
	defer w.onLoop(t, func() {
		gtkWindowSetStartupID = setWindow
		gdkToplevelSetStartupID = setToplevel
	})
	for name, launch := range map[string]engine.Launch{
		"link": {Links: []string{"nsgo-test://x"}, Token: "link-token"},
		"app":  {Token: "app-token"},
	} {
		w.onLoop(t, func() { w.launched(launch) })
		waitFrameCondition(t, "GTK got no token for a launch with "+name, func() bool { got, _ := token.Load().(string); return got == launch.Token })
	}
	// One act of the user's brings one window forward.
	token.Store("")
	w.onLoop(t, w.presentWindow)
	if got := token.Load(); got != "" {
		t.Errorf("a later present used the token %q again", got)
	}
}

// TestShowLeavesTheFocusWithAnotherApp shows the app's window while another app's has the focus, on X11, whose focus a test can read.
func TestShowLeavesTheFocusWithAnotherApp(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	c := openFrameXClient(t)
	libX, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Skip(err)
	}
	var create func(display, parent uintptr, x, y int32, width, height, border uint32, borderPixel, background uintptr) uintptr
	var mapWindow, destroy func(display, window uintptr) int32
	var focus func(display, window uintptr, revert int32, at uintptr) int32
	var focused func(display uintptr, window *uintptr, revert *int32) int32
	var sync func(display uintptr, discard int32) int32
	purego.RegisterLibFunc(&create, libX, "XCreateSimpleWindow")
	purego.RegisterLibFunc(&mapWindow, libX, "XMapRaised")
	purego.RegisterLibFunc(&destroy, libX, "XDestroyWindow")
	purego.RegisterLibFunc(&focus, libX, "XSetInputFocus")
	purego.RegisterLibFunc(&focused, libX, "XGetInputFocus")
	purego.RegisterLibFunc(&sync, libX, "XSync")
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-show", Width: 200, Height: 100})
	var xid uintptr
	waitFrameCondition(t, "the window did not show", func() (ok bool) {
		w.onLoop(t, func() { _, xid, ok = w.x11Window(); ok = ok && gtkWidgetGetMapped(w.win) != 0 })
		return
	})
	// Hear the focus the window took as it opened first: heard after the other window took it, it makes the app look active again for a moment, and Show may then take the focus.
	waitFrameCondition(t, "the window did not take the focus as it opened", func() (ok bool) { w.onLoop(t, func() { ok = appActive() }); return })
	other := create(c.display, c.root, 300, 300, 100, 100, 0, 0, 0)
	defer func() { destroy(c.display, other); sync(c.display, 0) }()
	mapWindow(c.display, other)
	sync(c.display, 0)
	holder := func() (window uintptr) {
		var revert int32
		focused(c.display, &window, &revert)
		return window
	}
	for _, hidden := range []bool{false, true} {
		w.onLoop(t, func() {
			if hidden {
				w.windowCommand(&driver.WindowCommand{Action: driver.WindowHide})
			}
		})
		waitFrameCondition(t, "the other app's window did not take the focus", func() (away bool) {
			focus(c.display, other, 1, 0)
			sync(c.display, 0)
			w.onLoop(t, func() { away = !appActive() })
			return away && holder() == other
		})
		w.onLoop(t, func() { w.windowCommand(&driver.WindowCommand{Action: driver.WindowShow}) })
		waitFrameCondition(t, "Show did not show the window", func() (ok bool) {
			w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) != 0 })
			return
		})
		time.Sleep(200 * time.Millisecond)
		if got := holder(); got != other {
			t.Errorf("hidden first %v: Show moved the focus to window %#x (the app's is %#x) from %#x", hidden, got, xid, other)
		}
	}
	w.onLoop(t, func() { w.windowCommand(&driver.WindowCommand{Action: driver.WindowOrderFront}) })
	waitFrameCondition(t, "Focus did not take the focus", func() (ok bool) { w.onLoop(t, func() { ok = appActive() }); return })
}

// TestFocusRegainsFocusAfterStaleX11Event verifies that WindowOrderFront
// regains focus on X11 even after GDK has recorded an older real X event
// timestamp and another client took focus at a newer time (#7161).
func TestFocusRegainsFocusAfterStaleX11Event(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	c := openFrameXClient(t)
	libX, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Skip(err)
	}
	var create func(display, parent uintptr, x, y int32, width, height, border uint32, borderPixel, background uintptr) uintptr
	var mapWindow, destroy func(display, window uintptr) int32
	var focus func(display, window uintptr, revert int32, at uintptr) int32
	var focused func(display uintptr, window *uintptr, revert *int32) int32
	var sync func(display uintptr, discard int32) int32
	purego.RegisterLibFunc(&create, libX, "XCreateSimpleWindow")
	purego.RegisterLibFunc(&mapWindow, libX, "XMapRaised")
	purego.RegisterLibFunc(&destroy, libX, "XDestroyWindow")
	purego.RegisterLibFunc(&focus, libX, "XSetInputFocus")
	purego.RegisterLibFunc(&focused, libX, "XGetInputFocus")
	purego.RegisterLibFunc(&sync, libX, "XSync")

	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-stale-x11-focus", Width: 200, Height: 100})
	// Send a real XTest key event so GDK records a non-zero display user_time.
	x := newXTest(t, w)
	x.press(xkShift)

	other := create(c.display, c.root, 300, 300, 100, 100, 0, 0, 0)
	defer func() { destroy(c.display, other); sync(c.display, 0) }()
	mapWindow(c.display, other)
	sync(c.display, 0)
	holder := func() (window uintptr) {
		var revert int32
		focused(c.display, &window, &revert)
		return window
	}

	// Ensure the X server clock advances past GDK's recorded user_time before
	// another client takes focus with CurrentTime.
	time.Sleep(50 * time.Millisecond)

	for _, hidden := range []bool{false, true} {
		w.onLoop(t, func() {
			if hidden {
				w.windowCommand(&driver.WindowCommand{Action: driver.WindowHide})
			}
		})
		if hidden {
			waitFrameCondition(t, "window did not unmap on hide", func() (ok bool) {
				w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) == 0 })
				return
			})
		}
		waitFrameCondition(t, "the other app's window did not take the focus", func() (away bool) {
			focus(c.display, other, 1, 0)
			sync(c.display, 0)
			w.onLoop(t, func() { away = !appActive() })
			return away && holder() == other
		})
		w.onLoop(t, func() { w.windowCommand(&driver.WindowCommand{Action: driver.WindowOrderFront}) })
		waitFrameCondition(t, fmt.Sprintf("hidden=%v: Focus did not regain focus after stale X11 user_time", hidden), func() (ok bool) {
			w.onLoop(t, func() { ok = appActive() })
			return
		})
	}
}

// TestReopenHiddenWindowCallsUnminimize checks on a real GtkWindow that
// hiding and reopening a previously shown window clears GTK's sticky
// minimize_initially flag via gtk_window_unminimize while still unmapped,
// whereas minimizing a start-hidden window before its first show does not.
func TestReopenHiddenWindowCallsUnminimize(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-reopen-unminimize", Width: 200, Height: 100, Hidden: true})
	var unminimized atomic.Int32
	var mappedAtUnminimize atomic.Int32
	var prevUnminimize func(uintptr)
	w.onLoop(t, func() {
		prevUnminimize = gtkWindowUnminimize
		gtkWindowUnminimize = func(win uintptr) {
			if win == w.win {
				unminimized.Add(1)
				if gtkWidgetGetMapped(win) != 0 {
					mappedAtUnminimize.Add(1)
				}
			}
			prevUnminimize(win)
		}
	})
	defer w.onLoop(t, func() { gtkWindowUnminimize = prevUnminimize })

	// Minimize before first show, then show for the first time: must NOT call
	// gtk_window_unminimize so the pre-first-show minimize is preserved.
	w.onLoop(t, func() {
		w.windowCommand(&driver.WindowCommand{Action: driver.WindowMinimize})
		w.windowCommand(&driver.WindowCommand{Action: driver.WindowOrderFront})
	})
	waitFrameCondition(t, "window did not map on first show", func() (ok bool) {
		w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) != 0 })
		return
	})
	if got := unminimized.Load(); got != 0 {
		t.Fatalf("first show called gtk_window_unminimize %d times, want 0", got)
	}

	// Hide and reopen via WindowOrderFront (tray Focus) and WindowShow (tray Show):
	// each reopen must call gtk_window_unminimize while the window is still unmapped.
	for i, action := range []driver.WindowAction{driver.WindowOrderFront, driver.WindowShow} {
		w.onLoop(t, func() {
			w.windowCommand(&driver.WindowCommand{Action: driver.WindowHide})
		})
		waitFrameCondition(t, "window did not unmap on hide", func() (ok bool) {
			w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) == 0 })
			return
		})
		before := unminimized.Load()
		w.onLoop(t, func() {
			w.windowCommand(&driver.WindowCommand{Action: action})
		})
		waitFrameCondition(t, "window did not remap on reopen", func() (ok bool) {
			w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) != 0 })
			return
		})
		if got := unminimized.Load() - before; got != 1 {
			t.Errorf("reopen %d (%v): gtk_window_unminimize called %d times, want 1", i, action, got)
		}
		if got := mappedAtUnminimize.Load(); got != 0 {
			t.Errorf("reopen %d (%v): gtk_window_unminimize was called while mapped %d times", i, action, got)
		}
	}
}

// TestWaylandActivationSendsSingleRequest runs a real Wayland GTK client with
// WAYLAND_DEBUG=client and verifies that presenting or showing a hidden or
// already-mapped window with a supplied activation token emits exactly one
// xdg_activation_v1.activate request with that token and zero
// get_activation_token requests.
func TestWaylandActivationSendsSingleRequest(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const childEnv = "NSGO_TEST_WAYLAND_ACTIVATION_CHILD"
	if os.Getenv(childEnv) == "1" {
		w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-wl-activation", Width: 240, Height: 160})
		waitFrameCondition(t, "window did not map", func() (ok bool) {
			w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) != 0 })
			return
		})
		time.Sleep(200 * time.Millisecond)

		steps := []struct {
			name     string
			minimize bool
			hide     bool
			action   driver.WindowAction
		}{
			{"hidden-focus", false, true, driver.WindowOrderFront},
			{"mapped-focus", false, false, driver.WindowOrderFront},
			{"hidden-show", false, true, driver.WindowShow},
			{"mapped-show", false, false, driver.WindowShow},
			{"minimized-hidden-focus", true, true, driver.WindowOrderFront},
		}
		for _, step := range steps {
			if step.minimize {
				w.onLoop(t, func() {
					w.windowCommand(&driver.WindowCommand{Action: driver.WindowMinimize})
				})
				time.Sleep(100 * time.Millisecond)
			}
			if step.hide {
				w.onLoop(t, func() {
					w.windowCommand(&driver.WindowCommand{Action: driver.WindowHide})
				})
				waitFrameCondition(t, "window did not unmap for "+step.name, func() (ok bool) {
					w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) == 0 })
					return
				})
				time.Sleep(200 * time.Millisecond)
			}
			fmt.Fprintf(os.Stderr, "[%s]\n", step.name)
			w.onLoop(t, func() {
				grantActivation(step.name + "-token")
				w.windowCommand(&driver.WindowCommand{Action: step.action})
			})
			waitFrameCondition(t, "window did not map for "+step.name, func() (ok bool) {
				w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.win) != 0 })
				return
			})
			time.Sleep(300 * time.Millisecond)
			fmt.Fprintln(os.Stderr, "[end]")
		}
		return
	}

	if os.Getenv("WAYLAND_DISPLAY") == "" || strings.EqualFold(os.Getenv("GDK_BACKEND"), "x11") {
		t.Skip("requires a Wayland display")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestWaylandActivationSendsSingleRequest$", "-test.v")
	cmd.Env = append(os.Environ(),
		childEnv+"=1",
		"GDK_BACKEND=wayland",
		"WAYLAND_DEBUG=client",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("wayland activation child failed: %v\n%s", err, out)
	}
	log := string(out)
	for _, step := range []string{"hidden-focus", "mapped-focus", "hidden-show", "mapped-show", "minimized-hidden-focus"} {
		marker := "[" + step + "]\n"
		_, rest, ok := strings.Cut(log, marker)
		if !ok {
			t.Fatalf("missing step %q in log:\n%s", step, log)
		}
		section, _, ok := strings.Cut(rest, "[end]\n")
		if !ok {
			t.Fatalf("missing [end] for step %q in log:\n%s", step, log)
		}
		var sent []string
		for line := range strings.SplitSeq(section, "\n") {
			if strings.Contains(line, "get_activation_token(") || strings.Contains(line, "xdg_activation_v1") && strings.Contains(line, ".activate(") {
				sent = append(sent, strings.TrimSpace(line))
			}
		}
		wantToken := `.activate("` + step + `-token"`
		if len(sent) != 1 || !strings.Contains(sent[0], wantToken) {
			t.Errorf("step %s: activation requests = %q, want exactly one containing %q", step, sent, wantToken)
		}
	}
}
