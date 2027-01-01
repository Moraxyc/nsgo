//go:build js && wasm

package web

import (
	"fmt"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webgl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

type webgpuBuffer struct {
	gpuBuf js.Value
	desc   driver.GPUBufferDesc
	size   uint64
}

type webgpuTexture struct {
	gpuTex  js.Value
	gpuView js.Value // every level and layer, as shaders sample them
	desc    driver.GPUTextureDesc

	attachments map[webgpuSubresource]js.Value // attachmentView's
}

// webgpuSubresource names one mip level of one array layer or cube face.
type webgpuSubresource struct{ mip, layer uint32 }

// attachmentView returns the view of one level and layer, all a pass may draw to, resolve into or depth test with, made once for the texture's life. A volume's view holds every slice of its level, of which the attachment's depthSlice picks one.
func (t *webgpuTexture) attachmentView(mip, layer uint32) js.Value {
	if t.desc.Dimension == driver.GPUDim3D {
		layer = 0
	}
	key := webgpuSubresource{mip, layer}
	if v, ok := t.attachments[key]; ok {
		return v
	}
	v := t.gpuView
	if key != (webgpuSubresource{}) || t.desc.MipLevels > 1 || t.desc.Dimension != driver.GPUDim2D {
		dimension := "2d"
		if t.desc.Dimension == driver.GPUDim3D {
			dimension = "3d"
		}
		v = t.gpuTex.Call("createView", map[string]any{
			"dimension":       dimension,
			"baseMipLevel":    int(mip),
			"mipLevelCount":   1,
			"baseArrayLayer":  int(layer),
			"arrayLayerCount": 1,
		})
	}
	if t.attachments == nil {
		t.attachments = map[webgpuSubresource]js.Value{}
	}
	t.attachments[key] = v
	return v
}

type webgpuSampler struct {
	gpuSampler js.Value
	desc       driver.GPUSamplerDesc
}

type webgpuBindGroupLayout struct {
	gpuLayout js.Value
	desc      driver.GPUBindGroupLayoutDesc
}

type webgpuBindGroup struct {
	gpuBG   js.Value
	desc    driver.GPUBindGroupDesc
	autoBGs map[uint64]js.Value // (pipeID<<16 | slot) -> GPUBindGroup for auto-layout pipelines
}

type webgpuPipeline struct {
	id            driver.GPUID
	gpuPipe       js.Value
	desc          driver.GPUPipelineDesc
	hasAutoLayout bool
}

type webgpuBackend struct {
	g      *gpuView
	device js.Value
	queue  js.Value
	ctx    js.Value

	surfaceFormat    driver.GPUTextureFormat
	surfaceFormatStr string
	depthFormat      driver.GPUTextureFormat
	formatUsages     map[driver.GPUTextureFormat]driver.GPUFormatUsage // the extended formats
	depthFormatStr   string
	sampleCount      int
	width, height    int

	depthTex       js.Value
	depthView      js.Value
	msaaColorTex   js.Value
	msaaColorView  js.Value
	lastSurfaceTex js.Value
	hasPresented   bool

	buffers       map[driver.GPUID]*webgpuBuffer
	textures      map[driver.GPUID]*webgpuTexture
	samplers      map[driver.GPUID]*webgpuSampler
	layouts       map[driver.GPUID]*webgpuBindGroupLayout
	bindGroups    map[driver.GPUID]*webgpuBindGroup
	pipelines     map[driver.GPUID]*webgpuPipeline
	mipmapShader  js.Value
	mipmapSampler js.Value
	mipmapPipes   map[driver.GPUTextureFormat]js.Value

	devListeners     listeners
	timestampQueries bool
	destroyed        bool
}

func webgpuHasFeature(obj js.Value, name string) bool {
	if !obj.Truthy() {
		return false
	}
	feats := obj.Get("features")
	if !feats.Truthy() {
		return false
	}
	if fn := feats.Get("has"); fn.Type() == js.TypeFunction {
		return feats.Call("has", name).Bool()
	}
	return false
}

func (g *gpuView) initWebGPU() {
	navGPU := js.Global().Get("navigator").Get("gpu")
	if !navGPU.Truthy() {
		g.initWebGL2()
		return
	}
	adapterPromise := navGPU.Call("requestAdapter")
	g.promiseThen(adapterPromise, func(adapter js.Value) {
		if g.ctrl.State == webgl.StateDestroyed {
			return
		}
		if !adapter.Truthy() {
			g.initWebGL2()
			return
		}
		var compFeatures []any
		if af := adapter.Get("features"); af.Truthy() {
			for _, name := range []string{"texture-compression-bc", "texture-compression-etc2", "texture-compression-astc", "float32-filterable", "float32-blendable", "rg11b10ufloat-renderable", "texture-formats-tier1", "indirect-first-instance"} {
				if af.Call("has", name).Bool() {
					compFeatures = append(compFeatures, name)
				}
			}
		}
		var requestDev func(withTimestamps bool)
		requestDev = func(withTimestamps bool) {
			reqFeatures := append([]any(nil), compFeatures...)
			if withTimestamps {
				reqFeatures = append(reqFeatures, "timestamp-query")
			}
			var devicePromise js.Value
			if len(reqFeatures) > 0 {
				devicePromise = adapter.Call("requestDevice", map[string]any{
					"requiredFeatures": reqFeatures,
				})
			} else {
				devicePromise = adapter.Call("requestDevice")
			}
			g.promiseThen(devicePromise, func(device js.Value) {
				if g.ctrl.State == webgl.StateDestroyed {
					if device.Truthy() {
						device.Call("destroy")
					}
					return
				}
				if !device.Truthy() {
					if withTimestamps {
						requestDev(false)
						return
					}
					g.initWebGL2()
					return
				}
				ctx := g.canvas.Call("getContext", "webgpu")
				if !ctx.Truthy() {
					device.Call("destroy")
					g.initWebGL2()
					return
				}
				g.finishWebGPUInit(navGPU, adapter, device, ctx)
			}, func(js.Value) {
				if g.ctrl.State == webgl.StateDestroyed {
					return
				}
				if withTimestamps {
					requestDev(false)
					return
				}
				g.initWebGL2()
			})
		}
		requestDev(webgpuHasFeature(adapter, "timestamp-query"))
	}, func(js.Value) {
		if g.ctrl.State == webgl.StateDestroyed {
			return
		}
		g.initWebGL2()
	})
}

func (g *gpuView) finishWebGPUInit(navGPU, adapter, device, ctx js.Value) {
	prefStr := "bgra8unorm"
	if fn := navGPU.Get("getPreferredCanvasFormat"); fn.Type() == js.TypeFunction {
		if s := navGPU.Call("getPreferredCanvasFormat").String(); s != "" {
			prefStr = s
		}
	}
	surfFmt := driverFormatFromWebGPU(prefStr)

	cfgObj := map[string]any{
		"device":    device,
		"format":    prefStr,
		"alphaMode": "premultiplied",
		"usage":     int(webgpuTexRenderAttachment | webgpuTexCopySrc | webgpuTexCopyDst),
	}
	ctx.Call("configure", cfgObj)

	samples := g.ctrl.Config.SampleCount
	if samples <= 0 {
		samples = 1
	}
	if samples > 1 {
		samples = 4
	}
	depthFmt := g.ctrl.Config.DepthFormat
	depthFmtStr := ""
	if depthFmt.IsDepth() {
		depthFmtStr = wgslTextureFormat(depthFmt)
	}

	hasTS := webgpuHasFeature(device, "timestamp-query")
	b := &webgpuBackend{
		g:                g,
		device:           device,
		queue:            device.Get("queue"),
		ctx:              ctx,
		surfaceFormat:    surfFmt,
		surfaceFormatStr: prefStr,
		depthFormat:      depthFmt,
		depthFormatStr:   depthFmtStr,
		sampleCount:      samples,
		width:            g.ctrl.Width,
		height:           g.ctrl.Height,
		timestampQueries: hasTS,
		formatUsages:     webgpuFormatUsages(device),
		buffers:          map[driver.GPUID]*webgpuBuffer{},
		textures:         map[driver.GPUID]*webgpuTexture{},
		samplers:         map[driver.GPUID]*webgpuSampler{},
		layouts:          map[driver.GPUID]*webgpuBindGroupLayout{},
		bindGroups:       map[driver.GPUID]*webgpuBindGroup{},
		pipelines:        map[driver.GPUID]*webgpuPipeline{},
	}
	b.recreateSwapchainAttachments()

	// Listen for asynchronous validation / OOM errors.
	b.devListeners.on(device, "uncapturederror", func(e js.Value) {
		if b.destroyed || g.ctrl.State == webgl.StateDestroyed {
			return
		}
		errVal := e.Get("error")
		code := driver.GPUErrorFailed
		if errVal.Truthy() {
			if ctor := errVal.Get("constructor"); ctor.Truthy() {
				if ctor.Get("name").String() == "GPUOutOfMemoryError" {
					code = driver.GPUErrorOutOfMemory
				}
			}
		}
		g.emitEvent(g.ctrl.MakeError(code, jsErrorMessage(errVal)))
	})

	// Watch device.lost -> EventGPU (GPUEventDeviceLost) and recover on resets.
	if lostPromise := device.Get("lost"); lostPromise.Truthy() {
		g.promiseThen(lostPromise, func(info js.Value) {
			if b.destroyed || g.ctrl.State == webgl.StateDestroyed {
				return
			}
			reasonStr := ""
			msg := "WebGPU device lost"
			if info.Truthy() {
				if r := info.Get("reason"); r.Type() == js.TypeString {
					reasonStr = r.String()
				}
				if m := info.Get("message"); m.Type() == js.TypeString && m.String() != "" {
					msg = m.String()
				}
			}
			reason := webgpuLostReason(reasonStr)
			b.cleanupResources(false)
			if g.backend == b {
				g.backend = nil
			}
			// The lost device will never report the frames it was running.
			g.finishAllFrames()
			if ev := g.ctrl.MarkLost(reason, msg); ev != nil {
				g.emitEvent(ev)
			}
			// Recover automatically on non-explicit destruction (e.g. driver/GPU reset).
			if reason != driver.GPULostDestroyed && g.ctrl.State == webgl.StateLost {
				g.startInit()
			}
		}, nil)
	}

	g.backend = b
	limits := readWebGPULimits(device)
	features := driver.GPUFeatures{
		StorageBuffers:   true,
		Compute:          false,
		MSAA4x:           true,
		Depth32Float:     true,
		Anisotropy:       true,
		TimestampQueries: b.timestampQueries,
		Texture3D:        true,
		FormatUsages:     b.formatUsages,
	}
	if df := device.Get("features"); df.Truthy() {
		features.TextureCompressionBC = df.Call("has", "texture-compression-bc").Bool()
		features.TextureCompressionETC2 = df.Call("has", "texture-compression-etc2").Bool()
		features.IndirectFirstInstance = df.Call("has", "indirect-first-instance").Bool()
		features.TextureCompressionASTC = df.Call("has", "texture-compression-astc").Bool()
	}
	adapterInfo := readWebGPUAdapterInfo(adapter)
	if ev := g.ctrl.MarkReady(webgl.BackendWebGPU, surfFmt, limits, features, adapterInfo); ev != nil {
		g.emitEvent(ev)
	}
}

// webgpuFormatUsages is what device does with the extended formats, by the WebGPU specification's texture format capabilities. Stencil8 is left out, because no attachment here is stencil alone.
func webgpuFormatUsages(device js.Value) map[driver.GPUTextureFormat]driver.GPUFormatUsage {
	const all = driver.GPUFormatSampled | driver.GPUFormatFilterable | driver.GPUFormatRenderable | driver.GPUFormatBlendable | driver.GPUFormatMultisampled
	// A pass cannot resolve either 32-bit float format.
	float32 := driver.GPUFormatSampled | driver.GPUFormatRenderable
	if webgpuHasFeature(device, "float32-filterable") {
		float32 |= driver.GPUFormatFilterable
	}
	if webgpuHasFeature(device, "float32-blendable") {
		float32 |= driver.GPUFormatBlendable
	}
	rg11b10 := driver.GPUFormatSampled | driver.GPUFormatFilterable
	if webgpuHasFeature(device, "rg11b10ufloat-renderable") {
		rg11b10 = all
	}
	usages := map[driver.GPUTextureFormat]driver.GPUFormatUsage{
		driver.GPUFormatBGRA8UnormSRGB: all,
		driver.GPUFormatRG11B10Float:   rg11b10,
		driver.GPUFormatR32Float:       float32,
		driver.GPUFormatRGBA32Float:    float32,
		driver.GPUFormatR16Float:       all,
		driver.GPUFormatRG16Float:      all,
	}
	if webgpuHasFeature(device, "texture-formats-tier1") {
		// No sampler reads these, and no pass resolves them.
		const unorm16 = driver.GPUFormatSampled | driver.GPUFormatRenderable | driver.GPUFormatBlendable
		usages[driver.GPUFormatR16Unorm] = unorm16
		usages[driver.GPUFormatRG16Unorm] = unorm16
		usages[driver.GPUFormatRGBA16Unorm] = unorm16
	}
	return usages
}

// unfilterable reports whether a bind group layout must say that no sampler reads f.
func (b *webgpuBackend) unfilterable(f driver.GPUTextureFormat) bool {
	return f.IsExtended() && b.formatUsages[f]&driver.GPUFormatFilterable == 0
}

func readWebGPUAdapterInfo(adapter js.Value) driver.GPUAdapterInfo {
	if !adapter.Truthy() {
		return driver.GPUAdapterInfo{}
	}
	info := adapter.Get("info")
	if !info.Truthy() {
		return driver.GPUAdapterInfo{}
	}
	str := func(key string) string {
		if v := info.Get(key); v.Type() == js.TypeString {
			return v.String()
		}
		return ""
	}
	desc := str("description")
	if desc == "" {
		desc = str("device")
	}
	arch := str("architecture")
	return driver.GPUAdapterInfo{
		Vendor:       str("vendor"),
		Architecture: arch,
		Description:  desc,
		// Browsers moved isFallbackAdapter from the adapter to its info.
		Software: info.Get("isFallbackAdapter").Truthy() || adapter.Get("isFallbackAdapter").Truthy() || driver.IsSoftwareGPU(arch) || driver.IsSoftwareGPU(desc),
	}
}

func readWebGPULimits(device js.Value) driver.GPULimits {
	var l driver.GPULimits
	lim := device.Get("limits")
	if lim.Truthy() {
		if v := lim.Get("maxTextureDimension2D"); v.Type() == js.TypeNumber {
			l.MaxTextureDimension2D = uint32(v.Int())
		}
		if v := lim.Get("maxTextureDimension3D"); v.Type() == js.TypeNumber {
			l.MaxTextureDimension3D = uint32(v.Int())
		}
		if v := lim.Get("maxBufferSize"); v.Type() == js.TypeNumber {
			l.MaxBufferSize = uint64(v.Float())
		}
		if v := lim.Get("maxUniformBufferBindingSize"); v.Type() == js.TypeNumber {
			l.MaxUniformBufferSize = uint64(v.Float())
		}
		if v := lim.Get("maxBindGroups"); v.Type() == js.TypeNumber {
			l.MaxBindGroups = uint32(v.Int())
		}
		if v := lim.Get("maxVertexBuffers"); v.Type() == js.TypeNumber {
			l.MaxVertexBuffers = uint32(v.Int())
		}
		if v := lim.Get("maxVertexAttributes"); v.Type() == js.TypeNumber {
			l.MaxVertexAttributes = uint32(v.Int())
		}
		if v := lim.Get("maxColorAttachments"); v.Type() == js.TypeNumber {
			l.MaxColorAttachments = uint32(v.Int())
		}
		if v := lim.Get("minUniformBufferOffsetAlignment"); v.Type() == js.TypeNumber {
			l.MinUniformBufferAlignment = uint32(v.Int())
		}
	}
	return webgl.ClampLimits(l)
}

func (b *webgpuBackend) destroySwapchainAttachments() {
	if b.depthTex.Truthy() {
		b.depthTex.Call("destroy")
		b.depthTex = js.Undefined()
		b.depthView = js.Undefined()
	}
	if b.msaaColorTex.Truthy() {
		b.msaaColorTex.Call("destroy")
		b.msaaColorTex = js.Undefined()
		b.msaaColorView = js.Undefined()
	}
	if b.lastSurfaceTex.Truthy() {
		b.lastSurfaceTex.Call("destroy")
		b.lastSurfaceTex = js.Undefined()
	}
	b.hasPresented = false
}

func (b *webgpuBackend) recreateSwapchainAttachments() {
	b.destroySwapchainAttachments()
	if b.destroyed || !b.device.Truthy() || b.width <= 0 || b.height <= 0 {
		return
	}
	b.lastSurfaceTex = b.device.Call("createTexture", map[string]any{
		"size":   []any{b.width, b.height, 1},
		"format": b.surfaceFormatStr,
		"usage":  int(webgpuTexCopySrc | webgpuTexCopyDst | webgpuTexRenderAttachment),
	})
	if b.depthFormatStr != "" {
		b.depthTex = b.device.Call("createTexture", map[string]any{
			"size":        []any{b.width, b.height, 1},
			"format":      b.depthFormatStr,
			"sampleCount": b.sampleCount,
			"usage":       int(webgpuTexRenderAttachment),
		})
		b.depthView = b.depthTex.Call("createView")
	}
	if b.sampleCount > 1 {
		b.msaaColorTex = b.device.Call("createTexture", map[string]any{
			"size":        []any{b.width, b.height, 1},
			"format":      b.surfaceFormatStr,
			"sampleCount": b.sampleCount,
			"usage":       int(webgpuTexRenderAttachment),
		})
		b.msaaColorView = b.msaaColorTex.Call("createView")
	}
}

func (b *webgpuBackend) ensureDefaultDepth() {
	if b.depthView.Truthy() || b.destroyed {
		return
	}
	if b.depthFormatStr == "" {
		b.depthFormat = driver.GPUFormatDepth24Plus
		b.depthFormatStr = "depth24plus"
	}
	b.depthTex = b.device.Call("createTexture", map[string]any{
		"size":        []any{max(b.width, 1), max(b.height, 1), 1},
		"format":      b.depthFormatStr,
		"sampleCount": b.sampleCount,
		"usage":       int(webgpuTexRenderAttachment),
	})
	b.depthView = b.depthTex.Call("createView")
}

func (b *webgpuBackend) resize(width, height int) {
	if b.destroyed {
		return
	}
	b.width = max(width, 1)
	b.height = max(height, 1)
	b.recreateSwapchainAttachments()
}

func (b *webgpuBackend) submit(frame driver.GPUFrame) {
	if b.destroyed || !b.device.Truthy() {
		return
	}
	var readbacks []driver.GPUResourceOp
	for _, op := range frame.Ops {
		if op.Kind == driver.GPUOpReadTexture {
			readbacks = append(readbacks, op)
			continue
		}
		b.execOp(op)
	}

	if len(frame.Copies) > 0 || len(frame.Passes) > 0 {
		enc := b.device.Call("createCommandEncoder")
		var (
			swapTex     js.Value
			querySet    js.Value
			resolveBuf  js.Value
			readBuf     js.Value
			timedPasses []webgpuTimedPass
		)
		if b.timestampQueries {
			timedCount := 0
			for _, pass := range frame.Passes {
				if pass.TimingLabel != "" || pass.TimestampQueryID != 0 {
					timedCount++
				}
			}
			if timedCount > 0 {
				queryCount := timedCount * 2
				resolveSize := queryCount * 8
				querySet = b.device.Call("createQuerySet", map[string]any{
					"type":  "timestamp",
					"count": queryCount,
				})
				resolveBuf = b.device.Call("createBuffer", map[string]any{
					"size":  resolveSize,
					"usage": int(webgpuBufQueryResolve | webgpuBufCopySrc),
				})
				readBuf = b.device.Call("createBuffer", map[string]any{
					"size":  resolveSize,
					"usage": int(webgpuBufCopyDst | webgpuBufMapRead),
				})
				timedPasses = make([]webgpuTimedPass, 0, timedCount)
			}
		}
		copyIdx := 0
		for passIdx, pass := range frame.Passes {
			for ; copyIdx < len(frame.Copies) && frame.Copies[copyIdx].PassIndex <= passIdx; copyIdx++ {
				b.execCopy(enc, frame.Copies[copyIdx])
			}
			var tsWrites map[string]any
			if querySet.Truthy() && (pass.TimingLabel != "" || pass.TimestampQueryID != 0) {
				idx := len(timedPasses) * 2
				tsWrites = map[string]any{
					"querySet":                  querySet,
					"beginningOfPassWriteIndex": idx,
					"endOfPassWriteIndex":       idx + 1,
				}
				timedPasses = append(timedPasses, webgpuTimedPass{
					label:     pass.TimingLabel,
					passIndex: passIdx,
					queryID:   pass.TimestampQueryID,
				})
			}
			if b.execPass(enc, pass, &swapTex, tsWrites) && swapTex.Truthy() {
				// swapTex holds the frame's swapchain texture for copy-out below.
			}
		}
		for ; copyIdx < len(frame.Copies); copyIdx++ {
			b.execCopy(enc, frame.Copies[copyIdx])
		}
		if len(timedPasses) > 0 && querySet.Truthy() {
			queryCount := len(timedPasses) * 2
			resolveSize := queryCount * 8
			enc.Call("resolveQuerySet", querySet, 0, queryCount, resolveBuf, 0)
			enc.Call("copyBufferToBuffer", resolveBuf, 0, readBuf, 0, resolveSize)
		}
		if swapTex.Truthy() && b.lastSurfaceTex.Truthy() && b.width > 0 && b.height > 0 {
			enc.Call("copyTextureToTexture",
				map[string]any{"texture": swapTex},
				map[string]any{"texture": b.lastSurfaceTex},
				[]any{b.width, b.height, 1},
			)
			b.hasPresented = true
		}
		cmdBuf := enc.Call("finish")
		b.queue.Call("submit", []any{cmdBuf})
		if len(timedPasses) > 0 && readBuf.Truthy() {
			b.readbackTimestamps(querySet, resolveBuf, readBuf, timedPasses)
		} else if querySet.Truthy() {
			querySet.Call("destroy")
			resolveBuf.Call("destroy")
			readBuf.Call("destroy")
		}
	}

	for _, rb := range readbacks {
		b.execReadTexture(rb)
	}
}

// whenDone waits on the queue's onSubmittedWorkDone; a settled promise either way, or a device already gone, finishes the frames.
func (b *webgpuBackend) whenDone(fn func()) {
	if b.destroyed || !b.queue.Truthy() {
		fn()
		return
	}
	done := func(js.Value) { fn() }
	b.g.promiseThen(b.queue.Call("onSubmittedWorkDone"), done, done)
}

// prepareCapture copies the retained swapchain texture back into the WebGPU
// canvas's current drawing buffer so CanvasRenderingContext2D.drawImage reads
// the rendered frame even after the browser compositor has consumed an earlier presentation.
func (b *webgpuBackend) prepareCapture() {
	if b.destroyed || !b.hasPresented || !b.device.Truthy() || !b.ctx.Truthy() || !b.lastSurfaceTex.Truthy() || b.width <= 0 || b.height <= 0 {
		return
	}
	swapTex := b.ctx.Call("getCurrentTexture")
	if !swapTex.Truthy() {
		return
	}
	enc := b.device.Call("createCommandEncoder")
	enc.Call("copyTextureToTexture",
		map[string]any{"texture": b.lastSurfaceTex},
		map[string]any{"texture": swapTex},
		[]any{b.width, b.height, 1},
	)
	b.queue.Call("submit", []any{enc.Call("finish")})
}

func (b *webgpuBackend) execOp(op driver.GPUResourceOp) {
	switch op.Kind {
	case driver.GPUOpCreateBuffer:
		if op.Buffer == nil {
			return
		}
		if old, ok := b.buffers[op.ID]; ok {
			old.gpuBuf.Call("destroy")
			delete(b.buffers, op.ID)
		}
		desc := *op.Buffer
		alignedSize := alignUp(desc.Size, 4)
		if alignedSize == 0 {
			alignedSize = 4
		}
		mapped := len(desc.Data) > 0
		bufDesc := map[string]any{
			"size":             int(alignedSize),
			"usage":            int(webgpuBufferUsage(desc.Usage)),
			"mappedAtCreation": mapped,
		}
		if desc.Label != "" {
			bufDesc["label"] = desc.Label
		}
		gpuBuf := b.device.Call("createBuffer", bufDesc)
		if mapped {
			arr := js.Global().Get("Uint8Array").New(gpuBuf.Call("getMappedRange"))
			js.CopyBytesToJS(arr, desc.Data)
			gpuBuf.Call("unmap")
		}
		b.buffers[op.ID] = &webgpuBuffer{gpuBuf: gpuBuf, desc: desc, size: alignedSize}
		b.rebuildBindGroupsForBuffer(op.ID)

	case driver.GPUOpWriteBuffer:
		buf, ok := b.buffers[op.ID]
		if !ok || len(op.Data) == 0 {
			return
		}
		data := op.Data
		if rem := len(data) % 4; rem != 0 {
			padded := make([]byte, len(data)+(4-rem))
			copy(padded, data)
			data = padded
		}
		arr := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(arr, data)
		b.queue.Call("writeBuffer", buf.gpuBuf, int(op.Offset), arr)

	case driver.GPUOpDestroyBuffer:
		if buf, ok := b.buffers[op.ID]; ok {
			buf.gpuBuf.Call("destroy")
			delete(b.buffers, op.ID)
			b.rebuildBindGroupsForBuffer(op.ID)
		}

	case driver.GPUOpCreateTexture:
		if op.Texture == nil {
			return
		}
		if old, ok := b.textures[op.ID]; ok {
			old.gpuTex.Call("destroy")
			delete(b.textures, op.ID)
		}
		desc := *op.Texture
		depthOrLayers := max(desc.Layers, 1)
		if desc.Dimension == driver.GPUDim3D {
			depthOrLayers = max(desc.Depth, 1)
		}
		mips := max(desc.MipLevels, 1)
		samples := max(desc.SampleCount, 1)
		texDesc := map[string]any{
			"size":          []any{int(desc.Width), int(desc.Height), int(depthOrLayers)},
			"mipLevelCount": int(mips),
			"sampleCount":   samples,
			"dimension":     webgpuTextureDimension(desc.Dimension),
			"format":        wgslTextureFormat(desc.Format),
			"usage":         int(webgpuTextureUsage(desc.Usage, samples, desc.Format.IsDepth())),
		}
		if desc.Label != "" {
			texDesc["label"] = desc.Label
		}
		gpuTex := b.device.Call("createTexture", texDesc)
		viewDesc := map[string]any{
			"dimension": webgpuTextureViewDimension(desc.Dimension),
		}
		gpuView := gpuTex.Call("createView", viewDesc)
		b.textures[op.ID] = &webgpuTexture{gpuTex: gpuTex, gpuView: gpuView, desc: desc}
		b.rebuildBindGroupsForTexture(op.ID)

	case driver.GPUOpWriteTexture:
		tex, ok := b.textures[op.ID]
		if !ok || len(op.Data) == 0 {
			return
		}
		off := int(op.DataLayout.Offset)
		if off >= len(op.Data) {
			return
		}
		src := op.Data[off:]
		mipW := webgl.MipDim(tex.desc.Width, op.TextureDst.MipLevel)
		mipH := webgl.MipDim(tex.desc.Height, op.TextureDst.MipLevel)
		if tex.desc.Format.IsCompressed() {
			bw, bh := tex.desc.Format.BlockSize()
			bpb := tex.desc.Format.BytesPerBlock()
			if bw == 0 || bh == 0 || bpb == 0 {
				return
			}
			w := mipW - min(op.TextureDst.OriginX, mipW)
			h := mipH - min(op.TextureDst.OriginY, mipH)
			if op.DataLayout.RowsPerImage > 0 && op.DataLayout.RowsPerImage*bh < h {
				h = op.DataLayout.RowsPerImage * bh
			}
			blocksX := (w + bw - 1) / bw
			bpr := op.DataLayout.BytesPerRow
			if bpr == 0 {
				bpr = blocksX * bpb
			} else if bpr < blocksX*bpb {
				blocksX = bpr / bpb
				w = min(blocksX*bw, w)
			}
			minRow := blocksX * bpb
			if blocksX == 0 || uint64(len(src)) < uint64(minRow) {
				return
			}
			maxBlocksY := (h + bh - 1) / bh
			availBlocksY := min(uint32((uint64(len(src))-uint64(minRow))/uint64(bpr))+1, maxBlocksY)
			if availBlocksY == 0 {
				return
			}
			// WebGPU requires compressed writeTexture copySize to be a multiple of block dimensions (physical size).
			copyW := blocksX * bw
			copyH := availBlocksY * bh
			arr := js.Global().Get("Uint8Array").New(len(src))
			js.CopyBytesToJS(arr, src)
			dstObj := map[string]any{
				"texture":  tex.gpuTex,
				"mipLevel": int(op.TextureDst.MipLevel),
				"origin":   []any{int(op.TextureDst.OriginX), int(op.TextureDst.OriginY), int(op.TextureDst.ArrayLayer)},
			}
			layoutObj := map[string]any{
				"offset":       0,
				"bytesPerRow":  int(bpr),
				"rowsPerImage": int(availBlocksY),
			}
			b.queue.Call("writeTexture", dstObj, arr, layoutObj, []any{int(copyW), int(copyH), 1})
			return
		}
		bpp := tex.desc.Format.BytesPerPixel()
		if bpp == 0 {
			bpp = 4
		}
		bpr := op.DataLayout.BytesPerRow
		if bpr == 0 {
			bpr = mipW * bpp
		}
		rows := op.DataLayout.RowsPerImage
		if rows == 0 {
			if bpr > 0 {
				rows = uint32(len(src)) / bpr
			}
			if rows == 0 {
				rows = mipH
			}
		}
		w := mipW - min(op.TextureDst.OriginX, mipW)
		if bpr/bpp < w && bpr >= bpp {
			w = bpr / bpp
		}
		h := min(rows, mipH-min(op.TextureDst.OriginY, mipH))
		if w == 0 || h == 0 {
			return
		}
		originZ := op.TextureDst.ArrayLayer
		depth := uint32(1)
		sliceRows := rows
		if tex.desc.Dimension == driver.GPUDim3D {
			mipD := webgl.MipDim(max(tex.desc.Depth, 1), op.TextureDst.MipLevel)
			originZ = op.TextureDst.OriginZ
			if originZ >= mipD {
				return
			}
			sliceRows = op.DataLayout.RowsPerImage
			if sliceRows == 0 {
				sliceRows = h
			}
			sliceBytes := uint64(bpr) * uint64(max(sliceRows, 1))
			minSlice := uint64(h-1)*uint64(bpr) + uint64(w*bpp)
			if sliceBytes == 0 || uint64(len(src)) < minSlice {
				return
			}
			depth = min(mipD-originZ, uint32((uint64(len(src))-minSlice)/sliceBytes)+1)
			if depth == 0 {
				return
			}
		}
		arr := js.Global().Get("Uint8Array").New(len(src))
		js.CopyBytesToJS(arr, src)
		dstObj := map[string]any{
			"texture":  tex.gpuTex,
			"mipLevel": int(op.TextureDst.MipLevel),
			"origin":   []any{int(op.TextureDst.OriginX), int(op.TextureDst.OriginY), int(originZ)},
		}
		layoutObj := map[string]any{
			"offset":       0,
			"bytesPerRow":  int(bpr),
			"rowsPerImage": int(sliceRows),
		}
		extentObj := []any{int(w), int(h), int(depth)}
		b.queue.Call("writeTexture", dstObj, arr, layoutObj, extentObj)

	case driver.GPUOpCreateTextureFromSource:
		b.execCreateTextureFromSource(op)

	case driver.GPUOpDestroyTexture:
		if tex, ok := b.textures[op.ID]; ok {
			tex.gpuTex.Call("destroy")
			delete(b.textures, op.ID)
			b.rebuildBindGroupsForTexture(op.ID)
		}

	case driver.GPUOpCreateSampler:
		if op.Sampler == nil {
			return
		}
		desc := *op.Sampler
		sDesc := map[string]any{
			"minFilter":     webgpuFilterMode(desc.MinFilter),
			"magFilter":     webgpuFilterMode(desc.MagFilter),
			"mipmapFilter":  webgpuFilterMode(desc.MipmapFilter),
			"addressModeU":  webgpuAddressMode(desc.AddressU),
			"addressModeV":  webgpuAddressMode(desc.AddressV),
			"addressModeW":  webgpuAddressMode(desc.AddressW),
			"maxAnisotropy": int(max(desc.MaxAnisotropy, 1)),
		}
		if desc.Compare != driver.GPUCompareUndefined {
			sDesc["compare"] = webgpuCompareFunc(desc.Compare)
		}
		gpuSamp := b.device.Call("createSampler", sDesc)
		b.samplers[op.ID] = &webgpuSampler{gpuSampler: gpuSamp, desc: desc}

	case driver.GPUOpDestroySampler:
		delete(b.samplers, op.ID)

	case driver.GPUOpCreateBindGroupLayout:
		if op.BindGroupLayout == nil {
			return
		}
		desc := *op.BindGroupLayout
		entries := make([]any, 0, len(desc.Entries))
		for _, e := range desc.Entries {
			entry := map[string]any{
				"binding":    int(e.Binding),
				"visibility": int(webgpuVisibility(e.Visibility)),
			}
			switch e.Type {
			case driver.GPUBindingUniform:
				entry["buffer"] = map[string]any{
					"type":             "uniform",
					"hasDynamicOffset": e.HasDynamicOffset,
				}
			case driver.GPUBindingStorageRead:
				entry["buffer"] = map[string]any{
					"type":             "read-only-storage",
					"hasDynamicOffset": e.HasDynamicOffset,
				}
			case driver.GPUBindingTexture:
				entry["texture"] = map[string]any{
					"sampleType":    "float",
					"viewDimension": "2d",
				}
			case driver.GPUBindingSampler:
				entry["sampler"] = map[string]any{
					"type": "filtering",
				}
			case driver.GPUBindingComparisonSampler:
				entry["sampler"] = map[string]any{
					"type": "comparison",
				}
			}
			entries = append(entries, entry)
		}
		bglDesc := map[string]any{"entries": entries}
		if desc.Label != "" {
			bglDesc["label"] = desc.Label
		}
		gpuLayout := b.device.Call("createBindGroupLayout", bglDesc)
		b.layouts[op.ID] = &webgpuBindGroupLayout{gpuLayout: gpuLayout, desc: desc}

	case driver.GPUOpDestroyBindGroupLayout:
		delete(b.layouts, op.ID)

	case driver.GPUOpCreateBindGroup:
		if op.BindGroup == nil {
			return
		}
		bg := &webgpuBindGroup{desc: *op.BindGroup}
		b.buildBindGroup(bg)
		b.bindGroups[op.ID] = bg

	case driver.GPUOpDestroyBindGroup:
		delete(b.bindGroups, op.ID)

	case driver.GPUOpCreatePipeline:
		if op.Pipeline == nil {
			return
		}
		b.createPipeline(op.ID, *op.Pipeline)

	case driver.GPUOpDestroyPipeline:
		delete(b.pipelines, op.ID)
		for _, bg := range b.bindGroups {
			for k := range bg.autoBGs {
				if driver.GPUID(k>>16) == op.ID {
					delete(bg.autoBGs, k)
				}
			}
		}
	}
}

func (b *webgpuBackend) buildBindGroup(bg *webgpuBindGroup) {
	if bg == nil {
		return
	}
	bg.gpuBG = js.Undefined()
	clear(bg.autoBGs)
	deferToPipeline := false
	for _, e := range bg.desc.Entries {
		if e.Texture != 0 {
			tex, ok := b.textures[e.Texture]
			if !ok {
				// Referenced texture has not finished creating yet (e.g. async
				// CreateTextureFromSource); rebuildBindGroupsForTexture will build bg once ready.
				return
			}
			if tex.desc.Dimension != driver.GPUDim2D || tex.desc.Format.IsDepth() || tex.desc.SampleCount > 1 || b.unfilterable(tex.desc.Format) {
				deferToPipeline = true
				break
			}
		}
	}
	if !deferToPipeline {
		if l, ok := b.layouts[bg.desc.Layout]; ok {
			bg.gpuBG = b.createBindGroupWithLayout(l.gpuLayout, bg.desc)
		}
	}
}

func (b *webgpuBackend) rebuildBindGroupsForTexture(texID driver.GPUID) {
	for _, bg := range b.bindGroups {
		for _, e := range bg.desc.Entries {
			if e.Texture == texID {
				b.buildBindGroup(bg)
				break
			}
		}
	}
}

func (b *webgpuBackend) rebuildBindGroupsForBuffer(bufID driver.GPUID) {
	for _, bg := range b.bindGroups {
		for _, e := range bg.desc.Entries {
			if e.Buffer == bufID {
				b.buildBindGroup(bg)
				break
			}
		}
	}
}

func (b *webgpuBackend) createBindGroupWithLayout(gpuLayout js.Value, desc driver.GPUBindGroupDesc) js.Value {
	entries := make([]any, 0, len(desc.Entries))
	for _, e := range desc.Entries {
		var res any
		switch {
		case e.Buffer != 0:
			buf, ok := b.buffers[e.Buffer]
			if !ok {
				return js.Undefined()
			}
			bufRes := map[string]any{
				"buffer": buf.gpuBuf,
				"offset": int(e.Offset),
			}
			if e.Size > 0 {
				bufRes["size"] = int(e.Size)
			}
			res = bufRes
		case e.Texture != 0:
			tex, ok := b.textures[e.Texture]
			if !ok {
				return js.Undefined()
			}
			res = tex.gpuView
		case e.Sampler != 0:
			samp, ok := b.samplers[e.Sampler]
			if !ok {
				return js.Undefined()
			}
			res = samp.gpuSampler
		default:
			continue
		}
		entries = append(entries, map[string]any{
			"binding":  int(e.Binding),
			"resource": res,
		})
	}
	bgDesc := map[string]any{
		"layout":  gpuLayout,
		"entries": entries,
	}
	if desc.Label != "" {
		bgDesc["label"] = desc.Label
	}
	return b.device.Call("createBindGroup", bgDesc)
}

func (b *webgpuBackend) resolveBindGroup(bg *webgpuBindGroup, pipe *webgpuPipeline, slot uint32) js.Value {
	if pipe != nil && pipe.hasAutoLayout {
		key := (uint64(pipe.id) << 16) | uint64(slot)
		if cached, ok := bg.autoBGs[key]; ok && cached.Truthy() {
			return cached
		}
		autoLayout := pipe.gpuPipe.Call("getBindGroupLayout", int(slot))
		gpuBG := b.createBindGroupWithLayout(autoLayout, bg.desc)
		if !gpuBG.Truthy() {
			return js.Undefined()
		}
		if bg.autoBGs == nil {
			bg.autoBGs = map[uint64]js.Value{}
		}
		bg.autoBGs[key] = gpuBG
		return gpuBG
	}
	if bg.gpuBG.Truthy() {
		return bg.gpuBG
	}
	if pipe != nil {
		key := (uint64(pipe.id) << 16) | uint64(slot)
		if cached, ok := bg.autoBGs[key]; ok && cached.Truthy() {
			return cached
		}
		pipeLayout := pipe.gpuPipe.Call("getBindGroupLayout", int(slot))
		gpuBG := b.createBindGroupWithLayout(pipeLayout, bg.desc)
		if !gpuBG.Truthy() {
			return js.Undefined()
		}
		if bg.autoBGs == nil {
			bg.autoBGs = map[uint64]js.Value{}
		}
		bg.autoBGs[key] = gpuBG
		return gpuBG
	}
	return js.Undefined()
}

func (b *webgpuBackend) createPipeline(id driver.GPUID, desc driver.GPUPipelineDesc) {
	compiled, err := compileWebGPUShadersWithCache(desc.Vertex, desc.Fragment, desc.CachedArtifacts)
	if err != nil {
		b.g.emitEvent(b.g.ctrl.MakeError(driver.GPUErrorShaderCompile, err.Error()))
		return
	}
	vsMod := b.device.Call("createShaderModule", map[string]any{"code": compiled.VertexWGSL})
	var fsMod js.Value
	if compiled.SharedModule {
		fsMod = vsMod
	} else if compiled.FragmentWGSL != "" {
		fsMod = b.device.Call("createShaderModule", map[string]any{"code": compiled.FragmentWGSL})
	}

	var pipeLayout any = "auto"
	hasAutoLayout := true
	if len(desc.Layouts) > 0 {
		texTypes := map[[2]uint32]shaderir.BasicType{}
		sampled := map[[2]uint32]bool{}
		nonFilteringSamplers := map[[2]uint32]bool{}
		for _, ir := range []*shaderir.Program{desc.Vertex.IR, desc.Fragment.IR} {
			if ir == nil {
				continue
			}
			throughSampler := ir.SampledTextures()
			depthSamplers := ir.DepthSamplers()
			for i, bd := range ir.Bindings {
				switch bd.Kind {
				case shaderir.BindingTexture:
					if throughSampler[i] {
						sampled[[2]uint32{bd.Group, bd.Binding}] = true
					}
					texTypes[[2]uint32{bd.Group, bd.Binding}] = bd.Type.Main
				case shaderir.BindingSampler:
					if depthSamplers[i] {
						nonFilteringSamplers[[2]uint32{bd.Group, bd.Binding}] = true
					}
				}
			}
		}
		specialized := false
		bgls := make([]any, 0, len(desc.Layouts))
		for groupIdx, lid := range desc.Layouts {
			l, ok := b.layouts[lid]
			if !ok {
				continue
			}
			needSpec := false
			for _, e := range l.desc.Entries {
				at := [2]uint32{uint32(groupIdx), e.Binding}
				switch e.Type {
				case driver.GPUBindingTexture:
					if bt, ok := texTypes[at]; ok && (bt != shaderir.Texture2D && bt != shaderir.Texture || !sampled[at]) {
						needSpec = true
					}
				case driver.GPUBindingSampler:
					if nonFilteringSamplers[at] {
						needSpec = true
					}
				}
			}
			if !needSpec {
				bgls = append(bgls, l.gpuLayout)
				continue
			}
			specialized = true
			entries := make([]any, 0, len(l.desc.Entries))
			for _, e := range l.desc.Entries {
				entry := map[string]any{
					"binding":    int(e.Binding),
					"visibility": int(webgpuVisibility(e.Visibility)),
				}
				switch e.Type {
				case driver.GPUBindingUniform:
					entry["buffer"] = map[string]any{"type": "uniform", "hasDynamicOffset": e.HasDynamicOffset}
				case driver.GPUBindingStorageRead:
					entry["buffer"] = map[string]any{"type": "read-only-storage", "hasDynamicOffset": e.HasDynamicOffset}
				case driver.GPUBindingTexture:
					viewDim, sampleType := "2d", "float"
					// A texture only textureLoad reads may then be of any float format, filterable or not.
					if at := [2]uint32{uint32(groupIdx), e.Binding}; texTypes[at] != 0 && !sampled[at] {
						sampleType = "unfilterable-float"
					}
					multisampled := false
					switch texTypes[[2]uint32{uint32(groupIdx), e.Binding}] {
					case shaderir.Texture3D:
						viewDim = "3d"
					case shaderir.TextureCube:
						viewDim = "cube"
					case shaderir.Texture2DArray:
						viewDim = "2d-array"
					case shaderir.TextureDepth2D:
						sampleType = "depth"
					case shaderir.TextureMultisampled2D:
						sampleType = "unfilterable-float"
						multisampled = true
					}
					texEntry := map[string]any{"sampleType": sampleType, "viewDimension": viewDim}
					if multisampled {
						texEntry["multisampled"] = true
					}
					entry["texture"] = texEntry
				case driver.GPUBindingSampler:
					samplerType := "filtering"
					if nonFilteringSamplers[[2]uint32{uint32(groupIdx), e.Binding}] {
						samplerType = "non-filtering"
					}
					entry["sampler"] = map[string]any{"type": samplerType}
				case driver.GPUBindingComparisonSampler:
					entry["sampler"] = map[string]any{"type": "comparison"}
				}
				entries = append(entries, entry)
			}
			bgls = append(bgls, b.device.Call("createBindGroupLayout", map[string]any{"entries": entries}))
		}
		hasAutoLayout = specialized
		pipeLayout = b.device.Call("createPipelineLayout", map[string]any{
			"bindGroupLayouts": bgls,
		})
	}

	vbLayouts := make([]any, 0, len(desc.VertexBuffers))
	for _, vb := range desc.VertexBuffers {
		attrs := make([]any, 0, len(vb.Attributes))
		for _, a := range vb.Attributes {
			attrs = append(attrs, map[string]any{
				"format":         webgpuVertexFormat(a.Format),
				"offset":         int(a.Offset),
				"shaderLocation": int(a.Location),
			})
		}
		vbLayouts = append(vbLayouts, map[string]any{
			"arrayStride": int(vb.Stride),
			"stepMode":    webgpuVertexStepMode(vb.StepMode),
			"attributes":  attrs,
		})
	}

	pipeDesc := map[string]any{
		"layout": pipeLayout,
		"vertex": map[string]any{
			"module":     vsMod,
			"entryPoint": compiled.VertexEntry,
			"buffers":    vbLayouts,
		},
		"primitive": map[string]any{
			"topology":  webgpuTopology(desc.Primitive.Topology),
			"frontFace": webgpuFrontFace(desc.Primitive.FrontFace),
			"cullMode":  webgpuCullMode(desc.Primitive.CullMode),
		},
		"multisample": map[string]any{
			"count": max(desc.SampleCount, 1),
		},
	}
	if desc.Label != "" {
		pipeDesc["label"] = desc.Label
	}

	if fsMod.Truthy() {
		pipeDesc["fragment"] = map[string]any{
			"module":     fsMod,
			"entryPoint": compiled.FragmentEntry,
			"targets":    webgpuFragmentTargets(desc, b.surfaceFormatStr),
		}
	}

	if desc.DepthStencil != nil {
		dfStr := b.depthFormatStr
		if desc.DepthStencil.Format.IsDepth() {
			dfStr = wgslTextureFormat(desc.DepthStencil.Format)
		}
		if dfStr == "" {
			dfStr = "depth24plus"
		}
		pipeDesc["depthStencil"] = map[string]any{
			"format":              dfStr,
			"depthWriteEnabled":   desc.DepthStencil.DepthWrite,
			"depthCompare":        webgpuCompareFunc(desc.DepthStencil.DepthCompare),
			"depthBias":           int(desc.DepthStencil.DepthBias),
			"depthBiasSlopeScale": float64(desc.DepthStencil.DepthBiasSlopeScale),
		}
	}

	gpuPipe := b.device.Call("createRenderPipeline", pipeDesc)
	b.pipelines[id] = &webgpuPipeline{id: id, gpuPipe: gpuPipe, desc: desc, hasAutoLayout: hasAutoLayout}
}

func (b *webgpuBackend) execCopy(enc js.Value, cp driver.GPUCopyOp) {
	switch cp.Kind {
	case driver.GPUCopyBufferToBuffer:
		src, ok1 := b.buffers[cp.SrcID]
		dst, ok2 := b.buffers[cp.DstID]
		if !ok1 || !ok2 {
			return
		}
		enc.Call("copyBufferToBuffer", src.gpuBuf, int(cp.SrcOffset), dst.gpuBuf, int(cp.DstOffset), int(cp.Size))

	case driver.GPUCopyBufferToTexture:
		src, ok1 := b.buffers[cp.SrcID]
		dst, ok2 := b.textures[cp.DstID]
		if !ok1 || !ok2 {
			return
		}
		bw, bh := dst.desc.Format.BlockSize()
		bpr := cp.SrcLayout.BytesPerRow
		if bpr == 0 {
			bpr = (cp.Width + bw - 1) / bw * dst.desc.Format.BytesPerBlock()
		}
		rows := cp.SrcLayout.RowsPerImage
		if rows == 0 {
			rows = (cp.Height + bh - 1) / bh
		}
		srcObj := map[string]any{
			"buffer":       src.gpuBuf,
			"offset":       int(cp.SrcLayout.Offset),
			"bytesPerRow":  int(bpr),
			"rowsPerImage": int(rows),
		}
		dstZ := cp.DstTex.ArrayLayer
		if dst.desc.Dimension == driver.GPUDim3D {
			dstZ = cp.DstTex.OriginZ
		}
		dstObj := map[string]any{
			"texture":  dst.gpuTex,
			"mipLevel": int(cp.DstTex.MipLevel),
			"origin":   []any{int(cp.DstTex.OriginX), int(cp.DstTex.OriginY), int(dstZ)},
		}
		enc.Call("copyBufferToTexture", srcObj, dstObj, []any{int(cp.Width), int(cp.Height), int(max(cp.Layers, 1))})

	case driver.GPUCopyTextureToTexture:
		src, ok1 := b.textures[cp.SrcID]
		dst, ok2 := b.textures[cp.DstID]
		if !ok1 || !ok2 {
			return
		}
		srcZ := cp.SrcTex.ArrayLayer
		if src.desc.Dimension == driver.GPUDim3D {
			srcZ = cp.SrcTex.OriginZ
		}
		dstZ := cp.DstTex.ArrayLayer
		if dst.desc.Dimension == driver.GPUDim3D {
			dstZ = cp.DstTex.OriginZ
		}
		srcObj := map[string]any{
			"texture":  src.gpuTex,
			"mipLevel": int(cp.SrcTex.MipLevel),
			"origin":   []any{int(cp.SrcTex.OriginX), int(cp.SrcTex.OriginY), int(srcZ)},
		}
		dstObj := map[string]any{
			"texture":  dst.gpuTex,
			"mipLevel": int(cp.DstTex.MipLevel),
			"origin":   []any{int(cp.DstTex.OriginX), int(cp.DstTex.OriginY), int(dstZ)},
		}
		enc.Call("copyTextureToTexture", srcObj, dstObj, []any{int(cp.Width), int(cp.Height), int(max(cp.Layers, 1))})
	}
}

func (b *webgpuBackend) readbackTimestamps(querySet, resolveBuf, readBuf js.Value, timedPasses []webgpuTimedPass) {
	gen := b.g.ctrl.Generation
	byteLen := len(timedPasses) * 16
	cleanup := func() {
		readBuf.Call("destroy")
		resolveBuf.Call("destroy")
		querySet.Call("destroy")
	}
	mapPromise := readBuf.Call("mapAsync", int(webgpuMapRead))
	b.g.promiseThen(mapPromise, func(js.Value) {
		if b.destroyed || b.g.ctrl.State == webgl.StateDestroyed {
			readBuf.Call("unmap")
			cleanup()
			return
		}
		mapped := js.Global().Get("Uint8Array").New(readBuf.Call("getMappedRange"))
		raw := make([]byte, byteLen)
		js.CopyBytesToGo(raw, mapped)
		readBuf.Call("unmap")
		cleanup()
		if timings := decodeWebGPUTimestamps(raw, timedPasses); len(timings) > 0 {
			b.g.emitEvent(&driver.GPUEvent{
				Kind:        driver.GPUEventPassTimings,
				Generation:  gen,
				PassTimings: timings,
			})
		}
	}, func(js.Value) {
		cleanup()
	})
}

func (b *webgpuBackend) execPass(enc js.Value, pass driver.GPUPass, swapTex *js.Value, tsWrites map[string]any) bool {
	touchedSwap := false
	colorAtts := make([]any, 0, len(pass.ColorAttachments))
	for _, ca := range pass.ColorAttachments {
		var view, resolveView js.Value
		volume := false
		if ca.Texture == 0 {
			if !swapTex.Truthy() {
				*swapTex = b.ctx.Call("getCurrentTexture")
			}
			swapView := swapTex.Call("createView")
			touchedSwap = true
			if b.sampleCount > 1 && b.msaaColorView.Truthy() {
				view = b.msaaColorView
				resolveView = swapView
			} else {
				view = swapView
			}
		} else if tex, ok := b.textures[ca.Texture]; ok {
			view = tex.attachmentView(ca.MipLevel, ca.ArrayLayer)
			volume = tex.desc.Dimension == driver.GPUDim3D
		}
		if !view.Truthy() {
			continue
		}
		if ca.ResolveTarget != 0 {
			if rt, ok := b.textures[ca.ResolveTarget]; ok {
				resolveView = rt.attachmentView(0, 0)
			}
		}
		r, g, bl, a := ca.ClearColor.Components()
		att := map[string]any{
			"view":       view,
			"loadOp":     webgpuLoadOp(ca.LoadOp),
			"storeOp":    webgpuStoreOp(ca.StoreOp),
			"clearValue": map[string]any{"r": r, "g": g, "b": bl, "a": a},
		}
		if volume {
			att["depthSlice"] = int(ca.ArrayLayer)
		}
		if resolveView.Truthy() {
			att["resolveTarget"] = resolveView
		}
		colorAtts = append(colorAtts, att)
	}

	rpDesc := map[string]any{
		"colorAttachments": colorAtts,
	}
	if tsWrites != nil {
		rpDesc["timestampWrites"] = tsWrites
	}

	if pass.DepthStencil != nil {
		ds := pass.DepthStencil
		var dView js.Value
		var dFmt driver.GPUTextureFormat
		if ds.Texture == 0 {
			b.ensureDefaultDepth()
			dView = b.depthView
			dFmt = b.depthFormat
		} else if tex, ok := b.textures[ds.Texture]; ok {
			dView = tex.attachmentView(0, 0)
			dFmt = tex.desc.Format
		}
		if dView.Truthy() {
			dsObj := map[string]any{
				"view":            dView,
				"depthLoadOp":     webgpuLoadOp(ds.DepthLoadOp),
				"depthStoreOp":    webgpuStoreOp(ds.DepthStoreOp),
				"depthClearValue": float64(ds.ClearDepth),
			}
			if dFmt == driver.GPUFormatDepth24PlusStencil8 {
				dsObj["stencilLoadOp"] = webgpuLoadOp(ds.StencilLoadOp)
				dsObj["stencilStoreOp"] = webgpuStoreOp(ds.StencilStoreOp)
				dsObj["stencilClearValue"] = int(ds.ClearStencil)
			}
			rpDesc["depthStencilAttachment"] = dsObj
		}
	}

	rp := enc.Call("beginRenderPass", rpDesc)
	var activePipe *webgpuPipeline
	var missingBindGroups uint32
	for _, c := range pass.Commands {
		switch c.Kind {
		case driver.GPUCmdSetViewport:
			rp.Call("setViewport", float64(c.F0), float64(c.F1), float64(c.F2), float64(c.F3), float64(c.F4), float64(c.F5))
		case driver.GPUCmdSetScissor:
			sx, sy, sw, sh := clampScissorRect(c.I0, c.I1, c.I2, c.I3)
			rp.Call("setScissorRect", int(sx), int(sy), int(sw), int(sh))
		case driver.GPUCmdSetPipeline:
			if p, ok := b.pipelines[c.ID]; ok {
				activePipe = p
				rp.Call("setPipeline", p.gpuPipe)
			}
		case driver.GPUCmdSetBindGroup:
			if bg, ok := b.bindGroups[c.ID]; ok {
				gpuBG := b.resolveBindGroup(bg, activePipe, c.Slot)
				if !gpuBG.Truthy() {
					if c.Slot < 32 {
						missingBindGroups |= 1 << c.Slot
					}
					continue
				}
				if c.Slot < 32 {
					missingBindGroups &^= 1 << c.Slot
				}
				if len(c.DynamicOffsets) > 0 {
					offs := make([]any, len(c.DynamicOffsets))
					for i, o := range c.DynamicOffsets {
						offs[i] = int(o)
					}
					rp.Call("setBindGroup", int(c.Slot), gpuBG, offs)
				} else {
					rp.Call("setBindGroup", int(c.Slot), gpuBG)
				}
			} else if c.Slot < 32 {
				missingBindGroups |= 1 << c.Slot
			}
		case driver.GPUCmdSetVertexBuffer:
			if buf, ok := b.buffers[c.ID]; ok {
				rp.Call("setVertexBuffer", int(c.Slot), buf.gpuBuf, int(c.Offset))
			}
		case driver.GPUCmdSetIndexBuffer:
			if buf, ok := b.buffers[c.ID]; ok {
				rp.Call("setIndexBuffer", buf.gpuBuf, webgpuIndexFormat(c.IndexFormat), int(c.Offset))
			}
		case driver.GPUCmdSetStencilReference:
			rp.Call("setStencilReference", int(c.U0))
		case driver.GPUCmdSetBlendConstant:
			rp.Call("setBlendConstant", map[string]any{"r": float64(c.F0), "g": float64(c.F1), "b": float64(c.F2), "a": float64(c.F3)})
		case driver.GPUCmdDraw:
			if missingBindGroups == 0 {
				rp.Call("draw", int(c.U0), 1, int(c.U1), 0)
			}
		case driver.GPUCmdDrawIndexed:
			if missingBindGroups == 0 {
				rp.Call("drawIndexed", int(c.U0), 1, int(c.U1), int(c.I0), 0)
			}
		case driver.GPUCmdDrawInstanced:
			if missingBindGroups == 0 {
				rp.Call("draw", int(c.U0), int(c.U1), int(c.U2), int(c.U3))
			}
		case driver.GPUCmdDrawIndexedInstanced:
			if missingBindGroups == 0 {
				rp.Call("drawIndexed", int(c.U0), int(c.U1), int(c.U2), int(c.I0), int(c.U3))
			}
		case driver.GPUCmdDrawIndirect:
			if missingBindGroups == 0 {
				if buf, ok := b.buffers[c.ID]; ok {
					rp.Call("drawIndirect", buf.gpuBuf, int(c.Offset))
				}
			}
		case driver.GPUCmdDrawIndexedIndirect:
			if missingBindGroups == 0 {
				if buf, ok := b.buffers[c.ID]; ok {
					rp.Call("drawIndexedIndirect", buf.gpuBuf, int(c.Offset))
				}
			}
		}
	}
	rp.Call("end")
	return touchedSwap
}

func (b *webgpuBackend) execReadTexture(op driver.GPUResourceOp) {
	var (
		srcTex    js.Value
		fmtKind   driver.GPUTextureFormat
		x, y      uint32
		rw, rh    uint32
		mipLevel  uint32
		arrayLay  uint32
		readbackG = b.g.ctrl.Generation
	)
	if op.ReadbackSurface {
		if b.hasPresented && b.lastSurfaceTex.Truthy() {
			srcTex = b.lastSurfaceTex
		} else {
			srcTex = b.ctx.Call("getCurrentTexture")
		}
		fmtKind = b.surfaceFormat
		rw, rh = uint32(max(b.width, 1)), uint32(max(b.height, 1))
	} else {
		tex, ok := b.textures[op.ID]
		if !ok {
			b.g.emitEvent(&driver.GPUEvent{
				Kind:       driver.GPUEventReadback,
				Generation: readbackG,
				ReadbackID: op.ReadbackID,
				Message:    fmt.Sprintf("webgpu: readback texture %d not found", op.ID),
			})
			return
		}
		srcTex = tex.gpuTex
		fmtKind = tex.desc.Format
		mipLevel = op.ReadbackRegion.MipLevel
		arrayLay = op.ReadbackRegion.ArrayLayer
		if tex.desc.Dimension == driver.GPUDim3D {
			arrayLay = op.ReadbackRegion.Z
		}
		mipW := webgl.MipDim(tex.desc.Width, mipLevel)
		mipH := webgl.MipDim(tex.desc.Height, mipLevel)
		x, y = op.ReadbackRegion.X, op.ReadbackRegion.Y
		rw, rh = op.ReadbackRegion.Width, op.ReadbackRegion.Height
		if rw == 0 {
			rw = mipW - min(x, mipW)
		}
		if rh == 0 {
			rh = mipH - min(y, mipH)
		}
	}

	if rw == 0 || rh == 0 {
		b.g.emitEvent(&driver.GPUEvent{
			Kind:       driver.GPUEventReadback,
			Generation: readbackG,
			ReadbackID: op.ReadbackID,
		})
		return
	}

	bpp := fmtKind.BytesPerPixel()
	if bpp == 0 {
		bpp = 4
	}
	alignedBPR := webgpuReadbackBytesPerRow(rw, bpp)
	bufSize := alignedBPR * rh
	staging := b.device.Call("createBuffer", map[string]any{
		"size":  int(bufSize),
		"usage": int(webgpuBufCopyDst | webgpuBufMapRead),
	})

	enc := b.device.Call("createCommandEncoder")
	enc.Call("copyTextureToBuffer",
		map[string]any{
			"texture":  srcTex,
			"mipLevel": int(mipLevel),
			"origin":   []any{int(x), int(y), int(arrayLay)},
		},
		map[string]any{
			"buffer":       staging,
			"offset":       0,
			"bytesPerRow":  int(alignedBPR),
			"rowsPerImage": int(rh),
		},
		[]any{int(rw), int(rh), 1},
	)
	b.queue.Call("submit", []any{enc.Call("finish")})

	mapPromise := staging.Call("mapAsync", int(webgpuMapRead))
	swizzle := fmtKind.IsBGRA()
	b.g.promiseThen(mapPromise, func(js.Value) {
		if b.destroyed || b.g.ctrl.State == webgl.StateDestroyed {
			staging.Call("destroy")
			return
		}
		mapped := js.Global().Get("Uint8Array").New(staging.Call("getMappedRange"))
		raw := make([]byte, int(bufSize))
		js.CopyBytesToGo(raw, mapped)
		staging.Call("unmap")
		staging.Call("destroy")
		pixels := stripRowPadding(raw, int(rw), int(rh), int(bpp), int(alignedBPR), swizzle)
		b.g.emitEvent(&driver.GPUEvent{
			Kind:       driver.GPUEventReadback,
			Generation: readbackG,
			ReadbackID: op.ReadbackID,
			Pixels:     pixels,
		})
	}, func(errVal js.Value) {
		staging.Call("destroy")
		if b.destroyed || b.g.ctrl.State == webgl.StateDestroyed {
			return
		}
		b.g.emitEvent(&driver.GPUEvent{
			Kind:       driver.GPUEventReadback,
			Generation: readbackG,
			ReadbackID: op.ReadbackID,
			Message:    jsErrorMessage(errVal),
		})
	})
}

func (b *webgpuBackend) cleanupResources(destroyDevice bool) {
	b.destroyed = true
	b.devListeners.release()
	for id, buf := range b.buffers {
		buf.gpuBuf.Call("destroy")
		delete(b.buffers, id)
	}
	for id, tex := range b.textures {
		tex.gpuTex.Call("destroy")
		delete(b.textures, id)
	}
	clear(b.samplers)
	clear(b.layouts)
	clear(b.bindGroups)
	clear(b.pipelines)
	clear(b.mipmapPipes)
	b.mipmapShader = js.Undefined()
	b.mipmapSampler = js.Undefined()
	b.destroySwapchainAttachments()
	if b.ctx.Truthy() {
		if fn := b.ctx.Get("unconfigure"); fn.Type() == js.TypeFunction {
			b.ctx.Call("unconfigure")
		}
		b.ctx = js.Undefined()
	}
	if destroyDevice && b.device.Truthy() {
		b.device.Call("destroy")
	}
	b.device = js.Undefined()
	b.queue = js.Undefined()
}

func (b *webgpuBackend) destroy() {
	b.cleanupResources(true)
}
