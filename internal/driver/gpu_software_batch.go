package driver

import (
	"encoding/binary"
	"math"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// softVarying is a varying's value at a vertex: its components, or the bits of integer ones. Components its type lacks are 0.
type softVarying [4]float32

// packVarying returns an interpreted value as a varying of type t.
func packVarying(v *irVal, t shaderir.Type) (out softVarying) {
	switch t.Scalar() {
	case shaderir.Int:
		for k, x := range v.i {
			out[k] = math.Float32frombits(uint32(x))
		}
	case shaderir.Uint:
		for k, x := range v.u {
			out[k] = math.Float32frombits(x)
		}
	default:
		copy(out[:], v.f[:])
	}
	return out
}

// unpackVarying returns a varying of type t as the tree walker takes it.
func unpackVarying(x *softVarying, t shaderir.Type) irVal {
	v := irVal{typ: t}
	switch t.Scalar() {
	case shaderir.Int:
		for k, b := range x {
			v.i[k] = int32(math.Float32bits(b))
			v.f[k] = float32(v.i[k])
		}
	case shaderir.Uint:
		for k, b := range x {
			v.u[k] = math.Float32bits(b)
			v.f[k] = float32(v.u[k])
		}
	default:
		copy(v.f[:], x[:])
	}
	return v
}

// varyingInterp returns how varying i of p is interpolated.
func varyingInterp(p *shaderir.Program, i int) shaderir.Interpolation {
	if i < len(p.VaryingMeta) {
		return p.VaryingMeta[i].Interpolation
	}
	return shaderir.InterpPerspective
}

// Where the target fuses a product and a sum into one rounding, the compiler picks either of two products by the code around them, so the same formula may round differently in two functions. What weighs values therefore converts one of its products, which leaves only the other to fuse: lerp2 and lerp3 round their first product, lerp2Near its second, each as the arm64 goldens were drawn.
func lerp2(a, b, t float32) float32 { return float32(a*(1-t)) + b*t }

func lerp2Near(a, b, t float32) float32 { return a*(1-t) + float32(b*t) }

func lerp3(a, b, c, wa, wb, wc float32) float32 { return float32(a*wa) + b*wb + c*wc }

// attrsFit reports whether each attribute's buffer format has the type the shader declares. Where it does not, the tree walker computes with the format's.
func attrsFit(p *shaderir.Program, attrs []softAttrBinding) bool {
	if p == nil {
		return true
	}
	var zero [16]byte
	for _, a := range attrs {
		if t := decodeVertexAttr(zero[:], a.format).typ; !t.Equal(&p.Attributes[a.irIdx]) {
			return false
		}
	}
	return true
}

// useStages picks what shades c's draw: the compiled stages, unless tree is set or the stage needs the tree walker.
func (c *softDrawCtx) useStages(tree bool) {
	if tree {
		return
	}
	if c.pipe.attrsFit {
		c.vertStage, _ = c.sp.stage(c.prog, softVertex)
	}
	if c.prog.FragmentFunc.Block != nil {
		c.fragStage, _ = c.sp.stage(c.prog, softFragment)
	}
}

// softNeedsLOD reports whether an implicit level of detail matters: the texture has mipmaps, or the sampler filters minified and magnified texels differently.
func softNeedsLOD(tex *softTexture, desc *GPUSamplerDesc) bool {
	return tex != nil && (tex.mips > 1 || desc.MinFilter != desc.MagFilter)
}

// releaseStages gives back what c's draw ran its compiled stages with.
func (c *softDrawCtx) releaseStages() {
	if c.vertExec != nil {
		c.vertExec.release()
		c.vertExec = nil
	}
	if c.frag != nil && c.frag.exec != nil {
		c.frag.exec.release()
		c.frag.exec = nil
	}
	c.vertStage, c.fragStage = nil, nil
}

// ---- Vertices ----

// shadeCompiled is shade with the draw's compiled vertex shader.
func (vc *vertexChunk) shadeCompiled(c *softDrawCtx, lo, hi int) {
	p := c.vertStage
	e := c.vertExec
	if e == nil {
		e = p.acquire()
		e.bind(c)
		c.vertExec = e
	}
	per := p.lanes
	if c.sp.writes {
		per = 1
	}
	for ; lo < hi; lo += per {
		jobs := vc.jobs[lo:min(lo+per, hi)]
		vc.loadInputs(c, e, jobs)
		e.run(p.code, len(jobs))
		for l := range jobs {
			out := &vc.out[vc.jobSlot(lo+l)]
			out.pos = e.out4(0, l)
			for i := range out.varyings {
				out.varyings[i] = e.out4(i+1, l)
			}
		}
	}
}

// out4 returns an output's components for lane l, as bits where they are integers.
func (e *softExec) out4(i, l int) (v [4]float32) {
	outs, files := e.p.outs[4*i:][:4], e.p.outFile[4*i:][:4]
	for k, r := range outs {
		switch {
		case r < 0:
		case files[k] == 'f':
			v[k] = e.f[int(r)+l]
		default:
			v[k] = math.Float32frombits(e.u[int(r)+l])
		}
	}
	return v
}

// loadInputs fills the vertex shader's inputs for jobs, one to a lane.
func (vc *vertexChunk) loadInputs(c *softDrawCtx, e *softExec, jobs []vertexJob) {
	n := len(jobs)
	inputs := e.p.inputs
	for i := range inputs {
		in := &inputs[i]
		switch in.src {
		case softVertexIndex:
			r := e.u[in.reg:][:n]
			for l := range r {
				r[l] = jobs[l].index
			}
		case softVertexInstance:
			r := e.u[in.reg:][:n]
			for l := range r {
				r[l] = vc.firstInst + jobs[l].inst
			}
		default:
			if in.file == 'f' {
				clear(e.f[in.reg:][:n])
			} else {
				clear(e.u[in.reg:][:n])
			}
		}
	}
	for a := range c.pipe.attrs {
		am := &c.pipe.attrs[a]
		vb, ok := vc.vbufs[am.slotIdx]
		if !ok || vb.buf == nil {
			continue
		}
		// The components of the attribute the shader reads.
		first := int32(softVertexAttr + 4*am.irIdx)
		from := 0
		for from < len(inputs) && inputs[from].src < first {
			from++
		}
		to := from
		for to < len(inputs) && inputs[to].src < first+4 {
			to++
		}
		if from == to {
			continue
		}
		size := am.format.ByteSize()
		data := vb.buf.data
		for l, job := range jobs {
			elem := job.index
			if am.stepMode == GPUStepInstance {
				elem = vc.firstInst + job.inst/max(am.stepRate, 1)
			}
			off := vb.offset + uint64(elem)*am.stride + am.offset
			if off+size > uint64(len(data)) {
				continue
			}
			for i := from; i < to; i++ {
				in := &inputs[i]
				k := uint64(in.src - first)
				switch {
				case am.format == GPUVertexUnorm8x4:
					e.f[int(in.reg)+l] = float32(data[off+k]) / 255.0
				case in.file == 'f':
					e.f[int(in.reg)+l] = math.Float32frombits(binary.LittleEndian.Uint32(data[off+4*k:]))
				default:
					e.u[int(in.reg)+l] = binary.LittleEndian.Uint32(data[off+4*k:])
				}
			}
		}
	}
}

// ---- Fragments ----

// fragLane is a fragment waiting to be shaded: its pixel, the samples of it that its triangle covers, with their depths, and whether the triangle faces the front. A helper lane, which shades only for its neighbours' derivatives, covers none.
type fragLane struct {
	pix     int
	covered [4]bool
	depth   [4]float32
	helper  bool
	front   bool
}

// fragBatch collects a draw's fragments, across triangles, until they fill the lanes of its compiled fragment shader.
//
// Their colors are written in the order they came in, each through the depth and stencil tests, so a batch may hold a pixel more than once. Only the early depth test reads a buffer that may still miss a batched fragment's depth, and it can only let too many through: a fragment that fails a test against an older depth fails it against every one that passed the same test since, except with GPUCompareNotEqual.
type fragBatch struct {
	exec  *softExec
	n     int
	size  int
	lanes [softLanes]fragLane
}

// readyBatch returns c's batch, with its exec bound to the draw.
func (c *softDrawCtx) readyBatch() *fragBatch {
	b := c.frag
	if b.exec == nil {
		b.exec = c.fragStage.acquire()
		b.exec.bind(c)
		b.exec.quads = c.shadeQuads
		b.n, b.size = 0, c.fragStage.lanes
		if c.sp.writes {
			b.size = 1
		}
	}
	return b
}

// softWeights are a fragment's weights of its triangle's corners, for perspective-correct and for linear varyings, and its interpolated 1/w.
type softWeights struct {
	persp, linear [3]float32
	invSum        float32
}

// load fills the fragment shader's inputs for lane l, whose varyings are flat's or between those of r0, r1 and r2.
func (b *fragBatch) load(l int, coord [4]float32, front bool, w *softWeights, flat, r0, r1, r2 []softVarying) {
	e := b.exec
	inputs := e.p.inputs
	for i := range inputs {
		in := &inputs[i]
		at := int(in.reg) + l
		if in.src < softFragVarying {
			if in.src == softFragFront {
				e.u[at] = bit32(front)
			} else {
				e.f[at] = coord[in.src]
			}
			continue
		}
		v, k := int(in.src-softFragVarying)>>2, int(in.src-softFragVarying)&3
		switch {
		case in.none:
			e.u[at] = 0
		case in.interp == shaderir.InterpFlat:
			if in.file == 'f' {
				e.f[at] = flat[v][k]
			} else {
				e.u[at] = math.Float32bits(flat[v][k])
			}
		case in.interp == shaderir.InterpLinear:
			e.f[at] = lerp3(r0[v][k], r1[v][k], r2[v][k], w.linear[0], w.linear[1], w.linear[2])
		default:
			e.f[at] = lerp3(r0[v][k], r1[v][k], r2[v][k], w.persp[0], w.persp[1], w.persp[2])
		}
	}
}

// shadeBatch shades the fragments that wait and writes their colors.
func (c *softDrawCtx) shadeBatch() {
	b := c.frag
	if b == nil || b.n == 0 {
		return
	}
	e := b.exec
	e.run(e.p.code, b.n)
	for l := range b.n {
		lane := &b.lanes[l]
		if lane.helper || e.gone>>uint(l)&1 != 0 {
			continue
		}
		depth := lane.depth[0]
		outs := c.fragmentColors(l, &depth)
		if c.sp.fragDepth >= 0 {
			lane.depth = [4]float32{depth, depth, depth, depth}
		}
		c.writeFragment(lane.pix, &lane.covered, &lane.depth, &outs, lane.front)
	}
	b.n = 0
}

// fragmentColors returns the colors by location that the fragment shader left in lane l, and sets depth where it writes one.
func (c *softDrawCtx) fragmentColors(l int, depth *float32) (outs [maxSoftColorAttachments][4]float32) {
	e, p := c.frag.exec, c.prog
	if p.FragmentVoid {
		return outs
	}
	if len(p.FragmentOutputs) == 0 {
		outs[0] = e.out4(0, l)
		return outs
	}
	for i := range p.FragmentOutputs {
		v := e.out4(i, l)
		if i == c.sp.fragDepth {
			// The written depth is clamped to the viewport's depth range, as WebGPU clamps frag_depth.
			*depth = clampRange(v[0], min(c.vpMinD, c.vpMaxD), max(c.vpMinD, c.vpMaxD))
			continue
		}
		loc := uint32(i)
		if i < len(p.FragmentOutputMeta) {
			loc = p.FragmentOutputMeta[i].Location
		}
		if loc < maxSoftColorAttachments {
			if p.FragmentOutputs[i].Main == shaderir.Float {
				v[3] = 1
			}
			outs[loc] = v
		}
	}
	return outs
}

// ---- Compute ----

// bindWorkgroup gives the exec the workgroup variables of the next workgroup.
func (e *softExec) bindWorkgroup(bufs []*softBuffer) {
	for i, b := range e.p.bufs {
		if b.workgroup && b.binding < len(bufs) {
			e.bufs[i] = bufs[b.binding].data
		}
	}
}

// runInvocation runs the compute invocation that vm names.
func (e *softExec) runInvocation(vm *irVM) {
	for i := range e.p.inputs {
		in := &e.p.inputs[i]
		var v uint32
		switch k := in.src; {
		case k < softComputeLocal:
			v = vm.globalID[k]
		case k < softComputeGroup:
			v = vm.localID[k-softComputeLocal]
		case k < softComputeNumGroups:
			v = vm.workgroupID[k-softComputeGroup]
		case k < softComputeLocalIndex:
			v = vm.numWorkgroups[k-softComputeNumGroups]
		default:
			v = vm.localIdx
		}
		e.u[in.reg] = v
	}
	e.run(e.p.code, 1)
}
