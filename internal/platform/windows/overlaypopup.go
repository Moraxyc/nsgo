//go:build windows

package windows

// Anchored overlays shown past the edges of their window
// (driver.ViewProps.BeyondWindow), each in a popup window of its own, as
// the system's menus reach past theirs (NSH's popup.rs).
//
//   - Room: as the window shows, moves, or changes display, scale or work
//     area (once a drag or a resize by hand settles), the engine hears the
//     work area of its display in the root view's coordinates
//     (EventOverlayArea). The core places the root view's anchored overlays
//     there and marks them BeyondWindow, the one thing this file goes by.
//   - Where they are: such an overlay's view stays where the core put it, a
//     child of the root view at its frame in the root view's coordinates,
//     so its focus, keys and hit testing are the window's as before. Only
//     its drawing moves: the window's pass leaves it out (measure and
//     painter.draw), and a borderless WS_POPUP window owned by the window
//     draws it whole through a see-through DirectComposition swap chain
//     after each of the window's frames, covering what it draws (its frame,
//     shadows and outline) with room for motion, and following it as it
//     moves or grows.
//   - Input: the popup never activates (WS_EX_NOACTIVATE, MA_NOACTIVATE):
//     the window keeps the keyboard. Over the overlay's frame its mouse,
//     touch and pen input is the window's at the same point of the root
//     view (popupProc hands it to wndProc); around it, over its shadow and
//     the room for motion, WM_NCHITTEST returns HTTRANSPARENT for same-thread
//     windows, and passAround toggles WS_EX_LAYERED | WS_EX_TRANSPARENT only
//     while the cursor is over another thread's window so DWM keeps
//     independent flip while using the popup inside the app. A press on the
//     window's frame, switching to another window, or another app taking the
//     foreground is outside the overlays.

import (
	"math"
	"slices"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	// popupMotionRoom is room a popup keeps around what its overlay draws,
	// in points, so a few frames of motion fit without moving it each frame.
	popupMotionRoom = 12
	// popupShrink is how many times larger than what its overlay draws a
	// popup gets before it shrinks to it again: an exit animation that grew
	// it ended.
	popupShrink = 4
	// popupTimer follows the pointer over popups (passAround), every
	// passMillis.
	popupTimer = 6

	wsExNoRedirectionBitmap = 0x00200000
	htTransparent           = ^uintptr(0) // HTTRANSPARENT (-1)
	wmNCDestroy             = 0x0082
	wmNCRButtonDown         = 0x00A4
	wmNCMButtonDown         = 0x00A7
	wmNCXButtonDown         = 0x00AB
	wmExitSizeMove          = 0x0232
	swShowNoActivate        = 4
)

var (
	popupClass     *uint16
	popupWindows   = map[uintptr]*overlayPopup{}
	mapWindowPoint = user32.NewProc("MapWindowPoints")
)

// overlayPopup is an overlay shown past its window, and its popup window.
type overlayPopup struct {
	w    *window
	v    *view
	hwnd uintptr
	// device, target and visual show swap, see-through where the overlay
	// draws nothing.
	device, target, visual *comObject
	swap                   *swapChain
	// rect is the popup's rectangle on the screen, in pixels.
	rect  rect
	shown bool
	// pressed says a mouse button went down in the popup and has not come
	// up.
	pressed bool
	// backdrop draws the system's blur under the overlay's material views
	// (hostbackdrop.go), made with the first; noBackdrop says it could not
	// be.
	backdrop   *hostBackdrop
	noBackdrop bool
}

// syncPopups runs after each batch and as the window moves or changes
// display: the root view hears the work area of its display, the overlays
// marked past the window get a popup, those no longer marked lose theirs,
// and each popup goes over what its overlay draws.
func (w *window) syncPopups() {
	if !w.sizeMoving {
		w.tellOverlayArea()
	}
	root := w.view(w.root)
	shown := w.showsPopups()
	changed := false
	for _, p := range slices.Clone(w.overlayPopups) {
		if !shown || p.v.deleted || p.v.parent != root || !showsBeyond(p.v) {
			p.close()
			changed = true
		}
	}
	if shown && root != nil {
		for _, v := range root.children {
			if v != nil && showsBeyond(v) && w.popupOf(v) == nil {
				if p := w.openPopup(v); p != nil {
					changed = true
				}
			}
		}
	}
	for _, p := range w.overlayPopups {
		p.follow()
	}
	if changed {
		// The window drew them before, or draws them again.
		w.redrawAll()
		w.followPopupPointer()
	}
}

// showsBeyond reports whether the core placed v for a popup of its own.
func showsBeyond(v *view) bool { return v.viewProps().BeyondWindow && !v.viewStyle().Hidden }

// showsPopups reports whether the window shows its overlays past it: a
// shown window or panel of its own.
func (w *window) showsPopups() bool {
	if w.hwnd == 0 || w.embedded || w.destroying || w.kind == driver.SurfaceTrayIcon {
		return false
	}
	visible, _, _ := isWindowVisible.Call(w.hwnd)
	iconic, _, _ := isIconic.Call(w.hwnd)
	return visible != 0 && iconic == 0
}

// popupOf returns the popup showing overlay v, nil while it shows in the
// window.
func (w *window) popupOf(v *view) *overlayPopup {
	for _, p := range w.overlayPopups {
		if p.v == v {
			return p
		}
	}
	return nil
}

// isOwnPopup reports whether hwnd is one of w's own overlay popup windows.
func (w *window) isOwnPopup(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	for _, p := range w.overlayPopups {
		if p.hwnd == hwnd {
			return true
		}
	}
	return false
}

// inPopup reports whether v is drawn by a popup rather than its window: an
// overlay shown past it, or a view in one.
func (w *window) inPopup(v *view) bool {
	if len(w.overlayPopups) == 0 {
		return false
	}
	for ; v != nil; v = v.parent {
		if v.viewProps().BeyondWindow && w.popupOf(v) != nil {
			return true
		}
	}
	return false
}

// tellOverlayArea gives the root view the work area of the window's
// display, in its coordinates, or none while it does not show.
func (w *window) tellOverlayArea() {
	if w.engine == nil {
		return
	}
	var area driver.Bounds
	ok := false
	if w.showsPopups() {
		monitor, _, _ := monitorFromWindow.Call(w.hwnd, 2) // MONITOR_DEFAULTTONEAREST
		info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if r, _, _ := getMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); r != 0 {
			var origin point
			clientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&origin)))
			k := 1 / w.scale
			work := info.Work
			area = driver.Bounds{
				Origin: driver.Point{X: driver.Points(float64(work.Left-origin.X) * k), Y: driver.Points(float64(work.Top-origin.Y) * k)},
				Size:   driver.Size{Width: driver.Points(float64(work.Right-work.Left) * k), Height: driver.Points(float64(work.Bottom-work.Top) * k)},
			}
			ok = true
		}
	}
	if ok == w.overlayAreaSent && area == w.overlayArea {
		return
	}
	w.overlayArea, w.overlayAreaSent = area, ok
	ev := driver.Event{Kind: driver.EventOverlayArea}
	if ok {
		ev.Index, ev.Point, ev.Size = driver.OverlayArea, area.Origin, area.Size
	}
	w.engine.Dispatch(ev)
}

// openPopup makes the popup window of overlay v, hidden until its first
// frame (paintPopups), owned by the window so it stays above it.
func (w *window) openPopup(v *view) *overlayPopup {
	instance, _, _ := getModuleHandleW.Call(0)
	if popupClass == nil {
		popupClass = wide("NsgoOverlayPopup")
		cursor, _, _ := loadCursorW.Call(0, idcArrow)
		wc := wndClassEx{WndProc: syscall.NewCallback(popupProc), Instance: instance, Cursor: cursor, ClassName: popupClass}
		wc.Size = uint32(unsafe.Sizeof(wc))
		registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	}
	p := &overlayPopup{w: w, v: v}
	p.rect = p.needed()
	// Not layered: only while passing the pointer over its shadow to another
	// thread's window (passAround), so DWM does not drop independent flip
	// when a GPU view presents.
	ex := uintptr(wsExNoActivate | wsExToolWindow | wsExNoRedirectionBitmap)
	hwnd, _, _ := createWindowExW.Call(ex, uintptr(unsafe.Pointer(popupClass)), 0, wsPopup,
		uintptr(p.rect.Left), uintptr(p.rect.Top), uintptr(p.rect.Right-p.rect.Left), uintptr(p.rect.Bottom-p.rect.Top),
		w.hwnd, 0, instance, 0)
	if hwnd == 0 {
		return nil
	}
	p.hwnd = hwnd
	if err := p.compose(); err != nil {
		destroyWindow.Call(hwnd)
		return nil
	}
	popupWindows[hwnd] = p
	w.overlayPopups = append(w.overlayPopups, p)
	return p
}

// compose shows the popup's content through DirectComposition, so it is
// see-through where the overlay draws nothing.
func (p *overlayPopup) compose() error {
	if err := dcompositionCreateDevice2.Find(); err != nil {
		return err
	}
	if hr, _, _ := dcompositionCreateDevice2.Call(0, uintptr(unsafe.Pointer(&iidDCompDesktopDevice)),
		uintptr(unsafe.Pointer(&p.device))); failed(hr) || p.device == nil {
		return hresultError("DirectComposition could not start", hr)
	}
	if hr := p.device.call(dcompCreateTargetForHwnd, p.hwnd, 1, uintptr(unsafe.Pointer(&p.target))); failed(hr) {
		releaseAll(&p.device)
		return hresultError("no composition target for an overlay's window", hr)
	}
	if hr := p.device.call(dcompCreateVisual, uintptr(unsafe.Pointer(&p.visual))); failed(hr) {
		releaseAll(&p.target, &p.device)
		return hresultError("no composition visual", hr)
	}
	p.target.call(dcompTargetSetRoot, p.visual.ptr())
	return nil
}

// close takes p's popup window away; the window draws its overlay again
// while it stays in its tree.
func (p *overlayPopup) close() {
	w := p.w
	w.overlayPopups = slices.DeleteFunc(w.overlayPopups, func(q *overlayPopup) bool { return q == p })
	delete(popupWindows, p.hwnd)
	if p.backdrop != nil {
		p.backdrop.release()
		p.backdrop = nil
	}
	if p.swap != nil {
		p.swap.release()
		p.swap = nil
	}
	releaseAll(&p.visual, &p.target, &p.device)
	destroyWindow.Call(p.hwnd)
	if len(w.overlayPopups) == 0 {
		killTimer.Call(w.hwnd, popupTimer)
	}
}

// closePopups closes the window's popups as it goes.
func (w *window) closePopups() {
	for _, p := range slices.Clone(w.overlayPopups) {
		p.close()
	}
}

// drawnExtent is what v and its shown views draw, in v's points: their
// boxes, out by their shadows and outlines.
func drawnExtent(w *window, v *view) rectF {
	s := w.styleOf(v)
	size := frameOf(v).Size
	r := viewExtent(v, s, rectF{0, 0, float32(size.Width), float32(size.Height)})
	if s.Clip {
		return r
	}
	for _, c := range v.children {
		if c == nil || c.viewStyle().Hidden {
			continue
		}
		f := frameOf(c)
		e := drawnExtent(w, c)
		dx, dy := float32(f.Origin.X-v.offset.X), float32(f.Origin.Y-v.offset.Y)
		r = union(r, rectF{e.left + dx, e.top + dy, e.right + dx, e.bottom + dy})
	}
	return r
}

// needed is the screen rectangle, in pixels, of what p's overlay draws now,
// with room for motion.
func (p *overlayPopup) needed() rect {
	w := p.w
	var origin point
	clientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&origin)))
	f := frameOf(p.v)
	e := drawnExtent(w, p.v)
	k := float32(w.scale)
	room := float32(popupMotionRoom)
	x, y := float32(f.Origin.X), float32(f.Origin.Y)
	return rect{
		Left:   origin.X + int32(math.Floor(float64((x+e.left-room)*k))),
		Top:    origin.Y + int32(math.Floor(float64((y+e.top-room)*k))),
		Right:  origin.X + int32(math.Ceil(float64((x+e.right+room)*k))),
		Bottom: origin.Y + int32(math.Ceil(float64((y+e.bottom+room)*k))),
	}
}

// follow moves and sizes p to cover what its overlay draws now, when its
// rectangle no longer does or is much larger than it.
func (p *overlayPopup) follow() {
	need := p.needed()
	cur := p.rect
	area := func(r rect) int64 { return int64(max(r.Right-r.Left, 1)) * int64(max(r.Bottom-r.Top, 1)) }
	inside := cur.Left <= need.Left && cur.Top <= need.Top && cur.Right >= need.Right && cur.Bottom >= need.Bottom
	if inside && area(cur) <= area(need)*popupShrink {
		return
	}
	p.rect = need
	setWindowPos.Call(p.hwnd, 0, uintptr(need.Left), uintptr(need.Top), uintptr(need.Right-need.Left),
		uintptr(need.Bottom-need.Top), swpNoActivate|swpNoZOrder|swpNoOwnerZOrder)
}

// deviceLost drops p's swap chain and detaches it from its DirectComposition
// visual before the Direct3D device is released.
func (p *overlayPopup) deviceLost() {
	if p.visual != nil {
		p.visual.call(visualSetContent, 0)
	}
	if p.device != nil {
		p.device.call(dcompCommit)
	}
	if p.swap != nil {
		p.swap.release()
		p.swap = nil
	}
}

// paintPopups draws each popup whole, following what its overlay draws
// now, after the window's frame, and shows those drawn for the first time.
func (w *window) paintPopups() {
	if len(w.overlayPopups) == 0 {
		return
	}
	g, err := devices()
	if err != nil {
		return
	}
	gen := gfxGeneration
	for _, p := range slices.Clone(w.overlayPopups) {
		if p.v.deleted {
			continue
		}
		p.follow()
		if !p.draw(g) {
			if gfxGeneration != gen {
				return
			}
			continue
		}
		if !p.shown {
			p.shown = true
			showWindow.Call(p.hwnd, swShowNoActivate)
			w.followPopupPointer()
		}
	}
}

// draw draws p's overlay and its subtree into its swap chain and presents
// it, reporting whether it did.
func (p *overlayPopup) draw(g *gfx) bool {
	w := p.w
	width, height := uint32(max(p.rect.Right-p.rect.Left, 1)), uint32(max(p.rect.Bottom-p.rect.Top, 1))
	if p.swap != nil && p.swap.stale() {
		p.deviceLost()
	}
	if p.swap == nil {
		s, err := newSwapChain(g, p.hwnd, width, height, true)
		if err != nil {
			p.handleDrawFailure(errHR(err), false)
			return false
		}
		p.swap = s
		p.visual.call(visualSetContent, s.swap.ptr())
		p.device.call(dcompCommit)
	}
	if err := p.swap.resize(width, height); err != nil {
		p.handleDrawFailure(errHR(err), true)
		return false
	}
	scale := float32(w.scale)
	target, err := p.swap.targetBitmap(g, scale)
	if err != nil {
		p.handleDrawFailure(errHR(err), isDeviceLostErr(err))
		return false
	}
	var origin point
	clientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&origin)))
	// Where the overlay's frame starts in the popup, in points.
	f := frameOf(p.v)
	x := f.Origin.X - driver.Points(float64(p.rect.Left-origin.X)/w.scale)
	y := f.Origin.Y - driver.Points(float64(p.rect.Top-origin.Y)/w.scale)
	dc := g.dc
	dc.call(dcSetTarget, target.ptr())
	dc.callF(rtSetDpi, 0b11, f32(96*scale), f32(96*scale))
	dc.call(rtBeginDraw)
	pt := newPainter(w, g)
	pt.popup = p.v
	var materials []backdropPlacement
	if !p.noBackdrop && w.env.PopupMaterials {
		pt.backdrops = &materials
	} else if p.backdrop != nil {
		p.backdrop.release()
		p.backdrop = nil
	}
	pt.targetWidth, pt.targetHeight, pt.targetAlpha = p.swap.width, p.swap.height, true
	pt.setTransform(identity)
	clear := colorF{}
	dc.call(rtClear, uintptr(unsafe.Pointer(&clear)))
	pt.pushClipRect(rectF{0, 0, float32(p.swap.width) / scale, float32(p.swap.height) / scale}) // for clipBounds
	pt.draw(p.v, identity, x, y)
	pt.release()
	hr := dc.call(rtEndDraw, 0, 0)
	dc.call(dcSetTarget, 0)
	if failed(hr) {
		p.handleDrawFailure(uint32(hr), isDeviceLostHR(hr))
		return false
	}
	if hr := p.swap.present(nil, true, driver.GPUPresentVSync); failed(hr) {
		p.handleDrawFailure(uint32(hr), isDeviceLostHR(hr))
		return false
	}
	p.placeBackdrop(materials, float32(width), float32(height))
	return true
}

func (p *overlayPopup) handleDrawFailure(hr uint32, dropSwap bool) {
	if dropSwap {
		p.deviceLost()
	}
	switch classifySwapHR(uintptr(hr)) {
	case swapFailureDeviceLost:
		p.w.lostHR(hr)
	case swapFailureTransient:
		p.w.scheduleSwapRetry()
	}
}

// placeBackdrop shows the system's blur where the frame drew material
// views, making the popup's host backdrop with the first.
func (p *overlayPopup) placeBackdrop(at []backdropPlacement, width, height float32) {
	if p.backdrop == nil {
		if len(at) == 0 || p.noBackdrop {
			return
		}
		if p.backdrop = newHostBackdrop(p.hwnd); p.backdrop == nil {
			p.noBackdrop = true
			return
		}
	}
	p.backdrop.place(at, width, height)
}

// takesPointer reports whether p takes the pointer at screen pixel at: over
// its overlay's frame, unless the overlay lets it through there, as a
// tooltip does. Elsewhere, its shadow and the room for motion, it lets the
// pointer through.
func (p *overlayPopup) takesPointer(at point) bool {
	w := p.w
	var origin point
	clientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&origin)))
	pt := w.point(at.X-origin.X, at.Y-origin.Y)
	f := frameOf(p.v)
	if !f.Contains(pt) {
		return false
	}
	switch p.v.viewProps().PointerEvents {
	case driver.PointerEventsNone:
		return false
	case driver.PointerEventsBoxNone:
		hit := pick(w.view(w.root), pt)
		for v := hit; v != nil; v = v.parent {
			if v == p.v {
				return hit != p.v
			}
		}
		return false
	}
	return true
}

// followPopupPointer follows the pointer over the window's popups while
// they show (passAround).
func (w *window) followPopupPointer() {
	if len(w.overlayPopups) == 0 {
		killTimer.Call(w.hwnd, popupTimer)
		return
	}
	setTimer.Call(w.hwnd, popupTimer, passMillis, 0)
	w.passAround()
}

// passAround has each popup take the pointer only over its overlay's frame:
// WM_NCHITTEST's HTTRANSPARENT passes presses on its shadow to windows of this
// thread, and setPopupCrossing makes the popup WS_EX_LAYERED | WS_EX_TRANSPARENT
// only while the cursor is over a non-interactive area above another thread's
// window. A held button keeps what each does, so a press stays with the window
// it went to.
func (w *window) passAround() {
	if mouseButtonDown() {
		return
	}
	var at point
	if r, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&at))); r == 0 {
		return
	}
	for _, p := range w.overlayPopups {
		ex, _, _ := getWindowLongPtrW.Call(p.hwnd, gwlExStyle)
		passing := ex&wsExTransparent != 0
		takes := p.takesPointer(at)
		setPopupCrossing(p.hwnd, !takes && popupOverOtherThread(p.hwnd, at))
		if passing && takes {
			// It passed the pointer until now: forward the move that brought
			// the pointer back onto the overlay.
			client := at
			screenToClient.Call(p.hwnd, uintptr(unsafe.Pointer(&client)))
			lp := uintptr(uint16(int16(client.X))) | uintptr(uint16(int16(client.Y)))<<16
			popupProc(p.hwnd, wmMouseMove, 0, lp)
		}
	}
}

// popupOverOtherThread reports whether screen pixel at lies inside popup hwnd
// with a window belonging to another thread under it there — one its
// HTTRANSPARENT cannot pass the pointer to.
func popupOverOtherThread(hwnd uintptr, at point) bool {
	var r rect
	if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false
	}
	if at.X < r.Left || at.Y < r.Top || at.X >= r.Right || at.Y >= r.Bottom {
		return false
	}
	below, _, _ := windowFromPoint.Call(uintptr(uint64(uint32(at.X)) | uint64(uint32(at.Y))<<32))
	if below == 0 || below == hwnd {
		return false
	}
	tid, _, _ := getWindowThreadProcessID.Call(below, 0)
	return tid != 0 && uint32(tid) != currentThreadIDFn()
}

// setPopupCrossing makes popup hwnd layered and click-through
// (WS_EX_LAYERED | WS_EX_TRANSPARENT) while passing the pointer to another
// thread's window, or a plain non-layered window again otherwise.
func setPopupCrossing(hwnd uintptr, crossing bool) {
	const bits = wsExLayered | wsExTransparent
	ex, _, _ := getWindowLongPtrW.Call(hwnd, gwlExStyle)
	var next uintptr
	if crossing {
		next = ex | bits
	} else {
		next = ex &^ bits
	}
	if next == ex {
		return
	}
	setWindowLongPtrW.Call(hwnd, gwlExStyle, next)
	if crossing {
		// A layered window shows nothing until it is given an opacity.
		setLayeredWindowAttributes.Call(hwnd, 0, 255, lwaAlpha)
	}
}

// pressBeyond reports a press beyond the window's client area and its
// popups, in another window or app, as outside each overlay that
// watches presses.
func (w *window) pressBeyond() {
	if len(w.overlayPopups) == 0 || w.engine == nil {
		return
	}
	far := driver.Point{X: -1e6, Y: -1e6}
	for _, v := range w.views {
		if v != nil && v.events.Has(driver.EventPressOutside) {
			w.engine.Dispatch(driver.Event{Kind: driver.EventPressOutside, ID: v.id, Point: far})
		}
	}
}

// overPopup reports whether the pointer is over one of the window's popups
// now, which takes it there.
func (w *window) overPopup() bool {
	if len(w.overlayPopups) == 0 {
		return false
	}
	var at point
	if r, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&at))); r == 0 {
		return false
	}
	under, _, _ := windowFromPoint.Call(uintptr(uint64(uint32(at.X)) | uint64(uint32(at.Y))<<32))
	p := popupWindows[under]
	return p != nil && p.w == w
}

// popupMessage follows what the window's message changes of its popups:
// a press on its frame is outside its overlays, and as it moves, shows,
// hides or changes display they follow it, once the message is handled
// and a drag by hand settles.
func (w *window) popupMessage(message uint32, wParam, lParam uintptr) {
	switch message {
	case wmNCLButtonDown, wmNCRButtonDown, wmNCMButtonDown, wmNCXButtonDown, wmNCLButtonDblClk:
		if message == wmNCXButtonDown && wParam>>16&0xffff != xButtonForward {
			return // DefWindowProc makes it a back, which closes a layer itself.
		}
		at := point{int32(int16(lParam & 0xffff)), int32(int16(lParam >> 16 & 0xffff))}
		screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&at)))
		w.pressOutside(at.X, at.Y)
	case wmExitSizeMove:
		w.sizeMoving = false
		w.post(w.syncPopups)
	case wmWindowPosChanged, wmDPIChanged, wmDisplayChange, wmSettingChange:
		if !w.embedded && w.engine != nil {
			w.post(w.syncPopups)
		}
	}
}

// popupProc is the popup windows' procedure: their mouse, touch and pen
// input is their window's, at the same point of its root view.
func popupProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	p := popupWindows[hwnd]
	if p == nil || p.w.hwnd == 0 {
		r, _, _ := defWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
		return r
	}
	w := p.w
	// mapped is lParam's client point taken into the window's client area.
	mapped := func() uintptr {
		at := point{int32(int16(lParam)), int32(int16(lParam >> 16))}
		mapWindowPoint.Call(hwnd, w.hwnd, uintptr(unsafe.Pointer(&at)), 1)
		return uintptr(uint16(int16(at.X))) | uintptr(uint16(int16(at.Y)))<<16
	}
	switch message {
	case wmMouseActivate:
		return maNoActivate
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmNCHitTest:
		at := point{int32(int16(lParam)), int32(int16(lParam >> 16))}
		if p.takesPointer(at) {
			return htClientArea
		}
		return htTransparent
	case wmMouseMove:
		// The popup hears the pointer leave, not the window: the window's
		// own tracking would end the hover at once.
		t := trackMouse{Flags: tmeLeave, Track: hwnd}
		t.Size = uint32(unsafe.Sizeof(t))
		trackMouseEvent.Call(uintptr(unsafe.Pointer(&t)))
		tracking := w.tracking
		w.tracking = true
		r := wndProc(w.hwnd, message, wParam, mapped())
		w.tracking = tracking && w.tracking
		return r
	case wmLButtonDown, wmRButtonDown, wmMButtonDown, wmXButtonDown, wmLButtonDblClk:
		p.pressed = true
		// Before the window hears the press, which would capture the mouse itself (captureButtons).
		if c, _, _ := getCapture.Call(); c == 0 {
			setCapture.Call(hwnd)
		}
		return wndProc(w.hwnd, message, wParam, mapped())
	case wmLButtonUp, wmRButtonUp, wmMButtonUp, wmXButtonUp:
		r := wndProc(w.hwnd, message, wParam, mapped())
		if wParam&anyMouseButton == 0 {
			p.pressed = false
			if c, _, _ := getCapture.Call(); c == hwnd {
				releaseCapture.Call()
			}
		}
		return r
	case wmCaptureChanged:
		p.pressed = false
		return 0
	case wmMouseLeave:
		// Gone to the window or another of its popups, whose moves tell the
		// views from now on, or past them all: the hover ends.
		var at point
		getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
		under, _, _ := windowFromPoint.Call(uintptr(uint64(uint32(at.X)) | uint64(uint32(at.Y))<<32))
		if under == hwnd || under == w.hwnd {
			return 0
		}
		if q := popupWindows[under]; q != nil && q.w == w {
			return 0
		}
		return wndProc(w.hwnd, wmMouseLeave, 0, 0)
	case wmSetCursor:
		if lParam&0xffff == htClientArea {
			return wndProc(w.hwnd, message, w.hwnd, lParam)
		}
	case wmMouseWheel, wmMouseHWheel, wmPointerDown, wmPointerUpdate, wmPointerUp, wmPointerLeave, wmPointerCaptureChanged:
		// On the screen: the window's, as its own.
		return wndProc(w.hwnd, message, wParam, lParam)
	case wmNCDestroy:
		delete(popupWindows, hwnd)
	}
	r, _, _ := defWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}
