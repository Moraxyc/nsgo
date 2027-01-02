package core_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// startPage is a page of stops whose names a signal holds, between the stops "first" and "last", with a slot before "last" that shows the stop "x", and what a test opens over it.
type startPage struct {
	app         *nsgotest.App
	cx          *core.Scope
	names       *core.Signal[[]string]
	slot        *core.Signal[string]
	group, over *core.Signal[bool]
	scope       bool
}

func stopView(id string) core.View {
	return core.View{TestID: id, Focusable: func() bool { return true }, Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}}
}

func startStartPage(t *testing.T, scope bool) *startPage {
	p := &startPage{}
	stops := func() core.Node {
		return core.Each(p.names.Get, func(s string) string { return s }, func(_ *core.Scope, name func() string, _ func() int) core.Node { return stopView(name()) })
	}
	p.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p.cx, p.names, p.slot = cx, core.NewSignalFunc(cx, []string{"a", "b", "c"}, nil), core.NewSignal(cx, "x")
		p.group, p.over = core.NewSignal(cx, true), core.NewSignal(cx, false)
		return core.View{Children: []core.Node{
			stopView("first"),
			core.Show{When: p.group.Get, Then: func(*core.Scope) core.Node {
				return core.View{FocusScope: scope, Children: []core.Node{stops()}}
			}},
			core.Dynamic(func(*core.Scope) core.Node {
				switch s := p.slot.Get(); s {
				case "":
					return nil
				case "progress":
					return core.View{TestID: s, Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}}
				default:
					return stopView(s)
				}
			}),
			core.Show{When: p.over.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Children: []core.Node{stopView("toast")}}
			}},
			stopView("last"),
			core.View{TestID: "blank", Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}, NoFocus: true, OnPress: func(core.PressEvent) {}},
		}}
	}, nsgotest.Size(200, 600), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	return p
}

func (p *startPage) focused() string {
	for _, id := range []string{"first", "a", "b", "c", "d", "x", "cancel", "toast", "last"} {
		if v := p.app.Query("id:" + id); len(v) > 0 && v[0].Focused {
			return id
		}
	}
	return ""
}

func (p *startPage) remove(names ...string) {
	p.names.Set(slices.DeleteFunc(slices.Clone(p.names.GetUntracked()), func(s string) bool { return slices.Contains(names, s) }))
	p.app.Settle()
}

// Tab, Shift+Tab and MoveFocus go on from where the focused view was once it left the tree, as browsers' Tab does, and nothing takes the focus by itself.
func TestFocusGoesOnFromTheRemovedView(t *testing.T) {
	for _, c := range []struct {
		name       string
		focus      string
		leave      func(p *startPage)
		next, prev string
	}{
		{"keyed row", "b", func(p *startPage) { p.remove("b") }, "c", "a"},
		{"first row", "a", func(p *startPage) { p.remove("a") }, "b", "first"},
		{"last row", "c", func(p *startPage) { p.remove("c") }, "x", "b"},
		{"the row before it too", "c", func(p *startPage) { p.remove("b", "c") }, "x", "a"},
		{"every row", "b", func(p *startPage) { p.remove("a", "b", "c") }, "x", "first"},
		{"the rows around it later", "b", func(p *startPage) { p.remove("b"); p.remove("a"); p.remove("c") }, "x", "first"},
		{"a row in its place later", "b", func(p *startPage) { p.remove("b"); p.names.Set([]string{"a", "d", "c"}); p.app.Settle() }, "d", "a"},
		{"replaced with no stop", "x", func(p *startPage) { p.slot.Set("progress"); p.app.Settle() }, "last", "c"},
		{"replaced with a stop", "x", func(p *startPage) { p.slot.Set("cancel"); p.app.Settle() }, "cancel", "c"},
		{"replaced, then shown again", "x", func(p *startPage) { p.slot.Set("progress"); p.app.Settle(); p.slot.Set("x"); p.app.Settle() }, "x", "c"},
		{"taken away", "x", func(p *startPage) { p.slot.Set(""); p.app.Settle() }, "last", "c"},
		{"with its parent", "b", func(p *startPage) { p.group.Set(false); p.app.Settle() }, "x", "first"},
		{"its parent later", "b", func(p *startPage) { p.remove("b"); p.group.Set(false); p.app.Settle() }, "x", "first"},
		{"overlay", "toast", func(p *startPage) { p.over.Set(false); p.app.Settle() }, "first", "last"},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, by := range []struct {
				name string
				move func(p *startPage, back bool)
			}{
				{"Tab", func(p *startPage, back bool) {
					if back {
						p.app.Key("shift+tab")
					} else {
						p.app.Key("tab")
					}
				}},
				{"MoveFocus", func(p *startPage, back bool) {
					dir := core.FocusDirNext
					if back {
						dir = core.FocusDirPrev
					}
					if !core.MoveFocus(p.cx, dir, true) {
						t.Error("MoveFocus moves nothing")
					}
					p.app.Settle()
				}},
			} {
				for _, back := range []bool{false, true} {
					p := startStartPage(t, false)
					if c.focus == "toast" {
						p.over.Set(true)
						p.app.Settle()
					}
					p.app.Focus("id:" + c.focus)
					if got := p.focused(); got != c.focus {
						t.Fatalf("focus is on %q, want %q", got, c.focus)
					}
					c.leave(p)
					if got := p.focused(); got != "" {
						t.Fatalf("%q took the focus by itself", got)
					}
					want := c.next
					if back {
						want = c.prev
					}
					if by.move(p, back); p.focused() != want {
						t.Errorf("%s, back %v: focus is on %q, want %q", by.name, back, p.focused(), want)
					}
				}
			}
		})
	}
}

// A directional move goes by the rect of the view that left, and at the edge without wrap it still takes the nearest stop, as nothing has the focus.
func TestFocusDirectionGoesOnFromTheRemovedRect(t *testing.T) {
	for _, c := range []struct {
		remove, want string
		dir          core.FocusDirection
	}{
		{"b", "c", core.FocusDirDown},
		{"b", "a", core.FocusDirUp},
		{"e", "f", core.FocusDirDown},
		{"e", "d", core.FocusDirUp},
		{"e", "b", core.FocusDirLeft},
		{"b", "e", core.FocusDirRight},
		{"f", "e", core.FocusDirDown},
	} {
		var cx *core.Scope
		var gone *core.Signal[string]
		cell := func(id string) core.Node {
			return core.Show{When: func() bool { return gone.Get() != id }, Then: func(*core.Scope) core.Node { return stopView(id) },
				Else: func(*core.Scope) core.Node {
					return core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}}
				}}
		}
		app := nsgotest.Start(t, func(s *core.Scope) core.Node {
			cx, gone = s, core.NewSignal(s, "")
			return core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{
				core.View{Children: []core.Node{cell("a"), cell("b"), cell("c")}},
				core.View{Children: []core.Node{cell("d"), cell("e"), cell("f")}},
			}}
		}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Focus("id:" + c.remove)
		gone.Set(c.remove)
		app.Settle()
		core.MoveFocus(cx, c.dir, false)
		app.Settle()
		if v := app.Query("id:" + c.want); len(v) != 1 || !v[0].Focused {
			t.Errorf("from %s's place, direction %v does not reach %s:\n%s", c.remove, c.dir, c.want, app.Dump())
		}
	}
}

// An element taken out and put back elsewhere in one turn keeps the focus and leaves no place behind.
func TestAFocusedElementThatMovesLeavesNoPlace(t *testing.T) {
	var cx *core.Scope
	var moved, from, to *core.Element
	app := nsgotest.Start(t, func(s *core.Scope) core.Node {
		cx = s
		moved, from, to = core.NewElement(s, stopView("moved")), core.NewElement(s, core.View{}), core.NewElement(s, core.View{})
		from.Insert(moved, nil)
		return core.View{Children: []core.Node{stopView("first"), from, stopView("middle"), to, stopView("last")}}
	}, nsgotest.Size(200, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Focus("id:moved")
	from.Remove(moved)
	to.Insert(moved, nil)
	app.Settle()
	if v := app.Query("id:moved"); len(v) != 1 || !v[0].Focused {
		t.Fatalf("the element lost the focus:\n%s", app.Dump())
	}
	cx.DismissKeyboard()
	app.Settle()
	if app.Key("tab"); !app.Query("id:first")[0].Focused {
		t.Errorf("Tab goes on from a place no view left:\n%s", app.Dump())
	}
}

// Content a Holder keeps leaves its place behind as it is hidden, and none as it moves to another.
func TestFocusGoesOnFromHeldContent(t *testing.T) {
	for _, c := range []struct {
		name     string
		at, then int
		want     string
	}{{"hidden", 0, 2, "middle"}, {"moved", 0, 1, "last"}} {
		var at *core.Signal[int]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			at = core.NewSignal(cx, c.at)
			held := core.NewHolder(cx, func(*core.Scope) core.Node { return stopView("held") })
			place := func(i int) core.Node {
				return core.Show{When: func() bool { return at.Get() == i }, Then: func(*core.Scope) core.Node { return held.Place() }}
			}
			return core.View{Children: []core.Node{stopView("first"), place(0), stopView("middle"), place(1), stopView("last")}}
		}, nsgotest.Size(200, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Focus("id:held")
		at.Set(c.then)
		app.Settle()
		if app.Key("tab"); !app.Query("id:" + c.want)[0].Focused {
			t.Errorf("%s: Tab does not reach %s:\n%s", c.name, c.want, app.Dump())
		}
	}
}

// What takes the focus since, or a press elsewhere, ends the place: with the focus nowhere, Tab starts at the first stop again.
func TestFocusStartEnds(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(p *startPage)
	}{
		{"another view takes the focus", func(p *startPage) { p.app.Focus("id:last"); p.cx.DismissKeyboard() }},
		{"press on nothing", func(p *startPage) { p.app.Press("id:blank") }},
	} {
		p := startStartPage(t, false)
		p.app.Press("id:blank") // the place ends with a press though the last input was one
		p.app.Focus("id:b")
		p.remove("b")
		c.end(p)
		p.app.Settle()
		if got := p.focused(); got != "" {
			t.Fatalf("%s: focus is on %q, want none", c.name, got)
		}
		if p.app.Key("tab"); p.focused() != "first" {
			t.Errorf("%s: Tab reaches %q, want first", c.name, p.focused())
		}
	}
}

// The place a view left within a FocusScope keeps Tab and MoveFocus in the scope.
func TestFocusStartStaysInItsScope(t *testing.T) {
	for _, move := range []func(p *startPage){
		func(p *startPage) { p.app.Key("tab") },
		func(p *startPage) { core.MoveFocus(p.cx, core.FocusDirNext, true); p.app.Settle() },
	} {
		p := startStartPage(t, true)
		p.app.Focus("id:c")
		p.remove("c")
		if move(p); p.focused() != "a" {
			t.Errorf("focus is on %q, want a", p.focused())
		}
	}
}

// A list keeps a removed row's cell for others, and Tab goes on from the row's place all the same.
func TestFocusGoesOnFromTheRemovedListRow(t *testing.T) {
	for _, c := range []struct {
		key  string
		want int
	}{{"tab", 2}, {"shift+tab", 0}} {
		f := startFocusList(t, 3, true, false)
		f.focus(t, 1)
		f.remove(1)
		f.app.Settle()
		if f.app.Key(c.key); !f.refs[c.want].HoldsFocus() {
			t.Errorf("%s does not reach row %d:\n%s", c.key, c.want, f.app.Dump())
		}
	}
}

// A long list shows other rows in the removed row's cell at once, and Tab and Shift+Tab still go to the rows after and before it.
func TestFocusGoesOnFromTheRemovedRowOfALongList(t *testing.T) {
	without := func(f *focusList, ids ...int) {
		f.rows.Set(slices.DeleteFunc(slices.Clone(f.rows.GetUntracked()), func(i int) bool { return slices.Contains(ids, i) }))
		f.app.Settle()
	}
	for _, count := range []int{100, 6000} {
		for _, c := range []struct {
			name            string
			from            core.Points // scrolled to before
			row, next, prev int
			change          func(f *focusList)
		}{
			{"removed", 0, 3, 4, 2, func(f *focusList) { without(f, 3) }},
			{"removed after a scroll", 1000, 22, 23, 21, func(f *focusList) { without(f, 22) }},
			{"the first row", 0, 0, 1, -1, func(f *focusList) { without(f, 0) }},
			{"with the rows around it", 0, 3, 5, 1, func(f *focusList) { without(f, 2, 3, 4) }},
			{"the rows around it later", 0, 3, 5, 1, func(f *focusList) { without(f, 3); without(f, 2); without(f, 4) }},
			{"with a row far away", 0, 3, 4, 2, func(f *focusList) { without(f, 3, 60) }},
			{"rows put before it later", 0, 3, 4, 2, func(f *focusList) {
				without(f, 3)
				f.rows.Set(slices.Insert(slices.Clone(f.rows.GetUntracked()), 0, 9000, 9001))
				f.app.Settle()
			}},
			{"a row in its place later", 0, 3, 9000, 2, func(f *focusList) {
				without(f, 3)
				f.rows.Set(slices.Insert(slices.Clone(f.rows.GetUntracked()), 3, 9000))
				f.app.Settle()
			}},
			{"scrolled away and back", 0, 3, 4, 2, func(f *focusList) {
				without(f, 3)
				f.list.ScrollTo(core.Point{Y: 2000}, false)
				f.app.Settle()
				f.list.ScrollTo(core.Point{}, false)
				f.app.Settle()
			}},
		} {
			for _, back := range []bool{false, true} {
				if back && c.prev < 0 {
					continue
				}
				t.Run(fmt.Sprintf("%s of %d, back %v", c.name, count, back), func(t *testing.T) {
					f := startFocusList(t, count, true, false)
					f.list.ScrollTo(core.Point{Y: c.from}, false)
					f.app.Settle()
					f.focus(t, c.row)
					c.change(f)
					key, want := "tab", c.next
					if back {
						key, want = "shift+tab", c.prev
					}
					if f.app.Key(key); !f.refs[want].HoldsFocus() {
						t.Errorf("%s does not reach row %d:\n%s", key, want, f.app.Dump())
					}
				})
			}
		}
	}
}

// After Return blurs a text field, Tab and MoveFocus continue from the field
// rather than starting over at the window's first control, until something else
// takes focus or a pointer press ends the starting point.
func TestFocusGoesOnAfterReturnBlursField(t *testing.T) {
	focusedID := func(app *nsgotest.App, ids ...string) string {
		for _, id := range ids {
			if v := app.Query("id:" + id); len(v) > 0 && v[0].Focused {
				return id
			}
		}
		return ""
	}
	for _, withSubmit := range []bool{true, false} {
		name := "without OnSubmit"
		if withSubmit {
			name = "with OnSubmit"
		}
		t.Run(name, func(t *testing.T) {
			var cx *core.Scope
			app := nsgotest.Start(t, func(s *core.Scope) core.Node {
				cx = s
				text := core.NewSignal(s, "")
				in := core.Input{
					TestID: "field", Value: text.Get, OnChange: text.Set,
					Style: core.Style{Width: core.Pt(180), Height: core.Pt(30)},
				}
				if withSubmit {
					in.OnSubmit = func(string) {}
				}
				return core.View{Children: []core.Node{
					stopView("one"),
					in,
					stopView("two"),
					stopView("three"),
					core.View{TestID: "blank", Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}, NoFocus: true, OnPress: func(core.PressEvent) {}},
				}}
			}, nsgotest.Size(240, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
			ids := []string{"one", "field", "two", "three"}

			// Tab continues from field to two after Return blurs it.
			app.Focus("id:field")
			app.Type("id:field", "hello")
			app.Key("enter")
			if got := focusedID(app, ids...); got != "" {
				t.Fatalf("after Return, focus is on %q, want none", got)
			}
			app.Key("tab")
			if got := focusedID(app, ids...); got != "two" {
				t.Errorf("after Return, Tab reached %q, want two", got)
			}

			// MoveFocus(FocusDirNext) also continues from field to two.
			app.Focus("id:field")
			app.Key("enter")
			if !core.MoveFocus(cx, core.FocusDirNext, true) {
				t.Fatal("MoveFocus returned false")
			}
			app.Settle()
			if got := focusedID(app, ids...); got != "two" {
				t.Errorf("after Return, MoveFocus(Next) reached %q, want two", got)
			}

			// Pointer press ends the starting point so Tab starts at one again.
			app.Focus("id:field")
			app.Key("enter")
			app.Press("id:blank")
			app.Key("tab")
			if got := focusedID(app, ids...); got != "one" {
				t.Errorf("after Return + pointer press, Tab reached %q, want one", got)
			}
		})
	}

	t.Run("inside FocusScope", func(t *testing.T) {
		app := nsgotest.Start(t, func(s *core.Scope) core.Node {
			return core.View{Children: []core.Node{
				stopView("outer"),
				core.View{FocusScope: true, Children: []core.Node{
					stopView("in-first"),
					core.Input{TestID: "in-field", Style: core.Style{Width: core.Pt(160), Height: core.Pt(30)}},
				}},
			}}
		}, nsgotest.Size(240, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Focus("id:in-field")
		app.Key("enter")
		app.Key("tab")
		if got := focusedID(app, "outer", "in-first", "in-field"); got != "in-first" {
			t.Errorf("after Return in last FocusScope field, Tab reached %q, want in-first", got)
		}
	})

	t.Run("OnSubmit removes field", func(t *testing.T) {
		app := nsgotest.Start(t, func(s *core.Scope) core.Node {
			show := core.NewSignal(s, true)
			return core.View{Children: []core.Node{
				stopView("one"),
				core.Show{When: show.Get, Then: func(*core.Scope) core.Node {
					return core.Input{
						TestID:   "field",
						OnSubmit: func(string) { show.Set(false) },
						Style:    core.Style{Width: core.Pt(160), Height: core.Pt(30)},
					}
				}},
				stopView("two"),
			}}
		}, nsgotest.Size(240, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Focus("id:field")
		app.Key("enter")
		app.Key("tab")
		if got := focusedID(app, "one", "field", "two"); got != "two" {
			t.Errorf("after OnSubmit removed field, Tab reached %q, want two", got)
		}
	})

	t.Run("SubmitBehaviorSubmit does not set starting point on later DismissKeyboard", func(t *testing.T) {
		var cx *core.Scope
		app := nsgotest.Start(t, func(s *core.Scope) core.Node {
			cx = s
			return core.View{Children: []core.Node{
				stopView("one"),
				core.Input{
					TestID:         "field",
					SubmitBehavior: core.SubmitBehaviorSubmit,
					OnSubmit:       func(string) {},
					Style:          core.Style{Width: core.Pt(160), Height: core.Pt(30)},
				},
				stopView("two"),
			}}
		}, nsgotest.Size(240, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Focus("id:field")
		app.Key("enter")
		if got := focusedID(app, "one", "field", "two"); got != "field" {
			t.Fatalf("SubmitBehaviorSubmit lost focus: %q", got)
		}
		cx.DismissKeyboard()
		app.Settle()
		app.Key("tab")
		if got := focusedID(app, "one", "field", "two"); got != "one" {
			t.Errorf("after DismissKeyboard, Tab reached %q, want one", got)
		}
	})
}
