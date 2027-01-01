package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestDefaultTextColorFollowsPalette(t *testing.T) {
	theme := DefaultTheme()
	theme.Light.Text, theme.Dark.Text = RGB(0x123456), RGB(0xfedcba)
	svg := MustParseSVG([]byte(`<svg viewBox="0 0 4 4"><rect width="4" height="4" fill="currentColor"/></svg>`))
	var app, side *Scope
	var explicit *Signal[Color]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		app = cx
		cx.SetTheme(theme)
		explicit = NewSignal(cx, RGB(0x345678))
		pair := func(prefix string) Node {
			return View{Style: Style{Direction: Row}, Children: []Node{
				Text{TestID: prefix + "text", Content: "text", Spans: []Span{{Content: "span"}}, Style: Style{Background: CurrentColor}},
				Icon{TestID: prefix + "icon", SVG: svg},
				Input{TestID: prefix + "input", Value: func() string { return "input" }},
			}}
		}
		return View{Children: []Node{
			pair("app-"),
			Func(func(cx *Scope) Node {
				side = cx
				cx.SetTheme(nil)
				cx.SetSubtreeAppearance(AppearanceLight)
				return pair("side-")
			}),
			View{StyleFunc: func() Style { return Style{Color: explicit.Get()} }, Children: []Node{pair("explicit-")}},
		}}
	})
	check := func(prefix string, want Color, batch *driver.MountBatch) {
		t.Helper()
		text, icon, input := h.find(prefix+"text"), h.find(prefix+"icon"), h.find(prefix+"input")
		if text.text.text.Style.Color != want || text.text.text.Spans[0].Style.Color != want || input.input.config.Style.Color != want {
			t.Errorf("%s text/span/input = %#x/%#x/%#x, want %#x", prefix, text.text.text.Style.Color, text.text.text.Spans[0].Style.Color, input.input.config.Style.Color, want)
		}
		if text.sent.viewStyle.Background != want {
			t.Errorf("%s currentColor background = %#x, want %#x", prefix, text.sent.viewStyle.Background, want)
		}
		if icon.icon.color.GetUntracked() != want {
			t.Errorf("%s icon color = %#x, want %#x", prefix, icon.icon.color.GetUntracked(), want)
		}
		if batch == nil {
			return
		}
		for _, item := range batch.Items {
			if item.Kind == driver.ItemCanvas && item.ID == icon.id {
				for _, op := range item.Drawing.Ops {
					if op.Kind == DrawFillColor && op.Color == want {
						return
					}
				}
			}
		}
		t.Errorf("%s icon did not send a drawing in %#x", prefix, want)
	}
	b := h.commit()
	check("app-", theme.Light.Text, b)
	check("side-", theme.Light.Text, b)
	check("explicit-", explicit.GetUntracked(), b)
	textID, iconID := h.find("app-text").id, h.find("app-icon").id

	h.tree.SetEnvironment(Environment{Dark: true})
	b = h.commit()
	check("app-", theme.Dark.Text, b)
	check("side-", theme.Light.Text, nil)
	check("explicit-", explicit.GetUntracked(), nil)

	app.SetAppearance(AppearanceLight)
	b = h.commit()
	check("app-", theme.Light.Text, b)
	app.SetAppearance(AppearanceSystem)
	h.commit()

	side.SetSubtreeAppearance(AppearanceDark)
	b = h.commit()
	check("side-", theme.Dark.Text, b)
	replacement := DefaultTheme()
	replacement.Dark.Text = RGB(0xeeddcc)
	app.SetTheme(replacement)
	b = h.commit()
	check("app-", replacement.Dark.Text, b)
	check("side-", replacement.Dark.Text, b)
	check("explicit-", explicit.GetUntracked(), nil)
	sideTheme := DefaultTheme()
	sideTheme.Dark.Text = RGB(0xddeeff)
	side.SetTheme(sideTheme)
	b = h.commit()
	check("side-", sideTheme.Dark.Text, b)
	check("app-", replacement.Dark.Text, nil)
	side.SetTheme(nil)
	b = h.commit()
	check("side-", replacement.Dark.Text, b)

	h.tree.SetTokens(Tokens{Values: map[string]string{"text": "#112233"}, Dark: map[string]string{"text": "#ccbbaa"}})
	b = h.commit()
	check("app-", RGB(0xccbbaa), b)
	check("side-", RGB(0xccbbaa), b)
	check("explicit-", explicit.GetUntracked(), nil)
	explicit.Set(Transparent)
	b = h.commit()
	check("explicit-", Transparent, b)
	explicit.Set(0)
	b = h.commit()
	check("explicit-", RGB(0xccbbaa), b)
	h.tree.SetTokens(Tokens{})
	b = h.commit()
	check("app-", replacement.Dark.Text, b)
	check("explicit-", replacement.Dark.Text, b)
	if h.find("app-text").id != textID || h.find("app-icon").id != iconID {
		t.Fatal("a palette change rebuilt the views")
	}
}

func TestDefaultTextColorBindingLifetime(t *testing.T) {
	var open *Signal[bool]
	var plainOwner, themedOwner *Scope
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{Children: []Node{
			Show{When: open.Get, Then: func(cx *Scope) Node {
				plainOwner = cx
				children := make([]Node, 64)
				for i := range children {
					children[i] = Text{Content: "text"}
				}
				return View{TestID: "plain", Children: children}
			}},
			Show{When: open.Get, Then: func(cx *Scope) Node {
				themedOwner = cx
				cx.SetTheme(nil)
				children := make([]Node, 64)
				for i := range children {
					children[i] = Text{Content: "text"}
				}
				return View{TestID: "themed", Children: children}
			}},
		}}
	})
	h.commit()
	if h.tree.textColors[plainOwner] != nil {
		t.Fatal("a scope without its own theme or appearance allocated a palette binding")
	}
	binding := h.tree.textColors[themedOwner]
	if binding == nil || len(binding.nodes) != 1 {
		t.Fatalf("themed subtree binding = %v, want 1 root node", binding)
	}
	open.Set(false)
	h.commit()
	if len(binding.nodes) != 0 || h.tree.textColors[themedOwner] != nil {
		t.Fatal("unmounted views or their owner retained the palette binding")
	}
	h.tree.SetAppearance(AppearanceDark)
	h.commit()
	open.Set(true)
	h.commit()
	if b := h.tree.textColors[themedOwner]; b == nil || b.color != DefaultTheme().Dark.Text {
		t.Fatal("remounted views did not bind the current appearance")
	}
	if got := h.find("plain").children[0].text.text.Style.Color; got != DefaultTheme().Dark.Text {
		t.Fatalf("plain branch text color = %#x, want %#x", got, DefaultTheme().Dark.Text)
	}
}

func TestThemeSubtrees(t *testing.T) {
	side := DefaultTheme()
	side.Light.Background, side.Dark.Background = RGB(0x111111), RGB(0x222222)
	var appBg, sideBg, lightBg Color
	var forced *Signal[Appearance]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		forced = NewSignal(cx, AppearanceDark)
		return View{TestID: "app", StyleFunc: func() Style { appBg = cx.Palette().Background; return Style{} },
			Children: []Node{Func(func(cx *Scope) Node {
				cx.SetTheme(side)
				return View{TestID: "side", StyleFunc: func() Style { sideBg = cx.Palette().Background; return Style{} },
					Children: []Node{Func(func(cx *Scope) Node {
						cx.SetSubtreeAppearance(forced.GetUntracked())
						cx.Effect(func() { cx.SetSubtreeAppearance(forced.Get()) })
						return View{TestID: "forced", StyleFunc: func() Style { lightBg = cx.Palette().Background; return Style{} }}
					})}}
			})}}
	})
	h.commit()
	def := DefaultTheme()
	if appBg != def.Light.Background || sideBg != RGB(0x111111) || lightBg != RGB(0x222222) {
		t.Fatalf("backgrounds = %v %v %v", appBg, sideBg, lightBg)
	}
	if a := h.find("forced").appearance; a != AppearanceDark {
		t.Fatalf("forced view's appearance = %v", a)
	}

	// The app turns dark; the forced subtree goes light when asked.
	h.tree.SetEnvironment(Environment{Dark: true})
	forced.Set(AppearanceLight)
	h.drain()
	b := h.commit()
	if appBg != def.Dark.Background || sideBg != RGB(0x222222) || lightBg != RGB(0x111111) {
		t.Fatalf("dark backgrounds = %v %v %v", appBg, sideBg, lightBg)
	}
	id := h.find("forced").id
	sent := false
	for _, it := range b.Items {
		if it.Kind == driver.ItemViewProps && it.ID == id {
			sent = it.ViewProps.Appearance == AppearanceLight
		}
	}
	if !sent || h.find("side").appearance != AppearanceSystem {
		t.Fatalf("props sent = %v, side = %v", sent, h.find("side").appearance)
	}
}

func TestThemeReadsStayInCXSubtree(t *testing.T) {
	theme := func(light, dark Color) *Theme {
		t := DefaultTheme()
		t.Light.Background, t.Light.Text = light, light
		t.Dark.Background, t.Dark.Text = dark, dark
		return t
	}
	appTheme := theme(RGB(0x101010), RGB(0x202020))
	windowTheme := theme(RGB(0x303030), RGB(0x404040))
	subTheme := theme(RGB(0x505050), RGB(0x606060))
	siblingTheme := theme(RGB(0x707070), RGB(0x808080))

	h := newHost(t, Size{Width: 100, Height: 100}, nil)
	app := h.root
	app.SetTheme(appTheme)
	app.SetSubtreeAppearance(AppearanceDark)
	window := app.Child()
	window.SetTheme(windowTheme)
	window.SetSubtreeAppearance(AppearanceLight)
	sub := window.Child()
	sub.SetTheme(subTheme)
	sub.SetSubtreeAppearance(AppearanceDark)
	sibling := app.Child()
	sibling.SetTheme(siblingTheme)
	sibling.SetSubtreeAppearance(AppearanceDark)

	check := func(scope, cx *Scope, want *Theme, wantDark bool, wantPalette Palette) {
		t.Helper()
		scope.Run(func() {
			if got := cx.Theme(); got != want {
				t.Errorf("Theme() = %p, want %p", got, want)
			}
			if got := cx.Dark(); got != wantDark {
				t.Errorf("Dark() = %v, want %v", got, wantDark)
			}
			if got := cx.Palette(); got.Background != wantPalette.Background || got.Text != wantPalette.Text {
				t.Errorf("Palette() = %#x/%#x, want %#x/%#x", got.Background, got.Text, wantPalette.Background, wantPalette.Text)
			}
			if got := cx.ResolveColor(ColorText); got != wantPalette.Text {
				t.Errorf("ResolveColor(ColorText) = %#x, want %#x", got, wantPalette.Text)
			}
		})
	}

	// The app scope owns code outside the window: the window still reads itself.
	check(app, window, windowTheme, false, windowTheme.Light)
	check(app, sub, subTheme, true, subTheme.Dark)
	// A sibling scope is outside the window too.
	check(sibling, window, windowTheme, false, windowTheme.Light)
	// Running under the window itself keeps its own theme.
	check(window, window, windowTheme, false, windowTheme.Light)
	// A running owner inside cx still wins, as when content built under a
	// descendant captures cx.
	check(sub, window, subTheme, true, subTheme.Dark)
	// An ancestor running owner is outside cx, so cx reads its own subtree.
	check(window, sub, subTheme, true, subTheme.Dark)
}

func TestParseTheme(t *testing.T) {
	th, err := ParseTheme([]byte("radius: 12\nlight:\n  accent: \"#112233\"\n  inset: \"#445566\"\ndark:\n  text: white\n"))
	if err != nil {
		t.Fatal(err)
	}
	if th.Radius != 12 || th.Light.Accent != RGB(0x112233) || th.Light.Colors["inset"] != RGB(0x445566) ||
		th.Dark.Text != RGB(0xffffff) || th.Dark.Accent != DefaultTheme().Dark.Accent {
		t.Fatalf("theme = %+v", th)
	}
	if _, err := ParseTheme([]byte(`{"light": {"accent": "nope"}}`)); err == nil {
		t.Fatal("a bad color parsed")
	}
}

// TestShadcnThemesNameTokens reads a shadcn/ui theme file, as NSH's apps
// name theirs, and classes name its colors.
func TestShadcnThemesNameTokens(t *testing.T) {
	th, err := ParseTheme([]byte(`{"cssVars": {
		"theme": {"radius": "12px", "brand-fill": "#c8f26d"},
		"light": {"brand": "#4f6e0c", "muted-foreground": "#5f636a", "ring": "var(--brand)",
			"brand-tint": "color-mix(in srgb, var(--brand) 10%, transparent)"},
		"dark": {"brand": "#c8f26d"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if th.Radius != 12 || th.Tokens["radius"] != "12px" {
		t.Errorf("radius %v, tokens %v", th.Radius, th.Tokens)
	}
	if c, _ := th.Light.Color("ring"); c != RGB(0x4f6e0c) {
		t.Errorf("light ring %#x", c)
	}
	if c, _ := th.Dark.Color("ring"); c != RGB(0xc8f26d) {
		t.Errorf("dark ring follows dark's brand: %#x", c)
	}
	if c, _ := th.Light.Color("brand-tint"); c != RGBA(0x4f6e0c, 0.1) {
		t.Errorf("brand-tint %#x", c)
	}
	env := classEnv{palette: &th.Light}
	s, _, _ := th.tailwind().parseFor("bg-brand text-muted-foreground/50 border-(--brand-fill)", th, hostColors{}).resolve(&env)
	if s.Background != RGB(0x4f6e0c) || s.Color != RGBA(0x5f636a, 0.5) || s.BorderColor != RGB(0xc8f26d) {
		t.Errorf("classes %#x %#x %#x", s.Background, s.Color, s.BorderColor)
	}
}

func TestThemeNumberTokensCalcMinMaxClampAndFontWeights(t *testing.T) {
	th, err := ParseTheme([]byte(`{ "cssVars": { "theme": {
		"radius": "0.625rem",
		"radius-sm": "calc(var(--radius) - 4px)",
		"radius-md": "calc(var(--radius) - 2px)",
		"radius-xs": "calc(max(var(--radius) - 12px, 0px))",
		"radius-floor": "clamp(0px, var(--radius) - 16px, 4px)",
		"radius-crossed": "clamp(10px, 6px, 4px)",
		"radius-min": "min(20px, var(--radius) + 2px, 14px)",
		"scale-active": "0.97",
		"scale-active-sm": "calc(min(max(1 - (1 - var(--scale-active)) / 0.3, 0.8), 1))",
		"text-sm": "13px",
		"text-sm--line-height": "calc(1.25 / 0.875)",
		"text-lg--line-height": "calc(20px / 16px)",
		"text-xl--line-height": "1.25rem",
		"mixed-len": "calc(4px + 1)",
		"font-sans": "Inter, sans-serif",
		"font-display": "Newsreader",
		"font-weight-medium": "500",
		"font-weight-bold": 700,
		"label-font-weight": "calc(var(--font-weight-medium) + 100)",
		"fallback-num": "var(--missing, calc(4px + 2px))"
	} } }`))
	if err != nil {
		t.Fatal(err)
	}
	if th.Radius != 10 {
		t.Errorf("Radius = %v, want 10", th.Radius)
	}
	if th.Sans != "Inter, sans-serif" || th.Tokens["font-display"] != "Newsreader" {
		t.Errorf("fonts = %q / %q", th.Sans, th.Tokens["font-display"])
	}
	checkNum := func(name string, wantVal float32, wantUnitless bool) {
		t.Helper()
		raw, ok := th.Tokens[name]
		if !ok {
			t.Fatalf("missing token %q", name)
		}
		n, ok := evalTokenNumber(raw, 16, th.tokenLookup(nil))
		if !ok {
			t.Fatalf("token %q = %q did not evaluate", name, raw)
		}
		diff := n.value - wantVal
		if diff < 0 {
			diff = -diff
		}
		if diff > 1e-4 || n.isUnitless() != wantUnitless {
			t.Errorf("token %q (%q) = (%v, unitless=%v), want (%v, unitless=%v)", name, raw, n.value, n.isUnitless(), wantVal, wantUnitless)
		}
	}
	checkNum("radius", 10, false)
	checkNum("radius-sm", 6, false)
	checkNum("radius-md", 8, false)
	checkNum("radius-xs", 0, false)
	checkNum("radius-floor", 0, false)
	checkNum("radius-crossed", 10, false) // CSS: min wins when bounds cross
	checkNum("radius-min", 12, false)
	checkNum("scale-active-sm", 0.9, true)
	checkNum("text-sm", 13, false)
	checkNum("text-sm--line-height", 1.25/0.875, true)
	checkNum("text-lg--line-height", 1.25, true) // length / length is unitless
	checkNum("text-xl--line-height", 20, false)
	checkNum("mixed-len", 5, false) // invalid CSS mix stays length
	checkNum("font-weight-medium", 500, true)
	checkNum("font-weight-bold", 700, true)
	checkNum("label-font-weight", 600, true)
	checkNum("fallback-num", 6, false)

	for _, bad := range []string{
		`{ "cssVars": { "theme": { "r": "min()" } } }`,
		`{ "cssVars": { "theme": { "r": "max(4px,)" } } }`,
		`{ "cssVars": { "theme": { "r": "min(4px 8px)" } } }`,
		`{ "cssVars": { "theme": { "r": "clamp(1px, 2px)" } } }`,
		`{ "cssVars": { "theme": { "r": "clamp(1px, 2px, 3px, 4px)" } } }`,
		`{ "cssVars": { "theme": { "r": "calc(10px / 0)" } } }`,
		`{ "cssVars": { "theme": { "r": "calc(10px+2px)" } } }`,
		`{ "cssVars": { "theme": { "r": "calc(10em + 2px)" } } }`,
		`{ "cssVars": { "theme": { "font-weight-bad": "bold" } } }`,
		`{ "cssVars": { "theme": { "a": "var(--b)", "b": "var(--a)" } } }`,
	} {
		if _, err := ParseTheme([]byte(bad)); err == nil {
			t.Errorf("expected error for %s", bad)
		}
	}
}

func TestThemeSyntaxGroupParsing(t *testing.T) {
	th, err := ParseTheme([]byte(`{ "cssVars": {
		"theme": {
			"font-weight-semibold": "600",
			"brand-kw": "#d73a49",
			"syntax": {
				"keyword": { "color": "var(--brand-kw)", "font_weight": "var(--font-weight-semibold)" },
				"comment": { "color": "#6a737d", "font_style": "italic" },
				"operator": { "color": "#005cc5" }
			}
		},
		"dark": {
			"syntax": {
				"keyword": { "color": "#ff7b72" },
				"comment": { "font_style": "normal" }
			}
		}
	} }`))
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := th.Light.Color("syntax-keyword"); c != RGB(0xd73a49) {
		t.Errorf("light syntax-keyword = %#x", c)
	}
	if c, _ := th.Dark.Color("syntax-keyword"); c != RGB(0xff7b72) {
		t.Errorf("dark syntax-keyword = %#x", c)
	}
	if th.Tokens["syntax-keyword-font-weight"] != "600" {
		t.Errorf("syntax-keyword-font-weight = %q", th.Tokens["syntax-keyword-font-weight"])
	}
	// Non-color style tokens: dark overrides theme.
	if th.Tokens["syntax-comment-italic"] != "0" {
		t.Errorf("syntax-comment-italic = %q, want 0", th.Tokens["syntax-comment-italic"])
	}
	// Syntax colors work as Tailwind classes too.
	env := classEnv{palette: &th.Light, theme: th, tw: th.tailwind()}
	s, _, _ := th.tailwind().parseFor("text-syntax-keyword text-syntax-operator", th, hostColors{}).resolve(&env)
	if s.Color != RGB(0x005cc5) {
		t.Errorf("text-syntax-operator = %#x", s.Color)
	}

	// YAML syntax group works as well.
	yth, err := ParseTheme([]byte("light:\n  syntax:\n    keyword:\n      color: \"#112233\"\n      font_weight: 700\ndark:\n  syntax:\n    keyword:\n      color: \"#aabbcc\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := yth.Light.Color("syntax-keyword"); c != RGB(0x112233) {
		t.Errorf("yaml light syntax-keyword = %#x", c)
	}
	if c, _ := yth.Dark.Color("syntax-keyword"); c != RGB(0xaabbcc) {
		t.Errorf("yaml dark syntax-keyword = %#x", c)
	}
	if yth.Tokens["syntax-keyword-font-weight"] != "700" {
		t.Errorf("yaml syntax-keyword-font-weight = %q", yth.Tokens["syntax-keyword-font-weight"])
	}

	for _, bad := range []string{
		`{ "cssVars": { "light": { "syntax": { "tag": { "color": "red" } } } } }`,
		`{ "cssVars": { "light": { "syntax": { "string": { "color": "red", "font_style": "oblique" } } } } }`,
		`{ "cssVars": { "light": { "syntax": { "string": { "font_weight": 0 } } } } }`,
		`{ "cssVars": { "light": { "syntax": { "string": { "unknown": "x" } } } } }`,
		`{ "cssVars": { "light": { "syntax": { "string": { "color": "not-a-color" } } } } }`,
	} {
		if _, err := ParseTheme([]byte(bad)); err == nil {
			t.Errorf("expected error for %s", bad)
		}
	}
}

func TestDefaultThemeReturnsIndependentCopy(t *testing.T) {
	a := DefaultTheme()
	b := DefaultTheme()
	if a == b {
		t.Fatal("DefaultTheme returned aliased *Theme pointers")
	}
	origAccent := b.Light.Accent
	origInfo, ok := b.Light.Color("info")
	if !ok {
		t.Fatal("DefaultTheme missing light info role")
	}
	origPrimary, ok := b.Dark.Color("primary")
	if !ok {
		t.Fatal("DefaultTheme missing dark primary shadcn role")
	}

	a.Radius = 99
	a.Light.Accent = RGB(0x123456)
	a.Light.SetColor("info", RGB(0xabcdef))
	a.Light.SetColor("custom-only-on-a", RGB(0x112233))
	a.Dark.SetColor("primary", RGB(0x654321))

	c := DefaultTheme()
	if c.Radius != 8 || c.Light.Accent != origAccent {
		t.Fatalf("mutating one DefaultTheme affected another: radius=%v accent=%#x", c.Radius, c.Light.Accent)
	}
	if got, _ := c.Light.Color("info"); got != origInfo {
		t.Fatalf("light info mutated: got %#x, want %#x", got, origInfo)
	}
	if _, exists := c.Light.Color("custom-only-on-a"); exists {
		t.Fatal("custom color leaked across DefaultTheme calls")
	}
	if got, _ := c.Dark.Color("primary"); got != origPrimary {
		t.Fatalf("dark primary mutated: got %#x, want %#x", got, origPrimary)
	}
}

func BenchmarkDefaultTheme(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = DefaultTheme()
	}
}
