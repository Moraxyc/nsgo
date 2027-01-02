//go:build linux && !android && nsgodev

package linux

import (
	"encoding/json"
	"os"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const devWindowFrameEnv = "NSGO_DEV_WINDOW_FRAME_FILE"

// devWindowSettle is how long the window's state holds before it counts: a window manager can move and size a window before it says the window is full screen or maximized, or place a new one before the restored position reaches it.
const devWindowSettle = 200 * time.Millisecond

type devWindowState struct {
	// Frame has GTK's default size, which stays regular while the window fills the screen, and, on X11, the last regular position. Wayland tells no position, so there it does not move.
	Frame      driver.WindowFrame
	FullScreen bool
	// Display is the full screen's, which the regular frame can be away from.
	Display string
}

// devWindowFrame keeps the main window's last regular frame and the
// confirmed full-screen mode in the dev tool's session file.
type devWindowFrame struct {
	path string
	// last is the state that held, and next the latest one seen.
	last, next devWindowState
	settle     *time.Timer
	pending    chan devWindowState
	done       chan struct{}
}

// restore returns the frame the main window had before the restart, or f.
func (d *devWindowFrame) restore(f driver.WindowFrame) driver.WindowFrame {
	d.path = os.Getenv(devWindowFrameEnv)
	os.Unsetenv(devWindowFrameEnv)
	if d.path == "" {
		return f
	}
	data, err := os.ReadFile(d.path)
	var saved devWindowState
	if err == nil && json.Unmarshal(data, &saved) == nil && saved.Frame.Width > 0 && saved.Frame.Height > 0 {
		d.last, d.next = saved, saved
		return saved.Frame
	}
	return f
}

func (d *devWindowFrame) start(w *window) {
	if d.path == "" {
		return
	}
	d.pending, d.done = make(chan devWindowState, 1), make(chan struct{})
	go saveDevWindowStates(d.path, d.pending, d.done)
	if d.last.FullScreen && !w.opts.Hidden {
		display := d.last.Display
		if monitor := findFullScreenMonitor(gdkDisplayGetDefault(), display); monitor != 0 {
			gObjectUnref(monitor)
		} else {
			display = "" // it went away
		}
		w.setFullScreen(true, display)
	}
}

func (d *devWindowFrame) close() {
	if d.pending != nil {
		if d.settle != nil {
			d.settle.Stop()
		}
		close(d.pending)
		<-d.done
		d.pending = nil
	}
}

func (d *devWindowFrame) record(w *window, env driver.Environment) {
	if d.pending == nil || w.closing.Load() || env.Minimized || gtkWidgetGetMapped(w.win) == 0 {
		return
	}
	next := d.last
	next.Frame.Width, next.Frame.Height = env.WindowFrame.Width, env.WindowFrame.Height
	next.FullScreen, next.Display = gtkWindowIsFullscreen(w.win) != 0, ""
	if next.FullScreen {
		next.Display = env.DisplayID
	}
	if env.WindowFrame.Move && w.regularPosition() {
		next.Frame.Move, next.Frame.X, next.Frame.Y = true, env.WindowFrame.X, env.WindowFrame.Y
	}
	if next.Frame.Width <= 0 || next.Frame.Height <= 0 || next == d.next {
		return
	}
	d.next = next
	if d.settle != nil {
		d.settle.Reset(devWindowSettle)
		return
	}
	d.settle = time.AfterFunc(devWindowSettle, func() { w.post(d.save) })
}

func (d *devWindowFrame) save() {
	if d.pending == nil || d.next == d.last {
		return
	}
	d.last = d.next
	select {
	case <-d.pending:
	default:
	}
	d.pending <- d.last
}

func saveDevWindowStates(path string, states <-chan devWindowState, done chan<- struct{}) {
	defer close(done)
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
