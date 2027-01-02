//go:build windows

package windows

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// closingApp is an app of windows that count what they hear as they close. Only the engine's goroutine reads and changes the counts (do).
type closingApp struct {
	t     *testing.T
	cx    *core.Scope
	root  *window
	done  <-chan struct{}
	quits int
	// opened are the native windows open found.
	opened []uintptr
}

type closingWindow struct {
	*core.Window
	scope                    *core.Scope
	hwnd                     uintptr
	closing, closed, cleaned int
	// answer runs in OnClosing, if set.
	answer func(*core.WindowClosing)
}

func startClosingApp(t *testing.T) *closingApp {
	t.Helper()
	if testing.Short() {
		t.Skip("opens windows")
	}
	a := &closingApp{t: t}
	hwnd, done := runQuitTestApp(t, "nsgo-close-window", core.AppRoot(func(cx *core.Scope) {
		a.cx = cx
		cx.OnQuitRequest(func(*core.QuitRequest) { a.quits++ })
		cx.SetApplicationMenu([]core.MenuItem{{Label: "File", Items: []core.MenuItem{{Label: "Close", Role: core.MenuClose, Shortcut: "f9"}}}})
	}))
	a.done = done
	onMain(t, hwnd, func(w *window) { a.root = w; w.engine.Sync() })
	return a
}

// settle waits until the engine and the window thread have handled what each sent the other: a command, the close it asks for and the batch that answers it.
func (a *closingApp) settle() {
	a.t.Helper()
	for range 5 {
		runOnThread(a.root.post, time.Second, "panic on the window thread", func() {
			if !a.root.destroyed {
				a.root.engine.Sync()
			}
		})
		if a.ended() {
			return
		}
	}
}

func (a *closingApp) ended() bool {
	select {
	case <-a.done:
		return true
	default:
		return false
	}
}

// do runs fn on the engine's goroutine and settles.
func (a *closingApp) do(fn func()) {
	a.t.Helper()
	ran := make(chan struct{})
	a.cx.Post(func() { defer close(ran); fn() })
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		a.t.Fatal("the engine did not run the test's function")
	}
	a.settle()
}

// open opens a window, or a panel, whose content runs in, if set, as it mounts.
func (a *closingApp) open(title string, parent *core.Window, panel bool, in func(c *closingWindow)) *closingWindow {
	a.t.Helper()
	c := &closingWindow{}
	content := func(cx *core.Scope) core.Node {
		c.Window, c.scope = cx.CurrentWindow(), cx
		c.OnClosing(cx, func(q *core.WindowClosing) {
			c.closing++
			if c.answer != nil {
				c.answer(q)
			}
		})
		cx.Cleanup(func() { c.cleaned++ })
		if in != nil {
			in(c)
		}
		return core.View{}
	}
	a.do(func() {
		if panel {
			a.cx.OpenPanel(core.PanelOptions{Width: 200, Height: 100}, content).Show()
		} else {
			a.cx.OpenWindow(core.WindowOptions{Title: title, Width: 200, Height: 100, Parent: parent}, content)
		}
	})
	a.onThread(func() {
		for h, w := range windows {
			if w.hostWindow == a.root && !w.destroyed && w.kind != driver.SurfaceTrayIcon && !slices.Contains(a.opened, h) {
				c.hwnd = h
			}
		}
	})
	if c.hwnd == 0 {
		a.t.Fatalf("%s did not open", title)
	}
	a.opened = append(a.opened, c.hwnd)
	a.do(func() { c.OnClose(a.cx, func() { c.closed++ }) })
	return c
}

// onThread runs fn on the window thread.
func (a *closingApp) onThread(fn func()) {
	a.t.Helper()
	if !runOnThread(a.root.post, 5*time.Second, "panic on the window thread", fn) {
		a.t.Fatal("the window thread did not answer")
	}
}

// shows reports whether h is a window on screen.
func (a *closingApp) shows(h uintptr) (shown bool) {
	a.t.Helper()
	a.onThread(func() {
		r, _, _ := isWindowVisible.Call(h)
		shown = r != 0
	})
	return shown
}

func (a *closingApp) expectOpen(when string, c *closingWindow, closing int) {
	a.t.Helper()
	var got closingWindow
	var closed bool
	a.do(func() { got, closed = *c, c.Closed() })
	if closed || got.closing != closing || got.closed != 0 || got.cleaned != 0 || !a.shows(c.hwnd) {
		a.t.Errorf("%s: OnClosing ran %d times, want %d; Closed %v, OnClose %d, cleanups %d, shows %v, want an open window", when, got.closing, closing, closed, got.closed, got.cleaned, a.shows(c.hwnd))
	}
}

func (a *closingApp) expectClosed(when string, c *closingWindow, closing int) {
	a.t.Helper()
	var got closingWindow
	var closed bool
	a.do(func() { got, closed = *c, c.Closed() })
	if !closed || got.closing != closing || got.closed != 1 || got.cleaned != 1 || a.shows(c.hwnd) {
		a.t.Errorf("%s: OnClosing ran %d times, want %d; Closed %v, OnClose %d, cleanups %d, shows %v, want a closed window", when, got.closing, closing, closed, got.closed, got.cleaned, a.shows(c.hwnd))
	}
}

func cancelClose(q *core.WindowClosing) { q.Cancel() }

// TestWindowsCloseAsksTheOpenedWindow closes windows and a panel the app opened in each way a user or the app can: OnClosing runs once and may cancel, and a close it allows closes the window for the app too. The app and its other window go on (#7061).
func TestWindowsCloseAsksTheOpenedWindow(t *testing.T) {
	a := startClosingApp(t)
	other := a.open("nsgo-close-other", nil, false, nil)
	for _, way := range []struct {
		name  string
		panel bool
		close func(*closingWindow)
	}{
		{"CloseWindow", false, func(c *closingWindow) { a.do(c.scope.CloseWindow) }},
		{"CloseWindow in a panel", true, func(c *closingWindow) { a.do(c.scope.CloseWindow) }},
		// Alt+F4 and the system's close button send this command.
		{"system command", false, func(c *closingWindow) { sendMessage.Call(c.hwnd, wmSysCommand, scClose, 0) }},
		{"system command in a panel", true, func(c *closingWindow) { sendMessage.Call(c.hwnd, wmSysCommand, scClose, 0) }},
		{"drawn close button", false, func(c *closingWindow) { a.onThread(func() { windows[c.hwnd].invokeCaptionButton(htClose) }) }},
		{"menu role", false, func(c *closingWindow) {
			const vkF9 = 0x78
			postMessageW.Call(c.hwnd, wmKeyDown, vkF9, 1)
		}},
	} {
		c := a.open("nsgo-close-"+way.name, nil, way.panel, nil)
		c.answer = cancelClose
		way.close(c)
		a.settle()
		a.expectOpen(way.name+", refused", c, 1)
		a.do(func() { c.answer = nil })
		way.close(c)
		a.settle()
		a.expectClosed(way.name, c, 2)
		a.expectOpen(way.name+", the other window", other, 0)
	}

	// The app's own Close asks nobody.
	c := a.open("nsgo-close-own", nil, false, nil)
	c.answer = cancelClose
	a.do(func() { c.Close() })
	a.expectClosed("Window.Close", c, 0)

	// A child closes with its parent, unasked.
	parent := a.open("nsgo-close-parent", nil, false, nil)
	child := a.open("nsgo-close-child", parent.Window, false, nil)
	child.answer = cancelClose
	a.do(parent.scope.CloseWindow)
	a.expectClosed("a parent", parent, 1)
	a.expectClosed("its child", child, 0)
	a.expectOpen("the other window", other, 0)

	a.do(func() {
		if a.quits != 0 {
			t.Errorf("closing windows beside an open one asked to quit %d times", a.quits)
		}
	})
}

// TestWindowsCloseWindowFromOnClosing asks for another close within OnClosing: a window that closes anyway is asked once, and one that refuses is asked again.
func TestWindowsCloseWindowFromOnClosing(t *testing.T) {
	a := startClosingApp(t)
	a.open("nsgo-close-other", nil, false, nil)
	c := a.open("nsgo-close-within", nil, false, nil)
	c.answer = func(*core.WindowClosing) { c.scope.CloseWindow() }
	a.do(c.scope.CloseWindow)
	a.expectClosed("a close asked for in OnClosing", c, 1)

	c = a.open("nsgo-close-again", nil, false, nil)
	c.answer = func(q *core.WindowClosing) {
		if c.closing == 1 {
			q.Cancel()
			c.scope.CloseWindow()
		}
	}
	a.do(c.scope.CloseWindow)
	a.expectClosed("a close asked for again in OnClosing", c, 2)
}

// TestWindowsCloseWindowBeforeFirstShow asks to close a window as its content mounts: one that refuses still shows.
func TestWindowsCloseWindowBeforeFirstShow(t *testing.T) {
	a := startClosingApp(t)
	a.open("nsgo-close-other", nil, false, nil)
	c := a.open("nsgo-close-early", nil, false, func(c *closingWindow) {
		c.answer = cancelClose
		c.scope.CloseWindow()
	})
	a.expectOpen("before the first show", c, 1)
}

// TestWindowsCloseWindowEndsTheApp closes the last window with CloseWindow: the app is asked to quit, once, and ends.
func TestWindowsCloseWindowEndsTheApp(t *testing.T) {
	a := startClosingApp(t)
	c := a.open("nsgo-close-last", nil, false, nil)
	a.do(c.scope.CloseWindow)
	waitQuitTestApp(t, a.done)
	if c.closing != 1 || a.quits != 1 || c.cleaned != 1 {
		t.Fatalf("OnClosing ran %d times, OnQuitRequest %d, cleanups %d, want 1 each", c.closing, a.quits, c.cleaned)
	}
}

// TestWindowsSessionEndsWhileCloseWaits ends the user's session while the app still thinks about a close that would end it.
func TestWindowsSessionEndsWhileCloseWaits(t *testing.T) {
	a := startClosingApp(t)
	c := a.open("nsgo-close-session", nil, false, nil)
	a.do(func() {
		a.cx.OnQuitRequest(func(q *core.QuitRequest) {
			if !q.Forced() {
				q.Defer()
			}
		})
	})
	a.do(c.scope.CloseWindow)
	a.expectOpen("a deferred quit", c, 1)
	sendMessage.Call(a.root.hwnd, wmEndSession, 1, 0)
	waitQuitTestApp(t, a.done)
}

// TestWindowsCloseWindowLeavesTheOthers closes a window, in front of one with an alert, with CloseWindow and with the system's command: both leave the alert unanswered and the focus where Windows puts it.
func TestWindowsCloseWindowLeavesTheOthers(t *testing.T) {
	a := startClosingApp(t)
	main := a.open("nsgo-close-main", nil, false, nil)
	var answers []int
	a.do(func() {
		main.scope.ShowAlert(core.AlertConfig{Title: "Keep", Actions: []core.AlertAction{{Label: "No"}, {Label: "Yes"}}}, func(i int) { answers = append(answers, i) })
	})
	for name, closeIt := range map[string]func(*closingWindow){
		"CloseWindow":    func(c *closingWindow) { a.do(c.scope.CloseWindow) },
		"system command": func(c *closingWindow) { sendMessage.Call(c.hwnd, wmSysCommand, scClose, 0) },
	} {
		c := a.open("nsgo-close-front", nil, false, nil)
		// The main window comes right behind the closing one, so it is next in front.
		var raised bool
		a.onThread(func() { raised = takeForeground(main.hwnd) && takeForeground(c.hwnd) })
		a.settle()
		closeIt(c)
		a.settle()
		a.expectClosed(name, c, 1)
		a.expectOpen(name+", the main window", main, 0)
		var front uintptr
		var alert bool
		a.onThread(func() {
			front, _, _ = getForegroundWindow.Call()
			alert = windows[main.hwnd].alert != nil
		})
		var focused bool
		a.do(func() { focused = main.Focused() })
		if !alert || len(answers) != 0 {
			t.Errorf("%s: the main window's alert shows %v with answers %v, want it unanswered", name, alert, answers)
		}
		// Windows may refuse a test the foreground.
		if raised && (front != main.hwnd || !focused) {
			t.Errorf("%s: the main window is in front %v and focused %v, want both once the window in front closed", name, front == main.hwnd, focused)
		}
		t.Logf("%s: in front before %v, the main window after %v, focused %v", name, raised, front == main.hwnd, focused)
	}
	a.onThread(func() { windows[main.hwnd].answerAlert(1) })
	a.settle()
	a.do(func() {
		if !slices.Equal(answers, []int{1}) {
			t.Errorf("the main window's alert answered %v, want its own answer", answers)
		}
	})
}
