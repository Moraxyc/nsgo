//go:build darwin

package apple

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
)

func makeAppleASTC4x4Block(r, g, b, a byte) []byte {
	out := make([]byte, 16)
	out[0], out[1] = 0xFC, 0xFD
	for i := 2; i < 8; i++ {
		out[i] = 0xFF
	}
	binary.LittleEndian.PutUint16(out[8:10], uint16(r)<<8|uint16(r))
	binary.LittleEndian.PutUint16(out[10:12], uint16(g)<<8|uint16(g))
	binary.LittleEndian.PutUint16(out[12:14], uint16(b)<<8|uint16(b))
	binary.LittleEndian.PutUint16(out[14:16], uint16(a)<<8|uint16(a))
	return out
}

func makeAppleETC2RGB8Block(r, g, b byte) []byte {
	var hi uint32
	hi |= uint32(r>>4) << 28
	hi |= uint32(r>>4) << 24
	hi |= uint32(g>>4) << 20
	hi |= uint32(g>>4) << 16
	hi |= uint32(b>>4) << 12
	hi |= uint32(b>>4) << 8
	out := make([]byte, 8)
	binary.BigEndian.PutUint32(out[0:4], hi)
	return out
}

func makeAppleETC2RGBA8Block(r, g, b, a byte) []byte {
	out := make([]byte, 16)
	out[0] = a
	copy(out[8:16], makeAppleETC2RGB8Block(r, g, b))
	return out
}

func TestMetalCompressedPixelFormats(t *testing.T) {
	want := map[driver.GPUTextureFormat]uint{
		driver.GPUFormatBC1RGBAUnorm:       mtlPixelFormatBC1RGBA,
		driver.GPUFormatBC1RGBAUnormSRGB:   mtlPixelFormatBC1RGBASRGB,
		driver.GPUFormatBC3RGBAUnorm:       mtlPixelFormatBC3RGBA,
		driver.GPUFormatBC3RGBAUnormSRGB:   mtlPixelFormatBC3RGBASRGB,
		driver.GPUFormatBC7RGBAUnorm:       mtlPixelFormatBC7RGBAUnorm,
		driver.GPUFormatBC7RGBAUnormSRGB:   mtlPixelFormatBC7RGBAUnormSRGB,
		driver.GPUFormatBC6HRGBUfloat:      mtlPixelFormatBC6HRGBUfloat,
		driver.GPUFormatBC6HRGBFloat:       mtlPixelFormatBC6HRGBFloat,
		driver.GPUFormatBC4RUnorm:          mtlPixelFormatBC4RUnorm,
		driver.GPUFormatBC5RGUnorm:         mtlPixelFormatBC5RGUnorm,
		driver.GPUFormatEACR11Unorm:        mtlPixelFormatEACR11Unorm,
		driver.GPUFormatEACRG11Unorm:       mtlPixelFormatEACRG11Unorm,
		driver.GPUFormatETC2RGB8Unorm:      mtlPixelFormatETC2RGB8,
		driver.GPUFormatETC2RGB8UnormSRGB:  mtlPixelFormatETC2RGB8SRGB,
		driver.GPUFormatETC2RGBA8Unorm:     mtlPixelFormatEACRGBA8,
		driver.GPUFormatETC2RGBA8UnormSRGB: mtlPixelFormatEACRGBA8SRGB,
		driver.GPUFormatASTC4x4Unorm:       mtlPixelFormatASTC4x4LDR,
		driver.GPUFormatASTC4x4UnormSRGB:   mtlPixelFormatASTC4x4SRGB,
	}
	for f, mtl := range want {
		if got := gpuPixelFormat(f); got != mtl {
			t.Errorf("gpuPixelFormat(%s) = %d, want %d", f, got, mtl)
		}
	}
}

func TestCompressedAtlasAndCanvasOpsParity(t *testing.T) {
	// 8x4 ASTC 4x4 sRGB atlas: left 4x4 sprite red (240, 32, 16, 255), right 4x4 sprite green (32, 224, 64, 255).
	blocks := append(makeAppleASTC4x4Block(240, 32, 16, 255), makeAppleASTC4x4Block(32, 224, 64, 255)...)
	comp := &driver.CompressedImage{
		Format: driver.CompressedASTC4x4UnormSRGB,
		Width:  8,
		Height: 4,
		Data:   blocks,
	}

	// Verify Metal uploads natively with zero RGBA backing allocation when supported.
	if appleSupportsCompressedFormat(driver.GPUFormatASTC4x4UnormSRGB) {
		im := &loadedImage{}
		if err := loadCompressedCanvas(im, comp, 1); err != nil {
			t.Fatalf("loadCompressedCanvas(ASTC): %v", err)
		}
		defer im.release()
		if im.metal == 0 {
			t.Fatalf("expected Metal compressed texture handle, got 0")
		}
		if im.image != 0 {
			t.Fatalf("expected zero CPU CGImage allocation on native Metal compressed upload")
		}
		if im.bytes != comp.ByteSize() {
			t.Fatalf("im.bytes = %d, want compressed ByteSize %d", im.bytes, comp.ByteSize())
		}
	}

	// Build equivalent PNG atlas for pixel comparison.
	pngImg := image.NewNRGBA(image.Rect(0, 0, 8, 4))
	for y := range 4 {
		for x := range 4 {
			pngImg.SetNRGBA(x, y, color.NRGBA{240, 32, 16, 255})
			pngImg.SetNRGBA(x+4, y, color.NRGBA{32, 224, 64, 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, pngImg); err != nil {
		t.Fatal(err)
	}

	// KTX2 container carrying the same ASTC blocks.
	ktxBytes, err := driver.EncodeKTX2(comp)
	if err != nil {
		t.Fatal(err)
	}

	buildDrawing := func(src driver.ImageSource) *driver.Drawing {
		d := driver.NewDrawing(nil)
		// 1. DrawAtlas: two 4x4 sprites placed at (0,0) and (8,0) scaled 2x -> [0,8)x[0,8) red, [8,16)x[0,8) green.
		d.DrawAtlas(src, []driver.AtlasSprite{
			{
				Rect:      driver.Bounds{Origin: driver.Point{X: 0, Y: 0}, Size: driver.Size{Width: 4, Height: 4}},
				Transform: driver.AtlasTransform{A: 2, D: 2},
			},
			{
				Rect:      driver.Bounds{Origin: driver.Point{X: 4, Y: 0}, Size: driver.Size{Width: 4, Height: 4}},
				Transform: driver.AtlasTransform{A: 2, D: 2, TX: 8},
			},
		})
		// 2. DrawImageIn: full atlas drawn at (0,8) sized 16x8.
		d.DrawImageIn(src, 0, 8, 16, 8)
		// 3. DrawVertices: textured quad sampling right (green) half at (0,16)..(16,24).
		d.DrawVertices(src, []driver.CanvasVertex{
			{Position: driver.Point{X: 0, Y: 16}, TexCoord: driver.Point{X: 4, Y: 0}},
			{Position: driver.Point{X: 16, Y: 16}, TexCoord: driver.Point{X: 8, Y: 0}},
			{Position: driver.Point{X: 0, Y: 24}, TexCoord: driver.Point{X: 4, Y: 4}},
			{Position: driver.Point{X: 16, Y: 16}, TexCoord: driver.Point{X: 8, Y: 0}},
			{Position: driver.Point{X: 16, Y: 24}, TexCoord: driver.Point{X: 8, Y: 4}},
			{Position: driver.Point{X: 0, Y: 24}, TexCoord: driver.Point{X: 4, Y: 4}},
		})
		return d
	}

	sz := driver.Size{Width: 16, Height: 24}
	ref, err := RenderDrawing(buildDrawing(driver.ImageSource{Data: pngBuf.Bytes()}), sz, 1)
	if err != nil {
		t.Fatalf("RenderDrawing(PNG): %v", err)
	}

	assertNear := func(t *testing.T, label string, got *image.RGBA) {
		t.Helper()
		pts := [][2]int{{4, 4}, {12, 4}, {4, 12}, {12, 12}, {8, 20}}
		for _, pt := range pts {
			gp := got.RGBAAt(pt[0], pt[1])
			rp := ref.RGBAAt(pt[0], pt[1])
			for ch, pair := range [][2]byte{{gp.R, rp.R}, {gp.G, rp.G}, {gp.B, rp.B}, {gp.A, rp.A}} {
				diff := int(pair[0]) - int(pair[1])
				if diff < 0 {
					diff = -diff
				}
				if diff > 4 {
					t.Errorf("%s at (%d,%d) ch%d = %d, want %d (got=%+v ref=%+v)", label, pt[0], pt[1], ch, pair[0], pair[1], gp, rp)
				}
			}
		}
	}

	// Native Metal GPU path (Compressed field).
	gpuImg, err := RenderDrawing(buildDrawing(driver.ImageSource{Compressed: comp}), sz, 1)
	if err != nil {
		t.Fatalf("RenderDrawing(ASTC Metal): %v", err)
	}
	assertNear(t, "ASTC Metal", gpuImg)

	// KTX2 container path.
	ktxImg, err := RenderDrawing(buildDrawing(driver.ImageSource{Data: ktxBytes}), sz, 1)
	if err != nil {
		t.Fatalf("RenderDrawing(KTX2): %v", err)
	}
	assertNear(t, "KTX2", ktxImg)

	// Forced CPU one-time fallback path (simulates backend without format support).
	prev := forceAppleCompressedCPUFallback
	forceAppleCompressedCPUFallback = true
	defer func() { forceAppleCompressedCPUFallback = prev }()
	cpuImg, err := RenderDrawing(buildDrawing(driver.ImageSource{Compressed: comp}), sz, 1)
	if err != nil {
		t.Fatalf("RenderDrawing(ASTC CPU fallback): %v", err)
	}
	assertNear(t, "ASTC CPU fallback", cpuImg)
}

func TestMetalGPUETC2SRGBMatchesRGBA8SRGB(t *testing.T) {
	if !appleSupportsCompressedFormat(driver.GPUFormatETC2RGBA8UnormSRGB) {
		t.Skip("Metal device does not support ETC2")
	}
	prog, err := wgsl.CompilePipeline(gpuTestWGSL)
	if err != nil {
		t.Fatal(err)
	}

	drawFmt := func(fm driver.GPUTextureFormat, data []byte) []byte {
		events := make(chan *driver.GPUEvent, 32)
		var layer *GPULayer
		withPool(func() {
			layer = NewGPULayer(driver.GPUViewConfig{SampleCount: 1}, func(ev *driver.GPUEvent) { events <- ev })
			if layer != nil {
				layer.Resize(4, 4, 1)
			}
		})
		if layer == nil {
			t.Skip("Metal unavailable")
		}
		defer func() {
			withPool(layer.Release)
			<-layer.render.done
		}()
		next := func() *driver.GPUEvent {
			select {
			case ev := <-events:
				if ev.Kind == driver.GPUEventError {
					t.Fatalf("GPU error %d: %s", ev.ErrorCode, ev.Message)
				}
				return ev
			case <-time.After(15 * time.Second):
				t.Fatal("no GPU event")
				return nil
			}
		}
		ready := next()
		if ready.Kind != driver.GPUEventDeviceReady {
			t.Fatalf("expected DeviceReady, got %+v", ready)
		}
		if !ready.Features.SupportsCompressedFormat(fm) && fm.IsCompressed() {
			t.Fatalf("DeviceReady did not advertise support for %s: %+v", fm, ready.Features)
		}
		quad := gpuFloats(
			-1, -1, 0, 0, 1,
			1, -1, 0, 1, 1,
			1, 1, 0, 1, 0,
			-1, -1, 0, 0, 1,
			1, 1, 0, 1, 0,
			-1, 1, 0, 0, 0,
		)
		tintData := gpuFloats(1, 1, 1, 1)
		layer.Submit(driver.GPUFrame{
			Generation: ready.Generation,
			Ops: []driver.GPUResourceOp{
				{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{Size: uint64(len(quad)), Usage: driver.GPUBufferVertex, Data: quad}},
				{Kind: driver.GPUOpCreateBuffer, ID: 2, Buffer: &driver.GPUBufferDesc{Size: uint64(len(tintData)), Usage: driver.GPUBufferUniform, Data: tintData}},
				{Kind: driver.GPUOpCreateTexture, ID: 3, Texture: &driver.GPUTextureDesc{Width: 4, Height: 4, Format: fm, Usage: driver.GPUTextureSampled | driver.GPUTextureCopyDst}},
				{Kind: driver.GPUOpWriteTexture, ID: 3, TextureDst: driver.GPUTextureCopy{Texture: 3}, Data: data},
				{Kind: driver.GPUOpCreateSampler, ID: 4, Sampler: &driver.GPUSamplerDesc{MinFilter: driver.GPUFilterNearest, MagFilter: driver.GPUFilterNearest}},
				{Kind: driver.GPUOpCreateBindGroupLayout, ID: 5, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{Entries: []driver.GPUBindGroupLayoutEntry{
					{Binding: 0, Visibility: driver.GPUStageFragment, Type: driver.GPUBindingUniform},
					{Binding: 1, Visibility: driver.GPUStageFragment, Type: driver.GPUBindingTexture},
					{Binding: 2, Visibility: driver.GPUStageFragment, Type: driver.GPUBindingSampler},
				}}},
				{Kind: driver.GPUOpCreateBindGroup, ID: 6, BindGroup: &driver.GPUBindGroupDesc{Layout: 5, Entries: []driver.GPUBindGroupEntry{
					{Binding: 0, Buffer: 2, Size: 16},
					{Binding: 1, Texture: 3},
					{Binding: 2, Sampler: 4},
				}}},
				{Kind: driver.GPUOpCreatePipeline, ID: 7, Pipeline: &driver.GPUPipelineDesc{
					Vertex:   driver.GPUShaderStage{IR: prog.IR, EntryPoint: "vs_main"},
					Fragment: driver.GPUShaderStage{IR: prog.IR, EntryPoint: "fs_main"},
					Layouts:  []driver.GPUID{5},
					VertexBuffers: []driver.GPUVertexBufferLayout{{
						Stride: 20,
						Attributes: []driver.GPUVertexAttribute{
							{Location: 0, Offset: 0, Format: driver.GPUVertexFloat32x3},
							{Location: 1, Offset: 12, Format: driver.GPUVertexFloat32x2},
						},
					}},
					Targets: []driver.GPUColorTargetState{{Format: ready.SurfaceFormat}},
				}},
				{Kind: driver.GPUOpReadTexture, ReadbackID: 1, ReadbackSurface: true, ReadbackRegion: driver.GPUTextureRegion{Width: 4, Height: 4}},
			},
			Passes: []driver.GPUPass{{
				ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}},
				Commands: []driver.GPUCommand{
					{Kind: driver.GPUCmdSetPipeline, ID: 7},
					{Kind: driver.GPUCmdSetBindGroup, Slot: 0, ID: 6},
					{Kind: driver.GPUCmdSetVertexBuffer, Slot: 0, ID: 1},
					{Kind: driver.GPUCmdDraw, U0: 6},
				},
			}},
		})
		for {
			ev := next()
			if ev.Kind == driver.GPUEventReadback {
				return ev.Pixels
			}
		}
	}

	// Mid-gray 138 in sRGB -> linearized to ~65/255 when sampled into BGRA8Unorm swapchain.
	rgbaRef := make([]byte, 4*4*4)
	for i := 0; i < len(rgbaRef); i += 4 {
		rgbaRef[i], rgbaRef[i+1], rgbaRef[i+2], rgbaRef[i+3] = 138, 138, 138, 255
	}
	refPx := drawFmt(driver.GPUFormatRGBA8UnormSRGB, rgbaRef)
	etcRGBPx := drawFmt(driver.GPUFormatETC2RGB8UnormSRGB, makeAppleETC2RGB8Block(0x80, 0x80, 0x80))
	etcRGBAPx := drawFmt(driver.GPUFormatETC2RGBA8UnormSRGB, makeAppleETC2RGBA8Block(0x80, 0x80, 0x80, 255))
	for i := range 4 {
		if d := int(etcRGBPx[i]) - int(refPx[i]); d < -3 || d > 3 {
			t.Errorf("Metal ETC2_RGB8_sRGB ch%d = %d, want %d (ref=%v etc=%v)", i, etcRGBPx[i], refPx[i], refPx[:4], etcRGBPx[:4])
		}
		if d := int(etcRGBAPx[i]) - int(refPx[i]); d < -3 || d > 3 {
			t.Errorf("Metal ETC2_RGBA8_sRGB ch%d = %d, want %d (ref=%v etc=%v)", i, etcRGBAPx[i], refPx[i], refPx[:4], etcRGBAPx[:4])
		}
	}
}
