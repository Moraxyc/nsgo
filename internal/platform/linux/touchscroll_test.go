//go:build linux && !android

package linux

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

// touchRig is scrollByWindow's window, whose scroll view reports its drags to events.
func touchRig(t *testing.T) (w *window, scroll *view, events *[]driver.Event) {
	t.Helper()
	events = new([]driver.Event)
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { *events = append(*events, ev) },
	})
	t.Cleanup(eng.Close)
	w, scroll = scrollByWindow(eng)
	scroll.events = 1<<driver.EventScrollDragStart | 1<<driver.EventScrollDragEnd | 1<<driver.EventMomentumStart | 1<<driver.EventMomentumEnd | 1<<driver.EventScrollEnd
	return w, scroll, events
}

// A tap that stops the view springing back or snapping lets it go on to its edge or its page.
func TestATapThatStopsAScrollLetsItSettle(t *testing.T) {
	for _, tc := range []struct {
		paging   bool
		at, want driver.Points
	}{{false, -80, 0}, {true, 250, 400}} {
		w, v, _ := touchRig(t)
		v.ownScroll().Behavior.Paging = tc.paging
		v.offset.Y = tc.at
		v.scrolling = &scrollbar.OffsetAnimation{From: v.offset, To: driver.Point{Y: tc.want}, Start: time.Now(), Momentum: true}
		w.touchDown(driver.Point{X: 100, Y: 200})
		if v.scrolling != nil || !w.touchUp() {
			t.Fatal("the tap did not stop the scroll")
		}
		for now := time.Now(); v.glide != nil; {
			now = now.Add(time.Second)
			w.stepGlide(v, now)
		}
		if v.offset.Y != tc.want {
			t.Errorf("tapped at %v, the view rests at %v, want %v", tc.at, v.offset.Y, tc.want)
		}
	}
}

// Drags past an edge report offsets within the content, as the scrolls between them do.
func TestDragsPastTheTopReportItsOffset(t *testing.T) {
	w, _, events := touchRig(t)
	for _, y := range []driver.Points{100, 120, 240} {
		if y == 100 {
			w.touchDown(driver.Point{X: 100, Y: y})
			continue
		}
		w.touchMove(driver.Point{X: 100, Y: y})
	}
	w.touchUp()
	var kinds []driver.EventKind
	for _, e := range *events {
		if e.Kind != driver.EventScroll {
			kinds = append(kinds, e.Kind)
		}
		if e.Point.Y != 0 {
			t.Errorf("event %v reports the offset %v, want the top", e.Kind, e.Point.Y)
		}
	}
	if want := []driver.EventKind{driver.EventScrollDragStart, driver.EventScrollDragEnd, driver.EventMomentumStart}; !slices.Equal(kinds, want) {
		t.Errorf("events %v, want %v", kinds, want)
	}
}

// A touchpad's flick in a zoomed view glides on from where the fingers left it, both ways.
func TestATouchpadGlidesWithinAZoomedView(t *testing.T) {
	w, v, _ := touchRig(t)
	c := v.ownScroll()
	c.MinZoomScale, c.MaxZoomScale, c.ZoomScale = 1, 4, 1
	v.size, v.zoom, v.offset = v.frame.Size, 3, driver.Point{X: 200, Y: 400}
	w.wheelBegin()
	w.wheel(driver.Point{X: 150, Y: 200}, 5, 10, false)
	if want := (driver.Point{X: 212.5, Y: 425}); v.offset != want {
		t.Fatalf("the scroll moved to %v, want %v", v.offset, want)
	}
	w.wheelDecelerate(0, 200, 400, true)
	if v.glide == nil {
		t.Fatal("the flick did not glide")
	}
	w.stepGlide(v, time.Now().Add(time.Minute))
	// Three times 300x400 in 300x400 leaves 600x800 to scroll.
	if v.offset.X <= 212.5 || v.offset.X > 600 || v.offset.Y <= 425 || v.offset.Y > 800 {
		t.Errorf("flicked down and right from {212.5 425} the view went to %v", v.offset)
	}
}

// Content that grows while a finger holds the view past its top leaves it under the finger.
func TestACommitDuringAPullLeavesTheContentUnderTheFinger(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var root *core.Scope
	var height *core.Signal[driver.Points]
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		root = cx
		height = core.NewSignal(cx, driver.Points(1000))
		return core.Scroll{TestID: "pull", Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(300)},
			Children: []core.Node{core.View{StyleFunc: func() core.Style { return core.Style{Height: driver.Pt(height.Get())} }}}}
	}, Options{Title: "pull-commit", Width: 200, Height: 400})
	waitForTitle(t, w, "pull-commit")
	// scroll is the view once its content is that tall.
	scroll := func(tall driver.Points) (v *view, at driver.Points) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); v == nil && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			w.onLoop(t, func() {
				for _, c := range w.views {
					if c != nil && c.kind == driver.KindScroll && c.size.Height == tall {
						v, at = c, c.offset.Y
					}
				}
			})
		}
		if v == nil {
			t.Fatalf("the content is not %v tall", tall)
		}
		return v, at
	}
	v, _ := scroll(1000)
	var held driver.Points
	w.onLoop(t, func() {
		w.touchDown(driver.Point{X: 100, Y: 100})
		w.touchMove(driver.Point{X: 100, Y: 120})
		w.touchMove(driver.Point{X: 100, Y: 240})
		held = v.offset.Y
	})
	if held > -20 {
		t.Fatalf("the pull shows %v", held)
	}
	root.Post(func() { height.Set(1200) })
	if _, at := scroll(1200); at != held {
		t.Errorf("a commit took the held content from %v to %v", held, at)
	}
}

// A list whose column is hidden under the finger, or while it glides, keeps its offset and reports no scroll to its start, as one at rest does (TestScrollKeepsItsOffsetWhileHidden).
func TestAHiddenViewKeepsItsOffsetWhileHeldOrGliding(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var root *core.Scope
	var hidden *core.Signal[bool]
	var mu sync.Mutex
	var scrolls []core.Point
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		root, hidden = cx, core.NewSignal(cx, false)
		heard := func(e core.ScrollEvent) {
			mu.Lock()
			scrolls = append(scrolls, e.Offset)
			mu.Unlock()
		}
		return core.View{StyleFunc: func() core.Style {
			if hidden.Get() {
				return core.Style{Display: core.DisplayNone}
			}
			return core.Style{}
		}, Children: []core.Node{core.Scroll{Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(300)},
			OnScroll: heard, OnScrollDragEnd: heard, OnScrollEnd: heard,
			Children: []core.Node{core.View{Style: core.Style{Height: driver.Pt(5000)}}}}}}
	}, Options{Title: "hidden-held", Width: 200, Height: 400})
	waitForTitle(t, w, "hidden-held")
	// laidOut is the view once it is laid out with, or without, a viewport.
	laidOut := func(shown bool) (v *view) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); v == nil && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			w.onLoop(t, func() {
				for _, c := range w.views {
					if c != nil && c.kind == driver.KindScroll && scrollbar.Unlaid(c.frame.Size) != shown {
						v = c
					}
				}
			})
		}
		if v == nil {
			t.Fatalf("the view was not laid out, shown %v", shown)
		}
		return v
	}
	hide := func(on bool) {
		root.Post(func() { hidden.Set(on) })
		laidOut(!on)
	}
	v := laidOut(true)
	offset := func() (at driver.Points) {
		w.onLoop(t, func() { at = v.offset.Y })
		return at
	}
	w.onLoop(t, func() {
		w.scrollTo(v, driver.Point{Y: 1000})
		w.touchDown(driver.Point{X: 100, Y: 250})
		w.touchMove(driver.Point{X: 100, Y: 230})
		w.touchMove(driver.Point{X: 100, Y: 200})
	})
	held := offset()
	if held <= 1000 {
		t.Fatalf("the finger did not drag the view: %v", held)
	}
	hide(true)
	if at := offset(); at != held {
		t.Errorf("hidden under the finger, the view went from %v to %v", held, at)
	}
	hide(false)
	if at := offset(); at != held {
		t.Errorf("shown again under the finger, the view went from %v to %v", held, at)
	}
	hide(true)
	w.onLoop(t, func() {
		w.touchMove(driver.Point{X: 100, Y: 190})
		w.touchUp()
	})
	hide(false)
	if at := offset(); at != held {
		t.Errorf("let go hidden, the view went from %v to %v", held, at)
	}
	w.onLoop(t, func() {
		m := v.touchView().Release(driver.Point{Y: 1}, time.Now())
		v.glide = &m
		w.animate(v)
	})
	hide(true)
	hide(false)
	if at := offset(); at < held {
		t.Errorf("hidden gliding, the view went back from %v to %v", held, at)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, at := range scrolls {
		if at.Y < 1000 {
			t.Errorf("the app heard of a scroll to %v: %v", at.Y, scrolls)
			break
		}
	}
}
