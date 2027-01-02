//go:build darwin && !ios

package macos

import (
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// The app's own surface and the surfaces it opens. Run starts the app on
// a surface in no window, own, which shows no view: the app opens its
// windows, panels and tray views (driver.ItemOpenSurface), and own makes
// each a surface of its own, attached to the engine, as a window, an
// NSPanel or a view in a status item's button.

// own is the app's own surface while Run runs; perf is the performance
// monitor its first window shows.
var (
	own     *surface
	ownPerf *engine.PerfMonitor
)

// NSApplication's activation policies.
const policyRegular, policyAccessory = 0, 1

// startOwn starts app's engine on the app's own surface.
func startOwn(app engine.App, opts Options) *surface {
	o := opts
	o.Width, o.Height = 0, 0
	s := newSurface(o, false)
	s.opts = opts
	own = s
	s.env = s.environmentLazy()
	if opts.Perf {
		ownPerf = engine.NewPerfMonitor()
	}
	host := opts.Host
	if opts.OnError != nil {
		host.OnError = opts.OnError
	}
	eopts := engine.Options{Updater: updaterStatus(), ReadAsset: imageload.ReadAsset, ReadAssetProgress: imageload.ReadAssetProgress, OpenAsset: imageload.OpenAsset, Environment: s.env, NetworkWatcher: apple.NetworkWatcher{}, RemovableStorageWatcher: removableStorageWatcher{}, EnvProbe: macEnvProbe{}, Perf: ownPerf, Thread: apple.RaiseThread,
		Appearance: opts.Appearance, Host: host, Secrets: apple.Keychain{},
		Windows: &engine.WindowOptions{Title: opts.Title, Width: opts.Width, Height: opts.Height, Frame: opts.Frame,
			Material: opts.Material, Constraints: opts.Constraints, Transparent: opts.Transparent, NoShadow: opts.NoShadow,
			SkipTaskbar: opts.SkipTaskbar, ExcludeFromCapture: opts.ExcludeFromCapture, Hidden: opts.Hidden, Maximized: opts.Maximized,
			TitleBar: opts.TitleBar, TitleBarHeight: opts.TitleBarHeight, NativeInactiveAppearance: opts.NativeInactiveAppearance}}
	eopts.SetDirs(engine.AppDirs(opts.ID))
	eopts.UserDir = engine.SystemUserDir(nil)
	downloadDir := eopts.DataDir
	if opts.Host.DataDir != "" {
		downloadDir = opts.Host.DataDir
	}
	macDownloadDir, macDownloadID = downloadDir, opts.ID
	macCacheDir = eopts.CacheDir
	s.engine = engine.Start(s, app, eopts)
	s.reportFrameWindow(s.env)
	observeApp()
	return s
}

// windowSurface returns the surface whose window is w.
func windowSurface(w objc.ID) *surface {
	for s := range surfaces {
		if s.window == w && !s.embedded {
			return s
		}
	}
	return nil
}

// keyWindowSurface returns the surface hosted in window w, whether w is an
// app-owned NsgoWindow or hosts an embedded NewView.
func keyWindowSurface(w objc.ID) *surface {
	if s := windowSurface(w); s != nil {
		return s
	}
	if w != 0 {
		if v := views[w.Send(sel("contentView"))]; v != nil {
			return v.surface
		}
	}
	return nil
}

// classPanel is the class of panels: borderless windows that take the keyboard without activating the app; classStillPanel that of panels that never take it (SurfaceConfig.NoActivate), so the app the user types in keeps its key window and caret.
var classPanel, classStillPanel objc.Class

// Window style masks, levels and animation behaviors.
const (
	styleTitled, styleClosable, styleMiniaturizable, styleResizable = 1, 2, 4, 8
	styleNonactivating                                              = 1 << 7
	levelStatus                                                     = 25
	joinsAllSpaces, fullScreenAuxiliary                             = 1, 1 << 8
	animationBehaviorNone                                           = 2 // NSWindowAnimationBehaviorNone
)

// openSurface opens the surface cfg asks for and attaches it to the
// app's engine.
func (o *surface) openSurface(cfg driver.SurfaceConfig) {
	opts := o.opts
	opts.Width, opts.Height, opts.Material = cfg.Width, cfg.Height, cfg.Material
	if cfg.Kind == driver.SurfaceTrayIcon {
		s := newSurface(opts, true)
		s.id, s.kind, s.tray = cfg.ID, cfg.Kind, cfg.Tray
		s.envPin = o.envPin
		s.attach(o.engine)
		if tr := trays[cfg.Tray]; tr != nil {
			if fn, ok := trayShows.Get(); ok {
				fn(tr, s)
			}
		}
		return
	}
	var window objc.ID
	if cfg.Kind == driver.SurfacePanel {
		// AppKit can otherwise make a panel key on a scripted click, even if it was shown without taking focus.
		window = newPanel(cfg, o.test != nil && !o.test.activate)
	} else {
		style := uint(styleTitled | styleClosable | styleMiniaturizable | styleResizable)
		if cfg.Transparent {
			style = styleMiniaturizable | styleResizable
		}
		class := classWindow
		if o.test != nil {
			class = unconstrainedTestWindow()
		}
		window = objc.ID(class).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, float64(cfg.Width), float64(cfg.Height)), style, uint(2), false)
		title := cfg.Title
		if title == "" {
			title = opts.Title
		}
		window.Send(sel("setTitle:"), apple.NSString(title))
		// Tab goes through the fields and the views that take presses.
		window.Send(sel("setAutorecalculatesKeyViewLoop:"), true)
	}
	window.Send(sel("setReleasedWhenClosed:"), false)
	s := newSurface(opts, false)
	s.id, s.kind, s.hideOnBlur, s.noActivate = cfg.ID, cfg.Kind, cfg.HideOnBlur, cfg.NoActivate
	s.floating = cfg.Floating && cfg.Dock.Edge == driver.WindowPlaceDefault
	s.nativeInactiveAppearance = cfg.NativeInactiveAppearance
	// The engine pins the environment of every surface it attaches, so a window reads its reduced motion as the app does: a test's pin, not the machine's setting.
	s.envPin = o.envPin
	s.dock = cfg.Dock
	if o.test != nil {
		// A test's app: its windows take the test's input without activating it, with a pointer of their own, and keep their alerts for the test to answer.
		s.test, s.alerts, s.testPointer = o.test, map[uint32]shownAlert{}, &apple.CGPoint{X: -1e6, Y: -1e6}
	}
	// A window or a panel opened transparent (look.go, newPanel).
	s.transparent = cfg.Transparent
	s.window = window
	s.windowOwner = o
	if cfg.Parent != 0 {
		for parent := range surfaces {
			if parent.windowOwner == o && parent.id == cfg.Parent && parent.kind == driver.SurfaceWindow && parent.window != 0 {
				s.windowParent = parent
				parent.windowChildren = append(parent.windowChildren, s)
				break
			}
		}
	}
	// A panel is on every space from the start (newPanel); setConstraints applies a window's.
	s.workspaces = cfg.Workspaces
	if cfg.Kind == driver.SurfacePanel {
		s.workspaces = driver.WindowWorkspacesAll
	}
	s.setWindowDelegate()
	window.Send(sel("setContentView:"), s.native)
	if cfg.Kind == driver.SurfacePanel && !s.transparent {
		layer := s.native.Send(selLayer)
		if panelRounded(objc.Send[apple.CGRect](window, sel("frame")).Size) {
			layer.Send(selSetCornerRadius, panelRadius)
		}
		layer.Send(sel("setMasksToBounds:"), true)
	}
	s.setMaterial(cfg.Material)
	s.setPointerEvents(cfg.PointerEvents)
	// Before the window first shows, so no frame of it is ever captured.
	if cfg.ExcludeFromCapture {
		s.setExcludedFromCapture(true)
	}
	if cfg.Kind == driver.SurfacePanel && cfg.Frame.Move && cfg.Dock.Edge == driver.WindowPlaceDefault {
		s.setWindowFrame(cfg.Frame)
	}
	if cfg.Kind == driver.SurfaceWindow {
		s.titleBar, s.titleHeight = cfg.TitleBar, cfg.TitleBarHeight
		if cfg.TitleBar == driver.TitleBarHidden {
			// Before it is placed and attached, so it never shows AppKit's title bar and the app's first layout and environment have the full-size content and the controls' area; the content, now the whole window, keeps the size asked for.
			s.applyTitleBar()
			window.Send(sel("setContentSize:"), apple.CGSize{Width: float64(cfg.Width), Height: float64(cfg.Height)})
		}
		s.applyBackground()
		window.Send(selSetHasShadow, !cfg.NoShadow)
		s.setSkipTaskbar(cfg.SkipTaskbar)
		s.setConstraints(cfg.Constraints)
		if cfg.Main {
			cfg.Frame = s.devFrame.restore(cfg.Frame)
		}
		if cfg.Frame.Move {
			s.openFrame = cfg.Frame.OnScreen(usableScreens())
			s.setWindowFrame(s.openFrame)
		} else if s.windowParent != nil {
			s.centerOverParent()
		} else if front := o.windowInFront(); front != nil && !cfg.Main {
			s.cascadeFrom(front)
		} else {
			window.Send(sel("center"))
		}
		if cfg.Maximized {
			// Zoomed from the frame it would have shown at, which zooming back restores, before it attaches, so the app's first layout and environment already have the zoomed frame and the window never shows at its size first.
			s.setMaximized(true)
		}
	}
	// Shown before its first batch, the window would show AppKit's title bar and no content until the app's title bar, frame and views come.
	s.showFirst = !cfg.Hidden && (s.test == nil || s.test.offscreen == nil)
	// Attach once the frame is set so the app's first layout sees the
	// window's opening screen and content size.
	s.attach(o.engine)
	if cfg.Main && s.test != nil {
		s.test.main.Store(s)
	}
	s.devFrame.start(s)
}

// windowInFront returns the app's window in front, which the next one opens beside: the newest still waiting for its first batch, which shows in front of the others, else the frontmost shown. A window over its parent does not count, nor one in full screen, whose corner is the screen's.
func (o *surface) windowInFront() *surface {
	beside := func(s *surface) bool {
		return s != nil && s.windowOwner == o && s.kind == driver.SurfaceWindow && s.windowParent == nil && !s.closed && !s.windowFullScreen
	}
	var front *surface
	for s := range surfaces {
		if beside(s) && s.showFirst && (front == nil || s.id > front.id) {
			front = s
		}
	}
	if front != nil {
		return front
	}
	windows := nsApp().Send(sel("orderedWindows"))
	for i := range objc.Send[int](windows, sel("count")) {
		w := windows.Send(sel("objectAtIndex:"), i)
		if s := windowSurface(w); beside(s) && objc.Send[bool](w, sel("isVisible")) {
			return s
		}
	}
	return nil
}

// cascadeFrom places the window a step down and to the right of front's, where AppKit cascades it, starting over where it would leave the screen.
func (s *surface) cascadeFrom(front *surface) {
	cascade := sel("cascadeTopLeftFromPoint:")
	frame := objc.Send[apple.CGRect](front.window, sel("frame"))
	// From front's own corner AppKit says where the next window goes, without moving front.
	next := objc.Send[apple.CGPoint](s.window, cascade, apple.CGPoint{X: frame.Origin.X, Y: frame.Origin.Y + frame.Size.Height})
	objc.Send[apple.CGPoint](s.window, cascade, next)
}

// newPanel returns a panel of cfg's size, above the windows of every space: titled for its rounded corners and shadow, with no title bar or controls; or, transparent, borderless, clear and without a shadow, so that only what the app draws shows, its own corners and shadow among it.
func newPanel(cfg driver.SurfaceConfig, backgroundTest bool) objc.ID {
	if classPanel == 0 {
		no := func(objc.ID, objc.SEL) bool { return false }
		yes := func(objc.ID, objc.SEL) bool { return true }
		panelSuper := apple.Class("NSPanel")
		classPanel = register("NsgoPanel", panelSuper, nil, []objc.MethodDef{
			{Cmd: sel("canBecomeKeyWindow"), Fn: yes},
			{Cmd: sel("sendEvent:"), Fn: panelSendEvent},
			{Cmd: selAccessibilityChildrenInNavigationOrder, Fn: windowNavigationChildren},
			{Cmd: sel("accessibilityFocusedUIElement"), Fn: windowAccessibilityFocusedUIElement},
			{Cmd: sel("forwardInvocation:"), Fn: unconstrainedFrameForward},
		})
		installUnconstrainedFrame(classPanel, panelSuper)
		classStillPanel = register("NsgoStillPanel", panelSuper, nil, []objc.MethodDef{
			{Cmd: sel("canBecomeKeyWindow"), Fn: no},
			{Cmd: sel("canBecomeMainWindow"), Fn: no},
			{Cmd: selAccessibilityChildrenInNavigationOrder, Fn: windowNavigationChildren},
			{Cmd: sel("forwardInvocation:"), Fn: unconstrainedFrameForward},
		})
		installUnconstrainedFrame(classStillPanel, panelSuper)
	}
	class := classPanel
	if cfg.NoActivate || backgroundTest {
		class = classStillPanel
	}
	size := apple.CGSize{Width: float64(cfg.Width), Height: float64(cfg.Height)}
	style := uint(styleNonactivating)
	if !cfg.Transparent && panelRounded(size) {
		style |= panelTitleStyle
	}
	p := objc.ID(class).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.CGRect{Size: size}, style, uint(2), false)
	if cfg.Transparent {
		p.Send(selSetOpaque, false)
		p.Send(selSetBackgroundColor, objc.ID(apple.Class("NSColor")).Send(selClearColor))
		p.Send(selSetHasShadow, false)
	} else {
		p.Send(selSetHasShadow, true)
		if style&styleTitled != 0 {
			setPanelTitlebar(p)
		}
	}
	p.Send(sel("setMovable:"), cfg.Floating)
	p.Send(sel("setFloatingPanel:"), true)
	p.Send(sel("setHidesOnDeactivate:"), false)
	p.Send(sel("setLevel:"), levelStatus)
	p.Send(sel("setCollectionBehavior:"), uint(joinsAllSpaces|fullScreenAuxiliary))
	if cfg.NoAnimation {
		p.Send(sel("setAnimationBehavior:"), animationBehaviorNone)
	}
	return p
}

// attach attaches an opened surface to the app's engine, as start starts
// one: at its view's size, in its environment.
func (s *surface) attach(app *engine.Engine) {
	s.env = s.environmentLazy()
	s.engine = app.Attach(s.id, s)
	size := objc.Send[apple.CGRect](s.native, selBounds).Size
	s.engine.Resize(driver.Size{Width: driver.Points(size.Width), Height: driver.Points(size.Height)}, driver.Geometry{})
	s.engine.SetEnvironment(s.env)
	s.reportFrameWindow(s.env)
	if s.kind == driver.SurfaceTrayIcon {
		observeApp()
		return
	}
	s.observe()
	// The test host controls when panels blur; the user's desktop does not.
	if s.hideOnBlur && s.test == nil {
		center := objc.ID(apple.Class("NSNotificationCenter")).Send(sel("defaultCenter"))
		s.stops = append(s.stops, apple.Observe(center, apple.Global(appKitPath, "NSWindowDidResignKeyNotification"),
			func(note objc.ID) {
				if note.Send(sel("object")) == s.window && !s.settingPanelFrame && objc.Send[bool](s.window, sel("isVisible")) && !s.keyToPanel() {
					s.hidePanel(true)
				}
			}))
	}
	if ownPerf != nil && s.kind == driver.SurfaceWindow && !ownHud {
		ownHud = true
		s.perf = ownPerf
		s.hud = newHud(s, ownPerf)
		s.startTicking()
	}
}

// ownHud is set once a window shows the performance monitor.
var ownHud bool

// show shows an opened surface's window: a panel under tray icon anchor, or a window without activating the app.
func (s *surface) show(anchor uint32) {
	if s.kind == driver.SurfacePanel {
		s.showPanel(anchor, driver.Bounds{}, driver.WindowPlaceDefault, driver.WindowAlignCenter)
		return
	}
	if s.showChildWindow() {
		s.window.Send(sel("orderFront:"), objc.ID(0))
		s.syncChildWindows()
	}
}

// showPanel shows a panel and gives it the keyboard, unless it never takes it: beside at on side aligned by align when side is set (core.Window.ShowAt), else under tray icon anchor, else at its explicit frame when placed by PanelOptions.Frame or SetWindowFrame, else in the upper middle of the screen with the mouse, as Spotlight shows.
func (s *surface) showPanel(anchor uint32, at driver.Bounds, side driver.WindowPlacement, align driver.WindowAlign) {
	s.anchor, s.anchorBounds, s.placement, s.align = anchor, at, side, align
	if s.dock.Edge != driver.WindowPlaceDefault {
		if !s.placeDockedPanel() {
			return
		}
	} else if anchor != 0 || side != driver.WindowPlaceDefault {
		s.panelFramed = false
		s.movePanel(anchor, at, side, align)
	} else if !s.panelFramed {
		s.movePanel(anchor, at, side, align)
	}
	s.orderPanelFront()
	if !s.closed {
		s.refresh()
	}
}

// movePanel moves a panel where showPanel shows it, without showing it.
func (s *surface) movePanel(anchor uint32, at driver.Bounds, side driver.WindowPlacement, align driver.WindowAlign) {
	frame := s.endPanelMotion()
	frame.Origin = panelOrigin(anchor, at, side, align, frame.Size)
	s.applyPanelFrame(frame)
}

// panelOrigin returns the AppKit origin of a panel's frame of size where showPanel shows it.
func panelOrigin(anchor uint32, at driver.Bounds, side driver.WindowPlacement, align driver.WindowAlign, size apple.CGSize) apple.CGPoint {
	if side != driver.WindowPlaceDefault {
		return placePanel(at, size, side, align)
	}
	frame := apple.CGRect{Size: size}
	var screen objc.ID
	if tr := trays[anchor]; tr != nil && tr.item != 0 {
		if bar := tr.item.Send(sel("button")).Send(selWindow); bar != 0 {
			icon := objc.Send[apple.CGRect](bar, sel("frame"))
			if icon.Size.Width > 0 && icon.Size.Height > 0 {
				screen = bar.Send(sel("screen"))
			}
			if screen != 0 {
				frame.Origin.X = icon.Origin.X + icon.Size.Width/2 - frame.Size.Width/2
				frame.Origin.Y = icon.Origin.Y - frame.Size.Height - 6
			}
		}
	}
	if screen == 0 {
		mouse := objc.Send[apple.CGPoint](objc.ID(apple.Class("NSEvent")), sel("mouseLocation"))
		screens := objc.ID(apple.Class("NSScreen")).Send(sel("screens"))
		for i := range objc.Send[int](screens, sel("count")) {
			sc := screens.Send(sel("objectAtIndex:"), i)
			r := objc.Send[apple.CGRect](sc, sel("frame"))
			if mouse.X >= r.Origin.X && mouse.X < r.Origin.X+r.Size.Width && mouse.Y >= r.Origin.Y &&
				mouse.Y < r.Origin.Y+r.Size.Height {
				screen = sc
				break
			}
		}
		if screen == 0 {
			screen = objc.ID(apple.Class("NSScreen")).Send(sel("mainScreen"))
		}
		r := objc.Send[apple.CGRect](screen, sel("frame"))
		frame.Origin.X = r.Origin.X + (r.Size.Width-frame.Size.Width)/2
		frame.Origin.Y = r.Origin.Y + r.Size.Height*2/3 - frame.Size.Height/2
	}
	if screen != 0 {
		// Inside the screen's visible part.
		v := objc.Send[apple.CGRect](screen, sel("visibleFrame"))
		frame.Origin.X = max(v.Origin.X+8, min(frame.Origin.X, v.Origin.X+v.Size.Width-frame.Size.Width-8))
		frame.Origin.Y = max(v.Origin.Y+8, min(frame.Origin.Y, v.Origin.Y+v.Size.Height-frame.Size.Height))
	}
	return frame.Origin
}

// fitPanel sizes a panel's content to width by height, the size its content takes (driver.WindowFitSize), keeping its top edge: one that shows beside the rectangle ShowAt placed it at, or under its tray icon, takes its new size there in the same move.
func (s *surface) fitPanel(f driver.WindowFrame) {
	w := s.window
	frame := objc.Send[apple.CGRect](w, sel("frame"))
	top := frame.Origin.Y + frame.Size.Height
	// A panel's content fills the frame with either style mask.
	frame.Size = apple.CGSize{Width: float64(f.Width), Height: float64(f.Height)}
	frame.Origin.Y = top - frame.Size.Height
	if objc.Send[bool](w, sel("isVisible")) {
		if s.dock.Edge != driver.WindowPlaceDefault {
			origin, ok := s.dockOrigin(frame.Size)
			if !ok {
				s.dockFailed()
				return
			}
			frame.Origin = origin
		} else if tr := trays[s.anchor]; s.placement != driver.WindowPlaceDefault || tr != nil && tr.item != 0 {
			frame.Origin = panelOrigin(s.anchor, s.anchorBounds, s.placement, s.align, frame.Size)
		}
	}
	s.setPanelFrame(frame, f.Animated, time.Now())
}

// orderPanelFront shows a panel in front, as the key window unless it never takes the keyboard: then orderFrontRegardless leaves the key window, and the app in front, as they are. A test's panel takes the keyboard only with the run's opt-in to activation, as making a panel key activates the test app, and hides only on Surface.BlurWindow.
func (s *surface) orderPanelFront() {
	if s.noActivate || (s.test != nil && !s.test.activate) {
		s.window.Send(sel("orderFrontRegardless"))
	} else {
		s.window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
		if s.hideOnBlur && s.test == nil {
			s.watchOutsideClicks()
		}
	}
	s.queuePanelRepick()
}

// watchOutsideClicks hides a HideOnBlur panel on a click into another app until it hides. Showing it leaves the app in front as it was, so a click back into that app, such as its window or Finder's desktop, changes no app in front and the panel never resigns key (#2946). A global monitor needs no Accessibility permission and never hears the app's own clicks, such as one on the tray icon that hides the panel itself. A test's panel stays: the clicks are the user's, and the test blurs it with BlurWindow.
func (s *surface) watchOutsideClicks() {
	if s.outsideClicks != 0 || testInputFilter != nil {
		return
	}
	const leftDown, rightDown, otherDown = 1 << 1, 1 << 3, 1 << 25
	// Hidden after the handler returns: hiding removes the monitor, which holds the block.
	handler := objcblock.New(func(_ objc.Block, _ objc.ID) {
		apple.OnMain(func() {
			if s.closed || s.outsideClicks == 0 || s.settingPanelFrame {
				return
			}
			if objc.Send[bool](s.window, sel("isVisible")) {
				s.hidePanel(true)
			} else {
				s.stopOutsideClicks()
			}
		})
	})
	s.outsideClicks = objc.ID(apple.Class("NSEvent")).Send(sel("addGlobalMonitorForEventsMatchingMask:handler:"),
		uint64(leftDown|rightDown|otherDown), handler).Send(sel("retain"))
	handler.Release()
}

// stopOutsideClicks ends watchOutsideClicks.
func (s *surface) stopOutsideClicks() {
	if s.outsideClicks == 0 {
		return
	}
	objc.ID(apple.Class("NSEvent")).Send(sel("removeMonitor:"), s.outsideClicks)
	s.outsideClicks.Send(selRelease)
	s.outsideClicks = 0
}

// placePanel returns the AppKit origin of a panel of size beside at, a rectangle in the coordinates of displays, on side aligned by align: inside the visible frame of the display that holds at's center, else of the primary display.
func placePanel(at driver.Bounds, size apple.CGSize, side driver.WindowPlacement, align driver.WindowAlign) apple.CGPoint {
	infos := displays()
	if len(infos) == 0 {
		return apple.CGPoint{X: float64(at.Origin.X), Y: float64(at.Origin.Y)}
	}
	center := driver.Point{X: at.Origin.X + at.Size.Width/2, Y: at.Origin.Y + at.Size.Height/2}
	area := infos[0].VisibleFrame
	for _, d := range infos {
		if d.Frame.Contains(center) {
			area = d.VisibleFrame
			break
		}
	}
	p, _ := driver.PlaceWindow(at, driver.Size{Width: driver.Points(size.Width), Height: driver.Points(size.Height)}, area, side, align)
	// displays measures from the primary screen's top left, y down; AppKit from its bottom left, y up.
	primary := screenFrames("frame")[0]
	return apple.CGPoint{X: primary.Origin.X + float64(p.X), Y: primary.Origin.Y + primary.Size.Height - float64(p.Y) - size.Height}
}

// hidePanel hides a panel; blurred says it lost the focus, which the app
// hears.
func (s *surface) hidePanel(blurred bool) {
	s.panelMotion.Stop()
	s.panelRepickAfter = 0
	s.stopOutsideClicks()
	s.window.Send(selMakeFirstResponer, objc.ID(0))
	s.window.Send(sel("orderOut:"), objc.ID(0))
	s.repickPanel()
	tray := s.blurTray
	if tray == 0 {
		tray = s.anchor
	}
	s.blurTray = 0
	if !blurred {
		return
	}
	if tr := trays[tray]; tr != nil {
		tr.blurred = time.Now()
	}
	s.engine.Dispatch(driver.Event{Kind: driver.EventWindowHidden})
}

// destroy closes an opened surface whose tree is gone.
func (s *surface) destroy() {
	if s.closed {
		return
	}
	window := s.window
	if s.embedded {
		// The host's View holds the native view until its Close releases it, so an embedded surface whose engine ends on a fault only stops.
		s.unfocusInputs()
		s.native.Send(selRemoveFromSuperview)
		s.close()
		return
	}
	if window != 0 {
		window.Send(selMakeFirstResponer, objc.ID(0))
		s.clearWindowSearch()
		s.closePopup()
		// The window does not retain its delegate (setWindowDelegate).
		d := window.Send(sel("delegate"))
		window.Send(selSetDelegate, objc.ID(0))
		if d != 0 {
			d.Send(selRelease)
		}
		window.Send(sel("orderOut:"), objc.ID(0))
	}
	s.close()
	native := s.native
	s.native = 0
	delete(views, native)
	native.Send(selRelease)
	if window != 0 {
		// Closed once the batch that destroyed it has returned.
		apple.OnMain(func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		})
	}
}

// setDock shows the app in the Dock and the app switcher, or not.
func setDock(on bool) {
	policy := policyAccessory
	if on {
		policy = policyRegular
	}
	app := nsApp()
	if objc.Send[int](app, sel("activationPolicy")) == policy {
		return
	}
	app.Send(sel("setActivationPolicy:"), policy)
	if on {
		// The menu bar becomes the app's once it activates again.
		activateApp()
	}
}
