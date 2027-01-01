//go:build linux && !android

package linux

import (
	"math"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

type windowLimits struct {
	header, native   uintptr
	watched, maximum bool
	rewatchState     bool
	// holdContent keeps w.surface requesting openingContent until the first allocation so GTK adds any client-side header bar, border and menu bar around the content rather than taking them out of default_size.
	holdContent                      bool
	openingContent                   driver.Size
	openingDefaultW, openingDefaultH int32
	sizeSeq                          uint64
	// pendingContent is the content size the last unallocated chrome or constraint change set around pendingDefaultW×pendingDefaultH, so further changes before GTK's next layout pass do not measure stale allocations.
	chromeDirty                      bool
	pendingContent                   driver.Size
	pendingDefaultW, pendingDefaultH int32
}

var (
	gtkHeaderBarNew                          func() uintptr
	gtkHeaderBarSetDecorationLayout          func(uintptr, *byte)
	gtkWindowSetTitlebar                     func(uintptr, uintptr)
	gtkWidgetGetRealized                     func(uintptr) int32
	gtkWidgetUnrealize, gtkWidgetMap         func(uintptr)
	gtkWidgetActionSetEnabled                func(uintptr, *byte, int32)
	gdkSurfaceGetWidth, gdkSurfaceGetHeight  func(uintptr) int32
	gtkWidgetGetAllocatedWidth               func(uintptr) int32
	gtkWidgetGetAllocatedHeight              func(uintptr) int32
	gtkWidgetGetSizeRequest                  func(uintptr, *int32, *int32)
	gtkWindowGetModal, gtkWindowGetResizable func(uintptr) int32
	gdkToplevelGetCapabilities               func(uintptr) uint32 // GTK 4.20+, optional
	bindWindowLimits                         = sync.OnceFunc(func() {
		purego.RegisterLibFunc(&gtkHeaderBarNew, gtkLib, "gtk_header_bar_new")
		purego.RegisterLibFunc(&gtkHeaderBarSetDecorationLayout, gtkLib, "gtk_header_bar_set_decoration_layout")
		purego.RegisterLibFunc(&gtkWindowSetTitlebar, gtkLib, "gtk_window_set_titlebar")
		purego.RegisterLibFunc(&gtkWidgetGetRealized, gtkLib, "gtk_widget_get_realized")
		purego.RegisterLibFunc(&gtkWidgetUnrealize, gtkLib, "gtk_widget_unrealize")
		purego.RegisterLibFunc(&gtkWidgetMap, gtkLib, "gtk_widget_map")
		purego.RegisterLibFunc(&gtkWidgetActionSetEnabled, gtkLib, "gtk_widget_action_set_enabled")
		purego.RegisterLibFunc(&gtkWindowGetModal, gtkLib, "gtk_window_get_modal")
		purego.RegisterLibFunc(&gtkWindowGetResizable, gtkLib, "gtk_window_get_resizable")
		if symbol, err := purego.Dlsym(gtkLib, "gdk_toplevel_get_capabilities"); err == nil {
			purego.RegisterFunc(&gdkToplevelGetCapabilities, symbol)
		}
		purego.RegisterLibFunc(&gtkWidgetGetAllocatedWidth, gtkLib, "gtk_widget_get_allocated_width")
		purego.RegisterLibFunc(&gtkWidgetGetAllocatedHeight, gtkLib, "gtk_widget_get_allocated_height")
		purego.RegisterLibFunc(&gtkWidgetGetSizeRequest, gtkLib, "gtk_widget_get_size_request")
		purego.RegisterLibFunc(&gdkSurfaceGetWidth, gtkLib, "gdk_surface_get_width")
		purego.RegisterLibFunc(&gdkSurfaceGetHeight, gtkLib, "gdk_surface_get_height")
	})
	cbLimitsMapped            uintptr
	cbDecorationLayoutChanged uintptr
	cbLimitsXEvent            uintptr
	// limitsXEvents is whether the X11 display's events are watched for the size hints GDK writes (watchSizeHints).
	limitsXEvents bool
)

func init() {
	cbLimitsMapped = newCallback(limitsMapped)
	cbDecorationLayoutChanged = newCallback(decorationLayoutChanged)
	cbLimitsXEvent = newCallback(limitsXEvent)
}

// decorationLayout keeps the session's button placement while removing controls the window does not allow.
func decorationLayout(layout string, c driver.WindowConstraints) string {
	sides := strings.Split(layout, ":")
	for i, side := range sides {
		var keep []string
		for button := range strings.SplitSeq(side, ",") {
			switch strings.TrimSpace(button) {
			case "minimize":
				if c.NoMinimize {
					continue
				}
			case "maximize":
				if c.NoMaximize || c.NoResize {
					continue
				}
			}
			keep = append(keep, button)
		}
		sides[i] = strings.Join(keep, ",")
	}
	return strings.Join(sides, ":")
}

// minimumSize measures the least size widget takes.
func minimumSize(widget uintptr) driver.Size {
	var width, height int32
	gtkWidgetMeasure(widget, gtkOrientationH, -1, &width, nil, nil, nil)
	gtkWidgetMeasure(widget, gtkOrientationV, width, &height, nil, nil, nil)
	return driver.Size{Width: driver.Points(width), Height: driver.Points(height)}
}

// frameChrome returns what GTK's title bar, border and the menu bar add to the content's size in the window's (gtk_window_set_default_size). Before the first layout it measures w.win around a probe content request so a header bar's minimum width is not mistaken for side borders.
func (w *window) frameChrome() (width, height int32) {
	bindWindowLimits()
	contentWidth, contentHeight := gtkWidgetGetWidth(w.surface), gtkWidgetGetHeight(w.surface)
	if contentWidth <= 0 || contentHeight <= 0 {
		const probe = 1024
		var reqW, reqH int32
		gtkWidgetGetSizeRequest(w.surface, &reqW, &reqH)
		gtkWidgetSetSizeRequest(w.surface, probe, probe)
		around := minimumSize(w.win)
		gtkWidgetSetSizeRequest(w.surface, reqW, reqH)
		return int32(max(around.Width-probe, 0)), int32(max(around.Height-probe, 0))
	}
	return max(gtkWidgetGetAllocatedWidth(w.win)-contentWidth, 0), max(gtkWidgetGetAllocatedHeight(w.win)-contentHeight, 0)
}

func (w *window) fixedTestWindow() bool {
	return w.opts.test != nil && w.kind == driver.SurfaceWindow && !w.opts.Maximized
}

func (w *window) fixedContent() bool {
	return windowFixedSize(w.chrome.constraints) || w.fixedTestWindow()
}

func (w *window) contentMinRequest() (width, height int32) {
	request := func(p driver.Points) int32 {
		if p > 0 {
			return int32(math.Ceil(float64(p)))
		}
		return -1
	}
	c := w.chrome.constraints
	return request(c.MinWidth), request(c.MinHeight)
}

// releaseHeldContentRequest drops the opening size request on w.surface before GTK maximizes or fullscreens the window, while keeping openingContent so the first allocation can still add any CSD chrome to the restored default size.
func (w *window) releaseHeldContentRequest() {
	if !w.limits.holdContent || w.fixedContent() || w.surface == 0 {
		return
	}
	bindWindowLimits()
	minW, minH := w.contentMinRequest()
	gtkWidgetSetSizeRequest(w.surface, minW, minH)
}

// setContentSize sizes w.win around w.surface so the content receives size, clamped to w.chrome.constraints.
func (w *window) setContentSize(size driver.Size) {
	if w.win == 0 || w.surface == 0 || size.Width <= 0 || size.Height <= 0 {
		return
	}
	bindWindowLimits()
	if w.kind == driver.SurfacePanel {
		w.fitPanel(size.Width, size.Height)
		return
	}
	w.limits.sizeSeq++
	size = w.chrome.constraints.Clamp(size)
	reqW := max(int32(math.Ceil(float64(size.Width))), 1)
	reqH := max(int32(math.Ceil(float64(size.Height))), 1)
	fixed := w.fixedContent()
	// The content asks for its whole size first, to measure the window around any title bar, menu bar and CSS border.
	gtkWidgetSetSizeRequest(w.surface, reqW, reqH)
	around := minimumSize(w.win)
	defW, defH := max(reqW, int32(around.Width)), max(reqH, int32(around.Height))
	gtkWindowSetDefaultSize(w.win, defW, defH)
	gtkWindowSetResizable(w.win, boolInt(!fixed))
	content := driver.Size{Width: driver.Points(reqW), Height: driver.Points(reqH)}
	w.limits.chromeDirty = true
	w.limits.pendingContent = content
	w.limits.pendingDefaultW, w.limits.pendingDefaultH = defW, defH
	if fixed {
		w.limits.holdContent = false
		return
	}
	if !w.started || gtkWidgetGetRealized(w.win) == 0 {
		// Before realization GTK has not created its Wayland fallback CSD header bar or negotiated SSD yet. Hold the request on w.surface until the next allocation unless maximized or full screen.
		w.limits.holdContent = true
		w.limits.openingContent = content
		w.limits.openingDefaultW, w.limits.openingDefaultH = defW, defH
		if gtkWindowIsMaximized(w.win) != 0 || w.chrome.fullScreen || w.chrome.fullScreenRequest != nil && w.chrome.fullScreenRequest.on {
			minW, minH := w.contentMinRequest()
			gtkWidgetSetSizeRequest(w.surface, minW, minH)
		}
		return
	}
	w.limits.holdContent = false
	minW, minH := w.contentMinRequest()
	gtkWidgetSetSizeRequest(w.surface, minW, minH)
}

// keepContentSize runs change, which alters the window's decorations or menu bar, while preserving the content's size.
func (w *window) keepContentSize(change func()) {
	if !w.ownWindow() || w.closing.Load() || (!w.started && !w.limits.holdContent && !w.fixedContent()) {
		change()
		return
	}
	size := w.restoredContent()
	change()
	if size.Width > 0 && size.Height > 0 {
		w.setContentSize(size)
	}
}

// scheduleOpeningSizeSettle updates default_size once GTK has allocated the realized window with its actual CSD chrome, then releases any opening size request back to the constraints' minimum.
func (w *window) scheduleOpeningSizeSettle(contentW, contentH int32) {
	bindWindowLimits()
	winW, winH := gtkWidgetGetAllocatedWidth(w.win), gtkWidgetGetAllocatedHeight(w.win)
	seq := w.limits.sizeSeq
	held := w.limits.holdContent
	wantContent := w.limits.openingContent
	openDefW, openDefH := w.limits.openingDefaultW, w.limits.openingDefaultH
	w.post(func() {
		if w.closing.Load() || w.win == 0 || w.surface == 0 || w.limits.sizeSeq != seq {
			return
		}
		if held {
			w.limits.holdContent = false
			var curDefW, curDefH int32
			gtkWindowGetDefaultSize(w.win, &curDefW, &curDefH)
			if curDefW == openDefW && curDefH == openDefH &&
				gtkWindowIsFullscreen(w.win) == 0 && !w.chrome.fullScreen &&
				winW > 0 && winH > 0 && contentW > 0 && contentH > 0 {
				chromeW := max(winW-contentW, 0)
				chromeH := max(winH-contentH, 0)
				wantW := max(int32(math.Ceil(float64(wantContent.Width)))+chromeW, 1)
				wantH := max(int32(math.Ceil(float64(wantContent.Height)))+chromeH, 1)
				if wantW != curDefW || wantH != curDefH {
					gtkWindowSetDefaultSize(w.win, wantW, wantH)
				}
			}
			if !w.fixedContent() && gtkWindowGetResizable(w.win) != 0 {
				minW, minH := w.contentMinRequest()
				gtkWidgetSetSizeRequest(w.surface, minW, minH)
			}
			return
		}
		if gtkWindowGetResizable(w.win) == 0 && gtkWindowIsMaximized(w.win) == 0 && gtkWindowIsFullscreen(w.win) == 0 && !w.chrome.fullScreen && winW > 0 && winH > 0 {
			var curDefW, curDefH int32
			gtkWindowGetDefaultSize(w.win, &curDefW, &curDefH)
			if curDefW < winW || curDefH < winH {
				gtkWindowSetDefaultSize(w.win, max(curDefW, winW), max(curDefH, winH))
			}
		}
	})
}

// restoredContent returns the content's size while the window is neither maximized, full screen nor tiled: what a fixed window's content asks for, and what GTK keeps in the default size of one that resizes.
func (w *window) restoredContent() driver.Size {
	bindWindowLimits()
	size := driver.Size{Width: w.lastWidth, Height: w.lastHeight}
	var defW, defH int32
	gtkWindowGetDefaultSize(w.win, &defW, &defH)
	if w.limits.holdContent && defW == w.limits.openingDefaultW && defH == w.limits.openingDefaultH {
		if s := w.limits.openingContent; s.Width > 0 && s.Height > 0 {
			return s
		}
	}
	if w.limits.chromeDirty && defW == w.limits.pendingDefaultW && defH == w.limits.pendingDefaultH {
		if s := w.limits.pendingContent; s.Width > 0 && s.Height > 0 {
			return s
		}
	}
	var width, height int32
	if gtkWindowGetResizable(w.win) == 0 {
		gtkWidgetGetSizeRequest(w.surface, &width, &height)
	} else if gtkWidgetGetWidth(w.surface) > 0 {
		chromeWidth, chromeHeight := w.frameChrome()
		width, height = defW-chromeWidth, defH-chromeHeight
	}
	if width > 0 && height > 0 {
		size = driver.Size{Width: driver.Points(width), Height: driver.Points(height)}
	}
	return size
}

func (w *window) updateWindowLimits() {
	bindWindowLimits()
	if !w.limits.watched {
		w.limits.watched = true
		watchSizeHints()
		gSignalConnect(w.win, "map", cbLimitsMapped, w.handle)
		if settings := gtkSettingsGetDefault(); settings != 0 {
			w.settingsHandlers = append(w.settingsHandlers, gSignalConnect(settings, "notify::gtk-decoration-layout", cbDecorationLayoutChanged, w.handle))
		}
	}
	c := w.chrome.constraints
	if w.limits.header == 0 && (c.NoMinimize || c.NoMaximize || c.NoResize) {
		// Keeping this header afterward avoids further remaps when flags change (setTitlebar).
		w.limits.header = gObjectRefSink(gtkHeaderBarNew())
		w.applyDecorations()
	}
	w.updateDecorationLayout()
	w.applyMaximumHints()
}

func (w *window) updateDecorationLayout() {
	c := w.chrome.constraints
	sovereign := gtkWindowGetModal(w.win) == 0 && gtkWindowGetTransientFor(w.win) == 0
	canMinimize, canMaximize := true, true
	if native := gtkNativeGetSurface(w.win); native != 0 {
		w.rewatchToplevel(native)
		if native != w.limits.native {
			w.limits.native = native
			gSignalConnect(native, "notify::state", cbDecorationLayoutChanged, w.handle)
			if gdkToplevelGetCapabilities != nil {
				gSignalConnect(native, "notify::capabilities", cbDecorationLayoutChanged, w.handle)
			}
		}
		if gdkToplevelGetCapabilities != nil {
			capabilities := gdkToplevelGetCapabilities(native)
			canMinimize, canMaximize = capabilities&(1<<6) != 0, capabilities&(1<<4) != 0
		}
	}
	gtkWidgetActionSetEnabled(w.win, cstr("window.minimize"), boolInt(sovereign && canMinimize && !c.NoMinimize))
	gtkWidgetActionSetEnabled(w.win, cstr("window.toggle-maximized"), boolInt(sovereign && canMaximize && gtkWindowGetResizable(w.win) != 0 && !c.NoMaximize && !c.NoResize))
	if w.limits.header == 0 {
		return
	}
	layout := sessionDecorationLayout()
	gtkHeaderBarSetDecorationLayout(w.limits.header, cstr(decorationLayout(layout, w.chrome.constraints)))
}

// rewatchToplevel watches the state of native, a GdkSurface GTK made anew after unrealize: the GtkWindow survives it, but its old GdkSurface and the state signal watched by mappedCallback do not.
func (w *window) rewatchToplevel(native uintptr) {
	if w.limits.rewatchState {
		gSignalConnectObj(native, cstr("notify::state"), cbActivity, w.surface, 0)
		w.limits.rewatchState = false
	}
}

func limitsMapped(_, data uintptr) {
	if w := windowOf(data); w != nil && !w.closing.Load() {
		w.updateDecorationLayout()
		w.applyMaximumHints()
	}
}

// watchSizeHints watches the X11 display's events for the size hints GDK writes again from GTK's geometry, which has no maximum, as it lays a window out or presents it, whenever and however often it does: limitsXEvent puts the maximum back.
func watchSizeHints() {
	if limitsXEvents {
		return
	}
	if bindX11Panels(); !x11PanelsReady {
		return
	}
	gdk := gdkDisplayGetDefault()
	if gdk == 0 || gTypeIsA(gdk, gdkX11DisplayGetType()) == 0 {
		return
	}
	limitsXEvents = true
	gSignalConnect(gdk, "xevent", cbLimitsXEvent, 0)
}

// x11WMNormalHints is XA_WM_NORMAL_HINTS.
const x11WMNormalHints = 40

// limitsXEvent is GdkX11Display's xevent: a change of a window's WM_NORMAL_HINTS has applyMaximumHints put its maximum back, which changes them only when GDK took it out. GDK goes on to handle the event.
func limitsXEvent(_, xevent, _ uintptr) int32 {
	if xevent == 0 {
		return 0
	}
	ev := cPointer(xevent)
	if *(*int32)(ev) != x11PropertyNotify || *(*uintptr)(unsafe.Add(ev, x11PropertyEventAtom)) != x11WMNormalHints {
		return 0
	}
	target := *(*uintptr)(unsafe.Add(ev, x11PropertyEventWindow))
	windowHandles.Range(func(_, value any) bool {
		w := value.(*window)
		c := w.chrome.constraints
		if w.closing.Load() || !w.limits.watched || c.MaxWidth <= 0 && c.MaxHeight <= 0 && !w.limits.maximum || gtkWidgetGetRealized(w.win) == 0 {
			return true
		}
		if _, xid, ok := w.x11Window(); ok && xid == target {
			w.applyMaximumHints()
			return false
		}
		return true
	})
	return 0
}

func decorationLayoutChanged(_, _, data uintptr) {
	if w := windowOf(data); w != nil && !w.closing.Load() {
		w.updateDecorationLayout()
	}
}

// x11SizeHints has Xlib's XSizeHints layout on Linux's 64-bit targets.
type x11SizeHints struct {
	flags                                          int
	x, y, width, height                            int32
	minWidth, minHeight, maxWidth, maxHeight       int32
	widthInc, heightInc                            int32
	minAspectX, minAspectY, maxAspectX, maxAspectY int32
	baseWidth, baseHeight, winGravity              int32
}

var (
	x11GetWMNormalHints func(uintptr, uintptr, *x11SizeHints, *int) int32
	x11SetWMNormalHints func(uintptr, uintptr, *x11SizeHints)
	bindX11SizeHints    = sync.OnceValue(func() bool {
		lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return false
		}
		purego.RegisterLibFunc(&x11GetWMNormalHints, lib, "XGetWMNormalHints")
		purego.RegisterLibFunc(&x11SetWMNormalHints, lib, "XSetWMNormalHints")
		return true
	})
)

// applyMaximumHints augments GTK's minimum and resize hints with the app's nonfixed maximum. X11 sizes include client decorations and use physical pixels; NSGo's constraints name the content in logical points.
func (w *window) applyMaximumHints() {
	if w.win == 0 || gtkWidgetGetMapped(w.win) == 0 || !bindX11SizeHints() {
		return
	}
	display, xid, ok := w.x11Window()
	if !ok {
		return
	}
	c := w.chrome.constraints
	if c.NoResize || c.MaxWidth > 0 && c.MaxWidth == c.MinWidth && c.MaxHeight > 0 && c.MaxHeight == c.MinHeight {
		return
	}
	var hints x11SizeHints
	var supplied int
	if x11GetWMNormalHints(display, xid, &hints, &supplied) == 0 {
		return
	}
	before := hints
	const maximum = 1 << 5 // PMaxSize
	if (c.MaxWidth > 0 || c.MaxHeight > 0) && gtkWindowIsFullscreen(w.win) == 0 {
		if gtkWidgetGetWidth(w.surface) <= 0 || gtkWidgetGetHeight(w.surface) <= 0 {
			// Mapped again by setTitlebar but not laid out yet: the new GdkSurface is 1x1 and the content has no allocation, so the frame cannot be measured, and a maximum from them would leave it out and clamp a resize the window manager handles meanwhile. allocateSurface applies the maximum once the window is laid out.
			return
		}
		surface := gtkNativeGetSurface(w.win)
		scale := max(gtkWidgetGetScaleFactor(w.win), 1)
		width := max(gdkSurfaceGetWidth(surface)-gtkWidgetGetWidth(w.surface), 0)
		height := max(gdkSurfaceGetHeight(surface)-gtkWidgetGetHeight(w.surface), 0)
		pixels := func(limit driver.Points, decoration int32) int32 {
			if limit <= 0 {
				return math.MaxInt32
			}
			return int32(min(math.Floor((float64(limit)+float64(decoration))*float64(scale)), math.MaxInt32))
		}
		hints.flags |= maximum
		hints.maxWidth, hints.maxHeight = pixels(c.MaxWidth, width), pixels(c.MaxHeight, height)
		w.limits.maximum = true
	} else if w.limits.maximum {
		hints.flags &^= maximum
		w.limits.maximum = false
	}
	if hints != before {
		x11SetWMNormalHints(display, xid, &hints)
		x11Flush(display)
	}
}
