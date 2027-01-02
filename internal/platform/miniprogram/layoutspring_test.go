package miniprogram

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func lastFrameOp(t *testing.T, h *fakeHost, id driver.NodeID) (driver.Bounds, bool) {
	t.Helper()
	ops := h.ops("f")
	for _, op := range slices.Backward(ops) {
		var nums []float64
		if err := json.Unmarshal([]byte(op), &nums); err != nil {
			t.Fatal(err)
		}
		if len(nums) == 5 && driver.NodeID(nums[0]) == id {
			return driver.Bounds{
				Origin: driver.Point{X: driver.Points(nums[1]), Y: driver.Points(nums[2])},
				Size:   driver.Size{Width: driver.Points(nums[3]), Height: driver.Points(nums[4])},
			}, true
		}
	}
	return driver.Bounds{}, false
}

func approxEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestLayoutSpringPhysicsRegimes(t *testing.T) {
	const dt = 16 * time.Millisecond

	t.Run("underdamped overshoots and matches driver.LayoutMotion", func(t *testing.T) {
		m, h := mounted()
		// View 2 starts at (10, 20, 200, 100) under root 1 (border 0).
		from := m.view(2).frame
		to := driver.Bounds{Origin: driver.Point{X: 110, Y: 70}, Size: driver.Size{Width: 260, Height: 140}}
		tr := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.4}
		ref := driver.StartLayoutMotion(from, to, tr, 0)

		h.batches = nil
		moved := driver.MountItem{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: &tr}
		m.mount(&driver.MountBatch{Items: []driver.MountItem{moved}})

		if trOps := h.ops("tr"); len(trOps) != 0 {
			t.Fatalf("LayoutSpring emitted CSS tr ops %v, want none", trOps)
		}

		maxX := float64(from.Origin.X)
		maxW := float64(from.Size.Width)
		settledAt := time.Duration(-1)
		for step := 1; step <= 200; step++ {
			now := time.Duration(step) * dt
			want, wantDone := ref.StepFrame(now)
			h.batches = nil
			m.tick(now)

			got := m.view(2).displayFrame()
			if !approxEqual(float64(got.Origin.X), float64(want.Origin.X), 1e-3) ||
				!approxEqual(float64(got.Origin.Y), float64(want.Origin.Y), 1e-3) ||
				!approxEqual(float64(got.Size.Width), float64(want.Size.Width), 1e-3) ||
				!approxEqual(float64(got.Size.Height), float64(want.Size.Height), 1e-3) {
				t.Fatalf("t=%v: shown=%+v, want %+v", now, got, want)
			}
			if opFrame, ok := lastFrameOp(t, h, 2); ok {
				if !approxEqual(float64(opFrame.Origin.X), float64(want.Origin.X), 0.02) ||
					!approxEqual(float64(opFrame.Size.Width), float64(want.Size.Width), 0.02) {
					t.Fatalf("t=%v: emitted frame op %+v, want %+v", now, opFrame, want)
				}
			}
			if float64(got.Origin.X) > maxX {
				maxX = float64(got.Origin.X)
			}
			if float64(got.Size.Width) > maxW {
				maxW = float64(got.Size.Width)
			}
			if wantDone {
				settledAt = now
				break
			}
		}
		if settledAt < 0 {
			t.Fatal("underdamped spring did not settle within 200 frames")
		}
		if maxX <= float64(to.Origin.X)+5 {
			t.Fatalf("underdamped spring peak X = %g, want clear overshoot past %g", maxX, to.Origin.X)
		}
		if maxW <= float64(to.Size.Width)+3 {
			t.Fatalf("underdamped spring peak W = %g, want clear overshoot past %g", maxW, to.Size.Width)
		}
		if m.view(2).layoutMotion != nil || len(m.layoutMotions) != 0 || m.ticking {
			t.Fatalf("spring did not stop after settling: motion=%v active=%d ticking=%v",
				m.view(2).layoutMotion, len(m.layoutMotions), m.ticking)
		}
		if got := m.view(2).displayFrame(); got != to {
			t.Fatalf("settled frame = %+v, want exact target %+v", got, to)
		}
	})

	t.Run("critically damped approaches monotonically without overshoot", func(t *testing.T) {
		m, _ := mounted()
		from := m.view(2).frame
		to := driver.Bounds{Origin: driver.Point{X: 210, Y: 20}, Size: from.Size}
		tr := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 1}
		m.mount(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: &tr},
		}})

		prevX := float64(from.Origin.X)
		settled := false
		for step := 1; step <= 200; step++ {
			now := time.Duration(step) * dt
			m.tick(now)
			x := float64(m.view(2).displayFrame().Origin.X)
			if x < prevX-1e-3 {
				t.Fatalf("t=%v: critically damped X decreased from %g to %g", now, prevX, x)
			}
			if x > float64(to.Origin.X)+1e-2 {
				t.Fatalf("t=%v: critically damped X=%g overshot target %g", now, x, to.Origin.X)
			}
			prevX = x
			if len(m.layoutMotions) == 0 {
				settled = true
				break
			}
		}
		if !settled {
			t.Fatal("critically damped spring did not settle")
		}
		if got := m.view(2).displayFrame(); got != to {
			t.Fatalf("settled frame = %+v, want %+v", got, to)
		}
	})

	t.Run("overdamped settles slower than critically damped without overshoot", func(t *testing.T) {
		run := func(zeta float64) time.Duration {
			m, _ := mounted()
			to := driver.Bounds{Origin: driver.Point{X: 210, Y: 20}, Size: m.view(2).frame.Size}
			tr := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 200 * time.Millisecond, DampingRatio: zeta}
			m.mount(&driver.MountBatch{Items: []driver.MountItem{
				{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: &tr},
			}})
			for step := 1; step <= 400; step++ {
				now := time.Duration(step) * dt
				m.tick(now)
				if float64(m.view(2).displayFrame().Origin.X) > float64(to.Origin.X)+1e-2 {
					t.Fatalf("zeta=%g overshot at %v: %+v", zeta, now, m.view(2).displayFrame())
				}
				if len(m.layoutMotions) == 0 {
					return now
				}
			}
			t.Fatalf("zeta=%g did not settle", zeta)
			return 0
		}
		crit := run(1)
		over := run(2)
		if over <= crit {
			t.Fatalf("overdamped settle %v <= critically damped %v", over, crit)
		}
	})

	t.Run("delay holds initial frame before moving", func(t *testing.T) {
		m, _ := mounted()
		from := m.view(2).frame
		to := driver.Bounds{Origin: driver.Point{X: 110, Y: 20}, Size: from.Size}
		tr := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 200 * time.Millisecond, DampingRatio: 1, Delay: 64 * time.Millisecond}
		m.mount(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: &tr},
		}})
		for _, now := range []time.Duration{16 * time.Millisecond, 32 * time.Millisecond, 48 * time.Millisecond, 64 * time.Millisecond} {
			m.tick(now)
			if got := m.view(2).displayFrame(); got != from {
				t.Fatalf("during delay at %v: frame=%+v, want %+v", now, got, from)
			}
		}
		m.tick(80 * time.Millisecond)
		if got := m.view(2).displayFrame().Origin.X; got <= from.Origin.X {
			t.Fatalf("after delay at 80ms: X=%g, want > %g", got, from.Origin.X)
		}
	})
}

func TestLayoutSpringRetargetPreservesVelocity(t *testing.T) {
	const dt = 16 * time.Millisecond
	m, _ := mounted()
	from := m.view(2).frame // x=10
	far := driver.Bounds{Origin: driver.Point{X: 310, Y: 20}, Size: from.Size}
	spring := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 300 * time.Millisecond, DampingRatio: 1}
	ref := driver.StartLayoutMotion(from, far, spring, 0)

	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: far, Payload: &spring},
	}})
	for step := 1; step <= 4; step++ {
		now := time.Duration(step) * dt
		ref.StepFrame(now)
		m.tick(now)
	}
	retargetAt := 4 * dt // 64ms; view is moving rapidly right (vx > 0)
	posAtRetarget := m.view(2).displayFrame()
	if posAtRetarget.Origin.X <= from.Origin.X+20 || posAtRetarget.Origin.X >= far.Origin.X-20 {
		t.Fatalf("mid-flight X=%g not clearly mid-flight between %g and %g", posAtRetarget.Origin.X, from.Origin.X, far.Origin.X)
	}

	// Retarget back to the origin: preserved positive velocity must carry X
	// further right on the very next frame before turning around smoothly.
	ref.Retarget(from, spring, retargetAt)
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: from, Payload: &spring},
	}})
	if got := m.view(2).displayFrame(); got != posAtRetarget {
		t.Fatalf("retarget snapped frame from %+v to %+v", posAtRetarget, got)
	}

	nextAt := retargetAt + dt
	wantNext, _ := ref.StepFrame(nextAt)
	m.tick(nextAt)
	gotNext := m.view(2).displayFrame()
	if gotNext.Origin.X <= posAtRetarget.Origin.X {
		t.Fatalf("velocity lost on retarget: X at %v was %g, at %v was %g (want > %g)",
			retargetAt, posAtRetarget.Origin.X, nextAt, gotNext.Origin.X, posAtRetarget.Origin.X)
	}
	if !approxEqual(float64(gotNext.Origin.X), float64(wantNext.Origin.X), 1e-3) {
		t.Fatalf("after retarget at %v: X=%g, want %g", nextAt, gotNext.Origin.X, wantNext.Origin.X)
	}

	// Eventually settles back at from.
	for step := 6; step <= 250 && len(m.layoutMotions) > 0; step++ {
		m.tick(time.Duration(step) * dt)
	}
	if len(m.layoutMotions) != 0 || m.view(2).displayFrame() != from {
		t.Fatalf("retargeted spring did not settle at %+v: active=%d frame=%+v", from, len(m.layoutMotions), m.view(2).displayFrame())
	}
}

func TestLayoutSpringRetargetToCurrentPositionWithMomentum(t *testing.T) {
	const dt = 16 * time.Millisecond
	m, _ := mounted()
	from := m.view(2).frame
	to := driver.Bounds{Origin: driver.Point{X: 210, Y: 20}, Size: from.Size}
	spring := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 1}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: &spring},
	}})
	for step := 1; step <= 3; step++ {
		m.tick(time.Duration(step) * dt)
	}
	here := m.view(2).displayFrame()
	// Retarget to the exact current position while carrying positive velocity:
	// momentum must carry it past here before springing back.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: here, Payload: &spring},
	}})
	if len(m.layoutMotions) != 1 {
		t.Fatalf("retarget to current position with velocity settled prematurely")
	}
	m.tick(4 * dt)
	if got := m.view(2).displayFrame().Origin.X; got <= here.Origin.X {
		t.Fatalf("momentum did not carry past %g: got %g", here.Origin.X, got)
	}
}

func TestLayoutSpringReducedMotionAndTimedIsolation(t *testing.T) {
	m, h := mounted()
	from := m.view(2).frame
	to := driver.Bounds{Origin: driver.Point{X: 150, Y: 20}, Size: from.Size}

	// Timed LayoutEaseOut keeps using CSS transitions.
	easeOut := &driver.LayoutTransition{Curve: driver.LayoutEaseOut, Duration: 200 * time.Millisecond}
	h.batches = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: easeOut},
	}})
	if tr := h.ops("tr"); len(tr) != 1 || !strings.Contains(tr[0], "cubic-bezier(0.2, 0.8, 0.2, 1)") {
		t.Fatalf("LayoutEaseOut tr = %v, want cubic-bezier CSS transition", tr)
	}
	if len(m.layoutMotions) != 0 {
		t.Fatalf("LayoutEaseOut started layoutMotion unexpectedly")
	}

	// Switching to LayoutSpring clears the prior CSS transition and runs physics.
	spring := &driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.5}
	h.batches = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: from, Payload: spring},
	}})
	if tr := h.ops("tr"); len(tr) != 1 || tr[0] != `[2,""]` {
		t.Fatalf("switching from CSS transition to LayoutSpring: tr = %v, want [2,\"\"]", tr)
	}
	if len(m.layoutMotions) != 1 {
		t.Fatalf("layoutMotions = %d, want 1", len(m.layoutMotions))
	}

	// Deleting the view mid-spring cancels its motion and stops ticking.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemDelete, ID: 2}}})
	if len(m.layoutMotions) != 0 {
		t.Fatalf("deleted view kept layoutMotion active")
	}

	// Reduced motion snaps LayoutSpring immediately with no ticks.
	m2, h2 := mounted()
	m2.reduce = true
	h2.batches = nil
	m2.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: spring},
	}})
	if len(m2.layoutMotions) != 0 || m2.ticking {
		t.Fatalf("reduced motion started LayoutSpring: active=%d ticking=%v", len(m2.layoutMotions), m2.ticking)
	}
	if m2.view(2).displayFrame() != to {
		t.Fatalf("reduced motion frame = %+v, want %+v", m2.view(2).displayFrame(), to)
	}
	if tr := h2.ops("tr"); len(tr) != 0 {
		t.Fatalf("reduced motion emitted tr ops %v", tr)
	}
}

func TestLayoutSpringMiniGameAndHitTest(t *testing.T) {
	const dt = 16 * time.Millisecond
	m, h := mounted()
	m.emitOps = false
	from := m.view(2).frame // (10, 20, 200, 100)
	to := driver.Bounds{Origin: driver.Point{X: 110, Y: 20}, Size: from.Size}
	spring := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.4}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: &spring},
	}})
	if len(m.layoutMotions) != 1 || !m.ticking {
		t.Fatalf("mini game spring did not start ticking: active=%d ticking=%v", len(m.layoutMotions), m.ticking)
	}
	submitsBefore := h.submits
	m.tick(dt)
	m.tick(2 * dt)
	if h.submits <= submitsBefore {
		t.Fatalf("mini game spring ticks did not invalidate screen (submits=%d)", h.submits)
	}
	shown := m.shownFrame(m.view(2))
	if shown.Origin.X <= from.Origin.X || shown.Origin.X >= to.Origin.X {
		t.Fatalf("mini game shownFrame X=%g not between %g and %g", shown.Origin.X, from.Origin.X, to.Origin.X)
	}
	// Hit-testing at a point inside the live animated frame hits view 2, while
	// a point only in the far target's right edge misses view 2 until it arrives.
	if hit := m.hitAt(driver.Point{X: shown.Origin.X + 5, Y: 40}); hit == nil || (hit.id != 2 && hit.id != 3) {
		t.Fatalf("hitAt live animated frame = %v, want view 2 (or child 3)", hit)
	}
	if hit := m.hitAt(driver.Point{X: to.Origin.X + to.Size.Width - 5, Y: 40}); hit != nil && hit.id == 2 {
		t.Fatalf("hitAt target-only edge hit view 2 before spring reached it (shown=%+v)", shown)
	}
}
