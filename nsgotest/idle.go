package nsgotest

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// SetIdleTime has the headless platform report desktop.CanReadIdleTime and answer desktop.IdleTime as though the user's last input in any app came d before now, then settles, so a test runs an app's path for a user at the computer (0) or away. The idle time grows as the clock advances, so Advance drives desktop.WatchIdle across its threshold; the test's own steps do not count as input. Until it is called, IdleTime answers unavailable. Under an environment that sets CanWatchIdle and not CanReadIdleTime, as on sway, IdleTime stays unavailable and only desktop.WatchIdle hears the user go idle and return. On a target the platform's own idle time answers.
func (a *App) SetIdleTime(d time.Duration) {
	a.t.Helper()
	if a.owner != nil {
		a.owner.SetIdleTime(d)
		return
	}
	a.lastInput = a.Clock.Now().Add(-d)
	a.idleTimeSet = true
	var env driver.Environment
	if a.env != nil {
		env = *a.env
	}
	if env.CanWatchIdle && !env.CanReadIdleTime {
		for _, w := range a.idleWatches {
			w.check()
		}
		a.Settle()
		return
	}
	env.CanReadIdleTime = true
	a.SetEnvironment(env)
}

// idleWatch is the headless platform's answer to ItemWatchIdle: it counts from the last input, or from the watch's start after it, as a compositor does.
type idleWatch struct {
	a         *App
	tree      *core.Tree
	id        uint32
	threshold time.Duration
	since     time.Time
	idle      bool
	stop      func() bool
}

func (a *App) watchIdle(id uint32, on bool, threshold time.Duration) {
	tree := a.responseTree
	if a.owner != nil {
		a = a.owner
	}
	if w := a.idleWatches[id]; w != nil {
		w.stop()
		delete(a.idleWatches, id)
	}
	if !on || a.target != nil {
		return
	}
	if a.idleWatches == nil {
		a.idleWatches = map[uint32]*idleWatch{}
	}
	w := &idleWatch{a: a, tree: tree, id: id, threshold: threshold, since: a.Clock.Now(), stop: func() bool { return false }}
	a.idleWatches[id] = w
	w.check()
}

// check reports a crossing and waits for the next time the threshold can pass.
func (w *idleWatch) check() {
	w.stop()
	since := w.since
	if w.a.idleTimeSet && w.a.lastInput.After(since) {
		since = w.a.lastInput
	}
	left := w.threshold - w.a.Clock.Now().Sub(since)
	if idle := left <= 0; idle != w.idle {
		w.idle = idle
		w.a.postTo(w.tree, driver.Event{Kind: driver.EventIdleWatch, Count: w.id, Finished: idle})
	}
	if left > 0 {
		w.stop = w.a.Clock.AfterFunc(left, w.check)
	}
}

// idleTime is the headless platform's answer to ItemIdleTime.
func (a *App) idleTime() (time.Duration, bool) {
	if a.owner != nil {
		a = a.owner
	}
	if !a.idleTimeSet {
		return 0, false
	}
	return max(a.Clock.Now().Sub(a.lastInput), 0), true
}
