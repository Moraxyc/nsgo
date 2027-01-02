package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// languageKey keeps the language chosen in the gallery's settings;
// without it the gallery follows the system's.
const languageKey = "language"

// rememberLanguage shows the language chosen last time.
func rememberLanguage(cx *core.Scope, g *gallery) {
	if lang, ok := cx.Storage().GetItem(languageKey); ok && lang != "" {
		g.language.Set(lang)
		cx.SetLocale(lang)
	}
}

// setLanguage shows lang, "" the system's, and keeps the choice.
func (g *gallery) setLanguage(cx *core.Scope, lang string) {
	g.language.Set(lang)
	cx.SetLocale(lang)
	if lang == "" {
		cx.Storage().RemoveItem(languageKey)
	} else {
		cx.Storage().SetItem(languageKey, lang)
	}
}

// languageName is lang named in itself, "" the system's choice in the
// language shown.
func languageName(cx *core.Scope, lang string) string {
	if lang == "" {
		return locales.LanguageSystem(cx)
	}
	return locales.In(lang).LanguageName()
}

// languageSelect chooses the language the gallery shows: the system's or
// one of its catalogs', each named in itself. Its button shows the choice;
// base's components follow it.
func (g *gallery) languageSelect(cx *core.Scope) ui.Menu {
	item := func(lang string) core.Node {
		return ui.MenuItem{Text: languageName(cx, lang), Checked: func() bool { return g.language.Get() == lang }, OnSelect: func() { g.setLanguage(cx, lang) }}
	}
	items := []core.Node{item(""), ui.MenuSeparator{}}
	for _, lang := range locales.Catalog.Languages() {
		items = append(items, item(lang))
	}
	name := core.Text{ContentFunc: func() string { return languageName(cx, g.language.Get()) }, MaxLines: 1, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightMedium, Color: core.ColorText}}
	return ui.Menu{Align: core.AlignEnd, Label: locales.Language(cx), TestID: "language",
		Face: core.HStack(
			core.Style{Gap: 6, Height: core.Pt(32), MinWidth: core.Pt(140), Padding: core.Symmetric(0, 10), CornerRadius: 8, BorderWidth: 1, BorderColor: core.ColorBorder, Background: ui.ColorRaised, Hover: &core.Style{Background: core.ColorSurfaceHover}, Active: &core.Style{Background: core.ColorSurfacePressed}},
			core.VStack(core.Style{FlexGrow: 1, MinWidth: core.Pt(0)}, name),
			core.Icon{SVGFunc: lucide.ChevronDown, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: ui.ColorFaint}},
		),
		Children: items}
}
