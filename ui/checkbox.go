package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Checkbox is checked, unchecked or indeterminate, with Text or the app's
// Children beside its box.
type Checkbox struct {
	// Ref and LabelledBy are the control view's, as a core.View's.
	Ref        *core.Ref
	LabelledBy []*core.Ref
	Invalid    func() bool
	Checked    func() bool
	// Indeterminate is neither checked nor unchecked, as "select all" over
	// a partial selection; a press then asks for checked.
	Indeterminate func() bool
	Disabled      func() bool
	// OnChange receives the value a press asks for.
	OnChange func(checked bool)
	// OnChangeEvent receives the requested value and the originating press, including its modifier keys. When set, it replaces OnChange.
	OnChangeEvent func(checked bool, press core.PressEvent)
	Text          string
	TextFunc      func() string
	// Children replace Text.
	Children []core.Node
	// Label is what assistive technology reads, Text when empty.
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
	Style      core.Style
	// OnFocusIn and OnFocusOut are base.Checkbox's.
	OnFocusIn, OnFocusOut func()
}

// Render implements core.Node.
func (c Checkbox) Render(cx *core.Scope) core.Node {
	var face func() core.Style
	if c.Disabled != nil && (c.Checked != nil || c.Indeterminate != nil) {
		checked, indet := c.Checked, c.Indeterminate
		face = func() core.Style {
			if is(checked) || is(indet) {
				if cx.Dark() {
					return checkboxFaceOnDark
				}
				return checkboxFaceOnLight
			}
			return checkboxFace(cx)
		}
	} else {
		face = func() core.Style { return checkboxFace(cx) }
	}
	label, labelFunc := textBinding(c.Label, c.LabelFunc, c.Text, c.TextFunc)
	return base.Checkbox{OnFocusIn: c.OnFocusIn, OnFocusOut: c.OnFocusOut, Ref: c.Ref, LabelledBy: c.LabelledBy, Invalid: c.Invalid, Checked: c.Checked, Indeterminate: c.Indeterminate, Disabled: c.Disabled, OnChange: c.OnChange, OnChangeEvent: c.OnChangeEvent,
		Style:          mergeStyle(selectionRowFocused, c.Style),
		IndicatorStyle: checkboxBoxStyle, IndicatorStyleFunc: face,
		Indicator: checkboxIndicatorView,
		Children:  selectionLabel(cx, c.Text, c.TextFunc, c.Children), Label: label, LabelFunc: labelFunc, Hint: c.Hint, HintFunc: c.HintFunc, KeyShortcuts: c.KeyShortcuts, KeyShortcutsFunc: c.KeyShortcutsFunc, TestID: c.TestID, TestIDFunc: c.TestIDFunc}
}

// checkboxOn is the box while it is checked, checkboxOnDisabled while it is disabled as well, as only Disabled applies then, and checkboxHover while the pointer is over what it belongs to.
var (
	checkboxOn         = &core.Style{Background: ColorAccentFill, BorderColor: ColorAccentFill}
	checkboxOnDisabled = &core.Style{Background: ColorAccentFill, BorderColor: ColorAccentFill, Opacity: core.Alpha(0.45)}
	checkboxHover      = &core.Style{BorderColor: ColorFaint}

	displayFlexStyle      = core.Style{Display: core.DisplayFlex}
	checkboxDisabledStyle = core.Style{Opacity: core.Alpha(0.45)}
	checkboxCheckGroup    = core.GroupStyle{Name: selectionGroup, Checked: &displayFlexStyle}
	checkboxDashGroup     = core.GroupStyle{Name: selectionGroup, Indeterminate: &displayFlexStyle}
	checkboxBoxGroup      = core.GroupStyle{Name: selectionGroup, Hover: checkboxHover}
	checkboxBoxStyle      = core.Style{Disabled: &checkboxDisabledStyle, GroupStyle: &checkboxBoxGroup, Checked: checkboxOn, Indeterminate: checkboxOn, AriaInvalid: &invalidRimStyle}
	checkboxCheckView     = core.View{Style: core.Style{Display: core.DisplayNone, GroupStyle: &checkboxCheckGroup}, Children: []core.Node{CheckMark{}}}
	checkboxDashView      = core.View{Style: core.Style{Width: core.Pt(iconSize / 2), Height: core.Pt(2), CornerRadius: 1, Background: core.ColorAccentText, Display: core.DisplayNone, GroupStyle: &checkboxDashGroup}}
	checkboxIndicatorView = core.Group{checkboxCheckView, checkboxDashView}

	checkboxFaceLight = core.Style{Width: core.Pt(iconSize), Height: core.Pt(iconSize), CornerRadius: RadiusSmall, BorderWidth: 1,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Transition: quick,
		BorderColor: ColorFieldBorder, Background: ColorField, Color: core.ColorAccentText, Shadows: lightFinishes.raised.Shadows}
	checkboxFaceDark = core.Style{Width: core.Pt(iconSize), Height: core.Pt(iconSize), CornerRadius: RadiusSmall, BorderWidth: 1,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Transition: quick,
		BorderColor: ColorFieldBorder, Background: ColorField, Color: core.ColorAccentText, Shadows: darkFinishes.raised.Shadows}
	checkboxFaceOnLight = core.Style{Width: core.Pt(iconSize), Height: core.Pt(iconSize), CornerRadius: RadiusSmall, BorderWidth: 1,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Transition: quick,
		BorderColor: ColorFieldBorder, Background: ColorField, Color: core.ColorAccentText, Shadows: lightFinishes.raised.Shadows,
		Disabled: checkboxOnDisabled}
	checkboxFaceOnDark = core.Style{Width: core.Pt(iconSize), Height: core.Pt(iconSize), CornerRadius: RadiusSmall, BorderWidth: 1,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Transition: quick,
		BorderColor: ColorFieldBorder, Background: ColorField, Color: core.ColorAccentText, Shadows: darkFinishes.raised.Shadows,
		Disabled: checkboxOnDisabled}
	defaultCheckMarkCanvas = core.Canvas{
		Style: core.Style{Width: core.Pt(iconSize - 4), Height: core.Pt(iconSize - 4)},
		Draw:  drawCheckMark,
	}
)

func drawCheckMark(d *core.Drawing, s core.Size) {
	scale := float32(min(s.Width, s.Height)) / 24
	var p core.Path
	p.MoveTo(20*scale, 6*scale)
	p.LineTo(9*scale, 17*scale)
	p.LineTo(4*scale, 12*scale)
	d.SetStrokeColor(core.CurrentColor)
	d.SetLineWidth(2 * scale)
	d.SetLineCap(core.CapRound)
	d.SetLineJoin(core.JoinRound)
	d.StrokePath(&p)
}

// checkboxFace is the unchecked box, its text color the mark's.
func checkboxFace(cx *core.Scope) core.Style {
	return checkboxFaceFor(cx.Dark())
}

func checkboxFaceFor(dark bool) core.Style {
	if dark {
		return checkboxFaceDark
	}
	return checkboxFaceLight
}

// CheckboxBox is the look of Checkbox's box where cx is, for a pressable box
// another component owns: filled while that is selected, with a CheckMark in
// it. Read it in a StyleFunc.
func CheckboxBox(cx *core.Scope) core.Style {
	s := checkboxFace(cx)
	s.Selected, s.Hover = checkboxOn, checkboxHover
	return s
}

// CheckMark is the mark in a checked Checkbox's box, in the text's color.
type CheckMark struct {
	// Size is 12 when 0.
	Size core.Points
}

// Render implements core.Node.
func (m CheckMark) Render(*core.Scope) core.Node {
	if m.Size == 0 || m.Size == iconSize-4 {
		return defaultCheckMarkCanvas
	}
	return core.Canvas{
		Style: core.Style{Width: core.Pt(m.Size), Height: core.Pt(m.Size)},
		Draw:  drawCheckMark,
	}
}

// taskCheckMark is the mark in a task item's box where ui draws documents.
func taskCheckMark(_ *core.Scope, checked func() bool) core.Node {
	return core.Show{When: checked, Then: func(*core.Scope) core.Node { return CheckMark{} }}
}
