//go:build windows

package windows

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/engine"
)

// runThread owns a Run call started on a locked OS thread of its own. Its
// cleanup guarantees that thread exits before the test returns (or stops the
// test run if it never does), so no two UI threads can touch package state
// (windows, mainGfx) at once.
type runThread struct {
	t      testing.TB
	tid    atomic.Uintptr
	hwnd   atomic.Uintptr
	done   chan struct{}
	mu     sync.Mutex
	closer func()
	closed sync.Once
}

func startRunThread(t testing.TB, app engine.App, opts Options) *runThread {
	t.Helper()
	rt := &runThread{t: t, done: make(chan struct{})}
	go func() {
		runtime.LockOSThread()
		defer close(rt.done)
		tid, _, _ := getCurrentThreadID.Call()
		rt.tid.Store(tid)
		Run(app, opts)
	}()
	t.Cleanup(func() { rt.Close() })
	return rt
}

func (rt *runThread) setHWND(hwnd uintptr) {
	rt.hwnd.Store(hwnd)
}

func (rt *runThread) setCloser(fn func()) {
	rt.mu.Lock()
	rt.closer = fn
	rt.mu.Unlock()
}

func (rt *runThread) Close() {
	rt.t.Helper()
	rt.closed.Do(func() {
		select {
		case <-rt.done:
			return
		default:
		}
		rt.mu.Lock()
		closer := rt.closer
		rt.mu.Unlock()
		hwnd := rt.hwnd.Load()

		var requestStop func()
		grace := 10 * time.Second
		switch {
		case closer != nil:
			requestStop = closer
		case hwnd != 0:
			requestStop = func() { postMessageW.Call(hwnd, wmClose, 0, 0) }
		default:
			grace = 0
		}
		escalate := func() {
			if h := rt.hwnd.Load(); h != 0 {
				postMessageW.Call(h, wmClose, 0, 0)
			}
			if tid := rt.tid.Load(); tid != 0 {
				postThreadMessageW.Call(tid, wmQuit, 0, 0)
			}
		}
		stopUIThread(rt.t, "the window's thread", rt.done, requestStop, escalate, grace, uiThreadStopTimeout)
	})
}
