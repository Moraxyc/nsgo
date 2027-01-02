package driver

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// expr lowers an expression to the registers of its value.
func (c *softCompiler) expr(e *shaderir.Expr) softVal {
	switch e.Type {
	case shaderir.NumberExpr:
		return c.number(e)
	case shaderir.LocalVariable, shaderir.PrivateVariable, shaderir.WorkgroupVariable:
		r, _ := c.ref(e)
		return c.load(r)
	case shaderir.BindingVariable:
		if r, ok := c.ref(e); ok {
			return c.load(r)
		}
		t := c.p.Bindings[e.Index].Type
		if !t.IsTexture() && !t.IsSampler() {
			refuse("a value of type %v", t)
		}
		// The value names its binding, which handle reads back, however many calls it goes through.
		return softVal{t: t, r: []int32{c.u32(uint32(e.Index) + 1)}}
	case shaderir.BuiltinInput:
		return c.builtinInput(shaderir.StageBuiltin(e.Index))
	case shaderir.StructConstruct:
		if e.StructType == nil || len(e.Exprs) > len(e.StructType.Sub) {
			refuse("a struct of no type")
		}
		v := softVal{t: *e.StructType}
		for i, t := range v.t.Sub {
			f := c.zero(t)
			if i < len(e.Exprs) {
				f = c.fit(c.expr(&e.Exprs[i]), t)
			}
			v.r = append(v.r, f.r...)
		}
		return v
	case shaderir.Unary:
		return c.unary(e.Op, c.expr(&e.Exprs[0]))
	case shaderir.Binary:
		return c.binary(e.Op, c.expr(&e.Exprs[0]), c.expr(&e.Exprs[1]))
	case shaderir.Selection:
		return c.selection(e)
	case shaderir.FieldSelector, shaderir.Index:
		if r, ok := c.ref(e); ok {
			return c.load(r)
		}
		return c.part(e)
	case shaderir.Call:
		if e.Exprs[0].Type == shaderir.FunctionExpr {
			return c.call(e)
		}
		return c.builtin(e, e.Exprs[0].BuiltinFunc)
	}
	refuse("an expression of kind %d", e.Type)
	return softVal{}
}

func (c *softCompiler) number(e *shaderir.Expr) softVal {
	switch e.Const.Kind() {
	case shaderir.ConstBool:
		return softVal{t: scalarType(shaderir.Bool), r: []int32{c.u32(bit32(e.Const.Bool()))}}
	case shaderir.ConstInt:
		if e.Unsigned {
			v, _ := e.Const.Uint64()
			return softVal{t: scalarType(shaderir.Uint), r: []int32{c.u32(uint32(v))}}
		}
		v, _ := e.Const.Int64()
		return softVal{t: scalarType(shaderir.Int), r: []int32{c.u32(uint32(int32(v)))}}
	case shaderir.ConstFloat:
		return softVal{t: scalarType(shaderir.Float), r: []int32{c.f32(float32(e.Const.Float64()))}}
	}
	refuse("a constant of kind %v", e.Const.Kind())
	return softVal{}
}

func (c *softCompiler) builtinInput(b shaderir.StageBuiltin) softVal {
	u32, uvec3 := scalarType(shaderir.Uint), scalarType(shaderir.UVec3)
	switch c.kind {
	case softVertex:
		switch b {
		case shaderir.BuiltinVertexIndex:
			return c.inputVal(softVertexIndex, u32)
		case shaderir.BuiltinInstanceIndex:
			return c.inputVal(softVertexInstance, u32)
		}
	case softFragment:
		switch b {
		case shaderir.BuiltinPosition:
			return c.inputVal(softFragPos, scalarType(shaderir.Vec4))
		case shaderir.BuiltinFrontFacing:
			return c.inputVal(softFragFront, scalarType(shaderir.Bool))
		}
	case softCompute:
		switch b {
		case shaderir.BuiltinGlobalInvocationID:
			return c.inputVal(softComputeGlobal, uvec3)
		case shaderir.BuiltinLocalInvocationID:
			return c.inputVal(softComputeLocal, uvec3)
		case shaderir.BuiltinWorkgroupID:
			return c.inputVal(softComputeGroup, uvec3)
		case shaderir.BuiltinNumWorkgroups:
			return c.inputVal(softComputeNumGroups, uvec3)
		case shaderir.BuiltinLocalInvocationIndex:
			return c.inputVal(softComputeLocalIndex, u32)
		}
	}
	refuse("builtin %v in this stage", b)
	return softVal{}
}

func (c *softCompiler) unary(op shaderir.Op, x softVal) softVal {
	out := softVal{t: x.t, r: make([]int32, len(x.r))}
	scalar := x.t.Scalar()
	var with softOp
	switch {
	case op == shaderir.Sub && scalar == shaderir.Float:
		with = opNegF
	case op == shaderir.Sub && scalar == shaderir.Int:
		with = opNegI
	case op == shaderir.NotOp && scalar == shaderir.Bool:
		with = opNot
	case op == shaderir.ComplementOp && x.t.IsInteger():
		with = opNotU
	default:
		refuse("unary operator %d of %v", op, x.t)
	}
	for k, r := range x.r {
		out.r[k] = c.op(with, r)
	}
	return out
}

// each lowers fn for each component of a and b, a scalar of which goes with every component of the other.
func (c *softCompiler) each(a, b softVal, fn func(x, y int32) int32) softVal {
	out := softVal{t: a.t}
	n := len(a.r)
	if len(b.r) > n {
		out.t, n = b.t, len(b.r)
	}
	out.r = make([]int32, n)
	for k := range n {
		out.r[k] = fn(a.at(k), b.at(k))
	}
	return out
}

// match gives two operands components of one type, which either literal takes from the other.
func (c *softCompiler) match(a, b softVal) (softVal, softVal) {
	sa, sb := a.t.Scalar(), b.t.Scalar()
	switch {
	case sa == sb:
	case sa == shaderir.Float:
		b = c.as(b, sa)
	default:
		a = c.as(a, sb)
	}
	return a, b
}

func (c *softCompiler) compare(op shaderir.Op, scalar shaderir.BasicType, x, y int32) int32 {
	if op == shaderir.GreaterThanOp || op == shaderir.GreaterThanEqualOp {
		x, y = y, x
		if op == shaderir.GreaterThanOp {
			op = shaderir.LessThanOp
		} else {
			op = shaderir.LessThanEqualOp
		}
	}
	lt, le, eq, ne := opLtU, opLeU, opEqU, opNeU
	switch scalar {
	case shaderir.Float:
		lt, le, eq, ne = opLtF, opLeF, opEqF, opNeF
	case shaderir.Int:
		lt, le = opLtI, opLeI
	}
	switch op {
	case shaderir.LessThanOp:
		return c.op(lt, x, y)
	case shaderir.LessThanEqualOp:
		return c.op(le, x, y)
	case shaderir.EqualOp:
		return c.op(eq, x, y)
	case shaderir.NotEqualOp:
		return c.op(ne, x, y)
	}
	refuse("comparison %d", op)
	return -1
}

func (c *softCompiler) binary(op shaderir.Op, a, b softVal) softVal {
	boolean := scalarType(shaderir.Bool)
	switch op {
	case shaderir.MatrixMul:
		return c.matMul(a, b)
	case shaderir.AndAnd, shaderir.OrOr:
		a, b = c.as(a, shaderir.Bool), c.as(b, shaderir.Bool)
		x, y := a.r[0], b.r[0]
		if c.regs[x].known {
			x, y = y, x
		}
		if k := c.regs[y]; k.known {
			if (k.bits != 0) == (op == shaderir.AndAnd) {
				return softVal{t: boolean, r: []int32{x}}
			}
			return softVal{t: boolean, r: []int32{y}}
		}
		with := opAndU
		if op == shaderir.OrOr {
			with = opOrU
		}
		return softVal{t: boolean, r: []int32{c.op(with, x, y)}}
	case shaderir.LeftShift, shaderir.RightShift:
		if !a.t.IsInteger() || !b.t.IsInteger() {
			refuse("a shift of %v by %v", a.t, b.t)
		}
		with := opShlU
		if op == shaderir.RightShift {
			with = opShrU
			if a.t.Scalar() == shaderir.Int {
				with = opShrI
			}
		}
		out := c.each(a, b, func(x, y int32) int32 { return c.op(with, x, y) })
		out.t = vectorType(a.t.Scalar(), len(out.r))
		return out
	}
	a, b = c.match(a, b)
	scalar := a.t.Scalar()
	switch op {
	case shaderir.LessThanOp, shaderir.LessThanEqualOp, shaderir.GreaterThanOp, shaderir.GreaterThanEqualOp, shaderir.EqualOp, shaderir.NotEqualOp:
		if len(a.r) != 1 || len(b.r) != 1 || scalar == shaderir.Bool && op != shaderir.EqualOp && op != shaderir.NotEqualOp {
			refuse("a comparison of %v and %v", a.t, b.t)
		}
		return softVal{t: boolean, r: []int32{c.compare(op, scalar, a.r[0], b.r[0])}}
	case shaderir.VectorEqualOp, shaderir.VectorNotEqualOp:
		all := int32(-1)
		for k := range max(len(a.r), len(b.r)) {
			eq := c.compare(shaderir.EqualOp, scalar, a.at(k), b.at(k))
			if all >= 0 {
				eq = c.op(opAndU, all, eq)
			}
			all = eq
		}
		if op == shaderir.VectorNotEqualOp {
			all = c.op(opNot, all)
		}
		return softVal{t: boolean, r: []int32{all}}
	}
	if a.t.IsMatrix() != b.t.IsMatrix() || a.t.IsMatrix() && a.t.Main != b.t.Main || a.t.Main == shaderir.Struct || a.t.Main == shaderir.Array {
		refuse("operator %d of %v and %v", op, a.t, b.t)
	}
	if len(a.r) != len(b.r) && len(a.r) != 1 && len(b.r) != 1 {
		refuse("operator %d of %v and %v", op, a.t, b.t)
	}
	var with softOp
	signed := scalar == shaderir.Int
	pick := func(i, u softOp) softOp {
		if signed {
			return i
		}
		return u
	}
	switch {
	case scalar == shaderir.Float:
		with = map[shaderir.Op]softOp{shaderir.Add: opAddF, shaderir.Sub: opSubF, shaderir.ComponentWiseMul: opMulF, shaderir.Div: opDivF}[op]
	case scalar == shaderir.Int || scalar == shaderir.Uint:
		with = map[shaderir.Op]softOp{
			shaderir.Add: opAddU, shaderir.Sub: opSubU, shaderir.ComponentWiseMul: opMulU,
			shaderir.Div: pick(opDivI, opDivU), shaderir.ModOp: pick(opModI, opModU),
			shaderir.And: opAndU, shaderir.Or: opOrU, shaderir.Xor: opXorU,
		}[op]
	}
	if with == opNone {
		refuse("operator %d of %v", op, a.t)
	}
	return c.each(a, b, func(x, y int32) int32 { return c.op(with, x, y) })
}

// products returns the sum of xs' and ys' products, in order.
func (c *softCompiler) products(xs, ys []int32) int32 {
	var sum int32
	k := 0
	switch {
	case len(xs) >= 3:
		sum, k = c.op(opDot3F, xs[0], ys[0], xs[1], ys[1], xs[2], ys[2]), 3
	case len(xs) == 2:
		sum, k = c.op(opDot2F, xs[0], ys[0], xs[1], ys[1]), 2
	default:
		sum = c.f32(0)
	}
	for ; k < len(xs); k++ {
		sum = c.op(opMaddF, xs[k], ys[k], sum)
	}
	return sum
}

func (c *softCompiler) matMul(a, b softVal) softVal {
	a, b = c.as(a, shaderir.Float), c.as(b, shaderir.Float)
	row := func(m softVal, r int) (out []int32) {
		for col := range m.t.MatrixCols() {
			out = append(out, m.r[col*m.t.MatrixRows()+r])
		}
		return out
	}
	column := func(m softVal, col int) []int32 {
		rows := m.t.MatrixRows()
		return m.r[col*rows : (col+1)*rows]
	}
	switch {
	case a.t.IsMatrix() && b.t.IsMatrix():
		if a.t.MatrixCols() != b.t.MatrixRows() {
			refuse("%v times %v", a.t, b.t)
		}
		out := softVal{t: scalarType(shaderir.MatrixOf(b.t.MatrixCols(), a.t.MatrixRows()))}
		for col := range b.t.MatrixCols() {
			for r := range a.t.MatrixRows() {
				out.r = append(out.r, c.products(row(a, r), column(b, col)))
			}
		}
		return out
	case a.t.IsMatrix() && len(b.r) > 1:
		if a.t.MatrixCols() != len(b.r) {
			refuse("%v times %v", a.t, b.t)
		}
		out := softVal{t: vectorType(shaderir.Float, a.t.MatrixRows())}
		for r := range a.t.MatrixRows() {
			out.r = append(out.r, c.products(row(a, r), b.r))
		}
		return out
	case b.t.IsMatrix() && len(a.r) > 1:
		if b.t.MatrixRows() != len(a.r) {
			refuse("%v times %v", a.t, b.t)
		}
		out := softVal{t: vectorType(shaderir.Float, b.t.MatrixCols())}
		for col := range b.t.MatrixCols() {
			out.r = append(out.r, c.products(a.r, column(b, col)))
		}
		return out
	case b.t.IsMatrix():
		a, b = b, a
	}
	return c.each(a, b, func(x, y int32) int32 { return c.op(opMulF, x, y) })
}

func (c *softCompiler) choose(cond, x, y int32) int32 {
	if x == y {
		return x
	}
	if c.regs[x].file == 'f' {
		return c.op(opSelF, cond, x, y)
	}
	return c.op(opSelU, cond, x, y)
}

// selection lowers a choice between two values, computing both where that is cheap and has no effects.
func (c *softCompiler) selection(e *shaderir.Expr) softVal {
	cond := c.as(c.expr(&e.Exprs[0]), shaderir.Bool).r[0]
	if k := c.regs[cond]; k.known {
		if k.bits != 0 {
			return c.expr(&e.Exprs[1])
		}
		return c.expr(&e.Exprs[2])
	}
	m := c.mark()
	x := c.expr(&e.Exprs[1])
	y := c.expr(&e.Exprs[2])
	if x.t.Scalar() != y.t.Scalar() {
		x, y = c.match(x, y)
	}
	if !x.t.Equal(&y.t) {
		refuse("a choice of %v or %v", x.t, y.t)
	}
	if cost, ok := c.movable(c.code[m.code:]); ok && c.live && cost <= softBranchCost {
		out := softVal{t: x.t}
		for k := range x.r {
			out.r = append(out.r, c.choose(cond, x.r[k], y.r[k]))
		}
		return out
	}
	t := x.t
	c.reset(m)
	r := c.variable(c.zero(t))
	c.branch(cond, func() { c.store(r, c.expr(&e.Exprs[1])) }, func() { c.store(r, c.expr(&e.Exprs[2])) })
	out := c.load(r)
	c.env = c.env[:r.base]
	return out
}

// part lowers a component, element or field of a value that is no variable's.
func (c *softCompiler) part(e *shaderir.Expr) softVal {
	v := c.expr(&e.Exprs[0])
	if e.Type == shaderir.FieldSelector && e.Exprs[1].Type == shaderir.SwizzlingExpr {
		ks := swizzleOf(e.Exprs[1].Swizzling, v.t)
		out := softVal{t: vectorType(v.t.Scalar(), len(ks))}
		for _, k := range ks {
			out.r = append(out.r, v.r[k])
		}
		return out
	}
	r := c.variable(v)
	if e.Type == shaderir.Index {
		r = c.indexOf(r, c.expr(&e.Exprs[1]))
	} else {
		k := e.Exprs[1].Index
		if v.t.Main != shaderir.Struct || k < 0 || k >= len(v.t.Sub) {
			refuse("a field of %v", v.t)
		}
		for _, sub := range v.t.Sub[:k] {
			r.base += softScalars(sub)
		}
		r.t = v.t.Sub[k]
	}
	out := c.load(r)
	c.env = c.env[:len(c.env)-len(v.r)]
	return out
}

// softFloatFuncs are the builtins that compute each component of a float vector from one, two or three others' in the order of their arguments.
var softFloatFuncs = map[shaderir.BuiltinFunc]softOp{
	shaderir.Sin: opSinF, shaderir.Cos: opCosF, shaderir.Tan: opTanF, shaderir.Asin: opAsinF, shaderir.Acos: opAcosF, shaderir.Atan: opAtanF,
	shaderir.Exp: opExpF, shaderir.Exp2: opExp2F, shaderir.Log: opLogF, shaderir.Log2: opLog2F,
	shaderir.Sinh: opSinhF, shaderir.Cosh: opCoshF, shaderir.Tanh: opTanhF,
	shaderir.Sqrt: opSqrtF, shaderir.Inversesqrt: opInvSqrtF,
	shaderir.Floor: opFloorF, shaderir.Ceil: opCeilF, shaderir.Fract: opFractF, shaderir.Trunc: opTruncF, shaderir.RoundEven: opRoundF,
	shaderir.Abs: opAbsF, shaderir.Sign: opSignF,
	shaderir.Atan2: opAtan2F, shaderir.Pow: opPowF, shaderir.Mod: opModF, shaderir.Step: opStepF, shaderir.Min: opMinF, shaderir.Max: opMaxF,
	shaderir.Clamp: opClampF, shaderir.Mix: opMixF,
}

// softIntFuncs are those for integers, signed and unsigned.
var softIntFuncs = map[shaderir.BuiltinFunc][2]softOp{
	shaderir.Abs: {opAbsI, opNone}, shaderir.Sign: {opSignI, opNone}, shaderir.Min: {opMinI, opMinU}, shaderir.Max: {opMaxI, opMaxU},
}

// softConstructors are the types that constructors make.
var softConstructors = map[shaderir.BuiltinFunc]shaderir.BasicType{
	shaderir.FloatF: shaderir.Float, shaderir.IntF: shaderir.Int, shaderir.UintF: shaderir.Uint,
	shaderir.Vec2F: shaderir.Vec2, shaderir.Vec3F: shaderir.Vec3, shaderir.Vec4F: shaderir.Vec4,
	shaderir.IVec2F: shaderir.IVec2, shaderir.IVec3F: shaderir.IVec3, shaderir.IVec4F: shaderir.IVec4,
	shaderir.UVec2F: shaderir.UVec2, shaderir.UVec3F: shaderir.UVec3, shaderir.UVec4F: shaderir.UVec4,
	shaderir.Mat2F: shaderir.Mat2, shaderir.Mat3F: shaderir.Mat3, shaderir.Mat4F: shaderir.Mat4,
	shaderir.Mat2x3F: shaderir.Mat2x3, shaderir.Mat2x4F: shaderir.Mat2x4, shaderir.Mat3x2F: shaderir.Mat3x2,
	shaderir.Mat3x4F: shaderir.Mat3x4, shaderir.Mat4x2F: shaderir.Mat4x2, shaderir.Mat4x3F: shaderir.Mat4x3,
}

// construct lowers a constructor of t.
func (c *softCompiler) construct(t shaderir.Type, args []softVal) softVal {
	out := c.zero(t)
	if t.IsMatrix() && len(args) == 1 && args[0].t.IsMatrix() {
		src := args[0]
		for col := range min(t.MatrixCols(), src.t.MatrixCols()) {
			for row := range min(t.MatrixRows(), src.t.MatrixRows()) {
				out.r[col*t.MatrixRows()+row] = src.r[col*src.t.MatrixRows()+row]
			}
		}
		return out
	}
	var all []int32
	for _, a := range args {
		if a.t.IsMatrix() || a.t.Main == shaderir.Struct || a.t.Main == shaderir.Array {
			refuse("%v made of %v", t, a.t)
		}
		if t.IsMatrix() {
			a = c.as(a, shaderir.Float)
		}
		for _, r := range a.r {
			all = append(all, c.convert(r, a.t.Scalar(), t.Scalar()))
		}
	}
	if len(all) == 1 && !t.IsMatrix() {
		for k := range out.r {
			out.r[k] = all[0]
		}
		return out
	}
	copy(out.r, all)
	return out
}

func (c *softCompiler) builtin(e *shaderir.Expr, fn shaderir.BuiltinFunc) softVal {
	switch fn {
	case shaderir.TextureSample, shaderir.TextureSampleLevel, shaderir.TextureSampleBias, shaderir.TextureSampleGrad,
		shaderir.TextureSampleCompare, shaderir.TextureSampleCompareLevel, shaderir.TextureLoad, shaderir.TextureDimensions, shaderir.TextureStore:
		return c.texture(e, fn)
	case shaderir.ArrayLength:
		r, ok := c.ref(&e.Exprs[1])
		if !ok || !r.mem || r.none || r.addr >= 0 || r.t.Main != shaderir.Array {
			refuse("the length of no array of a buffer")
		}
		i := blankIns(opArrayLen)
		i.x, i.y, i.e = r.slot, bufOffset(r.off), int32(r.t.Sub[0].StorageStride())
		return softVal{t: scalarType(shaderir.Uint), r: []int32{c.emit(i)}}
	case shaderir.WorkgroupBarrier, shaderir.StorageBarrier:
		c.push(blankIns(opBarrier))
		return softVal{}
	case shaderir.AtomicLoad, shaderir.AtomicStore, shaderir.AtomicAdd, shaderir.AtomicSub,
		shaderir.AtomicMax, shaderir.AtomicMin, shaderir.AtomicAnd, shaderir.AtomicOr,
		shaderir.AtomicXor, shaderir.AtomicExchange, shaderir.AtomicCompareExchangeWeak:
		return c.atomic(e, fn)
	}
	args := make([]softVal, len(e.Exprs)-1)
	for i := range args {
		args[i] = c.expr(&e.Exprs[1+i])
	}
	if t, ok := softConstructors[fn]; ok {
		return c.construct(scalarType(t), args)
	}
	need := func(n int) {
		if len(args) != n {
			refuse("%s of %d arguments", fn, len(args))
		}
	}
	float := scalarType(shaderir.Float)
	floats := func(n int) {
		need(n)
		for i := range args {
			if args[i] = c.as(args[i], shaderir.Float); args[i].t.IsMatrix() {
				refuse("%s of %v", fn, args[i].t)
			}
		}
	}
	// over lowers an instruction for each component of the arguments in the order given, which take the shape of the widest.
	over := func(op softOp, order ...int) softVal {
		n := 1
		for _, a := range args {
			n = max(n, len(a.r))
		}
		out := softVal{t: vectorType(args[0].t.Scalar(), n)}
		regs := make([]int32, len(order))
		for k := range n {
			for i, a := range order {
				regs[i] = args[a].at(k)
			}
			out.r = append(out.r, c.op(op, regs...))
		}
		return out
	}
	same := func(a, b softVal) {
		if len(a.r) != len(b.r) {
			refuse("%s of %v and %v", fn, a.t, b.t)
		}
	}
	switch fn {
	case shaderir.Abs, shaderir.Sign, shaderir.Min, shaderir.Max, shaderir.Clamp:
		// These take integers too.
		scalar := shaderir.Float
		for _, a := range args {
			if s := a.t.Scalar(); s == shaderir.Float {
				scalar = s
				break
			} else if s == shaderir.Int || s == shaderir.Uint {
				scalar = s
			}
		}
		if scalar == shaderir.Float {
			break
		}
		for i := range args {
			args[i] = c.as(args[i], scalar)
		}
		at := 0
		if scalar == shaderir.Uint {
			at = 1
		}
		if fn == shaderir.Clamp {
			need(3)
			lo := over(softIntFuncs[shaderir.Max][at], 0, 1)
			args = []softVal{lo, args[2]}
			return over(softIntFuncs[shaderir.Min][at], 0, 1)
		}
		op := softIntFuncs[fn][at]
		if op == opNone {
			if fn != shaderir.Abs {
				refuse("%s of %v", fn, args[0].t)
			}
			return args[0]
		}
		need(len(softOps[op].src))
		if len(args) == 2 {
			return over(op, 0, 1)
		}
		return over(op, 0)
	case shaderir.Smoothstep:
		floats(3)
		return over(opSmoothF, 2, 0, 1)
	case shaderir.Radians, shaderir.Degrees:
		floats(1)
		by := c.f32(math.Pi / 180)
		if fn == shaderir.Degrees {
			by = c.f32(180 / math.Pi)
		}
		return c.each(args[0], softVal{t: float, r: []int32{by}}, func(x, y int32) int32 { return c.op(opMulF, x, y) })
	case shaderir.Dot:
		floats(2)
		same(args[0], args[1])
		return softVal{t: float, r: []int32{c.products(args[0].r, args[1].r)}}
	case shaderir.Length:
		floats(1)
		return softVal{t: float, r: []int32{c.op(opSqrtF, c.products(args[0].r, args[0].r))}}
	case shaderir.Distance:
		floats(2)
		same(args[0], args[1])
		d := c.each(args[0], args[1], func(x, y int32) int32 { return c.op(opSubF, x, y) })
		return softVal{t: float, r: []int32{c.op(opSqrtF, c.products(d.r, d.r))}}
	case shaderir.Normalize:
		floats(1)
		inv := c.op(opInvLenF, c.products(args[0].r, args[0].r))
		return c.each(args[0], softVal{t: float, r: []int32{inv}}, func(x, y int32) int32 { return c.op(opMulF, x, y) })
	case shaderir.Cross:
		floats(2)
		a, b := args[0], args[1]
		if len(a.r) != 3 || len(b.r) != 3 {
			refuse("cross of %v and %v", a.t, b.t)
		}
		of := func(i, j int) int32 { return c.op(opCrossF, a.r[i], b.r[j], a.r[j], b.r[i]) }
		return softVal{t: scalarType(shaderir.Vec3), r: []int32{of(1, 2), of(2, 0), of(0, 1)}}
	case shaderir.Reflect:
		floats(2)
		same(args[0], args[1])
		d := c.products(args[0].r, args[1].r)
		return c.each(args[0], args[1], func(x, y int32) int32 { return c.op(opReflectF, x, d, y) })
	case shaderir.Faceforward:
		floats(3)
		same(args[0], args[1])
		same(args[0], args[2])
		back := c.op(opLtF, c.products(args[2].r, args[1].r), c.f32(0))
		out := softVal{t: args[0].t}
		for _, r := range args[0].r {
			out.r = append(out.r, c.choose(back, r, c.op(opNegF, r)))
		}
		return out
	case shaderir.Refract:
		floats(3)
		same(args[0], args[1])
		eta := args[2].r[0]
		d := c.products(args[1].r, args[0].r)
		k := c.op(opRefractK, eta, d)
		none := c.op(opLtF, k, c.f32(0))
		scale := c.op(opRefractS, eta, d, k)
		return c.each(args[0], args[1], func(x, y int32) int32 {
			return c.choose(none, c.f32(0), c.op(opCrossF, eta, x, scale, y))
		})
	case shaderir.Transpose:
		need(1)
		m := args[0]
		if !m.t.IsMatrix() {
			refuse("transpose of %v", m.t)
		}
		cols, rows := m.t.MatrixCols(), m.t.MatrixRows()
		out := softVal{t: scalarType(shaderir.MatrixOf(rows, cols)), r: make([]int32, len(m.r))}
		for col := range cols {
			for row := range rows {
				out.r[row*cols+col] = m.r[col*rows+row]
			}
		}
		return out
	case shaderir.Determinant:
		need(1)
		m := args[0].r
		switch args[0].t.Main {
		case shaderir.Mat2:
			return softVal{t: float, r: []int32{c.op(opCrossF, m[0], m[3], m[2], m[1])}}
		case shaderir.Mat3, shaderir.Mat4:
			i := blankIns(opDet)
			i.x = c.list(m)
			return softVal{t: float, r: []int32{c.emit(i)}}
		}
		refuse("determinant of %v", args[0].t)
	case shaderir.Dfdx, shaderir.Dfdy, shaderir.Fwidth,
		shaderir.DfdxCoarse, shaderir.DfdyCoarse, shaderir.FwidthCoarse,
		shaderir.DfdxFine, shaderir.DfdyFine, shaderir.FwidthFine:
		// The front end accepts a derivative or implicit-LOD sample only where control flow is uniform, so the lanes of a quad that still shade all take it, and the tree walker's wait at the same one.
		floats(1)
		out := softVal{t: args[0].t}
		for _, r := range args[0].r {
			i := blankIns(opDeriv)
			i.a, i.n = r, softDerivs[fn]
			i.d = c.reg('f', false)
			c.push(i)
			out.r = append(out.r, i.d)
		}
		return out
	case shaderir.FloatBitsToInt, shaderir.FloatBitsToUint:
		floats(1)
		to := shaderir.Int
		if fn == shaderir.FloatBitsToUint {
			to = shaderir.Uint
		}
		out := softVal{t: vectorType(to, len(args[0].r))}
		for _, r := range args[0].r {
			out.r = append(out.r, c.op(opFBits, r))
		}
		return out
	case shaderir.IntBitsToFloat, shaderir.UintBitsToFloat:
		need(1)
		from := shaderir.Int
		if fn == shaderir.UintBitsToFloat {
			from = shaderir.Uint
		}
		args[0] = c.as(args[0], from)
		out := softVal{t: vectorType(shaderir.Float, len(args[0].r))}
		for _, r := range args[0].r {
			out.r = append(out.r, c.op(opUBits, r))
		}
		return out
	}
	op, ok := softFloatFuncs[fn]
	if !ok {
		refuse("%s", fn)
	}
	floats(len(softOps[op].src))
	return over(op, []int{0, 1, 2}[:len(args)]...)
}

// softDerivs are the n of opDeriv that each derivative takes.
var softDerivs = map[shaderir.BuiltinFunc]uint8{
	shaderir.Dfdx: softDerivX, shaderir.DfdxFine: softDerivX, shaderir.DfdxCoarse: softDerivX | softDerivCoarse,
	shaderir.Dfdy: softDerivY, shaderir.DfdyFine: softDerivY, shaderir.DfdyCoarse: softDerivY | softDerivCoarse,
	shaderir.Fwidth: softDerivX | softDerivY, shaderir.FwidthFine: softDerivX | softDerivY, shaderir.FwidthCoarse: softDerivX | softDerivY | softDerivCoarse,
}

func (c *softCompiler) atomic(e *shaderir.Expr, fn shaderir.BuiltinFunc) softVal {
	r, ok := c.ref(&e.Exprs[1])
	if !ok || !r.mem || !r.t.IsAtomic() {
		refuse("an atomic of no buffer")
	}
	scalar := r.t.AtomicScalar()
	t := scalarType(scalar)
	a := softAtomic{fn: fn, signed: scalar == shaderir.Int, val: -1, val2: -1, changed: -1}
	if len(e.Exprs) > 2 {
		a.val = c.as(c.expr(&e.Exprs[2]), scalar).r[0]
	}
	if len(e.Exprs) > 3 {
		a.val2 = c.as(c.expr(&e.Exprs[3]), scalar).r[0]
	}
	var out softVal
	i := blankIns(opAtomic)
	switch fn {
	case shaderir.AtomicStore:
	case shaderir.AtomicCompareExchangeWeak:
		i.d, a.changed = c.reg('u', false), c.reg('u', false)
		out = softVal{t: shaderir.AtomicCompareExchangeResultType(scalar), r: []int32{i.d, a.changed}}
	default:
		i.d = c.reg('u', false)
		out = softVal{t: t, r: []int32{i.d}}
	}
	if r.none || !r.writable {
		if fn == shaderir.AtomicStore {
			return out
		}
		return c.zero(out.t)
	}
	i.a, i.x, i.y, i.c = r.addr, r.slot, bufOffset(r.off), int32(len(c.out.atomics))
	c.out.atomics = append(c.out.atomics, a)
	c.push(i)
	return out
}

// handle returns the binding that a texture or sampler argument names, which calls pass on as a constant.
func (c *softCompiler) handle(e *shaderir.Expr) int {
	v := c.expr(e)
	if !v.t.IsTexture() && !v.t.IsSampler() || !c.regs[v.r[0]].known {
		refuse("a texture chosen when the shader runs")
	}
	i := int(c.regs[v.r[0]].bits) - 1
	if i < 0 || i >= len(c.p.Bindings) {
		refuse("an unknown texture")
	}
	return i
}

func (c *softCompiler) texture(e *shaderir.Expr, fn shaderir.BuiltinFunc) softVal {
	none := [3]int32{-1, -1, -1}
	t := softTexAccess{fn: fn, samp: -1, coord: none, args: none, ddx: none, ddy: none, off: none, val: [4]int32{-1, -1, -1, -1}, out: [4]int32{-1, -1, -1, -1}}
	args := e.Exprs[1:]
	next := func() (softVal, bool) {
		if len(args) == 0 {
			return softVal{}, false
		}
		v := c.expr(&args[0])
		args = args[1:]
		return v, true
	}
	three := func(dst *[3]int32, v softVal) {
		if len(v.r) > 3 {
			refuse("%s at %v", fn, v.t)
		}
		copy(dst[:], v.r)
	}
	arg := func(k int, v softVal) {
		if s := v.t.Scalar(); len(v.r) != 1 || s == shaderir.Bool {
			refuse("%s with %v", fn, v.t)
		}
		t.args[k], t.argKinds[k] = v.r[0], v.t.Scalar()
	}
	if len(args) == 0 {
		refuse("%s of no texture", fn)
	}
	t.tex = int32(c.handle(&args[0]))
	args = args[1:]
	kind := c.p.Bindings[t.tex].Type
	array, is3D := kind.Main == shaderir.Texture2DArray, kind.Main == shaderir.Texture3D || kind.Main == shaderir.TextureStorage3D
	op, result := opSample, scalarType(shaderir.Vec4)
	if kind.Main == shaderir.TextureDepth2D {
		result = scalarType(shaderir.Float)
	}
	switch fn {
	case shaderir.TextureDimensions:
		op, result = opTexSize, scalarType(shaderir.UVec2)
		if is3D {
			result = scalarType(shaderir.UVec3)
		}
		if v, ok := next(); ok {
			arg(0, v)
		}
	case shaderir.TextureLoad, shaderir.TextureStore:
		v, _ := next()
		if !v.t.IsInteger() {
			refuse("%s at %v", fn, v.t)
		}
		three(&t.coord, v)
		t.coordKind = v.t.Scalar()
		if fn == shaderir.TextureStore {
			op = opTexStore
			v, _ := next()
			if v = c.as(v, shaderir.Float); len(v.r) != 4 {
				refuse("%s of %v", fn, v.t)
			}
			copy(t.val[:], v.r)
			break
		}
		op = opTexLoad
		for k := range 2 {
			if v, ok := next(); ok {
				arg(k, v)
			}
		}
	default:
		if len(args) == 0 {
			refuse("%s of no sampler", fn)
		}
		t.samp = int32(c.handle(&args[0]))
		args = args[1:]
		v, _ := next()
		three(&t.coord, c.as(v, shaderir.Float))
		if fn == shaderir.TextureSampleCompare || fn == shaderir.TextureSampleCompareLevel {
			result = scalarType(shaderir.Float)
			v, _ := next()
			arg(0, c.as(v, shaderir.Float))
		} else {
			k := 0
			if array {
				v, _ := next()
				arg(0, v)
				k = 1
			}
			switch fn {
			case shaderir.TextureSampleLevel, shaderir.TextureSampleBias:
				v, _ := next()
				arg(k, v)
			case shaderir.TextureSampleGrad:
				v, _ := next()
				three(&t.ddx, c.as(v, shaderir.Float))
				v, _ = next()
				three(&t.ddy, c.as(v, shaderir.Float))
			}
		}
		if v, ok := next(); ok {
			if v.t.Scalar() != shaderir.Int {
				refuse("%s with offset %v", fn, v.t)
			}
			three(&t.off, v)
			if is3D && len(v.r) != 3 || !is3D && len(v.r) != 2 {
				refuse("%s with offset %v", fn, v.t)
			}
		}
	}
	if len(args) > 0 {
		refuse("%s with more arguments", fn)
	}
	i := blankIns(op)
	i.x = int32(len(c.out.texs))
	if fn == shaderir.TextureStore {
		c.out.texs = append(c.out.texs, t)
		c.push(i)
		return softVal{}
	}
	out := softVal{t: result}
	for k := range softScalars(result) {
		t.out[k] = c.reg(fileOf(result.Scalar()), false)
		out.r = append(out.r, t.out[k])
	}
	c.out.texs = append(c.out.texs, t)
	c.push(i)
	return out
}
