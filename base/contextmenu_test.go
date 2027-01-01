package base_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A key opens the menu below the focused view with its first item focused, the pointer at the pointer with none, and closing gives the focus back (#5752).
func TestContextMenuOpensFromTheKeyboard(t *testing.T) {
	chosen := ""
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		item := func(name string) core.Node {
			return base.MenuItem{TestID: name, OnSelect: func() { chosen = name }, Children: []core.Node{core.Text{Content: name}}}
		}
		return core.View{Style: core.Style{Padding: core.All(20)}, Children: []core.Node{
			base.ContextMenu{PopupStyle: core.Style{Width: core.Pt(120)}, Children: []core.Node{item("open"), item("delete")},
				Trigger: core.View{Children: []core.Node{
					core.View{TestID: "first", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)}},
					core.View{TestID: "second", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)}},
				}}},
		}}
	}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	app.Focus("id:second")
	app.Key("shift+f10")
	if !app.Find("id:open").Focused {
		t.Fatal("the menu a key opened does not focus its first item")
	}
	if b, v := app.Find("id:open").Bounds(), app.Find("id:second").Bounds(); b.Origin.Y < v.Origin.Y+v.Size.Height || b.Origin.Y > v.Origin.Y+v.Size.Height+20 || b.Origin.X < v.Origin.X || b.Origin.X > v.Origin.X+20 {
		t.Errorf("the menu's first item is at %v, want just below the focused view's %v", b, v)
	}
	app.Key("shift+f10") // the menu's items have none
	if !app.Exists("id:open") {
		t.Error("the key closed the open menu")
	}
	app.Key("escape")
	if !app.Find("id:second").Focused {
		t.Error("closing the menu did not give the focus back")
	}
	app.Key("shift+f10")
	app.Key("down")
	app.Key("enter")
	if chosen != "delete" || !app.Find("id:second").Focused {
		t.Errorf("the keys chose %q, the focus back on the view: %v", chosen, app.Find("id:second").Focused)
	}
	app.RightClick("id:first")
	if app.Find("id:open").Focused {
		t.Error("the menu a secondary click opened focuses an item")
	}
}

// A trigger with IOS.ContextMenu opens iOS's menu there, not its Children, which the other systems and a field in it open; Disabled takes both away.
func TestContextMenuOpensIOSOwn(t *testing.T) {
	ios := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}
	for name, c := range map[string]struct {
		env           core.Environment
		system, drawn bool
	}{
		"iOS":     {env: ios, system: true},
		"watch":   {env: core.Environment{OS: core.OSIOS, Idiom: core.IdiomWatch}, drawn: true},
		"Android": {env: core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}, drawn: true},
		"macOS":   {env: core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}, drawn: true},
	} {
		chosen := false
		menu := func(disabled bool) core.Node {
			return base.ContextMenu{TestID: "row", Disabled: disabled, Trigger: core.View{Children: []core.Node{core.Text{Content: "photo", TestID: "photo"}, core.Input{TestID: "note", Label: "Note"}}},
				IOS:      core.IOSViewProps{ContextMenu: func() []core.MenuItem { return []core.MenuItem{{Label: "Share", OnSelect: func() { chosen = true }}} }},
				Children: []core.Node{base.MenuItem{TestID: "drawn", Children: []core.Node{core.Text{Content: "Share"}}}}}
		}
		if app := nsgotest.Start(t, func(*core.Scope) core.Node { return menu(true) }, nsgotest.Environment(c.env)); len(app.FindMounted("id:row").ContextMenu) > 0 {
			t.Errorf("%s: a disabled one has iOS's menu", name)
		}
		app := nsgotest.Start(t, func(*core.Scope) core.Node { return menu(false) }, nsgotest.Environment(c.env))
		app.RightClick("id:photo")
		if system, drawn := len(app.PopupMenu) > 0, app.Exists("id:drawn"); system != c.system || drawn != c.drawn {
			t.Errorf("%s: opened iOS's menu %v and its own %v, want %v and %v", name, system, drawn, c.system, c.drawn)
		}
		if !c.system {
			continue
		}
		app.ChoosePopup("Share")
		if !chosen {
			t.Errorf("%s: the item did not run", name)
		}
		app.RightClick("id:note")
		if app.PopupMenu != nil || !app.Exists("id:drawn") {
			t.Errorf("%s: the field opened iOS's menu %v, its own %v", name, app.PopupMenu != nil, app.Exists("id:drawn"))
		}
	}
}

// A list's and a tree's keys select rows while the list keeps the focus: the key opens the selected row's own menu at it.
func TestContextMenuKeyOpensTheSelectedRowsMenu(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	menu := func(name string) core.Node {
		return base.ContextMenu{Trigger: core.Text{Content: name, TestID: "row-" + name, Style: core.Style{Height: core.Pt(30)}},
			Children: []core.Node{base.MenuItem{TestID: "menu-" + name, Children: []core.Node{core.Text{Content: "Rename " + name}}}}}
	}
	for _, kind := range []string{"list", "tree"} {
		t.Run(kind, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				var n core.Node
				if kind == "list" {
					n = base.List{TestID: "rows", Count: func() int { return len(names) }, Selection: base.NewSelection(cx, false), Style: core.Style{Height: core.Pt(200)},
						Row: func(_ *core.Scope, r core.ListRow) core.Node { return menu(names[r.Index()]) }}
				} else {
					n = base.Tree{TestID: "rows", Style: core.Style{Height: core.Pt(200)}, Items: func() []base.TreeItem {
						return []base.TreeItem{{ID: "a", Label: "a"}, {ID: "b", Label: "b"}, {ID: "c", Label: "c"}, {ID: "d", Label: "d"}}
					}, RenderItem: func(e base.TreeEntry) core.Node { return menu(e.Label) }}
				}
				return core.View{Style: core.Style{Width: core.Pt(300)}, Children: []core.Node{n}}
			}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
			app.Focus("id:rows")
			app.Key("down")
			app.Key("down")
			app.Key("shift+f10")
			if !app.Exists("id:menu-b") {
				t.Fatalf("the key did not open b's menu\n%s", app.Dump())
			}
			row := app.Find("id:row-b").Bounds()
			if b := app.Find("id:menu-b").Bounds(); b.Origin.Y < row.Origin.Y+row.Size.Height || b.Origin.Y > row.Origin.Y+row.Size.Height+20 {
				t.Errorf("the menu's item is at %v, want just below the row's %v", b, row)
			}
			app.Key("escape")
			if !app.Find("id:rows").Focused {
				t.Error("closing the menu did not give the list the focus back")
			}
		})
	}
}

// A key's request the app refuses leaves nothing behind: the menu a resting finger opens next focuses no item.
func TestContextMenuForgetsARefusedKey(t *testing.T) {
	var asked []base.Reason
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, false)
		return base.ContextMenu{Open: open.Get, OnOpenChange: func(o bool, r base.Reason) {
			asked = append(asked, r)
			if r != base.ReasonContextMenu {
				open.Set(o)
			}
		}, Trigger: core.View{TestID: "trigger", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}},
			Children: []core.Node{base.MenuItem{TestID: "open", Children: []core.Node{core.Text{Content: "Open"}}}}}
	}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomTablet}))
	app.Focus("id:trigger")
	app.Key("shift+f10")
	if len(asked) != 1 || app.Exists("id:open") {
		t.Fatalf("the key asked %v, want once and the menu closed", asked)
	}
	f := app.Touch("id:trigger", core.Point{X: 40, Y: 40})
	f.Hold(500 * time.Millisecond)
	f.Lift()
	if len(asked) != 2 || asked[1] != base.ReasonLongPress || !app.Exists("id:open") {
		t.Fatalf("holding asked %v, want the menu opened by it", asked)
	}
	if app.Find("id:open").Focused {
		t.Error("the menu a finger opened focuses its first item")
	}
}
