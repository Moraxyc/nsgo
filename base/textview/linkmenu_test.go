package textview_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

var desktop = nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop})

// needsMouse skips t on a phone target, which has no right click: a test's environment leaves a target its OS and idiom.
func needsMouse(t *testing.T) {
	t.Helper()
	if target := nsgotest.Target(); target == "android" || strings.HasPrefix(target, "ios") {
		t.Skipf("a mouse's right click: %s has none", target)
	}
}

// needsIOS skips t on any other target: only iOS gives a span and a view the system's menu, where the others hear the click.
func needsIOS(t *testing.T) {
	t.Helper()
	if target := nsgotest.Target(); target != "" && !strings.HasPrefix(target, "ios") {
		t.Skipf("iOS's context menus: %s has none", target)
	}
}

func popupLabels(app *nsgotest.App) []string {
	var out []string
	for _, it := range app.PopupMenu {
		out = append(out, it.Label)
	}
	return out
}

// A secondary click on a link, inside its formatting too, opens its menu:
// Open Link does what a press does, and Copy Link copies its URL.
func TestLinkMenuOpensAndCopiesTheLink(t *testing.T) {
	needsMouse(t)
	var pressed []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{Markdown: "[**Docs**](https://nsgo.dev/guide) and more",
			Styles:      textview.Styles{textview.PartRoot: {FontSize: 10, LineHeight: 20}},
			OnLinkPress: func(e textview.LinkPressEvent) { pressed = append(pressed, e.URL) }}
	}, desktop)
	app.RightClickAt("text:Docs and more", core.Point{X: 3, Y: 10})
	if got := popupLabels(app); !slices.Equal(got, []string{"Open Link", "Copy Link"}) {
		t.Fatalf("menu %q", got)
	}
	app.ChoosePopup("Copy Link")
	if app.Clipboard != "https://nsgo.dev/guide" {
		t.Fatalf("clipboard %q", app.Clipboard)
	}
	app.RightClickAt("text:Docs and more", core.Point{X: 3, Y: 10})
	app.ChoosePopup("Open Link")
	if !slices.Equal(pressed, []string{"https://nsgo.dev/guide"}) {
		t.Fatalf("pressed %q", pressed)
	}
}

// Without a press that does anything, the menu only copies; LinkMenu gets
// the link's URL and the built-in items, and returns the menu.
func TestLinkMenuTakesTheAppsItems(t *testing.T) {
	needsMouse(t)
	var chosen string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{Markdown: "[Docs](https://nsgo.dev/)",
			LinkMenu: func(url string, items []core.MenuItem) []core.MenuItem {
				if got := len(items); got != 1 || items[0].Label != "Copy Link" {
					t.Errorf("built-in items %+v, want Copy Link alone", items)
				}
				return append(items, core.MenuItem{Label: "Share", OnSelect: func() { chosen = url }})
			}}
	}, desktop)
	app.RightClick("text:Docs")
	if got := popupLabels(app); !slices.Equal(got, []string{"Copy Link", "Share"}) {
		t.Fatalf("menu %q", got)
	}
	app.ChoosePopup("Share")
	if chosen != "https://nsgo.dev/" {
		t.Fatalf("chosen %q", chosen)
	}
}

// A link to a blank URL, text outside links, and a link whose LinkMenu
// returns nil leave secondary clicks to the platform.
func TestLinkMenuSkipsBlankLinks(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			textview.TextView{Document: textview.Document{Blocks: []textview.Block{
				textview.Paragraph{Content: []textview.Inline{
					textview.Link{URL: "  ", Content: []textview.Inline{textview.Text{Text: "blank"}}},
					textview.Text{Text: " plain"},
				}},
			}}},
			textview.TextView{Markdown: "[none](https://nsgo.dev/)",
				LinkMenu: func(string, []core.MenuItem) []core.MenuItem { return nil }},
		}}
	}, desktop)
	for _, sel := range []string{"text:blank plain", "text:none"} {
		if v := app.Find(sel); v.Events.Has(driver.EventContextMenu) {
			t.Errorf("%s hears secondary clicks", sel)
		}
	}
}

// An image in a link, alone in its paragraph or in a line of text, has
// the link's menu; one outside links has none.
func TestLinkedImageHasTheLinksMenu(t *testing.T) {
	needsMouse(t)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{Markdown: "[![Logo](logo.png)](https://nsgo.dev/)\n\nSee [![Icon](icon.png)](https://nsgo.dev/icon) and ![Plain](plain.png) here",
			Styles: textview.Styles{textview.PartImage: {Width: core.Pt(40), Height: core.Pt(40)}}}
	}, desktop)
	for label, url := range map[string]string{"Logo": "https://nsgo.dev/", "Icon": "https://nsgo.dev/icon"} {
		app.RightClick("label:" + label)
		app.ChoosePopup("Copy Link")
		if app.Clipboard != url {
			t.Fatalf("%s: clipboard %q, want %q", label, app.Clipboard, url)
		}
	}
	for v := app.Find("label:Plain"); v != nil; v = v.Parent {
		if v.Events.Has(driver.EventContextMenu) {
			t.Fatalf("an image outside links hears secondary clicks")
		}
	}
}

// The web draws the menu, and a web build that runs as another OS does too.
func TestLinkMenuShowsOnTheWeb(t *testing.T) {
	needsMouse(t)
	for _, env := range []core.Environment{
		{OS: core.OSWeb, Idiom: core.IdiomDesktop},
		{OS: core.OSIOS, Idiom: core.IdiomPhone, Simulated: true},
	} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return textview.TextView{Markdown: "[Docs](https://nsgo.dev/)"}
		}, nsgotest.Environment(env))
		app.RightClick("text:Docs")
		app.ChoosePopup("Copy Link")
		if app.Clipboard != "https://nsgo.dev/" {
			t.Fatalf("%+v: clipboard %q", env, app.Clipboard)
		}
	}
}

var iosPhone = nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone})

// On iOS a long press or a pointer's secondary click on a link opens the
// system's menu of its span, which hears no click itself; text around the
// link, blank links and links whose LinkMenu returns nil have none.
func TestLinkMenuIsTheSpansOnIOS(t *testing.T) {
	needsIOS(t)
	var pressed []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			textview.TextView{Markdown: "[**Docs**](https://nsgo.dev/guide) and more",
				Styles:      textview.Styles{textview.PartRoot: {FontSize: 10, LineHeight: 20}},
				OnLinkPress: func(e textview.LinkPressEvent) { pressed = append(pressed, e.URL) }},
			textview.TextView{Markdown: "[none](https://nsgo.dev/)",
				LinkMenu: func(string, []core.MenuItem) []core.MenuItem { return nil }},
		}}
	}, iosPhone)
	text := app.Find("text:Docs and more")
	if text.Events.Has(driver.EventContextMenu) {
		t.Fatal("a link on iOS hears secondary clicks beside its system menu")
	}
	for _, open := range []func(){
		func() { app.LongPressAt("text:Docs and more", core.Point{X: 3, Y: 10}) },
		func() { app.RightClickAt("text:Docs and more", core.Point{X: 3, Y: 10}) },
	} {
		open()
		if got := popupLabels(app); !slices.Equal(got, []string{"Open Link", "Copy Link"}) {
			t.Fatalf("menu %q", got)
		}
		app.ChoosePopup("Copy Link")
		if app.Clipboard != "https://nsgo.dev/guide" {
			t.Fatalf("clipboard %q", app.Clipboard)
		}
	}
	if len(pressed) != 0 {
		t.Fatalf("the long press pressed %q", pressed)
	}
	app.LongPressAt("text:Docs and more", core.Point{X: 3, Y: 10})
	app.ChoosePopup("Open Link")
	if !slices.Equal(pressed, []string{"https://nsgo.dev/guide"}) {
		t.Fatalf("pressed %q", pressed)
	}
	for i := range text.Spans {
		if menu := driver.SpanMenu(&text.Spans[i]); (len(menu) > 0) != (i == 0) {
			t.Errorf("span %d has the menu %+v", i, menu)
		}
	}
	none := app.Find("text:none").Spans
	for i := range none {
		if menu := driver.SpanMenu(&none[i]); len(menu) > 0 {
			t.Errorf("a link whose LinkMenu returns nil has the menu %+v", menu)
		}
	}
}

// A linked image's view has the system's menu on iOS.
func TestLinkedImageHasTheLinksMenuOnIOS(t *testing.T) {
	needsIOS(t)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return textview.TextView{Markdown: "[![Logo](logo.png)](https://nsgo.dev/)\n\nSee [![Icon](icon.png)](https://nsgo.dev/icon) and ![Plain](plain.png) here",
			Styles: textview.Styles{textview.PartImage: {Width: core.Pt(40), Height: core.Pt(40)}}}
	}, iosPhone)
	for label, url := range map[string]string{"Logo": "https://nsgo.dev/", "Icon": "https://nsgo.dev/icon"} {
		app.LongPress("label:" + label)
		app.ChoosePopup("Copy Link")
		if app.Clipboard != url {
			t.Fatalf("%s: clipboard %q, want %q", label, app.Clipboard, url)
		}
	}
	for v := app.Find("label:Plain"); v != nil; v = v.Parent {
		if len(v.ContextMenu) > 0 {
			t.Fatalf("an image outside links has the menu %+v", v.ContextMenu)
		}
	}
}

// An update that leaves the menu
// as it was keeps the one on screen working.
func TestOpenSpanMenuOutlivesAnUpdateOnIOS(t *testing.T) {
	needsIOS(t)
	url := "https://nsgo.dev/1"
	var again *core.Signal[int]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		again = core.NewSignal(cx, 0)
		return core.Text{SpansFunc: func() []core.Span {
			again.Get()
			to := url
			return []core.Span{{Content: "Docs", IOS: core.IOSSpanProps{ContextMenu: func() []core.MenuItem {
				return []core.MenuItem{{Label: "Copy Link", OnSelect: func() { cx.SetClipboard(to) }}}
			}}}}
		}}
	}, iosPhone)
	app.LongPress("text:Docs")
	app.Post(func() {
		url = "https://nsgo.dev/2"
		again.Set(1)
	})
	app.Settle()
	app.ChoosePopup("Copy Link")
	if app.Clipboard != "https://nsgo.dev/2" {
		t.Fatalf("clipboard %q", app.Clipboard)
	}
}
