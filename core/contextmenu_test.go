package core_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// keyMenus starts an app on Linux and returns it with the context menus its views were asked for, by name.
type keyMenus struct {
	names  []string
	events []core.ContextMenuEvent
}

func (m *keyMenus) on(name string, decline bool) func(core.ContextMenuEvent) {
	return func(e core.ContextMenuEvent) {
		m.names, m.events = append(m.names, name), append(m.events, e)
		if decline {
			e.Decline()
		}
	}
}

func (m *keyMenus) take(t *testing.T, app *nsgotest.App, want ...string) core.ContextMenuEvent {
	t.Helper()
	m.names, m.events = nil, nil
	app.Key("shift+f10")
	if len(m.names) != len(want) {
		t.Fatalf("Shift+F10 asked %v, want %v", m.names, want)
	}
	for i := range want {
		if m.names[i] != want[i] {
			t.Fatalf("Shift+F10 asked %v, want %v", m.names, want)
		}
	}
	if len(want) == 0 {
		return core.ContextMenuEvent{}
	}
	e := m.events[len(m.events)-1]
	if !e.Keyboard || e.Pointer != core.PointerUnknown {
		t.Errorf("the event says Keyboard %v, Pointer %v", e.Keyboard, e.Pointer)
	}
	return e
}

func linuxApp(t *testing.T, root func(*core.Scope) core.Node, opts ...nsgotest.Option) *nsgotest.App {
	return nsgotest.Start(t, root, append([]nsgotest.Option{nsgotest.Size(300, 400),
		nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop})}, opts...)...)
}

// A key's menu goes to the nearest view around the focus that has one, as a secondary click's does, and opens beside the view's leading edge (#5752).
func TestKeyOpensTheFocusedViewsContextMenu(t *testing.T) {
	var m keyMenus
	press := func(core.PressEvent) {}
	size := core.Style{Width: core.Pt(100), Height: core.Pt(40)}
	var off *core.Signal[bool]
	app := linuxApp(t, func(cx *core.Scope) core.Node {
		off = core.NewSignal(cx, false)
		return core.View{OnContextMenu: m.on("outer", false), Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
			core.View{OnContextMenu: m.on("inner", true), Style: core.Style{Padding: core.Edges{Top: 20, Left: 30}}, Children: []core.Node{
				core.View{TestID: "plain", OnPress: press, Style: size},
			}},
			core.View{Disabled: off.Get, OnContextMenu: m.on("group", false), Children: []core.Node{
				core.View{TestID: "grouped", OnPress: press, Style: size},
			}},
		}}
	})
	m.take(t, app) // nothing has the focus
	app.Focus("id:plain")
	e := m.take(t, app, "inner", "outer")
	if want := (core.Point{X: 31, Y: 59}); e.PagePosition != want || e.Position != want || !e.Modifiers.Shift {
		t.Errorf("the menu opens at %v (%v in the view), want %v", e.PagePosition, e.Position, want)
	}
	if want := (core.Bounds{Origin: core.Point{X: 30, Y: 20}, Size: core.Size{Height: 40}}); e.Anchor != want {
		t.Errorf("the menu opens beside %v, want %v", e.Anchor, want)
	}
	app.Focus("id:grouped")
	if e := m.take(t, app, "group"); e.Position != (core.Point{X: 1, Y: 39}) {
		t.Errorf("the menu opens at %v in the group, want its bottom leading corner", e.Position)
	}
	app.RightClick("id:grouped")
	if got := m.events[len(m.events)-1]; got.Keyboard {
		t.Error("a secondary click says a key asked")
	}
	app.Post(func() { off.Set(true) })
	m.take(t, app)
}

// What uses the key comes first: a binding, a view hearing keys and a menu item's shortcut.
func TestKeyTakenOpensNoContextMenu(t *testing.T) {
	for _, by := range []string{"nothing", "binding", "view", "menu"} {
		t.Run(by, func(t *testing.T) {
			var m keyMenus
			var used int
			app := linuxApp(t, func(cx *core.Scope) core.Node {
				v := core.View{TestID: "view", OnPress: func(core.PressEvent) {}, OnContextMenu: m.on("view", false), Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}}
				switch by {
				case "binding":
					cx.OnKey("shift+f10", func() { used++ })
				case "view":
					v.OnKeyDown = func(e core.KeyEvent) bool {
						if e.Key != "f10" {
							return false
						}
						used++
						return true
					}
				case "menu":
					cx.SetApplicationMenu([]core.MenuItem{{Label: "File", Items: []core.MenuItem{{Label: "Do", Shortcut: "shift+f10", OnSelect: func() { used++ }}}}})
				}
				return v
			})
			app.Focus("id:view")
			if by == "nothing" {
				m.take(t, app, "view")
				m.names = nil
				app.Key("contextmenu")
				if len(m.names) != 1 {
					t.Errorf("the Menu key asked %v, want the view", m.names)
				}
				return
			}
			m.take(t, app)
			if used != 1 {
				t.Errorf("the key was used %d times, want once", used)
			}
		})
	}
}

// The menu opens by what shows of the view, on its leading side.
func TestKeyContextMenuOpensByWhatShows(t *testing.T) {
	for _, tc := range []struct {
		name string
		rtl  bool
		to   core.Points
		want core.Bounds
	}{
		{"cut at the bottom", false, 0, core.Bounds{Origin: core.Point{X: 0, Y: 60}, Size: core.Size{Height: 40}}},
		{"cut at the top", false, 100, core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Height: 60}}},
		{"scrolled away", false, 200, core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Height: 100}}},
		{"right to left", true, 0, core.Bounds{Origin: core.Point{X: 200, Y: 60}, Size: core.Size{Height: 40}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m keyMenus
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(400), AlignItems: core.AlignStart}, Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, Children: []core.Node{
						core.Scroll{TestID: "scroll", Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, Children: []core.Node{
							core.View{Style: core.Style{Height: core.Pt(60)}},
							core.View{TestID: "tall", OnPress: func(core.PressEvent) {}, OnContextMenu: m.on("tall", false), Style: core.Style{Height: core.Pt(100)}},
							core.View{Style: core.Style{Height: core.Pt(400)}},
						}},
					}},
				}}
			}, nsgotest.Size(300, 400), nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, RTL: tc.rtl}))
			app.Focus("id:tall")
			app.ScrollTo("id:scroll", core.Point{Y: tc.to})
			want, in := tc.want, core.Points(1)
			if tc.rtl {
				want.Origin.X, in = 300, -1 // the page's leading edge is its right
			}
			if e := m.take(t, app, "tall"); e.Anchor != want || e.PagePosition != (core.Point{X: want.Origin.X + in, Y: want.Origin.Y + want.Size.Height - 1}) {
				t.Errorf("the menu opens at %v beside %v, want beside %v", e.PagePosition, e.Anchor, want)
			}
		})
	}
}

// A list that keeps the focus itself opens the menu at its active row and goes to that row's own menu first: the row its ActiveDescendant names, or its topmost selected one that shows.
func TestKeyContextMenuOpensAtTheActiveRow(t *testing.T) {
	var m keyMenus
	var active *core.Signal[*core.Ref]
	var selected *core.Signal[int]
	refs := []*core.Ref{new(core.Ref), new(core.Ref), new(core.Ref), new(core.Ref)}
	app := linuxApp(t, func(cx *core.Scope) core.Node {
		active, selected = core.NewSignal[*core.Ref](cx, nil), core.NewSignal(cx, -1)
		var rows []core.Node
		for i, ref := range refs {
			row := core.View{Ref: ref, Role: core.RoleOption, Selected: func() bool { return selected.Get() == i }, Style: core.Style{Height: core.Pt(30)}}
			if i == 1 {
				row.Children = []core.Node{core.View{OnContextMenu: m.on("row", true), Style: core.Style{Height: core.Pt(30)}}}
			}
			rows = append(rows, row)
		}
		return core.View{TestID: "list", Role: core.RoleListbox, Focusable: func() bool { return true }, ActiveDescendantFunc: active.Get,
			OnContextMenu: m.on("list", false), Style: core.Style{Width: core.Pt(200), Height: core.Pt(100), Overflow: core.Hidden}, Children: rows}
	})
	app.Focus("id:list")
	at := func(when string, top, bottom core.Points, asked ...string) {
		t.Helper()
		if e := m.take(t, app, asked...); e.Anchor.Origin.Y != top || e.PagePosition.Y != bottom-1 {
			t.Errorf("%s: the menu opens beside %v, want from %v to %v", when, e.Anchor, top, bottom)
		}
	}
	at("no row", 0, 100, "list")
	app.Post(func() { selected.Set(2) })
	at("a selected row", 60, 90, "list")
	app.Post(func() { selected.Set(1) })
	at("a selected row with a menu", 30, 60, "row", "list")
	app.Post(func() { active.Set(refs[0]) })
	at("an active row", 0, 30, "list")
	app.Post(func() { active.Set(refs[3]) })
	at("an active row cut", 90, 100, "list")
}

// A view that an open modal covers gets no menu from the key.
func TestKeyOpensNoContextMenuBehindAModal(t *testing.T) {
	var m keyMenus
	var open *core.Signal[bool]
	app := linuxApp(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{OnContextMenu: m.on("page", false), Children: []core.Node{
			core.View{TestID: "behind", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(40)}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Modal{Children: []core.Node{
					core.View{TestID: "inside", OnPress: func(core.PressEvent) {}, Style: core.Style{Height: core.Pt(40)}},
				}}
			}},
		}}
	})
	app.Focus("id:behind")
	m.take(t, app, "page")
	app.Post(func() { open.Set(true) })
	m.take(t, app)
	app.Focus("id:inside")
	m.take(t, app) // nor does one in the modal reach the page's
}

// A row that has the focus, or that assistive technology asks, opens the menu a view in it listens for (#5752).
func TestKeyOpensTheMenuInAFocusedRow(t *testing.T) {
	var m keyMenus
	app := linuxApp(t, func(*core.Scope) core.Node {
		return core.View{Role: core.RoleTree, Children: []core.Node{
			core.View{TestID: "row", Role: core.RoleTreeItem, OnPress: func(core.PressEvent) {}, Children: []core.Node{
				core.View{OnContextMenu: m.on("content", false), Style: core.Style{Width: core.Pt(200), Height: core.Pt(30)}},
			}},
		}}
	})
	app.Focus("id:row")
	m.take(t, app, "content")
}

// An open menu of iOS still runs what is chosen from it once its view reads the same items anew, as a row that follows a poll does, and a menu that reads otherwise is sent again.
func TestSystemContextMenuKeepsItsItems(t *testing.T) {
	var poll *core.Signal[int]
	var danger *core.Signal[bool]
	ran := -1
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		poll, danger = core.NewSignal(cx, 0), core.NewSignal(cx, false)
		return core.View{TestID: "row", IOS: core.IOSViewProps{ContextMenu: func() []core.MenuItem {
			n := poll.Get()
			return []core.MenuItem{{Label: "More", Items: []core.MenuItem{{Label: "Stop", Destructive: danger.Get(), OnSelect: func() { ran = n }}}}}
		}}, Children: []core.Node{core.Text{Content: "Build"}}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.LongPress("text:Build")
	for i := range 2 {
		app.Post(func() { poll.Set(i + 1) })
		app.Settle()
	}
	app.ChoosePopup("More", "Stop")
	if ran != 2 {
		t.Fatalf("the open menu ran the items of poll %d, want the last, 2", ran)
	}
	app.Post(func() { danger.Set(true) })
	app.Settle()
	if m := app.Find("id:row").ContextMenu; len(m) != 1 || !m[0].Items[0].Destructive {
		t.Fatalf("the view has %+v, want a destructive item", m)
	}
}
