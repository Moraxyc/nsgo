//go:build android || nsgoandroidhost

package android

import (
	"math"
	"slices"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// Overlays over other apps (driver.SurfaceOverlay, mobile.OpenOverlay) show in windows of WindowManager's, each an NsgoView of its own that the activity's view, the first surface, hands its batches, images and events on to by the surface's ID. Go keeps an overlay from the ItemOpenSurface that opens it, attaches its tree as Java first reports the window's size, frame and environment (msgSurface), and ends it as Java reports it refused or removed. The process shares fonts, shader programs and the host channel. The engine measures and lays out text at the overlay surface's density.

// overlay is what Go keeps of an overlay the app opened or an independent
// client surface Java attached via surfaceAttach: the platform its tree attaches to.
type overlay struct {
	s *surface
	// engine is the tree's once attached, and ended set once Java reported its end or the tree closed; under s.omu.
	engine      *engine.Engine
	boundEngine atomic.Pointer[engine.Engine]
	ended       bool
	// clientScene is true for an independent NsgoView surface attached via surfaceAttach (SurfaceScene).
	clientScene bool
	// open is what opens an overlay, for reopenOverlays.
	open     *driver.SurfaceConfig
	treeID   uint32
	initSize driver.Size
	initGeom driver.Geometry
	// initEnv is the surface's last environment, which its engine starts with and msgNetwork updates.
	initEnv driver.Environment
	// view is the tree's, on the engine goroutine.
	view        treeView
	frameWanted atomic.Bool
}

// openOverlays keeps overlays opened by ItemOpenSurface and binds pending
// client-attached surfaces (SurfaceScene) to their newly created core trees,
// stripping SurfaceScene open items from the main batch sent to Java.
func (s *surface) openOverlays(b *driver.MountBatch) *driver.MountBatch {
	hasClientScene := false
	for i := range b.Items {
		it := &b.Items[i]
		if it.Kind != driver.ItemOpenSurface {
			continue
		}
		cfg := it.Surface()
		switch cfg.Kind {
		case driver.SurfaceOverlay:
			id := cfg.ID
			s.omu.Lock()
			s.overlays[id] = &overlay{s: s, open: cfg, treeID: id, view: treeView{id: id, images: map[driver.NodeID]*imageView{}}}
			s.omu.Unlock()
			// Its one view stays for its life and names no generation: open to its events until it ends.
			s.fence.attach(id, 0)
		case driver.SurfaceScene:
			hasClientScene = true
			s.omu.Lock()
			o := s.pendingScenes[cfg.Scene]
			delete(s.pendingScenes, cfg.Scene)
			var eng *engine.Engine
			if o != nil && !o.ended && s.engine != nil {
				o.treeID = cfg.ID
				o.engine = s.engine.Attach(cfg.ID, o)
				eng = o.engine
			}
			s.omu.Unlock()
			if o != nil && eng != nil {
				gen := s.fence.activeGeneration(o.view.id)
				eng.Remount(func() {
					if err := s.sendExtended(extSurfaceReset, func(w *writer) {
						w.u32(o.view.id)
						w.u64(gen)
					}); err != nil {
						logging.Errorf("android surface reset: %v", err)
					}
				})
				// Under the lock, so a change of the network that msgNetwork reports meanwhile comes after.
				s.omu.Lock()
				eng.ResizeWithEnvironment(o.initSize, o.initGeom, o.initEnv)
				s.omu.Unlock()
			}
		}
	}
	if !hasClientScene {
		return b
	}
	out := *b
	out.Items = slices.DeleteFunc(slices.Clone(b.Items), func(it driver.MountItem) bool {
		return it.Kind == driver.ItemOpenSurface && it.Surface().Kind == driver.SurfaceScene
	})
	return &out
}

// reopenOverlays asks Java again, on the engine goroutine as the first surface attaches again, to open the overlays it has not reported: it drops a batch of view changes still queued as the activity is recreated, and the overlay's opening with it, which would leave the overlay open to the app forever. Java ignores one it opened meanwhile, and Go a second end.
func (s *surface) reopenOverlays() {
	var items []driver.MountItem
	s.omu.Lock()
	for _, o := range s.overlays {
		if o.open != nil && o.engine == nil && !o.ended {
			items = append(items, driver.MountItem{Kind: driver.ItemOpenSurface, Payload: o.open})
		}
	}
	s.omu.Unlock()
	if len(items) == 0 {
		return
	}
	if err := s.mount(&s.main, &driver.MountBatch{Items: items}); err != nil {
		logging.Errorf("android overlay reopen: %v", err)
	}
}

// BeginCommit resets the shared per-commit text RPC time budget for this surface.
func (o *overlay) BeginCommit() { o.s.BeginCommit() }

// EndCommit closes the per-commit text RPC budget window and schedules recovery if needed.
func (o *overlay) EndCommit() { o.s.EndCommit() }

// Prepare implements engine.Platform with the overlay surface's text.
func (o *overlay) Prepare(t *driver.AttributedText) driver.PreparedText {
	return o.s.prepare(o.view.id, t)
}

// PreparesForSurface implements driver.SurfaceTextEngine: Java keeps prepared text and layouts by surface, and the overlay's view finds only its own.
func (o *overlay) PreparesForSurface() {}

// RequestFrame asks the runtime to answer from the overlay's clock.
func (o *overlay) RequestFrame() {
	o.frameWanted.Store(true)
	o.s.send(msgWantFrame, func(w *writer) { w.u32(o.view.id) })
}

func (o *overlay) SubmitGPU(frame driver.GPUFrame) { o.s.SubmitGPU(frame) }

func (o *overlay) SetPreferredFrameRate(rate driver.FrameRateRange) {
	o.s.setFrameRate(o.view.id, rate)
}

func (s *surface) awaitingFrame(id uint32) bool {
	if id == 0 {
		return s.frameWanted.Load()
	}
	s.omu.Lock()
	defer s.omu.Unlock()
	o := s.overlays[id]
	return o != nil && o.frameWanted.Load()
}

func (s *surface) overlayFrame(id uint32, at time.Time) {
	s.omu.Lock()
	o := s.overlays[id]
	var target *engine.Engine
	if o != nil && !o.ended {
		o.frameWanted.Store(false)
		target = o.engine
	}
	s.omu.Unlock()
	if target != nil {
		target.FrameAt(at)
	}
}

func (o *overlay) surfaceEngine() *engine.Engine {
	if eng := o.boundEngine.Load(); eng != nil {
		return eng
	}
	o.s.omu.Lock()
	eng := o.engine
	o.s.omu.Unlock()
	return eng
}

// BindEngine implements engine.EngineBinder.
func (o *overlay) BindEngine(e *engine.Engine) {
	o.boundEngine.Store(e)
}

// BarrierCapabilities implements engine.BarrierReporter.
func (o *overlay) BarrierCapabilities() engine.BarrierCapabilities {
	return engine.BarrierCapabilities{Applied: true, Presented: false}
}

// Mount implements engine.Platform: an overlay that ended takes nothing more, and the batch that destroys its window lets go of what Go kept of its tree, as a closed tree deletes none of its views.
func (o *overlay) Mount(b *driver.MountBatch) {
	_ = o.MountCommitErr(0, b)
}

// MountCommit implements engine.SequencedMounter.
func (o *overlay) MountCommit(seq uint64, b *driver.MountBatch) {
	_ = o.MountCommitErr(seq, b)
}

// MountCommitErr implements engine.SequencedFallibleMounter.
func (o *overlay) MountCommitErr(seq uint64, b *driver.MountBatch) error {
	s := o.s
	s.omu.Lock()
	ended := o.ended
	s.omu.Unlock()
	destroying := len(b.Items) == 1 && b.Items[0].Kind == driver.ItemWindow && b.Items[0].Window() != nil && b.Items[0].Window().Action == driver.WindowDestroy
	var sendErr error
	if !ended {
		sendErr = s.mount(&o.view, b)
	}
	if destroying {
		s.forget(o)
		return nil
	}
	if sendErr != nil {
		return &engine.SurfaceFault{Surface: o.view.id, Op: "mount", Err: sendErr}
	}
	if seq > 0 && !ended {
		if eng := o.surfaceEngine(); eng != nil {
			eng.MarkApplied(eng.SurfaceID(), seq)
		}
	}
	return nil
}

// forget lets go of overlay o as its tree closes, on the engine goroutine: its image loads, shader programs and native components; Java drops its views with its window.
func (s *surface) forget(o *overlay) {
	s.omu.Lock()
	o.ended = true
	if s.overlays[o.view.id] == o {
		delete(s.overlays, o.view.id)
	}
	if s.pendingScenes[o.view.id] == o {
		delete(s.pendingScenes, o.view.id)
	}
	s.omu.Unlock()
	s.fence.end(o.view.id)
	s.shown.forgetSurface(o.view.id)
	s.dropTextSurface(o.view.id)
	for id, v := range o.view.images {
		v.stop()
		delete(o.view.images, id)
	}
	for id := range o.view.shaders {
		s.drawWith(&o.view, id, nil)
	}
	s.releasePrograms()
	if cr := canvasReqs.Load(); cr != nil {
		cr.closeSurface(&s.canvasRequests, o.view.id)
	}
	s.audioFiles.closeSurface(o.view.id)
	s.soundVoices.closeSurface(o.view.id)
	s.gpuDrawBases.closeSurface(o.view.id)
	if fn, ok := andImageReleaseOwner.Get(); ok {
		fn(&o.view)
	}
	if nh := natives.Load(); nh != nil {
		nh.closeSurface(s, o.view.id)
	}
}

// attach attaches o's tree as Java first reports its window and returns its Engine, on the reader goroutine, which started the first surface's.
func (o *overlay) attach() *engine.Engine {
	s := o.s
	s.omu.Lock()
	defer s.omu.Unlock()
	if o.engine == nil && s.engine != nil {
		treeID := o.treeID
		if treeID == 0 {
			treeID = o.view.id
		}
		o.engine = s.engine.Attach(treeID, o)
	}
	return o.engine
}

// resetTreeView clears per-surface Go caches so the remounted tree sends a
// complete fresh batch to the newly attached native view.
func (s *surface) resetTreeView(v *treeView, id uint32, generation uint64) {
	for nodeID, img := range v.images {
		img.stop()
		delete(v.images, nodeID)
	}
	v.canvasPixels, v.shaderPixels, v.webs = nil, nil, nil
	v.defaultsSent = false
	v.detached.Store(false)
	if id == 0 {
		s.frameWanted.Store(false)
	}
	if err := s.sendExtended(extSurfaceReset, func(w *writer) {
		w.u32(id)
		w.u64(generation)
	}); err != nil {
		logging.Errorf("android surface reset: %v", err)
	}
}

// surfaceReport takes a msgSurface, on the reader goroutine.
func (s *surface) surfaceReport(r *reader) {
	id, op := r.u32(), r.byte()
	switch op {
	case surfaceDetach:
		generation := r.u64()
		if !s.extendedMessages.Load() {
			return
		}
		s.fence.detach(id, generation)
		s.invalidateTextSurface(id)
		if id == 0 {
			s.main.detached.Store(true)
			return
		}
		s.omu.Lock()
		o := s.overlays[id]
		s.omu.Unlock()
		if o != nil {
			o.view.detached.Store(true)
		}
		return

	case surfaceResync:
		generation := r.u64()
		if !s.extendedMessages.Load() {
			return
		}
		if !s.fence.attach(id, generation) {
			return
		}
		s.invalidateTextSurface(id)
		if id == 0 {
			if s.engine != nil {
				s.engine.Remount(func() {
					s.resetTreeView(&s.main, 0, generation)
					s.reopenOverlays()
				})
			}
			return
		}
		s.omu.Lock()
		o := s.overlays[id]
		var target *engine.Engine
		if o != nil && !o.ended {
			target = o.engine
		}
		s.omu.Unlock()
		if o != nil && target != nil {
			o.frameWanted.Store(false)
			target.Remount(func() {
				s.resetTreeView(&o.view, id, generation)
			})
		}
		return

	case surfaceAttach:
		generation := r.u64()
		if !s.extendedMessages.Load() {
			return
		}
		size, folds := readSize(r)
		g := foldGeometry(size, folds)
		env, eighth := readEnvironmentEighth(r)
		s.clipboardWriteResultCap.Store(env.ClipboardWriteResult)
		s.accessibilityCurrentCap.Store(eighth&capAccessibilityCurrent != 0)
		s.treeOrderCap.Store(env.TreeOrder)
		s.canvasTextLanguageCap.Store(eighth&capCanvasTextLanguage != 0)
		s.googleSignInCap.Store(env.SignInWithGoogle)
		env.Battery = readBattery()
		fillDeviceHints(&env)
		if id == 0 {
			if !s.fence.attach(0, generation) {
				return
			}
			s.invalidateTextSurface(0)
			s.envMu.Lock()
			s.env = env
			s.ratio.Store(math.Float32bits(env.PixelRatio))
			eng := s.engine
			s.envMu.Unlock()
			if eng != nil {
				eng.Remount(func() {
					s.resetTreeView(&s.main, 0, generation)
					s.reopenOverlays()
				})
				eng.ResizeWithEnvironment(size, g, env)
			}
			return
		}
		s.omu.Lock()
		existing := s.overlays[id]
		if existing != nil && !existing.ended {
			target := existing.engine
			s.omu.Unlock()
			if !s.fence.attach(id, generation) {
				return
			}
			s.invalidateTextSurface(id)
			if target != nil {
				s.omu.Lock()
				existing.initEnv = env
				s.omu.Unlock()
				existing.frameWanted.Store(false)
				target.Remount(func() {
					s.resetTreeView(&existing.view, id, generation)
				})
				target.ResizeWithEnvironment(size, g, env)
			} else {
				s.omu.Lock()
				existing.initSize, existing.initGeom, existing.initEnv = size, g, env
				s.omu.Unlock()
			}
			return
		}
		if !s.fence.attach(id, generation) {
			s.omu.Unlock()
			return
		}
		o := &overlay{
			s:           s,
			clientScene: true,
			initSize:    size,
			initGeom:    g,
			initEnv:     env,
			view:        treeView{id: id, images: map[driver.NodeID]*imageView{}},
		}
		s.overlays[id] = o
		s.pendingScenes[id] = o
		eng := s.engine
		s.omu.Unlock()
		if eng != nil {
			eng.Dispatch(driver.Event{Kind: driver.EventOpenScene, Count: id})
		}
		return
	}

	s.omu.Lock()
	o := s.overlays[id]
	ended := o == nil || o.ended
	isClient := o != nil && o.clientScene
	s.omu.Unlock()
	if ended {
		return
	}
	if op == surfaceEnded {
		reason := int(r.byte())
		if !isClient {
			// An overlay refused before its window reported is attached only to be ended, so its owner hears why and may open another.
			o.attach()
		}
		s.omu.Lock()
		o.ended = true
		delete(s.pendingScenes, id)
		target := o.engine
		if target == nil && s.overlays[id] == o {
			delete(s.overlays, id)
		}
		s.omu.Unlock()
		s.fence.end(id)
		s.shown.forgetSurface(id)
		s.dropTextSurface(id)
		if target != nil {
			// The tree closes as a window does, and its platform hears the destroy it then sends.
			target.Dispatch(driver.Event{Kind: driver.EventWindowEnded, Index: reason})
		}
		return
	}
	e := o.attach()
	if e == nil {
		return
	}
	if op == surfaceState {
		size := driver.Size{Width: r.points(), Height: r.points()}
		frame := driver.WindowFrame{X: r.points(), Y: r.points(), Move: true, Width: size.Width, Height: size.Height}
		env, eighth := readEnvironmentEighth(r)
		s.clipboardWriteResultCap.Store(env.ClipboardWriteResult)
		s.accessibilityCurrentCap.Store(eighth&capAccessibilityCurrent != 0)
		s.treeOrderCap.Store(env.TreeOrder)
		s.canvasTextLanguageCap.Store(eighth&capCanvasTextLanguage != 0)
		s.googleSignInCap.Store(env.SignInWithGoogle)
		fillDeviceHints(&env)
		if !isClient {
			// SetWindowFrame places an overlay, kept on the screen (Overlays.java).
			env.WindowFrame, env.CanPlaceWindows = frame, true
		}
		s.omu.Lock()
		densityChanged := o.initEnv.PixelRatio != env.PixelRatio
		o.initEnv = env
		s.omu.Unlock()
		if densityChanged {
			s.invalidateTextSurface(id)
		}
		e.ResizeWithEnvironment(size, driver.Geometry{}, env)
	}
}
