//go:build ios && nsgotest

package ios_test

import (
	"image"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestGlassShowsOnceItsViewFadesIn checks that Liquid Glass made in a view that is invisible, or below one that is, draws once the view comes into sight as it does in a view that was visible all along: UIKit left it out for good, so only the view's fill lay over what is behind it.
func TestGlassShowsOnceItsViewFadesIn(t *testing.T) {
	if !ios.HasLiquidGlassForTest() {
		t.Skip("Liquid Glass requires iOS 26 or later")
	}
	const stripe = 3
	fade := core.Transition{Duration: 200 * time.Millisecond, Easing: core.EaseOut}
	clear, half := core.Alpha(0), core.Alpha(0.5)
	cards := []struct {
		id            string
		before, after core.Style
		// around has a view around the glass one fade.
		around bool
	}{
		{id: "visible"},
		{id: "fades", before: core.Style{Opacity: clear, Transition: fade}, after: core.Style{Transition: fade}},
		{id: "jumps", before: core.Style{Opacity: clear}},
		{id: "fades-moving", before: core.Style{Opacity: clear, Transform: core.Transform{TranslateY: 16}, Transition: fade}, after: core.Style{Transition: fade}},
		{id: "parent-fades", before: core.Style{Opacity: clear, Transition: fade}, after: core.Style{Transition: fade}, around: true},
		{id: "filter", before: core.Style{Filters: []core.Filter{core.Fade(0)}}, after: core.Style{Filters: []core.Filter{core.Fade(1)}}},
		{id: "half-first", before: core.Style{Opacity: half}},
	}
	var shown *core.Signal[bool]
	var toaster *ui.Toaster
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		shown, toaster = core.NewSignal(cx, false), ui.NewToaster(cx)
		var stripes []core.Node
		for i := range 300 {
			stripes = append(stripes, core.View{Style: core.Style{Height: core.Pt(stripe), Background: core.RGB(uint32(i % 2 * 0xffffff))}})
		}
		kids := []core.Node{core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100)}, Children: stripes}}
		for i, c := range cards {
			box := core.Style{Position: core.Absolute, Top: core.Pt(core.Points(80 + 80*i)), Left: core.Pt(40), Width: core.Pt(200), Height: core.Pt(60)}
			glass := core.Style{Height: core.Pt(60), CornerRadius: 16, GlassEffect: core.GlassRegular}
			state := func() core.Style {
				if shown.Get() {
					return c.after
				}
				return c.before
			}
			if c.around {
				kids = append(kids, core.View{TestID: c.id, StyleFunc: func() core.Style { return box.Merge(state()) }, Children: []core.Node{core.View{Style: glass}}})
				continue
			}
			kids = append(kids, core.View{TestID: c.id, StyleFunc: func() core.Style { return box.Merge(glass).Merge(state()) }})
		}
		kids = append(kids, ui.Toasts{Toaster: toaster, Placement: ui.ToastBottom, Style: core.Style{Width: core.Pt(300), Height: core.Pt(60),
			BorderColor: core.Transparent, Background: core.RGB(0x808080).Faded(0.1), BackdropFilters: []core.Filter{core.Blur(18)}, GlassEffect: core.GlassRegular}})
		return core.View{TestID: "root", Style: core.Style{FlexGrow: 1, Background: core.RGB(0xffffff)}, Children: kids}
	})
	// UIKit makes the glass of a frame before it is told that the views show.
	app.Capture()
	var toast string
	app.Post(func() {
		shown.Set(true)
		toast = toaster.Show(ui.ToastContent{Title: "Saved", NoClose: true, Duration: time.Hour})
	})
	app.WaitFor("text:Saved", 5*time.Second)
	app.Advance(time.Second)
	check := func(when string) {
		t.Helper()
		img := app.Capture()
		scale := float64(img.Bounds().Dx()) / float64(app.Find("id:root").WindowFrame().Size.Width)
		want := contrast(img, app.Find("id:visible").WindowFrame(), scale)
		if bare := contrast(img, core.Bounds{Origin: core.Point{X: 260, Y: 80}, Size: core.Size{Width: 100, Height: 60}}, scale); bare < 200 || want > bare*3/4 {
			t.Fatalf("contrast of the stripes = %d, below glass that was visible all along %d: the test cannot tell glass from none", bare, want)
		}
		ids := []string{toast}
		for _, c := range cards[1:] {
			ids = append(ids, c.id)
		}
		for _, id := range ids {
			if got := contrast(img, app.Find("id:"+id).WindowFrame(), scale); got > want+30 {
				t.Errorf("%s, %s: contrast of the stripes below the glass = %d, want about the %d of glass that was visible all along", id, when, got, want)
			}
		}
	}
	check("shown")
	app.Post(func() { shown.Set(false) })
	app.Advance(time.Second)
	app.Post(func() { shown.Set(true) })
	app.Advance(time.Second)
	check("shown again")
}

// contrast is the largest difference in brightness along a line down b's right part, clear of its edges and text, in img of scale pixels a point.
func contrast(img image.Image, b core.Bounds, scale float64) int {
	x := int((float64(b.Origin.X) + float64(b.Size.Width)*0.8) * scale)
	low, high := 255, 0
	for y := int(float64(b.Origin.Y+b.Size.Height/4) * scale); y < int(float64(b.Origin.Y+b.Size.Height*3/4)*scale); y++ {
		r, g, bl, _ := img.At(img.Bounds().Min.X+x, img.Bounds().Min.Y+y).RGBA()
		v := int(r+g+bl) / 3 >> 8
		low, high = min(low, v), max(high, v)
	}
	return high - low
}
