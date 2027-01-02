//go:build linux && !android

package linux

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/caption"
	"github.com/nsgo-dev/nsgo/internal/platform/menutext"
)

// Keyvals GTK uses for named keys.
const (
	gdkEscape     = 0xff1b
	gdkReturn     = 0xff0d
	gdkKPEnter    = 0xff8d
	gdkKPAdd      = 0xffab
	gdkBackspace  = 0xff08
	gdkTab        = 0xff09
	gdkISOLeftTab = 0xfe20 // Shift+Tab
	gdkDelete     = 0xffff
	gdkPrint      = 0xff61
	gdkInsert     = 0xff63
	gdkHome       = 0xff50
	gdkEnd        = 0xff57
	gdkPageUp     = 0xff55
	gdkPageDown   = 0xff56
	gdkLeft       = 0xff51
	gdkUp         = 0xff52
	gdkRight      = 0xff53
	gdkDown       = 0xff54
	gdkSpace      = 0x020
	gdkF1         = 0xffbe
	gdkF11        = 0xffc8
	gdkF35        = 0xffe0
	// gdkShiftL to gdkHyperR are the modifier keys, Caps Lock among them.
	gdkShiftL = 0xffe1
	gdkHyperR = 0xffee
	gdkKP0    = 0xffb0
	gdkKP9    = 0xffb9
	// gdkUnicode marks a keyval that is a Unicode code point.
	gdkUnicode = 0x01000000
)

// GDK modifier bits.
const (
	gdkShift   = 1 << 0
	gdkControl = 1 << 2
	gdkAlt     = 1 << 3
	gdkSuper   = 1 << 26
	gdkMeta    = 1 << 28
)

// modifiers returns the modifier keys among GDK's state bits.
func modifiers(state uint32) driver.Modifiers {
	return driver.Modifiers{Control: state&gdkControl != 0, Alt: state&gdkAlt != 0, Shift: state&gdkShift != 0,
		Platform: state&(gdkSuper|gdkMeta) != 0}
}

const (
	propagationPhaseCapture = 1
	propagationPhaseBubble  = 2
)

// pan is a drag in progress on a view that follows pans.
type pan struct {
	v          *view
	start      driver.Point
	active     bool
	failed     bool
	pointer    driver.PointerKind
	last       driver.Point
	lastPage   driver.Point
	lastScreen driver.Point
	lastTime   time.Time
	velocity   driver.Point
	activation driver.PanActivation
}

// panScreenPoint resolves a pan's desktop screen position in the same logical
// screen points as framePosition and moveFrame. Under a live X11 gesture it
// queries the X server's root pointer directly so moving the window during the
// drag does not feed window motion back into the sample; for scripted test
// callbacks (gesture == 0) it offsets page by framePosition when available,
// falling back to page on Wayland.
func (w *window) panScreenPoint(page driver.Point, gesture uintptr) driver.Point {
	if gesture != 0 {
		if p, ok := cursorPoint(); ok {
			return p
		}
	}
	if pos, ok := w.framePosition(); ok {
		return driver.Point{X: pos.X + page.X, Y: pos.Y + page.Y}
	}
	return page
}

// twoFinger is a pinch or a rotation in progress.
type twoFinger struct {
	v        *view
	kind     driver.EventKind
	value    float32
	velocity float32
	lastTime time.Time
	// at is where a pinch is about, in surface points.
	at driver.Point
}

// Callbacks handed to GTK. Each finds its window or view through the
// pointer GTK was connected with.

func clickPressedCallback(gesture uintptr, n int32, x, y float64, data uintptr) {
	p := overlayPopups[data]
	w, x, y := popupInput(data, x, y)
	if w == nil || w.closing.Load() || w.ignoreTestInput() {
		return
	}
	w.chrome.altAlone = false
	w.hideMenuBar()
	w.currentEvent = gtkEventControllerGetCurrentEvent(gesture)
	defer func() { w.currentEvent = 0 }()
	w.noteInputController(gesture)
	at := driver.Point{X: driver.Points(x), Y: driver.Points(y)}
	w.noteDevice(w.currentEvent, at)
	button := gtkGestureSingleGetCurrentButton(gesture)
	device := gtkGestureGetDevice(gesture)
	if device != 0 && !isTouch(device) {
		w.lastPointerDevice = device
	}
	if p == nil && w.beginWindowResize(button, device, at) {
		w.lastPointer, w.pressConsumed, w.pressedDown, w.pressFrom, w.panning, w.windowMove = at, true, false, nil, nil, nil
		return
	}
	if p != nil {
		// Claim the click on the popover so GTK4 does not bubble it up the
		// widget hierarchy to w.surface after the menu handles (and closes) it.
		if gesture != 0 && gtkGestureSetState != nil {
			gtkGestureSetState(gesture, gestureClaimed)
		}
		// Presses on a popup painter never reach native widgets in w.surface:
		// focus an enabled KindInput inside the popup itself on primary click,
		// and never let a native widget behind the popup in w.surface swallow
		// the popup's press.
		if target := popupInputTarget(p.v, at); target != nil && button == 1 && !target.inputConfig().Disabled {
			w.lastPointer = at
			w.engine.InputModality(driver.ModalityPointer)
			w.pressOutside(at)
			w.focusEntry(target)
			w.pressConsumed, w.pressedDown, w.pressFrom, w.panning = true, false, nil, nil
			return
		}
	} else {
		touch := button == 1 && (isTouch(device) || w.currentEvent != 0 && gdkEventGetEventType(w.currentEvent) == gdkTouchBegin)
		_, _, onTouchHandle := w.hitTouchSelectionHandle(at)
		if !(touch && onTouchHandle) && w.nativeAt(gtkWidgetPick(w.surface, x, y, gtkPickDefault)) {
			// Presses on a field, a page or a video's controls in w.surface are
			// theirs, even where they bubble up here; still notify open popups
			// listening for presses outside them.
			w.pressOutside(at)
			w.pressConsumed, w.pressedDown, w.pressFrom, w.panning = true, false, nil, nil
			return
		}
	}
	if w.embedded && w.focusedView() == nil {
		// A host's widget takes the keys once pressed. A focused control in it already has them, and grabbing the surface would blur it.
		gtkWidgetGrabFocus(w.surface)
	}
	w.pointerDownAt(at, button, device, gtkEventControllerGetCurrentEventState(gesture), int(n), p != nil)
}

// popupInputTarget returns the KindInput inside popup overlay v when a press
// at root-view coordinates at hits that field rather than a pressable control
// above it (such as a clear button).
func popupInputTarget(popup *view, at driver.Point) *view {
	if popup == nil {
		return nil
	}
	target := viewAt(popup, at, func(v *view) bool {
		return v.kind == driver.KindInput || v.pressesAt(at)
	})
	if target != nil && target.kind == driver.KindInput {
		return target
	}
	return nil
}

// onEntry reports whether surface point at is on the field v, the topmost field there.
func (w *window) onEntry(v *view, at driver.Point) bool {
	root := w.view(w.root)
	return root != nil && viewAt(root, at, func(v *view) bool { return v.kind == driver.KindInput }) == v
}

// pointerDown follows a press of button at surface point at, the clicks'
// press in a row, with modifiers state.
func (w *window) pointerDown(at driver.Point, button uint32, device uintptr, state uint32, clicks int) {
	w.pointerDownAt(at, button, device, state, clicks, false)
}

func (w *window) pointerDownAt(at driver.Point, button uint32, device uintptr, state uint32, clicks int, fromPopup bool) {
	w.endFloatingDrag()
	w.shieldScroll.reset()
	w.lastPointer, w.pressConsumed, w.pressedDown, w.pressDownView, w.windowMove = at, false, false, nil, nil
	w.pressFrom = nil
	if button == 1 {
		w.pressFrom = w.pressTarget(at) // the other buttons press nothing
	}
	// Only this press may pan or drag files out: panDown notes its view, and a press that returns before it (a braked touch, a scroll bar, a text selection) leaves none.
	w.panning = nil
	// On X11 the released GTK 4 gives a touch's events the core pointer as their device, whose source is the mouse, so a touch is also known by its event's type.
	touch := button == 1 && (isTouch(device) || w.currentEvent != 0 && gdkEventGetEventType(w.currentEvent) == gdkTouchBegin)
	// The mouse's primary button as a touch goes where a touchscreen's press goes, as a finger of its own (mouseastouch.go).
	mouseTouch := !touch && mouseTouches(button, device)
	touch = touch || mouseTouch
	if !fromPopup && !touch && w.beginWindowResize(button, device, at) {
		w.touching = nil
		w.pressConsumed = true
		w.panning = nil
		return
	}
	// The test host's presses come here without the shield, which takes the caption buttons' first.
	if !fromPopup && w.captionPress(at, button) {
		w.touching = nil
		w.pressConsumed = true
		w.panning = nil
		return
	}
	// Test input enters here without GTK's legacy controller. A press after a key must still report pointer input and hide focus rings.
	w.engine.InputModality(driver.ModalityPointer)
	if button == 1 && !isTouch(device) {
		root := w.view(w.root)
		var target *view
		if root != nil {
			target = viewAt(root, at, func(v *view) bool {
				return v.kind == driver.KindInput || v.events.Has(driver.EventPress) || v.events.Has(driver.EventLongPress) || v.events.Has(driver.EventPressDown) || v.events.Has(driver.EventPressUp)
			})
		}
		// GTK counts presses on the surface, which stays when the views drawn in it are replaced, so a press of another view than the last starts a new count there and that view's following presses count from it, as on macOS (#1034).
		switch {
		case clicks < 2:
			w.clickSkip = 0
		case target != w.lastClick:
			w.clickSkip = clicks - 1
		}
		w.lastClick = target
		clicks -= w.clickSkip
	}
	w.down = driver.Event{Modifiers: modifiers(state), Count: uint32(max(clicks, 1)), Page: at, Pointer: panPointerKind(touch, device)}
	braked := false
	if touch {
		braked = w.touchDown(at)
	} else {
		w.touching = nil
	}
	switch {
	case mouseTouch:
		w.mouseTouchDown(at)
	case button == 1 && !touch:
		// A touchscreen's fingers are reported by their sequences (touch.go).
		w.touch(w.fingers.Down(w.listensTouches(), at))
	}
	// A press on the surface leaves the focused field or page, unless it hits
	// the focused field itself or a NoFocus control (such as a suggestion row
	// or toolbar button) that intentionally keeps keyboard focus in the field.
	if f := w.focusedEntry(); (f != nil && !w.onEntry(f, at) || w.focusedWeb() != nil) && !w.keepsFocusOnPress(at) {
		w.focusEntry(nil)
	}
	w.pressOutside(at)
	if braked {
		w.cancelTouches()
		w.pressConsumed = true
		w.panning = nil
		return
	}
	// A primary press in an Input's padding or border misses its hosted GTK
	// editor (`nativeAt` was false); focus the editor so clicking anywhere
	// inside the field's box edits it, as on the other desktops.
	if button == 1 && !fromPopup {
		if target := inputFocusTarget(w.view(w.root), at); target != nil && w.canFocusInputOnPress(target) {
			w.focusEntry(target)
		}
	}
	// A finger scrolls the content instead: no bar shows for it to take.
	if button == 1 && !touch && w.pressBar(at) {
		w.cancelTouches()
		w.pressConsumed = true
		w.pressFrom = nil
		w.panning = nil
		return
	}
	if button == 3 {
		w.contextMenu(at)
		w.pressConsumed = true
		return
	}
	if button == 1 && touch {
		if w.touchSelectDown(at) {
			w.cancelTouches()
			w.pressConsumed = true
			w.touching = nil
			w.panning = nil
			return
		}
	}
	if button == 1 && !touch {
		if took, onPress := w.selectPress(at, w.down.Modifiers, clicks); took || onPress {
			w.pressConsumed = took
			w.panning = nil
			if onPress {
				w.pressedDown = true
				w.pressEdge(driver.EventPressDown, at)
				w.startLongPress(at)
			}
			return
		}
	}
	if button == 1 {
		w.pressedDown = true
		w.pressEdge(driver.EventPressDown, at)
	}
	if w.beginWindowDrag(button, device, at) {
		w.pressConsumed = true
	}
	w.panDown(at, panPointerKind(touch, device))
	if button == 1 && !w.pressConsumed {
		w.startLongPress(at)
	}
}

// inputFocusTarget returns the KindInput under at when a press hits its
// padding or border (missing its hosted GTK editor) without hitting a
// pressable control above it (such as a clear button).
func inputFocusTarget(root *view, at driver.Point) *view {
	if root == nil {
		return nil
	}
	v := viewAt(root, at, func(v *view) bool {
		return v.kind == driver.KindInput || v.events.Has(driver.EventPress) ||
			v.events.Has(driver.EventLongPress) || v.events.Has(driver.EventPressDown) ||
			v.events.Has(driver.EventPressUp)
	})
	if v != nil && v.kind == driver.KindInput {
		return v
	}
	return nil
}

// canFocusInputOnPress reports whether a press in v's padding or border should
// focus v's hosted GTK editor.
func (w *window) canFocusInputOnPress(v *view) bool {
	if v == nil || v.deleted || v.entry == 0 || v.viewProps().NoFocus {
		return false
	}
	return w.focusableView(v)
}

// keepsFocusOnPress reports whether a press at at hits a NoFocus interactive
// view (such as a suggestion row or toolbar button) or a menu item that should
// leave a focused text field undisturbed.
func (w *window) keepsFocusOnPress(at driver.Point) bool {
	root := w.view(w.root)
	if root == nil {
		return false
	}
	v := viewAt(root, at, func(v *view) bool {
		return v.kind == driver.KindInput || v.kind == driver.KindWeb || v.pressesAt(at)
	})
	if v == nil {
		return false
	}
	p := v.viewProps()
	return p.NoFocus ||
		p.Role == driver.RoleMenuItem ||
		p.Role == driver.RoleMenuItemCheckbox ||
		p.Role == driver.RoleMenuItemRadio
}

// pressEdge reports kind, a press going down or up at at, to the innermost
// view there that takes presses, if it hears kind. EventPressUp pairs with the
// view that received EventPressDown even if it became disabled, hidden or
// non-interactive before release.
func (w *window) pressEdge(kind driver.EventKind, at driver.Point) {
	var v *view
	if kind == driver.EventPressUp && w.pressDownView != nil {
		v = w.pressDownView
		w.pressDownView = nil
		if v.deleted {
			return
		}
	} else {
		root := w.view(w.root)
		if root == nil {
			return
		}
		v = viewAt(root, at, func(v *view) bool {
			return v.pressesAt(at)
		})
		if kind == driver.EventPressDown {
			w.pressDownView = v
		}
	}
	if v == nil || !v.events.Has(kind) {
		return
	}
	ev := w.down
	ev.Kind, ev.ID, ev.Page = kind, v.id, at
	if _, ok := w.surfaceBounds(v); ok {
		ev.Point = v.surfacePoint(at)
	}
	w.engine.Dispatch(ev)
}

// canReleasePress reports whether v may still complete a press on pointer
// release: it must remain attached to the active root (and topmost modal when
// open), enabled, visible, and reachable through its ancestors' pointerEvents
// (PointerEventsBoxNone on v itself stays eligible for bubbled presses).
func (w *window) canReleasePress(v *view) bool {
	if v == nil || v.deleted {
		return false
	}
	root := w.view(w.root)
	if root == nil {
		return false
	}
	scope := w.focusScope()
	inScope := scope == nil || scope == root
	reachedRoot := false
	for cur := v; cur != nil; cur = cur.parent {
		if hidden, transparent := cur.PointerVisibility(); cur.deleted || cur.viewProps().Disabled || hidden || transparent {
			return false
		}
		pe := cur.viewProps().PointerEvents
		if pe == driver.PointerEventsNone || (cur != v && pe == driver.PointerEventsBoxOnly) {
			return false
		}
		if cur == scope || cur.viewProps().Topmost {
			inScope = true
		}
		if cur == root {
			reachedRoot = true
			break
		}
	}
	return reachedRoot && (inScope || above(v, scope))
}

func clickReleasedCallback(gesture uintptr, n int32, x, y float64, data uintptr) {
	p := overlayPopups[data]
	w, x, y := popupInput(data, x, y)
	if w == nil || w.closing.Load() || w.ignoreTestInput() {
		return
	}
	if p != nil && gesture != 0 && gtkGestureSetState != nil {
		gtkGestureSetState(gesture, gestureClaimed)
	}
	w.noteInputController(gesture)
	at := driver.Point{X: driver.Points(x), Y: driver.Points(y)}
	w.noteDevice(gtkEventControllerGetCurrentEvent(gesture), at)
	w.pointerUp(at)
}

// pointerUp follows the release of a press at surface point at.
func (w *window) pointerUp(at driver.Point) {
	w.endFloatingDrag()
	if w.captionRelease(at, 1) {
		w.windowMove = nil
		return
	}
	w.windowMove = nil
	w.selectUp()
	w.touchSelectUp()
	w.touch(w.fingers.Up(at))
	w.mouseTouchUp(at)
	w.cancelLongPress()
	if w.pressedDown {
		w.pressedDown = false
		w.pressEdge(driver.EventPressUp, at)
	}
	from := w.pressFrom
	w.pressFrom = nil
	if w.pressConsumed || w.panning != nil && w.panning.active {
		return
	}
	// A release over another view than the press's, such as after dragging a scroll bar's thumb, clicks neither, as on the other desktops.
	if v := w.pressTarget(at); v != nil && v == from && w.canReleasePress(v) {
		w.pressOn(v, at)
	}
}

// endPress ends the press in progress as something else takes it at at, such as a pan: the view it went down on hears it go up, and no long press, touch selection or press on its release follows.
func (w *window) endPress(at driver.Point) {
	w.cancelLongPress()
	w.cancelTouchSelect()
	if w.pressedDown {
		w.pressedDown = false
		w.pressEdge(driver.EventPressUp, at)
	}
	w.pressConsumed = true
}

func motionCallback(controller uintptr, x, y float64, data uintptr) {
	w, x, y := popupInput(data, x, y)
	if w == nil || w.ignoreTestInput() || lockedPointer.owner == w {
		return
	}
	w.noteInputController(controller)
	var state uint32
	at := driver.Point{X: driver.Points(x), Y: driver.Points(y)}
	if controller != 0 { // tests move the pointer without one
		state = gtkEventControllerGetCurrentEventState(controller)
		w.noteDevice(gtkEventControllerGetCurrentEvent(controller), at)
	}
	w.motionAt(at, state)
}

func (w *window) motionAt(at driver.Point, state uint32) {
	if w.ignoreTestInput() || lockedPointer.owner == w {
		return
	}
	w.aux.Move(at)
	w.movePointer(at, state)
	if w.barDrag == nil {
		w.hoverBars(w.lastPointer)
	}
}

func leaveCallback(controller uintptr, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() {
		return
	}
	w.endFloatingDrag()
	w.pointerIn = false
	w.leaveCustomCursor()
	w.letWheelGo()
	w.wheelLast = time.Time{}
	if w.wheelMotion == nil {
		w.wheeled = nil
	}
	if w.caption.pressed == caption.None {
		w.setCaptionHover(caption.None)
	}
	w.cursorText = nil
	w.clearGrabCursorWidget()
	w.hoverViews()
	if w.barDrag == nil {
		w.hoverBars(driver.Point{X: -1, Y: -1})
	}
}

func dragBeginCallback(gesture uintptr, offsetX, offsetY float64, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() || w.panning == nil || w.panning.failed {
		return
	}
	w.panning.lastTime = time.Now()
}

func dragUpdateCallback(gesture uintptr, offsetX, offsetY float64, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() {
		return
	}
	if w.windowMove != nil {
		if w.windowMove.dragging || math.Hypot(offsetX, offsetY) > windowMoveSlop {
			if w.floatingLayer || w.floating && w.unmanaged {
				w.dragFloating(offsetX, offsetY)
			} else {
				w.moveWindow()
			}
		}
		return
	}
	if w != nil && math.Hypot(offsetX, offsetY) > longPressSlop {
		w.cancelLongPress()
		w.cancelTouchSelect()
	}
	if w != nil && w.touchSelectDrag(driver.Point{X: w.down.Page.X + driver.Points(offsetX), Y: w.down.Page.Y + driver.Points(offsetY)}) {
		return
	}
	if w != nil && w.selectDrag(driver.Point{X: w.down.Page.X + driver.Points(offsetX), Y: w.down.Page.Y + driver.Points(offsetY)}) {
		return
	}
	if w != nil && w.touchMove(driver.Point{X: w.down.Page.X + driver.Points(offsetX), Y: w.down.Page.Y + driver.Points(offsetY)}) {
		return
	}
	if w != nil && w.barDrag != nil {
		d := w.barDrag
		w.dragBar(driver.Point{X: d.from.X + driver.Points(offsetX), Y: d.from.Y + driver.Points(offsetY)})
		return
	}
	if w == nil || w.panning == nil || w.panning.failed {
		return
	}
	g := w.panning
	if g.v.deleted {
		w.panning = nil
		return
	}
	if w.blockNative != 0 && g.v.id != w.blockNative {
		w.cancelPan()
		return
	}
	from := g.start
	now := driver.Point{X: from.X + driver.Points(offsetX), Y: from.Y + driver.Points(offsetY)}
	d := driver.Point{X: now.X - from.X, Y: now.Y - from.Y}
	var screen driver.Point
	if !g.active {
		if fails(g.activation, d) {
			g.failed = true
			w.panning = nil
			return
		}
		if !activates(g.activation, d) {
			return
		}
		if g.v.dragsFiles() {
			w.panning = nil
			if gesture != 0 { // a scripted press holds no pointer GDK could drag with
				w.dragFilesOut(g.v, gesture, from, now)
			}
			return
		}
		screen = w.panScreenPoint(now, gesture)
		g.active = true
		w.endPress(now)
		g.lastPage = now
		g.lastScreen = screen
		w.reportGesture(driver.Event{Kind: driver.EventPan, ID: g.v.id, Phase: driver.GestureBegan, Point: d, Position: g.v.surfacePoint(now), PagePosition: now, ScreenPosition: screen, Pointer: g.pointer})
	} else {
		screen = w.panScreenPoint(now, gesture)
	}
	dt := time.Since(g.lastTime).Seconds()
	var velocity driver.Point
	if dt > 0 {
		velocity = driver.Point{X: driver.Points(float64(now.X-g.last.X) / dt), Y: driver.Points(float64(now.Y-g.last.Y) / dt)}
	}
	g.last, g.lastTime, g.velocity = now, time.Now(), velocity
	g.lastPage = now
	g.lastScreen = screen
	w.reportGesture(driver.Event{Kind: driver.EventPan, ID: g.v.id, Phase: driver.GestureChanged, Point: d, Position: g.v.surfacePoint(now), PagePosition: now, ScreenPosition: screen, Velocity: velocity, Pointer: g.pointer})
}

func dragEndCallback(gesture uintptr, offsetX, offsetY float64, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() {
		return
	}
	// GTK's click gesture may not report a release that moved, which ends a press that never moved the window too.
	w.endFloatingDrag()
	w.windowMove = nil
	w.selectUp()
	w.touchSelectUp()
	if w != nil && w.touchUp() {
		return
	}
	if w != nil && w.barDrag != nil {
		w.releaseBar()
		w.pointerState &^= gdkButton1
		w.hoverViews()
		w.updatePointerCursor()
		w.hoverBars(w.lastPointer)
		gtkWidgetQueueDraw(w.surface)
		return
	}
	if w == nil || w.panning == nil {
		return
	}
	g := w.panning
	if w.blockNative != 0 && g.v.id != w.blockNative {
		w.cancelPan()
		return
	}
	w.panning = nil
	if g.failed || g.v.deleted || !g.active && g.v.dragsFiles() {
		return
	}
	d := driver.Point{X: driver.Points(offsetX), Y: driver.Points(offsetY)}
	if !g.active && !activates(g.activation, d) {
		return
	}
	now := driver.Point{X: g.start.X + d.X, Y: g.start.Y + d.Y}
	screen := w.panScreenPoint(now, gesture)
	if !g.active {
		g.active = true
		w.endPress(now)
		w.reportGesture(driver.Event{Kind: driver.EventPan, ID: g.v.id, Phase: driver.GestureBegan, Point: d, Position: g.v.surfacePoint(now), PagePosition: now, ScreenPosition: screen, Pointer: g.pointer})
	}
	w.reportGesture(driver.Event{Kind: driver.EventPan, ID: g.v.id, Phase: driver.GestureEnded, Point: d, Position: g.v.surfacePoint(now), PagePosition: now, ScreenPosition: screen, Velocity: g.velocity, Pointer: g.pointer})
}

func dragCancelCallback(gesture, sequence, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() {
		return
	}
	w.windowMove = nil
	w.selectUp()
	w.touchSelectUp()
}

// cancelPan cancels an in-progress pan when the window loses focus, reporting
// GestureCancelled if the pan had already activated.
func (w *window) cancelPan() {
	g := w.panning
	w.panning = nil
	if g == nil || !g.active || g.failed || g.v.deleted {
		return
	}
	d := driver.Point{X: g.lastPage.X - g.start.X, Y: g.lastPage.Y - g.start.Y}
	w.reportGesture(driver.Event{
		Kind:           driver.EventPan,
		ID:             g.v.id,
		Phase:          driver.GestureCancelled,
		Point:          d,
		Position:       g.v.surfacePoint(g.lastPage),
		PagePosition:   g.lastPage,
		ScreenPosition: g.lastScreen,
		Pointer:        g.pointer,
	})
}

// longPressDelay is how long a press is held to be a long press, unless
// the view's DelayLongPress says else.
const longPressDelay = 500 * time.Millisecond

// longPressSlop is how far a press may move and still become a long
// press, in points, as GTK's drag threshold.
const longPressSlop = 8

// startLongPress waits for the press at surface point at to be held as
// long as the view there that takes long presses asks. A timer of NSGo's
// own rather than GTK's long press gesture, whose delay is not the view's.
func (w *window) startLongPress(at driver.Point) {
	w.longPress++
	v := w.hitEvent(at, driver.EventLongPress)
	if v == nil {
		return
	}
	delay := longPressDelay
	if d := v.viewProps().DelayLongPress; d > 0 {
		delay = d
	}
	seq, ev := w.longPress, w.down
	ev.Kind, ev.ID, ev.Page = driver.EventLongPress, v.id, at
	if _, ok := w.surfaceBounds(v); ok {
		ev.Point = v.surfacePoint(at)
		// A long press on a text's span is the span's.
		if l, ok := v.text.(*textLayout); ok && v.kind == driver.KindText {
			ev.Index = l.glyphAt(ev.Point.X-v.content.Origin.X, ev.Point.Y-v.content.Origin.Y)
		}
	}
	time.AfterFunc(delay, func() {
		w.post(func() {
			if w.longPress != seq || w.closing.Load() || v.deleted {
				return
			}
			w.longPress++
			w.pressConsumed = true // the release presses nothing
			w.engine.Dispatch(ev)
		})
	})
}

// cancelLongPress stops waiting for the press in progress to be long.
func (w *window) cancelLongPress() { w.longPress++ }

// gestureCenter returns the midpoint of gesture's active points in surface
// coordinates, falling back to the last known pointer position.
func (w *window) gestureCenter(gesture uintptr) driver.Point {
	if gesture != 0 && gtkGestureGetBoundingBoxCenter != nil {
		var cx, cy float64
		if gtkGestureGetBoundingBoxCenter(gesture, &cx, &cy) != 0 {
			return driver.Point{X: driver.Points(cx), Y: driver.Points(cy)}
		}
	}
	return w.lastPointer
}

func zoomChangedCallback(gesture uintptr, scale float64, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() {
		return
	}
	w.reportTwoFinger(driver.EventPinch, float32(scale), w.gestureCenter(gesture))
}

func rotateChangedCallback(gesture uintptr, angle, delta float64, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() {
		return
	}
	w.reportTwoFinger(driver.EventRotation, float32(delta*math.Pi/180), w.gestureCenter(gesture))
}

func gestureEndCallback(gesture uintptr, sequence uintptr, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() {
		return
	}
	for _, g := range []*twoFinger{w.pinching, w.rotating} {
		if g != nil && g.v != nil && !g.v.deleted {
			w.reportGesture(driver.Event{Kind: g.kind, ID: g.v.id, Phase: driver.GestureEnded, Value: g.value,
				Velocity: driver.Point{X: driver.Points(g.velocity)}, Point: w.pinchPoint(g.v, g.kind, g.at)})
		}
	}
	w.pinching, w.rotating = nil, nil
}

func scrollCallback(controller uintptr, dx, dy float64, data uintptr) int32 {
	w := windowOf(data)
	if w == nil {
		return 0
	}
	if w.ignoreTestInput() {
		return 1
	}
	w.noteInputController(controller)
	at := w.lastPointer
	if ev := gtkEventControllerGetCurrentEvent(controller); ev != 0 {
		if p, ok := w.eventPoint(ev); ok {
			at = p
			w.lastPointer = p
		}
	}
	if w.controlAt(gtkWidgetPick(w.surface, float64(at.X), float64(at.Y), gtkPickDefault)) != nil {
		return 0 // the page or the controls scroll themselves
	}
	w.shieldScroll.reset()
	inPoints, unitKnown := controllerScrollUnit(controller)
	w.wheelEventKnown(gtkEventControllerGetCurrentEventState(controller), at, dx, dy, inPoints, unitKnown)
	return 1
}

// scrollBeginCallback follows fingers landing on the touchpad, which stop
// its glide as a finger on a moving list does.
func scrollBeginCallback(_, data uintptr) {
	if w := windowOf(data); w != nil && !w.ignoreTestInput() {
		w.shieldScroll.reset()
		w.wheelBegin()
	}
}

// wheelBegin stops any touchpad glide in flight and forgets the previous
// scroll's targets so the new gesture finds its view anew.
func (w *window) wheelBegin() {
	w.stopWheelGlide()
	w.wheeled = nil
	w.wheelLast = time.Time{}
	w.wheelGesture = true
	w.wheelTaker = nil // the scroll finds its view anew
	w.wheelDeclined = false
}

// scrollEndCallback follows a touchpad's fingers lifting, ending the
// scroll gesture's view latch even when no glide follows.
func scrollEndCallback(_, data uintptr) {
	if w := windowOf(data); w != nil && !w.ignoreTestInput() {
		w.wheelEnd()
	}
}

// wheelEnd ends a touchpad scroll gesture when its fingers lift so the
// next scroll outside the gesture finds its view anew, while keeping
// wheeled for the decelerate callback that follows.
func (w *window) wheelEnd() {
	w.letWheelGo()
	w.wheelDeclined = false
}

// letWheelGo ends the touchpad's hold on the view it scrolls, which settles
// once its turns rest.
func (w *window) letWheelGo() {
	if v := w.wheeled; w.wheelGesture && v != nil && !v.deleted && v.wheel.Turning() {
		w.animate(v)
	}
	w.wheelGesture = false
}

// scrollDecelerateCallback follows a touchpad's fingers lifting at a
// velocity, which GTK gives in points per second, though it documents
// milliseconds.
func scrollDecelerateCallback(controller uintptr, vx, vy float64, data uintptr) {
	w := windowOf(data)
	if w == nil || w.ignoreTestInput() {
		return
	}
	inPoints, unitKnown := controllerScrollUnit(controller)
	if unitKnown && !inPoints && w.wheelTaker == nil {
		return
	}
	w.shieldScroll.reset()
	w.wheelDecelerate(gtkEventControllerGetCurrentEventState(controller), vx, vy, inPoints)
}

// wheelDecelerate ends a touchpad scroll whose fingers lifted at (vx, vy)
// points per second, gliding the scroll view it moved or reporting the
// end's velocity to a view taking OnWheel; a scroll view glides only for deltas inPoints, as a touchpad's are.
func (w *window) wheelDecelerate(state uint32, vx, vy float64, inPoints bool) {
	w.wheelEnd()
	if state&gdkControl != 0 {
		return
	}
	vx, vy = wheelShiftAxis(vx, vy, state&gdkShift != 0)
	if v := w.wheelTaker; v != nil {
		w.wheelTaker = nil
		if !v.deleted {
			// GTK leaves the glide to the view, which carries the content
			// on at the fingers' velocity.
			ev := w.wheelEventAt(v, w.lastPointer, state)
			ev.Phase, ev.Precise, ev.Velocity = driver.GestureEnded, true, driver.Point{X: driver.Points(-vx), Y: driver.Points(-vy)}
			w.engine.Dispatch(ev)
		}
		return
	}
	if !inPoints {
		return
	}
	w.wheelGlide(float32(vx/1000), float32(vy/1000))
}

// wheelTaken sends a wheel turn or touchpad scroll of (dx, dy), in points, at p to the innermost view with OnWheel under it, unless a scroll view inside it is there, and reports whether one took it. A notch, and a touchpad scroll's first event, ask the views with OnWheel from the innermost out, and one that declines passes the event on, as though it had no OnWheel; a touchpad's scroll stays on the view that took its first event until its fingers lift, or with the scroll views when none did.
func (w *window) wheelTaken(state uint32, p driver.Point, dx, dy float64, touchpad bool) bool {
	v := w.wheelTaker
	if v == nil || v.deleted || !touchpad {
		w.wheelTaker = nil
		if !touchpad {
			w.wheelDeclined = false
		}
		root := w.view(w.root)
		if root == nil || touchpad && w.wheelDeclined {
			return false
		}
		if state&gdkControl == 0 {
			if touchpad && w.wheelGesture && w.wheeled != nil && !w.wheeled.deleted {
				return false
			}
			if !touchpad && w.wheelLatched(scrollsAt(root, p, nil), true, math.Abs(dx) > math.Abs(dy), time.Now()) != nil {
				return false
			}
		}
		under, _ := viewsAt(root, p, func(v *view) bool {
			return v.kind == driver.KindScroll || driver.TakesWheel(v.events, v.viewProps(), touchpad)
		}, nil)
		for i := len(under) - 1; i >= 0 && under[i].kind != driver.KindScroll; i-- {
			c := under[i]
			if !c.viewProps().WheelActivation.Matches(touchpad, dx, dy) {
				if touchpad && dx == 0 && dy == 0 {
					return false
				}
				continue
			}
			ev := w.wheelEventAt(c, p, state)
			ev.Phase, ev.Precise, ev.Delta = wheelPhase(touchpad, true), touchpad, driver.Point{X: driver.Points(-dx), Y: driver.Points(-dy)}
			if !w.wheelAnswer(ev) {
				continue
			}
			if touchpad {
				w.wheelTaker = c
			}
			w.wheelLast = time.Time{}
			if w.wheelMotion == nil {
				w.wheeled = nil
			}
			return true
		}
		// A touchpad's scroll stays with the scroll views until its fingers lift.
		w.wheelDeclined = touchpad
		return false
	}
	ev := w.wheelEventAt(v, p, state)
	ev.Phase, ev.Precise, ev.Delta = wheelPhase(touchpad, false), touchpad, driver.Point{X: driver.Points(-dx), Y: driver.Points(-dy)}
	w.engine.Dispatch(ev)
	return true
}

// wheelAnswer reports wheel event ev and waits for the OnWheel answer of the view it names while pumping pure Pango work, as a key down does, and reports whether the view used it; one it declines, or does not answer in time, goes on to the views around it.
func (w *window) wheelAnswer(ev driver.Event) bool {
	if w.isTextClosed() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), keyDownWait)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		consumed, _ := w.engine.DispatchWheelContext(ctx, ev)
		done <- consumed
	}()
	consumed, res := pangoDispatcher.waitForEngineBool(engineWaitWheel, &w.textGate, done, keyDownWait)
	return res == waitCompleted && consumed
}

// wheelEventAt is a wheel event at surface point p over v.
func (w *window) wheelEventAt(v *view, p driver.Point, state uint32) driver.Event {
	return driver.Event{Kind: driver.EventWheel, ID: v.id, Point: v.surfacePoint(p), Page: p,
		Modifiers: modifiers(state)}
}

// controllerScrollUnit reports whether a scroll controller's events come in
// surface points (as a touchpad's do) and whether GTK 4.8+ reported the unit.
func controllerScrollUnit(controller uintptr) (inPoints, known bool) {
	if gtkEventControllerScrollGetUnit == nil {
		return false, false
	}
	return gtkEventControllerScrollGetUnit(controller) == gdkScrollUnitSurface, true
}

// controllerPoints reports whether a scroll controller's events come in
// points, as a touchpad's do. GTK says so from 4.8.
func controllerPoints(controller uintptr) bool {
	inPoints, _ := controllerScrollUnit(controller)
	return inPoints
}

// wheelEvent follows a wheel turn with modifiers state at surface point
// at: a pinch with Control held, else a scroll. inPoints is set when GTK
// says the deltas are points, as a touchpad's are.
func (w *window) wheelEvent(state uint32, at driver.Point, dx, dy float64, inPoints bool) {
	w.wheelEventKnown(state, at, dx, dy, inPoints, inPoints)
}

func (w *window) wheelEventKnown(state uint32, at driver.Point, dx, dy float64, inPoints, unitKnown bool) {
	units := wheelScrollUnits(dx, dy, inPoints, unitKnown)
	if state&gdkControl != 0 {
		if w.wheelPinch(at, dy) || w.wheelZoom(at, dy) {
			return
		}
		// No pinch or zoom target under the pointer: let OnWheel hear Ctrl+wheel without scrolling regular Scroll views.
		if units {
			w.wheelTaken(state, at, dx*wheelNotch, dy*wheelNotch, false)
		} else {
			w.wheelTaken(state, at, dx, dy, true)
		}
		return
	}
	dx, dy = wheelShiftAxis(dx, dy, state&gdkShift != 0)
	// A view taking the wheel moves a notch three lines of 33 points, as
	// browsers scroll about 100.
	if units && w.wheelTaken(state, at, dx*wheelNotch, dy*wheelNotch, false) || !units && w.wheelTaken(state, at, dx, dy, true) {
		return
	}
	w.wheel(at, dx, dy, units)
}

func keyPressedCallback(controller uintptr, keyval, keycode, state uint32, data uintptr) int32 {
	w := windowOf(data)
	if w == nil {
		return 0
	}
	if w.ignoreTestInputEvent(controller) {
		return 1
	}
	w.noteInputController(controller)
	if w.popover != 0 && gtkWidgetGetVisible(w.popover) != 0 {
		// GTK's native menu keeps navigation, activation and dismissal keys.
		w.chrome.altAlone = false
		if _, repeat := w.held[keycode]; repeat && keyval == gdkF10 {
			return 1
		}
		w.holdEscape(keycode, keyval)
		return 0
	}
	if keyval == gdkEscape && lockedPointer.owner == w {
		w.holdEscape(keycode, keyval)
		if rel, ok := linuxPointerRelease.Get(); ok {
			rel(w, true)
		}
		return 1
	}
	// GTK reports no auto-repeats: a key pressed again before it was released repeats.
	w.keyLayoutChanged(controller)
	_, repeat := w.held[keycode]
	if w.held == nil {
		w.held = map[uint32]heldKey{}
	}
	if !repeat {
		w.held[keycode] = heldKey{keyval: keyval}
		w.modifierMoved(keycode, keyval, state, true)
	}
	if keyval < gdkShiftL || keyval > gdkHyperR {
		// A shortcut keeps the modality; AltGr is Level 3, no Alt.
		if w.engine != nil && !modifiers(state).HoldsShortcut(false) {
			w.engine.InputModality(driver.ModalityKeyboard)
		}
		w.blinkCaret(w.focus)
	}
	// Keys go to an input method composing text, as arrows choose its candidates, and the ones it leaves press no binding.
	composing := w.isComposing()
	if composing {
		w.keyMatcher.Reset()
		if w.focus != nil && w.focus.preedit.ending && controller != 0 && mayStartComposition(keyval, state, keyvalRune) {
			w.keyPressedForField(w.focus)
		}
		if w.forwardKey(controller) {
			w.chrome.altAlone = false
			return 1
		}
		w.endKeyWait(w.focus)
	}
	if !composing && w.fullScreenKey(keyval, state, repeat) {
		w.chrome.altAlone = false
		w.keyMatcher.Reset()
		return 1
	}
	if w.keyDown(keycode, keyval, state, repeat) {
		// Alt released after a key it took does not toggle the menu bar.
		w.chrome.altAlone = false
		w.keyMatcher.Reset()
		return 1
	}
	if !composing && w.shortcut(keycode, keyval, state, repeat) || w.selectKey(keyval, state) || w.canvasPartKey(keyval, state, repeat) || w.controlKey(keyval, state, repeat) {
		w.chrome.altAlone = false
		return 1
	}
	if w.contextMenuKey(keyval, state, repeat) {
		w.chrome.altAlone = false
		return 1
	}
	if w.menuBarKey(keyval, state, true, repeat) {
		return 1
	}
	if w.focus != nil && w.focus.textView == 0 && shouldReportTextCommand(*w.focus.inputConfig(), w.focus.setting, composing) && gtkEntrySelectAllKey(keyval, state) {
		w.engine.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: w.focus.id, Text: "selectAll:"})
		return 1
	}
	if (keyval == gdkTab || keyval == gdkISOLeftTab) && state&(gdkControl|gdkAlt|gdkSuper|gdkMeta) == 0 && w.focusedWeb() == nil && w.tab(state&gdkShift != 0 || keyval == gdkISOLeftTab) {
		return 1
	}
	if state&(gdkControl|gdkAlt|gdkSuper|gdkMeta) == 0 && (w.focusedWeb() != nil || w.focus != nil && keyval != gdkEscape) {
		if w.focus != nil && controller != 0 && mayStartComposition(keyval, state, keyvalRune) {
			w.keyPressedForField(w.focus)
		}
		return 0 // the page's keys, Escape among them, and the field's
	}
	if keyval == gdkEscape && composing {
		return 0 // the composition's, never a way back
	}
	if keyval == gdkEscape && repeat {
		return 1 // one press closes one layer
	}
	if keyval == gdkEscape {
		// Escape goes back from a field too, which still has the focus as the engine routes the back, then leaves it.
		focus := w.focus
		w.escapeBack()
		if focus != nil && w.focus == focus {
			w.focusEntry(nil)
		}
		return 1
	}
	if !repeat && w.focusOnTyping(keycode, keyval, state) {
		// GTK chose the widget the key goes to before it came here, so the field gets it by hand, its input method first.
		if controller != 0 && mayStartComposition(keyval, state, keyvalRune) {
			w.keyPressedForField(w.focus)
		}
		if w.forwardKey(controller) {
			return 1
		}
		w.endKeyWait(w.focus)
		return 0
	}
	if w.focusedWeb() == nil && w.focus == nil {
		if way := historyKey(keyval, state); way != 0 {
			if !repeat {
				if way < 0 {
					w.back()
				} else {
					w.forward()
				}
			}
			return 1
		}
		if w.keyScroll(keyval, state) {
			return 1
		}
	}
	if w.focus != nil && controller != 0 && mayStartComposition(keyval, state, keyvalRune) {
		w.keyPressedForField(w.focus)
	}
	return 0
}

// fullScreenKey toggles full screen on F11 alone, the window's own shortcut before the app's views and keymap, in a window of the app's own that can go full screen now (canGoFullScreen), reporting whether it took the key; an auto-repeat is taken without toggling again. Elsewhere F11 goes on to the app, and so it does when one of the app's menu items has F11 as its shortcut: one with OnSelect, which replaces the full screen role's action, or one for another command (menuShortcut).
func (w *window) fullScreenKey(keyval, state uint32, repeat bool) bool {
	if keyval != gdkF11 || state&(gdkControl|gdkAlt|gdkShift|gdkSuper|gdkMeta) != 0 || !w.canGoFullScreen() {
		return false
	}
	if ref, _, ok := w.lookupMenuShortcut("f11"); ok && (ref.id != 0 || ref.role != driver.MenuToggleFullScreen) {
		return false
	}
	if !repeat {
		w.toggleFullScreen()
	}
	return true
}

// holdEscape records Escape as held where a native menu or the pointer's lock takes its press, so its repeats do not go back once that is gone.
func (w *window) holdEscape(keycode, keyval uint32) {
	if _, held := w.held[keycode]; held || keyval != gdkEscape {
		return
	}
	if w.held == nil {
		w.held = map[uint32]heldKey{}
	}
	w.held[keycode] = heldKey{keyval: keyval}
}

// forwardKey hands the key controller is reporting to the focused editor, whose input method hears it first, and reports whether either took it.
func (w *window) forwardKey(controller uintptr) bool {
	if controller == 0 || w.focus == nil {
		return false // a test host's key, which no input method hears
	}
	widget := editorWidget(w.focus)
	return widget != 0 && gtkEventControllerKeyForward(controller, widget) != 0
}

// setupInputs adds GTK's event controllers to the surface and the
// window. Events on views bubble up to the surface, which hit tests them
// itself, as NSH's input does: GTK's picking knows nothing of rounded
// clips or hidden views.
func (w *window) setupInputs() {
	w.setupPointerInputs(w.surface, w.handle)

	keys := gtkEventControllerKeyNew()
	gtkEventControllerSetPropagationPhase(keys, propagationPhaseCapture)
	gSignalConnect(keys, "key-pressed", cbKeyPressed, w.handle)
	gSignalConnect(keys, "key-released", cbKeyReleased, w.handle)
	// A window of its own hears every key; a host's widget those pressed
	// while the focus is in it.
	if w.embedded {
		w.dropTokenOnPress(w.surface)
		gtkWidgetAddController(w.surface, keys)
		// The keys held go up elsewhere once the focus leaves the surface for the host's widgets, which leaves the host's window active (activityCallback).
		focus := gtkEventControllerFocusNew()
		gSignalConnect(focus, "leave", cbKeysLeave, w.handle)
		gtkWidgetAddController(w.surface, focus)
	} else {
		w.dropTokenOnPress(w.win)
		gtkWidgetAddController(w.win, keys)
		// GTK's own title bar is in the window beside the surface.
		frame := gtkGestureClickNew()
		gtkGestureSingleSetButton(frame, 0)
		gtkEventControllerSetPropagationPhase(frame, propagationPhaseCapture)
		gSignalConnect(frame, "pressed", cbFramePressed, w.handle)
		gtkWidgetAddController(w.win, frame)
	}
}

// cbFramePressed hears the presses in the GtkWindow (setupInputs).
var cbFramePressed = newCallback(framePressedCallback)

// framePressedCallback reports a press on the window's title bar as outside its overlays; the surface's controllers follow those in it.
func framePressedCallback(gesture uintptr, n int32, x, y float64, data uintptr) {
	w := windowOf(data)
	if w == nil || w.closing.Load() || w.ignoreTestInput() {
		return
	}
	var at graphenePoint
	if gtkWidgetComputePoint(w.win, w.surface, &graphenePoint{float32(x), float32(y)}, &at) == 0 || at.y >= 0 {
		return
	}
	w.pressOutside(driver.Point{X: driver.Points(at.x), Y: driver.Points(at.y)})
}

// setupPointerInputs adds the controllers of the pointer, touches and
// gestures to widget, the surface or an overlay's popup, whose callbacks
// find the window by handle.
func (w *window) setupPointerInputs(widget, handle uintptr) {
	shield := gtkEventControllerLegacyNew()
	gtkEventControllerSetPropagationPhase(shield, propagationPhaseCapture)
	gSignalConnect(shield, "event", cbShield, handle)
	gtkWidgetAddController(widget, shield)

	touches := gtkEventControllerLegacyNew()
	gtkEventControllerSetPropagationPhase(touches, propagationPhaseCapture)
	gSignalConnect(touches, "event", cbTouch, handle)
	gtkWidgetAddController(widget, touches)

	click := gtkGestureClickNew()
	gtkGestureSingleSetButton(click, 0)
	gSignalConnect(click, "pressed", cbClickPressed, handle)
	gSignalConnect(click, "released", cbClickReleased, handle)
	gtkWidgetAddController(widget, click)

	motion := gtkEventControllerMotionNew()
	// Wayland sends an enter at the crossing point without a motion event.
	// Update hover and the cursor there even if the pointer then stays still.
	gSignalConnect(motion, "enter", cbMotion, handle)
	gSignalConnect(motion, "motion", cbMotion, handle)
	gSignalConnect(motion, "leave", cbLeave, handle)
	gtkWidgetAddController(widget, motion)

	drag := gtkGestureDragNew()
	gtkGestureSingleSetButton(drag, 1)
	gSignalConnect(drag, "drag-begin", cbDragBegin, handle)
	gSignalConnect(drag, "drag-update", cbDragUpdate, handle)
	gSignalConnect(drag, "drag-end", cbDragEnd, handle)
	gSignalConnect(drag, "cancel", cbDragCancel, handle)
	gtkWidgetAddController(widget, drag)

	zoom := gtkGestureZoomNew()
	gSignalConnect(zoom, "scale-changed", cbZoomChanged, handle)
	gSignalConnect(zoom, "end", cbGestureEnd, handle)
	gtkWidgetAddController(widget, zoom)

	rotate := gtkGestureRotateNew()
	gSignalConnect(rotate, "angle-changed", cbRotateChanged, handle)
	gSignalConnect(rotate, "end", cbGestureEnd, handle)
	gtkWidgetAddController(widget, rotate)

	scroll := gtkEventControllerScrollNew(scrollBothAxes | scrollKinetic)
	gSignalConnect(scroll, "scroll", cbScroll, handle)
	gSignalConnect(scroll, "scroll-begin", cbScrollBegin, handle)
	gSignalConnect(scroll, "scroll-end", cbScrollEnd, handle)
	gSignalConnect(scroll, "decelerate", cbScrollDecelerate, handle)
	gtkWidgetAddController(widget, scroll)
}

// hitEvent returns the innermost view under p that reports kind.
func (w *window) hitEvent(p driver.Point, kind driver.EventKind) *view {
	root := w.view(w.root)
	if root == nil {
		return nil
	}
	return viewAt(root, p, func(v *view) bool {
		if kind == driver.EventLongPress && v.linkText() {
			return v.events.Has(kind) && v.linkAt(p)
		}
		return v.events.Has(kind)
	})
}

func panPointerKind(touch bool, device uintptr) driver.PointerKind {
	if touch {
		return driver.PointerTouch
	}
	if device != 0 && gdkDeviceGetSource(device) == gdkSourcePen {
		return driver.PointerPen
	}
	return driver.PointerMouse
}

// panDown starts following a drag at p, if a view there follows pans or drags files out.
func (w *window) panDown(p driver.Point, pointer driver.PointerKind) {
	w.panning = nil
	root := w.view(w.root)
	if root == nil {
		return
	}
	v := viewAt(root, p, func(v *view) bool { return v.events.Has(driver.EventPan) || v.dragsFiles() })
	if v == nil {
		return
	}
	if w.blockNative != 0 && v.id != w.blockNative {
		return
	}
	w.panning = &pan{v: v, start: p, pointer: pointer, last: p, lastTime: time.Now(), activation: v.viewProps().PanActivation}
}

// setBlockNative updates the active blocking touch responder (ItemBlockNative),
// cancelling any pending or active pan owned by another view.
func (w *window) setBlockNative(id driver.NodeID) {
	w.blockNative = id
	if id != 0 && w.panning != nil && w.panning.v.id != id {
		w.cancelPan()
	}
}

// reportGesture moves the animated values bound to a pan, pinch or
// rotation, so they are drawn in the frame that shows the move, and
// reports it.
func (w *window) reportGesture(ev driver.Event) {
	if w.animator.Gesture(&ev) {
		w.showAnimated()
	}
	w.engine.Dispatch(ev)
}

// activates reports whether a drag of d has moved far enough to start a
// pan.
func activates(a driver.PanActivation, d driver.Point) bool {
	if a.ActiveOffsetX == 0 && a.ActiveOffsetY == 0 {
		return math.Hypot(float64(d.X), float64(d.Y)) >= float64(driver.DefaultPanSlop)
	}
	return a.ActiveOffsetX != 0 && math.Abs(float64(d.X)) >= float64(a.ActiveOffsetX) ||
		a.ActiveOffsetY != 0 && math.Abs(float64(d.Y)) >= float64(a.ActiveOffsetY)
}

// fails reports whether a drag of d crossed a fail offset.
func fails(a driver.PanActivation, d driver.Point) bool {
	return a.FailOffsetX != 0 && math.Abs(float64(d.X)) > float64(a.FailOffsetX) ||
		a.FailOffsetY != 0 && math.Abs(float64(d.Y)) > float64(a.FailOffsetY)
}

// reportTwoFinger reports a touchscreen pinch or rotation at surface point at,
// beginning it on the first change.
func (w *window) reportTwoFinger(kind driver.EventKind, value float32, at driver.Point) {
	slot := &w.pinching
	if kind == driver.EventRotation {
		slot = &w.rotating
	}
	if *slot == nil {
		v := w.hitEvent(at, kind)
		if v == nil {
			return
		}
		*slot = &twoFinger{v: v, kind: kind, value: rest(kind), lastTime: time.Now(), at: at}
		w.reportGesture(driver.Event{Kind: kind, ID: v.id, Phase: driver.GestureBegan, Value: rest(kind),
			Point: w.pinchPoint(v, kind, at)})
	}
	g := *slot
	if g.v.deleted {
		*slot = nil
		return
	}
	g.at = at
	if kind == driver.EventRotation {
		value = g.value + value
	}
	now := time.Now()
	dt := now.Sub(g.lastTime).Seconds()
	var velocity float32
	if dt > 0 {
		velocity = (value - g.value) / float32(dt)
	}
	g.value, g.lastTime, g.velocity = value, now, velocity
	w.reportGesture(driver.Event{Kind: kind, ID: g.v.id, Phase: driver.GestureChanged, Value: value,
		Velocity: driver.Point{X: driver.Points(velocity)}, Point: w.pinchPoint(g.v, kind, at)})
}

// pinchPoint is where a pinch at surface point p is about in v; other
// gestures have none.
func (w *window) pinchPoint(v *view, kind driver.EventKind, p driver.Point) driver.Point {
	if kind != driver.EventPinch {
		return driver.Point{}
	}
	return v.surfacePoint(p)
}

// rest is a gesture's value when it begins.
func rest(kind driver.EventKind) float32 {
	if kind == driver.EventPinch {
		return 1
	}
	return 0
}

const (
	pinchTimer = 1
	// pinchIdleMillis ends a touchpad pinch once its wheel turns stop.
	pinchIdleMillis = 150
)

// wheelPinch follows a touchpad's pinch, which comes as wheel turns with
// Control held, at p; it reports whether a view took it.
func (w *window) wheelPinch(p driver.Point, delta float64) bool {
	g := w.pinching
	if g != nil && g.v.deleted {
		g = nil
	}
	if g == nil {
		v := w.hitEvent(p, driver.EventPinch)
		if v == nil {
			return false
		}
		g = &twoFinger{v: v, kind: driver.EventPinch, value: 1, lastTime: time.Now(), at: p}
		w.pinching = g
		w.reportGesture(driver.Event{Kind: driver.EventPinch, ID: v.id, Phase: driver.GestureBegan, Value: 1,
			Point: w.pinchPoint(v, driver.EventPinch, p)})
	}
	g.at = p
	g.value *= float32(math.Pow(2, -delta/20))
	w.reportGesture(driver.Event{Kind: driver.EventPinch, ID: g.v.id, Phase: driver.GestureChanged, Value: g.value,
		Point: w.pinchPoint(g.v, driver.EventPinch, p)})
	if w.pinchTimeout != 0 {
		gSourceRemove(w.pinchTimeout)
	}
	w.pinchTimeout = gTimeoutAdd(pinchIdleMillis, cbPinchTimeout, w.handle)
	return true
}

func pinchTimeoutCallback(data uintptr) int32 {
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return 0
	}
	w.pinchTimeout = 0
	if g := w.pinching; g != nil {
		w.pinching = nil
		if !g.v.deleted {
			w.reportGesture(driver.Event{Kind: driver.EventPinch, ID: g.v.id, Phase: driver.GestureEnded, Value: g.value,
				Point: w.pinchPoint(g.v, driver.EventPinch, g.at)})
		}
	}
	return 0 // G_SOURCE_REMOVE
}

// windowMove is a press of the first button on a window drag region, at surface point at, that moves the window once the pointer travels past windowMoveSlop, as GTK's own GtkWindowHandle does. A move started as the button goes down takes the pointer from the window on Wayland, so the next press would start a new row of clicks and a double click could never be told.
type windowMove struct {
	dragging bool
	tick     uint32
	dx, dy   int32
	device   uintptr
	at       driver.Point
}

// windowMoveSlop is how far a press on a window drag region travels before it moves the window, in points, as GTK's drag threshold.
const windowMoveSlop = 8

const (
	// windowResizeBorder is the hit width of an undecorated hidden-title-bar
	// window's edge resize handles in points; windowResizeCorner widens the
	// corner grab zone along the perpendicular axis once on an edge.
	windowResizeBorder driver.Points = 6
	windowResizeCorner driver.Points = 14
)

// GdkSurfaceEdge values from <gdk/gdksurface.h>.
const (
	gdkSurfaceEdgeNorthWest int32 = 0
	gdkSurfaceEdgeNorth     int32 = 1
	gdkSurfaceEdgeNorthEast int32 = 2
	gdkSurfaceEdgeWest      int32 = 3
	gdkSurfaceEdgeEast      int32 = 4
	gdkSurfaceEdgeSouthWest int32 = 5
	gdkSurfaceEdgeSouth     int32 = 6
	gdkSurfaceEdgeSouthEast int32 = 7
)

// windowResizeEdge reports which border or corner of a size-sized window at
// falls on, along with the CSS cursor name for that resize direction.
func windowResizeEdge(at driver.Point, size driver.Size) (edge int32, cursor string, ok bool) {
	if size.Width <= 0 || size.Height <= 0 {
		return 0, "", false
	}
	if at.X < 0 || at.Y < 0 || at.X > size.Width || at.Y > size.Height {
		return 0, "", false
	}
	border := min(windowResizeBorder, size.Width/4, size.Height/4)
	if border <= 0 {
		return 0, "", false
	}
	corner := max(border, min(windowResizeCorner, size.Width/3, size.Height/3))
	left := at.X < border
	right := at.X >= size.Width-border
	top := at.Y < border
	bottom := at.Y >= size.Height-border
	if !left && !right && !top && !bottom {
		return 0, "", false
	}
	if top || bottom {
		left = at.X < corner
		right = at.X >= size.Width-corner
	}
	if left || right {
		top = at.Y < corner
		bottom = at.Y >= size.Height-corner
	}
	switch {
	case top && left:
		return gdkSurfaceEdgeNorthWest, "nw-resize", true
	case top && right:
		return gdkSurfaceEdgeNorthEast, "ne-resize", true
	case bottom && left:
		return gdkSurfaceEdgeSouthWest, "sw-resize", true
	case bottom && right:
		return gdkSurfaceEdgeSouthEast, "se-resize", true
	case top:
		return gdkSurfaceEdgeNorth, "n-resize", true
	case bottom:
		return gdkSurfaceEdgeSouth, "s-resize", true
	case left:
		return gdkSurfaceEdgeWest, "w-resize", true
	case right:
		return gdkSurfaceEdgeEast, "e-resize", true
	default:
		return 0, "", false
	}
}

// resizeEdge reports the resize handle under surface point at for an
// undecorated hidden-title-bar window that can currently be resized.
func (w *window) resizeEdge(at driver.Point) (edge int32, cursor string, ok bool) {
	if !w.hidden() || !w.ownWindow() || w.transparent || windowFixedSize(w.chrome.constraints) || w.surface == 0 || w.win == 0 {
		return 0, "", false
	}
	if w.isMaximized() || gtkWindowIsFullscreen(w.win) != 0 {
		return 0, "", false
	}
	size := driver.Size{
		Width:  driver.Points(gtkWidgetGetWidth(w.surface)),
		Height: driver.Points(gtkWidgetGetHeight(w.surface)),
	}
	return windowResizeEdge(at, size)
}

// beginWindowResize hands a left-button mouse press on an undecorated
// hidden-title-bar window's edge or corner to the window manager to resize the
// window.
func (w *window) beginWindowResize(button uint32, device uintptr, at driver.Point) bool {
	if button != 1 || device == 0 || isTouch(device) ||
		w.currentEvent != 0 && gdkEventGetEventType(w.currentEvent) == gdkTouchBegin {
		return false
	}
	edge, _, ok := w.resizeEdge(at)
	if !ok {
		return false
	}
	surface := gtkNativeGetSurface(gtkWidgetGetNative(w.surface))
	if surface == 0 {
		return false
	}
	x, y := w.gdkPosition(at)
	gdkToplevelBeginResize(surface, edge, device, 1, x, y, 0)
	return true
}

// beginWindowDrag takes a press of button that is in a window drag region and not on a nearer control: the second press of a double click does what the desktop's title bars do, and another press of the first button moves the window once it is dragged.
func (w *window) beginWindowDrag(button uint32, device uintptr, at driver.Point) bool {
	if w.kind == driver.SurfacePanel && !w.floating {
		return false
	}
	root := w.view(w.root)
	if root == nil || button != 1 {
		return false
	}
	drag := viewAt(root, at, func(v *view) bool { return v.viewProps().WindowDrag != driver.WindowDragInherit })
	if drag == nil || drag.viewProps().WindowDrag != driver.WindowDragOn {
		return false
	}
	if control := viewAt(root, at, func(v *view) bool {
		return driver.TakesPress(v.kind, v.events, v.viewProps())
	}); control != nil && control != drag && descendant(control, drag) {
		return false
	}
	// A transparent window has no title bar whose double click maximizes it, as a desktop pet's must not, nor does a panel or a view a host embeds: they drag as for one click.
	if w.down.Count == 2 && w.ownWindow() && !w.transparent {
		w.titleBarDoubleClick()
		return true
	}
	if device == 0 || gtkNativeGetSurface(gtkWidgetGetNative(w.surface)) == 0 {
		return false
	}
	w.windowMove = &windowMove{device: device, at: at}
	return true
}

// moveWindow hands the pointer to the window manager, which moves the window from where the press went down.
func (w *window) moveWindow() {
	w.cancelPanelFrame()
	m := w.windowMove
	w.windowMove = nil
	if w.kind == driver.SurfacePanel && w.floating {
		w.panelFramed = false
		w.panelSide = driver.WindowPlaceDefault
	}
	if surface := gtkNativeGetSurface(gtkWidgetGetNative(w.surface)); surface != 0 {
		x, y := w.gdkPosition(m.at)
		gdkToplevelBeginMove(surface, m.device, 1, x, y, 0)
		w.endPress(m.at)
		w.touch(w.fingers.Up(m.at))
		w.releaseTaken(m.at)
	}
}

// titleBarAction is what a double click on a title bar does.
type titleBarAction int

const (
	titleBarNone titleBarAction = iota
	titleBarToggleMaximize
	titleBarMinimize
	titleBarLower
	titleBarShowMenu
)

// titleBarDoubleClickAction reads GtkSettings' gtk-titlebar-double-click, the desktop's choice that GTK's own header bars follow (GNOME's action-double-click-titlebar), as GTK 4's GtkWindowHandle does: the maximize variants all toggle maximize, as does an unset or unknown value. GTK's "menu" shows the window manager's menu for the press's GdkEvent.
func titleBarDoubleClickAction(setting string) titleBarAction {
	switch setting {
	case "none":
		return titleBarNone
	case "menu":
		return titleBarShowMenu
	case "minimize":
		return titleBarMinimize
	case "lower":
		return titleBarLower
	}
	return titleBarToggleMaximize
}

// titleBarDoubleClick carries out the desktop's action for a double click on the window's title bar, within the window's constraints.
func (w *window) titleBarDoubleClick() {
	var setting string
	if settings := gtkSettingsGetDefault(); settings != 0 {
		setting = settingString(settings, "gtk-titlebar-double-click")
	}
	switch titleBarDoubleClickAction(setting) {
	case titleBarToggleMaximize:
		w.toggleMaximize()
	case titleBarMinimize:
		w.minimize()
	case titleBarLower:
		if surface := gtkNativeGetSurface(w.win); surface != 0 {
			gdkToplevelLower(surface)
		}
	case titleBarShowMenu:
		if surface := gtkNativeGetSurface(w.win); surface != 0 && w.currentEvent != 0 {
			gdkToplevelShowWindowMenu(surface, w.currentEvent)
		}
	}
}

// descendant reports whether v is the ancestor itself or lies below it.
func descendant(v, ancestor *view) bool {
	for p := v; p != nil; p = p.parent {
		if p == ancestor {
			return true
		}
	}
	return false
}

// modifierKeyvals name the modifier keys' keyvals as KeyEvent does, with the state bit each sets: GDK's state at a key press holds the modifiers held before it, not the one going down.
var modifierKeyvals = map[uint32]struct {
	name string
	bit  uint32
}{
	0xffe1: {"shift", gdkShift}, 0xffe2: {"shift", gdkShift}, 0xffe3: {"ctrl", gdkControl}, 0xffe4: {"ctrl", gdkControl},
	0xffe9: {"alt", gdkAlt}, 0xffea: {"alt", gdkAlt}, 0xffeb: {"meta", gdkSuper}, 0xffec: {"meta", gdkSuper},
	0xffe7: {"meta", gdkMeta}, 0xffe8: {"meta", gdkMeta},
}

// heldKey is a key down, by keycode (window.held): its keyval at the press, and once its down was reported (reported), the view that heard it, 0 for none, and its name, which its up reports. GTK reports a key's release with its keycode, and its keyval may differ from the press's as the modifiers changed in between.
type heldKey struct {
	keyval   uint32
	id       driver.NodeID
	name     string
	reported bool
}

// keyEvent names a key going down or up as KeyEvent does, with the modifiers held in state, and says whether it is a modifier alone. GDK's state at a press holds the modifiers held before it, so a modifier going down adds its own bit, and at a release still holds the modifier going up, which takes its own bit out unless another key of the same modifier stays down (the two Shifts).
func (w *window) keyEvent(keycode, keyval, state uint32, down bool) (name string, mods driver.Modifiers, modifier bool) {
	name = w.pressName(keycode, keyval, state)
	if m, ok := modifierKeyvals[keyval]; ok {
		name, modifier = m.name, true
		if down {
			state |= m.bit
		} else {
			state &^= m.bit
			for code, k := range w.held {
				if o, ok := modifierKeyvals[k.keyval]; ok && code != keycode && o.bit == m.bit {
					state |= m.bit
				}
			}
		}
	}
	return name, modifiers(state), modifier
}

// isComposing reports whether the focused text input has an active IME preedit.
func (w *window) isComposing() bool {
	return w.focus != nil && w.focus.preedit.Active()
}

// keyDown reports a key going down, before the keymap and the view's own keys: to the focused view that hears keys (View.OnKeyDown), reporting whether it consumed the key, or, when no focused view hears keys and the app follows every key held (heldKeys), to no view (ID 0), which consumes nothing. Keys pressed while a field or a web view has the focus, the only places an input method composes, are not reported. The first report of the key at keycode records the view and the name its up reports (keyUp), even for a repeat of a key pressed while a field had the focus. A modifier alone is reported but never consumed, as no binding takes one.
func (w *window) keyDown(keycode, keyval, state uint32, repeat bool) bool {
	field := w.passingField(keycode, keyval, state)
	if field == nil && (w.focus != nil || w.focusedWeb() != nil) {
		return false
	}
	v := w.controlFocus
	if field != nil {
		v = field
	}
	hears := v != nil && !v.deleted && v.events.Has(driver.EventKeyDown) || field != nil
	if !hears && !w.heldKeys {
		return false
	}
	name, mods, modifier := w.keyEvent(keycode, keyval, state, true)
	position := keyCode(keycode)
	if name == "" && position == "" {
		return false
	}
	var id driver.NodeID
	if hears {
		id = v.id
	}
	if k := w.held[keycode]; !k.reported {
		k.id, k.name, k.reported = id, name, true
		w.held[keycode] = k
	}
	ev := driver.Event{Kind: driver.EventKeyDown, ID: id, Text: name, KeyCode: position, Modifiers: mods, Repeat: repeat, Composing: w.isComposing()}
	if !hears {
		// A down no view hears is only followed, so it goes without holding up the main loop.
		w.engine.Dispatch(ev)
		return false
	}
	if w.isTextClosed() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), keyDownWait)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		consumed, _ := w.engine.DispatchKeyDownContext(ctx, ev)
		done <- consumed
	}()
	consumed, res := pangoDispatcher.waitForEngineBool(engineWaitKeyDown, &w.textGate, done, keyDownWait)
	if res != waitCompleted {
		return false
	}
	return consumed && !modifier
}

// passingField returns the focused text field when the key at keycode, going down, passes on from it (driver.InputPassesKey) and a view around it hears keys, or nil. That view hears it before the field and Tab do.
func (w *window) passingField(keycode, keyval, state uint32) *view {
	in := w.focus
	if in == nil || in.deleted {
		return nil
	}
	name, mods, _ := w.keyEvent(keycode, keyval, state, true)
	if !driver.InputPassesKey(name, mods, in.textView != 0, w.isComposing()) {
		return nil
	}
	for p := in.parent; p != nil; p = p.parent {
		if !p.deleted && p.events.Has(driver.EventKeyDown) {
			return in
		}
	}
	return nil
}

// keyDownWait bounds how long GTK's main thread waits for a synchronous
// OnKeyDown answer while pumping pure Pango work. It is a variable so tests
// can inject tighter deadlines.
var keyDownWait = 2 * time.Second

// keyUp reports the key at keycode coming up, to the view that heard its down (View.OnKeyUp) or to none, with the name its down had, when its down was reported (keyDown), wherever the focus is now.
func (w *window) keyUp(keycode, keyval, state uint32) {
	k, ok := w.held[keycode]
	if !ok {
		return
	}
	delete(w.held, keycode)
	if !k.reported {
		return
	}
	_, mods, _ := w.keyEvent(keycode, keyval, state, false)
	w.engine.Dispatch(driver.Event{Kind: driver.EventKeyUp, ID: k.id, Text: k.name, KeyCode: keyCode(keycode), Modifiers: mods, Composing: w.isComposing()})
}

// releaseKeys reports every key held whose down was reported as coming up, with no modifiers, and forgets every key held, as the window loses the keyboard: their releases go to another window, and a key pressed again on return is a new press, not a repeat.
func (w *window) releaseKeys() {
	w.keyMatcher.Reset()
	w.chrome.altAlone = false
	for keycode, k := range w.held {
		if k.reported && w.engine != nil {
			w.engine.Dispatch(driver.Event{Kind: driver.EventKeyUp, ID: k.id, Text: k.name, KeyCode: keyCode(keycode)})
		}
	}
	clear(w.held)
}

// cbKeysLeave follows the focus leaving an embedded surface (setupInputs).
var cbKeysLeave = newCallback(keysLeaveCallback)

func keysLeaveCallback(controller, data uintptr) {
	if w := windowOf(data); w != nil {
		w.releaseKeys()
		w.aux.Cancel()
		if !w.draggingOut() {
			w.releaseMouseButtons()
		}
	}
}

// heldMouseBtn is a mouse button whose down was reported: the view it went to (nil/0 for none) and its click count.
type heldMouseBtn struct {
	id     driver.NodeID
	v      *view
	clicks uint32
}

// buttonClicks tracks consecutive clicks of one mouse button on Linux.
type buttonClicks struct {
	at    driver.Point
	when  time.Time
	count uint32
}

// gtkMouseButton maps GTK button numbers (1=Left, 2=Middle, 3=Right, 8=Back, 9=Forward) to a MouseButton.
func gtkMouseButton(button uint32) driver.MouseButton {
	switch button {
	case 1:
		return driver.MouseButtonLeft
	case 2:
		return driver.MouseButtonMiddle
	case 3:
		return driver.MouseButtonRight
	case 8:
		return driver.MouseButtonBack
	case 9:
		return driver.MouseButtonForward
	default:
		return driver.MouseButtonNone
	}
}

// doubleClickInterval is the desktop's, or GTK's default without a display.
func doubleClickInterval() time.Duration {
	if settings := gtkSettingsGetDefault(); settings != 0 {
		if ms := settingInt(settings, "gtk-double-click-time"); ms > 0 {
			return time.Duration(ms) * time.Millisecond
		}
	}
	return 400 * time.Millisecond
}

// countMouseClicks counts consecutive clicks of btn within the desktop's double-click interval and 4 points.
func (w *window) countMouseClicks(btn driver.MouseButton, at driver.Point) uint32 {
	interval := doubleClickInterval()
	now := time.Now()
	if w.mouseClicks == nil {
		w.mouseClicks = map[driver.MouseButton]buttonClicks{}
	}
	c := w.mouseClicks[btn]
	dx, dy := at.X-c.at.X, at.Y-c.at.Y
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if c.count > 0 && now.Sub(c.when) <= interval && dx <= 4 && dy <= 4 {
		c.count++
	} else {
		c.count = 1
	}
	c.at, c.when = at, now
	w.mouseClicks[btn] = c
	return c.count
}

// auxButton is the button an aux click of GDK's button number reports:
// btn, or MouseButtonOther for a number past the forward button's (4 to 7
// are an X11 wheel's).
func auxButton(btn driver.MouseButton, number uint32) driver.MouseButton {
	if btn == driver.MouseButtonNone && number >= 10 {
		return driver.MouseButtonOther
	}
	return btn
}

// pressAux follows btn (number for a MouseButtonOther) going down at
// surface point at toward an aux click when a view around the innermost
// one there hears them, unless the secondary button opens a context menu
// there: a view's or an input's.
func (w *window) pressAux(btn driver.MouseButton, number uint32, at driver.Point) {
	root := w.view(w.root)
	if root == nil {
		return
	}
	innermost := hit(root, at, func(*view) bool { return true })
	hears := false
	for v := innermost; v != nil; v = v.parent {
		if btn == driver.MouseButtonRight && (v.kind == driver.KindInput || v.events.Has(driver.EventContextMenu)) {
			hears = false
			break
		}
		hears = hears || v.events.Has(driver.EventAuxClick)
	}
	if !hears {
		w.aux.CancelButton(btn, number)
		return
	}
	w.aux.Press(btn, number, at, innermost.id)
}

// releaseAux reports btn coming up at surface point at as an aux click,
// after its mouse up, when its press is still followed.
func (w *window) releaseAux(btn driver.MouseButton, number uint32, at driver.Point, mods driver.Modifiers) {
	root := w.view(w.root)
	if !w.aux.Active() || root == nil || w.engine == nil {
		return
	}
	var id driver.NodeID
	if v := hit(root, at, func(*view) bool { return true }); v != nil {
		id = v.id
	}
	if ev, ok := w.aux.Release(btn, number, at, id, mods); ok {
		w.engine.Dispatch(ev)
	}
}

// mouseButtonDown reports btn going down at surface point at with modifiers mods.
func (w *window) mouseButtonDown(btn driver.MouseButton, at driver.Point, mods driver.Modifiers) bool {
	w.keyMatcher.Reset()
	if btn == driver.MouseButtonNone || w.engine == nil {
		return false
	}
	w.releasedEarly.Forget(btn)
	root := w.view(w.root)
	var v *view
	if root != nil {
		v = viewAt(root, at, func(v *view) bool { return v.events.Has(driver.EventMouseDown) })
	}
	if v == nil && !w.heldMouse {
		return false
	}
	clicks := w.countMouseClicks(btn, at)
	if prev, ok := w.mouseHeld[btn]; ok {
		delete(w.mouseHeld, btn)
		w.engine.Dispatch(driver.Event{Kind: driver.EventMouseUp, ID: prev.id, Page: at, Modifiers: mods, Button: btn})
	}
	if w.mouseHeld == nil {
		w.mouseHeld = map[driver.MouseButton]heldMouseBtn{}
	}
	if v != nil {
		w.mouseHeld[btn] = heldMouseBtn{id: v.id, v: v, clicks: clicks}
		w.engine.Dispatch(driver.Event{
			Kind:         driver.EventMouseDown,
			ID:           v.id,
			Point:        v.surfacePoint(at),
			Page:         at,
			Modifiers:    mods,
			Button:       btn,
			Count:        clicks,
			PointerState: w.device,
		})
		return true
	}
	w.mouseHeld[btn] = heldMouseBtn{clicks: clicks}
	w.engine.Dispatch(driver.Event{
		Kind:         driver.EventMouseDown,
		Page:         at,
		Modifiers:    mods,
		Button:       btn,
		Count:        clicks,
		PointerState: w.device,
	})
	return false
}

// mouseButtonUp reports btn coming up at surface point at to the view its down went to (or the view currently under the pointer).
func (w *window) mouseButtonUp(btn driver.MouseButton, at driver.Point, mods driver.Modifiers) {
	if btn == driver.MouseButtonNone || w.engine == nil {
		return
	}
	if h, ok := w.mouseHeld[btn]; ok {
		delete(w.mouseHeld, btn)
		ev := driver.Event{
			Kind:         driver.EventMouseUp,
			ID:           h.id,
			Page:         at,
			Modifiers:    mods,
			Button:       btn,
			Count:        h.clicks,
			PointerState: w.releasedDevice(),
		}
		if h.v != nil && !h.v.deleted {
			ev.Point = h.v.surfacePoint(at)
		}
		w.engine.Dispatch(ev)
		return
	}
	if w.releasedEarly.Take(btn) {
		return
	}
	if root := w.view(w.root); root != nil {
		if v := viewAt(root, at, func(v *view) bool { return v.events.Has(driver.EventMouseDown) }); v != nil {
			w.engine.Dispatch(driver.Event{
				Kind:         driver.EventMouseUp,
				ID:           v.id,
				Point:        v.surfacePoint(at),
				Page:         at,
				Modifiers:    mods,
				Button:       btn,
				Count:        1,
				PointerState: w.releasedDevice(),
			})
		}
	}
}

// releaseTaken reports the first button coming up at at when its release goes to a drag that took the pointer from the window.
func (w *window) releaseTaken(at driver.Point) {
	if _, held := w.mouseHeld[driver.MouseButtonLeft]; held {
		w.mouseButtonUp(driver.MouseButtonLeft, at, modifiers(w.pointerState))
	}
	w.pointerState &^= gdkButton1
	w.clearGrabCursorWidget()
}

// releaseMouseButtons reports every held mouse button coming up with zero modifiers and clicks when the window loses focus.
func (w *window) releaseMouseButtons() {
	if w.engine == nil {
		return
	}
	for b := driver.MouseButtonLeft; b <= driver.MouseButtonForward; b++ {
		if h, ok := w.mouseHeld[b]; ok {
			delete(w.mouseHeld, b)
			w.releasedEarly.Add(b)
			w.engine.Dispatch(driver.Event{Kind: driver.EventMouseUp, ID: h.id, Button: b})
		}
	}
}

// shortcut reports a key press matching the app's keymap or the
// application menu's shortcuts, and whether it took it.
func (w *window) shortcut(keycode, keyval, state uint32, repeat bool) bool {
	name := w.pressName(keycode, keyval, state)
	if name == "" {
		return false
	}
	editing := w.focus != nil || w.focusedWeb() != nil
	code := keyCode(keycode)
	w.keyNaming.Saw(name)
	names := w.keyNaming.ShortcutNames(name, code, modifiers(state), false)
	var focus driver.KeyUse
	if editing {
		focus = driver.KeyUseText
	} else if v := w.controlFocus; v != nil && !v.deleted {
		focus = driver.FocusKeyUse(v.kind, v.viewProps().Role, v.events.Pressable())
	}
	if id, consumed := w.keyMatcher.Match(names, focus, repeat, time.Now()); consumed {
		if id != 0 {
			w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: id})
		}
		return true
	}
	if editing && state&(gdkControl|gdkAlt|gdkSuper|gdkMeta) == 0 {
		return false // a field's or a page's own keys
	}
	return slices.ContainsFunc(names, w.menuShortcut)
}

func keyReleasedCallback(controller uintptr, keyval, keycode, state uint32, data uintptr) {
	if w := windowOf(data); w != nil && !w.ignoreTestInputEvent(controller) {
		w.noteInputController(controller)
		w.modifierMoved(keycode, keyval, state, false)
		w.keyUp(keycode, keyval, state)
		w.menuBarKey(keyval, state, false, false)
	}
}

// modifierMoved reports a modifier key pressed or released while the pointer
// rests over the window as a mouse move to where it is with the modifiers
// after the change, so a view hears Control come and go under a still mouse.
// GDK's state at a press is before the key and at a release still holds it,
// which keyEvent adjusts from the key.
func (w *window) modifierMoved(keycode, keyval, state uint32, down bool) {
	if _, ok := modifierKeyvals[keyval]; !ok {
		return
	}
	_, mods, _ := w.keyEvent(keycode, keyval, state, down)
	if !w.pointerIn || state&gdkButtonsMask != 0 {
		return
	}
	w.pointerState = (w.pointerState & gdkButtonsMask) | modifierState(mods)
	w.mouseMoved(mods)
}

// modifierState returns the GDK state bits of mods.
func modifierState(mods driver.Modifiers) uint32 {
	var state uint32
	if mods.Shift {
		state |= gdkShift
	}
	if mods.Control {
		state |= gdkControl
	}
	if mods.Alt {
		state |= gdkAlt
	}
	if mods.Platform {
		state |= gdkSuper
	}
	return state
}

// keypadNames are the keypad's keys but its digits and Enter: those that type a character, and those Num Lock off makes of the digits and the point.
var keypadNames = map[uint32]string{
	0xffaa: "*", gdkKPAdd: "+", 0xffac: ",", 0xffad: "-", 0xffae: ".", 0xffaf: "/", 0xffbd: "=",
	0xff95: "home", 0xff96: "left", 0xff97: "up", 0xff98: "right", 0xff99: "down",
	0xff9a: "pageup", 0xff9b: "pagedown", 0xff9c: "end", 0xff9e: "insert", 0xff9f: "delete",
}

// keyvalRune returns the character of a keyval, or 0 for none: Latin-1's and Unicode's keyvals hold theirs, and GDK knows the ones of the older sets, such as Cyrillic's.
func keyvalRune(keyval uint32) rune {
	switch {
	case keyval < 0x100:
		return rune(keyval)
	case keyval&0xff000000 == gdkUnicode:
		return rune(keyval &^ gdkUnicode)
	case gdkKeyvalToUnicode == nil:
		return 0
	}
	return rune(gdkKeyvalToUnicode(keyval))
}

// pressName names the key at keycode, whose press gave keyval with state: by the character the keyboard layout types there without modifiers, or by the keyval, as if on a US keyboard, where the layout does not say, as for a test host's key.
func (w *window) pressName(keycode, keyval, state uint32) string {
	if state&gdkShift != 0 && keyvalRune(keyval) > ' ' {
		if plain, ok := unshiftedKeyval(w, keycode, keyval, state); ok {
			if name := keyName(plain, false); name != "" {
				return name
			}
		}
	}
	return keyName(keyval, state&gdkShift != 0)
}

// keyName names a keyval as core.NormalizeKey does, or "" for a key it
// has no name for.
func keyName(keyval uint32, shifted bool) string {
	switch {
	case keyval == gdkBackspace:
		return "backspace"
	case keyval == gdkTab || keyval == gdkISOLeftTab:
		return "tab"
	case keyval == gdkReturn || keyval == gdkKPEnter:
		return "enter"
	case keyval == gdkEscape:
		return "escape"
	case keyval == gdkSpace:
		return "space"
	case keyval == gdkDelete:
		return "delete"
	case keyval == gdkInsert:
		return "insert"
	case keyval == gdkPrint:
		return "printscreen"
	case keyval == gdkMenuKey:
		return "contextmenu"
	case keyval == gdkHome:
		return "home"
	case keyval == gdkEnd:
		return "end"
	case keyval == gdkPageUp:
		return "pageup"
	case keyval == gdkPageDown:
		return "pagedown"
	case keyval == gdkLeft:
		return "left"
	case keyval == gdkUp:
		return "up"
	case keyval == gdkRight:
		return "right"
	case keyval == gdkDown:
		return "down"
	case keyval >= gdkF1 && keyval <= gdkF35:
		return "f" + itoa(int(keyval-gdkF1)+1)
	case keyval >= gdkKP0 && keyval <= gdkKP9:
		return itoa(int(keyval - gdkKP0))
	case keypadNames[keyval] != "":
		return keypadNames[keyval]
	case keyval >= 0xfe00 && keyval <= 0xffff:
		// Function and modifier keys, whose keyvals are no characters.
		return ""
	}
	r := keyvalRune(keyval)
	if unicode.IsPrint(r) && r != ' ' {
		if shifted {
			r = unshifted(r)
		}
		return string(unicode.ToLower(r))
	}
	return ""
}

// unshifted maps a shifted punctuation character back to the key that
// types it. GTK no longer exposes the keyboard layout's unshifted keys.
func unshifted(r rune) rune {
	if u := strings.IndexRune("~!@#$%^&*()_+{}|:\"<>?", r); u >= 0 {
		return []rune("`1234567890-=[]\\;',./")[u]
	}
	return r
}

// itoa is strconv.Itoa without the import at every call site.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [4]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// lookupMenuShortcut finds the application menu item bound to key on this
// window or, when this window is one the app opened without a menu of its own
// binding key, on its opener (the app's primary surface).
func (w *window) lookupMenuShortcut(key string) (ref menuRef, owner *window, ok bool) {
	if ref, ok := w.chrome.keys[key]; ok {
		return ref, w, true
	}
	if !w.embedded && w.opener != nil && !w.opener.closing.Load() {
		if ref, ok := w.opener.chrome.keys[key]; ok {
			return ref, w.opener, true
		}
	}
	return menuRef{}, nil, false
}

// menuShortcut runs the menu item bound to key, if any.
func (w *window) menuShortcut(key string) bool {
	ref, owner, ok := w.lookupMenuShortcut(key)
	if !ok || (ref.notInText || ref.role.EditsText()) && (w.focus != nil || w.focusedWeb() != nil) {
		return false
	}
	return w.menuChosenFor(ref, owner)
}

// menuChosen runs an application menu item's role, or reports its ID. An editing role goes to the focused field, the focused page or the text selection first, and reports its ID only when none of them takes it.
func (w *window) menuChosen(ref menuRef) bool {
	return w.menuChosenFor(ref, w)
}

func (w *window) menuChosenFor(ref menuRef, owner *window) bool {
	if menutext.IsEditingRole(ref.role) && w.menuEdit(ref.role, ref.id != 0) {
		return true
	}
	if ref.id != 0 {
		if owner == nil {
			owner = w
		}
		if owner.engine != nil {
			owner.engine.Dispatch(driver.Event{Kind: driver.EventMenu, Count: ref.id})
			return true
		}
	}
	switch ref.role {
	case driver.MenuClose:
		w.requestClose()
	case driver.MenuQuit:
		w.requestQuit()
	case driver.MenuMinimize:
		w.minimize()
	case driver.MenuZoom:
		w.toggleMaximize()
	case driver.MenuToggleFullScreen:
		if !w.canGoFullScreen() {
			return false
		}
		w.toggleFullScreen()
	case driver.MenuUndo, driver.MenuRedo, driver.MenuCut, driver.MenuCopy, driver.MenuPaste, driver.MenuPasteAndMatchStyle, driver.MenuDelete, driver.MenuSelectAll:
		// Nothing took the edit; the item still takes its key, as it does with an editor.
	case driver.MenuStartSpeaking:
		w.speakMenu(true)
	case driver.MenuStopSpeaking:
		w.speakMenu(false)
	default:
		return false
	}
	return true
}

// menuEdit carries out an editing role in the focused field, else the focused page, else, for an item with no OnSelect of its own (fallback), with the app's key binding for its shortcut, else on the text selection (Copy and Select All), reporting whether one of them took it.
func (w *window) menuEdit(role driver.MenuRole, fallback bool) bool {
	if w.focus != nil {
		if role == driver.MenuSelectAll && w.focus.textView == 0 {
			gtkEditableSelectRegion(w.focus.entry, 0, -1)
			return true
		}
		action := map[driver.MenuRole]string{
			driver.MenuUndo: "text.undo", driver.MenuRedo: "text.redo",
			driver.MenuCut: "clipboard.cut", driver.MenuCopy: "clipboard.copy",
			driver.MenuPaste: "clipboard.paste", driver.MenuPasteAndMatchStyle: "clipboard.paste",
			driver.MenuDelete: "selection.delete", driver.MenuSelectAll: "selection.select-all",
		}[role]
		gtkWidgetActivateAction(editorWidget(w.focus), cstr(action), 0)
		return true
	}
	if wh := webViews.Load(); wh != nil && wh.edit(w, role) {
		return true
	}
	if !fallback {
		if id, ok := w.editBinding(role); ok {
			if id != 0 && w.engine != nil {
				w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: id})
			}
			return true
		}
	}
	return w.selectionEdit(role)
}

// GDK's event types and modifier bits the shield reads.
const (
	gdkMotionNotify  = 1
	gdkButtonPress   = 2
	gdkButtonRelease = 3
	gdkKeyPress      = 4
	gdkScrollEvent   = 15
	gdkGrabBroken    = 16
	gdkTouchBegin    = 17
	gdkTouchpadHold  = 28
	gdkScrollSmooth  = 4

	gdkTouchpadPhaseBegin  = 0
	gdkTouchpadPhaseEnd    = 2
	gdkTouchpadPhaseCancel = 3

	scrollBothAxes       = 3 // GTK_EVENT_CONTROLLER_SCROLL_BOTH_AXES
	scrollKinetic        = 8 // GTK_EVENT_CONTROLLER_SCROLL_KINETIC
	gdkScrollUnitSurface = 1
	gdkButtonsMask       = 1<<8 | 1<<9 | 1<<10
	gdkButton1           = 1 << 8
	gdkButton2           = 1 << 9
	gdkButton3           = 1 << 10
)

// shieldCallback keeps from a hosted control (a page, a video's
// controls) the events GTK would give it where the app does not show it,
// as NSH's shields_page does: GTK picks widgets by their allocations and
// knows nothing of rounded clips, so a control a scroll view or a
// rounded parent cuts off would take clicks, hovers and wheels outside
// what is drawn of it. The view actually under the pointer gets them.
func shieldCallback(controller, event, data uintptr) int32 {
	fromPopup := overlayPopups[data] != nil
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return 0
	}
	if w.ignoreTestGDKEvent(event) {
		return 1
	}
	w.currentEvent = event
	defer func() { w.currentEvent = 0 }()
	return boolInt(w.shieldEvent(event, fromPopup))
}

func (w *window) shield(event uintptr) bool {
	return w.shieldEvent(event, false)
}

func (w *window) shieldEvent(event uintptr, fromPopup bool) bool {
	typ := gdkEventGetEventType(event)
	w.pressing = entryPress{}
	if typ == gdkGrabBroken {
		w.selectUp()
		return false
	}
	if typ == gdkTouchBegin {
		w.pressing.button = 1
		w.engine.InputModality(driver.ModalityPointer)
		w.shieldScroll.reset()
		return false
	}
	if typ == gdkButtonPress {
		w.pressing = entryPress{gdkButtonEventGetButton(event), gdkEventGetModifierState(event)&gdkShift != 0}
		w.shieldScroll.reset()
	}
	if typ == gdkButtonPress || typ == gdkMotionNotify {
		if dev := gdkEventGetDevice(event); dev != 0 && !isTouch(dev) {
			w.lastPointerDevice = dev
		}
	}
	if typ != gdkMotionNotify && typ != gdkButtonPress && typ != gdkButtonRelease && typ != gdkScrollEvent && typ != gdkTouchpadHold {
		return false
	}
	at, popupEv, ok := w.eventPointSource(event)
	if !ok {
		if typ == gdkButtonPress {
			w.engine.InputModality(driver.ModalityPointer)
		}
		return false
	}
	if !fromPopup && popupEv {
		// The popover has its own capture shield; skip w.surface's copy so
		// popup events are not handled twice.
		return false
	}
	fromPopup = fromPopup || popupEv
	if typ == gdkMotionNotify || typ == gdkButtonPress || typ == gdkButtonRelease {
		w.noteDevice(event, at)
	}
	if !fromPopup && typ == gdkButtonPress && !w.shielding &&
		w.beginWindowResize(gdkButtonEventGetButton(event), gdkEventGetDevice(event), at) {
		w.chrome.altAlone = false
		w.hideMenuBar()
		w.lastPointer, w.pressConsumed, w.pressedDown, w.pressFrom, w.panning, w.windowMove = at, true, false, nil, nil, nil
		return true
	}
	if !fromPopup && !w.shielding && w.captionPointer(typ, at, gdkButtonEventButton(event, typ)) {
		if typ == gdkButtonPress {
			w.chrome.altAlone = false
			w.hideMenuBar()
		}
		return true
	}
	if typ == gdkButtonPress {
		w.engine.InputModality(driver.ModalityPointer)
	}
	// Report mouse button downs and ups for all five buttons directly from GDK button events so simultaneous multi-button holds are not dropped by GtkGestureSingle.
	if (typ == gdkButtonPress || typ == gdkButtonRelease) && !isTouch(gdkEventGetDevice(event)) {
		// The primary button as a touch is no mouse button, as a touchscreen's press is none (mouseastouch.go).
		number := gdkButtonEventGetButton(event)
		btn := gtkMouseButton(number)
		if aux := auxButton(btn, number); aux != driver.MouseButtonNone {
			if typ == gdkButtonPress {
				if fromPopup {
					w.aux.CancelButton(aux, number)
				} else {
					w.pressAux(aux, number, at)
				}
			} else {
				defer w.releaseAux(aux, number, at, modifiers(gdkEventGetModifierState(event)))
			}
		}
		if btn != driver.MouseButtonNone && !w.leftAsTouch(btn) {
			mods := modifiers(gdkEventGetModifierState(event))
			if typ == gdkButtonPress {
				native := false
				var picked uintptr
				if !fromPopup {
					picked = gtkWidgetPick(w.surface, float64(at.X), float64(at.Y), gtkPickDefault)
					native = w.nativeAt(picked)
					if native && w.hostsControls() {
						if cv := w.controlAt(picked); cv != nil {
							if root := w.view(w.root); root != nil && hit(root, at, func(*view) bool { return true }) != cv {
								native = false // clipped native control is shielded
							}
						}
					}
					if !native && w.grabCursorWidget == 0 && picked != 0 && picked != w.surface {
						w.setGrabCursorWidget(picked)
					}
					native = native && !w.entryCovered(picked, at)
				}
				absorbed := native
				if !absorbed && btn == driver.MouseButtonLeft {
					if root := w.view(w.root); root != nil {
						if bar, _ := barAt(root, at); bar != nil {
							absorbed = true
						}
					}
				}
				if !absorbed {
					w.mouseButtonDown(btn, at, mods)
				}
			} else {
				if w.grabCursorWidget != 0 {
					rem := gdkEventGetModifierState(event) & gdkButtonsMask
					if gdkBtn := gdkButtonEventGetButton(event); gdkBtn >= 1 && gdkBtn <= 5 {
						rem &^= 1 << (7 + gdkBtn)
					}
					if rem == 0 {
						w.clearGrabCursorWidget()
					}
				}
				w.mouseButtonUp(btn, at, mods)
			}
		}
	}
	if typ == gdkButtonPress && !fromPopup && gdkButtonEventGetButton(event) == 3 && !isTouch(gdkEventGetDevice(event)) &&
		w.inputMenuAt(at, modifiers(gdkEventGetModifierState(event)), driver.PointerMouse) {
		// An input that asks for its menu takes the click from GtkText's and GtkTextView's own.
		return true
	}
	if w.shielding {
		// The press went to the app; its moves and release follow.
		switch typ {
		case gdkButtonRelease:
			w.shielding = false
			w.pointerUp(at)
			return true
		case gdkMotionNotify:
			w.movePointer(at, gdkEventGetModifierState(event))
			return true
		}
	}
	if typ == gdkButtonRelease || typ == gdkMotionNotify && gdkEventGetModifierState(event)&gdkButtonsMask != 0 {
		return false // drags that began in the control stay with it
	}
	shielded := false
	if !fromPopup && w.hostsControls() {
		if v := w.controlAt(gtkWidgetPick(w.surface, float64(at.X), float64(at.Y), gtkPickDefault)); v != nil {
			if root := w.view(w.root); root == nil || hit(root, at, func(*view) bool { return true }) != v {
				shielded = true
			}
		}
	}
	if !shielded && !fromPopup && typ == gdkButtonPress && len(w.entries) > 0 {
		shielded = w.entryCovered(gtkWidgetPick(w.surface, float64(at.X), float64(at.Y), gtkPickDefault), at)
	}
	switch typ {
	case gdkTouchpadHold:
		if !shielded && !w.shieldScroll.active {
			return false
		}
		phase := gdkTouchpadEventGetGesturePhase(event)
		if !shielded {
			if phase == gdkTouchpadPhaseBegin {
				w.shieldScroll.reset()
			}
			return false
		}
		w.shieldTouchpadHold(phase, gdkEventGetTime(event), time.Now())
		return true
	case gdkScrollEvent:
		if !shielded && !w.shieldScroll.active {
			return false
		}
		dir := gdkScrollEventGetDirection(event)
		var dx, dy float64
		switch dir {
		case gdkScrollSmooth:
			gdkScrollEventGetDeltas(event, &dx, &dy)
		case 0:
			dy = -1
		case 1:
			dy = 1
		case 2:
			dx = -1
		case 3:
			dx = 1
		}
		isStop := dir == gdkScrollSmooth && gdkScrollEventIsStop(event) != 0
		points := gdkScrollEventGetUnit != nil && gdkScrollEventGetUnit(event) == gdkScrollUnitSurface
		evMS := gdkEventGetTime(event)
		now := time.Now()
		if !shielded {
			if !w.shieldScroll.latched(evMS, now, false, isStop) || (!isStop && (dir != gdkScrollSmooth || !points)) {
				w.shieldScroll.reset()
				return false
			}
		}
		w.shieldScrollEvent(gdkEventGetModifierState(event), at, dx, dy, dir == gdkScrollSmooth, points, isStop, evMS, now)
		return true
	}
	if !shielded {
		return false
	}
	switch typ {
	case gdkMotionNotify:
		w.movePointer(at, gdkEventGetModifierState(event))
	case gdkButtonPress:
		w.shielding = true
		w.pointerDown(at, gdkButtonEventGetButton(event), gdkEventGetDevice(event), gdkEventGetModifierState(event), 1)
	}
	return true
}

// shieldTouchpadHold handles a GDK_TOUCHPAD_HOLD event intercepted by
// the shield: fingers landing stop any active glide and seed the
// shielded scroll tracker; lifting them without scrolling resets it.
func (w *window) shieldTouchpadHold(phase int32, evMS uint32, now time.Time) {
	switch phase {
	case gdkTouchpadPhaseBegin:
		w.wheelBegin()
		w.shieldScroll.hold(evMS, now)
	case gdkTouchpadPhaseEnd, gdkTouchpadPhaseCancel:
		if !w.shieldScroll.moved {
			w.shieldScroll.reset()
			w.wheelEnd()
		}
	}
}

// shieldScrollEvent handles a GDK_SCROLL event intercepted by the
// shield: smooth surface-unit events accumulate release velocity and
// glide (or end OnWheel) when their stop event arrives, matching the
// surface's GtkEventControllerScroll.
func (w *window) shieldScrollEvent(state uint32, at driver.Point, dx, dy float64, smooth, points, isStop bool, evMS uint32, now time.Time) {
	w.lastPointer = at
	if state&gdkControl != 0 {
		w.shieldScroll.reset()
		if !isStop || dx != 0 || dy != 0 {
			w.wheelEventKnown(state, at, dx, dy, points, gdkScrollEventGetUnit != nil)
		}
		return
	}
	if !smooth {
		w.shieldScroll.reset()
		w.wheelEventKnown(state, at, dx, dy, points, gdkScrollEventGetUnit != nil)
		return
	}
	if isStop {
		if points && (dx != 0 || dy != 0) {
			if w.shieldScroll.delta(evMS, now, dx, dy) {
				w.wheelBegin()
			}
			w.wheelEventKnown(state, at, dx, dy, true, gdkScrollEventGetUnit != nil)
		}
		w.wheelEnd()
		if vx, vy, ok := w.shieldScroll.stop(evMS, now); ok {
			w.wheelDecelerate(state, vx, vy, true)
		}
		return
	}
	if !points {
		w.shieldScroll.reset()
		w.wheelEventKnown(state, at, dx, dy, false, gdkScrollEventGetUnit != nil)
		return
	}
	if w.shieldScroll.delta(evMS, now, dx, dy) {
		w.wheelBegin()
	}
	w.wheelEventKnown(state, at, dx, dy, true, gdkScrollEventGetUnit != nil)
}

// eventPoint returns where event happened in the surface's points.
func (w *window) eventPoint(event uintptr) (driver.Point, bool) {
	at, _, ok := w.eventPointSource(event)
	return at, ok
}

// eventPointSource returns where event happened in the surface's points and
// whether it originated on an overlay popup surface.
func (w *window) eventPointSource(event uintptr) (driver.Point, bool, bool) {
	if at, ok := w.popupAt(event); ok {
		return at, true, true
	}
	var x, y float64
	if gdkEventGetPosition(event, &x, &y) == 0 {
		return driver.Point{}, false, false
	}
	native := gtkWidgetGetNative(w.surface)
	if native == 0 {
		return driver.Point{}, false, false
	}
	var sx, sy float64
	gtkNativeGetSurfaceTransform(native, &sx, &sy)
	var out graphenePoint
	if gtkWidgetComputePoint(native, w.surface, &graphenePoint{float32(x - sx), float32(y - sy)}, &out) == 0 {
		return driver.Point{}, false, false
	}
	return driver.Point{X: driver.Points(out.x), Y: driver.Points(out.y)}, false, true
}

// gdkPosition converts surface point at to the native GdkSurface's coordinates, the reverse of eventPointSource: they start outside the window, at the shadow GTK draws around it.
func (w *window) gdkPosition(at driver.Point) (x, y float64) {
	native := gtkWidgetGetNative(w.surface)
	var out graphenePoint
	if native == 0 || gtkWidgetComputePoint(w.surface, native, &graphenePoint{float32(at.X), float32(at.Y)}, &out) == 0 {
		return float64(at.X), float64(at.Y)
	}
	gtkNativeGetSurfaceTransform(native, &x, &y)
	return x + float64(out.x), y + float64(out.y)
}
