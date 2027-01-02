//go:build linux && !android

package linux

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
)

// fakeSecretPortal serves the Secret portal on the private bus from a thread and a main context of its own. It answers each request delay after it came, with secret, or never when delay is negative.
// The returned function makes subsequent calls fail with a D-Bus error.
func fakeSecretPortal(t *testing.T, secret string, delay *atomic.Int64) func(name, detail string) {
	t.Helper()
	type failure struct{ name, detail string }
	var reject atomic.Pointer[failure]
	var (
		message     func(uintptr) uintptr
		fdList      func(uintptr) uintptr
		fdAt        func(uintptr, int32, *uintptr) int32
		handleValue func(uintptr) int32
	)
	purego.RegisterLibFunc(&message, gioLib, "g_dbus_method_invocation_get_message")
	purego.RegisterLibFunc(&fdList, gioLib, "g_dbus_message_get_unix_fd_list")
	purego.RegisterLibFunc(&fdAt, gioLib, "g_unix_fd_list_get")
	purego.RegisterLibFunc(&handleValue, glibLib, "g_variant_get_handle")
	const xml = `<node><interface name="org.freedesktop.portal.Secret">
		<method name="RetrieveSecret"><arg type="h" direction="in"/><arg type="a{sv}" direction="in"/><arg type="o" direction="out"/></method>
	</interface></node>`
	owned, stopped := make(chan struct{}), make(chan struct{})
	var stop atomic.Bool
	go func() {
		defer close(stopped)
		withOwnMainContext(func(own uintptr) {
			bus := trayConnection()
			if bus == 0 {
				t.Error("no private bus")
				close(owned)
				return
			}
			defer closeTrayConnection(bus)
			info := gDBusNodeInfoNewForXML(cstr(xml), nil)
			vtable := &gDBusInterfaceVTable{MethodCall: purego.NewCallback(func(conn, sender, path, iface, method, params, invocation, data uintptr) {
				if err := reject.Load(); err != nil {
					gDBusMethodInvocationReturnDBusError(invocation, cstr(err.name), cstr(err.detail))
					return
				}
				handle, options := gVariantGetChildValue(params, 0), gVariantGetChildValue(params, 1)
				fd := fdAt(fdList(message(invocation)), handleValue(handle), nil)
				client := goString(sender)
				request := portalRequestPathForSender(client, portalLookupText(options, "handle_token"))
				gVariantUnref(handle)
				gVariantUnref(options)
				reply := gVariantNewObjectPath(cstr(request))
				gDBusMethodInvocationReturnValue(invocation, gVariantNewTuple(&reply, 1))
				after := time.Duration(delay.Load())
				if after < 0 {
					syscall.Close(int(fd))
					return
				}
				time.AfterFunc(after, func() {
					syscall.Write(int(fd), []byte(secret))
					syscall.Close(int(fd))
					gDBusConnectionEmitSignal(conn, cstr(client), cstr(request), cstr(portalRequestIface), cstr("Response"), portalVariant("(ua{sv})", "(uint32 0, {})"), nil)
				})
			})}
			if gDBusConnectionRegisterObject(bus, cstr(portalSecretPath), gDBusNodeInfoLookupInterface(info, cstr(portalSecretIface)), vtable, 0, 0, nil) == 0 {
				t.Error("could not register the test portal")
			}
			gBusOwnNameOnConnection(bus, cstr(globalShortcutName), 0, purego.NewCallback(func(conn, name, data uintptr) { close(owned) }), 0, 0, 0)
			for !stop.Load() {
				if gMainContextIteration(own, 0) == 0 {
					time.Sleep(time.Millisecond)
				}
			}
		})
	}()
	t.Cleanup(func() {
		stop.Store(true)
		<-stopped
	})
	<-owned
	return func(name, detail string) { reject.Store(&failure{name, detail}) }
}

// A desktop may run a portal without the Secret interface. With no keyring
// either, apps must be able to distinguish this from a refusal or a timeout.
func TestPortalSecretUnavailable(t *testing.T) {
	if !onPrivateBus(t, "XDG_CONFIG_HOME="+t.TempDir()) {
		return
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	bindPortalSecret()
	root := core.NewRoot(core.RootOptions{Secrets: secretStore{}})
	defer root.Dispose()
	s := root.Secrets()
	check := func(t *testing.T, wantUnavailable bool) {
		t.Helper()
		_, _, get := s.Get("account")
		for op, err := range map[string]error{"Get": get, "Set": s.Set("account", "value"), "Delete": s.Delete("account")} {
			if err == nil || errors.Is(err, core.ErrSecretsUnavailable) != wantUnavailable {
				t.Errorf("%s returned %v, want unavailable=%t", op, err, wantUnavailable)
			} else if !wantUnavailable && !strings.Contains(err.Error(), "test refusal") {
				t.Errorf("%s lost the portal error: %v", op, err)
			}
		}
	}
	// No service owns the portal name on this bus yet.
	t.Run("ServiceUnknown", func(t *testing.T) { check(t, true) })
	reject := fakeSecretPortal(t, "", new(atomic.Int64))
	const prefix = "org.freedesktop.DBus.Error."
	for _, name := range []string{"UnknownMethod", "UnknownInterface", "UnknownObject", "NameHasNoOwner"} {
		t.Run(name, func(t *testing.T) {
			reject(prefix+name, "no Secret interface")
			check(t, true)
		})
	}
	for _, name := range []string{"AccessDenied", "NoReply"} {
		t.Run(name, func(t *testing.T) {
			// The detail may quote a different error name.
			reject(prefix+name, "test refusal: "+prefix+"UnknownMethod")
			check(t, false)
		})
	}
}

// TestPortalSecretLeavesTheGTKLoopToItsThread asks the Secret portal from a goroutine while an app's loop runs. The wait must dispatch nothing of GTK's, hear an answer that comes late although nothing else wakes the loop, and give up in time when none comes.
func TestPortalSecretLeavesTheGTKLoopToItsThread(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a GTK window")
	}
	if !onPrivateBus(t, "XDG_DATA_DIRS="+t.TempDir()) {
		return
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.Text{Content: "Secrets"} }, Options{Title: "Secrets", Width: 200, Height: 100})
	var gtkThread int
	w.onLoop(t, func() {
		trayBind()
		bindLauncherEntry()
		gtkThread = syscall.Gettid()
	})
	bindPortalSecret()
	const secret = "the app's portal secret"
	want := sha256.Sum256([]byte(secret))
	var delay atomic.Int64
	fakeSecretPortal(t, secret, &delay)
	bus := portalBus("")

	type answer struct {
		key  []byte
		err  error
		took time.Duration
	}
	ask := func(t *testing.T) answer {
		t.Helper()
		got := make(chan answer, 1)
		go func() {
			start := time.Now()
			key, err := portalSecretKey(bus, "")
			got <- answer{key, err, time.Since(start)}
		}()
		select {
		case a := <-got:
			return a
		case <-time.After(8 * time.Second):
			t.Fatal("the wait for the secret did not end")
			return answer{}
		}
	}

	t.Run("sources due", func(t *testing.T) {
		delay.Store(int64(300 * time.Millisecond))
		var ran, elsewhere atomic.Int32
		var stop atomic.Bool
		tick := purego.NewCallback(func(uintptr) int32 {
			ran.Add(1)
			if syscall.Gettid() != gtkThread {
				elsewhere.Add(1)
			}
			return boolInt(!stop.Load())
		})
		w.onLoop(t, func() { gTimeoutAdd(1, tick, 0) })
		defer stop.Store(true)
		for range 5 {
			if a := ask(t); a.err != nil || !slices.Equal(a.key, want[:]) {
				t.Errorf("the key is %x, %v; want %x", a.key, a.err, want)
			}
		}
		if n := elsewhere.Load(); n > 0 || ran.Load() == 0 {
			t.Errorf("%d of %d callbacks of the GTK loop ran on another thread", n, ran.Load())
		}
	})
	time.Sleep(200 * time.Millisecond)
	t.Run("idle loop", func(t *testing.T) {
		for range 5 {
			a := ask(t)
			if a.err != nil || !slices.Equal(a.key, want[:]) {
				t.Errorf("the key is %x, %v; want %x", a.key, a.err, want)
			}
			if a.took > 2*time.Second {
				t.Errorf("an answer after 300ms was heard after %v", a.took)
			}
		}
	})
	t.Run("two at once", func(t *testing.T) {
		got := make(chan error, 2)
		for range 2 {
			go func() {
				key, err := portalSecretKey(bus, "")
				if err == nil && !slices.Equal(key, want[:]) {
					err = fmt.Errorf("the key is %x; want %x", key, want)
				}
				got <- err
			}()
		}
		for range 2 {
			select {
			case err := <-got:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("the wait for the secret did not end")
			}
		}
	})
	t.Run("no answer", func(t *testing.T) {
		delay.Store(-1)
		defer func(d time.Duration) { portalSecretTimeout = d }(portalSecretTimeout)
		portalSecretTimeout = 300 * time.Millisecond
		if a := ask(t); a.err == nil || a.took > 2*time.Second {
			t.Errorf("without an answer the wait of 300ms ended after %v with %v", a.took, a.err)
		}
	})
}
