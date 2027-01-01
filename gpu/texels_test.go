package gpu_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// checkTexels draws tex, which holds c, to an RGBA16Float target and reads it back. The software device must match to the half float.
func checkTexels(t *testing.T, ct computeTarget, c testhost.GPUTexels, tex *gpu.Texture) {
	t.Helper()
	check := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	mod := gpu.MustCompileWGSL(testhost.GPUTexelsWGSL)
	target, err := ct.dev.CreateTexture(nil, gpu.TextureDesc{Width: c.Width, Height: c.Height, Format: gpu.FormatRGBA16Float, Usage: gpu.TextureRenderAttachment | gpu.TextureCopySrc})
	check("CreateTexture target", err)
	defer target.Close()
	layout, err := ct.dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Visibility: gpu.StageFragment, Type: gpu.BindingTexture}})
	check("CreateBindGroupLayout", err)
	group, err := ct.dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Texture: tex}})
	check("CreateBindGroup", err)
	pipe, err := ct.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{layout},
		Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA16Float}},
	})
	check("CreatePipeline", err)
	defer pipe.Close()
	enc := ct.dev.BeginEncoder()
	pass := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: target, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}}})
	pass.SetPipeline(pipe)
	pass.SetBindGroup(0, group)
	pass.Draw(3, 0)
	pass.End()
	ct.submit(t, enc)
	var px []byte
	ct.dev.ReadTexture(target, gpu.TextureRegion{}, func(b []byte, e error) { px, err = b, e })
	ct.wait()
	check("ReadTexture", err)
	tolerance := c.Tolerance
	if ct.name == "software" {
		tolerance = 0
	}
	check(ct.name, c.Check(px, tolerance))
}

// BC4, BC5, EAC R11 and EAC RG11 blocks sample to the texels their specification gives, at more than 8 bits, from WriteTexture and from a KTX2 file, and decode to a float texture a device without the format takes (#5534).
func TestChannelBlocksSampleTheirTexels(t *testing.T) {
	for _, c := range testhost.GPUChannelBlocks() {
		format := gpu.TextureFormat(c.Format)
		t.Run(format.String(), func(t *testing.T) {
			ktx, err := driver.EncodeKTX2(&driver.CompressedImage{Format: driver.CompressedFormat(c.Format), Width: c.Width, Height: c.Height, Data: c.Data})
			if err != nil {
				t.Fatal(err)
			}
			forEachComputeTarget(t, 4, 4, func(t *testing.T, ct computeTarget) {
				t.Run("decoded", func(t *testing.T) {
					tex, err := ct.dev.CreateTextureFromImage(nil, core.ImageSource{Data: ktx}, gpu.TextureDesc{Format: gpu.FormatRGBA16Float})
					if err != nil {
						t.Fatal(err)
					}
					checkTexels(t, ct, c, tex)
				})
				if !ct.dev.SupportsCompressedFormat(format) {
					t.Skipf("%s does not support %s", ct.name, format)
				}
				t.Run("written", func(t *testing.T) {
					tex, err := ct.dev.CreateTexture(nil, gpu.TextureDesc{Width: c.Width, Height: c.Height, Format: format, Usage: gpu.TextureSampled | gpu.TextureCopyDst})
					if err != nil {
						t.Fatal(err)
					}
					ct.dev.WriteTexture(tex, gpu.TextureCopy{Texture: tex}, c.Data, gpu.DataLayout{BytesPerRow: c.BytesPerRow})
					checkTexels(t, ct, c, tex)
				})
				t.Run("ktx2", func(t *testing.T) {
					tex, err := ct.dev.CreateTextureFromImage(nil, core.ImageSource{Data: ktx}, gpu.TextureDesc{})
					if err != nil {
						t.Fatal(err)
					}
					if tex.Desc().Format != format {
						t.Fatalf("texture has format %s", tex.Desc().Format)
					}
					checkTexels(t, ct, c, tex)
				})
			})
		})
	}
}

// The 16-bit formats sample to the values their bits stand for, and read back as they were uploaded (#5460).
func TestSixteenBitTexturesSampleTheirTexels(t *testing.T) {
	for _, c := range testhost.GPU16BitTexels() {
		format := gpu.TextureFormat(c.Format)
		t.Run(format.String(), func(t *testing.T) {
			forEachComputeTarget(t, 4, 4, func(t *testing.T, ct computeTarget) {
				if !ct.dev.SupportsFormatUsage(format, gpu.FormatUsageSampled) {
					t.Skipf("%s does not support %s", ct.name, format)
				}
				tex, err := ct.dev.CreateTexture(nil, gpu.TextureDesc{Width: c.Width, Height: c.Height, Format: format, Usage: gpu.TextureSampled | gpu.TextureCopyDst | gpu.TextureCopySrc})
				if err != nil {
					t.Fatal(err)
				}
				ct.dev.WriteTexture(tex, gpu.TextureCopy{Texture: tex}, c.Data, gpu.DataLayout{BytesPerRow: c.BytesPerRow})
				checkTexels(t, ct, c, tex)
				if got := ct.readTexture(t, tex, gpu.TextureRegion{}); !bytes.Equal(got, c.Data) {
					t.Errorf("read back %x, want %x", got, c.Data)
				}
			})
		})
	}
}

func TestSoftwareKeepsEvery16BitValue(t *testing.T) {
	ct := softwareTarget(t, 4, 4)
	for _, format := range []gpu.TextureFormat{gpu.FormatR16Unorm, gpu.FormatR16Float} {
		data := make([]byte, 0, 1<<17)
		for v := range 1 << 16 {
			if format.IsFloat() && v&0x7c00 == 0x7c00 && v&0x3ff != 0 {
				v = 0 // NaNs need not keep their bits.
			}
			data = binary.LittleEndian.AppendUint16(data, uint16(v))
		}
		tex, err := ct.dev.CreateTexture(nil, gpu.TextureDesc{Width: 256, Height: 256, Format: format, Usage: gpu.TextureCopySrc | gpu.TextureCopyDst})
		if err != nil {
			t.Fatal(err)
		}
		ct.dev.WriteTexture(tex, gpu.TextureCopy{Texture: tex}, data, gpu.DataLayout{BytesPerRow: 512})
		got := ct.readTexture(t, tex, gpu.TextureRegion{})
		for i := 0; i < len(data); i += 2 {
			if !bytes.Equal(got[i:i+2], data[i:i+2]) {
				t.Fatalf("%s %x read back as %x", format, data[i:i+2], got[i:i+2])
			}
		}
	}
}
