package base

import "github.com/nsgo-dev/nsgo/core"

// Checkbox is checked, unchecked or indeterminate: an option, an item of a
// selection, a "select all". Its parts are the indicator, the box holding
// the app's Indicator mark, then its children, the label assistive
// technology reads.
type Checkbox struct {
	// Ref and LabelledBy are the control view's, as a core.View's.
	Ref        *core.Ref
	LabelledBy []*core.Ref
	// Invalid is core.View.Invalid, for accessibility and aria-invalid styles.
	Invalid func() bool
	Checked func() bool
	// Indeterminate is neither checked nor unchecked, over Checked while
	// it holds; a press then asks for checked.
	Indeterminate func() bool
	Disabled      func() bool
	// OnChange receives the value a press asks for: true from unchecked
	// and indeterminate, false from checked. The checkbox shows what
	// Checked returns.
	OnChange func(checked bool)
	// OnChangeEvent receives the requested value and the originating press, including its modifier keys. When set, it replaces OnChange.
	OnChangeEvent func(checked bool, press core.PressEvent)
	// Role is what it is for assistive technology; RoleCheckbox when 0.
	Role core.Role

	Class              string
	Style              core.Style
	StyleFunc          func() core.Style
	IndicatorClass     string
	IndicatorStyle     core.Style
	IndicatorStyleFunc func() core.Style
	// Indicator is the mark inside the indicator, which the app shows by
	// the value it owns.
	Indicator core.Node
	Children  []core.Node
	Label     string
	LabelFunc func() string
	Hint      string
	HintFunc  func() string
	// KeyShortcuts tells assistive technology which keys press it, as core.View's; it binds none.
	KeyShortcuts     string
	KeyShortcutsFunc func() string
	TestID           string
	// TestIDFunc replaces TestID and follows the signals it reads.
	TestIDFunc func() string
	// HitSlop is how far outside the checkbox presses count.
	HitSlop core.Edges
	// OnLayout, OnFocusIn, OnFocusOut and Tooltip are its view's, as a core.View's.
	OnLayout              func(core.Bounds)
	OnFocusIn, OnFocusOut func()
	Tooltip               core.Node
}

// Render implements core.Node.
func (c Checkbox) Render(*core.Scope) core.Node {
	role := c.Role
	if role == core.RoleNone {
		role = core.RoleCheckbox
	}
	// Indeterminate wins over checked, as gpui-base's CheckboxState holds
	// one of the three.
	shows := func() core.PartStates {
		mixed := is(c.Indeterminate)
		return core.PartStates{Checked: is(c.Checked) && !mixed, Indeterminate: mixed, Disabled: is(c.Disabled), Invalid: is(c.Invalid)}
	}
	var mark []core.Node
	if c.Indicator != nil {
		mark = []core.Node{c.Indicator}
	}
	checked := c.Checked
	if c.Indeterminate != nil {
		checked = func() bool { return is(c.Checked) && !is(c.Indeterminate) }
	}
	children := make([]core.Node, 1+len(c.Children))
	children[0] = core.View{Class: c.IndicatorClass, Style: c.IndicatorStyle, StyleFunc: c.IndicatorStyleFunc,
		PartStates: shows, Children: mark}
	copy(children[1:], c.Children)
	return core.View{Class: c.Class, Style: c.Style, StyleFunc: c.StyleFunc, Ref: c.Ref, LabelledBy: c.LabelledBy, Role: role, Label: c.Label, LabelFunc: c.LabelFunc, Hint: c.Hint, HintFunc: c.HintFunc, KeyShortcuts: c.KeyShortcuts, KeyShortcutsFunc: c.KeyShortcutsFunc,
		TestID: c.TestID, TestIDFunc: c.TestIDFunc, OnLayout: c.OnLayout, OnFocusIn: c.OnFocusIn, OnFocusOut: c.OnFocusOut, Tooltip: c.Tooltip, HitSlop: c.HitSlop, Disabled: c.Disabled, Invalid: c.Invalid, Indeterminate: c.Indeterminate,
		Checked: checked,
		OnPress: func(e core.PressEvent) {
			next := is(c.Indeterminate) || !is(c.Checked)
			if c.OnChangeEvent != nil {
				c.OnChangeEvent(next, e)
			} else if c.OnChange != nil {
				c.OnChange(next)
			}
		},
		Children: children}
}
