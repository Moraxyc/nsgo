//go:build windows

package windows

import (
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/engine"
)

// testThread is the single UI thread that test apps share, as one app's
// windows do in Run: both the nsgotest host (testhost.go) and the package's
// own native tests (startApp/openApp) run every app they open on it. The
// backend keeps its window registry (windows), its graphics devices (mainGfx:
// a single-threaded Direct2D factory and the device context every frame draws
// with) and what is made on them in package state owned by one UI thread;
// two apps on threads of their own painted with them at once and crashed in
// Direct2D and RichEdit's TxDrawD2D (#6857).
var testThread struct {
	start sync.Once
	// wake is a message-only window that wakes the thread's loop for tasks.
	wake   uintptr
	mu     sync.Mutex
	tasks  []func()
	byHWND map[uintptr]*window
	// apps are the apps running on the thread, on the thread.
	apps []testApp
}

// testApp is an app running on testThread: its root window, its HWND, what
// ends it (startRun's end), and ended, closed once it has.
type testApp struct {
	w     *window
	hwnd  uintptr
	end   func()
	ended chan struct{}
}

// onTestThread runs fn on testThread, starting the thread the first time.
// It reports whether the task was queued (false if a wake window could not be
// created on this desktop).
func onTestThread(fn func()) bool {
	testThread.start.Do(func() {
		started := make(chan struct{})
		go func() {
			runtime.LockOSThread()
			instance, className := registerClass()
			const hwndMessage = ^uintptr(2) // HWND_MESSAGE (-3)
			testThread.wake, _, _ = createWindowExW.Call(0, uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, instance, 0)
			close(started)
			if testThread.wake == 0 {
				return
			}
			serveTestThread()
		}()
		<-started
	})
	if testThread.wake == 0 {
		return false
	}
	testThread.mu.Lock()
	wake := len(testThread.tasks) == 0
	testThread.tasks = append(testThread.tasks, fn)
	testThread.mu.Unlock()
	if wake {
		postMessageW.Call(testThread.wake, wmRun, 0, 0)
	}
	return true
}

// registerTestApp records w as an active app on testThread. Must be called on
// testThread.
func registerTestApp(w *window, end func(), ended chan struct{}) {
	hwnd := w.hwnd
	if hwnd != 0 {
		testThread.mu.Lock()
		if testThread.byHWND == nil {
			testThread.byHWND = map[uintptr]*window{}
		}
		testThread.byHWND[hwnd] = w
		testThread.mu.Unlock()
	}
	testThread.apps = append(testThread.apps, testApp{w: w, hwnd: hwnd, end: end, ended: ended})
}

// lookupTestWindow returns the root window registered for hwnd on testThread,
// safe to call from any goroutine.
func lookupTestWindow(hwnd uintptr) *window {
	testThread.mu.Lock()
	w := testThread.byHWND[hwnd]
	testThread.mu.Unlock()
	return w
}

// startTestApp starts app on testThread with opts, returning its root window
// (nil if startRun opened none) and a channel closed once the app ends.
func startTestApp(app engine.App, opts Options) (*window, <-chan struct{}) {
	ready := make(chan *window, 1)
	ended := make(chan struct{})
	if !onTestThread(func() {
		w, end := startRun(app, opts)
		if w == nil {
			end()
			close(ended)
			ready <- nil
			return
		}
		registerTestApp(w, end, ended)
		ready <- w
	}) {
		close(ended)
		return nil, ended
	}
	return <-ready, ended
}

// serveTestThread serves the messages of every app on testThread, as
// serveMessages does one app's. An app whose root window is destroyed posts
// WM_QUIT (onDestroy), which here ends that app alone. The wake window, which
// wndProc does not know, takes the thread's tasks; they also run after each
// message, as a modal loop, such as a menu's, hands the wake to the window
// procedure, which drops it.
func serveTestThread() {
	var m msg
	own := func(t *window) bool {
		for _, a := range testThread.apps {
			if t == a.w || t.hostWindow == a.w {
				return true
			}
		}
		return false
	}
	serveLoop(func() bool {
		switch r := nextMessage(&m, own); {
		case r <= 0:
			endTestApps()
		case m.Hwnd == testThread.wake && m.Message == wmRun:
		default:
			serveMessage(&m, own)
		}
		runTestThreadTasks()
		endTestApps()
		return true
	})
}

func runTestThreadTasks() {
	testThread.mu.Lock()
	tasks := testThread.tasks
	testThread.tasks = nil
	testThread.mu.Unlock()
	for _, fn := range tasks {
		fn()
	}
}

// endTestApps ends the apps whose root window is gone, as Run does once its
// loop ends.
func endTestApps() {
	live := testThread.apps[:0]
	for _, a := range testThread.apps {
		if !a.w.destroyed {
			live = append(live, a)
			continue
		}
		a.w.endMessages()
		a.end()
		if a.hwnd != 0 {
			testThread.mu.Lock()
			delete(testThread.byHWND, a.hwnd)
			testThread.mu.Unlock()
		}
		close(a.ended)
	}
	clear(testThread.apps[len(live):])
	testThread.apps = live
}

// destroyTestApp asks testThread to destroy w's root window (and with it every
// window the app opened) without waiting for the app to finish ending.
func destroyTestApp(w *window) {
	if w == nil {
		return
	}
	select {
	case <-w.closed:
	default:
		w.post(func() {
			if hwnd := w.hwnd; !w.destroyed && hwnd != 0 {
				w.destroying = true
				destroyWindowFn(hwnd)
				if !w.destroyed {
					w.onDestroy(hwnd)
				}
			}
		})
	}
}

// closeTestApp destroys the windows of a test's app, its root and with it
// every window the app opened, and waits for the app to end, so no window of
// a finished test stays behind the next test's.
func closeTestApp(w *window, ended <-chan struct{}) {
	destroyTestApp(w)
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
	}
}
