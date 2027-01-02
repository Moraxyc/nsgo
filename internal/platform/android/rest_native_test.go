//go:build android && nsgotest

package android

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// restStage is a scroll view 300 by 400 points at the top left, and what it reported.
type restStage struct {
	t        *testing.T
	s        *testSurface
	mu       sync.Mutex
	heard    []string
	at       core.Point
	momentum chan bool // hears each momentum start and, false, end
}

// scroll is the stage's scroll view over children.
func (r *restStage) scroll(horizontal bool, behavior core.ScrollBehavior, children ...core.Node) core.Scroll {
	hear := func(name string) func(core.ScrollEvent) {
		return func(e core.ScrollEvent) {
			r.mu.Lock()
			r.heard, r.at = append(r.heard, name), e.Offset
			r.mu.Unlock()
			switch name {
			case "momentum":
				r.momentum <- true
			case "momentum end":
				r.momentum <- false
			}
		}
	}
	return core.Scroll{
		Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Horizontal: horizontal, Behavior: behavior, HideIndicator: true,
		OnScroll: func(e core.ScrollEvent) {
			r.mu.Lock()
			r.at = e.Offset
			r.mu.Unlock()
		},
		OnScrollDragStart: hear("start"), OnScrollDragEnd: hear("drag end"),
		OnMomentumStart: hear("momentum"), OnMomentumEnd: hear("momentum end"), OnScrollEnd: hear("end"),
		Children: children,
	}
}

func openRestStage(t *testing.T, app func(r *restStage) core.Node) *restStage {
	t.Helper()
	r := &restStage{t: t, momentum: make(chan bool, 100)}
	surface, err := testhost.Current().Open(func(*core.Scope) core.Node { return app(r) }, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	r.s = surface.(*testSurface)
	awaitScroll(t, r.s, driver.Point{X: 100, Y: 100}, "true")
	return r
}

func (r *restStage) take() ([]string, core.Point) {
	r.mu.Lock()
	defer r.mu.Unlock()
	heard := r.heard
	r.heard = nil
	return heard, r.at
}

// swipe flings from from to to, step points a frame, and waits for the momentum to start.
func (r *restStage) swipe(from, to driver.Point, step driver.Points) {
	r.t.Helper()
	if err := r.s.do(map[string]any{"op": "swipe", "path": []driver.Point{from, to}, "step": step}); err != nil {
		r.t.Fatal(err)
	}
	r.await(true)
}

func (r *restStage) await(moving bool) {
	r.t.Helper()
	for timeout := time.After(5 * time.Second); ; {
		select {
		case m := <-r.momentum:
			if m == moving {
				return
			}
		case <-timeout:
			r.t.Fatalf("no momentum event of %v", moving)
		}
	}
}

// A tap that stops a paging view on its way to a page sends it on to one, where it comes to rest, and one that stops a plain glide leaves it there.
func TestScrollTouchTapSettlesSnap(t *testing.T) {
	tapStops(t, false, core.ScrollBehavior{Paging: true}, 400)
}

func TestScrollTouchTapSettlesSidewaysSnap(t *testing.T) {
	tapStops(t, true, core.ScrollBehavior{Paging: true}, 300)
}

func TestScrollTouchTapLeavesGlide(t *testing.T) { tapStops(t, false, core.ScrollBehavior{}, 0) }

func tapStops(t *testing.T, horizontal bool, behavior core.ScrollBehavior, page float64) {
	size := core.Style{Width: core.Pt(300), Height: core.Pt(8000)}
	from, to := driver.Point{X: 200, Y: 300}, driver.Point{X: 200, Y: 210}
	if horizontal {
		size = core.Style{Width: core.Pt(6000), Height: core.Pt(400)}
		from, to = driver.Point{X: 200, Y: 200}, driver.Point{X: 110, Y: 200}
	}
	r := openRestStage(t, func(r *restStage) core.Node { return r.scroll(horizontal, behavior, core.View{Style: size}) })
	r.swipe(from, to, 10)
	// Lands, holds the view for 20 frames and lifts.
	if drift, err := r.s.ask(map[string]any{"op": "hold-scroll", "x": 100, "y": 200}); err != nil || drift != "0" {
		t.Fatalf("under the finger it moved %s pixels, %v", drift, err)
	}
	time.Sleep(time.Second)
	r.s.Sync()
	want := []string{"start", "drag end", "momentum", "momentum end"}
	if page > 0 {
		want = append(want, "momentum", "momentum end", "end")
	}
	heard, at := r.take()
	if !slices.Equal(heard, want) {
		t.Errorf("heard %q, want %q", heard, want)
	}
	along := float64(at.X + at.Y)
	if page > 0 && math.Abs(along-math.Round(along/page)*page) > 0.6 {
		t.Errorf("it rests at %v, between pages of %v", along, page)
	}
}

func (r *restStage) shot() image.Image {
	r.t.Helper()
	data, err := r.s.Screenshot()
	if err != nil {
		r.t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		r.t.Fatal(err)
	}
	return img
}

// bands is content of stripes of colors a and b, 10 points each, so that a stretch shows.
func bands(horizontal bool, along core.Points, a, b uint32) core.Node {
	column := core.View{}
	if horizontal {
		column.Style.Direction = core.Row
	}
	for at := core.Points(0); at < along; at += 10 {
		style := core.Style{Width: core.Pt(300), Height: core.Pt(10), Background: core.RGB(a)}
		if horizontal {
			style.Width, style.Height = core.Pt(10), core.Pt(400)
		}
		if int(at/10)%2 == 1 {
			style.Background = core.RGB(b)
		}
		column.Children = append(column.Children, core.View{Style: style})
	}
	return column
}

const red, blue, green, yellow = 0xff0000, 0x0000ff, 0x00ff00, 0xffff00

// A glide into the end of a scroll view has the platform's edge effect stretch it and let go, but not with NoBounces, and a scroll view around it stays.
func TestScrollTouchGlideStretchesEnd(t *testing.T) {
	glideToEnd(t, false, core.ScrollBehavior{}, true)
}

func TestScrollTouchGlideStretchesSidewaysEnd(t *testing.T) {
	glideToEnd(t, true, core.ScrollBehavior{}, true)
}

func TestScrollTouchGlideStopsWithNoBounces(t *testing.T) {
	glideToEnd(t, false, core.ScrollBehavior{NoBounces: true}, false)
}

func glideToEnd(t *testing.T, horizontal bool, behavior core.ScrollBehavior, stretches bool) {
	length, end := core.Points(800), core.Points(400)
	from, to := driver.Point{X: 200, Y: 400}, driver.Point{X: 200, Y: 220}
	if horizontal {
		end = 500
		from, to = driver.Point{X: 280, Y: 250}, driver.Point{X: 100, Y: 250}
	}
	var app *core.Scope
	var inner core.Ref
	r := &restStage{t: t, momentum: make(chan bool, 100)}
	surface, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		app = cx
		s := r.scroll(horizontal, behavior, bands(horizontal, length, red, blue))
		s.Ref = &inner
		// What is around it scrolls too, and shows above and below.
		return core.Scroll{
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, HideIndicator: true,
			Children: []core.Node{
				bands(false, 50, green, yellow),
				s,
				bands(false, 1000, green, yellow),
			},
		}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	r.s = surface.(*testSurface)
	awaitScroll(t, r.s, driver.Point{X: 100, Y: 100}, "true")

	attempts := 1
	if stretches {
		// On a loaded software emulator a single PixelCopy+PNG round-trip can stall past the ~250ms edge-effect animation.
		attempts = 3
	}
	var inside, around float64
	for attempt := range attempts {
		if attempt > 0 {
			app.Post(func() { inner.ScrollTo(core.Point{}, false) })
			for deadline := time.Now().Add(5 * time.Second); ; {
				heard, at := r.take()
				if slices.Contains(heard, "end") && at.X == 0 && at.Y == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("reset to 0 did not finish: heard=%q at=%v", heard, at)
				}
				time.Sleep(20 * time.Millisecond)
			}
			awaitScroll(t, r.s, driver.Point{X: 100, Y: 100}, "true")
			r.take()
		}
		r.swipe(from, to, 30)
		r.await(false)
		var shots []image.Image
		for start := time.Now(); len(shots) < 6 || (len(shots) < 16 && time.Since(start) < 400*time.Millisecond); {
			shots = append(shots, r.shot())
		}
		time.Sleep(time.Second)
		rest := r.shot()
		heard, at := r.take()
		if along := at.X + at.Y; along < end-1 || along > end+1 {
			t.Fatalf("control: the glide ended at %v, want the end, %v", along, end)
		}
		if want := []string{"start", "drag end", "momentum", "momentum end", "end"}; !slices.Equal(heard, want) {
			t.Errorf("heard %q, want %q", heard, want)
		}
		for _, shot := range shots {
			inside, around = max(inside, changed(rest, shot, red, blue)), max(around, changed(rest, shot, green, yellow))
		}
		if !stretches || inside >= 0.02 || around > 0.02 {
			break
		}
	}
	if stretches && inside < 0.02 {
		t.Errorf("the end did not stretch: %.1f%% of it changed", inside*100)
	}
	if !stretches && inside > 0.002 {
		t.Errorf("with NoBounces the end stretched: %.1f%% of it changed", inside*100)
	}
	// A band's edge may round to the next pixel for a frame.
	if around > 0.02 {
		t.Errorf("the scroll view around stretched too: %.1f%% of it changed", around*100)
	}
}

// A fling scrolls and is no tap: a field beside the scroll view keeps the focus and its keyboard.
func TestScrollTouchFlingKeepsKeyboard(t *testing.T) { flingBesideField(t, false) }

// A sideways glide into the end leaves the focus too, though the platform's own fling, which the edge effect takes its speed from, moves it to what scrolls into view.
func TestScrollTouchGlideKeepsFocus(t *testing.T) { flingBesideField(t, true) }

func flingBesideField(t *testing.T, horizontal bool) {
	var blurs, focuses atomic.Int32
	r := openRestStage(t, func(r *restStage) core.Node {
		content := core.View{Style: core.Style{Height: core.Pt(8000)}}
		if horizontal {
			content = core.View{Style: core.Style{Direction: core.Row}}
			for range 8 {
				content.Children = append(content.Children, core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(400)},
					Children: []core.Node{core.Input{Style: core.Style{Width: core.Pt(80), Height: core.Pt(40)}}}})
			}
		}
		return core.View{Children: []core.Node{
			r.scroll(horizontal, core.ScrollBehavior{}, content),
			core.Input{Style: core.Style{Width: core.Pt(300), Height: core.Pt(40)}, AutoFocus: true,
				OnFocus: func() { focuses.Add(1) }, OnBlur: func() { blurs.Add(1) }},
		}}
	})
	time.Sleep(time.Second)
	if horizontal {
		r.swipe(driver.Point{X: 280, Y: 200}, driver.Point{X: 100, Y: 200}, 30)
	} else {
		r.swipe(driver.Point{X: 200, Y: 280}, driver.Point{X: 200, Y: 100}, 30)
	}
	time.Sleep(time.Second)
	r.s.Sync()
	if _, at := r.take(); at.X+at.Y < 200 || horizontal && at.X < 499 {
		t.Fatalf("control: the glide ended at %v", at)
	}
	if focuses.Load() != 1 || blurs.Load() != 0 {
		t.Errorf("the field got the focus %d times and lost it %d times, want 1 and 0", focuses.Load(), blurs.Load())
	}
}
