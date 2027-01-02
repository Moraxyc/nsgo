package core

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	// ErrFullScreenNotAllowed reports that the platform or browser refused a full-screen request, such as without user activation or inside an iframe without allow="fullscreen". It is the core's part of desktop.ErrFullScreenNotAllowed.
	ErrFullScreenNotAllowed = errors.New("full screen: not allowed")
	// ErrFullScreenUnsupported reports that full screen is unavailable on this platform or browser. It wraps errors.ErrUnsupported. It is the core's part of desktop.ErrFullScreenUnsupported.
	ErrFullScreenUnsupported = fmt.Errorf("full screen: %w", errors.ErrUnsupported)
	// ErrDragUnsupported reports that explicit desktop drag sessions are unavailable on this platform or surface. It wraps errors.ErrUnsupported. It is the core's part of desktop.ErrDragUnsupported.
	ErrDragUnsupported = fmt.Errorf("drag session: %w", errors.ErrUnsupported)
	// ErrDragInvalid reports invalid DragOptions passed to desktop.StartDrag (such as an empty Type). It is the core's part of desktop.ErrDragInvalid.
	ErrDragInvalid = errors.New("drag session: invalid options")
)

type screenErrorHandler struct {
	owner *Scope
	fn    func(error)
}

func screenRequestError(kind int, detail string, notAllowed, unsupported error) error {
	switch kind {
	case driver.ScreenErrorNotAllowed:
		if detail == "" {
			detail = notAllowed.Error()
		}
		return &Error{Code: CodeDenied, Message: detail, Err: notAllowed}
	case driver.ScreenErrorUnsupported:
		if detail == "" {
			detail = unsupported.Error()
		}
		return &Error{Code: CodeUnavailable, Message: detail, Err: unsupported}
	default:
		if detail == "" {
			detail = "request failed"
		}
		return errors.New(detail)
	}
}

// Desktop windows with the platform's native chrome and their menus: the
// core's part of package desktop, which apps use. Platforms without
// desktop windows ignore all of it.

func (cx *Scope) window(c driver.WindowCommand) {
	if t := cx.tree(); t != nil {
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemWindow, Payload: &c})
		t.changed = true
	}
}

// emitWindowBackground sends WindowSetBackground when the color along the top of the window's content changed, which a default title bar blends with. Platforms without desktop windows ignore it.
func (t *Tree) emitWindowBackground() {
	if c := t.view.topBackground(); c != t.topBackground {
		t.topBackground = c
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemWindow, Payload: &driver.WindowCommand{Action: driver.WindowSetBackground, Color: c}})
	}
}

// topBackground returns the opaque color that n, as the platform was last sent it, shows along its whole top edge: its own background when that is a solid opaque color, else that of the topmost child that spans the edge (skipping hoisted overlays and modals, and transparent pass-through siblings), or 0 when none does or something between, such as an opacity, a transform, a gradient or a material, changes what shows.
func (n *node) topBackground() Color {
	c, _ := n.topBackgroundAt(64)
	return c
}

// topBackgroundAt walks n's top edge up to depth levels deep, returning the opaque color showing along n's whole top edge and whether n covers or alters that edge so siblings behind n cannot show cleanly through.
func (n *node) topBackgroundAt(depth int) (Color, bool) {
	if depth <= 0 {
		return 0, true
	}
	vs := n.sent.viewStyle
	if vs.Hidden || vs.Opacity <= 0 {
		return 0, false
	}
	width := n.sent.frame.Size.Width
	if width <= 0 || n.sent.frame.Size.Height <= 0 {
		return 0, false
	}
	if vs.Opacity < 1 || vs.Transform != (driver.Transform{}) || vs.Material != 0 || vs.Glass != 0 ||
		vs.Effects != nil && (len(vs.Effects.Gradients) > 0 || len(vs.Effects.Filters) > 0 || len(vs.Effects.BackdropFilters) > 0) {
		return 0, true
	}
	if vs.Background&0xff == 0xff {
		return vs.Background, true
	}
	for _, c := range slices.Backward(n.sent.children) {
		if c.deleted || c.sent.viewStyle.Hidden {
			continue
		}
		if c.hoist != nil && (c.hoist.overlay != nil || c.hoist.modal != nil) {
			continue
		}
		f := c.sent.frame
		if f.Origin.X <= 0 && f.Origin.Y <= 0 && f.Origin.X+f.Size.Width >= width && f.Origin.Y+f.Size.Height > 0 {
			if col, stops := c.topBackgroundAt(depth - 1); stops {
				return col, true
			}
		}
	}
	if vs.Background&0xff != 0 {
		return 0, true
	}
	if n.kind != driver.KindView && n.kind != driver.KindScroll && n.kind != driver.KindText {
		return 0, true
	}
	return 0, false
}

// SetTitleBar is the core's part of desktop.SetTitleBar, which apps use.
func (cx *Scope) SetTitleBar(style TitleBarStyle, height Points) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetTitleBar, TitleBar: style, Height: titleBarHeight(height)})
}

// titleBarHeight keeps an app's title bar height within what the platforms center their controls in: 0, the platform's, to 200 points.
func titleBarHeight(height Points) Points { return min(max(height, 0), 200) }

// MinimizeWindow is the core's part of desktop.MinimizeWindow, which apps use.
func (cx *Scope) MinimizeWindow() { cx.window(driver.WindowCommand{Action: driver.WindowMinimize}) }

// ToggleMaximize is the core's part of desktop.ToggleMaximize, which apps use.
func (cx *Scope) ToggleMaximize() {
	cx.window(driver.WindowCommand{Action: driver.WindowToggleMaximize})
}

// SetMaximized is the core's part of desktop.SetMaximized, which apps use.
func (cx *Scope) SetMaximized(on bool) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetMaximized, On: on})
}

// ToggleFullScreen is the core's part of desktop.ToggleFullScreen, which apps use.
func (cx *Scope) ToggleFullScreen() {
	cx.window(driver.WindowCommand{Action: driver.WindowToggleFullScreen})
}

// SetFullScreen is the core's part of desktop.SetFullScreen, which apps use.
func (cx *Scope) SetFullScreen(on bool, displayID ...string) {
	c := driver.WindowCommand{Action: driver.WindowSetFullScreen, On: on}
	if on && len(displayID) != 0 {
		c.DisplayID = displayID[0]
	}
	cx.window(c)
}

// OnFullScreenError is the core's part of desktop.OnFullScreenError, which apps use.
func (cx *Scope) OnFullScreenError(fn func(error)) {
	if fn == nil {
		return
	}
	t := cx.tree()
	owner := cx.current()
	if t == nil || owner.Disposed() {
		return
	}
	h := &screenErrorHandler{owner: owner, fn: fn}
	t.fullScreenErrors = append(t.fullScreenErrors, h)
	owner.addCleanup(func() {
		t.fullScreenErrors = slices.DeleteFunc(t.fullScreenErrors, func(o *screenErrorHandler) bool { return o == h })
	})
}

// CloseWindow is the core's part of desktop.CloseWindow, which apps use.
func (cx *Scope) CloseWindow() {
	if t := cx.tree(); t != nil && t.window != nil && !t.window.closed {
		t.window.closePending = true
	}
	cx.window(driver.WindowCommand{Action: driver.WindowClose})
}

// SetWindowFrame is the core's part of desktop.SetWindowFrame, which apps use.
func (cx *Scope) SetWindowFrame(f WindowFrame) {
	f.Width, f.Height = max(f.Width, 0), max(f.Height, 0)
	if w := cx.CurrentWindow(); w != nil && w.edgeDocked {
		if f.Width == 0 && f.Height == 0 {
			return
		}
		size := cx.Env().Window()
		if f.Width == 0 {
			f.Width = size.Width
		}
		if f.Height == 0 {
			f.Height = size.Height
		}
		cx.window(driver.WindowCommand{Action: driver.WindowFitSize, Frame: WindowFrame{Width: f.Width, Height: f.Height, Animated: f.Animated}})
		return
	} else if w != nil && w.kind == driver.SurfacePanel && f.Move {
		w.anchorBounds, w.placement = Bounds{}, driver.WindowPlaceDefault
	}
	cx.window(driver.WindowCommand{Action: driver.WindowSetFrame, Frame: f})
}

// SetWindowLevel is the core's part of desktop.SetWindowLevel, which apps use.
func (cx *Scope) SetWindowLevel(level WindowLevel) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetLevel, Level: level})
}

// SetWindowWorkspaces is the core's part of desktop.SetWindowWorkspaces, which apps use.
func (cx *Scope) SetWindowWorkspaces(w WindowWorkspaces) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetWorkspaces, Workspaces: w})
}

// SetWindowPointerEvents is the core's part of desktop.SetWindowPointerEvents, which apps use.
func (cx *Scope) SetWindowPointerEvents(p WindowPointerEvents) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetPointerEvents, PointerEvents: cx.windowPointer(p)})
}

// windowPointer is p as code using cx may set it: a window that lets the pointer through to other apps, as an overlay does, takes AccessOverlay, as NSH's windows capability's overlay grants it; without it the window takes the pointer.
func (cx *Scope) windowPointer(p WindowPointerEvents) WindowPointerEvents {
	if p == WindowPointerAuto || p > WindowPointerPainted || cx.denied(serviceOverlay, "pointerEvents") {
		return WindowPointerAuto
	}
	return p
}

// SetWindowConstraints is the core's part of desktop.SetWindowConstraints, which apps use.
func (cx *Scope) SetWindowConstraints(c WindowConstraints) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetConstraints, Constraints: c.Normalized()})
}

// OrderFront is the core's part of desktop.OrderFront, which apps use.
func (cx *Scope) OrderFront() {
	c := driver.WindowCommand{Action: driver.WindowOrderFront}
	if t := cx.tree(); t != nil && t.window != nil && t.window.kind == driver.SurfacePanel {
		c.BlurTray = cx.rt.clickingTray
	}
	cx.window(c)
}

// CursorPoint is the core's part of desktop.CursorPoint, which apps use
// to read the pointer in desktop screen coordinates.
func (cx *Scope) CursorPoint(done func(Point, bool)) {
	if done == nil {
		return
	}
	t := cx.rt.tree
	if t != nil && !t.reported.Simulated && !cx.denied(serviceCursorPoint, "") {
		switch t.reported.OS {
		case OSMacOS, OSWindows, OSLinux:
			t.request(cx, driver.MountItem{Kind: driver.ItemCursorPoint}, func(ev driver.Event) {
				done(ev.Point, ev.Finished)
			})
			return
		}
	}
	done(Point{}, false)
}

// IdleTime is the core's part of desktop.IdleTime, which apps use: it calls done once with the time since the user's last input in any app, false where the platform gives none (CanReadIdleTime) or the current owner's Access refuses AccessIdleTime.
func (cx *Scope) IdleTime(done func(time.Duration, bool)) {
	if done == nil {
		return
	}
	t := cx.rt.tree
	if t != nil && Untracked(cx, cx.Env().canReadIdleTime.Get) && !cx.denied(serviceIdleTime, "") {
		t.request(cx, driver.MountItem{Kind: driver.ItemIdleTime}, func(ev driver.Event) {
			done(max(ev.Duration, 0), ev.Finished)
		})
		return
	}
	done(0, false)
}

// CanReadIdleTime is the core's part of desktop.CanReadIdleTime, which apps use: whether IdleTime answers, read tracked, false where the platform gives no idle time or the current owner's Access refuses AccessIdleTime. Asking logs no refusal.
func (cx *Scope) CanReadIdleTime() bool {
	if cx.gate(serviceIdleTime, "") != nil {
		return false
	}
	return cx.Env().canReadIdleTime.Get()
}

// CanWatchIdle is the core's part of desktop.CanWatchIdle, which apps use: whether the platform gives the idle time or says itself when the user goes idle, read tracked, false where the current owner's Access refuses AccessIdleTime. Asking logs no refusal.
func (cx *Scope) CanWatchIdle() bool {
	if cx.gate(serviceIdleTime, "") != nil {
		return false
	}
	env := cx.Env()
	// Both are read, so that either changing is seen.
	canRead, canWatch := env.canReadIdleTime.Get(), env.canWatchIdle.Get()
	return canRead || canWatch
}

// WatchIdle is the core's part of desktop.WatchIdle, which apps use: changed hears from the platform that the user made no input for threshold, and that they made one again, until stop runs, on any goroutine, or the current owner is disposed. ok is false, and changed never runs, where the platform does not say so itself or the current owner's Access refuses AccessIdleTime.
func (cx *Scope) WatchIdle(threshold time.Duration, changed func(idle bool)) (stop func(), ok bool) {
	owner := cx.current()
	t := cx.rt.tree
	if changed == nil || t == nil || !Untracked(cx, cx.Env().canWatchIdle.Get) || cx.denied(serviceIdleTime, "") {
		return func() {}, false
	}
	t.alertID++
	id := t.alertID
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemWatchIdle, Count: id, On: true, Time: max(threshold, 0)})
	t.changed = true
	if t.idleWatches == nil {
		t.idleWatches = map[uint32]func(bool){}
	}
	t.idleWatches[id] = func(idle bool) { t.within(owner, func() { changed(idle) }) }
	var cl *cleanup
	end := func() {
		if _, on := t.idleWatches[id]; !on {
			return
		}
		delete(t.idleWatches, id)
		cl.remove()
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemWatchIdle, Count: id})
		t.changed = true
	}
	cl = owner.addCleanup(end)
	return func() { owner.Post(end) }, true
}

// idleCrossed hands a crossing the platform reports to the watch it is for.
func (t *Tree) idleCrossed(id uint32, idle bool) {
	if changed := t.idleWatches[id]; changed != nil {
		changed(idle)
	}
}

// PointerEventKind is the core's part of desktop.PointerEventKind: what
// happened to the pointer outside the app's windows.
type PointerEventKind uint8

const (
	// PointerMove is the core's part of desktop.PointerMove.
	PointerMove PointerEventKind = iota + 1
	// PointerDown is the core's part of desktop.PointerDown.
	PointerDown
	// PointerUp is the core's part of desktop.PointerUp.
	PointerUp
	// PointerDrag is the core's part of desktop.PointerDrag.
	PointerDrag
	// PointerScroll is the core's part of desktop.PointerScroll.
	PointerScroll
)

// String names the pointer event kind for logs and diagnostics.
func (k PointerEventKind) String() string {
	return driver.PointerEventKind(k).String()
}

// PointerEvent is the core's part of desktop.PointerEvent: one global pointer
// event observed outside the app's windows. Point is in desktop screen points,
// Delta is the scroll delta for PointerScroll and zero otherwise, and Time is
// monotonic in the platform's event clock.
type PointerEvent struct {
	Kind   PointerEventKind
	Button MouseButton
	Clicks int
	Point  Point
	Delta  Point
	Time   time.Duration
}

func pointerEventFromDriver(ev driver.PointerEvent) PointerEvent {
	return PointerEvent{
		Kind:   PointerEventKind(ev.Kind),
		Button: ev.Button,
		Clicks: ev.Clicks,
		Point:  ev.Point,
		Delta:  ev.Delta,
		Time:   ev.Time,
	}
}

type pointerWatcher struct {
	owner   *Scope
	fn      func(PointerEvent)
	stopped bool
}

// CanWatchPointer is the core's part of desktop.CanWatchPointer, which apps use: whether WatchPointer observes global pointer events across other apps, read tracked, false where the platform does not allow it (such as Wayland, phones and the web) or the current owner's Access refuses AccessWatchPointer. Asking logs no refusal.
func (cx *Scope) CanWatchPointer() bool {
	if cx.gate(serviceWatchPointer, "") != nil {
		return false
	}
	return cx.Env().canWatchPointer.Get()
}

// WatchPointer is the core's part of desktop.WatchPointer, which apps use: fn hears global pointer events outside the app's windows until stop runs or the current owner is disposed. All active observers share one platform hook. Where CanWatchPointer is false or Access refuses AccessWatchPointer, WatchPointer installs no hook and returns a no-op stop function.
func (cx *Scope) WatchPointer(fn func(PointerEvent)) (stop func()) {
	rt := cx.rt
	rt.check()
	if fn == nil || cx.denied(serviceWatchPointer, "") {
		return func() {}
	}
	t := rt.tree
	if t == nil || !Untracked(cx, cx.Env().canWatchPointer.Get) {
		return func() {}
	}
	w := &pointerWatcher{owner: cx.current(), fn: fn}
	rt.pointerWatchers = append(rt.pointerWatchers, w)
	rt.syncPointerWatch()
	remove := func() {
		if w.stopped {
			return
		}
		w.stopped = true
		rt.pointerWatchers = slices.DeleteFunc(rt.pointerWatchers, func(o *pointerWatcher) bool { return o == w })
		if !rt.root.Disposed() {
			rt.syncPointerWatch()
		}
	}
	w.owner.addCleanup(remove)
	return func() {
		rt.check()
		remove()
	}
}

func (rt *runtime) syncPointerWatch() {
	want := len(rt.pointerWatchers) > 0
	if want == rt.pointerWatchOn {
		return
	}
	rt.pointerWatchOn = want
	t := rt.tree
	if t == nil {
		return
	}
	// If an opposite uncommitted toggle is queued in this batch, cancel it instead of sending both.
	if i := slices.IndexFunc(t.commands, func(it driver.MountItem) bool {
		return it.Kind == driver.ItemWatchPointer && it.On != want
	}); i >= 0 {
		t.commands = slices.Delete(t.commands, i, i+1)
		return
	}
	t.commands = slices.DeleteFunc(t.commands, func(it driver.MountItem) bool { return it.Kind == driver.ItemWatchPointer })
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemWatchPointer, On: want})
	t.changed = true
}

// CanUseMouseAsTouch is the core's part of desktop.CanUseMouseAsTouch, which apps use: whether SetMouseAsTouch makes the mouse's primary button a touchscreen's finger here, read tracked.
func (cx *Scope) CanUseMouseAsTouch() bool { return cx.Env().canMouseAsTouch.Get() }

// MouseAsTouch is the core's part of desktop.MouseAsTouch, which apps use: whether SetMouseAsTouch turned the mouse into a touch, read tracked.
func (cx *Scope) MouseAsTouch() bool { return cx.Env().mouseAsTouch.Get() }

// SetMouseAsTouch is the core's part of desktop.SetMouseAsTouch, which apps use: while on, the mouse's primary button is a touchscreen's finger in every window and Env.Pointer reports a coarse pointer, where CanUseMouseAsTouch says the platform can.
func (cx *Scope) SetMouseAsTouch(on bool) {
	e := cx.Env()
	if e.mouseAsTouch.GetUntracked() == on {
		return
	}
	e.mouseAsTouch.Set(on)
	t := cx.rt.tree
	if t == nil || !e.canMouseAsTouch.GetUntracked() {
		return
	}
	t.commands = slices.DeleteFunc(t.commands, func(it driver.MountItem) bool { return it.Kind == driver.ItemMouseAsTouch })
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemMouseAsTouch, On: on})
	t.changed = true
}

func (rt *runtime) pointerEvent(ev PointerEvent) {
	if len(rt.pointerWatchers) == 0 || rt.tree == nil {
		return
	}
	for _, w := range slices.Clone(rt.pointerWatchers) {
		if !w.stopped && !w.owner.Disposed() {
			rt.tree.within(w.owner, func() { w.fn(ev) })
		}
	}
}

// DragSession owns an in-progress desktop value drag started with
// desktop.StartDrag. Its lifecycle is independent of any view: OnEnd fires
// exactly once even if the view or window that started the drag is removed
// during drop. It is the core's part of desktop.DragSession.
type DragSession struct {
	rt         *runtime
	tree       *Tree
	owner      *Scope
	id         DragSessionID
	typ        string
	data       []byte
	value      any
	actions    DragActions
	onEnd      func(DragResult)
	cancelling bool
	ended      bool
}

// ID returns the session's unique in-process identifier.
func (s *DragSession) ID() DragSessionID {
	if s == nil {
		return 0
	}
	return s.id
}

// Cancel cancels the drag session if it is still active. Calling Cancel on a
// nil or already-ended session is a no-op.
func (s *DragSession) Cancel() {
	if s == nil {
		return
	}
	s.rt.check()
	if s.ended || s.cancelling {
		return
	}
	s.cancelling = true
	t := s.tree
	if t == nil || t.closed {
		t = s.rt.tree
	}
	if t != nil && !t.closed {
		t.commands = append(t.commands, driver.MountItem{
			Kind:    driver.ItemCancelDrag,
			Payload: &driver.DragSessionConfig{SessionID: uint64(s.id)},
		})
		t.changed = true
	}
}

// CanStartDrag is the core's part of desktop.CanStartDrag, which apps use:
// whether StartDrag can start an explicit native desktop value drag on cx's
// surface, read tracked.
func (cx *Scope) CanStartDrag() bool {
	t := cx.tree()
	if t == nil || t.closed || (t.rt.windows != nil && t.id == 0) {
		return false
	}
	return cx.Env().CanStartDrag()
}

// StartDrag is the core's part of desktop.StartDrag, which apps use: begins an
// explicit native desktop value drag session on cx's window surface and returns
// the DragSession owning its completion lifecycle.
func (cx *Scope) StartDrag(opts DragOptions) (*DragSession, error) {
	rt := cx.rt
	rt.check()
	if opts.Type == "" {
		return nil, ErrDragInvalid
	}
	t := cx.tree()
	if t == nil || t.closed || (t.rt.windows != nil && t.id == 0) || !Untracked(cx, cx.Env().CanStartDrag) {
		return nil, ErrDragUnsupported
	}
	owner := cx.current()
	img := cloneImageSource(opts.Image)
	if len(img.Data) > 0 {
		img.Data = bytes.Clone(img.Data)
	}
	if img.Pixels != nil {
		b := img.Pixels.Bounds()
		if !b.Empty() {
			cp := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			for y := range b.Dy() {
				srcOff := img.Pixels.PixOffset(b.Min.X, b.Min.Y+y)
				dstOff := cp.PixOffset(0, y)
				copy(cp.Pix[dstOff:dstOff+b.Dx()*4], img.Pixels.Pix[srcOff:srcOff+b.Dx()*4])
			}
			img.Pixels = cp
		} else {
			img.Pixels = nil
		}
	}
	if rt.restricted && owner != nil {
		img = t.pickScale(img)
		t.refuseImageOwner(owner, &img)
	}

	rt.nextDragSession++
	id := DragSessionID(rt.nextDragSession)
	actions := driver.EffectiveDragActions(driver.DragActions(opts.Actions))
	data := bytes.Clone(opts.Data)

	sess := &DragSession{
		rt:      rt,
		tree:    t,
		owner:   owner,
		id:      id,
		typ:     opts.Type,
		data:    data,
		value:   opts.Value,
		actions: DragActions(actions),
		onEnd:   opts.OnEnd,
	}
	if rt.dragSessions == nil {
		rt.dragSessions = make(map[DragSessionID]*DragSession)
	}
	rt.dragSessions[id] = sess

	t.commands = append(t.commands, driver.MountItem{
		Kind: driver.ItemStartDrag,
		Payload: &driver.DragSessionConfig{
			SessionID: uint64(id),
			Type:      opts.Type,
			Data:      data,
			Actions:   actions,
			Image:     img,
			Hotspot:   opts.Hotspot,
		},
	})
	t.changed = true
	return sess, nil
}

func (rt *runtime) dragSessionEnd(end driver.DragSessionEnd) {
	id := DragSessionID(end.SessionID)
	sess := rt.dragSessions[id]
	if sess == nil || sess.ended {
		return
	}
	sess.ended = true
	delete(rt.dragSessions, id)
	if sess.tree != nil && !sess.tree.closed {
		// The native drag took the primary button release; clear held-button
		// state silently without synthesizing OnMouseUp on any view.
		sess.tree.holdMouseButton(driver.MouseButtonLeft, false)
	}
	if sess.onEnd == nil {
		return
	}
	onEnd := sess.onEnd
	sess.onEnd = nil
	res := DragResult{
		Operation: DragOperation(end.Operation),
		Reason:    DragEndReason(end.Reason),
	}
	o := sess.owner
	for o != nil && o.Disposed() {
		o = o.parent
	}
	if o == nil || o.Disposed() {
		o = rt.root
	}
	if o != nil && !o.Disposed() {
		rt.run(o, func() { onEnd(res) })
	}
}

// FrontmostApp is the core's part of desktop.FrontmostApp, which apps use: the application in front, read tracked, zero where the platform does not follow it (CanReadFrontmostApp) or the current owner's Access refuses AccessFrontmostApp.
func (cx *Scope) FrontmostApp() FrontmostAppInfo {
	if cx.denied(serviceFrontmostApp, "") {
		return FrontmostAppInfo{}
	}
	if env := cx.Env(); env.canReadFrontmost.Get() {
		env.resolve(driver.EnvLazyFrontmost)
		return env.frontmost.Get()
	}
	return FrontmostAppInfo{}
}

// CanReadFrontmostApp is the core's part of desktop.CanReadFrontmostApp, which apps use: whether FrontmostApp follows the application in front, read tracked, false where the platform does not or the current owner's Access refuses AccessFrontmostApp. Asking logs no refusal.
func (cx *Scope) CanReadFrontmostApp() bool {
	if cx.gate(serviceFrontmostApp, "") != nil {
		return false
	}
	return cx.Env().canReadFrontmost.Get()
}

// SetMenuBar is the core's part of desktop.SetMenuBar, which apps use.
func (cx *Scope) SetMenuBar(mode MenuBarMode) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetMenuBar, MenuBar: mode})
}

// SetWindowControls is the core's part of desktop.SetWindowControls, which apps use.
func (cx *Scope) SetWindowControls(c WindowControls) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetControls, Controls: c})
}

// SetWindowMaterial is the core's part of desktop.SetWindowMaterial, which apps use.
func (cx *Scope) SetWindowMaterial(m WindowMaterial) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetMaterial, Material: m})
}

// SetWindowTransparent is the core's part of desktop.SetWindowTransparent, which apps use.
func (cx *Scope) SetWindowTransparent(on bool) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetTransparent, On: on})
}

// SetWindowShadow is the core's part of desktop.SetWindowShadow, which apps use.
func (cx *Scope) SetWindowShadow(on bool) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetShadow, On: on})
}

// SetSkipTaskbar is the core's part of desktop.SetSkipTaskbar, which apps use.
func (cx *Scope) SetSkipTaskbar(on bool) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetSkipTaskbar, On: on})
}

// SetWindowExcludedFromCapture is the core's part of desktop.SetWindowExcludedFromCapture, which apps use.
func (cx *Scope) SetWindowExcludedFromCapture(on bool) {
	cx.window(driver.WindowCommand{Action: driver.WindowSetExcludedFromCapture, On: on})
}

// MenuItem is one item of a menu: an action, a submenu when it has
// Items, or a line between groups when Separator. Apps name it
// desktop.MenuItem.
type MenuItem struct {
	Label string
	// Subtitle is an optional second line shown under an action item's Label
	// in the system's secondary text on iOS and macOS 14.4+; ignored on
	// submenus, separators and other targets.
	Subtitle string
	// Icon is an optional icon shown beside the item in native menus on macOS, Windows, Linux, iOS and Android 10 and later.
	Icon MenuIcon
	// Symbol is an optional SF Symbol name shown beside the item in macOS menus and iOS view menus; ignored elsewhere. Takes the place of Icon when both are set; an unknown name falls back to Icon.
	Symbol string
	// Shortcut is in OnKey's form, such as "mod+n".
	Shortcut  string
	Role      MenuRole
	Disabled  bool
	Checkable bool
	Checked   bool
	// Radio makes the item checkable and shows it as one of a group of choices, a radio on Windows and Linux; the app still says which item is Checked.
	Radio bool
	// Destructive marks it as one that deletes, which iOS shows in red.
	Destructive bool
	Separator   bool
	Items       []MenuItem
	// When says whether the shortcut chooses the item while a text input
	// or a web view has the keyboard focus.
	When MenuWhen
	// OnSelect runs when the item is chosen, by a click or its shortcut. An editing Role (MenuUndo through MenuSelectAll, MenuPasteAndMatchStyle and MenuDelete) goes to the focused field or web view first, and Copy and Select All to selected text, so OnSelect runs when none of them takes it: Select All selecting the app's own items, as Finder's does. For every other Role, OnSelect replaces the standard role action, so an item with MenuQuit or MenuMinimize and OnSelect runs the callback without quitting or minimizing.
	OnSelect func()
}

// MenuWhen says when a menu item's shortcut chooses it while a text
// input or a web view has the keyboard focus.
type MenuWhen uint8

const (
	// MenuAlways chooses it there too.
	MenuAlways MenuWhen = iota
	// MenuAuto leaves the input the keys it uses itself (EditsText).
	MenuAuto
	// MenuNotEditing never chooses it there.
	MenuNotEditing
)

type menuAction struct {
	owner *Scope
	fn    func()
}

// SetApplicationMenu is the core's part of desktop.SetApplicationMenu, which apps use.
func (cx *Scope) SetApplicationMenu(items []MenuItem) {
	t := cx.tree()
	if t == nil {
		return
	}
	t.menuGen++
	gen := t.menuGen
	t.menuActions = map[uint32]menuAction{}
	owner := cx.current()
	var entries []driver.MenuEntry
	if items != nil {
		entries = t.menuEntries(items, owner, t.menuActions)
		owner.addCleanup(func() {
			if t.menuGen == gen {
				t.menuActions, t.menu = nil, nil
				t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemMenu})
				t.menuSent()
			}
		})
	}
	// Bindings that yield to the menu (KeyOptions.YieldsToMenu) come and go with its shortcuts.
	t.menu = entries
	t.menuSent()
	// It replaces a menu not sent yet, such as the default one the
	// cleanup of the effect setting it again asked for, which would show
	// for a moment.
	t.commands = slices.DeleteFunc(t.commands, func(it driver.MountItem) bool { return it.Kind == driver.ItemMenu })
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemMenu, Payload: entries})
	t.changed = true
}

// keepShownMenu leaves out of the commit an application menu the
// platform already shows: an effect that sets the menu again for a change
// the menu doesn't show sends the same items under new IDs, which a
// platform would rebuild its menu bar for. The new items' actions take the
// shown items' IDs instead.
func (t *Tree) keepShownMenu() {
	last := -1
	for i, it := range t.commands {
		if it.Kind == driver.ItemMenu {
			last = i
		}
	}
	if last < 0 {
		return
	}
	next := t.commands[last].Menu()
	if t.menuShown != nil && next != nil && t.rt.menuShown == t && t.rt.menuBar == t && sameMenu(t.menuShown, next) {
		actions := make(map[uint32]menuAction, len(t.menuActions))
		moveMenuActions(t.menuShown, next, t.menuActions, actions)
		t.menuActions, t.menu = actions, t.menuShown
		t.commands = slices.DeleteFunc(t.commands, func(it driver.MountItem) bool { return it.Kind == driver.ItemMenu })
		return
	}
	t.menuShown = next
	t.rt.menuShown = t
}

// sameMenu reports whether menus a and b show the same items, whatever
// IDs their actions have.
func sameMenu(a, b []driver.MenuEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := &a[i], &b[i]
		if (x.ID == 0) != (y.ID == 0) || x.Label != y.Label || x.Subtitle != y.Subtitle || x.Symbol != y.Symbol || x.Shortcut != y.Shortcut || x.Role != y.Role ||
			x.Disabled != y.Disabled || x.Destructive != y.Destructive || x.Checkable != y.Checkable || x.Checked != y.Checked || x.Radio != y.Radio ||
			x.Separator != y.Separator || x.NotInText != y.NotInText || !x.Icon.Equal(y.Icon) || !sameMenu(x.Items, y.Items) {
			return false
		}
	}
	return true
}

// moveMenuActions files the actions that from holds under next's IDs in
// to under shown's IDs: shown and next show the same items.
func moveMenuActions(shown, next []driver.MenuEntry, from, to map[uint32]menuAction) {
	for i := range next {
		if id := next[i].ID; id != 0 {
			to[shown[i].ID] = from[id]
		}
		moveMenuActions(shown[i].Items, next[i].Items, from, to)
	}
}

// menuSent follows the application menu the tree sent: bindings that yield to the menu (KeyOptions.YieldsToMenu) come and go with its shortcuts, in every surface on macOS, whose one menu bar shows the menu a surface sent last, and elsewhere for the menu of the app's own surface, which the windows it opened fall back to (menuHasKey).
func (t *Tree) menuSent() {
	t.rt.menuOrder++
	t.menuOrder = t.rt.menuOrder
	t.rt.menuBar = t
	t.keysChanged = true
	t.changed = true
	if t != t.rt.tree && t.root.Env().hostUntracked() != OSMacOS {
		return
	}
	for _, o := range append([]*Tree{t.rt.tree}, t.rt.surfaces...) {
		if o != nil && !o.closed {
			o.keysChanged = true
			o.changed = true
		}
	}
}

// menuClosed restores the last menu sent by a surface that is still open. Closing the current menu owner must also make every tree recompute keys that yield to the menu, as menuSent does.
func (t *Tree) menuClosed() {
	if t.rt.menuBar != t {
		return
	}
	var bar *Tree
	for _, o := range append([]*Tree{t.rt.tree}, t.rt.surfaces...) {
		if o != nil && !o.closed && (bar == nil || o.menuOrder > bar.menuOrder) {
			bar = o
		}
	}
	t.rt.menuBar = bar
	for _, o := range append([]*Tree{t.rt.tree}, t.rt.surfaces...) {
		if o != nil && !o.closed {
			o.keysChanged = true
			o.changed = true
		}
	}
}

// dockMenu is the app icon's menu (SetDockMenu). It belongs to the app rather than a surface, as the platform has one, so it is the one a surface set last, and its tasks, named by their labels, reach it from any surface.
type dockMenu struct {
	tree    *Tree
	gen     uint32
	entries []driver.MenuEntry
	// actions are nil while no menu is set.
	actions map[uint32]menuAction
	// pending are the labels of tasks chosen before the app set a menu, as the one a Windows Jump List started the app with; set is whether it has set one.
	pending []string
	set     bool
}

// SetDockMenu is the core's part of desktop.SetDockMenu, which apps use. The menu belongs to the current owner, and replaces the one any surface set before.
func (cx *Scope) SetDockMenu(items []MenuItem) {
	t := cx.tree()
	if t == nil {
		return
	}
	d := &cx.rt.dock
	// The engine commits the app surface before its windows, regardless of which scope set the menu last. Drop an earlier surface's pending menu before changing ownership, so it cannot mount after the replacement.
	if previous := d.tree; previous != nil && previous != t {
		previous.commands = slices.DeleteFunc(previous.commands, func(it driver.MountItem) bool { return it.Kind == driver.ItemDockMenu })
	}
	d.gen++
	gen := d.gen
	d.tree, d.entries, d.actions = t, nil, nil
	owner := cx.current()
	if items != nil {
		d.set = true
		d.actions = map[uint32]menuAction{}
		d.entries = t.menuEntries(items, owner, d.actions)
		owner.addCleanup(func() {
			if d.gen == gen {
				d.entries, d.actions = nil, nil
				t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemDockMenu})
				t.changed = true
			}
		})
	}
	// It replaces a menu not sent yet, as SetApplicationMenu's does.
	t.commands = slices.DeleteFunc(t.commands, func(it driver.MountItem) bool { return it.Kind == driver.ItemDockMenu })
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemDockMenu, Payload: d.entries})
	t.changed = true
	if pending := d.pending; d.actions != nil && len(pending) > 0 {
		d.pending = nil
		// Not while the caller builds its menu: the item may well change what it lists.
		owner.Post(func() {
			for _, label := range pending {
				t.chooseDockTask(label)
			}
		})
	}
}

// AddRecentFile is the core's part of desktop.AddRecentFile, which apps use. A relative path is taken from the working directory.
func (cx *Scope) AddRecentFile(path string) {
	t := cx.tree()
	if t == nil || path == "" {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemRecentFile, Value: path})
	t.changed = true
}

// ClearRecentFiles is the core's part of desktop.ClearRecentFiles, which apps use.
func (cx *Scope) ClearRecentFiles() {
	if t := cx.tree(); t != nil {
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemRecentFile, On: true})
		t.changed = true
	}
}

// popupMenu is the context menu PopupMenu shows: one at a time.
type popupMenu struct {
	id      uint32
	actions map[uint32]menuAction
	owner   *Scope
	closed  func()
}

// PopupMenu is the core's part of desktop.PopupMenu and base.MenuButton, which apps use: macOS, Windows, Linux, Android, HarmonyOS and the web show it. A confined owner shows one only as Scope.Confine allows, else closed runs at once.
func (cx *Scope) PopupMenu(items []MenuItem, at Point, closed func()) {
	cx.PopupMenuBelow(items, Bounds{Origin: at}, closed)
}

// PopupMenuBelow is PopupMenu under from, the frame of the button that opens it, in the points of the root view, from its leading edge; on Linux GTK centers the menu on the frame's left edge. The menu opens above the frame where it does not fit below.
func (cx *Scope) PopupMenuBelow(items []MenuItem, from Bounds, closed func()) {
	t := cx.tree()
	if t == nil {
		return
	}
	owner := cx.current()
	if os := cx.Env().hostUntracked(); os != OSMacOS && os != OSWindows && os != OSLinux && os != OSAndroid && os != OSWeb ||
		!t.confinedMay(owner, refusedPresent, askedToPresent) {
		if closed != nil {
			t.within(owner, closed)
		}
		return
	}
	t.popupClosed(t.popup.id, false)
	t.alertID++
	// The menu before it can no longer report a choice.
	t.popup = popupMenu{id: t.alertID, actions: map[uint32]menuAction{}, owner: owner, closed: closed}
	entries := t.menuEntries(items, owner, t.popup.actions)
	enableService(t, driver.PopupMenuEnabler.EnablePopupMenus)
	t.commands = append(t.commands, driver.NewPopupMenuItem(t.popup.id, from, entries))
	t.changed = true
}

// popupClosed runs the closed callback of context menu id once it closed: by the user when the platform reports it, else as another menu replaces it. Its items stay choosable until another menu replaces it, so a platform may report the item chosen after the menu closed.
func (t *Tree) popupClosed(id uint32, user bool) {
	p := t.popup
	if id == 0 || p.id != id {
		return
	}
	t.popup.id, t.popup.closed = 0, nil
	if p.closed != nil {
		owner := p.owner
		if owner.Disposed() {
			owner = t.root
		}
		if user {
			// The user closed it, choosing or not (mayMoveFocus); a menu replacing it is not the user's input on its owner's views.
			t.activated = owner
		}
		t.within(owner, p.closed)
	}
}

// viewMenuClosed runs the OnMenuClose callback of view id's menu once it closed.
func (t *Tree) viewMenuClosed(id NodeID) {
	n := t.node(id)
	if n == nil || n.viewMenu == nil || n.viewMenu.onClose == nil {
		return
	}
	owner := n.owner
	if owner.Disposed() {
		owner = t.root
	}
	t.activated = owner
	t.within(owner, n.viewMenu.onClose)
}

// viewMenu is what IOSViewProps.Menu or IOSViewProps.ContextMenu gives a view: the entries sent, its actions' IDs in Tree.viewMenuActions, and OnMenuClose for Menu.
type viewMenu struct {
	entries []driver.MenuEntry
	ids     []uint32
	dirty   bool
	onClose func()
}

// bindViewMenu sends the items menu returns as n's own primary-tap menu (ItemViewMenu) on iOS and tvOS, the only platforms that open one from a view, and stores onClose for its dismissal. A confined owner's view has none, as Scope.Confine keeps a PopupMenu from it.
func (t *Tree) bindViewMenu(cx *Scope, n *node, menu func() []MenuItem, onClose func()) {
	t.bindViewMenuSlot(cx, n, false, menu, onClose)
}

// SystemContextMenuAvailable reports whether IOSViewProps.ContextMenu gives the views cx makes the system's menu: on iOS, not a watch or a TV, and not in a scope Scope.Confine confined.
func SystemContextMenuAvailable(cx *Scope) bool {
	return systemControlsOn(cx) && confinement(cx.current()) == nil
}

// bindViewContextMenu sends the items menu returns as n's own context menu (ItemViewMenu with On == true, UIContextMenuInteraction) on iOS. A confined owner's view has none, nor one on a watch or a TV, whose systems have no such menu.
func (t *Tree) bindViewContextMenu(cx *Scope, n *node, menu func() []MenuItem) {
	if !Untracked(cx, func() bool { return systemControlsOn(cx) }) {
		return
	}
	t.bindViewMenuSlot(cx, n, true, menu, nil)
}

func (t *Tree) bindViewMenuSlot(cx *Scope, n *node, context bool, menu func() []MenuItem, onClose func()) {
	if cx.Env().hostUntracked() != OSIOS || confinement(n.owner) != nil {
		return
	}
	m := &viewMenu{onClose: onClose}
	if context {
		n.ownExtra().contextMenu = m
	} else {
		n.ownExtra().viewMenu = m
	}
	forget := func() {
		for _, id := range m.ids {
			delete(t.viewMenuActions, id)
		}
		m.ids = m.ids[:0]
	}
	cx.renderEffect(func() {
		actions := map[uint32]menuAction{}
		entries := t.viewMenuEntries(menu(), n.owner, actions)
		if len(entries) > 0 && sameMenu(m.entries, entries) {
			// Keeps its items' IDs, so the one on screen still runs what is chosen from it.
			moveMenuActions(m.entries, entries, actions, t.viewMenuActions)
			return
		}
		forget()
		if len(entries) == 0 && len(m.entries) == 0 {
			return
		}
		if t.viewMenuActions == nil && len(actions) > 0 {
			t.viewMenuActions = map[uint32]menuAction{}
		}
		for id, a := range actions {
			t.viewMenuActions[id] = a
			m.ids = append(m.ids, id)
		}
		m.entries = entries
		if n.created {
			m.dirty = true
			t.touch(n)
		}
	})
	cx.Cleanup(forget)
}

// takeViewMenu has n's menus sent to the view it takes from o, whose menus there name items that went with o, or taken away when n has none.
func takeViewMenu(o, n *node) {
	if had := o.viewMenu != nil && (o.viewMenu.dirty || len(o.viewMenu.entries) > 0); n.viewMenu != nil || had {
		if n.viewMenu == nil {
			n.ownExtra().viewMenu = &viewMenu{}
		}
		n.viewMenu.dirty = had || len(n.viewMenu.entries) > 0
	}
	if had := o.contextMenu != nil && (o.contextMenu.dirty || len(o.contextMenu.entries) > 0); n.contextMenu != nil || had {
		if n.contextMenu == nil {
			n.ownExtra().contextMenu = &viewMenu{}
		}
		n.contextMenu.dirty = had || len(n.contextMenu.entries) > 0
	}
}

func (t *Tree) forgetSpanMenu(sp *spanNode) {
	if sp.spanExtra == &zeroSpanExtra {
		return
	}
	for _, id := range sp.menuIDs {
		delete(t.viewMenuActions, id)
	}
	sp.menuIDs = sp.menuIDs[:0]
	sp.menu = nil
}

func (t *Tree) forgetSpanMenus(tn *textNode) {
	if tn == nil {
		return
	}
	for i := range tn.spans {
		t.forgetSpanMenu(&tn.spans[i])
	}
}

// resolveSpanMenu reads sp's iOS context menu again and returns its entries. A menu that reads as before keeps its items' IDs, so the one on screen still runs what is chosen from it and the text is not sent again.
func (t *Tree) resolveSpanMenu(cx *Scope, n *node, sp *spanNode) []driver.MenuEntry {
	if sp.iosMenu == nil || cx.Env().hostUntracked() != OSIOS || confinement(n.owner) != nil {
		t.forgetSpanMenu(sp)
		return nil
	}
	actions := map[uint32]menuAction{}
	entries := t.viewMenuEntries(sp.iosMenu(), n.owner, actions)
	if len(entries) > 0 && sameMenu(sp.menu, entries) {
		if len(actions) > 0 {
			moveMenuActions(sp.menu, entries, actions, t.viewMenuActions)
		}
		return sp.menu
	}
	t.forgetSpanMenu(sp)
	if len(entries) == 0 {
		return nil
	}
	if t.viewMenuActions == nil && len(actions) > 0 {
		t.viewMenuActions = map[uint32]menuAction{}
	}
	ex := sp.ownExtra()
	ex.menuIDs = menuActionIDs(entries, ex.menuIDs)
	maps.Copy(t.viewMenuActions, actions)
	ex.menu = entries
	return entries
}

// menuActionIDs appends the IDs of the actions in entries to ids, in their order.
func menuActionIDs(entries []driver.MenuEntry, ids []uint32) []uint32 {
	for i := range entries {
		if id := entries[i].ID; id != 0 {
			ids = append(ids, id)
		}
		ids = menuActionIDs(entries[i].Items, ids)
	}
	return ids
}

// sameMenuExact reports whether a and b hold the same items under the same IDs.
func sameMenuExact(a, b []driver.MenuEntry) bool {
	return sameMenu(a, b) && slices.Equal(menuActionIDs(a, nil), menuActionIDs(b, nil))
}

func sameSpanMenusExact(a, b []driver.TextSpan) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameMenuExact(driver.SpanMenu(&a[i]), driver.SpanMenu(&b[i])) {
			return false
		}
	}
	return true
}

// viewMenuEntries is menuEntries for a view's menu, which shows no shortcuts. Its icons have an enabler of their own, which keeps the desktops' menu icons out of apps that never show a menu.
func (t *Tree) viewMenuEntries(items []MenuItem, owner *Scope, actions map[uint32]menuAction) []driver.MenuEntry {
	out := make([]driver.MenuEntry, 0, len(items))
	for _, it := range items {
		e := driver.MenuEntry{Label: it.Label, Role: it.Role, Disabled: it.Disabled,
			Checkable: it.Checkable || it.Checked || it.Radio, Checked: it.Checked, Radio: it.Radio, Separator: it.Separator}
		if !it.Separator {
			e.Symbol = it.Symbol
			if !it.Icon.Empty() {
				enableService(t, driver.ViewMenuIconEnabler.EnableViewMenuIcons)
				e.Icon = t.menuIcon(it.Icon, owner)
			}
		}
		if len(it.Items) == 0 && !it.Separator && !it.Role.HoldsMenu() {
			e.Subtitle, e.Destructive = it.Subtitle, it.Destructive
		}
		if e.Label == "" {
			e.Label = it.Role.Label()
		}
		if len(it.Items) > 0 {
			e.Items = t.viewMenuEntries(it.Items, owner, actions)
		}
		if it.OnSelect != nil {
			t.menuID++
			e.ID = t.menuID
			actions[e.ID] = menuAction{owner, it.OnSelect}
		}
		out = append(out, e)
	}
	return out
}

// menuIcon is icon as an entry of owner's menu carries it: a copy, with the density variant the screen takes and what owner may load.
func (t *Tree) menuIcon(icon MenuIcon, owner *Scope) MenuIcon {
	icon = icon.Clone()
	if !icon.Source.Empty() {
		icon.Source = t.pickScale(icon.Source)
		t.refuseImageOwner(owner, &icon.Source)
	}
	return icon
}

func (t *Tree) menuEntries(items []MenuItem, owner *Scope, actions map[uint32]menuAction) []driver.MenuEntry {
	out := make([]driver.MenuEntry, 0, len(items))
	for _, it := range items {
		if !it.Icon.Empty() {
			enableService(t, driver.MenuIconEnabler.EnableMenuIcons)
		}
		e := driver.MenuEntry{Label: it.Label, Icon: t.menuIcon(it.Icon, owner), Shortcut: it.Shortcut, Role: it.Role, Disabled: it.Disabled,
			Checkable: it.Checkable || it.Checked || it.Radio, Checked: it.Checked, Radio: it.Radio, Separator: it.Separator}
		if !it.Separator {
			e.Symbol = it.Symbol
		}
		if len(it.Items) == 0 && !it.Separator && !it.Role.HoldsMenu() {
			e.Subtitle = it.Subtitle
		}
		if e.Label == "" {
			e.Label = it.Role.Label()
		}
		if e.Shortcut != "" {
			e.Shortcut = driver.NormalizeKey(e.Shortcut)
		}
		shortcut := e.Shortcut
		if shortcut == "" && it.Role != MenuRoleNone {
			shortcut = driver.NormalizeKey(it.Role.Shortcut(false))
		}
		e.NotInText = it.When == MenuNotEditing || it.When == MenuAuto && shortcut != "" && EditsText(shortcut)
		if len(it.Items) > 0 {
			e.Items = t.menuEntries(it.Items, owner, actions)
		}
		if it.OnSelect != nil {
			t.menuID++
			e.ID = t.menuID
			actions[e.ID] = menuAction{owner, it.OnSelect}
		}
		out = append(out, e)
	}
	return out
}

func (t *Tree) chooseMenu(id uint32) {
	a, ok := t.menuActions[id]
	if !ok {
		a, ok = t.popup.actions[id]
	}
	if !ok {
		a, ok = t.viewMenuActions[id]
	}
	if ok && !a.owner.Disposed() {
		// Choosing it is the user's input on its owner's views (mayMoveFocus).
		t.activated = a.owner
		t.within(a.owner, a.fn)
	}
}

// chooseDockMenu runs the app icon menu's item ev names: by its ID (Count) on the surface that set the menu, as macOS's Dock menu reports it, or, for a task the platform keeps apart from the app, as a Windows Jump List's, by its label (Text) on any surface.
func (t *Tree) chooseDockMenu(ev driver.Event) {
	if ev.Text != "" {
		t.chooseDockTask(ev.Text)
		return
	}
	d := &t.rt.dock
	if d.tree != t {
		return
	}
	if a, ok := d.actions[ev.Count]; ok && !a.owner.Disposed() {
		d.tree.activated = a.owner
		d.tree.within(a.owner, a.fn)
	}
}

// chooseDockTask runs the first enabled top-level action labeled label of the app icon's menu, or keeps the label for the first menu the app sets when it has set none yet. A label the menu lacks, or one chosen after the menu went, as from a Jump List Windows kept, does nothing.
func (t *Tree) chooseDockTask(label string) {
	d := &t.rt.dock
	if d.actions == nil {
		if !d.set {
			d.pending = append(d.pending, label)
		}
		return
	}
	for _, e := range d.entries {
		if e.Label != label || e.ID == 0 || e.Disabled || len(e.Items) > 0 {
			continue
		}
		if a, ok := d.actions[e.ID]; ok && !a.owner.Disposed() {
			d.tree.activated = a.owner
			d.tree.within(a.owner, a.fn)
		}
		return
	}
}
