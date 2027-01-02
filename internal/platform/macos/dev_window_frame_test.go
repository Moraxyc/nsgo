//go:build darwin && !ios && nsgodev

package macos

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestDevWindowFrameKeepsTheLatestNormalFrame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frame")
	initial := driver.WindowFrame{Move: true, X: 1, Y: 2, Width: 340, Height: 200}
	frame := driver.WindowFrame{Move: true, X: -40, Y: 110, Width: 480, Height: 320}
	screen := driver.WindowFrame{Move: true, Width: 1440, Height: 900}
	s := &surface{}
	d := devWindowFrame{pending: make(chan devWindowState, 1)}
	restored := func() (next devWindowFrame, f driver.WindowFrame) {
		t.Helper()
		close(d.pending)
		saveDevWindowStates(path, d.pending)
		d.pending = make(chan devWindowState, 1)
		t.Setenv(devWindowFrameEnv, path)
		f = next.restore(initial)
		return next, f
	}
	d.record(s, driver.Environment{WindowFrame: initial})
	d.record(s, driver.Environment{WindowFrame: frame})
	d.record(s, driver.Environment{WindowFrame: initial, Minimized: true})
	d.record(s, driver.Environment{WindowFrame: initial, Maximized: true})
	// The window grows on its way into full screen.
	s.fullScreenTransition.busy = true
	d.record(s, driver.Environment{WindowFrame: screen})
	next, got := restored()
	if got != frame || next.last.FullScreen {
		t.Fatalf("restored %+v, full screen %t, want %+v outside full screen", got, next.last.FullScreen, frame)
	}
	if _, ok := os.LookupEnv(devWindowFrameEnv); ok {
		t.Fatal("the frame file path was left in the child environment")
	}

	s.fullScreenTransition.busy = false
	d.record(s, driver.Environment{WindowFrame: screen, FullScreen: true, DisplayID: "2"})
	next, got = restored()
	if want := (devWindowState{Frame: frame, FullScreen: true, Display: "2"}); got != frame || next.last != want {
		t.Fatalf("restored %+v from %+v, want %+v", got, next.last, want)
	}
	// A restart before the restored window is in full screen again keeps it.
	next.pending = d.pending
	s.fullScreenTransition.next = &fullScreenRequest{on: true}
	next.record(s, driver.Environment{WindowFrame: frame})
	if !next.last.FullScreen {
		t.Fatal("a window waiting to go full screen was saved as a normal one")
	}
	// So does one before AppKit, having refused the window, is asked again.
	s.fullScreenTransition.next, next.retries = nil, 1
	next.enterFailed(s)
	next.record(s, driver.Environment{WindowFrame: frame})
	if !next.last.FullScreen || next.retries != 0 {
		t.Fatalf("a window AppKit refused full screen was saved as %+v, %d tries left", next.last, next.retries)
	}
	s.closed, next.waiting = true, false // the next try finds no window
	next.record(s, driver.Environment{WindowFrame: frame})
	if next.last.FullScreen || next.last.Display != "" {
		t.Fatalf("the window left full screen, saved %+v", next.last)
	}

	if err := os.WriteFile(path, []byte("incomplete frame"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(devWindowFrameEnv, path)
	if got := new(devWindowFrame).restore(initial); got != initial {
		t.Fatalf("restored frame = %+v with invalid data, want %+v", got, initial)
	}
}
