package wgsl

import (
	"slices"
	"strings"
)

// The syntax tree: what parse reads, with each node's byte offset in the
// source, which check turns into the IR.

type expr interface{ at() int }

type (
	identExpr struct {
		name string
		pos  int
	}
	// valueExpr is an operand the checker has evaluated already.
	valueExpr struct {
		v   value
		pos int
	}
	litExpr   struct{ tok lexeme }
	unaryExpr struct {
		op  string
		x   expr
		pos int
	}
	binaryExpr struct {
		op   string
		x, y expr
		pos  int
	}
	// callExpr calls a function or a type's constructor: fn names it,
	// with the template a type or bitcast takes.
	callExpr struct {
		fn   *typeExpr
		args []expr
	}
	memberExpr struct {
		x    expr
		name string
		pos  int
	}
	indexExpr struct {
		x, i expr
		pos  int
	}
)

func (e *identExpr) at() int  { return e.pos }
func (e *litExpr) at() int    { return int(e.tok.pos) }
func (e *unaryExpr) at() int  { return e.pos }
func (e *binaryExpr) at() int { return e.pos }
func (e *callExpr) at() int   { return e.fn.pos }
func (e *memberExpr) at() int { return e.pos }
func (e *indexExpr) at() int  { return e.pos }
func (e *valueExpr) at() int  { return e.pos }

// typeExpr names a type, with its template's types and expressions
// (vec3<f32>, array<vec4f, 4>).
type typeExpr struct {
	name string
	args []any // *typeExpr or expr
	pos  int
}

type stmt interface{ at() int }

type (
	declStmt struct {
		kind string // let, var or const
		// space is a module-scope var's address space (var<private>, var<uniform>, var<storage>).
		space  string
		access string // e.g. "read" in var<storage, read>
		name   string
		typ    *typeExpr
		init   expr
		attrs  []attr
		pos    int
	}
	assignStmt struct {
		lhs expr // nil for _ =
		op  string
		rhs expr
		pos int
	}
	incStmt struct {
		lhs expr
		op  string
		pos int
	}
	callStmt struct{ call *callExpr }
	ifStmt   struct {
		cond expr
		then *block
		els  stmt // *ifStmt, *block or nil
		pos  int
	}
	forStmt struct {
		init   stmt
		cond   expr
		update stmt
		body   *block
		pos    int
	}
	whileStmt struct {
		cond expr
		body *block
		pos  int
	}
	loopStmt struct {
		body       *block
		continuing *block
		breakIf    expr
		pos        int
	}
	switchStmt struct {
		x     expr
		cases []switchCase
		pos   int
	}
	returnStmt struct {
		x   expr
		pos int
	}
	branchStmt struct {
		kind string // break, continue or discard
		pos  int
	}
	block struct {
		stmts []stmt
		pos   int
	}
	assertStmt struct {
		x   expr
		pos int
	}
)

type switchCase struct {
	sels       []expr
	hasDefault bool
	body       *block
}

func (s *declStmt) at() int   { return s.pos }
func (s *assignStmt) at() int { return s.pos }
func (s *incStmt) at() int    { return s.pos }
func (s *callStmt) at() int   { return s.call.at() }
func (s *ifStmt) at() int     { return s.pos }
func (s *forStmt) at() int    { return s.pos }
func (s *whileStmt) at() int  { return s.pos }
func (s *loopStmt) at() int   { return s.pos }
func (s *switchStmt) at() int { return s.pos }
func (s *returnStmt) at() int { return s.pos }
func (s *branchStmt) at() int { return s.pos }
func (s *block) at() int      { return s.pos }
func (s *assertStmt) at() int { return s.pos }

type (
	param struct {
		name  string
		typ   *typeExpr
		attrs []attr
		pos   int
	}
	fnDecl struct {
		name     string
		params   []param
		ret      *typeExpr
		retAttrs []attr
		body     *block
		attrs    []attr
		pos      int
	}
	member struct {
		name  string
		typ   *typeExpr
		attrs []attr
		pos   int
	}
	structDecl struct {
		name    string
		members []member
		pos     int
	}
	aliasDecl struct {
		name string
		typ  *typeExpr
		pos  int
	}
	attr struct {
		name string
		args []string
		pos  int
	}
	module struct {
		fns     []*fnDecl
		structs []*structDecl
		globals []*declStmt
		aliases []*aliasDecl
		asserts []*assertStmt
		// order is the declarations as they come, for names declared once.
		order []any
		// rayQuery is whether the module enables wgpu_ray_query.
		rayQuery bool
	}
)

type parser struct {
	toks      []lexeme
	i         int
	pipeline  bool
	templates []int32 // templateLists of toks, sorted when len > 8

	identSlab    []identExpr
	litSlab      []litExpr
	binarySlab   []binaryExpr
	callSlab     []callExpr
	memberSlab   []memberExpr
	typeSlab     []typeExpr
	declSlab     []declStmt
	assignSlab   []assignStmt
	exprListSlab []expr
	anyListSlab  []any
	stmtListSlab []stmt
}

func allocAST[T any](slab *[]T, capHint int) *T {
	if len(*slab) == cap(*slab) {
		*slab = make([]T, 0, capHint)
	}
	i := len(*slab)
	*slab = (*slab)[:i+1]
	return &(*slab)[i]
}

func (p *parser) allocExprs(src []expr) []expr {
	n := len(src)
	if n == 0 {
		return nil
	}
	if len(p.exprListSlab)+n > cap(p.exprListSlab) {
		p.exprListSlab = make([]expr, 0, max(n, 16))
	}
	start := len(p.exprListSlab)
	p.exprListSlab = append(p.exprListSlab, src...)
	return p.exprListSlab[start : start+n : start+n]
}

func (p *parser) allocAnys(src []any) []any {
	n := len(src)
	if n == 0 {
		return nil
	}
	if len(p.anyListSlab)+n > cap(p.anyListSlab) {
		p.anyListSlab = make([]any, 0, max(n, 8))
	}
	start := len(p.anyListSlab)
	p.anyListSlab = append(p.anyListSlab, src...)
	return p.anyListSlab[start : start+n : start+n]
}

func (p *parser) allocStmts(src []stmt) []stmt {
	n := len(src)
	if n == 0 {
		return nil
	}
	if len(p.stmtListSlab)+n > cap(p.stmtListSlab) {
		p.stmtListSlab = make([]stmt, 0, max(n, 16))
	}
	start := len(p.stmtListSlab)
	p.stmtListSlab = append(p.stmtListSlab, src...)
	return p.stmtListSlab[start : start+n : start+n]
}

func (p *parser) isTemplatePos(pos int32) bool {
	if len(p.templates) == 0 {
		return false
	}
	if len(p.templates) <= 8 {
		return slices.Contains(p.templates, pos)
	}
	_, ok := slices.BinarySearch(p.templates, pos)
	return ok
}

func parse(src string) (*module, error) {
	return parseWithOffset(src, false, 0)
}

func parsePipeline(src string) (*module, error) {
	return parseWithOffset(src, true, 0)
}

func parseWithOffset(src string, pipeline bool, posBase int) (*module, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	if posBase != 0 {
		base := int32(posBase)
		for i := range toks {
			toks[i].pos += base
		}
	}
	p := &parser{toks: toks, pipeline: pipeline, templates: templateLists(toks)}
	m := &module{}
	err = catch(func() {
		for p.peek().kind != tEOF {
			p.topLevel(m)
		}
	})
	return m, err
}

// bail stops parsing with an error at pos, which parse returns.
type bail struct{ err *Error }

func catch(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			b, ok := r.(bail)
			if !ok {
				panic(r)
			}
			err = b.err
		}
	}()
	f()
	return nil
}

func fail(pos int, format string, args ...any) {
	panic(bail{errorAt(pos, format, args...)})
}

func (p *parser) peek() lexeme { return p.toks[p.i] }

func (p *parser) peekAt(n int) lexeme {
	if p.i+n < len(p.toks) {
		return p.toks[p.i+n]
	}
	return p.toks[len(p.toks)-1]
}

func (p *parser) next() lexeme {
	t := p.toks[p.i]
	if t.kind != tEOF {
		p.i++
	}
	return t
}

func (p *parser) is(text string) bool {
	t := p.peek()
	return (t.kind == tPunct || t.kind == tIdent) && t.text == text
}

func (p *parser) accept(text string) bool {
	if p.is(text) {
		p.i++
		return true
	}
	return false
}

func (p *parser) expect(text string) lexeme {
	t := p.peek()
	if !p.accept(text) {
		fail(int(t.pos), "expected %s, found %s", quote(text), describe(t))
	}
	return t
}

func (p *parser) ident() lexeme {
	t := p.next()
	if t.kind != tIdent {
		fail(int(t.pos), "expected a name, found %s", describe(t))
	}
	if isReserved(t.text) {
		fail(int(t.pos), "%s is a reserved word", t.text)
	}
	return t
}

func quote(s string) string { return "'" + s + "'" }

func describe(t lexeme) string {
	switch t.kind {
	case tEOF:
		return "the end of the source"
	case tIdent, tPunct:
		return quote(t.text)
	}
	if t.suffix != 0 {
		return "the number " + t.text + string(t.suffix)
	}
	return "the number " + t.text
}

func isReserved(s string) bool {
	switch s {
	case "let", "var", "const", "fn", "struct", "return", "if", "else",
		"for", "while", "loop", "break", "continue", "continuing", "switch",
		"case", "default", "discard", "true", "false", "alias", "override",
		"enable", "requires", "diagnostic", "const_assert":
		return true
	}
	return false
}

func (p *parser) attrs() []attr {
	var out []attr
	for p.is("@") {
		at := p.next()
		name := p.next()
		if name.kind != tIdent {
			fail(int(name.pos), "expected an attribute's name, found %s", describe(name))
		}
		a := attr{name: name.text, pos: int(at.pos)}
		if p.accept("(") {
			for depth := 1; depth > 0; {
				t := p.next()
				switch {
				case t.kind == tEOF:
					fail(int(t.pos), "the attribute's arguments are not closed")
				case t.text == "(" && t.kind == tPunct:
					depth++
				case t.text == ")" && t.kind == tPunct:
					depth--
				case depth == 1 && t.kind == tPunct && t.text == ",":
				default:
					if depth == 1 {
						a.args = append(a.args, t.text)
					}
				}
			}
		}
		out = append(out, a)
	}
	return out
}

func (p *parser) topLevel(m *module) {
	if p.accept(";") {
		return
	}
	attrs := p.attrs()
	t := p.peek()
	switch {
	case p.is("fn"):
		f := p.fn()
		f.attrs = attrs
		m.fns = append(m.fns, f)
		m.order = append(m.order, f)
		return
	case p.is("enable") && p.pipeline && len(attrs) == 0:
		if len(m.order) > 0 || len(m.fns) > 0 {
			fail(int(t.pos), "an enable directive comes before the module's declarations")
		}
		p.next()
		for {
			ext := p.ident()
			switch ext.text {
			case "wgpu_ray_query":
				m.rayQuery = true
			default:
				fail(int(ext.pos), "the extension %s is not supported", ext.text)
			}
			if !p.accept(",") || p.is(";") {
				break
			}
		}
		p.expect(";")
		return
	case p.is("enable"), p.is("requires"), p.is("diagnostic"):
		fail(int(t.pos), "a shader takes no %s directive", t.text)
	}
	if len(attrs) > 0 {
		if p.pipeline && p.is("var") {
			d := p.decl()
			d.attrs = attrs
			p.expect(";")
			m.globals = append(m.globals, d)
			m.order = append(m.order, d)
			return
		}
		a := attrs[0]
		switch a.name {
		case "group", "binding":
			fail(a.pos, "a shader declares no resources: it reads nsh and uniforms")
		}
		fail(a.pos, "the attribute @%s does not apply here", a.name)
	}
	switch {
	case p.is("struct"):
		s := p.structDecl()
		m.structs = append(m.structs, s)
		m.order = append(m.order, s)
	case p.is("alias"):
		p.next()
		name := p.ident()
		p.expect("=")
		a := &aliasDecl{name: name.text, typ: p.typ(), pos: int(name.pos)}
		p.expect(";")
		m.aliases = append(m.aliases, a)
		m.order = append(m.order, a)
	case p.is("const_assert"):
		p.next()
		a := &assertStmt{x: p.expr(), pos: int(t.pos)}
		p.expect(";")
		m.asserts = append(m.asserts, a)
	case p.is("const"), p.is("var"), p.is("override"), p.is("let"):
		if p.is("override") {
			fail(int(t.pos), "a shader declares no overrides: set its values through uniforms")
		}
		if p.is("let") {
			fail(int(t.pos), "let declares values in functions only; declare a const")
		}
		d := p.decl()
		p.expect(";")
		m.globals = append(m.globals, d)
		m.order = append(m.order, d)
	default:
		fail(int(t.pos), "expected a declaration, found %s", describe(t))
	}
}

func (p *parser) fn() *fnDecl {
	p.expect("fn")
	name := p.ident()
	f := &fnDecl{name: name.text, pos: int(name.pos)}
	p.expect("(")
	for !p.is(")") {
		pattrs := p.attrs()
		pn := p.ident()
		p.expect(":")
		f.params = append(f.params, param{name: pn.text, typ: p.typ(), attrs: pattrs, pos: int(pn.pos)})
		if !p.accept(",") {
			break
		}
	}
	p.expect(")")
	if p.accept("->") {
		f.retAttrs = p.attrs()
		f.ret = p.typ()
	}
	f.body = p.block()
	return f
}

func (p *parser) structDecl() *structDecl {
	p.expect("struct")
	name := p.ident()
	s := &structDecl{name: name.text, pos: int(name.pos)}
	p.expect("{")
	for !p.is("}") {
		mattrs := p.attrs()
		mn := p.ident()
		p.expect(":")
		s.members = append(s.members, member{name: mn.text, typ: p.typ(), attrs: mattrs, pos: int(mn.pos)})
		if !p.accept(",") {
			break
		}
	}
	p.expect("}")
	p.accept(";")
	return s
}

// isTemplateName reports whether name takes a template list after it in an expression.
func isTemplateName(name string) bool {
	switch name {
	case "vec2", "vec3", "vec4", "array", "bitcast", "ptr", "atomic",
		"mat2x2", "mat2x3", "mat2x4", "mat3x2", "mat3x3", "mat3x4",
		"mat4x2", "mat4x3", "mat4x4", "texture_2d", "texture_3d", "texture_cube",
		"texture_2d_array", "texture_multisampled_2d", "texture_storage_2d", "texture_storage_3d":
		return true
	}
	return false
}

func (p *parser) typ() *typeExpr {
	name := p.ident()
	t := allocAST(&p.typeSlab, 16)
	*t = typeExpr{name: name.text, pos: int(name.pos)}
	if p.is("<") {
		t.args = p.template()
	}
	return t
}

// template reads a template list: types, or expressions where a type
// cannot be (an array's length).
func (p *parser) template() []any {
	p.expect("<")
	var argsBuf [4]any
	args := argsBuf[:0]
	for {
		if t := p.peek(); t.kind == tIdent && !isReserved(t.text) && !p.isCallAfterIdent() && t.text != "true" && t.text != "false" {
			args = append(args, p.typ())
		} else {
			x, _ := p.binary(precAdditive)
			args = append(args, x)
		}
		if !p.accept(",") {
			break
		}
		if p.isTemplateEnd() {
			break
		}
	}
	p.closeTemplate()
	return p.allocAnys(args)
}

// isCallAfterIdent reports whether the identifier at the cursor is called
// (a function in an array's length), not a type.
func (p *parser) isCallAfterIdent() bool { return p.peekAt(1).text == "(" }

func (p *parser) isTemplateEnd() bool {
	t := p.peek()
	return t.kind == tPunct && (t.text == ">" || t.text == ">>" || t.text == ">=" || t.text == ">>=")
}

// closeTemplate takes the '>' that ends a template list, leaving the rest
// of a '>>' or '>=' the lexer read as one token.
func (p *parser) closeTemplate() {
	t := p.peek()
	if t.kind != tPunct || t.text == "" || t.text[0] != '>' {
		fail(int(t.pos), "expected '>' closing the template, found %s", describe(t))
	}
	if t.text == ">" {
		p.i++
		return
	}
	// Replace the token in place with its suffix and keep the cursor on it
	// so the next read consumes the remaining '>' or '=' in O(1).
	p.toks[p.i] = lexeme{kind: tPunct, text: t.text[1:], pos: t.pos + 1}
}

func (p *parser) block() *block {
	t := p.expect("{")
	b := &block{pos: int(t.pos)}
	if !p.is("}") {
		var stmtsBuf [16]stmt
		stmts := stmtsBuf[:0]
		for !p.is("}") {
			if p.peek().kind == tEOF {
				fail(int(p.peek().pos), "the block is not closed")
			}
			if s := p.stmt(); s != nil {
				stmts = append(stmts, s)
			}
		}
		b.stmts = p.allocStmts(stmts)
	}
	p.expect("}")
	return b
}

func (p *parser) stmt() stmt {
	p.attrs()
	t := p.peek()
	switch {
	case p.accept(";"):
		return nil
	case p.is("{"):
		return p.block()
	case p.is("return"):
		p.next()
		s := &returnStmt{pos: int(t.pos)}
		if !p.is(";") {
			s.x = p.expr()
		}
		p.expect(";")
		return s
	case p.is("if"):
		return p.ifStmt()
	case p.is("for"):
		p.next()
		s := &forStmt{pos: int(t.pos)}
		p.expect("(")
		if !p.is(";") {
			s.init = p.simple()
		}
		p.expect(";")
		if !p.is(";") {
			s.cond = p.expr()
		}
		p.expect(";")
		if !p.is(")") {
			s.update = p.simple()
		}
		p.expect(")")
		s.body = p.block()
		return s
	case p.is("while"):
		p.next()
		s := &whileStmt{pos: int(t.pos), cond: p.expr()}
		s.body = p.block()
		return s
	case p.is("loop"):
		p.next()
		return p.loop(int(t.pos))
	case p.is("switch"):
		return p.switchStmt()
	case p.is("break"), p.is("continue"), p.is("discard"):
		p.next()
		if t.text == "break" && p.is("if") {
			fail(int(t.pos), "break if ends a continuing block only")
		}
		p.expect(";")
		return &branchStmt{kind: t.text, pos: int(t.pos)}
	case p.is("const_assert"):
		p.next()
		s := &assertStmt{x: p.expr(), pos: int(t.pos)}
		p.expect(";")
		return s
	case p.is("continuing"):
		fail(int(t.pos), "continuing comes last in a loop's body only")
	}
	s := p.simple()
	p.expect(";")
	return s
}

// simple reads a declaration, an assignment, an increment or a call: a
// statement a for loop's header takes.
func (p *parser) simple() stmt {
	t := p.peek()
	switch {
	case p.is("let"), p.is("var"), p.is("const"):
		return p.decl()
	case p.is("_"):
		p.next()
		p.expect("=")
		s := allocAST(&p.assignSlab, 8)
		*s = assignStmt{op: "=", rhs: p.expr(), pos: int(t.pos)}
		return s
	}
	lhs := p.unary()
	op := p.peek()
	if op.kind == tPunct {
		switch op.text {
		case "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=":
			p.next()
			s := allocAST(&p.assignSlab, 8)
			*s = assignStmt{lhs: lhs, op: op.text, rhs: p.expr(), pos: int(t.pos)}
			return s
		case "++", "--":
			p.next()
			return &incStmt{lhs: lhs, op: op.text, pos: int(t.pos)}
		}
	}
	if c, ok := lhs.(*callExpr); ok {
		return &callStmt{call: c}
	}
	fail(int(t.pos), "the expression is evaluated but not used")
	return nil
}

func (p *parser) decl() *declStmt {
	t := p.next()
	d := allocAST(&p.declSlab, 8)
	*d = declStmt{kind: t.text, pos: int(t.pos)}
	if t.text == "var" && p.is("<") {
		p.next()
		d.space = p.ident().text
		if p.accept(",") {
			d.access = p.ident().text
		}
		p.closeTemplate()
	}
	name := p.ident()
	d.name, d.pos = name.text, int(name.pos)
	if p.accept(":") {
		d.typ = p.typ()
	}
	if p.accept("=") {
		d.init = p.expr()
	}
	return d
}

func (p *parser) ifStmt() *ifStmt {
	t := p.expect("if")
	s := &ifStmt{cond: p.expr(), pos: int(t.pos)}
	s.then = p.block()
	if p.accept("else") {
		if p.is("if") {
			s.els = p.ifStmt()
		} else {
			s.els = p.block()
		}
	}
	return s
}

func (p *parser) loop(pos int) *loopStmt {
	open := p.expect("{")
	s := &loopStmt{pos: pos, body: &block{pos: int(open.pos)}}
	for !p.is("}") {
		if p.peek().kind == tEOF {
			fail(int(p.peek().pos), "the loop is not closed")
		}
		if p.is("continuing") {
			p.next()
			c := p.expect("{")
			s.continuing = &block{pos: int(c.pos)}
			for !p.is("}") {
				if p.peek().kind == tEOF {
					fail(int(p.peek().pos), "the continuing block is not closed")
				}
				if p.is("break") && p.peekAt(1).text == "if" {
					p.next()
					p.next()
					s.breakIf = p.expr()
					p.expect(";")
					if !p.is("}") {
						fail(int(p.peek().pos), "break if ends its continuing block")
					}
					break
				}
				if st := p.stmt(); st != nil {
					s.continuing.stmts = append(s.continuing.stmts, st)
				}
			}
			p.expect("}")
			if !p.is("}") {
				fail(int(p.peek().pos), "continuing comes last in a loop's body")
			}
			break
		}
		if st := p.stmt(); st != nil {
			s.body.stmts = append(s.body.stmts, st)
		}
	}
	p.expect("}")
	return s
}

func (p *parser) switchStmt() *switchStmt {
	t := p.expect("switch")
	s := &switchStmt{x: p.expr(), pos: int(t.pos)}
	p.attrs()
	p.expect("{")
	for !p.is("}") {
		var c switchCase
		switch {
		case p.accept("default"):
			c.hasDefault = true
		case p.accept("case"):
			for {
				if p.accept("default") {
					c.hasDefault = true
				} else {
					c.sels = append(c.sels, p.expr())
				}
				if !p.accept(",") || p.is(":") || p.is("{") {
					break
				}
			}
		default:
			fail(int(p.peek().pos), "expected case or default, found %s", describe(p.peek()))
		}
		p.accept(":")
		c.body = p.block()
		s.cases = append(s.cases, c)
	}
	p.expect("}")
	return s
}

// Operator precedence, loosest first.
const (
	precOrOr = iota
	precAndAnd
	precOr
	precXor
	precAnd
	precRelational
	precShift
	precAdditive
	precMultiplicative
)

func binaryPrecedence(op string) (int, bool) {
	switch op {
	case "||":
		return precOrOr, true
	case "&&":
		return precAndAnd, true
	case "|":
		return precOr, true
	case "^":
		return precXor, true
	case "&":
		return precAnd, true
	case "==", "!=", "<", "<=", ">", ">=":
		return precRelational, true
	case "<<", ">>":
		return precShift, true
	case "+", "-":
		return precAdditive, true
	case "*", "/", "%":
		return precMultiplicative, true
	}
	return 0, false
}

func (p *parser) expr() expr {
	x, _ := p.binary(precOrOr)
	return x
}

// binary reads operators as tight as min or tighter, and returns with the expression its last operator outside parentheses, whose text is empty for none.
func (p *parser) binary(min int) (expr, lexeme) {
	x := p.unary()
	var last lexeme
	for {
		t := p.peek()
		if t.kind != tPunct {
			return x, last
		}
		prec, ok := binaryPrecedence(t.text)
		if !ok || prec < min {
			return x, last
		}
		if !takesBare(t.text, last.text) {
			failMix(int(t.pos), last, t)
		}
		p.next()
		y, right := p.binary(prec + 1)
		if !takesBare(t.text, right.text) {
			failMix(int(right.pos), t, right)
		}
		if t.text == "<" && p.isTemplatePos(t.pos) {
			next := p.peek()
			if nextPrec, ok := binaryPrecedence(next.text); next.kind != tPunct || !ok || nextPrec != precRelational {
				fail(int(t.pos), "WGSL reads this < and the > after it as a template list: add parentheses around the comparison")
			}
		}
		be := allocAST(&p.binarySlab, 16)
		*be = binaryExpr{op: t.text, x: x, y: y, pos: int(t.pos)}
		x, last = be, t
	}
}

// takesBare reports whether WGSL's grammar lets op take an operand whose operator is inner, empty for none, without parentheses (#6799).
func takesBare(op, inner string) bool {
	if inner == "" {
		return true
	}
	opPrec, _ := binaryPrecedence(op)
	prec, _ := binaryPrecedence(inner)
	switch opPrec {
	case precOrOr, precAndAnd:
		return op == inner || prec >= precRelational
	case precOr, precXor, precAnd:
		return op == inner
	case precRelational:
		return prec > precRelational
	case precShift:
		return false
	}
	return true
}

// failMix fails at pos as first and second, in the order of the source, need parentheses.
func failMix(pos int, first, second lexeme) {
	if first.text == second.text {
		fail(pos, "%s cannot follow %s without parentheses: add them around the one to evaluate first", second.text, first.text)
	}
	fail(pos, "%s and %s cannot be mixed without parentheses: add them around the one to evaluate first", first.text, second.text)
}

// templateLists returns the positions of the < that open a template list by WGSL's rules, which look only at the tokens: a < after an identifier with a > to match, whatever the identifier names.
func templateLists(toks []lexeme) []int32 {
	type open struct {
		pos   int32
		depth int
	}
	var found []int32
	var pendingBuf [8]open
	pending := pendingBuf[:0]
	depth := 0
	drop := func() {
		for len(pending) > 0 && pending[len(pending)-1].depth >= depth {
			pending = pending[:len(pending)-1]
		}
	}
	for i, t := range toks {
		if t.kind != tPunct {
			continue
		}
		switch t.text {
		case "<":
			if i > 0 && toks[i-1].kind == tIdent {
				pending = append(pending, open{t.pos, depth})
			}
		case ">", ">>", ">=", ">>=":
			closed := false
			for range strings.Count(t.text, ">") {
				n := len(pending)
				if closed = n > 0 && pending[n-1].depth == depth; closed {
					found = append(found, pending[n-1].pos)
					pending = pending[:n-1]
				}
			}
			if closed && strings.HasSuffix(t.text, "=") {
				pending, depth = pending[:0], 0 // the = left is an assignment's
			}
		case "(", "[":
			depth++
		case ")", "]":
			drop()
			depth = max(depth-1, 0)
		case "&&", "||":
			drop()
		case "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ";", "{", ":":
			pending, depth = pending[:0], 0
		}
	}
	if len(found) > 8 {
		slices.Sort(found)
	}
	return found
}

func (p *parser) unary() expr {
	t := p.peek()
	if t.kind == tPunct {
		switch t.text {
		case "-", "!", "~", "&", "*":
			p.next()
			return &unaryExpr{op: t.text, x: p.unary(), pos: int(t.pos)}
		}
	}
	return p.postfix(p.primary())
}

func (p *parser) primary() expr {
	t := p.peek()
	switch t.kind {
	case tInt, tFloat:
		p.next()
		l := allocAST(&p.litSlab, 16)
		*l = litExpr{tok: t}
		return l
	case tIdent:
		if t.text == "true" || t.text == "false" {
			p.next()
			l := allocAST(&p.litSlab, 16)
			*l = litExpr{tok: t}
			return l
		}
		p.next()
		if isTemplateName(t.text) && p.is("<") {
			fn := allocAST(&p.typeSlab, 16)
			*fn = typeExpr{name: t.text, args: p.template(), pos: int(t.pos)}
			if p.is("(") {
				c := allocAST(&p.callSlab, 16)
				*c = callExpr{fn: fn, args: p.args()}
				return c
			}
			fail(int(t.pos), "the type %s is not called", t.text)
		}
		if p.is("(") {
			fn := allocAST(&p.typeSlab, 16)
			*fn = typeExpr{name: t.text, pos: int(t.pos)}
			c := allocAST(&p.callSlab, 16)
			*c = callExpr{fn: fn, args: p.args()}
			return c
		}
		if isReserved(t.text) {
			fail(int(t.pos), "expected an expression, found %s", describe(t))
		}
		id := allocAST(&p.identSlab, 24)
		*id = identExpr{name: t.text, pos: int(t.pos)}
		return id
	case tPunct:
		if t.text == "(" {
			p.next()
			x := p.expr()
			p.expect(")")
			return x
		}
	}
	fail(int(t.pos), "expected an expression, found %s", describe(t))
	return nil
}

func (p *parser) args() []expr {
	p.expect("(")
	if p.is(")") {
		p.next()
		return nil
	}
	var argsBuf [8]expr
	args := append(argsBuf[:0], p.expr())
	for p.accept(",") && !p.is(")") {
		args = append(args, p.expr())
	}
	p.expect(")")
	return p.allocExprs(args)
}

func (p *parser) postfix(x expr) expr {
	for {
		t := p.peek()
		switch {
		case p.accept("."):
			name := p.next()
			if name.kind != tIdent {
				fail(int(name.pos), "expected a member's name, found %s", describe(name))
			}
			m := allocAST(&p.memberSlab, 16)
			*m = memberExpr{x: x, name: name.text, pos: int(name.pos)}
			x = m
		case p.accept("["):
			i := p.expr()
			p.expect("]")
			x = &indexExpr{x: x, i: i, pos: int(t.pos)}
		default:
			return x
		}
	}
}
