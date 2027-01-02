package windows

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/hlsl"
)

func TestD3D11StructSizesMatchABI(t *testing.T) {
	// Verify every D3D11 descriptor struct matches the exact Windows SDK byte size.
	checks := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"D3D11_BUFFER_DESC", unsafe.Sizeof(d3d11BufferDesc{}), 24},
		{"D3D11_TEXTURE2D_DESC", unsafe.Sizeof(d3d11Texture2DDesc{}), 44},
		{"D3D11_SHADER_RESOURCE_VIEW_DESC", unsafe.Sizeof(d3d11SRVDesc{}), 24},
		{"D3D11_RENDER_TARGET_VIEW_DESC", unsafe.Sizeof(d3d11RTVDesc{}), 20},
		{"D3D11_DEPTH_STENCIL_VIEW_DESC", unsafe.Sizeof(d3d11DSVDesc{}), 24},
		{"D3D11_UNORDERED_ACCESS_VIEW_DESC", unsafe.Sizeof(d3d11UAVDesc{}), 20},
		{"D3D11_SAMPLER_DESC", unsafe.Sizeof(d3d11SamplerDesc{}), 52},
		{"D3D11_RASTERIZER_DESC", unsafe.Sizeof(d3d11RasterizerDesc{}), 40},
		{"D3D11_DEPTH_STENCILOP_DESC", unsafe.Sizeof(d3d11DepthStencilOpDesc{}), 16},
		{"D3D11_DEPTH_STENCIL_DESC", unsafe.Sizeof(d3d11DepthStencilDesc{}), 52},
		{"D3D11_RENDER_TARGET_BLEND_DESC", unsafe.Sizeof(d3d11RenderTargetBlendDesc{}), 32},
		{"D3D11_BLEND_DESC", unsafe.Sizeof(d3d11BlendDesc{}), 264},
		{"D3D11_BOX", unsafe.Sizeof(d3d11Box{}), 24},
		{"D3D11_VIEWPORT", unsafe.Sizeof(d3d11Viewport{}), 24},
		{"D3D11_RECT", unsafe.Sizeof(d3d11Rect{}), 16},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s sizeof = %d, want %d", c.name, c.got, c.want)
		}
	}
}

func TestD3D11ConstantBufferAlignmentAndDescriptors(t *testing.T) {
	for _, tc := range []struct {
		in   uint64
		want uint32
	}{
		{0, 16},
		{1, 16},
		{12, 16},
		{16, 16},
		{17, 32},
		{64, 64},
		{80, 80},
		{84, 96},
		{65536, 65536},
		{100000, 65536},
	} {
		if got := d3dAlignConstantBufferSize(tc.in); got != tc.want {
			t.Errorf("d3dAlignConstantBufferSize(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	// Uniform-only buffer: 16-byte aligned, D3D11_BIND_CONSTANT_BUFFER alone.
	main, hasCB, cb := d3dBufferDescriptor(driver.GPUBufferDesc{
		Size:  20,
		Usage: driver.GPUBufferUniform | driver.GPUBufferCopyDst,
	})
	if !hasCB || main != cb || cb.byteWidth != 32 || cb.bindFlags != d3d11BindConstantBuffer {
		t.Fatalf("uniform buffer desc = main:%+v hasCB:%v cb:%+v", main, hasCB, cb)
	}

	// Combined Uniform + Vertex buffer: D3D11 forbids mixing CONSTANT_BUFFER with VERTEX_BUFFER, so mainDesc must hold VERTEX_BUFFER and cbDesc must be a separate 16-byte aligned CB.
	main, hasCB, cb = d3dBufferDescriptor(driver.GPUBufferDesc{
		Size:  28,
		Usage: driver.GPUBufferUniform | driver.GPUBufferVertex,
	})
	if !hasCB || main.bindFlags != d3d11BindVertexBuffer || main.byteWidth != 28 {
		t.Fatalf("combined mainDesc = %+v, hasCB=%v", main, hasCB)
	}
	if cb.bindFlags != d3d11BindConstantBuffer || cb.byteWidth != 32 {
		t.Fatalf("combined cbDesc = %+v", cb)
	}

	// Vertex + Index buffer.
	main, hasCB, _ = d3dBufferDescriptor(driver.GPUBufferDesc{
		Size:  128,
		Usage: driver.GPUBufferVertex | driver.GPUBufferIndex,
	})
	if hasCB || main.bindFlags != (d3d11BindVertexBuffer|d3d11BindIndexBuffer) || main.byteWidth != 128 {
		t.Fatalf("vertex+index desc = %+v, hasCB=%v", main, hasCB)
	}

	// Raw storage buffers and SRVs/UAVs count complete 32-bit words.
	main, hasCB, _ = d3dBufferDescriptor(driver.GPUBufferDesc{
		Size:  10,
		Usage: driver.GPUBufferStorage,
	})
	if hasCB || main.bindFlags != (d3d11BindShaderResource|d3d11BindUnorderedAccess) || main.miscFlags != d3d11MiscBufferAllowRawViews || main.structureByteStride != 0 || main.byteWidth != 12 {
		t.Fatalf("storage buffer desc = %+v, hasCB=%v", main, hasCB)
	}
	if srv := d3dRawBufferSRV(main.byteWidth); srv != (d3d11SRVDesc{format: dxgiFmtR32Typeless, viewDimension: d3d11SRVDimBufferEx, u1: 3, u2: d3d11BufferExSRVFlagRaw}) {
		t.Fatalf("raw storage SRV desc = %+v", srv)
	}
	if uav := d3dRawBufferUAV(main.byteWidth); uav != (d3d11UAVDesc{format: dxgiFmtR32Typeless, viewDimension: d3d11UAVDimBuffer, u1: 3, u2: d3d11BufferUAVFlagRaw}) {
		t.Fatalf("raw storage UAV desc = %+v", uav)
	}

	// Indirect-argument buffer sets D3D11_RESOURCE_MISC_DRAWINDIRECT_ARGS and keeps BindFlags == 0 when no other bind flag is requested.
	main, hasCB, _ = d3dBufferDescriptor(driver.GPUBufferDesc{
		Size:  16,
		Usage: driver.GPUBufferIndirect | driver.GPUBufferCopyDst,
	})
	if hasCB || main.bindFlags != 0 || main.miscFlags != d3d11MiscDrawIndirectArgs || main.byteWidth != 16 {
		t.Fatalf("indirect buffer desc = %+v, hasCB=%v", main, hasCB)
	}

	// Combined Indirect + Storage buffer sets both misc flags and SRV+UAV bind flags.
	main, hasCB, _ = d3dBufferDescriptor(driver.GPUBufferDesc{
		Size:  20,
		Usage: driver.GPUBufferIndirect | driver.GPUBufferStorage,
	})
	if hasCB || main.bindFlags != (d3d11BindShaderResource|d3d11BindUnorderedAccess) || main.miscFlags != (d3d11MiscDrawIndirectArgs|d3d11MiscBufferAllowRawViews) || main.byteWidth != 20 {
		t.Fatalf("indirect+storage desc = %+v, hasCB=%v", main, hasCB)
	}

	// Combined Uniform + Indirect buffer splits into shadow CB and main indirect buffer.
	main, hasCB, cb = d3dBufferDescriptor(driver.GPUBufferDesc{
		Size:  20,
		Usage: driver.GPUBufferUniform | driver.GPUBufferIndirect,
	})
	if !hasCB || main.bindFlags != 0 || main.miscFlags != d3d11MiscDrawIndirectArgs || main.byteWidth != 20 {
		t.Fatalf("uniform+indirect mainDesc = %+v, hasCB=%v", main, hasCB)
	}
	if cb.bindFlags != d3d11BindConstantBuffer || cb.byteWidth != 32 {
		t.Fatalf("uniform+indirect cbDesc = %+v", cb)
	}
}

func TestD3D11TextureAndDepthDescriptors(t *testing.T) {
	// Standard color texture with render target + sampled.
	td, srv, rtv, dsv := d3dTexture2DDescriptor(driver.GPUTextureDesc{
		Dimension: driver.GPUDim2D,
		Width:     256,
		Height:    128,
		MipLevels: 4,
		Format:    driver.GPUFormatRGBA8Unorm,
		Usage:     driver.GPUTextureSampled | driver.GPUTextureRenderAttachment,
	})
	if td.format != dxgiFmtR8G8B8A8Unorm || td.bindFlags != (d3d11BindShaderResource|d3d11BindRenderTarget) {
		t.Fatalf("color td = %+v", td)
	}
	if srv.viewDimension != d3d11SRVDimTexture2D || srv.u1 != 4 || rtv.viewDimension != d3d11RTVDimTexture2D || dsv.format != 0 {
		t.Fatalf("color views srv=%+v rtv=%+v dsv=%+v", srv, rtv, dsv)
	}

	// Depth32Float render-attachment only -> DXGI_FORMAT_D32_FLOAT.
	td, srv, rtv, dsv = d3dTexture2DDescriptor(driver.GPUTextureDesc{
		Width:  64,
		Height: 64,
		Format: driver.GPUFormatDepth32Float,
		Usage:  driver.GPUTextureRenderAttachment,
	})
	if td.format != dxgiFmtD32Float || dsv.format != dxgiFmtD32Float || srv.format != 0 || rtv.format != 0 {
		t.Fatalf("depth32 td=%+v srv=%+v dsv=%+v", td, srv, dsv)
	}

	// Sampled depth buffer (shadow map) -> R32_TYPELESS resource, R32_FLOAT SRV, D32_FLOAT DSV.
	td, srv, _, dsv = d3dTexture2DDescriptor(driver.GPUTextureDesc{
		Width:  512,
		Height: 512,
		Format: driver.GPUFormatDepth24Plus,
		Usage:  driver.GPUTextureRenderAttachment | driver.GPUTextureSampled,
	})
	if td.format != dxgiFmtR32Typeless || srv.format != dxgiFmtR32Float || dsv.format != dxgiFmtD32Float {
		t.Fatalf("sampled depth td=%+v srv=%+v dsv=%+v", td, srv, dsv)
	}
	if td.bindFlags != (d3d11BindShaderResource | d3d11BindDepthStencil) {
		t.Fatalf("sampled depth bindFlags = %#x", td.bindFlags)
	}

	// Cube texture -> 6 slices + TEXTURECUBE misc flag + TEXTURECUBE SRV.
	td, srv, _, _ = d3dTexture2DDescriptor(driver.GPUTextureDesc{
		Dimension: driver.GPUDimCube,
		Width:     32,
		Height:    32,
		Format:    driver.GPUFormatRGBA16Float,
		Usage:     driver.GPUTextureSampled,
	})
	if td.arraySize != 6 || td.misc&d3d11MiscTextureCube == 0 || srv.viewDimension != d3d11SRVDimTextureCube {
		t.Fatalf("cube td=%+v srv=%+v", td, srv)
	}
}

func TestD3D11InputLayoutSamplerAndPipelineStates(t *testing.T) {
	// Per-vertex + per-instance vertex buffer layout.
	elems, strides := d3dBuildInputElements([]driver.GPUVertexBufferLayout{
		{
			Stride:   32,
			StepMode: driver.GPUStepVertex,
			Attributes: []driver.GPUVertexAttribute{
				{Location: 0, Offset: 0, Format: driver.GPUVertexFloat32x3},
				{Location: 1, Offset: 12, Format: driver.GPUVertexFloat32x3},
				{Location: 2, Offset: 24, Format: driver.GPUVertexFloat32x2},
			},
		},
		{
			Stride:   16,
			StepMode: driver.GPUStepInstance,
			Attributes: []driver.GPUVertexAttribute{
				{Location: 3, Offset: 0, Format: driver.GPUVertexFloat32x4},
			},
		},
		{
			Stride:     4,
			StepMode:   driver.GPUStepInstance,
			StepRate:   3,
			Attributes: []driver.GPUVertexAttribute{{Location: 4, Format: driver.GPUVertexFloat32}},
		},
	})
	if len(strides) != 3 || strides[0] != 32 || strides[1] != 16 || strides[2] != 4 {
		t.Fatalf("strides = %v, want [32 16 4]", strides)
	}
	if len(elems) != 5 {
		t.Fatalf("elements = %d, want 5", len(elems))
	}
	if elems[4].inputSlotClass != d3d11InputPerInstanceData || elems[4].instanceDataStepRate != 3 {
		t.Errorf("elem[4] = %+v, want a step rate of 3", elems[4])
	}
	if elems[0].semanticName != "TEXCOORD" || elems[0].semanticIndex != 0 || elems[0].format != dxgiFmtR32G32B32Float || elems[0].inputSlotClass != d3d11InputPerVertexData || elems[0].instanceDataStepRate != 0 {
		t.Errorf("elem[0] = %+v", elems[0])
	}
	if elems[3].semanticIndex != 3 || elems[3].inputSlot != 1 || elems[3].format != dxgiFmtR32G32B32A32Float || elems[3].inputSlotClass != d3d11InputPerInstanceData || elems[3].instanceDataStepRate != 1 {
		t.Errorf("elem[3] = %+v", elems[3])
	}

	// Sampler: linear + repeat + anisotropy + shadow comparison.
	sLinear := d3dSamplerDescriptor(driver.GPUSamplerDesc{
		MinFilter:    driver.GPUFilterLinear,
		MagFilter:    driver.GPUFilterLinear,
		MipmapFilter: driver.GPUFilterLinear,
		AddressU:     driver.GPUAddressRepeat,
		AddressV:     driver.GPUAddressMirrorRepeat,
		AddressW:     driver.GPUAddressClampToEdge,
	})
	if sLinear.filter != 0x15 || sLinear.addressU != d3d11AddressWrap || sLinear.addressV != d3d11AddressMirror || sLinear.addressW != d3d11AddressClamp || sLinear.maxAnisotropy != 1 || sLinear.maxLOD != math.MaxFloat32 {
		t.Errorf("sLinear = %+v", sLinear)
	}
	sShadow := d3dSamplerDescriptor(driver.GPUSamplerDesc{
		MinFilter:     driver.GPUFilterLinear,
		MagFilter:     driver.GPUFilterLinear,
		Compare:       driver.GPUCompareLessEqual,
		MaxAnisotropy: 32,
	})
	if sShadow.filter != (0x55|0x80) || sShadow.maxAnisotropy != 16 || sShadow.comparisonFunc != d3d11CompareLessEqual {
		t.Errorf("sShadow = %+v", sShadow)
	}

	// Rasterizer, DepthStencil, and Blend states.
	rs := d3dRasterizerDescriptor(driver.GPUPrimitiveState{
		FrontFace: driver.GPUFrontCCW,
		CullMode:  driver.GPUCullBack,
	}, &driver.GPUDepthStencilState{DepthBias: 2, DepthBiasSlopeScale: 1.5}, 4)
	if rs.cullMode != d3d11CullBack || rs.frontCounterClockwise != 1 || rs.scissorEnable != 1 || rs.multisampleEnable != 1 || rs.depthBias != 2 || rs.slopeScaledDepthBias != 1.5 {
		t.Errorf("rs = %+v", rs)
	}

	dss := d3dDepthStencilDescriptor(&driver.GPUDepthStencilState{
		Format:       driver.GPUFormatDepth32Float,
		DepthWrite:   true,
		DepthCompare: driver.GPUCompareLessEqual,
	})
	if dss.depthEnable != 1 || dss.depthWriteMask != d3d11DepthWriteMaskAll || dss.depthFunc != d3d11CompareLessEqual {
		t.Errorf("dss = %+v", dss)
	}

	bs := d3dBlendDescriptor([]driver.GPUColorTargetState{{
		Format: driver.GPUFormatBGRA8Unorm,
		Blend: &driver.GPUBlendState{
			Color: driver.GPUBlendComponent{SrcFactor: driver.GPUBlendSrcAlpha, DstFactor: driver.GPUBlendOneMinusSrcAlpha, Operation: driver.GPUBlendAdd},
			Alpha: driver.GPUBlendComponent{SrcFactor: driver.GPUBlendSrc, DstFactor: driver.GPUBlendOneMinusDst, Operation: driver.GPUBlendAdd},
		},
	}})
	rt0 := bs.renderTarget[0]
	if rt0.blendEnable != 1 || rt0.srcBlend != d3d11BlendSrcAlpha || rt0.destBlend != d3d11BlendInvSrcAlpha {
		t.Errorf("blend color rt0 = %+v", rt0)
	}
	// Color-only factors in alpha channel must be remapped to alpha equivalents for D3D11.
	if rt0.srcBlendAlpha != d3d11BlendSrcAlpha || rt0.destBlendAlpha != d3d11BlendInvDestAlpha {
		t.Errorf("blend alpha remapping rt0 = %+v", rt0)
	}
}

func TestD3D11BGRASwizzleAndDeviceLostHR(t *testing.T) {
	// 2x2 BGRA with 12-byte row pitch (4 bytes padding per row).
	src := []byte{
		10, 20, 30, 255, 40, 50, 60, 128, 0, 0, 0, 0,
		70, 80, 90, 200, 100, 110, 120, 64, 0, 0, 0, 0,
	}
	dst := make([]byte, 2*2*4)
	d3dSwizzleBGRAtoRGBA(dst, src, 2, 2, 12)
	want := []byte{
		30, 20, 10, 255, 60, 50, 40, 128,
		90, 80, 70, 200, 120, 110, 100, 64,
	}
	if !bytes.Equal(dst, want) {
		t.Fatalf("swizzled = %v, want %v", dst, want)
	}
	if !d3dIsDeviceLostHR(dxgiHRErrDeviceRemoved) || !d3dIsDeviceLostHR(dxgiHRErrDeviceReset) || d3dIsDeviceLostHR(0) {
		t.Errorf("unexpected d3dIsDeviceLostHR results")
	}
	if d3dLostReasonFromHR(dxgiHRErrDeviceRemoved) != driver.GPULostReset {
		t.Errorf("DXGI_ERROR_DEVICE_REMOVED reason mismatch")
	}
	if d3dLostReasonFromHR(winHRErrOutOfMemory) != driver.GPULostOutOfMemory {
		t.Errorf("E_OUTOFMEMORY reason mismatch")
	}
}

// --- Fake native backend for full controller lifecycle, device-loss & release tests ---

type fakeD3DHandle struct {
	kind     string
	sharedID int
	released *int
	alive    *int
	closed   bool
}

func (h *fakeD3DHandle) Release() {
	if h.closed {
		panic("double Release() on " + h.kind)
	}
	h.closed = true
	*h.released++
	*h.alive--
}

type fakeD3D11Ops struct {
	created             int
	released            int
	alive               int
	deviceRemovedHR     uint32
	failNextCreateHR    uint32
	lastCBShadow        []byte
	lastCompiledHLSL    d3dCompiledHLSL
	lastCompiledCompute d3dCompiledComputeHLSL
	executedPasses      int
	executedComputes    int
	executedCopies      int
	execLog             []string
	readbackPixelsOut   []byte
	readbackBufferOut   []byte
	imports             int
	sharedOpens         int
	shared              map[uintptr]int
	keyedMutexBusy      bool
	keyedMutexLog       []string
	featureLevel        uint32
	refuse4x            bool // swap targets have 1 sample, whatever cfg asks for
	refuseHDR           bool // swap targets are sRGB, whatever cfg asks for
	swapAsked           int  // the last swap targets' cfg.SampleCount
}

// fakeSwapTargets are swap targets that say how many samples they have.
type fakeSwapTargets struct {
	*fakeD3DHandle
	samples int
	space   driver.GPUColorSpace
}

func (s *fakeSwapTargets) SurfaceFormat() driver.GPUTextureFormat  { return driver.GPUFormatBGRA8Unorm }
func (s *fakeSwapTargets) SurfaceColorSpace() driver.GPUColorSpace { return s.space }
func (s *fakeSwapTargets) SurfaceSamples() int                     { return s.samples }

func (f *fakeD3D11Ops) alloc(kind string) *fakeD3DHandle {
	f.created++
	f.alive++
	return &fakeD3DHandle{kind: kind, released: &f.released, alive: &f.alive}
}

func (f *fakeD3D11Ops) CreateSwapTargets(w, h uint32, cfg driver.GPUViewConfig) (d3dReleaser, uint32, error) {
	if f.failNextCreateHR != 0 {
		hr := f.failNextCreateHR
		f.failNextCreateHR = 0
		return nil, hr, errors.New("simulated swap creation failure")
	}
	f.swapAsked = cfg.SampleCount
	swap := &fakeSwapTargets{fakeD3DHandle: f.alloc("swap"), samples: max(cfg.SampleCount, 1), space: cfg.ColorSpace}
	if f.refuseHDR {
		swap.space = driver.GPUColorSpaceSRGB
	}
	if f.refuse4x {
		swap.samples = 1
	}
	return swap, 0, nil
}

func (f *fakeD3D11Ops) CreateBuffer(mainDesc d3d11BufferDesc, hasCB bool, cbDesc d3d11BufferDesc, initData, cbShadow []byte) (d3dReleaser, uint32, error) {
	if f.failNextCreateHR != 0 {
		hr := f.failNextCreateHR
		f.failNextCreateHR = 0
		return nil, hr, errors.New("simulated buffer creation failure")
	}
	if hasCB {
		f.lastCBShadow = append([]byte(nil), cbShadow...)
	}
	return f.alloc("buffer"), 0, nil
}

func (f *fakeD3D11Ops) WriteBuffer(buf *d3dTrackedBuffer, offset uint64, data []byte) (uint32, error) {
	if buf.hasCB {
		f.lastCBShadow = append([]byte(nil), buf.cbShadow...)
	}
	return 0, nil
}

func (f *fakeD3D11Ops) CreateTexture(desc driver.GPUTextureDesc, td d3d11Texture2DDesc, srv d3d11SRVDesc, rtv d3d11RTVDesc, dsv d3d11DSVDesc) (d3dReleaser, uint32, error) {
	return f.alloc("texture"), 0, nil
}

func (f *fakeD3D11Ops) WriteTexture(tex *d3dTrackedTexture, dst driver.GPUTextureCopy, data []byte, layout driver.GPUDataLayout) (uint32, error) {
	return 0, nil
}

func (f *fakeD3D11Ops) CreateSampler(desc d3d11SamplerDesc) (d3dReleaser, uint32, error) {
	return f.alloc("sampler"), 0, nil
}

func (f *fakeD3D11Ops) CreatePipeline(desc *driver.GPUPipelineDesc, compiled d3dCompiledHLSL, elements []d3dInputElementSpec, rs d3d11RasterizerDesc, dss d3d11DepthStencilDesc, bs d3d11BlendDesc) (d3dReleaser, driver.GPUErrorCode, uint32, error) {
	f.lastCompiledHLSL = compiled
	return f.alloc("pipeline"), driver.GPUErrorNone, 0, nil
}

func (f *fakeD3D11Ops) CreateComputePipeline(desc *driver.GPUComputePipelineDesc, compiled d3dCompiledComputeHLSL) (d3dReleaser, driver.GPUErrorCode, uint32, error) {
	if f.failNextCreateHR != 0 {
		hr := f.failNextCreateHR
		f.failNextCreateHR = 0
		return nil, driver.GPUErrorFailed, hr, errors.New("simulated compute pipeline creation failure")
	}
	f.lastCompiledCompute = compiled
	return f.alloc("compute-pipeline"), driver.GPUErrorNone, 0, nil
}

func (f *fakeD3D11Ops) ExecuteCopy(cp driver.GPUCopyOp, lookup *d3dPassLookup) (uint32, error) {
	f.executedCopies++
	f.execLog = append(f.execLog, fmt.Sprintf("copy:%d->%d@%d", cp.SrcID, cp.DstID, cp.PassIndex))
	return 0, nil
}

func (f *fakeD3D11Ops) ExecutePass(pass driver.GPUPass, swap d3dReleaser, swapW, swapH uint32, lookup *d3dPassLookup) (bool, uint32, error) {
	f.executedPasses++
	f.execLog = append(f.execLog, fmt.Sprintf("pass:%s", pass.Label))
	drewSwap := false
	for _, ca := range pass.ColorAttachments {
		if ca.Texture == 0 {
			drewSwap = true
		}
	}
	return drewSwap, 0, nil
}

func (f *fakeD3D11Ops) ExecuteComputePass(pass driver.GPUPass, lookup *d3dPassLookup) (uint32, error) {
	f.executedComputes++
	f.execLog = append(f.execLog, fmt.Sprintf("compute:%s", pass.Label))
	return 0, nil
}

func (f *fakeD3D11Ops) ReadTexture(swap d3dReleaser, swapW, swapH uint32, tex *d3dTrackedTexture, region driver.GPUTextureRegion, surface bool) ([]byte, uint32, error) {
	return append([]byte(nil), f.readbackPixelsOut...), 0, nil
}

func (f *fakeD3D11Ops) ReadBuffer(buf *d3dTrackedBuffer, offset, size uint64) ([]byte, uint32, error) {
	if f.readbackBufferOut != nil {
		return append([]byte(nil), f.readbackBufferOut...), 0, nil
	}
	logical := d3dBufferLogicalSize(buf)
	if size == 0 && offset <= logical {
		size = logical - offset
	}
	return make([]byte, size), 0, nil
}

func (f *fakeD3D11Ops) FeatureLevel() uint32 {
	if f.featureLevel == 0 {
		return d3dFeatureLevel11_0
	}
	return f.featureLevel
}

func (f *fakeD3D11Ops) ImportTexture(desc driver.GPUExternalTextureDesc) (d3dReleaser, d3d11Texture2DDesc, uint32, error) {
	f.imports++
	if f.shared == nil {
		f.shared = map[uintptr]int{}
	}
	sid, ok := f.shared[desc.Handle]
	if !ok {
		f.sharedOpens++
		sid = f.sharedOpens
		f.shared[desc.Handle] = sid
	}
	h := f.alloc("imported texture")
	h.sharedID = sid
	return h, d3d11Texture2DDesc{width: desc.Width, height: desc.Height, mipLevels: 1, arraySize: 1}, 0, nil
}

func (f *fakeD3D11Ops) EndImportBatch() {
	clear(f.shared)
}

func (f *fakeD3D11Ops) AcquireKeyedMutex(tex *d3dTrackedTexture, key uint64, timeoutMS uint32) (uint32, error) {
	if f.keyedMutexBusy {
		return d3dKeyedMutexWaitTimeout, nil
	}
	f.keyedMutexLog = append(f.keyedMutexLog, fmt.Sprintf("acquire %d:%d", tex.id, key))
	return 0, nil
}

func (f *fakeD3D11Ops) ReleaseKeyedMutex(tex *d3dTrackedTexture, key uint64) {
	f.keyedMutexLog = append(f.keyedMutexLog, fmt.Sprintf("release %d:%d", tex.id, key))
}

func (f *fakeD3D11Ops) DeviceRemovedReason() uint32 {
	return f.deviceRemovedHR
}

func TestD3D11ControllerLifecycleDeviceRemovedAndRelease(t *testing.T) {
	const meshWGSL = `
struct Camera { mvp: mat4x4<f32>, }
@group(0) @binding(0) var<uniform> cam: Camera;
@group(0) @binding(1) var tex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;

struct VIn { @location(0) pos: vec3<f32>, @location(1) uv: vec2<f32>, }
struct VOut { @builtin(position) pos: vec4<f32>, @location(0) uv: vec2<f32>, }

@vertex fn vs_main(in: VIn) -> VOut {
	var out: VOut;
	out.pos = cam.mvp * vec4<f32>(in.pos, 1.0);
	out.uv = in.uv;
	return out;
}
@fragment fn fs_main(in: VOut) -> @location(0) vec4<f32> {
	return textureSample(tex, samp, in.uv);
}
`
	compiled, err := wgsl.CompilePipeline(meshWGSL)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}

	ops := &fakeD3D11Ops{readbackPixelsOut: []byte{255, 0, 0, 255}}
	var events []*driver.GPUEvent
	ctrl := newD3DGPUController(ops, func(ev *driver.GPUEvent) {
		events = append(events, ev)
	})

	// 1. Mount & configure -> GPUEventDeviceReady (gen 1, BGRA8Unorm).
	ctrl.Configure(driver.GPUViewConfig{DepthFormat: driver.GPUFormatDepth32Float, SampleCount: 1})
	if !ctrl.MountOrResize(100, 80) {
		t.Fatal("initial MountOrResize failed")
	}
	if len(events) != 1 || events[0].Kind != driver.GPUEventDeviceReady || events[0].Generation != 1 ||
		events[0].Width != 100 || events[0].Height != 80 || events[0].SurfaceFormat != driver.GPUFormatBGRA8Unorm {
		t.Fatalf("mount events = %+v", events)
	}
	if ops.alive != 1 {
		t.Fatalf("alive after mount = %d, want 1", ops.alive)
	}

	// 2. Resize -> old swap released, new swap created, GPUEventResize emitted.
	if !ctrl.MountOrResize(200, 160) {
		t.Fatal("resize MountOrResize failed")
	}
	if len(events) != 2 || events[1].Kind != driver.GPUEventResize || events[1].Width != 200 || events[1].Height != 160 {
		t.Fatalf("resize event = %+v", events[1])
	}
	if ops.alive != 1 || ops.released != 1 {
		t.Fatalf("after resize alive=%d released=%d, want 1, 1", ops.alive, ops.released)
	}

	// 3. Off-commit frame creating buffer (20B uniform -> 32B shadow CB), texture, sampler, pipeline, pass & readback.
	drew := ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{Size: 20, Usage: driver.GPUBufferUniform | driver.GPUBufferCopyDst, Data: []byte{1, 2, 3, 4}}},
			{Kind: driver.GPUOpWriteBuffer, ID: 1, Offset: 4, Data: []byte{5, 6, 7, 8}},
			{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: 4, Height: 4, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureSampled | driver.GPUTextureCopyDst}},
			{Kind: driver.GPUOpCreateSampler, ID: 3, Sampler: &driver.GPUSamplerDesc{MinFilter: driver.GPUFilterLinear, MagFilter: driver.GPUFilterLinear}},
			{Kind: driver.GPUOpCreateBindGroupLayout, ID: 4, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{}},
			{Kind: driver.GPUOpCreateBindGroup, ID: 5, BindGroup: &driver.GPUBindGroupDesc{Layout: 4, Entries: []driver.GPUBindGroupEntry{
				{Binding: 0, Buffer: 1}, {Binding: 1, Texture: 2}, {Binding: 2, Sampler: 3},
			}}},
			{Kind: driver.GPUOpCreatePipeline, ID: 6, Pipeline: &driver.GPUPipelineDesc{
				Vertex:   driver.GPUShaderStage{IR: compiled.IR, EntryPoint: "vs_main"},
				Fragment: driver.GPUShaderStage{IR: compiled.IR, EntryPoint: "fs_main"},
				VertexBuffers: []driver.GPUVertexBufferLayout{{
					Stride: 20,
					Attributes: []driver.GPUVertexAttribute{
						{Location: 0, Offset: 0, Format: driver.GPUVertexFloat32x3},
						{Location: 1, Offset: 12, Format: driver.GPUVertexFloat32x2},
					},
				}},
			}},
			{Kind: driver.GPUOpReadTexture, ReadbackID: 99, ReadbackSurface: true},
		},
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}},
		}},
		Present: true,
	})
	if !drew || ops.executedPasses != 1 {
		t.Fatalf("drew=%v executedPasses=%d", drew, ops.executedPasses)
	}
	if len(ops.lastCBShadow) != 32 || !bytes.Equal(ops.lastCBShadow[:8], []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("constant buffer 16-byte aligned shadow = %v", ops.lastCBShadow)
	}
	if !strings.Contains(ops.lastCompiledHLSL.VertexSource, "register(b0)") || !strings.Contains(ops.lastCompiledHLSL.PixelSource, ".Sample(") {
		t.Fatalf("HLSL compilation mismatch: VS=%s PS=%s", ops.lastCompiledHLSL.VertexSource, ops.lastCompiledHLSL.PixelSource)
	}
	// Check readback event delivered.
	if len(events) != 3 || events[2].Kind != driver.GPUEventReadback || events[2].ReadbackID != 99 || !bytes.Equal(events[2].Pixels, []byte{255, 0, 0, 255}) {
		t.Fatalf("readback event = %+v", events[2])
	}
	// 5 alive handles: swap, buffer, texture, sampler, pipeline.
	if ops.alive != 5 {
		t.Fatalf("alive resources = %d, want 5", ops.alive)
	}

	// 4. Simulate DXGI_ERROR_DEVICE_REMOVED during next frame submission.
	ops.deviceRemovedHR = dxgiHRErrDeviceRemoved
	if ctrl.Submit(driver.GPUFrame{Generation: 1, Present: true}) {
		t.Fatal("Submit after device removal must not report drewSwap=true")
	}
	if ops.alive != 0 {
		t.Fatalf("alive resources after DXGI_ERROR_DEVICE_REMOVED = %d, want 0 (all COM objects must be released)", ops.alive)
	}
	last := events[len(events)-1]
	if last.Kind != driver.GPUEventDeviceLost || last.Generation != 1 || last.LostReason != driver.GPULostReset {
		t.Fatalf("device lost event = %+v", last)
	}

	// 5. Stale-generation frame while lost must be rejected and fail any pending readback cleanly.
	ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Ops:        []driver.GPUResourceOp{{Kind: driver.GPUOpReadTexture, ReadbackID: 100, ReadbackSurface: true}},
	})
	last = events[len(events)-1]
	if last.Kind != driver.GPUEventReadback || last.ReadbackID != 100 || last.Message == "" {
		t.Fatalf("stale readback error event = %+v", last)
	}

	// 6. Device recovery -> generation bumps to 2, GPUEventDeviceReady emitted.
	ops.deviceRemovedHR = 0
	if !ctrl.Recover() {
		t.Fatal("Recover failed")
	}
	last = events[len(events)-1]
	if last.Kind != driver.GPUEventDeviceReady || last.Generation != 2 || last.Width != 200 || last.Height != 160 {
		t.Fatalf("recovery event = %+v", last)
	}
	if ops.alive != 1 {
		t.Fatalf("alive after recovery = %d, want 1", ops.alive)
	}

	// 7. Create a buffer on generation 2 and unmount (Release) -> every single handle released, zero leaks.
	ctrl.Submit(driver.GPUFrame{
		Generation: 2,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 10, Buffer: &driver.GPUBufferDesc{Size: 64, Usage: driver.GPUBufferVertex}},
		},
	})
	if ops.alive != 2 {
		t.Fatalf("alive before unmount = %d, want 2", ops.alive)
	}
	ctrl.Release()
	ctrl.Release() // idempotent
	if ops.alive != 0 || ops.created != ops.released {
		t.Fatalf("leak on unmount: created=%d released=%d alive=%d", ops.created, ops.released, ops.alive)
	}
}

func TestD3D11ResolveBindingHelper(t *testing.T) {
	var bound [8]*d3dTrackedBindGroup
	bound[1] = &d3dTrackedBindGroup{
		id: 50,
		entries: map[uint32]driver.GPUBindGroupEntry{
			2: {Binding: 2, Texture: 77},
		},
	}
	e, ok := d3dResolveBinding(d3dRegisterBinding{Group: 1, Binding: 2, Kind: shaderir.BindingTexture, Register: 0}, bound)
	if !ok || e.Texture != 77 {
		t.Fatalf("d3dResolveBinding = %+v, %v", e, ok)
	}
	if _, ok := d3dResolveBinding(d3dRegisterBinding{Group: 0, Binding: 0, Kind: shaderir.BindingUniformBuffer, Register: 0}, bound); ok {
		t.Fatal("expected unbound group 0 to return false")
	}
	if !d3dIsSRVBinding(shaderir.BindingTexture) || !d3dIsSRVBinding(shaderir.BindingStorageBufferRead) || d3dIsSRVBinding(shaderir.BindingSampler) {
		t.Fatal("unexpected d3dIsSRVBinding results")
	}
}

func TestD3D11ControllerReconfigureAndMultiReadbackDeviceLoss(t *testing.T) {
	ops := &fakeD3D11Ops{}
	var events []*driver.GPUEvent
	ctrl := newD3DGPUController(ops, func(ev *driver.GPUEvent) {
		events = append(events, ev)
	})
	ctrl.Configure(driver.GPUViewConfig{DepthFormat: driver.GPUFormatUndefined, SampleCount: 1})
	if !ctrl.MountOrResize(64, 64) {
		t.Fatal("initial MountOrResize failed")
	}
	if ops.created != 1 || ops.released != 0 || ops.alive != 1 {
		t.Fatalf("after mount: created=%d released=%d alive=%d", ops.created, ops.released, ops.alive)
	}
	// Reconfiguring DepthFormat at the same pixel size must recreate swap targets without emitting a spurious resize event.
	ctrl.Configure(driver.GPUViewConfig{DepthFormat: driver.GPUFormatDepth32Float, SampleCount: 4})
	if !ctrl.MountOrResize(64, 64) {
		t.Fatal("reconfigure MountOrResize failed")
	}
	if ops.created != 2 || ops.released != 1 || ops.alive != 1 {
		t.Fatalf("after reconfigure: created=%d released=%d alive=%d, want 2/1/1", ops.created, ops.released, ops.alive)
	}
	if len(events) != 1 || events[0].Kind != driver.GPUEventDeviceReady {
		t.Fatalf("unexpected events on same-size reconfigure: %+v", events)
	}

	// Device loss mid-readback must fail ALL pending readbacks in the frame, not just the first.
	lostOps := &fakeReadbackLossOps{fakeD3D11Ops: fakeD3D11Ops{}}
	events = nil
	ctrl2 := newD3DGPUController(lostOps, func(ev *driver.GPUEvent) {
		events = append(events, ev)
	})
	if !ctrl2.MountOrResize(16, 16) {
		t.Fatal("ctrl2 mount failed")
	}
	ctrl2.Submit(driver.GPUFrame{
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpReadTexture, ReadbackID: 11, ReadbackSurface: true},
			{Kind: driver.GPUOpReadTexture, ReadbackID: 12, ReadbackSurface: true},
		},
	})
	var failedIDs []uint64
	for _, ev := range events {
		if ev.Kind == driver.GPUEventReadback && ev.Message != "" {
			failedIDs = append(failedIDs, ev.ReadbackID)
		}
	}
	if len(failedIDs) != 2 || failedIDs[0] != 11 || failedIDs[1] != 12 {
		t.Fatalf("failed readback IDs = %v, want [11 12] (events=%+v)", failedIDs, events)
	}
	ctrl.Release()
	ctrl2.Release()
}

type fakeReadbackLossOps struct {
	fakeD3D11Ops
}

func (f *fakeReadbackLossOps) ReadTexture(swap d3dReleaser, swapW, swapH uint32, tex *d3dTrackedTexture, region driver.GPUTextureRegion, surface bool) ([]byte, uint32, error) {
	return nil, dxgiHRErrDeviceRemoved, errors.New("simulated readback device removed")
}

func TestD3D11ExternalSRVDescriptor(t *testing.T) {
	nv12 := d3d11Texture2DDesc{width: 64, height: 35, mipLevels: 1, arraySize: 1, format: dxgiFmtNV12, sampleCount: 1, bindFlags: d3d11BindShaderResource, misc: d3d11MiscSharedNTHandle | d3d11MiscSharedKeyedMutex}
	for _, tc := range []struct {
		name  string
		td    d3d11Texture2DDesc
		ext   driver.GPUExternalTextureDesc
		want  uint32
		fails bool
	}{
		{"NV12 luma", nv12, driver.GPUExternalTextureDesc{Width: 64, Height: 35, Format: driver.GPUFormatR8Unorm}, dxgiFmtR8Unorm, false},
		{"NV12 chroma rounds up", nv12, driver.GPUExternalTextureDesc{Width: 32, Height: 18, Plane: 1, Format: driver.GPUFormatRG8Unorm, KeyedMutex: true}, dxgiFmtR8G8Unorm, false},
		{"P010 chroma", d3d11Texture2DDesc{width: 8, height: 8, arraySize: 1, format: dxgiFmtP010, bindFlags: d3d11BindShaderResource}, driver.GPUExternalTextureDesc{Width: 4, Height: 4, Plane: 1, Format: driver.GPUFormatRG16Unorm}, dxgiFmtR16G16Unorm, false},
		{"BGRA", d3d11Texture2DDesc{width: 8, height: 8, arraySize: 1, format: dxgiFmtB8G8R8A8Unorm, bindFlags: d3d11BindShaderResource}, driver.GPUExternalTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatBGRA8Unorm}, dxgiFmtB8G8R8A8Unorm, false},
		{"wrong plane format", nv12, driver.GPUExternalTextureDesc{Width: 32, Height: 18, Plane: 1, Format: driver.GPUFormatR8Unorm}, 0, true},
		{"wrong size", nv12, driver.GPUExternalTextureDesc{Width: 64, Height: 36, Format: driver.GPUFormatR8Unorm}, 0, true},
		{"plane of a single-plane texture", d3d11Texture2DDesc{width: 8, height: 8, arraySize: 1, format: dxgiFmtR8Unorm, bindFlags: d3d11BindShaderResource}, driver.GPUExternalTextureDesc{Width: 8, Height: 8, Plane: 1, Format: driver.GPUFormatR8Unorm}, 0, true},
		{"array", d3d11Texture2DDesc{width: 8, height: 8, arraySize: 4, format: dxgiFmtNV12, bindFlags: d3d11BindShaderResource}, driver.GPUExternalTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatR8Unorm}, 0, true},
		{"not a shader resource", d3d11Texture2DDesc{width: 8, height: 8, arraySize: 1, format: dxgiFmtNV12}, driver.GPUExternalTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatR8Unorm}, 0, true},
		{"no keyed mutex", d3d11Texture2DDesc{width: 8, height: 8, arraySize: 1, format: dxgiFmtNV12, bindFlags: d3d11BindShaderResource}, driver.GPUExternalTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatR8Unorm, KeyedMutex: true}, 0, true},
	} {
		srv, err := d3dExternalSRVDescriptor(tc.td, tc.ext)
		if tc.fails {
			if err == nil {
				t.Errorf("%s: no error, srv %+v", tc.name, srv)
			}
			continue
		}
		if err != nil || srv.format != tc.want || srv.viewDimension != d3d11SRVDimTexture2D || srv.u1 != 1 {
			t.Errorf("%s: srv %+v, err %v", tc.name, srv, err)
		}
	}
}

func TestD3D11Texture3DDescriptorAndLimits(t *testing.T) {
	if lim := d3d11Limits(); lim.MaxTextureDimension3D != 2048 {
		t.Fatalf("d3d11Limits().MaxTextureDimension3D = %d, want 2048", lim.MaxTextureDimension3D)
	}
	if feat := d3d11Features(); !feat.Texture3D {
		t.Fatal("d3d11Features().Texture3D = false, want true")
	}
	desc := driver.GPUTextureDesc{
		Dimension: driver.GPUDim3D,
		Width:     16,
		Height:    8,
		Depth:     4,
		MipLevels: 3,
		Format:    driver.GPUFormatRGBA8Unorm,
		Usage:     driver.GPUTextureSampled | driver.GPUTextureRenderAttachment,
	}
	td3, srv, rtv := d3dTexture3DDescriptor(desc)
	if td3.width != 16 || td3.height != 8 || td3.depth != 4 || td3.mipLevels != 3 || td3.format != dxgiFmtR8G8B8A8Unorm {
		t.Fatalf("d3dTexture3DDescriptor td3 = %+v", td3)
	}
	if srv.viewDimension != d3d11SRVDimTexture3D || srv.u0 != 0 || srv.u1 != 3 {
		t.Fatalf("d3dTexture3DDescriptor srv = %+v", srv)
	}
	if rtv.viewDimension != d3d11RTVDimTexture3D || rtv.u2 != 4 {
		t.Fatalf("d3dTexture3DDescriptor rtv = %+v", rtv)
	}
	_, srv2, _, _ := d3dTexture2DDescriptor(desc)
	if srv2.viewDimension != d3d11SRVDimTexture3D {
		t.Fatalf("d3dTexture2DDescriptor(Dim3D) srv = %+v, want d3d11SRVDimTexture3D", srv2)
	}
}

func TestD3D11ControllerImportsTexturesAndHoldsKeyedMutexWhileDrawing(t *testing.T) {
	ops := &fakeD3D11Ops{}
	var errs []string
	ctrl := newD3DGPUController(ops, func(ev *driver.GPUEvent) {
		if ev.Kind == driver.GPUEventError {
			errs = append(errs, ev.Message)
		}
	})
	if !ctrl.MountOrResize(16, 16) {
		t.Fatal("mount failed")
	}
	luma := &driver.GPUExternalTextureDesc{Kind: driver.GPUExternalD3D11Shared, Width: 16, Height: 16, Format: driver.GPUFormatR8Unorm, Handle: 0x40, KeyedMutex: true, AcquireKey: 1, ReleaseKey: 0}
	chroma := &driver.GPUExternalTextureDesc{Kind: driver.GPUExternalD3D11Shared, Width: 8, Height: 8, Plane: 1, Format: driver.GPUFormatRG8Unorm, Handle: 0x40, KeyedMutex: true, AcquireKey: 1, ReleaseKey: 0}
	pass := driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}},
		Commands:         []driver.GPUCommand{{Kind: driver.GPUCmdSetBindGroup, ID: 3}, {Kind: driver.GPUCmdDraw, U0: 3}},
	}
	ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpImportTexture, ID: 1, External: luma},
			{Kind: driver.GPUOpImportTexture, ID: 2, External: chroma},
			{Kind: driver.GPUOpCreateBindGroup, ID: 3, BindGroup: &driver.GPUBindGroupDesc{Entries: []driver.GPUBindGroupEntry{{Binding: 0, Texture: 1}, {Binding: 1, Texture: 2}}}},
			// Writes to an imported texture are dropped.
			{Kind: driver.GPUOpWriteTexture, ID: 1, Data: []byte{1}},
		},
		Passes:  []driver.GPUPass{pass},
		Present: true,
	})
	if ops.imports != 2 || ctrl.textures[1].external == nil || ctrl.textures[2].desc.Format != driver.GPUFormatRG8Unorm {
		t.Fatalf("imports = %d, textures = %+v", ops.imports, ctrl.textures)
	}
	// Both planes share one handle, so its mutex is taken once, around the pass.
	if len(ops.keyedMutexLog) != 2 || !strings.HasPrefix(ops.keyedMutexLog[0], "acquire ") || !strings.HasSuffix(ops.keyedMutexLog[0], ":1") || !strings.HasSuffix(ops.keyedMutexLog[1], ":0") {
		t.Fatalf("keyed mutex log = %v", ops.keyedMutexLog)
	}
	// A frame that does not bind them leaves the mutex alone.
	ops.keyedMutexLog = nil
	ctrl.Submit(driver.GPUFrame{Generation: 1, Passes: []driver.GPUPass{{ColorAttachments: pass.ColorAttachments}}, Present: true})
	if len(ops.keyedMutexLog) != 0 {
		t.Fatalf("keyed mutex log without bindings = %v", ops.keyedMutexLog)
	}
	// A mutex the decoder keeps is reported, and not released.
	ops.keyedMutexBusy = true
	ctrl.Submit(driver.GPUFrame{Generation: 1, Passes: []driver.GPUPass{pass}, Present: true})
	if len(errs) != 1 || !strings.Contains(errs[0], "keyed mutex") || len(ops.keyedMutexLog) != 0 {
		t.Fatalf("busy mutex errors = %v, log = %v", errs, ops.keyedMutexLog)
	}
	// Destroying both releases what the imports opened.
	ctrl.Submit(driver.GPUFrame{Generation: 1, Ops: []driver.GPUResourceOp{{Kind: driver.GPUOpDestroyTexture, ID: 1}, {Kind: driver.GPUOpDestroyTexture, ID: 2}}})
	if ops.alive != 1 || len(ctrl.textures) != 0 {
		t.Fatalf("alive after destroying imports = %d (want the swap chain only), textures = %v", ops.alive, ctrl.textures)
	}
	ctrl.Release()
	if ops.alive != 0 {
		t.Fatalf("leak: alive = %d", ops.alive)
	}
}

// fakeD3DCUDAOps reports a CUDA device driving the device and records the imports it is handed.
type fakeD3DCUDAOps struct {
	fakeD3D11Ops
	cuda         bool
	handled      []driver.GPUExternalTextureDesc
	poolReleases int
}

func (f *fakeD3DCUDAOps) SupportsCUDAImport() bool { return f.cuda }
func (f *fakeD3DCUDAOps) ReleaseCUDAPool()         { f.poolReleases++ }

func (f *fakeD3DCUDAOps) ImportTexture(desc driver.GPUExternalTextureDesc) (d3dReleaser, d3d11Texture2DDesc, uint32, error) {
	f.handled = append(f.handled, desc)
	return f.fakeD3D11Ops.ImportTexture(desc)
}

func TestD3D11ControllerReportsAndImportsCUDAPlanes(t *testing.T) {
	for _, driven := range []bool{false, true} {
		ops := &fakeD3DCUDAOps{cuda: driven}
		var ready *driver.GPUEvent
		ctrl := newD3DGPUController(ops, func(ev *driver.GPUEvent) {
			if ev.Kind == driver.GPUEventDeviceReady {
				ready = ev
			}
		})
		if !ctrl.MountOrResize(16, 16) || ready == nil {
			t.Fatal("mount failed")
		}
		if ready.Features.ImportCUDA != driven || !ready.Features.ImportD3D11Shared {
			t.Fatalf("CUDA driving the device = %v: features %+v", driven, ready.Features)
		}
		if !driven {
			ctrl.Release()
			continue
		}
		plane := &driver.GPUExternalTextureDesc{Kind: driver.GPUExternalCUDA, Width: 8, Height: 4, Format: driver.GPUFormatRG8Unorm, CUDAContext: 0xc0, DevicePtr: 0x7000_0000, Pitch: 256}
		ctrl.Submit(driver.GPUFrame{Generation: 1, Ops: []driver.GPUResourceOp{{Kind: driver.GPUOpImportTexture, ID: 1, External: plane}}})
		if len(ops.handled) != 1 || ops.handled[0].DevicePtr != plane.DevicePtr || ops.handled[0].Pitch != 256 || ops.handled[0].CUDAContext != 0xc0 {
			t.Fatalf("imports handed to the device = %+v", ops.handled)
		}
		if tex := ctrl.textures[1]; tex == nil || tex.external == nil || tex.external.KeyedMutex || tex.desc.Format != driver.GPUFormatRG8Unorm {
			t.Fatalf("texture = %+v", ctrl.textures[1])
		}
		ctrl.Release()
		if ops.alive != 0 || ops.poolReleases != 1 {
			t.Fatalf("leak: alive = %d, pool released %d times", ops.alive, ops.poolReleases)
		}
	}
}

// TestD3D11ImportedTextureRecycledHandleOpensFreshResource verifies that shared-handle deduplication is scoped to one Submit: when a frame destroys the previous imports and imports a new shared texture whose Windows NT handle value was recycled, phase 1 opens a fresh resource rather than reusing the old texture's cached entry (which is only destroyed in phase 5), and keyed-mutex acquisition does not alias distinct import batches.
func TestD3D11ImportedTextureRecycledHandleOpensFreshResource(t *testing.T) {
	ops := &fakeD3D11Ops{}
	ctrl := newD3DGPUController(ops, nil)
	if !ctrl.MountOrResize(16, 16) {
		t.Fatal("mount failed")
	}
	const recycledHandle = uintptr(0x40)
	luma := &driver.GPUExternalTextureDesc{Kind: driver.GPUExternalD3D11Shared, Width: 16, Height: 16, Format: driver.GPUFormatR8Unorm, Handle: recycledHandle, KeyedMutex: true, AcquireKey: 1, ReleaseKey: 1}
	chroma := &driver.GPUExternalTextureDesc{Kind: driver.GPUExternalD3D11Shared, Width: 8, Height: 8, Plane: 1, Format: driver.GPUFormatRG8Unorm, Handle: recycledHandle, KeyedMutex: true, AcquireKey: 1, ReleaseKey: 1}

	// Frame 1: both planes imported in the same Submit share one opened resource.
	ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpImportTexture, ID: 1, External: luma},
			{Kind: driver.GPUOpImportTexture, ID: 2, External: chroma},
		},
	})
	h1 := ctrl.textures[1].handle.(*fakeD3DHandle)
	h2 := ctrl.textures[2].handle.(*fakeD3DHandle)
	if ops.sharedOpens != 1 || h1.sharedID != 1 || h2.sharedID != 1 {
		t.Fatalf("frame 1 shared opens=%d, ids=(%d,%d), want 1 and (1,1)", ops.sharedOpens, h1.sharedID, h2.sharedID)
	}
	if len(ops.shared) != 0 {
		t.Fatalf("per-submit shared map was not cleared after frame 1: %v", ops.shared)
	}

	// Frame 2: destroys frame 1's textures (phase 5) while importing frame 2's planes under the recycled handle value (phase 1).
	// Also bind texture 1 (still alive during phases 2-3) alongside texture 3 to confirm keyed mutexes are not aliased across batches.
	pass := driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}},
		Commands:         []driver.GPUCommand{{Kind: driver.GPUCmdSetBindGroup, ID: 10}, {Kind: driver.GPUCmdDraw, U0: 3}},
	}
	ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpDestroyTexture, ID: 1},
			{Kind: driver.GPUOpDestroyTexture, ID: 2},
			{Kind: driver.GPUOpImportTexture, ID: 3, External: luma},
			{Kind: driver.GPUOpImportTexture, ID: 4, External: chroma},
			{Kind: driver.GPUOpCreateBindGroup, ID: 10, BindGroup: &driver.GPUBindGroupDesc{Entries: []driver.GPUBindGroupEntry{{Binding: 0, Texture: 1}, {Binding: 1, Texture: 3}, {Binding: 2, Texture: 4}}}},
		},
		Passes: []driver.GPUPass{pass},
	})
	h3 := ctrl.textures[3].handle.(*fakeD3DHandle)
	h4 := ctrl.textures[4].handle.(*fakeD3DHandle)
	if ops.sharedOpens != 2 || h3.sharedID != 2 || h4.sharedID != 2 {
		t.Fatalf("frame 2 shared opens=%d, ids=(%d,%d), want 2 and (2,2)", ops.sharedOpens, h3.sharedID, h4.sharedID)
	}
	if ctrl.textures[1] != nil || ctrl.textures[2] != nil {
		t.Fatalf("frame 1 textures survived deferred destroy")
	}
	// Textures 1 (batch 1) and 3/4 (batch 2) must each acquire and release their own keyed mutex (2 acquires + 2 releases).
	if len(ops.keyedMutexLog) != 4 {
		t.Fatalf("keyed mutex log = %v, want 4 entries (two distinct batches)", ops.keyedMutexLog)
	}
	ctrl.Release()
	if ops.alive != 0 {
		t.Fatalf("leak: alive = %d", ops.alive)
	}
}

func TestD3DGPUCopyPassInterleavedOrder(t *testing.T) {
	ops := &fakeD3D11Ops{}
	ctrl := newD3DGPUController(ops, nil)
	if !ctrl.MountOrResize(16, 16) {
		t.Fatal("mount failed")
	}
	ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Copies: []driver.GPUCopyOp{
			{Kind: driver.GPUCopyBufferToBuffer, PassIndex: 0, SrcID: 1, DstID: 2, Size: 16},
			{Kind: driver.GPUCopyTextureToTexture, PassIndex: 1, SrcID: 10, DstID: 11, Width: 8, Height: 8, Layers: 1},
			{Kind: driver.GPUCopyTextureToTexture, PassIndex: 2, SrcID: 12, DstID: 13, Width: 8, Height: 8, Layers: 1},
		},
		Passes: []driver.GPUPass{
			{Label: "p0"},
			{Label: "p1"},
		},
	})
	want := []string{
		"copy:1->2@0",
		"pass:p0",
		"copy:10->11@1",
		"pass:p1",
		"copy:12->13@2",
	}
	if !slices.Equal(ops.execLog, want) {
		t.Fatalf("execLog = %v, want %v", ops.execLog, want)
	}
	ctrl.Release()
	if ops.alive != 0 {
		t.Fatalf("leak: alive = %d", ops.alive)
	}
}

type fakeD3D11OpsWithAdapter struct {
	*fakeD3D11Ops
	adapter driver.GPUAdapterInfo
}

func (f *fakeD3D11OpsWithAdapter) AdapterInfo() driver.GPUAdapterInfo { return f.adapter }

func TestDXGIVendorNameAndAdapterPropagation(t *testing.T) {
	for _, tc := range []struct {
		id   uint32
		want string
	}{
		{0, ""},
		{0x10DE, "NVIDIA"},
		{0x1002, "AMD"},
		{0x8086, "Intel"},
		{0x1414, "Microsoft"},
		{0x5143, "Qualcomm"},
		{0x1234, "0x1234"},
	} {
		if got := dxgiVendorName(tc.id); got != tc.want {
			t.Errorf("dxgiVendorName(0x%04x) = %q, want %q", tc.id, got, tc.want)
		}
	}

	input := driver.GPUAdapterInfo{Vendor: "NVIDIA", Description: "NVIDIA GeForce RTX 4090"}
	ops := &fakeD3D11OpsWithAdapter{fakeD3D11Ops: &fakeD3D11Ops{}, adapter: input}
	var ready *driver.GPUEvent
	ctrl := newD3DGPUController(ops, func(ev *driver.GPUEvent) {
		if ev.Kind == driver.GPUEventDeviceReady {
			ready = ev
		}
	})
	if !ctrl.MountOrResize(64, 64) {
		t.Fatal("MountOrResize failed")
	}
	want := input
	want.API = driver.GPUAPIDirect3D11
	if ready == nil || ready.Adapter != want {
		t.Fatalf("ready Adapter = %+v, want %+v", ready, want)
	}
	ctrl.Release()
}

func TestD3D11TimestampDurationConversion(t *testing.T) {
	if got := d3dTimestampDuration(100, 1100, 1_000_000, false); got != time.Millisecond {
		t.Fatalf("d3dTimestampDuration(1000 ticks @ 1MHz) = %v, want 1ms", got)
	}
	if got := d3dTimestampDuration(100, 1100, 1_000_000, true); got != 0 {
		t.Fatalf("d3dTimestampDuration(disjoint=true) = %v, want 0", got)
	}
	if got := d3dTimestampDuration(500, 500, 1_000_000, false); got != 0 {
		t.Fatalf("d3dTimestampDuration(equal) = %v, want 0", got)
	}
	if got := d3dTimestampDuration(500, 400, 1_000_000, false); got != 0 {
		t.Fatalf("d3dTimestampDuration(backwards) = %v, want 0", got)
	}
	if got := d3dTimestampDuration(0, 10, 0, false); got != 0 {
		t.Fatalf("d3dTimestampDuration(freq=0) = %v, want 0", got)
	}
	if got := d3dTimestampDuration(0, 1, 10_000_000_000, false); got != time.Nanosecond {
		t.Fatalf("d3dTimestampDuration(sub-ns non-zero tick) = %v, want 1ns", got)
	}
}

type fakeD3DTimestampOps struct {
	fakeD3D11Ops
	supported  bool
	ready      bool
	disjoint   bool
	freq       uint64
	tickStep   uint64
	nextTick   uint64
	aliveQuery int
	pollCalls  int
}

type fakeD3DQueryHandle struct {
	ops      *fakeD3DTimestampOps
	tick     uint64
	released bool
}

func (h *fakeD3DQueryHandle) Release() {
	if !h.released {
		h.released = true
		h.ops.aliveQuery--
	}
}

func (f *fakeD3DTimestampOps) SupportsTimestampQueries() bool { return f.supported }

func (f *fakeD3DTimestampOps) BeginTimestampFrame() (d3dReleaser, error) {
	f.aliveQuery++
	return &fakeD3DQueryHandle{ops: f}, nil
}

func (f *fakeD3DTimestampOps) EndTimestampFrame(d3dReleaser) {}

func (f *fakeD3DTimestampOps) WriteTimestamp() (d3dReleaser, error) {
	f.aliveQuery++
	f.nextTick += max(f.tickStep, 1)
	return &fakeD3DQueryHandle{ops: f, tick: f.nextTick}, nil
}

func (f *fakeD3DTimestampOps) PollTimestampFrame(tf *d3dTimestampFrame, block bool) ([]driver.GPUPassTiming, bool) {
	f.pollCalls++
	if !f.ready && !block {
		return nil, false
	}
	if f.disjoint || f.freq == 0 {
		return nil, true
	}
	out := make([]driver.GPUPassTiming, 0, len(tf.passes))
	for _, p := range tf.passes {
		sq := p.start.(*fakeD3DQueryHandle)
		eq := p.end.(*fakeD3DQueryHandle)
		out = append(out, driver.GPUPassTiming{
			Label:     p.label,
			PassIndex: p.passIndex,
			QueryID:   p.queryID,
			Duration:  d3dTimestampDuration(sq.tick, eq.tick, f.freq, false),
		})
	}
	return out, true
}

func TestD3D11ControllerTimestampQueries(t *testing.T) {
	// Unsupported device reports TimestampQueries == false.
	unOps := &fakeD3DTimestampOps{supported: false}
	var unReady *driver.GPUEvent
	unCtrl := newD3DGPUController(unOps, func(ev *driver.GPUEvent) {
		if ev.Kind == driver.GPUEventDeviceReady {
			unReady = ev
		}
	})
	if !unCtrl.MountOrResize(16, 16) || unReady == nil || unReady.Features.TimestampQueries {
		t.Fatalf("unsupported device ready = %+v, want TimestampQueries=false", unReady)
	}
	unCtrl.Release()

	// Supported device reports TimestampQueries == true and delivers timings asynchronously without stalling.
	ops := &fakeD3DTimestampOps{supported: true, ready: false, freq: 1_000_000, tickStep: 250}
	var events []*driver.GPUEvent
	ctrl := newD3DGPUController(ops, func(ev *driver.GPUEvent) { events = append(events, ev) })
	if !ctrl.MountOrResize(32, 32) {
		t.Fatal("mount failed")
	}
	if len(events) == 0 || !events[0].Features.TimestampQueries {
		t.Fatalf("expected TimestampQueries=true in GPUEventDeviceReady, got %+v", events)
	}
	events = nil

	// Frame 1: two timed passes around an untimed pass; queries are not ready yet so Submit must not block or emit.
	ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Passes: []driver.GPUPass{
			{TimingLabel: "light"},
			{},
			{TimingLabel: "heavy", TimestampQueryID: 99},
		},
	})
	for _, ev := range events {
		if ev.Kind == driver.GPUEventPassTimings {
			t.Fatalf("unexpected early GPUEventPassTimings before GPU completed: %+v", ev)
		}
	}
	if ops.aliveQuery != 5 { // 1 disjoint + 2*(start+end)
		t.Fatalf("aliveQuery = %d, want 5 pending queries", ops.aliveQuery)
	}

	// Mark GPU ready; Frame 2's Submit drains Frame 1's timings and releases its queries.
	ops.ready = true
	ctrl.Submit(driver.GPUFrame{Generation: 1})
	if ops.aliveQuery != 0 {
		t.Fatalf("aliveQuery after drain = %d, want 0", ops.aliveQuery)
	}
	var got []driver.GPUPassTiming
	for _, ev := range events {
		if ev.Kind == driver.GPUEventPassTimings {
			got = ev.PassTimings
		}
	}
	if len(got) != 2 {
		t.Fatalf("PassTimings len = %d (%+v), want 2", len(got), got)
	}
	if got[0].Label != "light" || got[0].PassIndex != 0 || got[0].QueryID != 0 || got[0].Duration != 250*time.Microsecond {
		t.Errorf("got[0] = %+v, want light@0 250us", got[0])
	}
	if got[1].Label != "heavy" || got[1].PassIndex != 2 || got[1].QueryID != 99 || got[1].Duration != 250*time.Microsecond {
		t.Errorf("got[1] = %+v, want heavy@2 q=99 250us", got[1])
	}

	// Disjoint frame is discarded silently and releases all queries.
	events = nil
	ops.disjoint = true
	ctrl.Submit(driver.GPUFrame{Generation: 1, Passes: []driver.GPUPass{{TimingLabel: "dropped"}}})
	if ops.aliveQuery != 0 {
		t.Fatalf("disjoint frame leaked %d queries", ops.aliveQuery)
	}
	for _, ev := range events {
		if ev.Kind == driver.GPUEventPassTimings {
			t.Fatalf("disjoint frame emitted timings: %+v", ev)
		}
	}

	// Release cleans up unready pending queries without leaking.
	ops.disjoint = false
	ops.ready = false
	ctrl.Submit(driver.GPUFrame{Generation: 1, Passes: []driver.GPUPass{{TimingLabel: "pending"}}})
	if ops.aliveQuery == 0 {
		t.Fatal("expected pending queries before Release")
	}
	ctrl.Release()
	if ops.aliveQuery != 0 || ops.alive != 0 {
		t.Fatalf("leaks after Release: aliveQuery=%d alive=%d", ops.aliveQuery, ops.alive)
	}
}

func TestD3D11CompressedTextureFormatsAndFeatures(t *testing.T) {
	if !d3d11Features().TextureCompressionBC {
		t.Fatal("d3d11Features().TextureCompressionBC = false, want true")
	}
	cases := []struct {
		fm   driver.GPUTextureFormat
		want uint32
	}{
		{driver.GPUFormatBC1RGBAUnorm, dxgiFmtBC1Unorm},
		{driver.GPUFormatBC1RGBAUnormSRGB, dxgiFmtBC1UnormSRGB},
		{driver.GPUFormatBC3RGBAUnorm, dxgiFmtBC3Unorm},
		{driver.GPUFormatBC3RGBAUnormSRGB, dxgiFmtBC3UnormSRGB},
		{driver.GPUFormatBC7RGBAUnorm, dxgiFmtBC7Unorm},
		{driver.GPUFormatBC7RGBAUnormSRGB, dxgiFmtBC7UnormSRGB},
		{driver.GPUFormatBC6HRGBUfloat, dxgiFmtBC6HUF16},
		{driver.GPUFormatBC6HRGBFloat, dxgiFmtBC6HSF16},
		{driver.GPUFormatBC4RUnorm, dxgiFmtBC4Unorm},
		{driver.GPUFormatBC5RGUnorm, dxgiFmtBC5Unorm},
	}
	for _, tc := range cases {
		td, srv, rtv, dsv := d3dTexture2DDescriptor(driver.GPUTextureDesc{
			Width: 8, Height: 4, Format: tc.fm, Usage: driver.GPUTextureSampled | driver.GPUTextureCopyDst,
		})
		if td.format != tc.want || srv.format != tc.want || rtv.format != 0 || dsv.format != 0 {
			t.Errorf("%s: td=%d srv=%d rtv=%d dsv=%d, want %d", tc.fm, td.format, srv.format, rtv.format, dsv.format, tc.want)
		}
	}
}

type testMemBlobCache struct {
	mu    sync.Mutex
	blobs map[string][]byte
	gets  atomic.Int32
	puts  atomic.Int32
}

func newTestMemBlobCache() *testMemBlobCache {
	return &testMemBlobCache{blobs: map[string][]byte{}}
}

func (c *testMemBlobCache) GetBackendBlob(key, backend string) ([]byte, bool) {
	c.gets.Add(1)
	c.mu.Lock()
	b, ok := c.blobs[key+"."+backend]
	c.mu.Unlock()
	if !ok {
		return nil, false
	}
	return slices.Clone(b), true
}

func (c *testMemBlobCache) PutBackendBlob(key, backend string, data []byte) error {
	c.puts.Add(1)
	c.mu.Lock()
	c.blobs[key+"."+backend] = slices.Clone(data)
	c.mu.Unlock()
	return nil
}

func TestD3DCompilePipelineHLSLCachedArtifactsFastPath(t *testing.T) {
	const singleWGSL = `
struct UBO { mvp: mat4x4<f32> };
@group(0) @binding(0) var<uniform> ubo: UBO;
struct VSOut { @builtin(position) pos: vec4<f32> };
@vertex
fn vs_main(@location(0) p: vec3<f32>) -> VSOut {
	var out: VSOut;
	out.pos = ubo.mvp * vec4<f32>(p, 1.0);
	return out;
}
@fragment
fn fs_main(in: VSOut) -> @location(0) vec4<f32> {
	return vec4<f32>(0.2, 0.4, 0.8, 1.0);
}
`
	const sepVSWGSL = `
struct Cam { vp: mat4x4<f32> };
@group(0) @binding(0) var<uniform> cam: Cam;
struct VSOut { @builtin(position) pos: vec4<f32>, @location(0) uv: vec2<f32> };
@vertex
fn vs_main(@location(0) p: vec3<f32>, @location(1) uv: vec2<f32>) -> VSOut {
	var out: VSOut;
	out.pos = cam.vp * vec4<f32>(p, 1.0);
	out.uv = uv;
	return out;
}
`
	const sepFSWGSL = `
@group(0) @binding(1) var tex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;
struct FSIn { @builtin(position) pos: vec4<f32>, @location(0) uv: vec2<f32> };
@fragment
fn fs_main(in: FSIn) -> @location(0) vec4<f32> {
	return textureSample(tex, samp, in.uv);
}
`

	singleProg, err := wgsl.CompilePipeline(singleWGSL)
	if err != nil {
		t.Fatalf("compile singleWGSL: %v", err)
	}
	vsProg, err := wgsl.CompilePipeline(sepVSWGSL)
	if err != nil {
		t.Fatalf("compile sepVSWGSL: %v", err)
	}
	fsProg, err := wgsl.CompilePipeline(sepFSWGSL)
	if err != nil {
		t.Fatalf("compile sepFSWGSL: %v", err)
	}

	var compileCalls int
	orig := hlslCompilePipeline
	hlslCompilePipeline = func(p *shaderir.Program) (hlsl.PipelineSource, error) {
		compileCalls++
		return orig(p)
	}
	t.Cleanup(func() { hlslCompilePipeline = orig })

	toSlots := func(in []d3dRegisterBinding) []driver.GPUPipelineBindingSlot {
		if len(in) == 0 {
			return nil
		}
		out := make([]driver.GPUPipelineBindingSlot, len(in))
		for i, r := range in {
			out[i] = driver.GPUPipelineBindingSlot{
				Group:   r.Group,
				Binding: r.Binding,
				Kind:    uint8(r.Kind),
				Slot:    r.Register,
			}
		}
		return out
	}

	// 1. Single-module: cold translates once, warm hits CachedArtifacts with 0 translations.
	coldSingle, err := d3dCompilePipelineHLSL(&driver.GPUPipelineDesc{
		Vertex:   driver.GPUShaderStage{IR: singleProg.IR, EntryPoint: "vs_main"},
		Fragment: driver.GPUShaderStage{IR: singleProg.IR, EntryPoint: "fs_main"},
	})
	if err != nil {
		t.Fatalf("cold single d3dCompilePipelineHLSL: %v", err)
	}
	if compileCalls != 1 {
		t.Fatalf("cold single compileCalls = %d, want 1", compileCalls)
	}
	compileCalls = 0
	warmSingle, err := d3dCompilePipelineHLSL(&driver.GPUPipelineDesc{
		Vertex:   driver.GPUShaderStage{IR: singleProg.IR, EntryPoint: "vs_main"},
		Fragment: driver.GPUShaderStage{IR: singleProg.IR, EntryPoint: "fs_main"},
		CachedArtifacts: &driver.GPUPipelineArtifacts{
			HLSLVertexSource: coldSingle.VertexSource,
			HLSLPixelSource:  coldSingle.PixelSource,
			HLSLVertexEntry:  coldSingle.VertexEntry,
			HLSLPixelEntry:   coldSingle.PixelEntry,
			HLSLRegisters:    toSlots(coldSingle.VSRegisters),
		},
	})
	if err != nil {
		t.Fatalf("warm single d3dCompilePipelineHLSL: %v", err)
	}
	if compileCalls != 0 {
		t.Fatalf("warm single compileCalls = %d, want 0", compileCalls)
	}
	if warmSingle.VertexSource != coldSingle.VertexSource || warmSingle.PixelSource != coldSingle.PixelSource ||
		warmSingle.VertexEntry != coldSingle.VertexEntry || warmSingle.PixelEntry != coldSingle.PixelEntry ||
		!slices.Equal(warmSingle.VSRegisters, coldSingle.VSRegisters) || !slices.Equal(warmSingle.PSRegisters, coldSingle.PSRegisters) {
		t.Fatalf("warm single mismatch:\n got  %+v\n want %+v", warmSingle, coldSingle)
	}

	// 2. Separate VS/FS modules: cold translates twice, warm hits CachedArtifacts with 0 translations.
	coldSep, err := d3dCompilePipelineHLSL(&driver.GPUPipelineDesc{
		Vertex:   driver.GPUShaderStage{IR: vsProg.IR, EntryPoint: "vs_main"},
		Fragment: driver.GPUShaderStage{IR: fsProg.IR, EntryPoint: "fs_main"},
	})
	if err != nil {
		t.Fatalf("cold separate d3dCompilePipelineHLSL: %v", err)
	}
	if compileCalls != 2 {
		t.Fatalf("cold separate compileCalls = %d, want 2", compileCalls)
	}
	compileCalls = 0
	warmSep, err := d3dCompilePipelineHLSL(&driver.GPUPipelineDesc{
		Vertex:   driver.GPUShaderStage{IR: vsProg.IR, EntryPoint: "vs_main"},
		Fragment: driver.GPUShaderStage{IR: fsProg.IR, EntryPoint: "fs_main"},
		CachedArtifacts: &driver.GPUPipelineArtifacts{
			HLSLVertexSource:   coldSep.VertexSource,
			HLSLPixelSource:    coldSep.PixelSource,
			HLSLVertexEntry:    coldSep.VertexEntry,
			HLSLPixelEntry:     coldSep.PixelEntry,
			HLSLRegisters:      toSlots(coldSep.VSRegisters),
			HLSLPixelRegisters: toSlots(coldSep.PSRegisters),
		},
	})
	if err != nil {
		t.Fatalf("warm separate d3dCompilePipelineHLSL: %v", err)
	}
	if compileCalls != 0 {
		t.Fatalf("warm separate compileCalls = %d, want 0", compileCalls)
	}
	if warmSep.VertexSource != coldSep.VertexSource || warmSep.PixelSource != coldSep.PixelSource ||
		!slices.Equal(warmSep.VSRegisters, coldSep.VSRegisters) || !slices.Equal(warmSep.PSRegisters, coldSep.PSRegisters) {
		t.Fatalf("warm separate mismatch:\n got  %+v\n want %+v", warmSep, coldSep)
	}

	// 3. Depth-only pipeline (Fragment.IR == nil): warm hits CachedArtifacts with 0 translations.
	compileCalls = 0
	warmDepth, err := d3dCompilePipelineHLSL(&driver.GPUPipelineDesc{
		Vertex: driver.GPUShaderStage{IR: singleProg.IR, EntryPoint: "vs_main"},
		CachedArtifacts: &driver.GPUPipelineArtifacts{
			HLSLVertexSource: coldSingle.VertexSource,
			HLSLVertexEntry:  coldSingle.VertexEntry,
			HLSLRegisters:    toSlots(coldSingle.VSRegisters),
		},
	})
	if err != nil {
		t.Fatalf("warm depth-only d3dCompilePipelineHLSL: %v", err)
	}
	if compileCalls != 0 {
		t.Fatalf("warm depth-only compileCalls = %d, want 0", compileCalls)
	}
	if warmDepth.PixelSource != "" || warmDepth.VertexSource != coldSingle.VertexSource {
		t.Fatalf("warm depth-only unexpected result: %+v", warmDepth)
	}
}

func TestD3DHLSLBytecodeCacheAcrossDevices(t *testing.T) {
	cache := newD3DHLSLCache()
	blobs := newTestMemBlobCache()

	const vsSrc = "float4 vs_main(float3 p : TEXCOORD0) : SV_Position { return float4(p, 1.0); }"
	const psSrc = "float4 fs_main() : SV_Target { return float4(1, 0, 0, 1); }"

	var d3dCompileCalls atomic.Int32
	fakeD3DCompile := func(src, entry, target string, flags uint32) ([]byte, string) {
		d3dCompileCalls.Add(1)
		if strings.Contains(src, "BROKEN") {
			return nil, "syntax error"
		}
		return []byte(fmt.Sprintf("DXBC:%s:%s:%d:%d", target, entry, flags, len(src))), ""
	}

	// Device 1 compiles VS + PS: invokes D3DCompile twice and persists blobs.
	vs1, diag := cache.GetOrCompile(vsSrc, "vs_main", "vs_5_0", d3dCompileFlagsDefault, blobs, fakeD3DCompile)
	if diag != "" || len(vs1) == 0 {
		t.Fatalf("device 1 vs compile failed: diag=%q", diag)
	}
	ps1, diag := cache.GetOrCompile(psSrc, "fs_main", "ps_5_0", d3dCompileFlagsDefault, blobs, fakeD3DCompile)
	if diag != "" || len(ps1) == 0 {
		t.Fatalf("device 1 ps compile failed: diag=%q", diag)
	}
	if got := d3dCompileCalls.Load(); got != 2 {
		t.Fatalf("device 1 D3DCompile calls = %d, want 2", got)
	}
	if got := blobs.puts.Load(); got != 2 {
		t.Fatalf("blob cache puts = %d, want 2", got)
	}

	// Device 2 in the same process compiles the exact same shaders (even without a BlobCache): 0 D3DCompile calls!
	vs2, diag := cache.GetOrCompile(vsSrc, "vs_main", "vs_5_0", d3dCompileFlagsDefault, nil, fakeD3DCompile)
	if diag != "" || !bytes.Equal(vs1, vs2) {
		t.Fatalf("device 2 vs mismatch: diag=%q got=%q want=%q", diag, vs2, vs1)
	}
	ps2, diag := cache.GetOrCompile(psSrc, "fs_main", "ps_5_0", d3dCompileFlagsDefault, nil, fakeD3DCompile)
	if diag != "" || !bytes.Equal(ps1, ps2) {
		t.Fatalf("device 2 ps mismatch: diag=%q got=%q want=%q", diag, ps2, ps1)
	}
	if got := d3dCompileCalls.Load(); got != 2 {
		t.Fatalf("device 2 invoked D3DCompile unexpectedly: total calls = %d, want 2", got)
	}

	// Fresh process (new in-memory d3dHLSLCache) backed by warm persistent BlobCache: 0 D3DCompile calls!
	cacheNextLaunch := newD3DHLSLCache()
	vs3, diag := cacheNextLaunch.GetOrCompile(vsSrc, "vs_main", "vs_5_0", d3dCompileFlagsDefault, blobs, fakeD3DCompile)
	if diag != "" || !bytes.Equal(vs1, vs3) {
		t.Fatalf("next launch vs mismatch: diag=%q got=%q want=%q", diag, vs3, vs1)
	}
	if got := d3dCompileCalls.Load(); got != 2 {
		t.Fatalf("warm BlobCache launch invoked D3DCompile unexpectedly: total calls = %d, want 2", got)
	}

	// Changing flags, entry, target, or source produces distinct keys and compiles cleanly.
	k0 := d3dHLSLCacheKey(vsSrc, "vs_main", "vs_5_0", 0)
	kFlags := d3dHLSLCacheKey(vsSrc, "vs_main", "vs_5_0", 1<<14)
	kEntry := d3dHLSLCacheKey(vsSrc, "vs_alt", "vs_5_0", 0)
	kTarget := d3dHLSLCacheKey(vsSrc, "vs_main", "vs_4_0", 0)
	kSrc := d3dHLSLCacheKey(vsSrc+" ", "vs_main", "vs_5_0", 0)
	if len(map[string]bool{k0: true, kFlags: true, kEntry: true, kTarget: true, kSrc: true}) != 5 {
		t.Fatalf("cache keys collided across distinct (source, entry, target, flags)")
	}

	// Failed compilations are never cached.
	if bc, diag := cache.GetOrCompile("BROKEN", "vs_main", "vs_5_0", 0, blobs, fakeD3DCompile); diag == "" || bc != nil {
		t.Fatalf("expected broken shader to fail, got bc=%v diag=%q", bc, diag)
	}
	beforeRetry := d3dCompileCalls.Load()
	if _, diag := cache.GetOrCompile("BROKEN", "vs_main", "vs_5_0", 0, blobs, fakeD3DCompile); diag == "" {
		t.Fatal("expected second broken compile to fail")
	}
	if d3dCompileCalls.Load() != beforeRetry+1 {
		t.Fatalf("failed compilation was erroneously cached")
	}

	// Concurrent compilations of the same new shader coalesce into a single D3DCompile call.
	const concurrentSrc = "float4 vs_par(float3 p : TEXCOORD0) : SV_Position { return float4(p, 1.0); }"
	var parCalls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	slowCompile := func(src, entry, target string, flags uint32) ([]byte, string) {
		parCalls.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		<-gate
		return []byte("DXBC_PAR"), ""
	}
	const workers = 8
	var wg sync.WaitGroup
	results := make([][]byte, workers)
	for i := range workers {
		wg.Go(func() {
			bc, d := cache.GetOrCompile(concurrentSrc, "vs_par", "vs_5_0", 0, nil, slowCompile)
			if d != "" {
				t.Errorf("worker %d failed: %s", i, d)
			}
			results[i] = bc
		})
	}
	<-started
	time.Sleep(15 * time.Millisecond)
	close(gate)
	wg.Wait()
	if got := parCalls.Load(); got != 1 {
		t.Fatalf("concurrent D3DCompile calls = %d, want 1 (singleflight)", got)
	}
	for i, bc := range results {
		if !bytes.Equal(bc, []byte("DXBC_PAR")) {
			t.Fatalf("worker %d bytecode = %q, want DXBC_PAR", i, bc)
		}
	}
}

func TestD3DCompilePipelineHLSLPreservesRenamedEntries(t *testing.T) {
	prog, err := wgsl.CompilePipeline(`
@vertex fn float(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	return vec4<f32>(f32(i), 0.0, 0.0, 1.0);
}
@fragment fn sample() -> @location(0) vec4<f32> {
	return vec4<f32>(1.0, 0.0, 0.0, 1.0);
}
`)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}
	cold, err := d3dCompilePipelineHLSL(&driver.GPUPipelineDesc{
		Vertex:   driver.GPUShaderStage{IR: prog.IR, EntryPoint: "float"},
		Fragment: driver.GPUShaderStage{IR: prog.IR, EntryPoint: "sample"},
	})
	if err != nil {
		t.Fatalf("cold d3dCompilePipelineHLSL: %v", err)
	}
	if cold.VertexEntry != "nsgo_entry_float" || cold.PixelEntry != "nsgo_entry_sample" {
		t.Fatalf("cold entries = (%q, %q), want (nsgo_entry_float, nsgo_entry_sample)", cold.VertexEntry, cold.PixelEntry)
	}
	warm, err := d3dCompilePipelineHLSL(&driver.GPUPipelineDesc{
		Vertex:   driver.GPUShaderStage{IR: prog.IR, EntryPoint: "float"},
		Fragment: driver.GPUShaderStage{IR: prog.IR, EntryPoint: "sample"},
		CachedArtifacts: &driver.GPUPipelineArtifacts{
			HLSLVertexSource: cold.VertexSource,
			HLSLPixelSource:  cold.PixelSource,
			HLSLVertexEntry:  cold.VertexEntry,
			HLSLPixelEntry:   cold.PixelEntry,
		},
	})
	if err != nil {
		t.Fatalf("warm d3dCompilePipelineHLSL: %v", err)
	}
	if warm.VertexEntry != "nsgo_entry_float" || warm.PixelEntry != "nsgo_entry_sample" {
		t.Fatalf("warm entries = (%q, %q), want (nsgo_entry_float, nsgo_entry_sample)", warm.VertexEntry, warm.PixelEntry)
	}
}

func TestD3DCompileFlagsPreciseMathAndCacheSeparation(t *testing.T) {
	if got := d3dCompileFlags(false); got != d3dCompileFlagsDefault {
		t.Fatalf("d3dCompileFlags(false) = 0x%x, want 0x%x", got, d3dCompileFlagsDefault)
	}
	wantPrecise := d3dCompileFlagsDefault | d3dCompileFlagIEEEStrictness
	if got := d3dCompileFlags(true); got != wantPrecise {
		t.Fatalf("d3dCompileFlags(true) = 0x%x, want 0x%x", got, wantPrecise)
	}
	const src = "float4 main() : SV_Target { return float4(1, 0, 0, 1); }"
	fastKey := d3dHLSLCacheKey(src, "main", "ps_5_0", d3dCompileFlags(false))
	preciseKey := d3dHLSLCacheKey(src, "main", "ps_5_0", d3dCompileFlags(true))
	if fastKey == preciseKey {
		t.Fatalf("d3dHLSLCacheKey collided for default and precise math flags: %q", fastKey)
	}
}

func TestD3DCompileComputePipelineHLSLPreservesRenamedEntries(t *testing.T) {
	for _, tc := range []struct {
		entry string
		want  string
	}{
		{"float", "nsgo_entry_float"},
		{"sample", "nsgo_entry_sample"},
		{"DeviceMemoryBarrierWithGroupSync", "nsgo_entry_DeviceMemoryBarrierWithGroupSync"},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			prog, err := wgsl.CompilePipeline(`
@group(0) @binding(0) var<storage, read_write> data: array<u32>;
@compute @workgroup_size(1)
fn ` + tc.entry + `(@builtin(global_invocation_id) id: vec3<u32>) {
	data[id.x] = data[id.x] + 1u;
}
`)
			if err != nil {
				t.Fatalf("wgsl.CompilePipeline: %v", err)
			}
			compiled, code, err := d3dCompileComputePipelineHLSL(&driver.GPUComputePipelineDesc{
				Compute: driver.GPUShaderStage{IR: prog.IR, EntryPoint: tc.entry},
			})
			if err != nil || code != driver.GPUErrorNone {
				t.Fatalf("d3dCompileComputePipelineHLSL: code=%v err=%v", code, err)
			}
			if compiled.ComputeEntry != tc.want {
				t.Fatalf("ComputeEntry = %q, want %q", compiled.ComputeEntry, tc.want)
			}
		})
	}
}
func TestD3D11ComputeFeatureLevelLimitsAndDescriptors(t *testing.T) {
	// Feature Level 11_0 enables Compute, StorageBuffers, StorageTextures, and SM 5.0 compute limits.
	fl11Feats := d3d11FeaturesForFeatureLevel(d3dFeatureLevel11_0)
	if !fl11Feats.Compute || !fl11Feats.StorageBuffers || !fl11Feats.StorageTextures {
		t.Fatalf("FL 11_0 features = %+v, want Compute/StorageBuffers/StorageTextures true", fl11Feats)
	}
	fl11Lim := d3d11LimitsForFeatureLevel(d3dFeatureLevel11_0)
	if fl11Lim.MaxComputeWorkgroupSizeX != 1024 || fl11Lim.MaxComputeWorkgroupSizeY != 1024 ||
		fl11Lim.MaxComputeWorkgroupSizeZ != 64 || fl11Lim.MaxComputeInvocationsPerGroup != 1024 ||
		fl11Lim.MaxComputeWorkgroupsPerDim != 65535 || fl11Lim.MaxStorageBufferBindingSize != 128<<20 {
		t.Fatalf("FL 11_0 limits = %+v", fl11Lim)
	}

	// Feature Level 10_1 disables compute and storage capabilities.
	const fl10_1 uint32 = 0xa100
	fl10Feats := d3d11FeaturesForFeatureLevel(fl10_1)
	if fl10Feats.Compute || fl10Feats.StorageBuffers || fl10Feats.StorageTextures {
		t.Fatalf("FL 10_1 features = %+v, want Compute/StorageBuffers/StorageTextures false", fl10Feats)
	}
	fl10Lim := d3d11LimitsForFeatureLevel(fl10_1)
	if fl10Lim.MaxComputeInvocationsPerGroup != 0 || fl10Lim.MaxStorageBufferBindingSize != 0 {
		t.Fatalf("FL 10_1 limits = %+v, want zero compute limits", fl10Lim)
	}

	// Storage texture descriptor sets D3D11_BIND_UNORDERED_ACCESS and builds a Texture2D UAV.
	texDesc := driver.GPUTextureDesc{
		Dimension: driver.GPUDim2D,
		Width:     16,
		Height:    16,
		Format:    driver.GPUFormatRGBA8Unorm,
		Usage:     driver.GPUTextureStorage | driver.GPUTextureSampled,
	}
	td, srv, _, _ := d3dTexture2DDescriptor(texDesc)
	uav := d3dTexture2DUAVDescriptor(texDesc, td)
	if td.bindFlags != (d3d11BindShaderResource|d3d11BindUnorderedAccess) || srv.format != dxgiFmtR8G8B8A8Unorm {
		t.Fatalf("storage tex td=%+v srv=%+v", td, srv)
	}
	if uav != (d3d11UAVDesc{format: dxgiFmtR8G8B8A8Unorm, viewDimension: d3d11UAVDimTexture2D, u0: 0}) {
		t.Fatalf("storage tex uav = %+v", uav)
	}

	// A Dim3D storage texture sets D3D11_BIND_UNORDERED_ACCESS and builds a Texture3D UAV over every depth slice (#5317).
	vol := driver.GPUTextureDesc{
		Dimension: driver.GPUDim3D,
		Width:     16,
		Height:    16,
		Depth:     8,
		Format:    driver.GPUFormatRGBA16Float,
		Usage:     driver.GPUTextureStorage | driver.GPUTextureSampled,
	}
	td3, srv3, _ := d3dTexture3DDescriptor(vol)
	if td3.bindFlags != (d3d11BindShaderResource|d3d11BindUnorderedAccess) || srv3.viewDimension != d3d11SRVDimTexture3D {
		t.Fatalf("3D storage tex td=%+v srv=%+v", td3, srv3)
	}
	if uav3 := d3dTexture3DUAVDescriptor(vol); uav3 != (d3d11UAVDesc{format: dxgiFmtR16G16B16A16Float, viewDimension: d3d11UAVDimTexture3D, u2: 8}) {
		t.Fatalf("3D storage tex uav = %+v", uav3)
	}

	// A storage binding of one mip level and array layer narrows the texture's UAV to that mip slice and array slice (#6023).
	arr := driver.GPUTextureDesc{Dimension: driver.GPUDim2DArray, Width: 16, Height: 16, Layers: 3, MipLevels: 5, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureStorage}
	tdArr, _, _, _ := d3dTexture2DDescriptor(arr)
	if got := d3dStorageUAVDescriptor(d3dTexture2DUAVDescriptor(arr, tdArr), 2, 1); got != (d3d11UAVDesc{format: dxgiFmtR8G8B8A8Unorm, viewDimension: d3d11UAVDimTexture2DArray, u0: 2, u1: 1, u2: 1}) {
		t.Fatalf("2D-array storage uav at mip 2, layer 1 = %+v", got)
	}
	if got := d3dStorageUAVDescriptor(uav, 3, 0); got != (d3d11UAVDesc{format: dxgiFmtR8G8B8A8Unorm, viewDimension: d3d11UAVDimTexture2D, u0: 3}) {
		t.Fatalf("2D storage uav at mip 3 = %+v", got)
	}
	if got := d3dStorageUAVDescriptor(d3dTexture3DUAVDescriptor(vol), 1, 0); got != (d3d11UAVDesc{format: dxgiFmtR16G16B16A16Float, viewDimension: d3d11UAVDimTexture3D, u0: 1, u2: ^uint32(0)}) {
		t.Fatalf("3D storage uav at mip 1 = %+v", got)
	}
	// Level 0 of layer 0 leaves the array's other layers to other UAVs, while a 2D texture's and a volume's own UAVs already cover level 0 alone.
	if got := d3dStorageUAVDescriptor(d3dTexture2DUAVDescriptor(arr, tdArr), 0, 0); got != (d3d11UAVDesc{format: dxgiFmtR8G8B8A8Unorm, viewDimension: d3d11UAVDimTexture2DArray, u2: 1}) {
		t.Fatalf("2D-array storage uav at mip 0, layer 0 = %+v", got)
	}
	for _, full := range []d3d11UAVDesc{uav, d3dTexture3DUAVDescriptor(vol)} {
		if got := d3dStorageUAVDescriptor(full, 0, 0); got != full {
			t.Fatalf("storage uav at mip 0 = %+v, want the texture's own %+v", got, full)
		}
	}
}

// A sampled binding of a texture whose later levels storage bindings write covers only the levels before the lowest of them, whatever group each is in, since Direct3D 11 unbinds an SRV that overlaps a bound UAV (#6023).
func TestD3D11StorageMipFloor(t *testing.T) {
	regs := []d3dRegisterBinding{
		{Group: 0, Binding: 0, Kind: shaderir.BindingTexture},
		{Group: 0, Binding: 1, Kind: shaderir.BindingStorageTexture},
		{Group: 1, Binding: 0, Kind: shaderir.BindingStorageTexture},
	}
	for _, tc := range []struct {
		name string
		a, b driver.GPUBindGroupEntry
		want uint32
	}{
		{"next level", driver.GPUBindGroupEntry{Texture: 7, MipLevel: 2}, driver.GPUBindGroupEntry{Texture: 8, MipLevel: 1}, 2},
		{"lowest of two", driver.GPUBindGroupEntry{Texture: 7, MipLevel: 3}, driver.GPUBindGroupEntry{Texture: 7, MipLevel: 2}, 2},
		{"level 0", driver.GPUBindGroupEntry{Texture: 7}, driver.GPUBindGroupEntry{Texture: 7, MipLevel: 2}, 0},
		{"other textures", driver.GPUBindGroupEntry{Texture: 8, MipLevel: 2}, driver.GPUBindGroupEntry{Texture: 9, MipLevel: 1}, 0},
	} {
		bound := [8]*d3dTrackedBindGroup{
			{entries: map[uint32]driver.GPUBindGroupEntry{0: {Texture: 7}, 1: tc.a}},
			{entries: map[uint32]driver.GPUBindGroupEntry{0: tc.b}},
		}
		if got := d3dStorageMipFloor(regs, bound, 7); got != tc.want {
			t.Errorf("%s: d3dStorageMipFloor = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// A render pipeline whose storage writes the device cannot bind is refused as unsupported rather than drawn without them (#6156).
func TestD3D11RefusesGraphicsStorageTheDeviceCannotBind(t *testing.T) {
	const vertex = `@vertex fn vs(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> { %s return vec4<f32>(0.0); }
`
	const fragment = `@fragment fn fs(@builtin(position) at: vec4<f32>) -> @location(0) vec4<f32> { %s return vec4<f32>(1.0); }
`
	const buffer = "@group(0) @binding(%d) var<storage, read_write> b%[1]d: array<u32>;\n"
	plainVertex, plainFragment := fmt.Sprintf(vertex, ""), fmt.Sprintf(fragment, "")
	var many, manyStores strings.Builder
	for i := range 8 {
		fmt.Fprintf(&many, buffer, i)
		fmt.Fprintf(&manyStores, "b%d[0] = 1u; ", i)
	}
	seven := strings.Replace(manyStores.String(), "b7[0] = 1u; ", "", 1)
	one := fmt.Sprintf(buffer, 0)
	for _, tc := range []struct {
		name             string
		vertex, fragment string // fragment is empty where vertex holds both
		level            uint32
		targets          int
		refused          bool
	}{
		{"fragment write at 11_0", one + plainVertex + fmt.Sprintf(fragment, "b0[0] = 1u;"), "", d3dFeatureLevel11_0, 1, false},
		{"fragment write at 10_1", one + plainVertex + fmt.Sprintf(fragment, "b0[0] = 1u;"), "", 0xa100, 1, true},
		{"seven beside one target", many.String() + plainVertex + fmt.Sprintf(fragment, seven), "", d3dFeatureLevel11_0, 1, false},
		{"eight beside one target", many.String() + plainVertex + fmt.Sprintf(fragment, manyStores.String()), "", d3dFeatureLevel11_0, 1, true},
		{"fragment write beside eight targets", one + plainVertex + fmt.Sprintf(fragment, "b0[0] = 1u;"), "", d3dFeatureLevel11_1, 8, true},
		{"unused binding at 10_1", one + plainVertex + plainFragment, "", 0xa100, 1, false},
		{"vertex write at 11_0", one + fmt.Sprintf(vertex, "b0[i] = 1u;") + plainFragment, "", d3dFeatureLevel11_0, 1, true},
		{"vertex write at 11_1", one + fmt.Sprintf(vertex, "b0[i] = 1u;") + plainFragment, "", d3dFeatureLevel11_1, 8, false},
		{"both stages of one module", one + fmt.Sprintf(vertex, "b0[i] = 1u;") + fmt.Sprintf(fragment, "b0[0] = 1u;"), "", d3dFeatureLevel11_1, 1, false},
		{"both stages of two modules", one + fmt.Sprintf(vertex, "b0[i] = 1u;"), one + fmt.Sprintf(fragment, "b0[0] = 1u;"), d3dFeatureLevel11_1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vs, err := wgsl.CompilePipeline(tc.vertex)
			if err != nil {
				t.Fatal(err)
			}
			fs := vs
			if tc.fragment != "" {
				if fs, err = wgsl.CompilePipeline(tc.fragment); err != nil {
					t.Fatal(err)
				}
			}
			var errs []*driver.GPUEvent
			ctrl := newD3DGPUController(&fakeD3D11Ops{featureLevel: tc.level}, func(ev *driver.GPUEvent) {
				if ev.Kind == driver.GPUEventError {
					errs = append(errs, ev)
				}
			})
			defer ctrl.Release()
			if !ctrl.MountOrResize(4, 4) {
				t.Fatal("MountOrResize failed")
			}
			ctrl.Submit(driver.GPUFrame{Generation: 1, Ops: []driver.GPUResourceOp{{Kind: driver.GPUOpCreatePipeline, ID: 1, Pipeline: &driver.GPUPipelineDesc{
				Vertex:   driver.GPUShaderStage{IR: vs.IR, EntryPoint: "vs"},
				Fragment: driver.GPUShaderStage{IR: fs.IR, EntryPoint: "fs"},
				Targets:  make([]driver.GPUColorTargetState, tc.targets),
			}}}})
			if !tc.refused {
				if len(errs) != 0 || ctrl.pipelines[1] == nil {
					t.Fatalf("the pipeline was refused: %+v", errs)
				}
				return
			}
			if len(errs) != 1 || errs[0].ErrorCode != driver.GPUErrorUnsupported || ctrl.pipelines[1] != nil {
				t.Fatalf("errors = %+v, want one GPUErrorUnsupported and no pipeline", errs)
			}
		})
	}
}

func TestD3D11ComputeWorkgroupLimitValidation(t *testing.T) {
	check := func(wgslSrc string, wantErr bool) {
		t.Helper()
		prog, err := wgsl.CompilePipeline(wgslSrc)
		if err != nil {
			t.Fatalf("wgsl.CompilePipeline: %v", err)
		}
		_, code, err := d3dCompileComputePipelineHLSL(&driver.GPUComputePipelineDesc{
			Compute: driver.GPUShaderStage{IR: prog.IR, EntryPoint: prog.IR.ComputeEntry},
		})
		if wantErr {
			if err == nil || code != driver.GPUErrorInvalidDescriptor {
				t.Fatalf("expected GPUErrorInvalidDescriptor, got code=%v err=%v", code, err)
			}
		} else if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	check(`@compute @workgroup_size(32, 32, 1) fn ok_1024() {}`, false)
	check(`@compute @workgroup_size(16, 1, 64) fn ok_z64() {}`, false)
	check(`@compute @workgroup_size(32, 33, 1) fn too_many() {}`, true)
	check(`@compute @workgroup_size(1025, 1, 1) fn too_wide() {}`, true)
	check(`@compute @workgroup_size(1, 1, 65) fn too_deep() {}`, true)
}

func TestD3D11ControllerComputeLifecycleAndDynamicOffsets(t *testing.T) {
	const src = `
@group(0) @binding(0) var<uniform> u: vec4<f32>;
@group(0) @binding(2) var<storage, read_write> out: array<u32>;
@compute @workgroup_size(4)
fn main(@builtin(global_invocation_id) gid: vec3<u32>, @builtin(num_workgroups) nwg: vec3<u32>) {
	out[gid.x] = nwg.x + u32(u.x);
}
`
	prog, err := wgsl.CompilePipeline(src)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}
	ops := &fakeD3D11Ops{readbackBufferOut: []byte{1, 2, 3, 4}}
	var events []*driver.GPUEvent
	ctrl := newD3DGPUController(ops, func(ev *driver.GPUEvent) {
		events = append(events, ev)
	})
	if !ctrl.MountOrResize(16, 16) {
		t.Fatal("MountOrResize failed")
	}
	if !events[0].Features.Compute || !events[0].Features.StorageTextures {
		t.Fatalf("ready event missing compute features: %+v", events[0].Features)
	}

	ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{Size: 512, Usage: driver.GPUBufferUniform}},
			{Kind: driver.GPUOpCreateBuffer, ID: 2, Buffer: &driver.GPUBufferDesc{Size: 64, Usage: driver.GPUBufferStorage | driver.GPUBufferCopySrc}},
			{Kind: driver.GPUOpCreateBindGroupLayout, ID: 3, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{
				Entries: []driver.GPUBindGroupLayoutEntry{
					{Binding: 2, Visibility: driver.GPUStageCompute, Type: driver.GPUBindingStorage, HasDynamicOffset: true},
					{Binding: 0, Visibility: driver.GPUStageCompute, Type: driver.GPUBindingUniform, HasDynamicOffset: true},
				},
			}},
			{Kind: driver.GPUOpCreateBindGroup, ID: 4, BindGroup: &driver.GPUBindGroupDesc{
				Layout: 3,
				Entries: []driver.GPUBindGroupEntry{
					{Binding: 0, Buffer: 1, Offset: 0, Size: 256},
					{Binding: 2, Buffer: 2, Offset: 16, Size: 32},
				},
			}},
			{Kind: driver.GPUOpCreateComputePipeline, ID: 5, ComputePipeline: &driver.GPUComputePipelineDesc{
				Label:   "cs",
				Compute: driver.GPUShaderStage{IR: prog.IR, EntryPoint: "main"},
				Layouts: []driver.GPUID{3},
			}},
			{Kind: driver.GPUOpReadBuffer, ID: 2, Offset: 0, ReadbackID: 99, ReadbackSize: 4},
		},
		Passes: []driver.GPUPass{{
			Label:     "step",
			IsCompute: true,
			Commands: []driver.GPUCommand{
				{Kind: driver.GPUCmdSetComputePipeline, ID: 5},
				{Kind: driver.GPUCmdSetBindGroup, Slot: 0, ID: 4, DynamicOffsets: []uint32{256, 32}},
				{Kind: driver.GPUCmdDispatch, U0: 1, U1: 1, U2: 1},
			},
		}},
	})

	if ops.executedComputes != 1 {
		t.Fatalf("executedComputes = %d, want 1", ops.executedComputes)
	}
	if !ops.lastCompiledCompute.HasNumWorkgroups || ops.lastCompiledCompute.NumWorkgroupsRegister != 1 {
		t.Fatalf("compiled compute meta = %+v", ops.lastCompiledCompute)
	}
	// Verify dynamic offset sorting: binding 0 gets index 0 (256), binding 2 gets index 1 (+32 over static 16 = 48).
	var bound [8]*d3dTrackedBindGroup
	var dyns [8][]uint32
	bound[0] = ctrl.bindGroups[4]
	dyns[0] = []uint32{256, 32}
	_, off0, ok0 := d3dResolveBindingWithOffset(d3dRegisterBinding{Group: 0, Binding: 0}, bound, dyns)
	_, off2, ok2 := d3dResolveBindingWithOffset(d3dRegisterBinding{Group: 0, Binding: 2}, bound, dyns)
	if !ok0 || off0 != 256 || !ok2 || off2 != 48 {
		t.Fatalf("dynamic offsets = (%v,%d), (%v,%d); want (true,256), (true,48)", ok0, off0, ok2, off2)
	}
	var gotRB []byte
	for _, ev := range events {
		if ev.Kind == driver.GPUEventReadback && ev.ReadbackID == 99 {
			gotRB = ev.Pixels
		}
	}
	if !bytes.Equal(gotRB, []byte{1, 2, 3, 4}) {
		t.Fatalf("ReadBuffer event pixels = %v, want [1 2 3 4]", gotRB)
	}

	// Destroy compute pipeline and release controller: every native handle must release cleanly.
	ctrl.Submit(driver.GPUFrame{
		Generation: 1,
		Ops:        []driver.GPUResourceOp{{Kind: driver.GPUOpDestroyComputePipeline, ID: 5}},
	})
	if len(ctrl.computePipelines) != 0 {
		t.Fatalf("computePipelines not cleaned up on destroy")
	}
	ctrl.Release()
	if ops.alive != 0 {
		t.Fatalf("leaked %d handles after Release", ops.alive)
	}
}

// TestD3D11ControllerReportsTheSamplesItGot checks that the ready event names the samples the swap targets have, which stand for the device, and that a view that loses its 4 at a new size says so once (#6722).
func TestD3D11ControllerReportsTheSamplesItGot(t *testing.T) {
	mount := func(ops *fakeD3D11Ops, samples int) (*d3dGPUController, func() []*driver.GPUEvent) {
		var events []*driver.GPUEvent
		ctrl := newD3DGPUController(ops, func(ev *driver.GPUEvent) { events = append(events, ev) })
		ctrl.Configure(driver.GPUViewConfig{SampleCount: samples})
		ctrl.MountOrResize(64, 64)
		return ctrl, func() []*driver.GPUEvent {
			got := events
			events = nil
			return got
		}
	}
	for _, tc := range []struct {
		asks   int
		refuse bool
		want   int
	}{{1, false, 1}, {4, false, 4}, {4, true, 1}} {
		ops := &fakeD3D11Ops{refuse4x: tc.refuse}
		ctrl, events := mount(ops, tc.asks)
		if got := events(); len(got) != 1 || got[0].SurfaceSamples != tc.want {
			t.Errorf("a view of %d samples (refused %t) got %+v, want one ready event of %d", tc.asks, tc.refuse, got, tc.want)
		}
		ops.refuse4x = false
		ctrl.MountOrResize(80, 64)
		if got := events(); len(got) != 1 || got[0].Kind != driver.GPUEventResize || ops.swapAsked != tc.want {
			t.Errorf("a resized view of %d samples (refused %t) got %+v and asked for %d", tc.asks, tc.refuse, got, ops.swapAsked)
		}
	}

	ops := &fakeD3D11Ops{}
	ctrl, events := mount(ops, 4)
	events()
	ops.refuse4x = true
	ctrl.MountOrResize(80, 64)
	if got := events(); len(got) != 2 || got[0].Kind != driver.GPUEventResize || got[1].ErrorCode != driver.GPUErrorOutOfMemory || got[1].Message != driver.GPUSamplesLost(80, 64) {
		t.Errorf("a view that lost its samples got %+v", got)
	}
	ctrl.MountOrResize(90, 64)
	if got := events(); len(got) != 1 || got[0].Kind != driver.GPUEventResize {
		t.Errorf("a view still without its samples got %+v", got)
	}
	ops.refuse4x = false
	ctrl.MountOrResize(100, 64)
	if got := events(); len(got) != 1 || ops.swapAsked != 4 {
		t.Errorf("a view with room again got %+v and asked for %d", got, ops.swapAsked)
	}
}
