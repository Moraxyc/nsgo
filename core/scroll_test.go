package core

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSnapTargets(t *testing.T) {
	snap := func(b ScrollBehavior, offset, projected Points, v float32, viewport, content Points) Points {
		t.Helper()
		at, ok := b.SnapTarget(offset, projected, v, viewport, content)
		if !ok {
			t.Fatalf("%+v does not snap", b)
		}
		return at
	}
	// Pages of 300 in 1000 points of content (the last page is short):
	// one page per fling, wherever the fling would glide.
	paging := ScrollBehavior{Paging: true}
	for _, c := range []struct {
		offset, projected Points
		v                 float32
		want              Points
	}{{100, 100, 0, 0}, {100, 900, 1, 300}, {650, 900, 1, 700}, {250, 0, -1, 0}} {
		if got := snap(paging, c.offset, c.projected, c.v, 300, 1000); got != c.want {
			t.Errorf("paging from %v: %v, want %v", c.offset, got, c.want)
		}
	}
	// Items of 120 centered in a 300 viewport: k * 120 - 90.
	interval := ScrollBehavior{SnapToInterval: 120, SnapToAlignment: SnapCenter}
	if got := snap(interval, 200, 200, 0, 300, 2000); got != 150 {
		t.Errorf("settled at %v, want 150", got)
	}
	// A fast fling glides past several items, rounded forward.
	if got := snap(interval, 200, 700, 2, 300, 2000); got != 750 {
		t.Errorf("fling to %v, want 750", got)
	}
	one := interval
	one.DisableIntervalMomentum = true
	if got := snap(one, 200, 700, 2, 300, 2000); got != 270 {
		t.Errorf("one step to %v, want 270", got)
	}
	offsets := ScrollBehavior{SnapToOffsets: []Points{900, 0, 500}}
	if got := snap(offsets, 520, 600, 2, 300, 2000); got != 900 {
		t.Errorf("offsets fling to %v, want 900", got)
	}
	if got := snap(offsets, 520, 520, 0, 300, 2000); got != 500 {
		t.Errorf("offsets settle at %v, want 500", got)
	}
	if _, ok := (&ScrollBehavior{}).SnapTarget(10, 10, 1, 300, 2000); ok {
		t.Error("a free scroll view snapped")
	}
	if r := (&ScrollBehavior{}).Deceleration(); r != driver.DecelerationNormal {
		t.Errorf("rate %v", r)
	}
	if r := paging.Deceleration(); r != DecelerationFast {
		t.Errorf("paging rate %v", r)
	}
	if p := driver.Projected(100, 1, driver.DecelerationNormal); p < 590 || p > 600 {
		t.Errorf("projected %v", p)
	}
}

func TestScrollConfigEventsAndCommands(t *testing.T) {
	var ref Ref
	var snapped *Signal[bool]
	var refreshing *Signal[bool]
	var zoom *Signal[float32]
	var events []string
	var last ScrollEvent
	record := func(name string) func(ScrollEvent) {
		return func(e ScrollEvent) { events = append(events, name); last = e }
	}
	h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
		snapped = NewSignal(cx, false)
		refreshing = NewSignal(cx, false)
		zoom = NewSignal(cx, float32(1))
		return Scroll{
			TestID: "scroll",
			Ref:    &ref,
			BehaviorFunc: func() ScrollBehavior {
				if snapped.Get() {
					return ScrollBehavior{SnapToOffsets: []Points{0, 300}, ContentInset: Edges{Top: 20}}
				}
				return ScrollBehavior{Paging: true}
			},
			ContentOffset:     Point{Y: 120},
			Refreshing:        refreshing.Get,
			OnRefresh:         func() { events = append(events, "refresh"); refreshing.Set(true) },
			OnScroll:          record("scroll"),
			OnScrollDragStart: record("drag"),
			OnMomentumEnd:     record("rest"),
			MaxZoomScale:      4,
			ZoomScaleFunc:     zoom.Get,
			Style:             Style{Height: Pt(200)},
			Children:          []Node{View{Style: Style{Height: Pt(1000)}}},
		}
	})
	b := h.commit()
	var cfg *driver.ScrollConfig
	var mask driver.EventMask
	var scrollTo []driver.MountItem
	for _, it := range b.Items {
		switch it.Kind {
		case driver.ItemScrollConfig:
			cfg = it.Scroll()
		case driver.ItemEvents:
			if it.ID == h.find("scroll").id {
				mask = it.Events
			}
		case driver.ItemScrollTo:
			scrollTo = append(scrollTo, it)
		}
	}
	if cfg == nil || !cfg.Behavior.Paging || cfg.MinZoomScale != 1 || cfg.MaxZoomScale != 4 || cfg.ZoomScale != 1 ||
		!cfg.Refreshable || cfg.Refreshing || !cfg.Zooms() {
		t.Fatalf("config %+v", cfg)
	}
	if !mask.Has(driver.EventScroll) || !mask.Has(driver.EventScrollDragStart) || !mask.Has(driver.EventMomentumEnd) ||
		!mask.Has(driver.EventRefresh) || mask.Has(driver.EventScrollDragEnd) || mask.Has(driver.EventMomentumStart) {
		t.Fatalf("mask %b", mask)
	}
	if len(scrollTo) != 1 || scrollTo[0].Point != (Point{Y: 120}) || scrollTo[0].Animated {
		t.Fatalf("initial offset %+v", scrollTo)
	}
	if k := kinds(h.commit()); k[driver.ItemScrollConfig] != 0 {
		t.Fatalf("resent an unchanged config: %v", k)
	}

	snapped.Set(true)
	zoom.Set(9)
	b = h.commit()
	cfg = nil
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollConfig {
			cfg = it.Scroll()
		}
	}
	if cfg == nil || cfg.Behavior.Paging || len(cfg.Behavior.SnapToOffsets) != 2 || cfg.Behavior.ContentInset.Top != 20 ||
		cfg.ZoomScale != 4 {
		t.Fatalf("changed config %+v", cfg)
	}

	id := h.find("scroll").id
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollDragStart, ID: id, Point: Point{Y: 130}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: id, Point: Point{X: 10, Y: 300}, Value: 2, Count: 1})
	h.tree.Dispatch(driver.Event{Kind: driver.EventMomentumEnd, ID: id, Point: Point{X: 10, Y: 300}})
	want := ScrollEvent{Offset: Point{X: 10, Y: 300}, ContentSize: Size{Width: 600, Height: 2000},
		Size: Size{Width: 300, Height: 200}, ZoomScale: 2}
	if len(events) != 3 || events[0] != "drag" || events[1] != "scroll" || events[2] != "rest" || last != want {
		t.Fatalf("events %v, last %+v, want %+v", events, last, want)
	}

	h.tree.Dispatch(driver.Event{Kind: driver.EventRefresh, ID: id, Point: Point{Y: -70}})
	b = h.commit()
	cfg = nil
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollConfig {
			cfg = it.Scroll()
		}
	}
	if events[len(events)-1] != "refresh" || cfg == nil || !cfg.Refreshing {
		t.Fatalf("refresh: events %v, config %+v", events, cfg)
	}
	// A refresh the app does not take is sent back as not refreshing.
	refreshing.Set(false)
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventRefresh, ID: id})
	refreshing.Set(false)
	b = h.commit()
	if k := kinds(b); k[driver.ItemScrollConfig] != 1 {
		t.Fatalf("refresh not answered: %v", k)
	}

	ref.ZoomTo(10, &Point{X: 50, Y: 60}, true)
	ref.ZoomTo(0, nil, false)
	var zooms []*driver.ZoomRequest
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemZoomTo {
			zooms = append(zooms, it.Zoom())
			if it.Animated != (len(zooms) == 1) {
				t.Fatalf("zoom %d animated %v", len(zooms), it.Animated)
			}
		}
	}
	if len(zooms) != 2 || zooms[0].Scale != 4 || *zooms[0].Center != (Point{X: 50, Y: 60}) ||
		zooms[1].Scale != 1 || zooms[1].Center != nil {
		t.Fatalf("zooms %+v", zooms)
	}
}

func TestScrollEventsFollowTheThrottle(t *testing.T) {
	var got []Points
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		return Scroll{TestID: "scroll", ScrollEventThrottle: 100 * time.Millisecond,
			OnScroll: func(e ScrollEvent) { got = append(got, e.Offset.Y) },
			Children: []Node{View{Style: Style{Height: Pt(2000)}}}}
	})
	h.commit()
	id := h.find("scroll").id
	scroll := func(y Points) { h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: id, Point: Point{Y: y}}) }
	scroll(10)
	h.clock.Advance(30 * time.Millisecond)
	scroll(20)
	scroll(30)
	if !slices.Equal(got, []Points{10}) {
		t.Fatalf("within the throttle: reported %v, want [10]", got)
	}
	h.clock.Advance(70 * time.Millisecond)
	h.drain()
	if !slices.Equal(got, []Points{10, 30}) {
		t.Fatalf("after the throttle: reported %v, want [10 30]", got)
	}
	h.clock.Advance(150 * time.Millisecond)
	scroll(40)
	if !slices.Equal(got, []Points{10, 30, 40}) {
		t.Fatalf("a scroll after a quiet interval: reported %v, want [10 30 40]", got)
	}
}

// A throttled report still waiting when its scroll view goes is dropped, wherever its timer is by then.
func TestThrottledScrollReportEndsWithItsView(t *testing.T) {
	for _, when := range []string{"timer pending", "timer fired", "timer too late to stop"} {
		t.Run(when, func(t *testing.T) {
			var got []Points
			var show *Signal[bool]
			h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
				show = NewSignal(cx, true)
				return Show{When: show.Get, Then: func(*Scope) Node {
					return Scroll{TestID: "scroll", ScrollEventThrottle: 100 * time.Millisecond,
						OnScroll: func(e ScrollEvent) { got = append(got, e.Offset.Y) },
						Children: []Node{View{Style: Style{Height: Pt(2000)}}}}
				}}
			})
			h.commit()
			n := h.find("scroll")
			sc := n.scroll
			for _, y := range []Points{10, 20} {
				h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: n.id, Point: Point{Y: y}})
			}
			if !sc.waiting {
				t.Fatal("the second offset does not wait for the throttle")
			}
			if when == "timer fired" {
				h.clock.Advance(100 * time.Millisecond)
			}
			stop, stopped := sc.waitStop, false
			sc.waitStop = func() bool {
				stopped = true
				return when != "timer too late to stop" && stop()
			}
			show.Set(false)
			h.commit()
			if !stopped {
				t.Error("nothing stopped the timer of a view that went")
			}
			h.clock.Advance(300 * time.Millisecond)
			h.drain()
			if !slices.Equal(got, []Points{10}) {
				t.Errorf("reported %v, want [10]", got)
			}
		})
	}
}

// A report from before the platform applied the scrolls the app asked for
// is stale; one after them is not.
func TestScrollEventsMarkStaleReports(t *testing.T) {
	type report struct {
		y     Points
		stale bool
	}
	var got []report
	ref := &Ref{}
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		return Scroll{Ref: ref, OnScroll: func(e ScrollEvent) { got = append(got, report{e.Offset.Y, e.Stale}) },
			Children: []Node{View{Style: Style{Height: Pt(2000)}}}}
	})
	h.commit()
	scroll := func(y Points, applied uint32) {
		h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: ref.n.id, Point: Point{Y: y}, Count: applied})
	}
	scroll(5, 0)
	ref.ScrollTo(Point{Y: 100}, false)
	h.commit()
	ref.ScrollTo(Point{Y: 200}, false)
	h.commit()
	scroll(5, 0)
	scroll(100, 1)
	scroll(200, 2)
	scroll(150, 2)
	want := []report{{5, false}, {5, true}, {100, true}, {200, false}, {150, false}}
	if !slices.Equal(got, want) {
		t.Fatalf("reports %v, want %v", got, want)
	}
}

type inputTestBar struct {
	watched *[]ScrollEvent
}

func (b inputTestBar) Scrollbar(cx *Scope, target *Ref, horizontal bool) Node {
	cx.WatchScroll(func() *Ref { return target }, func(e ScrollEvent) {
		*b.watched = append(*b.watched, e)
	})
	return View{TestID: "input-bar", Style: Style{Position: Absolute, Right: Pt(0), Top: Pt(0), Bottom: Pt(0), Width: Pt(8)}}
}

func TestMultilineInputScrollAndScrollbar(t *testing.T) {
	var ref Ref
	var events []ScrollEvent
	var watched []ScrollEvent
	var multiline *Signal[bool]
	text := strings.Repeat("line of text\n", 20)

	h := newHost(t, Size{Width: 240, Height: 200}, func(cx *Scope) Node {
		multiline = NewSignal(cx, true)
		return Show{
			When: multiline.Get,
			Then: func(*Scope) Node {
				return Input{
					TestID:       "notes",
					Ref:          &ref,
					Multiline:    true,
					DefaultValue: text,
					Bar:          inputTestBar{watched: &watched},
					OnScroll:     func(e ScrollEvent) { events = append(events, e) },
					Style:        Style{Width: Pt(200), Height: Pt(80), Padding: All(6)},
				}
			},
			Else: func(*Scope) Node {
				return Input{
					TestID:       "single",
					DefaultValue: "one line",
					Bar:          inputTestBar{watched: &watched},
					Style:        Style{Width: Pt(200), Height: Pt(32)},
				}
			},
		}
	})
	b := h.commit()
	in := h.find("notes")
	if in == nil {
		t.Fatal("missing multiline input")
	}
	if in.ChildCount() != 0 {
		t.Fatalf("multiline input must stay a layout leaf, got ChildCount=%d", in.ChildCount())
	}
	if len(in.nativeChildren()) != 1 || in.input.barHost == nil {
		t.Fatalf("expected barHost as native child of multiline input, got %d", len(in.nativeChildren()))
	}
	var cfg *driver.InputConfig
	var mask driver.EventMask
	for _, it := range b.Items {
		if it.Kind == driver.ItemInput && it.ID == in.id {
			cfg = it.Input()
		}
		if it.Kind == driver.ItemEvents && it.ID == in.id {
			mask = it.Events
		}
	}
	if cfg == nil || !cfg.HideIndicator {
		t.Fatalf("expected ItemInput HideIndicator=true when Bar is set, got %+v", cfg)
	}
	if !mask.Has(driver.EventScroll) {
		t.Fatalf("expected EventScroll on multiline input, mask=%b", mask)
	}
	if len(watched) == 0 || watched[len(watched)-1].ContentSize.Height <= watched[len(watched)-1].Size.Height {
		t.Fatalf("expected initial WatchScroll with overflow, got %+v", watched)
	}

	// Programmatic ScrollTo emits ItemScrollTo and reconciles stale/applied reports without loops.
	ref.ScrollTo(Point{Y: 50}, false)
	b = h.commit()
	var scrollItems []driver.MountItem
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollTo && it.ID == in.id {
			scrollItems = append(scrollItems, it)
		}
	}
	if len(scrollItems) != 1 || scrollItems[0].Point.Y != 50 || scrollItems[0].Animated {
		t.Fatalf("ItemScrollTo = %+v, want Y=50 non-animated", scrollItems)
	}
	// Stale report (Count 0) is marked stale; applied report (Count 1) settles and updates platformScroll.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: in.id, Point: Point{Y: 10}, Count: 0})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: in.id, Point: Point{Y: 50}, Size: Size{Width: 200, Height: 340}, Count: 1})
	h.commit()
	if len(events) != 2 || !events[0].Stale || events[1].Stale || events[1].Offset.Y != 50 || events[1].ContentSize.Height != 340 {
		t.Fatalf("OnScroll events = %+v", events)
	}
	if last := watched[len(watched)-1]; last.Offset.Y != 50 || last.ContentSize.Height != 340 {
		t.Fatalf("WatchScroll last = %+v, want Offset.Y=50 ContentSize.Height=340", last)
	}

	// ScrollToEnd scrolls to the bottom of the scrollable height.
	ref.ScrollToEnd(true)
	b = h.commit()
	scrollItems = nil
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollTo && it.ID == in.id {
			scrollItems = append(scrollItems, it)
		}
	}
	if len(scrollItems) != 1 || scrollItems[0].Point.Y != 260 || !scrollItems[0].Animated {
		t.Fatalf("ScrollToEnd ItemScrollTo = %+v, want Y=260 animated", scrollItems)
	}

	// Single-line inputs never mount a barHost or listen for EventScroll.
	multiline.Set(false)
	b = h.commit()
	single := h.find("single")
	if single == nil || single.input.barHost != nil {
		t.Fatalf("single-line input should not mount a barHost")
	}
	for _, it := range b.Items {
		if it.Kind == driver.ItemEvents && it.ID == single.id && it.Events.Has(driver.EventScroll) {
			t.Fatalf("single-line input should not request EventScroll")
		}
	}
}

func TestSetScrollbarsAppliesToMultilineInputs(t *testing.T) {
	var watched []ScrollEvent
	h := newHost(t, Size{Width: 240, Height: 200}, func(cx *Scope) Node {
		return View{Children: []Node{
			Input{TestID: "a", Multiline: true, DefaultValue: strings.Repeat("row\n", 15), Style: Style{Width: Pt(200), Height: Pt(60)}},
			Input{TestID: "hidden", Multiline: true, HideIndicator: true, DefaultValue: strings.Repeat("row\n", 15), Style: Style{Width: Pt(200), Height: Pt(60)}},
		}}
	})
	h.commit()
	if h.find("a").input.barHost != nil {
		t.Fatal("barHost mounted before SetScrollbars")
	}
	h.root.SetScrollbars(inputTestBar{watched: &watched})
	h.commit()
	if h.find("a").input.barHost == nil || !h.find("a").input.config.HideIndicator {
		t.Fatal("SetScrollbars did not mount barHost or hide indicator on multiline input")
	}
	if h.find("hidden").input.barHost != nil {
		t.Fatal("SetScrollbars mounted barHost on HideIndicator multiline input")
	}
	h.root.SetScrollbars(nil)
	h.commit()
	if h.find("a").input.bar.Get() != nil || h.find("a").input.config.HideIndicator {
		t.Fatal("SetScrollbars(nil) did not clear bar or restore indicator")
	}
}

func TestNarrowInputDoesNotOverflowVerticalScroll(t *testing.T) {
	h := newHost(t, Size{Width: 375, Height: 600}, func(cx *Scope) Node {
		return Scroll{
			TestID: "scroll",
			Style:  Style{Width: Pct(100), Height: Pt(400)},
			Children: []Node{
				View{
					Style: Style{Width: Pct(100), Padding: Edges{Left: 20, Right: 20}, Gap: 12},
					Children: []Node{
						View{
							Style: Style{Direction: Row, Gap: 12, Width: Pct(100)},
							Children: []Node{
								Input{TestID: "title", Style: Style{FlexGrow: 1, Padding: Edges{Left: 12, Right: 12}, Height: Pt(40)}},
								Input{TestID: "year", Style: Style{Width: Pt(96), Padding: Edges{Left: 12, Right: 12}, Height: Pt(40)}},
							},
						},
						View{Style: Style{Height: Pt(800)}},
					},
				},
			},
		}
	})
	h.commit()
	sc := h.find("scroll")
	if sc == nil {
		t.Fatal("missing scroll")
	}
	if sw := sc.roundedLayout().ScrollWidth(); sw != 0 {
		t.Fatalf("narrow input leaked layout ScrollWidth=%v, want 0", sw)
	}
	if sc.scroll.content.Width != 375 {
		t.Fatalf("vertical scroll content width = %v, want 375", sc.scroll.content.Width)
	}
	if sc.scroll.content.Height <= 400 {
		t.Fatalf("vertical scroll content height = %v, want > 400", sc.scroll.content.Height)
	}
}

func TestSingleAxisScrollLocksCrossAxisContentSize(t *testing.T) {
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		return View{
			Style: Style{Width: Pt(300), Height: Pt(200)},
			Children: []Node{
				Scroll{
					TestID:   "vertical",
					Style:    Style{Width: Pt(300), Height: Pt(100)},
					Children: []Node{View{Style: Style{Width: Pt(500), Height: Pt(400)}}},
				},
				Scroll{
					TestID:     "horizontal",
					Horizontal: true,
					Style:      Style{Width: Pt(300), Height: Pt(100)},
					Children:   []Node{View{Style: Style{Width: Pt(500), Height: Pt(400)}}},
				},
			},
		}
	})
	h.commit()
	v := h.find("vertical")
	if v.scroll.content != (Size{Width: 300, Height: 400}) {
		t.Fatalf("vertical scroll content = %+v, want {300 400}", v.scroll.content)
	}
	hz := h.find("horizontal")
	if hz.scroll.content != (Size{Width: 500, Height: 100}) {
		t.Fatalf("horizontal scroll content = %+v, want {500 100}", hz.scroll.content)
	}
}

func TestCappedMultilineInputDoesNotOverflowParentScroll(t *testing.T) {
	h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
		return Scroll{
			TestID: "scroll",
			Style:  Style{Width: Pt(300), Height: Pt(200)},
			Children: []Node{
				Input{
					TestID:       "notes",
					Multiline:    true,
					DefaultValue: strings.Repeat("line\n", 30),
					Style:        Style{Width: Pt(280), MaxHeight: Pt(80), Padding: All(8)},
				},
			},
		}
	})
	h.commit()
	sc := h.find("scroll")
	if sc.scroll.content != (Size{Width: 300, Height: 200}) {
		t.Fatalf("scroll content = %+v, want {300 200} (multiline input must not overflow parent scroll)", sc.scroll.content)
	}
}

type virtualTestBar struct {
	watched *[]ScrollEvent
	target  **Ref
}

func (b virtualTestBar) Scrollbar(cx *Scope, target *Ref, _ bool) Node {
	*b.target = target
	cx.WatchScroll(func() *Ref { return target }, func(e ScrollEvent) {
		*b.watched = append(*b.watched, e)
	})
	return View{}
}

func TestScrollVirtualRangeConfigEventsAndBar(t *testing.T) {
	var (
		origin  *Signal[float64]
		watched []ScrollEvent
		barRef  *Ref
		scrubs  []float64
		scrollR Ref
	)
	h := newHost(t, Size{Width: 300, Height: 600}, func(cx *Scope) Node {
		origin = NewSignal(cx, 13_500_000.0)
		return Scroll{
			Ref:    &scrollR,
			TestID: "vscroll",
			Bar:    virtualTestBar{watched: &watched, target: &barRef},
			VirtualRange: func() ScrollRange {
				return ScrollRange{Total: 28_000_000, Origin: origin.Get()}
			},
			OnVirtualScroll: func(offset float64) { scrubs = append(scrubs, offset) },
			Style:           Style{Width: Pt(300), Height: Pt(600)},
			Children:        []Node{View{Style: Style{Height: Pt(1_000_000)}}},
		}
	})
	h.commit()
	sc := h.find("vscroll")
	if sc.scroll.config.VirtualTotal != 28_000_000 || sc.scroll.config.VirtualOrigin != 13_500_000 {
		t.Fatalf("ScrollConfig virtual range = (%v, %v), want (28M, 13.5M)", sc.scroll.config.VirtualTotal, sc.scroll.config.VirtualOrigin)
	}
	// Dispatching EventVirtualScroll invokes OnVirtualScroll.
	h.tree.Dispatch(driver.Event{Kind: driver.EventVirtualScroll, ID: sc.id, VirtualOffset: 7_000_000})
	h.commit()
	if len(scrubs) != 1 || scrubs[0] != 7_000_000 {
		t.Fatalf("OnVirtualScroll = %v, want [7000000]", scrubs)
	}
	// ScrollbarMaker's watched ref sees the scaled virtual range and maps ScrollTo back to OnVirtualScroll.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 500_000}})
	h.commit()
	if len(watched) == 0 {
		t.Fatal("bar did not receive WatchScroll")
	}
	last := watched[len(watched)-1]
	if last.ContentSize.Height != virtualBarExtent {
		t.Fatalf("bar ContentSize.Height = %v, want %v", last.ContentSize.Height, virtualBarExtent)
	}
	wantScaled := Points((14_000_000.0 / (28_000_000.0 - 600.0)) * (virtualBarExtent - 600.0))
	if last.Offset.Y < wantScaled-2 || last.Offset.Y > wantScaled+2 {
		t.Fatalf("bar Offset.Y = %v, want ~%v", last.Offset.Y, wantScaled)
	}
	barRef.ScrollTo(Point{Y: Points((virtualBarExtent - 600) / 4)}, false)
	if len(scrubs) != 2 || scrubs[1] < 6_990_000 || scrubs[1] > 7_010_000 {
		t.Fatalf("bar ScrollTo mapped to %v, want ~7,000,000", scrubs)
	}
	// Updating VirtualOrigin emits a new ItemScrollConfig.
	origin.Set(20_000_000)
	b := h.commit()
	found := false
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollConfig && it.ID == sc.id && it.Scroll().VirtualOrigin == 20_000_000 {
			found = true
		}
	}
	if !found {
		t.Fatal("updating VirtualRange origin did not emit ItemScrollConfig")
	}
}

func TestScrollBehaviorFadingEdgeReachesConfig(t *testing.T) {
	var fade *Signal[FadingEdge]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		fade = NewSignal(cx, FadingEdge{Start: 12, End: 24})
		return Scroll{
			TestID:       "s",
			Style:        Style{FlexGrow: 1},
			BehaviorFunc: func() ScrollBehavior { return ScrollBehavior{FadingEdge: fade.Get()} },
			Children:     []Node{View{Style: Style{Height: Pt(800)}}},
		}
	})
	b := h.commit()
	sc := h.find("s")
	var got FadingEdge
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollConfig && it.ID == sc.id {
			got = it.Scroll().Behavior.FadingEdge
		}
	}
	if got != (FadingEdge{Start: 12, End: 24}) {
		t.Fatalf("initial FadingEdge = %+v, want {12 24}", got)
	}
	fade.Set(FadingEdge{})
	b = h.commit()
	found := false
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollConfig && it.ID == sc.id && it.Scroll().Behavior.FadingEdge.IsNone() {
			found = true
		}
	}
	if !found {
		t.Fatal("clearing FadingEdge did not emit ItemScrollConfig")
	}
}

type pinnedTestBar struct{}

func (pinnedTestBar) Scrollbar(_ *Scope, _ *Ref, _ bool) Node {
	return View{TestID: "built-in-bar", Style: Style{Width: Pt(8), Height: Pct(100)}}
}

func TestBuiltInScrollbarPins2DAndExcludesZoom(t *testing.T) {
	maker := pinnedTestBar{}
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		cx.SetScrollbars(maker)
		return View{Style: Style{FlexGrow: 1}, Children: []Node{
			Scroll{
				TestID:   "plain",
				Style:    Style{Height: Pt(100)},
				Children: []Node{View{Style: Style{Height: Pt(600)}}},
			},
			Scroll{
				TestID:       "zoomable",
				MinZoomScale: 1,
				MaxZoomScale: 3,
				Style:        Style{Height: Pt(100)},
				Children:     []Node{View{Style: Style{Height: Pt(600)}}},
			},
		}}
	})
	b := h.commit()
	plain := h.find("plain")
	zoomable := h.find("zoomable")
	if plain.scroll.barHost == nil {
		t.Fatal("plain scroll view did not mount barHost")
	}
	if zoomable.scroll.barHost != nil {
		t.Fatal("zoomable scroll view mounted a single-axis barHost")
	}
	var pinnedFound bool
	for _, it := range b.Items {
		if it.Kind == driver.ItemStickyCells && it.ID == plain.id {
			for _, c := range it.Sticky() {
				if c.Cell == plain.scroll.barHost.id && c.Pinned && c.Start == 0 && c.End == 0 {
					pinnedFound = true
				}
			}
		}
	}
	if !pinnedFound {
		t.Fatal("barHost did not emit StickyCell{Pinned: true}")
	}
	// Toggling MaxZoomScale dynamically on an ElementScroll updates the bar.
	var scr *Element
	h2 := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		cx.SetScrollbars(maker)
		scr = NewElementOf(cx, ElementScroll)
		scr.SetProps(
			PropTestID("dyn"),
			PropSharedStyle(ShareStyle(Style{Height: Pt(100)})),
			PropMaxZoomScale(3),
		)
		return scr
	})
	h2.commit()
	zNode := h2.find("dyn")
	if zNode.scroll.bar != nil && zNode.scroll.bar.GetUntracked() != nil {
		t.Fatal("dynamically zoomable scroll kept built-in bar")
	}
	scr.SetProps(PropMaxZoomScale(1))
	h2.commit()
	if zNode.scroll.barHost == nil || zNode.scroll.bar.GetUntracked() == nil {
		t.Fatal("disabling zoom did not restore built-in bar")
	}
}

func TestScrollEventProgrammaticFlag(t *testing.T) {
	var ref Ref
	var events []ScrollEvent
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return Scroll{
			Ref:      &ref,
			TestID:   "s",
			Style:    Style{FlexGrow: 1},
			OnScroll: func(e ScrollEvent) { events = append(events, e) },
			Children: []Node{View{Style: Style{Height: Pt(1000)}}},
		}
	})
	h.commit()
	sc := h.find("s")

	// 1. Instant ScrollTo -> Programmatic=true, followed by user scroll -> Programmatic=false.
	ref.ScrollTo(Point{Y: 200}, false)
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 200}, Count: sc.scroll.Issued()})
	if len(events) != 1 || !events[0].Programmatic {
		t.Fatalf("after instant ScrollTo: events=%+v, want Programmatic=true", events)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 240}, Count: sc.scroll.Issued()})
	if len(events) != 2 || events[1].Programmatic {
		t.Fatalf("after user scroll: events=%+v, want Programmatic=false", events)
	}

	// 2. Animated ScrollTo stays Programmatic=true across frames until EventScrollEnd.
	ref.ScrollTo(Point{Y: 500}, true)
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 320}, Count: sc.scroll.Issued()})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 500}, Count: sc.scroll.Issued()})
	if len(events) != 4 || !events[2].Programmatic || !events[3].Programmatic {
		t.Fatalf("during animated ScrollTo: events=%+v, want Programmatic=true", events[2:])
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollEnd, ID: sc.id, Point: Point{Y: 500}, Count: sc.scroll.Issued()})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 480}, Count: sc.scroll.Issued()})
	if len(events) != 5 || events[4].Programmatic {
		t.Fatalf("after EventScrollEnd user scroll: events=%+v, want Programmatic=false", events[4])
	}

	// 3. User drag interrupting an animated ScrollTo clears Programmatic immediately.
	ref.ScrollTo(Point{Y: 100}, true)
	if !ref.IsProgrammaticScrolling() {
		t.Fatal("expected IsProgrammaticScrolling() true after animated ScrollTo")
	}
	h.commit()
	if !ref.IsProgrammaticScrolling() {
		t.Fatal("expected IsProgrammaticScrolling() true while animated ScrollTo is pending")
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 400}, Count: sc.scroll.Issued()})
	if !ref.IsProgrammaticScrolling() {
		t.Fatal("expected IsProgrammaticScrolling() true while animated ScrollTo is easing")
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollDragStart, ID: sc.id, Point: Point{Y: 400}, Count: sc.scroll.Issued()})
	if ref.IsProgrammaticScrolling() {
		t.Fatal("expected IsProgrammaticScrolling() false after drag interrupt")
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 420}, Count: sc.scroll.Issued()})
	if len(events) != 7 || !events[5].Programmatic || events[6].Programmatic {
		t.Fatalf("after drag interrupt: events=%+v, want [true, false]", events[5:])
	}

	// 4. Non-animated ScrollBy does not report IsProgrammaticScrolling().
	ref.ScrollBy(Point{Y: 10})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 430}, Count: sc.scroll.Issued()})
	if ref.IsProgrammaticScrolling() {
		t.Fatal("expected IsProgrammaticScrolling() false for instant ScrollBy")
	}
}
