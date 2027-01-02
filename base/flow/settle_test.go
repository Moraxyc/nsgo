package flow

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestNodeGrowthReachesThePlatformInOneBatch fails when the edges and the other nodes follow resized nodes a commit later, or the diagram is laid out once for each of them.
func TestNodeGrowthReachesThePlatformInOneBatch(t *testing.T) {
	var trace bytes.Buffer
	var state State
	var height *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		height = core.NewSignal(cx, core.Points(40))
		grows := func() core.Node {
			return core.View{StyleFunc: func() core.Style { return core.Style{Width: core.Pt(80), Height: core.Pt(height.Get())} }}
		}
		data := Data{
			Nodes: []Node{
				{ID: "a", Label: "A", Content: grows()},
				{ID: "b", Label: "B", Content: grows()},
				{ID: "c", Label: "C", Content: grows()},
				{ID: "below", Label: "Below", Content: core.View{TestID: "below", Style: core.Style{Width: core.Pt(80), Height: core.Pt(40)}}},
			},
			Edges: []Edge{{Source: "a", Target: "below"}, {Source: "b", Target: "below"}, {Source: "c", Target: "below"}},
		}
		return View{Label: "Growing", State: &state, Data: func() Data { return data }}
	}, nsgotest.Size(900, 700), nsgotest.Trace(&trace))
	app.Settle()
	app.Advance(2 * relayoutMotion)
	app.Settle()
	below := func() (y core.Points) {
		for v := app.Find("id:below"); v != nil; v = v.Parent {
			y += v.Frame.Origin.Y + core.Points(v.Animated.TranslateY)
		}
		return y
	}
	was, runs := below(), state.v.layoutRuns
	trace.Reset()
	app.Post(func() { height.Set(100) })
	app.Settle()
	if got := below() - was; got != 60 {
		t.Fatalf("the node below moved by %v, want 60", got)
	}
	if got := state.v.layoutRuns - runs; got != 1 {
		t.Errorf("three resized nodes laid the diagram out %d times, want 1", got)
	}
	if n := strings.Count(trace.String(), "── "); n != 1 {
		t.Errorf("the growth took %d batches, want 1\n%s", n, trace.String())
	}
}
