package driver

import (
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// softCacheBytes is about how much memory the compiled stages that softCache keeps may take. A pipeline keeps its own, in the cache or not.
const softCacheBytes = 64 << 20

// softEntryBytes is what softCache counts for a stage before it is compiled, or that the tree walker runs.
const softEntryBytes = 1 << 10

// softCache holds the stages that the process compiled, whichever device drew with them.
var softCache = softStageCache{stages: map[[32]byte]*softCompiled{}, max: softCacheBytes}

// softCompiled is a stage that is compiled when a draw or dispatch first needs it. Nothing in it belongs to a device or a draw, whose state a softExec holds, so devices share it.
type softCompiled struct {
	once sync.Once
	// st is the stage, or nil where the tree walker runs it, because of why.
	st  *softStage
	why string

	key [32]byte
	// bytes is about how much memory it takes, and used when a pipeline last asked for it, both under the cache's lock.
	bytes int
	used  uint64
}

// softStageCache keeps stages by all that compiling them reads. It drops those that no pipeline asked for the longest once they take more than max bytes.
type softStageCache struct {
	mu     sync.Mutex
	stages map[[32]byte]*softCompiled
	bytes  int
	max    int
	clock  uint64
}

// stageIR returns what a stage of p is compiled from: p without its other stages, the functions that only those call, and its names.
func stageIR(p *shaderir.Program, kind softStageKind) *shaderir.Program {
	q := &shaderir.Program{Privates: p.Privates, Workgroups: p.Workgroups, Varyings: p.Varyings, Bindings: p.Bindings}
	var block *shaderir.Block
	switch kind {
	case softVertex:
		q.VertexFunc, q.Attributes = p.VertexFunc, p.Attributes
		block = p.VertexFunc.Block
	case softFragment:
		q.FragmentFunc, q.VaryingMeta = p.FragmentFunc, p.VaryingMeta
		q.FragmentOutputs, q.FragmentVoid = p.FragmentOutputs, p.FragmentVoid
		block = p.FragmentFunc.Block
	case softCompute:
		q.ComputeFunc = p.ComputeFunc
		block = p.ComputeFunc.Block
	}
	for _, fn := range p.ReachableFuncsFromBlock(block) {
		q.Funcs = append(q.Funcs, *fn)
	}
	return q
}

// get returns the stage of ir, which stageIR made, in a program that sp describes. It may not be compiled yet.
func (c *softStageCache) get(ir *shaderir.Program, sp *softProgram, kind softStageKind) *softCompiled {
	data, err := shaderir.MarshalProgram(ir)
	if err != nil {
		// IR that cannot be written, as with a constant that is not finite, has no key.
		return &softCompiled{}
	}
	// What the compiler reads of sp, which the program's other stages count for as well.
	data = append(data, byte(kind), byte(bit32(sp.writes)), byte(bit32(sp.derivatives)), byte(bit32(sp.implicitLOD)))
	key := Sum256(data)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clock++
	s := c.stages[key]
	if s != nil {
		s.used = c.clock
	} else {
		s = &softCompiled{key: key, used: c.clock}
		c.stages[key] = s
		c.grow(s, softEntryBytes)
	}
	return s
}

// add counts what s was compiled to.
func (c *softStageCache) add(s *softCompiled, st *softStage) {
	if st == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stages[s.key] == s {
		c.grow(s, st.bytes())
	}
}

// grow adds n bytes to s and makes room for them by dropping others, or s where it does not fit on its own.
func (c *softStageCache) grow(s *softCompiled, n int) {
	s.bytes += n
	c.bytes += n
	if s.bytes > c.max {
		c.drop(s)
	}
	for c.bytes > c.max {
		var oldest *softCompiled
		for _, o := range c.stages {
			if o != s && (oldest == nil || o.used < oldest.used) {
				oldest = o
			}
		}
		c.drop(oldest)
	}
}

func (c *softStageCache) drop(s *softCompiled) {
	delete(c.stages, s.key)
	c.bytes -= s.bytes
}

// bytes returns about how much memory p takes, with the registers of one softExec.
func (p *softStage) bytes() int {
	const ins, tex = 32, 160
	return ins*(len(p.code)+len(p.uniform)) + tex*len(p.texs) + 4*p.lanes*(p.floats+p.uints)
}

// softShared is a program's share of a stage in softCache, which it keeps when the cache drops it.
type softShared struct {
	once sync.Once
	// of is nil until the stage is compiled.
	of atomic.Pointer[softCompiled]
}

// stage returns a compiled stage of p, which every pipeline of the process with the same one shares, or nil and why the tree walker runs it.
func (sp *softProgram) stage(p *shaderir.Program, kind softStageKind) (*softStage, string) {
	c := sp.stages[kind].of.Load()
	if c == nil {
		c = sp.compile(p, kind)
	}
	return c.st, c.why
}

// compile is stage for one that p has not asked for yet.
func (sp *softProgram) compile(p *shaderir.Program, kind softStageKind) *softCompiled {
	share := &sp.stages[kind]
	share.once.Do(func() {
		ir := stageIR(p, kind)
		c := softCache.get(ir, sp, kind)
		c.once.Do(func() {
			// From ir rather than p, so that it depends on nothing that the key lacks.
			c.st, c.why = compileSoftStage(ir, sp, kind)
			softCache.add(c, c.st)
		})
		share.of.Store(c)
	})
	return share.of.Load()
}

// compileAhead starts to compile the stages that passes draw or dispatch with and no frame before did, each on a goroutine of its own. The first draw waits for its own stages alone, and execFrame for all of them at its end.
func (d *GPUSoftwareDevice) compileAhead(passes []GPUPass) {
	if d.walkTree {
		return
	}
	start := func(p *shaderir.Program, sp *softProgram, kind softStageKind, block *shaderir.Block) {
		if block != nil {
			d.compiling.Go(func() { sp.stage(p, kind) })
		}
	}
	for i := range passes {
		var pipe *softPipeline
		var comp *softComputePipeline
		for k := range passes[i].Commands {
			switch cmd := &passes[i].Commands[k]; cmd.Kind {
			case GPUCmdSetPipeline:
				pipe = d.pipelines[cmd.ID]
			case GPUCmdSetComputePipeline:
				comp = d.computePipelines[cmd.ID]
			case GPUCmdDraw, GPUCmdDrawIndexed, GPUCmdDrawInstanced, GPUCmdDrawIndexedInstanced, GPUCmdDrawIndirect, GPUCmdDrawIndexedIndirect:
				if pipe != nil && pipe.combined != nil && !pipe.prog.ahead {
					pipe.prog.ahead = true
					start(pipe.combined, pipe.prog, softVertex, pipe.combined.VertexFunc.Block)
					start(pipe.combined, pipe.prog, softFragment, pipe.combined.FragmentFunc.Block)
				}
			case GPUCmdDispatch, GPUCmdDispatchIndirect:
				if comp != nil && !comp.prog.ahead {
					comp.prog.ahead = true
					start(comp.desc.Compute.IR, comp.prog, softCompute, comp.desc.Compute.IR.ComputeFunc.Block)
				}
			}
		}
	}
}
