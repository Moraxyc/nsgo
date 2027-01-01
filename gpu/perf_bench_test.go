package gpu

import (
	"image"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const benchColorWGSL = `
struct Uniforms {
	mvp: mat4x4<f32>,
}
@group(0) @binding(0) var<uniform> u: Uniforms;

struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) color: vec4<f32>,
}
struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) color: vec4<f32>,
}
@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.pos = u.mvp * vec4<f32>(in.pos, 1.0);
	out.color = in.color;
	return out;
}
@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return in.color;
}
`

func BenchmarkDownsampleRGBA2x512(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 512, 512))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 31)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		dst := DownsampleRGBA2x(img)
		if dst == nil {
			b.Fatal("nil result")
		}
	}
}

func BenchmarkGenerateMipChainRGBA512(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 512, 512))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 17)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		chain := GenerateMipChainRGBA(img, 0)
		if len(chain) != 10 {
			b.Fatalf("got %d levels, want 10", len(chain))
		}
	}
}

func BenchmarkComputePipelineCacheKey(b *testing.B) {
	mod := MustCompileWGSL(benchColorWGSL)
	bgl := &BindGroupLayout{
		entries: []BindGroupLayoutEntry{
			{Binding: 0, Visibility: StageVertex, Type: BindingUniform, HasDynamicOffset: true},
		},
	}
	desc := PipelineDesc{
		Label:    "bench-mesh",
		Vertex:   ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*BindGroupLayout{bgl},
		DepthStencil: &DepthStencilState{
			Format:       FormatDepth24Plus,
			DepthWrite:   true,
			DepthCompare: CompareLess,
		},
		SampleCount: 1,
	}
	dd := driver.GPUPipelineDesc{
		Label:    "bench-mesh",
		Vertex:   driver.GPUShaderStage{IR: mod.ir, EntryPoint: "vs_main"},
		Fragment: driver.GPUShaderStage{IR: mod.ir, EntryPoint: "fs_main"},
		VertexBuffers: []driver.GPUVertexBufferLayout{{
			Stride: 28,
			Attributes: []driver.GPUVertexAttribute{
				{Location: 0, Offset: 0, Format: driver.GPUVertexFloat32x3},
				{Location: 1, Offset: 12, Format: driver.GPUVertexFloat32x4},
			},
		}},
		DepthStencil: &driver.GPUDepthStencilState{
			Format:       driver.GPUFormatDepth24Plus,
			DepthWrite:   true,
			DepthCompare: driver.GPUCompareLess,
		},
		Targets: []driver.GPUColorTargetState{{
			Format:    driver.GPUFormatRGBA8Unorm,
			WriteMask: driver.GPUColorWriteAll,
		}},
		SampleCount: 1,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if k := computePipelineCacheKey(desc, dd); len(k) != 64 {
			b.Fatalf("unexpected key len %d", len(k))
		}
	}
}

func BenchmarkPipelineCacheLookupHit(b *testing.B) {
	c := NewMemoryPipelineCache()
	key := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	c.store(key, "bench", &driver.GPUPipelineArtifacts{MSLSource: "msl"})
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, ok := c.lookup(key); !ok {
			b.Fatal("expected cache hit")
		}
	}
}

func BenchmarkSanitizeCacheToken(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if got := sanitizeCacheToken("metal"); got != "metal" {
			b.Fatalf("got %q", got)
		}
	}
}

func BenchmarkRingBufferAllocWrite(b *testing.B) {
	r := NewSoftwareRenderer(32, 32, FormatUndefined)
	defer r.Close()
	dev := r.Device()
	rb, err := dev.CreateRingBuffer(nil, RingBufferDesc{
		Label:    "uniforms",
		SlotSize: 64 * 1024,
		Usage:    UsageUniform,
	})
	if err != nil {
		b.Fatalf("CreateRingBuffer: %v", err)
	}
	defer rb.Close()
	payload := make([]byte, 64)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if i&127 == 0 {
			rb.resetSlot(rb.CurrentSlot())
		}
		if _, _, err := rb.Write(payload); err != nil {
			b.Fatalf("Write: %v", err)
		}
	}
}

func BenchmarkPassSizesNoteAndCommands(b *testing.B) {
	var ps passSizes
	k0 := passKey{index: 0, color: 1, depth: 2}
	k1 := passKey{index: 1, color: 3, depth: 2}
	ps.note(k0, 64)
	ps.note(k1, 32)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ps.note(k0, 64)
		ps.note(k1, 32)
		if cap(ps.commands(k0)) < 64 {
			b.Fatal("unexpected cap")
		}
	}
}

func BenchmarkRecordTLASOp256(b *testing.B) {
	r := NewSoftwareRenderer(32, 32, FormatUndefined)
	defer r.Close()
	dev := r.Device()
	vb, err := dev.CreateBuffer(nil, BufferDesc{
		Usage: UsageVertex,
		Size:  3 * 12,
	})
	if err != nil {
		b.Fatalf("CreateBuffer: %v", err)
	}
	blas, err := dev.CreateBLAS(nil, BLASDesc{
		Flags: AccelBuildAllowUpdate,
		Geometries: []BLASTriangleGeometry{{
			VertexBuffer: vb,
			VertexCount:  3,
			VertexFormat: VertexFloat32x3,
		}},
	})
	if err != nil {
		b.Fatalf("CreateBLAS: %v", err)
	}
	tlas, err := dev.CreateTLAS(nil, TLASDesc{
		Flags:        AccelBuildAllowUpdate,
		MaxInstances: 256,
	})
	if err != nil {
		b.Fatalf("CreateTLAS: %v", err)
	}
	insts := make([]TLASInstance, 256)
	for i := range insts {
		insts[i] = TLASInstance{
			BLAS:        blas,
			Transform:   IdentityTransform(),
			CustomIndex: uint32(i),
			Mask:        0xFF,
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		enc := dev.BeginEncoder()
		if err := enc.RefitTLAS(tlas, insts); err != nil {
			b.Fatalf("RefitTLAS: %v", err)
		}
	}
}

func TestDownsampleRGBA2xParity(t *testing.T) {
	ref := func(src *image.RGBA) *image.RGBA {
		b := src.Bounds()
		sw, sh := b.Dx(), b.Dy()
		dw, dh := max(sw/2, 1), max(sh/2, 1)
		dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
		for dy := range dh {
			sy0 := min(dy*2, sh-1)
			sy1 := min(sy0+1, sh-1)
			for dx := range dw {
				sx0 := min(dx*2, sw-1)
				sx1 := min(sx0+1, sw-1)
				i00 := src.PixOffset(b.Min.X+sx0, b.Min.Y+sy0)
				i10 := src.PixOffset(b.Min.X+sx1, b.Min.Y+sy0)
				i01 := src.PixOffset(b.Min.X+sx0, b.Min.Y+sy1)
				i11 := src.PixOffset(b.Min.X+sx1, b.Min.Y+sy1)
				di := dst.PixOffset(dx, dy)
				for ch := range 4 {
					sum := int(src.Pix[i00+ch]) + int(src.Pix[i10+ch]) + int(src.Pix[i01+ch]) + int(src.Pix[i11+ch])
					dst.Pix[di+ch] = byte((sum + 2) / 4)
				}
			}
		}
		return dst
	}
	for _, rect := range []image.Rectangle{
		image.Rect(0, 0, 1, 1),
		image.Rect(0, 0, 1, 7),
		image.Rect(0, 0, 7, 1),
		image.Rect(0, 0, 15, 13),
		image.Rect(3, 5, 19, 24),
	} {
		full := image.NewRGBA(image.Rect(0, 0, 32, 32))
		for i := range full.Pix {
			full.Pix[i] = byte((i*37 + 11) & 0xff)
		}
		sub := full.SubImage(rect).(*image.RGBA)
		got := DownsampleRGBA2x(sub)
		want := ref(sub)
		if got.Rect != want.Rect || len(got.Pix) != len(want.Pix) {
			t.Fatalf("rect %v: shape mismatch", rect)
		}
		for i := range got.Pix {
			if got.Pix[i] != want.Pix[i] {
				t.Fatalf("rect %v: byte %d = %d, want %d", rect, i, got.Pix[i], want.Pix[i])
			}
		}
	}
}

func TestSanitizeCacheTokenParity(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"metal", "metal"},
		{"d3d_11-v2", "d3d_11-v2"},
		{"../metal/v1", "metalv1"},
		{"", ""},
	} {
		if got := sanitizeCacheToken(tc.in); got != tc.want {
			t.Errorf("sanitizeCacheToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
