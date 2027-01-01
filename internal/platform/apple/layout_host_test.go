//go:build darwin

package apple

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestLayoutHostStartsTransitionsAndRetargetsCurrentFrames(t *testing.T) {
	frame := driver.Bounds{Origin: driver.Point{X: 4}, Size: driver.Size{Width: 20}}
	motions := map[int]*LayoutMotion{}
	ticks, placements := 0, 0
	now := 10 * time.Millisecond
	host := LayoutHost[int]{
		Motions: motions,
		Framed:  func(int) bool { return true },
		Frame:   func(int) driver.Bounds { return frame },
		Place:   func(_ int, next driver.Bounds) { frame = next; placements++ },
		Now:     func() time.Duration { return now },
		Start:   func(*driver.LayoutTransition) time.Duration { return 5 * time.Millisecond },
		Tick:    func() { ticks++ },
	}
	create := &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: time.Second}
	update := &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: 100 * time.Millisecond}
	host.Appear(2, nil)
	if len(motions) != 0 || ticks != 0 {
		t.Fatal("a view inserted without a transition started appearing")
	}
	host.Appear(1, create)
	if m := motions[1]; m == nil || m.Appear != create || m.AppearStart != 10*time.Millisecond {
		t.Fatal("the inserted root did not start its appearance on the surface clock")
	}
	to := frame
	to.Origin.X = 104
	host.SetFrame(1, &driver.MountItem{Frame: to, Payload: update})
	m := motions[1]
	if m.Appear != create || m.Frame == nil || m.Frame.From() != frame || m.Frame.Target() != to || placements != 0 {
		t.Fatal("the frame motion lost its appearance or its frames")
	}
	if shown, _ := m.Frame.Step(55 * time.Millisecond); shown.Origin.X != 54 {
		t.Fatalf("halfway shows x %v; the motion did not start on the host's transition clock", shown.Origin.X)
	}
	host.SetFrame(1, &driver.MountItem{Frame: to, Payload: update})
	if ticks != 2 || m.Frame.Target() != to {
		t.Fatal("an unchanged target restarted its running transition")
	}
	// Retargeting continues from where the motion shows now, on the surface clock.
	now = 55 * time.Millisecond
	far := to
	far.Origin.X = 154
	host.SetFrame(1, &driver.MountItem{Frame: far, Payload: update})
	if m.Frame.From().Origin.X != 54 || m.Frame.Target() != far {
		t.Fatalf("a retargeted motion starts at %v toward %v, want from 54", m.Frame.From(), m.Frame.Target())
	}
	// A frame that continues the motion turns it without restarting it: it ends when it would have.
	near := far
	near.Origin.Y = 40
	host.SetFrame(1, &driver.MountItem{Frame: near, Payload: driver.LayoutContinue{}})
	if m.Frame == nil || m.Frame.Target() != near || m.Frame.Shown().Origin.X != 54 || placements != 0 {
		t.Fatalf("a continued motion shows %v toward %v", m.Frame.Shown(), m.Frame.Target())
	}
	if shown, done := m.Frame.Step(105 * time.Millisecond); shown.Origin.X != 104 || shown.Origin.Y != 20 || done {
		t.Fatalf("a continued motion shows %v halfway", shown)
	}
	host.SetFrame(1, &driver.MountItem{Frame: frame})
	if m.Frame != nil || m.Appear != create || placements != 1 {
		t.Fatal("immediate placement did not cancel only the frame motion")
	}
	host.SetFrame(1, &driver.MountItem{Frame: near, Payload: driver.LayoutContinue{}})
	if m.Frame != nil || placements != 2 || frame != near {
		t.Fatal("a frame that continues nothing was not placed at once")
	}
}

// TestLayoutHostJoinsTheKeyboard checks that a view already moving when the keyboard's batch arrives late, and one the batch gives two frames, reach their places when the keyboard does.
func TestLayoutHostJoinsTheKeyboard(t *testing.T) {
	const ms = time.Millisecond
	at := func(y driver.Points) driver.Bounds {
		return driver.Bounds{Origin: driver.Point{Y: y}, Size: driver.Size{Width: 20, Height: 20}}
	}
	keyboard := &driver.LayoutTransition{Curve: driver.LayoutKeyboard, Duration: 250 * ms}
	const began = 100 * ms // when the keyboard started to move
	setup := func() (LayoutHost[int], *time.Duration) {
		now := new(time.Duration)
		frames := map[int]driver.Bounds{1: at(300), 2: at(300)}
		return LayoutHost[int]{
			Motions: map[int]*LayoutMotion{},
			Framed:  func(int) bool { return true },
			Frame:   func(v int) driver.Bounds { return frames[v] },
			Place:   func(v int, next driver.Bounds) { frames[v] = next },
			Now:     func() time.Duration { return *now },
			Start: func(tr *driver.LayoutTransition) time.Duration {
				if tr.Curve == driver.LayoutKeyboard {
					return began
				}
				return *now
			},
			Tick: func() {},
		}, now
	}
	arrives := func(t *testing.T, m *driver.LayoutMotion) {
		t.Helper()
		if shown, done := m.StepFrame(began + 249*ms); done || shown.Origin.Y > 101 {
			t.Errorf("just before the keyboard's end the view shows at %v, done %v", shown.Origin.Y, done)
		}
		if shown, done := m.StepFrame(began + 250*ms); !done || shown != at(100) {
			t.Errorf("at the keyboard's end the view shows at %v, done %v", shown.Origin.Y, done)
		}
	}
	t.Run("already moving", func(t *testing.T) {
		host, now := setup()
		host.SetFrame(1, &driver.MountItem{Frame: at(200), Payload: &driver.LayoutTransition{Duration: time.Second}})
		*now = 150 * ms
		host.SetFrame(1, &driver.MountItem{Frame: at(100), Payload: keyboard})
		m := host.Motions[1].Frame
		if y := m.Shown().Origin.Y; y != 285 {
			t.Fatalf("the view jumps to %v", y)
		}
		arrives(t, m)
	})
	t.Run("two frames in the batch", func(t *testing.T) {
		host, now := setup()
		*now = 150 * ms
		host.SetFrame(1, &driver.MountItem{Frame: at(150), Payload: keyboard})
		host.SetFrame(1, &driver.MountItem{Frame: at(100), Payload: keyboard})
		host.SetFrame(2, &driver.MountItem{Frame: at(100), Payload: keyboard})
		twice, once := host.Motions[1].Frame, host.Motions[2].Frame
		a, _ := twice.StepFrame(160 * ms)
		if b, _ := once.StepFrame(160 * ms); a != b {
			t.Errorf("a view given two frames shows at %v, one given the last alone at %v", a.Origin.Y, b.Origin.Y)
		}
		arrives(t, twice)
	})
}
