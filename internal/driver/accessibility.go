package driver

// AccessibilityValue is a range's or a textual element's value
// (accessibilityValue). The zero value is no value.
type AccessibilityValue struct {
	// Min, Max and Now are a range, when Max is above Min: a slider's or
	// a progress bar's.
	Min, Max, Now float32
	// NoNow leaves a range without its current value, as an indeterminate
	// progress bar's.
	NoNow bool
	// Text is read instead of Now, or alone without a range.
	Text string
}

// IsRange reports whether v is a range.
func (v AccessibilityValue) IsRange() bool { return v.Max > v.Min }

// AccessibilityAction is an action assistive technology offers on an
// element; OnAccessibilityAction receives its Name.
type AccessibilityAction struct {
	// Name is a standard action (ActionActivate and the others), which
	// the screen reader performs with its own gesture or key, or a custom
	// action's name.
	Name string
	// Label is what a custom action is called in the screen reader's
	// actions menu; Name when empty.
	Label string
}

// Standard accessibility actions.
const (
	// ActionActivate replaces the press a screen reader's double tap or
	// VO-Space makes.
	ActionActivate = "activate"
	// ActionIncrement and ActionDecrement adjust an adjustable element:
	// a swipe up or down on iOS, TalkBack's volume keys, VO-Up and Down.
	ActionIncrement = "increment"
	ActionDecrement = "decrement"
	// ActionLongPress replaces a long press (Android).
	ActionLongPress = "longpress"
	// ActionExpand and ActionCollapse change an expandable element
	// (Android).
	ActionExpand   = "expand"
	ActionCollapse = "collapse"
	// ActionEscape is VoiceOver's two-finger scrub on iOS, AXCancel on
	// macOS and Escape on the web.
	ActionEscape = "escape"
	// ActionMagicTap is VoiceOver's two-finger double tap (iOS).
	ActionMagicTap = "magicTap"
	// ActionScroll scrolls a canvas node or container forward or into view.
	ActionScroll = "scroll"
	// ActionDismiss dismisses a dialog, popup, toast or canvas overlay.
	ActionDismiss = "dismiss"
)

// IsStandardAction reports whether name is one of the standard actions,
// which platforms map to their own gestures rather than list as custom
// actions.
func IsStandardAction(name string) bool {
	switch name {
	case ActionActivate, ActionIncrement, ActionDecrement, ActionLongPress,
		ActionExpand, ActionCollapse, ActionEscape, ActionMagicTap,
		ActionScroll, ActionDismiss:
		return true
	}
	return false
}

// CheckedState is the tri-state checked value of a checkable CanvasNode.
// The zero value is unset.
type CheckedState uint8

const (
	CheckedUnset CheckedState = iota
	CheckedFalse
	CheckedTrue
	CheckedMixed
)

// ExpandedState is whether an expandable CanvasNode is collapsed or expanded.
// The zero value is unset (not expandable).
type ExpandedState uint8

const (
	ExpandedUnset ExpandedState = iota
	ExpandedFalse
	ExpandedTrue
)

// CanvasAction is a bitmask of assistive-technology actions a CanvasNode offers.
type CanvasAction uint8

const (
	CanvasActionActivate CanvasAction = 1 << iota
	CanvasActionIncrement
	CanvasActionDecrement
	CanvasActionScroll
	CanvasActionDismiss
)

// Has reports whether a includes action.
func (a CanvasAction) Has(action CanvasAction) bool { return a&action != 0 }

// Name returns the standard action name for a single CanvasAction bit, or "".
func (a CanvasAction) Name() string {
	switch a {
	case CanvasActionActivate:
		return ActionActivate
	case CanvasActionIncrement:
		return ActionIncrement
	case CanvasActionDecrement:
		return ActionDecrement
	case CanvasActionScroll:
		return ActionScroll
	case CanvasActionDismiss:
		return ActionDismiss
	}
	return ""
}

// CanvasActionByName returns the CanvasAction bit for a standard canvas action
// name, or 0 for an unrecognized name.
func CanvasActionByName(name string) CanvasAction {
	switch name {
	case ActionActivate:
		return CanvasActionActivate
	case ActionIncrement:
		return CanvasActionIncrement
	case ActionDecrement:
		return CanvasActionDecrement
	case ActionScroll:
		return CanvasActionScroll
	case ActionDismiss:
		return CanvasActionDismiss
	}
	return 0
}

// Accessible says whether a view is one element for assistive technology.
type Accessible uint8

const (
	// AccessibleAuto leaves it to the platform: views with a role, a
	// label or a press handler are elements.
	AccessibleAuto Accessible = iota
	// AccessibleYes makes the view one element: its descendants are not
	// exposed separately, and without a label it reads their text.
	AccessibleYes
	// AccessibleNo makes the view no element; its descendants still are.
	AccessibleNo
)

// LiveRegion says how screen readers announce changes of a view's label
// and text (accessibilityLiveRegion). Android and the web announce them
// natively; macOS and iOS announce a changed label or text themselves.
type LiveRegion uint8

const (
	LiveRegionNone LiveRegion = iota
	// LiveRegionPolite is announced when the user is idle.
	LiveRegionPolite
	// LiveRegionAssertive interrupts what is being read.
	LiveRegionAssertive
)

// AccessibilityOrientation is the axis an element runs along for screen
// readers (aria-orientation): a slider's track. The zero value reports
// none.
type AccessibilityOrientation uint8

const (
	AccessibilityOrientationNone AccessibilityOrientation = iota
	AccessibilityHorizontal
	AccessibilityVertical
)

// AccessibilityCurrent marks the current item of a set for screen readers (ARIA's aria-current): a pagination's page, a wizard's step. The zero value marks none.
type AccessibilityCurrent uint8

const (
	AccessibilityCurrentNone AccessibilityCurrent = iota
	// AccessibilityCurrentTrue is the current item of a set of no particular kind.
	AccessibilityCurrentTrue
	// AccessibilityCurrentPage is the current page: a pagination's, a breadcrumb's last link.
	AccessibilityCurrentPage
	// AccessibilityCurrentStep is the current step of a process.
	AccessibilityCurrentStep
	// AccessibilityCurrentLocation is the current place in a map or a flow chart.
	AccessibilityCurrentLocation
	// AccessibilityCurrentDate is a calendar's current date.
	AccessibilityCurrentDate
	// AccessibilityCurrentTime is a timetable's current time.
	AccessibilityCurrentTime
)

// String returns c's aria-current token, such as "page", or "" for none.
func (c AccessibilityCurrent) String() string {
	switch c {
	case AccessibilityCurrentTrue:
		return "true"
	case AccessibilityCurrentPage:
		return "page"
	case AccessibilityCurrentStep:
		return "step"
	case AccessibilityCurrentLocation:
		return "location"
	case AccessibilityCurrentDate:
		return "date"
	case AccessibilityCurrentTime:
		return "time"
	}
	return ""
}

// HasAction reports whether p offers the action named name.
func (p *ViewProps) HasAction(name string) bool {
	for _, a := range p.ActionList() {
		if a.Name == name {
			return true
		}
	}
	return false
}

// ActionList returns p's actions.
func (p *ViewProps) ActionList() []AccessibilityAction {
	if p.Actions == nil {
		return nil
	}
	return *p.Actions
}

// ControlsList returns the mounted elements this view controls, in declared order.
func (p *ViewProps) ControlsList() []NodeID {
	if p.Controls == nil {
		return nil
	}
	return *p.Controls
}

// IsRow reports whether r is a row, or a cell, of a role that HoldsRows.
func (r Role) IsRow() bool {
	return r == RoleOption || r == RoleTreeItem || r == RoleRow || r == RoleCell
}

// HoldsRows reports whether a view of r may keep the keyboard focus while its keys act on a row in it.
func (r Role) HoldsRows() bool {
	return r == RoleListbox || r == RoleTree || r == RoleGrid || r == RoleTreeGrid || r == RoleTable
}
