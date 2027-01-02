package gpu_test

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/gpu"
)

// The writers drop what constants rule out, and what is left does the same on every backend (#7785).
func TestComputeConstantBranches(t *testing.T) {
	const src = `
const F: bool = false;
const T: bool = true;
const MODE: i32 = 2;

@group(0) @binding(0) var<storage, read_write> out: array<u32, 16>;
@group(0) @binding(1) var<storage, read_write> spare: array<u32, 4>;

fn touch(i: i32) -> bool {
	out[i] += 1u;
	return out[i] > 0u;
}

fn dead(i: i32) -> bool {
	spare[0] += 1u;
	out[i] = 99u;
	return true;
}

fn early(x: u32) -> u32 {
	if (T) {
		return x + 1u;
	}
	return x + 50u;
}

fn mode() -> u32 {
	switch (MODE) {
		case 1: { return 10u; }
		case 2, 3: { return 20u; }
		default: { return 30u; }
	}
}

@compute @workgroup_size(1)
fn main() {
	if (touch(0) && F) { out[1] = 99u; } else { out[1] = 1u; }
	if (touch(2) || T) { out[3] = 1u; } else { out[3] = 99u; }
	if (F && dead(4)) { out[4] = 99u; }
	if (T || dead(5)) { out[5] = 5u; }
	if (T && touch(6)) { out[7] = 7u; }
	out[8] = early(7u);
	out[9] = mode();
	for (var i = 0; i < 4; i++) {
		if (F) { continue; }
		if (i == 2) {
			if (T) { break; }
			out[10] = 99u;
		}
		out[10] += 1u;
	}
	while (T) {
		out[11] += 1u;
		if (out[11] > 2u) { break; }
	}
	while (F) { out[12] = 99u; }
	switch (MODE) {
		case 2: {
			out[13] = 13u;
			if (T) { break; }
			out[13] = 99u;
		}
		default: { out[13] = 98u; }
	}
	if (F) { _ = dead(14); }
}
`
	mod := gpu.MustCompileWGSL(src)
	forEachComputeTarget(t, 1, 1, func(t *testing.T, ct computeTarget) {
		buffer := func(size uint64) *gpu.Buffer {
			b, err := ct.dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc, Size: size})
			if err != nil {
				t.Fatalf("CreateBuffer: %v", err)
			}
			return b
		}
		out, spare := buffer(64), buffer(16)
		layout, err := ct.dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
			{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
		})
		if err != nil {
			t.Fatalf("CreateBindGroupLayout: %v", err)
		}
		group, err := ct.dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Buffer: out}, {Binding: 1, Buffer: spare}})
		if err != nil {
			t.Fatalf("CreateBindGroup: %v", err)
		}
		pipe, err := ct.dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
			Compute: gpu.ShaderStage{Module: mod, EntryPoint: "main"},
			Layouts: []*gpu.BindGroupLayout{layout},
		})
		if err != nil {
			t.Fatalf("CreateComputePipeline: %v", err)
		}
		enc := ct.dev.BeginEncoder()
		pass := enc.BeginComputePass()
		pass.SetPipeline(pipe)
		pass.SetBindGroup(0, group)
		if err := pass.Dispatch(1, 1, 1); err != nil {
			t.Fatalf("Dispatch: %v", err)
		}
		pass.End()
		ct.submit(t, enc)
		want := []uint32{1, 1, 1, 1, 0, 5, 1, 7, 8, 20, 2, 3, 0, 13, 0, 0}
		if got := ct.readUint32s(t, out, 16); !slices.Equal(got, want) {
			t.Errorf("out = %v, want %v", got, want)
		}
		if got := ct.readUint32s(t, spare, 4); !slices.Equal(got, make([]uint32, 4)) {
			t.Errorf("spare = %v, want zeros", got)
		}
	})
}
