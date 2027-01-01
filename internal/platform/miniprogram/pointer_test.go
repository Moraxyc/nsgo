package miniprogram

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// lastOp returns the arguments of the last op code sent that start with prefix.
func lastOp(h *fakeHost, code, prefix string) string {
	got := ""
	for _, o := range h.ops(code) {
		if strings.HasPrefix(o, prefix) {
			got = o
		}
	}
	return got
}

func viewProps(id driver.NodeID, p driver.ViewProps) driver.MountItem {
	return driver.MountItem{Kind: driver.ItemViewProps, ID: id, ViewProps: &p}
}

// nested is views 1 > 2 > 3 > 4, all 100 points wide and tall, with presses on 2 and 4.
func nested(items ...driver.MountItem) (*mounter, *fakeHost) {
	h := &fakeHost{}
	m := newMounter(h)
	all := []driver.MountItem{}
	for id := driver.NodeID(1); id <= 4; id++ {
		all = append(all, driver.MountItem{Kind: driver.ItemCreate, ID: id, View: driver.KindView}, frame(id, 0, 0, 100, 100))
		if id > 1 {
			all = append(all, driver.MountItem{Kind: driver.ItemInsert, ID: id, Parent: id - 1})
		}
	}
	all = append(all, driver.MountItem{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventPress},
		driver.MountItem{Kind: driver.ItemEvents, ID: 4, Events: 1 << driver.EventPress})
	m.mount(&driver.MountBatch{Root: 1, Items: append(all, items...)})
	return m, h
}

func TestPointerEventsCSS(t *testing.T) {
	pe := func(id driver.NodeID, p driver.PointerEvents) driver.MountItem {
		return viewProps(id, driver.ViewProps{PointerEvents: p})
	}
	// Whether the render layer lets view 4 take a touch, as CSS inherits it.
	takes := func(m *mounter) bool {
		on := true
		for id := driver.NodeID(1); id <= 4; id++ {
			switch css := m.view(id).css; {
			case strings.Contains(css, "pointer-events:none"):
				on = false
			case strings.Contains(css, "pointer-events:auto"):
				on = true
			}
		}
		return on
	}
	for _, tc := range []struct {
		name  string
		items []driver.MountItem
		want  bool
	}{
		{"auto", nil, true},
		{"box-only", []driver.MountItem{pe(2, driver.PointerEventsBoxOnly)}, false},
		{"box-none", []driver.MountItem{pe(2, driver.PointerEventsBoxNone)}, true},
		{"box-none in none", []driver.MountItem{pe(2, driver.PointerEventsNone), pe(3, driver.PointerEventsBoxNone)}, false},
		{"box-none, then in none", []driver.MountItem{pe(3, driver.PointerEventsBoxNone), pe(2, driver.PointerEventsNone)}, false},
		{"box-none in box-only", []driver.MountItem{pe(3, driver.PointerEventsBoxNone), pe(2, driver.PointerEventsBoxOnly)}, false},
		{"box-only, back to auto", []driver.MountItem{pe(2, driver.PointerEventsBoxOnly), pe(2, driver.PointerEventsAuto)}, true},
		{"box-none, moved into none", []driver.MountItem{pe(3, driver.PointerEventsBoxNone), {Kind: driver.ItemRemove, ID: 3},
			pe(2, driver.PointerEventsNone), {Kind: driver.ItemInsert, ID: 3, Parent: 2}}, false},
	} {
		m, _ := nested(tc.items...)
		if got := takes(m); got != tc.want {
			t.Errorf("%s: view 4 takes touches %v, want %v", tc.name, got, tc.want)
		}
	}
	m, _ := nested(pe(2, driver.PointerEventsBoxOnly))
	if css := m.view(2).css; strings.Contains(css, "pointer-events:none") {
		t.Errorf("a box-only view takes no touches itself: %q", css)
	}
}

func TestHitSlopReachesTheRenderLayer(t *testing.T) {
	slop := viewProps(4, driver.ViewProps{HitSlop: driver.Edges{Top: 1, Right: 2, Bottom: 3, Left: 4}})
	m, h := nested(slop)
	if got, want := lastOp(h, "hs", "[4,"), `[4,"top:-1px;right:-2px;bottom:-3px;left:-4px;"]`; got != want {
		t.Errorf("hit slop sent %s, want %s", got, want)
	}
	// It is placed in the padding box, inside the border.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &driver.ViewStyle{Opacity: 1, BorderWidth: 10}}}})
	if got, want := lastOp(h, "hs", "[4,"), `[4,"top:-11px;right:-12px;bottom:-13px;left:-14px;"]`; got != want {
		t.Errorf("hit slop around a border sent %s, want %s", got, want)
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemEvents, ID: 4}}})
	if got := lastOp(h, "hs", "[4,"); got != "[4,null]" {
		t.Errorf("a view that takes no press kept its slop: %s", got)
	}
}

// TestHitSlopAroundOwnClip checks that a view's own clip does not cut its hit slop: its content clips in a clip wrapper instead, and it takes a press in the slop either way.
func TestHitSlopAroundOwnClip(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		frame(1, 0, 0, 200, 200),
		frame(2, 20, 20, 40, 40),
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1, Clip: true, BorderWidth: 2}},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventPress},
		viewProps(2, driver.ViewProps{HitSlop: driver.All(10)}),
	}})
	if css := lastOp(h, "s", "[2,"); strings.Contains(css, "overflow:hidden") {
		t.Errorf("a clipping view with a hit slop still clips itself: %s", css)
	}
	if got, want := lastOp(h, "cl", "[2,"),
		`[2,"top:-2px;right:-2px;bottom:-2px;left:-2px;width:auto;height:auto;border-width:inherit;overflow:hidden;"]`; got != want {
		t.Errorf("clip wrapper sent %s, want %s", got, want)
	}
	if got, want := lastOp(h, "hs", "[2,"), `[2,"top:-12px;right:-12px;bottom:-12px;left:-12px;"]`; got != want {
		t.Errorf("hit slop sent %s, want %s", got, want)
	}
	if hit := m.hitAt(driver.Point{X: 15, Y: 40}); hit == nil || hit.id != 2 {
		t.Errorf("a press in the slop of a clipping view hit %v, want view 2", hit)
	}
	if hit := m.hitAt(driver.Point{X: 5, Y: 40}); hit == nil || hit.id != 1 {
		t.Errorf("a press past the slop hit %v, want root 1", hit)
	}

	// Without presses it shows no slop, so it clips itself again.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemEvents, ID: 2}}})
	if css := lastOp(h, "s", "[2,"); !strings.Contains(css, "overflow:hidden") {
		t.Errorf("a clipping view that takes no press does not clip itself: %s", css)
	}
	if got := lastOp(h, "cl", "[2,"); got != "[2,null]" {
		t.Errorf("clearing the slop kept its clip wrapper: %s", got)
	}
}

// TestClippingParentCutsChildHitSlop checks that a parent's clip still cuts its child's hit slop, both in the hit test and in what the render layer clips.
func TestClippingParentCutsChildHitSlop(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		frame(1, 0, 0, 200, 200),
		frame(2, 100, 20, 40, 40),
		frame(3, 2, 2, 20, 20),
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1, Clip: true}},
		{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &driver.ViewStyle{Opacity: 1, Clip: true}},
		{Kind: driver.ItemEvents, ID: 3, Events: 1 << driver.EventPress},
		viewProps(3, driver.ViewProps{HitSlop: driver.All(10)}),
	}})
	if css := lastOp(h, "s", "[2,"); !strings.Contains(css, "overflow:hidden") {
		t.Errorf("the clipping parent does not keep its clip on itself: %s", css)
	}
	if got := lastOp(h, "cl", "[2,"); got != "" {
		t.Errorf("the clipping parent without a slop made a clip wrapper: %s", got)
	}
	if css := lastOp(h, "s", "[3,"); strings.Contains(css, "overflow:hidden") {
		t.Errorf("the clipping child with a slop still clips itself: %s", css)
	}
	if got := lastOp(h, "cl", "[3,"); !strings.Contains(got, "overflow:hidden") {
		t.Errorf("the clipping child with a slop did not clip its content: %s", got)
	}
	if hit := m.hitAt(driver.Point{X: 95, Y: 32}); hit == nil || hit.id != 1 {
		t.Errorf("a press in the child's slop outside its clipping parent hit %v, want root 1", hit)
	}
	if hit := m.hitAt(driver.Point{X: 101, Y: 32}); hit == nil || hit.id != 3 {
		t.Errorf("a press in the child's slop inside its clipping parent hit %v, want view 3", hit)
	}

	// A parent with a slop of its own clips its children in a wrapper in its place.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventPress},
		viewProps(2, driver.ViewProps{HitSlop: driver.All(5)}),
	}})
	if css := lastOp(h, "s", "[2,"); strings.Contains(css, "overflow:hidden") {
		t.Errorf("a clipping parent with a slop still clips itself: %s", css)
	}
	if got := lastOp(h, "cl", "[2,"); !strings.Contains(got, "overflow:hidden") {
		t.Errorf("a clipping parent with a slop does not clip its children in a wrapper: %s", got)
	}
	if hit := m.hitAt(driver.Point{X: 95, Y: 32}); hit == nil || hit.id != 2 {
		t.Errorf("a press in the parent's slop outside it hit %v, want view 2", hit)
	}
	if hit := m.hitAt(driver.Point{X: 101, Y: 32}); hit == nil || hit.id != 3 {
		t.Errorf("a press in the child's slop inside a wrapper-clipping parent hit %v, want view 3", hit)
	}
}

// TestPressOutside presses beside an overlay that listens for outside presses, as base's popups do.
func TestPressOutside(t *testing.T) {
	outside := 0
	p := newMPHarness(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(375), Height: core.Pt(667)}, Children: []core.Node{
			core.Overlay{
				AnchorBounds:   func() core.Bounds { return core.Bounds{Origin: core.Point{X: 10, Y: 10}} },
				OnPressOutside: func(core.Point) { outside++ },
				Children:       []core.Node{core.View{Style: core.Style{Width: core.Pt(50), Height: core.Pt(50)}}},
			},
		}}
	})
	// The page's root follows the touches no other view does.
	root := p.m.view(p.m.root)
	follows := func() string { return lastOp(p.h, "e", fmt.Sprintf("[%d,", root.id)) }
	if got := follows(); !strings.HasSuffix(got, ",8]") {
		t.Errorf("the root reports %q while an overlay listens", got)
	}
	in := newScreenInput(p.m)
	press := func(x, y driver.Points) {
		in.touch(driver.GestureBegan, at(1, x, y), at(1, x, y), 0)
		in.touch(driver.GestureEnded, at(1, x, y), nil, 50*time.Millisecond)
		p.flush()
	}
	press(30, 30)
	if outside != 0 {
		t.Errorf("a press on the overlay was outside it")
	}
	press(300, 500)
	if outside != 1 {
		t.Errorf("an overlay heard %d presses outside it, want 1", outside)
	}
	for v := range p.m.outside {
		p.m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemEvents, ID: v.id}}})
	}
	if got := follows(); !strings.HasSuffix(got, ",0]") {
		t.Errorf("the root still reports %q with no overlay listening", got)
	}
}

// TestScrollTakesTheTouches drags a scroll view over a view that follows touches.
func TestScrollTakesTheTouches(t *testing.T) {
	drag := func(items ...driver.MountItem) (*mounter, []driver.GesturePhase) {
		m, h, in := scrolling(driver.ScrollBehavior{})
		m.mount(&driver.MountBatch{Items: append([]driver.MountItem{{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventTouch}}, items...)})
		in.touch(driver.GestureBegan, at(1, 100, 400), at(1, 100, 400), 0)
		for i := 1; i <= 5; i++ {
			y := driver.Points(400 - 20*i)
			in.touch(driver.GestureChanged, at(1, 100, y), at(1, 100, y), time.Duration(i)*16*time.Millisecond)
		}
		in.touch(driver.GestureEnded, at(1, 100, 300), nil, 100*time.Millisecond)
		var phases []driver.GesturePhase
		for _, e := range h.events {
			if e.Kind == driver.EventTouch {
				phases = append(phases, e.Phase)
			}
		}
		return m, slices.Compact(phases)
	}
	m, phases := drag()
	if want := []driver.GesturePhase{driver.GestureBegan, driver.GestureChanged, driver.GestureCancelled}; m.view(1).offset.Y == 0 || !slices.Equal(phases, want) {
		t.Errorf("scrolled to %v with touch phases %v, want %v", m.view(1).offset, phases, want)
	}
	// A responder that blocks native scrolling keeps its touches.
	m, phases = drag(driver.MountItem{Kind: driver.ItemBlockNative, ID: 2})
	if want := []driver.GesturePhase{driver.GestureBegan, driver.GestureChanged, driver.GestureEnded}; m.view(1).offset.Y != 0 || !slices.Equal(phases, want) {
		t.Errorf("a blocked scroll view scrolled to %v with touch phases %v, want %v", m.view(1).offset, phases, want)
	}
}

func TestScreenSnaps(t *testing.T) {
	for _, b := range []driver.ScrollBehavior{{SnapToInterval: 150}, {SnapToOffsets: []driver.Points{0, 450, 900, 1350}}} {
		m, _, in := scrolling(b)
		settle(in, fling(in))
		if y := float64(m.view(1).offset.Y); y == 0 || int(y+0.5)%150 != 0 {
			t.Errorf("%+v rests at %v", b, y)
		}
	}
}

func TestScreenDelayLongPress(t *testing.T) {
	m, h, in := scrolling(driver.ScrollBehavior{})
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventLongPress},
		viewProps(2, driver.ViewProps{DelayLongPress: 800 * time.Millisecond})}})
	in.touch(driver.GestureBegan, at(1, 100, 400), at(1, 100, 400), 0)
	in.step(600 * time.Millisecond)
	early := len(h.events)
	in.step(800 * time.Millisecond)
	if n := len(h.events); early != 0 || n != 1 || h.events[0].Kind != driver.EventLongPress {
		t.Errorf("%d events by 600 ms, then %+v", early, h.events)
	}
}

// TestScreenLongPressKeepsTheTouchOfAResponder moves quickly after a long press
// before ItemBlockNative arrives: a view with ViewProps.TouchResponder keeps
// the touch from enclosing scroll views and pans until all fingers lift, while
// a plain or disabled view, or a quick sweep without a hold, scrolls as ever.
func TestScreenLongPressKeepsTheTouchOfAResponder(t *testing.T) {
	const pressTouch = 1<<driver.EventPress | 1<<driver.EventPressDown | 1<<driver.EventPressUp | 1<<driver.EventLongPress | 1<<driver.EventTouch
	setup := func() (*mounter, *fakeHost, *screenInput) {
		h := &fakeHost{}
		m := newMounter(h)
		m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindScroll},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
			{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
			{Kind: driver.ItemCreate, ID: 4, View: driver.KindView},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemInsert, ID: 3, Parent: 1},
			{Kind: driver.ItemInsert, ID: 4, Parent: 1},
			frame(1, 0, 0, 375, 600),
			frame(2, 0, 0, 375, 200),
			frame(3, 0, 200, 375, 200),
			frame(4, 0, 400, 375, 200),
			{Kind: driver.ItemScrollConfig, ID: 1, Payload: &driver.ScrollConfig{}},
			{Kind: driver.ItemScrollContent, ID: 1, Size: driver.Size{Width: 375, Height: 2000}},
			{Kind: driver.ItemEvents, ID: 1, Events: 1<<driver.EventScroll | 1<<driver.EventScrollDragStart},
			{Kind: driver.ItemEvents, ID: 2, Events: pressTouch},
			{Kind: driver.ItemEvents, ID: 3, Events: pressTouch},
			{Kind: driver.ItemEvents, ID: 4, Events: pressTouch},
			viewProps(2, driver.ViewProps{TouchResponder: true}),
			viewProps(4, driver.ViewProps{TouchResponder: true, Disabled: true}),
		}})
		in := newScreenInput(m)
		m.scrollTo = in.scrollTo
		m.scrollBy = in.scrollBy
		m.scrollChanged = in.scrollChanged
		return m, h, in
	}

	for _, c := range []struct {
		name  string
		y     driver.Points
		hold  time.Duration
		keeps bool
	}{
		{"responder held", 100, longPressDelay, true},
		{"responder swept", 100, 0, false},
		{"plain held", 300, longPressDelay, false},
		{"disabled responder held", 500, longPressDelay, false},
	} {
		m, h, in := setup()
		now := time.Duration(0)
		in.touch(driver.GestureBegan, at(1, 100, c.y), at(1, 100, c.y), now)
		if c.hold > 0 {
			now += c.hold
			in.step(now)
		}
		now += 16 * time.Millisecond
		in.touch(driver.GestureChanged, at(1, 100, c.y-60), at(1, 100, c.y-60), now)
		now += 16 * time.Millisecond
		in.touch(driver.GestureChanged, at(1, 100, c.y-120), at(1, 100, c.y-120), now)
		now += 16 * time.Millisecond
		in.touch(driver.GestureEnded, at(1, 100, c.y-120), nil, now)

		var phases []driver.GesturePhase
		for _, ev := range h.events {
			if ev.Kind == driver.EventTouch {
				phases = append(phases, ev.Phase)
			}
		}
		if keeps := !slices.Contains(phases, driver.GestureCancelled); keeps != c.keeps {
			t.Errorf("%s: touch phases = %v, kept %v, want %v", c.name, phases, keeps, c.keeps)
		}
		if scrolled := m.view(1).offset.Y != 0; scrolled == c.keeps {
			t.Errorf("%s: scroll offset = %v, scrolled %v, want %v", c.name, m.view(1).offset, scrolled, !c.keeps)
		}
		if m.blocking != nil {
			t.Errorf("%s: view %d still blocking after finger lifted", c.name, m.blocking.id)
		}
	}

	// An enclosing pan is also cancelled when a responder long-presses.
	{
		m, h, in := setup()
		m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemEvents, ID: 1, Events: 1<<driver.EventScroll | 1<<driver.EventPan}}})
		in.touch(driver.GestureBegan, at(1, 100, 100), at(1, 100, 100), 0)
		in.step(longPressDelay)
		in.touch(driver.GestureChanged, at(1, 100, 40), at(1, 100, 40), longPressDelay+16*time.Millisecond)
		in.touch(driver.GestureEnded, at(1, 100, 40), nil, longPressDelay+32*time.Millisecond)
		for _, ev := range h.events {
			if ev.Kind == driver.EventPan {
				t.Errorf("enclosing pan ran after responder long press: %+v", ev)
			}
		}
	}

	// A second finger lifting while the first stays down keeps the block until all fingers lift.
	m, _, in := setup()
	in.touch(driver.GestureBegan, at(1, 100, 100), at(1, 100, 100), 0)
	in.step(longPressDelay)
	if m.blocking != m.view(2) {
		t.Fatalf("blocking after long press = %v, want view 2", m.blocking)
	}
	f1 := finger{id: 1, page: driver.Point{X: 100, Y: 100}}
	f2 := finger{id: 2, page: driver.Point{X: 200, Y: 100}}
	in.touch(driver.GestureBegan, []finger{f2}, []finger{f1, f2}, longPressDelay+10*time.Millisecond)
	in.touch(driver.GestureEnded, []finger{f2}, []finger{f1}, longPressDelay+20*time.Millisecond)
	if m.blocking != m.view(2) {
		t.Fatalf("blocking cleared while first finger remained down: %v", m.blocking)
	}
	in.touch(driver.GestureEnded, []finger{f1}, nil, longPressDelay+30*time.Millisecond)
	if m.blocking != nil {
		t.Fatalf("blocking stayed set after all fingers lifted: %v", m.blocking)
	}

	// Render-layer mini programs also toggle touchCapture (bit 16) immediately on long press and clear it on lift.
	m, h, _ := setup()
	h.batches = nil
	m.touch(2, 1, driver.GestureBegan, at(1, 100, 100), at(1, 100, 100), 0)
	m.press(2, driver.EventLongPress, driver.Point{X: 100, Y: 100})
	if m.blocking != m.view(2) {
		t.Fatalf("render-layer blocking after long press = %v, want view 2", m.blocking)
	}
	m.touch(2, 2, driver.GestureEnded, at(1, 100, 100), nil, longPressDelay+20*time.Millisecond)
	if m.blocking != nil {
		t.Fatalf("render-layer blocking after lift = %v, want nil", m.blocking)
	}
	// touchPress(1)|touchPressInOut(2)|touchLongPress(4)|touchFollow(8) = 15; with touchCapture(16) = 31.
	if got := h.ops("e"); len(got) != 2 || got[0] != "[2,31]" || got[1] != "[2,15]" {
		t.Fatalf("render-layer long press ops = %v, want [[2,31] [2,15]]", got)
	}
}

// TestFocusAgainAfterBlur focuses a field, lets the user dismiss its keyboard, and focuses it again: the render layer focuses only when its focus property changes.
func TestFocusAgainAfterBlur(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	focus := driver.MountItem{Kind: driver.ItemFocus, ID: 1}
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindInput}, frame(1, 0, 0, 200, 40),
		{Kind: driver.ItemInput, ID: 1, Payload: &driver.InputConfig{}}, focus,
	}})
	m.field(1, driver.EventFocus, "")
	if got := lastOp(h, "fo", "["); got != "[1,true]" {
		t.Errorf("focusing sent %s", got)
	}
	m.field(1, driver.EventBlur, "")
	if got := lastOp(h, "fo", "["); got != "[1,false]" {
		t.Errorf("the field's own blur sent %s", got)
	}
	m.mount(&driver.MountBatch{Items: []driver.MountItem{focus}})
	if got := lastOp(h, "fo", "["); got != "[1,true]" {
		t.Errorf("focusing again sent %s", got)
	}
}

func TestCoreTreePressAndOutsideFollowKeyframes(t *testing.T) {
	var pressed core.Point
	var presses, outside int
	var clock time.Duration
	p := newMPHarness(t, func(*core.Scope) core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(375), Height: core.Pt(667)},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Width:  core.Pt(100),
						Height: core.Pt(60),
						Animation: core.KeyframeAnimation{
							Keyframes: core.CustomKeyframes(
								core.KeyframeStep{Offset: 0, TranslateX: 0},
								core.KeyframeStep{Offset: 1, TranslateX: 2},
							),
							Duration: 400 * time.Millisecond,
						},
					},
					OnPress: func(e core.PressEvent) {
						presses++
						pressed = e.Position
					},
				},
				core.Overlay{
					AnchorBounds:   func() core.Bounds { return core.Bounds{Origin: core.Point{X: 20, Y: 200}} },
					OnPressOutside: func(core.Point) { outside++ },
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Width:  core.Pt(80),
								Height: core.Pt(50),
								Animation: core.KeyframeAnimation{
									Keyframes: core.CustomKeyframes(
										core.KeyframeStep{Offset: 0, TranslateX: 0},
										core.KeyframeStep{Offset: 1, TranslateX: 2},
									),
									Duration: 400 * time.Millisecond,
								},
							},
						},
					},
				},
			},
		}
	})
	p.m.clock = func() time.Duration { return clock }
	// Halfway through 400ms: the 100x60 button is shifted +100pt to x=100..200, y=0..60,
	// and the 80x50 overlay at (20,200) is shifted +80pt to x=100..180, y=200..250.
	clock = 200 * time.Millisecond
	in := newScreenInput(p.m)
	tap := func(x, y driver.Points) {
		in.touch(driver.GestureBegan, at(1, x, y), at(1, x, y), clock)
		in.touch(driver.GestureEnded, at(1, x, y), nil, clock+16*time.Millisecond)
		p.flush()
	}

	// Tap at (130, 25): hits the shifted button with local Position (30, 25), outside the overlay.
	tap(130, 25)
	if presses != 1 || !nearPoint(pressed, driver.Point{X: 30, Y: 25}) || outside != 1 {
		t.Fatalf("shifted button tap: presses=%d pos=%v outside=%d, want 1, (30,25), 1", presses, pressed, outside)
	}

	// Tap at (40, 25) (untransformed button ghost): misses the button.
	tap(40, 25)
	if presses != 1 {
		t.Fatalf("untransformed ghost tap triggered OnPress: presses=%d", presses)
	}

	// Tap at (130, 220): lands inside the keyframe-shifted overlay, so OnPressOutside does not fire.
	beforeOutside := outside
	tap(130, 220)
	if outside != beforeOutside {
		t.Fatalf("tap inside keyframe-shifted overlay fired OnPressOutside: %d -> %d", beforeOutside, outside)
	}
}
