//go:build linux && !android

package linux

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

func wheelRig(t *testing.T) (*window, *view) {
	t.Helper()
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)
	return scrollByWindow(eng)
}

// A finger beside the edge, where no bar shows, scrolls the content and grabs no bar.
func TestAFingerOnTheBarsStripScrollsTheContent(t *testing.T) {
	prev := gdkDeviceGetSource
	gdkDeviceGetSource = func(uintptr) int32 { return gdkSourceTouchscreen }
	t.Cleanup(func() { gdkDeviceGetSource = prev })
	w, v := wheelRig(t)
	v.offset.Y = 100
	w.pointerDown(driver.Point{X: 295, Y: 300}, 1, 1, 0, 1)
	if v.offset.Y != 100 || w.barDrag != nil {
		t.Fatalf("the finger took the bar, at %v", v.offset.Y)
	}
	w.touchMove(driver.Point{X: 295, Y: 280})
	w.touchMove(driver.Point{X: 295, Y: 260})
	if v.offset.Y != 120 {
		t.Errorf("the drag moved the content to %v, want 120", v.offset.Y)
	}
}

// A touchpad scroll a little off the vertical over a row scrolls the page around it.
func TestATouchpadScrollGoesAlongItsAxis(t *testing.T) {
	w, page := wheelRig(t)
	row := &view{id: 3, kind: driver.KindScroll, style: new(driver.ViewStyle{Opacity: 1}), parent: page,
		frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 300}}, size: driver.Size{Width: 2000, Height: 300}}
	row.ownScroll().Horizontal = true
	page.children = []*view{row}
	w.views = append(w.views, row)
	at := driver.Point{X: 150, Y: 100}
	scroll := func(dx, dy float64) {
		w.wheelBegin()
		for range 5 {
			w.wheel(at, dx, dy, false)
		}
		w.wheelEnd()
	}
	scroll(1, 8)
	if page.offset.Y != 100 || row.offset.X != 0 {
		t.Errorf("scrolled down, the page is at %v and the row at %v, want 100 and 0", page.offset.Y, row.offset.X)
	}
	scroll(8, 1)
	if page.offset.Y != 100 || row.offset.X != 100 {
		t.Errorf("scrolled right, the page is at %v and the row at %v, want 100 and 100", page.offset.Y, row.offset.X)
	}
	// Alone with a page that fits, the row takes the little that goes its way.
	page.size, page.offset = page.frame.Size, driver.Point{}
	scroll(1, 8)
	if row.offset.X != 112.5 {
		t.Errorf("in a page that fits the row is at %v, want 112.5", row.offset.X)
	}
}

// Fingers resting on the touchpad hold a paging view until they lift.
func TestFingersRestingOnTheTouchpadHoldAPage(t *testing.T) {
	w, v := wheelRig(t)
	v.ownScroll().Behavior.Paging = true
	w.wheelBegin()
	w.wheel(driver.Point{X: 150, Y: 200}, 0, 60, false)
	w.animating = nil
	later := time.Now().Add(200 * time.Millisecond) // long enough to rest, too short to settle
	w.step(v, later, true)
	if v.scrolling != nil {
		t.Fatal("the page settled under the resting fingers")
	}
	// Once the overlay scroll indicator fades out, resting fingers leave the view idle.
	faded := v.barShown.Add(scrollbar.IndicatorHold + scrollbar.IndicatorFade)
	if w.step(v, faded, true) || v.scrolling != nil {
		t.Fatal("the page settled or kept ticking after the indicator faded under resting fingers")
	}
	w.wheelEnd()
	if len(w.animating) != 1 {
		t.Fatal("lifting the fingers did not wake the view")
	}
	w.step(v, later, true)
	if v.scrolling == nil || v.scrolling.To.Y != 400 {
		t.Errorf("the lifted page settles by %+v, want to 400", v.scrolling)
	}
}

// An animated scroll past the end, as to an offset the app guessed, takes its whole time to the end.
func TestAnAnimatedScrollPastTheEndGlidesToIt(t *testing.T) {
	w, v := wheelRig(t)
	w.scrollAnimated(v, driver.Point{Y: 100000})
	if v.scrolling == nil || v.scrolling.To.Y != 5600 {
		t.Fatalf("the scroll goes by %+v, want to 5600", v.scrolling)
	}
}

// TestTouchpadScrollMatchesGtkScrolledWindow verifies that GDK_SCROLL_UNIT_SURFACE
// touchpad deltas and decelerate velocities match GtkScrolledWindow's
// MAGIC_SCROLL_FACTOR (2.5) and DECELERATION_FRICTION (4/s), while preserving
// discrete mouse-wheel steps, explicit DecelerationRate, reduced motion,
// edge clamping without bounce, snapping views, OnWheel raw surface units and
// gesture latching (#7898).
func TestTouchpadScrollMatchesGtkScrolledWindow(t *testing.T) {
	at := driver.Point{X: 150, Y: 200}

	t.Run("deltas_and_notches", func(t *testing.T) {
		w, v := wheelRig(t)
		w.wheelEventKnown(0, at, 0, 10, true, true)
		if v.offset.Y != 25 {
			t.Fatalf("touchpad vertical delta 10 moved to %v, want 25", v.offset.Y)
		}
		// Mouse wheel notch stays GtkScrolledWindow's viewport^(2/3) step, unaffected by 2.5x.
		notchStep := wheelNotchStep(v.frame.Size.Height)
		w.wheelEventKnown(0, at, 0, 1, false, true)
		if v.offset.Y != 25+notchStep {
			t.Fatalf("wheel notch moved to %v, want %v", v.offset.Y, 25+notchStep)
		}

		// Horizontal touchpad delta also scales by 2.5x.
		v.ownScroll().Horizontal = true
		v.size = driver.Size{Width: 6000, Height: 400}
		v.offset = driver.Point{}
		w.wheelBegin()
		w.wheelEventKnown(0, at, 12, 0, true, true)
		w.wheelEnd()
		if v.offset.X != 30 {
			t.Fatalf("touchpad horizontal delta 12 moved to %v, want 30", v.offset.X)
		}
	})

	t.Run("glide_curve_and_no_bounce", func(t *testing.T) {
		w, v := wheelRig(t)
		w.wheelBegin()
		w.wheelEventKnown(0, at, 0, 10, true, true)
		startOffset := v.offset.Y
		if startOffset != 25 {
			t.Fatalf("initial offset = %v, want 25", startOffset)
		}
		// GTK decelerate reports raw surface velocity in points/second.
		const rawVelSec = 800.0
		before := time.Now()
		w.wheelDecelerate(0, 0, rawVelSec, true)
		if v.glide == nil || w.wheelMotion == nil {
			t.Fatal("wheelDecelerate did not start a touchpad glide")
		}
		// GtkScrolledWindow kinetic curve: pos(t) = pos0 + (2.5 * v / 4) * (1 - exp(-4 * t)).
		// Sample shortly after release using a snapshot of the glide so wall-clock jitter stays minimal.
		scaledVelSec := rawVelSec * touchpadScrollFactor
		for _, ms := range []int{100, 250, 500} {
			sec := float64(ms) / 1000.0
			want := float64(startOffset) + (scaledVelSec/touchpadDecelerationFriction)*(1-math.Exp(-touchpadDecelerationFriction*sec))
			got, done := v.glide.At(before.Add(time.Duration(ms) * time.Millisecond))
			if done {
				t.Fatalf("glide stopped too early at %dms (got %v, want ~%.2f)", ms, got, want)
			}
			if math.Abs(float64(got)-want) > 2.5 {
				t.Errorf("at %dms: offset = %v, want %.2f (GtkScrolledWindow curve)", ms, got, want)
			}
		}
		// Glide comes to rest near pos0 + (2.5 * 800 / 4) = 25 + 500 = 525 (slightly under due to glideStop).
		w.stepGlide(v, before.Add(10*time.Second))
		if v.glide != nil || w.wheelMotion != nil {
			t.Fatal("glide did not finish")
		}
		wantFinal := float64(startOffset) + scaledVelSec/touchpadDecelerationFriction
		if math.Abs(float64(v.offset.Y)-wantFinal) > 5 {
			t.Fatalf("final glide offset = %v, want ~%.1f", v.offset.Y, wantFinal)
		}

		// Touchpad glides stop cleanly at the content edge without overshooting or bouncing.
		maxY := v.size.Height - v.frame.Size.Height
		v.offset.Y = maxY - 20
		w.wheeled = v
		w.wheelDecelerate(0, 0, 2000, true)
		if v.glide == nil {
			t.Fatal("edge glide did not start")
		}
		now := time.Now()
		for i := 1; i <= 30; i++ {
			still := w.stepGlide(v, now.Add(time.Duration(i)*16*time.Millisecond))
			if v.offset.Y > maxY {
				t.Fatalf("touchpad glide overshot edge: offset.Y = %v > %v", v.offset.Y, maxY)
			}
			if !still {
				break
			}
		}
		if v.offset.Y != maxY || v.glide != nil {
			t.Fatalf("edge glide ended at %v (glide=%v), want %v/nil", v.offset.Y, v.glide != nil, maxY)
		}
	})

	t.Run("explicit_deceleration_rate", func(t *testing.T) {
		const rawVelSec = 800.0
		runGlide := func(rate float32) driver.Points {
			w, v := wheelRig(t)
			v.ownScroll().Behavior.DecelerationRate = rate
			w.wheelBegin()
			w.wheelEventKnown(0, at, 0, 10, true, true)
			start := v.offset.Y
			w.wheelDecelerate(0, 0, rawVelSec, true)
			if v.glide == nil {
				t.Fatalf("rate %v: glide did not start", rate)
			}
			w.stepGlide(v, time.Now().Add(10*time.Second))
			return v.offset.Y - start
		}
		fastDist := runGlide(driver.DecelerationFast)
		defaultDist := runGlide(0)
		normalDist := runGlide(driver.DecelerationNormal)
		// Fast (0.99, ~200pt) < GTK default (0.996008, ~500pt) < Normal (0.998, ~1000pt).
		if math.Abs(float64(fastDist)-200) > 10 {
			t.Errorf("DecelerationFast distance = %v, want ~200", fastDist)
		}
		if math.Abs(float64(defaultDist)-500) > 10 {
			t.Errorf("default GTK distance = %v, want ~500", defaultDist)
		}
		if math.Abs(float64(normalDist)-1000) > 15 {
			t.Errorf("DecelerationNormal distance = %v, want ~1000", normalDist)
		}
		if !(fastDist < defaultDist && defaultDist < normalDist) {
			t.Errorf("expected fast (%v) < default (%v) < normal (%v)", fastDist, defaultDist, normalDist)
		}
	})

	t.Run("reduced_motion_and_snapping", func(t *testing.T) {
		w, v := wheelRig(t)
		w.env.ReduceMotion = true
		w.wheelBegin()
		w.wheelEventKnown(0, at, 0, 10, true, true)
		if v.offset.Y != 25 {
			t.Fatalf("reduced motion touchpad delta = %v, want 25", v.offset.Y)
		}
		w.wheelDecelerate(0, 0, 1200, true)
		if v.glide != nil || w.wheelMotion != nil {
			t.Fatal("ReduceMotion did not suppress touchpad glide")
		}

		// Snapping views do not glide on decelerate; they settle on lift.
		w2, snap := wheelRig(t)
		snap.ownScroll().Behavior.Paging = true
		w2.wheelBegin()
		w2.wheelEventKnown(0, at, 0, 20, true, true)
		if snap.offset.Y != 50 {
			t.Fatalf("snapping view touchpad delta = %v, want 50", snap.offset.Y)
		}
		w2.wheelDecelerate(0, 0, 1200, true)
		if snap.glide != nil || w2.wheelMotion != nil {
			t.Fatal("snapping view unexpectedly started a glide on decelerate")
		}
	})

	t.Run("onwheel_keeps_raw_surface_units", func(t *testing.T) {
		var events []driver.Event
		eng, wheelID := startWheelEngine(t, engine.Options{
			Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
		})
		visible := driver.ViewStyle{Opacity: 1}
		root := &view{id: wheelID + 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}}}
		taker := &view{
			id: wheelID, kind: driver.KindView, style: new(visible), parent: root,
			frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
			events: 1 << driver.EventWheel,
		}
		root.children = []*view{taker}
		w := &window{
			engine:   eng,
			root:     root.id,
			views:    placeViews(root, taker),
			animator: driver.NewAnimator(func(driver.Event) {}),
			ticking:  true,
		}
		w.wheelBegin()
		w.wheelEventKnown(0, at, -6, 10, true, true)
		w.wheelDecelerate(0, -120, 400, true)
		if len(events) != 2 {
			t.Fatalf("OnWheel events = %d, want 2", len(events))
		}
		if events[0].Delta != (driver.Point{X: 6, Y: -10}) || events[0].Phase != driver.GestureBegan || !events[0].Precise {
			t.Fatalf("OnWheel began = %+v, want raw Delta {6 -10}", events[0])
		}
		if events[1].Velocity != (driver.Point{X: 120, Y: -400}) || events[1].Phase != driver.GestureEnded || !events[1].Precise {
			t.Fatalf("OnWheel ended = %+v, want raw Velocity {120 -400}", events[1])
		}
	})
}
