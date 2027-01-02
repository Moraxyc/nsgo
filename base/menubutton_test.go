package base

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func menuButtonApp(log *[]string, disabled func() bool) func(*core.Scope) core.Node {
	item := func(label string) core.MenuItem {
		return core.MenuItem{Label: label, OnSelect: func() { *log = append(*log, label) }}
	}
	return func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(10)}, Children: []core.Node{
			MenuButton{
				TestID: "sort", Label: "Sort", Disabled: disabled,
				Style: core.Style{Width: core.Pt(80), Height: core.Pt(30)},
				Items: func() []core.MenuItem {
					return []core.MenuItem{item("Name"), item("Date"), {Separator: true}, item("Size")}
				},
				OnClose: func() { *log = append(*log, "closed") },
			},
		}}
	}
}

func TestMenuButtonOpensThePopupMenuBelowIt(t *testing.T) {
	for _, os := range []core.OS{core.OSMacOS, core.OSAndroid} {
		var log []string
		app := nsgotest.Start(t, menuButtonApp(&log, nil), nsgotest.Environment(core.Environment{OS: os}))
		app.Press("id:sort")
		if len(app.PopupMenu) != 4 || app.PopupMenu[0].Label != "Name" || app.PopupMenu[3].Label != "Size" {
			t.Fatalf("%v: menu = %+v", os, app.PopupMenu)
		}
		if app.PopupAt != (core.Point{X: 10, Y: 40}) {
			t.Errorf("%v: the menu opens at %v, want the button's bottom-left corner", os, app.PopupAt)
		}
		if b := app.Find("id:sort"); len(b.Menu) != 0 {
			t.Errorf("%v: the view has a menu of its own: %+v", os, b.Menu)
		}
		app.ChoosePopup("Date")
		if !slices.Equal(log, []string{"Date", "closed"}) {
			t.Errorf("%v: log = %q", os, log)
		}
	}
}

func TestMenuButtonOnIOSGivesItsViewTheMenu(t *testing.T) {
	var log []string
	app := nsgotest.Start(t, menuButtonApp(&log, nil), nsgotest.Environment(core.Environment{OS: core.OSIOS}))
	b := app.Find("id:sort")
	if len(b.Menu) != 4 || b.Menu[0].Label != "Name" || !b.Menu[2].Separator || b.Menu[3].Label != "Size" {
		t.Fatalf("view menu = %+v", b.Menu)
	}
	// iOS's button over the view opens it: the app's press opens no popup of its own.
	app.Press("id:sort")
	if len(app.PopupMenu) != 4 || app.PopupAt != (core.Point{X: 10, Y: 40}) {
		t.Fatalf("menu = %+v at %v", app.PopupMenu, app.PopupAt)
	}
	app.ChoosePopup("Size")
	if !slices.Equal(log, []string{"Size", "closed"}) {
		t.Errorf("log = %q", log)
	}

	// Dismissing without choosing still reports OnClose once.
	app.Press("id:sort")
	if len(app.PopupMenu) != 4 {
		t.Fatalf("reopened menu = %+v", app.PopupMenu)
	}
	app.ClosePopup()
	if !slices.Equal(log, []string{"Size", "closed", "closed"}) {
		t.Errorf("after ClosePopup, log = %q", log)
	}
}

func TestMenuButtonOnIOSOpensFromHardwareKeyboard(t *testing.T) {
	var (
		log []string
		ref core.Ref
	)
	item := func(label string) core.MenuItem {
		return core.MenuItem{Label: label, OnSelect: func() { log = append(log, label) }}
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(10)}, Children: []core.Node{
			MenuButton{
				Ref: &ref, TestID: "sort", Label: "Sort",
				Style: core.Style{Width: core.Pt(80), Height: core.Pt(30)},
				Items: func() []core.MenuItem {
					return []core.MenuItem{item("Name"), item("Date")}
				},
				OnClose: func() { log = append(log, "closed") },
			},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS}))
	app.Post(func() { ref.Focus() })
	app.Settle()

	app.Key("space")
	if len(app.PopupMenu) != 2 || len(log) != 0 {
		t.Fatalf("after Space: menu = %+v, log = %q", app.PopupMenu, log)
	}
	app.ClosePopup()
	if !slices.Equal(log, []string{"closed"}) {
		t.Fatalf("after Space + ClosePopup: log = %q", log)
	}

	app.Key("enter")
	if len(app.PopupMenu) != 2 {
		t.Fatalf("after Enter: menu = %+v", app.PopupMenu)
	}
	app.ChoosePopup("Date")
	if !slices.Equal(log, []string{"closed", "Date", "closed"}) {
		t.Fatalf("after Enter + ChoosePopup: log = %q", log)
	}
}

func TestMenuButtonDisabledOpensNothing(t *testing.T) {
	for _, os := range []core.OS{core.OSIOS, core.OSMacOS} {
		var log []string
		app := nsgotest.Start(t, menuButtonApp(&log, func() bool { return true }), nsgotest.Environment(core.Environment{OS: os}))
		if b := app.Find("id:sort"); len(b.Menu) != 0 || !b.Props.Disabled {
			t.Fatalf("%v: disabled button = %+v, menu %+v", os, b.Props, b.Menu)
		}
	}
}

func TestMenuButtonCarriesItemSubtitle(t *testing.T) {
	appFn := func(*core.Scope) core.Node {
		return MenuButton{
			TestID: "arrange", Label: "Arrange",
			Style: core.Style{Width: core.Pt(80), Height: core.Pt(30)},
			Items: func() []core.MenuItem {
				return []core.MenuItem{
					{Label: "Share", Subtitle: "AirDrop, Messages, Mail", OnSelect: func() {}},
					{Label: "More", Subtitle: "ignored", Items: []core.MenuItem{
						{Label: "Export", Subtitle: "PDF", OnSelect: func() {}},
					}},
				}
			},
		}
	}
	mac := nsgotest.Start(t, appFn, nsgotest.Environment(core.Environment{OS: core.OSMacOS}))
	mac.Press("id:arrange")
	if got := mac.PopupMenu[0].Subtitle; got != "AirDrop, Messages, Mail" {
		t.Fatalf("macOS PopupMenu[0].Subtitle = %q", got)
	}
	if got := mac.PopupMenu[1].Subtitle; got != "" {
		t.Fatalf("macOS submenu kept Subtitle = %q", got)
	}
	if got := mac.PopupMenu[1].Items[0].Subtitle; got != "PDF" {
		t.Fatalf("macOS nested action Subtitle = %q", got)
	}

	ios := nsgotest.Start(t, appFn, nsgotest.Environment(core.Environment{OS: core.OSIOS}))
	b := ios.Find("id:arrange")
	if got := b.Menu[0].Subtitle; got != "AirDrop, Messages, Mail" || b.Menu[1].Subtitle != "" || b.Menu[1].Items[0].Subtitle != "PDF" {
		t.Fatalf("iOS view menu subtitles = %+v", b.Menu)
	}
}

func TestMenuButtonInADynamicRunAgainAnswersItsNewMenu(t *testing.T) {
	var (
		log  []string
		run  *core.Signal[int]
		app  *nsgotest.App
		last = "none"
	)
	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		run = core.NewSignal(cx, 0)
		return core.Dynamic(func(*core.Scope) core.Node {
			n := run.Get()
			b := MenuButton{TestID: "more", Label: "More", Style: core.Style{Width: core.Pt(80), Height: core.Pt(30)}}
			if n < 2 {
				b.Items = func() []core.MenuItem {
					return []core.MenuItem{{Label: "Rename", OnSelect: func() { log = append(log, last) }}}
				}
				b.OnClose = func() { log = append(log, "closed:"+last) }
			}
			return b
		})
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS}))
	id := app.Find("id:more").ID
	app.Post(func() { last = "second"; run.Set(1) })
	app.Settle()
	if app.Find("id:more").ID != id {
		t.Fatal("the run made the button's view again")
	}
	app.Press("id:more")
	app.ChoosePopup("Rename")
	if !slices.Equal(log, []string{"second", "closed:second"}) {
		t.Fatalf("choosing the item after the run ran %q", log)
	}
	app.Post(func() { run.Set(2) })
	app.Settle()
	if b := app.Find("id:more"); len(b.Menu) != 0 {
		t.Fatalf("a run with no items left the view's menu %+v", b.Menu)
	}
}
