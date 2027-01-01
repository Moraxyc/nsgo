package core

import (
	"slices"
	"testing"
	"time"
)

func TestRefTransitionTimeCountsFiniteKeyframes(t *testing.T) {
	var finite, endless, both, animLonger, unmounted Ref
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{Children: []Node{
			View{
				Ref: &finite,
				Style: Style{
					Width:  Pt(10),
					Height: Pt(10),
					Animation: KeyframeAnimation{
						Keyframes:  KeyframesSpin,
						Duration:   200 * time.Millisecond,
						Delay:      50 * time.Millisecond,
						Iterations: 1,
					},
				},
			},
			View{
				Ref: &endless,
				Style: Style{
					Width:  Pt(10),
					Height: Pt(10),
					Animation: KeyframeAnimation{
						Keyframes: KeyframesSpin,
						Duration:  200 * time.Millisecond,
					},
				},
			},
			View{
				Ref: &both,
				Style: Style{
					Width:      Pt(10),
					Height:     Pt(10),
					Transition: Transition{Duration: 300 * time.Millisecond},
					Animation: KeyframeAnimation{
						Keyframes:  KeyframesSpin,
						Duration:   200 * time.Millisecond,
						Delay:      50 * time.Millisecond,
						Iterations: 1,
					},
				},
			},
			View{
				Ref: &animLonger,
				Style: Style{
					Width:      Pt(10),
					Height:     Pt(10),
					Transition: Transition{Duration: 100 * time.Millisecond},
					Animation: KeyframeAnimation{
						Keyframes:  KeyframesSpin,
						Duration:   200 * time.Millisecond,
						Iterations: 2,
					},
				},
			},
		}}
	})
	h.commit()

	if got := finite.TransitionTime(); got != 250*time.Millisecond {
		t.Fatalf("finite keyframe TransitionTime = %v, want 250ms", got)
	}
	if got := endless.TransitionTime(); got != 0 {
		t.Fatalf("endless keyframe TransitionTime = %v, want 0", got)
	}
	if got := both.TransitionTime(); got != 300*time.Millisecond {
		t.Fatalf("transition > keyframe TransitionTime = %v, want 300ms", got)
	}
	if got := animLonger.TransitionTime(); got != 400*time.Millisecond {
		t.Fatalf("keyframe > transition TransitionTime = %v, want 400ms", got)
	}
	if got := unmounted.TransitionTime(); got != 0 {
		t.Fatalf("unmounted Ref.TransitionTime = %v, want 0", got)
	}
}

func TestOnTransitionEndWaitsForFiniteKeyframeAnimation(t *testing.T) {
	var active *Signal[bool]
	var endedAt []time.Duration
	var start time.Time

	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		active = NewSignal(cx, false)
		return View{
			TestID: "box",
			OnTransitionEnd: func() {
				endedAt = append(endedAt, cx.Now().Sub(start))
			},
			StyleFunc: func() Style {
				s := Style{Width: Pt(20), Height: Pt(20)}
				if active.Get() {
					s.Transition = Transition{Duration: 100 * time.Millisecond}
					s.Animation = KeyframeAnimation{
						Keyframes:  KeyframesSpin,
						Delay:      50 * time.Millisecond,
						Duration:   200 * time.Millisecond,
						Iterations: 2,
					}
				}
				return s
			},
		}
	})
	h.commit()
	start = h.clock.Now()
	active.Set(true)
	h.commit()
	if !h.tree.PendingTransitionEnds() {
		t.Fatal("expected PendingTransitionEnds while waiting on finite keyframe")
	}
	h.clock.Advance(449 * time.Millisecond)
	h.drain()
	if len(endedAt) != 0 {
		t.Fatalf("OnTransitionEnd fired early at %v, want 450ms", endedAt)
	}
	h.clock.Advance(1 * time.Millisecond)
	h.drain()
	if len(endedAt) != 1 || endedAt[0] != 450*time.Millisecond {
		t.Fatalf("OnTransitionEnd = %v, want [450ms]", endedAt)
	}
	if h.tree.PendingTransitionEnds() {
		t.Fatal("expected PendingTransitionEnds=false after callback ran")
	}
}

func TestAnimateLayoutOnEndAccountsForPhaseDelaysAndDurations(t *testing.T) {
	var wide *Signal[bool]
	box := &Ref{}
	var ended []time.Duration
	var start time.Time

	h := newHost(t, Size{Width: 200, Height: 200}, func(s *Scope) Node {
		wide = NewSignal(s, false)
		return View{
			Ref: box,
			StyleFunc: func() Style {
				w := Pt(40)
				if wide.Get() {
					w = Pt(120)
				}
				return Style{Width: w, Height: Pt(40)}
			},
		}
	})
	h.commit()
	start = h.clock.Now()

	box.AnimateLayout(LayoutAnimation{
		Create: &LayoutTransition{Curve: LayoutLinear, Delay: 100 * time.Millisecond, Duration: 150 * time.Millisecond},
		Update: &LayoutTransition{Curve: LayoutLinear, Delay: 400 * time.Millisecond, Duration: 500 * time.Millisecond},
		Delete: &LayoutTransition{Curve: LayoutLinear, Duration: 200 * time.Millisecond},
		OnEnd: func() {
			ended = append(ended, h.clock.Now().Sub(start))
		},
	})
	wide.Set(true)
	if h.commit() == nil {
		t.Fatal("expected a batch")
	}
	if !h.tree.PendingTransitionEnds() {
		t.Fatal("expected PendingTransitionEnds=true while waiting on LayoutAnimation.OnEnd")
	}
	h.clock.Advance(899 * time.Millisecond)
	h.drain()
	if len(ended) != 0 {
		t.Fatalf("LayoutAnimation.OnEnd fired early at %v, want 900ms", ended)
	}
	h.clock.Advance(1 * time.Millisecond)
	h.drain()
	if len(ended) != 1 || ended[0] != 900*time.Millisecond {
		t.Fatalf("LayoutAnimation.OnEnd = %v, want [900ms]", ended)
	}
	if h.tree.PendingTransitionEnds() {
		t.Fatal("expected PendingTransitionEnds=false after OnEnd ran")
	}

	// Under reduced motion, LayoutAnimation.OnEnd runs immediately (delay 0).
	h.tree.SetEnvironment(Environment{ReduceMotion: true})
	ended = nil
	start = h.clock.Now()
	box.AnimateLayout(LayoutAnimation{
		Update: &LayoutTransition{Curve: LayoutLinear, Delay: 400 * time.Millisecond, Duration: 500 * time.Millisecond},
		OnEnd: func() {
			ended = append(ended, h.clock.Now().Sub(start))
		},
	})
	wide.Set(false)
	h.commit()
	h.clock.Advance(0)
	h.drain()
	if len(ended) != 1 || ended[0] != 0 {
		t.Fatalf("reduced-motion OnEnd = %v, want [0]", ended)
	}
}

func TestAnimateLayoutRunsEveryOnEnd(t *testing.T) {
	var wide *Signal[bool]
	root, inner := &Ref{}, &Ref{}
	var ended []string
	var start time.Time
	h := newHost(t, Size{Width: 200, Height: 200}, func(s *Scope) Node {
		wide = NewSignal(s, false)
		return View{
			Ref: root,
			StyleFunc: func() Style {
				if wide.Get() {
					return Style{Width: Pt(120)}
				}
				return Style{Width: Pt(40)}
			},
			Children: []Node{Show{When: func() bool { return true }, Then: func(s *Scope) Node {
				return View{Ref: inner}
			}}},
		}
	})
	h.commit()
	animate := func(r *Ref, name string, d time.Duration) {
		r.AnimateLayout(LayoutAnimation{
			Update: &LayoutTransition{Curve: LayoutLinear, Duration: d},
			OnEnd:  func() { ended = append(ended, name+" "+h.clock.Now().Sub(start).String()) },
		})
	}
	start = h.clock.Now()
	animate(inner, "first", 500*time.Millisecond)
	animate(root, "second", 200*time.Millisecond)
	// One without OnEnd takes over the phases and drops nobody's end.
	root.AnimateLayout(LayoutAnimation{Update: &LayoutTransition{Curve: LayoutLinear, Duration: 300 * time.Millisecond}})
	wide.Set(true)
	h.commit()
	h.clock.Advance(299 * time.Millisecond)
	h.drain()
	if len(ended) != 0 {
		t.Fatalf("OnEnd ran early: %v", ended)
	}
	h.clock.Advance(time.Millisecond)
	h.drain()
	if want := []string{"first 300ms", "second 300ms"}; !slices.Equal(ended, want) {
		t.Fatalf("OnEnd = %v, want %v", ended, want)
	}
	// The next commit's animation runs its own end alone.
	ended = nil
	start = h.clock.Now()
	animate(root, "third", 100*time.Millisecond)
	wide.Set(false)
	h.commit()
	h.clock.Advance(time.Second)
	h.drain()
	if want := []string{"third 1s"}; !slices.Equal(ended, want) {
		t.Fatalf("OnEnd = %v, want %v", ended, want)
	}
}

func TestAnimateLayoutWithNothingToAnimateIsConsumed(t *testing.T) {
	box := &Ref{}
	var wide *Signal[bool]
	ended := 0
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		wide = NewSignal(cx, false)
		return View{Ref: box, TestID: "box", StyleFunc: func() Style {
			w := Pt(100)
			if wide.Get() {
				w = Pt(200)
			}
			return Style{Width: w, Height: Pt(10)}
		}}
	})
	h.commit()
	box.AnimateLayout(LayoutAnimation{
		Update: &LayoutTransition{Curve: LayoutLinear, Duration: 400 * time.Millisecond},
		OnEnd:  func() { ended++ },
	})
	if b := h.commit(); b != nil && len(b.Items) != 0 {
		t.Fatalf("empty layout animation batch has %d items", len(b.Items))
	}
	// Nothing moves, so there is nothing to wait for.
	h.clock.Advance(0)
	h.drain()
	if ended != 1 {
		t.Fatalf("OnEnd ran %d times right after an empty commit, want 1", ended)
	}
	if h.tree.PendingTransitionEnds() {
		t.Fatal("expected PendingTransitionEnds=false after the empty commit's OnEnd")
	}

	wide.Set(true)
	if b := h.commit(); b != nil {
		for _, it := range b.Items {
			if tr := it.Transition(); tr != nil {
				t.Fatalf("a later unrelated change carried a stale layout transition: %+v", tr)
			}
		}
	}
	if got := h.find("box").frame.Size.Width; got != 200 {
		t.Fatalf("the later change laid out at width %v, want 200 at once", got)
	}
	h.clock.Advance(time.Second)
	h.drain()
	if ended != 1 {
		t.Fatalf("OnEnd ran %d times after the later change, want 1", ended)
	}
}
