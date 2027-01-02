package ui

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// TestMenu chooses items of a menu and its submenu: in a popup on
// desktops, in a sheet on phones.
func TestMenu(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var chosen string
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			wrap := core.NewSignal(cx, false)
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				Menu{TestID: "menu", Trigger: Button{Text: "Edit"}, Children: []core.Node{
					MenuItem{Text: "Copy", Shortcut: "⌘C", OnSelect: func() { chosen = "copy" }},
					MenuItem{Text: "Word wrap", Checked: wrap.Get, OnSelect: func() { wrap.Set(!wrap.Get()) }},
					MenuSeparator{},
					Submenu{Text: "Share", Back: "Back", Children: []core.Node{
						MenuItem{Text: "Email", OnSelect: func() { chosen = "email" }},
					}},
					MenuItem{Text: "Delete", Variant: MenuItemDanger, OnSelect: func() { chosen = "delete" }},
				}},
			}}
		})
		app.Press("menu")
		app.Press("role:menuitem Copy")
		if chosen != "copy" || app.Exists("role:menuitem Copy") {
			t.Fatalf("chose %q, want copy and the menu closed", chosen)
		}
		app.Press("menu")
		app.Press("role:menuitem Share")
		app.Press("role:menuitem Email")
		if chosen != "email" {
			t.Fatalf("chose %q from the submenu, want email", chosen)
		}
	})
}

// TestMenuFace draws the trigger from Face, which shows the app's state,
// and scrolls the items past MaxHeight.
func TestMenuFace(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			zone := core.NewSignal(cx, "UTC")
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				Menu{TestID: "menu", Label: "Zone", MaxHeight: 100, Face: core.Text{ContentFunc: zone.Get, Style: core.Style{FontSize: 13, Color: core.ColorText}}, Children: []core.Node{
					MenuItem{Text: "Tokyo", OnSelect: func() { zone.Set("Tokyo") }},
				}},
			}}
		})
		if trigger, face := app.Find("menu"), app.Find("text:UTC"); trigger.Frame.Size != face.Frame.Size {
			t.Fatalf("custom face = %v in trigger %v; the trigger must fit its face", face.Frame.Size, trigger.Frame.Size)
		}
		app.Press("menu")
		app.Press("role:menuitem Tokyo")
		app.Find("text:Tokyo")
	})
}

// TestSubmenuTextFunc follows its text while open without rendering the submenu again, so it stays open (#3362). It is a popup's: a sheet's submenu takes its menu's place, the row with the text gone.
func TestSubmenuTextFunc(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var mode *core.Signal[string]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			SetAdapt(cx, Adapt{})
			mode = core.NewSignal(cx, "Mode: plan")
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				Menu{TestID: "menu", Trigger: Button{Text: "Config"}, Children: []core.Node{
					Submenu{TextFunc: mode.Get, Back: "Back", Children: []core.Node{
						MenuItem{Text: "Fast", OnSelect: func() { mode.Set("Mode: fast") }, NoCloseOnSelect: true},
					}},
				}},
			}}
		})
		app.Press("menu")
		app.Press("role:menuitem Mode: plan")
		app.Press("role:menuitem Fast")
		if !app.Exists("role:menuitem Fast") {
			t.Fatal("the submenu closed as its text changed")
		}
		if !app.Exists("text:Mode: fast") && !app.Exists("label:Mode: fast") {
			t.Fatal("the submenu's text did not follow TextFunc")
		}
	})
}

// TestSubmenuBackFunc follows the label for returning on a sheet while the submenu stays open, and leaves a fixed one as it is (#7220).
func TestSubmenuBackFunc(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var back *core.Signal[string]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			SetAdapt(cx, Adapt{Compact: CompactOn})
			back = core.NewSignal(cx, "Back")
			next := MenuItem{Text: "Next", OnSelect: func() { back.Set("Return") }, NoCloseOnSelect: true}
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				Menu{TestID: "menu", Trigger: Button{Text: "Config"}, Children: []core.Node{
					Submenu{Text: "Live", BackFunc: back.Get, Children: []core.Node{next}},
					Submenu{Text: "Fixed", Back: "Home", Children: []core.Node{next}},
				}},
			}}
		})
		app.Press("menu")
		app.Press("role:menuitem Live")
		app.Find("text:Back")
		app.Press("role:menuitem Next")
		if !app.Exists("role:menuitem Next") {
			t.Fatal("the submenu closed as its label for returning changed")
		}
		app.Press("text:Return")
		app.Press("role:menuitem Fixed")
		app.Press("role:menuitem Next")
		app.Find("text:Home")
	})
}

// TestPopupSurfaceOpaqueElsewhereAndMenuGlassOnMacOS verifies that menus and
// popovers use an opaque surface outside native macOS and macOS's system menu
// backdrop material on native macOS.
func TestPopupSurfaceOpaqueElsewhereAndMenuGlassOnMacOS(t *testing.T) {
	headless(t)
	cases := []struct {
		name  string
		env   core.Environment
		glass bool
	}{
		{"macos", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US", PopupMaterials: true}, true},
		{"macos dark", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US", Dark: true, PopupMaterials: true}, true},
		{"macos simulated", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US", Simulated: true, PopupMaterials: true}, false},
		{"windows 11", core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, Locale: "en-US", PopupMaterials: true}, true},
		{"windows 10", core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, Locale: "en-US"}, false},
		{"linux with popup materials", core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, Locale: "en-US", PopupMaterials: true}, true},
		{"linux", core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, Locale: "en-US"}, false},
		{"web", core.Environment{OS: core.OSWeb, Idiom: core.IdiomDesktop, Locale: "en-US"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, palette := start(t, tc.env, func(*core.Scope) core.Node {
				return core.HStack(core.Style{Gap: 8},
					Menu{TestID: "menu", Trigger: Button{Text: "Menu"}, Children: []core.Node{MenuItem{Text: "Copy"}}},
					Popover{TestID: "pop", Trigger: Button{Text: "Pop"}, Children: []core.Node{core.Text{Content: "Body"}}},
				)
			})
			check := func(kind, selector string) {
				t.Helper()
				popup := app.Find(selector).Style
				if tc.glass {
					if popup.Background != Alpha(palette.Surface, 0.45) || popup.Material != core.BackdropRegular ||
						popup.Effects == nil || len(popup.Effects.BackdropFilters) != 1 {
						t.Fatalf("%s on %s: bg=%#x material=%v effects=%+v, want macOS menu glass", kind, tc.name, popup.Background, popup.Material, popup.Effects)
					}
					return
				}
				if popup.Background != palette.Surface || popup.Material != 0 ||
					(popup.Effects != nil && len(popup.Effects.BackdropFilters) != 0) {
					t.Fatalf("%s on %s: bg=%#x material=%v effects=%+v, want opaque surface %#x with no backdrop", kind, tc.name, popup.Background, popup.Material, popup.Effects, palette.Surface)
				}
			}
			app.Press("menu")
			check("menu", "role:menu")
			app.Press("role:menuitem Copy")
			app.Press("pop")
			check("popover", "role:dialog")
		})
	}
}

// TestMenuCheckColumn lines up the texts of a menu's items when one of them can be checked, in a popup and on a sheet, and leaves no room for a check in a menu or submenu without one.
func TestMenuCheckColumn(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var checkable *core.Signal[bool]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			checkable = core.NewSignal(cx, false)
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				Menu{TestID: "menu", Trigger: Button{Text: "View"}, Children: []core.Node{
					MenuItem{Text: "Copy", Icon: lucide.Copy},
					MenuItem{Text: "Paste"},
					core.Show{When: checkable.Get, Then: func(*core.Scope) core.Node {
						return MenuItem{Text: "Wrap", Checked: func() bool { return false }}
					}},
					Submenu{Text: "More", Back: "Back", Children: []core.Node{MenuItem{Text: "Email"}}},
				}},
			}}
		})
		x := func(text string) core.Points { return app.Find("text:" + text).WindowFrame().Origin.X }
		app.Press("menu")
		paste, copied, more := x("Paste"), x("Copy"), x("More")
		if paste != more || copied <= paste {
			t.Fatalf("without a check, Paste starts at %v, More at %v and Copy, after its icon, at %v", paste, more, copied)
		}
		checkable.Set(true)
		app.Settle()
		wrap := x("Wrap")
		if wrap <= paste || x("Paste") != wrap || x("More") != wrap || x("Copy")-copied != wrap-paste {
			t.Fatalf("with a check, Wrap starts at %v, Paste at %v, More at %v and Copy at %v", wrap, x("Paste"), x("More"), x("Copy"))
		}
		app.Press("role:menuitem More")
		email := app.Find("text:Email")
		if in := email.WindowFrame().Origin.X - email.Parent.WindowFrame().Origin.X; in > 20 {
			t.Fatalf("the submenu, which has no check, starts its text %v into the row", in)
		}
	})
}
