package core

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestScrollFlushesPendingThrottledOffsetBeforeObservedPhaseBoundaries checks
// that a pending throttled OnScroll flushes before any subscribed drag,
// momentum, or scroll-end boundary on the same scroll view, without firing a
// duplicate when the throttle interval later passes, without flushing other
// scroll views, and without flushing on unsubscribed phase boundaries.
func TestScrollFlushesPendingThrottledOffsetBeforeObservedPhaseBoundaries(t *testing.T) {
	var events []string
	var otherScrolls []Points
	h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
		return View{Style: Style{FlexGrow: 1}, Children: []Node{
			Scroll{
				TestID:              "main",
				Style:               Style{Height: Pt(200)},
				ScrollEventThrottle: 500 * time.Millisecond,
				OnScroll: func(e ScrollEvent) {
					events = append(events, fmt.Sprintf("scroll:%.0f", e.Offset.Y))
				},
				OnScrollDragStart: func(e ScrollEvent) {
					events = append(events, fmt.Sprintf("dragStart:%.0f", e.Offset.Y))
				},
				OnScrollDragEnd: func(e ScrollEvent) {
					events = append(events, fmt.Sprintf("dragEnd:%.0f", e.Offset.Y))
				},
				OnMomentumStart: func(e ScrollEvent) {
					events = append(events, fmt.Sprintf("momStart:%.0f", e.Offset.Y))
				},
				OnMomentumEnd: func(e ScrollEvent) {
					events = append(events, fmt.Sprintf("momEnd:%.0f", e.Offset.Y))
				},
				OnScrollEnd: func(e ScrollEvent) {
					events = append(events, fmt.Sprintf("scrollEnd:%.0f", e.Offset.Y))
				},
				Children: []Node{View{Style: Style{Height: Pt(1200)}}},
			},
			Scroll{
				TestID:              "other",
				Style:               Style{Height: Pt(100)},
				ScrollEventThrottle: 500 * time.Millisecond,
				OnScroll: func(e ScrollEvent) {
					otherScrolls = append(otherScrolls, e.Offset.Y)
				},
				Children: []Node{View{Style: Style{Height: Pt(1200)}}},
			},
		}}
	})
	h.commit()
	main := h.find("main")
	other := h.find("other")

	// Start dragging: first scroll delivers immediately; subsequent throttled
	// scrolls wait behind the 500ms throttle.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollDragStart, ID: main.id, Point: Point{Y: 0}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: main.id, Point: Point{Y: 10}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: other.id, Point: Point{Y: 5}})
	h.clock.Advance(20 * time.Millisecond)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: main.id, Point: Point{Y: 45}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: other.id, Point: Point{Y: 25}})
	if !main.scroll.waiting || !other.scroll.waiting {
		t.Fatalf("expected both scroll views to hold pending throttled updates (main=%v other=%v)", main.scroll.waiting, other.scroll.waiting)
	}

	// Drag ends at t=40ms: main's pending scroll (45) must flush BEFORE dragEnd,
	// while other keeps its pending update (25).
	h.clock.Advance(20 * time.Millisecond)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollDragEnd, ID: main.id, Point: Point{Y: 45}})
	if main.scroll.waiting {
		t.Fatal("main still waiting after subscribed dragEnd flush")
	}
	if !other.scroll.waiting || len(otherScrolls) != 1 {
		t.Fatalf("other scroll view flushed early: waiting=%v scrolls=%v", other.scroll.waiting, otherScrolls)
	}

	// Momentum phase: another throttled offset arrives and flushes before
	// MomentumEnd and ScrollEnd.
	h.tree.Dispatch(driver.Event{Kind: driver.EventMomentumStart, ID: main.id, Point: Point{Y: 45}})
	h.clock.Advance(30 * time.Millisecond)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: main.id, Point: Point{Y: 120}})
	h.clock.Advance(30 * time.Millisecond)
	h.tree.Dispatch(driver.Event{Kind: driver.EventMomentumEnd, ID: main.id, Point: Point{Y: 120}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollEnd, ID: main.id, Point: Point{Y: 120}})

	// Advance past the original throttle window: canceled timers on main must
	// not deliver duplicates, while other's pending 25 finally delivers.
	h.clock.Advance(600 * time.Millisecond)
	h.drain()

	want := []string{"dragStart:0", "scroll:10", "scroll:45", "dragEnd:45", "momStart:45", "scroll:120", "momEnd:120", "scrollEnd:120"}
	if !slices.Equal(events, want) {
		t.Fatalf("main event order = %v, want %v", events, want)
	}
	if !slices.Equal(otherScrolls, []Points{5, 25}) {
		t.Fatalf("other scrolls = %v, want [5 25]", otherScrolls)
	}

	// An unsubscribed phase boundary on other must NOT flush its pending
	// throttled offset early.
	h.clock.Advance(500 * time.Millisecond)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: other.id, Point: Point{Y: 60}})
	h.clock.Advance(20 * time.Millisecond)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: other.id, Point: Point{Y: 90}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollDragEnd, ID: other.id, Point: Point{Y: 90}})
	if !other.scroll.waiting || len(otherScrolls) != 3 {
		t.Fatalf("unsubscribed dragEnd flushed early: waiting=%v scrolls=%v", other.scroll.waiting, otherScrolls)
	}
}

// TestListStateScrollOwnershipLifecycle verifies the gesture ownership state
// machine that pauses end-following during drags and settling glides.
func TestListStateScrollOwnershipLifecycle(t *testing.T) {
	now := time.Unix(1000, 0)
	followed := func() *listState {
		l := testList(100, 50, 400)
		l.followEnd = 80
		l.anchorEndStep(1, 0, false, now)
		l.offset = l.ownEnd()
		return l
	}
	growLast := func(l *listState, by Points) {
		cur := l.effective(99)
		l.measured(99, cur+by)
	}

	// Held drag pauses follow-end; DragEnd moves to Settling (still paused);
	// ScrollEnd returns to Idle and resumes within threshold on next growth.
	l := followed()
	l.scrollLifecycle(driver.EventScrollDragStart, now)
	growLast(l, 30)
	if by, _, _, _ := l.anchorEndStep(2, 0, false, now); by != 0 || l.offset != 4600 {
		t.Fatalf("during drag: by=%v offset=%v, want 0, 4600", by, l.offset)
	}
	l.scrollLifecycle(driver.EventScrollDragEnd, now)
	growLast(l, 30)
	if by, _, _, _ := l.anchorEndStep(3, 0, false, now); by != 0 || l.offset != 4600 {
		t.Fatalf("during settling: by=%v offset=%v, want 0, 4600", by, l.offset)
	}
	l.scrollLifecycle(driver.EventScrollEnd, now)
	growLast(l, 30)
	if by, _, _, _ := l.anchorEndStep(4, 0, false, now); by != 90 || l.offset != 4690 {
		t.Fatalf("after rest within threshold: by=%v offset=%v, want 90, 4690", by, l.offset)
	}

	// Growth past threshold during a hold stays unfollowed after release.
	l = followed()
	l.scrollLifecycle(driver.EventScrollDragStart, now)
	growLast(l, 120)
	l.anchorEndStep(2, 0, false, now)
	l.scrollLifecycle(driver.EventScrollDragEnd, now)
	l.scrollLifecycle(driver.EventMomentumStart, now)
	l.scrollLifecycle(driver.EventScrollEnd, now)
	growLast(l, 30)
	if by, _, _, _ := l.anchorEndStep(3, 0, false, now); by != 0 || l.offset != 4600 {
		t.Fatalf("growth past threshold during hold resumed: by=%v offset=%v", by, l.offset)
	}

	// Late ScrollEnd arriving under a new drag must not release Dragging.
	l = followed()
	l.scrollLifecycle(driver.EventScrollDragStart, now)
	l.scrollLifecycle(driver.EventScrollDragEnd, now)
	l.scrollLifecycle(driver.EventMomentumStart, now)
	l.scrollLifecycle(driver.EventScrollDragStart, now)
	l.scrollLifecycle(driver.EventScrollEnd, now)
	if l.ownership != ownershipDragging {
		t.Fatalf("ownership = %v after late ScrollEnd under Dragging, want Dragging", l.ownership)
	}
	growLast(l, 30)
	if by, _, _, _ := l.anchorEndStep(2, 0, false, now); by != 0 {
		t.Fatalf("followed during Dragging after late ScrollEnd: by=%v", by)
	}

	// Settling heals after 500ms of quiet, while motion refreshes the clock,
	// and Dragging never times out.
	l = followed()
	l.scrollLifecycle(driver.EventScrollDragStart, now)
	now = now.Add(10 * time.Second)
	growLast(l, 30)
	if by, _, _, _ := l.anchorEndStep(2, 0, false, now); by != 0 {
		t.Fatalf("held drag timed out: by=%v", by)
	}
	l.scrollLifecycle(driver.EventScrollDragEnd, now)
	now = now.Add(400 * time.Millisecond)
	l.movedTo(l.offset-10, true, now)
	now = now.Add(400 * time.Millisecond)
	growLast(l, 30)
	if by, _, _, _ := l.anchorEndStep(3, 0, false, now); by != 0 {
		t.Fatalf("settling healed 400ms after motion refresh: by=%v", by)
	}
	now = now.Add(200 * time.Millisecond)
	growLast(l, 30)
	if by, _, _, _ := l.anchorEndStep(4, 0, false, now); by != 100 {
		t.Fatalf("settling did not heal after 600ms quiet: by=%v, want 100", by)
	}

	// ScrollToEnd reclaims ownership even mid-drag; ScrollTo/ScrollToIndex
	// clear Settling while leaving Dragging intact.
	l = followed()
	l.scrollLifecycle(driver.EventScrollDragStart, now)
	l.commandScrolled(true)
	if l.ownership != ownershipIdle {
		t.Fatalf("ScrollToEnd did not reclaim ownership: %v", l.ownership)
	}
	l.scrollLifecycle(driver.EventScrollDragStart, now)
	l.commandScrolled(false)
	if l.ownership != ownershipDragging {
		t.Fatalf("ScrollTo cleared Dragging: %v", l.ownership)
	}
	l.scrollLifecycle(driver.EventScrollDragEnd, now)
	l.commandScrolled(false)
	if l.ownership != ownershipIdle {
		t.Fatalf("ScrollTo did not clear Settling: %v", l.ownership)
	}

	// watchesScrollOwnership applies only to non-inverted own-viewport
	// end-following lists.
	plain := testList(10, 50, 400)
	if plain.watchesScrollOwnership() {
		t.Fatal("plain list unexpectedly watches scroll ownership")
	}
	plain.followEnd = 40
	if !plain.watchesScrollOwnership() {
		t.Fatal("followEnd list should watch scroll ownership")
	}
	plain.inverted = true
	if plain.watchesScrollOwnership() {
		t.Fatal("inverted list unexpectedly watches scroll ownership")
	}
	parent := testList(10, 50, 400)
	parent.followEnd = 40
	parent.parent = true
	if parent.watchesScrollOwnership() {
		t.Fatal("parent-viewport list unexpectedly watches scroll ownership")
	}
}

// TestListFollowEndPausesDuringGestureInTree checks end-to-end that a
// MaintainVisibleContentPosition list pauses following while dragged/settling
// and resumes cleanly once ScrollEnd arrives, without firing unsubscribed
// lifecycle callbacks.
func TestListFollowEndPausesDuringGestureInTree(t *testing.T) {
	var lastH *Signal[Points]
	h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
		lastH = NewSignal(cx, Points(50))
		return List{
			TestID:                         "list",
			Style:                          Style{FlexGrow: 1},
			EstimatedSize:                  50,
			MaintainVisibleContentPosition: &VisibleContentPosition{AutoscrollToBottomThreshold: 80},
			Count:                          func() int { return 20 },
			Row: func(cx *Scope, r ListRow) Node {
				return View{StyleFunc: func() Style {
					if r.Index() == 19 {
						return Style{Height: Pt(lastH.Get())}
					}
					return Style{Height: Pt(50)}
				}}
			},
		}
	})
	h.commit()
	list := h.find("list")
	// Scroll to the end (20*50 - 400 = 600).
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: list.id, Point: Point{Y: 600}})
	h.commit()

	// Start a drag and stream content: no follow ScrollBy may be emitted.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollDragStart, ID: list.id, Point: Point{Y: 600}})
	lastH.Set(90)
	b := h.commit()
	for _, it := range b.Items {
		if it.ID == list.id && (it.Kind == driver.ItemScrollBy || it.Kind == driver.ItemScrollTo) {
			t.Fatalf("end-following list scrolled during held drag: %+v", it)
		}
	}

	// Release without ScrollEnd yet (Settling): still paused.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollDragEnd, ID: list.id, Point: Point{Y: 600}})
	lastH.Set(110)
	b = h.commit()
	for _, it := range b.Items {
		if it.ID == list.id && (it.Kind == driver.ItemScrollBy || it.Kind == driver.ItemScrollTo) {
			t.Fatalf("end-following list scrolled during settling: %+v", it)
		}
	}

	// Rest within threshold (60 <= 80): next growth resumes following.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScrollEnd, ID: list.id, Point: Point{Y: 600}})
	lastH.Set(130)
	b = h.commit()
	var followed Points
	for _, it := range b.Items {
		if it.ID == list.id && it.Kind == driver.ItemScrollBy {
			followed += it.Point.Y
		}
	}
	if followed != 80 {
		t.Fatalf("after ScrollEnd followed by %v, want 80", followed)
	}
}

// TestListAnimateFollowEndResizeStepFollowsImmediately checks that an
// AnimateFollowEnd list follows a step caused by resizing its own viewport or
// cross size immediately instead of animating after layout settles.
func TestListAnimateFollowEndResizeStepFollowsImmediately(t *testing.T) {
	// Unit check on listState.resized.
	for _, resized := range []bool{false, true} {
		l := testList(100, 50, 400)
		l.followEnd = 40
		l.animateFollowEnd = true
		l.offset = l.ownEnd()
		l.anchorEndStep(1, 0, true, time.Time{})
		l.measured(99, 250) // +200pt (>= viewport/4 = 100pt)
		l.resized = resized
		by, _, hasTo, anim := l.anchorEndStep(2, 0, true, time.Time{})
		if anim != !resized {
			t.Fatalf("resized=%v: animated=%v, want %v", resized, anim, !resized)
		}
		if resized && (by != 200 || hasTo) {
			t.Fatalf("resized=true: by=%v hasTo=%v, want 200, false", by, hasTo)
		}
		if l.resized {
			t.Fatal("resized flag was not cleared")
		}
	}

	// Tree check: shrinking viewport height of an AnimateFollowEnd list moves
	// the end by > viewport/4 and must follow immediately via ItemScrollBy, not
	// animated ItemScrollTo.
	var height *Signal[Points]
	h := newHost(t, Size{Width: 400, Height: 600}, func(cx *Scope) Node {
		height = NewSignal(cx, Points(600))
		return List{
			TestID:                         "list",
			StyleFunc:                      func() Style { return Style{Width: Pt(400), Height: Pt(height.Get())} },
			EstimatedSize:                  50,
			MaintainVisibleContentPosition: &VisibleContentPosition{AutoscrollToBottomThreshold: 40},
			AnimateFollowEnd:               true,
			Count:                          func() int { return 30 },
			Row: func(cx *Scope, r ListRow) Node {
				return View{Style: Style{Height: Pt(50)}}
			},
		}
	})
	h.commit()
	list := h.find("list")
	// Move to end (30*50 - 600 = 900).
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: list.id, Point: Point{Y: 900}})
	h.commit()

	// Shrink viewport height by 200pt (end moves 900 -> 1100, >= 400/4 = 100pt).
	height.Set(400)
	b := h.commit()
	var scrollBy Points
	for _, it := range b.Items {
		if it.ID != list.id {
			continue
		}
		if it.Kind == driver.ItemScrollTo && it.Animated {
			t.Fatalf("resize step unexpectedly animated: %+v", it)
		}
		if it.Kind == driver.ItemScrollBy {
			scrollBy += it.Point.Y
		}
	}
	if scrollBy != 200 {
		t.Fatalf("resize follow ScrollBy = %v, want 200", scrollBy)
	}
}

// TestListRowOfNoHeightStaysInRenderWindow checks that a row measured at 0
// height stays in the render window so its cell remains bound and grows when
// content later arrives.
func TestListRowOfNoHeightStaysInRenderWindow(t *testing.T) {
	l := testList(4, 32, 400)
	l.measured(0, 0)
	first, last, ok, _ := l.window()
	if !ok || first != 0 || last != 3 {
		t.Fatalf("window with zero-height row 0 = (%d..%d, %v), want (0..3, true)", first, last, ok)
	}
	l.measured(0, 32)
	first, last, ok, _ = l.window()
	if !ok || first != 0 || last != 3 || l.itemsLen() != 128 {
		t.Fatalf("after row 0 grew: window=(%d..%d, %v) len=%v, want (0..3, true) len=128", first, last, ok, l.itemsLen())
	}

	// End-to-end Tree test: row 0 starts at height 0, stays bound, then grows.
	var h0 *Signal[Points]
	h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
		h0 = NewSignal(cx, Points(0))
		return List{
			TestID:        "list",
			Style:         Style{FlexGrow: 1},
			EstimatedSize: 32,
			Count:         func() int { return 4 },
			Row: func(cx *Scope, r ListRow) Node {
				return View{
					TestID: fmt.Sprintf("row-%d", r.Index()),
					StyleFunc: func() Style {
						if r.Index() == 0 {
							return Style{Height: Pt(h0.Get())}
						}
						return Style{Height: Pt(32)}
					},
				}
			},
		}
	})
	h.commit()
	list := h.find("list")
	if _, bound := list.list.byIndex[0]; !bound {
		t.Fatal("zero-height row 0 fell out of the render window")
	}
	h0.Set(32)
	h.commit()
	if got := h.find("row-1").nativeParent().frame.Origin.Y; got != 32 {
		t.Fatalf("row 1 Y after row 0 grew = %v, want 32", got)
	}
}

// TestShortListMovesOnceAsItsLeadingInsetChanges checks that a list resting at its start is sent there, not by a distance on top of the platform's own move, also when the platform reports where it was before the change.
func TestShortListMovesOnceAsItsLeadingInsetChanges(t *testing.T) {
	for _, inverted := range []bool{false, true} {
		l := testList(3, 50, 800)
		l.inverted = inverted
		if !inverted {
			l.followEnd = 1
		}
		l.inset = [2]Points{92, 0}
		l.anchorEndStep(1, 0, false, time.Time{})
		if !inverted {
			// The platform shows a list that starts at its start there by itself.
			l.movedTo(-92, true, time.Time{})
		}
		if l.offset != -92 {
			t.Fatalf("inverted %v: starts at %v, want -92", inverted, l.offset)
		}
		for i, lead := range []Points{144, 100} {
			l.inset[0] = lead
			by, to, hasTo, anim := l.anchorEndStep(2+i, 0, true, time.Time{})
			if by != 0 || !hasTo || anim || to != -lead || l.offset != -lead {
				t.Fatalf("inverted %v, inset %v: by %v, to %v (%v, animated %v), offset %v", inverted, lead, by, to, hasTo, anim, l.offset)
			}
		}
	}
	l := testList(3, 50, 800)
	l.followEnd = 1
	l.inset = [2]Points{144, 0}
	l.anchorEndStep(1, 0, false, time.Time{})
	l.movedTo(-144, true, time.Time{})
	l.movedTo(-92, true, time.Time{})
	l.inset[0] = 150
	if by, to, hasTo, _ := l.anchorEndStep(2, 0, false, time.Time{}); by != 0 || !hasTo || to != -150 {
		t.Fatalf("after a late report: by %v, to %v (%v)", by, to, hasTo)
	}
}

// TestShortEndAlignedListRestsBetweenInsets checks that an end-aligned list whose content fits between its insets, such as a transparent header's, ends above the trailing one and does not scroll, and that longer content scrolls from inset to inset.
func TestShortEndAlignedListRestsBetweenInsets(t *testing.T) {
	short := testList(3, 50, 800)
	short.endAligned = true
	short.inset = [2]Points{170, 30}
	lo, hi := short.offsetLimits()
	if lo != -170 || hi != -170 {
		t.Fatalf("short limits = (%v, %v), want (-170, -170)", lo, hi)
	}
	short.jump(short.endOffset())
	if got := short.toContent(short.itemAt(2), 50) + 50 - short.offset; got != 770 {
		t.Fatalf("last item ends at %v, want 770", got)
	}

	// Longer than the room between the insets but shorter than the viewport, it scrolls by what does not fit.
	mid := testList(14, 50, 800)
	mid.endAligned = true
	mid.inset = [2]Points{170, 30}
	if lo, hi := mid.offsetLimits(); lo != -170 || hi != -70 {
		t.Fatalf("limits = (%v, %v), want (-170, -70)", lo, hi)
	}
	mid.jump(mid.endOffset())
	if got := mid.toContent(mid.itemAt(13), 50) + 50 - mid.offset; got != 770 {
		t.Fatalf("last item ends at %v, want 770", got)
	}
}

// TestInvertedListRestsAboveTrailingInset checks that an inverted list with
// ContentInset rests item 0 above the trailing inset, keeps short content
// between the insets, keeps naturalOffset unshifted for viewability and
// anchoring, and lands ScrollToEnd at -inset.Leading.
func TestInvertedListRestsAboveTrailingInset(t *testing.T) {
	l := testList(40, 50, 800)
	l.inverted = true
	l.inset = [2]Points{120, 100}
	l.anchorEnd()

	// Item 0 ends at 700 (above the 100pt bottom inset), and offset rests at ownEnd.
	item0End := l.toContent(l.itemAt(0), 50) + 50 - l.offset
	if item0End != 700 {
		t.Fatalf("item 0 end = %v, want 700", item0End)
	}
	_, hi := l.offsetLimits()
	if l.offset != hi || hi != 1300 {
		t.Fatalf("offset=%v hi=%v, want 1300", l.offset, hi)
	}
	// naturalOffset is -inset.Trailing (-100), so viewableItems are items 0..13.
	if got := l.naturalOffset(); got != -100 {
		t.Fatalf("naturalOffset = %v, want -100", got)
	}
	if first, last, ok := l.viewableItems(); !ok || first != 0 || last != 13 {
		t.Fatalf("viewableItems = (%d..%d, %v), want (0..13, true)", first, last, ok)
	}
	// loadsAtStart treats rest as "at start", and scrolling up leaves it.
	l.loadsAtStart = true
	if l.keepsVisibleRows() {
		t.Fatal("at rest, inverted list with loadsAtStart should not keepVisibleRows")
	}
	l.offset -= 2 * pinSlack
	if !l.keepsVisibleRows() {
		t.Fatal("scrolled away from rest, inverted list with loadsAtStart should keepVisibleRows")
	}
	l.offset += 2 * pinSlack
	// ScrollToEnd lands at -inset.Leading (-120).
	if got := l.endOffset(); got != -120 {
		t.Fatalf("endOffset = %v, want -120", got)
	}
	// Growing and shrinking the trailing inset moves item 0 with it.
	l.inset = [2]Points{120, 140}
	if got := l.anchorEnd(); got != 40 {
		t.Fatalf("composer grow anchorEnd = %v, want 40", got)
	}
	if got := l.toContent(l.itemAt(0), 50) + 50 - l.offset; got != 660 {
		t.Fatalf("item 0 end after composer grow = %v, want 660", got)
	}
	l.inset = [2]Points{120, 100}
	if got := l.anchorEnd(); got != -40 {
		t.Fatalf("composer shrink anchorEnd = %v, want -40", got)
	}

	// Short inverted list rests between the insets at -inset.Leading.
	short := testList(3, 50, 800)
	short.inverted = true
	short.inset = [2]Points{120, 100}
	short.anchorEnd()
	lo, hi := short.offsetLimits()
	if lo != -120 || hi != -120 || short.offset != -120 {
		t.Fatalf("short limits=(%v,%v) offset=%v, want -120", lo, hi, short.offset)
	}
	if got := short.toContent(short.itemAt(0), 50) + 50 - short.offset; got != 700 {
		t.Fatalf("short item 0 end = %v, want 700", got)
	}
	if got := short.toContent(short.itemAt(2), 50) - short.offset; got != 550 {
		t.Fatalf("short item 2 top = %v, want 550", got)
	}
	short.inset = [2]Points{120, 140}
	if got := short.anchorEnd(); got != 0 || short.offset != -120 {
		t.Fatalf("short composer grow: anchor=%v offset=%v, want 0, -120", got, short.offset)
	}
	if got := short.toContent(short.itemAt(0), 50) + 50 - short.offset; got != 660 {
		t.Fatalf("short item 0 end after grow = %v, want 660", got)
	}

	// Scrolled up by less than the trailing inset: item 0 growing or splicing
	// before item 0 must keep row 1 in place instead of clamping at 0.
	onScreen := func(s *listState, i int) Points { return s.toContent(s.itemAt(i), 50) - s.offset }
	m := testList(100, 50, 400)
	m.inverted = true
	m.loadsAtStart = true
	m.inset = [2]Points{0, 100}
	m.anchorEnd()
	m.measured(0, 50)
	m.anchorEnd()
	m.movedTo(4650, true, time.Time{})
	if got := m.naturalOffset(); got != -50 {
		t.Fatalf("scrolled within inset naturalOffset = %v, want -50", got)
	}
	before := onScreen(m, 1)
	scroll := m.measured(0, 60)
	m.offset += scroll
	m.anchorEnd()
	if got := onScreen(m, 1); got != before {
		t.Fatalf("row 1 moved after item 0 grew: got %v, want %v", got, before)
	}
	before = onScreen(m, 1)
	m.splice(0, 0, 1, nil)
	m.takeSpliceAnchor()
	m.anchorEnd()
	if got := onScreen(m, 2); got != before {
		t.Fatalf("row 2 moved after prepend: got %v, want %v", got, before)
	}
}

// TestDesktopHomeAndEndMountEdgesBeforeJumpOnLongScroll checks that desktop
// vertical Home and End mount destination culled rows and parent-viewport list
// rows before moving the native offset, landing on the measured edge in one
// batch, and that relative keys / ScrollTo release the edge pin.
func TestDesktopHomeAndEndMountEdgesBeforeJumpOnLongScroll(t *testing.T) {
	// 1. Long culled plain Scroll: 100 rows x 50pt = 5000pt in a 300pt viewport.
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		rows := make([]Node, 100)
		for i := range rows {
			rows[i] = View{
				TestID: fmt.Sprintf("doc-%d", i),
				Style:  Style{Height: Pt(50), FlexShrink: NoShrink},
			}
		}
		return Scroll{TestID: "doc", Style: Style{Height: Pt(300)}, Children: rows}
	})
	h.tree.SetEnvironment(Environment{OS: OSMacOS, Idiom: IdiomDesktop})
	h.commit()
	h.paced()
	doc := h.find("doc")
	lastRow := h.find("doc-99")
	if lastRow.created {
		t.Fatal("doc-99 should start culled")
	}

	// Desktop End key (> 3 viewports away): mounts doc-99 and sends one
	// non-animated ItemScrollTo at 4700 in the same MountBatch.
	h.tree.Dispatch(driver.Event{Kind: driver.EventKeyScroll, ID: doc.id, Index: driver.KeyMoveEnd})
	b := h.commit()
	if !lastRow.created {
		t.Fatal("doc-99 was not mounted before End jump")
	}
	var scrollTos []driver.MountItem
	createdLastIdx, scrollToIdx := -1, -1
	for i, it := range b.Items {
		if it.Kind == driver.ItemCreate && it.ID == lastRow.id {
			createdLastIdx = i
		}
		if it.Kind == driver.ItemScrollTo && it.ID == doc.id {
			scrollTos = append(scrollTos, it)
			scrollToIdx = i
		}
	}
	if len(scrollTos) != 1 || scrollTos[0].Animated || scrollTos[0].Point.Y != 4700 {
		t.Fatalf("End ItemScrollTo = %+v, want single non-animated Y=4700", scrollTos)
	}
	if createdLastIdx < 0 || createdLastIdx > scrollToIdx {
		t.Fatalf("doc-99 create idx=%d after scrollTo idx=%d", createdLastIdx, scrollToIdx)
	}

	// Platform reports landing at 4700; Home key mounts doc-0 and jumps to 0.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: doc.id, Point: Point{Y: 4700}, Count: doc.scroll.Issued()})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventKeyScroll, ID: doc.id, Index: driver.KeyMoveStart})
	b = h.commit()
	if !h.find("doc-0").created {
		t.Fatal("doc-0 was not mounted before Home jump")
	}
	scrollTos = nil
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollTo && it.ID == doc.id {
			scrollTos = append(scrollTos, it)
		}
	}
	if len(scrollTos) != 1 || scrollTos[0].Animated || scrollTos[0].Point.Y != 0 {
		t.Fatalf("Home ItemScrollTo = %+v, want single non-animated Y=0", scrollTos)
	}

	// 2. Scroll wrapping a ListViewportParent list whose estimated 50pt rows
	// actually measure 80pt: one End press follows the measured bottom!
	h2 := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		return Scroll{
			TestID: "outer",
			Style:  Style{Height: Pt(300)},
			Children: []Node{
				List{
					TestID:        "inner",
					Viewport:      ListViewportParent,
					EstimatedSize: 50,
					Count:         func() int { return 100 },
					Row: func(cx *Scope, r ListRow) Node {
						return View{Style: Style{Height: Pt(80)}}
					},
				},
			},
		}
	})
	h2.tree.SetEnvironment(Environment{OS: OSLinux, Idiom: IdiomDesktop})
	h2.commit()
	outer := h2.find("outer")
	h2.tree.Dispatch(driver.Event{Kind: driver.EventKeyScroll, ID: outer.id, Index: driver.KeyMoveEnd})
	b2 := h2.commit()
	var endY Points
	var gotEnd bool
	for _, it := range b2.Items {
		if it.Kind == driver.ItemScrollTo && it.ID == outer.id {
			endY, gotEnd = it.Point.Y, true
		}
	}
	// Rows near the end measured 80pt (vs 50pt estimate), so the edge must have
	// grown past the initial estimated bottom (4700).
	if !gotEnd || endY <= 4700 {
		t.Fatalf("parent-viewport End ItemScrollTo = (%v, %v), want measured bottom > 4700", endY, gotEnd)
	}

	// 3. Nearby End (<= 3 viewports) animates when motion is enabled, and
	// jumps when ReduceMotion is on.
	h3 := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		return Scroll{TestID: "near", Style: Style{Height: Pt(300)}, Children: []Node{
			View{Style: Style{Height: Pt(800)}},
		}}
	})
	h3.tree.SetEnvironment(Environment{OS: OSWindows, Idiom: IdiomDesktop})
	h3.commit()
	near := h3.find("near")
	h3.tree.Dispatch(driver.Event{Kind: driver.EventKeyScroll, ID: near.id, Index: driver.KeyMoveEnd})
	b3 := h3.commit()
	var nearCmd *driver.MountItem
	for i := range b3.Items {
		if b3.Items[i].Kind == driver.ItemScrollTo && b3.Items[i].ID == near.id {
			nearCmd = &b3.Items[i]
		}
	}
	if nearCmd == nil || !nearCmd.Animated || nearCmd.Point.Y != 500 {
		t.Fatalf("near End = %+v, want animated Y=500", nearCmd)
	}
}

// TestZoomedRevealScrollToEndAndParentBounds verifies that Reveal, ScrollToEnd,
// and scrollBounds all account for scroll zoom and ContentInset and preserve
// the cross-axis offset.
func TestZoomedRevealScrollToEndAndParentBounds(t *testing.T) {
	var scrollRef, targetRef Ref
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		return Scroll{
			Ref:          &scrollRef,
			TestID:       "zoom",
			MaxZoomScale: 4,
			Behavior:     ScrollBehavior{ContentInset: Edges{Bottom: 50}},
			Style:        Style{Width: Pt(300), Height: Pt(300)},
			Children: []Node{
				View{Style: Style{Width: Pt(320), Height: Pt(1000)}, Children: []Node{
					View{Style: Style{Height: Pt(950)}},
					View{Ref: &targetRef, TestID: "bottom", Style: Style{Margin: Edges{Left: 40}, Width: Pt(80), Height: Pt(50)}},
				}},
			},
		}
	})
	h.commit()
	z := h.find("zoom")
	// Report zoomed to 2x and panned X=40.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: z.id, Point: Point{X: 40, Y: 0}, Value: 2})
	h.commit()

	// scrollBounds uses zoomed content before adding trailing inset: 1000*2 + 50 - 300 = 1750.
	if lo, hi, ok := h.tree.scrollBounds(z); !ok || lo != 0 || hi != 1750 {
		t.Fatalf("scrollBounds = (%v, %v, %v), want (0, 1750, true)", lo, hi, ok)
	}

	// Reveal reaches zoomed end (target at y=950..1000 -> zoomed 1900..2000;
	// ScrollAlignEnd -> 2000 - 300 = 1700, clamped within 1750).
	targetRef.Reveal(RevealOptions{Vertical: ScrollAlignEnd})
	b := h.commit()
	var revTo Point
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollTo && it.ID == z.id {
			revTo = it.Point
		}
	}
	if revTo.Y != 1700 {
		t.Fatalf("zoomed Reveal Y = %v, want 1700", revTo.Y)
	}

	// ScrollToEnd reaches zoomed content + trailing inset (1750) and keeps X=40.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: z.id, Point: Point{X: 40, Y: 0}, Value: 2, Count: z.scroll.Issued()})
	scrollRef.ScrollToEnd(false)
	b = h.commit()
	var endTo Point
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollTo && it.ID == z.id {
			endTo = it.Point
		}
	}
	if endTo != (Point{X: 40, Y: 1750}) {
		t.Fatalf("zoomed ScrollToEnd = %+v, want {40 1750}", endTo)
	}

	// Reveal following ScrollToEnd in the same commit projects to (40, 1750)
	// where target (1900..2000) is already visible in [1750, 2050], so no
	// redundant second ItemScrollTo is emitted.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: z.id, Point: Point{X: 40, Y: 0}, Value: 2, Count: z.scroll.Issued()})
	scrollRef.ScrollToEnd(true)
	targetRef.Reveal(RevealOptions{Vertical: ScrollAlignNearest})
	b = h.commit()
	var tos []Point
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollTo && it.ID == z.id {
			tos = append(tos, it.Point)
		}
	}
	if len(tos) != 1 || tos[0] != (Point{X: 40, Y: 1750}) {
		t.Fatalf("ScrollToEnd + Reveal emitted %+v, want single {40 1750}", tos)
	}

	// Horizontal ScrollToEnd on short zoomed content with leading inset clamps
	// at -inset.Left while keeping cross-axis Y.
	var hRef Ref
	hh := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		return Scroll{
			Ref:           &hRef,
			TestID:        "hz",
			Horizontal:    true,
			MaxZoomScale:  4,
			CenterContent: true,
			Behavior:      ScrollBehavior{ContentInset: Edges{Left: 50}},
			Style:         Style{Width: Pt(300), Height: Pt(300)},
			Children:      []Node{View{Style: Style{Width: Pt(100), Height: Pt(300)}}},
		}
	})
	hh.commit()
	hz := hh.find("hz")
	hh.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: hz.id, Point: Point{X: 0, Y: 25}, Value: 2})
	hRef.ScrollToEnd(false)
	b = hh.commit()
	var hEnd Point
	for _, it := range b.Items {
		if it.Kind == driver.ItemScrollTo && it.ID == hz.id {
			hEnd = it.Point
		}
	}
	if hEnd != (Point{X: -50, Y: 25}) {
		t.Fatalf("horizontal short zoomed ScrollToEnd = %+v, want {-50 25}", hEnd)
	}
}

// TestOverflowHitAreasStayAccurateAcrossPacingReclaimAndHitSlop verifies that
// buttons outside unclipped parents stay clickable after scrolling, pacing,
// culling/reclaim, and HitSlop updates.
func TestOverflowHitAreasStayAccurateAcrossPacingReclaimAndHitSlop(t *testing.T) {
	// 1. Dynamic HitSlopFunc change updates parent's ItemOverflow immediately.
	var slop *Signal[Edges]
	var btnRef Ref
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		slop = NewSignal(cx, Edges{})
		return View{Style: Style{Padding: All(40)}, Children: []Node{
			View{TestID: "box", Style: Style{Width: Pt(40), Height: Pt(40)}, Children: []Node{
				View{
					Ref:         &btnRef,
					TestID:      "btn",
					HitSlopFunc: slop.Get,
					Style:       Style{Width: Pt(40), Height: Pt(40)},
					OnPress:     func(PressEvent) {},
				},
			}},
		}}
	})
	h.commit()
	box := h.find("box")
	if box.sent.overflow != (Bounds{}) {
		t.Fatalf("initial box overflow = %+v, want zero", box.sent.overflow)
	}
	slop.Set(All(16))
	b := h.commit()
	var gotOverflow *Bounds
	for _, it := range b.Items {
		if it.Kind == driver.ItemOverflow && it.ID == box.id {
			f := it.Frame
			gotOverflow = &f
		}
	}
	if gotOverflow == nil || gotOverflow.Origin.X != -16 || gotOverflow.Size.Width != 72 {
		t.Fatalf("box ItemOverflow after HitSlop change = %+v, want {-16,-16 72x72}", gotOverflow)
	}

	// 2. Culled row with a button positioned outside its parent & grandparent
	// updates ancestors' ItemOverflow when scrolled into view and recreated.
	var actionRef Ref
	h2 := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		rows := make([]Node, 40)
		for i := range rows {
			if i == 30 {
				rows[i] = View{
					TestID: "row30",
					Style:  Style{Height: Pt(50), FlexShrink: NoShrink, Padding: Edges{Left: 60}},
					Children: []Node{
						View{
							TestID: "bubble",
							Style:  Style{Width: Pt(100), Height: Pt(30)},
							Children: []Node{
								View{
									Ref:     &actionRef,
									TestID:  "action",
									Style:   Style{Position: Absolute, Left: Pt(-40), Top: Pt(0), Width: Pt(30), Height: Pt(30)},
									OnPress: func(PressEvent) {},
								},
							},
						},
					},
				}
			} else {
				rows[i] = View{Style: Style{Height: Pt(50), FlexShrink: NoShrink}}
			}
		}
		return Scroll{TestID: "scroll", Style: Style{Height: Pt(300)}, Children: rows}
	})
	h2.commit()
	h2.paced()
	sc := h2.find("scroll")
	row30 := h2.find("row30")
	if row30.created {
		t.Fatal("row30 should start culled")
	}
	// Scroll to bring row 30 (Y=1500) into view.
	h2.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 1400}})
	h2.commit()
	h2.paced()
	bubble := h2.find("bubble")
	action := h2.find("action")
	if !action.created || !bubble.created {
		t.Fatalf("expected row30 subtree mounted after scroll (bubble=%v action=%v)", bubble.created, action.created)
	}
	if bubble.sent.overflow.Origin.X >= 0 {
		t.Fatalf("bubble sent.overflow = %+v, want negative X covering action button", bubble.sent.overflow)
	}
	// HitTest at the overflowing button's surface position (x=25, y=1500-1400+10=110)
	// must reach the action button.
	if _, ok := actionRef.HitTest(Point{X: 25, Y: 110}); !ok {
		t.Fatal("overflowing action button was not hit after scrolling into view")
	}

	// Scroll far away so row 30 is reclaimed, then back again: still clickable!
	h2.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 0}})
	h2.commit()
	h2.paced()
	if row30.created {
		t.Fatal("row30 was not reclaimed after scrolling back to top")
	}
	h2.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: sc.id, Point: Point{Y: 1400}})
	h2.commit()
	h2.paced()
	if !action.created || bubble.sent.overflow.Origin.X >= 0 {
		t.Fatalf("after recreate: action.created=%v bubble.overflow=%+v", action.created, bubble.sent.overflow)
	}
	if _, ok := actionRef.HitTest(Point{X: 25, Y: 110}); !ok {
		t.Fatal("overflowing action button was not hit after reclaim and recreate")
	}
}
