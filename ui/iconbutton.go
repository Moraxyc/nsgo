package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// IconButtonVariant is an IconButton's look.
type IconButtonVariant uint8

const (
	// IconButtonGhost is a square with no fill at rest, as a toolbar's: a
	// fill under the pointer, held down and while Selected. It is the
	// default.
	IconButtonGhost IconButtonVariant = iota
	// IconButtonPrimary is a circle filled with the accent, for the main
	// action.
	IconButtonPrimary
	// IconButtonRaised is a circle on a raised toolbar face.
	IconButtonRaised
	// IconButtonFilled is a flat filled circle without a rim or shadow.
	IconButtonFilled
)

// IconButton is a button of an icon alone, Size points across, faded while Disabled. Icon follows what it reads, and LabelFunc replaces Label, what assistive technology reads. The label is also the tooltip that shows as the pointer rests on it, unless Tooltip says otherwise. As Adapt.System says, on iOS it is the system's (core.SystemButton), glass but for IconButtonGhost, unless it sets Selected or Style gives it a background.
type IconButton struct {
	Icon func() *core.SVG
	// Symbol is Button's.
	Symbol    string
	Label     string
	LabelFunc func() string
	// Tooltip, when set, says the tooltip in place of the label, and follows it; one that returns "" shows none.
	Tooltip func() string
	// Shortcut is the keys that press it, such as "mod+=", shown after the tooltip text as the platform writes them when a hardware keyboard is connected, and told to assistive technology either way (base.Button.KeyShortcuts). The app binds the keys.
	Shortcut string
	Variant  IconButtonVariant
	// Size is 28 for IconButtonGhost and 32 for a circle when 0.
	Size core.Points
	// IconSize is the glyph's, 60% of Size for IconButtonGhost and 45% for
	// a circle when 0, and Tint its color, the look's when nil.
	IconSize core.Points
	Tint     func() core.Color
	// Fill colors the face of IconButtonFilled; the theme's inset color when nil.
	Fill func() core.Color
	// Selected reports the state to assistive technology, and fills IconButtonGhost while it holds; the circles show no selected look.
	Selected func() bool
	Disabled func() bool
	OnPress  func()
	// OnFocusIn and OnFocusOut are base.Button's.
	OnFocusIn, OnFocusOut func()
	TestID                string
	// TestIDFunc replaces TestID and follows the signals it reads.
	TestIDFunc func() string
	// Style merges over the look's, its states' styles included. Its color
	// is the icon's too, unless Tint gives that.
	Style core.Style
}

var (
	iconButtonGhostHoverStyle     = core.Style{Background: Alpha(core.ColorText, 0.08)}
	iconButtonGhostActiveStyle    = core.Style{Background: Alpha(core.ColorText, 0.14)}
	iconButtonSelectedActiveStyle = core.Style{Background: Alpha(core.ColorText, 0.18)}

	iconButtonPrimaryGroupStyle = core.GroupStyle{Hover: &buttonPrimaryHover, Active: &buttonPrimaryPressed}
	iconButtonInsetHoverStyle   = core.Style{Background: Mix(ColorInset, core.ColorText, 0.08)}
	iconButtonInsetActiveStyle  = core.Style{Background: Mix(ColorInset, core.ColorText, 0.14)}
	iconButtonInsetGroupStyle   = core.GroupStyle{Hover: &iconButtonInsetHoverStyle, Active: &iconButtonInsetActiveStyle}
	iconButtonRaisedGroupStyle  = core.GroupStyle{Hover: &surfaceHoverStyle, Active: &surfacePressedStyle}
)

// Render implements core.Node.
func (b IconButton) Render(cx *core.Scope) core.Node {
	if b.Selected != nil || b.Style.Background != 0 {
		return b.own(cx)
	}
	return systemForm(cx, core.SystemButtonAvailable, b.own, b.system)
}

// own is the button in ui's look.
func (b IconButton) own(cx *core.Scope) core.Node {
	if b.Variant != IconButtonGhost {
		return b.circle(cx)
	}
	size := b.Size
	if size == 0 {
		size = 28
	}
	var press func(core.PressEvent)
	if onPress := b.OnPress; onPress != nil {
		press = func(core.PressEvent) { onPress() }
	}
	style := core.Style{Width: core.Pt(size), Height: core.Pt(size), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		CornerRadius: 8, Color: core.ColorText, Disabled: Dimmed(), FocusVisible: FocusRing(-2),
		Selected: &listSelectedStyle}
	styleFunc := func() core.Style { return core.Style{Transition: stateMotion(cx)} }
	if sel := b.Selected; sel == nil {
		style.Hover = &iconButtonGhostHoverStyle
		style.Active = &iconButtonGhostActiveStyle
	} else {
		dis := b.Disabled
		selOverride := *mergeStyle(style, b.Style).Selected
		styleFunc = func() core.Style {
			// A selected button's hover and press go a step past its fill, as state styles merge over Selected.
			if sel() {
				s := core.Style{Transition: stateMotion(cx), Hover: &iconButtonGhostActiveStyle, Active: &iconButtonSelectedActiveStyle}
				if dis != nil && dis() {
					// A disabled view leaves its Selected style out.
					s = s.Merge(selOverride)
				}
				return s
			}
			return core.Style{Transition: stateMotion(cx), Hover: &iconButtonGhostHoverStyle, Active: &iconButtonGhostActiveStyle}
		}
	}
	glyphSize := b.glyph(size, 0.6)
	icon := core.Icon{
		SVGFunc: b.Icon,
		Style:   core.Style{Width: core.Pt(glyphSize), Height: core.Pt(glyphSize)},
	}
	if tint := b.Tint; tint != nil {
		icon.StyleFunc = func() core.Style { return core.Style{Color: tint()} }
	}
	return base.Button{OnPress: press, Label: b.Label, LabelFunc: b.LabelFunc, KeyShortcuts: keyShortcuts(b.Shortcut),
		Selected: b.Selected, Disabled: b.Disabled, OnFocusIn: b.OnFocusIn, OnFocusOut: b.OnFocusOut, TestID: b.TestID, TestIDFunc: b.TestIDFunc, Tooltip: b.tooltip(cx), Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: style, StyleFunc: b.styled(styleFunc), Children: []core.Node{icon}}
}

// circle is the round looks: a face that sinks under the finger.
func (b IconButton) circle(cx *core.Scope) core.Node {
	size := b.Size
	if size == 0 {
		size = 32
	}
	primary := b.Variant == IconButtonPrimary
	filled := b.Variant == IconButtonFilled
	faceStyle := core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
	faceStyleFunc := func() core.Style { return core.Style{Transition: stateMotion(cx)} }
	switch {
	case primary:
		faceStyle.Background = core.ColorAccent
		faceStyle.GroupStyle = &iconButtonPrimaryGroupStyle
	case filled:
		if fill := b.Fill; fill != nil {
			faceStyleFunc = func() core.Style {
				base := fill()
				return core.Style{Transition: stateMotion(cx), Background: base,
					GroupStyle: &core.GroupStyle{Hover: &core.Style{Background: Mix(base, core.ColorText, 0.08)}, Active: &core.Style{Background: Mix(base, core.ColorText, 0.14)}}}
			}
		} else {
			faceStyle.Background = ColorInset
			faceStyle.GroupStyle = &iconButtonInsetGroupStyle
		}
	default:
		faceStyle.Background, faceStyle.BorderWidth, faceStyle.BorderColor = ColorRaised, 1, core.ColorBorder
		faceStyle.GroupStyle = &iconButtonRaisedGroupStyle
		faceStyleFunc = func() core.Style {
			s := raisedShadowStyle(cx)
			s.Transition = stateMotion(cx)
			return s
		}
	}
	glyphSize := b.glyph(size, 0.45)
	icon := core.Icon{
		SVGFunc: b.Icon,
		Style:   core.Style{Width: core.Pt(glyphSize), Height: core.Pt(glyphSize)},
	}
	faceStyle.Color = core.ColorText
	if primary {
		faceStyle.Color = core.ColorAccentText
	}
	if tint := b.Tint; tint != nil {
		icon.StyleFunc = func() core.Style { return core.Style{Color: tint()} }
	}
	return Press{OnPress: b.OnPress, Scale: 0.96, Label: b.Label, LabelFunc: b.LabelFunc, KeyShortcuts: keyShortcuts(b.Shortcut), Selected: b.Selected, Disabled: b.Disabled, OnFocusIn: b.OnFocusIn, OnFocusOut: b.OnFocusOut, TestID: b.TestID, TestIDFunc: b.TestIDFunc,
		HitSlop: max(0, (44-size)/2), Style: core.Style{Group: "button"}, Tooltip: b.tooltip(cx),
		Children: []core.Node{core.View{Style: faceStyle, StyleFunc: b.styled(faceStyleFunc), Children: []core.Node{icon}}}}
}

// styled is look with Style over it.
func (b IconButton) styled(look func() core.Style) func() core.Style {
	if b.Style.IsZero() {
		return look
	}
	over := b.Style
	return func() core.Style { return look().Merge(over) }
}

// tooltip is the bubble that shows as the pointer rests on the button: Tooltip, else the label, and none while that is empty.
func (b IconButton) tooltip(cx *core.Scope) core.Node {
	text := b.Tooltip
	if text == nil {
		text = b.LabelFunc
	}
	shortcut := b.Shortcut
	if text == nil {
		if b.Label == "" {
			return nil
		}
		return tooltipBubbleShortcut(cx, b.Label, nil, shortcut)
	}
	return core.Show{When: func() bool { return text() != "" }, Then: func(cx *core.Scope) core.Node { return tooltipBubbleShortcut(cx, "", text, shortcut) }}
}

// glyph is the icon's size, ratio of size unless IconSize sets it.
func (b IconButton) glyph(size core.Points, ratio float64) core.Points {
	if b.IconSize != 0 {
		return b.IconSize
	}
	return size * core.Points(ratio)
}
