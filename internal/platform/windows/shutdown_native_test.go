//go:build windows

package windows

import (
	"context"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestPrimaryQuitTearsDownSecondaryWindowsPanelTrayAndMainGfx opens a primary
// window, a secondary window, a floating panel, and a tray icon with a drawn
// view, calls Quit(), and verifies that every secondary window ran wmDestroy,
// windows has 0 entries after Run() returns, mainGfx/swapchains/tray icons are
// released, and a subsequent Run() reinitializes cleanly in the same process.
func TestPrimaryQuitTearsDownSecondaryWindowsPanelTrayAndMainGfx(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	if _, err := devices(); err != nil {
		t.Skip(err)
	}

	const title = "nsgo-shutdown-3840"
	red := nativeTrayPNG(t, color.NRGBA{R: 255, A: 255})
	var quitRan atomic.Int32
	scopeCh := make(chan *core.Scope, 1)

	app := func(cx *core.Scope) core.Node {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.OnQuit(func(context.Context) { quitRan.Add(1) })
		cx.OpenWindow(core.WindowOptions{Title: title + "-secondary", Width: 180, Height: 120}, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Width: driver.Pt(180), Height: driver.Pt(120), Background: driver.RGB(0x224466)}}
		})
		cx.OpenPanel(core.PanelOptions{Width: 140, Height: 90, NoActivate: true}, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Width: driver.Pt(140), Height: driver.Pt(90), Background: driver.RGB(0x664422)}}
		}).Show()
		cx.NewTray(core.TrayOptions{
			Icon:    red,
			Tooltip: "NSGo 3840",
			View: func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Background: core.RGB(0x00aa55)}}
			},
		})
		select {
		case scopeCh <- cx:
		default:
		}
		return core.View{Style: core.Style{Width: driver.Pt(220), Height: driver.Pt(140), Background: driver.RGB(0xeeeeee)}}
	}

	rt := startRunThread(t, app, Options{Title: title, Width: 220, Height: 140, PlatformMain: true}) // the root window is the main window, and the app opens others

	primaryHWND := rootWindow(t, waitForWindow(t, title, rt.done))
	var cx *core.Scope
	select {
	case cx = <-scopeCh:
	case <-rt.done:
		t.Fatal("the app exited before starting")
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not start")
	}
	rt.setCloser(func() { cx.Post(cx.Quit) }) // closing the main window leaves the app running

	var primary, secondary, panel, traySurf *window
	var secHWND, panelHWND, trayHWND uintptr
	var startGen uint64
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var ready bool
		onMain(t, primaryHWND, func(w *window) {
			primary = w
			secondary, panel, traySurf = nil, nil, nil
			for _, other := range windows {
				if other.hostWindow != w {
					continue
				}
				switch other.kind {
				case driver.SurfaceWindow:
					secondary = other
				case driver.SurfacePanel:
					panel = other
				case driver.SurfaceTrayIcon:
					traySurf = other
				}
			}
			if secondary != nil && panel != nil && traySurf != nil &&
				primary.swap != nil && secondary.swap != nil && panel.swap != nil &&
				len(primary.trays) > 0 && mainGfx != nil {
				secHWND, panelHWND, trayHWND = secondary.hwnd, panel.hwnd, traySurf.hwnd
				startGen = gfxGeneration
				ready = true
			}
		})
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("surfaces/resources did not initialize before timeout (primary=%v secondary=%v panel=%v tray=%v)",
				primary != nil, secondary != nil, panel != nil, traySurf != nil)
		}
	}

	cx.Post(cx.Quit)

	select {
	case <-rt.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Quit()")
	}

	if got := quitRan.Load(); got != 1 {
		t.Errorf("OnQuit ran %d times, want 1", got)
	}
	if got := len(windows); got != 0 {
		t.Errorf("windows map still has %d entries after Run() returned, want 0", got)
	}
	if mainGfx != nil {
		t.Error("mainGfx remained non-nil after Run() returned")
	}
	if gfxGeneration <= startGen {
		t.Errorf("gfxGeneration = %d, want > %d after mainGfx release", gfxGeneration, startGen)
	}

	for name, tc := range map[string]struct {
		w    *window
		hwnd uintptr
	}{
		"primary":     {primary, primaryHWND},
		"secondary":   {secondary, secHWND},
		"panel":       {panel, panelHWND},
		"traySurface": {traySurf, trayHWND},
	} {
		if !tc.w.destroyed {
			t.Errorf("%s did not execute wmDestroy", name)
		}
		if tc.w.hwnd != 0 {
			t.Errorf("%s hwnd = %#x, want 0", name, tc.w.hwnd)
		}
		if tc.w.swap != nil {
			t.Errorf("%s swap chain was not released", name)
		}
		if tc.w.composition != nil {
			t.Errorf("%s composition was not released", name)
		}
		if len(tc.w.trays) != 0 {
			t.Errorf("%s trays remaining = %d, want 0", name, len(tc.w.trays))
		}
		for _, v := range tc.w.views {
			if v != nil {
				t.Errorf("%s still holds undestroyed view %d", name, v.id)
			}
		}
		if ok, _, _ := isWindowProc.Call(tc.hwnd); ok != 0 {
			t.Errorf("%s HWND %#x is still a live Win32 window", name, tc.hwnd)
		}
	}

	// Verify a second Run() in the same process cleanly reinitializes mainGfx
	// and tears down again without leaks.
	const title2 = title + "-reinit"
	scope2Ch := make(chan *core.Scope, 1)
	rt2 := startRunThread(t, func(cx *core.Scope) core.Node {
		select {
		case scope2Ch <- cx:
		default:
		}
		return core.View{Style: core.Style{Width: driver.Pt(160), Height: driver.Pt(100), Background: driver.RGB(0x112233)}}
	}, Options{Title: title2, Width: 160, Height: 100})
	hwnd2 := waitForWindow(t, title2, rt2.done)
	if hwnd2 == 0 {
		return
	}
	rt2.setHWND(hwnd2)
	var cx2 *core.Scope
	select {
	case cx2 = <-scope2Ch:
	case <-rt2.done:
		t.Fatal("second Run() exited before starting")
	case <-time.After(5 * time.Second):
		t.Fatal("second Run() did not start")
	}
	rt2.setCloser(func() { cx2.Post(cx2.Quit) })
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var painted bool
		onMain(t, hwnd2, func(w *window) {
			painted = mainGfx != nil && w.swap != nil
		})
		if painted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second Run() did not reinitialize mainGfx and swap chain")
		}
	}
	cx2.Post(cx2.Quit)
	select {
	case <-rt2.done:
	case <-time.After(5 * time.Second):
		t.Fatal("second Run() did not return after Quit()")
	}
	if len(windows) != 0 || mainGfx != nil {
		t.Fatalf("after second Run(): len(windows)=%d mainGfx=%v, want 0 and nil", len(windows), mainGfx)
	}
}
