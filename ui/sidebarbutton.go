package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// SidebarButtonVariant is a SidebarButton's look.
type SidebarButtonVariant uint8

const (
	// SidebarButtonPlain is a Sidebar item's: no fill but while Selected.
	// It is the default.
	SidebarButtonPlain SidebarButtonVariant = iota
	// SidebarButtonField is a search field's: always a quiet fill, deeper
	// while the pointer is over it, its text muted, for what opens a search.
	SidebarButtonField
)

// SidebarButton is a row in a sidebar's place, above or beside a Sidebar's
// items: an Icon and Text, with the Shortcut's keys at its end. It is a
// stop of Tab of its own.
type SidebarButton struct {
	Text     string
	TextFunc func() string
	Icon     func() *core.SVG
	// Shortcut is the keys that press it, such as "mod+k", shown at its
	// end when a hardware keyboard is connected, and told to assistive
	// technology (base.Button.KeyShortcuts). The app binds them.
	Shortcut string
	Variant  SidebarButtonVariant
	// Selected fills it as a Sidebar's selected item while it returns
	// true.
	Selected func() bool
	OnPress  func()
	TestID   string
	// OnFocusIn and OnFocusOut are base.Button's.
	OnFocusIn, OnFocusOut func()
}

var (
	sidebarButtonShortcutStyle = core.Style{
		FontSize:   TypeCaption.FontSize,
		LineHeight: TypeCaption.LineHeight,
		FlexShrink: core.NoShrink,
		Color:      core.ColorTextMuted,
	}
	sidebarButtonPlainStyle = core.Style{
		Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, MinHeight: core.Pt(32), MinWidth: core.Pt(0), FlexShrink: core.NoShrink,
		Padding: core.Symmetric(0, 8), CornerRadius: 8, Cursor: core.CursorDefault,
		Selected: &listSelectedStyle, FocusVisible: FocusRing(-2),
	}
	sidebarButtonFieldStyle = core.Style{
		Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, MinHeight: core.Pt(32), MinWidth: core.Pt(0), FlexShrink: core.NoShrink,
		Padding: core.Symmetric(0, 8), CornerRadius: 8, Cursor: core.CursorDefault,
		Background: core.ColorText.Faded(0.06), Hover: &listSelectedStyle,
		Selected: &listSelectedStyle, FocusVisible: FocusRing(-2),
	}
)

// Render implements core.Node.
func (b SidebarButton) Render(cx *core.Scope) core.Node {
	ink := core.ColorText
	style := sidebarButtonPlainStyle
	if b.Variant == SidebarButtonField {
		ink = core.ColorTextMuted
		style = sidebarButtonFieldStyle
	}
	txt, txtFunc := textPair(b.Text, b.TextFunc)
	label := core.Text{
		Content:     txt,
		ContentFunc: txtFunc,
		MaxLines:    1,
		Style:       core.Style{FontSize: 13, FlexGrow: 1, FlexShrink: core.Shrink(1), Color: ink},
	}
	capN := 1
	if b.Icon != nil {
		capN++
	}
	if b.Shortcut != "" {
		capN++
	}
	children := make([]core.Node, 0, capN)
	if b.Icon != nil {
		children = append(children, core.Icon{SVGFunc: b.Icon, Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: core.ColorTextMuted}})
	}
	children = append(children, label)
	if b.Shortcut != "" {
		children = append(children, core.Show{
			When: func() bool { return showShortcuts(cx) },
			Then: func(cx *core.Scope) core.Node {
				return core.Text{ContentFunc: func() string { return cx.KeyLabel(b.Shortcut) }, MaxLines: 1, Style: sidebarButtonShortcutStyle}
			},
		})
	}
	return base.Button{OnFocusIn: b.OnFocusIn, OnFocusOut: b.OnFocusOut, Label: txt, LabelFunc: txtFunc, KeyShortcuts: keyShortcuts(b.Shortcut), Selected: b.Selected, TestID: b.TestID,
		OnPress: func(core.PressEvent) {
			if b.OnPress != nil {
				b.OnPress()
			}
		},
		Style:    style,
		Children: children}
}
