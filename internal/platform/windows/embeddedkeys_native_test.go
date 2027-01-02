//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// hostLoops are the ways a host's message loop takes the next message.
var hostLoops = map[string]func(m *msg) bool{
	"GetMessage": func(m *msg) bool {
		r, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(m)), 0, 0, 0)
		return int32(r) > 0
	},
	"PeekMessage removing": func(m *msg) bool {
		for !peekMessage(m, 0, 0, pmRemove) {
			waitMessage.Call()
		}
		return m.Message != wmQuit
	},
	"PeekMessage then GetMessage": func(m *msg) bool {
		for !peekMessage(m, 0, 0, pmNoRemove) {
			waitMessage.Call()
		}
		r, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(m)), 0, 0, 0)
		return int32(r) > 0
	},
}

var embeddedHostActive atomic.Int32

// startHost opens a plain Win32 window, with a message loop of its own that takes messages with next, and an NSGo view of app in it, which has the keyboard. The function it returns runs one on the host's thread.
func startHost(t *testing.T, off bool, next func(m *msg) bool, app func(*core.Scope) core.Node) (host uintptr, view *View, run func(func())) {
	t.Helper()
	return startHostWith(t, off, next, app, 5*time.Second, uiThreadStopTimeout)
}

func startHostWith(t *testing.T, off bool, next func(m *msg) bool, app func(*core.Scope) core.Node, taskTimeout, stopTimeout time.Duration) (host uintptr, view *View, run func(func())) {
	t.Helper()
	const wmTask = 0x8000 + 99 // WM_APP
	var (
		mu      sync.Mutex
		tasks   []func()
		closing bool
		hwnd    uintptr
		tid     uintptr
	)
	ready, done := make(chan error, 1), make(chan struct{})
	var createdView *View
	embeddedHostActive.Add(1)
	go func() {
		runtime.LockOSThread()
		defer func() {
			embeddedHostActive.Add(-1)
			close(done)
		}()
		threadID, _, _ := getCurrentThreadID.Call()
		mu.Lock()
		tid = threadID
		mu.Unlock()

		instance, _, _ := getModuleHandleW.Call(0)
		className := wide("NsgoPlainHost")
		wc := wndClassEx{WndProc: defWindowProcW.Addr(), Instance: instance, ClassName: className}
		wc.Size = uint32(unsafe.Sizeof(wc))
		registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		h, _, _ := createWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(wide("nsgo-plain-host"))),
			0x00CF0000, 100, 100, 480, 240, 0, 0, instance, 0) // WS_OVERLAPPEDWINDOW
		if h == 0 {
			ready <- errors.New("could not create plain host window")
			return
		}
		mu.Lock()
		hwnd = h
		mu.Unlock()
		var v *View
		closed := false
		closeHost := func() {
			if closed {
				return
			}
			closed = true
			if v != nil {
				v.Close()
			}
			if ok, _, _ := isWindow.Call(h); ok != 0 {
				destroyWindow.Call(h)
			}
			postQuitMessage.Call(0)
		}
		defer func() {
			if v != nil {
				v.Close()
			}
			if ok, _, _ := isWindow.Call(h); ok != 0 {
				destroyWindow.Call(h)
			}
		}()

		if off {
			immAssociateContextEx.Call(h, 0, 0)
		}
		showWindow.Call(h, swShow)
		var err error
		if v, err = NewView(app, Options{Parent: h}); err != nil {
			ready <- err
			return
		}
		createdView = v
		setWindowPos.Call(v.Handle(), 0, 0, 0, 440, 180, swpNoActivate|swpNoZOrder)
		setForegroundWindow.Call(h)
		setFocus.Call(v.Handle())
		ready <- nil

		drain := func() bool {
			for {
				mu.Lock()
				if closing {
					tasks = nil
					mu.Unlock()
					closeHost()
					return false
				}
				if len(tasks) == 0 {
					mu.Unlock()
					return true
				}
				fn := tasks[0]
				tasks[0] = nil
				tasks = tasks[1:]
				mu.Unlock()
				fn()
			}
		}
		var m msg
		serveLoop(func() bool {
			if !drain() {
				return false
			}
			if !next(&m) {
				return false
			}
			if m.Hwnd == h && m.Message == wmTask {
				return drain()
			}
			translateMessage.Call(uintptr(unsafe.Pointer(&m)))
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
			return true
		})
	}()
	// Register cleanup before waiting for startup so even a failed or slow start
	// waits for the host thread to exit before the next case starts.
	t.Cleanup(func() {
		stopUIThread(t, "the embedded host's thread", done,
			func() {
				mu.Lock()
				closing = true
				tasks = nil
				h, id := hwnd, tid
				mu.Unlock()
				if h != 0 {
					if ok, _, _ := postMessageW.Call(h, wmTask, 0, 0); ok != 0 {
						return
					}
				}
				if id != 0 {
					postThreadMessageW.Call(id, wmQuit, 0, 0)
				}
			},
			func() {
				mu.Lock()
				h, id := hwnd, tid
				mu.Unlock()
				if h != 0 {
					if ok, _, _ := isWindow.Call(h); ok != 0 {
						postMessageW.Call(h, wmTask, 0, 0)
						return
					}
				}
				if id != 0 {
					postThreadMessageW.Call(id, wmQuit, 0, 0)
				}
			},
			0, stopTimeout,
		)
	})
	startTimeout := max(stopTimeout, 10*time.Second)
	select {
	case err := <-ready:
		if err != nil {
			t.Fatal(err)
		}
	case <-done:
		t.Fatal("the host's thread exited before starting")
	case <-time.After(startTimeout):
		t.Fatal("the host's thread did not start")
	}
	mu.Lock()
	host = hwnd
	mu.Unlock()
	view = createdView
	run = func(fn func()) {
		t.Helper()
		ran := make(chan struct{})
		mu.Lock()
		if closing {
			mu.Unlock()
			t.Fatal("the host's thread is closing")
		}
		tasks = append(tasks, func() { defer close(ran); fn() })
		mu.Unlock()
		postMessageW.Call(host, wmTask, 0, 0)
		select {
		case <-ran:
		case <-done:
			t.Fatal("the host's thread exited before answering")
		case <-time.After(taskTimeout):
			t.Fatal("the host's thread did not answer")
		}
	}
	return host, view, run
}

// TestEmbeddedHostStopsLateAndHungThreads checks that startHost's cleanup
// waits for a late host thread to exit before the next case starts, and stops
// the test run with a clear message if a host thread never exits (#7748).
func TestEmbeddedHostStopsLateAndHungThreads(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("late-answer", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, executable,
			"-test.run=^TestEmbeddedHost(Late|Survivor)Child$", "-test.v", "-test.timeout=45s")
		cmd.Env = append(os.Environ(), "NSGO_WIN_EMBEDDED_HOST_CASE=late")
		out, err := cmd.CombinedOutput()
		text := string(out)
		if err == nil {
			t.Fatalf("expected first child to fail on task timeout, got pass:\n%s", text)
		}
		if !strings.Contains(text, "the host's thread did not answer") {
			t.Fatalf("missing timeout failure:\n%s", text)
		}
		if !strings.Contains(text, "PASS: TestEmbeddedHostSurvivorChild") {
			t.Fatalf("survivor child did not pass after late host thread exited:\n%s", text)
		}
	})
	t.Run("hung-thread", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, executable,
			"-test.run=^TestEmbeddedHost(Hung|Survivor)Child$", "-test.v", "-test.timeout=45s")
		cmd.Env = append(os.Environ(), "NSGO_WIN_EMBEDDED_HOST_CASE=hung")
		out, err := cmd.CombinedOutput()
		text := string(out)
		if err == nil {
			t.Fatalf("expected hung host thread to stop the test run, got pass:\n%s", text)
		}
		if !strings.Contains(text, "did not exit within 200ms; stopping test run so no second UI thread runs beside it") {
			t.Fatalf("missing clear stop message:\n%s", text)
		}
		if strings.Contains(text, "TestEmbeddedHostSurvivorChild") {
			t.Fatalf("subsequent test ran beside a hung embedded host thread:\n%s", text)
		}
	})
}

func TestEmbeddedHostLateChild(t *testing.T) {
	if os.Getenv("NSGO_WIN_EMBEDDED_HOST_CASE") != "late" {
		t.Skip("subprocess helper")
	}
	_, _, run := startHostWith(t, false, hostLoops["GetMessage"], func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: driver.Pt(100), Height: driver.Pt(40)}}
	}, 50*time.Millisecond, 10*time.Second)
	run(func() {
		time.Sleep(250 * time.Millisecond)
	})
}

func TestEmbeddedHostHungChild(t *testing.T) {
	if os.Getenv("NSGO_WIN_EMBEDDED_HOST_CASE") != "hung" {
		t.Skip("subprocess helper")
	}
	block := make(chan struct{})
	_, _, run := startHostWith(t, false, hostLoops["GetMessage"], func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: driver.Pt(100), Height: driver.Pt(40)}}
	}, 50*time.Millisecond, 200*time.Millisecond)
	run(func() {
		<-block
	})
}

func TestEmbeddedHostSurvivorChild(t *testing.T) {
	if os.Getenv("NSGO_WIN_EMBEDDED_HOST_CASE") == "" {
		t.Skip("subprocess helper")
	}
	if n := embeddedHostActive.Load(); n != 0 {
		t.Fatalf("previous embedded host thread is still running (%d active)", n)
	}
	if n := len(windows); n != 0 {
		t.Fatalf("previous embedded host left %d windows registered", n)
	}
	_, _, run := startHost(t, false, hostLoops["GetMessage"], func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: driver.Pt(100), Height: driver.Pt(40)}}
	})
	var ok bool
	run(func() { ok = true })
	if !ok {
		t.Fatal("survivor host did not run task")
	}
}

// TestEmbeddedInputMethodComposesFromTheFirstKey is TestInputMethodComposesFromTheFirstKey in a view embedded in a plain Win32 window, whose own input method is on or off, for each way its loop takes messages.
func TestEmbeddedInputMethodComposesFromTheFirstKey(t *testing.T) {
	if testing.Short() {
		t.Skip("types with the keyboard")
	}
	if !hasVisibleDesktop() || !richEditAvailable() {
		t.Skip("needs a visible desktop and RichEdit")
	}
	for _, by := range []string{"focus", "typing"} {
		for _, off := range []bool{false, true} {
			for loop, next := range hostLoops {
				t.Run(fmt.Sprintf("%s/host off=%v/%s", by, off, loop), func(t *testing.T) {
					var mu sync.Mutex
					var events []string
					add := func(e string) { mu.Lock(); events = append(events, e); mu.Unlock() }
					host, view, run := startHost(t, off, next, func(cx *core.Scope) core.Node {
						ref := new(core.Ref)
						if by == "typing" {
							cx.FocusOnTyping(ref)
						}
						return core.Input{Ref: ref, Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(30)},
							OnChange: func(string) { add("change") },
							OnCompositionChange: func(c core.Composition) {
								if c.Composing {
									add("compose")
								} else {
									add("end")
								}
							}}
					})
					time.Sleep(600 * time.Millisecond) // the window's own activation is over
					if front, _, _ := getForegroundWindow.Call(); front != host {
						t.Skip("the window is not in front")
					}
					var active, native bool
					run(func() {
						active = inputMethodActive()
						if by == "focus" {
							for _, v := range view.w.views {
								if v != nil && v.field != nil {
									view.w.setFocus(v.field)
								}
							}
						}
					})
					if !active {
						t.Skip("no input method")
					}
					tapKeys(30*time.Millisecond, 'N', 'I')
					time.Sleep(400 * time.Millisecond)
					mu.Lock()
					got := strings.Join(events, ",")
					mu.Unlock()
					var target uintptr
					run(func() {
						native = typesNative(view.w)
						registration, _ := rawInputRegistration(rawKeyboardUsage)
						target = registration.Target
					})
					tapKeys(0, vkEscape) // drops what is composed
					time.Sleep(50 * time.Millisecond)
					if target != 0 {
						t.Error("the view still hears the keyboard's raw input")
					}
					if !native {
						t.Skip("the input method types Latin letters")
					}
					if !strings.HasPrefix(got, "compose") || strings.Contains(got, "change") {
						t.Errorf("typing two letters gave %q, want one composition still open", got)
					}
				})
			}
		}
	}
}

// TestEmbeddedWaitOpensTheInputMethod focuses a field and holds the host's loop as a key does, and checks that the input method the desktop has on opens meanwhile: one that opens later drops the keys it has taken by then.
func TestEmbeddedWaitOpensTheInputMethod(t *testing.T) {
	if !hasVisibleDesktop() || !richEditAvailable() {
		t.Skip("needs a visible desktop and RichEdit")
	}
	host, view, run := startHost(t, false, hostLoops["GetMessage"], func(cx *core.Scope) core.Node {
		return core.Input{Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(30)}}
	})
	time.Sleep(600 * time.Millisecond) // the window's own activation is over
	if front, _, _ := getForegroundWindow.Call(); front != host {
		t.Skip("the window is not in front")
	}
	var waited bool
	var before, after uintptr
	run(func() {
		w := view.w
		if !inputMethodActive() {
			return
		}
		status := func(open *uintptr) func(uintptr) {
			return func(himc uintptr) { *open, _, _ = immGetOpenStatus.Call(himc) }
		}
		for _, v := range w.views {
			if v != nil && v.field != nil {
				w.setFocus(v.field)
			}
		}
		waited = imeSwitch.w == w
		w.withContext(status(&before))
		w.waitForInputMethod()
		w.withContext(status(&after))
	})
	if !waited {
		t.Skip("no input method to wait for")
	}
	if before != 0 || after == 0 {
		t.Errorf("the input method's open status went from %d to %d, want 0 to 1", before, after)
	}
}

// TestEmbeddedViewOpensTheInputMethodAhead checks that a view with a FocusOnTyping field has its input method opened before the first key, detached while nothing has the focus, and open at once for the field.
func TestEmbeddedViewOpensTheInputMethodAhead(t *testing.T) {
	if !hasVisibleDesktop() || !richEditAvailable() {
		t.Skip("needs a visible desktop and RichEdit")
	}
	host, view, run := startHost(t, false, hostLoops["GetMessage"], func(cx *core.Scope) core.Node {
		ref := new(core.Ref)
		cx.FocusOnTyping(ref)
		return core.Input{Ref: ref, Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(30)}}
	})
	time.Sleep(600 * time.Millisecond) // the window's own activation, and the wait, are over
	if front, _, _ := getForegroundWindow.Call(); front != host {
		t.Skip("the window is not in front")
	}
	var active, waits, attached bool
	var open uintptr
	run(func() {
		w := view.w
		if active = inputMethodActive(); !active {
			return
		}
		w.withContext(func(uintptr) { attached = true })
		w.setFocus(w.view(w.typing).field)
		waits = imeSwitch.w == w
		w.withContext(func(himc uintptr) { open, _, _ = immGetOpenStatus.Call(himc) })
	})
	if !active {
		t.Skip("no input method")
	}
	if attached {
		t.Error("the input method stays attached with nothing focused")
	}
	if waits || open == 0 {
		t.Errorf("as the field takes the focus the keys wait: %v, open status %d, want no wait and 1", waits, open)
	}
}

// TestEmbeddedViewHearsRawKeysOnlyWhileItWaits checks that a view with a FocusOnTyping field registers for the keyboard's raw input while it has the keyboard and no field has the focus, that it leaves the host's own registration alone, and that none is left behind.
func TestEmbeddedViewHearsRawKeysOnlyWhileItWaits(t *testing.T) {
	if !richEditAvailable() {
		t.Skip("no RichEdit")
	}
	target := func() uintptr {
		registration, ok := rawInputRegistration(rawKeyboardUsage)
		if !ok {
			t.Error("the registrations cannot be read")
		}
		return registration.Target
	}
	host, view, run := startHost(t, false, hostLoops["GetMessage"], func(cx *core.Scope) core.Node {
		ref := new(core.Ref)
		cx.FocusOnTyping(ref)
		return core.Input{Ref: ref, Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(30)}}
	})
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var ready bool
		run(func() { ready = view.w.typing != 0 })
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the view did not mount")
		}
	}
	run(func() {
		w := view.w
		check := func(when string, want uintptr) {
			t.Helper()
			if got := target(); got != want {
				t.Errorf("%s, raw keys go to %#x, want %#x", when, got, want)
			}
		}
		setFocus.Call(host)
		check("without the keyboard", 0)
		setFocus.Call(w.hwnd)
		if focus, _, _ := getFocus.Call(); focus != w.hwnd {
			t.Error("the view did not take the keyboard")
			return
		}
		check("waiting for a key", w.hwnd)
		w.setFocus(w.view(w.typing).field)
		w.imeSettled()
		check("with the field focused", 0)
		w.setFocus(nil)
		check("waiting again", w.hwnd)
		setFocus.Call(host)
		check("without the keyboard again", 0)

		hosts := rawInputDevice{UsagePage: rawInputPage, Usage: rawKeyboardUsage, Target: host}
		if !setRawInput(hosts) {
			t.Error("the host cannot register")
		}
		setFocus.Call(w.hwnd)
		check("with the host's own registration", host)
		setFocus.Call(host)
		check("after it", host)
		hosts.Flags, hosts.Target = ridevRemove, 0
		setRawInput(hosts)

		setFocus.Call(w.hwnd)
		check("before the view closes", w.hwnd)
		view.Close()
		check("after the view closed", 0)
	})
}
