package core

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestDynamicRunAgainKeepsItsViews(t *testing.T) {
	var a, b *Signal[int]
	runs := 0
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		a, b = NewSignal(cx, 0), NewSignal(cx, 0)
		return View{Children: []Node{
			View{TestID: "press", Style: Style{Width: Pt(10), Height: Pt(10)}, OnPress: func(PressEvent) { a.Set(a.GetUntracked() + 1); b.Set(1) }},
			Dynamic(func(cx *Scope) Node {
				runs++
				n, _ := a.Get(), b.Get()
				label := Text{TestID: "label", Content: "run"}
				if n%2 == 1 {
					label.Content = "odd"
				}
				return View{Children: []Node{
					label,
					Scroll{TestID: "scroll", ContentOffset: Point{Y: 10}, Style: Style{Height: Pt(50)}, Children: []Node{
						View{Style: Style{Height: Pt(500)}},
					}},
				}}
			}),
		}}
	})
	defer h.root.Dispose()
	h.commit()
	scroll, label := h.find("scroll"), h.find("label")
	scrollID, labelID := scroll.id, label.id
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scrollID, Point: Point{Y: 120}, Count: 1}) // after the ContentOffset sent
	h.commit()

	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: h.find("press").id})
	batch := h.commit()
	if runs != 2 {
		t.Fatalf("the press ran the region %d times, want once more", runs-1)
	}
	now := h.find("scroll")
	if now == scroll || now.id != scrollID || h.find("label").id != labelID {
		t.Fatalf("ids: scroll %d -> %d, label %d -> %d", scrollID, now.id, labelID, h.find("label").id)
	}
	if now.scroll.Offset.Y != 120 {
		t.Fatalf("scroll offset %v, want 120", now.scroll.Offset)
	}
	k := kinds(batch)
	if k[driver.ItemCreate] != 0 || k[driver.ItemDelete] != 0 || k[driver.ItemRemove] != 0 || k[driver.ItemInsert] != 0 || k[driver.ItemScrollTo] != 0 {
		t.Fatalf("a run that changed a text made or moved views: %v", k)
	}
	if k[driver.ItemText] == 0 {
		t.Fatalf("the changed text was not sent: %v", k)
	}
	// The old nodes went: their bindings no longer run.
	if len(h.errs) != 0 {
		t.Fatalf("errors %v", h.errs)
	}
}

func TestDynamicHandsViewsOnByKindAndTestID(t *testing.T) {
	var step *Signal[int]
	h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
		step = NewSignal(cx, 0)
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			switch step.Get() {
			case 0:
				return Group{Text{TestID: "a", Content: "a"}, Scroll{TestID: "s"}, View{TestID: "v"}}
			case 1:
				// Reordered: each keeps its view by TestID.
				return Group{View{TestID: "v"}, Scroll{TestID: "s"}, Text{TestID: "a", Content: "a"}}
			default:
				// A new kind in a TestID's place gets a view of its own.
				return Group{Text{TestID: "v", Content: "v"}, Input{TestID: "s"}}
			}
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	ids := map[string]NodeID{"a": h.find("a").id, "s": h.find("s").id, "v": h.find("v").id}
	step.Set(1)
	b := h.commit()
	for id, was := range ids {
		if got := h.find(id).id; got != was {
			t.Fatalf("%s: id %d -> %d", id, was, got)
		}
	}
	if k := kinds(b); k[driver.ItemCreate] != 0 || k[driver.ItemDelete] != 0 {
		t.Fatalf("reordering made views: %v", k)
	}
	step.Set(2)
	b = h.commit()
	if h.find("v").id == ids["v"] || h.find("s").id == ids["s"] {
		t.Fatal("a view of another kind took a view")
	}
	if k := kinds(b); k[driver.ItemDelete] != 3 || k[driver.ItemCreate] != 2 {
		t.Fatalf("batch %v", k)
	}
}

func TestDynamicKeptViewReportsItsLayout(t *testing.T) {
	var run *Signal[int]
	var heard []Bounds
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		run = NewSignal(cx, 0)
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			run.Get()
			return View{TestID: "v", Style: Style{Width: Pt(40), Height: Pt(20)}, OnLayout: func(b Bounds) { heard = append(heard, b) }}
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	id := h.find("v").id
	run.Set(1)
	h.commit()
	if h.find("v").id != id || len(heard) != 2 || heard[1].Size != (Size{Width: 40, Height: 20}) {
		t.Fatalf("the kept view's OnLayout heard %v", heard)
	}
}

func TestDynamicHandsAnInputOn(t *testing.T) {
	var run *Signal[int]
	var heard []string
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		run = NewSignal(cx, 0)
		return View{OnFocusIn: func() { heard = append(heard, "in") }, OnFocusOut: func() { heard = append(heard, "out") },
			Children: []Node{Dynamic(func(cx *Scope) Node {
				label := "run " + string(rune('0'+run.Get()))
				return View{TestID: "box", Style: Style{FocusWithin: &Style{Opacity: Alpha(0.5)}},
					OnFocusIn: func() { heard = append(heard, "box in") }, OnFocusOut: func() { heard = append(heard, "box out") },
					Children: []Node{
						Text{Content: label},
						Input{TestID: "field", DefaultValue: "start", Placeholder: label,
							OnFocus: func() { heard = append(heard, "focus") }, OnBlur: func() { heard = append(heard, "blur") }},
					}}
			})}}
	})
	defer h.root.Dispose()
	h.commit()
	field := h.find("field")
	id := field.id
	h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: id, Text: "typed", Count: 1})
	h.tree.Dispatch(driver.Event{Kind: driver.EventSelectionChange, ID: id, Index: 1, Count: 3})
	h.commit()
	h.drain()
	heard = heard[:0]

	run.Set(1)
	b := h.commit()
	h.drain()
	now := h.find("field")
	if now == field || now.id != id {
		t.Fatalf("the field's view went: id %d -> %d", id, now.id)
	}
	if now.input.value != "typed" {
		t.Fatalf("the field shows %q, want what was typed", now.input.value)
	}
	if h.tree.focus != now || now.states&stateFocused == 0 || h.find("box").states&stateFocusWithin == 0 {
		t.Fatal("the focus did not stay on the field")
	}
	if len(heard) != 0 {
		t.Fatalf("a run that kept the focused field ran %v", heard)
	}
	k := kinds(b)
	// A value, a selection or a focus sent would reset what the user selected.
	if k[driver.ItemCreate] != 0 || k[driver.ItemDelete] != 0 || k[driver.ItemInputValue] != 0 || k[driver.ItemSelection] != 0 || k[driver.ItemFocus] != 0 {
		t.Fatalf("batch %v", k)
	}
	if k[driver.ItemInput] != 1 {
		t.Fatalf("the changed placeholder was not sent: %v", k)
	}
	// The platform's blur reaches the field that took the view.
	h.tree.Dispatch(driver.Event{Kind: driver.EventBlur, ID: id})
	h.commit()
	h.drain()
	if h.tree.focus != nil || len(heard) != 3 || heard[0] != "blur" {
		t.Fatalf("after the blur: focus %v, heard %v", h.tree.focus, heard)
	}
	if len(h.errs) != 0 {
		t.Fatalf("errors %v", h.errs)
	}
}

func TestDynamicInputHandOnKeepsControlledValuesAndForms(t *testing.T) {
	var step *Signal[int]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		step = NewSignal(cx, 0)
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			switch s := step.Get(); s {
			case 0, 1:
				v := []string{"one", "two"}[s]
				return Input{TestID: "field", Value: func() string { return v }}
			default:
				// A multiline field is another view.
				return Input{TestID: "field", Multiline: true}
			}
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	id := h.find("field").id
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: id, Text: "typed", Count: 1})
	h.commit()
	step.Set(1)
	b := h.commit()
	if f := h.find("field"); f.id != id || f.input.value != "two" {
		t.Fatalf("controlled field: id %d -> %d, value %q", id, f.id, f.input.value)
	}
	if k := kinds(b); k[driver.ItemInputValue] != 1 || k[driver.ItemCreate] != 0 {
		t.Fatalf("batch %v", k)
	}
	step.Set(2)
	b = h.commit()
	if h.find("field").id == id {
		t.Fatal("a multiline field took a single-line field's view")
	}
	if k := kinds(b); k[driver.ItemCreate] != 1 || k[driver.ItemDelete] != 1 {
		t.Fatalf("batch %v", k)
	}
}

func TestDynamicKeepsTheHover(t *testing.T) {
	var run *Signal[int]
	var heard []string
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		run = NewSignal(cx, 0)
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			run.Get()
			return View{TestID: "button", Style: Style{Group: "button", Opacity: Alpha(0.5), Hover: &Style{Opacity: Alpha(1)}},
				OnMouseEnter: func(MouseEvent) { heard = append(heard, "enter") },
				OnMouseLeave: func(MouseEvent) { heard = append(heard, "leave") },
				Children: []Node{
					View{TestID: "layer", Style: Style{Opacity: Alpha(0.5), GroupStyle: &GroupStyle{Name: "button", Hover: &Style{Opacity: Alpha(1)}}}},
				}}
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	check := func(when string, want float32) {
		t.Helper()
		for _, id := range []string{"button", "layer"} {
			if got := h.find(id).sent.viewStyle.Opacity; got != want {
				t.Fatalf("%s: %s has opacity %v, want %v", when, id, got, want)
			}
		}
	}
	button := h.find("button")
	id := button.id
	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: id})
	h.commit()
	check("hovered", 1)

	run.Set(1)
	h.commit()
	if now := h.find("button"); now == button || now.id != id {
		t.Fatalf("the button's view went: id %d -> %d", id, now.id)
	}
	check("after the run", 1)

	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseLeave, ID: id})
	h.commit()
	check("after the leave", 0.5)
	if !slices.Equal(heard, []string{"enter", "leave"}) {
		t.Fatalf("heard %v, want one enter and one leave", heard)
	}

	run.Set(2)
	h.commit()
	check("a run away from the pointer", 0.5)
}

func TestDynamicHandsAViewMenuOn(t *testing.T) {
	menu := func(label string) IOSViewProps {
		return IOSViewProps{Menu: func() []MenuItem { return []MenuItem{{Label: label, OnSelect: func() {}}} }}
	}
	var run *Signal[int]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		run = NewSignal(cx, 0)
		return Dynamic(func(cx *Scope) Node {
			v := View{TestID: "menu"}
			switch run.Get() {
			case 1:
				v.IOS = menu("first")
			case 2:
				v.IOS = menu("second")
			case 4:
				v.IOS = menu("again")
			}
			return v
		})
	})
	defer h.root.Dispose()
	h.tree.SetEnvironment(Environment{OS: OSIOS})
	h.commit()
	id := h.find("menu").id
	for i, want := range []string{"first", "second", "", "again", "", "none sent"} {
		run.Set(i + 1)
		batch := h.commit()
		if h.find("menu").id != id {
			t.Fatalf("run %d made the view again", i+1)
		}
		got := "none sent"
		for j := range batch.Items {
			if it := &batch.Items[j]; it.Kind == driver.ItemViewMenu && it.ID == id {
				got = ""
				if m := it.Menu(); len(m) > 0 {
					got = m[0].Label
				}
			}
		}
		if got != want {
			t.Errorf("run %d sent menu %q, want %q", i+1, got, want)
		}
	}
}

func TestDynamicDoesNotStealHolderViews(t *testing.T) {
	var step *Signal[int]
	var h1, h2 *Holder
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		step = NewSignal(cx, 0)
		h1 = NewHolder(cx, func(*Scope) Node {
			return View{TestID: "section", Children: []Node{
				View{TestID: "item", Checked: func() bool { return true }},
			}}
		})
		h2 = NewHolder(cx, func(*Scope) Node {
			return View{TestID: "section", Children: []Node{
				View{TestID: "item", Checked: func() bool { return false }},
			}}
		})
		return View{Children: []Node{Dynamic(func(*Scope) Node {
			holder := h1
			if step.Get()%2 == 1 {
				holder = h2
			}
			return View{TestID: "wrap", Children: []Node{holder.Place()}}
		})}}
	})
	defer h.root.Dispose()
	h.commit()

	var findIn func(n *node, testID string) *node
	findIn = func(n *node, testID string) *node {
		if n.props.TestID == testID {
			return n
		}
		for _, c := range n.children {
			if hit := findIn(c, testID); hit != nil {
				return hit
			}
		}
		return nil
	}
	mustFindIn := func(testID string) *node {
		t.Helper()
		hit := findIn(h.tree.view, testID)
		if hit == nil {
			t.Fatalf("no mounted node %q", testID)
		}
		return hit
	}

	firstSection := mustFindIn("section")
	firstItem := mustFindIn("item")
	firstSectionID, firstItemID := firstSection.id, firstItem.id

	step.Set(1)
	h.commit()
	secondSection := mustFindIn("section")
	secondItem := mustFindIn("item")
	if secondSection == firstSection || secondSection.id == firstSectionID || secondItem == firstItem || secondItem.id == firstItemID {
		t.Fatalf("second holder stole first holder's view IDs: section %d/%d, item %d/%d",
			firstSectionID, secondSection.id, firstItemID, secondItem.id)
	}
	if firstSection.sent.parent != nil || !firstSection.sent.removed {
		t.Fatalf("unplaced first holder section was not removed from kept wrapper: parent=%v removed=%v",
			firstSection.sent.parent, firstSection.sent.removed)
	}
	if firstItem.sent.parent != firstSection {
		t.Fatalf("first holder child parent = %v, want %v", firstItem.sent.parent, firstSection)
	}

	step.Set(2)
	h.commit()
	backSection := mustFindIn("section")
	backItem := mustFindIn("item")
	if backSection != firstSection || backSection.id != firstSectionID {
		t.Fatalf("first holder section changed: got %p (id %d), want %p (id %d)", backSection, backSection.id, firstSection, firstSectionID)
	}
	if backItem != firstItem || backItem.id != firstItemID || !backItem.sent.props.Checked {
		t.Fatalf("first holder item changed or lost checked state: id %d->%d checked=%v", firstItemID, backItem.id, backItem.sent.props.Checked)
	}
	if h.tree.nodes[firstItemID] != firstItem || h.tree.nodes[secondItem.id] != secondItem {
		t.Fatalf("tree node table aliased held views: first=%p want %p, second=%p want %p",
			h.tree.nodes[firstItemID], firstItem, h.tree.nodes[secondItem.id], secondItem)
	}
}

func TestDynamicHandedOnScrollNotifiesOnScroll(t *testing.T) {
	var run *Signal[int]
	var scrollY *Signal[Points]
	var heard []ScrollEvent
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		run = NewSignal(cx, 0)
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			run.Get()
			scrollY = NewSignal(cx, Points(0))
			return Scroll{
				TestID: "scroll",
				Style:  Style{Width: Pt(200), Height: Pt(100)},
				OnScroll: func(e ScrollEvent) {
					heard = append(heard, e)
					scrollY.Set(e.Offset.Y)
				},
				Children: []Node{View{Style: Style{Height: Pt(2000)}}},
			}
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	scrollID := h.find("scroll").id

	// Unscrolled Dynamic rerun should not spuriously notify OnScroll at zero offset.
	run.Set(1)
	h.commit()
	if h.find("scroll").id != scrollID {
		t.Fatalf("scroll view ID changed %d -> %d", scrollID, h.find("scroll").id)
	}
	if len(heard) != 0 {
		t.Fatalf("unscrolled rerun called OnScroll: %+v", heard)
	}

	// Scroll to 1000, then rerun Dynamic: the new OnScroll must hear 1000 with laid-out sizes.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scrollID, Point: Point{Y: 1000}})
	h.commit()
	heard = heard[:0]

	run.Set(2)
	h.commit()
	if h.find("scroll").id != scrollID {
		t.Fatalf("scroll view ID changed %d -> %d", scrollID, h.find("scroll").id)
	}
	if len(heard) != 1 {
		t.Fatalf("handed-on scroll called OnScroll %d times (%+v), want 1", len(heard), heard)
	}
	if got := heard[0]; got.Offset.Y != 1000 || got.Size != (Size{Width: 200, Height: 100}) || got.ContentSize.Height != 2000 || got.Stale {
		t.Fatalf("handed-on ScrollEvent = %+v, want Offset.Y=1000 Size=200x100 ContentSize.Height=2000 Stale=false", got)
	}
	if got := scrollY.GetUntracked(); got != 1000 {
		t.Fatalf("signal updated by new OnScroll = %v, want 1000", got)
	}

	// If a fresh platform EventScroll arrives after hand-on before Commit, do not call OnScroll twice or revert.
	heard = heard[:0]
	run.Set(3)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scrollID, Point: Point{Y: 1250}})
	h.commit()
	if len(heard) != 1 || heard[0].Offset.Y != 1250 {
		t.Fatalf("pre-commit EventScroll after hand-on: heard %+v, want single Y=1250", heard)
	}
	if got := scrollY.GetUntracked(); got != 1250 {
		t.Fatalf("signal after pre-commit EventScroll = %v, want 1250", got)
	}
}

func TestDynamicHandedOnScrollBypassesThrottleAndContentOffsetZero(t *testing.T) {
	var run *Signal[int]
	var heard []Points
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		run = NewSignal(cx, 0)
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			run.Get()
			return Scroll{
				TestID:              "scroll",
				ContentOffset:       Point{Y: 50},
				ScrollEventThrottle: 100 * time.Millisecond,
				Style:               Style{Width: Pt(200), Height: Pt(100)},
				OnScroll:            func(e ScrollEvent) { heard = append(heard, e.Offset.Y) },
				Children:            []Node{View{Style: Style{Height: Pt(2000)}}},
			}
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	scrollID := h.find("scroll").id

	// Platform acknowledges initial ContentOffset and user scrolls to 400.
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scrollID, Point: Point{Y: 400}, Count: 1})
	h.commit()
	heard = heard[:0]

	// Immediate rerun within the 100ms throttle window must still notify the new OnScroll at once.
	run.Set(1)
	h.commit()
	if !slices.Equal(heard, []Points{400}) {
		t.Fatalf("throttled handed-on scroll heard %v, want [400]", heard)
	}

	// User scrolls back to 0 even though ContentOffset asks for 50; rerun drops ItemScrollTo(50) and tells OnScroll 0.
	h.clock.Advance(200 * time.Millisecond)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scrollID, Point: Point{Y: 0}, Count: 1})
	h.commit()
	heard = heard[:0]

	run.Set(2)
	h.commit()
	if !slices.Equal(heard, []Points{0}) {
		t.Fatalf("handed-on scroll at 0 with ContentOffset 50 heard %v, want [0]", heard)
	}
}

func TestDynamicHandedOnScrollSignalReadByDynamicDoesNotLoop(t *testing.T) {
	var scrollY *Signal[Points]
	runs := 0
	scrollCalls := 0
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		scrollY = NewSignal(cx, Points(0))
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			runs++
			y := scrollY.Get()
			return View{Children: []Node{
				Text{TestID: "pos", Content: string(rune('0' + int(y/100)))},
				Scroll{
					TestID:   "scroll",
					Style:    Style{Width: Pt(200), Height: Pt(100)},
					OnScroll: func(e ScrollEvent) { scrollCalls++; scrollY.Set(e.Offset.Y) },
					Children: []Node{View{Style: Style{Height: Pt(2000)}}},
				},
			}}
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	scrollID := h.find("scroll").id

	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scrollID, Point: Point{Y: 500}})
	h.commit()
	if runs != 2 {
		t.Fatalf("Dynamic ran %d times, want 2 (initial + scroll update)", runs)
	}
	if scrollCalls != 2 {
		t.Fatalf("OnScroll ran %d times, want 2 (event + hand-on)", scrollCalls)
	}
	if b := h.tree.Commit(); b != nil {
		t.Fatalf("extra commit after settling handed-on scroll: %v", b.Items)
	}
	if runs != 2 {
		t.Fatalf("Dynamic ran %d times after follow-up commit, want 2", runs)
	}
	if scrollCalls != 2 {
		t.Fatalf("OnScroll ran %d times after follow-up commit, want 2", scrollCalls)
	}
	if got := scrollY.GetUntracked(); got != 500 {
		t.Fatalf("scrollY = %v, want 500", got)
	}
}

func TestDynamicHandedOnScrollRebindsOffsetValues(t *testing.T) {
	var step *Signal[int]
	var latestVal *AnimatedValue
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		step = NewSignal(cx, 0)
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			s := step.Get()
			sc := Scroll{
				TestID:   "scroll",
				Style:    Style{Width: Pt(200), Height: Pt(100)},
				Children: []Node{View{Style: Style{Height: Pt(2000)}}},
			}
			if s < 2 {
				latestVal = NewAnimatedValue(cx, 0)
				sc.OffsetValues = AnimatedXY{Y: latestVal}
			} else {
				latestVal = nil
			}
			return sc
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	scrollID := h.find("scroll").id
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scrollID, Point: Point{Y: 300}})
	h.commit()

	step.Set(1)
	batch := h.commit()
	if h.find("scroll").id != scrollID {
		t.Fatalf("scroll view ID changed %d -> %d", scrollID, h.find("scroll").id)
	}
	var boundToKept, boundToOther, setTo300 bool
	for _, it := range batch.Items {
		if it.Kind != driver.ItemAnimation {
			continue
		}
		for _, op := range it.Animation() {
			if op.Kind == driver.AnimBindScroll {
				if op.View == scrollID && op.Y == latestVal.id {
					boundToKept = true
				} else if op.View != scrollID {
					boundToOther = true
				}
			}
			if op.Kind == driver.AnimSet && op.Node == latestVal.id && op.Value == 300 {
				setTo300 = true
			}
		}
	}
	if !boundToKept || boundToOther {
		t.Fatalf("AnimBindScroll after hand-on: boundToKept=%v boundToOther=%v (scrollID=%d newVal=%d)",
			boundToKept, boundToOther, scrollID, latestVal.id)
	}
	if !setTo300 {
		t.Fatalf("new OffsetValues AnimatedValue %d was not initialized to preserved offset 300", latestVal.id)
	}

	// Removing OffsetValues on a later rerun unbinds the kept view.
	step.Set(2)
	batch = h.commit()
	var unbound bool
	for _, it := range batch.Items {
		if it.Kind != driver.ItemAnimation {
			continue
		}
		for _, op := range it.Animation() {
			if op.Kind == driver.AnimBindScroll && op.View == scrollID && op.X == 0 && op.Y == 0 {
				unbound = true
			}
		}
	}
	if !unbound {
		t.Fatalf("removing OffsetValues on handed-on scroll did not unbind view %d", scrollID)
	}
}

func TestDynamicHandedOnMultilineInputNotifiesOnScroll(t *testing.T) {
	var run *Signal[int]
	var heard []ScrollEvent
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		run = NewSignal(cx, 0)
		return View{Children: []Node{Dynamic(func(cx *Scope) Node {
			run.Get()
			return Input{
				TestID:       "field",
				Multiline:    true,
				DefaultValue: "a\nb\nc\nd\ne\nf\ng\nh\ni\nj",
				Style:        Style{Width: Pt(200), Height: Pt(60)},
				OnScroll:     func(e ScrollEvent) { heard = append(heard, e) },
			}
		})}}
	})
	defer h.root.Dispose()
	h.commit()
	id := h.find("field").id

	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: id, Point: Point{Y: 80}})
	h.commit()
	heard = heard[:0]

	run.Set(1)
	h.commit()
	if h.find("field").id != id {
		t.Fatalf("input view ID changed %d -> %d", id, h.find("field").id)
	}
	if len(heard) != 1 || heard[0].Offset.Y != 80 || heard[0].Stale {
		t.Fatalf("handed-on multiline input heard %+v, want single Y=80 Stale=false", heard)
	}
}
