// Copyright 2022 The Ebiten Authors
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

// Modified by the MyGo contributors: fragment libraries (library, and
// Fragment in fragment.go).

package hlsl

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

const tabIndent = "\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t"

func indentTabs(n int) string {
	if n <= len(tabIndent) {
		return tabIndent[:n]
	}
	return strings.Repeat("\t", n)
}

func collapseBlankLines(s string) string {
	if !strings.Contains(s, "\n\n\n") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	run := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			run++
			if run <= 2 {
				b.WriteByte('\n')
			}
		} else {
			run = 0
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

const (
	vsOut = "varyings"
)

type compileContext struct {
	structNames          map[string]string
	structTypes          []shaderir.Type
	arrayReturnNames     map[string]string
	arrayReturnTypes     []shaderir.Type
	flatPrivReadHelpers  map[string]string
	flatPrivWriteHelpers map[string]string
	flatPrivFuncs        []string
	curFunc              *shaderir.Func

	// library is set for a fragment library (Fragment), drawn only with front faces.
	library bool
}

func (c *compileContext) privateDecls(p *shaderir.Program) []string {
	var lines []string
	for i, t := range p.Privates {
		var leaves []flatPrivLeaf
		collectFlatPrivLeaves(fmt.Sprintf("P%d", i), t, &leaves)
		for _, leaf := range leaves {
			lines = append(lines, fmt.Sprintf("static %s;", c.varDecl(p, &leaf.typ, leaf.name)))
		}
	}
	return lines
}

func (c *compileContext) flatPrivReadHelper(p *shaderir.Program, ref flatPrivRef) string {
	if name, ok := c.flatPrivReadHelpers[ref.prefix]; ok {
		return name
	}
	if c.flatPrivReadHelpers == nil {
		c.flatPrivReadHelpers = map[string]string{}
	}
	name := "__read_" + ref.prefix
	c.flatPrivReadHelpers[ref.prefix] = name
	typ := c.structName(p, &ref.typ)
	lines := []string{
		fmt.Sprintf("%s %s() {", typ, name),
		fmt.Sprintf("\t%s r = (%s)0;", typ, typ),
	}
	for i, field := range ref.typ.Sub {
		childPrefix := fmt.Sprintf("%s_M%d", ref.prefix, i)
		if structContainsArray(field) {
			childFn := c.flatPrivReadHelper(p, flatPrivRef{prefix: childPrefix, typ: field, virtual: true})
			lines = append(lines, fmt.Sprintf("\tr.M%d = %s();", i, childFn))
		} else {
			lines = append(lines, fmt.Sprintf("\tr.M%d = %s;", i, childPrefix))
		}
	}
	lines = append(lines, "\treturn r;", "}", "")
	c.flatPrivFuncs = append(c.flatPrivFuncs, lines...)
	return name
}

func (c *compileContext) flatPrivWriteHelper(p *shaderir.Program, ref flatPrivRef) string {
	if name, ok := c.flatPrivWriteHelpers[ref.prefix]; ok {
		return name
	}
	if c.flatPrivWriteHelpers == nil {
		c.flatPrivWriteHelpers = map[string]string{}
	}
	name := "__write_" + ref.prefix
	c.flatPrivWriteHelpers[ref.prefix] = name
	typ := c.structName(p, &ref.typ)
	lines := []string{fmt.Sprintf("void %s(%s v) {", name, typ)}
	for i, field := range ref.typ.Sub {
		childPrefix := fmt.Sprintf("%s_M%d", ref.prefix, i)
		if structContainsArray(field) {
			childFn := c.flatPrivWriteHelper(p, flatPrivRef{prefix: childPrefix, typ: field, virtual: true})
			lines = append(lines, fmt.Sprintf("\t%s(v.M%d);", childFn, i))
		} else {
			lines = append(lines, fmt.Sprintf("\t%s = v.M%d;", childPrefix, i))
		}
	}
	lines = append(lines, "}", "")
	c.flatPrivFuncs = append(c.flatPrivFuncs, lines...)
	return name
}

func (c *compileContext) flatPrivHelperDecls() string {
	return strings.Join(c.flatPrivFuncs, "\n")
}

func funcByIndex(p *shaderir.Program, index int) *shaderir.Func {
	for i := range p.Funcs {
		if p.Funcs[i].Index == index {
			return &p.Funcs[i]
		}
	}
	return nil
}

func (c *compileContext) emitFlatPrivPtrCall(p *shaderir.Program, idt string, lhsExpr *shaderir.Expr, call shaderir.Expr, expr func(*shaderir.Expr) string) ([]string, bool) {
	if call.Type != shaderir.Call || len(call.Exprs) < 2 || call.Exprs[0].Type != shaderir.FunctionExpr {
		return nil, false
	}
	fn := funcByIndex(p, call.Exprs[0].Index)
	if fn == nil {
		return nil, false
	}
	type flatArg struct {
		argIdx int
		tmp    string
		ref    flatPrivRef
	}
	var fArgs []flatArg
	for i, a := range call.Exprs[1:] {
		if i >= len(fn.InParams) || !fn.InParams[i].IsPtr() {
			continue
		}
		if ref, ok := resolveFlatPriv(p, a); ok && ref.virtual {
			fArgs = append(fArgs, flatArg{
				argIdx: i,
				tmp:    fmt.Sprintf("__ptr%d", i),
				ref:    ref,
			})
		}
	}
	if len(fArgs) == 0 {
		return nil, false
	}
	overrides := map[int]string{}
	lines := []string{idt + "{"}
	for _, fa := range fArgs {
		lines = append(lines, fmt.Sprintf("%s\t%s = %s();", idt, c.varDecl(p, &fa.ref.typ, fa.tmp), c.flatPrivReadHelper(p, fa.ref)))
		overrides[fa.argIdx] = fa.tmp
	}
	args := make([]string, len(call.Exprs)-1)
	for i := range call.Exprs[1:] {
		if tmp, ok := overrides[i]; ok {
			args[i] = tmp
		} else {
			args[i] = expr(&call.Exprs[1+i])
		}
	}
	callStr := fmt.Sprintf("F%d(%s)", fn.Index, strings.Join(args, ", "))
	var retExpr string
	if lhsExpr != nil {
		if fn.Return.Main == shaderir.Array {
			retName := c.arrayReturnStruct(p, &fn.Return)
			lines = append(lines, fmt.Sprintf("%s\t%s __ret = %s;", idt, retName, callStr))
			retExpr = "(__ret).v"
		} else {
			lines = append(lines, fmt.Sprintf("%s\t%s = %s;", idt, c.varDecl(p, &fn.Return, "__ret"), callStr))
			retExpr = "__ret"
		}
	} else {
		lines = append(lines, fmt.Sprintf("%s\t%s;", idt, callStr))
	}
	for _, fa := range fArgs {
		lines = append(lines, fmt.Sprintf("%s\t%s(%s);", idt, c.flatPrivWriteHelper(p, fa.ref), fa.tmp))
	}
	if lhsExpr != nil {
		if ref, ok := resolveFlatPriv(p, *lhsExpr); ok && ref.virtual {
			lines = append(lines, fmt.Sprintf("%s\t%s(%s);", idt, c.flatPrivWriteHelper(p, ref), retExpr))
		} else {
			lines = append(lines, fmt.Sprintf("%s\t%s = %s;", idt, expr(lhsExpr), retExpr))
		}
	}
	lines = append(lines, idt+"}")
	return lines, true
}

func (c *compileContext) arrayReturnStruct(p *shaderir.Program, t *shaderir.Type) string {
	if t.Main != shaderir.Array {
		panic("hlsl: the given type at arrayReturnStruct must be an array")
	}
	s := t.String()
	if n, ok := c.arrayReturnNames[s]; ok {
		return n
	}
	c.registerStructs(p, t)
	n := fmt.Sprintf("R%d", len(c.arrayReturnTypes))
	if c.arrayReturnNames == nil {
		c.arrayReturnNames = map[string]string{}
	}
	c.arrayReturnNames[s] = n
	c.arrayReturnTypes = append(c.arrayReturnTypes, *t)
	return n
}

func (c *compileContext) structDecls(p *shaderir.Program) string {
	var stlines []string
	for i, t := range c.structTypes {
		stlines = append(stlines, fmt.Sprintf("struct S%d {", i))
		for j, st := range t.Sub {
			stlines = append(stlines, fmt.Sprintf("\t%s;", c.varDecl(p, &st, fmt.Sprintf("M%d", j))))
		}
		stlines = append(stlines, "};")
	}
	for i, t := range c.arrayReturnTypes {
		stlines = append(stlines, fmt.Sprintf("struct R%d {", i))
		stlines = append(stlines, fmt.Sprintf("\t%s;", c.varDecl(p, &t, "v")))
		stlines = append(stlines, "};")
	}
	return strings.Join(stlines, "\n")
}

func funcReturnType(p *shaderir.Program, index int) shaderir.Type {
	for i := range p.Funcs {
		if p.Funcs[i].Index == index {
			return p.Funcs[i].Return
		}
	}
	return shaderir.Type{}
}

func exprContainsCall(e *shaderir.Expr) bool {
	if e.Type == shaderir.Call {
		return true
	}
	for i := range e.Exprs {
		if exprContainsCall(&e.Exprs[i]) {
			return true
		}
	}
	return false
}

func (c *compileContext) registerStructs(p *shaderir.Program, t *shaderir.Type) {
	switch t.Main {
	case shaderir.Array, shaderir.PtrFunction, shaderir.PtrPrivate:
		c.registerStructs(p, &t.Sub[0])
	case shaderir.Struct:
		c.structName(p, t)
	}
}

func (c *compileContext) structName(p *shaderir.Program, t *shaderir.Type) string {
	if t.Main != shaderir.Struct {
		panic("hlsl: the given type at structName must be a struct")
	}
	s := t.String()
	if n, ok := c.structNames[s]; ok {
		return n
	}
	for i := range t.Sub {
		c.registerStructs(p, &t.Sub[i])
	}
	n := fmt.Sprintf("S%d", len(c.structNames))
	if c.structNames == nil {
		c.structNames = map[string]string{}
	}
	c.structNames[s] = n
	c.structTypes = append(c.structTypes, *t)
	return n
}

// The macros below evaluate their arguments more than once. This is safe as expressions in
// the shader IR have no side effects: there are no pointers or writable global variables,
// and a call to a function with output parameters is always a statement rather than a part
// of an expression.
const utilFuncs = `// mod and modInt are macros rather than functions. Some HLSL compilers cannot
// resolve overloads on the vector size, as a scalar argument is implicitly convertible
// to any vector type (#3356).

// mod is a floored modulo like GLSL's mod. HLSL's fmod is a truncated modulo.
#define mod(x, y) ((x) - (y) * floor((x) / (y)))

// modInt is a truncated modulo like the '%' operator. fxc emits warning X3556 for signed
// integer % and /, and suggests uints, so the magnitude is computed with unsigned modulo
// and the sign of the dividend is reapplied. This matches '%' except for the minimum
// integer, where abs overflows.
#define modInt(x, y) (sign(x) * asint(asuint(abs(x)) % asuint(abs(y))))

float2x2 float2x2FromScalar(float x) {
	return float2x2(x, 0, 0, x);
}

float3x3 float3x3FromScalar(float x) {
	return float3x3(x, 0, 0, 0, x, 0, 0, 0, x);
}

float4x4 float4x4FromScalar(float x) {
	return float4x4(x, 0, 0, 0, 0, x, 0, 0, 0, 0, x, 0, 0, 0, 0, x);
}`

func writeInt(b *strings.Builder, n int) {
	var buf [24]byte
	b.Write(strconv.AppendInt(buf[:0], int64(n), 10))
}

func writeUint(b *strings.Builder, n uint64) {
	var buf [24]byte
	b.Write(strconv.AppendUint(buf[:0], n, 10))
}

func writeNumberLiteral(b *strings.Builder, v shaderir.Const, unsigned bool) {
	switch v.Kind() {
	case shaderir.ConstBool:
		if v.Bool() {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case shaderir.ConstInt:
		x, _ := v.Int64()
		var buf [24]byte
		if unsigned {
			b.Write(strconv.AppendUint(buf[:0], uint64(uint32(x)), 10))
			b.WriteByte('u')
		} else {
			b.Write(strconv.AppendInt(buf[:0], x, 10))
		}
	case shaderir.ConstFloat:
		x := v.Float64()
		var buf [48]byte
		if i := math.Floor(x); i == x && math.Abs(x) < 1<<63 {
			b.Write(strconv.AppendInt(buf[:0], int64(i), 10))
			b.WriteString(".0")
		} else {
			b.Write(strconv.AppendFloat(buf[:0], x, 'e', 10, 64))
		}
	default:
		fmt.Fprintf(b, "?(unexpected literal: %s)", v)
	}
}

func writePrelude(b *strings.Builder, p *shaderir.Program, vertex bool) {
	b.WriteString(utilFuncs)
	b.WriteString("\n\nstruct Varyings {\n\tfloat4 Position : SV_POSITION;\n")
	for i, v := range p.Varyings {
		switch i {
		case 0:
			b.WriteString("\tfloat2 M0 : TEXCOORD;\n")
		case 1:
			b.WriteString("\tfloat4 M1 : COLOR0;\n")
		default:
			if v.Main != shaderir.Vec4 {
				fmt.Fprintf(b, "\t?(unexpected type: %s) M%d : COLOR%d;\n", v, i, i-1)
			} else {
				b.WriteString("\tfloat4 M")
				writeInt(b, i)
				b.WriteString(" : COLOR")
				writeInt(b, i-1)
				b.WriteString(";\n")
			}
		}
	}
	if !vertex {
		b.WriteString("\tbool FrontFacing : SV_IsFrontFace;\n")
	}
	b.WriteString("};")
}

func (c *compileContext) writeStructDecls(b *strings.Builder, p *shaderir.Program) {
	first := true
	for i, t := range c.structTypes {
		if !first {
			b.WriteByte('\n')
		}
		first = false
		b.WriteString("struct S")
		writeInt(b, i)
		b.WriteString(" {\n")
		for j, st := range t.Sub {
			b.WriteByte('\t')
			c.writeVarDeclPrefix(b, p, &st, "M", j)
			b.WriteString(";\n")
		}
		b.WriteString("};")
	}
	for i, t := range c.arrayReturnTypes {
		if !first {
			b.WriteByte('\n')
		}
		first = false
		b.WriteString("struct R")
		writeInt(b, i)
		b.WriteString(" {\n\t")
		c.writeVarDecl(b, p, &t, "v")
		b.WriteString(";\n};")
	}
}

func (c *compileContext) writeVarDecl(b *strings.Builder, p *shaderir.Program, t *shaderir.Type, varname string) {
	switch t.Main {
	case shaderir.None:
		b.WriteString("?(none)")
	case shaderir.Struct:
		b.WriteString(c.structName(p, t))
		b.WriteByte(' ')
		b.WriteString(varname)
	case shaderir.Array:
		t0, t1 := c.typ(p, t)
		b.WriteString(t0)
		b.WriteByte(' ')
		b.WriteString(varname)
		b.WriteString(t1)
	default:
		b.WriteString(basicTypeString(t.Main))
		b.WriteByte(' ')
		b.WriteString(varname)
	}
}

func (c *compileContext) writeVarDeclPrefix(b *strings.Builder, p *shaderir.Program, t *shaderir.Type, prefix string, idx int) {
	switch t.Main {
	case shaderir.None:
		b.WriteString("?(none)")
	case shaderir.Struct:
		b.WriteString(c.structName(p, t))
		b.WriteByte(' ')
		b.WriteString(prefix)
		writeInt(b, idx)
	case shaderir.Array:
		t0, t1 := c.typ(p, t)
		b.WriteString(t0)
		b.WriteByte(' ')
		b.WriteString(prefix)
		writeInt(b, idx)
		b.WriteString(t1)
	default:
		b.WriteString(basicTypeString(t.Main))
		b.WriteByte(' ')
		b.WriteString(prefix)
		writeInt(b, idx)
	}
}

func (c *compileContext) writeVarInit(b *strings.Builder, p *shaderir.Program, t *shaderir.Type) {
	switch t.Main {
	case shaderir.None:
		b.WriteString("?(none)")
	case shaderir.Array:
		b.WriteString(c.varInit(p, t))
	case shaderir.Struct:
		b.WriteByte('(')
		b.WriteString(c.structName(p, t))
		b.WriteString(")0")
	case shaderir.Bool:
		b.WriteString("false")
	case shaderir.Int, shaderir.IVec2, shaderir.IVec3, shaderir.IVec4:
		b.WriteByte('0')
	case shaderir.Uint, shaderir.UVec2, shaderir.UVec3, shaderir.UVec4:
		b.WriteString("0u")
	case shaderir.Float, shaderir.Vec2, shaderir.Vec3, shaderir.Vec4,
		shaderir.Mat2, shaderir.Mat3, shaderir.Mat4,
		shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3x2, shaderir.Mat3x4, shaderir.Mat4x2, shaderir.Mat4x3:
		b.WriteString("0.0")
	default:
		t0, t1 := c.typ(p, t)
		panic(fmt.Sprintf("hlsl: unexpected type: %s%s", t0, t1))
	}
}

func (c *compileContext) writeLocalVariableName(b *strings.Builder, p *shaderir.Program, topBlock *shaderir.Block, idx int) {
	switch topBlock {
	case p.VertexFunc.Block:
		na := len(p.Attributes)
		nv := len(p.Varyings)
		switch {
		case idx < na:
			b.WriteByte('A')
			writeInt(b, idx)
		case idx == na:
			b.WriteString(vsOut + ".Position")
		case idx < na+nv+1:
			b.WriteString(vsOut + ".M")
			writeInt(b, idx-na-1)
		default:
			b.WriteByte('l')
			writeInt(b, idx-(na+nv+1))
		}
	case p.FragmentFunc.Block:
		nv := len(p.Varyings)
		switch {
		case idx == 0:
			b.WriteString(vsOut + ".Position")
		case idx < nv+1:
			b.WriteString(vsOut + ".M")
			writeInt(b, idx-1)
		default:
			b.WriteByte('l')
			writeInt(b, idx-(nv+1))
		}
	default:
		b.WriteByte('l')
		writeInt(b, idx)
	}
}

func (c *compileContext) writeFunction(b *strings.Builder, p *shaderir.Program, f *shaderir.Func, prototype bool) {
	var retType string
	if f.Return.Main == shaderir.Array {
		retType = c.arrayReturnStruct(p, &f.Return)
	} else {
		t0, t1 := c.typ(p, &f.Return)
		if t1 == "" {
			retType = t0
		} else {
			retType = t0 + t1
		}
	}
	b.WriteString(retType)
	b.WriteString(" F")
	writeInt(b, f.Index)
	b.WriteByte('(')
	if len(f.InParams) == 0 && len(f.OutParams) == 0 {
		b.WriteString("void")
	} else {
		idx := 0
		for i := range f.InParams {
			if idx > 0 {
				b.WriteString(", ")
			}
			t := &f.InParams[i]
			if t.IsPtr() {
				pt := t.Deref()
				b.WriteString("inout ")
				c.writeVarDeclPrefix(b, p, &pt, "l", idx)
			} else {
				b.WriteString("in ")
				c.writeVarDeclPrefix(b, p, t, "l", idx)
			}
			idx++
		}
		for i := range f.OutParams {
			if idx > 0 {
				b.WriteString(", ")
			}
			b.WriteString("out ")
			c.writeVarDeclPrefix(b, p, &f.OutParams[i], "l", idx)
			idx++
		}
	}
	if prototype {
		b.WriteString(");\n")
		return
	}
	b.WriteString(") {\n")
	prevFunc := c.curFunc
	c.curFunc = f
	c.writeBlock(b, p, f.Block, f.Block, 0)
	if f.Return.Main != shaderir.None && !blockEndsWithReturn(f.Block, true) {
		b.WriteString("\treturn (")
		b.WriteString(retType)
		b.WriteString(")0;\n")
	}
	b.WriteString("}\n")
	c.curFunc = prevFunc
}

func (c *compileContext) writeInitVarAt(b *strings.Builder, p *shaderir.Program, t *shaderir.Type, name, idt string) {
	if t.Main == shaderir.Array {
		for i := range t.Length {
			c.writeInitVarAt(b, p, &t.Sub[0], name+"["+strconv.Itoa(i)+"]", idt)
		}
		return
	}
	b.WriteString(idt)
	b.WriteString(name)
	b.WriteString(" = ")
	c.writeVarInit(b, p, t)
	b.WriteString(";\n")
}

func (c *compileContext) writeInitVariable(b *strings.Builder, p *shaderir.Program, topBlock, block *shaderir.Block, index int, decl bool, level int) {
	t := p.LocalVariableType(topBlock, block, index)
	if t.Main == shaderir.None {
		return
	}
	idt := indentTabs(level + 1)
	if t.Main == shaderir.Array {
		name := c.localVariableName(p, topBlock, index)
		if decl {
			b.WriteString(idt)
			c.writeVarDecl(b, p, &t, name)
			b.WriteString(";\n")
		}
		c.writeInitVarAt(b, p, &t, name, idt)
		return
	}
	b.WriteString(idt)
	if decl {
		switch t.Main {
		case shaderir.Struct:
			b.WriteString(c.structName(p, &t))
		default:
			b.WriteString(basicTypeString(t.Main))
		}
		b.WriteByte(' ')
	}
	c.writeLocalVariableName(b, p, topBlock, index)
	b.WriteString(" = ")
	c.writeVarInit(b, p, &t)
	b.WriteString(";\n")
}

func (c *compileContext) writeExpr(b *strings.Builder, p *shaderir.Program, topBlock *shaderir.Block, e *shaderir.Expr) {
	if len(p.Privates) > 0 {
		if ref, ok := resolveFlatPriv(p, *e); ok {
			if ref.virtual {
				b.WriteString(c.flatPrivReadHelper(p, ref))
				b.WriteString("()")
			} else {
				b.WriteString(ref.prefix)
			}
			return
		}
	}
	switch e.Type {
	case shaderir.NumberExpr:
		writeNumberLiteral(b, e.Const, e.Unsigned)
	case shaderir.UniformVariable:
		b.WriteByte('U')
		writeInt(b, e.Index)
	case shaderir.PrivateVariable:
		b.WriteByte('P')
		writeInt(b, e.Index)
	case shaderir.TextureVariable:
		b.WriteByte('T')
		writeInt(b, e.Index)
	case shaderir.LocalVariable:
		c.writeLocalVariableName(b, p, topBlock, e.Index)
	case shaderir.StructMember:
		b.WriteByte('M')
		writeInt(b, e.Index)
	case shaderir.BuiltinFuncExpr:
		b.WriteString(c.builtinFuncString(e.BuiltinFunc))
	case shaderir.SwizzlingExpr:
		if !shaderir.IsValidSwizzling(e.Swizzling) {
			fmt.Fprintf(b, "?(unexpected swizzling: %s)", e.Swizzling)
		} else {
			b.WriteString(e.Swizzling)
		}
	case shaderir.FunctionExpr:
		b.WriteByte('F')
		writeInt(b, e.Index)
	case shaderir.Unary:
		switch e.Op {
		case shaderir.Add, shaderir.Sub, shaderir.NotOp, shaderir.ComplementOp:
			b.WriteString(opString(e.Op))
		default:
			fmt.Fprintf(b, "?(unexpected op: %d)", e.Op)
		}
		b.WriteByte('(')
		c.writeExpr(b, p, topBlock, &e.Exprs[0])
		b.WriteByte(')')
	case shaderir.Binary:
		switch e.Op {
		case shaderir.VectorEqualOp:
			b.WriteString("all((")
			c.writeExpr(b, p, topBlock, &e.Exprs[0])
			b.WriteString(") == (")
			c.writeExpr(b, p, topBlock, &e.Exprs[1])
			b.WriteString("))")
			return
		case shaderir.VectorNotEqualOp:
			b.WriteString("!all((")
			c.writeExpr(b, p, topBlock, &e.Exprs[0])
			b.WriteString(") == (")
			c.writeExpr(b, p, topBlock, &e.Exprs[1])
			b.WriteString("))")
			return
		case shaderir.MatrixMul:
			b.WriteString("mul(")
			c.writeExpr(b, p, topBlock, &e.Exprs[1])
			b.WriteString(", ")
			c.writeExpr(b, p, topBlock, &e.Exprs[0])
			b.WriteByte(')')
			return
		case shaderir.ModOp:
			if !e.Unsigned {
				b.WriteString("modInt((")
				c.writeExpr(b, p, topBlock, &e.Exprs[0])
				b.WriteString("), (")
				c.writeExpr(b, p, topBlock, &e.Exprs[1])
				b.WriteString("))")
				return
			}
		case shaderir.AndNot:
			b.WriteByte('(')
			c.writeExpr(b, p, topBlock, &e.Exprs[0])
			b.WriteString(") & ~(")
			c.writeExpr(b, p, topBlock, &e.Exprs[1])
			b.WriteByte(')')
			return
		}
		b.WriteByte('(')
		c.writeExpr(b, p, topBlock, &e.Exprs[0])
		b.WriteString(") ")
		b.WriteString(opString(e.Op))
		b.WriteString(" (")
		c.writeExpr(b, p, topBlock, &e.Exprs[1])
		b.WriteByte(')')
	case shaderir.Selection:
		b.WriteByte('(')
		c.writeExpr(b, p, topBlock, &e.Exprs[0])
		b.WriteString(") ? (")
		c.writeExpr(b, p, topBlock, &e.Exprs[1])
		b.WriteString(") : (")
		c.writeExpr(b, p, topBlock, &e.Exprs[2])
		b.WriteByte(')')
	case shaderir.Call:
		callee := &e.Exprs[0]
		nArgs := len(e.Exprs) - 1
		if callee.Type == shaderir.BuiltinFuncExpr {
			switch callee.BuiltinFunc {
			case shaderir.Vec2F, shaderir.Vec3F, shaderir.Vec4F, shaderir.IVec2F, shaderir.IVec3F, shaderir.IVec4F,
				shaderir.UVec2F, shaderir.UVec3F, shaderir.UVec4F:
				if nArgs == 1 {
					b.WriteByte('(')
					b.WriteString(c.builtinFuncString(callee.BuiltinFunc))
					b.WriteString(")(")
					c.writeExpr(b, p, topBlock, &e.Exprs[1])
					b.WriteByte(')')
					return
				}
			case shaderir.Mat2F:
				if nArgs == 1 {
					b.WriteString("float2x2FromScalar(")
					c.writeExpr(b, p, topBlock, &e.Exprs[1])
					b.WriteByte(')')
					return
				}
			case shaderir.Mat3F:
				if nArgs == 1 {
					b.WriteString("float3x3FromScalar(")
					c.writeExpr(b, p, topBlock, &e.Exprs[1])
					b.WriteByte(')')
					return
				}
			case shaderir.Mat4F:
				if nArgs == 1 {
					b.WriteString("float4x4FromScalar(")
					c.writeExpr(b, p, topBlock, &e.Exprs[1])
					b.WriteByte(')')
					return
				}
			case shaderir.TexelAt:
				c.writeExpr(b, p, topBlock, &e.Exprs[1])
				b.WriteString(".Load(int3(int2(floor(")
				for i := 2; i < len(e.Exprs); i++ {
					if i > 2 {
						b.WriteString(", ")
					}
					c.writeExpr(b, p, topBlock, &e.Exprs[i])
				}
				b.WriteString(")), 0))")
				return
			case shaderir.Min, shaderir.Max:
				cname := c.builtinFuncString(callee.BuiltinFunc)
				for i := 1; i < nArgs; i++ {
					b.WriteString(cname)
					b.WriteByte('(')
				}
				c.writeExpr(b, p, topBlock, &e.Exprs[1])
				for i := 2; i < len(e.Exprs); i++ {
					b.WriteString(", ")
					c.writeExpr(b, p, topBlock, &e.Exprs[i])
					b.WriteByte(')')
				}
				return
			case shaderir.FrontFacing:
				if c.library {
					b.WriteString("(true)")
				} else {
					b.WriteString(vsOut + ".FrontFacing")
				}
				return
			}
		}
		if callee.Type == shaderir.FunctionExpr && funcReturnType(p, callee.Index).Main == shaderir.Array {
			b.WriteByte('(')
			c.writeExpr(b, p, topBlock, callee)
			b.WriteByte('(')
			for i := 1; i < len(e.Exprs); i++ {
				if i > 1 {
					b.WriteString(", ")
				}
				c.writeExpr(b, p, topBlock, &e.Exprs[i])
			}
			b.WriteString(")).v")
			return
		}
		c.writeExpr(b, p, topBlock, callee)
		b.WriteByte('(')
		for i := 1; i < len(e.Exprs); i++ {
			if i > 1 {
				b.WriteString(", ")
			}
			c.writeExpr(b, p, topBlock, &e.Exprs[i])
		}
		b.WriteByte(')')
	case shaderir.FieldSelector:
		b.WriteByte('(')
		c.writeExpr(b, p, topBlock, &e.Exprs[0])
		b.WriteString(").")
		c.writeExpr(b, p, topBlock, &e.Exprs[1])
	case shaderir.Index:
		b.WriteByte('(')
		c.writeExpr(b, p, topBlock, &e.Exprs[0])
		b.WriteString(")[")
		c.writeExpr(b, p, topBlock, &e.Exprs[1])
		b.WriteByte(']')
	default:
		fmt.Fprintf(b, "?(unexpected expr: %d)", e.Type)
	}
}

func (c *compileContext) exprToString(p *shaderir.Program, topBlock *shaderir.Block, e *shaderir.Expr) string {
	var sb strings.Builder
	c.writeExpr(&sb, p, topBlock, e)
	return sb.String()
}

func (c *compileContext) writeBlock(b *strings.Builder, p *shaderir.Program, topBlock, block *shaderir.Block, level int) {
	if block == nil {
		return
	}
	for i := range block.LocalVars {
		c.writeInitVariable(b, p, topBlock, block, block.LocalVarIndexOffset+i, true, level)
	}

	idt := indentTabs(level + 1)
	for si := range block.Stmts {
		s := &block.Stmts[si]
		switch s.Type {
		case shaderir.ExprStmt:
			if len(p.Privates) > 0 {
				if ptrLines, ok := c.emitFlatPrivPtrCall(p, idt, nil, s.Exprs[0], func(e *shaderir.Expr) string {
					return c.exprToString(p, topBlock, e)
				}); ok {
					for _, l := range ptrLines {
						b.WriteString(l)
						b.WriteByte('\n')
					}
					continue
				}
			}
			b.WriteString(idt)
			if s.Exprs[0].Type == shaderir.Call && len(s.Exprs[0].Exprs) > 0 && s.Exprs[0].Exprs[0].Type == shaderir.FunctionExpr {
				call := &s.Exprs[0]
				c.writeExpr(b, p, topBlock, &call.Exprs[0])
				b.WriteByte('(')
				for i := 1; i < len(call.Exprs); i++ {
					if i > 1 {
						b.WriteString(", ")
					}
					c.writeExpr(b, p, topBlock, &call.Exprs[i])
				}
				b.WriteString(");\n")
				continue
			}
			c.writeExpr(b, p, topBlock, &s.Exprs[0])
			b.WriteString(";\n")
		case shaderir.BlockStmt:
			b.WriteString(idt)
			b.WriteString("{\n")
			c.writeBlock(b, p, topBlock, s.Blocks[0], level+1)
			b.WriteString(idt)
			b.WriteString("}\n")
		case shaderir.Assign:
			lhs := &s.Exprs[0]
			rhs := &s.Exprs[1]
			if len(p.Privates) > 0 {
				if ptrLines, ok := c.emitFlatPrivPtrCall(p, idt, lhs, *rhs, func(e *shaderir.Expr) string {
					return c.exprToString(p, topBlock, e)
				}); ok {
					for _, l := range ptrLines {
						b.WriteString(l)
						b.WriteByte('\n')
					}
					continue
				}
				if ref, ok := resolveFlatPriv(p, *lhs); ok {
					if ref.virtual {
						b.WriteString(idt)
						b.WriteString(c.flatPrivWriteHelper(p, ref))
						b.WriteByte('(')
						c.writeExpr(b, p, topBlock, rhs)
						b.WriteString(");\n")
						continue
					}
					if !exprContainsCall(rhs) && ref.typ.Main == shaderir.Array && (len(ref.typ.Sub) == 0 || ref.typ.Sub[0].Main != shaderir.Array) {
						rs := c.exprToString(p, topBlock, rhs)
						for i := range ref.typ.Length {
							b.WriteString(idt)
							b.WriteString(ref.prefix)
							b.WriteByte('[')
							writeInt(b, i)
							b.WriteString("] = ")
							b.WriteString(rs)
							b.WriteByte('[')
							writeInt(b, i)
							b.WriteString("];\n")
						}
						continue
					}
				}
			}
			if !exprContainsCall(rhs) {
				if lhs.Type == shaderir.LocalVariable {
					if t := p.LocalVariableType(topBlock, block, lhs.Index).Deref(); t.Main == shaderir.Array && (len(t.Sub) == 0 || t.Sub[0].Main != shaderir.Array) {
						ls := c.exprToString(p, topBlock, lhs)
						rs := c.exprToString(p, topBlock, rhs)
						for i := range t.Length {
							b.WriteString(idt)
							b.WriteString(ls)
							b.WriteByte('[')
							writeInt(b, i)
							b.WriteString("] = ")
							b.WriteString(rs)
							b.WriteByte('[')
							writeInt(b, i)
							b.WriteString("];\n")
						}
						continue
					}
				}
				if lhs.Type == shaderir.PrivateVariable {
					if t := p.Privates[lhs.Index]; t.Main == shaderir.Array && (len(t.Sub) == 0 || t.Sub[0].Main != shaderir.Array) {
						ls := c.exprToString(p, topBlock, lhs)
						rs := c.exprToString(p, topBlock, rhs)
						for i := range t.Length {
							b.WriteString(idt)
							b.WriteString(ls)
							b.WriteByte('[')
							writeInt(b, i)
							b.WriteString("] = ")
							b.WriteString(rs)
							b.WriteByte('[')
							writeInt(b, i)
							b.WriteString("];\n")
						}
						continue
					}
				}
			}
			b.WriteString(idt)
			c.writeExpr(b, p, topBlock, lhs)
			b.WriteString(" = ")
			c.writeExpr(b, p, topBlock, rhs)
			b.WriteString(";\n")
		case shaderir.Init:
			c.writeInitVariable(b, p, topBlock, block, s.InitIndex, false, level)
		case shaderir.If:
			b.WriteString(idt)
			b.WriteString("if (")
			c.writeExpr(b, p, topBlock, &s.Exprs[0])
			b.WriteString(") {\n")
			c.writeBlock(b, p, topBlock, s.Blocks[0], level+1)
			if len(s.Blocks) > 1 {
				b.WriteString(idt)
				b.WriteString("} else {\n")
				c.writeBlock(b, p, topBlock, s.Blocks[1], level+1)
			}
			b.WriteString(idt)
			b.WriteString("}\n")
		case shaderir.For:
			if s.IsForeverLoop() {
				b.WriteString(idt)
				b.WriteString("for (;;) {\n")
				c.writeBlock(b, p, topBlock, s.Blocks[0], level+1)
				b.WriteString(idt)
				b.WriteString("}\n")
				break
			}
			t0, t1 := typeString(&s.ForVarType)
			b.WriteString(idt)
			b.WriteString("for (")
			b.WriteString(t0)
			b.WriteByte(' ')
			c.writeLocalVariableName(b, p, topBlock, s.ForVarIndex)
			b.WriteString(t1)
			b.WriteString(" = ")
			if len(s.Exprs) == 2 {
				c.writeExpr(b, p, topBlock, &s.Exprs[0])
			} else {
				writeNumberLiteral(b, s.ForInit, false)
			}
			b.WriteString("; ")
			c.writeLocalVariableName(b, p, topBlock, s.ForVarIndex)
			b.WriteByte(' ')
			switch s.ForOp {
			case shaderir.LessThanOp, shaderir.LessThanEqualOp, shaderir.GreaterThanOp, shaderir.GreaterThanEqualOp, shaderir.EqualOp, shaderir.NotEqualOp:
				b.WriteString(opString(s.ForOp))
			default:
				fmt.Fprintf(b, "?(unexpected op: %d)", s.ForOp)
			}
			b.WriteByte(' ')
			if len(s.Exprs) == 2 {
				c.writeExpr(b, p, topBlock, &s.Exprs[1])
			} else {
				writeNumberLiteral(b, s.ForEnd, false)
			}
			b.WriteString("; ")
			switch val := s.ForDelta.Float64(); val {
			case 0:
				fmt.Fprintf(b, "?(unexpected delta: %v)", s.ForDelta)
			case 1:
				c.writeLocalVariableName(b, p, topBlock, s.ForVarIndex)
				b.WriteString("++")
			case -1:
				c.writeLocalVariableName(b, p, topBlock, s.ForVarIndex)
				b.WriteString("--")
			default:
				c.writeLocalVariableName(b, p, topBlock, s.ForVarIndex)
				d := s.ForDelta
				if val > 0 {
					b.WriteString(" += ")
				} else {
					d = d.Neg()
					b.WriteString(" -= ")
				}
				writeNumberLiteral(b, d, s.ForVarType.Scalar() == shaderir.Uint)
			}
			b.WriteString(") {\n")
			c.writeBlock(b, p, topBlock, s.Blocks[0], level+1)
			b.WriteString(idt)
			b.WriteString("}\n")
		case shaderir.Continue:
			b.WriteString(idt)
			b.WriteString("continue;\n")
		case shaderir.Break:
			b.WriteString(idt)
			b.WriteString("break;\n")
		case shaderir.Return:
			switch {
			case topBlock == p.VertexFunc.Block:
				b.WriteString(idt)
				b.WriteString("return " + vsOut + ";\n")
			case len(s.Exprs) == 0:
				b.WriteString(idt)
				b.WriteString("return;\n")
			case c.curFunc != nil && c.curFunc.Return.Main == shaderir.Array:
				retName := c.arrayReturnStruct(p, &c.curFunc.Return)
				b.WriteString(idt)
				b.WriteString("{\n")
				b.WriteString(idt)
				b.WriteByte('\t')
				b.WriteString(retName)
				b.WriteString(" __ret = (")
				b.WriteString(retName)
				b.WriteString(")0;\n")
				b.WriteString(idt)
				b.WriteString("\t__ret.v = ")
				c.writeExpr(b, p, topBlock, &s.Exprs[0])
				b.WriteString(";\n")
				b.WriteString(idt)
				b.WriteString("\treturn __ret;\n")
				b.WriteString(idt)
				b.WriteString("}\n")
			default:
				b.WriteString(idt)
				b.WriteString("return ")
				c.writeExpr(b, p, topBlock, &s.Exprs[0])
				b.WriteString(";\n")
			}
		case shaderir.Discard:
			b.WriteString(idt)
			b.WriteString("discard;\n")
			b.WriteString(idt)
			b.WriteString("return float4(0.0, 0.0, 0.0, 0.0);\n")
		default:
			fmt.Fprintf(b, "%s?(unexpected stmt: %d)\n", idt, s.Type)
		}
	}
}

func (c *compileContext) writeGlobals(b *strings.Builder, p *shaderir.Program, offsets []int, cbuffer, texture int, blankBeforePrivates bool) {
	if len(p.Uniforms) > 0 {
		b.WriteString("\n\ncbuffer Uniforms : register(b")
		writeInt(b, cbuffer)
		b.WriteString(") {\n")
		for i := range p.Uniforms {
			b.WriteByte('\t')
			c.writeVarDeclPrefix(b, p, &p.Uniforms[i], "U", i)
			b.WriteString(" : packoffset(c")
			writeInt(b, offsets[i]/UniformVariableBoundaryInDwords)
			switch offsets[i] % UniformVariableBoundaryInDwords {
			case 1:
				b.WriteString(".y")
			case 2:
				b.WriteString(".z")
			case 3:
				b.WriteString(".w")
			}
			b.WriteString(");\n")
		}
		b.WriteByte('}')
	}
	if p.TextureCount > 0 {
		b.WriteString("\n\n")
		for i := range p.TextureCount {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("Texture2D T")
			writeInt(b, i)
			b.WriteString(" : register(t")
			writeInt(b, texture+i)
			b.WriteString(");")
		}
	}
	if len(p.Privates) > 0 {
		if p.TextureCount > 0 && !blankBeforePrivates {
			b.WriteByte('\n')
		} else {
			b.WriteString("\n\n")
		}
		first := true
		for i, t := range p.Privates {
			var leaves []flatPrivLeaf
			collectFlatPrivLeaves("P"+strconv.Itoa(i), t, &leaves)
			for _, leaf := range leaves {
				if !first {
					b.WriteByte('\n')
				}
				first = false
				b.WriteString("static ")
				c.writeVarDecl(b, p, &leaf.typ, leaf.name)
				b.WriteByte(';')
			}
		}
	}
}

func Compile(p *shaderir.Program) (vertexShader, pixelShader, vertexPrelude, pixelPrelude string) {
	offsets := UniformVariableOffsetsInDwords(p)

	c := &compileContext{}

	var vpBuf, ppBuf strings.Builder
	vpBuf.Grow(1024)
	writePrelude(&vpBuf, p, true)
	vertexPrelude = vpBuf.String()

	ppBuf.Grow(1024)
	writePrelude(&ppBuf, p, false)
	pixelPrelude = ppBuf.String()

	var globalsBuf strings.Builder
	globalsBuf.Grow(256)
	c.writeGlobals(&globalsBuf, p, offsets, 0, 0, true)
	globalsStr := globalsBuf.String()

	var vsBody strings.Builder
	vsBody.Grow(1024)
	var vsfuncs []*shaderir.Func
	if p.VertexFunc.Block != nil {
		vsfuncs = p.ReachableFuncsFromBlock(p.VertexFunc.Block)
	} else {
		vsfuncs = make([]*shaderir.Func, 0, len(p.Funcs))
		for i := range p.Funcs {
			vsfuncs = append(vsfuncs, &p.Funcs[i])
		}
	}
	if len(vsfuncs) > 0 {
		vsBody.WriteString("\n\n")
		for _, f := range vsfuncs {
			c.writeFunction(&vsBody, p, f, true)
		}
		for _, f := range vsfuncs {
			vsBody.WriteByte('\n')
			c.writeFunction(&vsBody, p, f, false)
		}
	}
	if p.VertexFunc.Block != nil && len(p.VertexFunc.Block.Stmts) > 0 {
		if vsBody.Len() == 0 {
			vsBody.WriteString("\n\n")
		} else {
			vsBody.WriteByte('\n')
		}
		vsBody.WriteString("Varyings VSMain(")
		for i, a := range p.Attributes {
			if i > 0 {
				vsBody.WriteString(", ")
			}
			switch i {
			case 0:
				vsBody.WriteString("float2 A0 : POSITION")
			case 1:
				vsBody.WriteString("float2 A1 : TEXCOORD")
			case 2:
				vsBody.WriteString("float4 A2 : COLOR0")
			default:
				if a.Main != shaderir.Vec4 {
					fmt.Fprintf(&vsBody, "?(unexpected type: %s) A%d : COLOR%d", a, i, i-2)
				} else {
					vsBody.WriteString("float4 A")
					writeInt(&vsBody, i)
					vsBody.WriteString(" : COLOR")
					writeInt(&vsBody, i-2)
				}
			}
		}
		vsBody.WriteString(") {\n\tVaryings " + vsOut + ";\n")
		c.writeBlock(&vsBody, p, p.VertexFunc.Block, p.VertexFunc.Block, 0)
		if !strings.HasSuffix(vsBody.String(), "\treturn "+vsOut+";\n") {
			vsBody.WriteString("\treturn " + vsOut + ";\n")
		}
		vsBody.WriteString("}\n")
	}

	var psBody strings.Builder
	psBody.Grow(1024)
	var psfuncs []*shaderir.Func
	if p.FragmentFunc.Block != nil {
		psfuncs = p.ReachableFuncsFromBlock(p.FragmentFunc.Block)
	} else {
		psfuncs = make([]*shaderir.Func, 0, len(p.Funcs))
		for i := range p.Funcs {
			psfuncs = append(psfuncs, &p.Funcs[i])
		}
	}
	if len(psfuncs) > 0 {
		psBody.WriteString("\n\n")
		for _, f := range psfuncs {
			c.writeFunction(&psBody, p, f, true)
		}
		for _, f := range psfuncs {
			psBody.WriteByte('\n')
			c.writeFunction(&psBody, p, f, false)
		}
	}
	if p.FragmentFunc.Block != nil && len(p.FragmentFunc.Block.Stmts) > 0 {
		if psBody.Len() == 0 {
			psBody.WriteString("\n\n")
		} else {
			psBody.WriteByte('\n')
		}
		psBody.WriteString("float4 PSMain(Varyings " + vsOut + ") : SV_TARGET {\n")
		c.writeBlock(&psBody, p, p.FragmentFunc.Block, p.FragmentFunc.Block, 0)
		if !blockEndsWithReturn(p.FragmentFunc.Block, true) {
			psBody.WriteString("\treturn (float4)0;\n")
		}
		psBody.WriteString("}\n")
	}

	var stBuf strings.Builder
	if len(c.structTypes) > 0 || len(c.arrayReturnTypes) > 0 {
		c.writeStructDecls(&stBuf, p)
	}
	st := stBuf.String()
	fp := c.flatPrivHelperDecls()

	assemble := func(prelude string, body *strings.Builder) string {
		var out strings.Builder
		out.Grow(len(prelude) + len(st) + len(globalsStr) + len(fp) + body.Len() + 16)
		out.WriteString(prelude)
		if st != "" {
			out.WriteString("\n\n")
			out.WriteString(st)
		}
		out.WriteString(globalsStr)
		if len(p.Privates) > 0 && fp != "" {
			out.WriteString("\n\n")
			out.WriteString(fp)
		}
		out.WriteString(body.String())
		s := collapseBlankLines(out.String())
		return strings.TrimSpace(s) + "\n"
	}

	vertexShader = assemble(vertexPrelude, &vsBody)
	pixelShader = assemble(pixelPrelude, &psBody)
	return
}

func (c *compileContext) typ(p *shaderir.Program, t *shaderir.Type) (string, string) {
	switch t.Main {
	case shaderir.None:
		return "void", ""
	case shaderir.Array:
		t0, t1 := c.typ(p, &t.Sub[0])
		return t0, fmt.Sprintf("[%d]", t.Length) + t1
	case shaderir.Struct:
		return c.structName(p, t), ""
	default:
		return typeString(t)
	}
}

func (c *compileContext) varDecl(p *shaderir.Program, t *shaderir.Type, varname string) string {
	switch t.Main {
	case shaderir.None:
		return "?(none)"
	case shaderir.Struct:
		return fmt.Sprintf("%s %s", c.structName(p, t), varname)
	default:
		t0, t1 := c.typ(p, t)
		return fmt.Sprintf("%s %s%s", t0, varname, t1)
	}
}

func (c *compileContext) varInit(p *shaderir.Program, t *shaderir.Type) string {
	switch t.Main {
	case shaderir.None:
		return "?(none)"
	case shaderir.Array:
		init := c.varInit(p, &t.Sub[0])
		es := make([]string, 0, t.Length)
		for range t.Length {
			es = append(es, init)
		}
		t0, t1 := c.typ(p, t)
		return fmt.Sprintf("%s%s(%s)", t0, t1, strings.Join(es, ", "))
	case shaderir.Struct:
		return fmt.Sprintf("(%s)0", c.structName(p, t))
	case shaderir.Bool:
		return "false"
	case shaderir.Int, shaderir.IVec2, shaderir.IVec3, shaderir.IVec4:
		return "0"
	case shaderir.Uint, shaderir.UVec2, shaderir.UVec3, shaderir.UVec4:
		return "0u"
	case shaderir.Float, shaderir.Vec2, shaderir.Vec3, shaderir.Vec4,
		shaderir.Mat2, shaderir.Mat3, shaderir.Mat4,
		shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3x2, shaderir.Mat3x4, shaderir.Mat4x2, shaderir.Mat4x3:
		return "0.0"
	default:
		t0, t1 := c.typ(p, t)
		panic(fmt.Sprintf("hlsl: unexpected type: %s%s", t0, t1))
	}
}

func (c *compileContext) function(p *shaderir.Program, f *shaderir.Func, prototype bool) []string {
	var args []string
	var idx int
	for _, t := range f.InParams {
		if t.IsPtr() {
			pt := t.Deref()
			args = append(args, "inout "+c.varDecl(p, &pt, fmt.Sprintf("l%d", idx)))
		} else {
			args = append(args, "in "+c.varDecl(p, &t, fmt.Sprintf("l%d", idx)))
		}
		idx++
	}
	for _, t := range f.OutParams {
		args = append(args, "out "+c.varDecl(p, &t, fmt.Sprintf("l%d", idx)))
		idx++
	}
	argsstr := "void"
	if len(args) > 0 {
		argsstr = strings.Join(args, ", ")
	}

	var retType string
	if f.Return.Main == shaderir.Array {
		retType = c.arrayReturnStruct(p, &f.Return)
	} else {
		t0, t1 := c.typ(p, &f.Return)
		retType = t0 + t1
	}
	sig := fmt.Sprintf("%s F%d(%s)", retType, f.Index, argsstr)

	var lines []string
	if prototype {
		lines = append(lines, fmt.Sprintf("%s;", sig))
		return lines
	}
	prevFunc := c.curFunc
	c.curFunc = f
	lines = append(lines, fmt.Sprintf("%s {", sig))
	lines = append(lines, c.block(p, f.Block, f.Block, 0)...)
	if f.Return.Main != shaderir.None && !blockEndsWithReturn(f.Block, true) {
		lines = append(lines, fmt.Sprintf("\treturn (%s)0;", retType))
	}
	lines = append(lines, "}")
	c.curFunc = prevFunc

	return lines
}

// blockEndsWithReturn reports whether b syntactically terminates in a return
// statement on every path without relying on infinite-loop analysis. FXC
// rejects non-void functions ending in for (;;) with X3507 once inlined into a
// caller's loop (#4736).
func blockEndsWithReturn(b *shaderir.Block, discardReturns bool) bool {
	if b == nil || len(b.Stmts) == 0 {
		return false
	}
	last := b.Stmts[len(b.Stmts)-1]
	switch last.Type {
	case shaderir.Return:
		return true
	case shaderir.Discard:
		return discardReturns
	case shaderir.BlockStmt:
		return len(last.Blocks) > 0 && blockEndsWithReturn(last.Blocks[0], discardReturns)
	case shaderir.If:
		return len(last.Blocks) > 1 && blockEndsWithReturn(last.Blocks[0], discardReturns) && blockEndsWithReturn(last.Blocks[1], discardReturns)
	default:
		return false
	}
}

func constantToNumberLiteral(v shaderir.Const) string {
	return numberLiteral(v, false)
}

// numberLiteral writes v, as an unsigned integer for unsigned (1u).
func numberLiteral(v shaderir.Const, unsigned bool) string {
	switch v.Kind() {
	case shaderir.ConstBool:
		if v.Bool() {
			return "true"
		}
		return "false"
	case shaderir.ConstInt:
		x, _ := v.Int64()
		if unsigned {
			return strconv.FormatUint(uint64(uint32(x)), 10) + "u"
		}
		return strconv.FormatInt(x, 10)
	case shaderir.ConstFloat:
		x := v.Float64()
		if i := math.Floor(x); i == x && math.Abs(x) < 1<<63 {
			return strconv.FormatInt(int64(i), 10) + ".0"
		}
		return strconv.FormatFloat(x, 'e', 10, 64)
	}
	return fmt.Sprintf("?(unexpected literal: %s)", v)
}

func (c *compileContext) localVariableName(p *shaderir.Program, topBlock *shaderir.Block, idx int) string {
	switch topBlock {
	case p.VertexFunc.Block:
		na := len(p.Attributes)
		nv := len(p.Varyings)
		switch {
		case idx < na:
			return "A" + strconv.Itoa(idx)
		case idx == na:
			return vsOut + ".Position"
		case idx < na+nv+1:
			return vsOut + ".M" + strconv.Itoa(idx-na-1)
		default:
			return "l" + strconv.Itoa(idx-(na+nv+1))
		}
	case p.FragmentFunc.Block:
		nv := len(p.Varyings)
		switch {
		case idx == 0:
			return vsOut + ".Position"
		case idx < nv+1:
			return vsOut + ".M" + strconv.Itoa(idx-1)
		default:
			return "l" + strconv.Itoa(idx-(nv+1))
		}
	default:
		return "l" + strconv.Itoa(idx)
	}
}

func (c *compileContext) initVarAt(p *shaderir.Program, t *shaderir.Type, name, idt string) []string {
	if t.Main == shaderir.Array {
		var lines []string
		for i := range t.Length {
			lines = append(lines, c.initVarAt(p, &t.Sub[0], name+"["+strconv.Itoa(i)+"]", idt)...)
		}
		return lines
	}
	return []string{idt + name + " = " + c.varInit(p, t) + ";"}
}

func (c *compileContext) initVariable(p *shaderir.Program, topBlock, block *shaderir.Block, index int, decl bool, level int) []string {
	idt := indentTabs(level + 1)
	name := c.localVariableName(p, topBlock, index)
	t := p.LocalVariableType(topBlock, block, index)

	var lines []string
	switch t.Main {
	case shaderir.Array:
		if decl {
			lines = append(lines, idt+c.varDecl(p, &t, name)+";")
		}
		lines = append(lines, c.initVarAt(p, &t, name, idt)...)
	case shaderir.None:
		// The type is None e.g., when the variable is a for-loop counter.
	default:
		if decl {
			return []string{idt + c.varDecl(p, &t, name) + " = " + c.varInit(p, &t) + ";"}
		}
		return []string{idt + name + " = " + c.varInit(p, &t) + ";"}
	}
	return lines
}

func (c *compileContext) block(p *shaderir.Program, topBlock, block *shaderir.Block, level int) []string {
	if block == nil {
		return nil
	}

	lines := make([]string, 0, len(block.LocalVars)+len(block.Stmts))
	for i := range block.LocalVars {
		lines = append(lines, c.initVariable(p, topBlock, block, block.LocalVarIndexOffset+i, true, level)...)
	}

	var expr func(e *shaderir.Expr) string
	expr = func(e *shaderir.Expr) string {
		if ref, ok := resolveFlatPriv(p, *e); ok {
			if ref.virtual {
				return c.flatPrivReadHelper(p, ref) + "()"
			}
			return ref.prefix
		}
		switch e.Type {
		case shaderir.NumberExpr:
			return numberLiteral(e.Const, e.Unsigned)
		case shaderir.UniformVariable:
			return "U" + strconv.Itoa(e.Index)
		case shaderir.PrivateVariable:
			return "P" + strconv.Itoa(e.Index)
		case shaderir.TextureVariable:
			return "T" + strconv.Itoa(e.Index)
		case shaderir.LocalVariable:
			return c.localVariableName(p, topBlock, e.Index)
		case shaderir.StructMember:
			return "M" + strconv.Itoa(e.Index)
		case shaderir.BuiltinFuncExpr:
			return c.builtinFuncString(e.BuiltinFunc)
		case shaderir.SwizzlingExpr:
			if !shaderir.IsValidSwizzling(e.Swizzling) {
				return fmt.Sprintf("?(unexpected swizzling: %s)", e.Swizzling)
			}
			return e.Swizzling
		case shaderir.FunctionExpr:
			return "F" + strconv.Itoa(e.Index)
		case shaderir.Unary:
			var op string
			switch e.Op {
			case shaderir.Add, shaderir.Sub, shaderir.NotOp, shaderir.ComplementOp:
				op = opString(e.Op)
			default:
				op = fmt.Sprintf("?(unexpected op: %d)", e.Op)
			}
			return op + "(" + expr(&e.Exprs[0]) + ")"
		case shaderir.Binary:
			switch e.Op {
			case shaderir.VectorEqualOp:
				return "all((" + expr(&e.Exprs[0]) + ") == (" + expr(&e.Exprs[1]) + "))"
			case shaderir.VectorNotEqualOp:
				return "!all((" + expr(&e.Exprs[0]) + ") == (" + expr(&e.Exprs[1]) + "))"
			case shaderir.MatrixMul:
				// If either is a matrix, use the mul function.
				// Swap the order of the lhs and the rhs since matrices are row-major in HLSL.
				return "mul(" + expr(&e.Exprs[1]) + ", " + expr(&e.Exprs[0]) + ")"
			case shaderir.ModOp:
				if e.Unsigned {
					break // unsigned integers have the plain operator
				}
				// Use modInt instead of '%' to avoid fxc's warning X3556 for signed integers.
				return "modInt((" + expr(&e.Exprs[0]) + "), (" + expr(&e.Exprs[1]) + "))"
			case shaderir.AndNot:
				return "(" + expr(&e.Exprs[0]) + ") & ~(" + expr(&e.Exprs[1]) + ")"
			}
			return "(" + expr(&e.Exprs[0]) + ") " + opString(e.Op) + " (" + expr(&e.Exprs[1]) + ")"
		case shaderir.Selection:
			return "(" + expr(&e.Exprs[0]) + ") ? (" + expr(&e.Exprs[1]) + ") : (" + expr(&e.Exprs[2]) + ")"
		case shaderir.Call:
			callee := e.Exprs[0]
			args := make([]string, 0, len(e.Exprs)-1)
			for i := 1; i < len(e.Exprs); i++ {
				args = append(args, expr(&e.Exprs[i]))
			}
			if callee.Type == shaderir.BuiltinFuncExpr {
				switch callee.BuiltinFunc {
				case shaderir.Vec2F, shaderir.Vec3F, shaderir.Vec4F, shaderir.IVec2F, shaderir.IVec3F, shaderir.IVec4F,
					shaderir.UVec2F, shaderir.UVec3F, shaderir.UVec4F:
					if len(args) == 1 {
						// Use casting. For example, `float4(1)` doesn't work.
						return "(" + expr(&e.Exprs[0]) + ")(" + args[0] + ")"
					}
				case shaderir.Mat2F:
					if len(args) == 1 {
						// A single argument is always a float scalar: the front end lowers a matrix
						// argument to the argument itself.
						// In HLSL, casting a scalar to a matrix initializes all the components.
						// There seems to be no easy way to have an identity matrix.
						return "float2x2FromScalar(" + args[0] + ")"
					}
				case shaderir.Mat3F:
					if len(args) == 1 {
						return "float3x3FromScalar(" + args[0] + ")"
					}
				case shaderir.Mat4F:
					if len(args) == 1 {
						return "float4x4FromScalar(" + args[0] + ")"
					}
				case shaderir.TexelAt:
					// Floor the position so that a negative position is out of the texture.
					return args[0] + ".Load(int3(int2(floor(" + strings.Join(args[1:], ", ") + ")), 0))"
				}
			}
			if callee.Type == shaderir.BuiltinFuncExpr && (callee.BuiltinFunc == shaderir.Min || callee.BuiltinFunc == shaderir.Max) {
				cname := expr(&callee)
				result := args[0]
				for i := 1; i < len(args); i++ {
					result = cname + "(" + result + ", " + args[i] + ")"
				}
				return result
			}
			if callee.Type == shaderir.BuiltinFuncExpr && callee.BuiltinFunc == shaderir.FrontFacing {
				if c.library {
					return "(true)"
				}
				return vsOut + ".FrontFacing"
			}
			if callee.Type == shaderir.FunctionExpr && funcReturnType(p, callee.Index).Main == shaderir.Array {
				return "(" + expr(&callee) + "(" + strings.Join(args, ", ") + ")).v"
			}
			return expr(&e.Exprs[0]) + "(" + strings.Join(args, ", ") + ")"
		case shaderir.FieldSelector:
			return "(" + expr(&e.Exprs[0]) + ")." + expr(&e.Exprs[1])
		case shaderir.Index:
			return "(" + expr(&e.Exprs[0]) + ")[" + expr(&e.Exprs[1]) + "]"
		default:
			return fmt.Sprintf("?(unexpected expr: %d)", e.Type)
		}
	}

	idt := indentTabs(level + 1)
	for _, s := range block.Stmts {
		switch s.Type {
		case shaderir.ExprStmt:
			if ptrLines, ok := c.emitFlatPrivPtrCall(p, idt, nil, s.Exprs[0], expr); ok {
				lines = append(lines, ptrLines...)
				continue
			}
			if s.Exprs[0].Type == shaderir.Call && len(s.Exprs[0].Exprs) > 0 && s.Exprs[0].Exprs[0].Type == shaderir.FunctionExpr {
				args := make([]string, 0, len(s.Exprs[0].Exprs)-1)
				for i := range s.Exprs[0].Exprs[1:] {
					args = append(args, expr(&s.Exprs[0].Exprs[1+i]))
				}
				lines = append(lines, idt+expr(&s.Exprs[0].Exprs[0])+"("+strings.Join(args, ", ")+");")
				continue
			}
			lines = append(lines, idt+expr(&s.Exprs[0])+";")
		case shaderir.BlockStmt:
			lines = append(lines, idt+"{")
			lines = append(lines, c.block(p, topBlock, s.Blocks[0], level+1)...)
			lines = append(lines, idt+"}")
		case shaderir.Assign:
			lhs := s.Exprs[0]
			rhs := s.Exprs[1]
			if ptrLines, ok := c.emitFlatPrivPtrCall(p, idt, &lhs, rhs, expr); ok {
				lines = append(lines, ptrLines...)
				continue
			}
			if ref, ok := resolveFlatPriv(p, lhs); ok {
				if ref.virtual {
					lines = append(lines, idt+c.flatPrivWriteHelper(p, ref)+"("+expr(&rhs)+");")
					continue
				}
				if !exprContainsCall(&rhs) && ref.typ.Main == shaderir.Array && (len(ref.typ.Sub) == 0 || ref.typ.Sub[0].Main != shaderir.Array) {
					rs := expr(&rhs)
					for i := range ref.typ.Length {
						idx := strconv.Itoa(i)
						lines = append(lines, idt+ref.prefix+"["+idx+"] = "+rs+"["+idx+"];")
					}
					continue
				}
			}
			if !exprContainsCall(&rhs) {
				if lhs.Type == shaderir.LocalVariable {
					if t := p.LocalVariableType(topBlock, block, lhs.Index).Deref(); t.Main == shaderir.Array && (len(t.Sub) == 0 || t.Sub[0].Main != shaderir.Array) {
						ls, rs := expr(&lhs), expr(&rhs)
						for i := range t.Length {
							idx := strconv.Itoa(i)
							lines = append(lines, idt+ls+"["+idx+"] = "+rs+"["+idx+"];")
						}
						continue
					}
				}
				if lhs.Type == shaderir.PrivateVariable {
					if t := p.Privates[lhs.Index]; t.Main == shaderir.Array && (len(t.Sub) == 0 || t.Sub[0].Main != shaderir.Array) {
						ls, rs := expr(&lhs), expr(&rhs)
						for i := range t.Length {
							idx := strconv.Itoa(i)
							lines = append(lines, idt+ls+"["+idx+"] = "+rs+"["+idx+"];")
						}
						continue
					}
				}
			}
			lines = append(lines, idt+expr(&lhs)+" = "+expr(&rhs)+";")
		case shaderir.Init:
			lines = append(lines, c.initVariable(p, topBlock, block, s.InitIndex, false, level)...)
		case shaderir.If:
			lines = append(lines, idt+"if ("+expr(&s.Exprs[0])+") {")
			lines = append(lines, c.block(p, topBlock, s.Blocks[0], level+1)...)
			if len(s.Blocks) > 1 {
				lines = append(lines, idt+"} else {")
				lines = append(lines, c.block(p, topBlock, s.Blocks[1], level+1)...)
			}
			lines = append(lines, idt+"}")
		case shaderir.For:
			if s.IsForeverLoop() {
				lines = append(lines, idt+"for (;;) {")
				lines = append(lines, c.block(p, topBlock, s.Blocks[0], level+1)...)
				lines = append(lines, idt+"}")
				break
			}
			v := c.localVariableName(p, topBlock, s.ForVarIndex)
			var delta string
			switch val := s.ForDelta.Float64(); val {
			case 0:
				delta = fmt.Sprintf("?(unexpected delta: %v)", s.ForDelta)
			case 1:
				delta = v + "++"
			case -1:
				delta = v + "--"
			default:
				d := s.ForDelta
				if val > 0 {
					delta = v + " += " + numberLiteral(d, s.ForVarType.Scalar() == shaderir.Uint)
				} else {
					d = d.Neg()
					delta = v + " -= " + numberLiteral(d, s.ForVarType.Scalar() == shaderir.Uint)
				}
			}
			var op string
			switch s.ForOp {
			case shaderir.LessThanOp, shaderir.LessThanEqualOp, shaderir.GreaterThanOp, shaderir.GreaterThanEqualOp, shaderir.EqualOp, shaderir.NotEqualOp:
				op = opString(s.ForOp)
			default:
				op = fmt.Sprintf("?(unexpected op: %d)", s.ForOp)
			}

			t := s.ForVarType
			var init, end string
			if len(s.Exprs) == 2 {
				init, end = expr(&s.Exprs[0]), expr(&s.Exprs[1])
			} else {
				init, end = constantToNumberLiteral(s.ForInit), constantToNumberLiteral(s.ForEnd)
			}
			t0, t1 := typeString(&t)
			lines = append(lines, idt+"for ("+t0+" "+v+t1+" = "+init+"; "+v+" "+op+" "+end+"; "+delta+") {")
			lines = append(lines, c.block(p, topBlock, s.Blocks[0], level+1)...)
			lines = append(lines, idt+"}")
		case shaderir.Continue:
			lines = append(lines, idt+"continue;")
		case shaderir.Break:
			lines = append(lines, idt+"break;")
		case shaderir.Return:
			switch {
			case topBlock == p.VertexFunc.Block:
				lines = append(lines, idt+"return "+vsOut+";")
			case len(s.Exprs) == 0:
				lines = append(lines, idt+"return;")
			case c.curFunc != nil && c.curFunc.Return.Main == shaderir.Array:
				retName := c.arrayReturnStruct(p, &c.curFunc.Return)
				lines = append(lines,
					idt+"{",
					idt+"\t"+retName+" __ret = ("+retName+")0;",
					idt+"\t__ret.v = "+expr(&s.Exprs[0])+";",
					idt+"\treturn __ret;",
					idt+"}",
				)
			default:
				lines = append(lines, idt+"return "+expr(&s.Exprs[0])+";")
			}
		case shaderir.Discard:
			// 'discard' is invoked only in the fragment shader entry point.
			lines = append(lines, idt+"discard;", idt+"return float4(0.0, 0.0, 0.0, 0.0);")
		default:
			lines = append(lines, fmt.Sprintf("%s?(unexpected stmt: %d)", idt, s.Type))
		}
	}

	return lines
}
