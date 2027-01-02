package wgsl

import (
	"go/constant"
	"go/token"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// maxExprDepth bounds checker recursion on nested expressions. The
// source-size cap admits ~240k one-byte operators, whose checker
// frames overflow the goroutine stack (a fatal error, not a bail)
// long before the cap matters, so nesting fails as an error first.
const maxExprDepth = 10000

// checker checks a module and writes it as the IR, one function at a
// time.
type checker struct {
	m *module
	// user is the length of the app's source, before the built-ins: what
	// lies past it may use the intrinsics and names starting with __.
	user          int
	pipeline      bool
	rayQuery      bool
	prog          *shaderir.Program
	global        *scope
	builtins      *resolvedBuiltins
	builtinFnBase int
	locals        []localSym
	localMarks    []int
	localBase     int
	markBase      int
	localBuf      [16]localSym
	markBuf       [8]int
	fns           []*fnInfo
	cur           *fnState
	// nsh is the IR uniform holding time, progress and overflow;
	// pictures how many textures the program reads.
	nsh      int
	pictures int
	uniforms map[string]uniformInfo
	// declared is whether the source declares struct Uniforms.
	declared bool
	members  []Uniform
	// inInit is true while evaluating module-scope var<private> initializers.
	inInit   bool
	bodies   map[*fnInfo]shaderir.Func // the functions compiled wrote
	initPriv *shaderir.Func
	// depth is the expression nesting checker.expr is inside.
	depth int
}

type uniformInfo struct {
	index int
	t     ty
}

type symKind int

const (
	symLocal symKind = iota
	symConst
	symFn
	symType
	symBuiltin // nsh, uniforms
	symBinding // @group/@binding var in pipeline mode
	symExpr    // custom IR expression (e.g. stage built-in input)
	symPrivate
	symWorkgroup
)

type symbol struct {
	kind      symKind
	t         ty
	local     int
	binding   int
	addrSpace string
	root      ptrRoot
	expr      shaderir.Expr
	mutable   bool
	// val is a const's value, or nil for one written again where it is
	// used (init, read in the module's scope).
	val       *value
	init      expr
	alias     *aliasDecl
	constDecl *declStmt
	state     int // 0=unvisited, 1=resolving, 2=resolved
	fn        *fnInfo
	name      string
}

type localSym struct {
	name string
	sym  *symbol
}

type scope struct {
	names map[string]*symbol
}

func (c *checker) push() {
	if c.locals == nil {
		c.locals = c.localBuf[:0]
		c.localMarks = c.markBuf[:0]
	}
	c.localMarks = append(c.localMarks, len(c.locals))
}

func (c *checker) pop() {
	n := len(c.localMarks) - 1
	mark := c.localMarks[n]
	c.localMarks = c.localMarks[:n]
	c.locals = c.locals[:mark]
}

func (c *checker) lookupBuiltin(name string) *symbol {
	bm := c.builtins
	if bm == nil {
		return nil
	}
	if sym := bm.structSyms[name]; sym != nil {
		return sym
	}
	if idx, ok := bm.fnIdx[name]; ok {
		bf := bm.fns[idx]
		info := &fnInfo{
			decl:   bf.decl,
			index:  c.builtinFnBase + idx,
			params: bf.params,
			ret:    bf.ret,
		}
		c.fns = append(c.fns, info)
		sym := &symbol{kind: symFn, fn: info, name: bf.decl.name}
		c.global.names[name] = sym
		return sym
	}
	return nil
}

func (c *checker) lookupGlobal(name string) *symbol {
	if sym := c.global.names[name]; sym != nil {
		return sym
	}
	return c.lookupBuiltin(name)
}

func (c *checker) lookup(name string) *symbol {
	for i := len(c.locals) - 1; i >= c.localBase; i-- {
		if c.locals[i].name == name {
			return c.locals[i].sym
		}
	}
	return c.lookupGlobal(name)
}

func (c *checker) nextHelperIndex() int {
	if c.builtins != nil {
		return c.builtinFnBase + len(c.builtins.fns)
	}
	return len(c.fns)
}

func (c *checker) declare(name string, pos int, sym *symbol) {
	if strings.HasPrefix(name, "__") && pos < c.user {
		fail(pos, "a name starting with __ is reserved")
	}
	if _, ok := lookupBuiltinType(name); ok {
		fail(pos, "%s is a type", name)
	}
	if len(c.localMarks) == c.markBase {
		if c.global.names[name] != nil {
			fail(pos, "%s is declared twice", name)
		}
		if c.builtins != nil {
			if stSym := c.builtins.structSyms[name]; stSym != nil {
				fail(stSym.t.st.decl.pos, "%s is declared twice", name)
			}
			if idx, ok := c.builtins.fnIdx[name]; ok {
				fail(c.builtins.fns[idx].decl.pos, "%s is declared twice", name)
			}
		}
		if builtin(name) != nil && pos < c.user {
			fail(pos, "%s is a built-in function", name)
		}
		sym.name = name
		c.global.names[name] = sym
		return
	}
	mark := c.localMarks[len(c.localMarks)-1]
	for i := mark; i < len(c.locals); i++ {
		if c.locals[i].name == name {
			fail(pos, "%s is declared twice", name)
		}
	}
	sym.name = name
	c.locals = append(c.locals, localSym{name: name, sym: sym})
}

type privatePtrCall struct {
	callee  *fnInfo
	privIdx int
	name    string
	pos     int
}

// fnInfo is a function's signature and what it reads, for the program's
// inputs and whether it animates.
type fnInfo struct {
	decl             *fnDecl
	index            int
	params           []ty
	ret              ty
	readsTime        bool
	usesWorkgroup    bool
	textures         uint8 // the pictures it samples, a bit each
	calls            []*fnInfo
	privates         map[int]bool
	privatePtrCalls  []privatePtrCall
	fragmentOnly     *stageOnlyUse // the first use of what only fragment shaders have, nil for none
	computeOnly      *stageOnlyUse // the first barrier, nil for none
	atomics          *stageOnlyUse // the first atomic built-in, nil for none
	state            uint8         // 1 while its body is written, 2 after
	writes           bool          // it, or a function it calls, writes memory other than function variables
	discards         bool          // it, or a function it calls, discards
	waits            bool          // it, or a function it calls, waits at a barrier
	hasUniformityReq bool          // it directly calls a barrier, derivative, or implicit-LOD sampling built-in
	uniformity       *fnUniformity // cached WGSL §15.2 uniformity summary for helper functions
}

// stageOnlyUse is a statement or built-in that WGSL allows only in functions reached from entry points of some stages, where a function uses it.
type stageOnlyUse struct {
	name string
	pos  int
}

// fnState is the function being written: its IR block, which holds all
// its locals (nested blocks hold none), and the loops and switches around
// the statement being written.
type fnState struct {
	info     *fnInfo
	params   int
	top      *shaderir.Block
	blocks   []*shaderir.Block
	flows    []*flow
	hoists   []hoist
	lone     *callExpr // the call the statement being written may keep in its expression, nil for none
	stage    string    // "", "vertex", or "fragment"
	onReturn func(v value, out *[]shaderir.Stmt)
}

// hoist is a call written as a statement of its own before the expression it is in, and what it may change.
type hoist struct {
	memory bool      // storage, workgroup or private memory
	roots  []ptrRoot // the variables it takes pointers to
}

// flowKind is what a break or a continue leaves, as the IR writes WGSL's
// loops and switches.
type flowKind int

const (
	// flowLoop is an IR loop that is the WGSL loop: break and continue
	// are the IR's.
	flowLoop flowKind = iota
	// flowBody is a one-pass IR loop around a loop's body that has a
	// continuing part: continue is the IR's break, and break sets brk and
	// breaks, so the loop around breaks too.
	flowBody
	// flowSwitch is a one-pass IR loop around a switch whose cases break:
	// break is the IR's, and continue sets cont and breaks, so what
	// follows the switch continues.
	flowSwitch
)

type flow struct {
	kind      flowKind
	brk, cont int
	contUsed  bool
}

func (c *checker) newLocal(t ty) int {
	f := c.cur
	f.top.LocalVars = append(f.top.LocalVars, t.ir())
	return f.params + len(f.top.LocalVars) - 1
}

// newCounter is a for loop's counter, which the loop declares.
func (c *checker) newCounter() int {
	f := c.cur
	f.top.LocalVars = append(f.top.LocalVars, shaderir.Type{})
	return f.params + len(f.top.LocalVars) - 1
}

func (c *checker) newBlock() *shaderir.Block {
	b := &shaderir.Block{}
	c.cur.blocks = append(c.cur.blocks, b)
	return b
}

func local(idx int, t ty) shaderir.Expr {
	return mk(shaderir.Expr{Type: shaderir.LocalVariable, Index: idx}, t)
}

func privateVar(idx int, t ty) shaderir.Expr {
	return mk(shaderir.Expr{Type: shaderir.PrivateVariable, Index: idx}, t)
}

func assign(lhs, rhs shaderir.Expr) shaderir.Stmt {
	return shaderir.Stmt{Type: shaderir.Assign, Exprs: []shaderir.Expr{lhs, rhs}}
}

// mk marks e of type t, as the writers read it: unsigned for u32.
func mk(e shaderir.Expr, t ty) shaderir.Expr {
	e.Unsigned = t.concrete().scalar() == kU32
	return e
}

// check checks the module and writes the program.
func (c *checker) check() {
	bm := nshBuiltins()
	c.global = &scope{names: make(map[string]*symbol, len(c.m.order)+8)}
	c.builtins = bm
	c.uniforms = map[string]uniformInfo{}
	p := c.prog

	// The bridge's uniforms, which platforms set (package shader), then
	// the built-ins' and the app's.
	p.UniformNames = []string{"__rectSize", "__scale"}
	p.Uniforms = []shaderir.Type{{Main: shaderir.Vec2}, {Main: shaderir.Float}}
	p.Varyings = []shaderir.Type{{Main: shaderir.Vec2}}

	// Pass 1: register all module-scope declarations so they may reference one another in any order.
	var privSyms []*symbol
	var constSyms []*symbol
	for _, a := range c.m.aliases {
		c.declare(a.name, a.pos, &symbol{kind: symType, alias: a})
	}
	for _, s := range c.m.structs {
		if s.name == "Uniforms" {
			c.declared = true
			c.declare(s.name, s.pos, &symbol{kind: symType})
			continue
		}
		st := &structType{name: s.name, decl: s, builtin: s.pos >= c.user}
		c.declare(s.name, s.pos, &symbol{kind: symType, t: ty{k: kStruct, st: st}})
	}
	for _, g := range c.m.globals {
		switch {
		case g.kind == "var" && g.space == "private":
			sym := &symbol{kind: symPrivate, constDecl: g}
			c.declare(g.name, g.pos, sym)
			privSyms = append(privSyms, sym)
		case g.kind == "var":
			if g.space == "uniform" || g.space == "storage" || g.space == "workgroup" || g.space == "" {
				fail(g.pos, "a shader declares no resources: it reads nsh and uniforms")
			}
			fail(g.pos, "the address space %s is not WGSL's", g.space)
		default:
			if g.init == nil {
				fail(g.pos, "the const %s has no value", g.name)
			}
			sym := &symbol{kind: symConst, constDecl: g}
			c.declare(g.name, g.pos, sym)
			constSyms = append(constSyms, sym)
		}
	}
	c.fns = make([]*fnInfo, 0, len(c.m.fns)+4)
	for _, f := range c.m.fns {
		for _, a := range f.attrs {
			switch a.name {
			case "vertex", "fragment", "compute":
				fail(a.pos, "a shader declares no entry points: it defines fn shade(uv: vec2f) -> vec4f")
			}
		}
		info := &fnInfo{decl: f, index: len(c.fns)}
		c.fns = append(c.fns, info)
		c.declare(f.name, f.pos, &symbol{kind: symFn, fn: info})
	}
	userFnCount := len(c.fns)
	c.builtinFnBase = userFnCount

	// Pass 2: resolve aliases, structs, uniforms, consts, user function signatures, and var<private> globals.
	for _, a := range c.m.aliases {
		c.resolveAlias(c.global.names[a.name])
	}
	for _, s := range c.m.structs {
		if s.name == "Uniforms" {
			continue
		}
		c.resolveStruct(c.global.names[s.name].t.st)
	}
	c.uniformsOf()
	for _, sym := range constSyms {
		c.resolveConst(sym)
	}
	for _, info := range c.fns[:userFnCount] {
		f := info.decl
		for _, prm := range f.params {
			t := c.resolveType(prm.typ)
			if hasRuntimeSizedArray(t) {
				fail(prm.pos, "a function cannot take a runtime-sized array")
			}
			if t.k != kPtr && !isConstructible(t) {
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
			if !isConstructible(info.ret) {
				fail(f.ret.pos, "a function cannot return %s", info.ret)
			}
		}
	}
	initPriv, initCalls := c.initPrivates(privSyms)

	for _, a := range c.m.asserts {
		v := c.constant(a.x)
		if v.t.k != kBool {
			fail(a.pos, "const_assert takes a bool")
		}
		if !constant.BoolVal(v.c) {
			fail(a.pos, "the assertion fails")
		}
	}

	shade := c.global.names["shade"]
	if shade == nil || shade.kind != symFn {
		fail(c.user, "the shader defines no fn shade(uv: vec2f) -> vec4f")
	}
	if d := shade.fn; len(d.params) != 1 || !d.params[0].equal(vec(kF32, 2)) || !d.ret.equal(vec(kF32, 4)) {
		fail(d.decl.pos, "shade must be fn shade(uv: vec2f) -> vec4f")
	}

	// Compile all user functions (so errors in unused user functions are still reported), __nsh_fragment, and only the built-in helpers they reach.
	compiled := map[*fnInfo]bool{}
	var queue []*fnInfo
	enqueue := func(f *fnInfo) {
		if !compiled[f] {
			compiled[f] = true
			queue = append(queue, f)
		}
	}
	entry := c.lookupGlobal("__nsh_fragment").fn
	for _, f := range c.fns[:userFnCount] {
		enqueue(f)
	}
	enqueue(entry)
	for _, f := range initCalls {
		enqueue(f)
	}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		p.Funcs = append(p.Funcs, c.compiled(f))
		for _, g := range f.calls {
			enqueue(g)
		}
	}
	if initPriv != nil {
		p.Funcs = append(p.Funcs, *initPriv)
	}
	c.recursion()
	c.checkPrivateAlias(c.fns)
	c.checkEntryUniformity(shade.fn, "", nil)
	var userHelpers []*fnInfo
	for _, f := range c.fns[:userFnCount] {
		if f != shade.fn {
			userHelpers = append(userHelpers, f)
		}
	}
	c.checkHelperUniformity(userHelpers)

	var stmts []shaderir.Stmt
	if initPriv != nil {
		stmts = append(stmts, shaderir.Stmt{
			Type: shaderir.ExprStmt,
			Exprs: []shaderir.Expr{{
				Type:  shaderir.Call,
				Exprs: []shaderir.Expr{{Type: shaderir.FunctionExpr, Index: initPriv.Index}},
			}},
		})
	}
	stmts = append(stmts, shaderir.Stmt{Type: shaderir.Return, Exprs: []shaderir.Expr{{
		Type: shaderir.Call,
		Exprs: []shaderir.Expr{
			{Type: shaderir.FunctionExpr, Index: entry.index},
			{Type: shaderir.LocalVariable, Index: 1},
		},
	}}})
	p.FragmentFunc.Block = &shaderir.Block{
		LocalVarIndexOffset: 1 + len(p.Varyings),
		Stmts:               stmts,
	}
}

func (c *checker) resolveAlias(sym *symbol) {
	if sym.alias == nil || sym.state == 2 {
		return
	}
	if sym.state == 1 {
		fail(sym.alias.pos, "alias %s refers to itself", sym.name)
	}
	sym.state = 1
	sym.t = c.resolveType(sym.alias.typ)
	sym.state = 2
}

func (c *checker) resolveStruct(st *structType) {
	if st == nil || st.decl == nil || st.state == 2 {
		return
	}
	if st.state == 1 {
		fail(st.decl.pos, "struct %s contains itself", st.name)
	}
	st.state = 1
	if len(st.decl.members) == 0 {
		fail(st.decl.pos, "struct %s has no members", st.name)
	}
	st.fields = make([]structField, 0, len(st.decl.members))
	var seen map[string]bool
	if len(st.decl.members) > 8 {
		seen = make(map[string]bool, len(st.decl.members))
	}
	for _, m := range st.decl.members {
		if seen != nil {
			if seen[m.name] {
				fail(m.pos, "struct %s has member %s twice", st.name, m.name)
			}
			seen[m.name] = true
		} else {
			for i := range st.fields {
				if st.fields[i].name == m.name {
					fail(m.pos, "struct %s has member %s twice", st.name, m.name)
				}
			}
		}
		t := c.resolveType(m.typ)
		if t.k == kPtr {
			fail(m.pos, "struct %s member %s cannot have a pointer type", st.name, m.name)
		}
		st.fields = append(st.fields, structField{name: m.name, t: t})
	}
	st.state = 2
}

func (c *checker) resolveConst(sym *symbol) {
	if sym.constDecl == nil || sym.state == 2 {
		return
	}
	if sym.state == 1 {
		fail(sym.constDecl.pos, "const %s refers to itself", sym.name)
	}
	sym.state = 1
	resolved := c.constSymbol(sym.constDecl)
	sym.t = resolved.t
	sym.val = resolved.val
	sym.init = resolved.init
	sym.state = 2
}

func (c *checker) initPrivates(syms []*symbol) (*shaderir.Func, []*fnInfo) {
	if len(syms) == 0 {
		return nil, nil
	}
	info := &fnInfo{index: c.nextHelperIndex()}
	top := &shaderir.Block{}
	c.cur = &fnState{info: info, top: top}
	c.inInit = true
	defer func() {
		c.inInit = false
		c.cur = nil
	}()
	p := c.prog
	for _, sym := range syms {
		g := sym.constDecl
		var t ty
		var v value
		if g.init != nil {
			v = c.expr(g.init, &top.Stmts)
		}
		switch {
		case g.typ != nil:
			t = c.resolveType(g.typ)
			if g.init != nil {
				v = c.convert(v, t, g.init.at())
			}
		case g.init != nil:
			v = c.concrete(v, g.init.at())
			t = v.t
		default:
			fail(g.pos, "var %s has neither a type nor a value", g.name)
		}
		if t.k == kNone {
			fail(g.pos, "var %s has no value", g.name)
		}
		if t.k == kPtr {
			fail(g.pos, "var %s cannot have a pointer type", g.name)
		}
		if holdsRayTracing(t) {
			fail(g.pos, "var<private> %s cannot hold %s", g.name, t)
		}
		pIdx := len(p.Privates)
		p.Privates = append(p.Privates, t.ir())
		sym.t = t
		sym.local = pIdx
		sym.mutable = true
		sym.addrSpace = "private"
		sym.state = 2
		if g.init != nil {
			if t.k == kArray {
				v = c.reuse(v, &top.Stmts)
			}
			top.Stmts = append(top.Stmts, assign(privateVar(pIdx, t), c.ir(v)))
		} else {
			z := c.newLocal(t)
			top.Stmts = append(top.Stmts, assign(privateVar(pIdx, t), local(z, t)))
		}
	}
	for _, b := range c.cur.blocks {
		b.LocalVarIndexOffset = len(top.LocalVars)
	}
	fn := &shaderir.Func{Index: info.index, Block: top}
	return fn, info.calls
}

// uniformsOf declares nsh and uniforms: the IR's uniforms after the
// bridge's, the pictures' sizes first where the program reads pictures,
// which the bridge's lanes then count (shader.BridgeLanes).
func (c *checker) uniformsOf() {
	// The textures a program reads are known only once its functions
	// are, so the image sizes go in now and leave when none is read.
	p := c.prog
	p.UniformNames = append(p.UniformNames, "__imageSizes")
	p.Uniforms = append(p.Uniforms, shaderir.Type{Main: shaderir.Array, Sub: []shaderir.Type{{Main: shaderir.Vec2}}, Length: maxPictures})
	c.nsh = len(p.Uniforms)
	p.UniformNames = append(p.UniformNames, "__nsh")
	p.Uniforms = append(p.Uniforms, shaderir.Type{Main: shaderir.Vec3})
	c.global.names["nsh"] = &symbol{kind: symBuiltin, name: "nsh"}
	if !c.declared {
		return
	}
	c.global.names["uniforms"] = &symbol{kind: symBuiltin, name: "uniforms"}
	var s *structDecl
	for _, d := range c.m.structs {
		if d.name == "Uniforms" {
			s = d
			break
		}
	}
	offset := 0
	for _, mb := range s.members {
		t := c.resolveType(mb.typ)
		switch {
		case t.k == kF32, t.k == kI32, t.k == kU32:
		case t.k == kVec && t.elem == kF32:
		case t.k == kArray && t.arr.equal(vec(kF32, 4)):
		default:
			fail(mb.pos, "a uniform is f32, i32, u32, vec2f, vec3f, vec4f or array<vec4f, N>, not %s", t)
		}
		if _, ok := c.uniforms[mb.name]; ok {
			fail(mb.pos, "the uniform %s is declared twice", mb.name)
		}
		align, size := t.layout()
		offset = (offset+align-1)/align*align + size
		c.uniforms[mb.name] = uniformInfo{index: len(p.Uniforms), t: t}
		p.UniformNames = append(p.UniformNames, mb.name)
		p.Uniforms = append(p.Uniforms, t.ir())
		c.members = append(c.members, Uniform{Name: mb.name, Type: t.String(), Lanes: t.lanes(), Vec3: t.k == kVec && t.n == 3})
	}
	if size := (offset + 15) / 16 * 16; size > MaxUniformBytes {
		fail(s.pos, "the uniforms take %d bytes, more than %d", size, MaxUniformBytes)
	}
}

// constSymbol checks a const's value: a constant when it folds into one,
// else its expression, written again where it is used.
func (c *checker) constSymbol(d *declStmt) *symbol {
	if d.typ != nil {
		if t := c.resolveType(d.typ); t.k == kPtr {
			fail(d.pos, "const %s cannot have a pointer type", d.name)
		}
	}
	if v, ok := c.tryConstant(d.init); ok {
		if d.typ != nil {
			v = c.convert(v, c.resolveType(d.typ), d.init.at())
		}
		return &symbol{kind: symConst, t: v.t, val: &v}
	}
	sym := &symbol{kind: symConst, init: d.init}
	if d.typ != nil {
		sym.t = c.resolveType(d.typ)
	}
	return sym
}

// tryConstant folds e into a constant, if it is one.
func (c *checker) tryConstant(e expr) (v value, ok bool) {
	err := catch(func() { v = c.constant(e) })
	return v, err == nil
}

// constant folds e, which must be a constant expression.
func (c *checker) constant(e expr) value {
	saved := c.cur
	c.cur = nil // no function: a constant writes no statements
	defer func() { c.cur = saved }()
	var out []shaderir.Stmt
	v := c.expr(e, &out)
	if v.c == nil && v.comps == nil && v.fields == nil {
		fail(e.at(), "the expression is not a constant")
	}
	return v
}

func (c *checker) resolveType(t *typeExpr) ty {
	if strings.HasPrefix(t.name, "__") && t.pos < c.user {
		fail(t.pos, "%s is not a type", t.name)
	}
	if bt, ok := lookupBuiltinType(t.name); ok {
		if t.args != nil {
			fail(t.pos, "%s takes no template", t.name)
		}
		return bt
	}
	if sym := c.lookup(t.name); sym != nil && sym.kind == symType {
		if sym.alias != nil {
			c.resolveAlias(sym)
		}
		if sym.t.k == kStruct {
			c.resolveStruct(sym.t.st)
		}
		if sym.t.k != kNone {
			if t.args != nil {
				fail(t.pos, "%s takes no template", t.name)
			}
			return sym.t
		}
	}
	switch t.name {
	case "vec2", "vec3", "vec4":
		if len(t.args) != 1 {
			fail(t.pos, "%s takes its components' type", t.name)
		}
		e := c.templateType(t.args[0], t.pos)
		if !e.isScalar() || e.abstract() {
			fail(t.pos, "a vector's components are bool, i32, u32 or f32")
		}
		return vec(e.k, int(t.name[3]-'0'))
	case "array":
		if len(t.args) == 1 && c.pipeline {
			e := c.templateType(t.args[0], t.pos)
			if e.k == kPtr {
				fail(t.pos, "array element cannot have a pointer type")
			}
			return ty{k: kArray, n: 0, arr: &e}
		}
		if len(t.args) != 2 {
			fail(t.pos, "array takes its elements' type and its length")
		}
		e := c.templateType(t.args[0], t.pos)
		if e.k == kPtr {
			fail(t.pos, "array element cannot have a pointer type")
		}
		n := c.templateLength(t.args[1], t.pos)
		return ty{k: kArray, n: n, arr: &e}
	case "f16":
		fail(t.pos, "f16 is not supported")
	case "Uniforms", "Nsh":
		if !c.pipeline {
			fail(t.pos, "%s is a struct of the shader's inputs, not a type to use", t.name)
		}
	case "ptr":
		if len(t.args) < 2 || len(t.args) > 3 {
			fail(t.pos, "ptr takes address space, store type, and optional access mode")
		}
		spaceArg, ok := t.args[0].(*typeExpr)
		if !ok || spaceArg.args != nil {
			fail(t.pos, "ptr first template argument must be an address space")
		}
		space := spaceArg.name
		switch space {
		case "function", "private":
		case "storage", "uniform", "workgroup":
			fail(spaceArg.pos, "pointer parameters only support function and private address spaces, not %s", space)
		default:
			fail(spaceArg.pos, "unsupported pointer address space %s", space)
		}
		elem := c.templateType(t.args[1], t.pos)
		if elem.k == kPtr {
			fail(t.pos, "cannot form a pointer to a pointer")
		}
		if isHandleType(elem) {
			fail(t.pos, "cannot form a pointer to %s", elem)
		}
		if containsAtomic(elem) {
			fail(t.pos, "pointer in %s address space cannot point to atomic type %s", space, elem)
		}
		if elem.k == kRayQuery && space != "function" {
			fail(t.pos, "a ray_query lives in the function address space, not %s", space)
		}
		if elem.k != kRayQuery && holdsRayTracing(elem) {
			fail(t.pos, "cannot form a pointer to %s", elem)
		}
		if hasRuntimeSizedArray(elem) {
			fail(t.pos, "pointer in %s address space cannot point to runtime-sized array", space)
		}
		if len(t.args) == 3 {
			accArg, ok := t.args[2].(*typeExpr)
			if !ok || accArg.args != nil {
				fail(t.pos, "ptr third template argument must be an access mode")
			}
			if accArg.name != "read_write" {
				fail(accArg.pos, "pointer in %s address space must have read_write access mode, not %s", space, accArg.name)
			}
		}
		return ty{k: kPtr, arr: &elem, ptrSpace: space}
	case "atomic":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		if len(t.args) != 1 {
			fail(t.pos, "atomic takes one type argument (i32 or u32)")
		}
		e := c.templateType(t.args[0], t.pos)
		if e.k != kI32 && e.k != kU32 {
			fail(t.pos, "atomic element type must be i32 or u32, not %s", e)
		}
		return ty{k: kAtomic, elem: e.k}
	case "acceleration_structure", "ray_query":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		if !c.rayQuery {
			fail(t.pos, "%s needs the wgpu_ray_query extension: write enable wgpu_ray_query; first", t.name)
		}
		if t.args != nil {
			fail(t.pos, "%s takes no template", t.name)
		}
		if t.name == "ray_query" {
			return ty{k: kRayQuery}
		}
		return ty{k: kAccelerationStructure}
	case "sampler":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		return ty{k: kSampler}
	case "sampler_comparison":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		return ty{k: kSamplerComparison}
	case "texture_depth_2d":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		return ty{k: kTextureDepth2D}
	case "texture_2d":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		return ty{k: kTexture2D}
	case "texture_3d":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		return ty{k: kTexture3D}
	case "texture_cube":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		return ty{k: kTextureCube}
	case "texture_2d_array":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		return ty{k: kTexture2DArray}
	case "texture_multisampled_2d":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		return ty{k: kTextureMultisampled2D}
	case "texture_storage_2d", "texture_storage_3d":
		if !c.pipeline {
			fail(t.pos, "a shader takes no %s", t.name)
		}
		if len(t.args) != 2 {
			fail(t.pos, "%s takes format and access mode template arguments", t.name)
		}
		fmtArg, ok1 := t.args[0].(*typeExpr)
		accArg, ok2 := t.args[1].(*typeExpr)
		if !ok1 || !ok2 {
			fail(t.pos, "%s takes texel format and access mode names", t.name)
		}
		sf, ok := parseStorageTextureFormat(fmtArg.name)
		if !ok {
			fail(fmtArg.pos, "unsupported storage texture format %s", fmtArg.name)
		}
		sa, ok := parseStorageAccess(accArg.name)
		if !ok {
			fail(accArg.pos, "unsupported storage texture access mode %s", accArg.name)
		}
		k := kTextureStorage2D
		if t.name == "texture_storage_3d" {
			k = kTextureStorage3D
		}
		return ty{k: k, storageFmt: sf, storageAccess: sa}
	}
	if shape, ok := matShapes[t.name]; ok {
		if !strings.HasSuffix(t.name, "f") {
			if len(t.args) != 1 || !c.templateType(t.args[0], t.pos).equal(tF32) {
				fail(t.pos, "a matrix holds f32")
			}
		}
		return ty{k: kMat, elem: kF32, n: shape[0], rows: shape[1]}
	}
	fail(t.pos, "%s is not a type", t.name)
	return ty{}
}

func (c *checker) templateType(a any, pos int) ty {
	t, ok := a.(*typeExpr)
	if !ok {
		fail(pos, "the template takes a type")
	}
	return c.resolveType(t)
}

func (c *checker) templateLength(a any, pos int) int {
	var e expr
	switch x := a.(type) {
	case *typeExpr:
		e = &identExpr{name: x.name, pos: x.pos}
	case expr:
		e = x
	}
	v := c.constant(e)
	if !isInt(v.t.k) {
		fail(pos, "an array's length is an integer")
	}
	n, ok := constant.Int64Val(v.c)
	if !ok || n <= 0 || n > 1<<16 {
		fail(pos, "an array's length is from 1 to 65536")
	}
	return int(n)
}

// compiled returns f as an IR function, written once: callFn writes a function when it meets the first call of it, to know what it does, wherever the source declares it.
func (c *checker) compiled(f *fnInfo) shaderir.Func {
	if fn, ok := c.bodies[f]; ok {
		return fn
	}
	cur, depth := c.cur, c.depth
	savedLocalBase, savedMarkBase := c.localBase, c.markBase
	c.localBase, c.markBase = len(c.locals), len(c.localMarks)
	c.depth = 0
	f.state = 1
	fn := c.function(f)
	for _, g := range f.calls {
		f.writes = f.writes || g.writes
		f.discards = f.discards || g.discards
		f.waits = f.waits || g.waits
	}
	f.state = 2
	c.locals = c.locals[:c.localBase]
	c.localMarks = c.localMarks[:c.markBase]
	c.localBase, c.markBase = savedLocalBase, savedMarkBase
	c.cur, c.depth = cur, depth
	if c.bodies == nil {
		c.bodies = map[*fnInfo]shaderir.Func{}
	}
	c.bodies[f] = fn
	return fn
}

// function writes f as an IR function.
func (c *checker) function(f *fnInfo) shaderir.Func {
	d := f.decl
	top := &shaderir.Block{LocalVarIndexOffset: len(f.params)}
	c.cur = &fnState{info: f, params: len(f.params), top: top}
	c.push()
	var in []shaderir.Type
	for i, prm := range d.params {
		pt := f.params[i]
		sym := &symbol{kind: symLocal, t: pt, local: i}
		if pt.k == kPtr {
			sym.mutable = true
			sym.addrSpace = pt.ptrSpace
		}
		c.declare(prm.name, prm.pos, sym)
		in = append(in, pt.ir())
	}
	c.stmts(d.body.stmts, &top.Stmts)
	if f.ret.k != kNone && !returns(d.body.stmts) {
		fail(d.pos, "%s does not return a value on every path", d.name)
	}
	c.pop()
	for _, b := range c.cur.blocks {
		b.LocalVarIndexOffset = len(f.params) + len(top.LocalVars)
	}
	c.cur = nil
	return shaderir.Func{Index: f.index, InParams: in, Return: f.ret.ir(), Block: top}
}

type behavior uint8

const (
	behNext behavior = 1 << iota
	behReturn
	behBreak
	behContinue
)

// returns reports whether stmts end on every path, as WGSL's behaviors
// require of a function returning a value.
func returns(stmts []stmt) bool {
	return stmtsBehavior(stmts)&behNext == 0
}

// stmtsBehavior computes WGSL's statement behavior set for stmts.
func stmtsBehavior(stmts []stmt) behavior {
	b := behNext
	for _, st := range stmts {
		if b&behNext == 0 {
			break
		}
		b = (b &^ behNext) | stmtBehavior(st)
	}
	return b
}

func stmtBehavior(st stmt) behavior {
	switch s := st.(type) {
	case *returnStmt:
		return behReturn
	case *branchStmt:
		switch s.kind {
		case "break":
			return behBreak
		case "continue":
			return behContinue
		case "discard":
			return behReturn
		}
		return behNext
	case *block:
		return stmtsBehavior(s.stmts)
	case *ifStmt:
		b := stmtsBehavior(s.then.stmts)
		if s.els != nil {
			return b | stmtsBehavior([]stmt{s.els})
		}
		return b | behNext
	case *switchStmt:
		var b behavior
		hasDefault := false
		for _, cs := range s.cases {
			hasDefault = hasDefault || cs.hasDefault
			b |= stmtsBehavior(cs.body.stmts)
		}
		if !hasDefault {
			b |= behNext
		}
		if b&behBreak != 0 {
			b = (b &^ behBreak) | behNext
		}
		return b
	case *loopStmt:
		body := stmtsBehavior(s.body.stmts)
		b := body &^ (behNext | behBreak | behContinue)
		if body&behBreak != 0 {
			b |= behNext
		}
		if s.breakIf != nil && body&(behNext|behContinue) != 0 {
			b |= behNext
		}
		return b
	case *forStmt:
		body := stmtsBehavior(s.body.stmts)
		b := body &^ (behNext | behBreak | behContinue)
		if s.cond != nil || body&behBreak != 0 {
			b |= behNext
		}
		return b
	case *whileStmt:
		body := stmtsBehavior(s.body.stmts)
		return (body &^ (behBreak | behContinue)) | behNext
	default:
		return behNext
	}
}

// hasBranch reports whether stmts break or continue the loop or switch
// they are in, not one inside them: a continue in a switch is its loop's.
func hasBranch(stmts []stmt, kind string, inSwitch bool) bool {
	for _, st := range stmts {
		switch s := st.(type) {
		case *branchStmt:
			if s.kind == kind {
				return true
			}
		case *block:
			if hasBranch(s.stmts, kind, inSwitch) {
				return true
			}
		case *ifStmt:
			if hasBranch(s.then.stmts, kind, inSwitch) || s.els != nil && hasBranch([]stmt{s.els}, kind, inSwitch) {
				return true
			}
		case *switchStmt:
			if kind == "continue" {
				for _, cs := range s.cases {
					if hasBranch(cs.body.stmts, kind, true) {
						return true
					}
				}
			}
		}
	}
	return false
}

// recursion fails on a function that calls itself, which WGSL and the
// GPUs' languages forbid.
func (c *checker) recursion() {
	state := map[*fnInfo]int{}
	var visit func(f *fnInfo)
	visit = func(f *fnInfo) {
		switch state[f] {
		case 1:
			fail(f.decl.pos, "%s calls itself", f.decl.name)
		case 2:
			return
		}
		state[f] = 1
		for _, g := range f.calls {
			visit(g)
		}
		state[f] = 2
	}
	for _, f := range c.fns {
		visit(f)
	}
}

// checkPrivateAlias enforces WGSL's alias rule for module-scope var<private>:
// a call passing a pointer rooted at a private variable cannot call a function
// that directly (or transitively) accesses that same private variable.
func (c *checker) checkPrivateAlias(fns []*fnInfo) {
	for _, f := range fns {
		if f == nil {
			continue
		}
		for _, pc := range f.privatePtrCalls {
			if reachPrivate(pc.callee, pc.privIdx) {
				fail(pc.pos, "pointer argument &%s aliases private variable %s accessed by %s", pc.name, pc.name, pc.callee.decl.name)
			}
		}
	}
}

func reachPrivate(f *fnInfo, privIdx int) bool {
	seen := map[*fnInfo]bool{}
	var walk func(cur *fnInfo) bool
	walk = func(cur *fnInfo) bool {
		if cur == nil || seen[cur] {
			return false
		}
		seen[cur] = true
		if cur.privates[privIdx] {
			return true
		}
		return slices.ContainsFunc(cur.calls, walk)
	}
	return walk(f)
}

// reach returns what f and the functions it calls read: the time and the
// pictures.
func reach(f *fnInfo) (time bool, textures uint8) {
	seen := map[*fnInfo]bool{}
	var walk func(f *fnInfo)
	walk = func(f *fnInfo) {
		if seen[f] {
			return
		}
		seen[f] = true
		time = time || f.readsTime
		textures |= f.textures
		for _, g := range f.calls {
			walk(g)
		}
	}
	walk(f)
	return time, textures
}

func (c *checker) stmts(list []stmt, out *[]shaderir.Stmt) {
	for _, s := range list {
		c.stmt(s, out)
	}
}

func (c *checker) stmt(st stmt, out *[]shaderir.Stmt) {
	switch s := st.(type) {
	case *block:
		c.push()
		c.stmts(s.stmts, out)
		c.pop()
	case *declStmt:
		c.decl(s, out)
	case *assignStmt:
		c.assign(s, out)
	case *incStmt:
		lhs := c.ref(s.lhs, out)
		if !isInt(lhs.t.k) || !lhs.t.isScalar() {
			fail(s.pos, "%s takes an integer variable", s.op)
		}
		c.writes(lhs)
		one := value{t: tAbsInt, c: constant.MakeInt64(1)}
		op := "+"
		if s.op == "--" {
			op = "-"
		}
		r := c.arith(op, lhs, one, s.pos, out)
		*out = append(*out, assign(lhs.e, c.ir(r)))
	case *callStmt:
		v := c.call(s.call, out, callStatement)
		if v.t.k == kNone {
			*out = append(*out, shaderir.Stmt{Type: shaderir.ExprStmt, Exprs: []shaderir.Expr{v.e}})
		} else if v.e.Type == shaderir.Call && v.e.Exprs[0].Type == shaderir.FunctionExpr {
			*out = append(*out, shaderir.Stmt{Type: shaderir.ExprStmt, Exprs: []shaderir.Expr{v.e}})
		}
	case *ifStmt:
		c.ifStmt(s, out)
	case *returnStmt:
		f := c.cur.info
		if s.x == nil {
			if f.ret.k != kNone {
				fail(s.pos, "%s returns a %s", f.decl.name, f.ret)
			}
			*out = append(*out, shaderir.Stmt{Type: shaderir.Return})
			return
		}
		if f.ret.k == kNone {
			fail(s.pos, "%s returns no value", f.decl.name)
		}
		v := c.convert(c.whole(s.x, out), f.ret, s.x.at())
		if c.cur.onReturn != nil {
			c.cur.onReturn(v, out)
			return
		}
		*out = append(*out, shaderir.Stmt{Type: shaderir.Return, Exprs: []shaderir.Expr{c.ir(v)}})
	case *branchStmt:
		switch s.kind {
		case "break":
			c.emitBreak(s.pos, out)
		case "continue":
			c.emitContinue(s.pos, len(c.cur.flows)-1, out)
		case "discard":
			if c.pipeline {
				c.useFragmentOnly("discard", s.pos)
			} else if c.cur.info.decl.name != "shade" {
				fail(s.pos, "discard is supported in shade only")
			}
			c.cur.info.discards = true
			*out = append(*out, shaderir.Stmt{Type: shaderir.Discard})
		}
	case *forStmt:
		c.forStmt(s, out)
	case *whileStmt:
		c.push()
		c.loop(s.cond, s.body, nil, nil, out)
		c.pop()
	case *loopStmt:
		c.push()
		c.loop(nil, s.body, s.continuing, s.breakIf, out)
		c.pop()
	case *switchStmt:
		c.switchStmt(s, out)
	case *assertStmt:
		v := c.constant(s.x)
		if v.t.k != kBool || !constant.BoolVal(v.c) {
			fail(s.pos, "the assertion fails")
		}
	default:
		fail(st.at(), "the statement is not supported")
	}
}

func (c *checker) decl(s *declStmt, out *[]shaderir.Stmt) {
	switch s.kind {
	case "const":
		if s.init == nil {
			fail(s.pos, "the const %s has no value", s.name)
		}
		savedLocals, savedMarks := len(c.locals), len(c.localMarks)
		sym := c.constSymbol(s)
		c.locals, c.localMarks = c.locals[:savedLocals], c.localMarks[:savedMarks]
		if sym.t.k == kPtr {
			fail(s.pos, "const %s cannot have a pointer type", s.name)
		}
		if sym.val == nil {
			// A local const that does not fold reads the function's
			// scope where it is written.
			v := c.expr(s.init, out)
			if s.typ != nil {
				v = c.convert(v, sym.t, s.init.at())
			}
			if v.t.k == kPtr {
				fail(s.pos, "const %s cannot have a pointer type", s.name)
			}
			v = c.concrete(v, s.init.at())
			idx := c.newLocal(v.t)
			*out = append(*out, assign(local(idx, v.t), c.ir(v)))
			c.declare(s.name, s.pos, &symbol{kind: symLocal, t: v.t, local: idx})
			return
		}
		c.declare(s.name, s.pos, sym)
	case "let":
		if s.init == nil {
			fail(s.pos, "let %s has no value", s.name)
		}
		v := c.whole(s.init, out)
		if s.typ != nil {
			v = c.convert(v, c.resolveType(s.typ), s.init.at())
		}
		if v.t.k == kPtr {
			if s.name != "_" {
				expr := c.freezePointerExpr(v.e, out)
				c.declare(s.name, s.pos, &symbol{kind: symExpr, t: v.t, expr: expr, mutable: v.mutable, addrSpace: v.t.ptrSpace, root: v.root})
			}
			return
		}
		if containsAtomic(v.t) {
			fail(s.init.at(), "cannot read an atomic value directly; use atomicLoad")
		}
		if v.t.k == kRayQuery {
			fail(s.init.at(), "a ray_query cannot be copied: pass a pointer to it")
		}
		if v.t.k == kAccelerationStructure {
			if s.name != "_" {
				c.declare(s.name, s.pos, &symbol{kind: symExpr, t: v.t, expr: v.e})
			}
			return
		}
		v = c.concrete(v, s.init.at())
		if s.name == "_" {
			if v.e.Type == shaderir.Call && v.e.Exprs[0].Type == shaderir.FunctionExpr {
				*out = append(*out, shaderir.Stmt{Type: shaderir.ExprStmt, Exprs: []shaderir.Expr{v.e}})
			}
			return
		}
		if v.c != nil {
			// A constant stays one, of its type.
			c.declare(s.name, s.pos, &symbol{kind: symConst, t: v.t, val: &v})
			return
		}
		idx := c.newLocal(v.t)
		*out = append(*out, assign(local(idx, v.t), c.ir(v)))
		c.declare(s.name, s.pos, &symbol{kind: symLocal, t: v.t, local: idx})
	case "var":
		if s.space != "" && s.space != "function" {
			fail(s.pos, "a function's var is in the function's address space")
		}
		var t ty
		var v value
		if s.init != nil {
			v = c.whole(s.init, out)
		}
		switch {
		case s.typ != nil:
			t = c.resolveType(s.typ)
			if s.init != nil {
				v = c.convert(v, t, s.init.at())
			}
		case s.init != nil:
			v = c.concrete(v, s.init.at())
			t = v.t
		default:
			fail(s.pos, "var %s has neither a type nor a value", s.name)
		}
		if t.k == kNone {
			fail(s.pos, "var %s has no value", s.name)
		}
		if t.k == kPtr {
			fail(s.pos, "var %s cannot have a pointer type", s.name)
		}
		if containsAtomic(t) {
			fail(s.pos, "var %s cannot contain atomic types", s.name)
		}
		if t.k == kArray && t.n == 0 {
			fail(s.pos, "var %s cannot have a runtime-sized array type", s.name)
		}
		if t.k == kRayQuery {
			if s.init != nil {
				fail(s.init.at(), "a ray_query var takes no value: initialize it with rayQueryInitialize")
			}
		} else if holdsRayTracing(t) {
			fail(s.pos, "var %s cannot hold %s", s.name, t)
		}
		idx := c.newLocal(t)
		if s.init != nil {
			if t.k == kArray {
				v = c.reuse(v, out)
			}
			*out = append(*out, assign(local(idx, t), c.ir(v)))
		} else {
			*out = append(*out, shaderir.Stmt{Type: shaderir.Init, InitIndex: idx})
		}
		c.declare(s.name, s.pos, &symbol{kind: symLocal, t: t, local: idx, mutable: true, addrSpace: "function"})
	}
}

func (c *checker) assign(s *assignStmt, out *[]shaderir.Stmt) {
	if s.lhs == nil {
		// The phony assignment: checked, then dropped unless it is a call of a function.
		var v value
		if x, ok := s.rhs.(*callExpr); ok {
			v = c.callValue(x, out, callWhole)
		} else {
			v = c.expr(s.rhs, out)
		}
		if v.e.Type == shaderir.Call && v.e.Exprs[0].Type == shaderir.FunctionExpr {
			*out = append(*out, shaderir.Stmt{Type: shaderir.ExprStmt, Exprs: []shaderir.Expr{v.e}})
		}
		return
	}
	lhs := c.ref(s.lhs, out)
	if containsAtomic(lhs.t) {
		fail(s.pos, "cannot assign directly to an atomic; use atomicStore")
	}
	if holdsRayTracing(lhs.t) {
		fail(s.pos, "cannot assign a %s", lhs.t)
	}
	c.writes(lhs)
	read := lhs
	read.ref = false
	var rhsPre []shaderir.Stmt
	before := len(c.cur.hoists)
	var rhs value
	if !indexReadsMemory(lhs.e) && (s.op == "=" || lhs.addrSpace == "function") {
		rhs = c.whole(s.rhs, &rhsPre)
	} else {
		rhs = c.expr(s.rhs, &rhsPre)
	}
	if len(rhsPre) > 0 {
		lhs.e = c.freezePointerExpr(lhs.e, out)
		read.e = lhs.e
		if s.op != "=" && mayChange(read.e, c.cur.hoists[before:]) {
			read = c.snapshotValue(read, out) // a compound assignment reads its variable before its right side
		}
		*out = append(*out, rhsPre...)
	}
	if containsAtomic(rhs.t) {
		fail(s.rhs.at(), "cannot read an atomic directly; use atomicLoad")
	}
	if rhs.t.k == kPtr {
		fail(s.rhs.at(), "cannot assign a pointer value")
	}
	if s.op != "=" {
		op := strings.TrimSuffix(s.op, "=")
		switch op {
		case "&", "|", "^", "<<", ">>":
			rhs = c.bitwise(op, read, rhs, s.pos, out)
		default:
			rhs = c.arith(op, read, rhs, s.pos, out)
		}
	}
	rhs = c.convert(rhs, lhs.t, s.rhs.at())
	if lhs.t.k == kArray {
		rhs = c.reuse(rhs, out)
	}
	r := c.ir(rhs)
	if lhs.fb {
		r = selectNumber(r, 1, 0)
	}
	*out = append(*out, assign(lhs.e, r))
}

// writes records that the function being written changes v, unless v is a function variable, which only a call that takes a pointer to it can change.
func (c *checker) writes(v value) {
	if v.addrSpace != "function" {
		c.cur.info.writes = true
	}
}

// ref evaluates e as a variable to assign to.
func (c *checker) ref(e expr, out *[]shaderir.Stmt) value {
	root := e
	for {
		if m, ok := root.(*memberExpr); ok {
			root = m.x
		} else if i, ok := root.(*indexExpr); ok {
			root = i.x
		} else {
			break
		}
	}
	if id, ok := root.(*identExpr); ok {
		if sym := c.lookup(id.name); sym != nil && sym.kind == symConst {
			fail(e.at(), "the value cannot be assigned: declare it with var")
		}
	}
	v := c.expr(e, out)
	if !v.ref {
		fail(e.at(), "the expression is not a variable")
	}
	if !v.mutable {
		fail(e.at(), "the value cannot be assigned: declare it with var")
	}
	return v
}

func (c *checker) cond(e expr, out *[]shaderir.Stmt) shaderir.Expr {
	v := c.whole(e, out)
	if v.t.k != kBool {
		fail(e.at(), "the condition is a %s, not a bool", v.t)
	}
	return c.ir(v)
}

func (c *checker) ifStmt(s *ifStmt, out *[]shaderir.Stmt) {
	cond := c.cond(s.cond, out)
	then := c.newBlock()
	c.push()
	c.stmts(s.then.stmts, &then.Stmts)
	c.pop()
	st := shaderir.Stmt{Type: shaderir.If, Exprs: []shaderir.Expr{cond}, Blocks: []*shaderir.Block{then}}
	if s.els != nil {
		els := c.newBlock()
		c.push()
		c.stmt(s.els, &els.Stmts)
		c.pop()
		st.Blocks = append(st.Blocks, els)
	}
	*out = append(*out, st)
}

func boolConst(b bool) shaderir.Expr {
	return shaderir.Expr{Type: shaderir.NumberExpr, Const: shaderir.MakeBool(b)}
}

func not(e shaderir.Expr) shaderir.Expr {
	return shaderir.Expr{Type: shaderir.Unary, Op: shaderir.NotOp, Exprs: []shaderir.Expr{e}}
}

// onePass is a loop of one pass around body, which a break leaves.
func (c *checker) onePass(body *shaderir.Block) shaderir.Stmt {
	return c.counted(body, shaderir.LessThanOp, 1)
}

// forever is a loop around body that only a break ends.
func (c *checker) forever(body *shaderir.Block) shaderir.Stmt {
	return c.counted(body, shaderir.GreaterThanEqualOp, 0)
}

func (c *checker) counted(body *shaderir.Block, op shaderir.Op, end int64) shaderir.Stmt {
	idx := c.newCounter()
	return shaderir.Stmt{
		Type:        shaderir.For,
		Blocks:      []*shaderir.Block{body},
		ForVarType:  shaderir.Type{Main: shaderir.Int},
		ForVarIndex: idx,
		ForInit:     shaderir.MakeInt64(0),
		ForEnd:      shaderir.MakeInt64(end),
		ForOp:       op,
		ForDelta:    shaderir.MakeInt64(1),
		Exprs: []shaderir.Expr{
			{Type: shaderir.NumberExpr, Const: shaderir.MakeInt64(0)},
			{Type: shaderir.NumberExpr, Const: shaderir.MakeInt64(end)},
		},
	}
}

func (c *checker) flag(out *[]shaderir.Stmt) int {
	idx := c.newLocal(tBool)
	*out = append(*out, assign(local(idx, tBool), boolConst(false)))
	return idx
}

func (c *checker) emitBreak(pos int, out *[]shaderir.Stmt) {
	flows := c.cur.flows
	if len(flows) == 0 {
		fail(pos, "break is not in a loop or a switch")
	}
	if f := flows[len(flows)-1]; f.kind == flowBody && f.brk >= 0 {
		*out = append(*out, assign(local(f.brk, tBool), boolConst(true)))
	}
	*out = append(*out, shaderir.Stmt{Type: shaderir.Break})
}

// emitContinue continues the loop of flows[:at+1].
func (c *checker) emitContinue(pos, at int, out *[]shaderir.Stmt) {
	flows := c.cur.flows
	for i := at; i >= 0; i-- {
		switch f := flows[i]; f.kind {
		case flowSwitch:
			if i < at {
				continue // only the innermost switch's break leaves it
			}
			f.contUsed = true
			*out = append(*out, assign(local(f.cont, tBool), boolConst(true)), shaderir.Stmt{Type: shaderir.Break})
			return
		case flowBody:
			*out = append(*out, shaderir.Stmt{Type: shaderir.Break})
			return
		case flowLoop:
			*out = append(*out, shaderir.Stmt{Type: shaderir.Continue})
			return
		}
	}
	fail(pos, "continue is not in a loop")
}

func (c *checker) forStmt(s *forStmt, out *[]shaderir.Stmt) {
	c.push()
	defer c.pop()
	if c.canonicalFor(s, out) {
		return
	}
	if s.init != nil {
		c.stmt(s.init, out)
	}
	var update *block
	if s.update != nil {
		update = &block{stmts: []stmt{s.update}, pos: s.update.at()}
	}
	c.loop(s.cond, s.body, update, nil, out)
}

// canonicalFor writes a for loop of a counter the body does not assign,
// stepping by a constant to a bound, as the IR's own loop, which every
// GPU language unrolls or runs at its best.
func (c *checker) canonicalFor(s *forStmt, out *[]shaderir.Stmt) bool {
	d, ok := s.init.(*declStmt)
	if !ok || d.kind != "var" || d.init == nil {
		return false
	}
	cond, ok := s.cond.(*binaryExpr)
	if !ok {
		return false
	}
	if x, ok := cond.x.(*identExpr); !ok || x.name != d.name {
		return false
	}
	var op shaderir.Op
	switch cond.op {
	case "<":
		op = shaderir.LessThanOp
	case "<=":
		op = shaderir.LessThanEqualOp
	case ">":
		op = shaderir.GreaterThanOp
	case ">=":
		op = shaderir.GreaterThanEqualOp
	case "!=":
		op = shaderir.NotEqualOp
	default:
		return false
	}
	step, stepPos, down := value{t: ty{k: kAbsInt}, c: constant.MakeInt64(1)}, s.update.at(), false
	switch u := s.update.(type) {
	case *incStmt:
		if x, ok := u.lhs.(*identExpr); !ok || x.name != d.name {
			return false
		}
		down = u.op == "--"
	case *assignStmt:
		if x, ok := u.lhs.(*identExpr); !ok || x.name != d.name || u.op != "+=" && u.op != "-=" {
			return false
		}
		// The counter hides a constant of its name from its own step, and is none.
		c.push()
		c.declare(d.name, d.pos, &symbol{kind: symLocal, t: ty{k: kI32}})
		v, ok := c.tryConstant(u.rhs)
		c.pop()
		if !ok || v.c == nil || (v.c.Kind() != constant.Int && v.c.Kind() != constant.Float) || constant.Sign(v.c) == 0 {
			return false
		}
		step, stepPos, down = v, u.rhs.at(), u.op == "-="
	default:
		return false
	}
	if assigns(s.body.stmts, d.name) {
		return false
	}
	// The bounds are written once, before the loop, unless they take
	// statements of their own.
	var pre []shaderir.Stmt
	init := c.expr(d.init, &pre)
	var t ty
	if d.typ != nil {
		t = c.resolveType(d.typ)
		init = c.convert(init, t, d.init.at())
	} else {
		init = c.concrete(init, d.init.at())
		t = init.t
	}
	if !t.isScalar() || !isNumeric(t.k) {
		return false
	}
	delta := c.convert(step, t, stepPos).c
	if down {
		delta = constant.UnaryOp(token.SUB, delta, 0)
		if t.k == kI32 && constant.Compare(delta, token.GTR, constant.MakeInt64(math.MaxInt32)) {
			// No i32 holds the least one's negative, so the loop is written in general.
			return false
		}
	}
	idx := c.newCounter()
	c.declare(d.name, d.pos, &symbol{kind: symLocal, t: t, local: idx})
	var endPre []shaderir.Stmt
	end := c.convert(c.expr(cond.y, &endPre), t, cond.y.at())
	if len(pre) > 0 || len(endPre) > 0 {
		// Statements before a bound would run once, so the loop is
		// written in general.
		return c.retreat(s, out)
	}
	body := c.newBlock()
	c.cur.flows = append(c.cur.flows, &flow{kind: flowLoop})
	c.push()
	c.stmts(s.body.stmts, &body.Stmts)
	c.pop()
	c.cur.flows = c.cur.flows[:len(c.cur.flows)-1]
	*out = append(*out, shaderir.Stmt{
		Type:        shaderir.For,
		Blocks:      []*shaderir.Block{body},
		ForVarType:  t.ir(),
		ForVarIndex: idx,
		ForOp:       op,
		ForDelta:    number(delta, t.k).Const,
		Exprs:       []shaderir.Expr{c.ir(init), c.ir(end)},
	})
	return true
}

// retreat writes a for loop canonicalFor began in general, in a scope of
// its own.
func (c *checker) retreat(s *forStmt, out *[]shaderir.Stmt) bool {
	c.pop()
	c.push()
	c.stmt(s.init, out)
	update := &block{stmts: []stmt{s.update}, pos: s.update.at()}
	c.loop(s.cond, s.body, update, nil, out)
	return true
}

// assigns reports whether stmts assign name or take its address.
func assigns(stmts []stmt, name string) bool {
	is := func(e expr) bool {
		for {
			switch x := e.(type) {
			case *identExpr:
				return x.name == name
			case *memberExpr:
				e = x.x
			case *indexExpr:
				e = x.x
			default:
				return false
			}
		}
	}
	var takesAddr func(e expr) bool
	takesAddr = func(e expr) bool {
		if e == nil {
			return false
		}
		switch x := e.(type) {
		case *unaryExpr:
			if x.op == "&" && is(x.x) {
				return true
			}
			return takesAddr(x.x)
		case *binaryExpr:
			return takesAddr(x.x) || takesAddr(x.y)
		case *callExpr:
			return slices.ContainsFunc(x.args, takesAddr)
		case *memberExpr:
			return takesAddr(x.x)
		case *indexExpr:
			return takesAddr(x.x) || takesAddr(x.i)
		}
		return false
	}
	for _, st := range stmts {
		switch s := st.(type) {
		case *assignStmt:
			if (s.lhs != nil && (is(s.lhs) || takesAddr(s.lhs))) || takesAddr(s.rhs) {
				return true
			}
		case *incStmt:
			if is(s.lhs) || takesAddr(s.lhs) {
				return true
			}
		case *callStmt:
			if takesAddr(s.call) {
				return true
			}
		case *returnStmt:
			if takesAddr(s.x) {
				return true
			}
		case *declStmt:
			if takesAddr(s.init) {
				return true
			}
			if s.name == name {
				return false // shadowed from here
			}
		case *block:
			if assigns(s.stmts, name) {
				return true
			}
		case *ifStmt:
			if takesAddr(s.cond) || assigns(s.then.stmts, name) || s.els != nil && assigns([]stmt{s.els}, name) {
				return true
			}
		case *forStmt:
			if takesAddr(s.cond) {
				return true
			}
			var head []stmt
			if s.init != nil {
				head = append(head, s.init)
			}
			if s.update != nil {
				head = append(head, s.update)
			}
			if assigns(append(head, s.body.stmts...), name) {
				return true
			}
		case *whileStmt:
			if takesAddr(s.cond) || assigns(s.body.stmts, name) {
				return true
			}
		case *loopStmt:
			if takesAddr(s.breakIf) || assigns(s.body.stmts, name) || s.continuing != nil && assigns(s.continuing.stmts, name) {
				return true
			}
		case *switchStmt:
			if takesAddr(s.x) {
				return true
			}
			for _, cs := range s.cases {
				if assigns(cs.body.stmts, name) {
					return true
				}
			}
		}
	}
	return false
}

// loop writes a while loop, a loop or a for loop that is not canonical:
// an IR loop only breaks end, which checks cond first and runs update (a
// for loop's, or a loop's continuing part with its break if) last. A
// continue that must still run update leaves a one-pass loop around the
// body instead.
func (c *checker) loop(cond expr, body *block, update *block, breakIf expr, out *[]shaderir.Stmt) {
	outer := c.newBlock()
	if cond != nil {
		var pre []shaderir.Stmt
		x := c.cond(cond, &pre)
		outer.Stmts = append(outer.Stmts, pre...)
		brk := c.newBlock()
		brk.Stmts = []shaderir.Stmt{{Type: shaderir.Break}}
		outer.Stmts = append(outer.Stmts, shaderir.Stmt{Type: shaderir.If, Exprs: []shaderir.Expr{not(x)}, Blocks: []*shaderir.Block{brk}})
	}
	tail := update != nil || breakIf != nil
	c.cur.flows = append(c.cur.flows, &flow{kind: flowLoop})
	// The body's scope stays open for the continuing part, which reads
	// its declarations.
	c.push()
	if tail && hasBranch(body.stmts, "continue", false) {
		f := &flow{kind: flowBody, brk: -1}
		if stmtsBehavior(body.stmts)&behBreak != 0 {
			f.brk = c.flag(&outer.Stmts)
		}
		inner := c.newBlock()
		c.cur.flows = append(c.cur.flows, f)
		c.stmts(body.stmts, &inner.Stmts)
		c.cur.flows = c.cur.flows[:len(c.cur.flows)-1]
		outer.Stmts = append(outer.Stmts, c.onePass(inner))
		if f.brk >= 0 {
			brk := c.newBlock()
			brk.Stmts = []shaderir.Stmt{{Type: shaderir.Break}}
			outer.Stmts = append(outer.Stmts, shaderir.Stmt{Type: shaderir.If, Exprs: []shaderir.Expr{local(f.brk, tBool)}, Blocks: []*shaderir.Block{brk}})
		}
	} else {
		c.stmts(body.stmts, &outer.Stmts)
	}
	if update != nil {
		c.stmts(update.stmts, &outer.Stmts)
	}
	if breakIf != nil {
		x := c.cond(breakIf, &outer.Stmts)
		brk := c.newBlock()
		brk.Stmts = []shaderir.Stmt{{Type: shaderir.Break}}
		outer.Stmts = append(outer.Stmts, shaderir.Stmt{Type: shaderir.If, Exprs: []shaderir.Expr{x}, Blocks: []*shaderir.Block{brk}})
	}
	c.pop()
	c.cur.flows = c.cur.flows[:len(c.cur.flows)-1]
	*out = append(*out, c.forever(outer))
}

func (c *checker) switchStmt(s *switchStmt, out *[]shaderir.Stmt) {
	x := c.concrete(c.whole(s.x, out), s.x.at())
	if !x.t.isScalar() || (x.t.k != kI32 && x.t.k != kU32) {
		fail(s.x.at(), "a switch takes an i32 or a u32, not a %s", x.t)
	}
	x = c.reuse(x, out)
	wrap := false
	for _, cs := range s.cases {
		wrap = wrap || hasBranch(cs.body.stmts, "break", false)
	}
	var f *flow
	if wrap {
		f = &flow{kind: flowSwitch}
		f.cont = c.flag(out)
		c.cur.flows = append(c.cur.flows, f)
	}
	// The cases as an if chain, the default last.
	type item struct {
		match shaderir.Expr
		body  *block
	}
	var items []item
	var deflt *block
	seen := map[string]bool{}
	for _, cs := range s.cases {
		if cs.hasDefault {
			if deflt != nil {
				fail(s.pos, "the switch has two defaults")
			}
			deflt = cs.body
		}
		var match shaderir.Expr
		for i, sel := range cs.sels {
			v := c.convert(c.constant(sel), x.t, sel.at())
			if key := v.c.ExactString(); seen[key] {
				fail(sel.at(), "the case %s is repeated", key)
			} else {
				seen[key] = true
			}
			eq := shaderir.Expr{Type: shaderir.Binary, Op: shaderir.EqualOp, Exprs: []shaderir.Expr{c.ir(x), c.ir(v)}}
			if i == 0 {
				match = eq
			} else {
				match = shaderir.Expr{Type: shaderir.Binary, Op: shaderir.OrOr, Exprs: []shaderir.Expr{match, eq}}
			}
		}
		if !cs.hasDefault {
			items = append(items, item{match, cs.body})
		}
	}
	var chain []shaderir.Stmt
	var build func(i int, dst *[]shaderir.Stmt)
	build = func(i int, dst *[]shaderir.Stmt) {
		if i == len(items) {
			if deflt != nil {
				c.push()
				c.stmts(deflt.stmts, dst)
				c.pop()
			}
			return
		}
		body := c.newBlock()
		c.push()
		c.stmts(items[i].body.stmts, &body.Stmts)
		c.pop()
		st := shaderir.Stmt{Type: shaderir.If, Exprs: []shaderir.Expr{items[i].match}, Blocks: []*shaderir.Block{body}}
		if i+1 < len(items) || deflt != nil {
			els := c.newBlock()
			build(i+1, &els.Stmts)
			st.Blocks = append(st.Blocks, els)
		}
		*dst = append(*dst, st)
	}
	build(0, &chain)
	if !wrap {
		*out = append(*out, chain...)
		return
	}
	c.cur.flows = c.cur.flows[:len(c.cur.flows)-1]
	inner := c.newBlock()
	inner.Stmts = chain
	*out = append(*out, c.onePass(inner))
	if f.contUsed {
		then := c.newBlock()
		c.emitContinue(s.pos, len(c.cur.flows)-1, &then.Stmts)
		*out = append(*out, shaderir.Stmt{Type: shaderir.If, Exprs: []shaderir.Expr{local(f.cont, tBool)}, Blocks: []*shaderir.Block{then}})
	}
}
