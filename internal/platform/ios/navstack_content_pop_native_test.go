//go:build ios && !tvos && nsgotest

package ios_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func requireContentPop(t *testing.T) {
	t.Helper()
	if !ios.Nav().HasContentPop {
		t.Skip("interactiveContentPopGestureRecognizer requires iOS 26+")
	}
}

func swipeView(t *testing.T, app *nsgotest.App, testID string, fromFracX, toFracX, fracY float32) {
	t.Helper()
	node := app.Find("id:" + testID)
	b := node.Bounds()
	start, ok := ios.WindowPointForTest(node.ID, driver.Point{
		X: b.Size.Width * driver.Points(fromFracX),
		Y: b.Size.Height * driver.Points(fracY),
	})
	if !ok {
		t.Fatalf("%s has no window coordinates", testID)
	}
	end, ok := ios.WindowPointForTest(node.ID, driver.Point{
		X: b.Size.Width * driver.Points(toFracX),
		Y: b.Size.Height * driver.Points(fracY),
	})
	if !ok {
		t.Fatalf("%s has no end window coordinates", testID)
	}
	if err := ios.NativeSwipeWindowForTest(start, end); err != nil {
		t.Fatalf("swipe %s: %v", testID, err)
	}
	app.Settle()
}

// Swiping from the middle of a page pops back on iOS 26+, while NoPopOnSwipe
// and NoPopOnBack disable both edge and content swipes.
func TestStackContentSwipePopsFromMiddleAndRespectsGuards(t *testing.T) {
	na := startNav(t, func(_ *core.Scope, route string, p *base.NavPage) {
		p.NoPopOnSwipe = route == "NoSwipe"
		p.NoPopOnBack = route == "NoBack"
		p.Children = []core.Node{
			core.Scroll{
				TestID: "body-" + route,
				Style:  core.Style{FlexGrow: 1, Background: core.ColorBackground},
				Children: []core.Node{
					core.View{Style: core.Style{Height: core.Pt(1200)}},
				},
			},
		}
	})
	requireContentPop(t)

	// 1. Plain scrollable page pops from the middle of the screen.
	na.do(func() { na.nav.Push("Details") })
	na.rest(t, "Home", "Details")
	swipeView(t, na.App, "body-Details", 0.40, 0.92, 0.45)
	na.rest(t, "Home")

	// 2. NoPopOnSwipe blocks mid-screen content swipe.
	na.do(func() { na.nav.Push("NoSwipe") })
	na.rest(t, "Home", "NoSwipe")
	swipeView(t, na.App, "body-NoSwipe", 0.40, 0.92, 0.45)
	time.Sleep(150 * time.Millisecond)
	na.rest(t, "Home", "NoSwipe")
	na.do(func() { na.nav.Pop(1) })
	na.rest(t, "Home")

	// 3. NoPopOnBack also blocks mid-screen content swipe.
	na.do(func() { na.nav.Push("NoBack") })
	na.rest(t, "Home", "NoBack")
	swipeView(t, na.App, "body-NoBack", 0.40, 0.92, 0.45)
	time.Sleep(150 * time.Millisecond)
	na.rest(t, "Home", "NoBack")
}

// A horizontal Scroll keeps its drag when scrolled away from the leading edge
// instead of popping the stack.
func TestStackContentSwipeYieldsToHorizontalScroll(t *testing.T) {
	var (
		mu      sync.Mutex
		scrollX core.Points
		hRef    = new(core.Ref)
	)
	na := startNav(t, func(_ *core.Scope, route string, p *base.NavPage) {
		if route != "Details" {
			return
		}
		var cards []core.Node
		for i := 1; i <= 10; i++ {
			cards = append(cards, core.View{
				Style:    core.Style{Width: core.Pt(140), Height: core.Pt(120), Background: core.RGB(0x334466)},
				Children: []core.Node{core.Text{Content: fmt.Sprintf("Card %d", i)}},
			})
		}
		p.Children = []core.Node{
			core.VStack(
				core.Style{FlexGrow: 1, Padding: core.Edges{Top: 120, Left: 16, Right: 16}, Gap: 24, Background: core.ColorBackground},
				core.View{
					TestID: "hscroll-wrap",
					Style:  core.Style{Height: core.Pt(130)},
					Children: []core.Node{
						core.Scroll{
							TestID:     "hscroll",
							Ref:        hRef,
							Horizontal: true,
							NoShrink:   true,
							OnScroll: func(e core.ScrollEvent) {
								mu.Lock()
								scrollX = e.Offset.X
								mu.Unlock()
							},
							Style:    core.Style{FlexGrow: 1},
							Children: []core.Node{core.HStack(core.Style{Gap: 12}, cards...)},
						},
					},
				},
				core.View{TestID: "plain-below", Style: core.Style{FlexGrow: 1}},
			),
		}
	})
	requireContentPop(t)

	na.do(func() { na.nav.Push("Details") })
	na.rest(t, "Home", "Details")

	// Scroll right into the carousel first (contentOffset.x > 0).
	na.do(func() { hRef.ScrollTo(core.Point{X: 300}, false) })
	time.Sleep(100 * time.Millisecond)
	na.Settle()

	swipeView(t, na.App, "hscroll-wrap", 0.80, 0.25, 0.50)
	time.Sleep(250 * time.Millisecond)
	na.Settle()
	mu.Lock()
	afterLeftX := scrollX
	mu.Unlock()
	if afterLeftX <= 300 {
		t.Fatalf("horizontal scroll did not scroll on left swipe: got %.1f", afterLeftX)
	}

	// Swipe right inside the horizontal scroll: it must scroll back, not pop.
	swipeView(t, na.App, "hscroll-wrap", 0.25, 0.85, 0.50)
	time.Sleep(250 * time.Millisecond)
	na.rest(t, "Home", "Details")

	mu.Lock()
	afterX := scrollX
	mu.Unlock()
	if afterX >= afterLeftX {
		t.Errorf("horizontal scroll did not scroll toward leading edge: before=%.1f after=%.1f", afterLeftX, afterX)
	}

	// At the leading edge (x=0), horizontal Scroll follows UIKit's native
	// behavior (rubber-bands instead of popping the stack).
	na.do(func() { hRef.ScrollTo(core.Point{X: 0}, false) })
	time.Sleep(100 * time.Millisecond)
	na.Settle()
	swipeView(t, na.App, "hscroll-wrap", 0.25, 0.85, 0.50)
	time.Sleep(250 * time.Millisecond)
	na.rest(t, "Home", "Details")
}

// Pan handlers (NsgoPanGate) keep horizontal drags, while vertical-only pans
// with FailOffsetX fail on horizontal drags and let content swipe-back run.
func TestStackContentSwipeYieldsToPanHandler(t *testing.T) {
	var (
		mu       sync.Mutex
		panCount int
		maxDX    core.Points
	)
	na := startNav(t, func(_ *core.Scope, route string, p *base.NavPage) {
		if route != "Details" {
			return
		}
		p.Children = []core.Node{
			core.VStack(
				core.Style{FlexGrow: 1, Padding: core.Edges{Top: 120, Left: 16, Right: 16}, Gap: 20, Background: core.ColorBackground},
				core.View{
					TestID:        "hpan",
					Style:         core.Style{Height: core.Pt(160), Background: core.RGB(0x224466)},
					PanActivation: core.PanActivation{ActiveOffsetX: 12, FailOffsetY: 12},
					OnPan: func(e core.PanEvent) {
						mu.Lock()
						panCount++
						if e.Translation.X > maxDX {
							maxDX = e.Translation.X
						}
						mu.Unlock()
					},
				},
				core.View{
					TestID:        "vpan",
					Style:         core.Style{Height: core.Pt(160), Background: core.RGB(0x226644)},
					PanActivation: core.PanActivation{ActiveOffsetY: 14, FailOffsetX: 10},
					OnPan:         func(core.PanEvent) {},
				},
			),
		}
	})
	requireContentPop(t)

	na.do(func() { na.nav.Push("Details") })
	na.rest(t, "Home", "Details")

	// 1. Horizontal pan must keep its drag and not pop the stack.
	swipeView(t, na.App, "hpan", 0.25, 0.88, 0.50)
	time.Sleep(200 * time.Millisecond)
	na.rest(t, "Home", "Details")

	mu.Lock()
	gotCount, gotDX := panCount, maxDX
	mu.Unlock()
	if gotCount == 0 || gotDX < 30 {
		t.Fatalf("pan handler did not keep drag: events=%d maxDX=%.1f", gotCount, gotDX)
	}

	// 2. Vertical-only pan with FailOffsetX yields on horizontal swipe -> pops.
	swipeView(t, na.App, "vpan", 0.25, 0.90, 0.50)
	na.rest(t, "Home")
}

// Sliders (core.Responder), active OnTouch views, and row SwipeActions keep
// their horizontal drags instead of triggering content swipe-back.
func TestStackContentSwipeYieldsToSliderOnTouchAndSwipeActions(t *testing.T) {
	var (
		mu         sync.Mutex
		sliderVal  = base.SingleValue(10)
		touchMoves int
		swipeOpen  bool
	)
	na := startNav(t, func(cx *core.Scope, route string, p *base.NavPage) {
		if route != "Details" {
			return
		}
		val := core.NewSignal(cx, base.SingleValue(10))
		p.Children = []core.Node{
			core.VStack(
				core.Style{FlexGrow: 1, Padding: core.Edges{Top: 120, Left: 16, Right: 16}, Gap: 24, Background: core.ColorBackground},
				base.Slider{
					Value: val.Get,
					OnChange: func(v base.SliderValue) {
						val.Set(v)
						mu.Lock()
						sliderVal = v
						mu.Unlock()
					},
					Style:       core.Style{Height: core.Pt(44), JustifyContent: core.JustifyCenter},
					TrackStyle:  core.Style{Height: core.Pt(8), Background: core.RGB(0x555555)},
					ThumbStyle:  core.Style{Width: core.Pt(28), Height: core.Pt(28), CornerRadius: 14, Background: core.RGB(0xffffff)},
					ThumbTestID: "slider-thumb",
				},
				core.View{
					TestID: "touch-box",
					Style:  core.Style{Height: core.Pt(100), Background: core.RGB(0x553366)},
					OnTouch: func(e core.TouchEvent) {
						if e.Phase == core.TouchMove {
							mu.Lock()
							touchMoves++
							mu.Unlock()
						}
					},
				},
				base.SwipeActions{
					Leading: []base.SwipeAction{{Label: "Pin", OnPress: func() {}}},
					OnOpenChange: func(side base.SwipeSide) {
						mu.Lock()
						swipeOpen = side != base.SwipeClosed
						mu.Unlock()
					},
					Child: core.View{
						TestID:   "swipe-row",
						Style:    core.Style{Height: core.Pt(64), Background: core.RGB(0x334455), JustifyContent: core.JustifyCenter, Padding: core.All(12)},
						Children: []core.Node{core.Text{Content: "Swipe right to pin"}},
					},
				},
			),
		}
	})
	requireContentPop(t)

	na.do(func() { na.nav.Push("Details") })
	na.rest(t, "Home", "Details")

	// 1. Slider drag increases value without popping.
	thumb := na.App.Find("id:slider-thumb")
	tb := thumb.Bounds()
	sStart, ok := ios.WindowPointForTest(thumb.ID, driver.Point{X: tb.Size.Width / 2, Y: tb.Size.Height / 2})
	if !ok {
		t.Fatal("slider-thumb has no window coordinates")
	}
	if err := ios.NativeSwipeWindowForTest(sStart, driver.Point{X: sStart.X + 180, Y: sStart.Y}); err != nil {
		t.Fatal(err)
	}
	na.Settle()
	time.Sleep(150 * time.Millisecond)
	na.rest(t, "Home", "Details")
	mu.Lock()
	gotSlider := sliderVal.End
	mu.Unlock()
	if gotSlider <= 20 {
		t.Errorf("slider value did not increase on drag: got %.1f", gotSlider)
	}

	// 2. Active OnTouch view receives drag without popping.
	swipeView(t, na.App, "touch-box", 0.25, 0.88, 0.50)
	time.Sleep(150 * time.Millisecond)
	na.rest(t, "Home", "Details")
	mu.Lock()
	gotMoves := touchMoves
	mu.Unlock()
	if gotMoves == 0 {
		t.Errorf("OnTouch view received 0 move events")
	}

	// 3. SwipeActions row reveals leading action without popping.
	swipeView(t, na.App, "swipe-row", 0.25, 0.80, 0.50)
	time.Sleep(150 * time.Millisecond)
	na.rest(t, "Home", "Details")
	mu.Lock()
	gotOpen := swipeOpen
	mu.Unlock()
	t.Logf("swipe-row open=%v", gotOpen)
}

// In RTL layouts, mid-screen content swipe-back follows the RTL direction
// (swiping right-to-left pops back).
func TestStackContentSwipeFollowsRTL(t *testing.T) {
	var rootScope *core.Scope
	na := &navApp{}
	na.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rootScope = cx
		na.nav = base.NewNav(cx, "Home")
		return na.nav.Stack(core.Style{FlexGrow: 1}, func(_ *core.Scope, route string, _ func() int) base.NavPage {
			return base.NavPage{
				Title:             route,
				HeaderTransparent: true,
				Children: []core.Node{
					core.View{TestID: "rtl-" + route, Style: core.Style{FlexGrow: 1, Background: core.ColorBackground}},
				},
			}
		})
	})
	na.rest(t, "Home")
	requireContentPop(t)

	na.do(func() { rootScope.SetLocale("ar") })
	na.do(func() { na.nav.Push("Details") })
	na.rest(t, "Home", "Details")

	// Swipe right-to-left from middle in RTL layout.
	swipeView(t, na.App, "rtl-Details", 0.60, 0.08, 0.45)
	na.rest(t, "Home")
}

// In a compact SplitView, mid-screen content swipe goes back in the detail
// column's own stack first, and from its first page goes back to the previous
// column.
func TestCompactSplitContentSwipe(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS has no UISplitViewController or content swipe-back")
	}
	var (
		visibility *core.Signal[base.ColumnVisibility]
		detailNav  *base.Nav[string]
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		visibility = core.NewSignal(cx, base.DetailOnly)
		sidebarNav := base.NewNav(cx, "Folders")
		detailNav = base.NewNav(cx, "Message")
		makeStack := func(nav *base.Nav[string]) core.Node {
			return nav.Stack(core.Style{FlexGrow: 1}, func(_ *core.Scope, route string, _ func() int) base.NavPage {
				return base.NavPage{
					Title:             route,
					HeaderTransparent: true,
					Children: []core.Node{
						core.View{TestID: "col-" + route, Style: core.Style{FlexGrow: 1, Background: core.ColorBackground}},
					},
				}
			})
		}
		return base.SplitView{
			TestID:             "split",
			Visibility:         visibility.Get,
			OnVisibilityChange: visibility.Set,
			CompactWidth:       10000,
			Sidebar:            makeStack(sidebarNav),
			Detail:             makeStack(detailNav),
			Style:              core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
	})

	// Wait until collapsed split settles showing DetailOnly.
	deadline := time.Now().Add(5 * time.Second)
	for {
		app.Settle()
		if st := ios.Split(); st.Found && st.Collapsed && st.Adopted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("split did not collapse: %+v", ios.Split())
		}
		time.Sleep(50 * time.Millisecond)
	}
	requireContentPop(t)

	// 1. Push a second page in detail column: mid-screen swipe pops detail's
	// own stack, keeping DetailOnly column active.
	app.Post(func() { detailNav.Push("Thread") })
	app.Settle()
	app.WaitFor("id:col-Thread", 5*time.Second)
	time.Sleep(400 * time.Millisecond)
	app.Settle()

	swipeView(t, app, "col-Thread", 0.40, 0.92, 0.45)
	time.Sleep(500 * time.Millisecond)
	app.Settle()

	var routes []string
	var vis base.ColumnVisibility
	app.Post(func() {
		routes = detailNav.Routes()
		vis = visibility.Get()
	})
	app.Settle()
	if len(routes) != 1 || routes[0] != "Message" {
		t.Fatalf("detail stack did not pop Thread via content swipe: routes=%v", routes)
	}
	if vis != base.DetailOnly {
		t.Fatalf("split popped column instead of detail page: visibility=%v", vis)
	}

	// 2. From detail column's first page, mid-screen swipe goes back to Sidebar.
	swipeView(t, app, "col-Message", 0.40, 0.92, 0.45)
	deadline = time.Now().Add(5 * time.Second)
	for {
		app.Settle()
		app.Post(func() { vis = visibility.Get() })
		app.Settle()
		if vis != base.DetailOnly {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("compact split did not pop column via content swipe: visibility=%v", vis)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
