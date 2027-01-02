package base_test

import (
	"bytes"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A dialog with an ending part stays until its transition is over, and comes back from where it is when opened again.
func TestDialogGoesThroughItsMotion(t *testing.T) {
	var open *core.Signal[bool]
	closed := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		return base.Dialog{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, OnClose: func() { closed++ },
			Animation: core.ModalNone, BackdropStyle: core.Style{Background: core.RGBA(0, 0.3)}, BackdropTestID: "backdrop",
			BackdropEndingStyle: core.Style{Opacity: core.Alpha(0)}, TestID: "dialog",
			PopupStyle:  core.Style{Width: core.Pt(100), Height: core.Pt(100), Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
			EndingStyle: core.Style{Opacity: core.Alpha(0)},
			Children:    []core.Node{core.Text{Content: "inside"}}}
	})
	app.Settle()
	open.Set(false)
	app.Settle()
	if got := app.Find("id:dialog").Style.Opacity; got != 0 || app.Find("id:backdrop").Style.Opacity != 0 {
		t.Fatalf("dialog opacity = %v as it goes", got)
	}
	if closed != 0 {
		t.Fatal("OnClose ran before the dialog had gone")
	}
	open.Set(true)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if !app.Exists("id:dialog") || closed != 0 {
		t.Fatal("opened again as it went, the dialog left")
	}
	open.Set(false)
	app.Advance(100 * time.Millisecond)
	if !app.Exists("id:dialog") {
		t.Fatal("the dialog left before its transition ended")
	}
	app.Advance(150 * time.Millisecond)
	if app.Exists("id:dialog") || closed != 1 {
		t.Fatalf("after its transition: shown %v, %d closes", app.Exists("id:dialog"), closed)
	}
}

func TestSheetSlidesInAndReportsAfterItsMotion(t *testing.T) {
	var log []string
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return base.Sheet{Open: open.Get, CloseOnSwipe: true, TestID: "sheet",
			OnOpenChange:  func(o bool, r base.Reason) { log = append(log, r.String()); open.Set(o) },
			OnOpen:        func() { log = append(log, "open") },
			OnClose:       func() { log = append(log, "close") },
			OnCancel:      func() { log = append(log, "cancel") },
			BackdropStyle: core.Style{Background: core.RGBA(0, 0.3)},
			PopupStyle:    core.Style{Height: core.Pt(300)},
			Children:      []core.Node{core.Text{Content: "inside"}}}
	})
	open.Set(true)
	app.Settle()
	panel := app.Find("id:sheet")
	if got := panel.Animated.TranslateY; got != 300 {
		t.Errorf("the panel starts %v below its place, want its height", got)
	}
	if len(log) != 0 {
		t.Errorf("log = %q before the motion ended", log)
	}
	app.Advance(300 * time.Millisecond)
	if got := app.Find("id:sheet").Animated.TranslateY; got != 0 {
		t.Errorf("the panel is %v below its place after coming in", got)
	}
	if backdrop := app.Find("id:sheet").Parent.Children[0]; backdrop.Animated.Opacity != 1 {
		t.Errorf("the backdrop's opacity is %v", backdrop.Animated.Opacity)
	}
	if !slices.Equal(log, []string{"open"}) {
		t.Errorf("log = %q, want open once in", log)
	}
	// A short drag comes back; a long one closes it.
	app.Pan("id:sheet", core.Point{Y: 20}, core.Point{Y: 50})
	app.Advance(300 * time.Millisecond)
	if !app.Exists("text:inside") || len(log) != 1 {
		t.Fatalf("a short drag: log %q", log)
	}
	app.Pan("id:sheet", core.Point{Y: 60}, core.Point{Y: 120})
	if want := []string{"open", "cancel", "swipe"}; !slices.Equal(log, want) {
		t.Errorf("log = %q, want %q", log, want)
	}
	if !app.Exists("text:inside") {
		t.Error("the sheet left before its motion out")
	}
	app.Advance(250 * time.Millisecond)
	if app.Exists("text:inside") || log[len(log)-1] != "close" {
		t.Errorf("after the motion: log %q", log)
	}
}

func TestMenusArePopupsOnEveryDeviceUnlessPresentedAsSheets(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Menu{Trigger: core.Text{Content: "More"}, Label: "More", Children: []core.Node{
			base.MenuItem{Label: "Copy", Children: []core.Node{core.Text{Content: "Copy"}}},
			base.Submenu{Label: "Share", Trigger: core.Text{Content: "Share"}, Back: core.Text{Content: "‹ Back"},
				Children: []core.Node{base.MenuItem{Label: "Mail", Children: []core.Node{core.Text{Content: "Mail"}}}}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.Press("label:More")
	app.Advance(300 * time.Millisecond)
	app.Press("label:Share")
	app.Advance(300 * time.Millisecond)
	if !app.Exists("text:Copy") || !app.Exists("text:Mail") || app.Exists("text:‹ Back") {
		t.Error("a phone's menu is no popup whose submenu cascades")
	}
}

func TestMenusPresentedAsSheetsShowLevels(t *testing.T) {
	var picked string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		item := func(label string) core.Node {
			return base.MenuItem{Label: label, OnSelect: func() { picked = label },
				Children: []core.Node{core.Text{Content: label}}}
		}
		return base.Menu{Trigger: core.Text{Content: "More"}, Label: "More", TestID: "menu", Presentation: base.PresentSheet,
			Children: []core.Node{
				item("Copy"),
				base.Submenu{Label: "Share", Trigger: core.Text{Content: "Share"},
					Back: core.Text{Content: "‹ Back"}, Children: []core.Node{item("Mail")}},
			}}
	})
	app.Press("label:More")
	app.Advance(300 * time.Millisecond)
	if app.Exists("text:Mail") || !app.Exists("text:Copy") {
		t.Fatal("the sheet shows more than its first level")
	}
	app.Press("label:Share")
	if app.Exists("text:Copy") || !app.Exists("text:Mail") || !app.Exists("text:‹ Back") {
		t.Fatal("the submenu does not show in place of its menu's items")
	}
	app.Back()
	if !app.Exists("text:Copy") || app.Exists("text:Mail") {
		t.Fatal("back did not return a level")
	}
	app.Press("label:Share")
	app.Press("text:‹ Back")
	app.Press("label:Share")
	app.Press("label:Mail")
	app.Advance(250 * time.Millisecond)
	if picked != "Mail" || app.Exists("text:Copy") {
		t.Errorf("picked %q, menu still shown %v", picked, app.Exists("text:Copy"))
	}
}

// A pointer's position holds fractions, and an overlay off the pixel grid
// blurs its edges.
func TestOverlaysSitOnWholePoints(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.Overlay{AnchorBounds: func() core.Bounds { return core.Bounds{Origin: core.Point{X: 40.33, Y: 60.67}} },
			Placement: core.PlaceBottom, Align: core.AlignStart,
			Children: []core.Node{core.View{TestID: "panel", Style: core.Style{Width: core.Pt(90), Height: core.Pt(70)}}}}
	}, nsgotest.Size(360, 300))
	var at core.Point
	for v := app.Find("id:panel"); v != nil; v = v.Parent {
		at.X += v.Frame.Origin.X
		at.Y += v.Frame.Origin.Y
	}
	if want := (core.Point{X: 40, Y: 61}); at != want {
		t.Errorf("the overlay is at %v, want %v", at, want)
	}
}

func TestContextMenusOpenAtThePointerOrAfterAHold(t *testing.T) {
	var reasons []string
	menu := func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			base.ContextMenu{TestID: "area", Style: core.Style{Height: core.Pt(200)},
				OnOpenChange: func(_ bool, r base.Reason) { reasons = append(reasons, r.String()) },
				PopupStyle:   core.Style{Width: core.Pt(80)},
				Children:     []core.Node{base.MenuItem{Label: "Inspect", TestID: "inspect", Style: core.Style{Height: core.Pt(20)}}}},
		}}
	}
	app := startDesktop(t, menu)
	app.RightClick("id:area")
	popup := app.Find("role:menu")
	if got := popup.Frame.Origin; got.Y != 100 {
		t.Errorf("popup at %v, want below the pointer at the area's middle", got)
	}

	phone := nsgotest.Start(t, menu)
	reasons = nil
	phone.Drag("id:area")
	phone.Advance(time.Second)
	if phone.Exists("label:Inspect") || len(reasons) != 0 {
		t.Fatalf("a tap opened the menu: %v", reasons)
	}
	// A finger moving away is no hold.
	phone.Drag("id:area", core.Point{Y: 30})
	phone.Advance(time.Second)
	if len(reasons) != 0 {
		t.Fatalf("a drag opened the menu: %v", reasons)
	}
}

func TestPopoversOnTouchScreensTakeThePressOutside(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Popover{Trigger: core.Text{Content: "Pop"}, Label: "Pop", DefaultOpen: true,
			Children: []core.Node{core.Text{Content: "inside"}}}
	})
	root := app.Find("label:Pop").Parent
	backdrop := root.Children[1]
	if backdrop.Frame != root.Frame || len(backdrop.Children) != 1 {
		t.Fatalf("the backdrop covers %v of %v", backdrop.Frame, root.Frame)
	}
	if backdrop.Children[0].Events == 0 {
		t.Error("the backdrop takes no presses")
	}
}

func TestDesktopPopupsComeInAndGoThroughTheirPhases(t *testing.T) {
	var log []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Popover{Trigger: core.Text{Content: "Pop"}, Label: "Pop",
			OnOpen: func() { log = append(log, "open") }, OnClose: func() { log = append(log, "close") },
			PopupClass: "transition-opacity duration-200", StartingClass: "opacity-0", EndingClass: "opacity-0",
			Children: []core.Node{core.Text{Content: "inside"}}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}), nsgotest.ManualFrames())
	opacity := func() float32 { return app.Find("text:inside").Parent.Style.Opacity }
	app.Press("label:Pop")
	if got := opacity(); got != 0 {
		t.Errorf("the popup starts at opacity %v", got)
	}
	app.Advance(60 * time.Millisecond)
	if got := opacity(); got != 1 || !slices.Equal(log, []string{"open"}) {
		t.Errorf("past its first frame: opacity %v, log %q", got, log)
	}
	app.Press("label:Pop")
	if got := opacity(); got != 0 || len(log) != 1 {
		t.Errorf("closing: opacity %v, log %q", got, log)
	}
	app.Advance(199 * time.Millisecond)
	if !app.Exists("text:inside") {
		t.Fatal("the popup left before its transition ended")
	}
	app.Advance(time.Millisecond)
	if app.Exists("text:inside") || !slices.Equal(log, []string{"open", "close"}) {
		t.Errorf("after its transition: log %q", log)
	}
	// Opened again on its way out, it stays.
	app.Press("label:Pop")
	app.Advance(60 * time.Millisecond)
	app.Press("label:Pop")
	app.Advance(100 * time.Millisecond)
	app.Press("label:Pop")
	app.Advance(time.Second)
	if !app.Exists("text:inside") || opacity() != 1 {
		t.Error("a popup opened again on its way out left")
	}
}

func TestDesktopPopupsGoAtOnceWithReducedMotion(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Menu{Trigger: core.Text{Content: "More"}, Label: "More",
			PopupClass: "transition-opacity duration-200", StartingClass: "opacity-0", EndingClass: "opacity-0",
			Children: []core.Node{base.MenuItem{Label: "Copy", Children: []core.Node{core.Text{Content: "Copy"}}}}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, ReduceMotion: true}))
	app.Press("label:More")
	if got := app.Find("text:Copy").Parent.Parent.Style.Opacity; got != 1 {
		t.Errorf("the menu starts at opacity %v", got)
	}
	app.Press("label:Copy")
	if app.Exists("text:Copy") {
		t.Error("the menu stayed to go")
	}
}

func TestViewTooltipsShowOnHoverOnDesktops(t *testing.T) {
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(40)}, Children: []core.Node{
			core.View{TestID: "target", Style: core.Style{Width: core.Pt(50), Height: core.Pt(20)},
				Tooltip: core.Text{Content: "a hint", TestID: "hint"}},
		}}
	})
	app.Hover("id:target")
	if app.Exists("id:hint") {
		t.Fatal("the tooltip showed at once")
	}
	app.Advance(600 * time.Millisecond)
	hint := app.Find("id:hint")
	if pe := hint.Parent.Props.PointerEvents; pe != core.PointerEventsNone {
		t.Errorf("the tooltip takes the pointer (%v)", pe)
	}
	if hint.Parent.Frame.Origin.Y+hint.Parent.Frame.Size.Height > 40 {
		t.Errorf("the tooltip at %v is not above its view", hint.Parent.Frame)
	}
	app.HoverOut()
	if app.Exists("id:hint") {
		t.Error("the tooltip stayed after the pointer left")
	}
}

func TestAlertDialogsPresentAsActionSheets(t *testing.T) {
	var chosen = "unset"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Button{Label: "Share", Style: core.Style{Height: core.Pt(20)}, OnPress: func(core.PressEvent) {
			base.ShowAlertDialog(cx, base.AlertDialog{Title: "Share", Presentation: base.AlertPresentActionSheet,
				Actions: []core.AlertAction{{Label: "Save"}, {Label: "Cancel", Role: core.AlertCancel}}},
				func(label string) { chosen = label })
		}}
	})
	app.Press("label:Share")
	if a := app.Alerts(); len(a) != 1 || !a[0].Sheet || !a[0].Cancelable {
		t.Fatalf("alerts %+v, want a cancelable action sheet", a)
	}
	app.Answer(-1)
	if chosen != "" {
		t.Errorf("a dismissal chose %q", chosen)
	}
}

func TestAlertDialogsAskForText(t *testing.T) {
	input := &core.AlertInput{Value: "Trip", SelectAll: true}
	var chosen, name string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Button{Label: "Rename", Style: core.Style{Height: core.Pt(20)}, OnPress: func(core.PressEvent) {
			base.ShowAlertDialog(cx, base.AlertDialog{Title: "Rename", Input: input,
				Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Save"}}},
				func(label string) { chosen, name = label, input.Value })
		}}
	})
	app.Press("label:Rename")
	if a := app.Alerts(); len(a) != 1 || a[0].Input == nil || a[0].Input.Value != "Trip" || !a[0].Input.SelectAll {
		t.Fatalf("alerts %+v, want one with the field", a)
	}
	app.AnswerInput("Holiday", 1)
	if chosen != "Save" || name != "Holiday" {
		t.Fatalf("done got %q with %q, want Save with Holiday", chosen, name)
	}
	app.Press("label:Rename")
	app.Answer(0)
	if chosen != "Cancel" || name != "Holiday" {
		t.Fatalf("done got %q with %q, want Cancel with the field's text kept", chosen, name)
	}
}

// A press on a dialog's blank space stays in it, off the backdrop under it.
func TestDialogKeepsPressesOffItsBackdrop(t *testing.T) {
	var reasons []base.Reason
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Dialog{Open: func() bool { return true }, OnOpenChange: func(_ bool, r base.Reason) { reasons = append(reasons, r) },
			BackdropStyle: core.Style{Background: core.RGB(0)}, BackdropTestID: "backdrop", PopupStyle: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, TestID: "dialog"}
	}, nsgotest.Size(400, 300))
	app.Press("id:dialog")
	if len(reasons) != 0 {
		t.Fatalf("the press closed the dialog: %v", reasons)
	}
	app.Press("id:backdrop")
	if len(reasons) != 1 || reasons[0] != base.ReasonBackdropPress {
		t.Fatalf("reasons = %v", reasons)
	}
}

// items of a list as a phone or a desktop shows them.
func fruit() []base.SelectItem {
	return []base.SelectItem{{Value: "apple", Title: "Apple"}, {Value: "pear", Title: "Pear", Disabled: true}, {Value: "plum", Title: "Plum"}}
}

// A desktop's select opens on its keys, moves past disabled items, chooses
// with Return and gives the keyboard back to its trigger.
func TestSelectKeysOnADesktop(t *testing.T) {
	var value *string
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Select{Items: fruit, OnChange: func(v *string) { value = v }, TestID: "root", Label: "Fruit", ItemClass: "focus:h-[40px]",
			Trigger: core.Text{Content: "Trigger"}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
	app.Key("Tab")
	app.Key("down")
	if !app.Exists("text:Plum") {
		t.Fatal("Down did not open the list")
	}
	app.Key("down")
	app.Key("enter")
	if value == nil || *value != "plum" {
		t.Fatalf("value = %v, want plum, past the disabled pear", value)
	}
	if app.Exists("text:Plum") {
		t.Fatal("Return left the list open")
	}
}

func TestSelectPopupPlacementWithSelectedItem(t *testing.T) {
	for _, tc := range []struct {
		name      string
		placement core.Placement
	}{
		{"default", core.PlaceDefault},
		{"bottom", core.PlaceBottom},
		{"top", core.PlaceTop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const offset = 6
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Padding: core.All(120), AlignItems: core.AlignStart}, Children: []core.Node{
					base.Select{Items: fruit, DefaultValue: "plum", TestID: "select",
						Placement: tc.placement, Offset: offset,
						Trigger:   core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)}},
						ItemStyle: core.Style{Height: core.Pt(30)}},
				}}
			}, nsgotest.Size(400, 400))
			app.Press("id:select")

			trigger := app.Find("id:select").Bounds()
			popup := app.Find("role:listbox").Parent.Bounds()
			selected := app.Find("role:option Plum")
			if !selected.Props.Selected {
				t.Fatal("Plum is no longer selected")
			}
			row := selected.Bounds()
			switch tc.placement {
			case core.PlaceDefault:
				if row.Origin.Y+row.Size.Height/2 != trigger.Origin.Y+trigger.Size.Height/2 {
					t.Fatalf("selected row %v is not centered on trigger %v", row, trigger)
				}
			case core.PlaceBottom:
				if popup.Origin.Y != trigger.Origin.Y+trigger.Size.Height+offset {
					t.Fatalf("popup %v is not below trigger %v with offset %d", popup, trigger, offset)
				}
			case core.PlaceTop:
				if popup.Origin.Y+popup.Size.Height != trigger.Origin.Y-offset {
					t.Fatalf("popup %v is not above trigger %v with offset %d", popup, trigger, offset)
				}
			}
		})
	}
}

// A menu's trigger joins the toolbar around it, and with one of the bar's
// menus open the pointer over another moves there.
func TestMenusInAToolbar(t *testing.T) {
	item := func(text string) []core.Node {
		return []core.Node{base.MenuItem{Label: text, Children: []core.Node{core.Text{Content: text}}}}
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Toolbar{Children: []core.Node{
			base.Menu{Label: "File", Trigger: core.Text{Content: "FileMenu"}, Children: item("Open")},
			base.Menu{Label: "Edit", Trigger: core.Text{Content: "EditMenu"}, Children: item("Copy")},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
	app.Press("label:File")
	if !app.Exists("text:Open") {
		t.Fatal("the menu did not open")
	}
	app.Hover("label:Edit")
	app.Settle()
	if app.Exists("text:Open") || !app.Exists("text:Copy") {
		t.Fatal("the pointer over the other trigger did not move the menu there")
	}
}

func commandApp(t *testing.T, c base.Command) *nsgotest.App {
	t.Helper()
	c.Label = "Commands"
	c.SearchLabel = "Search"
	c.Style = core.Style{Height: core.Pt(300)}
	return nsgotest.Start(t, func(*core.Scope) core.Node { return c })
}

// Arrow keys reach every row, and show the start of rows taller than the
// list, as they move past them.
func TestCommandKeysRevealRowsTallerThanTheList(t *testing.T) {
	var items []base.CommandItem
	for i := range 8 {
		items = append(items, base.CommandItem{ID: string(rune('a' + i)), Label: "Item " + string(rune('A'+i))})
	}
	app := commandApp(t, base.Command{AutoFocus: true,
		Items: func() []base.CommandItem { return items },
		RenderItem: func(e base.CommandEntry) core.Node {
			h := core.Points(40)
			if e.ID == "c" || e.ID == "d" {
				h = 600
			}
			return core.View{Style: core.Style{Height: core.Pt(h)}, Children: []core.Node{core.Text{Content: e.Label}}}
		}})
	list := app.Find("role:listbox").Bounds()
	for i := 1; i < len(items); i++ {
		app.Key("down")
		row := app.Find("role:option " + items[i].Label).Bounds()
		top, bottom := row.Origin.Y, row.Origin.Y+row.Size.Height
		if top < list.Origin.Y-1 || top > list.Origin.Y+list.Size.Height-1 {
			t.Fatalf("%s starts at %v, out of the list %v", items[i].Label, top, list)
		}
		if row.Size.Height < list.Size.Height && bottom > list.Origin.Y+list.Size.Height+1 {
			t.Fatalf("%s ends at %v, past the list %v", items[i].Label, bottom, list)
		}
	}
}

func TestCommandFilterNoFilterAndKeepsTheFieldWhileComposing(t *testing.T) {
	var ran []string
	var queries []string
	app := commandApp(t, base.Command{
		Items: func() []base.CommandItem {
			return []base.CommandItem{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}}
		},
		Filter: func(items []base.CommandItem, query string) []base.CommandItem {
			queries = append(queries, query)
			return items[1:]
		},
		OnSelect: func(id string) { ran = append(ran, id) }, AutoFocus: true,
	})
	if app.Exists("role:option Alpha") || !app.Exists("role:option Beta") {
		t.Fatal("Filter did not decide what shows")
	}
	app.Type("label:Search", "x")
	if queries[len(queries)-1] != "x" {
		t.Fatalf("Filter heard %v", queries)
	}
	app.Key("Enter")
	if !slices.Equal(ran, []string{"b"}) {
		t.Fatalf("ran %v", ran)
	}
	app.Compose("label:Search", "ni")
	app.Key("Escape")
	if app.Find("label:Search").Text != "x" {
		t.Fatal("Escape cleared the query under a composition")
	}
	app.Compose("label:Search", "")
	app.Key("Escape")
	if app.Find("label:Search").Text != "" {
		t.Fatal("Escape after the composition kept the query")
	}
}

func TestCommandExpandsOnSearch(t *testing.T) {
	ran := ""
	app := commandApp(t, base.Command{ExpandOnSearch: true, AutoFocus: true, Empty: core.Text{Content: "Nothing"}, OnSelect: func(id string) { ran = id },
		Items: func() []base.CommandItem { return []base.CommandItem{{ID: "a", Label: "Alpha"}} }})
	if app.Exists("role:option Alpha") || app.Exists("text:Nothing") {
		t.Fatal("rows before a query")
	}
	app.Type("label:Search", "  ")
	app.Key("Enter")
	if app.Exists("role:option Alpha") || ran != "" {
		t.Fatal("spaces are no query")
	}
	app.Type("label:Search", "al")
	if !app.Exists("role:option Alpha") {
		t.Fatal("no rows with a query")
	}
	app.Key("Enter")
	if ran != "a" {
		t.Fatalf("ran %q", ran)
	}
}

func TestCommandPendingAndError(t *testing.T) {
	var loading *core.Signal[bool]
	var failure *core.Signal[string]
	ran := ""
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		loading, failure = core.NewSignal(cx, false), core.NewSignal(cx, "")
		return base.Command{SearchLabel: "Search", AutoFocus: true, Loading: loading.Get, Error: failure.Get, OnSelect: func(id string) { ran = id },
			Pending: core.Text{Content: "Wait"}, Empty: core.Text{Content: "Nothing"},
			RenderError: func(message string) core.Node { return core.Text{Content: message} }, Style: core.Style{Height: core.Pt(300)},
			Items: func() []base.CommandItem { return []base.CommandItem{{ID: "a", Label: "Alpha"}} }}
	})
	loading.Set(true)
	app.Settle()
	if app.Exists("role:option Alpha") || !app.Exists("text:Wait") || app.Exists("text:Nothing") {
		t.Fatal("Pending does not replace the rows")
	}
	app.Key("Enter")
	if ran != "" {
		t.Fatal("chose while pending")
	}
	failure.Set("Offline")
	app.Settle()
	if !app.Exists("text:Offline") || app.Exists("text:Wait") {
		t.Fatal("the error does not win")
	}
	loading.Set(false)
	failure.Set("")
	app.Settle()
	if !app.Exists("role:option Alpha") {
		t.Fatal("the rows did not come back")
	}
}

func TestCommandSearchFieldTextFuncs(t *testing.T) {
	var placeholder, searchLabel *core.Signal[string]
	ran := ""
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		placeholder = core.NewSignal(cx, "Search commands…")
		searchLabel = core.NewSignal(cx, "Search commands")
		return base.Command{
			Label:           "Commands",
			PlaceholderFunc: placeholder.Get,
			SearchLabelFunc: searchLabel.Get,
			AutoFocus:       true,
			Style:           core.Style{Height: core.Pt(300)},
			OnSelect:        func(id string) { ran = id },
			Items: func() []base.CommandItem {
				return []base.CommandItem{{ID: "a", Label: "Alpha"}, {ID: "g", Label: "Gamma"}}
			},
		}
	})
	app.Type("role:textbox", "a")
	app.Key("down")
	before := app.Find("role:textbox")
	if before.Input.Placeholder != "Search commands…" || before.Props.Label != "Search commands" {
		t.Fatalf("initial placeholder=%q label=%q", before.Input.Placeholder, before.Props.Label)
	}
	app.Post(func() {
		placeholder.Set("Search files…")
		searchLabel.Set("Search files")
	})
	app.Settle()
	after := app.Find("role:textbox")
	if after.ID != before.ID || !after.Focused || after.Text != "a" || after.Input.Placeholder != "Search files…" || after.Props.Label != "Search files" {
		t.Fatalf("after update: id=%v/%v focus=%v text=%q placeholder=%q label=%q", after.ID, before.ID, after.Focused, after.Text, after.Input.Placeholder, after.Props.Label)
	}
	app.Key("enter")
	if ran != "g" {
		t.Fatalf("highlight did not survive update: ran %q, want g", ran)
	}
	app.Post(func() {
		placeholder.Set("")
		searchLabel.Set("")
	})
	app.Settle()
	fallback := app.Find("role:textbox")
	if fallback.ID != before.ID || fallback.Input.Placeholder != "" || fallback.Props.Label != "Commands" {
		t.Fatalf("after clearing funcs: id=%v/%v placeholder=%q label=%q", fallback.ID, before.ID, fallback.Input.Placeholder, fallback.Props.Label)
	}
}

func TestCommandInputSource(t *testing.T) {
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		return core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
			return base.Command{SearchLabel: "Search", AutoFocus: true, InputSource: "abc", Items: func() []base.CommandItem { return nil }}
		}}
	})
	if app.InputSource != "abc" {
		t.Fatalf("selected %q", app.InputSource)
	}
	open.Set(false)
	app.Settle()
	if app.InputSource != "" {
		t.Fatalf("left %q", app.InputSource)
	}
}

// A palette kept mounted selects its input source each time its field
// takes the focus, and restores it each time the field loses it.
func TestKeptCommandSelectsItsInputSourceEachFocus(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			base.Command{SearchLabel: "Search", TestID: "palette", InputSource: "abc", Items: func() []base.CommandItem { return nil }},
			core.Input{TestID: "other"},
		}}
	})
	for range 2 {
		app.Focus("id:palette")
		if app.InputSource != "abc" {
			t.Fatalf("focused, selected %q", app.InputSource)
		}
		app.Focus("id:other")
		if app.InputSource != "" {
			t.Fatalf("blurred, left %q", app.InputSource)
		}
	}
}

type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestCommandRowPoolsKindsAndUpdatesInPlace(t *testing.T) {
	var buf syncLogBuffer
	oldOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(oldOut)

	var items []base.CommandItem
	for i := range 50 {
		title := fmt.Sprintf("Cmd %02d", i)
		items = append(items, base.CommandItem{
			ID:          title,
			Label:       title,
			Description: fmt.Sprintf("Desc %02d", i),
			Group:       fmt.Sprintf("Sec %d", i%3),
		})
	}
	built := 0
	app := commandApp(t, base.Command{
		Items: func() []base.CommandItem { return items },
		Row: func(cx *core.Scope, row base.CommandRow) core.Node {
			built++
			return core.View{
				Children: []core.Node{
					core.Text{ContentFunc: func() string { return row.Entry().Label }},
					core.Text{ContentFunc: func() string { return row.Entry().Description }},
				},
			}
		},
	})
	app.Settle()
	initial := built
	if initial == 0 {
		t.Fatal("Row builder was never called")
	}
	app.Type("label:Search", "4")
	app.Settle()
	app.Type("label:Search", "7")
	app.Settle()
	app.Find("text:Cmd 47")
	app.Find("text:Desc 47")
	app.Find("text:Sec 2")
	if built > initial {
		t.Fatalf("filtering built %d rows (initial %d), expected recycled cells", built, initial)
	}
	if out := buf.String(); strings.Contains(out, "List.RowType") || strings.Contains(out, "while reusing") {
		t.Fatalf("base.Command triggered List reuse-churn warning:\n%s", out)
	}
}

// A row is one element for assistive technology, so what its second line says is the element's description, which follows the item as the row is reused.
func TestCommandRowsAreDescribed(t *testing.T) {
	app := commandApp(t, base.Command{Items: func() []base.CommandItem {
		return []base.CommandItem{{ID: "1", Label: "example.com", Description: "Website"}, {ID: "2", Label: "example.com", Description: "Worker route"}, {ID: "3", Label: "acme"}}
	}})
	rows := func() (out []string) {
		for _, n := range app.Query("role:option") {
			out = append(out, n.Props.Label+": "+n.Props.Description)
		}
		return
	}
	if got, want := rows(), []string{"example.com: Website", "example.com: Worker route", "acme: "}; !slices.Equal(got, want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
	app.Type("label:Search", "acme")
	app.Settle()
	if got, want := rows(), []string{"acme: "}; !slices.Equal(got, want) {
		t.Fatalf("rows after a query = %q, want %q", got, want)
	}
}

// The keyboard moving the focus onto a view shows its tooltip at once,
// until the focus leaves or Escape is pressed; a press that focuses it
// leaves it to the pointer.
func TestTooltipsShowForTheKeyboardsFocus(t *testing.T) {
	var reasons []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(40), Gap: 8}, Children: []core.Node{
			base.Button{Label: "Plain", TestID: "plain", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)},
				Tooltip: core.Text{Content: "plain hint"}},
			base.Tooltip{TestID: "trigger",
				OnOpenChange: func(open bool, r base.Reason) { reasons = append(reasons, fmt.Sprint(open, ":", r)) },
				Trigger:      base.Button{Label: "Styled", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)}},
				Children:     []core.Node{core.Text{Content: "styled hint"}}},
			base.Button{Label: "Next", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)}},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
	app.Key("tab")
	if !app.Exists("text:plain hint") {
		t.Fatal("Tab onto a view showed no tooltip\n" + app.Dump())
	}
	app.Key("tab")
	if app.Exists("text:plain hint") || !app.Exists("text:styled hint") {
		t.Fatal("the focus moving on did not move the tooltip")
	}
	app.Key("escape")
	if app.Exists("text:styled hint") {
		t.Fatal("Escape left the tooltip")
	}
	app.Key("tab")
	if app.Exists("text:styled hint") {
		t.Fatal("the focus leaving showed it again")
	}
	// A press focusing the trigger shows nothing, and the pointer's rest
	// shows it, which its leave hides.
	app.Press("label:Plain")
	app.Advance(time.Second)
	if app.Exists("text:plain hint") {
		t.Fatal("a press's focus showed the tooltip")
	}
	app.Hover("label:Styled")
	app.Advance(600 * time.Millisecond)
	app.HoverOut()
	if app.Exists("text:styled hint") {
		t.Fatal("the pointer leaving kept the tooltip")
	}
	want := []string{"true:focus", "false:cancel", "true:hover", "false:hover"}
	if !slices.Equal(reasons, want) {
		t.Errorf("reasons %v, want %v", reasons, want)
	}
}

// OnOpen comes once the popup's content is there, so its Focus moves the
// keyboard focus in.
func TestPopoverOnOpenFocusesItsContent(t *testing.T) {
	field := new(core.Ref)
	var log []string
	var open *core.Signal[bool]
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return base.Popover{Label: "More", Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
			OnOpen:   func() { log = append(log, "open"); field.Focus() },
			OnClose:  func() { log = append(log, "close") },
			Trigger:  core.Text{Content: "More"},
			Children: []core.Node{core.Input{Ref: field, TestID: "field", Style: core.Style{Width: core.Pt(80), Height: core.Pt(20)}}}}
	})
	app.Press("label:More")
	if !app.Find("id:field").Focused {
		t.Fatalf("OnOpen's Focus did not reach the content (%v)", log)
	}
	// Opened and closed in one turn, it reports neither.
	open.Set(false)
	app.Settle()
	open.Set(true)
	open.Set(false)
	app.Settle()
	if !slices.Equal(log, []string{"open", "close"}) {
		t.Errorf("log %v", log)
	}
}

// Escape closes a controlled menu the app opened itself, each time.
func TestEscapeClosesAMenuTheAppOpened(t *testing.T) {
	var open *core.Signal[bool]
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{Children: []core.Node{
			base.Button{Label: "Open", OnPress: func(core.PressEvent) { open.Set(true) }, Style: core.Style{Height: core.Pt(20)}},
			base.Menu{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, Label: "Menu",
				Trigger:  core.Text{Content: "Menu"},
				Children: []core.Node{base.MenuItem{Label: "Copy", Children: []core.Node{core.Text{Content: "Copy"}}}}},
		}}
	})
	for round := range 3 {
		app.Press("label:Open")
		if !app.Exists("text:Copy") {
			t.Fatalf("round %d: the menu did not open", round)
		}
		app.Key("escape")
		if app.Exists("text:Copy") {
			t.Fatalf("round %d: Escape left the menu open", round)
		}
	}
}

// The focus inside a popover goes back to its trigger as it starts to
// close, before its exit ends; a press outside leaves it where it went.
func TestPopoverGivesTheFocusBackAsItCloses(t *testing.T) {
	field := new(core.Ref)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			base.Popover{Label: "More", TestID: "trigger", OnOpen: func() { field.Focus() },
				EndingStyle: core.Style{Opacity: core.Alpha(0)},
				PopupStyle:  core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
				Trigger:     core.Text{Content: "More"},
				Children:    []core.Node{core.Input{Ref: field, TestID: "field", Style: core.Style{Width: core.Pt(80), Height: core.Pt(20)}}}},
			base.Button{Label: "Other", TestID: "other", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)}},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())
	app.Key("tab")
	app.Key("enter")
	if !app.Find("id:field").Focused {
		t.Fatal("the popover's OnOpen did not focus its field")
	}
	app.Key("escape")
	if !app.Exists("id:field") {
		t.Fatal("the popover left before its exit")
	}
	if !app.Find("id:trigger").Focused {
		t.Fatal("the focus did not go back to the trigger as the popover started to close")
	}
	app.Advance(time.Second)
	app.Key("enter")
	if !app.Find("id:field").Focused {
		t.Fatal("Return on the trigger did not open it again")
	}
	app.Press("id:other")
	if app.Find("id:trigger").Focused {
		t.Error("a press outside took the focus back to the trigger")
	}
}

// Without an exit the popover and the focus in it go at once, and the trigger still gets the focus.
func TestPopoverWithoutAnExitGivesTheFocusBack(t *testing.T) {
	app := startKeyboard(t, func(cx *core.Scope) core.Node {
		return base.Popover{TestID: "trigger", Trigger: core.Text{Content: "More"}, Children: []core.Node{
			base.Button{TestID: "inside", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(80), Height: core.Pt(20)}}}}
	})
	app.Focus("id:trigger")
	app.Key("enter")
	app.Focus("id:inside")
	app.Key("escape")
	if app.Exists("id:inside") || !app.Find("id:trigger").Focused {
		t.Fatalf("Escape left the popover or the focus off its trigger\n%s", app.Dump())
	}
}

// A popover's content follows its trigger in the Tab order, before what
// comes after the trigger.
func TestPopoverContentFollowsItsTriggerInTheTabOrder(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			base.Popover{Label: "More", TestID: "trigger", DefaultOpen: true, Trigger: core.Text{Content: "More"},
				Children: []core.Node{base.Button{Label: "Inside", TestID: "inside", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(60), Height: core.Pt(20)}}}},
			base.Button{Label: "After", TestID: "after", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(20)}},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
	var order []string
	for range 3 {
		app.Key("tab")
		for _, id := range []string{"trigger", "inside", "after"} {
			if app.Find("id:" + id).Focused {
				order = append(order, id)
			}
		}
	}
	if want := []string{"trigger", "inside", "after"}; !slices.Equal(order, want) {
		t.Errorf("Tab went %v, want %v", order, want)
	}
}

// A dialog shadows the page's keys: Space and Escape do not reach the page while it shows, Escape closes it, its own bindings and an OverModals one fire, and the page's come back once it closes.
func TestDialogShadowsThePagesKeys(t *testing.T) {
	var open *core.Signal[bool]
	var log []string
	add := func(s string) func() { return func() { log = append(log, s) } }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		cx.OnKey("space", add("page space"))
		cx.OnKey("escape", add("page escape"))
		cx.OnKeyWith("f1", core.KeyOptions{OverModals: true}, add("help"))
		return core.View{Children: []core.Node{
			core.Text{Content: "Page"},
			base.Dialog{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, Label: "Settings", Children: []core.Node{
				core.Func(func(cx *core.Scope) core.Node {
					cx.OnKey("enter", add("dialog enter"))
					return core.Text{Content: "In the dialog", TestID: "dialog-text"}
				}),
			}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}))
	app.Find("id:dialog-text")
	app.Key("space")
	app.Key("enter")
	app.Key("f1")
	app.Key("escape")
	app.Settle()
	if want := []string{"dialog enter", "help"}; !slices.Equal(log, want) || open.Get() {
		t.Fatalf("with the dialog: log = %q, open %v; want %q and closed", log, open.Get(), want)
	}
	log = nil
	app.Key("space")
	app.Key("escape")
	if want := []string{"page space", "page escape"}; !slices.Equal(log, want) {
		t.Fatalf("after the dialog: log = %q, want %q", log, want)
	}
}

// A sheet's StartingStyle shows while it comes in, and its EndingStyle while it goes.
func TestSheetStartingAndEndingStyles(t *testing.T) {
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return base.Sheet{Open: open.Get, TestID: "sheet", OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
			PopupStyle:    core.Style{Height: core.Pt(300)},
			StartingStyle: core.Style{Opacity: core.Alpha(0.25)},
			EndingStyle:   core.Style{Opacity: core.Alpha(0.5)},
			Children:      []core.Node{core.Text{Content: "inside"}}}
	})
	open.Set(true)
	app.Settle()
	if got := app.Find("id:sheet").Style.Opacity; got != 0.25 {
		t.Errorf("coming in, the panel's opacity is %v, want the starting style's", got)
	}
	app.Advance(300 * time.Millisecond)
	if got := app.Find("id:sheet").Style.Opacity; got != 1 {
		t.Errorf("in place, the panel's opacity is %v, want its own", got)
	}
	open.Set(false)
	app.Settle()
	if got := app.Find("id:sheet").Style.Opacity; got != 0.5 {
		t.Errorf("going, the panel's opacity is %v, want the ending style's", got)
	}
}

// A popup comes in from its StartingStyle even when what Open reads changes before its first frame: the wait for that frame outlives the change.
func TestPopupEntersWhenOpenIsReadAgainBeforeItsFirstFrame(t *testing.T) {
	for name, change := range map[string]func(app *nsgotest.App, open *core.Signal[bool], other *core.Signal[int]){
		"what Open reads changes": func(_ *nsgotest.App, _ *core.Signal[bool], other *core.Signal[int]) { other.Set(1) },
		"it closes and opens again": func(app *nsgotest.App, open *core.Signal[bool], _ *core.Signal[int]) {
			open.Set(false)
			app.Settle()
			open.Set(true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var open *core.Signal[bool]
			var other *core.Signal[int]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				open, other = core.NewSignal(cx, false), core.NewSignal(cx, 0)
				return base.Dialog{TestID: "dialog", Open: func() bool { return open.Get() && other.Get() >= 0 }, Children: []core.Node{core.Text{Content: "inside"}},
					PopupStyle:    core.Style{Transition: core.Transition{Duration: 100 * time.Millisecond}},
					StartingStyle: core.Style{Opacity: core.Alpha(0.25)}, EndingStyle: core.Style{Opacity: core.Alpha(0.5)}}
			}, nsgotest.ManualFrames())
			open.Set(true)
			app.Settle()
			if got := app.Find("id:dialog").Style.Opacity; got != 0.25 {
				t.Fatalf("before its first frame, the popup's opacity is %v, want the starting style's", got)
			}
			change(app, open, other)
			app.Settle()
			app.Advance(300 * time.Millisecond)
			if got := app.Find("id:dialog").Style.Opacity; got != 1 {
				t.Errorf("past its first frame, the popup's opacity is %v, want its own", got)
			}
		})
	}
}

// TestDialogOnOpenAndOnCloseFollowPlatformReports checks that base.Dialog's OnOpen and OnClose follow EventModalShown and EventModalDismissed from the platform rather than a component-side animation timer.
func TestDialogOnOpenAndOnCloseFollowPlatformReports(t *testing.T) {
	var open *core.Signal[bool]
	var log []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return base.Dialog{
			Open:         open.Get,
			Animation:    core.ModalSlide,
			Presentation: core.ModalPageSheet,
			OnOpenChange: func(o bool, r base.Reason) { log = append(log, r.String()); open.Set(o) },
			OnOpen:       func() { log = append(log, "open") },
			OnClose:      func() { log = append(log, "close") },
			TestID:       "dialog",
			Children:     []core.Node{core.Text{Content: "inside"}},
		}
	}, nsgotest.ManualFrames())

	// Slide entrance takes 300 ms: OnOpen waits for the platform's EventModalShown.
	open.Set(true)
	app.Settle()
	app.Advance(200 * time.Millisecond)
	if len(log) != 0 {
		t.Fatalf("OnOpen fired before slide entrance ended: %v", log)
	}
	app.Advance(100 * time.Millisecond)
	if !slices.Equal(log, []string{"open"}) {
		t.Fatalf("after slide entrance: log = %v, want [open]", log)
	}

	// Closing removes the modal; OnClose follows EventModalDismissed once.
	open.Set(false)
	app.Settle()
	if !slices.Equal(log, []string{"open", "close"}) {
		t.Fatalf("after close: log = %v, want [open close]", log)
	}

	// Closing before the entrance completes cancels EventModalShown and still reports OnClose once on dismissal.
	log = nil
	open.Set(true)
	app.Settle()
	app.Advance(100 * time.Millisecond)
	open.Set(false)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if !slices.Equal(log, []string{"close"}) {
		t.Fatalf("closed mid-entrance: log = %v, want [close]", log)
	}

	// Swipe-away on an iOS sheet reports swipe and OnClose once.
	log = nil
	open.Set(true)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	app.SwipeClose("id:dialog")
	if !slices.Equal(log, []string{"open", "swipe", "close"}) {
		t.Fatalf("after swipe: log = %v, want [open swipe close]", log)
	}

	// Reduced motion turns ModalSlide into ModalFade (200 ms) on the backend, so OnOpen follows the backend's 200 ms presentation report.
	log = nil
	app.SetEnvironment(core.Environment{ReduceMotion: true})
	open.Set(true)
	app.Settle()
	app.Advance(150 * time.Millisecond)
	if len(log) != 0 {
		t.Fatalf("reduced motion OnOpen fired early: %v", log)
	}
	app.Advance(50 * time.Millisecond)
	if !slices.Equal(log, []string{"open"}) {
		t.Fatalf("reduced motion OnOpen at 200ms: log = %v, want [open]", log)
	}
}

// A combobox tells screen readers how many items match once typing pauses.
func TestComboboxAnnouncesHowManyMatch(t *testing.T) {
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Combobox{Items: fruit, Label: "Fruit"}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS, ScreenReader: true}))
	app.Type("label:Fruit", "pl")
	app.Advance(time.Second)
	if n := len(app.Announced); n == 0 || app.Announced[n-1] != "2 results" {
		t.Fatalf("announced %q", app.Announced)
	}
}

// A disabled popover's trigger takes no input and opens nothing on a
// press, and still shows its tooltip.
func TestDisabledPopoverStaysClosed(t *testing.T) {
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, AlignItems: core.AlignStart, Padding: core.All(40)}, Children: []core.Node{
			base.Popover{TestID: "pop", Trigger: core.Text{Content: "Pop"}, Disabled: func() bool { return true },
				Tooltip: core.Text{Content: "Not yet"}, Children: []core.Node{core.Text{Content: "inside"}}},
		}}
	})
	if app.Enabled("id:pop") {
		t.Fatal("the disabled trigger takes input")
	}
	app.MouseDown("id:pop", core.MouseButtonLeft)
	app.MouseUp("id:pop", core.MouseButtonLeft)
	if app.Exists("text:inside") {
		t.Fatal("a press on the disabled trigger opened it")
	}
	app.Hover("id:pop")
	app.Advance(700 * time.Millisecond)
	app.Find("text:Not yet")
}

// A submenu with a Key is the same submenu when the row holding it renders again: open, it stays open, on a desktop and in a sheet (#3362).
func TestKeyedSubmenuStaysOpenWhenItsRowRendersAgain(t *testing.T) {
	for _, sheet := range []bool{false, true} {
		t.Run(fmt.Sprintf("sheet=%v", sheet), func(t *testing.T) {
			var label *core.Signal[string]
			var picked string
			app := startDesktop(t, func(cx *core.Scope) core.Node {
				label = core.NewSignalFunc(cx, "Mode", func(string, string) bool { return false })
				presentation := base.PresentPopup
				if sheet {
					presentation = base.PresentSheet
				}
				return base.Menu{Trigger: core.Text{Content: "Config"}, Label: "Config", Presentation: presentation, Children: []core.Node{
					core.Dynamic(func(cx *core.Scope) core.Node {
						text := label.Get()
						return base.Submenu{Key: "mode", Label: text, Trigger: core.Text{Content: text}, Children: []core.Node{
							base.MenuItem{Label: "Plan", OnSelect: func() { picked = "Plan" }, Children: []core.Node{core.Text{Content: "Plan"}}},
						}}
					}),
				}}
			})
			app.Press("label:Config")
			app.Advance(300 * time.Millisecond)
			app.Press("label:Mode")
			app.Advance(300 * time.Millisecond)
			if !app.Exists("label:Plan") {
				t.Fatal("the submenu did not open")
			}
			label.Set("Mode")
			app.Advance(300 * time.Millisecond)
			if !app.Exists("label:Plan") {
				t.Fatal("rendered again with the same text, the submenu closed")
			}
			label.Set("Mode: fast")
			app.Advance(300 * time.Millisecond)
			if !app.Exists("label:Plan") {
				t.Fatal("rendered again with new text, the submenu closed")
			}
			app.Press("label:Plan")
			if picked != "Plan" {
				t.Errorf("picked %q after the row rendered again, want Plan", picked)
			}
		})
	}
}

// A desktop dropdown (Select, Combobox, DatePicker) goes through its
// StartingStyle and EndingStyle via popupMotion, and skips both under
// ReduceMotion.
func TestDesktopDropdownGoesThroughItsMotion(t *testing.T) {
	var log []string
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Select{Items: fruit, Label: "Fruit", Trigger: core.Text{Content: "Trigger"},
			OnOpen:        func() { log = append(log, "open") },
			OnClose:       func() { log = append(log, "close") },
			PopupClass:    "transition-opacity duration-200",
			StartingStyle: core.Style{Opacity: core.Alpha(0)},
			EndingStyle:   core.Style{Opacity: core.Alpha(0)}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())
	overlay := func() *nsgotest.View {
		for v := app.Find("text:Apple"); v != nil; v = v.Parent {
			if v.Style.Transition.Duration > 0 {
				return v
			}
		}
		t.Fatal("dropdown overlay with transition not found")
		return nil
	}
	app.Press("label:Fruit")
	if got := overlay().Style.Opacity; got != 0 {
		t.Errorf("dropdown starts at opacity %v, want 0", got)
	}
	app.Advance(60 * time.Millisecond)
	if got := overlay().Style.Opacity; got != 1 || !slices.Equal(log, []string{"open"}) {
		t.Errorf("past first frame: opacity %v, log %q", got, log)
	}
	app.Key("escape")
	if got := overlay().Style.Opacity; got != 0 || len(log) != 1 {
		t.Errorf("closing: opacity %v, log %q", got, log)
	}
	app.Advance(199 * time.Millisecond)
	if !app.Exists("text:Apple") {
		t.Fatal("dropdown left before its exit transition ended")
	}
	app.Advance(time.Millisecond)
	if app.Exists("text:Apple") || !slices.Equal(log, []string{"open", "close"}) {
		t.Errorf("after transition: exists=%v, log=%q", app.Exists("text:Apple"), log)
	}

	still := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Select{Items: fruit, Label: "Fruit", Trigger: core.Text{Content: "Trigger"},
			PopupClass:    "transition-opacity duration-200",
			StartingStyle: core.Style{Opacity: core.Alpha(0)},
			EndingStyle:   core.Style{Opacity: core.Alpha(0)}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS, ReduceMotion: true}))
	still.Press("label:Fruit")
	still.Key("escape")
	if still.Exists("text:Apple") {
		t.Error("dropdown stayed mounted under ReduceMotion")
	}
}

func TestSelectFocusReturnDoesNotStealAndWorksWithHardwareKeyboard(t *testing.T) {
	fruit := func() []base.SelectItem {
		return []base.SelectItem{
			{Value: "apple", Title: "Apple"},
			{Value: "banana", Title: "Banana"},
		}
	}

	t.Run("OnChange moving focus keeps focus after exit motion", func(t *testing.T) {
		nextField := new(core.Ref)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				base.Select{
					Items:       fruit,
					Label:       "Fruit",
					TestID:      "select",
					Trigger:     core.Text{Content: "Pick"},
					Searchable:  func() bool { return true },
					SearchLabel: "Filter",
					PopupStyle:  core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle: core.Style{Opacity: core.Alpha(0)},
					OnChange:    func(*string) { nextField.Focus() },
					Style:       core.Style{Width: core.Pt(140), Height: core.Pt(28)},
				},
				core.Input{Ref: nextField, TestID: "next", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Press("id:select")
		if !app.Find("label:Filter").Focused {
			t.Fatal("search field did not take focus on open")
		}
		app.Press("text:Apple")
		if !app.Find("id:next").Focused {
			t.Fatal("next field lost focus when close started")
		}
		app.Advance(time.Second)
		if !app.Find("id:next").Focused {
			t.Fatal("Select stole focus back from next field after exit motion finished")
		}
	})

	t.Run("controlled close while another view holds focus leaves focus there", func(t *testing.T) {
		var open *core.Signal[bool]
		other := new(core.Ref)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return core.View{Children: []core.Node{
				base.Select{
					Items:        fruit,
					Open:         open.Get,
					OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					Label:        "Fruit",
					TestID:       "select",
					Trigger:      core.Text{Content: "Pick"},
					Searchable:   func() bool { return true },
					SearchLabel:  "Filter",
					PopupStyle:   core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle:  core.Style{Opacity: core.Alpha(0)},
					Style:        core.Style{Width: core.Pt(140), Height: core.Pt(28)},
				},
				core.Input{Ref: other, TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Focus("id:other")
		if !app.Find("id:other").Focused {
			t.Fatal("other input did not take focus")
		}
		app.Post(func() { open.Set(false) })
		app.Settle()
		app.Advance(time.Second)
		if !app.Find("id:other").Focused {
			t.Fatal("closing controlled Select stole focus from other input")
		}
	})

	t.Run("Escape on non-desktop idiom with hardware keyboard returns focus before exit ends", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return base.Select{
				Items:       fruit,
				Label:       "Fruit",
				TestID:      "select",
				Trigger:     core.Text{Content: "Pick"},
				Searchable:  func() bool { return true },
				SearchLabel: "Filter",
				PopupStyle:  core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
				EndingStyle: core.Style{Opacity: core.Alpha(0)},
				Style:       core.Style{Width: core.Pt(140), Height: core.Pt(28)},
			}
		}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet, HardwareKeyboard: true}), nsgotest.ManualFrames())

		app.Press("id:select")
		if !app.Find("label:Filter").Focused {
			t.Fatal("search field did not take focus on open")
		}
		app.Key("escape")
		if !app.Exists("label:Filter") {
			t.Fatal("popup unmounted before exit transition finished")
		}
		if !app.Find("id:select").Focused {
			t.Fatal("Escape did not return focus to trigger before exit motion finished")
		}
		app.Advance(time.Second)
		if !app.Find("id:select").Focused {
			t.Fatal("trigger lost focus after exit motion finished")
		}
	})
}

func TestComboboxFocusReturnAndHardwareKeyboard(t *testing.T) {
	fruit := func() []base.SelectItem {
		return []base.SelectItem{
			{Value: "apple", Title: "Apple"},
			{Value: "banana", Title: "Banana"},
		}
	}

	t.Run("OnChange moving focus keeps focus after exit motion", func(t *testing.T) {
		nextField := new(core.Ref)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				base.Combobox{
					Items:       fruit,
					Label:       "Fruit",
					DefaultOpen: true,
					PopupStyle:  core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle: core.Style{Opacity: core.Alpha(0)},
					OnChange:    func([]string) { nextField.Focus() },
					Style:       core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{Ref: nextField, TestID: "next", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Press("text:Apple")
		if !app.Find("id:next").Focused {
			t.Fatal("next field did not keep focus as Combobox closed")
		}
		app.Advance(time.Second)
		if !app.Find("id:next").Focused {
			t.Fatal("Combobox stole focus back from next field after exit motion")
		}
	})

	t.Run("controlled close while another view holds focus leaves focus there", func(t *testing.T) {
		var open *core.Signal[bool]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return core.View{Children: []core.Node{
				base.Combobox{
					Items:        fruit,
					Label:        "Fruit",
					Open:         open.Get,
					OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					PopupStyle:   core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle:  core.Style{Opacity: core.Alpha(0)},
					Style:        core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Focus("id:other")
		app.Post(func() { open.Set(false) })
		app.Settle()
		app.Advance(time.Second)
		if !app.Find("id:other").Focused {
			t.Fatal("closing controlled Combobox stole focus from other input")
		}
	})

	t.Run("non-desktop idiom with hardware keyboard does not open on focus and trigger focuses field", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			env  core.Environment
		}{
			{"iPad with hardware keyboard", core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet, HardwareKeyboard: true}},
			{"iOS on Mac idiom", core.Environment{OS: core.OSIOS, Idiom: core.IdiomMac}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					return core.View{Children: []core.Node{
						base.Combobox{
							Items:         fruit,
							Label:         "Fruit",
							TriggerButton: core.Text{Content: "v", TestID: "combo-trigger"},
							Style:         core.Style{Width: core.Pt(160), Height: core.Pt(28)},
						},
						core.Input{TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
					}}
				}, nsgotest.Environment(tc.env))

				app.Focus("label:Fruit")
				if !app.Find("label:Fruit").Focused {
					t.Fatal("focusing Combobox input did not focus it")
				}
				if app.Exists("text:Apple") {
					t.Fatal("focusing Combobox opened its list with a hardware keyboard")
				}

				app.Focus("id:other")
				app.Press("id:combo-trigger")
				if !app.Find("label:Fruit").Focused {
					t.Fatal("pressing Combobox trigger button did not focus the input with a hardware keyboard")
				}
			})
		}

		// Without a hardware keyboard, focusing opens the list and trigger leaves focus alone.
		touchApp := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				base.Combobox{
					Items:         fruit,
					Label:         "Fruit",
					TriggerButton: core.Text{Content: "v", TestID: "combo-trigger"},
					Style:         core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet}))
		touchApp.Focus("label:Fruit")
		if !touchApp.Exists("text:Apple") {
			t.Fatal("focusing Combobox without a hardware keyboard did not open its list")
		}
		touchApp.Focus("id:other")
		touchApp.Press("id:combo-trigger")
		if touchApp.Find("label:Fruit").Focused {
			t.Fatal("pressing Combobox trigger without a hardware keyboard unexpectedly focused the input")
		}
	})
}

func TestDatePickerFocusReturnDoesNotSteal(t *testing.T) {
	day := base.NewDate(2026, 6, 15, base.TimeOfDay{})

	t.Run("OnChange moving focus keeps focus after exit motion", func(t *testing.T) {
		nextField := new(core.Ref)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				base.DatePicker{
					DefaultValue: base.DateValue{Start: day},
					DefaultOpen:  true,
					Label:        "Date",
					TestID:       "picker",
					Trigger:      core.Text{Content: "2026-06-15"},
					PopupStyle:   core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle:  core.Style{Opacity: core.Alpha(0)},
					OnChange:     func(base.DateValue) { nextField.Focus() },
					Style:        core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{Ref: nextField, TestID: "next", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Press("text:16")
		if !app.Find("id:next").Focused {
			t.Fatal("next field did not keep focus as DatePicker closed")
		}
		app.Advance(time.Second)
		if !app.Find("id:next").Focused {
			t.Fatal("DatePicker stole focus back from next field after exit motion")
		}
	})

	t.Run("controlled close while another view holds focus leaves focus there", func(t *testing.T) {
		var open *core.Signal[bool]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return core.View{Children: []core.Node{
				base.DatePicker{
					DefaultValue: base.DateValue{Start: day},
					Open:         open.Get,
					OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					Label:        "Date",
					TestID:       "picker",
					Trigger:      core.Text{Content: "2026-06-15"},
					PopupStyle:   core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity}},
					EndingStyle:  core.Style{Opacity: core.Alpha(0)},
					Style:        core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				},
				core.Input{TestID: "other", Style: core.Style{Width: core.Pt(120), Height: core.Pt(28)}},
			}}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}), nsgotest.ManualFrames())

		app.Focus("id:other")
		app.Post(func() { open.Set(false) })
		app.Settle()
		app.Advance(time.Second)
		if !app.Find("id:other").Focused {
			t.Fatal("closing controlled DatePicker stole focus from other input")
		}
	})
}

func TestSelectPopupGrowsPastNarrowTrigger(t *testing.T) {
	items := func() []base.SelectItem {
		return []base.SelectItem{
			{Value: "low", Title: "低"},
			{Value: "default", Title: "Default"},
			{Value: "long", Title: "A noticeably longer option title for testing"},
		}
	}

	t.Run("grows to fit long option and clamps to viewport", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Padding: core.All(16), AlignItems: core.AlignStart}, Children: []core.Node{
				base.Select{
					TestID:       "sel",
					Items:        items,
					DefaultValue: "low",
					Margin:       8,
					Style:        core.Style{Width: core.FitContent},
					PopupStyle:   core.Style{Padding: core.All(4)},
					ItemStyle:    core.Style{Padding: core.Symmetric(0, 8), Height: core.Pt(26)},
					Trigger:      core.Text{Content: "低", MaxLines: 1},
				},
			}}
		}, nsgotest.Size(400, 300))

		trigger := app.Find("id:sel").Bounds()
		app.Press("id:sel")
		popup := app.Find("role:listbox").Parent.Bounds()
		if popup.Size.Width <= trigger.Size.Width {
			t.Fatalf("popup width %v did not grow past narrow trigger width %v", popup.Size.Width, trigger.Size.Width)
		}
		if popup.Origin.X < 8 || popup.Origin.X+popup.Size.Width > 392 {
			t.Fatalf("popup %v exceeded viewport margin [8, 392]", popup)
		}
	})

	t.Run("clamps very long options to viewport width", func(t *testing.T) {
		huge := func() []base.SelectItem {
			return []base.SelectItem{
				{Value: "a", Title: "Off"},
				{Value: "b", Title: "An extremely long option title that would definitely overflow a narrow 240pt viewport window if unclamped"},
			}
		}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Padding: core.All(16), AlignItems: core.AlignStart}, Children: []core.Node{
				base.Select{
					TestID:       "sel",
					Items:        huge,
					DefaultValue: "a",
					Margin:       8,
					Style:        core.Style{Width: core.FitContent},
					PopupStyle:   core.Style{Padding: core.All(4)},
					ItemStyle:    core.Style{Height: core.Pt(26)},
					Trigger:      core.Text{Content: "Off", MaxLines: 1},
				},
			}}
		}, nsgotest.Size(240, 300))

		app.Press("id:sel")
		popup := app.Find("role:listbox").Parent.Bounds()
		if popup.Size.Width > 224 {
			t.Fatalf("popup width %v exceeded viewport available width 224", popup.Size.Width)
		}
		if popup.Origin.X < 8 || popup.Origin.X+popup.Size.Width > 232 {
			t.Fatalf("popup %v overflowed viewport margin [8, 232]", popup)
		}
	})

	t.Run("keeps MinWidth >= triggerWidth for wide trigger", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Padding: core.All(16), AlignItems: core.AlignStart}, Children: []core.Node{
				base.Select{
					TestID: "sel",
					Items: func() []base.SelectItem {
						return []base.SelectItem{{Value: "a", Title: "Off"}, {Value: "b", Title: "On"}}
					},
					DefaultValue: "a",
					Margin:       8,
					PopupStyle:   core.Style{MinWidth: core.Pt(100), Padding: core.All(4)},
					Trigger:      core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(30)}},
				},
			}}
		}, nsgotest.Size(400, 300))

		app.Press("id:sel")
		popup := app.Find("role:listbox").Parent.Bounds()
		if popup.Size.Width < 240 {
			t.Fatalf("popup width %v is narrower than trigger width 240", popup.Size.Width)
		}
	})

	t.Run("respects right-edge clamping and AlignEnd", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			placement core.Placement
			align     core.Align
		}{
			{"cover-start-near-right-edge", core.PlaceDefault, core.AlignStart},
			{"cover-end-near-right-edge", core.PlaceDefault, core.AlignEnd},
			{"bottom-end-near-right-edge", core.PlaceBottom, core.AlignEnd},
		} {
			t.Run(tc.name, func(t *testing.T) {
				shortItems := func() []base.SelectItem {
					return []base.SelectItem{{Value: "low", Title: "低"}, {Value: "default", Title: "Default"}}
				}
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					return core.View{Style: core.Style{Width: core.Pt(360), Height: core.Pt(300), AlignItems: core.AlignEnd, Padding: core.Edges{Top: 100, Right: 20}}, Children: []core.Node{
						base.Select{
							TestID:       "sel",
							Items:        shortItems,
							DefaultValue: "low",
							Placement:    tc.placement,
							Align:        tc.align,
							Margin:       8,
							PopupStyle:   core.Style{MinWidth: core.Pt(200), Padding: core.All(4)},
							ItemStyle:    core.Style{Height: core.Pt(26)},
							Trigger:      core.View{Style: core.Style{Width: core.Pt(50), Height: core.Pt(28)}},
						},
					}}
				}, nsgotest.Size(360, 300))

				trigger := app.Find("id:sel").Bounds()
				app.Press("id:sel")
				popup := app.Find("role:listbox").Parent.Bounds()
				if popup.Size.Width != 200 {
					t.Fatalf("popup width %v, want 200", popup.Size.Width)
				}
				if popup.Origin.X < 8 || popup.Origin.X+popup.Size.Width > 352 {
					t.Fatalf("popup %v exceeded viewport margin [8, 352]", popup)
				}
				if tc.align == core.AlignEnd {
					if got, want := popup.Origin.X+popup.Size.Width, trigger.Origin.X+trigger.Size.Width; got != want {
						t.Fatalf("popup right %v != trigger right %v", got, want)
					}
				}
			})
		}
	})

	t.Run("searchable narrow trigger does not squeeze search input or shrink while filtering", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Padding: core.All(16), AlignItems: core.AlignStart}, Children: []core.Node{
				base.Select{
					TestID:       "sel",
					Items:        items,
					DefaultValue: "low",
					Searchable:   func() bool { return true },
					Margin:       8,
					Style:        core.Style{Width: core.FitContent},
					PopupStyle:   core.Style{Padding: core.All(4)},
					ItemStyle:    core.Style{Height: core.Pt(26)},
					Trigger:      core.Text{Content: "低", MaxLines: 1},
				},
			}}
		}, nsgotest.Size(400, 300))

		app.Press("id:sel")
		opened := app.Find("role:textbox").Parent.Bounds().Size.Width
		searchW := app.Find("role:textbox").Bounds().Size.Width
		if searchW < 160 {
			t.Fatalf("search input squeezed to %v, want >= 160", searchW)
		}
		app.Type("role:textbox", "低")
		if after := app.Find("role:textbox").Parent.Bounds().Size.Width; after < opened {
			t.Fatalf("popup shrank from %v to %v while filtering", opened, after)
		}
		app.Type("role:textbox", "zzz")
		if empty := app.Find("role:textbox").Parent.Bounds().Size.Width; empty < opened {
			t.Fatalf("popup shrank from %v to %v when no items matched", opened, empty)
		}
	})
}

func TestBottomSheetRespondsToKeyboardHeight(t *testing.T) {
	// Test on a desktop environment too to verify keyboard response depends only on KeyboardHeight > 0, never on device idiom or OS.
	for _, baseEnv := range []core.Environment{
		{OS: core.OSMacOS, Idiom: core.IdiomDesktop, SafeArea: core.Edges{Top: 47, Bottom: 34}},
		{OS: core.OSIOS, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 47, Bottom: 34}},
	} {
		t.Run(string(baseEnv.OS), func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return base.Sheet{
					Open:   func() bool { return true },
					TestID: "sheet",
					Children: []core.Node{
						core.View{
							Style:    core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}},
							Children: []core.Node{core.View{TestID: "body", Style: core.Style{Height: core.Pt(100)}}},
						},
					},
				}
			}, nsgotest.Environment(baseEnv), nsgotest.Size(390, 844))

			panel := app.Find("id:sheet")
			body := app.Find("id:body")
			if got := panel.Frame.Origin.Y + panel.Frame.Size.Height; got != 844 {
				t.Fatalf("initial sheet bottom = %v, want 844", got)
			}
			if got := panel.Frame.Size.Height - body.Frame.Size.Height; got != 34 {
				t.Fatalf("initial bottom safe inset = %v, want 34", got)
			}

			e := baseEnv
			e.KeyboardHeight = 20
			app.SetEnvironment(e)
			panel = app.Find("id:sheet")
			body = app.Find("id:body")
			if got := panel.Frame.Origin.Y + panel.Frame.Size.Height; got != 844-20 {
				t.Fatalf("partially raised sheet bottom = %v, want 824", got)
			}
			if got := panel.Frame.Size.Height - body.Frame.Size.Height; got != 14 {
				t.Fatalf("partial bottom safe inset = %v, want 14 (34 - 20)", got)
			}

			e.KeyboardHeight = 300
			e.KeyboardDuration = 280 * time.Millisecond
			app.LayoutAnimation = nil
			app.SetEnvironment(e)

			if a := app.LayoutAnimation; a == nil || a.Update == nil || a.Update.Curve != core.LayoutKeyboard || a.Update.Duration != 280*time.Millisecond {
				t.Fatalf("keyboard layout animation = %+v, want LayoutKeyboard 280ms", a)
			}
			panel = app.Find("id:sheet")
			body = app.Find("id:body")
			if got := panel.Frame.Origin.Y + panel.Frame.Size.Height; got != 844-300 {
				t.Fatalf("raised sheet bottom = %v, want 544", got)
			}
			if got := panel.Frame.Size.Height - body.Frame.Size.Height; got != 0 {
				t.Fatalf("bottom safe inset over keyboard = %v, want 0 (no SafeArea.Bottom duplication)", got)
			}

			app.SetEnvironment(baseEnv)
			panel = app.Find("id:sheet")
			body = app.Find("id:body")
			if got := panel.Frame.Origin.Y + panel.Frame.Size.Height; got != 844 {
				t.Fatalf("restored sheet bottom = %v, want 844", got)
			}
			if got := panel.Frame.Size.Height - body.Frame.Size.Height; got != 34 {
				t.Fatalf("restored bottom safe inset = %v, want 34", got)
			}
		})
	}
}

func TestBottomSheetConstrainsMaxHeightToKeyboardRoom(t *testing.T) {
	baseEnv := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 47, Bottom: 34}}

	t.Run("clamps tall bottom sheet to remaining height below top safe area", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return base.Sheet{
				Open:       func() bool { return true },
				TestID:     "sheet",
				PopupStyle: core.Style{Height: core.Pt(600)},
				Children:   []core.Node{core.Text{Content: "tall"}},
			}
		}, nsgotest.Environment(baseEnv), nsgotest.Size(390, 844))

		if got := app.Find("id:sheet").Frame.Size.Height; got != 600 {
			t.Fatalf("height without keyboard = %v, want 600", got)
		}

		e := baseEnv
		e.KeyboardHeight = 300
		app.SetEnvironment(e)
		f := app.Find("id:sheet").Frame
		if f.Origin.Y != 47 || f.Size.Height != 497 || f.Origin.Y+f.Size.Height != 544 {
			t.Fatalf("with 300pt keyboard: frame = %+v, want origin.y=47 height=497 bottom=544", f)
		}

		e.KeyboardHeight = 400
		app.SetEnvironment(e)
		f = app.Find("id:sheet").Frame
		if f.Origin.Y != 47 || f.Size.Height != 397 || f.Origin.Y+f.Size.Height != 444 {
			t.Fatalf("with 400pt keyboard: frame = %+v, want origin.y=47 height=397 bottom=444", f)
		}
	})

	t.Run("preserves smaller explicit MaxHeight", func(t *testing.T) {
		e := baseEnv
		e.KeyboardHeight = 300
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return base.Sheet{
				Open:       func() bool { return true },
				TestID:     "sheet",
				PopupStyle: core.Style{Height: core.Pt(600), MaxHeight: core.Pt(200)},
				Children:   []core.Node{core.Text{Content: "capped"}},
			}
		}, nsgotest.Environment(e), nsgotest.Size(390, 844))

		f := app.Find("id:sheet").Frame
		if f.Size.Height != 200 || f.Origin.Y+f.Size.Height != 544 {
			t.Fatalf("explicit smaller MaxHeight frame = %+v, want height=200 bottom=544", f)
		}
	})

	t.Run("lifts explicit Bottom offset and constrains remaining height", func(t *testing.T) {
		e := baseEnv
		e.KeyboardHeight = 300
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return base.Sheet{
				Open:       func() bool { return true },
				TestID:     "sheet",
				PopupStyle: core.Style{Bottom: core.Pt(12), Height: core.Pt(600)},
				Children:   []core.Node{core.Text{Content: "floating"}},
			}
		}, nsgotest.Environment(e), nsgotest.Size(390, 844))

		f := app.Find("id:sheet").Frame
		// 844 - 47 - 300 - 12 = 485 max height; bottom sits at 844 - (300 + 12) = 532.
		if f.Origin.Y != 47 || f.Size.Height != 485 || f.Origin.Y+f.Size.Height != 532 {
			t.Fatalf("floating bottom sheet frame = %+v, want origin.y=47 height=485 bottom=532", f)
		}
	})

	t.Run("non-bottom sheets ignore KeyboardHeight", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			side core.Placement
			want core.Bounds
		}{
			{"top", core.PlaceTop, core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 390, Height: 600}}},
			{"left", core.PlaceLeft, core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 200, Height: 844}}},
			{"right", core.PlaceRight, core.Bounds{Origin: core.Point{X: 190, Y: 0}, Size: core.Size{Width: 200, Height: 844}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := baseEnv
				e.KeyboardHeight = 300
				style := core.Style{Width: core.Pt(200)}
				if tc.side == core.PlaceTop {
					style = core.Style{Height: core.Pt(600)}
				}
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					return base.Sheet{
						Open:       func() bool { return true },
						Side:       tc.side,
						TestID:     "side-sheet",
						PopupStyle: style,
						Children:   []core.Node{core.Text{Content: tc.name}},
					}
				}, nsgotest.Environment(e), nsgotest.Size(390, 844))

				if f := app.Find("id:side-sheet").Frame; f != tc.want {
					t.Fatalf("%s sheet frame = %+v, want %+v", tc.name, f, tc.want)
				}
			})
		}
	})
}

func TestBottomSheetDismissesKeyboardOnClose(t *testing.T) {
	t.Run("dismisses when closing while KeyboardHeight > 0", func(t *testing.T) {
		for _, how := range []string{"escape", "backdrop", "swipe", "controlled"} {
			t.Run(how, func(t *testing.T) {
				var open *core.Signal[bool]
				e := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, KeyboardHeight: 300}
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					open = core.NewSignal(cx, true)
					return base.Sheet{
						Open:         open.Get,
						CloseOnSwipe: true,
						TestID:       "sheet",
						OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
						PopupStyle:   core.Style{Height: core.Pt(300)},
						Children: []core.Node{
							core.Input{AutoFocus: true, TestID: "field", Style: core.Style{Height: core.Pt(36)}},
						},
					}
				}, nsgotest.Environment(e), nsgotest.Size(390, 844), nsgotest.ManualFrames())

				app.Advance(300 * time.Millisecond)
				if !app.Find("id:field").Focused {
					t.Fatal("input inside sheet did not take focus")
				}
				switch how {
				case "escape":
					app.Key("escape")
				case "backdrop":
					app.PressAt("id:sheet", core.Point{X: 10, Y: -50})
				case "swipe":
					app.Pan("id:sheet", core.Point{Y: 60}, core.Point{Y: 200})
				case "controlled":
					app.Post(func() { open.Set(false) })
					app.Settle()
				}
				// DismissKeyboard clears focus immediately as the sheet begins closing, before its exit motion completes.
				if app.Find("id:field").Focused {
					t.Fatal("keyboard focus was not dismissed when bottom sheet closed")
				}
				app.Advance(250 * time.Millisecond)
				app.WaitForGone("id:sheet", time.Second)
			})
		}
	})

	t.Run("dismisses under ReduceMotion when KeyboardHeight > 0", func(t *testing.T) {
		var open *core.Signal[bool]
		e := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, KeyboardHeight: 300, ReduceMotion: true}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, false)
			return core.View{Children: []core.Node{
				core.Input{AutoFocus: true, TestID: "outside", Style: core.Style{Height: core.Pt(36)}},
				base.Sheet{
					Open:         open.Get,
					TestID:       "sheet",
					OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
					Children:     []core.Node{core.Text{Content: "plain"}},
				},
			}}
		}, nsgotest.Environment(e), nsgotest.Size(390, 844))

		if !app.Find("id:outside").Focused {
			t.Fatal("outside input not focused")
		}
		app.Post(func() { open.Set(true) })
		app.WaitFor("id:sheet", time.Second)
		app.Key("escape")
		app.WaitForGone("id:sheet", time.Second)
		if app.Find("id:outside").Focused {
			t.Fatal("closing bottom sheet under ReduceMotion with KeyboardHeight > 0 did not dismiss keyboard")
		}
	})

	t.Run("does not dismiss when KeyboardHeight == 0", func(t *testing.T) {
		var open *core.Signal[bool]
		e := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, KeyboardHeight: 0, ReduceMotion: true}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, false)
			return core.View{Children: []core.Node{
				core.Input{AutoFocus: true, TestID: "outside", Style: core.Style{Height: core.Pt(36)}},
				base.Sheet{
					Open:         open.Get,
					TestID:       "sheet",
					OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
					Children:     []core.Node{core.Text{Content: "plain"}},
				},
			}}
		}, nsgotest.Environment(e), nsgotest.Size(390, 844))

		if !app.Find("id:outside").Focused {
			t.Fatal("outside input not focused")
		}
		app.Post(func() { open.Set(true) })
		app.WaitFor("id:sheet", time.Second)
		app.Key("escape")
		app.WaitForGone("id:sheet", time.Second)
		if !app.Find("id:outside").Focused {
			t.Fatal("closing bottom sheet with KeyboardHeight == 0 unexpectedly dismissed keyboard focus")
		}
	})

	t.Run("non-bottom sheet does not dismiss on close", func(t *testing.T) {
		var open *core.Signal[bool]
		e := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, KeyboardHeight: 300}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return base.Sheet{
				Open:         open.Get,
				Side:         core.PlaceTop,
				TestID:       "sheet",
				OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
				PopupStyle:   core.Style{Height: core.Pt(200)},
				Children: []core.Node{
					core.Input{AutoFocus: true, TestID: "field", Style: core.Style{Height: core.Pt(36)}},
				},
			}
		}, nsgotest.Environment(e), nsgotest.Size(390, 844), nsgotest.ManualFrames())

		app.Advance(300 * time.Millisecond)
		app.Key("escape")
		if !app.Find("id:field").Focused {
			t.Fatal("non-bottom sheet unexpectedly dismissed keyboard focus on close")
		}
		app.Advance(250 * time.Millisecond)
		app.WaitForGone("id:sheet", time.Second)
	})
}

// A sheet, menus and dropdowns presented as one too, takes the keyboard from the field behind it as it opens: its own field gets it, else it goes. Without a software keyboard the field keeps the focus.
func TestSheetTakesTheKeyboardAsItOpens(t *testing.T) {
	field := core.Input{AutoFocus: true, TestID: "field", Style: core.Style{Height: core.Pt(36)}}
	sheet := func(kids ...core.Node) func(func() bool) core.Node {
		return func(open func() bool) core.Node { return base.Sheet{Open: open, TestID: "sheet", Children: kids} }
	}
	for _, c := range []struct {
		name     string
		keyboard core.Points
		layer    func(open func() bool) core.Node
		want     string
	}{
		{"plain", 300, sheet(core.Text{Content: "plain"}), ""},
		{"with a field", 300, sheet(field), "id:field"},
		{"menu", 300, func(open func() bool) core.Node {
			return base.Menu{Open: open, Trigger: core.Text{Content: "More"}, TestID: "sheet", Presentation: base.PresentSheet, Children: []core.Node{base.MenuItem{Children: []core.Node{core.Text{Content: "Copy"}}}}}
		}, ""},
		{"no software keyboard", 0, sheet(core.Text{Content: "plain"}), "id:outside"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var open *core.Signal[bool]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				open = core.NewSignal(cx, false)
				return core.View{Children: []core.Node{core.Input{AutoFocus: true, TestID: "outside", Style: core.Style{Height: core.Pt(36)}}, c.layer(open.Get)}}
			}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, KeyboardHeight: c.keyboard}), nsgotest.Size(390, 844), nsgotest.ManualFrames())
			if !app.Find("id:outside").Focused {
				t.Fatal("the field of the page has no focus to begin with")
			}
			app.Post(func() { open.Set(true) })
			app.Settle()
			app.Find("id:sheet")
			for _, id := range []string{"id:outside", "id:field"} {
				if app.Exists(id) && app.Find(id).Focused != (id == c.want) {
					t.Errorf("%s has the focus: %v", id, app.Find(id).Focused)
				}
			}
		})
	}
}

// An input in a ContextMenu's trigger opens its menu in place of the platform's, whose items run the input's edit actions through its Ref.
func TestContextMenuTakesItsInputsMenus(t *testing.T) {
	var ref core.Ref
	var text string
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		item := core.Style{Height: core.Pt(20)}
		return base.ContextMenu{TestID: "area", Trigger: base.Input{TestID: "field", Ref: &ref, OnChange: func(s string) { text = s }},
			PopupStyle: core.Style{Width: core.Pt(80)},
			Children: []core.Node{
				base.MenuItem{Label: "Cut", TestID: "cut", Style: item, Disabled: func() bool { return ref.EditActions()&core.EditCut == 0 }, OnSelect: ref.Cut},
				base.MenuItem{Label: "Paste", TestID: "paste", Style: item, OnSelect: ref.Paste},
			}}
	})
	if !app.Find("id:field").Events.Has(nsgotest.EventContextMenu) {
		t.Fatal("the input keeps the platform's menu inside a ContextMenu")
	}
	app.Type("id:field", "Hello world")
	app.Select("id:field", 6, 11)
	app.RightClick("id:field")
	if got := ref.EditActions(); got&(core.EditCut|core.EditCopy|core.EditSelectAll) != core.EditCut|core.EditCopy|core.EditSelectAll || got&core.EditPaste != 0 {
		t.Fatalf("EditActions = %b, want Cut, Copy and Select All", got)
	}
	app.Press("id:cut")
	if text != "Hello " || app.Clipboard != "world" {
		t.Fatalf("after Cut the field holds %q and the clipboard %q", text, app.Clipboard)
	}
	app.RightClick("id:field")
	if ref.EditActions()&core.EditPaste == 0 {
		t.Fatal("Paste is not offered with text on the clipboard")
	}
	app.Press("id:paste")
	if text != "Hello world" {
		t.Fatalf("after Paste the field holds %q", text)
	}
}

// Without a menu of the app's, an input keeps the platform's.
func TestInputsKeepThePlatformsMenu(t *testing.T) {
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		return core.View{OnContextMenu: func(core.ContextMenuEvent) {}, Children: []core.Node{base.Input{TestID: "field"}}}
	})
	if app.Find("id:field").Events.Has(nsgotest.EventContextMenu) {
		t.Fatal("an input asks for its context menus with no OnContextMenu")
	}
}

// Long-pressing a pressable ContextMenu trigger on a touch screen opens the
// menu and suppresses the trigger's OnPress, OnPressUp and OnLongPress on
// release, while shorter taps still press the trigger (#5144).
func TestContextMenuLongPressSuppressesTriggerOnPress(t *testing.T) {
	androidPhone := nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone})

	t.Run("pressable trigger inside ContextMenu", func(t *testing.T) {
		var presses, pressUps, longPresses, selects int
		var reasons []base.Reason
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				base.ContextMenu{
					TestID:       "ctx",
					Style:        core.Style{Height: core.Pt(80)},
					OnOpenChange: func(_ bool, r base.Reason) { reasons = append(reasons, r) },
					PopupStyle:   core.Style{Width: core.Pt(120)},
					Trigger: core.View{
						TestID: "trigger",
						Style: core.Style{
							Height:     core.Pt(80),
							Background: core.RGB(0xffffff),
							Active:     &core.Style{Background: core.RGB(0xe4e4e7)},
						},
						OnPress:     func(core.PressEvent) { presses++ },
						OnPressUp:   func(core.PressEvent) { pressUps++ },
						OnLongPress: func(core.PressEvent) { longPresses++ },
						Children:    []core.Node{core.Text{Content: "Row"}},
					},
					Children: []core.Node{
						base.MenuItem{
							Label:    "Inspect",
							TestID:   "inspect",
							Style:    core.Style{Height: core.Pt(32)},
							OnSelect: func() { selects++ },
							Children: []core.Node{core.Text{Content: "Inspect"}},
						},
					},
				},
			}}
		}, androidPhone)

		// 1. Short tap presses the trigger without opening the menu.
		f := app.Touch("id:trigger", core.Point{X: 40, Y: 40})
		f.Hold(100 * time.Millisecond)
		f.Lift()
		if presses != 1 || pressUps != 1 || app.Exists("id:inspect") {
			t.Fatalf("after short tap: presses=%d pressUps=%d menu=%v", presses, pressUps, app.Exists("id:inspect"))
		}

		// 2. Holding 400 ms opens the menu, resets active styles, and suppresses release press.
		f = app.Touch("id:trigger", core.Point{X: 40, Y: 40})
		if got := app.Find("id:trigger").Style.Background; got != core.RGB(0xe4e4e7) {
			t.Fatalf("background while pressed = %v, want active color", got)
		}
		f.Hold(400 * time.Millisecond)
		if !app.Exists("id:inspect") {
			t.Fatal("400 ms hold did not open ContextMenu")
		}
		if got := app.Find("id:trigger").Style.Background; got != core.RGB(0xffffff) {
			t.Fatalf("background after ContextMenu opened = %v, want rest color", got)
		}
		f.Lift()
		if presses != 1 || pressUps != 1 || longPresses != 0 {
			t.Fatalf("after 400 ms hold lift: presses=%d pressUps=%d longPresses=%d, want 1/1/0", presses, pressUps, longPresses)
		}
		if len(reasons) != 1 || reasons[0] != base.ReasonLongPress {
			t.Fatalf("open reasons = %v, want [longPress]", reasons)
		}

		// 3. Selecting a menu item works and closes the menu.
		app.Press("id:inspect")
		if selects != 1 || app.Exists("id:inspect") {
			t.Fatalf("after selecting item: selects=%d menu=%v", selects, app.Exists("id:inspect"))
		}

		// 4. Holding past 500 ms also suppresses the trigger's own OnLongPress.
		f = app.Touch("id:trigger", core.Point{X: 40, Y: 40})
		f.Hold(550 * time.Millisecond)
		if !app.Exists("id:inspect") {
			t.Fatal("550 ms hold did not open ContextMenu")
		}
		f.Lift()
		if presses != 1 || pressUps != 1 || longPresses != 0 {
			t.Fatalf("after 550 ms hold lift: presses=%d pressUps=%d longPresses=%d, want 1/1/0", presses, pressUps, longPresses)
		}
		app.Back()
		if app.Exists("id:inspect") {
			t.Fatal("Back did not close ContextMenu")
		}

		// 5. After lifting outside the trigger, closing the menu, a subsequent tap still fires OnPress.
		f = app.Touch("id:trigger", core.Point{X: 40, Y: 40})
		f.Hold(400 * time.Millisecond)
		f.Move(core.Point{X: 40, Y: 200})
		f.Lift()
		if presses != 1 {
			t.Fatalf("lift outside fired press: presses=%d", presses)
		}
		app.Back()
		f = app.Touch("id:trigger", core.Point{X: 40, Y: 40})
		f.Hold(50 * time.Millisecond)
		f.Lift()
		if presses != 2 {
			t.Fatalf("tap after dismissed long-press did not fire OnPress: presses=%d, want 2", presses)
		}
	})

	t.Run("pressable trigger with OnPress only", func(t *testing.T) {
		presses := 0
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				base.ContextMenu{
					TestID:     "ctx",
					Style:      core.Style{Height: core.Pt(80)},
					PopupStyle: core.Style{Width: core.Pt(120)},
					Trigger: core.View{
						TestID:   "trigger",
						Style:    core.Style{Height: core.Pt(80)},
						OnPress:  func(core.PressEvent) { presses++ },
						Children: []core.Node{core.Text{Content: "Plain"}},
					},
					Children: []core.Node{
						base.MenuItem{
							Label:    "Copy",
							TestID:   "copy",
							Style:    core.Style{Height: core.Pt(32)},
							Children: []core.Node{core.Text{Content: "Copy"}},
						},
					},
				},
			}}
		}, androidPhone)

		f := app.Touch("id:trigger", core.Point{X: 40, Y: 40})
		f.Hold(400 * time.Millisecond)
		if !app.Exists("id:copy") {
			t.Fatal("400 ms hold did not open ContextMenu")
		}
		f.Lift()
		if presses != 0 {
			t.Fatalf("OnPress fired %d times on long-press release, want 0", presses)
		}
		app.Back()
		app.Press("id:trigger")
		if presses != 1 {
			t.Fatalf("OnPress fired %d times on subsequent tap, want 1", presses)
		}
	})

	t.Run("disabled ContextMenu keeps trigger press", func(t *testing.T) {
		presses := 0
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return base.ContextMenu{
				Disabled: true,
				Style:    core.Style{Height: core.Pt(80)},
				Trigger: core.View{
					TestID:   "trigger",
					Style:    core.Style{Height: core.Pt(80)},
					OnPress:  func(core.PressEvent) { presses++ },
					Children: []core.Node{core.Text{Content: "Row"}},
				},
				Children: []core.Node{
					base.MenuItem{Label: "Copy", TestID: "copy", Style: core.Style{Height: core.Pt(32)}},
				},
			}
		}, androidPhone)

		f := app.Touch("id:trigger", core.Point{X: 40, Y: 40})
		f.Hold(400 * time.Millisecond)
		f.Lift()
		if app.Exists("id:copy") || presses != 1 {
			t.Fatalf("disabled ContextMenu: menu=%v presses=%d, want false/1", app.Exists("id:copy"), presses)
		}
	})

	t.Run("ContextMenu nested inside pressable row", func(t *testing.T) {
		presses := 0
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{
				Style: core.Style{FlexGrow: 1},
				Children: []core.Node{
					core.View{
						TestID:  "row",
						Style:   core.Style{Height: core.Pt(80)},
						OnPress: func(core.PressEvent) { presses++ },
						Children: []core.Node{
							base.ContextMenu{
								TestID:     "ctx",
								Style:      core.Style{Height: core.Pt(80)},
								PopupStyle: core.Style{Width: core.Pt(120)},
								Trigger:    core.Text{Content: "Row"},
								Children: []core.Node{
									base.MenuItem{
										Label:    "Pin",
										TestID:   "pin",
										Style:    core.Style{Height: core.Pt(32)},
										Children: []core.Node{core.Text{Content: "Pin"}},
									},
								},
							},
						},
					},
				},
			}
		}, androidPhone)

		f := app.Touch("id:ctx", core.Point{X: 40, Y: 40})
		f.Hold(400 * time.Millisecond)
		if !app.Exists("id:pin") {
			t.Fatal("400 ms hold did not open nested ContextMenu")
		}
		f.Lift()
		if presses != 0 {
			t.Fatalf("enclosing row OnPress fired %d times on long-press release, want 0", presses)
		}
		app.Back()
		app.Press("id:row")
		if presses != 1 {
			t.Fatalf("enclosing row OnPress fired %d times on tap, want 1", presses)
		}
	})
}

func TestContextMenuLongPressOpensOnLateRelease(t *testing.T) {
	phoneEnv := nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone})
	start := func(t *testing.T, onOpen *[]base.Reason) *nsgotest.App {
		t.Helper()
		return nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				base.ContextMenu{
					TestID:     "area",
					Style:      core.Style{Height: core.Pt(120)},
					PopupStyle: core.Style{Width: core.Pt(100)},
					OnOpenChange: func(open bool, r base.Reason) {
						if open {
							*onOpen = append(*onOpen, r)
						}
					},
					Trigger: core.Text{Content: "Hold"},
					Children: []core.Node{
						base.MenuItem{Label: "Inspect", TestID: "inspect", Style: core.Style{Height: core.Pt(28)}, Children: []core.Node{core.Text{Content: "Inspect"}}},
					},
				},
			}}
		}, phoneEnv)
	}
	touch := func(app *nsgotest.App, phase core.GesturePhase, at core.Point, tm time.Duration) {
		app.Report(nsgotest.Event{
			Kind:    nsgotest.EventTouch,
			Phase:   phase,
			Time:    tm,
			Touches: []core.Touch{{ID: 1, PagePosition: at, Changed: true}},
		})
	}
	pt := core.Point{X: 40, Y: 40}

	t.Run("release past hold deadline opens before timer runs", func(t *testing.T) {
		var opened []base.Reason
		app := start(t, &opened)
		touch(app, core.GestureBegan, pt, 100*time.Millisecond)
		// Release arrives stamped 420 ms after start while the manual clock has not reached 400 ms.
		touch(app, core.GestureEnded, pt, 520*time.Millisecond)
		if !app.Exists("id:inspect") || !slices.Equal(opened, []base.Reason{base.ReasonLongPress}) {
			t.Fatalf("late release did not open menu: exists=%v opened=%v", app.Exists("id:inspect"), opened)
		}
		// Advancing past the timer must not open a second time.
		app.Advance(500 * time.Millisecond)
		if len(opened) != 1 {
			t.Fatalf("opened %d times after timer elapsed, want 1", len(opened))
		}
	})

	t.Run("short release does not open", func(t *testing.T) {
		var opened []base.Reason
		app := start(t, &opened)
		touch(app, core.GestureBegan, pt, 100*time.Millisecond)
		touch(app, core.GestureEnded, pt, 300*time.Millisecond)
		app.Advance(500 * time.Millisecond)
		if app.Exists("id:inspect") || len(opened) != 0 {
			t.Fatalf("short release opened menu: %v", opened)
		}
	})

	t.Run("move past slop cancels even if release is past deadline", func(t *testing.T) {
		var opened []base.Reason
		app := start(t, &opened)
		touch(app, core.GestureBegan, pt, 100*time.Millisecond)
		touch(app, core.GestureChanged, core.Point{X: 40, Y: 60}, 200*time.Millisecond)
		touch(app, core.GestureEnded, core.Point{X: 40, Y: 60}, 600*time.Millisecond)
		app.Advance(500 * time.Millisecond)
		if app.Exists("id:inspect") || len(opened) != 0 {
			t.Fatalf("moved touch opened menu: %v", opened)
		}
	})

	t.Run("touch cancel never opens even past deadline", func(t *testing.T) {
		var opened []base.Reason
		app := start(t, &opened)
		touch(app, core.GestureBegan, pt, 100*time.Millisecond)
		touch(app, core.GestureCancelled, pt, 600*time.Millisecond)
		app.Advance(500 * time.Millisecond)
		if app.Exists("id:inspect") || len(opened) != 0 {
			t.Fatalf("cancelled touch opened menu: %v", opened)
		}
	})

	t.Run("zero timestamps still rely on timer", func(t *testing.T) {
		var opened []base.Reason
		app := start(t, &opened)
		touch(app, core.GestureBegan, pt, 0)
		touch(app, core.GestureEnded, pt, 0)
		app.Advance(500 * time.Millisecond)
		if app.Exists("id:inspect") || len(opened) != 0 {
			t.Fatalf("zero-timestamp tap opened menu: %v", opened)
		}
	})
}

func TestMenuAndContextMenuNoCloseOnPressOutside(t *testing.T) {
	t.Run("Menu popup stays open and reports OnCancel", func(t *testing.T) {
		var cancels int
		var changes []base.Reason
		app := startDesktop(t, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1, Gap: 10}, Children: []core.Node{
				base.Menu{
					Label:                 "Filter",
					NoCloseOnPressOutside: true,
					OnCancel:              func() { cancels++ },
					OnOpenChange:          func(_ bool, r base.Reason) { changes = append(changes, r) },
					Trigger:               core.Text{Content: "Filter"},
					Children:              []core.Node{base.MenuItem{Label: "Active", Children: []core.Node{core.Text{Content: "Active"}}}},
				},
				core.View{TestID: "outside", Style: core.Style{Height: core.Pt(80)}, OnPress: func(core.PressEvent) {}},
			}}
		})
		app.Press("label:Filter")
		if !app.Exists("text:Active") {
			t.Fatal("menu did not open")
		}
		app.Press("id:outside")
		if !app.Exists("text:Active") {
			t.Fatal("menu with NoCloseOnPressOutside closed on press outside")
		}
		if cancels != 1 || !slices.Equal(changes, []base.Reason{base.ReasonTriggerPress}) {
			t.Fatalf("cancels=%d changes=%v, want 1 and [triggerPress]", cancels, changes)
		}
	})

	t.Run("Menu sheet backdrop still closes with NoCloseOnPressOutside", func(t *testing.T) {
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return base.Menu{
				Label:                 "Filter",
				Presentation:          base.PresentSheet,
				NoCloseOnPressOutside: true,
				Trigger:               core.Text{Content: "Filter"},
				BackdropStyle:         core.Style{Background: core.RGBA(0, 0.3)},
				PopupStyle:            core.Style{Height: core.Pt(120)},
				Children:              []core.Node{base.MenuItem{Label: "Active", Children: []core.Node{core.Text{Content: "Active"}}}},
			}
		})
		app.Press("label:Filter")
		app.Advance(300 * time.Millisecond)
		if !app.Exists("text:Active") {
			t.Fatal("sheet menu did not open")
		}
		// Sheet's backdrop is the first child of the overlay layer.
		app.PressAt("role:menu", core.Point{X: 10, Y: -40})
		app.Advance(300 * time.Millisecond)
		if app.Exists("text:Active") {
			t.Fatal("sheet menu did not close on backdrop press")
		}
	})

	t.Run("ContextMenu single-open coordination and submenu reset", func(t *testing.T) {
		var aOpen *core.Signal[bool]
		var aReasons []string
		var aCancels int
		app := startDesktop(t, func(cx *core.Scope) core.Node {
			aOpen = core.NewSignal(cx, false)
			return core.View{Style: core.Style{FlexGrow: 1, Gap: 8}, Children: []core.Node{
				base.ContextMenu{
					TestID:                "rowA",
					Style:                 core.Style{Height: core.Pt(60)},
					Open:                  aOpen.Get,
					NoCloseOnPressOutside: true,
					OnCancel:              func() { aCancels++ },
					OnOpenChange: func(open bool, r base.Reason) {
						aReasons = append(aReasons, fmt.Sprintf("%v:%s", open, r))
						aOpen.Set(open)
					},
					PopupStyle: core.Style{Width: core.Pt(120)},
					Trigger:    core.Text{Content: "Row A"},
					Children: []core.Node{
						base.MenuItem{Label: "Rename A", Children: []core.Node{core.Text{Content: "Rename A"}}},
						base.Submenu{
							Label:   "More A",
							Trigger: core.Text{Content: "More A"},
							Children: []core.Node{
								base.MenuItem{Label: "Sub A", Children: []core.Node{core.Text{Content: "Sub A"}}},
							},
						},
					},
				},
				base.ContextMenu{
					TestID:                "rowB",
					Style:                 core.Style{Height: core.Pt(60)},
					NoCloseOnPressOutside: true,
					PopupStyle:            core.Style{Width: core.Pt(120)},
					Trigger:               core.Text{Content: "Row B"},
					Children: []core.Node{
						base.MenuItem{Label: "Rename B", Children: []core.Node{core.Text{Content: "Rename B"}}},
					},
				},
				base.ContextMenu{
					TestID:   "rowDisabled",
					Disabled: true,
					Style:    core.Style{Height: core.Pt(40)},
					Trigger:  core.Text{Content: "Disabled"},
					Children: []core.Node{
						base.MenuItem{Label: "Nope", Children: []core.Node{core.Text{Content: "Nope"}}},
					},
				},
				core.View{TestID: "blank", Style: core.Style{Height: core.Pt(40)}, OnPress: func(core.PressEvent) {}},
			}}
		})

		// Open A and open its submenu.
		app.RightClickAt("id:rowA", core.Point{X: 10, Y: 10})
		if !app.Exists("text:Rename A") {
			t.Fatal("rowA context menu did not open")
		}
		app.Press("label:More A")
		if !app.Exists("text:Sub A") {
			t.Fatal("rowA submenu did not open")
		}

		// Primary press outside keeps A open and reports OnCancel.
		app.Press("id:blank")
		if !app.Exists("text:Rename A") || aCancels != 1 {
			t.Fatalf("press outside closed A or missed OnCancel: exists=%v cancels=%d", app.Exists("text:Rename A"), aCancels)
		}

		// Right-clicking elsewhere on A's trigger moves A and closes its open submenu.
		app.RightClickAt("id:rowA", core.Point{X: 80, Y: 30})
		if !app.Exists("text:Rename A") {
			t.Fatal("rowA closed when right-clicked again on its own trigger")
		}
		if app.Exists("text:Sub A") {
			t.Fatal("reopening rowA on its trigger left its submenu open")
		}

		// Right-clicking a disabled ContextMenu leaves A open.
		app.RightClick("id:rowDisabled")
		if !app.Exists("text:Rename A") || app.Exists("text:Nope") {
			t.Fatal("disabled trigger closed A or opened itself")
		}

		// Right-clicking B closes A with ReasonPressOutside and opens B in one click.
		app.RightClick("id:rowB")
		if app.Exists("text:Rename A") || !app.Exists("text:Rename B") {
			t.Fatalf("switching to B failed: A=%v B=%v", app.Exists("text:Rename A"), app.Exists("text:Rename B"))
		}
		if !slices.Contains(aReasons, "false:pressOutside") {
			t.Fatalf("rowA reasons = %v, want false:pressOutside", aReasons)
		}
	})
}

func TestPopoverTouchBackdropAccessibilityAndNoCloseOnPressOutside(t *testing.T) {
	// Default touch popover hides its backdrop from assistive technology.
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Popover{Trigger: core.Text{Content: "Pop"}, Label: "Pop", DefaultOpen: true,
			Children: []core.Node{core.Text{Content: "inside"}}}
	})
	root := app.Find("label:Pop").Parent
	backdrop := root.Children[1]
	if !backdrop.Props.ElementsHidden {
		t.Fatal("touch popover backdrop is exposed to assistive technology")
	}

	// With NoCloseOnPressOutside on touch, no press-blocking backdrop is mounted.
	app2 := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Popover{Trigger: core.Text{Content: "Pop"}, Label: "Pop", DefaultOpen: true, NoCloseOnPressOutside: true,
			Children: []core.Node{core.Text{Content: "inside"}}}
	})
	root2 := app2.Find("label:Pop").Parent
	if len(root2.Children) != 2 {
		t.Fatalf("touch popover with NoCloseOnPressOutside mounted %d children (want trigger + popup, no backdrop)", len(root2.Children))
	}
	if !app2.Exists("text:inside") {
		t.Fatal("popover content missing")
	}
}

func TestExitingPopupPassesEscapeAndPressOutsideThrough(t *testing.T) {
	var outerCancel, innerCancel int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Overlay{
				TestID:   "outer",
				Style:    core.Style{Width: core.Pt(100), Height: core.Pt(40)},
				OnCancel: func() { outerCancel++ },
			},
			base.Popover{
				Trigger:     core.Text{Content: "Pop"},
				Label:       "Pop",
				OnCancel:    func() { innerCancel++ },
				PopupClass:  "transition-opacity duration-200",
				EndingClass: "opacity-0",
				Children:    []core.Node{core.Text{Content: "inside"}},
			},
			core.View{TestID: "outside", Style: core.Style{Height: core.Pt(60)}, OnPress: func(core.PressEvent) {}},
		}}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}), nsgotest.ManualFrames())

	app.Press("label:Pop")
	app.Advance(60 * time.Millisecond)
	if !app.Exists("text:inside") {
		t.Fatal("popover did not open")
	}
	// First Escape starts closing the popover; it stays mounted for 200 ms.
	app.Key("escape")
	if !app.Exists("text:inside") || innerCancel != 1 || outerCancel != 0 {
		t.Fatalf("after first Escape: exists=%v innerCancel=%d outerCancel=%d", app.Exists("text:inside"), innerCancel, outerCancel)
	}
	// Second Escape while closing passes through to the outer overlay.
	app.Key("escape")
	if outerCancel != 1 || innerCancel != 1 {
		t.Fatalf("Escape while closing did not pass through: innerCancel=%d outerCancel=%d", innerCancel, outerCancel)
	}
	// Press outside while closing does not fire innerCancel again.
	app.Press("id:outside")
	if innerCancel != 1 {
		t.Fatalf("press outside while closing fired innerCancel=%d, want 1", innerCancel)
	}
	app.Advance(250 * time.Millisecond)
	if app.Exists("text:inside") {
		t.Fatal("popover did not unmount after exit transition")
	}
}

func TestContextMenuWithoutTriggerWarnsAndWithTriggerDoesNot(t *testing.T) {
	capture := func(build func(*core.Scope) core.Node) []string {
		var warns []string
		remove := logging.AddObserver(func(level logging.Level, msg string) {
			if level == logging.Warn && strings.Contains(msg, "ContextMenu") {
				warns = append(warns, msg)
			}
		})
		defer remove()
		app := nsgotest.Start(t, build)
		app.Settle()
		return warns
	}

	if warns := capture(func(cx *core.Scope) core.Node {
		return base.ContextMenu{
			Children: []core.Node{base.MenuItem{Label: "Copy", Children: []core.Node{core.Text{Content: "Copy"}}}},
		}
	}); len(warns) != 1 {
		t.Errorf("ContextMenu without Trigger produced %d warnings (%q), want 1", len(warns), warns)
	}

	if warns := capture(func(cx *core.Scope) core.Node {
		return base.ContextMenu{
			Trigger:  core.Text{Content: "Target"},
			Children: []core.Node{base.MenuItem{Label: "Copy", Children: []core.Node{core.Text{Content: "Copy"}}}},
		}
	}); len(warns) != 0 {
		t.Errorf("ContextMenu with Trigger produced warnings: %q", warns)
	}
}

func TestContextMenuConsumeOutsidePress(t *testing.T) {
	var outsidePressed int
	var reasons []base.Reason
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		openA := core.NewSignal(cx, false)
		openB := core.NewSignal(cx, false)
		return core.View{
			Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)},
			Children: []core.Node{
				base.ContextMenu{
					Open: openA.Get,
					OnOpenChange: func(o bool, r base.Reason) {
						openA.Set(o)
						reasons = append(reasons, r)
					},
					AnchorAt:            func() core.Point { return core.Point{X: 10, Y: 10} },
					ConsumeOutsidePress: func() bool { return true },
					Trigger: core.View{
						TestID:  "rowA",
						Style:   core.Style{Height: core.Pt(100)},
						OnPress: func(core.PressEvent) { openA.Set(true) },
					},
					Children: []core.Node{base.MenuItem{Children: []core.Node{core.Text{Content: "Menu A"}}}},
				},
				base.ContextMenu{
					Open:         openB.Get,
					OnOpenChange: func(o bool, _ base.Reason) { openB.Set(o) },
					Trigger: core.View{
						TestID:  "rowB",
						Style:   core.Style{Height: core.Pt(80)},
						OnPress: func(core.PressEvent) { outsidePressed++; openB.Set(true) },
					},
					Children: []core.Node{base.MenuItem{Children: []core.Node{core.Text{Content: "Menu B"}}}},
				},
			},
		}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	app.Press("id:rowA")
	if !app.Exists("text:Menu A") {
		t.Fatal("Menu A did not open")
	}

	// Backdrop overlay covers the root view and consumes outside presses.
	root := app.Find("id:rowA").Parent.Parent.Parent
	if len(root.Children) < 3 {
		t.Fatalf("expected backdrop overlay and menu popup, got %d root children", len(root.Children))
	}
	backdrop := root.Children[1]
	if !backdrop.Props.ElementsHidden || backdrop.Frame != root.Frame || len(backdrop.Children) != 1 || backdrop.Children[0].Events == 0 {
		t.Fatalf("unexpected backdrop: hidden=%v frame=%v children=%d", backdrop.Props.ElementsHidden, backdrop.Frame, len(backdrop.Children))
	}

	// Pressing outside Menu A (at rowB's position) hits the backdrop:
	// closes Menu A with ReasonPressOutside and does not reach rowB.
	app.PressAt("id:rowB", core.Point{X: 10, Y: 10})
	if app.Exists("text:Menu A") {
		t.Fatal("Menu A did not close on backdrop press")
	}
	if outsidePressed != 0 || app.Exists("text:Menu B") {
		t.Fatalf("outside press leaked to rowB: outsidePressed=%d menuB=%v", outsidePressed, app.Exists("text:Menu B"))
	}
	if len(reasons) == 0 || reasons[len(reasons)-1] != base.ReasonPressOutside {
		t.Fatalf("reasons = %v, want last ReasonPressOutside", reasons)
	}

	// Next press on rowB now reaches rowB normally.
	app.Press("id:rowB")
	if outsidePressed != 1 || !app.Exists("text:Menu B") {
		t.Fatalf("subsequent press on rowB failed: outsidePressed=%d menuB=%v", outsidePressed, app.Exists("text:Menu B"))
	}
}

func TestMenuConsumeOutsidePressAndNoClosePrecedence(t *testing.T) {
	var outsidePressed int
	var noClose bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)},
			Children: []core.Node{
				base.Menu{
					Trigger:               core.Text{Content: "Actions"},
					ConsumeOutsidePress:   func() bool { return true },
					NoCloseOnPressOutside: noClose,
					Children:              []core.Node{base.MenuItem{Children: []core.Node{core.Text{Content: "Rename"}}}},
				},
				core.View{
					TestID:  "under",
					Style:   core.Style{Height: core.Pt(80)},
					OnPress: func(core.PressEvent) { outsidePressed++ },
				},
			},
		}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	app.Press("text:Actions")
	if !app.Exists("text:Rename") {
		t.Fatal("Menu did not open")
	}
	app.PressAt("id:under", core.Point{X: 10, Y: 10})
	if app.Exists("text:Rename") {
		t.Fatal("Menu did not close on consumed outside press")
	}
	if outsidePressed != 0 {
		t.Fatalf("outside press leaked to underlying view: outsidePressed=%d", outsidePressed)
	}
	app.Press("id:under")
	if outsidePressed != 1 {
		t.Fatalf("subsequent press did not reach underlying view: outsidePressed=%d", outsidePressed)
	}
}

func TestContextMenuPreservesAnchorBoundsDuringExitTransition(t *testing.T) {
	var open *core.Signal[bool]
	var positions []core.OverlayPosition
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{
			Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)},
			Children: []core.Node{
				base.ContextMenu{
					Open:         open.Get,
					OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
					AnchorAt:     func() core.Point { return core.Point{X: 15, Y: 25} },
					OnPosition:   func(p core.OverlayPosition) { positions = append(positions, p) },
					PopupStyle: core.Style{
						Width:      core.Pt(80),
						Height:     core.Pt(40),
						Transition: core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionOpacity},
					},
					EndingStyle: core.Style{Opacity: core.Alpha(0)},
					Trigger: core.View{
						TestID: "area",
						Style:  core.Style{Width: core.Pt(400), Height: core.Pt(300)},
					},
					Children: []core.Node{base.MenuItem{TestID: "item", Children: []core.Node{core.Text{Content: "Copy"}}}},
				},
			},
		}
	}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}), nsgotest.ManualFrames())

	// Open from trigger at (180, 120).
	app.RightClickAt("id:area", core.Point{X: 180, Y: 120})
	app.Advance(60 * time.Millisecond)
	if !app.Exists("id:item") {
		t.Fatal("ContextMenu did not open on right click")
	}
	openOrigin := app.Find("role:menu").Frame.Origin
	if openOrigin != (core.Point{X: 180, Y: 120}) {
		t.Fatalf("opened menu origin = %v, want (180, 120)", openOrigin)
	}

	// Start closing: during the 200ms exit transition, the menu remains mounted
	// and must keep its trigger anchor bounds rather than jumping to AnchorAt or (0, 0).
	app.Key("escape")
	if !app.Exists("id:item") {
		t.Fatal("ContextMenu unmounted immediately instead of playing exit transition")
	}
	exitingOrigin := app.Find("role:menu").Frame.Origin
	if exitingOrigin != openOrigin {
		t.Fatalf("exiting menu origin jumped to %v, want preserved %v", exitingOrigin, openOrigin)
	}

	// Finish exit transition.
	app.Advance(250 * time.Millisecond)
	if app.Exists("id:item") {
		t.Fatal("ContextMenu did not unmount after exit transition")
	}

	// Opening programmatically clears stale trigger anchorBounds and uses AnchorAt.
	open.Set(true)
	app.Settle()
	if !app.Exists("id:item") {
		t.Fatal("ContextMenu did not open programmatically")
	}
	progOrigin := app.Find("role:menu").Frame.Origin
	if progOrigin != (core.Point{X: 15, Y: 25}) {
		t.Fatalf("programmatic open menu origin = %v, want AnchorAt (15, 25)", progOrigin)
	}
}

func TestContextMenuNoLongPressAndInputSelectionAnchor(t *testing.T) {
	t.Run("NoLongPress suppresses touch hold while AnchorAt opens programmatically", func(t *testing.T) {
		var open *core.Signal[bool]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, false)
			return base.ContextMenu{
				Open:         open.Get,
				OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
				NoLongPress:  true,
				AnchorAt:     func() core.Point { return core.Point{X: 40, Y: 60} },
				PopupStyle:   core.Style{Width: core.Pt(80), Height: core.Pt(40)},
				Trigger:      core.View{TestID: "row", Style: core.Style{Width: core.Pt(200), Height: core.Pt(60)}},
				Children:     []core.Node{base.MenuItem{Children: []core.Node{core.Text{Content: "Select"}}}},
			}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomPhone}))

		f := app.Touch("id:row", core.Point{X: 20, Y: 20})
		f.Hold(500 * time.Millisecond)
		f.LiftAt(core.Point{X: 20, Y: 20})
		if app.Exists("text:Select") {
			t.Fatal("ContextMenu opened on touch hold despite NoLongPress: true")
		}

		open.Set(true)
		app.Settle()
		if !app.Exists("text:Select") {
			t.Fatal("ContextMenu did not open programmatically")
		}
		if got := app.Find("role:menu").Frame.Origin; got != (core.Point{X: 40, Y: 60}) {
			t.Fatalf("menu origin = %v, want (40, 60)", got)
		}
	})

	t.Run("Input inside ContextMenu anchors beside field rather than occluding text", func(t *testing.T) {
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return core.View{
				Style: core.Style{Width: core.Pt(300), Height: core.Pt(200), Padding: core.Edges{Top: 20}},
				Children: []core.Node{
					base.ContextMenu{
						PopupStyle: core.Style{Width: core.Pt(80), Height: core.Pt(40)},
						Trigger: core.Input{
							TestID:       "field",
							DefaultValue: "selected text",
							Style:        core.Style{Width: core.Pt(200), Height: core.Pt(36)},
						},
						Children: []core.Node{base.MenuItem{Children: []core.Node{core.Text{Content: "Paste"}}}},
					},
				},
			}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

		// Right-click inside the middle of the 36pt-tall input (at local Y=10 -> page Y=30):
		// the menu opens below the field's bottom (Y=56), not over the text at Y=30.
		app.RightClickAt("id:field", core.Point{X: 50, Y: 10})
		if !app.Exists("text:Paste") {
			t.Fatal("input ContextMenu did not open")
		}
		if got := app.Find("role:menu").Frame.Origin; got != (core.Point{X: 50, Y: 56}) {
			t.Fatalf("input ContextMenu origin = %v, want (50, 56) beside field bounds", got)
		}
	})
}

// TestDialogBusyAndTestIDFollowTheirSignals checks that Busy and TestIDFunc change on the dialog's own view while it is open, without mounting it or its content again.
func TestDialogBusyAndTestIDFollowTheirSignals(t *testing.T) {
	for name, dialog := range map[string]func(busy func() bool, id func() string, children []core.Node) core.Node{
		"dialog": func(busy func() bool, id func() string, children []core.Node) core.Node {
			return base.Dialog{Open: func() bool { return true }, Label: "Buy", Busy: busy, TestIDFunc: id, Children: children}
		},
		"sheet": func(busy func() bool, id func() string, children []core.Node) core.Node {
			return base.Sheet{Open: func() bool { return true }, Label: "Buy", Busy: busy, TestIDFunc: id, Children: children}
		},
	} {
		t.Run(name, func(t *testing.T) {
			var buying *core.Signal[bool]
			mounts := 0
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				buying = core.NewSignal(cx, false)
				id := func() string {
					if buying.Get() {
						return "buying"
					}
					return "confirming"
				}
				return dialog(buying.Get, id, []core.Node{core.Func(func(*core.Scope) core.Node { mounts++; return core.Text{Content: "Buy it?"} })})
			})
			app.Settle()
			before := app.Find("id:confirming")
			if before.Props.Busy || before.Props.Role != core.RoleDialog {
				t.Fatalf("as it opens: busy %v, role %v", before.Props.Busy, before.Props.Role)
			}
			buying.Set(true)
			app.Settle()
			if got := app.Find("id:buying"); got.ID != before.ID || !got.Props.Busy || got.Props.Role != core.RoleDialog {
				t.Errorf("while buying: view %v (was %v), busy %v, role %v", got.ID, before.ID, got.Props.Busy, got.Props.Role)
			}
			buying.Set(false)
			app.Settle()
			if got := app.Find("id:confirming"); got.ID != before.ID || got.Props.Busy {
				t.Errorf("once bought: view %v (was %v), busy %v", got.ID, before.ID, got.Props.Busy)
			}
			if mounts != 1 {
				t.Errorf("the content mounted %d times, want once", mounts)
			}
		})
	}
}

func TestPopoverPopupLabel(t *testing.T) {
	t.Run("static", func(t *testing.T) {
		app := startDesktop(t, func(cx *core.Scope) core.Node {
			return base.Popover{
				Label:      "More",
				PopupLabel: "Options",
				TestID:     "trigger",
				Trigger:    core.Text{Content: "More"},
				Children:   []core.Node{base.Button{Label: "Action", TestID: "action", Children: []core.Node{core.Text{Content: "Action"}}}},
			}
		})
		app.Press("id:trigger")
		if got := app.Find("id:trigger").Props.Label; got != "More" {
			t.Fatalf("trigger label = %q, want More", got)
		}
		dialog := app.Find("role:dialog Options")
		if dialog.Props.Label != "Options" {
			t.Fatalf("popup label = %q, want Options", dialog.Props.Label)
		}
	})
	t.Run("reactive", func(t *testing.T) {
		var popupLabel *core.Signal[string]
		mounts := 0
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			popupLabel = core.NewSignal(cx, "Filters")
			return base.Popover{
				Label:          "Open",
				PopupLabelFunc: popupLabel.Get,
				TestID:         "trigger",
				Trigger:        core.Text{Content: "Open"},
				Children: []core.Node{core.Func(func(*core.Scope) core.Node {
					mounts++
					return base.Button{Label: "Apply", TestID: "apply", OnPress: func(core.PressEvent) {}, Children: []core.Node{core.Text{Content: "Apply"}}}
				})},
			}
		}, nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSMacOS}))
		app.Press("id:trigger")
		before := app.Find("role:dialog Filters")
		app.Focus("id:apply")
		app.Post(func() { popupLabel.Set("Filtres") })
		app.Settle()
		after := app.Find("role:dialog Filtres")
		if after.ID != before.ID {
			t.Fatalf("popup remounted on PopupLabelFunc update: %v -> %v", before.ID, after.ID)
		}
		if !app.Find("id:apply").Focused {
			t.Fatal("PopupLabelFunc update lost focus inside the popup")
		}
		if mounts != 1 {
			t.Fatalf("popup content mounted %d times, want 1", mounts)
		}
	})
}
