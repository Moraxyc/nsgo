package vkgpu

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
)

func TestVulkanCompressedFormatMapping(t *testing.T) {
	want := map[driver.GPUTextureFormat]uint32{
		driver.GPUFormatBC1RGBAUnorm:       133,
		driver.GPUFormatBC1RGBAUnormSRGB:   134,
		driver.GPUFormatBC3RGBAUnorm:       137,
		driver.GPUFormatBC3RGBAUnormSRGB:   138,
		driver.GPUFormatBC4RUnorm:          139,
		driver.GPUFormatBC5RGUnorm:         141,
		driver.GPUFormatBC6HRGBUfloat:      143,
		driver.GPUFormatBC6HRGBFloat:       144,
		driver.GPUFormatBC7RGBAUnorm:       145,
		driver.GPUFormatBC7RGBAUnormSRGB:   146,
		driver.GPUFormatETC2RGB8Unorm:      147,
		driver.GPUFormatETC2RGB8UnormSRGB:  148,
		driver.GPUFormatETC2RGBA8Unorm:     151,
		driver.GPUFormatETC2RGBA8UnormSRGB: 152,
		driver.GPUFormatEACR11Unorm:        153,
		driver.GPUFormatEACRG11Unorm:       155,
		driver.GPUFormatASTC4x4Unorm:       157,
		driver.GPUFormatASTC4x4UnormSRGB:   158,
	}
	all := driver.GPUFeatures{TextureCompressionBC: true, TextureCompressionETC2: true, TextureCompressionASTC: true}
	for _, f := range all.SupportedCompressedFormats() {
		if _, ok := want[f]; !ok {
			t.Errorf("compressed format %s has no expected VkFormat in this test", f)
		}
	}
	for f, vk := range want {
		if got, ok := vkTextureFormat(f); !ok || got != vk {
			t.Errorf("vkTextureFormat(%s) = %d, %v, want %d", f, got, ok, vk)
		}
	}
}

func TestVulkanCompressedFormatSupport(t *testing.T) {
	const usable = vkFormatFeatureSampledImageBit | vkFormatFeatureTransferSrcBit | vkFormatFeatureTransferDstBit
	var feats vkPhysicalDeviceFeatures
	feats.flags[vkFeatureTextureCompressionBC] = 1
	feats.flags[vkFeatureTextureCompressionASTCLDR] = 1
	got := compressedFormatSupport(feats, func(vk uint32) uint32 {
		switch vk {
		case vkFormatBC7SrgbBlock:
			return vkFormatFeatureSampledImageBit // no transfers
		case vkFormatETC2R8G8B8UnormBlock:
			return usable // family feature off
		}
		return usable
	})
	if !got.TextureCompressionBC || got.TextureCompressionETC2 || !got.TextureCompressionASTC {
		t.Errorf("flags BC=%v ETC2=%v ASTC=%v, want true false true", got.TextureCompressionBC, got.TextureCompressionETC2, got.TextureCompressionASTC)
	}
	want := []driver.GPUTextureFormat{
		driver.GPUFormatBC1RGBAUnorm, driver.GPUFormatBC1RGBAUnormSRGB,
		driver.GPUFormatBC3RGBAUnorm, driver.GPUFormatBC3RGBAUnormSRGB,
		driver.GPUFormatBC4RUnorm, driver.GPUFormatBC5RGUnorm,
		driver.GPUFormatBC7RGBAUnorm,
		driver.GPUFormatBC6HRGBUfloat, driver.GPUFormatBC6HRGBFloat,
		driver.GPUFormatASTC4x4Unorm, driver.GPUFormatASTC4x4UnormSRGB,
	}
	gotSorted, wantSorted := slices.Clone(got.CompressedFormats), slices.Clone(want)
	slices.Sort(gotSorted)
	slices.Sort(wantSorted)
	if !slices.Equal(gotSorted, wantSorted) {
		t.Errorf("CompressedFormats = %v, want %v", got.CompressedFormats, want)
	}

	if none := compressedFormatSupport(vkPhysicalDeviceFeatures{}, func(uint32) uint32 { return usable }); none.TextureCompressionBC || none.TextureCompressionETC2 || none.TextureCompressionASTC || len(none.SupportedCompressedFormats()) != 0 {
		t.Errorf("no compression features: %+v, want none", none)
	}
}

func bc1Block(c0, c1 uint16, indices uint32) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint16(b[0:], c0)
	binary.LittleEndian.PutUint16(b[2:], c1)
	binary.LittleEndian.PutUint32(b[4:], indices)
	return b
}

// etc2RGB8Block is an individual-mode ETC2 block of one 4-bit color per channel with table 0 and every pixel index 0.
func etc2RGB8Block(r, g, b byte) []byte {
	var hi uint32
	hi |= uint32(r>>4)<<28 | uint32(r>>4)<<24
	hi |= uint32(g>>4)<<20 | uint32(g>>4)<<16
	hi |= uint32(b>>4)<<12 | uint32(b>>4)<<8
	out := make([]byte, 8)
	binary.BigEndian.PutUint32(out, hi)
	return out
}

// astc4x4Block is an ASTC void-extent block: a 4x4 block of one color.
func astc4x4Block(r, g, b, a byte) []byte {
	out := make([]byte, 16)
	out[0], out[1] = 0xFC, 0xFD
	for i := 2; i < 8; i++ {
		out[i] = 0xFF
	}
	binary.LittleEndian.PutUint16(out[8:], uint16(r)<<8|uint16(r))
	binary.LittleEndian.PutUint16(out[10:], uint16(g)<<8|uint16(g))
	binary.LittleEndian.PutUint16(out[12:], uint16(b)<<8|uint16(b))
	binary.LittleEndian.PutUint16(out[14:], uint16(a)<<8|uint16(a))
	return out
}

func halfToFloat32(h uint16) float32 {
	sign := uint32(h>>15) << 31
	exp := uint32(h>>10) & 0x1f
	mant := uint32(h) & 0x3ff
	switch exp {
	case 0:
		f := float32(mant) / 1024 / 16384
		if sign != 0 {
			f = -f
		}
		return f
	case 0x1f:
		return math.Float32frombits(sign | 0x7f800000 | mant<<13)
	}
	return math.Float32frombits(sign | (exp+112)<<23 | mant<<13)
}

const compressedProbeWGSL = `
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var<storage, read_write> texels: array<vec4<f32>>;

@compute @workgroup_size(1)
fn probe(@builtin(global_invocation_id) gid: vec3<u32>) {
	let p = vec2<i32>(i32(gid.x), i32(gid.y));
	texels[gid.y * 8u + gid.x] = textureLoad(tex, p, 0);
	if (gid.x < 4u && gid.y < 4u) {
		texels[64u + gid.y * 4u + gid.x] = textureLoad(tex, p, 1);
	}
	if (gid.x < 2u && gid.y < 2u) {
		texels[80u + gid.y * 2u + gid.x] = textureLoad(tex, p, 2);
	}
}
`

// compressedLevel is one mip level upload: its block bytes and the bytes between block rows.
type compressedLevel struct {
	data        []byte
	bytesPerRow uint32
}

// newTestHeadless makes a compute device on the machine's Vulkan GPU or, with allowSoftware, on a software implementation where it has none.
func newTestHeadless(allowSoftware bool, emit func(*driver.GPUEvent)) (*Headless, error) {
	cfg := driver.GPUViewConfig{ColorFormat: driver.GPUFormatRGBA8Unorm}
	h, err := NewHeadless(cfg, 1, 1, false, emit)
	if err != nil && allowSoftware {
		return NewHeadless(cfg, 1, 1, true, emit)
	}
	return h, err
}

// readCompressedTexels uploads an 8x8 texture of format with three levels, the last of them 2x2 and so smaller than its block, and returns the 64 texels of level 0, the 16 of level 1 and the 4 of level 2, read with textureLoad in a compute pass. It skips when the device, a software one only with allowSoftware, lacks the format.
func readCompressedTexels(t *testing.T, format driver.GPUTextureFormat, levels [3]compressedLevel, allowSoftware bool) [][4]float32 {
	t.Helper()
	var errs []*driver.GPUEvent
	readbacks := map[uint64]*driver.GPUEvent{}
	h, err := newTestHeadless(allowSoftware, func(ev *driver.GPUEvent) {
		switch ev.Kind {
		case driver.GPUEventError:
			errs = append(errs, ev)
		case driver.GPUEventReadback:
			readbacks[ev.ReadbackID] = ev
		}
	})
	if err != nil {
		t.Skipf("no hardware Vulkan compute device: %v", err)
	}
	defer h.Release()
	if f := h.Ready().Features; !f.SupportsCompressedFormat(format) && f.ExtendedFormatUsage(format) == 0 {
		t.Skipf("%s does not support %s", h.Ready().Adapter.Description, format)
	}

	pp, err := wgsl.CompilePipeline(compressedProbeWGSL)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}
	const n = 64 + 16 + 4
	ops := []driver.GPUResourceOp{
		{Kind: driver.GPUOpCreateTexture, ID: 1, Texture: &driver.GPUTextureDesc{
			Dimension: driver.GPUDim2D, Width: 8, Height: 8, MipLevels: 3, Format: format,
			Usage: driver.GPUTextureSampled | driver.GPUTextureCopyDst,
		}},
	}
	for mip, lv := range levels {
		ops = append(ops, driver.GPUResourceOp{
			Kind: driver.GPUOpWriteTexture, ID: 1,
			TextureDst: driver.GPUTextureCopy{Texture: 1, MipLevel: uint32(mip)},
			DataLayout: driver.GPUDataLayout{BytesPerRow: lv.bytesPerRow},
			Data:       lv.data,
		})
	}
	ops = append(ops,
		driver.GPUResourceOp{Kind: driver.GPUOpCreateBuffer, ID: 2, Buffer: &driver.GPUBufferDesc{Size: n * 16, Usage: driver.GPUBufferStorage | driver.GPUBufferCopySrc}},
		driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroupLayout, ID: 3, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{Entries: []driver.GPUBindGroupLayoutEntry{
			{Binding: 0, Visibility: driver.GPUStageCompute, Type: driver.GPUBindingTexture},
			{Binding: 1, Visibility: driver.GPUStageCompute, Type: driver.GPUBindingStorage},
		}}},
		driver.GPUResourceOp{Kind: driver.GPUOpCreateBindGroup, ID: 4, BindGroup: &driver.GPUBindGroupDesc{Layout: 3, Entries: []driver.GPUBindGroupEntry{
			{Binding: 0, Texture: 1},
			{Binding: 1, Buffer: 2},
		}}},
		driver.GPUResourceOp{Kind: driver.GPUOpCreateComputePipeline, ID: 5, ComputePipeline: &driver.GPUComputePipelineDesc{
			Compute: driver.GPUShaderStage{IR: pp.IR, EntryPoint: "probe"},
			Layouts: []driver.GPUID{3},
		}},
		driver.GPUResourceOp{Kind: driver.GPUOpReadBuffer, ID: 2, ReadbackID: 1, ReadbackSize: n * 16},
	)
	h.Submit(driver.GPUFrame{
		Ops: ops,
		Passes: []driver.GPUPass{{
			IsCompute: true,
			Commands: []driver.GPUCommand{
				{Kind: driver.GPUCmdSetComputePipeline, ID: 5},
				{Kind: driver.GPUCmdSetBindGroup, Slot: 0, ID: 4},
				{Kind: driver.GPUCmdDispatch, U0: 8, U1: 8, U2: 1},
			},
		}},
	})
	h.Wait()
	if len(errs) > 0 {
		t.Fatalf("Vulkan GPU errors: %+v", errs)
	}
	rb := readbacks[1]
	if rb == nil || rb.Message != "" || len(rb.Pixels) != n*16 {
		t.Fatalf("texel readback: %+v", rb)
	}
	out := make([][4]float32, n)
	for i := range out {
		for c := range 4 {
			out[i][c] = math.Float32frombits(binary.LittleEndian.Uint32(rb.Pixels[i*16+c*4:]))
		}
	}
	return out
}

// TestVulkanHeadlessCompressedTextures uploads BC1, ETC2 and ASTC textures of three levels, level 0 with a padded row pitch and level 2 smaller than a block, and compares what a compute shader samples with the CPU decoder the software device and Metal tests use.
func TestVulkanHeadlessCompressedTextures(t *testing.T) {
	cases := []struct {
		format driver.GPUTextureFormat
		blocks [6][]byte // level 0's four blocks in raster order, then level 1's and level 2's
	}{
		{driver.GPUFormatBC1RGBAUnorm, [6][]byte{
			bc1Block(0xF800, 0x001F, 0xE4E4E4E4),
			bc1Block(0x07E0, 0xF800, 0x1B1B1B1B),
			bc1Block(0xFFFF, 0x0000, 0x55AA55AA),
			bc1Block(0x001F, 0x07E0, 0x00FF00FF),
			bc1Block(0x8410, 0x4208, 0xFFFF0000),
			bc1Block(0xF81F, 0x07FF, 0x1B1BE4E4),
		}},
		{driver.GPUFormatETC2RGB8Unorm, [6][]byte{
			etc2RGB8Block(0xF0, 0x10, 0x10),
			etc2RGB8Block(0x10, 0xF0, 0x10),
			etc2RGB8Block(0x10, 0x10, 0xF0),
			etc2RGB8Block(0x80, 0x80, 0x80),
			etc2RGB8Block(0xC0, 0x40, 0x20),
			etc2RGB8Block(0x20, 0x60, 0xA0),
		}},
		{driver.GPUFormatASTC4x4Unorm, [6][]byte{
			astc4x4Block(255, 0, 0, 255),
			astc4x4Block(0, 255, 0, 128),
			astc4x4Block(0, 0, 255, 255),
			astc4x4Block(200, 100, 50, 0),
			astc4x4Block(10, 20, 30, 40),
			astc4x4Block(90, 180, 255, 200),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.format.String(), func(t *testing.T) {
			bpb := tc.format.BytesPerBlock()
			// Level 0 has two blocks per row and one block of padding after them.
			pitch := 3 * bpb
			level0 := make([]byte, 2*pitch)
			copy(level0, tc.blocks[0])
			copy(level0[bpb:], tc.blocks[1])
			copy(level0[pitch:], tc.blocks[2])
			copy(level0[pitch+bpb:], tc.blocks[3])
			got := readCompressedTexels(t, tc.format, [3]compressedLevel{{level0, pitch}, {tc.blocks[4], 0}, {tc.blocks[5], 0}}, false)

			ref0, err := driver.DecodeCompressedImageToRGBA(&driver.CompressedImage{
				Format: driver.CompressedFormat(tc.format), Width: 8, Height: 8, Premultiplied: true,
				Levels: []driver.CompressedLevel{{BytesPerRow: pitch, Data: level0}},
			})
			if err != nil {
				t.Fatal(err)
			}
			ref1, err := driver.DecodeCompressedImageToRGBA(&driver.CompressedImage{
				Format: driver.CompressedFormat(tc.format), Width: 4, Height: 4, Premultiplied: true, Data: tc.blocks[4],
			})
			if err != nil {
				t.Fatal(err)
			}
			ref2, err := driver.DecodeCompressedImageToRGBA(&driver.CompressedImage{
				Format: driver.CompressedFormat(tc.format), Width: 4, Height: 4, Premultiplied: true, Data: tc.blocks[5],
			})
			if err != nil {
				t.Fatal(err)
			}
			// Level 2 is the top-left 2x2 texels of its block.
			want := slices.Concat(ref0.Pix, ref1.Pix, ref2.Pix[0:8], ref2.Pix[16:24])
			// Hardware BC1 decoders approximate the 1/3 and 2/3 palette weights in fixed point within D3D11/Khronos's 3% (±8/255) budget (for example, NVIDIA decodes 6-bit green 63..0 index 2 to 175 vs exact 170).
			tol := 3
			if tc.format == driver.GPUFormatBC1RGBAUnorm {
				tol = 8
			}
			for i, texel := range got {
				for c := range 4 {
					g := int(math.Round(float64(texel[c]) * 255))
					if d := g - int(want[i*4+c]); d < -tol || d > tol {
						t.Errorf("texel %d ch%d = %d, want %d", i, c, g, want[i*4+c])
					}
				}
			}
		})
	}
}

// bc6hReference holds a mode 3 BC6H block and the half-float RGB texels an Apple GPU decoded it to through Metal, as unsigned and signed (internal/driver/testdata/bc6h/reference.txt).
var bc6hReference = []struct {
	format driver.GPUTextureFormat
	block  string
	texels string
}{
	{driver.GPUFormatBC6HRGBUfloat, "2220e432f2fb95247bc93e1997a9b37f", "4d8a1b9d10dd 4d8a1b9d10dd 4d8e1b9f10ec 4d7c1b9610ae 4d971ba3110b 4d781b94109e 4d8e1b9f10ec 4d7c1b9610ae 4d681b75109e 4d801b9810bd 4d7c1b9610ae 4d921ba110fc 4d211b9610ed 4cbe1bc21158 4d781b94109e 4d8a1b9d10dd"},
	{driver.GPUFormatBC6HRGBFloat, "2220e432f2fb95247bc93e1997a9b37f", "dd0a373a21bb dd0a373a21bb dd01373e21d9 dd25372d215c dcf037472216 dd2e3728213d dd01373e21d9 dd25372d215c dd4d36ea213d dd1d3731217a dd25372d215c dcf9374321f8 dddc372c21da dea2378522b1 dd2e3728213d dd0a373a21bb"},
}

// TestVulkanHeadlessBC6HTextures samples BC6H textures whose every block is the reference block and compares the texels, beyond [0, 1] and below 0 included, with Metal's.
func TestVulkanHeadlessBC6HTextures(t *testing.T) {
	for _, ref := range bc6hReference {
		t.Run(ref.format.String(), func(t *testing.T) {
			block, err := hex.DecodeString(ref.block)
			if err != nil {
				t.Fatal(err)
			}
			var want [16][3]float32
			for i, s := range strings.Fields(ref.texels) {
				for c := range 3 {
					v, err := strconv.ParseUint(s[c*4:c*4+4], 16, 16)
					if err != nil {
						t.Fatal(err)
					}
					want[i][c] = halfToFloat32(uint16(v))
				}
			}
			level0 := slices.Concat(block, block, block, block)
			got := readCompressedTexels(t, ref.format, [3]compressedLevel{{level0, 0}, {block, 0}, {block, 0}}, false)
			for i, texel := range got {
				// Level 0 repeats the block in each 4x4 quadrant, level 1 is the block itself and level 2 its top-left 2x2 texels.
				x, y := i%8, i/8
				switch {
				case i >= 80:
					x, y = (i-80)%2, (i-80)/2
				case i >= 64:
					x, y = (i-64)%4, (i-64)/4
				}
				w := want[(y%4)*4+x%4]
				for c := range 3 {
					if d := math.Abs(float64(texel[c] - w[c])); d > 1e-3*max(1, math.Abs(float64(w[c]))) {
						t.Errorf("texel %d ch%d = %g, want %g", i, c, texel[c], w[c])
					}
				}
				if texel[3] != 1 {
					t.Errorf("texel %d alpha = %g, want 1", i, texel[3])
				}
			}
		})
	}
}
