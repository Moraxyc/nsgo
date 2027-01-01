package base

import (
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// activeContextMenus tracks the single open drawn ContextMenu per core.Env so
// opening another ContextMenu closes the previous one with ReasonPressOutside.
// Entries are removed when closed or disposed, keeping no state across engines.
type activeContextMenu struct {
	token *int
	close func()
}

var (
	activeContextMenusMu sync.Mutex
	activeContextMenus   = map[*core.Env]activeContextMenu{}
)

func claimActiveContextMenu(env *core.Env, token *int, closeFn func()) {
	activeContextMenusMu.Lock()
	prev := activeContextMenus[env]
	activeContextMenus[env] = activeContextMenu{token: token, close: closeFn}
	activeContextMenusMu.Unlock()
	if prev.token != nil && prev.token != token && prev.close != nil {
		prev.close()
	}
}

func closeOtherContextMenu(env *core.Env, token *int) {
	activeContextMenusMu.Lock()
	prev := activeContextMenus[env]
	if prev.token != nil && prev.token != token {
		delete(activeContextMenus, env)
	}
	activeContextMenusMu.Unlock()
	if prev.token != nil && prev.token != token && prev.close != nil {
		prev.close()
	}
}

func releaseActiveContextMenu(env *core.Env, token *int) {
	activeContextMenusMu.Lock()
	if cur := activeContextMenus[env]; cur.token == token {
		delete(activeContextMenus, env)
	}
	activeContextMenusMu.Unlock()
}

// touchHold tracks a single-finger long-press hold: it arms menuHold on
// TouchStart, cancels on movement past menuSlop or TouchCancel, and opens
// immediately on TouchEnd if the touch duration has already reached menuHold
// before the timer fired (longbridge/nsh#5968).
type touchHold struct {
	stop  func() bool
	at    core.Point
	start time.Duration
}

func (h *touchHold) cancel() {
	if h.stop != nil {
		h.stop()
		h.stop = nil
	}
}

func (h *touchHold) handle(cx *core.Scope, e core.TouchEvent, open func(core.Point)) {
	if len(e.Touches) == 0 {
		return
	}
	at := e.Touches[0].PagePosition
	switch e.Phase {
	case core.TouchStart:
		h.cancel()
		if len(e.Touches) != 1 {
			return
		}
		h.at = at
		h.start = e.Time
		h.stop = cx.AfterFunc(menuHold, func() {
			h.stop = nil
			open(h.at)
		})
	case core.TouchMove:
		if dx, dy := at.X-h.at.X, at.Y-h.at.Y; dx*dx+dy*dy > menuSlopSquared {
			h.cancel()
		}
	case core.TouchEnd:
		if h.stop != nil && e.Time >= h.start && e.Time-h.start >= menuHold {
			at := h.at
			h.cancel()
			open(at)
			return
		}
		h.cancel()
	default:
		h.cancel()
	}
}

// ContextMenu opens a menu of MenuItems about its trigger, at the pointer
// or as a sheet as Presentation says: a secondary click opens it, and on
// touch screens a finger resting 400 ms on the trigger, cancelling any
// in-progress press on the trigger while shorter taps and scroll views
// around it go on. The platform's context menu key (core.View.OnContextMenu)
// opens it beside the view with the keyboard focus in the trigger and focuses
// its first item. Text inputs in the trigger open it in place of the platform's
// menu, as their OnContextMenu would (core.ProvideInputContextMenu).
//
// With IOS.ContextMenu set, the trigger opens the system's own menu of those items where iOS has one (core.SystemContextMenuAvailable), and Children are the menu of the text inputs in the trigger, of Open and of the other platforms.
type ContextMenu struct {
	Open         func() bool
	OnOpenChange func(open bool, reason Reason)
	OnOpen       func()
	OnClose      func()
	OnCancel     func()
	// OnPosition reports where the popup went, as Popover's.
	OnPosition func(core.OverlayPosition)
	Disabled   bool
	// NoLongPress disables ContextMenu's built-in touch long-press trigger,
	// for triggers that handle long presses themselves (such as entering
	// selection mode on a message row).
	NoLongPress bool
	// AnchorAt supplies the page point to anchor the popup when opened
	// programmatically via Open (rather than via OnContextMenu or long press).
	AnchorAt func() core.Point
	// Presentation is a popup at the pointer, or a sheet.
	Presentation Presentation
	// NoCloseOnPressOutside keeps a popup context menu open on presses outside;
	// OnCancel still hears them. Secondary-clicking another ContextMenu's trigger
	// still closes this one with ReasonPressOutside so only one drawn context
	// menu stays open at a time. A menu presented as a sheet still closes on
	// backdrop presses.
	NoCloseOnPressOutside bool
	// ConsumeOutsidePress, when it returns true (and NoCloseOnPressOutside is
	// false), places a transparent backdrop behind a popup context menu so a
	// press outside closes the menu and does not reach what is underneath.
	ConsumeOutsidePress func() bool

	// Offset and Margin place the popup beside the pointer.
	Offset, Margin core.Points
	Class          string // the content's
	Style          core.Style
	StyleFunc      func() core.Style
	PopupClass     string
	PopupStyle     core.Style
	PopupStyleFunc func() core.Style
	// StartingStyle and EndingStyle are Menu's.
	StartingClass     string
	StartingStyle     core.Style
	EndingClass       string
	EndingStyle       core.Style
	BackdropClass     string
	BackdropStyle     core.Style
	BackdropStyleFunc func() core.Style
	Trigger           core.Node
	Children          []core.Node
	TestID            string
	// OnLayout, OnFocusIn, OnFocusOut and Tooltip are its view's, as a core.View's.
	OnLayout              func(core.Bounds)
	OnFocusIn, OnFocusOut func()
	Tooltip               core.Node
	// IOS are its view's, as a core.View's. Disabled takes its ContextMenu away.
	IOS core.IOSViewProps
}

// Render implements core.Node.
func (m ContextMenu) Render(cx *core.Scope) core.Node {
	// Without a trigger nothing opens the menu and nothing is shown: passing
	// the content in Children (the menu's items) is a common slip that compiles.
	if m.Trigger == nil {
		logging.Warnf("base: `ContextMenu` has no `Trigger`: nothing is shown; put the content the menu opens on in `Trigger`, and its menu items in `Children`")
	}
	st := newPopup(cx, m.Open, false, m.OnOpenChange, m.OnOpen, m.OnClose)
	st.onCancel = m.OnCancel
	anchorBounds := core.NewSignal(cx, core.Bounds{})
	level := newMenuLevel(cx)
	st.focusBack(cx, nil, level.panel)
	reset := core.NewSignal(cx, 0)
	mounted := core.NewSignal(cx, core.Untracked(cx, st.open))
	triggerRef := new(core.Ref)
	env := cx.Env()
	token := new(int)
	closeSelf := func() { st.set(false, ReasonPressOutside) }
	var fromTrigger bool
	cx.Effect(func() {
		if st.open() {
			cx.Untrack(func() {
				mounted.Set(true)
				if !fromTrigger {
					anchorBounds.Set(core.Bounds{})
				}
				fromTrigger = false
				claimActiveContextMenu(env, token, closeSelf)
			})
		} else {
			releaseActiveContextMenu(env, token)
		}
	})
	cx.Cleanup(func() { releaseActiveContextMenu(env, token) })
	// open asks for the menu at a place, byKey when a key did, whose menu focuses its first item.
	open := func(at core.Bounds, r Reason, byKey bool) {
		if m.Disabled {
			return
		}
		closeOtherContextMenu(env, token)
		if r == ReasonLongPress {
			triggerRef.CancelPress()
		}
		wasOpen := core.Untracked(cx, st.open)
		fromTrigger = true
		mounted.Set(true)
		level.focusFirst = byKey // a request the app refuses leaves nothing to the next
		anchorBounds.Set(at)
		if wasOpen {
			reset.Set(reset.GetUntracked() + 1)
		}
		st.set(true, r)
	}
	// ask opens it where the platform's request says: beside a field's text or what a key asked for, else at the pointer.
	ask := func(e core.ContextMenuEvent) {
		if m.Disabled {
			return
		}
		at := e.Anchor
		if at.Size.Width == 0 && at.Size.Height == 0 {
			at = core.Bounds{Origin: e.PagePosition}
		}
		open(at, ReasonContextMenu, e.Keyboard)
	}
	view := core.View{Ref: triggerRef, Class: m.Class, Style: m.Style, StyleFunc: m.StyleFunc, TestID: m.TestID, OnLayout: m.OnLayout, OnFocusIn: m.OnFocusIn, OnFocusOut: m.OnFocusOut, Tooltip: m.Tooltip, IOS: m.IOS,
		Children: []core.Node{core.Func(func(cx *core.Scope) core.Node {
			// The inputs in the trigger open this menu in place of the platform's.
			if !m.Disabled {
				core.ProvideInputContextMenu(cx, ask)
			}
			return m.Trigger
		})}}
	if m.Disabled {
		view.IOS.ContextMenu = nil
	}
	if m.IOS.ContextMenu == nil || !core.Untracked(cx, func() bool { return core.SystemContextMenuAvailable(cx) }) {
		view.OnContextMenu = ask
		// Observed, never claimed: shorter taps and scroll views go on,
		// while a hold that opens the menu cancels the trigger's press.
		view.TouchPassive = true
		var hold touchHold
		view.OnTouch = func(e core.TouchEvent) {
			if m.NoLongPress || core.Untracked(cx, env.Desktop) {
				return
			}
			hold.handle(cx, e, func(at core.Point) { open(core.Bounds{Origin: at}, ReasonLongPress, false) })
		}
	}
	return core.Group{
		view,
		core.Show{
			When: mounted.Get,
			Then: func(cx *core.Scope) core.Node {
				return menuSurface(cx, st, nil, func() core.Bounds {
					if b := anchorBounds.Get(); b != (core.Bounds{}) {
						return b
					}
					if m.AnchorAt != nil {
						return core.Bounds{Origin: m.AnchorAt()}
					}
					return core.Bounds{}
				}, menuParts{placement: core.PlaceBottom, align: core.AlignStart, onPosition: m.OnPosition,
					presentation:          m.Presentation,
					noCloseOnPressOutside: m.NoCloseOnPressOutside,
					consumeOutsidePress:   m.ConsumeOutsidePress,
					reset:                 reset,
					offset:                m.Offset, margin: m.Margin, popup: parts.Of(m.PopupClass, m.PopupStyle, m.PopupStyleFunc),
					backdrop: parts.Of(m.BackdropClass, m.BackdropStyle, m.BackdropStyleFunc),
					starting: parts.Part{Class: m.StartingClass, Style: m.StartingStyle},
					ending:   parts.Part{Class: m.EndingClass, Style: m.EndingStyle}}, level, m.Children)
			},
		},
	}
}
