//go:build js && wasm

package harmonyos

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func decodeHarmonyOps(t *testing.T, raw []byte) [][]any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	var got [][]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal ops %q: %v", string(raw), err)
	}
	return got
}

func lastHarmonyFrameOp(t *testing.T, raw []byte, id driver.NodeID) (driver.Bounds, bool) {
	t.Helper()
	ops := decodeHarmonyOps(t, raw)
	for _, o := range slices.Backward(ops) {
		if len(o) == 6 && o[0] == "f" && driver.NodeID(o[1].(float64)) == id {
			return driver.Bounds{
				Origin: driver.Point{X: driver.Points(o[2].(float64)), Y: driver.Points(o[3].(float64))},
				Size:   driver.Size{Width: driver.Points(o[4].(float64)), Height: driver.Points(o[5].(float64))},
			}, true
		}
	}
	return driver.Bounds{}, false
}

func harmonyApprox(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func newTestHarmonyMounter(now *time.Duration) (*mounter, *[][]byte) {
	var submitted [][]byte
	s := &surface{
		submitFn: func(ops []byte) {
			cp := append([]byte(nil), ops...)
			submitted = append(submitted, cp)
		},
	}
	m := newMounter(s)
	m.clock = func() time.Duration { return *now }
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 800}}},
		{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 20}, Size: driver.Size{Width: 100, Height: 50}}},
	}})
	submitted = nil
	return m, &submitted
}

func TestHarmonyLayoutSpringPhysicsRegimes(t *testing.T) {
	const dt = 16 * time.Millisecond

	t.Run("underdamped overshoots, updates touchScene and settles", func(t *testing.T) {
		var now time.Duration
		m, submitted := newTestHarmonyMounter(&now)
		from := m.views[2].frame
		to := driver.Bounds{Origin: driver.Point{X: 160, Y: 80}, Size: driver.Size{Width: 180, Height: 90}}
		tr := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.4}
		ref := driver.StartLayoutMotion(from, to, tr, 0)

		m.mount(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: &tr},
		}})
		if !m.animating() {
			t.Fatal("LayoutSpring did not mark mounter animating")
		}
		if got := m.views[2].displayFrame(); got != from {
			t.Fatalf("initial spring frame = %+v, want %+v", got, from)
		}

		maxX := float64(from.Origin.X)
		settled := false
		for step := 1; step <= 200; step++ {
			now = time.Duration(step) * dt
			want, wantDone := ref.StepFrame(now)
			*submitted = nil
			moved := m.applyAnimatedFrame()
			if !moved {
				t.Fatalf("t=%v: applyAnimatedFrame reported false while spring running", now)
			}
			got := m.views[2].displayFrame()
			if !harmonyApprox(float64(got.Origin.X), float64(want.Origin.X), 1e-3) ||
				!harmonyApprox(float64(got.Origin.Y), float64(want.Origin.Y), 1e-3) ||
				!harmonyApprox(float64(got.Size.Width), float64(want.Size.Width), 1e-3) ||
				!harmonyApprox(float64(got.Size.Height), float64(want.Size.Height), 1e-3) {
				t.Fatalf("t=%v: displayFrame=%+v, want %+v", now, got, want)
			}
			if len(*submitted) != 1 {
				t.Fatalf("t=%v: submitted %d batches, want 1", now, len(*submitted))
			}
			opFrame, ok := lastHarmonyFrameOp(t, (*submitted)[0], 2)
			if !ok || !harmonyApprox(float64(opFrame.Origin.X), float64(want.Origin.X), 0.02) {
				t.Fatalf("t=%v: emitted frame op=%+v (ok=%v), want %+v", now, opFrame, ok, want)
			}
			// touchScene stays in sync with the live animated frame.
			if sceneFrame := m.scene.nodes[2].frame; sceneFrame != got {
				t.Fatalf("t=%v: touchScene frame=%+v, want %+v", now, sceneFrame, got)
			}
			if float64(got.Origin.X) > maxX {
				maxX = float64(got.Origin.X)
			}
			if wantDone {
				settled = true
				break
			}
		}
		if !settled {
			t.Fatal("underdamped spring did not settle")
		}
		if maxX <= float64(to.Origin.X)+5 {
			t.Fatalf("underdamped peak X=%g, want overshoot past %g", maxX, to.Origin.X)
		}
		if m.animating() {
			t.Fatal("mounter stayed animating after spring settled")
		}
		if got := m.views[2].displayFrame(); got != to {
			t.Fatalf("settled frame=%+v, want %+v", got, to)
		}
	})

	t.Run("critically damped does not overshoot", func(t *testing.T) {
		var now time.Duration
		m, _ := newTestHarmonyMounter(&now)
		from := m.views[2].frame
		to := driver.Bounds{Origin: driver.Point{X: 210, Y: 20}, Size: from.Size}
		tr := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 1}
		m.mount(&driver.MountBatch{Items: []driver.MountItem{
			{Kind: driver.ItemFrame, ID: 2, Frame: to, Payload: &tr},
		}})
		prevX := float64(from.Origin.X)
		for step := 1; step <= 200; step++ {
			now = time.Duration(step) * dt
			m.applyAnimatedFrame()
			x := float64(m.views[2].displayFrame().Origin.X)
			if x < prevX-1e-3 || x > float64(to.Origin.X)+1e-2 {
				t.Fatalf("t=%v: critically damped X=%g (prev=%g, target=%g)", now, x, prevX, to.Origin.X)
			}
			prevX = x
			if !m.animating() {
				break
			}
		}
		if m.animating() || m.views[2].displayFrame() != to {
			t.Fatalf("critically damped spring did not settle at %+v", to)
		}
	})
}

func TestHarmonyLayoutSpringRetargetAndContinuePreserveVelocity(t *testing.T) {
	const dt = 16 * time.Millisecond
	var now time.Duration
	m, _ := newTestHarmonyMounter(&now)
	from := m.views[2].frame // x=10
	far := driver.Bounds{Origin: driver.Point{X: 310, Y: 20}, Size: from.Size}
	spring := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 300 * time.Millisecond, DampingRatio: 1}
	ref := driver.StartLayoutMotion(from, far, spring, 0)

	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: far, Payload: &spring},
	}})
	for step := 1; step <= 4; step++ {
		now = time.Duration(step) * dt
		ref.StepFrame(now)
		m.applyAnimatedFrame()
	}
	posAtRetarget := m.views[2].displayFrame()

	// Retarget back to from: preserved positive velocity keeps X moving right
	// on the next frame before reversing smoothly.
	ref.Retarget(from, spring, now)
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: from, Payload: &spring},
	}})
	if got := m.views[2].displayFrame(); got != posAtRetarget {
		t.Fatalf("retarget snapped from %+v to %+v", posAtRetarget, got)
	}

	now += dt
	wantNext, _ := ref.StepFrame(now)
	m.applyAnimatedFrame()
	gotNext := m.views[2].displayFrame()
	if gotNext.Origin.X <= posAtRetarget.Origin.X {
		t.Fatalf("retarget lost velocity: before=%g after=%g (want > before)", posAtRetarget.Origin.X, gotNext.Origin.X)
	}
	if !harmonyApprox(float64(gotNext.Origin.X), float64(wantNext.Origin.X), 1e-3) {
		t.Fatalf("retarget next X=%g, want %g", gotNext.Origin.X, wantNext.Origin.X)
	}

	// LayoutContinue redirects the active spring preserving velocity.
	continued := driver.Bounds{Origin: driver.Point{X: 250, Y: 20}, Size: from.Size}
	ref.Redirect(continued)
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: continued, Payload: driver.LayoutContinue{}},
	}})
	now += dt
	wantCont, _ := ref.StepFrame(now)
	m.applyAnimatedFrame()
	if got := m.views[2].displayFrame(); !harmonyApprox(float64(got.Origin.X), float64(wantCont.Origin.X), 1e-3) {
		t.Fatalf("continued X=%g, want %g", got.Origin.X, wantCont.Origin.X)
	}

	// Plain ItemFrame cancels the spring and snaps immediately.
	snap := driver.Bounds{Origin: driver.Point{X: 50, Y: 20}, Size: from.Size}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 2, Frame: snap},
	}})
	if m.animating() || m.views[2].displayFrame() != snap {
		t.Fatalf("plain frame did not cancel spring: animating=%v frame=%+v", m.animating(), m.views[2].displayFrame())
	}
}

func TestHarmonyLayoutSpringMatchAndTimedFallback(t *testing.T) {
	const dt = 16 * time.Millisecond
	var now time.Duration
	m, submitted := newTestHarmonyMounter(&now)

	// Shared-element ItemMatch with LayoutSpring runs by physics from view 2's
	// surface bounds to view 3's frame and preserves velocity on retarget.
	spring := driver.LayoutTransition{Curve: driver.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.5}
	target := driver.Bounds{Origin: driver.Point{X: 200, Y: 300}, Size: driver.Size{Width: 160, Height: 120}}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		{Kind: driver.ItemFrame, ID: 3, Frame: target},
		{Kind: driver.ItemMatch, ID: 3, Before: 2, Payload: &spring},
		{Kind: driver.ItemDelete, ID: 2},
	}})
	if !m.animating() {
		t.Fatal("LayoutSpring ItemMatch did not start physics motion")
	}
	// Must not emit la/match ops for LayoutSpring (driven by frame-clock physics).
	for _, b := range *submitted {
		for _, op := range decodeHarmonyOps(t, b) {
			if op[0] == "la" || op[0] == "match" {
				t.Fatalf("LayoutSpring ItemMatch emitted unexpected %v op", op)
			}
		}
	}
	start := driver.Bounds{Origin: driver.Point{X: 10, Y: 20}, Size: driver.Size{Width: 100, Height: 50}}
	if got := m.views[3].displayFrame(); got != start {
		t.Fatalf("matched spring start frame = %+v, want %+v", got, start)
	}
	now = 3 * dt
	m.applyAnimatedFrame()
	mid := m.views[3].displayFrame()
	if mid.Origin.X <= start.Origin.X || mid.Origin.Y <= start.Origin.Y {
		t.Fatalf("matched spring did not advance: %+v", mid)
	}
	// Mid-flight retarget of matched view preserves velocity.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemFrame, ID: 3, Frame: start, Payload: &spring},
	}})
	now += dt
	m.applyAnimatedFrame()
	if after := m.views[3].displayFrame(); after.Origin.X <= mid.Origin.X {
		t.Fatalf("matched spring retarget lost velocity: mid=%g after=%g", mid.Origin.X, after.Origin.X)
	}

	// Non-spring ItemMatch still emits la + match for ArkUI animateTo.
	*submitted = nil
	easeOut := driver.LayoutTransition{Curve: driver.LayoutEaseOut, Duration: 250 * time.Millisecond}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		{Kind: driver.ItemFrame, ID: 4, Frame: target},
		{Kind: driver.ItemMatch, ID: 4, Before: 3, Payload: &easeOut},
		{Kind: driver.ItemDelete, ID: 3},
	}})
	sawLA, sawMatch := false, false
	for _, b := range *submitted {
		for _, op := range decodeHarmonyOps(t, b) {
			if op[0] == "la" {
				sawLA = true
			}
			if op[0] == "match" {
				sawMatch = true
			}
		}
	}
	if !sawLA || !sawMatch {
		t.Fatalf("timed ItemMatch did not emit la/match ops: sawLA=%v sawMatch=%v", sawLA, sawMatch)
	}
}
