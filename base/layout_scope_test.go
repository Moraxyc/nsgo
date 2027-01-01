package base_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestCollapsiblesAnimateOnlyWhatTheyPush closes a short region and a tall one of two columns in one commit that also resizes a view outside both: each region and what follows it moves as it does on its own, and the other view lands at once.
func TestCollapsiblesAnimateOnlyWhatTheyPush(t *testing.T) {
	// slide closes the regions of ids and samples how high they and the views after them show.
	slide := func(ids ...string) map[string][]core.Points {
		open := map[string]*core.Signal[bool]{}
		var loose *core.Signal[core.Points]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			loose = core.NewSignal(cx, core.Points(10))
			column := func(id string, height core.Points) core.Node {
				open[id] = core.NewSignal(cx, true)
				return core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(700)}, Children: []core.Node{
					base.Collapsible{Open: open[id].Get, Reveal: func() bool { return true }, TestID: id, Content: core.View{Style: core.Style{Height: core.Pt(height)}}},
					core.View{TestID: id + " after", Style: core.Style{Height: core.Pt(20)}},
				}}
			}
			return core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{column("short", 60), column("tall", 600),
				core.View{TestID: "loose", StyleFunc: func() core.Style {
					return core.Style{Position: core.Absolute, Width: core.Pt(10), Height: core.Pt(loose.Get())}
				}}}}
		}, nsgotest.ManualFrames())
		app.Settle()
		app.Post(func() {
			for _, id := range ids {
				open[id].Set(false)
			}
			loose.Set(90)
		})
		app.Advance(0)
		if v := app.Find("id:loose"); v.Frame.Size.Height != 90 || v.ShownFrame != v.Frame {
			t.Errorf("closing %v: the view outside shows at %v, laid out at %v", ids, v.ShownFrame, v.Frame)
		}
		shown := map[string][]core.Points{}
		for range 30 {
			app.Advance(16 * time.Millisecond)
			for _, id := range ids {
				region, after := app.FindMounted("id:"+id).ShownFrame.Size.Height, app.Find("id:"+id+" after").ShownFrame.Origin.Y
				if d := after - region; d < -.1 || d > .1 {
					t.Fatalf("closing %v: %s ends at %v and what follows it starts at %v", ids, id, region, after)
				}
				shown[id] = append(shown[id], after)
			}
		}
		return shown
	}
	both, short, tall := slide("short", "tall"), slide("short"), slide("tall")
	for id, alone := range map[string][]core.Points{"short": short["short"], "tall": tall["tall"]} {
		if !slices.Equal(both[id], alone) {
			t.Errorf("%s closes beside the other over %v, want %v as alone", id, both[id], alone)
		}
	}
}

// TestCollapsibleOpensPushingWhatFollows opens a region, which measures its content first: what follows moves with it from its first frame on, while a view that changes with it elsewhere lands at once.
func TestCollapsibleOpensPushingWhatFollows(t *testing.T) {
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.View{TestID: "card", Children: []core.Node{
				base.Collapsible{Open: open.Get, Reveal: func() bool { return true }, Content: core.View{Style: core.Style{Height: core.Pt(200)}}},
			}},
			core.View{TestID: "after", Style: core.Style{Height: core.Pt(20)}},
			core.View{TestID: "loose", StyleFunc: func() core.Style {
				st := core.Style{Position: core.Absolute, Width: core.Pt(10), Height: core.Pt(10)}
				if open.Get() {
					st.Width = core.Pt(50)
				}
				return st
			}},
		}}
	}, nsgotest.ManualFrames())
	app.Settle()
	app.Post(func() { open.Set(true) })
	app.Advance(0)
	if v := app.Find("id:loose"); v.Frame.Size.Width != 50 || v.ShownFrame != v.Frame {
		t.Errorf("the view outside shows at %v, laid out at %v", v.ShownFrame, v.Frame)
	}
	app.Advance(48 * time.Millisecond)
	card, after := app.Find("id:card"), app.Find("id:after")
	if y := after.ShownFrame.Origin.Y; after.Frame.Origin.Y != 200 || y <= 0 || y >= 200 {
		t.Errorf("on its way the view after shows at %v of %v", y, after.Frame.Origin.Y)
	}
	if d := card.ShownFrame.Size.Height - after.ShownFrame.Origin.Y; d < -.1 || d > .1 {
		t.Errorf("the card is %v high while the view after it starts at %v", card.ShownFrame.Size.Height, after.ShownFrame.Origin.Y)
	}
}

// TestTreeAnimatesOnlyItsRows expands a folder in the commit that resizes a view outside the tree: the rows below spring to their places, and the other view lands at once.
func TestTreeAnimatesOnlyItsRows(t *testing.T) {
	var open *core.Signal[[]string]
	items := []base.TreeItem{
		{ID: "a", Label: "Folder a", Children: []base.TreeItem{{ID: "a1", Label: "Leaf 1"}, {ID: "a2", Label: "Leaf 2"}}},
		{ID: "b", Label: "Folder b"},
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignalFunc(cx, []string(nil), slices.Equal[[]string])
		return core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{
			base.Tree{
				Label: "Files", Items: func() []base.TreeItem { return items }, Expanded: open.Get, Reveal: true, EstimatedSize: 24,
				Style: core.Style{Width: core.Pt(200), Height: core.Pt(300)},
				Row: func(_ *core.Scope, r base.TreeRow) core.Node {
					return core.View{Style: core.Style{Height: core.Pt(24)}, Children: []core.Node{core.Text{ContentFunc: func() string { return r.Entry().Label }}}}
				},
			},
			core.View{TestID: "loose", StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(10), Height: core.Pt(10 + 40*core.Points(len(open.Get())))}
			}},
		}}
	}, nsgotest.ManualFrames())
	app.Settle()
	// row returns the view that holds the row of label and moves with it.
	row := func(label string) *nsgotest.View {
		v := app.Find("text:" + label)
		for v.Frame.Origin.Y == 0 && v.Parent != nil {
			v = v.Parent
		}
		return v
	}
	before := row("Folder b").Frame.Origin.Y
	app.Post(func() { open.Set([]string{"a"}) })
	app.Advance(0)
	if v := app.Find("id:loose"); v.Frame.Size.Height != 50 || v.ShownFrame != v.Frame {
		t.Errorf("the view beside the tree shows at %v, laid out at %v", v.ShownFrame, v.Frame)
	}
	app.Advance(48 * time.Millisecond)
	if v := row("Folder b"); v.Frame.Origin.Y != before+48 || v.ShownFrame.Origin.Y <= before || v.ShownFrame.Origin.Y >= v.Frame.Origin.Y {
		t.Errorf("on its way from %v the row below shows at %v, laid out at %v", before, v.ShownFrame.Origin.Y, v.Frame.Origin.Y)
	}
}
