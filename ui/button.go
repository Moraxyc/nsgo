package ui

import (
	"cmp"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// ButtonVariant is a button's look, one of ui's.
type ButtonVariant uint8

const (
	// ButtonPrimary is filled with the accent, for the main action. It is
	// the default.
	ButtonPrimary ButtonVariant = iota
	// ButtonSecondary is a quiet fill of the text's color at a low opacity.
	ButtonSecondary
	// ButtonOutline is only a rim.
	ButtonOutline
	// ButtonGhost has no rim or fill at rest, only a fill under the pointer
	// and held down, as an IconButton's, such as a menu's trigger in a
	// toolbar.
	ButtonGhost
	// ButtonTinted uses accent text on a quiet accent fill.
	ButtonTinted
	// ButtonDanger uses danger text on a quiet danger fill.
	ButtonDanger
	// ButtonGhostTinted is ButtonGhost in the accent, for a lesser action
	// beside a filled one or in a row.
	ButtonGhostTinted
	// ButtonGhostDanger is ButtonGhost in the danger color.
	ButtonGhostDanger
)

// Button is ui's button, as tall as its Size: Text with an optional
// leading Icon, or the Icon alone in a square. base.Button gives the
// behavior; the look is ui's. As Adapt.System says, on iOS it is the
// system's (core.SystemButton), unless it sets a TextStyle or Style gives it a
// background: ButtonPrimary glass filled with the accent, its text semibold
// at SizeLarge, the ghosts no glass, and the others glass with their text's
// color.
type Button struct {
	Ref        *core.Ref
	LabelledBy []*core.Ref
	Text       string
	TextFunc   func() string
	// TextStyle overrides the typography of the button's label.
	TextStyle core.Style
	Variant   ButtonVariant
	// Icon is the leading glyph, which the button follows: a func that reads
	// signals redraws the glyph when they change.
	Icon func() *core.SVG
	// Symbol is the SF Symbol the system's button shows in Icon's place on
	// iOS, such as "square.and.arrow.up" (Adapt.System); ui's own look
	// keeps Icon.
	Symbol string
	// Label is what assistive technology reads, Text when empty: give it
	// to a button of an icon alone.
	Label     string
	LabelFunc func() string
	Disabled  func() bool
	// Busy says the button's action is still loading, for assistive technology too: while it returns true a spinner in the button's text color shows over its content, which keeps its room, and presses do nothing, so the action does not start twice.
	Busy func() bool
	// BusyLabel shows beside the spinner and names the busy button for
	// assistive technology. BusyLabelFunc supplies the text when set.
	BusyLabel     string
	BusyLabelFunc func() string
	// Shortcut is the keys that press it, such as "mod+enter", shown after its text as the platform writes them when a hardware keyboard is connected. The text then keeps to one line and ellipsizes before the shortcut does. Assistive technology hears it too (base.Button.KeyShortcuts), shown or not. The app binds the keys.
	Shortcut string
	// AutoFocus moves the keyboard focus here once it mounts, as base.Button's.
	AutoFocus bool
	// Flex grows it to share a row with its siblings.
	Flex float32
	Size Size
	// Style is merged onto the pressable, whose face fills its content box: use it for a full-row button (for example, Width: core.Pct(100)), an app-specific size or margins. The face keeps the variant's look, its corners following Style's CornerRadius and BorderCurve.
	Style core.Style
	// Side is the square of a button of an icon alone, its height when 0,
	// to line it up with what is not a control's height. IconSize is its
	// glyph's, the Size's when 0, and Tint its color, the look's when nil.
	Side, IconSize core.Points
	Tint           func() core.Color
	TestID         string
	// TestIDFunc replaces TestID and follows the signals it reads.
	TestIDFunc func() string
	OnPress    func()
	// OnFocusIn and OnFocusOut are base.Button's.
	OnFocusIn, OnFocusOut func()
}

// ButtonHeight is a desktop button's height at SizeDefault.
const ButtonHeight core.Points = 28

type buttonVariantLook struct {
	fg    core.Color
	rest  core.Color
	group *core.GroupStyle
}

var (
	buttonDisabledStyle = core.Style{Opacity: core.Alpha(0.4)}

	buttonPrimaryHover   = core.Style{Background: core.ColorAccentHover}
	buttonPrimaryPressed = core.Style{Background: core.ColorAccentPressed}
	buttonPrimaryGroup   = core.GroupStyle{Hover: &buttonPrimaryHover, Active: &buttonPrimaryPressed, Expanded: &buttonPrimaryHover}

	buttonSecondaryHover   = core.Style{Background: Alpha(core.ColorText, 0.12)}
	buttonSecondaryPressed = core.Style{Background: Alpha(core.ColorText, 0.18)}
	buttonSecondaryGroup   = core.GroupStyle{Hover: &buttonSecondaryHover, Active: &buttonSecondaryPressed, Expanded: &buttonSecondaryHover}

	buttonDefaultGroup = core.GroupStyle{Hover: &surfaceHoverStyle, Active: &surfacePressedStyle, Expanded: &surfaceHoverStyle}

	buttonTintedHover   = core.Style{Background: Alpha(core.ColorAccent, 0.18)}
	buttonTintedPressed = core.Style{Background: Alpha(core.ColorAccent, 0.25)}
	buttonTintedGroup   = core.GroupStyle{Hover: &buttonTintedHover, Active: &buttonTintedPressed, Expanded: &buttonTintedHover}

	buttonDangerHover   = core.Style{Background: Alpha(core.ColorDanger, 0.18)}
	buttonDangerPressed = core.Style{Background: Alpha(core.ColorDanger, 0.25)}
	buttonDangerGroup   = core.GroupStyle{Hover: &buttonDangerHover, Active: &buttonDangerPressed, Expanded: &buttonDangerHover}

	buttonVariantLooks = [...]buttonVariantLook{
		ButtonPrimary:   {fg: core.ColorAccentText, rest: core.ColorAccent, group: &buttonPrimaryGroup},
		ButtonSecondary: {fg: core.ColorText, rest: Alpha(core.ColorText, 0.08), group: &buttonSecondaryGroup},
		ButtonOutline:   {fg: core.ColorText, rest: 0, group: &buttonDefaultGroup},
		ButtonGhost:     {fg: core.ColorText, rest: 0, group: &buttonDefaultGroup},
		ButtonTinted:    {fg: core.ColorAccent, rest: Alpha(core.ColorAccent, 0.12), group: &buttonTintedGroup},
		ButtonDanger:    {fg: core.ColorDanger, rest: Alpha(core.ColorDanger, 0.12), group: &buttonDangerGroup},

		ButtonGhostTinted: {fg: core.ColorAccent, rest: 0, group: &buttonDefaultGroup},
		ButtonGhostDanger: {fg: core.ColorDanger, rest: 0, group: &buttonDefaultGroup},
	}
)

func buttonLookFor(v ButtonVariant) buttonVariantLook {
	if int(v) < len(buttonVariantLooks) {
		return buttonVariantLooks[v]
	}
	return buttonVariantLooks[ButtonGhost]
}

// Render implements core.Node.
func (b Button) Render(cx *core.Scope) core.Node {
	if !b.fitsSystem() {
		return b.own(cx)
	}
	return systemForm(cx, core.SystemButtonAvailable, b.own, func(cx *core.Scope) core.Node { return b.system(cx) })
}

// own is the button in ui's look.
func (b Button) own(cx *core.Scope) core.Node {
	style, focus, face := b.parts(cx)
	var press func(core.PressEvent)
	if onPress := b.OnPress; onPress != nil {
		if busy := b.Busy; busy != nil {
			press = func(core.PressEvent) {
				if !busy() {
					onPress()
				}
			}
		} else {
			press = func(core.PressEvent) { onPress() }
		}
	}
	label, labelFunc := b.labelBinding()
	if busy := b.Busy; busy != nil && (b.BusyLabel != "" || b.BusyLabelFunc != nil) {
		resting, restingFunc := label, labelFunc
		busyLbl, busyLblFunc := b.BusyLabel, b.BusyLabelFunc
		label = ""
		labelFunc = func() string {
			if busy() {
				var bText string
				if busyLblFunc != nil {
					bText = busyLblFunc()
				} else {
					bText = busyLbl
				}
				if bText != "" {
					return bText
				}
			}
			return textValue(resting, restingFunc)
		}
	}
	return base.Button{Ref: b.Ref, LabelledBy: b.LabelledBy, OnPress: press, Disabled: b.Disabled, Busy: b.Busy, AutoFocus: b.AutoFocus,
		Label: label, LabelFunc: labelFunc, KeyShortcuts: keyShortcuts(b.Shortcut), TestID: b.TestID, TestIDFunc: b.TestIDFunc, OnFocusIn: b.OnFocusIn, OnFocusOut: b.OnFocusOut, Style: style, StyleFunc: focus, Children: []core.Node{face}}
}

// labelBinding is the button's accessible name while it rests.
func (b Button) labelBinding() (string, func() string) {
	return textBinding(b.Label, b.LabelFunc, b.Text, b.TextFunc)
}

// parts are the button's pressable style, its focus ring and its face,
// which follows the pressable's hover and press: what a popup's trigger
// takes from a Button.
func (b Button) parts(cx *core.Scope) (core.Style, func() core.Style, core.Node) {
	// A height the app's Style sets keeps the desktop's measures inside it.
	touch := touchForm(cx) && b.Style.Height == (core.Length{})
	height := b.Size.heightFor(touch)
	look := buttonLookFor(b.Variant)
	fg, rest := look.fg, look.rest

	hasText := b.Text != "" || b.TextFunc != nil
	hasShortcut := hasText && b.Shortcut != ""
	hasTextStyle := !b.TextStyle.IsZero()

	childCap := 0
	if b.Icon != nil {
		childCap++
	}
	if hasText || b.Icon == nil {
		childCap++
	}
	if hasShortcut {
		childCap++
	}
	children := make([]core.Node, 0, childCap)
	if b.Icon != nil {
		size := b.IconSize
		if size == 0 {
			size = b.Size.glyph()
		}
		icon := core.Icon{
			SVGFunc: b.Icon,
			Style:   core.Style{Width: core.Pt(size), Height: core.Pt(size)},
		}
		if tint := b.Tint; tint != nil {
			icon.StyleFunc = func() core.Style { return core.Style{Color: tint()} }
		} else {
			icon.Style.Color = fg
		}
		children = append(children, icon)
	}
	labelColor := cmp.Or(b.TextStyle.Color, fg)
	sizeText := b.Size.text()
	textStyle := core.Style{FontSize: sizeText.FontSize, FontWeight: Regular, Color: labelColor}
	if touch {
		// The line the padding goes around, the same on every platform.
		textStyle.LineHeight = sizeText.LineHeight
	}
	if hasTextStyle {
		textStyle = textStyle.Merge(b.TextStyle)
	}
	if hasText || b.Icon == nil {
		content := core.Text{Content: b.Text, ContentFunc: b.TextFunc, Style: textStyle}
		if content.ContentFunc != nil {
			content.Content = ""
		}
		if hasShortcut {
			content.MaxLines = 1
			contentStyle := core.Style{FontSize: sizeText.FontSize, FontWeight: Regular, Color: labelColor, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}
			if hasTextStyle {
				contentStyle = contentStyle.Merge(b.TextStyle)
			}
			content.Style = contentStyle
		}
		children = append(children, content)
	}
	if hasShortcut {
		// The shortcut is the label's color, fainter, so it reads on every variant's fill.
		shortcut := b.Shortcut
		var shortcutID string
		var shortcutIDFunc func() string
		if testIDFunc := b.TestIDFunc; testIDFunc != nil {
			shortcutIDFunc = func() string { return shortcutTestID(testIDFunc()) }
		} else {
			shortcutID = shortcutTestID(b.TestID)
		}
		shortcutFontSize := sizeText.FontSize
		shortcutColor := Alpha(labelColor, 0.6)
		children = append(children, core.Show{
			When: func() bool { return showShortcuts(cx) },
			Then: func(cx *core.Scope) core.Node {
				return core.Text{ContentFunc: func() string { return cx.KeyLabel(shortcut) }, MaxLines: 1, TestID: shortcutID, TestIDFunc: shortcutIDFunc,
					Style: core.Style{FontSize: shortcutFontSize, FontWeight: Regular, FlexShrink: core.NoShrink, Color: shortcutColor}}
			},
		})
	}
	withBusyLabel := b.Busy != nil && (b.BusyLabel != "" || b.BusyLabelFunc != nil)
	if b.Busy != nil {
		children = b.busyContent(children, textStyle, labelColor, withBusyLabel)
	}
	var boxWidth, boxHeight, minWidth core.Length
	var pad core.Edges
	switch {
	case !hasText && b.Icon != nil:
		side := cmp.Or(b.Side, height)
		boxWidth, boxHeight = core.Pt(side), core.Pt(side)
		if withBusyLabel {
			minWidth, boxWidth = boxWidth, core.Length{}
		}
	case touch:
		// For a finger the button grows by its padding, around its line, to
		// the touch height, an outline's rim inside it, and wider at the sides.
		var rim core.Points
		if b.Variant == ButtonOutline {
			rim = 1
		}
		line := cmp.Or(textStyle.LineHeight, sizeText.LineHeight)
		pad = core.Symmetric(max(0, (height-line)/2-rim), b.Size.touchInset())
	default:
		boxHeight, pad = core.Pt(height), core.Symmetric(0, b.Size.inset())
	}
	style := core.Style{Group: "button", FlexGrow: b.Flex, FlexShrink: core.Shrink(b.Flex), CornerRadius: RadiusControl,
		Height: boxHeight, Width: boxWidth, MinWidth: minWidth, FocusVisible: FocusRing(2),
		Disabled: &buttonDisabledStyle}
	style = mergeStyle(style, b.Style)
	// Only the pressable takes the app's layout style: repeating a percentage width, margin or padding on the face would size or space it twice. The face's corners follow the pressable's, so the focus ring and the fill agree.
	face := core.Style{
		FlexGrow: 1, FlexShrink: core.Shrink(1), MinHeight: core.Pt(0), Padding: pad,
		CornerRadius: style.CornerRadius, BorderCurve: cmp.Or(b.Style.BorderCurve, core.BorderCurveContinuous),
		Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 6,
		Background: rest, Transition: quick,
		GroupStyle: look.group,
	}
	if hasShortcut {
		face.MinWidth = core.Pt(0)
	}
	// Only an outline has a rim.
	if b.Variant == ButtonOutline {
		face.BorderWidth, face.BorderColor = 1, core.ColorBorder
	}
	return style, nil, core.View{Style: face, Children: children}
}

func (b Button) busyLabel() string {
	if b.BusyLabelFunc != nil {
		return b.BusyLabelFunc()
	}
	return b.BusyLabel
}

// shortcutTestID names a button's shortcut hint after the button, so tests can find and measure it.
func shortcutTestID(button string) string {
	if button == "" {
		return ""
	}
	return button + "-shortcut"
}
