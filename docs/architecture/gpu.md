# GPU view

This is the architecture design for issues [#1104](https://github.com/nsgo-dev/nsgo/issues/1104) and [#1059](https://github.com/nsgo-dev/nsgo/issues/1059). It settles the four design choices that gate NSGo's Stage 1 3D GPU view so the public API, shader IR extensions, and target backends can be built in parallel. Read this alongside [shaders](shaders.md), [package layers](layers.md), [frames](animation.md#frames), and the remaining GPU parity tracker ([#5791](https://github.com/nsgo-dev/nsgo/issues/5791)) before changing any part of the GPU view.

`core.Shader` draws fragment-only shaders, view effects, and transitions using uniform lanes and up to four sampled images. A 3D game or data visualization needs persistent GPU resources (vertex, index, and uniform buffers, 2D/cube/depth/array textures, samplers, offscreen render targets, and immutable render pipelines with vertex and fragment stages) and per-frame command recording that does not trigger a UI view-tree commit on every frame.

## Decisions

The four decisions from [#1104](https://github.com/nsgo-dev/nsgo/issues/1104) are settled as follows:

| Decision | Choice | Rather than | Why |
| --- | --- | --- | --- |
| 1. API level | A small, portable WebGPU-shaped subset in a new `gpu` package, backed by `core`'s surface hook (`driver.KindGPU`) and `core.Env.SupportsGPU()` | Raw OpenGL/Vulkan bindings, a high-level scene graph, or placing all 3D types directly in `core` | Immutable pipelines, bind groups, and render passes map cleanly onto Metal, Direct3D 11, WebGPU, OpenGL 3.3, GLES 3.0, and WebGL 2; scene graphs belong in `nsgo-dev/game`; a dedicated `gpu` package keeps `core` small and preserves `TestMinimalAppLinks` |
| 2. Web backend | WebGPU where `navigator.gpu` is available, with automatic WebGL 2 fallback on `<canvas>` | WebGL 2 only, or WebGPU only | Reuses `internal/platform/web/shader.go`'s WebGL 2 path so older browsers, mobile WebViews, and headless CI work everywhere, while modern Chrome, Firefox, and Safari get native WebGPU pipelines, storage buffers, and future compute |
| 3. Android backend | OpenGL ES 3.0 on the Java runtime's existing shared GL thread for Stage 1; Vulkan scoped as Stage 2 via `purego` | Vulkan in Stage 1, or cgo/NDK bindings | Requires zero NDK/JDK/Android SDK on build machines (`classes.dex` rebuilt once), extends `ShaderNode.java`'s existing EGL/GLES 3.0 thread, and reaches ~99% of Android devices (`minSdkVersion` 28); arm64 Android `purego` lacks a bionic `dlopen` loader and cross-process `ANativeWindow` sharing today |
| 4. Target scope | Stage 1: macOS, iOS, Windows, Linux, Web, Android, and headless `nsgotest`/CI; Stage 2: HarmonyOS (and Android Vulkan); Mini games through WebGL 2 ([#3073](https://github.com/nsgo-dev/nsgo/issues/3073)); Out of scope: watchOS and mini programs | Shipping all targets at once, or emulating 3D on watchOS/mini programs | Matches the six targets in [#1047](https://github.com/nsgo-dev/nsgo/issues/1047); watchOS has no public Metal view host in SwiftUI and mini programs cap total packages at 2 MB with `nsgo_noshader`, while a mini game's screen canvas takes a WebGL 2 context |

## API level and layering (Decision 1)

### Package layering

NSGo's dependency rules ([package layers](layers.md), enforced by `internal/moduletest/layering_test.go`) keep `core` platform-independent and keep heavy optional subsystems out of minimal app binaries (`TestMinimalAppLinks` in `internal/moduletest/linked_test.go`):

- **`gpu` (Components layer, portable)**: The public home of the 3D GPU API (`gpu.View`, `gpu.Device`, `gpu.Buffer`, `gpu.Texture`, `gpu.Sampler`, `gpu.BindGroupLayout`, `gpu.BindGroup`, `gpu.Pipeline`, `gpu.ShaderModule`, `gpu.Encoder`, `gpu.RenderPass`, `gpu.CommandBuffer`, and descriptor/error types). Like `audio` ([audio playback](audio.md#the-api)), `gpu` imports only `core` and is listed in `portable` in `layering_test.go` — no `purego`, `syscall`, or `unsafe`.
- **`core` (Core layer, portable)**: Owns the engine integration and names `gpu` in its comments, matching `core`'s part for `audio` and `mobile`:
  - `Env.SupportsGPU() bool` reports whether the active target and device can host a `gpu.View` (checked before mounting or creating resources without importing `gpu`).
  - The GPU view node (`driver.KindGPU`) mounts through its own `mountIn` method so apps that never mount a `gpu.View` link neither the GPU protocol encoder nor the vertex/fragment shader compilers.
  - Monotonic handle allocation (`driver.GPUID`), `*core.Scope` cleanup hooks, and routing of `EventGPUDeviceReady`, `EventGPUDeviceLost`, `EventGPUError`, and `EventGPUReadback` back onto the engine goroutine.
- **`internal/driver` (Protocol layer, portable)**: Defines serializable GPU resource descriptors, compact binary or typed command streams (`driver.GPUCommand`), `driver.KindGPU`, and GPU events, referencing `internal/shaderir` for compiled shader modules.
- **`internal/engine` (Engine layer, portable)**: Exposes a sideband GPU submission method on `engine.Platform` so per-frame GPU command buffers bypass shadow-tree commits while staying ordered with surface creation, resize, and deletion.
- **`internal/platform/<target>` (Backends layer)**: Translates `driver.GPUCommand` streams and `shaderir.Program` pipelines onto Metal, Vulkan 1.2 compute (`internal/platform/vkgpu`, shared by Windows, Linux and Android), OpenGL 3.3/4.3 / ES 3.0/3.1 (shared through `internal/platform/glgpu` by Linux and Windows WGL), Direct3D 11, WebGPU/WebGL 2, or Android GLES 3.0. Backends import only `internal/shaderir/{msl,hlsl,glsl,wgsl,spirv}` writers, never the front-end compilers.

Keeping the API in `gpu` rather than widening `core` avoids adding ~30 3D descriptor and enum types to `core`, keeps `core.Shader` dedicated to fragment-only UI shaders and effects, and ensures an ordinary UI app links zero GPU surface code.

### Zero view-tree commits per frame

NSGo's [architecture boundaries](../../ARCHITECTURE.md#boundaries) require that the main thread never waits for the engine, the engine never touches main-thread-only UI objects, and per-frame rendering never drives a view-tree commit per frame:

1. **Mount once**: Mounting `gpu.View` emits one `ItemCreate` (`driver.KindGPU`) in the initial `MountBatch`, with `ItemFrame` only when layout resizes the view and `ItemDelete` when it unmounts. Native NSGo views (HUD, pause menus, overlays) sit as siblings or `Children` of `gpu.View` and continue to use normal layout, accessibility, and input hit testing.
2. **Record on the engine goroutine**: Inside `ViewProps.OnFrame` (continuous by default, or demand-driven with `ViewProps.OnDemand: true` woken from any goroutine via `Device.Waker().Wake()` with coalesced lock-free signaling) or `cx.RequestAnimationFrame(func(at time.Time) { ... })` ([frames](animation.md#frames)), the game steps simulation, updates uniform/instance buffers with `dev.WriteBuffer`, records one or more `RenderPass`es into an `Encoder`, registers optional GPU completion callbacks with `frame.OnDone` / `FrameFence.OnDone`, and calls `dev.Submit(enc.Finish())`. No signal write or `MountBatch` commit occurs unless the HUD itself changed.
3. **Submit off-commit to the render thread**: `dev.Submit` hands the immutable command slice to `engine.Platform.SubmitGPU(surfaceID, viewID, generation, cmds)` without blocking the engine goroutine. Each backend queues the batch for its render thread (Apple's Metal render goroutine, Android's shared GL `HandlerThread`, Windows' D3D11 render context, Linux's `GtkGLArea` render callback, or Web's `requestAnimationFrame` pass) and coalesces or paces presentation to the display. A frame's `FrameFence` signals once the GPU has finished it, so `BeginFrame` bounds the frames in flight: Android's `GpuView` answers the frame over the pipe once a fence sync placed after it signals (with a runtime that negotiated it), and the web waits on WebGPU's `onSubmittedWorkDone` or a WebGL 2 fence sync, except while a key, wheel or `pagehide` handler holds the event loop on the engine, when frames complete as they are submitted. Metal compiles a pipeline when the frame that creates it is encoded, all new pipelines of a frame at the same time on several threads ([#6567](https://github.com/nsgo-dev/nsgo/issues/6567)): an app that creates its pipelines together in the first frame starts faster than one that spreads them over many frames.

### Go API sketch

The following sketch shows the planned Stage 1 surface in package `gpu` (plus `core.Env.SupportsGPU`). Names and signatures are the implementation target for [#1059](https://github.com/nsgo-dev/nsgo/issues/1059).

```go
package gpu

import (
	"image"
	"github.com/nsgo-dev/nsgo/core"
)

// View mounts a native GPU-backed surface in the view tree.
// Children render over the GPU surface as ordinary NSGo views (HUD, menus).
type View struct {
	// ColorFormat defaults to the platform's preferred swapchain format
	// (BGRA8Unorm on Apple/Windows, RGBA8Unorm on GL/Web).
	ColorFormat TextureFormat
	// DepthFormat enables an automatic swapchain depth/stencil attachment
	// resized with the view (e.g. Depth24Plus or Depth24PlusStencil8).
	// Zero disables the default depth buffer.
	DepthFormat TextureFormat
	// SampleCount is 1 (default) or 4 for swapchain MSAA. Any other value, or 4 where the view cannot have it, gives 1. Device.SurfaceSampleCount reports the result, which pipelines drawing into the swapchain must use as their SampleCount.
	SampleCount int

	// OnReady runs on the engine goroutine when the GPU device and surface
	// are ready, and again after recovery from device loss.
	OnReady func(dev *Device)
	// OnResize runs when the drawable size in physical pixels changes.
	OnResize func(width, height int)
	// OnDeviceLost runs if the underlying GPU context or device is lost;
	// all handles created from the previous Device are invalidated.
	OnDeviceLost func(DeviceLostEvent)
	// OnError reports asynchronous GPU validation or out-of-memory errors.
	OnError func(Error)

	Class     string
	Style     core.Style
	StyleFunc func() core.Style
	Children  []core.Node
	OnPress   func(core.PressEvent)
	OnLayout  func(core.Bounds)
	Ref       *core.Ref
	Label     string
	TestID    string
}

// Shader compilation (portable, validated on the engine into shaderir.Program).
func CompileWGSL(src string) (*ShaderModule, error)
func MustCompileWGSL(src string) *ShaderModule
func CompileKage(src string) (*ShaderModule, error)

// Device owns persistent GPU resources and accepts recorded command buffers.
// All methods are called on the engine goroutine.
type Device struct { /* opaque handle + owning surface */ }

func (d *Device) Limits() Limits
func (d *Device) Features() Features
func (d *Device) SurfaceFormat() TextureFormat
func (d *Device) SurfaceColorSpace() ColorSpace
func (d *Device) SurfaceSDRWhiteScale() float32
func (d *Device) SurfaceSampleCount() int
func (d *Device) SurfaceSize() (width, height int)

func (d *Device) CreateBuffer(cx *core.Scope, desc BufferDesc) (*Buffer, error)
func (d *Device) CreateTexture(cx *core.Scope, desc TextureDesc) (*Texture, error)
func (d *Device) CreateTextureFromImage(cx *core.Scope, src core.ImageSource, desc TextureDesc) (*Texture, error)
func (d *Device) CreateTextureFromSource(cx *core.Scope, src core.ImageSource, desc TextureDesc, done func(*Texture, error))
func (d *Device) CreateSampler(cx *core.Scope, desc SamplerDesc) (*Sampler, error)
func (d *Device) CreateBindGroupLayout(cx *core.Scope, entries []BindGroupLayoutEntry) (*BindGroupLayout, error)
func (d *Device) CreateBindGroup(cx *core.Scope, layout *BindGroupLayout, entries []BindGroupEntry) (*BindGroup, error)
func (d *Device) CreatePipeline(cx *core.Scope, desc PipelineDesc) (*Pipeline, error)

// WriteBuffer and WriteTextureRegion copy data before returning so callers may
// reuse Go slices immediately; WriteTexture takes data over without copying,
// so streaming video pays no copy beyond the backend's (#4870).
func (d *Device) WriteBuffer(buf *Buffer, offset uint64, data []byte)
func (d *Device) WriteTexture(tex *Texture, dst TextureCopy, data []byte, layout DataLayout)
func (d *Device) WriteTextureRegion(dst TextureWrite, data []byte, layout DataLayout)
func (d *Device) WriteTextureRGBA(tex *Texture, mipLevel, arrayLayer uint32, img *image.RGBA)

// Frame recording and submission (zero UI view-tree commits).
func (d *Device) BeginEncoder() *Encoder
func (d *Device) Submit(cmds ...*CommandBuffer)

// ReadTexture copies a texture region back to CPU memory asynchronously and
// invokes fn on the engine goroutine (used for screenshots, picking, and CI),
// in one byte layout on every backend for the 8-bit RGBA and BGRA formats,
// the 16-bit formats, RGBA16Float, RGBA32Float, R32Float, RG11B10Float and RGB10A2Unorm (#3606).
func (d *Device) ReadTexture(tex *Texture, region TextureRegion, fn func(rgba []byte, err error))
```

Resource descriptors and render pass recording follow a minimal WebGPU subset:

```go
type BufferUsage uint32

const (
	UsageVertex  BufferUsage = 1 << iota
	UsageIndex
	UsageUniform
	UsageStorage // read-only in Stage 1 where supported (Features.StorageBuffers)
	UsageCopySrc
	UsageCopyDst
)

type BufferDesc struct {
	Label string
	Size  uint64
	Usage BufferUsage
	Data  []byte // optional initial contents
}

type TextureDimension uint8

const (
	Dim2D TextureDimension = iota
	DimCube
	Dim2DArray
	Dim3D
)

type TextureFormat uint8

const (
	FormatUndefined TextureFormat = iota
	FormatRGBA8Unorm
	FormatRGBA8UnormSRGB
	FormatBGRA8Unorm
	FormatRG8Unorm
	FormatR8Unorm
	FormatRGBA16Float
	FormatDepth24Plus
	FormatDepth24PlusStencil8
	FormatDepth32Float
)

type TextureUsage uint32

const (
	TextureSampled TextureUsage = 1 << iota
	TextureRenderAttachment
	TextureCopySrc
	TextureCopyDst
)

type TextureDesc struct {
	Label       string
	Dimension   TextureDimension
	Width       uint32
	Height      uint32
	Depth       uint32 // volume depth in texels for Dim3D
	Layers      uint32 // 1 for 2D/3D, 6 for Cube, N for 2DArray
	MipLevels   uint32 // 0 defaults to 1
	SampleCount int    // 0 or 1; 4 for MSAA render attachments
	Format      TextureFormat
	Usage       TextureUsage
}

type SamplerDesc struct {
	MinFilter     FilterMode  // FilterNearest, FilterLinear
	MagFilter     FilterMode
	MipmapFilter  FilterMode
	AddressU      AddressMode // AddressClampToEdge, AddressRepeat, AddressMirrorRepeat
	AddressV      AddressMode
	AddressW      AddressMode
	Compare       CompareFunc // non-zero for shadow-map comparison samplers
	MaxAnisotropy uint16      // 0 or 1 disables anisotropic filtering
}

type PipelineDesc struct {
	Label         string
	Vertex        ShaderStage // Module + EntryPoint (e.g. "vs_main")
	Fragment      ShaderStage // Module + EntryPoint (e.g. "fs_main")
	Layouts       []*BindGroupLayout
	VertexBuffers []VertexBufferLayout // Stride, StepMode (Vertex/Instance), StepRate (above 1 needs Features.InstanceStepRate), Attributes (Format, Offset, Location)
	Primitive     PrimitiveState       // Topology, FrontFace (CCW/CW), CullMode (None/Front/Back)
	DepthStencil  *DepthStencilState   // Format, DepthWrite, DepthCompare, Stencil, DepthBias
	Targets       []ColorTargetState   // Format, Blend (*BlendState), WriteMask
	SampleCount   int                  // 0 or 1, or 4
}

// Encoder records render passes and copies for one Submit call.
type Encoder struct { /* ... */ }

func (e *Encoder) Device() *Device
func (e *Encoder) BeginRenderPass(desc RenderPassDesc) *RenderPass
func (e *Encoder) CopyBufferToBuffer(src *Buffer, srcOffset uint64, dst *Buffer, dstOffset, size uint64)
func (e *Encoder) CopyBufferToTexture(src BufferCopy, dst TextureCopy, width, height, layers uint32)
func (e *Encoder) CopyTextureToTexture(src, dst TextureCopy, width, height, layers uint32) // both copy all layers, faces or slices, or none and report why
func (e *Encoder) Finish() *CommandBuffer

// RenderPassDesc targets either the view's current swapchain drawable
// (ColorAttachments[0].Texture == nil) or offscreen TextureRenderAttachment textures.
type RenderPassDesc struct {
	ColorAttachments []ColorAttachment // Texture (nil = surface), ResolveTarget, LoadOp, StoreOp, ClearColor
	DepthStencil     *DepthStencilAttachment
}

type RenderPass struct { /* ... */ }

func (p *RenderPass) Device() *Device
func (p *RenderPass) SetViewport(x, y, width, height, minDepth, maxDepth float32)
func (p *RenderPass) SetScissor(x, y, width, height int32)
func (p *RenderPass) SetPipeline(pipe *Pipeline)
func (p *RenderPass) SetBindGroup(slot uint32, group *BindGroup, dynamicOffsets ...uint32)
func (p *RenderPass) SetVertexBuffer(slot uint32, buf *Buffer, offset uint64)
func (p *RenderPass) SetIndexBuffer(buf *Buffer, format IndexFormat, offset uint64)
func (p *RenderPass) SetStencilReference(ref uint32)
func (p *RenderPass) SetBlendConstant(r, g, b, a float32)
func (p *RenderPass) Draw(vertexCount, firstVertex uint32)
func (p *RenderPass) DrawIndexed(indexCount, firstIndex uint32, baseVertex int32)
func (p *RenderPass) DrawInstanced(vertexCount, instanceCount, firstVertex, firstInstance uint32)
func (p *RenderPass) DrawIndexedInstanced(indexCount, instanceCount, firstIndex uint32, baseVertex int32, firstInstance uint32)
func (p *RenderPass) DrawIndirect(buf *Buffer, offset uint64) error
func (p *RenderPass) DrawIndexedIndirect(buf *Buffer, offset uint64) error
func (p *RenderPass) End()
```

A draw is skipped while the pass holds no usable pipeline, or while a resource the pipeline declares is missing: a vertex buffer, bind group or index buffer whose bind was rejected — nil, closed, from another device or from an earlier device epoch — marks its slot, and a later valid bind to that slot lets drawing resume. A rejected bind for a slot the pipeline does not declare leaves the draws alone. Nothing draws against the resources bound before a rejected bind.

A texture or storage texture entry of a `BindGroupLayout` may declare a `ViewDimension` (2D, 2D array, cube or 3D): `CreateBindGroup` then refuses a texture of another `Dimension`, and `CreatePipeline` and `CreateComputePipeline` refuse a shader whose texture type there has another dimension, each with `ErrInvalidDescriptor` naming the binding and both dimensions, the same on every backend. An entry without one takes any texture, and a mismatch shows only at draw time, differently per backend ([#5461](https://github.com/nsgo-dev/nsgo/issues/5461)).

A pipeline's colour targets must fit the pass's attachments: the same number of colour targets, the same formats, a sample count the attachment has, and a depth format the pass's depth attachment has. `SetPipeline` with one that does not fit sets no pipeline, so the pass's draws are skipped rather than recorded for a backend that would refuse them. `Device.Submit` reports the refusal as an `ErrInvalidDescriptor` error naming the pass, the pipeline's label and the mismatch, through `ViewProps.OnError` or `SoftwareRenderer.LastError`, once per pipeline and mismatch so a mistake repeated every frame does not flood the callback; builds with `nsgodev` or `nsgotest` also leave a debug marker naming it. Typical per-frame usage on the engine goroutine:

Typical per-frame usage on the engine goroutine:

```go
if !cx.Env().SupportsGPU() {
	return fallbackNotice()
}
return gpu.View{
	Class:       "flex-1",
	DepthFormat: gpu.FormatDepth24Plus,
	OnReady: func(dev *gpu.Device) {
		// Create persistent vertex/index/uniform buffers, textures, samplers, and pipelines
		// scoped to cx; released automatically when cx disposes or the view unmounts.
		mesh := uploadMesh(cx, dev)
		var frame func(time.Time)
		frame = func(at time.Time) {
			dev.WriteBuffer(mesh.uniforms, 0, packCamera(at))
			enc := dev.BeginEncoder()
			pass := enc.BeginRenderPass(gpu.RenderPassDesc{
				ColorAttachments: []gpu.ColorAttachment{{
					LoadOp:     gpu.LoadClear,
					StoreOp:    gpu.StoreStore,
					ClearColor: core.RGB(0x10141c),
				}},
				DepthStencil: &gpu.DepthStencilAttachment{
					DepthLoadOp:  gpu.LoadClear,
					DepthStoreOp: gpu.StoreDiscard,
					ClearDepth:   1.0,
				},
			})
			pass.SetPipeline(mesh.pipeline)
			pass.SetBindGroup(0, mesh.bindings)
			pass.SetVertexBuffer(0, mesh.vertices, 0)
			pass.SetIndexBuffer(mesh.indices, gpu.IndexUint16, 0)
			pass.DrawIndexed(mesh.indexCount, 0, 0)
			pass.End()
			dev.Submit(enc.Finish())
			cx.RequestAnimationFrame(frame)
		}
		cx.RequestAnimationFrame(frame)
	},
}
```

### Resource lifetime, errors, and device loss

- **Disposal via `*core.Scope`**: Every resource created through `Device` (`Buffer`, `Texture`, `RenderTarget`, `Sampler`, `BindGroupLayout`, `BindGroup`, `Pipeline`, `ComputePipeline`, `TimestampQuery`, `RingBuffer`, `BLAS`, `TLAS`) implements `Close() error` for immediate release and also registers a cleanup on the `*core.Scope` passed to its constructor, on its running owner as `Scope.Cleanup` does, so a resource created while an effect runs closes when the effect runs again. `Close()` takes that cleanup off and removes the resource from the device's retained lists, so a closed resource keeps nothing on its scope or device and recreating resources under a long-lived scope (such as resize-dependent render targets) does not grow either. Unmounting `gpu.View`, disposing the owning scope, or closing the engine closes all remaining live handles, last created first, enqueues release commands, and cancels any pending `ReadTexture` callbacks. Late backend events targeting released IDs are dropped.
- **Uploads before a frame**: data written with `WriteTexture`, `WriteBuffer` and the resource constructors waits for the next `Submit`, up to 64 MiB. What goes beyond that is sent to the backend at once, as a frame without passes, and at most two such frames are on their way to the GPU while the next one is filled. A scene that uploads gigabytes of textures before its first frame therefore keeps no second and third copy of all of them, in Go memory and in the staging memory of the backend.
- **Watching handles**: `Buffer`, `Texture`, `Sampler`, `BindGroupLayout`, `BindGroup`, `Pipeline` and `ComputePipeline` keep their open flag, device, epoch and ID atomically, and `Buffer` its size, which a restore changes for a ring buffer, so `ID`, `Valid`, `Epoch`, `Closed`, `OnClose` and `Buffer.Size` are safe from any goroutine, such as a profiler's, while the engine goroutine closes, loses or restores them ([#5334](https://github.com/nsgo-dev/nsgo/issues/5334), [#5908](https://github.com/nsgo-dev/nsgo/issues/5908)). `TLAS` and `BLAS` keep their open flag, device and epoch atomically too, so `Valid` and `Epoch` are safe from any goroutine, and `RingBuffer` keeps its frame count and total size, which a restore changes, atomically, so `TotalSize`, `FramesInFlight` and `SlotOffset` are ([#6015](https://github.com/nsgo-dev/nsgo/issues/6015)). `Valid` is false from a device loss to its restore; `Closed` turns true only when the handle is released for good, by `Close`, its scope's disposal or a loss that does not retain it, and each `OnClose` function runs once at that moment, or at once on a handle already released, so a tracker can count live resources without polling.
- **Validation and error reporting**: Descriptor errors (misaligned uniform offsets, missing usage flags, vertex layout mismatches, invalid shader entry points, or unavailable features) are validated synchronously in Go on the engine goroutine and returned as `error` values from `Create*` and `Compile*` before reaching the backend. Runtime backend errors (driver compilation rejection, GPU out-of-memory) arrive asynchronously on `View.OnError` as `gpu.Error` (`ErrUnsupported`, `ErrInvalidDescriptor`, `ErrShaderCompile`, `ErrOutOfMemory`, `ErrDeviceLost`, `ErrFailed`).
- **Device-loss recovery**: Desktop driver resets (`DXGI_ERROR_DEVICE_REMOVED` on Windows), browser tab/GPU resets (`webglcontextlost`, `GPUDevice.lost`), and Android EGL context destruction (`EGL_CONTEXT_LOST` on Activity pause) all map to one contract:
  1. The backend emits `EventGPUDeviceLost` with a reason (`LostReset`, `LostDestroyed`, `LostOutOfMemory`). OpenGL says that it ran out of memory only when asked, and NVIDIA's driver crashes drawing after that, so `glgpu` and Android's `GpuView` ask after every allocation and pass, draw nothing more once it did, and report `LostOutOfMemory` ([#5489](https://github.com/nsgo-dev/nsgo/issues/5489), [#5506](https://github.com/nsgo-dev/nsgo/issues/5506)).
  2. `core` bumps the surface's device generation, marks all handles from the lost `Device` invalid (subsequent writes/submits become no-ops rather than panicking), and calls `View.OnDeviceLost`.
  3. When the platform restores or recreates the device/context, it emits `EventGPUDeviceReady` with the new generation and `core` invokes `View.OnReady` with a fresh `*gpu.Device` so the app rebuilds its resources cleanly. `BufferDesc`, `RingBufferDesc`, `TextureDesc`, `RenderTargetDesc`, `SamplerDesc`, `BindGroupLayoutDesc`, `PipelineDesc` and `ComputePipelineDesc` each carry `Retained bool`, which recreates that resource in a restore on its own, as `ViewProps.RetainResources` does for all of them.

### 3D (volume) textures

`gpu.Dim3D` ([#2655](https://github.com/nsgo-dev/nsgo/issues/2655)) allocates uncompressed color volume textures of `Width × Height × Depth` texels (single array layer, non-MSAA, non-depth) sampled from WGSL `texture_3d<f32>` with `vec3<f32>` coordinates (`textureSample`, `textureSampleLevel`, `textureSampleBias`, `textureSampleGrad`, `textureLoad`, and `textureDimensions` returning `vec3<u32>`). Uploads accept depth offsets (`TextureCopy.OriginZ`, `TextureWrite.OriginZ`) and depth sizes (`TextureWrite.Depth`, or slice count implied by `DataLayout.RowsPerImage` and byte length), and `TextureRegion.Z` selects a slice for `Device.ReadTexture`. With `TextureStorageBinding` on a compute-capable device, compute shaders write and read a volume through `texture_storage_3d` with `vec3` coordinates ([#5317](https://github.com/nsgo-dev/nsgo/issues/5317)).

`Device.SupportsTexture3D()` (`Features.Texture3D` and `Limits.MaxTextureDimension3D > 0`) gates creation so devices without 3D texture support fail cleanly with `gpu.ErrUnsupported`:

| Backend | Native API | `Limits.MaxTextureDimension3D` |
| --- | --- | --- |
| macOS / iOS (`internal/platform/apple`) | Metal `MTLTextureType3D` | `2048` |
| Windows (`internal/platform/windows`) | Direct3D 11 `ID3D11Texture3D` / `D3D11_SRV_DIMENSION_TEXTURE3D` | `2048` |
| Linux (`internal/platform/linux`) | OpenGL 3.3 / ES 3.0 `GL_TEXTURE_3D` (`glTexImage3D` / `glTexSubImage3D`) | Queried `GL_MAX_3D_TEXTURE_SIZE` (default `2048`) |
| Web WebGPU (`internal/platform/web`) | `GPUTexture` (`dimension: "3d"`, `viewDimension: "3d"`) | Queried `device.limits.maxTextureDimension3D` (default `2048`) |
| Web WebGL 2 (`internal/platform/web`) | `TEXTURE_3D` (`texStorage3D` / `texSubImage3D`) | Queried `MAX_3D_TEXTURE_SIZE` (minimum `256`) |
| Android (`internal/platform/android`) | OpenGL ES 3.0 `GL_TEXTURE_3D` (`glTexStorage3D` / `glTexSubImage3D`) | Queried `GL_MAX_3D_TEXTURE_SIZE` (minimum `256`) |
| Headless software (`internal/driver`) | Pure-Go 3D volume texture with trilinear filtering and 2×2×2 mipmaps | `2048` |

### Imported textures

`Device.ImportTexture` ([#2296](https://github.com/nsgo-dev/nsgo/issues/2296)) opens GPU memory another device owns, such as a hardware decoder's frame, as a sampled 2D texture without copying it; `Device.SupportsExternalTexture(kind)` (`Features.ImportD3D11Shared`, `Features.ImportDMABuf`, `Features.ImportIOSurface`, `Features.ImportCUDA`) says whether a target can, and elsewhere it returns `ErrUnsupported`, so callers fall back to `WriteTexture`.

- **One plane per import**: an NV12 frame is two textures, luma `FormatR8Unorm` and chroma `FormatRG8Unorm` at half size, and P010's are `FormatR16Unorm` and `FormatRG16Unorm`, imported even where the device creates no texture of them. Shaders keep a plain `texture_2d` and convert YUV themselves, so no backend needs `samplerExternalOES` or a YCbCr sampler.
- **Windows**: the backend opens the NT handle with `ID3D11Device1::OpenSharedResource1` once per handle within a `Submit`, so planes imported together share that resource (opening a handle twice can yield two resources, and the keyed mutex of one does not make the other's writes visible) while handle values closed and recycled by Windows in a later `Submit` open the new resource, and views the plane with `CreateShaderResourceView1`'s `PlaneSlice`. With `KeyedMutex`, each frame whose passes bind the texture acquires `AcquireKey` (100 ms at most, reporting a timeout on `OnError`) before the passes and releases `ReleaseKey` after them.
- **Linux**: the backend makes an EGLImage with `EGL_EXT_image_dma_buf_import` (naming the modifier where `_modifiers` is present) on the display `eglGetCurrentDisplay` gives inside the `GtkGLArea`'s context, and binds it with `glEGLImageTargetTexture2DOES`; a GLX context reports no support.
- **macOS and iOS** ([#2740](https://github.com/nsgo-dev/nsgo/issues/2740)): `ExternalIOSurface` takes an `IOSurfaceRef` or a `CVPixelBufferRef` backed by one, such as VideoToolbox's frames, and the Metal backend makes the plane's texture with `newTextureWithDescriptor:iosurface:plane:`, rejecting a plane whose size or the surface's pixel format (`420v`/`420f` and `x420`/`xf20` with their 4:2:2 and 4:4:4 forms, `BGRA`, `RGBA`, `L008`, `2C08`, `L016`, `2C16`) does not match the descriptor. The texture holds the IOSurface, and the command buffers that sample it hold the texture, so the surface outlives the frames already committed when it closes.
- **CUDA** (Linux and Windows): `ExternalCUDA` takes a plane's `CUcontext`, `CUdeviceptr` and pitch, as NVDEC maps its frames. The texture is the backend's own, a GL `GL_TEXTURE_2D` (GTK, WGL and both headless contexts) or a D3D11 `ID3D11Texture2D`, which `internal/platform/cuda` registers with `cuGraphicsGLRegisterImage` or `cuGraphicsD3D11RegisterResource` and each import maps write-discard, fills with one `cuMemcpy2D` on the GPU and unmaps; BGRA planes are swizzled on GL. libcuda (`libcuda.so.1`, `nvcuda.dll`) is loaded through purego and `cuInit`; support is reported only where `cuGLGetDevices` or `cuD3D11GetDevices` finds a CUDA device driving the context, so other GPUs and machines without NVIDIA's driver report none. A video imports a plane per frame, so rather than registering one texture per frame, a closed import's texture stays registered in a pool of the device's (`cuda.Pool`, `cuda.PoolSize` textures) keyed by context, format and size, which the next import of that key takes. A plane imported at a new size unregisters the pooled textures of its context and format at the old one, and frames of the old size that close later are unregistered rather than pooled; beyond the pool's size the oldest goes, and closing or losing the device unregisters them all.
- **Lifetime**: the caller keeps the handle, file descriptors or CUDA memory, open until the first frame submitted after the import completes. Imported textures are only sampled: copies are reported as `ErrInvalidDescriptor`, and writes, readbacks and render passes on them are dropped or rejected, and they are not retained across device loss. Closing one releases what the backend opened after the frames already submitted, so a decoder's frame goes back to its pool once the `FrameFence` of the last frame that sampled it completes.

### Software renderers without a view

`gpu.NewSoftwareRenderer(width, height, depthFormat)` makes the pure-Go device alone, and `gpu.NewSoftwareRendererFromConfig(width, height, gpu.SoftwareRendererConfig{…})` sets its swapchain's formats and sample count, its `Features` and its frames in flight together, so a test can hold a fallback to the surface and the device it meets at once ([#5535](https://github.com/nsgo-dev/nsgo/issues/5535)). Its nil `Features` are all the software device has, as the zero `Features` are a device with none.

### Hardware renderers without a view

`gpu.NewHardwareRenderer(width, height, depthFormat)` ([#3205](https://github.com/nsgo-dev/nsgo/issues/3205)) gives a process with no window, such as a video renderer, the host's hardware `Device`, standalone as `gpu.NewSoftwareRenderer`'s is: resources take a nil scope, and its surface is an `RGBA8Unorm` texture no window shows. Its device always runs render passes. Where it returns `ErrUnsupported`, callers fall back to the software renderer, whose code is the same.

`gpu.NewHardwareRendererFromConfig(width, height, gpu.HardwareRendererConfig{…})` and `gpu.NewComputeRendererFromConfig(gpu.ComputeRendererConfig{…})` take an `Adapter`, so that tests run the real backends and translated shaders on machines without a GPU ([#5360](https://github.com/nsgo-dev/nsgo/issues/5360)): `AdapterHardware`, the default, refuses drivers that draw on the CPU; `AdapterHardwareFirst` takes one only where no hardware does; `AdapterSoftware` takes one even beside a GPU, as a developer's machine cannot otherwise draw what CI does. `gpu` tries the kinds in that order, and a host's backend is asked for one kind at a time. On Linux the software one is the EGL device with `EGL_MESA_device_software` (llvmpipe), needing no environment variables, and Vulkan's lavapipe for compute; on Windows it is Direct3D 11 on WARP, and any software Vulkan driver for compute first; on arm64 Android a software Vulkan driver, for compute alone. Metal has none.

`gpu.NewComputeRenderer()` ([#5487](https://github.com/nsgo-dev/nsgo/issues/5487)) gives compute passes and ray queries the API that computes best on the host, which may not draw. What it is for is in its name, never read off the surface's size: such a device reports `Features.ComputeOnly`, `Device.SupportsRenderPasses()` is false on it, `CreatePipeline` returns `ErrUnsupported`, and a render pass records nothing and reports `ErrUnsupported` through `LastError`.

- **Backends**: the host's backend sets `internal/driver.GPUHeadlessHost` in `init`, so `gpu` imports no backend: a program links one as NSGo apps and `nsgotest` do, or, with no app runtime, through a blank import of `gpu/headless`, which imports only the host's backend and whose `init`s lock no thread to main and leave `os.Args` alone ([#3607](https://github.com/nsgo-dev/nsgo/issues/3607)); on Windows, `internal/backend` and `nsgotest` lock the main thread themselves for that reason. `gpu` reaches the device through the interface method only `NewHardwareRenderer` or only `NewComputeRenderer` calls, as core reaches the feature enablers, so an app without a renderer links none of its code. Metal (`internal/platform/apple`) runs a GPU view's render goroutine with its own command queue and no `CAMetalLayer`. For `NewComputeRenderer`, Windows, Linux and Android make a pure-Go headless Vulkan 1.2 compute device (`internal/platform/vkgpu`, reporting `gpu.APIVulkan`, dynamically loading `vulkan-1.dll`, `libvulkan.so.1` or `libvulkan.so` with zero cgo and zero bundled DLLs) with `VK_KHR_acceleration_structure` and `VK_KHR_ray_query` (`Features.RayQuery` and `Features.RayQueryHardware`) when a hardware GPU provides them, skipping `VK_PHYSICAL_DEVICE_TYPE_CPU` software drivers such as lavapipe and SwiftShader ([#4695](https://github.com/nsgo-dev/nsgo/issues/4695)). For `NewHardwareRenderer`, and for compute where Vulkan is unavailable, Windows (`internal/platform/windows`) prefers a pure-Go WGL OpenGL 4.3+ Core context (`opengl32.dll`, via `internal/platform/glgpu`, reporting `gpu.APIOpenGL`) on a dedicated thread-locked goroutine so large WGSL compute kernels compile without FXC's full-inlining blowup ([#4738](https://github.com/nsgo-dev/nsgo/issues/4738)), and falls back to a standalone hardware Direct3D 11 `ID3D11Device` (`gpu.APIDirect3D11`) when hardware WGL 4.3+ is unavailable; windowed `gpu.View` uses the same WGL path for SDR hardware views (composited into Direct2D) and Direct3D 11 for HDR swapchains or hosts without hardware WGL 4.3+. Linux (`internal/platform/linux`) makes an EGL context of its own, on Mesa's surfaceless platform or the default display, current on a render goroutine locked to its thread, with a framebuffer standing in for a `GtkGLArea`'s. Windows' WARP / GDI Generic OpenGL and Mesa's `llvmpipe`, `softpipe`, `swrast` and `lavapipe` are no hardware GPU, so the default choice returns `ErrUnsupported` on them. Android draws on no device without a view, so `NewHardwareRenderer` returns `ErrUnsupported` there, and the web has no headless backend.
- **Shader cache on macOS** ([#7804](https://github.com/nsgo-dev/nsgo/issues/7804)): macOS keeps compiled shaders per bundle identifier, and every program without one shares numbered slots that hold whatever used them last. A headless Metal device therefore gives such a program an identifier while it compiles its first shader, an empty one, which is when Metal picks the directory, and takes it away again (`ownShaderCache`). Apple does not document that; an `__info_plist` section in the executable is its documented way and has the same effect, but needs a linker that `go build` does not use.
- **Adapter**: `Device.Adapter().API` names the graphics API the device runs on, as a stable `gpu.GraphicsAPI` string every backend sets: `software`, `metal`, `direct3d11`, `opengl`, `opengles` (Android, and Linux where GTK or EGL offers no desktop OpenGL), `vulkan` (headless compute and ray queries on Windows, Linux and Android), `webgpu` or `webgl2` ([#3608](https://github.com/nsgo-dev/nsgo/issues/3608), [#4695](https://github.com/nsgo-dev/nsgo/issues/4695)), so a render manifest or bug report need not infer it from the operating system. `Device.Adapter().Software` tells a driver that draws on the CPU from a GPU's, on views too: Direct3D 11 goes by WARP's vendor and device IDs, Vulkan by the device type and name, WebGPU by `isFallbackAdapter`, and the others by the renderer's name (`driver.IsSoftwareGPU`), which a browser may hide.
- **Goroutines**: a renderer belongs to one goroutine at a time, as a view's device belongs to the engine goroutine; several goroutines make a renderer each, with a queue each.
- **Readbacks**: backend events queue on the renderer, and `WaitIdle` delivers them on its caller's goroutine once the GPU has finished every frame submitted, so the goroutine that renders gets the pixels without an engine. Frame fences complete as frames finish, so `BeginFrame` paces ring buffers as on a view.

### HDR swapchains

`gpu.ViewProps.ColorSpace` (`ColorSpaceDefault`, `ColorSpaceSRGB`, `ColorSpaceExtendedLinearSRGB`, `ColorSpaceHDR10PQ`, `ColorSpaceHDR10HLG`, `ColorSpaceDisplayP3`) and `gpu.FormatRGB10A2Unorm` let a view request an HDR swapchain alongside `core.DisplayInfo`'s HDR reporting (`HDR`, `HDRSupported`, `HDRHeadroom`, `SDRWhiteLevel`, `MaxLuminance`) ([#2358](https://github.com/nsgo-dev/nsgo/issues/2358)). Backends negotiate what the platform supports and report the active format and color space through `Device.SurfaceFormat()` and `Device.SurfaceColorSpace()`, falling back to SDR sRGB when HDR output is unavailable:

- **macOS & iOS (`internal/platform/apple`)**: `CAMetalLayer` configures `kCGColorSpaceExtendedLinearSRGB`, `kCGColorSpaceITUR_2100_PQ`, `kCGColorSpaceITUR_2100_HLG` or `kCGColorSpaceDisplayP3` with `RGBA16Float` or `RGB10A2Unorm` and enables `wantsExtendedDynamicRangeContent` on macOS.
- **Windows (`internal/platform/windows`)**: HDR views create a DirectComposition flip-model swap chain (`IDXGIFactory2::CreateSwapChainForComposition`) configured via `IDXGISwapChain3::SetColorSpace1` (`DXGI_COLOR_SPACE_RGB_FULL_G10_NONE_P709` for `RGBA16Float` scRGB, `DXGI_COLOR_SPACE_RGB_FULL_G2084_NONE_P2020` for `RGB10A2Unorm`/`RGBA16Float` HDR10 PQ) and compose it as a DirectComposition portal so HUD children render above it.
- **Linux (`internal/platform/linux`)**: every view is sRGB, whatever it asks for. A Wayland color description covers a whole `wl_surface`, and a `GtkGLArea` shares its window's, so one for the GPU view recolors the ordinary views around it, and its buffer has 8 bits a channel, so values above 1.0 clip. HDR output needs a surface of the view's own ([#7663](https://github.com/nsgo-dev/nsgo/issues/7663)). An explicit `RGBA16Float` or `RGB10A2Unorm` still renders into an internal framebuffer of that format.

#### SDR white in extended linear sRGB

What 1.0 shows in a `ColorSpaceExtendedLinearSRGB` swapchain is the platform's own ([#5459](https://github.com/nsgo-dev/nsgo/issues/5459)). `Device.SurfaceSDRWhiteScale()` returns the value SDR white has there, so an app multiplies colors whose 1.0 is SDR white by it on every platform alike:

| Swapchain | 1.0 shows | `SurfaceSDRWhiteScale()` |
| --- | --- | --- |
| Apple EDR | SDR white | 1 |
| Windows scRGB, display in HDR mode | 80 nits | `DisplayInfo.SDRWhiteLevel / 80`; 1 when Windows does not tell the level, which `SDRWhiteLevel` then gives as 80 |
| Windows scRGB, any other display | The display's white, as DWM takes scRGB relative to it | 1 |

- **Other color spaces** return 1, as does the SDR fallback of a refused request. SDR white is 1.0 in sRGB and Display P3. PQ and HLG encode luminance, so no factor applies to their values: a PQ swapchain shows SDR white at the code of `DisplayInfo.SDRWhiteLevel` on a Windows display in HDR mode.
- **Changes** reach the app as `GPUEventSDRWhiteScale`: the device keeps the value, so reading it each frame makes no system call, `ViewProps.OnSDRWhiteScaleChange` runs, and an `OnDemand` view draws a frame. Windows sends a message when HDR is switched or a window changes displays, but none that a Win32 window gets for the SDR brightness slider, so a window that shows an scRGB swapchain reads the displays' HDR states and levels again every second, off the main thread, as the query sometimes takes many milliseconds: a new level reaches the app within about a second.
- **Why no scaling in the backends**: making 1.0 SDR white everywhere would add a full-screen pass to each frame on Windows and take the absolute luminance scRGB carries away from apps that want it.

### Present modes

`Device.SetPresentMode` chooses how a view's frames reach the display ([#5918](https://github.com/nsgo-dev/nsgo/issues/5918)): `PresentVSync`, the default every surface supports, `PresentMailbox` (the newest frame at the next refresh, no tearing) or `PresentImmediate` (at once, tearing allowed). `Features.PresentMailbox` and `Features.PresentImmediate` say which the surface has; an unsupported request takes the other unsynchronized mode, so a game's "VSync off" still uncaps frames, then `PresentVSync`, and the method returns the mode taken; a request that leaves the surface on `PresentVSync` also returns `ErrUnsupported` ([#6018](https://github.com/nsgo-dev/nsgo/issues/6018)). The view keeps the request, so a restored device presents as asked. Each presenting `GPUFrame` carries the mode, so backends need no extra operation and those that ignore it present with VSync.

The mode also paces `ViewProps.OnFrame`: under `PresentVSync` the loop follows `RequestAnimationFrame`; otherwise each frame is posted to the engine goroutine once the GPU frees the ring-buffer slot the next frame takes, so `BeginFrame` never blocks the engine and the GPU's completion is the only cap. An unsynchronized mode is offered only where frame fences complete when the GPU finishes, as that completion is what bounds the loop.

| Target | Modes | Why |
| --- | --- | --- |
| macOS | VSync, Immediate | `CAMetalLayer.displaySyncEnabled`, switched on the render goroutine as a frame asks |
| iOS | VSync | `CAMetalLayer` has no `displaySyncEnabled` there; presentation follows `CADisplayLink` |
| Windows | VSync, Mailbox, Immediate (WGL views) | A WGL view renders on its own thread and Direct2D composites its newest frame into the window's swap chain, which an unsynchronized view gives a third buffer and sync interval 0: the flip model shows the newest frame at the next refresh, or at once with `DXGI_PRESENT_ALLOW_TEARING`. Immediate is offered where `IDXGIFactory5` reports tearing and the window is not a transparent one drawn through DirectComposition. Direct3D 11 views (HDR, or no OpenGL 4.3) keep VSync: their fences complete when the immediate context takes a frame |
| Linux | VSync | `GtkGLArea` draws into GTK's frame, which GTK's frame clock and the compositor present; no swap interval reaches it |
| Android | VSync | Fences complete when a frame is written to the pipe, before the GL thread runs it, so nothing would bound an unsynchronized loop; the `TextureView`'s `eglSwapInterval(0)` would be its mailbox |
| Web | VSync | The canvas presents at `requestAnimationFrame`, as WebGPU and WebGL 2 offer no present mode |

Vulkan runs headless compute only and Direct3D 12 is not a backend, so neither has a swapchain to configure. `nsgotest`'s software views report VSync alone: an unsynchronized loop there would post frames without end while `Settle` drains.

## Web backend: WebGPU with WebGL 2 fallback (Decision 2)

On the web (`internal/platform/web`, [#1108](https://github.com/nsgo-dev/nsgo/issues/1108)), a `gpu.View` mounts a `<canvas>` sized to physical pixels (`width * pixelRatio`, `height * pixelRatio`), reusing the canvas sizing and animation-frame lifecycle already established in `internal/platform/web/shader.go`:

1. **WebGPU primary path**: When `navigator.gpu` is present, the backend asynchronously requests a `GPUAdapter` and `GPUDevice` and configures `canvas.getContext("webgpu")` with `navigator.gpu.getPreferredCanvasFormat()`. Once ready, it emits `EventGPUDeviceReady`. `shaderir` emits validated WGSL directly for `createShaderModule`; `BindGroup`, `RenderPipeline`, `RenderPassEncoder`, instancing, and read-only storage buffers map 1:1 onto WebGPU objects.
2. **WebGL 2 automatic fallback**: When `navigator.gpu` is absent, `requestAdapter()` resolves to `null`, or device creation fails (older Safari/Firefox, embedded mobile WebViews, software headless Chrome without WebGPU flags), the backend transparently falls back to `canvas.getContext("webgl2", {alpha: true, premultipliedAlpha: true, depth: ..., stencil: ..., antialias: ...})` on the same `<canvas>`:
   - `shaderir` compiles the same shaders to GLSL ES 3.00 (`internal/shaderir/glsl`).
   - `Buffer` maps to `WebGLBuffer`, `Texture` to `WebGLTexture` (`TEXTURE_2D`, `TEXTURE_CUBE_MAP`, `TEXTURE_2D_ARRAY`), `Sampler` to `WebGLSampler`, offscreen render targets to `WebGLFramebuffer`, and `Pipeline` to a linked `WebGLProgram` plus cached state and VAO layout descriptors.
   - `BindGroup` maps uniform buffers via `bindBufferBase(UNIFORM_BUFFER, ...)` / `bindBufferRange` and pairs textures with samplers on active texture units.
   - `DrawInstanced` and `DrawIndexedInstanced` map directly to `drawArraysInstanced` and `drawElementsInstanced`; `DrawIndirect` and `DrawIndexedIndirect` read the arguments from a CPU mirror kept for `UsageIndirect` buffers and dispatch `drawArraysInstanced` / `drawElementsInstanced`, since WebGL 2 has no native indirect draw or compute.
   - `Device.Features()` reports `StorageBuffers: false` and `Compute: false` so apps stay within the portable Stage 1 baseline (uniform buffers + textures + instancing) unless they check `Features()`.
3. **Device loss and context budget**: Both `GPUDevice.lost` and `webglcontextlost`/`webglcontextrestored` flow into `OnDeviceLost` and `OnReady`. Because browsers cap active WebGL contexts (~8–16 per tab, as noted in `internal/platform/web/shader.go`), games should host one `gpu.View` per scene rather than one per widget.

The WebGL 2 backend and the view's lifecycle (`Controller`: configure, resize, ready, lost, accepted frames) live in `internal/platform/webgl`, which knows no DOM: the web wraps them with its `<canvas>`, its context loss listeners and its WebGPU selection (`gpu_webgl2.go`), and mini games run them on their screen's context.

## Mini games: WebGL 2 on the screen canvas ([#3073](https://github.com/nsgo-dev/nsgo/issues/3073))

A mini game has one on-screen canvas, the first `wx.createCanvas` returns, and a canvas holds one kind of context. A game built with shaders (`nsgo build` drops `nsgo_noshader` when the game links `gpu` or a package of its own calls `core.CompileWGSL`, `core.CompileShader` or their `Must` forms, `shaderuse.go`) takes the screen's `webgl2` context (`Canvas.getContext`) in `minigame_gl.go`, and paints the views' 2D drawing on an offscreen 2D canvas of the screen's size, which it uploads with `texImage2D` (the canvas source WeChat documents as `wxBindCanvasTexture`'s equivalent) and draws over the screen premultiplied. The screen painter walks the views once per run of 2D drawing between GL items (`screen.go`'s segments): a walk draws its run, with what comes before and after it on a context that keeps state and draws nothing, and records the GL item that ends it, which the game draws after flushing the run. A shader view renders into a framebuffer of its content box; a `gpu.View` runs `webgl.New(gl, ctrl, emit, webgl.Options{Target: fbo, Shared: true})`, its swapchain a framebuffer with a color texture and the depth renderbuffer it asks for, sized by its `Controller` each frame, and one of 4 samples beside it, resolved into it, for a view that asks for 4; an effect renders its program over a picture of its children painted on a 2D canvas of their own. Each is drawn onto the screen through its view's transform, its clip's box as a scissor and its group's alpha, and the compositor resets the state the backend leaves (framebuffer, program, VAO, depth, cull, stencil, scissor, color mask, sampler 0, unpack parameters and buffer). A faded or blended group holding a GL item draws its parts each at its alpha, as a 2D layer cannot hold GL's pictures. A canvas's shaded op renders into a framebuffer, is read back, unpremultiplied and put on a scratch 2D canvas, which is drawn onto the canvas's context at the pass's bounds, so later 2D drawing stays over it.

WeChat has WebGL 2 on Android from WeChat 8.0.24 and on iOS only in high-performance mode (iOS 15 and later, `iOSHighPerformance` in `game.json`, which `minigame.ios_high_performance` writes) or high-performance+ mode (iOS 14 and later) ([WeChat's WebGL 2 page](https://developers.weixin.qq.com/minigame/dev/guide/game-engine/unity-webgl-transform/Design/WebGL2.html)); `nsgo build` warns for a WeChat game that draws with WebGL 2 without `ios_high_performance`, naming the package and call that put it there (#3119). `minigame.webgl` overrides the choice: `false` builds with `nsgo_noshader` and keeps the 2D screen whatever the game links, for a game that needs high-performance mode's JIT but whose shader mentions are dead code, as the WebGL path uploads its screen-sized 2D canvas on each frame where the views change; `true` takes WebGL 2 without a shader to justify it. A canvas keeps the first kind of context it gives, so before the screen takes `webgl2` the game tries it on a canvas of its own (`createCanvas` after the screen is offscreen): the context must report a `VERSION` with "WebGL 2" and link the program the screen draws with, and is lost after (`WEBGL_lose_context`). A host that answers `webgl2` with a context that does neither, as iOS WeChat outside its high-performance modes is reported to, leaves the screen 2D. The runtime's loader paints the screen while the module loads, before Go runs, so it has to take the context Go will draw with: `config.js`'s `webgl` marks a game built with shaders, and `minigame.js` (`screenContext`) then runs the same probe on a canvas of its own, with a GLSL ES 3.00 program of its own in place of the screen's, takes the screen's `webgl2` context with the attributes Go asks for (`screenAttributes`), paints the loader with scissored clears, and leaves its verdict on the bridge as `webgl2`: `true`, or why not, the loader then painting in 2D. Go follows that verdict instead of probing again, and probes itself only where the runtime gave none. `Env.SupportsGPU()` is true where the probe passes and the screen's context is created; there is no WebGL 1 fallback, as the GLSL writer emits ES 3.00 only.

A view's frame completes (`FrameFence`) once a fence sync placed after it signals, polled from the event loop (`webgl.FrameFences`), so `BeginFrame` bounds the frames in flight. It completes at once when no view takes it, when its view goes, when the context is lost, and while a key handler holds the event loop on the engine. A game with only WebGL 1 draws no GPU view and so has no frames to wait for; a context that gives no fence sync completes frames as they are submitted.

A paint after the views changed walks them once per run and uploads each run that drew anything into a screen-sized texture of its own (`texImage2D` of the whole 2D canvas, about 11.8 MB on a 1170 × 2532 screen), so a screen of N GL items costs up to N + 1 walks and uploads and keeps N + 1 textures. A frame where only GL's pictures changed (`SubmitGPU`, a shader's animated lanes: `invalidateGL`) walks nothing and uploads nothing: it draws the kept textures and the recorded GL items again, the GPU views' and shaders' targets as they are now, and an effect's picture as last uploaded. Anything else that invalidates the screen has the next paint walk the views again. Uploading only each run's changed bounds is not done: the painter does not track the pixels a view's shadow, outline or text reaches. Transitions, screen and navigation shaders, backdrop pictures, rounded clips of GL items and GL items inside an effect's picture are not drawn, and a lost context is not restored. In WeChat's harness under Playwright's Chromium, `examples/orbit`'s shader views, effect and canvas shaders draw, and a triangle in a `gpu.View` draws under its HUD; neither platform's developer tool nor a device has run them. The GPU build costs orbit 0.40 MB and a lone triangle 0.52 MB of stripped, Brotli-compressed module (2.49 to 2.90 MB, 2.30 to 2.82 MB); the whole packages, module included, come to 3.0 and 2.9 MB.

## Android backend: OpenGL ES 3.0 first, Vulkan in Stage 2 (Decision 3)

NSGo runs Android apps as a Go executable started by a prebuilt Java runtime (`classes.dex` and `classes.jar`) communicating over pipes, with no NDK, JDK, or Android SDK required on the user's machine ([principles](../../AGENTS.md#principles), [platforms](../../ARCHITECTURE.md#platforms)).

### Stage 1: OpenGL ES 3.0 on the shared GL thread

`internal/platform/android/java/dev/oneo/nsgo/ShaderNode.java` already creates one shared `EGL14` display/context and a dedicated `HandlerThread` (`gl`) that renders OpenGL ES 3.0 into `TextureView` surfaces without blocking the Android UI thread. Stage 1 ([#1109](https://github.com/nsgo-dev/nsgo/issues/1109)) builds on that proven infrastructure:

- **Java runtime host (`GpuView.java`)**: A sibling to `ShaderNode.java` backed by `TextureView` (so it participates cleanly in Android view clipping, z-ordering, and native HUD overlays) executing on the shared GL `HandlerThread`, compiled once into the prebuilt `classes.dex` and `classes.jar` via `internal/platform/android/runtime/build.sh`.
- **Coverage and toolchain**: NSGo's Android `minSdkVersion` is 28 (Android 9), where OpenGL ES 3.0 is mandatory across ~99% of active devices. App authors build Android APKs/AABs with Go alone — zero NDK or C++ toolchain.
- **Shader reuse**: Go translates each `shaderir.Program` once to GLSL ES 3.00 (`internal/shaderir/glsl`) and sends the vertex and fragment sources to Java with the `CreatePipeline` command, matching `internal/platform/android/shader.go`.
- **Feature completeness**: GLES 3.0 supports every Stage 1 primitive natively: VBO/IBO/VAO, `std140` UBOs, 2D/cube/2D-array/depth textures, `glGenSamplers`, FBO render targets and MRTs, depth/stencil state, face culling, blending, MSAA renderbuffers (`glRenderbufferStorageMultisample` + `glBlitFramebuffer`), and instanced drawing (`glDrawArraysInstanced`/`glDrawElementsInstanced`).
- **Pipe transport**: Static meshes and textures upload once at load time and stay resident as GL objects on the Java GL thread. Per-frame `Submit` streams contain only compact binary draw/uniform commands (typically a few kilobytes per frame) sent over the existing pipe. For large initial buffer/texture uploads that exceed a single pipe chunk budget, the backend streams chunked payloads (or hands off an unlinked temporary file/shared memory buffer when sizes warrant it) so UI commits are never starved.
- **Swapchain samples** ([#5285](https://github.com/nsgo-dev/nsgo/issues/5285)): a view that asks for 4 draws into 4x renderbuffers of its own, resolved into the `TextureView`'s framebuffer before `eglSwapBuffers`, rather than into a multisampled `EGLConfig`, as all the runtime's surfaces share one context and config. The renderbuffers hold their top row first, as textures do, so a pass attaches the view's color beside the app's 4x textures and keeps every sample, at the cost of a single-sampled texture that turns the rows over for the window. They are as large as the view, and a view of 1 sample has none. The ready event says how many samples the view got, by resolving once, and a runtime from before that says nothing, which Go reads as 1. If a larger size later runs out of memory, the view reports `ErrOutOfMemory` and draws without them until its size changes.
- **The same on OpenGL and WebGL 2** ([#6723](https://github.com/nsgo-dev/nsgo/issues/6723)): Linux's `glgpu.SwapchainMSAA` and `webgl`'s `gl2MSAA` hold a view's 4x renderbuffers top row first too, and attach the color beside a pass's own 4x textures. The web view's canvas is never antialiased, as its own buffer cannot be attached to a framebuffer. A pass that brings single-sampled textures to a view of 4 samples still draws aside and averages the samples it loads.
- **A surface refused 4 samples** ([#6722](https://github.com/nsgo-dev/nsgo/issues/6722)): Linux, Windows and WebGL 2 make the 4x buffers before the ready event, whose `SurfaceSamples` says what the view got. A view refused them has 1 until its device is made anew, whatever its size, so `SurfaceSampleCount()` and its pipelines agree from the first frame. One that loses them at a later size reports `ErrOutOfMemory` once and `SurfaceSampleCount()` stays 4: its pipelines still draw, into one sample, until a size that has room, but on Direct3D 11 a pass that brings the app's own 4x textures beside the surface draws nothing. On Linux and in a Windows view drawn with OpenGL, running out of memory itself loses the device, so there this is only for a framebuffer the driver refuses. WebGPU gives 4 for every format a view has and reports a failed allocation later, as an error, and Metal reports `ErrOutOfMemory`.
- **Lifecycle**: `SurfaceTexture` destruction or `EGL_CONTEXT_LOST` on Activity pause triggers `EventGPUDeviceLost`; recreation on resume restores the EGL surface and triggers `EventGPUDeviceReady`.

### Stage 2: Vulkan via `purego`

Vulkan on Android is explicitly deferred to Stage 2 once workloads need compute shaders, read/write storage buffers, or lower CPU/pipe overhead than the Java GL thread provides. Two architectural prerequisites in NSGo must land first:

1. **Cross-process surface sharing**: the Android backend still needs a safe Vulkan surface handoff between the Java runtime and Go before Vulkan can replace the OpenGL path. The no-cgo bionic loader is shared with `base/terminal` now.
2. **Cross-process surface sharing**: Because the Go app runs in a child process while Android Activities own `Surface`/`ANativeWindow`, presenting Vulkan swapchains directly from Go requires passing an `ANativeWindow` / `Surface` over Binder or adopting the process-lifetime changes tracked in [#12](https://github.com/nsgo-dev/nsgo/issues/12).

## Target scope (Decision 4)

Stage 1 delivers the six game targets from [#1047](https://github.com/nsgo-dev/nsgo/issues/1047) plus headless `nsgotest` / CI. Secondary targets have explicit Stage 2 or out-of-scope rules so apps can rely on `core.Env.SupportsGPU()`:

| Target | Stage | Backend API | Surface host | Shader target | `Env.SupportsGPU()` |
| --- | --- | --- | --- | --- | --- |
| macOS (`internal/platform/macos` + `apple`) | Stage 1 ([#1105](https://github.com/nsgo-dev/nsgo/issues/1105)) | Metal via `purego` / Obj-C runtime (`CGO_ENABLED=0`) | `CAMetalLayer` on a dedicated render goroutine | MSL | `true` (when `MTLCreateSystemDefaultDevice` succeeds) |
| iOS (`internal/platform/ios` + `apple`) | Stage 1 ([#1105](https://github.com/nsgo-dev/nsgo/issues/1105)) | Metal via `purego` / Obj-C runtime | `CAMetalLayer` on a dedicated render goroutine | MSL | `true` |
| Windows (`internal/platform/windows`) | Stage 1 ([#1106](https://github.com/nsgo-dev/nsgo/issues/1106)) | Direct3D 11 via `syscall` / COM vtables (`D3DCompile`) | Shared DXGI/Direct3D 11 surface composited with Direct2D | HLSL SM 5.0 | `true` (hardware or WARP D3D11 device) |
| Linux (`internal/platform/linux`) | Stage 1 ([#1107](https://github.com/nsgo-dev/nsgo/issues/1107)) | OpenGL 3.3 Core or OpenGL ES 3.0 via `libepoxy` / `purego` | `GtkGLArea` | GLSL 3.30 / GLSL ES 3.00 | `true` (when GTK creates a GL 3.3 / ES 3.0 context) |
| Web (`internal/platform/web`) | Stage 1 ([#1108](https://github.com/nsgo-dev/nsgo/issues/1108)) | WebGPU (`navigator.gpu`) primary; WebGL 2 fallback via `syscall/js` | `<canvas>` | WGSL / GLSL ES 3.00 | `true` (when WebGPU or WebGL 2 is available) |
| Android (`internal/platform/android`) | Stage 1 ([#1109](https://github.com/nsgo-dev/nsgo/issues/1109)) | OpenGL ES 3.0 on Java shared GL thread (`EGL14`/`GLES30`); Vulkan in Stage 2 | `TextureView` (`GpuView.java`) | GLSL ES 3.00 | `true` (API 28+ GLES 3.0) |
| Headless `nsgotest` | Stage 1 ([#1110](https://github.com/nsgo-dev/nsgo/issues/1110)) | Command validation & recording backend + target offscreen CI readback | Headless model / offscreen target | Validated `shaderir` / native target | `true` by default (`nsgotest.NoGPU` turns it off) |
| tvOS (`internal/platform/ios`) | Stage 2 (shared Apple Metal) | Metal via `internal/platform/apple` | `CAMetalLayer` | MSL | Deferred until verified on tvOS simulator/device |
| HarmonyOS (`internal/platform/harmonyos`) | Stage 2 | `XComponent` GLES 3.0/Vulkan or ArkWeb WebGL 2 | ArkUI `XComponent` / `<canvas>` | GLSL ES 3.00 | `false` in Stage 1 |
| watchOS (`internal/platform/watchos`) | Out of scope | None | SwiftUI host has no Metal view | None | `false` |
| Mini programs (`internal/platform/miniprogram`) | Out of scope | None (`nsgo_noshader`, 2 MB package cap) | Logic-layer WASM has no GPU surface | None | `false` |
| Mini games (`internal/platform/miniprogram`, `nsgominigame`) | [#3073](https://github.com/nsgo-dev/nsgo/issues/3073) | `internal/platform/webgl`'s WebGL 2 backend on the screen canvas's context, into a framebuffer per view (`minigame_gl.go`) | The screen canvas, composited among the views | GLSL ES 3.00 | `true` where a probe canvas's WebGL 2 context works (WeChat: Android from 8.0.24, iOS in high-performance mode) and the game is built with shaders; no WebGL 1 fallback |

On any target where `Env.SupportsGPU()` is `false`, mounting a `gpu.View` renders its `Children` (or an empty box) without touching native GPU APIs and invokes `OnError(gpu.ErrUnsupported)` rather than `OnReady`.

## Shader IR extensions (`internal/shaderir`)

`internal/shaderir/program.go` already carries `Attributes []Type`, `Varyings []Type`, `VertexFunc`, and `FragmentFunc` from Ebitengine's IR, while `internal/shader/wgsl` and `internal/shaderir/{msl,hlsl,glsl}/fragment.go` currently expose only fragment-only shaders (`fn shade(uv: vec2f) -> vec4f`, one flat uniform block, and up to four untyped `texture2d` reads via `TexelAt`).

Extending `internal/shaderir` and `internal/shader/wgsl` for full 3D pipelines keeps one front end and zero C/Rust dependencies (no naga, no shaderc/SPIRV-Cross) while leaving `core.Shader`'s existing `FragmentLibrary()` path untouched:

### Required IR and front-end additions

1. **Vertex, fragment, and compute entry points**:
   - Lower the named `@vertex`, `@fragment`, and `@compute` entries to the corresponding functions in `Program`. With no name, use the first entry of that stage in source order.
   - Allow void `@fragment` entry points (`FragmentVoid`, zero color outputs) for depth-only pipelines (`len(Targets) == 0 && DepthStencil != nil`) such as alpha-discard shadow passes, while rejecting them when color targets are attached.
   - The WGSL module shares helpers and resource declarations across entries. Alternative entries lower on first use, and a render pipeline using the same source lowers its selected fragment against its selected vertex outputs.
   - The shared front end caps a pipeline's raw WGSL at 256 KiB before parsing. The separate budget leaves room for composed libraries while bounding the input to compilation; comments, whitespace and unused declarations all count, and diagnostics refer to the original source.
2. **Vertex attribute locations and inter-stage varyings**:
   - Add explicit `Location uint32` metadata on `Attributes` and `Varyings` (`@location(N)`), plus interpolation qualifiers (`Perspective`, `Flat`, `Linear`) on varyings so integer attributes (bone indices, material IDs) and flat-shaded normals generate valid `flat` qualifiers in GLSL/MSL/HLSL.
3. **Stage built-ins**:
   - Add IR expressions/inputs/outputs for `@builtin(position)` (vertex output and fragment input), `@builtin(vertex_index)`, `@builtin(instance_index)`, `@builtin(front_facing)`, and `@builtin(frag_depth)`. A fragment output `frag_depth`, alone or beside `@location` colors, is a `FragmentOutputs` entry whose `StageIO.Builtin` names it (`Program.FragDepthOutput`); the writers emit it as `[[depth(any)]]`, `SV_Depth`, `gl_FragDepth` and `@builtin(frag_depth)`, and the software device tests and stores it, clamped to the viewport's depth range, in place of the rasterized depth, shading such a fragment before its depth test ([#5097](https://github.com/nsgo-dev/nsgo/issues/5097)). The front end checks each built-in against WGSL's stage and direction table and refuses it elsewhere at its declaration, as Tint and Naga do, rather than making a varying of it; `sample_index` and `sample_mask`, reserved for MSAA follow-ups, and `clip_distances` are refused as not supported yet ([#5912](https://github.com/nsgo-dev/nsgo/issues/5912)).
4. **Explicit resource bindings (`@group(G) @binding(B)`)**:
   - Add a `Bindings []Binding` table on `shaderir.Program` alongside the legacy flat `Uniforms`/`TextureCount` fields so GPU pipelines declare multiple bind groups (for example: group 0 per-frame camera/lights, group 1 per-material uniforms/textures, group 2 per-object transforms):
     - `BindingUniformBuffer`: typed block with WGSL uniform address-space rules (no 4096-byte single-block cap).
     - `BindingStorageBufferRead`: read-only typed array/struct buffer (`var<storage, read>`) for instancing, skinning palettes, and light arrays (enabled when `Features.StorageBuffers` is true).
     - Typed textures extending `shaderir.BasicType`: `Texture2D`, `Texture3D`, `TextureCube`, `Texture2DArray`, `TextureDepth2D`, `TextureMultisampled2D`.
     - Explicit samplers: `Sampler` (`sampler`) and `SamplerComparison` (`sampler_comparison`).
5. **User structs, non-square matrices, and sampling built-ins**:
   - WGSL uniform and storage types have the same natural byte layout. Uniform array and struct members must start on 16-byte boundaries, array strides must be multiples of 16, and members after structs must allow for the preceding struct's size rounded up to 16. Use explicit padding members; member `@align` and `@size` are not supported.
   - Add non-square matrix types (`mat2x3`, `mat3x2`, `mat2x4`, `mat4x2`, `mat3x4`, `mat4x3`) and sampling built-ins: `textureSample`, `textureSampleLevel`, `textureSampleBias`, `textureSampleGrad`, `textureSampleCompare`, `textureLoad`, and `textureDimensions`.
6. **Canonical coordinate and clip-space normalization**:
   - All shaders author against WebGPU conventions: right-handed or left-handed chosen by the app's projection matrix, NDC depth in `[0, 1]`, clip-space `+Y` up, texture UV `(0, 0)` at top-left, and `FrontFace` defaulting to `CCW`.
   - Metal, Direct3D 11, and WebGPU share `[0, 1]` NDC depth and top-left UV origin natively. For OpenGL 3.3 / GLSL ES 3.00 / WebGL 2, the GLSL vertex writer emits `gl_Position.z = gl_Position.z * 2.0 - gl_Position.w;` before exit, and the OpenGL backends keep every texture's top row first in memory, so one shader draws identically on every target.
   - OpenGL's window rows go up while uploads, copies, compute and texture coordinates count from a texture's first row. So a pass into a texture draws upside down in OpenGL's terms, which puts the top row first, and one into the window's framebuffer draws upright. The backends (`glgpu`, `webgl`, Android's `GpuView`) tell the pipeline which through the GLSL uniform `nsgo_rows` (`glsl.RowsUniform`): -1 has the vertex stage mirror `gl_Position.y`, with the front face reversed and viewports and scissors passed as they are; the window's height keeps it, with viewports, scissors and readbacks flipped. The uniform also turns `gl_FragCoord.y` and `dpdy` into WebGPU's. `internal/platform/gputest` checks a backend against the software device ([#5488](https://github.com/nsgo-dev/nsgo/issues/5488)).
   - `vertex_index` counts from a draw's first or base vertex and `instance_index` from its first instance. `SV_VertexID`, `SV_InstanceID` and `gl_InstanceID` leave those out, as does `gl_VertexID` where a backend emulates the base vertex (OpenGL ES, WebGL 2), so the HLSL and GLSL writers add them from a constant buffer that only a vertex stage reading such an index has (`shaderir.DrawBaseGroup`). Direct3D 11 fills it before each draw, an indirect one's by a GPU copy from its arguments. On OpenGL `driver.GPUDrawBases` rewrites the frame to bind and fill it with ordinary commands, so the Android runtime needs nothing for it. OpenGL ES has no first instance in an indirect draw's arguments without `GL_EXT_base_instance`, so there such a draw runs from a copy with a zero instead, and one whose pipeline also steps vertex buffers by instance, which would miss it, is refused with `ErrUnsupported` ([#6214](https://github.com/nsgo-dev/nsgo/issues/6214)).

### Codegen matrix

| Target writer | Used by | Entry points | Vertex inputs | Uniform & storage bindings | Textures & samplers | Clip-space Z |
| --- | --- | --- | --- | --- | --- | --- |
| `internal/shaderir/msl` | macOS, iOS, (tvOS) | `vertex` / `fragment` functions | `[[stage_in]]` struct with `[[attribute(N)]]` | `constant T& [[buffer(slot)]]` / `device const T* [[buffer(slot)]]` (slot table mapped from `(group, binding)`) | `texture2d`/`texture3d`/`texturecube`/`texture2d_array`/`depth2d` `[[texture(N)]]`, `sampler [[sampler(N)]]` | Native `[0, 1]` |
| `internal/shaderir/hlsl` | Windows (D3D11 SM 5.0) | `vs_5_0` / `ps_5_0` / `cs_5_0` functions | `TEXCOORDn` input struct matching `D3D11_INPUT_ELEMENT_DESC` | `cbuffer : register(bN)` / `ByteAddressBuffer : register(tN)` / `RWByteAddressBuffer : register(uN)` | `Texture2D`/`Texture3D`/`TextureCube`/`Texture2DArray` `: register(tN)`, `RWTexture2D : register(uN)`, `SamplerState`/`SamplerComparisonState : register(sN)` | Native `[0, 1]` |
| `internal/shaderir/glsl` | Linux (3.30 / ES 3.00), WebGL 2 (ES 3.00), Android (ES 3.00) | `void main()` VS + FS | `layout(location = N) in` | `layout(std140) uniform` block bound per flattened slot (`glUniformBlockBinding`) | Synthesized combined `sampler2D`/`sampler3D`/`samplerCube`/`sampler2DArray`/`sampler2DShadow` per `(texture, sampler)` pair used in the shader, paired with `glBindSampler` | Remapped `[0, 1]` → `[-1, 1]` at VS exit |
| `internal/shaderir/wgsl` | WebGPU | `@vertex fn` / `@fragment fn` | `@location(N)` struct/params | `@group(G) @binding(B) var<uniform>` / `var<storage, read>` | `texture_2d`/`texture_3d`/`texture_cube`/`texture_2d_array`/`texture_depth_2d` + `sampler`/`sampler_comparison` | Native `[0, 1]` |

Every writer, and the software device, first drops what the program's constants rule out (`Program.WithoutDeadCode`), so a `const` may choose a shader's variant at no cost to the driver. Dropped code is still checked, and its bindings stay in the pipeline's layout: the WGSL writer names them in the entry point for the browser's automatic layouts.

For OpenGL's combined texture+sampler model, the GLSL writer emits one `uniform sampler*` per static `(textureBinding, samplerBinding)` pair referenced by sampling calls in the shader and returns the pair table alongside the GLSL source so the Linux, WebGL 2, and Android backends bind each texture unit and `glBindSampler` object deterministically.

The GLSL writer still declares explicit uniform buffers as `std140` blocks. For example, a valid WGSL `mat2x2<f32>` has 8-byte column stride, whereas `std140` uses 16 bytes. `std140` also rounds the outer block size up to a multiple of 16, so a buffer bound at its exact WGSL size may be too short on OpenGL, OpenGL ES, or WebGL 2 even when its field offsets agree.

## Headless testing and CI contract (`nsgotest`)

Testing follows NSGo's two-tier model ([testing](testing.md)):

1. **Headless command recorder (`go tool nsgo test`)**:
   - `nsgotest` implements the `driver` GPU surface purely in Go with zero native GPU dependencies.
   - `nsgotest.NoGPU` reports `SupportsGPU` false, to test the fallback UI. `nsgotest.NoGPUCompute` gives views `driver.BaselineGLES3GPUFeatures` and `BaselineGLES3GPULimits`, what WebGL 2 and OpenGL ES 3.0 both have without extensions, which tests in `internal/platform/webgl`, `glgpu` and `android` hold to those backends, and `nsgotest.EditGPUFeatures` changes single features. `nsgotest.GPUSDRWhiteScale` and `App.SetGPUSDRWhiteScale` stand in for the display's SDR white. `gpu.Device` refuses what they lack; the software device itself refuses what only the frame shows (`GPUSoftwareDevice.Restrict`): sampling a format that is not filterable, and an indirect draw's first instance.
   - Every `Create*`, `Write*`, `BeginRenderPass`, `Set*`, `Draw*`, `Copy*`, and `Submit` call runs the exact descriptor and binding validation rules (vertex stride/format bounds, bind group layout compatibility, attachment format match against pipeline `Targets`/`DepthStencil`, index buffer bounds) as on a device; a pipeline `SetPipeline` refuses reaches `ViewProps.OnError` and leaves a debug marker in the recorded frame.
   - Tests inspect recorded frames via `app.GPU(testID)` (`Frames()`, `Passes()`, `Draws()`, `Buffers()`, `Textures()`, `Pipelines()`, `ReadBuffer(id)`), inject simulated resets via `app.TriggerGPUDeviceLost(testID, reason)` and `app.RestoreGPUDevice(testID)`, and satisfy `ReadTexture` with either deterministic mock buffers or a tiny optional software clear/triangle path so readback wiring is testable without hardware.
   - The software device is bit-exact only within one `GOARCH` (and `GOAMD64` level) and Go toolchain. The compiler fuses `x*y + z` on arm64, amd64 `v3`+ and other FMA targets; only the rasterizer's edge functions round each product with an explicit `float32` conversion, so vertex transforms, interpolation, depth, blending and shader arithmetic can round differently and move a few edge pixels by one level. Cross-architecture goldens need a per-channel tolerance ([#3085](https://github.com/nsgo-dev/nsgo/issues/3085)).
   - The software device compiles each shader stage into instructions that run 32 invocations at a time (`gpu_software_compile.go`), and walks the shader's tree (`irVM`) only for what the compiler refuses, such as ray queries. The tree walker defines the result: a new builtin goes into both, and `TestCompiledShadersMatchTreeWalker` holds them to the same bits ([#7466](https://github.com/nsgo-dev/nsgo/issues/7466)). Compiled stages are shared by every device of the process (`gpu_software_cache.go`), within a memory bound and keyed by the IR that they are compiled from, so what the compiler reads beyond that IR belongs in the key and what a draw changes belongs in its `softExec`; a frame compiles the stages it draws with first in parallel ([#7765](https://github.com/nsgo-dev/nsgo/issues/7765)).
   - The software device draws `TopologyLineList` and `TopologyLineStrip` as 1-pixel lines, one pixel per column or row along the major axis, covering each line's first pixel and not its last so a strip draws each corner once, and `TopologyPointList` as 1-pixel points; lines and points are never culled, are front-facing and take no depth bias ([#5324](https://github.com/nsgo-dev/nsgo/issues/5324)).
2. **Offscreen target pixel tests (`nsgo test -target ...`, [#1110](https://github.com/nsgo-dev/nsgo/issues/1110))**:
   - A shared `internal/platform/gputest` suite renders canonical scenes into offscreen `TextureRenderAttachment` targets and reads pixels back through `Device.ReadTexture` (or native window screenshots):
     - Clear color and viewport/scissor clipping;
     - Depth-tested intersecting triangles and back-face culling;
     - Textured quad with nearest/linear filtering, wrap modes, and mipmaps;
     - Lit 3D cube with vertex normals, uniform buffer updates, and alpha blending;
     - Instanced draw (`DrawIndexedInstanced`);
     - Uploads, copies, clears and readbacks of the RGBA and BGRA formats in one channel order (`CheckChannelOrder`, [#5325](https://github.com/nsgo-dev/nsgo/issues/5325));
     - Copies of several layers, cube faces and slices at once from padded buffers and between textures, block-compressed, depth and multisampled ones included (`CheckCopies`, [#6699](https://github.com/nsgo-dev/nsgo/issues/6699));
     - Offscreen render-to-texture pass sampled by a second pass;
     - Resize and device-loss recovery.
   - Runs in CI across Apple Silicon (Metal), Windows (D3D11 / WARP), Linux (Xvfb + Mesa `llvmpipe` / GL 3.3), Web (headless Chrome with WebGPU and forced WebGL 2 fallback), and Android (emulator GLES 3.0).

## Implementation plan

Work is staged in reviewable issues (remaining cross-target parity, resolution scale, headless graphics, and GL uniform layout work is tracked in [#5791](https://github.com/nsgo-dev/nsgo/issues/5791)):

### Stage 1 — Foundation and six target backends ([#1059](https://github.com/nsgo-dev/nsgo/issues/1059))

1. **Foundation (`gpu`, `core`, `internal/driver`, `internal/engine`, `internal/shaderir`)**:
   - Add the `gpu` package and its rule in `internal/moduletest/layering_test.go` (`portable`, imports `core` only; `examples/` allowed to import `gpu`).
   - Add `core.Env.SupportsGPU()`, `driver.KindGPU`, GPU handle/lifecycle plumbing, and sideband `engine.Platform.SubmitGPU`.
   - Extend `internal/shaderir`, `internal/shader/wgsl`, and the four writers (`msl`, `hlsl`, `glsl`, `wgsl`) for vertex+fragment stages, `@location`, `@builtin`, `@group`/`@binding`, structs, samplers, and GLSL clip-space Z remap.
2. **[#1105](https://github.com/nsgo-dev/nsgo/issues/1105) — macOS and iOS (`internal/platform/apple`)**:
   - Metal `GPUView` on `CAMetalLayer` via `purego` and Objective-C runtime, extending `internal/platform/apple/shader.go`'s dedicated render goroutine so `nextDrawable` never blocks the main thread.
   - `MTLBuffer`, `MTLTexture` (2D/cube/2D-array/depth/MSAA), `MTLSamplerState`, `MTLRenderPipelineState`, `MTLDepthStencilState`, `MTLCommandBuffer` / `MTLRenderCommandEncoder`, and async blit readback.
   - Implemented in `internal/platform/apple/gpu.go`: passes that target the view draw into a persistent surface texture, which a presenting frame copies into the layer's drawable, so a pass that loads the surface and `Device.ReadSurface` both see the last frame. Uploads and readbacks blit through buffers in submission order. Buffers are private to the GPU where the device has no unified memory, as a shared buffer there sits in system memory behind PCIe, so a new buffer's contents also go in by blit; Apple GPUs and other unified-memory ones keep them shared ([#5675](https://github.com/nsgo-dev/nsgo/issues/5675)). `Depth24Plus` maps to `Depth32Float` (Apple GPUs have no 24-bit depth), and a pipeline's Metal state is made per depth attachment format the first time a pass uses it. tvOS reports `SupportsGPU() == false` until it is verified.
3. **[#1106](https://github.com/nsgo-dev/nsgo/issues/1106) — Windows (`internal/platform/windows`)**:
   - Direct3D 11 backend via `syscall` and COM vtables on the Direct2D/DXGI device (`ID3D11Device`, `ID3D11DeviceContext`, `D3DCompile` HLSL SM 5.0), compositing the GPU view cleanly beneath native views.
   - Full `DXGI_ERROR_DEVICE_REMOVED` / `DXGI_ERROR_DEVICE_RESET` detection and recovery into `OnDeviceLost` / `OnReady`.
4. **[#1107](https://github.com/nsgo-dev/nsgo/issues/1107) — Linux (`internal/platform/linux`)**:
   - OpenGL 3.3 Core / OpenGL ES 3.0 backend on `GtkGLArea` loaded through `libepoxy` via `purego`, extending `internal/platform/linux/shader.go`.
   - Per-context VAO cache, UBO/texture/sampler binding tables, offscreen FBOs, and headless Xvfb + Mesa `llvmpipe` pixel tests.
5. **[#1108](https://github.com/nsgo-dev/nsgo/issues/1108) — Web (`internal/platform/web`)**:
   - WebGPU (`navigator.gpu`) primary backend with automatic WebGL 2 fallback on `<canvas>` via `syscall/js`, covering both paths in headless Chrome tests (with a flag/override to exercise the WebGL 2 fallback explicitly).
6. **[#1109](https://github.com/nsgo-dev/nsgo/issues/1109) — Android (`internal/platform/android`)**:
   - OpenGL ES 3.0 `GpuView.java` on the Java runtime's shared GL `HandlerThread`, binary pipe command/upload encoding, and `classes.dex`/`classes.jar` rebuild via `internal/platform/android/runtime/build.sh`.
7. **[#1110](https://github.com/nsgo-dev/nsgo/issues/1110) — Headless `nsgotest` and CI**:
   - Complete `nsgotest` GPU command validator/recorder, device-loss test hooks, and the shared `internal/platform/gputest` offscreen pixel-readback suite wired into CI.

### Follow-up GPU capabilities

Tracked as staged follow-up issues once Stage 1 (`#1105`–`#1110`) is green on all six targets:

- **Pipeline, format, and rendering extensions ([#1189](https://github.com/nsgo-dev/nsgo/issues/1189)–[#1196](https://github.com/nsgo-dev/nsgo/issues/1196))**:
  - Compressed GPU texture formats (`BC1`, `BC3`, `BC4` and `BC5` unsigned ([#5534](https://github.com/nsgo-dev/nsgo/issues/5534)), `BC7`, `BC6H` unsigned and signed HDR ([#5636](https://github.com/nsgo-dev/nsgo/issues/5636)), `ETC2` RGB8/RGBA8 linear and sRGB, `EAC` R11 and RG11 unsigned, and `ASTC` 4×4 linear and sRGB, [#2684](https://github.com/nsgo-dev/nsgo/issues/2684)) with per-device capability probing (`Device.SupportsCompressedFormat`, `Features.TextureCompressionBC/ETC2/ASTC`) across Metal, Direct3D 11 (BCn), OpenGL 3.3/ES 3.0, WebGPU, WebGL 2, Android GLES 3.0, headless Vulkan (the families whose `textureCompression*` feature the device has, enabled at device creation, [#5910](https://github.com/nsgo-dev/nsgo/issues/5910)), and the headless software device (`internal/driver/gpu_compressed.go`), which decodes every format in Go, linearizes sRGB variants and keeps BC6H's HDR range and the precision of the one- and two-channel formats on upload; `Device.CreateTextureFromImage` also accepts `ImageSource.Compressed` and KTX2 `Data` sources, uploading all mip levels when supported or decoding level 0 to RGBA otherwise, which it converts to an explicit BGRA8, RGBA16Float or RGBA32Float format (a float one keeps BC6H's HDR range) and refuses to convert to any other ([#6020](https://github.com/nsgo-dev/nsgo/issues/6020)); BC6H without an explicit format is refused there, as only an 8-bit format clips it to [0, 1] ([#5911](https://github.com/nsgo-dev/nsgo/issues/5911));
  - HDR / floating-point render targets, linear/sRGB swapchain tone-mapping, and MSAA depth/color resolves;
  - Multiple render targets (MRT) and shadow-map comparison sampling (`textureSampleCompare`);
  - 4x MSAA render targets with pass-end and explicit `Encoder.ResolveTexture` resolves (a resolve render pass, so every backend with MSAA resolve targets runs it), pipeline stencil testing, up to four color targets, and the extended `FormatRG11B10Float` / `FormatR32Float` / `FormatRGBA32Float` / `FormatBGRA8UnormSRGB` / `FormatStencil8` formats ([#1192](https://github.com/nsgo-dev/nsgo/issues/1192), [#1235](https://github.com/nsgo-dev/nsgo/issues/1235), [#1236](https://github.com/nsgo-dev/nsgo/issues/1236)). They all run on the software device; the native backends report `Features.StencilTest` false until each wires it, and the `gpu` package rejects it there with `ErrUnsupported`;
  - the extended formats a device supports in part, which `Device.SupportsFormatUsage` tells per usage: sampled, filterable, renderable, blendable and multisampled ([#5339](https://github.com/nsgo-dev/nsgo/issues/5339)). Every native backend samples `FormatRGBA32Float`, `FormatR32Float` and `FormatRG11B10Float` with `textureLoad`; the other usages follow the device's own features or extensions, and `gpu` refuses what is missing with `ErrUnsupported`. `Features.ExtendedFormats` stays false there, because it promises every usage of every extended format, `FormatStencil8` included. On WebGPU a texture that a shader reads only with `textureLoad` binds as `unfilterable-float`, which takes filterable formats too;
  - the 16-bit data formats `FormatR16Unorm`, `FormatRG16Unorm`, `FormatRGBA16Unorm`, `FormatR16Float` and `FormatRG16Float` ([#5460](https://github.com/nsgo-dev/nsgo/issues/5460)), which always follow `Device.SupportsFormatUsage` and never `Features.ExtendedFormats`, as Vulkan, WebGPU and OpenGL ES leave the normalized ones optional. Metal, Direct3D 11 and desktop OpenGL have all five. OpenGL ES and WebGL 2 have the normalized ones with `EXT_texture_norm16`, WebGPU with `texture-formats-tier1`, where only `textureLoad` reads them, and Vulkan where the device samples and copies them. The software device keeps every value, and `ReadTexture` returns them as stored;
  - several color targets in one pass, each with its own load op, clear color, blend state and write mask. `Limits.MaxColorAttachments` is up to 8 on Metal, WebGPU and Direct3D 11 at feature level 11_0 ([#5708](https://github.com/nsgo-dev/nsgo/issues/5708), [#5722](https://github.com/nsgo-dev/nsgo/issues/5722)). The OpenGL backends report 1 where the context shares one blend state between draw buffers: they need OpenGL 4.0, OpenGL ES 3.2 or the draw-buffers-indexed extension, WebGL 2 needs `OES_draw_buffers_indexed`, and Android needs OpenGL ES 3.2, or 3.1 with `GL_EXT_draw_buffers_indexed`. The Vulkan device only computes, so it draws to none;
  - Dynamic uniform buffer offsets, ring-buffered streaming updates, mipmap generation, and GPU timing/profiling queries.
- **Compute, interop, and Stage 2 backends ([#1234](https://github.com/nsgo-dev/nsgo/issues/1234)–[#1240](https://github.com/nsgo-dev/nsgo/issues/1240))**:
  - Compute pipelines (`@compute @workgroup_size(X, Y, Z)`, `var<storage, read>`, `var<storage, read_write>`, `var<workgroup>`, `atomic<u32>` / `atomic<i32>` and WGSL `atomic*` built-ins ([#3389](https://github.com/nsgo-dev/nsgo/issues/3389)), `texture_storage_2d`, `texture_storage_3d`, `Device.CreateComputePipeline`, `Encoder.BeginComputePass`, `Dispatch` / `DispatchIndirect`, `Device.ReadBuffer`) with `Device.Capabilities().Features.Compute` / `Device.SupportsCompute()` capability queries ([#1234](https://github.com/nsgo-dev/nsgo/issues/1234)). A storage-texture binding reads and writes the one mip level and array layer (or cube face) its `BindGroupEntry.MipLevel` and `ArrayLayer` name, a volume's level with every depth slice, through a Vulkan image view, a Direct3D 11 UAV mip and array slice, a Metal texture view, or `glBindImageTexture`'s level and layer, so a compute pass can write each level of a mip chain, reading the previous one through a sampled binding of the same texture; Direct3D 11 unbinds an SRV that overlaps a bound UAV, so there that binding covers only the levels before the lowest one bound for storage ([#6023](https://github.com/nsgo-dev/nsgo/issues/6023)). In a render pass Direct3D 11 gives the fragment stage's storage textures and read-write storage buffers slots after the color targets, eight in all, and the vertex stage's need feature level 11_1; a pipeline beyond that reports `ErrUnsupported` ([#6156](https://github.com/nsgo-dev/nsgo/issues/6156)). Compute shaders compile to MSL (`kernel void`), HLSL SM 5.0 (`[numthreads]` + `ByteAddressBuffer`/`RWByteAddressBuffer` + `RWTexture2D` / `RWTexture3D`), WGSL, and GLSL 4.30 / ES 3.10 (`layout(local_size_*) in;` + `std430` SSBOs). Dispatch runs on the headless software device (`gpu.NewSoftwareRenderer`, `nsgotest`), on Metal on macOS and iOS ([#4581](https://github.com/nsgo-dev/nsgo/issues/4581)), on Direct3D 11 on Windows ([#4620](https://github.com/nsgo-dev/nsgo/issues/4620)) — in a `gpu.View` and on `gpu.NewHardwareRenderer` alike — and on OpenGL 4.3+ / OpenGL ES 3.1+ on Linux (`GtkGLArea` and `gpu.NewHardwareRenderer`) and Android (`GpuView.java`, [#4621](https://github.com/nsgo-dev/nsgo/issues/4621)). On Metal each compute pass is an `MTLComputeCommandEncoder` of the frame's command buffer, in recorded order with its render passes and copies; Metal's hazard tracking makes a pass, an indirect draw or a copy wait for the writes it reads, `ReadBuffer` blits its range into a shared buffer read once the frame completes, and the MSL writer zeroes a kernel's `var<workgroup>` memory before its body, as WGSL requires and Metal's threadgroup memory does not. Metal reports `Limits.MaxBufferSize` and `MaxStorageBufferBindingSize` from the device's `maxBufferLength`, capped below 4 GiB, and creates storage textures in the formats it creates without `Features.ExtendedFormats` (`FormatRGBA8Unorm`, `FormatRGBA16Float`). On Direct3D 11 (feature level 11_0+), compute pipelines compile to `cs_5_0` `ID3D11ComputeShader` (rejecting workgroups beyond 1024 threads or `1024×1024×64`), bind raw `ByteAddressBuffer` SRVs, `RWByteAddressBuffer` / `RWTexture2D` / `RWTexture3D` UAVs, samplers, and `CSSetConstantBuffers1` dynamic offsets, unbind compute views and IA buffers between dispatches and passes to prevent D3D11 UAV/SRV/IA hazards, read buffers back through staging buffers, and the HLSL writer zeroes `groupshared` workgroup variables behind a `GroupMemoryBarrierWithGroupSync()` before the kernel body. On OpenGL 4.3+ and OpenGL ES 3.1+, compute programs compile from `#version 430 core` / `#version 310 es` only when the active context supports 4.3+ or ES 3.1+ (older contexts keep `Features.Compute` false), the GLSL writer zeroes `var<workgroup>` variables behind `memoryBarrierShared(); barrier();` before the kernel body, storage textures allocate immutable storage (`glTexStorage2D`, `glTexStorage3D` for volumes) bound via `glBindImageTexture` (layered for volumes), `glMemoryBarrier` orders compute writes before later dispatches, render passes, indirect draws/dispatches, copies and readbacks, `ReadBuffer` maps the range via `glMapBufferRange(GL_MAP_READ_BIT)`, compute programs cache driver binaries via `GL_ARB_get_program_binary` into `gpu.PipelineCache` or the automatic per-user disk cache (`os.UserCacheDir()/nsgo/gl-program-cache`), and compute limits are queried directly from the GL context. Setting `PreciseMath: true` on `ComputePipelineDesc` or `PipelineDesc` ([#4591](https://github.com/nsgo-dev/nsgo/issues/4591)) compiles Metal libraries with `MTLCompileOptions` safe math (`MTLMathModeSafe` + `MTLMathFloatingPointFunctionsPrecise` on macOS 15+ / iOS 18+, `fastMathEnabled = NO` earlier) and `#pragma STDC FP_CONTRACT OFF` so NaN/infinity comparisons and separate multiply-add rounding (`a * b - c * d`) hold, passes `D3DCOMPILE_IEEE_STRICTNESS` (`/Gis`) on Direct3D 11, emits GLSL 4.00+ `precise` qualifiers on desktop OpenGL 4.3+, decorates SPIR-V arithmetic with `NoContraction` on Vulkan and, where `shaderSignedZeroInfNanPreserveFloat32` allows, declares `SignedZeroInfNanPreserve` for 32-bit floats, without which a driver may fold `inf - inf` to 0 ([#6686](https://github.com/nsgo-dev/nsgo/issues/6686)), and keys both `PipelineCache` and Metal's library cache on `PreciseMath`; OpenGL ES and WebGPU have no pipeline-level fast-math toggle. WebGPU and WebGL 2 still report `Features.Compute` false until WebGPU wires compute dispatch. Where `SupportsCompute()` is false, creating compute pipelines, read/write storage or storage texture bindings, dispatching, or `ReadBuffer` returns `gpu.ErrUnsupported`, and a compute pass records nothing; applications should fall back to CPU updates (`Device.WriteBuffer`) or ping-pong render-to-texture passes. The software device evaluates the shader builtins it runs — trigonometry, exponentials and logarithms, `sign`, `trunc`, `round`, `mod`, `distance`, `faceForward`, `refract`, `transpose`, `determinant`, the bit casts, the matrix constructors and the `atomic*` built-ins — against Go's `math` package (and synchronized 32-bit storage/workgroup memory for atomics and barriers), shades the fragments of a pipeline that takes derivatives or implicit-LOD texture samples in 2x2 quads, so `dpdx`, `dpdy`, `fwidth` and their coarse and fine forms are differences across the quad as on hardware, with helper lanes outside the triangle that write nothing ([#4198](https://github.com/nsgo-dev/nsgo/issues/4198)), and `textureSample` and `textureSampleBias` compute their implicit LOD from the quad's UV derivatives, clamped to the sampler's `MinLOD`/`MaxLOD` and the texture's mip levels and filtering between levels when `MipmapFilter` is linear ([#4344](https://github.com/nsgo-dev/nsgo/issues/4344)), and refuses a pipeline that calls any other builtin rather than drawing a zero where the call is ([#2334](https://github.com/nsgo-dev/nsgo/issues/2334)).
  - Acceleration structures and ray queries ([#4623](https://github.com/nsgo-dev/nsgo/issues/4623), [#4625](https://github.com/nsgo-dev/nsgo/issues/4625), [#4626](https://github.com/nsgo-dev/nsgo/issues/4626), [#4696](https://github.com/nsgo-dev/nsgo/issues/4696)): `Device.SupportsRayQuery()` (`Features.RayQuery`) and `Limits.MaxBLASGeometries`/`MaxBLASTriangles`/`MaxTLASInstances` gate bottom-level (`Device.CreateBLAS`, `Encoder.BuildBLAS`/`RefitBLAS` from triangle vertex and optional `uint16`/`uint32` index buffers) and top-level (`Device.CreateTLAS`, `Encoder.BuildTLAS`/`RefitTLAS` from transformed instances with 24-bit custom indices, 8-bit visibility masks, and face/opacity flags) acceleration structures, bound as `BindingAccelerationStructure` / `BindGroupEntry.TLAS`. Build and refit commands run in recorded order with buffer copies and passes. Compute, vertex and fragment shaders trace them with the WGSL ray-tracing proposal's `ray_query` (`enable wgpu_ray_query;`, `acceleration_structure`, `RayDesc`, `RayIntersection`, `rayQueryInitialize`/`Proceed`/`ConfirmIntersection`/`Terminate`/`GetCommittedIntersection`/`GetCandidateIntersection`, naga's shape); `rayQueryGenerateIntersection` is rejected, as there are no bounding-box geometries. Faces follow DXR, Vulkan and Metal: a triangle is front-facing where the ray meets the side `(v1-v0)×(v2-v0)` points to, in object space, so a mirroring instance transform does not flip it; `TriangleFrontFaceCCW` does.
    - The software device (`internal/driver/gpu_software_bvh.go`, `gpu_software_rayquery.go`) builds binned-SAH or fast-build BVHs, refits them bottom-up, and steps a deterministic watertight query that the compute, vertex and fragment shader VMs drive.
    - Metal (`internal/platform/apple/gpu_accel.go`) reports `RayQuery` where `supportsRaytracing` and `supportsRaytracingFromRender` do (Apple silicon) and `RayQueryHardware` (`Device.SupportsHardwareRayQuery()`) where the device also supports `MTLGPUFamilyApple9` (A17 Pro, M3 and later; [#4741](https://github.com/nsgo-dev/nsgo/issues/4741)), builds and refits primitive and instance acceleration structures (`MTLAccelerationStructureUserIDInstanceDescriptor`, custom index as user ID) in an acceleration-structure encoder between blits and passes, binds TLASes on compute encoders (`setAccelerationStructure:atBufferIndex:` with `useResource:usage:`) and render encoders (`setVertexAccelerationStructure:atBufferIndex:` / `setFragmentAccelerationStructure:atBufferIndex:` with `useResource:usage:stages:`) so referenced BLASes are resident and hazard-tracked. The MSL writer lowers `ray_query` to `intersection_query<triangle_data, instancing>` rather than `intersector`: its `next()`/`commit_triangle_intersection()`/`abort()` step candidates as `rayQueryProceed`/`ConfirmIntersection`/`Terminate` do, so non-opaque triangles reach the shader. `gpu/rayquery_test.go` checks the software device and Metal give the same hit kind, distance, ids, barycentrics and face for rays across mixed instances in compute, fragment and vertex shaders, before and after refits.
    - Direct3D 11, OpenGL, WebGPU and WebGL report `RayQuery` and `RayQueryHardware` false, and their writers reject a module that uses ray queries; DXR 1.1 and Vulkan/`GL_EXT_ray_query` are goals.
  - Zero-copy interop with `core.Image`, `core.Video`, and pixel buffers, and [imported textures](#imported-textures) cover Direct3D 11, DMA-BUF and IOSurface;
  - Stage 2 **Android Vulkan** (`purego` once bionic `dlopen` and cross-process surface sharing land) and Stage 2 **HarmonyOS** GPU surface support.

### Completion criteria

Issue [#1059](https://github.com/nsgo-dev/nsgo/issues/1059) closes when a depth-tested, textured, lit 3D mesh (with instancing and an offscreen render-target pass) renders inside a `gpu.View` with native NSGo HUD controls layered over it, submits frames from `Scope.RequestAnimationFrame` with zero UI view-tree commits per frame, passes `internal/platform/gputest` pixel checks on macOS, iOS, Windows, Linux, Web (both WebGPU and WebGL 2 fallback), and Android, passes headless `nsgotest` command validation and device-loss recovery tests, and reports `Env.SupportsGPU() == false` cleanly on watchOS, mini programs, and Stage 1 HarmonyOS.
