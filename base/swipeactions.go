package base

import (
	"slices"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	swipeDefaultActionWidth core.Points = 74
	swipeDefaultOpenShare               = 0.4
	swipeDefaultFullShare               = 0.55
	swipeFlickVelocity                  = 500
	swipePanActiveX         core.Points = 10
	swipePanFailY           core.Points = 12
)

// swipeSettleSpring settles a row onto its open or closed offset after a drag.
var swipeSettleSpring = core.SpringConfig{Stiffness: 320, Damping: 32, Mass: 1}

// SwipeActionRole says whether a swipe action is ordinary or destructive.
type SwipeActionRole uint8

const (
	// SwipeActionDefault is a non-destructive action.
	SwipeActionDefault SwipeActionRole = iota
	// SwipeActionDestructive is a destructive action, such as Delete, which
	// a full swipe commits by default when it is the first action on its side.
	SwipeActionDestructive
)

// SwipeSide is which side of a SwipeActions row is revealed.
type SwipeSide uint8

const (
	// SwipeClosed rests the row over its actions.
	SwipeClosed SwipeSide = iota
	// SwipeLeading reveals the leading actions (swiping right in LTR, left in RTL).
	SwipeLeading
	// SwipeTrailing reveals the trailing actions (swiping left in LTR, right in RTL).
	SwipeTrailing
)

// SwipeAction is one action revealed behind a SwipeActions row.
type SwipeAction struct {
	// Name is the stable identifier exposed to assistive technology and
	// nsgotest; Label (or LabelFunc) is used when Name is empty.
	Name string
	// Label is the visible and spoken label of the action. LabelFunc
	// supplies it reactively when it follows locale or state.
	Label     string
	LabelFunc func() string
	// Icon is an optional glyph rendered before Label by the default button
	// or passed to RenderAction.
	Icon *core.SVG
	// Content replaces the default icon and label inside the action button.
	Content core.Node
	// Role marks a destructive action, which a full swipe runs by default
	// when it is the first enabled action on its side.
	Role SwipeActionRole
	// Disabled turns off pressing, full swipe and assistive-technology
	// invocation for this action.
	Disabled bool
	// KeepOpen leaves the row revealed after pressing this action; by
	// default pressing an action closes the row.
	KeepOpen bool
	// OnPress runs when the user presses the action button, commits a full
	// swipe, chooses it in the context menu, or invokes it through
	// assistive technology.
	OnPress func()
	TestID  string
	Class   string
	Style   core.Style
	// StyleFunc merges over Style whenever what it reads changes.
	StyleFunc func() core.Style
}

func (a SwipeAction) actionName() string {
	if a.Name != "" {
		return a.Name
	}
	return a.actionLabel()
}

func (a SwipeAction) actionLabel() string {
	if a.LabelFunc != nil {
		if s := a.LabelFunc(); s != "" {
			return s
		}
	}
	if a.Label != "" {
		return a.Label
	}
	return a.Name
}

// SwipeActionsGroup coordinates a set of SwipeActions rows so only one stays
// revealed at a time. Pass the same group to each row's Group field.
type SwipeActionsGroup struct {
	closeActive func()
	activeToken *int
}

// NewSwipeActionsGroup returns a new group that keeps at most one row open.
func NewSwipeActionsGroup() *SwipeActionsGroup { return &SwipeActionsGroup{} }

// Close closes whichever row in the group is currently revealed, if any.
func (g *SwipeActionsGroup) Close() {
	if g == nil || g.closeActive == nil {
		return
	}
	fn := g.closeActive
	g.closeActive, g.activeToken = nil, nil
	fn()
}

func (g *SwipeActionsGroup) claim(token *int, closeFn func()) {
	if g == nil {
		return
	}
	if g.activeToken != nil && g.activeToken != token && g.closeActive != nil {
		prev := g.closeActive
		g.closeActive, g.activeToken = nil, nil
		prev()
	}
	g.activeToken, g.closeActive = token, closeFn
}

func (g *SwipeActionsGroup) release(token *int) {
	if g != nil && g.activeToken == token {
		g.activeToken, g.closeActive = nil, nil
	}
}

// SwipeActions wraps a row so a horizontal swipe reveals Leading and/or
// Trailing actions behind it, as UIKit's UISwipeActionsConfiguration and
// Android's ItemTouchHelper do.
//
// Swiping toward the leading edge (left in LTR, right in RTL) reveals
// Trailing; swiping toward the trailing edge reveals Leading. Continuing past
// FullSwipeThreshold commits the first enabled destructive action on that side
// (or any first enabled action when FullSwipeLeading or FullSwipeTrailing is
// set), unless FullSwipeDisabled is true.
//
// Enabled actions are also exposed as custom accessibility actions on the root
// view (VoiceOver rotor Actions, TalkBack actions) and, unless NoContextMenu
// is true, in a secondary-click / long-press context menu. It has no look of
// its own; style its parts or use ui.SwipeActions.
type SwipeActions struct {
	// Leading actions appear at the start edge; Leading[0] is closest to
	// that edge and is the full-swipe candidate. LeadingFunc supplies them
	// reactively when they depend on signals or a recycled core.ListRow.
	Leading     []SwipeAction
	LeadingFunc func() []SwipeAction
	// Trailing actions appear at the end edge; Trailing[0] is closest to
	// that edge and is the full-swipe candidate. TrailingFunc supplies them
	// reactively.
	Trailing     []SwipeAction
	TrailingFunc func() []SwipeAction
	// Child is the foreground row content.
	Child core.Node

	// FullSwipeLeading and FullSwipeTrailing allow a full swipe to commit
	// the first enabled action on that side even when its Role is
	// SwipeActionDefault. Destructive first actions support full swipe by
	// default unless FullSwipeDisabled is true.
	FullSwipeLeading  bool
	FullSwipeTrailing bool
	FullSwipeDisabled bool

	// ActionWidth is the default width of each action button when its own
	// style sets no width; 74 points when 0.
	ActionWidth core.Points
	// OpenThreshold is the fraction (0..1) of a tray's width a swipe must
	// pass to snap open; 0.4 when 0.
	OpenThreshold float64
	// FullSwipeThreshold is the fraction (0..1) of the row's width a swipe
	// must pass to commit a full swipe; 0.55 when 0.
	FullSwipeThreshold float64

	// Disabled stops swiping and removes swipe actions from assistive
	// technology and the context menu while it returns true.
	Disabled func() bool
	// Open controls which side is revealed; OnOpenChange reports changes.
	Open         func() SwipeSide
	OnOpenChange func(SwipeSide)
	// Group closes any other open row in the same group when this row opens.
	Group *SwipeActionsGroup
	// ResetKey, when set, closes the row immediately whenever its returned
	// value changes, for recycled core.List cells.
	ResetKey func() any

	// RenderAction builds the content inside each action button when set.
	RenderAction func(cx *core.Scope, side SwipeSide, action SwipeAction) core.Node
	// NoContextMenu disables the secondary-click / long-press context menu
	// that mirrors the swipe actions.
	NoContextMenu bool
	// MenuPresentation and the Menu* parts configure that context menu.
	MenuPresentation      Presentation
	MenuPopupClass        string
	MenuPopupStyle        core.Style
	MenuPopupStyleFunc    func() core.Style
	MenuBackdropClass     string
	MenuBackdropStyle     core.Style
	MenuBackdropStyleFunc func() core.Style
	MenuStartingClass     string
	MenuStartingStyle     core.Style
	MenuEndingClass       string
	MenuEndingStyle       core.Style
	// RenderMenuItem builds each item in the context menu when set.
	RenderMenuItem func(cx *core.Scope, side SwipeSide, action SwipeAction) core.Node

	// Label and LabelFunc name the row for assistive technology; when
	// empty, the row reads the visible text inside Child.
	Label     string
	LabelFunc func() string
	TestID    string
	// OnLayout and Tooltip are the root view's, as a core.View's.
	OnLayout func(core.Bounds)
	Tooltip  core.Node

	Class             string
	Style             core.Style
	StyleFunc         func() core.Style
	ContentClass      string
	ContentStyle      core.Style
	ContentStyleFunc  func() core.Style
	LeadingClass      string
	LeadingStyle      core.Style
	LeadingStyleFunc  func() core.Style
	TrailingClass     string
	TrailingStyle     core.Style
	TrailingStyleFunc func() core.Style
	ActionClass       string
	ActionStyle       core.Style
	ActionStyleFunc   func() core.Style
}

func (s SwipeActions) actionWidth() core.Points {
	if s.ActionWidth > 0 {
		return s.ActionWidth
	}
	return swipeDefaultActionWidth
}

func (s SwipeActions) openShare() float64 {
	if s.OpenThreshold > 0 && s.OpenThreshold < 1 {
		return s.OpenThreshold
	}
	return swipeDefaultOpenShare
}

func (s SwipeActions) fullShare() float64 {
	if s.FullSwipeThreshold > 0 && s.FullSwipeThreshold < 1 {
		return s.FullSwipeThreshold
	}
	return swipeDefaultFullShare
}

func (s SwipeActions) leadingActions() []SwipeAction {
	if s.LeadingFunc != nil {
		return s.LeadingFunc()
	}
	return s.Leading
}

func (s SwipeActions) trailingActions() []SwipeAction {
	if s.TrailingFunc != nil {
		return s.TrailingFunc()
	}
	return s.Trailing
}

func (s SwipeActions) fullSwipeCandidate(side SwipeSide, actions []SwipeAction) (SwipeAction, bool) {
	if s.FullSwipeDisabled || len(actions) == 0 {
		return SwipeAction{}, false
	}
	first := actions[0]
	if first.Disabled {
		return SwipeAction{}, false
	}
	allowed := first.Role == SwipeActionDestructive ||
		(side == SwipeLeading && s.FullSwipeLeading) ||
		(side == SwipeTrailing && s.FullSwipeTrailing)
	return first, allowed
}

func swipeFullDistance(rowWidth, trayWidth, share float64) float64 {
	if rowWidth <= 0 {
		return max(trayWidth*1.8, 180)
	}
	d := max(rowWidth*share, trayWidth+20)
	if capW := rowWidth * 0.85; d > capW && capW > trayWidth {
		d = capW
	}
	return d
}

// swipeSnapSide decides which side a released drag settles on, and whether a
// full swipe committed.
func swipeSnapSide(
	signedX, signedV float64,
	prev SwipeSide,
	hasLeading, hasTrailing bool,
	leadingWidth, trailingWidth, rowWidth float64,
	openShare, fullShare float64,
	fullLeading, fullTrailing bool,
) (next SwipeSide, committed SwipeSide) {
	if signedX > 0 && hasLeading {
		if fullLeading && signedX >= swipeFullDistance(rowWidth, leadingWidth, fullShare) {
			return SwipeClosed, SwipeLeading
		}
		if prev == SwipeLeading {
			if signedX < (1-openShare)*leadingWidth || signedV <= -swipeFlickVelocity {
				return SwipeClosed, SwipeClosed
			}
			return SwipeLeading, SwipeClosed
		}
		if signedX >= openShare*leadingWidth || signedV >= swipeFlickVelocity {
			return SwipeLeading, SwipeClosed
		}
		return SwipeClosed, SwipeClosed
	}
	if signedX < 0 && hasTrailing {
		dist := -signedX
		if fullTrailing && dist >= swipeFullDistance(rowWidth, trailingWidth, fullShare) {
			return SwipeClosed, SwipeTrailing
		}
		if prev == SwipeTrailing {
			if dist < (1-openShare)*trailingWidth || signedV >= swipeFlickVelocity {
				return SwipeClosed, SwipeClosed
			}
			return SwipeTrailing, SwipeClosed
		}
		if dist >= openShare*trailingWidth || signedV <= -swipeFlickVelocity {
			return SwipeTrailing, SwipeClosed
		}
		return SwipeClosed, SwipeClosed
	}
	return SwipeClosed, SwipeClosed
}

// Render implements core.Node.
func (s SwipeActions) Render(cx *core.Scope) core.Node {
	env := cx.Env()
	actionW := s.actionWidth()
	openShare := s.openShare()
	fullShare := s.fullShare()

	ownOpen := core.NewSignal(cx, SwipeClosed)
	currentOpen := func() SwipeSide {
		if s.Open != nil {
			return s.Open()
		}
		return ownOpen.Get()
	}
	currentOpenUntracked := func() SwipeSide {
		if s.Open != nil {
			return core.Untracked(cx, s.Open)
		}
		return ownOpen.GetUntracked()
	}

	rowWidth := core.NewSignal[float64](cx, 0)
	leadingMeasured := core.NewSignal[float64](cx, 0)
	trailingMeasured := core.NewSignal[float64](cx, 0)
	armedSide := core.NewSignal(cx, SwipeClosed)

	// One native animated value drives the foreground translation and tray
	// visibility on the platform's main thread during a drag.
	drag := core.NewAnimatedValue(cx, 0)
	negAllow := core.NewAnimatedValue(cx, 0)
	posAllow := core.NewAnimatedValue(cx, 0)
	negPart := core.Interpolate(drag, core.Interpolation{
		Input:            []float64{-1, 0},
		Output:           []float64{-1, 0},
		ExtrapolateLeft:  core.ExtrapolateExtend,
		ExtrapolateRight: core.ExtrapolateClamp,
	})
	posPart := core.Interpolate(drag, core.Interpolation{
		Input:            []float64{0, 1},
		Output:           []float64{0, 1},
		ExtrapolateLeft:  core.ExtrapolateClamp,
		ExtrapolateRight: core.ExtrapolateExtend,
	})
	clamped := core.Add(core.Mul(negPart, negAllow), core.Mul(posPart, posAllow))
	negOpacity := core.Interpolate(core.Mul(negPart, negAllow), core.Interpolation{
		Input:  []float64{-1, 0},
		Output: []float64{1, 0},
	})
	posOpacity := core.Interpolate(core.Mul(posPart, posAllow), core.Interpolation{
		Input:  []float64{0, 1},
		Output: []float64{0, 1},
	})

	dirSignUntracked := func() float64 {
		if core.Untracked(cx, env.RTL) {
			return -1
		}
		return 1
	}

	trayWidth := func(actions []SwipeAction, measured float64) float64 {
		if len(actions) == 0 {
			return 0
		}
		if measured > 0 {
			return measured
		}
		return float64(len(actions)) * float64(actionW)
	}

	leadingW := func() float64 {
		return trayWidth(s.leadingActions(), leadingMeasured.Get())
	}
	trailingW := func() float64 {
		return trayWidth(s.trailingActions(), trailingMeasured.Get())
	}
	leadingWUntracked := func() float64 {
		return trayWidth(core.Untracked(cx, s.leadingActions), leadingMeasured.GetUntracked())
	}
	trailingWUntracked := func() float64 {
		return trayWidth(core.Untracked(cx, s.trailingActions), trailingMeasured.GetUntracked())
	}

	targetFor := func(side SwipeSide) float64 {
		dir := dirSignUntracked()
		switch side {
		case SwipeLeading:
			return dir * leadingWUntracked()
		case SwipeTrailing:
			return -dir * trailingWUntracked()
		default:
			return 0
		}
	}

	resistBounds := func(rtl bool, lead, trail []SwipeAction, lw, tw, rw float64) (lo, hi, dim float64) {
		_, fullL := s.fullSwipeCandidate(SwipeLeading, lead)
		_, fullT := s.fullSwipeCandidate(SwipeTrailing, trail)
		leadMax := lw
		if fullL && rw > leadMax {
			leadMax = rw
		}
		trailMax := tw
		if fullT && rw > trailMax {
			trailMax = rw
		}
		if !rtl {
			lo, hi = -trailMax, leadMax
		} else {
			lo, hi = -leadMax, trailMax
		}
		dim = max(rw*0.35, 60)
		return lo, hi, dim
	}

	var moveTo func(target float64, animated bool, velocity float64)
	moveTo = func(target float64, animated bool, velocity float64) {
		if !animated || core.Untracked(cx, env.ReduceMotion) {
			drag.Set(target)
			return
		}
		cfg := swipeSettleSpring
		cfg.Velocity = velocity
		cx.StartAnimation(core.Spring(drag, target, cfg), nil)
	}

	token := new(int)
	moveSeq := core.NewSignal(cx, 0)
	var pendingAnimated bool
	var pendingVelocity float64
	var hasPendingMove bool
	var requestSide func(side SwipeSide, animated bool, velocity float64)
	closeRow := func(animated bool) {
		requestSide(SwipeClosed, animated, 0)
	}
	scheduleMove := func(animated bool, velocity float64) {
		pendingAnimated = animated
		pendingVelocity = velocity
		hasPendingMove = true
		moveSeq.Update(func(n int) int { return n + 1 })
	}
	requestSide = func(side SwipeSide, animated bool, velocity float64) {
		prev := currentOpenUntracked()
		if side != SwipeClosed {
			s.Group.claim(token, func() { closeRow(true) })
		} else {
			s.Group.release(token)
		}
		if s.Open == nil {
			if prev != side {
				ownOpen.Set(side)
				if s.OnOpenChange != nil {
					s.OnOpenChange(side)
				}
			}
			scheduleMove(animated, velocity)
			return
		}
		if prev != side && s.OnOpenChange != nil {
			s.OnOpenChange(side)
		}
		if currentOpenUntracked() == SwipeClosed {
			s.Group.release(token)
		}
		scheduleMove(animated, velocity)
	}

	cx.Cleanup(func() { s.Group.release(token) })

	// Keep directional allowances synced with actions, RTL and Disabled.
	cx.Effect(func() {
		disabled := is(s.Disabled)
		rtl := env.RTL()
		hasL := !disabled && len(s.leadingActions()) > 0
		hasT := !disabled && len(s.trailingActions()) > 0
		cx.Untrack(func() {
			var neg, pos float64
			if !rtl {
				if hasT {
					neg = 1
				}
				if hasL {
					pos = 1
				}
			} else {
				if hasL {
					neg = 1
				}
				if hasT {
					pos = 1
				}
			}
			negAllow.Set(neg)
			posAllow.Set(pos)
			if disabled && currentOpenUntracked() != SwipeClosed {
				closeRow(false)
			}
		})
	})

	// Follow Open changes, local swipe settles, and tray width/direction updates
	// from SwipeActions' own scope so animations outlive transient child scopes
	// such as the dismiss shield.
	var lastControlled SwipeSide
	firstControlled := true
	cx.Effect(func() {
		side := currentOpen()
		_ = moveSeq.Get()
		_ = env.RTL()
		_ = leadingW()
		_ = trailingW()
		cx.Untrack(func() {
			animated := !firstControlled && side != lastControlled
			velocity := 0.0
			if hasPendingMove {
				animated = pendingAnimated
				velocity = pendingVelocity
				hasPendingMove = false
				pendingVelocity = 0
			}
			firstControlled = false
			lastControlled = side
			if side != SwipeClosed {
				s.Group.claim(token, func() { closeRow(true) })
			} else {
				s.Group.release(token)
			}
			moveTo(targetFor(side), animated, velocity)
		})
	})

	// Snap closed immediately when a recycled list cell moves to another item.
	if s.ResetKey != nil {
		var prevKey any
		hasPrev := false
		cx.Effect(func() {
			key := s.ResetKey()
			cx.Untrack(func() {
				if hasPrev && key != prevKey {
					armedSide.Set(SwipeClosed)
					if currentOpenUntracked() != SwipeClosed {
						closeRow(false)
					} else {
						drag.Set(0)
					}
				}
				prevKey, hasPrev = key, true
			})
		})
	}

	invoke := func(a SwipeAction) {
		if a.Disabled || is(s.Disabled) {
			return
		}
		if !a.KeepOpen {
			closeRow(true)
		}
		if a.OnPress != nil {
			a.OnPress()
		}
	}

	// Build each side's action tray.
	buildTray := func(side SwipeSide) core.Node {
		getActions := s.trailingActions
		measured := trailingMeasured
		trayClass, trayStyle, trayStyleFn := s.TrailingClass, s.TrailingStyle, s.TrailingStyleFunc
		if side == SwipeLeading {
			getActions = s.leadingActions
			measured = leadingMeasured
			trayClass, trayStyle, trayStyleFn = s.LeadingClass, s.LeadingStyle, s.LeadingStyleFunc
		}
		isOpen := func() bool { return !is(s.Disabled) && currentOpen() == side }
		trayHidden := func() bool { return !isOpen() }

		return core.View{
			Class: trayClass,
			Style: core.Style{
				Position:  core.Absolute,
				Top:       core.Pt(0),
				Bottom:    core.Pt(0),
				Direction: core.Row,
			}.Merge(trayStyle),
			StyleFunc: func() core.Style {
				rtl := env.RTL()
				armed := armedSide.Get() == side
				// core's layout mirrors Left/Right automatically in RTL, so
				// Leading always anchors to Left (start) and Trailing to Right
				// (end). Animated drag X stays physical, so opacity follows the
				// physical side.
				atPhysicalLeft := (side == SwipeLeading && !rtl) || (side == SwipeTrailing && rtl)
				st := core.Style{
					PointerEvents: core.PointerEventsNone,
					Animated:      &core.AnimatedStyle{Opacity: negOpacity},
				}
				if atPhysicalLeft {
					st.Animated = &core.AnimatedStyle{Opacity: posOpacity}
				}
				if side == SwipeLeading {
					st.Left = core.Pt(0)
				} else {
					st.Right = core.Pt(0)
				}
				if armed {
					st.Left = core.Pt(0)
					st.Right = core.Pt(0)
				}
				if isOpen() {
					st.PointerEvents = core.PointerEventsOn
				}
				if trayStyleFn != nil {
					st = st.Merge(trayStyleFn())
				}
				return st
			},
			AccessibilityElementsHidden: trayHidden,
			OnLayout: func(b core.Bounds) {
				if armedSide.GetUntracked() == SwipeClosed && b.Size.Width > 0 {
					measured.Set(float64(b.Size.Width))
				}
			},
			Children: []core.Node{
				core.Dynamic(func(cx *core.Scope) core.Node {
					actions := getActions()
					if len(actions) == 0 {
						return nil
					}
					armed := armedSide.Get() == side
					// Row direction mirrors automatically in RTL, so Leading
					// places actions[0] at the start edge and Trailing places
					// actions[0] at the end edge.
					ordered := make([]SwipeAction, len(actions))
					if side == SwipeLeading {
						copy(ordered, actions)
					} else {
						for i, a := range actions {
							ordered[len(actions)-1-i] = a
						}
					}
					if armed {
						ordered = []SwipeAction{actions[0]}
					}
					nodes := make([]core.Node, 0, len(ordered))
					for _, act := range ordered {
						content := act.Content
						if content == nil && s.RenderAction != nil {
							content = s.RenderAction(cx, side, act)
						}
						if content == nil {
							var kids []core.Node
							if act.Icon != nil {
								kids = append(kids, core.Icon{SVG: act.Icon, Style: core.Style{Width: core.Pt(16), Height: core.Pt(16)}})
							}
							if act.LabelFunc != nil {
								kids = append(kids, core.Text{ContentFunc: act.actionLabel, MaxLines: 1})
							} else if act.Label != "" {
								kids = append(kids, core.Text{Content: act.Label, MaxLines: 1})
							}
							content = core.Group(kids)
						}
						btnStyle := core.Style{
							MinWidth:       core.Pt(actionW),
							Height:         core.Pct(100),
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
						}.Merge(s.ActionStyle).Merge(act.Style)
						if armed {
							btnStyle.FlexGrow = 1
						}
						var btnStyleFn func() core.Style
						if s.ActionStyleFunc != nil || act.StyleFunc != nil {
							btnStyleFn = func() core.Style {
								var st core.Style
								if s.ActionStyleFunc != nil {
									st = st.Merge(s.ActionStyleFunc())
								}
								if act.StyleFunc != nil {
									st = st.Merge(act.StyleFunc())
								}
								return st
							}
						}
						disabledFn := func() bool { return act.Disabled || is(s.Disabled) }
						focusableFn := func() bool { return isOpen() && !disabledFn() }
						btn := Button{
							TestID:    act.TestID,
							Disabled:  disabledFn,
							Class:     parts.JoinClasses(s.ActionClass, act.Class),
							Style:     btnStyle,
							StyleFunc: btnStyleFn,
							OnPress:   func(core.PressEvent) { invoke(act) },
							Children: []core.Node{
								core.View{
									PointerEvents: core.PointerEventsNone,
									Style: core.Style{
										AlignItems:     core.AlignCenter,
										JustifyContent: core.JustifyCenter,
									},
									Children: []core.Node{content},
								},
							},
						}
						if act.LabelFunc != nil {
							btn.LabelFunc = act.actionLabel
						} else {
							btn.Label = act.actionLabel()
						}
						nodes = append(nodes, btn.withFocusable(focusableFn))
					}
					return core.Group(nodes)
				}),
			},
		}
	}

	// Pan gesture on the foreground row.
	var dragStart float64
	pan := func(e core.PanEvent) {
		if is(s.Disabled) {
			return
		}
		rtl := core.Untracked(cx, env.RTL)
		dir := 1.0
		if rtl {
			dir = -1.0
		}
		lead := core.Untracked(cx, s.leadingActions)
		trail := core.Untracked(cx, s.trailingActions)
		hasL, hasT := len(lead) > 0, len(trail) > 0
		if !hasL && !hasT {
			return
		}
		lw, tw, rw := leadingWUntracked(), trailingWUntracked(), rowWidth.GetUntracked()
		fullLeadAct, fullL := s.fullSwipeCandidate(SwipeLeading, lead)
		fullTrailAct, fullT := s.fullSwipeCandidate(SwipeTrailing, trail)

		switch e.Phase {
		case core.GestureBegan:
			dragStart = float64(e.Values.X) - float64(e.Translation.X)
			armedSide.Set(SwipeClosed)
			s.Group.claim(token, func() { closeRow(true) })
		case core.GestureChanged:
			x := dragStart + float64(e.Translation.X)
			signedX := x * dir
			nextArmed := SwipeClosed
			if signedX > 0 && hasL && fullL && signedX >= swipeFullDistance(rw, lw, fullShare) {
				nextArmed = SwipeLeading
			} else if signedX < 0 && hasT && fullT && -signedX >= swipeFullDistance(rw, tw, fullShare) {
				nextArmed = SwipeTrailing
			}
			if prev := armedSide.GetUntracked(); prev != nextArmed {
				armedSide.Set(nextArmed)
				if nextArmed != SwipeClosed {
					cx.PlayHaptic(core.HapticMedium)
				} else {
					cx.PlayHaptic(core.HapticLight)
				}
			}
		case core.GestureCancelled:
			armedSide.Set(SwipeClosed)
			prev := currentOpenUntracked()
			moveTo(targetFor(prev), true, 0)
		case core.GestureEnded:
			armedSide.Set(SwipeClosed)
			rawX := float64(e.Values.X)
			lo, hi, dim := resistBounds(rtl, lead, trail, lw, tw, rw)
			// Clamp starting visual position when released past rubber-band bounds.
			clampedRaw := rawX
			if !rtl {
				if !hasL && clampedRaw > 0 {
					clampedRaw = 0
				}
				if !hasT && clampedRaw < 0 {
					clampedRaw = 0
				}
			} else {
				if !hasT && clampedRaw > 0 {
					clampedRaw = 0
				}
				if !hasL && clampedRaw < 0 {
					clampedRaw = 0
				}
			}
			visualX := core.RubberBandClamp(clampedRaw, lo, hi, dim)
			if visualX != rawX {
				drag.Set(visualX)
			}
			next, committed := swipeSnapSide(
				clampedRaw*dir, float64(e.Velocity.X)*dir,
				currentOpenUntracked(),
				hasL, hasT,
				lw, tw, rw,
				openShare, fullShare,
				fullL, fullT,
			)
			switch committed {
			case SwipeLeading:
				if fullLeadAct.KeepOpen {
					requestSide(SwipeLeading, true, float64(e.Velocity.X))
				}
				invoke(fullLeadAct)
				return
			case SwipeTrailing:
				if fullTrailAct.KeepOpen {
					requestSide(SwipeTrailing, true, float64(e.Velocity.X))
				}
				invoke(fullTrailAct)
				return
			}
			requestSide(next, true, float64(e.Velocity.X))
		}
	}

	// Dismiss shield intercepts taps on the foreground row while open.
	shield := core.Show{
		When: func() bool { return !is(s.Disabled) && currentOpen() != SwipeClosed },
		Then: func(*core.Scope) core.Node {
			return core.View{
				Style:                       parts.Fill,
				NoFocus:                     true,
				AccessibilityElementsHidden: func() bool { return true },
				OnPress:                     func(core.PressEvent) { closeRow(true) },
			}
		},
	}

	content := core.View{
		Class: s.ContentClass,
		Style: core.Style{Width: core.Pct(100)}.Merge(s.ContentStyle),
		StyleFunc: func() core.Style {
			rtl := env.RTL()
			lead := s.leadingActions()
			trail := s.trailingActions()
			lo, hi, dim := resistBounds(rtl, lead, trail, leadingW(), trailingW(), rowWidth.Get())
			st := core.Style{
				Animated: &core.AnimatedStyle{
					TranslateX: core.Resist(clamped, lo, hi, dim),
				},
			}
			if s.ContentStyleFunc != nil {
				st = st.Merge(s.ContentStyleFunc())
			}
			return st
		},
		OnPan:         pan,
		PanValues:     core.AnimatedXY{X: drag},
		PanActivation: core.PanActivation{ActiveOffsetX: swipePanActiveX, FailOffsetY: swipePanFailY},
		Children:      []core.Node{s.Child, shield},
	}

	// Accessibility actions: every enabled action on either side.
	a11yActions := func() []core.AccessibilityAction {
		if is(s.Disabled) {
			return nil
		}
		lead := s.leadingActions()
		trail := s.trailingActions()
		if len(lead) == 0 && len(trail) == 0 {
			return nil
		}
		out := make([]core.AccessibilityAction, 0, len(lead)+len(trail))
		seen := make(map[string]struct{}, len(lead)+len(trail))
		appendList := func(list []SwipeAction) {
			for _, a := range list {
				if a.Disabled {
					continue
				}
				name := a.actionName()
				if name == "" {
					continue
				}
				if _, dup := seen[name]; dup {
					continue
				}
				seen[name] = struct{}{}
				out = append(out, core.AccessibilityAction{Name: name, Label: a.actionLabel()})
			}
		}
		appendList(lead)
		appendList(trail)
		return out
	}

	onA11yAction := func(name string) {
		if is(s.Disabled) {
			return
		}
		for _, list := range [][]SwipeAction{core.Untracked(cx, s.leadingActions), core.Untracked(cx, s.trailingActions)} {
			for _, a := range list {
				if !a.Disabled && (core.Untracked(cx, a.actionName) == name || core.Untracked(cx, a.actionLabel) == name) {
					invoke(a)
					return
				}
			}
		}
	}

	// Optional context menu (secondary click on desktop/web, long press on touch).
	var menuNode core.Node
	var onContextMenu func(core.ContextMenuEvent)
	var onTouch func(core.TouchEvent)
	if !s.NoContextMenu {
		menuOpen := core.NewSignal(cx, false)
		menuState := newPopup(cx, menuOpen.Get, false, func(open bool, _ Reason) { menuOpen.Set(open) }, nil, nil)
		menuPoint := core.NewSignal(cx, core.Point{})
		openMenu := func(at core.Point, r Reason) {
			if is(s.Disabled) || len(core.Untracked(cx, a11yActions)) == 0 {
				return
			}
			closeRow(false)
			menuPoint.Set(at)
			menuState.set(true, r)
		}
		var stopHold func() bool
		var holdAt core.Point
		endHold := func() {
			if stopHold != nil {
				stopHold()
				stopHold = nil
			}
		}
		onContextMenu = func(e core.ContextMenuEvent) { openMenu(e.PagePosition, ReasonContextMenu) }
		onTouch = func(e core.TouchEvent) {
			if core.Untracked(cx, env.Desktop) || len(e.Touches) == 0 {
				return
			}
			at := e.Touches[0].PagePosition
			switch e.Phase {
			case core.TouchStart:
				endHold()
				if len(e.Touches) != 1 {
					return
				}
				holdAt = at
				stopHold = cx.AfterFunc(menuHold, func() {
					stopHold = nil
					openMenu(holdAt, ReasonLongPress)
				})
			case core.TouchMove:
				if dx, dy := at.X-holdAt.X, at.Y-holdAt.Y; dx*dx+dy*dy > menuSlopSquared {
					endHold()
				}
			default:
				endHold()
			}
		}
		itemsNode := core.Dynamic(func(cx *core.Scope) core.Node {
			var nodes []core.Node
			addSide := func(side SwipeSide, list []SwipeAction) {
				for _, act := range list {
					if act.Disabled {
						continue
					}
					if s.RenderMenuItem != nil {
						item := act
						item.OnPress = func() { invoke(act) }
						nodes = append(nodes, s.RenderMenuItem(cx, side, item))
						continue
					}
					mi := MenuItem{
						OnSelect: func() { invoke(act) },
					}
					if act.LabelFunc != nil {
						mi.LabelFunc = act.actionLabel
						mi.Children = []core.Node{core.Text{ContentFunc: act.actionLabel}}
					} else {
						mi.Label = act.actionLabel()
						mi.Children = []core.Node{core.Text{Content: act.actionLabel()}}
					}
					nodes = append(nodes, mi)
				}
			}
			addSide(SwipeLeading, s.leadingActions())
			addSide(SwipeTrailing, s.trailingActions())
			return core.Group(nodes)
		})
		menuNode = menuSurface(cx, menuState, nil, func() core.Bounds { return core.Bounds{Origin: menuPoint.Get()} }, menuParts{
			placement:    core.PlaceBottom,
			align:        core.AlignStart,
			presentation: s.MenuPresentation,
			offset:       2,
			margin:       8,
			popup:        parts.Of(s.MenuPopupClass, s.MenuPopupStyle, s.MenuPopupStyleFunc),
			backdrop:     parts.Of(s.MenuBackdropClass, s.MenuBackdropStyle, s.MenuBackdropStyleFunc),
			starting:     parts.Part{Class: s.MenuStartingClass, Style: s.MenuStartingStyle},
			ending:       parts.Part{Class: s.MenuEndingClass, Style: s.MenuEndingStyle},
		}, newMenuLevel(cx), []core.Node{itemsNode})
	}

	escapeKey := bindWhile(func() bool { return !is(s.Disabled) && currentOpen() != SwipeClosed }, core.KeyAuto, false,
		controlKey{"escape", false, func() { closeRow(true) }})

	hasAny := len(s.Leading) > 0 || s.LeadingFunc != nil || len(s.Trailing) > 0 || s.TrailingFunc != nil
	root := core.View{
		TestID:                   s.TestID,
		Label:                    s.Label,
		LabelFunc:                s.LabelFunc,
		Accessible:               hasAny,
		AccessibilityActionsFunc: a11yActions,
		OnAccessibilityAction:    onA11yAction,
		OnContextMenu:            onContextMenu,
		OnTouch:                  onTouch,
		Class:                    s.Class,
		Style:                    core.Style{Position: core.Relative, Overflow: core.Hidden}.Merge(s.Style),
		StyleFunc:                s.StyleFunc,
		Tooltip:                  s.Tooltip,
		OnLayout: func(b core.Bounds) {
			rowWidth.Set(float64(b.Size.Width))
			if s.OnLayout != nil {
				s.OnLayout(b)
			}
		},
		Children: slices.Clip([]core.Node{
			buildTray(SwipeLeading),
			buildTray(SwipeTrailing),
			content,
			escapeKey,
		}),
	}
	if menuNode != nil {
		return core.Group{root, menuNode}
	}
	return root
}

// withFocusable renders a Button with an explicit reactive Focusable predicate
// so hidden swipe action buttons stay out of the desktop Tab order until revealed.
func (b Button) withFocusable(focusable func() bool) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		disabled := func() bool { return is(b.Disabled) }
		var press func(core.PressEvent)
		if b.OnPress != nil {
			press = func(e core.PressEvent) {
				if !disabled() {
					b.OnPress(e)
				}
			}
		}
		return core.View{
			Ref:       b.Ref,
			Class:     b.Class,
			Style:     b.Style,
			StyleFunc: b.StyleFunc,
			OnPress:   press,
			Disabled:  disabled,
			Focusable: focusable,
			Role:      core.RoleButton,
			Label:     b.Label,
			LabelFunc: b.LabelFunc,
			TestID:    b.TestID,
			Children:  b.Children,
		}
	})
}
