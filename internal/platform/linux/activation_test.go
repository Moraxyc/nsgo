//go:build linux && !android

package linux

import (
	"fmt"
	"slices"
	"testing"
	"time"
	"unsafe"
)

type stubWindowOps struct {
	calls         []string
	mapped        map[uintptr]bool
	visible       map[uintptr]bool
	active        map[uintptr]bool
	surfaces      map[uintptr]uintptr
	topStates     map[uintptr]uint32
	displayServer string
	serverTime    uint32
}

func installStubWindowOps(t *testing.T) *stubWindowOps {
	t.Helper()
	ops := &stubWindowOps{
		mapped:        map[uintptr]bool{},
		visible:       map[uintptr]bool{},
		active:        map[uintptr]bool{},
		surfaces:      map[uintptr]uintptr{},
		topStates:     map[uintptr]uint32{},
		displayServer: "x11",
		serverTime:    42,
	}

	prevMapped := gtkWidgetGetMapped
	prevUnminimize := gtkWindowUnminimize
	prevSetVisible := gtkWidgetSetVisible
	prevGetVisible := gtkWidgetGetVisible
	prevPresent := gtkWindowPresent
	prevPresentWithTime := gtkWindowPresentWithTime
	prevStartupID := gtkWindowSetStartupID
	prevToplevelStartupID := gdkToplevelSetStartupID
	prevIsActive := gtkWindowIsActive
	prevNativeSurface := gtkNativeGetSurface
	prevToplevelState := gdkToplevelGetState
	prevDisplayDefault := gdkDisplayGetDefault
	prevTypeIsA := gTypeIsA
	prevX11DisplayType := gdkX11DisplayType
	prevX11ServerTime := gdkX11GetServerTime
	prevWaylandDisplayType := gdkWaylandDisplayType
	prevBindX11 := bindX11Panels
	prevX11Ready := x11PanelsReady
	prevActivation := activation

	const (
		stubDisplay     = uintptr(0x10)
		stubX11Type     = uintptr(0x11)
		stubWaylandType = uintptr(0x12)
	)

	gtkWidgetGetMapped = func(win uintptr) int32 {
		if ops.mapped[win] {
			return 1
		}
		return 0
	}
	gtkWindowUnminimize = func(win uintptr) {
		ops.calls = append(ops.calls, "unminimize")
	}
	gtkWidgetSetVisible = func(win uintptr, vis int32) {
		if vis != 0 {
			ops.calls = append(ops.calls, "show")
			ops.visible[win] = true
			ops.mapped[win] = true
		} else {
			ops.calls = append(ops.calls, "hide")
			ops.visible[win] = false
			ops.mapped[win] = false
		}
	}
	gtkWidgetGetVisible = func(win uintptr) int32 {
		if ops.visible[win] {
			return 1
		}
		return 0
	}
	gtkWindowPresent = func(win uintptr) {
		ops.calls = append(ops.calls, "present")
		ops.visible[win] = true
		ops.mapped[win] = true
	}
	gtkWindowPresentWithTime = func(win uintptr, ts uint32) {
		ops.calls = append(ops.calls, fmt.Sprintf("present-with-time:%d", ts))
		ops.visible[win] = true
		ops.mapped[win] = true
	}
	gtkWindowSetStartupID = func(win uintptr, id *byte) {
		ops.calls = append(ops.calls, "startup:"+goString(uintptr(unsafe.Pointer(id))))
	}
	gdkToplevelSetStartupID = func(surface uintptr, id *byte) {
		ops.calls = append(ops.calls, "toplevel-startup:"+goString(uintptr(unsafe.Pointer(id))))
	}
	gtkWindowIsActive = func(win uintptr) int32 {
		if ops.active[win] {
			return 1
		}
		return 0
	}
	gtkNativeGetSurface = func(win uintptr) uintptr {
		return ops.surfaces[win]
	}
	gdkToplevelGetState = func(surface uintptr) uint32 {
		return ops.topStates[surface]
	}
	gdkDisplayGetDefault = func() uintptr {
		if ops.displayServer == "" {
			return 0
		}
		return stubDisplay
	}
	gdkX11DisplayType = func() uintptr { return stubX11Type }
	gdkX11GetServerTime = func(surface uintptr) uint32 {
		ops.calls = append(ops.calls, "x11-server-time")
		return ops.serverTime
	}
	gdkWaylandDisplayType = func() uintptr { return stubWaylandType }
	gTypeIsA = func(instance, typ uintptr) int32 {
		if instance != stubDisplay {
			return 0
		}
		switch ops.displayServer {
		case "x11":
			if typ == stubX11Type {
				return 1
			}
		case "wayland":
			if typ == stubWaylandType {
				return 1
			}
		}
		return 0
	}
	bindX11Panels = func() {}
	x11PanelsReady = false
	activation = struct {
		token string
		given time.Time
	}{}

	t.Cleanup(func() {
		gtkWidgetGetMapped = prevMapped
		gtkWindowUnminimize = prevUnminimize
		gtkWidgetSetVisible = prevSetVisible
		gtkWidgetGetVisible = prevGetVisible
		gtkWindowPresent = prevPresent
		gtkWindowPresentWithTime = prevPresentWithTime
		gtkWindowSetStartupID = prevStartupID
		gdkToplevelSetStartupID = prevToplevelStartupID
		gtkWindowIsActive = prevIsActive
		gtkNativeGetSurface = prevNativeSurface
		gdkToplevelGetState = prevToplevelState
		gdkDisplayGetDefault = prevDisplayDefault
		gTypeIsA = prevTypeIsA
		gdkX11DisplayType = prevX11DisplayType
		gdkX11GetServerTime = prevX11ServerTime
		gdkWaylandDisplayType = prevWaylandDisplayType
		bindX11Panels = prevBindX11
		x11PanelsReady = prevX11Ready
		activation = prevActivation
	})
	return ops
}

func TestPrepareShowPreservesPreFirstShowMinimize(t *testing.T) {
	t.Run("presentWindow", func(t *testing.T) {
		ops := installStubWindowOps(t)
		w := &window{win: 0x100}

		// First show must not call gtk_window_unminimize so an intentional
		// minimize requested before first show is preserved.
		w.presentWindow()
		if want := []string{"show", "present"}; !slices.Equal(ops.calls, want) {
			t.Fatalf("first presentWindow calls = %v, want %v", ops.calls, want)
		}
		if !w.shownOnce {
			t.Fatal("shownOnce was not set after first presentWindow")
		}
	})

	t.Run("showWindow", func(t *testing.T) {
		ops := installStubWindowOps(t)
		w := &window{win: 0x101}

		w.showWindow()
		if want := []string{"show"}; !slices.Equal(ops.calls, want) {
			t.Fatalf("first showWindow calls = %v, want %v", ops.calls, want)
		}
		if !w.shownOnce {
			t.Fatal("shownOnce was not set after first showWindow")
		}
	})
}

func TestReopenHiddenWindowUnminimizesBeforeMapping(t *testing.T) {
	t.Run("presentWindow with activation token", func(t *testing.T) {
		ops := installStubWindowOps(t)
		w := &window{win: 0x200}

		// Initial show -> hide -> tray Focus reopen.
		w.presentWindow()
		ops.calls = nil
		gtkWidgetSetVisible(w.win, 0)
		ops.calls = nil

		grantActivation("tray-token-1")
		w.presentWindow()
		want := []string{"unminimize", "startup:tray-token-1", "show", "present"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("reopen presentWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("showWindow with activation token", func(t *testing.T) {
		ops := installStubWindowOps(t)
		w := &window{win: 0x201}

		// Initial show -> hide -> tray Show reopen with activation token.
		w.presentWindow()
		gtkWidgetSetVisible(w.win, 0)
		ops.calls = nil

		grantActivation("tray-token-2")
		w.showWindow()
		want := []string{"unminimize", "startup:tray-token-2", "show", "present"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("reopen showWindow (with token) calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("showWindow without activation token", func(t *testing.T) {
		ops := installStubWindowOps(t)
		w := &window{win: 0x202}

		// Initial show -> hide -> non-activating Show reopen.
		w.presentWindow()
		gtkWidgetSetVisible(w.win, 0)
		ops.calls = nil

		w.showWindow()
		want := []string{"unminimize", "show"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("reopen showWindow (no token) calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("repeated hide and reopen cycles", func(t *testing.T) {
		ops := installStubWindowOps(t)
		w := &window{win: 0x203}

		w.presentWindow()
		for i := range 2 {
			gtkWidgetSetVisible(w.win, 0)
			ops.calls = nil
			if i == 0 {
				w.presentWindow()
				if want := []string{"unminimize", "show", "present"}; !slices.Equal(ops.calls, want) {
					t.Fatalf("cycle %d presentWindow calls = %v, want %v", i, ops.calls, want)
				}
			} else {
				w.showWindow()
				if want := []string{"unminimize", "show"}; !slices.Equal(ops.calls, want) {
					t.Fatalf("cycle %d showWindow calls = %v, want %v", i, ops.calls, want)
				}
			}
		}
	})
}

func TestMappedWindowDoesNotCallUnminimize(t *testing.T) {
	ops := installStubWindowOps(t)
	w := &window{win: 0x300}
	ops.surfaces[w.win] = 0x301

	// Show once; window stays mapped.
	w.presentWindow()
	ops.calls = nil

	// Presenting an already-mapped window (for example restoring a mapped
	// minimized window) must not call gtk_window_unminimize, which would
	// trigger an extra present before gtkWindowSetStartupID / gtkWindowPresent.
	ops.topStates[0x301] = toplevelMinimized
	grantActivation("tray-token-3")
	w.showWindow()
	if want := []string{"startup:tray-token-3", "show", "x11-server-time", "present-with-time:42"}; !slices.Equal(ops.calls, want) {
		t.Fatalf("mapped showWindow calls = %v, want %v", ops.calls, want)
	}

	// Non-activating showWindow on an already-mapped non-minimized window must
	// not call gtk_window_unminimize (which would steal focus on X11).
	ops.topStates[0x301] = 0
	ops.calls = nil
	w.showWindow()
	if want := []string{"show"}; !slices.Equal(ops.calls, want) {
		t.Fatalf("mapped non-activating showWindow calls = %v, want %v", ops.calls, want)
	}
}

func TestSyncOwnedVisibilityUnminimizesReopenedChild(t *testing.T) {
	ops := installStubWindowOps(t)
	parent := &window{win: 0x400, visible: true, shownOnce: true}
	child := &window{win: 0x401, parentWindow: parent, visible: true}
	ops.visible[parent.win] = true
	ops.mapped[parent.win] = true

	childHandle := registerWindow(child)
	t.Cleanup(func() { windowHandles.Delete(childHandle) })

	// First time showing child: must not unminimize.
	parent.syncOwnedVisibility()
	if want := []string{"show"}; !slices.Equal(ops.calls, want) {
		t.Fatalf("first syncOwnedVisibility calls = %v, want %v", ops.calls, want)
	}

	// Hide parent -> hides child.
	ops.visible[parent.win] = false
	ops.mapped[parent.win] = false
	ops.calls = nil
	parent.syncOwnedVisibility()
	if want := []string{"hide"}; !slices.Equal(ops.calls, want) {
		t.Fatalf("hide syncOwnedVisibility calls = %v, want %v", ops.calls, want)
	}

	// Show parent again -> child is unmapped and previously shown, so it
	// clears sticky minimize before mapping.
	ops.visible[parent.win] = true
	ops.mapped[parent.win] = true
	ops.calls = nil
	parent.syncOwnedVisibility()
	if want := []string{"unminimize", "show"}; !slices.Equal(ops.calls, want) {
		t.Fatalf("reopen syncOwnedVisibility calls = %v, want %v", ops.calls, want)
	}
}

func TestWaylandPresentWithTokenUsesToplevelStartupID(t *testing.T) {
	t.Run("hidden window via presentWindow", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.displayServer = "wayland"
		w := &window{win: 0x500}
		ops.surfaces[w.win] = 0x501

		w.presentWindow()
		gtkWidgetSetVisible(w.win, 0)
		ops.calls = nil

		grantActivation("wl-token-hidden")
		w.presentWindow()
		want := []string{"unminimize", "show", "toplevel-startup:wl-token-hidden"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("Wayland hidden presentWindow calls = %v, want %v", ops.calls, want)
		}
		if activationGranted() {
			t.Fatal("activation token was not consumed")
		}
	})

	t.Run("hidden window via showWindow", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.displayServer = "wayland"
		w := &window{win: 0x502}
		ops.surfaces[w.win] = 0x503

		w.presentWindow()
		gtkWidgetSetVisible(w.win, 0)
		ops.calls = nil

		grantActivation("wl-token-show-hidden")
		w.showWindow()
		want := []string{"unminimize", "show", "toplevel-startup:wl-token-show-hidden"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("Wayland hidden showWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("mapped window via presentWindow", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.displayServer = "wayland"
		w := &window{win: 0x504}
		ops.surfaces[w.win] = 0x505

		w.presentWindow()
		ops.calls = nil

		grantActivation("wl-token-mapped")
		w.presentWindow()
		want := []string{"show", "toplevel-startup:wl-token-mapped"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("Wayland mapped presentWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("mapped minimized window via showWindow", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.displayServer = "wayland"
		w := &window{win: 0x506}
		ops.surfaces[w.win] = 0x507

		w.presentWindow()
		ops.topStates[0x507] = toplevelMinimized
		ops.calls = nil

		grantActivation("wl-token-minimized")
		w.showWindow()
		want := []string{"show", "toplevel-startup:wl-token-minimized"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("Wayland mapped minimized showWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("first show with token preserves pre-first-show minimize", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.displayServer = "wayland"
		w := &window{win: 0x508}
		ops.surfaces[w.win] = 0x509

		grantActivation("wl-token-first")
		w.presentWindow()
		want := []string{"show", "toplevel-startup:wl-token-first"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("Wayland first presentWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("without token or expired token still calls gtkWindowPresent", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.displayServer = "wayland"
		w := &window{win: 0x50a}
		ops.surfaces[w.win] = 0x50b

		w.presentWindow()
		ops.calls = nil

		// No token on mapped window.
		w.presentWindow()
		if want := []string{"show", "present"}; !slices.Equal(ops.calls, want) {
			t.Fatalf("Wayland mapped no-token calls = %v, want %v", ops.calls, want)
		}

		// Expired token on hidden window.
		gtkWidgetSetVisible(w.win, 0)
		ops.calls = nil
		activation.token = "expired-token"
		activation.given = time.Now().Add(-activationLife - time.Second)
		w.presentWindow()
		if want := []string{"unminimize", "show", "present"}; !slices.Equal(ops.calls, want) {
			t.Fatalf("Wayland hidden expired-token calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("fallback when surface is unavailable", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.displayServer = "wayland"
		w := &window{win: 0x50c}

		grantActivation("wl-token-fallback")
		w.presentWindow()
		want := []string{"show", "startup:wl-token-fallback", "present"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("Wayland no-surface fallback calls = %v, want %v", ops.calls, want)
		}
	})
}

func TestDropActivationTokenOnPress(t *testing.T) {
	_ = installStubWindowOps(t)
	prevEventType := gdkEventGetEventType
	t.Cleanup(func() { gdkEventGetEventType = prevEventType })

	var evType int32
	gdkEventGetEventType = func(uintptr) int32 { return evType }

	for _, tc := range []struct {
		name      string
		typ       int32
		wantDrops bool
	}{
		{"key press", gdkKeyPress, true},
		{"button press", gdkButtonPress, true},
		{"touch begin", gdkTouchBegin, true},
		{"motion notify", gdkMotionNotify, false},
		{"button release", gdkButtonRelease, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			grantActivation("kept-token")
			evType = tc.typ
			if got := dropActivationTokenCallback(0, 0x1, 0); got != 0 {
				t.Fatalf("dropActivationTokenCallback returned %d, want 0 (propagate)", got)
			}
			if got := !activationGranted(); got != tc.wantDrops {
				t.Fatalf("dropped = %v, want %v", got, tc.wantDrops)
			}
		})
	}
}

func TestX11StartupIDHasTime(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want bool
	}{
		{"", false},
		{"app-token", false},
		{"_TIME", false},
		{"_TIME0", false},
		{"_TIMEabc", false},
		{"_TIME4294967296", false},
		{"_TIME4294967295", true},
		{"_TIME12345", true},
		{"launcher-123_TIME67890", true},
		{"launcher_TIME0_TIME42", true},
		{"launcher_TIME42_TIME0", false},
	} {
		if got := x11StartupIDHasTime(tc.id); got != tc.want {
			t.Errorf("x11StartupIDHasTime(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestX11PresentUsesServerTimeWithoutStartupTimestamp(t *testing.T) {
	t.Run("no token uses server time", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.serverTime = 98765
		w := &window{win: 0x600}
		ops.surfaces[w.win] = 0x601

		w.presentWindow()
		want := []string{"show", "x11-server-time", "present-with-time:98765"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("X11 presentWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("reopen hidden window uses unminimize then server time", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.serverTime = 55555
		w := &window{win: 0x602}
		ops.surfaces[w.win] = 0x603

		w.presentWindow()
		gtkWidgetSetVisible(w.win, 0)
		ops.calls = nil

		w.presentWindow()
		want := []string{"unminimize", "show", "x11-server-time", "present-with-time:55555"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("X11 hidden presentWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("opaque token without _TIME still uses server time", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.serverTime = 77777
		w := &window{win: 0x604}
		ops.surfaces[w.win] = 0x605

		grantActivation("opaque-token")
		w.presentWindow()
		want := []string{"startup:opaque-token", "show", "x11-server-time", "present-with-time:77777"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("X11 opaque-token presentWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("startup ID with _TIME preserves launcher timestamp", func(t *testing.T) {
		ops := installStubWindowOps(t)
		w := &window{win: 0x606}
		ops.surfaces[w.win] = 0x607

		grantActivation("gnome-shell-123_TIME456789")
		w.presentWindow()
		want := []string{"startup:gnome-shell-123_TIME456789", "show", "present"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("X11 _TIME startup ID presentWindow calls = %v, want %v", ops.calls, want)
		}
	})

	t.Run("falls back to gtkWindowPresent when server time is zero", func(t *testing.T) {
		ops := installStubWindowOps(t)
		ops.serverTime = 0
		w := &window{win: 0x608}
		ops.surfaces[w.win] = 0x609

		w.presentWindow()
		want := []string{"show", "x11-server-time", "present"}
		if !slices.Equal(ops.calls, want) {
			t.Fatalf("X11 zero server-time calls = %v, want %v", ops.calls, want)
		}
	})
}
