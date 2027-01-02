//go:build windows && nsgodev

package windows

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestDevWindowFrameRestoresPlacementAndFullScreen(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	t.Run("root view", func(t *testing.T) { testDevWindowFrame(t, false) })
	t.Run("app root", func(t *testing.T) { testDevWindowFrame(t, true) })
}

func testDevWindowFrame(t *testing.T, appRoot bool) {
	path := filepath.Join(t.TempDir(), "frame")
	const title = "nsgo-dev-window-frame"
	start := func() (uintptr, devWindowState, func()) {
		t.Helper()
		t.Setenv(devWindowFrameEnv, path)
		opened := make(chan *core.Scope, 1)
		view := func(cx *core.Scope) core.Node {
			opened <- cx
			return core.View{}
		}
		opts := Options{Title: title, Width: 350, Height: 220}
		app := view
		if appRoot {
			opts.Hidden = true
			app = core.AppRoot(func(cx *core.Scope) { cx.SetMainView(view) })
		}
		rt := startRunThread(t, app, opts)
		waitForWindow(t, title, rt.done)
		var scope *core.Scope
		select {
		case scope = <-opened:
		case <-time.After(5 * time.Second):
			t.Fatal("the app did not render")
		}
		rt.setCloser(func() { scope.Post(scope.Quit) })
		stop := rt.Close
		// An app function's main view renders before its window opens: the first state is the one the window comes with.
		type initial struct {
			hwnd  uintptr
			state devWindowState
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			first := make(chan initial, 1)
			scope.Post(func() {
				env := scope.Env()
				native, _ := env.NativeWindow()
				first <- initial{native.Handle, devWindowState{Frame: env.WindowFrame(), FullScreen: env.FullScreen()}}
			})
			select {
			case got := <-first:
				if got.hwnd != 0 {
					return got.hwnd, got.state, stop
				}
			case <-time.After(time.Until(deadline)):
			}
			if time.Now().After(deadline) {
				t.Fatal("the app opened no window")
			}
		}
	}
	waitForState := func(want devWindowState) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			data, err := os.ReadFile(path)
			var saved devWindowState
			if err == nil && json.Unmarshal(data, &saved) == nil && saved == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("saved window state = %+v, want %+v", saved, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	hwnd, first, stop := start()
	moved := first
	onMain(t, hwnd, func(w *window) {
		frame := first.Frame
		frame.X, frame.Y = frame.X+30, frame.Y+25
		frame.Width, frame.Height = frame.Width+40, frame.Height+35
		w.placeAt(frame)
		moved.Frame = w.windowFrame()
	})
	if moved == first {
		t.Fatal("the first window did not move")
	}
	waitForState(moved)
	stop()

	hwnd, second, stop := start()
	if second != moved {
		t.Fatalf("reopened state = %+v, want %+v", second, moved)
	}
	onMain(t, hwnd, func(w *window) { w.toggleFullScreen() })
	full := moved
	full.FullScreen = true
	waitForState(full)
	stop()

	hwnd, third, stop := start()
	if !third.FullScreen {
		t.Fatal("the window did not open again in full screen")
	}
	onMain(t, hwnd, func(w *window) { w.toggleFullScreen() })
	waitForState(moved)
	stop()
}
