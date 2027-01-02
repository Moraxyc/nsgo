//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// openFramePanel shows an app's one panel, of opts, and returns it with the app's own window, whose loop it shares.
func openFramePanel(t *testing.T, opts core.PanelOptions, content func(*core.Scope) core.Node) (own, panel *window, cx *core.Scope) {
	t.Helper()
	if testing.Short() {
		t.Skip("opens windows")
	}
	opts.Width, opts.Height = 160, 100
	ready := make(chan *core.Scope, 1)
	own = startTestWindow(t, core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		p := cx.OpenPanel(opts, func(inside *core.Scope) core.Node {
			ready <- inside
			return content(inside)
		})
		p.Show()
	}), Options{Title: "nsgo-panel-frame", Width: 100, Height: 80, Hidden: true})
	t.Cleanup(func() { own.onLoop(t, own.close) })
	cx = <-ready
	var docks bool
	own.onLoop(t, func() { docks = own.canDockPanels() })
	if opts.Dock != (core.PanelDock{}) && !docks {
		t.Skip("docking a panel needs X11 or layer-shell")
	}
	waitPanel(t, "the panel to show", func() (shown bool) {
		own.onLoop(t, func() {
			windowHandles.Range(func(_, v any) bool {
				if w := v.(*window); w.opener == own && w.kind == driver.SurfacePanel && !w.closing.Load() {
					panel = w
				}
				return panel == nil
			})
			shown = panel != nil && panel.panelFrameVisible() && gtkWidgetGetWidth(panel.win) == 160
		})
		return shown
	})
	own.onLoop(t, func() {
		panel.envPin = func(env driver.Environment) driver.Environment { env.ReduceMotion = false; return env }
	})
	return own, panel, cx
}

func blankPanel(*core.Scope) core.Node { return core.View{} }

// TestPanelFrameAnimates steps panels to a frame asked for animated, with the frames under the test's control: GTK's default size is what the panel was last given, and its corner X11's.
func TestPanelFrameAnimates(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts core.PanelOptions
	}{
		{"managed", core.PanelOptions{}},
		{"unmanaged", core.PanelOptions{NoActivate: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own, panel, _ := openFramePanel(t, tc.opts, blankPanel)
			own.onLoop(t, func() {
				frame := func(f driver.WindowFrame) {
					panel.windowCommand(&driver.WindowCommand{Action: driver.WindowSetFrame, Frame: f})
				}
				check := func(what string, width, height int32) {
					t.Helper()
					if w, h := panel.panelSize(); w != width || h != height {
						t.Errorf("%s: panel is %dx%d, want %dx%d", what, w, h, width, height)
					}
				}
				frame(driver.WindowFrame{Width: 300, Animated: true})
				check("the request", 160, 100)
				start := time.Now()
				if !panel.stepPanelFrame(start.Add(40 * time.Millisecond)) {
					t.Error("the motion ended early")
				}
				if w, h := panel.panelSize(); w <= 160 || w >= 300 || h != 100 {
					t.Errorf("no intermediate width: %dx%d", w, h)
				}
				if panel.stepPanelFrame(start.Add(time.Second)) {
					t.Error("the motion goes on past its end")
				}
				check("the end", 300, 100)

				// A newer destination starts where the panel is.
				frame(driver.WindowFrame{Width: 160, Animated: true})
				panel.stepPanelFrame(time.Now().Add(40 * time.Millisecond))
				mid, _ := panel.panelSize()
				frame(driver.WindowFrame{Width: 400, Animated: true})
				if w, _ := panel.panelSize(); w != mid || w >= 300 || w <= 160 {
					t.Errorf("redirecting jumped from %d to %d", mid, w)
				}
				frame(driver.WindowFrame{Width: 210})
				check("an unanimated request", 210, 100)
				if panel.panelMotion.Active() {
					t.Error("an unanimated request left the motion running")
				}

				frame(driver.WindowFrame{Width: 280, Animated: true})
				panel.envPin = func(env driver.Environment) driver.Environment { env.ReduceMotion = true; return env }
				panel.stepPanelFrame(time.Now())
				check("turning on reduced motion", 280, 100)
				frame(driver.WindowFrame{Width: 230, Animated: true})
				check("reduced motion", 230, 100)
				panel.envPin = func(env driver.Environment) driver.Environment { env.ReduceMotion = false; return env }

				frame(driver.WindowFrame{Width: 310, Animated: true})
				panel.windowCommand(&driver.WindowCommand{Action: driver.WindowHide})
				panel.stepPanelFrame(time.Now().Add(time.Second))
				check("hiding", 230, 100)
				frame(driver.WindowFrame{Width: 195, Animated: true})
				check("a hidden panel", 195, 100)
			})
		})
	}
}

// TestPanelFrameFollowsTheFrameClock leaves the motion to GTK's frame clock and watches the native window.
func TestPanelFrameFollowsTheFrameClock(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts core.PanelOptions
	}{
		{"managed", core.PanelOptions{}},
		{"unmanaged", core.PanelOptions{NoActivate: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own, panel, cx := openFramePanel(t, tc.opts, blankPanel)
			var placed bool
			var from driver.Point
			own.onLoop(t, func() { from, placed = panel.framePosition() })
			to := core.WindowFrame{Width: 400, Height: 260, Animated: true}
			if placed {
				to.Move, to.X, to.Y = true, from.X+90, from.Y+60
			}
			cx.Post(func() { cx.SetWindowFrame(to) })
			sized, moved := false, !placed
			waitPanel(t, "the panel to reach its frame", func() (done bool) {
				own.onLoop(t, func() {
					width, height := gtkWidgetGetWidth(panel.win), gtkWidgetGetHeight(panel.win)
					at, _ := panel.framePosition()
					sized = sized || width > 160 && width < 400
					moved = moved || at.X > from.X && at.X < to.X
					done = width == 400 && height == 260 && !panel.panelMotion.Active() && (!placed || at == driver.Point{X: to.X, Y: to.Y})
				})
				return done
			})
			if !sized || !moved {
				t.Errorf("no frame between the two was seen: size %v, corner %v", sized, moved)
			}
			own.onLoop(t, func() {
				panel.updateEnvironment()
				if f := panel.env.WindowFrame; f.Width != 400 || f.Height != 260 {
					t.Errorf("Env.WindowFrame = %+v", f)
				}
			})
		})
	}
}

// TestPanelPlacedInMotionTakesItsRequestedSize places a panel beside an anchor before its motion ends: it has the size it was going to at once, as on the other desktops (#7379), and stays beside the anchor.
func TestPanelPlacedInMotionTakesItsRequestedSize(t *testing.T) {
	for name, unmanaged := range map[string]bool{"managed": false, "unmanaged": true} {
		t.Run(name, func(t *testing.T) {
			own, panel, _ := openFramePanel(t, core.PanelOptions{NoActivate: unmanaged}, blankPanel)
			anchor := driver.Bounds{Origin: driver.Point{X: 300, Y: 200}, Size: driver.Size{Width: 40, Height: 20}}
			var want driver.Point
			skip := false
			own.onLoop(t, func() {
				if skip = !panel.canPlace(); skip {
					return
				}
				panel.windowCommand(&driver.WindowCommand{Action: driver.WindowSetFrame, Frame: driver.WindowFrame{Width: 280, Height: 150, Animated: true}})
				panel.stepPanelFrame(time.Now().Add(40 * time.Millisecond))
				panel.windowCommand(&driver.WindowCommand{Action: driver.WindowSetAnchor, Placement: driver.WindowPlaceBottom, AnchorBounds: anchor})
				if w, h := panel.panelSize(); w != 280 || h != 150 || panel.panelMotion.Active() {
					t.Errorf("placed at %dx%d, moving %v", w, h, panel.panelMotion.Active())
				}
				want, _ = driver.PlaceWindow(anchor, driver.Size{Width: 280, Height: 150}, displays()[0].VisibleFrame, driver.WindowPlaceBottom, driver.WindowAlignCenter)
			})
			if skip {
				t.Skip("placing a panel needs X11")
			}
			waitPanel(t, "the panel beside its anchor", func() (ok bool) {
				own.onLoop(t, func() {
					at, _ := panel.framePosition()
					ok = at == want && gtkWidgetGetWidth(panel.win) == 280 && gtkWidgetGetHeight(panel.win) == 150
				})
				return ok
			})
		})
	}
}

// TestDockedPanelFrameAnimationKeepsItsEdge eases a docked panel's size, its outer edge fixed.
func TestDockedPanelFrameAnimationKeepsItsEdge(t *testing.T) {
	own, panel, _ := openFramePanel(t, core.PanelOptions{NoActivate: true, Dock: core.PanelDock{Edge: core.PlaceRight, Margin: 10}}, blankPanel)
	own.onLoop(t, func() {
		if !panel.canPlace() {
			return // A layer's edge is the compositor's to keep.
		}
		right := func() driver.Points {
			at, _ := panel.framePosition()
			width, _ := panel.panelSize()
			return at.X + driver.Points(width)
		}
		edge := right()
		panel.windowCommand(&driver.WindowCommand{Action: driver.WindowFitSize, Frame: driver.WindowFrame{Width: 280, Height: 150, Animated: true}})
		start := time.Now()
		for _, at := range []time.Duration{20 * time.Millisecond, 40 * time.Millisecond, 90 * time.Millisecond} {
			panel.stepPanelFrame(start.Add(at))
			if w, h := panel.panelSize(); w <= 160 || w >= 280 || h <= 100 || h >= 150 || right() != edge {
				t.Errorf("at %v: %dx%d with its edge at %v, want between the sizes at %v", at, w, h, right(), edge)
			}
		}
		panel.stepPanelFrame(start.Add(time.Second))
		if w, h := panel.panelSize(); w != 280 || h != 150 || right() != edge {
			t.Errorf("the docked panel ended at %dx%d, edge %v, want 280x150 at %v", w, h, right(), edge)
		}
	})
}

// TestPanelFrameAnimationRepicksStationaryHover moves a panel under a pointer that stays where it is on the screen.
func TestPanelFrameAnimationRepicksStationaryHover(t *testing.T) {
	events := make(chan string, 16)
	own, panel, _ := openFramePanel(t, core.PanelOptions{NoActivate: true}, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(80), Height: core.Pt(100)},
			OnMouseEnter: func(core.MouseEvent) { events <- "enter" },
			OnMouseLeave: func(core.MouseEvent) { events <- "leave" }}
	})
	skip := false
	own.onLoop(t, func() {
		if skip = !panel.canPlace(); skip {
			return
		}
		panel.pointerIn, panel.lastPointer = true, driver.Point{X: 20, Y: 40}
		panel.hoverViews()
		at, _ := panel.framePosition()
		for _, x := range []driver.Points{at.X - 100, at.X} {
			panel.windowCommand(&driver.WindowCommand{Action: driver.WindowSetFrame, Frame: driver.WindowFrame{X: x, Y: at.Y, Move: true, Animated: true}})
			panel.stepPanelFrame(time.Now().Add(50 * time.Millisecond))
			panel.stepPanelFrame(time.Now().Add(time.Second))
		}
		if panel.lastPointer != (driver.Point{X: 20, Y: 40}) {
			t.Errorf("the pointer ended at %v in the panel, want it back at 20, 40", panel.lastPointer)
		}
	})
	if skip {
		t.Skip("moving a panel needs X11")
	}
	for _, want := range []string{"enter", "leave", "enter"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("hover = %q, want %q", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no hover event, want %q", want)
		}
	}
}
