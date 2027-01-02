package testhost

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// GPUTexels is a texture upload and the texels it samples to.
type GPUTexels struct {
	Format        driver.GPUTextureFormat
	Width, Height uint32
	BytesPerRow   uint32
	Data          []byte
	// Texels are the RGBA values in raster order.
	Texels [][4]float32
	// Tolerance is how far a hardware decoder may be from them.
	Tolerance float32
}

// channelBlock is a one-channel 4x4 block and its texels in raster order, over max. The texels were worked out from the Khronos Data Format Specification (RGTC and EAC) in exact fractions, apart from the decoder in internal/driver.
type channelBlock struct {
	block  string
	max    float32
	texels [16]float32
}

var (
	bc4Blocks = [2]channelBlock{
		// 200 and 40, with six values between them.
		{"c82888c6fa779941", 8925, [16]float32{7000, 1400, 6200, 5400, 4600, 3800, 3000, 2200, 2200, 3000, 3800, 4600, 1400, 5400, 7000, 6200}},
		// 30 and 220, with four values between them, 0 and 1.
		{"1edc8753711beea8", 8925, [16]float32{8925, 1050, 0, 7700, 6370, 2380, 5040, 3710, 3710, 3710, 1050, 8925, 0, 7700, 2380, 6370}},
	}
	eac11Blocks = [2]channelBlock{
		// Base 100 and multiplier 5.
		{"64531393735a87e2", 2047, [16]float32{724, 644, 564, 284, 844, 924, 1004, 1284, 1284, 1004, 924, 844, 644, 284, 724, 564}},
		// Base 250 and multiplier 15, which clamp to 1.
		{"faf01393735a87e2", 2047, [16]float32{1644, 1284, 924, 204, 2047, 2047, 2047, 2047, 2047, 2047, 2047, 2047, 1284, 204, 1644, 924}},
	}
	// eac11FineBlock has multiplier 0, whose modifiers are steps of the 11-bit value.
	eac11FineBlock = channelBlock{"010df5e099d022fd", 2047, [16]float32{21, 11, 14, 10, 13, 9, 12, 2, 2, 2, 11, 21, 14, 10, 9, 13}}
)

// channelTexels is a texture of format, two blocks wide, whose first channel shows red and whose second, when green has blocks, shows green.
func channelTexels(format driver.GPUTextureFormat, red, green []channelBlock) GPUTexels {
	c := GPUTexels{Format: format, Width: 8, Height: 4, Texels: make([][4]float32, 32), Tolerance: 1.0 / 255}
	if format == driver.GPUFormatBC4RUnorm || format == driver.GPUFormatBC5RGUnorm {
		// Direct3D allows a decoder approximate weights, within 3%: NVIDIA's takes 3/8 for 2/5. The values of a palette here are at least 22/255 apart.
		c.Tolerance = 8.0 / 255
	}
	for i := range c.Texels {
		c.Texels[i][3] = 1
	}
	for i := range red {
		for ch, blocks := range [][]channelBlock{red, green} {
			if len(blocks) == 0 {
				continue
			}
			b, err := hex.DecodeString(blocks[i].block)
			if err != nil {
				panic(err)
			}
			c.Data = append(c.Data, b...)
			for j, v := range blocks[i].texels {
				c.Texels[j/4*8+i*4+j%4][ch] = v / blocks[i].max
			}
		}
	}
	c.BytesPerRow = uint32(len(c.Data))
	return c
}

// GPUChannelBlocks are textures of the one- and two-channel compressed formats.
func GPUChannelBlocks() []GPUTexels {
	bc4, bc4Swapped := bc4Blocks[:], []channelBlock{bc4Blocks[1], bc4Blocks[0]}
	eac := []channelBlock{eac11Blocks[0], eac11FineBlock}
	return []GPUTexels{
		channelTexels(driver.GPUFormatBC4RUnorm, bc4, nil),
		channelTexels(driver.GPUFormatBC5RGUnorm, bc4, bc4Swapped),
		channelTexels(driver.GPUFormatEACR11Unorm, eac, nil),
		channelTexels(driver.GPUFormatEACRG11Unorm, eac, eac11Blocks[:]),
	}
}

// half16s are half floats and their values, worked out by hand.
var half16s = [8]struct {
	bits  uint16
	value float32
}{{0x3c00, 1}, {0xc000, -2}, {0x3555, 1365.0 / 4096}, {0x7bff, 65504}, {0x0000, 0}, {0xb800, -0.5}, {0x0400, 1.0 / 16384}, {0x4248, 3.140625}}

var unorm16s = [8]uint16{0xffff, 0x8000, 0x1234, 0xfffe, 0x0000, 0x0101, 0x7fff, 0xabcd}

// GPU16BitTexels are textures of the 16-bit formats, 8 by 4 texels whose rows and channels all differ.
func GPU16BitTexels() []GPUTexels {
	var out []GPUTexels
	for _, f := range driver.GPU16BitFormats() {
		bpp := f.BytesPerPixel()
		c := GPUTexels{Format: f, Width: 8, Height: 4, BytesPerRow: 8 * bpp, Texels: make([][4]float32, 32)}
		if f.IsUnorm16() {
			c.Tolerance = 1e-6 // A device may divide by 65535 inexactly; a step is 15 times this.
		}
		for i := range c.Texels {
			c.Texels[i][3] = 1
			for ch := range int(bpp / 2) {
				n := (i + i/8 + ch*3) % 8
				bits, v := half16s[n].bits, half16s[n].value
				if f.IsUnorm16() {
					bits = unorm16s[n]
					v = float32(bits) / 65535
				}
				c.Data = binary.LittleEndian.AppendUint16(c.Data, bits)
				c.Texels[i][ch] = v
			}
		}
		out = append(out, c)
	}
	return out
}

// GPUTexelsWGSL is the shader GPUTexelsFrame draws with, which copies a texture with textureLoad.
const GPUTexelsWGSL = `
@group(0) @binding(0) var data: texture_2d<f32>;

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let x = f32(i & 1u) * 4.0 - 1.0;
	let y = f32(i >> 1u) * 4.0 - 1.0;
	return vec4<f32>(x, y, 0.5, 1.0);
}

@fragment
fn fs_main(@builtin(position) p: vec4<f32>) -> @location(0) vec4<f32> {
	return textureLoad(data, vec2<i32>(p.xy), 0);
}
`

// GPUTexelsFrame is a frame for a backend's own tests that uploads each of cases, copies it to an RGBA16Float target and reads that back. shader is GPUTexelsWGSL compiled. The caller leaves out the formats the device lacks.
func GPUTexelsFrame(generation uint32, cases []GPUTexels, shader driver.GPUShaderStage) driver.GPUFrame {
	vertex, fragment := shader, shader
	vertex.EntryPoint, fragment.EntryPoint = "vs_main", "fs_main"
	const layout, pipe = driver.GPUID(1), driver.GPUID(2)
	f := driver.GPUFrame{Generation: generation, Ops: []driver.GPUResourceOp{
		{Kind: driver.GPUOpCreateBindGroupLayout, ID: layout, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{
			Entries: []driver.GPUBindGroupLayoutEntry{{Visibility: driver.GPUStageFragment, Type: driver.GPUBindingTexture}},
		}},
		{Kind: driver.GPUOpCreatePipeline, ID: pipe, Pipeline: &driver.GPUPipelineDesc{
			Vertex: vertex, Fragment: fragment, Layouts: []driver.GPUID{layout},
			Targets: []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA16Float, WriteMask: driver.GPUColorWriteAll}},
		}},
	}}
	for i, c := range cases {
		src := driver.GPUID(i*3 + 10)
		dst, group := src+1, src+2
		desc := driver.GPUTextureDesc{Dimension: driver.GPUDim2D, Width: c.Width, Height: c.Height}
		from, to := desc, desc
		from.Format, from.Usage = c.Format, driver.GPUTextureSampled|driver.GPUTextureCopyDst
		to.Format, to.Usage = driver.GPUFormatRGBA16Float, driver.GPUTextureRenderAttachment|driver.GPUTextureCopySrc
		f.Ops = append(f.Ops,
			driver.GPUResourceOp{Kind: driver.GPUOpCreateTexture, ID: src, Texture: &from},
			driver.GPUResourceOp{Kind: driver.GPUOpWriteTexture, ID: src, TextureDst: driver.GPUTextureCopy{Texture: src}, Data: c.Data, DataLayout: driver.GPUDataLayout{BytesPerRow: c.BytesPerRow}},
			driver.GPUResourceOp{Kind: driver.GPUOpCreateTexture, ID: dst, Texture: &to},
			driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroup, ID: group, BindGroup: &driver.GPUBindGroupDesc{Layout: layout, Entries: []driver.GPUBindGroupEntry{{Texture: src}}}},
			driver.GPUResourceOp{Kind: driver.GPUOpReadTexture, ID: dst, ReadbackID: uint64(i + 1), ReadbackRegion: driver.GPUTextureRegion{Width: c.Width, Height: c.Height}},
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

// CheckGPUTexels reports whether events hold every readback of GPUTexelsFrame for cases, and no error.
func CheckGPUTexels(cases []GPUTexels, events []*driver.GPUEvent) error {
	got := map[uint64]*driver.GPUEvent{}
	for _, ev := range events {
		switch ev.Kind {
		case driver.GPUEventError:
			return fmt.Errorf("GPU error %d: %s", ev.ErrorCode, ev.Message)
		case driver.GPUEventReadback:
			got[ev.ReadbackID] = ev
		}
	}
	for i, c := range cases {
		ev := got[uint64(i+1)]
		if ev == nil {
			return fmt.Errorf("%s was not read back", c.Format)
		}
		if ev.Message != "" {
			return fmt.Errorf("%s: %s", c.Format, ev.Message)
		}
		if err := c.Check(ev.Pixels, c.Tolerance); err != nil {
			return err
		}
	}
	return nil
}

// Check reports whether halves, an RGBA16Float readback of c, are its texels within tolerance and the rounding of a half float.
func (c GPUTexels) Check(halves []byte, tolerance float32) error {
	if len(halves) != len(c.Texels)*8 {
		return fmt.Errorf("%s: %d bytes read back, want %d", c.Format, len(halves), len(c.Texels)*8)
	}
	for i, want := range c.Texels {
		for ch, w := range want {
			v := half(binary.LittleEndian.Uint16(halves[i*8+ch*2:]))
			if d := math.Abs(float64(v - w)); !(d <= float64(tolerance)+math.Abs(float64(w))/2048) {
				return fmt.Errorf("%s texel (%d, %d) channel %d = %g, want %g", c.Format, i%int(c.Width), i/int(c.Width), ch, v, w)
			}
		}
	}
	return nil
}

// half is the value of the half float with bits h.
func half(h uint16) float32 {
	sign := float64(1)
	if h&0x8000 != 0 {
		sign = -1
	}
	exp, frac := int(h>>10&0x1f), float64(h&0x3ff)
	switch exp {
	case 0:
		return float32(sign * math.Ldexp(frac, -24))
	case 31:
		return float32(math.NaN())
	default:
		return float32(sign * math.Ldexp(1024+frac, exp-25))
	}
}

// SupportedGPUTexels are the cases whose format a device with features f creates. It logs the others.
func SupportedGPUTexels(logf func(string, ...any), f driver.GPUFeatures, cases []GPUTexels) []GPUTexels {
	var out []GPUTexels
	for _, c := range cases {
		if f.SupportsCompressedFormat(c.Format) || f.ExtendedFormatUsage(c.Format)&driver.GPUFormatSampled != 0 {
			out = append(out, c)
		} else {
			logf("no %s on this device", c.Format)
		}
	}
	return out
}
