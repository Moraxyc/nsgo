package gpupixels_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	_ "github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

const colorWGSL = `
struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) color: vec4<f32>,
}

@vertex
fn vs_main(@location(0) pos: vec2<f32>, @location(1) color: vec4<f32>) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.color = color;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return in.color;
}
`

// TestViewShowsFramesInWindow checks what a GPU view shows in a real window, on macOS and on iOS, absolutely placed in a parent that clips it, as a video player places its picture: its clear color, a pipeline's draw over its left half, and nothing past its parent (#2760).
func TestViewShowsFramesInWindow(t *testing.T) {
	if target := nsgotest.Target(); target != "macos" && target != "ios_simulator" && target != "ios" {
		t.Skip("checks Metal's output in a macOS or iOS window")
	}
	mod := gpu.MustCompileWGSL(colorWGSL)
	// The left half of the view in clip space, green, as two triangles.
	var quad []byte
	for _, p := range [][2]float32{{-1, -1}, {0, -1}, {0, 1}, {-1, -1}, {0, 1}, {-1, 1}} {
		for _, v := range []float32{p[0], p[1], 0, 1, 0, 1} {
			quad = binary.LittleEndian.AppendUint32(quad, math.Float32bits(v))
		}
	}
	var supported bool
	var errs []gpu.Error
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		supported = cx.Env().SupportsGPU()
		var pipe *gpu.Pipeline
		var vb *gpu.Buffer
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(20), Background: core.RGB(0x000000)}, Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(160), Height: core.Pt(120), Overflow: core.Hidden, Background: core.RGB(0x0000ff)}, Children: []core.Node{
				gpu.View(cx, gpu.ViewProps{
					TestID: "viewport",
					StyleFunc: func() core.Style {
						return core.Style{Position: core.Absolute, Left: core.Pt(40), Top: core.Pt(20), Width: core.Pt(200), Height: core.Pt(80)}
					},
					OnReady: func(dev *gpu.Device) {
						var err error
						if vb, err = dev.CreateBuffer(cx, gpu.BufferDesc{Usage: gpu.UsageVertex, Data: quad}); err != nil {
							t.Errorf("CreateBuffer: %v", err)
						}
						pipe, err = dev.CreatePipeline(cx, gpu.PipelineDesc{
							Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
							Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
							VertexBuffers: []gpu.VertexBufferLayout{{Stride: 24, Attributes: []gpu.VertexAttribute{
								{Format: gpu.VertexFloat32x2, Offset: 0, Location: 0},
								{Format: gpu.VertexFloat32x4, Offset: 8, Location: 1},
							}}},
							Targets: []gpu.ColorTargetState{{Format: dev.SurfaceFormat()}},
						})
						if err != nil {
							t.Errorf("CreatePipeline: %v", err)
						}
					},
					OnFrame: func(f *gpu.Frame) {
						pass := f.BeginRenderPass(gpu.RenderPassDesc{})
						pass.ClearColor(core.RGB(0xff0000))
						if pipe != nil && vb != nil {
							pass.SetPipeline(pipe)
							pass.SetVertexBuffer(0, vb, 0)
							pass.Draw(6, 0)
						}
						pass.End()
						f.Submit()
					},
					OnError: func(err gpu.Error) { errs = append(errs, err) },
				}),
			}},
		}}
	}, nsgotest.Size(300, 200), nsgotest.Measure())
	if !supported {
		t.Skip("no Metal device here")
	}

	// Across the view's middle row, in points from its left edge: the draw, the clear color, then the window's background past the parent's edge at 120.
	want := []struct {
		x     int
		color color.RGBA
	}{{50, color.RGBA{G: 255, A: 255}}, {110, color.RGBA{R: 255, A: 255}}, {170, color.RGBA{A: 255}}}
	var wrong string
	for deadline := time.Now().Add(5 * time.Second); ; {
		img, err := app.GPUReadPixels("id:viewport")
		if err != nil {
			t.Fatal(err)
		}
		wrong = ""
		s := img.Bounds().Size()
		for _, w := range want {
			p := image.Pt(s.X*w.x/200, s.Y/2)
			if got := img.RGBAAt(p.X, p.Y); !near(got, w.color) {
				wrong = fmt.Sprintf("pixel %v of %v is %v, want %v", p, s, got, w.color)
				break
			}
		}
		if wrong == "" || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if wrong != "" {
		app.Screenshot("gpu-view-window")
		t.Fatal(wrong)
	}
	if len(errs) != 0 {
		t.Fatalf("OnError: %v", errs)
	}
}

const targetsWGSL = `
struct Out {
	@location(0) a: vec4<f32>,
	@location(1) b: vec4<f32>,
	@location(2) c: vec4<f32>,
}

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let x = f32(i & 1u) * 4.0 - 1.0;
	let y = f32(i >> 1u) * 4.0 - 1.0;
	return vec4<f32>(x, y, 0.5, 1.0);
}

@fragment
fn fs_main() -> Out {
	let v = vec4<f32>(0.2, 0.2, 0.2, 1.0);
	return Out(v, v, v);
}
`

// TestViewColorTargetsKeepTheirOwnState draws to three targets whose load op, clear color, blend state and write mask all differ, on the device of a view in the app. It is the only such check of Android's renderer, which has no offscreen device.
func TestViewColorTargetsKeepTheirOwnState(t *testing.T) {
	mod := gpu.MustCompileWGSL(targetsWGSL)
	want := [3]color.RGBA{{51, 51, 51, 255}, {151, 51, 51, 255}, {10, 20, 30, 255}}
	type result struct {
		target int
		data   []byte
		err    error
	}
	results := make(chan result, 8)
	limit := make(chan uint32, 1)
	var supported bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		supported = cx.Env().SupportsGPU()
		var draw func(f *gpu.Frame)
		return gpu.View(cx, gpu.ViewProps{
			Style: core.Style{Width: core.Pt(50), Height: core.Pt(50)},
			OnReady: func(dev *gpu.Device) {
				n := dev.Limits().MaxColorAttachments
				select {
				case limit <- n:
				default:
					return
				}
				if n < 3 {
					return
				}
				var tex [3]*gpu.Texture
				for i := range tex {
					var err error
					if tex[i], err = dev.CreateTexture(cx, gpu.TextureDesc{Width: 4, Height: 4, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureRenderAttachment | gpu.TextureCopySrc}); err != nil {
						results <- result{i, nil, err}
						return
					}
				}
				add := gpu.BlendComponent{SrcFactor: gpu.BlendOne, DstFactor: gpu.BlendOne, Operation: gpu.BlendAdd}
				pipe, err := dev.CreatePipeline(cx, gpu.PipelineDesc{
					Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
					Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
					Targets: []gpu.ColorTargetState{
						{Format: gpu.FormatRGBA8Unorm},
						{Format: gpu.FormatRGBA8Unorm, Blend: &gpu.BlendState{Color: add, Alpha: add}},
						{Format: gpu.FormatRGBA8Unorm, WriteMask: gpu.ColorWriteNone},
					},
				})
				if err != nil {
					results <- result{0, nil, err}
					return
				}
				clearTo := func(tex *gpu.Texture, c core.Color) gpu.ColorAttachment {
					return gpu.ColorAttachment{Texture: tex, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: c}
				}
				// Drawn from the first frame, because a device drops what is submitted before the app is active.
				draw = func(f *gpu.Frame) {
					f.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{clearTo(tex[1], core.RGBA(0x640000, 0))}}).End()
					p := f.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{
						clearTo(tex[0], core.RGB(0xc8c8c8)),
						{Texture: tex[1], LoadOp: gpu.LoadLoad, StoreOp: gpu.StoreStore},
						clearTo(tex[2], core.RGB(0x0a141e)),
					}})
					p.SetPipeline(pipe)
					p.Draw(3, 0)
					p.End()
					f.Submit()
					for i := range tex {
						dev.ReadTexture(tex[i], gpu.TextureRegion{Width: 4, Height: 4}, func(data []byte, err error) { results <- result{i, data, err} })
					}
				}
			},
			OnFrame: func(f *gpu.Frame) {
				if d := draw; d != nil {
					draw = nil
					d(f)
				}
			},
			OnError: func(err gpu.Error) { results <- result{0, nil, err} },
		})
	}, nsgotest.Size(300, 200), nsgotest.Measure())
	if !supported {
		t.Skip("no GPU device here")
	}
	app.WaitUntil(10*time.Second, func() bool { return len(limit) == 1 })
	n := <-limit
	t.Logf("%d color attachments", n)
	if n < 3 {
		t.Skip("this device shares one blend state between color targets")
	}
	for range want {
		app.WaitUntil(10*time.Second, func() bool { return len(results) > 0 })
		r := <-results
		if r.err != nil || len(r.data) < 4 {
			t.Fatalf("target %d: %d bytes, %v", r.target, len(r.data), r.err)
		}
		if got := (color.RGBA{r.data[0], r.data[1], r.data[2], r.data[3]}); got != want[r.target] {
			t.Errorf("target %d = %v, want %v", r.target, got, want[r.target])
		}
	}
}

const floatWGSL = `
@group(0) @binding(0) var data: texture_2d<f32>;

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let x = f32(i & 1u) * 4.0 - 1.0;
	let y = f32(i >> 1u) * 4.0 - 1.0;
	return vec4<f32>(x, y, 0.5, 1.0);
}

@fragment
fn fs_main() -> @location(0) vec4<f32> {
	return textureLoad(data, vec2<i32>(0, 0), 0);
}
`

// TestViewFloatTexturesKeepTheirBits copies an RGBA32F data texture with textureLoad to each float and 16-bit format the device of a view draws to, and reads it back. It is the only such check of Android's renderer.
func TestViewFloatTexturesKeepTheirBits(t *testing.T) {
	mod := gpu.MustCompileWGSL(floatWGSL)
	src := make([]byte, 16)
	for i, v := range []float32{1.0000001, 2.25, 0.25, 1} {
		binary.LittleEndian.PutUint32(src[i*4:], math.Float32bits(v))
	}
	want := map[gpu.TextureFormat][]byte{
		gpu.FormatRGBA16F:     {0x00, 0x3c, 0x80, 0x40, 0x00, 0x34, 0x00, 0x3c},
		gpu.FormatR32F:        src[:4],
		gpu.FormatRGBA32F:     src,
		gpu.FormatRG11B10F:    {0xc0, 0x43, 0x20, 0x68}, // 0x3c0 | 0x408<<11 | 0x1a0<<22
		gpu.FormatR16Float:    {0x00, 0x3c},
		gpu.FormatRG16Float:   {0x00, 0x3c, 0x80, 0x40},
		gpu.FormatR16Unorm:    {0xff, 0xff},
		gpu.FormatRG16Unorm:   {0xff, 0xff, 0xff, 0xff},
		gpu.FormatRGBA16Unorm: {0xff, 0xff, 0xff, 0xff, 0x00, 0x40, 0xff, 0xff}, // 0.25 is 16383.75
	}
	type result struct {
		format gpu.TextureFormat
		data   []byte
		err    error
	}
	results := make(chan result, len(want))
	drawn := make(chan int, 1)
	var supported bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		supported = cx.Env().SupportsGPU()
		var draw func(f *gpu.Frame)
		return gpu.View(cx, gpu.ViewProps{
			Style:   core.Style{Width: core.Pt(50), Height: core.Pt(50)},
			OnError: func(err gpu.Error) { t.Errorf("GPU error: %v", err) },
			OnReady: func(dev *gpu.Device) {
				if !dev.SupportsFormatUsage(gpu.FormatRGBA32F, gpu.FormatUsageSampled) {
					t.Error("RGBA32F cannot be sampled")
					drawn <- 0
					return
				}
				data, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 1, Height: 1, Format: gpu.FormatRGBA32F, Usage: gpu.TextureSampled | gpu.TextureCopyDst})
				if err != nil {
					t.Error(err)
				}
				dev.WriteTexture(data, gpu.TextureCopy{}, src, gpu.DataLayout{BytesPerRow: 16})
				bgl, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Visibility: gpu.StageFragment, Type: gpu.BindingTexture}})
				if err != nil {
					t.Error(err)
				}
				group, err := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{{Texture: data}})
				if err != nil {
					t.Error(err)
				}
				draw = func(f *gpu.Frame) {
					targets := map[gpu.TextureFormat]*gpu.Texture{}
					for format := range want {
						if !dev.SupportsFormatUsage(format, gpu.FormatUsageRenderable) {
							t.Logf("%s cannot be drawn to", format)
							continue
						}
						tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 1, Height: 1, Format: format, Usage: gpu.TextureRenderAttachment | gpu.TextureCopySrc})
						if err != nil {
							t.Error(err)
							continue
						}
						pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
							Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
							Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
							Layouts:  []*gpu.BindGroupLayout{bgl},
							Targets:  []gpu.ColorTargetState{{Format: format}},
						})
						if err != nil {
							t.Error(err)
							continue
						}
						p := f.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: tex, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}}})
						p.SetPipeline(pipe)
						p.SetBindGroup(0, group)
						p.Draw(3, 0)
						p.End()
						targets[format] = tex
					}
					f.Submit()
					for format, tex := range targets {
						dev.ReadTexture(tex, gpu.TextureRegion{Width: 1, Height: 1}, func(data []byte, err error) { results <- result{format, data, err} })
					}
					drawn <- len(targets)
				}
			},
			OnFrame: func(f *gpu.Frame) {
				if d := draw; d != nil {
					draw = nil
					d(f)
				}
			},
		})
	}, nsgotest.Size(300, 200), nsgotest.Measure())
	if !supported {
		t.Skip("GPUView does not draw in this environment")
	}
	app.WaitUntil(10*time.Second, func() bool { return len(drawn) == 1 })
	for range <-drawn {
		app.WaitUntil(10*time.Second, func() bool { return len(results) > 0 })
		r := <-results
		if r.err != nil || !bytes.Equal(r.data, want[r.format]) {
			t.Errorf("%s = %x (%v), want %x", r.format, r.data, r.err, want[r.format])
		}
	}
}

const storageWGSL = `
@group(0) @binding(0) var dst: texture_storage_2d<rgba8unorm, write>;

@compute @workgroup_size(4, 4)
fn red(@builtin(global_invocation_id) gid: vec3<u32>) {
	textureStore(dst, vec2<i32>(gid.xy), vec4<f32>(1.0, 0.0, 0.0, 1.0));
}

@compute @workgroup_size(4, 4)
fn green(@builtin(global_invocation_id) gid: vec3<u32>) {
	textureStore(dst, vec2<i32>(gid.xy), vec4<f32>(0.0, 1.0, 0.0, 1.0));
}
`

// TestViewStorageSubresources writes two mip levels and two array layers of a texture in passes of one frame and reads both back. A device that reports no StorageSubresources must refuse the second with ErrUnsupported, and still write level 0 of layer 0: ANGLE before google/angle@57524dc99ea5 put the second write in the first level instead (#6023).
func TestViewStorageSubresources(t *testing.T) {
	mod := gpu.MustCompileWGSL(storageWGSL)
	type result struct {
		sub  gpu.TextureRegion
		want []byte
		data []byte
		err  error
	}
	results := make(chan result, 6)
	drawn := make(chan int, 1)
	var supported bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		supported = cx.Env().SupportsGPU()
		var draw func(f *gpu.Frame)
		return gpu.View(cx, gpu.ViewProps{
			Style:   core.Style{Width: core.Pt(50), Height: core.Pt(50)},
			OnError: func(err gpu.Error) { t.Errorf("GPU error: %v", err) },
			OnReady: func(dev *gpu.Device) {
				features := dev.Capabilities().Features
				t.Logf("StorageTextures %t, StorageSubresources %t", features.StorageTextures, features.StorageSubresources)
				if !features.StorageTextures {
					drawn <- 0
					return
				}
				layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture}})
				if err != nil {
					t.Error(err)
				}
				var pipes [2]*gpu.ComputePipeline
				for i, entry := range []string{"red", "green"} {
					pipes[i], err = dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{Compute: gpu.ShaderStage{Module: mod, EntryPoint: entry}, Layouts: []*gpu.BindGroupLayout{layout}})
					if err != nil {
						t.Error(err)
					}
				}
				colors := [2][]byte{{255, 0, 0, 255}, {0, 255, 0, 255}}
				draw = func(f *gpu.Frame) {
					var reads []func()
					for _, subs := range [][2]gpu.TextureRegion{
						{{}, {MipLevel: 1}},
						{{}, {ArrayLayer: 1}},
						{{MipLevel: 1, ArrayLayer: 1}, {ArrayLayer: 1}},
					} {
						tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim2DArray, Width: 8, Height: 8, Layers: 2, MipLevels: 2, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureCopySrc})
						if err != nil {
							t.Error(err)
							continue
						}
						for i, sub := range subs {
							group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Texture: tex, MipLevel: sub.MipLevel, ArrayLayer: sub.ArrayLayer}})
							if !features.StorageSubresources && (sub.MipLevel != 0 || sub.ArrayLayer != 0) {
								if !errors.Is(err, gpu.ErrUnsupported) {
									t.Errorf("CreateBindGroup of level %d, layer %d = %v, want ErrUnsupported", sub.MipLevel, sub.ArrayLayer, err)
								}
								continue
							}
							if err != nil {
								t.Error(err)
								continue
							}
							p := f.BeginComputePass()
							p.SetPipeline(pipes[i])
							p.SetBindGroup(0, group)
							if err := p.Dispatch(2, 2, 1); err != nil {
								t.Error(err)
							}
							p.End()
							sub.Width, sub.Height = 1, 1
							reads = append(reads, func() {
								dev.ReadTexture(tex, sub, func(data []byte, err error) { results <- result{sub, colors[i], data, err} })
							})
						}
					}
					f.Submit()
					for _, read := range reads {
						read()
					}
					drawn <- len(reads)
				}
			},
			OnFrame: func(f *gpu.Frame) {
				if d := draw; d != nil {
					draw = nil
					d(f)
				}
			},
		})
	}, nsgotest.Size(300, 200), nsgotest.Measure())
	if !supported {
		t.Skip("gpu.View is not supported here")
	}
	app.WaitUntil(10*time.Second, func() bool { return len(drawn) == 1 })
	for range <-drawn {
		app.WaitUntil(10*time.Second, func() bool { return len(results) > 0 })
		if r := <-results; r.err != nil || !bytes.Equal(r.data, r.want) {
			t.Errorf("level %d, layer %d reads back %v, %v, want %v", r.sub.MipLevel, r.sub.ArrayLayer, r.data, r.err, r.want)
		}
	}
}

func near(a, b color.RGBA) bool {
	d := func(x, y uint8) bool { return max(x, y)-min(x, y) < 16 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B) && d(a.A, b.A)
}

const drawBasesWGSL = `
struct Out {
	@builtin(position) pos: vec4<f32>,
	@location(0) color: vec4<f32>,
}

fn draw(vertex: u32, instance: u32, stepped: f32) -> Out {
	let x = f32(vertex % 3u % 2u) * 4.0 - 1.0;
	let y = f32(vertex % 3u / 2u) * 4.0 - 1.0;
	return Out(vec4<f32>(x, y, 0.5, 1.0), vec4<f32>(f32(vertex / 3u) / 255.0, f32(instance) / 255.0, stepped, 1.0));
}

@vertex
fn vs_main(@builtin(vertex_index) vertex: u32, @builtin(instance_index) instance: u32) -> Out {
	return draw(vertex, instance, 0.0);
}

@vertex
fn vs_stepped(@builtin(vertex_index) vertex: u32, @builtin(instance_index) instance: u32, @location(0) stepped: f32) -> Out {
	return draw(vertex, instance, stepped / 255.0);
}

@fragment
fn fs_main(@location(0) color: vec4<f32>) -> @location(0) vec4<f32> {
	return color;
}
`

// TestViewDrawsAddTheirBases draws one pixel with each kind of draw, from vertices and instances past the first. Each leaves a third of its first vertex's index, its last instance's index and what a vertex buffer that steps by instance holds for that (#6214). It is the only such check of Android's renderer. The Android emulator loses the first vertex of some draws itself, which it logs (#6732).
func TestViewDrawsAddTheirBases(t *testing.T) {
	mod := gpu.MustCompileWGSL(drawBasesWGSL)
	words := func(v ...uint32) (data []byte) {
		for _, w := range v {
			data = binary.LittleEndian.AppendUint32(data, w)
		}
		return data
	}
	// The index buffer holds 0, 0, 0, 3, 4 and 5.
	args := words(3, 2, 15, 9, 3, 2, 3, 18, 11, 3, 2, 6, 8, 3, 2, 3, 9, 10)
	draws := []struct {
		name string
		draw func(p *gpu.RenderPass, args *gpu.Buffer) error
		want [3]byte
	}{
		{"Draw", func(p *gpu.RenderPass, _ *gpu.Buffer) error { p.Draw(3, 6); return nil }, [3]byte{2, 0}},
		{"DrawIndexed", func(p *gpu.RenderPass, _ *gpu.Buffer) error { p.DrawIndexed(3, 3, 6); return nil }, [3]byte{3, 0}},
		{"DrawIndexed with a negative base vertex", func(p *gpu.RenderPass, _ *gpu.Buffer) error { p.DrawIndexed(3, 3, -3); return nil }, [3]byte{}},
		{"DrawInstanced", func(p *gpu.RenderPass, _ *gpu.Buffer) error { p.DrawInstanced(3, 2, 9, 5); return nil }, [3]byte{3, 6}},
		{"DrawIndexedInstanced", func(p *gpu.RenderPass, _ *gpu.Buffer) error { p.DrawIndexedInstanced(3, 2, 3, 12, 7); return nil }, [3]byte{5, 8}},
		{"DrawIndirect", func(p *gpu.RenderPass, args *gpu.Buffer) error { return p.DrawIndirect(args, 0) }, [3]byte{5, 10}},
		{"DrawIndexedIndirect", func(p *gpu.RenderPass, args *gpu.Buffer) error { return p.DrawIndexedIndirect(args, 16) }, [3]byte{7, 12}},
		{"stepped DrawInstanced", func(p *gpu.RenderPass, _ *gpu.Buffer) error { p.DrawInstanced(3, 2, 3, 4); return nil }, [3]byte{1, 5, 105}},
		{"stepped DrawIndexedInstanced", func(p *gpu.RenderPass, _ *gpu.Buffer) error { p.DrawIndexedInstanced(3, 2, 3, 3, 6); return nil }, [3]byte{2, 7, 107}},
		{"stepped DrawIndirect", func(p *gpu.RenderPass, args *gpu.Buffer) error { return p.DrawIndirect(args, 36) }, [3]byte{2, 9, 109}},
		{"stepped DrawIndexedIndirect", func(p *gpu.RenderPass, args *gpu.Buffer) error { return p.DrawIndexedIndirect(args, 52) }, [3]byte{4, 11, 111}},
	}
	const stepped = 7 // the first draw with vs_stepped
	width := uint32(len(draws))
	type result struct {
		data []byte
		err  error
	}
	results := make(chan result, 8)
	refusals := make(chan error, 8)
	var supported, compute bool
	var adapter string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		supported = cx.Env().SupportsGPU()
		var draw func(f *gpu.Frame)
		return gpu.View(cx, gpu.ViewProps{
			Style: core.Style{Width: core.Pt(50), Height: core.Pt(50)},
			OnError: func(err gpu.Error) {
				if errors.Is(err, gpu.ErrUnsupported) {
					refusals <- err
				} else {
					results <- result{nil, err}
				}
			},
			OnReady: func(dev *gpu.Device) {
				t.Logf("%+v", dev.Capabilities().Adapter)
				compute, adapter = dev.Features().Compute, dev.Capabilities().Adapter.Description
				var failed error
				check := func(err error) { failed = errors.Join(failed, err) }
				buffer := func(usage gpu.BufferUsage, data []byte) *gpu.Buffer {
					b, err := dev.CreateBuffer(cx, gpu.BufferDesc{Usage: usage, Data: data})
					check(err)
					return b
				}
				indexes := buffer(gpu.UsageIndex, words(0, 3<<16, 5<<16|4))
				var steps []uint32
				for i := range 12 {
					steps = append(steps, math.Float32bits(float32(100+i)))
				}
				stepBuffer := buffer(gpu.UsageVertex, words(steps...))
				argBuffer := buffer(gpu.UsageIndirect, args)
				tex, err := dev.CreateTexture(cx, gpu.TextureDesc{Width: width, Height: 1, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureRenderAttachment | gpu.TextureCopySrc})
				check(err)
				var pipes [2]*gpu.Pipeline
				for i, desc := range []gpu.PipelineDesc{
					{Vertex: gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"}},
					{Vertex: gpu.ShaderStage{Module: mod, EntryPoint: "vs_stepped"}, VertexBuffers: []gpu.VertexBufferLayout{{Stride: 4, StepMode: gpu.StepInstance, Attributes: []gpu.VertexAttribute{{Format: gpu.VertexFloat32}}}}},
				} {
					desc.Fragment = gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"}
					desc.Targets = []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}}
					pipes[i], err = dev.CreatePipeline(cx, desc)
					check(err)
				}
				if failed != nil {
					results <- result{nil, failed}
					return
				}
				draw = func(f *gpu.Frame) {
					p := f.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: tex, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: core.RGB(0xffffff)}}})
					p.SetPipeline(pipes[0])
					p.SetIndexBuffer(indexes, gpu.IndexUint16, 0)
					for i, d := range draws {
						if i == stepped {
							p.SetPipeline(pipes[1])
							p.SetVertexBuffer(0, stepBuffer, 0)
						}
						p.SetViewport(float32(i), 0, 1, 1, 0, 1)
						if err := d.draw(p, argBuffer); err != nil {
							t.Errorf("%s: %v", d.name, err)
						}
					}
					p.End()
					f.Submit()
					dev.ReadTexture(tex, gpu.TextureRegion{Width: width, Height: 1}, func(data []byte, err error) { results <- result{data, err} })
				}
			},
			OnFrame: func(f *gpu.Frame) {
				if d := draw; d != nil {
					draw = nil
					d(f)
				}
			},
		})
	}, nsgotest.Size(300, 200), nsgotest.Measure())
	if !supported {
		t.Skip("gpu.View is not supported here")
	}
	app.WaitUntil(10*time.Second, func() bool { return len(results) > 0 })
	r := <-results
	if r.err != nil || len(r.data) < 4*len(draws) {
		t.Fatalf("read %d bytes, %v", len(r.data), r.err)
	}
	// A refused draw leaves the clear color.
	refused, reports := map[string]bool{}, 0
	if nsgotest.Target() == "android" {
		// OpenGL ES gives an indirect draw no first instance, which the vertex buffer of these two needs. One error reports a frame's.
		refused["stepped DrawIndirect"], refused["stepped DrawIndexedIndirect"] = true, true
		reports++
		if !compute {
			// OpenGL ES 3.0 has no indirect draws, nor compute shaders. Each has an error.
			refused["DrawIndirect"], refused["DrawIndexedIndirect"] = true, true
			reports += 2
		}
	}
	app.WaitUntil(10*time.Second, func() bool { return len(refusals) >= reports })
	if len(refusals) != reports {
		t.Errorf("%d errors of refused draws, want %d", len(refusals), reports)
	}
	for len(refusals) > 0 {
		t.Log(<-refusals)
	}
	// The emulator starts gl_VertexID at 0 in a plain OpenGL ES program too: in draws without a vertex array and, on its OpenGL ES 3.0, in every draw without indexes. No other driver is excused.
	emulator := map[string]bool{}
	if strings.Contains(adapter, "Android Emulator OpenGL ES Translator") {
		emulator["Draw"], emulator["DrawInstanced"], emulator["stepped DrawInstanced"] = true, true, !compute
	}
	for i, d := range draws {
		got, want := [3]byte(r.data[4*i:]), d.want
		if refused[d.name] {
			want = [3]byte{255, 255, 255}
		}
		switch {
		case got == want:
		case emulator[d.name] && got == [3]byte{0, want[1], want[2]}:
			t.Logf("%s: the emulator's driver lost the first vertex: vertex, instance and step %v, want %v", d.name, got, want)
		default:
			t.Errorf("%s: vertex, instance and step %v, want %v", d.name, got, want)
		}
	}
}

// TestViewSamplesTexels samples each 16-bit format and each one- and two-channel compressed format the device of a view has, and draws it to an RGBA16F texture it reads back. It is the only such check of Android's renderer.
func TestViewSamplesTexels(t *testing.T) {
	mod := gpu.MustCompileWGSL(testhost.GPUTexelsWGSL)
	cases := slices.Concat(testhost.GPUChannelBlocks(), testhost.GPU16BitTexels())
	results := make(chan error, 2*len(cases))
	drawn := make(chan int, 1)
	var supported bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		supported = cx.Env().SupportsGPU()
		var draw func(f *gpu.Frame)
		return gpu.View(cx, gpu.ViewProps{
			Style:   core.Style{Width: core.Pt(50), Height: core.Pt(50)},
			OnError: func(err gpu.Error) { t.Errorf("GPU error: %v", err) },
			OnReady: func(dev *gpu.Device) {
				check := func(err error) {
					if err != nil {
						t.Error(err)
					}
				}
				if features := dev.Features(); !dev.SupportsFormatUsage(gpu.FormatRGBA16F, gpu.FormatUsageRenderable) {
					t.Log("RGBA16F cannot be drawn to")
					cases = nil
				} else {
					t.Logf("BC %t, ETC2 %t", features.TextureCompressionBC, features.TextureCompressionETC2)
				}
				bgl, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Visibility: gpu.StageFragment, Type: gpu.BindingTexture}})
				check(err)
				pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
					Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
					Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
					Layouts:  []*gpu.BindGroupLayout{bgl},
					Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA16F}},
				})
				check(err)
				draw = func(f *gpu.Frame) {
					type copied struct {
						want testhost.GPUTexels
						tex  *gpu.Texture
					}
					var copies []copied
					uploads := 0
					for _, c := range cases {
						format := gpu.TextureFormat(c.Format)
						if !dev.SupportsFormat(format) {
							t.Logf("no %s on this device", format)
							continue
						}
						t.Logf("sampling %s", format)
						src, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: c.Width, Height: c.Height, Format: format, Usage: gpu.TextureSampled | gpu.TextureCopyDst | gpu.TextureCopySrc})
						check(err)
						dev.WriteTexture(src, gpu.TextureCopy{}, c.Data, gpu.DataLayout{BytesPerRow: c.BytesPerRow})
						if !format.IsCompressed() && dev.SupportsFormatUsage(format, gpu.FormatUsageRenderable) {
							uploads++
							dev.ReadTexture(src, gpu.TextureRegion{Width: c.Width, Height: c.Height}, func(data []byte, err error) {
								if err == nil && !bytes.Equal(data, c.Data) {
									err = fmt.Errorf("%s = %x, want the upload %x", format, data, c.Data)
								}
								results <- err
							})
						}
						group, err := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{{Texture: src}})
						check(err)
						tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: c.Width, Height: c.Height, Format: gpu.FormatRGBA16F, Usage: gpu.TextureRenderAttachment | gpu.TextureCopySrc})
						check(err)
						p := f.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: tex, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}}})
						p.SetPipeline(pipe)
						p.SetBindGroup(0, group)
						p.Draw(3, 0)
						p.End()
						copies = append(copies, copied{c, tex})
					}
					f.Submit()
					for _, c := range copies {
						dev.ReadTexture(c.tex, gpu.TextureRegion{Width: c.want.Width, Height: c.want.Height}, func(data []byte, err error) {
							if err == nil {
								err = c.want.Check(data, c.want.Tolerance)
							}
							results <- err
						})
					}
					drawn <- len(copies) + uploads
				}
			},
			OnFrame: func(f *gpu.Frame) {
				if d := draw; d != nil {
					draw = nil
					d(f)
				}
			},
		})
	}, nsgotest.Size(300, 200), nsgotest.Measure())
	if !supported {
		t.Skip("GPUView does not draw in this environment")
	}
	app.WaitUntil(10*time.Second, func() bool { return len(drawn) == 1 })
	for range <-drawn {
		app.WaitUntil(10*time.Second, func() bool { return len(results) > 0 })
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}
