package windows

import (
	"maps"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type fakeFormatOps map[uint32]uint32

func (f fakeFormatOps) FormatSupport(dxgi uint32) (uint32, bool) {
	return f[dxgi], dxgi != dxgiFmtR32G32B32A32Float
}

func TestD3DFormatUsagesFollowTheDevice(t *testing.T) {
	const sampled = d3d11FormatTexture2D | d3d11FormatShaderLoad
	const target = sampled | d3d11FormatRenderTarget | d3d11FormatMultisampleTarget | d3d11FormatMultisampleResolve
	got := d3dFormatUsages(fakeFormatOps{
		dxgiFmtR11G11B10Float:    sampled | d3d11FormatShaderSample,
		dxgiFmtR32Float:          target | d3d11FormatBlendable,
		dxgiFmtR32G32B32A32Float: target,
		dxgiFmtR16Unorm:          target | d3d11FormatShaderSample | d3d11FormatBlendable,
		dxgiFmtR16G16Float:       sampled | d3d11FormatShaderSample,
	})
	want := map[driver.GPUTextureFormat]driver.GPUFormatUsage{
		driver.GPUFormatRG11B10Float: driver.GPUFormatSampled | driver.GPUFormatFilterable,
		driver.GPUFormatR32Float:     driver.GPUFormatSampled | driver.GPUFormatRenderable | driver.GPUFormatBlendable | driver.GPUFormatMultisampled,
		driver.GPUFormatRGBA32Float:  driver.GPUFormatSampled | driver.GPUFormatRenderable,
		driver.GPUFormatR16Unorm:     driver.GPUFormatSampled | driver.GPUFormatFilterable | driver.GPUFormatRenderable | driver.GPUFormatBlendable | driver.GPUFormatMultisampled,
		driver.GPUFormatRG16Float:    driver.GPUFormatSampled | driver.GPUFormatFilterable,
	}
	if !maps.Equal(got, want) {
		t.Errorf("usages = %v, want %v", got, want)
	}
}
