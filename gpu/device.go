package gpu

import (
	"cmp"
	"fmt"
	"image"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/colorspace"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

var (
	fallbackIDGen      atomic.Uint64
	readbackIDGen      atomic.Uint64
	textureSourceIDGen atomic.Uint64
)

type pendingTextureSource struct {
	id         driver.GPUID
	cx         *core.Scope
	desc       TextureDesc
	src        core.ImageSource
	done       func(*Texture, error)
	restoreTex *Texture
}

// Device owns persistent GPU resources and submits recorded command buffers for one mounted gpu.View, or a standalone SoftwareRenderer or HardwareRenderer.
//
// Its methods are called on the engine goroutine, or the renderer's goroutine, except Generation, Epoch, IsLost and IsSuspended, which any goroutine may call, as may the Wake of the Waker that Waker returns. The same holds for the resources it creates: creating, writing, recording and closing them belong to that goroutine, while each handle type's doc lists the methods any goroutine may call concurrently with Close and with a device loss or restore, such as ID, Valid, Epoch, Closed and OnClose.
//
// Readbacks and decoded texture sources reach a view on the engine goroutine. On a standalone renderer, call the renderer's WaitIdle to receive results on the calling goroutine. The default, non-pipelined SoftwareRenderer delivers them inline, as do validation errors on every device.
type Device struct {
	surf       *core.GPUSurface
	submitFn   func(driver.GPUFrame)
	scope      *core.Scope
	generation uint32
	lost       atomic.Bool
	suspended  atomic.Bool

	retainResources bool
	cache           *PipelineCache

	limits            Limits
	features          Features
	adapter           AdapterInfo
	compressedFormats []TextureFormat
	formatUsages      map[driver.GPUTextureFormat]driver.GPUFormatUsage // the extended formats
	surfaceFormat     TextureFormat
	surfaceColorSpace ColorSpace
	sdrWhiteScale     float32
	// surfaceSamples is the swapchain's sample count, 1 or 4 once View or a renderer sets it (0, in a device a test builds directly, leaves swapchain passes unchecked), and surfaceDepth its depth format, empty when it has none.
	surfaceSamples int
	surfaceDepth   TextureFormat
	width, height  int
	framesInFlight int
	directMapped   bool

	passSizes passSizes

	frameIndex       uint64
	inFrame          bool
	activeFrameIndex uint64
	activeFrameSlot  int
	activeFence      *FrameFence
	slotFences       []*FrameFence

	fenceMu sync.Mutex
	fences  map[uint64]*FrameFence

	ringBuffers      map[*RingBuffer]struct{}
	ringBufScratch   []*RingBuffer
	opMu             sync.Mutex
	pendingOps       []driver.GPUResourceOp
	pendingOpBytes   int           // how many bytes of data pendingOps holds
	uploads          []*FrameFence // frames flushUploads sent that may still be in flight, oldest first; guarded by fenceMu
	readbacks        map[uint64]func(rgba []byte, err error)
	textureSources   map[uint64]pendingTextureSource
	lastPassTimings  []PassTiming
	timestampQueries map[driver.GPUID]*TimestampQuery

	// Retained resource lists for opt-in automatic recreation after device loss. retainedMu guards every retained list, ringBuffers, and ephemeralResources so a frame that creates and closes resources cannot race a restore or invalidation walking them.
	retainedMu               sync.Mutex
	retainedBuffers          []*Buffer
	retainedTextures         []*Texture
	retainedSamplers         []*Sampler
	retainedLayouts          []*BindGroupLayout
	retainedBindGroups       []*BindGroup
	retainedPipelines        []*Pipeline
	retainedComputePipelines []*ComputePipeline
	ephemeralResources       map[lostDetacher]struct{}

	// asyncPipelines tracks in-flight CreatePipelineAsync handles so Device.invalidate always unblocks their Done() channels and callbacks promptly.
	asyncMu        sync.Mutex
	asyncPipelines map[*Pipeline]struct{}

	// onError receives the validation errors found while recording, such as a pipeline refused by SetPipeline: ViewProps.OnError for a view, LastError for a SoftwareRenderer. reportedMismatches holds the pipeline mismatches and refused copies already reported, so a mistake repeated every frame is reported once.
	onError            func(Error)
	reportedMismatches map[pipelineMismatch]struct{}

	// waker schedules a demand-driven frame on the owning gpu.View from any
	// goroutine (Device.Waker). Nil on standalone renderers.
	waker *Waker

	// presentMode is the mode presenting frames use, which the features support; presentAsk is the mode SetPresentMode asked for, held by the owning gpu.View so a restored device presents as its predecessor was asked to, or by the device itself without a view.
	presentMode PresentMode
	presentAsk  *PresentMode
}

// pipelineMismatch is a pipeline SetPipeline refused, or 0 for a copy an encoder refused, and why, the key that reports each refusal once.
type pipelineMismatch struct {
	pipeline driver.GPUID
	detail   string
}

// pipelineRefusal is a SetPipeline or copy an encoder refused, reported when its command buffer is submitted.
type pipelineRefusal struct {
	pipelineMismatch
	label     string
	passIndex int
}

// reportRefusals delivers each refusal not reported before as an ErrInvalidDescriptor error, numbering passes from passOffset as the submitted frame does. In non-release builds without an OnError callback, each refusal is logged once as a warning.
func (d *Device) reportRefusals(refusals []pipelineRefusal, passOffset int) {
	if d.onError == nil && !logUnhandledRefusals {
		return
	}
	for _, r := range refusals {
		if _, ok := d.reportedMismatches[r.pipelineMismatch]; ok {
			continue
		}
		if d.reportedMismatches == nil {
			d.reportedMismatches = map[pipelineMismatch]struct{}{}
		}
		d.reportedMismatches[r.pipelineMismatch] = struct{}{}
		name := "pipeline"
		if r.label != "" {
			name = fmt.Sprintf("pipeline %q", r.label)
		}
		msg := r.detail
		if r.pipeline != 0 {
			msg = fmt.Sprintf("render pass %d: %s does not fit the pass's attachments, so its draws are skipped: %s", passOffset+r.passIndex, name, r.detail)
		}
		if d.onError != nil {
			d.onError(Error{Code: ErrInvalidDescriptor, Message: msg})
		} else {
			logRefusal(msg)
		}
	}
}

func newDevice(surf *core.GPUSurface, scope *core.Scope, gen uint32, w, h int, fmt TextureFormat, colorSpace ColorSpace, framesInFlight int, lim Limits, feat Features, compressed []TextureFormat, adapter AdapterInfo) *Device {
	if fmt == FormatUndefined {
		fmt = FormatRGBA8Unorm
	}
	if colorSpace == ColorSpaceDefault {
		colorSpace = ColorSpaceSRGB
	}
	if len(compressed) == 0 {
		compressed = compressedFormatsFromFeatures(feat)
	} else {
		compressed = slices.Clone(compressed)
	}
	n := driver.NormalizeFramesInFlight(framesInFlight)
	return &Device{
		framesInFlight:     n,
		slotFences:         make([]*FrameFence, n),
		fences:             map[uint64]*FrameFence{},
		ringBuffers:        map[*RingBuffer]struct{}{},
		ephemeralResources: map[lostDetacher]struct{}{},
		surf:               surf,
		scope:              scope,
		generation:         gen,
		limits:             lim,
		features:           feat,
		adapter:            adapter,
		compressedFormats:  compressed,
		surfaceFormat:      fmt,
		surfaceColorSpace:  colorSpace,
		sdrWhiteScale:      1,
		width:              w,
		height:             h,
		readbacks:          map[uint64]func([]byte, error){},
		textureSources:     map[uint64]pendingTextureSource{},
		timestampQueries:   map[driver.GPUID]*TimestampQuery{},
		asyncPipelines:     map[*Pipeline]struct{}{},
	}
}

func (d *Device) nextID() driver.GPUID {
	if d.surf != nil {
		return driver.GPUID(d.surf.NextID())
	}
	return driver.GPUID(fallbackIDGen.Add(1))
}

func (d *Device) alive() bool {
	if d == nil || d.lost.Load() {
		return false
	}
	if d.surf != nil && d.surf.Disposed() {
		return false
	}
	return true
}

func (d *Device) setSuspended(v bool) {
	if d == nil {
		return
	}
	d.suspended.Store(v)
	if v {
		d.signalAllFences(true)
	}
}

func (d *Device) signalAllFences(clearSlots bool) {
	if d == nil {
		return
	}
	d.fenceMu.Lock()
	active := d.activeFence
	pendingFences := make([]*FrameFence, 0, len(d.fences)+len(d.slotFences)+1)
	if active != nil {
		pendingFences = append(pendingFences, active)
	}
	for id, f := range d.fences {
		delete(d.fences, id)
		pendingFences = append(pendingFences, f)
	}
	for i, f := range d.slotFences {
		if f != nil {
			pendingFences = append(pendingFences, f)
			if clearSlots {
				d.slotFences[i] = nil
			}
		}
	}
	d.fenceMu.Unlock()
	for _, f := range pendingFences {
		f.signal()
	}
}

func (d *Device) invalidate(reason DeviceLostReason, msg string) {
	if d == nil || !d.lost.CompareAndSwap(false, true) {
		return
	}
	d.opMu.Lock()
	d.takeOpsLocked()
	d.lastPassTimings = nil
	tqs := d.timestampQueries
	d.timestampQueries = nil
	rbs := d.readbacks
	d.readbacks = nil
	tss := d.textureSources
	d.textureSources = nil
	d.opMu.Unlock()

	d.reportedMismatches = nil
	d.inFrame = false
	d.signalAllFences(true)
	d.fenceMu.Lock()
	d.activeFence = nil
	d.fenceMu.Unlock()
	err := Error{Code: ErrDeviceLost, Message: msg}
	d.asyncMu.Lock()
	var pendingAsync []*Pipeline
	for p := range d.asyncPipelines {
		pendingAsync = append(pendingAsync, p)
	}
	clear(d.asyncPipelines)
	d.asyncMu.Unlock()
	for _, p := range pendingAsync {
		p.finishAsync(nil, err)
	}
	for _, q := range tqs {
		q.detachOnLost()
	}

	// Detach every non-retained / non-restorable handle from the lost device and
	// remove its cleanup from its creating scope so dead devices and backing
	// buffers do not accumulate across device-loss cycles (#4024).
	d.retainedMu.Lock()
	ephemeral := d.ephemeralResources
	d.ephemeralResources = nil

	var deadRingBuffers []*RingBuffer
	for rb := range d.ringBuffers {
		if rb == nil || rb.closed.Load() || !rb.retained {
			delete(d.ringBuffers, rb)
			if rb != nil && !rb.closed.Load() {
				deadRingBuffers = append(deadRingBuffers, rb)
			}
		}
	}

	var deadPipelines []*Pipeline
	keptPipes := d.retainedPipelines[:0]
	for _, p := range d.retainedPipelines {
		if p == nil || p.closed.Load() || !p.retained || !p.ready.Load() {
			if p != nil {
				p.retainedIdx = -1
				if !p.closed.Load() {
					deadPipelines = append(deadPipelines, p)
				}
			}
			continue
		}
		p.retainedIdx = len(keptPipes)
		keptPipes = append(keptPipes, p)
	}
	clear(d.retainedPipelines[len(keptPipes):])
	d.retainedPipelines = keptPipes

	neededLayouts := map[*BindGroupLayout]bool{}
	for _, p := range d.retainedPipelines {
		for _, l := range p.desc.Layouts {
			if l != nil && !l.closed.Load() {
				neededLayouts[l] = true
			}
		}
	}
	for _, cp := range d.retainedComputePipelines {
		if cp == nil || cp.closed.Load() || !cp.retained {
			continue
		}
		for _, l := range cp.desc.Layouts {
			if l != nil && !l.closed.Load() {
				neededLayouts[l] = true
			}
		}
	}

	canKeepBG := func(bg *BindGroup) bool {
		if bg == nil || bg.closed.Load() {
			return false
		}
		if bg.layout != nil && bg.layout.closed.Load() {
			return false
		}
		if len(bg.entries) == 0 {
			return bg.retained
		}
		hasBound := false
		for _, e := range bg.entries {
			if e.Buffer != nil {
				hasBound = true
				if e.Buffer.closed.Load() || !e.Buffer.retained {
					return false
				}
			}
			if e.Texture != nil {
				hasBound = true
				if e.Texture.closed.Load() || !e.Texture.retained {
					return false
				}
			}
			if e.Sampler != nil {
				hasBound = true
				if e.Sampler.closed.Load() || !e.Sampler.retained {
					return false
				}
			}
			if e.TLAS != nil {
				return false
			}
		}
		return hasBound || bg.retained
	}

	var deadBindGroups []*BindGroup
	keptBGs := d.retainedBindGroups[:0]
	for _, bg := range d.retainedBindGroups {
		if !canKeepBG(bg) {
			if bg != nil {
				bg.retainedIdx = -1
				if !bg.closed.Load() {
					deadBindGroups = append(deadBindGroups, bg)
				}
			}
			continue
		}
		if bg.layout != nil && !bg.layout.closed.Load() {
			neededLayouts[bg.layout] = true
		}
		bg.retainedIdx = len(keptBGs)
		keptBGs = append(keptBGs, bg)
	}
	clear(d.retainedBindGroups[len(keptBGs):])
	d.retainedBindGroups = keptBGs

	var deadLayouts []*BindGroupLayout
	keptLayouts := d.retainedLayouts[:0]
	for _, l := range d.retainedLayouts {
		if l == nil || l.closed.Load() || (!l.retained && !neededLayouts[l]) {
			if l != nil {
				l.retainedIdx = -1
				if !l.closed.Load() {
					deadLayouts = append(deadLayouts, l)
				}
			}
			continue
		}
		l.retainedIdx = len(keptLayouts)
		keptLayouts = append(keptLayouts, l)
	}
	clear(d.retainedLayouts[len(keptLayouts):])
	d.retainedLayouts = keptLayouts
	d.retainedMu.Unlock()

	for res := range ephemeral {
		res.detachOnLost()
	}
	for _, rb := range deadRingBuffers {
		rb.detachOnLost()
	}
	for _, p := range deadPipelines {
		p.detachOnLost()
	}
	for _, bg := range deadBindGroups {
		bg.detachOnLost()
	}
	for _, l := range deadLayouts {
		l.detachOnLost()
	}

	for _, fn := range rbs {
		if fn != nil {
			fn(nil, err)
		}
	}
	for _, req := range tss {
		if req.done != nil {
			req.done(nil, err)
		}
	}
}

func (d *Device) trackAsyncPipeline(p *Pipeline) {
	if d == nil || p == nil {
		return
	}
	d.asyncMu.Lock()
	if d.asyncPipelines == nil {
		d.asyncPipelines = map[*Pipeline]struct{}{}
	}
	d.asyncPipelines[p] = struct{}{}
	d.asyncMu.Unlock()
}

func (d *Device) untrackAsyncPipeline(p *Pipeline) {
	if d == nil || p == nil {
		return
	}
	d.asyncMu.Lock()
	delete(d.asyncPipelines, p)
	d.asyncMu.Unlock()
}

func (d *Device) completePassTimings(raw []driver.GPUPassTiming) []PassTiming {
	if d == nil {
		return nil
	}
	if len(raw) == 0 {
		d.opMu.Lock()
		d.lastPassTimings = nil
		d.opMu.Unlock()
		return nil
	}
	out := make([]PassTiming, len(raw))
	for i, rt := range raw {
		pt := PassTiming{
			Label:     rt.Label,
			PassIndex: rt.PassIndex,
			Duration:  rt.Duration,
		}
		out[i] = pt
		if rt.QueryID != 0 {
			d.opMu.Lock()
			q := d.timestampQueries[rt.QueryID]
			d.opMu.Unlock()
			if q != nil {
				q.appendTiming(pt)
			}
		}
	}
	d.opMu.Lock()
	if !d.lost.Load() {
		d.lastPassTimings = out
	}
	d.opMu.Unlock()
	return slices.Clone(out)
}

func (d *Device) registerFence(f *FrameFence) {
	if d == nil || f == nil {
		return
	}
	d.fenceMu.Lock()
	d.fences[f.id] = f
	if f.slot >= 0 && f.slot < len(d.slotFences) {
		d.slotFences[f.slot] = f
	}
	d.fenceMu.Unlock()
}

func (d *Device) setSlotFence(slot int, f *FrameFence) {
	if d == nil {
		return
	}
	d.fenceMu.Lock()
	if slot >= 0 && slot < len(d.slotFences) {
		d.slotFences[slot] = f
	}
	d.fenceMu.Unlock()
}

func (d *Device) completeFence(id uint64) {
	if d == nil || id == 0 {
		return
	}
	d.fenceMu.Lock()
	f := d.fences[id]
	delete(d.fences, id)
	d.fenceMu.Unlock()
	if f != nil {
		f.signal()
	}
}

func (d *Device) forEachRingBuffer(fn func(*RingBuffer)) {
	d.retainedMu.Lock()
	n := len(d.ringBuffers)
	if n == 0 {
		d.retainedMu.Unlock()
		return
	}
	scratch := d.ringBufScratch[:0]
	if cap(scratch) < n {
		scratch = make([]*RingBuffer, 0, n)
	}
	for rb := range d.ringBuffers {
		scratch = append(scratch, rb)
	}
	d.retainedMu.Unlock()
	for _, rb := range scratch {
		fn(rb)
	}
	clear(scratch)
	d.ringBufScratch = scratch[:0]
}

func (d *Device) hasDirtyRingBuffers(slot int) bool {
	d.retainedMu.Lock()
	defer d.retainedMu.Unlock()
	for rb := range d.ringBuffers {
		if rb.isDirty(slot) {
			return true
		}
	}
	return false
}

func (d *Device) flushRingBuffers(slot int) {
	d.forEachRingBuffer(func(rb *RingBuffer) {
		rb.flushSlot(slot)
	})
}

func (d *Device) completeReadback(id uint64, pixels []byte, errMsg string) {
	if d == nil {
		return
	}
	d.opMu.Lock()
	fn, ok := d.readbacks[id]
	if ok {
		delete(d.readbacks, id)
	}
	d.opMu.Unlock()
	if !ok || fn == nil {
		return
	}
	if errMsg != "" {
		fn(nil, Error{Code: ErrFailed, Message: errMsg})
		return
	}
	fn(pixels, nil)
}

func (d *Device) completeTextureSource(ev *driver.GPUEvent) {
	if d == nil || ev == nil || ev.RequestID == 0 {
		return
	}
	d.opMu.Lock()
	req, ok := d.textureSources[ev.RequestID]
	if ok {
		delete(d.textureSources, ev.RequestID)
	}
	d.opMu.Unlock()
	if !ok {
		return
	}
	if req.restoreTex != nil {
		tex := req.restoreTex
		if ev.ErrorCode != 0 || ev.ImageError != "" || ev.Message != "" {
			if tex.dev.Load() == d && tex.epoch.Load() == d.generation {
				tex.restorePending = false
			}
			return
		}
		if !d.alive() {
			return
		}
		if tex.closed.Load() || tex.dev.Load() != d || tex.epoch.Load() != d.generation || tex.id.Load() != req.id {
			if tex.closed.Load() {
				d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyTexture, ID: req.id})
				d.flushOpsOnly()
			}
			return
		}
		tex.restorePending = false
		tex.desc.Dimension = Dim2D
		tex.desc.Width = uint32(max(ev.Width, 1))
		tex.desc.Height = uint32(max(ev.Height, 1))
		tex.desc.Layers = 1
		tex.desc.SampleCount = 1
		tex.desc.MipLevels = max(ev.MipLevels, 1)
		if d.enqueueTextureShadowOps(tex, tex.id.Load()) {
			d.flushOpsOnly()
		}
		return
	}
	if ev.ErrorCode != 0 || ev.ImageError != "" || ev.Message != "" {
		if req.cx != nil && req.cx.Disposed() {
			return
		}
		if req.done != nil {
			code := ErrorCode(ev.ErrorCode)
			if code == 0 {
				code = ErrFailed
			}
			var cause error
			switch ev.ImageError {
			case driver.ImageNetwork:
				cause = core.ImageNetwork
			case driver.ImageDecode:
				cause = core.ImageDecode
			}
			req.done(nil, Error{Code: code, Message: ev.Message, Cause: cause})
		}
		return
	}
	if !d.alive() {
		if req.done != nil {
			req.done(nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"})
		}
		return
	}
	if req.cx != nil && req.cx.Disposed() {
		d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyTexture, ID: req.id})
		d.flushOpsOnly()
		return
	}
	finalDesc := req.desc
	finalDesc.Dimension = Dim2D
	finalDesc.Width = uint32(max(ev.Width, 1))
	finalDesc.Height = uint32(max(ev.Height, 1))
	finalDesc.Layers = 1
	finalDesc.SampleCount = 1
	finalDesc.MipLevels = max(ev.MipLevels, 1)
	retained := finalDesc.Retained || d.retainResources
	var retainedSrc *core.ImageSource
	if retained {
		cp := req.src
		if len(cp.Data) > 0 {
			cp.Data = slices.Clone(cp.Data)
		}
		retainedSrc = &cp
	}
	tex := &Texture{
		desc:        finalDesc,
		retained:    retained,
		retainedIdx: -1,
		source:      retainedSrc,
	}
	tex.id.Store(req.id)
	tex.dev.Store(d)
	tex.epoch.Store(d.generation)
	tex.cleanup = d.bindCleanup(req.cx, tex)
	if retained {
		keepRetained(&d.retainedMu, &d.retainedTextures, tex)
	} else {
		d.trackEphemeral(tex)
	}
	if req.done != nil {
		req.done(tex, nil)
	}
}

func (d *Device) enqueueOp(op driver.GPUResourceOp) {
	if !d.alive() {
		return
	}
	d.opMu.Lock()
	d.pendingOps = append(d.pendingOps, op)
	data := len(op.Data)
	if op.Buffer != nil {
		data += len(op.Buffer.Data)
	}
	d.pendingOpBytes += data
	full := data > 0 && d.pendingOpBytes >= maxPendingOpBytes
	d.opMu.Unlock()
	if full {
		d.flushUploads()
	}
}

const (
	// maxPendingOpBytes is how much data may wait for the next Submit. Without a limit a scene that uploads all its textures before its first frame holds each of them three times when that frame runs: here, in the backend's staging memory and on the GPU.
	maxPendingOpBytes = 64 << 20
	// maxUploadsInFlight is how many flushed uploads may be on their way to the GPU at once, so the backend's staging memory is bounded too.
	maxUploadsInFlight = 2
	// uploadWait is how long an upload may take before the next one stops waiting for it.
	uploadWait = time.Second
)

// takeOpsLocked empties the queue of operations and returns them. The caller holds opMu.
func (d *Device) takeOpsLocked() []driver.GPUResourceOp {
	ops := d.pendingOps
	d.pendingOps, d.pendingOpBytes = nil, 0
	return ops
}

// flushUploads sends the queued operations ahead of the next Submit, which would run them before its passes in any case, and waits while maxUploadsInFlight earlier ones are still running. A suspended device keeps its queue.
func (d *Device) flushUploads() {
	if !d.alive() || d.suspended.Load() {
		return
	}
	d.fenceMu.Lock()
	var oldest *FrameFence
	if len(d.uploads) >= maxUploadsInFlight {
		oldest = d.uploads[0]
		d.uploads = slices.Delete(d.uploads, 0, 1)
	}
	d.fenceMu.Unlock()
	if oldest != nil {
		oldest.WaitTimeout(uploadWait)
	}
	d.opMu.Lock()
	ops := d.takeOpsLocked()
	d.opMu.Unlock()
	if len(ops) == 0 {
		return
	}
	fence := newFrameFence(fenceIDGen.Add(1), d.frameIndex, -1)
	d.registerFence(fence)
	d.fenceMu.Lock()
	d.uploads = append(d.uploads, fence)
	d.fenceMu.Unlock()
	d.dispatchFrame(driver.GPUFrame{
		Generation: d.generation,
		Ops:        ops,
		OnComplete: func() { d.completeFence(fence.id) },
	})
}

func (d *Device) hasPendingOps() bool {
	if d == nil {
		return false
	}
	d.opMu.Lock()
	n := len(d.pendingOps)
	d.opMu.Unlock()
	return n > 0
}

func (d *Device) flushOpsOnly() {
	if !d.alive() || d.suspended.Load() {
		return
	}
	d.opMu.Lock()
	if len(d.pendingOps) == 0 {
		d.opMu.Unlock()
		return
	}
	ops := d.takeOpsLocked()
	d.opMu.Unlock()
	d.dispatchFrame(driver.GPUFrame{
		Generation: d.generation,
		Ops:        ops,
	})
}

func completeGPUFrame(f driver.GPUFrame) {
	if f.OnComplete != nil {
		f.OnComplete()
	}
}

func (d *Device) dispatchFrame(f driver.GPUFrame) {
	if !d.alive() || d.suspended.Load() {
		completeGPUFrame(f)
		return
	}
	if d.submitFn != nil {
		d.submitFn(f)
		return
	}
	if d.surf != nil {
		d.surf.Submit(f)
		return
	}
	completeGPUFrame(f)
}

// bindCleanup registers res's Close on cx's current owner, or the view's scope when cx is nil, as Scope.Cleanup does, and returns what takes it off again, which res's Close calls so a closed resource leaves nothing on the scope.
func (d *Device) bindCleanup(cx *core.Scope, res io.Closer) (remove func()) {
	owner := cmp.Or(cx, d.scope)
	if owner == nil {
		return nil
	}
	return driver.ScopeCleanup(owner, func() { _ = res.Close() })
}

// unbind takes a closing resource's Close off the scope bindCleanup registered it on.
func unbind(remove *func()) {
	if f := *remove; f != nil {
		*remove = nil
		f()
	}
}

// handleID is a handle's GPU resource ID, atomic because a retained restore rewrites it on the engine goroutine while ID may read it from any other.
type handleID struct{ v atomic.Uint64 }

func (h *handleID) Load() driver.GPUID    { return driver.GPUID(h.v.Load()) }
func (h *handleID) Store(id driver.GPUID) { h.v.Store(uint64(id)) }

// closeHooks holds the functions a handle's OnClose registered, which run once, when the handle's closed flag first turns true.
type closeHooks struct {
	mu  sync.Mutex
	fns []func()
}

// add registers fn, or runs it at once when closed is already set, so a hook registered while the handle closes on another goroutine runs exactly once either way.
func (h *closeHooks) add(closed *atomic.Bool, fn func()) {
	if fn == nil {
		return
	}
	h.mu.Lock()
	if closed.Load() {
		h.mu.Unlock()
		fn()
		return
	}
	h.fns = append(h.fns, fn)
	h.mu.Unlock()
}

// run calls the registered functions in order and forgets them; the caller has set closed first.
func (h *closeHooks) run() {
	h.mu.Lock()
	fns := h.fns
	h.fns = nil
	h.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

type lostDetacher interface {
	detachOnLost()
}

func (d *Device) trackEphemeral(res lostDetacher) {
	if d == nil || res == nil {
		return
	}
	d.retainedMu.Lock()
	if d.lost.Load() {
		d.retainedMu.Unlock()
		res.detachOnLost()
		return
	}
	if d.ephemeralResources == nil {
		d.ephemeralResources = map[lostDetacher]struct{}{}
	}
	d.ephemeralResources[res] = struct{}{}
	d.retainedMu.Unlock()
}

func (d *Device) untrackEphemeral(res lostDetacher) {
	if d == nil || res == nil {
		return
	}
	d.retainedMu.Lock()
	delete(d.ephemeralResources, res)
	d.retainedMu.Unlock()
}

type retainedItem interface {
	comparable
	retainedSlot() *int
}

// keepRetained records an item in a device's restore list, remembering its index so Close removes it in constant time.
func keepRetained[T retainedItem](mu *sync.Mutex, list *[]T, item T) {
	mu.Lock()
	*item.retainedSlot() = len(*list)
	*list = append(*list, item)
	mu.Unlock()
}

// forgetRetained drops a closed item from a device's restore list so it becomes unreachable without a restore.
func forgetRetained[T retainedItem](mu *sync.Mutex, list *[]T, item T) {
	mu.Lock()
	defer mu.Unlock()
	slot := item.retainedSlot()
	i := *slot
	s := *list
	if i < 0 || i >= len(s) || s[i] != item {
		return
	}
	last := len(s) - 1
	s[i] = s[last]
	var zero T
	s[last] = zero
	*list = s[:last]
	if i != last {
		*s[i].retainedSlot() = i
	}
	*slot = -1
}

// Limits returns the device's capability limits.
func (d *Device) Limits() Limits { return d.limits }

// Features returns optional features supported by the device.
func (d *Device) Features() Features { return d.features }

// Adapter returns the active GPU adapter's identity where the platform exposes it.
func (d *Device) Adapter() AdapterInfo { return d.adapter }

// SetPresentMode asks the view's surface to present with m and returns the mode it presents with: m where Features supports it, else the other of PresentMailbox and PresentImmediate, so "VSync off" still uncaps frames where only one is supported, else PresentVSync. When an unsynchronized m leaves the surface presenting with PresentVSync, it also returns an Error with Code ErrUnsupported, so a game can grey out its VSync toggle rather than believe its frames are uncapped. It takes effect from the next frame submitted, OnFrame's pacing included, and outlasts device loss, as the view's restored device presents as asked. Call it from OnReady to start that way. A renderer without a view presents nothing, so it keeps PresentVSync.
func (d *Device) SetPresentMode(m PresentMode) (PresentMode, error) {
	taken := PresentVSync
	if d != nil {
		if d.presentAsk == nil {
			d.presentAsk = new(PresentMode)
		}
		*d.presentAsk = m
		d.presentMode = d.features.resolvePresent(m)
		taken = d.presentMode
	}
	if m != PresentVSync && taken == PresentVSync {
		return taken, Error{Code: ErrUnsupported, Message: fmt.Sprintf("present mode %v: the surface presents with vsync only", m)}
	}
	return taken, nil
}

// PresentMode returns the mode the view's surface presents with, PresentVSync unless SetPresentMode chose another that Features supports.
func (d *Device) PresentMode() PresentMode {
	if d == nil {
		return PresentVSync
	}
	return d.presentMode
}

// adoptPresentMode has d present as ask, the view's request shared with the devices before it, asks for.
func (d *Device) adoptPresentMode(ask *PresentMode) {
	d.presentAsk = ask
	d.presentMode = d.features.resolvePresent(*ask)
}

// runsShaderIR reports whether d executes shader IR itself, as the software GPU does, rather than the native sources a PipelineCache holds.
func (d *Device) runsShaderIR() bool { return d.adapter.API == APISoftware }

// Capabilities returns the device's limits, optional features, adapter identity, GPU timestamp query support, and supported compressed texture formats.
func (d *Device) Capabilities() DeviceCapabilities {
	return DeviceCapabilities{
		Limits:            d.limits,
		Features:          d.features,
		Adapter:           d.adapter,
		TimestampQueries:  d.features.TimestampQueries,
		CompressedFormats: slices.Clone(d.compressedFormats),
	}
}

// CompressedFormats returns the compressed texture formats supported by d.
func (d *Device) CompressedFormats() []TextureFormat {
	return slices.Clone(d.compressedFormats)
}

// SupportsCompressedFormat reports whether d supports uploading and sampling compressed textures in format.
func (d *Device) SupportsCompressedFormat(format TextureFormat) bool {
	if d == nil || !format.IsCompressed() {
		return false
	}
	return slices.Contains(d.compressedFormats, format)
}

// SupportsFormat reports whether d can create textures in format. Compressed formats follow SupportsCompressedFormat. A device may support an extended format (FormatBGRA8UnormSRGB, FormatRG11B10Float, FormatR32Float, FormatRGBA32Float, FormatStencil8) or a 16-bit one (FormatR16Unorm, FormatRG16Unorm, FormatRGBA16Unorm, FormatR16Float, FormatRG16Float) in some usages only, which SupportsFormatUsage tells.
func (d *Device) SupportsFormat(format TextureFormat) bool {
	return d.formatUsage(format) != 0
}

// SupportsFormatUsage reports whether d supports textures of format in every usage given, such as reading a FormatRGBA32Float data texture (FormatUsageSampled), which more devices do than filter or draw to one.
func (d *Device) SupportsFormatUsage(format TextureFormat, usage FormatUsage) bool {
	return usage != 0 && d.formatUsage(format)&usage == usage
}

// formatUsage is what d does with format.
func (d *Device) formatUsage(format TextureFormat) FormatUsage {
	f := driver.GPUTextureFormat(format)
	switch {
	case d == nil || format == FormatUndefined || format.String() == "Unknown":
		return 0
	case format.IsCompressed():
		if !d.SupportsCompressedFormat(format) {
			return 0
		}
		return FormatUsageSampled | FormatUsageFilterable
	case f.IsExtended():
		usage := FormatUsage(driver.GPUFeatures{ExtendedFormats: d.features.ExtendedFormats, FormatUsages: d.formatUsages}.ExtendedFormatUsage(f))
		if !d.features.MSAA4x {
			usage &^= FormatUsageMultisampled
		}
		return usage
	}
	usage := FormatUsageSampled | FormatUsageRenderable
	if !format.IsDepthStencil() {
		usage |= FormatUsageFilterable | FormatUsageBlendable
	}
	if d.features.MSAA4x {
		usage |= FormatUsageMultisampled
	}
	return usage
}

// missingFormatUsage names the first usage of want that d lacks for format, or "" when it has them all.
func (d *Device) missingFormatUsage(format TextureFormat, want FormatUsage) string {
	have := d.formatUsage(format)
	for _, u := range []struct {
		usage FormatUsage
		name  string
	}{
		{FormatUsageSampled, "sampled"},
		{FormatUsageRenderable, "drawn to"},
		{FormatUsageMultisampled, "multisampled"},
		{FormatUsageBlendable, "blended into"},
	} {
		if want&u.usage != 0 && have&u.usage == 0 {
			return u.name
		}
	}
	return ""
}

// SupportsTimestampQueries reports whether d supports per-pass GPU timing queries.
func (d *Device) SupportsTimestampQueries() bool {
	return d != nil && d.features.TimestampQueries
}

// LastPassTimings returns the most recently completed GPU frame's pass timings.
func (d *Device) LastPassTimings() []PassTiming {
	if d == nil {
		return nil
	}
	d.opMu.Lock()
	out := slices.Clone(d.lastPassTimings)
	d.opMu.Unlock()
	return out
}

// SupportsCompute reports whether the active device supports @compute shader dispatch and read/write storage buffers. Targets without compute support (such as WebGL 2 and OpenGL ES 3.0) return false.
func (d *Device) SupportsCompute() bool {
	return d != nil && d.features.Compute
}

// SupportsRenderPasses reports whether the active device draws: whether it makes render pipelines and runs render passes. Every View's device does, and every NewHardwareRenderer's; a NewComputeRenderer's may run compute passes only.
func (d *Device) SupportsRenderPasses() bool {
	return d != nil && !d.features.ComputeOnly
}

// SupportsTexture3D reports whether the active device supports Dim3D (volume) textures.
func (d *Device) SupportsTexture3D() bool {
	return d != nil && d.features.Texture3D && d.limits.MaxTextureDimension3D > 0
}

// SurfaceFormat returns the swapchain's negotiated color texture format.
func (d *Device) SurfaceFormat() TextureFormat { return d.surfaceFormat }

// SurfaceSampleCount returns the swapchain's resolved MSAA sample count, 1 or 4: 4 only when ViewProps.SampleCount, or SoftwareRendererConfig.SampleCount, is 4, Features().MSAA4x holds and the platform gave the view 4; a HardwareRenderer's is 1. A pipeline that draws into the swapchain's own attachment sets PipelineDesc.SampleCount to it.
func (d *Device) SurfaceSampleCount() int { return max(d.surfaceSamples, 1) }

// SurfaceColorSpace returns the swapchain's negotiated color space.
func (d *Device) SurfaceColorSpace() ColorSpace { return d.surfaceColorSpace }

// SurfaceSDRWhiteScale returns the value SDR white, such as the white of the views around the surface, has in a ColorSpaceExtendedLinearSRGB swapchain: linear colors whose 1.0 is SDR white, multiplied by it, show at the brightness of the rest of the window on every platform. It is 1 on Apple's EDR, the display's SDRWhiteLevel / 80 on Windows while the display is in HDR mode (1 when the level is unknown) and 1 while it is not.
//
// Every other color space returns 1, the SDR fallback of a refused request among them. In ColorSpaceSRGB and ColorSpaceDisplayP3 that is SDR white; ColorSpaceHDR10PQ and ColorSpaceHDR10HLG encode luminance, so nothing is to be multiplied there.
//
// The value is kept up to date, so reading it each frame costs nothing. It changes, within about a second, as the user sets the SDR brightness, turns HDR on or off or moves the window to another display; ViewProps.OnSDRWhiteScaleChange then runs, and a view with OnDemand draws a frame.
func (d *Device) SurfaceSDRWhiteScale() float32 { return d.sdrWhiteScale }

// setSDRWhiteScale takes the scale a backend reports, 0 meaning 1, and reports whether the surface's changed.
func (d *Device) setSDRWhiteScale(scale float32) bool {
	scale = driver.GPUColorSpace(d.surfaceColorSpace).SDRWhiteScale(scale)
	changed := scale != d.sdrWhiteScale
	d.sdrWhiteScale = scale
	return changed
}

// SurfaceSize returns the current drawable size in physical pixels.
func (d *Device) SurfaceSize() (width, height int) { return d.width, d.height }

// Generation returns the device generation counter (incremented after device loss).
func (d *Device) Generation() uint32 { return d.generation }

// FramesInFlight returns the configured ring-buffer frame-in-flight count (2 or 3).
func (d *Device) FramesInFlight() int {
	if d == nil || d.framesInFlight == 0 {
		return DefaultFramesInFlight
	}
	return d.framesInFlight
}

// FrameIndex returns the monotonic frame index of the active frame, or the next
// frame to be started by BeginFrame.
func (d *Device) FrameIndex() uint64 {
	if d == nil {
		return 0
	}
	if d.inFrame {
		return d.activeFrameIndex
	}
	return d.frameIndex
}

// FrameSlot returns the ring-buffer slot index [0, FramesInFlight) for the
// active frame, or the next frame to be started by BeginFrame.
func (d *Device) FrameSlot() int {
	if d == nil {
		return 0
	}
	if d.inFrame {
		return d.activeFrameSlot
	}
	return int(d.frameIndex % uint64(d.FramesInFlight()))
}

// SlotFence returns the most recent FrameFence submitted for ring slot, or nil
// if slot has not yet been submitted.
func (d *Device) SlotFence(slot int) *FrameFence {
	if d == nil {
		return nil
	}
	d.fenceMu.Lock()
	defer d.fenceMu.Unlock()
	if slot < 0 || slot >= len(d.slotFences) {
		return nil
	}
	return d.slotFences[slot]
}

// WaitForFrame blocks until the GPU completes any in-flight frame using slot.
func (d *Device) WaitForFrame(slot int) {
	if f := d.SlotFence(slot); f != nil {
		f.Wait()
	}
}

// WaitIdle blocks until all in-flight frame slots on d have completed.
func (d *Device) WaitIdle() {
	if d == nil {
		return
	}
	d.fenceMu.Lock()
	fences := append(slices.Clone(d.uploads), d.slotFences...)
	d.fenceMu.Unlock()
	for _, f := range fences {
		if f != nil {
			f.Wait()
		}
	}
}

// Epoch returns the device epoch counter (alias of Generation, incremented on every device loss and surface recreation).
func (d *Device) Epoch() uint32 { return d.generation }

// IsLost reports whether this Device has been invalidated by device/context loss or view disposal.
func (d *Device) IsLost() bool { return d == nil || d.lost.Load() }

// IsSuspended reports whether GPU frame submission is currently paused because the owning app or surface is in the background.
func (d *Device) IsSuspended() bool { return d != nil && d.suspended.Load() }

// SetPipelineCache attaches a PipelineCache to d so CreatePipeline, CreatePipelineAsync, and PrecompilePipelines reuse compiled artifacts across launches and device restores.
func (d *Device) SetPipelineCache(cache *PipelineCache) {
	if d == nil {
		return
	}
	d.cache = cache
}

// PipelineCache returns the PipelineCache attached to d, or nil.
func (d *Device) PipelineCache() *PipelineCache {
	if d == nil {
		return nil
	}
	return d.cache
}

// CacheStats returns the hit/miss/compilation counters of the attached PipelineCache, or a zero PipelineCacheStats if no cache is attached.
func (d *Device) CacheStats() PipelineCacheStats {
	if d == nil || d.cache == nil {
		return PipelineCacheStats{}
	}
	return d.cache.CacheStats()
}

// --- Retained GPU resources ---

// Buffer is a retained GPU vertex, index, uniform, or storage buffer.
//
// ID, Size, Valid, Epoch, Closed and OnClose may be called from any goroutine, concurrently with Close and with a device loss or restore on the engine goroutine.
type Buffer struct {
	dev         atomic.Pointer[Device]
	id          handleID
	epoch       atomic.Uint32
	label       string
	size        atomic.Uint64
	usage       BufferUsage
	retained    bool
	retainedIdx int
	shadow      []byte
	cleanup     func()
	closed      atomic.Bool
	onClose     closeHooks
}

func (b *Buffer) retainedSlot() *int { return &b.retainedIdx }

// ID returns the buffer's process-unique numeric handle.
func (b *Buffer) ID() uint64 { return uint64(b.id.Load()) }

// Epoch returns the device epoch this buffer currently belongs to.
func (b *Buffer) Epoch() uint32 {
	if b == nil {
		return 0
	}
	return b.epoch.Load()
}

// Valid reports whether b is open and bound to a live device at its current epoch.
func (b *Buffer) Valid() bool {
	if b == nil || b.closed.Load() {
		return false
	}
	dev := b.dev.Load()
	return dev != nil && dev.alive() && b.epoch.Load() == dev.generation
}

// Closed reports whether b is released for good: closed, or detached by a device loss that does not retain it. A retained buffer stays open from a device loss to its restore, while Valid reports false.
func (b *Buffer) Closed() bool { return b == nil || b.closed.Load() }

// OnClose registers fn to run once when b is released for good, on the goroutine that releases it, or at once when b is already released. A retained buffer's device loss and restore do not run it.
func (b *Buffer) OnClose(fn func()) {
	if b == nil {
		if fn != nil {
			fn()
		}
		return
	}
	b.onClose.add(&b.closed, fn)
}

// Size returns the buffer's byte length, which a restore changes for a ring buffer's backing buffer when the new device keeps a different number of frames in flight.
func (b *Buffer) Size() uint64 { return b.size.Load() }

// Usage returns the buffer's usage flags.
func (b *Buffer) Usage() BufferUsage { return b.usage }

func (b *Buffer) detachOnLost() {
	if b == nil || b.closed.Swap(true) {
		return
	}
	b.shadow = nil
	b.dev.Store(nil)
	unbind(&b.cleanup)
	b.onClose.run()
}

// Close releases the buffer immediately. Safe to call more than once.
func (b *Buffer) Close() error {
	if b == nil || b.closed.Swap(true) {
		return nil
	}
	b.shadow = nil
	unbind(&b.cleanup)
	if dev := b.dev.Swap(nil); dev != nil {
		if b.retained {
			forgetRetained(&dev.retainedMu, &dev.retainedBuffers, b)
		} else {
			dev.untrackEphemeral(b)
		}
		if dev.alive() && b.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyBuffer, ID: b.id.Load()})
		}
	}
	b.onClose.run()
	return nil
}

type retainedTextureWrite struct {
	dst    TextureCopy
	layout DataLayout
	w, h   uint32
	data   []byte
}

type textureSubresourceKey struct {
	layer uint32
	mip   uint32
}

type textureSubresourceShadow struct {
	// data holds a flat, tightly-packed CPU copy of the subresource (uncompressed:
	// mw*mh*md*bpp bytes; compressed: blocksX*blocksY*bytesPerBlock bytes).
	// For non-source textures every WriteTexture blits into data in place, bounding
	// CPU shadow memory to <= 1x the texture byte size. For source textures
	// (t.source != nil), small overlays stay in overlays until they would exceed
	// the subresource budget or entry limit, at which point they promote to
	// data + mask (1 bit per texel) so unwritten source pixels stay untouched.
	data         []byte
	mask         []byte
	maskedCount  int
	overlays     []retainedTextureWrite
	overlayBytes int
}

const maxSourceShadowOverlays = 64

// Texture is a retained GPU 2D, cube, array, or depth texture.
//
// ID, Valid, Epoch, Closed and OnClose may be called from any goroutine, concurrently with Close and with a device loss or restore on the engine goroutine.
type Texture struct {
	dev            atomic.Pointer[Device]
	id             handleID
	epoch          atomic.Uint32
	desc           TextureDesc
	retained       bool
	retainedIdx    int
	shadow         map[textureSubresourceKey]*textureSubresourceShadow
	source         *core.ImageSource
	restorePending bool
	cleanup        func()
	closed         atomic.Bool
	onClose        closeHooks
	// external marks a texture from ImportTexture, which is only sampled.
	external bool
}

func (t *Texture) retainedSlot() *int { return &t.retainedIdx }

func (t *Texture) subresourceDims(mip uint32) (uint32, uint32, uint32) {
	if t.desc.Dimension == Dim3D {
		return MipSize3D(t.desc.Width, t.desc.Height, t.desc.Depth, mip)
	}
	mw, mh := MipSize(t.desc.Width, t.desc.Height, mip)
	return mw, mh, 1
}

// textureByteSize returns the tight CPU byte size of all layers and mip levels in t.
func (t *Texture) textureByteSize() uint64 {
	if t == nil {
		return 0
	}
	mips := max(t.desc.MipLevels, 1)
	layers := max(t.desc.Layers, 1)
	if t.desc.Dimension == Dim3D {
		layers = 1
	}
	var total uint64
	if t.desc.Format.IsCompressed() {
		bw, bh := t.desc.Format.BlockSize()
		bpb := driver.GPUTextureFormat(t.desc.Format).BytesPerBlock()
		if bw == 0 || bh == 0 || bpb == 0 {
			return 0
		}
		for mip := range mips {
			mw, mh := MipSize(t.desc.Width, t.desc.Height, mip)
			bx := (mw + bw - 1) / bw
			by := (mh + bh - 1) / bh
			total += uint64(layers) * uint64(bx) * uint64(by) * uint64(bpb)
		}
		return total
	}
	bpp := driver.GPUTextureFormat(t.desc.Format).BytesPerPixel()
	if bpp == 0 {
		bpp = 4
	}
	for mip := range mips {
		mw, mh, md := t.subresourceDims(mip)
		total += uint64(layers) * uint64(mw) * uint64(mh) * uint64(md) * uint64(bpp)
	}
	return total
}

// shadowByteSize returns the total CPU bytes currently held for t's retained writes.
func (t *Texture) shadowByteSize() uint64 {
	if t == nil {
		return 0
	}
	var total uint64
	for _, sub := range t.shadow {
		total += uint64(len(sub.data)) + uint64(len(sub.mask))
		for _, w := range sub.overlays {
			total += uint64(len(w.data))
		}
	}
	return total
}

func (t *Texture) ensureSubresourceShadow(key textureSubresourceKey) *textureSubresourceShadow {
	if t.shadow == nil {
		t.shadow = map[textureSubresourceKey]*textureSubresourceShadow{}
	}
	sub := t.shadow[key]
	if sub == nil {
		sub = &textureSubresourceShadow{}
		t.shadow[key] = sub
	}
	return sub
}

func blit2DIntoShadow(sub *textureSubresourceShadow, mw, mh, bpp, ox, oy, copyW, copyH uint32, src []byte, srcStride uint64, withMask bool) {
	copyRowBytes := uint64(copyW) * uint64(bpp)
	for y := range copyH {
		srcOff := uint64(y) * srcStride
		dstOff := (uint64(oy+y)*uint64(mw) + uint64(ox)) * uint64(bpp)
		copy(sub.data[dstOff:dstOff+copyRowBytes], src[srcOff:srcOff+copyRowBytes])
		if withMask && sub.mask != nil {
			rowBase := int(oy+y)*int(mw) + int(ox)
			for x := range int(copyW) {
				idx := rowBase + x
				bit := byte(1 << (uint(idx) & 7))
				if sub.mask[idx>>3]&bit == 0 {
					sub.mask[idx>>3] |= bit
					sub.maskedCount++
				}
			}
		}
	}
	if withMask && sub.mask != nil && sub.maskedCount >= int(mw)*int(mh) {
		sub.mask = nil
	}
}

func (t *Texture) recordShadowWrite(dst TextureCopy, data []byte, layout DataLayout) {
	mips := max(t.desc.MipLevels, 1)
	layers := max(t.desc.Layers, 1)
	if dst.MipLevel >= mips || dst.ArrayLayer >= layers || layout.Offset >= uint64(len(data)) {
		return
	}
	src := data[layout.Offset:]
	key := textureSubresourceKey{layer: dst.ArrayLayer, mip: dst.MipLevel}

	if t.desc.Format.IsCompressed() {
		bw, bh := t.desc.Format.BlockSize()
		bpb := driver.GPUTextureFormat(t.desc.Format).BytesPerBlock()
		if bw == 0 || bh == 0 || bpb == 0 {
			return
		}
		mw, mh := MipSize(t.desc.Width, t.desc.Height, dst.MipLevel)
		if dst.OriginX >= mw || dst.OriginY >= mh || dst.OriginX%bw != 0 || dst.OriginY%bh != 0 {
			return
		}
		totalBX := (mw + bw - 1) / bw
		totalBY := (mh + bh - 1) / bh
		startBX := dst.OriginX / bw
		startBY := dst.OriginY / bh
		w := mw - dst.OriginX
		h := mh - dst.OriginY
		if layout.RowsPerImage > 0 && layout.RowsPerImage*bh < h {
			h = layout.RowsPerImage * bh
		}
		copyBX := (w + bw - 1) / bw
		bpr := uint64(layout.BytesPerRow)
		if bpr == 0 {
			bpr = uint64(copyBX) * uint64(bpb)
		} else if bpr < uint64(copyBX)*uint64(bpb) {
			copyBX = uint32(bpr / uint64(bpb))
		}
		copyRowBytes := uint64(copyBX) * uint64(bpb)
		if copyBX == 0 || bpr == 0 || uint64(len(src)) < copyRowBytes {
			return
		}
		maxBY := (h + bh - 1) / bh
		copyBY := min(uint32((uint64(len(src))-copyRowBytes)/bpr)+1, maxBY)
		if copyBY == 0 {
			return
		}
		sub := t.ensureSubresourceShadow(key)
		if sub.data == nil {
			sub.data = make([]byte, uint64(totalBX)*uint64(totalBY)*uint64(bpb))
		}
		for by := range copyBY {
			srcOff := uint64(by) * bpr
			dstOff := (uint64(startBY+by)*uint64(totalBX) + uint64(startBX)) * uint64(bpb)
			copy(sub.data[dstOff:dstOff+copyRowBytes], src[srcOff:srcOff+copyRowBytes])
		}
		return
	}

	bpp := driver.GPUTextureFormat(t.desc.Format).BytesPerPixel()
	if bpp == 0 {
		bpp = 4
	}
	mw, mh, md := t.subresourceDims(dst.MipLevel)
	ox, oy := dst.OriginX, dst.OriginY
	oz := uint32(0)
	if t.desc.Dimension == Dim3D {
		oz = dst.OriginZ
	}
	if ox >= mw || oy >= mh || oz >= md {
		return
	}
	srcStride := uint64(layout.BytesPerRow)
	if srcStride == 0 {
		srcStride = uint64(mw-ox) * uint64(bpp)
	}
	copyW := uint32(min(srcStride/uint64(bpp), uint64(mw-ox)))
	if copyW == 0 {
		return
	}
	copyRowBytes := uint64(copyW) * uint64(bpp)
	if uint64(len(src)) < copyRowBytes {
		return
	}
	copyH := mh - oy
	sliceRows := copyH
	if layout.RowsPerImage > 0 {
		sliceRows = layout.RowsPerImage
		copyH = min(copyH, sliceRows)
	}
	if copyH == 0 {
		return
	}

	if t.desc.Dimension == Dim3D {
		sliceStride := srcStride * uint64(max(sliceRows, 1))
		minSlice := uint64(copyH-1)*srcStride + copyRowBytes
		if sliceStride == 0 || uint64(len(src)) < minSlice {
			return
		}
		copyD := min(md-oz, uint32((uint64(len(src))-minSlice)/sliceStride)+1)
		if copyD == 0 {
			return
		}
		sub := t.ensureSubresourceShadow(key)
		if sub.data == nil {
			sub.data = make([]byte, uint64(mw)*uint64(mh)*uint64(md)*uint64(bpp))
		}
		for z := range copyD {
			zSrc := uint64(z) * sliceStride
			zDst := uint64(oz+z) * uint64(mw) * uint64(mh)
			for y := range copyH {
				srcOff := zSrc + uint64(y)*srcStride
				dstOff := (zDst + uint64(oy+y)*uint64(mw) + uint64(ox)) * uint64(bpp)
				copy(sub.data[dstOff:dstOff+copyRowBytes], src[srcOff:srcOff+copyRowBytes])
			}
		}
		return
	}

	availRows := uint32((uint64(len(src))-copyRowBytes)/srcStride + 1)
	copyH = min(copyH, availRows)
	if copyH == 0 {
		return
	}

	sub := t.ensureSubresourceShadow(key)
	subSize := uint64(mw) * uint64(mh) * uint64(bpp)
	if t.source == nil {
		if sub.data == nil {
			sub.data = make([]byte, subSize)
		}
		blit2DIntoShadow(sub, mw, mh, bpp, ox, oy, copyW, copyH, src, srcStride, false)
		return
	}

	// Source texture overlay retention: preserve unwritten pixels from t.source.
	if sub.data != nil {
		blit2DIntoShadow(sub, mw, mh, bpp, ox, oy, copyW, copyH, src, srcStride, true)
		return
	}
	if ox == 0 && oy == 0 && copyW == mw && copyH == mh {
		sub.overlays = nil
		sub.overlayBytes = 0
		sub.mask = nil
		sub.maskedCount = int(mw) * int(mh)
		sub.data = make([]byte, subSize)
		blit2DIntoShadow(sub, mw, mh, bpp, 0, 0, mw, mh, src, srcStride, false)
		return
	}
	packed := make([]byte, uint64(copyH)*copyRowBytes)
	for y := range copyH {
		copy(packed[uint64(y)*copyRowBytes:uint64(y+1)*copyRowBytes], src[uint64(y)*srcStride:uint64(y)*srcStride+copyRowBytes])
	}
	kept := sub.overlays[:0]
	sub.overlayBytes = 0
	for _, prev := range sub.overlays {
		if prev.dst.OriginX >= ox && prev.dst.OriginY >= oy &&
			prev.dst.OriginX+prev.w <= ox+copyW && prev.dst.OriginY+prev.h <= oy+copyH {
			continue
		}
		kept = append(kept, prev)
		sub.overlayBytes += len(prev.data)
	}
	sub.overlays = kept
	if uint64(sub.overlayBytes)+uint64(len(packed)) <= subSize && len(sub.overlays) < maxSourceShadowOverlays {
		sub.overlays = append(sub.overlays, retainedTextureWrite{
			dst: TextureCopy{
				MipLevel:   dst.MipLevel,
				ArrayLayer: dst.ArrayLayer,
				OriginX:    ox,
				OriginY:    oy,
			},
			layout: DataLayout{
				BytesPerRow:  uint32(copyRowBytes),
				RowsPerImage: copyH,
			},
			w:    copyW,
			h:    copyH,
			data: packed,
		})
		sub.overlayBytes += len(packed)
		return
	}
	// Promote to flat backing buffer + 1-bit dirty mask to cap memory.
	sub.data = make([]byte, subSize)
	sub.mask = make([]byte, (uint64(mw)*uint64(mh)+7)/8)
	sub.maskedCount = 0
	for _, prev := range sub.overlays {
		blit2DIntoShadow(sub, mw, mh, bpp, prev.dst.OriginX, prev.dst.OriginY, prev.w, prev.h, prev.data, uint64(prev.layout.BytesPerRow), true)
	}
	sub.overlays = nil
	sub.overlayBytes = 0
	blit2DIntoShadow(sub, mw, mh, bpp, ox, oy, copyW, copyH, packed, copyRowBytes, true)
}

func (d *Device) enqueueTextureShadowOps(t *Texture, id driver.GPUID) bool {
	if t == nil || len(t.shadow) == 0 {
		return false
	}
	keys := make([]textureSubresourceKey, 0, len(t.shadow))
	for k := range t.shadow {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b textureSubresourceKey) int {
		if a.layer != b.layer {
			if a.layer < b.layer {
				return -1
			}
			return 1
		}
		if a.mip < b.mip {
			return -1
		}
		if a.mip > b.mip {
			return 1
		}
		return 0
	})

	enqueued := false
	for _, key := range keys {
		sub := t.shadow[key]
		if len(sub.overlays) > 0 {
			for _, w := range sub.overlays {
				d.enqueueOp(driver.GPUResourceOp{
					Kind: driver.GPUOpWriteTexture,
					ID:   id,
					Data: slices.Clone(w.data),
					TextureDst: driver.GPUTextureCopy{
						Texture:    id,
						MipLevel:   w.dst.MipLevel,
						ArrayLayer: w.dst.ArrayLayer,
						OriginX:    w.dst.OriginX,
						OriginY:    w.dst.OriginY,
						OriginZ:    w.dst.OriginZ,
					},
					DataLayout: driver.GPUDataLayout{
						Offset:       w.layout.Offset,
						BytesPerRow:  w.layout.BytesPerRow,
						RowsPerImage: w.layout.RowsPerImage,
					},
				})
				enqueued = true
			}
			continue
		}
		if len(sub.data) == 0 {
			continue
		}
		if t.desc.Format.IsCompressed() {
			bw, bh := t.desc.Format.BlockSize()
			bpb := driver.GPUTextureFormat(t.desc.Format).BytesPerBlock()
			mw, mh := MipSize(t.desc.Width, t.desc.Height, key.mip)
			totalBX := (mw + bw - 1) / bw
			totalBY := (mh + bh - 1) / bh
			d.enqueueOp(driver.GPUResourceOp{
				Kind: driver.GPUOpWriteTexture,
				ID:   id,
				Data: slices.Clone(sub.data),
				TextureDst: driver.GPUTextureCopy{
					Texture:    id,
					MipLevel:   key.mip,
					ArrayLayer: key.layer,
				},
				DataLayout: driver.GPUDataLayout{
					BytesPerRow:  totalBX * bpb,
					RowsPerImage: totalBY,
				},
			})
			enqueued = true
			continue
		}
		bpp := driver.GPUTextureFormat(t.desc.Format).BytesPerPixel()
		if bpp == 0 {
			bpp = 4
		}
		mw, mh, _ := t.subresourceDims(key.mip)
		if sub.mask == nil {
			d.enqueueOp(driver.GPUResourceOp{
				Kind: driver.GPUOpWriteTexture,
				ID:   id,
				Data: slices.Clone(sub.data),
				TextureDst: driver.GPUTextureCopy{
					Texture:    id,
					MipLevel:   key.mip,
					ArrayLayer: key.layer,
				},
				DataLayout: driver.GPUDataLayout{
					BytesPerRow:  mw * bpp,
					RowsPerImage: mh,
				},
			})
			enqueued = true
			continue
		}
		// Partial dirty mask on a source texture: emit only dirty horizontal spans.
		for y := range mh {
			rowBase := int(y) * int(mw)
			for x := uint32(0); x < mw; {
				for x < mw && sub.mask[(rowBase+int(x))>>3]&(1<<(uint(rowBase+int(x))&7)) == 0 {
					x++
				}
				if x >= mw {
					break
				}
				x0 := x
				for x < mw && sub.mask[(rowBase+int(x))>>3]&(1<<(uint(rowBase+int(x))&7)) != 0 {
					x++
				}
				x1 := x
				spanBytes := uint64(x1-x0) * uint64(bpp)
				off := (uint64(y)*uint64(mw) + uint64(x0)) * uint64(bpp)
				d.enqueueOp(driver.GPUResourceOp{
					Kind: driver.GPUOpWriteTexture,
					ID:   id,
					Data: slices.Clone(sub.data[off : off+spanBytes]),
					TextureDst: driver.GPUTextureCopy{
						Texture:    id,
						MipLevel:   key.mip,
						ArrayLayer: key.layer,
						OriginX:    x0,
						OriginY:    y,
					},
					DataLayout: driver.GPUDataLayout{
						BytesPerRow:  uint32(spanBytes),
						RowsPerImage: 1,
					},
				})
				enqueued = true
			}
		}
	}
	return enqueued
}

// ID returns the texture's numeric handle.
func (t *Texture) ID() uint64 { return uint64(t.id.Load()) }

// Epoch returns the device epoch this texture currently belongs to.
func (t *Texture) Epoch() uint32 {
	if t == nil {
		return 0
	}
	return t.epoch.Load()
}

// Valid reports whether t is open and bound to a live device at its current epoch.
func (t *Texture) Valid() bool {
	if t == nil || t.closed.Load() {
		return false
	}
	dev := t.dev.Load()
	return dev != nil && dev.alive() && t.epoch.Load() == dev.generation
}

// Closed reports whether t is released for good: closed, or detached by a device loss that does not retain it. A retained texture stays open from a device loss to its restore, while Valid reports false.
func (t *Texture) Closed() bool { return t == nil || t.closed.Load() }

// OnClose registers fn to run once when t is released for good, on the goroutine that releases it, or at once when t is already released. A retained texture's device loss and restore do not run it.
func (t *Texture) OnClose(fn func()) {
	if t == nil {
		if fn != nil {
			fn()
		}
		return
	}
	t.onClose.add(&t.closed, fn)
}

// Desc returns the texture's descriptor.
func (t *Texture) Desc() TextureDesc { return t.desc }

func (t *Texture) detachOnLost() {
	if t == nil || t.closed.Swap(true) {
		return
	}
	t.shadow = nil
	t.source = nil
	t.restorePending = false
	t.dev.Store(nil)
	unbind(&t.cleanup)
	t.onClose.run()
}

// Close releases the texture immediately.
func (t *Texture) Close() error {
	if t == nil || t.closed.Swap(true) {
		return nil
	}
	t.shadow = nil
	t.source = nil
	t.restorePending = false
	unbind(&t.cleanup)
	if dev := t.dev.Swap(nil); dev != nil {
		if t.retained {
			forgetRetained(&dev.retainedMu, &dev.retainedTextures, t)
		} else {
			dev.untrackEphemeral(t)
		}
		if dev.alive() && t.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyTexture, ID: t.id.Load()})
		}
	}
	t.onClose.run()
	return nil
}

// RenderTarget pairs an offscreen color Texture with optional MSAA Resolve and depth/stencil Textures.
type RenderTarget struct {
	Color   *Texture
	Resolve *Texture // non-nil when created with SampleCount > 1
	Depth   *Texture
	Width   uint32
	Height  uint32
	closed  bool
}

// Epoch returns the device epoch of the render target's attachment.
func (rt *RenderTarget) Epoch() uint32 {
	if rt == nil {
		return 0
	}
	if rt.Color != nil {
		return rt.Color.Epoch()
	}
	if rt.Depth != nil {
		return rt.Depth.Epoch()
	}
	if rt.Resolve != nil {
		return rt.Resolve.Epoch()
	}
	return 0
}

// Valid reports whether rt is open and its underlying textures are valid.
func (rt *RenderTarget) Valid() bool {
	if rt == nil || rt.closed {
		return false
	}
	hasAttachment := false
	for _, texture := range []*Texture{rt.Color, rt.Resolve, rt.Depth} {
		if texture == nil {
			continue
		}
		hasAttachment = true
		if !texture.Valid() {
			return false
		}
	}
	if !hasAttachment {
		return false
	}
	return true
}

// Close releases the render target's color, resolve, and depth/stencil textures.
func (rt *RenderTarget) Close() error {
	if rt == nil || rt.closed {
		return nil
	}
	rt.closed = true
	if rt.Color != nil {
		_ = rt.Color.Close()
	}
	if rt.Resolve != nil {
		_ = rt.Resolve.Close()
	}
	if rt.Depth != nil {
		_ = rt.Depth.Close()
	}
	return nil
}

// Sampler is a retained GPU texture sampler.
//
// ID, Valid, Epoch, Closed and OnClose may be called from any goroutine, concurrently with Close and with a device loss or restore on the engine goroutine.
type Sampler struct {
	dev         atomic.Pointer[Device]
	id          handleID
	epoch       atomic.Uint32
	desc        SamplerDesc
	retained    bool
	retainedIdx int
	cleanup     func()
	closed      atomic.Bool
	onClose     closeHooks
}

func (s *Sampler) retainedSlot() *int { return &s.retainedIdx }

// ID returns the sampler's numeric handle.
func (s *Sampler) ID() uint64 { return uint64(s.id.Load()) }

// Desc returns the sampler's descriptor.
func (s *Sampler) Desc() SamplerDesc { return s.desc }

// Epoch returns the device epoch this sampler currently belongs to.
func (s *Sampler) Epoch() uint32 {
	if s == nil {
		return 0
	}
	return s.epoch.Load()
}

// Valid reports whether s is open and bound to a live device at its current epoch.
func (s *Sampler) Valid() bool {
	if s == nil || s.closed.Load() {
		return false
	}
	dev := s.dev.Load()
	return dev != nil && dev.alive() && s.epoch.Load() == dev.generation
}

// Closed reports whether s is released for good: closed, or detached by a device loss that does not retain it. A retained sampler stays open from a device loss to its restore, while Valid reports false.
func (s *Sampler) Closed() bool { return s == nil || s.closed.Load() }

// OnClose registers fn to run once when s is released for good, on the goroutine that releases it, or at once when s is already released. A retained sampler's device loss and restore do not run it.
func (s *Sampler) OnClose(fn func()) {
	if s == nil {
		if fn != nil {
			fn()
		}
		return
	}
	s.onClose.add(&s.closed, fn)
}

func (s *Sampler) detachOnLost() {
	if s == nil || s.closed.Swap(true) {
		return
	}
	s.dev.Store(nil)
	unbind(&s.cleanup)
	s.onClose.run()
}

// Close releases the sampler immediately. Safe to call more than once.
func (s *Sampler) Close() error {
	if s == nil || s.closed.Swap(true) {
		return nil
	}
	unbind(&s.cleanup)
	if dev := s.dev.Swap(nil); dev != nil {
		if s.retained {
			forgetRetained(&dev.retainedMu, &dev.retainedSamplers, s)
		} else {
			dev.untrackEphemeral(s)
		}
		if dev.alive() && s.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroySampler, ID: s.id.Load()})
		}
	}
	s.onClose.run()
	return nil
}

// BindGroupLayout describes the resource schema of a BindGroup slot.
//
// ID, Valid, Epoch, Closed and OnClose may be called from any goroutine, concurrently with Close and with a device loss or restore on the engine goroutine.
type BindGroupLayout struct {
	dev        atomic.Pointer[Device]
	id         handleID
	epoch      atomic.Uint32
	entries    []BindGroupLayoutEntry
	entryIndex map[uint32]int // populated only when len(entries) > 8
	// label is the debug label the layout was created with, kept for a restore.
	label       string
	retained    bool
	closed      atomic.Bool
	onClose     closeHooks
	retainedIdx int
	cleanup     func()
}

func (l *BindGroupLayout) lookupEntry(binding uint32) (BindGroupLayoutEntry, bool) {
	if l.entryIndex != nil {
		if idx, ok := l.entryIndex[binding]; ok {
			return l.entries[idx], true
		}
		return BindGroupLayoutEntry{}, false
	}
	for i := range l.entries {
		if l.entries[i].Binding == binding {
			return l.entries[i], true
		}
	}
	return BindGroupLayoutEntry{}, false
}

func (l *BindGroupLayout) retainedSlot() *int { return &l.retainedIdx }

// ID returns the layout's numeric handle.
func (l *BindGroupLayout) ID() uint64 { return uint64(l.id.Load()) }

// Epoch returns the device epoch this layout currently belongs to.
func (l *BindGroupLayout) Epoch() uint32 {
	if l == nil {
		return 0
	}
	return l.epoch.Load()
}

// Valid reports whether l is open and bound to a live device at its current epoch.
func (l *BindGroupLayout) Valid() bool {
	if l == nil || l.closed.Load() {
		return false
	}
	dev := l.dev.Load()
	return dev != nil && dev.alive() && l.epoch.Load() == dev.generation
}

// Closed reports whether l is released for good: closed, or detached by a device loss that does not restore it. A restored layout stays open from a device loss to its restore, while Valid reports false.
func (l *BindGroupLayout) Closed() bool { return l == nil || l.closed.Load() }

// OnClose registers fn to run once when l is released for good, on the goroutine that releases it, or at once when l is already released. A restored layout's device loss and restore do not run it.
func (l *BindGroupLayout) OnClose(fn func()) {
	if l == nil {
		if fn != nil {
			fn()
		}
		return
	}
	l.onClose.add(&l.closed, fn)
}

func (l *BindGroupLayout) detachOnLost() {
	if l == nil || l.closed.Swap(true) {
		return
	}
	l.entries = nil
	l.entryIndex = nil
	l.dev.Store(nil)
	unbind(&l.cleanup)
	l.onClose.run()
}

// Close releases the bind group layout immediately. Safe to call more than once.
func (l *BindGroupLayout) Close() error {
	if l == nil || l.closed.Swap(true) {
		return nil
	}
	l.entries = nil
	l.entryIndex = nil
	unbind(&l.cleanup)
	if dev := l.dev.Swap(nil); dev != nil {
		forgetRetained(&dev.retainedMu, &dev.retainedLayouts, l)
		if dev.alive() && l.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyBindGroupLayout, ID: l.id.Load()})
		}
	}
	l.onClose.run()
	return nil
}

// BindGroup binds buffers, textures, and samplers for one shader @group(G).
//
// ID, Valid, Epoch, Closed and OnClose may be called from any goroutine, concurrently with Close and with a device loss or restore on the engine goroutine.
type BindGroup struct {
	dev         atomic.Pointer[Device]
	id          handleID
	epoch       atomic.Uint32
	layout      *BindGroupLayout
	entries     []BindGroupEntry
	retained    bool
	closed      atomic.Bool
	onClose     closeHooks
	retainedIdx int
	cleanup     func()
}

func (g *BindGroup) retainedSlot() *int { return &g.retainedIdx }

// ID returns the bind group's numeric handle.
func (g *BindGroup) ID() uint64 { return uint64(g.id.Load()) }

// Epoch returns the device epoch this bind group currently belongs to.
func (g *BindGroup) Epoch() uint32 {
	if g == nil {
		return 0
	}
	return g.epoch.Load()
}

// Valid reports whether g is open and bound to a live device at its current epoch.
func (g *BindGroup) Valid() bool {
	if g == nil || g.closed.Load() {
		return false
	}
	dev := g.dev.Load()
	return dev != nil && dev.alive() && g.epoch.Load() == dev.generation
}

// Closed reports whether g is released for good: closed, or detached by a device loss that does not restore it. A restored bind group stays open from a device loss to its restore, while Valid reports false.
func (g *BindGroup) Closed() bool { return g == nil || g.closed.Load() }

// OnClose registers fn to run once when g is released for good, on the goroutine that releases it, or at once when g is already released. A restored bind group's device loss and restore do not run it.
func (g *BindGroup) OnClose(fn func()) {
	if g == nil {
		if fn != nil {
			fn()
		}
		return
	}
	g.onClose.add(&g.closed, fn)
}

func (g *BindGroup) detachOnLost() {
	if g == nil || g.closed.Swap(true) {
		return
	}
	g.layout = nil
	g.entries = nil
	g.dev.Store(nil)
	unbind(&g.cleanup)
	g.onClose.run()
}

// Close releases the bind group immediately. Safe to call more than once.
func (g *BindGroup) Close() error {
	if g == nil || g.closed.Swap(true) {
		return nil
	}
	g.layout = nil
	g.entries = nil
	unbind(&g.cleanup)
	if dev := g.dev.Swap(nil); dev != nil {
		forgetRetained(&dev.retainedMu, &dev.retainedBindGroups, g)
		if dev.alive() && g.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyBindGroup, ID: g.id.Load()})
		}
	}
	g.onClose.run()
	return nil
}

// Pipeline is an immutable vertex+fragment GPU render pipeline.
//
// ID, Valid, Ready, Epoch, Closed and OnClose may be called from any goroutine, concurrently with Close and with a device loss or restore on the engine goroutine.
type Pipeline struct {
	dev            atomic.Pointer[Device]
	id             handleID
	epoch          atomic.Uint32
	desc           PipelineDesc
	cacheKey       string
	requiredGroups int
	retained       bool
	retainedIdx    int
	ready          atomic.Bool
	done           chan struct{}
	asyncClaimed   atomic.Bool
	doneOnce       sync.Once
	onReady        func(*Pipeline, error)
	compileErr     error
	cleanup        func()
	closed         atomic.Bool
	onClose        closeHooks
}

func (p *Pipeline) retainedSlot() *int { return &p.retainedIdx }

// finishAsync transitions an asynchronously compiled pipeline into its terminal state at most once, guaranteeing onReady runs before p.done closes so <-p.Done() synchronizes-after both compileErr and onReady, while never deadlocking if onReady calls p.Close().
func (p *Pipeline) finishAsync(readyPipe *Pipeline, err error) bool {
	if p == nil || !p.asyncClaimed.CompareAndSwap(false, true) {
		return false
	}
	p.compileErr = err
	cb := p.onReady
	p.onReady = nil
	if dev := p.dev.Load(); dev != nil {
		dev.untrackAsyncPipeline(p)
	}
	if readyPipe != nil {
		p.ready.Store(true)
	}
	if cb != nil {
		cb(readyPipe, err)
	}
	p.doneOnce.Do(func() { close(p.done) })
	return true
}

// ID returns the pipeline's numeric handle.
func (p *Pipeline) ID() uint64 { return uint64(p.id.Load()) }

// Epoch returns the device epoch this pipeline currently belongs to.
func (p *Pipeline) Epoch() uint32 {
	if p == nil {
		return 0
	}
	return p.epoch.Load()
}

// Valid reports whether p is open and bound to a live device at its current epoch.
func (p *Pipeline) Valid() bool {
	if p == nil || p.closed.Load() {
		return false
	}
	dev := p.dev.Load()
	return dev != nil && dev.alive() && p.epoch.Load() == dev.generation
}

// Closed reports whether p is released for good: closed, or detached by a device loss that does not retain it. A retained pipeline stays open from a device loss to its restore, while Valid reports false.
func (p *Pipeline) Closed() bool { return p == nil || p.closed.Load() }

// OnClose registers fn to run once when p is released for good, on the goroutine that releases it, or at once when p is already released. A retained pipeline's device loss and restore do not run it.
func (p *Pipeline) OnClose(fn func()) {
	if p == nil {
		if fn != nil {
			fn()
		}
		return
	}
	p.onClose.add(&p.closed, fn)
}

// Ready reports whether p has finished compiling (for asynchronous precompilation) and is valid for binding in a RenderPass.
func (p *Pipeline) Ready() bool {
	return p.Valid() && p.ready.Load()
}

// CacheKey returns the deterministic pipeline cache key computed from the pipeline's shaders and render state.
func (p *Pipeline) CacheKey() string {
	if p == nil {
		return ""
	}
	return p.cacheKey
}

// Err returns the asynchronous compilation error, if any, once Done is closed.
func (p *Pipeline) Err() error {
	if p == nil {
		return nil
	}
	select {
	case <-p.done:
		return p.compileErr
	default:
		return nil
	}
}

// Done returns a channel that closes when asynchronous pipeline compilation completes (or is already closed for synchronously created pipelines).
func (p *Pipeline) Done() <-chan struct{} {
	if p == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return p.done
}

func (p *Pipeline) detachOnLost() {
	if p == nil || p.closed.Swap(true) {
		return
	}
	p.ready.Store(false)
	p.desc = PipelineDesc{}
	p.dev.Store(nil)
	unbind(&p.cleanup)
	p.finishAsync(nil, Error{Code: ErrDeviceLost, Message: "device was lost or pipeline closed during compilation"})
	p.onClose.run()
}

// Close releases the pipeline immediately.
func (p *Pipeline) Close() error {
	if p == nil || p.closed.Swap(true) {
		return nil
	}
	wasReady := p.ready.Swap(false)
	p.desc = PipelineDesc{}
	unbind(&p.cleanup)
	dev := p.dev.Swap(nil)
	if dev != nil {
		if p.retained {
			forgetRetained(&dev.retainedMu, &dev.retainedPipelines, p)
		} else {
			dev.untrackEphemeral(p)
		}
		if wasReady && dev.alive() && p.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyPipeline, ID: p.id.Load()})
		}
		dev.untrackAsyncPipeline(p)
	}
	p.finishAsync(nil, Error{Code: ErrDeviceLost, Message: "device was lost or pipeline closed during compilation"})
	p.onClose.run()
	return nil
}

// TimestampQuery collects per-pass GPU timing measurements for render passes that reference it via RenderPassDesc.TimestampQuery.
type TimestampQuery struct {
	dev     *Device
	id      driver.GPUID
	label   string
	mu      sync.Mutex
	timings []PassTiming
	cleanup func()
	closed  bool
}

// ID returns the query's numeric handle.
func (q *TimestampQuery) ID() uint64 { return uint64(q.id) }

// Label returns the query's default timing label.
func (q *TimestampQuery) Label() string { return q.label }

func (q *TimestampQuery) appendTiming(pt PassTiming) {
	q.mu.Lock()
	if !q.closed {
		q.timings = append(q.timings, pt)
	}
	q.mu.Unlock()
}

func (q *TimestampQuery) activeFor(dev *Device) (driver.GPUID, string, bool) {
	if q == nil {
		return 0, "", false
	}
	q.mu.Lock()
	ok := !q.closed && q.dev == dev
	id, label := q.id, q.label
	q.mu.Unlock()
	return id, label, ok
}

// Timings returns a copy of all completed pass timings recorded into q.
func (q *TimestampQuery) Timings() []PassTiming {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	out := slices.Clone(q.timings)
	q.mu.Unlock()
	return out
}

// LastDuration returns the most recently recorded pass duration, or 0 if none.
func (q *TimestampQuery) LastDuration() time.Duration {
	if q == nil {
		return 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.timings) == 0 {
		return 0
	}
	return q.timings[len(q.timings)-1].Duration
}

// Reset clears previously accumulated timing entries from q.
func (q *TimestampQuery) Reset() {
	if q != nil {
		q.mu.Lock()
		q.timings = nil
		q.mu.Unlock()
	}
}

func (q *TimestampQuery) detachOnLost() {
	if q == nil {
		return
	}
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.closed = true
	q.timings = nil
	q.dev = nil
	cleanup := q.cleanup
	q.cleanup = nil
	q.mu.Unlock()
	unbind(&cleanup)
}

// Close releases the timestamp query. Safe to call more than once.
func (q *TimestampQuery) Close() error {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return nil
	}
	q.closed = true
	q.timings = nil
	dev := q.dev
	q.dev = nil
	cleanup := q.cleanup
	q.cleanup = nil
	q.mu.Unlock()
	unbind(&cleanup)
	if dev != nil {
		dev.opMu.Lock()
		delete(dev.timestampQueries, q.id)
		dev.opMu.Unlock()
	}
	return nil
}

// CreateTimestampQuery allocates a GPU timestamp query scoped to cx. Returns ErrUnsupported when Device.Capabilities().TimestampQueries is false.
func (d *Device) CreateTimestampQuery(cx *core.Scope, label string) (*TimestampQuery, error) {
	if !d.alive() {
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if !d.features.TimestampQueries {
		return nil, Error{Code: ErrUnsupported, Message: "GPU timestamp queries are not supported on this device"}
	}
	id := d.nextID()
	q := &TimestampQuery{dev: d, id: id, label: label}
	q.cleanup = d.bindCleanup(cx, q)
	d.opMu.Lock()
	if d.lost.Load() {
		d.opMu.Unlock()
		q.detachOnLost()
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if d.timestampQueries == nil {
		d.timestampQueries = map[driver.GPUID]*TimestampQuery{}
	}
	d.timestampQueries[id] = q
	d.opMu.Unlock()
	return q, nil
}

// ComputePipeline is an immutable GPU compute shader pipeline.
//
// ID, Valid, Epoch, Closed and OnClose may be called from any goroutine, concurrently with Close and with a device loss or restore on the engine goroutine.
type ComputePipeline struct {
	dev         atomic.Pointer[Device]
	id          handleID
	epoch       atomic.Uint32
	desc        ComputePipelineDesc
	cacheKey    string
	retained    bool
	retainedIdx int
	cleanup     func()
	closed      atomic.Bool
	onClose     closeHooks
}

func (p *ComputePipeline) retainedSlot() *int { return &p.retainedIdx }

// ID returns the compute pipeline's numeric handle.
func (p *ComputePipeline) ID() uint64 { return uint64(p.id.Load()) }

// CacheKey returns the deterministic pipeline cache key computed from the compute pipeline's shader, bind group layouts, and math precision mode.
func (p *ComputePipeline) CacheKey() string {
	if p == nil {
		return ""
	}
	return p.cacheKey
}

// Epoch returns the device epoch this compute pipeline currently belongs to.
func (p *ComputePipeline) Epoch() uint32 {
	if p == nil {
		return 0
	}
	return p.epoch.Load()
}

// Valid reports whether p is open and bound to a live device at its current epoch.
func (p *ComputePipeline) Valid() bool {
	if p == nil || p.closed.Load() {
		return false
	}
	dev := p.dev.Load()
	return dev != nil && dev.alive() && p.epoch.Load() == dev.generation
}

// Closed reports whether p is released for good: closed, or detached by a device loss that does not retain it. A retained compute pipeline stays open from a device loss to its restore, while Valid reports false.
func (p *ComputePipeline) Closed() bool { return p == nil || p.closed.Load() }

// OnClose registers fn to run once when p is released for good, on the goroutine that releases it, or at once when p is already released. A retained compute pipeline's device loss and restore do not run it.
func (p *ComputePipeline) OnClose(fn func()) {
	if p == nil {
		if fn != nil {
			fn()
		}
		return
	}
	p.onClose.add(&p.closed, fn)
}

func (p *ComputePipeline) detachOnLost() {
	if p == nil || p.closed.Swap(true) {
		return
	}
	p.desc = ComputePipelineDesc{}
	p.dev.Store(nil)
	unbind(&p.cleanup)
	p.onClose.run()
}

// Close releases the compute pipeline immediately. Safe to call more than once.
func (p *ComputePipeline) Close() error {
	if p == nil || p.closed.Swap(true) {
		return nil
	}
	p.desc = ComputePipelineDesc{}
	unbind(&p.cleanup)
	if dev := p.dev.Swap(nil); dev != nil {
		if p.retained {
			forgetRetained(&dev.retainedMu, &dev.retainedComputePipelines, p)
		} else {
			dev.untrackEphemeral(p)
		}
		if dev.alive() && p.epoch.Load() == dev.generation {
			dev.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyComputePipeline, ID: p.id.Load()})
		}
	}
	p.onClose.run()
	return nil
}

// --- Resource constructors with synchronous validation ---

// CreateBuffer allocates a retained GPU buffer scoped to cx.
func (d *Device) CreateBuffer(cx *core.Scope, desc BufferDesc) (*Buffer, error) {
	if !d.alive() {
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if desc.Usage == 0 {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "buffer requires at least one Usage flag"}
	}
	if desc.Usage&UsageStorage != 0 && !d.features.StorageBuffers {
		return nil, Error{Code: ErrUnsupported, Message: "storage buffers are not supported on this device"}
	}
	size := cmp.Or(desc.Size, uint64(len(desc.Data)))
	if size == 0 {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "buffer size must be greater than zero"}
	}
	if uint64(len(desc.Data)) > size {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "buffer initial Data exceeds Size"}
	}
	if d.limits.MaxBufferSize > 0 && size > d.limits.MaxBufferSize {
		return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("buffer size %d exceeds limit %d", size, d.limits.MaxBufferSize)}
	}
	id := d.nextID()
	dataCopy := slices.Clone(desc.Data)
	dd := driver.GPUBufferDesc{
		Label: debugLabel(desc.Label),
		Size:  size,
		Usage: driver.GPUBufferUsage(desc.Usage),
		Data:  dataCopy,
	}
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateBuffer, ID: id, Buffer: &dd})
	retained := desc.Retained || d.retainResources
	var shadow []byte
	if retained {
		shadow = make([]byte, size)
		copy(shadow, desc.Data)
	}
	buf := &Buffer{
		label:       desc.Label,
		usage:       desc.Usage,
		retained:    retained,
		retainedIdx: -1,
		shadow:      shadow,
	}
	buf.id.Store(id)
	buf.size.Store(size)
	buf.dev.Store(d)
	buf.epoch.Store(d.generation)
	buf.cleanup = d.bindCleanup(cx, buf)
	if retained {
		keepRetained(&d.retainedMu, &d.retainedBuffers, buf)
	} else {
		d.trackEphemeral(buf)
	}
	return buf, nil
}

// CreateTexture allocates a retained GPU texture scoped to cx.
func (d *Device) CreateTexture(cx *core.Scope, desc TextureDesc) (*Texture, error) {
	if !d.alive() {
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if desc.Width == 0 || desc.Height == 0 {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "texture width and height must be positive"}
	}
	if desc.Format == FormatUndefined {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "texture format must be specified"}
	}
	if desc.Usage == 0 {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "texture requires at least one Usage flag"}
	}
	if desc.Usage&TextureStorageBinding != 0 && !d.features.StorageTextures {
		return nil, Error{Code: ErrUnsupported, Message: "storage textures are not supported on this device"}
	}
	if desc.Dimension == Dim3D {
		if !d.SupportsTexture3D() {
			return nil, Error{Code: ErrUnsupported, Message: "3D textures are not supported on this device"}
		}
		if desc.Depth == 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "3D texture depth must be positive"}
		}
		if desc.Layers > 1 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("3D texture cannot have multiple array layers, got %d", desc.Layers)}
		}
		if desc.Format.IsDepthStencil() {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "3D textures do not support depth or stencil formats"}
		}
		if desc.Format.IsCompressed() {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "3D textures do not support compressed formats"}
		}
		if desc.Width > d.limits.MaxTextureDimension3D || desc.Height > d.limits.MaxTextureDimension3D || desc.Depth > d.limits.MaxTextureDimension3D {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("3D texture %dx%dx%d exceeds limit %d", desc.Width, desc.Height, desc.Depth, d.limits.MaxTextureDimension3D)}
		}
	} else {
		if desc.Depth > 1 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("Depth %d is only valid for Dim3D textures", desc.Depth)}
		}
		if d.limits.MaxTextureDimension2D > 0 && (desc.Width > d.limits.MaxTextureDimension2D || desc.Height > d.limits.MaxTextureDimension2D) {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("texture %dx%d exceeds limit %d", desc.Width, desc.Height, d.limits.MaxTextureDimension2D)}
		}
	}
	if desc.Format.IsCompressed() {
		if !d.SupportsCompressedFormat(desc.Format) {
			return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("compressed texture format %s is not supported on this device", desc.Format)}
		}
		if desc.Usage&TextureRenderAttachment != 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "compressed textures cannot have TextureRenderAttachment usage"}
		}
		if desc.SampleCount > 1 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "compressed textures cannot be multisampled"}
		}
		bw, bh := desc.Format.BlockSize()
		if bw == 0 || bh == 0 || desc.Width%bw != 0 || desc.Height%bh != 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("compressed texture dimensions %dx%d must be multiples of block size %dx%d", desc.Width, desc.Height, bw, bh)}
		}
	}
	if desc.Layers == 0 {
		if desc.Dimension == DimCube {
			desc.Layers = 6
		} else {
			desc.Layers = 1
		}
	}
	switch desc.Dimension {
	case Dim2D:
		if desc.Layers != 1 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("2D texture must have 1 layer, got %d (use Dim2DArray)", desc.Layers)}
		}
	case DimCube:
		if desc.Width != desc.Height {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("cubemap texture must be square, got %dx%d", desc.Width, desc.Height)}
		}
		if desc.Layers != 6 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("cubemap texture must have 6 layers, got %d", desc.Layers)}
		}
	case Dim2DArray:
		if d.limits.MaxTextureArrayLayers > 0 && desc.Layers > d.limits.MaxTextureArrayLayers {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("texture array layers %d exceed limit %d", desc.Layers, d.limits.MaxTextureArrayLayers)}
		}
	case Dim3D:
	default:
		return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("unsupported texture dimension %d", desc.Dimension)}
	}
	if desc.MipLevels == 0 {
		desc.MipLevels = 1
	}
	if desc.Dimension == Dim3D {
		if maxMips := MaxMipLevels3D(desc.Width, desc.Height, desc.Depth); desc.MipLevels > maxMips {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("3D texture mip levels %d exceed maximum %d for %dx%dx%d", desc.MipLevels, maxMips, desc.Width, desc.Height, desc.Depth)}
		}
	} else if maxMips := MaxMipLevels(desc.Width, desc.Height); desc.MipLevels > maxMips {
		return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("texture mip levels %d exceed maximum %d for %dx%d", desc.MipLevels, maxMips, desc.Width, desc.Height)}
	}
	if desc.SampleCount <= 0 {
		desc.SampleCount = 1
	}
	if desc.SampleCount != 1 && desc.SampleCount != 4 {
		return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("unsupported texture SampleCount %d (must be 1 or 4)", desc.SampleCount)}
	}
	if desc.SampleCount == 4 {
		if !d.features.MSAA4x {
			return nil, Error{Code: ErrUnsupported, Message: "4x MSAA textures are not supported on this device"}
		}
		if desc.Dimension != Dim2D || desc.MipLevels != 1 || desc.Layers != 1 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "MSAA textures must be single-layer Dim2D with MipLevels == 1"}
		}
		if desc.Usage&TextureRenderAttachment == 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "MSAA textures require TextureRenderAttachment usage"}
		}
	}
	if !d.SupportsFormat(desc.Format) {
		return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("texture format %s is not supported on this device", desc.Format)}
	}
	if driver.GPUTextureFormat(desc.Format).IsExtended() {
		var want FormatUsage
		if desc.Usage&TextureSampled != 0 {
			want |= FormatUsageSampled
		}
		if desc.Usage&TextureRenderAttachment != 0 {
			want |= FormatUsageRenderable
		}
		if desc.SampleCount > 1 {
			want |= FormatUsageMultisampled
		}
		if missing := d.missingFormatUsage(desc.Format, want); missing != "" {
			return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("%s textures cannot be %s on this device", desc.Format, missing)}
		}
	}
	lbl := debugLabel(desc.Label)
	desc.Label = lbl
	id := d.nextID()
	dd := driver.GPUTextureDesc{
		Label:       lbl,
		Dimension:   driver.GPUTextureDimension(desc.Dimension),
		Width:       desc.Width,
		Height:      desc.Height,
		Depth:       desc.Depth,
		Layers:      desc.Layers,
		MipLevels:   desc.MipLevels,
		SampleCount: desc.SampleCount,
		Format:      driver.GPUTextureFormat(desc.Format),
		Usage:       driver.GPUTextureUsage(desc.Usage),
	}
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateTexture, ID: id, Texture: &dd})
	retained := desc.Retained || d.retainResources
	tex := &Texture{desc: desc, retained: retained, retainedIdx: -1}
	tex.id.Store(id)
	tex.dev.Store(d)
	tex.epoch.Store(d.generation)
	tex.cleanup = d.bindCleanup(cx, tex)
	if retained {
		keepRetained(&d.retainedMu, &d.retainedTextures, tex)
	} else {
		d.trackEphemeral(tex)
	}
	return tex, nil
}

// CreateTextureFromImage allocates a 2D texture from an ImageSource with Pixels, Compressed, or KTX2 Data and uploads its contents.
// For Compressed (or KTX2 Data), if desc.Format is FormatUndefined and the device supports the compressed format, all mip levels are uploaded directly; if desc.Format is uncompressed or the device lacks the compressed format, level 0 is decoded to RGBA once. A BC6H HDR image on a device without it returns ErrUnsupported unless desc.Format names the uncompressed format to decode it to.
// An uncompressed desc.Format must be one an 8-bit RGBA image converts to: the 8-bit RGBA and BGRA formats store its bytes, and FormatRGBA16Float and FormatRGBA32Float the values it samples to (linear for an sRGB compressed format, the HDR values of a BC6H one, which the 8-bit formats clamp to [0, 1], and the full precision of a BC4, BC5 or EAC one). Other formats return ErrInvalidDescriptor.
func (d *Device) CreateTextureFromImage(cx *core.Scope, src core.ImageSource, desc TextureDesc) (*Texture, error) {
	comp := src.Compressed
	if comp == nil && driver.IsKTX2(src.Data) {
		parsed, err := driver.ParseKTX2(src.Data)
		if err != nil {
			return nil, Error{Code: ErrInvalidDescriptor, Message: err.Error()}
		}
		comp = parsed
	}
	if comp != nil {
		compFmt := TextureFormat(driver.CompressedGPUFormat(comp.Format))
		if !compFmt.IsCompressed() || comp.Width == 0 || comp.Height == 0 || comp.LevelCount() == 0 {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromImage: invalid CompressedImage"}
		}
		if desc.Width == 0 {
			desc.Width = comp.Width
		}
		if desc.Height == 0 {
			desc.Height = comp.Height
		}
		if desc.Usage == 0 {
			desc.Usage = TextureSampled | TextureCopyDst
		}
		useCompressed := false
		if desc.Format == FormatUndefined {
			if d.SupportsCompressedFormat(compFmt) {
				desc.Format = compFmt
				useCompressed = true
			} else if compFmt == FormatBC6HRGBUfloat || compFmt == FormatBC6HRGBFloat {
				// The RGBA8 fallback would clip an HDR texture to [0, 1] without a word, so BC6H needs the format itself.
				return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("CreateTextureFromImage: %s needs Features.TextureCompressionBC; pass desc.Format FormatRGBA16Float to decode it, or FormatRGBA8Unorm to clamp it to [0, 1]", compFmt)}
			} else if compFmt.IsSRGB() {
				desc.Format = FormatRGBA8UnormSRGB
			} else {
				desc.Format = FormatRGBA8Unorm
			}
		} else if desc.Format.IsCompressed() {
			if desc.Format != compFmt {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("CreateTextureFromImage: descriptor format %s does not match compressed image format %s", desc.Format, compFmt)}
			}
			useCompressed = true
		}
		if useCompressed {
			if desc.MipLevels == 0 {
				desc.MipLevels = uint32(comp.LevelCount())
			}
			tex, err := d.CreateTexture(cx, desc)
			if err != nil {
				return nil, err
			}
			n := min(int(desc.MipLevels), comp.LevelCount())
			for i := range n {
				lv, ok := comp.Level(i)
				if !ok {
					break
				}
				d.WriteTexture(tex, TextureCopy{Texture: tex, MipLevel: uint32(i)}, slices.Clone(lv.Data), DataLayout{BytesPerRow: lv.BytesPerRow})
			}
			return tex, nil
		}
		if !imageTextureFormat(desc.Format) {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("CreateTextureFromImage: %s image decodes to 8-bit RGBA, which has no conversion to %s", compFmt, desc.Format)}
		}
		if driver.GPUTextureFormat(compFmt).DecodesToFloats() && (desc.Format == FormatRGBA16Float || desc.Format == FormatRGBA32Float) {
			// The RGBA8 decode below would clip or round what a float texture holds.
			texels, w, h, err := driver.DecodeCompressedImageToFloats(comp)
			if err != nil {
				return nil, Error{Code: ErrInvalidDescriptor, Message: err.Error()}
			}
			tex, err := d.CreateTexture(cx, desc)
			if err != nil {
				return nil, err
			}
			d.writeFloatTexels(tex, texels, w, h)
			return tex, nil
		}
		rgba, err := driver.DecodeCompressedImageToRGBA(comp)
		if err != nil {
			return nil, Error{Code: ErrInvalidDescriptor, Message: err.Error()}
		}
		tex, err := d.CreateTexture(cx, desc)
		if err != nil {
			return nil, err
		}
		d.writeImageTexels(tex, rgba, compFmt.IsSRGB())
		return tex, nil
	}
	if src.Pixels == nil {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromImage requires ImageSource.Pixels or ImageSource.Compressed"}
	}
	if desc.Format.IsCompressed() {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromImage requires an uncompressed format"}
	}
	if desc.Format != FormatUndefined && !imageTextureFormat(desc.Format) {
		return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("CreateTextureFromImage: an 8-bit RGBA image has no conversion to %s", desc.Format)}
	}
	b := src.Pixels.Bounds()
	if desc.Width == 0 {
		desc.Width = uint32(b.Dx())
	}
	if desc.Height == 0 {
		desc.Height = uint32(b.Dy())
	}
	if desc.Format == FormatUndefined {
		desc.Format = FormatRGBA8Unorm
	}
	if desc.Usage == 0 {
		desc.Usage = TextureSampled | TextureCopyDst
	}
	tex, err := d.CreateTexture(cx, desc)
	if err != nil {
		return nil, err
	}
	d.writeImageTexels(tex, src.Pixels, false)
	return tex, nil
}

// imageTextureFormat reports whether CreateTextureFromImage can convert an 8-bit RGBA image to format.
func imageTextureFormat(format TextureFormat) bool {
	switch format {
	case FormatRGBA8Unorm, FormatRGBA8UnormSRGB, FormatBGRA8Unorm, FormatBGRA8UnormSRGB, FormatRGBA16Float, FormatRGBA32Float:
		return true
	}
	return false
}

// writeImageTexels uploads img to mip 0 of tex in tex's format, which imageTextureFormat accepts: 8-bit formats get its bytes, and float formats its values, linearized when srgb reports that its bytes are sRGB-encoded, so they sample as an sRGB texture of those bytes does.
func (d *Device) writeImageTexels(tex *Texture, img *image.RGBA, srgb bool) {
	format := tex.desc.Format
	if !format.IsFloat() {
		d.WriteTextureRGBA(tex, 0, 0, img)
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	bpp := int(driver.GPUTextureFormat(format).BytesPerPixel())
	out := make([]byte, w*h*bpp)
	for y := range h {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := range w {
			px, dst := row[x*4:x*4+4], out[(y*w+x)*bpp:]
			c := [4]float32{float32(px[0]) / 255, float32(px[1]) / 255, float32(px[2]) / 255, float32(px[3]) / 255}
			if srgb {
				for i := range 3 {
					c[i] = float32(colorspace.Linearize(float64(c[i])))
				}
			}
			driver.EncodeGPUReadbackPixel(dst, driver.GPUTextureFormat(format), c)
		}
	}
	d.WriteTextureRegion(TextureWrite{Texture: tex, Width: uint32(w), Height: uint32(h)}, out, DataLayout{BytesPerRow: uint32(w * bpp), RowsPerImage: uint32(h)})
}

// writeFloatTexels uploads the w by h linear RGBA texels to mip 0 of tex, an RGBA16Float or RGBA32Float texture.
func (d *Device) writeFloatTexels(tex *Texture, texels []float32, w, h uint32) {
	format := driver.GPUTextureFormat(tex.desc.Format)
	bpp := int(format.BytesPerPixel())
	out := make([]byte, len(texels)/4*bpp)
	for i := range len(texels) / 4 {
		driver.EncodeGPUReadbackPixel(out[i*bpp:], format, [4]float32(texels[i*4:]))
	}
	d.WriteTextureRegion(TextureWrite{Texture: tex, Width: w, Height: h}, out, DataLayout{BytesPerRow: w * uint32(bpp), RowsPerImage: h})
}

// CreateTextureFromSource asynchronously loads and decodes src with the
// platform's image decoder (ImageBitmap on the web, CGImageSource on Apple,
// BitmapFactory on Android, imagedecode on Windows and Linux) and invokes done
// with the resulting 2D Texture as described on Device. Sources with Pixels
// upload synchronously.
//
// Set TextureDesc.Format to FormatRGBA8Unorm (default when FormatUndefined) or
// FormatRGBA8UnormSRGB (or BGRA8 equivalents where supported), TextureDesc.AlphaMode
// to AlphaPremultiplied (default) or AlphaStraight, and TextureDesc.GenerateMipmaps
// to build mip levels from the decoded image. Fetch and decode failures wrap
// core.ImageNetwork and core.ImageDecode.
func (d *Device) CreateTextureFromSource(cx *core.Scope, src core.ImageSource, desc TextureDesc, done func(*Texture, error)) {
	if done == nil {
		return
	}
	if !d.alive() {
		done(nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"})
		return
	}
	if src.Empty() {
		done(nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromSource requires a non-empty ImageSource"})
		return
	}
	if src.Offscreen != nil {
		done(nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromSource does not support OffscreenCanvas sources"})
		return
	}
	if desc.Dimension != Dim2D {
		done(nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromSource requires Dim2D texture dimension"})
		return
	}
	if desc.Layers > 1 {
		done(nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("CreateTextureFromSource requires single-layer 2D texture, got %d layers", desc.Layers)})
		return
	}
	if desc.Depth > 1 {
		done(nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromSource does not support 3D textures"})
		return
	}
	if desc.SampleCount > 1 {
		done(nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromSource does not support multisampled textures"})
		return
	}
	if desc.Format == FormatUndefined {
		desc.Format = FormatRGBA8Unorm
	}
	switch desc.Format {
	case FormatRGBA8Unorm, FormatRGBA8UnormSRGB, FormatBGRA8Unorm, FormatBGRA8UnormSRGB:
	default:
		done(nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("CreateTextureFromSource does not support texture format %s", desc.Format)})
		return
	}
	if !d.SupportsFormat(desc.Format) {
		done(nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("texture format %s is not supported on this device", desc.Format)})
		return
	}
	if desc.Usage == 0 {
		desc.Usage = TextureSampled | TextureCopyDst
	}
	if desc.Usage&TextureStorageBinding != 0 && !d.features.StorageTextures {
		done(nil, Error{Code: ErrUnsupported, Message: "storage textures are not supported on this device"})
		return
	}

	if src.Pixels != nil {
		b := src.Pixels.Bounds()
		if b.Dx() <= 0 || b.Dy() <= 0 {
			done(nil, Error{Code: ErrInvalidDescriptor, Message: "CreateTextureFromSource requires non-empty ImageSource.Pixels"})
			return
		}
		if desc.Width == 0 {
			desc.Width = uint32(b.Dx())
		}
		if desc.Height == 0 {
			desc.Height = uint32(b.Dy())
		}
		if desc.GenerateMipmaps && desc.MipLevels == 0 {
			desc.MipLevels = MaxMipLevels(desc.Width, desc.Height)
		}
		tex, err := d.CreateTexture(cx, desc)
		if err != nil {
			done(nil, err)
			return
		}
		uploadImg := preparePixelsForTexture(src.Pixels, desc.AlphaMode)
		d.WriteTextureRGBA(tex, 0, 0, uploadImg)
		if desc.GenerateMipmaps && tex.desc.MipLevels > 1 {
			if d.features.MipmapGeneration {
				_ = d.GenerateMipmaps(tex)
			} else {
				chain := GenerateMipChainRGBA(uploadImg, tex.desc.MipLevels)
				for lvl := 1; lvl < len(chain); lvl++ {
					d.WriteTextureRGBA(tex, uint32(lvl), 0, chain[lvl])
				}
			}
		}
		done(tex, nil)
		return
	}

	prepared, err := core.PrepareImageSource(cx, src)
	if err != nil {
		done(nil, err)
		return
	}
	lbl := debugLabel(desc.Label)
	desc.Label = lbl
	desc.Dimension = Dim2D
	desc.Layers = 1
	desc.SampleCount = 1

	id := d.nextID()
	reqID := textureSourceIDGen.Add(1)
	wireSrc := prepared
	if len(wireSrc.Data) > 0 {
		wireSrc.Data = slices.Clone(wireSrc.Data)
	}
	d.opMu.Lock()
	d.textureSources[reqID] = pendingTextureSource{
		id:   id,
		cx:   cx,
		desc: desc,
		src:  wireSrc,
		done: done,
	}
	d.pendingOps = append(d.pendingOps, driver.GPUResourceOp{
		Kind: driver.GPUOpCreateTextureFromSource,
		ID:   id,
		TextureSource: &driver.GPUTextureSourceDesc{
			RequestID:       reqID,
			Source:          wireSrc,
			Label:           lbl,
			Format:          driver.GPUTextureFormat(desc.Format),
			Usage:           driver.GPUTextureUsage(desc.Usage),
			MipLevels:       desc.MipLevels,
			GenerateMipmaps: desc.GenerateMipmaps,
			AlphaMode:       driver.GPUAlphaMode(desc.AlphaMode),
		},
	})
	d.opMu.Unlock()
	d.flushOpsOnly()
}

func preparePixelsForTexture(src *image.RGBA, alpha AlphaMode) *image.RGBA {
	if alpha == AlphaPremultiplied {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			si := src.PixOffset(b.Min.X+x, b.Min.Y+y)
			di := out.PixOffset(x, y)
			r, g, bl, a := src.Pix[si+0], src.Pix[si+1], src.Pix[si+2], src.Pix[si+3]
			if alpha == AlphaStraight && a > 0 && a < 255 {
				r = uint8(min((uint32(r)*255+uint32(a)/2)/uint32(a), 255))
				g = uint8(min((uint32(g)*255+uint32(a)/2)/uint32(a), 255))
				bl = uint8(min((uint32(bl)*255+uint32(a)/2)/uint32(a), 255))
			}
			out.Pix[di+0] = r
			out.Pix[di+1] = g
			out.Pix[di+2] = bl
			out.Pix[di+3] = a
		}
	}
	return out
}

// CreateRenderTarget allocates an offscreen render target (color-only, color+depth, depth-only shadow map, or depth/stencil) whose attachments can be rendered to and sampled by subsequent passes, scoped to cx. With SampleCount 4 the color texture is multisampled and a single-sampled Resolve texture is created for sampling; pass Resolve as the color attachment's ResolveTarget (or call Encoder.ResolveTexture) to fill it.
func (d *Device) CreateRenderTarget(cx *core.Scope, desc RenderTargetDesc) (*RenderTarget, error) {
	if desc.ColorFormat == FormatUndefined && desc.DepthFormat == FormatUndefined {
		desc.ColorFormat = FormatRGBA8Unorm
	}
	samples := max(desc.SampleCount, 1)
	var colorTex, resolveTex *Texture
	closeAll := func() {
		for _, t := range []*Texture{colorTex, resolveTex} {
			if t != nil {
				_ = t.Close()
			}
		}
	}
	if desc.ColorFormat != FormatUndefined {
		if desc.ColorFormat.IsDepthStencil() {
			return nil, Error{Code: ErrInvalidDescriptor, Message: "RenderTargetDesc.ColorFormat must not be a depth or stencil format"}
		}
		colorUsage := TextureRenderAttachment | TextureSampled | TextureCopySrc
		if samples > 1 {
			colorUsage = TextureRenderAttachment
		}
		var err error
		colorTex, err = d.CreateTexture(cx, TextureDesc{
			Label:       debugLabelJoin(desc.Label, ".color"),
			Dimension:   Dim2D,
			Width:       desc.Width,
			Height:      desc.Height,
			SampleCount: samples,
			Format:      desc.ColorFormat,
			Usage:       colorUsage,
			Retained:    desc.Retained,
		})
		if err != nil {
			return nil, err
		}
		if samples > 1 {
			resolveTex, err = d.CreateTexture(cx, TextureDesc{
				Label:     debugLabelJoin(desc.Label, ".resolve"),
				Dimension: Dim2D,
				Width:     desc.Width,
				Height:    desc.Height,
				Format:    desc.ColorFormat,
				Usage:     TextureRenderAttachment | TextureSampled | TextureCopySrc,
				Retained:  desc.Retained,
			})
			if err != nil {
				closeAll()
				return nil, err
			}
		}
	}
	var depthTex *Texture
	if desc.DepthFormat != FormatUndefined {
		if !desc.DepthFormat.IsDepthStencil() {
			closeAll()
			return nil, Error{Code: ErrInvalidDescriptor, Message: "RenderTargetDesc.DepthFormat must be a depth or stencil format"}
		}
		depthUsage := TextureRenderAttachment | TextureSampled | TextureCopySrc
		if samples > 1 {
			depthUsage = TextureRenderAttachment
		}
		var err error
		depthTex, err = d.CreateTexture(cx, TextureDesc{
			Label:       debugLabelJoin(desc.Label, ".depth"),
			Dimension:   Dim2D,
			Width:       desc.Width,
			Height:      desc.Height,
			SampleCount: samples,
			Format:      desc.DepthFormat,
			Usage:       depthUsage,
			Retained:    desc.Retained,
		})
		if err != nil {
			closeAll()
			return nil, err
		}
	}
	return &RenderTarget{Color: colorTex, Resolve: resolveTex, Depth: depthTex, Width: desc.Width, Height: desc.Height}, nil
}

// CreateSampler allocates a retained GPU sampler scoped to cx.
func (d *Device) CreateSampler(cx *core.Scope, desc SamplerDesc) (*Sampler, error) {
	if !d.alive() {
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if desc.MinLOD < 0 {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "sampler MinLOD must be non-negative"}
	}
	if desc.MaxLOD < 0 {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "sampler MaxLOD must be non-negative"}
	}
	if desc.MaxLOD == 0 {
		desc.MaxLOD = 32.0
	}
	if desc.MaxLOD < desc.MinLOD {
		return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("sampler MaxLOD (%g) must be >= MinLOD (%g)", desc.MaxLOD, desc.MinLOD)}
	}
	lbl := debugLabel(desc.Label)
	desc.Label = lbl
	id := d.nextID()
	dd := driver.GPUSamplerDesc{
		Label:         lbl,
		MinFilter:     driver.GPUFilterMode(desc.MinFilter),
		MagFilter:     driver.GPUFilterMode(desc.MagFilter),
		MipmapFilter:  driver.GPUFilterMode(desc.MipmapFilter),
		AddressU:      driver.GPUAddressMode(desc.AddressU),
		AddressV:      driver.GPUAddressMode(desc.AddressV),
		AddressW:      driver.GPUAddressMode(desc.AddressW),
		MinLOD:        desc.MinLOD,
		MaxLOD:        desc.MaxLOD,
		Compare:       driver.GPUCompareFunc(desc.Compare),
		MaxAnisotropy: desc.MaxAnisotropy,
	}
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateSampler, ID: id, Sampler: &dd})
	retained := desc.Retained || d.retainResources
	s := &Sampler{desc: desc, retained: retained, retainedIdx: -1}
	s.dev.Store(d)
	s.id.Store(id)
	s.epoch.Store(d.generation)
	s.cleanup = d.bindCleanup(cx, s)
	if retained {
		keepRetained(&d.retainedMu, &d.retainedSamplers, s)
	} else {
		d.trackEphemeral(s)
	}
	return s, nil
}

// CreateBindGroupLayout defines the binding schema for one @group(G) slot.
func (d *Device) CreateBindGroupLayout(cx *core.Scope, entries []BindGroupLayoutEntry) (*BindGroupLayout, error) {
	return d.CreateBindGroupLayoutDesc(cx, BindGroupLayoutDesc{Entries: entries})
}

// CreateBindGroupLayoutDesc defines a labeled binding schema for one @group(G) slot.
func (d *Device) CreateBindGroupLayoutDesc(cx *core.Scope, desc BindGroupLayoutDesc) (*BindGroupLayout, error) {
	if !d.alive() {
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	entries := desc.Entries
	var seen map[uint32]int
	if len(entries) > 8 {
		seen = make(map[uint32]int, len(entries))
	}
	dEntries := make([]driver.GPUBindGroupLayoutEntry, len(entries))
	for i, e := range entries {
		if seen != nil {
			if _, dup := seen[e.Binding]; dup {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("duplicate binding %d in BindGroupLayout", e.Binding)}
			}
			seen[e.Binding] = i
		} else {
			for j := range i {
				if entries[j].Binding == e.Binding {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("duplicate binding %d in BindGroupLayout", e.Binding)}
				}
			}
		}
		if e.HasDynamicOffset && e.Type != BindingUniform && e.Type != BindingStorageRead {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d HasDynamicOffset is only valid for uniform or storage buffer bindings", e.Binding)}
		}
		if (e.Type == BindingStorage || e.Type == BindingStorageRead) && !d.features.StorageBuffers {
			return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("binding %d requires storage buffers, which are unsupported on this device", e.Binding)}
		}
		if e.Type == BindingStorage && !d.features.Compute {
			return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("binding %d requires read/write storage buffers, which require compute support", e.Binding)}
		}
		if e.Type == BindingStorageTexture && !d.features.StorageTextures {
			return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("binding %d requires storage textures, which are unsupported on this device", e.Binding)}
		}
		if e.Type == BindingAccelerationStructure && !d.features.RayQuery {
			return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("binding %d requires ray queries, which are unsupported on this device", e.Binding)}
		}
		if e.Visibility == StageCompute && !d.features.Compute {
			return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("binding %d targets compute stage, which is unsupported on this device", e.Binding)}
		}
		if e.ViewDimension > ViewDim3D {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d has invalid ViewDimension %d", e.Binding, e.ViewDimension)}
		}
		if e.ViewDimension != ViewDimAny && e.Type != BindingTexture && e.Type != BindingStorageTexture {
			return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d sets ViewDimension, which only texture and storage texture bindings take", e.Binding)}
		}
		vis := e.Visibility
		if vis == 0 {
			vis = StageAll
		}
		dEntries[i] = driver.GPUBindGroupLayoutEntry{
			Binding:          e.Binding,
			Visibility:       driver.GPUShaderStageFlags(vis),
			Type:             driver.GPUBindingType(e.Type),
			HasDynamicOffset: e.HasDynamicOffset,
		}
	}
	id := d.nextID()
	dd := driver.GPUBindGroupLayoutDesc{Label: debugLabel(desc.Label), Entries: dEntries}
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroupLayout, ID: id, BindGroupLayout: &dd})
	l := &BindGroupLayout{
		entries:     slices.Clone(entries),
		entryIndex:  seen,
		label:       desc.Label,
		retained:    desc.Retained || d.retainResources,
		retainedIdx: -1,
	}
	l.dev.Store(d)
	l.id.Store(id)
	l.epoch.Store(d.generation)
	l.cleanup = d.bindCleanup(cx, l)
	keepRetained(&d.retainedMu, &d.retainedLayouts, l)
	return l, nil
}

// viewDimensionOf returns the view dimension a texture of dimension dim binds as.
func viewDimensionOf(dim TextureDimension) TextureViewDimension {
	switch dim {
	case Dim2DArray:
		return ViewDim2DArray
	case DimCube:
		return ViewDimCube
	case Dim3D:
		return ViewDim3D
	default:
		return ViewDim2D
	}
}

// shaderViewDimension returns the view dimension a shader texture type declares, or ViewDimAny for one it cannot tell.
func shaderViewDimension(t shaderir.BasicType) TextureViewDimension {
	switch t {
	case shaderir.Texture2D, shaderir.TextureDepth2D, shaderir.TextureMultisampled2D, shaderir.TextureStorage2D:
		return ViewDim2D
	case shaderir.Texture2DArray:
		return ViewDim2DArray
	case shaderir.TextureCube:
		return ViewDimCube
	case shaderir.Texture3D, shaderir.TextureStorage3D:
		return ViewDim3D
	default:
		return ViewDimAny
	}
}

// checkTextureViewDimension refuses tex for layout entry le when le declares a ViewDimension that tex's Dimension does not bind as.
func checkTextureViewDimension(le BindGroupLayoutEntry, tex *Texture) error {
	if le.ViewDimension == ViewDimAny {
		return nil
	}
	if got := viewDimensionOf(tex.desc.Dimension); got != le.ViewDimension {
		return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d declares a %s texture but texture %q is %s", le.Binding, le.ViewDimension, tex.desc.Label, got)}
	}
	return nil
}

// checkShaderViewDimensions refuses a pipeline whose shaders declare, at a binding where one of layouts sets a ViewDimension, a texture type of another dimension.
func checkShaderViewDimensions(layouts []*BindGroupLayout, programs ...*shaderir.Program) error {
	for _, ir := range programs {
		if ir == nil {
			continue
		}
		for _, b := range ir.Bindings {
			if (b.Kind != shaderir.BindingTexture && b.Kind != shaderir.BindingStorageTexture) || int(b.Group) >= len(layouts) {
				continue
			}
			for _, le := range layouts[b.Group].entries {
				if le.Binding != b.Binding || le.ViewDimension == ViewDimAny {
					continue
				}
				if got := shaderViewDimension(b.Type.Main); got != ViewDimAny && got != le.ViewDimension {
					return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("@group(%d) @binding(%d) %s is a %s texture in the shader but its BindGroupLayout declares %s", b.Group, b.Binding, b.Name, got, le.ViewDimension)}
				}
			}
		}
	}
	return nil
}

// CreateBindGroup binds resources matching layout, scoped to cx.
func (d *Device) CreateBindGroup(cx *core.Scope, layout *BindGroupLayout, entries []BindGroupEntry) (*BindGroup, error) {
	return d.CreateBindGroupDesc(cx, BindGroupDesc{Layout: layout, Entries: entries})
}

// CreateBindGroupDesc binds resources matching desc.Layout, with an optional debug label stripped in release builds, scoped to cx.
func (d *Device) CreateBindGroupDesc(cx *core.Scope, desc BindGroupDesc) (*BindGroup, error) {
	if !d.alive() {
		return nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	layout := desc.Layout
	entries := desc.Entries
	if layout != nil && (layout.closed.Load() || layout.dev.Load() != d) {
		return nil, Error{Code: ErrInvalidDescriptor, Message: "BindGroupLayout belongs to another or closed device"}
	}
	dEntries := make([]driver.GPUBindGroupEntry, len(entries))
	for i, e := range entries {
		var le BindGroupLayoutEntry
		var hasLE bool
		if layout != nil {
			le, hasLE = layout.lookupEntry(e.Binding)
			if !hasLE {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d not present in BindGroupLayout", e.Binding)}
			}
			switch le.Type {
			case BindingUniform, BindingStorageRead, BindingStorage:
				if e.Buffer == nil || e.Buffer.closed.Load() || e.Buffer.dev.Load() != d {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d expects a live Buffer", e.Binding)}
				}
				if le.Type == BindingUniform && e.Buffer.usage&UsageUniform == 0 {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d buffer lacks UsageUniform", e.Binding)}
				}
				if (le.Type == BindingStorageRead || le.Type == BindingStorage) && e.Buffer.usage&UsageStorage == 0 {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d buffer lacks UsageStorage", e.Binding)}
				}
				if e.Offset > e.Buffer.size.Load() {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d buffer offset out of range", e.Binding)}
				}
				if le.Type == BindingUniform {
					if d.limits.MinUniformBufferAlignment > 0 && e.Offset%uint64(d.limits.MinUniformBufferAlignment) != 0 {
						return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d uniform buffer offset %d is not aligned to %d bytes", e.Binding, e.Offset, d.limits.MinUniformBufferAlignment)}
					}
					bindSize := e.Size
					if bindSize == 0 {
						bindSize = e.Buffer.size.Load() - e.Offset
					}
					if d.limits.MaxUniformBufferSize > 0 {
						if e.Size > 0 && bindSize > d.limits.MaxUniformBufferSize {
							return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d uniform range size %d exceeds limit %d", e.Binding, bindSize, d.limits.MaxUniformBufferSize)}
						}
						if e.Size == 0 && !le.HasDynamicOffset && bindSize > d.limits.MaxUniformBufferSize {
							return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d uniform buffer size %d exceeds limit %d (set Size with HasDynamicOffset for ring buffers)", e.Binding, bindSize, d.limits.MaxUniformBufferSize)}
						}
					}
				}
				if e.Size > 0 && e.Offset+e.Size > e.Buffer.size.Load() {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d buffer range out of bounds", e.Binding)}
				}
				if (le.Type == BindingStorageRead || le.Type == BindingStorage) && d.limits.MaxStorageBufferBindingSize > 0 {
					bindSize := e.Size
					if bindSize == 0 {
						bindSize = e.Buffer.size.Load() - e.Offset
					}
					if bindSize > d.limits.MaxStorageBufferBindingSize {
						return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d storage range %d exceeds limit %d", e.Binding, bindSize, d.limits.MaxStorageBufferBindingSize)}
					}
				}
			case BindingTexture:
				if e.Texture == nil || e.Texture.closed.Load() || e.Texture.dev.Load() != d {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d expects a live Texture", e.Binding)}
				}
				if e.Texture.desc.Usage&TextureSampled == 0 {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d texture lacks TextureSampled usage", e.Binding)}
				}
				if err := checkTextureViewDimension(le, e.Texture); err != nil {
					return nil, err
				}
			case BindingStorageTexture:
				if e.Texture == nil || e.Texture.closed.Load() || e.Texture.dev.Load() != d {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d expects a live storage Texture", e.Binding)}
				}
				if e.Texture.desc.Usage&TextureStorageBinding == 0 {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d texture lacks TextureStorageBinding", e.Binding)}
				}
				if err := checkTextureViewDimension(le, e.Texture); err != nil {
					return nil, err
				}
			case BindingSampler:
				if e.Sampler == nil || e.Sampler.closed.Load() || e.Sampler.dev.Load() != d {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d expects a live Sampler", e.Binding)}
				}
				if e.Sampler.desc.Compare != CompareUndefined {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d expects a non-comparison Sampler (Compare must be CompareUndefined)", e.Binding)}
				}
			case BindingComparisonSampler:
				if e.Sampler == nil || e.Sampler.closed.Load() || e.Sampler.dev.Load() != d {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d expects a live comparison Sampler", e.Binding)}
				}
				if e.Sampler.desc.Compare == CompareUndefined {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d comparison sampler requires a non-zero Compare function", e.Binding)}
				}
			case BindingAccelerationStructure:
				if !d.features.RayQuery {
					return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("binding %d requires ray queries, which are unsupported on this device", e.Binding)}
				}
				if e.TLAS == nil || e.TLAS.closed.Load() || e.TLAS.dev.Load() != d || e.TLAS.epoch.Load() != d.generation {
					return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d expects a live TLAS", e.Binding)}
				}
			}
		}
		if e.MipLevel != 0 || e.ArrayLayer != 0 {
			if e.Texture == nil || (layout != nil && le.Type != BindingStorageTexture) {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d sets MipLevel or ArrayLayer, which only a storage-texture binding takes", e.Binding)}
			}
			if mips := max(e.Texture.desc.MipLevels, 1); e.MipLevel >= mips {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d MipLevel %d is out of range for a texture of %d mip levels", e.Binding, e.MipLevel, mips)}
			}
			if layers := max(e.Texture.desc.Layers, 1); e.ArrayLayer >= layers {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d ArrayLayer %d is out of range for a texture of %d layers", e.Binding, e.ArrayLayer, layers)}
			}
			if !d.features.StorageSubresources {
				return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("binding %d sets MipLevel or ArrayLayer, which this device does not support", e.Binding)}
			}
		}
		de := driver.GPUBindGroupEntry{Binding: e.Binding, Offset: e.Offset, Size: e.Size, MipLevel: e.MipLevel, ArrayLayer: e.ArrayLayer}
		if e.Buffer != nil {
			de.Buffer = e.Buffer.id.Load()
			if de.Size == 0 {
				de.Size = e.Buffer.size.Load() - e.Offset
				if hasLE && le.Type == BindingUniform && le.HasDynamicOffset && d.limits.MaxUniformBufferSize > 0 && de.Size > d.limits.MaxUniformBufferSize {
					de.Size = d.limits.MaxUniformBufferSize
				}
			}
		}
		if e.Texture != nil {
			de.Texture = e.Texture.id.Load()
		}
		if e.Sampler != nil {
			de.Sampler = e.Sampler.id.Load()
		}
		if e.TLAS != nil {
			if !d.features.RayQuery {
				return nil, Error{Code: ErrUnsupported, Message: fmt.Sprintf("binding %d requires ray queries, which are unsupported on this device", e.Binding)}
			}
			if e.TLAS.closed.Load() || e.TLAS.dev.Load() != d || e.TLAS.epoch.Load() != d.generation {
				return nil, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("binding %d expects a live TLAS", e.Binding)}
			}
			de.AccelerationStructure = e.TLAS.id
		}
		dEntries[i] = de
	}
	id := d.nextID()
	var layoutID driver.GPUID
	if layout != nil {
		layoutID = layout.id.Load()
	}
	dd := driver.GPUBindGroupDesc{Label: debugLabel(desc.Label), Layout: layoutID, Entries: dEntries}
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroup, ID: id, BindGroup: &dd})
	bg := &BindGroup{
		layout:      layout,
		entries:     slices.Clone(entries),
		retained:    d.retainResources,
		retainedIdx: -1,
	}
	bg.dev.Store(d)
	bg.id.Store(id)
	bg.epoch.Store(d.generation)
	bg.cleanup = d.bindCleanup(cx, bg)
	keepRetained(&d.retainedMu, &d.retainedBindGroups, bg)
	return bg, nil
}

func (m *ShaderModule) isAlternateEntry(name, first string) bool {
	return m.selectEntries != nil && name != "" && name != first
}

func (m *ShaderModule) selectShaderIR(vertex, fragment, compute string) (*shaderir.Program, error) {
	p, err := m.selectEntries(vertex, fragment, compute)
	if err != nil {
		return nil, Error{Code: ErrShaderCompile, Message: err.Error(), Cause: err}
	}
	return p, nil
}

func renderPipelineIR(vertex, fragment ShaderStage) (vs, fs *shaderir.Program, err error) {
	vm, fm := vertex.Module, fragment.Module
	vs = vm.ir
	altVertex := vm.isAlternateEntry(vertex.EntryPoint, vs.VertexEntry)
	altFragment := false
	if fm != nil {
		fs = fm.ir
		altFragment = fm.isAlternateEntry(fragment.EntryPoint, fs.FragmentEntry)
	}
	if !altVertex && !altFragment {
		return vs, fs, nil
	}

	// For a shared WGSL source the fragment must use the selected vertex's varying layout, even if the two stages name separately compiled modules. A depth-only pipeline has no fragment module and lowers the selected vertex entry alone.
	sameSource := fm != nil && (vm == fm || (vm.source != "" && vm.source == fm.source) ||
		(vm.ir != nil && fm.ir != nil && vm.ir.SourceID != (shaderir.SourceID{}) && vm.ir.SourceID == fm.ir.SourceID))
	if sameSource && vm.selectEntries != nil && fm.selectEntries != nil {
		v, f := vertex.EntryPoint, fragment.EntryPoint
		if v == "" {
			v = vs.VertexEntry
		}
		if f == "" {
			f = fs.FragmentEntry
		}
		p, err := vm.selectShaderIR(v, f, "")
		return p, p, err
	}
	if altVertex {
		vs, err = vm.selectShaderIR(vertex.EntryPoint, "", "")
		if err != nil {
			return nil, nil, err
		}
	}
	if altFragment {
		fs, err = fm.selectShaderIR("", fragment.EntryPoint, "")
	}
	return vs, fs, err
}

// errComputeOnly is what drawing on a device that runs no render passes comes to.
var errComputeOnly = Error{Code: ErrUnsupported, Message: "this device runs compute passes only: draw on one from NewHardwareRenderer or NewSoftwareRenderer"}

func (d *Device) preparePipelineDesc(desc PipelineDesc) (driver.GPUPipelineDesc, string, error) {
	if !d.alive() {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if !d.SupportsRenderPasses() {
		return driver.GPUPipelineDesc{}, "", errComputeOnly
	}
	if desc.Vertex.Module == nil || !desc.Vertex.Module.HasVertexEntry(desc.Vertex.EntryPoint) {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: "pipeline requires a valid Vertex shader stage"}
	}
	if desc.Fragment.Module != nil && !desc.Fragment.Module.HasFragmentEntry(desc.Fragment.EntryPoint) {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: "pipeline Fragment entry point not found in module"}
	}
	if d.limits.MaxVertexBuffers > 0 && uint32(len(desc.VertexBuffers)) > d.limits.MaxVertexBuffers {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: "too many vertex buffers in pipeline"}
	}
	if d.limits.MaxBindGroups > 0 && uint32(len(desc.Layouts)) > d.limits.MaxBindGroups {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: "too many bind group layouts in pipeline"}
	}
	var totalAttrs uint32
	dVBs := make([]driver.GPUVertexBufferLayout, len(desc.VertexBuffers))
	for i, vb := range desc.VertexBuffers {
		if vb.StepMode != StepVertex && vb.StepMode != StepInstance {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("vertex buffer %d has invalid StepMode %d", i, vb.StepMode)}
		}
		if vb.StepMode == StepVertex && vb.StepRate > 1 {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("vertex buffer %d StepRate %d requires StepInstance", i, vb.StepRate)}
		}
		if vb.StepRate > 1 && !d.features.InstanceStepRate {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrUnsupported, Message: fmt.Sprintf("vertex buffer %d StepRate %d needs Features.InstanceStepRate", i, vb.StepRate)}
		}
		stepRate := vb.StepRate
		if vb.StepMode == StepInstance && stepRate == 0 {
			stepRate = 1
		}
		attrs := make([]driver.GPUVertexAttribute, len(vb.Attributes))
		for j, a := range vb.Attributes {
			sz := driver.GPUVertexFormat(a.Format).ByteSize()
			if sz == 0 {
				return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("invalid vertex attribute format %d", a.Format)}
			}
			if vb.Stride > 0 && a.Offset+sz > vb.Stride {
				return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("vertex attribute at location %d exceeds buffer stride %d", a.Location, vb.Stride)}
			}
			attrs[j] = driver.GPUVertexAttribute{
				Format:   driver.GPUVertexFormat(a.Format),
				Offset:   a.Offset,
				Location: a.Location,
			}
			totalAttrs++
		}
		dVBs[i] = driver.GPUVertexBufferLayout{
			Stride:     vb.Stride,
			StepMode:   driver.GPUVertexStepMode(vb.StepMode),
			StepRate:   stepRate,
			Attributes: attrs,
		}
	}
	if d.limits.MaxVertexAttributes > 0 && totalAttrs > d.limits.MaxVertexAttributes {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: "too many vertex attributes in pipeline"}
	}

	layoutIDs := make([]driver.GPUID, len(desc.Layouts))
	for i, l := range desc.Layouts {
		if l == nil || !l.Valid() || l.dev.Load() != d {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: "pipeline BindGroupLayout is nil or invalid"}
		}
		layoutIDs[i] = l.id.Load()
	}

	samples := max(desc.SampleCount, 1)
	if samples != 1 && samples != 4 {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("unsupported pipeline SampleCount %d (must be 1 or 4)", samples)}
	}
	if samples == 4 && !d.features.MSAA4x {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrUnsupported, Message: "4x MSAA pipelines are not supported on this device"}
	}
	if uint32(len(desc.Targets)) > max(d.limits.MaxColorAttachments, 1) {
		return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("pipeline has %d color targets, exceeding limit %d", len(desc.Targets), max(d.limits.MaxColorAttachments, 1))}
	}

	dTargets := make([]driver.GPUColorTargetState, len(desc.Targets))
	for i, t := range desc.Targets {
		fmtVal := t.Format
		if fmtVal == FormatUndefined {
			fmtVal = d.surfaceFormat
		}
		if !d.SupportsFormat(fmtVal) {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrUnsupported, Message: fmt.Sprintf("color target format %s is not supported on this device", fmtVal)}
		}
		if driver.GPUTextureFormat(fmtVal).IsExtended() {
			want := FormatUsageRenderable
			if t.Blend != nil {
				want |= FormatUsageBlendable
			}
			if missing := d.missingFormatUsage(fmtVal, want); missing != "" {
				return driver.GPUPipelineDesc{}, "", Error{Code: ErrUnsupported, Message: fmt.Sprintf("color target %d: %s cannot be %s on this device", i, fmtVal, missing)}
			}
		}
		var blend *driver.GPUBlendState
		if t.Blend != nil {
			blend = &driver.GPUBlendState{
				Color: driver.GPUBlendComponent{
					SrcFactor: driver.GPUBlendFactor(t.Blend.Color.SrcFactor),
					DstFactor: driver.GPUBlendFactor(t.Blend.Color.DstFactor),
					Operation: driver.GPUBlendOperation(t.Blend.Color.Operation),
				},
				Alpha: driver.GPUBlendComponent{
					SrcFactor: driver.GPUBlendFactor(t.Blend.Alpha.SrcFactor),
					DstFactor: driver.GPUBlendFactor(t.Blend.Alpha.DstFactor),
					Operation: driver.GPUBlendOperation(t.Blend.Alpha.Operation),
				},
			}
		}
		mask := t.WriteMask
		if mask == 0 {
			mask = ColorWriteAll
		}
		dTargets[i] = driver.GPUColorTargetState{
			Format:    driver.GPUTextureFormat(fmtVal),
			Blend:     blend,
			WriteMask: driver.GPUColorWriteMask(mask),
		}
	}

	var dDS *driver.GPUDepthStencilState
	if desc.DepthStencil != nil {
		if desc.DepthStencil.Format != FormatUndefined && !desc.DepthStencil.Format.IsDepthStencil() {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrInvalidDescriptor, Message: "DepthStencil.Format must be a depth or stencil format"}
		}
		if f := desc.DepthStencil.Format; f != FormatUndefined && !d.SupportsFormat(f) {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrUnsupported, Message: fmt.Sprintf("depth/stencil format %s is not supported on this device", f)}
		}
		if desc.DepthStencil.usesStencilTest() && !d.features.StencilTest {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrUnsupported, Message: "pipeline stencil testing is not supported on this device"}
		}
		cmp := desc.DepthStencil.DepthCompare
		if cmp == CompareUndefined {
			cmp = CompareLess
		}
		dDS = &driver.GPUDepthStencilState{
			Format:       driver.GPUTextureFormat(desc.DepthStencil.Format),
			DepthWrite:   desc.DepthStencil.DepthWrite,
			DepthCompare: driver.GPUCompareFunc(cmp),
			StencilFront: driver.GPUStencilFaceState{
				Compare:     driver.GPUCompareFunc(desc.DepthStencil.StencilFront.Compare),
				FailOp:      driver.GPUStencilOperation(desc.DepthStencil.StencilFront.FailOp),
				DepthFailOp: driver.GPUStencilOperation(desc.DepthStencil.StencilFront.DepthFailOp),
				PassOp:      driver.GPUStencilOperation(desc.DepthStencil.StencilFront.PassOp),
			},
			StencilBack: driver.GPUStencilFaceState{
				Compare:     driver.GPUCompareFunc(desc.DepthStencil.StencilBack.Compare),
				FailOp:      driver.GPUStencilOperation(desc.DepthStencil.StencilBack.FailOp),
				DepthFailOp: driver.GPUStencilOperation(desc.DepthStencil.StencilBack.DepthFailOp),
				PassOp:      driver.GPUStencilOperation(desc.DepthStencil.StencilBack.PassOp),
			},
			StencilReadMask:     desc.DepthStencil.StencilReadMask,
			StencilWriteMask:    desc.DepthStencil.StencilWriteMask,
			DepthBias:           desc.DepthStencil.DepthBias,
			DepthBiasSlopeScale: desc.DepthStencil.DepthBiasSlopeScale,
			DepthBiasClamp:      desc.DepthStencil.DepthBiasClamp,
		}
	}

	vs, fs, err := renderPipelineIR(desc.Vertex, desc.Fragment)
	if err != nil {
		return driver.GPUPipelineDesc{}, "", err
	}
	if err := checkShaderViewDimensions(desc.Layouts, vs, fs); err != nil {
		return driver.GPUPipelineDesc{}, "", err
	}
	for _, ir := range []*shaderir.Program{vs, fs} {
		if ir == nil {
			continue
		}
		if ir.UsesRayQuery() && !d.features.RayQuery {
			return driver.GPUPipelineDesc{}, "", Error{Code: ErrUnsupported, Message: "ray queries are not supported on this device"}
		}
	}
	if desc.Fragment.Module != nil && fs != nil && fs.FragmentVoid {
		if len(desc.Targets) > 0 {
			return driver.GPUPipelineDesc{}, "", Error{
				Code:    ErrInvalidDescriptor,
				Message: fmt.Sprintf("void @fragment entry point %q returns no color and cannot be used with color targets", fs.FragmentEntry),
			}
		}
		if desc.DepthStencil == nil {
			return driver.GPUPipelineDesc{}, "", Error{
				Code:    ErrInvalidDescriptor,
				Message: fmt.Sprintf("void @fragment entry point %q requires a DepthStencil attachment", fs.FragmentEntry),
			}
		}
	}
	fragStage := driver.GPUShaderStage{}
	if desc.Fragment.Module != nil {
		fragStage = driver.GPUShaderStage{
			Label:      debugLabel(desc.Fragment.Module.label),
			IR:         fs,
			EntryPoint: desc.Fragment.EntryPoint,
		}
	}
	lbl := debugLabel(desc.Label)
	desc.Label = lbl
	dd := driver.GPUPipelineDesc{
		Label: lbl,
		Vertex: driver.GPUShaderStage{
			Label:      debugLabel(desc.Vertex.Module.label),
			IR:         vs,
			EntryPoint: desc.Vertex.EntryPoint,
		},
		Fragment:      fragStage,
		Layouts:       layoutIDs,
		VertexBuffers: dVBs,
		Primitive: driver.GPUPrimitiveState{
			Topology:  driver.GPUPrimitiveTopology(desc.Primitive.Topology),
			FrontFace: driver.GPUFrontFace(desc.Primitive.FrontFace),
			CullMode:  driver.GPUCullMode(desc.Primitive.CullMode),
		},
		DepthStencil: dDS,
		Targets:      dTargets,
		SampleCount:  max(desc.SampleCount, 1),
		PreciseMath:  desc.PreciseMath,
	}
	key := computePipelineCacheKey(desc, dd)
	dd.CacheKey = key
	dd.BlobCache = d.cache.driverBlobs()
	return dd, key, nil
}

// CreatePipeline compiles and validates an immutable render pipeline scoped to cx. Returns ErrUnsupported on a device where SupportsRenderPasses() is false. When a PipelineCache is attached to d, compiled target shader artifacts are reused across launches without recompilation.
func (d *Device) CreatePipeline(cx *core.Scope, desc PipelineDesc) (*Pipeline, error) {
	dd, key, err := d.preparePipelineDesc(desc)
	if err != nil {
		return nil, err
	}
	if d.cache != nil {
		art, err := compileOrLoadPipelineArtifacts(d.cache, key, dd, d.runsShaderIR())
		if err != nil {
			return nil, err
		}
		dd.CachedArtifacts = art
	}
	id := d.nextID()
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreatePipeline, ID: id, Pipeline: &dd})
	retained := desc.Retained || d.retainResources
	p := &Pipeline{
		desc:           desc,
		cacheKey:       key,
		requiredGroups: pipelineBindGroups(len(desc.Layouts), dd.Vertex.IR, dd.Fragment.IR),
		retained:       retained,
		retainedIdx:    -1,
		done:           make(chan struct{}),
	}
	p.id.Store(id)
	p.epoch.Store(d.generation)
	p.dev.Store(d)
	p.asyncClaimed.Store(true)
	p.doneOnce.Do(func() { close(p.done) })
	p.ready.Store(true)
	p.cleanup = d.bindCleanup(cx, p)
	if retained {
		keepRetained(&d.retainedMu, &d.retainedPipelines, p)
	} else {
		d.trackEphemeral(p)
	}
	return p, nil
}

// postGuaranteed schedules fn on scope when live, or invokes it immediately if scope is nil or already disposed. If scope is disposed before the posted closure executes, fn still runs once during scope cleanup so async callers never hang.
func postGuaranteed(scope *core.Scope, fn func()) {
	if fn == nil {
		return
	}
	if scope == nil || scope.Disposed() {
		fn()
		return
	}
	var once sync.Once
	var unbindFn func()
	fire := func() { once.Do(fn) }
	if driver.ScopeCleanup != nil {
		unbindFn = driver.ScopeCleanup(scope, fire)
	}
	scope.Post(func() {
		if unbindFn != nil {
			unbindFn()
		}
		fire()
	})
}

// CreatePipelineAsync validates desc synchronously and compiles target shader artifacts asynchronously off the engine goroutine without blocking frames. The returned *Pipeline starts with Ready() == false and flips to Ready() == true once compilation finishes and the pipeline is submitted to the backend; onReady then runs on the engine goroutine (or synchronously on a standalone renderer).
func (d *Device) CreatePipelineAsync(cx *core.Scope, desc PipelineDesc, onReady func(*Pipeline, error)) *Pipeline {
	postScope := cx
	if postScope == nil {
		postScope = d.scope
	}
	dd, key, err := d.preparePipelineDesc(desc)
	if err != nil {
		if onReady != nil {
			postGuaranteed(postScope, func() { onReady(nil, err) })
		}
		return nil
	}
	id := d.nextID()
	retained := desc.Retained || d.retainResources
	p := &Pipeline{
		desc:           desc,
		cacheKey:       key,
		requiredGroups: pipelineBindGroups(len(desc.Layouts), dd.Vertex.IR, dd.Fragment.IR),
		retained:       retained,
		retainedIdx:    -1,
		done:           make(chan struct{}),
		onReady:        onReady,
	}
	p.id.Store(id)
	p.epoch.Store(d.generation)
	p.dev.Store(d)
	if postScope != nil && postScope.Disposed() {
		p.closed.Store(true)
		p.finishAsync(nil, Error{Code: ErrDeviceLost, Message: "device was lost or pipeline closed during compilation"})
		return p
	}
	d.trackAsyncPipeline(p)
	if !d.alive() {
		p.closed.Store(true)
		p.finishAsync(nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"})
		return p
	}
	p.cleanup = d.bindCleanup(cx, p)
	if retained {
		keepRetained(&d.retainedMu, &d.retainedPipelines, p)
	} else {
		d.trackEphemeral(p)
	}

	cache := d.cache
	gen := d.generation
	runsIR := d.runsShaderIR()
	go func() {
		art, compileErr := compileOrLoadPipelineArtifacts(cache, key, dd, runsIR)
		lostErr := func() error {
			if compileErr != nil {
				return compileErr
			}
			return Error{Code: ErrDeviceLost, Message: "device was lost or pipeline closed during compilation"}
		}
		finish := func() {
			if p.closed.Load() || !d.alive() || gen != d.generation {
				p.finishAsync(nil, lostErr())
				return
			}
			if compileErr != nil {
				p.finishAsync(nil, compileErr)
				return
			}
			dd.CachedArtifacts = art
			d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreatePipeline, ID: p.id.Load(), Pipeline: &dd})
			d.flushOpsOnly()
			if !p.finishAsync(p, nil) && p.closed.Load() && d.alive() && gen == d.generation {
				d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpDestroyPipeline, ID: p.id.Load()})
			}
		}
		if postScope != nil {
			if postScope.Disposed() || p.closed.Load() || !d.alive() || gen != d.generation {
				p.finishAsync(nil, lostErr())
				return
			}
			postScope.Post(finish)
		} else {
			finish()
		}
	}()
	return p
}

// PrecompilePipelines compiles a batch of pipelines asynchronously ahead of first draw without blocking the engine goroutine. It returns the handles in descriptor order immediately; onDone fires once all pipelines have finished compiling (with the first error encountered, if any).
func (d *Device) PrecompilePipelines(cx *core.Scope, descs []PipelineDesc, onDone func([]*Pipeline, error)) []*Pipeline {
	postScope := cx
	if postScope == nil {
		postScope = d.scope
	}
	if len(descs) == 0 {
		if onDone != nil {
			postGuaranteed(postScope, func() { onDone(nil, nil) })
		}
		return nil
	}
	pipes := make([]*Pipeline, len(descs))
	var (
		mu        sync.Mutex
		firstErr  error
		remaining atomic.Int64
	)
	remaining.Store(int64(len(descs)))
	for i, desc := range descs {
		idx := i
		pipes[idx] = d.CreatePipelineAsync(cx, desc, func(p *Pipeline, err error) {
			mu.Lock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			if p != nil {
				pipes[idx] = p
			}
			errSnap := firstErr
			mu.Unlock()
			if remaining.Add(-1) == 0 && onDone != nil {
				onDone(slices.Clone(pipes), errSnap)
			}
		})
	}
	return pipes
}

// restoreRetainedFrom recreates all open retained resources from a previous lost Device onto d in dependency order (buffers & ring buffers -> textures -> samplers -> bind group layouts -> bind groups -> render & compute pipelines) so apps opting into retention continue rendering seamlessly after device or surface restoration.
func (d *Device) restoreRetainedFrom(prev *Device) {
	if d == nil || prev == nil || !d.alive() {
		return
	}
	prevLost := prev.lost.Load()
	prev.retainedMu.Lock()
	prevBuffers := slices.Clone(prev.retainedBuffers)
	prevRingBuffers := make([]*RingBuffer, 0, len(prev.ringBuffers))
	for rb := range prev.ringBuffers {
		prevRingBuffers = append(prevRingBuffers, rb)
	}
	prevTextures := slices.Clone(prev.retainedTextures)
	prevSamplers := slices.Clone(prev.retainedSamplers)
	prevLayouts := slices.Clone(prev.retainedLayouts)
	prevBindGroups := slices.Clone(prev.retainedBindGroups)
	prevPipelines := slices.Clone(prev.retainedPipelines)
	prevComputePipelines := slices.Clone(prev.retainedComputePipelines)
	if prevLost {
		prev.retainedBuffers = nil
		prev.ringBuffers = nil
		prev.retainedTextures = nil
		prev.retainedSamplers = nil
		prev.retainedLayouts = nil
		prev.retainedBindGroups = nil
		prev.retainedPipelines = nil
		prev.retainedComputePipelines = nil
		prev.ephemeralResources = nil
	}
	prev.retainedMu.Unlock()

	restoredBufs := map[*Buffer]bool{}
	for _, b := range prevBuffers {
		if b == nil || b.closed.Load() || !b.retained {
			if prevLost && b != nil && !b.closed.Load() {
				b.detachOnLost()
			}
			continue
		}
		id := d.nextID()
		dd := driver.GPUBufferDesc{
			Label: b.label,
			Size:  b.size.Load(),
			Usage: driver.GPUBufferUsage(b.usage),
			Data:  slices.Clone(b.shadow),
		}
		d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateBuffer, ID: id, Buffer: &dd})
		if !prevLost {
			forgetRetained(&prev.retainedMu, &prev.retainedBuffers, b)
		}
		b.dev.Store(d)
		b.id.Store(id)
		b.epoch.Store(d.generation)
		keepRetained(&d.retainedMu, &d.retainedBuffers, b)
		restoredBufs[b] = true
	}

	for _, rb := range prevRingBuffers {
		if rb == nil || rb.closed.Load() || !rb.retained || rb.buf == nil || rb.buf.closed.Load() {
			if prevLost && rb != nil && !rb.closed.Load() {
				rb.detachOnLost()
			}
			continue
		}
		slots := d.framesInFlight
		totalSize := rb.slotSize * uint64(slots)
		if slots != rb.FramesInFlight() || uint64(len(rb.backing)) != totalSize {
			rb.framesInFlight.Store(int64(slots))
			rb.totalSize.Store(totalSize)
			rb.backing = make([]byte, totalSize)
			rb.slotUsed = make([]uint64, slots)
			rb.slotDirty = make([]bool, slots)
			rb.buf.size.Store(totalSize)
		} else {
			clear(rb.slotUsed)
			clear(rb.slotDirty)
		}
		id := d.nextID()
		dd := driver.GPUBufferDesc{
			Label: rb.label,
			Size:  rb.totalSize.Load(),
			Usage: driver.GPUBufferUsage(rb.usage),
		}
		if d.directMapped {
			dd.Shared = rb.backing
		}
		d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateBuffer, ID: id, Buffer: &dd})
		if !prevLost {
			prev.retainedMu.Lock()
			delete(prev.ringBuffers, rb)
			prev.retainedMu.Unlock()
		}
		rb.dev.Store(d)
		rb.buf.dev.Store(d)
		rb.buf.id.Store(id)
		rb.buf.epoch.Store(d.generation)
		d.retainedMu.Lock()
		if d.ringBuffers == nil {
			d.ringBuffers = map[*RingBuffer]struct{}{}
		}
		d.ringBuffers[rb] = struct{}{}
		d.retainedMu.Unlock()
		restoredBufs[rb.buf] = true
	}

	restoredTexs := map[*Texture]bool{}
	for _, t := range prevTextures {
		if t == nil || t.closed.Load() || !t.retained {
			if prevLost && t != nil && !t.closed.Load() {
				t.detachOnLost()
			}
			continue
		}
		id := d.nextID()
		if t.source != nil {
			srcCopy := *t.source
			if len(srcCopy.Data) > 0 {
				srcCopy.Data = slices.Clone(srcCopy.Data)
			}
			reqID := textureSourceIDGen.Add(1)
			d.opMu.Lock()
			d.textureSources[reqID] = pendingTextureSource{
				id:         id,
				desc:       t.desc,
				src:        srcCopy,
				restoreTex: t,
			}
			d.pendingOps = append(d.pendingOps, driver.GPUResourceOp{
				Kind: driver.GPUOpCreateTextureFromSource,
				ID:   id,
				TextureSource: &driver.GPUTextureSourceDesc{
					RequestID:       reqID,
					Source:          srcCopy,
					Label:           t.desc.Label,
					Format:          driver.GPUTextureFormat(t.desc.Format),
					Usage:           driver.GPUTextureUsage(t.desc.Usage),
					MipLevels:       t.desc.MipLevels,
					GenerateMipmaps: t.desc.GenerateMipmaps,
					AlphaMode:       driver.GPUAlphaMode(t.desc.AlphaMode),
				},
			})
			d.opMu.Unlock()
			t.restorePending = true
		} else {
			dd := driver.GPUTextureDesc{
				Label:       t.desc.Label,
				Dimension:   driver.GPUTextureDimension(t.desc.Dimension),
				Width:       t.desc.Width,
				Height:      t.desc.Height,
				Depth:       t.desc.Depth,
				Layers:      t.desc.Layers,
				MipLevels:   t.desc.MipLevels,
				SampleCount: t.desc.SampleCount,
				Format:      driver.GPUTextureFormat(t.desc.Format),
				Usage:       driver.GPUTextureUsage(t.desc.Usage),
			}
			d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateTexture, ID: id, Texture: &dd})
			d.enqueueTextureShadowOps(t, id)
		}
		if !prevLost {
			forgetRetained(&prev.retainedMu, &prev.retainedTextures, t)
		}
		t.dev.Store(d)
		t.id.Store(id)
		t.epoch.Store(d.generation)
		keepRetained(&d.retainedMu, &d.retainedTextures, t)
		restoredTexs[t] = true
	}

	restoredSamps := map[*Sampler]bool{}
	for _, s := range prevSamplers {
		if s == nil || s.closed.Load() || !s.retained {
			if prevLost && s != nil && !s.closed.Load() {
				s.detachOnLost()
			}
			continue
		}
		id := d.nextID()
		dd := driver.GPUSamplerDesc{
			MinFilter:     driver.GPUFilterMode(s.desc.MinFilter),
			MagFilter:     driver.GPUFilterMode(s.desc.MagFilter),
			MipmapFilter:  driver.GPUFilterMode(s.desc.MipmapFilter),
			AddressU:      driver.GPUAddressMode(s.desc.AddressU),
			AddressV:      driver.GPUAddressMode(s.desc.AddressV),
			AddressW:      driver.GPUAddressMode(s.desc.AddressW),
			Compare:       driver.GPUCompareFunc(s.desc.Compare),
			MaxAnisotropy: s.desc.MaxAnisotropy,
			MinLOD:        s.desc.MinLOD,
			MaxLOD:        s.desc.MaxLOD,
		}
		d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateSampler, ID: id, Sampler: &dd})
		if !prevLost {
			forgetRetained(&prev.retainedMu, &prev.retainedSamplers, s)
		}
		s.dev.Store(d)
		s.id.Store(id)
		s.epoch.Store(d.generation)
		keepRetained(&d.retainedMu, &d.retainedSamplers, s)
		restoredSamps[s] = true
	}

	// Determine which BindGroupLayouts are needed by retained bind groups or pipelines.
	neededLayouts := map[*BindGroupLayout]bool{}
	for _, p := range prevPipelines {
		if p == nil || p.closed.Load() || !p.retained || !p.ready.Load() {
			continue
		}
		for _, l := range p.desc.Layouts {
			if l != nil && !l.closed.Load() {
				neededLayouts[l] = true
			}
		}
	}
	for _, cp := range prevComputePipelines {
		if cp == nil || cp.closed.Load() || !cp.retained {
			continue
		}
		for _, l := range cp.desc.Layouts {
			if l != nil && !l.closed.Load() {
				neededLayouts[l] = true
			}
		}
	}
	canRestoreBG := func(bg *BindGroup) bool {
		if bg == nil || bg.closed.Load() {
			return false
		}
		if len(bg.entries) == 0 {
			return bg.retained || d.retainResources
		}
		hasBound := false
		for _, e := range bg.entries {
			if e.Buffer != nil {
				hasBound = true
				if !restoredBufs[e.Buffer] {
					return false
				}
			}
			if e.Texture != nil {
				hasBound = true
				if !restoredTexs[e.Texture] {
					return false
				}
			}
			if e.Sampler != nil {
				hasBound = true
				if !restoredSamps[e.Sampler] {
					return false
				}
			}
			if e.TLAS != nil {
				return false
			}
		}
		return hasBound || bg.retained || d.retainResources
	}
	for _, bg := range prevBindGroups {
		if canRestoreBG(bg) && bg.layout != nil && !bg.layout.closed.Load() {
			neededLayouts[bg.layout] = true
		}
	}

	restoredLayouts := map[*BindGroupLayout]bool{}
	for _, l := range prevLayouts {
		if l == nil || l.closed.Load() || (!l.retained && !d.retainResources && !neededLayouts[l]) {
			if prevLost && l != nil && !l.closed.Load() {
				l.detachOnLost()
			}
			continue
		}
		dEntries := make([]driver.GPUBindGroupLayoutEntry, len(l.entries))
		for i, e := range l.entries {
			vis := e.Visibility
			if vis == 0 {
				vis = StageAll
			}
			dEntries[i] = driver.GPUBindGroupLayoutEntry{
				Binding:          e.Binding,
				Visibility:       driver.GPUShaderStageFlags(vis),
				Type:             driver.GPUBindingType(e.Type),
				HasDynamicOffset: e.HasDynamicOffset,
			}
		}
		id := d.nextID()
		dd := driver.GPUBindGroupLayoutDesc{Label: debugLabel(l.label), Entries: dEntries}
		d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroupLayout, ID: id, BindGroupLayout: &dd})
		if !prevLost {
			forgetRetained(&prev.retainedMu, &prev.retainedLayouts, l)
		}
		l.dev.Store(d)
		l.id.Store(id)
		l.epoch.Store(d.generation)
		keepRetained(&d.retainedMu, &d.retainedLayouts, l)
		restoredLayouts[l] = true
	}

	for _, bg := range prevBindGroups {
		if !canRestoreBG(bg) || (bg.layout != nil && !restoredLayouts[bg.layout]) {
			if prevLost && bg != nil && !bg.closed.Load() {
				bg.detachOnLost()
			}
			continue
		}
		var layoutMap map[uint32]BindGroupLayoutEntry
		if bg.layout != nil {
			layoutMap = make(map[uint32]BindGroupLayoutEntry, len(bg.layout.entries))
			for _, le := range bg.layout.entries {
				layoutMap[le.Binding] = le
			}
		}
		dEntries := make([]driver.GPUBindGroupEntry, len(bg.entries))
		for i, e := range bg.entries {
			de := driver.GPUBindGroupEntry{Binding: e.Binding, Offset: e.Offset, Size: e.Size, MipLevel: e.MipLevel, ArrayLayer: e.ArrayLayer}
			if e.Buffer != nil {
				de.Buffer = e.Buffer.id.Load()
				if de.Size == 0 {
					de.Size = e.Buffer.size.Load() - e.Offset
					if le, ok := layoutMap[e.Binding]; ok && le.Type == BindingUniform && le.HasDynamicOffset && d.limits.MaxUniformBufferSize > 0 && de.Size > d.limits.MaxUniformBufferSize {
						de.Size = d.limits.MaxUniformBufferSize
					}
				}
			}
			if e.Texture != nil {
				de.Texture = e.Texture.id.Load()
			}
			if e.Sampler != nil {
				de.Sampler = e.Sampler.id.Load()
			}
			dEntries[i] = de
		}
		var layoutID driver.GPUID
		if bg.layout != nil {
			layoutID = bg.layout.id.Load()
		}
		id := d.nextID()
		dd := driver.GPUBindGroupDesc{Layout: layoutID, Entries: dEntries}
		d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroup, ID: id, BindGroup: &dd})
		if !prevLost {
			forgetRetained(&prev.retainedMu, &prev.retainedBindGroups, bg)
		}
		bg.dev.Store(d)
		bg.id.Store(id)
		bg.epoch.Store(d.generation)
		keepRetained(&d.retainedMu, &d.retainedBindGroups, bg)
	}

	for _, p := range prevPipelines {
		if p == nil || p.closed.Load() || !p.retained || !p.ready.Load() {
			if prevLost && p != nil && !p.closed.Load() {
				p.detachOnLost()
			}
			continue
		}
		dd, key, err := d.preparePipelineDesc(p.desc)
		if err != nil {
			if prevLost {
				p.detachOnLost()
			}
			continue
		}
		if d.cache != nil {
			if art, err := compileOrLoadPipelineArtifacts(d.cache, key, dd, d.runsShaderIR()); err == nil {
				dd.CachedArtifacts = art
			}
		}
		id := d.nextID()
		d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreatePipeline, ID: id, Pipeline: &dd})
		if !prevLost {
			forgetRetained(&prev.retainedMu, &prev.retainedPipelines, p)
		}
		p.dev.Store(d)
		p.id.Store(id)
		p.epoch.Store(d.generation)
		p.cacheKey = key
		p.ready.Store(true)
		keepRetained(&d.retainedMu, &d.retainedPipelines, p)
	}

	for _, cp := range prevComputePipelines {
		if cp == nil || cp.closed.Load() || !cp.retained {
			if prevLost && cp != nil && !cp.closed.Load() {
				cp.detachOnLost()
			}
			continue
		}
		dd, err := d.prepareComputePipelineDesc(cp.desc)
		if err != nil {
			if prevLost {
				cp.detachOnLost()
			}
			continue
		}
		id := d.nextID()
		d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateComputePipeline, ID: id, ComputePipeline: &dd})
		if !prevLost {
			forgetRetained(&prev.retainedMu, &prev.retainedComputePipelines, cp)
		}
		cp.dev.Store(d)
		cp.id.Store(id)
		cp.epoch.Store(d.generation)
		cp.cacheKey = dd.CacheKey
		keepRetained(&d.retainedMu, &d.retainedComputePipelines, cp)
	}
}

func (d *Device) prepareComputePipelineDesc(desc ComputePipelineDesc) (driver.GPUComputePipelineDesc, error) {
	if !d.alive() {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if !d.features.Compute {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrUnsupported, Message: "compute shaders are not supported on this device (WebGL 2 / GLES 3.0 requires CPU or render-pass fallback)"}
	}
	if desc.Compute.Module == nil || !desc.Compute.Module.HasComputeEntry(desc.Compute.EntryPoint) {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrInvalidDescriptor, Message: "compute pipeline requires a valid @compute shader stage"}
	}
	mod := desc.Compute.Module
	ir := mod.ir
	if mod.isAlternateEntry(desc.Compute.EntryPoint, ir.ComputeEntry) {
		var err error
		ir, err = mod.selectShaderIR("", "", desc.Compute.EntryPoint)
		if err != nil {
			return driver.GPUComputePipelineDesc{}, err
		}
	}
	if ir.UsesRayQuery() && !d.features.RayQuery {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrUnsupported, Message: "ray queries are not supported on this device"}
	}
	ws := ir.ComputeFunc.WorkgroupSize
	if d.limits.MaxComputeWorkgroupSizeX > 0 && ws[0] > d.limits.MaxComputeWorkgroupSizeX {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("workgroup_size.x %d exceeds limit %d", ws[0], d.limits.MaxComputeWorkgroupSizeX)}
	}
	if d.limits.MaxComputeWorkgroupSizeY > 0 && ws[1] > d.limits.MaxComputeWorkgroupSizeY {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("workgroup_size.y %d exceeds limit %d", ws[1], d.limits.MaxComputeWorkgroupSizeY)}
	}
	if d.limits.MaxComputeWorkgroupSizeZ > 0 && ws[2] > d.limits.MaxComputeWorkgroupSizeZ {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("workgroup_size.z %d exceeds limit %d", ws[2], d.limits.MaxComputeWorkgroupSizeZ)}
	}
	if d.limits.MaxComputeInvocationsPerGroup > 0 && uint64(ws[0])*uint64(ws[1])*uint64(ws[2]) > uint64(d.limits.MaxComputeInvocationsPerGroup) {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("workgroup invocations %d exceed limit %d", uint64(ws[0])*uint64(ws[1])*uint64(ws[2]), d.limits.MaxComputeInvocationsPerGroup)}
	}
	if d.limits.MaxBindGroups > 0 && uint32(len(desc.Layouts)) > d.limits.MaxBindGroups {
		return driver.GPUComputePipelineDesc{}, Error{Code: ErrInvalidDescriptor, Message: "too many bind group layouts in compute pipeline"}
	}
	layoutIDs := make([]driver.GPUID, len(desc.Layouts))
	for i, l := range desc.Layouts {
		if l == nil || !l.Valid() || l.dev.Load() != d {
			return driver.GPUComputePipelineDesc{}, Error{Code: ErrInvalidDescriptor, Message: "compute pipeline BindGroupLayout is nil or invalid"}
		}
		layoutIDs[i] = l.id.Load()
	}
	if err := checkShaderViewDimensions(desc.Layouts, ir); err != nil {
		return driver.GPUComputePipelineDesc{}, err
	}
	dd := driver.GPUComputePipelineDesc{
		Label: debugLabel(desc.Label),
		Compute: driver.GPUShaderStage{
			IR:         ir,
			EntryPoint: ir.ComputeEntry,
		},
		Layouts:     layoutIDs,
		PreciseMath: desc.PreciseMath,
	}
	dd.CacheKey = computeComputePipelineCacheKey(desc, dd)
	dd.BlobCache = d.cache.driverBlobs()
	return dd, nil
}

// CreateComputePipeline compiles and validates an immutable compute pipeline scoped to cx. Returns ErrUnsupported on devices where SupportsCompute() is false (such as WebGL 2 and OpenGL ES 3.0).
func (d *Device) CreateComputePipeline(cx *core.Scope, desc ComputePipelineDesc) (*ComputePipeline, error) {
	dd, err := d.prepareComputePipelineDesc(desc)
	if err != nil {
		return nil, err
	}
	desc.Layouts = slices.Clone(desc.Layouts)
	id := d.nextID()
	d.enqueueOp(driver.GPUResourceOp{Kind: driver.GPUOpCreateComputePipeline, ID: id, ComputePipeline: &dd})
	retained := desc.Retained || d.retainResources
	cp := &ComputePipeline{
		desc:        desc,
		cacheKey:    dd.CacheKey,
		retained:    retained,
		retainedIdx: -1,
	}
	cp.id.Store(id)
	cp.dev.Store(d)
	cp.epoch.Store(d.generation)
	cp.cleanup = d.bindCleanup(cx, cp)
	if retained {
		keepRetained(&d.retainedMu, &d.retainedComputePipelines, cp)
	} else {
		d.trackEphemeral(cp)
	}
	return cp, nil
}

// --- Data uploads ---

// WriteBuffer copies data into buf starting at byte offset. Data is cloned before returning so callers may immediately reuse the slice.
func (d *Device) WriteBuffer(buf *Buffer, offset uint64, data []byte) {
	if !d.alive() || buf == nil || !buf.Valid() || buf.dev.Load() != d || len(data) == 0 {
		return
	}
	if offset+uint64(len(data)) > buf.size.Load() {
		return
	}
	if buf.retained && uint64(len(buf.shadow)) >= offset+uint64(len(data)) {
		copy(buf.shadow[offset:], data)
	}
	d.enqueueOp(driver.GPUResourceOp{
		Kind:   driver.GPUOpWriteBuffer,
		ID:     buf.id.Load(),
		Offset: offset,
		Data:   slices.Clone(data),
	})
}

// WriteTexture writes raw texel bytes into dst according to layout. The written width is BytesPerRow / bytes-per-texel (clamped to the mip edge), and the row count follows the data length and RowsPerImage, on every backend.
//
// The device takes data over without copying it, so a caller streaming frames pays no copy beyond what the backend needs to reach the GPU: the caller must not modify data afterwards. To keep reusing a buffer, pass slices.Clone(data), or use WriteTextureRegion, which copies.
func (d *Device) WriteTexture(tex *Texture, dst TextureCopy, data []byte, layout DataLayout) {
	if !d.alive() || tex == nil || !tex.Valid() || tex.dev.Load() != d || tex.external || len(data) == 0 {
		return
	}
	if tex.retained {
		tex.recordShadowWrite(dst, data, layout)
		if tex.restorePending {
			// Source restore is still decoding asynchronously; completeTextureSource
			// replays tex.shadow strictly after source upload completes.
			return
		}
	}
	d.enqueueOp(driver.GPUResourceOp{
		Kind: driver.GPUOpWriteTexture,
		ID:   tex.id.Load(),
		Data: data,
		TextureDst: driver.GPUTextureCopy{
			Texture:    tex.id.Load(),
			MipLevel:   dst.MipLevel,
			ArrayLayer: dst.ArrayLayer,
			OriginX:    dst.OriginX,
			OriginY:    dst.OriginY,
			OriginZ:    dst.OriginZ,
		},
		DataLayout: driver.GPUDataLayout{
			Offset:       layout.Offset,
			BytesPerRow:  layout.BytesPerRow,
			RowsPerImage: layout.RowsPerImage,
		},
	})
}

// WriteTextureRegion copies raw texel bytes into a specific mip level, array layer (or cubemap face), and optional sub-rectangle (or 3D sub-box for Dim3D) of dst.Texture. Width, Height, and Depth default to the rest of the mip level from the origin. The source rows (layout.BytesPerRow apart, slices layout.RowsPerImage rows apart, starting at layout.Offset) are repacked into tight rows of the sub-region width, so only the sub-region is written on every backend. The repacking copies data once, so the caller may reuse it at once; compressed formats are copied once and forwarded to WriteTexture.
func (d *Device) WriteTextureRegion(dst TextureWrite, data []byte, layout DataLayout) {
	tex := dst.Texture
	if !d.alive() || tex == nil || !tex.Valid() || tex.dev.Load() != d || len(data) == 0 {
		return
	}
	if dst.MipLevel >= tex.desc.MipLevels || dst.ArrayLayer >= tex.desc.Layers {
		return
	}
	copyDst := TextureCopy{Texture: tex, MipLevel: dst.MipLevel, ArrayLayer: dst.ArrayLayer, OriginX: dst.OriginX, OriginY: dst.OriginY, OriginZ: dst.OriginZ}
	bpp := driver.GPUTextureFormat(tex.desc.Format).BytesPerPixel()
	if bpp == 0 {
		d.WriteTexture(tex, copyDst, slices.Clone(data), layout)
		return
	}
	mw, mh := MipSize(tex.desc.Width, tex.desc.Height, dst.MipLevel)
	md := uint32(1)
	if tex.desc.Dimension == Dim3D {
		mw, mh, md = MipSize3D(tex.desc.Width, tex.desc.Height, tex.desc.Depth, dst.MipLevel)
	}
	if dst.OriginX >= mw || dst.OriginY >= mh || dst.OriginZ >= md {
		return
	}
	w := dst.Width
	if w == 0 || dst.OriginX+w > mw {
		w = mw - dst.OriginX
	}
	h := dst.Height
	if h == 0 || dst.OriginY+h > mh {
		h = mh - dst.OriginY
	}
	depth := uint32(1)
	if tex.desc.Dimension == Dim3D {
		depth = dst.Depth
		if depth == 0 || dst.OriginZ+depth > md {
			depth = md - dst.OriginZ
		}
	}
	row := uint64(w) * uint64(bpp)
	stride := uint64(layout.BytesPerRow)
	if stride == 0 {
		stride = row
	}
	if stride < row || layout.Offset >= uint64(len(data)) {
		return
	}
	src := data[layout.Offset:]
	if tex.desc.Dimension != Dim3D {
		rows := uint64(h)
		if uint64(len(src)) < row {
			return
		}
		if avail := (uint64(len(src)) - row) / stride; avail+1 < rows {
			rows = avail + 1
		}
		packed := make([]byte, rows*row)
		if stride == row {
			copy(packed, src[:rows*row])
		} else {
			for y := uint64(0); y < rows; y++ {
				copy(packed[y*row:(y+1)*row], src[y*stride:y*stride+row])
			}
		}
		d.WriteTexture(tex, copyDst, packed, DataLayout{BytesPerRow: uint32(row), RowsPerImage: uint32(rows)})
		return
	}
	sliceRows := uint64(layout.RowsPerImage)
	if sliceRows == 0 {
		sliceRows = uint64(h)
	}
	if sliceRows < uint64(h) {
		h = uint32(sliceRows)
	}
	sliceStride := stride * sliceRows
	if sliceStride == 0 || uint64(len(src)) < row {
		return
	}
	minSliceBytes := uint64(h-1)*stride + row
	if uint64(len(src)) < minSliceBytes {
		return
	}
	maxSlices := (uint64(len(src))-minSliceBytes)/sliceStride + 1
	slicesToCopy := min(uint64(depth), maxSlices)
	packed := make([]byte, slicesToCopy*uint64(h)*row)
	if stride == row && sliceRows == uint64(h) {
		copy(packed, src[:len(packed)])
	} else {
		dstOff := uint64(0)
		for z := range slicesToCopy {
			zOff := z * sliceStride
			for y := uint64(0); y < uint64(h); y++ {
				off := zOff + y*stride
				copy(packed[dstOff:dstOff+row], src[off:off+row])
				dstOff += row
			}
		}
	}
	d.WriteTexture(tex, copyDst, packed, DataLayout{BytesPerRow: uint32(row), RowsPerImage: h})
}

// WriteTextureMip uploads packed texel bytes for an entire mip level and array layer (or cubemap face 0..5). If bytesPerRow is 0, rows are assumed tightly packed.
func (d *Device) WriteTextureMip(tex *Texture, mipLevel, arrayLayer uint32, data []byte, bytesPerRow uint32) {
	if tex == nil {
		return
	}
	mw, mh := MipSize(tex.desc.Width, tex.desc.Height, mipLevel)
	if bytesPerRow == 0 {
		bpp := driver.GPUTextureFormat(tex.desc.Format).BytesPerPixel()
		if bpp == 0 {
			bpp = 4
		}
		bytesPerRow = mw * bpp
	}
	d.WriteTextureRegion(TextureWrite{
		Texture:    tex,
		MipLevel:   mipLevel,
		ArrayLayer: arrayLayer,
		Width:      mw,
		Height:     mh,
	}, data, DataLayout{
		BytesPerRow:  bytesPerRow,
		RowsPerImage: mh,
	})
}

// WriteTextureRGBA uploads img's RGBA pixels into tex at mipLevel and arrayLayer, reordered to B, G, R, A for the BGRA formats.
func (d *Device) WriteTextureRGBA(tex *Texture, mipLevel, arrayLayer uint32, img *image.RGBA) {
	if img == nil || tex == nil {
		return
	}
	b := img.Bounds()
	if driver.GPUTextureFormat(tex.desc.Format).IsBGRA() && tex.desc.Dimension != Dim3D {
		// Pack rows and swap R/B in a single pass to avoid allocating twice.
		if !d.alive() || !tex.Valid() || tex.dev.Load() != d || len(img.Pix) == 0 {
			return
		}
		if mipLevel >= tex.desc.MipLevels || arrayLayer >= tex.desc.Layers {
			return
		}
		mw, mh := MipSize(tex.desc.Width, tex.desc.Height, mipLevel)
		w := uint32(b.Dx())
		if w == 0 || w > mw {
			w = mw
		}
		h := uint32(b.Dy())
		if h == 0 || h > mh {
			h = mh
		}
		row := uint64(w) * 4
		stride := uint64(img.Stride)
		if stride == 0 {
			stride = row
		}
		if stride < row || uint64(len(img.Pix)) < row {
			return
		}
		rows := uint64(h)
		if avail := (uint64(len(img.Pix)) - row) / stride; avail+1 < rows {
			rows = avail + 1
		}
		packed := make([]byte, rows*row)
		for y := uint64(0); y < rows; y++ {
			s := img.Pix[y*stride : y*stride+row]
			p := packed[y*row : y*row+row]
			for i := 0; i < len(p); i += 4 {
				p[i] = s[i+2]
				p[i+1] = s[i+1]
				p[i+2] = s[i]
				p[i+3] = s[i+3]
			}
		}
		d.WriteTexture(tex, TextureCopy{Texture: tex, MipLevel: mipLevel, ArrayLayer: arrayLayer}, packed, DataLayout{
			BytesPerRow:  uint32(row),
			RowsPerImage: uint32(rows),
		})
		return
	}
	pix := img.Pix
	if driver.GPUTextureFormat(tex.desc.Format).IsBGRA() {
		pix = driver.GPUSwapRB(pix)
	}
	d.WriteTextureRegion(TextureWrite{
		Texture:    tex,
		MipLevel:   mipLevel,
		ArrayLayer: arrayLayer,
		Width:      uint32(b.Dx()),
		Height:     uint32(b.Dy()),
	}, pix, DataLayout{
		BytesPerRow:  uint32(img.Stride),
		RowsPerImage: uint32(b.Dy()),
	})
}

// WriteCubeFaceRGBA uploads img's RGBA pixels into one face (CubeFacePosX..CubeFaceNegZ) of a cubemap texture at mipLevel.
func (d *Device) WriteCubeFaceRGBA(tex *Texture, face CubeFace, mipLevel uint32, img *image.RGBA) {
	if tex == nil || tex.desc.Dimension != DimCube || face >= 6 {
		return
	}
	d.WriteTextureRGBA(tex, mipLevel, face, img)
}

// GenerateMipmaps populates mip levels 1..MipLevels-1 from level 0 for every array layer (or cubemap face) of tex using a 2x2 box filter. It returns ErrUnsupported where Features.MipmapGeneration is false (the native backends today); there, build the chain on the CPU with GenerateMipChainRGBA and upload each level with WriteTextureMip.
func (d *Device) GenerateMipmaps(tex *Texture) error {
	if !d.alive() {
		return Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if !d.features.MipmapGeneration {
		return Error{Code: ErrUnsupported, Message: "mipmap generation is not supported on this device"}
	}
	if !tex.Valid() || tex.dev.Load() != d {
		return Error{Code: ErrInvalidDescriptor, Message: "GenerateMipmaps requires a live Texture"}
	}
	if tex.desc.Format.IsDepthStencil() || tex.desc.Format.IsCompressed() || tex.desc.SampleCount > 1 {
		return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("GenerateMipmaps does not support %s textures with %d samples", tex.desc.Format, tex.desc.SampleCount)}
	}
	if tex.desc.MipLevels <= 1 {
		return nil
	}
	d.enqueueOp(driver.GPUResourceOp{
		Kind: driver.GPUOpGenerateMipmaps,
		ID:   tex.id.Load(),
	})
	return nil
}

// --- Command encoding, Frame, and RenderPass ---

// CommandBuffer is an immutable batch of recorded copy commands, acceleration structure builds, and passes.
type CommandBuffer struct {
	dev      *Device
	epoch    uint32
	copies   []driver.GPUCopyOp
	accelOps []driver.GPUAccelOp
	passes   []driver.GPUPass
	debugOps []driver.GPUDebugOp
	refusals []pipelineRefusal
}

// Encoder records render passes, compute passes, acceleration structure builds, and copy commands for one Device.Submit call.
type Encoder struct {
	dev      *Device
	epoch    uint32
	copies   []driver.GPUCopyOp
	accelOps []driver.GPUAccelOp
	passes   []driver.GPUPass
	debugOps []driver.GPUDebugOp
	refusals []pipelineRefusal
	finished bool
}

// BeginEncoder starts recording a new CommandBuffer.
func (d *Device) BeginEncoder() *Encoder {
	var epoch uint32
	if d != nil {
		epoch = d.generation
	}
	return &Encoder{dev: d, epoch: epoch}
}

// PushDebugGroup begins a nested debug group in GPU captures (Metal/RenderDoc/WebGPU). It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (e *Encoder) PushDebugGroup(label string) { e.pushDebugGroup(label) }

// PopDebugGroup ends the most recent Encoder.PushDebugGroup. It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (e *Encoder) PopDebugGroup() { e.popDebugGroup() }

// InsertDebugMarker inserts an instantaneous debug marker into GPU captures. It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (e *Encoder) InsertDebugMarker(label string) { e.insertDebugMarker(label) }

// BeginRenderPass starts a render pass on e. Call RenderPass.End when done. On a device without render passes (Device.SupportsRenderPasses) the pass records nothing, and the renderer's LastError says so.
func (e *Encoder) BeginRenderPass(desc RenderPassDesc) *RenderPass {
	invalid := e == nil || e.finished || e.dev == nil || !e.dev.alive() || e.epoch != e.dev.generation
	if !invalid && !e.dev.SupportsRenderPasses() {
		invalid = true
		if e.dev.onError != nil {
			e.dev.onError(errComputeOnly)
		}
	}
	var cas []driver.GPUColorAttachment
	if len(desc.ColorAttachments) == 0 && desc.DepthStencil == nil {
		cas = []driver.GPUColorAttachment{{
			LoadOp:  driver.GPULoadLoad,
			StoreOp: driver.GPUStoreStore,
		}}
	} else if len(desc.ColorAttachments) > 0 {
		if e != nil && e.dev != nil && uint32(len(desc.ColorAttachments)) > max(e.dev.limits.MaxColorAttachments, 1) {
			// More color attachments than the device can render to: drop the pass instead of handing the backend an attachment list it cannot bind.
			invalid = true
		}
		cas = make([]driver.GPUColorAttachment, len(desc.ColorAttachments))
		for i, ca := range desc.ColorAttachments {
			var tid, rid driver.GPUID
			if ca.Texture != nil {
				if !ca.Texture.Valid() || ca.Texture.external || ca.Texture.dev.Load() != e.dev || ca.Texture.epoch.Load() != e.epoch {
					invalid = true
				} else {
					tid = ca.Texture.id.Load()
				}
			}
			if ca.ResolveTarget != nil {
				if e == nil || !ca.ResolveTarget.Valid() || ca.ResolveTarget.dev.Load() != e.dev || ca.ResolveTarget.epoch.Load() != e.epoch {
					invalid = true
				} else {
					rid = ca.ResolveTarget.id.Load()
				}
			}
			cas[i] = driver.GPUColorAttachment{
				Texture:       tid,
				ResolveTarget: rid,
				MipLevel:      ca.MipLevel,
				ArrayLayer:    ca.ArrayLayer,
				LoadOp:        driver.GPULoadOp(ca.LoadOp),
				StoreOp:       driver.GPUStoreOp(ca.StoreOp),
				ClearColor:    ca.ClearColor,
			}
		}
	}
	var ds *driver.GPUDepthStencilAttachment
	if desc.DepthStencil != nil {
		var tid driver.GPUID
		if desc.DepthStencil.Texture != nil {
			if e == nil || !desc.DepthStencil.Texture.Valid() || desc.DepthStencil.Texture.dev.Load() != e.dev || desc.DepthStencil.Texture.epoch.Load() != e.epoch {
				invalid = true
			} else {
				tid = desc.DepthStencil.Texture.id.Load()
			}
		}
		ds = &driver.GPUDepthStencilAttachment{
			Texture:        tid,
			DepthLoadOp:    driver.GPULoadOp(desc.DepthStencil.DepthLoadOp),
			DepthStoreOp:   driver.GPUStoreOp(desc.DepthStencil.DepthStoreOp),
			ClearDepth:     desc.DepthStencil.ClearDepth,
			StencilLoadOp:  driver.GPULoadOp(desc.DepthStencil.StencilLoadOp),
			StencilStoreOp: driver.GPUStoreOp(desc.DepthStencil.StencilStoreOp),
			ClearStencil:   desc.DepthStencil.ClearStencil,
		}
	}
	var timingLabel string
	var queryID driver.GPUID
	if e != nil && e.dev != nil && e.dev.features.TimestampQueries {
		timingLabel = desc.TimingLabel
		if qid, qlabel, ok := desc.TimestampQuery.activeFor(e.dev); ok {
			queryID = qid
			if timingLabel == "" {
				timingLabel = qlabel
			}
		}
	}
	rp := &RenderPass{
		enc:     e,
		invalid: invalid,
	}
	var formats []TextureFormat
	var samples []int
	if len(cas) <= len(rp.inlineColorFormats) {
		formats = rp.inlineColorFormats[:len(cas)]
		samples = rp.inlineColorSamples[:len(cas)]
	} else {
		formats = make([]TextureFormat, len(cas))
		samples = make([]int, len(cas))
	}
	depth := FormatUndefined
	surface := FormatUndefined
	if !invalid && e != nil && e.dev != nil {
		surface = e.dev.SurfaceFormat()
	}
	if e != nil && e.dev != nil && (ds == nil && len(desc.ColorAttachments) == 0 || desc.DepthStencil != nil && desc.DepthStencil.Texture == nil) {
		// The swapchain pass draws into the surface's own depth buffer too, and so does a pass whose depth attachment names no texture (#2395).
		depth = e.dev.surfaceDepth
	}
	for i := range cas {
		if len(desc.ColorAttachments) == 0 || desc.ColorAttachments[i].Texture == nil {
			// The swapchain's own attachment: its sample count belongs to the surface.
			formats[i], samples[i] = surface, -1
			if e != nil && e.dev != nil && e.dev.surfaceSamples > 0 {
				samples[i] = e.dev.surfaceSamples
			}
			continue
		}
		ca := desc.ColorAttachments[i]
		formats[i], samples[i] = ca.Texture.desc.Format, max(ca.Texture.desc.SampleCount, 1)
	}
	if desc.DepthStencil != nil && desc.DepthStencil.Texture != nil {
		depth = desc.DepthStencil.Texture.desc.Format
	}
	key := passKeyOf(e, cas, ds)
	var commands []driver.GPUCommand
	var dynOffsets []uint32
	if !invalid && e != nil && e.dev != nil {
		commands, dynOffsets = e.dev.passSizes.alloc(key)
	}
	rp.key = key
	rp.colorFormats = formats
	rp.colorSamples = samples
	rp.depthFormat = depth
	rp.dynOffsets = dynOffsets
	rp.pass = driver.GPUPass{
		Label:            debugLabel(desc.Label),
		TimingLabel:      timingLabel,
		TimestampQueryID: queryID,
		ColorAttachments: cas,
		DepthStencil:     ds,
		Commands:         commands,
	}
	return rp
}

// BeginComputePass starts a compute pass on e. Call ComputePass.End when done. On a device where SupportsCompute() is false the pass records nothing and Dispatch returns ErrUnsupported, so backends without compute never receive a compute pass.
func (e *Encoder) BeginComputePass() *ComputePass {
	p := &ComputePass{
		enc:  e,
		pass: driver.GPUPass{IsCompute: true},
	}
	if e == nil || e.finished || e.dev == nil || !e.dev.alive() || !e.dev.SupportsCompute() || e.epoch != e.dev.generation {
		p.invalid = true
	}
	return p
}

// ComputePass records compute pipeline state, bind groups, and workgroup dispatches for one compute pass.
type ComputePass struct {
	enc        *Encoder
	pass       driver.GPUPass
	dynOffsets []uint32
	ended      bool
	invalid    bool
}

// SetPipeline binds the active compute pipeline. Closed pipelines and stale handles from a lost device are ignored.
func (p *ComputePass) SetPipeline(pipe *ComputePipeline) {
	if p == nil || p.ended || p.invalid || !pipe.Valid() || pipe.dev.Load() != p.enc.dev || pipe.epoch.Load() != p.enc.epoch {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdSetComputePipeline,
		ID:   pipe.id.Load(),
	})
}

// SetBindGroup binds group to @group(slot) with optional dynamic offsets.
func (p *ComputePass) SetBindGroup(slot uint32, group *BindGroup, dynamicOffsets ...uint32) {
	if p == nil || p.ended || p.invalid || group == nil || !group.Valid() || group.dev.Load() != p.enc.dev || group.epoch.Load() != p.enc.epoch {
		return
	}
	var offs []uint32
	if len(dynamicOffsets) > 0 {
		start := len(p.dynOffsets)
		p.dynOffsets = append(p.dynOffsets, dynamicOffsets...)
		offs = p.dynOffsets[start:len(p.dynOffsets):len(p.dynOffsets)]
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind:           driver.GPUCmdSetBindGroup,
		Slot:           slot,
		ID:             group.id.Load(),
		DynamicOffsets: offs,
	})
}

func (p *ComputePass) checkDispatch() error {
	if p == nil || p.ended || p.enc == nil || p.enc.dev == nil || p.enc.finished {
		return Error{Code: ErrInvalidDescriptor, Message: "compute pass is closed"}
	}
	dev := p.enc.dev
	if !dev.alive() || p.enc.epoch != dev.generation {
		return Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if !dev.SupportsCompute() {
		return Error{Code: ErrUnsupported, Message: "compute dispatch is not supported on this device (WebGL 2 / GLES 3.0 requires CPU or render-pass fallback)"}
	}
	if p.invalid {
		return Error{Code: ErrInvalidDescriptor, Message: "compute pass is invalid"}
	}
	return nil
}

// Dispatch dispatches (x, y, z) compute workgroups. Returns ErrUnsupported when the device does not support compute shaders, or ErrInvalidDescriptor if the pass has ended or dispatch dimensions are invalid.
func (p *ComputePass) Dispatch(x, y, z uint32) error {
	if err := p.checkDispatch(); err != nil {
		return err
	}
	if x == 0 || y == 0 || z == 0 {
		return Error{Code: ErrInvalidDescriptor, Message: "dispatch workgroup counts (x, y, z) must be positive"}
	}
	maxDim := p.enc.dev.limits.MaxComputeWorkgroupsPerDim
	if maxDim > 0 && (x > maxDim || y > maxDim || z > maxDim) {
		return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("dispatch (%d, %d, %d) exceeds max workgroups per dimension %d", x, y, z, maxDim)}
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdDispatch,
		U0:   x, U1: y, U2: z,
	})
	return nil
}

// DispatchIndirect dispatches workgroups whose (x, y, z) uint32 counts are read from buf at byte offset (12 bytes, 4-byte aligned). buf must have UsageIndirect.
func (p *ComputePass) DispatchIndirect(buf *Buffer, offset uint64) error {
	if err := p.checkDispatch(); err != nil {
		return err
	}
	dev := p.enc.dev
	if !buf.Valid() || buf.dev.Load() != dev || buf.epoch.Load() != p.enc.epoch {
		return Error{Code: ErrInvalidDescriptor, Message: "DispatchIndirect requires a live Buffer"}
	}
	if buf.usage&UsageIndirect == 0 {
		return Error{Code: ErrInvalidDescriptor, Message: "DispatchIndirect buffer lacks UsageIndirect"}
	}
	if offset%4 != 0 || offset+12 > buf.size.Load() {
		return Error{Code: ErrInvalidDescriptor, Message: "DispatchIndirect offset must be 4-byte aligned with at least 12 bytes remaining"}
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind:   driver.GPUCmdDispatchIndirect,
		ID:     buf.id.Load(),
		Offset: offset,
	})
	return nil
}

// End finishes the compute pass and appends it to its owning Encoder.
func (p *ComputePass) End() {
	if p == nil || p.ended {
		return
	}
	p.ended = true
	if !p.invalid && p.enc != nil && !p.enc.finished {
		p.enc.passes = append(p.enc.passes, p.pass)
	}
}

// CopyBufferToBuffer records a buffer-to-buffer copy.
func (e *Encoder) CopyBufferToBuffer(src *Buffer, srcOffset uint64, dst *Buffer, dstOffset, size uint64) {
	if e == nil || e.finished || e.dev == nil || !e.dev.alive() || size == 0 {
		return
	}
	if !src.Valid() || !dst.Valid() || src.dev.Load() != e.dev || dst.dev.Load() != e.dev || src.epoch.Load() != e.epoch || dst.epoch.Load() != e.epoch {
		return
	}
	e.copies = append(e.copies, driver.GPUCopyOp{
		Kind:      driver.GPUCopyBufferToBuffer,
		PassIndex: len(e.passes),
		SrcID:     src.id.Load(),
		DstID:     dst.id.Load(),
		SrcOffset: srcOffset,
		DstOffset: dstOffset,
		Size:      size,
	})
}

// refuseCopy keeps a copy that cannot be made whole out of the frame and has Device.Submit report why, once for the same reason.
func (e *Encoder) refuseCopy(name, why string) {
	e.refusals = append(e.refusals, pipelineRefusal{detail: name + ": " + why})
}

// copyRegionError says why a copy of width by height texels of layers images does not fit c's level, or returns "".
func copyRegionError(c TextureCopy, width, height, layers uint32) string {
	d := &c.Texture.desc
	if c.Texture.external {
		return "an imported texture cannot be copied"
	}
	if c.MipLevel >= d.MipLevels {
		return fmt.Sprintf("the texture has no mip level %d", c.MipLevel)
	}
	w, h, depth := driver.GPUMipSize3D(d.Width, d.Height, d.Depth, c.MipLevel)
	if bw, bh := d.Format.BlockSize(); d.Format.IsCompressed() {
		// The blocks at the right and bottom edges of a small level reach past it.
		if c.OriginX%bw != 0 || c.OriginY%bh != 0 || width%bw != 0 && c.OriginX+width != w || height%bh != 0 && c.OriginY+height != h {
			return fmt.Sprintf("a %dx%d copy at (%d, %d) cuts through %s's %dx%d blocks", width, height, c.OriginX, c.OriginY, d.Format, bw, bh)
		}
		w, h = (w+bw-1)/bw*bw, (h+bh-1)/bh*bh
	}
	if uint64(c.OriginX)+uint64(width) > uint64(w) || uint64(c.OriginY)+uint64(height) > uint64(h) {
		return fmt.Sprintf("%dx%d texels at (%d, %d) do not fit mip level %d of %dx%d", width, height, c.OriginX, c.OriginY, c.MipLevel, w, h)
	}
	first, have, what := c.ArrayLayer, d.Layers, "layers"
	if d.Dimension == Dim3D {
		if c.ArrayLayer != 0 {
			return "a Dim3D texture has no ArrayLayer: OriginZ picks its slice"
		}
		first, have, what = c.OriginZ, depth, "slices"
	} else if c.OriginZ != 0 {
		return "only a Dim3D texture has an OriginZ: ArrayLayer picks a layer or face"
	}
	if uint64(first)+uint64(layers) > uint64(have) {
		return fmt.Sprintf("%s %d to %d do not fit the texture's %d", what, first, uint64(first)+uint64(layers)-1, have)
	}
	return ""
}

// copyLayout fills in l's zero fields for a copy of width by height texels of layers images of format, and says why the copy does not fit size bytes, or returns "".
func copyLayout(l DataLayout, format TextureFormat, width, height, layers uint32, size uint64) (driver.GPUDataLayout, string) {
	out := driver.GPUDataLayout{Offset: l.Offset, BytesPerRow: l.BytesPerRow, RowsPerImage: l.RowsPerImage}
	bw, bh := format.BlockSize()
	bpb := driver.GPUTextureFormat(format).BytesPerBlock()
	if bpb == 0 {
		return out, fmt.Sprintf("a %s texture takes no copies from a buffer", format)
	}
	row, rows := (width+bw-1)/bw*bpb, (height+bh-1)/bh
	if out.BytesPerRow == 0 {
		out.BytesPerRow = row
	}
	if out.RowsPerImage == 0 {
		out.RowsPerImage = rows
	}
	if out.BytesPerRow < row || out.BytesPerRow%bpb != 0 {
		return out, fmt.Sprintf("BytesPerRow %d is not a whole number of %d-byte texels or blocks of at least %d bytes", out.BytesPerRow, bpb, row)
	}
	if out.RowsPerImage < rows {
		return out, fmt.Sprintf("RowsPerImage %d is less than the %d rows copied", out.RowsPerImage, rows)
	}
	pitch := uint64(out.BytesPerRow)
	if need := pitch*uint64(out.RowsPerImage)*uint64(layers-1) + pitch*uint64(rows-1) + uint64(row); out.Offset > size || need > size-out.Offset {
		return out, fmt.Sprintf("it reads %d bytes from offset %d of a buffer of %d", need, out.Offset, size)
	}
	return out, ""
}

// CopyBufferToTexture records a copy of width by height texels of each of layers images from src to dst: array layers or cube faces from dst.ArrayLayer on, or, in a Dim3D texture, slices from dst.OriginZ on. 0 layers copies one. A whole cube map is 6 layers from ArrayLayer 0. In src.Layout each image begins BytesPerRow times RowsPerImage bytes after the one before, and the buffer may end with the last row's last texel; WebGPU takes only a BytesPerRow that is a multiple of 256.
//
// Every image is copied or none: Device.Submit reports a copy that does not fit the texture or the buffer, or whose texture is multisampled, as an ErrInvalidDescriptor error through ViewProps.OnError or the renderer's LastError.
func (e *Encoder) CopyBufferToTexture(src BufferCopy, dst TextureCopy, width, height, layers uint32) {
	if e == nil || e.finished || e.dev == nil || !e.dev.alive() {
		return
	}
	if !src.Buffer.Valid() || !dst.Texture.Valid() || src.Buffer.dev.Load() != e.dev || dst.Texture.dev.Load() != e.dev || src.Buffer.epoch.Load() != e.epoch || dst.Texture.epoch.Load() != e.epoch || width == 0 || height == 0 {
		return
	}
	layers = max(layers, 1)
	why := copyRegionError(dst, width, height, layers)
	if why == "" && dst.Texture.desc.SampleCount > 1 {
		why = "a multisampled texture takes no copies from a buffer"
	}
	var layout driver.GPUDataLayout
	if why == "" {
		layout, why = copyLayout(src.Layout, dst.Texture.desc.Format, width, height, layers, src.Buffer.size.Load())
	}
	if why != "" {
		e.refuseCopy("CopyBufferToTexture", why)
		return
	}
	e.copies = append(e.copies, driver.GPUCopyOp{
		Kind:      driver.GPUCopyBufferToTexture,
		PassIndex: len(e.passes),
		SrcID:     src.Buffer.id.Load(),
		DstID:     dst.Texture.id.Load(),
		Width:     width,
		Height:    height,
		Layers:    layers,
		SrcLayout: layout,
		DstTex: driver.GPUTextureCopy{
			Texture:    dst.Texture.id.Load(),
			MipLevel:   dst.MipLevel,
			ArrayLayer: dst.ArrayLayer,
			OriginX:    dst.OriginX,
			OriginY:    dst.OriginY,
			OriginZ:    dst.OriginZ,
		},
	})
}

// CopyTextureToTexture records a copy of width by height texels of each of layers images from src to dst, counted in each as CopyBufferToTexture counts them, so layers of an array may become slices of a Dim3D texture and the other way round. 0 layers copies one.
//
// Every image is copied or none: Device.Submit reports a copy that does not fit one of the textures, that copies between a block-compressed, depth or multisampled texture and one of another format, or that copies part of a depth or multisampled texture's level, as an ErrInvalidDescriptor error through ViewProps.OnError or the renderer's LastError. So it does a copy between textures of different sample counts: ResolveTexture makes a multisampled texture single-sampled. WebGL 2, OpenGL below 4.3 and OpenGL ES below 3.2 have no copy between block-compressed textures and report ErrUnsupported, as WebGL 2 and OpenGL ES below 3.2 do for multisampled ones.
func (e *Encoder) CopyTextureToTexture(src, dst TextureCopy, width, height, layers uint32) {
	if e == nil || e.finished || e.dev == nil || !e.dev.alive() {
		return
	}
	if !src.Texture.Valid() || !dst.Texture.Valid() || src.Texture.dev.Load() != e.dev || dst.Texture.dev.Load() != e.dev || src.Texture.epoch.Load() != e.epoch || dst.Texture.epoch.Load() != e.epoch || width == 0 || height == 0 {
		return
	}
	layers = max(layers, 1)
	if why := copyRegionError(src, width, height, layers); why != "" {
		e.refuseCopy("CopyTextureToTexture", "source: "+why)
		return
	}
	if why := copyRegionError(dst, width, height, layers); why != "" {
		e.refuseCopy("CopyTextureToTexture", "destination: "+why)
		return
	}
	s, d := &src.Texture.desc, &dst.Texture.desc
	if s.SampleCount != d.SampleCount {
		why := fmt.Sprintf("a texture of %d samples does not copy to one of %d", s.SampleCount, d.SampleCount)
		if d.SampleCount == 1 {
			why += ": ResolveTexture does that"
		}
		e.refuseCopy("CopyTextureToTexture", why)
		return
	}
	whole := s.Format.IsDepthStencil() || d.Format.IsDepthStencil() || s.SampleCount > 1
	if s.Format != d.Format && (whole || s.Format.IsCompressed() || d.Format.IsCompressed()) {
		e.refuseCopy("CopyTextureToTexture", fmt.Sprintf("%s does not copy to %s", s.Format, d.Format))
		return
	}
	if whole {
		// WebGPU and Direct3D 11 copy no part of a depth or multisampled texture's level.
		sw, sh := MipSize(s.Width, s.Height, src.MipLevel)
		dw, dh := MipSize(d.Width, d.Height, dst.MipLevel)
		if width != sw || height != sh || width != dw || height != dh {
			e.refuseCopy("CopyTextureToTexture", fmt.Sprintf("%dx%d texels are part of a level of %s with %d samples, which is copied whole", width, height, s.Format, s.SampleCount))
			return
		}
	}
	e.copies = append(e.copies, driver.GPUCopyOp{
		Kind:      driver.GPUCopyTextureToTexture,
		PassIndex: len(e.passes),
		SrcID:     src.Texture.id.Load(),
		DstID:     dst.Texture.id.Load(),
		Width:     width,
		Height:    height,
		Layers:    layers,
		SrcTex: driver.GPUTextureCopy{
			Texture:    src.Texture.id.Load(),
			MipLevel:   src.MipLevel,
			ArrayLayer: src.ArrayLayer,
			OriginX:    src.OriginX,
			OriginY:    src.OriginY,
			OriginZ:    src.OriginZ,
		},
		DstTex: driver.GPUTextureCopy{
			Texture:    dst.Texture.id.Load(),
			MipLevel:   dst.MipLevel,
			ArrayLayer: dst.ArrayLayer,
			OriginX:    dst.OriginX,
			OriginY:    dst.OriginY,
			OriginZ:    dst.OriginZ,
		},
	})
}

// ResolveTexture records a resolve of the multisampled src texture into the single-sampled dst texture (mip level 0, layer 0). It is recorded as a render pass that loads src and resolves it into dst at the end, so it runs in order with the encoder's other passes on every backend that supports MSAA resolve targets. Mismatched sizes or formats, or a src that is not multisampled, record nothing.
func (e *Encoder) ResolveTexture(src, dst TextureCopy) {
	if e == nil || e.finished || e.dev == nil || !e.dev.alive() {
		return
	}
	s, t := src.Texture, dst.Texture
	if !s.Valid() || !t.Valid() || s.dev.Load() != e.dev || t.dev.Load() != e.dev || s.epoch.Load() != e.epoch || t.epoch.Load() != e.epoch {
		return
	}
	if s.desc.SampleCount <= 1 || t.desc.SampleCount > 1 || s.desc.Format != t.desc.Format || s.desc.Width != t.desc.Width || s.desc.Height != t.desc.Height || dst.MipLevel != 0 || dst.ArrayLayer != 0 {
		return
	}
	e.passes = append(e.passes, driver.GPUPass{
		Label: debugLabel("ResolveTexture"),
		ColorAttachments: []driver.GPUColorAttachment{{
			Texture:       s.id.Load(),
			ResolveTarget: t.id.Load(),
			LoadOp:        driver.GPULoadLoad,
			StoreOp:       driver.GPUStoreStore,
		}},
	})
}

// Finish seals the encoder into an immutable CommandBuffer.
func (e *Encoder) Finish() *CommandBuffer {
	e.finished = true
	return &CommandBuffer{dev: e.dev, epoch: e.epoch, copies: e.copies, accelOps: e.accelOps, passes: e.passes, debugOps: e.debugOps, refusals: e.refusals}
}

// RenderPass records drawing state and draw calls for one render pass.
type RenderPass struct {
	enc        *Encoder
	key        passKey
	pass       driver.GPUPass
	dynOffsets []uint32
	ended      bool
	invalid    bool
	pipeValid  bool
	// pipe is the pipeline a draw records with, whose vertex and bind group slots a draw needs.
	pipe *Pipeline
	// vertexMissingMask and bindGroupsMissingMask hold missing slots < 64 as bitmasks; vertexMissing and bindGroupsMissing are allocated only if a rejected slot >= 64 is seen; indexMissing says the same of the index buffer.
	vertexMissingMask     uint64
	bindGroupsMissingMask uint64
	vertexMissing         map[uint32]bool
	bindGroupsMissing     map[uint32]bool
	indexMissing          bool
	// colorFormats and colorSamples are the formats and sample counts of the pass's colour attachments, and depthFormat the depth attachment's, which a pipeline's targets must match. A swapchain attachment's sample count is -1, the surface's own.
	inlineColorFormats [4]TextureFormat
	inlineColorSamples [4]int
	colorFormats       []TextureFormat
	colorSamples       []int
	depthFormat        TextureFormat
}

// PushDebugGroup begins a nested debug group inside this render pass. It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (p *RenderPass) PushDebugGroup(label string) { p.pushDebugGroup(label) }

// PopDebugGroup closes the most recent RenderPass.PushDebugGroup. It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (p *RenderPass) PopDebugGroup() { p.popDebugGroup() }

// InsertDebugMarker inserts an instantaneous debug marker inside this render pass. It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (p *RenderPass) InsertDebugMarker(label string) { p.insertDebugMarker(label) }

// ClearColor configures color attachment 0 to clear to c at pass start.
func (p *RenderPass) ClearColor(c core.Color) {
	if p.ended || p.invalid || len(p.pass.ColorAttachments) == 0 {
		return
	}
	p.pass.ColorAttachments[0].LoadOp = driver.GPULoadClear
	p.pass.ColorAttachments[0].ClearColor = c
}

// ClearDepth configures the depth attachment to clear to depth at pass start.
func (p *RenderPass) ClearDepth(depth float32) {
	if p.ended || p.invalid {
		return
	}
	if p.pass.DepthStencil == nil {
		p.pass.DepthStencil = &driver.GPUDepthStencilAttachment{
			DepthStoreOp:   driver.GPUStoreStore,
			StencilStoreOp: driver.GPUStoreStore,
		}
	}
	p.pass.DepthStencil.DepthLoadOp = driver.GPULoadClear
	p.pass.DepthStencil.ClearDepth = depth
}

// ClearStencil configures the stencil attachment to clear to stencil at pass start.
func (p *RenderPass) ClearStencil(stencil uint32) {
	if p.ended {
		return
	}
	if p.pass.DepthStencil == nil {
		p.pass.DepthStencil = &driver.GPUDepthStencilAttachment{
			DepthStoreOp:   driver.GPUStoreStore,
			StencilStoreOp: driver.GPUStoreStore,
		}
	}
	p.pass.DepthStencil.StencilLoadOp = driver.GPULoadClear
	p.pass.DepthStencil.ClearStencil = stencil
}

// SetViewport sets the rasterizer viewport rectangle and depth range.
func (p *RenderPass) SetViewport(x, y, width, height, minDepth, maxDepth float32) {
	if p.ended || p.invalid {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdSetViewport,
		F0:   x, F1: y, F2: width, F3: height, F4: minDepth, F5: maxDepth,
	})
}

// SetScissor restricts rendering to the given pixel scissor rectangle.
func (p *RenderPass) SetScissor(x, y, width, height int32) {
	if p.ended || p.invalid {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdSetScissor,
		I0:   x, I1: y, I2: width, I3: height,
	})
}

// SetPipeline binds the active render pipeline. Stale handles from a lost device or pipelines still compiling asynchronously are safely ignored, and subsequent draws are skipped until a valid ready pipeline is bound. A pipeline whose colour targets do not fit the pass's attachments — another number of targets, another format, a sample count the attachment does not have, or a depth format the pass's depth attachment does not have — is ignored the same way, since the backends would refuse its draws, and Device.Submit reports it as an ErrInvalidDescriptor error naming the mismatch through ViewProps.OnError, or SoftwareRenderer.LastError, once per pipeline and mismatch.
func (p *RenderPass) SetPipeline(pipe *Pipeline) {
	if p.ended || p.invalid {
		return
	}
	if pipe == nil || !pipe.Ready() || p.enc == nil || pipe.dev.Load() != p.enc.dev || pipe.epoch.Load() != p.enc.epoch {
		p.pipeValid = false
		p.pipe = nil
		return
	}
	if detail := p.pipelineMismatch(pipe); detail != "" {
		// The strictest backends refuse a draw whose pipeline does not fit the pass's attachments; skip it here too, report it when the command buffer is submitted, and leave a marker naming the mismatch.
		p.pipeValid = false
		p.enc.refusals = append(p.enc.refusals, pipelineRefusal{pipeline: pipe.id.Load(), detail: detail, label: pipe.desc.Label, passIndex: len(p.enc.passes)})
		p.enc.debugOps = append(p.enc.debugOps, driver.GPUDebugOp{Kind: driver.GPUDebugInsertMarker, Label: "pipeline does not fit the render pass attachments: " + detail, PassIndex: len(p.enc.passes)})
		return
	}
	p.pipeValid = true
	p.pipe = pipe
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdSetPipeline,
		ID:   pipe.id.Load(),
	})
}

// SetBindGroup binds group to @group(slot) with optional dynamic offsets.
// pipelineMismatch describes how the pipeline's colour targets and depth format fail to fit the pass's attachments, or returns "" when they fit: the same number of colour targets, the same formats and sample counts, and the same depth format where the pass has a depth attachment. A pipeline target left FormatUndefined takes the device's surface format, as CreatePipeline resolves it.
func (p *RenderPass) pipelineMismatch(pipe *Pipeline) string {
	targets := pipe.desc.Targets
	if len(targets) != len(p.colorFormats) {
		return fmt.Sprintf("the pipeline has %d colour targets and the pass %d colour attachments", len(targets), len(p.colorFormats))
	}
	for i, target := range targets {
		format := target.Format
		if format == FormatUndefined {
			format = p.enc.dev.SurfaceFormat()
		}
		if format != p.colorFormats[i] {
			return fmt.Sprintf("colour target %d is %s and its attachment %s", i, format, p.colorFormats[i])
		}
		if n := p.colorSamples[i]; n > 0 && max(pipe.desc.SampleCount, 1) != n {
			return fmt.Sprintf("the pipeline's sample count is %d and colour attachment %d has %d", max(pipe.desc.SampleCount, 1), i, n)
		}
	}
	// A pipeline that declares a depth format needs the pass to hold that attachment; one that declares none draws with the depth test off, whatever the pass has.
	if pipe.desc.DepthStencil != nil && pipe.desc.DepthStencil.Format != FormatUndefined && pipe.desc.DepthStencil.Format != p.depthFormat {
		if p.depthFormat == FormatUndefined {
			return fmt.Sprintf("the pipeline's depth format is %s and the pass has no depth attachment", pipe.desc.DepthStencil.Format)
		}
		return fmt.Sprintf("the pipeline's depth format is %s and the pass's depth attachment %s", pipe.desc.DepthStencil.Format, p.depthFormat)
	}
	return ""
}

func (p *RenderPass) SetBindGroup(slot uint32, group *BindGroup, dynamicOffsets ...uint32) {
	if p.ended || p.invalid {
		return
	}
	if group == nil || !group.Valid() || p.enc == nil || group.dev.Load() != p.enc.dev || group.epoch.Load() != p.enc.epoch {
		if slot < 64 {
			p.bindGroupsMissingMask |= uint64(1) << slot
		} else {
			if p.bindGroupsMissing == nil {
				p.bindGroupsMissing = map[uint32]bool{}
			}
			p.bindGroupsMissing[slot] = true
		}
		return
	}
	if slot < 64 {
		p.bindGroupsMissingMask &^= uint64(1) << slot
	} else if p.bindGroupsMissing != nil {
		delete(p.bindGroupsMissing, slot)
	}
	var offs []uint32
	if len(dynamicOffsets) > 0 {
		start := len(p.dynOffsets)
		p.dynOffsets = append(p.dynOffsets, dynamicOffsets...)
		offs = p.dynOffsets[start:len(p.dynOffsets):len(p.dynOffsets)]
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind:           driver.GPUCmdSetBindGroup,
		Slot:           slot,
		ID:             group.id.Load(),
		DynamicOffsets: offs,
	})
}

// SetVertexBuffer binds buf to vertex buffer slot starting at byte offset.
func (p *RenderPass) SetVertexBuffer(slot uint32, buf *Buffer, offset uint64) {
	if p.ended || p.invalid {
		return
	}
	if buf == nil || !buf.Valid() || p.enc == nil || buf.dev.Load() != p.enc.dev || buf.epoch.Load() != p.enc.epoch {
		if slot < 64 {
			p.vertexMissingMask |= uint64(1) << slot
		} else {
			if p.vertexMissing == nil {
				p.vertexMissing = map[uint32]bool{}
			}
			p.vertexMissing[slot] = true
		}
		return
	}
	if slot < 64 {
		p.vertexMissingMask &^= uint64(1) << slot
	} else if p.vertexMissing != nil {
		delete(p.vertexMissing, slot)
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind:   driver.GPUCmdSetVertexBuffer,
		Slot:   slot,
		ID:     buf.id.Load(),
		Offset: offset,
	})
}

// SetIndexBuffer binds buf as the active index buffer.
func (p *RenderPass) SetIndexBuffer(buf *Buffer, format IndexFormat, offset uint64) {
	if p.ended || p.invalid {
		return
	}
	if buf == nil || !buf.Valid() || p.enc == nil || buf.dev.Load() != p.enc.dev || buf.epoch.Load() != p.enc.epoch {
		p.indexMissing = true
		return
	}
	p.indexMissing = false
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind:        driver.GPUCmdSetIndexBuffer,
		ID:          buf.id.Load(),
		IndexFormat: driver.GPUIndexFormat(format),
		Offset:      offset,
	})
}

// SetStencilReference sets the stencil reference value.
func (p *RenderPass) SetStencilReference(ref uint32) {
	if p.ended || p.invalid {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdSetStencilReference,
		U0:   ref,
	})
}

// SetBlendConstant sets the constant blend color.
func (p *RenderPass) SetBlendConstant(r, g, b, a float32) {
	if p.ended || p.invalid {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdSetBlendConstant,
		F0:   r, F1: g, F2: b, F3: a,
	})
}

// pipelineBindGroups returns the @group slots a pipeline reads: the layouts it declares, or the groups its selected vertex and fragment entries statically reference when it declares none, as an automatic layout derives on WebGPU.
func pipelineBindGroups(layouts int, vs, fs *shaderir.Program) int {
	if layouts > 0 {
		return layouts
	}
	n := 0
	count := func(ir *shaderir.Program, entry *shaderir.Block) {
		if ir == nil || entry == nil {
			return
		}
		for i, used := range ir.UsedBindings(entry) {
			if used && int(ir.Bindings[i].Group)+1 > n {
				n = int(ir.Bindings[i].Group) + 1
			}
		}
	}
	if vs != nil {
		count(vs, vs.VertexFunc.Block)
	}
	if fs != nil {
		count(fs, fs.FragmentFunc.Block)
	}
	return n
}

func missingSlotBelow(mask uint64, overflow map[uint32]bool, limit int) bool {
	if limit <= 0 {
		return false
	}
	if mask != 0 {
		if limit >= 64 || mask&((uint64(1)<<uint(limit))-1) != 0 {
			return true
		}
	}
	for slot := range overflow {
		if int(slot) < limit {
			return true
		}
	}
	return false
}

// drawnBound reports whether the pass holds what its pipeline reads, so a draw records only when every vertex buffer slot and bind group slot the pipeline declares has a usable resource, plus the index buffer an indexed draw reads.
func (p *RenderPass) drawnBound(indexed bool) bool {
	if !p.pipeValid || p.pipe == nil {
		return false
	}
	if indexed && p.indexMissing {
		return false
	}
	if p.vertexMissingMask == 0 && p.bindGroupsMissingMask == 0 && len(p.vertexMissing) == 0 && len(p.bindGroupsMissing) == 0 {
		return true
	}
	if missingSlotBelow(p.vertexMissingMask, p.vertexMissing, len(p.pipe.desc.VertexBuffers)) {
		return false
	}
	if missingSlotBelow(p.bindGroupsMissingMask, p.bindGroupsMissing, p.pipe.requiredGroups) {
		return false
	}
	return true
}

// Draw draws vertexCount non-indexed vertices starting at firstVertex.
func (p *RenderPass) Draw(vertexCount, firstVertex uint32) {
	if p.ended || p.invalid || !p.drawnBound(false) {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdDraw,
		U0:   vertexCount, U1: firstVertex,
	})
}

// DrawIndexed draws indexCount indexed vertices.
func (p *RenderPass) DrawIndexed(indexCount, firstIndex uint32, baseVertex int32) {
	if p.ended || p.invalid || !p.drawnBound(true) {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdDrawIndexed,
		U0:   indexCount, U1: firstIndex, I0: baseVertex,
	})
}

// DrawInstanced draws instanceCount instances of vertexCount vertices.
func (p *RenderPass) DrawInstanced(vertexCount, instanceCount, firstVertex, firstInstance uint32) {
	if p.ended || p.invalid || !p.drawnBound(false) {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdDrawInstanced,
		U0:   vertexCount, U1: instanceCount, U2: firstVertex, U3: firstInstance,
	})
}

// DrawIndexedInstanced draws instanceCount instances of indexCount indexed vertices.
func (p *RenderPass) DrawIndexedInstanced(indexCount, instanceCount, firstIndex uint32, baseVertex int32, firstInstance uint32) {
	if p.ended || p.invalid || !p.drawnBound(true) {
		return
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind: driver.GPUCmdDrawIndexedInstanced,
		U0:   indexCount, U1: instanceCount, U2: firstIndex, U3: firstInstance, I0: baseVertex,
	})
}

func (p *RenderPass) drawIndirect(indexed bool, buf *Buffer, offset uint64) error {
	if p == nil || p.ended || p.enc == nil || p.enc.dev == nil || p.enc.finished {
		return Error{Code: ErrInvalidDescriptor, Message: "render pass is closed"}
	}
	dev := p.enc.dev
	if !dev.alive() || p.enc.epoch != dev.generation {
		return Error{Code: ErrDeviceLost, Message: "device is lost or disposed"}
	}
	if p.invalid {
		return Error{Code: ErrInvalidDescriptor, Message: "render pass is invalid"}
	}
	name, argSize, kind := "DrawIndirect", uint64(16), driver.GPUCmdDrawIndirect
	if indexed {
		name, argSize, kind = "DrawIndexedIndirect", uint64(20), driver.GPUCmdDrawIndexedIndirect
	}
	if !buf.Valid() || buf.dev.Load() != dev || buf.epoch.Load() != p.enc.epoch {
		return Error{Code: ErrInvalidDescriptor, Message: name + " requires a live Buffer"}
	}
	if buf.usage&UsageIndirect == 0 {
		return Error{Code: ErrInvalidDescriptor, Message: name + " buffer lacks UsageIndirect"}
	}
	if offset%4 != 0 || offset > buf.size.Load() || buf.size.Load()-offset < argSize {
		return Error{Code: ErrInvalidDescriptor, Message: fmt.Sprintf("%s offset must be 4-byte aligned with at least %d bytes remaining", name, argSize)}
	}
	if !p.drawnBound(indexed) {
		return nil
	}
	p.pass.Commands = append(p.pass.Commands, driver.GPUCommand{
		Kind:   kind,
		ID:     buf.id.Load(),
		Offset: offset,
	})
	return nil
}

// DrawIndirect draws primitives whose arguments (vertexCount, instanceCount, firstVertex, firstInstance as four little-endian uint32 values, 16 bytes) are read from buf at byte offset. buf must have UsageIndirect, and offset must be 4-byte aligned with at least 16 bytes remaining. A firstInstance other than 0 needs Features.IndirectFirstInstance.
//
// On Android it needs OpenGL ES 3.1, which a device with Features.Compute has: on OpenGL ES 3.0 the draw is left out and the view gets ErrUnsupported. A pipeline that both reads WGSL's instance_index and has vertex buffers that step by instance cannot draw indirectly on Android and other OpenGL ES devices without GL_EXT_base_instance: the draw is left out and the view gets ErrUnsupported.
func (p *RenderPass) DrawIndirect(buf *Buffer, offset uint64) error {
	return p.drawIndirect(false, buf, offset)
}

// DrawIndexedIndirect draws indexed primitives whose arguments (indexCount, instanceCount, firstIndex as uint32, baseVertex as int32, firstInstance as uint32, 20 bytes) are read from buf at byte offset. buf must have UsageIndirect, and offset must be 4-byte aligned with at least 20 bytes remaining. A firstInstance other than 0 needs Features.IndirectFirstInstance. DrawIndirect says what it needs on Android and other OpenGL ES devices.
func (p *RenderPass) DrawIndexedIndirect(buf *Buffer, offset uint64) error {
	return p.drawIndirect(true, buf, offset)
}

// End finishes the render pass and appends it to its owning Encoder.
func (p *RenderPass) End() {
	if p.ended {
		return
	}
	p.ended = true
	if !p.invalid && p.enc != nil && !p.enc.finished {
		p.enc.passes = append(p.enc.passes, p.pass)
		if p.enc.dev != nil {
			p.enc.dev.passSizes.notePass(p.key, len(p.pass.Commands), len(p.dynOffsets))
		}
	}
}

// Submit hands pending resource ops, flushed ring-buffer slices, and cmds
// directly to the platform backend off-commit (zero UI view-tree commits per frame).
// Submissions are suppressed while the device is lost or suspended (app in background).
func (d *Device) Submit(cmds ...*CommandBuffer) {
	if !d.alive() || d.suspended.Load() {
		if d != nil && d.inFrame {
			d.fenceMu.Lock()
			active := d.activeFence
			d.activeFence = nil
			d.fenceMu.Unlock()
			if active != nil {
				active.signal()
			}
			d.inFrame = false
		}
		return
	}
	var (
		frameIdx  uint64
		frameSlot int
		fence     *FrameFence
	)
	if d.inFrame {
		frameIdx = d.activeFrameIndex
		frameSlot = d.activeFrameSlot
		d.fenceMu.Lock()
		fence = d.activeFence
		d.activeFence = nil
		d.fenceMu.Unlock()
		d.inFrame = false
		d.frameIndex++
	} else {
		frameIdx = d.frameIndex
		frameSlot = int(frameIdx % uint64(d.FramesInFlight()))
		fence = newFrameFence(fenceIDGen.Add(1), frameIdx, frameSlot)
	}
	d.flushRingBuffers(frameSlot)

	d.opMu.Lock()
	ops := d.takeOpsLocked()
	d.opMu.Unlock()

	frame := driver.GPUFrame{
		Generation:  d.generation,
		FrameIndex:  frameIdx,
		FrameSlot:   frameSlot,
		FenceID:     fence.id,
		Ops:         ops,
		Present:     len(cmds) > 0,
		PresentMode: driver.GPUPresentMode(d.presentMode),
	}
	for _, cb := range cmds {
		if cb == nil || cb.dev != d || cb.epoch != d.generation {
			continue
		}
		passOffset := len(frame.Passes)
		copyOffset := len(frame.Copies)
		d.reportRefusals(cb.refusals, passOffset)
		appendFrameDebugOps(&frame, cb.debugOps, passOffset)
		for _, cp := range cb.copies {
			cp.PassIndex += passOffset
			frame.Copies = append(frame.Copies, cp)
		}
		for _, ao := range cb.accelOps {
			ao.PassIndex += passOffset
			ao.AfterCopies += copyOffset
			frame.AccelOps = append(frame.AccelOps, ao)
		}
		frame.Passes = append(frame.Passes, cb.passes...)
	}
	if len(frame.Ops) == 0 && len(frame.Copies) == 0 && len(frame.AccelOps) == 0 && len(frame.Passes) == 0 && len(frame.DebugOps) == 0 {
		fence.signal()
		d.setSlotFence(frameSlot, fence)
		return
	}
	d.registerFence(fence)
	fid := fence.id
	frame.OnComplete = func() {
		d.completeFence(fid)
	}
	d.dispatchFrame(frame)
}

// ReadTexture asynchronously copies region of tex back to CPU bytes and
// invokes fn as described on Device.
//
// The bytes run top row first, a pixel after another with no row padding, in the same layout on every backend for these formats: the 8-bit RGBA and BGRA formats as four bytes R, G, B, A; FormatRGBA16Float as four little-endian half floats; FormatRGBA32Float as four little-endian float32s; FormatR32Float as one; the 16-bit formats as the little-endian uint16s or half floats of the channels they have; and FormatRG11B10Float and FormatRGB10A2Unorm as the little-endian uint32 they pack. Metal refuses other formats; for FormatR8Unorm and FormatRG8Unorm, Direct3D 11 returns the bytes the texture stores, and OpenGL and the software GPU four bytes RGBA. The software GPU reads a depth texture back as a little-endian float32 per texel.
func (d *Device) ReadTexture(tex *Texture, region TextureRegion, fn func(rgba []byte, err error)) {
	if !d.alive() {
		if fn != nil {
			fn(nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"})
		}
		return
	}
	if tex == nil || !tex.Valid() || tex.dev.Load() != d {
		if fn != nil {
			fn(nil, Error{Code: ErrInvalidDescriptor, Message: "ReadTexture requires a live Texture"})
		}
		return
	}
	if tex.external {
		if fn != nil {
			fn(nil, Error{Code: ErrInvalidDescriptor, Message: "ReadTexture cannot read an imported texture; render it to a texture and read that"})
		}
		return
	}
	rid := readbackIDGen.Add(1)
	d.opMu.Lock()
	d.readbacks[rid] = fn
	d.pendingOps = append(d.pendingOps, driver.GPUResourceOp{
		Kind:       driver.GPUOpReadTexture,
		ID:         tex.id.Load(),
		ReadbackID: rid,
		ReadbackRegion: driver.GPUTextureRegion{
			MipLevel:   region.MipLevel,
			ArrayLayer: region.ArrayLayer,
			X:          region.X,
			Y:          region.Y,
			Z:          region.Z,
			Width:      region.Width,
			Height:     region.Height,
		},
	})
	d.opMu.Unlock()
	d.flushOpsOnly()
}

// ReadBuffer asynchronously copies size bytes from buf starting at offset back to CPU memory and invokes fn as described on Device. If size is 0, it reads from offset to the end of buf. buf must have UsageCopySrc. Buffer readback is part of the compute feature set: it returns ErrUnsupported when SupportsCompute() is false.
func (d *Device) ReadBuffer(buf *Buffer, offset, size uint64, fn func(data []byte, err error)) {
	if !d.alive() {
		if fn != nil {
			fn(nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"})
		}
		return
	}
	if !d.features.Compute {
		if fn != nil {
			fn(nil, Error{Code: ErrUnsupported, Message: "buffer readback is not supported on this device"})
		}
		return
	}
	if !buf.Valid() || buf.dev.Load() != d {
		if fn != nil {
			fn(nil, Error{Code: ErrInvalidDescriptor, Message: "ReadBuffer requires a live Buffer"})
		}
		return
	}
	if buf.usage&UsageCopySrc == 0 {
		if fn != nil {
			fn(nil, Error{Code: ErrInvalidDescriptor, Message: "ReadBuffer requires UsageCopySrc on the buffer"})
		}
		return
	}
	if offset > buf.size.Load() {
		if fn != nil {
			fn(nil, Error{Code: ErrInvalidDescriptor, Message: "ReadBuffer offset out of bounds"})
		}
		return
	}
	if size == 0 {
		size = buf.size.Load() - offset
	}
	if offset+size > buf.size.Load() {
		if fn != nil {
			fn(nil, Error{Code: ErrInvalidDescriptor, Message: "ReadBuffer range out of bounds"})
		}
		return
	}
	rid := readbackIDGen.Add(1)
	d.opMu.Lock()
	d.readbacks[rid] = fn
	d.pendingOps = append(d.pendingOps, driver.GPUResourceOp{
		Kind:         driver.GPUOpReadBuffer,
		ID:           buf.id.Load(),
		Offset:       offset,
		ReadbackID:   rid,
		ReadbackSize: size,
	})
	d.opMu.Unlock()
	d.flushOpsOnly()
}

// ReadSurface asynchronously copies the view's current swapchain color buffer
// back to CPU RGBA bytes and invokes fn as described on Device.
func (d *Device) ReadSurface(fn func(rgba []byte, err error)) {
	if !d.alive() {
		if fn != nil {
			fn(nil, Error{Code: ErrDeviceLost, Message: "device is lost or disposed"})
		}
		return
	}
	rid := readbackIDGen.Add(1)
	d.opMu.Lock()
	d.readbacks[rid] = fn
	d.pendingOps = append(d.pendingOps, driver.GPUResourceOp{
		Kind:            driver.GPUOpReadTexture,
		ReadbackID:      rid,
		ReadbackSurface: true,
	})
	d.opMu.Unlock()
	d.flushOpsOnly()
}

// Frame is the per-frame recording context handed to ViewProps.OnFrame or
// returned by Device.BeginFrame.
type Frame struct {
	dev        *Device
	enc        *Encoder
	at         time.Time
	delta      time.Duration
	frameIndex uint64
	frameSlot  int
	fence      *FrameFence
	submitted  bool
	ended      bool
}

// BeginFrame acquires the next ring-buffer slot (frame % FramesInFlight),
// waits on that slot's previous FrameFence so the CPU never overwrites memory
// still being read by the GPU, resets all live RingBuffers for that slot, and
// returns a Frame ready for recording.
func (d *Device) BeginFrame(at time.Time) *Frame {
	idx := d.frameIndex
	slot := int(idx % uint64(d.FramesInFlight()))
	if prev := d.SlotFence(slot); prev != nil {
		prev.Wait()
	}
	d.forEachRingBuffer(func(rb *RingBuffer) {
		rb.resetSlot(slot)
	})
	fence := newFrameFence(fenceIDGen.Add(1), idx, slot)
	d.inFrame = true
	d.activeFrameIndex = idx
	d.activeFrameSlot = slot
	d.fenceMu.Lock()
	d.activeFence = fence
	d.fenceMu.Unlock()
	return &Frame{
		dev:        d,
		enc:        d.BeginEncoder(),
		at:         at,
		frameIndex: idx,
		frameSlot:  slot,
		fence:      fence,
	}
}

// EndFrame finalizes f. If f has not yet been submitted and has recorded passes,
// copies, pending ops, or ring-buffer writes, EndFrame submits it; otherwise it
// completes f's frame slot and advances to the next slot cleanly. Safe to call
// more than once or after Frame.Submit.
func (d *Device) EndFrame(f *Frame) {
	if f == nil || f.ended {
		return
	}
	if !f.submitted {
		hasWork := len(f.enc.passes) > 0 || len(f.enc.copies) > 0 || d.hasPendingOps() || d.hasDirtyRingBuffers(f.frameSlot)
		if hasWork {
			f.Submit()
			return
		}
		f.submitted = true
		f.ended = true
		d.fenceMu.Lock()
		isActive := d.inFrame && d.activeFence == f.fence
		if isActive {
			d.activeFence = nil
		}
		d.fenceMu.Unlock()
		if isActive {
			d.inFrame = false
			d.frameIndex++
		}
		f.fence.signal()
		d.setSlotFence(f.frameSlot, f.fence)
		return
	}
	f.ended = true
}

// Device returns the owning GPU Device.
// Device returns the device the encoder records for, or nil for a nil encoder.
func (e *Encoder) Device() *Device {
	if e == nil {
		return nil
	}
	return e.dev
}

// Device returns the device the pass records into, or nil for a nil pass.
func (p *RenderPass) Device() *Device {
	if p == nil {
		return nil
	}
	return p.enc.Device()
}

// Device returns the device the pass records into, or nil for a nil pass.
func (p *ComputePass) Device() *Device {
	if p == nil {
		return nil
	}
	return p.enc.Device()
}

func (f *Frame) Device() *Device { return f.dev }

// Time returns the frame's display timestamp.
func (f *Frame) Time() time.Time { return f.at }

// Delta returns the elapsed time since the previous frame.
func (f *Frame) Delta() time.Duration { return f.delta }

// Size returns the current swapchain dimensions in physical pixels.
func (f *Frame) Size() (width, height int) { return f.dev.SurfaceSize() }

// PassTimings returns the most recently completed GPU frame's per-pass timings (or the current frame's timings after Submit on synchronous software devices).
func (f *Frame) PassTimings() []PassTiming {
	if f == nil || f.dev == nil {
		return nil
	}
	return f.dev.LastPassTimings()
}

// PushDebugGroup begins a nested debug group on this frame's encoder. It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (f *Frame) PushDebugGroup(label string) {
	if f != nil && f.enc != nil {
		f.enc.PushDebugGroup(label)
	}
}

// PopDebugGroup closes the most recent Frame.PushDebugGroup. It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (f *Frame) PopDebugGroup() {
	if f != nil && f.enc != nil {
		f.enc.PopDebugGroup()
	}
}

// InsertDebugMarker inserts an instantaneous debug marker on this frame's encoder. It is a zero-cost no-op in release builds (without nsgodev or nsgotest).
func (f *Frame) InsertDebugMarker(label string) {
	if f != nil && f.enc != nil {
		f.enc.InsertDebugMarker(label)
	}
}

// FrameIndex returns this frame's monotonic frame index.
func (f *Frame) FrameIndex() uint64 { return f.frameIndex }

// FrameSlot returns this frame's ring-buffer slot index [0, FramesInFlight).
func (f *Frame) FrameSlot() int { return f.frameSlot }

// Waker returns a goroutine-safe Waker for the gpu.View owning d. Calling
// Waker.Wake() from any goroutine schedules a single OnFrame pass on views
// configured with ViewProps.OnDemand (coalescing concurrent wakes). On
// standalone renderers or a lost/nil Device, Waker returns a valid no-op Waker.
func (d *Device) Waker() *Waker {
	if d == nil || d.waker == nil {
		return &Waker{}
	}
	return d.waker
}

// Fence returns the FrameFence signaled when the GPU finishes executing f.
func (f *Frame) Fence() *FrameFence { return f.fence }

// OnDone registers fn to run once when the GPU finishes executing f's submitted
// commands (or immediately if f has no GPU work, is dropped, or is already
// complete). Safe to call multiple times per frame; ideal for releasing
// externally imported GPU textures (IOSurface, DMA-BUF, DXGI) once the GPU is
// done sampling them. Callbacks may run on the backend's completion goroutine.
func (f *Frame) OnDone(fn func()) {
	if fn == nil {
		return
	}
	if f == nil || f.fence == nil {
		fn()
		return
	}
	f.fence.OnDone(fn)
}

// BeginRenderPass starts a RenderPass recorded into this frame.
func (f *Frame) BeginRenderPass(desc RenderPassDesc) *RenderPass {
	return f.enc.BeginRenderPass(desc)
}

// BeginComputePass starts a ComputePass recorded into this frame.
func (f *Frame) BeginComputePass() *ComputePass {
	return f.enc.BeginComputePass()
}

// CopyBufferToBuffer records a buffer copy into this frame.
func (f *Frame) CopyBufferToBuffer(src *Buffer, srcOffset uint64, dst *Buffer, dstOffset, size uint64) {
	f.enc.CopyBufferToBuffer(src, srcOffset, dst, dstOffset, size)
}

// CopyBufferToTexture records a buffer-to-texture copy into this frame.
func (f *Frame) CopyBufferToTexture(src BufferCopy, dst TextureCopy, width, height, layers uint32) {
	f.enc.CopyBufferToTexture(src, dst, width, height, layers)
}

// CopyTextureToTexture records a texture-to-texture copy into this frame.
func (f *Frame) CopyTextureToTexture(src, dst TextureCopy, width, height, layers uint32) {
	f.enc.CopyTextureToTexture(src, dst, width, height, layers)
}

// ResolveTexture explicitly resolves a multisampled texture into a single-sampled texture.
func (f *Frame) ResolveTexture(src, dst TextureCopy) {
	f.enc.ResolveTexture(src, dst)
}

// Submit submits this frame's recorded commands off-commit and ends the frame.
// Safe to call once; ViewProps.OnFrame automatically finishes the frame if the
// callback does not call Submit or End.
func (f *Frame) Submit() {
	if f == nil || f.submitted {
		return
	}
	f.submitted = true
	f.ended = true
	f.dev.Submit(f.enc.Finish())
}

// End finalizes this frame via Device.EndFrame.
func (f *Frame) End() {
	if f == nil || f.dev == nil {
		return
	}
	f.dev.EndFrame(f)
}
