package base

import (
	"time"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/base/internal/sheet"
	"github.com/nsgo-dev/nsgo/core"
)

// Popups (Popover, Tooltip, Menu, ContextMenu, Dialog, Sheet) share one
// contract, NSH's: Open makes them controlled and DefaultOpen starts them
// open otherwise; OnOpenChange reports each request that would change
// what is shown, with its reason, and a controlled popup shows what Open
// returns. OnOpen and OnClose follow it being shown and gone. OnCancel
// hears every attempt to close it (Escape or back, a press outside or on
// the backdrop, a sheet's swipe), and NoCloseOn... flags keep it open on that attempt.

// Reason is why a popup asks to open or close.
type Reason uint8

const (
	ReasonTriggerPress Reason = iota + 1
	ReasonPressOutside
	ReasonBackdropPress
	ReasonCancel
	ReasonSelect
	ReasonHover
	ReasonLongPress
	ReasonContextMenu
	// ReasonSwipe is a sheet swiped down: base.Sheet's, or an iOS
	// dialog's.
	ReasonSwipe
	// ReasonFocus is a hover card's or a tooltip's trigger gaining or
	// losing the keyboard's focus.
	ReasonFocus
	// ReasonInputChange is typing in a combobox's input.
	ReasonInputChange
)

func (r Reason) String() string {
	return [...]string{"", "triggerPress", "pressOutside", "backdropPress", "cancel", "select",
		"hover", "longPress", "contextMenu", "swipe", "focus", "inputChange"}[r]
}

// popup is the open state of one popup.
type popup struct {
	open     func() bool
	own      *core.Signal[bool]
	onChange func(bool, Reason)
	onOpen   func()
	onClose  func()
	onCancel func()
	// userClosed, for a controlled dialog, is set while the user closed
	// it and the app has not set Open false since.
	userClosed *core.Signal[bool]
	// asked is the reason of the last request, until it is answered.
	asked Reason
}

func newPopup(cx *core.Scope, open func() bool, def bool, onChange func(bool, Reason), onOpen, onClose func()) *popup {
	p := &popup{open: open, onChange: onChange, onOpen: onOpen, onClose: onClose}
	if open == nil {
		p.own = core.NewSignal(cx, def)
		p.open = p.own.Get
	}
	return p
}

// lifecycle reports OnOpen and OnClose as there, tracked, turns: once a
// popup is all there and once it is all gone, a sheet after its motion.
// OnOpen comes after the commit that made the content, so the refs inside
// it reach their views and OnOpen's Focus moves the keyboard focus in; a
// popup gone before then reports neither.
func (p *popup) lifecycle(cx *core.Scope, there func() bool) {
	if p.onOpen == nil && p.onClose == nil {
		return
	}
	// opened is whether OnOpen was reported, turn the turn of each
	// opening, so a close reports OnClose only after it.
	var was, opened bool
	turn := 0
	cx.Effect(func() {
		is := there()
		if is == was {
			return
		}
		was = is
		turn++
		if is {
			at := turn
			cx.Post(func() {
				if turn != at {
					return
				}
				opened = true
				if p.onOpen != nil {
					p.onOpen()
				}
			})
			return
		}
		if opened {
			opened = false
			if p.onClose != nil {
				cx.Untrack(p.onClose)
			}
		}
	})
}

// set asks to open or close the popup for reason; a request matching
// what is shown reports nothing.
func (p *popup) set(open bool, r Reason) {
	p.request(open, r, nil)
}

// request is set running action, if any, once the popup is asked to change and before OnOpenChange hears it; a request matching what is shown runs nothing.
func (p *popup) request(open bool, r Reason, action func()) {
	if p.open() == open {
		return
	}
	p.asked = r
	if p.own != nil {
		p.own.Set(open)
	}
	if p.userClosed != nil && !open {
		p.userClosed.Set(true)
	}
	if action != nil {
		action()
	}
	if p.onChange != nil {
		p.onChange(open, r)
	}
}

// resetOwn clears an uncontrolled popup's open state without reporting
// OnOpenChange, so disabling a control never ghost-reopens it on re-enable.
func (p *popup) resetOwn() {
	if p.own != nil && p.own.GetUntracked() {
		p.own.Set(false)
	}
}

// focusBack gives the keyboard focus inside the popup back to the
// trigger as the popup starts to close, not once it is gone, so a key
// pressed while it goes is the trigger's: Return opens it again. A press
// outside leaves the focus where it went. It goes before the popup's
// motion, which without an exit takes the popup, and the focus in it, out
// of the tree at once. Without a trigger, as a ContextMenu, what had the
// focus as the popup opened gets it back.
func (p *popup) focusBack(cx *core.Scope, trigger, popup *core.Ref) {
	p.focusBackWhen(cx, p.open, nil, trigger, popup)
}

// focusBackWhen is focusBack following open and skipping disabled triggers.
func (p *popup) focusBackWhen(cx *core.Scope, open, disabled func() bool, trigger, popup *core.Ref) {
	p.focusBackWhenHeld(cx, open, disabled, trigger, popup, nil)
}

// focusBackWhenHeld is focusBackWhen with held reporting whether the popup
// held the keyboard focus as it closed, for when its panel leaves the tree
// in the same commit as open turns false, as a sheet does under reduced motion.
func (p *popup) focusBackWhenHeld(cx *core.Scope, open, disabled func() bool, trigger, popup *core.Ref, held func() bool) {
	var was bool
	back := trigger
	cx.Effect(func() {
		isOpen := open()
		if trigger == nil && isOpen && !was {
			back = core.FocusedRef(cx)
		}
		if was && !isOpen {
			if p.asked != ReasonPressOutside && !core.Untracked(cx, func() bool { return is(disabled) }) && (popup.HoldsFocus() || held != nil && held()) {
				back.Focus()
			}
		}
		was, p.asked = isOpen, 0
	})
}

// cancel reports an attempt to close the popup, which closes it unless
// keep holds.
func (p *popup) cancel(r Reason, keep bool) {
	if p.onCancel != nil {
		p.onCancel()
	}
	if !keep {
		p.set(false, r)
	}
}

// confirm is what Return does on a dialog or sheet whose default action is action: run it and ask to close with ReasonSelect. It is nil for no action.
func (p *popup) confirm(action func()) func() {
	if action == nil {
		return nil
	}
	return func() {
		p.request(false, ReasonSelect, action)
	}
}

// popupMotion keeps an overlay popup (Popover, Tooltip, a menu's on
// desktops) in the tree while it comes in and goes, as Base UI's data-starting-style and
// data-ending-style do and as a Toast's phases: the popup takes its
// starting part in its first frame, so a transition in its style runs
// its entry from there, and its ending part as it closes, leaving the
// tree once that part's transition is over. Without an ending part, or
// while the user asks for less motion, it comes and goes at once.
type popupMotion struct {
	starting, ending part
	// shown: in the tree, while open and while it goes.
	shown *core.Signal[bool]
	// entered: past its first frame.
	entered *core.Signal[bool]
	// closing: it goes, and leaves once its transition ends.
	closing                    *core.Signal[bool]
	startingClass, endingClass string
}

// newPopupMotion returns the motion of a popup following open.
func newPopupMotion(cx *core.Scope, open func() bool, starting, ending part) *popupMotion {
	m := &popupMotion{starting: starting, ending: ending,
		shown: core.NewSignal(cx, false), entered: core.NewSignal(cx, false), closing: core.NewSignal(cx, false),
		startingClass: parts.Important(starting.Class), endingClass: parts.Important(ending.Class)}
	cx.Effect(func() {
		o := open()
		cx.Untrack(func() { m.follow(cx, o) })
	})
	return m
}

func (m *popupMotion) follow(cx *core.Scope, open bool) {
	still := core.Untracked(cx, cx.Env().ReduceMotion)
	if open {
		// Opened again on its way out: back from where it is.
		m.closing.Set(false)
		if !m.shown.GetUntracked() {
			m.entered.Set(still || !m.starting.Set())
			m.shown.Set(true)
		}
		if !m.entered.GetUntracked() {
			// Past its first frame: the next display frame, or a frame's
			// time where none comes, whichever is first. The effect that
			// follows open owns both waits, so running again before that
			// frame drops them, and an open popup waits anew.
			enter := func() { m.entered.Set(true) }
			cx.RequestAnimationFrame(func(time.Time) { enter() })
			cx.AfterFunc(parts.FirstFrame, enter)
		}
		return
	}
	if !m.shown.GetUntracked() || m.closing.GetUntracked() {
		return
	}
	if still || !m.ending.Set() {
		m.shown.Set(false)
		return
	}
	m.closing.Set(true)
}

// transitionEnd is the popup's OnTransitionEnd: a closing popup leaves.
func (m *popupMotion) transitionEnd() {
	if m.closing.GetUntracked() {
		m.closing.Set(false)
		m.shown.Set(false)
	}
}

// class is the phase's class, after and over the popup's own.
func (m *popupMotion) class() string { return m.classed(m.startingClass, m.endingClass) }

// classed is starting or ending, by phase.
func (m *popupMotion) classed(starting, ending string) string {
	switch {
	case m.closing.Get():
		return ending
	case !m.entered.Get():
		return starting
	}
	return ""
}

// style merges the phase's style over fn's.
func (m *popupMotion) style(fn func() core.Style) func() core.Style {
	return m.styled(fn, m.starting.Style, m.ending.Style)
}

// styled merges starting or ending, by phase, over fn's style.
func (m *popupMotion) styled(fn func() core.Style, starting, ending core.Style) func() core.Style {
	return func() core.Style {
		var s core.Style
		if fn != nil {
			s = fn()
		}
		switch {
		case m.closing.Get():
			s = s.Merge(ending)
		case !m.entered.Get():
			s = s.Merge(starting)
		}
		return s
	}
}

// overlay gives o the motion's phases and the popup's part.
func (m *popupMotion) overlay(o core.Overlay, popup part) core.Overlay {
	o.Class, o.ClassFunc, o.Style, o.StyleFunc = popup.Class, m.class, popup.Style, m.style(popup.Fn)
	o.OnTransitionEnd = m.transitionEnd
	if o.Closing == nil {
		o.Closing = m.closing.Get
	}
	return o
}

// part is the class and styles the app gives one of a component's parts.
type part = parts.Part

// modalLayer shows m, holding the backdrop, the popup and what d lays out
// around it, while the motion keeps the popup in the tree.
func modalLayer(st *popup, motion *popupMotion, m core.Modal, d Dialog) core.Node {
	backdrop, popup := parts.Of(d.BackdropClass, d.BackdropStyle, d.BackdropStyleFunc), parts.Of(d.PopupClass, d.PopupStyle, d.PopupStyleFunc)
	return core.Show{When: motion.shown.Get, Then: func(cx *core.Scope) core.Node {
		var nodes []core.Node
		if backdrop.Set() {
			startingClass, endingClass := parts.Important(d.BackdropStartingClass), parts.Important(d.BackdropEndingClass)
			nodes = append(nodes, parts.Backdrop(core.View{Class: backdrop.Class, Style: parts.Fill.Merge(backdrop.Style),
				ClassFunc: func() string { return motion.classed(startingClass, endingClass) },
				StyleFunc: motion.styled(backdrop.Fn, d.BackdropStartingStyle, d.BackdropEndingStyle),
				TestID:    d.BackdropTestID}, func() { st.cancel(ReasonBackdropPress, d.NoCloseOnBackdropPress) }))
		}
		nodes = append(nodes, d.Before...)
		// Its blank space takes presses, which would reach the backdrop.
		role := d.Role
		if role == core.RoleNone {
			role = core.RoleDialog
		}
		nodes = append(nodes, core.View{Class: popup.Class, ClassFunc: motion.class, Style: popup.Style, StyleFunc: motion.style(popup.Fn), Role: role,
			OnPress: func(core.PressEvent) {}, NoFocus: true,
			OnTransitionEnd: motion.transitionEnd, Label: d.Label, LabelFunc: d.LabelFunc, AccessibilityDescription: d.AccessibilityDescription,
			AccessibilityDescriptionFunc: d.AccessibilityDescriptionFunc, Busy: d.Busy, TestID: d.TestID, TestIDFunc: d.TestIDFunc, Children: d.Children})
		nodes = append(nodes, d.After...)
		// What is going takes no more presses.
		nodes = append(nodes, core.Show{When: motion.closing.Get, Then: func(*core.Scope) core.Node {
			return core.View{Style: parts.Fill, OnPress: func(core.PressEvent) {}, NoFocus: true}
		}})
		m.Children, m.Closing = nodes, motion.closing.Get
		// This owner shows only the modal, so its binding rests while another modal covers it (core.Scope.OnKey).
		if confirm := st.confirm(d.OnConfirm); confirm != nil {
			cx.OnKey("enter", confirm)
		}
		m.OnRequestClose = func(reason string) {
			if reason == "swipe" {
				// An iOS sheet's swipe; NoCloseOnSwipe kept it on screen.
				st.cancel(ReasonSwipe, m.NoCloseOnSwipe)
				return
			}
			st.cancel(ReasonCancel, d.NoCloseOnEscape)
		}
		return m
	}}
}

// dropdownFrame is where a dropdown goes and the parts of its frame:
// Select's, Combobox's and DatePicker's.
type dropdownFrame struct {
	placement        core.Placement
	align            core.Align
	offset, margin   core.Points
	popup, backdrop  part
	starting, ending part
	presentation     Presentation
}

// dropdownCover is a view inside a dropdown laid over its trigger, a
// select's selected item.
type dropdownCover struct {
	view  *core.Ref
	shown *core.Signal[bool]
}

func newDropdownCover(cx *core.Scope) *dropdownCover {
	return &dropdownCover{view: new(core.Ref), shown: core.NewSignal(cx, false)}
}

// dropdown is what is open under a Select, a Combobox or a DatePicker: a
// popup at anchor, as wide as width says (the trigger's once laid out, -1
// before), at least that wide when fit, never past the room on its side;
// or, presented so, a sheet at the bottom over a backdrop.
type dropdown struct {
	anchor *core.Ref
	panel  *core.Ref
	// onContent places it against what anchor holds, a trigger's element.
	onContent bool
	width     *core.Signal[core.Points]
	fit       bool
	cover     *dropdownCover
	frame     dropdownFrame
	open      func() bool
	// dismiss hears the user try to close it, and shown it being all there
	// and all gone.
	dismiss func(Reason)
	shown   func(bool)
	// content makes what it holds, for a sheet when true.
	content func(sheet bool) []core.Node
}

// node is the dropdown.
func (d dropdown) node(cx *core.Scope) core.Node {
	onSheet := d.frame.presentation == PresentSheet
	leaveBar(cx)
	report := func(there func() bool) {
		var was bool
		cx.Effect(func() {
			is := there()
			if is != was {
				was = is
				cx.Untrack(func() { d.shown(is) })
			}
		})
	}
	if onSheet {
		m := sheet.NewMotion(cx, d.open, core.PlaceBottom)
		report(m.There)
		env := cx.Env()
		panel := d.frame.popup
		place := func() core.Style {
			s := core.Style{MaxHeight: core.Pt(env.Window().Height - env.SafeArea().Top)}.Merge(panel.Style)
			if panel.Fn != nil {
				s = s.Merge(panel.Fn())
			}
			return s
		}
		return sheet.Layer{Motion: m, Side: core.PlaceBottom, Backdrop: d.frame.backdrop,
			BackdropPress: func() { d.dismiss(ReasonBackdropPress) }, Cancel: func() { d.dismiss(ReasonCancel) },
			Panel: parts.Part{Class: panel.Class, Fn: place}, PanelRef: d.panel, Content: d.lazyContent(true)}.Node()
	}
	// As wide as the trigger shows as it opens.
	cx.Effect(func() {
		if d.open() {
			cx.Untrack(d.measure)
		}
	})
	// It waits for the trigger's first layout, to be placed against it.
	there := func() bool { return d.open() && d.width.Get() >= 0 }
	m := newPopupMotion(cx, there, d.frame.starting, d.frame.ending)
	report(m.shown.Get)
	return core.Show{When: m.shown.Get, Then: func(cx *core.Scope) core.Node {
		// Each opening lays its own cover view out again.
		if d.cover != nil {
			d.cover.shown.Set(false)
		}
		room := core.NewSignal(cx, core.Size{Width: -1, Height: -1})
		env := cx.Env()
		size := func() core.Style {
			w := max(d.width.Get(), 0)
			avail := room.Get()
			height := avail.Height
			if height < 0 {
				// Until the core says where it went the window bounds it,
				// so the first layout gives the rows a viewport already.
				height = env.Window().Height
			}
			availW := avail.Width
			if availW < 0 {
				availW = max(env.Window().Width-env.SafeArea().Horizontal()-2*d.frame.margin, 0)
			}
			s := core.Style{MaxHeight: core.Pt(height)}
			if availW > 0 {
				s.MaxWidth = core.Pt(availW)
			}
			if d.fit {
				minW := w
				if availW > 0 && minW > availW {
					minW = availW
				}
				s.MinWidth = core.Pt(minW)
			} else {
				s.Width = core.Pt(w)
			}
			return s
		}
		popup := d.frame.popup
		combined := part{Class: popup.Class, Fn: func() core.Style {
			baseStyle := size()
			user := popup.Style
			if popup.Fn != nil {
				user = user.Merge(popup.Fn())
			}
			s := baseStyle.Merge(user)
			if d.fit {
				if user.Width != (core.Length{}) {
					if user.MinWidth == (core.Length{}) {
						s.MinWidth = core.Length{}
					}
				} else if floor, ok := baseStyle.MinWidth.Points(); ok {
					if mw, ok := s.MinWidth.Points(); !ok || mw < floor {
						s.MinWidth = baseStyle.MinWidth
					}
				}
				if maxW, ok := baseStyle.MaxWidth.Points(); ok && maxW > 0 {
					if mw, ok := s.MaxWidth.Points(); !ok || mw > maxW {
						s.MaxWidth = baseStyle.MaxWidth
					}
					if mw, ok := s.MinWidth.Points(); ok && mw > maxW {
						s.MinWidth = baseStyle.MaxWidth
					}
				}
			}
			return s
		}}
		o := m.overlay(core.Overlay{Anchor: d.anchor, AnchorContent: d.onContent, Ref: d.panel, Placement: d.frame.placement, Align: d.frame.align, Offset: d.frame.offset, Margin: d.frame.margin,
			Children:       d.lazyContent(false),
			OnPosition:     func(p core.OverlayPosition) { room.Set(p.Available) },
			OnPressOutside: func(core.Point) { d.dismiss(ReasonPressOutside) },
			OnCancel:       func() { d.dismiss(ReasonCancel) }}, combined)
		if d.cover != nil {
			o.Cover, o.CoverShown = d.cover.view, d.cover.shown.Get
		}
		return o
	}}
}

// measure takes the trigger's width.
func (d dropdown) measure() {
	if !d.onContent {
		return
	}
	if b, ok := d.anchor.ContentBounds(); ok {
		d.width.Set(b.Size.Width)
	}
}

// lazyContent makes the content as the popup or the sheet shows it, each
// opening anew.
func (d dropdown) lazyContent(onSheet bool) []core.Node {
	return []core.Node{core.Func(func(cx *core.Scope) core.Node {
		onSheetKey.Provide(cx, onSheet)
		return core.Group(d.content(onSheet))
	})}
}
