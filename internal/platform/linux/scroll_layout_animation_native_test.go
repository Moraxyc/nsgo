//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestScrollGrowingInALayoutAnimationStaysWithinItsContent scrolls a strip to its end and widens it with AnimateLayout, its content staying the same size. The strip then scrolls back to its new end, as without the animation. It once kept the offset for good, drawing its content where the engine did not have it, so presses missed.
func TestScrollGrowingInALayoutAnimationStaysWithinItsContent(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var wide *core.Signal[bool]
	var root *core.Scope
	all := &core.Ref{}
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		wide, root = core.NewSignal(cx, false), cx
		return core.View{Ref: all, Style: core.Style{Direction: core.Column, AlignItems: core.AlignStart}, Children: []core.Node{
			core.Scroll{TestID: "strip", Horizontal: true,
				StyleFunc: func() core.Style {
					width := core.Pt(100)
					if wide.Get() {
						width = core.Pt(200)
					}
					return core.Style{Width: width, Height: core.Pt(40)}
				},
				Children: []core.Node{core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(40), FlexShrink: core.NoShrink}}}},
		}}
	}, Options{Title: "nsgo-scroll-layout-animation", Width: 320, Height: 200})

	var strip *view
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			ok := false
			w.onLoop(t, func() {
				for _, v := range w.views {
					if v != nil && v.viewProps().TestID == "strip" {
						strip = v
					}
				}
				ok = strip != nil && cond()
			})
			if ok {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	waitFor("the strip was not laid out", func() bool { return strip.frame.Size.Width == 100 && strip.size.Width == 240 })
	w.onLoop(t, func() {
		w.scrollTo(strip, driver.Point{X: 1000})
		if strip.offset.X != 140 {
			t.Errorf("the strip's end is at %v, want 140", strip.offset.X)
		}
	})

	animated := false
	root.Post(func() {
		all.AnimateLayout(core.LayoutLinearPreset)
		wide.Set(true)
	})
	waitFor("the strip did not grow", func() bool {
		animated = animated || strip.layout != nil && strip.layout.move != nil
		return strip.shownFrame().Size.Width == 200
	})
	w.onLoop(t, func() {
		if !w.motionReduced() && !animated {
			t.Error("the strip grew without its layout animation")
		}
		if strip.offset.X != 40 {
			t.Errorf("200 wide around 240 of content, the strip is scrolled to %v, want 40", strip.offset.X)
		}
	})
}
