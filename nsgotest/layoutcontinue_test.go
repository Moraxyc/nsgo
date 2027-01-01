package nsgotest_test

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestPlainCommitKeepsLayoutMotion grows a over a layout animation and, on the way, b below it in a commit that animates nothing: a, b and c stay against each other on every frame and end at their new places.
func TestPlainCommitKeepsLayoutMotion(t *testing.T) {
	const step = 10 * time.Millisecond
	for _, c := range []struct {
		name string
		tr   core.LayoutTransition
	}{
		{"linear", core.LayoutTransition{Curve: core.LayoutLinear, Duration: 400 * time.Millisecond}},
		{"ease in and out", core.LayoutTransition{Curve: core.LayoutEaseInEaseOut, Duration: 400 * time.Millisecond}},
		{"spring", core.LayoutTransition{Curve: core.LayoutSpring, Response: 300 * time.Millisecond, DampingRatio: 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			grows := &core.Ref{}
			var a, b *core.Signal[core.Points]
			box := func(id string, ref *core.Ref, h *core.Signal[core.Points]) core.Node {
				return core.View{TestID: id, Ref: ref, StyleFunc: func() core.Style { return core.Style{Height: core.Pt(h.Get())} }}
			}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a, b = core.NewSignal(cx, core.Points(100)), core.NewSignal(cx, core.Points(50))
				return core.View{Children: []core.Node{box("a", grows, a), box("b", nil, b), box("c", nil, b)}}
			}, nsgotest.ManualFrames())
			last := core.Points(0)
			flush := func(at time.Duration) {
				t.Helper()
				as, bs, cs := app.Find("id:a").ShownFrame, app.Find("id:b").ShownFrame, app.Find("id:c").ShownFrame
				if gap := math.Abs(float64(bs.Origin.Y - as.Size.Height)); gap > 0.11 {
					t.Fatalf("at %v: a ends at %v and b starts at %v", at, as.Size.Height, bs.Origin.Y)
				}
				if gap := math.Abs(float64(cs.Origin.Y - bs.Origin.Y - bs.Size.Height)); gap > 0.11 {
					t.Fatalf("at %v: b ends at %v and c starts at %v", at, bs.Origin.Y+bs.Size.Height, cs.Origin.Y)
				}
				if last != 0 && math.Abs(float64(cs.Origin.Y-last)) > 25 {
					t.Fatalf("at %v: c jumps from %v to %v", at, last, cs.Origin.Y)
				}
				last = cs.Origin.Y
			}
			app.Post(func() {
				grows.AnimateLayout(core.LayoutAnimation{Update: &c.tr})
				a.Set(200)
			})
			for at := time.Duration(0); at < 2*time.Second; at += step {
				if at == 100*time.Millisecond || at == 200*time.Millisecond {
					app.Post(func() { b.Set(b.GetUntracked() + 10) })
					app.Advance(0)
					flush(at)
				}
				app.Advance(step)
				flush(at + step)
				a, last := app.Find("id:a"), app.Find("id:c")
				if c.tr.Curve != core.LayoutSpring && (a.ShownFrame == a.Frame) != (last.ShownFrame == last.Frame) {
					t.Fatalf("at %v: a shows at %v of %v, c at %v of %v; want them to end together", at+step, a.ShownFrame, a.Frame, last.ShownFrame, last.Frame)
				}
			}
			if y := app.Find("id:c").ShownFrame.Origin.Y; y != 270 {
				t.Errorf("c ends at %v, want 270", y)
			}
			// Nothing moves any longer: another plain commit lands at once.
			app.Post(func() { b.Set(100) })
			app.Advance(0)
			if y := app.Find("id:c").ShownFrame.Origin.Y; y != 300 {
				t.Errorf("c shows at %v after the animation, want 300", y)
			}
		})
	}
}

// TestPlainCommitAboveKeepsStyleTransition changes what is above a view that moves on its own style's transition: the view goes on.
func TestPlainCommitAboveKeepsStyleTransition(t *testing.T) {
	var width, above *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		width, above = core.NewSignal(cx, core.Points(0)), core.NewSignal(cx, core.Points(20))
		return core.View{Children: []core.Node{
			core.View{StyleFunc: func() core.Style { return core.Style{Height: core.Pt(above.Get())} }},
			core.View{TestID: "bar", StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(width.Get()), Height: core.Pt(10), Transition: core.Transition{Properties: core.TransitionLayout, Duration: 400 * time.Millisecond, Easing: core.Curve{X2: 1, Y2: 1}}}
			}},
		}}
	}, nsgotest.ManualFrames())
	app.Post(func() { width.Set(200) })
	app.Advance(0)
	app.Advance(200 * time.Millisecond)
	app.Post(func() { above.Set(40) })
	app.Advance(0)
	if f := app.Find("id:bar").ShownFrame; f.Size.Width < 50 || f.Size.Width > 150 {
		t.Errorf("the bar shows %v wide halfway", f.Size.Width)
	}
	app.Advance(400 * time.Millisecond)
	if f := app.Find("id:bar").ShownFrame; f.Size.Width != 200 || f.Origin.Y != 40 {
		t.Errorf("the bar ends at %v", f)
	}
}

// TestFramesThatLandDuringLayoutAnimation checks what lands at once though a layout animation moves it: a resized surface's views, reduced motion's, and a list's cells that show other rows.
func TestFramesThatLandDuringLayoutAnimation(t *testing.T) {
	animation := core.LayoutAnimation{Update: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 10 * time.Second}}
	start := func(t *testing.T) (*nsgotest.App, *core.Signal[core.Points]) {
		grows := &core.Ref{}
		var a, b *core.Signal[core.Points]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			a, b = core.NewSignal(cx, core.Points(100)), core.NewSignal(cx, core.Points(50))
			return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				core.View{Ref: grows, StyleFunc: func() core.Style { return core.Style{Height: core.Pt(a.Get())} }},
				core.View{TestID: "b", StyleFunc: func() core.Style { return core.Style{Height: core.Pt(b.Get())} }},
			}}
		}, nsgotest.Size(400, 600), nsgotest.ManualFrames())
		app.Post(func() { grows.AnimateLayout(animation); a.Set(200) })
		app.Advance(time.Second)
		if v := app.Find("id:b"); v.ShownFrame == v.Frame {
			t.Fatal("b does not move")
		}
		return app, b
	}
	t.Run("resize", func(t *testing.T) {
		app, _ := start(t)
		app.Resize(500, 600)
		app.Advance(0)
		if v := app.Find("id:b"); v.ShownFrame != v.Frame || v.Frame.Size.Width != 500 {
			t.Errorf("b shows at %v, laid out at %v", v.ShownFrame, v.Frame)
		}
	})
	t.Run("reduced motion", func(t *testing.T) {
		app, b := start(t)
		app.SetEnvironment(core.Environment{ReduceMotion: true})
		app.Post(func() { b.Set(70) })
		app.Advance(0)
		if v := app.Find("id:b"); v.ShownFrame != v.Frame || v.Frame.Size.Height != 70 {
			t.Errorf("b shows at %v, laid out at %v", v.ShownFrame, v.Frame)
		}
	})
	t.Run("recycled cells", func(t *testing.T) {
		list := &core.Ref{}
		var first *core.Signal[core.Points]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			first = core.NewSignal(cx, core.Points(40))
			return core.List{Ref: list, TestID: "list", Count: func() int { return 1000 }, Style: core.Style{Height: core.Pt(400)},
				Row: func(cx *core.Scope, r core.ListRow) core.Node {
					return core.View{StyleFunc: func() core.Style {
						if r.Index() == 0 {
							return core.Style{Height: core.Pt(first.Get())}
						}
						return core.Style{Height: core.Pt(core.Points(30 + r.Index()%3*10))}
					}}
				}}
		}, nsgotest.Size(400, 400), nsgotest.ManualFrames())
		app.Post(func() { list.AnimateLayout(animation); first.Set(80) })
		app.Advance(time.Second)
		// moving finds a view of a row that moves: what holds the rows is taller.
		var moving func(v *nsgotest.View) *nsgotest.View
		moving = func(v *nsgotest.View) *nsgotest.View {
			for _, c := range v.Children {
				if !c.Style.Hidden && c.Frame.Size.Height < 100 && c.ShownFrame != c.Frame {
					return c
				}
				if m := moving(c); m != nil {
					return m
				}
			}
			return nil
		}
		if moving(app.Find("id:list")) == nil {
			t.Fatal("no row moves")
		}
		app.ScrollTo("id:list", core.Point{Y: 20000})
		app.Advance(0)
		if v := moving(app.Find("id:list")); v != nil {
			t.Errorf("a cell shown for another row flies there from %v to %v", v.ShownFrame, v.Frame)
		}
	})
}
