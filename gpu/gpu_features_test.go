package gpu_test

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func packRGB565(r, g, b byte) uint16 {
	return (uint16(r>>3) << 11) | (uint16(g>>2) << 5) | uint16(b>>3)
}

func makeBC1Block(r, g, b byte) []byte {
	c0 := packRGB565(r, g, b)
	out := make([]byte, 8)
	if c0 == 0 {
		binary.LittleEndian.PutUint16(out[0:2], 0xFFFF)
		binary.LittleEndian.PutUint16(out[2:4], 0x0000)
		binary.LittleEndian.PutUint32(out[4:8], 0x55555555)
		return out
	}
	binary.LittleEndian.PutUint16(out[0:2], c0)
	binary.LittleEndian.PutUint16(out[2:4], 0x0000)
	binary.LittleEndian.PutUint32(out[4:8], 0x00000000)
	return out
}

func makeBC3Block(r, g, b, a byte) []byte {
	out := make([]byte, 16)
	out[0] = a
	out[1] = a
	// all 3-bit alpha indices 0 -> a
	copy(out[8:16], makeBC1Block(r, g, b))
	return out
}

func makeETC2RGB8SolidBlock(r, g, b byte) []byte {
	// Individual mode, both subblocks identical 4-bit color, modifier table 0 (+2)
	var hi uint32
	hi |= uint32(r>>4) << 28
	hi |= uint32(r>>4) << 24
	hi |= uint32(g>>4) << 20
	hi |= uint32(g>>4) << 16
	hi |= uint32(b>>4) << 12
	hi |= uint32(b>>4) << 8
	out := make([]byte, 8)
	binary.BigEndian.PutUint32(out[0:4], hi)
	binary.BigEndian.PutUint32(out[4:8], 0)
	return out
}

func makeETC2RGBA8SolidBlock(r, g, b, a byte) []byte {
	out := make([]byte, 16)
	out[0] = a
	out[1] = 0x00 // multiplier=0 -> constant alpha = base
	copy(out[8:16], makeETC2RGB8SolidBlock(r, g, b))
	return out
}

func makeASTC4x4SolidBlock(r, g, b, a byte) []byte {
	out := make([]byte, 16)
	out[0] = 0xFC
	out[1] = 0xFD
	out[2], out[3], out[4], out[5], out[6], out[7] = 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF
	binary.LittleEndian.PutUint16(out[8:10], uint16(r)<<8|uint16(r))
	binary.LittleEndian.PutUint16(out[10:12], uint16(g)<<8|uint16(g))
	binary.LittleEndian.PutUint16(out[12:14], uint16(b)<<8|uint16(b))
	binary.LittleEndian.PutUint16(out[14:16], uint16(a)<<8|uint16(a))
	return out
}

func setBitsLE(buf []byte, bitPos, count int, val uint32) {
	for i := range count {
		if (val>>i)&1 != 0 {
			bp := bitPos + i
			buf[bp>>3] |= 1 << (bp & 7)
		}
	}
}

func makeBC7SolidBlock(r, g, b, a byte) []byte {
	out := make([]byte, 16)
	setBitsLE(out, 6, 1, 1) // Mode 6
	pos := 7
	p := uint32(r & 1)
	for _, ch := range []byte{r, r, g, g, b, b, a, a} {
		setBitsLE(out, pos, 7, uint32(ch>>1))
		pos += 7
	}
	setBitsLE(out, pos, 1, p)
	pos++
	setBitsLE(out, pos, 1, p)
	return out
}

func TestCompressedFormatMetadataAndCapabilities(t *testing.T) {
	allCompressed := []gpu.TextureFormat{
		gpu.FormatBC1RGBAUnorm,
		gpu.FormatBC1RGBAUnormSRGB,
		gpu.FormatBC3RGBAUnorm,
		gpu.FormatBC3RGBAUnormSRGB,
		gpu.FormatBC4RUnorm,
		gpu.FormatBC5RGUnorm,
		gpu.FormatBC6HRGBUfloat,
		gpu.FormatBC6HRGBFloat,
		gpu.FormatBC7RGBAUnorm,
		gpu.FormatBC7RGBAUnormSRGB,
		gpu.FormatETC2RGB8Unorm,
		gpu.FormatETC2RGB8UnormSRGB,
		gpu.FormatETC2RGBA8Unorm,
		gpu.FormatETC2RGBA8UnormSRGB,
		gpu.FormatEACR11Unorm,
		gpu.FormatEACRG11Unorm,
		gpu.FormatASTC4x4Unorm,
		gpu.FormatASTC4x4UnormSRGB,
	}

	sr := gpu.NewSoftwareRenderer(16, 16, gpu.FormatUndefined)
	dev := sr.Device()
	caps := dev.Capabilities()
	if !caps.TimestampQueries {
		t.Fatalf("expected SoftwareRenderer Capabilities().TimestampQueries == true")
	}
	if caps.Adapter.Description == "" || dev.Adapter() != caps.Adapter {
		t.Fatalf("SoftwareRenderer Adapter = %+v (dev=%+v), want populated description", caps.Adapter, dev.Adapter())
	}
	for _, fm := range allCompressed {
		if !fm.IsCompressed() {
			t.Errorf("%s.IsCompressed() = false, want true", fm)
		}
		bw, bh := fm.BlockSize()
		if bw != 4 || bh != 4 {
			t.Errorf("%s.BlockSize() = (%d,%d), want (4,4)", fm, bw, bh)
		}
		if fm.BytesPerBlock() != 8 && fm.BytesPerBlock() != 16 {
			t.Errorf("%s.BytesPerBlock() = %d, want 8 or 16", fm, fm.BytesPerBlock())
		}
		if !dev.SupportsCompressedFormat(fm) {
			t.Errorf("SoftwareRenderer SupportsCompressedFormat(%s) = false, want true", fm)
		}
		if !slices.Contains(dev.CompressedFormats(), fm) {
			t.Errorf("SoftwareRenderer CompressedFormats() missing %s", fm)
		}
		if !slices.Contains(caps.CompressedFormats, fm) {
			t.Errorf("SoftwareRenderer Capabilities().CompressedFormats missing %s", fm)
		}
	}

	// Block-size & usage validation on CreateTexture.
	if _, err := dev.CreateTexture(nil, gpu.TextureDesc{
		Width: 6, Height: 4, Format: gpu.FormatBC1RGBAUnorm, Usage: gpu.TextureSampled,
	}); !errors.Is(err, gpu.ErrInvalidDescriptor) {
		t.Errorf("non-multiple-of-4 BC1 texture got %v, want ErrInvalidDescriptor", err)
	}
	if _, err := dev.CreateTexture(nil, gpu.TextureDesc{
		Width: 4, Height: 4, Format: gpu.FormatBC1RGBAUnorm, Usage: gpu.TextureRenderAttachment,
	}); !errors.Is(err, gpu.ErrInvalidDescriptor) {
		t.Errorf("compressed render attachment got %v, want ErrInvalidDescriptor", err)
	}
	if _, err := dev.CreateTexture(nil, gpu.TextureDesc{
		Width: 4, Height: 4, SampleCount: 4, Format: gpu.FormatBC3RGBAUnorm, Usage: gpu.TextureSampled,
	}); !errors.Is(err, gpu.ErrInvalidDescriptor) {
		t.Errorf("multisampled compressed texture got %v, want ErrInvalidDescriptor", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	if _, err := dev.CreateTextureFromImage(nil, core.ImageSource{Pixels: img}, gpu.TextureDesc{
		Format: gpu.FormatBC1RGBAUnorm,
	}); !errors.Is(err, gpu.ErrInvalidDescriptor) {
		t.Errorf("CreateTextureFromImage compressed got %v, want ErrInvalidDescriptor", err)
	}

	// Device advertising only BC formats rejects ETC2 and ASTC with ErrUnsupported.
	bcOnly := gpu.NewSoftwareRendererFromConfig(16, 16, gpu.SoftwareRendererConfig{Features: &gpu.Features{TextureCompressionBC: true}}).Device()
	if !bcOnly.SupportsCompressedFormat(gpu.FormatBC1RGBAUnorm) {
		t.Errorf("bcOnly should support BC1")
	}
	if !bcOnly.SupportsCompressedFormat(gpu.FormatBC6HRGBUfloat) || !bcOnly.SupportsCompressedFormat(gpu.FormatBC6HRGBFloat) {
		t.Errorf("bcOnly should support BC6H")
	}
	if !bcOnly.SupportsCompressedFormat(gpu.FormatBC4RUnorm) || !bcOnly.SupportsCompressedFormat(gpu.FormatBC5RGUnorm) {
		t.Errorf("bcOnly should support BC4 and BC5")
	}
	if bcOnly.SupportsCompressedFormat(gpu.FormatEACR11Unorm) || bcOnly.SupportsCompressedFormat(gpu.FormatEACRG11Unorm) {
		t.Errorf("bcOnly should not support EAC")
	}
	if bcOnly.SupportsCompressedFormat(gpu.FormatETC2RGB8Unorm) {
		t.Errorf("bcOnly should not support ETC2")
	}
	if bcOnly.SupportsCompressedFormat(gpu.FormatASTC4x4Unorm) {
		t.Errorf("bcOnly should not support ASTC")
	}
	if _, err := bcOnly.CreateTexture(nil, gpu.TextureDesc{
		Width: 4, Height: 4, Format: gpu.FormatETC2RGB8Unorm, Usage: gpu.TextureSampled,
	}); !errors.Is(err, gpu.ErrUnsupported) {
		t.Errorf("bcOnly CreateTexture(ETC2) got %v, want ErrUnsupported", err)
	}

	// A device without BC rejects its every format.
	etc2Only := gpu.NewSoftwareRendererFromConfig(16, 16, gpu.SoftwareRendererConfig{Features: &gpu.Features{TextureCompressionETC2: true}}).Device()
	for _, fm := range []gpu.TextureFormat{gpu.FormatBC7RGBAUnorm, gpu.FormatBC4RUnorm, gpu.FormatBC5RGUnorm, gpu.FormatBC6HRGBUfloat, gpu.FormatBC6HRGBFloat} {
		if _, err := etc2Only.CreateTexture(nil, gpu.TextureDesc{
			Width: 4, Height: 4, Format: fm, Usage: gpu.TextureSampled,
		}); !errors.Is(err, gpu.ErrUnsupported) {
			t.Errorf("etc2Only CreateTexture(%s) got %v, want ErrUnsupported", fm, err)
		}
	}
}

func TestHeadlessCompressedTextureDraw(t *testing.T) {
	texMod := gpu.MustCompileWGSL(texturedWGSL)
	quadVerts := packFloat32s(
		-1, -1, 0.5, 0, 1,
		1, -1, 0.5, 1, 1,
		1, 1, 0.5, 1, 0,
		-1, -1, 0.5, 0, 1,
		1, 1, 0.5, 1, 0,
		-1, 1, 0.5, 0, 0,
	)

	drawSampled := func(t *testing.T, format gpu.TextureFormat, w, h uint32, blocks []byte, blend *gpu.BlendState, clearColor core.Color, viaCopyBuffer bool) *image.RGBA {
		t.Helper()
		sr := gpu.NewSoftwareRenderer(32, 32, gpu.FormatUndefined)
		dev := sr.Device()

		tex, err := dev.CreateTexture(nil, gpu.TextureDesc{
			Label:  "compressed",
			Width:  w,
			Height: h,
			Format: format,
			Usage:  gpu.TextureSampled | gpu.TextureCopyDst,
		})
		if err != nil {
			t.Fatalf("CreateTexture(%s): %v", format, err)
		}
		var stageBuf *gpu.Buffer
		if viaCopyBuffer {
			stageBuf, err = dev.CreateBuffer(nil, gpu.BufferDesc{
				Usage: gpu.UsageCopySrc,
				Data:  blocks,
			})
			if err != nil {
				t.Fatalf("CreateBuffer staging: %v", err)
			}
		} else {
			dev.WriteTexture(tex, gpu.TextureCopy{Texture: tex}, blocks, gpu.DataLayout{})
		}

		samp, _ := dev.CreateSampler(nil, gpu.SamplerDesc{
			MinFilter: gpu.FilterNearest,
			MagFilter: gpu.FilterNearest,
			AddressU:  gpu.AddressClampToEdge,
			AddressV:  gpu.AddressClampToEdge,
		})
		bgl, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
			{Binding: 1, Visibility: gpu.StageFragment, Type: gpu.BindingSampler},
		})
		bg, _ := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{
			{Binding: 0, Texture: tex},
			{Binding: 1, Sampler: samp},
		})
		vb, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageVertex, Data: quadVerts})
		pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
			Vertex:   gpu.ShaderStage{Module: texMod, EntryPoint: "vs_main"},
			Fragment: gpu.ShaderStage{Module: texMod, EntryPoint: "fs_main"},
			Layouts:  []*gpu.BindGroupLayout{bgl},
			VertexBuffers: []gpu.VertexBufferLayout{{
				Stride: 5 * 4,
				Attributes: []gpu.VertexAttribute{
					{Location: 0, Offset: 0, Format: gpu.VertexFloat32x3},
					{Location: 1, Offset: 3 * 4, Format: gpu.VertexFloat32x2},
				},
			}},
			Targets: []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm, Blend: blend}},
		})
		if err != nil {
			t.Fatalf("CreatePipeline: %v", err)
		}

		enc := dev.BeginEncoder()
		if viaCopyBuffer {
			enc.CopyBufferToTexture(
				gpu.BufferCopy{Buffer: stageBuf},
				gpu.TextureCopy{Texture: tex},
				w, h, 1,
			)
		}
		pass := enc.BeginRenderPass(gpu.RenderPassDesc{})
		pass.ClearColor(clearColor)
		pass.SetPipeline(pipe)
		pass.SetBindGroup(0, bg)
		pass.SetVertexBuffer(0, vb, 0)
		pass.Draw(6, 0)
		pass.End()
		dev.Submit(enc.Finish())
		if sr.LastError() != nil {
			t.Fatalf("SoftwareRenderer error (%s): %v", format, sr.LastError())
		}
		return sr.Image()
	}

	t.Run("BC1_TwoBlocks_WriteTexture", func(t *testing.T) {
		// 8x4 BC1 texture: left 4x4 block red, right 4x4 block green.
		data := append(makeBC1Block(255, 0, 0), makeBC1Block(0, 255, 0)...)
		img := drawSampled(t, gpu.FormatBC1RGBAUnorm, 8, 4, data, nil, core.RGB(0x000000), false)
		left := img.RGBAAt(6, 16)
		if left.R < 250 || left.G > 5 || left.B > 5 || left.A != 255 {
			t.Errorf("BC1 left pixel = %+v, want red", left)
		}
		right := img.RGBAAt(26, 16)
		if right.R > 5 || right.G < 250 || right.B > 5 || right.A != 255 {
			t.Errorf("BC1 right pixel = %+v, want green", right)
		}
	})

	t.Run("BC1_SRGB_DecodesToLinear", func(t *testing.T) {
		// Mid-gray ~132 in sRGB should decode linearly to ~58/255 (~0.23).
		midGray := makeBC1Block(132, 132, 132)
		linImg := drawSampled(t, gpu.FormatBC1RGBAUnorm, 4, 4, midGray, nil, core.RGB(0x000000), false)
		srgbImg := drawSampled(t, gpu.FormatBC1RGBAUnormSRGB, 4, 4, midGray, nil, core.RGB(0x000000), false)
		linPx := linImg.RGBAAt(16, 16)
		srgbPx := srgbImg.RGBAAt(16, 16)
		if linPx.R < 120 || srgbPx.R < 40 || srgbPx.R > 80 {
			t.Errorf("linear=%+v srgb=%+v; expected sRGB mid-gray to linearize ~55", linPx, srgbPx)
		}
	})

	t.Run("BC3_AlphaBlended_CopyBufferToTexture", func(t *testing.T) {
		// 4x4 BC3 block: blue (0,0,255) at ~50% alpha (128) blended over red clear color -> (~128, 0, ~128, 255)
		data := makeBC3Block(0, 0, 255, 128)
		img := drawSampled(t, gpu.FormatBC3RGBAUnorm, 4, 4, data, gpu.BlendAlpha(), core.RGB(0xff0000), true)
		px := img.RGBAAt(16, 16)
		if px.R < 118 || px.R > 138 || px.G > 5 || px.B < 118 || px.B > 138 {
			t.Errorf("BC3 blended pixel = %+v, want ~{128 0 128 255}", px)
		}
	})

	t.Run("ETC2_RGB8_And_RGBA8", func(t *testing.T) {
		rgbImg := drawSampled(t, gpu.FormatETC2RGB8Unorm, 4, 4, makeETC2RGB8SolidBlock(0, 240, 240), nil, core.RGB(0x000000), false)
		px := rgbImg.RGBAAt(16, 16)
		if px.R > 10 || px.G < 235 || px.B < 235 || px.A != 255 {
			t.Errorf("ETC2 RGB8 pixel = %+v, want cyan", px)
		}

		// ETC2 RGBA8: yellow (255,255,0) with 50% alpha (128) blended over blue (0,0,255) -> (~128, ~128, ~128)
		rgbaImg := drawSampled(t, gpu.FormatETC2RGBA8Unorm, 4, 4, makeETC2RGBA8SolidBlock(240, 240, 0, 128), gpu.BlendAlpha(), core.RGB(0x0000ff), false)
		bpx := rgbaImg.RGBAAt(16, 16)
		if bpx.R < 115 || bpx.R > 140 || bpx.G < 115 || bpx.G > 140 || bpx.B < 115 || bpx.B > 140 {
			t.Errorf("ETC2 RGBA8 blended pixel = %+v, want ~{128 128 128 255}", bpx)
		}
	})

	t.Run("ETC2_SRGB_MatchesRGBA8SRGB", func(t *testing.T) {
		// Compare sRGB ETC2 RGB8 and RGBA8 against RGBA8UnormSRGB for mid-gray ~138
		// (4-bit 0x88 = 136 plus modifier +2 = 138 -> linear ~0.255 -> ~65/255).
		rgbaRef := make([]byte, 4*4*4)
		for i := 0; i < len(rgbaRef); i += 4 {
			rgbaRef[i], rgbaRef[i+1], rgbaRef[i+2], rgbaRef[i+3] = 138, 138, 138, 255
		}
		refImg := drawSampled(t, gpu.FormatRGBA8UnormSRGB, 4, 4, rgbaRef, nil, core.RGB(0x000000), false)
		linImg := drawSampled(t, gpu.FormatETC2RGB8Unorm, 4, 4, makeETC2RGB8SolidBlock(0x80, 0x80, 0x80), nil, core.RGB(0x000000), false)
		srgbRGBImg := drawSampled(t, gpu.FormatETC2RGB8UnormSRGB, 4, 4, makeETC2RGB8SolidBlock(0x80, 0x80, 0x80), nil, core.RGB(0x000000), false)
		srgbRGBAImg := drawSampled(t, gpu.FormatETC2RGBA8UnormSRGB, 4, 4, makeETC2RGBA8SolidBlock(0x80, 0x80, 0x80, 255), nil, core.RGB(0x000000), false)

		refPx := refImg.RGBAAt(16, 16)
		linPx := linImg.RGBAAt(16, 16)
		rgbPx := srgbRGBImg.RGBAAt(16, 16)
		rgbaPx := srgbRGBAImg.RGBAAt(16, 16)
		if linPx.R < 130 || rgbPx.R > 75 || rgbPx.R < 55 {
			t.Errorf("ETC2 sRGB did not linearize: linear=%+v srgbRGB=%+v ref=%+v", linPx, rgbPx, refPx)
		}
		diff := func(a, b byte) int {
			d := int(a) - int(b)
			if d < 0 {
				return -d
			}
			return d
		}
		if diff(rgbPx.R, refPx.R) > 3 || diff(rgbaPx.R, refPx.R) > 3 || rgbaPx.A != 255 {
			t.Errorf("ETC2 sRGB mismatch vs RGBA8UnormSRGB: rgb=%+v rgba=%+v ref=%+v", rgbPx, rgbaPx, refPx)
		}
	})

	t.Run("BC7_Mode6", func(t *testing.T) {
		img := drawSampled(t, gpu.FormatBC7RGBAUnorm, 4, 4, makeBC7SolidBlock(255, 129, 0, 255), nil, core.RGB(0x000000), false)
		px := img.RGBAAt(16, 16)
		if px.R < 250 || px.G < 124 || px.G > 134 || px.B > 5 || px.A != 255 {
			t.Errorf("BC7 pixel = %+v, want ~{255 129 0 255}", px)
		}
	})

	t.Run("BC7_NonTrivial_Mode1AndMode4", func(t *testing.T) {
		// 8x4 BC7 texture:
		// Left 4x4 block: Mode 1 (2 subsets, part=0: left 2 cols subset 0 = red, right 2 cols subset 1 = green).
		leftBlk := make([]byte, 16)
		setBitsLE(leftBlk, 1, 1, 1) // Mode 1 (bits 0..1 = 01)
		pos := 2
		setBitsLE(leftBlk, pos, 6, 0) // part = 0 (cols 0..1 subset 0, cols 2..3 subset 1)
		pos += 6
		// 4 endpoints (e0,e1,e2,e3) x 6-bit R,G,B:
		// R: 63,63, 0,0; G: 0,0, 63,63; B: 0,0, 0,0
		for _, v := range []uint32{63, 63, 0, 0, 0, 0, 63, 63, 0, 0, 0, 0} {
			setBitsLE(leftBlk, pos, 6, v)
			pos += 6
		}
		// 2 shared P-bits = 1, 1 -> R0=255, G1=255
		setBitsLE(leftBlk, pos, 1, 1)
		pos++
		setBitsLE(leftBlk, pos, 1, 1)
		// All 3-bit indices remain 0 -> subset 0 = (255,0,0,255), subset 1 = (0,255,0,255).

		// Right 4x4 block: Mode 4 (rot=1 swaps R<->A, idxSel=0, 5-bit RGB + 6-bit A):
		// Encoded RGB=(0,0,248), A=0..255 with anchor=0 -> left col blue=(0,0,248), right cols swap A->R.
		rightBlk := make([]byte, 16)
		setBitsLE(rightBlk, 4, 1, 1) // Mode 4 (bits 0..4 = 00001)
		pos = 5
		setBitsLE(rightBlk, pos, 2, 1) // rot = 1 (swap R and A)
		pos += 2
		setBitsLE(rightBlk, pos, 1, 0) // idxSel = 0
		pos++
		// R: 0, 0; G: 0, 0; B: 31, 31 (expands to 255)
		for _, v := range []uint32{0, 0, 0, 0, 31, 31} {
			setBitsLE(rightBlk, pos, 5, v)
			pos += 5
		}
		// A: 0, 63 (expands to 0, 255)
		setBitsLE(rightBlk, pos, 6, 0)
		pos += 6
		setBitsLE(rightBlk, pos, 6, 63)
		pos += 6
		// idx1 (2-bit, anchor 0 = 1 bit): all 0 -> encoded R=0 -> output A=0!
		pos += 31
		// idx2 (3-bit, anchor 0 = 2 bits): set texels with x>=2 to index 7 (alpha weight 64 -> encoded A=255 -> output R=255).
		for i := range 16 {
			bits := 3
			if i == 0 {
				bits = 2
			}
			if i%4 >= 2 {
				setBitsLE(rightBlk, pos, bits, 7)
			}
			pos += bits
		}

		data := append(leftBlk, rightBlk...)
		// Clear to blue-ish to make sure alpha=0 vs alpha=255 is visible; draw with nil blend so raw texture RGBA is stored.
		img := drawSampled(t, gpu.FormatBC7RGBAUnorm, 8, 4, data, nil, core.RGB(0x000000), false)
		// Check 4 quarters across the 32px wide quad (texels x=0..1, x=2..3, x=4..5, x=6..7).
		// Mode 1 shared P-bit=1 sets LSB of all channels, so 0 expands to (0<<1|1) -> 2 in 8-bit.
		if px := img.RGBAAt(4, 16); px != (color.RGBA{R: 255, G: 2, B: 2, A: 255}) {
			t.Errorf("BC7 left-block subset0 pixel = %+v, want {255 2 2 255}", px)
		}
		if px := img.RGBAAt(12, 16); px != (color.RGBA{R: 2, G: 255, B: 2, A: 255}) {
			t.Errorf("BC7 left-block subset1 pixel = %+v, want {2 255 2 255}", px)
		}
		if px := img.RGBAAt(20, 16); px != (color.RGBA{R: 0, G: 0, B: 255, A: 0}) {
			t.Errorf("BC7 right-block rot1 low pixel = %+v, want {0 0 255 0}", px)
		}
		if px := img.RGBAAt(28, 16); px != (color.RGBA{R: 255, G: 0, B: 255, A: 0}) {
			t.Errorf("BC7 right-block rot1 high pixel = %+v, want {255 0 255 0}", px)
		}
	})

	t.Run("ASTC4x4_VoidExtent", func(t *testing.T) {
		img := drawSampled(t, gpu.FormatASTC4x4Unorm, 4, 4, makeASTC4x4SolidBlock(40, 200, 120, 255), nil, core.RGB(0x000000), false)
		px := img.RGBAAt(16, 16)
		if px != (color.RGBA{R: 40, G: 200, B: 120, A: 255}) {
			t.Errorf("ASTC4x4 pixel = %+v, want {40 200 120 255}", px)
		}
	})

	t.Run("ASTC4x4_NonTrivial_InfillAndDualPlane", func(t *testing.T) {
		setBitsRev := func(buf []byte, bitPos, count int, val uint32) {
			for i := range count {
				if (val>>i)&1 != 0 {
					bp := 127 - (bitPos + i)
					buf[bp>>3] |= 1 << (bp & 7)
				}
			}
		}
		// 8x4 ASTC 4x4 texture:
		// Left 4x4 block: single-partition 4x2 grid (level 5 = 3-bit weights, 8*3 = 24 bits),
		// CEM 8 (RGB direct, 6 values * 8-bit = 48 bits at epLevel 20),
		// endpoints (0, 255, 0, 0, 255, 0) -> gradient from (0,0,255) on left to (255,0,0) on right!
		leftBlk := make([]byte, 16)
		// BlockMode: gridW=4 (b=0), gridH=2 (a=0), weightLevel=5 (h=0, r=7 -> bm[1:0]=3, bm[4]=1), dualPlane=0 -> 0x13.
		setBitsLE(leftBlk, 0, 11, 0x13)
		setBitsLE(leftBlk, 11, 2, 0) // 1 partition
		setBitsLE(leftBlk, 13, 4, 8) // CEM 8 (RGB direct)
		epPos := 17
		for _, v := range []uint32{0, 255, 0, 0, 255, 0} {
			setBitsLE(leftBlk, epPos, 8, v)
			epPos += 8
		}
		// Weights for 4x2 grid: row 0 = [0, 2, 5, 7], row 1 = [0, 2, 5, 7].
		for i, w := range []uint32{0, 2, 5, 7, 0, 2, 5, 7} {
			setBitsRev(leftBlk, i*3, 3, w)
		}

		// Right 4x4 block: dual-plane 4x2 grid (level 2 = 2-bit weights, 16*2 = 32 bits),
		// planeSelector = 3 (Alpha uses plane 1), CEM 12 (RGBA direct, 8 values at epLevel 20 = 8-bit: 64 bits <= 128-32-2-17=77 bits).
		// Endpoints: (0, 255, 255, 0, 0, 255, 0, 255) -> (R: 0..255, G: 255..0, B: 0..255, A: 0..255).
		// Plane 0 (RGB) = 0 on top half (y=0), 3 on bottom half (y=1); Plane 1 (A) = 3 on top half, 0 on bottom half.
		rightBlk := make([]byte, 16)
		setBitsLE(rightBlk, 0, 11, 0x02|(1<<10)) // gridW=4, gridH=2, weightLevel=2 (r=4 -> bm[1:0]=2, bm[4]=0), dualPlane=1
		setBitsLE(rightBlk, 11, 2, 0)            // 1 partition
		setBitsLE(rightBlk, 13, 4, 12)           // CEM 12 (RGBA direct)
		setBitsLE(rightBlk, 128-32-2, 2, 3)      // planeSelector = 3 (Alpha)
		epPos = 17
		for _, v := range []uint32{0, 255, 255, 0, 0, 255, 0, 255} {
			setBitsLE(rightBlk, epPos, 8, v)
			epPos += 8
		}
		for y := range 2 {
			for x := range 4 {
				idx := y*4 + x
				wRGB := uint32(0)
				wA := uint32(3)
				if y == 1 {
					wRGB = 3
					wA = 0
				}
				setBitsRev(rightBlk, (idx*2+0)*2, 2, wRGB)
				setBitsRev(rightBlk, (idx*2+1)*2, 2, wA)
			}
		}

		data := append(leftBlk, rightBlk...)
		img := drawSampled(t, gpu.FormatASTC4x4Unorm, 8, 4, data, nil, core.RGB(0x000000), false)
		// Left block: col 0 -> (0,0,255,255), col 3 -> (255,0,0,255), col 1 (w=2 -> 18/64) -> (~72,0,~183,255).
		if px := img.RGBAAt(2, 16); px != (color.RGBA{R: 0, G: 0, B: 255, A: 255}) {
			t.Errorf("ASTC left col0 = %+v, want {0 0 255 255}", px)
		}
		if px := img.RGBAAt(6, 16); px.R < 68 || px.R > 76 || px.B < 179 || px.B > 187 || px.A != 255 {
			t.Errorf("ASTC left col1 = %+v, want ~{72 0 183 255}", px)
		}
		if px := img.RGBAAt(14, 16); px != (color.RGBA{R: 255, G: 0, B: 0, A: 255}) {
			t.Errorf("ASTC left col3 = %+v, want {255 0 0 255}", px)
		}
		// Right block: top (y=4) -> green opaque (0,255,0,255); bottom (y=28) -> magenta-ish transparent (255,0,255,0).
		if px := img.RGBAAt(24, 4); px != (color.RGBA{R: 0, G: 255, B: 0, A: 255}) {
			t.Errorf("ASTC right top = %+v, want {0 255 0 255}", px)
		}
		if px := img.RGBAAt(24, 28); px != (color.RGBA{R: 255, G: 0, B: 255, A: 0}) {
			t.Errorf("ASTC right bottom = %+v, want {255 0 255 0}", px)
		}
	})

	t.Run("TruncatedCompressedUploadErrors", func(t *testing.T) {
		sr := gpu.NewSoftwareRenderer(16, 16, gpu.FormatUndefined)
		dev := sr.Device()
		tex, err := dev.CreateTexture(nil, gpu.TextureDesc{
			Width: 8, Height: 8, Format: gpu.FormatBC1RGBAUnorm, Usage: gpu.TextureSampled | gpu.TextureCopyDst,
		})
		if err != nil {
			t.Fatalf("CreateTexture: %v", err)
		}
		// 8x8 BC1 needs 4 blocks * 8 = 32 bytes; upload only 8 bytes.
		dev.WriteTexture(tex, gpu.TextureCopy{Texture: tex}, make([]byte, 8), gpu.DataLayout{})
		enc := dev.BeginEncoder()
		p := enc.BeginRenderPass(gpu.RenderPassDesc{})
		p.ClearColor(core.RGB(0x000000))
		p.End()
		dev.Submit(enc.Finish())
		if sr.LastError() == nil {
			t.Errorf("expected error for truncated BC1 upload (8 < 32 bytes)")
		}
	})
}

func TestGPUTimingQueriesSoftwareAndHeadlessView(t *testing.T) {
	t.Run("SoftwareRendererTimingQueries", func(t *testing.T) {
		sr := gpu.NewSoftwareRenderer(64, 64, gpu.FormatDepth24Plus)
		dev := sr.Device()
		if !dev.Capabilities().TimestampQueries || !dev.SupportsTimestampQueries() {
			t.Fatalf("expected TimestampQueries capability on SoftwareRenderer")
		}

		q, err := dev.CreateTimestampQuery(nil, "query-pass")
		if err != nil {
			t.Fatalf("CreateTimestampQuery: %v", err)
		}
		if q.Label() != "query-pass" || q.ID() == 0 {
			t.Fatalf("unexpected TimestampQuery metadata: id=%d label=%q", q.ID(), q.Label())
		}

		frame := dev.BeginFrame(time.Now())
		p0 := frame.BeginRenderPass(gpu.RenderPassDesc{TimingLabel: "clear-pass"})
		p0.ClearColor(core.RGB(0x102030))
		p0.End()

		// Untimed pass (must not appear in PassTimings).
		p1 := frame.BeginRenderPass(gpu.RenderPassDesc{})
		p1.End()

		// Timed pass using TimestampQuery (defaults label to q.Label()).
		p2 := frame.BeginRenderPass(gpu.RenderPassDesc{TimestampQuery: q})
		p2.ClearColor(core.RGB(0x405060))
		p2.End()

		frame.Submit()

		timings := frame.PassTimings()
		if len(timings) != 2 {
			t.Fatalf("frame.PassTimings() len = %d (%+v), want 2", len(timings), timings)
		}
		if timings[0].Label != "clear-pass" || timings[0].PassIndex != 0 || timings[0].Duration < 0 {
			t.Errorf("timings[0] = %+v", timings[0])
		}
		if timings[1].Label != "query-pass" || timings[1].PassIndex != 2 || timings[1].Duration < 0 {
			t.Errorf("timings[1] = %+v", timings[1])
		}
		if len(q.Timings()) != 1 || q.Timings()[0].Label != "query-pass" {
			t.Errorf("q.Timings() = %+v, want 1 entry for query-pass", q.Timings())
		}
		if q.LastDuration() != timings[1].Duration {
			t.Errorf("q.LastDuration() = %v, want %v", q.LastDuration(), timings[1].Duration)
		}
		q.Reset()
		if len(q.Timings()) != 0 {
			t.Errorf("q.Reset() left %d timings", len(q.Timings()))
		}
		_ = q.Close()
	})

	t.Run("UnsupportedTimestampQueries", func(t *testing.T) {
		sr := gpu.NewSoftwareRendererFromConfig(16, 16, gpu.SoftwareRendererConfig{Features: &gpu.Features{TimestampQueries: false}})
		dev := sr.Device()
		if dev.Capabilities().TimestampQueries || dev.SupportsTimestampQueries() {
			t.Fatalf("expected TimestampQueries == false")
		}
		if _, err := dev.CreateTimestampQuery(nil, "nope"); !errors.Is(err, gpu.ErrUnsupported) {
			t.Fatalf("CreateTimestampQuery got %v, want ErrUnsupported", err)
		}
		// TimingLabel degrades cleanly when unsupported.
		frame := dev.BeginFrame(time.Now())
		p := frame.BeginRenderPass(gpu.RenderPassDesc{TimingLabel: "ignored"})
		p.ClearColor(core.RGB(0x000000))
		p.End()
		frame.Submit()
		if len(frame.PassTimings()) != 0 {
			t.Errorf("expected no timings when TimestampQueries unsupported, got %+v", frame.PassTimings())
		}
	})

	t.Run("HeadlessViewGPUEventPassTimingsCallback", func(t *testing.T) {
		var (
			callbackBatches [][]gpu.PassTiming
			frame2Timings   []gpu.PassTiming
			frameNum        int
		)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return gpu.View(cx, gpu.ViewProps{
				TestID: "timed-view",
				Style:  core.Style{Width: core.Pt(40), Height: core.Pt(40)},
				OnReady: func(dev *gpu.Device) {
					if !dev.Capabilities().TimestampQueries {
						t.Errorf("expected headless gpu.View TimestampQueries == true")
					}
				},
				OnPassTimings: func(timings []gpu.PassTiming) {
					callbackBatches = append(callbackBatches, timings)
				},
				OnFrame: func(frame *gpu.Frame) {
					frameNum++
					if frameNum == 2 {
						frame2Timings = frame.PassTimings()
					}
					p := frame.BeginRenderPass(gpu.RenderPassDesc{TimingLabel: "scene-pass"})
					p.ClearColor(core.RGB(0x223344))
					p.End()
					frame.Submit()
				},
			})
		}, nsgotest.Size(40, 40), nsgotest.ManualFrames())

		app.Advance(16 * time.Millisecond)
		app.Advance(16 * time.Millisecond)

		if len(callbackBatches) < 1 {
			t.Fatalf("expected OnPassTimings callback to fire via GPUEventPassTimings")
		}
		if len(callbackBatches[0]) != 1 || callbackBatches[0][0].Label != "scene-pass" {
			t.Errorf("callbackBatches[0] = %+v, want [scene-pass]", callbackBatches[0])
		}
		if len(frame2Timings) != 1 || frame2Timings[0].Label != "scene-pass" {
			t.Errorf("frame 2 Frame.PassTimings() = %+v, want [scene-pass]", frame2Timings)
		}
	})
}

func TestTextureFormatByteSize(t *testing.T) {
	depthCases := []struct {
		format     gpu.TextureFormat
		w, h       uint32
		wantBytes  uint64
		wantBlockW uint32
		wantBlockH uint32
	}{
		{gpu.FormatDepth24Plus, 512, 512, 512 * 512 * 4, 1, 1},
		{gpu.FormatDepth24PlusStencil8, 512, 512, 512 * 512 * 4, 1, 1},
		{gpu.FormatDepth32Float, 512, 512, 512 * 512 * 4, 1, 1},
		{gpu.FormatStencil8, 512, 512, 512 * 512 * 1, 1, 1},
		// Large dimensions must use 64-bit arithmetic without overflowing uint32.
		{gpu.FormatDepth32Float, 65536, 32768, uint64(65536) * uint64(32768) * 4, 1, 1},
	}
	for _, tc := range depthCases {
		t.Run(tc.format.String(), func(t *testing.T) {
			if got := tc.format.ByteSize(tc.w, tc.h); got != tc.wantBytes {
				t.Errorf("%s.ByteSize(%d, %d) = %d, want %d", tc.format, tc.w, tc.h, got, tc.wantBytes)
			}
			if got := tc.format.ByteSize(0, tc.h); got != 0 {
				t.Errorf("%s.ByteSize(0, %d) = %d, want 0", tc.format, tc.h, got)
			}
			if got := tc.format.ByteSize(tc.w, 0); got != 0 {
				t.Errorf("%s.ByteSize(%d, 0) = %d, want 0", tc.format, tc.w, got)
			}
			if got := tc.format.BytesPerBlock(); got != 0 {
				t.Errorf("%s.BytesPerBlock() = %d, want 0", tc.format, got)
			}
			bw, bh := tc.format.BlockSize()
			if bw != tc.wantBlockW || bh != tc.wantBlockH {
				t.Errorf("%s.BlockSize() = (%d, %d), want (%d, %d)", tc.format, bw, bh, tc.wantBlockW, tc.wantBlockH)
			}
		})
	}

	// Non-depth and invalid formats.
	otherCases := []struct {
		name      string
		format    gpu.TextureFormat
		w, h      uint32
		wantBytes uint64
	}{
		{"Undefined", gpu.FormatUndefined, 512, 512, 0},
		{"Unknown", gpu.TextureFormat(255), 512, 512, 0},
		{"R8Unorm", gpu.FormatR8Unorm, 16, 8, 128},
		{"RG8Unorm", gpu.FormatRG8Unorm, 16, 8, 256},
		{"R16Unorm", gpu.FormatR16Unorm, 16, 8, 256},
		{"RG16Unorm", gpu.FormatRG16Unorm, 16, 8, 512},
		{"RGBA16Unorm", gpu.FormatRGBA16Unorm, 16, 8, 1024},
		{"R16Float", gpu.FormatR16Float, 16, 8, 256},
		{"RG16Float", gpu.FormatRG16Float, 16, 8, 512},
		{"RGBA8Unorm", gpu.FormatRGBA8Unorm, 512, 512, 512 * 512 * 4},
		{"RGBA8UnormSRGB", gpu.FormatRGBA8UnormSRGB, 16, 8, 512},
		{"BGRA8Unorm", gpu.FormatBGRA8Unorm, 16, 8, 512},
		{"BGRA8UnormSRGB", gpu.FormatBGRA8UnormSRGB, 16, 8, 512},
		{"RG11B10Float", gpu.FormatRG11B10Float, 16, 8, 512},
		{"R32Float", gpu.FormatR32Float, 16, 8, 512},
		{"RGB10A2Unorm", gpu.FormatRGB10A2Unorm, 16, 8, 512},
		{"RGBA16Float", gpu.FormatRGBA16Float, 16, 8, 1024},
		{"RGBA32Float", gpu.FormatRGBA32Float, 16, 8, 2048},
		{"BC1_RoundedBlocks", gpu.FormatBC1RGBAUnorm, 5, 5, 2 * 2 * 8},
		{"BC7_ExactBlocks", gpu.FormatBC7RGBAUnorm, 8, 4, 2 * 1 * 16},
		{"BC6HUfloat_RoundedBlocks", gpu.FormatBC6HRGBUfloat, 5, 5, 2 * 2 * 16},
		{"BC4_RoundedBlocks", gpu.FormatBC4RUnorm, 5, 5, 2 * 2 * 8},
		{"EACRG11_RoundedBlocks", gpu.FormatEACRG11Unorm, 5, 5, 2 * 2 * 16},
		{"BC6HFloat_ExactBlocks", gpu.FormatBC6HRGBFloat, 8, 4, 2 * 1 * 16},
	}
	for _, tc := range otherCases {
		if got := tc.format.ByteSize(tc.w, tc.h); got != tc.wantBytes {
			t.Errorf("%s.ByteSize(%d, %d) = %d, want %d", tc.name, tc.w, tc.h, got, tc.wantBytes)
		}
	}

	// Every defined non-undefined TextureFormat must report a non-zero ByteSize for non-zero dimensions.
	for raw := gpu.FormatUndefined + 1; ; raw++ {
		if raw.String() == "Unknown" {
			break
		}
		if got := raw.ByteSize(4, 4); got == 0 {
			t.Errorf("%s.ByteSize(4, 4) = 0, want > 0", raw)
		}
	}
}

func TestCreateTextureFromCompressedImage(t *testing.T) {
	// 8x4 ASTC 4x4 sRGB: left block red (255,0,0,255), right block green (0,255,0,255), plus 4x2 mip 1 blue.
	mip0 := append(makeASTC4x4SolidBlock(255, 0, 0, 255), makeASTC4x4SolidBlock(0, 255, 0, 255)...)
	mip1 := makeASTC4x4SolidBlock(0, 0, 255, 255)
	comp := &core.CompressedImage{
		Format: core.CompressedASTC4x4UnormSRGB,
		Width:  8,
		Height: 4,
		Levels: []core.CompressedLevel{
			{Width: 8, Height: 4, Data: mip0},
			{Width: 4, Height: 2, Data: mip1},
		},
	}

	// 1. Device supporting ASTC keeps compressed format and all mip levels.
	sr := gpu.NewSoftwareRenderer(32, 32, gpu.FormatUndefined)
	dev := sr.Device()
	tex, err := dev.CreateTextureFromImage(nil, core.ImageSource{Compressed: comp}, gpu.TextureDesc{
		Label: "astc-atlas",
		Usage: gpu.TextureSampled | gpu.TextureCopyDst,
	})
	if err != nil {
		t.Fatalf("CreateTextureFromImage(Compressed): %v", err)
	}
	if d := tex.Desc(); d.Format != gpu.FormatASTC4x4UnormSRGB || d.Width != 8 || d.Height != 4 || d.MipLevels != 2 {
		t.Fatalf("compressed texture metadata = %s %dx%d mips=%d", d.Format, d.Width, d.Height, d.MipLevels)
	}

	// 2. Device without ASTC support (BC-only) decodes level 0 once to RGBA8UnormSRGB.
	bcSR := gpu.NewSoftwareRendererFromConfig(32, 32, gpu.SoftwareRendererConfig{Features: &gpu.Features{TextureCompressionBC: true}})
	bcDev := bcSR.Device()
	fbTex, err := bcDev.CreateTextureFromImage(nil, core.ImageSource{Compressed: comp}, gpu.TextureDesc{
		Usage: gpu.TextureSampled | gpu.TextureCopyDst,
	})
	if err != nil {
		t.Fatalf("CreateTextureFromImage fallback: %v", err)
	}
	if d := fbTex.Desc(); d.Format != gpu.FormatRGBA8UnormSRGB || d.Width != 8 || d.Height != 4 || d.MipLevels != 1 {
		t.Fatalf("fallback texture metadata = %s %dx%d mips=%d, want RGBA8UnormSRGB 8x4 mips=1",
			d.Format, d.Width, d.Height, d.MipLevels)
	}

	// 3. ETC2 RGBA8 sRGB through CreateTextureFromImage preserves format on ETC2-capable device.
	etcBlk := makeETC2RGBA8SolidBlock(0, 240, 240, 255)
	etcSrc := core.ImageSource{
		Compressed: &core.CompressedImage{
			Format: core.CompressedETC2RGBA8UnormSRGB,
			Width:  4,
			Height: 4,
			Data:   etcBlk,
		},
	}
	etcTex, err := dev.CreateTextureFromImage(nil, etcSrc, gpu.TextureDesc{})
	if err != nil {
		t.Fatalf("CreateTextureFromImage(ETC2 sRGB): %v", err)
	}
	if etcTex.Desc().Format != gpu.FormatETC2RGBA8UnormSRGB {
		t.Fatalf("etcTex format = %s, want ETC2RGBA8UnormSRGB", etcTex.Desc().Format)
	}
}

// CreateTextureFromImage converts a decoded compressed image, or Pixels, to an explicit RGBA16Float, RGBA32Float or BGRA8Unorm format instead of writing 8-bit RGBA bytes into it, and refuses formats an 8-bit RGBA image has no conversion to, on the software GPU and the host's hardware one (#6020).
func TestCreateTextureFromImageConvertsFormat(t *testing.T) {
	// Two 4x4 ASTC blocks: an opaque color and a half-transparent one, which decoding premultiplies.
	blocks := append(makeASTC4x4SolidBlock(200, 100, 40, 255), makeASTC4x4SolidBlock(10, 220, 128, 128)...)
	pixels := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for i := range pixels.Pix {
		pixels.Pix[i] = byte(i * 7)
	}
	sources := []struct {
		name string
		src  core.ImageSource
		srgb bool
	}{
		{"ASTC", core.ImageSource{Compressed: &core.CompressedImage{Format: core.CompressedASTC4x4Unorm, Width: 8, Height: 4, Data: blocks}}, false},
		{"ASTCsRGB", core.ImageSource{Compressed: &core.CompressedImage{Format: core.CompressedASTC4x4UnormSRGB, Width: 8, Height: 4, Data: blocks}}, true},
		{"Pixels", core.ImageSource{Pixels: pixels}, false},
	}
	forEachComputeTarget(t, 8, 4, func(t *testing.T, ct computeTarget) {
		dev := ct.dev
		upload := func(t *testing.T, src core.ImageSource, format gpu.TextureFormat) []byte {
			t.Helper()
			tex, err := dev.CreateTextureFromImage(nil, src, gpu.TextureDesc{Format: format, Usage: gpu.TextureSampled | gpu.TextureCopyDst | gpu.TextureCopySrc})
			if err != nil {
				t.Fatalf("CreateTextureFromImage(%s): %v", format, err)
			}
			defer tex.Close()
			var (
				px      []byte
				readErr error
			)
			dev.ReadTexture(tex, gpu.TextureRegion{}, func(b []byte, err error) { px, readErr = b, err })
			ct.wait()
			if readErr != nil {
				t.Fatalf("%s ReadTexture(%s): %v", ct.name, format, readErr)
			}
			if err := ct.lastError(); err != nil {
				t.Fatalf("%s device error: %v", ct.name, err)
			}
			return px
		}
		for _, s := range sources {
			t.Run(s.name, func(t *testing.T) {
				// The RGBA8Unorm texture holds the decoded bytes the other formats convert.
				ref := upload(t, s.src, gpu.FormatRGBA8Unorm)
				if len(ref) != 8*4*4 {
					t.Fatalf("%s RGBA8Unorm readback = %d bytes, want %d", ct.name, len(ref), 8*4*4)
				}
				for _, format := range []gpu.TextureFormat{gpu.FormatRGBA16Float, gpu.FormatRGBA32Float} {
					px := upload(t, s.src, format)
					if want := 8 * 4 * map[gpu.TextureFormat]int{gpu.FormatRGBA16Float: 8, gpu.FormatRGBA32Float: 16}[format]; len(px) != want {
						t.Fatalf("%s %s readback = %d bytes, want %d", ct.name, format, len(px), want)
					}
					for i := range 8 * 4 {
						got := decodePixel(format, px, i)
						for c := range 4 {
							want := float64(ref[i*4+c]) / 255
							if s.srgb && c < 3 {
								if want <= 0.04045 {
									want /= 12.92
								} else {
									want = math.Pow((want+0.055)/1.055, 2.4)
								}
							}
							if math.Abs(float64(got[c])-want) > 1e-3 {
								t.Fatalf("%s %s texel %d = %v, want channel %d %.4f from RGBA8 %v", ct.name, format, i, got, c, want, ref[i*4:i*4+4])
							}
						}
					}
				}
				if dev.SupportsFormat(gpu.FormatBGRA8Unorm) {
					// ReadTexture returns BGRA8 texels as R, G, B, A.
					if px := upload(t, s.src, gpu.FormatBGRA8Unorm); !slices.Equal(px, ref) {
						t.Fatalf("%s BGRA8Unorm readback = %v, want %v", ct.name, px, ref)
					}
				}
				for _, format := range []gpu.TextureFormat{gpu.FormatR8Unorm, gpu.FormatRG11B10Float, gpu.FormatRGB10A2Unorm, gpu.FormatDepth32Float} {
					if tex, err := dev.CreateTextureFromImage(nil, s.src, gpu.TextureDesc{Format: format}); !errors.Is(err, gpu.ErrInvalidDescriptor) {
						if tex != nil {
							tex.Close()
						}
						t.Errorf("%s CreateTextureFromImage(%s) err = %v, want ErrInvalidDescriptor", ct.name, format, err)
					}
				}
			})
		}
	})
}

// bc6hBlocks are BC6H blocks with the half-float RGB bit patterns of their texels in raster order, as an Apple GPU decodes them through Metal (internal/driver/testdata/bc6h/reference.txt).
var bc6hBlocks = []struct {
	format gpu.TextureFormat
	block  string
	texels string
}{
	// Mode 11, unsigned: values far above 1.
	{gpu.FormatBC6HRGBUfloat, "63c666e17f82e3eb9387502c3d672660", "4092577b79ef 216f5c907853 28c35b5e78b4 25195bf77883 443c56e27a1f 31015a067921 15885e8277b5 3bfe583a79b2 11de5f1b7785 385458d37982 28c35b5e78b4 2c6d5ac578e4 2c6d5ac578e4 3bfe583a79b2 443c56e27a1f 2c6d5ac578e4"},
	// Mode 3, signed: negative red below -1.
	{gpu.FormatBC6HRGBFloat, "2220e432f2fb95247bc93e1997a9b37f", "dd0a373a21bb dd0a373a21bb dd01373e21d9 dd25372d215c dcf037472216 dd2e3728213d dd01373e21d9 dd25372d215c dd4d36ea213d dd1d3731217a dd25372d215c dcf9374321f8 dddc372c21da dea2378522b1 dd2e3728213d dd0a373a21bb"},
}

// bc6hKTX2 wraps one 4x4 BC6H block in a KTX2 file of VK_FORMAT_BC6H_UFLOAT_BLOCK (143) or VK_FORMAT_BC6H_SFLOAT_BLOCK (144).
func bc6hKTX2(format gpu.TextureFormat, block []byte) []byte {
	vk := uint32(143)
	if format == gpu.FormatBC6HRGBFloat {
		vk = 144
	}
	const dataOff = 112 // 80-byte header and one 24-byte level entry, aligned to 16
	data := make([]byte, dataOff+len(block))
	copy(data, []byte{0xAB, 'K', 'T', 'X', ' ', '2', '0', 0xBB, '\r', '\n', 0x1A, '\n'})
	binary.LittleEndian.PutUint32(data[12:], vk)
	binary.LittleEndian.PutUint32(data[16:], 1) // typeSize
	binary.LittleEndian.PutUint32(data[20:], 4)
	binary.LittleEndian.PutUint32(data[24:], 4)
	binary.LittleEndian.PutUint32(data[36:], 1) // faceCount
	binary.LittleEndian.PutUint32(data[40:], 1) // levelCount
	binary.LittleEndian.PutUint64(data[80:], dataOff)
	binary.LittleEndian.PutUint64(data[88:], uint64(len(block)))
	binary.LittleEndian.PutUint64(data[96:], uint64(len(block)))
	copy(data[dataOff:], block)
	return data
}

// CreateTextureFromImage decodes a BC6H image to an explicit float format with its HDR values, above 1 and below 0, rather than through the 8-bit decode that clamps them, on the software GPU and the host's hardware one (#6020).
func TestCreateTextureFromImageKeepsBC6HRange(t *testing.T) {
	for _, bc := range bc6hBlocks {
		t.Run(bc.format.String(), func(t *testing.T) {
			block, err := hex.DecodeString(bc.block)
			if err != nil {
				t.Fatal(err)
			}
			halves := strings.Fields(bc.texels)
			// A 7x3 image of two blocks covers a partial block and a row of blocks.
			src := core.ImageSource{Compressed: &core.CompressedImage{Format: core.CompressedFormat(bc.format), Width: 7, Height: 3, Data: slices.Concat(block, block)}}
			forEachComputeTarget(t, 8, 4, func(t *testing.T, ct computeTarget) {
				for _, format := range []gpu.TextureFormat{gpu.FormatRGBA16Float, gpu.FormatRGBA32Float} {
					tex, err := ct.dev.CreateTextureFromImage(nil, src, gpu.TextureDesc{Format: format, Usage: gpu.TextureSampled | gpu.TextureCopyDst | gpu.TextureCopySrc})
					if err != nil {
						t.Fatalf("CreateTextureFromImage(%s): %v", format, err)
					}
					var (
						px      []byte
						readErr error
					)
					ct.dev.ReadTexture(tex, gpu.TextureRegion{}, func(b []byte, err error) { px, readErr = b, err })
					ct.wait()
					tex.Close()
					bpp := map[gpu.TextureFormat]int{gpu.FormatRGBA16Float: 8, gpu.FormatRGBA32Float: 16}[format]
					if readErr != nil || len(px) != 7*3*bpp {
						t.Fatalf("%s ReadTexture(%s): %d bytes, %v", ct.name, format, len(px), readErr)
					}
					for y := range 3 {
						for x := range 7 {
							want := halfTexel(t, halves[y*4+x%4])
							if got := decodePixel(format, px, y*7+x); got != want {
								t.Fatalf("%s %s texel (%d,%d) = %v, want %v", ct.name, format, x, y, got, want)
							}
						}
					}
				}
			})
		})
	}
}

// halfTexel returns the opaque texel whose red, green and blue halves are the twelve hexadecimal digits of s, as bc6hBlocks lists them.
func halfTexel(t *testing.T, s string) [4]float32 {
	t.Helper()
	bits, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	half := make([]byte, 8)
	for i := range 3 {
		half[i*2], half[i*2+1] = bits[i*2+1], bits[i*2]
	}
	half[7] = 0x3c
	return decodePixel(gpu.FormatRGBA16Float, half, 0)
}

// A BC6H texture written with WriteTexture, or loaded from a KTX2 file through CreateTextureFromImage (#5911), samples the HDR halves its blocks encode, above 1 and below 0, on the software GPU and the host's hardware one (#5636).
func TestBC6HTextureSamplesHDR(t *testing.T) {
	mod := gpu.MustCompileWGSL(`
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;
@vertex fn vs(@builtin(vertex_index) i: u32) -> @builtin(position) vec4f {
  let points = array<vec2f, 3>(vec2f(-1, -1), vec2f(3, -1), vec2f(-1, 3));
  return vec4f(points[i], 0, 1);
}
@fragment fn fs(@builtin(position) p: vec4f) -> @location(0) vec4f {
  return textureSampleLevel(tex, samp, p.xy / 4.0, 0.0);
}
`)
	for _, bc := range bc6hBlocks {
		for _, viaKTX2 := range []bool{false, true} {
			name := bc.format.String()
			if viaKTX2 {
				name += "/KTX2"
			}
			t.Run(name, func(t *testing.T) {
				block, err := hex.DecodeString(bc.block)
				if err != nil {
					t.Fatal(err)
				}
				want := strings.Fields(bc.texels)
				forEachComputeTarget(t, 4, 4, func(t *testing.T, ct computeTarget) {
					dev := ct.dev
					if !dev.SupportsCompressedFormat(bc.format) {
						t.Skipf("%s does not support %s", ct.name, bc.format)
					}
					var tex *gpu.Texture
					if viaKTX2 {
						tex, err = dev.CreateTextureFromImage(nil, core.ImageSource{Data: bc6hKTX2(bc.format, block)}, gpu.TextureDesc{})
						if err != nil {
							t.Fatalf("CreateTextureFromImage(KTX2): %v", err)
						}
						if d := tex.Desc(); d.Format != bc.format || d.Width != 4 || d.Height != 4 || d.MipLevels != 1 {
							t.Fatalf("KTX2 texture = %s %dx%d mips=%d, want %s 4x4 mips=1", d.Format, d.Width, d.Height, d.MipLevels, bc.format)
						}
					} else {
						tex, err = dev.CreateTexture(nil, gpu.TextureDesc{Width: 4, Height: 4, Format: bc.format, Usage: gpu.TextureSampled | gpu.TextureCopyDst})
						if err != nil {
							t.Fatalf("CreateTexture: %v", err)
						}
						dev.WriteTexture(tex, gpu.TextureCopy{Texture: tex}, block, gpu.DataLayout{})
					}
					defer tex.Close()
					target, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 4, Height: 4, Format: gpu.FormatRGBA16Float, Usage: gpu.TextureRenderAttachment | gpu.TextureCopySrc})
					if err != nil {
						t.Fatalf("CreateTexture target: %v", err)
					}
					defer target.Close()
					samp, err := dev.CreateSampler(nil, gpu.SamplerDesc{MinFilter: gpu.FilterNearest, MagFilter: gpu.FilterNearest, AddressU: gpu.AddressClampToEdge, AddressV: gpu.AddressClampToEdge})
					if err != nil {
						t.Fatalf("CreateSampler: %v", err)
					}
					layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
						{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
						{Binding: 1, Visibility: gpu.StageFragment, Type: gpu.BindingSampler},
					})
					if err != nil {
						t.Fatalf("CreateBindGroupLayout: %v", err)
					}
					group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Sampler: samp}})
					if err != nil {
						t.Fatalf("CreateBindGroup: %v", err)
					}
					pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
						Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs"},
						Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs"},
						Layouts:  []*gpu.BindGroupLayout{layout},
						Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA16Float}},
					})
					if err != nil {
						t.Fatalf("CreatePipeline: %v", err)
					}
					defer pipe.Close()
					enc := dev.BeginEncoder()
					pass := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: target, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}}})
					pass.SetPipeline(pipe)
					pass.SetBindGroup(0, group)
					pass.Draw(3, 0)
					pass.End()
					ct.submit(t, enc)
					var (
						px      []byte
						readErr error
					)
					dev.ReadTexture(target, gpu.TextureRegion{}, func(b []byte, err error) { px, readErr = b, err })
					ct.wait()
					if readErr != nil || len(px) != 4*4*8 {
						t.Fatalf("%s ReadTexture: %d bytes, %v", ct.name, len(px), readErr)
					}
					for i := range 16 {
						p := px[i*8:]
						got := fmt.Sprintf("%04x%04x%04x", binary.LittleEndian.Uint16(p), binary.LittleEndian.Uint16(p[2:]), binary.LittleEndian.Uint16(p[4:]))
						if got != want[i] || binary.LittleEndian.Uint16(p[6:]) != 0x3c00 {
							t.Fatalf("%s texel %d = %s alpha %04x, want %s alpha 3c00", ct.name, i, got, binary.LittleEndian.Uint16(p[6:]), want[i])
						}
					}
				})
			})
		}
	}
}

// A BC6H KTX2 file on a device without Features.TextureCompressionBC is refused rather than decoded to RGBA8, which would clip its HDR range, unless the descriptor asks for that decode (#5911).
func TestCreateTextureFromImageRefusesBC6HWithoutBC(t *testing.T) {
	block, err := hex.DecodeString(bc6hBlocks[0].block)
	if err != nil {
		t.Fatal(err)
	}
	src := core.ImageSource{Data: bc6hKTX2(gpu.FormatBC6HRGBUfloat, block)}
	dev := gpu.NewSoftwareRendererFromConfig(4, 4, gpu.SoftwareRendererConfig{Features: &gpu.Features{TextureCompressionASTC: true}}).Device()
	if dev.SupportsCompressedFormat(gpu.FormatBC6HRGBUfloat) {
		t.Fatal("device without TextureCompressionBC supports BC6H")
	}
	_, err = dev.CreateTextureFromImage(nil, src, gpu.TextureDesc{})
	var gerr gpu.Error
	if !errors.As(err, &gerr) || gerr.Code != gpu.ErrUnsupported || !strings.Contains(gerr.Message, "TextureCompressionBC") {
		t.Fatalf("CreateTextureFromImage(BC6H KTX2) error = %v, want ErrUnsupported naming Features.TextureCompressionBC", err)
	}
	tex, err := dev.CreateTextureFromImage(nil, src, gpu.TextureDesc{Format: gpu.FormatRGBA8Unorm})
	if err != nil {
		t.Fatalf("CreateTextureFromImage(BC6H KTX2, RGBA8Unorm): %v", err)
	}
	defer tex.Close()
	if d := tex.Desc(); d.Format != gpu.FormatRGBA8Unorm || d.Width != 4 || d.Height != 4 {
		t.Fatalf("decoded texture = %s %dx%d, want RGBA8Unorm 4x4", d.Format, d.Width, d.Height)
	}
}
