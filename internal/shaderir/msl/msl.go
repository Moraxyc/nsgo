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

// Modified by the MyGo contributors: fragment libraries (library, and
// Fragment in fragment.go).

package msl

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
	vertexOut = "varyings"
)

type compileContext struct {
	structNames        map[string]string
	structTypes        []shaderir.Type
	assignedAttributes []bool

	// vertexFuncIndices is the set of the indices of the functions reachable from the vertex entry point.
	// Metal allows [[front_facing]] only in fragment functions, so these functions do not take front_facing.
	vertexFuncIndices map[int]struct{}

	// library is set for a fragment library (Fragment), whose functions take no front_facing:
	// MyGo's renderers draw only front faces.
	library bool

	// loops are the loops being written.
	loops loops
}

func (c *compileContext) isVertexFunc(index int) bool {
	if c.library {
		return true
	}
	_, ok := c.vertexFuncIndices[index]
	return ok
}

func (c *compileContext) registerStructs(p *shaderir.Program, t *shaderir.Type) {
	switch t.Main {
	case shaderir.Array, shaderir.PtrFunction, shaderir.PtrPrivate:
		c.registerStructs(p, &t.Sub[0])
	case shaderir.Struct:
		c.structName(p, t)
	}
}

func writeInt(sb *strings.Builder, v int) {
	var buf [20]byte
	sb.Write(strconv.AppendInt(buf[:0], int64(v), 10))
}

func writeUint(sb *strings.Builder, v uint64) {
	var buf [20]byte
	sb.Write(strconv.AppendUint(buf[:0], v, 10))
}

func writeNumberLiteral(sb *strings.Builder, v shaderir.Const, unsigned bool) {
	switch v.Kind() {
	case shaderir.ConstBool:
		if v.Bool() {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case shaderir.ConstInt:
		x, _ := v.Int64()
		var buf [24]byte
		if unsigned {
			sb.Write(strconv.AppendUint(buf[:0], uint64(uint32(x)), 10))
			sb.WriteByte('u')
		} else {
			sb.Write(strconv.AppendInt(buf[:0], x, 10))
		}
	case shaderir.ConstFloat:
		x := v.Float64()
		var buf [32]byte
		if i := math.Floor(x); i == x && math.Abs(x) < 1<<63 {
			sb.Write(strconv.AppendInt(buf[:0], int64(i), 10))
			sb.WriteString(".0")
		} else {
			sb.Write(strconv.AppendFloat(buf[:0], x, 'e', 10, 64))
		}
	default:
		fmt.Fprintf(sb, "?(unexpected literal: %s)", v)
	}
}

func (c *compileContext) structName(p *shaderir.Program, t *shaderir.Type) string {
	if t.Main != shaderir.Struct {
		panic("msl: the given type at structName must be a struct")
	}
	s := t.String()
	if n, ok := c.structNames[s]; ok {
		return n
	}
	for i := range t.Sub {
		c.registerStructs(p, &t.Sub[i])
	}
	n := "S" + strconv.Itoa(len(c.structNames))
	c.structNames[s] = n
	c.structTypes = append(c.structTypes, *t)
	return n
}

func Prelude() string {
	return `#include <metal_stdlib>

using namespace metal;

constexpr sampler __texelSampler(coord::pixel, filter::nearest, address::clamp_to_zero);

template<typename T, typename U>
T mod(T x, U y) {
	return x - y * floor(x/y);
}

// Metal defines sign only for floating-point types. These overloads cover int and ivecN arguments.
int sign(int x) {
	return int(x > 0) - int(x < 0);
}

int2 sign(int2 x) {
	return int2(x > 0) - int2(x < 0);
}

int3 sign(int3 x) {
	return int3(x > 0) - int3(x < 0);
}

int4 sign(int4 x) {
	return int4(x > 0) - int4(x < 0);
}

// WGSL's bitcasts (package shader/wgsl), by width.
int as_type_int(float x) { return as_type<int>(x); }
int2 as_type_int(float2 x) { return as_type<int2>(x); }
int3 as_type_int(float3 x) { return as_type<int3>(x); }
int4 as_type_int(float4 x) { return as_type<int4>(x); }
uint as_type_uint(float x) { return as_type<uint>(x); }
uint2 as_type_uint(float2 x) { return as_type<uint2>(x); }
uint3 as_type_uint(float3 x) { return as_type<uint3>(x); }
uint4 as_type_uint(float4 x) { return as_type<uint4>(x); }
float as_type_float(int x) { return as_type<float>(x); }
float2 as_type_float(int2 x) { return as_type<float2>(x); }
float3 as_type_float(int3 x) { return as_type<float3>(x); }
float4 as_type_float(int4 x) { return as_type<float4>(x); }
float as_type_float(uint x) { return as_type<float>(x); }
float2 as_type_float(uint2 x) { return as_type<float2>(x); }
float3 as_type_float(uint3 x) { return as_type<float3>(x); }
float4 as_type_float(uint4 x) { return as_type<float4>(x); }`
}

const (
	VertexName   = "Vertex"
	FragmentName = "Fragment"
)

func Compile(p *shaderir.Program) (shader string) {
	c := &compileContext{
		structNames:        map[string]string{},
		assignedAttributes: p.AssignedAttributes(),
		vertexFuncIndices:  map[int]struct{}{},
	}
	if p.VertexFunc.Block != nil {
		for _, f := range p.ReachableFuncsFromBlock(p.VertexFunc.Block) {
			c.vertexFuncIndices[f.Index] = struct{}{}
		}
	}

	hasVertex := p.VertexFunc.Block != nil && len(p.VertexFunc.Block.Stmts) > 0
	hasFragment := p.FragmentFunc.Block != nil && len(p.FragmentFunc.Block.Stmts) > 0

	var body strings.Builder
	body.Grow(1024)

	if len(p.Uniforms) > 0 {
		body.WriteString("\nstruct Uniforms {\n")
		for i, u := range p.Uniforms {
			body.WriteByte('\t')
			c.writeVarDeclPrefix(&body, p, &u, false)
			body.WriteString(" U")
			writeInt(&body, i)
			body.WriteString(";\n")
		}
		body.WriteString("};\n")
	}

	if len(p.Privates) > 0 {
		body.WriteString("\nstruct Privates {\n")
		for i, pv := range p.Privates {
			body.WriteByte('\t')
			c.writeVarDeclPrefix(&body, p, &pv, false)
			body.WriteString(" P")
			writeInt(&body, i)
			body.WriteString(";\n")
		}
		body.WriteString("};\n")
	}

	// The entry functions refer to Attributes and Varyings even when these have no members.
	if len(p.Attributes) > 0 || hasVertex {
		body.WriteString("\nstruct Attributes {\n")
		for i, a := range p.Attributes {
			body.WriteByte('\t')
			c.writeVarDeclPrefix(&body, p, &a, false)
			body.WriteString(" M")
			writeInt(&body, i)
			body.WriteString(";\n")
		}
		body.WriteString("};\n")
	}

	if len(p.Varyings) > 0 || hasVertex || hasFragment {
		body.WriteString("\nstruct Varyings {\n")
		body.WriteString("\tfloat4 Position [[position]];\n")
		for i, v := range p.Varyings {
			body.WriteByte('\t')
			c.writeVarDeclPrefix(&body, p, &v, false)
			body.WriteString(" M")
			writeInt(&body, i)
			body.WriteString(";\n")
		}
		body.WriteString("};\n")
	}

	if len(p.Funcs) > 0 {
		body.WriteByte('\n')
		for i := range p.Funcs {
			c.writeFunction(&body, p, &p.Funcs[i], true)
		}
		for i := range p.Funcs {
			body.WriteByte('\n')
			c.writeFunction(&body, p, &p.Funcs[i], false)
		}
	}

	if hasVertex {
		body.WriteString("\nvertex Varyings ")
		body.WriteString(VertexName)
		body.WriteString("(\n\tuint vid [[vertex_id]],\n\tconst device Attributes* attributes [[buffer(0)]]")
		if len(p.Uniforms) > 0 {
			body.WriteString(",\n\tconstant Uniforms& uniforms [[buffer(1)]]")
		}
		for i := 0; i < p.TextureCount; i++ {
			body.WriteString(",\n\ttexture2d<float> T")
			writeInt(&body, i)
			body.WriteString(" [[texture(")
			writeInt(&body, i)
			body.WriteString(")]]")
		}
		body.WriteString(") {\n\tVaryings ")
		body.WriteString(vertexOut)
		body.WriteString(" = {};\n")
		if len(p.Privates) > 0 {
			body.WriteString("\tPrivates privates = {};\n")
		}
		for i, a := range p.Attributes {
			if !c.assignedAttributes[i] {
				continue
			}
			body.WriteByte('\t')
			c.writeVarDeclPrefix(&body, p, &a, false)
			body.WriteString(" a")
			writeInt(&body, i)
			body.WriteString(" = attributes[vid].M")
			writeInt(&body, i)
			body.WriteString(";\n")
		}
		c.writeBlock(&body, p, p.VertexFunc.Block, p.VertexFunc.Block, 0)
		const lastRet = "\treturn " + vertexOut + ";\n"
		if !strings.HasSuffix(body.String(), lastRet) {
			body.WriteString(lastRet)
		}
		body.WriteString("}\n")
	}

	if hasFragment {
		body.WriteString("\nfragment float4 ")
		body.WriteString(FragmentName)
		body.WriteString("(\n\tVaryings varyings [[stage_in]]")
		if len(p.Uniforms) > 0 {
			body.WriteString(",\n\tconstant Uniforms& uniforms [[buffer(0)]]")
		}
		for i := range p.TextureCount {
			body.WriteString(",\n\ttexture2d<float> T")
			writeInt(&body, i)
			body.WriteString(" [[texture(")
			writeInt(&body, i)
			body.WriteString(")]]")
		}
		body.WriteString(",\n\tbool front_facing [[front_facing]]) {\n")
		if len(p.Privates) > 0 {
			body.WriteString("\tPrivates privates = {};\n")
		}
		c.writeBlock(&body, p, p.FragmentFunc.Block, p.FragmentFunc.Block, 0)
		body.WriteString("}\n")
	}

	prelude := Prelude()
	var out strings.Builder
	out.Grow(len(prelude) + body.Len() + 256)
	out.WriteString(prelude)
	out.WriteString("\n\n")
	if len(c.structTypes) > 0 {
		c.writeStructDecls(&out, p)
	}
	out.WriteString(body.String())

	ls := collapseBlankLines(out.String())
	return strings.TrimSpace(ls) + "\n"
}

// discardLines returns the statements that discard the fragment in a function that returns right after. The discard is repeated behind a volatile flag for the reason finishDiscard gives.
func discardLines(indent string) []string {
	return []string{indent + "{", indent + "\tvolatile bool __discarded = true;", indent + "\tdiscard_fragment();", indent + "\tif (__discarded) {", indent + "\t\tdiscard_fragment();", indent + "\t}", indent + "}"}
}

func (c *compileContext) typ(p *shaderir.Program, t *shaderir.Type) string {
	switch t.Main {
	case shaderir.None:
		return "void"
	case shaderir.Array:
		return fmt.Sprintf("array<%s, %d>", c.typ(p, &t.Sub[0]), t.Length)
	case shaderir.Struct:
		return c.structName(p, t)
	default:
		return typeString(t, false)
	}
}

func (c *compileContext) varDecl(p *shaderir.Program, t *shaderir.Type, varname string, ref bool) string {
	switch t.Main {
	case shaderir.None:
		return "?(none)"
	case shaderir.Array, shaderir.Struct:
		s := c.typ(p, t)
		if ref {
			s += "&"
		}
		return fmt.Sprintf("%s %s", s, varname)
	default:
		t := typeString(t, ref)
		return fmt.Sprintf("%s %s", t, varname)
	}
}

func (c *compileContext) varInit(p *shaderir.Program, t *shaderir.Type) string {
	switch t.Main {
	case shaderir.None:
		return "?(none)"
	case shaderir.Array:
		return "{}"
	case shaderir.Struct:
		return "{}"
	case shaderir.Bool:
		return "false"
	case shaderir.Int:
		return "0"
	case shaderir.Uint:
		return "0u"
	case shaderir.Float, shaderir.Vec2, shaderir.Vec3, shaderir.Vec4,
		shaderir.IVec2, shaderir.IVec3, shaderir.IVec4,
		shaderir.UVec2, shaderir.UVec3, shaderir.UVec4,
		shaderir.Mat2, shaderir.Mat3, shaderir.Mat4,
		shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3x2, shaderir.Mat3x4, shaderir.Mat4x2, shaderir.Mat4x3:
		return fmt.Sprintf("%s(0)", basicTypeString(t.Main))
	default:
		t := c.typ(p, t)
		panic(fmt.Sprintf("msl: unexpected type: %s", t))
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

func attributeName(idx int) string {
	return "attributes[vid].M" + strconv.Itoa(idx)
}

// attributeCopyName returns the name of the local variable that holds a copy of an assigned attribute.
// An attribute itself is read-only as it is accessed through a const pointer.
func attributeCopyName(idx int) string {
	return "a" + strconv.Itoa(idx)
}

func (c *compileContext) localVariableName(p *shaderir.Program, topBlock *shaderir.Block, idx int) string {
	switch topBlock {
	case p.VertexFunc.Block:
		na := len(p.Attributes)
		nv := len(p.Varyings)
		switch {
		case idx < na:
			if c.assignedAttributes[idx] {
				return attributeCopyName(idx)
			}
			return attributeName(idx)
		case idx == na:
			return vertexOut + ".Position"
		case idx < na+nv+1:
			return vertexOut + ".M" + strconv.Itoa(idx-na-1)
		default:
			return "l" + strconv.Itoa(idx-(na+nv+1))
		}
	case p.FragmentFunc.Block:
		nv := len(p.Varyings)
		switch {
		case idx == 0:
			return vertexOut + ".Position"
		case idx < nv+1:
			return vertexOut + ".M" + strconv.Itoa(idx-1)
		default:
			return "l" + strconv.Itoa(idx-(nv+1))
		}
	default:
		return "l" + strconv.Itoa(idx)
	}
}

func (c *compileContext) writeBlock(sb *strings.Builder, p *shaderir.Program, topBlock, block *shaderir.Block, level int) {
	if block == nil {
		return
	}

	idt := indentTabs(level + 1)

	for i, t := range block.LocalVars {
		if t.Main != shaderir.None {
			c.writeInitVariable(sb, p, topBlock, block, block.LocalVarIndexOffset+i, true, idt)
		}
	}

	var writeExpr func(e *shaderir.Expr)
	writeExpr = func(e *shaderir.Expr) {
		switch e.Type {
		case shaderir.NumberExpr:
			writeNumberLiteral(sb, e.Const, e.Unsigned)
		case shaderir.UniformVariable:
			sb.WriteString("uniforms.U")
			writeInt(sb, e.Index)
		case shaderir.PrivateVariable:
			sb.WriteString("privates.P")
			writeInt(sb, e.Index)
		case shaderir.TextureVariable:
			sb.WriteByte('T')
			writeInt(sb, e.Index)
		case shaderir.LocalVariable:
			c.writeLocalVariableName(sb, p, topBlock, e.Index)
		case shaderir.StructMember:
			sb.WriteByte('M')
			writeInt(sb, e.Index)
		case shaderir.BuiltinFuncExpr:
			sb.WriteString(builtinFuncString(e.BuiltinFunc))
		case shaderir.SwizzlingExpr:
			if !shaderir.IsValidSwizzling(e.Swizzling) {
				fmt.Fprintf(sb, "?(unexpected swizzling: %s)", e.Swizzling)
				return
			}
			sb.WriteString(e.Swizzling)
		case shaderir.FunctionExpr:
			sb.WriteByte('F')
			writeInt(sb, e.Index)
		case shaderir.Unary:
			switch e.Op {
			case shaderir.Add, shaderir.Sub, shaderir.NotOp, shaderir.ComplementOp:
				sb.WriteString(opString(e.Op))
			default:
				fmt.Fprintf(sb, "?(unexpected op: %d)", e.Op)
			}
			sb.WriteByte('(')
			writeExpr(&e.Exprs[0])
			sb.WriteByte(')')
		case shaderir.Binary:
			switch e.Op {
			case shaderir.VectorEqualOp:
				sb.WriteString("all((")
				writeExpr(&e.Exprs[0])
				sb.WriteString(") == (")
				writeExpr(&e.Exprs[1])
				sb.WriteString("))")
			case shaderir.VectorNotEqualOp:
				sb.WriteString("!all((")
				writeExpr(&e.Exprs[0])
				sb.WriteString(") == (")
				writeExpr(&e.Exprs[1])
				sb.WriteString("))")
			case shaderir.AndNot:
				sb.WriteByte('(')
				writeExpr(&e.Exprs[0])
				sb.WriteString(") & ~(")
				writeExpr(&e.Exprs[1])
				sb.WriteByte(')')
			default:
				sb.WriteByte('(')
				writeExpr(&e.Exprs[0])
				sb.WriteString(") ")
				sb.WriteString(opString(e.Op))
				sb.WriteString(" (")
				writeExpr(&e.Exprs[1])
				sb.WriteByte(')')
			}
		case shaderir.Selection:
			sb.WriteByte('(')
			writeExpr(&e.Exprs[0])
			sb.WriteString(") ? (")
			writeExpr(&e.Exprs[1])
			sb.WriteString(") : (")
			writeExpr(&e.Exprs[2])
			sb.WriteByte(')')
		case shaderir.Call:
			callee := &e.Exprs[0]
			if callee.Type == shaderir.BuiltinFuncExpr {
				switch callee.BuiltinFunc {
				case shaderir.TexelAt:
					writeExpr(&e.Exprs[1])
					sb.WriteString(".sample(__texelSampler, floor(")
					for i := 2; i < len(e.Exprs); i++ {
						if i > 2 {
							sb.WriteString(", ")
						}
						writeExpr(&e.Exprs[i])
					}
					sb.WriteString("))")
					return
				case shaderir.Min, shaderir.Max:
					cname := builtinFuncString(callee.BuiltinFunc)
					nArgs := len(e.Exprs) - 1
					for range nArgs - 1 {
						sb.WriteString(cname)
						sb.WriteByte('(')
					}
					writeExpr(&e.Exprs[1])
					for i := 2; i < len(e.Exprs); i++ {
						sb.WriteString(", ")
						writeExpr(&e.Exprs[i])
						sb.WriteByte(')')
					}
					return
				case shaderir.FrontFacing:
					if c.library {
						sb.WriteString("(true)")
					} else {
						sb.WriteString("(front_facing)")
					}
					return
				}
			}
			writeExpr(callee)
			sb.WriteByte('(')
			needComma := false
			if callee.Type != shaderir.BuiltinFuncExpr {
				if len(p.Uniforms) > 0 {
					sb.WriteString("uniforms")
					needComma = true
				}
				for i := range p.TextureCount {
					if needComma {
						sb.WriteString(", ")
					}
					sb.WriteByte('T')
					writeInt(sb, i)
					needComma = true
				}
				if !c.isVertexFunc(callee.Index) {
					if needComma {
						sb.WriteString(", ")
					}
					sb.WriteString("front_facing")
					needComma = true
				}
				if len(p.Privates) > 0 {
					if needComma {
						sb.WriteString(", ")
					}
					sb.WriteString("privates")
					needComma = true
				}
			}
			for i := 1; i < len(e.Exprs); i++ {
				if needComma {
					sb.WriteString(", ")
				}
				writeExpr(&e.Exprs[i])
				needComma = true
			}
			sb.WriteByte(')')
		case shaderir.FieldSelector:
			sb.WriteByte('(')
			writeExpr(&e.Exprs[0])
			sb.WriteString(").")
			writeExpr(&e.Exprs[1])
		case shaderir.Index:
			sb.WriteByte('(')
			writeExpr(&e.Exprs[0])
			sb.WriteString(")[")
			writeExpr(&e.Exprs[1])
			sb.WriteByte(']')
		default:
			fmt.Fprintf(sb, "?(unexpected expr: %d)", e.Type)
		}
	}

	for i := range block.Stmts {
		s := &block.Stmts[i]
		switch s.Type {
		case shaderir.ExprStmt:
			sb.WriteString(idt)
			writeExpr(&s.Exprs[0])
			sb.WriteString(";\n")
		case shaderir.BlockStmt:
			sb.WriteString(idt)
			sb.WriteString("{\n")
			c.writeBlock(sb, p, topBlock, s.Blocks[0], level+1)
			sb.WriteString(idt)
			sb.WriteString("}\n")
		case shaderir.Assign:
			sb.WriteString(idt)
			writeExpr(&s.Exprs[0])
			sb.WriteString(" = ")
			writeExpr(&s.Exprs[1])
			sb.WriteString(";\n")
		case shaderir.Init:
			init := true
			if topBlock == p.VertexFunc.Block {
				na := len(p.Attributes)
				nv := len(p.Varyings)
				if s.InitIndex < na+nv+1 {
					init = false
				}
			}
			if init {
				c.writeInitVariable(sb, p, topBlock, block, s.InitIndex, false, idt)
			}
		case shaderir.If:
			sb.WriteString(idt)
			sb.WriteString("if (")
			writeExpr(&s.Exprs[0])
			sb.WriteString(") {\n")
			c.writeBlock(sb, p, topBlock, s.Blocks[0], level+1)
			if len(s.Blocks) > 1 {
				sb.WriteString(idt)
				sb.WriteString("} else {\n")
				c.writeBlock(sb, p, topBlock, s.Blocks[1], level+1)
			}
			sb.WriteString(idt)
			sb.WriteString("}\n")
		case shaderir.For:
			if s.IsForeverLoop() {
				sb.WriteString(idt)
				sb.WriteString("for (;;) {\n")
				c.writeLoopBody(sb, p, topBlock, s.Blocks[0], level, idt)
				sb.WriteString(idt)
				sb.WriteString("}\n")
				break
			}
			t := s.ForVarType
			sb.WriteString(idt)
			sb.WriteString("for (")
			sb.WriteString(typeString(&t, false))
			sb.WriteByte(' ')
			c.writeLocalVariableName(sb, p, topBlock, s.ForVarIndex)
			sb.WriteString(" = ")
			if len(s.Exprs) == 2 {
				writeExpr(&s.Exprs[0])
			} else {
				writeNumberLiteral(sb, s.ForInit, false)
			}
			sb.WriteString("; ")
			c.writeLocalVariableName(sb, p, topBlock, s.ForVarIndex)
			sb.WriteByte(' ')
			switch s.ForOp {
			case shaderir.LessThanOp, shaderir.LessThanEqualOp, shaderir.GreaterThanOp, shaderir.GreaterThanEqualOp, shaderir.EqualOp, shaderir.NotEqualOp:
				sb.WriteString(opString(s.ForOp))
			default:
				fmt.Fprintf(sb, "?(unexpected op: %d)", s.ForOp)
			}
			sb.WriteByte(' ')
			if len(s.Exprs) == 2 {
				writeExpr(&s.Exprs[1])
			} else {
				writeNumberLiteral(sb, s.ForEnd, false)
			}
			sb.WriteString("; ")
			switch val := s.ForDelta.Float64(); val {
			case 0:
				fmt.Fprintf(sb, "?(unexpected delta: %v)", s.ForDelta)
			case 1:
				c.writeLocalVariableName(sb, p, topBlock, s.ForVarIndex)
				sb.WriteString("++")
			case -1:
				c.writeLocalVariableName(sb, p, topBlock, s.ForVarIndex)
				sb.WriteString("--")
			default:
				d := s.ForDelta
				c.writeLocalVariableName(sb, p, topBlock, s.ForVarIndex)
				if val > 0 {
					sb.WriteString(" += ")
				} else {
					d = d.Neg()
					sb.WriteString(" -= ")
				}
				writeNumberLiteral(sb, d, s.ForVarType.Scalar() == shaderir.Uint)
			}
			sb.WriteString(") {\n")
			c.writeLoopBody(sb, p, topBlock, s.Blocks[0], level, idt)
			sb.WriteString(idt)
			sb.WriteString("}\n")
		case shaderir.Continue:
			for _, ln := range c.loops.continueLines(idt) {
				sb.WriteString(ln)
				sb.WriteByte('\n')
			}
		case shaderir.Break:
			for _, ln := range c.loops.breakLines(idt) {
				sb.WriteString(ln)
				sb.WriteByte('\n')
			}
		case shaderir.Return:
			sb.WriteString(idt)
			switch {
			case topBlock == p.VertexFunc.Block:
				sb.WriteString("return ")
				sb.WriteString(vertexOut)
				sb.WriteString(";\n")
			case len(s.Exprs) == 0:
				sb.WriteString("return;\n")
			default:
				sb.WriteString("return ")
				writeExpr(&s.Exprs[0])
				sb.WriteString(";\n")
			}
		case shaderir.Discard:
			for _, ln := range discardLines(idt) {
				sb.WriteString(ln)
				sb.WriteByte('\n')
			}
			sb.WriteString(idt)
			sb.WriteString("return float4(0.0);\n")
		default:
			fmt.Fprintf(sb, "%s?(unexpected stmt: %d)\n", idt, s.Type)
		}
	}
}

func (c *compileContext) writeLoopBody(sb *strings.Builder, p *shaderir.Program, topBlock, body *shaderir.Block, level int, idt string) {
	head, tail, deeper := c.loops.enter(body, idt+"\t")
	for _, ln := range head {
		sb.WriteString(ln)
		sb.WriteByte('\n')
	}
	c.writeBlock(sb, p, topBlock, body, level+1+deeper)
	c.loops.leave()
	for _, ln := range tail {
		sb.WriteString(ln)
		sb.WriteByte('\n')
	}
}

func (c *compileContext) writeLocalVariableName(sb *strings.Builder, p *shaderir.Program, topBlock *shaderir.Block, idx int) {
	switch topBlock {
	case p.VertexFunc.Block:
		na := len(p.Attributes)
		nv := len(p.Varyings)
		switch {
		case idx < na:
			if c.assignedAttributes[idx] {
				sb.WriteByte('a')
				writeInt(sb, idx)
			} else {
				sb.WriteString("attributes[vid].M")
				writeInt(sb, idx)
			}
		case idx == na:
			sb.WriteString(vertexOut)
			sb.WriteString(".Position")
		case idx < na+nv+1:
			sb.WriteString(vertexOut)
			sb.WriteString(".M")
			writeInt(sb, idx-na-1)
		default:
			sb.WriteByte('l')
			writeInt(sb, idx-(na+nv+1))
		}
	case p.FragmentFunc.Block:
		nv := len(p.Varyings)
		switch {
		case idx == 0:
			sb.WriteString(vertexOut)
			sb.WriteString(".Position")
		case idx < nv+1:
			sb.WriteString(vertexOut)
			sb.WriteString(".M")
			writeInt(sb, idx-1)
		default:
			sb.WriteByte('l')
			writeInt(sb, idx-(nv+1))
		}
	default:
		sb.WriteByte('l')
		writeInt(sb, idx)
	}
}

func (c *compileContext) writeInitVariable(sb *strings.Builder, p *shaderir.Program, topBlock, block *shaderir.Block, index int, decl bool, idt string) {
	t := p.LocalVariableType(topBlock, block, index)
	sb.WriteString(idt)
	if decl {
		c.writeVarDeclPrefix(sb, p, &t, false)
		sb.WriteByte(' ')
		c.writeLocalVariableName(sb, p, topBlock, index)
	} else {
		c.writeLocalVariableName(sb, p, topBlock, index)
	}
	sb.WriteString(" = ")
	c.writeVarInit(sb, p, &t)
	sb.WriteString(";\n")
}

func (c *compileContext) writeVarDeclPrefix(sb *strings.Builder, p *shaderir.Program, t *shaderir.Type, ref bool) {
	switch t.Main {
	case shaderir.None:
		sb.WriteString("?(none)")
	case shaderir.Array, shaderir.Struct:
		c.writeTyp(sb, p, t)
		if ref {
			sb.WriteByte('&')
		}
	default:
		sb.WriteString(typeString(t, ref))
	}
}

func (c *compileContext) writeTyp(sb *strings.Builder, p *shaderir.Program, t *shaderir.Type) {
	switch t.Main {
	case shaderir.None:
		sb.WriteString("void")
	case shaderir.Array:
		sb.WriteString("array<")
		c.writeTyp(sb, p, &t.Sub[0])
		sb.WriteString(", ")
		writeInt(sb, t.Length)
		sb.WriteByte('>')
	case shaderir.Struct:
		sb.WriteString(c.structName(p, t))
	default:
		sb.WriteString(typeString(t, false))
	}
}

func (c *compileContext) writeVarInit(sb *strings.Builder, p *shaderir.Program, t *shaderir.Type) {
	switch t.Main {
	case shaderir.None:
		sb.WriteString("?(none)")
	case shaderir.Array, shaderir.Struct:
		sb.WriteString("{}")
	case shaderir.Bool:
		sb.WriteString("false")
	case shaderir.Int:
		sb.WriteByte('0')
	case shaderir.Uint:
		sb.WriteString("0u")
	case shaderir.Float, shaderir.Vec2, shaderir.Vec3, shaderir.Vec4,
		shaderir.IVec2, shaderir.IVec3, shaderir.IVec4,
		shaderir.UVec2, shaderir.UVec3, shaderir.UVec4,
		shaderir.Mat2, shaderir.Mat3, shaderir.Mat4,
		shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3x2, shaderir.Mat3x4, shaderir.Mat4x2, shaderir.Mat4x3:
		sb.WriteString(basicTypeString(t.Main))
		sb.WriteString("(0)")
	default:
		panic(fmt.Sprintf("msl: unexpected type: %s", c.typ(p, t)))
	}
}

func (c *compileContext) writeFunction(sb *strings.Builder, p *shaderir.Program, f *shaderir.Func, prototype bool) {
	c.writeTyp(sb, p, &f.Return)
	sb.WriteString(" F")
	writeInt(sb, f.Index)
	sb.WriteByte('(')
	needComma := false
	if len(p.Uniforms) > 0 {
		sb.WriteString("constant Uniforms& uniforms")
		needComma = true
	}
	for i := range p.TextureCount {
		if needComma {
			sb.WriteString(", ")
		}
		sb.WriteString("texture2d<float> T")
		writeInt(sb, i)
		needComma = true
	}
	if !c.isVertexFunc(f.Index) {
		if needComma {
			sb.WriteString(", ")
		}
		sb.WriteString("bool front_facing")
		needComma = true
	}
	if len(p.Privates) > 0 {
		if needComma {
			sb.WriteString(", ")
		}
		sb.WriteString("thread Privates& privates")
		needComma = true
	}
	var idx int
	for _, t := range f.InParams {
		if needComma {
			sb.WriteString(", ")
		}
		if t.IsPtr() {
			pt := t.Deref()
			sb.WriteString("thread ")
			c.writeVarDeclPrefix(sb, p, &pt, true)
			sb.WriteString(" l")
			writeInt(sb, idx)
		} else {
			c.writeVarDeclPrefix(sb, p, &t, false)
			sb.WriteString(" l")
			writeInt(sb, idx)
		}
		needComma = true
		idx++
	}
	for _, t := range f.OutParams {
		if needComma {
			sb.WriteString(", ")
		}
		sb.WriteString("thread ")
		c.writeVarDeclPrefix(sb, p, &t, true)
		sb.WriteString(" l")
		writeInt(sb, idx)
		needComma = true
		idx++
	}
	if !needComma {
		sb.WriteString("void")
	}
	if prototype {
		sb.WriteString(");\n")
		return
	}
	sb.WriteString(") {\n")
	c.writeBlock(sb, p, f.Block, f.Block, 0)
	sb.WriteString("}\n")
}

func (c *compileContext) writeStructDecls(sb *strings.Builder, p *shaderir.Program) {
	for i, t := range c.structTypes {
		sb.WriteString("struct S")
		writeInt(sb, i)
		sb.WriteString(" {\n")
		for j, st := range t.Sub {
			sb.WriteByte('\t')
			c.writeVarDeclPrefix(sb, p, &st, false)
			sb.WriteString(" M")
			writeInt(sb, j)
			sb.WriteString(";\n")
		}
		sb.WriteString("};\n")
	}
}
