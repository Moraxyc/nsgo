package core

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Under reduced motion finite runs land at once and call done(true), with
// decays landing at their projected target, delays and stagger intervals
// passing at once, and finite loops running their body once.
func TestStartAnimationReducesFiniteRuns(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node { return View{} })
	h.tree.SetEnvironment(Environment{ReduceMotion: true})
	cx := h.root.Child()

	timing := NewAnimatedValue(cx, 0)
	spring := NewAnimatedValue(cx, 0)
	decay := NewAnimatedValue(cx, 0)
	clamped := NewAnimatedValue(cx, 0)
	stalled := NewAnimatedValue(cx, 0.5)
	loop := NewAnimatedValue(cx, 0)
	staggerA, staggerB := NewAnimatedValue(cx, 0), NewAnimatedValue(cx, 0)
	decayCfg := DecayConfig{Velocity: 1000}
	done := map[string][]bool{}
	report := func(name string) func(bool) {
		return func(finished bool) { done[name] = append(done[name], finished) }
	}
	cx.StartAnimation(Timing(timing, 10, TimingConfig{Duration: time.Second}), report("timing"))
	cx.StartAnimation(Spring(spring, 10, SpringConfig{}), report("spring"))
	cx.StartAnimation(Decay(decay, decayCfg), report("decay"))
	cx.StartAnimation(Decay(clamped, DecayConfig{Velocity: 1000, Clamp: true, Min: 0, Max: 300}), report("clamped"))
	cx.StartAnimation(Decay(stalled, DecayConfig{}), report("stalled"))
	cx.StartAnimation(Sequence(Delay(500*time.Millisecond),
		Loop(Timing(loop, 10, TimingConfig{Duration: time.Second}), 3)), report("loop"))
	cx.StartAnimation(Stagger(500*time.Millisecond,
		Timing(staggerA, 1, TimingConfig{Duration: time.Second}),
		Timing(staggerB, 2, TimingConfig{Duration: time.Second})), report("stagger"))

	var reports []driver.Event
	anim := driver.NewAnimator(func(e driver.Event) { reports = append(reports, e) })
	commitAnimations(h, anim)
	anim.Step(0)
	anim.Step(16 * time.Millisecond)
	for _, ev := range reports {
		h.tree.Dispatch(ev)
	}

	check := func(name string, v *AnimatedValue, want float64) {
		t.Helper()
		got, _, ok := anim.Value(v.AnimatedNodeID())
		if !ok || math.Abs(got-want) > 1e-3 {
			t.Errorf("%s = %v (ok=%v), want %v", name, got, ok, want)
		}
	}
	check("timing", timing, 10)
	check("spring", spring, 10)
	check("decay", decay, ProjectDecay(0, decayCfg))
	check("clamped", clamped, 300)
	check("stalled", stalled, 0.5)
	check("loop", loop, 10)
	check("stagger", staggerA, 1)
	check("staggerB", staggerB, 2)
	for name, answers := range done {
		if len(answers) != 1 || !answers[0] {
			t.Errorf("%s done = %v, want [true]", name, answers)
		}
	}
	if len(done) != 7 {
		t.Errorf("done calls for %d runs, want 7", len(done))
	}
	if anim.Running() {
		t.Error("a run still animates under reduced motion")
	}
}

// KeepTime keeps a run's timing under reduced motion, as HoldToConfirm's
// fill needs.
func TestStartAnimationKeepTimeUnderReduceMotion(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node { return View{} })
	h.tree.SetEnvironment(Environment{ReduceMotion: true})
	cx := h.root.Child()
	v := NewAnimatedValue(cx, 0)
	var done []bool
	a := Timing(v, 1, TimingConfig{Duration: time.Second})
	a.KeepTime = true
	cx.StartAnimation(a, func(finished bool) { done = append(done, finished) })

	var reports []driver.Event
	anim := driver.NewAnimator(func(e driver.Event) { reports = append(reports, e) })
	commitAnimations(h, anim)
	anim.Step(0)
	anim.Step(100 * time.Millisecond)
	if got, _, _ := anim.Value(v.AnimatedNodeID()); math.Abs(got-0.1) > 1e-3 {
		t.Fatalf("KeepTime value at 100ms = %v, want 0.1", got)
	}
	if len(done) != 0 || !anim.Running() {
		t.Fatalf("KeepTime done = %v running = %v, want waiting", done, anim.Running())
	}
	anim.Step(time.Second)
	for _, ev := range reports {
		h.tree.Dispatch(ev)
	}
	if got, _, _ := anim.Value(v.AnimatedNodeID()); got != 1 {
		t.Fatalf("KeepTime end value = %v, want 1", got)
	}
	if len(done) != 1 || !done[0] || anim.Running() {
		t.Fatalf("KeepTime done = %v running = %v, want [true] and stopped", done, anim.Running())
	}
}

// An endless run sends no AnimStart under reduced motion: its values stay
// put and done never runs.
func TestStartAnimationEndlessStaysStillUnderReduceMotion(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node { return View{} })
	h.tree.SetEnvironment(Environment{ReduceMotion: true})
	cx := h.root.Child()
	v := NewAnimatedValue(cx, 0.25)
	var done []bool
	run := cx.StartAnimation(Loop(Timing(v, 1, TimingConfig{Duration: time.Second}), 0),
		func(finished bool) { done = append(done, finished) })

	b := h.commit()
	anim := driver.NewAnimator(func(e driver.Event) { h.tree.Dispatch(e) })
	for _, it := range b.Items {
		if it.Kind != driver.ItemAnimation {
			continue
		}
		for _, op := range it.Animation() {
			if op.Kind == driver.AnimStart {
				t.Fatalf("endless run under reduced motion sent AnimStart %+v", op)
			}
		}
		anim.Apply(it.Animation())
	}
	anim.Step(0)
	anim.Step(time.Second)
	if got, _, _ := anim.Value(v.AnimatedNodeID()); got != 0.25 {
		t.Fatalf("endless value = %v, want 0.25", got)
	}
	if len(done) != 0 || anim.Running() {
		t.Fatalf("endless done = %v running = %v, want neither", done, anim.Running())
	}
	run.Stop()
	run.Stop()
	run.Reset()
}
