//go:build ios && !tvos && nsgotest

package ios_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// navApp mounts a stack of pages titled by their routes, which page may
// change.
type navApp struct {
	*nsgotest.App
	nav *base.Nav[string]
}

func startNav(t *testing.T, page func(cx *core.Scope, route string, p *base.NavPage)) *navApp {
	na := &navApp{}
	na.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		na.nav = base.NewNav(cx, "Home")
		return na.nav.Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, route string, _ func() int) base.NavPage {
			p := base.NavPage{Title: route, HeaderTransparent: true}
			if page != nil {
				page(cx, route, &p)
			}
			return p
		})
	})
	na.rest(t, "Home")
	return na
}

// do runs change on the app's goroutine and waits for what follows.
func (na *navApp) do(change func()) {
	na.Post(change)
	na.Settle()
}

// back pops the top screen the way the user does on this platform: the
// navigation bar's back button on iOS, or the remote's back action on tvOS,
// where UINavigationBar has no back button and popViewControllerAnimated: is
// ignored in favour of menuGoesBack.
func (na *navApp) back() {
	if ios.OnTVForTest() {
		na.Back()
		return
	}
	ios.NavBack()
}

// during returns the states the stack goes through as step runs.
func during(step func()) []ios.NavState {
	stop, states := make(chan struct{}), make(chan []ios.NavState)
	go func() {
		var seen []ios.NavState
		for {
			select {
			case <-stop:
				states <- seen
				return
			default:
				seen = append(seen, ios.Nav())
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()
	step()
	close(stop)
	return <-states
}

// wait waits for the stack to be as ok says.
func (na *navApp) wait(t *testing.T, what string, ok func(ios.NavState) bool) ios.NavState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		n := ios.Nav()
		if ok(n) {
			return n
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %+v", what, n)
		}
		na.Settle()
	}
}

// rest waits for the stack to rest with controllers titled titles, the last
// one showing alone.
func (na *navApp) rest(t *testing.T, titles ...string) ios.NavState {
	t.Helper()
	top := titles[len(titles)-1]
	return na.wait(t, "the stack rests on "+top, func(n ios.NavState) bool {
		return !n.Moving && n.Gone == 0 && slices.Equal(n.Titles, titles) && slices.Equal(n.Drawn, []string{top})
	})
}

// The one bar stays where it is while screens slide under it, and a popped
// screen shows until it slid off though the core deleted it.
func TestStackKeepsItsNavigationBarInPlace(t *testing.T) {
	var ended int
	na := startNav(t, func(_ *core.Scope, route string, p *base.NavPage) {
		p.OnTransitionEnd = func(core.ScreenTransitionEvent) { ended++ }
	})
	before := ios.Nav()
	if before.Hidden || before.Frame.Size.Height < 40 {
		t.Fatalf("no navigation bar: %+v", before)
	}
	stays := func(what string, step func()) {
		t.Helper()
		slid := false
		for _, n := range during(step) {
			slid = slid || n.Moving && len(n.Drawn) == 2
			if n.Bar != before.Bar || n.Frame != before.Frame {
				t.Fatalf("%s: the bar moved from %+v to %+v", what, before, n)
			}
		}
		if !slid {
			t.Errorf("%s: both screens never showed", what)
		}
	}
	stays("a push", func() {
		na.do(func() { na.nav.Push("Details") })
		na.rest(t, "Home", "Details")
	})
	stays("the back button", func() {
		na.back()
		na.rest(t, "Home")
	})
	var got int
	na.do(func() { got = ended })
	if got != 2 {
		t.Errorf("%d transitions ended, want 2", got)
	}
}

// The core pops what the back button and its menu ask it to, and what it
// refuses stays.
func TestStackAsksTheCoreToPop(t *testing.T) {
	var dismissed []string
	na := startNav(t, func(_ *core.Scope, route string, p *base.NavPage) {
		p.NoPopOnBack = route == "Kept"
		p.OnDismiss = func() { dismissed = append(dismissed, route) }
	})
	na.do(func() { na.nav.SetRoutes("Home", "One", "Two", "Three") })
	na.rest(t, "Home", "One", "Two", "Three")
	ios.NavBackTo(1)
	na.rest(t, "Home", "One")
	var got []string
	na.do(func() { got = slices.Clone(dismissed) })
	if want := []string{"Three", "Two"}; !slices.Equal(got, want) {
		t.Errorf("dismissed %v, want %v", got, want)
	}
	na.do(func() { na.nav.Push("Kept") })
	na.rest(t, "Home", "One", "Kept")
	na.back()
	na.Settle()
	time.Sleep(100 * time.Millisecond)
	na.rest(t, "Home", "One", "Kept")
}

// UIKit rounds the corners of sliding screens, so the arriving one's color
// lies behind them until they rest.
func TestStackFillsBehindSlidingScreens(t *testing.T) {
	behindScreens(t, behindCase{fills: true})
}

// A page may draw its color in a child that covers it.
func TestStackFillsBehindScreensWithACoveringChild(t *testing.T) {
	behindScreens(t, behindCase{inner: true, fills: true})
}

// A split's columns cover the root's background with the system's.
func TestStackFillsBehindASplitsScreens(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use UISplitViewController")
	}
	behindScreens(t, behindCase{root: core.RGB(0x00c000), split: true, fills: true})
}

// A sheet shows over the root, whose background is not behind it.
func TestStackFillsBehindASheetsScreens(t *testing.T) {
	behindScreens(t, behindCase{root: core.RGB(0x00c000), sheet: true, fills: true})
}

func TestStackStaysClearBehindSeeThroughScreens(t *testing.T) {
	behindScreens(t, behindCase{clear: true})
}

func TestStackKeepsItsOwnBackgroundBehindScreens(t *testing.T) {
	behindScreens(t, behindCase{stack: core.RGB(0x00c000)})
}

func TestStackKeepsTheRootsBackgroundBehindScreens(t *testing.T) {
	behindScreens(t, behindCase{root: core.RGB(0x00c000)})
}

// behindCase is a stack in a root view, a sheet or a split's column, with the backgrounds the
// app gives them. inner draws the pages' colors in a child, clear not at
// all, and fills is whether the arriving page's shows behind the screens.
type behindCase struct {
	stack, root                       core.Color
	sheet, split, inner, clear, fills bool
}

func behindScreens(t *testing.T, c behindCase) {
	const home, details, recolored = 0x102030, 0x405060, 0x708090
	na := &navApp{}
	var color *core.Signal[core.Color]
	na.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		na.nav = base.NewNav(cx, "Home")
		color = core.NewSignal(cx, core.RGB(details))
		stack := na.nav.Stack(core.Style{FlexGrow: 1, Background: c.stack}, func(_ *core.Scope, route string, _ func() int) base.NavPage {
			p := base.NavPage{Title: route, HeaderTransparent: true}
			fill := func() core.Style {
				if route == "Home" {
					return core.Style{Background: core.RGB(home)}
				}
				return core.Style{Background: color.Get()}
			}
			switch {
			case c.inner:
				p.Children = []core.Node{core.View{Style: core.Style{FlexGrow: 1}, StyleFunc: fill}}
			case !c.clear:
				p.StyleFunc = fill
			}
			return p
		})
		switch {
		case c.sheet:
			stack = core.Modal{Presentation: core.ModalPageSheet, Children: []core.Node{stack}}
		case c.split:
			stack = base.SplitView{CompactWidth: 10000, Sidebar: stack, Detail: core.View{},
				Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		}
		return core.View{Style: core.Style{FlexGrow: 1, Background: c.root}, Children: []core.Node{stack}}
	})
	na.rest(t, "Home")
	slides := func(what string, step func(), want ...uint32) {
		t.Helper()
		var seen []uint32
		for _, n := range during(step) {
			if n.Moving && !slices.Contains(seen, n.Behind) {
				seen = append(seen, n.Behind)
			}
		}
		if !c.fills {
			want = []uint32{0}
		}
		if !slices.Equal(seen, want) {
			t.Errorf("%s: %08x behind the screens, want %08x", what, seen, want)
		}
		if n := ios.Nav(); n.Behind != 0 {
			t.Errorf("%s: %08x behind the resting screen", what, n.Behind)
		}
	}
	slides("a push", func() {
		na.do(func() { na.nav.Push("Details") })
		na.rest(t, "Home", "Details")
	}, details<<8|0xff)
	slides("a pop", func() {
		na.back()
		na.rest(t, "Home")
	}, home<<8|0xff)
	slides("a push whose page changes color", func() {
		time.AfterFunc(120*time.Millisecond, func() { na.Post(func() { color.Set(core.RGB(recolored)) }) })
		na.do(func() { na.nav.Push("Details") })
		na.rest(t, "Home", "Details")
	}, details<<8|0xff, recolored<<8|0xff)
}

// Changes that interrupt a transition end at the core's stack.
func TestStackFollowsChangesDuringATransition(t *testing.T) {
	na := startNav(t, nil)
	quickly := func(first, second func()) {
		na.Post(first)
		time.AfterFunc(120*time.Millisecond, func() { na.Post(second) })
		na.Settle()
	}
	push := func(route string) func() { return func() { na.nav.Push(route) } }
	pop := func() { na.nav.Pop(1) }
	quickly(push("One"), push("Two"))
	na.rest(t, "Home", "One", "Two")
	quickly(pop, pop)
	na.rest(t, "Home")
	quickly(push("One"), pop)
	na.rest(t, "Home")
	quickly(func() { na.nav.SetRoutes("Home", "One", "Two") }, func() { na.nav.SetRoutes("Other") })
	na.rest(t, "Other")
}

// A screen without a header hides the bar, which leaves and comes with the
// screens that have one.
func TestStackHidesTheBarWithItsScreen(t *testing.T) {
	na := startNav(t, func(_ *core.Scope, route string, p *base.NavPage) { p.HeaderHidden = route == "Home" })
	if n := ios.Nav(); !n.Hidden {
		t.Fatalf("a hidden header shows its bar: %+v", n)
	}
	na.do(func() { na.nav.Push("Details") })
	if n := na.rest(t, "Home", "Details"); n.Hidden {
		t.Fatalf("the pushed header hides: %+v", n)
	}
	na.back()
	if n := na.rest(t, "Home"); !n.Hidden {
		t.Fatalf("the hidden header came back: %+v", n)
	}
}

// Animations other than the slide show at once or crossfade, and end too.
func TestStackShowsScreensWithoutSliding(t *testing.T) {
	na := startNav(t, func(_ *core.Scope, route string, p *base.NavPage) {
		p.Animation = map[string]core.ScreenAnimation{"Fade": core.ScreenFade, "None": core.ScreenNone}[route]
	})
	na.do(func() { na.nav.Push("None") })
	na.rest(t, "Home", "None")
	na.do(func() { na.nav.Pop(1) })
	na.rest(t, "Home")
	na.do(func() { na.nav.Push("Fade") })
	na.rest(t, "Home", "Fade")
	na.do(func() { na.nav.Pop(1) })
	na.rest(t, "Home")
}

// A header view with nothing in it takes no item in the bar, whose glass
// would show empty: the item comes and goes with its content, on the shown
// screen and on a covered one.
func TestEmptyHeaderViewsTakeNoBarItem(t *testing.T) {
	var left, right *core.Signal[bool]
	na := startNav(t, func(cx *core.Scope, route string, p *base.NavPage) {
		if route != "Home" {
			return
		}
		left, right = core.NewSignal(cx, false), core.NewSignal(cx, false)
		show := func(when *core.Signal[bool]) core.Node {
			return core.Show{When: when.Get, Then: func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Width: core.Pt(30), Height: core.Pt(30)}}
			}}
		}
		p.HeaderLeft, p.HeaderRight = show(left), show(right)
	})
	items := func(what string, l, r int) ios.NavState {
		t.Helper()
		return na.wait(t, what, func(n ios.NavState) bool { return !n.Moving && len(n.Left) == l && len(n.Right) == r })
	}
	set := func(l, r bool) { na.do(func() { left.Set(l); right.Set(r) }) }
	items("empty header views", 0, 0)
	set(true, true)
	shown := items("header views with content", 1, 1)
	set(true, false)
	items("the right view emptied", 1, 0)
	set(false, true)
	if n := items("the right view filled", 0, 1); n.Right[0] != shown.Right[0] {
		t.Error("the bar got another item for the same view")
	}
	na.do(func() { na.nav.Push("Details") })
	na.rest(t, "Home", "Details")
	set(true, false)
	na.back()
	na.rest(t, "Home")
	items("the views changed while covered", 1, 0)
}

// The search field is the bar's own, under its title, and a scroll that
// hides it or collapses a large title gives the bar its height back.
func TestHeaderSearchAndLargeTitleFollowScrolling(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS navigation bars have no large titles or bar search field")
	}
	scroll := new(core.Ref)
	var at core.Point
	na := startNav(t, func(_ *core.Scope, route string, p *base.NavPage) {
		p.HeaderLargeTitle = true
		p.Search = &core.HeaderSearch{Placeholder: "Find", HideWhenScrolling: true}
		p.Children = []core.Node{core.Scroll{Ref: scroll, OnScroll: func(e core.ScrollEvent) { at = e.Offset }, Style: core.Style{FlexGrow: 1},
			Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(3000)}}}}}
	})
	open := na.wait(t, "the field shows in the bar", func(n ios.NavState) bool { return n.Search && n.Frame.Size.Height > 120 })
	var top core.Point
	na.do(func() { top = at; scroll.ScrollTo(core.Point{Y: 400}, false) })
	na.wait(t, "the header collapses", func(n ios.NavState) bool { return !n.Search && n.Frame.Size.Height < 60 })
	na.do(func() { scroll.ScrollTo(top, false) })
	na.wait(t, "the header opens again", func(n ios.NavState) bool { return n.Search && n.Frame == open.Frame })
}

// What a page scrolls starts where the bar ends, with and without a large title, in a window and in a sheet.
func TestPageStartsUnderTheHeader(t *testing.T) {
	type header struct{ sheet, large bool }
	var shown *core.Signal[header]
	na := &navApp{}
	na.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		shown = core.NewSignal(cx, header{})
		na.nav = base.NewNav(cx, "Home")
		return core.Dynamic(func(cx *core.Scope) core.Node {
			h := shown.Get()
			title := fmt.Sprintf("%+v", h)
			stack := na.nav.Stack(core.Style{FlexGrow: 1}, func(*core.Scope, string, func() int) base.NavPage {
				return base.NavPage{Title: title, HeaderLargeTitle: h.large,
					Children: []core.Node{core.Scroll{TestID: title, Style: core.Style{FlexGrow: 1},
						Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(3000)}}}}}}
			})
			if h.sheet {
				return core.Modal{Presentation: core.ModalPageSheet, Children: []core.Node{stack}}
			}
			return stack
		})
	})
	for _, h := range []header{{}, {large: true}, {sheet: true}, {sheet: true, large: true}} {
		na.do(func() { shown.Set(h) })
		title := fmt.Sprintf("%+v", h)
		n := na.wait(t, "the page starts under the bar with "+title, func(n ios.NavState) bool {
			return n.Shown == title && na.Find("id:"+title) != nil && n.IndicatorGap > -0.5 && n.IndicatorGap < 0.5
		})
		t.Logf("%s: bar %v, drop %v, gap %v", title, n.Frame, n.Drop, n.IndicatorGap)
	}
}

// The scroll indicator starts where the bar ends, and follows the header as
// it collapses.
func TestIndicatorStartsUnderTheHeader(t *testing.T) { indicatorUnderHeader(t, false) }

// In a sheet UIKit leaves room above the bar, which counts too.
func TestIndicatorStartsUnderASheetsHeader(t *testing.T) { indicatorUnderHeader(t, true) }

func indicatorUnderHeader(t *testing.T, sheet bool) {
	if ios.OnTVForTest() {
		t.Skip("tvOS navigation bars have no large titles or bar search field")
	}
	scroll := new(core.Ref)
	na := &navApp{}
	na.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		na.nav = base.NewNav(cx, "Home")
		stack := na.nav.Stack(core.Style{FlexGrow: 1}, func(*core.Scope, string, func() int) base.NavPage {
			return base.NavPage{Title: "Home", HeaderTransparent: true, HeaderLargeTitle: true,
				Search: &core.HeaderSearch{Placeholder: "Find", HideWhenScrolling: true},
				Children: []core.Node{core.Scroll{Ref: scroll, Style: core.Style{FlexGrow: 1},
					Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(3000)}}}}}}
		})
		if sheet {
			return core.Modal{Presentation: core.ModalPageSheet, Children: []core.Node{stack}}
		}
		return stack
	})
	clear := func(n ios.NavState) bool { return n.IndicatorGap > -0.5 && n.IndicatorGap < 0.5 }
	n := na.wait(t, "the indicator starts under the open header", func(n ios.NavState) bool {
		return n.Search && n.Frame.Size.Height > 120 && clear(n)
	})
	t.Logf("open: bar %v, drop %v, gap %v", n.Frame, n.Drop, n.IndicatorGap)
	na.do(func() { scroll.ScrollTo(core.Point{Y: 400}, false) })
	n = na.wait(t, "the indicator starts under the collapsed header", func(n ios.NavState) bool {
		return !n.Search && n.Frame.Size.Height < 60 && clear(n)
	})
	t.Logf("collapsed: bar %v, drop %v, gap %v", n.Frame, n.Drop, n.IndicatorGap)
}
