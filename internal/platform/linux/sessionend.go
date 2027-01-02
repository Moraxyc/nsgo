//go:build linux && !android

package linux

import (
	"os"
	ossignal "os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/logging"
)

// The desktop portal reports a session's end (session.go) only where its
// backend hears of one: under GNOME and a recent KDE Plasma. Elsewhere it
// offers the same monitor and says forever that the session runs. So the app
// also hears, in the order an ending session sends them:
//
//   - the session manager of GNOME's protocol, which Cinnamon and MATE serve
//     too, or Xfce's, which asks each registered client before it ends;
//   - logind, before the computer shuts down or restarts, whatever the desktop,
//     held up by a delay lock until the app has cleaned up;
//   - SIGTERM, with which systemd ends a session's or a service's processes.
//
// The first to arrive ends the app, and the rest find it ending.

// sessionManager is a session manager's D-Bus interface: clients register on
// iface and hear the session end on client, at the path registering returns.
type sessionManager struct{ name, path, iface, client string }

var sessionManagers = []sessionManager{
	{sessionManagerName, sessionManagerPath, sessionManagerIface, "org.gnome.SessionManager.ClientPrivate"},
	{"org.xfce.SessionManager", "/org/xfce/SessionManager", "org.xfce.Session.Manager", "org.xfce.Session.Client"},
}

// inhibitStates is the version of the portal's Inhibit that reports the session's state.
const inhibitStates = 3

// terminateGrace is how long SIGTERM leaves the app to end itself: OnQuit's
// bounded work and the surfaces' teardown, well within the 90 seconds systemd
// waits before it kills.
const terminateGrace = 5 * time.Second

var (
	variantGetHandle func(v uintptr) int32
	unixFDListGet    func(list uintptr, index int32, err *uintptr) int32
	bindSessionEnd   = sync.OnceFunc(func() {
		bindSession()
		bindPermissions()
		purego.RegisterLibFunc(&variantGetHandle, glibLib, "g_variant_get_handle")
		purego.RegisterLibFunc(&unixFDListGet, gioLib, "g_unix_fd_list_get")
	})
	cbSessionClient = sync.OnceValue(func() uintptr { return purego.NewCallback(sessionClientSignal) })
	cbShutdown      = sync.OnceValue(func() uintptr { return purego.NewCallback(shutdownSignal) })
)

// sessionClient is the app as its session manager knows it.
type sessionClient struct {
	manager sessionManager
	bus     uintptr
	path    string
	sub     uint32
}

// shutdownWatch is logind's notice of a shutdown and the lock that delays it.
type shutdownWatch struct {
	bus  uintptr
	sub  uint32
	lock *os.File
}

// watchSessionManager registers the app with the session manager, unless the
// portal reports the session's end for it.
func (w *window) watchSessionManager() {
	bindSessionEnd()
	portalQueue().enqueue(func() {
		bus := sessionBus()
		if bus == 0 {
			return
		}
		for _, m := range sessionManagers {
			if !hasNameOwner(bus, m.name) || m.name == sessionManagerName && portalReportsSession(bus, w.opts.ID) {
				continue
			}
			reply, err := dbusTry(bus, m.name, m.path, m.iface, "RegisterClient", gVariantNewString(cstr(w.opts.ID)), gVariantNewString(cstr("")))
			if err != nil {
				logging.Errorf("nsgo: the session manager did not register the app, which will not hear the session end: %v", err)
				continue
			}
			path := portalTupleText(reply, 0)
			gVariantUnref(reply)
			if path == "" {
				continue
			}
			w.post(func() {
				c := &sessionClient{manager: m, bus: bus, path: path}
				if w.closing.Load() {
					c.unregister()
					return
				}
				w.sessionClient = c
				c.sub = gDBusConnectionSignalSubscribe(bus, cstr(m.name), cstr(m.client), nil, cstr(path), nil, 0, cbSessionClient(), w.handle, 0)
			})
			return
		}
	})
}

// portalReportsSession reports whether the portal hears GNOME's session end.
// Its GTK backend, which GNOME uses, asks the session manager only where
// GNOME's screen saver runs as well.
func portalReportsSession(bus uintptr, appID string) bool {
	if !hasNameOwner(bus, "org.gnome.ScreenSaver") {
		return false
	}
	portal := portalBus(appID)
	if portal == 0 {
		return false
	}
	version, ok := queryPortalInterfaceVersion(portal, inhibitPortal)
	return ok && version >= inhibitStates
}

// call sends the session manager a request without waiting for its reply.
func (c *sessionClient) call(path, iface, method string, args ...uintptr) {
	gDBusConnectionCall(c.bus, cstr(c.manager.name), cstr(path), cstr(iface), cstr(method),
		gVariantNewTuple(&args[0], uintptr(len(args))), 0, 0, -1, 0, 0, 0)
}

func (c *sessionClient) unregister() {
	if c.sub != 0 {
		gDBusConnectionSignalUnsubscribe(c.bus, c.sub)
		c.sub = 0
	}
	c.call(c.manager.path, c.manager.iface, "UnregisterClient", gVariantNewObjectPath(cstr(c.path)))
}

func sessionClientSignal(conn, sender, path, iface, signal, params, data uintptr) {
	w := windowOf(data)
	if w == nil || w.sessionClient == nil || w.closing.Load() {
		return
	}
	c := w.sessionClient
	switch goString(signal) {
	case "QueryEndSession": // Answer at once, as the user may still cancel the logout.
		c.call(c.path, c.manager.client, "EndSessionResponse", gVariantNewBoolean(1), gVariantNewString(cstr("")))
	case "EndSession", "Stop": // Leaving the bus, or unregistering, tells the manager that the app is done.
		w.shutdown(true)
	}
}

// watchShutdown has logind tell the app before the computer shuts down or
// restarts and wait, for as long as its InhibitDelayMaxSec allows, until the
// app has cleaned up. It never holds up a shutdown the app has not heard of.
func (w *window) watchShutdown() {
	bindSessionEnd()
	portalQueue().enqueue(func() {
		bus, err := systemBus()
		if err != nil || !hasNameOwner(bus, logindBusName) {
			return
		}
		w.post(func() {
			if w.closing.Load() {
				return
			}
			s := &shutdownWatch{bus: bus}
			w.shutdownWatch = s
			s.sub = gDBusConnectionSignalSubscribe(bus, cstr(logindBusName), cstr(logindInterface), cstr("PrepareForShutdown"),
				cstr(logindObjPath), nil, 0, cbShutdown(), w.handle, 0)
			name := w.opts.Name
			if name == "" {
				name = w.opts.ID
			}
			portalQueue().enqueue(func() {
				lock := delayShutdown(bus, name)
				w.post(func() {
					if lock != nil && (w.shutdownWatch != s || w.closing.Load()) {
						lock.Close()
						return
					}
					s.lock = lock
				})
			})
		})
	})
}

// delayShutdown takes logind's delay lock on shutting down, nil when refused:
// the app then still hears of a shutdown but may not get to finish.
func delayShutdown(bus uintptr, name string) *os.File {
	if name == "" {
		name = "NSGo"
	}
	args := [4]uintptr{gVariantNewString(cstr("shutdown")), gVariantNewString(cstr(name)),
		gVariantNewString(cstr("Saves its state before the computer shuts down")), gVariantNewString(cstr("delay"))}
	var fds, gerr uintptr
	reply := gDBusConnectionCallWithUnixFDListSync(bus, cstr(logindBusName), cstr(logindObjPath), cstr(logindInterface), cstr("Inhibit"),
		gVariantNewTuple(&args[0], 4), 0, 0, systemCallTimeout, 0, &fds, 0, &gerr)
	if gerr != 0 {
		gErrorFree(gerr)
	}
	defer gVariantUnrefNonZero(reply)
	if fds == 0 {
		return nil
	}
	defer gObjectUnref(fds)
	if reply == 0 {
		return nil
	}
	handle := gVariantGetChildValue(reply, 0)
	defer gVariantUnref(handle)
	fd := unixFDListGet(fds, variantGetHandle(handle), nil)
	if fd < 0 {
		return nil
	}
	return os.NewFile(uintptr(fd), "shutdown lock")
}

func shutdownSignal(conn, sender, path, iface, signal, params, data uintptr) {
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return
	}
	start := gVariantGetChildValue(params, 0)
	defer gVariantUnref(start)
	if permVariantGetBool(start) != 0 {
		w.shutdown(true)
	}
}

func (w *window) unwatchSessionEnd() {
	if c := w.sessionClient; c != nil {
		w.sessionClient = nil
		c.unregister()
	}
	if s := w.shutdownWatch; s != nil {
		w.shutdownWatch = nil
		gDBusConnectionSignalUnsubscribe(s.bus, s.sub)
		if s.lock != nil {
			s.lock.Close()
		}
	}
}

// watchTermination calls quit on the first SIGTERM. The signal ends the process
// as it would have before when the app has not ended within grace, and at once
// when sent again, so a hung app still goes. An app started with the signal
// ignored ignores it still.
func watchTermination(grace time.Duration, quit func()) (stop func()) {
	if ossignal.Ignored(syscall.SIGTERM) {
		return func() {}
	}
	terminate := make(chan os.Signal, 1)
	done := make(chan struct{})
	ossignal.Notify(terminate, syscall.SIGTERM)
	go func() {
		select {
		case <-done:
			return
		case <-terminate:
		}
		ossignal.Stop(terminate)
		quit()
		select {
		case <-done:
		case <-time.After(grace):
			syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}
	}()
	return sync.OnceFunc(func() {
		ossignal.Stop(terminate)
		close(done)
	})
}
