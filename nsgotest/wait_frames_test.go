package nsgotest_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestWaitForWorkBesideEndlessFrames waits for another goroutine's result while the app asks for a frame in every frame, as a scene does. Those frames use up the wait's app time long before the result comes, and what the result starts then has to end all the same.
func TestWaitForWorkBesideEndlessFrames(t *testing.T) {
	work := make(chan struct{})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		shown := core.NewSignal(cx, true)
		var draw func(time.Time)
		draw = func(time.Time) { cx.RequestAnimationFrame(draw) }
		cx.RequestAnimationFrame(draw)
		go func() {
			<-work
			time.Sleep(500 * time.Millisecond)
			cx.Post(func() { cx.AfterFunc(300*time.Millisecond, func() { shown.Set(false) }) })
		}()
		return core.Show{When: shown.Get, Then: func(*core.Scope) core.Node {
			return core.View{TestID: "dialog", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
		}}
	})
	app.WaitFor("id:dialog", time.Second)
	close(work)
	app.WaitForGone("id:dialog", 2*time.Second)
}

// TestWaitUntilPacesAppFrameLoop checks that an endless RequestAnimationFrame
// loop does not exhaust the virtual time budget immediately while waiting for
// work on another goroutine.
func TestWaitUntilPacesAppFrameLoop(t *testing.T) {
	var frames int
	var done *core.Signal[bool]
	ready := make(chan struct{})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		done = core.NewSignal(cx, false)
		var draw func(time.Time)
		draw = func(time.Time) {
			frames++
			cx.RequestAnimationFrame(draw)
		}
		cx.RequestAnimationFrame(draw)
		go func() {
			<-ready
			time.Sleep(60 * time.Millisecond)
			cx.Post(func() { done.Set(true) })
		}()
		return core.View{Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
	})
	frames = 0
	close(ready)
	app.WaitUntil(5*time.Second, done.Get)
	// At ~60fps, 60ms of real time runs only a handful of frames, whereas an
	// unpaced virtual loop exhausts the entire 5s (~300 frame) budget at once.
	if frames >= 100 {
		t.Fatalf("app frame loop ran %d frames during a 60ms wait; expected real-time pacing", frames)
	}
}
