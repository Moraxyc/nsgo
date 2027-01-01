package shaderir

import (
	"slices"
	"strings"
)

// StageBuiltin identifies a shader stage built-in input or output.
type StageBuiltin uint8

const (
	BuiltinNone StageBuiltin = iota
	BuiltinPosition
	BuiltinVertexIndex
	BuiltinInstanceIndex
	BuiltinFrontFacing
	BuiltinFragDepth
	BuiltinGlobalInvocationID
	BuiltinLocalInvocationID
	BuiltinWorkgroupID
	BuiltinNumWorkgroups
	BuiltinLocalInvocationIndex
)

func (b StageBuiltin) String() string {
	switch b {
	case BuiltinPosition:
		return "position"
	case BuiltinVertexIndex:
		return "vertex_index"
	case BuiltinInstanceIndex:
		return "instance_index"
	case BuiltinFrontFacing:
		return "front_facing"
	case BuiltinFragDepth:
		return "frag_depth"
	case BuiltinGlobalInvocationID:
		return "global_invocation_id"
	case BuiltinLocalInvocationID:
		return "local_invocation_id"
	case BuiltinWorkgroupID:
		return "workgroup_id"
	case BuiltinNumWorkgroups:
		return "num_workgroups"
	case BuiltinLocalInvocationIndex:
		return "local_invocation_index"
	default:
		return ""
	}
}

// Interpolation specifies how a varying is interpolated across a primitive.
type Interpolation uint8

const (
	InterpPerspective Interpolation = iota
	InterpFlat
	InterpLinear
)

func (i Interpolation) String() string {
	switch i {
	case InterpFlat:
		return "flat"
	case InterpLinear:
		return "linear"
	default:
		return "perspective"
	}
}

// StageIO carries optional location, built-in, name, and interpolation metadata
// for a vertex attribute or inter-stage varying.
type StageIO struct {
	Name          string
	Location      uint32
	Builtin       StageBuiltin
	Interpolation Interpolation
}

// BindingKind classifies an explicit @group(G) @binding(B) resource binding.
type BindingKind uint8

const (
	BindingUniformBuffer BindingKind = iota
	BindingStorageBufferRead
	BindingTexture
	BindingSampler
	BindingStorageBufferReadWrite
	BindingStorageTexture
	BindingAccelerationStructure
)

// StorageTextureFormat identifies the texel format of a storage texture binding.
type StorageTextureFormat uint8

const (
	StorageFormatUndefined StorageTextureFormat = iota
	StorageFormatRGBA8Unorm
	StorageFormatRGBA16Float
	StorageFormatRGBA32Float
	StorageFormatR32Float
	StorageFormatR32Uint
	StorageFormatR32Sint
)

func (f StorageTextureFormat) WGSLName() string {
	switch f {
	case StorageFormatRGBA8Unorm:
		return "rgba8unorm"
	case StorageFormatRGBA16Float:
		return "rgba16float"
	case StorageFormatRGBA32Float:
		return "rgba32float"
	case StorageFormatR32Float:
		return "r32float"
	case StorageFormatR32Uint:
		return "r32uint"
	case StorageFormatR32Sint:
		return "r32sint"
	default:
		return "rgba8unorm"
	}
}

func (f StorageTextureFormat) GLSLName() string {
	switch f {
	case StorageFormatRGBA8Unorm:
		return "rgba8"
	case StorageFormatRGBA16Float:
		return "rgba16f"
	case StorageFormatRGBA32Float:
		return "rgba32f"
	case StorageFormatR32Float:
		return "r32f"
	case StorageFormatR32Uint:
		return "r32ui"
	case StorageFormatR32Sint:
		return "r32i"
	default:
		return "rgba8"
	}
}

// StorageAccess identifies the access mode of a storage buffer or storage texture.
type StorageAccess uint8

const (
	StorageAccessRead StorageAccess = iota
	StorageAccessWrite
	StorageAccessReadWrite
)

func (a StorageAccess) WGSLName() string {
	switch a {
	case StorageAccessRead:
		return "read"
	case StorageAccessReadWrite:
		return "read_write"
	default:
		return "write"
	}
}

// Binding describes a resource declared with @group(G) @binding(B).
type Binding struct {
	Group         uint32
	Binding       uint32
	Name          string
	Kind          BindingKind
	Type          Type
	StorageFormat StorageTextureFormat
	StorageAccess StorageAccess
}

// IsPipeline reports whether p uses explicit GPU pipeline stages or bindings
// rather than the legacy fragment-only UI shader convention.
func (p *Program) IsPipeline() bool {
	return len(p.Bindings) > 0 || len(p.Workgroups) > 0 || len(p.AttributeMeta) > 0 || len(p.VaryingMeta) > 0 || len(p.FragmentOutputs) > 0 || p.FragmentVoid || p.VertexEntry != "" || p.FragmentEntry != "" || p.ComputeEntry != "" || p.ComputeFunc.Block != nil
}

// DrawBaseGroup is the bind group, past the four a device gives apps, under which the GLSL and HLSL translators' binding tables list the constant buffer of a draw's base vertex and first instance. OpenGL's and Direct3D 11's vertex and instance IDs leave those out where WGSL's vertex_index and instance_index include them, so the vertex stage adds them itself; one that reads neither index has no such buffer.
const DrawBaseGroup = 7

// VertexReads reports whether p's vertex entry point reads the built-in b.
func (p *Program) VertexReads(b StageBuiltin) bool {
	found := false
	walkExprs(func(e *Expr) {
		found = found || e.Type == BuiltinInput && StageBuiltin(e.Index) == b
	}, p.VertexFunc.Block)
	return found
}

// FragDepthOutput returns the index in FragmentOutputs of the fragment's @builtin(frag_depth) output, which replaces the rasterized depth, or -1 when the fragment writes no depth.
func (p *Program) FragDepthOutput() int {
	for i, m := range p.FragmentOutputMeta {
		if m.Builtin == BuiltinFragDepth {
			return i
		}
	}
	return -1
}

// UsesRayQuery reports whether p binds an acceleration structure, holds a ray_query/acceleration_structure value, or calls a ray query built-in. It returns the answer MemoizeRayQuery stored for p, and walks p otherwise.
func (p *Program) UsesRayQuery() bool {
	if p.rayQueryOf == p {
		return p.rayQuery
	}
	return p.walkRayQuery()
}

// MemoizeRayQuery walks p once and stores the answer UsesRayQuery returns, which every pipeline creation and each backend asks for. Call it after building p and before sharing it: storing it later would race with readers, and a Program must not change after it. A copy of p (such as `q := *p`) does not inherit the answer, so a builder that copies a Program and changes the copy calls it again on the copy.
func (p *Program) MemoizeRayQuery() {
	p.rayQuery = p.walkRayQuery()
	p.rayQueryOf = p
}

// walkRayQuery reports whether p uses ray queries. Backends emit every function of p, reached or not, so it looks at the entry points and all of p.Funcs.
func (p *Program) walkRayQuery() bool {
	for i := range p.Bindings {
		if p.Bindings[i].Kind == BindingAccelerationStructure {
			return true
		}
	}
	if blockUsesRayQueryType(p.ComputeFunc.Block) ||
		blockUsesRayQueryType(p.VertexFunc.Block) ||
		blockUsesRayQueryType(p.FragmentFunc.Block) {
		return true
	}
	for i := range p.Funcs {
		if funcUsesRayQueryType(&p.Funcs[i]) {
			return true
		}
	}
	// Every function is walked as a root, so calls need not be followed, and an acceleration structure binding already returned above.
	found := false
	visit := func(e *Expr) {
		if e.Type == BuiltinFuncExpr && strings.HasPrefix(string(e.BuiltinFunc), "rayQuery") {
			found = true
		}
	}
	for _, b := range [3]*Block{p.ComputeFunc.Block, p.VertexFunc.Block, p.FragmentFunc.Block} {
		walkExprs(visit, b)
		if found {
			return true
		}
	}
	for i := range p.Funcs {
		walkExprs(visit, p.Funcs[i].Block)
		if found {
			return true
		}
	}
	return false
}

func typeUsesRayQuery(t Type) bool {
	switch t.Main {
	case RayQuery, AccelerationStructure:
		return true
	}
	return slices.ContainsFunc(t.Sub, typeUsesRayQuery)
}

func blockUsesRayQueryType(b *Block) bool {
	if b == nil {
		return false
	}
	if slices.ContainsFunc(b.LocalVars, typeUsesRayQuery) {
		return true
	}
	for i := range b.Stmts {
		if slices.ContainsFunc(b.Stmts[i].Blocks, blockUsesRayQueryType) {
			return true
		}
	}
	return false
}

func funcUsesRayQueryType(f *Func) bool {
	if typeUsesRayQuery(f.Return) {
		return true
	}
	if slices.ContainsFunc(f.InParams, typeUsesRayQuery) {
		return true
	}
	return blockUsesRayQueryType(f.Block)
}

// SampledTextures reports, for each binding, whether p may read it through a sampler. A texture passed to a function counts, because what the function does with it is not followed.
func (p *Program) SampledTextures() []bool {
	sampled := make([]bool, len(p.Bindings))
	var visit func(e *Expr)
	visit = func(e *Expr) {
		if e.Type != Call || len(e.Exprs) == 0 {
			return
		}
		if fn := e.Exprs[0]; fn.Type == BuiltinFuncExpr && (fn.BuiltinFunc == TextureLoad || fn.BuiltinFunc == TextureDimensions) {
			return
		}
		for _, arg := range e.Exprs[1:] {
			if arg.Type == BindingVariable && arg.Index >= 0 && arg.Index < len(sampled) && p.Bindings[arg.Index].Kind == BindingTexture {
				sampled[arg.Index] = true
			}
		}
	}
	for _, b := range []*Block{p.VertexFunc.Block, p.FragmentFunc.Block, p.ComputeFunc.Block} {
		walkExprs(visit, b)
	}
	for i := range p.Funcs {
		walkExprs(visit, p.Funcs[i].Block)
	}
	return sampled
}

// DepthSamplers reports, for each binding, whether p samples a depth texture through it as a sampler.
func (p *Program) DepthSamplers() []bool {
	type body struct {
		id    int
		fn    *Func
		block *Block
	}
	bodies := []body{
		{0, nil, p.VertexFunc.Block},
		{1, nil, p.FragmentFunc.Block},
		{2, nil, p.ComputeFunc.Block},
	}
	funcBody := make(map[int]int, len(p.Funcs))
	for i := range p.Funcs {
		funcBody[p.Funcs[i].Index] = len(bodies)
		bodies = append(bodies, body{len(bodies), &p.Funcs[i], p.Funcs[i].Block})
	}
	// origins maps each local variable or parameter to the bindings assigned to it.
	origins := map[[2]int]map[int]bool{}
	resolve := func(b body, e Expr) []int {
		switch e.Type {
		case BindingVariable:
			if e.Index >= 0 && e.Index < len(p.Bindings) {
				return []int{e.Index}
			}
		case LocalVariable:
			var out []int
			for i := range origins[[2]int{b.id, e.Index}] {
				out = append(out, i)
			}
			return out
		}
		return nil
	}
	union := func(key [2]int, binding int) bool {
		if origins[key] == nil {
			origins[key] = map[int]bool{}
		}
		if origins[key][binding] {
			return false
		}
		origins[key][binding] = true
		return true
	}
	var walkStmts func(block *Block, visit func(*Stmt))
	walkStmts = func(block *Block, visit func(*Stmt)) {
		if block == nil {
			return
		}
		for i := range block.Stmts {
			s := &block.Stmts[i]
			visit(s)
			for _, inner := range s.Blocks {
				walkStmts(inner, visit)
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, b := range bodies {
			walkStmts(b.block, func(s *Stmt) {
				if s.Type != Assign || len(s.Exprs) < 2 || s.Exprs[0].Type != LocalVariable {
					return
				}
				for _, src := range resolve(b, s.Exprs[1]) {
					if union([2]int{b.id, s.Exprs[0].Index}, src) {
						changed = true
					}
				}
			})
			walkExprs(func(e *Expr) {
				if e.Type != Call || len(e.Exprs) == 0 || e.Exprs[0].Type != FunctionExpr {
					return
				}
				callee, ok := funcBody[e.Exprs[0].Index]
				if !ok {
					return
				}
				for i, arg := range e.Exprs[1:] {
					if i >= len(bodies[callee].fn.InParams) {
						break
					}
					for _, src := range resolve(b, arg) {
						if union([2]int{callee, i}, src) {
							changed = true
						}
					}
				}
			}, b.block)
		}
	}
	samplers := make([]bool, len(p.Bindings))
	for _, b := range bodies {
		walkExprs(func(e *Expr) {
			if e.Type != Call || len(e.Exprs) < 3 || e.Exprs[0].Type != BuiltinFuncExpr {
				return
			}
			switch e.Exprs[0].BuiltinFunc {
			case TextureSample, TextureSampleLevel, TextureSampleBias, TextureSampleGrad:
			default:
				return
			}
			depth := false
			for _, t := range resolve(b, e.Exprs[1]) {
				if bd := p.Bindings[t]; bd.Kind == BindingTexture && bd.Type.Main == TextureDepth2D {
					depth = true
					break
				}
			}
			if !depth {
				return
			}
			for _, s := range resolve(b, e.Exprs[2]) {
				if p.Bindings[s].Kind == BindingSampler {
					samplers[s] = true
				}
			}
		}, b.block)
	}
	return samplers
}

// UsedBindings reports, for each binding, whether entry, the block of an entry point, or a function it reaches names it.
func (p *Program) UsedBindings(entry *Block) []bool {
	used := make([]bool, len(p.Bindings))
	visit := func(e *Expr) {
		if e.Type == BindingVariable && e.Index >= 0 && e.Index < len(used) {
			used[e.Index] = true
		}
	}
	walkExprs(visit, entry)
	for _, f := range p.ReachableFuncsFromBlock(entry) {
		walkExprs(visit, f.Block)
	}
	return used
}

// ComputeOnlyHelpers reports, by Func.Index, which of p.Funcs touch workgroup
// variables or barriers, themselves or through a function they call.
func (p *Program) ComputeOnlyHelpers() map[int]bool {
	return p.transitiveHelpers(func(*Stmt) bool { return false }, func(e *Expr) bool {
		if e.Type == WorkgroupVariable {
			return true
		}
		return e.Type == BuiltinFuncExpr && (e.BuiltinFunc == WorkgroupBarrier || e.BuiltinFunc == StorageBarrier)
	})
}

// FragmentOnlyHelpers reports, by Func.Index, which of p.Funcs discard or call
// fragment-only derivative or implicit-LOD built-ins, themselves or through a
// function they call. Vertex and compute stages in GLSL and HLSL omit them.
func (p *Program) FragmentOnlyHelpers() map[int]bool {
	return p.transitiveHelpers(func(s *Stmt) bool {
		return s.Type == Discard
	}, func(e *Expr) bool {
		if e.Type == BuiltinInput && StageBuiltin(e.Index) == BuiltinFrontFacing {
			return true
		}
		if e.Type != BuiltinFuncExpr {
			return false
		}
		switch e.BuiltinFunc {
		case DiscardF, FrontFacing,
			Dfdx, Dfdy, Fwidth,
			DfdxCoarse, DfdyCoarse, FwidthCoarse,
			DfdxFine, DfdyFine, FwidthFine,
			TextureSample, TextureSampleBias, TextureSampleCompare:
			return true
		}
		return false
	})
}

func (p *Program) transitiveHelpers(matchStmt func(*Stmt) bool, matchExpr func(*Expr) bool) map[int]bool {
	if len(p.Funcs) == 0 {
		return nil
	}
	var matched map[int]bool
	var callees map[int][]int
	var walkExpr func(fnIdx int, e *Expr)
	walkExpr = func(fnIdx int, e *Expr) {
		if matchExpr(e) {
			if matched == nil {
				matched = map[int]bool{}
			}
			matched[fnIdx] = true
		}
		if e.Type == FunctionExpr {
			if callees == nil {
				callees = map[int][]int{}
			}
			callees[fnIdx] = append(callees[fnIdx], e.Index)
		}
		for i := range e.Exprs {
			walkExpr(fnIdx, &e.Exprs[i])
		}
	}
	var walkBlock func(fnIdx int, b *Block)
	walkBlock = func(fnIdx int, b *Block) {
		if b == nil {
			return
		}
		for i := range b.Stmts {
			s := &b.Stmts[i]
			if matchStmt(s) {
				if matched == nil {
					matched = map[int]bool{}
				}
				matched[fnIdx] = true
			}
			for j := range s.Exprs {
				walkExpr(fnIdx, &s.Exprs[j])
			}
			for _, sub := range s.Blocks {
				walkBlock(fnIdx, sub)
			}
		}
	}
	for i := range p.Funcs {
		walkBlock(p.Funcs[i].Index, p.Funcs[i].Block)
	}
	if len(matched) == 0 {
		return nil
	}
	for changed := true; changed; {
		changed = false
		for fnIdx, list := range callees {
			if matched[fnIdx] {
				continue
			}
			for _, c := range list {
				if matched[c] {
					matched[fnIdx] = true
					changed = true
					break
				}
			}
		}
	}
	return matched
}

// FuncsInCallOrder returns p.Funcs with every function after the functions it calls, otherwise in source order. WGSL lets a function call one declared later, but MSL, HLSL and GLSL need a function declared before its first call, so their pipeline backends emit functions in this order. WGSL forbids recursion; a cycle, which the front end rejects, keeps the order in which it is first reached.
func (p *Program) FuncsInCallOrder() []Func {
	if len(p.Funcs) <= 1 {
		return p.Funcs
	}
	pos := make(map[int]int, len(p.Funcs))
	for i, f := range p.Funcs {
		pos[f.Index] = i
	}
	out := make([]Func, 0, len(p.Funcs))
	visited := make([]bool, len(p.Funcs))
	var visit func(i int)
	visit = func(i int) {
		if visited[i] {
			return
		}
		visited[i] = true
		walkExprs(func(e *Expr) {
			if e.Type != FunctionExpr {
				return
			}
			if j, ok := pos[e.Index]; ok {
				visit(j)
			}
		}, p.Funcs[i].Block)
		out = append(out, p.Funcs[i])
	}
	for i := range p.Funcs {
		visit(i)
	}
	return out
}

// StorageAlignBytes returns the natural WGSL type alignment in bytes for
// both uniform and storage buffers. Uniform declarations have extra layout
// constraints, but those do not change the type's layout.
func (t Type) StorageAlignBytes() int {
	switch t.Main {
	case Vec2, IVec2, UVec2, Mat2, Mat3x2, Mat4x2:
		return 8
	case Vec3, Vec4, IVec3, IVec4, UVec3, UVec4, Mat2x3, Mat2x4, Mat3, Mat3x4, Mat4x3, Mat4:
		return 16
	case Array:
		if len(t.Sub) == 0 {
			return 4
		}
		return t.Sub[0].StorageAlignBytes()
	case Struct:
		maxAlign := 4
		for _, f := range t.Sub {
			if a := f.StorageAlignBytes(); a > maxAlign {
				maxAlign = a
			}
		}
		return maxAlign
	default:
		return 4
	}
}

// StorageStride returns the natural WGSL array element stride in bytes for t.
func (t Type) StorageStride() int {
	return roundUp(t.StorageSizeBytes(), t.StorageAlignBytes())
}

// StorageSizeBytes returns the natural WGSL byte size of t, or 0 for a
// runtime-sized array (Length == 0).
func (t Type) StorageSizeBytes() int {
	switch t.Main {
	case Bool, Int, Uint, Float, AtomicInt, AtomicUint:
		return 4
	case Vec2, IVec2, UVec2:
		return 8
	case Vec3, IVec3, UVec3:
		return 12
	case Vec4, IVec4, UVec4, Mat2:
		return 16
	case Mat3x2:
		return 24
	case Mat2x3, Mat2x4, Mat4x2:
		return 32
	case Mat3, Mat3x4:
		return 48
	case Mat4x3, Mat4:
		return 64
	case Array:
		if len(t.Sub) == 0 || t.Length == 0 {
			return 0
		}
		return t.Sub[0].StorageStride() * t.Length
	case Struct:
		offset := 0
		maxAlign := 4
		for _, f := range t.Sub {
			a := f.StorageAlignBytes()
			maxAlign = max(maxAlign, a)
			offset = roundUp(offset, a) + f.StorageSizeBytes()
		}
		return roundUp(offset, maxAlign)
	default:
		return 0
	}
}

// StorageStructFieldOffset returns the natural WGSL byte offset of field idx
// in a Struct type.
func (t Type) StorageStructFieldOffset(idx int) int {
	if t.Main != Struct || idx < 0 || idx >= len(t.Sub) {
		return 0
	}
	offset := 0
	for i := 0; i <= idx; i++ {
		f := t.Sub[i]
		offset = roundUp(offset, f.StorageAlignBytes())
		if i == idx {
			return offset
		}
		offset += f.StorageSizeBytes()
	}
	return offset
}

func roundUp(n, align int) int {
	if align <= 1 {
		return n
	}
	return (n + align - 1) / align * align
}
