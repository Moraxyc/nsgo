//go:build android && nsgotest

package android

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// A scroll past either end stops there, and one asked for there again leaves the content on screen.
func TestScrollingPastTheEndsAgainKeepsContent(t *testing.T) {
	const viewport, row, rows = 160, 40, 100
	cell := core.Style{Width: core.Pt(row), Height: core.Pt(row), FlexShrink: core.NoShrink}
	cells := func(name string) []core.Node {
		out := make([]core.Node, rows)
		for i := range out {
			out[i] = core.View{Style: cell}
		}
		out[0], out[rows-1] = core.View{TestID: name + "-first", Style: cell}, core.View{TestID: name + "-last", Style: cell}
		return out
	}
	var down, across, list core.Ref
	var post func(func())
	live, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		post = cx.Post
		box := core.Style{Width: core.Pt(viewport), Height: core.Pt(viewport)}
		return core.View{Children: []core.Node{
			core.Scroll{Ref: &down, Style: box, Children: cells("down")},
			core.Scroll{Ref: &across, Style: box, Horizontal: true, Children: cells("across")},
			core.List{Ref: &list, Style: box, Count: func() int { return rows }, EstimatedSize: row, RowType: func(i int) any { return max(0, 1-i, i-rows+3) },
				Row: func(_ *core.Scope, r core.ListRow) core.Node { return cells("list")[r.Index()] }},
		}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := live.(*testSurface)
	s.Sync()
	// edge is where the leading edge of the view named id is on the screen, or NaN with no such view.
	edge := func(id string, horizontal bool) float64 {
		data, err := s.ask(map[string]any{"op": "view-metrics", "testID": id})
		if err != nil {
			t.Fatal(err)
		}
		var boxes []struct{ X, Y float64 }
		if err := json.Unmarshal([]byte(data), &boxes); err != nil {
			t.Fatal(err)
		}
		if len(boxes) != 1 {
			return math.NaN()
		}
		if horizontal {
			return boxes[0].X
		}
		return boxes[0].Y
	}
	for _, c := range []struct {
		name string
		ref  *core.Ref
	}{{"down", &down}, {"across", &across}, {"list", &list}} {
		horizontal := c.name == "across"
		start := edge(c.name+"-first", horizontal)
		for i, to := range []core.Points{100000, 100000, 100000, -100000, -100000} {
			id, want := c.name+"-last", start+viewport-row
			if to < 0 {
				id, want = c.name+"-first", start
			}
			at := core.Point{Y: to}
			if horizontal {
				at = core.Point{X: to}
			}
			post(func() { c.ref.ScrollTo(at, false) })
			// Past the answer to the scroll, so what is there stays.
			for range 3 {
				s.Sync()
				time.Sleep(50 * time.Millisecond)
			}
			if got := edge(id, horizontal); !(math.Abs(got-want) <= 1) {
				t.Errorf("%s, scroll %d to %v: %s is at %v, want %v", c.name, i+1, to, id, got, want)
			}
		}
	}
}
