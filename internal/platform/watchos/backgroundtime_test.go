package watchos

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// fakeExpiringActivity simulates NSProcessInfo.performExpiringActivityWithReason:usingBlock:
// on a background goroutine (like Foundation's concurrent queue).
type fakeExpiringActivity struct {
	reason   string
	block    func(bool)
	started  chan struct{}
	returned chan struct{}
}

func (f *fakeExpiringActivity) grant() {
	go func() {
		close(f.started)
		f.block(false)
		close(f.returned)
	}()
	<-f.started
}

func (f *fakeExpiringActivity) expire() {
	done := make(chan struct{})
	go func() {
		f.block(true)
		close(done)
	}()
	<-done
}

func newFakeActivityHarness(grace time.Duration) (*watchBackgroundTime, chan *fakeExpiringActivity, *[]driver.Event, *sync.Mutex) {
	started := make(chan *fakeExpiringActivity, 16)
	var mu sync.Mutex
	var events []driver.Event
	mgr := &watchBackgroundTime{
		grace: grace,
		start: func(reason string, block func(bool)) {
			started <- &fakeExpiringActivity{
				reason:   reason,
				block:    block,
				started:  make(chan struct{}),
				returned: make(chan struct{}),
			}
		},
	}
	return mgr, started, &events, &mu
}

func TestWatchBackgroundTimeReleaseEndsActivityOnce(t *testing.T) {
	mgr, started, events, mu := newFakeActivityHarness(time.Second)
	dispatch := func(ev driver.Event) {
		mu.Lock()
		*events = append(*events, ev)
		mu.Unlock()
	}

	mgr.hold(1, "", dispatch)
	act := <-started
	if act.reason != defaultWatchBackgroundReason {
		t.Fatalf("empty reason normalized to %q, want %q", act.reason, defaultWatchBackgroundReason)
	}
	act.grant()

	// Duplicate hold with the same ID must not start a second activity.
	mgr.hold(1, "duplicate", dispatch)
	select {
	case <-started:
		t.Fatal("duplicate hold ID started a second expiring activity")
	default:
	}

	// Block stays alive off the caller goroutine while held.
	select {
	case <-act.returned:
		t.Fatal("expiring activity returned before release")
	case <-time.After(20 * time.Millisecond):
	}

	// Release unblocks the activity once; a second release is a no-op.
	mgr.release(1)
	mgr.release(1)
	select {
	case <-act.returned:
	case <-time.After(time.Second):
		t.Fatal("expiring activity did not return after release")
	}

	// Late system expiry after release must be ignored.
	act.expire()
	if mgr.activeCount() != 0 || mgr.totalCount() != 0 {
		t.Fatalf("counts after release = active:%d total:%d, want 0/0", mgr.activeCount(), mgr.totalCount())
	}
	mu.Lock()
	gotEvents := len(*events)
	mu.Unlock()
	if gotEvents != 0 {
		t.Fatalf("dispatched %d events after release, want 0", gotEvents)
	}
}

func TestWatchBackgroundTimeReleasedBeforeBlockStarts(t *testing.T) {
	mgr, started, events, mu := newFakeActivityHarness(time.Second)
	dispatch := func(ev driver.Event) {
		mu.Lock()
		*events = append(*events, ev)
		mu.Unlock()
	}

	mgr.hold(7, "early release", dispatch)
	act := <-started

	// Release before Foundation invokes block(false).
	mgr.release(7)
	act.grant()
	select {
	case <-act.returned:
	case <-time.After(time.Second):
		t.Fatal("block(false) blocked even though hold was already released")
	}

	// Subsequent block(true) is ignored too.
	act.expire()
	mu.Lock()
	gotEvents := len(*events)
	mu.Unlock()
	if gotEvents != 0 {
		t.Fatalf("dispatched %d events for pre-released hold, want 0", gotEvents)
	}
	if mgr.activeCount() != 0 || mgr.totalCount() != 0 {
		t.Fatalf("counts = active:%d total:%d, want 0/0", mgr.activeCount(), mgr.totalCount())
	}
}

func TestWatchBackgroundTimeExpiryRunsGraceAndEndsOnce(t *testing.T) {
	mgr, started, events, mu := newFakeActivityHarness(80 * time.Millisecond)
	dispatch := func(ev driver.Event) {
		mu.Lock()
		*events = append(*events, ev)
		mu.Unlock()
	}

	mgr.hold(2, "upload", dispatch)
	act := <-started
	if act.reason != "upload" {
		t.Fatalf("reason = %q, want %q", act.reason, "upload")
	}
	act.grant()

	// System expires the activity; a second expiry callback is idempotent.
	act.expire()
	act.expire()

	mu.Lock()
	got := append([]driver.Event(nil), (*events)...)
	mu.Unlock()
	if len(got) != 1 || got[0].Kind != driver.EventBackgroundTimeExpired || got[0].Count != 2 {
		t.Fatalf("events = %+v, want one EventBackgroundTimeExpired for 2", got)
	}

	// Core sends ItemReleaseBackgroundTime right after receiving EventBackgroundTimeExpired;
	// release(2) must leave the grace period intact so the app's expired handler can finish.
	mgr.release(2)
	select {
	case <-act.returned:
		t.Fatal("expiring activity ended immediately instead of waiting out its grace period")
	case <-time.After(20 * time.Millisecond):
	}

	// After the grace period, the activity returns cleanly once.
	select {
	case <-act.returned:
	case <-time.After(time.Second):
		t.Fatal("expiring activity did not return after grace period")
	}
	if mgr.activeCount() != 0 || mgr.totalCount() != 0 {
		t.Fatalf("counts after grace = active:%d total:%d, want 0/0", mgr.activeCount(), mgr.totalCount())
	}
}

func TestWatchBackgroundTimeRefusalAndNilStarterExpireOnce(t *testing.T) {
	t.Run("async refusal", func(t *testing.T) {
		mgr, started, events, mu := newFakeActivityHarness(time.Second)
		dispatch := func(ev driver.Event) {
			mu.Lock()
			*events = append(*events, ev)
			mu.Unlock()
		}

		mgr.hold(3, "refused", dispatch)
		act := <-started
		// System refuses without ever calling block(false).
		act.expire()
		act.expire()

		mu.Lock()
		got := append([]driver.Event(nil), (*events)...)
		mu.Unlock()
		if len(got) != 1 || got[0].Kind != driver.EventBackgroundTimeExpired || got[0].Count != 3 {
			t.Fatalf("events = %+v, want one EventBackgroundTimeExpired for 3", got)
		}
		if mgr.activeCount() != 0 || mgr.totalCount() != 0 {
			t.Fatalf("counts after refusal = active:%d total:%d, want 0/0", mgr.activeCount(), mgr.totalCount())
		}
		// Release after refusal is a safe no-op.
		mgr.release(3)
	})

	t.Run("sync refusal", func(t *testing.T) {
		var events []driver.Event
		mgr := &watchBackgroundTime{
			grace: time.Second,
			start: func(_ string, block func(bool)) {
				block(true)
			},
		}
		mgr.hold(4, "sync refused", func(ev driver.Event) { events = append(events, ev) })
		if len(events) != 1 || events[0].Kind != driver.EventBackgroundTimeExpired || events[0].Count != 4 {
			t.Fatalf("events = %+v, want one EventBackgroundTimeExpired for 4", events)
		}
		if mgr.activeCount() != 0 || mgr.totalCount() != 0 {
			t.Fatalf("counts after sync refusal = active:%d total:%d, want 0/0", mgr.activeCount(), mgr.totalCount())
		}
	})

	t.Run("nil starter", func(t *testing.T) {
		var events []driver.Event
		mgr := &watchBackgroundTime{grace: time.Second}
		mgr.hold(5, "unavailable", func(ev driver.Event) { events = append(events, ev) })
		if len(events) != 1 || events[0].Kind != driver.EventBackgroundTimeExpired || events[0].Count != 5 {
			t.Fatalf("events = %+v, want one EventBackgroundTimeExpired for 5", events)
		}
	})
}

func TestWatchBackgroundTimeDisposalReleaseAllAndClose(t *testing.T) {
	mgr, started, events, mu := newFakeActivityHarness(5 * time.Second)
	dispatch := func(ev driver.Event) {
		mu.Lock()
		*events = append(*events, ev)
		mu.Unlock()
	}

	mgr.hold(10, "first", dispatch)
	act1 := <-started
	act1.grant()

	mgr.hold(11, "second", dispatch)
	act2 := <-started
	act2.grant()

	// Expire the second hold so it is waiting in its long grace period.
	act2.expire()
	if mgr.activeCount() != 1 || mgr.totalCount() != 2 {
		t.Fatalf("counts before releaseAll = active:%d total:%d, want 1/2", mgr.activeCount(), mgr.totalCount())
	}

	// releaseAll ends both the active hold and the in-grace hold immediately.
	mgr.releaseAll()
	for name, act := range map[string]*fakeExpiringActivity{"first": act1, "second": act2} {
		select {
		case <-act.returned:
		case <-time.After(time.Second):
			t.Fatalf("%s activity did not end on releaseAll", name)
		}
	}
	if mgr.activeCount() != 0 || mgr.totalCount() != 0 {
		t.Fatalf("counts after releaseAll = active:%d total:%d, want 0/0", mgr.activeCount(), mgr.totalCount())
	}

	// After releaseAll (without close), new holds still work.
	mgr.hold(12, "third", dispatch)
	act3 := <-started
	act3.grant()

	// close ends remaining holds and ignores any new ones.
	mgr.close()
	select {
	case <-act3.returned:
	case <-time.After(time.Second):
		t.Fatal("third activity did not end on close")
	}

	mgr.hold(13, "after close", dispatch)
	select {
	case <-started:
		t.Fatal("closed manager started a new activity")
	default:
	}

	// Exactly one expiry event was dispatched (for id 11 before releaseAll).
	mu.Lock()
	got := append([]driver.Event(nil), (*events)...)
	mu.Unlock()
	if len(got) != 1 || got[0].Count != 11 {
		t.Fatalf("events = %+v, want only expiry for 11", got)
	}
}

func TestWatchBackgroundTimeConcurrentReleaseAndExpiry(t *testing.T) {
	const n = 64
	var expiredCount [n]atomic.Int32
	var returned atomic.Int32
	var wg sync.WaitGroup

	mgr := &watchBackgroundTime{
		grace: 5 * time.Millisecond,
		start: func(_ string, block func(bool)) {
			wg.Add(2)
			go func() {
				defer wg.Done()
				block(false)
				returned.Add(1)
			}()
			go func() {
				defer wg.Done()
				block(true)
			}()
		},
	}

	dispatch := func(ev driver.Event) {
		if ev.Kind == driver.EventBackgroundTimeExpired {
			expiredCount[ev.Count].Add(1)
		}
	}

	for i := range uint32(n) {
		mgr.hold(i, "race", dispatch)
		go mgr.release(i)
	}
	wg.Wait()
	mgr.close()

	if got := returned.Load(); got != n {
		t.Fatalf("returned = %d, want %d", got, n)
	}
	for i := range n {
		if c := expiredCount[i].Load(); c > 1 {
			t.Fatalf("id %d expired %d times, want at most 1", i, c)
		}
	}
	if mgr.activeCount() != 0 || mgr.totalCount() != 0 {
		t.Fatalf("leftover counts = active:%d total:%d, want 0/0", mgr.activeCount(), mgr.totalCount())
	}
}
