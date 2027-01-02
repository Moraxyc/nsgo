package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// SuggestList is base.SuggestList in a menu's panel at the caret: its rows are a dropdown's, each a row's label over its detail, and the row the keys or the pointer are on is lit. Placement is the caret's side it goes on, below it by default.
type SuggestList struct {
	Suggest *core.Suggest
	Items   func(query string) []base.SuggestItem
	// OnAccept hears a row accepted and returns the text it inserts, as base.SuggestList's.
	OnAccept func(item base.SuggestItem, index int) string
	// Several keeps the list open for a row accepted with the platform's command key down, as base.SuggestList's.
	Several bool
	// Leading draws what goes before row index's label, such as an icon; nothing when nil.
	Leading   func(item base.SuggestItem, index int) core.Node
	Placement core.Placement
	// OnOpen and OnClose hear the rows show and go, for the field's Expanded.
	OnOpen, OnClose func()
	// Label names the rows' list for assistive technology, apart from the field; LabelFunc replaces it and may change.
	Label     string
	LabelFunc func() string
	TestID    string
}

// suggestWidth and suggestHeight bound a SuggestList's panel.
const (
	suggestWidth  core.Points = 280
	suggestHeight core.Points = 220
)

var (
	suggestItemLabelStyle = core.Style{
		FontSize:   TypeBody.FontSize,
		LineHeight: TypeBody.LineHeight,
		Color:      core.ColorText,
	}
	suggestItemDetailStyle = core.Style{
		FontSize:   TypeCaption.FontSize,
		LineHeight: TypeCaption.LineHeight,
		Color:      core.ColorTextMuted,
	}
)

// Render implements core.Node.
func (l SuggestList) Render(cx *core.Scope) core.Node {
	row := listRowStyle(base.PresentPopup)
	popup, _ := pickerSurface(cx, base.PresentPopup)
	return base.SuggestList{Suggest: l.Suggest, Items: l.Items, OnAccept: l.OnAccept, Several: l.Several, Placement: l.Placement, Align: core.AlignStart, Offset: 4, Margin: 8,
		PopupStyle: core.Style{Width: core.Pt(suggestWidth), MaxHeight: core.Pt(suggestHeight)}, PopupStyleFunc: popup,
		ItemStyle: row, OnOpen: l.OnOpen, OnClose: l.OnClose, Label: l.Label, LabelFunc: l.LabelFunc, TestID: l.TestID,
		RenderItem: func(item base.SuggestItem, index int) core.Node {
			var text []core.Node
			if item.Detail != "" {
				text = []core.Node{
					core.Text{Content: item.Label, MaxLines: 1, Style: suggestItemLabelStyle},
					core.Text{Content: item.Detail, MaxLines: 1, Style: suggestItemDetailStyle},
				}
			} else {
				text = []core.Node{core.Text{Content: item.Label, MaxLines: 1, Style: suggestItemLabelStyle}}
			}
			body := core.View{Style: core.Style{MinWidth: core.Pt(0), FlexGrow: 1, FlexShrink: core.Shrink(1), Padding: core.Symmetric(4, 0)}, Children: text}
			var children []core.Node
			if l.Leading != nil {
				if lead := l.Leading(item, index); lead != nil {
					children = []core.Node{lead, body}
				}
			}
			if children == nil {
				children = []core.Node{body}
			}
			return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexGrow: 1}, Children: children}
		}}
}
