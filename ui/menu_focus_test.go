package ui

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// menuOpener is a page with a menu whose items open, by their TestIDs: a dialog ("rename"), a dialog that focuses its first control itself ("plain"), a dialog after an await ("later"), a dialog from a submenu ("deep"), a second menu ("second") and a select ("select").
func menuOpener(controlled bool) func(cx *core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		menu, rename, plain := core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, false)
		second, pick := core.NewSignal(cx, false), core.NewSignal(cx, false)
		more := Menu{TestID: "more", Trigger: Button{Text: "More"}, Children: []core.Node{
			MenuItem{TestID: "rename", Text: "Rename", OnSelect: func() { rename.Set(true) }},
			MenuItem{TestID: "plain", Text: "Archive", OnSelect: func() { plain.Set(true) }},
			MenuItem{TestID: "later", Text: "Share", OnSelect: func() {
				// The menu closes meanwhile and would take a timer of its own with it.
				cx.Run(func() { cx.AfterFunc(time.Second, func() { rename.Set(true) }) })
			}},
			MenuItem{TestID: "second", Text: "Sort", OnSelect: func() { second.Set(true) }},
			MenuItem{TestID: "select", Text: "Fruit", OnSelect: func() { pick.Set(true) }},
			Submenu{TestID: "sub", Text: "Advanced", Children: []core.Node{
				MenuItem{TestID: "deep", Text: "Rename all", OnSelect: func() { rename.Set(true) }},
			}},
		}}
		if controlled {
			more.Open, more.OnOpenChange = menu.Get, func(open bool, _ base.Reason) { menu.Set(open) }
		}
		return core.View{Style: core.Style{Gap: 8, AlignItems: core.AlignStart}, Children: []core.Node{
			more,
			Dialog{TestID: "dialog", Title: "Rename", Open: rename.Get, OnOpenChange: func(open bool, _ base.Reason) { rename.Set(open) },
				Children: []core.Node{Input{TestID: "name", Label: "Name", AutoFocus: true}}},
			Dialog{TestID: "dialog", Title: "Archive", Open: plain.Get, OnOpenChange: func(open bool, _ base.Reason) { plain.Set(open) },
				Children: []core.Node{Button{TestID: "ok", Text: "Archive"}}},
			Menu{TestID: "sort", Trigger: Button{Text: "Sort by"}, Open: second.Get, OnOpenChange: func(open bool, _ base.Reason) { second.Set(open) },
				Children: []core.Node{MenuItem{TestID: "date", Text: "Date"}}},
			base.Select{TestID: "fruit", Label: "Fruit", Trigger: core.Text{Content: "Pick"}, Open: pick.Get, OnOpenChange: func(open bool, _ base.Reason) { pick.Set(open) },
				Items:      func() []base.SelectItem { return []base.SelectItem{{Value: "apple", Title: "Apple"}} },
				Searchable: func() bool { return true }, SearchField: func(in core.Input) core.Node { in.TestID = "filter"; return in }},
		}}
	}
}

var menuOpenerIDs = []string{"more", "rename", "plain", "later", "second", "select", "sub", "deep", "name", "ok", "sort", "date", "fruit", "filter"}

// expectFocused waits for the keyboard focus to be on id, or on none of the page's controls for "".
func expectFocused(t *testing.T, app *nsgotest.App, when, id string) {
	t.Helper()
	got := ""
	ok := func() bool {
		got = ""
		for _, other := range menuOpenerIDs {
			for _, v := range app.Query("id:" + other) {
				if v.Focused {
					got = other
				}
			}
		}
		return got == id
	}
	if nsgotest.Target() != "" {
		// A platform reports the focus a moment later.
		for end := time.Now().Add(5 * time.Second); !ok() && time.Now().Before(end); {
			time.Sleep(20 * time.Millisecond)
			app.Settle()
		}
	}
	if ok() {
		return
	}
	t.Fatalf("%s: the focus is on %q, want %q\n%s", when, got, id, app.Dump())
}

// The menu closed by the choice that opens a dialog gives its trigger the focus once the dialog closes, as a dialog a button opens does.
func TestDialogFromAMenuGivesTheFocusBack(t *testing.T) {
	desktops := []core.Environment{desktopEnv, {OS: core.OSWindows, Idiom: core.IdiomDesktop, Locale: "en-US"}, {OS: core.OSLinux, Idiom: core.IdiomDesktop, Locale: "en-US"}, {OS: core.OSWeb, Idiom: core.IdiomDesktop, Locale: "en-US"}}
	if nsgotest.Target() != "" {
		desktops = desktops[:1]
	}
	for _, e := range desktops {
		for _, controlled := range []bool{false, true} {
			name := string(e.OS)
			if controlled {
				name += " controlled"
			}
			t.Run(name, func(t *testing.T) {
				app, _ := start(t, e, menuOpener(controlled))
				for _, c := range []struct {
					item, focus string
					keys        []string
				}{
					{"rename", "name", nil},
					{"plain", "ok", []string{"down"}},
					{"later", "name", []string{"down", "down"}},
					{"deep", "name", []string{"up", "right"}},
				} {
					app.Focus("id:more")
					app.Key("enter")
					for _, k := range c.keys {
						app.Key(k)
					}
					expectFocused(t, app, "in the menu", c.item)
					app.Key("enter")
					if c.item == "later" {
						expectFocused(t, app, "waiting for the dialog", "more")
						app.Advance(time.Second)
					}
					expectFocused(t, app, c.item+" opened its dialog", c.focus)
					app.Advance(time.Second)
					expectFocused(t, app, c.item+"'s dialog a second later", c.focus)
					app.Key("escape")
					app.WaitForGone("id:dialog", 5*time.Second)
					expectFocused(t, app, c.item+"'s dialog closed", "more")
				}
			})
		}
	}
}

// A popup opened from a menu's item leaves the focus with the menu's trigger or gives it to its own as it closes.
func TestPopupFromAMenuLeavesTheFocusOnATrigger(t *testing.T) {
	app, _ := start(t, desktopEnv, menuOpener(false))
	app.Focus("id:more")
	app.Key("enter")
	app.Key("down")
	app.Key("down")
	app.Key("down")
	expectFocused(t, app, "in the menu", "second")
	app.Key("enter")
	app.WaitFor("id:date", 5*time.Second)
	expectFocused(t, app, "the second menu opened", "more")
	app.Key("escape")
	app.WaitForGone("id:date", 5*time.Second)
	expectFocused(t, app, "the second menu closed", "more")

	app.Key("enter")
	for range 4 {
		app.Key("down")
	}
	expectFocused(t, app, "in the menu", "select")
	app.Key("enter")
	expectFocused(t, app, "the select opened", "filter")
	app.Key("escape")
	app.WaitForGone("id:filter", 5*time.Second)
	expectFocused(t, app, "the select closed", "fruit")
}

// A pointer's press takes the keyboard focus off the page, so a dialog opened with it leaves the focus nowhere as it closes: neither the menu's trigger nor what had it before gets a focus ring.
func TestDialogFromAMenuByPointer(t *testing.T) {
	app, _ := start(t, desktopEnv, menuOpener(false))
	app.Focus("id:sort")
	app.Press("id:more")
	app.Press("id:rename")
	expectFocused(t, app, "the dialog opened", "name")
	app.Key("escape")
	app.WaitForGone("id:dialog", 5*time.Second)
	expectFocused(t, app, "the dialog closed", "")
}

// A menu in an overlay above a modal gets its focus back as well: that modal does not cover it, so it is not waited for.
func TestDialogFromAMenuAboveAModalGivesTheFocusBack(t *testing.T) {
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.Modal{NoAutoFocus: true, Children: []core.Node{core.Text{Content: "Below"}}},
			core.Overlay{Children: []core.Node{menuOpener(false)(cx)}},
		}}
	})
	app.Focus("id:more")
	app.Key("enter")
	expectFocused(t, app, "in the menu", "rename")
	app.Key("enter")
	expectFocused(t, app, "the dialog opened", "name")
	app.Key("escape")
	app.WaitForGone("id:dialog", 5*time.Second)
	expectFocused(t, app, "the dialog closed", "more")
}

// TestMenuKeyboardFocusMarksCurrentItem verifies that keyboard navigation in
// ui.Menu, ui.Submenu and ui.ContextMenu marks the focused item with the same
// highlight fill as pointer hover, in both popup and sheet presentations (#7848).
func TestMenuKeyboardFocusMarksCurrentItem(t *testing.T) {
	darkDesktop := desktopEnv
	darkDesktop.Dark = true
	cases := []struct {
		name string
		env  core.Environment
	}{
		{"light", desktopEnv},
		{"dark", darkDesktop},
	}
	if nsgotest.Target() != "" {
		cases = cases[:1]
	}
	for _, tc := range cases {
		t.Run("popup/"+tc.name, func(t *testing.T) {
			app, palette := start(t, tc.env, func(*core.Scope) core.Node {
				return core.VStack(core.Style{Gap: 12, AlignItems: core.AlignStart},
					Menu{TestID: "menu", Trigger: Button{Text: "Open"}, Children: []core.Node{
						MenuItem{TestID: "one", Text: "One"},
						MenuItem{TestID: "two", Text: "Two"},
						MenuItem{TestID: "three", Text: "Three"},
						Submenu{TestID: "sub", Text: "More", Back: "Back", Children: []core.Node{
							MenuItem{TestID: "sub-a", Text: "Sub A"},
							MenuItem{TestID: "sub-b", Text: "Sub B"},
						}},
					}},
					ContextMenu{TestID: "ctx", Trigger: core.Text{Content: "File"}, Children: []core.Node{
						MenuItem{TestID: "ctx-one", Text: "Rename"},
						MenuItem{TestID: "ctx-two", Text: "Delete"},
					}},
				)
			})
			assertMarked := func(when, marked string, ids ...string) {
				t.Helper()
				check := func() (string, core.Color, core.Color, bool, bool) {
					for _, id := range ids {
						v := app.Find("id:" + id)
						want := core.Color(0)
						wantFocus := false
						if id == marked {
							want = palette.Hover
							wantFocus = true
						}
						if v.Style.Background != want || (marked != "" && v.Focused != wantFocus) {
							return id, v.Style.Background, want, v.Focused, false
						}
					}
					return "", 0, 0, false, true
				}
				if nsgotest.Target() != "" {
					for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
						if _, _, _, _, ok := check(); ok {
							return
						}
						time.Sleep(20 * time.Millisecond)
						app.Settle()
					}
				}
				if id, got, want, focused, ok := check(); !ok {
					t.Fatalf("%s: item %q background = %#x, want %#x (focused=%v)", when, id, got, want, focused)
				}
			}

			// Open via keyboard and move through items and into/out of a submenu.
			app.Focus("id:menu")
			app.Key("enter")
			app.WaitFor("id:one", 5*time.Second)
			assertMarked("opened with keyboard", "one", "one", "two", "three", "sub")

			app.Key("down")
			app.Key("down")
			assertMarked("after two Downs", "three", "one", "two", "three", "sub")

			app.Key("down")
			assertMarked("on submenu trigger", "sub", "one", "two", "three", "sub")

			app.Key("right")
			app.WaitFor("id:sub-a", 5*time.Second)
			assertMarked("in submenu", "sub-a", "sub-a", "sub-b")

			app.Key("left")
			app.WaitForGone("id:sub-a", 5*time.Second)
			assertMarked("after Left from submenu", "sub", "one", "two", "three", "sub")

			app.Key("escape")
			app.WaitForGone("id:one", 5*time.Second)

			// Open via pointer: no item is marked until hovered or reached by keyboard.
			app.Press("id:menu")
			app.WaitFor("id:one", 5*time.Second)
			assertMarked("opened with pointer", "", "one", "two", "three", "sub")

			app.Hover("id:two")
			hoverBg := app.Find("id:two").Style.Background
			if hoverBg != palette.Hover {
				t.Fatalf("hovered item background = %#x, want %#x", hoverBg, palette.Hover)
			}

			app.Key("down")
			assertMarked("Down after hovering Two", "three", "one", "three", "sub")
			if got := app.Find("id:three").Style.Background; got != hoverBg {
				t.Fatalf("keyboard-focused item background = %#x, want hover background %#x", got, hoverBg)
			}

			app.Key("escape")
			app.WaitForGone("id:one", 5*time.Second)

			// ContextMenu opened by secondary click marks items reached by arrow keys.
			app.RightClick("id:ctx")
			app.WaitFor("id:ctx-one", 5*time.Second)
			assertMarked("context menu opened by pointer", "", "ctx-one", "ctx-two")

			app.Key("down")
			assertMarked("context menu first Down", "ctx-one", "ctx-one", "ctx-two")

			app.Key("down")
			assertMarked("context menu second Down", "ctx-two", "ctx-one", "ctx-two")
		})
	}

	t.Run("sheet", func(t *testing.T) {
		app, palette := start(t, desktopEnv, func(cx *core.Scope) core.Node {
			SetAdapt(cx, Adapt{Compact: CompactOn})
			return core.VStack(core.Style{AlignItems: core.AlignStart},
				Menu{TestID: "sheet-menu", Trigger: Button{Text: "Open"}, Children: []core.Node{
					MenuItem{TestID: "s-one", Text: "One"},
					Submenu{TestID: "s-sub", Text: "More", Back: "Back", Children: []core.Node{
						MenuItem{TestID: "s-sub-a", Text: "Sub A"},
					}},
				}},
			)
		})
		waitBg := func(when, selector string, want core.Color) {
			t.Helper()
			if nsgotest.Target() != "" {
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
					if app.Find(selector).Style.Background == want {
						return
					}
					time.Sleep(20 * time.Millisecond)
					app.Settle()
				}
			}
			if got := app.Find(selector).Style.Background; got != want {
				t.Fatalf("%s: %q background = %#x, want %#x", when, selector, got, want)
			}
		}
		// Opening a sheet by pointer does not show a keyboard focus mark.
		app.Press("id:sheet-menu")
		app.WaitFor("id:s-one", 5*time.Second)
		waitBg("sheet item after pointer open", "id:s-one", 0)
		// Moving with Tab into the sheet marks the focused sheet items.
		app.Focus("id:s-one")
		waitBg("focused sheet item", "id:s-one", palette.Hover)
		app.Key("tab")
		waitBg("focused sheet submenu row", "id:s-sub", palette.Hover)
		waitBg("previous sheet item", "id:s-one", 0)
		// Entering the submenu and focusing Back marks the Back row as well.
		app.Key("enter")
		app.WaitFor("id:s-sub-a", 5*time.Second)
		app.Focus("role:button Back")
		waitBg("focused sheet Back row", "role:button Back", palette.Hover)
	})
}
