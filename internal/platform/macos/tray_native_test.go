//go:build darwin && !ios

package macos

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// Real status items must reserve separate space for a title and a drawn
// surface, and their AppKit actions must report current screen geometry.
func TestTrayTitleAndClickBoundsNative(t *testing.T) {
	// AppKit's launch and status-bar tracking own process state.
	if os.Getenv("NSGO_TEST_TRAY_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_TRAY_PROCESS="+t.Name(), "HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if bytes.Contains(out, []byte("--- SKIP: "+t.Name())) {
			t.Skipf("%s", out)
		}
		return
	}
	pixels := image.NewNRGBA(image.Rect(0, 0, 18, 18))
	for y := range 18 {
		for x := range 18 {
			pixels.SetNRGBA(x, y, color.NRGBA{G: 255, A: 255})
		}
	}
	var icon bytes.Buffer
	if err := png.Encode(&icon, pixels); err != nil {
		t.Fatal(err)
	}
	onMain(func() {
		loadAppKit()
		// An accessory app, as tray apps are, which the status bar may place.
		const accessory = 1
		nsApp().Send(sel("setActivationPolicy:"), accessory)
		nsApp().Send(sel("finishLaunching"))
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		var event driver.Event
		var clickedButton objc.ID
		var nativeAtClick apple.CGRect
		owner := &surface{}
		owner.engine = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
			Event: func(_ uint32, e driver.Event) {
				event = e
				if e.Kind == driver.EventTray {
					nativeAtClick = objc.Send[apple.CGRect](clickedButton.Send(selWindow), selFrame)
				}
			},
		})
		defer owner.engine.Close()
		for _, drawn := range []bool{false, true} {
			cfg := driver.TrayConfig{ID: 1390, Icon: icon.Bytes()}
			if drawn {
				cfg.View = 1
			}
			owner.applyTray(cfg)
			tr := trays[cfg.ID]
			defer func() {
				if tr.item != 0 {
					tr.remove()
				}
			}()
			// The menu bar may leave a test binary's status item unplaced, so it has no frame to check. The visibility test skips the same way.
			shownDeadline := time.Now().Add(time.Second)
			for !tr.shown() && time.Now().Before(shownDeadline) {
				until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
				e := nsApp().Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, apple.NSString("kCFRunLoopDefaultMode"), true)
				if e != 0 {
					nsApp().Send(sel("sendEvent:"), e)
				}
			}
			if !tr.shown() {
				t.Skip("the menu bar did not place the status item, as it may not for a test binary")
			}
			button := tr.item.Send(sel("button"))
			clickedButton = button
			var view objc.ID
			if drawn {
				view = objc.ID(apple.Class("NSView")).Send(selAlloc).Send(sel("initWithFrame:"), apple.Rect(0, 0, 32, 22))
				defer view.Send(selRelease)
				tr.show(&surface{native: view})
			}
			var emptyWidth float64
			for _, title := range []string{"", "NSGo 1390", "NSGo 1390 expanded title", ""} {
				cfg.Title = title
				owner.applyTray(cfg)
				button.Send(sel("layoutSubtreeIfNeeded"))
				until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.05)
				objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(sel("runUntilDate:"), until)
				bounds := objc.Send[apple.CGRect](button, selBounds)
				if bounds.Size.Width <= 0 || button.Send(selWindow) == 0 {
					t.Fatal("status item has no native button window")
				}
				if title == "" {
					if emptyWidth != 0 && math.Abs(emptyWidth-bounds.Size.Width) > 1 {
						t.Errorf("drawn=%v clearing title: width %g, want %g", drawn, bounds.Size.Width, emptyWidth)
					}
					emptyWidth = bounds.Size.Width
				} else if bounds.Size.Width <= emptyWidth+20 {
					t.Errorf("drawn=%v title %q did not grow status item: width %g, empty %g", drawn, title, bounds.Size.Width, emptyWidth)
				}
				if got := apple.GoString(button.Send(sel("title"))); got != title {
					t.Errorf("title %q, want %q", got, title)
				}
				if drawn {
					frame := objc.Send[apple.CGRect](view, selFrame)
					text := objc.Send[apple.CGRect](button.Send(sel("cell")), sel("titleRectForBounds:"), bounds)
					if frame.Size.Width != 32 || frame.Origin.X < 0 || frame.Origin.X+32 > bounds.Size.Width ||
						title != "" && frame.Origin.X+32 > text.Origin.X {
						t.Errorf("drawn icon overlaps title or button: icon %+v, title %+v, button %+v", frame, text, bounds)
					}
				}
				deadline := time.Now().Add(2 * time.Second)
				for objc.Send[apple.CGRect](button.Send(selWindow), selFrame).Size.Height <= 0 && time.Now().Before(deadline) {
					until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
					e := nsApp().Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, apple.NSString("kCFRunLoopDefaultMode"), true)
					if e != 0 {
						nsApp().Send(sel("sendEvent:"), e)
					}
				}
				if objc.Send[apple.CGRect](button.Send(selWindow), selFrame).Size.Height <= 0 {
					t.Fatal("status-item window did not receive its screen frame")
				}
				event = driver.Event{}
				button.Send(sel("performClick:"), objc.ID(0))
				native := nativeAtClick
				main := screenFrames("frame")[0]
				want := driver.Bounds{Origin: driver.Point{X: driver.Points(native.Origin.X - main.Origin.X),
					Y: driver.Points(main.Origin.Y + main.Size.Height - native.Origin.Y - native.Size.Height)},
					Size: driver.Size{Width: driver.Points(native.Size.Width), Height: driver.Points(native.Size.Height)}}
				if got, ok := event.Data.(driver.Bounds); !ok || got != want || event.Kind != driver.EventTray || event.Count != cfg.ID || event.Index != 0 {
					t.Errorf("drawn=%v title %q action %+v, want bounds %+v", drawn, title, event, want)
				}
			}
			tr.remove()
		}
	})
}

// A status item reports whether the menu bar shows it, as its button window's occlusion says: hidden while the menu bar leaves it below the screen, as it may for a test binary, or once the item is hidden, and visible again as it shows. From macOS 27 only the item's own visible property counts, wherever the menu bar puts it. Earlier versions skip when the menu bar never places the item, as the observer then has nothing to report.
func TestTrayVisibleFollowsOcclusionNative(t *testing.T) {
	// AppKit's launch and status-bar tracking own process state.
	if os.Getenv("NSGO_TEST_TRAY_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_TRAY_PROCESS="+t.Name(), "HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if bytes.Contains(out, []byte("--- SKIP: "+t.Name())) {
			t.Skipf("%s", out)
		}
		t.Logf("%s", out)
		return
	}
	onMain(func() {
		loadAppKit()
		// An accessory app, as tray apps are, which the status bar may place.
		const accessory = 1
		nsApp().Send(sel("setActivationPolicy:"), accessory)
		nsApp().Send(sel("finishLaunching"))
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		var reports []bool
		owner := &surface{}
		owner.engine = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
			Event: func(_ uint32, e driver.Event) {
				if e.Kind == driver.EventTrayVisible && e.Count == 2863 {
					reports = append(reports, e.Finished)
				}
			},
		})
		defer owner.engine.Close()
		owner.applyTray(driver.TrayConfig{ID: 2863, Title: "NSGo 2863"})
		tr := trays[2863]
		defer func() {
			if tr.item != 0 {
				tr.remove()
			}
		}()
		// pump runs the app's events until done holds or a second passes.
		pump := func(done func() bool) bool {
			deadline := time.Now().Add(time.Second)
			for !done() && time.Now().Before(deadline) {
				until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
				e := nsApp().Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, apple.NSString("kCFRunLoopDefaultMode"), true)
				if e != 0 {
					nsApp().Send(sel("sendEvent:"), e)
				}
			}
			return done()
		}
		// reported is the state the engine last heard, true until it hears otherwise.
		reported := func() bool { return len(reports) == 0 || reports[len(reports)-1] }
		follows := func() bool { return reported() == tr.shown() }
		pump(tr.shown)
		if !pump(follows) {
			t.Fatalf("new status item: shown %v, reported %v", tr.shown(), reports)
		}
		// Only a placed item reports through the occlusion observer: an unplaced one is hidden from its first report on, which would hold every step below without it.
		if !tr.shown() {
			t.Skipf("the menu bar did not place the status item, so the occlusion observer was not exercised; reported %v", reports)
		}
		tr.item.Send(sel("setVisible:"), false)
		if !pump(func() bool { return !reported() }) || tr.shown() {
			t.Fatalf("hidden status item: shown %v, reported %v", tr.shown(), reports)
		}
		hidden := len(reports)
		tr.item.Send(sel("setVisible:"), true)
		// The menu bar may place the item again only for a moment, so what counts is that the observer reported it shown at all.
		shownAgain := func() bool { return slices.Contains(reports[hidden:], true) }
		if !pump(func() bool { return shownAgain() || tr.shown() }) {
			t.Skipf("the menu bar did not place the status item again, so showing it again was not checked; reported %v", reports)
		}
		if !pump(shownAgain) {
			t.Fatalf("status item shown again: shown %v, reported %v", tr.shown(), reports)
		}
		tr.remove()
		n := len(reports)
		pump(func() bool { return len(reports) > n })
		if len(reports) != n {
			t.Fatalf("a removed status item reported %v", reports[n:])
		}
	})
}

// TestTrayViewAppearanceFollowsStatusBarNative verifies that a tray icon's
// surface reports its NSStatusBarButton's effectiveAppearance (matching the
// menu bar) even when NSApp's appearance is forced to the opposite mode.
func TestTrayViewAppearanceFollowsStatusBarNative(t *testing.T) {
	if os.Getenv("NSGO_TEST_TRAY_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_TRAY_PROCESS="+t.Name(), "HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if bytes.Contains(out, []byte("--- SKIP: "+t.Name())) {
			t.Skipf("%s", out)
		}
		return
	}
	onMain(func() {
		loadAppKit()
		const accessory = 1
		nsApp().Send(sel("setActivationPolicy:"), accessory)
		nsApp().Send(sel("finishLaunching"))
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		owner := &surface{}
		owner.applyTray(driver.TrayConfig{ID: 4419, View: 1})
		tr := trays[4419]
		defer func() {
			if tr.item != 0 {
				tr.remove()
			}
		}()
		button := tr.item.Send(sel("button"))
		wantDark := strings.Contains(apple.GoString(button.Send(sel("effectiveAppearance")).Send(sel("name"))), "Dark")

		view := newSurface(Options{Width: 22, Height: 22}, true)
		view.id, view.kind, view.tray = 1, driver.SurfaceTrayIcon, 4419
		// Before tr.show attaches view.native to button, buildEnvironment must already read button.effectiveAppearance.
		if got := view.environment().Dark; got != wantDark {
			t.Fatalf("before show: tray env.Dark = %v, want %v", got, wantDark)
		}
		tr.show(view)
		if got := view.environment().Dark; got != wantDark {
			t.Fatalf("after show: tray env.Dark = %v, want %v", got, wantDark)
		}
		// Forcing NSApp's appearance (and applyAppearance on the tray surface) must not override the menu bar's appearance.
		forced := driver.AppearanceDark
		if wantDark {
			forced = driver.AppearanceLight
		}
		setAppearance(forced)
		defer setAppearance(driver.AppearanceSystem)
		view.appearance = forced
		view.applyAppearance()
		if got := view.environment().Dark; got != wantDark {
			t.Fatalf("after forcing app appearance %v: tray env.Dark = %v, want %v", forced, got, wantDark)
		}
	})
}

// TestTrayViewKeepsItsLookForSnapshotsNative gives a status item's button another appearance and takes it back at once, as AppKit does to take a picture of it: the surface it draws must not follow, whose redrawing asks for the next picture. It follows an appearance that stays.
func TestTrayViewKeepsItsLookForSnapshotsNative(t *testing.T) {
	if os.Getenv("NSGO_TEST_TRAY_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_TRAY_PROCESS="+t.Name(), "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	onMain(func() {
		loadAppKit()
		const accessory = 1
		nsApp().Send(sel("setActivationPolicy:"), accessory)
		nsApp().Send(sel("finishLaunching"))
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		observeApp()
		owner := &surface{}
		owner.applyTray(driver.TrayConfig{ID: 7454, View: 1})
		tr := trays[7454]
		defer tr.remove()
		view := newSurface(Options{Width: 22, Height: 22}, true)
		view.id, view.kind, view.tray = 1, driver.SurfaceTrayIcon, 7454
		view.engine = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
		defer view.engine.Close()
		tr.show(view)

		button := tr.item.Send(sel("button"))
		turn := func() {
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.05)
			objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(sel("runUntilDate:"), until)
		}
		// The menu bar gives a new item the look its background calls for a moment after the item shows.
		for still, last := 0, view.env.Dark; still < 10; still++ {
			if turn(); view.env.Dark != last {
				still, last = 0, view.env.Dark
			}
		}
		own, dark := button.Send(sel("appearance")), view.env.Dark
		name := "NSAppearanceNameDarkAqua"
		if dark {
			name = "NSAppearanceNameAqua"
		}
		other := objc.ID(apple.Class("NSAppearance")).Send(sel("appearanceNamed:"), apple.NSString(name))
		button.Send(sel("setAppearance:"), other)
		if view.env.Dark != dark {
			t.Error("the surface followed the appearance of a snapshot")
		}
		button.Send(sel("setAppearance:"), own)
		if turn(); view.env.Dark != dark {
			t.Error("the surface kept the appearance of a snapshot")
		}
		button.Send(sel("setAppearance:"), other)
		if turn(); view.env.Dark == dark {
			t.Error("the surface did not follow an appearance that stayed")
		}
	})
}
