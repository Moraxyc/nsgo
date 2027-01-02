//go:build linux && !android

package linux

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
)

const (
	gnomeSessionXML = `<node><interface name="org.gnome.SessionManager">
		<method name="RegisterClient"><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="o" direction="out"/></method>
		<method name="UnregisterClient"><arg type="o" direction="in"/></method>
	</interface><interface name="org.gnome.SessionManager.ClientPrivate">
		<method name="EndSessionResponse"><arg type="b" direction="in"/><arg type="s" direction="in"/></method>
	</interface></node>`
	xfceSessionXML = `<node><interface name="org.xfce.Session.Manager">
		<method name="RegisterClient"><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="o" direction="out"/></method>
		<method name="UnregisterClient"><arg type="o" direction="in"/></method>
	</interface><interface name="org.xfce.Session.Client">
		<method name="EndSessionResponse"><arg type="b" direction="in"/><arg type="s" direction="in"/></method>
	</interface></node>`
	logindXML = `<node><interface name="org.freedesktop.login1.Manager">
		<method name="Inhibit"><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="h" direction="out"/></method>
	</interface></node>`
)

// endingApp is a window whose handlers say how it ends. Its forced quit cannot
// be canceled, and its cleanup still holds what delays the session.
type endingApp struct {
	w       *window
	cleanup chan string
}

func startEndingApp(t *testing.T, held func() bool) *endingApp {
	a := &endingApp{cleanup: make(chan string, 4)}
	forced := false
	a.w = startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.OnQuitRequest(func(q *core.QuitRequest) {
			q.Cancel()
			forced = q.Forced() && !q.Canceled()
		})
		cx.OnQuit(func(context.Context) {
			switch {
			case !forced:
				a.cleanup <- "no forced request came before cleanup"
			case held != nil && !held():
				a.cleanup <- "the shutdown lock was gone before cleanup"
			default:
				a.cleanup <- ""
			}
		})
		return core.Text{Content: "Session"}
	}, Options{ID: "dev.nsgo.session", Title: "Session", Width: 200, Height: 100})
	return a
}

func (a *endingApp) ends(t *testing.T) {
	t.Helper()
	select {
	case why := <-a.cleanup:
		if why != "" {
			t.Fatal(why)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the session's end did not run cleanup")
	}
}

func (a *endingApp) runs(t *testing.T, what string) {
	t.Helper()
	// The signal is handled on the loop's turns before this call's.
	time.Sleep(100 * time.Millisecond)
	a.w.onLoop(t, func() {})
	if len(a.cleanup) != 0 {
		t.Fatalf("%s ended the app", what)
	}
}

// serve exports each interface of xml at the path it names on bus and owns name.
func serve(t *testing.T, w *window, name, xml string, paths map[string]string, call func(method string, params, invocation uintptr)) {
	t.Helper()
	owned := make(chan struct{}, 1)
	w.onLoop(t, func() {
		trayBind()
		bindSessionEnd()
		bus := sessionBus()
		info := gDBusNodeInfoNewForXML(cstr(xml), nil)
		vtable := &gDBusInterfaceVTable{MethodCall: purego.NewCallback(func(conn, sender, path, iface, method, params, invocation, data uintptr) {
			call(goString(method), params, invocation)
		})}
		for iface, path := range paths {
			if gDBusConnectionRegisterObject(bus, cstr(path), gDBusNodeInfoLookupInterface(info, cstr(iface)), vtable, 0, 0, nil) == 0 {
				t.Errorf("could not export %s", iface)
			}
		}
		gBusOwnNameOnConnection(bus, cstr(name), 0, purego.NewCallback(func(conn, name, data uintptr) { owned <- struct{}{} }), 0, 0, 0)
	})
	select {
	case <-owned:
	case <-time.After(5 * time.Second):
		t.Fatalf("could not own %s", name)
	}
}

func emit(t *testing.T, w *window, path, iface, signal, signature, args string) {
	t.Helper()
	w.onLoop(t, func() {
		if gDBusConnectionEmitSignal(sessionBus(), nil, cstr(path), cstr(iface), cstr(signal), portalVariant(signature, args), nil) == 0 {
			t.Errorf("could not emit %s", signal)
		}
	})
}

func testSessionManagerEnd(t *testing.T, manager sessionManager, xml, last string) {
	if testing.Short() {
		t.Skip("opens a GTK window")
	}
	if !onPrivateBus(t) {
		return
	}
	a := startEndingApp(t, nil)
	const client = "/dev/nsgo/SessionClient1"
	registered, answered := make(chan string, 1), make(chan struct{}, 1)
	serve(t, a.w, manager.name, xml, map[string]string{manager.iface: manager.path, manager.client: client}, func(method string, params, invocation uintptr) {
		switch method {
		case "RegisterClient":
			path := gVariantNewObjectPath(cstr(client))
			gDBusMethodInvocationReturnValue(invocation, gVariantNewTuple(&path, 1))
			registered <- portalTupleText(params, 0)
		case "EndSessionResponse":
			returnTray(invocation)
			answered <- struct{}{}
		default:
			returnTray(invocation)
		}
	})
	a.w.onLoop(t, a.w.watchSessionManager)
	wait := func(what string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			ready := false
			a.w.onLoop(t, func() { ready = a.w.sessionClient != nil })
			if ready {
				return
			}
		}
		t.Fatal(what)
	}
	wait("the app did not register with the session manager")
	if id := <-registered; id != "dev.nsgo.session" {
		t.Fatalf("registered as %q", id)
	}
	emit(t, a.w, client, manager.client, "QueryEndSession", "(u)", "(uint32 0,)")
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not answer QueryEndSession")
	}
	emit(t, a.w, client, manager.client, "CancelEndSession", "()", "()")
	emit(t, a.w, client+"0", manager.client, last, "()", "()")
	a.runs(t, "a canceled logout or another client's end")
	emit(t, a.w, client, manager.client, last, "()", "()")
	a.ends(t)
}

// A desktop whose portal never reports Ending tells the clients its session
// manager knows (#5666).
func TestGNOMESessionManagerEndForcesQuit(t *testing.T) {
	testSessionManagerEnd(t, sessionManagers[0], gnomeSessionXML, "EndSession")
}

func TestXfceSessionManagerEndForcesQuit(t *testing.T) {
	testSessionManagerEnd(t, sessionManagers[1], xfceSessionXML, "Stop")
}

// logind waits for the app's delay lock, which goes once the app has cleaned
// up. logind here is a fake on a bus of the test's own (onPrivateBus).
func TestShutdownForcesQuitUnderADelayLock(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a GTK window")
	}
	if !onPrivateBus(t) {
		return
	}
	// The lock is the write end of a pipe, whose reader sees it close.
	var pipe [2]int
	if err := syscall.Pipe2(pipe[:], syscall.O_CLOEXEC|syscall.O_NONBLOCK); err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(pipe[0])
	held := func() bool {
		_, err := syscall.Read(pipe[0], make([]byte, 1))
		return err == syscall.EAGAIN
	}
	a := startEndingApp(t, held)
	locked := make(chan string, 1)
	serve(t, a.w, logindBusName, logindXML, map[string]string{logindInterface: logindObjPath}, func(method string, params, invocation uintptr) {
		var newFDList func() uintptr
		var appendFD func(list uintptr, fd int32, err *uintptr) int32
		var newHandle func(int32) uintptr
		var returnFDs func(invocation, params, fds uintptr)
		purego.RegisterLibFunc(&newFDList, gioLib, "g_unix_fd_list_new")
		purego.RegisterLibFunc(&appendFD, gioLib, "g_unix_fd_list_append")
		purego.RegisterLibFunc(&newHandle, glibLib, "g_variant_new_handle")
		purego.RegisterLibFunc(&returnFDs, gioLib, "g_dbus_method_invocation_return_value_with_unix_fd_list")
		fds := newFDList()
		handle := newHandle(appendFD(fds, int32(pipe[1]), nil))
		syscall.Close(pipe[1])
		returnFDs(invocation, gVariantNewTuple(&handle, 1), fds)
		gObjectUnref(fds)
		locked <- portalTupleText(params, 0) + " " + portalTupleText(params, 3)
	})
	a.w.onLoop(t, a.w.watchShutdown)
	select {
	case got := <-locked:
		if got != "shutdown delay" {
			t.Fatalf("took the lock %q, want shutdown delay", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the app took no delay lock")
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		ready := false
		a.w.onLoop(t, func() { ready = a.w.shutdownWatch != nil && a.w.shutdownWatch.lock != nil })
		if ready {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the app did not keep the lock")
		}
	}
	emit(t, a.w, logindObjPath, logindInterface, "PrepareForShutdown", "(b)", "(false,)")
	a.runs(t, "a canceled shutdown")
	emit(t, a.w, logindObjPath, logindInterface, "PrepareForShutdown", "(b)", "(true,)")
	a.ends(t)
	for end := time.Now().Add(5 * time.Second); held(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the app still delays the shutdown after its cleanup")
		}
	}
}

func TestTerminationForcesQuit(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a GTK window")
	}
	a := startEndingApp(t, nil)
	defer watchTermination(time.Minute, func() { a.w.post(func() { a.w.shutdown(true) }) })()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	a.ends(t)
}

// An app that does not end still goes: after the grace, and at a second signal.
func TestTerminationEndsAHungApp(t *testing.T) {
	const child = "NSGO_TEST_TERMINATION"
	if grace := os.Getenv(child); grace != "" {
		d, _ := time.ParseDuration(grace)
		watchTermination(d, func() { os.Stdout.WriteString("quit\n") })
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
		time.Sleep(20 * time.Second)
		return
	}
	for _, grace := range []string{"100ms", "1h"} {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), child+"="+grace)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line := make([]byte, 5)
		if _, err := out.Read(line); err != nil || !strings.HasPrefix(string(line), "quit") {
			t.Errorf("grace %s: the signal asked for no quit: %q %v", grace, line, err)
		}
		start := time.Now()
		if grace == "1h" {
			cmd.Process.Signal(syscall.SIGTERM)
		}
		cmd.Wait()
		if status := cmd.ProcessState.Sys().(syscall.WaitStatus); !status.Signaled() || status.Signal() != syscall.SIGTERM || time.Since(start) > 10*time.Second {
			t.Errorf("grace %s: ended with %v after %v, want SIGTERM", grace, cmd.ProcessState, time.Since(start))
		}
	}
}
