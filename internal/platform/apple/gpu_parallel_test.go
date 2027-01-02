//go:build darwin

package apple

import (
	"fmt"
	"maps"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
)

// TestInParallelCallsEachOnce checks that every index is served exactly once, also with fewer calls than threads.
func TestInParallelCallsEachOnce(t *testing.T) {
	for _, n := range []int{0, 1, 3, 100} {
		calls := make([]atomic.Int32, n)
		inParallel(n, func(i int) { calls[i].Add(1) })
		for i := range calls {
			if got := calls[i].Load(); got != 1 {
				t.Errorf("of %d, call %d ran %d times", n, i, got)
			}
		}
	}
}

// TestLibraryAskedForAtOnceCompilesOnce checks that pipelines made at the same time from one source share one library, and that a source that does not compile fails for each of them instead of leaving one waiting.
func TestLibraryAskedForAtOnceCompilesOnce(t *testing.T) {
	dev, devGen := retainMetalDevice()
	if dev == 0 {
		t.Skip("no Metal device available")
	}
	defer dev.Send(selRelease)
	src := fmt.Sprintf("#include <metal_stdlib>\nusing namespace metal;\nkernel void noop(device ulong* out [[buffer(0)]]) { out[0] = %dul; }\n", time.Now().UnixNano())
	libs := make([]objc.ID, 8)
	errs := make([]error, 8)
	inParallel(len(libs), func(i int) { libs[i], errs[i] = gpuGetMetalLibrary(dev, devGen, src, false) })
	for i := range libs {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if libs[i] != libs[0] {
			t.Errorf("request %d got a library of its own", i)
		}
		libs[i].Send(selRelease)
	}
	inParallel(len(libs), func(i int) { _, errs[i] = gpuGetMetalLibrary(dev, devGen, src+"broken", false) })
	for i, err := range errs {
		if err == nil {
			t.Errorf("request %d got a library from a source that does not compile", i)
		}
	}
	mtlLibCacheMu.Lock()
	defer mtlLibCacheMu.Unlock()
	if len(mtlLibBusy) > 0 {
		t.Errorf("%d libraries are still marked as being compiled", len(mtlLibBusy))
	}
}

// TestPipelinesCompileWithTheirStates checks that a frame that creates pipelines and draws with them makes their states along with them, for the depth format of each pass, also of a depth texture the same frame creates, and that it leaves out passes that draw with other pipelines.
func TestPipelinesCompileWithTheirStates(t *testing.T) {
	dev, devGen := retainMetalDevice()
	if dev == 0 {
		t.Skip("no Metal device available")
	}
	defer dev.Send(selRelease)
	prog, err := wgsl.CompilePipeline(`
@vertex fn vs(@location(0) p: vec3<f32>) -> @builtin(position) vec4<f32> { return vec4<f32>(p, 1.0); }
@fragment fn fs() -> @location(0) vec4<f32> { return vec4<f32>(1.0); }
`)
	if err != nil {
		t.Fatal(err)
	}
	const (
		depth driver.GPUID = iota + 1
		target
		plain
		deep
		idle
	)
	rgba := driver.GPUFormatRGBA8Unorm
	pipeline := func(d *driver.GPUDepthStencilState) *driver.GPUPipelineDesc {
		return &driver.GPUPipelineDesc{
			Vertex:        driver.GPUShaderStage{IR: prog.IR, EntryPoint: "vs"},
			Fragment:      driver.GPUShaderStage{IR: prog.IR, EntryPoint: "fs"},
			VertexBuffers: []driver.GPUVertexBufferLayout{{Stride: 12, Attributes: []driver.GPUVertexAttribute{{Format: driver.GPUVertexFloat32x3}}}},
			Targets:       []driver.GPUColorTargetState{{Format: rgba, WriteMask: driver.GPUColorWriteAll}},
			DepthStencil:  d,
			SampleCount:   1,
		}
	}
	less := &driver.GPUDepthStencilState{Format: driver.GPUFormatDepth32Float, DepthWrite: true, DepthCompare: driver.GPUCompareLess}
	ops := []driver.GPUResourceOp{
		{Kind: driver.GPUOpCreatePipeline, ID: plain, Pipeline: pipeline(nil)},
		{Kind: driver.GPUOpCreatePipeline, ID: deep, Pipeline: pipeline(less)},
		{Kind: driver.GPUOpCreatePipeline, ID: idle, Pipeline: pipeline(nil)},
		{Kind: driver.GPUOpCreateTexture, ID: depth, Texture: &driver.GPUTextureDesc{Width: 4, Height: 4, Layers: 1, MipLevels: 1, Format: driver.GPUFormatDepth32Float, Usage: driver.GPUTextureRenderAttachment}},
	}
	color := []driver.GPUColorAttachment{{Texture: target}}
	draws := func(id driver.GPUID) []driver.GPUCommand {
		return []driver.GPUCommand{{Kind: driver.GPUCmdSetPipeline, ID: id}}
	}
	f := &frameRun{r: &gpuRender{device: dev, deviceGen: devGen}}
	f.compilePipelines(ops, []driver.GPUPass{
		{ColorAttachments: color, Commands: draws(plain)},
		{ColorAttachments: color, DepthStencil: &driver.GPUDepthStencilAttachment{Texture: depth}, Commands: draws(deep)},
		{IsCompute: true, Commands: draws(idle)},
	})
	for i, want := range [][]uint{{0}, {gpuPixelFormat(driver.GPUFormatDepth32Float)}, nil} {
		p, err := f.newPipeline(&ops[i])
		if err != nil {
			t.Fatal(err)
		}
		defer p.release()
		if got := slices.Collect(maps.Keys(p.states)); !slices.Equal(got, want) {
			t.Errorf("pipeline %d has states for the depth formats %v, want %v", i, got, want)
		}
	}
}
