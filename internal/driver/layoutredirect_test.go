package driver

import (
	"math"
	"testing"
	"time"
)

// TestLayoutMotionRedirectKeepsNeighborsFlush moves a, which grows, and b below it on the same transition, turns b alone toward another height and place on the way, and checks that b stays against a, does not jump, and ends when and where it should.
func TestLayoutMotionRedirectKeepsNeighborsFlush(t *testing.T) {
	const ms = time.Millisecond
	frame := func(y, height Points) Bounds {
		return Bounds{Origin: Point{Y: y}, Size: Size{Width: 100, Height: height}}
	}
	for _, c := range []struct {
		name  string
		tr    LayoutTransition
		at    time.Duration
		lands bool // the change shows at once
	}{
		{"linear", LayoutTransition{Curve: LayoutLinear, Duration: 400 * ms}, 200 * ms, false},
		{"ease in and out", LayoutTransition{Curve: LayoutEaseInEaseOut, Duration: 400 * ms, Delay: 50 * ms}, 150 * ms, false},
		{"keyboard", LayoutTransition{Curve: LayoutKeyboard, Duration: 400 * ms}, 100 * ms, false},
		{"before the delay is over", LayoutTransition{Curve: LayoutEaseOut, Duration: 400 * ms, Delay: 100 * ms}, 50 * ms, false},
		{"near the end", LayoutTransition{Curve: LayoutEaseOut, Duration: 400 * ms}, 399 * ms, true},
		{"overshooting", LayoutTransition{Curve: LayoutBezier, Bezier: Curve{0.3, 1.6, 0.6, 1}, Duration: 400 * ms}, 100 * ms, true},
		{"spring", LayoutTransition{Curve: LayoutSpring, Response: 300 * ms, DampingRatio: 1}, 100 * ms, false},
		{"bouncy spring with a delay", LayoutTransition{Curve: LayoutSpring, Response: 300 * ms, DampingRatio: 0.4, Delay: 50 * ms}, 150 * ms, false},
		{"spring before its delay is over", LayoutTransition{Curve: LayoutSpring, Response: 300 * ms, DampingRatio: 1, Delay: 100 * ms}, 50 * ms, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := StartLayoutMotion(frame(0, 100), frame(0, 200), c.tr, 0)
			b := StartLayoutMotion(frame(100, 50), frame(200, 50), c.tr, 0)
			below := StartLayoutMotion(frame(150, 50), frame(250, 50), c.tr, 0)
			for _, m := range []*LayoutMotion{&a, &b, &below} {
				m.Step(c.at)
			}
			was := below.Shown()
			b.Redirect(frame(200, 80))
			below.Redirect(frame(280, 50))
			if jump := below.Shown().Origin.Y - was.Origin.Y; !c.lands && jump != 0 || c.lands && (jump < 29.99 || jump > 30.01) {
				t.Errorf("the redirected view jumps by %v", jump)
			}
			for now := c.at; ; now += 5 * ms {
				as, ended := a.Step(now)
				bs, _ := b.Step(now)
				cs, done := below.Step(now)
				// A spring settles within 0.05 points of its end.
				if gap := math.Abs(float64(bs.Origin.Y - as.Size.Height)); gap > 0.11 {
					t.Fatalf("at %v a gap of %v below a", now, gap)
				}
				if gap := math.Abs(float64(cs.Origin.Y - bs.Origin.Y - bs.Size.Height)); gap > 0.11 {
					t.Fatalf("at %v a gap of %v below b", now, gap)
				}
				if c.tr.Curve != LayoutSpring && ended != done {
					t.Fatalf("at %v a is done %v and b %v", now, ended, done)
				}
				if ended && done {
					break
				}
				if now > 5*time.Second {
					t.Fatal("the motions do not end")
				}
			}
			if below.Shown() != frame(280, 50) || b.Shown() != frame(200, 80) {
				t.Errorf("the views end at %v and %v", b.Shown(), below.Shown())
			}
		})
	}
}

// TestLayoutMotionRedirectAfterStalledFrame checks that a redirect before the first display frame leaves the motion its protection against a stalled one, so it stays with what started beside it.
func TestLayoutMotionRedirectAfterStalledFrame(t *testing.T) {
	tr := LayoutTransition{Curve: LayoutLinear, Duration: 400 * time.Millisecond}
	at := func(x Points) Bounds { return Bounds{Origin: Point{X: x}, Size: Size{Width: 10, Height: 10}} }
	a, b := StartLayoutMotion(at(0), at(100), tr, 0), StartLayoutMotion(at(0), at(50), tr, 0)
	b.Redirect(at(100))
	first, _ := a.StepFrame(200 * time.Millisecond)
	if second, _ := b.StepFrame(200 * time.Millisecond); first != second {
		t.Errorf("the redirected motion shows %v, the other %v", second, first)
	}
}

// TestLayoutMotionRedirectSettled checks that a motion that is over shows its new target.
func TestLayoutMotionRedirectSettled(t *testing.T) {
	at := func(x Points) Bounds { return Bounds{Origin: Point{X: x}, Size: Size{Width: 10, Height: 10}} }
	m := StartLayoutMotion(at(0), at(100), LayoutTransition{Duration: time.Second}, 0)
	m.Step(2 * time.Second)
	m.Redirect(at(300))
	if shown, done := m.Step(3 * time.Second); shown != at(300) || !done {
		t.Errorf("shows %v, done %v", shown, done)
	}
}

// TestLayoutMotionJoin turns a moving frame onto a curve that began earlier: it goes on from where it shows and ends with the curve, and a curve that is all but over shows its end at once.
func TestLayoutMotionJoin(t *testing.T) {
	const ms = time.Millisecond
	at := func(x Points) Bounds { return Bounds{Origin: Point{X: x}, Size: Size{Width: 10, Height: 10}} }
	tr := LayoutTransition{Curve: LayoutKeyboard, Duration: 200 * ms}
	m := StartLayoutMotion(at(0), at(100), LayoutTransition{Duration: time.Second}, 0)
	m.Join(at(300), tr, 400*ms, 500*ms)
	if m.Shown() != at(50) {
		t.Fatalf("the motion jumps to %v", m.Shown())
	}
	if shown, done := m.StepFrame(570 * ms); done || shown.Origin.X <= 50 || shown.Origin.X >= 300 {
		t.Errorf("on the way it shows %v, done %v", shown, done)
	}
	if shown, done := m.StepFrame(600 * ms); !done || shown != at(300) {
		t.Errorf("at the curve's end it shows %v, done %v", shown, done)
	}
	late := StartLayoutMotion(at(0), at(100), LayoutTransition{Duration: time.Second}, 0)
	late.Join(at(300), tr, 400*ms, 700*ms)
	if !late.Done() || late.Shown() != at(300) {
		t.Errorf("after the curve's end it shows %v, done %v", late.Shown(), late.Done())
	}
}
