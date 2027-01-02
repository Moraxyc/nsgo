package driver

import (
	"encoding/binary"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// softRig runs the stages of one program with both the tree walker and compiled code on the same random resources.
type softRig struct {
	tb   testing.TB
	rng  *rand.Rand
	p    *shaderir.Program
	sp   *softProgram
	dev  *GPUSoftwareDevice
	pipe *softPipeline
	bgs  map[uint32]softBoundGroup
	id   GPUID
}

func newSoftRig(tb testing.TB, p *shaderir.Program, seed uint64) *softRig {
	r := &softRig{tb: tb, rng: rand.New(rand.NewPCG(seed, 7)), p: p, sp: newSoftProgram(p), bgs: map[uint32]softBoundGroup{}}
	r.dev = &GPUSoftwareDevice{buffers: map[GPUID]*softBuffer{}, textures: map[GPUID]*softTexture{}, samplers: map[GPUID]*softSampler{}}
	r.pipe = &softPipeline{combined: p, prog: r.sp, attrsFit: true}
	for _, b := range p.Bindings {
		if r.bgs[b.Group].bg == nil {
			r.bgs[b.Group] = softBoundGroup{bg: &softBindGroup{entries: map[uint32]GPUBindGroupEntry{}}}
		}
		r.id++
		e := GPUBindGroupEntry{Binding: b.Binding}
		switch b.Kind {
		case shaderir.BindingUniformBuffer, shaderir.BindingStorageBufferRead, shaderir.BindingStorageBufferReadWrite:
			data := r.fill(b.Type, nil, 0)
			r.dev.buffers[r.id] = &softBuffer{data: data}
			e.Buffer = r.id
		case shaderir.BindingTexture, shaderir.BindingStorageTexture:
			r.dev.textures[r.id] = r.texture(b.Type)
			e.Texture = r.id
		case shaderir.BindingSampler:
			modes := []GPUAddressMode{GPUAddressClampToEdge, GPUAddressRepeat, GPUAddressMirrorRepeat}
			filters := []GPUFilterMode{GPUFilterNearest, GPUFilterLinear, GPUFilterLinear}
			r.dev.samplers[r.id] = &softSampler{desc: GPUSamplerDesc{
				AddressU: pick(r, modes), AddressV: pick(r, modes), AddressW: pick(r, modes),
				MinFilter: pick(r, filters), MagFilter: pick(r, filters), MipmapFilter: pick(r, filters),
				Compare: pick(r, []GPUCompareFunc{GPUCompareUndefined, GPUCompareLess, GPUCompareGreater}),
			}}
			e.Sampler = r.id
		}
		r.bgs[b.Group].bg.entries[b.Binding] = e
	}
	return r
}

func pick[T any](r *softRig, from []T) T { return from[r.rng.IntN(len(from))] }

// float returns a number a shader might meet, now and then one that is special.
func (r *softRig) float() float32 {
	switch r.rng.IntN(24) {
	case 0:
		return 0
	case 1:
		return 1
	case 2:
		return pick(r, []float32{float32(math.Copysign(0, -1)), 1e-30, 1e30, -1e9, float32(math.Inf(1)), float32(math.NaN())})
	case 3, 4, 5:
		return r.rng.Float32()
	}
	return float32(r.rng.NormFloat64() * 2)
}

func (r *softRig) int() uint32 {
	switch r.rng.IntN(16) {
	case 0:
		return pick(r, []uint32{math.MaxUint32, 1 << 31, math.MaxInt32, 1 << 16})
	case 1:
		return -uint32(r.rng.IntN(9))
	}
	return uint32(r.rng.IntN(9))
}

// fill appends random bytes of a buffer type, a runtime array of a few elements, from offset off on.
func (r *softRig) fill(t shaderir.Type, data []byte, off int) []byte {
	put := func(off int, v uint32) {
		for len(data) < off+4 {
			data = append(data, 0)
		}
		binary.LittleEndian.PutUint32(data[off:], v)
	}
	switch {
	case t.Main == shaderir.Struct:
		for i, sub := range t.Sub {
			data = r.fill(sub, data, off+t.StorageStructFieldOffset(i))
		}
	case t.Main == shaderir.Array:
		n := t.Length
		if n == 0 {
			n = 7
		}
		for i := range n {
			data = r.fill(t.Sub[0], data, off+i*t.Sub[0].StorageStride())
		}
	case t.IsMatrix():
		for c := range t.MatrixCols() {
			for k := range t.MatrixRows() {
				put(off+c*matrixStride(t)+4*k, math.Float32bits(r.float()))
			}
		}
	default:
		for k := range max(t.VectorElementCount(), 1) {
			switch {
			case t.Scalar() == shaderir.Float:
				put(off+4*k, math.Float32bits(r.float()))
			case t.Main == shaderir.Bool:
				put(off+4*k, uint32(r.rng.IntN(2)))
			default:
				put(off+4*k, r.int())
			}
		}
	}
	return data
}

func (r *softRig) texture(t shaderir.Type) *softTexture {
	desc := GPUTextureDesc{Width: uint32(1 + r.rng.IntN(9)), Height: uint32(1 + r.rng.IntN(9)), Dimension: GPUDim2D, Format: GPUFormatRGBA32Float}
	tex := &softTexture{layers: 1, mips: uint32(1 + r.rng.IntN(3)), samples: 1}
	switch t.Main {
	case shaderir.Texture2DArray:
		desc.Dimension, tex.layers = GPUDim2DArray, 3
	case shaderir.TextureCube:
		desc.Dimension, desc.Height, tex.layers = GPUDimCube, desc.Width, 6
	case shaderir.Texture3D, shaderir.TextureStorage3D:
		desc.Dimension, desc.Depth = GPUDim3D, uint32(1+r.rng.IntN(5))
	}
	switch t.Main {
	case shaderir.TextureStorage2D, shaderir.TextureStorage3D, shaderir.TextureDepth2D:
		tex.mips = 1
	case shaderir.TextureMultisampled2D:
		tex.mips, tex.samples = 1, 4
	}
	tex.desc = desc
	level := func(mip uint32) *softTexture {
		d := desc
		d.Width, d.Height, d.Depth = max(d.Width>>mip, 1), max(d.Height>>mip, 1), max(d.Depth>>mip, 1)
		l := &softTexture{desc: d, layers: 1, mips: 1, samples: tex.samples}
		n := int(d.Width*d.Height*d.Depth) * tex.samples
		if t.Main == shaderir.TextureDepth2D {
			for range n {
				l.depth = append(l.depth, r.rng.Float32())
			}
			return l
		}
		for range 4 * n {
			l.color = append(l.color, r.rng.Float32()*2-0.5)
		}
		return l
	}
	for range tex.layers {
		for mip := range tex.mips {
			l := level(mip)
			if tex.color == nil && tex.depth == nil {
				tex.color, tex.depth = l.color, l.depth
			}
			tex.sub = append(tex.sub, l)
		}
	}
	return tex
}

func (r *softRig) ctx() *softDrawCtx {
	locals := func(b *shaderir.Block, n int) []irVal {
		if b != nil {
			n += len(b.LocalVars)
		}
		return make([]irVal, n)
	}
	p := r.p
	return &softDrawCtx{
		dev: r.dev, prog: p, sp: r.sp, pipe: r.pipe, bindGroups: r.bgs, vpMaxD: 1,
		bindingCache: make([]irVal, len(p.Bindings)), bindingCached: make([]bool, len(p.Bindings)),
		vertLocals:     locals(p.VertexFunc.Block, len(p.Attributes)+len(p.Varyings)+1),
		fragLocals:     locals(p.FragmentFunc.Block, len(p.Varyings)+len(p.FragmentOutputs)+1),
		interpVaryings: make([]irVal, len(p.Varyings)),
	}
}

func sameSoftFloat(a, b float32) bool {
	return math.Float32bits(a) == math.Float32bits(b) || a != a && b != b
}

// varying returns a random value of type t.
func (r *softRig) varying(t shaderir.Type) (v softVarying) {
	for k := range max(t.VectorElementCount(), 1) {
		if t.Scalar() == shaderir.Float {
			v[k] = r.float()
		} else {
			v[k] = math.Float32frombits(r.int())
		}
	}
	return v
}

// vertices compares a compiled vertex stage on a chunk of vertices.
func (r *softRig) vertices(st *softStage) error {
	c := r.ctx()
	for _, t := range r.p.Attributes {
		r.id++
		n := max(t.VectorElementCount(), 1)
		var data []byte
		for range 40 * n {
			v := r.int()
			if t.Scalar() == shaderir.Float {
				v = math.Float32bits(r.float())
			}
			data = binary.LittleEndian.AppendUint32(data, v)
		}
		format := map[shaderir.BasicType]GPUVertexFormat{
			shaderir.Float: GPUVertexFloat32, shaderir.Vec2: GPUVertexFloat32x2, shaderir.Vec3: GPUVertexFloat32x3, shaderir.Vec4: GPUVertexFloat32x4,
			shaderir.Int: GPUVertexSint32, shaderir.IVec2: GPUVertexSint32x2, shaderir.IVec3: GPUVertexSint32x3, shaderir.IVec4: GPUVertexSint32x4,
			shaderir.Uint: GPUVertexUint32, shaderir.UVec2: GPUVertexUint32x2, shaderir.UVec3: GPUVertexUint32x3, shaderir.UVec4: GPUVertexUint32x4,
		}[t.Main]
		i := len(r.pipe.attrs)
		r.pipe.attrs = append(r.pipe.attrs, softAttrBinding{slotIdx: uint32(i), stride: uint64(4 * n), format: format, irIdx: i})
		if t.Main == shaderir.Float && r.rng.IntN(2) == 0 {
			r.pipe.attrs[i].stepMode = GPUStepInstance
		}
		r.dev.buffers[r.id] = &softBuffer{data: data}
	}
	nv := len(r.p.Varyings)
	chunk := func() *vertexChunk {
		vc := &vertexChunk{vbufs: map[uint32]softVBSlot{}, firstInst: 2, varyings: make([]softVarying, 40*nv)}
		for i := range r.p.Attributes {
			vc.vbufs[uint32(i)] = softVBSlot{buf: r.dev.buffers[r.id-GPUID(len(r.p.Attributes)-1-i)]}
		}
		for j := range 40 {
			vc.jobs = append(vc.jobs, vertexJob{index: uint32(j), inst: uint32(j % 3)})
			vc.out = append(vc.out, shadedVertex{varyings: vc.varyings[j*nv : (j+1)*nv]})
		}
		return vc
	}
	before := r.snapshot()
	want, got := chunk(), chunk()
	want.shade(c, make([]irVal, len(r.p.Attributes)), 0, 40)
	after := r.restore(before)
	c.vertStage = st
	got.shade(c, nil, 0, 40)
	c.releaseStages()
	for j := range want.out {
		for k := range 4 {
			if a, b := want.out[j].pos[k], got.out[j].pos[k]; !sameSoftFloat(a, b) {
				return fmt.Errorf("vertex %d: position[%d] = %v, the tree walker's is %v", j, k, b, a)
			}
		}
		for i := range nv {
			for k := range 4 {
				if a, b := want.out[j].varyings[i][k], got.out[j].varyings[i][k]; !sameSoftFloat(a, b) {
					return fmt.Errorf("vertex %d: varying %d[%d] = %v, the tree walker's is %v", j, i, k, b, a)
				}
			}
		}
	}
	return r.sameBuffers(after)
}

// fragments compares a compiled fragment stage on eight quads, some with helper lanes, or on fragments one at a time.
func (r *softRig) fragments(st *softStage) error {
	c := r.ctx()
	c.shadeQuads = c.needsQuads()
	type result struct {
		outs  [maxSoftColorAttachments][4]float32
		depth float32
		gone  bool
	}
	var coords [softLanes][4]float32
	varyings := make([][]softVarying, softLanes)
	for l := range coords {
		q := l / 4
		coords[l] = [4]float32{float32(2*q+l&1) + 0.5, float32(l>>1&1) + 0.5, r.rng.Float32(), 1}
		for _, t := range r.p.Varyings {
			varyings[l] = append(varyings[l], r.varying(t))
		}
	}
	front := func(l int) bool { return l/4%2 == 0 }
	before := r.snapshot()
	var want [softLanes]result
	load := func(dst []irVal, l int) {
		for i, t := range r.p.Varyings {
			dst[i] = unpackVarying(&varyings[l][i], t)
		}
	}
	if c.shadeQuads {
		q := c.readyQuad()
		for at := 0; at < softLanes; at += 4 {
			for i := range q.lanes {
				lane := &q.lanes[i]
				load(lane.ctx.interpVaryings, at+i)
				lane.fragCoord, lane.frontFacing = coords[at+i], front(at)
			}
			q.shade()
			for i := range q.lanes {
				want[at+i] = result{q.lanes[i].outs, q.lanes[i].depth, q.lanes[i].discarded}
			}
		}
		c.stopQuad()
	} else {
		for l := range want {
			load(c.interpVaryings, l)
			w := &want[l]
			w.outs, w.depth, w.gone = c.runFragment(coords[l], c.interpVaryings, front(l))
		}
	}
	after := r.restore(before)
	c.fragStage, c.frag = st, &fragBatch{}
	b := c.readyBatch()
	var got [softLanes]result
	w := softWeights{persp: [3]float32{1, 0, 0}, linear: [3]float32{1, 0, 0}}
	for l := 0; l < softLanes; l += b.size {
		for k := range b.size {
			b.load(k, coords[l+k], front(l+k), &w, varyings[l+k], varyings[l+k], varyings[l+k], varyings[l+k])
			// A weight of 1 leaves a number as it is, but not -0 or what is not finite.
			for i := range st.inputs {
				if in := &st.inputs[i]; in.src >= softFragVarying && in.file == 'f' {
					b.exec.f[int(in.reg)+k] = varyings[l+k][(in.src-softFragVarying)/4][(in.src-softFragVarying)%4]
				}
			}
		}
		b.exec.run(st.code, b.size)
		for k := range b.size {
			g := &got[l+k]
			g.depth = coords[l+k][2]
			if g.gone = b.exec.gone>>uint(k)&1 != 0; !g.gone {
				g.outs = c.fragmentColors(k, &g.depth)
			}
		}
	}
	c.releaseStages()
	for l := range want {
		if want[l].gone != got[l].gone {
			return fmt.Errorf("fragment %d: discarded is %v, the tree walker's %v", l, got[l].gone, want[l].gone)
		}
		if want[l].gone {
			continue
		}
		if !sameSoftFloat(want[l].depth, got[l].depth) {
			return fmt.Errorf("fragment %d: depth is %v, the tree walker's %v", l, got[l].depth, want[l].depth)
		}
		for i := range want[l].outs {
			for k := range 4 {
				if a, b := want[l].outs[i][k], got[l].outs[i][k]; !sameSoftFloat(a, b) {
					return fmt.Errorf("fragment %d: color %d[%d] = %v, the tree walker's is %v", l, i, k, b, a)
				}
			}
		}
	}
	return r.sameBuffers(after)
}

// invocations compares a compiled compute stage on two workgroups, whose invocations run one after another.
func (r *softRig) invocations(st *softStage) error {
	c := r.ctx()
	block := r.p.ComputeFunc.Block
	ws := r.p.ComputeFunc.WorkgroupSize
	each := func(fn func(vm *irVM)) {
		for g := range uint32(2) {
			c.workgroupBufs = nil
			for _, t := range r.p.Workgroups {
				c.workgroupBufs = append(c.workgroupBufs, &softBuffer{data: make([]byte, max(t.StorageSizeBytes(), 4))})
			}
			for i := range max(ws[0], 1) * max(ws[1], 1) * max(ws[2], 1) {
				x, y, z := i%max(ws[0], 1), i/max(ws[0], 1)%max(ws[1], 1), i/max(ws[0], 1)/max(ws[1], 1)
				fn(&irVM{ctx: c, localID: [3]uint32{x, y, z}, globalID: [3]uint32{g*ws[0] + x, y, z}, workgroupID: [3]uint32{g, 0, 0}, numWorkgroups: [3]uint32{2, 1, 1}, localIdx: i})
			}
		}
	}
	before := r.snapshot()
	each(func(vm *irVM) {
		vm.locals, vm.privates = make([]irVal, len(block.LocalVars)), initPrivates(r.p)
		vm.initLocals(block, 0, -1)
		vm.execBlock(block)
	})
	after := r.restore(before)
	e := st.acquire()
	each(func(vm *irVM) {
		e.bind(c)
		e.runInvocation(vm)
	})
	e.release()
	return r.sameBuffers(after)
}

// softContents are the buffers and storage textures of a rig.
type softContents struct {
	buffers  map[GPUID][]byte
	textures map[GPUID][]float32
}

func (r *softRig) snapshot() softContents {
	s := softContents{map[GPUID][]byte{}, map[GPUID][]float32{}}
	for id, b := range r.dev.buffers {
		s.buffers[id] = slices.Clone(b.data)
	}
	for id, t := range r.dev.textures {
		s.textures[id] = slices.Clone(t.color)
	}
	return s
}

// restore gives the buffers back what s holds and returns what they held.
func (r *softRig) restore(s softContents) softContents {
	was := r.snapshot()
	for id, b := range r.dev.buffers {
		copy(b.data, s.buffers[id])
	}
	for id, t := range r.dev.textures {
		copy(t.color, s.textures[id])
	}
	return was
}

func (r *softRig) sameBuffers(want softContents) error {
	for id, b := range r.dev.buffers {
		for i := 0; i+4 <= len(b.data); i += 4 {
			x, y := binary.LittleEndian.Uint32(want.buffers[id][i:]), binary.LittleEndian.Uint32(b.data[i:])
			if x != y && !sameSoftFloat(math.Float32frombits(x), math.Float32frombits(y)) {
				return fmt.Errorf("buffer %d: %#x at %d, the tree walker wrote %#x", id, y, i, x)
			}
		}
	}
	for id, t := range r.dev.textures {
		for i, v := range t.color {
			if !sameSoftFloat(want.textures[id][i], v) {
				return fmt.Errorf("texture %d: %v at %d, the tree walker wrote %v", id, v, i, want.textures[id][i])
			}
		}
	}
	return nil
}

// compareSoftStages compiles p's stages and compares each with the tree walker on random inputs. It returns why stages were left to the tree walker.
func compareSoftStages(t *testing.T, name string, p *shaderir.Program, seeds int) (refused []string) {
	t.Helper()
	for kind, block := range map[softStageKind]*shaderir.Block{softVertex: p.VertexFunc.Block, softFragment: p.FragmentFunc.Block, softCompute: p.ComputeFunc.Block} {
		if block == nil {
			continue
		}
		st, why := compileSoftStage(p, newSoftProgram(p), kind)
		if st == nil {
			refused = append(refused, why)
			continue
		}
		for seed := range seeds {
			r := newSoftRig(t, p, uint64(seed))
			run := r.vertices
			switch kind {
			case softFragment:
				run = r.fragments
			case softCompute:
				run = r.invocations
			}
			if err := run(st); err != nil {
				t.Errorf("%s: stage %d, seed %d: %v", name, kind, seed, err)
				break
			}
		}
	}
	return refused
}

// softShaderSources returns the WGSL of the repository: its .wgsl files and the strings of its Go files that hold an entry point, by where they are.
func softShaderSources(t *testing.T) map[string]string {
	t.Helper()
	root := filepath.Join("..", "..")
	out := map[string]string{}
	for _, dir := range []string{"gpu", "internal", "examples", "nsgotest", "testdata"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			switch filepath.Ext(path) {
			case ".wgsl":
				b, err := os.ReadFile(path)
				out[filepath.ToSlash(path)] = string(b)
				return err
			case ".go":
				b, err := os.ReadFile(path)
				if err != nil || !strings.Contains(string(b), "fn ") {
					return err
				}
				set := token.NewFileSet()
				f, err := parser.ParseFile(set, path, b, 0)
				if err != nil {
					// A file of testdata may be broken on purpose.
					return nil
				}
				ast.Inspect(f, func(n ast.Node) bool {
					if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if s, err := strconv.Unquote(lit.Value); err == nil && (strings.Contains(s, "@fragment") || strings.Contains(s, "@vertex") || strings.Contains(s, "@compute")) {
							out[fmt.Sprintf("%s:%d", filepath.ToSlash(path), set.Position(lit.Pos()).Line)] = s
						}
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// softEntries returns the program of each of p's entry points.
func softEntries(t *testing.T, p *wgsl.PipelineProgram) []*shaderir.Program {
	t.Helper()
	if p.SelectEntries == nil {
		return []*shaderir.Program{p.IR}
	}
	var out []*shaderir.Program
	add := func(vertex, fragment, compute string) {
		ir, err := p.SelectEntries(vertex, fragment, compute)
		// The text of a template has no numbers where it needs them.
		if err == nil && unsupportedSoftBuiltin(ir) == "" {
			out = append(out, ir)
		}
	}
	for _, e := range p.VertexEntries {
		add(e, "", "")
	}
	for _, e := range p.FragmentEntries {
		add("", e, "")
	}
	for _, e := range p.ComputeEntries {
		add("", "", e)
	}
	return out
}

// TestCompiledShadersMatchTreeWalker runs the repository's shaders both ways on random inputs: compiled code computes the same bits as the tree walker, and covers every shader without ray queries, arithmetic on integers loaded from a storage texture, a loop step past 32 bits or a fragment stage that both takes derivatives and writes storage.
func TestCompiledShadersMatchTreeWalker(t *testing.T) {
	left := []string{"storage written by helper invocations", "vec4 where uint is due", "a loop in steps of -4294967295"}
	compared := 0
	for name, src := range softShaderSources(t) {
		p, err := wgsl.CompilePipeline(src)
		if err != nil || unsupportedSoftBuiltin(p.IR) != "" {
			// Many are there to fail, or are parts of a shader.
			continue
		}
		compared++
		for _, ir := range softEntries(t, p) {
			for _, why := range compareSoftStages(t, name, ir, 6) {
				if !strings.Contains(src, "ray_query") && !slices.Contains(left, why) {
					t.Errorf("%s: left to the tree walker: %s", name, why)
				}
			}
		}
	}
	t.Logf("compared %d shaders", compared)
	if compared < 100 {
		t.Errorf("found only %d shaders", compared)
	}
}
