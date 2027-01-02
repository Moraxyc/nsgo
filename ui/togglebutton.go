package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// ToggleButton is a toggle button, 28 pt tall: a quiet bordered
// face while off, filled with the accent while On, Text with an optional
// leading Icon or the Icon alone. A press asks OnChange for the other
// state; assistive technology hears a toggle button, and in a ToggleGroup
// or a Toolbar it joins their stop of the keyboard focus. Label is what it
// reads, Text when empty.
type ToggleButton struct {
	Text      string
	TextFunc  func() string
	Icon      func() *core.SVG
	Label     string
	LabelFunc func() string
	// KeyShortcuts tells assistive technology which keys press it, as core.View's; it binds none.
	KeyShortcuts     string
	KeyShortcutsFunc func() string
	On               func() bool
	OnChange         func(on bool)
	Disabled         func() bool
	// OnFocusIn and OnFocusOut are base.Toggle's.
	OnFocusIn, OnFocusOut func()
	TestID                string
}

var (
	toggleInkOnStyle  = core.Style{Color: core.ColorAccentText}
	toggleInkOffStyle = core.Style{Color: core.ColorText}

	toggleOnHover  = core.Style{Background: core.ColorAccentHover, BorderColor: core.ColorAccentHover}
	toggleOnActive = core.Style{Background: core.ColorAccentPressed, BorderColor: core.ColorAccentPressed}
	toggleOnGroup  = core.GroupStyle{Hover: &toggleOnHover, Active: &toggleOnActive}
	toggleOffGroup = core.GroupStyle{Hover: &surfaceHoverStyle, Active: &surfacePressedStyle}
	toggleOnFace   = core.Style{Background: core.ColorAccent, BorderColor: core.ColorAccent, GroupStyle: &toggleOnGroup}
	toggleOffFace  = core.Style{Background: transparent, BorderColor: core.ColorBorder, GroupStyle: &toggleOffGroup}
	toggleBaseFace = core.Style{
		Height: core.Pt(ButtonHeight), Padding: core.Symmetric(0, 14),
		Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 6,
		CornerRadius: RadiusControl, BorderCurve: core.BorderCurveContinuous, BorderWidth: 1, Transition: quick,
	}
	toggleIconOnlyFace = core.Style{
		Width: core.Pt(ButtonHeight), Height: core.Pt(ButtonHeight),
		Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 6,
		CornerRadius: RadiusControl, BorderCurve: core.BorderCurveContinuous, BorderWidth: 1, Transition: quick,
	}
)

// Render implements core.Node.
func (b ToggleButton) Render(_ *core.Scope) core.Node {
	label, labelFunc := textBinding(b.Label, b.LabelFunc, b.Text, b.TextFunc)
	inkStyle := func() core.Style {
		if is(b.On) {
			return toggleInkOnStyle
		}
		return toggleInkOffStyle
	}
	hasText := b.Text != "" || b.TextFunc != nil
	capN := 0
	if b.Icon != nil {
		capN++
	}
	if hasText || b.Icon == nil {
		capN++
	}
	children := make([]core.Node, 0, capN)
	if b.Icon != nil {
		children = append(children, core.Icon{SVGFunc: b.Icon, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14)}, StyleFunc: inkStyle})
	}
	if hasText || b.Icon == nil {
		t := textNode(b.Text, b.TextFunc, 13, Regular, 0)
		t.MaxLines = 1
		t.StyleFunc = inkStyle
		children = append(children, t)
	}
	baseFace := toggleBaseFace
	if !hasText && b.Icon != nil {
		baseFace = toggleIconOnlyFace
	}
	face := func() core.Style {
		if is(b.On) {
			return toggleOnFace
		}
		return toggleOffFace
	}
	return base.Toggle{Label: label, LabelFunc: labelFunc, KeyShortcuts: b.KeyShortcuts, KeyShortcutsFunc: b.KeyShortcutsFunc, TestID: b.TestID, OnFocusIn: b.OnFocusIn, OnFocusOut: b.OnFocusOut, Pressed: b.On, Disabled: b.Disabled, OnChange: b.OnChange,
		Style:    core.Style{Group: "button", CornerRadius: RadiusControl, FocusVisible: FocusRing(2), Disabled: Dimmed()},
		Children: []core.Node{core.View{Style: baseFace, StyleFunc: face, Children: children}}}
}
