package ui

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestSidebar selects an item of a grouped sidebar.
func TestSidebar(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, p := start(t, e, func(cx *core.Scope) core.Node {
			selected := core.NewSignal(cx, "inbox")
			return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
				Sidebar{TestID: "sidebar", Selected: selected.Get, OnSelect: selected.Set, Sections: []SidebarSection{
					{Items: []SidebarItem{{ID: "inbox", Text: "Inbox", Icon: lucide.Bell, TestID: "inbox"}}},
					{Title: "Projects", Items: []SidebarItem{{ID: "web", Text: "Website", Icon: lucide.Globe, TestID: "web"}}},
				}}}}
		})
		if got := app.Find("inbox").Style.Background; got != Alpha(p.Text, 0.1) {
			t.Fatalf("selected row = %x, want the faint text color", got)
		}
		app.Press("web")
		if !app.Find("web").Props.Selected || app.Find("inbox").Props.Selected {
			t.Fatal("pressing Website did not select it alone")
		}
		app.Find("Projects")
		// The rows are buttons in a group, not in a button of their own: the press that takes the keys leaves the list a group.
		if got := app.Find("sidebar").Children[0].Props.Role; got != core.RoleGroup {
			t.Fatalf("the rows' list has role %v, want a group", got)
		}
	})
}

// sidebarSections are an open section, one the app can close, and a third.
func sidebarSections(open func() bool, onOpen func(bool)) []SidebarSection {
	return []SidebarSection{
		{Items: []SidebarItem{{ID: "inbox", Text: "Inbox", Icon: lucide.Bell, TestID: "inbox"}}},
		{Title: "Projects", Collapsible: true, Open: open, OnOpenChange: onOpen, Items: []SidebarItem{
			{ID: "web", Text: "Website", Icon: lucide.Globe, TestID: "web"},
			{ID: "docs", Text: "Docs", Icon: lucide.Globe, TestID: "docs"}}},
		{Title: "Archive", Items: []SidebarItem{{ID: "old", Text: "Old", Icon: lucide.Bell, TestID: "old"}}},
	}
}

// TestSidebarKeysFollowAPress moves the selection with the keys after a
// click, which leaves the focus where it was on desktops.
func TestSidebarKeysFollowAPress(t *testing.T) {
	var selected *core.Signal[string]
	app, _ := start(t, envs()[0].Environment, func(cx *core.Scope) core.Node {
		selected = core.NewSignal(cx, "inbox")
		return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{Selected: selected.Get, OnSelect: selected.Set, Sections: sidebarSections(nil, nil)}}}
	})
	app.Key("down")
	if got := selected.GetUntracked(); got != "inbox" {
		t.Fatalf("the keys moved a sidebar never pressed to %q", got)
	}
	app.Press("inbox")
	for _, want := range []string{"web", "docs", "old", "old"} {
		app.Key("down")
		if got := selected.GetUntracked(); got != want {
			t.Fatalf("down selected %q, want %q", got, want)
		}
	}
	app.Key("up")
	if got := selected.GetUntracked(); got != "docs" {
		t.Fatalf("up selected %q, want docs", got)
	}
	app.Key("home")
	if got := selected.GetUntracked(); got != "inbox" {
		t.Fatalf("home selected %q", got)
	}
	app.Key("end")
	if got := selected.GetUntracked(); got != "old" {
		t.Fatalf("end selected %q", got)
	}
}

// TestSidebarCollapses folds a section by its title and passes over its
// items with the keys, from the items around them and from one inside.
func TestSidebarCollapses(t *testing.T) {
	var selected *core.Signal[string]
	var reported []bool
	app, _ := start(t, envs()[0].Environment, func(cx *core.Scope) core.Node {
		selected = core.NewSignal(cx, "inbox")
		return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{Selected: selected.Get, OnSelect: selected.Set,
				Sections: sidebarSections(nil, func(open bool) { reported = append(reported, open) })}}}
	})
	toggle := "role:button Projects"
	if !app.Find(toggle).Props.Expanded {
		t.Fatal("a section starts collapsed")
	}
	app.Press("inbox")
	app.Press(toggle)
	app.Settle()
	app.FastForward(time.Second)
	if app.Find(toggle).Props.Expanded || app.Exists("web") {
		t.Fatal("the title did not fold its items away")
	}
	app.Key("down")
	if got := selected.GetUntracked(); got != "old" {
		t.Fatalf("down selected %q, past the folded items to old", got)
	}
	app.Key("up")
	if got := selected.GetUntracked(); got != "inbox" {
		t.Fatalf("up selected %q, past the folded items to inbox", got)
	}
	selected.Set("web")
	app.Settle()
	app.Key("down")
	if got := selected.GetUntracked(); got != "old" {
		t.Fatalf("down from a folded item selected %q", got)
	}
	app.Press(toggle)
	app.Settle()
	if !app.Exists("web") || !slices.Equal(reported, []bool{false, true}) {
		t.Fatalf("the title did not open again: %v", reported)
	}
}

// TestSidebarSectionStates starts a section closed, and leaves one the app
// holds to the app.
func TestSidebarSectionStates(t *testing.T) {
	var open *core.Signal[bool]
	app, _ := start(t, envs()[0].Environment, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		sections := sidebarSections(open.Get, nil)
		sections[2].Collapsible, sections[2].DefaultClosed = true, true
		return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{Sidebar{Sections: sections}}}
	})
	if app.Exists("old") {
		t.Fatal("DefaultClosed showed the items")
	}
	app.Press("role:button Projects")
	app.Settle()
	if !app.Exists("web") {
		t.Fatal("a section the app holds closed by itself")
	}
	open.Set(false)
	app.Settle()
	app.FastForward(time.Second)
	if app.Exists("web") {
		t.Fatal("a section did not follow the app")
	}
}

// TestSidebarDuplicateSectionTitles reaches every item of sections sharing
// a title with Up, Down, Home and End, whether they are given or returned.
func TestSidebarDuplicateSectionTitles(t *testing.T) {
	sections := []SidebarSection{
		{Title: "deploy", Items: []SidebarItem{{ID: "a1", Text: "a1", TestID: "a1"}, {ID: "a2", Text: "a2", TestID: "a2"}}},
		{Title: "deploy", Items: []SidebarItem{{ID: "b1", Text: "b1", TestID: "b1"}, {ID: "b2", Text: "b2", TestID: "b2"}}},
		{Title: "deploy", Items: []SidebarItem{{ID: "c1", Text: "c1", TestID: "c1"}, {ID: "c2", Text: "c2", TestID: "c2"}}},
	}
	for _, dynamic := range []bool{false, true} {
		name := "Sections"
		if dynamic {
			name = "SectionsFunc"
		}
		t.Run(name, func(t *testing.T) {
			var selected *core.Signal[string]
			app, _ := start(t, envs()[0].Environment, func(cx *core.Scope) core.Node {
				selected = core.NewSignal(cx, "a1")
				sidebar := Sidebar{Selected: selected.Get, OnSelect: selected.Set}
				if dynamic {
					sidebar.SectionsFunc = func() []SidebarSection { return sections }
				} else {
					sidebar.Sections = sections
				}
				return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{sidebar}}
			})
			app.Press("a1")
			for _, want := range []string{"a2", "b1", "b2", "c1", "c2", "c2"} {
				app.Key("down")
				if got := selected.GetUntracked(); got != want {
					t.Fatalf("down selected %q, want %q", got, want)
				}
			}
			for _, want := range []string{"c1", "b2", "b1", "a2", "a1", "a1"} {
				app.Key("up")
				if got := selected.GetUntracked(); got != want {
					t.Fatalf("up selected %q, want %q", got, want)
				}
			}
			app.Key("end")
			if got := selected.GetUntracked(); got != "c2" {
				t.Fatalf("end selected %q, want c2", got)
			}
			app.Key("home")
			if got := selected.GetUntracked(); got != "a1" {
				t.Fatalf("home selected %q, want a1", got)
			}
		})
	}
}

// TestSidebarSectionKeyStable keeps a unique title's key and open state
// while equal-titled and other sections are added, removed or reordered.
func TestSidebarSectionKeyStable(t *testing.T) {
	type spec struct{ title, id string }
	var sections *core.Signal[[]spec]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		sections = core.NewSignalFunc(cx, []spec{{"deploy", "d1"}, {"Settings", "s1"}, {"deploy", "d2"}}, slices.Equal)
		return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{SectionsFunc: func() []SidebarSection {
				var list []SidebarSection
				for _, sp := range sections.Get() {
					list = append(list, SidebarSection{Title: sp.title, Collapsible: sp.title == "Settings",
						Items: []SidebarItem{{ID: sp.id, Text: sp.id, TestID: sp.id}}})
				}
				return list
			}},
		}}
	})
	title := app.Find("role:button Settings").ID
	app.Press("role:button Settings")
	app.Settle()
	app.FastForward(time.Second)
	if app.Exists("s1") {
		t.Fatal("the unique-titled section did not fold")
	}
	for _, order := range [][]spec{
		{{"deploy", "d1"}, {"deploy", "d2"}, {"Settings", "s1"}, {"deploy", "d3"}},
		{{"Settings", "s1"}, {"deploy", "d1"}},
		{{"deploy", "d2"}, {"Settings", "s1"}, {"deploy", "d1"}, {"deploy", "d4"}},
	} {
		app.Post(func() { sections.Set(order) })
		app.Settle()
		if got := app.Find("role:button Settings").ID; got != title {
			t.Fatalf("sections %v rebuilt the unique title: %v -> %v", order, title, got)
		}
		if app.Exists("s1") {
			t.Fatalf("sections %v opened the folded section", order)
		}
	}
}

// TestSidebarTitleTakesNoRoom keeps a collapsible section where a plain
// one is, and shows its arrow only under the pointer on desktops.
func TestSidebarTitleTakesNoRoom(t *testing.T) {
	sidebar := func(e core.Environment, collapsible bool) *nsgotest.App {
		app, _ := start(t, e, func(*core.Scope) core.Node {
			sections := sidebarSections(nil, nil)
			sections[1].Collapsible, sections[2].Collapsible = collapsible, collapsible
			return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{Sidebar{Sections: sections}}}
		})
		return app
	}
	plain, folding := sidebar(desktopEnv, false), sidebar(desktopEnv, true)
	for _, id := range []string{"inbox", "web", "docs", "old"} {
		if a, b := plain.Find(id).Frame.Origin, folding.Find(id).Frame.Origin; a.X != b.X {
			t.Fatalf("%s sits at %v in a collapsible section, %v in a plain one", id, b, a)
		}
		if a, b := absoluteY(plain.Find(id)), absoluteY(folding.Find(id)); a != b {
			t.Fatalf("%s sits at y %v in a collapsible section, %v in a plain one", id, b, a)
		}
	}
	arrow := func(app *nsgotest.App) float32 {
		return float32(app.Find("role:button Projects").Children[2].Style.Opacity)
	}
	if got := arrow(folding); got != 0 {
		t.Fatalf("the arrow's opacity at rest is %v", got)
	}
	folding.Hover("role:button Projects")
	if got := arrow(folding); got != 1 {
		t.Fatalf("the arrow's opacity under the pointer is %v", got)
	}
	folding.HoverOut()
	if got := arrow(folding); got != 0 {
		t.Fatalf("the arrow's opacity after the pointer left is %v", got)
	}
	if got := arrow(sidebar(phoneEnv, true)); got != 1 {
		t.Fatalf("the arrow's opacity on a touch screen is %v", got)
	}
}

// absoluteY is where v sits in the window.
func absoluteY(v *nsgotest.View) driver.Points {
	y := driver.Points(0)
	for ; v != nil; v = v.Parent {
		y += v.Frame.Origin.Y
	}
	return y
}

// TestSidebarSectionsChange lists items added after the sidebar showed,
// in a section still folded as the user left it, its title the same view
// with its count following, the keys moving through them, and an item's
// Content in place of its text.
func TestSidebarSectionsChange(t *testing.T) {
	var items *core.Signal[[]string]
	var selected *core.Signal[string]
	app, _ := start(t, envs()[0].Environment, func(cx *core.Scope) core.Node {
		items, selected = core.NewSignalFunc(cx, []string{"a"}, slices.Equal), core.NewSignal(cx, "a")
		sections := func() []SidebarSection {
			var list []SidebarItem
			for _, id := range items.Get() {
				list = append(list, SidebarItem{ID: id, Text: id, Content: core.Text{Content: "row " + id, Style: core.Style{FontSize: 13}}, TestID: id})
			}
			return []SidebarSection{{Items: list}, {Title: "Later", Collapsible: true, Items: []SidebarItem{{ID: "z", Text: "z", TestID: "z"}},
				Trailing: core.Text{Content: strconv.Itoa(len(list)), Style: core.Style{FontSize: 11}}}}
		}
		return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{Selected: selected.Get, OnSelect: selected.Set, SectionsFunc: sections}}}
	})
	app.Find("row a")
	app.Press("role:button Later")
	app.Settle()
	app.FastForward(time.Second)
	title := app.Find("role:button Later").ID
	items.Set([]string{"a", "b"})
	app.Settle()
	if !app.Exists("b") || app.Exists("z") {
		t.Fatal("the new item did not show, or the folded section opened again")
	}
	if app.Find("role:button Later").ID != title || !app.Exists("2") {
		t.Fatal("the title was built again, or its count did not follow")
	}
	app.Press("a")
	app.Key("down")
	if got := selected.GetUntracked(); got != "b" {
		t.Fatalf("down selected %q, want the new item", got)
	}
}

// TestSidebarTrailing shows a collapsible title's count at its end until
// the pointer brings the arrow there in its place, the count lingering
// out of sight a moment after it leaves.
func TestSidebarTrailing(t *testing.T) {
	app, _ := start(t, desktopEnv, func(*core.Scope) core.Node {
		sections := sidebarSections(nil, nil)
		sections[1].Trailing = core.Text{Content: "2", Style: core.Style{FontSize: 11}}
		return core.View{Style: core.Style{Width: core.Pt(220), Height: core.Pt(400)}, Children: []core.Node{Sidebar{Sections: sections}}}
	})
	title := app.Find("role:button Projects")
	trailing, arrow := title.Children[1], title.Children[2]
	if trailing.Style.Opacity != 1 || arrow.Style.Opacity != 0 {
		t.Fatalf("at rest the count's opacity is %v and the arrow's %v", trailing.Style.Opacity, arrow.Style.Opacity)
	}
	if end, arrowEnd := trailing.Frame.Origin.X+trailing.Frame.Size.Width-8, title.Frame.Size.Width-8; end != arrowEnd ||
		arrow.Frame.Origin.X+arrow.Frame.Size.Width != arrowEnd {
		t.Fatalf("the count ends at %v and the arrow at %v, want both at %v", end, arrow.Frame.Origin.X+arrow.Frame.Size.Width, arrowEnd)
	}
	// At rest, the count waits to come back and the arrow to go, past a
	// moment's report of the pointer gone; the pointer swaps them at once.
	if trailing.Style.Transition.Delay != sidebarLinger || arrow.Style.Transition.Delay != sidebarLinger {
		t.Fatalf("the count comes back after %v and the arrow goes after %v", trailing.Style.Transition.Delay, arrow.Style.Transition.Delay)
	}
	app.Hover("role:button Projects")
	title = app.Find("role:button Projects")
	if title.Children[1].Style.Opacity != 0 || title.Children[2].Style.Opacity != 1 {
		t.Fatal("the pointer did not swap the count for the arrow")
	}
	if title.Children[1].Style.Transition.Delay != 0 || title.Children[2].Style.Transition.Delay != 0 {
		t.Fatal("the pointer waited to swap the count for the arrow")
	}
}

// TestSidebarTitleHoldsItsArrow keeps a pressed title's arrow, and its
// count away, through the fold, wherever the platform says the pointer is.
func TestSidebarTitleHoldsItsArrow(t *testing.T) {
	app, _ := start(t, desktopEnv, func(*core.Scope) core.Node {
		sections := sidebarSections(nil, nil)
		sections[1].Trailing = core.Text{Content: "2", Style: core.Style{FontSize: 11}}
		return core.View{Style: core.Style{Width: core.Pt(220), Height: core.Pt(400)}, Children: []core.Node{Sidebar{Sections: sections}}}
	})
	app.Press("role:button Projects")
	app.HoverOut()
	title := app.Find("role:button Projects")
	if title.Children[1].Style.Opacity != 0 || title.Children[2].Style.Opacity != 1 {
		t.Fatal("the count came back while the section folded")
	}
	app.FastForward(sidebarHold)
	title = app.Find("role:button Projects")
	if title.Children[1].Style.Opacity != 1 || title.Children[2].Style.Opacity != 0 {
		t.Fatal("the count did not come back after the fold")
	}
}

// TestSidebarItemTextFuncUpdatesInPlace updates an item's visible text and
// accessibility label on its original view.
func TestSidebarItemTextFuncUpdatesInPlace(t *testing.T) {
	var text *core.Signal[string]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		text = core.NewSignal(cx, "Providers (2)")
		return core.View{Style: core.Style{Width: core.Pt(220), Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{Sections: []SidebarSection{{Items: []SidebarItem{
				{ID: "providers", TextFunc: text.Get, TestID: "providers"},
			}}}},
		}}
	})
	rowBefore := app.Find("providers")
	labelBefore := app.Find("text:Providers (2)")
	if rowBefore.Props.Label != "Providers (2)" {
		t.Fatalf("label = %q, want %q", rowBefore.Props.Label, "Providers (2)")
	}
	app.Post(func() { text.Set("Providers (3)") })
	app.Settle()
	rowAfter := app.Find("providers")
	labelAfter := app.Find("text:Providers (3)")
	if rowAfter.ID != rowBefore.ID || rowAfter.Props.Label != "Providers (3)" {
		t.Fatalf("sidebar item remounted or kept stale label: id=%v->%v label=%q", rowBefore.ID, rowAfter.ID, rowAfter.Props.Label)
	}
	if labelAfter.ID != labelBefore.ID {
		t.Fatalf("sidebar item text remounted: id=%v->%v", labelBefore.ID, labelAfter.ID)
	}
}

// TestSidebarItemLabel has a screen reader read what the app says of a row in place of its text, on one line and on two, with fixed sections and with changing ones, and the text without it.
func TestSidebarItemLabel(t *testing.T) {
	for _, dynamic := range []bool{false, true} {
		var unread *core.Signal[int]
		app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
			unread = core.NewSignal(cx, 3)
			count := core.Text{ContentFunc: func() string { return strconv.Itoa(unread.Get()) }}
			sections := []SidebarSection{{Items: []SidebarItem{
				{ID: "inbox", TestID: "inbox", Text: "Inbox", Trailing: count, LabelFunc: func() string { return fmt.Sprintf("Inbox, %d unread", unread.Get()) }},
				{ID: "dns", TestID: "dns", Text: "DNS", Label: "DNS, no permission"},
				{ID: "logs", TestID: "logs", Text: "Logs", Subtitle: "today"},
			}}}
			side := Sidebar{Sections: sections}
			if dynamic {
				side = Sidebar{SectionsFunc: func() []SidebarSection { return sections }}
			}
			return core.View{Style: core.Style{Width: core.Pt(220), Height: core.Pt(400)}, Children: []core.Node{side}}
		})
		expect := func(id, want string) {
			t.Helper()
			if got := app.Find(id).Props.Label; got != want {
				t.Errorf("dynamic %v: %s reads %q, want %q", dynamic, id, got, want)
			}
		}
		expect("inbox", "Inbox, 3 unread")
		expect("dns", "DNS, no permission")
		expect("logs", "Logs")
		if app.Find("text:DNS") == nil {
			t.Error("the label took the text's place")
		}
		app.Post(func() { unread.Set(4) })
		app.Settle()
		expect("inbox", "Inbox, 4 unread")
	}
}

// TestSidebarTwoLineItem verifies two-line SidebarItem layout: line-2 icon
// centered directly under line-1 icon, single-line truncation with unshrunk
// trailing slots, dimmed content while selectable, and no hover fill.
func TestSidebarTwoLineItem(t *testing.T) {
	var selected *core.Signal[string]
	var done *core.Signal[bool]
	app, p := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		selected = core.NewSignal(cx, "t1")
		done = core.NewSignal(cx, true)
		return core.View{Style: core.Style{Width: core.Pt(220), Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{
				Selected: selected.Get,
				OnSelect: selected.Set,
				Sections: []SidebarSection{{
					Title: "Tasks",
					Items: []SidebarItem{
						{
							ID:               "t1",
							TestID:           "t1",
							Icon:             lucide.Folder,
							Text:             "Implement masonry layout and compact two-line row",
							Trailing:         core.View{TestID: "t1-trail", Style: core.Style{Width: core.Pt(24), Height: core.Pt(12)}, Children: []core.Node{core.Text{Content: "2m", Style: core.Style{FontSize: 11, Color: core.ColorTextMuted}}}},
							SubtitleIcon:     lucide.GitBranch,
							Subtitle:         "nsgo-dev/nsgo · heron/add-masonry-two-line-row",
							SubtitleTrailing: core.View{TestID: "t1-sub-trail", Style: core.Style{Width: core.Pt(36), Height: core.Pt(12)}, Children: []core.Node{core.Text{Content: "Open", Style: core.Style{FontSize: 11, Color: core.ColorTextMuted}}}},
						},
						{
							ID:           "t2",
							TestID:       "t2",
							Icon:         lucide.Check,
							Text:         "Finished task",
							SubtitleIcon: lucide.GitBranch,
							Subtitle:     "nsgo-dev/nsgo",
							Dimmed:       done.Get,
						},
					},
				}},
			},
		}}
	})
	row1 := app.Find("t1")
	if row1.Style.Background != Alpha(p.Text, 0.1) {
		t.Fatalf("selected two-line row background = %x, want %x", row1.Style.Background, Alpha(p.Text, 0.1))
	}
	listRow := row1.Children[0]
	line1, line2 := listRow.Children[0], listRow.Children[1]
	slot1, title := line1.Children[0], line1.Children[1]
	slot2, sub := line2.Children[0], line2.Children[1]
	if slot1.Frame.Size.Width != slot2.Frame.Size.Width {
		t.Fatalf("icon column widths differ: line1=%v line2=%v", slot1.Frame.Size.Width, slot2.Frame.Size.Width)
	}
	c1 := absX(slot1.Children[0]) + slot1.Children[0].Frame.Size.Width/2
	c2 := absX(slot2.Children[0]) + slot2.Children[0].Frame.Size.Width/2
	if c1 != c2 {
		t.Fatalf("line-1 icon center X = %v, line-2 icon center X = %v, want equal", c1, c2)
	}
	if absX(title) != absX(sub) {
		t.Fatalf("title X = %v, subtitle X = %v, want equal", absX(title), absX(sub))
	}
	if app.Find("t1-trail").Frame.Size.Width != 24 || app.Find("t1-sub-trail").Frame.Size.Width != 36 {
		t.Fatalf("trailing widths shrank: %v, %v", app.Find("t1-trail").Frame.Size.Width, app.Find("t1-sub-trail").Frame.Size.Width)
	}
	if title.Frame.Size.Height > 22 || sub.Frame.Size.Height > 18 {
		t.Fatalf("texts wrapped: title=%v sub=%v", title.Frame.Size.Height, sub.Frame.Size.Height)
	}
	// Unselected row has no hover fill, fades when Dimmed, and stays selectable.
	app.Hover("t2")
	row2 := app.Find("t2")
	if row2.Style.Background != 0 {
		t.Fatalf("hovered unselected sidebar row background = %x, want 0", row2.Style.Background)
	}
	if row2.Children[0].Style.Opacity >= 1 {
		t.Fatalf("dimmed two-line sidebar item opacity = %v, want < 1", row2.Children[0].Style.Opacity)
	}
	app.Press("t2")
	if selected.GetUntracked() != "t2" || !app.Find("t2").Props.Selected {
		t.Fatal("dimmed two-line sidebar item could not be selected")
	}
	app.Post(func() { done.Set(false) })
	app.Settle()
	if app.Find("t2").Children[0].Style.Opacity != 1 {
		t.Fatalf("undimmed two-line sidebar item opacity = %v, want 1", app.Find("t2").Children[0].Style.Opacity)
	}
}

// TestSidebarReordersKeepItemIdentity keeps mounted row views and child state
// across SectionsFunc reorders while updating text in place and keeping
// keyboard navigation in the new visual order.
func TestSidebarReordersKeepItemIdentity(t *testing.T) {
	type task struct {
		id, title, sub string
		done           bool
	}
	var tasks *core.Signal[[]task]
	var selected *core.Signal[string]
	built := map[string]int{}
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		tasks = core.NewSignalFunc(cx, []task{
			{"a", "Alpha", "branch-a", false},
			{"b", "Beta", "branch-b", false},
			{"c", "Gamma", "branch-c", true},
		}, slices.Equal)
		selected = core.NewSignal(cx, "a")
		return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{
				Selected: selected.Get,
				OnSelect: selected.Set,
				SectionsFunc: func() []SidebarSection {
					list := tasks.Get()
					items := make([]SidebarItem, len(list))
					for i, tk := range list {
						id := tk.id
						isDone := tk.done
						items[i] = SidebarItem{
							ID:           id,
							TestID:       "task-" + id,
							Icon:         lucide.File,
							Text:         tk.title,
							SubtitleIcon: lucide.GitBranch,
							Subtitle:     tk.sub,
							Trailing: core.Func(func(*core.Scope) core.Node {
								built[id]++
								return core.View{TestID: "badge-" + id, Style: core.Style{Width: core.Pt(8), Height: core.Pt(8)}}
							}),
							Dimmed: func() bool { return isDone },
						}
					}
					return []SidebarSection{{Title: "Tasks", Items: items}}
				},
			},
		}}
	})
	idA, idB, idC := app.Find("task-a").ID, app.Find("task-b").ID, app.Find("task-c").ID
	badgeA, badgeB, badgeC := app.Find("badge-a").ID, app.Find("badge-b").ID, app.Find("badge-c").ID
	if !(absoluteY(app.Find("task-a")) < absoluteY(app.Find("task-b")) && absoluteY(app.Find("task-b")) < absoluteY(app.Find("task-c"))) {
		t.Fatal("initial order is not a, b, c")
	}

	// Reorder to [c, a, b], rename a, and toggle done on a & c.
	app.Post(func() {
		tasks.Set([]task{
			{"c", "Gamma", "branch-c", false},
			{"a", "Alpha renamed", "branch-a-2", true},
			{"b", "Beta", "branch-b", false},
		})
	})
	app.Settle()

	if app.Find("task-a").ID != idA || app.Find("task-b").ID != idB || app.Find("task-c").ID != idC {
		t.Fatal("reordering rebuilt sidebar item views instead of moving them by key")
	}
	if app.Find("badge-a").ID != badgeA || app.Find("badge-b").ID != badgeB || app.Find("badge-c").ID != badgeC {
		t.Fatal("reordering rebuilt child views inside kept sidebar items")
	}
	for _, id := range []string{"a", "b", "c"} {
		if built[id] != 1 {
			t.Fatalf("item %q trailing built %d times, want 1", id, built[id])
		}
	}
	if !(absoluteY(app.Find("task-c")) < absoluteY(app.Find("task-a")) && absoluteY(app.Find("task-a")) < absoluteY(app.Find("task-b"))) {
		t.Fatal("reordered layout is not c, a, b")
	}
	app.Find("text:Alpha renamed")
	app.Find("text:branch-a-2")
	if app.Find("task-a").Children[0].Style.Opacity >= 1 || app.Find("task-c").Children[0].Style.Opacity != 1 {
		t.Fatal("Dimmed state did not update in place on kept items")
	}
	// Keyboard navigation follows the new order: c -> a -> b.
	app.Press("task-c")
	app.Key("down")
	if got := selected.GetUntracked(); got != "a" {
		t.Fatalf("down from c selected %q, want a", got)
	}
	app.Key("down")
	if got := selected.GetUntracked(); got != "b" {
		t.Fatalf("down from a selected %q, want b", got)
	}
}

// TestSidebarDynamicTintsAndDuplicateIDs updates IconTint and SubtitleIconTint
// in place on kept items and gives 3+ duplicate IDs distinct keys without
// rebuilding mounted rows on updates.
func TestSidebarDynamicTintsAndDuplicateIDs(t *testing.T) {
	var danger *core.Signal[bool]
	var tick *core.Signal[int]
	app, p := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		colors := ColorsOf(cx)
		danger = core.NewSignal(cx, false)
		tick = core.NewSignal(cx, 0)
		return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{
				SectionsFunc: func() []SidebarSection {
					isDanger := danger.Get()
					suffix := strconv.Itoa(tick.Get())
					tint := colors.Accent
					subTint := colors.Muted
					if isDanger {
						tint = colors.Danger
						subTint = colors.Warn
					}
					return []SidebarSection{{
						Title: "Tasks",
						Items: []SidebarItem{
							{ID: "plain", TestID: "plain", Icon: lucide.Bell, IconTint: tint, Text: "Plain " + suffix},
							{ID: "rich", TestID: "rich", Icon: lucide.Folder, IconTint: tint, Text: "Rich " + suffix, SubtitleIcon: lucide.GitBranch, SubtitleIconTint: subTint, Subtitle: "sub " + suffix},
							{ID: "dup", TestID: "dup-0", Text: "Dup 0 " + suffix},
							{ID: "dup", TestID: "dup-1", Text: "Dup 1 " + suffix},
							{ID: "dup", TestID: "dup-2", Text: "Dup 2 " + suffix},
						},
					}}
				},
			},
		}}
	})
	plainID := app.Find("plain").ID
	richID := app.Find("rich").ID
	dupIDs := [3]driver.NodeID{app.Find("dup-0").ID, app.Find("dup-1").ID, app.Find("dup-2").ID}

	app.Post(func() {
		danger.Set(true)
		tick.Set(1)
	})
	app.Settle()

	plainRow := app.Find("plain")
	richRow := app.Find("rich")
	if plainRow.ID != plainID || richRow.ID != richID {
		t.Fatal("tint update remounted sidebar items")
	}
	if got := canvasStrokes(plainRow.Children[0]); !slices.Contains(got, p.Danger) {
		t.Fatalf("plain IconTint strokes = %v, want Danger %x", got, p.Danger)
	}
	richListRow := richRow.Children[0]
	icon1 := richListRow.Children[0].Children[0].Children[0]
	icon2 := richListRow.Children[1].Children[0].Children[0]
	if got := canvasStrokes(icon1); !slices.Contains(got, p.Danger) {
		t.Fatalf("rich IconTint strokes = %v, want Danger %x", got, p.Danger)
	}
	if got := canvasStrokes(icon2); !slices.Contains(got, p.Warn) {
		t.Fatalf("rich SubtitleIconTint strokes = %v, want Warn %x", got, p.Warn)
	}
	for i, want := range dupIDs {
		if got := app.Find("dup-" + strconv.Itoa(i)).ID; got != want {
			t.Fatalf("duplicate item %d remounted on update: %v -> %v", i, want, got)
		}
	}
}

// TestSidebarRowStyle restyles the rows, the chosen one's fill, weight and color, and gives them a look under the pointer.
func TestSidebarRowStyle(t *testing.T) {
	const chosen, hover, title = core.Color(0xffece9fb), core.Color(0xfff0f0f0), core.Color(0xff4b35d9)
	app, p := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		selected := core.NewSignal(cx, "inbox")
		items := []SidebarItem{{ID: "inbox", Text: "Inbox", TestID: "inbox"}, {ID: "web", Text: "Website", TestID: "web"},
			{ID: "docs", Text: "Docs", Subtitle: "12 pages", TestID: "docs"}}
		style := core.Style{MinHeight: core.Pt(36), Hover: &core.Style{Background: hover}, AriaSelected: &core.Style{Background: chosen, Color: title, FontWeight: Medium}}
		return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{Selected: selected.Get, OnSelect: selected.Set, RowStyle: style, Sections: []SidebarSection{{Items: items}}},
			Sidebar{Selected: selected.Get, Sections: []SidebarSection{{Items: []SidebarItem{{ID: "plain", Text: "Plain", TestID: "plain"}}}}},
		}}
	})
	check := func(id, text string, fill, color core.Color, weight core.FontWeight) {
		t.Helper()
		if got := app.Find(id).Style.Background; got != fill {
			t.Errorf("%s's fill = %x, want %x", id, got, fill)
		}
		if got := app.Find("text:" + text).TextStyle; got.Color != color || got.Font.Weight != weight {
			t.Errorf("%s's text = %x at %v, want %x at %v", id, got.Color, got.Font.Weight, color, weight)
		}
	}
	if got := app.Find("web").Frame.Size.Height; got != 36 {
		t.Errorf("row height = %v, want RowStyle's 36", got)
	}
	check("inbox", "Inbox", chosen, title, Medium)
	check("web", "Website", 0, p.Text, Regular)
	app.Hover("web")
	check("web", "Website", hover, p.Text, Regular)
	app.Hover("inbox")
	check("inbox", "Inbox", chosen, title, Medium)
	app.Hover("plain")
	check("plain", "Plain", 0, p.Text, Regular)
	app.Press("docs")
	check("docs", "Docs", chosen, title, Medium)
	check("inbox", "Inbox", 0, p.Text, Regular)
}

// TestSidebarRingsWhereTheKeysGo rings an item for the keyboard focus while no selected one shows: the first with none selected, the next showing one while the selected one's section is folded, moving as the sections change.
func TestSidebarRingsWhereTheKeysGo(t *testing.T) {
	var selected *core.Signal[string]
	var open, extra *core.Signal[bool]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		selected, open, extra = core.NewSignal(cx, ""), core.NewSignal(cx, true), core.NewSignal(cx, false)
		return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{Selected: selected.Get, OnSelect: selected.Set, SectionsFunc: func() []SidebarSection {
				all := sidebarSections(open.Get, open.Set)
				if extra.Get() {
					all = slices.Insert(all, 0, SidebarSection{Title: "New", Items: []SidebarItem{{ID: "top", Text: "Top", TestID: "top"}}})
				}
				return all
			}},
			Button{Text: "After"},
		}}
	})
	check := func(when, want string) {
		t.Helper()
		for _, id := range []string{"top", "inbox", "web", "docs", "old"} {
			if !app.Exists(id) {
				continue
			}
			if ringed := app.Find(id).Style.Outline.Width != 0; ringed != (id == want) {
				t.Errorf("%s: %s ringed = %v, want the ring on %q", when, id, ringed, want)
			}
		}
	}
	set := func(change func()) {
		app.Post(change)
		app.Settle()
	}
	check("before the focus", "")
	app.Key("tab")
	check("with none selected", "inbox")
	set(func() { extra.Set(true) })
	check("with a section added before", "top")
	set(func() { extra.Set(false) })
	app.Key("down")
	check("after down", "inbox")
	set(func() { selected.Set("web") })
	check("with Website selected", "web")
	set(func() { open.Set(false) })
	check("with its section folded", "old")
	app.Key("down")
	if got := selected.GetUntracked(); got != "old" {
		t.Errorf("down from a folded section selected %q, want the ringed old", got)
	}
	app.Key("tab")
	check("after the focus left", "")
}

// TestSidebarKeysPassASectionNeverOpened moves on from the selected item of a section that has not rendered its items, rather than from the top.
func TestSidebarKeysPassASectionNeverOpened(t *testing.T) {
	var selected *core.Signal[string]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		selected = core.NewSignal(cx, "web")
		sections := sidebarSections(nil, nil)
		sections[1].DefaultClosed = true
		return core.View{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
			Sidebar{Selected: selected.Get, OnSelect: selected.Set, Sections: sections}}}
	})
	app.Key("tab")
	if app.Find("old").Style.Outline.Width == 0 {
		t.Error("the focus rings no item after the folded section")
	}
	app.Key("down")
	if got := selected.GetUntracked(); got != "old" {
		t.Errorf("down selected %q, want old", got)
	}
}

// TestSidebarLabel names the sidebar group for assistive technology and updates in place with LabelFunc without losing focus.
func TestSidebarLabel(t *testing.T) {
	t.Run("static", func(t *testing.T) {
		app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
			selected := core.NewSignal(cx, "a")
			return core.View{Style: core.Style{Height: core.Pt(300)}, Children: []core.Node{
				Sidebar{
					TestID:   "sidebar",
					Label:    "Navigation",
					Selected: selected.Get,
					OnSelect: selected.Set,
					Sections: []SidebarSection{{Items: []SidebarItem{{ID: "a", Text: "Alpha"}}}},
				},
			}}
		})
		group := app.Find("role:group Navigation")
		if group.ID != app.Find("id:sidebar").Children[0].ID {
			t.Fatalf("role:group Navigation resolved to %v, want sidebar group %v", group.ID, app.Find("id:sidebar").Children[0].ID)
		}
	})
	t.Run("reactive", func(t *testing.T) {
		var label *core.Signal[string]
		app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
			label = core.NewSignal(cx, "Folders")
			selected := core.NewSignal(cx, "a")
			return core.View{Style: core.Style{Height: core.Pt(300)}, Children: []core.Node{
				Sidebar{
					TestID:    "sidebar",
					Label:     "Ignored",
					LabelFunc: label.Get,
					Selected:  selected.Get,
					OnSelect:  selected.Set,
					Sections:  []SidebarSection{{Items: []SidebarItem{{ID: "a", Text: "Alpha"}}}},
				},
			}}
		})
		before := app.Find("role:group Folders")
		app.Key("tab")
		if !app.Find("id:sidebar").Children[0].Focused {
			t.Fatal("tab did not focus the sidebar group")
		}
		app.Post(func() { label.Set("Dossiers") })
		app.Settle()
		after := app.Find("role:group Dossiers")
		if after.ID != before.ID || !after.Focused {
			t.Fatalf("LabelFunc update remounted or lost focus: id=%v->%v focused=%v", before.ID, after.ID, after.Focused)
		}
	})
}
