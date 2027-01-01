package ui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

var settingsCatalog = []SettingsCategory{
	{ID: "general", Title: "General", Icon: lucide.Settings, Groups: []SettingsGroup{
		{Title: "Startup", Items: []SettingsItem{
			{ID: "login", Title: "Open at login"},
			{ID: "restore", Title: "Restore windows", Description: "Reopen what was open"},
		}},
	}},
	{ID: "appearance", Title: "Appearance", Icon: lucide.Sun, Groups: []SettingsGroup{
		{Items: []SettingsItem{{ID: "theme", Title: "Theme", Keywords: []string{"dark", "light"}}}},
		{Title: "Text", Items: []SettingsItem{{ID: "font", Title: "Font size"}}},
	}},
}

// TestSearchSettings needs every term somewhere in an item or its titles.
func TestSearchSettings(t *testing.T) {
	cases := map[string][]SettingsResult{
		"":                {{0, 0, 0}, {0, 0, 1}, {1, 0, 0}, {1, 1, 0}},
		"DARK":            {{1, 0, 0}},
		"startup reopen":  {{0, 0, 1}},
		"appearance text": {{1, 1, 0}},
		"nothing":         nil,
	}
	for q, want := range cases {
		if got := SearchSettings(settingsCatalog, q); !slices.Equal(got, want) {
			t.Errorf("SearchSettings(%q) = %v, want %v", q, got, want)
		}
	}
}

// TestSettings shows the selected category's rows, the rows a query
// finds across categories, and a category again once one is chosen.
func TestSettings(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var query *core.Signal[string]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			query = core.NewSignal(cx, "")
			narrow := e.Idiom != core.IdiomDesktop
			return core.View{Style: core.Style{Height: core.Pt(600)}, Children: []core.Node{
				Settings{TestID: "settings", Categories: settingsCatalog, Query: query, Narrow: func() bool { return narrow },
					Title: "Settings", SearchLabel: "Search settings", ResultsTitle: "Results", EmptyText: "No settings found"}}}
		})
		app.Find("settings-general-login")
		if app.Exists("settings-appearance-theme") || !app.Find("settings-nav-general").Props.Selected {
			t.Fatal("the first category is not the one shown")
		}
		app.Press("settings-nav-appearance")
		app.Find("settings-appearance-font")
		app.Type("settings-search", "o")
		for _, id := range []string{"general-login", "general-restore", "appearance-font"} {
			app.Find("settings-" + id)
		}
		app.Type("settings-search", "pen at log")
		if !app.Exists("settings-general-login") || app.Exists("settings-general-restore") {
			t.Fatal("the search shows other than the row it finds")
		}
		app.Type("settings-search", "zz")
		app.Find("No settings found")
		app.Press("settings-nav-general")
		if query.Get() != "" || !app.Exists("settings-general-restore") {
			t.Fatal("choosing a category kept the search")
		}
	})
}

// TestSettingsHideHeading leaves the title to the host's header.
func TestSettingsHideHeading(t *testing.T) {
	app, _ := shell(t, desktopEnv, func(cx *core.Scope) core.Node {
		return Settings{Categories: settingsCatalog, Title: "Preferences", HideHeading: true, HideSearch: true, HideSidebar: true}
	})
	app.Find("Open at login")
	if app.Exists("Preferences") {
		t.Fatal("the heading shows")
	}
}

// TestSettingsDimmed fades a category's icon and title in the navigation
// while it is dimmed, still choosable.
func TestSettingsDimmed(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var off *core.Signal[bool]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			off = core.NewSignal(cx, true)
			categories := slices.Clone(settingsCatalog)
			categories[1].Dimmed = off.Get
			narrow := e.Idiom != core.IdiomDesktop
			return core.View{Style: core.Style{Height: core.Pt(600)}, Children: []core.Node{
				Settings{Categories: categories, Narrow: func() bool { return narrow }, Title: "Settings", HideSearch: true}}}
		})
		faded := func(id string) bool {
			parts := app.Find("settings-nav-" + id).Children
			return len(parts) == 2 && parts[0].Style.Opacity < 1 && parts[1].Style.Opacity < 1
		}
		if !faded("appearance") || faded("general") {
			t.Fatal("only the dimmed category is faded")
		}
		app.Press("settings-nav-appearance")
		app.Find("settings-appearance-font")
		app.Post(func() { off.Set(false) })
		app.Settle()
		if faded("appearance") {
			t.Fatal("the category stays faded once it is not dimmed")
		}
	})
}

// TestSettingsTitleFuncUpdatesInPlace updates group and category titles
// without rebuilding the categories or losing input focus, and keeps
// search matching them.
func TestSettingsTitleFuncUpdatesInPlace(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var categoryTitle, groupTitle, actionTitle, draft *core.Signal[string]
		builds := 0
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			builds++
			categoryTitle = core.NewSignal(cx, "Providers")
			groupTitle = core.NewSignal(cx, "Models · 10/11 enabled")
			actionTitle = core.NewSignal(cx, "Keys · 2 active")
			draft = core.NewSignal(cx, "")
			narrow := e.Idiom != core.IdiomDesktop
			categories := []SettingsCategory{
				{
					ID:        "providers",
					TitleFunc: categoryTitle.Get,
					Icon:      lucide.Settings,
					Groups: []SettingsGroup{
						{
							ID:        "models",
							TitleFunc: groupTitle.Get,
							Items: []SettingsItem{{
								ID:    "filter",
								Title: "Filter",
								Control: base.Input{
									Value:    draft.Get,
									OnChange: draft.Set,
									Label:    "Model filter",
									TestID:   "model-filter",
								},
							}},
						},
						{
							ID:        "keys",
							TitleFunc: actionTitle.Get,
							Actions:   []core.Node{Button{Text: "Add", TestID: "add-key", OnPress: func() {}}},
							Items:     []SettingsItem{{ID: "primary", Title: "Primary key"}},
						},
					},
				},
			}
			return core.View{Style: core.Style{Height: core.Pt(600)}, Children: []core.Node{
				Settings{
					Categories:   categories,
					Narrow:       func() bool { return narrow },
					Title:        "Settings",
					SearchLabel:  "Search settings",
					ResultsTitle: "Results",
					EmptyText:    "No settings found",
				},
			}}
		})

		app.Find("text:Models · 10/11 enabled")
		app.Find("text:Keys · 2 active")
		groupHeading := app.Find("text:Models · 10/11 enabled")
		actionHeading := app.Find("text:Keys · 2 active")
		navBefore := app.Find("settings-nav-providers")
		if navBefore.Props.Label != "Providers" {
			t.Fatalf("nav label = %q, want %q", navBefore.Props.Label, "Providers")
		}

		app.Focus("model-filter")
		app.Type("model-filter", "gpt")
		inputBefore := app.Find("model-filter")

		app.Post(func() {
			categoryTitle.Set("AI Providers")
			groupTitle.Set("Models · 9/11 enabled")
			actionTitle.Set("Keys · 3 active")
		})
		app.Settle()

		if builds != 1 {
			t.Fatalf("categories rebuilt %d times, want 1", builds)
		}
		inputAfter := app.Find("model-filter")
		if inputAfter.ID != inputBefore.ID || !inputAfter.Focused || inputAfter.Text != "gpt" {
			t.Fatalf("updating titles rebuilt or defocused input: id=%v->%v focused=%v text=%q", inputBefore.ID, inputAfter.ID, inputAfter.Focused, inputAfter.Text)
		}
		if got := app.Find("text:Models · 9/11 enabled"); got.ID != groupHeading.ID {
			t.Fatalf("group title remounted: id=%v->%v", groupHeading.ID, got.ID)
		}
		if got := app.Find("text:Keys · 3 active"); got.ID != actionHeading.ID {
			t.Fatalf("group title with actions remounted: id=%v->%v", actionHeading.ID, got.ID)
		}
		if navAfter := app.Find("settings-nav-providers"); navAfter.ID != navBefore.ID || navAfter.Props.Label != "AI Providers" {
			t.Fatalf("category nav item remounted or kept stale label: id=%v->%v label=%q", navBefore.ID, navAfter.ID, navAfter.Props.Label)
		}
		if e.Idiom == core.IdiomDesktop {
			if !app.Exists("role:header AI Providers") {
				t.Fatal("wide page heading did not follow category TitleFunc")
			}
		}

		// Clearing a dynamic group title without actions hides its heading cleanly
		// without touching the focused input; restoring it shows it again.
		app.Post(func() { groupTitle.Set("") })
		app.Settle()
		if app.Exists("text:Models · 9/11 enabled") {
			t.Fatal("clearing group TitleFunc kept the old heading")
		}
		if inputAfter := app.Find("model-filter"); inputAfter.ID != inputBefore.ID || !inputAfter.Focused || inputAfter.Text != "gpt" {
			t.Fatalf("clearing group TitleFunc lost input focus or view: %+v", inputAfter)
		}
		app.Post(func() { groupTitle.Set("Models · 1/11 enabled") })
		app.Settle()
		app.Find("text:Models · 1/11 enabled")

		// Search matches the dynamic group and category titles.
		app.Type("settings-search", "1/11")
		app.Find("settings-providers-filter")
		if app.Exists("settings-providers-primary") {
			t.Fatal("search matched a group whose title does not contain the term")
		}
		app.Clear("settings-search")
		app.Type("settings-search", "ai providers 3 active")
		app.Find("settings-providers-primary")
		if app.Exists("settings-providers-filter") {
			t.Fatal("search did not narrow to the group matching the dynamic category and group titles")
		}
	})
}

// TestSearchSettingsTitleFunc matches dynamic category and group titles
// and skips calling them for an empty query.
func TestSearchSettingsTitleFunc(t *testing.T) {
	catCalls, groupCalls := 0, 0
	catTitle, groupTitle := "Connections", "Models · 10/11"
	categories := []SettingsCategory{
		{
			ID: "conn",
			TitleFunc: func() string {
				catCalls++
				return catTitle
			},
			Groups: []SettingsGroup{{
				ID: "models",
				TitleFunc: func() string {
					groupCalls++
					return groupTitle
				},
				Items: []SettingsItem{{ID: "m1", Title: "Default"}},
			}},
		},
	}
	if got := SearchSettings(categories, ""); !slices.Equal(got, []SettingsResult{{0, 0, 0}}) {
		t.Fatalf("empty query = %v, want [{0 0 0}]", got)
	}
	if catCalls != 0 || groupCalls != 0 {
		t.Fatalf("empty query read TitleFunc (cat=%d, group=%d), want 0", catCalls, groupCalls)
	}
	if got := SearchSettings(categories, "connections 10/11"); !slices.Equal(got, []SettingsResult{{0, 0, 0}}) {
		t.Fatalf("matching dynamic titles = %v, want [{0 0 0}]", got)
	}
	groupTitle = "Models · 9/11"
	if got := SearchSettings(categories, "10/11"); len(got) != 0 {
		t.Fatalf("stale dynamic title still matched: %v", got)
	}
	if got := SearchSettings(categories, "9/11"); !slices.Equal(got, []SettingsResult{{0, 0, 0}}) {
		t.Fatalf("updated dynamic title = %v, want [{0 0 0}]", got)
	}
}

func TestSettingsSurfaceAndItemTextFuncsUpdateInPlace(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		narrow := e.Idiom != core.IdiomDesktop
		var title, searchLabel, searchPlaceholder, resultsTitle, emptyText, closeLabel *core.Signal[string]
		var catDesc, itemTitle, itemDesc *core.Signal[string]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			title = core.NewSignal(cx, "Settings")
			searchLabel = core.NewSignal(cx, "Search settings")
			searchPlaceholder = core.NewSignal(cx, "Filter…")
			resultsTitle = core.NewSignal(cx, "Results")
			emptyText = core.NewSignal(cx, "Nothing matched")
			closeLabel = core.NewSignal(cx, "Close settings")
			catDesc = core.NewSignal(cx, "Configure model endpoints")
			itemTitle = core.NewSignal(cx, "API endpoint")
			itemDesc = core.NewSignal(cx, "Used for requests")
			return core.View{Style: core.Style{Height: core.Pt(600)}, Children: []core.Node{
				Settings{
					Categories: []SettingsCategory{{
						ID:              "general",
						Title:           "General",
						DescriptionFunc: catDesc.Get,
						Groups: []SettingsGroup{{
							ID: "net",
							Items: []SettingsItem{{
								ID:              "endpoint",
								TitleFunc:       itemTitle.Get,
								DescriptionFunc: itemDesc.Get,
								Control:         Input{TestID: "endpoint-input", Placeholder: "https://"},
							}},
						}},
					}},
					Narrow:                func() bool { return narrow },
					TitleFunc:             title.Get,
					SearchLabelFunc:       searchLabel.Get,
					SearchPlaceholderFunc: searchPlaceholder.Get,
					ResultsTitleFunc:      resultsTitle.Get,
					EmptyTextFunc:         emptyText.Get,
					OnClose:               func() {},
					CloseLabelFunc:        closeLabel.Get,
				},
			}}
		})

		app.Focus("endpoint-input")
		inputBefore := app.Find("endpoint-input")
		closeBefore := app.Find("settings-close")
		searchBefore := app.Find("settings-search")

		app.Post(func() {
			title.Set("Paramètres")
			searchLabel.Set("Rechercher")
			searchPlaceholder.Set("Filtrer…")
			resultsTitle.Set("Résultats")
			emptyText.Set("Aucun résultat")
			closeLabel.Set("Fermer")
			catDesc.Set("Configurer les points d'accès")
			itemTitle.Set("Point d'accès API")
			itemDesc.Set("Utilisé pour les requêtes")
		})
		app.Settle()

		inputAfter := app.Find("endpoint-input")
		if inputAfter.ID != inputBefore.ID || !inputAfter.Focused {
			t.Fatalf("updating Settings text funcs lost input identity or focus: id=%v->%v focused=%v", inputBefore.ID, inputAfter.ID, inputAfter.Focused)
		}
		if closeAfter := app.Find("settings-close"); closeAfter.ID != closeBefore.ID || closeAfter.Props.Label != "Fermer" {
			t.Fatalf("close button = %+v id=%v->%v", closeAfter.Props, closeBefore.ID, closeAfter.ID)
		}
		if searchAfter := app.Find("settings-search"); searchAfter.ID != searchBefore.ID || searchAfter.Props.Label != "Rechercher" || searchAfter.Input.Placeholder != "Filtrer…" {
			t.Fatalf("search input = %+v placeholder=%q id=%v->%v", searchAfter.Props, searchAfter.Input.Placeholder, searchBefore.ID, searchAfter.ID)
		}
		app.Find("text:Paramètres")
		app.Find("text:Configurer les points d'accès")
		app.Find("text:Point d'accès API")
		app.Find("text:Utilisé pour les requêtes")

		app.Type("settings-search", "requêtes")
		app.Find("text:Résultats")
		app.Find("settings-general-endpoint")

		app.Clear("settings-search")
		app.Type("settings-search", "zzznomatch")
		app.Find("text:Aucun résultat")
		app.Post(func() { emptyText.Set("Rien trouvé") })
		app.Settle()
		app.Find("text:Rien trouvé")
	})
}

// TestSettingsCategoryOpensAtItsTop: another category's page doesn't keep
// the offset of the one before.
func TestSettingsCategoryOpensAtItsTop(t *testing.T) {
	category := func(id string) SettingsCategory {
		var items []SettingsItem
		for i := range 30 {
			items = append(items, SettingsItem{ID: fmt.Sprint(i), Title: fmt.Sprint(id, " ", i)})
		}
		return SettingsCategory{ID: id, Title: id, Groups: []SettingsGroup{{Items: items}}}
	}
	each(t, func(t *testing.T, e core.Environment) {
		narrow := e.Idiom != core.IdiomDesktop
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Height: core.Pt(300)}, Children: []core.Node{
				Settings{Categories: []SettingsCategory{category("one"), category("two")}, Narrow: func() bool { return narrow }}}}
		})
		top := app.Find("id:settings-one-0").WindowFrame().Origin.Y
		app.Scroll("id:settings-one-0", 400)
		app.Press("id:settings-nav-two")
		app.Settle()
		if y := app.Find("id:settings-two-0").WindowFrame().Origin.Y; y != top {
			t.Errorf("the first row of the new category is at y=%v, want %v", y, top)
		}
	})
}
