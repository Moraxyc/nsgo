package nsgotest_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A layout handler that changes the layout again gives the commit another round, whose corrected frame has to keep the transition the first round's frame had.
func TestTransitionLayoutLastsThroughLaterRounds(t *testing.T) {
	var wide *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		wide = core.NewSignal(cx, false)
		above := core.NewSignal(cx, core.Points(20))
		return core.View{Style: core.Style{Width: core.Pt(400), Height: core.Pt(200), AlignItems: core.AlignStart}, Children: []core.Node{
			core.View{StyleFunc: func() core.Style { return core.Style{Width: core.Pt(10), Height: core.Pt(above.Get())} }},
			core.View{
				TestID: "box",
				StyleFunc: func() core.Style {
					w := core.Points(40)
					if wide.Get() {
						w = 120
					}
					return core.Style{Width: core.Pt(w), Height: core.Pt(40), Transition: core.Transition{Properties: core.TransitionLayout, Easing: core.Linear, Duration: 200 * time.Millisecond}}
				},
				OnLayout: func(b core.Bounds) {
					if b.Size.Width == 120 {
						above.Set(60)
					}
				},
			},
		}}
	}, nsgotest.ManualFrames())
	app.Post(func() { wide.Set(true) })
	app.Advance(0)
	checkMove(t, app, "id:box", core.Bounds{Origin: core.Point{Y: 20}, Size: core.Size{Width: 40, Height: 40}}, core.Bounds{Origin: core.Point{Y: 60}, Size: core.Size{Width: 120, Height: 40}})
}

func TestFollowTransitionLastsThroughLaterRounds(t *testing.T) {
	var second *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		second = core.NewSignal(cx, false)
		firstWidth := core.NewSignal(cx, core.Points(40))
		a, b := &core.Ref{}, &core.Ref{}
		return core.View{Style: core.Style{Direction: core.Row, Width: core.Pt(400), Height: core.Pt(40)}, Children: []core.Node{
			core.View{Ref: a, StyleFunc: func() core.Style { return core.Style{Width: core.Pt(firstWidth.Get()), Height: core.Pt(40)} }},
			core.View{Ref: b, Style: core.Style{Width: core.Pt(80), Height: core.Pt(40)}},
			core.View{
				TestID: "mark",
				Style:  core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pt(40)},
				Follow: func() *core.Ref {
					if second.Get() {
						return b
					}
					return a
				},
				FollowTransition: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 200 * time.Millisecond},
				OnLayout: func(f core.Bounds) {
					if f.Size.Width == 80 {
						firstWidth.Set(60)
					}
				},
			},
		}}
	}, nsgotest.ManualFrames())
	app.Post(func() { second.Set(true) })
	app.Advance(0)
	checkMove(t, app, "id:mark", core.Bounds{Size: core.Size{Width: 40, Height: 40}}, core.Bounds{Origin: core.Point{X: 60}, Size: core.Size{Width: 80, Height: 40}})
}

// The row's fixed size keeps the layout of what it holds inside it, which has to place the follower too.
func TestFollowerMovesWithTargetInFixedSizeRow(t *testing.T) {
	var width *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		width = core.NewSignal(cx, core.Points(40))
		target := &core.Ref{}
		return core.View{Style: core.Style{Direction: core.Row, Width: core.Pt(400), Height: core.Pt(40)}, Children: []core.Node{
			core.View{StyleFunc: func() core.Style { return core.Style{Width: core.Pt(width.Get()), Height: core.Pt(40)} }},
			core.View{Ref: target, Style: core.Style{Width: core.Pt(80), Height: core.Pt(40)}},
			core.View{TestID: "mark", Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Height: core.Pt(4)}, Follow: func() *core.Ref { return target }},
		}}
	})
	app.Post(func() { width.Set(60) })
	app.Settle()
	if got, want := app.Find("id:mark").Frame, (core.Bounds{Origin: core.Point{X: 60}, Size: core.Size{Width: 80, Height: 4}}); got != want {
		t.Fatalf("follower at %v, want %v", got, want)
	}
}

// checkMove checks that what sel finds has just started to move from one frame to another in a line over 200 ms.
func checkMove(t *testing.T, app *nsgotest.App, sel string, from, to core.Bounds) {
	t.Helper()
	mid := core.Bounds{
		Origin: core.Point{X: (from.Origin.X + to.Origin.X) / 2, Y: (from.Origin.Y + to.Origin.Y) / 2},
		Size:   core.Size{Width: (from.Size.Width + to.Size.Width) / 2, Height: (from.Size.Height + to.Size.Height) / 2},
	}
	for i, want := range []core.Bounds{from, mid, to} {
		if i > 0 {
			app.Advance(100 * time.Millisecond)
		}
		v := app.Find(sel)
		if v.Frame != to || v.ShownFrame != want {
			t.Fatalf("after %d ms: frame %v shown %v, want frame %v shown %v", i*100, v.Frame, v.ShownFrame, to, want)
		}
	}
}
