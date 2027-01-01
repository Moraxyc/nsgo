package base

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// box gives a control a size, without which it is no keyboard stop.
var box = core.Style{Width: core.Pt(20), Height: core.Pt(20)}

func TestButtonWithoutActionKeepsItsPressAndFocus(t *testing.T) {
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return Button{TestID: "button", Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}))
	app.Key("Tab")
	if !app.Find("id:button").Focused {
		t.Fatal("a button without an action is not a keyboard stop")
	}
	app.Key("Space")
	app.Press("id:button")
}

// A button keeps the pressed or checked state the app gives it beside its own selected state.
func TestButtonKeepsTheAppsAccessibilityState(t *testing.T) {
	var on *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		on = core.NewSignal(cx, false)
		yes := func() bool { return true }
		return core.View{Children: []core.Node{
			Button{TestID: "toggle", Style: box, Pressed: yes, Selected: on.Get},
			Button{TestID: "radio", Style: box, Role: core.RoleRadio, Checked: yes, Busy: on.Get},
		}}
	})
	for _, v := range []bool{false, true} {
		on.Set(v)
		app.Settle()
		if p := app.Find("id:toggle").Props; !p.Pressed || p.Selected != v {
			t.Errorf("toggle pressed = %v and selected = %v, want true and %v", p.Pressed, p.Selected, v)
		}
		if p := app.Find("id:radio").Props; !p.Checked || p.Role != core.RoleRadio || p.Busy != v {
			t.Errorf("radio checked = %v and busy = %v, want true and %v", p.Checked, p.Busy, v)
		}
	}
}

// Controls hear the focus come in and leave, without a view around each.
func TestControlsHearTheFocusComeInAndLeave(t *testing.T) {
	var log []string
	in := func(id string) func() { return func() { log = append(log, id+" in") } }
	out := func(id string) func() { return func() { log = append(log, id+" out") } }
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{
			Button{Style: box, OnFocusIn: in("button"), OnFocusOut: out("button")},
			Toggle{Style: box, OnFocusIn: in("toggle"), OnFocusOut: out("toggle")},
			MenuButton{Style: box, OnFocusIn: in("menubutton"), OnFocusOut: out("menubutton")},
			Link{Style: box, OnFocusIn: in("link"), OnFocusOut: out("link")},
			Checkbox{Style: box, OnFocusIn: in("checkbox"), OnFocusOut: out("checkbox")},
			Switch{Style: box, OnFocusIn: in("switch"), OnFocusOut: out("switch")},
			HoverCard{OnFocusIn: in("hovercard"), OnFocusOut: out("hovercard"), Trigger: Button{Style: box}},
			Button{Style: box},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	var want []string
	for i, id := range []string{"button", "toggle", "menubutton", "link", "checkbox", "switch", "hovercard", ""} {
		app.Key("Tab")
		app.Settle()
		if i > 0 {
			want = append(want, []string{"button", "toggle", "menubutton", "link", "checkbox", "switch", "hovercard"}[i-1]+" out")
		}
		if id != "" {
			want = append(want, id+" in")
		}
	}
	slices.Sort(want)
	slices.Sort(log)
	if !slices.Equal(log, want) {
		t.Fatalf("heard %q, want %q", log, want)
	}
}

func collectViewIDs(v *nsgotest.View, out map[any]struct{}) {
	out[v.ID] = struct{}{}
	for _, c := range v.Children {
		collectViewIDs(c, out)
	}
}

func TestButtonAndCheckboxTestIDFunc(t *testing.T) {
	var slot *core.Signal[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		slot = core.NewSignal(cx, "a")
		return core.View{Children: []core.Node{
			Button{TestID: "static-btn", Style: box},
			Checkbox{TestID: "static-chk", Style: box},
			Button{TestIDFunc: func() string { return "btn-" + slot.Get() }, Style: box},
			Checkbox{TestIDFunc: func() string { return "chk-" + slot.Get() }, Style: box},
		}}
	})
	if app.Find("id:static-btn").Props.TestID != "static-btn" || app.Find("id:static-chk").Props.TestID != "static-chk" {
		t.Fatal("static TestID changed")
	}
	btnBefore := app.Find("id:btn-a")
	chkBefore := app.Find("id:chk-a")

	slot.Set("b")
	app.Settle()

	if btnAfter := app.Find("id:btn-b"); btnAfter.ID != btnBefore.ID {
		t.Fatalf("Button remounted on TestIDFunc update: %v -> %v", btnBefore.ID, btnAfter.ID)
	}
	if chkAfter := app.Find("id:chk-b"); chkAfter.ID != chkBefore.ID {
		t.Fatalf("Checkbox remounted on TestIDFunc update: %v -> %v", chkBefore.ID, chkAfter.ID)
	}
	if app.Exists("id:btn-a") || app.Exists("id:chk-a") {
		t.Fatal("old TestIDs still present after update")
	}
}

func TestButtonAndCheckboxTestIDFuncInRecycledList(t *testing.T) {
	rowMounts := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.List{
			TestID:        "list",
			Style:         core.Style{Width: core.Pt(240), Height: core.Pt(160)},
			EstimatedSize: 40,
			Count:         func() int { return 30 },
			Key:           func(i int) any { return i },
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				rowMounts++
				return core.View{
					Style: core.Style{Direction: core.Row, Height: core.Pt(40), Gap: 8},
					Children: []core.Node{
						Button{
							TestIDFunc: func() string { return fmt.Sprintf("list-btn-%d", r.Index()) },
							Style:      box,
						},
						Checkbox{
							TestIDFunc: func() string { return fmt.Sprintf("list-chk-%d", r.Index()) },
							Style:      box,
						},
					},
				}
			},
		}
	}, nsgotest.Size(240, 160))

	app.Find("id:list-btn-0")
	app.Find("id:list-chk-0")

	// Scroll once to populate the recycled pool in steady state.
	app.ScrollTo("id:list", core.Point{Y: 200})
	app.Settle()
	steadyMounts := rowMounts
	poolIDs := make(map[any]struct{})
	collectViewIDs(app.Find("id:list"), poolIDs)

	for _, step := range []struct {
		y    core.Points
		item int
	}{
		{y: 600, item: 15},
		{y: 960, item: 24},
	} {
		app.ScrollTo("id:list", core.Point{Y: step.y})
		app.Settle()
		if rowMounts != steadyMounts {
			t.Fatalf("scrolling to Y=%v mounted extra rows: %d (was %d)", step.y, rowMounts, steadyMounts)
		}
		btn := app.Find(fmt.Sprintf("id:list-btn-%d", step.item))
		chk := app.Find(fmt.Sprintf("id:list-chk-%d", step.item))
		if _, ok := poolIDs[btn.ID]; !ok {
			t.Fatalf("item %d button created a new view ID %v outside recycled pool", step.item, btn.ID)
		}
		if _, ok := poolIDs[chk.ID]; !ok {
			t.Fatalf("item %d checkbox created a new view ID %v outside recycled pool", step.item, chk.ID)
		}
	}
}
