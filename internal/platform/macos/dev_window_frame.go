//go:build darwin && !ios && nsgodev

package macos

import (
	"encoding/json"
	"os"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

const devWindowFrameEnv = "NSGO_DEV_WINDOW_FRAME_FILE"

const (
	// devSpaceWait is how long a restarted window waits for the full screen Space of the process it replaces to close. That takes half a second, but nsgo dev gives an app 2 s to quit.
	devSpaceWait = 3 * time.Second
	// Asking again covers a Space that closes unseen or later.
	devFullScreenRetries = 8
	devFullScreenRetry   = 250 * time.Millisecond
)

type devWindowState struct {
	Frame      driver.WindowFrame
	FullScreen bool
	// Display is the full screen's, which the regular frame can be away from.
	Display string
}

// devWindowFrame keeps the main window's last normal frame and its full
// screen in the dev command's temporary session directory. The main thread
// offers updates without waiting for the file writer.
type devWindowFrame struct {
	path    string
	pending chan devWindowState
	last    devWindowState
	// retries counts the tries left to restore full screen, and waiting is set while the next one is still to come.
	retries int
	waiting bool
}

func (d *devWindowFrame) restore(f driver.WindowFrame) driver.WindowFrame {
	d.path = os.Getenv(devWindowFrameEnv)
	os.Unsetenv(devWindowFrameEnv)
	if d.path == "" {
		return f
	}
	data, err := os.ReadFile(d.path)
	if err != nil {
		return f
	}
	var saved devWindowState
	if json.Unmarshal(data, &saved) == nil && saved.Frame.Move && saved.Frame.Width > 0 && saved.Frame.Height > 0 {
		d.last = saved
		return saved.Frame
	}
	return f
}

func (d *devWindowFrame) start(s *surface) {
	if d.path == "" {
		return
	}
	d.pending = make(chan devWindowState, 1)
	s.stops = append(s.stops, func() {
		close(d.pending)
		d.pending = nil
	})
	go saveDevWindowStates(d.path, d.pending)
	if d.last.FullScreen {
		d.retries = devFullScreenRetries
		if devReplacesProcess() {
			d.enterAfterSpace(s)
		} else {
			d.enter(s)
		}
	}
	d.record(s, s.env)
}

// devReplacesProcess reports whether another process runs this very bundle, as the one nsgo dev is about to stop does. Tests replace it, as they run no bundle.
var devReplacesProcess = func() bool {
	class := objc.ID(apple.Class("NSRunningApplication"))
	own := class.Send(sel("currentApplication"))
	id, url := own.Send(sel("bundleIdentifier")), own.Send(sel("bundleURL"))
	if id == 0 || url == 0 {
		return false
	}
	apps := class.Send(sel("runningApplicationsWithBundleIdentifier:"), id)
	for i, count := uint(0), objc.Send[uint](apps, sel("count")); i < count; i++ {
		app := apps.Send(sel("objectAtIndex:"), i)
		if objc.Send[int32](app, sel("processIdentifier")) != int32(os.Getpid()) && objc.Send[bool](url, sel("isEqual:"), app.Send(sel("bundleURL"))) {
			return true
		}
	}
	return false
}

// enterAfterSpace asks for full screen once the system leaves the Space of the process this one replaces. AppKit refuses it until then, even after that process exited, and shows the window growing and shrinking back.
func (d *devWindowFrame) enterAfterSpace(s *surface) {
	d.waiting = true
	center := objc.ID(apple.Class("NSWorkspace")).Send(sel("sharedWorkspace")).Send(sel("notificationCenter"))
	s.stops = append(s.stops, apple.Observe(center, apple.Global(appKitPath, "NSWorkspaceActiveSpaceDidChangeNotification"), func(objc.ID) { d.enterAgain(s) }))
	s.later(devSpaceWait, func() { d.enterAgain(s) })
}

// enterAgain ends the wait for the next try, unless it ended already.
func (d *devWindowFrame) enterAgain(s *surface) {
	if d.waiting {
		d.waiting = false
		d.enter(s)
	}
}

// enter asks for full screen on the display it was on, once the window shows.
func (d *devWindowFrame) enter(s *surface) {
	display := d.last.Display
	if fullScreenDisplay(display) == 0 {
		display = "" // it went away
	}
	s.setFullScreen(true, display)
}

// enterFailed asks again for the full screen being restored after AppKit refused it, unless the app asked for something else meanwhile.
func (d *devWindowFrame) enterFailed(s *surface) {
	if d.retries == 0 || s.fullScreenTransition.next != nil || s.fullScreenTransition.hide {
		d.retries = 0
		return
	}
	d.retries--
	d.waiting = true
	s.later(devFullScreenRetry, func() { d.enterAgain(s) })
}

// record offers the window's state once it holds: on its way in or out of full screen, or with that still to come, it keeps the last one.
func (d *devWindowFrame) record(s *surface, env driver.Environment) {
	if d.pending == nil || env.Minimized || d.waiting || s.fullScreenTransition.busy || s.fullScreenTransition.next != nil {
		return
	}
	next := d.last
	next.FullScreen, next.Display = env.FullScreen, ""
	if env.FullScreen {
		d.retries = 0
		next.Display = env.DisplayID
	} else if f := env.WindowFrame; !env.Maximized && f.Move && f.Width > 0 && f.Height > 0 {
		next.Frame = f
	}
	if next.Frame.Width <= 0 || next.Frame.Height <= 0 || next == d.last {
		return
	}
	d.last = next
	// Only the main thread sends. Removing an older queued state always
	// leaves room for the most recent one.
	select {
	case <-d.pending:
	default:
	}
	d.pending <- next
}

func saveDevWindowStates(path string, states <-chan devWindowState) {
	for state := range states {
		data, err := json.Marshal(state)
		if err != nil {
			continue
		}
		pending := path + ".pending"
		if err := os.WriteFile(pending, data, 0o600); err == nil {
			_ = os.Rename(pending, path)
		}
	}
}
