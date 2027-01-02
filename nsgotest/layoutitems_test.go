package nsgotest_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// inFlight describes the views in v that show elsewhere than their frames put them; what holds the rows may still grow.
func inFlight(v *nsgotest.View) (moving []string) {
	if v.ShownFrame.Origin != v.Frame.Origin {
		moving = append(moving, fmt.Sprintf("%v %d %q at %v of %v", v.Kind, v.ID, v.Props.Label+v.Text, v.ShownFrame, v.Frame))
	}
	for _, c := range v.Children {
		moving = append(moving, inFlight(c)...)
	}
	return moving
}

// TestRecycledRowsLandAtOnce jumps a list in the commit of a layout animation: the cells that take other rows show them in their places, while a row that stays in its cell still moves with what is above it.
func TestRecycledRowsLandAtOnce(t *testing.T) {
	var tall *core.Signal[bool]
	list := &core.Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		tall = core.NewSignal(cx, false)
		return core.List{TestID: "list", Ref: list, Style: core.Style{Width: core.Pt(100), Height: core.Pt(400)}, Count: func() int { return 1000 }, EstimatedSize: 40,
			Row: func(_ *core.Scope, r core.ListRow) core.Node {
				return core.View{StyleFunc: func() core.Style {
					if r.Index() == 500 && tall.Get() {
						return core.Style{Height: core.Pt(80)}
					}
					return core.Style{Height: core.Pt(40)}
				}, Children: []core.Node{core.Text{ContentFunc: func() string { return fmt.Sprintf("Row %d", r.Index()) }}}}
			}}
	}, nsgotest.ManualFrames())
	app.Settle()
	animate := func(change func()) {
		app.Post(func() {
			list.AnimateLayout(core.LayoutAnimation{Update: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 400 * time.Millisecond}})
			change()
		})
		app.Settle()
	}
	animate(func() { list.ScrollTo(core.Point{Y: 20000}, false) })
	if y := app.Find("text:Row 500").Parent.Parent.Frame.Origin.Y; y != 20000 {
		t.Fatalf("row 500 is at %v, want 20000", y)
	}
	if n := inFlight(app.Find("id:list")); n != nil {
		t.Errorf("in flight after the jump: %v", n)
	}
	app.Advance(time.Second)
	animate(func() { tall.Set(true) })
	below := app.Find("text:Row 501").Parent.Parent
	if below.Frame.Origin.Y != 20080 || below.ShownFrame.Origin.Y != 20040 {
		t.Errorf("the row below one that grows shows at %v of %v, want 20040 of 20080", below.ShownFrame.Origin.Y, below.Frame.Origin.Y)
	}
}

// TestTreeRevealLandsRecycledRows reveals an item far down a tree, which expands its folder on a layout animation and scrolls in the same commit.
func TestTreeRevealLandsRecycledRows(t *testing.T) {
	var ref base.TreeRef
	var items []base.TreeItem
	for f := range 60 {
		folder := base.TreeItem{ID: fmt.Sprintf("f%d", f), Label: fmt.Sprintf("Folder %d", f)}
		for i := range 30 {
			folder.Children = append(folder.Children, base.TreeItem{ID: fmt.Sprintf("f%d-%d", f, i), Label: fmt.Sprintf("Leaf %d-%d", f, i)})
		}
		items = append(items, folder)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Tree{
			Ref:    &ref,
			TestID: "tree",
			Label:  "Files",
			Items:  func() []base.TreeItem { return items },
			Reveal: true,
			Row: func(_ *core.Scope, r base.TreeRow) core.Node {
				return core.Text{ContentFunc: func() string { return r.Entry().Label }}
			},
			EstimatedSize: 24,
			Style:         core.Style{Width: core.Pt(300), Height: core.Pt(400)},
		}
	}, nsgotest.ManualFrames())
	app.Settle()
	app.Post(func() { ref.RevealItem("f50-20") })
	app.Settle()
	app.Find("text:Leaf 50-20")
	if n := inFlight(app.Find("id:tree")); n != nil {
		t.Errorf("in flight after the reveal: %v", n)
	}
}

// TestOwnTransitionBeatsLayoutAnimation resizes a view with a TransitionLayout and moves a follower in the commit of a layout animation: both keep their own time, and a view with neither takes the animation's.
func TestOwnTransitionBeatsLayoutAnimation(t *testing.T) {
	all := &core.Ref{}
	var on *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		on = core.NewSignal(cx, false)
		a, b := &core.Ref{}, &core.Ref{}
		box := func(id string, tr core.Transition) core.Node {
			return core.View{TestID: id, StyleFunc: func() core.Style {
				w := core.Points(40)
				if on.Get() {
					w = 120
				}
				return core.Style{Width: core.Pt(w), Height: core.Pt(40), Transition: tr}
			}}
		}
		return core.View{Ref: all, Style: core.Style{Width: core.Pt(400), Height: core.Pt(200), AlignItems: core.AlignStart}, Children: []core.Node{
			box("own", core.Transition{Properties: core.TransitionLayout, Easing: core.Linear, Duration: 200 * time.Millisecond}),
			box("plain", core.Transition{}),
			core.View{Ref: a, Style: core.Style{Width: core.Pt(40), Height: core.Pt(20)}},
			core.View{Ref: b, Style: core.Style{Width: core.Pt(40), Height: core.Pt(20)}},
			core.View{
				TestID: "mark",
				Style:  core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pt(4)},
				Follow: func() *core.Ref {
					if on.Get() {
						return b
					}
					return a
				},
				FollowTransition: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 200 * time.Millisecond},
			},
		}}
	}, nsgotest.ManualFrames())
	app.Settle()
	from := app.Find("id:mark").Frame
	app.Post(func() {
		all.AnimateLayout(core.LayoutAnimation{Update: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 800 * time.Millisecond}})
		on.Set(true)
	})
	app.Advance(0)
	size := core.Size{Width: 40, Height: 40}
	checkMove(t, app, "id:own", core.Bounds{Size: size}, core.Bounds{Size: core.Size{Width: 120, Height: 40}})
	mark := app.Find("id:mark")
	if mark.Frame == from || mark.ShownFrame != mark.Frame {
		t.Errorf("after 200 ms the follower shows at %v on its way from %v to %v", mark.ShownFrame, from, mark.Frame)
	}
	if w := app.Find("id:plain").ShownFrame.Size.Width; w != 60 {
		t.Errorf("after 200 of 800 ms the view without a transition of its own is %v wide, want 60", w)
	}
}
