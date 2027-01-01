package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// Submenu is an item that opens more: beside it in a popup, in place of
// the menu's items on a sheet, under a row of Back, the app's label for
// returning.
type Submenu struct {
	Text string
	// TextFunc, when set, is its text in place of Text and follows it, without rendering it again: open, it stays open.
	TextFunc func() string
	// Key, when set, makes it the same submenu each time it renders, so that one whose row renders again stays open.
	Key  string
	Icon func() *core.SVG
	// Symbol is a MenuItem's.
	Symbol string
	Back   string
	// BackFunc, when set, is the label for returning in place of Back and follows it, without rendering the submenu again.
	BackFunc func() string
	Children []core.Node
	Disabled func() bool
	TestID   string
}

var submenuBackLabelStyle = core.Style{
	FontSize:   TypeLabel.FontSize,
	LineHeight: TypeLabel.LineHeight,
	FontWeight: TypeLabel.FontWeight,
	Color:      core.ColorTextMuted,
}

// Render implements core.Node.
func (s Submenu) Render(cx *core.Scope) core.Node {
	style := menuRow(base.OnSheet(cx))
	chevron := menuIconSize(cx) - 2
	text := s.Text
	if s.TextFunc != nil {
		text = ""
	}
	back := s.Back
	if s.BackFunc != nil {
		back = ""
	}
	trigger := append(menuLeading(cx, s.Icon, nil, 2),
		core.Text{Content: text, ContentFunc: s.TextFunc, MaxLines: 1, Style: menuItemTextDefaultStyle},
		core.Icon{SVGFunc: lucide.ChevronRight, Style: core.Style{Width: core.Pt(chevron), Height: core.Pt(chevron), Color: core.ColorTextMuted}})
	return base.Submenu{Disabled: s.Disabled, Style: style, Trigger: core.Group(trigger),
		Back: core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
			Children: []core.Node{core.Icon{SVGFunc: lucide.ChevronLeft, Style: core.Style{Width: core.Pt(chevron), Height: core.Pt(chevron), Color: core.ColorTextMuted}},
				core.Text{Content: back, ContentFunc: s.BackFunc, MaxLines: 1, Style: submenuBackLabelStyle}}},
		BackStyle: style, Children: checkColumn(s.Children), Key: s.Key, Label: text, LabelFunc: s.TextFunc, TestID: s.TestID}
}
