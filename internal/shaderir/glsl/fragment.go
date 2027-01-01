package glsl

import (
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// Options are how Fragment writes a program for a renderer.
type Options struct {
	// FlipY is a boolean expression of the renderer's, true where GL's
	// window y counts up, as the position's does not, which negates dFdy;
	// "" where it never does.
	FlipY string
	// Block, unless empty, names a uniform block, laid out as std140
	// (UniformLanes says how), whose members the uniforms are.
	Block string
	// FlipRows, unless empty, names a uniform ivec4 that the renderer sets,
	// which gives, for each texture, the height of an image whose rows go
	// up, as GL's framebuffers draw them, or 0: texel reads flip those.
	FlipRows string
}

// Fragment returns p's fragment entry point as a function named name of
// GLSL 3.30 and GLSL ES 3.00, for a renderer's fragment shader to call,
// after the uniforms (U0, U1, ...), the textures (sampler2D T0, T1, ...)
// and the functions it reaches:
//
//	vec4 name(vec4 position, ...varyings)
//
// The position counts its y from the top of the target, as the renderer
// passes it.
func Fragment(p *shaderir.Program, name string, o Options) string {
	lib, entry, funcs := p.FragmentLibrary()
	if entry == nil {
		return ""
	}
	c := &compileContext{version: GLSLVersionES300, projectionMatrixUniformIndex: -1, structNames: map[string]string{}, library: true, flipY: o.FlipY, flipRows: o.FlipRows}

	var body strings.Builder
	body.Grow(1024)
	if o.Block != "" && len(lib.Uniforms) > 0 {
		body.WriteString("layout(std140) uniform ")
		body.WriteString(o.Block)
		body.WriteString(" {\n")
		for i, t := range lib.Uniforms {
			body.WriteByte('\t')
			c.writeVarDecl(&body, lib, &t, func() { body.WriteByte('U'); writeInt(&body, i) })
			body.WriteString(";\n")
		}
		body.WriteString("};\n")
	} else {
		for i, t := range lib.Uniforms {
			body.WriteString("uniform ")
			c.writeVarDecl(&body, lib, &t, func() { body.WriteByte('U'); writeInt(&body, i) })
			body.WriteString(";\n")
		}
	}
	for i := 0; i < lib.TextureCount; i++ {
		body.WriteString("uniform sampler2D T")
		writeInt(&body, i)
		body.WriteString(";\n")
	}
	for i, t := range lib.Privates {
		c.writeVarDecl(&body, lib, &t, func() { body.WriteByte('P'); writeInt(&body, i) })
		body.WriteString(";\n")
	}
	if o.FlipRows != "" {
		body.WriteString("uniform ivec4 ")
		body.WriteString(o.FlipRows)
		body.WriteString(";\n\nivec2 flipRows(ivec2 p, int h) {\n\treturn h > 0 ? ivec2(p.x, h - 1 - p.y) : p;\n}\n")
	}
	body.WriteByte('\n')
	for _, f := range funcs {
		c.writeFunction(&body, lib, f, true)
	}
	for _, f := range funcs {
		body.WriteByte('\n')
		c.writeFunction(&body, lib, f, false)
	}

	body.WriteString("\nvec4 ")
	body.WriteString(name)
	body.WriteByte('(')
	for i, t := range entry.InParams {
		if i > 0 {
			body.WriteString(", ")
		}
		c.writeVarDecl(&body, lib, &t, func() {
			if i == 0 {
				body.WriteString("position")
			} else {
				body.WriteByte('v')
				writeInt(&body, i-1)
			}
		})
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

	var out strings.Builder
	out.Grow(body.Len() + 128)
	if len(c.structTypes) > 0 {
		c.writeStructDecls(&out, lib)
		out.WriteByte('\n')
	}
	out.WriteString(body.String())

	ls := collapseBlankLines(out.String())
	return strings.TrimSpace(ls) + "\n"
}
