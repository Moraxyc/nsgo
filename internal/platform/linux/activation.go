//go:build linux && !android

package linux

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Wayland compositors, and X11 window managers that keep apps from stealing the focus, let a window take it only for what the user just did. What the user does outside the app's windows, such as opening a link, pressing a notification or clicking the tray icon, comes with a token that says so: an xdg-activation token, or a startup notification ID on X11.

// activation is the last token the desktop gave the app, for the next window it presents; used on GTK's thread.
var activation struct {
	token string
	given time.Time
}

// activationLife bounds how long after the user's act a window may still claim the focus for it.
const activationLife = 10 * time.Second

// launchToken is the token this process was launched with, which a second launch hands the running copy. GTK takes it out of the environment as it starts.
func launchToken() string {
	if t := os.Getenv("XDG_ACTIVATION_TOKEN"); t != "" {
		return t
	}
	return os.Getenv("DESKTOP_STARTUP_ID")
}

func grantActivation(token string) {
	if token != "" {
		activation.token, activation.given = token, time.Now()
	}
}

func dropActivationToken() {
	activation.token = ""
}

func takeActivationToken() string {
	token := ""
	if activationGranted() {
		token = activation.token
	}
	activation.token = ""
	return token
}

func activationGranted() bool {
	return activation.token != "" && time.Since(activation.given) < activationLife
}

// cbDropActivationToken clears any kept external activation token on an in-app press.
var cbDropActivationToken = newCallback(dropActivationTokenCallback)

func dropActivationTokenCallback(controller, event, data uintptr) int32 {
	if event == 0 || gdkEventGetEventType == nil {
		return 0
	}
	if w := windowOf(data); w != nil && (w.closing.Load() || w.ignoreTestGDKEvent(event)) {
		return 0
	}
	switch gdkEventGetEventType(event) {
	case gdkKeyPress, gdkButtonPress, gdkTouchBegin:
		dropActivationToken()
	}
	return 0
}

// dropTokenOnPress clears any kept external activation token when the user presses a key, pointer button or touch in widget, so a window opened by a newer in-app press is not shown with a stale tray or notification token that a Wayland compositor would reject.
func (w *window) dropTokenOnPress(widget uintptr) {
	if widget == 0 || gtkEventControllerLegacyNew == nil {
		return
	}
	presses := gtkEventControllerLegacyNew()
	gtkEventControllerSetPropagationPhase(presses, propagationPhaseCapture)
	gSignalConnect(presses, "event", cbDropActivationToken, w.handle)
	gtkWidgetAddController(widget, presses)
}

// prepareShow clears GTK 4's sticky minimize_initially flag before mapping a previously shown window again. gtk_window_minimize sets that flag and GTK retains it across unmap/map until gtk_window_unminimize runs, which on Wayland re-minimizes a reopened hidden window. Calling it only while unmapped avoids presenting a mapped window, and skipping it before the first show preserves an intentional minimize requested before mapping.
func (w *window) prepareShow() {
	if w.shownOnce && w.win != 0 && gtkWidgetGetMapped != nil && gtkWindowUnminimize != nil && gtkWidgetGetMapped(w.win) == 0 {
		gtkWindowUnminimize(w.win)
	}
	w.shownOnce = true
}

// x11StartupIDHasTime reports whether an X11 startup notification ID carries a
// non-zero _TIME<timestamp> suffix that GTK's gtk_window_set_startup_id parses
// into gdk_x11_surface_set_user_time.
func x11StartupIDHasTime(id string) bool {
	idx := strings.LastIndex(id, "_TIME")
	if idx < 0 {
		return false
	}
	s := id[idx+len("_TIME"):]
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return false
	}
	// X11 timestamps are 32 bits, so a larger suffix carries no usable time.
	v, err := strconv.ParseUint(s[:end], 10, 32)
	return err == nil && v != 0
}

// presentWindow shows the window in front with the focus, claiming it with the token the desktop gave, once.
// On Wayland, when a valid activation token was supplied, mapping the window and handing the token directly to its GdkToplevel via gdk_toplevel_set_startup_id avoids gtk_window_present: GTK 4's gtk_window_present does not check the window's startup ID before requesting another activation token using the app's last input serial and emitting extra xdg_activation_v1.activate requests.
// On X11, gtk_window_present passes GDK_CURRENT_TIME to an already-visible window, which GTK 4 replaces with gdk_x11_display_get_user_time (the timestamp of the last X event this process observed). Once another client has taken focus at a newer time, that stale timestamp causes both EWMH window managers (_NET_ACTIVE_WINDOW) and the X server (XSetInputFocus without a WM) to reject the focus request. Unless the startup ID already supplies a _TIME timestamp, query the current X server time and pass it to gtk_window_present_with_time.
func (w *window) presentWindow() {
	w.prepareShow()
	token := takeActivationToken()
	if token != "" && displayServer() == "wayland" {
		gtkWidgetSetVisible(w.win, 1)
		if surface := gtkNativeGetSurface(w.win); surface != 0 && gdkToplevelSetStartupID != nil {
			gdkToplevelSetStartupID(surface, cstr(token))
			return
		}
		gtkWindowSetStartupID(w.win, cstr(token))
		gtkWindowPresent(w.win)
		return
	}
	if token != "" {
		gtkWindowSetStartupID(w.win, cstr(token))
	}
	gtkWidgetSetVisible(w.win, 1)
	if displayServer() == "x11" && !x11StartupIDHasTime(token) && gdkX11GetServerTime != nil && gtkWindowPresentWithTime != nil {
		if surface := gtkNativeGetSurface(w.win); surface != 0 {
			if ts := gdkX11GetServerTime(surface); ts != 0 {
				gtkWindowPresentWithTime(w.win, ts)
				return
			}
		}
	}
	gtkWindowPresent(w.win)
}

// showWindow shows the window without taking the focus from another app: it is presented only while one of the app's own windows has it, for what the user just did to the app, or to restore it minimized. Otherwise X11 raises it, and Wayland, where only the focus brings a window forward, leaves one already open where it is.
func (w *window) showWindow() {
	surface := gtkNativeGetSurface(w.win)
	if activationGranted() || appActive() || surface != 0 && gdkToplevelGetState(surface)&toplevelMinimized != 0 {
		w.presentWindow()
		return
	}
	w.prepareShow()
	gtkWidgetSetVisible(w.win, 1)
	if display, xid, ok := w.x11Window(); ok {
		x11RaiseWindow(display, xid)
		x11Flush(display)
	}
}

// appActive reports whether one of the app's windows has the focus.
func appActive() bool {
	active := false
	windowHandles.Range(func(_, v any) bool {
		w := v.(*window)
		active = !w.closing.Load() && windowActive(w.rootWindow())
		return !active
	})
	return active
}
