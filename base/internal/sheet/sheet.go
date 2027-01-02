// Package sheet is the sheet base's dialogs, menus and docks come up as:
// a panel from an edge of the window over a fading backdrop.
package sheet

import (
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/core"
)

// How long a sheet takes to come in and to go, as NSH's.
const (
	sheetIn  = 280 * time.Millisecond
	sheetOut = 200 * time.Millisecond
)

// A bottom sheet that follows downward drags closes on a release past
// this share of its height or this speed in points a second.
const (
	swipeShare    = 0.3
	swipeVelocity = 800
)

// Motion moves a panel in from an edge over a fading backdrop and
// back out, as NSH's SheetMotion: the platform runs both on animated
// values, and the parts stay in the tree until the motion out is over.
type Motion struct {
	cx *core.Scope
	// shown: the parts are in the tree, while open and while they go.
	shown *core.Signal[bool]
	// settled: it came in and has not started to go.
	settled *core.Signal[bool]
	// closing: it goes, and leaves the tree once its motion is over.
	closing *core.Signal[bool]
	// fade is the backdrop's opacity and how far in the panel is; drag
	// how far a finger pulled the panel down, in points.
	fade, drag   *core.AnimatedValue
	awayX, awayY *core.AnimatedValue
	// x and y are the panel's translation; remaining is how far out it
	// still is, 1 at its edge and 0 in.
	x, y, remaining core.AnimatedNode
	away            [2]float64
	// rest is where drag rests while it is in: 0, or how far below its
	// top a sheet with detents stands; cameTo is the rest its last motion
	// in went to.
	rest, cameTo float64
	side         core.Placement
	// entering: shown, waiting for the panel's size to come in from.
	entering bool
	// generation tells a motion's end from an older one's.
	generation int
	// run and stopTimer are the active motion's animation and fallback
	// timer, owned by cx so re-running the open effect never cancels them.
	run       *core.AnimationRun
	stopTimer func() bool
}

// NewMotion returns a motion following open, its panel on side.
func NewMotion(cx *core.Scope, open func() bool, side core.Placement) *Motion {
	m := &Motion{cx: cx, side: side,
		shown: core.NewSignal(cx, false), settled: core.NewSignal(cx, false), closing: core.NewSignal(cx, false),
		fade: core.NewAnimatedValue(cx, 0), drag: core.NewAnimatedValue(cx, 0),
		awayX: core.NewAnimatedValue(cx, 0), awayY: core.NewAnimatedValue(cx, 0)}
	remaining := core.Interpolate(m.fade, core.Interpolation{Input: []float64{0, 1}, Output: []float64{1, 0}})
	// The finger pulls the panel down, never up.
	down := core.Interpolate(m.drag, core.Interpolation{Input: []float64{0, 1}, Output: []float64{0, 1},
		ExtrapolateRight: core.ExtrapolateExtend})
	m.remaining = remaining
	m.x = core.Mul(m.awayX, remaining)
	m.y = core.Add(core.Mul(m.awayY, remaining), down)
	isOpen := core.NewMemo(cx, open)
	cx.Effect(func() {
		o := isOpen.Get()
		cx.Untrack(func() { m.follow(o) })
	})
	return m
}

// Shown reports, tracked, whether the sheet is in the tree.
func (m *Motion) Shown() bool { return m.shown.Get() }

// There reports, tracked, whether the sheet is there for its lifecycle:
// from when it came in until it is gone.
func (m *Motion) There() bool {
	return m.settled.Get() || m.shown.Get() && m.closing.Get()
}

func (m *Motion) reduced() bool { return core.Untracked(m.cx, m.cx.Env().ReduceMotion) }

func isBottom(side core.Placement) bool {
	return side == core.PlaceBottom || side == core.PlaceDefault
}

func (m *Motion) follow(open bool) {
	if open {
		if m.closing.GetUntracked() {
			// Opened again on its way out: back in from where it is.
			m.closing.Set(false)
			m.comeIn()
			return
		}
		if m.shown.GetUntracked() {
			return
		}
		if core.Untracked(m.cx, m.cx.Env().KeyboardHeight) > 0 {
			// Before the content is mounted: a field in it with AutoFocus asks for the focus after this, and keeps the keyboard up.
			m.cx.DismissKeyboard()
		}
		m.fade.Set(0)
		m.drag.Set(0)
		m.shown.Set(true)
		// Out of sight until the panel is laid out: as far as the window.
		m.setAway(core.Untracked(m.cx, m.cx.Env().Window))
		m.entering = true
		return
	}
	if !m.shown.GetUntracked() || m.closing.GetUntracked() {
		return
	}
	if isBottom(m.side) && core.Untracked(m.cx, m.cx.Env().KeyboardHeight) > 0 {
		m.cx.DismissKeyboard()
	}
	gen := m.next()
	m.entering = false
	m.settled.Set(false)
	if m.reduced() {
		m.shown.Set(false)
		return
	}
	m.closing.Set(true)
	out := core.TimingConfig{Duration: sheetOut, Easing: core.BezierEasing(core.EaseIn)}
	gone := func() {
		if m.generation == gen && m.closing.GetUntracked() {
			m.stop()
			m.closing.Set(false)
			m.shown.Set(false)
		}
	}
	// Gone when the platform reports the motion's end, or after its time
	// on one that reports none. Run under cx, not the open effect's owner,
	// so re-running the effect cannot cancel the motion or its fallback.
	m.cx.Run(func() {
		run := m.cx.StartAnimation(core.Parallel(core.Timing(m.drag, 0, out), core.Timing(m.fade, 0, out)),
			func(bool) { gone() })
		if m.generation == gen && m.closing.GetUntracked() {
			m.run = run
			m.stopTimer = m.cx.AfterFunc(sheetOut, gone)
		}
	})
}

// laidOut gives the panel's size, which it comes in from.
func (m *Motion) laidOut(size core.Size) {
	m.setAway(size)
	if m.entering {
		m.entering = false
		m.comeIn()
	}
}

// comeIn moves the panel from where it is to its place and the backdrop
// to opaque; it is settled once there.
func (m *Motion) comeIn() {
	gen := m.next()
	m.cameTo = m.rest
	if m.reduced() {
		m.drag.Set(m.rest)
		m.fade.Set(1)
		m.settled.Set(true)
		return
	}
	in := core.TimingConfig{Duration: sheetIn, Easing: core.BezierEasing(core.EaseOut)}
	finished := false
	there := func(fromAnim bool) {
		if m.generation == gen && !m.closing.GetUntracked() && m.shown.GetUntracked() {
			m.clearTimer()
			if fromAnim {
				finished = true
				m.run = nil
			}
			m.settled.Set(true)
		}
	}
	// Run under cx, not the open effect's or Show's owner, so re-running
	// the open effect cannot cancel the motion or its fallback.
	m.cx.Run(func() {
		run := m.cx.StartAnimation(core.Parallel(core.Timing(m.drag, m.rest, in), core.Timing(m.fade, 1, in)),
			func(bool) { there(true) })
		if !finished && m.generation == gen && !m.closing.GetUntracked() && m.shown.GetUntracked() {
			m.run = run
			if !m.settled.GetUntracked() {
				m.stopTimer = m.cx.AfterFunc(sheetIn, func() { there(false) })
			}
		}
	})
}

func (m *Motion) clearTimer() {
	if m.stopTimer != nil {
		m.stopTimer()
		m.stopTimer = nil
	}
}

func (m *Motion) stop() {
	m.clearTimer()
	if m.run != nil {
		r := m.run
		m.run = nil
		r.Stop()
	}
}

func (m *Motion) next() int {
	m.generation++
	m.stop()
	return m.generation
}

// setAway sets the translation that puts a panel of size out of sight
// past its side; Left and Right swap where the layout runs right to left.
func (m *Motion) setAway(size core.Size) {
	var x, y float64
	w, h := float64(size.Width), float64(size.Height)
	rtl := core.Untracked(m.cx, m.cx.Env().RTL)
	switch m.side {
	case core.PlaceTop:
		y = -h
	case core.PlaceLeft:
		x = -w
	case core.PlaceRight:
		x = w
	default:
		y = h
	}
	if rtl {
		x = -x
	}
	if x != m.away[0] {
		m.awayX.Set(x)
	}
	if y != m.away[1] {
		m.awayY.Set(y)
	}
	m.away = [2]float64{x, y}
}

func applyBottomKeyboard(s *core.Style, base core.Style, winH, safeTop, kb core.Points) {
	baseBottom := core.Points(0)
	curBottom := s.Bottom
	if curBottom == (core.Length{}) {
		curBottom = base.Bottom
	}
	if curBottom == (core.Length{}) {
		s.Bottom = core.Pt(kb)
	} else if p, ok := curBottom.Points(); ok {
		baseBottom = p
		s.Bottom = core.Pt(p + kb)
	} else if winH > 0 {
		if p := curBottom.Resolve(winH); !p.IsAuto() {
			baseBottom = p
			s.Bottom = core.Pt(p + kb)
		}
	}
	if winH <= 0 {
		return
	}
	avail := max(winH-safeTop-kb-baseBottom, 0)
	curMax := s.MaxHeight
	if curMax == (core.Length{}) {
		curMax = base.MaxHeight
	}
	if curMax != (core.Length{}) {
		if resolved := curMax.Resolve(winH); !resolved.IsAuto() {
			avail = min(avail, resolved)
		}
	}
	s.MaxHeight = core.Pt(avail)
}

// panelPlace is where a panel on side sits in its layer.
func panelPlace(side core.Placement) core.Style {
	zero := core.Pt(0)
	switch side {
	case core.PlaceTop:
		return core.Style{Position: core.Absolute, Left: zero, Right: zero, Top: zero}
	case core.PlaceLeft:
		return core.Style{Position: core.Absolute, Top: zero, Bottom: zero, Left: zero}
	case core.PlaceRight:
		return core.Style{Position: core.Absolute, Top: zero, Bottom: zero, Right: zero}
	}
	return core.Style{Position: core.Absolute, Left: zero, Right: zero, Bottom: zero}
}

// Layer is what a sheet shows while its motion is shown: a backdrop
// over the whole root view whose presses backdropPress hears, fading
// with the motion, and the panel on side.
type Layer struct {
	Motion        *Motion
	Side          core.Placement
	Backdrop      parts.Part
	BackdropPress func()
	Panel         parts.Part
	Starting      parts.Part
	Ending        parts.Part
	// Swipe lets a finger drag the panel down, and Swiped hears a release
	// that asks it to close.
	Swipe  bool
	Swiped func()
	Cancel func()
	// Confirm, when set, is what Return does while the sheet is shown.
	Confirm func()
	// Role is what screen readers announce the panel as, one that groups what is inside. None: they pass over the panel and its Label to its content.
	Role                         core.Role
	Label                        string
	LabelFunc                    func() string
	AccessibilityDescription     string
	AccessibilityDescriptionFunc func() string
	Busy                         func() bool
	TestID                       string
	TestIDFunc                   func() string
	Content                      []core.Node
	// Detents, when set on a bottom sheet, are the heights it rests at,
	// in the app's order, in a viewport screen tall with room below the
	// insets at its top: the panel is as tall as the largest and stands lower
	// for a smaller one, and a drag moves it between them. None: as tall
	// as its content.
	Detents func(screen, room core.Points) []core.Points
	// Detent is the index of the detent it rests at, tracked; one out of
	// range is the smallest. DetentChange hears the user move it to
	// another.
	Detent       func() int
	DetentChange func(i int)
	// Grabber, when set, is a handle at the top of the panel.
	Grabber *Grabber
	// PanelRef, when set, attaches to the sheet's panel view.
	PanelRef *core.Ref
	// OnFocusIn and OnFocusOut hear the keyboard focus enter and leave the panel, as View's.
	OnFocusIn, OnFocusOut func()
	// LaidOut runs after the panel lays out.
	LaidOut func()
	// Layer styles the overlay holding the backdrop and the panel.
	Layer parts.Part
	// Bounds, when set, confines the layer overlay (both backdrop and panel)
	// to the returned frame in its overlay host, clipping the sliding panel
	// to that frame and adjusting bottom keyboard lift for its bottom offset.
	Bounds func() core.BoundsEvent
}

// Node is the layer.
func (l Layer) Node() core.Node {
	m := l.Motion
	return core.Show{When: m.shown.Get, Then: func(cx *core.Scope) core.Node {
		if l.Confirm != nil {
			cx.OnKey("enter", l.Confirm)
		}
		env := cx.Env()
		bottom := isBottom(l.Side)
		var d *detents
		if bottom && l.Detents != nil {
			d = &detents{cx: cx, l: l, m: m, viewport: core.NewSignal[core.Points](cx, 0), laid: core.NewSignal[core.Points](cx, 0)}
			d.follow()
		}
		// The backdrop fades with the panel and with a drag away.
		extent := core.NewAnimatedValue(cx, 1)
		var opacity, translateY core.AnimatedNode
		if d == nil {
			down := core.Interpolate(m.drag, core.Interpolation{Input: []float64{0, 1}, Output: []float64{0, 1},
				ExtrapolateRight: core.ExtrapolateExtend})
			opacity = core.Interpolate(core.Sub(m.fade, core.Div(down, extent)),
				core.Interpolation{Input: []float64{0, 1}, Output: []float64{0, 1}})
			translateY = m.y
		} else {
			// Where a drag stops, and where and over how far the backdrop
			// fades below the lowest detent.
			shape := core.Untracked(cx, d.shape)
			var values [3]*core.AnimatedValue
			for i, v := range shape {
				values[i] = core.NewAnimatedValue(cx, v)
			}
			cx.Effect(func() {
				next := d.shape()
				for i, v := range next {
					if v != shape[i] {
						values[i].Set(v)
					}
				}
				shape = next
			})
			opacity, translateY = d.opacity(values[1], values[2]), d.translateY(values[0])
		}
		var height core.Points = 1
		backdrop := parts.Backdrop(core.View{Class: l.Backdrop.Class,
			Style:     parts.Fill.Merge(l.Backdrop.Style).Merge(core.Style{Animated: &core.AnimatedStyle{Opacity: opacity}}),
			StyleFunc: l.Backdrop.Fn}, l.BackdropPress)
		if d != nil {
			// It covers the layer the sheet is presented in: the detents'
			// viewport.
			backdrop.OnLayout = func(b core.Bounds) {
				if b.Size.Height != d.viewport.GetUntracked() {
					d.viewport.Set(b.Size.Height)
				}
			}
		}
		content := l.Content
		if l.Grabber != nil {
			content = append([]core.Node{grabber(l.Grabber, d)}, content...)
		}
		// The panel takes Starting until its motion in settles and Ending once it closes, reading them as the motion goes, as the Show's content is built once.
		var wasKB core.Points = -1
		panelRef := l.PanelRef
		if panelRef == nil {
			panelRef = new(core.Ref)
		}
		panelFn := func() core.Style {
			var s core.Style
			if l.Panel.Fn != nil {
				s = l.Panel.Fn()
			}
			for _, p := range []struct {
				on   bool
				part parts.Part
			}{{!m.settled.Get(), l.Starting}, {m.closing.Get(), l.Ending}} {
				if p.on {
					s = s.Merge(p.part.Style)
					if p.part.Fn != nil {
						s = s.Merge(p.part.Fn())
					}
				}
			}
			if d != nil && l.Panel.Style.Height == (core.Length{}) && s.Height == (core.Length{}) {
				if h, ok := d.largest(); ok {
					s.Height = core.Pt(h)
				}
			}
			if bottom {
				kb := max(env.KeyboardHeight(), 0)
				availH := env.Window().Height
				safeTop := max(env.SafeArea().Top, 0)
				if l.Bounds != nil {
					e := l.Bounds()
					if e.Frame.Size.Width > 0 && e.Frame.Size.Height > 0 {
						bottomInset := max(e.Host.Height-(e.Frame.Origin.Y+e.Frame.Size.Height), 0)
						kb = max(kb-bottomInset, 0)
						availH = e.Frame.Size.Height
						safeTop = max(safeTop-e.Frame.Origin.Y, 0)
					}
				}
				if wasKB >= 0 && wasKB != kb {
					d := core.Untracked(cx, env.KeyboardDuration)
					panelRef.AnimateLayout(core.LayoutAnimation{Update: &core.LayoutTransition{Curve: core.LayoutKeyboard, Duration: d}})
				}
				wasKB = kb
				if kb > 0 {
					applyBottomKeyboard(&s, l.Panel.Style, availH, safeTop, kb)
				}
			}
			return s
		}
		var panelClassFn func() string
		if l.Starting.Class != "" || l.Ending.Class != "" {
			panelClassFn = func() string {
				var c string
				if !m.settled.Get() {
					c = parts.JoinClasses(c, l.Starting.Class)
				}
				if m.closing.Get() {
					c = parts.JoinClasses(c, l.Ending.Class)
				}
				return c
			}
		}
		panel := core.View{
			Ref:        panelRef,
			FocusScope: true,
			Class:      l.Panel.Class, ClassFunc: panelClassFn,
			Style: panelPlace(l.Side).Merge(l.Panel.Style).Merge(core.Style{Animated: &core.AnimatedStyle{
				TranslateX: m.x, TranslateY: translateY}}),
			StyleFunc: panelFn, Role: l.Role, Label: l.Label, LabelFunc: l.LabelFunc, AccessibilityDescription: l.AccessibilityDescription,
			AccessibilityDescriptionFunc: l.AccessibilityDescriptionFunc, Busy: l.Busy, TestID: l.TestID, TestIDFunc: l.TestIDFunc, Children: content,
			// Its blank space takes presses, which would reach the backdrop.
			OnPress: func(core.PressEvent) {}, NoFocus: true, OnFocusIn: l.OnFocusIn, OnFocusOut: l.OnFocusOut,
			OnLayout: func(b core.Bounds) {
				height = max(b.Size.Height, 1)
				extent.Set(float64(height))
				if d != nil {
					if b.Size.Height != d.laid.GetUntracked() {
						d.laid.Set(b.Size.Height)
					}
					m.rest = core.Untracked(cx, d.target)
				}
				m.laidOut(b.Size)
				if l.LaidOut != nil {
					l.LaidOut()
				}
			},
		}
		if l.Role == core.RoleNone {
			// Its press is the pointer's alone. Left to its props, the press would make it an accessibility element, which hides what is inside from VoiceOver; a role makes it a container.
			panel.ImportantForAccessibility = core.ImportantNo
		}
		if d != nil && (l.Swipe || len(slices.Compact(slices.Sorted(slices.Values(core.Untracked(cx, d.heights))))) >= 2) {
			panel.PanValues = core.AnimatedXY{Y: m.drag}
			panel.PanActivation = core.PanActivation{ActiveOffsetY: 8, FailOffsetX: 12}
			panel.PanScrollHandoff = true
			panel.OnPan = func(e core.PanEvent) {
				switch e.Phase {
				case core.GestureBegan:
					d.grab()
					// The keyboard would cover the panel the finger moves.
					if env.KeyboardHeight() > 0 {
						cx.DismissKeyboard()
					}
				case core.GestureEnded, core.GestureCancelled:
					d.release(e)
				}
			}
		} else if d == nil && l.Swipe {
			panel.PanValues = core.AnimatedXY{Y: m.drag}
			panel.PanActivation = core.PanActivation{ActiveOffsetY: 8, FailOffsetX: 12}
			// On iOS and Android a scroll view inside at its top hands the drag on.
			panel.PanScrollHandoff = true
			panel.OnPan = func(e core.PanEvent) {
				if e.Phase != core.GestureEnded && e.Phase != core.GestureCancelled {
					return
				}
				distance := max(e.Values.Y, 0)
				if e.Phase == core.GestureEnded && distance > 0 &&
					(distance >= swipeShare*height || e.Velocity.Y >= swipeVelocity) {
					l.Swiped()
				}
				// Still open, as a controlled sheet may stay: it comes back.
				if !m.closing.GetUntracked() {
					m.comeIn()
				}
			}
		}
		layerStyle := parts.Cover.Merge(l.Layer.Style)
		layerStyleFn := l.Layer.Fn
		if l.Bounds != nil {
			layerStyle = core.Style{}
			layerStyleFn = func() core.Style {
				e := l.Bounds()
				var s core.Style
				if e.Frame.Size.Width > 0 && e.Frame.Size.Height > 0 {
					s = core.Style{
						Position: core.Absolute,
						Top:      core.Pt(e.Frame.Origin.Y),
						Width:    core.Pt(e.Frame.Size.Width),
						Height:   core.Pt(e.Frame.Size.Height),
						Overflow: core.Hidden,
					}
					if env.RTL() {
						s.Right = core.Pt(e.Frame.Origin.X)
					} else {
						s.Left = core.Pt(e.Frame.Origin.X)
					}
				} else {
					s = parts.Cover
				}
				s = s.Merge(l.Layer.Style)
				if l.Layer.Fn != nil {
					s = s.Merge(l.Layer.Fn())
				}
				return s
			}
		}
		return core.Overlay{Class: l.Layer.Class, Style: layerStyle, StyleFunc: layerStyleFn,
			PointerEvents: core.PointerEventsBoxNone, OnCancel: l.Cancel, Closing: m.closing.Get, Children: []core.Node{backdrop, panel}}
	}}
}
