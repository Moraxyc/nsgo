//go:build linux && !android

package linux

import (
	"math"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// GTK 4 leaves where a toplevel goes to the window manager, and on Wayland to the compositor, which no client can ask for a position. On X11 a panel is placed through its X window with Xlib, as global shortcuts are grabbed, and one that never takes the focus is left unmanaged (override-redirect), as menus and tooltips are: no window manager decorates, places, lists or focuses it, so the app the user types in keeps the keyboard. wlroots compositors such as sway focus unmanaged windows of Xwayland too, unless their type says they take no input (refuseInput).
var (
	gtkWidgetRealize          func(widget uintptr)
	gdkX11DisplayGetType      func() uintptr
	gdkX11PanelXDisplay       func(display uintptr) uintptr
	gdkX11SurfaceGetXID       func(surface uintptr) uintptr
	x11MoveWindow             func(display, window uintptr, x, y int32) int32
	x11ResizeWindow           func(display, window uintptr, width, height uint32) int32
	x11MoveResizeWindow       func(display, window uintptr, x, y int32, width, height uint32) int32
	x11ChangeWindowAttributes func(display, window, mask uintptr, attributes *x11WindowAttributes) int32
	x11ChangeProperty         func(display, window, property, kind uintptr, format, mode int32, data *uintptr, count int32) int32
	x11GetWMHints             func(display, window uintptr) *x11WMHints
	x11SetWMHints             func(display, window uintptr, hints *x11WMHints) int32
	x11FreeWMHints            func(hints *x11WMHints) int32
	x11Flush                  func(display uintptr) int32
	x11RaiseWindow            func(display, window uintptr) int32
	x11PanelsReady            bool
	bindX11Panels             = sync.OnceFunc(func() {
		// GDK's display, not the environment, says whether it draws on X11: an app run with GDK_BACKEND=x11 in a Wayland session has WAYLAND_DISPLAY set and still draws on Xwayland, where its panels can be placed.
		for _, symbol := range []string{"gdk_x11_display_get_type", "gdk_x11_display_get_xdisplay", "gdk_x11_surface_get_xid"} {
			if _, err := purego.Dlsym(gtkLib, symbol); err != nil {
				return
			}
		}
		lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			if lib, err = purego.Dlopen("libX11.so", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
				return
			}
		}
		purego.RegisterLibFunc(&gtkWidgetRealize, gtkLib, "gtk_widget_realize")
		purego.RegisterLibFunc(&gdkX11DisplayGetType, gtkLib, "gdk_x11_display_get_type")
		purego.RegisterLibFunc(&gdkX11PanelXDisplay, gtkLib, "gdk_x11_display_get_xdisplay")
		purego.RegisterLibFunc(&gdkX11SurfaceGetXID, gtkLib, "gdk_x11_surface_get_xid")
		purego.RegisterLibFunc(&x11MoveWindow, lib, "XMoveWindow")
		purego.RegisterLibFunc(&x11ResizeWindow, lib, "XResizeWindow")
		purego.RegisterLibFunc(&x11MoveResizeWindow, lib, "XMoveResizeWindow")
		purego.RegisterLibFunc(&x11ChangeWindowAttributes, lib, "XChangeWindowAttributes")
		purego.RegisterLibFunc(&x11ChangeProperty, lib, "XChangeProperty")
		purego.RegisterLibFunc(&x11GetWMHints, lib, "XGetWMHints")
		purego.RegisterLibFunc(&x11SetWMHints, lib, "XSetWMHints")
		purego.RegisterLibFunc(&x11FreeWMHints, lib, "XFree")
		purego.RegisterLibFunc(&x11Flush, lib, "XFlush")
		purego.RegisterLibFunc(&x11RaiseWindow, lib, "XRaiseWindow")
		x11PanelsReady = true
	})
)

// x11WindowAttributes is Xlib's XSetWindowAttributes, of which XChangeWindowAttributes reads the fields its mask names.
type x11WindowAttributes struct {
	backgroundPixmap, backgroundPixel, borderPixmap, borderPixel uintptr
	bitGravity, winGravity, backingStore                         int32
	backingPlanes, backingPixel                                  uintptr
	saveUnder                                                    int32
	eventMask, doNotPropagateMask                                int
	overrideRedirect                                             int32
	colormap, cursor                                             uintptr
}

// x11CWOverrideRedirect is XChangeWindowAttributes' mask for overrideRedirect.
const x11CWOverrideRedirect = 1 << 9

// x11WMHints is Xlib's XWMHints, the ICCCM's WM_HINTS.
type x11WMHints struct {
	flags                  int
	input, initialState    int32
	iconPixmap, iconWindow uintptr
	iconX, iconY           int32
	iconMask, windowGroup  uintptr
}

// x11InputHint is WM_HINTS' flag for input.
const x11InputHint = 1 << 0

// x11Window returns the Xlib display and the X window of the panel's GtkWindow, realizing it, or false where GDK does not draw on X11.
func (w *window) x11Window() (display, xid uintptr, ok bool) {
	if bindX11Panels(); !x11PanelsReady {
		return 0, 0, false
	}
	gdk := gdkDisplayGetDefault()
	if gdk == 0 || gTypeIsA(gdk, gdkX11DisplayGetType()) == 0 {
		return 0, 0, false
	}
	if display = gdkX11PanelXDisplay(gdk); display == 0 {
		return 0, 0, false
	}
	gtkWidgetRealize(w.win)
	surface := gtkNativeGetSurface(w.win)
	if surface == 0 {
		return 0, 0, false
	}
	if xid = gdkX11SurfaceGetXID(surface); xid == 0 {
		return 0, 0, false
	}
	return display, xid, true
}

// hasOwnPortalWindow reports whether w is an open window or panel of its own that exposes a native handle or portal parent identifier (not the hidden primary of an app that opens its windows itself, an embedded view in a host's window, or a tray icon's surface).
func (w *window) hasOwnPortalWindow() bool {
	return !w.embedded && !w.closing.Load() && w.win != 0 && !(w.primary && w.opts.Hidden) && (w.kind == driver.SurfaceWindow || w.kind == driver.SurfacePanel)
}

// nativeWindow is the surface's own GtkWindow's identity (core.Window.NativeHandle), the primary's too where it is the main window (Options.PlatformMain): its XID where GDK draws on X11, once GTK realized the window, as it does when the window first maps, whose handler reads the environment again, so a window opened hidden has none until it first shows. Wayland gives a toplevel no global ID, only an xdg-foreign handle exported on request (portalParent), so NativeHandle has none there; neither has the hidden primary of an app that opens its windows itself, a view a host embeds, in the host's window, or a tray icon's surface.
func (w *window) nativeWindow() driver.NativeHandle {
	if !w.hasOwnPortalWindow() {
		return driver.NativeHandle{}
	}
	if bindX11Panels(); !x11PanelsReady {
		return driver.NativeHandle{}
	}
	gdk := gdkDisplayGetDefault()
	if gdk == 0 || gTypeIsA(gdk, gdkX11DisplayGetType()) == 0 {
		return driver.NativeHandle{}
	}
	surface := gtkNativeGetSurface(w.win)
	if surface == 0 {
		return driver.NativeHandle{}
	}
	xid := gdkX11SurfaceGetXID(surface)
	if xid == 0 {
		return driver.NativeHandle{}
	}
	return driver.NativeHandle{Kind: driver.NativeHandleX11, Handle: xid}
}

// portalParent is the surface's own window's XDG desktop portal parent_window identifier (core.Window.PortalParent): "x11:<xid>" on X11 once realized, or "wayland:<handle>" on Wayland once the compositor has exported the mapped toplevel through xdg-foreign; "" where neither applies.
func (w *window) portalParent(native driver.NativeHandle) string {
	if !w.hasOwnPortalWindow() {
		return ""
	}
	if native.Kind == driver.NativeHandleX11 {
		return formatX11ParentWindow(uint64(native.Handle))
	}
	return w.waylandParent()
}

// leaveUnmanaged makes a panel's X window override-redirect before it first maps, so that no window manager ever manages it; false where GDK does not draw on X11, as on Wayland, whose compositor focuses the panel as it shows.
func (w *window) leaveUnmanaged() bool {
	display, xid, ok := w.x11Window()
	if !ok {
		return false
	}
	x11ChangeWindowAttributes(display, xid, x11CWOverrideRedirect, &x11WindowAttributes{overrideRedirect: 1})
	w.refuseInput(display, xid)
	return true
}

// refuseInput says on an unmanaged panel's X window that it takes no keyboard. wlroots, and so sway, focuses an override-redirect window as it maps or is pressed unless its _NET_WM_WINDOW_TYPE is one of a list that has UTILITY, a palette or an on-screen keyboard as here, but not DOCK; it does not read WM_HINTS there. WM_HINTS' input is what the ICCCM has for the same. GTK leaves the type alone once the surface is made, and writes WM_HINTS with input set each time it maps the window, so windowMappedCallback calls this again.
func (w *window) refuseInput(display, xid uintptr) {
	const (
		xaAtom          = 4 // XA_ATOM
		propModeReplace = 0
	)
	if drawsOnX11() { // binds x11InternAtom
		utility := x11InternAtom(display, cstr("_NET_WM_WINDOW_TYPE_UTILITY"), 0)
		x11ChangeProperty(display, xid, x11InternAtom(display, cstr("_NET_WM_WINDOW_TYPE"), 0), xaAtom, 32, propModeReplace, &utility, 1)
	}
	hints := x11WMHints{}
	if set := x11GetWMHints(display, xid); set != nil {
		hints = *set
		x11FreeWMHints(set)
	}
	hints.flags |= x11InputHint
	hints.input = 0
	x11SetWMHints(display, xid, &hints)
	x11Flush(display)
}

// panelSize returns the panel's logical size in GTK pixels: its last fitted size when set, else its window's default size.
func (w *window) panelSize() (int32, int32) {
	if w.fitWidth > 0 && w.fitHeight > 0 {
		return w.fitWidth, w.fitHeight
	}
	var width, height int32
	gtkWindowGetDefaultSize(w.win, &width, &height)
	return width, height
}

// showPanel shows a panel beside at on side aligned by align when side is set (core.Window.ShowAt), presenting it for the keyboard unless it never takes it. Where the panel cannot be placed it stays hidden and the app hears why. An unmanaged panel goes where it is placed before it maps, so it never shows elsewhere first, and to the upper middle of the primary display when unplaced, where no window manager places it.
func (w *window) showPanel(at driver.Bounds, side driver.WindowPlacement, align driver.WindowAlign) {
	if w.dock.Edge != driver.WindowPlaceDefault {
		w.showDockedPanel()
		return
	}
	if w.floating && !drawsOnX11() {
		w.showFloatingLayer()
		return
	}
	w.anchorBounds, w.panelSide, w.panelAlign = at, side, align
	if side != driver.WindowPlaceDefault {
		w.panelFramed = false
	}
	if side != driver.WindowPlaceDefault || w.unmanaged && !w.panelFramed {
		w.finishPanelSize()
	}
	w.applyFit()
	if (w.unmanaged || side != driver.WindowPlaceDefault && w.noActivate) && !w.placePanel() {
		w.placementFailed()
		return
	}
	w.visible = true
	w.prepareShow()
	gtkWidgetSetVisible(w.win, 1)
	if w.noActivate {
		return
	}
	w.presentWindow()
	// A window manager places a window it manages as it maps, so this one moves once it shows.
	if side != driver.WindowPlaceDefault {
		if !w.placePanel() {
			w.placementFailed()
		}
	} else if w.panelFramed {
		w.placePanel()
	}
}

// placePanel moves the panel's X window beside w.anchorBounds on w.panelSide's side aligned by w.panelAlign, inside the visible frame of the display that holds the rectangle's center, else to w.panelOrigin when placed by PanelOptions.Frame or SetWindowFrame, else to the upper middle of the primary display; false where GDK does not draw on X11.
func (w *window) placePanel() bool {
	display, xid, ok := w.x11Window()
	if !ok {
		return false
	}
	var p driver.Point
	if w.panelSide == driver.WindowPlaceDefault && w.panelFramed {
		p = w.panelOrigin
	} else {
		all := displays()
		if len(all) == 0 {
			return false
		}
		width, height := w.panelSize()
		size := driver.Size{Width: driver.Points(width), Height: driver.Points(height)}
		if w.panelSide == driver.WindowPlaceDefault {
			f := all[0].Frame
			p = driver.Point{X: f.Origin.X + (f.Size.Width-size.Width)/2, Y: f.Origin.Y + f.Size.Height/3 - size.Height/2}
		} else {
			at := w.anchorBounds
			center := driver.Point{X: at.Origin.X + at.Size.Width/2, Y: at.Origin.Y + at.Size.Height/2}
			area := all[0].VisibleFrame
			for _, d := range all {
				if d.Frame.Contains(center) {
					area = d.VisibleFrame
					break
				}
			}
			p, _ = driver.PlaceWindow(at, size, area, w.panelSide, w.panelAlign)
		}
	}
	// GDK's displays and sizes are in its logical pixels, X's in the device pixels of GDK's whole scale.
	// A fitted panel moves and resizes in one XConfigureWindow request so a window manager cannot reply with a ConfigureNotify at the old size before GTK's frame clock applies gtk_window_set_default_size.
	scale := max(gtkWidgetGetScaleFactor(w.win), 1)
	x := int32(math.Round(float64(p.X) * float64(scale)))
	y := int32(math.Round(float64(p.Y) * float64(scale)))
	if w.fitWidth > 0 && w.fitHeight > 0 {
		x11MoveResizeWindow(display, xid, x, y, uint32(w.fitWidth*scale), uint32(w.fitHeight*scale))
	} else {
		x11MoveWindow(display, xid, x, y)
	}
	x11Flush(display)
	if w.canPlace() {
		watchX11Frames()
	}
	w.updateEnvironment()
	return true
}

// placementFailed hides the panel and tells the app that it could not be placed where it asked.
func (w *window) placementFailed() {
	w.visible = false
	gtkWidgetSetVisible(w.win, 0)
	if w.engine != nil {
		w.engine.Dispatch(driver.Event{Kind: driver.EventWindowPlacementFailed, Text: "Linux places a panel at a screen rectangle on X11 only; a Wayland compositor places its windows itself"})
	}
}

// applyFit has a fitted panel about to show take its fitted size (#2096). GTK 4 makes a resizable window's default size every size its surface reports, so a panel realized at its options size before a fit, as reading its X11 window for stacking or placement does, can take that size back as its default after the fit. And its X11 backend resizes the X window only when the size it computes differs from the last one it computed (gdksurface-x11.c, compute_toplevel_size), which a fit while realized already was, so setting the default size again does not move the surface off its options size: on X11 the X window is resized directly, as placePanel moves it, and GDK follows the configure event.
func (w *window) applyFit() {
	if w.fitWidth <= 0 || w.fitHeight <= 0 {
		return
	}
	gtkWindowSetDefaultSize(w.win, w.fitWidth, w.fitHeight)
	if w.floatingLayer {
		if w.visible {
			w.placeFloatingLayer()
		}
		return
	}
	bindWindowLimits()
	if gtkWidgetGetRealized(w.win) == 0 {
		return
	}
	if display, xid, ok := w.x11Window(); ok {
		scale := max(gtkWidgetGetScaleFactor(w.win), 1)
		x11ResizeWindow(display, xid, uint32(w.fitWidth*scale), uint32(w.fitHeight*scale))
		x11Flush(display)
	}
}

// fitPanel sizes a panel to width by height, the size its content takes (driver.WindowFitSize), rounded up to GTK's whole logical pixels so a size the core rounded to device pixels, a half point at scale 2, loses none of the content: GTK keeps its top left corner, and one that shows beside the rectangle ShowAt placed it at is placed there again at its new size, on X11.
func (w *window) fitPanel(width, height driver.Points) {
	w.fitWidth, w.fitHeight = int32(math.Ceil(float64(width))), int32(math.Ceil(float64(height)))
	gtkWindowSetDefaultSize(w.win, w.fitWidth, w.fitHeight)
	if !w.visible {
		return
	}
	switch {
	case w.dock.Edge != driver.WindowPlaceDefault:
		w.placeDockedPanel()
	case w.panelSide != driver.WindowPlaceDefault:
		w.placePanel()
	default:
		w.applyFit()
	}
}
