package nsgotest

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// coveredApp is a page of 300 by 400 points with cover over its middle and a field 800 points below.
func coveredApp(t testing.TB, cover core.Node) *App {
	return Start(t, func(*core.Scope) core.Node {
		return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(140)}},
			cover,
			core.View{Style: core.Style{Height: core.Pt(800)}},
			core.Input{TestID: "name", Style: core.Style{Height: core.Pt(30)}},
		}}
	}, Size(300, 400))
}

// A step on a target scrolls a page from beside a view that keeps the gestures over it (#5177).
func TestTargetScrollsBesideWhatTakesTheGesture(t *testing.T) {
	high := core.Style{Height: core.Pt(130)}
	for name, cover := range map[string]core.Node{
		"multi-line input": core.Input{TestID: "cover", Multiline: true, Style: high},
		"scroll view":      core.Scroll{TestID: "cover", Style: high, Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(500)}}}},
		"web view":         core.WebView{TestID: "cover", Style: high},
		"wheel view":       core.View{TestID: "cover", Style: high, OnWheel: func(core.WheelEvent) bool { return true }},
		// The model cannot tell that the platform's view here keeps the gesture.
		"unknown": core.View{TestID: "cover", Style: high},
	} {
		for _, step := range []string{"reveal", "scrollIntoView"} {
			t.Run(name+"/"+step, func(t *testing.T) {
				app := coveredApp(t, cover)
				lost := 0
				tg := &target{a: app, surface: revealSurface{scroll: func(at, d driver.Point) {
					page := app.Find("id:page")
					if !page.Bounds().Contains(at) {
						t.Errorf("a gesture started at %v, outside the page", at)
					}
					if app.Find("id:cover").Bounds().Contains(at) {
						lost++
						return
					}
					app.scrollView(page, page.clamp(driver.Point{Y: page.Offset.Y + d.Y}))
				}}}
				if step == "reveal" {
					tg.reveal(app.Find("id:name"))
				} else {
					tg.scrollIntoView(app.Find("id:name"), app.Find("id:page"))
				}
				if b := app.Find("id:name").Bounds(); b.Origin.Y < 0 || b.Origin.Y+b.Size.Height > 401 {
					t.Errorf("the field is at %+v, out of view", b)
				}
				if name != "unknown" && lost > 0 {
					t.Errorf("%d gestures started over the view that takes them", lost)
				}
			})
		}
	}
}

// A gesture starts in the middle where nothing takes it, though something beside it would, and there too when what takes it covers the viewport.
func TestTargetScrollStart(t *testing.T) {
	for _, tc := range []struct {
		name   string
		height core.Points
		top    core.Points
		want   driver.Point
	}{
		{"above the middle", 100, 0, driver.Point{X: 150, Y: 200}},
		{"over the middle", 130, 140, driver.Point{X: 150, Y: 335}},
		{"over all of it", 600, 0, driver.Point{X: 150, Y: 200}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := Start(t, func(*core.Scope) core.Node {
				return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
					core.View{Style: core.Style{Height: core.Pt(tc.top)}},
					core.Input{Multiline: true, Style: core.Style{Height: core.Pt(tc.height)}},
					core.View{Style: core.Style{Height: core.Pt(1200)}},
				}}
			}, Size(300, 400))
			page := app.Find("id:page")
			if got := app.scrollStart(page, page.zoomedFrame(), driver.Point{Y: 320}, nil); got != tc.want {
				t.Errorf("the gesture starts at %v, want %v", got, tc.want)
			}
		})
	}
}
