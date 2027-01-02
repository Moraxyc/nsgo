//go:build ios && nsgotest

package watchos_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/watchos"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestNativeHoldBackgroundTimeEndToEnd verifies core.Scope.HoldBackgroundTime
// through the watchOS host: taking a hold when the app leaves the screen keeps
// an NSProcessInfo expiring activity active while work finishes, and releasing
// it or disposing its scope ends the activity cleanly.
func TestNativeHoldBackgroundTimeEndToEnd(t *testing.T) {
	t.Cleanup(func() {
		watchos.SetLifecycleForTest(0)
	})

	var (
		workDone atomic.Bool
		expired  atomic.Int32
		holdSet  atomic.Bool
		doneCh   = make(chan struct{})
	)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		running := core.NewSignal(cx, false)
		showHolder := core.NewSignal(cx, false)
		cx.Effect(func() {
			if cx.Env().Lifecycle() == core.LifecycleBackground && !running.GetUntracked() && !workDone.Load() {
				running.Set(true)
				go func() {
					<-doneCh
					cx.Post(func() {
						workDone.Store(true)
						running.Set(false)
					})
				}()
			}
		})
		cx.Effect(func() {
			if running.Get() && cx.Env().Lifecycle() == core.LifecycleBackground {
				holdSet.Store(true)
				cx.HoldBackgroundTime("watch background work", func() {
					expired.Add(1)
				})
			}
		})
		return core.View{
			TestID: "bg-root",
			Style:  core.Style{Width: core.Pt(40), Height: core.Pt(40)},
			OnPress: func(core.PressEvent) {
				showHolder.Set(!showHolder.GetUntracked())
			},
			Children: []core.Node{
				core.Show{
					When: showHolder.Get,
					Then: func(cx *core.Scope) core.Node {
						cx.HoldBackgroundTime("watch scoped hold", nil)
						return core.View{TestID: "bg-holder", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}}
					},
				},
			},
		}
	})
	app.WaitFor("id:bg-root", 5*time.Second)

	// Transition to background: hideForBackground holds an activity until the
	// app's LifecycleBackground commit mounts HoldBackgroundTime.
	watchos.SetLifecycleForTest(2)
	app.WaitUntil(5*time.Second, func() bool {
		return holdSet.Load() && watchos.ActiveBackgroundTimeHoldsForTest() == 1
	})

	// Finish the work off-screen; releasing the hold must end the activity.
	close(doneCh)
	app.WaitUntil(5*time.Second, func() bool {
		return workDone.Load() && watchos.ActiveBackgroundTimeHoldsForTest() == 0 && watchos.TotalBackgroundTimeActivitiesForTest() == 0
	})
	if got := expired.Load(); got != 0 {
		t.Fatalf("expired ran %d times for a released hold, want 0", got)
	}

	// Return to active and verify scope disposal ends a scoped hold.
	watchos.SetLifecycleForTest(0)
	app.Press("id:bg-root")
	app.WaitFor("id:bg-holder", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool {
		return watchos.ActiveBackgroundTimeHoldsForTest() == 1
	})
	app.Press("id:bg-root")
	app.WaitUntil(5*time.Second, func() bool {
		return watchos.ActiveBackgroundTimeHoldsForTest() == 0 && watchos.TotalBackgroundTimeActivitiesForTest() == 0
	})
}

// TestNativeHoldBackgroundTimeExpiry verifies that system expiry of a watchOS
// background time hold delivers EventBackgroundTimeExpired once and ends the
// underlying expiring activity after its grace period.
func TestNativeHoldBackgroundTimeExpiry(t *testing.T) {
	var expireSeen atomic.Int32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.HoldBackgroundTime("watch expiry check", func() {
			expireSeen.Add(1)
		})
		return core.View{TestID: "bg-expire", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
	})
	app.WaitFor("id:bg-expire", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool {
		return watchos.ActiveBackgroundTimeHoldsForTest() == 1
	})

	watchos.ExpireAllBackgroundTimeForTest()
	app.WaitUntil(5*time.Second, func() bool {
		return expireSeen.Load() == 1 && watchos.ActiveBackgroundTimeHoldsForTest() == 0 && watchos.TotalBackgroundTimeActivitiesForTest() == 0
	})
	if got := expireSeen.Load(); got != 1 {
		t.Fatalf("expired callback ran %d times, want 1", got)
	}
}
