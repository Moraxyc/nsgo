package press_test

import (
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/dragdrop"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A real pointer drag negotiates the responder, transfers the Go value and
// cancels the original click; the same source still clicks before and after it.
func TestApplicationDragTransfersValueAndPreservesClicks(t *testing.T) {
	var presses, drops int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		dropped := core.NewSignal(cx, false)
		return dragdrop.Area{Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 40}, Children: []core.Node{
			dragdrop.Source{View: core.View{TestID: "source", Label: "Film", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80), Background: core.RGB(0x999999)}, OnPress: func(core.PressEvent) { presses++ }, Children: []core.Node{core.Text{Content: "Poster"}}}, Data: func() any { return []int{2, 5} }, Preview: func(any) core.Node { return core.Text{Content: "Two films", TestID: "preview"} }},
			dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{Width: core.Pt(100), Height: core.Pt(100), Background: core.RGB(0xdddddd)}, Children: []core.Node{core.Text{ContentFunc: func() string {
				if dropped.Get() {
					return "Received"
				}
				return "Playlist"
			}}}}, Accept: func(data any) bool { ids, ok := data.([]int); return ok && len(ids) == 2 }, OnDrop: func(e dragdrop.Event) {
				ids := e.Data.([]int)
				if ids[0] != 2 || ids[1] != 5 {
					t.Error("drag changed the selected values")
				}
				drops++
				dropped.Set(true)
			}},
		}}}}
	}, nsgotest.Size(360, 240))
	app.Press("source")
	before := app.Find("source").ID
	app.DragTo("source", "target")
	app.WaitFor("text:Received", time.Second)
	app.Press("source")
	if presses != 2 || drops != 1 || app.Find("source").ID != before || app.Exists("preview") {
		t.Fatalf("presses=%d drops=%d source retained=%t", presses, drops, app.Find("source").ID == before)
	}
}

// TestApplicationDragHitsMovingAnimatedTarget verifies that both core.HitTest
// and base/dragdrop sample native presentation geometry between commits on
// real backends as well as headless runs.
func TestApplicationDragHitsMovingAnimatedTarget(t *testing.T) {
	var tx *core.AnimatedValue
	var targetRef core.Ref
	var cxRoot *core.Scope
	var drops atomic.Int32
	var lastLocalX, lastLocalY atomic.Int64
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cxRoot = cx
		tx = core.NewAnimatedValue(cx, 0)
		return dragdrop.Area{Children: []core.Node{
			core.View{TestID: "root", Style: core.Style{Width: core.Pt(380), Height: core.Pt(220)}, Children: []core.Node{
				dragdrop.Source{View: core.View{TestID: "source", Label: "Tile", Style: core.Style{
					Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(10), Width: core.Pt(60), Height: core.Pt(60),
					Background: core.RGB(0x999999),
				}}, Data: func() any { return "tile" }},
				dragdrop.Target{View: core.View{Ref: &targetRef, TestID: "target", Style: core.Style{
					Position: core.Absolute, Left: core.Pt(10), Top: core.Pt(100), Width: core.Pt(90), Height: core.Pt(70),
					Background: core.RGB(0xdddddd),
					Animated:   &core.AnimatedStyle{TranslateX: tx},
				}}, OnDrop: func(e dragdrop.Event) {
					lastLocalX.Store(int64(math.Round(float64(e.Position.X))))
					lastLocalY.Store(int64(math.Round(float64(e.Position.Y))))
					drops.Add(1)
				}},
			}},
		}}
	}, nsgotest.Size(380, 220))

	// 1. Offset target via native AnimatedValue (no layout commit) and confirm
	// drops miss the stale committed rect and hit the presented rect.
	app.Post(func() { tx.Set(180) })
	app.Settle()

	sourceCenter := core.Point{X: 40, Y: 40}
	staleTargetCenter := core.Point{X: 55, Y: 135}
	presentedTargetCenter := core.Point{X: 235, Y: 135}

	app.DragAt("root", sourceCenter, core.Point{X: staleTargetCenter.X - sourceCenter.X, Y: staleTargetCenter.Y - sourceCenter.Y})
	if drops.Load() != 0 {
		t.Fatalf("drag to stale committed target position delivered %d drops, want 0", drops.Load())
	}

	// Wait until presentation geometry reflects the native AnimatedValue offset.
	app.WaitUntil(2*time.Second, func() bool {
		var ok bool
		app.Post(func() { _, ok = targetRef.HitTest(presentedTargetCenter) })
		app.Settle()
		return ok
	})

	app.DragAt("root", sourceCenter, core.Point{X: presentedTargetCenter.X - sourceCenter.X, Y: presentedTargetCenter.Y - sourceCenter.Y})
	if drops.Load() != 1 {
		t.Fatalf("drag to presented target position delivered %d drops, want 1", drops.Load())
	}
	if lx, ly := lastLocalX.Load(), lastLocalY.Load(); math.Abs(float64(lx-45)) > 6 || math.Abs(float64(ly-35)) > 6 {
		t.Fatalf("presented drop local position = (%d,%d), want ~(45,35)", lx, ly)
	}

	// 2. Drive a continuous slow animation (40 pt/s) so the target is moving
	// between commits, then drop onto its live mid-animation position.
	var run *core.AnimationRun
	app.Post(func() {
		tx.Set(0)
		fwd := core.Timing(tx, 200, core.TimingConfig{Duration: 5 * time.Second, Easing: core.BezierEasing(core.Linear)})
		fwd.KeepTime = true
		back := core.Timing(tx, 0, core.TimingConfig{Duration: 5 * time.Second, Easing: core.BezierEasing(core.Linear)})
		back.KeepTime = true
		anim := core.Loop(core.Sequence(fwd, back), 0)
		anim.KeepTime = true
		run = cxRoot.StartAnimation(anim, nil)
	})
	app.Settle()
	defer func() {
		app.Post(func() {
			if run != nil {
				run.Stop()
			}
		})
		app.Settle()
	}()

	// Wait until the moving target has clearly left its starting rect (left edge >= 70)
	// and compute its presented center from the hit-test local offset.
	var centerX core.Points
	app.WaitUntil(4*time.Second, func() bool {
		var hit bool
		app.Advance(100 * time.Millisecond)
		app.Post(func() {
			for x := core.Points(70); x <= 260; x += 20 {
				if local, ok := targetRef.HitTest(core.Point{X: x, Y: 135}); ok {
					left := x - local.X
					if left >= 70 {
						centerX = left + 45
						hit = true
						break
					}
				}
			}
		})
		app.Settle()
		return hit
	})

	// Drop onto the moving target's presented center (+10pt lead for drag duration).
	dropTarget := core.Point{X: centerX + 10, Y: 135}
	app.DragAt("root", sourceCenter, core.Point{X: dropTarget.X - sourceCenter.X, Y: dropTarget.Y - sourceCenter.Y})
	if drops.Load() != 2 {
		t.Fatalf("mid-animation drag to %v delivered %d total drops, want 2", dropTarget, drops.Load())
	}
}
