package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
)

// CommandDialog hosts a Command in a modal surface 640 points wide, or a
// sheet in the touch form (SetAdapt), its rows 440 tall. It takes the
// keyboard as it opens and gives it back as it closes; the app binds what
// opens it, and closes it from the palette's OnSelect. With
// ExpandOnSearch it fits the field until the query holds more than spaces.
type CommandDialog struct {
	Open         func() bool
	OnOpenChange func(open bool, reason base.Reason)
	// OnClose follows it being gone, once its motion ended.
	OnClose func()
	// Command is the palette, whose Label, when set, names the dialog.
	Command Command
	// Inset is the Dialog's.
	Inset core.Points
	// Busy and TestIDFunc are the Dialog's.
	Busy       func() bool
	TestID     string
	TestIDFunc func() string
	// Style merges over the surface's.
	Style core.Style
	// StyleFunc merges over Style and follows the signals it reads.
	StyleFunc func() core.Style
}

// Render implements core.Node.
func (d CommandDialog) Render(cx *core.Scope) core.Node { return compactForms(cx, d.render) }

// render is the dialog in a small window's forms (Adapt.Compact) or not.
func (d CommandDialog) render(cx *core.Scope, compact bool) core.Node {
	c := d.Command
	c.AutoFocus = true
	c.Style = core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Height: core.Pt(440)}.Merge(c.Style)
	cancel := c.OnCancel
	c.OnCancel = func() {
		if d.OnOpenChange != nil {
			d.OnOpenChange(false, base.ReasonCancel)
		}
		if cancel != nil {
			cancel()
		}
	}
	style := d.Style
	if !compact {
		style = core.Style{Width: core.Pt(640)}.Merge(style)
	}
	searchLabel, searchLabelFunc := textBinding(c.SearchLabel, c.SearchLabelFunc, "", func() string { return locales.CommandSearch(cx) })
	label, labelFunc := textBinding(c.Label, nil, searchLabel, searchLabelFunc)
	return Dialog{Open: d.Open, OnOpenChange: d.OnOpenChange, OnClose: d.OnClose, Bare: true, Inset: d.Inset, Style: style, StyleFunc: d.StyleFunc, Label: label, LabelFunc: labelFunc, Busy: d.Busy, TestID: d.TestID, TestIDFunc: d.TestIDFunc,
		Children: []core.Node{c}}
}
