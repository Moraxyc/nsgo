//go:build darwin && !ios

package macos

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestApplyTakesBatchesANestedRunLoopQueued applies the batch a run loop
// a batch spun queued, as performClose: on a key window does with the
// batch that destroys it: Mount woke the main thread once, into the call
// already applying.
func TestApplyTakesBatchesANestedRunLoopQueued(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		s := newSurface(Options{}, false)
		root := objc.ID(apple.Class("NSView")).Send(selNew)
		defer root.Send(selRelease)
		s.views = []*view{{native: root}}
		defer func() {
			s.views = nil
			s.destroy()
		}()
		first, nested := &driver.MountBatch{}, &driver.MountBatch{}
		var applied []*driver.MountBatch
		prev := driver.Applied
		defer func() { driver.Applied = prev }()
		driver.Applied = func(b *driver.MountBatch, _ time.Duration) {
			applied = append(applied, b)
			if b == first {
				if !s.batches.Push(nested) {
					t.Fatal("the nested batch did not wake the main thread")
				}
				s.applyBatches(0, true)
			}
		}
		s.batches.Push(first)
		s.applyBatches(0, true)
		if !slices.Equal(applied, []*driver.MountBatch{first, nested}) {
			t.Fatalf("applied %d batches, want the first and the nested one", len(applied))
		}
		if s.batches.Len() != 0 || len(s.waiting) != 0 || s.reapply {
			t.Fatal("a batch queued while applying was left waiting")
		}
	})
}

// TestTickHoldsFrameWhileBatchesWait checks that tick defers FrameAt while
// batches remain in s.waiting (including batches that arrived during an
// over-budget batch) and delivers the frame once the backlog drains.
func TestTickHoldsFrameWhileBatchesWait(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		var frames atomic.Int32
		eng := engine.Start(actionEngine{}, func(cx *core.Scope) core.Node {
			cx.RequestAnimationFrame(func(time.Time) { frames.Add(1) })
			return core.View{}
		}, engine.Options{})
		defer eng.Close()
		eng.Sync()

		s := newSurface(Options{}, false)
		s.engine = eng
		root := objc.ID(apple.Class("NSView")).Send(selNew)
		defer root.Send(selRelease)
		s.views = []*view{{native: root}}
		defer func() {
			s.stopTicking()
			s.views = nil
			s.destroy()
		}()

		slow, arrived := &driver.MountBatch{}, &driver.MountBatch{}
		var applied []*driver.MountBatch
		prev := driver.Applied
		defer func() { driver.Applied = prev }()
		driver.Applied = func(b *driver.MountBatch, _ time.Duration) {
			applied = append(applied, b)
			if b == slow {
				time.Sleep(frameBatches + 2*time.Millisecond)
				s.batches.Push(arrived)
			}
		}

		// Single over-budget batch with a second batch arriving mid-apply:
		// applyBatches moves the newcomer into s.waiting and tick holds FrameAt.
		s.frameWanted.Store(true)
		s.batches.Push(slow)
		s.tick(time.Second/60, false)
		eng.Sync()

		if !slices.Equal(applied, []*driver.MountBatch{slow}) {
			t.Fatalf("first tick applied %d batches, want 1", len(applied))
		}
		if len(s.waiting) != 1 || s.waiting[0].Batch != arrived {
			t.Fatalf("after over-budget tick, waiting = %d batches, want [arrived]", len(s.waiting))
		}
		if !s.frameWanted.Load() {
			t.Fatal("over-budget tick cleared frameWanted while batches still waited")
		}
		if frames.Load() != 0 {
			t.Fatalf("over-budget tick dispatched FrameAt while batches waited: frames=%d", frames.Load())
		}
		// Backlog keeps full refresh rate even without frameWanted, with a lower
		// preferred rate, or while a slowed animation is running.
		s.frameWanted.Store(false)
		s.preferredRate = apple.CAFrameRateRange{Minimum: 24, Maximum: 30, Preferred: 30}
		if got := s.frameRateRange(); got.Preferred <= 30 {
			t.Fatalf("frameRateRange while waiting = %+v, want full display rate (> 30)", got)
		}
		s.animator.Apply([]driver.AnimationOp{
			{Kind: driver.AnimCreateValue, Node: 1},
			{Kind: driver.AnimStart, ID: 1, Animation: &driver.Animation{
				Kind: driver.AnimationTiming, Value: 1, To: 1,
				Timing: driver.TimingConfig{Duration: 10 * time.Second}, FrameRate: 30,
			}},
		})
		if rate := s.animator.FrameRate(); rate != 30 {
			t.Fatalf("animator FrameRate = %v, want 30", rate)
		}
		if pace := s.wantedPace(); pace != 0 {
			t.Fatalf("wantedPace while waiting with 30 Hz animation = %v, want 0", pace)
		}
		s.frameWanted.Store(true)

		// Next tick drains the remaining batch and delivers the deferred FrameAt.
		s.tick(time.Second/60, false)
		eng.Sync()

		if !slices.Equal(applied, []*driver.MountBatch{slow, arrived}) {
			t.Fatalf("second tick applied %d batches total, want 2", len(applied))
		}
		if len(s.waiting) != 0 {
			t.Fatalf("waiting after drain = %d, want 0", len(s.waiting))
		}
		if s.frameWanted.Load() {
			t.Fatal("frameWanted stayed set after backlog drained")
		}
		if pace := s.wantedPace(); pace != 30 {
			t.Fatalf("wantedPace after drain = %v, want 30", pace)
		}
		s.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimStop, ID: 1}})
		s.pace = s.wantedPace()
		if got := s.frameRateRange(); got.Minimum != 24 || got.Preferred != 30 {
			t.Fatalf("frameRateRange after drain = %+v, want Minimum 24 Preferred 30", got)
		}
		if frames.Load() != 1 {
			t.Fatalf("deferred FrameAt did not run after drain: frames=%d, want 1", frames.Load())
		}
	})
}

type scrollIDEngine struct {
	actionEngine
	scrollID atomic.Uint32
}

func (c *scrollIDEngine) Mount(b *driver.MountBatch) {
	for i := range b.Items {
		if b.Items[i].Kind == driver.ItemCreate && b.Items[i].View == driver.KindScroll {
			c.scrollID.Store(uint32(b.Items[i].ID))
		}
	}
}

// TestTickDispatchesScrollImmediatelyWhileFrameHeld verifies that when an
// over-budget batch causes tick to hold FrameAt, scroll events produced during
// that tick still wake the engine via Dispatch rather than waiting in
// DispatchBeforeFrame for a held frame.
func TestTickDispatchesScrollImmediatelyWhileFrameHeld(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		var frames atomic.Int32
		scrolled := make(chan core.Point, 4)
		rec := &scrollIDEngine{}
		eng := engine.Start(rec, func(cx *core.Scope) core.Node {
			cx.RequestAnimationFrame(func(time.Time) { frames.Add(1) })
			return core.Scroll{
				Style:    core.Style{Width: core.Pt(100), Height: core.Pt(100)},
				OnScroll: func(e core.ScrollEvent) { scrolled <- e.Offset },
				Children: []core.Node{core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(400)}}},
			}
		}, engine.Options{})
		defer eng.Close()
		eng.Sync()

		scrollID := driver.NodeID(rec.scrollID.Load())
		if scrollID == 0 {
			t.Fatal("scroll node ID not captured from initial mount")
		}

		s := newSurface(Options{}, false)
		s.engine = eng
		root := objc.ID(apple.Class("NSView")).Send(selNew)
		defer root.Send(selRelease)
		scroll := s.create(driver.KindScroll, scrollID)
		scroll.events = driver.EventMask(1 << driver.EventScroll)
		scroll.frame.Size = driver.Size{Width: 100, Height: 100}
		scroll.sc.content = driver.Size{Width: 100, Height: 400}
		scroll.sc.phase = scrollPhase{
			kind:     easing,
			start:    mediaTime() - 16*time.Millisecond,
			duration: time.Second,
			from:     0,
			to:       200,
		}
		s.views = make([]*view, int(scrollID)+1)
		s.views[0] = &view{native: root}
		s.views[scrollID] = scroll
		s.live = map[*view]bool{scroll: true}
		defer func() {
			s.stopTicking()
			s.live = nil
			s.delete(scroll, false)
			s.views = nil
			s.destroy()
		}()

		slow, arrived := &driver.MountBatch{}, &driver.MountBatch{}
		prev := driver.Applied
		defer func() { driver.Applied = prev }()
		driver.Applied = func(b *driver.MountBatch, _ time.Duration) {
			if b == slow {
				time.Sleep(frameBatches + 2*time.Millisecond)
				s.batches.Push(arrived)
			}
		}

		// Over-budget tick holds FrameAt while tickScrolls advances the easing scroll.
		s.frameWanted.Store(true)
		s.batches.Push(slow)
		s.tick(time.Second/60, false)

		// Do not call eng.Sync() here: OnScroll must wake the engine on its own.
		select {
		case pt := <-scrolled:
			if pt.Y <= 0 {
				t.Fatalf("OnScroll offset = %+v, want Y > 0", pt)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("OnScroll did not wake engine while FrameAt was held")
		}
		if len(s.waiting) != 1 || s.waiting[0].Batch != arrived {
			t.Fatalf("waiting after over-budget tick = %d, want [arrived]", len(s.waiting))
		}
		if frames.Load() != 0 {
			t.Fatalf("FrameAt ran while batches waited: frames=%d", frames.Load())
		}

		// Next tick drains the backlog and delivers the deferred FrameAt.
		s.tick(time.Second/60, false)
		eng.Sync()
		if len(s.waiting) != 0 {
			t.Fatalf("waiting after drain = %d, want 0", len(s.waiting))
		}
		if frames.Load() != 1 {
			t.Fatalf("deferred FrameAt did not run after drain: frames=%d, want 1", frames.Load())
		}
	})
}

// TestApplyQueuedDuringThumbDrag verifies that applyQueued applies incoming
// mount batches immediately while a scroll view is in onThumb (even when
// s.live[scroll] is true and s.pace == 0), while still deferring batches to
// the display link during animating scroll phases or other active animations
// (#4096).
func TestApplyQueuedDuringThumbDrag(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		s := newSurface(Options{Width: 200, Height: 200}, false)
		s.animator = driver.NewAnimator(func(driver.Event) {})
		root := objc.ID(apple.Class("NSView")).Send(selNew)
		defer root.Send(selRelease)

		scroll := s.create(driver.KindScroll, 1)
		scroll.frame.Size = driver.Size{Width: 200, Height: 200}
		scroll.sc.content = driver.Size{Width: 200, Height: 1000}

		other := s.create(driver.KindScroll, 2)
		other.frame.Size = driver.Size{Width: 200, Height: 200}
		other.sc.content = driver.Size{Width: 200, Height: 1000}

		// moving is on the surface, so an animation bound to it wants frames.
		moving := s.create(driver.KindView, 3)
		s.native.Send(selAddSubview, moving.native)

		s.views = []*view{{native: root}, scroll, other, moving}
		defer func() {
			s.stopTicking()
			s.live = nil
			s.delete(moving, false)
			s.delete(scroll, false)
			s.delete(other, false)
			s.views = nil
			s.destroy()
		}()

		var applied []*driver.MountBatch
		prev := driver.Applied
		defer func() { driver.Applied = prev }()
		driver.Applied = func(b *driver.MountBatch, _ time.Duration) {
			applied = append(applied, b)
		}

		// During onThumb alone, s.live[scroll] is true (so s.animating() is true
		// for display-link lifecycle and refresh rate), yet applyQueued applies
		// incoming batches immediately instead of stalling for VSync.
		scroll.sc.phase = scrollPhase{kind: onThumb}
		s.live = map[*view]bool{scroll: true}
		s.pace = 0
		if !s.animating() {
			t.Fatal("s.animating() = false while scroll is in s.live, want true")
		}
		if s.holdsBatches() {
			t.Fatal("s.holdsBatches() = true during onThumb alone, want false")
		}
		bThumb := &driver.MountBatch{}
		s.batches.Push(bThumb)
		s.applyQueued()
		if !slices.Equal(applied, []*driver.MountBatch{bThumb}) {
			t.Fatalf("applyQueued during onThumb applied %d batches, want [bThumb]", len(applied))
		}
		if s.batches.Len() != 0 || len(s.waiting) != 0 {
			t.Fatalf("batches left queued after onThumb applyQueued: batches=%d waiting=%d", s.batches.Len(), len(s.waiting))
		}

		// Real animating scroll phases still defer batches until the next tick.
		for _, tc := range []struct {
			name  string
			phase scrollPhase
		}{
			{"wheeling", scrollPhase{kind: wheeling, last: mediaTime()}},
			{"inMomentum", scrollPhase{kind: inMomentum}},
			{"bouncing", scrollPhase{kind: bouncing, start: mediaTime(), velocity: 1}},
			{"easing", scrollPhase{kind: easing, start: mediaTime(), duration: time.Second, to: 100}},
		} {
			applied = nil
			scroll.sc.phase = tc.phase
			s.live = map[*view]bool{scroll: true}
			s.pace = 0
			b := &driver.MountBatch{}
			s.batches.Push(b)
			s.applyQueued()
			if len(applied) != 0 {
				t.Fatalf("%s: applyQueued applied %d batches immediately, want deferred", tc.name, len(applied))
			}
			if s.batches.Len() != 1 {
				t.Fatalf("%s: queued batches = %d, want 1", tc.name, s.batches.Len())
			}
			s.tick(time.Second/60, false)
			if !slices.Equal(applied, []*driver.MountBatch{b}) {
				t.Fatalf("%s: tick applied %d batches, want [b]", tc.name, len(applied))
			}
		}

		// If another scroll view is animating alongside an onThumb drag, batches
		// still defer so the animating scroll does not drop frames.
		applied = nil
		scroll.sc.phase = scrollPhase{kind: onThumb}
		other.sc.phase = scrollPhase{kind: easing, start: mediaTime(), duration: time.Second, to: 100}
		s.live = map[*view]bool{scroll: true, other: true}
		s.pace = 0
		if !s.holdsBatches() {
			t.Fatal("s.holdsBatches() = false while another scroll eases, want true")
		}
		bConcurrent := &driver.MountBatch{}
		s.batches.Push(bConcurrent)
		s.applyQueued()
		if len(applied) != 0 {
			t.Fatalf("applyQueued with concurrent easing scroll applied %d batches immediately, want deferred", len(applied))
		}
		s.tick(time.Second/60, false)
		if !slices.Equal(applied, []*driver.MountBatch{bConcurrent}) {
			t.Fatalf("tick with concurrent easing scroll applied %d batches, want [bConcurrent]", len(applied))
		}

		// An active animation-graph animation of a visible view alongside onThumb
		// still holds batches when the clock runs at full rate (s.pace == 0); one
		// that moves no visible view wants no frames and holds none.
		applied = nil
		scroll.sc.phase = scrollPhase{kind: onThumb}
		s.live = map[*view]bool{scroll: true}
		s.pace = 0
		s.animator.Apply([]driver.AnimationOp{
			{Kind: driver.AnimCreateValue, Node: 1},
			{Kind: driver.AnimStart, ID: 1, Animation: &driver.Animation{
				Kind: driver.AnimationTiming, Value: 1, To: 1,
				Timing: driver.TimingConfig{Duration: 10 * time.Second},
			}},
		})
		if s.holdsBatches() {
			t.Fatal("s.holdsBatches() = true while the animator moves no view, want false")
		}
		s.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimBind, View: moving.id, Prop: driver.PropOpacity, Node: 1}})
		if !s.holdsBatches() {
			t.Fatal("s.holdsBatches() = false while the animator moves a visible view, want true")
		}
		bAnim := &driver.MountBatch{}
		s.batches.Push(bAnim)
		s.applyQueued()
		if len(applied) != 0 {
			t.Fatalf("applyQueued with running animator applied %d batches immediately, want deferred", len(applied))
		}
		s.tick(time.Second/60, false)
		if !slices.Equal(applied, []*driver.MountBatch{bAnim}) {
			t.Fatalf("tick with running animator applied %d batches, want [bAnim]", len(applied))
		}
		s.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimStop, ID: 1}})
	})
}

// TestSurfaceCommitLifecycle verifies that macOS's surface implements
// BeginCommit/EndCommit so engine commits run inside a drained autorelease pool.
func TestSurfaceCommitLifecycle(t *testing.T) {
	type commitLifecycle interface {
		BeginCommit()
		EndCommit()
	}
	s := &surface{}
	var _ commitLifecycle = s
	s.BeginCommit()
	s.BeginCommit()
	s.EndCommit()
	s.EndCommit()
}

type spyImageView struct {
	bounds        apple.CGSize
	layoutCalls   int
	startCalls    int
	boundsAtStart []apple.CGSize
}

func (iv *spyImageView) Configure(*driver.ImageConfig) {}
func (iv *spyImageView) SetStyle(*driver.ViewStyle)    {}
func (iv *spyImageView) Layout(size apple.CGSize) {
	iv.bounds = size
	iv.layoutCalls++
}
func (iv *spyImageView) SetScreenSpace(uintptr) {}
func (iv *spyImageView) Start(float64) {
	iv.startCalls++
	iv.boundsAtStart = append(iv.boundsAtStart, iv.bounds)
}
func (iv *spyImageView) HitTest(driver.Point) (bool, bool) { return false, false }
func (iv *spyImageView) Close()                            {}

// TestStartImagesRunsAfterStepMotions verifies that surface.apply runs
// stepMotions before startImages so image views placed by a layout animation
// already have their placed bounds when Start runs.
func TestStartImagesRunsAfterStepMotions(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		s := newSurface(Options{}, false)
		s.env.PixelRatio = 2

		root := objc.ID(apple.Class("NSView")).Send(selNew)
		child := objc.ID(apple.Class("NSView")).Send(selNew)
		root.Send(selAddSubview, child)

		spy := &spyImageView{}
		vRoot := &view{surface: s, id: 1, native: root, content: root}
		vImg := &view{surface: s, id: 2, native: child, content: child, kind: driver.KindImage, image: spy, framed: true, frame: driver.Bounds{Size: driver.Size{Width: 10, Height: 10}}}
		s.views = []*view{nil, vRoot, vImg}
		s.root = 1
		s.native.Send(selAddSubview, root)
		defer func() {
			s.stopTicking()
			s.views = nil
			root.Send(selRemoveFromSuperview)
			child.Send(selRemoveFromSuperview)
			child.Send(selRelease)
			root.Send(selRelease)
			s.destroy()
		}()

		// Apply a batch with a layout animation updating vImg's frame and image.
		// setFrame queues a motion instead of placing immediately; stepMotions
		// must place vImg before startImages invokes Start.
		batch := &driver.MountBatch{
			Root: 1,
			Items: []driver.MountItem{
				{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: 48, Height: 48}}, Payload: &driver.LayoutTransition{Duration: 200 * time.Millisecond}},
				{Kind: driver.ItemImage, ID: 2, Payload: &driver.ImageConfig{Source: driver.ImageSource{Data: []byte{1, 2, 3}}}},
			},
		}
		s.apply(batch)

		if spy.layoutCalls == 0 {
			t.Fatal("stepMotions did not call image.Layout during animated batch")
		}
		if spy.startCalls == 0 {
			t.Fatal("startImages did not call image.Start during animated batch")
		}
		if got := spy.boundsAtStart[0]; got.Width <= 0 || got.Height <= 0 {
			t.Fatalf("image.Start ran before stepMotions placed bounds: boundsAtStart=%+v", spy.boundsAtStart)
		}
	})
}
