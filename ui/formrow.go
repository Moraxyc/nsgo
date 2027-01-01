package ui

import (
	"cmp"
	"math"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// FormRowVariant is a FormRow's look.
type FormRowVariant uint8

const (
	// FormRowDefault is a setting: the title in the text's color, and a
	// chevron at the end when it can be pressed.
	FormRowDefault FormRowVariant = iota
	// FormRowAccent is an action: the title in the accent.
	FormRowAccent
	// FormRowDanger is a destructive action, or what went wrong: the
	// title in the danger color.
	FormRowDanger
)

// FormRowAccessory is the mark at a FormRow's end.
type FormRowAccessory uint8

const (
	// FormRowAccessoryDefault is a chevron on a FormRowDefault row that can be pressed, and nothing on another.
	FormRowAccessoryDefault FormRowAccessory = iota
	// FormRowAccessoryExternal is an arrow up and out, for a row that leaves the app, such as for the browser.
	FormRowAccessoryExternal
	// FormRowAccessoryNone is nothing, for a row that acts where it is.
	FormRowAccessoryNone
	// FormRowAccessoryCheck is a checkmark while the row is Checked, for the one chosen among others.
	FormRowAccessoryCheck
)

// FormRowIconVariant is the look of a FormRow's icon.
type FormRowIconVariant uint8

const (
	// FormRowIconTile is the icon on a rounded tile filled with TileColor, as in Settings.
	FormRowIconTile FormRowIconVariant = iota
	// FormRowIconPlain is the icon alone, in IconColor.
	FormRowIconPlain
)

// FormRow is a row of a FormSection: Leading or an Icon on a tile, Title over Detail, then Value in the muted color, the Control and the Accessory. Of the text and the Value, the shorter keeps its words whole while the longer gives way, and two long ones share the row evenly. A Control too wide to leave the text a readable width goes under it, at the text's start; Wrap: core.NoWrap in Style keeps it beside the text. With OnPress it is a button; core.RoleRadio gives it base.Radio's controlled selection and keyboard behavior within a base.RadioGroup. In a FormList on iOS, as Adapt.System says, it is a cell of the system's table, which draws its texts, icon, value, press, swipe actions and menu, and sizes the row; one with a Leading, a Below, a Style or a text style beyond a color and weight shows ui's look inside the cell.
type FormRow struct {
	Icon func() *core.SVG
	// Symbol is the SF Symbol shown in Icon's place on iOS, such as "bell.fill" (Adapt.System); ui's own look keeps Icon.
	Symbol string
	// SymbolFunc and IconColorFunc replace Symbol and IconColor, again when what they read changes, for an icon that follows a state. The icon keeps its room while there is none.
	SymbolFunc    func() string
	IconColorFunc func() core.Color
	// TileSize is the side of the icon tile in points, 24 when zero.
	TileSize core.Points
	// TileColor fills the icon tile, the accent, or the danger color of a FormRowDanger, when zero. IconColor is the icon's on it, when zero white on a TileColor, the theme's AccentText on the others, and without a tile the title's, or the accent for a FormRowDefault.
	TileColor, IconColor core.Color
	IconVariant          FormRowIconVariant
	// Leading replaces the icon. LeadingWidth is the width reserved for
	// it in points, 24 when zero, and aligns the section's divider.
	Leading       core.Node
	LeadingWidth  core.Points
	Title, Detail string
	// TitleFunc and DetailFunc update text without rebuilding the row.
	TitleFunc, DetailFunc   func() string
	TitleStyle, DetailStyle core.Style
	// Below follows the title and detail in their text column.
	Below core.Node
	// TitleMaxLines and DetailMaxLines limit the title and the detail; zero leaves them unlimited.
	TitleMaxLines, DetailMaxLines int
	// MinHeight overrides the row's minimum height in points; zero keeps its default.
	MinHeight core.Points
	// Role overrides the row's role. core.RoleRadio uses base.Radio behavior in a base.RadioGroup, with Checked supplying the controlled state.
	Role    core.Role
	Checked func() bool
	Value   func() string
	// ValueStyle merges over the value's, such as its color or tabular digits.
	ValueStyle core.Style
	Control    core.Node
	Accessory  FormRowAccessory
	OnPress    func()
	Disabled   func() bool
	Variant    FormRowVariant
	// SwipeLeading and SwipeTrailing are the actions a swipe reveals at either side, as SwipeActions', and Menu the items of the menu a secondary click or a finger resting on the row opens, as ContextMenu's Children.
	SwipeLeading, SwipeTrailing []SwipeAction
	Menu                        []core.Node
	// Label names a pressable row for assistive technology, Title by default.
	Label string
	// LabelFunc binds an explicit accessible name; an empty name uses Title.
	LabelFunc func() string
	TestID    string
	// Style merges over the row's. A pressable row has no look under the pointer unless it sets Hover; its Active replaces the press fill, and its Checked marks the chosen core.RoleRadio row.
	Style core.Style
}

// Render implements core.Node.
func (r FormRow) Render(cx *core.Scope) core.Node {
	m := formMeasuresOf(cx)
	if !m.system {
		return r.own(cx, m)
	}
	return r.cell(cx, m)
}

// own is the row in ui's look, with its swipe actions and menu around it.
func (r FormRow) own(cx *core.Scope, m *formMeasures) core.Node {
	row := r.row(cx, m, false)
	if len(r.SwipeLeading) > 0 || len(r.SwipeTrailing) > 0 {
		label, labelFunc := textBinding(r.Label, r.LabelFunc, r.Title, r.TitleFunc)
		swipe := SwipeActions{Group: swipeGroupKey.Use(cx), Leading: r.SwipeLeading, Trailing: r.SwipeTrailing, Child: row, Label: label, LabelFunc: labelFunc, Disabled: r.Disabled, NoContextMenu: len(r.Menu) > 0}
		if fill := cardFillKey.Use(cx); fill != nil {
			swipe.ContentStyleFunc = func() core.Style { return core.Style{Background: fill()} }
		}
		row = swipe
	}
	if len(r.Menu) > 0 {
		row = ContextMenu{Trigger: row, Children: r.Menu}
	}
	return row
}

// titleColor is the title's by the row's variant.
func (r FormRow) titleColor() core.Color {
	switch r.Variant {
	case FormRowAccent:
		return core.ColorAccent
	case FormRowDanger:
		return core.ColorDanger
	}
	return core.ColorText
}

// hasSymbol reports whether an SF Symbol leads the row, whichever SymbolFunc names now.
func (r FormRow) hasSymbol() bool { return r.Symbol != "" || r.SymbolFunc != nil }

// iconColor is the icon's own color now, or ink.
func (r FormRow) iconColor(ink core.Color) core.Color {
	if r.IconColorFunc != nil {
		return cmp.Or(r.IconColorFunc(), ink)
	}
	return cmp.Or(r.IconColor, ink)
}

// iconColors are the color of an icon without its own and the tile's, 0 without one.
func (r FormRow) iconColors() (ink, tile core.Color) {
	switch {
	case r.IconVariant == FormRowIconPlain:
		ink = r.titleColor()
		if r.Variant == FormRowDefault {
			ink = core.ColorAccent
		}
	case r.TileColor != 0:
		ink, tile = core.RGB(0xffffff), r.TileColor
	case r.Variant == FormRowDanger:
		ink, tile = core.ColorAccentText, core.ColorDanger
	default:
		ink, tile = core.ColorAccentText, ColorAccentFill
	}
	return ink, tile
}

// row is the row's views, and when inCell without what the system's cell around them does: the press, its look and the row's name.
func (r FormRow) row(cx *core.Scope, m *formMeasures, inCell bool) core.Node {
	tint := r.titleColor()
	var children []core.Node
	width := r.leadingWidth(m)
	if r.Leading != nil {
		children = append(children, core.View{Style: core.Style{Width: core.Pt(width), FlexShrink: core.NoShrink,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: []core.Node{r.Leading}})
	} else if width != 0 {
		ink, fill := r.iconColors()
		side := width * 14 / formIconTile
		if fill == 0 {
			side = width * 20 / formIconTile
		}
		icon := core.Icon{SVGFunc: r.Icon, Style: core.Style{Width: core.Pt(side), Height: core.Pt(side)}}
		if r.IconColorFunc != nil {
			icon.StyleFunc = func() core.Style { return core.Style{Color: r.iconColor(ink)} }
		} else {
			icon.Style.Color = r.iconColor(ink)
		}
		if m.system && r.SymbolFunc != nil {
			icon.SymbolFunc = func() *core.Symbol {
				if name := r.SymbolFunc(); name != "" {
					return &core.Symbol{Name: name}
				}
				return nil
			}
		} else if m.system && r.Symbol != "" {
			icon.Symbol = &core.Symbol{Name: r.Symbol}
		}
		children = append(children, core.View{Style: core.Style{Width: core.Pt(width), Height: core.Pt(width), FlexShrink: core.NoShrink,
			CornerRadius: width / 4, BorderCurve: core.BorderCurveContinuous, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			Background: fill,
		},
			Children: []core.Node{icon}})
	}
	titleStyle := core.Style{FontSize: m.title, LineHeight: m.titleLine, Color: tint}
	titleStyle = mergeStyle(titleStyle, r.TitleStyle)
	var detailStyle core.Style
	texts := make([]core.Node, 1, 3)
	texts[0] = core.Text{Content: r.Title, ContentFunc: r.TitleFunc, MaxLines: r.TitleMaxLines, Style: titleStyle}
	if r.Detail != "" || r.DetailFunc != nil {
		detailStyle = mergeStyle(core.Style{FontSize: m.detail, FontWeight: Regular, LineHeight: m.detailLine, Color: core.ColorTextMuted}, r.DetailStyle)
		texts = append(texts, core.Show{When: func() bool { return textValue(r.Detail, r.DetailFunc) != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{Content: r.Detail, ContentFunc: r.DetailFunc, MaxLines: r.DetailMaxLines, Style: detailStyle}
		}})
	}
	if r.Below != nil {
		texts = append(texts, r.Below)
	}
	words := core.View{Style: core.Style{Gap: 1, Padding: core.Symmetric(m.textPad, 0), FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, Children: texts}
	var value core.Node
	valueStyle := mergeStyle(core.Style{FontSize: m.value, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Color: core.ColorTextMuted}, r.ValueStyle)
	if r.Value != nil {
		value = core.Text{ContentFunc: r.Value, MaxLines: 1, Style: valueStyle}
	}
	var control core.Node
	if r.Control != nil {
		control = core.View{Style: core.Style{FlexShrink: core.NoShrink, MaxWidth: core.Pct(100)}, Children: []core.Node{core.Func(func(cx *core.Scope) core.Node {
			rowEndKey.Provide(cx, true)
			return r.Control
		})}}
	}
	style := core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: m.gap, MinHeight: core.Pt(cmp.Or(r.MinHeight, m.height)),
		Padding: core.Symmetric(m.padY, m.pad)}
	// A flex row would take from the title and the value by their widths, breaking a short one beside a long one. These two columns instead grow evenly up to their content, so the shorter stays whole and the longer takes what is left, and then the text's fills the row.
	const valueColumns = "minmax(0, auto) minmax(0, max-content)"
	if control != nil && r.wrapsControl() {
		// The words and the control share the row's place between the icon and the mark, where the control wraps under words it would leave less than leastWords.
		row := mergeStyle(style, r.Style)
		if value != nil {
			words = core.View{Style: core.Style{Display: core.DisplayGrid, GridAutoFlow: core.FlowColumn, GridTemplateColumns: valueColumns, AlignItems: row.AlignItems, Gap: row.Gap,
				FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, Children: []core.Node{words, value}}
		}
		words.StyleFunc = func() core.Style {
			return core.Style{FlexBasis: core.Pt(r.leastWords(cx, titleStyle, detailStyle, valueStyle, row.Gap))}
		}
		children = append(children, core.View{Style: core.Style{Direction: row.Direction, AlignItems: row.AlignItems, Gap: row.Gap, RowGap: formControlGap, Wrap: core.Wrap,
			FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, Children: []core.Node{words, control}})
	} else {
		children = append(children, words)
		if value != nil {
			children = append(children, value)
			style.Display, style.GridAutoFlow, style.GridAutoColumns, style.GridTemplateColumns = core.DisplayGrid, core.FlowColumn, "max-content", valueColumns
			if width != 0 {
				style.GridTemplateColumns = "max-content " + valueColumns
			}
		}
		if control != nil {
			children = append(children, control)
		}
	}
	if mark := r.accessory(m); mark != nil {
		children = append(children, mark)
	}
	if r.Accessory == FormRowAccessoryCheck {
		children = append(children, core.Show{When: func() bool { return is(r.Checked) }, Then: func(*core.Scope) core.Node { return formCheck(m) }})
	}
	if inCell {
		margin := FormRowMargin(cx)
		return core.View{StyleFunc: func() core.Style {
			s := style
			s.Padding = core.Symmetric(m.padY, margin())
			return mergeStyle(s, r.Style)
		}, Children: children}
	}
	label, labelFunc := textBinding(r.Label, r.LabelFunc, r.Title, r.TitleFunc)
	if r.Role == core.RoleRadio {
		style.FocusVisible = FocusRing(-2)
		style.Disabled = Dimmed()
		style = mergeStyle(style, r.Style)
		return base.Radio{Label: label, LabelFunc: labelFunc, TestID: r.TestID, Checked: r.Checked, Disabled: r.Disabled,
			OnChange: func(bool) {
				if r.OnPress != nil {
					r.OnPress()
				}
			}, Style: style,
			Children: children}
	}
	if r.OnPress == nil {
		if r.Role == core.RoleNone {
			label, labelFunc = "", nil
		}
		return core.View{TestID: r.TestID, Role: r.Role, Label: label, LabelFunc: labelFunc, Style: mergeStyle(style, r.Style), Children: children}
	}
	style.Active = &surfaceHoverStyle
	style.FocusVisible = FocusRing(-2)
	style.Disabled = Dimmed()
	return base.Button{Role: r.Role, Label: label, LabelFunc: labelFunc, TestID: r.TestID, Disabled: r.Disabled, OnPress: func(core.PressEvent) { r.OnPress() },
		Style:    mergeStyle(style, r.Style),
		Children: children}
}

const (
	// formReadable is the width a FormRow's words keep beside its Control, in ems of the title, about two words.
	formReadable = 8
	// formControlGap is the gap between a FormRow's words and a Control under them.
	formControlGap core.Points = 6
)

// wrapsControl reports whether the Control goes under the words when it leaves them too little: unless the app's Style lays the row out its own way.
func (r FormRow) wrapsControl() bool {
	s := r.Style
	return s.Wrap == 0 && s.Display == 0 && s.GridTemplateColumns == "" && (s.Direction == 0 || s.Direction == core.Row || s.Direction == core.RowReverse)
}

// leastWords is the width under which the Control leaves the words' side: a readable one, or that of words that need less, and a Value's beside it likewise. Measured words count a point less, so that a row as wide as its content keeps them side by side.
func (r FormRow) leastWords(cx *core.Scope, title, detail, value core.Style, gap core.Points) core.Points {
	scale := core.Points(cx.Env().FontScale())
	readable := formReadable * title.FontSize * scale
	width := func(text string, s core.Style) core.Points {
		if text == "" {
			return 0
		}
		w := cx.MeasureText(text, core.Font{Family: s.FontFamily, Size: s.FontSize * scale, Weight: s.FontWeight, Italic: s.FontStyle == core.FontStyleItalic}).Width
		return min(max(core.Points(math.Floor(float64(w)))-1, 0), readable)
	}
	least := readable
	if r.Below == nil {
		least = max(width(textValue(r.Title, r.TitleFunc), title), width(textValue(r.Detail, r.DetailFunc), detail))
	}
	if r.Value != nil {
		if w := width(r.Value(), value); w > 0 {
			least += gap + w
		}
	}
	return least
}

// accessory is the mark at the row's end, or nil.
func (r FormRow) accessory(m *formMeasures) core.Node {
	mark, symbol := lucide.ChevronRight, "chevron.forward"
	switch {
	case r.Accessory == FormRowAccessoryExternal:
		mark, symbol = lucide.ArrowUpRight, "arrow.up.forward"
	case r.Accessory == FormRowAccessoryNone || r.Accessory == FormRowAccessoryCheck || r.OnPress == nil || r.Role == core.RoleRadio || r.Variant != FormRowDefault:
		return nil
	}
	if m.system {
		// By its type size, as UIKit's, as a symbol fills a box that an icon leaves room in.
		return core.Icon{SVGFunc: mark, Symbol: &core.Symbol{Name: symbol, Weight: Semibold}, Style: core.Style{FontSize: m.chevron, FlexShrink: core.NoShrink, Color: ColorFaint}}
	}
	return core.Icon{SVGFunc: mark, Style: core.Style{Width: core.Pt(m.chevron), Height: core.Pt(m.chevron), Color: ColorFaint}}
}

// formCheck marks the row chosen.
func formCheck(m *formMeasures) core.Node {
	if m.system {
		return core.Icon{SVGFunc: lucide.Check, Symbol: &core.Symbol{Name: "checkmark", Weight: Semibold}, Style: core.Style{FontSize: m.value, FlexShrink: core.NoShrink, Color: core.ColorAccent}}
	}
	return core.Icon{SVGFunc: lucide.Check, Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), FlexShrink: core.NoShrink, Color: core.ColorAccent}}
}

// cell is the row as one of the system's list, where one is right around it.
func (r FormRow) cell(cx *core.Scope, m *formMeasures) core.Node {
	out := core.SystemListRow{OnPress: r.OnPress, Role: r.Role, TestID: r.TestID, Else: func(cx *core.Scope) core.Node { return r.own(cx, m) }}
	if !r.fitsCell() {
		out.Content = core.Func(func(cx *core.Scope) core.Node { return r.row(cx, m, true) })
	} else if r.Control != nil {
		out.Control = core.Func(func(cx *core.Scope) core.Node {
			rowEndKey.Provide(cx, true)
			return r.Control
		})
	}
	out.Cell = func() core.SystemListCell {
		c := core.SystemListCell{Title: textValue(r.Title, r.TitleFunc), Subtitle: textValue(r.Detail, r.DetailFunc), Label: textValue(r.Label, r.LabelFunc),
			TitleColor: r.TitleStyle.Color, TitleWeight: r.TitleStyle.FontWeight, TitleMaxLines: r.TitleMaxLines, SubtitleMaxLines: r.DetailMaxLines, SubtitleColor: r.DetailStyle.Color,
			ValueColor: r.ValueStyle.Color, TabularValue: r.ValueStyle.FontVariant&core.FontTabularNums != 0,
			Checked: is(r.Checked), Disabled: is(r.Disabled)}
		if c.TitleColor == 0 && r.Variant != FormRowDefault {
			c.TitleColor = r.titleColor()
		}
		if r.Value != nil {
			c.Value = r.Value()
		}
		if r.Icon != nil || r.hasSymbol() {
			c.Symbol, c.IconSlot = textValue(r.Symbol, r.SymbolFunc), true
			if r.Icon != nil {
				c.Icon = r.Icon()
			}
			c.IconColor, c.TileColor = r.iconColors()
			c.IconColor = r.iconColor(c.IconColor)
		}
		switch {
		case out.Content != nil:
			// The row's own views draw it.
		case r.Accessory == FormRowAccessoryCheck && c.Checked:
			c.Mark = core.SystemListMarkCheck
		case r.Accessory == FormRowAccessoryExternal:
			c.Mark = core.SystemListMarkExternal
		case r.Accessory == FormRowAccessoryDefault && r.OnPress != nil && r.Role != core.RoleRadio && r.Variant == FormRowDefault:
			c.Mark = core.SystemListMarkDisclosure
		}
		return c
	}
	if len(r.SwipeLeading) > 0 {
		out.Leading = func() []core.SystemListAction { return systemActions(r.SwipeLeading) }
	}
	if len(r.SwipeTrailing) > 0 {
		out.Trailing = func() []core.SystemListAction { return systemActions(r.SwipeTrailing) }
	}
	if len(r.Menu) > 0 {
		out.Menu = func() []core.MenuItem { return systemMenuItems(r.Menu) }
	}
	return out
}

// fitsCell reports whether the system's cell can show the row itself.
func (r FormRow) fitsCell() bool {
	title, detail, value := r.TitleStyle, r.DetailStyle, r.ValueStyle
	title.Color, title.FontWeight, detail.Color, value.Color = 0, 0, 0, 0
	value.FontVariant &^= core.FontTabularNums
	return r.Leading == nil && r.Below == nil && title.IsZero() && detail.IsZero() && value.IsZero() && r.Style.IsZero()
}

// systemActions are actions as the system's list has them.
func systemActions(actions []SwipeAction) []core.SystemListAction {
	out := make([]core.SystemListAction, len(actions))
	for i, a := range actions {
		out[i] = core.SystemListAction{TestID: a.TestID, Label: cmp.Or(textValue(a.Label, a.LabelFunc), a.Name), Icon: systemMenuIcon(a.Icon), Symbol: a.Symbol,
			Destructive: a.Variant == SwipeActionDanger, Disabled: a.Disabled, OnSelect: selectOf(a.OnPress)}
		if a.Variant != SwipeActionNeutral && a.Variant != SwipeActionDanger {
			out[i].Tint, _ = a.Variant.colors()
		}
	}
	return out
}

// leadingWidth is the slot used by both the row and its hairline.
func (r FormRow) leadingWidth(m *formMeasures) core.Points {
	switch {
	case r.Leading != nil:
		return cmp.Or(r.LeadingWidth, m.tile)
	case r.Icon != nil || m.system && r.hasSymbol():
		return cmp.Or(r.TileSize, m.tile)
	default:
		return 0
	}
}
