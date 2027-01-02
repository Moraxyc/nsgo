//go:build ios && nsgotest

package ios_test

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestMenuButtonOpensTheSystemMenuInOrder checks that base.MenuButton covers its content with a UIButton whose UIMenu keeps its items' order, and that the menu a tap opens upward, from the bottom of the screen, still lists them top to bottom in that order.
func TestMenuButtonOpensTheSystemMenuInOrder(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	item := func(label string) core.MenuItem { return core.MenuItem{Label: label, OnSelect: func() {}} }
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, JustifyContent: core.JustifyEnd, Padding: core.All(40)}, Children: []core.Node{
			base.MenuButton{
				TestID: "sort", Label: "Sort",
				Style: core.Style{Width: core.Pt(120), Height: core.Pt(44)}, Class: "bg-gray-300",
				Items: func() []core.MenuItem {
					return []core.MenuItem{item("Name"), item("Date"), {Separator: true}, item("Size")}
				},
				Children: []core.Node{core.Text{Content: "Sort"}},
			},
		}}
	})
	titles, primary, fixed, front, ok := ios.MenuButtonForTest("sort")
	if !ok || !primary || !fixed || !front {
		t.Fatalf("menu button: ok %v, opens on a tap %v, keeps its order %v, frontmost %v", ok, primary, fixed, front)
	}
	if want := []string{"Name", "Date", "-", "Size"}; !slices.Equal(titles, want) {
		t.Fatalf("menu = %q, want %q", titles, want)
	}
	app.Press("id:sort")
	var shown []string
	app.WaitUntil(10*time.Second, func() bool {
		shown = slices.DeleteFunc(ios.ShownMenuLabelsForTest(), func(s string) bool {
			return s != "Name" && s != "Date" && s != "Size"
		})
		return len(shown) == 3
	})
	if want := []string{"Name", "Date", "Size"}; !slices.Equal(shown, want) {
		t.Fatalf("the menu opening upward shows %q, want %q", shown, want)
	}
}

// TestMenuButtonShowsItsIcons checks that a base.MenuButton's menu has its items' icons at one size, submenus' included, a vector or template tinted by the menu and any other in its own colors, and that a symbol iOS does not have falls back to the icon.
func TestMenuButtonShowsItsIcons(t *testing.T) {
	none := func() {}
	img := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{0xff, 0, 0, 0xff}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	vector := core.MenuIcon{SVG: core.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect x="4" y="4" width="16" height="16" fill="currentColor"/></svg>`))}
	nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(80)}, Children: []core.Node{base.MenuButton{
			TestID: "icons", Style: core.Style{Width: core.Pt(120), Height: core.Pt(44)},
			Items: func() []core.MenuItem {
				return []core.MenuItem{
					{Label: "Vector", Icon: vector, OnSelect: none},
					{Label: "Colored", Icon: core.MenuIcon{Data: buf.Bytes()}, OnSelect: none},
					{Label: "Template", Icon: core.MenuIcon{Data: buf.Bytes(), Template: true}, OnSelect: none},
					{Label: "Fallback", Symbol: "no.such.symbol", Icon: vector, OnSelect: none},
					{Label: "None", OnSelect: none},
					{Label: "More", Icon: vector, Items: []core.MenuItem{{Label: "Inside", Icon: vector, OnSelect: none}}},
				}
			},
		}}}
	})
	const side = 22
	want := []ios.MenuImage{
		{"Vector", side, side, true}, {"Colored", side, side, false}, {"Template", side, side, true}, {"Fallback", side, side, true},
		{Title: "None"}, {"More", side, side, true}, {"Inside", side, side, true},
	}
	if got := ios.MenuButtonImagesForTest("icons"); !slices.Equal(got, want) {
		t.Errorf("the menu's images are\n%+v, want\n%+v", got, want)
	}
}

// glassMenuButton is a base.MenuButton whose look, menu and content a test changes.
type glassMenuButton struct {
	style    *core.Signal[*core.Style]
	disabled *core.Signal[bool]
	badge    *core.Signal[bool]
	shown    *core.Signal[bool]
}

func (g *glassMenuButton) setStyle(s core.Style) { g.style.Set(&s) }

func (g *glassMenuButton) start(t *testing.T, style core.Style) *nsgotest.App {
	if !ios.HasLiquidGlassForTest() {
		t.Skip("Liquid Glass requires iOS 26 or later")
	}
	item := func(label string) core.MenuItem { return core.MenuItem{Label: label, OnSelect: func() {}} }
	return nsgotest.Start(t, func(cx *core.Scope) core.Node {
		g.style = core.NewSignal(cx, &style)
		g.disabled, g.badge, g.shown = core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, true)
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(80)}, Children: []core.Node{
			core.Show{When: g.shown.Get, Then: func(*core.Scope) core.Node {
				return base.MenuButton{
					TestID: "more", Label: "More", StyleFunc: func() core.Style { return *g.style.Get() }, Disabled: g.disabled.Get,
					Items: func() []core.MenuItem { return []core.MenuItem{item("Name"), item("Date")} },
					Children: []core.Node{
						core.Text{Content: "More"},
						core.Show{When: g.badge.Get, Then: func(*core.Scope) core.Node {
							return core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(-4), Right: core.Pt(-4), Width: core.Pt(12), Height: core.Pt(12)}}
						}},
					},
				}
			}},
		}}
	})
}

func glassStyle(change ...func(*core.Style)) core.Style {
	s := core.Style{Width: core.Pt(120), Height: core.Pt(44), CornerRadius: 14, GlassEffect: core.GlassRegular}
	for _, f := range change {
		f(&s)
	}
	return s
}

// TestMenuButtonGlassHoldsItsContent checks that a glass base.MenuButton's glass is its button's, with the content in it, which UIKit morphs into the menu, that it follows the view's style and size, and that the view has its own glass and its content back once its menu, its glass or the room for its content goes.
func TestMenuButtonGlassHoldsItsContent(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV's menu button draws no glass")
	}
	var g glassMenuButton
	app := g.start(t, glassStyle())
	morphs := ios.MenuGlass{Button: true, Morphs: true, Radius: 14, Fits: true, TapsMenu: true}
	own := ios.MenuGlass{OwnGlass: true, Fits: true, Touches: true}
	check := func(step string, want ios.MenuGlass) {
		t.Helper()
		app.Settle()
		if got := ios.MenuGlassForTest("more"); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", step, got, want)
		}
	}
	with := func(g ios.MenuGlass, change func(*ios.MenuGlass)) ios.MenuGlass {
		change(&g)
		return g
	}
	check("mounted", morphs)

	app.Post(func() {
		g.setStyle(glassStyle(func(s *core.Style) {
			s.Width, s.Height, s.CornerRadius, s.GlassEffect, s.GlassInteractive = core.Pt(60), core.Pt(60), 30, core.GlassClear, true
		}))
	})
	check("resized, round and clear", with(morphs, func(g *ios.MenuGlass) { g.Radius, g.Clear = 30, true }))
	app.Post(func() {
		g.setStyle(glassStyle(func(s *core.Style) {
			s.Background, s.BorderWidth, s.BorderColor = core.RGB(0xffcc00), 2, core.RGB(0x880000)
		}))
	})
	check("inside a rim", with(morphs, func(g *ios.MenuGlass) { g.Radius, g.Border = 12, 2 }))
	app.Post(func() { g.setStyle(glassStyle(func(s *core.Style) { s.Overflow = core.Hidden })) })
	check("clipped in the glass", morphs)

	app.Post(func() { g.disabled.Set(true) })
	check("disabled", with(own, func(g *ios.MenuGlass) { g.Clips, g.Activates = true, true }))
	app.Post(func() { g.disabled.Set(false) })
	check("enabled again", morphs)

	app.Post(func() { g.badge.Set(true) })
	app.Post(func() { g.setStyle(glassStyle()) })
	reaches := with(own, func(g *ios.MenuGlass) { g.Button, g.TapsMenu = true, true })
	check("content reaching outside", reaches)
	app.Post(func() { g.badge.Set(false) })
	check("content inside again", morphs)

	app.Post(func() { g.setStyle(glassStyle(func(s *core.Style) { s.GlassEffect = core.GlassNone })) })
	check("without glass", with(reaches, func(g *ios.MenuGlass) { g.OwnGlass = false }))
	app.Post(func() { g.setStyle(glassStyle()) })
	check("with glass again", morphs)
}

// TestMenuButtonGlassOpensItsMenu checks that a glass base.MenuButton opens its menu on a tap, draws no border where its glass was while the menu shows and draws it again after, and that a view disabled or removed with its menu open leaves none.
func TestMenuButtonGlassOpensItsMenu(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	var g glassMenuButton
	app := g.start(t, glassStyle(func(s *core.Style) { s.BorderWidth, s.BorderColor = 2, core.RGB(0x880000) }))
	menu := func() bool { return slices.Contains(ios.ShownMenuLabelsForTest(), "Date") }
	open := func() {
		t.Helper()
		app.Press("id:more")
		app.WaitUntil(10*time.Second, menu)
	}
	open()
	if got := ios.MenuGlassForTest("more"); !got.Open || got.Border != 0 {
		t.Errorf("with its menu open: %+v, want no border", got)
	}
	ios.CloseMenuForTest("more")
	app.WaitUntil(10*time.Second, func() bool {
		got := ios.MenuGlassForTest("more")
		return !menu() && !got.Open && got.Border == 2
	})

	open()
	app.Post(func() { g.disabled.Set(true) })
	app.WaitUntil(10*time.Second, func() bool { return !menu() })
	if got := ios.MenuGlassForTest("more"); !got.OwnGlass || got.Button || got.Border != 2 {
		t.Errorf("disabled with its menu open: %+v, want its own glass and border", got)
	}
	app.Post(func() { g.disabled.Set(false) })
	app.Settle()

	open()
	app.Post(func() { g.shown.Set(false) })
	app.WaitUntil(10*time.Second, func() bool { return !menu() })
	app.Post(func() { g.shown.Set(true) })
	app.Settle()
	open()
}

// TestMenuButtonStaysOverContentClippedLater checks that a base.MenuButton without glass still takes taps once its content moves into a holder that clips it, made after the button.
func TestMenuButtonStaysOverContentClippedLater(t *testing.T) {
	var clip *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		clip = core.NewSignal(cx, false)
		return core.View{Style: core.Style{Padding: core.All(80)}, Children: []core.Node{
			base.MenuButton{
				TestID: "more", Label: "More",
				StyleFunc: func() core.Style {
					s := core.Style{Width: core.Pt(120), Height: core.Pt(44), Background: core.RGB(0xffffff), ShadowColor: core.RGB(0), ShadowRadius: 4}
					if clip.Get() {
						s.Overflow = core.Hidden
					}
					return s
				},
				Items:    func() []core.MenuItem { return []core.MenuItem{{Label: "Name", OnSelect: func() {}}} },
				Children: []core.Node{core.View{Style: core.Style{FlexGrow: 1}, OnPress: func(core.PressEvent) {}}},
			},
		}}
	})
	for _, on := range []bool{false, true} {
		app.Post(func() { clip.Set(on) })
		app.Settle()
		if g := ios.MenuGlassForTest("more"); !g.Button || !g.TapsMenu || g.Morphs {
			t.Errorf("clipped %v: %+v, want a clear button in front taking the tap", on, g)
		}
	}
}

// TestMenuButtonOpensFromHardwareKeyboard checks that Space and Return on a focused base.MenuButton open its UIMenu rather than hitting PopupMenuBelow and immediately calling OnClose.
func TestMenuButtonOpensFromHardwareKeyboard(t *testing.T) {
	var (
		mu  sync.Mutex
		log []string
		ref core.Ref
	)
	record := func(s string) {
		mu.Lock()
		log = append(log, s)
		mu.Unlock()
	}
	readLog := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(log)
	}
	item := func(label string) core.MenuItem {
		return core.MenuItem{Label: label, OnSelect: func() { record(label) }}
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(80)}, Children: []core.Node{
			base.MenuButton{
				Ref: &ref, TestID: "sort", Label: "Sort",
				Style: core.Style{Width: core.Pt(120), Height: core.Pt(44), Background: core.RGB(0xdddddd)},
				Items: func() []core.MenuItem {
					return []core.MenuItem{item("Name"), item("Date"), item("Size")}
				},
				OnClose:  func() { record("closed") },
				Children: []core.Node{core.Text{Content: "Sort"}},
			},
		}}
	})
	app.Post(func() { ref.Focus() })
	app.Settle()
	if !app.Find("id:sort").Focused {
		t.Fatal("MenuButton did not receive focus")
	}

	menuShown := func() bool { return slices.Contains(ios.ShownMenuLabelsForTest(), "Date") }

	// Space opens the UIMenu without prematurely firing OnClose.
	app.Key("space")
	app.WaitUntil(10*time.Second, menuShown)
	if got := readLog(); len(got) != 0 {
		t.Fatalf("after opening with Space, log = %q, want empty", got)
	}
	app.ClosePopup()
	app.WaitUntil(10*time.Second, func() bool {
		return !menuShown() && slices.Equal(readLog(), []string{"closed"})
	})

	// Return also opens the UIMenu, and choosing an item reports OnSelect before OnClose.
	app.Post(func() { ref.Focus() })
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:sort").Focused }) // a TV hands the focus back as the menu goes
	app.Key("enter")
	app.WaitUntil(10*time.Second, menuShown)
	app.ChoosePopup("Date")
	app.WaitUntil(10*time.Second, func() bool {
		return !menuShown() && slices.Equal(readLog(), []string{"closed", "Date", "closed"})
	})
}

// TestMenuButtonShowsActiveLookWhilePressed checks that the overlay UIButton forwards touch-down, touch-up, and touch-cancel control events (and real HID touches) to the view's press state so Style.Active renders and clears cleanly.
func TestMenuButtonShowsActiveLookWhilePressed(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	rest := core.RGB(0xeeeeee)
	active := core.RGB(0x112233)
	restDriver := driver.RGB(0xeeeeee)
	activeDriver := driver.RGB(0x112233)
	item := func(label string) core.MenuItem { return core.MenuItem{Label: label, OnSelect: func() {}} }
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(80)}, Children: []core.Node{
			base.MenuButton{
				TestID: "sort", Label: "Sort",
				Style: core.Style{
					Width: core.Pt(120), Height: core.Pt(44),
					Background: rest,
					Active:     &core.Style{Background: active},
				},
				Items:    func() []core.MenuItem { return []core.MenuItem{item("Name"), item("Date")} },
				Children: []core.Node{core.Text{Content: "Sort"}},
			},
		}}
	})
	waitBG := func(wantPressed bool, wantBG driver.Color) {
		t.Helper()
		app.WaitUntil(5*time.Second, func() bool {
			pressed, bg, ok := ios.MenuButtonPressStateForTest("sort")
			return ok && pressed == wantPressed && bg == wantBG
		})
	}
	waitBG(false, restDriver)

	// TouchDown sets Style.Active; TouchCancel, TouchUpInside, TouchUpOutside each clear it.
	for _, end := range []struct {
		name  string
		event uint
	}{
		{"TouchCancel", ios.ControlTouchCancelForTest},
		{"TouchUpInside", ios.ControlTouchUpInsideForTest},
		{"TouchUpOutside", ios.ControlTouchUpOutsideForTest},
	} {
		if !ios.SendMenuButtonControlEventForTest("sort", ios.ControlTouchDownForTest) {
			t.Fatalf("%s: failed to send TouchDown", end.name)
		}
		waitBG(true, activeDriver)
		if !ios.SendMenuButtonControlEventForTest("sort", end.event) {
			t.Fatalf("%s: failed to send %s", end.name, end.name)
		}
		waitBG(false, restDriver)
	}

	// Real HID touch down on the simulator applies Style.Active and clears it once released/menu dismissed.
	var sawActiveDuringTouch bool
	if !ios.TouchMenuButtonForTest("sort", func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			_, bg, ok := ios.MenuButtonPressStateForTest("sort")
			if ok && bg == activeDriver {
				sawActiveDuringTouch = true
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}) {
		t.Fatal("failed to send HID touch to MenuButton")
	}
	if !sawActiveDuringTouch {
		t.Error("real HID touch on MenuButton did not show Style.Active background")
	}
	ios.CloseMenuForTest("sort")
	waitBG(false, restDriver)
}

// TestMenuButtonReportsOnClose checks that dismissing a base.MenuButton's UIMenu without choosing, choosing an item, or disabling the button while open each report OnClose once (and after OnSelect when an item is chosen).
func TestMenuButtonReportsOnClose(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	var (
		mu       sync.Mutex
		log      []string
		disabled *core.Signal[bool]
	)
	record := func(s string) {
		mu.Lock()
		log = append(log, s)
		mu.Unlock()
	}
	readLog := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(log)
	}
	item := func(label string) core.MenuItem {
		return core.MenuItem{Label: label, OnSelect: func() { record(label) }}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		disabled = core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(80)}, Children: []core.Node{
			base.MenuButton{
				TestID: "sort", Label: "Sort", Disabled: disabled.Get,
				Style: core.Style{Width: core.Pt(120), Height: core.Pt(44), Background: core.RGB(0xdddddd)},
				Items: func() []core.MenuItem {
					return []core.MenuItem{item("Name"), item("Date")}
				},
				OnClose:  func() { record("closed") },
				Children: []core.Node{core.Text{Content: "Sort"}},
			},
		}}
	})
	menuShown := func() bool { return slices.Contains(ios.ShownMenuLabelsForTest(), "Date") }

	// Dismiss without choosing -> OnClose fires once.
	app.Press("id:sort")
	app.WaitUntil(10*time.Second, menuShown)
	if got := readLog(); len(got) != 0 {
		t.Fatalf("while open, log = %q, want empty", got)
	}
	app.ClosePopup()
	app.WaitUntil(10*time.Second, func() bool {
		return !menuShown() && slices.Equal(readLog(), []string{"closed"})
	})

	// Choose an item via real HID tap on UIKit's menu -> OnSelect runs before OnClose.
	app.Press("id:sort")
	app.WaitUntil(10*time.Second, menuShown)
	if !ios.TapShownMenuItemForTest("Date") {
		t.Fatal("failed to tap Date item in shown UIMenu")
	}
	app.WaitUntil(10*time.Second, func() bool {
		return !menuShown() && len(readLog()) >= 3
	})
	if got := readLog(); !slices.Equal(got, []string{"closed", "Date", "closed"}) {
		t.Fatalf("after tapping UIMenu item directly, log = %q, want [closed Date closed]", got)
	}

	// Choose an item via nsgotest ChoosePopup -> OnSelect runs before OnClose.
	app.Press("id:sort")
	app.WaitUntil(10*time.Second, menuShown)
	app.ChoosePopup("Name")
	app.WaitUntil(10*time.Second, func() bool {
		return !menuShown() && slices.Equal(readLog(), []string{"closed", "Date", "closed", "Name", "closed"})
	})

	// Disable while open -> menu closes and OnClose fires once.
	app.Press("id:sort")
	app.WaitUntil(10*time.Second, menuShown)
	app.Post(func() { disabled.Set(true) })
	app.WaitUntil(10*time.Second, func() bool {
		return !menuShown() && slices.Equal(readLog(), []string{"closed", "Date", "closed", "Name", "closed", "closed"})
	})
}
