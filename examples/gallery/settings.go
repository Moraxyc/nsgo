package main

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// settingsKey opens the settings.
const settingsKey = "mod+,"

// settingsButton opens the gallery's settings, at the start of the
// sidebar's footer.
func (g *gallery) settingsButton(cx *core.Scope) core.Node {
	return ui.IconButton{Icon: lucide.Settings, Label: locales.Settings(cx), Size: 30, TestID: "settings",
		OnPress: g.showSettings}
}

// showSettings opens the settings: the wide layout's dialog, or the narrow
// layout's tab.
func (g *gallery) showSettings() {
	if g.desktop() {
		g.settingsOpen.Set(true)
		return
	}
	g.tab.Set(settingsTab())
	g.nav.SetRoutes(route{})
}

// settingsCategories are the gallery's settings.
func (g *gallery) settingsCategories(cx *core.Scope) []ui.SettingsCategory {
	categories := []ui.SettingsCategory{{ID: "general", Title: locales.SettingsGeneral(cx), Icon: lucide.Settings,
		Groups: []ui.SettingsGroup{{ID: "general", Items: []ui.SettingsItem{{
			ID: "app-info", Title: locales.SettingsAppInfo(cx), Description: locales.SettingsAppInfoDetail(cx),
			Keywords: []string{"app", "version", "build", "development"}, Control: appInfoControl(cx),
		}, {
			ID: "language", Title: locales.Language(cx), Description: locales.SettingsLanguageDetail(cx),
			Keywords: append([]string{"language", languageName(cx, "")}, languageNames()...),
			Control:  g.languageSelect(cx),
		}, {
			ID: "theme", Title: locales.Theme(cx), Description: locales.SettingsThemeDetail(cx),
			Keywords: []string{"theme", "appearance", "dark", "light", locales.ThemeSystem(cx), locales.ThemeLight(cx), locales.ThemeDark(cx)},
			Control:  themeSelect(cx),
		}, {
			ID: "colors", Title: locales.ColorTheme(cx), Description: locales.SettingsColorThemeDetail(cx),
			Keywords: []string{"color", "palette", locales.ColorThemeDefault(cx), locales.ColorThemeWarmDusk(cx)},
			Control:  g.colorThemeSelect(cx),
		}}}}}}
	if runtime.GOOS == "ios" {
		return categories
	}
	return append(categories, ui.SettingsCategory{ID: "help", Title: locales.SettingsHelp(cx), Icon: lucide.CircleQuestionMark,
		Groups: []ui.SettingsGroup{{ID: "stats", Title: locales.SettingsStats(cx), Items: []ui.SettingsItem{{
			ID: "send", Title: locales.SettingsStatsSend(cx), Description: locales.SettingsStatsDetail(cx),
			Keywords: []string{"statistics", "analytics", "privacy", "telemetry", locales.SettingsStats(cx)},
			Control:  statsSwitch(cx),
		}}}}})
}

func appInfoControl(cx *core.Scope) core.Node {
	info := core.App()
	return core.Text{Content: locales.SettingsAppInfoValue(cx, info.Version, info.Build, strconv.FormatBool(info.Development)), MaxLines: 2}
}

// statsSwitch turns the usage statistics on or off.
func statsSwitch(cx *core.Scope) core.Node {
	on := core.NewSignal(cx, statsOn(cx))
	return ui.Switch{Checked: on.Get, OnChange: func(v bool) { on.Set(v); setStatsOn(cx, v) },
		Label: locales.SettingsStatsSend(cx), TestID: "usage-statistics"}
}

// settingsDialog is the gallery's settings in a dialog over the desktop
// layout.
func (g *gallery) settingsDialog(cx *core.Scope) core.Node {
	return ui.SettingsDialog{Open: g.settingsOpen.Get, OnOpenChange: func(open bool, _ base.Reason) { g.settingsOpen.Set(open) },
		Label: locales.Settings(cx), TestID: "settings-dialog",
		Content: func(narrow func() bool) core.Node {
			return ui.Settings{Categories: g.settingsCategories(cx), Category: g.settingsCategory, Query: g.settingsQuery,
				Narrow: narrow, TestID: "settings-surface",
				Title: locales.Settings(cx), SearchLabel: locales.SettingsSearch(cx), SearchPlaceholder: locales.SettingsSearchPlaceholder(cx),
				ResultsTitle: locales.SettingsResults(cx), EmptyText: locales.SettingsEmpty(cx),
				OnClose: func() { g.settingsOpen.Set(false) }, CloseLabel: locales.SettingsClose(cx)}
		}}
}

// settingsPage keeps each phone preference and its current value in one touch target. The desktop dialog keeps its searchable descriptions.
func (g *gallery) settingsPage(cx *core.Scope) core.Node {
	language := ui.Select[string]{TestID: "language", Label: locales.Language(cx), Value: g.language.Get,
		OnChange: func(lang string) { g.setLanguage(cx, lang) }}
	for _, lang := range append([]string{""}, locales.Catalog.Languages()...) {
		language.Options = append(language.Options, ui.Option[string]{Value: lang, Label: languageName(cx, lang)})
	}
	divider := func() core.Node {
		return core.View{Style: core.Style{Height: core.Pt(1), Margin: core.Edges{Left: 58}, Background: ui.ColorLine}}
	}
	group := core.Style{CornerRadius: 18, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden, Background: core.ColorSurface, BorderWidth: 1, BorderColor: ui.ColorLine}
	general := core.VStack(group,
		core.View{TestID: "settings-general-language", Children: []core.Node{preferenceMenu(cx, language, lucide.Languages, core.RGB(0x1478dc))}},
		divider(), preferenceMenu(cx, g.colorThemeSelect(cx), lucide.Palette, core.RGB(0x008678)))
	tr := locales.For(cx)
	recent := core.View{TestID: "settings-recent", Role: core.RoleButton, Label: tr.ListsRecent(), OnPress: func(core.PressEvent) { g.tab.Set(recentTab()) },
		Children: []core.Node{preferenceRow(tr.ListsRecent(), lucide.Clock3, core.RGB(0xbf6309), core.HStack(core.Style{Gap: 7, AlignItems: core.AlignCenter},
			core.Text{ContentFunc: func() string {
				if names := g.recent.Get(); names != "" {
					return strconv.Itoa(strings.Count(names, "\n") + 1)
				}
				return "0"
			}, Style: core.Style{FontSize: 15, Color: catalogSecondary}},
			core.Icon{SVGFunc: lucide.ChevronRight, Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: catalogSecondary}}))}}
	var activity core.Node
	if runtime.GOOS == "ios" {
		clear := core.Dynamic(func(*core.Scope) core.Node {
			if g.recent.Get() == "" {
				return core.Group{}
			}
			return core.VStack(core.Style{}, divider(), core.View{TestID: "settings-clear-recent", Role: core.RoleButton, Label: tr.MenusClearRecent(), OnPress: func(core.PressEvent) { g.clearRecent() }, Children: []core.Node{preferenceRow(tr.MenusClearRecent(), lucide.Trash, core.RGB(0xc54936), core.Group{})}})
		})
		activity = core.VStack(group, recent, clear)
	} else {
		activity = core.VStack(core.Style{Gap: 8},
			core.VStack(group, recent, divider(), preferenceRow(tr.SettingsStatsSend(), lucide.ChartNoAxesColumn, core.RGB(0x3673c4), statsSwitch(cx))),
			core.Text{Content: tr.SettingsStatsDetail(), Style: core.Style{Margin: core.Symmetric(0, 14), FontSize: 13, LineHeight: 18, Color: catalogSecondary}})
	}
	link := func(id, label, url string, icon func() *core.SVG, color core.Color) core.Node {
		return core.View{TestID: id, Role: core.RoleLink, Label: label, OnPress: func(core.PressEvent) { cx.OpenURL(url, nil) },
			Children: []core.Node{preferenceRow(label, icon, color, core.Icon{SVGFunc: lucide.ExternalLink, Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: catalogSecondary}})}}
	}
	links := core.VStack(group,
		link("settings-docs", tr.LibReadDocs(), docsHome(cx), lucide.BookOpen, core.RGB(0x008678)),
		divider(), link("settings-source", "GitHub", sourceURL, lucide.CodeXml, core.RGB(0x414b58)))
	info := core.App()
	version := info.Version
	if info.Build != "" && info.Build != info.Version {
		version += " (" + info.Build + ")"
	}
	footer := core.HStack(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 7, Margin: core.Edges{Top: 4}},
		core.Image{Source: core.ImageSource{Data: logoPNG}, ElementsHidden: true, Style: core.Style{Width: core.Pt(20), Height: core.Pt(20)}},
		core.Text{Content: strings.TrimSpace("NSGo Gallery " + version), Style: core.Style{FontSize: 13, Color: catalogSecondary}})
	return catalogScroll(cx, "settings-surface", []core.Node{appearancePreviews(cx), general, activity, links, footer})
}

// Previews use both palettes of the current theme. System splits the sample down the middle.
func appearancePreviews(cx *core.Scope) core.Node {
	field := themeSelect(cx)
	group := base.RadioGroup{TestID: field.TestID, Label: field.Label, Style: core.Style{Direction: core.Row, Gap: 10}}
	for i, option := range field.Options {
		checked := func() bool { return field.Value() == option.Value }
		// Update paint in place so the focused radio and its contents survive appearance changes.
		paint := func(width float32, color func(core.Palette) core.Color) []core.Gradient {
			theme := cx.Theme()
			a, b := color(theme.Light), color(theme.Dark)
			switch option.Value {
			case core.AppearanceLight:
				b = a
			case core.AppearanceDark:
				a = b
			}
			g := core.LinearGradient(90, a, a, b, b)
			mid := core.Pct(min(50*100/width, 100))
			g.Stops[1].At, g.Stops[2].At = mid, mid
			return []core.Gradient{g}
		}
		line := func(width float32, h core.Points, color func(core.Palette) core.Color) core.Node {
			return core.View{Style: core.Style{Width: core.Pct(width), Height: core.Pt(h), CornerRadius: 4},
				StyleFunc: func() core.Style { return core.Style{Gradients: paint(width, color)} }}
		}
		muted := func(p core.Palette) core.Color { return p.Text.Faded(0.37) }
		mark := core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(6), Right: core.Pt(6), Width: core.Pt(19), Height: core.Pt(19), CornerRadius: 10, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Background: core.ColorAccent},
			StyleFunc: func() core.Style {
				if checked() {
					return core.Style{}
				}
				return core.Style{Opacity: core.Alpha(0)}
			},
			Children: []core.Node{core.Icon{SVGFunc: lucide.Check, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: core.ColorAccentText}}}}
		sample := core.View{Style: core.Style{Gap: 7, Padding: core.Symmetric(13, 11), BorderWidth: 2, CornerRadius: 15, BorderCurve: core.BorderCurveContinuous},
			StyleFunc: func() core.Style {
				border := core.ColorBorder
				if checked() {
					border = core.ColorAccent
				}
				return core.Style{BorderColor: border, Gradients: paint(100, func(p core.Palette) core.Color { return p.Surface })}
			},
			Children: []core.Node{
				line(43, 8, func(p core.Palette) core.Color { return p.Text }), line(100, 5, muted),
				line(76, 5, muted), line(100, 10, func(p core.Palette) core.Color { return p.Accent }), mark,
			}}
		label := core.Text{Content: option.Label, Style: core.Style{TextAlign: core.TextAlignCenter, FontSize: 14, FontWeight: core.FontWeightMedium}, StyleFunc: func() core.Style {
			if checked() {
				return core.Style{Color: core.ColorAccent}
			}
			return core.Style{Color: core.ColorText}
		}}
		preview := core.VStack(core.Style{Gap: 7}, sample, label)
		group.Children = append(group.Children, base.Radio{TestID: "theme-" + strconv.Itoa(i), Label: option.Label, Checked: checked, OnChange: func(bool) { field.OnChange(option.Value) },
			Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)}, Children: []core.Node{preview}})
	}
	return group
}

func preferenceRow(label string, icon func() *core.SVG, tint core.Color, control core.Node) core.Node {
	return core.HStack(core.Style{AlignItems: core.AlignCenter, MinHeight: core.Pt(58), Gap: 12, Padding: core.Symmetric(12, 14), Active: &core.Style{Background: core.ColorSurfacePressed}},
		core.VStack(core.Style{Width: core.Pt(32), Height: core.Pt(32), CornerRadius: 10, BorderCurve: core.BorderCurveContinuous, Background: tint, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			core.Icon{SVGFunc: icon, Style: core.Style{Width: core.Pt(19), Height: core.Pt(19), Color: ui.White(1)}}),
		core.Text{Content: label, Style: core.Style{FontSize: 16, FontWeight: core.FontWeightMedium, Color: core.ColorText, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}},
		control)
}

func preferenceValue(current func() string) core.Node {
	return core.HStack(core.Style{Gap: 5, AlignItems: core.AlignCenter, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
		core.Text{ContentFunc: current, MaxLines: 1, Style: core.Style{FontSize: 15, Color: catalogSecondary, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}},
		core.Icon{SVGFunc: lucide.ChevronsUpDown, Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: catalogSecondary}})
}

// The phone and desktop share the choices, persistence and option identifiers.
func preferenceMenu(cx *core.Scope, field ui.Select[string], icon func() *core.SVG, tint core.Color) core.Node {
	current := func() string {
		value := field.Value()
		for _, option := range field.Options {
			if value == option.Value {
				return option.Label
			}
		}
		return ""
	}
	label := func() string { return field.Label + ", " + current() }
	face := preferenceRow(field.Label, icon, tint, preferenceValue(current))
	if core.SystemButtonAvailable(cx) || cx.Env().OS() == core.OSAndroid && !cx.Env().Simulated() {
		return base.MenuButton{TestID: field.TestID, LabelFunc: label, Children: []core.Node{face}, Items: func() []core.MenuItem {
			value := field.Value()
			items := make([]core.MenuItem, 0, len(field.Options))
			for _, option := range field.Options {
				items = append(items, core.MenuItem{Label: option.Label, Checkable: true, Radio: true, Checked: value == option.Value,
					OnSelect: func() { field.OnChange(option.Value) }})
			}
			return items
		}}
	}
	menu := ui.Menu{TestID: field.TestID, Align: core.AlignEnd, LabelFunc: label, Face: face}
	for i, option := range field.Options {
		menu.Children = append(menu.Children, ui.MenuItem{TestID: field.TestID + "-" + strconv.Itoa(i), Text: option.Label,
			Checked: func() bool { return field.Value() == option.Value }, OnSelect: func() { field.OnChange(option.Value) }})
	}
	return menu
}

// themeKey keeps the appearance chosen in the settings or the sidebar's
// theme menu; without it the gallery follows the system's.
const themeKey = "theme"

// rememberAppearance shows the appearance chosen last time.
func rememberAppearance(cx *core.Scope) {
	switch theme, _ := cx.Storage().GetItem(themeKey); theme {
	case "light":
		cx.SetAppearance(core.AppearanceLight)
	case "dark":
		cx.SetAppearance(core.AppearanceDark)
	}
}

// setAppearance shows a, core.AppearanceSystem the system's, and keeps the
// choice.
func setAppearance(cx *core.Scope, a core.Appearance) {
	cx.SetAppearance(a)
	switch a {
	case core.AppearanceLight:
		cx.Storage().SetItem(themeKey, "light")
	case core.AppearanceDark:
		cx.Storage().SetItem(themeKey, "dark")
	default:
		cx.Storage().RemoveItem(themeKey)
	}
}

// themeSelect chooses the appearance: the system's, light or dark.
func themeSelect(cx *core.Scope) ui.Select[core.Appearance] {
	return ui.Select[core.Appearance]{Options: []ui.Option[core.Appearance]{
		{Value: core.AppearanceSystem, Label: locales.ThemeSystem(cx)},
		{Value: core.AppearanceLight, Label: locales.ThemeLight(cx)},
		{Value: core.AppearanceDark, Label: locales.ThemeDark(cx)},
	}, Value: cx.Env().Appearance, OnChange: func(a core.Appearance) { setAppearance(cx, a) },
		Label: locales.Theme(cx), TestID: "theme", Style: core.Style{Width: core.Pt(140)}}
}

// colorThemeKey keeps the built-in theme chosen in the settings; without
// it the gallery shows the default.
const colorThemeKey = "colorTheme"

// warmDusk is colorThemeKey's value for ui.WarmDuskTheme.
const warmDusk = "warmDusk"

// showTheme gives cx the built-in theme named.
func showTheme(cx *core.Scope, name string) {
	theme := core.DefaultTheme()
	if name == warmDusk {
		theme = ui.WarmDuskTheme()
	}
	for _, palette := range []*core.Palette{&theme.Light, &theme.Dark} {
		palette.SetColor("catalogSecondary", palette.Text.Faded(0.76))
		if cx.Env().OS() == core.OSAndroid {
			palette.SetColor("tabBarBackground", palette.Surface)
			palette.SetColor("tabBarIdle", palette.Text.Faded(0.76))
		}
	}
	cx.SetTheme(theme)
}

// rememberTheme shows the built-in theme chosen last time.
func rememberTheme(cx *core.Scope) {
	name, _ := cx.Storage().GetItem(colorThemeKey)
	showTheme(cx, name)
}

// colorThemeSelect chooses the built-in theme.
func (g *gallery) colorThemeSelect(cx *core.Scope) ui.Select[string] {
	name, _ := cx.Storage().GetItem(colorThemeKey)
	value := core.NewSignal(cx, name)
	return ui.Select[string]{Options: []ui.Option[string]{
		{Value: "", Label: locales.ColorThemeDefault(cx)},
		{Value: warmDusk, Label: locales.ColorThemeWarmDusk(cx)},
	}, Value: value.Get, OnChange: func(name string) {
		value.Set(name)
		showTheme(g.root, name)
		if name == "" {
			cx.Storage().RemoveItem(colorThemeKey)
		} else {
			cx.Storage().SetItem(colorThemeKey, name)
		}
	}, Label: locales.ColorTheme(cx), TestID: "color-theme", Style: core.Style{Width: core.Pt(140)}}
}

// languageNames are the catalogs' languages named in themselves, for the
// language row's search.
func languageNames() []string {
	var names []string
	for _, lang := range locales.Catalog.Languages() {
		names = append(names, locales.In(lang).LanguageName())
	}
	return names
}
