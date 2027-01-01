package msl

import (
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// Fragment returns p's fragment entry point as a Metal function named
// name, for a renderer's fragment shader to call, after the functions it
// reaches and the prelude:
//
//	float4 name(constant Uniforms& uniforms, texture2d<float> T0, ..., float4 position, ...varyings)
//
// The uniforms parameter is left out when p has none, and there is a
// texture parameter for each of p's textures.
func Fragment(p *shaderir.Program, name string) string {
	lib, entry, funcs := p.FragmentLibrary()
	if entry == nil {
		return ""
	}
	c := &compileContext{structNames: map[string]string{}, library: true}

	var body strings.Builder
	body.Grow(1024)
	if len(lib.Uniforms) > 0 {
		body.WriteString("\nstruct Uniforms {\n")
		for i, u := range lib.Uniforms {
			body.WriteByte('\t')
			c.writeVarDeclPrefix(&body, lib, &u, false)
			body.WriteString(" U")
			writeInt(&body, i)
			body.WriteString(";\n")
		}
		body.WriteString("};\n")
	}
	if len(lib.Privates) > 0 {
		body.WriteString("\nstruct Privates {\n")
		for i, pv := range lib.Privates {
			body.WriteByte('\t')
			c.writeVarDeclPrefix(&body, lib, &pv, false)
			body.WriteString(" P")
			writeInt(&body, i)
			body.WriteString(";\n")
		}
		body.WriteString("};\n")
	}
	body.WriteByte('\n')
	for _, f := range funcs {
		c.writeFunction(&body, lib, f, true)
	}
	for _, f := range funcs {
		body.WriteByte('\n')
		c.writeFunction(&body, lib, f, false)
	}

	// The entry point, under its name.
	body.WriteString("\nfloat4 ")
	body.WriteString(name)
	body.WriteByte('(')
	needComma := false
	if len(lib.Uniforms) > 0 {
		body.WriteString("constant Uniforms& uniforms")
		needComma = true
	}
	for i := 0; i < lib.TextureCount; i++ {
		if needComma {
			body.WriteString(", ")
		}
		body.WriteString("texture2d<float> T")
		writeInt(&body, i)
		needComma = true
	}
	for i, t := range entry.InParams {
		if needComma {
			body.WriteString(", ")
		}
		c.writeVarDeclPrefix(&body, lib, &t, false)
		body.WriteByte(' ')
		if i == 0 {
			body.WriteString("position")
		} else {
			body.WriteByte('v')
			writeInt(&body, i-1)
		}
		needComma = true
	}
	body.WriteString(") {\n")
	if len(lib.Privates) > 0 {
		body.WriteString("\tPrivates privates = {};\n")
	}
	body.WriteString("\treturn F")
	writeInt(&body, entry.Index)
	body.WriteByte('(')
	needComma = false
	if len(lib.Uniforms) > 0 {
		body.WriteString("uniforms")
		needComma = true
	}
	for i := 0; i < lib.TextureCount; i++ {
		if needComma {
			body.WriteString(", ")
		}
		body.WriteByte('T')
		writeInt(&body, i)
		needComma = true
	}
	if len(lib.Privates) > 0 {
		if needComma {
			body.WriteString(", ")
		}
		body.WriteString("privates")
		needComma = true
	}
	for i := range entry.InParams {
		if needComma {
			body.WriteString(", ")
		}
		if i == 0 {
			body.WriteString("position")
		} else {
			body.WriteByte('v')
			writeInt(&body, i-1)
		}
		needComma = true
	}
	body.WriteString(");\n}\n")

	prelude := Prelude()
	var out strings.Builder
	out.Grow(len(prelude) + body.Len() + 256)
	out.WriteString(prelude)
	out.WriteString("\n\n")
	if len(c.structTypes) > 0 {
		c.writeStructDecls(&out, lib)
	}
	out.WriteString(body.String())

	ls := collapseBlankLines(out.String())
	return strings.TrimSpace(ls) + "\n"
}
