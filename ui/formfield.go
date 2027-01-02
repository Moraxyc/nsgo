package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// FormField is a row of a FormSection that edits text: Title, then the
// Input with no box of its own, filling the rest of the row and aligned
// to its end, or a line below a Title that leaves it less than half the
// row, as with large text. The Input's Label is Title unless it has one, and Title
// takes the danger color while the Input is Invalid.
type FormField struct {
	Title     string
	TitleFunc func() string
	Input     base.Input
	TestID    string
}

// Render implements core.Node.
func (f FormField) Render(cx *core.Scope) core.Node {
	in := f.Input
	if in.Label == "" && in.LabelFunc == nil {
		in.Label, in.LabelFunc = textPair(f.Title, f.TitleFunc)
	}
	m := formMeasuresOf(cx)
	row := m.height
	height, pad := ButtonHeight, core.Points(6)
	if !in.Multiline && in.Style.Height == (core.Length{}) {
		// A single-line field is as tall as an Input, the row's padding
		// giving way so the touch form's fits its least height.
		height = fieldHeight(cx)
		pad = min(pad, (row-height)/2)
	}
	in.Style = core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: core.Pct(45), MinWidth: core.Pt(0), Height: core.Pt(height), FontSize: m.value,
		TextAlign: core.TextAlignEnd, Disabled: Dimmed(),
		Color: core.ColorText, PlaceholderColor: ColorFaint, SelectionColor: core.ColorSelection, CaretColor: core.ColorAccent}.Merge(in.Style)
	titleText, titleFunc := textPair(f.Title, f.TitleFunc)
	title := core.Text{Content: titleText, ContentFunc: titleFunc, Style: core.Style{FontSize: m.value, FlexShrink: core.Shrink(1), Color: core.ColorText}}
	if in.Invalid != nil {
		// The field has no rim to show it on.
		title.StyleFunc = func() core.Style {
			if in.Invalid() {
				return core.Style{Color: core.ColorDanger}
			}
			return core.Style{}
		}
	}
	margin := FormRowMargin(cx)
	return core.View{TestID: f.TestID, Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: m.gap, MinHeight: core.Pt(row)},
		StyleFunc: func() core.Style { return core.Style{Padding: core.Symmetric(pad, margin())} },
		Children:  []core.Node{title, in}}
}
