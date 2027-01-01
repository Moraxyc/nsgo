package core

import (
	"fmt"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"
	"weak"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestTooltipDescriptionOmitsHiddenContent(t *testing.T) {
	h := newHost(t, Size{Width: 300, Height: 300}, func(*Scope) Node {
		return View{TestID: "trigger", Label: "Save", Role: RoleButton, Tooltip: Group{
			Text{Content: "Writes", LiveRegion: LiveRegionAssertive, Role: RoleAlert, TestID: "alert"},
			View{Style: Style{Visibility: VisibilityHidden}, Children: []Node{Text{Content: "secret"}}},
			View{Style: Style{Display: DisplayNone}, Children: []Node{Text{Content: "absent"}}},
			View{ImportantForAccessibility: ImportantNoHideDescendants, Label: "decoration"},
			Text{Spans: []Span{{Content: "the document"}, {Content: " hidden", Style: Style{Visibility: VisibilityHidden}}}},
		}}
	})
	h.commit()
	if got := h.find("trigger").sent.props.Description; got != "Writes the document" {
		t.Fatalf("tooltip description = %q", got)
	}
	if h.find("alert").created {
		t.Fatal("closed tooltip created its native view before showing")
	}
	h.tree.within(h.tree.root, func() { h.find("trigger").tip.focus(true) })
	h.commit()
	if p := h.find("alert").sent.props; !p.ElementsHidden || p.Accessible != driver.AccessibleNo || p.LiveRegion != LiveRegionNone || p.Role != RoleNone {
		t.Fatalf("tooltip announcement props = %+v", p)
	}
}

func TestTooltipDescriptionsFollowMovedControls(t *testing.T) {
	var root, trigger, control *Element
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		root = NewElement(cx, View{})
		trigger = NewElement(cx, View{Tooltip: Text{Content: "Describes the field"}})
		control = NewElement(cx, Input{TestID: "field", Label: "Name"})
		root.Insert(trigger, nil)
		trigger.Insert(control, nil)
		return root
	})
	h.commit()
	if got := control.n.sent.props.Description; got != "Describes the field" {
		t.Fatalf("wrapped control description = %q", got)
	}
	root.Insert(control, nil)
	h.commit()
	if got := control.n.sent.props.Description; got != "" {
		t.Fatalf("moved control retained description = %q", got)
	}
	trigger.Insert(control, nil)
	h.commit()
	if got := control.n.sent.props.Description; got != "Describes the field" {
		t.Fatalf("returned control description = %q", got)
	}
	root.Remove(trigger)
	h.commit()
	if got := control.n.tooltipDescription; got != "" {
		t.Fatalf("detached control retained description = %q", got)
	}
	root.Insert(trigger, nil)
	h.commit()
	if got := control.n.sent.props.Description; got != "Describes the field" {
		t.Fatalf("reattached control description = %q", got)
	}
}

func TestTooltipDescriptionDeduplicatesResolvedLabels(t *testing.T) {
	ref := new(Ref)
	var label *Signal[string]
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		label = NewSignal(cx, "Save")
		return View{Children: []Node{
			Text{Ref: ref, ContentFunc: label.Get},
			View{TestID: "trigger", LabelledBy: []*Ref{ref}, Tooltip: Text{Content: "Save"}},
		}}
	})
	h.commit()
	trigger := h.find("trigger")
	if got := trigger.sent.props.Description; got != "" {
		t.Fatalf("duplicate description = %q", got)
	}
	label.Set("Write")
	h.commit()
	if got := trigger.sent.props.Description; got != "Save" {
		t.Fatalf("description after renaming = %q", got)
	}
}

func TestMovingContentIntoAndOutOfTooltipUpdatesItsAccessibility(t *testing.T) {
	var root, tip, content, text *Element
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		root, tip = NewElement(cx, View{}), NewElement(cx, nil)
		content = NewElement(cx, View{})
		text = NewElement(cx, Text{Content: "Status", Role: RoleStatus})
		content.Insert(text, nil)
		root.Insert(NewElement(cx, View{TestID: "trigger", Tooltip: tip}), nil)
		root.Insert(content, nil)
		return root
	})
	h.commit()
	tip.Insert(content, nil)
	h.commit()
	if content.n.sent.parent != nil {
		t.Fatal("moved tooltip content stayed attached to root while tooltip was closed")
	}
	h.tree.within(h.tree.root, func() { h.find("trigger").tip.focus(true) })
	h.commit()
	if p := text.n.sent.props; !p.ElementsHidden || p.LiveRegion != LiveRegionNone || p.Role != RoleNone {
		t.Fatalf("moved tooltip text is exposed: %+v", p)
	}
	root.Insert(content, nil)
	h.commit()
	if p := text.n.sent.props; p.ElementsHidden || p.Role != RoleStatus || p.LiveRegion != LiveRegionPolite {
		t.Fatalf("text kept tooltip accessibility after leaving: %+v", p)
	}
}

// A closed tooltip's hidden overlay stays mounted for its description, so it must not count as an anchored overlay that a scroll moves: otherwise every scroll lays out the whole tree and places every hidden bubble.
func TestHiddenTooltipDoesNotFollowScrolls(t *testing.T) {
	h := newHost(t, Size{Width: 300, Height: 300}, func(*Scope) Node {
		return Scroll{TestID: "scroll", Style: Style{FlexGrow: 1}, Children: []Node{
			View{TestID: "trigger", Label: "Delete", Role: RoleButton, Style: Style{Width: Pt(20), Height: Pt(20)}, Tooltip: Text{Content: "Deletes the row"}},
			View{Style: Style{Height: Pt(1000)}},
		}}
	})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: h.find("scroll").id, Point: Point{Y: 40}})
	if h.tree.view.layoutDirty {
		t.Fatal("a scroll lays the tree out again for a hidden tooltip")
	}
	h.commit()
	h.tree.within(h.tree.root, func() { h.find("trigger").tip.focus(true) })
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: h.find("scroll").id, Point: Point{Y: 80}})
	if !h.tree.view.layoutDirty {
		t.Fatal("a shown tooltip does not follow a scroll")
	}
}

// A view rebuilt with its tooltip leaves nothing of the old one behind: the root view hosts only the shown copy's overlay, and the old view and what was in it are freed.
func TestRebuiltTooltipFreesTheOldView(t *testing.T) {
	var rev *Signal[int]
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		rev = NewSignal(cx, 0)
		return Dynamic(func(*Scope) Node {
			return View{TestID: fmt.Sprint("trigger", rev.Get()), Label: "Save", Role: RoleButton, Tooltip: Text{Content: "Writes the document"}}
		})
	})
	h.commit()
	old := weak.Make(h.find("trigger0"))
	for i := 1; i <= 3; i++ {
		rev.Set(i)
		h.commit()
	}
	if n := len(h.tree.view.hosted); n != 1 {
		t.Fatalf("the root view hosts %d overlays, want the shown tooltip's 1", n)
	}
	goruntime.GC()
	if old.Value() != nil {
		t.Fatal("the view rebuilt away stays in memory")
	}
}

func TestTooltipDescriptionsDirtyTracking(t *testing.T) {
	var unrelated *Signal[int]
	var bg *Signal[Color]
	var hideParent *Signal[bool]
	var tipText *Signal[string]
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		unrelated = NewSignal(cx, 0)
		bg = NewSignal(cx, RGB(0x111111))
		hideParent = NewSignal(cx, false)
		tipText = NewSignal(cx, "First hint")
		return View{Children: []Node{
			View{
				TestID: "parent",
				StyleFunc: func() Style {
					st := Style{Background: bg.Get()}
					if hideParent.Get() {
						st.Display = DisplayNone
					}
					return st
				},
				Children: []Node{
					View{
						TestID:  "trigger",
						Label:   "Save",
						Role:    RoleButton,
						Tooltip: Text{ContentFunc: tipText.Get},
					},
				},
			},
			Text{TestID: "other", ContentFunc: func() string { return fmt.Sprint(unrelated.Get()) }},
		}}
	})
	h.commit()
	trigger := h.find("trigger")
	if got := trigger.sent.props.Description; got != "First hint" {
		t.Fatalf("initial description = %q, want %q", got, "First hint")
	}

	// Unrelated sibling update and ancestor background-only change must not dirty tooltip descriptions.
	unrelated.Set(1)
	if h.tree.tooltipsDirty {
		t.Fatal("unrelated sibling change marked tooltipsDirty")
	}
	h.commit()

	bg.Set(RGB(0x222222))
	if h.tree.tooltipsDirty {
		t.Fatal("ancestor background change marked tooltipsDirty")
	}
	h.commit()

	// Tooltip text change updates description.
	tipText.Set("Second hint")
	h.commit()
	if got := trigger.sent.props.Description; got != "Second hint" {
		t.Fatalf("updated description = %q, want %q", got, "Second hint")
	}

	// Hiding an ancestor clears the description; showing restores it.
	hideParent.Set(true)
	h.commit()
	if got := trigger.sent.props.Description; got != "" {
		t.Fatalf("hidden ancestor description = %q, want empty", got)
	}
	hideParent.Set(false)
	h.commit()
	if got := trigger.sent.props.Description; got != "Second hint" {
		t.Fatalf("restored description = %q, want %q", got, "Second hint")
	}
}

// Each change of a tooltip reaches its view, without the check of every commit, which reads all tooltips anew.
func TestTooltipDescriptionFollowsEveryChange(t *testing.T) {
	var tip *Signal[string]
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		tip = NewSignal(cx, "one")
		return View{TestID: "trigger", Label: "Save", Role: RoleButton, Tooltip: Text{ContentFunc: tip.Get}}
	})
	h.tree.rt.checkCommits = false
	h.commit()
	for _, want := range []string{"two", "three", "four"} {
		tip.Set(want)
		h.commit()
		if got := h.find("trigger").sent.props.Description; got != want {
			t.Errorf("description = %q, want %q", got, want)
		}
	}
}

func TestTooltipWordsNormalization(t *testing.T) {
	cases := []string{
		"",
		" ",
		"   \t\n ",
		"Save",
		"Copy message",
		"  Save  ",
		"Copy  message",
		"Line 1\nLine 2",
		"Tab\there",
		"复制消息",
		"复制 消息",
		"复制  消息",
		"Save\u00a0file",
	}
	for _, tc := range cases {
		want := strings.Join(strings.Fields(tc), " ")
		if got := tooltipWords(tc); got != want {
			t.Errorf("tooltipWords(%q) = %q, want %q", tc, got, want)
		}
	}
	for _, clean := range []string{"Save", "Copy message", "复制 消息"} {
		if allocs := testing.AllocsPerRun(50, func() { _ = tooltipWords(clean) }); allocs != 0 {
			t.Errorf("tooltipWords(%q) allocated %.1f allocs/run, want 0", clean, allocs)
		}
	}
}

func TestTooltipDescriptionsUnrelatedDynamicAndDiscardStayClean(t *testing.T) {
	var tick *Signal[int]
	var showTip *Signal[bool]
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		tick = NewSignal(cx, 0)
		showTip = NewSignal(cx, true)
		return View{Children: []Node{
			View{TestID: "trigger", Label: "Save", Role: RoleButton, Tooltip: Text{Content: "Writes file"}},
			Show{When: showTip.Get, Then: func(*Scope) Node {
				return View{TestID: "dynamic-tip", Label: "Delete", Role: RoleButton, Tooltip: Text{Content: "Removes item"}}
			}},
			Dynamic(func(*Scope) Node {
				return Text{TestID: "stream", Content: fmt.Sprintf("Token %d", tick.Get())}
			}),
		}}
	})
	h.commit()
	if got := h.find("trigger").sent.props.Description; got != "Writes file" {
		t.Fatalf("trigger description = %q", got)
	}
	if got := h.find("dynamic-tip").sent.props.Description; got != "Removes item" {
		t.Fatalf("dynamic-tip description = %q", got)
	}

	// Replacing an unrelated Dynamic sibling triggers childrenChanged + discard on a shared ancestor,
	// and must not mark tooltipsDirty or queue dirtyTooltips.
	tick.Set(1)
	if h.tree.tooltipsDirty || len(h.tree.dirtyTooltips) != 0 {
		t.Fatal("unrelated Dynamic sibling update marked tooltips dirty")
	}
	h.commit()
	if h.tree.tooltipsDirty || len(h.tree.dirtyTooltips) != 0 {
		t.Fatal("tooltip dirty state stayed set after commit")
	}

	// Removing and re-adding a tooltip sibling must still update descriptions properly.
	showTip.Set(false)
	if !h.tree.tooltipsDirty && len(h.tree.dirtyTooltips) == 0 {
		t.Fatal("discarding a tooltip branch did not mark tooltips dirty")
	}
	h.commit()
	if h.tree.tooltipsDirty || len(h.tree.dirtyTooltips) != 0 {
		t.Fatal("tooltip dirty state stayed set after discarding tooltip branch")
	}
	showTip.Set(true)
	h.commit()
	if got := h.find("dynamic-tip").sent.props.Description; got != "Removes item" {
		t.Fatalf("re-mounted dynamic-tip description = %q", got)
	}
}

func BenchmarkTooltipDescriptionsUnrelatedChildUpdate(b *testing.B) {
	var tick *Signal[int]
	tree := benchTree(b, Size{Width: 800, Height: 600}, func(cx *Scope) Node {
		tick = NewSignal(cx, 0)
		children := make([]Node, 0, 101)
		for i := range 100 {
			children = append(children, View{
				Label:   fmt.Sprintf("Action %d", i),
				Role:    RoleButton,
				Tooltip: Text{Content: fmt.Sprintf("Perform action %d", i)},
			})
		}
		children = append(children, Dynamic(func(*Scope) Node {
			return Text{Content: fmt.Sprintf("Message %d", tick.Get())}
		}))
		return View{Children: children}
	})
	tree.Commit()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		tick.Set(i + 1)
		tree.Commit()
	}
}

func BenchmarkTooltipDescriptionsDirtyWalk(b *testing.B) {
	tree := benchTree(b, Size{Width: 800, Height: 600}, func(cx *Scope) Node {
		children := make([]Node, 100)
		for i := range 100 {
			children[i] = View{
				Label:   fmt.Sprintf("Action %d", i),
				Role:    RoleButton,
				Tooltip: Text{Content: fmt.Sprintf("Perform action %d", i)},
			}
		}
		return View{Children: children}
	})
	tree.Commit()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tree.tooltipsDirty = true
		tree.updateTooltipDescriptions()
	}
}

// TestTooltipDescriptionFollowsAControlBetweenTooltips moves a control
// between two views with tooltips, each way, so that the view it leaves is
// updated both before and after the one it joins.
func TestTooltipDescriptionFollowsAControlBetweenTooltips(t *testing.T) {
	var first, second, control *Element
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		root := NewElement(cx, View{})
		first = NewElement(cx, View{Tooltip: Text{Content: "first"}})
		second = NewElement(cx, View{Tooltip: Text{Content: "second"}})
		control = NewElement(cx, Input{Label: "Name"})
		root.Insert(first, nil)
		root.Insert(second, nil)
		first.Insert(control, nil)
		return root
	})
	h.commit()
	for range 2 {
		for _, to := range []struct {
			box  *Element
			want string
		}{{second, "second"}, {first, "first"}} {
			// Dirty the box it joins first, and the one it leaves after.
			to.box.Insert(control, nil)
			h.commit()
			if got := control.n.sent.props.Description; got != to.want {
				t.Fatalf("description = %q, want %q", got, to.want)
			}
		}
	}
}

// TestTooltipDescriptionsForgetRemovedControls rebuilds views with tooltips
// many times, as scrolled rows are, and checks the tree holds on to few of
// the removed ones.
func TestTooltipDescriptionsForgetRemovedControls(t *testing.T) {
	var gen *Signal[int]
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		gen = NewSignal(cx, 0)
		return Dynamic(func(*Scope) Node {
			// A TestID of its own keeps each run from handing its views on.
			id := strconv.Itoa(gen.Get())
			return View{TestID: "box" + id, Children: []Node{
				View{TestID: "row" + id, Tooltip: Text{Content: "row"}, OnPress: func(PressEvent) {}},
			}}
		})
	})
	h.commit()
	for i := range 1000 {
		gen.Set(i + 1)
		h.commit()
	}
	if n := len(h.tree.described) + len(h.tree.tooltips); n > 600 {
		t.Fatalf("the tree keeps %d described views and tooltips for one row", n)
	}
}

// TestClearedTooltipGivesWayToTheOuterOne clears the tooltip of a hovered
// view inside another with one: the outer's shows, as the mouse is on it too.
func TestClearedTooltipGivesWayToTheOuterOne(t *testing.T) {
	var outer, inner *Element
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		outer = NewElement(cx, View{Tooltip: Text{Content: "row", TestID: "outer-tip"}})
		inner = NewElement(cx, View{Tooltip: Text{Content: "pill"}})
		outer.Insert(inner, nil)
		return outer
	})
	h.tree.SetEnvironment(Environment{Idiom: IdiomDesktop})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: outer.n.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: inner.n.id})
	h.clock.Advance(tooltipDelay)
	h.drain()
	h.commit()
	inner.SetProps(PropTooltip(nil))
	h.clock.Advance(tooltipDelay)
	h.drain()
	h.commit()
	for p := h.find("outer-tip"); p != nil; p = p.parent {
		if p.style.Display == DisplayNone {
			t.Fatal("the outer tooltip stays hidden once the inner one is cleared")
		}
	}
}

func TestNestedTooltipShowsOnlyTheInnermost(t *testing.T) {
	h := newHost(t, Size{Width: 300, Height: 300}, func(*Scope) Node {
		return View{TestID: "outer", Tooltip: Text{Content: "row", TestID: "outer-tip"}, Children: []Node{
			View{TestID: "inner", Tooltip: Text{Content: "pill", TestID: "inner-tip"}},
		}}
	})
	h.tree.SetEnvironment(Environment{Idiom: IdiomDesktop})
	h.commit()
	shown := func(id string) bool {
		if !h.exists(id) {
			return false
		}
		for p := h.find(id); p != nil; p = p.parent {
			if p.style.Display == DisplayNone {
				return false
			}
		}
		return true
	}
	rest := func() {
		h.clock.Advance(tooltipDelay)
		h.drain()
		h.commit()
	}
	outer, inner := h.find("outer"), h.find("inner")
	check := func(step string, wantOuter, wantInner bool) {
		t.Helper()
		if got := shown("outer-tip"); got != wantOuter {
			t.Fatalf("%s: outer tooltip shown = %v, want %v", step, got, wantOuter)
		}
		if got := shown("inner-tip"); got != wantInner {
			t.Fatalf("%s: inner tooltip shown = %v, want %v", step, got, wantInner)
		}
	}

	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: outer.id})
	rest()
	check("on the outer view", true, false)

	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: inner.id})
	rest()
	check("on the inner view", false, true)

	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseLeave, ID: inner.id})
	rest()
	check("back on the outer view", true, false)

	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseLeave, ID: outer.id})
	rest()
	check("off both", false, false)

	// A platform may report the inner view's enter before its ancestor's.
	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: inner.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: outer.id})
	rest()
	check("entered inner first", false, true)
}

// As HTML's title, a plain-text tooltip names an element nothing else names, and describes any other.
func TestTooltipNamesAnElementWithoutAName(t *testing.T) {
	press := func(PressEvent) {}
	icon := View{Style: Style{Width: Pt(16), Height: Pt(16)}}
	for _, c := range []struct {
		name               string
		node               Node
		label, description string
	}{
		{"icon alone", View{TestID: "it", Role: RoleButton, OnPress: press, Tooltip: Text{Content: "Save"}, Children: []Node{icon}}, "Save", ""},
		{"own label", View{TestID: "it", Role: RoleButton, OnPress: press, Label: "Save file", Tooltip: Text{Content: "Save"}, Children: []Node{icon}}, "Save file", "Save"},
		{"text inside", View{TestID: "it", Role: RoleButton, OnPress: press, Tooltip: Text{Content: "Save"}, Children: []Node{Text{Content: "Store"}}}, "", "Save"},
		{"named icon inside", View{TestID: "it", Role: RoleButton, OnPress: press, Tooltip: Text{Content: "Save"}, Children: []Node{View{Label: "Disk"}}}, "", "Save"},
		{"own description", View{TestID: "it", Role: RoleButton, OnPress: press, AccessibilityDescription: "To the disk", Tooltip: Text{Content: "Save"}}, "Save", "To the disk"},
		{"more than text", View{TestID: "it", Role: RoleButton, OnPress: press, Tooltip: View{Children: []Node{Text{Content: "Save"}, Image{}}}}, "", "Save"},
		{"around a control", View{Tooltip: Text{Content: "Save"}, Children: []Node{View{TestID: "it", Role: RoleButton, OnPress: press}}}, "Save", ""},
		{"around two controls", View{Tooltip: Text{Content: "Zoom"}, Children: []Node{View{TestID: "it", Role: RoleButton, OnPress: press}, View{Role: RoleButton, OnPress: press}}}, "", "Zoom"},
		{"field with a placeholder", View{Tooltip: Text{Content: "Any part of it"}, Children: []Node{Input{TestID: "it", Placeholder: "Name"}}}, "", "Any part of it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHost(t, Size{Width: 300, Height: 300}, func(*Scope) Node { return c.node })
			h.commit()
			if p := h.find("it").sent.props; p.Label != c.label || p.Description != c.description {
				t.Fatalf("label = %q and description = %q, want %q and %q", p.Label, p.Description, c.label, c.description)
			}
		})
	}
}

func TestTooltipNameFollowsItsTextAndTheLabel(t *testing.T) {
	var tip, label *Signal[string]
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		tip, label = NewSignal(cx, "Mute"), NewSignal(cx, "")
		return View{TestID: "it", Role: RoleButton, LabelFunc: label.Get, OnPress: func(PressEvent) {}, Tooltip: Text{ContentFunc: tip.Get}}
	})
	want := func(name, description string) {
		t.Helper()
		h.commit()
		if p := h.find("it").sent.props; p.Label != name || p.Description != description {
			t.Fatalf("label = %q and description = %q, want %q and %q", p.Label, p.Description, name, description)
		}
	}
	want("Mute", "")
	tip.Set("Unmute")
	want("Unmute", "")
	label.Set("Sound")
	want("Sound", "Unmute")
	label.Set("")
	want("Unmute", "")
}

func TestTooltipWordsEqual(t *testing.T) {
	samples := []string{
		"",
		" ",
		"   \t\n\r\v\f\u00a0\u3000 ",
		"Save",
		"  Save  ",
		"\tSave\n",
		"Copy message",
		"  Copy   message  ",
		"Copy\n\tmessage",
		"Copy\u00a0message",
		"Copy\u3000message",
		"Copy message now",
		"Copy",
		"复制 消息",
		"  复制\t\n消息  ",
		"复制消息",
	}
	for _, a := range samples {
		wantHas := tooltipWords(a) != ""
		if got := hasTooltipWords(a); got != wantHas {
			t.Errorf("hasTooltipWords(%q) = %v, want %v", a, got, wantHas)
		}
		for _, b := range samples {
			wantEq := tooltipWords(a) == tooltipWords(b)
			if got := tooltipWordsEqual(a, b); got != wantEq {
				t.Errorf("tooltipWordsEqual(%q, %q) = %v, want %v", a, b, got, wantEq)
			}
		}
	}
	for _, pair := range [][2]string{
		{"  Copy\n\tmessage  ", "Copy message"},
		{"  Copy\u00a0\u3000message  ", "Copy   message"},
		{"  Save\nfile  ", "Writes the document"},
		{"   \t\n ", ""},
	} {
		if allocs := testing.AllocsPerRun(50, func() {
			_ = tooltipWordsEqual(pair[0], pair[1])
			_ = hasTooltipWords(pair[0])
		}); allocs != 0 {
			t.Errorf("tooltipWordsEqual(%q, %q) allocated %.1f allocs/run, want 0", pair[0], pair[1], allocs)
		}
	}
}

func TestSentPropsWithTooltipZeroAlloc(t *testing.T) {
	press := func(PressEvent) {}
	cases := []struct {
		name      string
		node      Node
		wantLabel string
		wantDesc  string
	}{
		{
			name:      "irregular whitespace label distinct",
			node:      View{TestID: "target", Label: "  Save\n\tfile  ", Role: RoleButton, Tooltip: Text{Content: "Writes the document"}},
			wantLabel: "  Save\n\tfile  ",
			wantDesc:  "Writes the document",
		},
		{
			name:      "irregular whitespace label duplicate",
			node:      View{TestID: "target", Label: "  Writes\n  the\tdocument ", Role: RoleButton, Tooltip: Text{Content: "Writes the document"}},
			wantLabel: "  Writes\n  the\tdocument ",
			wantDesc:  "",
		},
		{
			name:      "multi text children duplicate",
			node:      View{TestID: "target", Role: RoleButton, Tooltip: Text{Content: "Open task details"}, Children: []Node{Text{Content: "  Open\t"}, Text{Content: "task\ndetails "}}},
			wantLabel: "",
			wantDesc:  "",
		},
		{
			name:      "multi text children distinct",
			node:      View{TestID: "target", Role: RoleButton, Tooltip: Text{Content: "Open task details"}, Children: []Node{Text{Content: "Task #42"}, Text{Content: "In\nProgress"}}},
			wantLabel: "",
			wantDesc:  "Open task details",
		},
		{
			name:      "whitespace label falls back to child text",
			node:      View{TestID: "target", Role: RoleButton, OnPress: press, Tooltip: Text{Content: "Save"}, Children: []Node{View{Label: "  \t\n "}, Text{Content: "Save"}}},
			wantLabel: "",
			wantDesc:  "",
		},
		{
			name:      "icon only named by tooltip",
			node:      View{TestID: "target", Role: RoleButton, OnPress: press, Tooltip: Text{Content: "Save"}, Children: []Node{View{}}},
			wantLabel: "Save",
			wantDesc:  "",
		},
		{
			name:      "text node with newline",
			node:      View{Tooltip: Text{Content: "Full timestamp"}, Children: []Node{Text{TestID: "target", Content: "Line 1\nLine 2"}}},
			wantLabel: "",
			wantDesc:  "Full timestamp",
		},
		{
			name:      "input placeholder duplicate",
			node:      View{Tooltip: Text{Content: "Search tasks"}, Children: []Node{Input{TestID: "target", Placeholder: "  Search\ttasks  "}}},
			wantLabel: "",
			wantDesc:  "",
		},
		{
			name:      "input placeholder distinct",
			node:      View{Tooltip: Text{Content: "Filter tasks"}, Children: []Node{Input{TestID: "target", Placeholder: "  Search\ttasks  "}}},
			wantLabel: "",
			wantDesc:  "Filter tasks",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost(t, Size{Width: 400, Height: 200}, func(*Scope) Node { return tc.node })
			h.commit()
			target := h.find("target")
			p := target.sentPropsWith(true)
			if p.Label != tc.wantLabel || p.Description != tc.wantDesc {
				t.Fatalf("sentPropsWith(true) = (Label=%q, Description=%q), want (%q, %q)", p.Label, p.Description, tc.wantLabel, tc.wantDesc)
			}
			if allocs := testing.AllocsPerRun(50, func() {
				_ = target.sentPropsWith(true)
			}); allocs != 0 {
				t.Fatalf("sentPropsWith(true) allocated %.1f allocs/run, want 0", allocs)
			}
		})
	}
}

func findNodeByTestID(root *node, id string) *node {
	if root.props.TestID == id {
		return root
	}
	for _, c := range root.children {
		if found := findNodeByTestID(c, id); found != nil {
			return found
		}
	}
	return nil
}

func BenchmarkSentPropsWithTooltip(b *testing.B) {
	cases := []struct {
		name string
		node Node
	}{
		{
			name: "CleanLabel",
			node: View{TestID: "target", Label: "Save file", Role: RoleButton, Tooltip: Text{Content: "Writes the document"}},
		},
		{
			name: "IrregularWhitespaceLabel",
			node: View{TestID: "target", Label: "  Save\n\tfile  ", Role: RoleButton, Tooltip: Text{Content: "Writes the document"}},
		},
		{
			name: "DuplicateIrregularWhitespace",
			node: View{TestID: "target", Label: "  Writes\n  the\tdocument ", Role: RoleButton, Tooltip: Text{Content: "Writes the document"}},
		},
		{
			name: "TextChild",
			node: View{TestID: "target", Role: RoleButton, Tooltip: Text{Content: "Copy message"}, Children: []Node{Text{Content: "Copy"}}},
		},
		{
			name: "MultiTextChildren",
			node: View{TestID: "target", Role: RoleButton, Tooltip: Text{Content: "Open task details"}, Children: []Node{Text{Content: "Task #42"}, Text{Content: "In\nProgress"}}},
		},
		{
			name: "TextNode",
			node: View{Tooltip: Text{Content: "Full timestamp"}, Children: []Node{Text{TestID: "target", Content: "Line 1\nLine 2"}}},
		},
		{
			name: "InputPlaceholder",
			node: View{Tooltip: Text{Content: "Filter tasks"}, Children: []Node{Input{TestID: "target", Placeholder: "  Search\ttasks  "}}},
		},
	}
	var sink driver.ViewProps
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			tree := benchTree(b, Size{Width: 400, Height: 200}, func(*Scope) Node { return tc.node })
			target := findNodeByTestID(tree.view, "target")
			if target == nil || target.tooltipDescription == "" {
				b.Fatalf("target node missing or has no tooltipDescription")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				sink = target.sentPropsWith(true)
			}
		})
	}
	_ = sink
}

func BenchmarkTooltipDescriptionsIncrementalDirty(b *testing.B) {
	var anchors [20]*node
	tree := benchTree(b, Size{Width: 800, Height: 600}, func(cx *Scope) Node {
		children := make([]Node, 100)
		for i := range 100 {
			children[i] = View{
				TestID:  fmt.Sprintf("tip-%d", i),
				Tooltip: Text{Content: fmt.Sprintf("Perform action %d", i)},
				Children: []Node{
					View{
						Children: []Node{
							View{Label: fmt.Sprintf("Action %d", i), Role: RoleButton, OnPress: func(PressEvent) {}},
						},
					},
				},
			}
		}
		return View{Children: children}
	})
	tree.Commit()
	for i := range anchors {
		anchors[i] = findNodeByTestID(tree.view, fmt.Sprintf("tip-%d", i))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for _, a := range anchors {
			tree.queueDirtyTooltip(a)
		}
		tree.updateTooltipDescriptions()
	}
}

func BenchmarkTooltipTargetsAndText(b *testing.B) {
	tree := benchTree(b, Size{Width: 800, Height: 600}, func(cx *Scope) Node {
		return View{
			TestID:  "anchor",
			Tooltip: Text{Content: "Copy message to clipboard"},
			Children: []Node{
				View{Children: []Node{
					View{Label: "Copy", Role: RoleButton, OnPress: func(PressEvent) {}},
				}},
			},
		}
	})
	tree.Commit()
	anchor := findNodeByTestID(tree.view, "anchor")
	content := anchor.tip.content

	b.Run("TooltipTargets", func(b *testing.B) {
		var sink []*node
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			sink = tooltipTargets(anchor)
		}
		_ = sink
	})

	b.Run("TooltipText", func(b *testing.B) {
		var sink string
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			sink = tooltipText(content)
		}
		_ = sink
	})
}

func TestTooltipUpdateSteadyStateZeroAllocs(t *testing.T) {
	h := newHost(t, Size{Width: 600, Height: 400}, func(cx *Scope) Node {
		children := make([]Node, 16)
		for i := range children {
			children[i] = View{
				TestID:  fmt.Sprintf("tip-%d", i),
				Tooltip: Text{Content: fmt.Sprintf("Perform action %d", i)},
				Children: []Node{
					View{Children: []Node{
						View{Label: fmt.Sprintf("Action %d", i), Role: RoleButton, OnPress: func(PressEvent) {}},
					}},
				},
			}
		}
		return View{Children: children}
	})
	h.tree.rt.checkCommits = false
	h.commit()
	anchor := findNodeByTestID(h.tree.view, "tip-0")
	if anchor == nil || anchor.tip == nil {
		t.Fatal("missing tooltip anchor")
	}

	incAllocs := testing.AllocsPerRun(100, func() {
		h.tree.queueDirtyTooltip(anchor)
		h.tree.updateTooltipDescriptions()
	})
	if incAllocs != 0 {
		t.Fatalf("incremental updateTooltipDescriptions allocated %.1f allocs/run, want 0", incAllocs)
	}

	fullAllocs := testing.AllocsPerRun(100, func() {
		h.tree.tooltipsDirty = true
		h.tree.updateTooltipDescriptions()
	})
	if fullAllocs != 0 {
		t.Fatalf("full-sweep updateTooltipDescriptions allocated %.1f allocs/run, want 0", fullAllocs)
	}

	textAllocs := testing.AllocsPerRun(100, func() {
		_ = tooltipText(anchor.tip.content)
	})
	if textAllocs != 0 {
		t.Fatalf("tooltipText allocated %.1f allocs/run, want 0", textAllocs)
	}
}
