//go:build windows

package windows

// The pointer on hosted content, as NSH's input.rs gives it to hosted
// items: the window finds the innermost view under the pointer, the one
// drawn on top there, and when it is a composed web view, the page takes
// the pointer as it comes (every button, the moves and the release while
// one is held, the wheel unless the page does not scroll); when it is a
// video's control bar, the bar takes presses and drags. Everything else
// goes on as before: presses and gestures for the engine.

import (
	"runtime"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/hover"
)

var (
	getMessageTime  = user32.NewProc("GetMessageTime")
	getCursorPos    = user32.NewProc("GetCursorPos")
	windowFromPoint = user32.NewProc("WindowFromPoint")
	getCapture      = user32.NewProc("GetCapture")
)

const (
	wmSetCursor    = 0x0020
	wmRButtonUp    = 0x0205
	wmMButtonDown  = 0x0207
	wmMButtonUp    = 0x0208
	wmXButtonDown  = 0x020B
	wmXButtonUp    = 0x020C
	wmMouseLeave   = 0x02A3
	htClientArea   = 1
	xButtonForward = 2
)

// pick returns the innermost view at p, in the coordinates of v's
// parent's content, that the pointer reaches there; nil when it reaches
// none.
func pick(v *view, p driver.Point) *view {
	return hit(v, p, func(*view) bool { return true })
}

// pickAt returns the view under client pixel x, y.
func (w *window) pickAt(x, y int32) *view {
	root := w.view(w.root)
	if root == nil {
		return nil
	}
	return pick(root, w.point(x, y))
}

// webAt returns the composed web view under client pixel x, y, and the
// point in its pixels.
func (w *window) webAt(x, y int32) (*webView, int32, int32) {
	v := w.pickAt(x, y)
	if v == nil || v.web == nil || !v.web.composed() || v.web.at == nil {
		return nil, 0, 0
	}
	px, py := v.web.local(x, y)
	return v.web, px, py
}

// local maps client pixel x, y to the page's pixels, where the last frame
// put it.
func (wv *webView) local(x, y int32) (int32, int32) {
	if wv.at == nil {
		return x, y
	}
	lx, ly := wv.at.m.invert().apply(float64(x), float64(y))
	return int32(lx + 0.5), int32(ly + 0.5)
}

// clientSize returns the client area's size in window points, as the
// frame's draws measure it.
func (w *window) clientSize() driver.Size {
	var client rect
	getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
	scale := w.scale
	if scale <= 0 {
		scale = 1
	}
	return driver.Size{Width: driver.Points(float64(client.Right) / scale),
		Height: driver.Points(float64(client.Bottom) / scale)}
}

// barAt returns the video whose control bar is under client pixel x, y,
// the point in its view's points, and the bar area's width and height in
// those points. A fullscreen video owns the whole window: its bar is
// drawn over everything at the window's own size, so the point and size
// are the window's and every press lands on it — the page below takes
// nothing while the video is fullscreen.
func (w *window) barAt(x, y int32) (*video, float32, float32, float32, float32) {
	if vd := w.fullscreenVideo; vd != nil {
		at, size := w.point(x, y), w.clientSize()
		return vd, float32(at.X), float32(at.Y), float32(size.Width), float32(size.Height)
	}
	v := w.pickAt(x, y)
	if v == nil || v.video == nil {
		return nil, 0, 0, 0, 0
	}
	at := v.surfacePoint(w.point(x, y))
	lx, ly := float32(at.X), float32(at.Y)
	if !v.video.barAt(lx, ly, float32(v.frame.Size.Width), float32(v.frame.Size.Height)) {
		return nil, 0, 0, 0, 0
	}
	return v.video, lx, ly, float32(v.frame.Size.Width), float32(v.frame.Size.Height)
}

// mouseButton returns the button of a mouse button message, 0 left, 1
// right, 2 middle, 3 back and 4 forward, and whether it went down.
func mouseButton(message uint32, wParam uintptr) (button int, down, ok bool) {
	switch message {
	case wmLButtonDown, wmLButtonUp:
		return 0, message == wmLButtonDown, true
	case wmRButtonDown, wmRButtonUp:
		return 1, message == wmRButtonDown, true
	case wmMButtonDown, wmMButtonUp:
		return 2, message == wmMButtonDown, true
	case wmXButtonDown, wmXButtonUp:
		button = 3
		if wParam>>16&0xffff == xButtonForward {
			button = 4
		}
		return button, message == wmXButtonDown, true
	}
	return 0, false, false
}

// hostedMouse gives a mouse message to the page or the control bar under
// it, or holding it, and reports whether one took it.
func (w *window) hostedMouse(message uint32, wParam, lParam uintptr) bool {
	wh := webViews.Load()
	vh := videos.Load()
	if wh == nil && vh == nil {
		return false
	}
	x, y := int32(int16(lParam&0xffff)), int32(int16(lParam>>16&0xffff))
	tm, _, _ := getMessageTime.Call()
	if message == wmMouseMove {
		if wh != nil && wh.rawMove(w, x, y, uint32(tm)) {
			return true
		}
		if vh != nil && vh.drag(w, x, y) {
			return true
		}
		if wh != nil {
			wh.hoverMove(w, x, y, uint32(tm))
		}
		return false
	}
	button, down, ok := mouseButton(message, wParam)
	if !ok {
		return false
	}
	if wh != nil && wh.rawButton(w, button, down, x, y, uint32(tm)) {
		return true
	}
	if vh != nil && vh.heldButton(w, button, down) {
		return true
	}
	if !down {
		return false
	}
	if wh != nil && wh.pressAt(w, button, x, y, uint32(tm)) {
		return true
	}
	// A press on the window's own content takes the keyboard from a page.
	if wh != nil {
		wh.blurFocused(w)
	}
	if button == 0 && vh != nil && vh.pressAt(w, x, y) {
		w.pressOutside(x, y)
		return true
	}
	return false
}

// pointerScreenPosition keeps scripted test input separate from the real
// cursor. The recorded screen point stays still between scripted moves.
func (w *window) pointerScreenPosition() (point, bool) {
	if w.kind == driver.SurfacePanel && w.opts.test != nil {
		return w.testPanelPointer, w.testPanelPointerSet
	}
	var at point
	ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
	return at, ok != 0
}

func windowAtScreenPoint(at point) uintptr {
	// WindowFromPoint takes POINT by value, in two stack slots on 386
	// and one register on the 64-bit targets.
	if runtime.GOARCH == "386" {
		hwnd, _, _ := windowFromPoint.Call(uintptr(at.X), uintptr(at.Y))
		return hwnd
	}
	hwnd, _, _ := windowFromPoint.Call(uintptr(uint64(uint32(at.X)) | uint64(uint32(at.Y))<<32))
	return hwnd
}

// repickPanelHover tracks the view that moved under a still pointer.
// Only hover state follows the frame; this sends no mouse move or drag.
func (w *window) repickPanelHover() {
	if w.engine == nil || w.hwnd == 0 || w.pointerTaken() {
		return
	}
	at, hit := w.panelHoverPoint()
	if hit != htClient && hit != htCaption {
		if w.pointerIn {
			w.mouseLeft()
		}
		return
	}
	switch {
	case w.opts.test != nil:
		w.pointer, w.pointerIn = w.point(at.X, at.Y), true
		w.hoverViews()
	case hit == htCaption:
		// A client leave armed over a drag area would come at once; the non-client one comes when the pointer leaves it.
		w.trackNonClientLeave()
		w.pointer, w.pointerIn = w.point(at.X, at.Y), true
		w.hoverViews()
	default:
		w.pointerMoved(at.X, at.Y)
	}
	w.hoverBars(w.pointer)
}

// pointerTaken reports whether something other than the views takes the pointer's moves, as the client's moves are taken: a locked pointer, a popup menu's loop, an alert, a code scanner or a fullscreen video.
func (w *window) pointerTaken() bool {
	return lockedPointer.owner == w || w.popupTracking || w.alert != nil || w.scanner != nil || w.fullscreenVideo != nil
}

// panelHoverPoint reports the client pixel under the pointer and what Windows calls it there: htClient, htCaption over a drag area of a window that is not embedded, or 0 when the window does not hold the pointer.
func (w *window) panelHoverPoint() (point, uintptr) {
	if w.pointerMode == driver.WindowPointerNone || !w.panelFrameVisible() {
		return point{}, 0
	}
	at, ok := w.pointerScreenPosition()
	if !ok {
		return point{}, 0
	}
	client := at
	var bounds rect
	if ok, _, _ := screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&client))); ok == 0 {
		return point{}, 0
	}
	if ok, _, _ := getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 ||
		client.X < bounds.Left || client.X >= bounds.Right || client.Y < bounds.Top || client.Y >= bounds.Bottom {
		return point{}, 0
	}
	if w.canPassUnpainted() {
		// The pass-through timer may still describe the previous frame.
		w.passPointer(!w.paintedAt(w.point(client.X, client.Y)))
	}
	ex, _, _ := getWindowLongPtrW.Call(w.hwnd, gwlExStyle)
	if ex&(wsExLayered|wsExTransparent) == wsExLayered|wsExTransparent {
		return point{}, 0
	}
	if w.opts.test == nil {
		capture, _, _ := getCapture.Call()
		if capture != 0 && capture != w.hwnd || windowAtScreenPoint(at) != w.hwnd {
			return point{}, 0
		}
	}
	// A window drag area is non-client to Windows even inside client pixels, but its views are under the pointer all the same (#4978). An embedded window leaves the hit test to Windows, which calls all its pixels client.
	if w.embedded {
		return client, htClient
	}
	return client, w.ncHitTest(screenParam(at))
}

func screenParam(at point) uintptr {
	return uintptr(uint32(uint16(at.X)) | uint32(uint16(at.Y))<<16)
}

// dragAreaAt reports the client pixel of screen point at when a view that
// drags the window lies there: Windows calls it the caption and sends its
// moves as non-client ones, yet its views follow hovers as any others.
func (w *window) dragAreaAt(at point) (point, bool) {
	client := at
	var bounds rect
	if ok, _, _ := screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&client))); ok == 0 {
		return point{}, false
	}
	if ok, _, _ := getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 ||
		client.X < bounds.Left || client.X >= bounds.Right || client.Y < bounds.Top || client.Y >= bounds.Bottom {
		return point{}, false
	}
	return client, w.ncHitTest(screenParam(at)) == htCaption
}

// pointerOnDragArea reports whether the pointer, which a leave message
// says left the client or the non-client area, rests on a drag area.
func (w *window) pointerOnDragArea() bool {
	at, ok := w.pointerScreenPosition()
	if !ok || w.opts.test == nil && windowAtScreenPoint(at) != w.hwnd {
		return false
	}
	_, ok = w.dragAreaAt(at)
	return ok
}

// ncPointer follows the pointer over a drag area, which Windows reports
// in non-client messages, so the hover the client's moves gave stays
// (#4978).
func (w *window) ncPointer(message uint32, wParam, lParam uintptr) {
	switch message {
	case wmNCMouseMove:
		if w.pointerTaken() {
			return
		}
		if wParam == htCaption {
			at := point{int32(int16(lParam & 0xffff)), int32(int16(lParam >> 16 & 0xffff))}
			if client, ok := w.dragAreaAt(at); ok {
				w.pointer, w.pointerIn = w.point(client.X, client.Y), true
				w.hoverViews()
				w.mouseMoved()
				w.hoverBars(w.pointer)
				return
			}
		}
		if w.pointerIn {
			w.mouseLeft()
		}
	case wmNCMouseLeave:
		// Gone into the client, whose moves follow, or out of the window.
		if w.pointerIn && !w.overClient() {
			w.mouseLeft()
		}
	}
}

// overClient reports whether the pointer is over the window's client
// area or a drag area in it.
func (w *window) overClient() bool {
	at, ok := w.pointerScreenPosition()
	if !ok || w.opts.test == nil && windowAtScreenPoint(at) != w.hwnd {
		return false
	}
	if _, ok := w.dragAreaAt(at); ok {
		return true
	}
	return w.ncHitTest(screenParam(at)) == htClient
}

// mouseLeft follows the mouse out of the client area.
func (w *window) mouseLeft() {
	w.tracking = false
	w.pointerIn = false
	w.leaveCustomCursor()
	w.hoverViews()
	if wh := webViews.Load(); wh != nil {
		wh.mouseLeft(w)
	}
	if w.barDrag == nil {
		w.hoverBars(driver.Point{X: -1, Y: -1})
	}
}

// captureLost lets the page or bar holding the mouse go when another
// window took it.
func (w *window) captureLost(to uintptr) {
	if to == w.hwnd {
		return
	}
	if wh := webViews.Load(); wh != nil {
		wh.captureLost(w)
	}
	if vh := videos.Load(); vh != nil {
		vh.captureLost(w)
	}
}

// hostedWheel gives a wheel turn at client pixel x, y to
// the page under it, reporting whether the page took it.
func (w *window) hostedWheel(x, y int32, delta int16, horizontal bool) bool {
	if wh := webViews.Load(); wh != nil {
		return wh.wheel(w, x, y, delta, horizontal)
	}
	return false
}

// hostedPointer gives a touch or pen contact to the page it went down
// on, reporting whether the page took it; others become mouse messages.
func (w *window) hostedPointer(message uint32, wParam, lParam uintptr) bool {
	if wh := webViews.Load(); wh != nil {
		return wh.pointer(w, message, wParam, lParam)
	}
	return false
}

func (w *window) webPointer(message uint32, wParam, lParam uintptr) bool {
	id := uint32(wParam & 0xffff)
	var kind uint32
	if r, _, _ := getPointerType.Call(uintptr(id), uintptr(unsafe.Pointer(&kind))); r == 0 ||
		kind != ptTouch && kind != ptPen {
		return false
	}
	at := point{int32(int16(lParam & 0xffff)), int32(int16(lParam >> 16 & 0xffff))}
	screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&at)))
	wv := w.touchWebs[id]
	if wv == nil {
		if message != wmPointerDown {
			return false
		}
		if wv, _, _ = w.webAt(at.X, at.Y); wv == nil {
			return false
		}
	}
	px, py := wv.local(at.X, at.Y)
	if !wv.pointer(message, id, kind == ptTouch, px, py) {
		delete(w.touchWebs, id)
		return false
	}
	if message == wmPointerUp || message == wmPointerLeave {
		delete(w.touchWebs, id)
	} else {
		w.touchWebs[id] = wv
	}
	return true
}

// viewCursor shows the cursor the views name under the pointer (cursorAt), and reports whether they name one.
func (w *window) viewCursor() bool {
	var at point
	if r, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&at))); r == 0 {
		return false
	}
	screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&at)))
	c, custom, ok := w.cursorAt(w.point(at.X, at.Y))
	if !ok {
		w.leaveCustomCursor()
		return false
	}
	if custom != nil {
		if load, ok := winCustomCursor.Get(); ok {
			if h := load(w, custom); h != 0 {
				w.shownCustomCursor = h
				setCursor.Call(h)
				return true
			}
		}
		c = custom.EffectiveFallback(c)
	}
	w.leaveCustomCursor()
	if c == driver.CursorAuto {
		return false
	}
	setCursor.Call(systemCursor(c))
	return true
}

// cursorAt returns the cursor the views name at p, a point of the client area: the nearest view's from the one under p up, a text's span under p ahead of the text's own, or the I-beam over a selectable text's glyphs; false where none names one.
func (w *window) cursorAt(p driver.Point) (driver.Cursor, *driver.CustomCursor, bool) {
	if w.fullscreenVideo != nil {
		return driver.CursorAuto, nil, false
	}
	// A scroll bar is window chrome: dragging its thumb shows an arrow
	// wherever the pointer goes.
	if w.barDrag != nil {
		return driver.CursorDefault, nil, true
	}
	root := w.view(w.root)
	if root == nil {
		return driver.CursorAuto, nil, false
	}
	// Over a visible scroll bar thumb, show the arrow cursor whatever the
	// content's cursor is, while leaving the track outside the thumb to the
	// content.
	if w.onBarThumb(root, p) {
		return driver.CursorDefault, nil, true
	}
	top := pick(root, p)
	for v := top; v != nil; v = v.parent {
		idx := -1
		if l, ok := textOf(v); ok {
			if _, shown := w.surfaceBounds(v); shown {
				local := v.surfacePoint(p)
				idx = l.indexAt(float32(local.X-v.content.Origin.X), float32(local.Y-v.content.Origin.Y))
				if c, ok := driver.SpanCursor(v.spans, idx); ok {
					return c, nil, true
				}
			}
		}
		if v.viewStyle().CursorImage != nil {
			return v.viewStyle().Cursor, v.viewStyle().CursorImage, true
		}
		if c := v.viewStyle().Cursor; c != driver.CursorAuto {
			return c, nil, true
		}
		presses := v.events.Has(driver.EventPress) || v.events.Has(driver.EventLongPress) || v.events.Has(driver.EventPressDown)
		if v == top && idx >= 0 && v.selects() && !(presses && driver.PressesAt(v.spans, idx)) {
			return driver.CursorText, nil, true
		}
	}
	return driver.CursorAuto, nil, false
}

// onBarThumb reports whether p (client area) lies over a visible scroll bar
// thumb that a press would grab.
func (w *window) onBarThumb(root *view, p driver.Point) bool {
	v, local := barAt(root, p)
	if v == nil || !w.showsBar(v) {
		return false
	}
	if in := v.field; in != nil {
		box := in.paddingBox()
		local.X -= driver.Points(box.left)
		local.Y -= driver.Points(box.top)
	}
	return v.bar().OnIndicatorThumb(local, 4)
}

// refreshCursor shows the cursor under a still pointer again, as WM_SETCURSOR would, once a batch changed what is under it; not while a button is held, as a drag keeps its cursor.
func (w *window) refreshCursor() {
	if w.barDrag != nil {
		w.leaveCustomCursor()
		arrow, _, _ := loadCursorW.Call(0, idcArrow)
		setCursor.Call(arrow)
		return
	}
	if !w.pointerIn || hover.Pressed(uint32(w.held), mouseButtons) != driver.MouseButtonNone {
		return
	}
	if w.fullscreenVideo != nil || !w.contentCursor() {
		w.leaveCustomCursor()
		arrow, _, _ := loadCursorW.Call(0, idcArrow)
		setCursor.Call(arrow)
	}
}

// contentCursor shows the cursor of what is under the pointer in the client area: a hosted web view's, a field's or the views'. It reports whether one names a cursor.
func (w *window) contentCursor() bool {
	if w.hostedCursor() || w.fieldCursor() {
		w.leaveCustomCursor()
		return true
	}
	return w.viewCursor()
}

// systemCursor loads and keeps the Windows cursor of c; 0 hides the
// pointer.
var cursors systemCursorCache

func loadSystemCursor(id uintptr) uintptr {
	h, _, _ := loadCursorW.Call(0, id)
	return h
}

func systemCursor(c driver.Cursor) uintptr {
	return cursors.get(c, loadSystemCursor)
}

// hostedCursor sets the cursor of a hosted web view under the pointer.
// It reports whether it set one.
func (w *window) hostedCursor() bool {
	if webViews.Load() == nil {
		return false
	}
	var at point
	getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
	screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&at)))
	return w.hostedCursorAt(at.X, at.Y)
}

func (w *window) hostedCursorAt(x, y int32) bool {
	if w.fullscreenVideo != nil {
		return false
	}
	wh := webViews.Load()
	if wh == nil {
		return false
	}
	return wh.cursor(w, x, y)
}

// forget drops what the window's pointer holds of wv, which closes.
func (w *window) forget(wv *webView) {
	if w.rawWeb == wv {
		w.rawWeb = nil
		releaseCapture.Call()
	}
	if w.hoverWeb == wv {
		w.hoverWeb = nil
	}
	for id, t := range w.touchWebs {
		if t == wv {
			delete(w.touchWebs, id)
		}
	}
}
