package core

import (
	"errors"
	"maps"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// sharedBackend keeps entries another tab changes too: elsewhere changes them
// behind the store's back, and report delivers the browser's event.
type sharedBackend struct {
	kept    map[string]string
	loads   int
	loadErr error
	readErr error
	changed func(keys ...string)
}

func (b *sharedBackend) Load() (map[string]string, error) {
	b.loads++
	return maps.Clone(b.kept), b.loadErr
}

func (b *sharedBackend) Write(c StorageChange) {
	switch c.Op {
	case StorageSet:
		b.kept[c.Key] = c.Value
	case StorageRemove:
		delete(b.kept, c.Key)
	case StorageClear:
		clear(b.kept)
	}
}

func (b *sharedBackend) Watch(changed func(keys ...string)) { b.changed = changed }

func (b *sharedBackend) Read(key string) (string, bool, error) {
	v, ok := b.kept[key]
	return v, ok, b.readErr
}

// report tells the store of keys and waits until it has read them.
func (b *sharedBackend) report(g *graph, keys ...string) {
	b.changed(keys...)
	synctest.Wait()
	g.drain()
}

func TestStorageFollowsChangesMadeElsewhere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &sharedBackend{kept: map[string]string{"k": "old", "same": "x", "gone": "y"}}
		store := NewStoreWithQuota(b, 40)
		g := newGraph(store)
		s := g.root.Storage()
		var seen []string
		var same, keys int
		g.root.Effect(func() { v, _ := s.GetItem("k"); seen = append(seen, v) })
		g.root.Effect(func() { s.GetItem("same"); same++ })
		g.root.Effect(func() { s.Keys(); keys++ })

		// The store answers from memory until the backend reports.
		b.kept["k"] = "new"
		if v, _ := s.GetItem("k"); v != "old" {
			t.Fatalf("before the report k = %q", v)
		}
		b.report(g, "k")
		if v, _ := s.GetItem("k"); v != "new" {
			t.Fatalf("after the report k = %q", v)
		}
		// A merge now keeps the other tab's change.
		v, _ := s.GetItem("k")
		if err := s.SetItem("k", v+"+mine"); err != nil {
			t.Fatal(err)
		}
		if b.kept["k"] != "new+mine" {
			t.Fatalf("merged k = %q", b.kept["k"])
		}

		// A key removed elsewhere goes.
		delete(b.kept, "gone")
		b.report(g, "gone")
		if _, ok := s.GetItem("gone"); ok {
			t.Fatal("a key removed elsewhere is still there")
		}

		// A report without keys, a cleared storage, loads every entry again.
		clear(b.kept)
		b.kept["same"] = "x"
		b.report(g)
		if got := s.Keys(); !slices.Equal(got, []string{"same"}) || b.loads != 2 {
			t.Fatalf("keys = %v after %d loads", got, b.loads)
		}
		if want := []string{"old", "new", "new+mine", ""}; !slices.Equal(seen, want) {
			t.Fatalf("k's reader saw %q, want %q", seen, want)
		}
		if same != 1 {
			t.Fatalf("the reader of an unchanged key ran %d times", same)
		}
		if keys != 5 {
			t.Fatalf("the reader of the keys ran %d times, want 5", keys)
		}
		if want := len("same") + len("x"); store.bytes != want {
			t.Fatalf("bytes = %d, want %d", store.bytes, want)
		}
	})
}

// The report of another tab's change can arrive after this tab wrote the key.
func TestStorageLateReportKeepsLaterLocalWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &sharedBackend{kept: map[string]string{}}
		g := newGraph(NewStore(b))
		s := g.root.Storage()
		s.Keys()
		runs := 0
		b.kept["k"] = "theirs"
		if err := s.SetItem("k", "mine"); err != nil {
			t.Fatal(err)
		}
		g.root.Effect(func() { s.GetItem("k"); runs++ })
		b.report(g, "k")
		if v, _ := s.GetItem("k"); v != "mine" || runs != 1 {
			t.Fatalf("k = %q after %d runs, want the local value and no rerun", v, runs)
		}
		// What this tab removed since stays removed.
		s.RemoveItem("k")
		b.report(g, "k")
		if v, ok := s.GetItem("k"); ok {
			t.Fatalf("a removed key came back as %q", v)
		}
	})
}

func TestStorageUnreadableReportKeepsEntries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &sharedBackend{kept: map[string]string{"k": "1"}}
		g := newGraph(NewStore(b))
		s := g.root.Storage()
		s.Keys()
		b.kept["k"] = "2"
		b.readErr, b.loadErr = errors.New("unreadable"), errors.New("unreadable")
		b.report(g, "k")
		b.report(g)
		if v, _ := s.GetItem("k"); v != "1" || s.Err() != nil {
			t.Fatalf("k = %q, Err = %v", v, s.Err())
		}
		b.readErr = nil
		b.report(g, "k")
		if v, _ := s.GetItem("k"); v != "2" {
			t.Fatalf("k = %q once readable", v)
		}

		// A storage that never loaded stays unreadable.
		failed := &sharedBackend{loadErr: errors.New("denied")}
		fg := newGraph(NewStore(failed))
		fs := fg.root.Storage()
		fs.Keys()
		failed.loadErr, failed.kept = nil, map[string]string{"k": "1"}
		failed.report(fg, "k")
		if _, ok := fs.GetItem("k"); ok || fs.Err() == nil {
			t.Fatal("a report revived a storage that could not be loaded")
		}
	})
}

func TestPersistedFollowsChangesMadeElsewhere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &sharedBackend{kept: map[string]string{}}
		g := newGraph(NewStore(b))
		n := NewPersisted(g.root, "n", 7, PersistOptions{})
		var seen []int
		g.root.Effect(func() { seen = append(seen, n.Get()) })
		b.kept["n"] = `{"version":0,"value":3}`
		b.report(g, "n")
		if err := n.Update(func(v int) int { return v + 1 }); err != nil {
			t.Fatal(err)
		}
		// A value that does not decode reads as the default and stays kept.
		b.kept["n"] = `{"version":0,"value":"three"}`
		b.report(g, "n")
		if want := []int{7, 3, 4, 7}; !slices.Equal(seen, want) || n.Err() == nil {
			t.Fatalf("saw %v, want %v; Err = %v", seen, want, n.Err())
		}
		if b.kept["n"] != `{"version":0,"value":"three"}` {
			t.Fatalf("kept = %s", b.kept["n"])
		}
	})
}

type unwatchableSharedBackend struct {
	sharedBackend
	watches   int
	unwatches int
}

func (b *unwatchableSharedBackend) Watch(changed func(keys ...string)) {
	b.watches++
	b.sharedBackend.Watch(changed)
}

func (b *unwatchableSharedBackend) Unwatch() {
	b.unwatches++
	b.changed = nil
}

func TestStorageUnwatchableBackendPausesAndResumes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &unwatchableSharedBackend{
			kept: map[string]string{"k": "1"},
		}
		store := NewStore(b)

		// Probing Damaged with no attached graph does not start watching.
		if err := store.Damaged(); err != nil {
			t.Fatalf("Damaged = %v", err)
		}
		if b.watches != 0 || b.unwatches != 0 {
			t.Fatalf("probed store watches=%d unwatches=%d, want 0/0", b.watches, b.unwatches)
		}

		// Attaching a graph starts watching and loads any changes made since.
		b.kept["k"] = "2"
		g1 := newGraph(store)
		s1 := g1.root.Storage()
		synctest.Wait()
		g1.drain()
		if b.watches != 1 || b.unwatches != 0 {
			t.Fatalf("after attach watches=%d unwatches=%d, want 1/0", b.watches, b.unwatches)
		}
		if v, ok := s1.GetItem("k"); !ok || v != "2" {
			t.Fatalf("s1 k = (%q, %v), want (2, true)", v, ok)
		}

		// Disposing the last graph stops watching cleanly.
		g1.root.Dispose()
		if b.unwatches != 1 {
			t.Fatalf("after dispose unwatches=%d, want 1", b.unwatches)
		}

		// Changes written while no graph is attached are picked up when a new graph attaches.
		b.kept["k"] = "3"
		g2 := newGraph(store)
		s2 := g2.root.Storage()
		synctest.Wait()
		g2.drain()
		if b.watches != 2 || b.unwatches != 1 {
			t.Fatalf("after reattach watches=%d unwatches=%d, want 2/1", b.watches, b.unwatches)
		}
		if v, ok := s2.GetItem("k"); !ok || v != "3" {
			t.Fatalf("s2 k = (%q, %v), want (3, true)", v, ok)
		}
		g2.root.Dispose()
		if b.unwatches != 2 {
			t.Fatalf("after second dispose unwatches=%d, want 2", b.unwatches)
		}
	})
}

type blockingUnwatchBackend struct {
	unwatchableSharedBackend
	inLoad        chan struct{}
	releaseLoad   chan struct{}
	unwatched     atomic.Bool
	loadAfterStop atomic.Bool
	readAfterStop atomic.Bool
	blockNextLoad atomic.Bool
	notifyOnWrite atomic.Bool
}

func (b *blockingUnwatchBackend) Load() (map[string]string, error) {
	if b.unwatched.Load() {
		b.loadAfterStop.Store(true)
	}
	if b.blockNextLoad.Swap(false) {
		close(b.inLoad)
		<-b.releaseLoad
	}
	return b.unwatchableSharedBackend.Load()
}

func (b *blockingUnwatchBackend) Read(key string) (string, bool, error) {
	if b.unwatched.Load() {
		b.readAfterStop.Store(true)
	}
	return b.unwatchableSharedBackend.Read(key)
}

func (b *blockingUnwatchBackend) WriteErr(c StorageChange) error {
	b.Write(c)
	if b.notifyOnWrite.Load() && b.changed != nil {
		b.changed()
	}
	return nil
}

func (b *blockingUnwatchBackend) Unwatch() {
	b.unwatchableSharedBackend.Unwatch()
	b.unwatched.Store(true)
}

func TestStorageUnwatchStopsPendingRefresh(t *testing.T) {
	t.Run("queued_refresh_during_in_flight_load", func(t *testing.T) {
		b := &blockingUnwatchBackend{
			kept:        map[string]string{"k": "1"},
			inLoad:      make(chan struct{}),
			releaseLoad: make(chan struct{}),
		}
		store := NewStore(b)
		g := newGraph(store)
		s := g.root.Storage()
		s.Keys()

		disposing := make(chan struct{})
		g.root.addCleanup(func() { close(disposing) })

		// Start an async refresh and hold it inside Load so a second change
		// queues in stale while Dispose waits for mu on the graph goroutine.
		b.blockNextLoad.Store(true)
		b.changed()
		<-b.inLoad
		b.changed()

		go func() {
			<-disposing
			time.Sleep(5 * time.Millisecond)
			close(b.releaseLoad)
		}()
		g.root.Dispose()

		// Confirm the refresh goroutine has already exited before Dispose returned.
		store.stale.Lock()
		running := store.stale.running
		store.stale.Unlock()
		if running {
			t.Fatal("refresh goroutine still running after Dispose")
		}
		if b.loadAfterStop.Load() || b.readAfterStop.Load() {
			t.Fatalf("refresh touched backend after Unwatch (load=%v read=%v)", b.loadAfterStop.Load(), b.readAfterStop.Load())
		}
	})

	t.Run("write_triggered_refresh_does_not_outlive_dispose", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			b := &blockingUnwatchBackend{
				kept:        map[string]string{"k": "1"},
				inLoad:      make(chan struct{}),
				releaseLoad: make(chan struct{}),
			}
			b.notifyOnWrite.Store(true)
			store := NewStore(b)
			g := newGraph(store)
			s := g.root.Storage()
			s.Keys()

			// WriteErr reports a change while Store.mu is held, spawning refresh
			// right before the caller disposes the root.
			if err := s.SetItem("k", "2"); err != nil {
				t.Fatal(err)
			}
			g.root.Dispose()
			store.stale.Lock()
			running := store.stale.running
			store.stale.Unlock()
			if running {
				t.Fatal("refresh goroutine still running after Dispose")
			}
			synctest.Wait()

			if b.loadAfterStop.Load() || b.readAfterStop.Load() {
				t.Fatalf("refresh touched backend after Unwatch (load=%v read=%v)", b.loadAfterStop.Load(), b.readAfterStop.Load())
			}
		})
	})
}
