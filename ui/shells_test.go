package ui

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/mobile"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// windowEnv is a macOS window whose hidden title bar keeps 80 points for
// the traffic lights.
var windowEnv = func() core.Environment {
	e := desktopEnv
	e.TitleBar = core.Edges{Top: 28, Left: 80}
	return e
}()

// shell runs content under ui's theme alone, filling the
// window, as an app's root does, and returns the colors it shows.
func shell(t *testing.T, e core.Environment, content func(cx *core.Scope) core.Node, opts ...nsgotest.Option) (*nsgotest.App, Palette) {
	t.Helper()
	var shown Palette
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		shown = core.Untracked(cx, ColorsOf(cx).Now)
		return core.Func(content)
	}, append([]nsgotest.Option{size(e), nsgotest.Environment(e)}, opts...)...)
	return app, shown
}

// within finds the view under v with testID, seen or not.
func within(v *nsgotest.View, testID string) *nsgotest.View {
	if v.Props.TestID == testID {
		return v
	}
	for _, c := range v.Children {
		if f := within(c, testID); f != nil {
			return f
		}
	}
	return nil
}

// x is v's distance from the start of its ancestor matching selector.
func x(app *nsgotest.App, selector string, v *nsgotest.View) core.Points {
	top := app.Find(selector)
	var out core.Points
	for ; v != nil && v != top; v = v.Parent {
		out += v.Frame.Origin.X
	}
	return out
}

// y is v's distance from the top of its ancestor matching selector.
func y(app *nsgotest.App, selector string, v *nsgotest.View) core.Points {
	top := app.Find(selector)
	var out core.Points
	for ; v != nil && v != top; v = v.Parent {
		out += v.Frame.Origin.Y
	}
	return out
}

// TestSidebarShell keeps the toggle after the window controls, slides
// the content over the sidebar, which keeps its width, and resizes the
// sidebar for the app.
func TestSidebarShell(t *testing.T) {
	open := true
	var width core.Points = 240
	var laid []core.Points
	app, p := shell(t, windowEnv, func(cx *core.Scope) core.Node {
		o, w := core.NewSignal(cx, open), core.NewSignal(cx, width)
		return SidebarShell{TestID: "shell", ToggleLabel: "Toggle sidebar", ResizeLabel: "Resize sidebar",
			Open: o.Get, OnOpenChange: func(v bool) { open = v; o.Set(v) },
			Width: w.Get, OnWidthChange: func(v core.Points) { width = v; w.Set(v) },
			Sidebar:       []core.Node{Sidebar{TestID: "nav", Sections: []SidebarSection{{Items: []SidebarItem{{ID: "a", Text: "Inbox"}}}}}},
			SidebarFooter: []core.Node{Button{Text: "Settings"}},
			Header:        []core.Node{core.Text{Content: "Inbox", TestID: "title"}},
			Actions:       []core.Node{Button{Text: "Compose"}},
			Content: []core.Node{core.View{Style: FillRest, OnLayout: func(b core.Bounds) { laid = append(laid, b.Size.Width) },
				Children: []core.Node{core.Text{Content: "Body"}}}}}
	})
	toggleX := func() core.Points { return x(app, "shell", app.Find("role:button Toggle sidebar")) }
	if got := toggleX(); got != 80 {
		t.Fatalf("toggle at %v, want right after the window controls", got)
	}
	if got := app.Find("sidebar-header").Frame.Size.Height; got != HeaderHeight {
		t.Fatalf("header height = %v, want %v", got, HeaderHeight)
	}
	if got := app.Find("shell").Style.Background; got != p.Inset {
		t.Fatalf("chrome = %x, want the inset color without a material", got)
	}
	app.Find("sidebar-panel >> role:button Settings")
	if got := app.Find("sidebar-panel").Frame.Size.Width; got != 240 {
		t.Fatalf("sidebar width = %v, want 240", got)
	}
	if got := x(app, "shell", app.Find("title")); got != 240+12 {
		t.Fatalf("title at %v, want at the content's start", got)
	}
	app.AccessibilityAction("role:adjustable Resize sidebar", "increment")
	if width != 250 {
		t.Fatalf("width = %v after a step, want 250", width)
	}

	laid = nil
	app.Press("role:button Toggle sidebar")
	if open {
		t.Fatal("the toggle left the sidebar open")
	}
	app.Advance(time.Second)
	// The layout takes the end at once and the platform plays the slide,
	// so the content is laid out once however much it holds.
	if len(laid) != 1 || laid[0] != 1000 {
		t.Fatalf("content laid out at widths %v while hiding, want once at 1000", laid)
	}
	if got := within(app.Find("shell"), "sidebar-slot").Frame.Size.Width; got != 0 {
		t.Fatalf("slot = %v, want closed", got)
	}
	if got := within(app.Find("shell"), "sidebar-panel").Frame.Size.Width; got != 250 {
		t.Fatalf("hiding sidebar = %v wide, want its width kept", got)
	}
	if got := toggleX(); got != 80 {
		t.Fatalf("toggle moved to %v", got)
	}
	if want := core.Points(80 + 32 + 8); x(app, "shell", app.Find("title")) != want {
		t.Fatalf("title at %v, want %v, after the toggle", x(app, "shell", app.Find("title")), want)
	}
	if app.Exists("sidebar-header") || app.Exists("role:adjustable Resize sidebar") {
		t.Fatal("the hidden sidebar is still seen")
	}
	app.Press("role:button Toggle sidebar")
	app.Advance(time.Second)
	if !open || within(app.Find("shell"), "sidebar-slot").Frame.Size.Width != 250 {
		t.Fatal("the sidebar came back without its width")
	}
}

// TestSidebarShellSafeArea keeps the shell's sidebar, footer, headers and content clear of the window's side safe area, open and closed, on both sides or one, while the panes run to the window's edges, and leaves none of it to their content: a NavHeader in the content pads by its own 12 points alone, and content padded by EnvSafeArea is not padded twice.
func TestSidebarShellSafeArea(t *testing.T) {
	for _, safe := range []core.Edges{{Left: 62, Right: 62}, {Right: 84}, {Left: 84}} {
		t.Run(fmt.Sprintf("left %v right %v", safe.Left, safe.Right), func(t *testing.T) {
			e := desktopEnv
			e.SafeArea = safe
			l, r := safe.Left, safe.Right
			var setOpen func(bool)
			app, _ := shell(t, e, func(cx *core.Scope) core.Node {
				o := core.NewSignal(cx, true)
				setOpen = o.Set
				return SidebarShell{TestID: "shell", ToggleLabel: "Toggle sidebar", Open: o.Get, OnOpenChange: o.Set, DefaultWidth: 240,
					Sidebar:       []core.Node{core.View{Style: core.Style{PaddingEnv: core.EnvAll(core.EnvSafeArea)}, Children: []core.Node{core.Text{Content: "Mail", TestID: "mail"}}}},
					SidebarFooter: []core.Node{Button{Text: "Settings"}},
					Header:        []core.Node{core.Text{Content: "Inbox", TestID: "title"}},
					Actions:       []core.Node{Button{Text: "Compose"}},
					Content: []core.Node{NavHeader{Title: "Page", OnBack: func() {}, BackLabel: "Back"},
						core.View{Style: core.Style{PaddingEnv: core.EnvAll(core.EnvSafeArea)}, Children: []core.Node{core.Text{Content: "Body", TestID: "body"}}}}}
			})
			at := func(name, what string, got, want core.Points) {
				t.Helper()
				if got != want {
					t.Errorf("%s: %s at %v, want %v", name, what, got, want)
				}
			}
			end := func(v *nsgotest.View) core.Points { return x(app, "shell", v) + v.Frame.Size.Width }
			check := func(name string, open bool) {
				t.Helper()
				at(name, "toggle", x(app, "shell", app.Find("role:button Toggle sidebar")), l+12)
				at(name, "content end", end(app.Find("content")), 1000)
				at(name, "trailing action end", end(app.Find("role:button Compose")), 1000-r-12)
				at(name, "content padded by EnvSafeArea, end", end(app.Find("body")), 1000-r)
				if open {
					at(name, "sidebar", x(app, "shell", app.Find("sidebar-panel")), 0)
					at(name, "sidebar content padded by EnvSafeArea", x(app, "shell", app.Find("mail")), l)
					at(name, "footer", x(app, "shell", app.Find("sidebar-footer")), l)
					at(name, "content", x(app, "shell", app.Find("content")), 240)
					at(name, "title", x(app, "shell", app.Find("title")), 240+12)
					at(name, "page back button", x(app, "shell", app.Find("role:button Back")), 240+12)
					at(name, "content padded by EnvSafeArea", x(app, "shell", app.Find("body")), 240)
					at(name, "resize handle", x(app, "shell", app.Find("sidebar-resize")), 240-2)
				} else {
					at(name, "content", x(app, "shell", app.Find("content")), 0)
					at(name, "title", x(app, "shell", app.Find("title")), l+12+32+8)
					at(name, "page back button", x(app, "shell", app.Find("role:button Back")), l+12)
					at(name, "content padded by EnvSafeArea", x(app, "shell", app.Find("body")), l)
				}
			}
			check("open", true)
			app.Post(func() { setOpen(false) })
			app.Advance(time.Second)
			check("closed", false)
		})
	}
}

// TestNavHeaderSafeArea adds the horizontal safe area to its usual padding.
func TestNavHeaderSafeArea(t *testing.T) {
	e := desktopEnv
	e.SafeArea = core.Edges{Left: 62, Right: 62}
	app, _ := shell(t, e, func(cx *core.Scope) core.Node {
		return NavHeader{TestID: "header", Title: "Inbox", OnBack: func() {}, BackLabel: "Back",
			Trailing: []core.Node{Button{Text: "More"}}}
	})
	header := app.Find("header")
	back := app.Find("role:button Back")
	more := app.Find("role:button More")
	if got := x(app, "header", back); got < 62+12 {
		t.Fatalf("back starts at %v, want at least %v", got, 62+12)
	}
	if got := x(app, "header", more) + more.Frame.Size.Width; got > header.Frame.Size.Width-62-12 {
		t.Fatalf("trailing button ends at %v, want at most %v", got, header.Frame.Size.Width-62-12)
	}
}

// TestSidebarShellFixed keeps a fixed sidebar at its width, its edge a
// line with no handle.
func TestSidebarShellFixed(t *testing.T) {
	app, p := shell(t, windowEnv, func(cx *core.Scope) core.Node {
		return SidebarShell{TestID: "shell", ResizeLabel: "Resize sidebar", DefaultWidth: 280, Fixed: true,
			Sidebar: []core.Node{core.Text{Content: "Inbox"}}, Content: []core.Node{core.Text{Content: "Body"}}}
	})
	if got := app.Find("sidebar-panel").Frame.Size.Width; got != 280 {
		t.Fatalf("sidebar width = %v, want 280", got)
	}
	if app.Exists("role:adjustable Resize sidebar") {
		t.Fatal("a fixed sidebar offers a handle")
	}
	if got := within(app.Find("shell"), "sidebar-resize").Children[0].Style.Background; got != p.Border {
		t.Fatalf("edge = %x, want the line", got)
	}
}

// TestSidebarShellInset floats the content as a card with a margin that
// goes as the sidebar hides and an edge that fades as the last of it
// does, the window controls following it a frame at a time.
func TestSidebarShellInset(t *testing.T) {
	var o *core.Signal[bool]
	app, p := shell(t, windowEnv, func(cx *core.Scope) core.Node {
		o = core.NewSignal(cx, true)
		return SidebarShell{TestID: "shell", Variant: SidebarShellInset, ToggleLabel: "Toggle sidebar", ResizeLabel: "Resize sidebar",
			Open: o.Get, OnOpenChange: o.Set, Width: func() core.Points { return 240 },
			Header:  []core.Node{core.Text{Content: "Inbox", TestID: "title"}},
			Content: []core.Node{core.Text{Content: "Body"}}}
	})
	offset := func() core.Point {
		for _, v := range slices.Backward(app.Window) {
			if v.Action == nsgotest.WindowSetControls {
				return v.Controls.Offset
			}
		}
		return core.Point{}
	}
	card := app.Find("content")
	if card.Style.Background != Alpha(p.Background, 0.9) || card.Style.CornerRadius != shellInsetRadius {
		t.Fatalf("content = %x with corners %v, want a card at 90%%", card.Style.Background, card.Style.CornerRadius)
	}
	if got := x(app, "shell", card); got != 5+240+5 {
		t.Fatalf("card at %v, want after the margin, the sidebar and a gap", got)
	}
	if got := y(app, "shell", card); got != 5 {
		t.Fatalf("card top = %v, want the margin", got)
	}
	if got := offset(); got != (core.Point{X: 5, Y: 5}) {
		t.Fatalf("window controls moved by %v, want the margin", got)
	}
	if got := app.Find("content-header").Style.Background; got != 0 {
		t.Fatalf("content header = %x, want the card's", got)
	}
	if card.Style.BorderWidth != 0 || card.Style.Outline.Width != 1 || card.Style.Outline.Color != p.Line || card.Style.Effects == nil || len(card.Style.Effects.Shadows) == 0 {
		t.Fatalf("card edge = %v in %x (border %v), want an edge outside it and a shadow", card.Style.Outline.Width, card.Style.Outline.Color, card.Style.BorderWidth)
	}
	if inner := card.Children[0]; inner.Frame.Size != card.Frame.Size {
		t.Fatalf("content = %v in a card of %v, want the card's whole frame", inner.Frame.Size, card.Frame.Size)
	}
	handle := within(app.Find("shell"), "sidebar-resize")
	if got := handle.Children[0].Style.Background; got != 0 {
		t.Fatalf("handle line = %x, want the card's edge alone", got)
	}
	if band := app.Find("role:adjustable Resize sidebar"); x(app, "shell", band) != 5+240 || band.Frame.Size.Width != 5 {
		t.Fatalf("handle at %v, %v across, want filling the gap", x(app, "shell", band), band.Frame.Size.Width)
	}

	app.Press("role:button Toggle sidebar")
	app.Advance(sidebarSlide / 2)
	if got := x(app, "shell", app.Find("content")); got <= 0 || got >= 250 {
		t.Fatalf("card at %v halfway, want it on its way", got)
	}
	if got := offset(); got.X <= 0 || got.X >= 5 {
		t.Fatalf("window controls jumped to %v, want them on their way", got)
	}
	if card := app.Find("content"); card.Style.Outline.Width != 1 || card.Style.Outline.Color != p.Line {
		t.Fatalf("card edge = %v in %x halfway, want it whole until the sidebar is nearly hidden", card.Style.Outline.Width, card.Style.Outline.Color)
	}
	app.Advance(sidebarSlide * 3 / 10)
	_, _, _, full := p.Line.Components()
	if card := app.Find("content"); card.Style.Outline.Width != 1 {
		t.Fatalf("card edge = %v nearly hidden, want it fading", card.Style.Outline.Width)
	} else if _, _, _, a := card.Style.Outline.Color.Components(); a <= 0 || a >= full {
		t.Fatalf("card edge alpha = %v nearly hidden, want it between 0 and %v", a, full)
	}
	app.Advance(time.Second)
	if got := x(app, "shell", app.Find("content")); got != 0 {
		t.Fatalf("card at %v once hidden, want the window's edge", got)
	}
	if got := offset(); got != (core.Point{}) {
		t.Fatalf("window controls moved by %v once hidden, want none", got)
	}
	if card := app.Find("content"); card.Style.Outline.Width != 0 || card.Style.Effects != nil && len(card.Style.Effects.Shadows) > 0 {
		t.Fatalf("card edge = %v once hidden, want no edge or shadow", card.Style.Outline.Width)
	}
}

// TestSidebarShellContentBackdrop draws ContentBackdrop behind the whole
// content, whose header has no fill of its own over it.
func TestSidebarShellContentBackdrop(t *testing.T) {
	for _, v := range []SidebarShellVariant{SidebarShellPlain, SidebarShellInset} {
		app, _ := shell(t, windowEnv, func(cx *core.Scope) core.Node {
			return SidebarShell{TestID: "shell", Variant: v, Header: []core.Node{core.Text{Content: "Inbox"}},
				Content: []core.Node{core.Text{Content: "Body"}}, ContentBackdrop: []core.Node{core.View{TestID: "art", Style: FillRest}}}
		})
		art, content := app.Find("art").Frame.Size, app.Find("content").Frame.Size
		if art != content || art.Height <= HeaderHeight {
			t.Errorf("variant %d: the backdrop is %v, want the content's %v", v, art, content)
		}
		if got := app.Find("content-header").Style.Background; got != 0 {
			t.Errorf("variant %d: the header hides the backdrop under %x", v, got)
		}
	}
}

// TestSidebarShellTitleSlides slides the inset variant's title with the
// content, as the card's window controls and title bar follow it a frame
// at a time, until it meets the toggle, where it stays, both ways: the
// slide is laid out each frame, as the platform's layout animation would
// cut short, the title jumping to its place.
func TestSidebarShellTitleSlides(t *testing.T) {
	for _, c := range []struct {
		e core.Environment
		v SidebarShellVariant
	}{{windowEnv, SidebarShellInset}, {desktopEnv, SidebarShellInset}} {
		e := c.e
		app, _ := shell(t, e, func(cx *core.Scope) core.Node {
			o := core.NewSignal(cx, true)
			return SidebarShell{TestID: "shell", Variant: c.v, ToggleLabel: "Toggle sidebar",
				Open: o.Get, OnOpenChange: o.Set, Width: func() core.Points { return 240 },
				Header:  []core.Node{core.Text{Content: "Inbox", TestID: "title"}},
				Content: []core.Node{core.Text{Content: "Body"}}}
		})
		offset := func() core.Point {
			for _, v := range slices.Backward(app.Window) {
				if v.Action == nsgotest.WindowSetControls {
					return v.Controls.Offset
				}
			}
			return core.Point{}
		}
		// follow reports the title bar where the controls are, as macOS does.
		follow := func() {
			if e.TitleBar.Left > 0 {
				moved := e
				moved.TitleBar.Left += offset().X
				app.SetEnvironment(moved)
			}
		}
		title := func() core.Points { return x(app, "shell", app.Find("title")) }
		card := func() core.Points { return x(app, "shell", app.Find("content")) }
		follow()
		inCard := title() - card()
		app.Press("role:button Toggle sidebar")
		for range 20 {
			follow()
			app.Advance(sidebarSlide / 13)
		}
		follow()
		stop := title()
		if stop <= inCard {
			t.Fatalf("variant %d, title bar %v: title at %v once hidden, want it clear of the toggle", c.v, e.TitleBar, stop)
		}
		for _, open := range []bool{true, false} {
			app.Press("role:button Toggle sidebar")
			for i := range 20 {
				follow()
				// The toggle stopping it moves with the controls.
				want := max(card()+inCard, stop+offset().X)
				if got := title(); math.Abs(float64(got-want)) > 0.5 {
					t.Fatalf("variant %d, title bar %v, opening %v, frame %d: title at %v, want %v", c.v, e.TitleBar, open, i, got, want)
				}
				app.Advance(sidebarSlide / 13)
			}
		}
		if got := title(); got != stop {
			t.Fatalf("variant %d, title bar %v: title at %v once hidden again, want %v", c.v, e.TitleBar, got, stop)
		}
	}
}

// TestSidebarShellTitleGlides lets the platform glide the plain
// variant's title between the content's start and its place after the
// toggle, both ways: where it shows moves on every frame, and never over
// the toggle.
func TestSidebarShellTitleGlides(t *testing.T) {
	for _, e := range []core.Environment{windowEnv, desktopEnv} {
		var o *core.Signal[bool]
		app, _ := shell(t, e, func(cx *core.Scope) core.Node {
			o = core.NewSignal(cx, true)
			return SidebarShell{TestID: "shell", ToggleLabel: "Toggle sidebar",
				Open: o.Get, OnOpenChange: o.Set, Width: func() core.Points { return 240 },
				Header:  []core.Node{core.Text{Content: "Inbox", TestID: "title"}},
				Content: []core.Node{core.Text{Content: "Body"}}}
		})
		shown := func(selector string) core.Points {
			top := app.Find("shell")
			var out core.Points
			for v := app.Find(selector); v != nil && v != top; v = v.Parent {
				out += v.ShownFrame.Origin.X
			}
			return out
		}
		toggle := app.Find("role:button Toggle sidebar")
		clear := shown("role:button Toggle sidebar") + toggle.Frame.Size.Width
		open := shown("title")
		for _, opening := range []bool{false, true} {
			// Pressing would wait for the slide to rest.
			app.Post(func() { o.Set(opening) })
			from := shown("title")
			for i := range 13 {
				app.Advance(sidebarSlide / 13)
				got := shown("title")
				if got < clear {
					t.Fatalf("title bar %v, opening %v, frame %d: title at %v, over the toggle ending at %v", e.TitleBar, opening, i, got, clear)
				}
				if i < 12 && got == from {
					t.Fatalf("title bar %v, opening %v, frame %d: title stayed at %v", e.TitleBar, opening, i, got)
				}
				from = got
			}
			app.Advance(time.Second)
		}
		if got := shown("title"); got != open {
			t.Fatalf("title bar %v: title at %v once shown again, want %v", e.TitleBar, got, open)
		}
	}
}

// TestSidebarShellScrolls keeps a sidebar taller than the window within
// it, its items scrolling under the sidebar's header.
func TestSidebarShellScrolls(t *testing.T) {
	var items []SidebarItem
	for i := range 40 {
		items = append(items, SidebarItem{ID: fmt.Sprint(i), Text: fmt.Sprint("Item ", i), TestID: fmt.Sprint("item-", i)})
	}
	app, _ := shell(t, windowEnv, func(cx *core.Scope) core.Node {
		return SidebarShell{TestID: "shell", Sidebar: []core.Node{Sidebar{TestID: "nav", Sections: []SidebarSection{{Items: items}}}}}
	})
	if got := app.Find("nav").Frame.Size.Height; got != 760-HeaderHeight {
		t.Fatalf("sidebar = %v tall, want the window's height under its header", got)
	}
	if got := y(app, "shell", app.Find("item-39")); got < 760 {
		t.Fatalf("the last item at %v without scrolling, want below the window", got)
	}
	app.Scroll("nav", 10000)
	scroll := app.Find("nav")
	if got, want := scroll.Offset.Y, scroll.Content.Height-scroll.Frame.Size.Height; got != want {
		t.Fatalf("scrolled to %v, want its end at %v", got, want)
	}
}

// TestShellMaterial leaves the chrome to a window material and keeps
// the content opaque.
func TestShellMaterial(t *testing.T) {
	e := windowEnv
	e.WindowMaterial = core.WindowMaterialSidebar
	app, p := shell(t, e, func(cx *core.Scope) core.Node {
		return SidebarShell{TestID: "shell", Content: []core.Node{core.Text{Content: "Body"}}}
	})
	if got := app.Find("shell").Style.Background; got != 0 {
		t.Fatalf("chrome = %x, want the material", got)
	}
	if got := app.Find("content-header").Style.Background; got != p.Background {
		t.Fatalf("content header = %x, want the background", got)
	}
}

// TestShellChromeStyle paints the chrome as the app asks.
func TestShellChromeStyle(t *testing.T) {
	paint := core.Style{Background: core.RGB(0x112233)}
	app, _ := shell(t, windowEnv, func(cx *core.Scope) core.Node {
		return SidebarShell{TestID: "shell", ChromeStyle: func() core.Style { return paint }}
	})
	if got := app.Find("shell").Style.Background; got != paint.Background {
		t.Fatalf("chrome = %x, want the app's", got)
	}
}

// TestShellBackdrop fills the window behind the sidebar and the content.
func TestShellBackdrop(t *testing.T) {
	app, _ := shell(t, windowEnv, func(cx *core.Scope) core.Node {
		return SidebarShell{TestID: "shell", Backdrop: []core.Node{core.View{TestID: "grain", Style: FillRest}},
			Content: []core.Node{core.Text{Content: "Body"}}}
	})
	backdrop := app.Find("backdrop")
	if backdrop.Parent != app.Find("shell") || backdrop.Parent.Children[0] != backdrop || backdrop.Frame.Size != app.Find("shell").Frame.Size {
		t.Fatal("the backdrop is not behind everything, filling the window")
	}
	app.Find("backdrop >> grain")
}

// TestPlainShell shows the title in the header, clear of the window
// controls at both ends, and the content below it or under it.
func TestPlainShell(t *testing.T) {
	for _, behind := range []bool{false, true} {
		e := windowEnv
		e.TitleBar.Right = 40
		app, _ := shell(t, e, func(cx *core.Scope) core.Node {
			return PlainShell{TestID: "shell", Title: "Notes", BehindHeader: behind,
				Actions: []core.Node{Button{Text: "Share"}},
				Content: []core.Node{core.View{TestID: "body", Style: core.Style{FlexGrow: 1}}}}
		})
		lead, share := app.Find("shell-header >> role:header Notes").Parent.Frame, app.Find("shell-header >> role:button Share").Frame
		if end := 1000 - share.Origin.X - share.Size.Width; lead.Origin.X != 80+12 || end != 40+12 {
			t.Fatalf("header starts at %v and ends %v before the edge, want clear of the window controls", lead.Origin.X, end)
		}
		top := app.Find("body").Parent.Frame.Origin.Y
		if !behind && top != HeaderHeight || behind && top != 0 {
			t.Fatalf("content top = %v with BehindHeader %v", top, behind)
		}
	}
}

// TestShellTitleBar hides the title bar for the header on its own, in
// every shell.
func TestShellTitleBar(t *testing.T) {
	for name, content := range map[string]core.Node{"sidebar": SidebarShell{}, "plain": PlainShell{}} {
		app, _ := shell(t, windowEnv, func(cx *core.Scope) core.Node { return content })
		var bar *nsgotest.WindowRequest
		for i := range app.Window {
			if app.Window[i].Action == nsgotest.WindowSetTitleBar {
				bar = &app.Window[i]
			}
		}
		if bar == nil || bar.TitleBar != core.TitleBarHidden || bar.Height != HeaderHeight {
			t.Fatalf("%s shell's title bar command = %+v, want hidden for %v", name, bar, HeaderHeight)
		}
	}
}

// TestShellPhone keeps the header clear of the status bar and leaves the
// window alone.
func TestShellPhone(t *testing.T) {
	e := phoneEnv
	e.SafeArea = core.Edges{Top: 47, Bottom: 34}
	app, _ := shell(t, e, func(cx *core.Scope) core.Node { return PlainShell{Title: "Notes"} })
	if len(app.Window) != 0 {
		t.Fatalf("window commands on a phone: %+v", app.Window)
	}
	if got := app.Find("shell-header >> role:header Notes").Parent.Frame.Origin.Y; got != 47 {
		t.Fatalf("header top = %v, want the safe area", got)
	}
}

// TestTabShellSystemBar takes the system's bar on a phone where every tab names its icon, and the drawn bar elsewhere, a web build that runs as iOS included.
func TestTabShellSystemBar(t *testing.T) {
	selected := 0
	tabs := func(cx *core.Scope) core.Node {
		sel := core.NewSignal(cx, 0)
		return TabShell{Label: "Sections", Selected: sel.Get, OnChange: func(i int) { selected = i; sel.Set(i) }, Tabs: []ShellTab{
			{Text: "Home", SystemIcon: "house", Content: func(cx *core.Scope) core.Node { return core.Text{Content: "Home page"} }},
			{Text: "Search", SystemIcon: "magnifyingglass", Content: func(cx *core.Scope) core.Node { return core.Text{Content: "Search page"} }},
		}}
	}
	phone := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, Locale: "en-US"}
	app, _ := shell(t, phone, tabs)
	if app.Exists("role:tablist Sections") {
		t.Fatal("a phone draws the bar")
	}
	app.Emit("id:tab-bar", "change", float64(1))
	if selected != 1 || !app.Exists("Search page") {
		t.Fatal("the system's bar did not switch sections")
	}
	wide, _ := shell(t, desktopEnv, tabs)
	wide.Find("role:tablist Sections")
	phone.Simulated = true
	simulated, _ := shell(t, phone, tabs)
	simulated.Find("role:tablist Sections")
	if v := simulated.FindMounted("id:tab-bar"); v.Component != "" {
		t.Fatalf("simulated iOS mounted the component %q", v.Component)
	}
	selected = 0
	simulated.Press("role:tab Search")
	if selected != 1 || !simulated.Exists("Search page") {
		t.Fatal("the drawn bar did not switch sections")
	}
}

// TestTabShellSafeArea leaves no bottom safe area to the sections above a drawn bar, a nav page's included, following the safe area and giving it back while the keyboard hides the bar; under iOS's floating bar the sections keep it.
func TestTabShellRetitlesTheSelectedTabInPlace(t *testing.T) {
	headless(t)
	for _, tc := range []struct {
		name   string
		env    core.Environment
		native bool
	}{
		{"drawn", desktopEnv, false},
		{"iOS", core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}, true},
		{"Android", core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var scope *core.Scope
			builds := 0
			app, _ := shell(t, tc.env, func(cx *core.Scope) core.Node {
				scope = cx
				translated := func(english, french string) func() string {
					return func() string {
						if cx.Env().Locale() == "fr" {
							return french
						}
						return english
					}
				}
				return TabShell{LabelFunc: translated("Sections", "Rubriques"), Selected: func() int { return 1 }, Tabs: []ShellTab{
					{Text: "Home", SystemIcon: "house"},
					{TextFunc: translated("Search", "Rechercher"), SystemIcon: "magnifyingglass",
						Content: func(*core.Scope) core.Node {
							builds++
							return core.Text{TestID: "search-page", Content: "Search page"}
						}},
				}}
			})
			bar, page := app.FindMounted("id:tab-bar").ID, app.Find("id:search-page").ID
			if !tc.native {
				app.Focus("role:tab Search")
			}
			app.Post(func() { scope.SetLocale("fr") })
			app.Settle()
			updated := app.FindMounted("id:tab-bar")
			if updated.ID != bar || app.Find("id:search-page").ID != page || builds != 1 {
				t.Fatal("switching the locale replaced the bar or its selected page")
			}
			if tc.native {
				items := updated.NativeProps["items"].([]any)
				if updated.NativeProps["label"] != "Rubriques" || items[1].(map[string]any)["title"] != "Rechercher" || updated.NativeProps["selectedIndex"] != float64(1) {
					t.Fatalf("updated native bar = %+v", updated.NativeProps)
				}
			} else if tab := app.Find("role:tab Rechercher"); updated.Props.Label != "Rubriques" || !tab.Focused || !tab.Props.Selected || tab.Children[0].Text != "Rechercher" {
				t.Fatalf("updated drawn bar label = %q, tab = %+v (focused %t)", updated.Props.Label, tab.Props, tab.Focused)
			}
		})
	}
}

func TestTabShellSafeArea(t *testing.T) {
	var in core.Edges
	run := func(e core.Environment, icon string, svg func() *core.SVG) *nsgotest.App {
		app, _ := shell(t, e, func(cx *core.Scope) core.Node {
			return TabShell{Label: "Sections", TestID: "shell", Tabs: []ShellTab{{Text: "Home", SystemIcon: icon, Icon: svg, Content: func(cx *core.Scope) core.Node {
				nav := base.NewNav(cx, "home")
				return nav.Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, _ string, _ func() int) base.NavPage {
					return base.NavPage{Title: "Home", Children: []core.Node{core.Func(func(cx *core.Scope) core.Node {
						return core.View{TestID: "actions", Style: core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}},
							StyleFunc: func() core.Style { in = core.Insets(cx); return core.Style{} }}
					})}}
				})
			}}}}
		})
		return app
	}
	check := func(app *nsgotest.App, name string, bottom core.Points) {
		t.Helper()
		if in.Bottom != bottom {
			t.Fatalf("%s: a page's bottom inset = %v, want %v", name, in.Bottom, bottom)
		}
		if got := within(app.Find("shell"), "actions").Frame.Size.Height; got != bottom {
			t.Fatalf("%s: a bottom padding of the safe area = %v, want %v", name, got, bottom)
		}
	}
	e := desktopEnv
	e.SafeArea = core.Edges{Bottom: 34}
	app := run(e, "", nil)
	check(app, "drawn bar", 0)
	if bar := app.Find("role:tablist Sections").Parent; bar.Frame.Size.Height <= 34 {
		t.Fatalf("drawn bar height = %v, want it to keep clear of the safe area", bar.Frame.Size.Height)
	}
	e.SafeArea.Left = 20
	app.SetEnvironment(e)
	if in.Left != 20 {
		t.Fatalf("a page's left inset = %v after the safe area changed, want 20", in.Left)
	}
	check(app, "drawn bar, safe area changed", 0)
	e.KeyboardHeight = 20
	app.SetEnvironment(e)
	check(app, "partial keyboard over the bar", 14)
	e.KeyboardHeight = 300
	app.SetEnvironment(e)
	check(app, "keyboard over the bar", 0)

	android := e
	android.OS, android.Idiom, android.KeyboardHeight, android.SafeArea = core.OSAndroid, core.IdiomPhone, 0, core.Edges{Top: 47, Bottom: 34}
	androidApp := run(android, "", nil)
	check(androidApp, "Android", 0)
	android.KeyboardHeight = 300
	androidApp.SetEnvironment(android)
	check(androidApp, "Android keyboard over the bar", 0)
	android.KeyboardHeight = 0
	ios := android
	ios.OS = core.OSIOS
	check(run(ios, "", nil), "iOS drawn bar", 0)
	check(run(ios, "house", nil), "iOS system bar", 34)
	check(run(ios, "", lucide.House), "iOS SVG system bar", 34)
}

// TestTabShellBarHidden restores the section's safe area and removes the drawn bar while a pushed page asks the shell to hide it.
func TestTabShellBarHidden(t *testing.T) {
	var hide func(bool)
	e := desktopEnv
	e.SafeArea = core.Edges{Bottom: 34}
	app, _ := shell(t, e, func(cx *core.Scope) core.Node {
		hidden := core.NewSignal(cx, false)
		hide = hidden.Set
		return TabShell{TestID: "shell", BarHidden: hidden.Get, Tabs: []ShellTab{{Text: "Home", Content: func(cx *core.Scope) core.Node {
			return core.View{TestID: "page", Style: FillRest, Children: []core.Node{
				core.View{TestID: "actions", Style: core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}},
			}}
		}}}}
	})
	check := func(name string, bar bool, bottom core.Points) {
		t.Helper()
		if app.Exists("role:tablist") != bar {
			t.Fatalf("%s: drawn bar shows = %v, want %v", name, !bar, bar)
		}
		if got := within(app.Find("shell"), "actions").Frame.Size.Height; got != bottom {
			t.Fatalf("%s: a bottom padding of the safe area = %v, want %v", name, got, bottom)
		}
	}
	check("shown", true, 0)
	app.Post(func() { hide(true) })
	app.Settle()
	check("hidden", false, 34)
	if got, want := app.Find("id:page").Frame.Size.Height, app.Find("id:shell").Frame.Size.Height; got != want {
		t.Fatalf("hidden bar left page height %v below shell %v", got, want)
	}
	app.Post(func() { hide(false) })
	app.Settle()
	check("shown again", true, 0)
}

// TestTabShellMobileSVGBar puts SVG icons in iOS's and Android's system bars, reactively and beside a SystemIcon, while desktops, simulated mobile builds and shells with an iconless tab draw the bar.
func TestTabShellMobileSVGBar(t *testing.T) {
	makeTabs := func(built *int, set *func(*core.SVG)) func(cx *core.Scope) core.Node {
		return func(cx *core.Scope) core.Node {
			selected, icon := core.NewSignal(cx, 0), core.NewSignal(cx, lucide.House())
			*set = icon.Set
			return TabShell{Label: "Sections", Selected: selected.Get, OnChange: selected.Set, Tabs: []ShellTab{
				{Text: "Home", Icon: icon.Get, Content: func(*core.Scope) core.Node {
					*built++
					return core.Text{Content: "Home page"}
				}},
				{Text: "Search", SystemIcon: "magnifyingglass", Icon: lucide.Search,
					Content: func(*core.Scope) core.Node { return core.Text{Content: "Search page"} }},
			}}
		}
	}
	for _, env := range []core.Environment{
		{OS: core.OSAndroid, Idiom: core.IdiomPhone},
		phoneEnv,
	} {
		t.Run(string(env.OS), func(t *testing.T) {
			var set func(*core.SVG)
			built := 0
			app, _ := shell(t, env, makeTabs(&built, &set))
			items := func() []any { return app.FindMounted("id:tab-bar").NativeProps["items"].([]any) }
			first := items()[0].(map[string]any)["drawing"].(*driver.Drawing)
			// A tab with both SystemIcon and Icon carries both so the native bar prefers an SF Symbol or drawable when present and falls back to the SVG otherwise.
			if shared := items()[1].(map[string]any); shared["icon"] != "magnifyingglass" || shared["drawing"] == nil {
				t.Fatalf("a SystemIcon tab lost its name or its SVG: %+v", shared)
			}
			if app.Exists("role:tablist Sections") || len(first.Ops) == 0 {
				t.Fatalf("%s did not use native SVG icons", env.OS)
			}
			app.Post(func() { set(lucide.Settings()) })
			app.Settle()
			if items()[0].(map[string]any)["drawing"] == first {
				t.Fatal("a reactive SVG did not update the native bar")
			}
			app.Emit("id:tab-bar", "change", float64(1))
			app.Find("Search page")
			app.Emit("id:tab-bar", "change", float64(0))
			app.Find("Home page")
			if built != 1 {
				t.Fatalf("Home built %d times", built)
			}
		})
	}
	// Desktops and simulated mobile builds keep the drawn SVG bar.
	simIOS := phoneEnv
	simIOS.Simulated = true
	for _, env := range []core.Environment{desktopEnv, simIOS} {
		var set func(*core.SVG)
		built := 0
		other, _ := shell(t, env, makeTabs(&built, &set))
		other.Find("role:tablist Sections")
	}
	// If any tab lacks both SystemIcon and Icon, iOS and Android fall back to the drawn bar.
	for _, env := range []core.Environment{phoneEnv, {OS: core.OSAndroid, Idiom: core.IdiomPhone}} {
		other, _ := shell(t, env, func(cx *core.Scope) core.Node {
			return TabShell{Label: "Sections", Tabs: []ShellTab{
				{Text: "Home", Icon: lucide.House},
				{Text: "Plain"},
			}}
		})
		other.Find("role:tablist Sections")
	}
}

// TestTabShell switches sections, keeping the first built while hidden,
// and hides the bar under the keyboard.
func TestTabShell(t *testing.T) {
	built, selected := 0, 0
	tabs := func(cx *core.Scope) core.Node {
		sel := core.NewSignal(cx, 0)
		return TabShell{Label: "Sections", Selected: sel.Get, OnChange: func(i int) { selected = i; sel.Set(i) }, Tabs: []ShellTab{
			{Text: "Home", Content: func(cx *core.Scope) core.Node {
				built++
				return core.Text{Content: "Home page"}
			}},
			{Text: "Search", Content: func(cx *core.Scope) core.Node { return core.Text{Content: "Search page"} }},
		}}
	}
	app, p := shell(t, desktopEnv, tabs)
	app.Find("Home page")
	if app.Exists("Search page") {
		t.Fatal("a section shows before it is selected")
	}
	app.Press("role:tablist Sections >> role:tab Search")
	if got := app.Find("role:tab Search >> Search").TextStyle.Color; got != p.Accent {
		t.Fatalf("selected tab = %x, want the accent", got)
	}
	if selected != 1 || !app.Exists("Search page") || app.Exists("Home page") {
		t.Fatal("the tab did not switch sections")
	}
	app.Press("role:tab Home")
	if app.Find("Home page"); built != 1 {
		t.Fatalf("the first section was built %d times, want once", built)
	}
	e := desktopEnv
	e.KeyboardHeight = 300
	app.SetEnvironment(e)
	if app.Exists("role:tablist Sections") {
		t.Fatal("the bar shows under the keyboard")
	}

	// A phone shows the drawn bar too, not the system's.
	selected = 0
	app, _ = shell(t, phoneEnv, tabs)
	app.Press("role:tablist Sections >> role:tab Search")
	if selected != 1 || !app.Exists("Search page") {
		t.Fatal("the phone's tab did not switch sections")
	}
}

// The content slides over the right panel, which stays against the window's
// edge, and draws the panel's handle on its own edge.
func TestSidebarShellRightPanel(t *testing.T) {
	var set func(bool)
	app, _ := shell(t, windowEnv, func(cx *core.Scope) core.Node {
		o := core.NewSignal(cx, true)
		set = o.Set
		return SidebarShell{Content: []core.Node{core.View{Style: FillRest}}, Right: []core.Node{core.View{Style: FillRest}},
			RightOpen: o.Get, OnRightOpenChange: o.Set, RightResizeLabel: "Resize",
			RightWidth: func() core.Points { return 300 }, TestID: "shell"}
	})
	app.Settle()
	if got := x(app, "shell", app.Find("id:right-resize")) + 3; got != x(app, "shell", app.Find("id:right-slot")) {
		t.Fatalf("the handle ends at %v, not at the panel", got)
	}
	app.Post(func() { set(false) })
	app.Advance(sidebarSlide / 2)
	if got := within(app.Find("shell"), "right-slot").Frame.Size.Width; got != 0 {
		t.Fatalf("slot %v wide", got)
	}
	if got := within(app.Find("shell"), "right-panel").Frame.Size.Width; got != 300 {
		t.Fatalf("the panel narrowed to %v as the content slid over it", got)
	}
	app.Advance(sidebarSlide)
	if within(app.Find("shell"), "right-panel") != nil {
		t.Fatal("the panel stayed after the slide")
	}
}

// A panel's open state that follows more than itself slides the panel
// only when it changes, leaving the app's other changes unanimated.
func TestSidebarShellSlidesOnlyAsItOpens(t *testing.T) {
	var set func(int)
	app, _ := shell(t, windowEnv, func(cx *core.Scope) core.Node {
		rev := core.NewSignal(cx, 0)
		set = rev.Set
		open := func() bool { rev.Get(); return true }
		// The content changes with the state, as a tree's rows would.
		grows := core.View{StyleFunc: func() core.Style { return core.Style{Height: core.Pt(core.Points(20 + 20*rev.Get()))} }}
		return SidebarShell{Content: []core.Node{grows}, Right: []core.Node{core.View{Style: FillRest}},
			Open: open, RightOpen: open, RightWidth: func() core.Points { return 300 }, TestID: "shell"}
	})
	app.Settle()
	app.LayoutAnimation = nil
	app.Post(func() { set(1) })
	app.Settle()
	if app.LayoutAnimation != nil {
		t.Fatal("a change of the app's state slid the panels")
	}
}

// TestTabShellArrows moves between the tabs with the arrows, one Tab stop,
// where the system's tab bar is not available.
func TestTabShellArrows(t *testing.T) {
	var at *core.Signal[int]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		at = core.NewSignal(cx, 0)
		page := func(*core.Scope) core.Node { return core.View{} }
		return TabShell{Tabs: []ShellTab{{Text: "One", Content: page}, {Text: "Two", Content: page}}, Selected: at.Get, OnChange: at.Set}
	})
	if !app.Find("role:tab One").Props.Focusable || app.Find("role:tab Two").Props.Focusable {
		t.Fatal("the tab bar is not one stop of the focus")
	}
	app.Key("tab")
	app.Key("right")
	if at.Get() != 1 {
		t.Fatalf("Right moved to tab %d", at.Get())
	}
}

// TestTabShellVerticalDrawnBar lays out the drawn fallback bar vertically on the leading or trailing edge (respecting RTL), clears its edge's safe area, keeps it cleared while the software keyboard shows, and restores it when hidden.
func TestTabShellVerticalDrawnBar(t *testing.T) {
	for _, tc := range []struct {
		name           string
		edge           mobile.TabBarEdge
		rtl            bool
		barOnLeft      bool
		wantClearLeft  bool
		wantClearRight bool
	}{
		{"leading LTR", mobile.TabBarLeading, false, true, true, false},
		{"trailing LTR", mobile.TabBarTrailing, false, false, false, true},
		{"leading RTL", mobile.TabBarLeading, true, false, false, true},
		{"trailing RTL", mobile.TabBarTrailing, true, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hidden *core.Signal[bool]
			var sectionInsets core.Edges
			env := core.Environment{
				OS:       core.OSMacOS,
				Idiom:    core.IdiomDesktop,
				RTL:      tc.rtl,
				SafeArea: core.Edges{Top: 20, Right: 84, Bottom: 34, Left: 44},
			}
			app, _ := start(t, env, func(cx *core.Scope) core.Node {
				hidden = core.NewSignal(cx, false)
				sel := core.NewSignal(cx, 0)
				return TabShell{
					Edge:      tc.edge,
					BarHidden: hidden.Get,
					Selected:  sel.Get,
					OnChange:  sel.Set,
					Tabs: []ShellTab{
						{Text: "Home", TestID: "tab-home", SectionTestID: "home-sec", Content: func(cx *core.Scope) core.Node {
							cx.Effect(func() { sectionInsets = core.Insets(cx) })
							return core.View{TestID: "body", Style: FillRest}
						}},
						{Text: "Search", TestID: "tab-search", Content: func(*core.Scope) core.Node { return core.View{} }},
					},
				}
			})
			bar := app.Find("id:tab-bar").Bounds()
			body := app.Find("id:body").Bounds()
			homeTab := app.Find("role:tab Home").Bounds()
			searchTab := app.Find("role:tab Search").Bounds()
			if tc.barOnLeft && bar.Origin.X >= body.Origin.X {
				t.Fatalf("bar %v should lie left of body %v", bar, body)
			}
			if !tc.barOnLeft && bar.Origin.X <= body.Origin.X {
				t.Fatalf("bar %v should lie right of body %v", bar, body)
			}
			if searchTab.Origin.Y <= homeTab.Origin.Y {
				t.Fatalf("tabs should stack vertically: home %v, search %v", homeTab, searchTab)
			}
			want := env.SafeArea
			if tc.wantClearLeft {
				want.Left = 0
			}
			if tc.wantClearRight {
				want.Right = 0
			}
			if sectionInsets != want {
				t.Fatalf("section insets = %+v, want %+v", sectionInsets, want)
			}
			// A vertical bar stays while the software keyboard shows; the keyboard covers the bottom safe area.
			keyboard := env
			keyboard.KeyboardHeight = 300
			app.SetEnvironment(keyboard)
			wantKeyboard := want
			wantKeyboard.Bottom = 0
			if !app.Exists("id:tab-bar") || sectionInsets != wantKeyboard {
				t.Fatalf("with the keyboard, bar shown %v and section insets = %+v, want the bar and %+v", app.Exists("id:tab-bar"), sectionInsets, wantKeyboard)
			}
			app.SetEnvironment(env)
			// Hiding the bar restores the cleared side safe area.
			app.Post(func() { hidden.Set(true) })
			app.Settle()
			if sectionInsets != env.SafeArea {
				t.Fatalf("hidden bar insets = %+v, want %+v", sectionInsets, env.SafeArea)
			}
		})
	}
}

// TestTabShellAutomaticEdgeFollowsEnv switches between bottom floating and vertical leading/trailing placement as Env.VerticalBarEdge changes, keeping section state intact.
func TestTabShellAutomaticEdgeFollowsEnv(t *testing.T) {
	var builds int
	var inset core.Points
	var sectionInsets core.Edges
	env := core.Environment{
		OS:       core.OSIOS,
		Idiom:    core.IdiomPhone,
		SafeArea: core.Edges{Top: 59, Right: 84, Bottom: 34, Left: 20},
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sel := core.NewSignal(cx, 0)
		return TabShell{
			Edge:     mobile.TabBarAutomatic,
			Selected: sel.Get,
			OnChange: sel.Set,
			Tabs: []ShellTab{
				{Text: "Home", SystemIcon: "house", Content: func(cx *core.Scope) core.Node {
					builds++
					cx.Effect(func() {
						inset = TabBarInset(cx)
						sectionInsets = core.Insets(cx)
					})
					return core.View{TestID: "body", Style: FillRest}
				}},
				{Text: "Search", SystemIcon: "magnifyingglass", Content: func(*core.Scope) core.Node { return core.View{} }},
			},
		}
	}, nsgotest.Environment(env))

	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "bottom" {
		t.Fatalf("initial automatic edge = %v, want bottom", got)
	}
	// On bottom on iOS the system bar floats, so sections keep all safe area insets.
	if sectionInsets != env.SafeArea {
		t.Fatalf("bottom iOS insets = %+v, want %+v", sectionInsets, env.SafeArea)
	}

	app.SetVerticalBarEdge(core.VerticalBarTrailing)
	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "trailing" {
		t.Fatalf("trailing automatic edge = %v, want trailing", got)
	}
	if inset != 0 {
		t.Fatalf("vertical TabBarInset = %v, want 0", inset)
	}
	wantTrailing := env.SafeArea
	wantTrailing.Right = 0
	if sectionInsets != wantTrailing {
		t.Fatalf("trailing iOS insets = %+v, want %+v", sectionInsets, wantTrailing)
	}
	if builds != 1 {
		t.Fatalf("section rebuilt %d times across edge change, want 1", builds)
	}

	app.SetVerticalBarEdge(core.VerticalBarLeading)
	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "leading" {
		t.Fatalf("leading automatic edge = %v, want leading", got)
	}
	wantLeading := env.SafeArea
	wantLeading.Left = 0
	if sectionInsets != wantLeading {
		t.Fatalf("leading iOS insets = %+v, want %+v", sectionInsets, wantLeading)
	}
	if builds != 1 {
		t.Fatalf("section rebuilt %d times across edge change, want 1", builds)
	}
}

// TestTabShellAndroidVerticalUsesDrawnFallback keeps Android's native bottom bar on bottom while drawing a vertical bar on leading/trailing edges.
func TestTabShellAndroidVerticalUsesDrawnFallback(t *testing.T) {
	var setEdge func(mobile.TabBarEdge)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		edge := core.NewSignal(cx, mobile.TabBarBottom)
		setEdge = edge.Set
		return TabShell{
			EdgeFunc: edge.Get,
			Tabs: []ShellTab{
				{Text: "Home", SystemIcon: "house", Content: func(*core.Scope) core.Node { return core.View{Style: FillRest} }},
				{Text: "Search", SystemIcon: "magnifyingglass", Content: func(*core.Scope) core.Node { return core.View{Style: FillRest} }},
			},
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}))

	if v := app.FindMounted("id:tab-bar"); v.Component != driver.TabBarComponent {
		t.Fatalf("Android bottom bar component = %q, want native tab bar", v.Component)
	}
	app.Post(func() { setEdge(mobile.TabBarTrailing) })
	app.Settle()
	if v := app.FindMounted("id:tab-bar"); v.Component != "" {
		t.Fatalf("Android trailing bar component = %q, want drawn vertical fallback", v.Component)
	}
	if app.Find("role:tab Search").Frame.Origin.Y <= app.Find("role:tab Home").Frame.Origin.Y {
		t.Fatal("Android vertical fallback tabs did not stack vertically")
	}
}

func TestTabShellDrawnBadgeUpdatesItsAccessibleValue(t *testing.T) {
	var change func(core.TabBadge)
	app, _ := shell(t, desktopEnv, func(cx *core.Scope) core.Node {
		badge := core.NewSignal(cx, core.TabBadge{Text: "3"})
		change = badge.Set
		return TabShell{Tabs: []ShellTab{{Text: "Inbox", Badge: badge.Get}}}
	})
	tab := app.Find("role:tab Inbox")
	mark := app.Find(`text:"3"`).Parent
	if mark.Bounds().Size.Height != 16 || tab.Props.Value.Text != "3" {
		t.Fatalf("text badge height %v, accessible value %q", mark.Bounds().Size.Height, tab.Props.Value.Text)
	}
	app.Post(func() { change(core.TabBadge{Dot: true}) })
	app.Settle()
	if got := app.Find("role:tab Inbox"); got != tab || got.Props.Value.Text != "New" || mark.Bounds().Size.Height != 6 {
		t.Fatalf("dot badge height %v, accessible value %q", mark.Bounds().Size.Height, got.Props.Value.Text)
	}
	app.Post(func() { change(core.TabBadge{}) })
	app.Settle()
	if got := app.Find("role:tab Inbox"); got != tab || got.Props.Value.Text != "" {
		t.Fatalf("cleared badge kept accessible value %q", got.Props.Value.Text)
	}
}

// TestTabShellButtonAndSectionTestID places ShellTab.TestID on the tab button (and system bar items) and ShellTab.SectionTestID on the section container.
func TestTabShellButtonAndSectionTestID(t *testing.T) {
	selected := 0
	makeTabs := func(cx *core.Scope) core.Node {
		sel := core.NewSignal(cx, 0)
		return TabShell{
			Label:    "Sections",
			Selected: sel.Get,
			OnChange: func(i int) { selected = i; sel.Set(i) },
			Tabs: []ShellTab{
				{Text: "Home", Icon: lucide.House, SystemIcon: "house", TestID: "tab-home", SectionTestID: "section-home",
					Content: func(*core.Scope) core.Node { return core.Text{Content: "Home page"} }},
				{Text: "Spaces", Icon: lucide.Layers, SystemIcon: "square.stack.3d.up", TestID: "tab-spaces", SectionTestID: "section-spaces",
					Content: func(*core.Scope) core.Node { return core.Text{Content: "Spaces page"} }},
			},
		}
	}

	app, _ := shell(t, desktopEnv, makeTabs)
	if home := app.Find("id:tab-home"); home.Props.Role != core.RoleTab || !home.Props.Selected {
		t.Fatalf("tab-home role=%v selected=%v, want selected tab", home.Props.Role, home.Props.Selected)
	}
	if spaces := app.Find("id:tab-spaces"); spaces.Props.Role != core.RoleTab || spaces.Props.Selected {
		t.Fatalf("tab-spaces role=%v selected=%v, want unselected tab", spaces.Props.Role, spaces.Props.Selected)
	}
	app.Find("id:section-home >> text:Home page")

	app.Press("id:tab-spaces")
	if selected != 1 {
		t.Fatalf("selected = %d, want 1", selected)
	}
	if !app.Find("id:tab-spaces").Props.Selected || app.Find("id:tab-home").Props.Selected {
		t.Fatal("tab selection state did not follow id:tab-spaces press")
	}
	app.Find("id:section-spaces >> text:Spaces page")
	if app.Exists("id:section-home") {
		t.Fatal("hidden section-home is still visible")
	}

	// System bars carry ShellTab.TestID on each item.
	for _, env := range []core.Environment{phoneEnv, {OS: core.OSAndroid, Idiom: core.IdiomPhone}} {
		t.Run(string(env.OS), func(t *testing.T) {
			mobileApp, _ := shell(t, env, makeTabs)
			bar := mobileApp.FindMounted("id:tab-bar")
			if bar.Component != driver.TabBarComponent {
				t.Fatalf("%s did not mount the system tab bar", env.OS)
			}
			items := bar.NativeProps["items"].([]any)
			if items[0].(map[string]any)["testID"] != "tab-home" || items[1].(map[string]any)["testID"] != "tab-spaces" {
				t.Fatalf("%s system bar item testIDs = %+v", env.OS, items)
			}
		})
	}
}

// TestTabShellActionItem runs OnPress without changing Selected, exposes an accessibility button rather than a tab, supports ShellTabAccent, skips arrow-key tab roving, and falls back to the drawn bar on mobile targets.
func TestTabShellActionItem(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  core.Environment
		edge mobile.TabBarEdge
	}{
		{"desktop bottom", desktopEnv, mobile.TabBarBottom},
		{"desktop leading", desktopEnv, mobile.TabBarLeading},
		{"iOS fallback", core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, SafeArea: core.Edges{Bottom: 34}}, mobile.TabBarBottom},
		{"Android fallback", core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone, SafeArea: core.Edges{Bottom: 34}}, mobile.TabBarBottom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected, changes, presses, quietPresses := 0, 0, 0, 0
			var inset core.Points
			var sectionInsets core.Edges
			app, p := shell(t, tc.env, func(cx *core.Scope) core.Node {
				sel := core.NewSignal(cx, 0)
				return TabShell{
					Label:    "Sections",
					Edge:     tc.edge,
					Selected: sel.Get,
					OnChange: func(i int) { changes++; selected = i; sel.Set(i) },
					Tabs: []ShellTab{
						{Text: "Home", Icon: lucide.House, SystemIcon: "house", TestID: "tab-home", SectionTestID: "sec-home",
							Content: func(cx *core.Scope) core.Node {
								cx.Effect(func() {
									inset = TabBarInset(cx)
									sectionInsets = core.Insets(cx)
								})
								return core.Text{Content: "Home page"}
							}},
						{Icon: lucide.Plus, SystemIcon: "plus", Label: "Compose", Variant: ShellTabAccent, TestID: "tab-compose",
							OnPress: func() { presses++ }},
						{Text: "Quick", Icon: lucide.Sparkles, SystemIcon: "sparkles", TestID: "tab-quick",
							OnPress: func() { quietPresses++ }},
						{Text: "More", Icon: lucide.Menu, SystemIcon: "line.3.horizontal", TestID: "tab-more", SectionTestID: "sec-more",
							Content: func(*core.Scope) core.Node { return core.Text{Content: "More page"} }},
					},
				}
			})

			// Presence of an action item always uses the drawn bar, so mobile targets fall back cleanly and clear their edge's safe area.
			if bar := app.FindMounted("id:tab-bar"); bar.Component != "" {
				t.Fatalf("mounted native component %q despite action item", bar.Component)
			}
			app.Find("role:tablist Sections")
			if inset != 0 {
				t.Fatalf("TabBarInset = %v, want 0 on drawn fallback", inset)
			}
			if tc.env.SafeArea.Bottom > 0 && sectionInsets.Bottom != 0 {
				t.Fatalf("section bottom safe area = %v, want 0 above drawn bar", sectionInsets.Bottom)
			}

			compose := app.Find("id:tab-compose")
			if compose.Props.Role != core.RoleButton || compose.Props.Label != "Compose" || compose.Props.Selected {
				t.Fatalf("compose button role=%v label=%q selected=%v", compose.Props.Role, compose.Props.Label, compose.Props.Selected)
			}
			if compose.Style.Background != p.Accent {
				t.Fatalf("ShellTabAccent background = %x, want accent %x", compose.Style.Background, p.Accent)
			}
			// Icon-only action renders only the icon, without an empty caption text node.
			if len(compose.Children) != 1 || compose.Children[0].Kind == nsgotest.KindText {
				t.Fatalf("icon-only action children = %d (kind %v), want single icon child", len(compose.Children), compose.Children[0].Kind)
			}
			quick := app.Find("id:tab-quick")
			if quick.Props.Role != core.RoleButton || quick.Style.Background != 0 || quick.Props.Selected {
				t.Fatalf("default action role=%v bg=%x selected=%v", quick.Props.Role, quick.Style.Background, quick.Props.Selected)
			}

			app.Press("id:tab-compose")
			if presses != 1 || changes != 0 || selected != 0 || !app.Find("id:tab-home").Props.Selected || app.Find("id:tab-compose").Props.Selected {
				t.Fatalf("after accent action: presses=%d changes=%d selected=%d", presses, changes, selected)
			}
			app.Press("id:tab-quick")
			if quietPresses != 1 || changes != 0 || selected != 0 {
				t.Fatalf("after default action: quietPresses=%d changes=%d selected=%d", quietPresses, changes, selected)
			}

			// Selecting a section after action items passes its Tabs index and shows its section.
			app.Press("id:tab-more")
			if selected != 3 || changes != 1 || !app.Find("id:tab-more").Props.Selected || app.Find("id:tab-home").Props.Selected {
				t.Fatalf("after selecting More: selected=%d changes=%d", selected, changes)
			}
			app.Find("id:sec-more >> text:More page")

			// Pressing the action button keeps More selected.
			app.Press("role:button Compose")
			if presses != 2 || selected != 3 || !app.Find("id:tab-more").Props.Selected {
				t.Fatalf("after second action press: presses=%d selected=%d", presses, selected)
			}

			// Keyboard arrow roving moves between selectable tabs without triggering action buttons.
			if tc.env.Idiom == core.IdiomDesktop {
				app.Focus("id:tab-more")
				app.Key("right")
				if selected != 0 || presses != 2 || quietPresses != 1 {
					t.Fatalf("arrow roving selected=%d presses=%d quietPresses=%d, want Home without triggering actions", selected, presses, quietPresses)
				}
			}
		})
	}
}

// TestTabShellDefaultSelectionSkipsLeadingAction selects the first section tab when Selected is nil and Tabs begins with an action item.
func TestTabShellDefaultSelectionSkipsLeadingAction(t *testing.T) {
	app, _ := shell(t, desktopEnv, func(cx *core.Scope) core.Node {
		return TabShell{
			Tabs: []ShellTab{
				{Icon: lucide.Plus, Label: "Add", TestID: "tab-add", OnPress: func() {}},
				{Text: "Home", TestID: "tab-home", Content: func(*core.Scope) core.Node { return core.Text{Content: "Home page"} }},
			},
		}
	})
	if app.Find("id:tab-add").Props.Selected || !app.Find("id:tab-home").Props.Selected {
		t.Fatal("default selection did not skip leading action item")
	}
	app.Find("text:Home page")
}

// TestTabShellSidebar shows the tabs as a sidebar's rows along the leading edge in TabShellSidebar: selecting a row switches sections, arrow keys move between tabs skipping action rows, the badge stays readable, the section's leading safe area is cleared even while the software keyboard shows and restored by BarHidden, the rows scroll under the top and bottom safe areas and an action row runs without selecting.
func TestTabShellSidebar(t *testing.T) {
	var sectionInsets core.Edges
	var hide func(bool)
	var setIcon func(*core.SVG)
	pressed := 0
	env := desktopEnv
	env.SafeArea = core.Edges{Top: 20, Right: 30, Bottom: 34, Left: 44}
	app, p := shell(t, env, func(cx *core.Scope) core.Node {
		sel := core.NewSignal(cx, 0)
		hidden := core.NewSignal(cx, false)
		icon := core.NewSignal(cx, lucide.House())
		hide, setIcon = hidden.Set, icon.Set
		return TabShell{Form: TabShellSidebar, BarHidden: hidden.Get, Label: "Sections", Selected: sel.Get, OnChange: sel.Set, Tabs: []ShellTab{
			{Text: "Home", Icon: icon.Get, TestID: "tab-home", Content: func(cx *core.Scope) core.Node {
				cx.Effect(func() { sectionInsets = core.Insets(cx) })
				return core.View{TestID: "body", Style: FillRest}
			}},
			{Text: "Inbox", Icon: lucide.Inbox, Badge: func() mobile.TabBadge { return mobile.TabBadge{Text: "3"} },
				Content: func(*core.Scope) core.Node { return core.Text{Content: "Inbox page"} }},
			{Text: "New", Icon: lucide.Plus, Variant: ShellTabAccent, OnPress: func() { pressed++ }},
		}}
	})
	sidebar := app.Find("id:tab-sidebar").Bounds()
	body := app.Find("id:body").Bounds()
	if sidebar.Origin.X+sidebar.Size.Width > body.Origin.X {
		t.Fatalf("sidebar %v should lie left of the body %v", sidebar, body)
	}
	if want := defaultSidebarWidth + env.SafeArea.Left + 1; sidebar.Size.Width != want {
		t.Fatalf("sidebar is %v wide, want %v", sidebar.Size.Width, want)
	}
	home, inbox := app.Find("role:tablist Sections >> role:tab Home").Bounds(), app.Find("role:tab Inbox").Bounds()
	if inbox.Origin.Y <= home.Origin.Y || inbox.Origin.X != home.Origin.X {
		t.Fatalf("rows should stack: home %v, inbox %v", home, inbox)
	}
	want := env.SafeArea
	want.Left = 0
	if sectionInsets != want {
		t.Fatalf("section insets = %+v, want %+v", sectionInsets, want)
	}
	// The scroll view reaches the sidebar's top and bottom; its rows are padded clear of the safe area inside it.
	scroll := app.Find("role:tablist Sections").Parent.Bounds()
	if scroll.Origin.Y != sidebar.Origin.Y || scroll.Size.Height != sidebar.Size.Height {
		t.Fatalf("scroll view %v should fill the sidebar %v", scroll, sidebar)
	}
	if got := app.Find("role:tab Home").Bounds().Origin.Y; got < env.SafeArea.Top {
		t.Fatalf("first row at y %v, want it below the top safe area %v", got, env.SafeArea.Top)
	}
	keyboard := env
	keyboard.KeyboardHeight = 300
	app.SetEnvironment(keyboard)
	wantKeyboard := want
	wantKeyboard.Bottom = 0
	if !app.Exists("id:tab-sidebar") || sectionInsets != wantKeyboard {
		t.Fatalf("with the keyboard, sidebar shown %v and section insets = %+v, want the sidebar and %+v", app.Exists("id:tab-sidebar"), sectionInsets, wantKeyboard)
	}
	if got := app.Find("id:body").Bounds(); got.Origin.X != body.Origin.X {
		t.Fatalf("the section moved from x %v to %v as the keyboard showed", body.Origin.X, got.Origin.X)
	}
	app.SetEnvironment(env)
	if got := app.Find("role:tab Inbox").Props.Value.Text; got != "3" {
		t.Fatalf("badge reads %q, want 3", got)
	}
	if got := app.Find("role:tab Home").Style.Background; got != Alpha(p.Text, 0.1) {
		t.Fatalf("selected row = %x, want the text's faint fill", got)
	}
	app.Press("role:tab Inbox")
	if !app.Exists("Inbox page") {
		t.Fatal("the row did not switch sections")
	}
	app.Press("role:button New")
	if pressed != 1 || !app.Exists("Inbox page") {
		t.Fatalf("the action row pressed %d times or changed the section", pressed)
	}
	// Arrow keys move between selectable tabs without triggering the action row.
	app.Focus("role:tab Inbox")
	app.Key("down")
	if !app.Find("id:tab-home").Props.Selected || pressed != 1 {
		t.Fatalf("Down from Inbox selected Home=%v pressed=%d, want Home without triggering action", app.Find("id:tab-home").Props.Selected, pressed)
	}
	// Reactive Icon updates in place in the sidebar.
	beforeIcon := app.Find("id:tab-home").Children[0].Drawing
	app.Post(func() { setIcon(lucide.Settings()) })
	app.Settle()
	if app.Find("id:tab-home").Children[0].Drawing == beforeIcon {
		t.Fatal("a reactive Icon did not update in the sidebar")
	}
	// BarHidden hides the sidebar and restores the section's leading safe area.
	app.Post(func() { hide(true) })
	app.Settle()
	if app.Exists("id:tab-sidebar") || sectionInsets != env.SafeArea {
		t.Fatalf("BarHidden left sidebar shown %v and section insets = %+v, want hidden and %+v", app.Exists("id:tab-sidebar"), sectionInsets, env.SafeArea)
	}
	app.Post(func() { hide(false) })
	app.Settle()
	if !app.Exists("id:tab-sidebar") || sectionInsets != want {
		t.Fatalf("restored sidebar shown %v and section insets = %+v, want shown and %+v", app.Exists("id:tab-sidebar"), sectionInsets, want)
	}
}

// TestTabShellWidthsBoundariesAndEmpty checks exact MinWidth thresholds, out-of-order Widths entries, iOS TabBarInset across form changes, and empty Tabs in sidebar mode.
func TestTabShellWidthsBoundariesAndEmpty(t *testing.T) {
	headless(t)
	var inset core.Points
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sel := core.NewSignal(cx, 0)
		return TabShell{
			// Intentionally unsorted to verify the highest reached MinWidth still wins.
			Widths: []TabShellWidth{
				{MinWidth: 1000, Form: TabShellSidebar},
				{MinWidth: 600, Form: TabShellBar, Edge: mobile.TabBarLeading},
			},
			Selected: sel.Get, OnChange: sel.Set,
			Tabs: []ShellTab{
				{Text: "Home", SystemIcon: "house", Icon: lucide.House, Content: func(cx *core.Scope) core.Node {
					cx.Effect(func() { inset = TabBarInset(cx) })
					return core.View{TestID: "body", Style: FillRest}
				}},
			},
		}
	}, nsgotest.Size(599, 800), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet, Locale: "en-US"}))
	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "bottom" {
		t.Fatalf("at 599 points edge = %v, want bottom", got)
	}
	app.Resize(600, 800)
	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "leading" || inset != 0 {
		t.Fatalf("at 600 points edge = %v inset = %v, want leading and 0", got, inset)
	}
	app.Resize(1000, 800)
	if !app.Exists("id:tab-sidebar") || inset != 0 {
		t.Fatalf("at 1000 points sidebar shown = %v inset = %v, want sidebar and 0", app.Exists("id:tab-sidebar"), inset)
	}
	app.Resize(599, 800)
	if app.Exists("id:tab-sidebar") || app.FindMounted("id:tab-bar").NativeProps["edge"] != "bottom" {
		t.Fatalf("narrowed back to 599 did not restore bottom bar")
	}

	// Empty Tabs in sidebar mode renders without panicking.
	empty, _ := shell(t, desktopEnv, func(*core.Scope) core.Node {
		return TabShell{Form: TabShellSidebar, Label: "Empty"}
	})
	empty.Find("id:tab-sidebar")
}

// TestTabShellWidthsSwitchForms takes the form and edge Widths names for the window's width, the system's bottom bar on a narrow iPad window, its vertical bar from 600 points and the drawn sidebar from 1000, keeping each section built once with its state as the form changes.
func TestTabShellWidthsSwitchForms(t *testing.T) {
	headless(t)
	builds := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sel := core.NewSignal(cx, 0)
		return TabShell{
			Widths: []TabShellWidth{
				{MinWidth: 600, Form: TabShellBar, Edge: mobile.TabBarLeading},
				{MinWidth: 1000, Form: TabShellSidebar},
			},
			Selected: sel.Get, OnChange: sel.Set,
			Tabs: []ShellTab{
				{Text: "Home", SystemIcon: "house", Icon: lucide.House, Content: func(cx *core.Scope) core.Node {
					builds++
					count := core.NewSignal(cx, 0)
					return base.Button{Label: "Count", OnPress: func(core.PressEvent) { count.Update(func(n int) int { return n + 1 }) },
						Children: []core.Node{core.Text{ContentFunc: func() string { return fmt.Sprintf("Count %d", count.Get()) }}}}
				}},
				// A SystemIcon alone shows in the system bar but not in the sidebar, which draws only Icon.
				{Text: "Search", SystemIcon: "magnifyingglass", Content: func(*core.Scope) core.Node { return core.View{} }},
			},
		}
	}, nsgotest.Size(500, 800), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet, Locale: "en-US"}))
	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "bottom" {
		t.Fatalf("a 500-point window's edge = %v, want bottom", got)
	}
	app.Press("role:button Count")
	app.Find("Count 1")

	app.Resize(800, 800)
	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "leading" {
		t.Fatalf("an 800-point window's edge = %v, want leading", got)
	}
	if app.Exists("id:tab-sidebar") {
		t.Fatal("the sidebar shows below its width")
	}

	app.Resize(1100, 800)
	if !app.Exists("id:tab-sidebar") || !app.Exists("id:tab-sidebar >> role:tab Search") {
		t.Fatal("no sidebar in a 1100-point window")
	}
	if home, search := len(app.Find("role:tab Home").Children), len(app.Find("role:tab Search").Children); home != 2 || search != 1 {
		t.Fatalf("sidebar rows have %d and %d views, want Home's icon and text and Search's text alone", home, search)
	}
	app.Find("Count 1")
	app.Press("role:tab Search")
	app.Press("role:tab Home")

	app.Resize(500, 800)
	if app.Exists("id:tab-sidebar") {
		t.Fatal("the sidebar stayed as the window narrowed")
	}
	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "bottom" {
		t.Fatalf("narrowed edge = %v, want bottom", got)
	}
	app.Find("Count 1")
	if builds != 1 {
		t.Fatalf("the section was built %d times across forms, want once", builds)
	}
}

// TestTabShellWidthsRailOnAndroid draws a navigation rail, the drawn vertical bar, on a wide Android window where Widths asks for a leading bar, and the system's bottom bar below it.
func TestTabShellWidthsRailOnAndroid(t *testing.T) {
	headless(t)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return TabShell{Label: "Sections",
			Widths: []TabShellWidth{{MinWidth: 600, Form: TabShellBar, Edge: mobile.TabBarLeading}},
			Tabs: []ShellTab{
				{Text: "Home", SystemIcon: "home", Content: func(*core.Scope) core.Node { return core.View{TestID: "body", Style: FillRest} }},
				{Text: "Search", SystemIcon: "search", Content: func(*core.Scope) core.Node { return core.View{} }},
			}}
	}, nsgotest.Size(400, 800), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone, Locale: "en-US"}))
	if got := app.FindMounted("id:tab-bar").NativeProps["edge"]; got != "bottom" {
		t.Fatalf("a phone's edge = %v, want the system's bottom bar", got)
	}
	app.Resize(900, 600)
	rail, body := app.Find("role:tablist Sections").Bounds(), app.Find("id:body").Bounds()
	if rail.Origin.X >= body.Origin.X {
		t.Fatalf("the rail %v should lie left of the body %v", rail, body)
	}
	if search, home := app.Find("role:tab Search").Bounds(), app.Find("role:tab Home").Bounds(); search.Origin.Y <= home.Origin.Y {
		t.Fatalf("the rail's tabs should stack: home %v, search %v", home, search)
	}
}

// TestTabShellSidebarRTL puts the sidebar on the right in a right-to-left layout, its border toward the content, and clears the section's right safe area.
func TestTabShellSidebarRTL(t *testing.T) {
	var sectionInsets core.Edges
	env := desktopEnv
	env.RTL = true
	env.SafeArea = core.Edges{Top: 20, Right: 44, Bottom: 34, Left: 30}
	app, p := shell(t, env, func(cx *core.Scope) core.Node {
		return TabShell{Form: TabShellSidebar, Label: "Sections", Tabs: []ShellTab{
			{Text: "Home", Content: func(cx *core.Scope) core.Node {
				cx.Effect(func() { sectionInsets = core.Insets(cx) })
				return core.View{TestID: "body", Style: FillRest}
			}},
			{Text: "Search", Content: func(*core.Scope) core.Node { return core.View{} }},
		}}
	})
	sidebarView := app.Find("id:tab-sidebar")
	sidebar, body := sidebarView.Bounds(), app.Find("id:body").Bounds()
	if sidebar.Origin.X < body.Origin.X+body.Size.Width {
		t.Fatalf("sidebar %v should lie right of the body %v", sidebar, body)
	}
	if want := defaultSidebarWidth + env.SafeArea.Right + 1; sidebar.Size.Width != want {
		t.Fatalf("sidebar is %v wide, want %v with the right safe area", sidebar.Size.Width, want)
	}
	if st := sidebarView.Style; st.Borders.Left != 1 || st.BorderColors.Left != p.Line {
		t.Fatalf("sidebar borders = %+v %+v, want a left border in the line color", st.Borders, st.BorderColors)
	}
	want := env.SafeArea
	want.Right = 0
	if sectionInsets != want {
		t.Fatalf("section insets = %+v, want %+v", sectionInsets, want)
	}
}

// TestTabShellFormFunc switches between the bar and the sidebar as FormFunc changes, keeping the section built once.
func TestTabShellFormFunc(t *testing.T) {
	var form *core.Signal[TabShellForm]
	builds := 0
	app, _ := shell(t, desktopEnv, func(cx *core.Scope) core.Node {
		form = core.NewSignal(cx, TabShellBar)
		return TabShell{FormFunc: form.Get, Label: "Sections", Tabs: []ShellTab{
			{Text: "Home", Content: func(*core.Scope) core.Node { builds++; return core.View{TestID: "body", Style: FillRest} }},
			{Text: "Search", Content: func(*core.Scope) core.Node { return core.View{} }},
		}}
	})
	if app.Exists("id:tab-sidebar") || !app.Exists("role:tablist Sections") {
		t.Fatal("FormFunc's TabShellBar should show the bar")
	}
	app.Post(func() { form.Set(TabShellSidebar) })
	app.Settle()
	if !app.Exists("id:tab-sidebar >> role:tab Search") {
		t.Fatal("FormFunc's TabShellSidebar should show the sidebar")
	}
	if sidebar, body := app.Find("id:tab-sidebar").Bounds(), app.Find("id:body").Bounds(); sidebar.Origin.X+sidebar.Size.Width > body.Origin.X {
		t.Fatalf("sidebar %v should lie left of the body %v", sidebar, body)
	}
	app.Post(func() { form.Set(TabShellBar) })
	app.Settle()
	if app.Exists("id:tab-sidebar") || !app.Exists("role:tablist Sections") {
		t.Fatal("the bar did not come back")
	}
	if builds != 1 {
		t.Fatalf("the section was built %d times, want once", builds)
	}
}

// TestTabShellWidthsKeepNavStack keeps a section's base.Nav stack, with its pushed page, as Widths moves the shell between the bottom bar, the rail and the sidebar.
func TestTabShellWidthsKeepNavStack(t *testing.T) {
	headless(t)
	var nav *base.Nav[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return TabShell{Label: "Sections",
			Widths: []TabShellWidth{{MinWidth: 600, Edge: mobile.TabBarLeading}, {MinWidth: 1000, Form: TabShellSidebar}},
			Tabs: []ShellTab{
				{Text: "Home", Content: func(cx *core.Scope) core.Node {
					nav = base.NewNav(cx, "home")
					return nav.Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, route string, _ func() int) base.NavPage {
						return base.NavPage{Title: route, Children: []core.Node{core.Text{Content: route + " page"}}}
					})
				}},
				{Text: "Search", Content: func(*core.Scope) core.Node { return core.View{} }},
			}}
	}, nsgotest.Size(500, 800), nsgotest.Environment(desktopEnv))
	app.Post(func() { nav.Push("detail") })
	app.Settle()
	app.Find("detail page")
	for _, w := range []core.Points{800, 1100, 500} {
		app.Resize(w, 800)
		if got, want := app.Exists("id:tab-sidebar"), w >= 1000; got != want {
			t.Fatalf("at %v points the sidebar shows %v, want %v", w, got, want)
		}
		if !app.Exists("detail page") || nav.Depth() != 1 {
			t.Fatalf("at %v points the stack is %v deep with the pushed page shown %v, want it kept", w, nav.Depth(), app.Exists("detail page"))
		}
	}
}

// TestTabShellSidebarFooter shows SidebarFooter pinned at the bottom of the
// sidebar form only, clears leading and bottom safe areas without double
// padding footer children, ignores it in bar and rail forms, and keeps section
// state when switching forms.
func TestTabShellSidebarFooter(t *testing.T) {
	headless(t)
	builds := 0
	var footerInsets core.Edges
	env := core.Environment{
		OS:       core.OSIOS,
		Idiom:    core.IdiomTablet,
		Locale:   "en-US",
		SafeArea: core.Edges{Top: 20, Right: 30, Bottom: 34, Left: 44},
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(core.DefaultTheme())
		sel := core.NewSignal(cx, 0)
		return TabShell{
			TestID: "shell",
			Widths: []TabShellWidth{
				{MinWidth: 600, Form: TabShellBar, Edge: mobile.TabBarLeading},
				{MinWidth: 1000, Form: TabShellSidebar},
			},
			SidebarFooter: []core.Node{
				core.Func(func(cx *core.Scope) core.Node {
					cx.Effect(func() { footerInsets = core.Insets(cx) })
					return Button{Text: "Account", TestID: "account-btn"}
				}),
			},
			Selected: sel.Get, OnChange: sel.Set,
			Tabs: []ShellTab{
				{Text: "Home", SystemIcon: "house", Icon: lucide.House, Content: func(cx *core.Scope) core.Node {
					builds++
					count := core.NewSignal(cx, 0)
					return base.Button{Label: "Count", OnPress: func(core.PressEvent) { count.Update(func(n int) int { return n + 1 }) },
						Children: []core.Node{core.Text{ContentFunc: func() string { return fmt.Sprintf("Count %d", count.Get()) }}}}
				}},
				{Text: "Search", SystemIcon: "magnifyingglass", Icon: lucide.Search, Content: func(*core.Scope) core.Node { return core.View{} }},
			},
		}
	}, nsgotest.Size(500, 800), nsgotest.Environment(env))

	// Bar form: footer is not shown.
	if app.Exists("id:sidebar-footer") || app.Exists("id:account-btn") {
		t.Fatal("SidebarFooter showed in bottom bar form")
	}
	app.Press("role:button Count")
	app.Find("Count 1")

	// Rail form: footer is not shown.
	app.Resize(800, 800)
	if app.Exists("id:sidebar-footer") || app.Exists("id:account-btn") {
		t.Fatal("SidebarFooter showed in leading rail form")
	}
	app.Find("Count 1")

	// Sidebar form: footer sits at the bottom of the sidebar, clear of leading and bottom safe areas.
	app.Resize(1100, 800)
	sidebar := app.Find("id:tab-sidebar").Bounds()
	footer := app.Find("id:sidebar-footer").Bounds()
	scroll := app.Find("role:tablist").Parent.Bounds()
	btn := app.Find("id:account-btn").Bounds()
	if wantWidth := defaultSidebarWidth + env.SafeArea.Left + 1; sidebar.Size.Width != wantWidth {
		t.Fatalf("sidebar width = %v, want %v", sidebar.Size.Width, wantWidth)
	}
	if footer.Origin.X != env.SafeArea.Left || footer.Size.Width != defaultSidebarWidth {
		t.Fatalf("footer horizontal bounds = %v, want x=%v width=%v", footer, env.SafeArea.Left, defaultSidebarWidth)
	}
	if got, want := footer.Origin.Y+footer.Size.Height, sidebar.Origin.Y+sidebar.Size.Height; got != want {
		t.Fatalf("footer bottom = %v, want sidebar bottom %v", got, want)
	}
	if scroll.Origin.Y+scroll.Size.Height != footer.Origin.Y {
		t.Fatalf("scroll bottom %v does not meet footer top %v", scroll.Origin.Y+scroll.Size.Height, footer.Origin.Y)
	}
	if got, maxBottom := btn.Origin.Y+btn.Size.Height, sidebar.Origin.Y+sidebar.Size.Height-env.SafeArea.Bottom; got > maxBottom {
		t.Fatalf("footer button bottom %v overlaps bottom safe area (max %v)", got, maxBottom)
	}
	if footerInsets != (core.Edges{}) {
		t.Fatalf("footer child insets = %+v, want cleared zero insets", footerInsets)
	}
	app.Find("Count 1")

	// Returning to bar form hides the footer and keeps section state.
	app.Resize(500, 800)
	if app.Exists("id:sidebar-footer") || app.Exists("id:account-btn") {
		t.Fatal("SidebarFooter remained after switching back to bar form")
	}
	app.Find("Count 1")
	if builds != 1 {
		t.Fatalf("section rebuilt %d times across form switches, want 1", builds)
	}
}

// A tab's IconColor reaches the system bar's items, and colors its icon alone in the drawn bar and the sidebar, selected or not, until it returns zero.
func TestTabShellIconColor(t *testing.T) {
	orange := core.RGB(0xff9500)
	for _, tc := range []struct {
		name string
		env  core.Environment
		form TabShellForm
	}{
		{"system", phoneEnv, TabShellBar},
		{"drawn", desktopEnv, TabShellBar},
		{"sidebar", desktopEnv, TabShellSidebar},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var set func(core.Color)
			var choose func(int)
			app, _ := shell(t, tc.env, func(cx *core.Scope) core.Node {
				color, selected := core.NewSignal(cx, orange), core.NewSignal(cx, 0)
				set, choose = color.Set, selected.Set
				return TabShell{Form: tc.form, Selected: selected.Get, OnChange: selected.Set, Tabs: []ShellTab{
					{Text: "Server", Icon: lucide.Server, IconColor: color.Get, TestID: "server"},
					{Text: "Settings", Icon: lucide.Settings, TestID: "settings"},
				}}
			})
			// painted says which tabs draw something in orange, their text included.
			painted := func() (tabs [2]bool) {
				if tc.name == "system" {
					for i, it := range app.FindMounted("id:tab-bar").NativeProps["items"].([]any) {
						tabs[i] = it.(map[string]any)["iconColor"] == float64(orange)
					}
					return tabs
				}
				for i, id := range []string{"server", "settings"} {
					var walk func(v *nsgotest.View)
					walk = func(v *nsgotest.View) {
						if v.Text != "" && v.TextStyle.Color == orange {
							t.Errorf("the text %q took the icon's color", v.Text)
						}
						tabs[i] = tabs[i] || v.Style.TintColor == orange || slices.ContainsFunc(v.Ops, func(op driver.DrawOp) bool { return op.Color == orange })
						for _, c := range v.Children {
							walk(c)
						}
					}
					walk(app.Find("id:" + id))
				}
				return tabs
			}
			for selected := range 2 {
				for _, c := range []core.Color{orange, 0} {
					app.Post(func() { choose(selected); set(c) })
					app.Settle()
					if got, want := painted(), ([2]bool{c != 0, false}); got != want {
						t.Errorf("tab %d selected, color %#x: icons in orange %v, want %v", selected, c, got, want)
					}
				}
			}
		})
	}
}

// TestSidebarShellAndAccordionKeepTheirMotion opens a section in the sidebar as the right panel closes: the panel slides and the section springs as each does alone.
func TestSidebarShellAndAccordionKeepTheirMotion(t *testing.T) {
	run := func(slide, spring bool) (panel, section []core.Points) {
		var right, open *core.Signal[bool]
		app, _ := shell(t, windowEnv, func(cx *core.Scope) core.Node {
			right, open = core.NewSignal(cx, true), core.NewSignal(cx, false)
			items := []AccordionItem{{Text: "One", Content: core.View{Style: core.Style{Height: core.Pt(80)}}}, {Text: "Two", TestID: "two"}}
			return SidebarShell{Sidebar: []core.Node{Accordion{Items: items, Open: func(i int) bool { return i == 0 && open.Get() }}, core.View{TestID: "end", Style: core.Style{Height: core.Pt(1)}}},
				Content: []core.Node{core.View{Style: FillRest}}, Right: []core.Node{core.View{Style: FillRest}},
				RightOpen: right.Get, RightWidth: func() core.Points { return 300 }, TestID: "shell"}
		}, nsgotest.ManualFrames())
		app.Settle()
		app.Post(func() {
			right.Set(!slide)
			open.Set(spring)
		})
		app.Advance(0)
		for range 20 {
			app.Advance(16 * time.Millisecond)
			panel = append(panel, app.FindMounted("id:right-slot").ShownFrame.Size.Width)
			section = append(section, app.Find("id:end").ShownFrame.Origin.Y)
		}
		return panel, section
	}
	panel, section := run(true, true)
	if want, _ := run(true, false); !slices.Equal(panel, want) {
		t.Errorf("the panel closes with the section opening over %v, want %v", panel, want)
	}
	if _, want := run(false, true); !slices.Equal(section, want) {
		t.Errorf("the section opens with the panel closing over %v, want %v", section, want)
	}
}
