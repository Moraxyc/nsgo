package core

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Pointer events: where a press, the mouse or a secondary click was and
// which modifier keys were held, as NSH's PressEvent, MouseEvent,
// MouseButtonEvent and ContextMenuEvent report them. Positions are in points.

// The mouse buttons of a MouseEvent or MouseButtonEvent; none is the zero value.
const (
	MouseButtonNone    = driver.MouseButtonNone
	MouseButtonLeft    = driver.MouseButtonLeft
	MouseButtonRight   = driver.MouseButtonRight
	MouseButtonMiddle  = driver.MouseButtonMiddle
	MouseButtonBack    = driver.MouseButtonBack
	MouseButtonForward = driver.MouseButtonForward
	// MouseButtonOther is a button beyond those, which only AuxClickEvent
	// reports.
	MouseButtonOther = driver.MouseButtonOther
)

// PressEvent is where the pointer was at a press. Backends that know them report the modifier keys held when the press began and the click count; a keyboard press keeps its modifiers where the platform reports them. Keyboard and assistive-technology presses are at the view's origin with one click.
type PressEvent struct {
	// Position is in the pressed view, its transforms undone; for a
	// pressed span, in its text's view.
	Position Point
	// PagePosition is in the root view the view is in: the surface, or
	// its modal.
	PagePosition Point
	Modifiers    Modifiers
	// Clicks counts consecutive clicks on the same view at the same place: 1 for a click,
	// 2 for a double click.
	Clicks int
	// Keyboard is set when the last input was a key, as Return or Space
	// pressing the focused view: a menu opened so focuses its first item.
	Keyboard bool
	// Carried is set when the press goes on a double click begun before the overlay or modal the view is in opened, as the second click of the double click that opened a dialog lands on the dialog's backdrop. What a press dismisses ignores such a one.
	Carried bool
	// Pointer is the kind of pointing device that caused the press (mouse,
	// touch, pen, or touchpad); zero when the platform did not report it.
	Pointer PointerKind
}

// MouseEvent is where the mouse is over a view, as GPUI's MouseMoveEvent
// says, or was last when it leaves.
type MouseEvent struct {
	Position     Point
	PagePosition Point
	Modifiers    Modifiers
	// PressedButton is the button held down, none as the mouse hovers.
	PressedButton MouseButton
	// PointerState is the device: the mouse, or a pen over a tablet,
	// with its pressure, tilt and buttons where the platform reports
	// them.
	PointerState
	coalesced *[]PointerSample
}

// Coalesced returns the samples merged into a move, oldest first, before
// Position.
func (e MouseEvent) Coalesced() []PointerSample { return driver.SamplesOf(e.coalesced) }

// MouseButtonEvent is a mouse button going down on a view (View.OnMouseDown)
// or coming up after going down there (View.OnMouseUp).
type MouseButtonEvent struct {
	// Position is in the view, its transforms undone.
	Position Point
	// PagePosition is in the root view the view is in: the surface, or
	// its modal.
	PagePosition Point
	// Modifiers are the modifier keys held.
	Modifiers Modifiers
	// Button is the mouse button that went down or came up.
	Button MouseButton
	// Clicks counts consecutive clicks of the button at the same place:
	// 1 for a click, 2 for a double click, and 0 when a held button is
	// released because the window lost focus.
	Clicks int
	// PointerState is the device: the mouse, or a pen, with its pressure, tilt and buttons where the platform reports them.
	PointerState
}

// AuxClickEvent is a click of a mouse button other than the primary one
// (View.OnAuxClick), as the DOM's auxclick: the button went down and came
// up within 10 points with no action of the platform's taking either.
type AuxClickEvent struct {
	// Position is where the button came up, in the view hearing it, its
	// transforms undone.
	Position Point
	// PagePosition is in the root view the view is in.
	PagePosition Point
	// Modifiers are the modifier keys held as it came up.
	Modifiers Modifiers
	// Button is the button clicked: MouseButtonRight, MouseButtonMiddle,
	// MouseButtonBack, MouseButtonForward, or MouseButtonOther for a button
	// beyond them, which NativeButton numbers.
	Button MouseButton
	// NativeButton is the platform's number for a MouseButtonOther, 0 for
	// the named buttons: the DOM's button, AppKit's buttonNumber or GDK's
	// button.
	NativeButton int
	stopped      *bool
}

// StopPropagation keeps enclosing views from hearing the click.
func (e AuxClickEvent) StopPropagation() {
	if e.stopped != nil {
		*e.stopped = true
	}
}

// MouseButtonsDown returns the mouse buttons currently held on cx's window, in
// button order (Left, Right, Middle, Back, Forward). It is a tracked read, so
// what reads it renders again as a button goes down or comes up, and a
// RequestAnimationFrame callback, which runs untracked, reads the same buttons,
// as a game's frame loop polls them. A button still held as the window loses
// focus comes up then.
//
// The first read on a window asks its platform for every mouse button press and
// release, not only those on a view with OnMouseDown or OnMouseUp, and that
// stays on for the life of the window; a button already held then is unknown
// until it is pressed again. macOS, Windows, Linux and the web report them;
// mobile targets do not, so none is ever held there.
func MouseButtonsDown(cx *Scope) []MouseButton {
	t := cx.tree()
	if t == nil {
		return nil
	}
	return slices.Clone(t.mouseButtonsHeld().Get())
}

// MouseButtonHeld reports whether button is held on cx's window, a tracked read
// of MouseButtonsDown's buttons. MouseButtonNone is never held.
func MouseButtonHeld(cx *Scope, button MouseButton) bool {
	if button < MouseButtonLeft || button > MouseButtonForward {
		return false
	}
	t := cx.tree()
	if t == nil {
		return false
	}
	return slices.Contains(t.mouseButtonsHeld().Get(), button)
}

// mouseButtonsHeld is the signal MouseButtonsDown reads, made by the first
// read, which asks the platform for every mouse button going down and up
// (driver.MountItem.HeldMouseButtons) with the next keymap.
func (t *Tree) mouseButtonsHeld() *Signal[[]MouseButton] {
	if t.heldMouseRead == nil {
		t.heldMouseRead = NewSignalFunc(t.root, t.heldButtonList(), slices.Equal[[]MouseButton])
		t.heldMouse = true
		t.keysChanged, t.changed = true, true
	}
	return t.heldMouseRead
}

// holdMouseButton records button b going down or coming up on the surface.
func (t *Tree) holdMouseButton(b driver.MouseButton, down bool) {
	if b < MouseButtonLeft || b > MouseButtonForward {
		return
	}
	bit := uint8(1 << b)
	next := t.heldButtons
	if down {
		next |= bit
	} else {
		next &^= bit
	}
	if next == t.heldButtons {
		return
	}
	t.heldButtons = next
	if t.heldMouseRead != nil {
		t.heldMouseRead.Set(t.heldButtonList())
	}
}

// heldButtonList returns the buttons currently held, in button order.
func (t *Tree) heldButtonList() []MouseButton {
	if t.heldButtons == 0 {
		return nil
	}
	out := make([]MouseButton, 0, 5)
	for b := MouseButtonLeft; b <= MouseButtonForward; b++ {
		if t.heldButtons&(1<<b) != 0 {
			out = append(out, b)
		}
	}
	return out
}

// ContextMenuEvent is where a context menu was asked for. PagePosition is
// where a menu for it opens: the pointer, or with Keyboard an input's caret
// or just inside the bottom leading corner of what shows of the focused view, of its
// ActiveDescendant or of its selected row.
type ContextMenuEvent struct {
	Position     Point
	PagePosition Point
	Modifiers    Modifiers
	// Anchor, when non-empty, is the surface-coordinate box (such as an input's
	// selected text or field vertical band, or the focused view's with Keyboard)
	// that a context menu should open beside rather than over.
	Anchor Bounds
	// Keyboard is set when a key asked for the menu, as the Menu key, Shift+F10
	// and macOS's Control+Return do, or a screen reader's menu action: a menu
	// opened so focuses its first item.
	Keyboard bool
	// Pointer is the kind of pointing device that asked for the menu (mouse,
	// touch, pen, or touchpad); zero with Keyboard, or when the platform did
	// not report it.
	Pointer  PointerKind
	declined *bool
}

// Decline leaves the context menu request unhandled so the next enclosing
// view with OnContextMenu receives it.
func (e ContextMenuEvent) Decline() {
	if e.declined != nil {
		*e.declined = true
	}
}

func pressOf(e driver.Event) PressEvent {
	return PressEvent{Position: e.Point, PagePosition: e.Page, Modifiers: e.Modifiers, Clicks: max(int(e.Count), 1), Pointer: e.Pointer}
}

// followPresses notes where a press begins in t.streak, and that it ends as its view hears of it, so one held long still goes on the streak it began on.
func (t *Tree) followPresses(ev driver.Event) {
	if t.modality == driver.ModalityKeyboard {
		t.pressing = 0
		return
	}
	at, pointer := ev.Page, ev.Pointer
	switch ev.Kind {
	case driver.EventPress, driver.EventPressUp:
		if ev.ID == t.pressing {
			if ev.Kind == driver.EventPress {
				t.pressing = 0
			}
			t.streak.Hold(t.rt.clock.Now())
			return
		}
		if ev.Kind == driver.EventPressUp {
			return
		}
	case driver.EventPressDown:
		t.pressing = ev.ID
	case driver.EventMouseDown:
		if ev.Button != driver.MouseButtonLeft {
			return
		}
	case driver.EventPressOutside:
		at = ev.Point
	case driver.EventTouch:
		if ev.Phase != driver.GestureBegan || len(ev.Touches) != 1 {
			return
		}
		at, pointer = ev.Touches[0].PagePosition, ev.Touches[0].Pointer
	default:
		return
	}
	if ev.Kind != driver.EventPressOutside {
		// A page position is in its modal, which a platform may show below its host's top.
		for n := t.node(ev.ID); n != nil; n = n.nativeParent() {
			if n.kind == driver.KindModal {
				o := t.surfaceBounds(n).Origin
				at.X, at.Y = at.X+o.X, at.Y+o.Y
				break
			}
		}
	}
	t.streak.Press(at, pointer, t.rt.clock.Now(), t.reported.DoubleClickInterval)
}

// pressCarried reports whether the last press goes on a double click begun before the overlay or modal n is in opened.
func (t *Tree) pressCarried(n *node) bool {
	for ; n != nil; n = n.parent {
		if n.hoist != nil {
			return t.streak.Carried(n.hoist.streak)
		}
	}
	return false
}

func mouseOf(e driver.Event) MouseEvent {
	samples := e.Coalesced
	if e.Pointer == PointerUnknown {
		samples = pressSamples(samples, driver.DefaultPressure(e.Button != MouseButtonNone))
	}
	return MouseEvent{Position: e.Point, PagePosition: e.Page, Modifiers: e.Modifiers, PressedButton: e.Button,
		PointerState: mouseDefaults(e.PointerState, e.Button != MouseButtonNone),
		coalesced:    driver.SamplesRef(placeSamples(samples, e.Point, e.Page))}
}

func mouseButtonOf(e driver.Event, down bool) MouseButtonEvent {
	clicks := int(e.Count)
	if down {
		clicks = max(clicks, 1)
	}
	return MouseButtonEvent{Position: e.Point, PagePosition: e.Page, Modifiers: e.Modifiers, Button: e.Button, Clicks: clicks,
		PointerState: mouseDefaults(e.PointerState, down)}
}

// mouseDefaults fills what a platform that did not name a mouse event's
// device leaves out: the mouse, at the DOM's default pressure with a
// button down or not.
func mouseDefaults(s PointerState, down bool) PointerState {
	if s.Pointer == PointerUnknown {
		s.Pointer = PointerMouse
		s.Pressure = driver.DefaultPressure(down)
	}
	return s
}

// clipsHits reports whether n clips pointer hit testing to its own bounds.
func (n *node) clipsHits() bool {
	x, y := n.style.overflow()
	return n.scroll != nil || n.confines || x == Hidden || y == Hidden || x == OverflowScroll || y == OverflowScroll
}

// overflowArea returns the area n's children cover outside its bounds, in its own coordinates and holding them, or zero Bounds when they stay inside or n clips them: UIKit, AppKit and Android look for a touch's target only inside a view's bounds, so platforms look in the children of a view with an area too. Their own areas count by layout frames; transformed reports a child, or one of theirs, drawn transformed, which may show anywhere.
func (n *node) overflowArea(kids []*node) (area Bounds, transformed bool) {
	if n.clipsHits() || len(kids) == 0 {
		return Bounds{}, false
	}
	w, h := n.frame.Size.Width, n.frame.Size.Height
	x0, y0, x1, y1 := Points(0), Points(0), w, h
	grow := func(b Bounds) {
		x0, y0 = min(x0, b.Origin.X), min(y0, b.Origin.Y)
		x1, y1 = max(x1, b.Origin.X+b.Size.Width), max(y1, b.Origin.Y+b.Size.Height)
	}
	for _, c := range kids {
		if c.style.Display == DisplayNone || c.hidden || c.attach != nil && c.attach.cut {
			continue
		}
		transformed = transformed || c.transformed || c.sent.transformed
		if c.frame.Size.Width > 0 && c.frame.Size.Height > 0 {
			grow(c.frame)
			// A child takes touches in its hit slop too, which platforms
			// that hit-test their own views reach only through the area.
			if s := c.props.HitSlop; s != (driver.Edges{}) {
				grow(Bounds{Origin: Point{X: c.frame.Origin.X - s.Left, Y: c.frame.Origin.Y - s.Top},
					Size: Size{Width: c.frame.Size.Width + s.Left + s.Right, Height: c.frame.Size.Height + s.Top + s.Bottom}})
			}
		}
		if a := c.sent.overflow; a.Size.Width > 0 {
			grow(Bounds{Origin: Point{X: c.frame.Origin.X + a.Origin.X, Y: c.frame.Origin.Y + a.Origin.Y}, Size: a.Size})
		}
	}
	const epsilon = 0.5
	if x0 >= -epsilon && y0 >= -epsilon && x1 <= w+epsilon && y1 <= h+epsilon {
		return Bounds{}, transformed
	}
	return Bounds{Origin: Point{X: x0, Y: y0}, Size: Size{Width: x1 - x0, Height: y1 - y0}}, transformed
}

// queueParentOverflow schedules child's native parent for an ItemOverflow
// refresh when child was created outside a relayout walk (pacing/culling),
// reclaimed, or changed its HitSlop. Common children that fit inside a parent
// with no existing overflow area are skipped without extra work.
func (t *Tree) queueParentOverflow(child *node) {
	if child == nil || child.deleted || child.hoist != nil || child.isRoot {
		return
	}
	p := child.nativeParent()
	if p == nil || !p.created || p.deleted || p.clipsHits() {
		return
	}
	if p == t.view && t.overlayRoom == nil && p.sent.overflow == (Bounds{}) {
		return
	}
	if p.sent.overflow == (Bounds{}) && !p.sent.transformed && !child.transformed && !child.sent.transformed {
		w, h := p.frame.Size.Width, p.frame.Size.Height
		f := child.frame
		s := child.props.HitSlop
		fits := func(b Bounds) bool {
			const epsilon = 0.5
			return b.Origin.X >= -epsilon && b.Origin.Y >= -epsilon &&
				b.Origin.X+b.Size.Width <= w+epsilon && b.Origin.Y+b.Size.Height <= h+epsilon
		}
		slopped := Bounds{
			Origin: Point{X: f.Origin.X - s.Left, Y: f.Origin.Y - s.Top},
			Size:   Size{Width: f.Size.Width + s.Left + s.Right, Height: f.Size.Height + s.Top + s.Bottom},
		}
		if fits(slopped) {
			a := child.sent.overflow
			if a.Size.Width <= 0 || fits(Bounds{Origin: Point{X: f.Origin.X + a.Origin.X, Y: f.Origin.Y + a.Origin.Y}, Size: a.Size}) {
				return
			}
		}
	}
	t.pendingOverflow = append(t.pendingOverflow, p)
}

func nodeDepth(n *node) int {
	d := 0
	for p := n.nativeParent(); p != nil; p = p.nativeParent() {
		d++
	}
	return d
}

// flushOverflow recomputes ItemOverflow bottom-up (deepest parents first) for
// parents queued outside a relayout walk, propagating upward only while a
// parent's overflow area or transformed flag actually changes.
func (t *Tree) flushOverflow() {
	for len(t.pendingOverflow) > 0 {
		batch := t.pendingOverflow
		t.pendingOverflow = nil
		slices.SortFunc(batch, func(a, b *node) int {
			da, db := nodeDepth(a), nodeDepth(b)
			if da != db {
				return db - da
			}
			return int(a.id) - int(b.id)
		})
		var prev *node
		for _, n := range batch {
			if n == prev || n == nil || n.deleted || !n.created {
				continue
			}
			prev = n
			if n == t.view && t.overlayRoom == nil && n.sent.overflow == (Bounds{}) {
				continue
			}
			kids := n.nativeChildrenWith(t.hasStacked)
			if area, transformed := n.overflowArea(kids); area != n.sent.overflow || transformed != n.sent.transformed {
				n.sent.overflow, n.sent.transformed = area, transformed
				t.items = append(t.items, driver.MountItem{Kind: driver.ItemOverflow, ID: n.id, Frame: area, Transformed: transformed})
				t.queueParentOverflow(n)
			}
		}
	}
}

// mayTransform reports whether what n was last sent can draw it away from its frame: a transform, keyframes or a bound transform.
func (n *node) mayTransform() bool {
	vs := n.sent.viewStyle
	if vs.Transform != (driver.Transform{}) || vs.Animation.Active() {
		return true
	}
	if a := n.anim; a != nil {
		for _, p := range [...]driver.AnimatedProp{driver.PropTranslateX, driver.PropTranslateY, driver.PropScale, driver.PropScaleX,
			driver.PropScaleY, driver.PropRotate, driver.PropRotateX, driver.PropRotateY} {
			if a.sent[p] != 0 {
				return true
			}
		}
	}
	return false
}

// pointerMatrix is the transform sent to the platform, with a parent's perspective about the same viewport center the backend uses.
func (n *node) pointerMatrix() driver.Matrix3D {
	return n.pointerMatrixAt(n.frame)
}

// pointerMatrixAt also serves DevTools' committed geometry, whose frame includes the sticky shift applied by the native scroll view.
func (n *node) pointerMatrixAt(frame Bounds) driver.Matrix3D {
	m := n.sent.viewStyle.Matrix(frame.Size)
	if parent := n.nativeParent(); parent != nil {
		at := frame.Origin
		if parent.scroll != nil {
			at.X -= parent.scroll.Offset.X
			at.Y -= parent.scroll.Offset.Y
		}
		m = driver.ChildPerspective(parent.sent.viewStyle.ChildPerspective, parent.frame.Size, at).Mul(m)
	}
	return m
}

func (n *node) surfacePoint(p Point) Point {
	if parent := n.nativeParent(); parent != nil {
		p = parent.surfacePoint(p)
		if parent.scroll != nil {
			p.X += parent.scroll.Offset.X
			p.Y += parent.scroll.Offset.Y
		}
	}
	local, _ := driver.IntoView(n.frame, n.pointerMatrix(), p)
	return local
}

// auxClick is an EventAuxClick waiting for the commit: the views under the
// press and the release as it came.
type auxClick struct {
	ev             driver.Event
	press, release *node
}

// queueAuxClick keeps EventAuxClick ev for the commit, which delivers it
// once OnMouseUp's changes have been made (deliverAuxClicks).
func (t *Tree) queueAuxClick(ev driver.Event) {
	press, release := t.node(driver.NodeID(ev.Index)), t.node(ev.ID)
	if press == nil || release == nil || t.inInactiveScreen(press) || t.inInactiveScreen(release) {
		return
	}
	t.auxClicks = append(t.auxClicks, auxClick{ev: ev, press: press, release: release})
	t.changed = true
}

// deliverAuxClicks runs the OnAuxClick of every enabled view hearing each
// queued click, from the innermost view the press and the release share
// out, unless the view under the press has gone.
func (t *Tree) deliverAuxClicks() {
	clicks := t.auxClicks
	t.auxClicks = nil
	for _, c := range clicks {
		if !c.press.alive() || !c.release.alive() || t.inInactiveScreen(c.press) || t.inInactiveScreen(c.release) {
			continue
		}
		shared := c.release
		for shared != nil && !holds(shared, c.press) {
			shared = shared.nativeParent()
		}
		var hearing []*node
		for n := shared; n != nil; n = n.nativeParent() {
			if n.h.auxClick != nil {
				hearing = append(hearing, n)
			}
		}
		stopped := false
		for _, n := range hearing {
			if stopped {
				break
			}
			fn := n.h.auxClick
			if fn == nil || !n.alive() || n.disabledInTree() {
				continue
			}
			e := AuxClickEvent{Position: n.surfacePoint(c.ev.Page), PagePosition: c.ev.Page, Modifiers: c.ev.Modifiers,
				Button: c.ev.Button, NativeButton: int(c.ev.Count), stopped: &stopped}
			t.within(n.owner, func() { fn(e) })
		}
	}
}

// holds reports whether n is v or a view around it.
func holds(n, v *node) bool {
	for ; v != nil; v = v.nativeParent() {
		if v == n {
			return true
		}
	}
	return false
}
