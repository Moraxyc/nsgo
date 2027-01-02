//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"os"
	"slices"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestRemovableStorageWatcherLegacyRuntimeDegradesCleanly(t *testing.T) {
	s := &surface{}
	initial, stop := (removableStorageWatcher{s: s}).WatchRemovableStorage(func(driver.RemovableStorage) {
		t.Error("unexpected callback on legacy runtime")
	})
	if initial.Supported || initial.Present() || stop != nil {
		t.Fatalf("legacy runtime returned %+v with stop!=nil=%t, want unsupported with nil stop", initial, stop != nil)
	}
}

func TestRemovableStorageWatcherPipeWatchUpdateAndStop(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()

	s := &surface{out: pw}
	s.extendedMessages.Store(true)
	s.protocolFeatures.Store(featRemovableStorage)

	encodePayload := func(vols ...driver.RemovableStorageVolume) []byte {
		var w writer
		w.byte(1)
		w.u32(uint32(len(vols)))
		for _, v := range vols {
			w.str(v.ID)
			w.str(v.Name)
			w.str(v.Path)
			w.flags(v.ReadOnly)
		}
		return w.buf
	}

	usb := driver.RemovableStorageVolume{ID: "storage:ABCD-1234", Name: "USB Drive", Path: "/storage/ABCD-1234"}
	ops := make(chan byte, 4)
	go func() {
		in := bufio.NewReader(pr)
		for range 2 {
			kind, payload, err := readMessage(in)
			if err != nil || kind != msgExtended || len(payload) < 2 || payload[0] != extRemovableStorage {
				return
			}
			op := payload[1]
			ops <- op
			if op == removableStorageWatch {
				deliverRemovableStorage(encodePayload(usb))
			}
		}
	}()

	var (
		mu      sync.Mutex
		updates []driver.RemovableStorage
	)
	initial, stop := (removableStorageWatcher{s: s}).WatchRemovableStorage(func(st driver.RemovableStorage) {
		mu.Lock()
		updates = append(updates, st)
		mu.Unlock()
	})
	if stop == nil {
		t.Fatal("expected non-nil stop func")
	}
	if !initial.Supported || !slices.Equal(initial.Volumes, []driver.RemovableStorageVolume{usb}) {
		t.Fatalf("initial = %+v, want %+v", initial, usb)
	}
	if op := <-ops; op != removableStorageWatch {
		t.Fatalf("first op = %d, want %d", op, removableStorageWatch)
	}

	// Simulate detach notification from Java runtime.
	deliverRemovableStorage(encodePayload())
	mu.Lock()
	gotCount := len(updates)
	last := updates[gotCount-1]
	mu.Unlock()
	if last.Present() {
		t.Fatalf("after detach, last = %+v, want empty", last)
	}

	stop()
	if op := <-ops; op != removableStorageStop {
		t.Fatalf("stop op = %d, want %d", op, removableStorageStop)
	}
	// Late delivery after stop is ignored.
	deliverRemovableStorage(encodePayload(usb))
	mu.Lock()
	afterStop := len(updates)
	mu.Unlock()
	if afterStop != gotCount {
		t.Fatalf("received %d callbacks after stop", afterStop-gotCount)
	}
}
