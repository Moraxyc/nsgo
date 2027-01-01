package ui

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestProgressRing reads its value as Progress does, and the spinners
// turn while work goes on.
func TestProgressRing(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, Gap: 16}, Children: []core.Node{
				ProgressRing{Label: "Upload", TestID: "upload", Value: func() float32 { return 40 }},
				Spinner{Label: "Sync", TestID: "ring"},
				Spinner{Label: "Load", TestID: "spokes", Variant: SpinnerSpokes, Size: 20},
			}}
		}, nsgotest.ManualFrames())
		if v := app.Find("upload").Props.Value; v.Now != 40 || v.Max != 100 {
			t.Fatalf("value = %v of %v, want 40 of 100", v.Now, v.Max)
		}
		if f := app.Find("spokes").Frame.Size; f.Width != 20 || f.Height != 20 {
			t.Fatalf("spokes are %v, want 20 pt across", f)
		}
		turn := func(id string) float32 { return app.Find(id).Animated.Rotate }
		before := []float32{turn("ring"), turn("spokes")}
		app.Advance(350 * time.Millisecond)
		if turn("ring") == before[0] || turn("spokes") == before[1] {
			t.Fatal("the spinners stand still")
		}
	})
}

// TestProgressRingTint draws the arc in Tint and the track in a quarter of it, and the theme's line and accent without one.
func TestProgressRingTint(t *testing.T) {
	want := core.RGB(0x123456)
	app, p := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			ProgressRing{TestID: "tinted", Value: func() float32 { return 50 }, Tint: func() core.Color { return want }},
			ProgressRing{TestID: "plain", Value: func() float32 { return 50 }},
			Spinner{TestID: "spinner", Tint: func() core.Color { return want }},
		}}
	})
	for id, strokes := range map[string][]core.Color{"tinted": {Alpha(want, 0.25), want}, "plain": {p.Line, p.Accent}, "spinner": {Alpha(want, 0.25), want}} {
		if got := canvasStrokes(app.Find(id)); !slices.Equal(got, strokes) {
			t.Errorf("%s strokes %x, want %x", id, got, strokes)
		}
	}
}

func TestProgressRingLineWidth(t *testing.T) {
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return ProgressRing{TestID: "ring", Size: 34, LineWidth: 4, Value: func() float32 { return 50 }}
	})
	var widths []float32
	for _, child := range views(app.Find("ring")) {
		if child.Kind != nsgotest.KindCanvas {
			continue
		}
		for _, op := range child.Ops {
			if op.Kind == driver.DrawLineWidth {
				widths = append(widths, op.W)
			}
		}
	}
	if len(widths) != 1 || widths[0] != 4 {
		t.Fatalf("line widths = %v, want [4]", widths)
	}
}

// canvasStrokes are the stroke colors of the first canvas from v down, in order.
func canvasStrokes(v *nsgotest.View) []core.Color {
	for _, child := range views(v) {
		if child.Kind != nsgotest.KindCanvas {
			continue
		}
		var out []core.Color
		for _, op := range child.Ops {
			if op.Kind == driver.DrawStrokeColor {
				out = append(out, op.Color)
			}
		}
		return out
	}
	return nil
}

// TestProgressRingStartAngle starts the arc at StartAngle and runs it the way CounterClockwise says.
func TestProgressRingStartAngle(t *testing.T) {
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			ProgressRing{TestID: "plain", Value: func() float32 { return 25 }},
			ProgressRing{TestID: "turned", Value: func() float32 { return 25 }, StartAngle: 90, CounterClockwise: true},
		}}
	})
	arc := func(id string) driver.DrawOp {
		var last driver.DrawOp
		for _, child := range views(app.Find(id)) {
			for _, op := range child.Ops {
				if op.Kind == driver.DrawArc {
					last = op
				}
			}
		}
		return last
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-4 }
	if a := arc("plain"); !near(a.A0(), -math.Pi/2) || !near(a.A1(), 0) || a.CCW() {
		t.Errorf("plain arc %v to %v ccw %v, want twelve to three clockwise", a.A0(), a.A1(), a.CCW())
	}
	if a := arc("turned"); !near(a.A0(), 0) || !near(a.A1(), -math.Pi/2) || !a.CCW() {
		t.Errorf("turned arc %v to %v ccw %v, want three to twelve counterclockwise", a.A0(), a.A1(), a.CCW())
	}
}

// TestProgressRingIdleAndToggle verifies that an idle ProgressRing starts no
// animations, and toggling Indeterminate starts and stops rotation cleanly.
func TestProgressRingIdleAndToggle(t *testing.T) {
	// 1. Verify exact driver.AnimationOp stream on core.Tree.
	var ind *core.Signal[bool]
	root := core.NewRoot(core.RootOptions{
		Post:         func(func()) {},
		Clock:        core.NewManualClock(time.Unix(0, 0)),
		RequestFrame: func() {},
	})
	defer root.Dispose()
	tree := core.NewTree(root, core.ApproxTextEngine{})
	tree.Resize(core.Size{Width: 200, Height: 200}, core.Geometry{})
	tree.Mount(func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		ind = core.NewSignal(cx, false)
		return ProgressRing{TestID: "ring", Indeterminate: ind.Get}
	})
	countAnimKind := func(b *driver.MountBatch, kind driver.AnimationOpKind) int {
		if b == nil {
			return 0
		}
		n := 0
		for _, it := range b.Items {
			if it.Kind != driver.ItemAnimation {
				continue
			}
			ops, _ := it.Payload.([]driver.AnimationOp)
			for _, op := range ops {
				if op.Kind == kind {
					n++
				}
			}
		}
		return n
	}
	first := tree.Commit()
	if got := countAnimKind(first, driver.AnimStart); got != 0 {
		t.Fatalf("idle ProgressRing emitted %d AnimStart ops, want 0", got)
	}
	if b := tree.Commit(); b != nil {
		t.Fatalf("idle second commit = %d items, want nil", len(b.Items))
	}

	ind.Set(true)
	started := tree.Commit()
	if got := countAnimKind(started, driver.AnimStart); got != 1 {
		t.Fatalf("toggling Indeterminate true emitted %d AnimStart ops, want 1", got)
	}

	ind.Set(false)
	stopped := tree.Commit()
	if got := countAnimKind(stopped, driver.AnimStop); got != 1 {
		t.Fatalf("toggling Indeterminate false emitted %d AnimStop ops, want 1", got)
	}
	if got := countAnimKind(stopped, driver.AnimStart); got != 0 {
		t.Fatalf("toggling Indeterminate false emitted %d AnimStart ops, want 0", got)
	}

	// 2. Verify end-to-end animation rotation and idle frame advance.
	var toggle *core.Signal[bool]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		toggle = core.NewSignal(cx, false)
		return ProgressRing{TestID: "ring", Value: func() float32 { return 60 }, Indeterminate: toggle.Get}
	}, nsgotest.ManualFrames())

	app.Advance(350 * time.Millisecond)
	if r := app.Find("ring").Animated.Rotate; r != 0 {
		t.Fatalf("idle ring rotated to %v, want 0", r)
	}

	app.Post(func() { toggle.Set(true) })
	app.Settle()
	app.Advance(350 * time.Millisecond)
	if r := app.Find("ring").Animated.Rotate; r == 0 {
		t.Fatal("indeterminate ring did not rotate after enabling")
	}

	app.Post(func() { toggle.Set(false) })
	app.Settle()
	if r := app.Find("ring").Animated.Rotate; r != 0 {
		t.Fatalf("ring rotate after disabling = %v, want 0", r)
	}
	app.Advance(350 * time.Millisecond)
	if r := app.Find("ring").Animated.Rotate; r != 0 {
		t.Fatalf("ring rotated after disabling = %v, want 0", r)
	}

	app.Post(func() { toggle.Set(true) })
	app.Settle()
	app.Advance(350 * time.Millisecond)
	if r := app.Find("ring").Animated.Rotate; r == 0 {
		t.Fatal("indeterminate ring did not restart rotation")
	}

	// 3. Under ReduceMotion, toggling Indeterminate true must not rotate.
	reduced := desktopEnv
	reduced.ReduceMotion = true
	var rtoggle *core.Signal[bool]
	rapp, _ := start(t, reduced, func(cx *core.Scope) core.Node {
		rtoggle = core.NewSignal(cx, false)
		return ProgressRing{TestID: "ring", Indeterminate: rtoggle.Get}
	}, nsgotest.ManualFrames())
	rapp.Post(func() { rtoggle.Set(true) })
	rapp.Settle()
	rapp.Advance(350 * time.Millisecond)
	if r := rapp.Find("ring").Animated.Rotate; r != 0 {
		t.Fatalf("ring rotated to %v under ReduceMotion, want 0", r)
	}
}

func BenchmarkProgressRingIdleAdvance(b *testing.B) {
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		rings := make([]core.Node, 300)
		for i := range rings {
			rings[i] = ProgressRing{
				Value:         func() float32 { return 100 },
				Indeterminate: func() bool { return false },
				Size:          16,
			}
		}
		return core.Scroll{
			Style:    core.Style{FlexGrow: 1},
			Children: rings,
		}
	}, nsgotest.Size(800, 600), nsgotest.Environment(desktopEnv), nsgotest.ManualFrames())
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		app.Advance(16 * time.Millisecond)
	}
}
