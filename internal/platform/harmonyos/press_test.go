package harmonyos

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const pressEvents = 1<<driver.EventPress | 1<<driver.EventLongPress | 1<<driver.EventPressDown | 1<<driver.EventPressUp

// rig drives a touchInput with one or more fingers and a clock of its own.
type rig struct {
	t         *testing.T
	in        *touchInput
	events    []driver.Event
	refreshed []driver.NodeID
	clock     time.Duration
	timers    []*rigTimer
	fingers   []driver.Touch
}

type rigTimer struct {
	at   time.Duration
	f    func()
	done bool
}

func newRig(t *testing.T, items ...driver.MountItem) *rig {
	r := &rig{t: t, clock: 10 * time.Second}
	scene := newTouchScene(nil)
	scene.applyBatch(&driver.MountBatch{Root: 1, Items: items})
	r.in = newTouchInput(scene, func(ev driver.Event) { r.events = append(r.events, ev) },
		func(id driver.NodeID) { r.refreshed = append(r.refreshed, id) })
	r.in.now = func() time.Duration { return r.clock }
	r.in.after = func(d time.Duration, f func()) func() {
		tm := &rigTimer{at: r.clock + d, f: f}
		r.timers = append(r.timers, tm)
		return func() { tm.done = true }
	}
	return r
}

func (r *rig) apply(items ...driver.MountItem) {
	for _, it := range items {
		if it.Kind == driver.ItemDelete {
			r.in.forget(it.ID) // as the mounter does
		}
	}
	r.in.scene.applyBatch(&driver.MountBatch{Root: 1, Items: items})
}

func (r *rig) wait(d time.Duration) {
	r.clock += d
	for _, tm := range r.timers {
		if !tm.done && tm.at <= r.clock {
			tm.done = true
			tm.f()
		}
	}
}

func (r *rig) finger(id int, phase driver.GesturePhase, x, y driver.Points) {
	at := driver.Point{X: x, Y: y}
	i := slices.IndexFunc(r.fingers, func(t driver.Touch) bool { return t.ID == id })
	if i < 0 {
		i = len(r.fingers)
		r.fingers = append(r.fingers, driver.Touch{ID: id})
	}
	r.fingers[i].Position, r.fingers[i].PagePosition = at, at
	ev := driver.Event{Kind: driver.EventTouch, Phase: phase, Time: r.clock}
	for k, t := range r.fingers {
		t.Changed = k == i
		ev.Touches = append(ev.Touches, t)
	}
	r.in.touch(ev)
	if phase == driver.GestureEnded || phase == driver.GestureCancelled {
		r.fingers = slices.Delete(r.fingers, i, i+1)
	}
}

func (r *rig) tap(x, y driver.Points) {
	r.finger(0, driver.GestureBegan, x, y)
	r.wait(30 * time.Millisecond)
	r.finger(0, driver.GestureEnded, x, y)
}

// ids are the views that heard kind since the last call, which clears the events.
func (r *rig) ids(kind driver.EventKind) []driver.NodeID {
	var out []driver.NodeID
	for _, ev := range r.events {
		if ev.Kind == kind {
			out = append(out, ev.ID)
		}
	}
	r.events = nil
	return out
}

func (r *rig) wantTap(x, y driver.Points, want ...driver.NodeID) {
	r.t.Helper()
	r.tap(x, y)
	if got := r.ids(driver.EventPress); !slices.Equal(got, want) {
		r.t.Errorf("a tap at %v, %v pressed %v, want %v", x, y, got, want)
	}
}

// box is view id of kind under parent, at a frame, listening for events.
func box(id, parent driver.NodeID, kind driver.ViewKind, x, y, w, h driver.Points, events driver.EventMask) []driver.MountItem {
	items := []driver.MountItem{{Kind: driver.ItemCreate, ID: id, View: kind},
		{Kind: driver.ItemFrame, ID: id, Frame: driver.Bounds{Origin: driver.Point{X: x, Y: y}, Size: driver.Size{Width: w, Height: h}}},
		{Kind: driver.ItemEvents, ID: id, Events: events}}
	if parent != 0 {
		items = append(items, driver.MountItem{Kind: driver.ItemInsert, ID: id, Parent: parent})
	}
	return items
}

func viewProps(id driver.NodeID, p driver.ViewProps) driver.MountItem {
	return driver.MountItem{Kind: driver.ItemViewProps, ID: id, ViewProps: &p}
}

func scrollItems(id driver.NodeID, height driver.Points, c driver.ScrollConfig) []driver.MountItem {
	return []driver.MountItem{{Kind: driver.ItemScrollConfig, ID: id, Payload: &c},
		{Kind: driver.ItemScrollContent, ID: id, Size: driver.Size{Width: 400, Height: height}}}
}

func TestPressPointerEvents(t *testing.T) {
	// A pressable view 2 behind layer 3, which holds pressable 4 and plain 5.
	scene := func(pe driver.PointerEvents) *rig {
		return newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindView, 0, 0, 400, 800, pressEvents),
			box(3, 1, driver.KindView, 0, 0, 400, 800, pressEvents), box(4, 3, driver.KindView, 0, 0, 100, 100, pressEvents),
			box(5, 3, driver.KindView, 0, 200, 100, 100, 0), []driver.MountItem{viewProps(3, driver.ViewProps{PointerEvents: pe})})...)
	}
	none := scene(driver.PointerEventsNone)
	none.wantTap(50, 50, 2)
	none.wantTap(300, 500, 2)
	// Back to auto, the layer takes presses again.
	none.apply(viewProps(3, driver.ViewProps{}))
	none.wantTap(50, 50, 4)
	none.wantTap(300, 500, 3)

	boxNone := scene(driver.PointerEventsBoxNone)
	boxNone.wantTap(50, 50, 4)
	boxNone.wantTap(300, 500, 2)

	only := scene(driver.PointerEventsBoxOnly)
	only.wantTap(50, 50, 3)
	only.wantTap(50, 250, 3)
}

// TestPressPlainCardInBoxNoneCoversWhatIsBehind keeps a tap on a layer's plain card from what the card covers.
func TestPressPlainCardInBoxNoneCoversWhatIsBehind(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindView, 0, 0, 400, 800, pressEvents),
		box(3, 1, driver.KindView, 0, 0, 400, 800, 0), box(4, 3, driver.KindView, 0, 0, 100, 100, 0),
		[]driver.MountItem{viewProps(3, driver.ViewProps{PointerEvents: driver.PointerEventsBoxNone})})...)
	r.wantTap(50, 50)
	r.wantTap(300, 50, 2)
}

// TestPressDisabledViewTakesTheTap sends the tap on a disabled button to the button, which the core drops, never to the row around it.
func TestPressDisabledViewTakesTheTap(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindView, 0, 0, 400, 100, pressEvents),
		box(3, 2, driver.KindView, 0, 0, 100, 100, pressEvents), []driver.MountItem{viewProps(3, driver.ViewProps{Disabled: true})})...)
	r.wantTap(50, 50, 3)
}

func TestPressFollowsHandlerChanges(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, pressEvents), box(2, 1, driver.KindView, 0, 0, 100, 100, 0))...)
	r.wantTap(50, 50, 1)
	r.apply(driver.MountItem{Kind: driver.ItemEvents, ID: 2, Events: pressEvents})
	r.wantTap(50, 50, 2)
	r.apply(driver.MountItem{Kind: driver.ItemEvents, ID: 2})
	r.wantTap(50, 50, 1)
}

func TestPressHitSlop(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindView, 100, 100, 20, 20, pressEvents),
		[]driver.MountItem{viewProps(2, driver.ViewProps{HitSlop: driver.All(15)})})...)
	r.wantTap(90, 90, 2)
	r.wantTap(80, 90)
}

func TestPressSequence(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindView, 10, 20, 100, 100, pressEvents))...)
	kinds := func() []driver.EventKind {
		var out []driver.EventKind
		for _, ev := range r.events {
			if ev.Kind != driver.EventTouch {
				out = append(out, ev.Kind)
			}
		}
		r.events = nil
		return out
	}
	want := func(what string, want ...driver.EventKind) {
		t.Helper()
		if got := kinds(); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	r.tap(50, 60)
	press := r.events[len(r.events)-1]
	if press.Point != (driver.Point{X: 40, Y: 40}) || press.Page != (driver.Point{X: 50, Y: 60}) || press.Count != 1 {
		t.Errorf("press at %v, page %v, count %d", press.Point, press.Page, press.Count)
	}
	want("a tap", driver.EventPressDown, driver.EventPressUp, driver.EventPress)
	r.tap(50, 60)
	if got := r.events[len(r.events)-1].Count; got != 2 {
		t.Errorf("a second tap counts %d", got)
	}
	r.events = nil

	r.finger(0, driver.GestureBegan, 50, 60)
	r.wait(longPressDelay)
	r.finger(0, driver.GestureEnded, 50, 60)
	want("a hold", driver.EventPressDown, driver.EventLongPress, driver.EventPressUp)

	r.finger(0, driver.GestureBegan, 50, 60)
	r.finger(0, driver.GestureChanged, 70, 60)
	r.wait(longPressDelay)
	r.finger(0, driver.GestureEnded, 70, 60)
	want("a move within the view", driver.EventPressDown, driver.EventPressUp, driver.EventPress)

	r.finger(0, driver.GestureBegan, 50, 60)
	r.finger(0, driver.GestureEnded, 300, 60)
	want("a release outside", driver.EventPressDown, driver.EventPressUp)

	r.finger(0, driver.GestureBegan, 50, 60)
	r.finger(1, driver.GestureBegan, 60, 60)
	r.finger(1, driver.GestureEnded, 60, 60)
	r.finger(0, driver.GestureEnded, 50, 60)
	want("a second finger", driver.EventPressDown, driver.EventPressUp)

	r.apply(viewProps(2, driver.ViewProps{DelayLongPress: 100 * time.Millisecond}))
	r.finger(0, driver.GestureBegan, 50, 60)
	r.wait(100 * time.Millisecond)
	r.finger(0, driver.GestureEnded, 50, 60)
	want("a shorter hold", driver.EventPressDown, driver.EventLongPress, driver.EventPressUp)
}

// TestPressIgnoresTheHostsClick keeps ArkUI's click of a tap from pressing twice, while a click with no finger, a screen reader's, presses.
func TestPressIgnoresTheHostsClick(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindScroll, 0, 100, 400, 600, 0),
		scrollItems(2, 2000, driver.ScrollConfig{}), box(3, 2, driver.KindView, 0, 300, 100, 100, pressEvents),
		[]driver.MountItem{{Kind: driver.ItemScrollTo, ID: 2, Point: driver.Point{Y: 200}}})...)
	r.in.clicked(3)
	if len(r.events) != 1 || r.events[0].ID != 3 || r.events[0].Point != (driver.Point{}) || r.events[0].Page != (driver.Point{Y: 200}) {
		t.Errorf("a screen reader's activation sent %+v", r.events)
	}
	r.events = nil
	r.tap(50, 250)
	r.in.clicked(3)
	if got := r.ids(driver.EventPress); !slices.Equal(got, []driver.NodeID{3}) {
		t.Errorf("a tap and its click pressed %v", got)
	}
	r.wait(2 * tapEcho)
	r.in.clicked(3)
	if got := r.ids(driver.EventPress); !slices.Equal(got, []driver.NodeID{3}) {
		t.Errorf("a later activation pressed %v", got)
	}
}

func TestPressInScrollViews(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindScroll, 0, 0, 400, 700, 0),
		scrollItems(2, 2000, driver.ScrollConfig{}), box(3, 2, driver.KindView, 0, 600, 400, 80, pressEvents|1<<driver.EventTouch),
		box(4, 2, driver.KindView, 0, 690, 400, 80, pressEvents), box(5, 1, driver.KindView, 0, 700, 200, 100, pressEvents))...)
	// The row under the bar below the viewport is clipped until it scrolls in.
	r.wantTap(100, 740, 5)
	r.wantTap(100, 640, 3)
	r.in.scene.setScrollOffset(2, driver.Point{Y: 100})
	r.wantTap(100, 640, 4)
	r.in.scene.setScrollOffset(2, driver.Point{})

	// A drag along the scroll view is a scroll, even one that ends where it began.
	r.finger(0, driver.GestureBegan, 100, 640)
	r.finger(0, driver.GestureChanged, 100, 620)
	r.finger(0, driver.GestureEnded, 100, 640)
	if got := r.ids(driver.EventPress); len(got) != 0 {
		t.Errorf("a drag pressed %v", got)
	}

	// The scroll view taking the finger cancels the touches it had, once, and the views hear no more of it.
	r.finger(0, driver.GestureBegan, 100, 640)
	r.in.dragged(2)
	r.finger(0, driver.GestureChanged, 100, 500)
	r.finger(0, driver.GestureEnded, 100, 500)
	var phases []driver.GesturePhase
	for _, ev := range r.events {
		if ev.Kind == driver.EventTouch {
			phases = append(phases, ev.Phase)
			if _, ok := ev.TouchGeometry.Positions[3]; !ok {
				t.Errorf("phase %v did not reach the row", ev.Phase)
			}
		}
	}
	if want := []driver.GesturePhase{driver.GestureBegan, driver.GestureCancelled}; !slices.Equal(phases, want) {
		t.Errorf("touch phases %v, want %v", phases, want)
	}
	r.events = nil

	// A responder that blocks the scroll keeps its touches.
	r.in.blocking = 3
	r.finger(0, driver.GestureBegan, 100, 640)
	r.in.dragged(2)
	r.finger(0, driver.GestureEnded, 100, 640)
	if last := r.events[len(r.events)-1]; last.Kind != driver.EventPress {
		t.Errorf("a blocking responder's finger ended with %v", last.Kind)
	}
	r.events, r.in.blocking = nil, 0

	// A finger that stops a glide presses nothing.
	r.in.glides(2, true)
	r.wantTap(100, 640)
	r.in.glides(2, false)
	r.wantTap(100, 640)
	r.wait(time.Second)
	r.wantTap(100, 640, 3)
}

// TestFingerStoppingAGlideIsTheScrollViews lands a finger on a list that glides: the views hear it cancelled at once and nothing after, while it still pulls the list to refresh and the next finger is theirs.
func TestFingerStoppingAGlideIsTheScrollViews(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindScroll, 0, 0, 400, 800, 0),
		scrollItems(2, 2000, driver.ScrollConfig{Refreshable: true}), box(3, 2, driver.KindView, 0, 0, 400, 400, pressEvents|1<<driver.EventTouch))...)
	for _, glides := range []bool{true, false} {
		r.events, r.refreshed = nil, nil
		if glides {
			r.in.glides(2, true)
		}
		r.finger(0, driver.GestureBegan, 100, 100)
		r.finger(0, driver.GestureChanged, 100, 300)
		r.finger(0, driver.GestureEnded, 100, 300)
		var phases []driver.GesturePhase
		for _, ev := range r.events {
			if ev.Kind == driver.EventTouch {
				phases = append(phases, ev.Phase)
			}
		}
		want := []driver.GesturePhase{driver.GestureBegan, driver.GestureCancelled}
		if !glides {
			want = []driver.GesturePhase{driver.GestureBegan, driver.GestureChanged, driver.GestureEnded}
		}
		if !slices.Equal(phases, want) || !slices.Equal(r.refreshed, []driver.NodeID{2}) {
			t.Errorf("gliding %v: touch phases %v, want %v; refreshed %v", glides, phases, want, r.refreshed)
		}
		r.wait(time.Second)
	}
}

// TestPressRespectsClipAncestor presses beside a clipped container, where a child of its spilling past it takes nothing.
func TestPressRespectsClipAncestor(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 400, 0), box(5, 1, driver.KindView, 0, 120, 300, 40, pressEvents),
		box(2, 1, driver.KindView, 0, 0, 300, 100, 0), box(3, 2, driver.KindView, 0, 20, 300, 40, pressEvents),
		box(4, 2, driver.KindView, 0, 120, 300, 40, pressEvents),
		[]driver.MountItem{{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1, Clip: true}}})...)
	r.wantTap(50, 40, 3)
	r.wantTap(50, 140, 5)
}

// TestPressAfterAGlideWithNoEnd keeps a list pressable when ArkUI never reports the end of a glide, while a finger on one that still moves stops it and presses nothing.
func TestPressAfterAGlideWithNoEnd(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindScroll, 0, 0, 400, 800, 0),
		scrollItems(2, 2000, driver.ScrollConfig{}), box(3, 2, driver.KindView, 0, 0, 400, 2000, pressEvents))...)
	r.in.glides(2, true)
	for range 60 {
		r.wait(16 * time.Millisecond)
		r.in.scrolled(2)
	}
	r.wantTap(100, 640)
	r.wait(glideSilence)
	r.wantTap(100, 640, 3)
	// Scrolls the app makes later are no glide.
	r.in.scrolled(2)
	r.wantTap(100, 640, 3)

	// A drag ends the glide before it, though its end was missed.
	r.in.glides(2, true)
	r.in.dragged(2)
	r.wantTap(100, 640, 3)
}

// TestPressLeavesNativeContent keeps presses off what ArkUI's own content and a screen's header take.
func TestPressLeavesNativeContent(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, pressEvents), box(2, 1, driver.KindInput, 0, 100, 400, 40, 0),
		box(3, 1, driver.KindView, 0, 200, 400, 600, 0),
		[]driver.MountItem{{Kind: driver.ItemScreen, ID: 3, Payload: &driver.ScreenConfig{HeaderHeight: 44}}})...)
	r.wantTap(50, 120)
	r.wantTap(50, 210)
	r.wantTap(50, 300, 1)
}

func TestPressOutside(t *testing.T) {
	outside := driver.EventMask(1 << driver.EventPressOutside)
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindView, 100, 100, 100, 100, outside),
		box(3, 2, driver.KindView, 150, 0, 50, 50, 0), box(4, 1, driver.KindView, 0, 0, 10, 10, outside),
		[]driver.MountItem{{Kind: driver.ItemOverflow, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 100}}},
			{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &driver.ViewStyle{Opacity: 1, Hidden: true}}})...)
	for _, tc := range []struct {
		x, y driver.Points
		want []driver.NodeID
	}{{300, 300, []driver.NodeID{2}}, {150, 150, nil}, {260, 110, nil}} {
		r.tap(tc.x, tc.y)
		if got := r.ids(driver.EventPressOutside); !slices.Equal(got, tc.want) {
			t.Errorf("a press at %v, %v was outside %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}
}

// TestPullRefreshesTheScrollViewInFront pulls in a modal over a refreshable list.
func TestPullRefreshesTheScrollViewInFront(t *testing.T) {
	refreshable := driver.ScrollConfig{Refreshable: true}
	items := slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindScroll, 0, 0, 400, 800, 0), scrollItems(2, 2000, refreshable),
		box(3, 1, driver.KindModal, 0, 0, 400, 800, 0), box(4, 3, driver.KindScroll, 0, 0, 400, 400, 0), scrollItems(4, 2000, refreshable))
	pull := func(r *rig, y, by driver.Points) {
		r.finger(0, driver.GestureBegan, 50, y)
		r.finger(0, driver.GestureChanged, 50, y+by)
		r.finger(0, driver.GestureChanged, 50, y+by+10)
		r.finger(0, driver.GestureEnded, 50, y+by)
	}
	r := newRig(t, items...)
	pull(r, 100, driver.RefreshPull)
	if !slices.Equal(r.refreshed, []driver.NodeID{4}) {
		t.Errorf("a pull in the modal refreshed %v, want 4 once", r.refreshed)
	}
	r.refreshed = nil
	pull(r, 500, driver.RefreshPull) // the modal itself, beside its scroll view
	pull(r, 100, driver.RefreshPull/2)
	r.in.scene.setScrollOffset(4, driver.Point{Y: 50})
	pull(r, 100, driver.RefreshPull)
	if len(r.refreshed) != 0 {
		t.Errorf("refreshed %v, want none", r.refreshed)
	}
}

func TestPressFollowsTransitioningClipPath(t *testing.T) {
	full := driver.DefaultViewStyle
	full.Effects = &driver.Effects{ClipPath: &driver.ClipPath{}}
	narrow := driver.DefaultViewStyle
	narrow.Transition = driver.Transition{Duration: time.Second, Easing: driver.Linear}
	narrow.Effects = &driver.Effects{ClipPath: &driver.ClipPath{Insets: driver.Edges{Right: 80}}}

	r := newRig(t, slices.Concat(
		box(1, 0, driver.KindView, 0, 0, 200, 200, pressEvents),
		box(2, 1, driver.KindView, 0, 0, 100, 100, pressEvents),
		[]driver.MountItem{{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &narrow}},
	)...)

	tr := driver.StartStyleTransition(nil, full, narrow, 0, driver.TransitionDrawn, driver.AnimatedValues{})
	if tr == nil {
		t.Fatal("expected clip-path transition")
	}
	var drawn *driver.ViewStyle
	step := func(at time.Duration) {
		if st, done := tr.At(at); done {
			drawn = nil
		} else {
			drawn = &st
		}
	}
	r.in.scene.style = func(id driver.NodeID) (driver.ViewStyle, bool) {
		if id == 2 && drawn != nil {
			return *drawn, true
		}
		return driver.ViewStyle{}, false
	}

	// Mid-transition at 500ms (drawn [0, 60), target [0, 20)): x=45 is taken, x=75 is refused.
	step(500 * time.Millisecond)
	r.wantTap(45, 50, 2)
	r.wantTap(75, 50, 1)

	// Finger goes down inside drawn clip at x=45, then clip settles to [0, 20) before release: press is refused.
	r.finger(0, driver.GestureBegan, 45, 50)
	step(time.Second)
	r.finger(0, driver.GestureEnded, 45, 50)
	if got := r.ids(driver.EventPress); len(got) != 0 {
		t.Fatalf("release after clip shrank past finger pressed %v, want none", got)
	}
	r.wantTap(45, 50, 1)
	r.wantTap(10, 50, 2)
}

// TestLongPressKeepsTheTouchOfAResponder starts the scroll view on the first move after a long press, before the engine can answer with a claim: a view that claims touches keeps the finger, one that claims none loses it, and so does either without a long press.
func TestLongPressKeepsTheTouchOfAResponder(t *testing.T) {
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindScroll, 0, 0, 400, 800, 0),
		scrollItems(2, 2000, driver.ScrollConfig{}), box(3, 2, driver.KindView, 0, 0, 400, 400, pressEvents|1<<driver.EventTouch),
		[]driver.MountItem{{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{TouchResponder: true}}},
		box(4, 2, driver.KindView, 0, 400, 400, 400, pressEvents|1<<driver.EventTouch))...)
	for _, c := range []struct {
		name  string
		y     driver.Points
		hold  time.Duration
		keeps bool
	}{{"responder held", 200, longPressDelay, true}, {"responder swept", 200, 0, false}, {"plain held", 600, longPressDelay, false}} {
		r.events = nil
		r.finger(0, driver.GestureBegan, 100, c.y)
		r.wait(c.hold)
		r.finger(0, driver.GestureChanged, 100, c.y-60)
		r.in.dragged(2)
		r.finger(0, driver.GestureChanged, 100, c.y-120)
		r.finger(0, driver.GestureEnded, 100, c.y-120)
		var phases []driver.GesturePhase
		for _, ev := range r.events {
			if ev.Kind == driver.EventTouch {
				phases = append(phases, ev.Phase)
			}
		}
		if keeps := !slices.Contains(phases, driver.GestureCancelled); keeps != c.keeps {
			t.Errorf("%s: touch phases %v, kept %v, want %v", c.name, phases, keeps, c.keeps)
		}
		if r.in.blocking != 0 {
			t.Errorf("%s: %d still blocks the scroll views after the finger lifted", c.name, r.in.blocking)
		}
		r.wait(time.Second)
	}
}

// TestHoldKeepsTheTouchOfAResponder rests a finger on a button in a view that asks for a hold, which holds a list of its own: the scroll views around and the list inside leave the touch to it, and the button keeps its press.
func TestHoldKeepsTheTouchOfAResponder(t *testing.T) {
	const delay = 300 * time.Millisecond
	r := newRig(t, slices.Concat(box(1, 0, driver.KindView, 0, 0, 400, 800, 0), box(2, 1, driver.KindScroll, 0, 0, 400, 800, 0),
		scrollItems(2, 2000, driver.ScrollConfig{}), box(3, 2, driver.KindView, 0, 0, 400, 400, 1<<driver.EventTouch),
		[]driver.MountItem{viewProps(3, driver.ViewProps{TouchResponder: true, DelayLongPress: delay})},
		box(4, 3, driver.KindView, 0, 0, 400, 100, 1<<driver.EventPress), box(5, 3, driver.KindScroll, 0, 200, 400, 100, 0),
		scrollItems(5, 500, driver.ScrollConfig{}))...)
	for _, c := range []struct {
		name          string
		y, tremble    driver.Points
		hold          time.Duration
		pointer       driver.PointerKind
		scroll        driver.NodeID
		second, keeps bool
		glides        bool
	}{
		{name: "held", y: 50, hold: delay, scroll: 2, keeps: true},
		{name: "held, trembling by 8", y: 50, tremble: 8, hold: delay, scroll: 2, keeps: true},
		{name: "moved by 9", y: 50, tremble: 9, hold: delay, scroll: 2},
		{name: "not held", y: 50, hold: delay - time.Millisecond, scroll: 2},
		{name: "a second finger", y: 50, hold: delay, scroll: 2, second: true},
		{name: "a pen", y: 50, hold: delay, pointer: driver.PointerPen, scroll: 2},
		{name: "a glide stopped", y: 50, hold: delay, scroll: 2, glides: true},
		{name: "the list inside", y: 250, hold: delay, scroll: 5, keeps: true},
		{name: "the list inside, not held", y: 250, hold: delay - time.Millisecond, scroll: 5},
	} {
		r.events = nil
		r.fingers = append(r.fingers, driver.Touch{Pointer: c.pointer})
		if c.glides {
			r.in.glides(2, true)
		}
		r.finger(0, driver.GestureBegan, 100, c.y)
		r.finger(0, driver.GestureChanged, 100, c.y+c.tremble)
		if c.second {
			r.finger(1, driver.GestureBegan, 200, c.y)
		}
		r.wait(c.hold)
		r.in.dragged(c.scroll)
		keeps := !slices.ContainsFunc(r.events, func(ev driver.Event) bool { return ev.Phase == driver.GestureCancelled })
		if keeps != c.keeps {
			t.Errorf("%s: kept %v, want %v", c.name, keeps, c.keeps)
		}
		if c.second {
			r.finger(1, driver.GestureEnded, 200, c.y)
		}
		r.finger(0, driver.GestureEnded, 100, c.y+c.tremble)
		if r.in.blocking != 0 || len(r.in.holds) != 0 {
			t.Errorf("%s: still held after the finger lifted", c.name)
		}
		r.wait(time.Second)
	}
	r.events = nil
	// What it holds may go while the finger stays.
	r.finger(0, driver.GestureBegan, 100, 50)
	r.wait(delay)
	r.apply(driver.MountItem{Kind: driver.ItemRemove, ID: 4}, driver.MountItem{Kind: driver.ItemDelete, ID: 4})
	if r.in.blocking != 3 {
		t.Error("removing a view inside the held one let the touch go")
	}
	r.finger(0, driver.GestureEnded, 100, 50)
	r.apply(box(4, 3, driver.KindView, 0, 0, 400, 100, 1<<driver.EventPress)...)
	r.events = nil
	r.finger(0, driver.GestureBegan, 100, 50)
	r.wait(delay)
	r.finger(0, driver.GestureEnded, 100, 50)
	if got := r.ids(driver.EventPress); !slices.Equal(got, []driver.NodeID{4}) {
		t.Errorf("the button held and let go pressed %v", got)
	}
	for _, removedFirst := range []bool{false, true} {
		r.finger(0, driver.GestureBegan, 100, 150)
		if !removedFirst {
			r.wait(delay)
		}
		r.apply(driver.MountItem{Kind: driver.ItemRemove, ID: 3}, driver.MountItem{Kind: driver.ItemDelete, ID: 3})
		if removedFirst {
			r.wait(delay)
		}
		if r.in.blocking != 0 {
			t.Errorf("a view removed while held keeps the touch from the scroll view, removed first %v", removedFirst)
		}
		r.finger(0, driver.GestureEnded, 100, 150)
		r.apply(append(box(3, 2, driver.KindView, 0, 0, 400, 400, 1<<driver.EventTouch), viewProps(3, driver.ViewProps{TouchResponder: true, DelayLongPress: delay}))...)
	}
}
