//go:build js && wasm

package web

import (
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstorage"
)

// localStorage is webstorage.Local shared with the other tabs of the origin.
// The browser reports their changes with the storage event, whose new value is
// left alone: an event queued before this tab wrote the key carries a value
// this tab has since replaced, so the store reads the key again instead.
type localStorage struct {
	*webstorage.Local
	listeners listeners
	closed    bool
}

var (
	_ driver.StorageBackendWithChanges = (*localStorage)(nil)
	_ driver.StorageBackendWithErrors  = (*localStorage)(nil)
)

func newLocalStorage(id string) *localStorage {
	return &localStorage{Local: webstorage.NewLocal(id)}
}

func (b *localStorage) Watch(changed func(keys ...string)) {
	if b.closed {
		return
	}
	b.listeners.on(js.Global(), "storage", func(e js.Value) {
		switch key, all, ok := b.Changed(e); {
		case !ok:
		case all:
			changed()
		default:
			changed(key)
		}
	})
	watchPageRestored(&b.listeners, changed)
}

func (b *localStorage) close() {
	b.closed = true
	b.listeners.release()
}

// watchPageRestored reports every entry changed when the page comes back from
// the back-forward cache, where it hears of no changes.
func watchPageRestored(ls *listeners, changed func(keys ...string)) {
	ls.on(js.Global(), "pageshow", func(e js.Value) {
		if e.Get("persisted").Truthy() {
			changed()
		}
	})
}
