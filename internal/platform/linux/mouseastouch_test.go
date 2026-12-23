//go:build linux && !android

package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

func TestMouseAsTouchDragsScrollViewsAsAFinger(t *testing.T) {
	prevSource := gdkDeviceGetSource
	gdkDeviceGetSource = func(uintptr) int32 { return 0 } // a mouse
	t.Cleanup(func() {
		gdkDeviceGetSource = prevSource
		mouseAsTouch = false
	})

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	visible := &driver.ViewStyle{Opacity: 1}
	root := &view{id: 1, kind: driver.KindView, style: visible, frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
		events: 1 << driver.EventTouch}
	scroll := &view{
		id:     2,
		style:  visible,
		kind:   driver.KindScroll,
		parent: root,
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
		size:   driver.Size{Width: 300, Height: 2000},
		events: 1<<driver.EventScrollDragStart | 1<<driver.EventScrollDragEnd,
	}
	child := &view{
		id:     3,
		style:  visible,
		kind:   driver.KindView,
		parent: scroll,
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 2000}},
		events: 1<<driver.EventPressDown | 1<<driver.EventPressUp | 1<<driver.EventPress | 1<<driver.EventMouseEnter | 1<<driver.EventMouseLeave,
	}
	scroll.children = []*view{child}
	root.children = []*view{scroll}
	w := &window{
		engine:   eng,
		root:     root.id,
		views:    []*view{nil, root, scroll, child},
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}
	count := func(kind driver.EventKind) int {
		n := 0
		for _, ev := range events {
			if ev.Kind == kind {
				n++
			}
		}
		return n
	}
	touches := func(phase driver.GesturePhase) []driver.Touch {
		for _, ev := range events {
			if ev.Kind == driver.EventTouch && ev.Phase == phase {
				return ev.Touches
			}
		}
		return nil
	}
	const mouse uintptr = 1
	at := driver.Point{X: 100, Y: 200}

	// The mouse is a mouse: its press is finger 0 and it hovers.
	w.pointerIn, w.lastPointer = true, at
	w.hoverViews()
	if count(driver.EventMouseEnter) != 1 {
		t.Fatalf("mouse hovered nothing: %+v", events)
	}
	w.pointerDown(at, 1, mouse, 0, 1)
	if got := touches(driver.GestureBegan); len(got) != 1 || got[0].ID != 0 {
		t.Fatalf("mouse press touches = %+v, want finger 0", got)
	}
	w.pointerUp(at)
	if w.touching != nil {
		t.Fatal("a mouse press follows the scroll views as a touch")
	}

	// As a touch, it hovers nothing and its press is a touch's finger.
	setMouseAsTouch(true)
	events = nil
	w.hoverViews()
	if count(driver.EventMouseLeave) != 1 {
		t.Fatalf("hover stayed as the mouse became a touch: %+v", events)
	}
	events = nil
	w.pointerDown(at, 1, mouse, 0, 1)
	if got := touches(driver.GestureBegan); len(got) != 1 || got[0].ID == 0 {
		t.Fatalf("touch press touches = %+v, want a touch's finger", got)
	}
	if !w.mouseTouch || w.touching == nil {
		t.Fatal("the press does not follow the scroll views as a touch")
	}

	// A drag past the slop scrolls the view, taking the finger and the press.
	if !w.touchMove(driver.Point{X: 100, Y: 170}) || !w.touchMove(driver.Point{X: 100, Y: 160}) {
		t.Fatal("a drag past the slop did not scroll the view")
	}
	if scroll.offset.Y <= 0 {
		t.Fatalf("offset = %v after dragging up, want it to grow", scroll.offset)
	}
	if count(driver.EventScrollDragStart) != 1 || touches(driver.GestureCancelled) == nil {
		t.Fatalf("drag took no touch: %+v", events)
	}
	w.mouseTouchMove(driver.Point{X: 100, Y: 160})
	if !w.touchUp() {
		t.Fatal("the view did not have the touch as it lifted")
	}
	w.pointerUp(driver.Point{X: 100, Y: 160})
	if count(driver.EventPress) != 0 || count(driver.EventScrollDragEnd) != 1 {
		t.Fatalf("drag pressed the child or did not end: %+v", events)
	}
	if w.mouseTouch {
		t.Fatal("the touch is still down after the release")
	}

	// A tap is a touch's tap.
	scroll.glide = nil
	events = nil
	w.pointerDown(at, 1, mouse, 0, 1)
	w.touchUp()
	w.pointerUp(at)
	if count(driver.EventPress) != 1 || touches(driver.GestureEnded) == nil {
		t.Fatalf("tap did not press as a touch: %+v", events)
	}

	setMouseAsTouch(false)
	events = nil
	w.hoverViews()
	if count(driver.EventMouseEnter) != 1 {
		t.Fatalf("mouse does not hover again: %+v", events)
	}
}
