package driver

import "testing"

func TestSampleSoftLevelWrapsTexelReads(t *testing.T) {
	linear := func(mode GPUAddressMode) GPUSamplerDesc {
		return GPUSamplerDesc{
			MinFilter: GPUFilterLinear, MagFilter: GPUFilterLinear,
			AddressU: mode, AddressV: mode,
		}
	}
	color := &softTexture{
		desc: GPUTextureDesc{Width: 2, Height: 1},
		color: []float32{
			0, 0, 0, 1,
			1, 1, 1, 1,
		},
	}
	rows := &softTexture{
		desc: GPUTextureDesc{Width: 1, Height: 2},
		color: []float32{
			0, 0, 0, 1,
			1, 1, 1, 1,
		},
	}
	depth := &softTexture{
		desc:  GPUTextureDesc{Width: 2, Height: 1},
		depth: []float32{0.25, 0.75},
	}

	for _, tc := range []struct {
		name       string
		tex        *softTexture
		mode       GPUAddressMode
		u, v       float32
		offX, offY int
		want       float32
	}{
		{"repeat color u=0", color, GPUAddressRepeat, 0, 0.5, 0, 0, 0.5},
		{"repeat color u=1", color, GPUAddressRepeat, 1, 0.5, 0, 0, 0.5},
		{"repeat color u=0.99", color, GPUAddressRepeat, 0.99, 0.5, 0, 0, 0.52},
		{"clamp color u=0", color, GPUAddressClampToEdge, 0, 0.5, 0, 0, 0},
		{"clamp color u=1", color, GPUAddressClampToEdge, 1, 0.5, 0, 0, 1},
		{"repeat color offX", color, GPUAddressRepeat, 0.5, 0.5, -1, 0, 0.5},
		{"mirror color u=0", color, GPUAddressMirrorRepeat, 0, 0.5, 0, 0, 0},
		{"mirror color u=1", color, GPUAddressMirrorRepeat, 1, 0.5, 0, 0, 1},
		{"repeat rows v=0", rows, GPUAddressRepeat, 0.5, 0, 0, 0, 0.5},
		{"repeat rows v=1", rows, GPUAddressRepeat, 0.5, 1, 0, 0, 0.5},
		{"clamp rows v=0", rows, GPUAddressClampToEdge, 0.5, 0, 0, 0, 0},
		{"repeat rows offY", rows, GPUAddressRepeat, 0.5, 0.5, 0, -1, 0.5},
		{"mirror rows v=0", rows, GPUAddressMirrorRepeat, 0.5, 0, 0, 0, 0},
		{"mirror rows v=1", rows, GPUAddressMirrorRepeat, 0.5, 1, 0, 0, 1},
		{"repeat depth u=0", depth, GPUAddressRepeat, 0, 0.5, 0, 0, 0.5},
		{"repeat depth u=1", depth, GPUAddressRepeat, 1, 0.5, 0, 0, 0.5},
		{"repeat depth u=0.99", depth, GPUAddressRepeat, 0.99, 0.5, 0, 0, 0.51},
		{"clamp depth u=0", depth, GPUAddressClampToEdge, 0, 0.5, 0, 0, 0.25},
		{"mirror depth u=0", depth, GPUAddressMirrorRepeat, 0, 0.5, 0, 0, 0.25},
		{"mirror depth u=1", depth, GPUAddressMirrorRepeat, 1, 0.5, 0, 0, 0.75},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desc := linear(tc.mode)
			got := sampleSoftLevel(tc.tex, &desc, tc.u, tc.v, tc.offX, tc.offY, false)
			if d := got[0] - tc.want; d > 1e-5 || d < -1e-5 {
				t.Errorf("sampleSoftLevel(...) = %v, want %v", got[0], tc.want)
			}
		})
	}
}
