package core

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// finger reports finger 0 at p in phase at time ms.
func finger(phase GesturePhase, p Point, ms int) driver.Event {
	return driver.Event{Kind: driver.EventTouch, Phase: phase, Time: time.Duration(ms) * time.Millisecond,
		Touches: []Touch{{ID: 0, PagePosition: p, Changed: true}}}
}

func TestTouchesReachTheViewsAroundTheFinger(t *testing.T) {
	var heard []string
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{TestID: "outer", Style: Style{Padding: All(20)},
			OnTouch: func(e TouchEvent) {
				heard = append(heard, fmt.Sprintf("outer %v %v", e.Phase, e.Touches[0].Position))
			},
			Children: []Node{View{TestID: "inner", Style: Style{Height: Pt(50)},
				OnTouch: func(e TouchEvent) {
					heard = append(heard, fmt.Sprintf("inner %v %v", e.Phase, e.Touches[0].Position))
				}}}}
	})
	h.commit()
	if !h.find("inner").events().Has(driver.EventTouch) {
		t.Fatal("a view with OnTouch does not report touches")
	}
	h.tree.Dispatch(finger(GestureBegan, Point{X: 30, Y: 40}, 0))
	h.tree.Dispatch(finger(GestureEnded, Point{X: 35, Y: 40}, 10))
	want := []string{"inner 1 {10 20}", "outer 1 {30 40}", "inner 3 {15 20}", "outer 3 {35 40}"}
	if !slices.Equal(heard, want) {
		t.Fatalf("heard %q, want %q", heard, want)
	}
	if !(driver.Event{Kind: driver.EventTouch, Phase: GestureChanged}).Mergeable() || (driver.Event{Kind: driver.EventTouch, Phase: GestureEnded}).Mergeable() {
		t.Fatal("only touch moves merge")
	}
}

func TestElementResponderPropReportsTouchResponder(t *testing.T) {
	var el *Element
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		el = NewElementOf(cx, ElementView)
		el.SetProps(PropTestID("view"), PropResponder(&Responder{Claims: []TouchClaim{{}}}))
		return el
	})
	h.commit()
	if !h.find("view").props.TouchResponder {
		t.Error("a responder with claims set by its prop is not reported")
	}
	el.SetProps(PropResponder(nil))
	h.commit()
	if h.find("view").props.TouchResponder {
		t.Error("the responder is still reported once its prop is cleared")
	}
}

func TestViewPropsReportTouchResponders(t *testing.T) {
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{Children: []Node{
			View{TestID: "responder", Responder: &Responder{Claims: []TouchClaim{{}}}},
			View{TestID: "observer", OnTouch: func(TouchEvent) {}},
			View{TestID: "empty", Responder: &Responder{}},
		}}
	})
	h.commit()
	for _, tc := range []struct {
		id   string
		want bool
	}{
		{"responder", true},
		{"observer", false},
		{"empty", false},
	} {
		if got := h.find(tc.id).props.TouchResponder; got != tc.want {
			t.Errorf("%s TouchResponder = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestTheResponderIsNegotiatedAsReactNativeDoes(t *testing.T) {
	var log []string
	responder := func(name string, claims []TouchClaim) *Responder {
		say := func(what string) func(ResponderEvent) {
			return func(e ResponderEvent) { log = append(log, fmt.Sprintf("%s %s %v", name, what, e.Gesture.Delta)) }
		}
		return &Responder{Claims: claims, OnGrant: say("grant"), OnReject: say("reject"), OnMove: say("move"),
			OnRelease: say("release"), OnTerminate: say("terminate")}
	}
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		// The list claims a move of more than 10 points before the row
		// inside it, which claims the touches as they start.
		far := func(e ResponderEvent) bool { return e.Gesture.Delta.Y > 10 }
		return View{TestID: "list", Responder: responder("list", []TouchClaim{{OnMove: true, Capture: true, Ask: far}}),
			Children: []Node{View{TestID: "row", Style: Style{Height: Pt(50), Active: &Style{Opacity: Alpha(0.5)}},
				Responder: responder("row", []TouchClaim{{}})}}}
	})
	h.commit()
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	if h.find("row").states&statePressed == 0 {
		t.Error("the responder is not held pressed")
	}
	h.tree.Dispatch(finger(GestureChanged, Point{X: 20, Y: 25}, 16))
	h.tree.Dispatch(finger(GestureChanged, Point{X: 20, Y: 40}, 32))
	h.tree.Dispatch(finger(GestureChanged, Point{X: 20, Y: 50}, 48))
	h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 50}, 64))
	want := []string{
		"row grant {0 0}", "row move {0 5}",
		"row terminate {0 20}", "list grant {0 0}", "list move {0 0}",
		"list move {0 10}", "list release {0 10}",
	}
	if !slices.Equal(log, want) {
		t.Fatalf("log %q\nwant %q", log, want)
	}
	b := h.commit()
	var blocks []NodeID
	for _, it := range b.Items {
		if it.Kind == driver.ItemBlockNative {
			blocks = append(blocks, it.ID)
		}
	}
	if !slices.Equal(blocks, []NodeID{h.find("row").id, h.find("list").id, 0}) {
		t.Fatalf("blocks %v", blocks)
	}
	if h.find("row").states&statePressed != 0 || h.find("list").states&statePressed != 0 {
		t.Error("a view stays pressed after the touches ended")
	}
}

func TestAResponderThatKeepsTheTouchesRejectsAClaim(t *testing.T) {
	var log []string
	say := func(what string) func(ResponderEvent) { return func(ResponderEvent) { log = append(log, what) } }
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{Responder: &Responder{Claims: []TouchClaim{{OnMove: true, Capture: true}}, OnGrant: say("outer grant"),
			OnReject: say("outer reject")},
			Children: []Node{View{Style: Style{Height: Pt(50)}, Responder: &Responder{Claims: []TouchClaim{{}}, Keep: true,
				OnGrant: say("inner grant"), OnTerminate: say("inner terminate")}}}}
	})
	h.commit()
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	h.tree.Dispatch(finger(GestureChanged, Point{X: 20, Y: 40}, 16))
	if want := []string{"inner grant", "outer reject"}; !slices.Equal(log, want) {
		t.Fatalf("log %q, want %q", log, want)
	}
}

// A platform may lose the end of a touch, such as a button let go outside the
// window: the next press is a touch of its own and ends nothing.
func TestAPressEndsAResponderWhoseReleaseWasLost(t *testing.T) {
	var log []string
	say := func(what string) func(ResponderEvent) {
		return func(ResponderEvent) { log = append(log, what) }
	}
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{Children: []Node{
			View{TestID: "handle", Style: Style{Height: Pt(50)}, Responder: &Responder{Claims: []TouchClaim{{OnMove: true}}, Keep: true,
				OnGrant: say("grant"), OnStart: say("start"), OnMove: say("move"), OnRelease: say("release"), OnTerminate: say("terminate")}},
			View{Style: Style{Height: Pt(50)}, OnTouch: func(e TouchEvent) { log = append(log, fmt.Sprintf("below %v", e.Phase)) }}}}
	})
	h.commit()
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	h.tree.Dispatch(finger(GestureChanged, Point{X: 20, Y: 60}, 16))
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 70}, 900))
	h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 70}, 950))
	if want := []string{"grant", "move", "terminate", "below 1", "below 3"}; !slices.Equal(log, want) {
		t.Fatalf("log = %q, want %q", log, want)
	}
	if h.find("handle").states&statePressed != 0 {
		t.Fatal("the handle is still held pressed")
	}
}

func TestAViewWhosePanActivatesBecomesTheResponder(t *testing.T) {
	var log []string
	say := func(what string) func(ResponderEvent) { return func(ResponderEvent) { log = append(log, what) } }
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{Responder: &Responder{Claims: []TouchClaim{{}}, OnGrant: say("outer grant"), OnTerminate: say("outer terminate")},
			Children: []Node{View{TestID: "slider", Style: Style{Height: Pt(50)},
				PanActivation: PanActivation{ActiveOffsetX: 10, FailOffsetY: 10},
				Responder: &Responder{Claims: []TouchClaim{{OnPan: true}, {}}, OnGrant: say("slider grant"),
					OnRelease: say("slider release")}}}}
	})
	h.commit()
	slider := h.find("slider")
	if !slider.events().Has(driver.EventPan) || slider.props.PanActivation.ActiveOffsetX != 10 {
		t.Fatal("a view claiming on its pan does not follow pans")
	}
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	h.tree.Dispatch(finger(GestureChanged, Point{X: 35, Y: 20}, 16))
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: slider.id, Phase: GestureBegan, Point: Point{X: 15, Y: 0}})
	h.tree.Dispatch(finger(GestureEnded, Point{X: 40, Y: 20}, 32))
	want := []string{"outer grant", "outer terminate", "slider grant", "slider release"}
	if !slices.Equal(log, want) {
		t.Fatalf("log %q, want %q", log, want)
	}
}

func TestCaptureRunsFirstAndAResponderMayLetNativeDragsGo(t *testing.T) {
	var heard []string
	note := func(s string, stop bool) func(TouchEvent) {
		return func(e TouchEvent) {
			heard = append(heard, s)
			if stop {
				e.StopPropagation()
			}
		}
	}
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{OnTouchCapture: note("outer capture", false), OnTouch: note("outer", false),
			Children: []Node{View{TestID: "inner", Style: Style{Height: Pt(50)}, OnTouchCapture: note("inner capture", false),
				OnTouch:   note("inner", true),
				Responder: &Responder{Claims: []TouchClaim{{}}, BlockNative: func(ResponderEvent) bool { return false }}}}}
	})
	h.commit()
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	if want := []string{"outer capture", "inner capture", "inner"}; !slices.Equal(heard, want) {
		t.Errorf("heard %q, want %q", heard, want)
	}
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemBlockNative && it.ID != 0 {
			t.Error("a responder whose BlockNative says no blocked the scroll views")
		}
	}
}

func blockNativeIDs(b *driver.MountBatch) []NodeID {
	var ids []NodeID
	for _, it := range b.Items {
		if it.Kind == driver.ItemBlockNative {
			ids = append(ids, it.ID)
		}
	}
	return ids
}

func TestResponderDiscardMidDragClearsStateAndEmitsUnblock(t *testing.T) {
	for _, finish := range []struct {
		name   string
		events []driver.Event
	}{
		{
			name: "move_then_end",
			events: []driver.Event{
				finger(GestureChanged, Point{X: 25, Y: 25}, 16),
				finger(GestureEnded, Point{X: 30, Y: 25}, 32),
			},
		},
		{
			name: "cancel",
			events: []driver.Event{
				finger(GestureCancelled, Point{X: 25, Y: 25}, 16),
			},
		},
	} {
		t.Run(finish.name, func(t *testing.T) {
			var visible *Signal[bool]
			var log []string
			var outerPhases []TouchPhase
			say := func(what string) func(ResponderEvent) {
				return func(ResponderEvent) { log = append(log, what) }
			}
			h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
				visible = NewSignal(cx, true)
				return View{
					TestID: "outer",
					OnTouch: func(e TouchEvent) {
						outerPhases = append(outerPhases, e.Phase)
					},
					Children: []Node{
						Show{When: visible.Get, Then: func(*Scope) Node {
							return View{
								TestID: "child",
								Style:  Style{Height: Pt(50)},
								Responder: &Responder{
									Claims:      []TouchClaim{{}},
									OnGrant:     say("grant"),
									OnStart:     say("start"),
									OnMove:      say("move"),
									OnEnd:       say("end"),
									OnRelease:   say("release"),
									OnTerminate: say("terminate"),
								},
							}
						}},
					},
				}
			})
			h.commit()
			child := h.find("child")
			outer := h.find("outer")

			h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
			if got := blockNativeIDs(h.commit()); !slices.Equal(got, []NodeID{child.id}) {
				t.Fatalf("blocks after grant = %v, want [%d]", got, child.id)
			}
			if h.tree.touches.responder != child || h.tree.touches.blocking != child {
				t.Fatalf("expected child as active responder and blocking node")
			}

			// Unmount and commit the active responder mid-drag.
			visible.Set(false)
			discardBatch := h.commit()
			if got := blockNativeIDs(discardBatch); !slices.Equal(got, []NodeID{0}) {
				t.Fatalf("blocks on discard commit = %v, want [0]", got)
			}
			if h.tree.touches.responder != nil || h.tree.touches.blocking != nil {
				t.Fatalf("responder=%v blocking=%v after discard, want nil", h.tree.touches.responder, h.tree.touches.blocking)
			}
			if got := h.tree.touches.paths[0]; !slices.Equal(got, []*node{outer}) {
				t.Fatalf("touch path after discard = %v, want [outer]", got)
			}

			// Subsequent touch events must not panic or invoke discarded responder callbacks.
			logBefore := len(log)
			for _, ev := range finish.events {
				h.tree.Dispatch(ev)
			}
			if len(log) != logBefore {
				t.Fatalf("discarded responder received callbacks: %v", log[logBefore:])
			}
			if len(h.tree.touches.last.Touches) != 0 {
				t.Fatalf("s.last was not cleared after touch finished: %+v", h.tree.touches.last)
			}
			if len(outerPhases) != 1+len(finish.events) {
				t.Fatalf("outer heard %v, want %d touch phases", outerPhases, 1+len(finish.events))
			}
		})
	}
}

func TestTouchResponderDeadOwnerGuardReleasesWithoutPanic(t *testing.T) {
	var childScope *Scope
	var log []string
	say := func(what string) func(ResponderEvent) {
		return func(ResponderEvent) { log = append(log, what) }
	}
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{TestID: "outer", Children: []Node{
			Show{When: func() bool { return true }, Then: func(inner *Scope) Node {
				childScope = inner
				return View{
					TestID: "child",
					Style:  Style{Height: Pt(50)},
					Responder: &Responder{
						Claims:      []TouchClaim{{}},
						OnGrant:     say("grant"),
						OnMove:      say("move"),
						OnEnd:       say("end"),
						OnRelease:   say("release"),
						OnTerminate: say("terminate"),
					},
				}
			}},
		}}
	})
	h.commit()
	child := h.find("child")

	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	if got := blockNativeIDs(h.commit()); !slices.Equal(got, []NodeID{child.id}) {
		t.Fatalf("blocks after grant = %v, want [%d]", got, child.id)
	}

	// Dispose the child's scope directly (without discard): alive() becomes false
	// so touched()'s guard must release responder and emit ItemBlockNative{ID: 0}.
	childScope.Dispose()

	h.tree.Dispatch(finger(GestureChanged, Point{X: 25, Y: 20}, 16))
	if h.tree.touches.responder != nil || h.tree.touches.blocking != nil {
		t.Fatalf("dead responder was not released: responder=%v blocking=%v", h.tree.touches.responder, h.tree.touches.blocking)
	}
	if got := blockNativeIDs(h.commit()); !slices.Equal(got, []NodeID{0}) {
		t.Fatalf("blocks after dead responder guard = %v, want [0]", got)
	}
	h.tree.Dispatch(finger(GestureEnded, Point{X: 30, Y: 20}, 32))
	h.tree.Dispatch(finger(GestureCancelled, Point{X: 30, Y: 20}, 48))
	if !slices.Equal(log, []string{"grant"}) {
		t.Fatalf("log = %v, want [grant]", log)
	}

	// Also verify the nil r.responder guard directly on a released node.
	released := &node{deleted: true, nodeExtra: &zeroExtra}
	h.tree.touches.responder = released
	h.tree.touches.blocking = released
	h.tree.Dispatch(finger(GestureChanged, Point{X: 25, Y: 20}, 64))
	if h.tree.touches.responder != nil || h.tree.touches.blocking != nil {
		t.Fatalf("released responder was not cleared: responder=%v blocking=%v", h.tree.touches.responder, h.tree.touches.blocking)
	}
	if got := blockNativeIDs(h.commit()); !slices.Equal(got, []NodeID{0}) {
		t.Fatalf("blocks after released responder guard = %v, want [0]", got)
	}
}

func TestPanClaimAfterEndedTouchAndOnPanFinishDoesNotStick(t *testing.T) {
	var log []string
	say := func(what string) func(ResponderEvent) {
		return func(ResponderEvent) { log = append(log, what) }
	}
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{
			TestID:        "slider",
			Style:         Style{Height: Pt(50)},
			PanActivation: PanActivation{ActiveOffsetX: 10, FailOffsetY: 10},
			Responder: &Responder{
				Claims:      []TouchClaim{{OnPan: true}},
				OnGrant:     say("grant"),
				OnRelease:   say("release"),
				OnTerminate: say("terminate"),
			},
		}
	})
	h.commit()
	slider := h.find("slider")

	// 1. A touch ends, then EventPan arrives: s.last was cleared so pan must not claim or stick.
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	h.tree.Dispatch(finger(GestureEnded, Point{X: 25, Y: 20}, 16))
	if len(h.tree.touches.last.Touches) != 0 {
		t.Fatalf("s.last not cleared after TouchEnd: %+v", h.tree.touches.last)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: slider.id, Phase: GestureBegan, Point: Point{X: 15, Y: 0}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: slider.id, Phase: GestureEnded, Point: Point{X: 25, Y: 0}})
	if h.tree.touches.responder != nil || h.tree.touches.blocking != nil {
		t.Fatalf("pan after ended touch stuck state: responder=%v blocking=%v", h.tree.touches.responder, h.tree.touches.blocking)
	}
	if got := blockNativeIDs(h.commit()); len(got) != 0 {
		t.Fatalf("unexpected ItemBlockNative after pan on ended touch: %v", got)
	}
	if len(log) != 0 {
		t.Fatalf("unexpected responder callbacks after ended touch: %v", log)
	}

	// 2. Active touch + EventPan(GestureBegan) -> EventPan(GestureEnded) without trailing TouchEnd releases responder and blocking.
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 32))
	h.tree.Dispatch(finger(GestureChanged, Point{X: 35, Y: 20}, 48))
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: slider.id, Phase: GestureBegan, Point: Point{X: 15, Y: 0}})
	if h.tree.touches.responder != slider || h.tree.touches.blocking != slider {
		t.Fatalf("pan activation did not grant responder/blocking")
	}
	if got := blockNativeIDs(h.commit()); !slices.Equal(got, []NodeID{slider.id}) {
		t.Fatalf("blocks after pan grant = %v, want [%d]", got, slider.id)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: slider.id, Phase: GestureEnded, Point: Point{X: 40, Y: 20}})
	if h.tree.touches.responder != nil || h.tree.touches.blocking != nil {
		t.Fatalf("responder/blocking stuck after EventPan(GestureEnded): responder=%v blocking=%v", h.tree.touches.responder, h.tree.touches.blocking)
	}
	if got := blockNativeIDs(h.commit()); !slices.Equal(got, []NodeID{0}) {
		t.Fatalf("blocks after pan GestureEnded = %v, want [0]", got)
	}
	// A trailing TouchEnd after pan already ended must not double-fire OnRelease.
	h.tree.Dispatch(finger(GestureEnded, Point{X: 40, Y: 20}, 64))
	if want := []string{"grant", "release"}; !slices.Equal(log, want) {
		t.Fatalf("log after GestureEnded = %v, want %v", log, want)
	}

	// 3. EventPan(GestureCancelled) releases responder/blocking and invokes OnTerminate.
	log = log[:0]
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 80))
	h.tree.Dispatch(finger(GestureChanged, Point{X: 35, Y: 20}, 96))
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: slider.id, Phase: GestureBegan, Point: Point{X: 15, Y: 0}})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: slider.id, Phase: GestureCancelled, Point: Point{X: 35, Y: 20}})
	if h.tree.touches.responder != nil || h.tree.touches.blocking != nil {
		t.Fatalf("responder/blocking stuck after EventPan(GestureCancelled): responder=%v blocking=%v", h.tree.touches.responder, h.tree.touches.blocking)
	}
	if got := blockNativeIDs(h.commit()); !slices.Equal(got, []NodeID{0}) {
		t.Fatalf("blocks after pan GestureCancelled = %v, want [0]", got)
	}
	if want := []string{"grant", "terminate"}; !slices.Equal(log, want) {
		t.Fatalf("log after GestureCancelled = %v, want %v", log, want)
	}
}

func TestTouchesCarryTheirDevicesStateAndMergedSamples(t *testing.T) {
	var touches []Touch
	var responder []ResponderEvent
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{Style: Style{Padding: All(20)}, Children: []Node{View{TestID: "pad", Style: Style{Height: Pt(100)},
			OnTouch:   func(e TouchEvent) { touches = append(touches, e.Touches...) },
			Responder: &Responder{Claims: []TouchClaim{{}}, OnMove: func(e ResponderEvent) { responder = append(responder, e) }}}}}
	})
	h.commit()
	pen := PointerState{Pointer: PointerPen, Pressure: 0.75, TiltX: -40, TiltY: 10, Barrel: true}
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{{ID: 1, PagePosition: Point{X: 30, Y: 40}, Changed: true, PointerState: pen}}})
	moved := Touch{ID: 1, PagePosition: Point{X: 34, Y: 40}, Changed: true, PointerState: pen}
	moved.SetCoalesced([]PointerSample{{PagePosition: Point{X: 32, Y: 40}, Pressure: 0.5, TiltX: -38, Time: 10 * time.Millisecond}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureChanged, Time: 20 * time.Millisecond,
		Touches: []Touch{moved}})
	if len(touches) != 2 || touches[1].PointerState != pen {
		t.Fatalf("touches = %+v", touches)
	}
	sample := PointerSample{Position: Point{X: 12, Y: 20}, PagePosition: Point{X: 32, Y: 40}, Pressure: 0.5, TiltX: -38, Time: 10 * time.Millisecond}
	if !reflect.DeepEqual(touches[1].Coalesced(), []PointerSample{sample}) {
		t.Fatalf("coalesced = %+v, want %+v", touches[1].Coalesced(), sample)
	}
	if len(responder) != 1 || responder[0].PointerState != pen || !reflect.DeepEqual(responder[0].Coalesced(), []PointerSample{sample}) {
		t.Fatalf("responder heard %+v", responder)
	}
	// A platform that names no device reports a finger at the DOM's
	// pressure: 0.5 while down, 0 for the finger that lifted.
	touches = nil
	h.tree.Dispatch(finger(GestureBegan, Point{X: 30, Y: 40}, 30))
	h.tree.Dispatch(finger(GestureEnded, Point{X: 30, Y: 40}, 40))
	if len(touches) != 2 || touches[0].PointerState != (PointerState{Pointer: PointerTouch, Pressure: 0.5}) ||
		touches[1].PointerState != (PointerState{Pointer: PointerTouch}) {
		t.Fatalf("fingers = %+v", touches)
	}
}

func TestUnnamedDevicesSamplesTakeTheDefaultPressure(t *testing.T) {
	var touches []Touch
	var moves []MouseEvent
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{TestID: "pad", Style: Style{Height: Pt(100)},
			OnTouch:     func(e TouchEvent) { touches = append(touches, e.Touches...) },
			OnMouseMove: func(e MouseEvent) { moves = append(moves, e) }}
	})
	h.commit()
	n := h.find("pad")
	// The engine's queue keeps a merged move's position, at the raw pressure of a device the platform left unnamed.
	merged := []PointerSample{{PagePosition: Point{X: 32, Y: 40}, Time: 10 * time.Millisecond}}
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan, Touches: []Touch{{ID: 1, PagePosition: Point{X: 30, Y: 40}, Changed: true}}})
	moved := Touch{ID: 1, PagePosition: Point{X: 34, Y: 40}, Changed: true}
	moved.SetCoalesced(merged)
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureChanged, Time: 20 * time.Millisecond, Touches: []Touch{moved}})
	if len(touches) != 2 || len(touches[1].Coalesced()) != 1 || touches[1].Coalesced()[0].Pressure != 0.5 || touches[1].Pressure != 0.5 {
		t.Fatalf("an unnamed finger's merged moves = %+v", touches)
	}
	if merged[0].Pressure != 0 {
		t.Fatal("the platform's samples were changed in place")
	}
	for _, c := range []struct {
		button MouseButton
		want   float32
	}{{MouseButtonLeft, 0.5}, {MouseButtonNone, 0}} {
		moves = nil
		h.tree.Dispatch(driver.Event{Kind: driver.EventMouseMove, ID: n.id, Point: Point{X: 34, Y: 40}, Page: Point{X: 34, Y: 40}, Button: c.button,
			Coalesced: []PointerSample{{PagePosition: Point{X: 32, Y: 40}, Pressure: 0.9}}})
		if len(moves) != 1 || len(moves[0].Coalesced()) != 1 || moves[0].Coalesced()[0].Pressure != c.want {
			t.Fatalf("an unnamed mouse's merged moves with %v held = %+v", c.button, moves)
		}
	}
}

func TestCancelPressResetsActiveAndDropsRelease(t *testing.T) {
	var wrapperRef Ref
	var log []string
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{
			Ref:    &wrapperRef,
			TestID: "wrapper",
			Style:  Style{Height: Pt(80)},
			Children: []Node{
				View{
					TestID: "trigger",
					Style: Style{
						Height:     Pt(80),
						Background: RGB(0xffffff),
						Active:     &Style{Background: RGB(0xe4e4e7)},
					},
					OnPressDown: func(PressEvent) { log = append(log, "down") },
					OnPressUp:   func(PressEvent) { log = append(log, "up") },
					OnPress:     func(PressEvent) { log = append(log, "press") },
					OnLongPress: func(PressEvent) { log = append(log, "long") },
				},
			},
		}
	})
	h.commit()
	trigger := h.find("trigger")

	// Pressing down activates the trigger's active style.
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: trigger.id})
	if trigger.states&statePressed == 0 {
		t.Fatal("trigger did not enter statePressed on EventPressDown")
	}
	h.commit()

	// CancelPress clears statePressed immediately without emitting any wire command.
	wrapperRef.CancelPress()
	if trigger.states&statePressed != 0 {
		t.Fatal("CancelPress left statePressed on descendant trigger")
	}
	b := h.commit()
	for _, it := range b.Items {
		if it.Kind == driver.ItemBlockNative {
			t.Fatalf("unexpected ItemBlockNative from CancelPress: %+v", it)
		}
	}
	if trigger.style.Background != RGB(0xffffff) {
		t.Fatalf("background after CancelPress = %v, want white", trigger.style.Background)
	}

	// Trailing long-press, press-up, and press events are all dropped.
	h.tree.Dispatch(driver.Event{Kind: driver.EventLongPress, ID: trigger.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: trigger.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: trigger.id})
	if !slices.Equal(log, []string{"down"}) {
		t.Fatalf("log after cancelled release = %v, want [down]", log)
	}

	// The next press runs normally.
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: trigger.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: trigger.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: trigger.id})
	if !slices.Equal(log, []string{"down", "down", "up", "press"}) {
		t.Fatalf("log after next press = %v, want [down down up press]", log)
	}
}

func TestCancelPressCancelsEnclosingPressableAndLeavesSiblingsAlone(t *testing.T) {
	var innerRef Ref
	var log []string
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{
			Children: []Node{
				View{
					TestID: "row",
					Style: Style{
						Height:     Pt(60),
						Background: RGB(0xffffff),
						Active:     &Style{Background: RGB(0xe4e4e7)},
					},
					OnPressDown: func(PressEvent) { log = append(log, "row-down") },
					OnPressUp:   func(PressEvent) { log = append(log, "row-up") },
					OnPress:     func(PressEvent) { log = append(log, "row-press") },
					Children: []Node{
						View{Ref: &innerRef, TestID: "inner", Style: Style{Height: Pt(60)}},
					},
				},
				View{
					TestID:  "sibling",
					Style:   Style{Height: Pt(60)},
					OnPress: func(PressEvent) { log = append(log, "sibling-press") },
				},
			},
		}
	})
	h.commit()
	row, sibling := h.find("row"), h.find("sibling")

	h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: row.id})
	if row.states&statePressed == 0 {
		t.Fatal("row did not enter statePressed")
	}
	innerRef.CancelPress()
	if row.states&statePressed != 0 {
		t.Fatal("CancelPress on child did not clear statePressed on enclosing pressable row")
	}
	// Sibling press is unaffected even while cancellation is pending.
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: sibling.id})
	// Enclosing row's release is still dropped.
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: row.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: row.id})
	if !slices.Equal(log, []string{"row-down", "sibling-press"}) {
		t.Fatalf("log = %v, want [row-down sibling-press]", log)
	}
}

func TestCancelPressLifecycleAcrossMultiTouchNewTouchKeyboardAndDiscard(t *testing.T) {
	var show *Signal[bool]
	var ref Ref
	presses, pressUps := 0, 0
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		show = NewSignal(cx, true)
		return Show{
			When: show.Get,
			Then: func(*Scope) Node {
				return View{
					Ref:       &ref,
					TestID:    "btn",
					Style:     Style{Height: Pt(80)},
					OnTouch:   func(TouchEvent) {},
					OnPressUp: func(PressEvent) { pressUps++ },
					OnPress:   func(PressEvent) { presses++ },
				}
			},
		}
	})
	h.commit()
	btn := h.find("btn")

	// A second finger going down while the first stays held does not clear cancellation.
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{{ID: 1, PagePosition: Point{X: 20, Y: 20}, Changed: true}}})
	ref.CancelPress()
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{
			{ID: 1, PagePosition: Point{X: 20, Y: 20}, Changed: false},
			{ID: 2, PagePosition: Point{X: 40, Y: 20}, Changed: true},
		}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: btn.id})
	if presses != 0 {
		t.Fatalf("second finger cleared CancelPress; presses = %d, want 0", presses)
	}

	// Lifting outside (no EventPress) followed by a new touch sequence clears cancellation.
	ref.CancelPress()
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureEnded,
		Touches: []Touch{{ID: 1, PagePosition: Point{X: 200, Y: 200}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{{ID: 3, PagePosition: Point{X: 20, Y: 20}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: btn.id})
	if presses != 1 {
		t.Fatalf("new touch sequence did not clear CancelPress; presses = %d, want 1", presses)
	}

	// Switching to keyboard modality clears cancellation when a view only listens to EventPress.
	ref.CancelPress()
	h.tree.Dispatch(driver.Event{Kind: driver.EventInputModality, Count: driver.ModalityKeyboard})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: btn.id})
	if presses != 2 {
		t.Fatalf("keyboard modality did not clear CancelPress; presses = %d, want 2", presses)
	}

	// GestureCancelled arrives before a view's trailing EventPressUp on Android/iOS,
	// so it must keep dropping EventPressUp until the next GestureBegan or EventPressDown.
	ref.CancelPress()
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureCancelled,
		Touches: []Touch{{ID: 4, PagePosition: Point{X: 20, Y: 20}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: btn.id})
	if pressUps != 0 {
		t.Fatalf("EventPressUp leaked after GestureCancelled; pressUps = %d, want 0", pressUps)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: btn.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: btn.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: btn.id})
	if pressUps != 1 || presses != 3 {
		t.Fatalf("next press after GestureCancelled: pressUps=%d presses=%d, want 1/3", pressUps, presses)
	}

	// Likewise, a new GestureBegan after GestureCancelled clears cancellation.
	ref.CancelPress()
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureCancelled,
		Touches: []Touch{{ID: 5, PagePosition: Point{X: 20, Y: 20}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: btn.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{{ID: 6, PagePosition: Point{X: 20, Y: 20}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: btn.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: btn.id})
	if pressUps != 2 || presses != 4 {
		t.Fatalf("new GestureBegan after GestureCancelled: pressUps=%d presses=%d, want 2/4", pressUps, presses)
	}

	// Discarding the cancelled node clears touchState.cancelled.
	ref.CancelPress()
	if h.tree.touches.cancelled == nil {
		t.Fatal("expected touches.cancelled to be set")
	}
	show.Set(false)
	h.commit()
	if h.tree.touches.cancelled != nil {
		t.Fatal("discarding cancelled node did not clear touches.cancelled")
	}
}

func TestResponderGrantAutoCancelsPendingPress(t *testing.T) {
	t.Run("OnMove responder cancels pending self and enclosing press once drag claims", func(t *testing.T) {
		var log []string
		h := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
			return View{
				TestID:      "card",
				Style:       Style{Width: Pt(200), Height: Pt(100), Active: &Style{Opacity: Alpha(0.5)}},
				OnPressDown: func(PressEvent) { log = append(log, "card-down") },
				OnPressUp:   func(PressEvent) { log = append(log, "card-up") },
				OnPress:     func(PressEvent) { log = append(log, "card-press") },
				Children: []Node{
					View{
						TestID:      "drag",
						Style:       Style{Width: Pt(100), Height: Pt(60), Active: &Style{Opacity: Alpha(0.8)}},
						OnPressDown: func(PressEvent) { log = append(log, "drag-down") },
						OnPressUp:   func(PressEvent) { log = append(log, "drag-up") },
						OnPress:     func(PressEvent) { log = append(log, "drag-press") },
						OnLongPress: func(PressEvent) { log = append(log, "drag-long") },
						Responder: &Responder{
							Keep: true,
							Claims: []TouchClaim{{OnMove: true, Ask: func(e ResponderEvent) bool {
								return e.Gesture.Delta.X >= 10
							}}},
							OnGrant:   func(ResponderEvent) { log = append(log, "grant") },
							OnRelease: func(ResponderEvent) { log = append(log, "release") },
						},
					},
				},
			}
		})
		h.commit()
		card, drag := h.find("card"), h.find("drag")

		// Sub-threshold tap does not claim responder, so OnPress still fires.
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: drag.id})
		h.tree.Dispatch(finger(GestureChanged, Point{X: 24, Y: 20}, 16))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 24, Y: 20}, 32))
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: drag.id})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: drag.id})
		if !slices.Equal(log, []string{"drag-down", "drag-up", "drag-press"}) {
			t.Fatalf("sub-threshold tap log = %v, want [drag-down drag-up drag-press]", log)
		}

		// Dragging past threshold grants responder, clears pending press state on card, keeps responder pressed, and drops release/press/longpress.
		log = nil
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 100))
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: card.id})
		if card.states&statePressed == 0 {
			t.Fatal("card did not enter statePressed on PressDown")
		}
		h.tree.Dispatch(finger(GestureChanged, Point{X: 40, Y: 20}, 116))
		if card.states&statePressed != 0 {
			t.Fatal("Responder grant did not clear enclosing card statePressed")
		}
		if drag.states&statePressed == 0 {
			t.Fatal("Responder did not retain its own statePressed after grant")
		}
		h.tree.Dispatch(finger(GestureEnded, Point{X: 40, Y: 20}, 132))
		if drag.states&statePressed != 0 {
			t.Fatal("Responder remained pressed after TouchEnd")
		}
		h.tree.Dispatch(driver.Event{Kind: driver.EventLongPress, ID: drag.id})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: card.id})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: card.id})
		if !slices.Equal(log, []string{"card-down", "grant", "release"}) {
			t.Fatalf("drag log = %v, want [card-down grant release]", log)
		}

		// Subsequent tap runs normally.
		log = nil
		h.tree.Dispatch(finger(GestureBegan, Point{X: 150, Y: 20}, 200))
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: card.id})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: card.id})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: card.id})
		h.tree.Dispatch(finger(GestureEnded, Point{X: 150, Y: 20}, 216))
		if !slices.Equal(log, []string{"card-down", "card-up", "card-press"}) {
			t.Fatalf("subsequent tap log = %v, want [card-down card-up card-press]", log)
		}
	})

	t.Run("TouchStart responder drops trailing PressDown and Press on enclosing pressable", func(t *testing.T) {
		var log []string
		h := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
			return View{
				Children: []Node{
					View{
						TestID:      "card",
						Style:       Style{Width: Pt(200), Height: Pt(80)},
						OnPressDown: func(PressEvent) { log = append(log, "card-down") },
						OnPressUp:   func(PressEvent) { log = append(log, "card-up") },
						OnPress:     func(PressEvent) { log = append(log, "card-press") },
						Children: []Node{
							View{
								TestID: "slider",
								Style:  Style{Width: Pt(100), Height: Pt(40)},
								Responder: &Responder{
									Keep:      true,
									Claims:    []TouchClaim{{}},
									OnGrant:   func(ResponderEvent) { log = append(log, "slider-grant") },
									OnRelease: func(ResponderEvent) { log = append(log, "slider-release") },
								},
							},
						},
					},
					View{
						TestID:  "sibling",
						Style:   Style{Width: Pt(200), Height: Pt(40)},
						OnPress: func(PressEvent) { log = append(log, "sibling-press") },
					},
				},
			}
		})
		h.commit()
		card, sibling := h.find("card"), h.find("sibling")

		// Platform sends TouchStart (granting slider) BEFORE PressDown(card) on the same down gesture.
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: card.id})
		// An unrelated sibling press while responder is held still works without clearing card cancellation.
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: sibling.id})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: sibling.id})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: card.id})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: card.id})
		h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 20}, 16))
		if !slices.Equal(log, []string{"slider-grant", "sibling-press", "slider-release"}) {
			t.Fatalf("TouchStart responder log = %v, want [slider-grant sibling-press slider-release]", log)
		}
	})
}

func TestTouchStopPropagationBoundsResponderNegotiation(t *testing.T) {
	t.Run("capture stop blocks descendant capture, bubble, and responder claims while allowing stopNode and ancestors", func(t *testing.T) {
		var log []string
		outerClaims, midClaims := false, false
		h := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
			return View{
				TestID: "outer",
				OnTouchCapture: func(TouchEvent) {
					log = append(log, "outer-cap")
				},
				OnTouch: func(TouchEvent) {
					log = append(log, "outer-bub")
				},
				Responder: &Responder{
					Claims:  []TouchClaim{{Ask: func(ResponderEvent) bool { return outerClaims }}},
					OnGrant: func(ResponderEvent) { log = append(log, "outer-grant") },
				},
				Children: []Node{
					View{
						TestID: "mid",
						OnTouchCapture: func(e TouchEvent) {
							log = append(log, "mid-cap")
							e.StopPropagation()
						},
						OnTouch: func(TouchEvent) {
							log = append(log, "mid-bub")
						},
						Responder: &Responder{
							Claims:  []TouchClaim{{Ask: func(ResponderEvent) bool { return midClaims }}},
							OnGrant: func(ResponderEvent) { log = append(log, "mid-grant") },
						},
						Children: []Node{
							View{
								TestID: "inner",
								Style:  Style{Height: Pt(60)},
								OnTouchCapture: func(TouchEvent) {
									log = append(log, "inner-cap")
								},
								OnTouch: func(TouchEvent) {
									log = append(log, "inner-bub")
								},
								Responder: &Responder{
									Claims:  []TouchClaim{{Capture: true}, {}},
									OnGrant: func(ResponderEvent) { log = append(log, "inner-grant") },
								},
							},
						},
					},
				},
			}
		})
		h.commit()

		// Neither outer nor mid claims; inner wants to claim, but mid stopped capture so inner cannot claim.
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 20}, 16))
		if want := []string{"outer-cap", "mid-cap", "outer-cap", "mid-cap"}; !slices.Equal(log, want) {
			t.Fatalf("capture stop with no outer/mid claim: log = %v, want %v", log, want)
		}
		if h.tree.touches.responder != nil {
			t.Fatalf("inner claimed despite capture stop: responder = %v", h.tree.touches.responder)
		}

		// Mid itself (stopNode) CAN still claim.
		log = nil
		midClaims = true
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 32))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 20}, 48))
		if want := []string{"outer-cap", "mid-cap", "mid-grant", "outer-cap", "mid-cap"}; !slices.Equal(log, want) {
			t.Fatalf("capture stop with mid claim: log = %v, want %v", log, want)
		}

		// Outer (enclosing stopNode) CAN still claim.
		log = nil
		midClaims = false
		outerClaims = true
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 64))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 20}, 80))
		if want := []string{"outer-cap", "mid-cap", "outer-grant", "outer-cap", "mid-cap"}; !slices.Equal(log, want) {
			t.Fatalf("capture stop with outer claim: log = %v, want %v", log, want)
		}
	})

	t.Run("bubble stop blocks enclosing bubble and responder claims while allowing leaf up to stopNode", func(t *testing.T) {
		var log []string
		stopAtMid := true
		innerClaims, midClaims := false, false
		h := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
			return View{
				TestID:         "outer",
				OnTouchCapture: func(TouchEvent) { log = append(log, "outer-cap") },
				OnTouch:        func(TouchEvent) { log = append(log, "outer-bub") },
				Responder: &Responder{
					Claims:  []TouchClaim{{Capture: true}, {}},
					OnGrant: func(ResponderEvent) { log = append(log, "outer-grant") },
				},
				Children: []Node{
					View{
						TestID: "mid",
						OnTouch: func(e TouchEvent) {
							log = append(log, "mid-bub")
							if stopAtMid {
								e.StopPropagation()
							}
						},
						Responder: &Responder{
							Claims:  []TouchClaim{{Ask: func(ResponderEvent) bool { return midClaims }}},
							OnGrant: func(ResponderEvent) { log = append(log, "mid-grant") },
						},
						Children: []Node{
							View{
								TestID:  "inner",
								Style:   Style{Height: Pt(60)},
								OnTouch: func(TouchEvent) { log = append(log, "inner-bub") },
								Responder: &Responder{
									Claims:  []TouchClaim{{Ask: func(ResponderEvent) bool { return innerClaims }}},
									OnGrant: func(ResponderEvent) { log = append(log, "inner-grant") },
								},
							},
						},
					},
				},
			}
		})
		h.commit()

		// Mid stops bubble: outer does not hear OnTouch and outer's Responder (even Capture: true) cannot claim.
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 20}, 16))
		if want := []string{"outer-cap", "inner-bub", "mid-bub", "outer-cap", "inner-bub", "mid-bub"}; !slices.Equal(log, want) {
			t.Fatalf("bubble stop with no inner/mid claim: log = %v, want %v", log, want)
		}

		// Mid (stopNode) CAN still claim.
		log = nil
		midClaims = true
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 32))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 20}, 48))
		if want := []string{"outer-cap", "inner-bub", "mid-bub", "mid-grant", "outer-cap", "inner-bub", "mid-bub"}; !slices.Equal(log, want) {
			t.Fatalf("bubble stop with mid claim: log = %v, want %v", log, want)
		}

		// Inner (inside stopNode) CAN still claim.
		log = nil
		midClaims = false
		innerClaims = true
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 64))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 20}, 80))
		if want := []string{"outer-cap", "inner-bub", "mid-bub", "inner-grant", "outer-cap", "inner-bub", "mid-bub"}; !slices.Equal(log, want) {
			t.Fatalf("bubble stop with inner claim: log = %v, want %v", log, want)
		}

		// Without StopPropagation, outer's Capture claim wins as usual.
		log = nil
		stopAtMid = false
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 96))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 20}, 112))
		if want := []string{"outer-cap", "inner-bub", "mid-bub", "outer-bub", "outer-grant", "outer-cap", "inner-bub", "mid-bub", "outer-bub"}; !slices.Equal(log, want) {
			t.Fatalf("unstopped negotiation: log = %v, want %v", log, want)
		}
	})

	t.Run("active responder interaction with bubble and capture stops on move", func(t *testing.T) {
		var log []string
		stopBubbleAtMid := true
		stopCaptureAtMid := false
		midSteals := false
		h := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
			return View{
				TestID: "outer",
				Responder: &Responder{
					Claims:    []TouchClaim{{OnMove: true, Capture: true}},
					OnGrant:   func(ResponderEvent) { log = append(log, "outer-grant") },
					OnMove:    func(ResponderEvent) { log = append(log, "outer-move") },
					OnRelease: func(ResponderEvent) { log = append(log, "outer-release") },
				},
				Children: []Node{
					View{
						TestID: "mid",
						OnTouchCapture: func(e TouchEvent) {
							if e.Phase == TouchMove && stopCaptureAtMid {
								e.StopPropagation()
							}
						},
						OnTouch: func(e TouchEvent) {
							if e.Phase == TouchMove && stopBubbleAtMid {
								e.StopPropagation()
							}
						},
						Responder: &Responder{
							Claims:    []TouchClaim{{OnMove: true, Ask: func(ResponderEvent) bool { return midSteals }}},
							OnGrant:   func(ResponderEvent) { log = append(log, "mid-grant") },
							OnMove:    func(ResponderEvent) { log = append(log, "mid-move") },
							OnRelease: func(ResponderEvent) { log = append(log, "mid-release") },
						},
						Children: []Node{
							View{
								TestID: "inner",
								Style:  Style{Height: Pt(60)},
								Responder: &Responder{
									Claims:      []TouchClaim{{}},
									OnGrant:     func(ResponderEvent) { log = append(log, "inner-grant") },
									OnMove:      func(ResponderEvent) { log = append(log, "inner-move") },
									OnTerminate: func(ResponderEvent) { log = append(log, "inner-terminate") },
									OnRelease:   func(ResponderEvent) { log = append(log, "inner-release") },
								},
							},
						},
					},
				},
			}
		})
		h.commit()

		// Inner is granted on start; mid stops bubble on move -> outer cannot steal, inner keeps receiving moves & release.
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
		h.tree.Dispatch(finger(GestureChanged, Point{X: 30, Y: 20}, 16))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 30, Y: 20}, 32))
		if want := []string{"inner-grant", "inner-move", "inner-release"}; !slices.Equal(log, want) {
			t.Fatalf("bubble stop prevented outer steal: log = %v, want %v", log, want)
		}

		// When mid stops capture on move, outer (enclosing mid) CAN still steal from inner.
		log = nil
		stopBubbleAtMid = false
		stopCaptureAtMid = true
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 48))
		h.tree.Dispatch(finger(GestureChanged, Point{X: 30, Y: 20}, 64))
		h.tree.Dispatch(finger(GestureEnded, Point{X: 30, Y: 20}, 80))
		if want := []string{"inner-grant", "inner-terminate", "outer-grant", "outer-move", "outer-release"}; !slices.Equal(log, want) {
			t.Fatalf("capture stop allowed outer steal: log = %v, want %v", log, want)
		}

		// Already-active enclosing responder continues receiving OnMove/OnRelease even if a child stops OnTouch bubble.
		log = nil
		stopBubbleAtMid = true
		stopCaptureAtMid = false
		midSteals = false
		var outerActiveLog []string
		h2 := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
			return View{
				TestID: "outer",
				Responder: &Responder{
					Claims:    []TouchClaim{{Capture: true}},
					OnGrant:   func(ResponderEvent) { outerActiveLog = append(outerActiveLog, "outer-grant") },
					OnMove:    func(ResponderEvent) { outerActiveLog = append(outerActiveLog, "outer-move") },
					OnRelease: func(ResponderEvent) { outerActiveLog = append(outerActiveLog, "outer-release") },
				},
				Children: []Node{
					View{
						TestID: "inner",
						Style:  Style{Height: Pt(60)},
						OnTouch: func(e TouchEvent) {
							if e.Phase == TouchMove {
								e.StopPropagation()
							}
						},
					},
				},
			}
		})
		h2.commit()
		h2.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
		h2.tree.Dispatch(finger(GestureChanged, Point{X: 30, Y: 20}, 16))
		h2.tree.Dispatch(finger(GestureEnded, Point{X: 30, Y: 20}, 32))
		if want := []string{"outer-grant", "outer-move", "outer-release"}; !slices.Equal(outerActiveLog, want) {
			t.Fatalf("active outer responder with child bubble stop: log = %v, want %v", outerActiveLog, want)
		}
	})
}

// The platform hears whether a view's touches are only watched: a tooltip's always, a handler's as TouchPassive says, a responder's never.
func TestTouchPassiveProps(t *testing.T) {
	hear := func(TouchEvent) {}
	want := map[string]bool{"tip": true, "tip-handler": false, "passive": true, "handler": false, "responder": false, "plain": false}
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return View{Children: []Node{
			View{TestID: "tip", Tooltip: Text{Content: "tip"}},
			View{TestID: "tip-handler", Tooltip: Text{Content: "tip"}, OnTouch: hear},
			View{TestID: "passive", TouchPassive: true, OnTouch: hear},
			View{TestID: "handler", OnTouch: hear},
			View{TestID: "responder", TouchPassive: true, Responder: &Responder{}},
			View{TestID: "plain"},
		}}
	})
	props := propsOf(h.commit())
	for id, passive := range want {
		if got := props[h.find(id).id].TouchPassive; got != passive {
			t.Errorf("%s: TouchPassive = %v, want %v", id, got, passive)
		}
	}
}

func TestResponderCancelPressFreshSequenceAndMultiTouch(t *testing.T) {
	var log []string
	h := newHost(t, Size{Width: 400, Height: 200}, func(*Scope) Node {
		return View{
			TestID:  "game",
			Style:   Style{Width: Pt(400), Height: Pt(200)},
			OnPress: func(PressEvent) { log = append(log, "game-press") },
			Responder: &Responder{Claims: []TouchClaim{
				{Ask: func(ev ResponderEvent) bool { return ev.Position.X < 100 }},
			}},
			Children: []Node{View{
				TestID:  "menu",
				Style:   Style{Position: Absolute, Top: Pt(0), Right: Pt(0), Width: Pt(50), Height: Pt(50)},
				OnPress: func(PressEvent) { log = append(log, "menu-press") },
			}},
		}
	})
	h.commit()
	game, menu := h.find("game"), h.find("menu")

	// A second finger's dropped press while the responder is held does not clear cancellation.
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{{ID: 1, PagePosition: Point{X: 50, Y: 100}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: game.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{
			{ID: 1, PagePosition: Point{X: 50, Y: 100}, Changed: false},
			{ID: 2, PagePosition: Point{X: 375, Y: 25}, Changed: true},
		}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: menu.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureEnded,
		Touches: []Touch{
			{ID: 1, PagePosition: Point{X: 50, Y: 100}, Changed: false},
			{ID: 2, PagePosition: Point{X: 375, Y: 25}, Changed: true},
		}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: menu.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: menu.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureEnded,
		Touches: []Touch{{ID: 1, PagePosition: Point{X: 50, Y: 100}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: game.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: game.id})
	if len(log) != 0 {
		t.Fatalf("cancelled claim delivered presses: %v", log)
	}

	// A fresh press immediately after the cancelled gesture runs normally.
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: menu.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: menu.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: menu.id})
	if !slices.Equal(log, []string{"menu-press"}) {
		t.Fatalf("fresh press after cancel: log = %v, want [menu-press]", log)
	}

	// If the platform loses the end of a claimed touch sequence, a new all-changed
	// GestureBegan clears the stale cancellation before terminating the responder.
	log = nil
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{{ID: 3, PagePosition: Point{X: 50, Y: 100}, Changed: true}}})
	// Lost GestureEnded for finger 3; new touch starts outside the claimed region.
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureBegan,
		Touches: []Touch{{ID: 4, PagePosition: Point{X: 375, Y: 25}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressDown, ID: menu.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventTouch, Phase: GestureEnded,
		Touches: []Touch{{ID: 4, PagePosition: Point{X: 375, Y: 25}, Changed: true}}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPressUp, ID: menu.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: menu.id})
	if !slices.Equal(log, []string{"menu-press"}) {
		t.Fatalf("press after lost-end touch sequence: log = %v, want [menu-press]", log)
	}
}
