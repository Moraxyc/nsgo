package testhost

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// GPUFloatCopyWGSL is the shader FloatCopyFrame draws with, which copies a texture with textureLoad.
const GPUFloatCopyWGSL = `
@group(0) @binding(0) var data: texture_2d<f32>;

struct Vary {
	@builtin(position) pos: vec4<f32>,
	@location(0) at: vec2<f32>,
}

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> Vary {
	let x = f32(i & 1u) * 4.0 - 1.0;
	let y = f32(i >> 1u) * 4.0 - 1.0;
	return Vary(vec4<f32>(x, y, 0.5, 1.0), vec2<f32>(1.0 + x, 1.0 - y));
}

@fragment
fn fs_main(in: Vary) -> @location(0) vec4<f32> {
	return textureLoad(data, vec2<i32>(i32(in.at.x), i32(in.at.y)), 0);
}
`

// floatCopyFormats are the formats FloatCopyFrame copies. Format i is readback i+1.
var floatCopyFormats = []driver.GPUTextureFormat{driver.GPUFormatRGBA16Float, driver.GPUFormatRG11B10Float, driver.GPUFormatR32Float, driver.GPUFormatRGBA32Float,
	driver.GPUFormatR16Unorm, driver.GPUFormatRG16Unorm, driver.GPUFormatRGBA16Unorm, driver.GPUFormatR16Float, driver.GPUFormatRG16Float}

// floatCopyData is a 2x2 texture of format, whose rows and channels all differ and which 8-bit pixels cannot hold.
func floatCopyData(format driver.GPUTextureFormat) []byte {
	if slices.Contains(driver.GPU16BitFormats(), format) {
		// Neighboring values that neither 8 bits nor, for the normalized formats, a half float tells apart, and no NaN.
		var data []byte
		for i := range 2 * format.BytesPerPixel() {
			bits := [8]uint16{0x0401, 0xfffe, 0x8001, 0x7ffe, 0x8002, 0xffff, 0x1235, 0xabcd}[i%8] ^ uint16(i/8)<<4
			if format.IsFloat() {
				bits = [8]uint16{0x0401, 0x7bfe, 0xbc01, 0x3bff, 0xbc02, 0x7bff, 0x1235, 0xabcd}[i%8]
			}
			data = binary.LittleEndian.AppendUint16(data, bits)
		}
		return data
	}
	colors := [4][4]float32{{1.5, 2.25, 0.5, 1}, {1000, 0.125, 3, 1}, {0.0625, 40, 7, 1}, {5, 6, 0.75, 1}}
	if format == driver.GPUFormatR32Float || format == driver.GPUFormatRGBA32Float {
		colors[0][0], colors[3][0] = 1.0000001, -70000.25
	}
	bpp := driver.GPUReadbackBytesPerPixel(format)
	data := make([]byte, 4*bpp)
	for i, c := range colors {
		driver.EncodeGPUReadbackPixel(data[i*bpp:], format, c)
	}
	return data
}

// floatCopyRenderable reports whether a device with features f copies format in FloatCopyFrame.
func floatCopyRenderable(f driver.GPUFeatures, format driver.GPUTextureFormat) bool {
	return !format.IsExtended() || f.ExtendedFormatUsage(format)&driver.GPUFormatRenderable != 0
}

// FloatCopyFrame is a frame for a backend's own tests that uploads a texture of each float and 16-bit format the device draws to, copies it to a target of the same format, and reads that back. shader is GPUFloatCopyWGSL compiled.
func FloatCopyFrame(generation uint32, features driver.GPUFeatures, shader driver.GPUShaderStage) driver.GPUFrame {
	vertex, fragment := shader, shader
	vertex.EntryPoint, fragment.EntryPoint = "vs_main", "fs_main"
	const layout = driver.GPUID(100)
	f := driver.GPUFrame{Generation: generation}
	f.Ops = append(f.Ops, driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroupLayout, ID: layout, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{
		Entries: []driver.GPUBindGroupLayoutEntry{{Visibility: driver.GPUStageFragment, Type: driver.GPUBindingTexture}},
	}})
	for i, format := range floatCopyFormats {
		if !floatCopyRenderable(features, format) {
			continue
		}
		src := driver.GPUID(i*4 + 1)
		dst, pipe, group := src+1, src+2, src+3
		desc := driver.GPUTextureDesc{Dimension: driver.GPUDim2D, Width: 2, Height: 2, Format: format}
		from, to := desc, desc
		from.Usage = driver.GPUTextureSampled | driver.GPUTextureCopyDst
		to.Usage = driver.GPUTextureRenderAttachment | driver.GPUTextureCopySrc
		data := floatCopyData(format)
		f.Ops = append(f.Ops,
			driver.GPUResourceOp{Kind: driver.GPUOpCreateTexture, ID: src, Texture: &from},
			driver.GPUResourceOp{Kind: driver.GPUOpWriteTexture, ID: src, Data: data, DataLayout: driver.GPUDataLayout{BytesPerRow: uint32(len(data) / 2)}},
			driver.GPUResourceOp{Kind: driver.GPUOpCreateTexture, ID: dst, Texture: &to},
			driver.GPUResourceOp{Kind: driver.GPUOpCreatePipeline, ID: pipe, Pipeline: &driver.GPUPipelineDesc{
				Vertex: vertex, Fragment: fragment, Layouts: []driver.GPUID{layout},
				Targets: []driver.GPUColorTargetState{{Format: format, WriteMask: driver.GPUColorWriteAll}},
			}},
			driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroup, ID: group, BindGroup: &driver.GPUBindGroupDesc{Layout: layout, Entries: []driver.GPUBindGroupEntry{{Texture: src}}}},
			driver.GPUResourceOp{Kind: driver.GPUOpReadTexture, ID: dst, ReadbackID: uint64(i + 1), ReadbackRegion: driver.GPUTextureRegion{Width: 2, Height: 2}},
		)
		f.Passes = append(f.Passes, driver.GPUPass{
			ColorAttachments: []driver.GPUColorAttachment{{Texture: dst, LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}},
			Commands: []driver.GPUCommand{
				{Kind: driver.GPUCmdSetPipeline, ID: pipe},
				{Kind: driver.GPUCmdSetBindGroup, ID: group},
				{Kind: driver.GPUCmdDraw, U0: 3},
			},
		})
	}
	return f
}

// CheckFloatCopies reports whether events hold every readback of FloatCopyFrame for a device with features f, bit for bit, and no error.
func CheckFloatCopies(features driver.GPUFeatures, events []*driver.GPUEvent) error {
	got := map[uint64]*driver.GPUEvent{}
	for _, ev := range events {
		switch ev.Kind {
		case driver.GPUEventError:
			return fmt.Errorf("GPU error %d: %s", ev.ErrorCode, ev.Message)
		case driver.GPUEventReadback:
			got[ev.ReadbackID] = ev
		}
	}
	for i, format := range floatCopyFormats {
		if !floatCopyRenderable(features, format) {
			continue
		}
		ev := got[uint64(i+1)]
		if ev == nil {
			return fmt.Errorf("%s was not read back", format)
		}
		if want := floatCopyData(format); !bytes.Equal(ev.Pixels, want) {
			return fmt.Errorf("%s = %x (%s), want %x", format, ev.Pixels, ev.Message, want)
		}
	}
	return nil
}
