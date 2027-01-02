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

// maxCompileThreads bounds the threads inParallel starts. It is above the number of processors: a thread whose pipeline shares its source with one that another thread compiles only waits, and must not keep a source nobody compiles yet from starting.
const maxCompileThreads = 64

// inParallel calls do with 0 to n-1 on several threads, each call in an autorelease pool of its own, and returns when all are done. Metal compiles the shaders of an app's first start for seconds, and on one thread one after another.
func inParallel(n int, do func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(n, max(maxCompileThreads, runtime.GOMAXPROCS(0))) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				withPool(func() { do(i) })
			}
		})
	}
	wg.Wait()
}

// compilePipelines compiles the pipelines that ops create and the states passes draw with them, all at once: each state follows its own library, without waiting for the others. newPipeline hands the pipelines out. A state that fails is left for its pass, which reports it.
func (f *frameRun) compilePipelines(ops []driver.GPUResourceOp, passes []driver.GPUPass) {
	var create []*driver.GPUResourceOp
	index := map[driver.GPUID]int{}
	textures := map[driver.GPUID]*driver.GPUTextureDesc{}
	for i := range ops {
		switch op := &ops[i]; {
		case op.Kind == driver.GPUOpCreatePipeline && op.Pipeline != nil:
			index[op.ID] = len(create)
			create = append(create, op)
		case op.Kind == driver.GPUOpCreateTexture && op.Texture != nil:
			textures[op.ID] = op.Texture
		}
	}
	if len(create) == 0 {
		return
	}
	depths := make([][]uint, len(create))
	for i := range passes {
		p := &passes[i]
		if p.IsCompute {
			continue
		}
		depth := f.r.passDepthFormat(p, textures)
		for c := range p.Commands {
			if p.Commands[c].Kind != driver.GPUCmdSetPipeline {
				continue
			}
			if n, ok := index[p.Commands[c].ID]; ok && !slices.Contains(depths[n], depth) {
				depths[n] = append(depths[n], depth)
			}
		}
	}
	made := make([]compiledPipeline, len(create))
	inParallel(len(create), func(i int) {
		p, err := gpuNewPipeline(f.r.device, f.r.deviceGen, create[i].Pipeline)
		made[i] = compiledPipeline{p, err}
		if err != nil {
			return
		}
		for _, depth := range depths[i] {
			_, _ = p.state(depth)
		}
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

// compileStates makes the pipeline states that passes need and nothing has made yet, those of pipelines an earlier frame created, all at once. One that fails is left for its pass, which reports it.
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
		depth := r.passDepthFormat(p, nil)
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

// passDepthFormat returns the pixel format of the depth attachment p draws with, 0 for none. created holds the textures of operations that have not run yet.
func (r *gpuRender) passDepthFormat(p *driver.GPUPass, created map[driver.GPUID]*driver.GPUTextureDesc) uint {
	depth := r.depth
	if ds := p.DepthStencil; ds != nil {
		if ds.Texture != 0 {
			if desc := created[ds.Texture]; desc != nil {
				return gpuPixelFormat(desc.Format)
			}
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
