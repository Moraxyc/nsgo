package base

import (
	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/core"
)

// Popover shows content beside its trigger: pressing the trigger opens
// it, pressing outside or Escape closes it. On desktops a press outside
// goes on to what is under the pointer; on touch screens a transparent
// backdrop takes it, so it only closes the popover.
type Popover struct {
	Open         func() bool
	DefaultOpen  bool
	OnOpenChange func(open bool, reason Reason)
	OnOpen       func()
	OnClose      func()
	// OnCancel hears every attempt to close it, allowed or not.
	OnCancel func()
	// OnPosition reports where the popup went: the other side of Placement
	// when only that one had room, its frame and the room on that side.
	OnPosition func(core.OverlayPosition)
	// Disabled stops the trigger's presses and is reported to assistive
	// technology, as a Button's; its Tooltip still shows, and the app can
	// still open it.
	Disabled func() bool
	// OnPress, when set, hears a press on the trigger that would open the
	// popover, before it opens, and keeps it closed by returning false: a
	// trigger that runs its action at once in some states and asks first
	// in others.
	OnPress func() bool

	Placement             core.Placement
	Align                 core.Align
	Offset, Margin        core.Points
	NoCloseOnEscape       bool
	NoCloseOnPressOutside bool

	Class          string // the trigger's
	Style          core.Style
	StyleFunc      func() core.Style
	PopupClass     string
	PopupStyle     core.Style
	PopupStyleFunc func() core.Style
	// StartingStyle styles the popup in its first frame and EndingStyle
	// as it goes (popupMotion); they merge over PopupStyle, and their
	// classes are important.
	StartingClass string
	StartingStyle core.Style
	EndingClass   string
	EndingStyle   core.Style
	Trigger       core.Node
	Children      []core.Node
	Label         string
	LabelFunc     func() string
	// PopupLabel names the popup for assistive technology; PopupLabelFunc
	// replaces PopupLabel and follows the signals it reads.
	PopupLabel     string
	PopupLabelFunc func() string
	TestID         string
	// OnLayout, OnFocusIn, OnFocusOut and Tooltip are its view's, as a core.View's.
	OnLayout              func(core.Bounds)
	OnFocusIn, OnFocusOut func()
	Tooltip               core.Node
}

// Render implements core.Node.
func (p Popover) Render(cx *core.Scope) core.Node {
	st := newPopup(cx, p.Open, p.DefaultOpen, p.OnOpenChange, p.OnOpen, p.OnClose)
	st.onCancel = p.OnCancel
	anchor, panel := new(core.Ref), new(core.Ref)
	st.focusBack(cx, anchor, panel)
	m := newPopupMotion(cx, st.open, parts.Part{Class: p.StartingClass, Style: p.StartingStyle},
		parts.Part{Class: p.EndingClass, Style: p.EndingStyle})
	st.lifecycle(cx, m.shown.Get)
	outside := func() { st.cancel(ReasonPressOutside, p.NoCloseOnPressOutside) }
	around := popupBar(cx)
	return core.Group{
		barTrigger(cx, around, core.View{Ref: anchor, Class: p.Class, Style: p.Style, StyleFunc: p.StyleFunc, Label: p.Label, LabelFunc: p.LabelFunc, TestID: p.TestID, OnLayout: p.OnLayout, OnFocusIn: p.OnFocusIn, OnFocusOut: p.OnFocusOut, Tooltip: p.Tooltip, Role: core.RoleButton,
			Expanded: st.open, ShowsExpanded: true, Disabled: p.Disabled,
			OnPress: func(core.PressEvent) {
				if p.OnPress != nil && !core.Untracked(cx, st.open) && !p.OnPress() {
					return
				}
				st.set(!st.open(), ReasonTriggerPress)
			},
			Children: []core.Node{p.Trigger}}),
		core.Show{When: m.shown.Get, Then: func(cx *core.Scope) core.Node {
			popup := m.overlay(core.Overlay{
				Anchor: anchor, AnchorContent: true, Placement: p.Placement, Align: p.Align, Offset: p.Offset, Margin: p.Margin,
				Children: p.Children, Role: core.RoleDialog, Label: p.PopupLabel, LabelFunc: p.PopupLabelFunc, OnPosition: p.OnPosition, Ref: panel,
				OnCancel: func() { st.cancel(ReasonCancel, p.NoCloseOnEscape) },
			}, parts.Of(p.PopupClass, p.PopupStyle, p.PopupStyleFunc))
			if core.Untracked(cx, cx.Env().Desktop) {
				popup.OnPressOutside = func(core.Point) { outside() }
				return popup
			}
			if p.NoCloseOnPressOutside {
				return popup
			}
			// The backdrop leaves as the popover closes, so a press goes
			// on while it goes.
			return core.Group{core.Show{When: st.open, Then: func(*core.Scope) core.Node { return touchBackdrop(anchor, outside) }}, popup}
		}},
	}
}

// touchBackdrop is a transparent layer over the root view that takes a
// press outside a popup on a touch screen, so it goes no further. Over
// trigger, nil for none, it is the trigger's, which the second press of a
// double tap closes.
func touchBackdrop(trigger *core.Ref, press func()) core.Node {
	backdrop := parts.Backdrop(core.View{Style: parts.Fill}, press)
	ignoring := backdrop.OnPress
	backdrop.OnPress = func(e core.PressEvent) {
		if e.Carried && trigger != nil {
			if b, ok := trigger.Bounds(); ok && b.Contains(e.PagePosition) {
				press()
				return
			}
		}
		ignoring(e)
	}
	return core.Overlay{
		Style:                       parts.Cover,
		AccessibilityElementsHidden: func() bool { return true },
		Children:                    []core.Node{backdrop},
	}
}
