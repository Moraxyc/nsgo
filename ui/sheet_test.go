package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSheetNamesItsDialog(t *testing.T) {
	app, _ := start(t, phoneEnv, func(*core.Scope) core.Node {
		return Sheet{Open: func() bool { return true }, Label: "Filters", TestID: "filters",
			Children: []core.Node{core.Text{Content: "Filter choices"}}}
	})
	panel := app.Find("id:filters")
	if panel.Props.Role != core.RoleDialog || app.Find("role:dialog Filters").ID != panel.ID {
		t.Fatalf("sheet role = %v, label = %q", panel.Props.Role, panel.Props.Label)
	}
}

func TestSheetLabelFuncKeepsItsOpenContent(t *testing.T) {
	var label *core.Signal[string]
	app, _ := start(t, phoneEnv, func(cx *core.Scope) core.Node {
		label = core.NewSignal(cx, "Filters")
		return Sheet{Open: func() bool { return true }, LabelFunc: label.Get, TestID: "filters",
			Children: []core.Node{Input{Label: "Search", TestID: "query"}}}
	})
	panel := app.Find("role:dialog Filters")
	app.Type("query", "draft")
	field := app.Find("query")
	focused := field.Focused
	app.Post(func() { label.Set("Search filters") })
	app.Settle()
	if updated := app.Find("role:dialog Search filters"); updated.ID != panel.ID || updated.ID != app.Find("filters").ID {
		t.Fatal("changing the accessible name replaced the sheet")
	}
	if updated := app.Find("query"); updated.ID != field.ID || updated.Text != "draft" || updated.Focused != focused {
		t.Fatal("changing the accessible name reset its input")
	}
}

func TestSheetCloseOnSwipe(t *testing.T) {
	for _, test := range []struct {
		name    string
		enabled bool
	}{{"default", false}, {"enabled", true}} {
		t.Run(test.name, func(t *testing.T) {
			var open *core.Signal[bool]
			closed := 0
			app, _ := start(t, phoneEnv, func(cx *core.Scope) core.Node {
				open = core.NewSignal(cx, true)
				return Sheet{Open: open.Get, CloseOnSwipe: test.enabled, TestID: "filters",
					Style:    core.Style{Height: core.Pt(300)},
					OnClose:  func() { closed++; open.Set(false) },
					Children: []core.Node{core.Text{Content: "Filter choices", TestID: "choices"}}}
			})
			app.Advance(300 * time.Millisecond)
			app.Drag("filters", core.Point{Y: 120})
			app.Advance(250 * time.Millisecond)
			if test.enabled {
				if closed != 1 || app.Exists("choices") {
					t.Fatalf("swipe closed %d times, content visible = %v", closed, app.Exists("choices"))
				}
			} else if closed != 0 || !app.Exists("choices") {
				t.Fatalf("default sheet closed %d times, content visible = %v", closed, app.Exists("choices"))
			}
		})
	}
}

func TestSheetStyleOverridesSurface(t *testing.T) {
	app, _ := start(t, phoneEnv, func(*core.Scope) core.Node {
		return Sheet{Open: func() bool { return true },
			Style:    core.Style{Background: core.RGB(0x123456), CornerRadii: core.Corners{TopLeft: 28, TopRight: 28}, Padding: core.All(24)},
			Children: []core.Node{core.Text{Content: "Sheet body", TestID: "body"}}}
	})
	surface := app.Find("id:body").Parent
	if surface.Style.Background != core.RGB(0x123456) {
		t.Fatalf("sheet background = %x, want 123456", surface.Style.Background)
	}
	if surface.Style.Corners != (core.Corners{TopLeft: 28, TopRight: 28}) {
		t.Fatalf("sheet corners = %+v", surface.Style.Corners)
	}
	if body := app.Find("id:body"); body.Frame.Origin.X != 24 || body.Frame.Origin.Y != 41 {
		t.Fatalf("sheet padding was not applied: surface=%+v body=%+v", surface.Frame, body.Frame)
	}
}

// TestSheetCornerRadiusRoundsEveryCorner checks that a CornerRadius alone replaces the default rounded top rather than being outranked by it.
func TestSheetCornerRadiusRoundsEveryCorner(t *testing.T) {
	app, _ := start(t, phoneEnv, func(*core.Scope) core.Node {
		return Sheet{Open: func() bool { return true }, Style: core.Style{CornerRadius: 24},
			Children: []core.Node{core.Text{Content: "Sheet body", TestID: "body"}}}
	})
	surface := app.Find("id:body").Parent
	if surface.Style.CornerRadius != 24 || surface.Style.Corners != (core.Corners{}) {
		t.Fatalf("sheet corners = radius %v, corners %+v; want 24 on every corner", surface.Style.CornerRadius, surface.Style.Corners)
	}
}

// TestSheetStyleKeepsGrabberAndSafeArea checks that a style without padding keeps the grabber and the bottom safe-area inset.
func TestSheetStyleKeepsGrabberAndSafeArea(t *testing.T) {
	e := phoneEnv
	e.SafeArea = core.Edges{Top: 47, Bottom: 34}
	app, _ := start(t, e, func(*core.Scope) core.Node {
		return Sheet{Open: func() bool { return true }, Style: core.Style{Background: core.RGB(0x123456)},
			Children: []core.Node{core.Text{Content: "Sheet body", TestID: "body"}}}
	})
	body := app.Find("id:body")
	surface := body.Parent
	if grabber := surface.Children[0]; grabber.Frame.Size.Width != 36 || grabber.Frame.Size.Height != 5 {
		t.Fatalf("grabber = %+v, want 36x5", grabber.Frame)
	}
	if body.Frame.Origin.X != 16 || body.Frame.Origin.Y != 25 {
		t.Fatalf("body = %+v, want the default padding", body.Frame)
	}
	if below := surface.Frame.Size.Height - body.Frame.Origin.Y - body.Frame.Size.Height; below != 34+16 {
		t.Fatalf("space below the body = %v, want the safe area 34 + 16", below)
	}
}

// TestSheetStyleFuncFollowsAppearanceAndSignals checks that StyleFunc restyles the open sheet in place when the appearance or a signal it reads changes.
func TestSheetStyleFuncFollowsAppearanceAndSignals(t *testing.T) {
	for _, e := range []core.Environment{phoneEnv, func() core.Environment { d := phoneEnv; d.Dark = true; return d }()} {
		var radius *core.Signal[core.Points]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			radius = core.NewSignal(cx, core.Points(12))
			colors := ColorsOf(cx)
			return Sheet{Open: func() bool { return true }, StyleFunc: func() core.Style {
				return core.Style{Background: colors.Accent(), CornerRadii: core.Corners{TopLeft: radius.Get(), TopRight: radius.Get()}}
			}, Children: []core.Node{core.Text{Content: "Sheet body", TestID: "body"}}}
		})
		check := func(dark bool, r core.Points) {
			t.Helper()
			palette := core.DefaultTheme().Light
			if dark {
				palette = core.DefaultTheme().Dark
			}
			s := app.Find("id:body").Parent.Style
			if s.Background != palette.Accent {
				t.Fatalf("dark=%v: sheet background = %v, want %v", dark, s.Background, palette.Accent)
			}
			if s.Corners != (core.Corners{TopLeft: r, TopRight: r}) {
				t.Fatalf("dark=%v: sheet corners = %+v, want top %v", dark, s.Corners, r)
			}
		}
		check(e.Dark, 12)
		id := app.Find("id:body").Parent.ID
		e.Dark = !e.Dark
		app.SetEnvironment(e)
		check(e.Dark, 12)
		app.Post(func() { radius.Set(30) })
		app.Settle()
		check(e.Dark, 30)
		if app.Find("id:body").Parent.ID != id {
			t.Fatal("restyling rebuilt the sheet's surface")
		}
	}
}

func TestSheetRespondsToKeyboardHeight(t *testing.T) {
	e := phoneEnv
	e.SafeArea = core.Edges{Top: 47, Bottom: 34}
	app, _ := start(t, e, func(*core.Scope) core.Node {
		return Sheet{Open: func() bool { return true }, TestID: "sheet",
			Children: []core.Node{core.Text{Content: "Sheet body", TestID: "body"}}}
	})

	body := app.Find("id:body")
	surface := body.Parent
	if got := surface.Frame.Origin.Y + surface.Frame.Size.Height; got != 844 {
		t.Fatalf("initial sheet bottom = %v, want 844", got)
	}
	if below := surface.Frame.Size.Height - body.Frame.Origin.Y - body.Frame.Size.Height; below != 34+16 {
		t.Fatalf("space below body without keyboard = %v, want 50", below)
	}

	kb := e
	kb.KeyboardHeight = 300
	app.SetEnvironment(kb)

	body = app.Find("id:body")
	surface = body.Parent
	if got := surface.Frame.Origin.Y + surface.Frame.Size.Height; got != 544 {
		t.Fatalf("raised sheet bottom = %v, want 544", got)
	}
	if below := surface.Frame.Size.Height - body.Frame.Origin.Y - body.Frame.Size.Height; below != 16 {
		t.Fatalf("space below body with keyboard = %v, want 16", below)
	}

	app.SetEnvironment(e)
	body = app.Find("id:body")
	surface = body.Parent
	if got := surface.Frame.Origin.Y + surface.Frame.Size.Height; got != 844 {
		t.Fatalf("restored sheet bottom = %v, want 844", got)
	}
	if below := surface.Frame.Size.Height - body.Frame.Origin.Y - body.Frame.Size.Height; below != 34+16 {
		t.Fatalf("restored space below body = %v, want 50", below)
	}

	t.Run("constrains-max-height-and-dismisses-keyboard", func(t *testing.T) {
		var open *core.Signal[bool]
		app, _ := start(t, kb, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return Sheet{
				Open:    open.Get,
				OnClose: func() { open.Set(false) },
				TestID:  "sheet",
				Style:   core.Style{Height: core.Pt(600)},
				Children: []core.Node{
					Input{AutoFocus: true, TestID: "field", Label: "Search"},
				},
			}
		}, nsgotest.ManualFrames())
		app.Advance(300 * time.Millisecond)
		f := app.Find("id:sheet").Frame
		if f.Origin.Y != 47 || f.Size.Height != 497 || f.Origin.Y+f.Size.Height != 544 {
			t.Fatalf("tall ui.Sheet frame = %+v, want origin.y=47 height=497 bottom=544", f)
		}
		if !app.Find("id:field").Focused {
			t.Fatal("input inside ui.Sheet is not focused")
		}
		app.Key("escape")
		if app.Find("id:field").Focused {
			t.Fatal("closing ui.Sheet did not dismiss keyboard focus")
		}
		app.Advance(250 * time.Millisecond)
		app.WaitForGone("id:sheet", time.Second)
	})
}

// TestSheetRestsAtADetent checks that ui.Sheet passes its detents to base.Sheet: as tall as the largest, resting at the one given.
func TestSheetRestsAtADetent(t *testing.T) {
	var changes []base.SheetDetent
	app, _ := start(t, phoneEnv, func(*core.Scope) core.Node {
		return Sheet{Open: func() bool { return true }, TestID: "sheet",
			Detents: []base.SheetDetent{base.DetentHeight(300), base.DetentLarge}, DefaultDetent: base.DetentHeight(300),
			OnDetentChange: func(d base.SheetDetent) { changes = append(changes, d) },
			Children:       []core.Node{core.Text{Content: "Sheet body"}}}
	})
	app.Advance(time.Second)
	panel := app.Find("id:sheet")
	if h := panel.Frame.Size.Height; h != 844 {
		t.Fatalf("panel height %v, want the largest detent's 844", h)
	}
	if y := panel.Animated.TranslateY; y < 543.5 || y > 544.5 {
		t.Fatalf("the panel stands %v below its top, want 544 at 300 points", y)
	}
	app.AccessibilityAction("role:adjustable Sheet size", core.ActionIncrement)
	app.Advance(time.Second)
	if y := app.Find("id:sheet").Animated.TranslateY; y < -0.5 || y > 0.5 || !slices.Equal(changes, []base.SheetDetent{base.DetentLarge}) {
		t.Fatalf("after increment: %v below the top, changes %v", y, changes)
	}
}

// TestSheetGrabber checks that ui.Sheet's and ui.Dialog's grabbers are base.Sheet's, adjustable between the detents and named in the app's language, in today's look.
func TestSheetGrabber(t *testing.T) {
	i18n.SetApp(i18n.NewCatalog("en", "zh-Hans", "ja"))
	defer i18n.SetApp(nil)
	detents := []base.SheetDetent{base.DetentMedium, base.DetentLarge}
	for _, c := range []struct {
		name string
		// body is how far below the panel's top the body stands.
		body core.Points
		node func() core.Node
	}{
		{"sheet", 25, func() core.Node {
			return Sheet{Open: func() bool { return true }, TestID: "sheet", Detents: detents, Children: []core.Node{core.Text{Content: "Body", TestID: "body"}}}
		}},
		{"dialog", 33, func() core.Node {
			return Dialog{Open: func() bool { return true }, TestID: "sheet", Detents: detents, Children: []core.Node{core.Text{Content: "Body", TestID: "body"}}}
		}},
	} {
		for _, l := range []struct{ locale, label string }{{"en-US", "Sheet size"}, {"zh-Hans", "面板大小"}, {"ja", "シートのサイズ"}} {
			t.Run(c.name+"/"+l.locale, func(t *testing.T) {
				e := phoneEnv
				e.Locale = l.locale
				e.SafeArea = core.Edges{Top: 44, Bottom: 34}
				app, _ := start(t, e, func(*core.Scope) core.Node { return c.node() })
				app.Advance(time.Second)
				grabber := app.Find("role:adjustable " + l.label)
				panel := app.Find("id:sheet")
				if grabber.Parent.ID != panel.ID || panel.Children[0].ID != grabber.ID {
					t.Fatal("the grabber is not at the top of the panel")
				}
				if f := grabber.Frame; f.Size.Width != 36 || f.Size.Height != 5 || f.Origin.Y != 8 || f.Origin.X != (panel.Frame.Size.Width-36)/2 {
					t.Fatalf("grabber = %+v in a panel %v wide, want 36x5 centered 8 from the top", f, panel.Frame.Size.Width)
				}
				if v := grabber.Props.Value; v.Now != 0 || v.Max != 1 {
					t.Fatalf("grabber value = %+v, want 0 of 1", v)
				}
				app.AccessibilityAction("role:adjustable "+l.label, core.ActionIncrement)
				app.Advance(time.Second)
				if v := app.Find("role:adjustable " + l.label).Props.Value; v.Now != 1 {
					t.Fatalf("after increment the grabber value = %+v, want 1", v)
				}
				if y := app.Find("id:sheet").Animated.TranslateY; y < -0.5 || y > 0.5 {
					t.Fatalf("after increment the panel stands %v below its top", y)
				}
				// The body keeps its place under the grabber.
				body := app.Find("id:body")
				y := body.Frame.Origin.Y
				for p := body.Parent; p.ID != panel.ID; p = p.Parent {
					y += p.Frame.Origin.Y
				}
				if y != c.body {
					t.Fatalf("body stands %v below the panel's top, want %v", y, c.body)
				}
			})
		}
	}
}

// TestSheetHidesTheDialogGrabber checks that NoGrabber and Bare leave out ui.Dialog's grabber.
func TestSheetHidesTheDialogGrabber(t *testing.T) {
	for _, d := range []Dialog{{NoGrabber: true}, {Bare: true}} {
		d.Open = func() bool { return true }
		d.Detents = []base.SheetDetent{base.DetentMedium, base.DetentLarge}
		d.Children = []core.Node{core.Text{Content: "Body"}}
		app, _ := start(t, phoneEnv, func(*core.Scope) core.Node { return d })
		if app.Exists("role:adjustable") {
			t.Errorf("NoGrabber %v, Bare %v: the grabber shows", d.NoGrabber, d.Bare)
		}
	}
}

// TestSheetsKeepClearOfSideSafeArea lays a phone held sideways out, with a notch wider than what the other side keeps clear of: a sheet reaches the window's edges and what it, a dialog and a menu shown as sheets hold stays off both insets, whichever way the layout runs.
func TestSheetsKeepClearOfSideSafeArea(t *testing.T) {
	content := []core.Node{core.View{TestID: "content", Style: core.Style{Height: core.Pt(40)}}}
	open := func() bool { return true }
	for name, tc := range map[string]struct {
		node core.Node
		pad  core.Points
	}{
		"sheet":  {Sheet{Open: open, TestID: "panel", Children: content}, 16},
		"dialog": {Dialog{Open: open, TestID: "panel", Children: content}, 16},
		"menu":   {Menu{Open: open, TestID: "panel", Trigger: Button{Text: "More"}, Children: content}, 0},
	} {
		for _, rtl := range []bool{false, true} {
			t.Run(name+map[bool]string{true: " right to left"}[rtl], func(t *testing.T) {
				e := phoneEnv
				e.RTL = rtl
				e.SafeArea = core.Edges{Left: 59, Right: 24, Bottom: 21}
				app, _ := start(t, e, func(cx *core.Scope) core.Node {
					SetAdapt(cx, Adapt{Compact: CompactOn})
					return tc.node
				}, nsgotest.Size(844, 390))
				app.Advance(time.Second)
				got := app.Find("id:content").Bounds()
				if left, right := got.Origin.X, 844-got.Origin.X-got.Size.Width; left != 59+tc.pad || right != 24+tc.pad {
					t.Errorf("the content is %v from the left and %v from the right, want %v and %v", left, right, 59+tc.pad, 24+tc.pad)
				}
				for panel := app.Find("id:content"); panel != nil; panel = panel.Parent {
					if b := panel.Bounds(); b.Origin.X == 0 && b.Size.Width == 844 && b.Size.Height < 390 {
						return
					}
				}
				t.Error("no panel reaches the window's edges")
			})
		}
	}
}

func TestSheetFinishesMotionWhenOpenReadsAnotherSignal(t *testing.T) {
	t.Run("closing", func(t *testing.T) {
		var open *core.Signal[bool]
		var other *core.Signal[int]
		app, _ := start(t, phoneEnv, func(cx *core.Scope) core.Node {
			open, other = core.NewSignal(cx, true), core.NewSignal(cx, 0)
			return Sheet{
				TestID:   "sheet",
				Open:     func() bool { other.Get(); return open.Get() },
				OnClose:  func() {},
				Children: []core.Node{core.Text{Content: "inside"}},
			}
		})
		app.Advance(time.Second)
		app.Post(func() { open.Set(false) })
		app.Advance(100 * time.Millisecond) // halfway through 200 ms motion out
		app.Post(func() { other.Set(1) })   // Open still returns false
		app.Advance(5 * time.Second)
		if app.Exists("id:sheet") {
			t.Fatalf("still mounted, %v below its place", app.Find("id:sheet").Animated.TranslateY)
		}
	})

	t.Run("reopening", func(t *testing.T) {
		var open *core.Signal[bool]
		var other *core.Signal[int]
		app, _ := start(t, phoneEnv, func(cx *core.Scope) core.Node {
			open, other = core.NewSignal(cx, true), core.NewSignal(cx, 0)
			return Sheet{
				TestID:   "sheet",
				Open:     func() bool { other.Get(); return open.Get() },
				OnClose:  func() {},
				Children: []core.Node{core.Text{Content: "inside"}},
			}
		})
		app.Advance(time.Second)
		app.Post(func() { open.Set(false) })
		app.Advance(150 * time.Millisecond)
		app.Post(func() { open.Set(true) })
		app.Advance(50 * time.Millisecond)
		app.Post(func() { other.Set(1) }) // Open still returns true
		app.Advance(5 * time.Second)
		if !app.Exists("id:sheet") {
			t.Fatal("reopened sheet unmounted")
		}
		if y := app.Find("id:sheet").Animated.TranslateY; y < -0.5 || y > 0.5 {
			t.Fatalf("reopened sheet stalled %v below its place, want 0", y)
		}
	})
}
