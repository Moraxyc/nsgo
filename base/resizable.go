package base

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/core"
)

// Resizable panels follow gpui-base's resizable module, as NSH's do: a
// ResizablePanelGroup lays its ResizablePanels out along one axis with a
// handle between each two visible ones, whose drag resizes the panel
// before it; a ResizeHandle is the same band on its own, for anything
// else a drag resizes (a dock's edge).

// Axis is the axis resizable panels are laid out and resized along.
type Axis uint8

const (
	// Horizontal lays panels out side by side, their handles dragged left
	// and right.
	Horizontal Axis = iota
	// Vertical stacks them, their handles dragged up and down.
	Vertical
)

// PanelMinSize is the smallest a resizable panel gets by default, and
// PanelMaxSize what it is unbounded at.
const (
	PanelMinSize core.Points = 100
	PanelMaxSize core.Points = math.MaxFloat32
)

// A handle's band is 3 points across, its line in the middle, and takes
// 10 points more either side on touch screens; screen readers move it 10
// points a step.
const (
	handleSlop  core.Points = 10
	handleStep              = parts.HandleStep
	handleGroup             = "resize-handle"
)

// ResizablePanelGroup lays out its Panels along Axis, each visible
// one at the size it wants: the size the user last dragged it to, else
// its Size. Panels without a size share what is left; when every panel
// has one, they share what is left over in proportion. A group too small
// for them shrinks them, fixed ones aside, and they come back as room
// returns; one too short for their minimums shares its length in
// proportion to them.
//
// A handle sits on each boundary between two visible panels: a band with
// the resize cursor and the adjustable role, whose drag resizes the
// panel before it, taking from the panels after it, nearest first, as
// far as their minimums let it, and Escape during the drag puts the
// panels back. Screen readers move it 10 points a step. A double click or
// tap on it restores the two panels beside it: they forget the sizes the
// user dragged them to and take their Size again, or share the room.
// The band is a group (Style.Group "resize-handle") that also exposes
// data-pressed and data-dragging, so HandleStyle and HandleThumbStyle can
// follow hover, press and dragging via GroupStyle or HandleStyleOf and
// HandleThumbStyleOf.
type ResizablePanelGroup struct {
	Axis   Axis
	Panels []ResizablePanel
	// OnResize receives every visible panel's size after a drag, a keyboard
	// step, a screen reader's step or a double click on a handle changed them,
	// never after the group resized.
	OnResize func(sizes []core.Points)
	// OnDrag follows a handle drag as it moves, with every visible panel's
	// live sizes. It ends with GestureEnded on release (after OnResize,
	// when sizes changed) or GestureCancelled on Escape or cancellation,
	// even when sizes return to where the drag began.
	OnDrag func(ResizeDrag)
	// OnHandleStateChange follows each handle's pointer progression.
	OnHandleStateChange func(ResizeHandleContext)
	Disabled            func() bool

	Class     string
	Style     core.Style
	StyleFunc func() core.Style
	// HandleStyle styles each handle's line: 1 point across and as long
	// as the boundary unless it says otherwise.
	HandleClass     string
	HandleStyle     core.Style
	HandleStyleFunc func() core.Style
	// HandleStyleOf merges a handle- and state-dependent style over
	// HandleStyle and HandleStyleFunc.
	HandleStyleOf func(ResizeHandleContext) core.Style
	// HandleThumbClass or HandleThumbStyle, when set, styles a grip
	// centered on the line, drawn upright as on a vertical line and
	// turned a quarter on a horizontal one.
	HandleThumbClass     string
	HandleThumbStyle     core.Style
	HandleThumbStyleFunc func() core.Style
	// HandleThumbStyleOf merges a handle- and state-dependent style over
	// HandleThumbStyle and HandleThumbStyleFunc.
	HandleThumbStyleOf func(ResizeHandleContext) core.Style
	// RenderHandle renders what is inside each handle's line, told which
	// handle it is and how far the pointer has gone with it; it is drawn
	// again when the handle's state changes, never as a drag moves.
	RenderHandle func(cx *core.Scope, h ResizeHandleContext) core.Node
	// HandleLabel names the handles for assistive technology, by default with base's own word for resizing.
	HandleLabel     string
	HandleLabelFunc func() string
	TestID          string
	// OnLayout, OnFocusIn, OnFocusOut and Tooltip are its view's, as a core.View's.
	OnLayout              func(core.Bounds)
	OnFocusIn, OnFocusOut func()
	Tooltip               core.Node
}

// ResizeHandleState is how far the pointer has gone with a handle. A
// drag takes the pointer off the band within a point or two, so the
// handle follows its progression itself rather than its hover.
type ResizeHandleState uint8

const (
	// HandleIdle is a handle the pointer is elsewhere from.
	HandleIdle ResizeHandleState = iota
	// HandleHovered is one the pointer is over.
	HandleHovered
	// HandlePressed is one the pointer went down on and has not dragged.
	HandlePressed
	// HandleDragging is one being dragged.
	HandleDragging
)

func (s ResizeHandleState) String() string {
	return [...]string{"idle", "hovered", "pressed", "dragging"}[s]
}

// Active reports whether the pointer holds the handle: pressed on it or
// dragging it.
func (s ResizeHandleState) Active() bool { return s == HandlePressed || s == HandleDragging }

// ResizeHandleContext is what RenderHandle is told about a handle.
type ResizeHandleContext struct {
	// Index is the boundary after the Index'th visible panel.
	Index int
	Axis  Axis
	State ResizeHandleState
}

// ResizeDrag is a live report of a handle drag in a ResizablePanelGroup.
// Index is the boundary after the Index'th visible panel, Sizes holds every
// visible panel's live size, and Phase follows the drag: GestureBegan as
// it starts, GestureChanged as sizes move, GestureEnded when released and
// GestureCancelled when cancelled (such as by Escape).
type ResizeDrag struct {
	Index int
	Axis  Axis
	Phase core.GesturePhase
	Sizes []core.Points
}

// ResizablePanel is one panel of a ResizablePanelGroup.
type ResizablePanel struct {
	// Size is the size the panel wants along the group, within its
	// range; a new one from the app replaces what the user dragged it to.
	// Without it, or while it returns 0, the panel shares what the others
	// leave.
	Size func() core.Points
	// MinSize and MaxSize bound it: PanelMinSize when MinSize is 0 and
	// none when it is negative, unbounded when MaxSize is 0.
	MinSize, MaxSize core.Points
	// Fixed keeps its size while the group is too small for the panels.
	Fixed bool
	// Visible hides the panel while it returns false; it comes back at
	// the size it wanted.
	Visible func() bool
	// OnResize receives its size after a drag, a step or a double click
	// on a handle beside it changed it.
	OnResize func(size core.Points)
	// OnReset hears a double click on a handle beside the panel before the
	// panel takes its Size again. An app whose Size returns what OnResize
	// stored puts its default back there, and OnResize does not store the
	// size the default comes to over it.
	OnReset   func()
	Class     string
	Style     core.Style
	StyleFunc func() core.Style
	Children  []core.Node
	TestID    string
	// OnLayout, OnFocusIn, OnFocusOut and Tooltip are its view's, as a core.View's.
	OnLayout              func(core.Bounds)
	OnFocusIn, OnFocusOut func()
	Tooltip               core.Node
}

func (p *ResizablePanel) limits() (lo, hi core.Points) {
	lo, hi = p.MinSize, p.MaxSize
	switch {
	case lo == 0:
		lo = PanelMinSize
	case lo < 0:
		lo = 0
	}
	if hi <= 0 {
		hi = PanelMaxSize
	}
	return lo, max(hi, lo)
}

// Render implements core.Node.
func (g ResizablePanelGroup) Render(cx *core.Scope) core.Node {
	horizontal := g.Axis != Vertical
	n := len(g.Panels)
	// user is what a drag gave each panel, NaN for nothing; measured
	// what each was last laid out at.
	user := make([]*core.Signal[core.Points], n)
	measured := make([]core.Points, n)
	for i := range user {
		user[i] = core.NewSignal(cx, core.Points(math.NaN()))
		if f := g.Panels[i].Size; f != nil {
			// A new size from the app replaces the user's.
			first := true
			cx.Effect(func() {
				f()
				if !first {
					cx.Untrack(func() { user[i].Set(core.Points(math.NaN())) })
				}
				first = false
			})
		}
	}
	length := core.NewSignal(cx, core.Points(0))
	visible := func(i int) bool { return g.Panels[i].Visible == nil || g.Panels[i].Visible() }
	shown := core.NewMemoFunc(cx, func() []int {
		var out []int
		for i := range g.Panels {
			if visible(i) {
				out = append(out, i)
			}
		}
		return out
	}, slices.Equal)
	shownPos := core.NewMemoFunc(cx, func() []int {
		pos := make([]int, n)
		for i := range pos {
			pos[i] = -1
		}
		for k, i := range shown.Get() {
			pos[i] = k
		}
		return pos
	}, slices.Equal)
	wanted := func(i int) (core.Points, bool) {
		if u := user[i].Get(); !isNaN(u) {
			return u, true
		}
		if f := g.Panels[i].Size; f != nil {
			if size := f(); size > 0 {
				return size, true
			}
		}
		return 0, false
	}
	allSized := core.NewMemo(cx, func() bool {
		for _, j := range shown.Get() {
			if _, ok := wanted(j); !ok {
				return false
			}
		}
		return true
	})
	// scale cuts every minimum by one ratio when the group is too short
	// for them together.
	scale := core.NewMemo(cx, func() float32 {
		var sum core.Points
		for _, i := range shown.Get() {
			lo, _ := g.Panels[i].limits()
			sum += lo
		}
		if l := length.Get(); sum > l && l > 0 {
			return float32(l / sum)
		}
		return 1
	})
	ranged := func(i int) (lo, hi core.Points) {
		lo, hi = g.Panels[i].limits()
		return lo * core.Points(scale.Get()), hi
	}
	panelStyle := func(i int) func() core.Style {
		return func() core.Style {
			if !visible(i) {
				return core.Style{Display: core.DisplayNone}
			}
			lo, hi := ranged(i)
			all := allSized.Get()
			var s core.Style
			if w, ok := wanted(i); ok {
				w = min(max(w, lo), hi)
				s.FlexBasis, s.FlexGrow, s.FlexShrink = core.Pt(w), 0, core.Shrink(float32(w))
				if all {
					s.FlexGrow = float32(w)
				}
				if g.Panels[i].Fixed {
					s.FlexShrink = core.NoShrink
				}
			} else {
				s.FlexBasis, s.FlexGrow, s.FlexShrink = core.Pt(0), 1, core.Shrink(1)
			}
			if horizontal {
				s.MinWidth, s.MaxWidth = core.Pt(lo), maxLength(hi)
			} else {
				s.MinHeight, s.MaxHeight = core.Pt(lo), maxLength(hi)
			}
			if f := g.Panels[i].StyleFunc; f != nil {
				s = s.Merge(f())
			}
			return s
		}
	}
	disabled := func() bool { return g.Disabled != nil && g.Disabled() }

	// A drag or a step resizes on a state made from the visible panels'
	// sizes as it starts, then reports. Event handlers read untracked.
	var drag, moved *resizeState
	var dragHandle int
	var dragState *core.Signal[ResizeHandleState]
	dragging := core.NewSignal(cx, false)
	emitDrag := func(h int, phase core.GesturePhase, sizes []core.Points) {
		if g.OnDrag != nil {
			g.OnDrag(ResizeDrag{Index: h, Axis: g.Axis, Phase: phase, Sizes: slices.Clone(sizes)})
		}
	}
	start := func() *resizeState {
		st := &resizeState{container: length.GetUntracked()}
		for _, i := range shown.GetUntracked() {
			lo, hi := ranged(i)
			st.sizes = append(st.sizes, measured[i])
			st.ranges = append(st.ranges, [2]core.Points{lo, hi})
			st.fixed = append(st.fixed, g.Panels[i].Fixed)
		}
		return st
	}
	// apply has the panels a resize moved want their new sizes; the one
	// panel without a size, when there is one, keeps none and takes the
	// rest, which is what the resize gives it.
	apply := func(from, to *resizeState) {
		vis := shown.GetUntracked()
		unsized, count := -1, 0
		for _, i := range vis {
			if _, ok := wanted(i); !ok {
				unsized, count = i, count+1
			}
		}
		cx.Batch(func() {
			for k, i := range vis {
				if to.sizes[k] != from.sizes[k] && (count != 1 || i != unsized) {
					user[i].Set(to.sizes[k])
				}
			}
		})
	}
	// reset holds the panels whose OnReset took the change.
	report := func(from, to *resizeState, reset []int) {
		if slices.Equal(from.sizes, to.sizes) {
			return
		}
		for k, i := range shown.GetUntracked() {
			if f := g.Panels[i].OnResize; f != nil && from.sizes[k] != to.sizes[k] && !slices.Contains(reset, i) {
				f(to.sizes[k])
			}
		}
		if g.OnResize != nil {
			g.OnResize(slices.Clone(to.sizes))
		}
	}
	resize := func(from, prev *resizeState, h int, d core.Points) *resizeState {
		to := from.clone()
		to.resizeAtHandle(h, from.sizes[h]+d)
		apply(prev, to)
		return to
	}
	// Escape or cancellation during a drag puts the panels back as they
	// were when it began.
	cancel := func() {
		if drag == nil {
			return
		}
		orig, h, st := drag, dragHandle, dragState
		if moved != nil {
			apply(moved, orig)
		}
		drag, moved, dragState = nil, nil, nil
		dragging.Set(false)
		if st != nil && st.GetUntracked() != HandleIdle {
			st.Set(HandleIdle)
		}
		emitDrag(h, core.GestureCancelled, orig.sizes)
	}
	// A double click or tap on a handle forgets what the user dragged the
	// two panels beside it to, so they take their Size again or share the
	// room, as NSH's does, and reports their sizes once they are laid out.
	var resetFrom *resizeState
	var resetPanels []int
	resetPosted := false
	reset := func(h int) {
		vis := shown.GetUntracked()
		if disabled() || drag != nil || h < 0 || h+1 >= len(vis) {
			return
		}
		pair := vis[h : h+2]
		want := func() (sizes [2]core.Points) {
			for k, i := range pair {
				if u := user[i].GetUntracked(); !isNaN(u) {
					sizes[k] = u
				} else if f := g.Panels[i].Size; f != nil {
					sizes[k] = core.Untracked(cx, f)
				}
			}
			return sizes
		}
		before, from := want(), start()
		var heard []int
		cx.Batch(func() {
			for _, i := range pair {
				if f := g.Panels[i].OnReset; f != nil {
					heard = append(heard, i)
					f()
				}
				user[i].Set(core.Points(math.NaN()))
			}
		})
		if want() != before {
			resetFrom, resetPanels = from, heard
		}
	}
	// laidOut reports a reset once the panels it moved are laid out.
	laidOut := func() {
		if resetFrom == nil || resetPosted {
			return
		}
		resetPosted = true
		cx.Post(func() {
			from := resetFrom
			resetFrom, resetPosted = nil, false
			if from == nil || drag != nil {
				return
			}
			if to := start(); len(to.sizes) == len(from.sizes) {
				report(from, to, resetPanels)
			}
		})
	}
	cx.Cleanup(func() {
		if drag != nil {
			orig, h := drag, dragHandle
			drag, moved, dragState = nil, nil, nil
			emitDrag(h, core.GestureCancelled, orig.sizes)
		}
	})

	// On Windows, Linux and desktop web, enabled automatic dividers are Tab
	// stops moved by axis arrow keys; native macOS keeps AppKit's Tab order.
	desktopKeys := core.Untracked(cx, cx.Env().Desktop) && core.Untracked(cx, cx.Env().OS) != core.OSMacOS

	// handle is the handle before panel i.
	handle := func(cx *core.Scope, i int) core.Node {
		state := core.NewSignal(cx, HandleIdle)
		at := func() int { return shownPos.GetUntracked()[i] - 1 }
		pan := func(e core.PanEvent) {
			if disabled() {
				if drag != nil {
					cancel()
				}
				return
			}
			switch e.Phase {
			case core.GestureBegan:
				h := at()
				if h < 0 {
					return
				}
				drag, moved, dragHandle, dragState = start(), nil, h, state
				resetFrom = nil
				dragging.Set(true)
			case core.GestureEnded:
				if drag == nil {
					return
				}
				orig, last, h := drag, moved, dragHandle
				drag, moved, dragState = nil, nil, nil
				dragging.Set(false)
				if last != nil {
					report(orig, last, nil)
					emitDrag(h, core.GestureEnded, last.sizes)
				} else {
					emitDrag(h, core.GestureEnded, orig.sizes)
				}
				return
			case core.GestureCancelled:
				cancel()
				return
			}
			if drag == nil {
				return
			}
			h := dragHandle
			if h < 0 || h >= len(drag.sizes)-1 {
				return
			}
			d := e.Translation.X
			if !horizontal {
				d = e.Translation.Y
			} else if cx.Env().RTL() {
				d = -d
			}
			prev := moved
			if prev == nil {
				prev = drag
			}
			to := resize(drag, prev, h, d)
			changed := moved == nil || !slices.Equal(moved.sizes, to.sizes)
			moved = to
			if e.Phase == core.GestureBegan {
				emitDrag(h, core.GestureBegan, to.sizes)
			} else if changed {
				emitDrag(h, core.GestureChanged, to.sizes)
			}
		}
		stepBy := func(d core.Points) {
			h := at()
			if disabled() || h < 0 {
				return
			}
			from := start()
			report(from, resize(from, from, h, d), nil)
		}
		step := func(name string) {
			switch name {
			case core.ActionIncrement:
				stepBy(handleStep)
			case core.ActionDecrement:
				stepBy(-handleStep)
			}
		}
		value := func() core.AccessibilityValue {
			vis := shown.Get()
			k := shownPos.Get()[i] - 1
			if k < 0 || k >= len(vis) {
				return core.AccessibilityValue{}
			}
			before := vis[k]
			lo, hi := ranged(before)
			size, ok := wanted(before)
			if !ok {
				size = measured[before]
			}
			return core.AccessibilityValue{Min: float32(lo), Max: float32(min(hi, length.Get())), Now: float32(min(max(size, lo), hi))}
		}
		testID := ""
		if g.TestID != "" {
			testID = g.TestID + "-handle-" + strconv.Itoa(i-1)
		}
		context := func() (ResizeHandleContext, bool) {
			idx := shownPos.Get()[i] - 1
			if idx < 0 {
				return ResizeHandleContext{}, false
			}
			return ResizeHandleContext{Index: idx, Axis: g.Axis, State: state.Get()}, true
		}
		if f := g.OnHandleStateChange; f != nil {
			reported := HandleIdle
			lastIdx := 0
			cx.Effect(func() {
				idx := shownPos.Get()[i] - 1
				now := state.Get()
				if idx < 0 {
					return
				}
				if now != reported || (now != HandleIdle && idx != lastIdx) {
					reported, lastIdx = now, idx
					cx.Untrack(func() { f(ResizeHandleContext{Index: idx, Axis: g.Axis, State: now}) })
				}
			})
			cx.Cleanup(func() {
				if reported != HandleIdle {
					idx := lastIdx
					reported = HandleIdle
					f(ResizeHandleContext{Index: idx, Axis: g.Axis, State: HandleIdle})
				}
			})
		}
		lineFn := g.HandleStyleFunc
		if f := g.HandleStyleOf; f != nil {
			lineFn = mergeStyleFuncs(lineFn, func() core.Style {
				if h, ok := context(); ok {
					return f(h)
				}
				return core.Style{}
			})
		}
		thumbFn := g.HandleThumbStyleFunc
		if f := g.HandleThumbStyleOf; f != nil {
			thumbFn = mergeStyleFuncs(thumbFn, func() core.Style {
				if h, ok := context(); ok {
					return f(h)
				}
				return core.Style{}
			})
		}
		var content core.Node
		if g.RenderHandle != nil {
			content = core.Dynamic(func(cx *core.Scope) core.Node {
				if h, ok := context(); ok {
					return g.RenderHandle(cx, h)
				}
				return nil
			})
		}
		spec := handleBandSpec{horizontal: horizontal, thickness: parts.HandleBand, line: parts.Of(g.HandleClass, g.HandleStyle, lineFn),
			thumb: parts.Of(g.HandleThumbClass, g.HandleThumbStyle, thumbFn), label: g.HandleLabel, labelFunc: g.HandleLabelFunc, testID: testID,
			disabled: g.Disabled, onPan: pan, onStep: step, onDisableDrag: cancel, value: value, touch: !core.Untracked(cx, cx.Env().Desktop),
			onDoublePress: func() { reset(at()) }, state: state, content: content}
		if !desktopKeys {
			return handleBandNode(cx, spec)
		}
		focused := core.NewSignal(cx, false)
		handleRef := new(core.Ref)
		cx.Effect(func() {
			if disabled() {
				cx.Untrack(func() {
					if focused.GetUntracked() {
						focused.Set(false)
						handleRef.Blur()
					}
				})
			}
		})
		spec.ref = handleRef
		spec.focusable = func() bool { return !disabled() }
		spec.onFocus = func() {
			if core.Untracked(cx, disabled) {
				handleRef.Blur()
				return
			}
			focused.Set(true)
		}
		spec.onBlur = func() { focused.Set(false) }
		active := func() bool { return focused.Get() && !disabled() && !state.Get().Active() }
		var keys core.Node
		if horizontal {
			keys = bindWhile(active, core.KeyNotEditing, true,
				controlKey{"left", true, func() { stepBy(-handleStep) }},
				controlKey{"right", true, func() { stepBy(handleStep) }})
		} else {
			keys = bindWhile(active, core.KeyNotEditing, false,
				controlKey{"up", true, func() { stepBy(-handleStep) }},
				controlKey{"down", true, func() { stepBy(handleStep) }})
		}
		return core.Group{handleBandNode(cx, spec), keys}
	}

	children := make([]core.Node, 0, 2*n+1)
	for i := range g.Panels {
		p := g.Panels[i]
		if i > 0 {
			// The handle before panel i, shown while a visible panel is on
			// either side of it.
			children = append(children, core.Show{When: func() bool { return shownPos.Get()[i] > 0 },
				Then: func(cx *core.Scope) core.Node { return handle(cx, i) }})
		}
		children = append(children, core.View{Class: p.Class, Style: p.Style, StyleFunc: panelStyle(i), TestID: p.TestID, Tooltip: p.Tooltip,
			OnFocusIn: p.OnFocusIn, OnFocusOut: p.OnFocusOut,
			OnLayout: func(b core.Bounds) {
				if horizontal {
					measured[i] = b.Size.Width
				} else {
					measured[i] = b.Size.Height
				}
				laidOut()
				if p.OnLayout != nil {
					p.OnLayout(b)
				}
			},
			Children: p.Children})
	}
	children = append(children, bindWhile(dragging.Get, core.KeyAlways, false, controlKey{"escape", false, cancel}))
	style := func() core.Style {
		out := core.Style{Direction: core.Row}
		if !horizontal {
			out.Direction = core.Column
		}
		if g.StyleFunc != nil {
			out = out.Merge(g.StyleFunc())
		}
		return out
	}
	// It fills its container, as NSH's does, unless the app sizes it.
	return core.View{Class: strings.TrimSpace("size-full " + g.Class), Style: g.Style, StyleFunc: style, TestID: g.TestID, Tooltip: g.Tooltip,
		OnFocusIn: g.OnFocusIn, OnFocusOut: g.OnFocusOut,
		OnLayout: func(b core.Bounds) {
			size := b.Size.Width
			if !horizontal {
				size = b.Size.Height
			}
			if size != length.GetUntracked() {
				length.Set(size)
			}
			if g.OnLayout != nil {
				g.OnLayout(b)
			}
		},
		Children: children}
}

// maxLength is a maximum size, none when unbounded.
func maxLength(hi core.Points) core.Length {
	if hi >= PanelMaxSize {
		return core.Length{}
	}
	return core.Pt(hi)
}

func isNaN(p core.Points) bool { return p != p }

// resizeState is gpui-base's sizing as data: the visible panels' sizes,
// ranges and fixed flags in a container, which a drag resizes.
type resizeState struct {
	sizes     []core.Points
	ranges    [][2]core.Points
	fixed     []bool
	container core.Points
}

func (s *resizeState) clone() *resizeState {
	return &resizeState{sizes: slices.Clone(s.sizes), ranges: s.ranges, fixed: s.fixed, container: s.container}
}

// resizeAtHandle gives the panel before handle ix size: growing takes
// from the panels after it, nearest first, as far as their minimums let
// it, passing over fixed ones but the next; shrinking below its minimum
// takes from the panels before it, and the panel after the handle gets
// what it gave. The total never exceeds the container.
func (s *resizeState) resizeAtHandle(ix int, size core.Points) {
	old := s.sizes
	if len(old) == 0 || ix >= len(old)-1 {
		return
	}
	oldMain := old[ix]
	moved := size - oldMain
	if moved == 0 {
		return
	}
	lo, hi := s.ranges[ix][0], s.ranges[ix][1]
	next := min(max(size, lo), hi)
	main := ix
	sizes := old
	if moved > 0 {
		changed := next - oldMain
		sizes[ix] = next
		for changed > 0 && ix < len(sizes)-1 {
			ix++
			if s.fixed[ix] && ix != main+1 {
				continue
			}
			take := min(changed, max(sizes[ix]-s.ranges[ix][0], 0))
			sizes[ix] -= take
			changed -= take
		}
	} else {
		changed := next - size
		sizes[ix] = next
		for changed > 0 && ix > 0 {
			ix--
			if s.fixed[ix] {
				continue
			}
			take := min(changed, max(sizes[ix]-s.ranges[ix][0], 0))
			changed -= take
			sizes[ix] -= take
		}
		sizes[main+1] += oldMain - size - changed
	}
	var total core.Points
	for _, x := range sizes {
		total += x
	}
	if total > s.container {
		sizes[main] = max(sizes[main]-(total-s.container), lo)
	}
	s.sizes = sizes
}
