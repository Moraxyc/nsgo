package nsgotest

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// farApp is a page of 300 by 400 points whose rows end 12000 points down, one of them inside a list at its end.
func farApp(t testing.TB) *App {
	return Start(t, func(*core.Scope) core.Node {
		return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(300)}},
			core.Scroll{TestID: "list", Style: core.Style{Height: core.Pt(300)}, Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(800)}},
				core.View{TestID: "row", Style: core.Style{Height: core.Pt(40)}},
			}},
			core.View{Style: core.Style{Height: core.Pt(12000)}},
			core.View{TestID: "bottom", Style: core.Style{Height: core.Pt(40)}},
		}}
	}, Size(300, 400))
}

// A step on a target goes on while its gestures move the scroll view, however far the view is (#5173).
func TestTargetScrollsAsFarAsTheViewIs(t *testing.T) {
	for _, step := range []string{"reveal", "scrollIntoView"} {
		// A touch loses part of each gesture to its slop.
		for _, slop := range []driver.Points{0, 24} {
			t.Run(fmt.Sprintf("%s/slop %v", step, slop), func(t *testing.T) {
				app := farApp(t)
				gestures := 0
				surface := revealSurface{scroll: func(_, d driver.Point) {
					gestures++
					page := app.Find("id:page")
					by := max(d.Y-slop, 0)
					app.scrollView(page, page.clamp(driver.Point{Y: page.Offset.Y + by}))
				}}
				tg := &target{a: app, surface: surface}
				if step == "reveal" {
					if at := tg.reveal(app.Find("id:bottom")); at.Y < 0 || at.Y >= 400 {
						t.Errorf("the view's middle is at %v", at)
					}
				} else {
					tg.scrollIntoView(app.Find("id:bottom"), app.Find("id:page"))
				}
				if b := app.Find("id:bottom").Bounds(); b.Origin.Y < 0 || b.Origin.Y+b.Size.Height > 401 || gestures <= 30 {
					t.Errorf("the view is at %+v after %d gestures, want it in view after more than 30", b, gestures)
				}
			})
		}
	}
}

// A list at its end leaves the rest of the way to the page around it, as headless.
func TestTargetRevealGoesOnToTheScrollViewAround(t *testing.T) {
	app := farApp(t)
	surface := revealSurface{scroll: func(at, d driver.Point) {
		v := app.Find("id:page")
		if list := app.Find("id:list"); list.Bounds().Contains(at) && list.clamp(driver.Point{Y: list.Offset.Y + d.Y}) != list.Offset {
			v = list
		}
		app.scrollView(v, v.clamp(driver.Point{Y: v.Offset.Y + d.Y}))
	}}
	if at := (&target{a: app, surface: surface}).reveal(app.Find("id:row")); at.Y < 0 || at.Y >= 400 || app.Find("id:page").Offset.Y == 0 {
		t.Errorf("the row's middle is at %v with the page at %v", at, app.Find("id:page").Offset)
	}
}

// A step fails where a scroll view stops short of its view, and says which and how far (#5173).
func TestTargetScrollThatStopsShortFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		move func(offset, d driver.Points) driver.Points
		want []string
		most int
	}{
		{"never moves", func(at, _ driver.Points) driver.Points { return at }, []string{"which is at 0 of 12240", "the last 3 gestures did not move it"}, 3},
		{"stops", func(at, d driver.Points) driver.Points { return min(at+d, 5000) }, []string{"which is at 5000 of 12240", "the last 3 gestures did not move it"}, 25},
		{"swings", func(at, d driver.Points) driver.Points { return 100 - at }, []string{"gestures did not bring it there"}, 400},
	} {
		for step, left := range map[string][2]string{
			// The middle of the view for a reveal, its far edge for ScrollIntoView.
			"reveal": {"12220", "7220"}, "scrollIntoView": {"12240", "7240"},
		} {
			t.Run(tc.name+"/"+step, func(t *testing.T) {
				gestures := 0
				log := fails(t, func(t testing.TB) {
					app := farApp(t)
					app.stepName = "press(id:bottom)"
					tg := &target{a: app, surface: revealSurface{scroll: func(_, d driver.Point) {
						gestures++
						page := app.Find("id:page")
						app.scrollView(page, driver.Point{Y: tc.move(page.Offset.Y, d.Y)})
					}}}
					if step == "reveal" {
						tg.reveal(app.Find("id:bottom"))
					} else {
						tg.scrollIntoView(app.Find("id:bottom"), app.Find("id:page"))
					}
				})
				want := append([]string{"press(id:bottom): cannot scroll view id=bottom into view", "below the viewport of scroll id=page"}, tc.want...)
				switch tc.name {
				case "never moves":
					want = append(want, left[0]+" points below")
				case "stops":
					want = append(want, left[1]+" points below")
				}
				for _, w := range want {
					if !strings.Contains(log, w) {
						t.Errorf("the failure lacks %q:\n%s", w, log)
					}
				}
				if gestures > tc.most {
					t.Errorf("%d gestures, want at most %d", gestures, tc.most)
				}
			})
		}
	}
}

// What a modal inside a page shows is not in the page's viewport, so revealing it leaves the page alone.
func TestTargetRevealInAModalLeavesThePage(t *testing.T) {
	app := Start(t, func(*core.Scope) core.Node {
		return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(100)}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(1000)}},
			core.Modal{Children: []core.Node{core.View{TestID: "ok", Style: core.Style{Position: core.Absolute, Top: core.Pt(300), Width: core.Pt(80), Height: core.Pt(40)}}}},
		}}
	}, Size(300, 400))
	(&target{a: app, surface: revealSurface{scroll: func(at, d driver.Point) { t.Fatalf("scrolled at %v by %v", at, d) }}}).reveal(app.Find("id:ok"))
}

// A point that a scroll view shows where a transform draws it needs no scrolling, though the view's layout is elsewhere (#7101).
func TestTargetRevealInATurnedScrollView(t *testing.T) {
	for name, transform := range map[string]core.Transform{"turned": {Rotate: 90}, "scaled": {Scale: 2}} {
		t.Run(name, func(t *testing.T) {
			app := Start(t, func(*core.Scope) core.Node {
				return core.Scroll{Style: core.Style{Position: core.Absolute, Left: core.Pt(180), Top: core.Pt(130), Width: core.Pt(120), Height: core.Pt(100), Transform: transform}, Children: []core.Node{
					core.View{TestID: "row", Style: core.Style{Height: core.Pt(20)}},
					core.View{Style: core.Style{Height: core.Pt(800)}},
				}}
			}, Size(500, 400))
			row := app.Find("id:row")
			want := row.pagePoint(driver.Point{X: 4, Y: 10})
			tg := &target{a: app, surface: revealSurface{scroll: func(at, d driver.Point) { t.Fatalf("scrolled at %v by %v", at, d) }}}
			if at := tg.revealPoint(row, func() driver.Point { return row.pagePoint(driver.Point{X: 4, Y: 10}) }); at != want {
				t.Errorf("the point is at %v, want %v", at, want)
			}
		})
	}
}

// tapSurface scrolls as revealSurface does, and records where presses land.
type tapSurface struct {
	revealSurface
	pressed *driver.Point
}

func (tapSurface) Sync() {}

func (s tapSurface) Press(at driver.Point, _ time.Duration, _ driver.Modifiers) error {
	*s.pressed = at
	return nil
}

// A press at a point scrolls that point into view, not only the view it is in, and one off a phone's screen fails rather than press nothing (#6739).
func TestTargetPressAtAPointOutOfSight(t *testing.T) {
	if onTarget() {
		t.Skip("stands in for the platform")
	}
	start := func(t testing.TB) (*App, *driver.Point) {
		app := Start(t, func(*core.Scope) core.Node {
			return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
				core.View{TestID: "tall", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(500), Height: core.Pt(2000), FlexShrink: core.NoShrink}},
			}}
		}, Size(300, 400))
		at := &driver.Point{X: -1, Y: -1}
		app.target = &target{a: app, surface: tapSurface{pressed: at, revealSurface: revealSurface{scroll: func(_, d driver.Point) {
			page := app.Find("id:page")
			app.scrollView(page, page.clamp(driver.Point{Y: page.Offset.Y + d.Y}))
		}}}}
		return app, at
	}
	app, at := start(t)
	app.PressAt("id:tall", core.Point{X: 20, Y: 1500})
	offset := app.Find("id:page").Offset.Y
	app.target = nil
	if want := (driver.Point{X: 20, Y: 1500 - offset}); *at != want || at.Y < 0 || at.Y >= 400 {
		t.Errorf("pressed at %v with the page at %v, want %v", *at, offset, want)
	}
	log := fails(t, func(t testing.TB) {
		app, _ := start(t)
		defer func() { app.target = nil }()
		app.PressAt("id:tall", core.Point{X: 450, Y: 20})
	})
	if want := "the point is 150 points right of the 300 by 400 points of the screen"; !strings.Contains(log, want) {
		t.Errorf("the failure lacks %q:\n%s", want, log)
	}
}
