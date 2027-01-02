package glsl

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// UniformBlockSlot records the GLSL uniform block name and flattened binding
// slot for a @group(G) @binding(B) uniform buffer.
type UniformBlockSlot struct {
	Group     uint32
	Binding   uint32
	BlockName string
	Slot      uint32
}

// SamplerPair records one synthesized GLSL combined sampler uniform for a
// static (texture, sampler) binding pair referenced by sampling calls.
type SamplerPair struct {
	Name           string
	Unit           uint32
	TextureGroup   uint32
	TextureBinding uint32
	SamplerGroup   uint32
	SamplerBinding uint32
	HasSampler     bool
	TextureType    shaderir.BasicType
	Comparison     bool
}

// StorageBufferSlot records the GLSL SSBO block name and binding slot for a @group(G) @binding(B) storage buffer.
type StorageBufferSlot struct {
	Group     uint32
	Binding   uint32
	BlockName string
	Slot      uint32
	ReadOnly  bool
}

// StorageImageSlot records the GLSL image uniform name, binding slot, and access mode for a @group(G) @binding(B) storage texture.
type StorageImageSlot struct {
	Group   uint32
	Binding uint32
	Name    string
	Slot    uint32
	Access  shaderir.StorageAccess
}

// PipelineSource holds GLSL 3.30 / 4.30 or GLSL ES 3.00 / 3.10 vertex, fragment, and/or compute shader sources plus resource binding tables.
type PipelineSource struct {
	VertexSource   string
	FragmentSource string
	ComputeSource  string
	WorkgroupSize  [3]uint32
	UniformBlocks  []UniformBlockSlot
	StorageBuffers []StorageBufferSlot
	StorageImages  []StorageImageSlot
	SamplerPairs   []SamplerPair
}

// RowsUniform names the int uniform a render pipeline's stages read to give every target WebGPU's orientation, the top row first, though OpenGL's window y counts up. A backend sets it whenever it makes the program current:
//
//   - -1 in a pass that draws into a texture: the vertex stage mirrors y, so the first row OpenGL writes is the top one and a drawn texture holds its rows as an uploaded one does. Mirroring reverses the winding, so the backend sets the opposite front face, which also corrects front_facing; its viewports, scissors, copies and readbacks count from the top as WebGPU's do.
//   - the target's height in a pass that draws into the window's framebuffer, whose rows go up, so its viewports and scissors are measured from the bottom.
//
// It is 0, drawing rows that go up at window coordinates that do too, in a program whose backend sets nothing.
const RowsUniform = "nsgo_rows"

// drawBaseBlock names the uniform block of shaderir.DrawBaseGroup, a uvec2: the base vertex gl_VertexID leaves out and the first instance gl_InstanceID does.
const drawBaseBlock = "nsgo_DrawBase"

// PipelineOptions configures GLSL pipeline compilation.
type PipelineOptions struct {
	// PreciseMath disables FMA contraction and enforces IEEE-754 evaluation order
	// via the GLSL 4.00+ precise qualifier when targeting GLSLVersion430.
	PreciseMath bool
}

// CompilePipeline emits GLSL 3.30/4.30 Core or GLSL ES 3.00/3.10 vertex, fragment, and/or compute shaders for a 3D GPU pipeline program. Vertex shaders automatically remap canonical WebGPU [0, 1] clip-space depth to OpenGL [-1, 1] before exit, and mirror y as RowsUniform tells. Compute shaders and read/write storage buffers require GLSLVersion430 or GLSLVersionES310.
func CompilePipeline(p *shaderir.Program, version GLSLVersion) (PipelineSource, error) {
	return CompilePipelineWithOptions(p, version, PipelineOptions{})
}

// CompilePipelineWithOptions emits GLSL vertex, fragment, and/or compute shaders with opts.
func CompilePipelineWithOptions(p *shaderir.Program, version GLSLVersion, opts PipelineOptions) (PipelineSource, error) {
	if p == nil {
		return PipelineSource{}, fmt.Errorf("glsl: nil program")
	}
	if p.UsesRayQuery() {
		return PipelineSource{}, fmt.Errorf("glsl: ray queries are not supported on OpenGL, OpenGL ES or WebGL")
	}
	supportsCompute := version == GLSLVersion430 || version == GLSLVersionES310
	if (p.ComputeFunc.Block != nil || len(p.Workgroups) > 0) && !supportsCompute {
		return PipelineSource{}, fmt.Errorf("glsl: compute shaders require GLSL 4.30 or GLSL ES 3.10 (unsupported on GLSL 3.30 / ES 3.00 / WebGL 2)")
	}
	p = p.WithoutDeadCode()
	w := &pipeWriter{
		p:                 p,
		version:           version,
		precise:           opts.PreciseMath && version == GLSLVersion430,
		computeIntImmZero: version == GLSLVersion430 && p.ComputeFunc.Block != nil && len(p.Funcs) > 0,
		bindingSlot:       make([]uint32, len(p.Bindings)),
	}
	if len(p.Funcs) > 0 {
		w.funcsByIndex = make(map[int]*shaderir.Func, len(p.Funcs))
		for i := range p.Funcs {
			w.funcsByIndex[p.Funcs[i].Index] = &p.Funcs[i]
		}
	}
	var uboSlot, ssboSlot, imgSlot uint32
	for i, b := range p.Bindings {
		w.registerStructs(b.Type)
		switch b.Kind {
		case shaderir.BindingUniformBuffer:
			w.bindingSlot[i] = uboSlot
			w.uniformBlocks = append(w.uniformBlocks, UniformBlockSlot{
				Group:     b.Group,
				Binding:   b.Binding,
				BlockName: fmt.Sprintf("UB%d", i),
				Slot:      uboSlot,
			})
			uboSlot++
		case shaderir.BindingStorageBufferRead, shaderir.BindingStorageBufferReadWrite:
			if !supportsCompute {
				return PipelineSource{}, fmt.Errorf("glsl: storage buffers require GLSL 4.30 or GLSL ES 3.10 (unsupported on GLSL 3.30 / ES 3.00 / WebGL 2)")
			}
			w.bindingSlot[i] = ssboSlot
			w.storageBuffers = append(w.storageBuffers, StorageBufferSlot{
				Group:     b.Group,
				Binding:   b.Binding,
				BlockName: fmt.Sprintf("SB%d", i),
				Slot:      ssboSlot,
				ReadOnly:  b.Kind == shaderir.BindingStorageBufferRead,
			})
			ssboSlot++
		case shaderir.BindingStorageTexture:
			if !supportsCompute {
				return PipelineSource{}, fmt.Errorf("glsl: storage textures require GLSL 4.30 or GLSL ES 3.10 (unsupported on GLSL 3.30 / ES 3.00 / WebGL 2)")
			}
			w.bindingSlot[i] = imgSlot
			w.storageImages = append(w.storageImages, StorageImageSlot{
				Group:   b.Group,
				Binding: b.Binding,
				Name:    fmt.Sprintf("B%d", i),
				Slot:    imgSlot,
				Access:  b.StorageAccess,
			})
			imgSlot++
		}
	}
	for _, wt := range p.Workgroups {
		w.registerStructs(wt)
	}
	for _, pv := range p.Privates {
		w.registerStructs(pv)
	}

	if err := w.prepareDefs(); err != nil {
		return PipelineSource{}, err
	}
	var vsHelpers, fsHelpers, csHelpers strings.Builder
	if len(w.defs) > 0 {
		wgHelpers := p.ComputeOnlyHelpers()
		fragHelpers := p.FragmentOnlyHelpers()
		var fBuf strings.Builder
		for _, spec := range w.defs {
			fBuf.Reset()
			w.writeFuncSpec(&fBuf, spec)
			fs := fBuf.String()
			if !wgHelpers[spec.fn.Index] && !fragHelpers[spec.fn.Index] {
				vsHelpers.WriteString(fs)
			}
			if !wgHelpers[spec.fn.Index] {
				fsHelpers.WriteString(fs)
			}
			if !fragHelpers[spec.fn.Index] {
				csHelpers.WriteString(fs)
			}
		}
	}

	var vsBody, fsBody, csBody strings.Builder
	if p.VertexFunc.Block != nil {
		vsBody.Grow(1024)
		w.writeVertex(&vsBody)
	}
	if p.FragmentFunc.Block != nil {
		fsBody.Grow(1024)
		w.writeFragment(&fsBody)
	}
	if p.ComputeFunc.Block != nil {
		csBody.Grow(1024)
		w.writeCompute(&csBody)
	}

	drawBaseSlot := uboSlot
	if w.usesDrawBase {
		w.uniformBlocks = append(w.uniformBlocks, UniformBlockSlot{Group: shaderir.DrawBaseGroup, BlockName: drawBaseBlock, Slot: drawBaseSlot})
	}

	buildStage := func(stage string, helpers, body *strings.Builder) string {
		if body.Len() == 0 {
			return ""
		}
		var out strings.Builder
		out.Grow(helpers.Len() + body.Len() + 512)
		has2D := false
		hasCube := false
		hasShadow := false
		hasArray := false
		has3D := false
		hasMS := false
		for _, sp := range w.samplerPairs {
			if sp.Comparison {
				hasShadow = true
			} else if sp.TextureType == shaderir.Texture2D {
				has2D = true
			}
			if sp.TextureType == shaderir.TextureCube {
				hasCube = true
			}
			if sp.TextureType == shaderir.Texture2DArray {
				hasArray = true
			}
			if sp.TextureType == shaderir.Texture3D {
				has3D = true
			}
			if sp.TextureType == shaderir.TextureMultisampled2D {
				hasMS = true
			}
		}
		switch version {
		case GLSLVersionES300, GLSLVersionES310:
			if version == GLSLVersionES310 {
				out.WriteString("#version 310 es\n")
			} else {
				out.WriteString("#version 300 es\n")
			}
			out.WriteString("precision highp float;\nprecision highp int;\n")
			if has2D {
				out.WriteString("precision highp sampler2D;\n")
			}
			if hasCube {
				out.WriteString("precision highp samplerCube;\n")
			}
			if hasShadow {
				out.WriteString("precision highp sampler2DShadow;\n")
			}
			if hasArray {
				out.WriteString("precision highp sampler2DArray;\n")
			}
			if has3D {
				out.WriteString("precision highp sampler3D;\n")
			}
			if hasMS {
				out.WriteString("precision highp sampler2DMS;\n")
			}
			var images map[string]bool
			for _, b := range p.Bindings {
				if b.Kind == shaderir.BindingStorageTexture {
					if images == nil {
						images = map[string]bool{}
					}
					images[glslImageType(b)] = true
				}
			}
			if len(images) > 0 {
				for _, img := range []string{"image2D", "uimage2D", "iimage2D", "image3D", "uimage3D", "iimage3D"} {
					if images[img] {
						out.WriteString("precision highp ")
						out.WriteString(img)
						out.WriteString(";\n")
					}
				}
			}
			out.WriteByte('\n')
		case GLSLVersion430:
			out.WriteString("#version 430 core\n\n")
		default:
			out.WriteString("#version 330 core\n\n")
		}
		for i, st := range w.structTypes {
			out.WriteString("struct S")
			writeInt(&out, i)
			out.WriteString(" {\n")
			for j, m := range st.Sub {
				out.WriteByte('\t')
				w.writeDeclVarPrefix(&out, m, "M", j)
				out.WriteString(";\n")
			}
			out.WriteString("};\n\n")
		}
		for i, b := range p.Bindings {
			slot := w.bindingSlot[i]
			switch b.Kind {
			case shaderir.BindingUniformBuffer:
				if supportsCompute {
					out.WriteString("layout(std140, binding = ")
					writeInt(&out, int(slot))
					out.WriteString(") uniform UB")
				} else {
					out.WriteString("layout(std140) uniform UB")
				}
				writeInt(&out, i)
				out.WriteString(" {\n\t")
				w.writeDeclVarPrefix(&out, b.Type, "B", i)
				out.WriteString(";\n};\n")
			case shaderir.BindingStorageBufferRead:
				out.WriteString("layout(std430, binding = ")
				writeInt(&out, int(slot))
				out.WriteString(") readonly buffer SB")
				writeInt(&out, i)
				out.WriteString(" {\n\t")
				w.writeDeclVarPrefix(&out, b.Type, "B", i)
				out.WriteString(";\n};\n")
			case shaderir.BindingStorageBufferReadWrite:
				out.WriteString("layout(std430, binding = ")
				writeInt(&out, int(slot))
				out.WriteString(") buffer SB")
				writeInt(&out, i)
				out.WriteString(" {\n\t")
				w.writeDeclVarPrefix(&out, b.Type, "B", i)
				out.WriteString(";\n};\n")
			case shaderir.BindingStorageTexture:
				out.WriteString("layout(")
				out.WriteString(b.StorageFormat.GLSLName())
				out.WriteString(", binding = ")
				writeInt(&out, int(slot))
				out.WriteString(") ")
				out.WriteString(glslImageAccess(b.StorageAccess))
				out.WriteString("uniform ")
				out.WriteString(glslImageType(b))
				out.WriteString(" B")
				writeInt(&out, i)
				out.WriteString(";\n")
			}
		}
		for _, sp := range w.samplerPairs {
			glslType := "sampler2D"
			switch {
			case sp.Comparison:
				glslType = "sampler2DShadow"
			case sp.TextureType == shaderir.Texture3D:
				glslType = "sampler3D"
			case sp.TextureType == shaderir.TextureCube:
				glslType = "samplerCube"
			case sp.TextureType == shaderir.Texture2DArray:
				glslType = "sampler2DArray"
			case sp.TextureType == shaderir.TextureMultisampled2D:
				glslType = "sampler2DMS"
			}
			out.WriteString("uniform ")
			out.WriteString(glslType)
			out.WriteByte(' ')
			out.WriteString(sp.Name)
			out.WriteString(";\n")
		}
		for i, pv := range p.Privates {
			out.WriteString(w.precisePrefix(pv))
			w.writeDeclVarPrefix(&out, pv, "P", i)
			out.WriteString(";\n")
		}
		if w.computeIntImmZero {
			out.WriteString("uint nsgo_zu = 0u;\n")
		}
		if stage != "compute" {
			out.WriteString("uniform int " + RowsUniform + ";\n")
		}
		if stage == "vertex" && w.usesDrawBase {
			if supportsCompute {
				out.WriteString("layout(std140, binding = ")
				writeInt(&out, int(drawBaseSlot))
				out.WriteString(") uniform " + drawBaseBlock + " {\n\tuvec2 nsgo_base;\n};\n")
			} else {
				out.WriteString("layout(std140) uniform " + drawBaseBlock + " {\n\tuvec2 nsgo_base;\n};\n")
			}
		}
		out.WriteByte('\n')
		switch stage {
		case "vertex":
			for i, a := range p.Attributes {
				loc := uint32(i)
				if i < len(p.AttributeMeta) {
					loc = p.AttributeMeta[i].Location
				}
				out.WriteString("layout(location = ")
				writeInt(&out, int(loc))
				out.WriteString(") in ")
				w.writeDeclVarPrefix(&out, a, "a", i)
				out.WriteString(";\n")
			}
			for i, v := range p.Varyings {
				if i < len(p.VaryingMeta) && p.VaryingMeta[i].Interpolation == shaderir.InterpFlat {
					out.WriteString("flat ")
				}
				out.WriteString("out ")
				w.writeDeclVarPrefix(&out, v, "v", i)
				out.WriteString(";\n")
			}
		case "fragment":
			for i, v := range p.Varyings {
				if i < len(p.VaryingMeta) && p.VaryingMeta[i].Interpolation == shaderir.InterpFlat {
					out.WriteString("flat ")
				}
				out.WriteString("in ")
				w.writeDeclVarPrefix(&out, v, "v", i)
				out.WriteString(";\n")
			}
			if !p.FragmentVoid {
				if len(p.FragmentOutputs) > 0 {
					for i, ot := range p.FragmentOutputs {
						if i == p.FragDepthOutput() {
							continue
						}
						loc := uint32(i)
						if i < len(p.FragmentOutputMeta) {
							loc = p.FragmentOutputMeta[i].Location
						}
						out.WriteString("layout(location = ")
						writeInt(&out, int(loc))
						out.WriteString(") ")
						out.WriteString(w.precisePrefix(ot))
						out.WriteString("out ")
						w.writeDeclVarPrefix(&out, ot, "fragColor", i)
						out.WriteString(";\n")
					}
				} else {
					out.WriteString("layout(location = 0) ")
					out.WriteString(w.precisePrefix(shaderir.Type{Main: shaderir.Vec4}))
					out.WriteString("out vec4 fragColor;\n")
				}
			}
		case "compute":
			ws := p.ComputeFunc.WorkgroupSize
			if ws[0] == 0 {
				ws[0] = 1
			}
			if ws[1] == 0 {
				ws[1] = 1
			}
			if ws[2] == 0 {
				ws[2] = 1
			}
			out.WriteString("layout(local_size_x = ")
			writeInt(&out, int(ws[0]))
			out.WriteString(", local_size_y = ")
			writeInt(&out, int(ws[1]))
			out.WriteString(", local_size_z = ")
			writeInt(&out, int(ws[2]))
			out.WriteString(") in;\n")
			for i, wt := range p.Workgroups {
				out.WriteString("shared ")
				w.writeDeclVarPrefix(&out, wt, "W", i)
				out.WriteString(";\n")
			}
		}
		out.WriteByte('\n')
		out.WriteString(helpers.String())
		out.WriteString(body.String())
		return strings.TrimSpace(out.String()) + "\n"
	}

	return PipelineSource{
		VertexSource:   buildStage("vertex", &vsHelpers, &vsBody),
		FragmentSource: buildStage("fragment", &fsHelpers, &fsBody),
		ComputeSource:  buildStage("compute", &csHelpers, &csBody),
		WorkgroupSize:  p.ComputeFunc.WorkgroupSize,
		UniformBlocks:  w.uniformBlocks,
		StorageBuffers: w.storageBuffers,
		StorageImages:  w.storageImages,
		SamplerPairs:   w.samplerPairs,
	}, nil
}

func glslImageAccess(a shaderir.StorageAccess) string {
	switch a {
	case shaderir.StorageAccessRead:
		return "readonly "
	case shaderir.StorageAccessWrite:
		return "writeonly "
	default:
		return ""
	}
}

// glslImageType is the GLSL image type of the storage texture binding b.
func glslImageType(b shaderir.Binding) string {
	dim := "2D"
	if b.Type.Main == shaderir.TextureStorage3D {
		dim = "3D"
	}
	switch b.StorageFormat {
	case shaderir.StorageFormatR32Uint:
		return "uimage" + dim
	case shaderir.StorageFormatR32Sint:
		return "iimage" + dim
	default:
		return "image" + dim
	}
}

// storageCoordType is the integer vector type of the coordinates of the storage texture binding texIdx.
func (w *pipeWriter) storageCoordType(texIdx int) string {
	if texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Type.Main == shaderir.TextureStorage3D {
		return "ivec3"
	}
	return "ivec2"
}

type pipeWriter struct {
	p                 *shaderir.Program
	version           GLSLVersion
	precise           bool
	computeIntImmZero bool
	usesDrawBase      bool
	structNames       map[string]string
	structTypes       []shaderir.Type
	bindingSlot       []uint32
	uniformBlocks     []UniformBlockSlot
	storageBuffers    []StorageBufferSlot
	storageImages     []StorageImageSlot
	samplerPairs      []SamplerPair
	pairByKey         map[[2]int]string

	funcsByIndex map[int]*shaderir.Func
	defs         []fnSpec
	specNames    map[string]bool

	// opaqueLocals maps each local variable or parameter of the function
	// currently emitted that holds a texture or sampler to its binding index.
	opaqueLocals map[int]int
	// The entry points' opaque local variables, gathered before emission.
	vertexOpaque   map[int]int
	fragmentOpaque map[int]int
	computeOpaque  map[int]int
}

// fnSpec is one GLSL function to emit: an ordinary shaderir function, or a
// helper specialized with the concrete texture and sampler bindings one call
// passes, because GLSL functions cannot take opaque handle parameters.
type fnSpec struct {
	fn           shaderir.Func
	name         string
	opaqueLocals map[int]int
}

func isHandleType(t shaderir.Type) bool {
	return t.IsTexture() || t.IsSampler()
}

func (w *pipeWriter) funcByIndex(idx int) *shaderir.Func {
	return w.funcsByIndex[idx]
}

func (w *pipeWriter) funcHasHandleParams(f *shaderir.Func) bool {
	return slices.ContainsFunc(f.InParams, isHandleType)
}

func specializedFuncName(fnIndex int, bindings []int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "F%d", fnIndex)
	for _, bound := range bindings {
		fmt.Fprintf(&b, "_%d", bound)
	}
	return b.String()
}

func resolveHandleBinding(e *shaderir.Expr, opaque map[int]int) (int, bool) {
	switch e.Type {
	case shaderir.BindingVariable:
		if e.Index >= 0 {
			return e.Index, true
		}
	case shaderir.LocalVariable:
		if b, ok := opaque[e.Index]; ok {
			return b, true
		}
	}
	return 0, false
}

func (w *pipeWriter) handleBinding(e shaderir.Expr) (int, bool) {
	return resolveHandleBinding(&e, w.opaqueLocals)
}

func (w *pipeWriter) handleIndex(e shaderir.Expr) int {
	if b, ok := w.handleBinding(e); ok {
		return b
	}
	return e.Index
}

// prepareDefs gathers every GLSL helper to emit, specializing helpers that
// take textures or samplers for each concrete set of bindings a call passes.
func (w *pipeWriter) prepareDefs() error {
	for _, f := range w.p.FuncsInCallOrder() {
		if w.funcHasHandleParams(&f) {
			// A function taking a texture or sampler has no single GLSL form;
			// its calls emit specialized copies through ensureSpec.
			continue
		}
		fn := f
		opaque := w.buildOpaqueLocals(fn.Block, fn.Block, "helper", &fn, nil)
		if err := w.scanBlock(fn.Block, fn.Block, "helper", &fn, opaque); err != nil {
			return err
		}
		w.defs = append(w.defs, fnSpec{
			fn:           fn,
			name:         fmt.Sprintf("F%d", fn.Index),
			opaqueLocals: opaque,
		})
	}
	if w.p.VertexFunc.Block != nil {
		w.vertexOpaque = w.buildOpaqueLocals(w.p.VertexFunc.Block, w.p.VertexFunc.Block, "vertex", nil, nil)
		if err := w.scanBlock(w.p.VertexFunc.Block, w.p.VertexFunc.Block, "vertex", nil, w.vertexOpaque); err != nil {
			return err
		}
	}
	if w.p.FragmentFunc.Block != nil {
		w.fragmentOpaque = w.buildOpaqueLocals(w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, "fragment", nil, nil)
		if err := w.scanBlock(w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, "fragment", nil, w.fragmentOpaque); err != nil {
			return err
		}
	}
	if w.p.ComputeFunc.Block != nil {
		w.computeOpaque = w.buildOpaqueLocals(w.p.ComputeFunc.Block, w.p.ComputeFunc.Block, "compute", nil, nil)
		if err := w.scanBlock(w.p.ComputeFunc.Block, w.p.ComputeFunc.Block, "compute", nil, w.computeOpaque); err != nil {
			return err
		}
	}
	return nil
}

// buildOpaqueLocals maps the opaque parameters in seed, and any local
// aliases assigned from them or from bindings, to their binding indices.
func (w *pipeWriter) buildOpaqueLocals(top, b *shaderir.Block, stage string, fn *shaderir.Func, seed map[int]int) map[int]int {
	var opaque map[int]int
	if len(seed) > 0 {
		opaque = make(map[int]int, len(seed))
		maps.Copy(opaque, seed)
	}
	for changed := true; changed; {
		changed = false
		var walk func(*shaderir.Block)
		walk = func(blk *shaderir.Block) {
			if blk == nil {
				return
			}
			for i := range blk.Stmts {
				s := &blk.Stmts[i]
				if s.Type == shaderir.Assign && len(s.Exprs) >= 2 && s.Exprs[0].Type == shaderir.LocalVariable {
					idx := s.Exprs[0].Index
					if _, ok := opaque[idx]; !ok && isHandleType(w.localType(top, blk, idx, stage, fn)) {
						if bound, ok := resolveHandleBinding(&s.Exprs[1], opaque); ok {
							if opaque == nil {
								opaque = map[int]int{}
							}
							opaque[idx] = bound
							changed = true
						}
					}
				}
				for _, child := range s.Blocks {
					walk(child)
				}
			}
		}
		walk(b)
	}
	return opaque
}

func (w *pipeWriter) scanBlock(top, b *shaderir.Block, stage string, fn *shaderir.Func, opaque map[int]int) error {
	if b == nil {
		return nil
	}
	for i := range b.Stmts {
		s := &b.Stmts[i]
		for j := range s.Exprs {
			if err := w.scanExpr(&s.Exprs[j], opaque); err != nil {
				return err
			}
		}
		for _, child := range s.Blocks {
			if err := w.scanBlock(top, child, stage, fn, opaque); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *pipeWriter) scanExpr(e *shaderir.Expr, opaque map[int]int) error {
	for i := range e.Exprs {
		if err := w.scanExpr(&e.Exprs[i], opaque); err != nil {
			return err
		}
	}
	if e.Type != shaderir.Call || len(e.Exprs) == 0 || e.Exprs[0].Type != shaderir.FunctionExpr {
		return nil
	}
	callee := e.Exprs[0]
	fn := w.funcByIndex(callee.Index)
	if fn == nil || !w.funcHasHandleParams(fn) {
		return nil
	}
	var bindings []int
	for i, pt := range fn.InParams {
		if !isHandleType(pt) {
			continue
		}
		if i+1 >= len(e.Exprs) {
			return fmt.Errorf("glsl: call to F%d misses a texture or sampler argument", callee.Index)
		}
		bound, ok := resolveHandleBinding(&e.Exprs[i+1], opaque)
		if !ok {
			return fmt.Errorf("glsl: cannot resolve texture or sampler argument %d of F%d", i+1, callee.Index)
		}
		bindings = append(bindings, bound)
	}
	return w.ensureSpec(fn, bindings)
}

func (w *pipeWriter) ensureSpec(f *shaderir.Func, bindings []int) error {
	name := specializedFuncName(f.Index, bindings)
	if w.specNames[name] {
		return nil
	}
	if w.specNames == nil {
		w.specNames = map[string]bool{}
	}
	w.specNames[name] = true

	paramBindings := map[int]int{}
	var next int
	for i, pt := range f.InParams {
		if !isHandleType(pt) {
			continue
		}
		if next >= len(bindings) {
			return fmt.Errorf("glsl: too few texture or sampler bindings for F%d", f.Index)
		}
		paramBindings[i] = bindings[next]
		next++
	}
	if next != len(bindings) {
		return fmt.Errorf("glsl: too many texture or sampler bindings for F%d", f.Index)
	}

	fn := *f
	opaque := w.buildOpaqueLocals(fn.Block, fn.Block, "helper", &fn, paramBindings)
	if err := w.scanBlock(fn.Block, fn.Block, "helper", &fn, opaque); err != nil {
		return err
	}
	w.defs = append(w.defs, fnSpec{
		fn:           fn,
		name:         name,
		opaqueLocals: opaque,
	})
	return nil
}

func typeHasFloat(t shaderir.Type) bool {
	switch t.Main {
	case shaderir.Float, shaderir.Vec2, shaderir.Vec3, shaderir.Vec4,
		shaderir.Mat2, shaderir.Mat3, shaderir.Mat4,
		shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3x2, shaderir.Mat3x4, shaderir.Mat4x2, shaderir.Mat4x3:
		return true
	case shaderir.Array, shaderir.PtrFunction, shaderir.PtrPrivate:
		return len(t.Sub) > 0 && typeHasFloat(t.Sub[0])
	case shaderir.Struct:
		return slices.ContainsFunc(t.Sub, typeHasFloat)
	default:
		return false
	}
}

func (w *pipeWriter) precisePrefix(t shaderir.Type) string {
	if w.precise && typeHasFloat(t) {
		return "precise "
	}
	return ""
}

func (w *pipeWriter) registerStructs(t shaderir.Type) {
	switch t.Main {
	case shaderir.Struct:
		w.structName(t)
	case shaderir.Array, shaderir.PtrFunction, shaderir.PtrPrivate:
		if len(t.Sub) > 0 {
			w.registerStructs(t.Sub[0])
		}
	}
}

var glslStructNames = [16]string{
	"S0", "S1", "S2", "S3", "S4", "S5", "S6", "S7",
	"S8", "S9", "S10", "S11", "S12", "S13", "S14", "S15",
}

func glslStructNameByIdx(i int) string {
	if i >= 0 && i < len(glslStructNames) {
		return glslStructNames[i]
	}
	return "S" + strconv.Itoa(i)
}

func (w *pipeWriter) structName(t shaderir.Type) string {
	if len(w.structTypes) <= 16 && w.structNames == nil {
		for i := range w.structTypes {
			if t.Equal(&w.structTypes[i]) {
				return glslStructNameByIdx(i)
			}
		}
		for _, f := range t.Sub {
			w.registerStructs(f)
		}
		idx := len(w.structTypes)
		w.structTypes = append(w.structTypes, t)
		if len(w.structTypes) > 16 {
			w.structNames = make(map[string]string, len(w.structTypes)*2)
			for i := range w.structTypes {
				w.structNames[w.structTypes[i].String()] = glslStructNameByIdx(i)
			}
		}
		return glslStructNameByIdx(idx)
	}
	key := t.String()
	if n, ok := w.structNames[key]; ok {
		return n
	}
	for _, f := range t.Sub {
		w.registerStructs(f)
	}
	n := glslStructNameByIdx(len(w.structTypes))
	if w.structNames == nil {
		w.structNames = map[string]string{}
	}
	w.structNames[key] = n
	w.structTypes = append(w.structTypes, t)
	return n
}

func (w *pipeWriter) typeStr(t shaderir.Type) string {
	if t.Main == shaderir.Struct {
		return w.structName(t)
	}
	return basicTypeString(t.Main)
}

func (w *pipeWriter) arrayBaseAndDims(t shaderir.Type) (string, string) {
	var dims strings.Builder
	cur := t
	for cur.Main == shaderir.Array {
		if cur.Length == 0 {
			dims.WriteString("[]")
		} else {
			fmt.Fprintf(&dims, "[%d]", cur.Length)
		}
		cur = cur.Sub[0]
	}
	return w.typeStr(cur), dims.String()
}

func (w *pipeWriter) declVar(t shaderir.Type, name string) string {
	if t.Main == shaderir.Array {
		base, dims := w.arrayBaseAndDims(t)
		return base + " " + name + dims
	}
	return w.typeStr(t) + " " + name
}

func (w *pipeWriter) writeDeclVarPrefix(out *strings.Builder, t shaderir.Type, prefix string, idx int) {
	if t.Main == shaderir.Array {
		base, dims := w.arrayBaseAndDims(t)
		out.WriteString(base)
		out.WriteByte(' ')
		out.WriteString(prefix)
		writeInt(out, idx)
		out.WriteString(dims)
		return
	}
	out.WriteString(w.typeStr(t))
	out.WriteByte(' ')
	out.WriteString(prefix)
	writeInt(out, idx)
}

func (w *pipeWriter) writeLocalName(out *strings.Builder, stage string, idx int) {
	switch stage {
	case "vertex":
		na := len(w.p.Attributes)
		nv := len(w.p.Varyings)
		switch {
		case idx < na:
			out.WriteByte('a')
			writeInt(out, idx)
			return
		case idx == na:
			out.WriteString("gl_Position")
			return
		case idx < na+nv+1:
			out.WriteByte('v')
			writeInt(out, idx-na-1)
			return
		}
	case "fragment":
		nv := len(w.p.Varyings)
		no := len(w.p.FragmentOutputs)
		switch {
		case idx == 0:
			out.WriteString(fragmentPosition)
			return
		case idx < nv+1:
			out.WriteByte('v')
			writeInt(out, idx-1)
			return
		case idx-nv-1 == w.p.FragDepthOutput():
			out.WriteString("gl_FragDepth")
			return
		case idx < nv+1+no:
			out.WriteString("fragColor")
			writeInt(out, idx-nv-1)
			return
		}
	}
	out.WriteByte('l')
	writeInt(out, idx)
}

func (w *pipeWriter) zeroExpr(t shaderir.Type) string {
	switch t.Main {
	case shaderir.Bool:
		return "false"
	case shaderir.Int, shaderir.AtomicInt:
		return "0"
	case shaderir.Uint, shaderir.AtomicUint:
		return "0u"
	case shaderir.Float:
		return "0.0"
	case shaderir.Vec2:
		return "vec2(0.0)"
	case shaderir.Vec3:
		return "vec3(0.0)"
	case shaderir.Vec4:
		return "vec4(0.0)"
	case shaderir.IVec2:
		return "ivec2(0)"
	case shaderir.IVec3:
		return "ivec3(0)"
	case shaderir.IVec4:
		return "ivec4(0)"
	case shaderir.UVec2:
		return "uvec2(0u)"
	case shaderir.UVec3:
		return "uvec3(0u)"
	case shaderir.UVec4:
		return "uvec4(0u)"
	case shaderir.Mat2, shaderir.Mat3, shaderir.Mat4,
		shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3x2,
		shaderir.Mat3x4, shaderir.Mat4x2, shaderir.Mat4x3:
		return fmt.Sprintf("%s(0.0)", basicTypeString(t.Main))
	case shaderir.Struct:
		parts := make([]string, len(t.Sub))
		for i, f := range t.Sub {
			parts[i] = w.zeroExpr(f)
		}
		return fmt.Sprintf("%s(%s)", w.structName(t), strings.Join(parts, ", "))
	case shaderir.Array:
		if len(t.Sub) > 0 && t.Length > 0 {
			elem := w.zeroExpr(t.Sub[0])
			parts := make([]string, t.Length)
			for i := range parts {
				parts[i] = elem
			}
			base, dims := w.arrayBaseAndDims(t)
			return fmt.Sprintf("%s%s(%s)", base, dims, strings.Join(parts, ", "))
		}
	}
	return "0"
}

func hasLargeArray(t shaderir.Type) bool {
	switch t.Main {
	case shaderir.Array:
		if t.Length > 16 {
			return true
		}
		if len(t.Sub) > 0 {
			return hasLargeArray(t.Sub[0])
		}
	case shaderir.Struct:
		if slices.ContainsFunc(t.Sub, hasLargeArray) {
			return true
		}
	}
	return false
}

func (w *pipeWriter) emitInitTarget(indent, target string, t shaderir.Type, depth int) []string {
	switch t.Main {
	case shaderir.None:
		return nil
	case shaderir.Array:
		if len(t.Sub) == 0 || t.Length == 0 {
			return nil
		}
		if t.Length > 16 {
			idxVar := fmt.Sprintf("nsgo_i%d", depth)
			lines := []string{fmt.Sprintf("%sfor (int %s = 0; %s < %d; %s++) {", indent, idxVar, idxVar, t.Length, idxVar)}
			lines = append(lines, w.emitInitTarget(indent+"\t", fmt.Sprintf("%s[%s]", target, idxVar), t.Sub[0], depth+1)...)
			lines = append(lines, indent+"}")
			return lines
		}
		var lines []string
		for i := range t.Length {
			lines = append(lines, w.emitInitTarget(indent, fmt.Sprintf("%s[%d]", target, i), t.Sub[0], depth+1)...)
		}
		return lines
	case shaderir.Struct:
		if hasLargeArray(t) {
			var lines []string
			for i, f := range t.Sub {
				lines = append(lines, w.emitInitTarget(indent, fmt.Sprintf("%s.M%d", target, i), f, depth)...)
			}
			return lines
		}
		return []string{fmt.Sprintf("%s%s = %s;", indent, target, w.zeroExpr(t))}
	default:
		return []string{fmt.Sprintf("%s%s = %s;", indent, target, w.zeroExpr(t))}
	}
}

func (w *pipeWriter) emitInitLocal(indent, name string, t shaderir.Type, decl bool) []string {
	if t.Main == shaderir.None {
		return nil
	}
	if decl {
		qual := w.precisePrefix(t)
		if t.Main == shaderir.Array || (t.Main == shaderir.Struct && hasLargeArray(t)) {
			lines := []string{fmt.Sprintf("%s%s%s;", indent, qual, w.declVar(t, name))}
			return append(lines, w.emitInitTarget(indent, name, t, 0)...)
		}
		return []string{fmt.Sprintf("%s%s%s = %s;", indent, qual, w.declVar(t, name), w.zeroExpr(t))}
	}
	return w.emitInitTarget(indent, name, t, 0)
}

func (w *pipeWriter) texType(texIdx int) shaderir.BasicType {
	if texIdx >= 0 && texIdx < len(w.p.Bindings) {
		return w.p.Bindings[texIdx].Type.Main
	}
	return shaderir.Texture2D
}

func (w *pipeWriter) registerSamplerPair(texIdx, sampIdx int, comparison bool) string {
	key := [2]int{texIdx, sampIdx}
	if name, ok := w.pairByKey[key]; ok {
		return name
	}
	unit := uint32(len(w.samplerPairs))
	name := fmt.Sprintf("S_t%d_s%d", texIdx, sampIdx)
	if sampIdx < 0 {
		name = fmt.Sprintf("S_t%d_raw", texIdx)
	}
	if w.pairByKey == nil {
		w.pairByKey = map[[2]int]string{}
	}
	w.pairByKey[key] = name
	var tg, tb, sg, sb uint32
	var texType shaderir.BasicType
	if texIdx >= 0 && texIdx < len(w.p.Bindings) {
		tg, tb = w.p.Bindings[texIdx].Group, w.p.Bindings[texIdx].Binding
		texType = w.p.Bindings[texIdx].Type.Main
	}
	if sampIdx >= 0 && sampIdx < len(w.p.Bindings) {
		sg, sb = w.p.Bindings[sampIdx].Group, w.p.Bindings[sampIdx].Binding
		if w.p.Bindings[sampIdx].Type.Main == shaderir.SamplerComparison {
			comparison = true
		}
	}
	w.samplerPairs = append(w.samplerPairs, SamplerPair{
		Name:           name,
		Unit:           unit,
		TextureGroup:   tg,
		TextureBinding: tb,
		SamplerGroup:   sg,
		SamplerBinding: sb,
		HasSampler:     sampIdx >= 0,
		TextureType:    texType,
		Comparison:     comparison,
	})
	return name
}

func (w *pipeWriter) writeFuncSpec(out *strings.Builder, spec fnSpec) {
	f := spec.fn
	if f.Return.Main == shaderir.None {
		out.WriteString("void")
	} else if f.Return.Main == shaderir.Array {
		base, dims := w.arrayBaseAndDims(f.Return)
		out.WriteString(base)
		out.WriteString(dims)
	} else {
		out.WriteString(w.typeStr(f.Return))
	}
	out.WriteByte(' ')
	out.WriteString(spec.name)
	out.WriteByte('(')
	first := true
	for i, pt := range f.InParams {
		if isHandleType(pt) {
			continue
		}
		if !first {
			out.WriteString(", ")
		}
		first = false
		if pt.IsPtr() {
			out.WriteString("inout ")
			w.writeDeclVarPrefix(out, pt.Deref(), "l", i)
		} else {
			w.writeDeclVarPrefix(out, pt, "l", i)
		}
	}
	out.WriteString(") {\n")
	prev := w.opaqueLocals
	w.opaqueLocals = spec.opaqueLocals
	w.writeBlock(out, f.Block, f.Block, 1, "helper", &f)
	w.opaqueLocals = prev
	out.WriteString("}\n\n")
}

const (
	// vertexExit takes the position from WebGPU's clip space to OpenGL's, in every place a vertex stage returns.
	vertexExit = "gl_Position = vec4(gl_Position.x, " + RowsUniform + " < 0 ? -gl_Position.y : gl_Position.y, gl_Position.z * 2.0 - gl_Position.w, gl_Position.w);"
	// fragmentPosition is @builtin(position), whose y counts from the target's top.
	fragmentPosition = "vec4(gl_FragCoord.x, " + RowsUniform + " > 0 ? float(" + RowsUniform + ") - gl_FragCoord.y : gl_FragCoord.y, gl_FragCoord.zw)"
)

func (w *pipeWriter) writeVertex(out *strings.Builder) {
	prev := w.opaqueLocals
	w.opaqueLocals = w.vertexOpaque
	out.WriteString("void main() {\n")
	w.writeBlock(out, w.p.VertexFunc.Block, w.p.VertexFunc.Block, 1, "vertex", nil)
	out.WriteString("\t" + vertexExit + "\n}\n\n")
	w.opaqueLocals = prev
}

func (w *pipeWriter) writeFragment(out *strings.Builder) {
	prev := w.opaqueLocals
	w.opaqueLocals = w.fragmentOpaque
	out.WriteString("void main() {\n")
	w.writeBlock(out, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
	out.WriteString("}\n\n")
	w.opaqueLocals = prev
}

func (w *pipeWriter) writeCompute(out *strings.Builder) {
	prev := w.opaqueLocals
	w.opaqueLocals = w.computeOpaque
	out.WriteString("void main() {\n")
	if w.computeIntImmZero {
		out.WriteString("\tnsgo_zu = uint(gl_NumWorkGroups.x == 0u);\n")
	}
	for _, l := range w.zeroWorkgroups() {
		out.WriteString(l)
		out.WriteByte('\n')
	}
	w.writeBlock(out, w.p.ComputeFunc.Block, w.p.ComputeFunc.Block, 1, "compute", nil)
	out.WriteString("}\n\n")
	w.opaqueLocals = prev
}

// zeroWorkgroups zeroes the workgroup variables before the kernel body runs, as WGSL requires and OpenGL/GLES shared memory does not guarantee: top-level fixed arrays are distributed across the workgroup's invocations, scalar/struct variables are zeroed by invocation 0, and memoryBarrierShared() + barrier() make the zeros visible to every invocation.
func (w *pipeWriter) zeroWorkgroups() []string {
	if len(w.p.Workgroups) == 0 {
		return nil
	}
	ws := w.p.ComputeFunc.WorkgroupSize
	threads := max(ws[0], 1) * max(ws[1], 1) * max(ws[2], 1)
	var lines []string
	var singleLines []string
	for i, wt := range w.p.Workgroups {
		name := fmt.Sprintf("W%d", i)
		if wt.Main == shaderir.Array && wt.Length > 0 && len(wt.Sub) > 0 {
			lines = append(lines, fmt.Sprintf("\tfor (uint nsgo_wi = gl_LocalInvocationIndex; nsgo_wi < %du; nsgo_wi += %du) {", wt.Length, threads))
			lines = append(lines, w.emitInitTarget("\t\t", fmt.Sprintf("%s[nsgo_wi]", name), wt.Sub[0], 0)...)
			lines = append(lines, "\t}")
			continue
		}
		singleLines = append(singleLines, w.emitInitTarget("\t\t", name, wt, 0)...)
	}
	if len(singleLines) > 0 {
		lines = append(lines, "\tif (gl_LocalInvocationIndex == 0u) {")
		lines = append(lines, singleLines...)
		lines = append(lines, "\t}")
	}
	return append(lines, "\tmemoryBarrierShared();", "\tbarrier();")
}

func (w *pipeWriter) localType(top, b *shaderir.Block, idx int, stage string, fn *shaderir.Func) shaderir.Type {
	switch stage {
	case "vertex":
		na := len(w.p.Attributes)
		nv := len(w.p.Varyings)
		switch {
		case idx < na:
			return w.p.Attributes[idx]
		case idx == na:
			return shaderir.Type{Main: shaderir.Vec4}
		case idx < na+nv+1:
			return w.p.Varyings[idx-na-1]
		}
	case "fragment":
		nv := len(w.p.Varyings)
		no := len(w.p.FragmentOutputs)
		switch {
		case idx == 0:
			return shaderir.Type{Main: shaderir.Vec4}
		case idx < nv+1:
			return w.p.Varyings[idx-1]
		case idx < nv+1+no:
			return w.p.FragmentOutputs[idx-nv-1]
		}
	case "helper":
		if fn != nil {
			ni := len(fn.InParams)
			no := len(fn.OutParams)
			if idx < ni {
				return fn.InParams[idx]
			}
			if idx < ni+no {
				return fn.OutParams[idx-ni]
			}
		}
	}
	if t, ok := findBlockLocalType(top, b, idx); ok {
		return t
	}
	return shaderir.Type{}
}

func findBlockLocalType(cur, target *shaderir.Block, idx int) (shaderir.Type, bool) {
	if target != nil {
		if rel := idx - target.LocalVarIndexOffset; rel >= 0 && rel < len(target.LocalVars) {
			return target.LocalVars[rel], true
		}
		if cur == target {
			return shaderir.Type{}, false
		}
	}
	return findBlockLocalTypeSlow(cur, target, idx)
}

func findBlockLocalTypeSlow(cur, target *shaderir.Block, idx int) (shaderir.Type, bool) {
	if cur == nil || !blockContains(cur, target) {
		return shaderir.Type{}, false
	}
	if rel := idx - cur.LocalVarIndexOffset; rel >= 0 && rel < len(cur.LocalVars) {
		return cur.LocalVars[rel], true
	}
	if cur == target {
		return shaderir.Type{}, false
	}
	for _, s := range cur.Stmts {
		for _, child := range s.Blocks {
			if t, ok := findBlockLocalTypeSlow(child, target, idx); ok {
				return t, true
			}
		}
	}
	return shaderir.Type{}, false
}

func blockContains(cur, target *shaderir.Block) bool {
	if cur == target {
		return true
	}
	for _, s := range cur.Stmts {
		for _, child := range s.Blocks {
			if blockContains(child, target) {
				return true
			}
		}
	}
	return false
}

func (w *pipeWriter) localName(stage string, idx int) string {
	switch stage {
	case "vertex":
		na := len(w.p.Attributes)
		nv := len(w.p.Varyings)
		switch {
		case idx < na:
			return "a" + strconv.Itoa(idx)
		case idx == na:
			return "gl_Position"
		case idx < na+nv+1:
			return "v" + strconv.Itoa(idx-na-1)
		}
	case "fragment":
		nv := len(w.p.Varyings)
		no := len(w.p.FragmentOutputs)
		switch {
		case idx == 0:
			return fragmentPosition
		case idx < nv+1:
			return "v" + strconv.Itoa(idx-1)
		case idx-nv-1 == w.p.FragDepthOutput():
			return "gl_FragDepth"
		case idx < nv+1+no:
			return "fragColor" + strconv.Itoa(idx-nv-1)
		}
	}
	return "l" + strconv.Itoa(idx)
}

func (w *pipeWriter) lvalueType(top, b *shaderir.Block, e shaderir.Expr, stage string, fn *shaderir.Func) (shaderir.Type, bool) {
	switch e.Type {
	case shaderir.LocalVariable:
		t := w.localType(top, b, e.Index, stage, fn)
		if t.IsPtr() {
			t = t.Deref()
		}
		return t, t.Main != shaderir.None
	case shaderir.PrivateVariable:
		if e.Index >= 0 && e.Index < len(w.p.Privates) {
			return w.p.Privates[e.Index], true
		}
	case shaderir.WorkgroupVariable:
		if e.Index >= 0 && e.Index < len(w.p.Workgroups) {
			return w.p.Workgroups[e.Index], true
		}
	case shaderir.BindingVariable:
		if e.Index >= 0 && e.Index < len(w.p.Bindings) {
			return w.p.Bindings[e.Index].Type, true
		}
	case shaderir.Index:
		if len(e.Exprs) >= 1 {
			bt, ok := w.lvalueType(top, b, e.Exprs[0], stage, fn)
			if !ok {
				return shaderir.Type{}, false
			}
			if bt.Main == shaderir.Array && len(bt.Sub) > 0 {
				return bt.Sub[0], true
			}
		}
	case shaderir.FieldSelector:
		if len(e.Exprs) >= 2 && e.Exprs[1].Type == shaderir.StructMember {
			bt, ok := w.lvalueType(top, b, e.Exprs[0], stage, fn)
			if ok && bt.Main == shaderir.Struct && e.Exprs[1].Index >= 0 && e.Exprs[1].Index < len(bt.Sub) {
				return bt.Sub[e.Exprs[1].Index], true
			}
		}
	}
	return shaderir.Type{}, false
}

func lvalueHasIndex(e shaderir.Expr) bool {
	switch e.Type {
	case shaderir.Index:
		return true
	case shaderir.FieldSelector:
		return len(e.Exprs) >= 1 && lvalueHasIndex(e.Exprs[0])
	}
	return false
}

func (w *pipeWriter) emitCopyTarget(indent, dst, src string, t shaderir.Type, depth int) []string {
	switch t.Main {
	case shaderir.Struct:
		var lines []string
		for i, f := range t.Sub {
			lines = append(lines, w.emitCopyTarget(indent, fmt.Sprintf("%s.M%d", dst, i), fmt.Sprintf("%s.M%d", src, i), f, depth)...)
		}
		return lines
	case shaderir.Array:
		if len(t.Sub) == 0 || t.Length == 0 {
			return nil
		}
		if t.Length > 16 {
			idxVar := fmt.Sprintf("nsgo_ci%d", depth)
			lines := []string{fmt.Sprintf("%sfor (int %s = 0; %s < %d; %s++) {", indent, idxVar, idxVar, t.Length, idxVar)}
			lines = append(lines, w.emitCopyTarget(indent+"\t", fmt.Sprintf("%s[%s]", dst, idxVar), fmt.Sprintf("%s[%s]", src, idxVar), t.Sub[0], depth+1)...)
			lines = append(lines, indent+"}")
			return lines
		}
		var lines []string
		for i := range t.Length {
			lines = append(lines, w.emitCopyTarget(indent, fmt.Sprintf("%s[%d]", dst, i), fmt.Sprintf("%s[%d]", src, i), t.Sub[0], depth)...)
		}
		return lines
	default:
		return []string{fmt.Sprintf("%s%s = %s;", indent, dst, src)}
	}
}

func writeGLSLConstLit(out *strings.Builder, c shaderir.Const, unsigned bool) {
	switch c.Kind() {
	case shaderir.ConstBool:
		if c.Bool() {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case shaderir.ConstInt:
		var buf [24]byte
		if unsigned {
			// A loop steps a uint down by a negative constant, which wraps.
			v, _ := c.Uint64()
			out.Write(strconv.AppendUint(buf[:0], uint64(uint32(v)), 10))
			out.WriteByte('u')
		} else {
			v, _ := c.Int64()
			out.Write(strconv.AppendInt(buf[:0], v, 10))
		}
	case shaderir.ConstFloat:
		f := c.Float64()
		var buf [48]byte
		b := strconv.AppendFloat(buf[:0], f, 'g', -1, 64)
		out.Write(b)
		hasDotOrExp := false
		for _, ch := range b {
			if ch == '.' || ch == 'e' || ch == 'E' {
				hasDotOrExp = true
				break
			}
		}
		if !hasDotOrExp {
			out.WriteString(".0")
		}
	default:
		out.WriteByte('0')
	}
}

func writeLines(out *strings.Builder, lines []string) {
	for _, l := range lines {
		out.WriteString(l)
		out.WriteByte('\n')
	}
}

func (w *pipeWriter) writeZeroExpr(out *strings.Builder, t shaderir.Type) {
	switch t.Main {
	case shaderir.Bool:
		out.WriteString("false")
	case shaderir.Int, shaderir.AtomicInt:
		out.WriteByte('0')
	case shaderir.Uint, shaderir.AtomicUint:
		out.WriteString("0u")
	case shaderir.Float:
		out.WriteString("0.0")
	case shaderir.Vec2:
		out.WriteString("vec2(0.0)")
	case shaderir.Vec3:
		out.WriteString("vec3(0.0)")
	case shaderir.Vec4:
		out.WriteString("vec4(0.0)")
	case shaderir.IVec2:
		out.WriteString("ivec2(0)")
	case shaderir.IVec3:
		out.WriteString("ivec3(0)")
	case shaderir.IVec4:
		out.WriteString("ivec4(0)")
	case shaderir.UVec2:
		out.WriteString("uvec2(0u)")
	case shaderir.UVec3:
		out.WriteString("uvec3(0u)")
	case shaderir.UVec4:
		out.WriteString("uvec4(0u)")
	case shaderir.Mat2, shaderir.Mat3, shaderir.Mat4,
		shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3x2,
		shaderir.Mat3x4, shaderir.Mat4x2, shaderir.Mat4x3:
		out.WriteString(basicTypeString(t.Main))
		out.WriteString("(0.0)")
	case shaderir.Struct:
		out.WriteString(w.structName(t))
		out.WriteByte('(')
		for i, f := range t.Sub {
			if i > 0 {
				out.WriteString(", ")
			}
			w.writeZeroExpr(out, f)
		}
		out.WriteByte(')')
	case shaderir.Array:
		out.WriteString(w.zeroExpr(t))
	default:
		out.WriteByte('0')
	}
}

func (w *pipeWriter) writeBlock(out *strings.Builder, top, b *shaderir.Block, level int, stage string, fn *shaderir.Func) {
	if b == nil {
		return
	}
	indent := indentTabs(level)
	for i, lt := range b.LocalVars {
		if lt.Main != shaderir.None && !isHandleType(lt) {
			if lt.Main == shaderir.Array || (lt.Main == shaderir.Struct && hasLargeArray(lt)) {
				writeLines(out, w.emitInitLocal(indent, "l"+strconv.Itoa(b.LocalVarIndexOffset+i), lt, true))
			} else {
				out.WriteString(indent)
				out.WriteString(w.precisePrefix(lt))
				w.writeDeclVarPrefix(out, lt, "l", b.LocalVarIndexOffset+i)
				out.WriteString(" = ")
				w.writeZeroExpr(out, lt)
				out.WriteString(";\n")
			}
		}
	}
	for si := range b.Stmts {
		s := &b.Stmts[si]
		switch s.Type {
		case shaderir.ExprStmt:
			if s.Exprs[0].Type == shaderir.Call && len(s.Exprs[0].Exprs) >= 4 && s.Exprs[0].Exprs[0].BuiltinFunc == shaderir.AtomicCompareExchangeWeak {
				call := &s.Exprs[0]
				out.WriteString(indent)
				out.WriteString("atomicCompSwap(")
				w.writeExpr(out, &call.Exprs[1], stage)
				out.WriteString(", ")
				w.writeExpr(out, &call.Exprs[2], stage)
				out.WriteString(", ")
				w.writeExpr(out, &call.Exprs[3], stage)
				out.WriteString(");\n")
				break
			}
			out.WriteString(indent)
			w.writeExpr(out, &s.Exprs[0], stage)
			out.WriteString(";\n")
		case shaderir.BlockStmt:
			out.WriteString(indent)
			out.WriteString("{\n")
			w.writeBlock(out, top, s.Blocks[0], level+1, stage, fn)
			out.WriteString(indent)
			out.WriteString("}\n")
		case shaderir.Assign:
			if lhs := &s.Exprs[0]; lhs.Type == shaderir.LocalVariable {
				if lt := w.localType(top, b, lhs.Index, stage, fn); isHandleType(lt) {
					break
				}
			}
			if s.Exprs[1].Type == shaderir.Call && len(s.Exprs[1].Exprs) >= 4 && s.Exprs[1].Exprs[0].BuiltinFunc == shaderir.AtomicCompareExchangeWeak {
				call := &s.Exprs[1]
				scalar := shaderir.Int
				scalarStr := "int"
				if w.isAtomicUint(*call) {
					scalar = shaderir.Uint
					scalarStr = "uint"
				}
				resName := w.typeStr(shaderir.AtomicCompareExchangeResultType(scalar))
				out.WriteString(indent)
				out.WriteString("{\n")
				out.WriteString(indent)
				out.WriteByte('\t')
				out.WriteString(scalarStr)
				out.WriteString(" nsgo_cmp = ")
				w.writeExpr(out, &call.Exprs[2], stage)
				out.WriteString(";\n")
				out.WriteString(indent)
				out.WriteByte('\t')
				out.WriteString(scalarStr)
				out.WriteString(" nsgo_orig = atomicCompSwap(")
				w.writeExpr(out, &call.Exprs[1], stage)
				out.WriteString(", nsgo_cmp, ")
				w.writeExpr(out, &call.Exprs[3], stage)
				out.WriteString(");\n")
				out.WriteString(indent)
				out.WriteByte('\t')
				w.writeExpr(out, &s.Exprs[0], stage)
				out.WriteString(" = ")
				out.WriteString(resName)
				out.WriteString("(nsgo_orig, nsgo_orig == nsgo_cmp);\n")
				out.WriteString(indent)
				out.WriteString("}\n")
				break
			}
			if lhs := s.Exprs[0]; lvalueHasIndex(lhs) {
				if lt, ok := w.lvalueType(top, b, lhs, stage, fn); ok && (lt.Main == shaderir.Struct || lt.Main == shaderir.Array) {
					rhs := w.emitExpr(s.Exprs[1], stage)
					out.WriteString(indent)
					out.WriteString("{\n")
					if lhs.Type == shaderir.Index {
						out.WriteString(indent)
						out.WriteString("\tuint nsgo_idx = uint(")
						w.writeExpr(out, &lhs.Exprs[1], stage)
						out.WriteString(");\n")
						out.WriteString(indent)
						out.WriteByte('\t')
						out.WriteString(w.precisePrefix(lt))
						out.WriteString(w.declVar(lt, "nsgo_val"))
						out.WriteString(" = ")
						out.WriteString(rhs)
						out.WriteString(";\n")
						dst := "(" + w.emitExpr(lhs.Exprs[0], stage) + ")[nsgo_idx]"
						writeLines(out, w.emitCopyTarget(indent+"\t", dst, "nsgo_val", lt, 0))
					} else {
						out.WriteString(indent)
						out.WriteByte('\t')
						out.WriteString(w.precisePrefix(lt))
						out.WriteString(w.declVar(lt, "nsgo_val"))
						out.WriteString(" = ")
						out.WriteString(rhs)
						out.WriteString(";\n")
						dst := w.emitExpr(lhs, stage)
						writeLines(out, w.emitCopyTarget(indent+"\t", dst, "nsgo_val", lt, 0))
					}
					out.WriteString(indent)
					out.WriteString("}\n")
					break
				}
			}
			out.WriteString(indent)
			w.writeExpr(out, &s.Exprs[0], stage)
			out.WriteString(" = ")
			w.writeExpr(out, &s.Exprs[1], stage)
			out.WriteString(";\n")
		case shaderir.Init:
			if t := w.localType(top, b, s.InitIndex, stage, fn); t.Main != shaderir.None && !isHandleType(t) {
				if t.Main == shaderir.Array || (t.Main == shaderir.Struct && hasLargeArray(t)) {
					writeLines(out, w.emitInitLocal(indent, w.localName(stage, s.InitIndex), t, false))
				} else {
					out.WriteString(indent)
					w.writeLocalName(out, stage, s.InitIndex)
					out.WriteString(" = ")
					w.writeZeroExpr(out, t)
					out.WriteString(";\n")
				}
			}
		case shaderir.If:
			out.WriteString(indent)
			out.WriteString("if (")
			w.writeExpr(out, &s.Exprs[0], stage)
			out.WriteString(") {\n")
			w.writeBlock(out, top, s.Blocks[0], level+1, stage, fn)
			if len(s.Blocks) > 1 {
				out.WriteString(indent)
				out.WriteString("} else {\n")
				w.writeBlock(out, top, s.Blocks[1], level+1, stage, fn)
			}
			out.WriteString(indent)
			out.WriteString("}\n")
		case shaderir.For:
			if s.IsForeverLoop() {
				out.WriteString(indent)
				out.WriteString("for (;;) {\n")
				w.writeBlock(out, top, s.Blocks[0], level+1, stage, fn)
				out.WriteString(indent)
				out.WriteString("}\n")
				break
			}
			out.WriteString(indent)
			out.WriteString("for (")
			out.WriteString(w.typeStr(s.ForVarType))
			out.WriteByte(' ')
			w.writeLocalName(out, stage, s.ForVarIndex)
			out.WriteString(" = ")
			if len(s.Exprs) >= 2 {
				w.writeExpr(out, &s.Exprs[0], stage)
			} else {
				writeGLSLConstLit(out, s.ForInit, s.ForVarType.Main == shaderir.Uint)
			}
			out.WriteString("; ")
			w.writeLocalName(out, stage, s.ForVarIndex)
			out.WriteByte(' ')
			out.WriteString(opString(s.ForOp))
			out.WriteByte(' ')
			if len(s.Exprs) >= 2 {
				w.writeExpr(out, &s.Exprs[1], stage)
			} else {
				writeGLSLConstLit(out, s.ForEnd, s.ForVarType.Main == shaderir.Uint)
			}
			out.WriteString("; ")
			w.writeLocalName(out, stage, s.ForVarIndex)
			out.WriteString(" += ")
			writeGLSLConstLit(out, s.ForDelta, s.ForVarType.Main == shaderir.Uint)
			out.WriteString(") {\n")
			w.writeBlock(out, top, s.Blocks[0], level+1, stage, fn)
			out.WriteString(indent)
			out.WriteString("}\n")
		case shaderir.Continue:
			out.WriteString(indent)
			out.WriteString("continue;\n")
		case shaderir.Break:
			out.WriteString(indent)
			out.WriteString("break;\n")
		case shaderir.Return:
			switch stage {
			case "vertex":
				out.WriteString(indent)
				out.WriteString(vertexExit + "\n")
				out.WriteString(indent)
				out.WriteString("return;\n")
			case "fragment":
				if len(s.Exprs) > 0 {
					out.WriteString(indent)
					out.WriteString("fragColor = ")
					w.writeExpr(out, &s.Exprs[0], stage)
					out.WriteString(";\n")
				}
				out.WriteString(indent)
				out.WriteString("return;\n")
			default:
				if len(s.Exprs) == 0 {
					out.WriteString(indent)
					out.WriteString("return;\n")
				} else {
					out.WriteString(indent)
					out.WriteString("return ")
					w.writeExpr(out, &s.Exprs[0], stage)
					out.WriteString(";\n")
				}
			}
		case shaderir.Discard:
			out.WriteString(indent)
			out.WriteString("discard;\n")
		}
	}
}

func (w *pipeWriter) emitExpr(e shaderir.Expr, stage string) string {
	var sb strings.Builder
	w.writeExpr(&sb, &e, stage)
	return sb.String()
}

func (w *pipeWriter) writeExpr(out *strings.Builder, e *shaderir.Expr, stage string) {
	switch e.Type {
	case shaderir.NumberExpr:
		writeGLSLConstLit(out, e.Const, e.Unsigned)
	case shaderir.LocalVariable:
		w.writeLocalName(out, stage, e.Index)
	case shaderir.BindingVariable:
		out.WriteByte('B')
		writeInt(out, e.Index)
	case shaderir.PrivateVariable:
		out.WriteByte('P')
		writeInt(out, e.Index)
	case shaderir.WorkgroupVariable:
		out.WriteByte('W')
		writeInt(out, e.Index)
	case shaderir.BuiltinInput:
		switch shaderir.StageBuiltin(e.Index) {
		case shaderir.BuiltinVertexIndex:
			if w.version == GLSLVersionES300 || w.version == GLSLVersionES310 {
				w.usesDrawBase = true
				out.WriteString("(uint(gl_VertexID) + nsgo_base.x)")
				return
			}
			out.WriteString("uint(gl_VertexID)")
		case shaderir.BuiltinInstanceIndex:
			w.usesDrawBase = true
			out.WriteString("(uint(gl_InstanceID) + nsgo_base.y)")
		case shaderir.BuiltinFrontFacing:
			out.WriteString("gl_FrontFacing")
		case shaderir.BuiltinPosition:
			out.WriteString(fragmentPosition)
		case shaderir.BuiltinGlobalInvocationID:
			out.WriteString("gl_GlobalInvocationID")
		case shaderir.BuiltinLocalInvocationID:
			out.WriteString("gl_LocalInvocationID")
		case shaderir.BuiltinWorkgroupID:
			out.WriteString("gl_WorkGroupID")
		case shaderir.BuiltinNumWorkgroups:
			out.WriteString("gl_NumWorkGroups")
		case shaderir.BuiltinLocalInvocationIndex:
			out.WriteString("gl_LocalInvocationIndex")
		}
	case shaderir.StructConstruct:
		if len(e.Exprs) == 0 {
			w.writeZeroExpr(out, *e.StructType)
			return
		}
		out.WriteString(w.typeStr(*e.StructType))
		out.WriteByte('(')
		for i := range e.Exprs {
			if i > 0 {
				out.WriteString(", ")
			}
			w.writeExpr(out, &e.Exprs[i], stage)
		}
		out.WriteByte(')')
	case shaderir.Unary:
		out.WriteByte('(')
		out.WriteString(opString(e.Op))
		w.writeExpr(out, &e.Exprs[0], stage)
		out.WriteByte(')')
	case shaderir.Binary:
		if w.computeIntImmZero && (e.Op == shaderir.Add || e.Op == shaderir.Sub) {
			lhs, rhs := &e.Exprs[0], &e.Exprs[1]
			lhsInt := lhs.Type == shaderir.NumberExpr && lhs.Const.Kind() == shaderir.ConstInt
			rhsInt := rhs.Type == shaderir.NumberExpr && rhs.Const.Kind() == shaderir.ConstInt
			if lhsInt != rhsInt {
				if rhsInt {
					z := "int(nsgo_zu)"
					if rhs.Unsigned {
						z = "nsgo_zu"
					}
					out.WriteByte('(')
					w.writeExpr(out, lhs, stage)
					out.WriteByte(' ')
					out.WriteString(opString(e.Op))
					out.WriteString(" (")
					w.writeExpr(out, rhs, stage)
					out.WriteString(" + ")
					out.WriteString(z)
					out.WriteString("))")
					return
				}
				z := "int(nsgo_zu)"
				if lhs.Unsigned {
					z = "nsgo_zu"
				}
				out.WriteString("((")
				w.writeExpr(out, lhs, stage)
				out.WriteString(" + ")
				out.WriteString(z)
				out.WriteString(") ")
				out.WriteString(opString(e.Op))
				out.WriteByte(' ')
				w.writeExpr(out, rhs, stage)
				out.WriteByte(')')
				return
			}
		}
		out.WriteByte('(')
		w.writeExpr(out, &e.Exprs[0], stage)
		out.WriteByte(' ')
		out.WriteString(opString(e.Op))
		out.WriteByte(' ')
		w.writeExpr(out, &e.Exprs[1], stage)
		out.WriteByte(')')
	case shaderir.Selection:
		out.WriteString("((")
		w.writeExpr(out, &e.Exprs[0], stage)
		out.WriteString(") ? (")
		w.writeExpr(out, &e.Exprs[1], stage)
		out.WriteString(") : (")
		w.writeExpr(out, &e.Exprs[2], stage)
		out.WriteString("))")
	case shaderir.FieldSelector:
		out.WriteByte('(')
		w.writeExpr(out, &e.Exprs[0], stage)
		switch m := &e.Exprs[1]; m.Type {
		case shaderir.SwizzlingExpr:
			out.WriteString(").")
			out.WriteString(m.Swizzling)
		case shaderir.StructMember:
			out.WriteString(").M")
			writeInt(out, m.Index)
		default:
			out.WriteByte(')')
		}
	case shaderir.Index:
		out.WriteByte('(')
		w.writeExpr(out, &e.Exprs[0], stage)
		out.WriteString(")[")
		w.writeExpr(out, &e.Exprs[1], stage)
		out.WriteByte(']')
	case shaderir.Call:
		callee := &e.Exprs[0]
		if callee.Type == shaderir.FunctionExpr {
			fn := w.funcByIndex(callee.Index)
			if fn != nil && w.funcHasHandleParams(fn) {
				var bindings []int
				for i, pt := range fn.InParams {
					if isHandleType(pt) {
						bindings = append(bindings, w.handleIndex(e.Exprs[i+1]))
					}
				}
				out.WriteString(specializedFuncName(callee.Index, bindings))
				out.WriteByte('(')
				first := true
				for i, pt := range fn.InParams {
					if isHandleType(pt) {
						continue
					}
					if !first {
						out.WriteString(", ")
					}
					first = false
					w.writeExpr(out, &e.Exprs[i+1], stage)
				}
				out.WriteByte(')')
				return
			}
			out.WriteByte('F')
			writeInt(out, callee.Index)
			out.WriteByte('(')
			for i := 1; i < len(e.Exprs); i++ {
				if i > 1 {
					out.WriteString(", ")
				}
				w.writeExpr(out, &e.Exprs[i], stage)
			}
			out.WriteByte(')')
			return
		}
		switch callee.BuiltinFunc {
		case shaderir.TextureSample:
			texIdx := w.handleIndex(e.Exprs[1])
			sampIdx := w.handleIndex(e.Exprs[2])
			comb := w.registerSamplerPair(texIdx, sampIdx, false)
			if w.texType(texIdx) == shaderir.Texture2DArray && len(e.Exprs) >= 5 {
				out.WriteString("texture(")
				out.WriteString(comb)
				out.WriteString(", vec3(")
				w.writeExpr(out, &e.Exprs[3], stage)
				out.WriteString(", float(")
				w.writeExpr(out, &e.Exprs[4], stage)
				out.WriteString(")))")
				return
			}
			suffix := ""
			if texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Type.Main == shaderir.TextureDepth2D {
				suffix = ".r"
			}
			if len(e.Exprs) >= 5 {
				out.WriteString("textureOffset(")
				out.WriteString(comb)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[3], stage)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[4], stage)
				out.WriteByte(')')
				out.WriteString(suffix)
				return
			}
			out.WriteString("texture(")
			out.WriteString(comb)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], stage)
			out.WriteByte(')')
			out.WriteString(suffix)
		case shaderir.TextureSampleLevel:
			texIdx := w.handleIndex(e.Exprs[1])
			comb := w.registerSamplerPair(texIdx, w.handleIndex(e.Exprs[2]), false)
			if w.texType(texIdx) == shaderir.Texture2DArray && len(e.Exprs) >= 6 {
				out.WriteString("textureLod(")
				out.WriteString(comb)
				out.WriteString(", vec3(")
				w.writeExpr(out, &e.Exprs[3], stage)
				out.WriteString(", float(")
				w.writeExpr(out, &e.Exprs[4], stage)
				out.WriteString(")), ")
				w.writeExpr(out, &e.Exprs[5], stage)
				out.WriteByte(')')
				return
			}
			isDepth := texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Type.Main == shaderir.TextureDepth2D
			if len(e.Exprs) >= 6 {
				out.WriteString("textureLodOffset(")
			} else {
				out.WriteString("textureLod(")
			}
			out.WriteString(comb)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], stage)
			out.WriteString(", ")
			if isDepth {
				out.WriteString("float(")
				w.writeExpr(out, &e.Exprs[4], stage)
				out.WriteByte(')')
			} else {
				w.writeExpr(out, &e.Exprs[4], stage)
			}
			if len(e.Exprs) >= 6 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], stage)
			}
			out.WriteByte(')')
			if isDepth {
				out.WriteString(".r")
			}
		case shaderir.TextureSampleBias:
			texIdx := w.handleIndex(e.Exprs[1])
			comb := w.registerSamplerPair(texIdx, w.handleIndex(e.Exprs[2]), false)
			if w.texType(texIdx) == shaderir.Texture2DArray && len(e.Exprs) >= 6 {
				out.WriteString("texture(")
				out.WriteString(comb)
				out.WriteString(", vec3(")
				w.writeExpr(out, &e.Exprs[3], stage)
				out.WriteString(", float(")
				w.writeExpr(out, &e.Exprs[4], stage)
				out.WriteString(")), ")
				w.writeExpr(out, &e.Exprs[5], stage)
				out.WriteByte(')')
				return
			}
			if len(e.Exprs) >= 6 {
				out.WriteString("textureOffset(")
				out.WriteString(comb)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[3], stage)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], stage)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[4], stage)
				out.WriteByte(')')
				return
			}
			out.WriteString("texture(")
			out.WriteString(comb)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[4], stage)
			out.WriteByte(')')
		case shaderir.TextureSampleGrad:
			texIdx := w.handleIndex(e.Exprs[1])
			comb := w.registerSamplerPair(texIdx, w.handleIndex(e.Exprs[2]), false)
			if w.texType(texIdx) == shaderir.Texture2DArray && len(e.Exprs) >= 7 {
				out.WriteString("textureGrad(")
				out.WriteString(comb)
				out.WriteString(", vec3(")
				w.writeExpr(out, &e.Exprs[3], stage)
				out.WriteString(", float(")
				w.writeExpr(out, &e.Exprs[4], stage)
				out.WriteString(")), ")
				w.writeExpr(out, &e.Exprs[5], stage)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[6], stage)
				out.WriteByte(')')
				return
			}
			if len(e.Exprs) >= 7 {
				out.WriteString("textureGradOffset(")
			} else {
				out.WriteString("textureGrad(")
			}
			out.WriteString(comb)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[4], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[5], stage)
			if len(e.Exprs) >= 7 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[6], stage)
			}
			out.WriteByte(')')
		case shaderir.TextureSampleCompare:
			comb := w.registerSamplerPair(w.handleIndex(e.Exprs[1]), w.handleIndex(e.Exprs[2]), true)
			if len(e.Exprs) >= 6 {
				out.WriteString("textureOffset(")
			} else {
				out.WriteString("texture(")
			}
			out.WriteString(comb)
			out.WriteString(", vec3(")
			w.writeExpr(out, &e.Exprs[3], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[4], stage)
			out.WriteByte(')')
			if len(e.Exprs) >= 6 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], stage)
			}
			out.WriteByte(')')
		case shaderir.TextureSampleCompareLevel:
			comb := w.registerSamplerPair(w.handleIndex(e.Exprs[1]), w.handleIndex(e.Exprs[2]), true)
			if len(e.Exprs) >= 6 {
				out.WriteString("textureGradOffset(")
			} else {
				out.WriteString("textureGrad(")
			}
			out.WriteString(comb)
			out.WriteString(", vec3(")
			w.writeExpr(out, &e.Exprs[3], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[4], stage)
			out.WriteString("), vec2(0.0), vec2(0.0)")
			if len(e.Exprs) >= 6 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], stage)
			}
			out.WriteByte(')')
		case shaderir.TextureLoad:
			texIdx := w.handleIndex(e.Exprs[1])
			if texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Kind == shaderir.BindingStorageTexture {
				out.WriteString("imageLoad(B")
				writeInt(out, texIdx)
				out.WriteString(", ")
				out.WriteString(w.storageCoordType(texIdx))
				out.WriteByte('(')
				w.writeExpr(out, &e.Exprs[2], stage)
				out.WriteString("))")
				return
			}
			comb := w.registerSamplerPair(texIdx, -1, false)
			out.WriteString("texelFetch(")
			out.WriteString(comb)
			if w.texType(texIdx) == shaderir.Texture2DArray && len(e.Exprs) >= 5 {
				out.WriteString(", ivec3(")
				w.writeExpr(out, &e.Exprs[2], stage)
				out.WriteString(", int(")
				w.writeExpr(out, &e.Exprs[3], stage)
				out.WriteString(")), int(")
				w.writeExpr(out, &e.Exprs[4], stage)
				out.WriteString("))")
				return
			}
			if w.texType(texIdx) == shaderir.Texture3D {
				out.WriteString(", ivec3(")
			} else {
				out.WriteString(", ivec2(")
			}
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteString("), int(")
			w.writeExpr(out, &e.Exprs[3], stage)
			out.WriteString("))")
			if texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Type.Main == shaderir.TextureDepth2D {
				out.WriteString(".r")
			}
		case shaderir.TextureDimensions:
			texIdx := w.handleIndex(e.Exprs[1])
			if texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Kind == shaderir.BindingStorageTexture {
				if w.p.Bindings[texIdx].Type.Main == shaderir.TextureStorage3D {
					out.WriteString("uvec3(imageSize(B")
				} else {
					out.WriteString("uvec2(imageSize(B")
				}
				writeInt(out, texIdx)
				out.WriteString("))")
				return
			}
			comb := w.registerSamplerPair(texIdx, -1, false)
			writeLod := func() {
				if len(e.Exprs) >= 3 {
					out.WriteString("int(")
					w.writeExpr(out, &e.Exprs[2], stage)
					out.WriteByte(')')
				} else {
					out.WriteByte('0')
				}
			}
			switch w.texType(texIdx) {
			case shaderir.Texture3D:
				out.WriteString("uvec3(textureSize(")
				out.WriteString(comb)
				out.WriteString(", ")
				writeLod()
				out.WriteString("))")
			case shaderir.Texture2DArray:
				out.WriteString("uvec2(textureSize(")
				out.WriteString(comb)
				out.WriteString(", ")
				writeLod()
				out.WriteString(").xy)")
			case shaderir.TextureMultisampled2D:
				out.WriteString("uvec2(textureSize(")
				out.WriteString(comb)
				out.WriteString("))")
			default:
				out.WriteString("uvec2(textureSize(")
				out.WriteString(comb)
				out.WriteString(", ")
				writeLod()
				out.WriteString("))")
			}
		case shaderir.TextureStore:
			texIdx := w.handleIndex(e.Exprs[1])
			out.WriteString("imageStore(B")
			writeInt(out, texIdx)
			out.WriteString(", ")
			out.WriteString(w.storageCoordType(texIdx))
			out.WriteByte('(')
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[3], stage)
			out.WriteByte(')')
		case shaderir.ArrayLength:
			out.WriteString("uint((")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(").length())")
		case shaderir.WorkgroupBarrier:
			out.WriteString("memoryBarrierShared(); barrier()")
		case shaderir.StorageBarrier:
			out.WriteString("memoryBarrierBuffer(); barrier()")
		case shaderir.AtomicLoad:
			out.WriteString("atomicOr(")
			w.writeExpr(out, &e.Exprs[1], stage)
			if w.isAtomicUint(*e) {
				out.WriteString(", 0u)")
			} else {
				out.WriteString(", 0)")
			}
		case shaderir.AtomicStore:
			out.WriteString("atomicExchange(")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteByte(')')
		case shaderir.AtomicAdd:
			out.WriteString("atomicAdd(")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteByte(')')
		case shaderir.AtomicSub:
			out.WriteString("atomicAdd(")
			w.writeExpr(out, &e.Exprs[1], stage)
			if w.isAtomicUint(*e) {
				out.WriteString(", (0u - (")
				w.writeExpr(out, &e.Exprs[2], stage)
				out.WriteString(")))")
			} else {
				out.WriteString(", -(")
				w.writeExpr(out, &e.Exprs[2], stage)
				out.WriteString("))")
			}
		case shaderir.AtomicMax:
			out.WriteString("atomicMax(")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteByte(')')
		case shaderir.AtomicMin:
			out.WriteString("atomicMin(")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteByte(')')
		case shaderir.AtomicAnd:
			out.WriteString("atomicAnd(")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteByte(')')
		case shaderir.AtomicOr:
			out.WriteString("atomicOr(")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteByte(')')
		case shaderir.AtomicXor:
			out.WriteString("atomicXor(")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteByte(')')
		case shaderir.AtomicExchange:
			out.WriteString("atomicExchange(")
			w.writeExpr(out, &e.Exprs[1], stage)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[2], stage)
			out.WriteByte(')')
		default:
			var cc compileContext
			isDfdy := callee.BuiltinFunc == shaderir.Dfdy || callee.BuiltinFunc == shaderir.DfdyCoarse || callee.BuiltinFunc == shaderir.DfdyFine
			if isDfdy {
				out.WriteByte('(')
			}
			out.WriteString(cc.builtinFuncString(callee.BuiltinFunc))
			out.WriteByte('(')
			for i := 1; i < len(e.Exprs); i++ {
				if i > 1 {
					out.WriteString(", ")
				}
				w.writeExpr(out, &e.Exprs[i], stage)
			}
			out.WriteByte(')')
			if isDfdy {
				out.WriteString(" * (" + RowsUniform + " < 0 ? 1.0 : -1.0))")
			}
		}
	default:
		out.WriteByte('0')
	}
}

func (w *pipeWriter) isAtomicUint(call shaderir.Expr) bool {
	if call.Unsigned {
		return true
	}
	if len(call.Exprs) > 1 {
		if t := w.storageExprType(call.Exprs[1]); t.Main == shaderir.AtomicUint {
			return true
		}
	}
	return false
}

func (w *pipeWriter) storageExprType(e shaderir.Expr) shaderir.Type {
	switch e.Type {
	case shaderir.BindingVariable:
		if e.Index >= 0 && e.Index < len(w.p.Bindings) {
			return w.p.Bindings[e.Index].Type
		}
	case shaderir.WorkgroupVariable:
		if e.Index >= 0 && e.Index < len(w.p.Workgroups) {
			return w.p.Workgroups[e.Index]
		}
	case shaderir.FieldSelector:
		base := w.storageExprType(e.Exprs[0])
		if m := e.Exprs[1]; m.Type == shaderir.StructMember && base.Main == shaderir.Struct && m.Index >= 0 && m.Index < len(base.Sub) {
			return base.Sub[m.Index]
		}
	case shaderir.Index:
		base := w.storageExprType(e.Exprs[0])
		if base.Main == shaderir.Array && len(base.Sub) > 0 {
			return base.Sub[0]
		}
	}
	return shaderir.Type{}
}

func glslConstLit(c shaderir.Const, unsigned bool) string {
	switch c.Kind() {
	case shaderir.ConstBool:
		if c.Bool() {
			return "true"
		}
		return "false"
	case shaderir.ConstInt:
		if unsigned {
			v, _ := c.Uint64()
			return strconv.FormatUint(v, 10) + "u"
		}
		v, _ := c.Int64()
		return strconv.FormatInt(v, 10)
	case shaderir.ConstFloat:
		f := c.Float64()
		s := strconv.FormatFloat(f, 'g', -1, 64)
		if !strings.ContainsAny(s, ".eE") {
			s += ".0"
		}
		return s
	}
	return "0"
}
