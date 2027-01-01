package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestCoalescedMouseMoveNeverMutatesCallerSliceAndCapsAtMax(t *testing.T) {
	e := &Engine{runner: &runner{wake: make(chan struct{}, 1), maxBatchMessages: -1, softLimit: -1}}

	// Caller-owned backing slice with spare capacity must never be overwritten.
	shared := make([]driver.PointerSample, 1, 8)
	shared[0] = driver.PointerSample{PagePosition: driver.Point{X: 1}, Time: time.Millisecond}
	sentinel := driver.PointerSample{PagePosition: driver.Point{X: 999}, Time: 999 * time.Millisecond}
	sharedFull := shared[:2]
	sharedFull[1] = sentinel

	e.enqueue(message{event: driver.Event{
		Kind:      driver.EventMouseMove,
		ID:        7,
		Page:      driver.Point{X: 2},
		Time:      2 * time.Millisecond,
		Coalesced: shared[:1],
	}})
	for i := 3; i <= maxCoalesced+40; i++ {
		e.enqueue(message{event: driver.Event{
			Kind: driver.EventMouseMove,
			ID:   7,
			Page: driver.Point{X: driver.Points(i)},
			Time: time.Duration(i) * time.Millisecond,
		}})
	}
	if sharedFull[1] != sentinel {
		t.Fatalf("caller slice backing array was mutated: got %+v, want %+v", sharedFull[1], sentinel)
	}
	got := e.take()
	if len(got) != 1 {
		t.Fatalf("took %d messages, want 1", len(got))
	}
	ev := got[0].event
	if ev.Page.X != driver.Points(maxCoalesced+40) {
		t.Fatalf("final Page.X = %v, want %d", ev.Page.X, maxCoalesced+40)
	}
	if len(ev.Coalesced) != maxCoalesced {
		t.Fatalf("len(Coalesced) = %d, want %d", len(ev.Coalesced), maxCoalesced)
	}
	firstWant := driver.Points(40)
	lastWant := driver.Points(maxCoalesced + 39)
	if ev.Coalesced[0].PagePosition.X != firstWant || ev.Coalesced[maxCoalesced-1].PagePosition.X != lastWant {
		t.Fatalf("coalesced range = [%v..%v], want [%v..%v]",
			ev.Coalesced[0].PagePosition.X, ev.Coalesced[maxCoalesced-1].PagePosition.X, firstWant, lastWant)
	}
}

func TestPerfRingWraparoundAndBusyCompaction(t *testing.T) {
	m := NewPerfMonitor()
	base := time.Now().Add(-10 * time.Second)
	total := perfWarmup + perfCapacity + 50
	for i := range total {
		at := base.Add(time.Duration(i) * 16 * time.Millisecond)
		m.RecordWork(time.Duration(i+1)*time.Millisecond, true)
		m.Vsync(at, 16*time.Millisecond)
		m.RecordCommit(CommitTiming{
			App:   time.Duration(i+1) * time.Microsecond,
			Core:  time.Duration(i+1) * 2 * time.Microsecond,
			Items: i + 1,
		})
	}
	snap := m.snapshotAt(base.Add(time.Duration(total-1) * 16 * time.Millisecond))
	if len(snap.Frames) != perfCapacity {
		t.Fatalf("len(Frames) = %d, want %d", len(snap.Frames), perfCapacity)
	}
	// Oldest retained frame should be index perfWarmup+50 (1-based cost = perfWarmup+51 ms).
	wantFirst := time.Duration(perfWarmup+51) * time.Millisecond
	wantLast := time.Duration(total) * time.Millisecond
	if snap.Frames[0] != wantFirst || snap.Frames[perfCapacity-1] != wantLast {
		t.Fatalf("frame costs = [%v..%v], want [%v..%v]", snap.Frames[0], snap.Frames[perfCapacity-1], wantFirst, wantLast)
	}
	if snap.Frame.Max != wantLast {
		t.Fatalf("Frame.Max = %v, want %v", snap.Frame.Max, wantLast)
	}
	bars := PerfTrace(snap, 240, 36)
	if len(bars) != perfCapacity+2 {
		t.Fatalf("len(PerfTrace) = %d, want %d", len(bars), perfCapacity+2)
	}

	// Verify RecordBusy compacts expired entries without unbounded growth.
	m2 := NewPerfMonitor()
	old := time.Now().Add(-5 * time.Second)
	m2.mu.Lock()
	for range 200 {
		m2.inner.busy = append(m2.inner.busy, busy{at: old, d: time.Millisecond})
	}
	m2.mu.Unlock()
	m2.RecordBusy(2 * time.Millisecond)
	m2.mu.Lock()
	live := len(m2.inner.busy) - m2.inner.busyHead
	head := m2.inner.busyHead
	m2.mu.Unlock()
	if live != 1 || head != 0 {
		t.Fatalf("RecordBusy compaction: live=%d head=%d, want live=1 head=0", live, head)
	}
}

func TestStorageLogReplayAndLaunchJSONEdgeCases(t *testing.T) {
	var log []byte
	log = appendChange(log, driver.StorageChange{Op: driver.StorageSet, Key: "a", Value: "1"})
	log = appendChange(log, driver.StorageChange{Op: driver.StorageSet, Key: "b", Value: "two\n\"quoted\""})
	log = appendChange(log, driver.StorageChange{Op: driver.StorageRemove, Key: "a"})
	log = append(log, `["set","c","truncated`...)
	entries := map[string]string{}
	applied, damaged := replayLog(entries, log)
	if applied <= 0 || damaged || len(entries) != 1 || entries["b"] != "two\n\"quoted\"" {
		t.Fatalf("replayLog: applied=%d damaged=%v entries=%v", applied, damaged, entries)
	}

	// Verify unicode escapes and surrogates in Launch JSON.
	raw := []byte(`{"files":["a\u0020b","\uD83D\uDE80"],"task":"hello\nworld"}`)
	l, task, err := UnmarshalLaunchJSON(raw)
	if err != nil {
		t.Fatalf("UnmarshalLaunchJSON: %v", err)
	}
	if !slices.Equal(l.Files, []string{"a b", "🚀"}) || task != "hello\nworld" {
		t.Fatalf("got (%+v, %q)", l, task)
	}
}
