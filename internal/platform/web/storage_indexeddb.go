//go:build js && wasm

package web

import (
	"fmt"
	"sync"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/webstorage"
)

const (
	indexedStorageQuota = 64 << 20
	indexedEntries      = "entries"
)

// indexedStorage keeps the app's entries in one database per app ID, with
// the core store's partition prefixes left intact in the keys. The engine
// goroutine can wait for the browser; JavaScript callbacks must not wait for
// it while it does. The core Store serializes Load and WriteErr.
type indexedStorage struct {
	name string
	db   js.Value

	mu      sync.Mutex
	pending chan struct{}
	closed  bool

	// channel tells the app's other tabs which keys this one committed, as
	// IndexedDB has no event of its own: an array of one key, or null for a
	// cleared store. It carries no values: reports and commits can cross, so
	// the tab told reads the key again.
	channel   js.Value
	listeners listeners
}

var (
	_ driver.StorageBackendWithChanges = (*indexedStorage)(nil)
	_ driver.StorageBackendWithErrors  = (*indexedStorage)(nil)
)

func newIndexedStorage(id string) *indexedStorage {
	return &indexedStorage{name: "nsgo:" + webstorage.AppID(id), pending: make(chan struct{})}
}

// waiting closes when a storage operation needs the browser event loop.
func (b *indexedStorage) waiting() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pending
}

func (b *indexedStorage) beginWait() {
	b.mu.Lock()
	close(b.pending)
	b.mu.Unlock()
}

func (b *indexedStorage) endWait() {
	b.mu.Lock()
	b.pending = make(chan struct{})
	b.mu.Unlock()
}

func (b *indexedStorage) close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.closed = true
	db := b.db
	b.db = js.Undefined()
	channel := b.channel
	b.channel = js.Undefined()
	b.mu.Unlock()
	b.listeners.release()
	if channel.Truthy() {
		channel.Call("close")
	}
	if db.Truthy() {
		db.Call("close")
	}
}

func (b *indexedStorage) Watch(changed func(keys ...string)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	watchPageRestored(&b.listeners, changed)
	var err error
	func() {
		defer webstorage.Catch("BroadcastChannel", &err)
		if api := webstorage.Global("BroadcastChannel"); api.Truthy() {
			b.channel = api.New(b.name)
		}
	}()
	if err != nil {
		logging.Errorf("nsgo: the app's storage cannot follow other tabs: %v", err)
	}
	if !b.channel.Truthy() {
		return
	}
	b.listeners.on(b.channel, "message", func(e js.Value) {
		if keys := e.Get("data"); keys.Truthy() {
			changed(keys.Index(0).String())
		} else {
			changed()
		}
	})
}

// announce tells the app's other tabs of the committed change c. Failing to
// is not a failure of the change.
func (b *indexedStorage) announce(c driver.StorageChange) {
	b.mu.Lock()
	channel := b.channel
	b.mu.Unlock()
	if !channel.Truthy() {
		return
	}
	var err error
	defer func() {
		if err != nil {
			logging.Errorf("nsgo: other tabs could not be told of a change to the app's storage: %v", err)
		}
	}()
	defer webstorage.Catch("BroadcastChannel", &err)
	if c.Op == driver.StorageClear {
		channel.Call("postMessage", nil)
	} else {
		channel.Call("postMessage", []any{c.Key})
	}
}

func (b *indexedStorage) Read(key string) (value string, ok bool, err error) {
	defer webstorage.Catch("IndexedDB read", &err)
	b.mu.Lock()
	db := b.db
	b.mu.Unlock()
	if !db.Truthy() {
		return "", false, fmt.Errorf("IndexedDB is closed")
	}
	tx := db.Call("transaction", indexedEntries, "readonly")
	request := tx.Call("objectStore", indexedEntries).Call("get", key)
	b.beginWait()
	defer b.endWait()
	if err := waitIndexedTransaction(tx); err != nil {
		return "", false, err
	}
	v := request.Get("result")
	if v.IsUndefined() {
		return "", false, nil
	}
	return v.String(), true, nil
}

func (b *indexedStorage) Load() (entries map[string]string, err error) {
	defer webstorage.Catch("IndexedDB load", &err)
	b.mu.Lock()
	db := b.db
	b.mu.Unlock()
	if db.Truthy() {
		// Loading again after other tabs' changes.
		b.beginWait()
		defer b.endWait()
		return loadIndexedEntries(db)
	}
	api := webstorage.Global("indexedDB")
	if !api.Truthy() {
		return nil, fmt.Errorf("IndexedDB is unavailable")
	}
	request := api.Call("open", b.name)
	b.beginWait()
	defer b.endWait()
	db, err = openIndexedStorage(request)
	if err != nil {
		return nil, err
	}
	loaded := false
	defer func() {
		if !loaded {
			db.Call("close")
		}
	}()

	if entries, err = loadIndexedEntries(db); err != nil {
		return nil, err
	}
	b.mu.Lock()
	if !b.closed {
		b.db = db
		loaded = true
	}
	b.mu.Unlock()
	return entries, nil
}

func loadIndexedEntries(db js.Value) (map[string]string, error) {
	// Both requests use the same readonly snapshot and enumerate the store
	// in the same key order. Neither needs a round trip per entry.
	tx := db.Call("transaction", indexedEntries, "readonly")
	store := tx.Call("objectStore", indexedEntries)
	keys, values := store.Call("getAllKeys"), store.Call("getAll")
	if err := waitIndexedTransaction(tx); err != nil {
		return nil, err
	}
	ks, vs := keys.Get("result"), values.Get("result")
	n := ks.Length()
	entries := make(map[string]string, n)
	for i := range n {
		entries[ks.Index(i).String()] = vs.Index(i).String()
	}
	return entries, nil
}

func openIndexedStorage(request js.Value) (js.Value, error) {
	done := make(chan error, 1)
	var ls listeners
	defer ls.release()
	var upgradeErr error
	ls.on(request, "upgradeneeded", func(js.Value) {
		func() {
			defer webstorage.Catch("IndexedDB upgrade", &upgradeErr)
			request.Get("result").Call("createObjectStore", indexedEntries)
		}()
		if upgradeErr != nil {
			request.Get("transaction").Call("abort")
		}
	})
	ls.on(request, "success", func(js.Value) { done <- nil })
	ls.on(request, "error", func(js.Value) {
		if upgradeErr != nil {
			done <- upgradeErr
		} else {
			done <- indexedError("open", request.Get("error"))
		}
	})
	if err := <-done; err != nil {
		return js.Undefined(), err
	}
	return request.Get("result"), nil
}

func (b *indexedStorage) Write(c driver.StorageChange) {
	if err := b.WriteErr(c); err != nil {
		logging.Errorf("nsgo: the app's storage could not be written: %v", err)
	}
}

func (b *indexedStorage) WriteErr(c driver.StorageChange) (err error) {
	defer webstorage.Catch("IndexedDB write", &err)
	b.mu.Lock()
	db := b.db
	closed := b.closed
	b.mu.Unlock()
	if closed || !db.Truthy() {
		return fmt.Errorf("IndexedDB is closed")
	}
	tx := db.Call("transaction", indexedEntries, "readwrite", map[string]any{"durability": "strict"})
	store := tx.Call("objectStore", indexedEntries)
	switch c.Op {
	case driver.StorageSet:
		store.Call("put", c.Value, c.Key)
	case driver.StorageRemove:
		store.Call("delete", c.Key)
	case driver.StorageClear:
		store.Call("clear")
	}
	b.beginWait()
	defer b.endWait()
	if err := waitIndexedTransaction(tx); err != nil {
		return err
	}
	b.announce(c)
	return nil
}

// A request's success event does not mean the transaction committed. A
// quota error or abort can still roll it back before the complete event.
func waitIndexedTransaction(tx js.Value) error {
	done := make(chan error, 1)
	var ls listeners
	defer ls.release()
	ls.on(tx, "complete", func(js.Value) { done <- nil })
	ls.on(tx, "abort", func(js.Value) { done <- indexedError("transaction aborted", tx.Get("error")) })
	return <-done
}

func indexedError(op string, e js.Value) error {
	if !e.Truthy() {
		return fmt.Errorf("IndexedDB %s", op)
	}
	return fmt.Errorf("IndexedDB %s: %s", op, e.Call("toString").String())
}
