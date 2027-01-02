//go:build linux && !android

package linux

import (
	"math"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func TestIdleTimeoutNeverComesEarly(t *testing.T) {
	for d, want := range map[time.Duration]uint32{
		-time.Second: 0, 0: 0, time.Microsecond: 1, time.Millisecond: 1, 1500 * time.Microsecond: 2,
		5 * time.Minute: 300_000, math.MaxInt64: math.MaxUint32,
	} {
		if got := idleTimeoutMillis(d); got != want {
			t.Errorf("idleTimeoutMillis(%v) = %d, want %d", d, got, want)
		}
	}
}

// Under a compositor that offers only ext-idle-notify-v1, such as sway with
// WLR_BACKENDS=headless, WatchIdle hears the compositor itself (#5666). With
// NSGO_TEST_IDLE_INPUT, a shell command that moves the pointer, it also hears
// the user return.
func TestWatchIdleHearsTheCompositor(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a GTK window")
	}
	const threshold = 300 * time.Millisecond
	changes := make(chan bool, 8)
	can := make(chan [2]bool, 1)
	var stop func()
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		can <- core.Untracked(cx, func() [2]bool { return [2]bool{desktop.CanReadIdleTime(cx), desktop.CanWatchIdle(cx)} })
		stop = desktop.WatchIdle(cx, threshold, func(idle bool) { changes <- idle })
		return core.Text{Content: "Idle"}
	}, Options{Title: "Idle", Width: 200, Height: 100})
	if got := <-can; got != [2]bool{false, true} {
		t.Skipf("CanReadIdleTime, CanWatchIdle = %v: the session gives its idle time or no notice", got)
	}
	next := func(want bool) {
		t.Helper()
		select {
		case got := <-changes:
			if got != want {
				t.Fatalf("heard idle = %v, want %v", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("heard nothing, want idle = %v", want)
		}
	}
	start := time.Now()
	next(true)
	if waited := time.Since(start); waited < threshold/2 {
		t.Errorf("idle after %v, want about %v", waited, threshold)
	}
	if input := os.Getenv("NSGO_TEST_IDLE_INPUT"); input != "" {
		if out, err := exec.Command("sh", "-c", input).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", input, err, out)
		}
		next(false)
		next(true)
	}
	stop()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		left := -1
		w.onLoop(t, func() { left = len(wlIdleServer.watches) })
		if left == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%d watches left after stop", left)
		}
	}
}
