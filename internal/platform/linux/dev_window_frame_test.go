//go:build linux && !android && nsgodev

package linux

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// devWindowTest opens the main window again and again with one dev session's frame file, as nsgo dev's restarts do.
type devWindowTest struct {
	*testing.T
	path string
}

func (t devWindowTest) open(appRoot, maximized bool) (w *window, size driver.Size) {
	t.Helper()
	t.Setenv(devWindowFrameEnv, t.path)
	started := make(chan driver.Size, 1)
	view := func(cx *core.Scope) core.Node {
		frame := cx.Env().WindowFrame()
		started <- driver.Size{Width: frame.Width, Height: frame.Height}
		return core.View{}
	}
	app, opts := view, Options{Title: "NSGo development window", Width: 280, Height: 220, Maximized: maximized}
	if appRoot {
		app, opts.Hidden = core.AppRoot(func(cx *core.Scope) { cx.SetMainView(view) }), true
	}
	root := startTestWindow(t.T, app, opts)
	select {
	case size = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the window did not render")
	}
	w = root
	if appRoot {
		t.waitFor("opening the app's main window", func() bool {
			root.onLoop(t.T, func() {
				windowHandles.Range(func(_, value any) bool {
					if child := value.(*window); child.opener == root && !child.closing.Load() {
						w = child
					}
					return true
				})
			})
			return w != root
		})
	}
	t.waitFor("mapping the window", func() bool {
		var mapped bool
		w.onLoop(t.T, func() { mapped = gtkWidgetGetMapped(w.win) != 0 && gtkWidgetGetWidth(w.surface) > 0 })
		return mapped
	})
	return w, size
}

func (t devWindowTest) quit(w *window) {
	t.Helper()
	w.onLoop(t.T, func() {
		if w.opener != nil {
			w = w.opener
		}
		w.close()
	})
}

func (t devWindowTest) waitFor(what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !check(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen; saved %+v", what, t.saved())
		}
	}
}

func (t devWindowTest) saved() (state devWindowState) {
	if data, err := os.ReadFile(t.path); err == nil {
		_ = json.Unmarshal(data, &state)
	}
	return state
}

// waitSaved waits for the size and full screen the next run restores.
func (t devWindowTest) waitSaved(size driver.Size, fullScreen bool) {
	t.Helper()
	t.waitFor("saving the window's state", func() bool {
		state := t.saved()
		return state.Frame.Width == size.Width && state.Frame.Height == size.Height && state.FullScreen == fullScreen
	})
}

func TestDevWindowFrameRestoresSizeAndFullScreen(t *testing.T) {
	d := devWindowTest{t, filepath.Join(t.TempDir(), "frame")}
	isFull := func(w *window) (full bool) {
		w.onLoop(t, func() { full = gtkWindowIsFullscreen(w.win) != 0 })
		return full
	}

	w, _ := d.open(false, false)
	resized := driver.Size{Width: 390, Height: 290}
	w.onLoop(t, func() { gtkWindowSetDefaultSize(w.win, 390, 290) })
	d.waitSaved(resized, false)
	d.quit(w)

	w, size := d.open(false, false)
	if size != resized {
		t.Fatalf("size after reopening = %v, want %v", size, resized)
	}
	if c := openFrameXClient(t); len(c.property(c.root, "_NET_SUPPORTING_WM_CHECK", desktopXAWindow)) == 0 {
		var x11 bool
		w.onLoop(t, func() { x11 = drawsOnX11() })
		if x11 {
			t.Skip("requires a real EWMH window manager for full screen")
		}
	}
	w.onLoop(t, func() { gtkWindowFullscreen(w.win) })
	d.waitSaved(resized, true)
	d.quit(w)

	w, _ = d.open(false, false)
	d.waitFor("restoring native full screen", func() bool { return isFull(w) })
	// Mutter takes its title bar off the height of any window that opened full screen.
	var titleBar driver.Points
	w.onLoop(t, func() { gtkWindowUnfullscreen(w.win) })
	d.waitFor("leaving full screen", func() bool { return !isFull(w) && !d.saved().FullScreen })
	w.onLoop(t, func() {
		if drawsOnX11() {
			_, xid, _ := w.x11Window()
			c := openFrameXClient(t)
			if frame := c.property(xid, "_NET_FRAME_EXTENTS", desktopXACardinal); len(frame) == 4 {
				titleBar = driver.Points(frame[2]) / driver.Points(max(gtkWidgetGetScaleFactor(w.win), 1))
			}
		}
	})
	if got := d.saved().Frame; got.Width != resized.Width || got.Height != resized.Height && got.Height != resized.Height-titleBar {
		t.Fatalf("size after leaving full screen = %vx%v, want %v, or %v less high", got.Width, got.Height, resized, titleBar)
	}
	d.quit(w)
}

// TestDevWindowFrameRestoresPosition reads where the X server has the window, apart from what the backend reports: its main window opens again where it was, out of full screen too, and on a monitor still connected.
func TestDevWindowFrameRestoresPosition(t *testing.T) {
	for _, appRoot := range []bool{false, true} {
		name := "root view"
		if appRoot {
			name = "app root"
		}
		t.Run(name, func(t *testing.T) {
			d := devWindowTest{t, filepath.Join(t.TempDir(), "frame")}
			w, _ := d.open(appRoot, false)
			c := openFrameXClient(t)
			var placed bool
			var scale driver.Points
			var screens []driver.DisplayInfo
			w.onLoop(t, func() {
				placed, screens = w.canPlace(), displays()
				scale = driver.Points(max(gtkWidgetGetScaleFactor(w.win), 1))
			})
			if !placed {
				t.Skip("the display server places windows itself")
			}
			managed := len(c.property(c.root, "_NET_SUPPORTING_WM_CHECK", desktopXAWindow)) != 0
			at := func(w *window) driver.Point {
				var xid uintptr
				w.onLoop(t, func() { _, xid, _ = w.x11Window() })
				p := c.outerPosition(xid)
				return driver.Point{X: p.X / scale, Y: p.Y / scale}
			}
			waitAt := func(w *window, want driver.Point) {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for got := at(w); got != want; got = at(w) {
					if time.Now().After(deadline) {
						t.Fatalf("the window is at %v, want %v; saved %+v", got, want, d.saved())
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			waitSavedAt := func(want driver.Point) {
				t.Helper()
				d.waitFor("saving the position", func() bool {
					f := d.saved().Frame
					return f.Move && f.X == want.X && f.Y == want.Y
				})
			}

			// On the last monitor, and full screen on the first: the two differ where there are several.
			area := screens[len(screens)-1].VisibleFrame
			moved, corner := driver.Point{X: area.Origin.X + 173, Y: area.Origin.Y + 129}, screens[0].Frame.Origin
			w.onLoop(t, func() { w.setFrame(driver.WindowFrame{Move: true, X: moved.X, Y: moved.Y}) })
			waitAt(w, moved)
			waitSavedAt(moved)
			d.quit(w)

			// More than one restart, as an offset for the window manager's frame would add up.
			for range 3 {
				w, _ = d.open(appRoot, false)
				waitAt(w, moved)
				waitSavedAt(moved)
				d.quit(w)
			}

			if managed {
				w, _ = d.open(appRoot, false)
				waitAt(w, moved)
				w.onLoop(t, func() { w.setFullScreen(true, screens[0].ID) })
				d.waitFor("saving full screen", func() bool { return d.saved().FullScreen })
				waitAt(w, corner)
				waitSavedAt(moved)
				d.quit(w)
				w, _ = d.open(appRoot, false)
				waitAt(w, corner)
				waitSavedAt(moved)
				w.onLoop(t, func() { w.setFullScreen(false, "") })
				waitAt(w, moved)
				d.waitFor("saving the regular window", func() bool { return !d.saved().FullScreen })
				waitSavedAt(moved)
				d.quit(w)

				w, _ = d.open(appRoot, true)
				d.waitFor("maximizing the window", func() (filled bool) {
					w.onLoop(t, func() {
						filled = gtkWindowIsMaximized(w.win) != 0 && gtkWidgetGetWidth(w.win) > int32(d.saved().Frame.Width)
					})
					return filled
				})
				time.Sleep(2 * devWindowSettle) // a position taken from the screen's corner would be saved by now
				waitSavedAt(moved)
				w.onLoop(t, func() { w.setMaximized(false) })
				waitAt(w, moved)
				d.quit(w)
			}

			// Its monitor went away.
			state := d.saved()
			state.Frame.X, state.Frame.Y, state.FullScreen = 20000, 9000, false
			data, err := json.Marshal(state)
			if err == nil {
				err = os.WriteFile(d.path, data, 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			w, _ = d.open(appRoot, false)
			w.onLoop(t, func() { area = displays()[0].VisibleFrame })
			waitAt(w, driver.Point{
				X: driver.Points(math.Round(float64((area.Origin.X+(area.Size.Width-state.Frame.Width)/2)*scale))) / scale,
				Y: driver.Points(math.Round(float64((area.Origin.Y+(area.Size.Height-state.Frame.Height)/2)*scale))) / scale,
			})
			d.quit(w)
		})
	}
}
