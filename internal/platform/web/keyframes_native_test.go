//go:build js && wasm

package web

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// motionProbe opens a surface in a page and returns a way to mount items in it.
func motionProbe(t *testing.T) (*surface, func(items ...driver.MountItem)) {
	t.Helper()
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-motion")
	setStyle(mount, map[string]string{"width": "600px", "height": "400px"})
	doc.Get("body").Call("appendChild", mount)
	s := open(func(*core.Scope) core.Node { return core.View{Style: core.Style{Height: core.Pt(300)}} }, Options{Mount: "#nsgo-motion"}, nil)
	t.Cleanup(func() { s.engine.Close(); mount.Call("remove") })
	for deadline := time.Now().Add(5 * time.Second); s.root == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no root")
		}
	}
	return s, func(items ...driver.MountItem) {
		s.mount(&driver.MountBatch{Items: items})
	}
}

// motionView mounts a 50 by 50 view with style vs.
func motionView(s *surface, mount func(...driver.MountItem), id driver.NodeID, vs driver.ViewStyle) *view {
	mount(driver.MountItem{Kind: driver.ItemCreate, ID: id, View: driver.KindView}, driver.MountItem{Kind: driver.ItemViewStyle, ID: id, ViewStyle: &vs},
		driver.MountItem{Kind: driver.ItemInsert, ID: id, Parent: s.root.id},
		driver.MountItem{Kind: driver.ItemFrame, ID: id, Frame: driver.Bounds{Size: driver.Size{Width: 50, Height: 50}}})
	return s.view(id)
}

func setReducedMotion(s *surface, on bool) {
	s.envPin = nil
	env := s.env
	env.ReduceMotion = on
	s.applyEnvChange(env)
}

// TestKeyframesSurviveOpacityChanges checks that a new opacity leaves an endless animation where it is and does not play a finished one again.
func TestKeyframesSurviveOpacityChanges(t *testing.T) {
	s, mount := motionProbe(t)
	const duration = 200 * time.Millisecond
	// waitEnd waits for the browser's animation clock to reach the end, which can lag wall time on a busy machine.
	waitEnd := func(t *testing.T, v *view) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			done := len(v.running) > 0
			for _, a := range v.running {
				if a.Get("playState").String() != "finished" && a.Get("currentTime").Float() < float64(duration/time.Millisecond) {
					done = false
				}
			}
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the animation did not reach its end")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	for i, iterations := range []int{1, 0} {
		vs := driver.DefaultViewStyle
		vs.Animation = driver.KeyframeAnimation{Keyframes: driver.CustomKeyframes(driver.KeyframeStep{Offset: 0, Opacity: driver.Alpha(0)}, driver.KeyframeStep{Offset: 1, TranslateX: 1}),
			Duration: duration, Iterations: iterations}
		v := motionView(s, mount, driver.NodeID(1000+i), vs)
		waitEnd(t, v)
		next := vs
		next.Opacity = 0.5
		mount(driver.MountItem{Kind: driver.ItemViewStyle, ID: v.id, ViewStyle: &next})
		for _, a := range v.running {
			if state := a.Get("playState").String(); iterations == 1 && state != "finished" {
				t.Errorf("the finished animation is %s after an opacity change", state)
			}
			// The clock is a sum of floats, so an animation at its end can read 199.99999999999196 ms.
			if at := a.Get("currentTime").Float(); at < float64(duration/time.Millisecond)-0.001 {
				t.Errorf("iterations %d: the animation is at %v ms after an opacity change at its end", iterations, at)
			}
		}
		first := v.running[1].Get("effect").Call("getKeyframes").Index(0).Get("opacity").String()
		if first != "-0.5" {
			t.Errorf("the first step fades by %s over an opacity of 0.5, want -0.5", first)
		}
	}
}

// TestReducedMotionStyles checks that a style's transition shows at once under reduced motion.
func TestReducedMotionStyles(t *testing.T) {
	s, mount := motionProbe(t)
	setReducedMotion(s, true)
	vs := driver.DefaultViewStyle
	vs.Transition = driver.Transition{Duration: time.Second}
	v := motionView(s, mount, 1000, vs)
	opacity := func() float64 {
		return js.Global().Call("parseFloat", js.Global().Call("getComputedStyle", v.el).Get("opacity")).Float()
	}
	opacity() // styled once, so that a change has something to move from
	set := func(to float32) {
		next := vs
		next.Opacity = to
		mount(driver.MountItem{Kind: driver.ItemViewStyle, ID: v.id, ViewStyle: &next})
	}
	set(0)
	if o := opacity(); o != 0 {
		t.Errorf("opacity %v after a change to 0 under reduced motion", o)
	}
	setReducedMotion(s, false)
	opacity()
	set(1)
	if o := opacity(); o > 0.9 {
		t.Errorf("opacity %v at once after reduced motion turned off, want a transition", o)
	}
}

// TestReducedMotionKeyframes checks that running keyframes stop when reduced motion turns on, and that only endless ones resume.
func TestReducedMotionKeyframes(t *testing.T) {
	s, mount := motionProbe(t)
	vs := driver.DefaultViewStyle
	vs.Animation = driver.KeyframeAnimation{Keyframes: driver.KeyframesSpin}
	loop := motionView(s, mount, 1000, vs)
	vs.Animation.Iterations = 1
	once := motionView(s, mount, 1001, vs)
	vs.Animation.Fill = driver.FillForwards
	held := motionView(s, mount, 1002, vs)
	runs := func(v *view) bool { return v.el.Call("getAnimations").Length() > 0 }
	if !runs(loop) || !runs(once) {
		t.Fatal("the keyframes do not run")
	}
	setReducedMotion(s, true)
	if runs(loop) || runs(once) {
		t.Error("keyframes run after reduced motion turned on")
	}
	setReducedMotion(s, false)
	if !runs(loop) {
		t.Error("the endless keyframes do not resume")
	}
	if runs(once) {
		t.Error("the finite keyframes play again")
	}
	if len(held.running) == 0 || held.running[0].Get("playState").String() != "finished" || !runs(held) {
		t.Error("the keyframes that fill forwards are not held at their last step")
	}
}
