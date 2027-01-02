//go:build darwin

package apple

import (
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// compiledPipeline is what gpuNewPipeline returned.
type compiledPipeline struct {
	pipeline *gpuPipeline
	err      error
}

// inParallel calls do with 0 to n-1 on several threads, each call in an autorelease pool of its own, and returns when all are done. Metal compiles the shaders of an app's first start for seconds, and on one thread one after another.
func inParallel(n int, do func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				withPool(func() { do(i) })
			}
		})
	}
	wg.Wait()
}

// compilePipelines compiles the pipelines that ops create, all at once. newPipeline hands them out.
func (f *frameRun) compilePipelines(ops []driver.GPUResourceOp) {
	var create []*driver.GPUResourceOp
	for i := range ops {
		if op := &ops[i]; op.Kind == driver.GPUOpCreatePipeline && op.Pipeline != nil {
			create = append(create, op)
		}
	}
	if len(create) < 2 {
		return
	}
	made := make([]compiledPipeline, len(create))
	inParallel(len(create), func(i int) {
		made[i].pipeline, made[i].err = gpuNewPipeline(f.r.device, f.r.deviceGen, create[i].Pipeline)
	})
	f.compiled = make(map[*driver.GPUResourceOp]compiledPipeline, len(create))
	for i, op := range create {
		f.compiled[op] = made[i]
	}
}

// newPipeline returns the pipeline op creates.
func (f *frameRun) newPipeline(op *driver.GPUResourceOp) (*gpuPipeline, error) {
	if c, ok := f.compiled[op]; ok {
		return c.pipeline, c.err
	}
	return gpuNewPipeline(f.r.device, f.r.deviceGen, op.Pipeline)
}

// compileStates makes the pipeline states that passes need and nothing has made yet, all at once. One that fails is left for its pass, which reports it.
func (r *gpuRender) compileStates(passes []driver.GPUPass) {
	type need struct {
		pipeline *gpuPipeline
		depth    uint
	}
	var needs []need
	seen := map[need]bool{}
	for i := range passes {
		p := &passes[i]
		if p.IsCompute {
			continue
		}
		depth := r.passDepthFormat(p)
		for c := range p.Commands {
			if p.Commands[c].Kind != driver.GPUCmdSetPipeline {
				continue
			}
			n := need{r.pipelines[p.Commands[c].ID], depth}
			if n.pipeline == nil || seen[n] {
				continue
			}
			seen[n] = true
			if _, ok := n.pipeline.states[depth]; !ok {
				needs = append(needs, n)
			}
		}
	}
	if len(needs) < 2 {
		return
	}
	states := make([]objc.ID, len(needs))
	inParallel(len(needs), func(i int) { states[i], _ = needs[i].pipeline.makeState(needs[i].depth) })
	for i, n := range needs {
		if states[i] != 0 {
			n.pipeline.states[n.depth] = states[i]
		}
	}
}

// passDepthFormat returns the pixel format of the depth attachment p draws with, 0 for none.
func (r *gpuRender) passDepthFormat(p *driver.GPUPass) uint {
	depth := r.depth
	if ds := p.DepthStencil; ds != nil {
		if ds.Texture != 0 {
			depth = r.textures[ds.Texture]
		}
	} else if len(p.ColorAttachments) > 0 && !slices.ContainsFunc(p.ColorAttachments, func(ca driver.GPUColorAttachment) bool { return ca.Texture == 0 }) {
		// Only a pass that draws into the view gets the view's depth without asking.
		return 0
	}
	if depth == nil {
		return 0
	}
	return gpuPixelFormat(depth.desc.Format)
}
