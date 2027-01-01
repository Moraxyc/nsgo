//go:build windows

package windows

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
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

// startHost opens a plain Win32 window, with a message loop of its own that takes messages with next, and an NSGo view of app in it, which has the keyboard. The function it returns runs one on the host's thread.
func startHost(t *testing.T, off bool, next func(m *msg) bool, app func(*core.Scope) core.Node) (host uintptr, view *View, run func(func())) {
	t.Helper()
	const wmTask = 0x8000 + 99 // WM_APP
	tasks, ready, done := make(chan func(), 8), make(chan error, 1), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(done)
		instance, _, _ := getModuleHandleW.Call(0)
		className := wide("NsgoPlainHost")
		wc := wndClassEx{WndProc: defWindowProcW.Addr(), Instance: instance, ClassName: className}
		wc.Size = uint32(unsafe.Sizeof(wc))
		registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		host, _, _ = createWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(wide("nsgo-plain-host"))),
			0x00CF0000, 100, 100, 480, 240, 0, 0, instance, 0) // WS_OVERLAPPEDWINDOW
		if off {
			immAssociateContextEx.Call(host, 0, 0)
		}
		showWindow.Call(host, swShow)
		var err error
		if view, err = NewView(app, Options{Parent: host}); err != nil {
			ready <- err
			return
		}
		setWindowPos.Call(view.Handle(), 0, 0, 0, 440, 180, swpNoActivate|swpNoZOrder)
		setForegroundWindow.Call(host)
		setFocus.Call(view.Handle())
		ready <- nil
		var m msg
		for next(&m) {
			if m.Hwnd == host && m.Message == wmTask {
				(<-tasks)()
				continue
			}
			translateMessage.Call(uintptr(unsafe.Pointer(&m)))
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	run = func(fn func()) {
		ran := make(chan struct{})
		tasks <- func() { defer close(ran); fn() }
		postMessageW.Call(host, wmTask, 0, 0)
		select {
		case <-ran:
		case <-time.After(5 * time.Second):
			t.Fatal("the host's thread did not answer")
		}
	}
	t.Cleanup(func() {
		run(func() {
			view.Close()
			destroyWindow.Call(host)
			postQuitMessage.Call(0)
		})
		<-done
	})
	return host, view, run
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
