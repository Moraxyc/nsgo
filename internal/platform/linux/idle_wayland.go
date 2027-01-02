//go:build linux && !android

package linux

import (
	"math"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// ext-idle-notify-v1 tells a client when a seat has been idle for the timeout it asked for and when its user is back, never for how long it was idle, so it answers WatchIdle and not IdleTime.
var wlIdle struct {
	notifier, notification *wlInterface
	registryEvents         [2]uintptr
	events                 [2]uintptr
	seat                   func(seat uintptr) uintptr
	defaultSeat            func(display uintptr) uintptr
}

var bindWaylandIdle = sync.OnceValue(func() bool {
	if !bindWaylandClient() {
		return false
	}
	for name, fn := range map[string]any{"gdk_wayland_seat_get_wl_seat": &wlIdle.seat, "gdk_display_get_default_seat": &wlIdle.defaultSeat} {
		symbol, err := purego.Dlsym(gtkLib, name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(fn, symbol)
	}
	address, err := purego.Dlsym(wlClient.lib, "wl_seat_interface")
	if err != nil {
		return false
	}
	seat := (*wlInterface)(cPointer(address))
	wlIdle.notification = newWLInterface("ext_idle_notification_v1", 2,
		[]wlMessage{newWLMessage("destroy", "")}, []wlMessage{newWLMessage("idled", ""), newWLMessage("resumed", "")})
	wlIdle.notifier = newWLInterface(ProtoExtIdleNotifier, 2, []wlMessage{
		newWLMessage("destroy", ""),
		newWLMessage("get_idle_notification", "nuo", wlIdle.notification, nil, seat),
		newWLMessage("get_input_idle_notification", "2nuo", wlIdle.notification, nil, seat),
	}, nil)
	wlIdle.registryEvents = [2]uintptr{newCallback(wlIdleGlobal), newCallback(wlIdleGlobalRemoved)}
	wlIdle.events = [2]uintptr{newCallback(wlIdled), newCallback(wlIdleResumed)}
	return true
})

// wlIdleWatch is one WatchIdle of window w.
type wlIdleWatch struct {
	w  *window
	id uint32
}

type wlIdleNotifier struct {
	display, queue, registry, notifier uintptr
	version                            uint32
	watches                            map[uintptr]wlIdleWatch // by ext_idle_notification_v1
}

// wlIdleServer is the connection's notifier, made for the first watch and kept: each further one costs the compositor a timer.
var wlIdleServer *wlIdleNotifier

// canWatchIdle reports whether the compositor tells when the user goes idle where the session gives no idle time. Call it on the GTK thread.
func canWatchIdle() bool {
	return !canReadIdleTime() && waylandGlobalVersion(ProtoExtIdleNotifier) >= MinVersionExtIdleNotifier && bindWaylandIdle()
}

func waylandIdleServer() *wlIdleNotifier {
	if wlIdleServer != nil {
		return wlIdleServer
	}
	version := waylandGlobalVersion(ProtoExtIdleNotifier)
	if version < MinVersionExtIdleNotifier || !bindWaylandIdle() {
		return nil
	}
	s := &wlIdleNotifier{display: wlClient.getDisplay(gdkDisplayGetDefault()), version: min(version, 2), watches: map[uintptr]wlIdleWatch{}}
	if s.queue = wlClient.createQueue(s.display); s.queue == 0 {
		return nil
	}
	s.registry = wlClient.marshal(s.display, 1, wlClient.registry, 1, 0, unsafe.SliceData([]uintptr{0}))
	if s.registry != 0 {
		wlClient.setQueue(s.registry, s.queue)
		wlIdleServer = s // for wlIdleGlobal
		if wlClient.addListener(s.registry, &wlIdle.registryEvents[0], 0) == 0 && wlClient.roundtrip(s.display, s.queue) >= 0 && s.notifier != 0 {
			pollWaylandQueuesForHost()
			return s
		}
	}
	s.close()
	return nil
}

func wlIdleGlobal(_, registry uintptr, name uint32, iface *byte, version uint32) {
	s := wlIdleServer
	if s == nil || s.registry != registry || s.notifier != 0 || goString(uintptr(unsafe.Pointer(iface))) != ProtoExtIdleNotifier {
		return
	}
	args := []uintptr{uintptr(name), uintptr(unsafe.Pointer(wlIdle.notifier.name)), uintptr(s.version), 0}
	s.notifier = wlClient.marshal(registry, 0, wlIdle.notifier, s.version, 0, unsafe.SliceData(args))
}

func wlIdleGlobalRemoved(_, _ uintptr, _ uint32) {}

func wlIdled(_, notification uintptr)       { wlIdleChanged(notification, true) }
func wlIdleResumed(_, notification uintptr) { wlIdleChanged(notification, false) }

func wlIdleChanged(notification uintptr, idle bool) {
	if wlIdleServer == nil {
		return
	}
	if watch, ok := wlIdleServer.watches[notification]; ok && watch.w.engine != nil {
		watch.w.engine.Dispatch(driver.Event{Kind: driver.EventIdleWatch, Count: watch.id, Finished: idle})
	}
}

// setIdleWatch starts or ends w's idle watch id.
func (w *window) setIdleWatch(id uint32, on bool, threshold time.Duration) {
	if !on {
		wlIdleServer.end(func(watch wlIdleWatch) bool { return watch == wlIdleWatch{w, id} })
		return
	}
	s := waylandIdleServer()
	if s == nil {
		logging.Errorf("nsgo: the compositor did not start an idle watch")
		return
	}
	seat := uintptr(0)
	if gdk := wlIdle.defaultSeat(gdkDisplayGetDefault()); gdk != 0 {
		seat = wlIdle.seat(gdk)
	}
	if seat == 0 {
		logging.Errorf("nsgo: an idle watch needs a seat, which the compositor has none of")
		return
	}
	// Version 2 can leave out the apps that keep the screen on, as IdleTime does elsewhere.
	get := uint32(1)
	if s.version >= 2 {
		get = 2
	}
	notification := wlClient.marshal(s.notifier, get, wlIdle.notification, s.version, 0,
		unsafe.SliceData([]uintptr{0, uintptr(idleTimeoutMillis(threshold)), seat}))
	if notification == 0 {
		return
	}
	s.watches[notification] = wlIdleWatch{w, id}
	wlClient.addListener(notification, &wlIdle.events[0], 0)
	wlClient.flush(s.display)
}

// idleTimeoutMillis is threshold as the protocol takes it, rounded up so that a notice never comes early.
func idleTimeoutMillis(threshold time.Duration) uint32 {
	millis := max(threshold, 0) / time.Millisecond
	if threshold > millis*time.Millisecond {
		millis++
	}
	return uint32(min(millis, math.MaxUint32))
}

// stopIdleWatches ends the watches of a closing window.
func (w *window) stopIdleWatches() {
	wlIdleServer.end(func(watch wlIdleWatch) bool { return watch.w == w })
}

func (s *wlIdleNotifier) end(ends func(wlIdleWatch) bool) {
	if s == nil {
		return
	}
	for notification, watch := range s.watches {
		if ends(watch) {
			delete(s.watches, notification)
			wlClient.marshal(notification, 0, nil, s.version, 1, nil)
			wlClient.flush(s.display)
		}
	}
}

func dispatchWaylandIdle() {
	if s := wlIdleServer; s != nil && wlClient.dispatch(s.display, s.queue) < 0 {
		s.close() // The connection is gone, and GDK ends the process.
	}
}

func (s *wlIdleNotifier) close() {
	s.end(func(wlIdleWatch) bool { return true })
	if s.notifier != 0 {
		wlClient.marshal(s.notifier, 0, nil, s.version, 1, nil)
	}
	if s.registry != 0 {
		wlClient.destroy(s.registry)
	}
	wlClient.destroyQueue(s.queue)
	wlIdleServer = nil
}
