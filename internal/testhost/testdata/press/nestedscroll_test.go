package press_test

import (
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNestedScrollDragOwnership(t *testing.T) {
	if nsgotest.Target() != "ios_simulator" {
		t.Skip("requires UIKit with simulator touch input")
	}
	const width, height = 240, 180
	const swipe = width * 0.7
	for _, tc := range []struct {
		name       string
		zoom       float32 // zero is a non-zoomable horizontal child, below one is content that starts zoomed out to fit
		childX, dx core.Points
		pages      bool
	}{
		{name: "unzoomed", zoom: 1, dx: -swipe, pages: true},
		{name: "zoomed out to fit", zoom: 0.25, dx: -swipe, pages: true},
		{name: "zoomed left edge", zoom: 2, dx: swipe, pages: true},
		{name: "zoomed right edge", zoom: 2, childX: width, dx: -swipe, pages: true},
		{name: "zoomed room toward the drag", zoom: 2, childX: width / 4, dx: -swipe},
		{name: "ordinary child at edge", childX: width, dx: -swipe, pages: true},
		{name: "ordinary child with room", dx: -swipe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pager, child core.Ref
			var pagerStarts, childStarts atomic.Int32
			page := core.Style{Width: core.Pt(width), Height: core.Pt(height), FlexShrink: core.NoShrink}
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				inner := core.Scroll{
					Ref: &child, TestID: "child", Style: page,
					OnScrollDragStart: func(core.ScrollEvent) { childStarts.Add(1) },
				}
				content := page
				switch {
				case tc.zoom == 0:
					inner.Horizontal = true
					content.Width = core.Pt(2 * width)
				case tc.zoom < 1:
					inner.MinZoomScale, inner.MaxZoomScale, inner.ZoomScale = tc.zoom, 4, tc.zoom
					inner.CenterContent = true
					content.Width, content.Height = core.Pt(width/core.Points(tc.zoom)), core.Pt(height/2/core.Points(tc.zoom))
				default:
					inner.MinZoomScale, inner.MaxZoomScale = 1, 4
				}
				inner.Children = []core.Node{core.View{Style: content}}
				return core.Scroll{
					Ref: &pager, TestID: "pager", Style: page, Horizontal: true,
					Behavior:          core.ScrollBehavior{Paging: true},
					OnScrollDragStart: func(core.ScrollEvent) { pagerStarts.Add(1) },
					Children:          []core.Node{core.View{Style: page}, inner, core.View{Style: page}},
				}
			}, nsgotest.Size(width, height))
			if tc.zoom > 1 {
				app.Post(func() { child.ZoomTo(tc.zoom, nil, false) })
				app.WaitUntil(time.Second, func() bool { return app.FindMounted("id:child").ZoomScale == tc.zoom })
			}
			app.Post(func() {
				pager.ScrollTo(core.Point{X: width}, false)
				child.ScrollTo(core.Point{X: tc.childX}, false)
			})
			at := func(id string, x core.Points) bool {
				return math.Abs(float64(app.FindMounted(id).Offset.X-x)) < 0.5
			}
			app.WaitUntil(time.Second, func() bool { return at("id:pager", width) && at("id:child", tc.childX) })

			// Begin over the middle page, clear of the handle and screen edges,
			// and travel more than half a page so UIKit settles to the next one.
			start := core.Point{X: width * 0.85, Y: height / 2}
			wantPage := core.Points(2 * width)
			if tc.dx > 0 {
				start.X = width * 0.15
				wantPage = 0
			}
			app.DragAt("id:pager", start, core.Point{X: tc.dx})
			if tc.pages {
				if p, c := pagerStarts.Load(), childStarts.Load(); p != 1 || c != 0 {
					t.Fatalf("drag starts: pager %d, child %d; want only pager", p, c)
				}
				app.WaitUntil(time.Second, func() bool { return at("id:pager", wantPage) })
				if !at("id:child", tc.childX) {
					t.Fatal("child moved while the pager took the drag")
				}
				return
			}
			if p, c := pagerStarts.Load(), childStarts.Load(); p != 0 || c != 1 {
				t.Fatalf("drag starts: pager %d, child %d; want only child", p, c)
			}
			if x := app.Find("id:child").Offset.X; x <= tc.childX+20 || !at("id:pager", width) {
				t.Fatalf("drag did not stay with the child: pager offset %g, child offset %g from %g", app.Find("id:pager").Offset.X, x, tc.childX)
			}
		})
	}

	t.Run("orthogonal horizontal in vertical list", func(t *testing.T) {
		var listRef, fitRef, wideRef core.Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return core.List{
				Ref:           &listRef,
				TestID:        "list",
				Style:         core.Style{Width: core.Pt(width), Height: core.Pt(height)},
				EstimatedSize: 80,
				Count:         func() int { return 12 },
				RowType: func(i int) any {
					if i <= 1 {
						return i
					}
					return "row"
				},
				Row: func(_ *core.Scope, row core.ListRow) core.Node {
					switch row.Index() {
					case 0:
						return core.Scroll{
							Ref:        &fitRef,
							TestID:     "horiz-fit",
							Horizontal: true,
							Style:      core.Style{Width: core.Pt(width), Height: core.Pt(70)},
							Children:   []core.Node{core.View{Style: core.Style{Width: core.Pt(120), Height: core.Pt(70)}}},
						}
					case 1:
						return core.Scroll{
							Ref:        &wideRef,
							TestID:     "horiz-wide",
							Horizontal: true,
							Style:      core.Style{Width: core.Pt(width), Height: core.Pt(70)},
							Children:   []core.Node{core.View{Style: core.Style{Width: core.Pt(3 * width), Height: core.Pt(70)}}},
						}
					default:
						return core.View{Style: core.Style{Width: core.Pt(width), Height: core.Pt(80)}}
					}
				},
			}
		}, nsgotest.Size(width, height))

		reset := func() {
			app.Post(func() {
				listRef.ScrollTo(core.Point{}, false)
				fitRef.ScrollTo(core.Point{}, false)
				wideRef.ScrollTo(core.Point{}, false)
			})
			app.WaitUntil(time.Second, func() bool {
				return math.Abs(float64(app.FindMounted("id:list").Offset.Y)) < 0.5 &&
					math.Abs(float64(app.FindMounted("id:horiz-wide").Offset.X)) < 0.5
			})
		}

		// Pure vertical and slightly diagonal vertical drags over both fitting and
		// overflowing horizontal inner scroll views must scroll the outer vertical List.
		for _, target := range []string{"id:horiz-fit", "id:horiz-wide"} {
			for _, delta := range []core.Point{{Y: -110}, {X: 8, Y: -110}} {
				reset()
				app.DragAt(target, core.Point{X: width / 2, Y: 35}, delta)
				if y := app.FindMounted("id:list").Offset.Y; y < 40 {
					t.Fatalf("drag %v on %s moved outer list only to %g", delta, target, y)
				}
			}
		}

		// Predominantly horizontal drag on the overflowing inner horizontal Scroll
		// scrolls it horizontally without moving the outer vertical List.
		reset()
		app.DragAt("id:horiz-wide", core.Point{X: width * 0.8, Y: 35}, core.Point{X: -120, Y: -6})
		if x := app.FindMounted("id:horiz-wide").Offset.X; x < 40 {
			t.Fatalf("horizontal drag on horiz-wide moved only to %g", x)
		}
		if y := app.FindMounted("id:list").Offset.Y; math.Abs(float64(y)) > 1 {
			t.Fatalf("horizontal drag on horiz-wide moved outer list to %g", y)
		}
	})
}
