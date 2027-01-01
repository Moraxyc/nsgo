package nsgotest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// startGPU starts an app of one GPU view and returns its device and what its OnError has reported.
func startGPU(t testing.TB, props gpu.ViewProps, opts ...Option) (*App, *gpu.Device, *[]gpu.Error) {
	t.Helper()
	var dev *gpu.Device
	errs := new([]gpu.Error)
	props.TestID = "viewport"
	props.Style = core.Style{Width: core.Pt(8), Height: core.Pt(8)}
	props.OnReady = func(d *gpu.Device) { dev = d }
	props.OnError = func(err gpu.Error) { *errs = append(*errs, err) }
	app := Start(t, func(cx *core.Scope) core.Node { return gpu.View(cx, props) }, opts...)
	if dev == nil {
		t.Fatal("the view has no device")
	}
	return app, dev, errs
}

func skipOnTargets(t *testing.T) {
	t.Helper()
	if Target() != "" {
		t.Skip("checks the headless software GPU")
	}
}

func TestNoGPUComputeHasWhatWebGL2AndES3Have(t *testing.T) {
	skipOnTargets(t)
	_, dev, _ := startGPU(t, gpu.ViewProps{}, NoGPUCompute())
	if got, want := dev.Features(), (gpu.Features{MSAA4x: true, Depth32Float: true, Texture3D: true, InstanceStepRate: true}); got != want {
		t.Errorf("Features() = %+v\nwant %+v", got, want)
	}
	if l := dev.Limits(); l.MaxTextureDimension2D != 2048 || l.MaxTextureDimension3D != 256 || l.MaxUniformBufferSize != 16<<10 || l.MaxColorAttachments != 1 || l.MaxBLASTriangles != 0 {
		t.Errorf("Limits() = %+v", l)
	}
	if got := dev.CompressedFormats(); len(got) != 0 {
		t.Errorf("CompressedFormats() = %v, want none", got)
	}
	const color = gpu.FormatUsageRenderable | gpu.FormatUsageBlendable
	for _, tc := range []struct {
		format     gpu.TextureFormat
		has, lacks gpu.FormatUsage
	}{
		{gpu.FormatRGBA32Float, gpu.FormatUsageSampled, color | gpu.FormatUsageFilterable},
		{gpu.FormatR32Float, gpu.FormatUsageSampled, color | gpu.FormatUsageFilterable},
		{gpu.FormatRG11B10Float, gpu.FormatUsageSampled | gpu.FormatUsageFilterable, color},
		{gpu.FormatBGRA8UnormSRGB, gpu.FormatUsageSampled | color | gpu.FormatUsageMultisampled, 0},
		{gpu.FormatStencil8, 0, gpu.FormatUsageRenderable},
		{gpu.FormatR16Float, gpu.FormatUsageSampled | gpu.FormatUsageFilterable, color},
		{gpu.FormatRG16Float, gpu.FormatUsageSampled | gpu.FormatUsageFilterable, color},
		{gpu.FormatR16Unorm, 0, gpu.FormatUsageSampled},
		{gpu.FormatRG16Unorm, 0, gpu.FormatUsageSampled},
		{gpu.FormatRGBA16Unorm, 0, gpu.FormatUsageSampled},
	} {
		if tc.has != 0 && !dev.SupportsFormatUsage(tc.format, tc.has) {
			t.Errorf("%s lacks usage %b", tc.format, tc.has)
		}
		for u := gpu.FormatUsageSampled; u <= gpu.FormatUsageMultisampled; u <<= 1 {
			if tc.lacks&u != 0 && dev.SupportsFormatUsage(tc.format, u) {
				t.Errorf("%s has usage %b", tc.format, u)
			}
		}
	}
}

const featureTestWGSL = `
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;
@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let x = f32(i32(i & 1u) * 4 - 1);
	let y = f32(i32(i >> 1u) * 4 - 1);
	return vec4<f32>(x, y, 0.0, 1.0);
}
@fragment
fn fs_sample() -> @location(0) vec4<f32> { return textureSampleLevel(tex, samp, vec2<f32>(0.5, 0.5), 0.0); }
@fragment
fn fs_load() -> @location(0) vec4<f32> { return textureLoad(tex, vec2<i32>(0, 0), 0); }
@fragment
fn fs_color() -> @location(0) vec4<f32> { return vec4<f32>(0.0, 1.0, 0.0, 1.0); }
`

// What the features say is missing is refused, as creating it on the device is or as an error of the frame, rather than drawn.
func TestSoftwareGPURefusesMissingFeatures(t *testing.T) {
	skipOnTargets(t)
	_, dev, _ := startGPU(t, gpu.ViewProps{}, NoGPUCompute())
	mod := gpu.MustCompileWGSL(featureTestWGSL)
	texture := func(desc gpu.TextureDesc) func() error {
		return func() error {
			desc.Width, desc.Height = max(desc.Width, 4), max(desc.Height, 4)
			desc.Usage |= gpu.TextureSampled
			_, err := dev.CreateTexture(nil, desc)
			return err
		}
	}
	pipeline := func(edit func(*gpu.PipelineDesc)) func() error {
		return func() error {
			desc := gpu.PipelineDesc{
				Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
				Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_color"},
				Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}},
			}
			edit(&desc)
			_, err := dev.CreatePipeline(nil, desc)
			return err
		}
	}
	for _, tc := range []struct {
		name string
		do   func() error
		want error
	}{
		{"storage buffer", func() error {
			_, err := dev.CreateBuffer(nil, gpu.BufferDesc{Size: 16, Usage: gpu.UsageStorage})
			return err
		}, gpu.ErrUnsupported},
		{"storage texture", texture(gpu.TextureDesc{Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding}), gpu.ErrUnsupported},
		{"BC", texture(gpu.TextureDesc{Format: gpu.FormatBC7RGBAUnorm}), gpu.ErrUnsupported},
		{"ETC2", texture(gpu.TextureDesc{Format: gpu.FormatETC2RGBA8Unorm}), gpu.ErrUnsupported},
		{"ASTC", texture(gpu.TextureDesc{Format: gpu.FormatASTC4x4Unorm}), gpu.ErrUnsupported},
		{"float target", texture(gpu.TextureDesc{Format: gpu.FormatRGBA32Float, Usage: gpu.TextureRenderAttachment}), gpu.ErrUnsupported},
		{"stencil8", texture(gpu.TextureDesc{Format: gpu.FormatStencil8, Usage: gpu.TextureRenderAttachment}), gpu.ErrUnsupported},
		{"large texture", texture(gpu.TextureDesc{Format: gpu.FormatRGBA8Unorm, Width: 2049}), gpu.ErrInvalidDescriptor},
		{"float pipeline target", pipeline(func(d *gpu.PipelineDesc) { d.Targets[0].Format = gpu.FormatRGBA32Float }), gpu.ErrUnsupported},
		{"two color targets", pipeline(func(d *gpu.PipelineDesc) { d.Targets = append(d.Targets, d.Targets[0]) }), gpu.ErrInvalidDescriptor},
		{"stencil test", pipeline(func(d *gpu.PipelineDesc) {
			d.DepthStencil = &gpu.DepthStencilState{Format: gpu.FormatDepth24PlusStencil8, StencilFront: gpu.StencilFaceState{Compare: gpu.CompareEqual}}
		}), gpu.ErrUnsupported},
		{"timestamps", func() error { _, err := dev.CreateTimestampQuery(nil, "pass"); return err }, gpu.ErrUnsupported},
		{"mipmaps", func() error {
			tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 4, Height: 4, MipLevels: 3, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureSampled})
			if err != nil {
				return err
			}
			return dev.GenerateMipmaps(tex)
		}, gpu.ErrUnsupported},
		{"ray queries", func() error { _, err := dev.CreateTLAS(nil, gpu.TLASDesc{MaxInstances: 1}); return err }, gpu.ErrUnsupported},
		// What both have still works.
		{"3D texture", texture(gpu.TextureDesc{Format: gpu.FormatRGBA8Unorm, Dimension: gpu.Dim3D, Depth: 4}), nil},
		{"4x texture", texture(gpu.TextureDesc{Format: gpu.FormatRGBA8Unorm, SampleCount: 4, Usage: gpu.TextureRenderAttachment}), nil},
		{"float data texture", texture(gpu.TextureDesc{Format: gpu.FormatRGBA32Float}), nil},
		{"pipeline", pipeline(func(*gpu.PipelineDesc) {}), nil},
	} {
		if err := tc.do(); !errors.Is(err, tc.want) {
			t.Errorf("%s = %v, want %v", tc.name, err, tc.want)
		}
	}
}

// Only the frame shows which texture a shader samples and where an indirect draw starts, so the software GPU itself refuses those.
func TestSoftwareGPURefusesFramesBeyondItsFeatures(t *testing.T) {
	skipOnTargets(t)
	mod := gpu.MustCompileWGSL(featureTestWGSL)
	for _, tc := range []struct {
		name          string
		opts          []Option
		fragment      string
		format        gpu.TextureFormat
		firstInstance uint32
		want          string // in the error, "" for a frame that draws
	}{
		{"filterable float by default", nil, "fs_sample", gpu.FormatRGBA32Float, 0, ""},
		{"float through a sampler", []Option{NoGPUCompute()}, "fs_sample", gpu.FormatRGBA32Float, 0, "through a sampler"},
		{"float read with textureLoad", []Option{NoGPUCompute()}, "fs_load", gpu.FormatRGBA32Float, 0, ""},
		{"RGBA8 through a sampler", []Option{NoGPUCompute()}, "fs_sample", gpu.FormatRGBA8Unorm, 0, ""},
		{"first instance by default", nil, "fs_load", gpu.FormatRGBA8Unorm, 1, ""},
		{"first instance", []Option{NoGPUCompute()}, "fs_load", gpu.FormatRGBA8Unorm, 1, "IndirectFirstInstance"},
		{"first instance turned off alone", []Option{EditGPUFeatures(func(f *GPUFeatures) { f.IndirectFirstInstance = false })}, "fs_load", gpu.FormatRGBA8Unorm, 1, "IndirectFirstInstance"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, dev, errs := startGPU(t, gpu.ViewProps{}, tc.opts...)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 1, Height: 1, Format: tc.format, Usage: gpu.TextureSampled | gpu.TextureCopyDst})
			must(err)
			texel := []byte{0, 255, 0, 255}
			if tc.format == gpu.FormatRGBA32Float {
				texel = binary.LittleEndian.AppendUint64(make([]byte, 0, 16), 0x3f800000<<32)
				texel = binary.LittleEndian.AppendUint64(texel, 0x3f800000<<32)
			}
			dev.WriteTexture(tex, gpu.TextureCopy{}, texel, gpu.DataLayout{BytesPerRow: uint32(len(texel))})
			samp, err := dev.CreateSampler(nil, gpu.SamplerDesc{})
			must(err)
			layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
				{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
				{Binding: 1, Visibility: gpu.StageFragment, Type: gpu.BindingSampler},
			})
			must(err)
			group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Sampler: samp}})
			must(err)
			pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
				Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
				Fragment: gpu.ShaderStage{Module: mod, EntryPoint: tc.fragment},
				Layouts:  []*gpu.BindGroupLayout{layout},
				Targets:  []gpu.ColorTargetState{{Format: dev.SurfaceFormat()}},
			})
			must(err)
			var args []byte
			for _, n := range []uint32{3, 1, 0, tc.firstInstance} {
				args = binary.LittleEndian.AppendUint32(args, n)
			}
			indirect, err := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageIndirect, Data: args})
			must(err)

			enc := dev.BeginEncoder()
			pass := enc.BeginRenderPass(gpu.RenderPassDesc{})
			pass.ClearColor(core.RGB(0xff0000))
			pass.SetPipeline(pipe)
			pass.SetBindGroup(0, group)
			must(pass.DrawIndirect(indirect, 0))
			pass.End()
			dev.Submit(enc.Finish())
			app.Settle()

			if tc.want != "" {
				if len(*errs) != 1 || !strings.Contains((*errs)[0].Message, tc.want) {
					t.Fatalf("OnError = %v, want one error of %q", *errs, tc.want)
				}
				return
			}
			if len(*errs) != 0 {
				t.Fatalf("OnError = %v", *errs)
			}
			img, err := app.GPUReadPixels("id:viewport")
			must(err)
			if r, g, _, _ := img.At(4, 4).RGBA(); r != 0 || g != 0xffff {
				t.Fatalf("pixel = %v, want green", img.At(4, 4))
			}
		})
	}
}

func TestEditGPUFeaturesTurnsOffOneFeature(t *testing.T) {
	skipOnTargets(t)
	_, full, _ := startGPU(t, gpu.ViewProps{})
	want := full.Features()
	want.ExtendedFormats = false
	_, dev, _ := startGPU(t, gpu.ViewProps{}, EditGPUFeatures(func(f *GPUFeatures) { f.ExtendedFormats = false }))
	if got := dev.Features(); got != want || !got.Compute {
		t.Errorf("Features() = %+v\nwant %+v", got, want)
	}
	if dev.SupportsFormat(gpu.FormatRGBA32Float) {
		t.Error("RGBA32Float is supported without ExtendedFormats")
	}
	if !dev.SupportsFormat(gpu.FormatR16Unorm) {
		t.Error("R16Unorm went with ExtendedFormats")
	}
	if _, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 1, Height: 1, Format: gpu.FormatRGBA32Float, Usage: gpu.TextureSampled}); !errors.Is(err, gpu.ErrUnsupported) {
		t.Errorf("CreateTexture = %v, want ErrUnsupported", err)
	}
	if _, err := dev.CreateBuffer(nil, gpu.BufferDesc{Size: 16, Usage: gpu.UsageStorage}); err != nil {
		t.Errorf("a storage buffer = %v", err)
	}
}

func TestEditGPUFeaturesKeepsFeaturesConsistent(t *testing.T) {
	skipOnTargets(t)
	_, full, _ := startGPU(t, gpu.ViewProps{})
	for _, tc := range []struct {
		name string
		edit func(*GPUFeatures)
		want func(*gpu.Features) // changes every feature of the software GPU
	}{
		{"hardware ray queries", func(f *GPUFeatures) { f.RayQueryHardware = true }, func(f *gpu.Features) { f.RayQueryHardware = true }},
		{"hardware without ray queries", func(f *GPUFeatures) { f.RayQuery, f.RayQueryHardware = false, true }, func(f *gpu.Features) { f.RayQuery = false }},
		{"no storage textures", func(f *GPUFeatures) { f.StorageTextures = false }, func(f *gpu.Features) { f.StorageTextures, f.StorageSubresources = false, false }},
		{"no compute", func(f *GPUFeatures) { f.Compute = false }, func(f *gpu.Features) {
			f.Compute, f.StorageTextures, f.StorageSubresources, f.RayQuery = false, false, false, false
		}},
		{"no storage buffers", func(f *GPUFeatures) { f.StorageBuffers = false }, func(f *gpu.Features) {
			f.StorageBuffers, f.Compute, f.StorageTextures, f.StorageSubresources, f.RayQuery = false, false, false, false, false
		}},
	} {
		want := full.Features()
		tc.want(&want)
		_, dev, _ := startGPU(t, gpu.ViewProps{}, EditGPUFeatures(tc.edit))
		if got := dev.Features(); got != want {
			t.Errorf("%s: Features() = %+v\nwant %+v", tc.name, got, want)
		}
		if limits := dev.Limits().MaxTLASInstances; (limits != 0) != want.RayQuery {
			t.Errorf("%s: MaxTLASInstances = %d with RayQuery %t", tc.name, limits, want.RayQuery)
		}
	}
}

// Edits come after NoGPUCompute whichever is named first, run in order, and reach a view of 4 samples, a restored device and the app's other windows.
func TestEditGPUFeaturesReachesEveryDevice(t *testing.T) {
	skipOnTargets(t)
	edits := []Option{
		EditGPUFeatures(func(f *GPUFeatures) { f.TextureCompressionETC2, f.MSAA4x = true, true }),
		EditGPUFeatures(func(f *GPUFeatures) { f.MSAA4x = false }),
		NoGPUCompute(),
	}
	check := func(name string, dev *gpu.Device) {
		t.Helper()
		if f := dev.Features(); f.Compute || !f.TextureCompressionETC2 || f.MSAA4x || dev.Limits().MaxTextureDimension2D != 2048 {
			t.Errorf("%s: Features() = %+v", name, f)
		}
		if dev.SurfaceSampleCount() != 1 || dev.SupportsFormatUsage(gpu.FormatBGRA8UnormSRGB, gpu.FormatUsageMultisampled) {
			t.Errorf("%s: 4 samples without MSAA4x", name)
		}
	}
	var main, second *gpu.Device
	app := StartApp(t, func(cx *core.Scope) {
		view := func(dev **gpu.Device, id string) func(*core.Scope) core.Node {
			return func(cx *core.Scope) core.Node {
				return gpu.View(cx, gpu.ViewProps{TestID: id, SampleCount: 4, Style: core.Style{Width: core.Pt(8), Height: core.Pt(8)}, OnReady: func(d *gpu.Device) { *dev = d }})
			}
		}
		cx.SetMainView(view(&main, "main"))
		cx.OpenWindow(core.WindowOptions{Title: "Second", Width: 200, Height: 120}, view(&second, "second"))
	}, append(edits, Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))...)
	app.Settle()
	if main == nil || second == nil {
		t.Fatalf("devices: main %t, second %t", main != nil, second != nil)
	}
	check("main window", main)
	check("second window", second)
	before := main
	app.TriggerGPUDeviceLost("id:main", GPULostReset, "reset")
	app.RestoreGPUDevice("id:main")
	if main == before {
		t.Fatal("no device after the restore")
	}
	check("restored", main)
}

func TestEditGPUFeaturesRefusesWhatTheSoftwareGPUCannotDo(t *testing.T) {
	skipOnTargets(t)
	tb := &failing{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Start(tb, func(*core.Scope) core.Node { return core.View{} }, EditGPUFeatures(func(f *GPUFeatures) { f.PresentMailbox = true }))
	}()
	<-done
	for _, fn := range tb.cleanups {
		fn()
	}
	if !strings.Contains(tb.failure, "PresentMailbox") {
		t.Errorf("failure = %q, want PresentMailbox named", tb.failure)
	}
}

// GPUFeatures has gpu.Features' fields, which these conversions need to compile, and the driver's features have each.
func TestGPUFeaturesAreTheDevicesFeatures(t *testing.T) {
	var all GPUFeatures
	v := reflect.ValueOf(&all).Elem()
	d := reflect.TypeFor[driver.GPUFeatures]()
	for f := range v.Type().Fields() {
		if g, ok := d.FieldByName(f.Name); !ok || g.Type != f.Type {
			t.Errorf("driver.GPUFeatures has no %s %s", f.Name, f.Type)
		}
		v.FieldByIndex(f.Index).SetBool(true)
	}
	if got := GPUFeatures(gpu.Features(all)); got != all {
		t.Errorf("converted = %+v", got)
	}
}

// An app's 16-bit data textures sample to their values and read back as uploaded in headless tests (#5460).
func TestSixteenBitTexturesInTests(t *testing.T) {
	skipOnTargets(t)
	mod := gpu.MustCompileWGSL(`
@group(0) @binding(0) var data: texture_2d<f32>;
@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	return vec4<f32>(f32(i & 1u) * 4.0 - 1.0, f32(i >> 1u) * 4.0 - 1.0, 0.5, 1.0);
}
@fragment
fn fs_main() -> @location(0) vec4<f32> {
	return textureLoad(data, vec2<i32>(1, 0), 0);
}
`)
	// Texel 1 of each upload holds 0x1235, 0xfffe, 0x0001 and 0x8001 as unorm, or 1.5, -2, 0 and 0 as half floats, in the channels it has.
	unorm := []uint16{0x1235, 0xfffe, 0x0001, 0x8001}
	half := []uint16{0x3e00, 0xc000}
	for _, tc := range []struct {
		format gpu.TextureFormat
		texel  []uint16
		want   [4]float32
	}{
		{gpu.FormatR16Unorm, unorm[:1], [4]float32{4661.0 / 65535, 0, 0, 1}},
		{gpu.FormatRG16Unorm, unorm[:2], [4]float32{4661.0 / 65535, 65534.0 / 65535, 0, 1}},
		{gpu.FormatRGBA16Unorm, unorm, [4]float32{4661.0 / 65535, 65534.0 / 65535, 1.0 / 65535, 32769.0 / 65535}},
		{gpu.FormatR16Float, half[:1], [4]float32{1.5, 0, 0, 1}},
		{gpu.FormatRG16Float, half, [4]float32{1.5, -2, 0, 1}},
	} {
		t.Run(tc.format.String(), func(t *testing.T) {
			app, dev, errs := startGPU(t, gpu.ViewProps{})
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			upload := make([]byte, len(tc.texel)*2)
			for _, v := range tc.texel {
				upload = binary.LittleEndian.AppendUint16(upload, v)
			}
			tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 2, Height: 1, Format: tc.format, Usage: gpu.TextureSampled | gpu.TextureCopyDst | gpu.TextureCopySrc})
			must(err)
			dev.WriteTexture(tex, gpu.TextureCopy{}, upload, gpu.DataLayout{BytesPerRow: uint32(len(upload))})
			target, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 1, Height: 1, Format: gpu.FormatRGBA32Float, Usage: gpu.TextureRenderAttachment | gpu.TextureCopySrc})
			must(err)
			layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Visibility: gpu.StageFragment, Type: gpu.BindingTexture}})
			must(err)
			group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Texture: tex}})
			must(err)
			pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
				Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
				Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
				Layouts:  []*gpu.BindGroupLayout{layout},
				Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA32Float}},
			})
			must(err)
			enc := dev.BeginEncoder()
			pass := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: target, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}}})
			pass.SetPipeline(pipe)
			pass.SetBindGroup(0, group)
			pass.Draw(3, 0)
			pass.End()
			dev.Submit(enc.Finish())
			read := func(tex *gpu.Texture) (data []byte) {
				dev.ReadTexture(tex, gpu.TextureRegion{}, func(b []byte, err error) {
					must(err)
					data = b
				})
				app.Settle()
				return data
			}
			if got := read(tex); !bytes.Equal(got, upload) {
				t.Errorf("read back %x, want the upload %x", got, upload)
			}
			var want []byte
			for _, v := range tc.want {
				want = binary.LittleEndian.AppendUint32(want, math.Float32bits(v))
			}
			if got := read(target); !bytes.Equal(got, want) {
				t.Errorf("sampled %x, want %x (%v)", got, want, tc.want)
			}
			if len(*errs) != 0 {
				t.Errorf("OnError = %v", *errs)
			}
		})
	}
}
