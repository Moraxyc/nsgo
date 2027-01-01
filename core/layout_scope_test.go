package core

import (
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// scopeHost lays out boxes of heights a test changes and tells what each frame of a commit animates on.
type scopeHost struct {
	*host
	refs    map[string]*Ref
	heights map[string]*Signal[Points]
}

// ref is the ref of the box id, made as the boxes are.
func (s *scopeHost) ref(id string) *Ref {
	if s.refs[id] == nil {
		s.refs[id] = &Ref{}
	}
	return s.refs[id]
}

// box is a box as tall as the test sets it, from height.
func (s *scopeHost) box(cx *Scope, id string, height Points) View {
	h := NewSignal(cx, height)
	s.heights[id] = h
	return View{TestID: id, Ref: s.ref(id), StyleFunc: func() Style { return Style{Height: Pt(h.Get()), FlexShrink: NoShrink} }}
}

// group is a view around children, by default as tall as they are.
func (s *scopeHost) group(id string, st Style, children ...Node) View {
	return View{TestID: id, Ref: s.ref(id), Style: st, Children: children}
}

func newScopeHost(t *testing.T, app func(s *scopeHost, cx *Scope) Node) *scopeHost {
	s := &scopeHost{refs: map[string]*Ref{}, heights: map[string]*Signal[Points]{}}
	s.host = newHost(t, Size{Width: 400, Height: 400}, func(cx *Scope) Node { return app(s, cx) })
	s.commit()
	return s
}

// updateOver is an Update of ms milliseconds.
func updateOver(ms int) LayoutAnimation {
	return LayoutAnimation{Update: &LayoutTransition{Curve: LayoutLinear, Duration: time.Duration(ms) * time.Millisecond}}
}

// moves are the milliseconds each view with a TestID that takes a frame in b moves over, 0 for one that lands at once.
func (s *scopeHost) moves(b *driver.MountBatch) map[string]int {
	out := map[string]int{}
	if b == nil {
		return out
	}
	for i := range b.Items {
		it := &b.Items[i]
		n := s.tree.node(it.ID)
		if it.Kind != driver.ItemFrame || n == nil || n.props.TestID == "" {
			continue
		}
		out[n.props.TestID] = 0
		if tr := it.Transition(); tr != nil {
			out[n.props.TestID] = int(tr.Duration / time.Millisecond)
		}
	}
	return out
}

func (s *scopeHost) wantMoves(t *testing.T, what string, want map[string]int) {
	t.Helper()
	if got := s.moves(s.commit()); !maps.Equal(got, want) {
		t.Errorf("%s: frames move over %v ms, want %v", what, got, want)
	}
}

// columns are two columns of a fixed size side by side: a card that holds a box with one below it, then a row beside the card whose foot stands on its lower edge, and an apart box with one below it.
func columns(s *scopeHost, cx *Scope) Node {
	column := Style{Width: Pt(200), Height: Pt(400)}
	return s.group("root", Style{Direction: Row},
		s.group("left", column,
			s.group("line", Style{Direction: Row},
				s.group("card", Style{Width: Pt(100)}, s.box(cx, "grows", 20), s.box(cx, "below", 20)),
				s.group("side", Style{Width: Pt(50), JustifyContent: JustifyEnd}, s.box(cx, "foot", 10))),
			s.box(cx, "after", 20)),
		s.group("right", column, s.box(cx, "apart", 20), s.box(cx, "apart below", 20)),
		View{TestID: "loose", StyleFunc: func() Style {
			return Style{Position: Absolute, Top: Pt(0), Left: Pt(0), Width: Pt(5), Height: Pt(s.heights["apart"].Get())}
		}})
}

// TestAnimateLayoutMovesWhatItPushes grows a box with a call: what it pushes and resizes moves with it, out to the column that keeps its size, and what else the commit changes lands at once.
func TestAnimateLayoutMovesWhatItPushes(t *testing.T) {
	s := newScopeHost(t, columns)
	pushed := map[string]int{"grows": 100, "below": 100, "card": 100, "line": 100, "side": 100, "foot": 100, "after": 100}
	s.ref("grows").AnimateLayout(updateOver(100))
	s.heights["grows"].Set(60)
	s.wantMoves(t, "alone", pushed)

	s.ref("grows").AnimateLayout(updateOver(100))
	s.heights["grows"].Set(20)
	s.heights["apart"].Set(40)
	s.clock.Advance(time.Minute)
	maps.Copy(pushed, map[string]int{"apart": 0, "apart below": 0, "loose": 0})
	s.wantMoves(t, "beside another change", pushed)

	// A call on what holds a change covers it, and a change outside is not its.
	s.clock.Advance(time.Minute)
	s.ref("right").AnimateLayout(updateOver(100))
	s.heights["apart"].Set(20)
	s.heights["below"].Set(40)
	s.wantMoves(t, "around a change", map[string]int{"apart": 100, "apart below": 100, "loose": 0, "below": 0, "card": 0, "line": 0, "side": 0, "foot": 0, "after": 0})
}

// TestAnimateLayoutCallsOfOneCommit makes several calls before one commit: each plays its own Update, one inside a view with another too, and those whose changes push the same views share the last one's.
func TestAnimateLayoutCallsOfOneCommit(t *testing.T) {
	s := newScopeHost(t, columns)
	left := func(ms int) map[string]int {
		return map[string]int{"grows": ms, "below": ms, "card": ms, "line": ms, "side": ms, "foot": ms, "after": ms}
	}
	s.ref("grows").AnimateLayout(updateOver(100))
	s.ref("apart").AnimateLayout(updateOver(300))
	s.heights["grows"].Set(60)
	s.heights["apart"].Set(60)
	want := left(100)
	maps.Copy(want, map[string]int{"apart": 300, "apart below": 300, "loose": 0})
	s.wantMoves(t, "apart", want)

	s.clock.Advance(time.Minute)
	s.ref("grows").AnimateLayout(updateOver(100))
	s.ref("root").AnimateLayout(updateOver(300))
	s.heights["grows"].Set(20)
	s.heights["apart"].Set(20)
	want = left(100)
	maps.Copy(want, map[string]int{"apart": 300, "apart below": 300, "loose": 300})
	s.wantMoves(t, "one inside the other", want)

	s.clock.Advance(time.Minute)
	s.ref("after").AnimateLayout(updateOver(100))
	s.ref("foot").AnimateLayout(updateOver(200))
	s.ref("grows").AnimateLayout(updateOver(300))
	s.heights["grows"].Set(60)
	s.heights["foot"].Set(20)
	s.heights["after"].Set(60)
	s.wantMoves(t, "pushing each other", left(300))
}

// TestAnimateLayoutPushes checks how a view with a call comes to push others, and that one placed absolutely does not.
func TestAnimateLayoutPushes(t *testing.T) {
	var margin *Signal[Points]
	var shown, late *Signal[bool]
	var made *Ref
	s := newScopeHost(t, func(s *scopeHost, cx *Scope) Node {
		margin, shown, late = NewSignal(cx, Points(0)), NewSignal(cx, true), NewSignal(cx, false)
		made = &Ref{}
		float := s.box(cx, "float", 20)
		float.Style.Position = Absolute
		return s.group("root", Style{Height: Pt(400)},
			float,
			View{TestID: "spaced", Ref: s.ref("spaced"), Style: Style{Height: Pt(20)}, StyleFunc: func() Style { return Style{Margin: Edges{Bottom: margin.Get()}} }},
			Show{When: shown.Get, Then: func(*Scope) Node { return View{TestID: "goes", Ref: s.ref("goes"), Style: Style{Height: Pt(20)}} }},
			Show{When: late.Get, Then: func(*Scope) Node { return View{TestID: "comes", Ref: made, Style: Style{Height: Pt(20)}} }},
			s.box(cx, "last", 20))
	})
	s.ref("spaced").AnimateLayout(updateOver(100))
	margin.Set(30)
	s.wantMoves(t, "a margin", map[string]int{"goes": 100, "last": 100})

	s.clock.Advance(time.Minute)
	s.ref("float").AnimateLayout(updateOver(100))
	s.heights["float"].Set(50)
	s.heights["last"].Set(50)
	s.wantMoves(t, "an absolute view", map[string]int{"float": 100, "last": 0})

	s.clock.Advance(time.Minute)
	gone := s.ref("goes").n.id
	s.ref("goes").AnimateLayout(LayoutAnimation{Update: updateOver(100).Update, Delete: updateOver(200).Update})
	shown.Set(false)
	b := s.commit()
	if got := s.moves(b); !maps.Equal(got, map[string]int{"last": 100}) {
		t.Errorf("a view that goes: frames move over %v ms, want last over 100", got)
	}
	left := false
	for i := range b.Items {
		if it := &b.Items[i]; it.Kind == driver.ItemDelete && it.ID == gone {
			left = it.Transition() != nil && it.Transition().Duration == 200*time.Millisecond
		}
	}
	if !left {
		t.Error("the view that goes does not leave on its call's Delete")
	}

	// One that comes in the commit has its ref once its Show has built it.
	s.clock.Advance(time.Minute)
	late.Set(true)
	s.drain()
	made.AnimateLayout(updateOver(100))
	s.wantMoves(t, "a view that comes", map[string]int{"comes": 0, "last": 100})
}

// TestAnimateLayoutInALaterRound makes the call from an OnLayout handler, whose change the commit lays out in another round, after one in which other views moved.
func TestAnimateLayoutInALaterRound(t *testing.T) {
	var open *Signal[bool]
	s := newScopeHost(t, func(s *scopeHost, cx *Scope) Node {
		open = NewSignal(cx, false)
		region := s.box(cx, "region", 0)
		region.Style.Overflow = Hidden
		region.Children = []Node{Show{When: open.Get, Then: func(*Scope) Node {
			return View{Style: Style{Height: Pt(80), FlexShrink: NoShrink}, OnLayout: func(b Bounds) {
				s.ref("region").AnimateLayout(updateOver(100))
				s.heights["region"].Set(b.Size.Height)
			}}
		}}}
		return s.group("root", Style{Height: Pt(400)}, region, s.box(cx, "below", 20),
			s.group("apart column", Style{Position: Absolute, Top: Pt(0), Left: Pt(0), Width: Pt(50), Height: Pt(50)}, s.box(cx, "apart", 20)))
	})
	open.Set(true)
	s.heights["apart"].Set(40)
	s.wantMoves(t, "opening", map[string]int{"region": 100, "below": 100, "apart": 0})
}

// TestAnimateLayoutIsForOneCommit makes a call whose commit moves nothing: its OnEnd runs then, and the next change lands at once.
func TestAnimateLayoutIsForOneCommit(t *testing.T) {
	s := newScopeHost(t, columns)
	ended := 0
	a := updateOver(100)
	a.OnEnd = func() { ended++ }
	s.ref("grows").AnimateLayout(a)
	if got := s.moves(s.commit()); len(got) != 0 {
		t.Fatalf("frames moved without a change: %v", got)
	}
	s.clock.Advance(0)
	s.drain()
	if ended != 1 {
		t.Errorf("OnEnd ran %d times at once, want 1", ended)
	}
	s.heights["grows"].Set(60)
	s.wantMoves(t, "a later change", map[string]int{"grows": 0, "below": 0, "card": 0, "line": 0, "side": 0, "foot": 0, "after": 0})
	s.clock.Advance(time.Second)
	s.drain()
	if ended != 1 {
		t.Errorf("OnEnd ran %d times, want 1", ended)
	}
}

// TestAnimateLayoutEndsEachCall checks when each OnEnd runs: once its own call's animation is over, that of the last call for those that push the same views, and at once under reduced motion or for a view that is not mounted.
func TestAnimateLayoutEndsEachCall(t *testing.T) {
	var ended []string
	s := newScopeHost(t, columns)
	start := s.clock.Now()
	animate := func(r *Ref, name string, ms int) {
		a := updateOver(ms)
		a.OnEnd = func() { ended = append(ended, fmt.Sprintf("%s %d", name, s.clock.Now().Sub(start).Milliseconds())) }
		r.AnimateLayout(a)
	}
	run := func(what string, want ...string) {
		t.Helper()
		s.commit()
		for range 40 {
			s.clock.Advance(10 * time.Millisecond)
			s.drain()
		}
		if fmt.Sprint(ended) != fmt.Sprint(want) {
			t.Errorf("%s: OnEnd ran for %v, want %v", what, ended, want)
		}
		ended, start = nil, s.clock.Now()
	}
	animate(s.ref("apart"), "apart", 300)
	animate(s.ref("grows"), "grows", 100)
	s.heights["grows"].Set(60)
	s.heights["apart"].Set(60)
	run("apart", "grows 100", "apart 300")

	animate(s.ref("after"), "after", 300)
	animate(s.ref("grows"), "grows", 100)
	s.heights["grows"].Set(20)
	run("pushing each other", "after 100", "grows 100")

	animate(&Ref{}, "unmounted", 300)
	if fmt.Sprint(ended) != "[unmounted 0]" {
		t.Errorf("unmounted: OnEnd ran for %v before the call returned", ended)
	}
	(&Ref{}).AnimateLayout(updateOver(100))
	(*Ref)(nil).AnimateLayout(updateOver(100))
	s.heights["grows"].Set(60)
	s.heights["apart"].Set(20)
	for id, ms := range s.moves(s.commit()) {
		if ms != 0 {
			t.Errorf("a call on an unmounted view moves %s over %d ms", id, ms)
		}
	}
	ended = nil

	s.tree.SetEnvironment(Environment{ReduceMotion: true})
	s.commit()
	start = s.clock.Now()
	animate(s.ref("grows"), "reduced", 300)
	s.heights["grows"].Set(20)
	for id, ms := range s.moves(s.commit()) {
		if ms != 0 {
			t.Errorf("reduced motion: %s moves over %d ms", id, ms)
		}
	}
	s.clock.Advance(0)
	s.drain()
	if fmt.Sprint(ended) != "[reduced 0]" {
		t.Errorf("reduced motion: OnEnd ran for %v, want it at once", ended)
	}
}

// TestAnimateLayoutEndsAfterItsOwnTravel grows a view far and one apart from it a little on the same spring: each OnEnd waits for as far as its own call moves a view, and a call that shares the views of another for as far as either does.
func TestAnimateLayoutEndsAfterItsOwnTravel(t *testing.T) {
	s := newScopeHost(t, columns)
	spring := &LayoutTransition{Curve: LayoutSpring, Response: 180 * time.Millisecond, DampingRatio: 1}
	start := s.clock.Now()
	ended := map[string]time.Duration{}
	for _, id := range []string{"grows", "after", "apart"} {
		s.ref(id).AnimateLayout(LayoutAnimation{Update: spring, OnEnd: func() { ended[id] = s.clock.Now().Sub(start) }})
	}
	s.heights["grows"].Set(320)
	s.heights["apart"].Set(30)
	s.commit()
	for range 1000 {
		s.clock.Advance(time.Millisecond)
		s.drain()
	}
	far, near := spring.EndFor(300), spring.EndFor(10)
	for id, want := range map[string]time.Duration{"grows": far, "after": far, "apart": near} {
		if got := ended[id]; got < want || got > want+time.Millisecond {
			t.Errorf("%s: OnEnd ran after %v, want %v", id, got, want)
		}
	}
	if far <= near {
		t.Errorf("a spring over 300 pt takes %v and one over 10 pt %v, want longer", far, near)
	}
}

// TestAnimateLayoutTakesAnchoredOverlays moves an overlay with the anchor a call pushes, and lands one whose anchor another change moves.
func TestAnimateLayoutTakesAnchoredOverlays(t *testing.T) {
	s := newScopeHost(t, func(s *scopeHost, cx *Scope) Node {
		tip := func(id, anchor string) Node {
			return Overlay{TestID: id, Anchor: s.ref(anchor), Children: []Node{View{Style: Style{Width: Pt(30), Height: Pt(10)}}}}
		}
		return Group{columns(s, cx), tip("tip", "after"), tip("apart tip", "apart below")}
	})
	s.ref("grows").AnimateLayout(updateOver(100))
	s.heights["grows"].Set(60)
	s.heights["apart"].Set(60)
	got := s.moves(s.commit())
	if ms, ok := got["tip"]; !ok || ms != 100 {
		t.Errorf("the overlay of a pushed anchor moves over %d ms, want 100 (%v)", ms, got)
	}
	if ms, ok := got["apart tip"]; !ok || ms != 0 {
		t.Errorf("the overlay of the other anchor moves over %d ms, want it at once (%v)", ms, got)
	}
}

// TestAnimateLayoutLandsWhatWasHidden hides and shows a panel beside a pane with a call: the pane moves over and back, while the panel, which has an empty frame as long as it is hidden, lands at once with what it holds instead of growing out of the corner.
func TestAnimateLayoutLandsWhatWasHidden(t *testing.T) {
	for _, own := range []bool{false, true} {
		t.Run(fmt.Sprintf("own transition %v", own), func(t *testing.T) {
			var shown *Signal[bool]
			s := newScopeHost(t, func(s *scopeHost, cx *Scope) Node {
				shown = NewSignal(cx, true)
				return s.group("row", Style{Direction: Row, Width: Pt(400), Height: Pt(100)},
					s.group("pane", Style{FlexGrow: 1}),
					View{TestID: "panel", StyleFunc: func() Style {
						st := Style{Width: Pt(100), Padding: All(10)}
						if own {
							st.Transition = Transition{Properties: TransitionLayout, Duration: 50 * time.Millisecond}
						}
						if !shown.Get() {
							st.Display = DisplayNone
						}
						return st
					}, Children: []Node{s.box(cx, "inside", 20)}})
			})
			for range 2 {
				for _, on := range []bool{false, true} {
					s.clock.Advance(time.Minute)
					s.ref("row").AnimateLayout(updateOver(100))
					shown.Set(on)
					s.wantMoves(t, fmt.Sprintf("shown %v", on), map[string]int{"pane": 100, "panel": 0, "inside": 0})
				}
			}

			// Once it shows, it moves as any other view.
			s.clock.Advance(time.Minute)
			s.ref("inside").AnimateLayout(updateOver(100))
			s.heights["inside"].Set(40)
			s.wantMoves(t, "later", map[string]int{"inside": 100})
		})
	}
}
