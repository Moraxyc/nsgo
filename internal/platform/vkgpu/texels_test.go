package vkgpu

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestVulkanSamplesChannelBlocks(t *testing.T) {
	for _, c := range testhost.GPUChannelBlocks() {
		t.Run(c.Format.String(), func(t *testing.T) {
			// Level 0 holds the case's row of blocks twice, and the levels below its first block.
			first := c.Data[:len(c.Data)/2]
			got := readCompressedTexels(t, c.Format, [3]compressedLevel{{slices.Concat(c.Data, c.Data), c.BytesPerRow}, {first, 0}, {first, 0}}, true)
			checkVulkanTexels(t, c, got)
		})
	}
}

// checkVulkanTexels checks what readCompressedTexels read of a texture whose level 0 holds c twice, and the levels below its first texels.
func checkVulkanTexels(t *testing.T, c testhost.GPUTexels, got [][4]float32) {
	t.Helper()
	for i, texel := range got {
		x, y := i%8, i/8%4
		switch {
		case i >= 80:
			x, y = (i-80)%2, (i-80)/2
		case i >= 64:
			x, y = (i-64)%4, (i-64)/4
		}
		for ch, want := range c.Texels[y*8+x] {
			if d := math.Abs(float64(texel[ch] - want)); !(d <= float64(c.Tolerance)) {
				t.Errorf("texel %d channel %d = %g, want %g", i, ch, texel[ch], want)
			}
		}
	}
}

func TestVulkanSamples16BitTexels(t *testing.T) {
	for _, c := range testhost.GPU16BitTexels() {
		t.Run(c.Format.String(), func(t *testing.T) {
			// Level 0 holds the case twice, and the levels below its first texels.
			crop := func(w, h uint32) []byte {
				var out []byte
				for y := range h {
					row := c.Data[y*c.BytesPerRow:]
					out = append(out, row[:w*c.Format.BytesPerPixel()]...)
				}
				return out
			}
			got := readCompressedTexels(t, c.Format, [3]compressedLevel{{slices.Concat(c.Data, c.Data), c.BytesPerRow}, {crop(4, 4), 0}, {crop(2, 2), 0}}, true)
			checkVulkanTexels(t, c, got)
		})
	}
}

// TestVulkanReads16BitTexturesBack reads an upload of each 16-bit format back as it was.
func TestVulkanReads16BitTexturesBack(t *testing.T) {
	var events []*driver.GPUEvent
	h, err := newTestHeadless(true, func(ev *driver.GPUEvent) { events = append(events, ev) })
	if err != nil {
		t.Skipf("no Vulkan compute device: %v", err)
	}
	defer h.Release()
	cases := testhost.SupportedGPUTexels(t.Logf, h.Ready().Features, testhost.GPU16BitTexels())
	t.Logf("%s, %d formats", h.Ready().Adapter.Description, len(cases))
	var f driver.GPUFrame
	for i, c := range cases {
		id := driver.GPUID(i + 1)
		f.Ops = append(f.Ops,
			driver.GPUResourceOp{Kind: driver.GPUOpCreateTexture, ID: id, Texture: &driver.GPUTextureDesc{Dimension: driver.GPUDim2D, Width: c.Width, Height: c.Height, Format: c.Format, Usage: driver.GPUTextureCopySrc | driver.GPUTextureCopyDst}},
			driver.GPUResourceOp{Kind: driver.GPUOpWriteTexture, ID: id, TextureDst: driver.GPUTextureCopy{Texture: id}, Data: c.Data, DataLayout: driver.GPUDataLayout{BytesPerRow: c.BytesPerRow}},
			driver.GPUResourceOp{Kind: driver.GPUOpReadTexture, ID: id, ReadbackID: uint64(id)},
		)
	}
	h.Submit(f)
	h.Wait()
	read := 0
	for _, ev := range events {
		switch ev.Kind {
		case driver.GPUEventError:
			t.Errorf("GPU error: %s", ev.Message)
		case driver.GPUEventReadback:
			read++
			if c := cases[ev.ReadbackID-1]; !bytes.Equal(ev.Pixels, c.Data) {
				t.Errorf("%s = %x (%s), want %x", c.Format, ev.Pixels, ev.Message, c.Data)
			}
		}
	}
	if read != len(cases) {
		t.Errorf("%d readbacks, want %d", read, len(cases))
	}
}

func TestVulkan16BitFormatUsages(t *testing.T) {
	const copies = vkFormatFeatureTransferSrcBit | vkFormatFeatureTransferDstBit
	got := formatUsages(func(vk uint32) uint32 {
		return map[uint32]uint32{
			70: copies | vkFormatFeatureSampledImageBit,                                  // VK_FORMAT_R16_UNORM
			76: copies | vkFormatFeatureSampledImageBit | vkFormatFeatureFilterLinearBit, // VK_FORMAT_R16_SFLOAT
			77: vkFormatFeatureSampledImageBit,                                           // VK_FORMAT_R16G16_UNORM
			83: copies | vkFormatFeatureSampledImageBit | vkFormatFeatureFilterLinearBit, // VK_FORMAT_R16G16_SFLOAT
		}[vk]
	})
	want := map[driver.GPUTextureFormat]driver.GPUFormatUsage{
		driver.GPUFormatR16Unorm:  driver.GPUFormatSampled,
		driver.GPUFormatR16Float:  driver.GPUFormatSampled | driver.GPUFormatFilterable,
		driver.GPUFormatRG16Float: driver.GPUFormatSampled | driver.GPUFormatFilterable,
	}
	if !maps.Equal(got, want) {
		t.Errorf("formatUsages = %v, want %v", got, want)
	}
}
