package main

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

const recentKey = "gallery.recent"

var catalogSecondary = core.ThemeColor("catalogSecondary")

// Only stable demo names go into history. Never save input or search text.
func (g *gallery) rememberRecent(name string) {
	names := []string{name}
	for prev := range strings.SplitSeq(g.recent.GetUntracked(), "\n") {
		if prev != "" && prev != name {
			names = append(names, prev)
		}
		if len(names) == 12 {
			break
		}
	}
	value := strings.Join(names, "\n")
	g.recent.Set(value)
	g.root.Storage().SetItem(recentKey, value)
}

func (g *gallery) clearRecent() {
	g.root.Storage().RemoveItem(recentKey)
	g.recent.Set("")
}

func (g *gallery) recentPage(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		var demos []demo
		for name := range strings.SplitSeq(g.recent.Get(), "\n") {
			if d, ok := findDemo(name); ok {
				demos = append(demos, d)
			}
		}
		if len(demos) == 0 {
			return core.View{TestID: "recent-empty", Style: core.Style{AlignItems: core.AlignCenter, Gap: 14, Padding: core.Symmetric(72, 0)}, Children: []core.Node{
				IconTile{Icon: lucide.Clock3, Size: 52},
				core.Text{Content: tr.AppNothingYet(), Style: core.Style{FontSize: 17, Color: catalogSecondary}},
			}}
		}
		return core.VStack(core.Style{Gap: 14}, g.catalogRows(tr, demos, "recent-"),
			ui.Button{Text: tr.MenusClearRecent(), Variant: ui.ButtonSecondary, TestID: "clear-recent", OnPress: g.clearRecent})
	})
	return catalogScroll(cx, "recent-scroll", []core.Node{g.catalogSearch(tr, "recent"), body})
}

func catalogScroll(cx *core.Scope, id string, nodes []core.Node) core.Node {
	return core.Scroll{TestID: id, Style: fillPage.Merge(pageStyle), Children: []core.Node{
		core.View{Style: core.Style{Gap: 14}, StyleFunc: func() core.Style {
			return core.Style{Padding: core.Edges{Top: 10, Right: 16, Bottom: 24 + ui.TabBarInset(cx), Left: 16}}
		}, Children: nodes},
	}}
}

func (g *gallery) catalogSearch(tr locales.Messages, id string) core.Node {
	return core.View{TestID: "search-" + id, Role: core.RoleButton, Label: tr.AppSearchDemos(),
		OnPress: func(core.PressEvent) { g.searchOpen.Set(true) },
		Style:   core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9, Padding: core.Symmetric(0, 14), Height: core.Pt(44), Background: ui.ColorInset, CornerRadius: 14, BorderCurve: core.BorderCurveContinuous, Active: &core.Style{Background: core.ColorSurfacePressed}},
		Children: []core.Node{
			core.Icon{SVGFunc: lucide.Search, Style: core.Style{Width: core.Pt(19), Height: core.Pt(19), Color: catalogSecondary}},
			core.Text{Content: tr.AppSearchDemos(), Style: core.Style{FontSize: 16, Color: catalogSecondary}},
		}}
}

func (g *gallery) introduction(tr locales.Messages, d demo) core.Node {
	white := ui.White(1)
	return core.View{TestID: "group-Welcome", Children: []core.Node{
		core.View{TestID: "nav-" + d.name, Role: core.RoleButton, Label: "NSGo · " + d.title(tr), Hint: d.detail(tr),
			OnPress: func(core.PressEvent) { g.nav.Push(route{demo: d.name}) },
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14, Padding: core.All(18), CornerRadius: 21, BorderCurve: core.BorderCurveContinuous,
				Gradients: []core.Gradient{core.LinearGradient(115, core.RGB(0x073f98), core.RGB(0x0069c9), core.RGB(0x007d97))}, Active: &core.Style{Opacity: core.Alpha(0.82)}},
			Children: []core.Node{
				core.Image{Source: core.ImageSource{Data: logoPNG}, ElementsHidden: true, Style: core.Style{Width: core.Pt(58), Height: core.Pt(58)}},
				core.VStack(core.Style{Gap: 4, FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
					core.Text{Content: "NSGo", Style: core.Style{FontSize: 25, FontWeight: core.FontWeightBold, LetterSpacing: -0.7, Color: white}},
					core.Text{Content: tr.WelcomeTagline(), Style: core.Style{FontSize: 14, LineHeight: 19, Color: white}}),
				core.Icon{SVGFunc: lucide.ChevronRight, Style: core.Style{Width: core.Pt(19), Height: core.Pt(19), Color: white}},
			}},
	}}
}

func (g *gallery) catalogRows(tr locales.Messages, demos []demo, prefix string) core.Node {
	var rows []core.Node
	for i, d := range demos {
		if i > 0 {
			rows = append(rows, core.View{Style: core.Style{Height: core.Pt(1), Margin: core.Edges{Left: 62}, Background: ui.ColorLine}})
		}
		color := core.ColorAccent
		switch d.name {
		case "Link", "Checkbox", "Slider", "Image", "Icon", "Audio", "Form", "Table", "Widgets", "List", "Animations":
			color = core.ColorSuccess
		case "Toolbar", "DatePicker", "EmojiPicker", "Styles", "Canvas", "Video", "Layout", "Charts", "Gestures", "Text":
			color = core.ColorWarning
		}
		rows = append(rows, core.View{TestID: prefix + d.name, Role: core.RoleButton, Label: d.title(tr), Hint: d.detail(tr),
			OnPress: func(core.PressEvent) { g.nav.Push(route{demo: d.name}) },
			Style:   core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, Padding: core.Symmetric(13, 14), MinHeight: core.Pt(68), Hover: &core.Style{Background: core.ColorSurfaceHover}, Active: &core.Style{Background: core.ColorSurfacePressed}},
			Children: []core.Node{
				core.VStack(core.Style{Width: core.Pt(36), Height: core.Pt(36), CornerRadius: 11, BorderCurve: core.BorderCurveContinuous, Background: color.Faded(0.12), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
					core.Icon{SVGFunc: d.icon, Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: color}}),
				core.VStack(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 3},
					core.Text{Content: d.title(tr), Style: core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold, Color: core.ColorText}},
					core.Text{Content: d.detail(tr), MaxLines: 2, Style: core.Style{FontSize: 13, LineHeight: 18, Color: catalogSecondary}}),
				core.Icon{SVGFunc: lucide.ChevronRight, Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: ui.ColorFaint}},
			}})
	}
	return core.VStack(core.Style{CornerRadius: 18, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden, Background: core.ColorSurface, BorderWidth: 1, BorderColor: ui.ColorLine}, rows...)
}
