//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/cuda"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// Direct3D 11 GPU view backend (docs/architecture/gpu.md, #1106).
//
// Each KindGPU view renders on the same ID3D11Device that Direct2D uses (mainGfx.d3d) into a BGRA8Unorm ID3D11Texture2D wrapped as an ID2D1Bitmap1 via IDXGISurface. Off-commit GPUFrame batches arrive through window.SubmitGPU (wmGPU) without triggering UI view-tree commits; after executing passes that touch the swapchain texture, the window marks only the GPU view damaged so Direct2D composites it cleanly beneath any HUD children.

// Additional ID3D11Device and ID3D11DeviceContext vtable indexes beyond those already declared in shader.go and video.go (verified against d3d11.h).
const (
	// ID3D11Device
	d3dCreateTexture3D               = 6
	d3dCreateDepthStencilView        = 10
	d3dCreateInputLayout             = 11
	d3dCreateBlendState              = 20
	d3dCreateDepthStencilState       = 21
	d3dCreateRasterizerState         = 22
	d3dCreateSamplerState            = 23
	d3dCreateQuery                   = 24
	d3dCheckFormatSupport            = 29
	d3dCheckMultisampleQualityLevels = 30
	d3dGetDeviceRemovedReason        = 39

	// ID3D11DeviceContext
	ctxVSSetConstantBuffers         = 7
	ctxPSSetSamplers                = 10
	ctxDrawIndexed                  = 12
	ctxMap                          = 14
	ctxUnmap                        = 15
	ctxIASetVertexBuffers           = 18
	ctxIASetIndexBuffer             = 19
	ctxDrawIndexedInstanced         = 20
	ctxDrawInstanced                = 21
	ctxVSSetShaderResources         = 25
	ctxVSSetSamplers                = 26
	ctxBegin                        = 27
	ctxEnd                          = 28
	ctxGetData                      = 29
	ctxOMSetRenderTargetsAndUAVs    = 34 // OMSetRenderTargetsAndUnorderedAccessViews
	ctxOMSetBlendState              = 35
	ctxOMSetDepthStencilState       = 36
	ctxDrawIndexedInstancedIndirect = 39
	ctxDrawInstancedIndirect        = 40
	ctxRSSetState                   = 43
	ctxRSSetScissorRects            = 45
	ctxCopySubresourceRegion        = 46
	ctxCopyResource                 = 47
	ctxClearDepthStencilView        = 53
	ctxResolveSubresource           = 57
	ctxFlush                        = 111

	// D3D11_QUERY and GetData constants (d3d11.h).
	d3d11QueryTimestamp         uint32 = 2
	d3d11QueryTimestampDisjoint uint32 = 3
	d3d11AsyncGetDataDoNotFlush uint32 = 0x1
	winSOK                      uint32 = 0
	winSFalse                   uint32 = 1
)

// d3d11InputElementDesc matches D3D11_INPUT_ELEMENT_DESC.
type d3d11InputElementDesc struct {
	semanticName         *byte
	semanticIndex        uint32
	format               uint32
	inputSlot            uint32
	alignedByteOffset    uint32
	inputSlotClass       uint32
	instanceDataStepRate uint32
}

// d3d11SubresourceData matches D3D11_SUBRESOURCE_DATA.
type d3d11SubresourceData struct {
	pSysMem          uintptr
	sysMemPitch      uint32
	sysMemSlicePitch uint32
}

// d3d11MappedSubresource matches D3D11_MAPPED_SUBRESOURCE.
type d3d11MappedSubresource struct {
	pData      *byte
	rowPitch   uint32
	depthPitch uint32
}

// d3d11QueryDesc matches D3D11_QUERY_DESC (8 bytes).
type d3d11QueryDesc struct {
	query     uint32
	miscFlags uint32
}

// d3d11QueryDataTimestampDisjoint matches D3D11_QUERY_DATA_TIMESTAMP_DISJOINT (16 bytes).
type d3d11QueryDataTimestampDisjoint struct {
	frequency uint64
	disjoint  int32
	_         uint32
}

type d3d11QueryHandle struct {
	query *comObject
}

func (q *d3d11QueryHandle) Release() {
	if q == nil {
		return
	}
	releaseAll(&q.query)
}

// Null-terminated ASCII semantic name kept alive for CreateInputLayout.
var d3dTexcoordSemantic = []byte("TEXCOORD\x00")

// gpuAvailable reports whether Direct3D 11 and D3DCompile are available on this Windows host (hardware adapter or WARP software fallback).
func gpuAvailable() bool {
	if _, err := devices(); err != nil {
		return false
	}
	return d3dCompile.Find() == nil
}

// d3dCompileHLSLRaw invokes D3DCompile directly without consulting the bytecode cache.
func d3dCompileHLSLRaw(src, entry, target string, flags uint32) ([]byte, string) {
	if err := d3dCompile.Find(); err != nil {
		return nil, err.Error()
	}
	if len(src) == 0 {
		return nil, "empty HLSL source"
	}
	code := []byte(src)
	name := append([]byte("nsgo_gpu"), 0)
	e := append([]byte(entry), 0)
	t := append([]byte(target), 0)
	var blob, errs *comObject
	hr, _, _ := d3dCompile.Call(
		uintptr(unsafe.Pointer(&code[0])), uintptr(len(code)),
		uintptr(unsafe.Pointer(&name[0])),
		0, 0,
		uintptr(unsafe.Pointer(&e[0])),
		uintptr(unsafe.Pointer(&t[0])),
		uintptr(flags), 0,
		uintptr(unsafe.Pointer(&blob)),
		uintptr(unsafe.Pointer(&errs)),
	)
	var diag string
	if errs != nil {
		if failed(hr) {
			diag = blobString(errs)
		}
		errs.release()
	}
	if failed(hr) || blob == nil {
		if diag == "" {
			diag = hresultError("D3DCompile", hr).Error()
		}
		return nil, diag
	}
	defer blob.release()
	return []byte(blobString(blob)), ""
}

// compileHLSLDetailedCached compiles entry of src for target (vs_5_0 / ps_5_0), reusing compiled DXBC bytecode across devices via globalHLSLCache and optional persistent blobCache (#3718, #3828).
func compileHLSLDetailedCached(src, entry, target string, flags uint32, blobCache driver.GPUPipelineBlobCache) ([]byte, string) {
	return globalHLSLCache.GetOrCompile(src, entry, target, flags, blobCache, d3dCompileHLSLRaw)
}

// compileHLSLDetailed compiles entry of src for target (vs_5_0 / ps_5_0), returning cached or freshly compiled DXBC bytecode or the compiler's diagnostic text.
func compileHLSLDetailed(src, entry, target string) ([]byte, string) {
	return compileHLSLDetailedCached(src, entry, target, d3dCompileFlagsDefault, nil)
}

// --- Native D3D11 resource wrappers implementing d3dReleaser ---

type d3d11SwapTargets struct {
	swapTex, swapRTV, bitmap *comObject
	msaaTex, msaaRTV         *comObject
	depthTex, depthDSV       *comObject
	hdrSwap                  *comObject // optional DirectComposition HDR IDXGISwapChain1
	format                   driver.GPUTextureFormat
	colorSpace               driver.GPUColorSpace
	dxgiFmt                  uint32
	depthFmt                 driver.GPUTextureFormat
	bitmapScale              float32
	generation               uint64
}

func (s *d3d11SwapTargets) SurfaceFormat() driver.GPUTextureFormat  { return s.format }
func (s *d3d11SwapTargets) SurfaceColorSpace() driver.GPUColorSpace { return s.colorSpace }
func (s *d3d11SwapTargets) SurfaceSamples() int {
	if s.msaaRTV != nil {
		return 4
	}
	return 1
}

func (s *d3d11SwapTargets) Release() {
	if s == nil {
		return
	}
	releaseAll(&s.hdrSwap, &s.bitmap, &s.depthDSV, &s.depthTex, &s.msaaRTV, &s.msaaTex, &s.swapRTV, &s.swapTex)
}

func (s *d3d11SwapTargets) presentHDR(ctx *comObject) {
	if s == nil || s.hdrSwap == nil || s.swapTex == nil || ctx == nil {
		return
	}
	var back *comObject
	if failed(s.hdrSwap.call(swapGetBuffer, 0, uintptr(unsafe.Pointer(&iidD3D11Texture2D)), uintptr(unsafe.Pointer(&back)))) || back == nil {
		return
	}
	ctx.call(ctxCopyResource, back.ptr(), s.swapTex.ptr())
	back.release()
	s.hdrSwap.call(swapPresent, 0, 0)
}

func (s *d3d11SwapTargets) ensureBitmap(dc *comObject, scale float32) *comObject {
	if s == nil || s.swapTex == nil {
		return nil
	}
	if s.bitmap != nil && s.bitmapScale == scale {
		return s.bitmap
	}
	releaseAll(&s.bitmap)
	surface := s.swapTex.query(&iidDXGISurface)
	if surface == nil {
		return nil
	}
	defer surface.release()
	if scale <= 0 {
		scale = 1
	}
	props := bitmapProperties1{
		format:    s.dxgiFmt,
		alphaMode: d2dAlphaPremultiplied,
		dpiX:      96 * scale,
		dpiY:      96 * scale,
	}
	if failed(dc.call(dcCreateBitmapFromDxgiSurface, surface.ptr(), uintptr(unsafe.Pointer(&props)),
		uintptr(unsafe.Pointer(&s.bitmap)))) {
		return nil
	}
	s.bitmapScale = scale
	return s.bitmap
}

type d3d11BufferHandle struct {
	buf     *comObject // non-constant buffer (vertex/index/storage/indirect), nil for uniform-only
	cb      *comObject // constant buffer (D3D11_BIND_CONSTANT_BUFFER), nil if not uniform
	srv     *comObject // raw byte-address buffer SRV (full buffer)
	uav     *comObject // raw byte-address buffer UAV (full buffer)
	subSRVs map[uint64]*comObject
	subUAVs map[uint64]*comObject
}

func (b *d3d11BufferHandle) Release() {
	if b == nil {
		return
	}
	for k, v := range b.subUAVs {
		v.release()
		delete(b.subUAVs, k)
	}
	b.subUAVs = nil
	for k, v := range b.subSRVs {
		v.release()
		delete(b.subSRVs, k)
	}
	b.subSRVs = nil
	releaseAll(&b.uav, &b.srv, &b.cb, &b.buf)
}

type d3d11TextureHandle struct {
	tex, srv, rtv, dsv, uav *comObject
	sliceRTVs               map[uint64]*comObject
	// subUAVs holds the UAVs storage bindings of one mip level and array layer made, keyed by mip level << 32 | array layer.
	subUAVs map[uint64]*comObject
	// subSRVs holds the SRVs of the first mip levels alone that sampled bindings use beside a storage binding of a later one, keyed by their number of levels.
	subSRVs map[uint32]*comObject
	// shared is the shared texture an imported plane views, and mutex its IDXGIKeyedMutex (gpu_external.go).
	shared *d3d11SharedTexture
	mutex  *comObject
	// cudaReg is a CUDA import's registration; Release returns the texture to cudaPool under cudaKey instead of releasing it (gpu_external.go).
	cudaReg  *cuda.Registration
	cudaKey  cuda.Key
	cudaPool *cuda.Pool[*d3d11TextureHandle]
}

func (t *d3d11TextureHandle) Release() {
	if t == nil {
		return
	}
	if t.cudaReg != nil && t.cudaPool != nil {
		pool := t.cudaPool
		t.cudaPool = nil
		pool.Put(t.cudaKey, t, t.cudaReg)
		return
	}
	for k, r := range t.sliceRTVs {
		r.release()
		delete(t.sliceRTVs, k)
	}
	t.sliceRTVs = nil
	for k, v := range t.subUAVs {
		v.release()
		delete(t.subUAVs, k)
	}
	t.subUAVs = nil
	for k, v := range t.subSRVs {
		v.release()
		delete(t.subSRVs, k)
	}
	t.subSRVs = nil
	releaseAll(&t.mutex, &t.uav, &t.dsv, &t.rtv, &t.srv, &t.tex)
	if t.shared != nil {
		t.shared.release()
		t.shared = nil
	}
}

func (t *d3d11TextureHandle) rtvFor(d3d *comObject, desc driver.GPUTextureDesc, mip, layer uint32) *comObject {
	// A volume's own view spans every slice, which a clear would reach.
	volume := desc.Dimension == driver.GPUDim3D
	if mip == 0 && layer == 0 && t.rtv != nil && !volume {
		return t.rtv
	}
	key := uint64(mip)<<32 | uint64(layer)
	if r := t.sliceRTVs[key]; r != nil {
		return r
	}
	_, _, rtvFmt, _ := d3dTextureFormats(desc.Format, desc.Usage&driver.GPUTextureSampled != 0)
	if rtvFmt == dxgiFmtUnknown {
		return nil
	}
	samples := uint32(max(desc.SampleCount, 1))
	layers := max(desc.Layers, 1)
	if desc.Dimension == driver.GPUDimCube && layers < 6 {
		layers = 6
	}
	rd := d3dRTVDescriptorForSlice(rtvFmt, samples, layers, mip, layer)
	if volume {
		rd = d3d11RTVDesc{format: rtvFmt, viewDimension: d3d11RTVDimTexture3D, u0: mip, u1: layer, u2: 1}
	}
	var r *comObject
	if failed(d3d.call(d3dCreateRenderTargetView, t.tex.ptr(), uintptr(unsafe.Pointer(&rd)), uintptr(unsafe.Pointer(&r)))) {
		return nil
	}
	if t.sliceRTVs == nil {
		t.sliceRTVs = map[uint64]*comObject{}
	}
	t.sliceRTVs[key] = r
	return r
}

type d3d11SamplerHandle struct {
	state *comObject
}

func (s *d3d11SamplerHandle) Release() {
	if s == nil {
		return
	}
	releaseAll(&s.state)
}

type d3d11PipelineHandle struct {
	vs, ps      *comObject
	inputLayout *comObject
	rs          *comObject
	dss         *comObject
	bs          *comObject
}

func (p *d3d11PipelineHandle) Release() {
	if p == nil {
		return
	}
	releaseAll(&p.bs, &p.dss, &p.rs, &p.inputLayout, &p.ps, &p.vs)
}

// --- d3d11NativeOps implements d3dNativeOps over mainGfx's ID3D11Device, or a headless device's own ---

type d3d11NativeOps struct {
	scaleFn func() float32
	// own is a headless device's Direct3D device, whose surface no window shows (gpu_headless.go); nil for a view's, which draws on mainGfx's.
	own *gfx
	// shared holds each shared texture opened during the current Submit, by NT handle, cleared by EndImportBatch (gpu_external.go).
	shared map[uintptr]*d3d11SharedTexture
	// cuda copies CUDA planes into textures, nil unless SupportsCUDAImport found a CUDA device driving the device; cudaPool keeps the registered textures closed imports leave.
	cuda     *cuda.Driver
	cudaPool *cuda.Pool[*d3d11TextureHandle]
}

// devices returns the devices n draws with: its own, or the main thread's.
func (n *d3d11NativeOps) devices() (*gfx, error) {
	if n.own != nil {
		return n.own, nil
	}
	return devices()
}

func (n *d3d11NativeOps) getDevices() (*gfx, *comObject, error) {
	g, err := n.devices()
	if err != nil {
		return nil, nil, err
	}
	var ctx *comObject
	g.d3d.call(d3dGetImmediateContext, uintptr(unsafe.Pointer(&ctx)))
	if ctx == nil {
		return nil, nil, errors.New("d3d11: failed to obtain immediate device context")
	}
	return g, ctx, nil
}

func (n *d3d11NativeOps) DeviceRemovedReason() uint32 {
	g := mainGfx
	if n.own != nil {
		g = n.own
	}
	if g == nil || g.d3d == nil {
		return 0
	}
	hr := g.d3d.call(d3dGetDeviceRemovedReason)
	if failed(hr) {
		return uint32(hr)
	}
	return 0
}

// dxgiAdapterGetDesc is IDXGIAdapter::GetDesc (vtable index 8 in dxgi.h).
const dxgiAdapterGetDesc = 8

// dxgiAdapterDesc matches DXGI_ADAPTER_DESC (dxgi.h).
type dxgiAdapterDesc struct {
	description           [128]uint16
	vendorID              uint32
	deviceID              uint32
	subSysID              uint32
	revision              uint32
	dedicatedVideoMemory  uintptr
	dedicatedSystemMemory uintptr
	sharedSystemMemory    uintptr
	adapterLuidLow        uint32
	adapterLuidHigh       int32
}

func readD3D11AdapterDesc(d3d *comObject, desc *dxgiAdapterDesc) error {
	dxgiDev := d3d.query(&iidDXGIDevice)
	if dxgiDev == nil {
		return errors.New("the Direct3D device has no DXGI device")
	}
	defer dxgiDev.release()
	var adapter *comObject
	if hr := dxgiDev.call(dxgiDeviceGetAdapter, uintptr(unsafe.Pointer(&adapter))); failed(hr) {
		return hresultError("no DXGI adapter", hr)
	}
	defer adapter.release()
	if hr := adapter.call(dxgiAdapterGetDesc, uintptr(unsafe.Pointer(desc))); failed(hr) {
		return hresultError("could not describe the DXGI adapter", hr)
	}
	return nil
}

// isWARP reports whether desc is the Microsoft Basic Render Driver's, which draws on the CPU.
func (desc *dxgiAdapterDesc) isWARP() bool { return desc.vendorID == 0x1414 && desc.deviceID == 0x008c }

func d3d11AdapterInfo(d3d *comObject) driver.GPUAdapterInfo {
	var desc dxgiAdapterDesc
	if d3d == nil || readD3D11AdapterDesc(d3d, &desc) != nil {
		return driver.GPUAdapterInfo{}
	}
	return driver.GPUAdapterInfo{
		Vendor:      dxgiVendorName(desc.vendorID),
		Description: syscall.UTF16ToString(desc.description[:]),
		Software:    desc.isWARP(),
	}
}

func (n *d3d11NativeOps) AdapterInfo() driver.GPUAdapterInfo {
	g, err := n.devices()
	if err != nil || g == nil || g.d3d == nil {
		return driver.GPUAdapterInfo{}
	}
	return d3d11AdapterInfo(g.d3d)
}

func (n *d3d11NativeOps) CreateSwapTargets(pw, ph uint32, cfg driver.GPUViewConfig) (d3dReleaser, uint32, error) {
	g, err := n.devices()
	if err != nil {
		return nil, 0, err
	}
	surfFmt, surfCS, dxgiFmt, dxgiCS := d3dResolveSwapFormat(cfg)
	if n.own != nil {
		// No window shows a headless surface, so it takes the format asked for rather than what Direct2D composites.
		surfFmt, surfCS, dxgiFmt = driver.GPUFormatRGBA8Unorm, driver.GPUColorSpaceSRGB, dxgiFmtR8G8B8A8Unorm
	}
	var hdrSwap *comObject
	if surfCS.IsHDR() {
		if sc, scErr := createHDRCompositionSwapChain(g, pw, ph, dxgiFmt, dxgiCS); scErr == nil {
			hdrSwap = sc
		} else {
			// Fall back to standard SDR Direct2D bitmap composition when DirectComposition or the HDR color space is unavailable.
			surfFmt = driver.GPUFormatBGRA8Unorm
			surfCS = driver.GPUColorSpaceSRGB
			dxgiFmt = dxgiFmtB8G8R8A8Unorm
		}
	}
	st := &d3d11SwapTargets{
		hdrSwap:    hdrSwap,
		format:     surfFmt,
		colorSpace: surfCS,
		dxgiFmt:    dxgiFmt,
		depthFmt:   cfg.DepthFormat,
		generation: gfxGeneration,
	}
	swapDesc := d3d11Texture2DDesc{
		width:       pw,
		height:      ph,
		mipLevels:   1,
		arraySize:   1,
		format:      dxgiFmt,
		sampleCount: 1,
		usage:       d3d11UsageDefault,
		bindFlags:   d3d11BindRenderTarget | d3d11BindShaderResource,
	}
	if hr := g.d3d.call(d3dCreateTexture2D, uintptr(unsafe.Pointer(&swapDesc)), 0, uintptr(unsafe.Pointer(&st.swapTex))); failed(hr) {
		st.Release()
		return nil, uint32(hr), hresultError("d3d11: CreateTexture2D swapchain", hr)
	}
	if hr := g.d3d.call(d3dCreateRenderTargetView, st.swapTex.ptr(), 0, uintptr(unsafe.Pointer(&st.swapRTV))); failed(hr) {
		st.Release()
		return nil, uint32(hr), hresultError("d3d11: CreateRenderTargetView swapchain", hr)
	}
	samples := uint32(max(cfg.SampleCount, 1))
	if samples > 1 {
		msaaDesc := d3d11Texture2DDesc{
			width:       pw,
			height:      ph,
			mipLevels:   1,
			arraySize:   1,
			format:      dxgiFmt,
			sampleCount: samples,
			usage:       d3d11UsageDefault,
			bindFlags:   d3d11BindRenderTarget,
		}
		if hr := g.d3d.call(d3dCreateTexture2D, uintptr(unsafe.Pointer(&msaaDesc)), 0, uintptr(unsafe.Pointer(&st.msaaTex))); failed(hr) {
			// Fall back to non-MSAA if the adapter rejects the sample count.
			samples = 1
		} else if hr := g.d3d.call(d3dCreateRenderTargetView, st.msaaTex.ptr(), 0, uintptr(unsafe.Pointer(&st.msaaRTV))); failed(hr) {
			releaseAll(&st.msaaTex)
			samples = 1
		}
	}
	// depthFailed gives up, or falls back to one sample where the adapter has room for 4x color but not for its depth.
	depthFailed := func(op string, hr uintptr) (d3dReleaser, uint32, error) {
		st.Release()
		if samples > 1 {
			cfg.SampleCount = 1
			return n.CreateSwapTargets(pw, ph, cfg)
		}
		return nil, uint32(hr), hresultError(op, hr)
	}
	if cfg.DepthFormat != driver.GPUFormatUndefined {
		depthTexFmt, _, _, depthDSVFmt := d3dTextureFormats(cfg.DepthFormat, false)
		depthDesc := d3d11Texture2DDesc{
			width:       pw,
			height:      ph,
			mipLevels:   1,
			arraySize:   1,
			format:      depthTexFmt,
			sampleCount: samples,
			usage:       d3d11UsageDefault,
			bindFlags:   d3d11BindDepthStencil,
		}
		if hr := g.d3d.call(d3dCreateTexture2D, uintptr(unsafe.Pointer(&depthDesc)), 0, uintptr(unsafe.Pointer(&st.depthTex))); failed(hr) {
			return depthFailed("d3d11: CreateTexture2D depth", hr)
		}
		dsvDesc := d3d11DSVDesc{format: depthDSVFmt, viewDimension: d3d11DSVDimTexture2D}
		if samples > 1 {
			dsvDesc.viewDimension = d3d11DSVDimTexture2DMS
		}
		if hr := g.d3d.call(d3dCreateDepthStencilView, st.depthTex.ptr(), uintptr(unsafe.Pointer(&dsvDesc)), uintptr(unsafe.Pointer(&st.depthDSV))); failed(hr) {
			return depthFailed("d3d11: CreateDepthStencilView swapchain", hr)
		}
	}
	if st.hdrSwap == nil && n.own == nil {
		scale := float32(1)
		if n.scaleFn != nil {
			scale = n.scaleFn()
		}
		st.ensureBitmap(g.dc, scale)
	}
	return st, 0, nil
}

func (n *d3d11NativeOps) CreateBuffer(mainDesc d3d11BufferDesc, hasCB bool, cbDesc d3d11BufferDesc, initData, cbShadow []byte) (d3dReleaser, uint32, error) {
	g, err := n.devices()
	if err != nil {
		return nil, 0, err
	}
	h := &d3d11BufferHandle{}
	if hasCB {
		var subPtr uintptr
		var sub d3d11SubresourceData
		if len(cbShadow) > 0 {
			sub.pSysMem = uintptr(unsafe.Pointer(&cbShadow[0]))
			subPtr = uintptr(unsafe.Pointer(&sub))
		}
		if hr := g.d3d.call(d3dCreateBuffer, uintptr(unsafe.Pointer(&cbDesc)), subPtr, uintptr(unsafe.Pointer(&h.cb))); failed(hr) {
			return nil, uint32(hr), hresultError("d3d11: CreateBuffer constant", hr)
		}
	}
	if mainDesc.bindFlags != d3d11BindConstantBuffer {
		var subPtr uintptr
		var sub d3d11SubresourceData
		var padded []byte
		if len(initData) > 0 {
			if uint32(len(initData)) >= mainDesc.byteWidth {
				sub.pSysMem = uintptr(unsafe.Pointer(&initData[0]))
			} else {
				padded = make([]byte, mainDesc.byteWidth)
				copy(padded, initData)
				sub.pSysMem = uintptr(unsafe.Pointer(&padded[0]))
			}
			subPtr = uintptr(unsafe.Pointer(&sub))
		}
		if hr := g.d3d.call(d3dCreateBuffer, uintptr(unsafe.Pointer(&mainDesc)), subPtr, uintptr(unsafe.Pointer(&h.buf))); failed(hr) {
			h.Release()
			return nil, uint32(hr), hresultError("d3d11: CreateBuffer", hr)
		}
		if mainDesc.bindFlags&d3d11BindShaderResource != 0 {
			srvDesc := d3dRawBufferSRV(mainDesc.byteWidth)
			if hr := g.d3d.call(d3dCreateShaderResourceView, h.buf.ptr(), uintptr(unsafe.Pointer(&srvDesc)), uintptr(unsafe.Pointer(&h.srv))); failed(hr) {
				h.Release()
				return nil, uint32(hr), hresultError("d3d11: CreateShaderResourceView buffer", hr)
			}
		}
		if mainDesc.bindFlags&d3d11BindUnorderedAccess != 0 {
			uavDesc := d3dRawBufferUAV(mainDesc.byteWidth)
			if hr := g.d3d.call(d3dCreateUnorderedAccessView, h.buf.ptr(), uintptr(unsafe.Pointer(&uavDesc)), uintptr(unsafe.Pointer(&h.uav))); failed(hr) {
				h.Release()
				return nil, uint32(hr), hresultError("d3d11: CreateUnorderedAccessView buffer", hr)
			}
			// D3D11 leaves newly created buffers without pInitialData undefined
			// (drivers may recycle non-zero heap slabs), so clear raw UAV buffers on GPU.
			if len(initData) == 0 && h.uav != nil {
				var ctx *comObject
				g.d3d.call(d3dGetImmediateContext, uintptr(unsafe.Pointer(&ctx)))
				if ctx != nil {
					var zeros [4]uint32
					ctx.call(ctxClearUnorderedAccessViewUint, h.uav.ptr(), uintptr(unsafe.Pointer(&zeros[0])))
					ctx.release()
				}
			}
		}
	}
	return h, 0, nil
}

func (n *d3d11NativeOps) WriteBuffer(buf *d3dTrackedBuffer, offset uint64, data []byte) (uint32, error) {
	_, ctx, err := n.getDevices()
	if err != nil {
		return 0, err
	}
	defer ctx.release()
	h, ok := buf.handle.(*d3d11BufferHandle)
	if !ok || h == nil {
		return 0, errors.New("d3d11: invalid buffer handle")
	}
	if h.cb != nil && len(buf.cbShadow) > 0 {
		// D3D11 constant buffers require full-buffer UpdateSubresource with pDstBox == NULL.
		ctx.call(ctxUpdateSubresource, h.cb.ptr(), 0, 0, uintptr(unsafe.Pointer(&buf.cbShadow[0])), 0, 0)
	}
	if h.buf != nil && len(data) > 0 && offset < uint64(buf.mainDesc.byteWidth) {
		n := uint32(min(uint64(len(data)), uint64(buf.mainDesc.byteWidth)-offset))
		if offset == 0 && n == buf.mainDesc.byteWidth {
			ctx.call(ctxUpdateSubresource, h.buf.ptr(), 0, 0, uintptr(unsafe.Pointer(&data[0])), 0, 0)
		} else {
			box := d3d11Box{
				left:   uint32(offset),
				right:  uint32(offset) + n,
				top:    0,
				bottom: 1,
				front:  0,
				back:   1,
			}
			ctx.call(ctxUpdateSubresource, h.buf.ptr(), 0, uintptr(unsafe.Pointer(&box)), uintptr(unsafe.Pointer(&data[0])), 0, 0)
		}
	}
	return 0, nil
}

func (n *d3d11NativeOps) CreateTexture(desc driver.GPUTextureDesc, td d3d11Texture2DDesc, srv d3d11SRVDesc, rtv d3d11RTVDesc, dsv d3d11DSVDesc) (d3dReleaser, uint32, error) {
	g, err := n.devices()
	if err != nil {
		return nil, 0, err
	}
	h := &d3d11TextureHandle{}
	if desc.Dimension == driver.GPUDim3D {
		td3, srv3, rtv3 := d3dTexture3DDescriptor(desc)
		if hr := g.d3d.call(d3dCreateTexture3D, uintptr(unsafe.Pointer(&td3)), 0, uintptr(unsafe.Pointer(&h.tex))); failed(hr) {
			return nil, uint32(hr), hresultError("d3d11: CreateTexture3D", hr)
		}
		if srv3.format != dxgiFmtUnknown && td3.bindFlags&d3d11BindShaderResource != 0 {
			if hr := g.d3d.call(d3dCreateShaderResourceView, h.tex.ptr(), uintptr(unsafe.Pointer(&srv3)), uintptr(unsafe.Pointer(&h.srv))); failed(hr) {
				h.Release()
				return nil, uint32(hr), hresultError("d3d11: CreateShaderResourceView 3D", hr)
			}
		}
		if rtv3.format != dxgiFmtUnknown && td3.bindFlags&d3d11BindRenderTarget != 0 {
			if hr := g.d3d.call(d3dCreateRenderTargetView, h.tex.ptr(), uintptr(unsafe.Pointer(&rtv3)), uintptr(unsafe.Pointer(&h.rtv))); failed(hr) {
				h.Release()
				return nil, uint32(hr), hresultError("d3d11: CreateRenderTargetView 3D", hr)
			}
		}
		if uav3 := d3dTexture3DUAVDescriptor(desc); uav3.format != dxgiFmtUnknown && td3.bindFlags&d3d11BindUnorderedAccess != 0 {
			if hr := g.d3d.call(d3dCreateUnorderedAccessView, h.tex.ptr(), uintptr(unsafe.Pointer(&uav3)), uintptr(unsafe.Pointer(&h.uav))); failed(hr) {
				h.Release()
				return nil, uint32(hr), hresultError("d3d11: CreateUnorderedAccessView 3D", hr)
			}
		}
		return h, 0, nil
	}
	if hr := g.d3d.call(d3dCreateTexture2D, uintptr(unsafe.Pointer(&td)), 0, uintptr(unsafe.Pointer(&h.tex))); failed(hr) {
		return nil, uint32(hr), hresultError("d3d11: CreateTexture2D", hr)
	}
	if srv.format != dxgiFmtUnknown && td.bindFlags&d3d11BindShaderResource != 0 {
		if hr := g.d3d.call(d3dCreateShaderResourceView, h.tex.ptr(), uintptr(unsafe.Pointer(&srv)), uintptr(unsafe.Pointer(&h.srv))); failed(hr) {
			h.Release()
			return nil, uint32(hr), hresultError("d3d11: CreateShaderResourceView", hr)
		}
	}
	if rtv.format != dxgiFmtUnknown && td.bindFlags&d3d11BindRenderTarget != 0 {
		if hr := g.d3d.call(d3dCreateRenderTargetView, h.tex.ptr(), uintptr(unsafe.Pointer(&rtv)), uintptr(unsafe.Pointer(&h.rtv))); failed(hr) {
			h.Release()
			return nil, uint32(hr), hresultError("d3d11: CreateRenderTargetView", hr)
		}
	}
	if dsv.format != dxgiFmtUnknown && td.bindFlags&d3d11BindDepthStencil != 0 {
		if hr := g.d3d.call(d3dCreateDepthStencilView, h.tex.ptr(), uintptr(unsafe.Pointer(&dsv)), uintptr(unsafe.Pointer(&h.dsv))); failed(hr) {
			h.Release()
			return nil, uint32(hr), hresultError("d3d11: CreateDepthStencilView", hr)
		}
	}
	if uav := d3dTexture2DUAVDescriptor(desc, td); uav.format != dxgiFmtUnknown && td.bindFlags&d3d11BindUnorderedAccess != 0 {
		if hr := g.d3d.call(d3dCreateUnorderedAccessView, h.tex.ptr(), uintptr(unsafe.Pointer(&uav)), uintptr(unsafe.Pointer(&h.uav))); failed(hr) {
			h.Release()
			return nil, uint32(hr), hresultError("d3d11: CreateUnorderedAccessView texture", hr)
		}
	}
	return h, 0, nil
}

func (n *d3d11NativeOps) WriteTexture(tex *d3dTrackedTexture, dst driver.GPUTextureCopy, data []byte, layout driver.GPUDataLayout) (uint32, error) {
	_, ctx, err := n.getDevices()
	if err != nil {
		return 0, err
	}
	defer ctx.release()
	h, ok := tex.handle.(*d3d11TextureHandle)
	if !ok || h == nil || h.tex == nil {
		return 0, errors.New("d3d11: invalid texture handle")
	}
	if tex.desc.Format.IsCompressed() {
		if layout.Offset >= uint64(len(data)) || dst.MipLevel >= tex.texDesc.mipLevels || dst.ArrayLayer >= tex.texDesc.arraySize {
			return 0, nil
		}
		bw, bh := tex.desc.Format.BlockSize()
		bpb := tex.desc.Format.BytesPerBlock()
		if bw == 0 || bh == 0 || bpb == 0 {
			return 0, errors.New("d3d11: unsupported compressed texture format")
		}
		src := data[layout.Offset:]
		mipW := max(tex.texDesc.width>>dst.MipLevel, 1)
		mipH := max(tex.texDesc.height>>dst.MipLevel, 1)
		if dst.OriginX >= mipW || dst.OriginY >= mipH {
			return 0, nil
		}
		writeW := mipW - dst.OriginX
		writeH := mipH - dst.OriginY
		if layout.RowsPerImage > 0 && layout.RowsPerImage*bh < writeH {
			writeH = layout.RowsPerImage * bh
		}
		blocksX := (writeW + bw - 1) / bw
		rowPitch := layout.BytesPerRow
		if rowPitch == 0 {
			rowPitch = blocksX * bpb
		} else if rowPitch < blocksX*bpb {
			blocksX = rowPitch / bpb
			writeW = min(blocksX*bw, writeW)
		}
		minRow := blocksX * bpb
		if blocksX == 0 || uint64(len(src)) < uint64(minRow) {
			return 0, nil
		}
		maxBlocksY := (writeH + bh - 1) / bh
		availBlocksY := min(uint32((uint64(len(src))-uint64(minRow))/uint64(rowPitch))+1, maxBlocksY)
		if availBlocksY == 0 {
			return 0, nil
		}
		writeH = min(availBlocksY*bh, writeH)
		sub := d3dCalcSubresource(dst.MipLevel, dst.ArrayLayer, tex.texDesc.mipLevels)
		var boxPtr uintptr
		var box d3d11Box
		if dst.OriginX != 0 || dst.OriginY != 0 || writeW != mipW || writeH != mipH {
			// D3D11 requires BC subresource box coordinates to be multiples of 4 (or rounded up to block size).
			box = d3d11Box{
				left:   dst.OriginX,
				top:    dst.OriginY,
				front:  0,
				right:  dst.OriginX + blocksX*bw,
				bottom: dst.OriginY + availBlocksY*bh,
				back:   1,
			}
			boxPtr = uintptr(unsafe.Pointer(&box))
		}
		ctx.call(ctxUpdateSubresource, h.tex.ptr(), uintptr(sub), boxPtr, uintptr(unsafe.Pointer(&src[0])), uintptr(rowPitch), 0)
		return 0, nil
	}
	bpp := tex.desc.Format.BytesPerPixel()
	if bpp == 0 {
		return 0, errors.New("d3d11: WriteTexture requires a color texture format")
	}
	if layout.Offset >= uint64(len(data)) {
		return 0, nil
	}
	if dst.MipLevel >= tex.texDesc.mipLevels || dst.ArrayLayer >= tex.texDesc.arraySize {
		return 0, nil
	}
	src := data[layout.Offset:]
	mipW := max(tex.texDesc.width>>dst.MipLevel, 1)
	mipH := max(tex.texDesc.height>>dst.MipLevel, 1)
	if dst.OriginX >= mipW || dst.OriginY >= mipH {
		return 0, nil
	}
	rowPitch := layout.BytesPerRow
	if rowPitch == 0 {
		rowPitch = mipW * bpp
	}
	if rowPitch < bpp {
		return 0, nil
	}
	writeW := min(rowPitch/bpp, mipW-dst.OriginX)
	writeH := layout.RowsPerImage
	if writeH == 0 {
		writeH = uint32(len(src)) / rowPitch
	}
	if writeH == 0 {
		writeH = mipH - dst.OriginY
	}
	if dst.OriginY+writeH > mipH {
		writeH = mipH - dst.OriginY
	}
	// Clamp writeH to rows fully backed by src so UpdateSubresource never over-reads.
	rowBytes := uint64(writeW) * uint64(bpp)
	for writeH > 0 {
		need := uint64(writeH-1)*uint64(rowPitch) + rowBytes
		if need <= uint64(len(src)) {
			break
		}
		writeH--
	}
	if writeW == 0 || writeH == 0 {
		return 0, nil
	}
	if tex.desc.Dimension == driver.GPUDim3D {
		_, _, mipD := driver.GPUMipSize3D(tex.desc.Width, tex.desc.Height, max(tex.desc.Depth, 1), dst.MipLevel)
		if dst.OriginZ >= mipD {
			return 0, nil
		}
		sliceRows := layout.RowsPerImage
		if sliceRows == 0 {
			sliceRows = writeH
		}
		depthPitch := rowPitch * max(sliceRows, 1)
		minSlice := uint64(writeH-1)*uint64(rowPitch) + rowBytes
		if uint64(len(src)) < minSlice || depthPitch == 0 {
			return 0, nil
		}
		writeD := min(mipD-dst.OriginZ, uint32((uint64(len(src))-minSlice)/uint64(depthPitch))+1)
		if writeD == 0 {
			return 0, nil
		}
		var boxPtr uintptr
		var box d3d11Box
		if dst.OriginX != 0 || dst.OriginY != 0 || dst.OriginZ != 0 || writeW != mipW || writeH != mipH || writeD != mipD {
			box = d3d11Box{
				left:   dst.OriginX,
				top:    dst.OriginY,
				front:  dst.OriginZ,
				right:  dst.OriginX + writeW,
				bottom: dst.OriginY + writeH,
				back:   dst.OriginZ + writeD,
			}
			boxPtr = uintptr(unsafe.Pointer(&box))
		}
		ctx.call(ctxUpdateSubresource, h.tex.ptr(), uintptr(dst.MipLevel), boxPtr, uintptr(unsafe.Pointer(&src[0])), uintptr(rowPitch), uintptr(depthPitch))
		return 0, nil
	}
	sub := d3dCalcSubresource(dst.MipLevel, dst.ArrayLayer, tex.texDesc.mipLevels)
	var boxPtr uintptr
	var box d3d11Box
	if dst.OriginX != 0 || dst.OriginY != 0 || writeW != mipW || writeH != mipH {
		box = d3d11Box{
			left:   dst.OriginX,
			top:    dst.OriginY,
			front:  0,
			right:  dst.OriginX + writeW,
			bottom: dst.OriginY + writeH,
			back:   1,
		}
		boxPtr = uintptr(unsafe.Pointer(&box))
	}
	ctx.call(ctxUpdateSubresource, h.tex.ptr(), uintptr(sub), boxPtr, uintptr(unsafe.Pointer(&src[0])), uintptr(rowPitch), 0)
	return 0, nil
}

func (n *d3d11NativeOps) CreateSampler(desc d3d11SamplerDesc) (d3dReleaser, uint32, error) {
	g, err := n.devices()
	if err != nil {
		return nil, 0, err
	}
	h := &d3d11SamplerHandle{}
	if hr := g.d3d.call(d3dCreateSamplerState, uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&h.state))); failed(hr) {
		return nil, uint32(hr), hresultError("d3d11: CreateSamplerState", hr)
	}
	return h, 0, nil
}

func (n *d3d11NativeOps) CreatePipeline(
	desc *driver.GPUPipelineDesc,
	compiled d3dCompiledHLSL,
	elements []d3dInputElementSpec,
	rs d3d11RasterizerDesc,
	dss d3d11DepthStencilDesc,
	bs d3d11BlendDesc,
) (d3dReleaser, driver.GPUErrorCode, uint32, error) {
	g, err := n.devices()
	if err != nil {
		return nil, driver.GPUErrorFailed, 0, err
	}
	var (
		blobCache driver.GPUPipelineBlobCache
		flags     = d3dCompileFlagsDefault
	)
	if desc != nil {
		blobCache = desc.BlobCache
		flags = d3dCompileFlags(desc.PreciseMath)
	}
	var (
		vsBC, psBC     []byte
		vsDiag, psDiag string
	)
	if compiled.PixelSource != "" {
		// Compile vertex and pixel HLSL stages concurrently on worker threads; D3DCompile is pure CPU and thread-safe, while D3D11 device calls stay on this goroutine.
		psDone := make(chan struct{})
		go func() {
			psBC, psDiag = compileHLSLDetailedCached(compiled.PixelSource, compiled.PixelEntry, "ps_5_0", flags, blobCache)
			close(psDone)
		}()
		vsBC, vsDiag = compileHLSLDetailedCached(compiled.VertexSource, compiled.VertexEntry, "vs_5_0", flags, blobCache)
		<-psDone
	} else {
		vsBC, vsDiag = compileHLSLDetailedCached(compiled.VertexSource, compiled.VertexEntry, "vs_5_0", flags, blobCache)
	}
	if vsDiag != "" {
		return nil, driver.GPUErrorShaderCompile, 0, fmt.Errorf("d3d11: vertex HLSL compile: %s", vsDiag)
	}
	if psDiag != "" {
		return nil, driver.GPUErrorShaderCompile, 0, fmt.Errorf("d3d11: pixel HLSL compile: %s", psDiag)
	}

	h := &d3d11PipelineHandle{}
	if hr := g.d3d.call(d3dCreateVertexShader, uintptr(unsafe.Pointer(&vsBC[0])), uintptr(len(vsBC)), 0, uintptr(unsafe.Pointer(&h.vs))); failed(hr) {
		return nil, driver.GPUErrorFailed, uint32(hr), hresultError("d3d11: CreateVertexShader", hr)
	}
	if len(psBC) > 0 {
		if hr := g.d3d.call(d3dCreatePixelShader, uintptr(unsafe.Pointer(&psBC[0])), uintptr(len(psBC)), 0, uintptr(unsafe.Pointer(&h.ps))); failed(hr) {
			h.Release()
			return nil, driver.GPUErrorFailed, uint32(hr), hresultError("d3d11: CreatePixelShader", hr)
		}
	}
	if len(elements) > 0 {
		nativeElems := make([]d3d11InputElementDesc, len(elements))
		for i, e := range elements {
			nativeElems[i] = d3d11InputElementDesc{
				semanticName:         &d3dTexcoordSemantic[0],
				semanticIndex:        e.semanticIndex,
				format:               e.format,
				inputSlot:            e.inputSlot,
				alignedByteOffset:    e.alignedByteOffset,
				inputSlotClass:       e.inputSlotClass,
				instanceDataStepRate: e.instanceDataStepRate,
			}
		}
		if hr := g.d3d.call(
			d3dCreateInputLayout,
			uintptr(unsafe.Pointer(&nativeElems[0])),
			uintptr(len(nativeElems)),
			uintptr(unsafe.Pointer(&vsBC[0])),
			uintptr(len(vsBC)),
			uintptr(unsafe.Pointer(&h.inputLayout)),
		); failed(hr) {
			h.Release()
			return nil, driver.GPUErrorInvalidDescriptor, uint32(hr), hresultError("d3d11: CreateInputLayout", hr)
		}
	}
	if hr := g.d3d.call(d3dCreateRasterizerState, uintptr(unsafe.Pointer(&rs)), uintptr(unsafe.Pointer(&h.rs))); failed(hr) {
		h.Release()
		return nil, driver.GPUErrorFailed, uint32(hr), hresultError("d3d11: CreateRasterizerState", hr)
	}
	if hr := g.d3d.call(d3dCreateDepthStencilState, uintptr(unsafe.Pointer(&dss)), uintptr(unsafe.Pointer(&h.dss))); failed(hr) {
		h.Release()
		return nil, driver.GPUErrorFailed, uint32(hr), hresultError("d3d11: CreateDepthStencilState", hr)
	}
	if hr := g.d3d.call(d3dCreateBlendState, uintptr(unsafe.Pointer(&bs)), uintptr(unsafe.Pointer(&h.bs))); failed(hr) {
		h.Release()
		return nil, driver.GPUErrorFailed, uint32(hr), hresultError("d3d11: CreateBlendState", hr)
	}
	return h, driver.GPUErrorNone, 0, nil
}

func (n *d3d11NativeOps) ExecuteCopy(cp driver.GPUCopyOp, lookup *d3dPassLookup) (uint32, error) {
	g, ctx, err := n.getDevices()
	if err != nil {
		return 0, err
	}
	defer ctx.release()

	switch cp.Kind {
	case driver.GPUCopyBufferToBuffer:
		sb := lookup.buffers[cp.SrcID]
		db := lookup.buffers[cp.DstID]
		if sb == nil || db == nil || cp.Size == 0 {
			return 0, nil
		}
		sh, _ := sb.handle.(*d3d11BufferHandle)
		dh, _ := db.handle.(*d3d11BufferHandle)
		if sh == nil || dh == nil {
			return 0, nil
		}
		if dh.buf != nil && cp.DstOffset+cp.Size <= uint64(db.mainDesc.byteWidth) {
			if sh.buf != nil && cp.SrcOffset+cp.Size <= uint64(sb.mainDesc.byteWidth) {
				box := d3d11Box{
					left:   uint32(cp.SrcOffset),
					right:  uint32(cp.SrcOffset + cp.Size),
					top:    0,
					bottom: 1,
					front:  0,
					back:   1,
				}
				ctx.call(ctxCopySubresourceRegion, dh.buf.ptr(), 0, uintptr(cp.DstOffset), 0, 0, sh.buf.ptr(), 0, uintptr(unsafe.Pointer(&box)))
			} else if len(sb.cbShadow) > 0 && cp.SrcOffset+cp.Size <= uint64(len(sb.cbShadow)) {
				// D3D11 forbids CopySubresourceRegion from a constant buffer; upload from its CPU shadow instead.
				dbox := d3d11Box{
					left:   uint32(cp.DstOffset),
					right:  uint32(cp.DstOffset + cp.Size),
					top:    0,
					bottom: 1,
					front:  0,
					back:   1,
				}
				ctx.call(ctxUpdateSubresource, dh.buf.ptr(), 0, uintptr(unsafe.Pointer(&dbox)), uintptr(unsafe.Pointer(&sb.cbShadow[cp.SrcOffset])), 0, 0)
			}
		}
		if dh.cb != nil && cp.DstOffset+cp.Size <= uint64(len(db.cbShadow)) {
			// Mirror into shadow constant buffer from CPU shadow or GPU buffer.
			if len(sb.cbShadow) > 0 && cp.SrcOffset+cp.Size <= uint64(len(sb.cbShadow)) {
				copy(db.cbShadow[cp.DstOffset:cp.DstOffset+cp.Size], sb.cbShadow[cp.SrcOffset:cp.SrcOffset+cp.Size])
				ctx.call(ctxUpdateSubresource, dh.cb.ptr(), 0, 0, uintptr(unsafe.Pointer(&db.cbShadow[0])), 0, 0)
			} else if sh.buf != nil && cp.SrcOffset+cp.Size <= uint64(sb.mainDesc.byteWidth) {
				raw, hr, rErr := d3dReadBufferRegion(g.d3d, ctx, sh.buf, cp.SrcOffset, cp.Size)
				if rErr != nil {
					return hr, rErr
				}
				copy(db.cbShadow[cp.DstOffset:cp.DstOffset+cp.Size], raw)
				ctx.call(ctxUpdateSubresource, dh.cb.ptr(), 0, 0, uintptr(unsafe.Pointer(&db.cbShadow[0])), 0, 0)
			}
		}

	case driver.GPUCopyTextureToTexture:
		st := lookup.textures[cp.SrcID]
		dt := lookup.textures[cp.DstID]
		if st == nil || dt == nil {
			return 0, nil
		}
		sh, _ := st.handle.(*d3d11TextureHandle)
		dh, _ := dt.handle.(*d3d11TextureHandle)
		if sh == nil || dh == nil || sh.tex == nil || dh.tex == nil {
			return 0, nil
		}
		layers := max(cp.Layers, 1)
		if st.desc.Dimension == driver.GPUDim3D && dt.desc.Dimension == driver.GPUDim3D {
			box := d3d11Box{
				left:   cp.SrcTex.OriginX,
				top:    cp.SrcTex.OriginY,
				front:  cp.SrcTex.OriginZ,
				right:  cp.SrcTex.OriginX + cp.Width,
				bottom: cp.SrcTex.OriginY + cp.Height,
				back:   cp.SrcTex.OriginZ + layers,
			}
			ctx.call(ctxCopySubresourceRegion, dh.tex.ptr(), uintptr(cp.DstTex.MipLevel), uintptr(cp.DstTex.OriginX), uintptr(cp.DstTex.OriginY), uintptr(cp.DstTex.OriginZ),
				sh.tex.ptr(), uintptr(cp.SrcTex.MipLevel), uintptr(unsafe.Pointer(&box)))
			return 0, nil
		}
		for l := range layers {
			srcSub, srcZ := d3dCopyImage(st.desc.Dimension, cp.SrcTex, l, st.texDesc.mipLevels)
			dstSub, dstZ := d3dCopyImage(dt.desc.Dimension, cp.DstTex, l, dt.texDesc.mipLevels)
			if st.desc.Format.IsDepthStencil() || st.desc.SampleCount > 1 {
				// Direct3D 11 copies depth and multisampled textures whole, and nothing when given a box.
				ctx.call(ctxCopySubresourceRegion, dh.tex.ptr(), uintptr(dstSub), uintptr(cp.DstTex.OriginX), uintptr(cp.DstTex.OriginY), uintptr(dstZ),
					sh.tex.ptr(), uintptr(srcSub), 0)
				continue
			}
			box := d3d11Box{
				left:   cp.SrcTex.OriginX,
				top:    cp.SrcTex.OriginY,
				front:  srcZ,
				right:  cp.SrcTex.OriginX + cp.Width,
				bottom: cp.SrcTex.OriginY + cp.Height,
				back:   srcZ + 1,
			}
			ctx.call(ctxCopySubresourceRegion, dh.tex.ptr(), uintptr(dstSub), uintptr(cp.DstTex.OriginX), uintptr(cp.DstTex.OriginY), uintptr(dstZ),
				sh.tex.ptr(), uintptr(srcSub), uintptr(unsafe.Pointer(&box)))
		}

	case driver.GPUCopyBufferToTexture:
		sb := lookup.buffers[cp.SrcID]
		dt := lookup.textures[cp.DstID]
		if sb == nil || dt == nil || cp.Width == 0 || cp.Height == 0 {
			return 0, nil
		}
		sh, _ := sb.handle.(*d3d11BufferHandle)
		dh, _ := dt.handle.(*d3d11TextureHandle)
		if sh == nil || dh == nil || dh.tex == nil {
			return 0, nil
		}
		var rowPitch, rowsPerImage uint32
		if dt.desc.Format.IsCompressed() {
			bw, bh := dt.desc.Format.BlockSize()
			bpb := dt.desc.Format.BytesPerBlock()
			if bw == 0 || bh == 0 || bpb == 0 {
				return 0, nil
			}
			blocksX := (cp.Width + bw - 1) / bw
			blocksY := (cp.Height + bh - 1) / bh
			rowPitch = cp.SrcLayout.BytesPerRow
			if rowPitch == 0 {
				rowPitch = blocksX * bpb
			}
			rowsPerImage = cp.SrcLayout.RowsPerImage
			if rowsPerImage == 0 {
				rowsPerImage = blocksY
			}
		} else {
			bpp := dt.desc.Format.BytesPerPixel()
			if bpp == 0 {
				return 0, nil
			}
			rowPitch = cp.SrcLayout.BytesPerRow
			if rowPitch == 0 {
				rowPitch = cp.Width * bpp
			}
			rowsPerImage = cp.SrcLayout.RowsPerImage
			if rowsPerImage == 0 {
				rowsPerImage = cp.Height
			}
		}
		layers := max(cp.Layers, 1)
		sliceBytes := rowPitch * rowsPerImage
		copyBytes := sliceBytes * layers
		if copyBytes == 0 {
			return 0, nil
		}
		is3D := dt.desc.Dimension == driver.GPUDim3D
		dbox := d3d11Box{
			left:   cp.DstTex.OriginX,
			top:    cp.DstTex.OriginY,
			front:  0,
			right:  cp.DstTex.OriginX + cp.Width,
			bottom: cp.DstTex.OriginY + cp.Height,
			back:   1,
		}
		if is3D {
			dbox.front = cp.DstTex.OriginZ
			dbox.back = cp.DstTex.OriginZ + layers
		}
		var dboxPtr uintptr
		mipW := max(dt.desc.Width>>cp.DstTex.MipLevel, 1)
		mipH := max(dt.desc.Height>>cp.DstTex.MipLevel, 1)
		if is3D || cp.DstTex.OriginX != 0 || cp.DstTex.OriginY != 0 || cp.Width != mipW || cp.Height != mipH {
			if dt.desc.Format.IsCompressed() {
				bw, bh := dt.desc.Format.BlockSize()
				if bw > 1 {
					dbox.right = ((dbox.right + bw - 1) / bw) * bw
				}
				if bh > 1 {
					dbox.bottom = ((dbox.bottom + bh - 1) / bh) * bh
				}
			}
			dboxPtr = uintptr(unsafe.Pointer(&dbox))
		}
		upload := func(bytes []byte) {
			if is3D {
				ctx.call(ctxUpdateSubresource, dh.tex.ptr(), uintptr(cp.DstTex.MipLevel), dboxPtr,
					uintptr(unsafe.Pointer(&bytes[0])), uintptr(rowPitch), uintptr(sliceBytes))
				return
			}
			for l := range layers {
				dstSub := d3dCalcSubresource(cp.DstTex.MipLevel, cp.DstTex.ArrayLayer+l, dt.texDesc.mipLevels)
				ctx.call(ctxUpdateSubresource, dh.tex.ptr(), uintptr(dstSub), dboxPtr,
					uintptr(unsafe.Pointer(&bytes[l*sliceBytes])), uintptr(rowPitch), 0)
			}
		}
		// Uniform-only buffers cannot use CopySubresourceRegion; upload directly from cbShadow.
		if sh.buf == nil {
			if cp.SrcLayout.Offset >= uint64(len(sb.cbShadow)) {
				return 0, nil
			}
			bytes := sb.cbShadow[cp.SrcLayout.Offset:]
			if len(bytes) < int(copyBytes) {
				bytes = append(make([]byte, 0, copyBytes), bytes...)[:copyBytes]
			}
			upload(bytes)
			return 0, nil
		}
		if cp.SrcLayout.Offset >= uint64(sb.mainDesc.byteWidth) {
			return 0, nil
		}
		// The staging buffer holds whole images, though the source may end with the last row's last texel.
		stageDesc := d3d11BufferDesc{
			byteWidth:      copyBytes,
			usage:          d3d11UsageStaging,
			cpuAccessFlags: d3d11CPUAccessRead,
		}
		var stage *comObject
		if hr := g.d3d.call(d3dCreateBuffer, uintptr(unsafe.Pointer(&stageDesc)), 0, uintptr(unsafe.Pointer(&stage))); failed(hr) {
			return uint32(hr), hresultError("d3d11: CreateBuffer staging", hr)
		}
		defer stage.release()
		sbox := d3d11Box{
			left:   uint32(cp.SrcLayout.Offset),
			right:  min(uint32(cp.SrcLayout.Offset)+copyBytes, sb.mainDesc.byteWidth),
			top:    0,
			bottom: 1,
			front:  0,
			back:   1,
		}
		ctx.call(ctxCopySubresourceRegion, stage.ptr(), 0, 0, 0, 0, sh.buf.ptr(), 0, uintptr(unsafe.Pointer(&sbox)))
		var mapped d3d11MappedSubresource
		if hr := ctx.call(ctxMap, stage.ptr(), 0, uintptr(d3d11MapRead), 0, uintptr(unsafe.Pointer(&mapped))); failed(hr) {
			return uint32(hr), hresultError("d3d11: Map staging buffer", hr)
		}
		upload(unsafe.Slice(mapped.pData, copyBytes))
		ctx.call(ctxUnmap, stage.ptr(), 0)
	}
	return 0, nil
}

// d3dCopyImage is the subresource and slice of image l of a copy from c on, in a texture of mips levels.
func d3dCopyImage(dim driver.GPUTextureDimension, c driver.GPUTextureCopy, l, mips uint32) (sub, z uint32) {
	if dim == driver.GPUDim3D {
		return c.MipLevel, c.OriginZ + l
	}
	return d3dCalcSubresource(c.MipLevel, c.ArrayLayer+l, mips), 0
}

type d3d11BoundVB struct {
	id     driver.GPUID
	offset uint32
}

func (n *d3d11NativeOps) ExecutePass(pass driver.GPUPass, swapHandle d3dReleaser, swapW, swapH uint32, lookup *d3dPassLookup) (bool, uint32, error) {
	g, ctx, err := n.getDevices()
	if err != nil {
		return false, 0, err
	}
	defer ctx.release()

	swap, _ := swapHandle.(*d3d11SwapTargets)
	var rtvs [d3d11MaxSimultaneousRenderTgts]uintptr
	numRTVs := 0
	var rtW, rtH uint32
	drewSwap := false
	needSwapResolve := false

	type resolveItem struct {
		dst, src       *comObject
		dstSub, srcSub uint32
		format         uint32
	}
	var resolves []resolveItem

	for i, ca := range pass.ColorAttachments {
		if i >= d3d11MaxSimultaneousRenderTgts {
			break
		}
		var rtvPtr uintptr
		if ca.Texture == 0 {
			drewSwap = true
			if swap != nil {
				if swap.msaaRTV != nil {
					rtvPtr = swap.msaaRTV.ptr()
					needSwapResolve = true
				} else if swap.swapRTV != nil {
					rtvPtr = swap.swapRTV.ptr()
				}
			}
			if rtW == 0 {
				rtW, rtH = swapW, swapH
			}
		} else if tex := lookup.textures[ca.Texture]; tex != nil {
			if th, ok := tex.handle.(*d3d11TextureHandle); ok && th != nil {
				if rtv := th.rtvFor(g.d3d, tex.desc, ca.MipLevel, ca.ArrayLayer); rtv != nil {
					rtvPtr = rtv.ptr()
				}
				if rtW == 0 {
					rtW = max(tex.texDesc.width>>ca.MipLevel, 1)
					rtH = max(tex.texDesc.height>>ca.MipLevel, 1)
				}
				if ca.ResolveTarget != 0 {
					if rtex := lookup.textures[ca.ResolveTarget]; rtex != nil {
						if rth, ok := rtex.handle.(*d3d11TextureHandle); ok && rth != nil && rth.tex != nil && th.tex != nil {
							resolves = append(resolves, resolveItem{
								dst:    rth.tex,
								src:    th.tex,
								dstSub: d3dCalcSubresource(ca.MipLevel, ca.ArrayLayer, rtex.texDesc.mipLevels),
								srcSub: d3dCalcSubresource(ca.MipLevel, ca.ArrayLayer, tex.texDesc.mipLevels),
								format: rtex.texDesc.format,
							})
						}
					}
				}
			}
		}
		rtvs[i] = rtvPtr
		numRTVs = i + 1
		if rtvPtr != 0 && ca.LoadOp == driver.GPULoadClear {
			col := colorOf(ca.ClearColor)
			clearRGBA := [4]float32{col.r, col.g, col.b, col.a}
			ctx.call(ctxClearRenderTargetView, rtvPtr, uintptr(unsafe.Pointer(&clearRGBA[0])))
		}
	}

	var dsvPtr uintptr
	var depthFmt driver.GPUTextureFormat
	if ds := pass.DepthStencil; ds != nil {
		if ds.Texture == 0 {
			if swap != nil && swap.depthDSV != nil {
				dsvPtr = swap.depthDSV.ptr()
				depthFmt = swap.depthFmt
			}
			if rtW == 0 {
				rtW, rtH = swapW, swapH
			}
		} else if tex := lookup.textures[ds.Texture]; tex != nil {
			if th, ok := tex.handle.(*d3d11TextureHandle); ok && th != nil && th.dsv != nil {
				dsvPtr = th.dsv.ptr()
				depthFmt = tex.desc.Format
			}
			if rtW == 0 {
				rtW, rtH = tex.texDesc.width, tex.texDesc.height
			}
		}
		if dsvPtr != 0 {
			var clearFlags uint32
			if ds.DepthLoadOp == driver.GPULoadClear {
				clearFlags |= d3d11ClearDepth
			}
			if ds.StencilLoadOp == driver.GPULoadClear && depthFmt == driver.GPUFormatDepth24PlusStencil8 {
				clearFlags |= d3d11ClearStencil
			}
			if clearFlags != 0 {
				// ClearDepthStencilView(pDSV, ClearFlags, float Depth, uint8 Stencil).
				ctx.callF(ctxClearDepthStencilView, 0b0100, dsvPtr, uintptr(clearFlags), f32(ds.ClearDepth), uintptr(uint8(ds.ClearStencil)))
			}
		}
	}

	if rtW == 0 {
		rtW, rtH = swapW, swapH
	}
	if numRTVs > 0 {
		ctx.call(ctxOMSetRenderTargets, uintptr(numRTVs), uintptr(unsafe.Pointer(&rtvs[0])), dsvPtr)
	} else if dsvPtr != 0 {
		ctx.call(ctxOMSetRenderTargets, 0, 0, dsvPtr)
	}

	// Set default full-target viewport and scissor rect (ScissorEnable is always TRUE).
	vp := d3d11Viewport{x: 0, y: 0, w: float32(rtW), h: float32(rtH), minDepth: 0, maxDepth: 1}
	ctx.call(ctxRSSetViewports, 1, uintptr(unsafe.Pointer(&vp)))
	sc := d3d11Rect{left: 0, top: 0, right: int32(rtW), bottom: int32(rtH)}
	ctx.call(ctxRSSetScissorRects, 1, uintptr(unsafe.Pointer(&sc)))

	var (
		ctx1            *comObject
		activePipe      *d3dTrackedPipeline
		activePH        *d3d11PipelineHandle
		boundGroups     [8]*d3dTrackedBindGroup
		boundDynOffsets [8][]uint32
		boundVBs        [8]d3d11BoundVB
		vbDirty         bool
		bgDirty         bool
		stencilRef      uint32
		blendFactor     = [4]float32{0, 0, 0, 0}
		maxVSSRV        uint32
		maxPSSRV        uint32
		maxVB           uint32
		boundIB         bool
		uavStart        int // the bound UAVs' first slot, and how many they span
		uavCount        int
		writtenDualCBs  []*d3dTrackedBuffer

		// drawBase is the constant buffer of shaderir.DrawBaseGroup, made for the pass's first draw that reads it. drawBaseReg is where activePipe reads it, -1 when it does not, and drawBaseWords is what it holds, unknown unless drawBaseKnown.
		drawBase      *comObject
		drawBaseReg   = -1
		drawBaseBound bool
		drawBaseWords [4]uint32
		drawBaseKnown bool
		drawBaseHR    uint32
		drawBaseErr   error
	)
	defer func() {
		releaseAll(&drawBase, &ctx1)
	}()

	// bindDrawBase readies drawBase for activePipe, and reports whether it did.
	bindDrawBase := func() bool {
		if drawBase == nil {
			desc := d3d11BufferDesc{byteWidth: 16, usage: d3d11UsageDefault, bindFlags: d3d11BindConstantBuffer}
			if hr := g.d3d.call(d3dCreateBuffer, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&drawBase))); failed(hr) {
				drawBaseHR, drawBaseErr = uint32(hr), hresultError("d3d11: CreateBuffer __NSGoDrawBase", hr)
				return false
			}
		}
		if !drawBaseBound {
			ptr := drawBase.ptr()
			ctx.call(ctxVSSetConstantBuffers, uintptr(drawBaseReg), 1, uintptr(unsafe.Pointer(&ptr)))
			drawBaseBound = true
		}
		return true
	}
	// setDrawBase hands the vertex shader a direct draw's base vertex and first instance, if it reads them, and reports whether the draw can go ahead.
	setDrawBase := func(vertex, instance uint32) bool {
		if drawBaseReg < 0 {
			return true
		}
		if !bindDrawBase() {
			return false
		}
		if words := [4]uint32{2: vertex, 3: instance}; !drawBaseKnown || words != drawBaseWords {
			drawBaseWords, drawBaseKnown = words, true
			ctx.call(ctxUpdateSubresource, drawBase.ptr(), 0, 0, uintptr(unsafe.Pointer(&drawBaseWords[0])), 0, 0)
		}
		return true
	}
	// copyDrawBase is setDrawBase for an indirect draw, whose arguments' last 16 bytes start at offset in args and are laid out as drawBase is.
	copyDrawBase := func(args *comObject, offset uint32) bool {
		if drawBaseReg < 0 {
			return true
		}
		if !bindDrawBase() {
			return false
		}
		drawBaseKnown = false
		box := d3d11Box{left: offset, right: offset + 16, bottom: 1, back: 1}
		ctx.call(ctxCopySubresourceRegion, drawBase.ptr(), 0, 0, 0, 0, args.ptr(), 0, uintptr(unsafe.Pointer(&box)))
		return true
	}

	// setUAVs binds uavs, whose first is slot uavStart's, to the output merger beside the pass's render targets, for every graphics stage.
	setUAVs := func(uavs []uintptr) {
		ctx.call(ctxOMSetRenderTargetsAndUAVs, d3d11KeepRenderTargets, 0, 0, uintptr(uavStart), uintptr(len(uavs)), uintptr(unsafe.Pointer(&uavs[0])), 0)
		uavCount = len(uavs)
	}
	unbindUAVs := func() {
		if uavCount > 0 {
			setUAVs(make([]uintptr, uavCount))
			uavCount = 0
		}
	}

	syncDrawState := func() bool {
		if activePipe == nil || activePH == nil {
			return false
		}
		if vbDirty {
			vbDirty = false
			for slot, stride := range activePipe.vbStrides {
				if slot >= len(boundVBs) {
					break
				}
				vb := boundVBs[slot]
				if vb.id == 0 {
					continue
				}
				tb := lookup.buffers[vb.id]
				if tb == nil {
					continue
				}
				bh, _ := tb.handle.(*d3d11BufferHandle)
				if bh == nil || bh.buf == nil {
					continue
				}
				ptr := bh.buf.ptr()
				st := stride
				off := vb.offset
				ctx.call(ctxIASetVertexBuffers, uintptr(slot), 1,
					uintptr(unsafe.Pointer(&ptr)),
					uintptr(unsafe.Pointer(&st)),
					uintptr(unsafe.Pointer(&off)))
				maxVB = max(maxVB, uint32(slot+1))
			}
		}
		if bgDirty {
			bgDirty = false
			// Direct3D 11 leaves an SRV unbound while a UAV of the same subresource is bound, so the previous draw's UAVs go first.
			unbindUAVs()
			for _, rb := range activePipe.vsRegs {
				e, offset, ok := d3dResolveBindingWithOffset(rb, boundGroups, boundDynOffsets)
				if !ok {
					continue
				}
				switch rb.Kind {
				case shaderir.BindingUniformBuffer:
					if tb := lookup.buffers[e.Buffer]; tb != nil {
						if bh, _ := tb.handle.(*d3d11BufferHandle); bh != nil && bh.cb != nil {
							d3dSetConstantBuffer(ctx, &ctx1, ctxVSSetConstantBuffers, ctx1VSSetConstantBuffers1, rb.Register, bh.cb, tb.cbDesc.byteWidth, offset, e.Size)
						}
					}
				case shaderir.BindingTexture:
					if tt := lookup.textures[e.Texture]; tt != nil {
						if th, _ := tt.handle.(*d3d11TextureHandle); th != nil {
							srv := th.sampledSRV(g.d3d, tt.srvDesc, d3dStorageMipFloor(activePipe.uavRegs, boundGroups, e.Texture))
							if srv == nil {
								continue
							}
							ptr := srv.ptr()
							ctx.call(ctxVSSetShaderResources, uintptr(rb.Register), 1, uintptr(unsafe.Pointer(&ptr)))
							maxVSSRV = max(maxVSSRV, rb.Register+1)
						}
					}
				case shaderir.BindingStorageBufferRead:
					if tb := lookup.buffers[e.Buffer]; tb != nil {
						if bh, _ := tb.handle.(*d3d11BufferHandle); bh != nil {
							if srv := bh.srvForRange(g.d3d, tb.mainDesc.byteWidth, offset, e.Size); srv != nil {
								ptr := srv.ptr()
								ctx.call(ctxVSSetShaderResources, uintptr(rb.Register), 1, uintptr(unsafe.Pointer(&ptr)))
								maxVSSRV = max(maxVSSRV, rb.Register+1)
							}
						}
					}
				case shaderir.BindingSampler:
					if ts := lookup.samplers[e.Sampler]; ts != nil {
						if sh, _ := ts.handle.(*d3d11SamplerHandle); sh != nil && sh.state != nil {
							ptr := sh.state.ptr()
							ctx.call(ctxVSSetSamplers, uintptr(rb.Register), 1, uintptr(unsafe.Pointer(&ptr)))
						}
					}
				}
			}
			for _, rb := range activePipe.psRegs {
				e, offset, ok := d3dResolveBindingWithOffset(rb, boundGroups, boundDynOffsets)
				if !ok {
					continue
				}
				switch rb.Kind {
				case shaderir.BindingUniformBuffer:
					if tb := lookup.buffers[e.Buffer]; tb != nil {
						if bh, _ := tb.handle.(*d3d11BufferHandle); bh != nil && bh.cb != nil {
							d3dSetConstantBuffer(ctx, &ctx1, ctxPSSetConstantBuffers, ctx1PSSetConstantBuffers1, rb.Register, bh.cb, tb.cbDesc.byteWidth, offset, e.Size)
						}
					}
				case shaderir.BindingTexture:
					if tt := lookup.textures[e.Texture]; tt != nil {
						if th, _ := tt.handle.(*d3d11TextureHandle); th != nil {
							srv := th.sampledSRV(g.d3d, tt.srvDesc, d3dStorageMipFloor(activePipe.uavRegs, boundGroups, e.Texture))
							if srv == nil {
								continue
							}
							ptr := srv.ptr()
							ctx.call(ctxPSSetShaderResources, uintptr(rb.Register), 1, uintptr(unsafe.Pointer(&ptr)))
							maxPSSRV = max(maxPSSRV, rb.Register+1)
						}
					}
				case shaderir.BindingStorageBufferRead:
					if tb := lookup.buffers[e.Buffer]; tb != nil {
						if bh, _ := tb.handle.(*d3d11BufferHandle); bh != nil {
							if srv := bh.srvForRange(g.d3d, tb.mainDesc.byteWidth, offset, e.Size); srv != nil {
								ptr := srv.ptr()
								ctx.call(ctxPSSetShaderResources, uintptr(rb.Register), 1, uintptr(unsafe.Pointer(&ptr)))
								maxPSSRV = max(maxPSSRV, rb.Register+1)
							}
						}
					}
				case shaderir.BindingSampler:
					if ts := lookup.samplers[e.Sampler]; ts != nil {
						if sh, _ := ts.handle.(*d3d11SamplerHandle); sh != nil && sh.state != nil {
							ptr := sh.state.ptr()
							ctx.call(ctxPSSetSamplers, uintptr(rb.Register), 1, uintptr(unsafe.Pointer(&ptr)))
						}
					}
				}
			}
			// One call binds every UAV, as each replaces those bound before.
			var uavs [d3d11_1UAVSlots]uintptr
			first, end := len(uavs), 0
			for _, rb := range activePipe.uavRegs {
				e, offset, ok := d3dResolveBindingWithOffset(rb, boundGroups, boundDynOffsets)
				if !ok || int(rb.Register) >= len(uavs) {
					continue
				}
				var uav *comObject
				if rb.Kind == shaderir.BindingStorageTexture {
					if tt := lookup.textures[e.Texture]; tt != nil {
						th, _ := tt.handle.(*d3d11TextureHandle)
						uav = th.storageUAV(g.d3d, tt.uavDesc, e.MipLevel, e.ArrayLayer)
					}
				} else if tb := lookup.buffers[e.Buffer]; tb != nil {
					bh, _ := tb.handle.(*d3d11BufferHandle)
					if uav = bh.uavForRange(g.d3d, tb.mainDesc.byteWidth, offset, e.Size); uav != nil && bh.cb != nil && len(tb.cbShadow) > 0 && !slices.Contains(writtenDualCBs, tb) {
						writtenDualCBs = append(writtenDualCBs, tb)
					}
				}
				if uav != nil {
					uavs[rb.Register] = uav.ptr()
					first, end = min(first, int(rb.Register)), max(end, int(rb.Register)+1)
				}
			}
			if first < end {
				uavStart = first
				setUAVs(uavs[first:end])
			}
		}
		return true
	}

	for _, cmd := range pass.Commands {
		switch cmd.Kind {
		case driver.GPUCmdSetViewport:
			vp := d3d11Viewport{x: cmd.F0, y: cmd.F1, w: cmd.F2, h: cmd.F3, minDepth: cmd.F4, maxDepth: cmd.F5}
			ctx.call(ctxRSSetViewports, 1, uintptr(unsafe.Pointer(&vp)))

		case driver.GPUCmdSetScissor:
			w := max(cmd.I2, 0)
			h := max(cmd.I3, 0)
			r := d3d11Rect{left: cmd.I0, top: cmd.I1, right: cmd.I0 + w, bottom: cmd.I1 + h}
			ctx.call(ctxRSSetScissorRects, 1, uintptr(unsafe.Pointer(&r)))

		case driver.GPUCmdSetPipeline:
			tp := lookup.pipelines[cmd.ID]
			if tp == nil {
				activePipe, activePH = nil, nil
				continue
			}
			ph, _ := tp.handle.(*d3d11PipelineHandle)
			if ph == nil {
				activePipe, activePH = nil, nil
				continue
			}
			activePipe, activePH = tp, ph
			drawBaseReg, drawBaseBound = d3dDrawBaseRegister(tp.vsRegs), false
			var ilPtr, psPtr uintptr
			if ph.inputLayout != nil {
				ilPtr = ph.inputLayout.ptr()
			}
			if ph.ps != nil {
				psPtr = ph.ps.ptr()
			}
			ctx.call(ctxIASetInputLayout, ilPtr)
			ctx.call(ctxIASetPrimitiveTopology, uintptr(tp.topology))
			ctx.call(ctxVSSetShader, ph.vs.ptr(), 0, 0)
			ctx.call(ctxPSSetShader, psPtr, 0, 0)
			ctx.call(ctxRSSetState, ph.rs.ptr())
			ctx.call(ctxOMSetDepthStencilState, ph.dss.ptr(), uintptr(stencilRef))
			ctx.call(ctxOMSetBlendState, ph.bs.ptr(), uintptr(unsafe.Pointer(&blendFactor[0])), 0xffffffff)
			vbDirty, bgDirty = true, true

		case driver.GPUCmdSetBindGroup:
			if cmd.Slot < uint32(len(boundGroups)) {
				boundGroups[cmd.Slot] = lookup.bindGroups[cmd.ID]
				boundDynOffsets[cmd.Slot] = cmd.DynamicOffsets
				bgDirty = true
			}

		case driver.GPUCmdSetVertexBuffer:
			if cmd.Slot < uint32(len(boundVBs)) {
				boundVBs[cmd.Slot] = d3d11BoundVB{id: cmd.ID, offset: uint32(cmd.Offset)}
				vbDirty = true
			}

		case driver.GPUCmdSetIndexBuffer:
			if tb := lookup.buffers[cmd.ID]; tb != nil {
				if bh, _ := tb.handle.(*d3d11BufferHandle); bh != nil && bh.buf != nil {
					ctx.call(ctxIASetIndexBuffer, bh.buf.ptr(), uintptr(d3dIndexFormatDXGI(cmd.IndexFormat)), uintptr(uint32(cmd.Offset)))
					boundIB = true
				}
			}

		case driver.GPUCmdSetStencilReference:
			stencilRef = cmd.U0
			if activePH != nil && activePH.dss != nil {
				ctx.call(ctxOMSetDepthStencilState, activePH.dss.ptr(), uintptr(stencilRef))
			}

		case driver.GPUCmdSetBlendConstant:
			blendFactor = [4]float32{cmd.F0, cmd.F1, cmd.F2, cmd.F3}
			if activePH != nil && activePH.bs != nil {
				ctx.call(ctxOMSetBlendState, activePH.bs.ptr(), uintptr(unsafe.Pointer(&blendFactor[0])), 0xffffffff)
			}

		case driver.GPUCmdDraw:
			if syncDrawState() && setDrawBase(cmd.U1, 0) {
				ctx.call(ctxDraw, uintptr(cmd.U0), uintptr(cmd.U1))
			}

		case driver.GPUCmdDrawIndexed:
			if syncDrawState() && setDrawBase(uint32(cmd.I0), 0) {
				ctx.call(ctxDrawIndexed, uintptr(cmd.U0), uintptr(cmd.U1), uintptr(uint32(cmd.I0)))
			}

		case driver.GPUCmdDrawInstanced:
			if syncDrawState() && setDrawBase(cmd.U2, cmd.U3) {
				ctx.call(ctxDrawInstanced, uintptr(cmd.U0), uintptr(cmd.U1), uintptr(cmd.U2), uintptr(cmd.U3))
			}

		case driver.GPUCmdDrawIndexedInstanced:
			if syncDrawState() && setDrawBase(uint32(cmd.I0), cmd.U3) {
				ctx.call(ctxDrawIndexedInstanced, uintptr(cmd.U0), uintptr(cmd.U1), uintptr(cmd.U2), uintptr(uint32(cmd.I0)), uintptr(cmd.U3))
			}

		case driver.GPUCmdDrawIndirect:
			if tb := lookup.buffers[cmd.ID]; tb != nil {
				if bh, _ := tb.handle.(*d3d11BufferHandle); bh != nil && bh.buf != nil && syncDrawState() && copyDrawBase(bh.buf, uint32(cmd.Offset)) {
					ctx.call(ctxDrawInstancedIndirect, bh.buf.ptr(), uintptr(uint32(cmd.Offset)))
				}
			}

		case driver.GPUCmdDrawIndexedIndirect:
			if tb := lookup.buffers[cmd.ID]; tb != nil {
				if bh, _ := tb.handle.(*d3d11BufferHandle); bh != nil && bh.buf != nil && syncDrawState() && copyDrawBase(bh.buf, uint32(cmd.Offset)+4) {
					ctx.call(ctxDrawIndexedInstancedIndirect, bh.buf.ptr(), uintptr(uint32(cmd.Offset)))
				}
			}
		}
	}

	unbindUAVs()
	// Unbind render targets, SRVs, and pipeline states so Direct2D, shaderView, glassView, and subsequent passes never see stale D3D11 state or RTV/SRV hazards.
	ctx.call(ctxOMSetRenderTargets, 0, 0, 0)
	ctx.call(ctxRSSetState, 0)
	ctx.call(ctxOMSetDepthStencilState, 0, 0)
	ctx.call(ctxOMSetBlendState, 0, 0, 0xffffffff)
	if maxVSSRV > 0 {
		zeros := make([]uintptr, maxVSSRV)
		ctx.call(ctxVSSetShaderResources, 0, uintptr(maxVSSRV), uintptr(unsafe.Pointer(&zeros[0])))
	}
	if maxPSSRV > 0 {
		zeros := make([]uintptr, maxPSSRV)
		ctx.call(ctxPSSetShaderResources, 0, uintptr(maxPSSRV), uintptr(unsafe.Pointer(&zeros[0])))
	}
	if maxVB > 0 {
		zeroBufs := make([]uintptr, maxVB)
		zeroVals := make([]uint32, maxVB)
		ctx.call(ctxIASetVertexBuffers, 0, uintptr(maxVB), uintptr(unsafe.Pointer(&zeroBufs[0])), uintptr(unsafe.Pointer(&zeroVals[0])), uintptr(unsafe.Pointer(&zeroVals[0])))
	}
	if boundIB {
		ctx.call(ctxIASetIndexBuffer, 0, uintptr(dxgiFmtR16Uint), 0)
	}

	// Resolve MSAA render targets at pass end.
	if needSwapResolve && swap != nil && swap.swapTex != nil && swap.msaaTex != nil {
		ctx.call(ctxResolveSubresource, swap.swapTex.ptr(), 0, swap.msaaTex.ptr(), 0, uintptr(swap.dxgiFmt))
	}
	for _, r := range resolves {
		ctx.call(ctxResolveSubresource, r.dst.ptr(), uintptr(r.dstSub), r.src.ptr(), uintptr(r.srcSub), uintptr(r.format))
	}
	if drewSwap && swap != nil && swap.hdrSwap != nil {
		swap.presentHDR(ctx)
	}
	if hr, err := d3dSyncDualCBs(g.d3d, ctx, writtenDualCBs); err != nil {
		return drewSwap, hr, err
	}

	return drewSwap, drawBaseHR, drawBaseErr
}

func (n *d3d11NativeOps) ReadTexture(swapHandle d3dReleaser, swapW, swapH uint32, tex *d3dTrackedTexture, region driver.GPUTextureRegion, surface bool) ([]byte, uint32, error) {
	g, ctx, err := n.getDevices()
	if err != nil {
		return nil, 0, err
	}
	defer ctx.release()

	var (
		srcTex     *comObject
		srcFmt     driver.GPUTextureFormat
		srcDXGI    uint32
		mipW, mipH uint32
		mipLevels  uint32 = 1
	)
	if surface {
		swap, _ := swapHandle.(*d3d11SwapTargets)
		if swap == nil || swap.swapTex == nil {
			return nil, 0, errors.New("d3d11: swapchain texture unavailable for readback")
		}
		srcTex = swap.swapTex
		srcFmt = swap.format
		if srcFmt == driver.GPUFormatUndefined {
			srcFmt = driver.GPUFormatBGRA8Unorm
		}
		srcDXGI = swap.dxgiFmt
		if srcDXGI == 0 {
			srcDXGI = dxgiFmtB8G8R8A8Unorm
		}
		mipW, mipH = swapW, swapH
	} else {
		if tex == nil {
			return nil, 0, errors.New("d3d11: texture unavailable for readback")
		}
		th, _ := tex.handle.(*d3d11TextureHandle)
		if th == nil || th.tex == nil {
			return nil, 0, errors.New("d3d11: texture handle unavailable for readback")
		}
		if tex.texDesc.sampleCount > 1 {
			return nil, 0, errors.New("d3d11: ReadTexture requires a non-MSAA texture")
		}
		srcTex = th.tex
		srcFmt = tex.desc.Format
		srcDXGI = tex.texDesc.format
		mipLevels = tex.texDesc.mipLevels
		mipW = max(tex.texDesc.width>>region.MipLevel, 1)
		mipH = max(tex.texDesc.height>>region.MipLevel, 1)
	}

	bpp := srcFmt.BytesPerPixel()
	if bpp == 0 {
		return nil, 0, errors.New("d3d11: ReadTexture only supports color formats")
	}
	x, y := region.X, region.Y
	if x >= mipW || y >= mipH {
		return nil, 0, errors.New("d3d11: ReadTexture region out of bounds")
	}
	w, h := region.Width, region.Height
	if w == 0 || x+w > mipW {
		w = mipW - x
	}
	if h == 0 || y+h > mipH {
		h = mipH - y
	}

	var stage *comObject
	var srcSub uint32
	var box d3d11Box
	if !surface && tex != nil && tex.desc.Dimension == driver.GPUDim3D {
		_, _, mipD := driver.GPUMipSize3D(tex.desc.Width, tex.desc.Height, max(tex.desc.Depth, 1), region.MipLevel)
		if region.Z >= mipD {
			return nil, 0, errors.New("d3d11: ReadTexture region out of bounds")
		}
		stageDesc := d3d11Texture3DDesc{
			width:     w,
			height:    h,
			depth:     1,
			mipLevels: 1,
			format:    srcDXGI,
			usage:     d3d11UsageStaging,
			cpuAccess: d3d11CPUAccessRead,
		}
		if hr := g.d3d.call(d3dCreateTexture3D, uintptr(unsafe.Pointer(&stageDesc)), 0, uintptr(unsafe.Pointer(&stage))); failed(hr) {
			return nil, uint32(hr), hresultError("d3d11: CreateTexture3D staging readback", hr)
		}
		srcSub = region.MipLevel
		box = d3d11Box{left: x, top: y, front: region.Z, right: x + w, bottom: y + h, back: region.Z + 1}
	} else {
		stageDesc := d3d11Texture2DDesc{
			width:       w,
			height:      h,
			mipLevels:   1,
			arraySize:   1,
			format:      srcDXGI,
			sampleCount: 1,
			usage:       d3d11UsageStaging,
			cpuAccess:   d3d11CPUAccessRead,
		}
		if hr := g.d3d.call(d3dCreateTexture2D, uintptr(unsafe.Pointer(&stageDesc)), 0, uintptr(unsafe.Pointer(&stage))); failed(hr) {
			return nil, uint32(hr), hresultError("d3d11: CreateTexture2D staging readback", hr)
		}
		srcSub = d3dCalcSubresource(region.MipLevel, region.ArrayLayer, mipLevels)
		box = d3d11Box{left: x, top: y, front: 0, right: x + w, bottom: y + h, back: 1}
	}
	defer stage.release()
	ctx.call(ctxCopySubresourceRegion, stage.ptr(), 0, 0, 0, 0, srcTex.ptr(), uintptr(srcSub), uintptr(unsafe.Pointer(&box)))

	var mapped d3d11MappedSubresource
	if hr := ctx.call(ctxMap, stage.ptr(), 0, uintptr(d3d11MapRead), 0, uintptr(unsafe.Pointer(&mapped))); failed(hr) {
		return nil, uint32(hr), hresultError("d3d11: Map staging readback", hr)
	}
	srcBytes := unsafe.Slice(mapped.pData, int(mapped.rowPitch)*int(h))
	out := make([]byte, int(w*h*bpp))
	if srcFmt.IsBGRA() {
		d3dSwizzleBGRAtoRGBA(out, srcBytes, w, h, mapped.rowPitch)
	} else {
		d3dCopyPitchedRows(out, srcBytes, w, h, bpp, mapped.rowPitch)
	}
	ctx.call(ctxUnmap, stage.ptr(), 0)
	return out, 0, nil
}

func (n *d3d11NativeOps) createQuery(kind uint32) (*comObject, error) {
	g, err := n.devices()
	if err != nil {
		return nil, err
	}
	desc := d3d11QueryDesc{query: kind}
	var q *comObject
	if hr := g.d3d.call(d3dCreateQuery, uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&q))); failed(hr) || q == nil {
		return nil, hresultError("d3d11: CreateQuery", hr)
	}
	return q, nil
}

func (n *d3d11NativeOps) FormatSupport(dxgi uint32) (flags uint32, msaa4x bool) {
	g, err := n.devices()
	if err != nil {
		return 0, false
	}
	if failed(g.d3d.call(d3dCheckFormatSupport, uintptr(dxgi), uintptr(unsafe.Pointer(&flags)))) {
		return 0, false
	}
	var levels uint32
	hr := g.d3d.call(d3dCheckMultisampleQualityLevels, uintptr(dxgi), 4, uintptr(unsafe.Pointer(&levels)))
	return flags, !failed(hr) && levels > 0
}

func (n *d3d11NativeOps) SupportsTimestampQueries() bool {
	dq, err := n.createQuery(d3d11QueryTimestampDisjoint)
	if err != nil {
		return false
	}
	dq.release()
	tq, err := n.createQuery(d3d11QueryTimestamp)
	if err != nil {
		return false
	}
	tq.release()
	return true
}

func (n *d3d11NativeOps) BeginTimestampFrame() (d3dReleaser, error) {
	q, err := n.createQuery(d3d11QueryTimestampDisjoint)
	if err != nil {
		return nil, err
	}
	_, ctx, err := n.getDevices()
	if err != nil {
		q.release()
		return nil, err
	}
	defer ctx.release()
	ctx.call(ctxBegin, q.ptr())
	return &d3d11QueryHandle{query: q}, nil
}

func (n *d3d11NativeOps) EndTimestampFrame(disjoint d3dReleaser) {
	qh, _ := disjoint.(*d3d11QueryHandle)
	if qh == nil || qh.query == nil {
		return
	}
	_, ctx, err := n.getDevices()
	if err != nil {
		return
	}
	defer ctx.release()
	ctx.call(ctxEnd, qh.query.ptr())
}

func (n *d3d11NativeOps) WriteTimestamp() (d3dReleaser, error) {
	q, err := n.createQuery(d3d11QueryTimestamp)
	if err != nil {
		return nil, err
	}
	_, ctx, err := n.getDevices()
	if err != nil {
		q.release()
		return nil, err
	}
	defer ctx.release()
	ctx.call(ctxEnd, q.ptr())
	return &d3d11QueryHandle{query: q}, nil
}

func d3dGetQueryData(ctx *comObject, q *comObject, dst unsafe.Pointer, size uintptr, block bool) (uint32, bool) {
	if !block {
		hr := uint32(ctx.call(ctxGetData, q.ptr(), uintptr(dst), size, uintptr(d3d11AsyncGetDataDoNotFlush)))
		return hr, hr != winSFalse
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		hr := uint32(ctx.call(ctxGetData, q.ptr(), uintptr(dst), size, 0))
		if hr != winSFalse {
			return hr, true
		}
		if time.Now().After(deadline) {
			return winSFalse, false
		}
		time.Sleep(100 * time.Microsecond)
	}
}

func (n *d3d11NativeOps) PollTimestampFrame(f *d3dTimestampFrame, block bool) ([]driver.GPUPassTiming, bool) {
	if f == nil || len(f.passes) == 0 {
		return nil, true
	}
	dq, _ := f.disjoint.(*d3d11QueryHandle)
	if dq == nil || dq.query == nil {
		return nil, true
	}
	_, ctx, err := n.getDevices()
	if err != nil {
		return nil, true
	}
	defer ctx.release()
	if block {
		ctx.call(ctxFlush)
	}
	var dj d3d11QueryDataTimestampDisjoint
	hr, done := d3dGetQueryData(ctx, dq.query, unsafe.Pointer(&dj), unsafe.Sizeof(dj), block)
	if !done {
		return nil, false
	}
	if hr != winSOK || dj.disjoint != 0 || dj.frequency == 0 {
		return nil, true
	}
	out := make([]driver.GPUPassTiming, 0, len(f.passes))
	for _, p := range f.passes {
		sq, _ := p.start.(*d3d11QueryHandle)
		eq, _ := p.end.(*d3d11QueryHandle)
		if sq == nil || sq.query == nil || eq == nil || eq.query == nil {
			continue
		}
		var startTicks, endTicks uint64
		hr, done = d3dGetQueryData(ctx, sq.query, unsafe.Pointer(&startTicks), unsafe.Sizeof(startTicks), block)
		if !done {
			return nil, false
		}
		if hr != winSOK {
			return nil, true
		}
		hr, done = d3dGetQueryData(ctx, eq.query, unsafe.Pointer(&endTicks), unsafe.Sizeof(endTicks), block)
		if !done {
			return nil, false
		}
		if hr != winSOK {
			return nil, true
		}
		out = append(out, driver.GPUPassTiming{
			Label:     p.label,
			PassIndex: p.passIndex,
			QueryID:   p.queryID,
			Duration:  d3dTimestampDuration(startTicks, endTicks, dj.frequency, false),
		})
	}
	return out, true
}

// --- Window integration for KindGPU views ---

// Overridden by unit tests to exercise WGL OOM recovery deterministically.
var (
	newWGLViewRunnerFn = newWGLRunnerGen
	postGPUMessageFn   = func(hwnd uintptr) uintptr {
		r, _, _ := postMessageW.Call(hwnd, wmGPU, 0, 0)
		return r
	}
	dispatchGPUEventFn = func(w *window, id driver.NodeID, ev *driver.GPUEvent) {
		if w != nil && w.engine != nil {
			w.engine.Dispatch(driver.Event{Kind: driver.EventGPU, ID: id, Data: ev})
		}
	}
	wglAllowsTearingFn = allowsTearing
	wglRecoverAfterFn  = time.AfterFunc
)

// gpuView holds one KindGPU view's WGL OpenGL 4.3+ runner (for hardware SDR
// views) or Direct3D 11 controller (for HDR swapchains and WARP/fallback hosts).
type gpuView struct {
	w        *window
	v        *view
	ctrl     *d3dGPUController
	portal   *portal    // DirectComposition visual when presenting an HDR IDXGISwapChain3
	boundRef *comObject // swapchain last bound to portal.inner

	// WGL OpenGL 4.3+ backend state for non-HDR hardware views (#4738).
	wgl             *wglRunner
	wglCfg          driver.GPUViewConfig
	wglTried        bool
	wglLost         bool // WGL lost out of memory and awaiting recovery (#5507)
	wglGen          uint32
	wglRecovery     deviceLostBackoff
	wglRecoverTimer *time.Timer
	glMu            sync.Mutex
	glFrame         wglSurfaceFrame
	glSeq           uint64
	glPendingRedraw atomic.Bool
	glLostRunner    atomic.Pointer[wglRunner]
	glRetryRecover  atomic.Bool
	glBitmap        *comObject
	glBitmapGen     uint64
	glBitmapW       uint32
	glBitmapH       uint32
	glBitmapSeq     uint64

	// presentMode is the mode the view's latest presenting frame asked for, which window.gpuPresent gathers.
	presentMode driver.GPUPresentMode
}

func (w *window) newGPUView(v *view) *gpuView {
	gv := &gpuView{w: w, v: v}
	ops := &d3d11NativeOps{scaleFn: func() float32 { return float32(w.scale) }}
	gv.ctrl = newD3DGPUController(ops, func(ev *driver.GPUEvent) {
		if !v.deleted {
			dispatchGPUEventFn(w, v.id, ev)
		}
	})
	if w.gpuViews == nil {
		w.gpuViews = map[driver.NodeID]*view{}
	}
	w.gpuViews[v.id] = v
	return gv
}

func (gv *gpuView) stopWGLRecoveryTimer() {
	if gv.wglRecoverTimer != nil {
		gv.wglRecoverTimer.Stop()
		gv.wglRecoverTimer = nil
	}
	gv.glRetryRecover.Store(false)
}

func (gv *gpuView) armWGLRecoveryTimer(delay time.Duration) {
	gv.stopWGLRecoveryTimer()
	w := gv.w
	gv.wglRecoverTimer = wglRecoverAfterFn(delay, func() {
		gv.glRetryRecover.Store(true)
		w.wakeGPU()
	})
}

func (gv *gpuView) release() {
	if gv == nil {
		return
	}
	gv.stopWGLRecoveryTimer()
	gv.glLostRunner.Store(nil)
	gv.wglLost = false
	if gv.wgl != nil {
		gv.wgl.Release()
		gv.wgl = nil
	}
	releaseAll(&gv.glBitmap)
	if gv.portal != nil {
		gv.portal.inner.call(visualSetContent, 0)
		gv.portal.release()
		gv.portal = nil
		gv.boundRef = nil
	}
	if gv.ctrl != nil {
		gv.ctrl.Release()
	}
	if gv.w != nil && gv.v != nil {
		gv.w.cancelGPUSource(gv.v.id)
		if gv.w.gpuViews != nil {
			delete(gv.w.gpuViews, gv.v.id)
		}
		gv.w.updateGPUPresent()
		gv.w.watchSDRWhite()
	}
}

func (w *window) wakeGPU() {
	if w == nil {
		return
	}
	w.gpuMu.Lock()
	hwnd := w.hwnd
	closed := w.gpuClosed
	w.gpuMu.Unlock()
	if !closed && hwnd != 0 {
		postGPUMessageFn(hwnd)
	}
}

func (gv *gpuView) startWGL(pw, ph uint32) bool {
	if gv.wglCfg.ColorSpace.IsHDR() {
		return false
	}
	w, v := gv.w, gv.v
	emit := func(ev *driver.GPUEvent) {
		if !v.deleted {
			dispatchGPUEventFn(w, v.id, ev)
		}
	}
	onPresent := func(f wglSurfaceFrame) {
		gv.glMu.Lock()
		gv.glFrame = f
		gv.glSeq++
		gv.glMu.Unlock()
		gv.glPendingRedraw.Store(true)
		w.wakeGPU()
	}
	onLost := func(lost *wglRunner) {
		gv.glLostRunner.Store(lost)
		w.wakeGPU()
	}
	nextGen := gv.wglGen
	if gv.ctrl != nil {
		nextGen = max(nextGen, gv.ctrl.generation)
	}
	nextGen++
	r, err := newWGLViewRunnerFn(gv.wglCfg, nextGen, int(pw), int(ph), emit, onPresent, onLost)
	if err != nil {
		return false
	}
	gv.wgl = r
	gv.wglLost = false
	gv.wglGen = nextGen
	ready := *r.Ready()
	ready.Generation = nextGen
	ready.Features = wglPresentFeatures(ready.Features, !w.baseComposed && wglAllowsTearingFn())
	emit(&ready)
	return true
}

// handleWGLLost tears down a WGL runner that ran out of memory so its VRAM is
// freed immediately, then restores the view right away or after backoff (#5507).
func (gv *gpuView) handleWGLLost(lost *wglRunner) {
	if gv == nil || gv.w == nil || gv.v == nil || gv.v.deleted || gv.wgl == nil || gv.wgl != lost {
		return
	}
	gv.stopWGLRecoveryTimer()
	old := gv.wgl
	gv.wgl = nil
	gv.wglLost = true
	gv.glPendingRedraw.Store(false)
	gv.glMu.Lock()
	gv.glFrame = wglSurfaceFrame{}
	gv.glSeq++
	gv.glMu.Unlock()
	releaseAll(&gv.glBitmap)
	gv.glBitmapW, gv.glBitmapH, gv.glBitmapSeq = 0, 0, 0
	gv.w.cancelGPUSource(gv.v.id)
	old.Release()

	delay := gv.wglRecovery.recordLoss(deviceLostNowFn())
	if delay == 0 {
		gv.restoreWGL()
		return
	}
	gv.armWGLRecoveryTimer(delay)
}

// restoreWGL recreates a lost WGL view with a new WGL runner or, when WGL
// cannot be recreated, falls back to Direct3D 11 as initial mount does (#5507).
func (gv *gpuView) restoreWGL() {
	if gv == nil || gv.w == nil || gv.v == nil || gv.v.deleted || !gv.wglLost {
		return
	}
	gv.stopWGLRecoveryTimer()
	pw, ph := gv.w.gpuPixelSize(gv.v)
	if gv.startWGL(pw, ph) {
		gv.w.redrawView(gv.v)
		return
	}
	if gv.presentMode != driver.GPUPresentVSync {
		gv.presentMode = driver.GPUPresentVSync
		gv.w.updateGPUPresent()
	}
	if gv.ctrl != nil {
		gv.ctrl.generation = max(gv.ctrl.generation, gv.wglGen)
		gv.ctrl.SetSDRWhiteScale(gv.w.sdrWhiteScale())
		wasLost := gv.ctrl.lost
		ok := gv.ctrl.MountOrResize(pw, ph)
		gv.w.watchSDRWhite()
		if ok {
			gv.wglLost = false
			gv.wglGen = max(gv.wglGen, gv.ctrl.generation)
			gv.wglRecovery.reset()
			gv.ensurePortal()
			gv.w.redrawView(gv.v)
			return
		}
		if !wasLost && gv.ctrl.lost {
			gv.ctrl.pw, gv.ctrl.ph = max(pw, 1), max(ph, 1)
			gv.wglLost = false
			gv.w.lost()
			return
		}
	}
	// Both WGL and Direct3D 11 failed transiently (for example, GPU memory is
	// still exhausted); retry with bounded exponential backoff.
	delay := gv.wglRecovery.recordLoss(deviceLostNowFn())
	if delay == 0 {
		delay = deviceLostBaseDelay
	}
	gv.armWGLRecoveryTimer(delay)
}

func (gv *gpuView) mountOrResize(pw, ph uint32) bool {
	if !gv.wglTried {
		gv.wglTried = true
		if gv.startWGL(pw, ph) {
			return true
		}
	}
	if gv.wgl != nil {
		gv.wgl.Resize(pw, ph)
		return false
	}
	if gv.wglLost {
		return false
	}
	gv.ctrl.SetSDRWhiteScale(gv.w.sdrWhiteScale())
	ok := gv.ctrl.MountOrResize(pw, ph)
	gv.w.watchSDRWhite()
	return ok
}

// wglPresentFeatures returns f with the present modes of a WGL view, which renders on its own thread and completes each unsynchronized frame's fence once the GPU has finished it (wglRunner.run), so the GPU paces an unsynchronized OnFrame loop. Mailbox needs nothing more of the window's swap chain; immediate needs one that presents with DXGI_PRESENT_ALLOW_TEARING, which tearing reports. Direct3D 11 views keep VSync alone, as their fences complete when the immediate context takes a frame, before the GPU runs it.
func wglPresentFeatures(f driver.GPUFeatures, tearing bool) driver.GPUFeatures {
	f.PresentMailbox = true
	f.PresentImmediate = tearing
	return f
}

// updateGPUPresent sets w.gpuPresent to the least synchronized mode its GPU views' latest presenting frames asked for.
func (w *window) updateGPUPresent() {
	mode := driver.GPUPresentVSync
	for _, v := range w.gpuViews {
		if v != nil && !v.deleted && v.gpuView != nil {
			mode = max(mode, v.gpuView.presentMode)
		}
	}
	w.gpuPresent = mode
}

func (gv *gpuView) ensureGLBitmap(dc *comObject, scale float32) *comObject {
	gv.glMu.Lock()
	f := gv.glFrame
	seq := gv.glSeq
	gv.glMu.Unlock()
	if f.width == 0 || f.height == 0 || len(f.bgra) < int(f.width*f.height*4) {
		return nil
	}
	if gv.glBitmap != nil && gv.glBitmapGen == gfxGeneration && gv.glBitmapW == f.width && gv.glBitmapH == f.height {
		if gv.glBitmapSeq != seq {
			if !failed(gv.glBitmap.call(bitmapCopyFromMemory, 0, uintptr(unsafe.Pointer(&f.bgra[0])), uintptr(f.width*4))) {
				gv.glBitmapSeq = seq
			}
		}
		return gv.glBitmap
	}
	releaseAll(&gv.glBitmap)
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96 * scale, dpiY: 96 * scale}
	if failed(dc.callSize(dcCreateBitmap, f.width, f.height, uintptr(unsafe.Pointer(&f.bgra[0])), uintptr(f.width*4), uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&gv.glBitmap)))) {
		gv.glBitmap = nil
		return nil
	}
	gv.glBitmapGen = gfxGeneration
	gv.glBitmapW = f.width
	gv.glBitmapH = f.height
	gv.glBitmapSeq = seq
	return gv.glBitmap
}

func (gv *gpuView) hdrSwap() *comObject {
	if gv == nil || gv.ctrl == nil {
		return nil
	}
	swap, _ := gv.ctrl.swap.(*d3d11SwapTargets)
	if swap == nil || swap.generation != gfxGeneration {
		return nil
	}
	return swap.hdrSwap
}

func (gv *gpuView) ensurePortal() *portal {
	if gv.hdrSwap() == nil {
		return nil
	}
	if gv.portal == nil && gv.w != nil {
		if p, err := gv.w.newPortal(); err == nil {
			gv.portal = p
		}
	}
	return gv.portal
}

func (gv *gpuView) composeAt(at *placement) {
	hdr := gv.hdrSwap()
	if at == nil || hdr == nil {
		if gv.portal != nil && gv.boundRef != nil {
			gv.portal.inner.call(visualSetContent, 0)
			gv.boundRef = nil
		}
		return
	}
	p := gv.ensurePortal()
	if p == nil {
		return
	}
	if gv.boundRef != hdr {
		p.inner.call(visualSetContent, hdr.ptr())
		gv.boundRef = hdr
	}
	p.place(*at)
}

func (w *window) gpuPixelSize(v *view) (uint32, uint32) {
	f := frameOf(v).Size
	scale := w.scale
	if scale <= 0 {
		scale = 1
	}
	pw := uint32(math.Ceil(float64(f.Width) * scale))
	ph := uint32(math.Ceil(float64(f.Height) * scale))
	return max(pw, 1), max(ph, 1)
}

func (w *window) configureGPU(v *view, cfg driver.GPUViewConfig) {
	if v.gpuView == nil {
		v.gpuView = w.newGPUView(v)
	}
	v.gpuView.wglCfg = cfg
	v.gpuView.ctrl.Configure(cfg)
}

func (w *window) syncGPUViews(configured, resized []*view) {
	seen := map[driver.NodeID]bool{}
	for _, v := range configured {
		if v == nil || v.deleted || v.kind != driver.KindGPU || v.gpuView == nil {
			continue
		}
		seen[v.id] = true
		pw, ph := w.gpuPixelSize(v)
		if v.gpuView.mountOrResize(pw, ph) {
			v.gpuView.ensurePortal()
			w.redrawView(v)
		}
	}
	for _, v := range resized {
		if v == nil || v.deleted || v.kind != driver.KindGPU || v.gpuView == nil || seen[v.id] {
			continue
		}
		pw, ph := w.gpuPixelSize(v)
		if v.gpuView.mountOrResize(pw, ph) {
			v.gpuView.ensurePortal()
			w.redrawView(v)
		}
	}
}

func (w *window) resizeGPUViews() {
	for _, v := range w.gpuViews {
		if v == nil || v.deleted || v.gpuView == nil {
			continue
		}
		pw, ph := w.gpuPixelSize(v)
		if v.gpuView.mountOrResize(pw, ph) {
			w.redrawView(v)
		}
	}
}

// SubmitGPU queues an off-commit GPUFrame for execution on the window's UI thread without triggering a UI view-tree commit.
type winGPUSourceSlot struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func (w *window) gpuSourceContext(id driver.NodeID) (context.Context, bool) {
	w.gpuMu.Lock()
	defer w.gpuMu.Unlock()
	if w.gpuClosed {
		return nil, false
	}
	if w.gpuSources == nil {
		w.gpuSources = map[driver.NodeID]*winGPUSourceSlot{}
	}
	slot := w.gpuSources[id]
	if slot == nil {
		ctx, cancel := context.WithCancel(context.Background())
		slot = &winGPUSourceSlot{ctx: ctx, cancel: cancel}
		w.gpuSources[id] = slot
	}
	return slot.ctx, true
}

func (w *window) cancelGPUSource(id driver.NodeID) {
	w.gpuMu.Lock()
	if slot := w.gpuSources[id]; slot != nil {
		slot.cancel()
		delete(w.gpuSources, id)
	}
	w.gpuMu.Unlock()
}

func (w *window) SubmitGPU(frame driver.GPUFrame) {
	frame, sources := imagedecode.SplitTextureSourceOps(frame)
	if len(sources) > 0 {
		if srcCtx, ok := w.gpuSourceContext(frame.ViewID); ok {
			eng := w.engine
			for _, op := range sources {
				imagedecode.RunTextureSource(srcCtx, nil, frame.SurfaceID, frame.ViewID, frame.Generation, op, 16384, loadImageBytes, w.SubmitGPU, func(ev *driver.GPUEvent) {
					if srcCtx.Err() == nil && eng != nil {
						eng.Dispatch(driver.Event{Kind: driver.EventGPU, ID: frame.ViewID, Data: ev})
					}
				})
			}
		}
	}
	if len(sources) > 0 && len(frame.Ops) == 0 && len(frame.Copies) == 0 && len(frame.Passes) == 0 && !frame.Present {
		completeGPUFrame(frame)
		return
	}
	w.gpuMu.Lock()
	if w.gpuClosed || w.hwnd == 0 {
		w.gpuMu.Unlock()
		completeGPUFrame(frame)
		return
	}
	wake := len(w.gpuQueue) == 0
	w.gpuQueue = append(w.gpuQueue, frame)
	hwnd := w.hwnd
	w.gpuMu.Unlock()
	if wake {
		if ret := postGPUMessageFn(hwnd); ret == 0 {
			w.gpuMu.Lock()
			dropped := w.gpuQueue
			w.gpuQueue = nil
			w.gpuMu.Unlock()
			for _, f := range dropped {
				completeGPUFrame(f)
			}
		}
	}
}

func (w *window) processGPUFrames() {
	w.gpuMu.Lock()
	frames := w.gpuQueue
	w.gpuQueue = nil
	w.gpuMu.Unlock()

	for _, v := range w.gpuViews {
		if v == nil || v.deleted || v.gpuView == nil {
			continue
		}
		gv := v.gpuView
		if lost := gv.glLostRunner.Swap(nil); lost != nil && lost == gv.wgl {
			gv.handleWGLLost(lost)
		} else if gv.glRetryRecover.Swap(false) && gv.wglLost {
			gv.restoreWGL()
		}
		if gv.wgl != nil && gv.glPendingRedraw.Swap(false) {
			gv.wglRecovery.reset()
			w.redrawView(v)
		}
	}

	for i, frame := range frames {
		v := w.view(frame.ViewID)
		if v == nil || v.deleted || v.gpuView == nil {
			completeGPUFrame(frame)
			// Complete any pending readbacks with an error if the view unmounted.
			for _, op := range frame.Ops {
				if (op.Kind == driver.GPUOpReadTexture || op.Kind == driver.GPUOpReadBuffer) && w.engine != nil {
					w.engine.Dispatch(driver.Event{
						Kind: driver.EventGPU,
						ID:   frame.ViewID,
						Data: &driver.GPUEvent{
							Kind:       driver.GPUEventReadback,
							Generation: frame.Generation,
							ReadbackID: op.ReadbackID,
							Message:    "GPU view unmounted",
						},
					})
				}
			}
			continue
		}
		gv := v.gpuView
		if gv.wgl != nil {
			if frame.Present && (frame.Generation == 0 || frame.Generation == gv.wglGen) && gv.presentMode != frame.PresentMode {
				gv.presentMode = frame.PresentMode
				w.updateGPUPresent()
			}
			gv.wgl.Submit(frame)
			continue
		}
		if gv.wglLost {
			completeGPUFrame(frame)
			continue
		}
		if frame.Present && (frame.Generation == 0 || frame.Generation == gv.ctrl.generation) && gv.presentMode != frame.PresentMode {
			gv.presentMode = frame.PresentMode
			w.updateGPUPresent()
		}
		wasLost := gv.ctrl.lost
		if gv.ctrl.Submit(frame) {
			w.redrawView(v)
		}
		// Direct3D 11's immediate context has copied the frame's data, so its sender may reuse that memory (gpu.FrameFence).
		completeGPUFrame(frame)
		if !wasLost && gv.ctrl.lost {
			for _, rest := range frames[i+1:] {
				completeGPUFrame(rest)
			}
			// D3D11 device was removed during GPU submission; trigger window-wide recovery.
			w.lost()
			return
		}
	}
}

// completeGPUFrame runs frame's OnComplete, which releases the gpu.FrameFence its sender waits on.
func completeGPUFrame(frame driver.GPUFrame) {
	if frame.OnComplete != nil {
		frame.OnComplete()
	}
}

// notifyGPUDeviceLost releases all GPU view resources on w and reports GPUEventDeviceLost before mainGfx is torn down.
func (w *window) notifyGPUDeviceLost(hr uint32, msg string) {
	for _, v := range w.gpuViews {
		if v != nil && !v.deleted && v.gpuView != nil {
			if v.gpuView.wgl != nil || v.gpuView.wglLost {
				releaseAll(&v.gpuView.glBitmap)
				continue
			}
			v.gpuView.ctrl.NotifyDeviceLost(hr, msg)
		}
	}
}

// recoverGPUViews recreates swapchain targets for lost GPU views after a Direct3D 11 device reset and emits GPUEventDeviceReady with the new generation.
func (w *window) recoverGPUViews() {
	if _, err := devices(); err != nil {
		return
	}
	for _, v := range w.gpuViews {
		if v != nil && !v.deleted && v.gpuView != nil {
			if v.gpuView.wgl != nil {
				w.redrawView(v)
				continue
			}
			if v.gpuView.wglLost {
				continue
			}
			if v.gpuView.ctrl.lost {
				if v.gpuView.ctrl.Recover() {
					w.redrawView(v)
				}
			}
		}
	}
}

// releaseAllGPUViews releases every GPU view on w during window teardown.
func (w *window) releaseAllGPUViews() {
	for _, v := range w.gpuViews {
		if v != nil && v.gpuView != nil {
			v.gpuView.release()
			v.gpuView = nil
		}
	}
	w.gpuViews = nil
	w.gpuMu.Lock()
	w.gpuClosed = true
	for id, slot := range w.gpuSources {
		slot.cancel()
		delete(w.gpuSources, id)
	}
	dropped := w.gpuQueue
	w.gpuQueue = nil
	w.gpuMu.Unlock()
	for _, frame := range dropped {
		completeGPUFrame(frame)
	}
}

// drawGPU composites a KindGPU view's WGL OpenGL or D3D11 swapchain texture through Direct2D,
// or places its DirectComposition HDR swapchain portal when HDR output is active.
func (p *painter) drawGPU(v *view, world matrix, width, height, radius float32, clip bool) {
	gv := v.gpuView
	if gv == nil || width <= 0 || height <= 0 {
		return
	}
	if gv.wgl != nil {
		bmp := gv.ensureGLBitmap(p.dc, p.scale)
		if bmp == nil {
			return
		}
		dst := rectF{0, 0, width, height}
		p.dc.callF(rtDrawBitmap, 0b100, bmp.ptr(), uintptr(unsafe.Pointer(&dst)), f32(1), d2dInterpolationLinear, 0)
		return
	}
	if gv.ctrl == nil {
		return
	}
	swap, _ := gv.ctrl.swap.(*d3d11SwapTargets)
	if swap == nil || swap.generation != gfxGeneration {
		return
	}
	if swap.hdrSwap != nil {
		if gv.ensurePortal() != nil {
			r := float32(0)
			if clip {
				r = radius
			}
			p.placeGPU(gv, world, width, height, r)
			return
		}
	}
	bmp := swap.ensureBitmap(p.dc, p.scale)
	if bmp == nil {
		return
	}
	dst := rectF{0, 0, width, height}
	p.dc.callF(rtDrawBitmap, 0b100, bmp.ptr(), uintptr(unsafe.Pointer(&dst)), f32(1), d2dInterpolationLinear, 0)
}
