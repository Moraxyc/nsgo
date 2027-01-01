//go:build ios && !tvos && nsgotest

package ios

import (
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// NavState is what a test reads of the surface's one stack.
type NavState struct {
	// Bar is the navigation bar, Frame where it is in the window as drawn
	// now, and Hidden that the controller hides it.
	Bar    uintptr
	Frame  apple.CGRect
	Hidden bool
	// Titles are the controllers' and Shown the bar's.
	Titles []string
	Shown  string
	// Moving is a transition under way, and Gone the deleted screens it
	// still shows.
	Moving bool
	Gone   int
	// Left and Right are the bar's items on each side of the shown screen,
	// and Search that its search field is in the bar.
	Left, Right []uintptr
	Search      bool
	// Drawn are the titles of the screens whose views show in a window.
	Drawn []string
	// Drop is what UIKit leaves above the bar, and IndicatorGap how far
	// under the bar's bottom the shown screen's scroll indicator starts.
	Drop, IndicatorGap float64
	// Behind is the color behind the screens, 0xRRGGBBAA, 0 for clear.
	Behind uint32
	// HasContentPop reports whether the stack's UINavigationController exposes
	// iOS 26+'s interactiveContentPopGestureRecognizer.
	HasContentPop bool
}

// Nav reads the surface's stack.
func Nav() NavState {
	var n NavState
	onMainSync(func() {
		for _, st := range runner.navs {
			n = st.state()
		}
	})
	return n
}

func (st *navStack) state() NavState {
	n := NavState{Bar: uintptr(st.bar), Hidden: objc.Send[bool](st.nav, sel("isNavigationBarHidden")), Moving: st.moving || st.fading, Gone: len(st.gone), HasContentPop: st.contentPop != 0}
	layer := st.bar.Send(selLayer)
	if p := layer.Send(sel("presentationLayer")); p != 0 {
		layer = p
	}
	n.Frame = objc.Send[apple.CGRect](layer, sel("frame"))
	array := func(a objc.ID) (out []objc.ID) {
		for i := range objc.Send[uint](a, sel("count")) {
			out = append(out, a.Send(sel("objectAtIndex:"), i))
		}
		return out
	}
	for _, c := range array(st.nav.Send(sel("viewControllers"))) {
		n.Titles = append(n.Titles, apple.GoString(c.Send(sel("navigationItem")).Send(sel("title"))))
	}
	item := st.bar.Send(sel("topItem"))
	n.Shown = apple.GoString(item.Send(sel("title")))
	for _, it := range array(item.Send(sel("leftBarButtonItems"))) {
		n.Left = append(n.Left, uintptr(it))
	}
	for _, it := range array(item.Send(sel("rightBarButtonItems"))) {
		n.Right = append(n.Right, uintptr(it))
	}
	if v := st.shown; v != nil && v.bar.searchBar != 0 {
		n.Search = objc.Send[bool](v.bar.searchBar, selIsDescendant, st.bar)
	}
	n.Drop = float64(st.drop)
	if bg := st.holder.Send(sel("backgroundColor")); bg != 0 {
		var c [4]float64
		bg.Send(sel("getRed:green:blue:alpha:"), &c[0], &c[1], &c[2], &c[3])
		for _, part := range c {
			n.Behind = n.Behind<<8 | uint32(part*255+0.5)
		}
	}
	window := func(native objc.ID) apple.CGRect {
		return objc.Send[apple.CGRect](native, sel("convertRect:toView:"), objc.Send[apple.CGRect](native, sel("bounds")), objc.ID(0))
	}
	for _, v := range views {
		if v.sc == nil || st.shown == nil || v.screenAround() != st.shown {
			continue
		}
		bar := window(st.bar)
		bounds := window(v.native)
		n.IndicatorGap = bounds.Origin.Y + objc.Send[edgeInsets](v.native, sel("safeAreaInsets")).Top +
			objc.Send[edgeInsets](v.native, sel("verticalScrollIndicatorInsets")).Top - (bar.Origin.Y + bar.Size.Height)
	}
	for _, v := range st.screens {
		if v.native.Send(sel("window")) != 0 && !objc.Send[bool](v.native, sel("isHidden")) {
			n.Drawn = append(n.Drawn, v.bar.config.Title)
		}
	}
	for _, g := range st.gone {
		if g.native.Send(sel("window")) != 0 {
			n.Drawn = append(n.Drawn, g.screen.bar.config.Title)
		}
	}
	return n
}

// NavBack pops as the bar's back button does.
func NavBack() {
	onMainSync(func() {
		for _, st := range runner.navs {
			st.nav.Send(sel("popViewControllerAnimated:"), true)
		}
	})
}

// NavBackTo pops to the ith controller, as the back button's menu does.
func NavBackTo(i int) {
	onMainSync(func() {
		for _, st := range runner.navs {
			st.nav.Send(sel("popToViewController:animated:"), st.nav.Send(sel("viewControllers")).Send(sel("objectAtIndex:"), i), true)
		}
	})
}
