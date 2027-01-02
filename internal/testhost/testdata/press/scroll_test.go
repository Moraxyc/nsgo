package press_test

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// The same point distance must reach a wheel handler and a native scroll view, including in a browser with an emulated high-density display.
func TestTouchpadScrollUsesPointDistances(t *testing.T) {
	desktopPointer(t)
	var moved core.Point
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Gap: 20}, Children: []core.Node{
			core.View{TestID: "wheel", Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)},
				OnWheel: func(e core.WheelEvent) bool { moved.X += e.Delta.X; moved.Y += e.Delta.Y; return true }},
			core.Scroll{TestID: "scroll", Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)},
				Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(1000)}}}},
		}}
	}, nsgotest.Size(300, 300))
	app.TouchpadScroll("wheel", core.Point{}, core.Point{X: 40, Y: 60})
	if math.Abs(float64(moved.X-40)) > 1 || math.Abs(float64(moved.Y-60)) > 1 {
		t.Fatalf("wheel handler moved %v, want {40 60}", moved)
	}
	app.Scroll("scroll", 80)
	if got := app.Find("scroll").Offset.Y; math.Abs(float64(got-80)) > 1 {
		t.Fatalf("native scroll offset = %v, want 80", got)
	}
}

// The finger that scrolls goes down on the row in the middle of the list, which a scroll by less than the touch slop would press.
func TestShortScrollPressesNothing(t *testing.T) {
	pressed := -1
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		rows := make([]core.Node, 30)
		for i := range rows {
			rows[i] = core.View{TestID: fmt.Sprintf("row-%d", i), Style: core.Style{Height: core.Pt(40)}, OnPress: func(core.PressEvent) { pressed = i }}
		}
		return core.Scroll{TestID: "list", Style: core.Style{Width: core.Pt(200), Height: core.Pt(237)}, Children: rows}
	}, nsgotest.Size(300, 300))
	app.ScrollIntoView("id:row-5")
	if row, list := app.Find("id:row-5").Bounds(), app.Find("id:list").Bounds(); row.Origin.Y+row.Size.Height > list.Origin.Y+list.Size.Height+1 {
		t.Errorf("row %+v is still cut by the list %+v", row, list)
	}
	app.Scroll("id:list", 2)
	if pressed != -1 {
		t.Errorf("scrolling pressed row %d", pressed)
	}
	app.Press("id:row-4")
	if pressed != 4 {
		t.Errorf("a press on row 4 reached row %d", pressed)
	}
}

// A mouse wheel step must reach OnWheel with Precise == false on desktop and web targets, and skip on targets without a mouse.
func TestMouseWheelDeliversNonPreciseEvent(t *testing.T) {
	var events []core.WheelEvent
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{
			Style: core.Style{Padding: core.All(20)},
			Children: []core.Node{
				core.View{
					TestID: "stage",
					Style:  core.Style{Width: core.Pt(200), Height: core.Pt(120)},
					OnWheel: func(e core.WheelEvent) bool {
						events = append(events, e)
						return true
					},
				},
			},
		}
	}, nsgotest.Size(300, 240))

	app.Wheel("id:stage", core.Point{Y: -120}, core.Modifiers{})
	if len(events) == 0 {
		t.Fatal("vertical wheel down delivered no events")
	}
	var sumY core.Points
	for _, e := range events {
		if e.Touchpad {
			t.Fatalf("vertical wheel down reported Touchpad=true: %+v", e)
		}
		if e.Phase != core.GestureChanged {
			t.Fatalf("vertical wheel down phase = %v, want GestureChanged", e.Phase)
		}
		if math.Abs(float64(e.Position.X-100)) > 2 || math.Abs(float64(e.Position.Y-60)) > 2 {
			t.Fatalf("vertical wheel down position = %v, want ~{100 60}", e.Position)
		}
		sumY += e.Delta.Y
	}
	if sumY >= 0 {
		t.Fatalf("vertical wheel down delta Y = %v, want < 0", sumY)
	}

	events = nil
	app.Wheel("id:stage", core.Point{Y: 120}, core.Modifiers{})
	if len(events) == 0 {
		t.Fatal("vertical wheel up delivered no events")
	}
	sumY = 0
	for _, e := range events {
		if e.Touchpad {
			t.Fatalf("vertical wheel up reported Touchpad=true: %+v", e)
		}
		sumY += e.Delta.Y
	}
	if sumY <= 0 {
		t.Fatalf("vertical wheel up delta Y = %v, want > 0", sumY)
	}

	events = nil
	app.Wheel("id:stage", core.Point{X: -120}, core.Modifiers{})
	if len(events) == 0 {
		t.Fatal("horizontal wheel delivered no events")
	}
	var sumX core.Points
	for _, e := range events {
		if e.Touchpad {
			t.Fatalf("horizontal wheel reported Touchpad=true: %+v", e)
		}
		sumX += e.Delta.X
	}
	if sumX >= 0 {
		t.Fatalf("horizontal wheel delta X = %v, want < 0", sumX)
	}

	events = nil
	app.Wheel("id:stage", core.Point{Y: -120}, core.Modifiers{Control: true})
	if len(events) == 0 {
		t.Fatal("Control+wheel delivered no events")
	}
	for _, e := range events {
		if e.Touchpad {
			t.Fatalf("Control+wheel reported Touchpad=true: %+v", e)
		}
		if !e.Modifiers.Control {
			t.Fatalf("Control+wheel missing Control modifier: %+v", e)
		}
		if e.Delta.Y >= 0 {
			t.Fatalf("Control+wheel delta Y = %v, want < 0", e.Delta.Y)
		}
	}
}

func TestScrollIntoViewPageAndPress(t *testing.T) {
	var pressed int
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Scroll{
			TestID: "page",
			Style:  core.Style{FlexGrow: 1},
			Children: []core.Node{
				core.View{TestID: "top-item", Style: core.Style{Height: core.Pt(40)}},
				core.View{Style: core.Style{Height: core.Pt(2400)}},
				core.View{
					TestID:  "bottom-button",
					Style:   core.Style{Height: core.Pt(44)},
					OnPress: func(core.PressEvent) { pressed++ },
					Children: []core.Node{
						core.Text{Content: "Confirm"},
					},
				},
				core.View{Style: core.Style{Height: core.Pt(60)}},
			},
		}
	}, nsgotest.Size(320, 400))

	app.ScrollIntoView("id:bottom-button")
	page := app.Find("id:page").WindowFrame()
	btn := app.Find("id:bottom-button").WindowFrame()
	if btn.Origin.Y < page.Origin.Y-1 || btn.Origin.Y+btn.Size.Height > page.Origin.Y+page.Size.Height+1 {
		t.Fatalf("bottom-button WindowFrame %+v not visible inside page %+v", btn, page)
	}
	app.Press("id:bottom-button")
	if pressed != 1 {
		t.Fatalf("pressed = %d, want 1", pressed)
	}
}

// Bringing a view into sight takes as many gestures as it is far, more than 30 here, before the step acts on it (#5173).
func TestStepsReachAViewFarDown(t *testing.T) {
	for _, step := range []string{"press", "scroll into view"} {
		t.Run(step, func(t *testing.T) {
			presses := 0
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(300)}, Children: []core.Node{
					core.View{Style: core.Style{Height: core.Pt(7700)}},
					core.View{TestID: "bottom", Style: core.Style{Height: core.Pt(40)}, OnPress: func(core.PressEvent) { presses++ },
						Children: []core.Node{core.Text{Content: "Save"}}},
				}}
			}, nsgotest.Size(300, 300))
			if step == "press" {
				app.Press("id:bottom")
				if presses != 1 {
					t.Fatalf("presses = %d, want 1 (page at %v)", presses, app.Find("id:page").Offset)
				}
				return
			}
			app.ScrollIntoView("id:bottom")
			page, bottom := app.Find("id:page").WindowFrame(), app.Find("id:bottom").WindowFrame()
			if bottom.Origin.Y < page.Origin.Y-1 || bottom.Origin.Y+bottom.Size.Height > page.Origin.Y+page.Size.Height+1 {
				t.Fatalf("the view is at %+v, outside the page at %+v", bottom, page)
			}
		})
	}
}

func TestScrollIntoViewNestedAndAlreadyVisible(t *testing.T) {
	scrollIntoNestedView(t, nil)
}

// Rows that take presses take the finger from the scroll view, which then loses more of a drag's start.
func TestScrollIntoViewNestedOverPressableRows(t *testing.T) {
	scrollIntoNestedView(t, func(core.PressEvent) {})
}

func scrollIntoNestedView(t *testing.T, onPress func(core.PressEvent)) {
	t.Helper()
	var outerScrolls int
	var innerPressed int
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Scroll{
			TestID:   "outer",
			Style:    core.Style{Width: core.Pt(300), Height: core.Pt(320)},
			OnScroll: func(core.ScrollEvent) { outerScrolls++ },
			Children: []core.Node{
				core.View{TestID: "top-item", Style: core.Style{Height: core.Pt(40)}},
				core.Scroll{
					TestID: "inner",
					Style:  core.Style{Width: core.Pt(260), Height: core.Pt(160), MinHeight: core.Pt(160)},
					Children: []core.Node{
						core.View{Style: core.Style{Height: core.Pt(500)}, OnPress: onPress},
						core.View{
							TestID:  "inner-bottom",
							Style:   core.Style{Height: core.Pt(40)},
							OnPress: func(core.PressEvent) { innerPressed++ },
						},
					},
				},
				core.View{Style: core.Style{Height: core.Pt(900)}},
			},
		}
	}, nsgotest.Size(320, 360))

	// A match already in view must not scroll.
	app.ScrollIntoView("id:top-item")
	if got := app.Find("id:outer").Offset.Y; got != 0 || outerScrolls != 0 {
		t.Fatalf("already-visible item scrolled outer: offset=%v events=%d", got, outerScrolls)
	}

	// Nested scroll views scroll only the innermost one enclosing the match.
	app.ScrollIntoView("id:inner-bottom")
	if got := app.Find("id:outer").Offset.Y; got != 0 || outerScrolls != 0 {
		t.Fatalf("nested ScrollIntoView moved outer: offset=%v events=%d", got, outerScrolls)
	}
	inner := app.Find("id:inner").WindowFrame()
	item := app.Find("id:inner-bottom").WindowFrame()
	if item.Origin.Y < inner.Origin.Y-1 || item.Origin.Y+item.Size.Height > inner.Origin.Y+inner.Size.Height+1 {
		t.Fatalf("inner-bottom WindowFrame %+v not visible inside inner %+v", item, inner)
	}
	app.Press("id:inner-bottom")
	if innerPressed != 1 {
		t.Fatalf("innerPressed = %d, want 1", innerPressed)
	}
}

// A far scroll reaches the end of the scroll view on macOS, where a gesture's whole-point wheel deltas must add up to the rounded total.
func TestLargeScrollReachesEnd(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("checks the macOS test surface's wheel delta rounding")
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Scroll{TestID: "scroll", Style: core.Style{Width: core.Pt(200), Height: core.Pt(200)},
			Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(500)}}}}
	}, nsgotest.Size(300, 300))
	app.Scroll("id:scroll", 100000)
	const want core.Points = 300
	if got := app.Find("id:scroll").Offset.Y; got != want {
		t.Fatalf("after scrolling 100000 points the view is at %v, want %v", got, want)
	}
}

// A wheel's notch an OnWheel declines must scroll the view around it, as though the view had no OnWheel.
func TestMouseWheelDeclinedByOnWheelScrollsThePage(t *testing.T) {
	heard := 0
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(1200)}, Children: []core.Node{
				core.View{TestID: "declines", Style: core.Style{Width: core.Pt(200), Height: core.Pt(120)},
					OnWheel: func(core.WheelEvent) bool { heard++; return false }},
			}},
		}}
	}, nsgotest.Size(300, 240))
	app.Wheel("id:declines", core.Point{Y: -120}, core.Modifiers{})
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:page").Offset.Y > 0 })
	if heard == 0 {
		t.Fatal("OnWheel was not asked about the notch")
	}
}
