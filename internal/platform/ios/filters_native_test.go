//go:build ios && nsgotest

package ios_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestViewFiltersDrawOnTheLayer checks the window's pixels: a blurred red
// box spreads its red past its edge, a grayscale one draws gray, and one
// whose blur is taken away draws sharp again.
func TestViewFiltersDrawOnTheLayer(t *testing.T) {
	red := core.RGB(0xff0000)
	var setBlurred func(bool)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		blurred := core.NewSignal(cx, true)
		setBlurred = blurred.Set
		boxStyle := func() core.Style {
			st := core.Style{Width: core.Pt(60), Height: core.Pt(60), Background: red}
			if blurred.Get() {
				st.Filters = []core.Filter{core.Blur(6)}
			}
			return st
		}
		return core.View{TestID: "root", Style: core.Style{FlexGrow: 1, Background: core.RGB(0x000000),
			Direction: core.Row, Gap: 40, Padding: core.All(80)}, Children: []core.Node{
			core.View{TestID: "blurred", StyleFunc: boxStyle},
			core.View{TestID: "gray", Style: core.Style{Width: core.Pt(60), Height: core.Pt(60), Background: red,
				Filters: []core.Filter{core.Grayscale(1)}}},
		}}
	})
	app.WaitFor("id:gray", 5*time.Second)
	app.Settle()
	root, box, gray := app.Find("id:root").Frame, app.Find("id:blurred").Frame, app.Find("id:gray").Frame
	at := func(x, y core.Points) (r, g, b uint32) {
		img := app.Capture()
		scale := float64(img.Bounds().Dx()) / float64(root.Size.Width)
		r, g, b, _ = img.At(img.Bounds().Min.X+int(float64(x)*scale), img.Bounds().Min.Y+int(float64(y)*scale)).RGBA()
		return r >> 8, g >> 8, b >> 8
	}
	edge := func() uint32 {
		r, _, _ := at(box.Origin.X-3, box.Origin.Y+30)
		return r
	}
	if r := edge(); r < 16 {
		t.Errorf("the blurred box spreads no red 3 points past its edge (red %d)", r)
	}
	if r, g, b := at(gray.Origin.X+30, gray.Origin.Y+30); r > g+16 || g < 40 || b < 40 {
		t.Errorf("the grayscale box draws %d,%d,%d, want a gray", r, g, b)
	}
	app.Screenshot("ios-view-filters")
	app.Post(func() { setBlurred(false) })
	app.Settle()
	if r := edge(); r > 8 {
		t.Errorf("the box still spreads red past its edge once its blur is gone (red %d)", r)
	}
}

// TestViewShowsOnceItsOpacityFilterIsGone checks the window's pixels: a box that an opacity filter hides shows with its style's own opacity once the filter is taken away, or gives way to one that leaves alpha alone.
func TestViewShowsOnceItsOpacityFilterIsGone(t *testing.T) {
	fade := core.Transition{Duration: 200 * time.Millisecond, Easing: core.EaseOut}
	boxes := []struct {
		id     string
		style  core.Style
		after  []core.Filter
		lo, hi uint32
	}{
		{id: "removed", lo: 240, hi: 255},
		{id: "removed-fading", style: core.Style{Transition: fade}, lo: 240, hi: 255},
		{id: "half", style: core.Style{Opacity: core.Alpha(0.5)}, lo: 110, hi: 145},
		{id: "replaced", after: []core.Filter{core.Blur(2)}, lo: 240, hi: 255},
	}
	var setHidden func(bool)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		hidden := core.NewSignal(cx, true)
		setHidden = hidden.Set
		var kids []core.Node
		for _, b := range boxes {
			kids = append(kids, core.View{TestID: b.id, StyleFunc: func() core.Style {
				st := core.Style{Width: core.Pt(60), Height: core.Pt(60), Background: core.RGB(0xffffff), Filters: b.after}
				if hidden.Get() {
					st.Filters = []core.Filter{core.Fade(0)}
				}
				return st.Merge(b.style)
			}})
		}
		return core.View{TestID: "root", Style: core.Style{FlexGrow: 1, Background: core.RGB(0x000000), Gap: 30, Padding: core.All(80)}, Children: kids}
	})
	app.WaitFor("id:replaced", 5*time.Second)
	center := func(id string) uint32 {
		img, frame := app.Capture(), app.Find("id:"+id).WindowFrame()
		scale := float64(img.Bounds().Dx()) / float64(app.Find("id:root").WindowFrame().Size.Width)
		r, _, _, _ := img.At(img.Bounds().Min.X+int(float64(frame.Origin.X+30)*scale), img.Bounds().Min.Y+int(float64(frame.Origin.Y+30)*scale)).RGBA()
		return r >> 8
	}
	for _, round := range []string{"first", "second"} {
		app.Post(func() { setHidden(true) })
		app.Advance(time.Second)
		for _, b := range boxes {
			if got := center(b.id); got > 8 {
				t.Errorf("%s time, %s: the hidden box draws %d, want nothing", round, b.id, got)
			}
		}
		app.Post(func() { setHidden(false) })
		app.Advance(time.Second)
		for _, b := range boxes {
			if got := center(b.id); got < b.lo || got > b.hi {
				t.Errorf("%s time, %s: the box draws %d once its opacity filter is gone, want %d to %d", round, b.id, got, b.lo, b.hi)
			}
		}
	}
}
