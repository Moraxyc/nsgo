package hlsl

import (
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// Fragment returns p's fragment entry point as an HLSL (shader model 5)
// function named name, for a renderer's pixel shader to call, after the
// helpers, the uniforms (a cbuffer in register b<cbuffer>, laid out as
// UniformVariableOffsetsInDwords says), the textures (Texture2D T0, T1,
// ... in registers t<texture> on) and the functions it reaches:
//
//	float4 name(float4 position, ...varyings)
func Fragment(p *shaderir.Program, name string, cbuffer, texture int) string {
	lib, entry, funcs := p.FragmentLibrary()
	if entry == nil {
		return ""
	}
	c := &compileContext{library: true}
	offsets := UniformVariableOffsetsInDwords(lib)

	var globals strings.Builder
	globals.Grow(256)
	c.writeGlobals(&globals, lib, offsets, cbuffer, texture, false)

	var body strings.Builder
	body.Grow(1024)
	if len(funcs) > 0 {
		body.WriteString("\n\n")
		for _, f := range funcs {
			c.writeFunction(&body, lib, f, true)
		}
		for _, f := range funcs {
			body.WriteByte('\n')
			c.writeFunction(&body, lib, f, false)
		}
	}
	if body.Len() == 0 {
		body.WriteString("\n\n")
	} else {
		body.WriteByte('\n')
	}
	body.WriteString("float4 ")
	body.WriteString(name)
	body.WriteByte('(')
	for i := range entry.InParams {
		if i > 0 {
			body.WriteString(", ")
		}
		if i == 0 {
			c.writeVarDecl(&body, lib, &entry.InParams[i], "position")
		} else {
			c.writeVarDeclPrefix(&body, lib, &entry.InParams[i], "v", i-1)
		}
	}
	body.WriteString(") {\n\treturn F")
	writeInt(&body, entry.Index)
	body.WriteByte('(')
	for i := range entry.InParams {
		if i > 0 {
			body.WriteString(", ")
		}
		if i == 0 {
			body.WriteString("position")
		} else {
			body.WriteByte('v')
			writeInt(&body, i-1)
		}
	}
	body.WriteString(");\n}\n")

	var stBuf strings.Builder
	if len(c.structTypes) > 0 || len(c.arrayReturnTypes) > 0 {
		c.writeStructDecls(&stBuf, lib)
	}
	st := stBuf.String()
	fp := c.flatPrivHelperDecls()

	var out strings.Builder
	out.Grow(len(utilFuncs) + len(st) + globals.Len() + len(fp) + body.Len() + 16)
	out.WriteString(utilFuncs)
	if st != "" {
		out.WriteString("\n\n")
		out.WriteString(st)
	}
	out.WriteString(globals.String())
	if fp != "" {
		out.WriteString("\n\n")
		out.WriteString(fp)
	}
	out.WriteString(body.String())
	return strings.TrimSpace(collapseBlankLines(out.String())) + "\n"
}
