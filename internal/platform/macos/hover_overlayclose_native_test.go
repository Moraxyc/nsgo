//go:build darwin && !ios && nsgotest

package macos

import (
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// A view under an overlay's panel is hovered again as the panel closes over a resting pointer, though the WindowServer still finds the panel for some milliseconds. The view is drawn outside its parent, where AppKit sends no tracking-area entry that would hover it later.
func TestHoverReturnsAsOverlayPanelCloses(t *testing.T) {
	onMain(func() { hoverReturnsAsOverlayPanelCloses(t) })
}

func hoverReturnsAsOverlayPanelCloses(t *testing.T) {
	loadAppKit()
	pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
	defer pool.Send(sel("drain"))
	window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(200, 400, 300, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	defer func() {
		window.Send(sel("close"))
		window.Send(selRelease)
	}()

	var (
		scope *core.Scope
		open  *core.Signal[bool]
	)
	ev := NewView(func(cx *core.Scope) core.Node {
		scope = cx
		open = core.NewSignal(cx, false)
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Width: core.Pt(0), Height: core.Pt(200)},
				Children: []core.Node{
					core.View{TestID: "card", OnMouseEnter: func(core.MouseEvent) {}, OnMouseLeave: func(core.MouseEvent) {},
						Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0),
							Width: core.Pt(300), Height: core.Pt(200), Background: core.RGB(0xddeeff)}},
				}},
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30)}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
					Style: core.Style{Width: core.Pt(160), Height: core.Pt(150), Background: core.RGB(0xeeeeee)}}
			}},
		}}
	}, Options{Width: 300, Height: 200})
	defer ev.Close()
	ev.s.testPointer = &apple.CGPoint{X: -1e6, Y: -1e6}
	window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
	window.Send(sel("orderFrontRegardless"))

	pump := func(cond func() bool) bool {
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if cond() {
				return true
			}
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.002)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
		}
		return cond()
	}
	var card *view
	if !pump(func() bool {
		for _, v := range ev.s.views {
			if v != nil && v.framed && v.viewProps().TestID == "card" {
				card = v
			}
		}
		return card != nil
	}) {
		t.Fatal("the views did not mount")
	}

	// In the window and under the menu, which reaches past its bottom.
	at := objc.Send[apple.CGPoint](ev.s.native, sel("convertPoint:toView:"), apple.CGPoint{X: 80, Y: 190}, objc.ID(0))
	ev.s.setTestPointer(at)
	front := func() int {
		return windowNumberAtPoint(objc.Send[apple.CGPoint](window, sel("convertPointToScreen:"), at), 0)
	}
	own := objc.Send[int](window, sel("windowNumber"))
	if !pump(func() bool { return front() == own }) {
		t.Skipf("window %d is under another, %d", own, front())
	}
	ev.s.pickHere()
	if !card.over {
		t.Fatal("the pointer over the card did not hover it")
	}
	stale := 0
	for i := range 5 {
		scope.Post(func() { open.Set(true) })
		if !pump(func() bool {
			return len(overlayPanels) == 1 && !card.over && front() == objc.Send[int](overlayPanels[0].panel, sel("windowNumber"))
		}) {
			t.Fatalf("%d: the menu's panel did not cover the card: panels %d, card over %t", i, len(overlayPanels), card.over)
		}
		scope.Post(func() { open.Set(false) })
		if !pump(func() bool { return len(overlayPanels) == 0 }) {
			t.Fatalf("%d: the panel stayed after its overlay closed", i)
		}
		if front() != own {
			stale++
		}
		// The batch that closed the panel picks; nothing picks after it.
		if !card.over {
			t.Errorf("%d: the card under the closed panel is not hovered", i)
		}
		if !pump(func() bool { return front() == own }) {
			t.Fatalf("%d: the WindowServer kept finding %d over the window %d", i, front(), own)
		}
	}
	t.Logf("the WindowServer still found the closed panel %d times of 5", stale)
}
