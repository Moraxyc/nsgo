//go:build linux && !android

package linux

import (
	"os"
	"sync"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The session's idle time comes from the first of these the session offers: GNOME's Mutter IdleMonitor, on X11 and Wayland alike; the X server's XScreenSaver extension in an X11 session, whose count under Xwayland would hear only X clients' input; and org.freedesktop.ScreenSaver's GetSessionIdleTime, which KDE Plasma serves and GNOME's proxy for the interface refuses. Other Wayland compositors offer only ext-idle-notify-v1, which says when a fixed timeout passes rather than how long the session has been idle, and report none: there WatchIdle alone works, through the compositor's own notices (idle_wayland.go).

const (
	mutterIdleName  = "org.gnome.Mutter.IdleMonitor"
	mutterIdlePath  = "/org/gnome/Mutter/IdleMonitor/Core"
	mutterIdleIface = "org.gnome.Mutter.IdleMonitor"
)

// idleSource is where idleTime reads the session's idle time.
type idleSource int

const (
	idleNone idleSource = iota
	idleMutter
	idleX11
	idleScreenSaver
)

// x11ScreenSaverInfo is libXss's XScreenSaverInfo, with Go laying out its fields as C does.
type x11ScreenSaverInfo struct {
	window      uintptr
	state, kind int32
	tilOrSince  uint
	idle        uint
	eventMask   uint
}

var (
	idleVariantGetUint32 func(v uintptr) uint32
	idleVariantGetUint64 func(v uintptr) uint64
	xssQueryExtension    func(display uintptr, eventBase, errorBase *int32) int32
	xssQueryInfo         func(display, drawable uintptr, info *x11ScreenSaverInfo) int32
	xssReady             bool
	bindIdle             = sync.OnceFunc(func() {
		bindInputSources()
		purego.RegisterLibFunc(&idleVariantGetUint32, glibLib, "g_variant_get_uint32")
		purego.RegisterLibFunc(&idleVariantGetUint64, glibLib, "g_variant_get_uint64")
		lib, err := purego.Dlopen("libXss.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&xssQueryExtension, lib, "XScreenSaverQueryExtension")
		purego.RegisterLibFunc(&xssQueryInfo, lib, "XScreenSaverQueryInfo")
		xssReady = true
	})
)

// idleBackend probes the session once, on the main thread, as GDK's X display is used there.
var (
	idleBackendOnce sync.Once
	idleBackendVal  idleSource
)

func dbusHasMutterIdle() bool {
	bindIdle()
	bus := sessionBus()
	return bus != 0 && hasNameOwner(bus, mutterIdleName)
}

func x11HasScreenSaver() bool {
	bindIdle()
	if !xssReady || waylandSession() || !drawsOnX11() {
		return false
	}
	display := gdkX11PanelXDisplay(gdkDisplayGetDefault())
	if display == 0 {
		return false
	}
	var events, errors int32
	return xssQueryExtension(display, &events, &errors) != 0
}

func dbusHasScreenSaverIdle() bool {
	bindIdle()
	bus := sessionBus()
	if bus == 0 || !hasNameOwner(bus, screenSaverName) {
		return false
	}
	reply, err := dbusTry(bus, screenSaverName, screenSaverPath, screenSaverIface, "GetSessionIdleTime")
	if err != nil {
		return false
	}
	gVariantUnref(reply)
	return true
}

func idleBackend() idleSource {
	idleBackendOnce.Do(func() {
		idleBackendVal = func() idleSource {
			if dbusHasMutterIdle() {
				return idleMutter
			}
			if x11HasScreenSaver() {
				return idleX11
			}
			if dbusHasScreenSaverIdle() {
				return idleScreenSaver
			}
			return idleNone
		}()
	})
	return idleBackendVal
}

func waylandSession() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland"
}

// canReadIdleTime reports whether the session offers its idle time.
func canReadIdleTime() bool { return idleBackend() != idleNone }

// idleTimeItem answers ItemIdleTime Count: at once from the X server, whose display GDK uses on this thread, and from a bus service off it, so a slow service holds up no frame.
func (w *window) idleTimeItem(count uint32) {
	answer := func(d time.Duration, ok bool) {
		w.engine.Dispatch(driver.Event{Kind: driver.EventIdleTime, Count: count, Duration: d, Finished: ok})
	}
	switch source := idleBackend(); source {
	case idleX11:
		answer(x11IdleTime())
	case idleMutter, idleScreenSaver:
		go func() {
			d, ok := busIdleTime(source)
			w.post(func() {
				if !w.closing.Load() {
					answer(d, ok)
				}
			})
		}()
	default:
		answer(0, false)
	}
}

func x11IdleTime() (time.Duration, bool) {
	display := gdkX11PanelXDisplay(gdkDisplayGetDefault())
	if display == 0 {
		return 0, false
	}
	var info x11ScreenSaverInfo
	if xssQueryInfo(display, x11LevelRoot(display), &info) == 0 {
		return 0, false
	}
	return time.Duration(info.idle) * time.Millisecond, true
}

// busIdleTime asks Mutter for its uint64 or the screen saver for its uint32 of milliseconds.
func busIdleTime(source idleSource) (time.Duration, bool) {
	bus := sessionBus()
	if bus == 0 {
		return 0, false
	}
	if source == idleMutter {
		reply := dbusCall(bus, mutterIdleName, mutterIdlePath, mutterIdleIface, "GetIdletime")
		if reply == 0 {
			return 0, false
		}
		defer gVariantUnref(reply)
		child := gVariantGetChildValue(reply, 0)
		defer gVariantUnref(child)
		if goString(gVariantGetTypeString(child)) != "t" {
			return 0, false
		}
		return time.Duration(idleVariantGetUint64(child)) * time.Millisecond, true
	}
	reply := dbusCall(bus, screenSaverName, screenSaverPath, screenSaverIface, "GetSessionIdleTime")
	if reply == 0 {
		return 0, false
	}
	defer gVariantUnref(reply)
	child := gVariantGetChildValue(reply, 0)
	defer gVariantUnref(child)
	if goString(gVariantGetTypeString(child)) != "u" {
		return 0, false
	}
	return time.Duration(idleVariantGetUint32(child)) * time.Millisecond, true
}
