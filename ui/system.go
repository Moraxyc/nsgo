package ui

import (
	"cmp"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// systemForm builds a control as the platform's own where Adapt.System asks for it and available says the platform has one, else in ui's look.
func systemForm(cx *core.Scope, available func(*core.Scope) bool, own, system func(*core.Scope) core.Node) core.Node {
	if !systemControls(cx) {
		return own(cx)
	}
	return core.Show{When: func() bool { return available(cx) }, Then: system, Else: own}
}

// systemLayout is style without the look a system control draws itself.
func systemLayout(style core.Style) core.Style {
	style.Padding, style.CornerRadius, style.BorderWidth, style.BorderColor, style.Color = core.Edges{}, 0, 0, 0, 0
	style.Hover, style.Active, style.FocusVisible, style.Disabled = nil, nil, nil, nil
	return style
}

// fitsSystem reports whether the system's button can show all of b's look.
func (b Button) fitsSystem() bool { return b.TextStyle.IsZero() && b.Style.Background == 0 }

// system is the button as the platform's own.
func (b Button) system(cx *core.Scope) core.SystemButton {
	style := core.Style{FlexGrow: b.Flex, FlexShrink: core.Shrink(b.Flex)}
	touch := touchForm(cx)
	if touch {
		style.Height = core.Pt(b.Size.heightFor(true))
	}
	alone := b.Text == "" && b.TextFunc == nil
	if alone {
		if side := cmp.Or(b.Side, sized[core.Points](b.Size, 34, 28, 48)); b.Side != 0 || !touch {
			style.Width, style.Height = core.Pt(side), core.Pt(side)
		} else {
			style.Width = style.Height
		}
	}
	out := core.SystemButton{Ref: b.Ref, LabelledBy: b.LabelledBy, TextFunc: func() string {
		if is(b.Busy) {
			if text := b.busyLabel(); text != "" {
				return text
			}
		}
		return textValue(b.Text, b.TextFunc)
	}, Icon: b.Icon, Symbol: b.Symbol, Disabled: b.Disabled, Busy: b.Busy, OnPress: b.OnPress, Size: sized(b.Size, "", "small", "large"),
		TestID: b.TestID, TestIDFunc: b.TestIDFunc, Style: systemLayout(mergeStyle(style, b.Style))}
	if b.Label != "" || b.LabelFunc != nil {
		out.LabelFunc = func() string {
			if is(b.Busy) {
				if text := b.busyLabel(); text != "" {
					return text
				}
			}
			return textValue(b.Label, b.LabelFunc)
		}
	}
	switch b.Variant {
	case ButtonPrimary:
		out.Variant = core.SystemButtonProminent
	case ButtonGhost, ButtonGhostTinted, ButtonGhostDanger:
		out.Variant = core.SystemButtonPlain
	default:
		if barKey.Use(cx) != nil {
			out.Variant = core.SystemButtonPlain
		}
	}
	// An icon alone stays in the middle of its square.
	out.FlushEnd = out.Variant == core.SystemButtonPlain && !alone && rowEndKey.Use(cx)
	if b.Variant != ButtonPrimary {
		fg := buttonLookFor(b.Variant).fg
		out.Tint = func() core.Color { return fg }
		if alone && b.Tint != nil {
			out.Tint = b.Tint
		}
	}
	return out
}

// system is the button as the platform's own.
func (b IconButton) system(cx *core.Scope) core.Node {
	size := b.Size
	if size == 0 {
		size = 34
		if touchForm(cx) {
			size = 44
		}
	}
	out := core.SystemButton{Icon: b.Icon, Symbol: b.Symbol, Label: b.Label, LabelFunc: b.LabelFunc, Tint: b.Tint, Disabled: b.Disabled, OnPress: b.OnPress,
		TestID: b.TestID, TestIDFunc: b.TestIDFunc, Style: systemLayout(mergeStyle(core.Style{Width: core.Pt(size), Height: core.Pt(size)}, b.Style))}
	switch b.Variant {
	case IconButtonGhost:
		out.Variant = core.SystemButtonPlain
	case IconButtonPrimary:
		// Its Tint is the glyph's color, which the system picks for its fill.
		out.Variant, out.Tint = core.SystemButtonProminent, nil
	default:
		if barKey.Use(cx) != nil {
			out.Variant = core.SystemButtonPlain
		}
	}
	return out
}

// system is the menu as the platform's own.
func (m Menu) system(cx *core.Scope) core.Node {
	b := m.Trigger.system(cx)
	b.Menu = func() []core.MenuItem { return systemMenuItems(m.Children) }
	b.OnPress, b.Disabled = nil, nil
	if m.Label != "" || m.LabelFunc != nil {
		b.Label, b.LabelFunc = m.Label, m.LabelFunc
	}
	b.TestID, b.TestIDFunc = m.TestID, nil
	return b
}

// systemMenuFits reports whether the system's menu can hold children.
func systemMenuFits(children []core.Node) bool {
	return !slices.ContainsFunc(children, func(n core.Node) bool {
		switch n := n.(type) {
		case nil, MenuSeparator:
			return false
		case MenuItem:
			return n.Leading != nil || n.Trailing != nil || n.NoCloseOnSelect
		case Submenu:
			return !systemMenuFits(n.Children)
		case core.Group:
			return !systemMenuFits(n)
		}
		return true
	})
}

// systemMenuItems are children, which systemMenuFits, as the system's menu has them.
func systemMenuItems(children []core.Node) []core.MenuItem {
	var items []core.MenuItem
	for _, n := range children {
		switch n := n.(type) {
		case MenuSeparator:
			items = append(items, core.MenuItem{Separator: true})
		case MenuItem:
			items = append(items, core.MenuItem{Label: textValue(n.Text, n.TextFunc), Icon: systemMenuIcon(n.Icon), Symbol: n.Symbol, Destructive: n.Variant == MenuItemDanger,
				Checkable: n.Checked != nil, Checked: is(n.Checked), Disabled: is(n.Disabled), OnSelect: selectOf(n.OnSelect)})
		case Submenu:
			it := core.MenuItem{Label: textValue(n.Text, n.TextFunc), Icon: systemMenuIcon(n.Icon), Symbol: n.Symbol}
			if is(n.Disabled) {
				it.Disabled = true
			} else {
				it.Items = systemMenuItems(n.Children)
			}
			items = append(items, it)
		case core.Group:
			items = append(items, systemMenuItems(n)...)
		}
	}
	return items
}

// selectOf is fn, or one that does nothing, as an item without one cannot be chosen.
func selectOf(fn func()) func() {
	if fn == nil {
		return func() {}
	}
	return fn
}

func systemMenuIcon(icon func() *core.SVG) core.MenuIcon {
	if icon == nil {
		return core.MenuIcon{}
	}
	return core.MenuIcon{SVG: icon()}
}

// barKey tells a control it stands in the system's header, whose glass holds the system's buttons that have no fill of their own, and what the header's TintColor is; nil elsewhere.
var barKey = core.NewKey[func() core.Color]("ui.bar", nil)

// rowEndKey tells a control it stands at the end of a FormRow, where the system's pop-up button has no glass of its own and ends where the row's values do.
var rowEndKey = core.NewKey("ui.rowEnd", false)

// system is the select as the platform's own pop-up button.
func (s Select[T]) system(cx *core.Scope) core.Node {
	options := func() []Option[T] {
		if s.OptionsFunc != nil {
			return s.OptionsFunc()
		}
		return s.Options
	}
	chosen := func(options []Option[T]) int {
		if s.Value == nil {
			return -1
		}
		v := s.Value()
		return slices.IndexFunc(options, func(o Option[T]) bool { return o.Value == v })
	}
	style := core.Style{}
	if touchForm(cx) {
		style.Height = core.Pt(SizeDefault.heightFor(true))
	}
	out := core.SystemButton{Ref: s.Ref, LabelledBy: s.LabelledBy, Invalid: s.Invalid, Disabled: s.Disabled, PopUp: true, TestID: s.TestID,
		AlignStart: s.Style.Width != (core.Length{}), Style: systemLayout(mergeStyle(style, s.Style)),
		TextFunc: func() string {
			options := options()
			if i := chosen(options); i >= 0 {
				return options[i].label()
			}
			return textValue(s.Placeholder, s.PlaceholderFunc)
		},
		Menu: func() []core.MenuItem {
			options := options()
			at := chosen(options)
			items := make([]core.MenuItem, len(options))
			for i, o := range options {
				items[i] = core.MenuItem{Label: o.label(), Checkable: true, Radio: true, Checked: i == at, Disabled: is(o.Disabled), OnSelect: func() {
					if s.OnChange != nil {
						s.OnChange(o.Value)
					}
				}}
			}
			return items
		}}
	// What it chooses for, before what is chosen, as the button's text is only the latter.
	if label, labelFunc := textBinding(s.Label, s.LabelFunc, "", nil); label != "" || labelFunc != nil {
		text := out.TextFunc
		out.LabelFunc = func() string {
			name, value := textValue(label, labelFunc), text()
			if name == "" || value == "" {
				return name + value
			}
			return name + ", " + value
		}
	}
	if tint := barKey.Use(cx); tint != nil {
		out.Variant, out.Tint = core.SystemButtonPlain, tint
	}
	if rowEndKey.Use(cx) {
		out.Variant, out.AlignStart, out.FlushEnd = core.SystemButtonPlain, false, true
		out.Style.Width = core.Length{}
		out.Tint = func() core.Color { return core.ColorTextMuted }
	}
	if invalid := s.Invalid; invalid != nil {
		tint := out.Tint
		out.Tint = func() core.Color {
			switch {
			case invalid():
				return core.ColorDanger
			case tint != nil:
				return tint()
			}
			return core.ColorText
		}
	}
	return out
}

// system is the tab list as the platform's own segmented control.
func (t Tabs[T]) system(cx *core.Scope) core.Node {
	options := func() []Option[T] {
		if t.OptionsFunc != nil {
			return t.OptionsFunc()
		}
		return t.Options
	}
	selected := func() int {
		if t.Value == nil {
			return 0
		}
		v := t.Value()
		return slices.IndexFunc(options(), func(o Option[T]) bool { return o.Value == v })
	}
	style := core.Style{}
	if !t.Equal {
		style.AlignSelf = core.AlignStart
	}
	return core.SystemSegmented{Label: t.Label, LabelFunc: t.LabelFunc, TestID: t.TestID, Style: systemLayout(mergeStyle(style, t.Style)), Selected: selected,
		Segments: func() []core.SystemSegment {
			options := options()
			out := make([]core.SystemSegment, len(options))
			for i, o := range options {
				out[i] = core.SystemSegment{Label: o.label(), Disabled: is(o.Disabled)}
				if o.Icon != nil {
					out[i].Icon = o.Icon()
				}
			}
			return out
		},
		OnChange: func(i int) {
			options := core.Untracked(cx, options)
			if t.OnChange != nil && i >= 0 && i < len(options) && i != core.Untracked(cx, selected) {
				t.OnChange(options[i].Value)
			}
		}}
}
