package miniprogram

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func nearPoint(a, b driver.Point) bool {
	return math.Abs(float64(a.X-b.X)) < 0.05 && math.Abs(float64(a.Y-b.Y)) < 0.05
}

func TestTouchGeometryFollowsNestedBoundTransforms(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	// Mirrors TestTouchMovesFollowNestedBoundTransforms: view 2 at (0,0) 160x120 origin top-left, bound TranslateX=100, TranslateY=40, Scale=1.5; view 3 at (20,10) 80x60 origin top-left, bound Rotate=90 deg CW.
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		frame(1, 0, 0, 400, 300),
		frame(2, 0, 0, 160, 120),
		frame(3, 20, 10, 80, 60),
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1, Origin: driver.Point{X: -80, Y: -60}}},
		{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &driver.ViewStyle{Opacity: 1, Origin: driver.Point{X: -40, Y: -30}}},
		{Kind: driver.ItemOverflow, ID: 1, Transformed: true},
		{Kind: driver.ItemOverflow, ID: 2, Transformed: true},
		{Kind: driver.ItemEvents, ID: 1, Events: 1 << driver.EventTouch},
		{Kind: driver.ItemEvents, ID: 3, Events: 1 << driver.EventTouch},
		{Kind: driver.ItemAnimation, Payload: []driver.AnimationOp{
			{Kind: driver.AnimCreateValue, Node: 10, Value: 100},
			{Kind: driver.AnimCreateValue, Node: 11, Value: 40},
			{Kind: driver.AnimCreateValue, Node: 12, Value: 1.5},
			{Kind: driver.AnimCreateValue, Node: 13, Value: 90},
			{Kind: driver.AnimBind, View: 2, Prop: driver.PropTranslateX, Node: 10},
			{Kind: driver.AnimBind, View: 2, Prop: driver.PropTranslateY, Node: 11},
			{Kind: driver.AnimBind, View: 2, Prop: driver.PropScale, Node: 12},
			{Kind: driver.AnimBind, View: 3, Prop: driver.PropRotate, Node: 13},
		}},
	}})

	f := func(id int, x, y driver.Points) []finger {
		return []finger{{id: id, page: driver.Point{X: x, Y: y}}}
	}
	// Surface (100, 85) -> child 3 local (20, 20).
	m.touch(1, 1, driver.GestureBegan, f(0, 100, 85), f(0, 100, 85), 10*time.Millisecond)
	// Surface (85, 130) -> child 3 local (50, 30) (outside parent's layout bounds).
	m.touch(1, 2, driver.GestureChanged, f(0, 85, 130), f(0, 85, 130), 26*time.Millisecond)

	// Move bound TranslateX from 100 -> 130 mid-gesture.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemAnimation, Payload: []driver.AnimationOp{
			{Kind: driver.AnimSet, Node: 10, Value: 130},
		}},
	}})
	m.touch(1, 3, driver.GestureEnded, f(0, 115, 130), nil, 42*time.Millisecond)

	if len(h.events) != 3 {
		t.Fatalf("events = %d, want 3: %+v", len(h.events), h.events)
	}
	start, move, end := h.events[0], h.events[1], h.events[2]
	if start.TouchGeometry == nil || start.TouchGeometry.Targets[0] != 3 {
		t.Fatalf("start target = %+v, want 3", start.TouchGeometry)
	}
	if got := start.TouchGeometry.Positions[3]; len(got) != 1 || !nearPoint(got[0], driver.Point{X: 20, Y: 20}) {
		t.Fatalf("start child local = %v, want (20, 20)", got)
	}
	if got := start.TouchGeometry.Positions[1]; len(got) != 1 || !nearPoint(got[0], driver.Point{X: 100, Y: 85}) {
		t.Fatalf("start root local = %v, want (100, 85)", got)
	}
	if got := move.TouchGeometry.Positions[3]; len(got) != 1 || !nearPoint(got[0], driver.Point{X: 50, Y: 30}) {
		t.Fatalf("move child local = %v, want (50, 30)", got)
	}
	if got := end.TouchGeometry.Positions[3]; len(got) != 1 || !nearPoint(got[0], driver.Point{X: 50, Y: 30}) {
		t.Fatalf("end child local after bound update = %v, want (50, 30)", got)
	}
}

func TestHitTestFollowsTransitioningClipPath(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	var now time.Duration
	m.clock = func() time.Duration { return now }

	full := driver.DefaultViewStyle
	full.Effects = &driver.Effects{ClipPath: &driver.ClipPath{}}
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		frame(1, 0, 0, 200, 200),
		frame(2, 0, 0, 100, 100),
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &full},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventPress},
	}})
	hit := func(x, y driver.Points) driver.NodeID {
		if v := m.hitAt(driver.Point{X: x, Y: y}); v != nil {
			return v.id
		}
		return 0
	}

	// Shrink the clip from [0, 100) to [0, 20) over 1s.
	narrow := driver.DefaultViewStyle
	narrow.Transition = driver.Transition{Duration: time.Second, Easing: driver.Linear}
	narrow.Effects = &driver.Effects{ClipPath: &driver.ClipPath{Insets: driver.Edges{Right: 80}}}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &narrow}}})

	if got := hit(75, 50); got != 2 {
		t.Fatalf("shrink start hit(75,50) = %d, want 2", got)
	}
	now = 500 * time.Millisecond
	if got := hit(45, 50); got != 2 {
		t.Fatalf("shrink halfway hit(45,50) = %d, want 2", got)
	}
	if got := hit(75, 50); got != 1 {
		t.Fatalf("shrink halfway hit(75,50) = %d, want 1", got)
	}
	now = time.Second
	if got := hit(45, 50); got != 1 {
		t.Fatalf("shrink settled hit(45,50) = %d, want 1", got)
	}
	if got := hit(10, 50); got != 2 {
		t.Fatalf("shrink settled hit(10,50) = %d, want 2", got)
	}

	// Grow the clip from [0, 20) back to [0, 100) over 1s.
	grown := driver.DefaultViewStyle
	grown.Transition = driver.Transition{Duration: time.Second, Easing: driver.Linear}
	grown.Effects = &driver.Effects{ClipPath: &driver.ClipPath{}}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &grown}}})

	if got := hit(45, 50); got != 1 {
		t.Fatalf("grow start hit(45,50) = %d, want 1", got)
	}
	now = 1500 * time.Millisecond
	if got := hit(45, 50); got != 2 {
		t.Fatalf("grow halfway hit(45,50) = %d, want 2", got)
	}
	if got := hit(75, 50); got != 1 {
		t.Fatalf("grow halfway hit(75,50) = %d, want 1", got)
	}
	now = 2 * time.Second
	if got := hit(75, 50); got != 2 {
		t.Fatalf("grow settled hit(75,50) = %d, want 2", got)
	}
}

func TestTouchAndPressFollowTransitioningTransformAndOpacity(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	var now time.Duration
	m.clock = func() time.Duration { return now }

	base := driver.DefaultViewStyle
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		frame(1, 0, 0, 300, 200),
		frame(2, 0, 0, 60, 60),
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &base},
		{Kind: driver.ItemEvents, ID: 1, Events: 1 << driver.EventTouch},
		{Kind: driver.ItemEvents, ID: 2, Events: (1 << driver.EventPress) | (1 << driver.EventTouch)},
	}})
	hit := func(x, y driver.Points) driver.NodeID {
		if v := m.hitAt(driver.Point{X: x, Y: y}); v != nil {
			return v.id
		}
		return 0
	}
	tap := func(x, y driver.Points) (driver.NodeID, driver.Point) {
		h.events = nil
		pt := driver.Point{X: x, Y: y}
		target := m.hitAt(pt)
		if target == nil {
			return 0, driver.Point{}
		}
		m.press(target.id, driver.EventPress, pt)
		for _, ev := range h.events {
			if ev.Kind == driver.EventPress {
				return ev.ID, ev.Point
			}
		}
		return target.id, driver.Point{}
	}
	seq := 0
	touchLocal := func(x, y driver.Points) (driver.NodeID, driver.Point) {
		h.events = nil
		f := []finger{{id: 0, page: driver.Point{X: x, Y: y}}}
		seq++
		m.touch(1, seq, driver.GestureBegan, f, f, now)
		seq++
		m.touch(1, seq, driver.GestureEnded, f, nil, now)
		for _, ev := range h.events {
			if ev.Kind == driver.EventTouch && ev.Phase == driver.GestureBegan && ev.TouchGeometry != nil {
				target := ev.TouchGeometry.Targets[0]
				if pts := ev.TouchGeometry.Positions[2]; len(pts) > 0 {
					return target, pts[0]
				}
				return target, driver.Point{}
			}
		}
		return 0, driver.Point{}
	}

	// Move view 2 from TranslateX=0 to 120 over 1s.
	shifted := driver.DefaultViewStyle
	shifted.Transition = driver.Transition{Duration: time.Second, Easing: driver.Linear}
	shifted.Transform = driver.Transform{TranslateX: 120}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &shifted}}})

	now = 500 * time.Millisecond
	if got := hit(30, 30); got != 1 {
		t.Fatalf("transform halfway hit(30,30) = %d, want 1", got)
	}
	if id, local := tap(85, 30); id != 2 || !nearPoint(local, driver.Point{X: 25, Y: 30}) {
		t.Fatalf("transform halfway tap(85,30) = %d, %v, want 2, (25,30)", id, local)
	}
	if target, local := touchLocal(85, 30); target != 2 || !nearPoint(local, driver.Point{X: 25, Y: 30}) {
		t.Fatalf("transform halfway touch(85,30) = %d, %v, want 2, (25,30)", target, local)
	}

	now = time.Second
	if got := hit(85, 30); got != 1 {
		t.Fatalf("transform settled hit(85,30) = %d, want 1", got)
	}
	if id, local := tap(150, 30); id != 2 || !nearPoint(local, driver.Point{X: 30, Y: 30}) {
		t.Fatalf("transform settled tap(150,30) = %d, %v, want 2, (30,30)", id, local)
	}
	if target, local := touchLocal(150, 30); target != 2 || !nearPoint(local, driver.Point{X: 30, Y: 30}) {
		t.Fatalf("transform settled touch(150,30) = %d, %v, want 2, (30,30)", target, local)
	}

	// Fade view 2 from opacity 1 to 0 over 1s at TranslateX=120.
	faded := shifted
	faded.Opacity = 0
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &faded}}})

	now = 1500 * time.Millisecond
	if got := hit(150, 30); got != 2 {
		t.Fatalf("opacity halfway hit(150,30) = %d, want 2", got)
	}
	now = 2 * time.Second
	if got := hit(150, 30); got != 1 {
		t.Fatalf("opacity settled hit(150,30) = %d, want 1", got)
	}
}

func TestTouchGeometryMultiTouchScrollStickyAndBlockNative(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindScroll},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		frame(1, 0, 0, 375, 600),
		frame(2, 0, 0, 375, 300),
		frame(3, 20, 100, 100, 50),
		frame(4, 20, 350, 100, 50),
		{Kind: driver.ItemStickyCells, ID: 2, Payload: []driver.StickyCell{{Cell: 3, Start: 50, End: 250}}},
		{Kind: driver.ItemEvents, ID: 3, Events: 1 << driver.EventTouch},
		{Kind: driver.ItemEvents, ID: 4, Events: 1 << driver.EventTouch},
	}})

	// Scroll to y=80: sticky cell 3 shifts down by 30 (80-50), so its top in viewport is 100+30-80 = 50.
	m.scrolled(2, driver.Point{Y: 80})
	h.events = nil

	f1 := finger{id: 1, page: driver.Point{X: 40, Y: 65}}
	f2 := finger{id: 2, page: driver.Point{X: 50, Y: 370}}
	m.touch(3, 1, driver.GestureBegan, []finger{f1}, []finger{f1}, 10*time.Millisecond)
	m.touch(4, 2, driver.GestureBegan, []finger{f2}, []finger{f1, f2}, 20*time.Millisecond)
	m.touch(3, 3, driver.GestureEnded, []finger{f1}, []finger{f2}, 30*time.Millisecond)
	m.touch(4, 4, driver.GestureChanged, []finger{{id: 2, page: driver.Point{X: 60, Y: 380}}}, []finger{{id: 2, page: driver.Point{X: 60, Y: 380}}}, 40*time.Millisecond)

	if len(h.events) != 4 {
		t.Fatalf("events = %d, want 4", len(h.events))
	}
	if got := h.events[0].TouchGeometry.Positions[3]; len(got) != 1 || !nearPoint(got[0], driver.Point{X: 20, Y: 15}) {
		t.Fatalf("sticky cell 3 local = %v, want (20, 15)", got)
	}
	if got := h.events[1].TouchGeometry.Targets[2]; got != 4 {
		t.Fatalf("second finger target = %d, want 4", got)
	}
	// After finger 1 lifts while finger 2 stays down, view 3 remains in Positions for a responder.
	if len(h.events[3].TouchGeometry.Positions[3]) != 1 || len(h.events[3].TouchGeometry.Positions[4]) != 1 {
		t.Fatalf("after first finger lift, positions = %+v", h.events[3].TouchGeometry.Positions)
	}

	// ItemBlockNative toggles touchCapture (16) alongside touchFollow (8) -> 24, then back to 8.
	h.batches = nil
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemBlockNative, ID: 3}}})
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemBlockNative, ID: 0}}})
	if got := h.ops("e"); len(got) != 2 || got[0] != "[3,24]" || got[1] != "[3,8]" {
		t.Fatalf("block native ops = %v, want [[3,24] [3,8]]", got)
	}
}

func TestTouchesReportFingersOutsideTheListeningView(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		frame(1, 0, 0, 400, 300),
		frame(2, 20, 20, 100, 100),
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventTouch},
	}})

	f1 := finger{id: 1, page: driver.Point{X: 50, Y: 50}}
	f2 := finger{id: 2, page: driver.Point{X: 300, Y: 250}}
	m.touch(2, 1, driver.GestureBegan, []finger{f1}, []finger{f1}, 10*time.Millisecond)
	h.events = nil

	// The second finger lands outside view 2, which still hears every
	// finger the layer reports on the surface.
	m.touch(2, 2, driver.GestureBegan, []finger{f2}, []finger{f1, f2}, 20*time.Millisecond)

	if len(h.events) != 1 {
		t.Fatalf("events = %d, want 1: %+v", len(h.events), h.events)
	}
	touches := h.events[0].Touches
	if len(touches) != 2 {
		t.Fatalf("touches = %+v, want both fingers", touches)
	}
	if touches[0].ID != 1 || touches[0].Changed || touches[1].ID != 2 || !touches[1].Changed {
		t.Fatalf("touches = %+v, want finger 1 unchanged and finger 2 changed", touches)
	}
}

func TestTouchesCarryTheirForceAsPressure(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		frame(1, 0, 0, 400, 300),
		{Kind: driver.ItemEvents, ID: 1, Events: 1 << driver.EventTouch},
	}})

	hard := finger{id: 1, page: driver.Point{X: 50, Y: 50}, force: 0.8}
	plain := finger{id: 2, page: driver.Point{X: 90, Y: 50}}
	m.touch(1, 1, driver.GestureBegan, []finger{hard, plain}, []finger{hard, plain}, 10*time.Millisecond)
	if len(h.events) != 1 {
		t.Fatalf("events = %+v, want one", h.events)
	}
	want := []driver.PointerState{{Pointer: driver.PointerTouch, Pressure: 0.8}, {Pointer: driver.PointerTouch, Pressure: 0.5}}
	for i, tc := range h.events[0].Touches {
		if tc.PointerState != want[i] {
			t.Errorf("touch %d down = %+v, want %+v", tc.ID, tc.PointerState, want[i])
		}
	}

	// The hard finger lifts: it reports no pressure, and the other keeps
	// the default.
	h.events = nil
	m.touch(1, 2, driver.GestureEnded, []finger{hard}, []finger{plain}, 20*time.Millisecond)
	if len(h.events) != 1 {
		t.Fatalf("events = %+v, want one", h.events)
	}
	for _, tc := range h.events[0].Touches {
		if want := map[int]float32{1: 0, 2: 0.5}[tc.ID]; tc.Pointer != driver.PointerTouch || tc.Pressure != want {
			t.Errorf("touch %d after the lift = %+v, want a finger at %v", tc.ID, tc.PointerState, want)
		}
	}
}

func TestPointerCoordinatesUndoRenderLayerKeyframes(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	clock := 100 * time.Millisecond
	m.clock = func() time.Duration { return clock }

	// View 2 (0,0 160x120): static TranslateY=10, bound TranslateX=50, plus custom keyframe
	// Scale 1->2 and TranslateX 0->0.5 over 400ms (at +200ms: Scale=1.5, TranslateX=+40 around (80,60)).
	// View 3 (20,10 80x60) inside view 2: KeyframesSpin over 800ms (at +200ms: Rotate=90 deg CW around (40,30)).
	// No ItemOverflow is mounted so hit-testing outside view 2's 160x120 box also exercises hasTransformedDescendant.
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		frame(1, 0, 0, 400, 300),
		frame(2, 0, 0, 160, 120),
		frame(3, 20, 10, 80, 60),
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{
			Opacity:   1,
			Transform: driver.Transform{TranslateX: 20, TranslateY: 10},
			Animation: driver.KeyframeAnimation{
				Keyframes: driver.CustomKeyframes(
					driver.KeyframeStep{Offset: 0, Scale: 1},
					driver.KeyframeStep{Offset: 1, Scale: 2, TranslateX: 0.5},
				),
				Duration: 400 * time.Millisecond,
			},
		}},
		{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &driver.ViewStyle{
			Opacity: 1,
			Animation: driver.KeyframeAnimation{
				Keyframes: driver.KeyframesSpin,
				Duration:  800 * time.Millisecond,
			},
		}},
		{Kind: driver.ItemEvents, ID: 1, Events: 1 << driver.EventTouch},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventTouch},
		{Kind: driver.ItemEvents, ID: 3, Events: (1 << driver.EventPress) | (1 << driver.EventLongPress) | (1 << driver.EventPressDown) | (1 << driver.EventPressUp) | (1 << driver.EventPan) | (1 << driver.EventPinch) | (1 << driver.EventRotation) | (1 << driver.EventTouch)},
		{Kind: driver.ItemAnimation, Payload: []driver.AnimationOp{
			{Kind: driver.AnimCreateValue, Node: 1, Value: 50},
			{Kind: driver.AnimBind, View: 2, Prop: driver.PropTranslateX, Node: 1},
		}},
	}})

	// Advance 200ms without m.tick (as in page-based mini programs where keyframes run in the render layer).
	// Surface (180, 15) -> view 2 local (70, 20) -> view 3 local (20, 20).
	clock = 300 * time.Millisecond
	for _, kind := range []driver.EventKind{driver.EventPressDown, driver.EventPressUp, driver.EventPress, driver.EventLongPress} {
		h.events = nil
		m.press(3, kind, driver.Point{X: 180, Y: 15})
		if len(h.events) != 1 || h.events[0].Kind != kind || !nearPoint(h.events[0].Point, driver.Point{X: 20, Y: 20}) {
			t.Fatalf("%v at (180,15) = %+v, want local (20,20)", kind, h.events)
		}
	}

	// Touching on root 1 at (180, 15) (outside view 2's 160x120 layout frame) hits view 3;
	// touching at view 3's untransformed layout point (40, 30) misses view 3 and hits root 1.
	f := func(id int, x, y driver.Points) []finger {
		return []finger{{id: id, page: driver.Point{X: x, Y: y}}}
	}
	h.events = nil
	m.touch(1, 1, driver.GestureBegan, f(0, 40, 30), f(0, 40, 30), 10*time.Millisecond)
	m.touch(1, 2, driver.GestureEnded, f(0, 40, 30), nil, 20*time.Millisecond)
	if len(h.events) != 2 || h.events[0].TouchGeometry == nil || h.events[0].TouchGeometry.Targets[0] != 1 {
		t.Fatalf("untransformed ghost hit = %+v, want root 1", h.events)
	}

	h.events = nil
	m.touch(1, 3, driver.GestureBegan, f(0, 180, 15), f(0, 180, 15), 30*time.Millisecond)
	// Drag to (180, 45): in view 2 local (70, 40), in rotated view 3 local (40, 20) -> activates pan (>10pt).
	m.touch(1, 4, driver.GestureChanged, f(0, 180, 45), f(0, 180, 45), 46*time.Millisecond)
	m.touch(1, 5, driver.GestureEnded, f(0, 180, 45), nil, 62*time.Millisecond)

	var touchStart *driver.Event
	var panBegan *driver.Event
	for i := range h.events {
		switch h.events[i].Kind {
		case driver.EventTouch:
			if h.events[i].Phase == driver.GestureBegan {
				touchStart = &h.events[i]
			}
		case driver.EventPan:
			if h.events[i].Phase == driver.GestureBegan {
				panBegan = &h.events[i]
			}
		}
	}
	if touchStart == nil || touchStart.TouchGeometry == nil || touchStart.TouchGeometry.Targets[0] != 3 {
		t.Fatalf("touch start target = %+v, want 3", touchStart)
	}
	if got := touchStart.TouchGeometry.Positions[3]; len(got) != 1 || !nearPoint(got[0], driver.Point{X: 20, Y: 20}) {
		t.Fatalf("touch start child 3 local = %v, want (20,20)", got)
	}
	if got := touchStart.TouchGeometry.Positions[2]; len(got) != 1 || !nearPoint(got[0], driver.Point{X: 70, Y: 20}) {
		t.Fatalf("touch start parent 2 local = %v, want (70,20)", got)
	}
	if panBegan == nil || panBegan.ID != 3 || !nearPoint(panBegan.Position, driver.Point{X: 40, Y: 20}) {
		t.Fatalf("pan began = %+v, want ID 3 Position (40,20)", panBegan)
	}

	// Two-finger pinch/rotation centered at (180, 15) reports undone local center (20, 20) on view 3.
	h.events = nil
	p1 := finger{id: 1, page: driver.Point{X: 170, Y: 15}}
	p2 := finger{id: 2, page: driver.Point{X: 190, Y: 15}}
	m.touch(1, 6, driver.GestureBegan, []finger{p1, p2}, []finger{p1, p2}, 80*time.Millisecond)
	m.touch(1, 7, driver.GestureEnded, []finger{p1, p2}, nil, 96*time.Millisecond)
	var pinchBegan, rotBegan *driver.Event
	for i := range h.events {
		if h.events[i].Kind == driver.EventPinch && h.events[i].Phase == driver.GestureBegan {
			pinchBegan = &h.events[i]
		}
		if h.events[i].Kind == driver.EventRotation && h.events[i].Phase == driver.GestureBegan {
			rotBegan = &h.events[i]
		}
	}
	if pinchBegan == nil || !nearPoint(pinchBegan.Point, driver.Point{X: 20, Y: 20}) {
		t.Fatalf("pinch began = %+v, want Point (20,20)", pinchBegan)
	}
	if rotBegan == nil || !nearPoint(rotBegan.Point, driver.Point{X: 20, Y: 20}) {
		t.Fatalf("rotation began = %+v, want Point (20,20)", rotBegan)
	}

	// Reduced motion disables render-layer keyframe transforms while keeping static and bound transforms.
	m.reduce = true
	if hit := m.hitAt(driver.Point{X: 180, Y: 15}); hit != nil && hit.id == 3 {
		t.Fatalf("reduced motion still hit keyframe-shifted child 3 at (180,15)")
	}
	// With only static TranslateY=10 and bound TranslateX=50 on view 2, view 3 (20,10) local (20,20) sits at (50+20+20, 10+10+20) = (90, 40).
	if local, ok := m.surfacePoint(m.view(3), driver.Point{X: 90, Y: 40}); !ok || !nearPoint(local, driver.Point{X: 20, Y: 20}) {
		t.Fatalf("reduced motion surfacePoint(3, (90,40)) = %v, %v, want (20,20), true", local, ok)
	}
}

func TestPointerKeyframeFillDelayReinsertAndAppear(t *testing.T) {
	for _, tc := range []struct {
		name     string
		fill     driver.KeyframeFill
		inDelay  driver.Points
		afterEnd driver.Points
	}{
		{"none", driver.FillNone, 0, 0},
		{"backwards", driver.FillBackwards, 50, 0},
		{"forwards", driver.FillForwards, 0, 100},
		{"both", driver.FillBoth, 50, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &fakeHost{}
			m := newMounter(h)
			var clock time.Duration
			m.clock = func() time.Duration { return clock }
			m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
				{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
				{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
				{Kind: driver.ItemInsert, ID: 2, Parent: 1},
				frame(1, 0, 0, 400, 200),
				frame(2, 10, 20, 100, 50),
				{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{
					Opacity: 1,
					Animation: driver.KeyframeAnimation{
						Keyframes: driver.CustomKeyframes(
							driver.KeyframeStep{Offset: 0, TranslateX: 0.5},
							driver.KeyframeStep{Offset: 1, TranslateX: 1.0},
						),
						Delay:      100 * time.Millisecond,
						Duration:   200 * time.Millisecond,
						Iterations: 1,
						Fill:       tc.fill,
					},
				}},
				{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventPress},
			}})

			checkAt := func(at time.Duration, shiftX driver.Points) {
				t.Helper()
				clock = at
				page := driver.Point{X: 10 + shiftX + 25, Y: 20 + 15}
				if hit := m.hitAt(page); hit == nil || hit.id != 2 {
					t.Fatalf("t=%v: hitAt(%v) = %v, want view 2", at, page, hit)
				}
				h.events = nil
				m.press(2, driver.EventPress, page)
				if len(h.events) != 1 || !nearPoint(h.events[0].Point, driver.Point{X: 25, Y: 15}) {
					t.Fatalf("t=%v: press(%v) = %+v, want local (25,15)", at, page, h.events)
				}
			}

			checkAt(50*time.Millisecond, tc.inDelay)
			checkAt(200*time.Millisecond, 75) // halfway through 100ms..300ms: 0.75 * 100 = 75
			checkAt(400*time.Millisecond, tc.afterEnd)

			// Detaching and re-inserting restarts the render-layer component's animation at the re-insert time.
			m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemRemove, ID: 2}}})
			clock = 1000 * time.Millisecond
			m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemInsert, ID: 2, Parent: 1}}})
			checkAt(1200*time.Millisecond, 75)
		})
	}

	// An insert's transition (LayoutScale) and ModalSlide also run via op "ka" in the render layer.
	h := &fakeHost{}
	m := newMounter(h)
	clock := 10 * time.Millisecond
	m.clock = func() time.Duration { return clock }
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemCreate, ID: 1, View: driver.KindView}, frame(1, 0, 0, 300, 300)}})
	m.mount(&driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
			frame(2, 50, 50, 100, 100),
			{Kind: driver.ItemInsert, ID: 2, Parent: 1, Payload: &driver.LayoutTransition{Property: driver.LayoutScale, Duration: 200 * time.Millisecond}},
		},
	})
	// At start (scale 0), the collapsed view cannot be hit.
	if hit := m.hitAt(driver.Point{X: 100, Y: 100}); hit == nil || hit.id == 2 {
		t.Fatalf("scale-0 appear hit = %v, want root 1", hit)
	}
	// Mid-appear (t = 100ms into 200ms), scale = EaseOut.At(0.5) around center (100, 100).
	clock = 110 * time.Millisecond
	s := driver.Points(driver.EaseOut.At(0.5))
	// Local (20, 30) -> center-offset (-30, -20) * s + (100, 100).
	page := driver.Point{X: 100 - 30*s, Y: 100 - 20*s}
	if local, ok := m.surfacePoint(m.view(2), page); !ok || !nearPoint(local, driver.Point{X: 20, Y: 30}) {
		t.Fatalf("mid-appear surfacePoint = %v, %v, want (20,30)", local, ok)
	}

	// ModalSlide shifts the modal down by (1 - e) * height while sliding in.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindModal},
		{Kind: driver.ItemModal, ID: 3, Payload: &driver.ModalConfig{Animation: driver.ModalSlide}},
		frame(3, 0, 0, 300, 300),
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
	}})
	clock = 110*time.Millisecond + driver.ModalSlide.Duration()/2
	dy := driver.Points((1 - (driver.Curve{X1: 0.2, Y1: 0.8, X2: 0.2, Y2: 1}).At(0.5)) * 300)
	if local, ok := m.surfacePoint(m.view(3), driver.Point{X: 40, Y: 60 + dy}); !ok || !nearPoint(local, driver.Point{X: 40, Y: 60}) {
		t.Fatalf("mid-ModalSlide surfacePoint = %v, %v, want (40,60)", local, ok)
	}
}
