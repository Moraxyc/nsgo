package nsgotest

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// An empty selector, or an empty part of a chain, names nothing and fails rather than matching an empty text; an empty value after a kind stays valid.
func TestEmptySelectorsAreRefused(t *testing.T) {
	for selector, want := range map[string]string{
		"":                          "an empty selector",
		"   ":                       "an empty selector",
		"id:card >> ":               "an empty selector part",
		" >> text:Save":             "an empty selector part",
		"id:card >>  >> text:Save":  "an empty selector part",
		"id:card >> \t >> text:Abc": "an empty selector part",
	} {
		if _, err := parseSelector(selector); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseSelector(%q) = %v, want %q", selector, err, want)
		}
	}
	for _, selector := range []string{"text:", "label:", "id:", "id:card  >>  text:Save", "text:Save >> nth=0"} {
		if _, err := parseSelector(selector); err != nil {
			t.Errorf("parseSelector(%q) = %v, want it valid", selector, err)
		}
	}
	if msg := fails(t, func(tb testing.TB) {
		Start(tb, func(*core.Scope) core.Node { return core.Text{Content: ""} }).Query("")
	}); !strings.Contains(msg, "an empty selector") {
		t.Errorf("Query(\"\") fails with %q", msg)
	}
}

// A role's name joins the texts inside it without the blank ones, as the accessible name computation drops empty parts.
func TestRoleNamesSkipBlankTexts(t *testing.T) {
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.View{TestID: "save", Role: core.RoleButton, OnPress: func(core.PressEvent) {}, Children: []core.Node{
				core.Text{Content: "Save"},
				core.Text{Content: ""},
				core.Text{Content: "  "},
				core.Text{Content: "now"},
			}},
		}}
	})
	if got := app.Find(`role:button "Save now"`); got.Props.TestID != "save" {
		t.Errorf("role:button \"Save now\" found %q", got.Props.TestID)
	}
	if !app.Exists("role:button Save now") {
		t.Error("role:button Save now finds nothing")
	}
}

// A quick press counts as the next click only near the last one, as platforms count double clicks: another part of the same view, such as a second cell of a grid drawn in one view, starts a new row of clicks.
func TestAQuickPressFarFromTheLastIsAFirstClick(t *testing.T) {
	var presses, downs []int
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{core.View{
			TestID: "grid", Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)},
			OnPress:     func(e core.PressEvent) { presses = append(presses, e.Clicks) },
			OnMouseDown: func(e core.MouseButtonEvent) { downs = append(downs, e.Clicks) },
		}}}
	}, Environment(driver.Environment{OS: core.OSMacOS}))
	app.PressAt("id:grid", driver.Point{X: 10, Y: 10})
	app.PressAt("id:grid", driver.Point{X: 150, Y: 10})
	app.PressAt("id:grid", driver.Point{X: 152, Y: 13})
	if want := []int{1, 1, 2}; !slices.Equal(presses, want) {
		t.Errorf("presses counted %v, want %v", presses, want)
	}
	for _, x := range []driver.Points{10, 150, 153} {
		app.MouseDownAt("id:grid", driver.Point{X: x, Y: 50}, driver.MouseButtonMiddle)
		app.MouseUpAt("id:grid", driver.Point{X: x, Y: 50}, driver.MouseButtonMiddle)
	}
	if want := []int{1, 1, 2}; !slices.Equal(downs, want) {
		t.Errorf("middle buttons counted %v, want %v", downs, want)
	}
}

// A right click outside an open overlay that closes on presses outside closes it and still reaches the view under it, as the desktops and the browser report a secondary press outside before the context menu.
func TestARightClickOutsideAnOpenOverlayClosesIt(t *testing.T) {
	for _, step := range []string{"RightClick", "RightClickAt"} {
		t.Run(step, func(t *testing.T) {
			var menus int
			app := Start(t, func(cx *core.Scope) core.Node {
				open := core.NewSignal(cx, true)
				var anchor core.Ref
				return core.View{Children: []core.Node{
					core.View{Ref: &anchor, Style: core.Style{Width: core.Pt(60), Height: core.Pt(20)}},
					core.View{TestID: "page", Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)},
						OnContextMenu: func(core.ContextMenuEvent) { menus++ }},
					core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
						return core.Overlay{Anchor: &anchor, Placement: core.PlaceBottom, TestID: "menu",
							Style:          core.Style{Width: core.Pt(80), Height: core.Pt(30)},
							OnPressOutside: func(core.Point) { open.Set(false) },
							Children:       []core.Node{core.Text{Content: "Copy"}}}
					}},
				}}
			}, Environment(driver.Environment{OS: core.OSMacOS}))
			if !app.Exists("id:menu") {
				t.Fatal("the menu is not open")
			}
			if step == "RightClick" {
				app.RightClick("id:page")
			} else {
				app.RightClickAt("id:page", driver.Point{X: 150, Y: 80})
			}
			if app.Exists("id:menu") {
				t.Error("the menu stayed open after a right click outside it")
			}
			if menus != 1 {
				t.Errorf("the page heard %d context menus, want 1", menus)
			}
		})
	}
}

// An overlay a desktop shows past its window, as a tooltip above a view at the window's top edge, is on screen past the window's edges: queries find it and its text, as presses and hovers already reach it.
func TestAnOverlayShownBeyondItsWindowIsOnScreen(t *testing.T) {
	app := Start(t, func(*core.Scope) core.Node {
		var anchor core.Ref
		return core.View{Children: []core.Node{
			core.View{Ref: &anchor, TestID: "anchor", Style: core.Style{Width: core.Pt(60), Height: core.Pt(20)}},
			core.Overlay{Anchor: &anchor, Placement: core.PlaceTop, TestID: "tip",
				Style:    core.Style{Width: core.Pt(90), Height: core.Pt(25)},
				Children: []core.Node{core.Text{Content: "Copy the id"}}},
		}}
	}, Environment(driver.Environment{OS: core.OSMacOS}))
	// A work area around the window, which starts 100 points from its left and 50 from its top.
	app.dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayArea,
		Point: driver.Point{X: -100, Y: -50}, Size: driver.Size{Width: 1280, Height: 800}})
	app.Settle()
	tip := app.FindMounted("id:tip")
	if !tip.Props.BeyondWindow || tip.Frame.Origin.Y >= 0 {
		t.Fatalf("the tip is at %v (past the window: %v), want it above the window's top", tip.Frame, tip.Props.BeyondWindow)
	}
	if !app.Exists("id:tip") || !slices.Contains(app.Texts(), "Copy the id") {
		t.Errorf("the tip past the window is not on screen: texts %q", app.Texts())
	}
}

// A List's sticky cells pin headless as on the platforms: after a scroll a sticky row stays at the list's top, for frames, queries and presses, and a press there reaches it rather than the row scrolled under it.
func TestAListsStickyCellsPin(t *testing.T) {
	var pressed []int
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Height: core.Pt(300)}, Children: []core.Node{core.List{
			TestID: "list", Style: core.Style{Height: core.Pt(200), Width: core.Pt(200)},
			Count: func() int { return 40 }, StickyHeaderIndices: []int{0},
			Row: func(_ *core.Scope, row core.ListRow) core.Node {
				i := row.Index()
				return core.View{TestID: fmt.Sprintf("row%d", i), Style: core.Style{Height: core.Pt(40)},
					OnPress:  func(core.PressEvent) { pressed = append(pressed, i) },
					Children: []core.Node{core.Text{Content: fmt.Sprintf("Row %d", i)}}}
			},
		}}}
	})
	app.Scroll("id:list", 200)
	list := app.Find("id:list").Bounds()
	if got := app.Find("id:row0").Bounds().Origin.Y; got != list.Origin.Y {
		t.Errorf("the sticky row is at %v after a scroll, want the list's top %v", got, list.Origin.Y)
	}
	if !slices.Contains(app.Texts(), "Row 0") {
		t.Errorf("the sticky row's text is not on screen: %q", app.Texts())
	}
	app.Press("id:row0")
	app.PressAt("id:list", driver.Point{X: 100, Y: 20})
	app.Press("id:row6")
	if want := []int{0, 0, 6}; !slices.Equal(pressed, want) {
		t.Errorf("presses reached rows %v, want %v", pressed, want)
	}
	if got := app.Find("id:row6").Bounds().Origin.Y; got != list.Origin.Y+40 {
		t.Errorf("row 6 is at %v, want 40 below the list's top %v", got, list.Origin.Y)
	}
}

// A Sticky view that is not a direct child of its scroll view pins headless too: its frame, a query of what it holds and a press at the edge it sticks to all follow it, while the view around it stays where the layout put it.
func TestANestedStickyViewPins(t *testing.T) {
	var pressed []string
	press := func(name string) func(core.PressEvent) {
		return func(core.PressEvent) { pressed = append(pressed, name) }
	}
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Height: core.Pt(300)}, Children: []core.Node{core.Scroll{
			TestID: "scroll", Style: core.Style{Height: core.Pt(200), Width: core.Pt(200)},
			Children: []core.Node{core.View{TestID: "page", Children: []core.Node{
				core.View{TestID: "body", Style: core.Style{Height: core.Pt(600)}, OnPress: press("body")},
				core.View{TestID: "bar", Style: core.Style{Position: core.Sticky, Bottom: core.Pt(0), Height: core.Pt(40)}, OnPress: press("bar"),
					Children: []core.Node{core.Text{TestID: "go", Content: "Go"}}},
			}}},
		}}}
	})
	scroll := app.Find("id:scroll").WindowFrame()
	page := app.Find("id:page").WindowFrame().Origin.Y
	inside := app.Find("id:go").WindowFrame().Origin.Y - app.Find("id:bar").WindowFrame().Origin.Y
	var offset core.Points
	for _, by := range []core.Points{0, 150, 290} {
		if by > 0 {
			app.Scroll("id:scroll", by)
			offset += by
		}
		bar := app.Find("id:bar")
		if got, want := bar.WindowFrame().Origin.Y, scroll.Origin.Y+160; got != want {
			t.Errorf("at offset %v the bar is at %v, want the scroll view's bottom edge %v", offset, got, want)
		}
		if got, want := app.Find("id:go").WindowFrame().Origin.Y, scroll.Origin.Y+160+inside; got != want {
			t.Errorf("at offset %v the bar's text is at %v, want %v", offset, got, want)
		}
		if got, want := app.Find("id:page").WindowFrame().Origin.Y, page-offset; got != want {
			t.Errorf("at offset %v the view around the bar is at %v, want %v", offset, got, want)
		}
		if !slices.Contains(app.Texts(), "Go") {
			t.Errorf("at offset %v the bar's text is not on screen: %q", offset, app.Texts())
		}
		pressed = nil
		app.PressAt("id:scroll", driver.Point{X: 100, Y: 180})
		app.PressAt("id:scroll", driver.Point{X: 100, Y: 100})
		if want := []string{"bar", "body"}; !slices.Equal(pressed, want) {
			t.Errorf("at offset %v presses reached %v, want %v", offset, pressed, want)
		}
	}
}

// A span's TestID names its characters: id: and a bare selector find the span by it across every text in scope, whichever text comes first, before a bare selector falls back to text.
func TestSpansAreFoundByTestIDBeforeText(t *testing.T) {
	red, blue := core.RGB(0xff0000), core.RGB(0x0000ff)
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{
			// A text showing the test ID as characters comes before the span named by it.
			core.Text{TestID: "first", Spans: []core.Span{{Content: "price", Style: core.Style{Color: blue}}}},
			core.Text{TestID: "second", Spans: []core.Span{
				{Content: "Total: "},
				{Content: "42", TestID: "price", Style: core.Style{Color: red}},
			}},
			core.Text{TestID: "third", Spans: []core.Span{{Content: "Save", Style: core.Style{Color: blue}}}},
		}}
	})
	for _, selector := range []string{"id:price", "price", "id:second >> price", "id:second >> id:price"} {
		if got := app.SpanStyle(selector).Color; got != red {
			t.Errorf("SpanStyle(%q) is %v, want the span named price's red", selector, got)
		}
	}
	if got := app.SpanStyle("Save").Color; got != blue {
		t.Errorf("a bare selector no span's test ID names falls back to the text: %v", got)
	}
	if msg := fails(t, func(tb testing.TB) {
		Start(tb, func(*core.Scope) core.Node {
			return core.View{Children: []core.Node{
				core.Text{Spans: []core.Span{{Content: "a", TestID: "x"}}},
				core.Text{Spans: []core.Span{{Content: "b", TestID: "x"}}},
			}}
		}).Span("id:x")
	}); !strings.Contains(msg, "2 spans match") {
		t.Errorf("two spans named alike fail with %q", msg)
	}
}

// Shift+F10 on Windows and Linux and Control+Return on macOS open a focused field's context menu, as their fields do, at the field's bottom-start corner.
func TestKeyOpensAFocusedFieldsContextMenu(t *testing.T) {
	for system, keys := range map[core.OS][2]string{core.OSWindows: {"shift+f10", "ctrl+enter"}, core.OSLinux: {"shift+f10", "ctrl+enter"}, core.OSMacOS: {"ctrl+enter", "shift+f10"}} {
		t.Run(string(system), func(t *testing.T) {
			var menus []core.ContextMenuEvent
			app := Start(t, func(*core.Scope) core.Node {
				return core.View{Children: []core.Node{core.Input{TestID: "field", Style: core.Style{Width: core.Pt(200), Height: core.Pt(30)},
					OnContextMenu: func(e core.ContextMenuEvent) { menus = append(menus, e) }}}}
			}, Environment(driver.Environment{OS: system, Idiom: core.IdiomDesktop}))
			app.Focus("id:field")
			app.Key(keys[0])
			if len(menus) != 1 {
				t.Fatalf("%s opened %d context menus, want 1", keys[0], len(menus))
			}
			if e := menus[0]; e.Position != (core.Point{Y: 30}) || !e.Modifiers.Shift && !e.Modifiers.Control {
				t.Errorf("the menu opened with %+v, want at the field's bottom-start with the key's modifier", e)
			}
			for _, key := range []string{"f10", "enter", keys[1]} {
				app.Key(key)
				if len(menus) != 1 {
					t.Errorf("%s opened a context menu", key)
				}
			}
		})
	}
}

// LayoutTree gives the surface's views as a tree in their children's order, with frames in surface points and whether a view around them hides or clips them.
func TestLayoutTreeReadsTheViewsAsATree(t *testing.T) {
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.Edges{Top: 10, Left: 20}}, Children: []core.Node{
			core.View{TestID: "card", Style: core.Style{Width: core.Pt(100), Height: core.Pt(50), Overflow: core.Hidden}, Children: []core.Node{
				core.View{TestID: "wide", Style: core.Style{Width: core.Pt(150), Height: core.Pt(20)}},
				core.Text{TestID: "title", Content: "Title"},
			}},
			core.View{TestID: "gone", Style: core.Style{Visibility: core.VisibilityHidden, Height: core.Pt(20)}, Children: []core.Node{
				core.View{TestID: "inside", Style: core.Style{Height: core.Pt(10)}},
			}},
		}}
	})
	tree := app.LayoutTree()
	byID := map[string]*LayoutNode{}
	var ids []string
	var walk func(n *LayoutNode)
	walk = func(n *LayoutNode) {
		if id := n.View.Props.TestID; id != "" {
			byID[id] = n
			ids = append(ids, id)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(tree)
	if want := []string{"card", "wide", "title", "gone", "inside"}; !slices.Equal(ids, want) {
		t.Fatalf("the tree holds %v, want %v in order", ids, want)
	}
	if got := byID["wide"].Frame; got != (core.Bounds{Origin: core.Point{X: 20, Y: 10}, Size: core.Size{Width: 150, Height: 20}}) {
		t.Errorf("wide's frame is %v", got)
	}
	if !byID["wide"].Clipped || byID["title"].Clipped || byID["card"].Clipped {
		t.Errorf("clipped: wide %v, title %v, card %v; want only wide", byID["wide"].Clipped, byID["title"].Clipped, byID["card"].Clipped)
	}
	if !byID["gone"].Hidden || !byID["inside"].Hidden || byID["card"].Hidden {
		t.Errorf("hidden: gone %v, inside %v, card %v; want gone and inside", byID["gone"].Hidden, byID["inside"].Hidden, byID["card"].Hidden)
	}
	if byID["title"].View.Kind != KindText {
		t.Errorf("title is a %v", byID["title"].View.Kind)
	}
}

// A view's AccessibilityCurrent reaches its props, as a pagination moves its current page, and "state:current" finds the current item.
func TestTheCurrentItemIsQueried(t *testing.T) {
	var page *core.Signal[int]
	app := Start(t, func(cx *core.Scope) core.Node {
		page = core.NewSignal(cx, 1)
		var pages []core.Node
		for i := 1; i <= 3; i++ {
			pages = append(pages, core.View{TestID: fmt.Sprintf("page%d", i), Role: core.RoleButton, OnPress: func(core.PressEvent) {},
				Style: core.Style{Height: core.Pt(20)},
				AccessibilityCurrent: func() core.AccessibilityCurrent {
					if page.Get() == i {
						return core.AccessibilityCurrentPage
					}
					return core.AccessibilityCurrentNone
				}})
		}
		return core.View{Children: pages}
	})
	if got := app.Find("state:current").Props.TestID; got != "page1" {
		t.Errorf("state:current found %q, want page1", got)
	}
	page.Set(3)
	app.Settle()
	if got := app.Find("role:button >> nth=2").Props.Current; got != core.AccessibilityCurrentPage || got.String() != "page" {
		t.Errorf("the third page's current is %v (%q)", got, got.String())
	}
	if got := app.Query("state:current"); len(got) != 1 || got[0].Props.TestID != "page3" {
		t.Errorf("state:current found %d views after the page moved", len(got))
	}
}

func TestRightClickHitsInlineLinkSpanAndBubblesOutside(t *testing.T) {
	var hits []string
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{
			TestID:        "outer",
			Style:         core.Style{Width: core.Pt(240), Height: core.Pt(40)},
			OnContextMenu: func(core.ContextMenuEvent) { hits = append(hits, "outer") },
			Children: []core.Node{
				core.Text{
					TestID: "para",
					Spans: []core.Span{
						{Content: "see "},
						{Content: "docs", OnContextMenu: func(core.ContextMenuEvent) { hits = append(hits, "docs") }},
						{Content: " here"},
					},
				},
			},
		}
	}, Environment(driver.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	app.RightClick("text:docs")
	app.RightClick("text:see ")
	app.RightClickAt("id:para", driver.Point{X: 1, Y: 5})
	if !slices.Equal(hits, []string{"docs", "outer", "outer"}) {
		t.Fatalf("hits = %v, want [docs outer outer]", hits)
	}
}
