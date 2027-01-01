package gpu

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestUploadsDoNotPileUp checks that data written before the first Submit reaches the backend in bounded pieces and in order, with at most maxUploadsInFlight of them on the way to the GPU.
func TestUploadsDoNotPileUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dev := newTestFenceDevice(2)
		var frames []driver.GPUFrame
		var running atomic.Int32
		most := int32(0)
		dev.submitFn = func(f driver.GPUFrame) {
			frames = append(frames, f)
			most = max(most, running.Add(1))
			go func() {
				time.Sleep(10 * time.Millisecond) // the GPU copies
				running.Add(-1)
				f.OnComplete()
			}()
		}
		const writes = 60
		data := make([]byte, 8<<20)
		for i := range writes {
			op := driver.GPUResourceOp{Kind: driver.GPUOpWriteTexture, ID: driver.GPUID(i + 1), Data: data}
			if i%2 == 1 { // the first contents of a buffer count too
				op = driver.GPUResourceOp{Kind: driver.GPUOpCreateBuffer, ID: op.ID, Buffer: &driver.GPUBufferDesc{Size: uint64(len(data)), Data: data}}
			}
			dev.enqueueOp(op)
		}
		if n := dev.pendingOpBytes; n >= maxPendingOpBytes {
			t.Errorf("%d MiB wait for the next Submit, want less than %d", n>>20, maxPendingOpBytes>>20)
		}
		dev.Submit()
		dev.WaitIdle()
		next := driver.GPUID(1)
		for i, f := range frames {
			bytes := 0
			for _, op := range f.Ops {
				if op.ID != next {
					t.Fatalf("frame %d writes texture %d, want %d", i, op.ID, next)
				}
				next++
				bytes += len(data)
			}
			if bytes > maxPendingOpBytes {
				t.Errorf("frame %d carries %d MiB, want at most %d", i, bytes>>20, maxPendingOpBytes>>20)
			}
		}
		if next != writes+1 {
			t.Errorf("%d of %d writes reached the backend", next-1, writes)
		}
		// The Submit at the end may join the uploads in flight.
		if most > maxUploadsInFlight+1 {
			t.Errorf("%d uploads were in flight at once, want at most %d", most, maxUploadsInFlight+1)
		}
		if n := running.Load(); n != 0 {
			t.Errorf("WaitIdle returned with %d uploads still running", n)
		}
	})
}

func TestUploadsWaitWhileSuspended(t *testing.T) {
	dev := newTestFenceDevice(2)
	sent := 0
	dev.submitFn = func(f driver.GPUFrame) { sent += len(f.Ops); f.OnComplete() }
	dev.setSuspended(true)
	data := make([]byte, maxPendingOpBytes/2)
	for range 4 {
		dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpWriteTexture, ID: 1, Data: data})
	}
	if sent != 0 || len(dev.pendingOps) != 4 {
		t.Fatalf("suspended: %d writes sent and %d kept, want 0 and 4", sent, len(dev.pendingOps))
	}
	dev.setSuspended(false)
	dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpWriteTexture, ID: 1, Data: data})
	if sent != 5 || dev.pendingOpBytes != 0 {
		t.Errorf("resumed: %d writes sent and %d bytes kept, want 5 and 0", sent, dev.pendingOpBytes)
	}
}

// TestUploadsOutliveASilentBackend checks that a backend that never reports a frame complete slows uploads down but does not stop them.
func TestUploadsOutliveASilentBackend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dev := newTestFenceDevice(2)
		sent := 0
		dev.submitFn = func(f driver.GPUFrame) { sent++ }
		data := make([]byte, maxPendingOpBytes)
		for range 5 {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpWriteTexture, ID: 1, Data: data})
		}
		if sent != 5 {
			t.Errorf("%d of 5 uploads were sent", sent)
		}
	})
}
