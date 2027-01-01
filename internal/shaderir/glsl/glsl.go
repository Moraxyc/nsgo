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

package glsl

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

type GLSLVersion int

const (
	GLSLVersionDefault GLSLVersion = iota
	GLSLVersionES300
	GLSLVersion430
	GLSLVersionES310
)

// utilFunctions contains GLSL utility functions for old GLSL versions.
const utilFunctions = `int modInt(int x, int y) {
	return x - y*(x/y);
}

ivec2 modInt(ivec2 x, int y) {
	return x - y*(x/y);
}

ivec3 modInt(ivec3 x, int y) {
	return x - y*(x/y);
}

ivec4 modInt(ivec4 x, int y) {
	return x - y*(x/y);
}

ivec2 modInt(ivec2 x, ivec2 y) {
	return x - y*(x/y);
}

ivec3 modInt(ivec3 x, ivec3 y) {
	return x - y*(x/y);
}

ivec4 modInt(ivec4 x, ivec4 y) {
	return x - y*(x/y);
}`

func VertexPrelude(version GLSLVersion) string {
	switch version {
	case GLSLVersionDefault:
		return `#version 150` + "\n\n" + utilFunctions
	case GLSLVersionES300:
		return `#version 300 es`
	}
	return ""
}

func FragmentPrelude(version GLSLVersion) string {
	var prefix string
	switch version {
	case GLSLVersionDefault:
		prefix = `#version 150` + "\n\n"
	case GLSLVersionES300:
		prefix = `#version 300 es` + "\n\n"
	}
	prelude := prefix + `#if defined(GL_ES)
precision highp float;
precision highp int;
#else
#define lowp
#define mediump
#define highp
#endif

out vec4 fragColor;`
	if version == GLSLVersionDefault {
		prelude += "\n\n" + utilFunctions
	}
	return prelude
}

type compileContext struct {
	version                      GLSLVersion
	projectionMatrixUniformIndex int
	structNames                  map[string]string
	structTypes                  []shaderir.Type
	assignedAttributes           []bool

	// library is set for a fragment library (Fragment), drawn only with front faces, and
	// flipY is the renderer's expression telling that its window y counts up, which
	// negates dFdy, or "".
	library bool
	flipY   string
	// flipRows is the ivec4 uniform telling, for each texture, the height
	// of an image whose rows go up, which texel reads flip, or 0 (MyGo's).
	flipRows string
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
		panic("glsl: the given type at structName must be a struct")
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

func (c *compileContext) writeVarDecl(sb *strings.Builder, p *shaderir.Program, t *shaderir.Type, writeName func()) {
	switch t.Main {
	case shaderir.None:
		sb.WriteString("?(none)")
	case shaderir.Struct:
		sb.WriteString(c.structName(p, t))
		sb.WriteByte(' ')
		writeName()
	default:
		t0, t1 := c.typ(p, t)
		sb.WriteString(t0)
		sb.WriteByte(' ')
		writeName()
		sb.WriteString(t1)
	}
}

func (c *compileContext) writeVarInit(sb *strings.Builder, p *shaderir.Program, t *shaderir.Type) {
	switch t.Main {
	case shaderir.None:
		sb.WriteString("?(none)")
	case shaderir.Array:
		t0, t1 := c.typ(p, t)
		sb.WriteString(t0)
		sb.WriteString(t1)
		sb.WriteByte('(')
		for i := range t.Length {
			if i > 0 {
				sb.WriteString(", ")
			}
			c.writeVarInit(sb, p, &t.Sub[0])
		}
		sb.WriteByte(')')
	case shaderir.Struct:
		sb.WriteString(c.structName(p, t))
		sb.WriteByte('(')
		for i := range t.Sub {
			if i > 0 {
				sb.WriteString(", ")
			}
			c.writeVarInit(sb, p, &t.Sub[i])
		}
		sb.WriteByte(')')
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
		t0, t1 := c.typ(p, t)
		panic(fmt.Sprintf("glsl: unexpected type: %s%s", t0, t1))
	}
}

func (c *compileContext) writeStructDecls(sb *strings.Builder, p *shaderir.Program) {
	for i, t := range c.structTypes {
		sb.WriteString("struct S")
		writeInt(sb, i)
		sb.WriteString(" {\n")
		for j, st := range t.Sub {
			sb.WriteByte('\t')
			c.writeVarDecl(sb, p, &st, func() {
				sb.WriteByte('M')
				writeInt(sb, j)
			})
			sb.WriteString(";\n")
		}
		sb.WriteString("};\n")
	}
}

func (c *compileContext) writeFunction(sb *strings.Builder, p *shaderir.Program, f *shaderir.Func, prototype bool) {
	t0, t1 := c.typ(p, &f.Return)
	sb.WriteString(t0)
	sb.WriteString(t1)
	sb.WriteString(" F")
	writeInt(sb, f.Index)
	sb.WriteByte('(')
	var idx int
	needComma := false
	for _, t := range f.InParams {
		if needComma {
			sb.WriteString(", ")
		}
		cur := idx
		if t.IsPtr() {
			pt := t.Deref()
			sb.WriteString("inout ")
			c.writeVarDecl(sb, p, &pt, func() {
				sb.WriteByte('l')
				writeInt(sb, cur)
			})
		} else {
			sb.WriteString("in ")
			c.writeVarDecl(sb, p, &t, func() {
				sb.WriteByte('l')
				writeInt(sb, cur)
			})
		}
		needComma = true
		idx++
	}
	for _, t := range f.OutParams {
		if needComma {
			sb.WriteString(", ")
		}
		cur := idx
		sb.WriteString("out ")
		c.writeVarDecl(sb, p, &t, func() {
			sb.WriteByte('l')
			writeInt(sb, cur)
		})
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

func (c *compileContext) writeWindowYFlipped(sb *strings.Builder) {
	sb.WriteString("(U")
	writeInt(sb, c.projectionMatrixUniformIndex)
	sb.WriteString("[1][1] < 0.0)")
}

func (c *compileContext) writeFragCoord(sb *strings.Builder) {
	if c.projectionMatrixUniformIndex < 0 {
		sb.WriteString("gl_FragCoord")
		return
	}
	sb.WriteString("vec4(gl_FragCoord.x, ")
	c.writeWindowYFlipped(sb)
	sb.WriteString(" ? floor(0.5 + 2.0 / abs(U")
	writeInt(sb, c.projectionMatrixUniformIndex)
	sb.WriteString("[1][1])) - gl_FragCoord.y : gl_FragCoord.y, gl_FragCoord.zw)")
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
			} else {
				sb.WriteByte('A')
			}
			writeInt(sb, idx)
		case idx == na:
			sb.WriteString("gl_Position")
		case idx < na+nv+1:
			sb.WriteByte('V')
			writeInt(sb, idx-na-1)
		default:
			sb.WriteByte('l')
			writeInt(sb, idx-(na+nv+1))
		}
	case p.FragmentFunc.Block:
		nv := len(p.Varyings)
		switch {
		case idx == 0:
			c.writeFragCoord(sb)
		case idx < nv+1:
			sb.WriteByte('V')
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
	switch t.Main {
	case shaderir.Array:
		if decl {
			sb.WriteString(idt)
			c.writeVarDecl(sb, p, &t, func() {
				c.writeLocalVariableName(sb, p, topBlock, index)
			})
			sb.WriteString(";\n")
		}
		for i := range t.Length {
			sb.WriteString(idt)
			c.writeLocalVariableName(sb, p, topBlock, index)
			sb.WriteByte('[')
			writeInt(sb, i)
			sb.WriteString("] = ")
			c.writeVarInit(sb, p, &t.Sub[0])
			sb.WriteString(";\n")
		}
	case shaderir.None:
	default:
		sb.WriteString(idt)
		if decl {
			c.writeVarDecl(sb, p, &t, func() {
				c.writeLocalVariableName(sb, p, topBlock, index)
			})
		} else {
			c.writeLocalVariableName(sb, p, topBlock, index)
		}
		sb.WriteString(" = ")
		c.writeVarInit(sb, p, &t)
		sb.WriteString(";\n")
	}
}

// Compile compiles p into GLSL vertex and fragment shaders.
//
// projectionMatrixUniformIndex is the index of the projection matrix uniform variable, or -1 for no adjustment.
// While the projection matrix's Y scale is negative, the fragment shader's position, Y derivatives, and facing
// are adjusted as if the window coordinates started at the top.
func Compile(p *shaderir.Program, version GLSLVersion, projectionMatrixUniformIndex int) (vertexShader, fragmentShader string) {
	p = adjustProgram(p)

	c := &compileContext{
		version:                      version,
		projectionMatrixUniformIndex: projectionMatrixUniformIndex,
		structNames:                  map[string]string{},
		assignedAttributes:           p.AssignedAttributes(),
	}

	var vsBody strings.Builder
	vsBody.Grow(512)
	{
		if len(p.Uniforms) > 0 || len(p.Privates) > 0 || p.TextureCount > 0 || len(p.Attributes) > 0 || len(p.Varyings) > 0 {
			vsBody.WriteByte('\n')
			for i, t := range p.Uniforms {
				vsBody.WriteString("uniform ")
				c.writeVarDecl(&vsBody, p, &t, func() { vsBody.WriteByte('U'); writeInt(&vsBody, i) })
				vsBody.WriteString(";\n")
			}
			for i, t := range p.Privates {
				c.writeVarDecl(&vsBody, p, &t, func() { vsBody.WriteByte('P'); writeInt(&vsBody, i) })
				vsBody.WriteString(";\n")
			}
			for i := 0; i < p.TextureCount; i++ {
				vsBody.WriteString("uniform sampler2D T")
				writeInt(&vsBody, i)
				vsBody.WriteString(";\n")
			}
			for i, t := range p.Attributes {
				vsBody.WriteString("in ")
				c.writeVarDecl(&vsBody, p, &t, func() { vsBody.WriteByte('A'); writeInt(&vsBody, i) })
				vsBody.WriteString(";\n")
			}
			for i, t := range p.Varyings {
				vsBody.WriteString("out ")
				c.writeVarDecl(&vsBody, p, &t, func() { vsBody.WriteByte('V'); writeInt(&vsBody, i) })
				vsBody.WriteString(";\n")
			}
		}

		var funcs []*shaderir.Func
		if p.VertexFunc.Block != nil {
			funcs = p.ReachableFuncsFromBlock(p.VertexFunc.Block)
		} else {
			funcs = make([]*shaderir.Func, 0, len(p.Funcs))
			for i := range p.Funcs {
				funcs = append(funcs, &p.Funcs[i])
			}
		}
		if len(funcs) > 0 {
			vsBody.WriteByte('\n')
			for _, f := range funcs {
				c.writeFunction(&vsBody, p, f, true)
			}
			for _, f := range funcs {
				vsBody.WriteByte('\n')
				c.writeFunction(&vsBody, p, f, false)
			}
		}

		var touchedUniforms []string
		for i, t := range p.Uniforms {
			if t.Main != shaderir.Array || t.Length <= 1 {
				continue
			}
			str := "U" + strconv.Itoa(i) + "[" + strconv.Itoa(t.Length-1) + "]"
			switch t.Sub[0].Main {
			case shaderir.Vec2, shaderir.Vec3, shaderir.Vec4, shaderir.IVec2, shaderir.IVec3, shaderir.IVec4:
				str += ".x"
			case shaderir.Mat2, shaderir.Mat3, shaderir.Mat4,
				shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3x2, shaderir.Mat3x4, shaderir.Mat4x2, shaderir.Mat4x3:
				str += "[0][0]"
			}
			touchedUniforms = append(touchedUniforms, "float("+str+")")
		}

		if p.VertexFunc.Block != nil && len(p.VertexFunc.Block.Stmts) > 0 {
			if len(touchedUniforms) > 0 {
				vsBody.WriteString("\nfloat touchUniforms() {\n\treturn ")
				vsBody.WriteString(strings.Join(touchedUniforms, " + "))
				vsBody.WriteString(";\n}\n")
			}
			vsBody.WriteString("\nvoid main(void) {\n")
			if len(touchedUniforms) > 0 {
				vsBody.WriteString("\ttouchUniforms();\n")
			}
			for i, t := range p.Attributes {
				if !c.assignedAttributes[i] {
					continue
				}
				vsBody.WriteByte('\t')
				c.writeVarDecl(&vsBody, p, &t, func() { vsBody.WriteByte('a'); writeInt(&vsBody, i) })
				vsBody.WriteString(" = A")
				writeInt(&vsBody, i)
				vsBody.WriteString(";\n")
			}
			c.writeBlock(&vsBody, p, p.VertexFunc.Block, p.VertexFunc.Block, 0)
			vsBody.WriteString("}\n")
		}
	}

	var fsBody strings.Builder
	fsBody.Grow(1024)
	{
		if len(p.Uniforms) > 0 || len(p.Privates) > 0 || p.TextureCount > 0 || len(p.Varyings) > 0 {
			fsBody.WriteByte('\n')
			for i, t := range p.Uniforms {
				fsBody.WriteString("uniform ")
				c.writeVarDecl(&fsBody, p, &t, func() { fsBody.WriteByte('U'); writeInt(&fsBody, i) })
				fsBody.WriteString(";\n")
			}
			for i, t := range p.Privates {
				c.writeVarDecl(&fsBody, p, &t, func() { fsBody.WriteByte('P'); writeInt(&fsBody, i) })
				fsBody.WriteString(";\n")
			}
			for i := 0; i < p.TextureCount; i++ {
				fsBody.WriteString("uniform sampler2D T")
				writeInt(&fsBody, i)
				fsBody.WriteString(";\n")
			}
			for i, t := range p.Varyings {
				fsBody.WriteString("in ")
				c.writeVarDecl(&fsBody, p, &t, func() { fsBody.WriteByte('V'); writeInt(&fsBody, i) })
				fsBody.WriteString(";\n")
			}
		}

		var funcs []*shaderir.Func
		if p.VertexFunc.Block != nil {
			funcs = p.ReachableFuncsFromBlock(p.FragmentFunc.Block)
		} else {
			funcs = make([]*shaderir.Func, 0, len(p.Funcs))
			for i := range p.Funcs {
				funcs = append(funcs, &p.Funcs[i])
			}
		}
		if len(funcs) > 0 {
			fsBody.WriteByte('\n')
			for _, f := range funcs {
				c.writeFunction(&fsBody, p, f, true)
			}
			for _, f := range funcs {
				fsBody.WriteByte('\n')
				c.writeFunction(&fsBody, p, f, false)
			}
		}

		if p.FragmentFunc.Block != nil && len(p.FragmentFunc.Block.Stmts) > 0 {
			fsBody.WriteString("\nvoid main(void) {\n")
			c.writeBlock(&fsBody, p, p.FragmentFunc.Block, p.FragmentFunc.Block, 0)
			fsBody.WriteString("}\n")
		}
	}

	var stStr string
	if len(c.structTypes) > 0 {
		var stBuf strings.Builder
		c.writeStructDecls(&stBuf, p)
		stStr = stBuf.String()
	}

	buildShader := func(prelude string, body *strings.Builder) string {
		var out strings.Builder
		out.Grow(len(prelude) + len(stStr) + body.Len() + 8)
		out.WriteString(prelude)
		out.WriteString("\n\n")
		out.WriteString(stStr)
		out.WriteString(body.String())
		s := collapseBlankLines(out.String())
		return strings.TrimSpace(s) + "\n"
	}

	return buildShader(VertexPrelude(version), &vsBody), buildShader(FragmentPrelude(version), &fsBody)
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
		es := make([]string, 0, len(t.Sub))
		for i := range t.Sub {
			es = append(es, c.varInit(p, &t.Sub[i]))
		}
		return fmt.Sprintf("%s(%s)", c.structName(p, t), strings.Join(es, ", "))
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
		t0, t1 := c.typ(p, t)
		panic(fmt.Sprintf("glsl: unexpected type: %s%s", t0, t1))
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

// attributeCopyName returns the name of the local variable that holds a copy of an assigned attribute.
// An attribute itself is read-only in a vertex shader.
func attributeCopyName(idx int) string {
	return "a" + strconv.Itoa(idx)
}

// windowYFlipped returns a GLSL boolean expression that is true when the window coordinates start at the bottom of the destination.
// The projection matrix's Y scale is negative for such a destination, like OpenGL's default framebuffer.
// The expression is valid only when c.projectionMatrixUniformIndex is not negative.
func (c *compileContext) windowYFlipped() string {
	return "(U" + strconv.Itoa(c.projectionMatrixUniformIndex) + "[1][1] < 0.0)"
}

// fragCoord returns a GLSL expression of the fragment position, whose Y counts from the top of the destination.
func (c *compileContext) fragCoord() string {
	if c.projectionMatrixUniformIndex < 0 {
		return "gl_FragCoord"
	}
	// The projection matrix's Y scale is 2/height or -2/height, where height is an integer.
	// Rounding recovers the exact height from the inexact division.
	height := "floor(0.5 + 2.0 / abs(U" + strconv.Itoa(c.projectionMatrixUniformIndex) + "[1][1]))"
	return "vec4(gl_FragCoord.x, " + c.windowYFlipped() + " ? " + height + " - gl_FragCoord.y : gl_FragCoord.y, gl_FragCoord.zw)"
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
			return "A" + strconv.Itoa(idx)
		case idx == na:
			return "gl_Position"
		case idx < na+nv+1:
			return "V" + strconv.Itoa(idx-na-1)
		default:
			return "l" + strconv.Itoa(idx-(na+nv+1))
		}
	case p.FragmentFunc.Block:
		nv := len(p.Varyings)
		switch {
		case idx == 0:
			return c.fragCoord()
		case idx < nv+1:
			return "V" + strconv.Itoa(idx-1)
		default:
			return "l" + strconv.Itoa(idx-(nv+1))
		}
	default:
		return "l" + strconv.Itoa(idx)
	}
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
		init := c.varInit(p, &t.Sub[0])
		for i := range t.Length {
			lines = append(lines, idt+name+"["+strconv.Itoa(i)+"] = "+init+";")
		}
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

func (c *compileContext) writeBlock(sb *strings.Builder, p *shaderir.Program, topBlock, block *shaderir.Block, level int) {
	if block == nil {
		return
	}

	idt := indentTabs(level + 1)
	for i := range block.LocalVars {
		c.writeInitVariable(sb, p, topBlock, block, block.LocalVarIndexOffset+i, true, idt)
	}

	var writeExpr func(e *shaderir.Expr)
	writeExpr = func(e *shaderir.Expr) {
		switch e.Type {
		case shaderir.NumberExpr:
			writeNumberLiteral(sb, e.Const, e.Unsigned)
		case shaderir.UniformVariable:
			sb.WriteByte('U')
			writeInt(sb, e.Index)
		case shaderir.PrivateVariable:
			sb.WriteByte('P')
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
			sb.WriteString(c.builtinFuncString(e.BuiltinFunc))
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
			if e.Op == shaderir.ModOp && c.version == GLSLVersionDefault {
				sb.WriteString("modInt((")
				writeExpr(&e.Exprs[0])
				sb.WriteString("), (")
				writeExpr(&e.Exprs[1])
				sb.WriteString("))")
				return
			}
			if e.Op == shaderir.AndNot {
				sb.WriteByte('(')
				writeExpr(&e.Exprs[0])
				sb.WriteString(") & ~(")
				writeExpr(&e.Exprs[1])
				sb.WriteByte(')')
				return
			}
			sb.WriteByte('(')
			writeExpr(&e.Exprs[0])
			sb.WriteString(") ")
			sb.WriteString(opString(e.Op))
			sb.WriteString(" (")
			writeExpr(&e.Exprs[1])
			sb.WriteByte(')')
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
				if callee.BuiltinFunc == shaderir.TexelAt {
					writeExpr(callee)
					sb.WriteByte('(')
					writeExpr(&e.Exprs[1])
					if c.flipRows != "" && e.Exprs[1].Type == shaderir.TextureVariable {
						sb.WriteString(", flipRows(ivec2(floor(")
						writeExpr(&e.Exprs[2])
						sb.WriteString(")), ")
						sb.WriteString(c.flipRows)
						sb.WriteByte('[')
						writeInt(sb, e.Exprs[1].Index)
						sb.WriteString("]), 0)")
						return
					}
					sb.WriteString(", ivec2(floor(")
					writeExpr(&e.Exprs[2])
					sb.WriteString(")), 0)")
					return
				}
				if callee.BuiltinFunc == shaderir.Min || callee.BuiltinFunc == shaderir.Max {
					cname := c.builtinFuncString(callee.BuiltinFunc)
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
				}
				isDfdy := callee.BuiltinFunc == shaderir.Dfdy || callee.BuiltinFunc == shaderir.DfdyCoarse || callee.BuiltinFunc == shaderir.DfdyFine
				if isDfdy && c.flipY != "" {
					sb.WriteByte('(')
					writeExpr(callee)
					sb.WriteByte('(')
					writeExpr(&e.Exprs[1])
					sb.WriteString(") * ((")
					sb.WriteString(c.flipY)
					sb.WriteString(") ? -1.0 : 1.0))")
					return
				}
				if isDfdy && c.projectionMatrixUniformIndex >= 0 {
					sb.WriteByte('(')
					writeExpr(callee)
					sb.WriteByte('(')
					writeExpr(&e.Exprs[1])
					sb.WriteString(") * (")
					c.writeWindowYFlipped(sb)
					sb.WriteString(" ? -1.0 : 1.0))")
					return
				}
				if callee.BuiltinFunc == shaderir.FrontFacing {
					if c.library {
						sb.WriteString("true")
					} else if c.projectionMatrixUniformIndex >= 0 {
						sb.WriteString("(gl_FrontFacing != ")
						c.writeWindowYFlipped(sb)
						sb.WriteByte(')')
					} else {
						sb.WriteString("gl_FrontFacing")
					}
					return
				}
			}
			writeExpr(callee)
			sb.WriteByte('(')
			for i := 1; i < len(e.Exprs); i++ {
				if i > 1 {
					sb.WriteString(", ")
				}
				writeExpr(&e.Exprs[i])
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
			lhs := &s.Exprs[0]
			rhs := &s.Exprs[1]
			if !exprContainsCall(rhs) {
				if lhs.Type == shaderir.LocalVariable {
					if t := p.LocalVariableType(topBlock, block, lhs.Index).Deref(); t.Main == shaderir.Array && (len(t.Sub) == 0 || t.Sub[0].Main != shaderir.Array) {
						for j := range t.Length {
							sb.WriteString(idt)
							writeExpr(lhs)
							sb.WriteByte('[')
							writeInt(sb, j)
							sb.WriteString("] = ")
							writeExpr(rhs)
							sb.WriteByte('[')
							writeInt(sb, j)
							sb.WriteString("];\n")
						}
						continue
					}
				}
				if lhs.Type == shaderir.PrivateVariable {
					if t := p.Privates[lhs.Index]; t.Main == shaderir.Array && (len(t.Sub) == 0 || t.Sub[0].Main != shaderir.Array) {
						for j := range t.Length {
							sb.WriteString(idt)
							writeExpr(lhs)
							sb.WriteByte('[')
							writeInt(sb, j)
							sb.WriteString("] = ")
							writeExpr(rhs)
							sb.WriteByte('[')
							writeInt(sb, j)
							sb.WriteString("];\n")
						}
						continue
					}
				}
			}
			sb.WriteString(idt)
			writeExpr(lhs)
			sb.WriteString(" = ")
			writeExpr(rhs)
			sb.WriteString(";\n")
		case shaderir.Init:
			c.writeInitVariable(sb, p, topBlock, block, s.InitIndex, false, idt)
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
				c.writeBlock(sb, p, topBlock, s.Blocks[0], level+1)
				sb.WriteString(idt)
				sb.WriteString("}\n")
				break
			}
			t := s.ForVarType
			t0, t1 := typeString(&t)
			sb.WriteString(idt)
			sb.WriteString("for (")
			sb.WriteString(t0)
			sb.WriteByte(' ')
			c.writeLocalVariableName(sb, p, topBlock, s.ForVarIndex)
			sb.WriteString(t1)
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
			c.writeBlock(sb, p, topBlock, s.Blocks[0], level+1)
			sb.WriteString(idt)
			sb.WriteString("}\n")
		case shaderir.Continue:
			sb.WriteString(idt)
			sb.WriteString("continue;\n")
		case shaderir.Break:
			sb.WriteString(idt)
			sb.WriteString("break;\n")
		case shaderir.Return:
			sb.WriteString(idt)
			switch {
			case topBlock == p.FragmentFunc.Block:
				sb.WriteString("fragColor = ")
				writeExpr(&s.Exprs[0])
				sb.WriteString(";\n")
			case len(s.Exprs) == 0:
				sb.WriteString("return;\n")
			default:
				sb.WriteString("return ")
				writeExpr(&s.Exprs[0])
				sb.WriteString(";\n")
			}
		case shaderir.Discard:
			sb.WriteString(idt)
			sb.WriteString("discard;\n")
			sb.WriteString(idt)
			sb.WriteString("return vec4(0.0);\n")
		default:
			fmt.Fprintf(sb, "%s?(unexpected stmt: %d)\n", idt, s.Type)
		}
	}
}

func adjustProgram(p *shaderir.Program) *shaderir.Program {
	if p.FragmentFunc.Block == nil {
		return p
	}

	// Shallow-clone the program in order not to modify p itself.
	newP := *p

	// Create a new slice not to affect the original p.
	newP.Funcs = make([]shaderir.Func, len(p.Funcs))
	copy(newP.Funcs, p.Funcs)

	// Create a new function whose body is the same as the fragment shader's entry point.
	// The entry point will call this.
	// This indirect call is needed for these issues:
	// - Assignment to gl_FragColor doesn't work (#2245)
	// - There are some odd compilers that don't work with early returns and gl_FragColor (#2247)

	// Determine a unique index of the new function.
	var funcIdx int
	for _, f := range newP.Funcs {
		if funcIdx <= f.Index {
			funcIdx = f.Index + 1
		}
	}

	// For parameters of a fragment func, see the comment in internal/shaderir/program.go.
	inParams := make([]shaderir.Type, 1+len(newP.Varyings))
	inParams[0] = shaderir.Type{
		Main: shaderir.Vec4, // gl_FragCoord
	}
	copy(inParams[1:], newP.Varyings)

	newP.Funcs = append(newP.Funcs, shaderir.Func{
		Index:     funcIdx,
		InParams:  inParams,
		OutParams: nil,
		Return: shaderir.Type{
			Main: shaderir.Vec4,
		},
		Block: newP.FragmentFunc.Block,
	})

	// Create an AST to call the new function.
	call := []shaderir.Expr{
		{
			Type:  shaderir.FunctionExpr,
			Index: funcIdx,
		},
	}
	for i := range 1 + len(newP.Varyings) {
		call = append(call, shaderir.Expr{
			Type:  shaderir.LocalVariable,
			Index: i,
		})
	}

	// Replace the entry point with just calling the new function.
	stmts := []shaderir.Stmt{
		{
			// Return: This will be replaced with assignment to gl_FragColor.
			Type: shaderir.Return,
			Exprs: []shaderir.Expr{
				// The function call
				{
					Type:  shaderir.Call,
					Exprs: call,
				},
			},
		},
	}
	newP.FragmentFunc = shaderir.FragmentFunc{
		Block: &shaderir.Block{
			LocalVars:           nil,
			LocalVarIndexOffset: 1 + len(newP.Varyings) + 1,
			Stmts:               stmts,
		},
	}

	return &newP
}
