// Copyright 2020 The Ebiten Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Modified by the MyGo contributors: uint and uvecN, and dynamic loops.

// Package shaderir offers intermediate representation for shader programs,
// forked from Ebitengine with package shader (see its documentation).
package shaderir

import (
	"bytes"
	"encoding/base32"
	"fmt"
	"go/token"
	"hash/fnv"
	"slices"
	"strings"
)

type SourceID [16]byte

func CalcSourceID(source []byte) SourceID {
	h := fnv.New128a()
	_, _ = h.Write(bytes.TrimSpace(source))

	var hash SourceID
	h.Sum(hash[:0])
	return hash
}

var base32Lower = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

func (s SourceID) String() string {
	var buf [26]byte
	base32Lower.Encode(buf[:], s[:])
	return string(buf[:])
}

// ParseSourceID parses a base32 string returned by [SourceID.String] back into a SourceID.
func ParseSourceID(str string) (SourceID, error) {
	if len(str) != 26 {
		return SourceID{}, fmt.Errorf("shaderir: invalid SourceID string: %q", str)
	}
	var lower [26]byte
	for i := range 26 {
		c := str[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lower[i] = c
	}
	var id SourceID
	n, err := base32Lower.Decode(id[:], lower[:])
	if err != nil {
		return SourceID{}, err
	}
	if n != len(id) {
		return SourceID{}, fmt.Errorf("shaderir: invalid SourceID string: %q", str)
	}
	return id, nil
}

type Program struct {
	UniformNames []string
	Uniforms     []Type
	Privates     []Type
	Workgroups   []Type
	TextureCount int
	Attributes   []Type
	Varyings     []Type
	Funcs        []Func
	VertexFunc   VertexFunc
	FragmentFunc FragmentFunc
	ComputeFunc  ComputeFunc

	// GPU pipeline metadata (docs/architecture/gpu.md). Left empty for legacy
	// fragment-only shaders so existing FragmentLibrary paths stay unchanged.
	AttributeMeta      []StageIO
	VaryingMeta        []StageIO
	FragmentOutputs    []Type
	FragmentOutputMeta []StageIO
	FragmentVoid       bool
	Bindings           []Binding
	VertexEntry        string
	FragmentEntry      string
	ComputeEntry       string

	SourceID SourceID

	// FragmentSource is the Kage source the program was compiled from, or nil if it was not built from
	// Kage source.
	FragmentSource []byte

	uniformFactors []uint32

	// rayQuery is UsesRayQuery's answer when rayQueryOf is this Program, which MemoizeRayQuery sets; a copy has another address, so it never inherits a stale answer.
	rayQuery   bool
	rayQueryOf *Program
}

type Func struct {
	Index     int
	InParams  []Type
	OutParams []Type
	Return    Type
	Block     *Block
}

// VertexFunc takes pseudo params, and the number is len(attributes) + len(varyings) + 1.
// If 0 <= index < len(attributes), the params are in-params and represent attribute variables.
// If index == len(attributes), the param is an out-param and represents the position in vec4 (gl_Position in GLSL)
// If len(attributes) + 1 <= index < len(attributes) + len(varyings) + 1, the params are out-params and represent
// varying variables.
type VertexFunc struct {
	Block *Block
}

// FragmentFunc takes pseudo params, and the number is len(varyings) + 1.
// If index == 0, the param represents the coordinate of the fragment (gl_FragCoord in GLSL).
// If 0 < index <= len(varyings), the param represents (index-1)th varying variable.
type FragmentFunc struct {
	Block *Block
}

// ComputeFunc holds a @compute entry point with its @workgroup_size(X, Y, Z) and body block.
type ComputeFunc struct {
	WorkgroupSize [3]uint32
	Block         *Block
}

type Block struct {
	LocalVars           []Type
	LocalVarIndexOffset int
	Stmts               []Stmt
}

// Stmt is a statement. A For loop's counter starts from ForInit and runs
// while it compares with ForEnd as ForOp says, ForDelta at a time; where
// the compiler made it, Exprs holds the start and the end as expressions,
// which need not be constants (MyGo's), and ForInit and ForEnd are none
// for those that are not.
type Stmt struct {
	Type        StmtType
	Exprs       []Expr
	Blocks      []*Block
	ForVarType  Type
	ForVarIndex int
	ForInit     Const
	ForEnd      Const
	ForOp       Op
	ForDelta    Const
	InitIndex   int
}

// IsForeverLoop reports whether s is a For loop encoding an unconditional loop
// (init=0, end=0, op=>=, delta=1, counter unreferenced in body), as emitted by
// the WGSL front end for loop, while, and non-canonical for statements.
func (s *Stmt) IsForeverLoop() bool {
	if s.Type != For || s.ForVarType.Main != Int || s.ForOp != GreaterThanEqualOp || len(s.Blocks) != 1 {
		return false
	}
	if !constIntEquals(s.ForDelta, 1) {
		return false
	}
	if len(s.Exprs) >= 2 {
		if s.Exprs[0].Type != NumberExpr || s.Exprs[1].Type != NumberExpr ||
			!constIntEquals(s.Exprs[0].Const, 0) || !constIntEquals(s.Exprs[1].Const, 0) {
			return false
		}
	} else if !constIntEquals(s.ForInit, 0) || !constIntEquals(s.ForEnd, 0) {
		return false
	}
	return !blockUsesLocal(s.Blocks[0], s.ForVarIndex)
}

func constIntEquals(v Const, want int64) bool {
	n, ok := v.Int64()
	return ok && n == want
}

func blockUsesLocal(b *Block, idx int) bool {
	if b == nil {
		return false
	}
	for i := range b.Stmts {
		st := &b.Stmts[i]
		if st.Type == Init && st.InitIndex == idx {
			return true
		}
		if st.Type == For && st.ForVarIndex == idx {
			return true
		}
		for j := range st.Exprs {
			if exprUsesLocal(&st.Exprs[j], idx) {
				return true
			}
		}
		for _, sub := range st.Blocks {
			if blockUsesLocal(sub, idx) {
				return true
			}
		}
	}
	return false
}

func exprUsesLocal(e *Expr, idx int) bool {
	if e.Type == LocalVariable && e.Index == idx {
		return true
	}
	for i := range e.Exprs {
		if exprUsesLocal(&e.Exprs[i], idx) {
			return true
		}
	}
	return false
}

type StmtType int

const (
	ExprStmt StmtType = iota
	BlockStmt
	Assign
	Init
	If
	For
	Continue
	Break
	Return
	Discard
)

type Expr struct {
	Type        ExprType
	Exprs       []Expr
	Const       Const
	BuiltinFunc BuiltinFunc
	// Swizzling is spelled in the xyzw set regardless of [Expr.SwizzlingSet].
	Swizzling    string
	SwizzlingSet SwizzlingSet
	Index        int
	Op           Op

	// Unsigned marks an expression of type uint or uvecN, as the compiler
	// infers it: a constant of it is written as one (1u), which GLSL ES
	// needs, as it converts no int to uint.
	Unsigned bool

	// Untyped marks an integer expression that is not a constant but takes
	// the type of its context, as in Go: a shift of an untyped constant by
	// a count that is not one, and operations of such shifts with untyped
	// constants. Its type is int where the context gives none.
	Untyped bool

	// StructType carries the struct type for a StructConstruct expression.
	StructType *Type
	// CastType carries the target type of a bitcast call, for writers
	// whose bitcast spells the target (WGSL bitcast<T>); nil otherwise.
	CastType *Type
}

type ExprType int

const (
	Blank ExprType = iota
	NumberExpr
	UniformVariable
	TextureVariable
	LocalVariable
	StructMember
	BuiltinFuncExpr
	SwizzlingExpr
	FunctionExpr
	Unary
	Binary
	Selection
	Call
	FieldSelector
	Index
	// Added by NSGo for 3D GPU pipelines (docs/architecture/gpu.md).
	BindingVariable
	BuiltinInput
	StructConstruct
	PrivateVariable
	WorkgroupVariable
)

type Op int

const (
	Add Op = iota
	Sub
	NotOp
	ComplementOp
	ComponentWiseMul
	MatrixMul
	Div
	ModOp
	LeftShift
	RightShift
	LessThanOp
	LessThanEqualOp
	GreaterThanOp
	GreaterThanEqualOp
	EqualOp
	NotEqualOp
	VectorEqualOp
	VectorNotEqualOp
	And
	AndNot
	Xor
	Or
	AndAnd
	OrOr
)

func OpFromToken(t token.Token, lhs, rhs Type) (Op, bool) {
	switch t {
	case token.ADD:
		return Add, true
	case token.SUB:
		return Sub, true
	case token.NOT:
		return NotOp, true
	case token.MUL:
		if lhs.IsMatrix() || rhs.IsMatrix() {
			return MatrixMul, true
		}
		return ComponentWiseMul, true
	case token.QUO:
		return Div, true
	case token.QUO_ASSIGN:
		// QUO_ASSIGN indicates an integer division.
		// https://pkg.go.dev/go/constant/#BinaryOp
		return Div, true
	case token.REM:
		return ModOp, true
	case token.SHL:
		return LeftShift, true
	case token.SHR:
		return RightShift, true
	case token.LSS:
		return LessThanOp, true
	case token.LEQ:
		return LessThanEqualOp, true
	case token.GTR:
		return GreaterThanOp, true
	case token.GEQ:
		return GreaterThanEqualOp, true
	case token.EQL:
		if lhs.IsFloatVector() || lhs.IsIntegerVector() || rhs.IsFloatVector() || rhs.IsIntegerVector() {
			return VectorEqualOp, true
		}
		return EqualOp, true
	case token.NEQ:
		if lhs.IsFloatVector() || lhs.IsIntegerVector() || rhs.IsFloatVector() || rhs.IsIntegerVector() {
			return VectorNotEqualOp, true
		}
		return NotEqualOp, true
	case token.AND:
		return And, true
	case token.AND_NOT:
		return AndNot, true
	case token.XOR:
		return Xor, true
	case token.OR:
		return Or, true
	case token.LAND:
		return AndAnd, true
	case token.LOR:
		return OrOr, true
	}
	return 0, false
}

type BuiltinFunc string

const (
	Len         BuiltinFunc = "len"
	Cap         BuiltinFunc = "cap"
	BoolF       BuiltinFunc = "bool"
	IntF        BuiltinFunc = "int"
	FloatF      BuiltinFunc = "float"
	Vec2F       BuiltinFunc = "vec2"
	Vec3F       BuiltinFunc = "vec3"
	Vec4F       BuiltinFunc = "vec4"
	IVec2F      BuiltinFunc = "ivec2"
	IVec3F      BuiltinFunc = "ivec3"
	IVec4F      BuiltinFunc = "ivec4"
	UintF       BuiltinFunc = "uint"
	UVec2F      BuiltinFunc = "uvec2"
	UVec3F      BuiltinFunc = "uvec3"
	UVec4F      BuiltinFunc = "uvec4"
	Mat2F       BuiltinFunc = "mat2"
	Mat3F       BuiltinFunc = "mat3"
	Mat4F       BuiltinFunc = "mat4"
	Radians     BuiltinFunc = "radians" // This function is not used yet (#2253)
	Degrees     BuiltinFunc = "degrees" // This function is not used yet (#2253)
	Sin         BuiltinFunc = "sin"
	Cos         BuiltinFunc = "cos"
	Tan         BuiltinFunc = "tan"
	Asin        BuiltinFunc = "asin"
	Acos        BuiltinFunc = "acos"
	Atan        BuiltinFunc = "atan"
	Atan2       BuiltinFunc = "atan2"
	Pow         BuiltinFunc = "pow"
	Exp         BuiltinFunc = "exp"
	Log         BuiltinFunc = "log"
	Exp2        BuiltinFunc = "exp2"
	Log2        BuiltinFunc = "log2"
	Sqrt        BuiltinFunc = "sqrt"
	Inversesqrt BuiltinFunc = "inversesqrt"
	Abs         BuiltinFunc = "abs"
	Sign        BuiltinFunc = "sign"
	Floor       BuiltinFunc = "floor"
	Ceil        BuiltinFunc = "ceil"
	Fract       BuiltinFunc = "fract"
	Mod         BuiltinFunc = "mod"
	Min         BuiltinFunc = "min"
	Max         BuiltinFunc = "max"
	Clamp       BuiltinFunc = "clamp"
	Mix         BuiltinFunc = "mix"
	Step        BuiltinFunc = "step"
	Smoothstep  BuiltinFunc = "smoothstep"
	Length      BuiltinFunc = "length"
	Distance    BuiltinFunc = "distance"
	Dot         BuiltinFunc = "dot"
	Cross       BuiltinFunc = "cross"
	Normalize   BuiltinFunc = "normalize"
	Faceforward BuiltinFunc = "faceforward"
	Reflect     BuiltinFunc = "reflect"
	Refract     BuiltinFunc = "refract"
	Transpose   BuiltinFunc = "transpose"
	Dfdx        BuiltinFunc = "dfdx"
	Dfdy        BuiltinFunc = "dfdy"
	Fwidth      BuiltinFunc = "fwidth"
	DiscardF    BuiltinFunc = "discard"
	TexelAt     BuiltinFunc = "__texelAt"
	FrontFacing BuiltinFunc = "frontfacing"

	// Added by NSGo for WGSL (package shader/wgsl), which Kage does not
	// name: GLSL's names, which the writers map to their languages'.
	Trunc           BuiltinFunc = "trunc"
	RoundEven       BuiltinFunc = "roundEven"
	Sinh            BuiltinFunc = "sinh"
	Cosh            BuiltinFunc = "cosh"
	Tanh            BuiltinFunc = "tanh"
	FloatBitsToInt  BuiltinFunc = "floatBitsToInt"
	FloatBitsToUint BuiltinFunc = "floatBitsToUint"
	IntBitsToFloat  BuiltinFunc = "intBitsToFloat"
	UintBitsToFloat BuiltinFunc = "uintBitsToFloat"
	// WGSL's coarse and fine derivatives: a coarse one may take one difference for a 2x2 quad, a fine one takes its own row's or column's. Dfdx, Dfdy and Fwidth leave the choice to the device.
	DfdxCoarse   BuiltinFunc = "dfdxCoarse"
	DfdyCoarse   BuiltinFunc = "dfdyCoarse"
	FwidthCoarse BuiltinFunc = "fwidthCoarse"
	DfdxFine     BuiltinFunc = "dfdxFine"
	DfdyFine     BuiltinFunc = "dfdyFine"
	FwidthFine   BuiltinFunc = "fwidthFine"
	// Added by NSGo for 3D GPU pipelines (docs/architecture/gpu.md).
	TextureSample             BuiltinFunc = "textureSample"
	TextureSampleLevel        BuiltinFunc = "textureSampleLevel"
	TextureSampleBias         BuiltinFunc = "textureSampleBias"
	TextureSampleGrad         BuiltinFunc = "textureSampleGrad"
	TextureSampleCompare      BuiltinFunc = "textureSampleCompare"
	TextureSampleCompareLevel BuiltinFunc = "textureSampleCompareLevel"
	TextureLoad               BuiltinFunc = "textureLoad"
	TextureDimensions         BuiltinFunc = "textureDimensions"
	TextureStore              BuiltinFunc = "textureStore"
	ArrayLength               BuiltinFunc = "arrayLength"
	WorkgroupBarrier          BuiltinFunc = "workgroupBarrier"
	StorageBarrier            BuiltinFunc = "storageBarrier"
	AtomicLoad                BuiltinFunc = "atomicLoad"
	AtomicStore               BuiltinFunc = "atomicStore"
	AtomicAdd                 BuiltinFunc = "atomicAdd"
	AtomicSub                 BuiltinFunc = "atomicSub"
	AtomicMax                 BuiltinFunc = "atomicMax"
	AtomicMin                 BuiltinFunc = "atomicMin"
	AtomicAnd                 BuiltinFunc = "atomicAnd"
	AtomicOr                  BuiltinFunc = "atomicOr"
	AtomicXor                 BuiltinFunc = "atomicXor"
	AtomicExchange            BuiltinFunc = "atomicExchange"
	AtomicCompareExchangeWeak BuiltinFunc = "atomicCompareExchangeWeak"

	// Ray queries (WGSL ray_query). Each takes the query's variable first, as
	// an lvalue; rayQueryInitialize then takes the acceleration structure and
	// a RayDesc.
	RayQueryInitialize               BuiltinFunc = "rayQueryInitialize"
	RayQueryProceed                  BuiltinFunc = "rayQueryProceed"
	RayQueryConfirmIntersection      BuiltinFunc = "rayQueryConfirmIntersection"
	RayQueryTerminate                BuiltinFunc = "rayQueryTerminate"
	RayQueryGetCommittedIntersection BuiltinFunc = "rayQueryGetCommittedIntersection"
	RayQueryGetCandidateIntersection BuiltinFunc = "rayQueryGetCandidateIntersection"

	// Added by NSGo for WGSL non-square matrices and determinant.
	Mat2x3F     BuiltinFunc = "mat2x3"
	Mat2x4F     BuiltinFunc = "mat2x4"
	Mat3x2F     BuiltinFunc = "mat3x2"
	Mat3x4F     BuiltinFunc = "mat3x4"
	Mat4x2F     BuiltinFunc = "mat4x2"
	Mat4x3F     BuiltinFunc = "mat4x3"
	Determinant BuiltinFunc = "determinant"
)

func ParseBuiltinFunc(str string) (BuiltinFunc, bool) {
	switch BuiltinFunc(str) {
	case Len,
		Cap,
		BoolF,
		IntF,
		FloatF,
		Vec2F,
		Vec3F,
		Vec4F,
		IVec2F,
		IVec3F,
		IVec4F,
		UintF,
		UVec2F,
		UVec3F,
		UVec4F,
		Mat2F,
		Mat3F,
		Mat4F,
		Sin,
		Cos,
		Tan,
		Asin,
		Acos,
		Atan,
		Atan2,
		Pow,
		Exp,
		Log,
		Exp2,
		Log2,
		Sqrt,
		Inversesqrt,
		Abs,
		Sign,
		Floor,
		Ceil,
		Fract,
		Mod,
		Min,
		Max,
		Clamp,
		Mix,
		Step,
		Smoothstep,
		Length,
		Distance,
		Dot,
		Cross,
		Normalize,
		Faceforward,
		Reflect,
		Refract,
		Transpose,
		Dfdx,
		Dfdy,
		Fwidth,
		DiscardF,
		TexelAt,
		FrontFacing:
		return BuiltinFunc(str), true
	}
	return "", false
}

// SwizzlingSet is the naming set of vector components a swizzle is written in.
type SwizzlingSet int

const (
	SwizzlingSetXYZW SwizzlingSet = iota
	SwizzlingSetRGBA
	SwizzlingSetSTPQ
)

// SourceSwizzling returns the swizzle of a [SwizzlingExpr] spelled in [Expr.SwizzlingSet].
func (e Expr) SourceSwizzling() string {
	var names string
	switch e.SwizzlingSet {
	case SwizzlingSetRGBA:
		names = "rgba"
	case SwizzlingSetSTPQ:
		names = "stpq"
	default:
		return e.Swizzling
	}
	return strings.Map(func(r rune) rune {
		if i := strings.IndexRune("xyzw", r); i >= 0 {
			return rune(names[i])
		}
		return r
	}, e.Swizzling)
}

func IsValidSwizzling(s string) bool {
	if len(s) < 1 || 4 < len(s) {
		return false
	}

	const (
		xyzw = "xyzw"
		rgba = "rgba"
		stpq = "stpq"
	)

	switch {
	case strings.IndexByte(xyzw, s[0]) >= 0:
		for _, c := range s {
			if !strings.ContainsRune(xyzw, c) {
				return false
			}
		}
		return true
	case strings.IndexByte(rgba, s[0]) >= 0:
		for _, c := range s {
			if !strings.ContainsRune(rgba, c) {
				return false
			}
		}
		return true
	case strings.IndexByte(stpq, s[0]) >= 0:
		for _, c := range s {
			if !strings.ContainsRune(stpq, c) {
				return false
			}
		}
		return true
	}
	return false
}

func (p *Program) ReachableFuncsFromBlock(block *Block) []*Func {
	if len(p.Funcs) == 0 || block == nil {
		return nil
	}
	indexToFunc := make(map[int]*Func, len(p.Funcs))
	for i := range p.Funcs {
		indexToFunc[p.Funcs[i].Index] = &p.Funcs[i]
	}

	visited := make(map[int]struct{}, len(p.Funcs))
	var indices []int
	var f func(expr *Expr)
	f = func(expr *Expr) {
		if expr.Type != FunctionExpr {
			return
		}
		if _, ok := visited[expr.Index]; ok {
			return
		}
		indices = append(indices, expr.Index)
		visited[expr.Index] = struct{}{}
		walkExprs(f, indexToFunc[expr.Index].Block)
	}
	walkExprs(f, block)

	if len(indices) == 0 {
		return nil
	}
	slices.Sort(indices)

	funcs := make([]*Func, 0, len(indices))
	for _, i := range indices {
		funcs = append(funcs, indexToFunc[i])
	}
	return funcs
}

// AssignedAttributes reports, for each attribute, whether the vertex entry point assigns to the whole attribute or a part of it.
func (p *Program) AssignedAttributes() []bool {
	assigned := make([]bool, len(p.Attributes))
	var walk func(block *Block)
	walk = func(block *Block) {
		if block == nil {
			return
		}
		for _, s := range block.Stmts {
			if s.Type == Assign {
				// Attributes are the first in-params, whose indices are never reused by local variables.
				e := &s.Exprs[0]
				for e.Type == FieldSelector || e.Type == Index {
					e = &e.Exprs[0]
				}
				if e.Type == LocalVariable && e.Index < len(assigned) {
					assigned[e.Index] = true
				}
			}
			for _, b := range s.Blocks {
				walk(b)
			}
		}
	}
	walk(p.VertexFunc.Block)
	return assigned
}

func walkExprs(f func(expr *Expr), block *Block) {
	if block == nil {
		return
	}
	for i := range block.Stmts {
		s := &block.Stmts[i]
		for j := range s.Exprs {
			walkExprsInExpr(f, &s.Exprs[j])
		}
		for _, b := range s.Blocks {
			walkExprs(f, b)
		}
	}
}

func walkExprsInExpr(f func(expr *Expr), expr *Expr) {
	if expr == nil {
		return
	}
	f(expr)
	for i := range expr.Exprs {
		walkExprsInExpr(f, &expr.Exprs[i])
	}
}

func (p *Program) appendReachableUniformVariablesFromBlock(indices []int, block *Block) []int {
	if block == nil {
		return indices
	}
	var indexToFunc map[int]*Func
	if len(p.Funcs) > 0 {
		indexToFunc = make(map[int]*Func, len(p.Funcs))
		for i := range p.Funcs {
			indexToFunc[p.Funcs[i].Index] = &p.Funcs[i]
		}
	}

	visitedFuncs := map[int]struct{}{}
	indicesSet := map[int]struct{}{}
	var f func(expr *Expr)
	f = func(expr *Expr) {
		switch expr.Type {
		case UniformVariable:
			if _, ok := indicesSet[expr.Index]; ok {
				return
			}
			indicesSet[expr.Index] = struct{}{}
			indices = append(indices, expr.Index)
		case FunctionExpr:
			if _, ok := visitedFuncs[expr.Index]; ok {
				return
			}
			visitedFuncs[expr.Index] = struct{}{}
			walkExprs(f, indexToFunc[expr.Index].Block)
		}
	}
	walkExprs(f, block)

	return indices
}

// FilterUniformVariables replaces uniform variables with 0 when they are not used.
// By minimizing uniform variables, more commands can be merged in the graphicscommand package.
func (p *Program) FilterUniformVariables(uniforms []uint32) {
	if p.uniformFactors == nil {
		indices := p.appendReachableUniformVariablesFromBlock(nil, p.VertexFunc.Block)
		indices = p.appendReachableUniformVariablesFromBlock(indices, p.FragmentFunc.Block)
		reachableUniforms := make([]bool, len(p.Uniforms))
		for _, idx := range indices {
			reachableUniforms[idx] = true
		}
		p.uniformFactors = make([]uint32, len(uniforms))
		var idx int
		for i, typ := range p.Uniforms {
			c := typ.DwordCount()
			if reachableUniforms[i] {
				for i := idx; i < idx+c; i++ {
					p.uniformFactors[i] = 1
				}
			}
			idx += c
		}
	}

	for i, factor := range p.uniformFactors {
		uniforms[i] *= factor
	}
}
