package vkgpu

import (
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
)

func TestPreciseMathPreservesNaNInf(t *testing.T) {
	for _, software := range []bool{false, true} {
		t.Run(fmt.Sprintf("software=%v", software), func(t *testing.T) { checkPreciseMath(t, software) })
	}
}

func checkPreciseMath(t *testing.T, software bool) {
	var errs []*driver.GPUEvent
	readbacks := map[uint64]*driver.GPUEvent{}
	h, err := NewHeadless(driver.GPUViewConfig{ColorFormat: driver.GPUFormatRGBA8Unorm}, 1, 1, software, func(ev *driver.GPUEvent) {
		switch ev.Kind {
		case driver.GPUEventError:
			errs = append(errs, ev)
		case driver.GPUEventReadback:
			readbacks[ev.ReadbackID] = ev
		}
	})
	if err != nil {
		t.Skip(err)
	}
	defer h.Release()
	if !h.preservesNaNInf {
		t.Skipf("%s does not preserve NaN and infinity", h.Ready().Adapter.Description)
	}

	const src = `
@group(0) @binding(0) var<storage, read_write> data: array<u32>;

@compute @workgroup_size(1)
fn main() {
	let zero = data[0];
	let nan = bitcast<f32>(0x7fc00000u + zero);
	let inf = bitcast<f32>(0x7f800000u + zero);
	let diff = inf - inf;
	data[0] = select(0u, 1u, nan != nan);
	data[1] = select(0u, 1u, diff != 0.0);
	data[2] = select(0u, 1u, diff != diff);
	data[3] = bitcast<u32>(-1.0 / inf);
}
`
	pp, err := wgsl.CompilePipeline(src)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}
	blobs := blobRecorder{}
	pipeline := &driver.GPUComputePipelineDesc{
		Compute:     driver.GPUShaderStage{IR: pp.IR, EntryPoint: "main"},
		Layouts:     []driver.GPUID{2},
		PreciseMath: true,
		CacheKey:    "key",
		BlobCache:   blobs,
	}
	h.Submit(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{
				Size:  16,
				Usage: driver.GPUBufferStorage | driver.GPUBufferCopySrc | driver.GPUBufferCopyDst,
				Data:  make([]byte, 16),
			}},
			{Kind: driver.GPUOpCreateBindGroupLayout, ID: 2, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{Entries: []driver.GPUBindGroupLayoutEntry{
				{Binding: 0, Visibility: driver.GPUStageCompute, Type: driver.GPUBindingStorage},
			}}},
			{Kind: driver.GPUOpCreateBindGroup, ID: 3, BindGroup: &driver.GPUBindGroupDesc{Layout: 2, Entries: []driver.GPUBindGroupEntry{
				{Binding: 0, Buffer: 1},
			}}},
			{Kind: driver.GPUOpCreateComputePipeline, ID: 4, ComputePipeline: pipeline},
			{Kind: driver.GPUOpReadBuffer, ID: 1, ReadbackID: 1, ReadbackSize: 16},
		},
		Passes: []driver.GPUPass{{IsCompute: true, Commands: []driver.GPUCommand{
			{Kind: driver.GPUCmdSetComputePipeline, ID: 4},
			{Kind: driver.GPUCmdSetBindGroup, Slot: 0, ID: 3},
			{Kind: driver.GPUCmdDispatch, U0: 1, U1: 1, U2: 1},
		}}},
	})
	h.Wait()
	if len(errs) > 0 {
		t.Fatalf("Vulkan errors: %+v", errs[0])
	}
	rb := readbacks[1]
	if rb == nil || rb.Message != "" || len(rb.Pixels) != 16 {
		t.Fatalf("unexpected readback: %+v", rb)
	}
	for i, want := range []uint32{1, 1, 1, 0x80000000} {
		if got := binary.LittleEndian.Uint32(rb.Pixels[i*4:]); got != want {
			t.Errorf("data[%d] = %#x, want %#x", i, got, want)
		}
	}

	// A device without the support compiles other SPIR-V for the same cache key, so its blob must not take this one's place.
	h.preservesNaNInf = false
	h.createComputePipeline(5, pipeline)
	h.pipelines[5].handle()
	if len(errs) > 0 {
		t.Fatalf("Vulkan errors without the support: %+v", errs[0])
	}
	if len(blobs) != 2 {
		t.Errorf("stored %d pipeline cache blobs, want one with the support and one without", len(blobs))
	}
}

// blobRecorder is a GPUPipelineBlobCache in memory.
type blobRecorder map[string][]byte

func (b blobRecorder) GetBackendBlob(key, backend string) ([]byte, bool) {
	data, ok := b[key+"."+backend]
	return data, ok
}

func (b blobRecorder) PutBackendBlob(key, backend string, data []byte) error {
	b[key+"."+backend] = append([]byte(nil), data...)
	return nil
}
