package watchos

import (
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// watchBackgroundGrace is how long a granted expiring activity stays open after
// the system reports expiry so the app's expired handler can save state or post
// a notification before watchOS suspends the process.
const watchBackgroundGrace = time.Second

// defaultWatchBackgroundReason replaces an empty reason, which
// NSProcessInfo.performExpiringActivityWithReason:usingBlock: forbids.
const defaultWatchBackgroundReason = "NSGo background time"

// expiringActivityStarter invokes NSProcessInfo's
// performExpiringActivityWithReason:usingBlock:. The block runs off the main
// thread with expired=false when the task assertion is granted (holding the
// assertion until the block returns) and with expired=true when the system
// refuses the assertion or takes the time back.
type expiringActivityStarter func(reason string, block func(expired bool))

// watchExpiringActivity coordinates one NSProcessInfo expiring activity so
// release, disposal, expiry, and refusal each end the activity at most once
// without data races.
type watchExpiringActivity struct {
	mu       sync.Mutex
	done     chan struct{}
	granted  bool
	expired  bool
	ended    bool
	grace    *time.Timer
	graceD   time.Duration
	onExpire func()
	onDone   func()
}

func newWatchExpiringActivity(grace time.Duration, onExpire, onDone func()) *watchExpiringActivity {
	return &watchExpiringActivity{
		done:     make(chan struct{}),
		graceD:   grace,
		onExpire: onExpire,
		onDone:   onDone,
	}
}

func startWatchExpiringActivity(start expiringActivityStarter, reason string, grace time.Duration, onExpire, onDone func()) *watchExpiringActivity {
	if reason == "" {
		reason = defaultWatchBackgroundReason
	}
	a := newWatchExpiringActivity(grace, onExpire, onDone)
	if start == nil {
		a.run(true)
		return a
	}
	start(reason, a.run)
	return a
}

// run is the block handed to performExpiringActivityWithReason:usingBlock:.
// When expired is false it waits off the main thread until End closes done;
// when expired is true it reports expiry once and ends the activity immediately
// (if refused or without a grace period) or after graceD (if currently held).
func (a *watchExpiringActivity) run(expired bool) {
	if !expired {
		a.mu.Lock()
		if a.ended {
			a.mu.Unlock()
			return
		}
		a.granted = true
		a.mu.Unlock()
		<-a.done
		return
	}
	a.mu.Lock()
	if a.ended || a.expired {
		a.mu.Unlock()
		return
	}
	a.expired = true
	notify := a.onExpire
	if !a.granted || notify == nil || a.graceD <= 0 {
		a.ended = true
		if a.grace != nil {
			a.grace.Stop()
			a.grace = nil
		}
		onDone := a.onDone
		a.onDone = nil
		close(a.done)
		a.mu.Unlock()
		if onDone != nil {
			onDone()
		}
		if notify != nil {
			notify()
		}
		return
	}
	a.grace = time.AfterFunc(a.graceD, a.End)
	a.mu.Unlock()
	notify()
}

// End unblocks the expiring activity block and stops any pending grace timer.
// Safe to call on nil, concurrently, or more than once.
func (a *watchExpiringActivity) End() {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.ended {
		a.mu.Unlock()
		return
	}
	a.ended = true
	if a.grace != nil {
		a.grace.Stop()
		a.grace = nil
	}
	onDone := a.onDone
	a.onDone = nil
	close(a.done)
	a.mu.Unlock()
	if onDone != nil {
		onDone()
	}
}

// watchBackgroundTime manages a surface's ItemHoldBackgroundTime holds.
// Its mutex is never held while acquiring an activity's mutex or invoking
// starter/dispatch callbacks, avoiding deadlocks across GCD worker threads.
type watchBackgroundTime struct {
	mu         sync.Mutex
	start      expiringActivityStarter
	grace      time.Duration
	closed     bool
	holds      map[uint32]*watchExpiringActivity
	activities map[*watchExpiringActivity]struct{}
}

func (m *watchBackgroundTime) hold(id uint32, reason string, dispatch func(driver.Event)) {
	if reason == "" {
		reason = defaultWatchBackgroundReason
	}
	m.mu.Lock()
	if m.closed || m.holds[id] != nil {
		m.mu.Unlock()
		return
	}
	start := m.start
	grace := m.grace
	if start == nil {
		m.mu.Unlock()
		if dispatch != nil {
			dispatch(driver.Event{Kind: driver.EventBackgroundTimeExpired, Count: id})
		}
		return
	}
	if m.holds == nil {
		m.holds = map[uint32]*watchExpiringActivity{}
	}
	if m.activities == nil {
		m.activities = map[*watchExpiringActivity]struct{}{}
	}
	var a *watchExpiringActivity
	onExpire := func() {
		m.mu.Lock()
		if m.holds[id] == a {
			delete(m.holds, id)
		}
		closed := m.closed
		m.mu.Unlock()
		if closed {
			a.End()
			return
		}
		if dispatch != nil {
			dispatch(driver.Event{Kind: driver.EventBackgroundTimeExpired, Count: id})
		}
	}
	onDone := func() {
		m.mu.Lock()
		delete(m.activities, a)
		m.mu.Unlock()
	}
	a = newWatchExpiringActivity(grace, onExpire, onDone)
	m.holds[id] = a
	m.activities[a] = struct{}{}
	m.mu.Unlock()
	start(reason, a.run)
}

func (m *watchBackgroundTime) release(id uint32) {
	m.mu.Lock()
	a := m.holds[id]
	delete(m.holds, id)
	m.mu.Unlock()
	a.End()
}

// releaseAll ends every active and in-grace expiring activity without closing
// the manager for future holds.
func (m *watchBackgroundTime) releaseAll() {
	m.mu.Lock()
	all := m.drainLocked()
	m.mu.Unlock()
	for _, a := range all {
		a.End()
	}
}

// close marks the manager closed so future holds are ignored and ends every
// active and in-grace expiring activity.
func (m *watchBackgroundTime) close() {
	m.mu.Lock()
	m.closed = true
	all := m.drainLocked()
	m.mu.Unlock()
	for _, a := range all {
		a.End()
	}
}

func (m *watchBackgroundTime) drainLocked() []*watchExpiringActivity {
	if len(m.activities) == 0 {
		clear(m.holds)
		return nil
	}
	all := make([]*watchExpiringActivity, 0, len(m.activities))
	for a := range m.activities {
		all = append(all, a)
	}
	clear(m.holds)
	clear(m.activities)
	return all
}

func (m *watchBackgroundTime) activeCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.holds)
}

func (m *watchBackgroundTime) totalCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.activities)
}
