package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Popups share base's contract: Open makes them controlled, and
// OnOpenChange reports each request to open or close with its reason.
// They are drawn on one surface, and on touch screens dialogs come up as
// sheets from the bottom.

// Popover shows its children on a surface beside its trigger, which
// Trigger's look and content draw. Pressing the trigger opens and closes
// it; pressing outside or Escape closes it.
type Popover struct {
	Open                  func() bool
	OnOpenChange          func(open bool, reason base.Reason)
	OnCancel              func()
	NoCloseOnPressOutside bool
	// Trigger is the trigger's look and content, and its Disabled the
	// trigger's, as base.Popover's; its OnPress goes unused for Popover's.
	Trigger Button
	// OnPress, when set, hears a press on the trigger that would open the
	// popover, before it opens, and keeps it closed by returning false, as
	// base.Popover's.
	OnPress   func() bool
	Placement core.Placement
	Align     core.Align
	Children  []core.Node
	// Label names the trigger, Trigger's label when empty.
	Label     string
	LabelFunc func() string
	// PopupLabel names the popup for assistive technology; PopupLabelFunc
	// replaces PopupLabel and follows the signals it reads.
	PopupLabel     string
	PopupLabelFunc func() string
	TestID         string
	// Style merges over the surface's.
	Style core.Style
}

// Render implements core.Node.
func (p Popover) Render(cx *core.Scope) core.Node {
	style, focus, face := p.Trigger.parts(cx)
	label, labelFunc := triggerLabel(p.Label, p.LabelFunc, p.Trigger)
	popupLabel, popupLabelFunc := textPair(p.PopupLabel, p.PopupLabelFunc)
	hasStyle := !p.Style.IsZero()
	popupStyleFunc := func() core.Style {
		s := FinOf(cx).Menu().Over(core.Style{CornerRadius: RadiusCard, BorderWidth: 1, Color: core.ColorText})
		if hasStyle {
			return s.Merge(p.Style)
		}
		return s
	}
	return base.Popover{Open: p.Open, OnOpenChange: p.OnOpenChange, OnCancel: p.OnCancel, NoCloseOnPressOutside: p.NoCloseOnPressOutside, Disabled: p.Trigger.Disabled, OnPress: p.OnPress,
		Placement: p.Placement, Align: p.Align, Offset: 4, Margin: 8,
		Style: style, StyleFunc: focus, Trigger: face,
		PopupStyle:     core.Style{Padding: core.All(12), Gap: 8, MinWidth: core.Pt(200), MaxWidth: core.Pt(360), Transition: popupPop},
		PopupStyleFunc: popupStyleFunc,
		StartingStyle:  popoverStarting, EndingStyle: popupFaded,
		Children: p.Children, Label: label, LabelFunc: labelFunc, PopupLabel: popupLabel, PopupLabelFunc: popupLabelFunc, TestID: p.TestID}
}

// triggerLabel is a popup trigger's name: label, else its button's.
func triggerLabel(label string, labelFunc func() string, b Button) (string, func() string) {
	fallback, fallbackFunc := b.labelBinding()
	return textBinding(label, labelFunc, fallback, fallbackFunc)
}
