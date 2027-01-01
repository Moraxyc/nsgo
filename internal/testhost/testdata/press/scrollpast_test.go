package press_test

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A scroll past either end stops there, and one asked for there again moves nothing. The platform must say where it is each time all the same, or the core takes the view to be where the app asked, showing none of its content.
func TestScrollToPastTheEndsReportsWhereItStops(t *testing.T) {
	const viewport, row, rows = 100, 40, 30
	const end = row*rows - viewport
	cell := core.Style{Width: core.Pt(row), Height: core.Pt(row), FlexShrink: core.NoShrink}
	cells := func() []core.Node {
		out := make([]core.Node, rows)
		for i := range out {
			out[i] = core.View{Style: cell}
		}
		return out
	}
	type scroller struct {
		name       string
		ref        core.Ref
		horizontal bool
		reports    []core.ScrollEvent
	}
	var mu sync.Mutex
	all := []*scroller{{name: "scroll view"}, {name: "horizontal scroll view", horizontal: true}, {name: "zooming scroll view"}, {name: "list"}}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		heard := func(s *scroller) func(core.ScrollEvent) {
			return func(e core.ScrollEvent) {
				mu.Lock()
				defer mu.Unlock()
				s.reports = append(s.reports, e)
			}
		}
		box := core.Style{Width: core.Pt(viewport), Height: core.Pt(viewport)}
		return core.View{TestID: "root", Children: []core.Node{
			core.Scroll{Ref: &all[0].ref, Style: box, Children: cells(), OnScroll: heard(all[0])},
			core.Scroll{Ref: &all[1].ref, Style: box, Horizontal: true, Children: cells(), OnScroll: heard(all[1])},
			core.Scroll{Ref: &all[2].ref, Style: box, MaxZoomScale: 2, Children: cells(), OnScroll: heard(all[2])},
			core.List{Ref: &all[3].ref, Style: box, Count: func() int { return rows }, EstimatedSize: row, OnScroll: heard(all[3]),
				Row: func(*core.Scope, core.ListRow) core.Node { return core.View{Style: cell} }},
		}}
	}, nsgotest.Size(300, 420))
	app.WaitFor("id:root", 5*time.Second)
	for _, s := range all {
		for _, step := range []struct {
			what     string
			to, want float64
		}{
			{"past the end", 100000, end}, {"past the end again", 100000, end}, {"past the end once more", 100000, end},
			{"past the start", -100000, 0}, {"past the start again", -100000, 0},
		} {
			mu.Lock()
			s.reports = nil
			mu.Unlock()
			at := func(e core.ScrollEvent) float64 {
				if s.horizontal {
					return float64(e.Offset.X)
				}
				return float64(e.Offset.Y)
			}
			to := core.Point{Y: core.Points(step.to)}
			if s.horizontal {
				to = core.Point{X: core.Points(step.to)}
			}
			app.Post(func() { s.ref.ScrollTo(to, false) })
			var got []core.ScrollEvent
			for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
				app.Settle()
				mu.Lock()
				got = append(got[:0], s.reports...)
				mu.Unlock()
				if len(got) > 0 && !got[len(got)-1].Stale {
					break
				}
			}
			if len(got) == 0 {
				t.Errorf("%s: a scroll %s reported nothing, want %v", s.name, step.what, step.want)
			} else if last := got[len(got)-1]; last.Stale || math.Abs(at(last)-step.want) > 1 {
				t.Errorf("%s: a scroll %s reported %v (stale %v), want %v", s.name, step.what, at(last), last.Stale, step.want)
			}
		}
	}
}
