package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// startList mounts a page that build fills, a FormList at its size, with the platform's own controls on.
func startList(t *testing.T, env core.Environment, build func(*core.Scope) core.Node) *nsgotest.App {
	t.Helper()
	return nsgotest.Start(t, func(cx *core.Scope) core.Node {
		SetAdapt(cx, Adapt{System: SystemAuto, Touch: TouchAuto})
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{build(cx)}}
	}, nsgotest.Environment(env))
}

// lists are the two looks a FormList has: iOS's table and ui's own.
var lists = map[string]core.Environment{"system": iosEnv, "own": {OS: core.OSAndroid, Idiom: core.IdiomPhone}}

func sentRows(t *testing.T, app *nsgotest.App, selector string) []*driver.TableRow {
	t.Helper()
	table, _ := app.FindMounted(selector).NativeProps["table"].(*driver.Table)
	if table == nil {
		t.Fatalf("%s has no table", selector)
	}
	var out []*driver.TableRow
	for _, s := range table.Sections {
		out = append(out, s.Rows...)
	}
	return out
}

// act runs fn in the app and settles.
func act(app *nsgotest.App, fn func()) {
	app.Post(fn)
	app.Settle()
}

// TestFormListActs runs one description of a page in both looks: its rows press, open their menus and run their swipe actions, controls work, and Else regions follow what they read.
func TestFormListActs(t *testing.T) {
	headless(t)
	for name, env := range lists {
		t.Run(name, func(t *testing.T) {
			var log []string
			say := func(s string) func() { return func() { log = append(log, s) } }
			var on, more *core.Signal[bool]
			var theme *core.Signal[string]
			app := startList(t, env, func(cx *core.Scope) core.Node {
				on, more, theme = core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, "light")
				choice := func(v string) core.Node {
					return FormRow{Title: v, Role: core.RoleRadio, Accessory: FormRowAccessoryCheck, TestID: v, Checked: func() bool { return theme.Get() == v }, OnPress: func() { theme.Set(v) }}
				}
				return FormList{TestID: "page", Children: []core.Node{
					FormSection{Title: "Account", Footer: "Signed in", Children: []core.Node{
						FormRow{Icon: lucide.User, Symbol: "person", Title: "Name", Value: func() string { return "Ada" }, TestID: "name", OnPress: say("name")},
						FormRow{Title: "Alerts", TestID: "alerts", Control: Switch{Label: "Alerts", TestID: "alerts-switch", Checked: on.Get, OnChange: on.Set}},
						core.Show{When: more.Get, Then: func(*core.Scope) core.Node { return FormRow{Title: "Extra"} }},
					}},
					FormSection{Title: "Theme", Children: []core.Node{choice("light"), choice("dark")}},
					FormSection{Children: []core.Node{FormRow{Title: "Build 7", Detail: "main", TestID: "build", OnPress: say("build"),
						Menu:          []core.Node{MenuItem{Text: "Copy", OnSelect: say("copy")}},
						SwipeTrailing: []SwipeAction{{Name: "delete", Label: "Delete", Symbol: "trash", Variant: SwipeActionDanger, OnPress: say("delete")}}}}},
				}}
			})
			table := app.FindMounted("id:page").Component == driver.TableComponent
			if table != (name == "system") {
				t.Fatalf("a table: %v", table)
			}
			for _, text := range []string{"Account", "Signed in", "Name", "Ada", "Alerts", "Theme", "Build 7", "main"} {
				if len(app.Query("text:"+text)) == 0 {
					t.Errorf("%q does not show", text)
				}
			}
			app.Press("id:name")
			app.Press("text:Build 7")
			app.SwipeAction("id:build", "Delete")
			if want := []string{"name", "build", "delete"}; !slices.Equal(log, want) {
				t.Errorf("ran %v, want %v", log, want)
			}
			app.Press("id:dark")
			if theme.Get() != "dark" || !app.Find("id:dark").Props.Checked || app.Find("id:light").Props.Checked {
				t.Errorf("chose %q", theme.Get())
			}
			app.Press("id:alerts-switch")
			if !on.Get() {
				t.Error("the switch did not turn on")
			}
			act(app, func() { more.Set(true) })
			if len(app.Query("text:Extra")) != 1 {
				t.Error("a row that came does not show")
			}
			app.LongPress("id:build")
			if table {
				app.ChoosePopup("Copy")
			} else {
				app.Press("text:Copy")
			}
			if log[len(log)-1] != "copy" {
				t.Errorf("ran %v, want copy last", log)
			}
		})
	}
}

// TestFormListRows gives iOS's cells what a FormRow says, and shows ui's look in the cell for what a cell cannot.
func TestFormListRows(t *testing.T) {
	headless(t)
	var opened bool
	open := func() { opened = true }
	yes := func() bool { return true }
	app := startList(t, iosEnv, func(cx *core.Scope) core.Node {
		return FormList{TestID: "page", Children: []core.Node{FormSection{Children: []core.Node{
			FormRow{Title: "Open", OnPress: open},
			FormRow{Title: "Site", OnPress: open, Accessory: FormRowAccessoryExternal},
			FormRow{Title: "Chosen", OnPress: open, Accessory: FormRowAccessoryCheck, Checked: yes},
			FormRow{Title: "Radio", OnPress: open, Role: core.RoleRadio, Accessory: FormRowAccessoryCheck, Checked: yes},
			FormRow{Title: "Sign out", OnPress: open, Variant: FormRowDanger, Disabled: yes},
			FormRow{Title: "Wi-Fi", Icon: lucide.Wifi, Symbol: "wifi", TileColor: core.RGB(0x0a84ff)},
			FormRow{Title: "Passed", Icon: lucide.CircleCheck, Symbol: "checkmark.circle.fill", IconVariant: FormRowIconPlain, IconColor: core.RGB(0x34c759),
				Detail: "main", Value: func() string { return "1:02" }, ValueStyle: core.Style{FontVariant: core.FontTabularNums}},
			FormRow{Title: "Below", TestID: "below", OnPress: open, Below: core.Text{Content: "excerpt"}},
			FormField{Title: "Host"},
			core.View{TestID: "log", Style: core.Style{Height: core.Pt(90)}},
		}}}}
	})
	rows := sentRows(t, app, "id:page")
	if len(rows) != 10 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, want := range []driver.TableMark{driver.TableMarkDisclosure, driver.TableMarkExternal, driver.TableMarkCheck, driver.TableMarkCheck, driver.TableMarkNone} {
		if rows[i].Mark != want || !rows[i].Pressable {
			t.Errorf("%s: mark %v, want %v", rows[i].Title, rows[i].Mark, want)
		}
	}
	if accent := core.DefaultTheme().Light.Accent; rows[2].CheckColor != accent || rows[1].CheckColor != 0 {
		t.Errorf("the checkmark's color is %v and the arrow's row has %v, want %v and none", rows[2].CheckColor, rows[1].CheckColor, accent)
	}
	if r := rows[4]; !r.Disabled || r.TitleColor == 0 {
		t.Errorf("sign out %+v", r)
	}
	if r := rows[5]; r.Symbol != "wifi" || r.Icon.SVG == nil || r.TileColor != core.RGB(0x0a84ff) || r.IconColor != core.RGB(0xffffff) {
		t.Errorf("tile %+v", r)
	}
	if r := rows[6]; r.TileColor != 0 || r.IconColor != core.RGB(0x34c759) || r.Subtitle != "main" || r.Value != "1:02" || !r.Digits {
		t.Errorf("build %+v", r)
	}
	for i, height := range map[int]driver.Points{7: 0, 8: 0, 9: 90} {
		if r := rows[i]; r.Content == 0 || r.ContentSize.Width != 402-32 && r.ContentSize.Width != app.Find("id:page").Frame.Size.Width-32 || r.ContentSize.Height < max(height, 20) {
			t.Errorf("row %d %+v", i, r)
		}
	}
	if app.Press("id:below"); !opened {
		t.Error("a row in ui's look in a cell does not press")
	}
	if len(app.Query("text:excerpt")) != 1 {
		t.Error("what is below a row does not show")
	}
}

// TestFormListThousands shows thousands of rows grouped by day, reaches one far down by its key, and loads more near the end, in both looks.
func TestFormListThousands(t *testing.T) {
	headless(t)
	type day struct {
		name string
		rows []int
	}
	page := func(from int) []day {
		var out []day
		for d := range 50 {
			var rows []int
			for i := range 40 {
				rows = append(rows, from+d*40+i)
			}
			out = append(out, day{fmt.Sprintf("Day %d", from/40+d), rows})
		}
		return out
	}
	for name, env := range lists {
		t.Run(name, func(t *testing.T) {
			var ref core.Ref
			var days *core.Signal[[]day]
			var loading *core.Signal[bool]
			loads := 0
			app := startList(t, env, func(cx *core.Scope) core.Node {
				days, loading = core.NewSignalFunc(cx, page(0), nil), core.NewSignal(cx, false)
				return FormList{Ref: &ref, TestID: "builds", OnLoadMore: func() { loads++; loading.Set(true) }, LoadingMore: loading.Get, Children: []core.Node{
					core.Each(days.Get, func(d day) string { return d.name }, func(_ *core.Scope, d func() day, _ func() int) core.Node {
						return FormSection{TitleFunc: func() string { return d().name }, Children: []core.Node{
							core.Each(func() []int { return d().rows }, func(i int) int { return i }, func(_ *core.Scope, i func() int, _ func() int) core.Node {
								return FormRow{TitleFunc: func() string { return fmt.Sprint("Build ", i()) }, Detail: "main", OnPress: func() {}}
							}),
						}}
					}),
				}}
			})
			if loads != 0 {
				t.Fatalf("loaded more %d times at the start", loads)
			}
			act(app, func() { ref.RevealKey(1234, core.RevealOptions{Vertical: core.ScrollAlignCenter}) })
			frame := app.Find("text:Build 1234").Bounds()
			if y, height := frame.Origin.Y, app.Find("id:builds").Frame.Size.Height; y < 0 || y > height {
				t.Errorf("the row shows at %v of %v", y, height)
			}
			if loads != 0 {
				t.Errorf("loaded more %d times in the middle", loads)
			}
			act(app, func() { ref.RevealKey(1999, core.RevealOptions{Vertical: core.ScrollAlignEnd}) })
			if loads != 1 {
				t.Errorf("loaded more %d times at the end", loads)
			}
			if got := len(app.Query("role:progressbar Loading")) + len(app.Query("label:Loading")); got == 0 {
				t.Error("no spinner shows while more load")
			}
			act(app, func() { days.Set(append(page(0), page(2000)...)); loading.Set(false) })
			if len(app.Query("label:Loading")) != 0 {
				t.Error("the spinner stayed")
			}
			act(app, func() { ref.RevealKey(3999, core.RevealOptions{Vertical: core.ScrollAlignEnd}) })
			if loads != 2 {
				t.Errorf("loaded more %d times after the second page", loads)
			}
		})
	}
}

// TestFormListAlone keeps sections and rows outside a FormList in ui's look, those in a view inside one included.
func TestFormListAlone(t *testing.T) {
	headless(t)
	app := startSystem(t, iosEnv, func(cx *core.Scope) core.Node {
		return FormSection{TestID: "alone", Title: "Alone", Children: []core.Node{FormRow{Title: "Row"}}}
	})
	if app.FindMounted("id:alone").Component != "" || len(app.Query("text:Row")) != 1 || len(app.Query("text:Alone")) != 1 {
		t.Error("a section outside a FormList does not show")
	}
	app = startList(t, iosEnv, func(cx *core.Scope) core.Node {
		return FormList{TestID: "page", Children: []core.Node{core.View{Children: []core.Node{FormSection{TestID: "inner", Children: []core.Node{FormRow{Title: "Row"}}}}}}}
	})
	if rows := sentRows(t, app, "id:page"); len(rows) != 1 || rows[0].Content == 0 || len(app.Query("text:Row")) != 1 {
		t.Error("a section in a view of a FormList does not show in ui's look")
	}
}

// TestSpinnerSystem is iOS's activity indicator in the size and color a Spinner asks for.
func TestSpinnerSystem(t *testing.T) {
	headless(t)
	app := startSystem(t, iosEnv, func(cx *core.Scope) core.Node {
		return core.Group{Spinner{TestID: "large", Label: "Loading"}, Spinner{TestID: "small", Size: 18, Tint: func() core.Color { return core.RGB(0x123456) }}}
	})
	large, small := app.FindMounted("id:large"), app.FindMounted("id:small")
	if large.Component != driver.SpinnerComponent || large.NativeProps["size"] != "large" || large.Frame.Size.Width != 37 || large.Props.Label != "Loading" {
		t.Errorf("large %v %v %v", large.Component, large.NativeProps, large.Frame)
	}
	if small.NativeProps["size"] == "large" || small.Frame.Size.Width != 20 || small.NativeProps["tint"] != core.RGB(0x123456) {
		t.Errorf("small %v %v", small.NativeProps, small.Frame)
	}
	for _, env := range []core.Environment{desktopEnv, {OS: core.OSAndroid, Idiom: core.IdiomPhone}} {
		app := startSystem(t, env, func(cx *core.Scope) core.Node { return Spinner{TestID: "x"} })
		if c := app.FindMounted("id:x").Component; strings.HasPrefix(c, "nsgo/") {
			t.Errorf("component %q on %v", c, env.OS)
		}
	}
}

// TestFormRowIconFollowsState checks that a row's symbol and its color follow what their functions read, in the system's cell and in ui's look, that the icon keeps its room while there is none, and that DetailMaxLines keeps a long detail short in both.
func TestFormRowIconFollowsState(t *testing.T) {
	headless(t)
	red, green, long := core.RGB(0xff3b30), core.RGB(0x34c759), strings.Repeat("feature/", 32)
	for name, env := range lists {
		t.Run(name, func(t *testing.T) {
			var symbol *core.Signal[string]
			var color *core.Signal[core.Color]
			var scope *core.Scope
			app := startList(t, env, func(cx *core.Scope) core.Node {
				scope, symbol, color = cx, core.NewSignal(cx, ""), core.NewSignal(cx, core.Color(0))
				row := FormRow{Title: "Build", Detail: long, DetailMaxLines: 1, SymbolFunc: symbol.Get, IconColorFunc: color.Get, IconVariant: FormRowIconPlain, TestID: "build"}
				own := row
				own.Icon, own.TestID, own.Below = lucide.CircleCheck, "own", core.View{}
				return FormList{TestID: "page", Children: []core.Node{FormSection{Children: []core.Node{row, own}}}}
			})
			check := func(wantSymbol string, want core.Color) {
				t.Helper()
				if name == "system" {
					r := sentRows(t, app, "id:page")[0]
					if r.Symbol != wantSymbol || r.IconColor != scope.ResolveColor(want) || !r.IconSlot || r.SubtitleLines != 1 {
						t.Errorf("the cell shows %q in %v, slot %v, %d lines; want %q in %v", r.Symbol, r.IconColor, r.IconSlot, r.SubtitleLines, wantSymbol, scope.ResolveColor(want))
					}
				}
				icon := app.Find("id:own")
				for len(icon.Children) > 0 {
					icon = icon.Children[0]
				}
				if ink := scope.ResolveColor(want); !slices.ContainsFunc(icon.Ops, func(op driver.DrawOp) bool { return op.Color == ink }) {
					t.Errorf("the icon is %+v, want %v", icon.Ops, ink)
				}
			}
			check("", core.ColorAccent)
			act(app, func() { symbol.Set("clock"); color.Set(red) })
			check("clock", red)
			act(app, func() { symbol.Set("checkmark.circle.fill"); color.Set(green) })
			check("checkmark.circle.fill", green)
			act(app, func() { symbol.Set(""); color.Set(0) })
			check("", core.ColorAccent)
			if h := app.Find("id:own").Frame.Size.Height; h > 70 {
				t.Errorf("a detail of one line makes a row %v tall", h)
			}
		})
	}
}

// TestFormRowSwipeKeepsTheCardsColor checks that the opaque view that hides a row's swipe actions in ui's look shows as the card around it does.
func TestFormRowSwipeKeepsTheCardsColor(t *testing.T) {
	headless(t)
	var scope *core.Scope
	card := core.RGB(0x336699)
	swipe := []SwipeAction{{Name: "delete", Label: "Delete", OnPress: func() {}}}
	app := startList(t, lists["own"], func(cx *core.Scope) core.Node {
		scope = cx
		return FormList{Children: []core.Node{
			FormSection{Children: []core.Node{FormRow{Title: "Plain", TestID: "plain", SwipeTrailing: swipe}}},
			FormSection{CardStyle: core.Style{Background: card}, Children: []core.Node{FormRow{Title: "Blue", TestID: "blue", SwipeTrailing: swipe}}},
		}}
	})
	for id, want := range map[string]core.Color{"plain": Mix(core.ColorBackground, core.ColorText, formCardTint), "blue": card} {
		v := app.Find("id:" + id)
		for v != nil && v.Style.Background == 0 {
			v = v.Parent
		}
		if v == nil || v.Style.Background != scope.ResolveColor(want) {
			t.Errorf("%s shows on %+v, want %v", id, v.Style.Background, scope.ResolveColor(want))
		}
	}
}
