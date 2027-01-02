package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// Menus are base's: a popup at the trigger or the pointer, whose
// submenus cascade, or, in the touch form (SetAdapt), a sheet from the bottom, whose
// submenus replace its items and whose rows are taller. Their items are
// MenuItem, MenuSeparator and Submenu, in any arrangement.

// Menu opens its items from a trigger, which Trigger's look and content
// draw. As Adapt.System says, on iOS it is the system's menu growing out of
// the system's button, which place it themselves, unless the menu sets Face,
// Open or what hears of its opening, or holds more than MenuItem,
// MenuSeparator and Submenu, or an item with Leading, Trailing or
// NoCloseOnSelect.
type Menu struct {
	Open                  func() bool
	OnOpenChange          func(open bool, reason base.Reason)
	OnCancel              func()
	NoCloseOnPressOutside bool
	ConsumeOutsidePress   func() bool
	// Trigger is the trigger's look and content; its OnPress and Disabled
	// go unused.
	Trigger Button
	// Face, when set, draws the trigger in place of Trigger's look and
	// content, for one that follows the app's state.
	Face      core.Node
	Placement core.Placement
	Align     core.Align
	Children  []core.Node
	// MaxHeight, when set, scrolls the items past that height, as they
	// scroll past the room beside the trigger.
	MaxHeight core.Points
	Label     string
	LabelFunc func() string
	TestID    string
	// OnFocusIn and OnFocusOut are base.Menu's.
	OnFocusIn, OnFocusOut func()
}

// Render implements core.Node.
func (m Menu) Render(cx *core.Scope) core.Node {
	own := func(cx *core.Scope) core.Node { return compactForms(cx, m.render) }
	if m.Open != nil || m.OnOpenChange != nil || m.OnCancel != nil || m.Face != nil || !m.Trigger.fitsSystem() || !systemMenuFits(m.Children) {
		return own(cx)
	}
	return systemForm(cx, core.SystemButtonAvailable, own, m.system)
}

// render is the menu in a small window's forms (Adapt.Compact) or not.
func (m Menu) render(cx *core.Scope, compact bool) core.Node {
	style, focus, face := m.Trigger.parts(cx)
	label, labelFunc := triggerLabel(m.Label, m.LabelFunc, m.Trigger)
	if m.Face != nil {
		face = m.Face
		// A custom face brings its own measures rather than the button's height; a size the app gave the trigger's Style still applies.
		style.Width, style.Height = m.Trigger.Style.Width, m.Trigger.Style.Height
	}
	present := presentation(compact)
	sheet := present == base.PresentSheet
	popup, backdrop := menuSurface(cx, sheet)
	children := checkColumn(m.Children)
	switch {
	case m.MaxHeight > 0 && sheet:
		popup, children = menuScroll(popup, m.MaxHeight, children)
	case m.MaxHeight > 0:
		// base scrolls a popup's items past its room, or this.
		surface := popup
		popup = func() core.Style { s := surface(); s.MaxHeight = core.Pt(m.MaxHeight); return s }
	}
	var end core.Style
	if !sheet {
		end = popupFaded
	}
	return base.Menu{OnFocusIn: m.OnFocusIn, OnFocusOut: m.OnFocusOut, Open: m.Open, OnOpenChange: m.OnOpenChange, OnCancel: m.OnCancel, NoCloseOnPressOutside: m.NoCloseOnPressOutside, ConsumeOutsidePress: m.ConsumeOutsidePress, Presentation: present, Placement: m.Placement, Align: m.Align,
		Offset: 4, Margin: 8,
		Style: style, StyleFunc: focus, Trigger: face, PopupStyleFunc: popup, BackdropStyle: backdrop, EndingStyle: end,
		Children: children, Label: label, LabelFunc: labelFunc, TestID: m.TestID}
}

// menuPadding is a popup's padding around its items.
const menuPadding core.Points = 4

// menuScroll scrolls a sheet's children past height.
func menuScroll(popup func() core.Style, height core.Points, children []core.Node) (func() core.Style, []core.Node) {
	return popup, []core.Node{core.Scroll{Style: core.Style{MaxHeight: core.Pt(height)},
		Children: []core.Node{core.View{Children: children}}}}
}

// menuSurface is the popup, or the sheet and its backdrop.
func menuSurface(cx *core.Scope, sheet bool) (popup func() core.Style, backdrop core.Style) {
	return popupSurface(cx, sheet, core.Pt(180))
}

// popupSurface is a popup's panel (with optional minWidth), or a sheet's with its backdrop.
func popupSurface(cx *core.Scope, sheet bool, minWidth core.Length) (popup func() core.Style, backdrop core.Style) {
	if !sheet {
		return func() core.Style {
			return FinOf(cx).Menu().Over(core.Style{Padding: core.All(menuPadding), MinWidth: minWidth, CornerRadius: RadiusControl + 2,
				BorderWidth: 1, Color: core.ColorText, Transition: popupPop})
		}, core.Style{}
	}
	env := cx.Env()
	return func() core.Style {
		safe := sheetInsets(env)
		return sheetPanel(cx, core.PlaceBottom).Merge(core.Style{Padding: core.Edges{Top: 8, Bottom: 8 + safe.Bottom,
			Left: safe.Left, Right: safe.Right}})
	}, scrim
}

// MenuItemVariant is a MenuItem's look.
type MenuItemVariant uint8

const (
	// MenuItemDefault is in the text's color.
	MenuItemDefault MenuItemVariant = iota
	// MenuItemDanger is in the danger color, for a destructive choice.
	MenuItemDanger
)

// menuChecksKey holds how many items of a menu, or of one of its submenus,
// have a Checked: while any does, every item leaves room for a check.
var menuChecksKey = core.NewKey[*core.Signal[int]]("ui.menuChecks", nil)

// checkColumn is a menu's or a submenu's items sharing one column of checks.
func checkColumn(items []core.Node) []core.Node {
	return []core.Node{core.Func(func(cx *core.Scope) core.Node {
		menuChecksKey.Provide(cx, core.NewSignal(cx, 0))
		return core.Group(items)
	})}
}

// MenuItem is a choice of a menu. Checked, when set, keeps a check before
// its text while it returns true, for an option of the menu, whose other
// items then leave the same room before theirs.
type MenuItem struct {
	Text     string
	TextFunc func() string
	Icon     func() *core.SVG
	// Symbol is the SF Symbol the system's menu shows in Icon's place on iOS, such as "trash" (Adapt.System); ui's own menu keeps Icon.
	Symbol string
	// Shortcut is the keys that choose it, such as "mod+c", shown at its
	// end in a popup as the platform writes them when a hardware keyboard
	// is connected, and told to assistive technology
	// (base.MenuItem.KeyShortcuts). The app binds them.
	Shortcut string
	// Leading goes before its text, after its check and icon, and Trailing
	// at its end, where a button's presses stay its own.
	Leading         core.Node
	Trailing        core.Node
	Variant         MenuItemVariant
	Checked         func() bool
	Disabled        func() bool
	OnSelect        func()
	NoCloseOnSelect bool
	TestID          string
}

var (
	menuItemTextDefaultStyle = core.Style{
		FontSize:   TypeBody.FontSize,
		LineHeight: TypeBody.LineHeight,
		FlexGrow:   1,
		FlexShrink: core.Shrink(1),
		Color:      core.ColorText,
	}
	menuItemTextDangerStyle = core.Style{
		FontSize:   TypeBody.FontSize,
		LineHeight: TypeBody.LineHeight,
		FlexGrow:   1,
		FlexShrink: core.Shrink(1),
		Color:      core.ColorDanger,
	}
	menuShortcutTextStyle = core.Style{
		FontSize:   TypeCaption.FontSize,
		LineHeight: TypeCaption.LineHeight,
		Margin:     core.Edges{Left: 16},
		Color:      core.ColorTextMuted,
	}
	menuRowPopupStyle = core.Style{
		Direction:    core.Row,
		AlignItems:   core.AlignCenter,
		Gap:          6,
		MinHeight:    core.Pt(menuRowHeight),
		Padding:      core.Symmetric(0, 8),
		CornerRadius: RadiusControl - 2,
		Disabled:     Dimmed(),
		Hover:        &surfaceHoverStyle,
		Active:       &surfacePressedStyle,
		FocusVisible: &surfaceHoverStyle,
	}
	menuRowSheetStyle = core.Style{
		Direction:    core.Row,
		AlignItems:   core.AlignCenter,
		Gap:          12,
		MinHeight:    core.Pt(sheetRowHeight),
		Padding:      core.Symmetric(0, 20),
		Disabled:     Dimmed(),
		Active:       &surfacePressedStyle,
		FocusVisible: &surfaceHoverStyle,
	}
)

// Render implements core.Node.
func (i MenuItem) Render(cx *core.Scope) core.Node {
	onSheet := base.OnSheet(cx)
	style := menuRow(onSheet)
	textStyle := menuItemTextDefaultStyle
	if i.Variant == MenuItemDanger {
		textStyle = menuItemTextDangerStyle
	}
	extraCap := 1
	if i.Leading != nil {
		extraCap++
	}
	hasShortcut := i.Shortcut != "" && !onSheet
	if hasShortcut {
		extraCap++
	}
	if i.Trailing != nil {
		extraCap++
	}
	children := menuLeading(cx, i.Icon, i.Checked, extraCap)
	if i.Leading != nil {
		children = append(children, i.Leading)
	}
	text := i.Text
	if i.TextFunc != nil {
		text = ""
	}
	children = append(children, core.Text{Content: text, ContentFunc: i.TextFunc, MaxLines: 1, Style: textStyle})
	if hasShortcut {
		children = append(children, core.Show{
			When: func() bool { return showShortcuts(cx) },
			Then: func(cx *core.Scope) core.Node {
				return core.Text{ContentFunc: func() string { return cx.KeyLabel(i.Shortcut) }, MaxLines: 1, Style: menuShortcutTextStyle}
			},
		})
	}
	if i.Trailing != nil {
		children = append(children, i.Trailing)
	}
	return base.MenuItem{OnSelect: i.OnSelect, Disabled: i.Disabled, NoCloseOnSelect: i.NoCloseOnSelect, Style: style,
		Children: children, Label: text, LabelFunc: i.TextFunc, KeyShortcuts: keyShortcuts(i.Shortcut), TestID: i.TestID}
}

// MenuSeparator divides groups of items.
type MenuSeparator struct{}

// Render implements core.Node.
func (MenuSeparator) Render(*core.Scope) core.Node {
	return base.MenuSeparator{Style: core.Style{Height: core.Pt(1), Margin: core.Symmetric(4, 8), Background: ColorLine}}
}

// menuRowHeight and sheetRowHeight are the height of a row in a popup and
// across a sheet.
const (
	menuRowHeight  core.Points = 26
	sheetRowHeight core.Points = 44
)

// menuIconSize is an item's icon: smaller in a popup, whose rows are
// compact.
func menuIconSize(cx *core.Scope) core.Points {
	if base.OnSheet(cx) {
		return iconSize
	}
	return 14
}

// menuRow is an item's row and its look: compact in a popup, a sheet's
// row across a sheet.
func menuRow(sheet bool) core.Style {
	if sheet {
		return menuRowSheetStyle
	}
	return menuRowPopupStyle
}

// menuLeading is what goes before an item's text: its check or the room
// for the other items' checks, its icon, or nothing, pre-sized with room
// for extraCap trailing nodes.
func menuLeading(cx *core.Scope, icon func() *core.SVG, checked func() bool, extraCap int) []core.Node {
	n := extraCap
	checks := menuChecksKey.Use(cx)
	if checked != nil || checks != nil {
		n++
	}
	if icon != nil {
		n++
	}
	if n == 0 {
		return nil
	}
	out := make([]core.Node, 0, n)
	var size core.Points
	if checked != nil || checks != nil || icon != nil {
		size = menuIconSize(cx)
	}
	switch {
	case checked != nil:
		if checks != nil {
			checks.Update(func(n int) int { return n + 1 })
			cx.Cleanup(func() { checks.Update(func(n int) int { return n - 1 }) })
		}
		out = append(out, core.View{Style: core.Style{FlexShrink: core.NoShrink}, StyleFunc: func() core.Style {
			if !checked() {
				return core.Style{Opacity: core.Alpha(0)}
			}
			return core.Style{}
		}, Children: []core.Node{core.Icon{SVGFunc: lucide.Check, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), Color: core.ColorText}}}})
	case checks != nil:
		out = append(out, core.Show{When: func() bool { return checks.Get() > 0 }, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(size), FlexShrink: core.NoShrink}}
		}})
	}
	if icon != nil {
		out = append(out, core.Icon{SVGFunc: icon, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), Color: core.ColorTextMuted}})
	}
	return out
}

// MenuLabel heads a group of a menu's items.
type MenuLabel struct {
	Text     string
	TextFunc func() string
}

// Render implements core.Node.
func (l MenuLabel) Render(*core.Scope) core.Node {
	txt, fn := textPair(l.Text, l.TextFunc)
	return core.Text{
		Content:     txt,
		ContentFunc: fn,
		Style:       core.Style{FontSize: 11.5, FontWeight: Medium, Padding: core.Edges{Top: 6, Right: 8, Bottom: 3, Left: 8}, Color: core.ColorTextMuted},
	}
}
