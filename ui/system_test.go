package ui

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

var iosEnv = core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}

// startSystem mounts build with the platform's own controls and touch sizes on.
func startSystem(t *testing.T, env core.Environment, build func(*core.Scope) core.Node) *nsgotest.App {
	t.Helper()
	return nsgotest.Start(t, func(cx *core.Scope) core.Node {
		SetAdapt(cx, Adapt{System: SystemAuto, Touch: TouchAuto, Compact: CompactAuto})
		return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{build(cx)}}
	}, nsgotest.Environment(env))
}

// TestSystemControls shows each control as iOS's own on a phone and in ui's look on the other systems and a watch, and keeps ui's look for what iOS's lacks.
func TestSystemControls(t *testing.T) {
	headless(t)
	one := func() int { return 1 }
	options := []Option[int]{{Value: 1, Label: "One"}, {Value: 2, Label: "Two"}}
	item := MenuItem{Text: "Copy"}
	for name, c := range map[string]struct {
		node core.Node
		want string
	}{
		"button":           {Button{Text: "Save", TestID: "x"}, driver.ButtonComponent},
		"icon button":      {IconButton{Icon: lucide.Share, Label: "Share", TestID: "x"}, driver.ButtonComponent},
		"menu":             {Menu{TestID: "x", Trigger: Button{Text: "More"}, Children: []core.Node{item, MenuSeparator{}, core.Group{item}, Submenu{Text: "Sort", Children: []core.Node{item}}}}, driver.ButtonComponent},
		"select":           {Select[int]{TestID: "x", Label: "Count", Options: options, Value: one}, driver.ButtonComponent},
		"tabs":             {Tabs[int]{TestID: "x", Options: options, Value: one}, driver.SegmentedComponent},
		"progress":         {Progress{TestID: "x", Value: func() float32 { return 40 }}, driver.ProgressComponent},
		"styled button":    {Button{Text: "Save", TestID: "x", Style: core.Style{Background: core.ColorDanger}}, ""},
		"typeset button":   {Button{Text: "Save", TestID: "x", TextStyle: core.Style{FontSize: 20}}, ""},
		"toggle":           {IconButton{Icon: lucide.Share, Label: "Share", TestID: "x", Selected: func() bool { return true }}, ""},
		"menu of a row":    {Menu{TestID: "x", Trigger: Button{Text: "More"}, Children: []core.Node{MenuItem{Text: "Copy", Trailing: core.Text{Content: "1"}}}}, ""},
		"menu of a region": {Menu{TestID: "x", Trigger: Button{Text: "More"}, Children: []core.Node{core.Show{When: func() bool { return true }, Then: func(*core.Scope) core.Node { return item }}}}, ""},
		"controlled menu":  {Menu{TestID: "x", Trigger: Button{Text: "More"}, Open: func() bool { return false }, Children: []core.Node{item}}, ""},
		"search":           {Select[int]{TestID: "x", Label: "Count", Options: options, Searchable: true}, ""},
		"clear":            {Select[int]{TestID: "x", Label: "Count", Options: options, OnClear: func() {}}, ""},
		"underline":        {Tabs[int]{TestID: "x", Variant: TabsUnderline, Options: options, Value: one}, ""},
		"content tabs":     {Tabs[int]{TestID: "x", Options: []Option[int]{{Value: 1, Content: core.Text{Content: "One"}}}, Value: one}, ""},
		"vertical":         {Progress{TestID: "x", Axis: base.Vertical, Value: func() float32 { return 40 }}, ""},
	} {
		build := func(*core.Scope) core.Node { return c.node }
		if got := startSystem(t, iosEnv, build).FindMounted("id:x").Component; got != c.want {
			t.Errorf("%s: component %q on iOS, want %q", name, got, c.want)
		}
		for _, env := range []core.Environment{desktopEnv, {OS: core.OSMacOS, Idiom: core.IdiomDesktop}, {OS: core.OSAndroid, Idiom: core.IdiomPhone}, {OS: core.OSIOS, Idiom: core.IdiomWatch}} {
			if got := startSystem(t, env, build).FindMounted("id:x").Component; got != "" {
				t.Errorf("%s: component %q on %v %v, want ui's look", name, got, env.OS, env.Idiom)
			}
		}
	}
}

// TestSystemButton presses iOS's button, which stops while busy or disabled, says its busy label and is as tall as a touch target.
func TestSystemButton(t *testing.T) {
	headless(t)
	var busy *core.Signal[bool]
	presses := 0
	app := startSystem(t, iosEnv, func(cx *core.Scope) core.Node {
		busy = core.NewSignal(cx, false)
		return core.Group{
			Button{Text: "Build", Icon: lucide.Hammer, TestID: "build", Busy: busy.Get, BusyLabel: "Building", OnPress: func() { presses++ }},
			Button{Icon: lucide.Share, Label: "Share", Variant: ButtonGhost, TestID: "share"},
			Button{Text: "Delete", Variant: ButtonDanger, TestID: "delete"},
			core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{Button{Text: "Go", TestID: "go"}}},
		}
	})
	app.Press("text:Build")
	v := app.Find("id:build")
	if presses != 1 || v.Frame.Size.Height != 44 || v.NativeProps["variant"] != "prominent" || v.Props.Role != core.RoleButton {
		t.Fatalf("%d presses of %v, %v", presses, v.Frame.Size, v.NativeProps)
	}
	if share := app.Find("id:share"); share.Frame.Size != (core.Size{Width: 44, Height: 44}) || share.NativeProps["variant"] != "plain" || share.Props.Label != "Share" {
		t.Fatalf("the icon's button is %v, %v, labelled %q", share.Frame.Size, share.NativeProps, share.Props.Label)
	}
	// As wide as its title asks, however tall the touch target makes it.
	if goes := app.Find("id:go"); goes.Frame.Size != (core.Size{Width: 42, Height: 44}) {
		t.Fatalf("a short button is %v", goes.Frame.Size)
	}
	if del := app.Find("id:delete"); del.NativeProps["variant"] != "glass" || del.NativeProps["tint"] == app.Find("id:share").NativeProps["tint"] {
		t.Fatalf("a danger button has %v", del.NativeProps)
	}
	app.Post(func() { busy.Set(true) })
	app.Settle()
	app.Press("id:build")
	if v := app.Find("id:build"); presses != 1 || v.NativeProps["title"] != "Building" || v.Props.Label != "Building" || v.NativeProps["busy"] != true {
		t.Fatalf("busy: %d presses, %v, labelled %q", presses, v.NativeProps, v.Props.Label)
	}
}

// TestSystemMenu chooses from iOS's menu, which follows what its items read.
func TestSystemMenu(t *testing.T) {
	headless(t)
	var wrap *core.Signal[bool]
	copied := 0
	app := startSystem(t, iosEnv, func(cx *core.Scope) core.Node {
		wrap = core.NewSignal(cx, false)
		return Menu{TestID: "more", Label: "More", Trigger: Button{Icon: lucide.Ellipsis, Variant: ButtonGhost}, Children: []core.Node{
			MenuItem{Text: "Wrap", Checked: wrap.Get, OnSelect: func() { wrap.Set(!wrap.GetUntracked()) }},
			MenuSeparator{},
			Submenu{Text: "Copy", Children: []core.Node{MenuItem{Text: "All", OnSelect: func() { copied++ }}}},
			MenuItem{Text: "Delete", Variant: MenuItemDanger},
		}}
	})
	if got := app.Find("id:more").Props.Label; got != "More" {
		t.Fatalf("label = %q", got)
	}
	app.Press("id:more")
	app.ChoosePopup("Wrap")
	app.Press("id:more")
	app.ChoosePopup("Copy", "All")
	if !wrap.GetUntracked() || copied != 1 {
		t.Fatalf("wrap %v, copied %d", wrap.GetUntracked(), copied)
	}
}

// TestSystemContextMenu holds a row of a list, whose menu is iOS's with its items' icons, states, sections and submenus, presses no row and follows what its items read.
func TestSystemContextMenu(t *testing.T) {
	headless(t)
	var done *core.Signal[bool]
	pressed, chosen := 0, ""
	choose := func(name string) func() { return func() { chosen = name } }
	app := startSystem(t, iosEnv, func(cx *core.Scope) core.Node {
		done = core.NewSignal(cx, false)
		return List{TestID: "builds", Label: "Builds", Count: func() int { return 30 }, Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)},
			Row: func(_ *core.Scope, r core.ListRow) core.Node {
				name := fmt.Sprintf("Build %02d", r.Index())
				return ContextMenu{TestID: name, Trigger: core.View{OnPress: func(core.PressEvent) { pressed++ }, Style: core.Style{Height: core.Pt(60)}, Children: []core.Node{core.Text{Content: name}}},
					Children: []core.Node{
						MenuItem{Text: "Share", Icon: lucide.Share, OnSelect: choose("share " + name)},
						Submenu{Text: "Copy", Children: []core.Node{MenuItem{Text: "Commit", OnSelect: choose("commit " + name)}}},
						MenuSeparator{},
						MenuItem{Text: "Cancel", Variant: MenuItemDanger, Disabled: done.Get, OnSelect: choose("cancel " + name)},
					}}
			}}
	})
	hold := func(row string) []nsgotest.MenuItem {
		t.Helper()
		app.LongPress("text:" + row)
		if len(app.PopupMenu) != 4 || app.Exists("role:menuitem") {
			t.Fatalf("holding %s opened %+v, a menu of ui's: %v", row, app.PopupMenu, app.Exists("role:menuitem"))
		}
		return app.PopupMenu
	}
	menu := hold("Build 02")
	if share, sub, cancel := menu[0], menu[1], menu[3]; share.Label != "Share" || share.Icon.Empty() || len(sub.Items) != 1 || sub.Items[0].Label != "Commit" ||
		!menu[2].Separator || !cancel.Destructive || cancel.Disabled || share.Destructive {
		t.Fatalf("menu = %+v", menu)
	}
	app.ChoosePopup("Copy", "Commit")
	if chosen != "commit Build 02" || pressed != 0 || app.PopupMenu != nil {
		t.Fatalf("chose %q with %d presses of the row, menu %+v", chosen, pressed, app.PopupMenu)
	}
	app.Press("text:Build 02")
	if pressed != 1 || app.PopupMenu != nil {
		t.Fatalf("a tap made %d presses and opened %+v", pressed, app.PopupMenu)
	}
	app.Post(func() { done.Set(true) })
	app.Settle()
	if menu := hold("Build 01"); !menu[3].Disabled {
		t.Fatal("the menu did not follow its item")
	}
	app.ClosePopup()
	app.RightClick("text:Build 03")
	app.ChoosePopup("Share")
	if chosen != "share Build 03" {
		t.Fatalf("a secondary click chose %q", chosen)
	}
}

// TestSystemContextMenuKeepsUIs keeps ui's menu without Adapt.System, on the other systems and a watch, in a confined scope, for what iOS's lacks and for a text input in the trigger.
func TestSystemContextMenuKeepsUIs(t *testing.T) {
	headless(t)
	label := core.Text{Content: "report.pdf", TestID: "row"}
	item := MenuItem{Text: "Rename"}
	plain := ContextMenu{TestID: "x", Trigger: label, Children: []core.Node{item, core.Group{MenuSeparator{}, item}}}
	with := func(set func(*ContextMenu)) ContextMenu { m := plain; set(&m); return m }
	for name, c := range map[string]struct {
		menu     ContextMenu
		env      core.Environment
		off      bool
		confined bool
		system   bool
	}{
		"iOS":           {menu: plain, env: iosEnv, system: true},
		"no Adapt":      {menu: plain, env: iosEnv, off: true},
		"confined":      {menu: plain, env: iosEnv, confined: true},
		"Android":       {menu: plain, env: core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}},
		"macOS":         {menu: plain, env: core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}},
		"watch":         {menu: plain, env: core.Environment{OS: core.OSIOS, Idiom: core.IdiomWatch}},
		"change heard":  {menu: with(func(m *ContextMenu) { m.OnOpenChange = func(bool, base.Reason) {} }), env: iosEnv},
		"cancel heard":  {menu: with(func(m *ContextMenu) { m.OnCancel = func() {} }), env: iosEnv},
		"trailing item": {menu: with(func(m *ContextMenu) { m.Children = []core.Node{MenuItem{Text: "Rename", Trailing: label}} }), env: iosEnv},
	} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			if !c.off {
				SetAdapt(cx, Adapt{System: SystemAuto})
			}
			if !c.confined {
				return c.menu
			}
			return core.View{Children: []core.Node{core.Func(func(cx *core.Scope) core.Node { cx.Confine(); return c.menu })}}
		}, nsgotest.Environment(c.env))
		if got := len(app.FindMounted("id:x").ContextMenu) > 0; got != c.system {
			t.Errorf("%s: iOS's menu %v, want %v", name, got, c.system)
		}
		app.RightClick("id:row")
		if got := app.Exists("role:menuitem Rename"); got == c.system {
			t.Errorf("%s: ui's menu %v, want %v", name, got, !c.system)
		}
	}
	// The trigger hears its own long press.
	app := startSystem(t, iosEnv, func(*core.Scope) core.Node { return with(func(m *ContextMenu) { m.NoLongPress = true }) })
	if v := app.FindMounted("id:x"); len(v.ContextMenu) > 0 {
		t.Error("NoLongPress has iOS's menu, which a finger opens")
	}
	if v := startSystem(t, iosEnv, func(*core.Scope) core.Node { return with(func(m *ContextMenu) { m.Disabled = true }) }).FindMounted("id:x"); len(v.ContextMenu) > 0 {
		t.Error("a disabled one has iOS's menu")
	}
	ref := new(core.Ref)
	app = startSystem(t, iosEnv, func(*core.Scope) core.Node {
		return ContextMenu{TestID: "x", Trigger: core.View{Children: []core.Node{Input{TestID: "field", Ref: ref, Label: "Name"}, label}}, Children: []core.Node{item}}
	})
	app.LongPress("id:field")
	if app.PopupMenu != nil {
		t.Errorf("holding the field opened %+v", app.PopupMenu)
	}
	app.RightClick("id:field")
	if app.PopupMenu != nil || !app.Exists("role:menuitem Rename") {
		t.Errorf("the field opened iOS's menu %+v, ui's %v", app.PopupMenu, app.Exists("role:menuitem Rename"))
	}
}

// TestSystemSelect picks from iOS's pop-up button, whose text is the choice: plain at the end of a FormRow, glass elsewhere.
func TestSystemSelect(t *testing.T) {
	headless(t)
	var value *core.Signal[string]
	app := startSystem(t, iosEnv, func(cx *core.Scope) core.Node {
		value = core.NewSignal(cx, "en")
		pick := func(id string) core.Node {
			return Select[string]{TestID: id, Label: "Language", Options: []Option[string]{{Value: "en", Label: "English"}, {Value: "zh", Label: "中文"}}, Value: value.Get, OnChange: value.Set}
		}
		return core.Group{pick("alone"), FormSection{Children: []core.Node{FormRow{Title: "Language", Control: pick("row")}}}}
	})
	app.Press("id:row")
	app.ChoosePopup("中文")
	row, alone := app.Find("id:row"), app.Find("id:alone")
	if value.GetUntracked() != "zh" || row.NativeProps["title"] != "中文" || row.Props.Label != "Language, 中文" || row.NativeProps["popUp"] != true {
		t.Fatalf("chose %q: %v, labelled %q", value.GetUntracked(), row.NativeProps, row.Props.Label)
	}
	if row.NativeProps["variant"] != "plain" || alone.NativeProps["variant"] != "glass" {
		t.Fatalf("variants: %v in a row, %v alone", row.NativeProps["variant"], alone.NativeProps["variant"])
	}
}

// TestSystemTabs switches iOS's segmented control, which tells the app of a new choice alone.
func TestSystemTabs(t *testing.T) {
	headless(t)
	var value *core.Signal[string]
	changes := 0
	app := startSystem(t, iosEnv, func(cx *core.Scope) core.Node {
		value = core.NewSignal(cx, "all")
		return core.View{Style: core.Style{Width: core.Pt(300)}, Children: []core.Node{
			Tabs[string]{TestID: "filter", Label: "Filter", Equal: true, Options: []Option[string]{{Value: "all", Label: "All"}, {Value: "mine", Label: "Mine"}},
				Value: value.Get, OnChange: func(v string) { changes++; value.Set(v) }}}}
	})
	app.SelectTab("id:filter", 1)
	app.SelectTab("id:filter", 1)
	if v := app.Find("id:filter"); value.GetUntracked() != "mine" || changes != 1 || v.NativeProps["selectedIndex"] != 1 || v.Props.Label != "Filter" {
		t.Fatalf("value %q after %d changes: %v", value.GetUntracked(), changes, v.NativeProps)
	}
	app.Find("text:Mine")
	// Filling the width leaves the height as the system's.
	if size := app.Find("id:filter").Frame.Size; size != (core.Size{Width: 300, Height: 32}) {
		t.Fatalf("the control is %v", size)
	}
}

// TestSystemFormMeasures gives a section the measures of iOS's inset grouped lists, those of before iOS 26 included, and ui's without Adapt.System.
func TestSystemFormMeasures(t *testing.T) {
	headless(t)
	for _, c := range []struct {
		major         int
		mode          SystemMode
		height, title core.Points
	}{{27, SystemAuto, 52, 17}, {18, SystemAuto, 44, 17}, {27, SystemOff, formRowHeight, TypeBody.FontSize}} {
		env := iosEnv
		env.OSVersion = core.OSVersion{Major: c.major}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			SetAdapt(cx, Adapt{System: c.mode})
			return FormSection{Children: []core.Node{FormRow{TestID: "row", Title: "Storage", Value: func() string { return "5 GB" }}}}
		}, nsgotest.Environment(env))
		if row, title := app.Find("id:row"), app.Find("text:Storage"); row.Frame.Size.Height != c.height || title.TextStyle.Font.Size != c.title {
			t.Errorf("iOS %d with System %d: a row %v tall with %v-point titles, want %v and %v", c.major, c.mode, row.Frame.Size.Height, title.TextStyle.Font.Size, c.height, c.title)
		}
	}
}

// TestSystemHeaderButtons has the header's own glass hold the system's buttons in it, but for a filled one.
func TestSystemHeaderButtons(t *testing.T) {
	headless(t)
	env := iosEnv
	env.HeaderHeight = 44
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		SetAdapt(cx, Adapt{System: SystemAuto})
		nav := base.NewNav(cx, "home")
		return nav.Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, _ string, _ func() int) base.NavPage {
			return NavPage(cx, base.NavPage{Title: "Home", Children: []core.Node{Button{Text: "Go", Variant: ButtonSecondary, TestID: "page"}}}, NavHeader{
				Leading: []core.Node{Button{Text: "Edit", Variant: ButtonSecondary, TestID: "edit"}},
				Trailing: []core.Node{
					IconButton{Icon: lucide.Share, Label: "Share", Variant: IconButtonFilled, TestID: "share"},
					Menu{Trigger: Button{Text: "More", Variant: ButtonSecondary}, TestID: "more", Children: []core.Node{MenuItem{Text: "Copy"}}},
					Button{Text: "Save", Variant: ButtonPrimary, TestID: "save"},
				}})
		})
	}, nsgotest.Environment(env))
	for id, want := range map[string]string{"page": "glass", "edit": "plain", "share": "plain", "more": "plain", "save": "prominent"} {
		if got := app.Find("id:" + id).NativeProps["variant"]; got != want {
			t.Errorf("%s is %v, want %s", id, got, want)
		}
	}
}

// TestSystemSymbols has iOS's buttons and menus show SF Symbols beside the SVG they fall back to, and ui's own look the SVG alone.
func TestSystemSymbols(t *testing.T) {
	headless(t)
	build := func(*core.Scope) core.Node {
		return core.Group{
			Button{Text: "Share", Icon: lucide.Share, Symbol: "square.and.arrow.up", TestID: "share"},
			IconButton{Label: "End", Icon: lucide.ArrowDown, Symbol: "arrow.down", TestID: "end"},
			Menu{TestID: "more", Trigger: Button{Label: "More", Icon: lucide.Ellipsis, Symbol: "ellipsis"}, Children: []core.Node{
				MenuItem{Text: "Delete", Icon: lucide.Trash, Symbol: "trash"},
				Submenu{Text: "Copy", Icon: lucide.Copy, Symbol: "doc.on.doc", Children: []core.Node{MenuItem{Text: "All"}}},
			}},
		}
	}
	app := startSystem(t, iosEnv, build)
	for id, want := range map[string]string{"share": "square.and.arrow.up", "end": "arrow.down", "more": "ellipsis"} {
		if props := app.Find("id:" + id).NativeProps; props["symbol"] != want || props["icon"] == nil {
			t.Errorf("%s shows the symbol %v beside the icon %v, want %s", id, props["symbol"], props["icon"], want)
		}
	}
	app.Press("id:more")
	if m := app.PopupMenu; len(m) != 2 || m[0].Symbol != "trash" || m[1].Symbol != "doc.on.doc" || m[0].Icon.SVG == nil || m[1].Icon.SVG == nil {
		t.Errorf("the menu is %+v", m)
	}
	android := startSystem(t, core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}, build)
	if v := android.Find("id:share"); v.Component != "" || len(v.Children[0].Children) != 2 || len(v.Children[0].Children[0].Ops) == 0 {
		t.Errorf("Android shows the component %q with %d views, want ui's look with its icon", v.Component, len(v.Children[0].Children))
	}
}

// TestButtonGhostVariants colors the text of the two ghosts by the accent and the danger color, with no fill at rest, in ui's look and in iOS's.
func TestButtonGhostVariants(t *testing.T) {
	headless(t)
	build := func(*core.Scope) core.Node {
		return core.Group{Button{Text: "Demo", Variant: ButtonGhostTinted, TestID: "demo"}, Button{Text: "Sign out", Variant: ButtonGhostDanger, TestID: "out"}}
	}
	palette := core.DefaultTheme().Light
	for id, want := range map[string]struct {
		text  string
		color core.Color
	}{"demo": {"Demo", palette.Accent}, "out": {"Sign out", palette.Danger}} {
		if props := startSystem(t, iosEnv, build).Find("id:" + id).NativeProps; props["variant"] != "plain" || props["tint"] != want.color {
			t.Errorf("%s is iOS's %v button in %v, want plain in %v", id, props["variant"], props["tint"], want.color)
		}
		app := startSystem(t, core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}, build)
		if text := app.Find("text:" + want.text); text.TextStyle.Color != want.color || text.Parent.Style.Background != 0 {
			t.Errorf("%s is %v on %v, want %v on nothing", id, text.TextStyle.Color, text.Parent.Style.Background, want.color)
		}
	}
}

// TestSystemButtonWeight makes the text of a large main button semibold, and no other's.
func TestSystemButtonWeight(t *testing.T) {
	headless(t)
	app := startSystem(t, iosEnv, func(*core.Scope) core.Node {
		return core.Group{Button{Text: "Build", Size: SizeLarge, TestID: "large"}, Button{Text: "Go", TestID: "default"},
			Button{Text: "Later", Size: SizeLarge, Variant: ButtonSecondary, TestID: "secondary"}}
	})
	for id, want := range map[string]bool{"large": true, "default": false, "secondary": false} {
		if got := app.Find("id:" + id).NativeProps["semibold"]; got != want {
			t.Errorf("%s: semibold %v, want %v", id, got, want)
		}
	}
}

// TestSystemRowEnds ends a plain system control where the row's values end, without UIKit's room after its content, and leaves that room in one with a face or outside a row.
func TestSystemRowEnds(t *testing.T) {
	headless(t)
	pick := Select[int]{TestID: "pick", Label: "Count", Options: []Option[int]{{Value: 1, Label: "One"}}, Value: func() int { return 1 }}
	alone := pick
	alone.TestID = "alone"
	app := startSystem(t, iosEnv, func(*core.Scope) core.Node {
		return core.Group{alone, FormSection{Style: core.Style{Width: core.Pt(320)}, Children: []core.Node{
			FormRow{Title: "Branch", Value: func() string { return "main" }},
			FormRow{Title: "Count", Control: pick},
			FormRow{Title: "Phone", Control: Button{Text: "Sign out", Variant: ButtonGhostDanger, TestID: "out"}},
			FormRow{Title: "Package", Control: Button{Text: "Open", Size: SizeSmall, Variant: ButtonSecondary, TestID: "open"}},
			FormRow{Title: "Share", Control: IconButton{Label: "Share", Icon: lucide.Share, TestID: "share"}},
		}}}
	})
	for id, want := range map[string]bool{"pick": true, "out": true, "open": false, "alone": false, "share": false} {
		if got := app.Find("id:" + id).NativeProps["flushEnd"]; got != want {
			t.Errorf("%s: flush %v, want %v", id, got, want)
		}
	}
	end := func(v *nsgotest.View) core.Points { return v.Bounds().Origin.X + v.Bounds().Size.Width }
	value := app.Find("text:main")
	for id := range map[string]bool{"pick": true, "out": true} {
		slot := app.Find("id:" + id).Parent
		if got, want := end(slot), end(value); got != want {
			t.Errorf("%s ends at %v of its row, the value of the one above at %v", id, got, want)
		}
	}
}

// TestHeaderTintColorsSelect gives a select in the system's header its TintColor, as UIKit does the symbols beside it, and follows it.
func TestHeaderTintColorsSelect(t *testing.T) {
	headless(t)
	red, blue := core.RGB(0xff0000), core.RGB(0x0000ff)
	android := iosEnv
	android.OS = core.OSAndroid
	for _, env := range []core.Environment{iosEnv, android} {
		env.HeaderHeight = 44
		var on *core.Signal[bool]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			SetAdapt(cx, Adapt{System: SystemAuto})
			on = core.NewSignal(cx, false)
			pick := func(id string) core.Node {
				return Select[int]{TestID: id, Label: id, Options: []Option[int]{{Value: 1, Label: "acme"}}, Value: func() int { return 1 }}
			}
			return base.NewNav(cx, "home").Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, _ string, _ func() int) base.NavPage {
				return NavPage(cx, base.NavPage{Title: "Home", HeaderStyle: core.Style{TintColor: red}, HeaderStyleFunc: func() core.Style {
					if on.Get() {
						return core.Style{TintColor: blue}
					}
					return core.Style{}
				}, Children: []core.Node{pick("page")}}, NavHeader{Leading: []core.Node{pick("start")}, Trailing: []core.Node{pick("end")}})
			})
		}, nsgotest.Environment(env))
		color := func(id string) any {
			if v := app.Find("id:" + id); v.Component != "" {
				return v.NativeProps["tint"]
			}
			return app.Find("id:" + id + " >> text:acme").TextStyle.Color
		}
		text := core.DefaultTheme().Light.Text
		check := func(want core.Color) {
			t.Helper()
			if start, end, page := color("start"), color("end"), color("page"); start != want || end != want || page != text {
				t.Errorf("%s: selects are %v and %v in the header and %v in the page, want %v, %v and %v", env.OS, start, end, page, want, want, text)
			}
		}
		check(red)
		app.Post(func() { on.Set(true) })
		app.Settle()
		check(blue)
	}
}
