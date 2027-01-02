//go:build android || nsgoandroidhost

package android

import (
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type removableStorageObserver struct {
	mu       sync.Mutex
	watching bool
	first    chan driver.RemovableStorage
	changed  func(driver.RemovableStorage)
}

var androidRemovableStorage removableStorageObserver

type removableStorageWatcher struct {
	s *surface
}

// WatchRemovableStorage starts watching Android's StorageManager / UsbManager
// when the runtime negotiated featRemovableStorage; older prebuilt runtimes
// report Supported == false without writing extRemovableStorage onto the pipe.
func (w removableStorageWatcher) WatchRemovableStorage(changed func(driver.RemovableStorage)) (driver.RemovableStorage, func()) {
	if w.s == nil || w.s.protocolFeatures.Load()&featRemovableStorage == 0 {
		return driver.RemovableStorage{Supported: false}, nil
	}
	first := make(chan driver.RemovableStorage, 1)
	androidRemovableStorage.mu.Lock()
	androidRemovableStorage.watching = true
	androidRemovableStorage.first = first
	androidRemovableStorage.changed = changed
	androidRemovableStorage.mu.Unlock()

	w.s.sendExtended(extRemovableStorage, func(wr *writer) {
		wr.byte(removableStorageWatch)
	})

	initial := driver.RemovableStorage{Supported: true}
	select {
	case initial = <-first:
	case <-time.After(250 * time.Millisecond):
	}

	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			androidRemovableStorage.mu.Lock()
			if androidRemovableStorage.first == first {
				androidRemovableStorage.watching = false
				androidRemovableStorage.first = nil
				androidRemovableStorage.changed = nil
			}
			androidRemovableStorage.mu.Unlock()
			if w.s.protocolFeatures.Load()&featRemovableStorage != 0 {
				w.s.sendExtended(extRemovableStorage, func(wr *writer) {
					wr.byte(removableStorageStop)
				})
			}
		})
	}
	return initial, stop
}

func deliverRemovableStorage(payload []byte) {
	state := decodeRemovableStorage(payload)
	androidRemovableStorage.mu.Lock()
	if !androidRemovableStorage.watching {
		androidRemovableStorage.mu.Unlock()
		return
	}
	first := androidRemovableStorage.first
	cb := androidRemovableStorage.changed
	androidRemovableStorage.mu.Unlock()

	if first != nil {
		select {
		case first <- state:
		default:
		}
	}
	if cb != nil {
		cb(state)
	}
}
