//go:build darwin && !ios

package macos

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestSchedulePopupRunsOnceAndAllowsNestedOnMain(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		var runs atomic.Int32
		var exitNested atomic.Bool
		entered := make(chan struct{})
		exited := make(chan struct{})

		schedulePopup(func() {
			runs.Add(1)
			close(entered)
			loop := objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop"))
			deadline := time.Now().Add(3 * time.Second)
			for !exitNested.Load() && time.Now().Before(deadline) {
				until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
				loop.Send(sel("runMode:beforeDate:"), apple.NSString("kCFRunLoopDefaultMode"), until)
			}
			close(exited)
		})

		done := make(chan error, 1)
		go func() {
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				done <- context.DeadlineExceeded
				return
			}
			asyncDone := make(chan struct{})
			apple.OnMain(func() { close(asyncDone) })
			select {
			case <-asyncDone:
			case <-time.After(2 * time.Second):
				exitNested.Store(true)
				done <- context.DeadlineExceeded
				return
			}
			var ranOnMain bool
			apple.OnMainSync(func() { ranOnMain = apple.IsMainThread() })
			exitNested.Store(true)
			if !ranOnMain {
				done <- os.ErrInvalid
				return
			}
			done <- nil
		}()

		if !panelTestPump(func() bool {
			select {
			case <-exited:
				return true
			default:
				return false
			}
		}, 4*time.Second) {
			t.Fatal("scheduled popup did not run and exit")
		}
		if err := <-done; err != nil {
			t.Fatalf("OnMain / OnMainSync stalled while scheduled popup ran: %v", err)
		}
		// Pump briefly to ensure the block is not fired a second time.
		panelTestPump(func() bool { return false }, 30*time.Millisecond)
		if got := runs.Load(); got != 1 {
			t.Fatalf("schedulePopup ran %d times, want 1", got)
		}
	})
}

// A menu or a standalone alert runs a nested loop from the block that shows it. OnMain work queued after that block but before the run loop reached it must still run inside the nested loop: CFRunLoop detaches its pending blocks while it calls one out, so a block queued behind the one that nests would wait until the menu or alert closed, and so would every later OnMain call.
func TestNestedLoopsRunOnMainWorkQueuedBeforeThem(t *testing.T) {
	schedulers := map[string]func(func()){"popup": schedulePopup, "alert": queueStandaloneAlert}
	for name, schedule := range schedulers {
		t.Run(name, func(t *testing.T) {
			onMain(func() {
				loadAppKit()
				pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
				defer pool.Send(sel("drain"))

				var queued, later atomic.Bool
				var nestedSawQueued, nestedSawLater bool
				schedule(func() {
					go apple.OnMain(func() { later.Store(true) })
					nestedSawQueued = panelTestPump(queued.Load, 2*time.Second)
					nestedSawLater = panelTestPump(later.Load, 2*time.Second)
				})
				apple.OnMain(func() { queued.Store(true) })
				panelTestPump(func() bool { return queued.Load() && later.Load() }, 5*time.Second)
				if !nestedSawQueued || !nestedSawLater {
					t.Fatalf("inside the nested loop: queued OnMain ran %v, later OnMain ran %v", nestedSawQueued, nestedSawLater)
				}
			})
		})
	}
}

func TestPopupMenuQueuesWhileTrackingAndCancelsCleanly(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		events := make(chan driver.Event, 8)
		s := &surface{}
		s.engine = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
			Event: func(_ uint32, e driver.Event) { events <- e },
		})
		defer s.engine.Close()
		defer func() { delete(menuTargets, s.menuTarget) }()

		// Simulate an active tracking menu so a queued popup defers into nextPopups.
		s.tracking = true
		s.popupMenu([]driver.MenuEntry{{Label: "Item", ID: 1}}, driver.Point{X: 10, Y: 10}, driver.Bounds{}, 42)
		if !panelTestPump(func() bool { return len(s.nextPopups) == 1 }, 2*time.Second) {
			t.Fatal("popup queued during tracking did not defer into nextPopups")
		}
		// Cancel before tracking ends so the deferred popup closes without opening.
		s.closePopup()
		s.tracking = false
		s.drainNextPopups()

		var got driver.Event
		var gotEvent bool
		if !panelTestPump(func() bool {
			if gotEvent {
				return true
			}
			select {
			case got = <-events:
				gotEvent = true
				return true
			default:
				return false
			}
		}, 2*time.Second) {
			t.Fatal("cancelled deferred popup did not report EventMenuClosed")
		}
		if got.Kind != driver.EventMenuClosed || got.Count != 42 {
			t.Fatalf("got event %+v, want EventMenuClosed id 42", got)
		}
		if s.popup != 0 || s.tracking {
			t.Fatalf("surface left popup=%v tracking=%v after cancel", s.popup, s.tracking)
		}
	})
}

func TestPopupMenuTrackingAllowsOnMainAndCloseNative(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a native context menu")
	}
	if os.Getenv("NSGO_TEST_POPUP_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_POPUP_PROCESS="+t.Name(), "HOME="+t.TempDir())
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
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		nsApp().Send(sel("setActivationPolicy:"), policyRegular)
		nsApp().Send(sel("finishLaunching"))

		frames := screenFrames("visibleFrame")
		if len(frames) == 0 {
			t.Skip("no screens available for native popup")
		}
		frame := frames[0]
		w := objc.ID(unconstrainedTestWindow()).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(frame.Origin.X+80, frame.Origin.Y+80, 320, 200), uint(styleTitled|styleClosable), uint(2), false)
		w.Send(sel("setReleasedWhenClosed:"), false)

		events := make(chan driver.Event, 16)
		s := newSurface(Options{Width: 320, Height: 200}, false)
		s.window = w
		root := s.create(driver.KindView, 1)
		s.views = []*view{nil, root}
		s.root = 1
		w.Send(sel("setContentView:"), s.native)
		w.Send(sel("orderFrontRegardless"))
		s.engine = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
			Event: func(_ uint32, e driver.Event) { events <- e },
		})
		defer func() {
			s.close()
			w.Send(sel("close"))
			w.Send(selRelease)
		}()

		const popupID = 77
		s.popupMenu([]driver.MenuEntry{{Label: "Copy", ID: 1}, {Label: "Paste", ID: 2}}, driver.Point{X: 40, Y: 40}, driver.Bounds{}, popupID)

		var onMainWhileTracking atomic.Bool
		var syncWhileTracking atomic.Bool
		var mountWhileTracking atomic.Bool
		var closedByProgram atomic.Bool
		probeErr := make(chan string, 1)

		// Poll from a background goroutine once the menu enters its tracking loop.
		go func() {
			deadline := time.Now().Add(5 * time.Second)
			tracking := false
			for !tracking && time.Now().Before(deadline) {
				apple.OnMainSync(func() {
					tracking = s.tracking && s.popup != 0
				})
				if !tracking {
					time.Sleep(10 * time.Millisecond)
				}
			}
			if !tracking {
				probeErr <- "context menu never entered tracking loop"
				return
			}

			// 1. Verify apple.OnMain executes while the menu is actively tracking.
			asyncDone := make(chan struct{})
			apple.OnMain(func() {
				if s.tracking {
					onMainWhileTracking.Store(true)
				}
				close(asyncDone)
			})
			select {
			case <-asyncDone:
			case <-time.After(2 * time.Second):
				probeErr <- "apple.OnMain stalled while context menu was tracking"
				return
			}

			// 2. Verify apple.OnMainSync executes while the menu is actively tracking.
			apple.OnMainSync(func() {
				if s.tracking && apple.IsMainThread() {
					syncWhileTracking.Store(true)
				}
			})

			// 3. Verify an engine mount update (window title via Mount) applies while tracking.
			batch := driver.MountBatch{
				Root:  1,
				Items: []driver.MountItem{{Kind: driver.ItemTitle, Value: "Updated While Tracking"}},
			}
			s.Mount(&batch)
			mountDeadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(mountDeadline) {
				var title string
				var stillTracking bool
				apple.OnMainSync(func() {
					title = apple.GoString(w.Send(sel("title")))
					stillTracking = s.tracking
				})
				if title == "Updated While Tracking" {
					mountWhileTracking.Store(stillTracking)
					break
				}
				time.Sleep(10 * time.Millisecond)
			}

			// 4. Programmatically dismiss the tracking menu via closePopup on OnMain.
			apple.OnMain(func() {
				if s.tracking {
					closedByProgram.Store(true)
				}
				s.closePopup()
			})
			probeErr <- ""
		}()

		var closed driver.Event
		var gotClosed bool
		if !panelTestPump(func() bool {
			if gotClosed {
				return true
			}
			select {
			case closed = <-events:
				if closed.Kind == driver.EventMenuClosed {
					gotClosed = true
					return true
				}
				return false
			default:
				return false
			}
		}, 10*time.Second) {
			t.Fatal("context menu did not close; tracking loop may have stalled OnMain / OnMainSync")
		}
		if msg := <-probeErr; msg != "" {
			t.Fatal(msg)
		}
		if !onMainWhileTracking.Load() {
			t.Error("apple.OnMain did not run while context menu was tracking")
		}
		if !syncWhileTracking.Load() {
			t.Error("apple.OnMainSync did not run while context menu was tracking")
		}
		if !mountWhileTracking.Load() {
			t.Error("engine mount update did not apply while context menu was tracking")
		}
		if !closedByProgram.Load() {
			t.Error("closePopup did not run while context menu was tracking")
		}
		if closed.Count != popupID {
			t.Fatalf("closed event count = %d, want %d", closed.Count, popupID)
		}
	})
}
