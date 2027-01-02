package driver

import (
	"encoding/binary"
	"math"
	"math/bits"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// softFrame is a branch, loop or inlined function being run: the lanes that wait for its next part, and those that wait for its end.
type softFrame struct {
	next, done uint64
	passes     int
}

// softExec runs a softStage for up to its lanes invocations at once. It belongs to one goroutine at a time and is reused, through the stage's pool, so running a shader allocates nothing.
type softExec struct {
	p *softStage
	// f and u hold the registers, p.lanes consecutive elements to each.
	f []float32
	u []uint32
	// mask holds the lanes that run, and lo and hi bound them. holes reports that some between them do not. An instruction whose result only running lanes read computes the others between lo and hi too.
	mask   uint64
	lo, hi int
	holes  bool
	// gone holds the lanes that were discarded.
	gone   uint64
	frames []softFrame

	// What the draw or dispatch bound, by the program's buffer slots and pairs.
	bufs  [][]byte
	pairs []softTexBound
	ctx   *softDrawCtx
	// quads reports that lanes come in 2x2 quads, whose neighbours derivatives compare.
	quads bool
	bound bool
}

// softTexBound is the texture and sampler bound for a softTexPair.
type softTexBound struct {
	tex     *softTexture
	desc    GPUSamplerDesc
	sampler bool
	// needLOD reports that an implicit level of detail matters: the texture has mipmaps, or the sampler filters minified and magnified texels differently.
	needLOD        bool
	minLOD, maxLOD float32
}

// acquire returns an exec of p, ready to be bound to a draw.
func (p *softStage) acquire() *softExec {
	if e, ok := p.pool.Get().(*softExec); ok {
		return e
	}
	e := &softExec{
		p:      p,
		f:      make([]float32, p.floats*p.lanes),
		u:      make([]uint32, p.uints*p.lanes),
		frames: make([]softFrame, p.frames+1),
		bufs:   make([][]byte, len(p.bufs)),
		pairs:  make([]softTexBound, len(p.pairs)),
	}
	for _, k := range p.consts {
		if k.file == 'f' {
			fillFloat32(e.f[k.reg:][:p.lanes], math.Float32frombits(k.bits))
		} else {
			r := e.u[k.reg:][:p.lanes]
			for l := range r {
				r[l] = k.bits
			}
		}
	}
	return e
}

// release drops what the exec refers to and gives it back to its stage.
func (e *softExec) release() {
	clear(e.bufs)
	clear(e.pairs)
	e.ctx, e.bound = nil, false
	e.p.pool.Put(e)
}

// bind looks up the buffers, textures and samplers that c binds and computes what is the same for every invocation.
func (e *softExec) bind(c *softDrawCtx) {
	p := e.p
	e.ctx, e.bound = c, true
	for i, b := range p.bufs {
		e.bufs[i] = nil
		if b.workgroup {
			if b.binding < len(c.workgroupBufs) {
				e.bufs[i] = c.workgroupBufs[b.binding].data
			}
			continue
		}
		e.bufs[i] = c.boundBytes(b.binding)
	}
	vm := irVM{ctx: c}
	for i, t := range p.pairs {
		b := &e.pairs[i]
		*b = softTexBound{tex: vm.lookupTexture(int(t.tex))}
		if t.samp >= 0 {
			if s := vm.lookupSampler(int(t.samp)); s != nil {
				b.desc = s.desc
			}
		}
		if b.tex != nil {
			b.needLOD = softNeedsLOD(b.tex, &b.desc)
			if b.tex.desc.Dimension == GPUDimCube {
				// Cube faces never repeat: sampling clamps at the face edge.
				b.desc.AddressU, b.desc.AddressV = GPUAddressClampToEdge, GPUAddressClampToEdge
			}
		}
		b.minLOD, b.maxLOD = max(b.desc.MinLOD, 0), b.desc.MaxLOD
		if b.maxLOD <= 0 {
			b.maxLOD = 32
		}
	}
	if len(p.uniform) > 0 {
		e.run(p.uniform, 1)
		for _, s := range p.splats {
			if s.file == 'f' {
				r := e.f[s.reg:][:p.lanes]
				fillFloat32(r, r[0])
			} else {
				r := e.u[s.reg:][:p.lanes]
				for l := range r {
					r[l] = r[0]
				}
			}
		}
	}
}

// boundBytes returns the bytes of the buffer binding idx is bound to, from its offset on and, for a storage buffer, to its size, or nil when nothing is.
func (c *softDrawCtx) boundBytes(idx int) []byte {
	b := c.prog.Bindings[idx]
	bound := c.bindGroups[b.Group]
	if bound.bg == nil {
		return nil
	}
	entry, ok := bound.bg.entries[b.Binding]
	if !ok {
		return nil
	}
	buf := c.dev.buffers[entry.Buffer]
	if buf == nil {
		return nil
	}
	start, end := entry.Offset, uint64(len(buf.data))
	if bound.dynamicOffsets != nil {
		start += bound.dynamicOffsets[b.Binding]
	}
	if b.Kind != shaderir.BindingUniformBuffer && entry.Size > 0 {
		end = min(end, start+entry.Size)
	}
	if start >= end {
		return nil
	}
	return buf.data[start:end:end]
}

func laneMask(n int) uint64 { return 1<<uint(n) - 1 }

// setMask has only the lanes of m, which is not empty, run.
func (e *softExec) setMask(m uint64) {
	e.mask = m
	e.lo, e.hi = bits.TrailingZeros64(m), bits.Len64(m)
	e.holes = m>>uint(e.lo) != laneMask(e.hi-e.lo)
}

// skips reports whether lane l does not run, for an instruction that costs enough to look.
func (e *softExec) skips(l int) bool { return e.holes && e.mask>>uint(l)&1 == 0 }

func bit32(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// map1 computes a function of package math over lanes lo to hi.
func (e *softExec) map1(d, a []float32, fn func(float64) float64) {
	for l := range d {
		if !e.skips(e.lo + l) {
			d[l] = float32(fn(float64(a[l])))
		}
	}
}

// run runs code for lanes 0 to n. Code whose lanes all end early stops there, with the lanes that were discarded in gone.
func (e *softExec) run(code []softIns, n int) {
	e.gone = 0
	e.setMask(laneMask(n))
	f, u := e.f, e.u
	for pc := 0; pc < len(code); pc++ {
		i := &code[pc]
		lo := e.lo
		n := e.hi - lo
		switch i.op {
		case opAddF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] + b[l]
			}
		case opSubF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] - b[l]
			}
		case opMulF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] * b[l]
			}
		case opDivF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] / b[l]
			}
		case opNegF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = -a[l]
			}
		case opMinF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = min(a[l], b[l])
			}
		case opMaxF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = max(a[l], b[l])
			}
		case opClampF:
			d, a, b, c := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n], f[int(i.c)+lo:][:n]
			for l := range d {
				d[l] = min(max(a[l], b[l]), c[l])
			}
		case opMixF:
			d, a, b, c := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n], f[int(i.c)+lo:][:n]
			for l := range d {
				d[l] = lerp2(a[l], b[l], c[l])
			}
		case opSmoothF:
			d, a, b, c := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n], f[int(i.c)+lo:][:n]
			for l := range d {
				e0 := b[l]
				t := clamp01((a[l] - e0) / (c[l] - e0))
				d[l] = t * t * (3 - 2*t)
			}
		case opStepF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				v := float32(1)
				if b[l] < a[l] {
					v = 0
				}
				d[l] = v
			}
		case opModF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				x, y := a[l], b[l]
				d[l] = x - y*float32(math.Floor(float64(x/y)))
			}
		case opMaddF:
			d, a, b, c := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n], f[int(i.c)+lo:][:n]
			for l := range d {
				d[l] = c[l] + a[l]*b[l]
			}
		case opDot2F:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			c, g := f[int(i.c)+lo:][:n], f[int(i.e)+lo:][:n]
			for l := range d {
				sum := float32(0) + a[l]*b[l]
				sum += c[l] * g[l]
				d[l] = sum
			}
		case opDot3F:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			c, g := f[int(i.c)+lo:][:n], f[int(i.e)+lo:][:n]
			h, k := f[int(i.x)+lo:][:n], f[int(i.y)+lo:][:n]
			for l := range d {
				sum := float32(0) + a[l]*b[l]
				sum += c[l] * g[l]
				sum += h[l] * k[l]
				d[l] = sum
			}
		case opCrossF:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			c, g := f[int(i.c)+lo:][:n], f[int(i.e)+lo:][:n]
			for l := range d {
				d[l] = a[l]*b[l] - c[l]*g[l]
			}
		case opReflectF:
			d, a, b, c := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n], f[int(i.c)+lo:][:n]
			for l := range d {
				d[l] = a[l] - 2*b[l]*c[l]
			}
		case opInvLenF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				inv := float32(0)
				if sum := a[l]; sum > 1e-12 {
					inv = float32(1.0 / math.Sqrt(float64(sum)))
				}
				d[l] = inv
			}
		case opRefractK:
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				eta, dot := a[l], b[l]
				d[l] = 1 - eta*eta*(1-dot*dot)
			}
		case opRefractS:
			d, a, b, c := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n], f[int(i.c)+lo:][:n]
			for l := range d {
				d[l] = a[l]*b[l] + float32(math.Sqrt(float64(c[l])))
			}
		case opAbsF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(math.Abs(float64(a[l])))
			}
		case opFloorF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(math.Floor(float64(a[l])))
			}
		case opCeilF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(math.Ceil(float64(a[l])))
			}
		case opFractF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				x := a[l]
				d[l] = x - float32(math.Floor(float64(x)))
			}
		case opTruncF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(math.Trunc(float64(a[l])))
			}
		case opRoundF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(math.RoundToEven(float64(a[l])))
			}
		case opSignF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = signF32(a[l])
			}
		case opSqrtF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(math.Sqrt(float64(a[l])))
			}
		case opInvSqrtF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(1.0 / math.Sqrt(float64(a[l])))
			}
		case opSinF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Sin)
		case opCosF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Cos)
		case opTanF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Tan)
		case opAsinF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Asin)
		case opAcosF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Acos)
		case opAtanF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Atan)
		case opExpF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Exp)
		case opExp2F:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Exp2)
		case opLogF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Log)
		case opLog2F:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Log2)
		case opSinhF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Sinh)
		case opCoshF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Cosh)
		case opTanhF:
			e.map1(f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], math.Tanh)
		case opAtan2F, opPowF:
			fn := math.Pow
			if i.op == opAtan2F {
				fn = math.Atan2
			}
			d, a, b := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				if !e.skips(lo + l) {
					d[l] = float32(fn(float64(a[l]), float64(b[l])))
				}
			}
		case opDet:
			list := e.p.lists[i.x]
			for l := lo; l < lo+n; l++ {
				var m [16]float32
				for k, r := range list {
					m[k] = f[int(r)+l]
				}
				if len(list) == 9 {
					f[int(i.d)+l] = determinant3(m[:])
				} else {
					f[int(i.d)+l] = determinant4(m[:])
				}
			}
		case opAddU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] + b[l]
			}
		case opSubU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] - b[l]
			}
		case opMulU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] * b[l]
			}
		case opDivI:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = uint32(softDivI(int32(a[l]), int32(b[l])))
			}
		case opDivU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = softDivU(a[l], b[l])
			}
		case opModI:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = uint32(softModI(int32(a[l]), int32(b[l])))
			}
		case opModU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = softModU(a[l], b[l])
			}
		case opAndU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] & b[l]
			}
		case opOrU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] | b[l]
			}
		case opXorU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] ^ b[l]
			}
		case opNotU:
			d, a := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = ^a[l]
			}
		case opShlU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] << (b[l] & 31)
			}
		case opShrI:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = uint32(int32(a[l]) >> (b[l] & 31))
			}
		case opShrU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = a[l] >> (b[l] & 31)
			}
		case opNegI:
			d, a := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = -a[l]
			}
		case opAbsI:
			d, a := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = uint32(absI32(int32(a[l])))
			}
		case opSignI:
			d, a := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = uint32(signI32(int32(a[l])))
			}
		case opMinI:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = uint32(min(int32(a[l]), int32(b[l])))
			}
		case opMinU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = min(a[l], b[l])
			}
		case opMaxI:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = uint32(max(int32(a[l]), int32(b[l])))
			}
		case opMaxU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = max(a[l], b[l])
			}
		case opFToI:
			d, a := u[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = uint32(int32(a[l]))
			}
		case opFToU:
			d, a := u[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = uint32(a[l])
			}
		case opIToF:
			d, a := f[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(int32(a[l]))
			}
		case opUToF:
			d, a := f[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = float32(a[l])
			}
		case opFBits:
			d, a := u[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = math.Float32bits(a[l])
			}
		case opUBits:
			d, a := f[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = math.Float32frombits(a[l])
			}
		case opLtF:
			d, a, b := u[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(a[l] < b[l])
			}
		case opLeF:
			d, a, b := u[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(a[l] <= b[l])
			}
		case opEqF:
			d, a, b := u[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(a[l] == b[l])
			}
		case opNeF:
			d, a, b := u[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(a[l] != b[l])
			}
		case opLtI:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(int32(a[l]) < int32(b[l]))
			}
		case opLeI:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(int32(a[l]) <= int32(b[l]))
			}
		case opLtU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(a[l] < b[l])
			}
		case opLeU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(a[l] <= b[l])
			}
		case opEqU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(a[l] == b[l])
			}
		case opNeU:
			d, a, b := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n]
			for l := range d {
				d[l] = bit32(a[l] != b[l])
			}
		case opNot:
			d, a := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = a[l] ^ 1
			}
		case opSelF:
			d, a, b, c := f[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], f[int(i.b)+lo:][:n], f[int(i.c)+lo:][:n]
			for l := range d {
				v := c[l]
				if a[l] != 0 {
					v = b[l]
				}
				d[l] = v
			}
		case opSelU:
			d, a, b, c := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n], u[int(i.b)+lo:][:n], u[int(i.c)+lo:][:n]
			for l := range d {
				v := c[l]
				if a[l] != 0 {
					v = b[l]
				}
				d[l] = v
			}
		case opPickF:
			list := e.p.lists[i.x]
			for l := lo; l < lo+n; l++ {
				var v float32
				if k := u[int(i.a)+l]; k < uint32(len(list)) {
					v = f[int(list[k])+l]
				}
				f[int(i.d)+l] = v
			}
		case opPickU:
			list := e.p.lists[i.x]
			for l := lo; l < lo+n; l++ {
				var v uint32
				if k := u[int(i.a)+l]; k < uint32(len(list)) {
					v = u[int(list[k])+l]
				}
				u[int(i.d)+l] = v
			}
		case opMovF:
			d, a := f[int(i.d)+lo:][:n], f[int(i.a)+lo:][:n]
			if !e.holes {
				copy(d, a)
			} else {
				m := e.mask >> uint(lo)
				for l := range d {
					if m>>uint(l)&1 != 0 {
						d[l] = a[l]
					}
				}
			}
		case opMovU:
			d, a := u[int(i.d)+lo:][:n], u[int(i.a)+lo:][:n]
			if !e.holes {
				copy(d, a)
			} else {
				m := e.mask >> uint(lo)
				for l := range d {
					if m>>uint(l)&1 != 0 {
						d[l] = a[l]
					}
				}
			}
		case opAddr:
			e.address(i)
		case opLoadF:
			buf := e.bufs[i.x]
			d := f[int(i.d)+lo:][:n]
			if i.a < 0 {
				fillFloat32(d, math.Float32frombits(loadSoft32(buf, uint64(i.y))))
				continue
			}
			a := u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = math.Float32frombits(loadSoft32(buf, uint64(a[l])+uint64(i.y)))
			}
		case opLoadU:
			buf := e.bufs[i.x]
			d := u[int(i.d)+lo:][:n]
			if i.a < 0 {
				v := loadSoft32(buf, uint64(i.y))
				for l := range d {
					d[l] = v
				}
				continue
			}
			a := u[int(i.a)+lo:][:n]
			for l := range d {
				d[l] = loadSoft32(buf, uint64(a[l])+uint64(i.y))
			}
		case opStoreF, opStoreU:
			e.store(i)
		case opArrayLen:
			cnt := uint32(0)
			if size := len(e.bufs[i.x]) - int(i.y); size > 0 {
				cnt = uint32(size / int(i.e))
			}
			d := u[int(i.d)+lo:][:n]
			for l := range d {
				d[l] = cnt
			}
		case opAtomic:
			e.atomic(i)
		case opBarrier:
			if e.ctx.wgBarrier != nil {
				e.ctx.wgBarrier.wait()
			}
		case opSample:
			t := &e.p.texs[i.x]
			e.sample(t, &e.pairs[t.pair])
		case opTexLoad:
			t := &e.p.texs[i.x]
			e.texLoad(t, &e.pairs[t.pair])
		case opTexSize:
			t := &e.p.texs[i.x]
			e.texSize(t, &e.pairs[t.pair])
		case opTexStore:
			t := &e.p.texs[i.x]
			e.texStore(t, &e.pairs[t.pair])
		case opDeriv:
			e.derive(i)

		case opIf:
			var m uint64
			a := u[int(i.a)+lo:][:n]
			for l := range a {
				m |= uint64(a[l]) << uint(l)
			}
			m = m << uint(lo) & e.mask
			rest := e.mask &^ m
			fr := &e.frames[i.y]
			fr.next, fr.done = rest, 0
			switch {
			case m == 0:
				// The lanes go on with the else branch, if there is one, all at once.
				fr.next = 0
				pc = int(i.x) - 1
			case rest != 0:
				e.setMask(m)
			}
		case opElse:
			fr := &e.frames[i.y]
			fr.done |= e.mask
			if fr.next == 0 {
				e.mask = 0
				pc = int(i.x) - 1
			} else {
				e.setMask(fr.next)
				fr.next = 0
			}
		case opEndIf:
			fr := &e.frames[i.y]
			m := e.mask | fr.done | fr.next
			if m == 0 {
				e.mask = 0
				pc = int(i.x) - 1
			} else if m != e.mask {
				e.setMask(m)
			}
		case opLoop:
			e.frames[i.y] = softFrame{}
		case opLoopTest:
			if e.loopTest(i) {
				pc = int(i.x) - 1
			}
		case opLoopCount:
			v := uint32(int64(i.a) + int64(i.b)*int64(e.frames[i.y].passes))
			d := u[int(i.d)+lo:][:n]
			for l := range d {
				d[l] = v
			}
		case opLoopEnd:
			fr := &e.frames[i.y]
			m := e.mask | fr.next
			fr.next = 0
			fr.passes++
			if m != 0 && fr.passes < int(i.c) {
				if m != e.mask {
					e.setMask(m)
				}
				pc = int(i.x) - 1
				continue
			}
			m |= fr.done
			if m == 0 {
				e.mask = 0
				pc = int(i.b) - 1
			} else {
				e.setMask(m)
			}
		case opBreak, opReturn:
			e.frames[i.y].done |= e.mask
			e.mask = 0
			pc = int(i.x) - 1
		case opContinue:
			e.frames[i.y].next |= e.mask
			e.mask = 0
			pc = int(i.x) - 1
		case opFunc:
			e.frames[i.y] = softFrame{}
		case opFuncEnd:
			m := e.mask | e.frames[i.y].done
			if m == 0 {
				pc = int(i.x) - 1
			} else if m != e.mask {
				e.setMask(m)
			}
		case opDiscard:
			e.gone |= e.mask
			e.mask = 0
			pc = int(i.x) - 1
		}
	}
}

func signF32(x float32) float32 {
	switch {
	case x > 0:
		return 1
	case x < 0:
		return -1
	}
	return 0
}

func signI32(x int32) int32 {
	switch {
	case x > 0:
		return 1
	case x < 0:
		return -1
	}
	return 0
}

func absI32(x int32) int32 {
	if x < 0 {
		return -x
	}
	return x
}

// softDivI is WGSL's signed division, which yields the dividend for a division by 0 and for MinInt32 / -1.
func softDivI(x, y int32) int32 {
	if y == 0 || (x == math.MinInt32 && y == -1) {
		return x
	}
	return x / y
}

// softModI is WGSL's signed remainder, which yields 0 for a remainder by 0 and for MinInt32 % -1.
func softModI(x, y int32) int32 {
	if y == 0 || (x == math.MinInt32 && y == -1) {
		return 0
	}
	return x % y
}

func softDivU(x, y uint32) uint32 {
	if y == 0 {
		return x
	}
	return x / y
}

func softModU(x, y uint32) uint32 {
	if y == 0 {
		return 0
	}
	return x % y
}

// loadSoft32 reads the 4 bytes of buf at off, or 0 where they are not all in it.
func loadSoft32(buf []byte, off uint64) uint32 {
	if off+4 > uint64(len(buf)) {
		return 0
	}
	return binary.LittleEndian.Uint32(buf[off:])
}

func (e *softExec) address(i *softIns) {
	s := &e.p.addrs[i.x]
	for l := e.lo; l < e.hi; l++ {
		idx := int64(e.u[int(i.a)+l])
		if s.signed {
			idx = int64(int32(idx))
		}
		base := int64(0)
		if i.b >= 0 {
			base = int64(e.u[int(i.b)+l])
		}
		at := base + idx*s.stride
		if base == softBadAddr || idx < 0 || s.limit > 0 && idx >= s.limit || at >= softBadAddr {
			at = softBadAddr
		}
		e.u[int(i.d)+l] = uint32(at)
	}
}

func (e *softExec) store(i *softIns) {
	buf := e.bufs[i.x]
	for l := e.lo; l < e.hi; l++ {
		if e.skips(l) {
			continue
		}
		off := uint64(i.y)
		if i.a >= 0 {
			off += uint64(e.u[int(i.a)+l])
		}
		if off+4 > uint64(len(buf)) {
			continue
		}
		v := uint32(0)
		if i.op == opStoreF {
			v = math.Float32bits(e.f[int(i.b)+l])
		} else {
			v = e.u[int(i.b)+l]
		}
		binary.LittleEndian.PutUint32(buf[off:], v)
	}
}

func (e *softExec) atomic(i *softIns) {
	at := &e.p.atomics[i.c]
	buf := e.bufs[i.x]
	for l := e.lo; l < e.hi; l++ {
		if e.skips(l) {
			continue
		}
		off := uint64(i.y)
		if i.a >= 0 {
			off += uint64(e.u[int(i.a)+l])
		}
		var val, val2, old uint32
		if at.val >= 0 {
			val = e.u[int(at.val)+l]
		}
		if at.val2 >= 0 {
			val2 = e.u[int(at.val2)+l]
		}
		changed := false
		if off+4 <= uint64(len(buf)) {
			if mu := e.ctx.atomicMu; mu != nil {
				mu.Lock()
			}
			old, changed = softAtomicOp(at.fn, at.signed, buf[off:off+4], val, val2)
			if mu := e.ctx.atomicMu; mu != nil {
				mu.Unlock()
			}
		}
		if i.d >= 0 {
			e.u[int(i.d)+l] = old
		}
		if at.changed >= 0 {
			e.u[int(at.changed)+l] = bit32(changed)
		}
	}
}

// loopTest starts a pass of a counting loop whose bounds the program computed: the lanes past their end leave, and the others get their counter. It reports whether none is left.
func (e *softExec) loopTest(i *softIns) bool {
	t := &e.p.tests[i.c]
	fr := &e.frames[i.y]
	left := e.mask
	for l := e.lo; l < e.hi; l++ {
		if e.skips(l) {
			continue
		}
		from, to := int64(e.u[int(i.a)+l]), int64(e.u[int(i.b)+l])
		if t.signed {
			from, to = int64(int32(from)), int64(int32(to))
		}
		cur := from + t.step*int64(fr.passes)
		if softLoopGoesOn(t.op, cur, to) {
			if i.d >= 0 {
				e.u[int(i.d)+l] = uint32(cur)
			}
		} else {
			left &^= 1 << uint(l)
		}
	}
	fr.done |= e.mask &^ left
	if left == 0 {
		e.mask = 0
		return true
	}
	if left != e.mask {
		e.setMask(left)
	}
	return false
}

// softLoopGoesOn reports whether a counting loop runs another pass at counter cur.
func softLoopGoesOn(op shaderir.Op, cur, end int64) bool {
	switch op {
	case shaderir.LessThanEqualOp:
		return cur <= end
	case shaderir.GreaterThanOp:
		return cur > end
	case shaderir.GreaterThanEqualOp:
		return cur >= end
	case shaderir.NotEqualOp:
		return cur != end
	}
	return cur < end
}

// quadDiff returns register r's difference between lanes a and b of the quad at lane q when both run, else between c and d, else 0, as softQuad.diff does.
func (e *softExec) quadDiff(r, q, a, b, c, d int) float32 {
	w := e.mask >> uint(q)
	if (w>>uint(a))&(w>>uint(b))&1 == 0 {
		a, b = c, d
		if (w>>uint(a))&(w>>uint(b))&1 == 0 {
			return 0
		}
	}
	return e.f[r+q+b] - e.f[r+q+a]
}

// derive computes a screen-space derivative of register a across each quad.
func (e *softExec) derive(i *softIns) {
	d, a := int(i.d), int(i.a)
	if !e.quads {
		fillFloat32(e.f[d+e.lo:d+e.hi], 0)
		return
	}
	x, y := i.n&softDerivX != 0, i.n&softDerivY != 0
	coarse := i.n&softDerivCoarse != 0
	for q := e.lo &^ 3; q < e.hi; q += 4 {
		if e.mask>>uint(q)&15 == 0 {
			continue
		}
		var out [4]float32
		for l := range out {
			row, col := l>>1, l&1
			if coarse {
				row, col = 0, 0
			}
			var dx, dy float32
			if x {
				dx = e.quadDiff(a, q, 2*row, 2*row+1, 2*(1-row), 2*(1-row)+1)
			}
			if y {
				dy = e.quadDiff(a, q, col, col+2, 1-col, 1-col+2)
			}
			switch {
			case x && y:
				out[l] = float32(math.Abs(float64(dx))) + float32(math.Abs(float64(dy)))
			case x:
				out[l] = dx
			default:
				out[l] = dy
			}
		}
		copy(e.f[d+q:d+q+4], out[:])
	}
}

// What opDeriv differences, in its n: along x, along y or, for fwidth, both, and whether a quad's lanes all take its first row's or column's.
const (
	softDerivX = 1 << iota
	softDerivY
	softDerivCoarse
)
