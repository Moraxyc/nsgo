package base_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTitledScreenExposesControls(t *testing.T) {
	var renameHome, renameDetail, renameBack func(string)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		home := core.NewSignal(cx, "Home")
		detail := core.NewSignal(cx, "Details")
		back := core.NewSignal(cx, "Return")
		renameHome, renameDetail, renameBack = home.Set, detail.Set, back.Set
		nav := base.NewNav(cx, false)
		buttonStyle := core.Style{Width: core.Pt(160), Height: core.Pt(44)}
		return nav.Stack(core.Style{FlexGrow: 1}, func(_ *core.Scope, open bool, _ func() int) base.NavPage {
			if !open {
				return base.NavPage{TitleFunc: home.Get, HeaderBackTitleFunc: back.Get, Children: []core.Node{
					base.Button{TestID: "open", Label: "Open details", Style: buttonStyle, OnPress: func(core.PressEvent) { nav.Push(true) }},
				}}
			}
			return base.NavPage{TestID: "details", TitleFunc: detail.Get, Children: []core.Node{
				base.Button{TestID: "edit", Label: "Edit", Style: buttonStyle},
				base.Button{TestID: "share", Label: "Share", Style: buttonStyle},
			}}
		})
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, HeaderHeight: 44, LargeHeaderHeight: 96}))
	app.Press("id:open")

	check := func(title, back string) {
		t.Helper()
		app.Settle()
		page := app.Find("id:details")
		if page.Screen.Title != title || page.Screen.BackTitle != back {
			t.Errorf("header title and back label = %q and %q, want %q and %q", page.Screen.Title, page.Screen.BackTitle, title, back)
		}
		for _, id := range []string{"edit", "share"} {
			button := app.Find("id:" + id)
			checkVoiceOverReaches(t, id, button)
			insidePage := false
			for p := button.Parent; p != nil; p = p.Parent {
				insidePage = insidePage || p.ID == page.ID
			}
			if !insidePage {
				t.Errorf("%s is outside its navigation page", id)
			}
		}
	}
	check("Details", "Return")
	app.Post(func() { renameDetail("Détails"); renameBack("Retour") })
	check("Détails", "Retour")
	app.Post(func() { renameBack("") })
	check("Détails", "Home")
	app.Post(func() { renameHome("Accueil") })
	check("Détails", "Accueil")
	app.Post(func() { renameDetail("") })
	check("", "Accueil")
}
