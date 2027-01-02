//go:build android || nsgoandroidhost

package android

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// TestRefusedOverlayEnds opens overlays Java refuses before their windows report anything, as without the permission: each hears events until it ends, once and with its reason, and the app may open the next.
func TestRefusedOverlayEnds(t *testing.T) {
	rt := newFakeJavaTextRuntime()
	s := newTestAndroidSurface(rt, true)
	defer s.textRPC.close()
	var scope *core.Scope
	eng := engine.Start(s, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, engine.Options{
		Size:        driver.Size{Width: 360, Height: 640},
		Environment: driver.Environment{OS: driver.OSAndroid, PixelRatio: 2},
	})
	s.engine = eng
	t.Cleanup(eng.Close)
	if err := eng.WaitApplied(t.Context(), 0); err != nil {
		t.Fatal(err)
	}

	ends := make(chan core.OverlayEnd, 4)
	for _, reason := range []core.OverlayEnd{core.OverlayEndDenied, core.OverlayEndFailed} {
		opened := make(chan *core.Window, 1)
		scope.Post(func() {
			opened <- scope.OpenOverlay(core.OverlayOptions{OnEnd: func(e core.OverlayEnd) { ends <- e }},
				func(*core.Scope) core.Node { return core.View{} })
		})
		if <-opened == nil {
			t.Fatalf("the overlay to end with %v does not open", reason)
		}
		var id uint32
		for deadline := time.Now().Add(5 * time.Second); id == 0; time.Sleep(time.Millisecond) {
			s.omu.Lock()
			for k := range s.overlays {
				id = k
			}
			s.omu.Unlock()
			if time.Now().After(deadline) {
				t.Fatal("the overlay never reached the platform")
			}
		}
		var w writer
		w.u32(id)
		w.byte(surfaceEnded)
		w.byte(byte(reason))
		// Its events reach its tree until it ends: its view names no generation, which only an attached view has.
		if !s.fence.permits(id, 7, 0) {
			t.Fatal("the open overlay's events are dropped")
		}
		// Java's second report of an overlay that ended says nothing new.
		for range 2 {
			s.surfaceReport(&reader{buf: w.buf})
		}
		select {
		case got := <-ends:
			if got != reason {
				t.Fatalf("ended with %v, want %v", got, reason)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("OnEnd never heard %v", reason)
		}
		if s.fence.permits(id, 7, 0) {
			t.Fatal("the overlay that ended still hears events")
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			s.omu.Lock()
			left := len(s.overlays)
			s.omu.Unlock()
			if left == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("Go keeps the overlay that ended")
			}
		}
	}
	if len(ends) != 0 {
		t.Fatalf("OnEnd ran again with %v", <-ends)
	}
}

// TestOverlayPreparesItsOwnText mounts text in an overlay: Java keeps prepared text and layouts by surface, so a layout of the first surface's does not show in the overlay's view.
func TestOverlayPreparesItsOwnText(t *testing.T) {
	s := newTestAndroidSurface(newFakeJavaTextRuntime(), true)
	defer s.textRPC.close()
	var scope *core.Scope
	env := driver.Environment{OS: driver.OSAndroid, PixelRatio: 2}
	eng := engine.Start(s, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, engine.Options{Size: driver.Size{Width: 360, Height: 640}, Environment: env})
	s.engine = eng
	t.Cleanup(eng.Close)
	if err := eng.WaitApplied(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	scope.Post(func() {
		scope.OpenOverlay(core.OverlayOptions{Width: 200, Height: 100}, func(*core.Scope) core.Node {
			return core.Text{Content: "overlay text"}
		})
	})
	wait := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	var o *overlay
	wait("the overlay never reached the platform", func() bool {
		s.omu.Lock()
		defer s.omu.Unlock()
		for _, v := range s.overlays {
			o = v
		}
		return o != nil
	})
	o.attach().ResizeWithEnvironment(driver.Size{Width: 200, Height: 100}, driver.Geometry{}, env)
	wait("the overlay's surface never prepared its text", func() bool {
		s.textCache.mu.Lock()
		defer s.textCache.mu.Unlock()
		own := s.textCache.surfaces[o.view.id]
		return own != nil && len(own.entries) > 0
	})
}

// TestOverlayOpensAfterActivityRecreated attaches the first surface again before Java reported an overlay, whose opening Java may have dropped with the old activity's queued view changes: Go opens it again, until Java reports it.
func TestOverlayOpensAfterActivityRecreated(t *testing.T) {
	rt := newFakeJavaTextRuntime()
	opens := make(chan uint32, 8)
	var s *surface
	s = newSurface(nil, folderTestPipe{write: func(p []byte) (int, error) {
		if len(p) > 5 && p[0] == msgBatch {
			r := reader{buf: p[5:]}
			r.u32()
			// A batch without a root holds no view changes, so Java never drops it.
			root, _ := r.u32(), r.byte()
			// A view's first batch since a reset carries its default style and props.
			if r.byte() != 0 {
				for range 2 {
					n := r.u32()
					r.buf = r.buf[n:]
				}
			}
			if root == 0 && r.u32() > 0 && driver.ItemKind(r.byte()) == driver.ItemOpenSurface {
				r.u32()
				opens <- r.u32()
			}
		}
		return len(p), rt.handleFrame(s, p)
	}})
	env := driver.Environment{OS: driver.OSAndroid, PixelRatio: 2}
	s.env = env
	s.extendedMessages.Store(true)
	s.textRPC = newTextRPC(func(payload []byte, deadline time.Time) error {
		return s.sendRawBefore(msgTextRequest, deadline, payload)
	})
	defer s.textRPC.close()
	var scope *core.Scope
	eng := engine.Start(s, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, engine.Options{Size: driver.Size{Width: 360, Height: 640}, Environment: env})
	s.engine = eng
	t.Cleanup(eng.Close)
	if err := eng.WaitApplied(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	opened := make(chan *core.Window, 1)
	scope.Post(func() {
		opened <- scope.OpenOverlay(core.OverlayOptions{Width: 200, Height: 100}, func(*core.Scope) core.Node { return core.View{} })
	})
	<-opened
	var o *overlay
	for deadline := time.Now().Add(5 * time.Second); o == nil; time.Sleep(time.Millisecond) {
		s.omu.Lock()
		for _, v := range s.overlays {
			o = v
		}
		s.omu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("the overlay never reached the platform")
		}
	}
	// What the engine sent so far is not the reopening.
	if err := eng.SyncContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	for len(opens) > 0 {
		<-opens
	}
	resync := func(generation uint64) {
		var w writer
		w.u32(0)
		w.byte(surfaceResync)
		w.u64(generation)
		s.surfaceReport(&reader{buf: w.buf})
	}
	resync(1)
	select {
	case id := <-opens:
		if id != o.view.id {
			t.Fatalf("opened surface %d again, want %d", id, o.view.id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the overlay Java never reported is not opened again")
	}
	o.attach()
	resync(2)
	if err := eng.SyncContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(opens) != 0 {
		t.Fatal("an overlay Java reported is opened again")
	}
}
