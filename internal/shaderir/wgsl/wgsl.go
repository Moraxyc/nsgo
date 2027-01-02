// Package wgsl writes validated WGSL source from a shaderir.Program for the
// WebGPU backend (docs/architecture/gpu.md).
package wgsl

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

// CompilePipeline emits canonical WGSL source for a 3D GPU pipeline program.
func CompilePipeline(p *shaderir.Program) (string, error) {
	if p == nil {
		return "", fmt.Errorf("shaderir/wgsl: nil program")
	}
	if p.UsesRayQuery() {
		return "", fmt.Errorf("shaderir/wgsl: ray queries are not supported on WebGPU")
	}
	src := p
	p = p.WithoutDeadCode()
	w := &writer{
		p:           p,
		src:         src,
		structNames: make(map[string]string, 4),
	}
	if len(p.Funcs) > 0 {
		w.funcsByIndex = make(map[int]*shaderir.Func, len(p.Funcs))
		for i := range p.Funcs {
			w.funcsByIndex[p.Funcs[i].Index] = &p.Funcs[i]
		}
	}
	for i := range p.Bindings {
		w.registerStructs(p.Bindings[i].Type)
	}
	for i := range p.Workgroups {
		w.registerStructs(p.Workgroups[i])
	}
	for i := range p.Privates {
		w.registerStructs(p.Privates[i])
	}

	var body strings.Builder
	body.Grow(1024)
	for _, f := range p.FuncsInCallOrder() {
		w.writeHelper(&body, f)
	}
	if p.VertexFunc.Block != nil {
		w.writeVertex(&body)
	}
	if p.FragmentFunc.Block != nil {
		w.writeFragment(&body)
	}
	if p.ComputeFunc.Block != nil {
		w.writeCompute(&body)
	}

	var out strings.Builder
	out.Grow(body.Len() + 512)
	for i, st := range w.structTypes {
		out.WriteString("struct S")
		writeInt(&out, i)
		out.WriteString(" {\n")
		for j, m := range st.Sub {
			out.WriteString("\tM")
			writeInt(&out, j)
			out.WriteString(": ")
			w.writeType(&out, m)
			out.WriteString(",\n")
		}
		out.WriteString("};\n\n")
	}
	for i, b := range p.Bindings {
		out.WriteString("@group(")
		writeUint(&out, uint64(b.Group))
		out.WriteString(") @binding(")
		writeUint(&out, uint64(b.Binding))
		out.WriteString(") var")
		switch b.Kind {
		case shaderir.BindingUniformBuffer:
			out.WriteString("<uniform> B")
			writeInt(&out, i)
			out.WriteString(": ")
			w.writeType(&out, b.Type)
			out.WriteString(";\n")
		case shaderir.BindingStorageBufferRead:
			out.WriteString("<storage, read> B")
			writeInt(&out, i)
			out.WriteString(": ")
			w.writeType(&out, b.Type)
			out.WriteString(";\n")
		case shaderir.BindingStorageBufferReadWrite:
			out.WriteString("<storage, read_write> B")
			writeInt(&out, i)
			out.WriteString(": ")
			w.writeType(&out, b.Type)
			out.WriteString(";\n")
		case shaderir.BindingStorageTexture:
			dim := "2d"
			if b.Type.Main == shaderir.TextureStorage3D {
				dim = "3d"
			}
			out.WriteString(" B")
			writeInt(&out, i)
			out.WriteString(": texture_storage_")
			out.WriteString(dim)
			out.WriteByte('<')
			out.WriteString(b.StorageFormat.WGSLName())
			out.WriteString(", ")
			out.WriteString(b.StorageAccess.WGSLName())
			out.WriteString(">;\n")
		case shaderir.BindingTexture, shaderir.BindingSampler:
			out.WriteString(" B")
			writeInt(&out, i)
			out.WriteString(": ")
			w.writeType(&out, b.Type)
			out.WriteString(";\n")
		}
	}
	for i, wt := range p.Workgroups {
		out.WriteString("var<workgroup> W")
		writeInt(&out, i)
		out.WriteString(": ")
		w.writeType(&out, wt)
		out.WriteString(";\n")
	}
	for i, pv := range p.Privates {
		out.WriteString("var<private> P")
		writeInt(&out, i)
		out.WriteString(": ")
		w.writeType(&out, pv)
		out.WriteString(";\n")
	}
	out.WriteByte('\n')
	out.WriteString(body.String())
	return strings.TrimSpace(out.String()) + "\n", nil
}

func writeInt(sb *strings.Builder, v int) {
	var buf [20]byte
	sb.Write(strconv.AppendInt(buf[:0], int64(v), 10))
}

func writeUint(sb *strings.Builder, v uint64) {
	var buf [20]byte
	sb.Write(strconv.AppendUint(buf[:0], v, 10))
}

func writeConstLit(sb *strings.Builder, c shaderir.Const, unsigned bool) {
	switch c.Kind() {
	case shaderir.ConstBool:
		if c.Bool() {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case shaderir.ConstInt:
		var buf [24]byte
		if unsigned {
			// A loop steps a uint down by a negative constant, which wraps.
			v, _ := c.Uint64()
			sb.Write(strconv.AppendUint(buf[:0], uint64(uint32(v)), 10))
			sb.WriteByte('u')
		} else {
			v, _ := c.Int64()
			if v == math.MinInt32 {
				// An i suffix needs digits an i32 holds without their sign.
				sb.WriteString("i32(-2147483648)")
				break
			}
			sb.Write(strconv.AppendInt(buf[:0], v, 10))
			sb.WriteByte('i')
		}
	case shaderir.ConstFloat:
		f := c.Float64()
		var buf [32]byte
		b := strconv.AppendFloat(buf[:0], f, 'g', -1, 64)
		sb.Write(b)
		hasDotOrExp := false
		for _, ch := range b {
			if ch == '.' || ch == 'e' || ch == 'E' {
				hasDotOrExp = true
				break
			}
		}
		if !hasDotOrExp {
			sb.WriteString(".0")
		}
		sb.WriteByte('f')
	default:
		sb.WriteByte('0')
	}
}

type writer struct {
	p            *shaderir.Program
	src          *shaderir.Program // p with its dead code
	structNames  map[string]string
	structTypes  []shaderir.Type
	funcsByIndex map[int]*shaderir.Func
	curTop       *shaderir.Block
	curBlock     *shaderir.Block
	curStage     string
	curFunc      *shaderir.Func
}

func (w *writer) LocalType(index int) shaderir.Type {
	return w.localType(w.curTop, w.curBlock, index, w.curStage, w.curFunc)
}

func (w *writer) UniformType(index int) shaderir.Type {
	if index >= 0 && index < len(w.p.Uniforms) {
		return w.p.Uniforms[index]
	}
	return shaderir.Type{}
}

func (w *writer) PrivateType(index int) shaderir.Type {
	if index >= 0 && index < len(w.p.Privates) {
		return w.p.Privates[index]
	}
	return shaderir.Type{}
}

func (w *writer) FuncReturn(index int) shaderir.Type {
	if fn := w.funcsByIndex[index]; fn != nil {
		return fn.Return
	}
	return shaderir.Type{}
}

func (w *writer) BindingType(index int) shaderir.Type {
	if index >= 0 && index < len(w.p.Bindings) {
		return w.p.Bindings[index].Type
	}
	return shaderir.Type{}
}

func (w *writer) WorkgroupType(index int) shaderir.Type {
	if index >= 0 && index < len(w.p.Workgroups) {
		return w.p.Workgroups[index]
	}
	return shaderir.Type{}
}

func (w *writer) registerStructs(t shaderir.Type) {
	switch t.Main {
	case shaderir.Struct:
		w.structName(t)
	case shaderir.Array, shaderir.PtrFunction, shaderir.PtrPrivate:
		if len(t.Sub) > 0 {
			w.registerStructs(t.Sub[0])
		}
	}
}

func (w *writer) structName(t shaderir.Type) string {
	key := t.String()
	if n, ok := w.structNames[key]; ok {
		return n
	}
	for _, f := range t.Sub {
		w.registerStructs(f)
	}
	n := "S" + strconv.Itoa(len(w.structTypes))
	w.structNames[key] = n
	w.structTypes = append(w.structTypes, t)
	return n
}

func (w *writer) writeType(sb *strings.Builder, t shaderir.Type) {
	switch t.Main {
	case shaderir.Array:
		sb.WriteString("array<")
		w.writeType(sb, t.Sub[0])
		if t.Length != 0 {
			sb.WriteString(", ")
			writeInt(sb, t.Length)
		}
		sb.WriteByte('>')
	case shaderir.PtrFunction:
		sb.WriteString("ptr<function, ")
		w.writeType(sb, t.Sub[0])
		sb.WriteByte('>')
	case shaderir.PtrPrivate:
		sb.WriteString("ptr<private, ")
		w.writeType(sb, t.Sub[0])
		sb.WriteByte('>')
	default:
		sb.WriteString(w.typeStr(t))
	}
}

func (w *writer) typeStr(t shaderir.Type) string {
	switch t.Main {
	case shaderir.Bool:
		return "bool"
	case shaderir.Int:
		return "i32"
	case shaderir.Uint:
		return "u32"
	case shaderir.Float:
		return "f32"
	case shaderir.Vec2:
		return "vec2<f32>"
	case shaderir.Vec3:
		return "vec3<f32>"
	case shaderir.Vec4:
		return "vec4<f32>"
	case shaderir.IVec2:
		return "vec2<i32>"
	case shaderir.IVec3:
		return "vec3<i32>"
	case shaderir.IVec4:
		return "vec4<i32>"
	case shaderir.UVec2:
		return "vec2<u32>"
	case shaderir.UVec3:
		return "vec3<u32>"
	case shaderir.UVec4:
		return "vec4<u32>"
	case shaderir.Mat2:
		return "mat2x2<f32>"
	case shaderir.Mat2x3:
		return "mat2x3<f32>"
	case shaderir.Mat2x4:
		return "mat2x4<f32>"
	case shaderir.Mat3x2:
		return "mat3x2<f32>"
	case shaderir.Mat3:
		return "mat3x3<f32>"
	case shaderir.Mat3x4:
		return "mat3x4<f32>"
	case shaderir.Mat4x2:
		return "mat4x2<f32>"
	case shaderir.Mat4x3:
		return "mat4x3<f32>"
	case shaderir.Mat4:
		return "mat4x4<f32>"
	case shaderir.Array:
		if t.Length == 0 {
			return "array<" + w.typeStr(t.Sub[0]) + ">"
		}
		return "array<" + w.typeStr(t.Sub[0]) + ", " + strconv.Itoa(t.Length) + ">"
	case shaderir.Struct:
		return w.structName(t)
	case shaderir.Texture2D, shaderir.Texture:
		return "texture_2d<f32>"
	case shaderir.Texture3D:
		return "texture_3d<f32>"
	case shaderir.TextureCube:
		return "texture_cube<f32>"
	case shaderir.Texture2DArray:
		return "texture_2d_array<f32>"
	case shaderir.TextureDepth2D:
		return "texture_depth_2d"
	case shaderir.TextureMultisampled2D:
		return "texture_multisampled_2d<f32>"
	case shaderir.Sampler:
		return "sampler"
	case shaderir.SamplerComparison:
		return "sampler_comparison"
	case shaderir.AtomicInt:
		return "atomic<i32>"
	case shaderir.AtomicUint:
		return "atomic<u32>"
	case shaderir.PtrFunction:
		return "ptr<function, " + w.typeStr(t.Sub[0]) + ">"
	case shaderir.PtrPrivate:
		return "ptr<private, " + w.typeStr(t.Sub[0]) + ">"
	default:
		return "f32"
	}
}

func (w *writer) writeHelper(sb *strings.Builder, f shaderir.Func) {
	sb.WriteString("fn F")
	writeInt(sb, f.Index)
	sb.WriteByte('(')
	for i, pt := range f.InParams {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteByte('l')
		writeInt(sb, i)
		sb.WriteString(": ")
		w.writeType(sb, pt)
	}
	sb.WriteByte(')')
	if f.Return.Main != shaderir.None {
		sb.WriteString(" -> ")
		w.writeType(sb, f.Return)
	}
	sb.WriteString(" {\n")
	w.writeBlock(sb, f.Block, f.Block, 1, "helper", &f)
	sb.WriteString("}\n\n")
}

func (w *writer) writeStageOut(sb *strings.Builder) {
	sb.WriteString("struct StageOut {\n\t@builtin(position) position: vec4<f32>,\n")
	for i, v := range w.p.Varyings {
		loc := uint32(i)
		interp := ""
		if i < len(w.p.VaryingMeta) {
			loc = w.p.VaryingMeta[i].Location
			if w.p.VaryingMeta[i].Interpolation == shaderir.InterpFlat {
				interp = " @interpolate(flat)"
			}
		}
		sb.WriteString("\t@location(")
		writeUint(sb, uint64(loc))
		sb.WriteByte(')')
		sb.WriteString(interp)
		sb.WriteString(" v")
		writeInt(sb, i)
		sb.WriteString(": ")
		w.writeType(sb, v)
		sb.WriteString(",\n")
	}
	sb.WriteString("};\n\n")
}

func (w *writer) writeVertex(sb *strings.Builder) {
	entry := w.p.VertexEntry
	if entry == "" {
		entry = "vs_main"
	}
	w.writeStageOut(sb)
	sb.WriteString("@vertex fn ")
	sb.WriteString(entry)
	sb.WriteByte('(')
	for i, a := range w.p.Attributes {
		if i > 0 {
			sb.WriteString(", ")
		}
		loc := uint32(i)
		if i < len(w.p.AttributeMeta) {
			loc = w.p.AttributeMeta[i].Location
		}
		sb.WriteString("@location(")
		writeUint(sb, uint64(loc))
		sb.WriteString(") a")
		writeInt(sb, i)
		sb.WriteString(": ")
		w.writeType(sb, a)
	}
	if len(w.p.Attributes) > 0 {
		sb.WriteString(", ")
	}
	sb.WriteString("@builtin(vertex_index) nsgo_vertex_id: u32, @builtin(instance_index) nsgo_instance_id: u32) -> StageOut {\n")
	sb.WriteString("\tvar nsgo_out: StageOut;\n")
	w.writeDeadBindings(sb, w.src.VertexFunc.Block, w.p.VertexFunc.Block)
	w.writeBlock(sb, w.p.VertexFunc.Block, w.p.VertexFunc.Block, 1, "vertex", nil)
	sb.WriteString("\treturn nsgo_out;\n}\n\n")
}

func (w *writer) writeFragment(sb *strings.Builder) {
	entry := w.p.FragmentEntry
	if entry == "" {
		entry = "fs_main"
	}
	if w.p.VertexFunc.Block == nil {
		w.writeStageOut(sb)
	}
	if w.p.FragmentVoid {
		sb.WriteString("@fragment fn ")
		sb.WriteString(entry)
		sb.WriteString("(nsgo_in: StageOut, @builtin(front_facing) nsgo_front_facing: bool) {\n")
		w.writeDeadBindings(sb, w.src.FragmentFunc.Block, w.p.FragmentFunc.Block)
		w.writeBlock(sb, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
		sb.WriteString("}\n\n")
		return
	}
	if len(w.p.FragmentOutputs) > 0 {
		sb.WriteString("struct FragOut {\n")
		depth := w.p.FragDepthOutput()
		for i, ot := range w.p.FragmentOutputs {
			if i == depth {
				sb.WriteString("\t@builtin(frag_depth) c")
				writeInt(sb, i)
				sb.WriteString(": ")
				w.writeType(sb, ot)
				sb.WriteString(",\n")
				continue
			}
			loc := uint32(i)
			if i < len(w.p.FragmentOutputMeta) {
				loc = w.p.FragmentOutputMeta[i].Location
			}
			sb.WriteString("\t@location(")
			writeUint(sb, uint64(loc))
			sb.WriteString(") c")
			writeInt(sb, i)
			sb.WriteString(": ")
			w.writeType(sb, ot)
			sb.WriteString(",\n")
		}
		sb.WriteString("};\n\n@fragment fn ")
		sb.WriteString(entry)
		sb.WriteString("(nsgo_in: StageOut, @builtin(front_facing) nsgo_front_facing: bool) -> FragOut {\n\tvar nsgo_fout: FragOut;\n")
		w.writeDeadBindings(sb, w.src.FragmentFunc.Block, w.p.FragmentFunc.Block)
		w.writeBlock(sb, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
		sb.WriteString("\treturn nsgo_fout;\n}\n\n")
		return
	}
	sb.WriteString("@fragment fn ")
	sb.WriteString(entry)
	sb.WriteString("(nsgo_in: StageOut, @builtin(front_facing) nsgo_front_facing: bool) -> @location(0) vec4<f32> {\n")
	w.writeDeadBindings(sb, w.src.FragmentFunc.Block, w.p.FragmentFunc.Block)
	w.writeBlock(sb, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
	sb.WriteString("}\n\n")
}

func (w *writer) writeCompute(sb *strings.Builder) {
	entry := w.p.ComputeEntry
	if entry == "" {
		entry = "cs_main"
	}
	ws := w.p.ComputeFunc.WorkgroupSize
	if ws[0] == 0 {
		ws[0] = 1
	}
	if ws[1] == 0 {
		ws[1] = 1
	}
	if ws[2] == 0 {
		ws[2] = 1
	}
	sb.WriteString("@compute @workgroup_size(")
	writeUint(sb, uint64(ws[0]))
	sb.WriteString(", ")
	writeUint(sb, uint64(ws[1]))
	sb.WriteString(", ")
	writeUint(sb, uint64(ws[2]))
	sb.WriteString(")\nfn ")
	sb.WriteString(entry)
	sb.WriteString("(@builtin(global_invocation_id) nsgo_global_invocation_id: vec3<u32>, @builtin(local_invocation_id) nsgo_local_invocation_id: vec3<u32>, @builtin(workgroup_id) nsgo_workgroup_id: vec3<u32>, @builtin(num_workgroups) nsgo_num_workgroups: vec3<u32>, @builtin(local_invocation_index) nsgo_local_invocation_index: u32) {\n")
	w.writeDeadBindings(sb, w.src.ComputeFunc.Block, w.p.ComputeFunc.Block)
	w.writeBlock(sb, w.p.ComputeFunc.Block, w.p.ComputeFunc.Block, 1, "compute", nil)
	sb.WriteString("}\n\n")
}

// writeDeadBindings names, in the entry point whose block is block, the bindings that only the dead code dropped from src names: an automatic pipeline layout holds what the entry point names, and the bind groups made for it have them all.
func (w *writer) writeDeadBindings(sb *strings.Builder, src, block *shaderir.Block) {
	if w.src == w.p {
		return
	}
	live := w.p.UsedBindings(block)
	for i, used := range w.src.UsedBindings(src) {
		if !used || live[i] {
			continue
		}
		sb.WriteString("\t_ = ")
		switch w.p.Bindings[i].Kind {
		case shaderir.BindingUniformBuffer, shaderir.BindingStorageBufferRead, shaderir.BindingStorageBufferReadWrite:
			sb.WriteByte('&')
		}
		sb.WriteByte('B')
		writeInt(sb, i)
		sb.WriteString(";\n")
	}
}

func (w *writer) writeLocalName(sb *strings.Builder, stage string, idx int) {
	switch stage {
	case "vertex":
		na := len(w.p.Attributes)
		nv := len(w.p.Varyings)
		switch {
		case idx < na:
			sb.WriteByte('a')
			writeInt(sb, idx)
			return
		case idx == na:
			sb.WriteString("nsgo_out.position")
			return
		case idx < na+nv+1:
			sb.WriteString("nsgo_out.v")
			writeInt(sb, idx-na-1)
			return
		}
	case "fragment":
		nv := len(w.p.Varyings)
		no := len(w.p.FragmentOutputs)
		switch {
		case idx == 0:
			sb.WriteString("nsgo_in.position")
			return
		case idx < nv+1:
			sb.WriteString("nsgo_in.v")
			writeInt(sb, idx-1)
			return
		case idx < nv+1+no:
			sb.WriteString("nsgo_fout.c")
			writeInt(sb, idx-nv-1)
			return
		}
	}
	sb.WriteByte('l')
	writeInt(sb, idx)
}

func (w *writer) localType(top, b *shaderir.Block, idx int, stage string, fn *shaderir.Func) shaderir.Type {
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

func (w *writer) writeBlock(sb *strings.Builder, top, b *shaderir.Block, level int, stage string, fn *shaderir.Func) {
	if b == nil {
		return
	}
	prevTop, prevBlock, prevStage, prevFunc := w.curTop, w.curBlock, w.curStage, w.curFunc
	w.curTop, w.curBlock, w.curStage, w.curFunc = top, b, stage, fn
	indent := indentTabs(level)
	for i, lt := range b.LocalVars {
		if lt.Main != shaderir.None {
			sb.WriteString(indent)
			sb.WriteString("var l")
			writeInt(sb, b.LocalVarIndexOffset+i)
			sb.WriteString(": ")
			w.writeType(sb, lt)
			sb.WriteString(";\n")
		}
	}
	for i := range b.Stmts {
		s := &b.Stmts[i]
		switch s.Type {
		case shaderir.ExprStmt:
			sb.WriteString(indent)
			w.writeExpr(sb, &s.Exprs[0], stage)
			sb.WriteString(";\n")
		case shaderir.BlockStmt:
			sb.WriteString(indent)
			sb.WriteString("{\n")
			w.writeBlock(sb, top, s.Blocks[0], level+1, stage, fn)
			sb.WriteString(indent)
			sb.WriteString("}\n")
		case shaderir.Assign:
			if s.Exprs[1].Type == shaderir.Call && len(s.Exprs[1].Exprs) >= 4 && s.Exprs[1].Exprs[0].BuiltinFunc == shaderir.AtomicCompareExchangeWeak {
				call := &s.Exprs[1]
				scalar := shaderir.Int
				if call.Unsigned {
					scalar = shaderir.Uint
				}
				resType := w.typeStr(shaderir.AtomicCompareExchangeResultType(scalar))
				sb.WriteString(indent)
				sb.WriteString("{\n")
				sb.WriteString(indent)
				sb.WriteString("\tlet nsgo_cas = atomicCompareExchangeWeak(&(")
				w.writeExpr(sb, &call.Exprs[1], stage)
				sb.WriteString("), ")
				w.writeExpr(sb, &call.Exprs[2], stage)
				sb.WriteString(", ")
				w.writeExpr(sb, &call.Exprs[3], stage)
				sb.WriteString(");\n")
				sb.WriteString(indent)
				sb.WriteByte('\t')
				w.writeExpr(sb, &s.Exprs[0], stage)
				sb.WriteString(" = ")
				sb.WriteString(resType)
				sb.WriteString("(nsgo_cas.old_value, nsgo_cas.exchanged);\n")
				sb.WriteString(indent)
				sb.WriteString("}\n")
				break
			}
			sb.WriteString(indent)
			w.writeExpr(sb, &s.Exprs[0], stage)
			sb.WriteString(" = ")
			w.writeExpr(sb, &s.Exprs[1], stage)
			sb.WriteString(";\n")
		case shaderir.Init:
			if t := w.localType(top, b, s.InitIndex, stage, fn); t.Main != shaderir.None {
				sb.WriteString(indent)
				w.writeLocalName(sb, stage, s.InitIndex)
				sb.WriteString(" = ")
				w.writeType(sb, t)
				sb.WriteString("();\n")
			}
		case shaderir.If:
			sb.WriteString(indent)
			sb.WriteString("if (")
			w.writeExpr(sb, &s.Exprs[0], stage)
			sb.WriteString(") {\n")
			w.writeBlock(sb, top, s.Blocks[0], level+1, stage, fn)
			if len(s.Blocks) > 1 {
				sb.WriteString(indent)
				sb.WriteString("} else {\n")
				w.writeBlock(sb, top, s.Blocks[1], level+1, stage, fn)
			}
			sb.WriteString(indent)
			sb.WriteString("}\n")
		case shaderir.For:
			if s.IsForeverLoop() {
				sb.WriteString(indent)
				sb.WriteString("loop {\n")
				w.writeBlock(sb, top, s.Blocks[0], level+1, stage, fn)
				sb.WriteString(indent)
				sb.WriteString("}\n")
				break
			}
			unsigned := s.ForVarType.Main == shaderir.Uint
			sb.WriteString(indent)
			sb.WriteString("for (var ")
			w.writeLocalName(sb, stage, s.ForVarIndex)
			sb.WriteString(": ")
			w.writeType(sb, s.ForVarType)
			sb.WriteString(" = ")
			if len(s.Exprs) >= 2 {
				w.writeExpr(sb, &s.Exprs[0], stage)
			} else {
				writeConstLit(sb, s.ForInit, unsigned)
			}
			sb.WriteString("; ")
			w.writeLocalName(sb, stage, s.ForVarIndex)
			sb.WriteByte(' ')
			sb.WriteString(opStr(s.ForOp))
			sb.WriteByte(' ')
			if len(s.Exprs) >= 2 {
				w.writeExpr(sb, &s.Exprs[1], stage)
			} else {
				writeConstLit(sb, s.ForEnd, unsigned)
			}
			sb.WriteString("; ")
			w.writeLocalName(sb, stage, s.ForVarIndex)
			sb.WriteString(" = ")
			w.writeLocalName(sb, stage, s.ForVarIndex)
			sb.WriteString(" + ")
			writeConstLit(sb, s.ForDelta, unsigned)
			sb.WriteString(") {\n")
			w.writeBlock(sb, top, s.Blocks[0], level+1, stage, fn)
			sb.WriteString(indent)
			sb.WriteString("}\n")
		case shaderir.Continue:
			sb.WriteString(indent)
			sb.WriteString("continue;\n")
		case shaderir.Break:
			sb.WriteString(indent)
			sb.WriteString("break;\n")
		case shaderir.Return:
			sb.WriteString(indent)
			if stage == "vertex" {
				sb.WriteString("return nsgo_out;\n")
			} else if stage == "fragment" && len(w.p.FragmentOutputs) > 0 {
				sb.WriteString("return nsgo_fout;\n")
			} else if len(s.Exprs) == 0 {
				sb.WriteString("return;\n")
			} else {
				sb.WriteString("return ")
				w.writeExpr(sb, &s.Exprs[0], stage)
				sb.WriteString(";\n")
			}
		case shaderir.Discard:
			sb.WriteString(indent)
			sb.WriteString("discard;\n")
		}
	}
	w.curTop, w.curBlock, w.curStage, w.curFunc = prevTop, prevBlock, prevStage, prevFunc
}

func (w *writer) isPtrLocal(idx int) bool {
	return w.curStage == "helper" && w.curFunc != nil && idx >= 0 && idx < len(w.curFunc.InParams) && w.curFunc.InParams[idx].IsPtr()
}

func (w *writer) funcByIndex(idx int) *shaderir.Func {
	return w.funcsByIndex[idx]
}

func (w *writer) writeExpr(sb *strings.Builder, e *shaderir.Expr, stage string) {
	switch e.Type {
	case shaderir.NumberExpr:
		writeConstLit(sb, e.Const, e.Unsigned)
	case shaderir.LocalVariable:
		if w.isPtrLocal(e.Index) {
			sb.WriteString("(*")
			w.writeLocalName(sb, stage, e.Index)
			sb.WriteByte(')')
			return
		}
		w.writeLocalName(sb, stage, e.Index)
	case shaderir.BindingVariable:
		sb.WriteByte('B')
		writeInt(sb, e.Index)
	case shaderir.PrivateVariable:
		sb.WriteByte('P')
		writeInt(sb, e.Index)
	case shaderir.WorkgroupVariable:
		sb.WriteByte('W')
		writeInt(sb, e.Index)
	case shaderir.BuiltinInput:
		switch shaderir.StageBuiltin(e.Index) {
		case shaderir.BuiltinVertexIndex:
			sb.WriteString("nsgo_vertex_id")
		case shaderir.BuiltinInstanceIndex:
			sb.WriteString("nsgo_instance_id")
		case shaderir.BuiltinFrontFacing:
			sb.WriteString("nsgo_front_facing")
		case shaderir.BuiltinPosition:
			sb.WriteString("nsgo_in.position")
		case shaderir.BuiltinGlobalInvocationID:
			sb.WriteString("nsgo_global_invocation_id")
		case shaderir.BuiltinLocalInvocationID:
			sb.WriteString("nsgo_local_invocation_id")
		case shaderir.BuiltinWorkgroupID:
			sb.WriteString("nsgo_workgroup_id")
		case shaderir.BuiltinNumWorkgroups:
			sb.WriteString("nsgo_num_workgroups")
		case shaderir.BuiltinLocalInvocationIndex:
			sb.WriteString("nsgo_local_invocation_index")
		default:
			sb.WriteByte('0')
		}
	case shaderir.StructConstruct:
		w.writeType(sb, *e.StructType)
		sb.WriteByte('(')
		for i := range e.Exprs {
			if i > 0 {
				sb.WriteString(", ")
			}
			w.writeExpr(sb, &e.Exprs[i], stage)
		}
		sb.WriteByte(')')
	case shaderir.Unary:
		sb.WriteByte('(')
		sb.WriteString(opStr(e.Op))
		w.writeExpr(sb, &e.Exprs[0], stage)
		sb.WriteByte(')')
	case shaderir.Binary:
		sb.WriteByte('(')
		w.writeExpr(sb, &e.Exprs[0], stage)
		sb.WriteByte(' ')
		sb.WriteString(opStr(e.Op))
		sb.WriteByte(' ')
		w.writeExpr(sb, &e.Exprs[1], stage)
		sb.WriteByte(')')
	case shaderir.Selection:
		sb.WriteString("select(")
		w.writeExpr(sb, &e.Exprs[2], stage)
		sb.WriteString(", ")
		w.writeExpr(sb, &e.Exprs[1], stage)
		sb.WriteString(", ")
		w.writeExpr(sb, &e.Exprs[0], stage)
		sb.WriteByte(')')
	case shaderir.FieldSelector:
		sb.WriteByte('(')
		w.writeExpr(sb, &e.Exprs[0], stage)
		switch m := &e.Exprs[1]; m.Type {
		case shaderir.SwizzlingExpr:
			sb.WriteString(").")
			sb.WriteString(m.Swizzling)
		case shaderir.StructMember:
			sb.WriteString(").M")
			writeInt(sb, m.Index)
		default:
			sb.WriteByte(')')
		}
	case shaderir.Index:
		sb.WriteByte('(')
		w.writeExpr(sb, &e.Exprs[0], stage)
		sb.WriteString(")[")
		w.writeExpr(sb, &e.Exprs[1], stage)
		sb.WriteByte(']')
	case shaderir.Call:
		callee := &e.Exprs[0]
		nArgs := len(e.Exprs) - 1
		if callee.Type == shaderir.FunctionExpr {
			fn := w.funcByIndex(callee.Index)
			sb.WriteByte('F')
			writeInt(sb, callee.Index)
			sb.WriteByte('(')
			for i := range nArgs {
				if i > 0 {
					sb.WriteString(", ")
				}
				a := &e.Exprs[1+i]
				if fn != nil && i < len(fn.InParams) && fn.InParams[i].IsPtr() {
					if a.Type == shaderir.LocalVariable && w.isPtrLocal(a.Index) {
						w.writeLocalName(sb, stage, a.Index)
					} else {
						sb.WriteString("&(")
						w.writeExpr(sb, a, stage)
						sb.WriteByte(')')
					}
				} else {
					w.writeExpr(sb, a, stage)
				}
			}
			sb.WriteByte(')')
			return
		}
		switch callee.BuiltinFunc {
		case shaderir.ArrayLength:
			if nArgs == 1 {
				sb.WriteString("arrayLength(&")
				w.writeExpr(sb, &e.Exprs[1], stage)
				sb.WriteByte(')')
				return
			}
		case shaderir.AtomicLoad:
			if nArgs == 1 {
				sb.WriteString("atomicLoad(&(")
				w.writeExpr(sb, &e.Exprs[1], stage)
				sb.WriteString("))")
				return
			}
		case shaderir.AtomicStore, shaderir.AtomicAdd, shaderir.AtomicSub,
			shaderir.AtomicMax, shaderir.AtomicMin, shaderir.AtomicAnd,
			shaderir.AtomicOr, shaderir.AtomicXor, shaderir.AtomicExchange:
			if nArgs == 2 {
				sb.WriteString(string(callee.BuiltinFunc))
				sb.WriteString("(&(")
				w.writeExpr(sb, &e.Exprs[1], stage)
				sb.WriteString("), ")
				w.writeExpr(sb, &e.Exprs[2], stage)
				sb.WriteByte(')')
				return
			}
		case shaderir.AtomicCompareExchangeWeak:
			if nArgs == 3 {
				sb.WriteString("atomicCompareExchangeWeak(&(")
				w.writeExpr(sb, &e.Exprs[1], stage)
				sb.WriteString("), ")
				w.writeExpr(sb, &e.Exprs[2], stage)
				sb.WriteString(", ")
				w.writeExpr(sb, &e.Exprs[3], stage)
				sb.WriteByte(')')
				return
			}
		case shaderir.FloatBitsToInt, shaderir.FloatBitsToUint, shaderir.IntBitsToFloat, shaderir.UintBitsToFloat:
			if nArgs == 1 {
				var target shaderir.Type
				if e.CastType != nil {
					target = *e.CastType
				} else {
					target = shaderir.TypeOf(e, w)
				}
				if target.Main != shaderir.None {
					sb.WriteString("bitcast<")
					w.writeType(sb, target)
					sb.WriteString(">(")
					w.writeExpr(sb, &e.Exprs[1], stage)
					sb.WriteByte(')')
					return
				}
			}
		}
		sb.WriteString(builtinName(callee.BuiltinFunc))
		sb.WriteByte('(')
		for i := range nArgs {
			if i > 0 {
				sb.WriteString(", ")
			}
			w.writeExpr(sb, &e.Exprs[1+i], stage)
		}
		sb.WriteByte(')')
	default:
		sb.WriteByte('0')
	}
}

func opStr(op shaderir.Op) string {
	switch op {
	case shaderir.Add:
		return "+"
	case shaderir.Sub:
		return "-"
	case shaderir.NotOp:
		return "!"
	case shaderir.ComplementOp:
		return "~"
	case shaderir.ComponentWiseMul, shaderir.MatrixMul:
		return "*"
	case shaderir.Div:
		return "/"
	case shaderir.ModOp:
		return "%"
	case shaderir.LeftShift:
		return "<<"
	case shaderir.RightShift:
		return ">>"
	case shaderir.LessThanOp:
		return "<"
	case shaderir.LessThanEqualOp:
		return "<="
	case shaderir.GreaterThanOp:
		return ">"
	case shaderir.GreaterThanEqualOp:
		return ">="
	case shaderir.EqualOp, shaderir.VectorEqualOp:
		return "=="
	case shaderir.NotEqualOp, shaderir.VectorNotEqualOp:
		return "!="
	case shaderir.And:
		return "&"
	case shaderir.Xor:
		return "^"
	case shaderir.Or:
		return "|"
	case shaderir.AndAnd:
		return "&&"
	case shaderir.OrOr:
		return "||"
	}
	return "+"
}

func builtinName(f shaderir.BuiltinFunc) string {
	switch f {
	case shaderir.BoolF:
		return "bool"
	case shaderir.IntF:
		return "i32"
	case shaderir.UintF:
		return "u32"
	case shaderir.FloatF:
		return "f32"
	case shaderir.Vec2F:
		return "vec2<f32>"
	case shaderir.Vec3F:
		return "vec3<f32>"
	case shaderir.Vec4F:
		return "vec4<f32>"
	case shaderir.IVec2F:
		return "vec2<i32>"
	case shaderir.IVec3F:
		return "vec3<i32>"
	case shaderir.IVec4F:
		return "vec4<i32>"
	case shaderir.UVec2F:
		return "vec2<u32>"
	case shaderir.UVec3F:
		return "vec3<u32>"
	case shaderir.UVec4F:
		return "vec4<u32>"
	case shaderir.Mat2F:
		return "mat2x2<f32>"
	case shaderir.Mat2x3F:
		return "mat2x3<f32>"
	case shaderir.Mat2x4F:
		return "mat2x4<f32>"
	case shaderir.Mat3x2F:
		return "mat3x2<f32>"
	case shaderir.Mat3F:
		return "mat3x3<f32>"
	case shaderir.Mat3x4F:
		return "mat3x4<f32>"
	case shaderir.Mat4x2F:
		return "mat4x2<f32>"
	case shaderir.Mat4x3F:
		return "mat4x3<f32>"
	case shaderir.Mat4F:
		return "mat4x4<f32>"
	case shaderir.Inversesqrt:
		return "inverseSqrt"
	case shaderir.Dfdx:
		return "dpdx"
	case shaderir.Dfdy:
		return "dpdy"
	case shaderir.DfdxCoarse:
		return "dpdxCoarse"
	case shaderir.DfdyCoarse:
		return "dpdyCoarse"
	case shaderir.DfdxFine:
		return "dpdxFine"
	case shaderir.DfdyFine:
		return "dpdyFine"
	case shaderir.RoundEven:
		return "round"
	case shaderir.Faceforward:
		return "faceForward"
	default:
		return string(f)
	}
}
