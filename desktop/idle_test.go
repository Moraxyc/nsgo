package desktop_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestIdleTimeIsUnavailableUntilTheTestSetsIt(t *testing.T) {
	type reading struct {
		d         time.Duration
		available bool
	}
	var cx *core.Scope
	var can []bool
	app := nsgotest.Start(t, func(c *core.Scope) core.Node {
		cx = c
		c.Effect(func() { can = append(can, desktop.CanReadIdleTime(c)) })
		return core.Text{Content: "Idle"}
	})
	read := func() reading {
		var r reading
		app.Post(func() {
			desktop.IdleTime(cx, func(d time.Duration, available bool) { r = reading{d, available} })
		})
		app.Settle()
		return r
	}
	if got := read(); got != (reading{}) {
		t.Fatalf("before SetIdleTime IdleTime = %+v, want unavailable", got)
	}
	app.SetIdleTime(2 * time.Minute)
	app.Advance(30 * time.Second)
	if got, want := read(), (reading{150 * time.Second, true}); got != want {
		t.Fatalf("IdleTime = %+v, want %+v", got, want)
	}
	if !slices.Equal(can, []bool{false, true}) {
		t.Fatalf("CanReadIdleTime %v, want [false true]", can)
	}
}

func TestWatchIdleReportsEachCrossingOnce(t *testing.T) {
	var changes []bool
	var stop func()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		stop = desktop.WatchIdle(cx, 5*time.Minute, func(idle bool) { changes = append(changes, idle) })
		return core.Text{Content: "Watch"}
	})
	app.SetIdleTime(0)
	app.Advance(4 * time.Minute)
	if len(changes) != 0 {
		t.Fatalf("changes %v before the threshold", changes)
	}
	app.Advance(2 * time.Minute)
	app.Advance(time.Minute)
	if !slices.Equal(changes, []bool{true}) {
		t.Fatalf("changes %v after the threshold, want [true]", changes)
	}
	app.SetIdleTime(0)
	app.Advance(time.Second)
	if !slices.Equal(changes, []bool{true, false}) {
		t.Fatalf("changes %v after an input, want [true false]", changes)
	}
	app.Post(stop)
	app.SetIdleTime(time.Hour)
	app.Advance(time.Minute)
	if !slices.Equal(changes, []bool{true, false}) {
		t.Fatalf("changes %v after stop, want [true false]", changes)
	}
}

// A compositor that offers only ext-idle-notify-v1 gives no idle time, and WatchIdle still reports each crossing.
func TestWatchIdleWithoutAnIdleTime(t *testing.T) {
	var cx *core.Scope
	var changes []bool
	var stop func()
	app := nsgotest.Start(t, func(c *core.Scope) core.Node {
		cx = c
		stop = desktop.WatchIdle(c, 5*time.Minute, func(idle bool) { changes = append(changes, idle) })
		return core.Text{Content: "Watch"}
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux, CanWatchIdle: true}))
	if !core.Untracked(cx, func() bool { return desktop.CanWatchIdle(cx) && !desktop.CanReadIdleTime(cx) }) {
		t.Fatal("want CanWatchIdle without CanReadIdleTime")
	}
	// The compositor counts from the watch's start, whatever came before it.
	app.SetIdleTime(time.Hour)
	app.Advance(4 * time.Minute)
	if len(changes) != 0 {
		t.Fatalf("changes %v before the threshold", changes)
	}
	app.Advance(2 * time.Minute)
	app.SetIdleTime(0)
	app.Advance(4 * time.Minute)
	if !slices.Equal(changes, []bool{true, false}) {
		t.Fatalf("changes %v after an input, want [true false]", changes)
	}
	app.Post(stop)
	app.Advance(time.Hour)
	if !slices.Equal(changes, []bool{true, false}) {
		t.Fatalf("changes %v after stop, want [true false]", changes)
	}
}
