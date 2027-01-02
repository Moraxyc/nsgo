package core

import (
	"maps"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestRefHitTestFollowsClippingTransformsStackingAndDisabledAncestors(t *testing.T) {
	target, cover := new(Ref), new(Ref)
	var disabled *Signal[bool]
	var covering *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		disabled, covering = NewSignal(cx, false), NewSignal(cx, false)
		return View{Style: Style{Width: Pt(100), Height: Pt(100), Overflow: Hidden}, Disabled: disabled.Get,
			Children: []Node{
				View{Ref: target, Style: Style{Width: Pt(100), Height: Pt(100), Transform: Transform{TranslateX: 50}}},
				Show{When: covering.Get, Then: func(*Scope) Node {
					return View{Ref: cover, Style: Style{Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pt(100), Height: Pt(100)}}
				}},
			}}
	})
	h.commit()
	if local, ok := target.HitTest(Point{X: 60, Y: 20}); !ok || local != (Point{X: 10, Y: 20}) {
		t.Fatalf("transformed target = %v, %t", local, ok)
	}
	if _, ok := target.HitTest(Point{X: 120, Y: 20}); ok {
		t.Fatal("target escaped its clipping parent")
	}
	covering.Set(true)
	h.commit()
	if _, ok := target.HitTest(Point{X: 60, Y: 20}); ok {
		t.Fatal("target received a hit through a covering sibling")
	}
	if _, ok := cover.HitTest(Point{X: 60, Y: 20}); !ok {
		t.Fatal("frontmost view did not receive the hit")
	}
	disabled.Set(true)
	h.commit()
	if _, ok := cover.HitTest(Point{X: 60, Y: 20}); ok {
		t.Fatal("a disabled ancestor allowed a hit")
	}
}

func TestRefHitTestRespectsPointerEventsAndModalBoundaries(t *testing.T) {
	background, cover, modal := new(Ref), new(Ref), new(Ref)
	var shown *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		shown = NewSignal(cx, false)
		return View{Children: []Node{
			View{Ref: background, Style: Style{Width: Pt(100), Height: Pt(100)}},
			Overlay{PointerEvents: PointerEventsNone, Children: []Node{
				View{Ref: cover, Style: Style{Width: Pt(100), Height: Pt(100)}},
			}},
			Show{When: shown.Get, Then: func(*Scope) Node {
				return Modal{Children: []Node{View{Ref: modal, Style: Style{Width: Pt(100), Height: Pt(100)}}}}
			}},
		}}
	})
	h.commit()
	at := Point{X: 20, Y: 20}
	if _, ok := background.HitTest(at); !ok {
		t.Fatal("noninteractive overlay blocked the background")
	}
	if _, ok := cover.HitTest(at); ok {
		t.Fatal("pointer-events-none overlay received a hit")
	}
	shown.Set(true)
	h.commit()
	if _, ok := background.HitTest(at); ok {
		t.Fatal("background received a hit below a modal")
	}
	if _, ok := modal.HitTest(at); !ok {
		t.Fatal("modal content did not receive a hit")
	}
}

func TestPointerEventsBoxNoneClassLetsPressesThrough(t *testing.T) {
	below, layer, button, inBlocked := new(Ref), new(Ref), new(Ref), new(Ref)
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		fill := Style{Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pt(200), Height: Pt(100)}
		small := Style{Width: Pt(50), Height: Pt(50)}
		return View{Children: []Node{
			View{Ref: below, Style: fill},
			View{Ref: layer, TestID: "layer", Class: "pointer-events-box-none", Style: fill, Children: []Node{
				View{Ref: button, TestID: "button", Style: small},
			}},
			View{TestID: "blocked", Class: "pointer-events-none", Style: Style{Position: Absolute, Left: Pt(0), Top: Pt(100), Width: Pt(200)}, Children: []Node{
				View{TestID: "reopened", Class: "pointer-events-box-none", Children: []Node{
					View{Ref: inBlocked, TestID: "in", Style: small},
				}},
			}},
		}}
	})
	h.commit()
	if _, ok := layer.HitTest(Point{X: 120, Y: 20}); ok {
		t.Fatal("the box-none layer took the pointer")
	}
	if _, ok := below.HitTest(Point{X: 120, Y: 20}); !ok {
		t.Fatal("the box-none layer blocked the view under it")
	}
	if _, ok := button.HitTest(Point{X: 20, Y: 20}); !ok {
		t.Fatal("a view inside the box-none layer got no hit")
	}
	if _, ok := inBlocked.HitTest(Point{X: 20, Y: 120}); !ok {
		t.Fatal("box-none did not reopen a pointer-events-none ancestor to its children")
	}
	// The box value is the view's alone, and opens a none ancestor to box-none.
	for id, want := range map[string]PointerEvents{"layer": PointerEventsBoxNone, "button": PointerEventsAuto,
		"blocked": PointerEventsBoxNone, "reopened": PointerEventsBoxNone, "in": PointerEventsAuto} {
		if got := h.find(id).props.PointerEvents; got != want {
			t.Errorf("%s mounts %d, want %d", id, got, want)
		}
	}
}

func TestRefHitTestTracksScrollAndRejectsOtherSurfacesAndDeadRefs(t *testing.T) {
	scroll, outer, inner, foreign := new(Ref), new(Ref), new(Ref), new(Ref)
	var visible *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		visible = NewSignal(cx, true)
		return Show{When: visible.Get, Then: func(*Scope) Node {
			return Scroll{Ref: scroll, Style: Style{Width: Pt(100), Height: Pt(100)}, Children: []Node{
				View{Style: Style{Height: Pt(100)}},
				View{Ref: outer, Style: Style{Height: Pt(100)}, Children: []Node{
					View{Ref: inner, Style: Style{Width: Pt(100), Height: Pt(100)}},
				}},
			}}
		}}
	})
	h.commit()
	at := Point{X: 20, Y: 20}
	if _, ok := inner.HitTest(at); ok {
		t.Fatal("offscreen content received a hit")
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scroll.n.id, Point: Point{Y: 100}})
	h.commit()
	other := newHost(t, Size{Width: 300, Height: 200}, func(*Scope) Node { return View{Ref: foreign} })
	other.commit()
	hits := HitTest(at, nil, new(Ref), outer, foreign, inner)
	if len(hits) != 2 || hits[0].Ref != inner || hits[1].Ref != outer || hits[0].Position != at {
		t.Fatalf("scrolled hits = %+v", hits)
	}
	visible.Set(false)
	h.commit()
	if _, ok := inner.HitTest(at); ok {
		t.Fatal("removed reference received a hit")
	}
}

func TestDisabledAncestorSuppressesPressAndLongPress(t *testing.T) {
	var disabled *Signal[bool]
	presses, longPresses, pressUps := 0, 0, 0
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		disabled = NewSignal(cx, false)
		return View{Disabled: disabled.Get, Children: []Node{
			View{
				TestID:      "btn",
				OnPress:     func(PressEvent) { presses++ },
				OnLongPress: func(PressEvent) { longPresses++ },
				OnPressUp:   func(PressEvent) { pressUps++ },
			},
		}}
	})
	h.commit()
	btn := h.find("btn")
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: btn.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventLongPress, ID: btn.id})
	if presses != 1 || longPresses != 1 {
		t.Fatalf("enabled ancestor: presses=%d longPresses=%d, want 1/1", presses, longPresses)
	}
	disabled.Set(true)
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: btn.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: btn.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventLongPress, ID: btn.id})
	if presses != 1 || longPresses != 1 || pressUps != 1 {
		t.Fatalf("disabled ancestor: presses=%d longPresses=%d pressUps=%d, want 1/1/1", presses, longPresses, pressUps)
	}
}

func TestHitTestSamplesNativePresentationGeometryAndWatchLifecycle(t *testing.T) {
	target, wrapperChild, clipped, hiddenByOpacity, cover := new(Ref), new(Ref), new(Ref), new(Ref), new(Ref)
	var shown *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 240}, func(cx *Scope) Node {
		shown = NewSignal(cx, true)
		return View{Style: Style{Width: Pt(300), Height: Pt(240)}, Children: []Node{
			// Unclipped zero-size wrapper whose child still projects to a valid surface quad.
			View{Style: Style{Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pt(0), Height: Pt(0)}, Children: []Node{
				View{Ref: wrapperChild, Style: Style{Position: Absolute, Left: Pt(10), Top: Pt(170), Width: Pt(40), Height: Pt(30)}},
			}},
			View{Style: Style{Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pt(120), Height: Pt(80), Overflow: Hidden}, Children: []Node{
				View{Ref: clipped, Style: Style{Width: Pt(60), Height: Pt(40)}},
			}},
			Show{When: shown.Get, Then: func(*Scope) Node {
				return View{Ref: target, TestID: "target", Style: Style{Position: Absolute, Left: Pt(10), Top: Pt(100), Width: Pt(60), Height: Pt(40)}}
			}},
			View{Ref: hiddenByOpacity, Style: Style{Position: Absolute, Left: Pt(10), Top: Pt(100), Width: Pt(200), Height: Pt(60), Opacity: Alpha(0)}},
			View{Ref: cover, Style: Style{Position: Absolute, Left: Pt(220), Top: Pt(100), Width: Pt(40), Height: Pt(40)}, Disabled: func() bool { return true }},
		}}
	})
	var report func(driver.GeometrySnapshot)
	starts, stops := 0, 0
	h.tree.SetDevGeometrySource(func(next func(driver.GeometrySnapshot)) {
		if next == nil {
			stops++
			report = nil
		} else {
			starts++
			report = next
		}
	})
	// Ordinary commit does not activate native observation.
	if batch := h.commit(); batch.GeometryVersion != 0 || starts != 0 {
		t.Fatalf("ordinary commit started geometry observation: version=%d starts=%d", batch.GeometryVersion, starts)
	}

	// WatchPresentation acquires a scoped lease, sends a barrier, fires on changes, and stops when released.
	changes := 0
	stop := h.root.WatchPresentation(func() { changes++ })
	if starts != 1 || stops != 0 {
		t.Fatalf("WatchPresentation starts=%d stops=%d, want 1/0", starts, stops)
	}
	barrier := h.commit()
	if barrier == nil || barrier.GeometryVersion == 0 {
		t.Fatalf("WatchPresentation did not emit a versioned barrier: %+v", barrier)
	}

	frame := h.tree.devCommittedGeometryFrame()
	frame.Version = barrier.GeometryVersion
	// Simulate Apple/Web/Android MatrixFromQuad omitting zero-size wrappers.
	for _, n := range h.tree.nodes {
		if n != nil && !n.deleted && (n.frame.Size.Width == 0 || n.frame.Size.Height == 0) {
			delete(frame.Matrices, n.id)
			delete(frame.Sizes, n.id)
		}
	}
	// Native presentation moves target to (150, 100) with a 2x scale around its origin,
	// and slides clipped outside its clipping parent (at x=140).
	targetMatrix := driver.Translate3D(150, 100, 0).Mul(driver.Matrix3D{2, 0, 0, 0, 0, 2, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
	frame.Matrices[target.n.id] = targetMatrix
	frame.Sizes[target.n.id] = Size{Width: 60, Height: 40}
	frame.Bounds[target.n.id] = transformBounds(targetMatrix, Bounds{Size: Size{Width: 60, Height: 40}})
	clippedMatrix := driver.Translate3D(140, 10, 0)
	frame.Matrices[clipped.n.id] = clippedMatrix
	frame.Sizes[clipped.n.id] = Size{Width: 60, Height: 40}
	frame.Bounds[clipped.n.id] = transformBounds(clippedMatrix, Bounds{Size: Size{Width: 60, Height: 40}})

	report(frame)
	h.drain()
	if changes != 1 {
		t.Fatalf("WatchPresentation notified %d times, want 1", changes)
	}

	// Old committed origin misses; presented position hits with unprojected local coordinates.
	if _, ok := target.HitTest(Point{X: 25, Y: 115}); ok {
		t.Fatal("target still hit-tested at its old committed origin")
	}
	local, ok := target.HitTest(Point{X: 170, Y: 120})
	if !ok || math.Abs(float64(local.X-10)) > 1e-3 || math.Abs(float64(local.Y-10)) > 1e-3 {
		t.Fatalf("target presented HitTest = %v, %t; want (10,10), true", local, ok)
	}
	// Ref.Bounds retains committed layout geometry.
	if layout, ok := target.Bounds(); !ok || layout.Origin.X != 10 {
		t.Fatalf("Ref.Bounds changed under presentation snapshot: %v, %t", layout, ok)
	}
	// Opacity 0 sibling did not occlude target, while disabled foreground still occludes.
	if _, ok := target.HitTest(Point{X: 230, Y: 120}); ok {
		t.Fatal("disabled foreground view did not occlude animated target behind it")
	}
	// Clipped child moving outside its Overflow: Hidden parent stays unreachable.
	if _, ok := clipped.HitTest(Point{X: 150, Y: 20}); ok {
		t.Fatal("animated child escaped its clipping parent")
	}
	// Child inside a zero-size unclipped wrapper stays reachable when parent has no MatrixFromQuad.
	if loc, ok := wrapperChild.HitTest(Point{X: 20, Y: 180}); !ok || loc != (Point{X: 10, Y: 10}) {
		t.Fatalf("zero-size wrapper child HitTest = %v, %t; want (10,10), true", loc, ok)
	}

	// Releasing the only scoped watch stops native observation cleanly.
	stop()
	if stops != 1 {
		t.Fatalf("releasing WatchPresentation stopped observation %d times, want 1", stops)
	}

	// Recreating a node while unobserved rejects pre-barrier snapshots once observation restarts.
	oldID := target.n.id
	shown.Set(false)
	h.commit()
	shown.Set(true)
	h.commit()
	if target.n.id != oldID {
		t.Fatalf("fixture did not reuse node ID: old=%d new=%d", oldID, target.n.id)
	}
	stop = h.root.WatchPresentation(nil)
	defer stop()
	if starts != 2 {
		t.Fatalf("restarting WatchPresentation started %d times, want 2", starts)
	}
	stale := driver.GeometrySnapshot{
		Version:  barrier.GeometryVersion,
		Bounds:   maps.Clone(frame.Bounds),
		Matrices: maps.Clone(frame.Matrices),
		Sizes:    maps.Clone(frame.Sizes),
	}
	report(stale)
	h.drain()
	if _, ok := target.HitTest(Point{X: 170, Y: 120}); ok {
		t.Fatal("stale pre-barrier snapshot leaked onto reused node ID after restart")
	}
	nextBarrier := h.commit()
	fresh := stale
	fresh.Version = nextBarrier.GeometryVersion
	report(fresh)
	h.drain()
	if _, ok := target.HitTest(Point{X: 170, Y: 120}); !ok {
		t.Fatal("post-barrier native snapshot was rejected after restart")
	}
}

func TestHitTestSamplesAnimatedTransformTransitionLayoutAndKeyframesBetweenCommits(t *testing.T) {
	animRef, trRef, layoutRef, kfRef := new(Ref), new(Ref), new(Ref), new(Ref)
	var tx *AnimatedValue
	var moved, widened *Signal[bool]
	var cxRoot *Scope
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		cxRoot = cx
		tx = NewAnimatedValue(cx, 0)
		moved, widened = NewSignal(cx, false), NewSignal(cx, false)
		return View{Style: Style{Width: Pt(400), Height: Pt(300)}, Children: []Node{
			// 1. Native animation graph (AnimatedValue + Timing).
			View{Ref: animRef, Style: Style{
				Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pt(60), Height: Pt(40),
				Animated: &AnimatedStyle{TranslateX: tx},
			}},
			// 2. Style transition (Transform + Opacity).
			View{Ref: trRef, StyleFunc: func() Style {
				s := Style{
					Position: Absolute, Left: Pt(0), Top: Pt(60), Width: Pt(60), Height: Pt(40),
					Opacity:    Alpha(1),
					Transition: Transition{Duration: 400 * time.Millisecond, Easing: Linear},
				}
				if moved.Get() {
					s.Transform = Transform{TranslateX: 200}
					s.Opacity = Alpha(0)
				}
				return s
			}},
			// 3. Layout animation (AnimateLayout).
			View{Style: Style{Position: Absolute, Left: Pt(0), Top: Pt(120), Direction: Row}, Children: []Node{
				View{StyleFunc: func() Style {
					w := Points(0)
					if widened.Get() {
						w = 200
					}
					return Style{Width: Pt(w), Height: Pt(40)}
				}},
				View{Ref: layoutRef, Style: Style{Width: Pt(60), Height: Pt(40)}},
			}},
			// 4. Keyframe animation (TranslateX is in box widths: 2 * 50 = 100pt at 50% of 4*50=200pt).
			View{Ref: kfRef, Style: Style{
				Position: Absolute, Left: Pt(0), Top: Pt(180), Width: Pt(50), Height: Pt(40),
				Animation: KeyframeAnimation{
					Keyframes: CustomKeyframes(
						KeyframeStep{Offset: 0, TranslateX: 0},
						KeyframeStep{Offset: 1, TranslateX: 4},
					),
					Duration:   400 * time.Millisecond,
					Iterations: 1,
					Fill:       FillForwards,
				},
			}},
		}}
	})
	h.commit()

	// Start all animations WITHOUT any prior HitTest or DevTools call (cold start).
	cxRoot.StartAnimation(Timing(tx, 200, TimingConfig{Duration: 400 * time.Millisecond, Easing: BezierEasing(Linear)}), nil)
	moved.Set(true)
	widened.Set(true)
	layoutRef.AnimateLayout(LayoutAnimation{Update: &LayoutTransition{Curve: LayoutLinear, Duration: 400 * time.Millisecond}})
	h.commit()

	// Advance halfway (200ms of 400ms linear): all four views draw near X=100..160.
	h.clock.Advance(200 * time.Millisecond)

	// 1. AnimatedValue mid-animation: misses old X=20, hits X=120 with local X=20.
	if _, ok := animRef.HitTest(Point{X: 20, Y: 20}); ok {
		t.Fatal("animated view still hit-tested at starting position")
	}
	if local, ok := animRef.HitTest(Point{X: 120, Y: 20}); !ok || math.Abs(float64(local.X-20)) > 1 {
		t.Fatalf("animated view mid-flight HitTest = %v, %t; want local X~20", local, ok)
	}
	if layout, ok := animRef.Bounds(); !ok || layout.Origin.X != 0 {
		t.Fatalf("Ref.Bounds changed during animation: %v, %t", layout, ok)
	}

	// 2. Style transition mid-animation: still opacity 0.5 (>0) and translated to X=100.
	if local, ok := trRef.HitTest(Point{X: 120, Y: 80}); !ok || math.Abs(float64(local.X-20)) > 1 {
		t.Fatalf("style transition mid-flight HitTest = %v, %t; want local X~20", local, ok)
	}

	// 3. Layout animation mid-animation: drawn at X=100, not destination X=200.
	if _, ok := layoutRef.HitTest(Point{X: 220, Y: 140}); ok {
		t.Fatal("layout-animated view hit-tested at its destination before arriving")
	}
	if local, ok := layoutRef.HitTest(Point{X: 120, Y: 140}); !ok || math.Abs(float64(local.X-20)) > 1 {
		t.Fatalf("layout-animated view mid-flight HitTest = %v, %t; want local X~20", local, ok)
	}

	// 4. Keyframe animation mid-animation: drawn at X=100.
	if local, ok := kfRef.HitTest(Point{X: 120, Y: 200}); !ok || math.Abs(float64(local.X-20)) > 1 {
		t.Fatalf("keyframe view mid-flight HitTest = %v, %t; want local X~20", local, ok)
	}

	// Advance past completion (400ms): style transition reaches opacity 0 and stops taking hits.
	h.clock.Advance(250 * time.Millisecond)
	if _, ok := trRef.HitTest(Point{X: 220, Y: 80}); ok {
		t.Fatal("view that transitioned to opacity 0 still accepted a hit")
	}
	if local, ok := animRef.HitTest(Point{X: 220, Y: 20}); !ok || math.Abs(float64(local.X-20)) > 1 {
		t.Fatalf("animated view at end HitTest = %v, %t; want local X~20", local, ok)
	}
}
