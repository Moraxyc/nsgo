package base

import (
	"slices"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/base/internal/sheet"
	"github.com/nsgo-dev/nsgo/core"
)

// Sheet is a panel at an edge of the app (Side) over a backdrop that
// covers the rest and takes its presses, on top of everything in its root
// view, the same on every device. It slides in from its edge as the
// backdrop fades in, and back out as it closes, at once when the user
// asked for less motion; OnOpen and OnClose follow the motion's end. A
// press on the backdrop, Escape and back close it, and with
// CloseOnSwipe a bottom sheet follows a downward drag and closes on a
// release past 30% of its height or 800 points a second. While
// Env.KeyboardHeight is positive, a bottom sheet lifts above the
// keyboard, subtracts the keyboard height from its bottom safe-area
// inset, caps its maximum height to the remaining height below the top
// safe area, and calls Scope.DismissKeyboard when closing. A sheet that
// opens while the keyboard is up takes it from what is behind: a field
// inside with AutoFocus gets it, else it is dismissed.
//
// A bottom sheet given Detents rests at one of those heights, as tall as
// the largest and lower for a smaller one: a drag moves it between them,
// following the finger and above the largest with resistance, and a
// release springs it to the nearest, or on to the next one a flick points
// to; past the smallest it closes when CloseOnSwipe allows. While the
// software keyboard is up it rests at the largest. Its detents resolve
// against the layer it is presented in, the viewport on the web.
//
// Once it starts to close, presses on its backdrop, Escape and back do
// nothing more.
type Sheet struct {
	Open         func() bool
	DefaultOpen  bool
	OnOpenChange func(open bool, reason Reason)
	OnOpen       func()
	OnClose      func()
	OnCancel     func()
	// OnConfirm is the default action, as Dialog's: Return runs it while the sheet is open, then asks to close with ReasonSelect.
	OnConfirm func()
	// NoAutoFocus opens it with no control focused. Without it, on desktops, its first enabled control takes the keyboard focus, unless the app focuses another as it opens or OnConfirm is set, whose Return a focused control would keep.
	NoAutoFocus bool

	// Side is the edge the panel sits on; the bottom by default.
	Side                   core.Placement
	NoCloseOnEscape        bool
	NoCloseOnBackdropPress bool
	CloseOnSwipe           bool
	// Detents are the heights a bottom sheet rests at; none: as tall as
	// its content.
	Detents []SheetDetent
	// Detent is the detent it rests at, controlled: set it in
	// OnDetentChange. Without it the sheet keeps its own, from
	// DefaultDetent. One not among Detents, as the zero value, is the
	// smallest.
	Detent         func() SheetDetent
	DefaultDetent  SheetDetent
	OnDetentChange func(SheetDetent)
	// Grabber shows a handle at the top of the panel, before Children:
	// a press moves the sheet to its next larger detent (after the
	// largest, the smallest), and screen readers adjust it, named by
	// GrabberLabel. It looks like nothing: style it, or put a look in
	// GrabberContent.
	Grabber          bool
	GrabberClass     string
	GrabberStyle     core.Style
	GrabberStyleFunc func() core.Style
	GrabberContent   []core.Node
	GrabberLabel     string
	GrabberLabelFunc func() string
	// BackdropStyle styles the backdrop, which fades with the panel: give
	// it a translucent background.
	BackdropClass     string
	BackdropStyle     core.Style
	BackdropStyleFunc func() core.Style
	PopupClass        string
	PopupStyle        core.Style
	PopupStyleFunc    func() core.Style
	// StartingStyle and EndingStyle style the panel while it enters and leaves; include a Transition in the style for custom timing.
	StartingClass string
	StartingStyle core.Style
	EndingClass   string
	EndingStyle   core.Style
	// Class and Style style the layer that holds the backdrop and the
	// panel, which covers the root view.
	Class     string
	Style     core.Style
	StyleFunc func() core.Style
	// Children are the content, made on each opening.
	Children []core.Node
	// Label names the sheet for screen readers, a dialog, and AccessibilityDescription is read after it.
	Label                        string
	LabelFunc                    func() string
	AccessibilityDescription     string
	AccessibilityDescriptionFunc func() string
	// Role is what screen readers announce it as, RoleDialog when 0 or RoleAlertDialog for one asking for an answer, as Dialog's.
	Role core.Role
	// Busy says the sheet is still loading, as Dialog's.
	Busy   func() bool
	TestID string
	// TestIDFunc replaces TestID and follows the signals it reads.
	TestIDFunc func() string
}

// Render implements core.Node.
func (s Sheet) Render(cx *core.Scope) core.Node {
	st := newPopup(cx, s.Open, s.DefaultOpen, s.OnOpenChange, s.OnOpen, s.OnClose)
	st.onCancel = s.OnCancel
	role := s.Role
	if role == core.RoleNone {
		role = core.RoleDialog
	}
	side := s.Side
	if side == core.PlaceDefault {
		side = core.PlaceBottom
	}
	m := sheet.NewMotion(cx, st.open, side)
	st.lifecycle(cx, m.There)
	panelRef := new(core.Ref)
	panelFocused := core.NewSignal(cx, false)
	st.focusBackWhenHeld(cx, st.open, nil, nil, panelRef, func() bool {
		return panelFocused.GetUntracked() && (panelRef.HoldsFocus() || core.FocusedRef(cx) == nil)
	})
	// Once it closes, it is in the tree only for its motion out: the
	// user's attempts to close it again are nothing.
	cancel := func(r Reason, keep bool) {
		if core.Untracked(cx, st.open) {
			st.cancel(r, keep)
		}
	}
	var focusPending bool
	scheduleFocus := func() {
		if !focusPending {
			return
		}
		focusPending = false
		cx.Post(func() {
			if core.Untracked(cx, st.open) && panelRef.FocusOpened() {
				panelFocused.Set(true)
			}
		})
	}
	content := make([]core.Node, 0, len(s.Children)+1)
	content = append(content, core.Func(func(gcx *core.Scope) core.Node {
		// While focus is elsewhere, Tab enters the open sheet instead of
		// moving through the page under its backdrop.
		return core.Show{When: func() bool {
			return gcx.Env().Idiom() == core.IdiomDesktop && st.open() && !panelFocused.Get()
		}, Then: func(kcx *core.Scope) core.Node {
			move := func(dir core.FocusDirection) {
				if core.MoveFocusWithin(kcx, panelRef, dir, true) {
					panelFocused.Set(true)
				}
			}
			kcx.OnKeyWith("tab", core.KeyOptions{When: core.KeyAlways}, func() { move(core.FocusDirNext) })
			kcx.OnKeyWith("shift+tab", core.KeyOptions{When: core.KeyAlways}, func() { move(core.FocusDirPrev) })
			return nil
		}}
	}))
	content = append(content, s.Children...)
	l := sheet.Layer{Motion: m, Side: side, PanelRef: panelRef,
		OnFocusIn: func() {
			if !panelFocused.GetUntracked() {
				panelFocused.Set(true)
			}
		},
		// A press on the backdrop blurs the focused control, leaving none
		// until the sheet restores what had it; another control outside
		// took the focus for the app.
		OnFocusOut: func() {
			if core.FocusedRef(cx) != nil && panelFocused.GetUntracked() {
				panelFocused.Set(false)
			}
		},
		LaidOut:  scheduleFocus,
		Starting: parts.Of(s.StartingClass, s.StartingStyle, nil), Ending: parts.Of(s.EndingClass, s.EndingStyle, nil), Backdrop: parts.Of(s.BackdropClass, s.BackdropStyle, s.BackdropStyleFunc),
		BackdropPress: func() { cancel(ReasonBackdropPress, s.NoCloseOnBackdropPress) },
		Panel:         parts.Of(s.PopupClass, s.PopupStyle, s.PopupStyleFunc),
		Swipe:         s.CloseOnSwipe && side == core.PlaceBottom,
		Swiped:        func() { cancel(ReasonSwipe, false) },
		Cancel:        func() { cancel(ReasonCancel, s.NoCloseOnEscape) },
		Confirm:       st.confirm(s.OnConfirm),
		Role:          role, Label: s.Label, LabelFunc: s.LabelFunc, AccessibilityDescription: s.AccessibilityDescription,
		AccessibilityDescriptionFunc: s.AccessibilityDescriptionFunc, Busy: s.Busy, TestID: s.TestID, TestIDFunc: s.TestIDFunc, Content: content,
		Layer: parts.Of(s.Class, s.Style, s.StyleFunc)}
	if s.Grabber {
		l.Grabber = &sheet.Grabber{Part: parts.Of(s.GrabberClass, s.GrabberStyle, s.GrabberStyleFunc), Content: s.GrabberContent,
			Label: s.GrabberLabel, LabelFunc: s.GrabberLabelFunc}
	}
	if len(s.Detents) > 0 {
		s.detents(cx, &l)
	}
	var wasOpen bool
	cx.Effect(func() {
		isOpen := st.open()
		if isOpen && !wasOpen {
			if panelFocused.GetUntracked() {
				panelFocused.Set(false)
			}
			if !s.NoAutoFocus && s.OnConfirm == nil && cx.Env().Idiom() == core.IdiomDesktop {
				// As an opening dialog, a desktop sheet takes the focus to
				// its first enabled control once it has mounted and laid
				// out, after what the app asks for while rendering it
				// (Button.AutoFocus, Ref.Focus). A panel opened again on
				// its way out is laid out already.
				focusPending = true
				if b, ok := panelRef.Frame(); ok && (b.Size.Width > 0 || b.Size.Height > 0) {
					scheduleFocus()
				}
			}
		}
		if !isOpen {
			focusPending = false
		}
		wasOpen = isOpen
	})
	return l.Node()
}

// detents gives l the sheet's detents and keeps the one it rests at.
func (s Sheet) detents(cx *core.Scope, l *sheet.Layer) {
	list := slices.Clone(s.Detents)
	detent := s.Detent
	var own *core.Signal[SheetDetent]
	if detent == nil {
		own = core.NewSignal(cx, s.DefaultDetent)
		detent = own.Get
	}
	l.Detents = func(screen, room core.Points) []core.Points {
		h := make([]core.Points, len(list))
		for i, d := range list {
			h[i] = d.height(screen, room)
		}
		return h
	}
	l.Detent = func() int { return slices.Index(list, detent()) }
	l.DetentChange = func(i int) {
		next := list[i]
		if s.OnDetentChange != nil {
			s.OnDetentChange(next)
		}
		if own != nil {
			own.Set(next)
		}
	}
}

// SheetDetent is a height a bottom Sheet rests at: DetentMedium,
// DetentLarge, DetentHeight or DetentFraction. Its zero value is none.
type SheetDetent struct {
	kind  detentKind
	value float64
}

type detentKind uint8

const (
	_ detentKind = iota
	detentMedium
	detentLarge
	detentHeight
	detentFraction
)

var (
	// DetentMedium is half the viewport's height, as UIKit's medium
	// detent.
	DetentMedium = SheetDetent{kind: detentMedium}
	// DetentLarge is all the room below the top safe area.
	DetentLarge = SheetDetent{kind: detentLarge}
)

// DetentHeight is a detent h points tall.
func DetentHeight(h core.Points) SheetDetent {
	return SheetDetent{kind: detentHeight, value: float64(h)}
}

// DetentFraction is a detent of the share f (0 to 1) of the room below
// the top safe area.
func DetentFraction(f float64) SheetDetent { return SheetDetent{kind: detentFraction, value: f} }

// Height returns the height DetentHeight made the detent of, and false for any other detent. With Fraction and comparisons to DetentMedium and DetentLarge it tells every detent apart, so an app can save the one OnDetentChange reports and make it again.
func (d SheetDetent) Height() (core.Points, bool) {
	if d.kind != detentHeight {
		return 0, false
	}
	return core.Points(d.value), true
}

// Fraction returns the share of the room DetentFraction made the detent of, as given, and false for any other detent.
func (d SheetDetent) Fraction() (float64, bool) {
	if d.kind != detentFraction {
		return 0, false
	}
	return d.value, true
}

// height is the detent's in a viewport screen tall with room below its
// top safe area, within that room.
func (d SheetDetent) height(screen, room core.Points) core.Points {
	room = max(room, 0)
	var h core.Points
	switch d.kind {
	case detentMedium:
		h = screen / 2
	case detentLarge:
		h = room
	case detentHeight:
		h = core.Points(d.value)
	case detentFraction:
		h = room * core.Points(min(max(d.value, 0), 1))
	}
	return min(max(h, 0), room)
}
