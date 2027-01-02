package driver

import (
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// softStageKind is the stage a softStage runs.
type softStageKind uint8

const (
	softVertex softStageKind = iota
	softFragment
	softCompute
)

// How far lowering goes before it leaves a stage to the tree walker or a loop to run as one.
const (
	// softMaxWork is how many instructions lowering a stage may emit, counting those of loops it lowers again.
	softMaxWork = 1 << 18
	// softMaxEnv is how many scalars a stage's live variables may have.
	softMaxEnv = 1 << 13
	// softUnrollPasses and softUnrollCode are the most passes, and the most instructions, a loop is unrolled into.
	softUnrollPasses = 64
	softUnrollCode   = 3000
	// softMaxDynStore is the largest array an assignment to an element only known when the shader runs chooses from.
	softMaxDynStore = 64
	// softMaxCalls is how deep calls nest.
	softMaxCalls = 64
	// softBranchCost and softUniformBranchCost are the most that both sides of an if may cost to be computed for every lane instead of branching, where lanes may differ and where they all take the same side.
	softBranchCost        = 16
	softUniformBranchCost = 3
)

// softRefusal is why a stage stays with the tree walker.
type softRefusal string

func refuse(format string, args ...any) { panic(softRefusal(fmt.Sprintf(format, args...))) }

// compileSoftStage lowers a stage of p, or returns nil and what in it a softStage cannot hold.
func compileSoftStage(p *shaderir.Program, sp *softProgram, kind softStageKind) (st *softStage, why string) {
	defer func() {
		if r := recover(); r != nil {
			msg, ok := r.(softRefusal)
			if !ok {
				panic(r)
			}
			st, why = nil, string(msg)
		}
	}()
	c := &softCompiler{
		p: p, sp: sp, kind: kind,
		consts: map[softConst]int32{},
		cse:    map[softIns]int32{},
		inputs: map[int32]int32{},
		addrs:  map[softAddr]int32{},
		lists:  map[string]int32{},
		live:   true,
		out:    &softStage{lanes: softLanes},
		fold:   softExec{f: make([]float32, 8), u: make([]uint32, 8)},
	}
	if kind == softCompute {
		c.out.lanes = 1
	}
	c.stage()
	c.finish()
	return c.out, ""
}

// softVReg is a register as lowering numbers them, before allocateRegs gives it a place in a file.
type softVReg struct {
	file byte
	// known reports a constant, whose bits are bits.
	known bool
	bits  uint32
	// uniform reports a value that is the same for every invocation of a draw.
	uniform bool
}

// softVal is a value with a register for each of its scalars, in the order its type nests them, matrices by column.
type softVal struct {
	t shaderir.Type
	r []int32
}

// softDyn is an index that is only known when the shader runs, into n parts of stride scalars each.
type softDyn struct {
	reg       int32
	n, stride int
}

// softRef is a place that holds a value: scalars of the environment from base on, or bytes of a buffer.
type softRef struct {
	t    shaderir.Type
	base int
	dyn  []softDyn

	mem bool
	// slot is the buffer's, addr the register of a computed offset, or -1, and off a constant one.
	slot, addr int32
	off        int64
	// bounded reports that an array's length bounds its indices, as a uniform buffer's does; a storage buffer's end does otherwise.
	bounded  bool
	writable bool
	volatile bool
	// none reports an index known to be out of range, where loads give 0 and stores do nothing.
	none bool
	// swizzle picks components of the vector.
	swizzle []int
}

// softExit is a jump out of a function or loop, with what it leaves behind.
type softExit struct {
	pad int
	// at is the jump's index in the code, or -1 where control falls out of the end.
	at     int
	depth  int
	looped int
	env    []int32
	ret    []int32
}

// softFlow is a function or loop being lowered, which jumps leave.
type softFlow struct {
	frame, label  int32
	envLen        int
	depth, looped int
	exits, nexts  []softExit
	// logMin is how much of the CSE log was written before any lane left.
	logMin int
}

// softLoopFlow is where break and continue go: an unrolled loop leaves its passes and itself as a function is left.
type softLoopFlow struct {
	brk, cont *softFlow
	unrolled  bool
}

// softScope is an inlined function's frame.
type softScope struct {
	vars  []softRef
	ret   shaderir.Type
	flow  *softFlow
	loops []softLoopFlow
}

type softLogEntry struct {
	key    softIns
	global bool
}

type softCompiler struct {
	p    *shaderir.Program
	sp   *softProgram
	kind softStageKind
	out  *softStage
	fold softExec

	regs   []softVReg
	consts map[softConst]int32
	inputs map[int32]int32
	addrs  map[softAddr]int32
	lists  map[string]int32
	// cse maps an instruction without its result to the register that holds it, where every lane that runs has it; log undoes that at the end of a branch.
	cse map[softIns]int32
	log []softLogEntry

	pre, code []softIns
	// pads are moves that go where an opNone names them, by their index plus 1, known only once what follows it is lowered.
	pads [][]softIns
	// labels hold the index in code of the instruction that each names.
	labels []int32

	// env holds the register of each scalar of each variable in scope.
	env []int32
	// spare are copies of env that nothing needs any more, for copyEnv, and leaves is room for the scalars of a type.
	spare    [][]int32
	leaves   []softLeaf
	privates []softRef
	scope    *softScope
	flows    []*softFlow
	calls    int
	// live reports whether any lane gets to what is lowered next.
	live bool
	// frame is the next free mask frame, escape the label of the merge that code without lanes left goes on at, depth how many ifs and looped how many loops surround the code.
	frame, frames int32
	escape        int32
	depth, looped int
	work          int
}

// ---- Registers and instructions ----

func (c *softCompiler) reg(file byte, uniform bool) int32 {
	c.regs = append(c.regs, softVReg{file: file, uniform: uniform})
	return int32(len(c.regs) - 1)
}

func (c *softCompiler) konst(file byte, bits uint32) int32 {
	k := softConst{file: file, bits: bits}
	r, ok := c.consts[k]
	if !ok {
		c.regs = append(c.regs, softVReg{file: file, known: true, bits: bits, uniform: true})
		r = int32(len(c.regs) - 1)
		c.consts[k] = r
	}
	return r
}

func (c *softCompiler) f32(v float32) int32 { return c.konst('f', math.Float32bits(v)) }
func (c *softCompiler) u32(v uint32) int32  { return c.konst('u', v) }

func (c *softCompiler) push(i softIns) int {
	if c.work++; c.work > softMaxWork {
		refuse("too much code")
	}
	c.code = append(c.code, i)
	return len(c.code) - 1
}

func blankIns(op softOp) softIns { return softIns{op: op, d: -1, a: -1, b: -1, c: -1, e: -1} }

// op emits a pure instruction of registers args and returns its result, which may be a constant or an earlier instruction's.
func (c *softCompiler) op(op softOp, args ...int32) int32 {
	i := blankIns(op)
	fields := [6]*int32{&i.a, &i.b, &i.c, &i.e, &i.x, &i.y}
	for k, a := range args {
		*fields[k] = a
	}
	return c.emit(i)
}

// emit adds a pure instruction, computed once a draw where its operands are the same for all lanes.
func (c *softCompiler) emit(i softIns) int32 {
	info := &softOps[i.op]
	known, uniform := len(info.src) > 0, true
	look := func(regs []int32) {
		for _, r := range regs {
			if r >= 0 {
				v := &c.regs[r]
				known = known && v.known
				uniform = uniform && v.uniform
			}
		}
	}
	// What uses would give, without moving i to the heap.
	switch fields := [6]int32{i.a, i.b, i.c, i.e, i.x, i.y}; i.op {
	case opPickF, opPickU, opDet:
		look(fields[:1])
		look(c.out.lists[i.x])
	default:
		look(fields[:len(info.src)])
	}
	switch i.op {
	case opSelF, opSelU:
		if i.b == i.c {
			return i.b
		}
		if v := c.regs[i.a]; v.known {
			if v.bits != 0 {
				return i.b
			}
			return i.c
		}
	case opAddU, opSubU:
		if v := c.regs[i.b]; v.known && v.bits == 0 {
			return i.a
		}
	case opMulU:
		if v := c.regs[i.b]; v.known && v.bits == 1 {
			return i.a
		}
	case opLoadF, opLoadU:
		if i.n != 0 {
			// What the buffer holds may change between two loads.
			i.d = c.reg(info.dst, false)
			c.push(i)
			return i.d
		}
		known = false
	case opAddr, opPickF, opPickU, opDet, opArrayLen:
		known = false
	}
	if known {
		return c.constant(i)
	}
	if r, ok := c.cse[i]; ok {
		return r
	}
	r := c.reg(info.dst, uniform)
	c.cse[i] = r
	c.log = append(c.log, softLogEntry{key: i, global: uniform})
	i.d = r
	if uniform {
		if c.work++; c.work > softMaxWork {
			refuse("too much code")
		}
		c.pre = append(c.pre, i)
	} else {
		c.push(i)
	}
	return r
}

// constant runs an instruction whose operands are constants, with the code that would run it later.
func (c *softCompiler) constant(i softIns) int32 {
	k := int32(1)
	c.uses(&i, func(r *int32) {
		v := c.regs[*r]
		c.fold.f[k], c.fold.u[k] = math.Float32frombits(v.bits), v.bits
		*r = k
		k++
	})
	i.d = 0
	c.fold.run([]softIns{i}, 1)
	if softOps[i.op].dst == 'f' {
		return c.f32(c.fold.f[0])
	}
	return c.u32(c.fold.u[0])
}

// uses calls fn with each register i reads.
func (c *softCompiler) uses(i *softIns, fn func(*int32)) {
	some := func(rs ...*int32) {
		for _, r := range rs {
			if *r >= 0 {
				fn(r)
			}
		}
	}
	switch i.op {
	case opPickF, opPickU, opDet:
		some(&i.a)
		for _, r := range c.out.lists[i.x] {
			fn(&r)
		}
	case opSample, opTexLoad, opTexSize, opTexStore:
		t := &c.out.texs[i.x]
		some(&t.coord[0], &t.coord[1], &t.coord[2], &t.args[0], &t.args[1], &t.args[2])
		some(&t.ddx[0], &t.ddx[1], &t.ddx[2], &t.ddy[0], &t.ddy[1], &t.ddy[2], &t.off[0], &t.off[1], &t.off[2])
		some(&t.val[0], &t.val[1], &t.val[2], &t.val[3])
	case opAtomic:
		t := &c.out.atomics[i.c]
		some(&i.a, &t.val, &t.val2)
	default:
		fields := [6]*int32{&i.a, &i.b, &i.c, &i.e, &i.x, &i.y}
		some(fields[:len(softOps[i.op].src)]...)
	}
}

// defs calls fn with each register i writes.
func (c *softCompiler) defs(i *softIns, fn func(*int32)) {
	switch i.op {
	case opSample, opTexLoad, opTexSize:
		for k := range c.out.texs[i.x].out {
			if r := &c.out.texs[i.x].out[k]; *r >= 0 {
				fn(r)
			}
		}
	case opAtomic:
		if r := &c.out.atomics[i.c].changed; *r >= 0 {
			fn(r)
		}
	}
	if i.d >= 0 {
		fn(&i.d)
	}
}

// undo forgets what was computed since the log had n entries, except what is computed for every lane before the code runs.
func (c *softCompiler) undo(n int) {
	if n < len(c.log) {
		kept := c.log[:n]
		for _, e := range c.log[n:] {
			if e.global {
				kept = append(kept, e)
			} else {
				delete(c.cse, e.key)
			}
		}
		c.log = kept
	}
	for _, f := range c.flows {
		if len(f.exits)+len(f.nexts) > 0 {
			f.logMin = min(f.logMin, n)
		}
	}
}

// aliasLabel is what labels holds for one that names the place label l does.
func aliasLabel(l int32) int32 { return -2 - l }

func (c *softCompiler) label() int32 {
	c.labels = append(c.labels, -1)
	return int32(len(c.labels) - 1)
}

// pad leaves a place for moves.
func (c *softCompiler) pad() int {
	c.pads = append(c.pads, nil)
	i := blankIns(opNone)
	i.x = int32(len(c.pads))
	c.push(i)
	return len(c.pads) - 1
}

func (c *softCompiler) move(pad int, d, a int32) {
	i := blankIns(opMovU)
	if c.regs[d].file == 'f' {
		i.op = opMovF
	}
	i.d, i.a = d, a
	c.pads[pad] = append(c.pads[pad], i)
}

func (c *softCompiler) enter() int32 {
	f := c.frame
	c.frame++
	c.frames = max(c.frames, c.frame)
	return f
}

// ---- Types ----

// softLeaf is a scalar of a type and where a buffer holds it.
type softLeaf struct {
	main shaderir.BasicType
	off  int
}

func fileOf(main shaderir.BasicType) byte {
	if main == shaderir.Float {
		return 'f'
	}
	return 'u'
}

// softLeaves appends t's scalars, the first of which a buffer holds at off.
func softLeaves(t shaderir.Type, off int, dst []softLeaf) []softLeaf {
	switch {
	case t.Main == shaderir.Float || t.Main == shaderir.Int || t.Main == shaderir.Uint || t.Main == shaderir.Bool:
		return append(dst, softLeaf{t.Main, off})
	case t.IsAtomic():
		return append(dst, softLeaf{t.AtomicScalar(), off})
	case t.IsFloatVector() || t.IsIntegerVector():
		for k := range t.VectorElementCount() {
			dst = append(dst, softLeaf{t.Scalar(), off + 4*k})
		}
		return dst
	case t.IsMatrix():
		for col := range t.MatrixCols() {
			for row := range t.MatrixRows() {
				dst = append(dst, softLeaf{shaderir.Float, off + col*matrixStride(t) + 4*row})
			}
		}
		return dst
	case t.Main == shaderir.Struct:
		for i, sub := range t.Sub {
			dst = softLeaves(sub, off+t.StorageStructFieldOffset(i), dst)
		}
		return dst
	case t.Main == shaderir.Array && t.Length > 0 && len(t.Sub) == 1:
		if t.Length*softScalars(t.Sub[0]) > softMaxEnv {
			refuse("array too large to hold")
		}
		stride := t.Sub[0].StorageStride()
		for i := range t.Length {
			dst = softLeaves(t.Sub[0], off+i*stride, dst)
		}
		return dst
	case t.IsTexture() || t.IsSampler():
		return append(dst, softLeaf{shaderir.Uint, off})
	}
	refuse("a value of type %v", t)
	return nil
}

// matrixStride is how far apart a buffer holds a matrix's columns.
func matrixStride(t shaderir.Type) int {
	if t.MatrixRows() == 3 {
		return 16
	}
	return 4 * t.MatrixRows()
}

// softScalars counts t's scalars.
func softScalars(t shaderir.Type) int {
	switch {
	case t.IsMatrix():
		return t.MatrixCols() * t.MatrixRows()
	case t.VectorElementCount() > 0:
		return t.VectorElementCount()
	case t.Main == shaderir.Struct:
		n := 0
		for _, sub := range t.Sub {
			n += softScalars(sub)
		}
		return n
	case t.Main == shaderir.Array:
		if len(t.Sub) != 1 || t.Length <= 0 {
			refuse("a value of type %v", t)
		}
		return t.Length * softScalars(t.Sub[0])
	}
	return 1
}

func (c *softCompiler) zero(t shaderir.Type) softVal {
	v := softVal{t: t}
	c.leaves = softLeaves(t, 0, c.leaves[:0])
	v.r = make([]int32, len(c.leaves))
	for k, l := range c.leaves {
		v.r[k] = c.konst(fileOf(l.main), 0)
	}
	return v
}

func scalarType(main shaderir.BasicType) shaderir.Type { return shaderir.Type{Main: main} }

func vectorType(main shaderir.BasicType, n int) shaderir.Type {
	return shaderir.Type{Main: shaderir.VectorOf(main, n)}
}

// at returns component k of a vector, or a scalar for every k.
func (v softVal) at(k int) int32 {
	if len(v.r) == 1 {
		return v.r[0]
	}
	if k >= len(v.r) {
		refuse("component %d of %v", k, v.t)
	}
	return v.r[k]
}

// convert turns a scalar of type from into one of type to, as a constructor does.
func (c *softCompiler) convert(r int32, from, to shaderir.BasicType) int32 {
	switch {
	case from == to:
		return r
	case to == shaderir.Float:
		if from == shaderir.Int {
			return c.op(opIToF, r)
		}
		return c.op(opUToF, r)
	case from == shaderir.Float && to == shaderir.Int:
		return c.op(opFToI, r)
	case from == shaderir.Float && to == shaderir.Uint:
		return c.op(opFToU, r)
	}
	return r
}

// as returns v as something that takes components of type main does: the same, or an integer literal as the float it stands for.
func (c *softCompiler) as(v softVal, main shaderir.BasicType) softVal {
	from := v.t.Scalar()
	if v.t.IsAtomic() {
		from = v.t.AtomicScalar()
	}
	if from == main {
		return v
	}
	if main != shaderir.Float || from != shaderir.Int && from != shaderir.Uint || len(v.r) == 0 {
		refuse("%v where %v is due", v.t, scalarType(main))
	}
	out := softVal{t: vectorType(main, len(v.r))}
	for _, r := range v.r {
		if !c.regs[r].known {
			refuse("%v where %v is due", v.t, scalarType(main))
		}
		out.r = append(out.r, c.convert(r, from, main))
	}
	return out
}

// fit returns v as a variable of type t takes it.
func (c *softCompiler) fit(v softVal, t shaderir.Type) softVal {
	if v.t.Equal(&t) {
		return v
	}
	if t.Main == shaderir.Struct || t.Main == shaderir.Array || t.IsMatrix() || v.t.IsMatrix() || len(v.r) != softScalars(t) {
		refuse("%v assigned to %v", v.t, t)
	}
	v = c.as(v, t.Scalar())
	v.t = t
	return v
}

// ---- Places ----

// indexOf returns what place r holds at an index.
func (c *softCompiler) indexOf(r softRef, idx softVal) softRef {
	if len(idx.r) != 1 || idx.t.Scalar() != shaderir.Int && idx.t.Scalar() != shaderir.Uint {
		refuse("an index of type %v", idx.t)
	}
	var n, scalars, stride int
	var elem shaderir.Type
	t := r.t
	switch {
	case t.Main == shaderir.Array && len(t.Sub) == 1:
		elem, n = t.Sub[0], t.Length
		if r.mem {
			stride = elem.StorageStride()
		} else {
			scalars = softScalars(elem)
		}
	case t.IsMatrix():
		elem, n = vectorType(shaderir.Float, t.MatrixRows()), t.MatrixCols()
		stride, scalars = matrixStride(t), t.MatrixRows()
	case t.VectorElementCount() > 0:
		elem, n = scalarType(t.Scalar()), t.VectorElementCount()
		stride, scalars = 4, 1
	default:
		refuse("an index of %v", t)
	}
	r.t = elem
	reg := idx.r[0]
	signed := idx.t.Scalar() == shaderir.Int
	if k := c.regs[reg]; k.known {
		at := int64(k.bits)
		if signed {
			at = int64(int32(k.bits))
		}
		switch {
		case at < 0 || (!r.mem || r.bounded) && at >= int64(n):
			r.none = true
		case r.mem:
			r.off += at * int64(stride)
		default:
			r.base += int(at) * scalars
		}
		return r
	}
	if !r.mem {
		r.dyn = append(slices.Clone(r.dyn), softDyn{reg: reg, n: n, stride: scalars})
		return r
	}
	a := softAddr{stride: int64(stride), signed: signed}
	if r.bounded {
		a.limit = int64(n)
	}
	x, ok := c.addrs[a]
	if !ok {
		x = int32(len(c.out.addrs))
		c.out.addrs = append(c.out.addrs, a)
		c.addrs[a] = x
	}
	i := blankIns(opAddr)
	i.a, i.b, i.x = reg, r.addr, x
	r.addr = c.emit(i)
	return r
}

// slot returns the buffer slot of a binding or workgroup variable.
func (c *softCompiler) slot(b softBuf) int32 {
	i := slices.Index(c.out.bufs, b)
	if i < 0 {
		i = len(c.out.bufs)
		c.out.bufs = append(c.out.bufs, b)
	}
	return int32(i)
}

// ref returns the place e names, or false when e is a value of its own.
func (c *softCompiler) ref(e *shaderir.Expr) (softRef, bool) {
	switch e.Type {
	case shaderir.LocalVariable:
		if e.Index < 0 || e.Index >= len(c.scope.vars) {
			refuse("an unknown variable")
		}
		return c.scope.vars[e.Index], true
	case shaderir.PrivateVariable:
		if e.Index < 0 || e.Index >= len(c.privates) {
			refuse("an unknown variable")
		}
		return c.privates[e.Index], true
	case shaderir.WorkgroupVariable:
		if e.Index < 0 || e.Index >= len(c.p.Workgroups) {
			refuse("an unknown variable")
		}
		return softRef{t: c.p.Workgroups[e.Index], mem: true, slot: c.slot(softBuf{binding: e.Index, workgroup: true}), addr: -1, writable: true, volatile: true}, true
	case shaderir.BindingVariable:
		if e.Index < 0 || e.Index >= len(c.p.Bindings) {
			refuse("an unknown binding")
		}
		b := c.p.Bindings[e.Index]
		r := softRef{t: b.Type, mem: true, addr: -1}
		switch b.Kind {
		case shaderir.BindingUniformBuffer:
			r.bounded = true
		case shaderir.BindingStorageBufferRead:
			r.volatile = c.sp.writes
		case shaderir.BindingStorageBufferReadWrite:
			r.volatile, r.writable = true, true
		default:
			return softRef{}, false
		}
		r.slot = c.slot(softBuf{binding: e.Index})
		return r, true
	case shaderir.Index:
		r, ok := c.ref(&e.Exprs[0])
		if !ok || r.swizzle != nil {
			// A swizzle of a place is a value, whose parts part picks.
			return softRef{}, false
		}
		return c.indexOf(r, c.expr(&e.Exprs[1])), true
	case shaderir.FieldSelector:
		r, ok := c.ref(&e.Exprs[0])
		if !ok || r.swizzle != nil {
			return softRef{}, false
		}
		switch m := &e.Exprs[1]; m.Type {
		case shaderir.StructMember:
			t := r.t
			if t.Main != shaderir.Struct || m.Index < 0 || m.Index >= len(t.Sub) {
				refuse("a field of %v", t)
			}
			if r.mem {
				r.off += int64(t.StorageStructFieldOffset(m.Index))
			} else {
				for _, sub := range t.Sub[:m.Index] {
					r.base += softScalars(sub)
				}
			}
			r.t = t.Sub[m.Index]
			return r, true
		case shaderir.SwizzlingExpr:
			r.swizzle = swizzleOf(m.Swizzling, r.t)
			return r, true
		}
	}
	return softRef{}, false
}

func swizzleOf(s string, t shaderir.Type) []int {
	var out []int
	for i := range len(s) {
		k := swizzleIdx(s[i])
		if k < 0 || k >= max(t.VectorElementCount(), 1) {
			refuse("swizzle %s of %v", s, t)
		}
		out = append(out, k)
	}
	return out
}

// element returns an index register over all of r's computed indices, how many scalars apart the places it counts are, and their number: r's place i is at base plus the offset that places returns for i.
func (c *softCompiler) element(r *softRef) (reg int32, offsets []int) {
	offsets = []int{0}
	reg = r.dyn[0].reg
	ok := int32(-1)
	for k, d := range r.dyn {
		if k > 0 {
			reg = c.op(opAddU, c.op(opMulU, reg, c.u32(uint32(d.n))), d.reg)
		}
		if len(r.dyn) > 1 {
			in := c.op(opLtU, d.reg, c.u32(uint32(d.n)))
			if ok >= 0 {
				in = c.op(opAndU, ok, in)
			}
			ok = in
		}
		next := make([]int, 0, len(offsets)*d.n)
		for _, o := range offsets {
			for i := range d.n {
				next = append(next, o+i*d.stride)
			}
		}
		if offsets = next; len(offsets) > softMaxEnv {
			refuse("array too large to index")
		}
	}
	if ok >= 0 {
		reg = c.op(opSelU, ok, reg, c.u32(math.MaxUint32))
	}
	return reg, offsets
}

func (c *softCompiler) list(regs []int32) int32 {
	key := fmt.Sprint(regs)
	x, ok := c.lists[key]
	if !ok {
		x = int32(len(c.out.lists))
		c.out.lists = append(c.out.lists, slices.Clone(regs))
		c.lists[key] = x
	}
	return x
}

func (c *softCompiler) pick(regs []int32, idx int32) int32 {
	i := blankIns(opPickU)
	if c.regs[regs[0]].file == 'f' {
		i.op = opPickF
	}
	i.a, i.x = idx, c.list(regs)
	return c.emit(i)
}

// load reads place r.
func (c *softCompiler) load(r softRef) softVal {
	c.leaves = softLeaves(r.t, 0, c.leaves[:0])
	leaves := c.leaves
	t := r.t
	if t.IsAtomic() {
		t = scalarType(t.AtomicScalar())
	}
	if r.swizzle != nil {
		all := leaves
		leaves = nil
		for _, k := range r.swizzle {
			leaves = append(leaves, all[k])
		}
		t = vectorType(t.Scalar(), len(r.swizzle))
	}
	v := softVal{t: t, r: make([]int32, len(leaves))}
	comp := func(k int) int {
		if r.swizzle != nil {
			return r.swizzle[k]
		}
		return k
	}
	switch {
	case r.none:
		for k, l := range leaves {
			v.r[k] = c.konst(fileOf(l.main), 0)
		}
	case r.mem:
		for k, l := range leaves {
			i := blankIns(opLoadU)
			if l.main == shaderir.Float {
				i.op = opLoadF
			}
			i.a, i.x, i.y = r.addr, r.slot, bufOffset(r.off+int64(l.off))
			if r.volatile {
				i.n = 1
			}
			v.r[k] = c.emit(i)
			if l.main == shaderir.Bool {
				v.r[k] = c.op(opNeU, v.r[k], c.u32(0))
			}
		}
	case len(r.dyn) == 0:
		for k := range leaves {
			v.r[k] = c.env[r.base+comp(k)]
		}
	default:
		idx, offsets := c.element(&r)
		regs := make([]int32, len(offsets))
		for k := range leaves {
			for i, o := range offsets {
				regs[i] = c.env[r.base+o+comp(k)]
			}
			v.r[k] = c.pick(regs, idx)
		}
	}
	return v
}

func bufOffset(off int64) int32 {
	if off < 0 || off > math.MaxInt32 {
		refuse("a buffer offset of %d", off)
	}
	return int32(off)
}

// store writes v to place r.
func (c *softCompiler) store(r softRef, v softVal) {
	t := r.t
	if r.swizzle != nil {
		t = vectorType(t.Scalar(), len(r.swizzle))
	}
	v = c.fit(v, t)
	comp := func(k int) int {
		if r.swizzle != nil {
			return r.swizzle[k]
		}
		return k
	}
	switch {
	case r.none:
	case r.mem:
		if !r.writable {
			return
		}
		c.leaves = softLeaves(r.t, 0, c.leaves[:0])
		for k, reg := range v.r {
			l := c.leaves[comp(k)]
			i := blankIns(opStoreU)
			if l.main == shaderir.Float {
				i.op = opStoreF
			}
			i.a, i.b, i.x, i.y = r.addr, reg, r.slot, bufOffset(r.off+int64(l.off))
			c.push(i)
		}
	case len(r.dyn) == 0:
		for k, reg := range v.r {
			c.env[r.base+comp(k)] = reg
		}
	default:
		idx, offsets := c.element(&r)
		if len(offsets)*len(v.r) > softMaxDynStore {
			refuse("an assignment to one of %d elements", len(offsets))
		}
		for i, o := range offsets {
			is := c.op(opEqU, idx, c.u32(uint32(i)))
			for k, reg := range v.r {
				at := r.base + o + comp(k)
				sel := opSelU
				if c.regs[reg].file == 'f' {
					sel = opSelF
				}
				c.env[at] = c.op(sel, is, reg, c.env[at])
			}
		}
	}
}

// variable adds a variable to the environment.
func (c *softCompiler) variable(v softVal) softRef {
	r := softRef{t: v.t, base: len(c.env), addr: -1}
	c.env = append(c.env, v.r...)
	if len(c.env) > softMaxEnv {
		refuse("too many variables")
	}
	return r
}

// copyEnv returns a copy of env, which dropEnv may take back.
func (c *softCompiler) copyEnv(env []int32) []int32 {
	var to []int32
	if k := len(c.spare) - 1; k >= 0 {
		to, c.spare = c.spare[k], c.spare[:k]
	}
	return append(to[:0], env...)
}

// dropEnv takes environments that nothing else holds, for copyEnv to write over.
func (c *softCompiler) dropEnv(envs ...[]int32) { c.spare = append(c.spare, envs...) }

// ---- Control flow ----

// region lowers what body does, which jumps to flow f leave early, and merges what they leave: the environment and, for a function, a result of type ret.
func (c *softCompiler) region(ret shaderir.Type, body func(f *softFlow)) []int32 {
	f := &softFlow{label: c.label(), envLen: len(c.env), depth: c.depth, looped: c.looped, logMin: math.MaxInt}
	entry := c.copyEnv(c.env)
	f.frame = c.enter()
	begin := blankIns(opFunc)
	begin.y = f.frame
	start := c.push(begin)
	outer := c.escape
	c.escape = f.label
	c.flows = append(c.flows, f)
	body(f)
	c.flows = c.flows[:len(c.flows)-1]
	c.escape = outer
	c.frame--
	defer c.dropEnv(entry)

	zero := func() []int32 {
		if ret.Main == shaderir.None {
			return nil
		}
		return c.zero(ret).r
	}
	exits := f.exits
	if len(exits) == 0 {
		c.code[start] = blankIns(opNone)
		c.labels[f.label] = aliasLabel(outer)
		return zero()
	}
	if len(exits) == 1 && !c.live && exits[0].depth == f.depth && exits[0].looped == f.looped {
		// Every lane leaves at the one place.
		c.code[start] = blankIns(opNone)
		c.code[exits[0].at] = blankIns(opNone)
		c.labels[f.label] = aliasLabel(outer)
		c.dropEnv(c.env)
		c.env = exits[0].env
		c.live = true
		return exits[0].ret
	}
	if c.live {
		exits = append(exits, softExit{pad: c.pad(), at: -1, looped: f.looped, env: c.copyEnv(c.env[:f.envLen]), ret: zero()})
	}
	merge := func(entry int32, of func(x *softExit) int32) int32 {
		v := of(&exits[0])
		same := true
		for i := range exits {
			if x := of(&exits[i]); x != v || exits[i].looped > f.looped && x != entry && !c.regs[x].uniform {
				// A later pass of a loop computes its registers again, so lanes that left it keep what they had in one of their own.
				same = false
			}
		}
		if same {
			return v
		}
		p := c.reg(c.regs[v].file, false)
		for i := range exits {
			c.move(exits[i].pad, p, of(&exits[i]))
		}
		return p
	}
	env := c.copyEnv(entry[:f.envLen])
	for k := range env {
		env[k] = merge(entry[k], func(x *softExit) int32 { return x.env[k] })
	}
	var out []int32
	for k := range exits[0].ret {
		out = append(out, merge(-1, func(x *softExit) int32 { return x.ret[k] }))
	}
	for i := range exits {
		c.dropEnv(exits[i].env)
	}
	c.dropEnv(c.env)
	c.env = env
	end := blankIns(opFuncEnd)
	end.x, end.y = c.escape, f.frame
	c.labels[f.label] = int32(c.push(end))
	c.undo(min(f.logMin, len(c.log)))
	c.live = true
	return out
}

// leave jumps out of f, or, for a loop's next pass, to its end.
func (c *softCompiler) leave(f *softFlow, op softOp, ret []int32) {
	x := softExit{pad: c.pad(), depth: c.depth, looped: c.looped, env: c.copyEnv(c.env[:f.envLen]), ret: ret}
	i := blankIns(op)
	i.x, i.y = c.escape, f.frame
	x.at = c.push(i)
	if op == opContinue {
		f.nexts = append(f.nexts, x)
	} else {
		f.exits = append(f.exits, x)
	}
	f.logMin = min(f.logMin, len(c.log))
	c.live = false
}

// movable reports whether code may run for lanes that did not take the branch it is in, and what it costs.
func (c *softCompiler) movable(code []softIns) (cost int, ok bool) {
	for k := range code {
		if code[k].op == opNone {
			continue
		}
		info := &softOps[code[k].op]
		if !info.pure {
			return 0, false
		}
		cost += int(info.cost)
	}
	return cost, true
}

// branch lowers an if.
func (c *softCompiler) branch(cond int32, then, els func()) {
	if k := c.regs[cond]; k.known {
		if k.bits != 0 {
			then()
		} else if els != nil {
			els()
		}
		return
	}
	before := c.copyEnv(c.env)
	defer c.dropEnv(before)
	log := len(c.log)
	endL, elseL := c.label(), int32(-1)
	padB := c.pad()
	frame := c.enter()
	i := blankIns(opIf)
	i.a, i.x, i.y = cond, endL, frame
	outer := c.escape
	c.escape = endL
	if els != nil {
		elseL = c.label()
		i.x, c.escape = elseL, elseL
	}
	ifAt := c.push(i)
	c.depth++
	then()
	liveT, envT := c.live, c.env
	padT := c.pad()
	c.undo(log)
	c.live, c.env = true, c.copyEnv(before)
	c.escape = endL
	elseAt, padE := -1, -1
	if els != nil {
		i = blankIns(opElse)
		i.x, i.y = endL, frame
		elseAt = c.push(i)
		c.labels[elseL] = int32(elseAt)
		els()
		padE = c.pad()
		c.undo(log)
	}
	liveE, envE := c.live, c.env
	c.depth--
	c.frame--
	c.escape = outer
	most := softBranchCost
	if c.regs[cond].uniform {
		most = softUniformBranchCost
	}
	if cost, ok := c.movable(c.code[ifAt+1 : elseAtOr(elseAt, len(c.code))]); ok && liveT && liveE {
		more := 0
		if elseAt >= 0 {
			more, ok = c.movable(c.code[elseAt+1:])
		}
		if ok && cost+more <= most {
			c.code[ifAt] = blankIns(opNone)
			if elseAt >= 0 {
				c.code[elseAt] = blankIns(opNone)
			}
			c.env = envE
			for k := range c.env {
				if envT[k] != envE[k] {
					sel := opSelU
					if c.regs[envE[k]].file == 'f' {
						sel = opSelF
					}
					c.env[k] = c.op(sel, cond, envT[k], envE[k])
				}
			}
			c.dropEnv(envT)
			return
		}
	}
	switch {
	case liveT && liveE:
		for k := range c.env {
			t, e := envT[k], envE[k]
			if t == e {
				continue
			}
			p := c.reg(c.regs[e].file, false)
			switch {
			case e == before[k]:
				c.move(padB, p, e)
				c.move(padT, p, t)
			case t == before[k]:
				c.move(padB, p, t)
				c.move(padE, p, e)
			default:
				c.move(padT, p, t)
				c.move(padE, p, e)
			}
			c.env[k] = p
		}
		c.dropEnv(envT)
	case liveT:
		c.env = envT
		c.dropEnv(envE)
	default:
		c.dropEnv(envT)
	}
	c.live = liveT || liveE
	i = blankIns(opEndIf)
	i.x, i.y = c.escape, frame
	c.labels[endL] = int32(c.push(i))
}

func elseAtOr(at, end int) int {
	if at >= 0 {
		return at
	}
	return end
}

// softMark is a point lowering can go back to.
type softMark struct {
	code, pads, log int
	texs, labels    int
	env             []int32
	live            bool
	flows           []softFlow
	frame, escape   int32
	depth, looped   int
}

func (c *softCompiler) mark() softMark {
	m := softMark{code: len(c.code), pads: len(c.pads), log: len(c.log), texs: len(c.out.texs), labels: len(c.labels), env: c.copyEnv(c.env), live: c.live, frame: c.frame, escape: c.escape, depth: c.depth, looped: c.looped}
	for _, f := range c.flows {
		m.flows = append(m.flows, *f)
	}
	return m
}

// reset goes back to m, which ends with it.
func (c *softCompiler) reset(m softMark) {
	c.undo(m.log)
	c.dropEnv(c.env)
	c.code, c.pads, c.out.texs, c.labels = c.code[:m.code], c.pads[:m.pads], c.out.texs[:m.texs], c.labels[:m.labels]
	c.env, c.live, c.frame, c.escape, c.depth, c.looped = m.env, m.live, m.frame, m.escape, m.depth, m.looped
	c.flows = c.flows[:len(m.flows)]
	for i := range m.flows {
		*c.flows[i] = m.flows[i]
	}
}

// softCounter is a counting loop's, with its bounds where they are constants.
type softCounter struct {
	local      int
	t          shaderir.Type
	from, to   int32
	op         shaderir.Op
	step       int64
	float      bool
	stepF      float32
	forever    bool
	start, end int64
	known      bool
}

func (c *softCompiler) counter(s *shaderir.Stmt) softCounter {
	n := softCounter{local: s.ForVarIndex, t: s.ForVarType, op: s.ForOp, forever: s.IsForeverLoop()}
	if n.forever {
		return n
	}
	bound := func(k int, v shaderir.Const) int32 {
		if len(s.Exprs) >= 2 {
			return c.as(c.expr(&s.Exprs[k]), n.t.Main).r[0]
		}
		i, _ := v.Int64()
		return c.u32(uint32(i))
	}
	n.from, n.to = bound(0, s.ForInit), bound(1, s.ForEnd)
	from, to := c.regs[n.from], c.regs[n.to]
	n.known = from.known && to.known
	if n.t.Main == shaderir.Float {
		n.float = true
		n.stepF = float32(s.ForDelta.Float64())
		return n
	}
	n.step, _ = s.ForDelta.Int64()
	if n.step != int64(int32(n.step)) {
		refuse("a loop in steps of %d", n.step)
	}
	n.start, n.end = int64(from.bits), int64(to.bits)
	if n.t.Main == shaderir.Int {
		n.start, n.end = int64(int32(from.bits)), int64(int32(to.bits))
	}
	return n
}

// setCounter gives the loop's counter its value for a pass.
func (c *softCompiler) setCounter(n *softCounter, r int32) {
	if n.local < 0 || n.local >= len(c.scope.vars) {
		refuse("an unknown loop counter")
	}
	c.env[c.scope.vars[n.local].base] = r
}

func (c *softCompiler) loop(s *shaderir.Stmt) {
	n := c.counter(s)
	if n.step == 0 && n.stepF == 0 && !n.forever {
		return
	}
	if n.known || n.forever {
		m := c.mark()
		if c.unroll(s, &n) {
			c.dropEnv(m.env)
			return
		}
		c.reset(m)
	}
	if n.float {
		refuse("a loop with a float counter")
	}
	homes := map[int]int32{}
	for {
		m := c.mark()
		if c.repeat(s, &n, homes) {
			c.dropEnv(m.env)
			return
		}
		c.reset(m)
	}
}

// unroll lowers each pass of a loop whose end lowering finds, and reports whether it did before the code grew too long.
func (c *softCompiler) unroll(s *shaderir.Stmt, n *softCounter) bool {
	done := true
	start := len(c.code)
	c.region(shaderir.Type{}, func(brk *softFlow) {
		cur := n.start
		var curF, endF float32
		if n.float {
			curF, endF = math.Float32frombits(c.regs[n.from].bits), math.Float32frombits(c.regs[n.to].bits)
		}
		for pass := 0; ; pass++ {
			switch {
			case n.forever:
			case n.float:
				if !softLoopGoesOnF(n.op, curF, endF) {
					return
				}
				c.setCounter(n, c.f32(curF))
			default:
				if !softLoopGoesOn(n.op, cur, n.end) {
					return
				}
				c.setCounter(n, c.u32(uint32(cur)))
			}
			if size := len(c.code) - start; pass >= softUnrollPasses || size > softUnrollCode {
				done = false
				return
			}
			c.region(shaderir.Type{}, func(cont *softFlow) {
				c.scope.loops = append(c.scope.loops, softLoopFlow{brk: brk, cont: cont, unrolled: true})
				c.block(s.Blocks[0])
				c.scope.loops = c.scope.loops[:len(c.scope.loops)-1]
			})
			if !c.live {
				return
			}
			cur += n.step
			curF += n.stepF
		}
	})
	return done
}

// softLoopGoesOnF is softLoopGoesOn for a float counter.
func softLoopGoesOnF(op shaderir.Op, cur, end float32) bool {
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

// repeat lowers a loop once, to run as often as its lanes need. What a pass changes for the next one, or for what follows, stays in a register of its own, its home, which homes holds by the scalar's place in the environment; when a pass changes more than that, repeat adds it and returns false, to be called again.
func (c *softCompiler) repeat(s *shaderir.Stmt, n *softCounter, homes map[int]int32) bool {
	passes := int64(softMaxLoopPasses)
	if n.known {
		passes = 0
		for cur := n.start; passes < softMaxLoopPasses && softLoopGoesOn(n.op, cur, n.end); cur += n.step {
			passes++
		}
		if passes == 0 {
			return true
		}
	}
	log := len(c.log)
	order := make([]int, 0, len(homes))
	for k := range homes {
		order = append(order, k)
	}
	slices.Sort(order)
	padIn := c.pad()
	isHome := map[int32]bool{}
	for _, k := range order {
		c.move(padIn, homes[k], c.env[k])
		c.env[k] = homes[k]
		isHome[homes[k]] = true
	}
	head := c.copyEnv(c.env)
	f := &softFlow{label: c.label(), envLen: len(c.env), depth: c.depth, looped: c.looped, logMin: math.MaxInt}
	f.frame = c.enter()
	outer := c.escape
	begin := blankIns(opLoop)
	begin.y = f.frame
	c.push(begin)
	first := c.label()
	c.labels[first] = int32(len(c.code))
	c.escape = f.label
	c.looped++
	counter := -1
	if !n.forever {
		i := blankIns(opLoopTest)
		if n.known {
			i.op = opLoopCount
			i.a, i.b = int32(n.start), int32(n.step)
			if n.t.Main == shaderir.Uint {
				i.a = int32(uint32(n.start))
			}
		} else {
			i.a, i.b, i.x = n.from, n.to, f.label
			i.c = int32(len(c.out.tests))
			c.out.tests = append(c.out.tests, softLoopTest{op: n.op, step: n.step, signed: n.t.Main == shaderir.Int})
		}
		i.y = f.frame
		i.d = c.reg('u', false)
		c.push(i)
		c.setCounter(n, i.d)
		counter = c.scope.vars[n.local].base
	}
	c.flows = append(c.flows, f)
	c.scope.loops = append(c.scope.loops, softLoopFlow{brk: f, cont: f})
	c.block(s.Blocks[0])
	c.scope.loops = c.scope.loops[:len(c.scope.loops)-1]
	c.flows = c.flows[:len(c.flows)-1]
	sites := append(slices.Clone(f.exits), f.nexts...)
	if c.live {
		sites = append(sites, softExit{pad: c.pad(), env: c.env})
	}
	settled := true
	for _, x := range sites {
		var late, moves [][2]int32
		for k := range head {
			v := x.env[k]
			if k == counter || v == head[k] {
				continue
			}
			h, ok := homes[k]
			switch {
			case !ok:
				homes[k] = c.reg(c.regs[v].file, false)
				settled = false
			case isHome[v]:
				// The home it moves from may be written first.
				t := c.reg(c.regs[v].file, false)
				moves = append(moves, [2]int32{t, v})
				late = append(late, [2]int32{h, t})
			default:
				late = append(late, [2]int32{h, v})
			}
		}
		for _, m := range append(moves, late...) {
			c.move(x.pad, m[0], m[1])
		}
	}
	if !settled {
		return false
	}
	c.looped--
	c.frame--
	c.escape = outer
	end := blankIns(opLoopEnd)
	end.x, end.b, end.c, end.y = first, outer, int32(passes), f.frame
	c.labels[f.label] = int32(c.push(end))
	for _, x := range slices.Concat(f.exits, f.nexts) {
		c.dropEnv(x.env)
	}
	c.dropEnv(c.env)
	c.env = head
	c.live = true
	c.undo(log)
	return true
}

// ---- Statements ----

func (c *softCompiler) block(b *shaderir.Block) {
	if b == nil {
		return
	}
	for i := range b.Stmts {
		if !c.live {
			return
		}
		c.stmt(&b.Stmts[i])
	}
}

func (c *softCompiler) stmt(s *shaderir.Stmt) {
	switch s.Type {
	case shaderir.ExprStmt:
		c.expr(&s.Exprs[0])
	case shaderir.BlockStmt:
		c.block(s.Blocks[0])
	case shaderir.Init:
		if s.InitIndex < 0 || s.InitIndex >= len(c.scope.vars) {
			refuse("an unknown variable")
		}
		r := c.scope.vars[s.InitIndex]
		c.store(r, c.zero(r.t))
	case shaderir.Assign:
		v := c.expr(&s.Exprs[1])
		if s.Exprs[0].Type == shaderir.Blank {
			return
		}
		r, ok := c.ref(&s.Exprs[0])
		if !ok {
			refuse("an assignment to a value")
		}
		c.store(r, v)
	case shaderir.If:
		cond := c.as(c.expr(&s.Exprs[0]), shaderir.Bool)
		var els func()
		if len(s.Blocks) > 1 && s.Blocks[1] != nil && len(s.Blocks[1].Stmts) > 0 {
			els = func() { c.block(s.Blocks[1]) }
		}
		c.branch(cond.r[0], func() { c.block(s.Blocks[0]) }, els)
	case shaderir.For:
		c.loop(s)
	case shaderir.Break, shaderir.Continue:
		if len(c.scope.loops) == 0 {
			refuse("a jump out of no loop")
		}
		l := c.scope.loops[len(c.scope.loops)-1]
		switch {
		case s.Type == shaderir.Break:
			c.leave(l.brk, opBreak, nil)
		case l.unrolled:
			c.leave(l.cont, opReturn, nil)
		default:
			c.leave(l.cont, opContinue, nil)
		}
	case shaderir.Return:
		var ret []int32
		if len(s.Exprs) > 0 {
			ret = c.fit(c.expr(&s.Exprs[0]), c.scope.ret).r
		} else if c.scope.ret.Main != shaderir.None {
			ret = c.zero(c.scope.ret).r
		}
		c.leave(c.scope.flow, opReturn, ret)
	case shaderir.Discard:
		i := blankIns(opDiscard)
		i.x = c.escape
		c.push(i)
		c.live = false
	default:
		refuse("a statement of kind %d", s.Type)
	}
}

// call lowers a call of a function of the program in its caller.
func (c *softCompiler) call(e *shaderir.Expr) softVal {
	idx := e.Exprs[0].Index
	if idx < 0 || idx >= len(c.sp.funcs) || c.sp.funcs[idx] == nil {
		refuse("an unknown function")
	}
	fn := c.sp.funcs[idx]
	if c.calls++; c.calls > softMaxCalls {
		refuse("calls that nest too deep")
	}
	if len(fn.OutParams) > 0 || len(e.Exprs)-1 != len(fn.InParams) {
		refuse("a call with out parameters")
	}
	base := len(c.env)
	in := &softScope{ret: fn.Return, vars: make([]softRef, 0, len(fn.InParams)+len(fn.Block.LocalVars))}
	args := make([]softVal, len(fn.InParams))
	for i, t := range fn.InParams {
		if t.IsPtr() {
			r, ok := c.ref(&e.Exprs[1+i])
			if !ok || r.mem || r.swizzle != nil {
				refuse("a pointer to %v", t)
			}
			in.vars = append(in.vars, r)
			continue
		}
		args[i] = c.fit(c.expr(&e.Exprs[1+i]), t)
		in.vars = append(in.vars, softRef{})
	}
	for i, t := range fn.InParams {
		if !t.IsPtr() {
			in.vars[i] = c.variable(args[i])
		}
	}
	c.locals(in, fn.Block)
	outer := c.scope
	c.scope = in
	ret := c.regionBelow(base, fn.Return, func(f *softFlow) {
		in.flow = f
		c.block(fn.Block)
	})
	c.scope = outer
	c.calls--
	return softVal{t: fn.Return, r: ret}
}

// regionBelow is region for code whose variables from base on end with it.
func (c *softCompiler) regionBelow(base int, ret shaderir.Type, body func(f *softFlow)) []int32 {
	own := c.copyEnv(c.env[base:])
	c.env = c.env[:base]
	out := c.region(ret, func(f *softFlow) {
		c.env = append(c.env, own...)
		body(f)
		c.env = c.env[:min(len(c.env), base)]
	})
	c.dropEnv(own)
	return out
}

// locals adds a function's variables to its scope.
func (c *softCompiler) locals(in *softScope, b *shaderir.Block) {
	for _, t := range b.LocalVars {
		if t.Main == shaderir.None {
			// A loop's counter, an integer or a float that the loop sets.
			in.vars = append(in.vars, c.variable(softVal{t: t, r: []int32{c.u32(0)}}))
			continue
		}
		if t.IsPtr() {
			refuse("a variable that is a pointer")
		}
		in.vars = append(in.vars, c.variable(c.zero(t)))
	}
	c.nested(b)
	c.counters(in, b)
}

// nested refuses variables of inner blocks, which the WGSL front end does not write.
func (c *softCompiler) nested(b *shaderir.Block) {
	for i := range b.Stmts {
		for _, sub := range b.Stmts[i].Blocks {
			if sub == nil {
				continue
			}
			if len(sub.LocalVars) > 0 {
				refuse("variables of an inner block")
			}
			c.nested(sub)
		}
	}
}

// counters gives loop counters, which are declared without a type, that of their loops.
func (c *softCompiler) counters(in *softScope, b *shaderir.Block) {
	for i := range b.Stmts {
		s := &b.Stmts[i]
		if s.Type == shaderir.For && s.ForVarIndex >= 0 && s.ForVarIndex < len(in.vars) {
			v := &in.vars[s.ForVarIndex]
			if v.t.Main == shaderir.None {
				v.t = s.ForVarType
				c.env[v.base] = c.konst(fileOf(v.t.Main), 0)
			}
			if !v.t.Equal(&s.ForVarType) {
				refuse("a loop counter of two types")
			}
		}
		for _, sub := range s.Blocks {
			if sub != nil {
				c.counters(in, sub)
			}
		}
	}
}

// ---- The stage ----

// input returns the register a stage's input fills.
func (c *softCompiler) input(src int32, main shaderir.BasicType) int32 {
	r, ok := c.inputs[src]
	if !ok {
		r = c.reg(fileOf(main), false)
		c.inputs[src] = r
	}
	return r
}

func (c *softCompiler) inputVal(src int32, t shaderir.Type) softVal {
	v := softVal{t: t}
	for k, l := range softLeaves(t, 0, nil) {
		if k > 3 {
			refuse("an input of type %v", t)
		}
		v.r = append(v.r, c.input(src+int32(k), l.main))
	}
	return v
}

func (c *softCompiler) stage() {
	p := c.p
	c.escape = c.label()
	for _, t := range p.Privates {
		c.privates = append(c.privates, c.variable(c.zero(t)))
	}
	in := &softScope{}
	c.scope = in
	add := func(v softVal) softRef {
		r := c.variable(v)
		in.vars = append(in.vars, r)
		return r
	}
	vec4 := scalarType(shaderir.Vec4)
	var block *shaderir.Block
	var outs []softRef
	switch c.kind {
	case softVertex:
		block = p.VertexFunc.Block
		for i, t := range p.Attributes {
			add(c.inputVal(softVertexAttr+int32(i)*4, t))
		}
		pos := c.zero(vec4)
		pos.r[3] = c.f32(1)
		outs = append(outs, add(pos))
		for _, t := range p.Varyings {
			outs = append(outs, add(c.zero(t)))
		}
	case softFragment:
		block = p.FragmentFunc.Block
		if c.sp.writes && (c.sp.derivatives || c.sp.implicitLOD) {
			refuse("storage written by helper invocations")
		}
		add(c.inputVal(softFragPos, vec4))
		for i, t := range p.Varyings {
			add(c.inputVal(softFragVarying+int32(i)*4, t))
		}
		for _, t := range p.FragmentOutputs {
			if t.Scalar() != shaderir.Float {
				refuse("a color of type %v", t)
			}
			outs = append(outs, add(c.zero(t)))
		}
		if len(p.FragmentOutputs) == 0 && !p.FragmentVoid {
			in.ret = vec4
		}
	case softCompute:
		block = p.ComputeFunc.Block
	}
	if block == nil {
		refuse("no function")
	}
	c.locals(in, block)
	ret := c.region(in.ret, func(f *softFlow) {
		in.flow = f
		c.block(block)
	})
	put := func(regs []int32) {
		for k := range 4 {
			r, file := int32(-1), byte('f')
			if k < len(regs) {
				r, file = regs[k], c.regs[regs[k]].file
			}
			c.out.outs = append(c.out.outs, r)
			c.out.outFile = append(c.out.outFile, file)
		}
	}
	for _, r := range outs {
		regs := c.load(r).r
		if len(regs) > 4 {
			refuse("an output of type %v", r.t)
		}
		put(regs)
	}
	if in.ret.Main != shaderir.None {
		put(ret)
	}
}
