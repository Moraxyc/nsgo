package wgsl

import (
	"fmt"
	"go/constant"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// Bound the raw input before parsing, with room for composed shader libraries.
const maxPipelineSourceBytes = 256 << 10

var pipelineBuiltinsCache struct {
	once sync.Once
	rb   *resolvedBuiltins
}

// pipelineBuiltins parses and resolves the shared WGSL built-in helper structs
// and function signatures once, shifting their source positions past
// maxPipelineSourceBytes so every checker pos < c.user check treats them as
// compiler-internal declarations.
func pipelineBuiltins() *resolvedBuiltins {
	pipelineBuiltinsCache.once.Do(func() {
		m, err := parseWithOffset(wgslBuiltinSource(), true, maxPipelineSourceBytes+1)
		if err != nil {
			panic("wgsl: invalid built-in helper source: " + err.Error())
		}
		pipelineBuiltinsCache.rb = resolveBuiltins(m)
	})
	return pipelineBuiltinsCache.rb
}

// PipelineProgram is a compiled 3D GPU WGSL module containing @vertex, @fragment, and/or @compute entry points and explicit @group/@binding resource declarations.
type PipelineProgram struct {
	IR              *shaderir.Program
	VertexEntries   []string
	FragmentEntries []string
	ComputeEntries  []string
	// SelectEntries lowers an alternative combination of entries. Empty names
	// leave stages out; this is nil when every stage has at most one entry.
	SelectEntries func(vertex, fragment, compute string) (*shaderir.Program, error)
}

// CompilePipeline compiles a WGSL 3D pipeline module with @vertex and/or
// @fragment entry points, @location(N) stage inputs/outputs, @builtin(...),
// user structs, and @group(G) @binding(B) uniform/storage/texture/sampler
// resources into a shaderir.Program.
func CompilePipeline(src string) (*PipelineProgram, error) {
	if len(src) > maxPipelineSourceBytes {
		return nil, &Error{Message: fmt.Sprintf("the source takes %d bytes, more than %d", len(src), maxPipelineSourceBytes)}
	}
	var out *PipelineProgram
	err := catch(func() {
		m, err := parsePipeline(src)
		if err != nil {
			panic(bail{err.(*Error)})
		}
		enableRayQuery(m)
		out = compilePipelineModule(m, src)
	})
	if err != nil {
		return nil, pipelineError(src, err)
	}
	return out, nil
}

func pipelineError(src string, err error) error {
	e := err.(*Error)
	if e.offset < len(src) {
		e.Line, e.Column = position(src, e.offset)
	}
	return e
}

type pipelineEntryNames struct {
	vertex, fragment, compute string
}

type pipelineEntries struct {
	base          shaderir.Program
	baseBuiltins  map[*fnInfo]bool
	global        *scope
	builtins      *resolvedBuiltins
	builtinFnBase int
	src           string
	rayQuery      bool
	initPriv      *shaderir.Func
	vertices      []*fnDecl
	fragments     []*fnDecl
	computes      []*fnDecl
	mu            sync.Mutex
	programs      map[pipelineEntryNames]*shaderir.Program
}

func (e *pipelineEntries) selectEntries(vertex, fragment, compute string) (*shaderir.Program, error) {
	names := pipelineEntryNames{vertex, fragment, compute}
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.programs[names]; p != nil {
		return p, nil
	}

	// The new program shares immutable helpers and resource bindings. Lower
	// the fragment against the selected vertex's varying layout, then compile
	// any built-in helpers reached by the selected entry points.
	p := e.base
	p.Funcs = slices.Clone(e.base.Funcs)
	compiledBuiltins := make(map[*fnInfo]bool, len(e.baseBuiltins))
	maps.Copy(compiledBuiltins, e.baseBuiltins)
	c := checker{user: len(e.src), pipeline: true, rayQuery: e.rayQuery, prog: &p, global: e.global, builtins: e.builtins, builtinFnBase: e.builtinFnBase, initPriv: e.initPriv}
	err := catch(func() {
		var entryInfos []*fnInfo
		if vertex != "" {
			entryInfos = append(entryInfos, c.compileVertexEntry(findPipelineEntry(e.vertices, "vertex", vertex)))
		}
		if fragment != "" {
			entryInfos = append(entryInfos, c.compileFragmentEntry(findPipelineEntry(e.fragments, "fragment", fragment)))
		}
		if compute != "" {
			entryInfos = append(entryInfos, c.compileComputeEntry(findPipelineEntry(e.computes, "compute", compute)))
		}
		c.checkPrivateAlias(entryInfos)
		c.compileReachedBuiltins(entryInfos, compiledBuiltins)
	})
	if err != nil {
		return nil, pipelineError(e.src, err)
	}
	p.MemoizeRayQuery()
	if e.programs == nil {
		e.programs = make(map[pipelineEntryNames]*shaderir.Program)
	}
	e.programs[names] = &p
	return &p, nil
}

func findPipelineEntry(entries []*fnDecl, stage, name string) *fnDecl {
	for _, f := range entries {
		if f.name == name {
			return f
		}
	}
	fail(0, "pipeline module has no @%s entry point named %s", stage, name)
	return nil
}

func compilePipelineModule(m *module, src string) *PipelineProgram {
	bm := pipelineBuiltins()
	c := &checker{
		m:        m,
		user:     len(src),
		pipeline: true,
		rayQuery: m.rayQuery,
		prog:     &shaderir.Program{},
	}
	c.global = &scope{names: make(map[string]*symbol, len(m.order)+8)}
	c.builtins = bm
	c.uniforms = map[string]uniformInfo{}
	p := c.prog

	// 1. Aliases and structs (in source order so structs may reference aliases and earlier structs),
	// followed by built-in helper result structs (__modf_result_*, __frexp_result_*).
	for _, decl := range m.order {
		switch d := decl.(type) {
		case *aliasDecl:
			c.declare(d.name, d.pos, &symbol{kind: symType, t: c.resolveType(d.typ)})
		case *structDecl:
			st := &structType{name: d.name, fields: make([]structField, 0, len(d.members))}
			var seen map[string]bool
			if len(d.members) > 8 {
				seen = make(map[string]bool, len(d.members))
			}
			for i, mb := range d.members {
				if seen != nil {
					if seen[mb.name] {
						fail(mb.pos, "struct %s declares member %s twice", d.name, mb.name)
					}
					seen[mb.name] = true
				} else {
					for j := range st.fields {
						if st.fields[j].name == mb.name {
							fail(mb.pos, "struct %s declares member %s twice", d.name, mb.name)
						}
					}
				}
				ft := c.resolveType(mb.typ)
				if ft.k == kPtr {
					fail(mb.pos, "struct %s member %s cannot have a pointer type", d.name, mb.name)
				}
				if holdsRayTracing(ft) {
					fail(mb.pos, "struct %s member %s cannot hold %s", d.name, mb.name, ft)
				}
				if ft.k == kArray && ft.n == 0 && i != len(d.members)-1 {
					fail(mb.pos, "runtime-sized array must be the last member of struct %s", d.name)
				}
				st.fields = append(st.fields, structField{
					name:  mb.name,
					t:     ft,
					attrs: mb.attrs,
					pos:   mb.pos,
				})
			}
			c.declare(d.name, d.pos, &symbol{kind: symType, t: ty{k: kStruct, st: st}})
		}
	}

	// 2. Module-scope consts, var<private>, var<workgroup>, and @group/@binding resource variables.
	var privSyms []*symbol
	for _, g := range m.globals {
		if g.kind == "const" {
			if g.init == nil {
				fail(g.pos, "the const %s has no value", g.name)
			}
			c.declare(g.name, g.pos, c.constSymbol(g))
			continue
		}
		if g.kind != "var" {
			fail(g.pos, "unexpected global declaration %s", g.name)
		}
		grp, hasGrp := attrUint(g.attrs, "group")
		bnd, hasBnd := attrUint(g.attrs, "binding")
		if g.space == "private" {
			if hasGrp || hasBnd {
				fail(g.pos, "private variable %s must not have @group or @binding", g.name)
			}
			sym := &symbol{kind: symPrivate, constDecl: g}
			c.declare(g.name, g.pos, sym)
			privSyms = append(privSyms, sym)
			continue
		}
		if g.space == "workgroup" {
			if hasGrp || hasBnd {
				fail(g.pos, "workgroup variable %s must not have @group or @binding", g.name)
			}
			if g.init != nil {
				fail(g.pos, "workgroup variable %s cannot have an initializer", g.name)
			}
			if g.typ == nil {
				fail(g.pos, "workgroup variable %s requires a type", g.name)
			}
			t := c.resolveType(g.typ)
			if t.k == kPtr {
				fail(g.pos, "workgroup variable %s cannot have a pointer type", g.name)
			}
			if holdsRayTracing(t) {
				fail(g.pos, "workgroup variable %s cannot hold %s", g.name, t)
			}
			if hasRuntimeSizedArray(t) {
				fail(g.pos, "workgroup variable %s cannot have a runtime-sized array type", g.name)
			}
			idx := len(p.Workgroups)
			p.Workgroups = append(p.Workgroups, t.ir())
			c.declare(g.name, g.pos, &symbol{kind: symWorkgroup, t: t, binding: idx, mutable: true, addrSpace: "workgroup"})
			continue
		}
		if !hasGrp || !hasBnd {
			fail(g.pos, "resource variable %s requires @group(G) @binding(B)", g.name)
		}
		if g.typ == nil {
			fail(g.pos, "resource variable %s requires a type", g.name)
		}
		t := c.resolveType(g.typ)
		if t.k == kPtr {
			fail(g.pos, "resource variable %s cannot have a pointer type", g.name)
		}
		var kind shaderir.BindingKind
		var mutable bool
		var storageFmt shaderir.StorageTextureFormat
		var storageAcc shaderir.StorageAccess
		switch g.space {
		case "uniform":
			if containsAtomic(t) {
				fail(g.pos, "uniform buffer %s cannot contain atomic types", g.name)
			}
			if holdsRayTracing(t) {
				fail(g.pos, "uniform buffer %s cannot hold %s", g.name, t)
			}
			if t.k == kArray && t.n == 0 {
				fail(g.pos, "uniform buffer %s cannot have a runtime-sized array type", g.name)
			}
			if member, reason, ok := uniformLayoutError(t.ir(), t.String()); ok {
				if member == "" {
					fail(g.pos, "uniform buffer %s %s", g.name, reason)
				}
				fail(g.pos, "uniform buffer %s member %s %s", g.name, member, reason)
			}
			kind = shaderir.BindingUniformBuffer
		case "storage":
			if holdsRayTracing(t) {
				fail(g.pos, "storage buffer %s cannot hold %s", g.name, t)
			}
			switch g.access {
			case "", "read":
				if containsAtomic(t) {
					fail(g.pos, "read-only storage buffer %s cannot contain atomic types; use var<storage, read_write>", g.name)
				}
				kind = shaderir.BindingStorageBufferRead
				storageAcc = shaderir.StorageAccessRead
			case "read_write":
				kind = shaderir.BindingStorageBufferReadWrite
				storageAcc = shaderir.StorageAccessReadWrite
				mutable = true
			default:
				fail(g.pos, "unsupported storage buffer access mode %q (expected read or read_write)", g.access)
			}
		case "":
			switch t.k {
			case kTexture2D, kTexture3D, kTextureCube, kTexture2DArray, kTextureDepth2D, kTextureMultisampled2D:
				kind = shaderir.BindingTexture
			case kTextureStorage2D, kTextureStorage3D:
				kind = shaderir.BindingStorageTexture
				storageFmt = t.storageFmt
				storageAcc = t.storageAccess
			case kSampler, kSamplerComparison:
				kind = shaderir.BindingSampler
			case kAccelerationStructure:
				kind = shaderir.BindingAccelerationStructure
			default:
				fail(g.pos, "handle variable %s must be a texture, sampler or acceleration_structure, not %s", g.name, t)
			}
		default:
			fail(g.pos, "unsupported address space %s for resource %s", g.space, g.name)
		}
		for _, existing := range p.Bindings {
			if existing.Group == grp && existing.Binding == bnd {
				fail(g.pos, "duplicate resource binding @group(%d) @binding(%d)", grp, bnd)
			}
		}
		idx := len(p.Bindings)
		p.Bindings = append(p.Bindings, shaderir.Binding{
			Group:         grp,
			Binding:       bnd,
			Name:          g.name,
			Kind:          kind,
			Type:          t.ir(),
			StorageFormat: storageFmt,
			StorageAccess: storageAcc,
		})
		c.declare(g.name, g.pos, &symbol{kind: symBinding, t: t, binding: idx, mutable: mutable, addrSpace: g.space})
	}

	// 3. Separate helper functions from @vertex / @fragment / @compute entry points.
	var vertFns, fragFns, compFns []*fnDecl
	for _, f := range m.fns {
		stage := entryStage(f.attrs)
		switch stage {
		case "compute":
			compFns = append(compFns, f)
		case "vertex":
			vertFns = append(vertFns, f)
		case "fragment":
			fragFns = append(fragFns, f)
		default:
			info := &fnInfo{decl: f, index: len(c.fns)}
			for _, prm := range f.params {
				t := c.resolveType(prm.typ)
				if hasRuntimeSizedArray(t) {
					fail(prm.pos, "a function cannot take a runtime-sized array")
				}
				if containsAtomic(t) {
					fail(prm.pos, "a function cannot take atomic types by value")
				}
				if t.k == kRayQuery || (t.k != kAccelerationStructure && holdsRayTracing(t)) {
					fail(prm.pos, "a function takes a ray_query through a ptr<function, ray_query>")
				}
				if t.k == kArray && !isConstructible(t) {
					fail(prm.pos, "a function cannot take %s", t)
				}
				info.params = append(info.params, t)
			}
			if f.ret != nil {
				info.ret = c.resolveType(f.ret)
				if hasRuntimeSizedArray(info.ret) {
					fail(f.ret.pos, "a function cannot return a runtime-sized array")
				}
				if info.ret.k == kPtr {
					fail(f.ret.pos, "a function cannot return a pointer")
				}
				if containsAtomic(info.ret) {
					fail(f.ret.pos, "a function cannot return atomic types")
				}
				if !isConstructible(info.ret) {
					fail(f.ret.pos, "a function cannot return %s", info.ret)
				}
			}
			c.fns = append(c.fns, info)
			c.declare(f.name, f.pos, &symbol{kind: symFn, fn: info})
		}
	}

	// Record the base function index for lazily materialized built-in helpers.
	c.builtinFnBase = len(c.fns)

	if len(vertFns) == 0 && len(fragFns) == 0 && len(compFns) == 0 {
		fail(0, "pipeline module defines no @vertex, @fragment, or @compute entry point")
	}

	for _, a := range m.asserts {
		v := c.constant(a.x)
		if v.t.k != kBool || !constant.BoolVal(v.c) {
			fail(a.pos, "the assertion fails")
		}
	}

	// Resolve var<private> types and build their constant initializer before compiling helper bodies.
	var initCalls []*fnInfo
	c.initPriv, initCalls = c.initPrivates(privSyms)
	for _, sym := range privSyms {
		if containsAtomic(sym.t) {
			fail(sym.constDecl.pos, "private variable %s cannot contain atomic types", sym.constDecl.name)
		}
		if hasRuntimeSizedArray(sym.t) {
			fail(sym.constDecl.pos, "private variable %s cannot have a runtime-sized array type", sym.constDecl.name)
		}
	}

	// 4. Compile user helper functions and any built-in helpers they reach.
	compiledBuiltins := map[*fnInfo]bool{}
	var userFns []*fnInfo
	for _, f := range c.fns {
		if f.decl.pos < c.user {
			p.Funcs = append(p.Funcs, c.compiled(f))
			userFns = append(userFns, f)
		}
	}
	c.compileReachedBuiltins(append(userFns, initCalls...), compiledBuiltins)
	if c.initPriv != nil {
		p.Funcs = append(p.Funcs, *c.initPriv)
	}
	c.recursion()
	c.checkPrivateAlias(userFns)

	// 5. Compile @vertex, @fragment, and @compute entry points, plus built-in helpers they reach.
	res := &PipelineProgram{IR: p}
	p.SourceID = shaderir.CalcSourceID([]byte(src))
	if len(vertFns) > 1 || len(fragFns) > 1 || len(compFns) > 1 {
		base := *p
		base.Funcs = slices.Clone(p.Funcs)
		entries := &pipelineEntries{
			base:          base,
			baseBuiltins:  maps.Clone(compiledBuiltins),
			global:        c.global,
			builtins:      bm,
			builtinFnBase: c.builtinFnBase,
			src:           src,
			rayQuery:      m.rayQuery,
			initPriv:      c.initPriv,
			vertices:      vertFns,
			fragments:     fragFns,
			computes:      compFns,
		}
		res.SelectEntries = entries.selectEntries
	}
	for _, vf := range vertFns {
		res.VertexEntries = append(res.VertexEntries, vf.name)
	}
	for _, ff := range fragFns {
		res.FragmentEntries = append(res.FragmentEntries, ff.name)
	}
	for _, cf := range compFns {
		res.ComputeEntries = append(res.ComputeEntries, cf.name)
	}
	var entryInfos []*fnInfo
	if len(vertFns) > 0 {
		entryInfos = append(entryInfos, c.compileVertexEntry(vertFns[0]))
	}
	if len(fragFns) > 0 {
		entryInfos = append(entryInfos, c.compileFragmentEntry(fragFns[0]))
	}
	if len(compFns) > 0 {
		entryInfos = append(entryInfos, c.compileComputeEntry(compFns[0]))
	}
	c.checkPrivateAlias(entryInfos)
	c.checkHelperUniformity(userFns)
	c.compileReachedBuiltins(entryInfos, compiledBuiltins)
	p.MemoizeRayQuery()
	return res
}

// compileReachedBuiltins lowers any built-in helper functions transitively
// called by roots that have not yet been emitted into c.prog.Funcs.
func (c *checker) compileReachedBuiltins(roots []*fnInfo, compiled map[*fnInfo]bool) {
	var queue []*fnInfo
	enqueue := func(f *fnInfo) {
		if f == nil || f.decl == nil || f.decl.pos < c.user || compiled[f] {
			return
		}
		compiled[f] = true
		queue = append(queue, f)
	}
	for _, root := range roots {
		if root == nil {
			continue
		}
		if root.decl != nil && root.decl.pos >= c.user {
			enqueue(root)
			continue
		}
		for _, g := range root.calls {
			enqueue(g)
		}
	}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		f.calls = nil
		c.prog.Funcs = append(c.prog.Funcs, c.function(f))
		for _, g := range f.calls {
			enqueue(g)
		}
	}
}

type stageFieldBinding struct {
	fieldIdx int // -1 if whole param/return
	isPos    bool
	builtin  shaderir.StageBuiltin
	loc      uint32
	hasLoc   bool
	interp   shaderir.Interpolation
	name     string
	t        ty
	irIdx    int // IR local variable index
}

func (c *checker) compileVertexEntry(f *fnDecl) *fnInfo {
	p := c.prog
	p.VertexEntry = f.name

	// Collect vertex input attributes.
	type paramPlan struct {
		name   string
		pos    int
		t      ty
		fields []stageFieldBinding
	}
	var plans []paramPlan
	for _, prm := range f.params {
		t := c.resolveType(prm.typ)
		if t.k == kPtr {
			fail(prm.pos, "entry point parameter %s cannot have a pointer type", prm.name)
		}
		plan := paramPlan{name: prm.name, pos: prm.pos, t: t}
		if t.k == kStruct && t.st != nil {
			for i, fld := range t.st.fields {
				fb := parseStageField(fld.name, fld.t, fld.attrs, fld.pos, i, vertexInput)
				if fb.builtin == shaderir.BuiltinNone {
					fb.irIdx = len(p.Attributes)
					p.Attributes = append(p.Attributes, fld.t.ir())
					p.AttributeMeta = append(p.AttributeMeta, shaderir.StageIO{
						Name:          fld.name,
						Location:      fb.loc,
						Interpolation: fb.interp,
					})
				}
				plan.fields = append(plan.fields, fb)
			}
		} else {
			fb := parseStageField(prm.name, t, prm.attrs, prm.pos, -1, vertexInput)
			if fb.builtin == shaderir.BuiltinNone {
				fb.irIdx = len(p.Attributes)
				p.Attributes = append(p.Attributes, t.ir())
				p.AttributeMeta = append(p.AttributeMeta, shaderir.StageIO{
					Name:          prm.name,
					Location:      fb.loc,
					Interpolation: fb.interp,
				})
			}
			plan.fields = append(plan.fields, fb)
		}
		plans = append(plans, plan)
	}

	// Collect vertex output position + varyings.
	if f.ret == nil {
		fail(f.pos, "@vertex %s must return a position or output struct", f.name)
	}
	retT := c.resolveType(f.ret)
	if retT.k == kPtr {
		fail(f.ret.pos, "a function cannot return a pointer")
	}
	var outFields []stageFieldBinding
	hasPos := false
	na := len(p.Attributes)
	if retT.k == kStruct && retT.st != nil {
		for i, fld := range retT.st.fields {
			fb := parseStageField(fld.name, fld.t, fld.attrs, fld.pos, i, vertexOutput)
			if fb.builtin == shaderir.BuiltinPosition {
				fb.isPos = true
				fb.irIdx = na
				hasPos = true
			} else {
				fb.irIdx = na + 1 + len(p.Varyings)
				p.Varyings = append(p.Varyings, fld.t.ir())
				p.VaryingMeta = append(p.VaryingMeta, shaderir.StageIO{
					Name:          fld.name,
					Location:      fb.loc,
					Interpolation: fb.interp,
				})
			}
			outFields = append(outFields, fb)
		}
	} else {
		fb := parseStageField("position", retT, f.retAttrs, f.ret.pos, -1, vertexOutput)
		if fb.builtin != shaderir.BuiltinPosition {
			fail(f.ret.pos, "@vertex %s return value must be @builtin(position)", f.name)
		}
		fb.isPos = true
		fb.irIdx = na
		hasPos = true
		outFields = append(outFields, fb)
	}
	if !hasPos {
		fail(f.pos, "@vertex %s output must include @builtin(position)", f.name)
	}

	nv := len(p.Varyings)
	pseudoCount := na + nv + 1
	top := &shaderir.Block{LocalVarIndexOffset: pseudoCount}
	info := &fnInfo{decl: f, index: -1, ret: retT}
	c.cur = &fnState{
		info:   info,
		params: pseudoCount,
		top:    top,
		stage:  "vertex",
		onReturn: func(v value, out *[]shaderir.Stmt) {
			if len(outFields) == 1 && outFields[0].fieldIdx == -1 {
				*out = append(*out, assign(local(na, vec(kF32, 4)), c.ir(v)))
				*out = append(*out, shaderir.Stmt{Type: shaderir.Return})
				return
			}
			// Store returned struct in a temp if not already a simple local.
			sv := c.reuse(v, out)
			for _, of := range outFields {
				fieldExpr := mk(shaderir.Expr{
					Type:  shaderir.FieldSelector,
					Exprs: []shaderir.Expr{c.ir(sv), {Type: shaderir.StructMember, Index: of.fieldIdx}},
				}, of.t)
				*out = append(*out, assign(local(of.irIdx, of.t), fieldExpr))
			}
			*out = append(*out, shaderir.Stmt{Type: shaderir.Return})
		},
	}

	c.push()
	for _, plan := range plans {
		if len(plan.fields) == 1 && plan.fields[0].fieldIdx == -1 {
			fb := plan.fields[0]
			if fb.builtin != shaderir.BuiltinNone {
				c.declare(plan.name, plan.pos, &symbol{
					kind: symExpr,
					t:    fb.t,
					expr: mk(shaderir.Expr{Type: shaderir.BuiltinInput, Index: int(fb.builtin)}, fb.t),
				})
			} else {
				c.declare(plan.name, plan.pos, &symbol{kind: symLocal, t: fb.t, local: fb.irIdx})
			}
			continue
		}
		// Materialize input struct local and populate its fields from attributes/builtins.
		idx := c.newLocal(plan.t)
		top.Stmts = append(top.Stmts, shaderir.Stmt{Type: shaderir.Init, InitIndex: idx})
		for _, fb := range plan.fields {
			var srcExpr shaderir.Expr
			if fb.builtin != shaderir.BuiltinNone {
				srcExpr = mk(shaderir.Expr{Type: shaderir.BuiltinInput, Index: int(fb.builtin)}, fb.t)
			} else {
				srcExpr = local(fb.irIdx, fb.t)
			}
			dstExpr := mk(shaderir.Expr{
				Type:  shaderir.FieldSelector,
				Exprs: []shaderir.Expr{local(idx, plan.t), {Type: shaderir.StructMember, Index: fb.fieldIdx}},
			}, fb.t)
			top.Stmts = append(top.Stmts, assign(dstExpr, srcExpr))
		}
		c.declare(plan.name, plan.pos, &symbol{kind: symLocal, t: plan.t, local: idx})
	}

	c.emitInitPrivates(&top.Stmts)
	c.stmts(f.body.stmts, &top.Stmts)
	checkFragmentOnly(info, "vertex")
	checkComputeOnly(info, "vertex")
	if reachWorkgroup(info) {
		fail(f.pos, "var<workgroup> is only allowed in @compute shaders")
	}
	checkAtomics(info)
	if !returns(f.body.stmts) {
		fail(f.pos, "%s does not return a value on every path", f.name)
	}
	c.pop()
	for _, b := range c.cur.blocks {
		b.LocalVarIndexOffset = pseudoCount + len(top.LocalVars)
	}
	c.cur = nil
	p.VertexFunc.Block = top
	return info
}

func (c *checker) compileFragmentEntry(f *fnDecl) *fnInfo {
	p := c.prog
	p.FragmentEntry = f.name

	hasVertex := p.VertexFunc.Block != nil
	findOrAddVarying := func(fb stageFieldBinding, pos int) int {
		for i, meta := range p.VaryingMeta {
			if meta.Location == fb.loc {
				if !p.Varyings[i].Equal(&shaderir.Type{Main: fb.t.ir().Main, Sub: fb.t.ir().Sub, Length: fb.t.ir().Length}) {
					// Keep simple main type compatibility check.
					ft := fb.t.ir()
					if !p.Varyings[i].Equal(&ft) {
						fail(pos, "@location(%d) type %s does not match vertex output %s", fb.loc, fb.t, p.Varyings[i])
					}
				}
				return i + 1
			}
		}
		if hasVertex {
			fail(pos, "@fragment input @location(%d) has no matching @vertex output", fb.loc)
		}
		idx := len(p.Varyings)
		p.Varyings = append(p.Varyings, fb.t.ir())
		p.VaryingMeta = append(p.VaryingMeta, shaderir.StageIO{
			Name:          fb.name,
			Location:      fb.loc,
			Interpolation: fb.interp,
		})
		return idx + 1
	}

	type paramPlan struct {
		name   string
		pos    int
		t      ty
		fields []stageFieldBinding
	}
	var plans []paramPlan
	for _, prm := range f.params {
		t := c.resolveType(prm.typ)
		if t.k == kPtr {
			fail(prm.pos, "entry point parameter %s cannot have a pointer type", prm.name)
		}
		plan := paramPlan{name: prm.name, pos: prm.pos, t: t}
		if t.k == kStruct && t.st != nil {
			for i, fld := range t.st.fields {
				fb := parseStageField(fld.name, fld.t, fld.attrs, fld.pos, i, fragmentInput)
				if fb.builtin == shaderir.BuiltinPosition {
					fb.irIdx = 0
				} else if fb.builtin == shaderir.BuiltinNone {
					fb.irIdx = findOrAddVarying(fb, fld.pos)
				}
				plan.fields = append(plan.fields, fb)
			}
		} else {
			fb := parseStageField(prm.name, t, prm.attrs, prm.pos, -1, fragmentInput)
			if fb.builtin == shaderir.BuiltinPosition {
				fb.irIdx = 0
			} else if fb.builtin == shaderir.BuiltinNone {
				fb.irIdx = findOrAddVarying(fb, prm.pos)
			}
			plan.fields = append(plan.fields, fb)
		}
		plans = append(plans, plan)
	}

	nv := len(p.Varyings)
	var outFields []stageFieldBinding
	retT := tNone
	isFragColorType := func(t ty) bool {
		if t.k == kF32 || t.k == kI32 || t.k == kU32 {
			return true
		}
		return t.k == kVec && (t.elem == kF32 || t.elem == kI32 || t.elem == kU32)
	}

	if f.ret == nil {
		p.FragmentVoid = true
	} else {
		retT = c.resolveType(f.ret)
		if retT.k == kPtr {
			fail(f.ret.pos, "a function cannot return a pointer")
		}
		if retT.k == kStruct && retT.st != nil {
			seenLoc := map[uint32]bool{}
			seenDepth := false
			for i, fld := range retT.st.fields {
				fb := parseStageField(fld.name, fld.t, fld.attrs, fld.pos, i, fragmentOutput)
				if fb.builtin == shaderir.BuiltinFragDepth {
					if seenDepth {
						fail(fld.pos, "@fragment %s output declares @builtin(frag_depth) twice", f.name)
					}
					seenDepth = true
					fb.irIdx = nv + 1 + len(p.FragmentOutputs)
					p.FragmentOutputs = append(p.FragmentOutputs, fld.t.ir())
					p.FragmentOutputMeta = append(p.FragmentOutputMeta, shaderir.StageIO{Name: fld.name, Builtin: shaderir.BuiltinFragDepth})
					outFields = append(outFields, fb)
					continue
				}
				if fb.builtin != shaderir.BuiltinNone {
					fail(fld.pos, "@fragment %s output builtin @builtin(%s) is not supported yet", f.name, fb.builtin)
				}
				if !isFragColorType(fld.t) {
					fail(fld.pos, "@fragment %s output %s must be a scalar or vector color type, not %s", f.name, fld.name, fld.t)
				}
				if seenLoc[fb.loc] {
					fail(fld.pos, "@fragment %s output declares duplicate @location(%d)", f.name, fb.loc)
				}
				seenLoc[fb.loc] = true
				fb.irIdx = nv + 1 + len(p.FragmentOutputs)
				p.FragmentOutputs = append(p.FragmentOutputs, fld.t.ir())
				p.FragmentOutputMeta = append(p.FragmentOutputMeta, shaderir.StageIO{
					Name:     fld.name,
					Location: fb.loc,
				})
				outFields = append(outFields, fb)
			}
		} else if _, ok := attrString(f.retAttrs, "builtin"); ok {
			fb := parseStageField("depth", retT, f.retAttrs, f.ret.pos, -1, fragmentOutput)
			if fb.builtin != shaderir.BuiltinFragDepth {
				fail(f.ret.pos, "@fragment %s output builtin @builtin(%s) is not supported yet", f.name, fb.builtin)
			}
			fb.irIdx = nv + 1
			p.FragmentOutputs = append(p.FragmentOutputs, retT.ir())
			p.FragmentOutputMeta = append(p.FragmentOutputMeta, shaderir.StageIO{Name: "depth", Builtin: shaderir.BuiltinFragDepth})
			outFields = append(outFields, fb)
		} else {
			if !isFragColorType(retT) {
				fail(f.ret.pos, "@fragment %s must return a color scalar or vector, not %s", f.name, retT)
			}
			loc, hasLoc := attrUint(f.retAttrs, "location")
			if hasLoc && (loc != 0 || !retT.equal(vec(kF32, 4))) {
				fb := stageFieldBinding{
					fieldIdx: -1,
					loc:      loc,
					hasLoc:   true,
					name:     "color",
					t:        retT,
					irIdx:    nv + 1,
				}
				p.FragmentOutputs = append(p.FragmentOutputs, retT.ir())
				p.FragmentOutputMeta = append(p.FragmentOutputMeta, shaderir.StageIO{
					Name:     "color",
					Location: loc,
				})
				outFields = append(outFields, fb)
			} else if !retT.equal(vec(kF32, 4)) {
				fb := stageFieldBinding{
					fieldIdx: -1,
					loc:      0,
					hasLoc:   true,
					name:     "color",
					t:        retT,
					irIdx:    nv + 1,
				}
				p.FragmentOutputs = append(p.FragmentOutputs, retT.ir())
				p.FragmentOutputMeta = append(p.FragmentOutputMeta, shaderir.StageIO{
					Name:     "color",
					Location: 0,
				})
				outFields = append(outFields, fb)
			}
		}
	}

	pseudoCount := nv + 1 + len(p.FragmentOutputs)
	top := &shaderir.Block{LocalVarIndexOffset: pseudoCount}
	info := &fnInfo{decl: f, index: -1, ret: retT}
	var onReturn func(v value, out *[]shaderir.Stmt)
	if !p.FragmentVoid {
		onReturn = func(v value, out *[]shaderir.Stmt) {
			if len(outFields) == 0 {
				*out = append(*out, shaderir.Stmt{Type: shaderir.Return, Exprs: []shaderir.Expr{c.ir(v)}})
				return
			}
			if len(outFields) == 1 && outFields[0].fieldIdx == -1 {
				of := outFields[0]
				*out = append(*out, assign(local(of.irIdx, of.t), c.ir(v)))
				*out = append(*out, shaderir.Stmt{Type: shaderir.Return})
				return
			}
			sv := c.reuse(v, out)
			for _, of := range outFields {
				fieldExpr := mk(shaderir.Expr{
					Type:  shaderir.FieldSelector,
					Exprs: []shaderir.Expr{c.ir(sv), {Type: shaderir.StructMember, Index: of.fieldIdx}},
				}, of.t)
				*out = append(*out, assign(local(of.irIdx, of.t), fieldExpr))
			}
			*out = append(*out, shaderir.Stmt{Type: shaderir.Return})
		}
	}
	c.cur = &fnState{
		info:     info,
		params:   pseudoCount,
		top:      top,
		stage:    "fragment",
		onReturn: onReturn,
	}

	c.push()
	for _, plan := range plans {
		if len(plan.fields) == 1 && plan.fields[0].fieldIdx == -1 {
			fb := plan.fields[0]
			if fb.builtin != shaderir.BuiltinNone && fb.builtin != shaderir.BuiltinPosition {
				c.declare(plan.name, plan.pos, &symbol{
					kind: symExpr,
					t:    fb.t,
					expr: mk(shaderir.Expr{Type: shaderir.BuiltinInput, Index: int(fb.builtin)}, fb.t),
				})
			} else {
				c.declare(plan.name, plan.pos, &symbol{kind: symLocal, t: fb.t, local: fb.irIdx})
			}
			continue
		}
		idx := c.newLocal(plan.t)
		top.Stmts = append(top.Stmts, shaderir.Stmt{Type: shaderir.Init, InitIndex: idx})
		for _, fb := range plan.fields {
			var srcExpr shaderir.Expr
			if fb.builtin != shaderir.BuiltinNone && fb.builtin != shaderir.BuiltinPosition {
				srcExpr = mk(shaderir.Expr{Type: shaderir.BuiltinInput, Index: int(fb.builtin)}, fb.t)
			} else {
				srcExpr = local(fb.irIdx, fb.t)
			}
			dstExpr := mk(shaderir.Expr{
				Type:  shaderir.FieldSelector,
				Exprs: []shaderir.Expr{local(idx, plan.t), {Type: shaderir.StructMember, Index: fb.fieldIdx}},
			}, fb.t)
			top.Stmts = append(top.Stmts, assign(dstExpr, srcExpr))
		}
		c.declare(plan.name, plan.pos, &symbol{kind: symLocal, t: plan.t, local: idx})
	}

	c.emitInitPrivates(&top.Stmts)
	c.stmts(f.body.stmts, &top.Stmts)
	checkComputeOnly(info, "fragment")
	if reachWorkgroup(info) {
		fail(f.pos, "var<workgroup> is only allowed in @compute shaders")
	}
	c.checkEntryUniformity(info, "fragment", nil)
	if !p.FragmentVoid && !returns(f.body.stmts) {
		fail(f.pos, "%s does not return a value on every path", f.name)
	}
	c.pop()
	for _, b := range c.cur.blocks {
		b.LocalVarIndexOffset = pseudoCount + len(top.LocalVars)
	}
	c.cur = nil
	p.FragmentFunc.Block = top
	return info
}

func (c *checker) compileComputeEntry(f *fnDecl) *fnInfo {
	p := c.prog
	p.ComputeEntry = f.name

	if f.ret != nil {
		fail(f.ret.pos, "@compute %s must not return a value", f.name)
	}
	ws := parseWorkgroupSize(f.attrs, f.pos, f.name)
	p.ComputeFunc.WorkgroupSize = ws

	type paramPlan struct {
		name   string
		pos    int
		t      ty
		fields []stageFieldBinding
	}
	var plans []paramPlan
	for _, prm := range f.params {
		t := c.resolveType(prm.typ)
		if t.k == kPtr {
			fail(prm.pos, "entry point parameter %s cannot have a pointer type", prm.name)
		}
		plan := paramPlan{name: prm.name, pos: prm.pos, t: t}
		if t.k == kStruct && t.st != nil {
			for i, fld := range t.st.fields {
				fb := parseComputeField(fld.name, fld.t, fld.attrs, fld.pos, i)
				plan.fields = append(plan.fields, fb)
			}
		} else {
			fb := parseComputeField(prm.name, t, prm.attrs, prm.pos, -1)
			plan.fields = append(plan.fields, fb)
		}
		plans = append(plans, plan)
	}

	top := &shaderir.Block{LocalVarIndexOffset: 0}
	info := &fnInfo{decl: f, index: -1, ret: tNone}
	c.cur = &fnState{
		info:   info,
		params: 0,
		top:    top,
		stage:  "compute",
	}

	c.push()
	for _, plan := range plans {
		if len(plan.fields) == 1 && plan.fields[0].fieldIdx == -1 {
			fb := plan.fields[0]
			c.declare(plan.name, plan.pos, &symbol{
				kind: symExpr,
				t:    fb.t,
				expr: mk(shaderir.Expr{Type: shaderir.BuiltinInput, Index: int(fb.builtin)}, fb.t),
			})
			continue
		}
		idx := c.newLocal(plan.t)
		top.Stmts = append(top.Stmts, shaderir.Stmt{Type: shaderir.Init, InitIndex: idx})
		for _, fb := range plan.fields {
			srcExpr := mk(shaderir.Expr{Type: shaderir.BuiltinInput, Index: int(fb.builtin)}, fb.t)
			dstExpr := mk(shaderir.Expr{
				Type:  shaderir.FieldSelector,
				Exprs: []shaderir.Expr{local(idx, plan.t), {Type: shaderir.StructMember, Index: fb.fieldIdx}},
			}, fb.t)
			top.Stmts = append(top.Stmts, assign(dstExpr, srcExpr))
		}
		c.declare(plan.name, plan.pos, &symbol{kind: symLocal, t: plan.t, local: idx})
	}

	c.emitInitPrivates(&top.Stmts)
	c.stmts(f.body.stmts, &top.Stmts)
	checkFragmentOnly(info, "compute")
	var uniformParams map[string]bool
	for _, plan := range plans {
		allUniform := len(plan.fields) > 0
		for _, fb := range plan.fields {
			if fb.builtin != shaderir.BuiltinWorkgroupID && fb.builtin != shaderir.BuiltinNumWorkgroups {
				allUniform = false
				break
			}
		}
		if allUniform {
			if uniformParams == nil {
				uniformParams = map[string]bool{}
			}
			uniformParams[plan.name] = true
		}
	}
	c.checkEntryUniformity(info, "compute", uniformParams)
	c.pop()
	for _, b := range c.cur.blocks {
		b.LocalVarIndexOffset = len(top.LocalVars)
	}
	c.cur = nil
	p.ComputeFunc.Block = top
	return info
}

func (c *checker) emitInitPrivates(out *[]shaderir.Stmt) {
	if c.initPriv == nil {
		return
	}
	*out = append(*out, shaderir.Stmt{
		Type: shaderir.ExprStmt,
		Exprs: []shaderir.Expr{{
			Type:  shaderir.Call,
			Exprs: []shaderir.Expr{{Type: shaderir.FunctionExpr, Index: c.initPriv.Index}},
		}},
	})
}

func (c *checker) structConstruct(t ty, x *callExpr, out *[]shaderir.Stmt) value {
	st := t.st
	if len(x.args) == 0 {
		irT := t.ir()
		return value{t: t, e: shaderir.Expr{Type: shaderir.StructConstruct, StructType: &irT}}
	}
	if len(x.args) != len(st.fields) {
		fail(x.at(), "struct %s has %d members, not %d", st.name, len(st.fields), len(x.args))
	}
	vals := c.evalExprList(x.args, out)
	args := make([]shaderir.Expr, len(st.fields))
	for i, a := range x.args {
		v := c.convert(vals[i], st.fields[i].t, a.at())
		args[i] = c.ir(v)
	}
	irT := t.ir()
	return value{t: t, e: shaderir.Expr{Type: shaderir.StructConstruct, StructType: &irT, Exprs: args}}
}

func (c *checker) pipelineTextureBuiltin(name string, x *callExpr, out *[]shaderir.Stmt) (value, bool) {
	checkLayer := func(arg expr) shaderir.Expr {
		v := c.concrete(c.expr(arg, out), arg.at())
		if v.t.k != kI32 && v.t.k != kU32 {
			fail(arg.at(), "%s array layer and level must be i32 or u32, not %s", name, v.t)
		}
		return c.ir(v)
	}
	checkCoord := func(texT ty, arg expr) shaderir.Expr {
		var want ty
		switch texT.k {
		case kTexture2D, kTexture2DArray, kTextureDepth2D:
			want = vec(kF32, 2)
		case kTexture3D, kTextureCube:
			want = vec(kF32, 3)
		default:
			fail(arg.at(), "%s does not support texture type %s", name, texT)
		}
		return c.ir(c.convert(c.expr(arg, out), want, arg.at()))
	}
	checkTexAndSampler := func(comp bool) (ty, shaderir.Expr, shaderir.Expr) {
		tex := c.expr(x.args[0], out)
		switch tex.t.k {
		case kTexture2D, kTexture3D, kTextureCube, kTexture2DArray, kTextureDepth2D:
		default:
			fail(x.args[0].at(), "%s first argument must be a sampled texture, not %s", name, tex.t)
		}
		samp := c.expr(x.args[1], out)
		if comp {
			if samp.t.k != kSamplerComparison {
				fail(x.args[1].at(), "%s second argument must be sampler_comparison, not %s", name, samp.t)
			}
		} else if samp.t.k != kSampler {
			fail(x.args[1].at(), "%s second argument must be sampler, not %s", name, samp.t)
		}
		return tex.t, c.ir(tex), c.ir(samp)
	}

	offsetArg := func(texT ty, arg expr) shaderir.Expr {
		n := 2
		if texT.k == kTexture3D {
			n = 3
		}
		return c.ir(c.convert(c.expr(arg, out), vec(kI32, n), arg.at()))
	}
	f32Arg := func(arg expr) shaderir.Expr {
		return c.ir(c.convert(c.expr(arg, out), tF32, arg.at()))
	}
	sampledRet := func(texT ty) ty {
		if texT.k == kTextureDepth2D {
			return tF32
		}
		return vec(kF32, 4)
	}

	// IR argument order: (texture, sampler, coords[, layer for texture_2d_array], extra...). Emitters and the software VM tell the array layer apart from a 2D offset by the texture type.
	switch name {
	case "textureSample":
		if len(x.args) < 3 || len(x.args) > 4 {
			fail(x.at(), "textureSample takes 3 or 4 arguments")
		}
		texT, texIR, sampIR := checkTexAndSampler(false)
		args := []shaderir.Expr{texIR, sampIR, checkCoord(texT, x.args[2])}
		switch {
		case texT.k == kTexture2DArray:
			if len(x.args) != 4 {
				fail(x.at(), "textureSample on texture_2d_array<f32> takes 4 arguments (texture, sampler, uv, layer)")
			}
			args = append(args, checkLayer(x.args[3]))
		case len(x.args) == 4:
			if texT.k == kTextureCube {
				fail(x.args[3].at(), "textureSample on texture_cube<f32> takes no offset")
			}
			args = append(args, offsetArg(texT, x.args[3]))
		}
		retT := sampledRet(texT)
		return value{t: retT, e: builtinCall(shaderir.TextureSample, retT, args...)}, true
	case "textureSampleLevel":
		if len(x.args) < 4 || len(x.args) > 5 {
			fail(x.at(), "textureSampleLevel takes 4 or 5 arguments")
		}
		texT, texIR, sampIR := checkTexAndSampler(false)
		args := []shaderir.Expr{texIR, sampIR, checkCoord(texT, x.args[2])}
		switch texT.k {
		case kTexture2DArray:
			if len(x.args) != 5 {
				fail(x.at(), "textureSampleLevel on texture_2d_array<f32> takes 5 arguments (texture, sampler, uv, layer, level)")
			}
			args = append(args, checkLayer(x.args[3]), f32Arg(x.args[4]))
		case kTextureDepth2D:
			// texture_depth_2d takes an integer level, as on main.
			args = append(args, c.ir(c.concrete(c.expr(x.args[3], out), x.args[3].at())))
			if len(x.args) == 5 {
				args = append(args, offsetArg(texT, x.args[4]))
			}
		default:
			args = append(args, f32Arg(x.args[3]))
			if len(x.args) == 5 {
				if texT.k == kTextureCube {
					fail(x.args[4].at(), "textureSampleLevel on texture_cube<f32> takes no offset")
				}
				args = append(args, offsetArg(texT, x.args[4]))
			}
		}
		retT := sampledRet(texT)
		return value{t: retT, e: builtinCall(shaderir.TextureSampleLevel, retT, args...)}, true
	case "textureSampleBias":
		if len(x.args) < 4 || len(x.args) > 5 {
			fail(x.at(), "textureSampleBias takes 4 or 5 arguments")
		}
		texT, texIR, sampIR := checkTexAndSampler(false)
		if texT.k == kTextureDepth2D {
			fail(x.args[0].at(), "textureSampleBias does not take texture_depth_2d")
		}
		args := []shaderir.Expr{texIR, sampIR, checkCoord(texT, x.args[2])}
		switch texT.k {
		case kTexture2DArray:
			if len(x.args) != 5 {
				fail(x.at(), "textureSampleBias on texture_2d_array<f32> takes 5 arguments (texture, sampler, uv, layer, bias)")
			}
			args = append(args, checkLayer(x.args[3]), f32Arg(x.args[4]))
		default:
			args = append(args, f32Arg(x.args[3]))
			if len(x.args) == 5 {
				if texT.k == kTextureCube {
					fail(x.args[4].at(), "textureSampleBias on texture_cube<f32> takes no offset")
				}
				args = append(args, offsetArg(texT, x.args[4]))
			}
		}
		return value{t: vec(kF32, 4), e: builtinCall(shaderir.TextureSampleBias, vec(kF32, 4), args...)}, true
	case "textureSampleGrad":
		if len(x.args) < 5 || len(x.args) > 6 {
			fail(x.at(), "textureSampleGrad takes 5 or 6 arguments")
		}
		texT, texIR, sampIR := checkTexAndSampler(false)
		if texT.k == kTextureDepth2D {
			fail(x.args[0].at(), "textureSampleGrad does not take texture_depth_2d")
		}
		args := []shaderir.Expr{texIR, sampIR, checkCoord(texT, x.args[2])}
		gradT := vec(kF32, 2)
		if texT.k == kTextureCube || texT.k == kTexture3D {
			gradT = vec(kF32, 3)
		}
		grad := func(arg expr) shaderir.Expr { return c.ir(c.convert(c.expr(arg, out), gradT, arg.at())) }
		switch texT.k {
		case kTexture2DArray:
			if len(x.args) != 6 {
				fail(x.at(), "textureSampleGrad on texture_2d_array<f32> takes 6 arguments (texture, sampler, uv, layer, ddx, ddy)")
			}
			args = append(args, checkLayer(x.args[3]), grad(x.args[4]), grad(x.args[5]))
		default:
			args = append(args, grad(x.args[3]), grad(x.args[4]))
			if len(x.args) == 6 {
				if texT.k == kTextureCube {
					fail(x.args[5].at(), "textureSampleGrad on texture_cube<f32> takes no offset")
				}
				args = append(args, offsetArg(texT, x.args[5]))
			}
		}
		return value{t: vec(kF32, 4), e: builtinCall(shaderir.TextureSampleGrad, vec(kF32, 4), args...)}, true
	case "textureSampleCompare", "textureSampleCompareLevel":
		if len(x.args) < 4 || len(x.args) > 5 {
			fail(x.at(), "%s takes 4 or 5 arguments", name)
		}
		tex := c.expr(x.args[0], out)
		if tex.t.k != kTextureDepth2D {
			fail(x.args[0].at(), "%s expects texture_depth_2d, not %s", name, tex.t)
		}
		samp := c.expr(x.args[1], out)
		if samp.t.k != kSamplerComparison {
			fail(x.args[1].at(), "%s expects sampler_comparison, not %s", name, samp.t)
		}
		coord := c.convert(c.expr(x.args[2], out), vec(kF32, 2), x.args[2].at())
		ref := c.convert(c.expr(x.args[3], out), tF32, x.args[3].at())
		args := []shaderir.Expr{c.ir(tex), c.ir(samp), c.ir(coord), c.ir(ref)}
		if len(x.args) == 5 {
			args = append(args, offsetArg(tex.t, x.args[4]))
		}
		fn := shaderir.TextureSampleCompare
		if name == "textureSampleCompareLevel" {
			fn = shaderir.TextureSampleCompareLevel
		}
		return value{t: tF32, e: builtinCall(fn, tF32, args...)}, true
	case "textureLoad":
		if len(x.args) < 2 || len(x.args) > 4 {
			fail(x.at(), "textureLoad takes 2 to 4 arguments")
		}
		tex := c.expr(x.args[0], out)
		if tex.t.k == kTextureCube {
			fail(x.args[0].at(), "textureLoad does not take texture_cube<f32>")
		}
		args := []shaderir.Expr{c.ir(tex)}
		if isStorageTexture(tex.t) {
			if len(x.args) != 2 {
				fail(x.at(), "textureLoad on %s takes 2 arguments (texture, coords)", tex.t)
			}
			if tex.t.storageAccess == shaderir.StorageAccessWrite {
				fail(x.args[0].at(), "textureLoad requires a read or read_write storage texture")
			}
			n := storageTextureCoords(tex.t)
			coord := c.concrete(c.expr(x.args[1], out), x.args[1].at())
			if coord.t.k != kVec || coord.t.n != n || !isInt(coord.t.elem) {
				fail(x.args[1].at(), "textureLoad coordinates on %s must be vec%d<i32> or vec%d<u32>, not %s", tex.t, n, n, coord.t)
			}
			retT := storageTexelVecType(tex.t.storageFmt)
			args = append(args, c.ir(coord))
			return value{t: retT, e: builtinCall(shaderir.TextureLoad, retT, args...)}, true
		}
		if len(x.args) < 3 {
			fail(x.at(), "textureLoad takes 3 or 4 arguments")
		}
		if tex.t.k == kTexture2DArray {
			if len(x.args) != 4 {
				fail(x.at(), "textureLoad on texture_2d_array<f32> takes 4 arguments (texture, coords, layer, level)")
			}
			coord := c.concrete(c.expr(x.args[1], out), x.args[1].at())
			if coord.t.k != kVec || coord.t.n != 2 || !isInt(coord.t.elem) {
				fail(x.args[1].at(), "textureLoad coordinates must be vec2<i32> or vec2<u32>, not %s", coord.t)
			}
			args = append(args, c.ir(coord), checkLayer(x.args[2]), checkLayer(x.args[3]))
			return value{t: vec(kF32, 4), e: builtinCall(shaderir.TextureLoad, vec(kF32, 4), args...)}, true
		}
		if tex.t.k == kTexture3D {
			if len(x.args) != 3 {
				fail(x.at(), "textureLoad on texture_3d<f32> takes 3 arguments (texture, coords, level)")
			}
			coord := c.concrete(c.expr(x.args[1], out), x.args[1].at())
			if coord.t.k != kVec || coord.t.n != 3 || !isInt(coord.t.elem) {
				fail(x.args[1].at(), "textureLoad coordinates on texture_3d<f32> must be vec3<i32> or vec3<u32>, not %s", coord.t)
			}
			args = append(args, c.ir(coord), checkLayer(x.args[2]))
			return value{t: vec(kF32, 4), e: builtinCall(shaderir.TextureLoad, vec(kF32, 4), args...)}, true
		}
		for i := 1; i < len(x.args); i++ {
			a := x.args[i]
			args = append(args, c.ir(c.concrete(c.expr(a, out), a.at())))
		}
		retT := sampledRet(tex.t)
		return value{t: retT, e: builtinCall(shaderir.TextureLoad, retT, args...)}, true
	case "textureDimensions":
		if len(x.args) < 1 || len(x.args) > 2 {
			fail(x.at(), "textureDimensions takes 1 or 2 arguments")
		}
		tex := c.expr(x.args[0], out)
		if len(x.args) == 2 && (isStorageTexture(tex.t) || tex.t.k == kTextureMultisampled2D) {
			fail(x.at(), "textureDimensions on %s takes 1 argument", tex.t)
		}
		args := []shaderir.Expr{c.ir(tex)}
		if len(x.args) == 2 {
			args = append(args, checkLayer(x.args[1]))
		}
		retT := vec(kU32, 2)
		if tex.t.k == kTexture3D || tex.t.k == kTextureStorage3D {
			retT = vec(kU32, 3)
		}
		return value{t: retT, e: builtinCall(shaderir.TextureDimensions, retT, args...)}, true
	case "textureStore":
		if len(x.args) != 3 {
			fail(x.at(), "textureStore takes 3 arguments (texture, coords, value)")
		}
		tex := c.expr(x.args[0], out)
		if !isStorageTexture(tex.t) {
			fail(x.args[0].at(), "textureStore requires a storage texture, not %s", tex.t)
		}
		if tex.t.storageAccess == shaderir.StorageAccessRead {
			fail(x.args[0].at(), "textureStore requires a write or read_write storage texture")
		}
		n := storageTextureCoords(tex.t)
		coord := c.concrete(c.expr(x.args[1], out), x.args[1].at())
		if coord.t.k != kVec || coord.t.n != n || !isInt(coord.t.elem) {
			fail(x.args[1].at(), "textureStore coords on %s must be vec%d<i32> or vec%d<u32>, not %s", tex.t, n, n, coord.t)
		}
		val := c.convert(c.expr(x.args[2], out), storageTexelVecType(tex.t.storageFmt), x.args[2].at())
		c.cur.info.writes = true
		return value{t: tNone, e: builtinCall(shaderir.TextureStore, tNone, c.ir(tex), c.ir(coord), c.ir(val))}, true
	case "arrayLength":
		if len(x.args) != 1 {
			fail(x.at(), "arrayLength takes 1 argument")
		}
		v := c.expr(x.args[0], out)
		arrT := v.t
		if arrT.k == kPtr && arrT.arr != nil {
			arrT = *arrT.arr
		}
		if arrT.k != kArray || arrT.n != 0 {
			fail(x.args[0].at(), "arrayLength requires a runtime-sized storage array, not %s", v.t)
		}
		return value{t: tU32, e: builtinCall(shaderir.ArrayLength, tU32, v.e)}, true
	case "workgroupBarrier":
		if len(x.args) != 0 {
			fail(x.at(), "workgroupBarrier takes no arguments")
		}
		c.useComputeOnly(name, x.at())
		return value{t: tNone, e: builtinCall(shaderir.WorkgroupBarrier, tNone)}, true
	case "storageBarrier":
		if len(x.args) != 0 {
			fail(x.at(), "storageBarrier takes no arguments")
		}
		c.useComputeOnly(name, x.at())
		return value{t: tNone, e: builtinCall(shaderir.StorageBarrier, tNone)}, true
	}
	return value{}, false
}

var (
	atomicCASResultU32 = &structType{
		name: "__atomic_compare_exchange_result_u32",
		fields: []structField{
			{name: "old_value", t: tU32},
			{name: "exchanged", t: tBool},
		},
		state:   2,
		builtin: true,
	}
	atomicCASResultI32 = &structType{
		name: "__atomic_compare_exchange_result_i32",
		fields: []structField{
			{name: "old_value", t: tI32},
			{name: "exchanged", t: tBool},
		},
		state:   2,
		builtin: true,
	}
)

func atomicCompareExchangeResultTy(elem kind) ty {
	if elem == kI32 {
		return ty{k: kStruct, st: atomicCASResultI32}
	}
	return ty{k: kStruct, st: atomicCASResultU32}
}

func (c *checker) freezePointerExpr(e shaderir.Expr, out *[]shaderir.Stmt) shaderir.Expr {
	switch e.Type {
	case shaderir.FieldSelector:
		base := c.freezePointerExpr(e.Exprs[0], out)
		e.Exprs = []shaderir.Expr{base, e.Exprs[1]}
		return e
	case shaderir.Index:
		base := c.freezePointerExpr(e.Exprs[0], out)
		idx := e.Exprs[1]
		if idx.Type != shaderir.NumberExpr {
			idxT := tI32
			if idx.Unsigned {
				idxT = tU32
			}
			tmp := c.newLocal(idxT)
			*out = append(*out, assign(local(tmp, idxT), idx))
			idx = local(tmp, idxT)
		}
		e.Exprs = []shaderir.Expr{base, idx}
		return e
	}
	return e
}

// fragmentOnlyBuiltins take derivatives, stated or implied by the mip level they pick, which only a fragment shader has.
var fragmentOnlyBuiltins = map[string]bool{
	"dpdx": true, "dpdxCoarse": true, "dpdxFine": true,
	"dpdy": true, "dpdyCoarse": true, "dpdyFine": true,
	"fwidth": true, "fwidthCoarse": true, "fwidthFine": true,
	"textureSample": true, "textureSampleBias": true, "textureSampleCompare": true,
}

// useFragmentOnly records that the function being written uses name, for checkFragmentOnly: a helper has no stage of its own, only those of the entry points that reach it.
func (c *checker) useFragmentOnly(name string, pos int) {
	if c.cur != nil && c.cur.info.fragmentOnly == nil {
		c.cur.info.fragmentOnly = &stageOnlyUse{name: name, pos: pos}
	}
}

// checkFragmentOnly fails when entry, a vertex or compute entry point as stage says, or a function it reaches uses what WGSL allows only in a fragment shader (#6053).
func checkFragmentOnly(entry *fnInfo, stage string) {
	refuseUse(entry, stage, func(f *fnInfo) *stageOnlyUse { return f.fragmentOnly })
}

// checkAtomics fails when entry, a vertex entry point, or a function it reaches calls an atomic built-in, which WGSL allows in every other stage (#6784).
func checkAtomics(entry *fnInfo) {
	refuseUse(entry, "vertex", func(f *fnInfo) *stageOnlyUse { return f.atomics })
}

// refuseUse fails when entry, whose stage does not allow what use returns, or a function it reaches has such a use.
func refuseUse(entry *fnInfo, stage string, use func(*fnInfo) *stageOnlyUse) {
	f, u := reachedUse(entry, use)
	switch {
	case u == nil:
	case f == entry:
		fail(u.pos, "%s is not allowed in a %s shader", u.name, stage)
	default:
		fail(u.pos, "%s is not allowed in a %s shader, and @%s %s reaches it through %s", u.name, stage, stage, entry.decl.name, f.decl.name)
	}
}

// useComputeOnly records that the function being written calls the barrier name, for checkComputeOnly.
func (c *checker) useComputeOnly(name string, pos int) {
	if c.cur == nil {
		fail(pos, "the call is not a constant")
	}
	if c.cur.info.computeOnly == nil {
		c.cur.info.computeOnly = &stageOnlyUse{name: name, pos: pos}
	}
	c.cur.info.waits = true
	c.cur.info.hasUniformityReq = true
}

// checkComputeOnly fails when entry, a vertex or fragment entry point as stage says, or a function it reaches calls a barrier, which WGSL allows only in a compute shader (#5453).
func checkComputeOnly(entry *fnInfo, stage string) {
	f, use := reachedUse(entry, func(f *fnInfo) *stageOnlyUse { return f.computeOnly })
	switch {
	case use == nil:
	case f == entry:
		fail(use.pos, "%s is only allowed in @compute shaders", use.name)
	default:
		fail(use.pos, "%s is only allowed in @compute shaders, and @%s %s reaches it through %s", use.name, stage, entry.decl.name, f.decl.name)
	}
}

// reachedUse returns the first function, entry or one it reaches at any depth of calls, for which use has an answer, and that answer.
func reachedUse(entry *fnInfo, use func(*fnInfo) *stageOnlyUse) (*fnInfo, *stageOnlyUse) {
	seen := map[*fnInfo]bool{}
	var walk func(*fnInfo) (*fnInfo, *stageOnlyUse)
	walk = func(f *fnInfo) (*fnInfo, *stageOnlyUse) {
		if seen[f] {
			return nil, nil
		}
		seen[f] = true
		if u := use(f); u != nil {
			return f, u
		}
		for _, g := range f.calls {
			if g, u := walk(g); u != nil {
				return g, u
			}
		}
		return nil, nil
	}
	return walk(entry)
}

func reachWorkgroup(f *fnInfo) bool {
	seen := map[*fnInfo]bool{}
	var walk func(*fnInfo) bool
	walk = func(cur *fnInfo) bool {
		if cur == nil || seen[cur] {
			return false
		}
		seen[cur] = true
		if cur.usesWorkgroup {
			return true
		}
		return slices.ContainsFunc(cur.calls, walk)
	}
	return walk(f)
}

func (c *checker) pipelineAtomicBuiltin(name string, x *callExpr, out *[]shaderir.Stmt) (value, bool) {
	var irFn shaderir.BuiltinFunc
	var wantArgs int
	switch name {
	case "atomicLoad":
		irFn, wantArgs = shaderir.AtomicLoad, 1
	case "atomicStore":
		irFn, wantArgs = shaderir.AtomicStore, 2
	case "atomicAdd":
		irFn, wantArgs = shaderir.AtomicAdd, 2
	case "atomicSub":
		irFn, wantArgs = shaderir.AtomicSub, 2
	case "atomicMax":
		irFn, wantArgs = shaderir.AtomicMax, 2
	case "atomicMin":
		irFn, wantArgs = shaderir.AtomicMin, 2
	case "atomicAnd":
		irFn, wantArgs = shaderir.AtomicAnd, 2
	case "atomicOr":
		irFn, wantArgs = shaderir.AtomicOr, 2
	case "atomicXor":
		irFn, wantArgs = shaderir.AtomicXor, 2
	case "atomicExchange":
		irFn, wantArgs = shaderir.AtomicExchange, 2
	case "atomicCompareExchangeWeak":
		irFn, wantArgs = shaderir.AtomicCompareExchangeWeak, 3
	default:
		return value{}, false
	}
	if c.cur == nil {
		fail(x.at(), "the call is not a constant")
	}
	if c.cur.info.atomics == nil {
		c.cur.info.atomics = &stageOnlyUse{name: name, pos: x.at()}
	}
	if len(x.args) != wantArgs {
		fail(x.at(), "%s takes %d argument(s), not %d", name, wantArgs, len(x.args))
	}
	ptr := c.expr(x.args[0], out)
	if ptr.t.k != kPtr || ptr.t.arr == nil || ptr.t.arr.k != kAtomic {
		fail(x.args[0].at(), "%s first argument must be a pointer to atomic<i32> or atomic<u32>, not %s", name, ptr.t)
	}
	if !ptr.mutable || (ptr.t.ptrSpace != "storage" && ptr.t.ptrSpace != "workgroup") {
		fail(x.args[0].at(), "%s requires a read_write storage or workgroup atomic", name)
	}
	elemT := ty{k: ptr.t.arr.elem}
	if irFn != shaderir.AtomicLoad {
		c.cur.info.writes = true
	}
	switch irFn {
	case shaderir.AtomicLoad:
		call := builtinCall(shaderir.AtomicLoad, elemT, ptr.e)
		idx := c.newLocal(elemT)
		*out = append(*out, assign(local(idx, elemT), call))
		return value{t: elemT, e: local(idx, elemT)}, true
	case shaderir.AtomicStore:
		val := c.convert(c.expr(x.args[1], out), elemT, x.args[1].at())
		call := builtinCall(shaderir.AtomicStore, elemT, ptr.e, c.ir(val))
		return value{t: tNone, e: call}, true
	case shaderir.AtomicCompareExchangeWeak:
		cmp := c.convert(c.expr(x.args[1], out), elemT, x.args[1].at())
		val := c.convert(c.expr(x.args[2], out), elemT, x.args[2].at())
		resT := atomicCompareExchangeResultTy(elemT.k)
		call := builtinCall(shaderir.AtomicCompareExchangeWeak, elemT, ptr.e, c.ir(cmp), c.ir(val))
		idx := c.newLocal(resT)
		*out = append(*out, assign(local(idx, resT), call))
		return value{t: resT, e: local(idx, resT)}, true
	default:
		val := c.convert(c.expr(x.args[1], out), elemT, x.args[1].at())
		call := builtinCall(irFn, elemT, ptr.e, c.ir(val))
		idx := c.newLocal(elemT)
		*out = append(*out, assign(local(idx, elemT), call))
		return value{t: elemT, e: local(idx, elemT)}, true
	}
}

func storageTexelVecType(f shaderir.StorageTextureFormat) ty {
	switch f {
	case shaderir.StorageFormatR32Uint:
		return vec(kU32, 4)
	case shaderir.StorageFormatR32Sint:
		return vec(kI32, 4)
	default:
		return vec(kF32, 4)
	}
}

func parseStorageTextureFormat(name string) (shaderir.StorageTextureFormat, bool) {
	switch name {
	case "rgba8unorm":
		return shaderir.StorageFormatRGBA8Unorm, true
	case "rgba16float":
		return shaderir.StorageFormatRGBA16Float, true
	case "rgba32float":
		return shaderir.StorageFormatRGBA32Float, true
	case "r32float":
		return shaderir.StorageFormatR32Float, true
	case "r32uint":
		return shaderir.StorageFormatR32Uint, true
	case "r32sint":
		return shaderir.StorageFormatR32Sint, true
	default:
		return shaderir.StorageFormatUndefined, false
	}
}

func parseStorageAccess(name string) (shaderir.StorageAccess, bool) {
	switch name {
	case "read":
		return shaderir.StorageAccessRead, true
	case "write":
		return shaderir.StorageAccessWrite, true
	case "read_write":
		return shaderir.StorageAccessReadWrite, true
	default:
		return 0, false
	}
}

func parseWorkgroupSize(attrs []attr, pos int, fnName string) [3]uint32 {
	for _, a := range attrs {
		if a.name != "workgroup_size" {
			continue
		}
		if len(a.args) < 1 || len(a.args) > 3 {
			fail(a.pos, "@workgroup_size takes 1 to 3 positive integer arguments")
		}
		ws := [3]uint32{1, 1, 1}
		for i, raw := range a.args {
			v, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || v == 0 {
				fail(a.pos, "@workgroup_size argument %q must be a positive integer", raw)
			}
			ws[i] = uint32(v)
		}
		return ws
	}
	fail(pos, "@compute %s requires @workgroup_size(X[, Y[, Z]])", fnName)
	return [3]uint32{1, 1, 1}
}

func parseComputeField(name string, t ty, attrs []attr, pos int, fieldIdx int) stageFieldBinding {
	fb := stageFieldBinding{fieldIdx: fieldIdx, name: name, t: t}
	b, ok := attrString(attrs, "builtin")
	if !ok {
		fail(pos, "@compute parameter %s requires a compute @builtin(...)", name)
	}
	checkBuiltinUse(name, b, pos, computeInput)
	switch b {
	case "global_invocation_id":
		if !t.equal(vec(kU32, 3)) {
			fail(pos, "@builtin(global_invocation_id) must have type vec3<u32>, not %s", t)
		}
		fb.builtin = shaderir.BuiltinGlobalInvocationID
	case "local_invocation_id":
		if !t.equal(vec(kU32, 3)) {
			fail(pos, "@builtin(local_invocation_id) must have type vec3<u32>, not %s", t)
		}
		fb.builtin = shaderir.BuiltinLocalInvocationID
	case "workgroup_id":
		if !t.equal(vec(kU32, 3)) {
			fail(pos, "@builtin(workgroup_id) must have type vec3<u32>, not %s", t)
		}
		fb.builtin = shaderir.BuiltinWorkgroupID
	case "num_workgroups":
		if !t.equal(vec(kU32, 3)) {
			fail(pos, "@builtin(num_workgroups) must have type vec3<u32>, not %s", t)
		}
		fb.builtin = shaderir.BuiltinNumWorkgroups
	case "local_invocation_index":
		if !t.equal(tU32) {
			fail(pos, "@builtin(local_invocation_index) must have type u32, not %s", t)
		}
		fb.builtin = shaderir.BuiltinLocalInvocationIndex
	default:
		fail(pos, "unsupported compute @builtin(%s)", b)
	}
	return fb
}

func entryStage(attrs []attr) string {
	for _, a := range attrs {
		if a.name == "vertex" || a.name == "fragment" || a.name == "compute" {
			return a.name
		}
	}
	return ""
}

func attrUint(attrs []attr, name string) (uint32, bool) {
	for _, a := range attrs {
		if a.name == name {
			if len(a.args) != 1 {
				fail(a.pos, "@%s takes one integer argument", name)
			}
			v, err := strconv.ParseUint(a.args[0], 10, 32)
			if err != nil {
				fail(a.pos, "@%s argument %q is not a non-negative integer", name, a.args[0])
			}
			return uint32(v), true
		}
	}
	return 0, false
}

func attrString(attrs []attr, name string) (string, bool) {
	for _, a := range attrs {
		if a.name == name && len(a.args) >= 1 {
			return a.args[0], true
		}
	}
	return "", false
}

// stageUse is where a stage input or output sits, which decides the built-ins WGSL allows on it.
type stageUse uint8

const (
	vertexInput stageUse = iota
	vertexOutput
	fragmentInput
	fragmentOutput
	computeInput
)

func (u stageUse) String() string {
	return [...]string{"@vertex input", "@vertex output", "@fragment input", "@fragment output", "@compute input"}[u]
}

// builtinUses lists where the WGSL spec allows each built-in value, so one in the wrong stage or direction is refused rather than read as something else, as Tint and Naga refuse it (#5912). Built-ins NSGo does not implement are listed too, so a misplaced one gets the same error as on the web.
var builtinUses = map[string][]stageUse{
	"position":               {vertexOutput, fragmentInput},
	"vertex_index":           {vertexInput},
	"instance_index":         {vertexInput},
	"front_facing":           {fragmentInput},
	"frag_depth":             {fragmentOutput},
	"sample_index":           {fragmentInput},
	"sample_mask":            {fragmentInput, fragmentOutput},
	"clip_distances":         {vertexOutput},
	"primitive_index":        {fragmentInput},
	"local_invocation_id":    {computeInput},
	"local_invocation_index": {computeInput},
	"global_invocation_id":   {computeInput},
	"workgroup_id":           {computeInput},
	"num_workgroups":         {computeInput},
}

// checkBuiltinUse fails when WGSL does not allow built-in b, which name declares, at use.
func checkBuiltinUse(name, b string, pos int, use stageUse) {
	uses, known := builtinUses[b]
	if !known || slices.Contains(uses, use) {
		return
	}
	where := make([]string, len(uses))
	for i, u := range uses {
		where[i] = u.String()
	}
	fail(pos, "%s: @builtin(%s) is a %s, not a %s", name, b, strings.Join(where, " or "), use)
}

// parseStageField reads the built-in or location of a vertex or fragment input or output at use.
func parseStageField(name string, t ty, attrs []attr, pos int, fieldIdx int, use stageUse) stageFieldBinding {
	if containsAtomic(t) {
		fail(pos, "stage input/output %s cannot contain atomic types", name)
	}
	fb := stageFieldBinding{fieldIdx: fieldIdx, name: name, t: t}
	if b, ok := attrString(attrs, "builtin"); ok {
		checkBuiltinUse(name, b, pos, use)
		switch b {
		case "position":
			if !t.equal(vec(kF32, 4)) {
				fail(pos, "@builtin(position) must have type vec4<f32>, not %s", t)
			}
			fb.builtin = shaderir.BuiltinPosition
		case "vertex_index":
			if t.k != kU32 {
				fail(pos, "@builtin(vertex_index) must have type u32, not %s", t)
			}
			fb.builtin = shaderir.BuiltinVertexIndex
		case "instance_index":
			if t.k != kU32 {
				fail(pos, "@builtin(instance_index) must have type u32, not %s", t)
			}
			fb.builtin = shaderir.BuiltinInstanceIndex
		case "front_facing":
			if t.k != kBool {
				fail(pos, "@builtin(front_facing) must have type bool, not %s", t)
			}
			fb.builtin = shaderir.BuiltinFrontFacing
		case "frag_depth":
			if t.k != kF32 {
				fail(pos, "@builtin(frag_depth) must have type f32, not %s", t)
			}
			fb.builtin = shaderir.BuiltinFragDepth
		default:
			if _, known := builtinUses[b]; known {
				fail(pos, "%s: @builtin(%s) is not supported yet", name, b)
			}
			fail(pos, "%s: unknown @builtin(%s)", name, b)
		}
		return fb
	}
	loc, ok := attrUint(attrs, "location")
	if !ok {
		fail(pos, "stage input/output %s requires @location(N) or @builtin(...)", name)
	}
	fb.loc = loc
	fb.hasLoc = true
	if interp, ok := attrString(attrs, "interpolate"); ok {
		switch interp {
		case "flat":
			fb.interp = shaderir.InterpFlat
		case "linear":
			fb.interp = shaderir.InterpLinear
		case "perspective":
			fb.interp = shaderir.InterpPerspective
		default:
			fail(pos, "unsupported @interpolate(%s)", interp)
		}
	}
	return fb
}

// uniformLayoutError returns the first WGSL uniform-address-space layout rule
// violated by the natural layout of t. These rules restrict which types can
// be bound as uniforms without changing their offsets or size.
func uniformLayoutError(t shaderir.Type, prefix string) (member, reason string, ok bool) {
	switch t.Main {
	case shaderir.Mat2, shaderir.Mat3x2, shaderir.Mat4x2:
		return prefix, fmt.Sprintf("has type mat%dx2<f32>, whose 8-byte columns diverge from 16-byte GLSL std140 and HLSL cbuffer layout; use mat%dx4<f32> or vec4<f32> fields in uniform buffers", t.MatrixCols(), t.MatrixCols()), true
	case shaderir.Array:
		if len(t.Sub) == 0 {
			return "", "", false
		}
		if stride := t.Sub[0].StorageStride(); stride%16 != 0 {
			return prefix, fmt.Sprintf("array elements are %d bytes apart; uniform arrays need a multiple of 16, such as array<vec4<f32>, N>", stride), true
		}
		return uniformLayoutError(t.Sub[0], prefix)
	case shaderir.Struct:
		for i, f := range t.Sub {
			name := fmt.Sprintf("field%d", i)
			if i < len(t.FieldNames) && t.FieldNames[i] != "" {
				name = t.FieldNames[i]
			}
			path := name
			if prefix != "" {
				path = prefix + "." + name
			}
			offset := t.StorageStructFieldOffset(i)
			if (f.Main == shaderir.Struct || f.Main == shaderir.Array) && offset%16 != 0 {
				return path, fmt.Sprintf("starts at offset %d, which is not a multiple of 16; add padding before this member", offset), true
			}
			if i > 0 {
				previous := t.Sub[i-1]
				if previous.Main == shaderir.Struct || previous.Main == shaderir.Array {
					previousEnd := t.StorageStructFieldOffset(i-1) + roundUp16(previous.StorageSizeBytes())
					if offset < previousEnd {
						return path, fmt.Sprintf("starts at offset %d, before the required offset %d after the preceding %v member; add padding", offset, previousEnd, previous.Main), true
					}
				}
			}
			if member, reason, ok := uniformLayoutError(f, path); ok {
				return member, reason, true
			}
		}
	}
	return "", "", false
}

func roundUp16(n int) int {
	return (n + 15) / 16 * 16
}
