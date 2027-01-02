package msl

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// BindingSlot records the Metal buffer, texture, or sampler index assigned
// to a WGSL @group(G) @binding(B) resource.
type BindingSlot struct {
	Group   uint32
	Binding uint32
	Kind    shaderir.BindingKind
	Slot    uint32
}

// PipelineSource holds Metal shader source and resource slot mappings
// compiled from a GPU pipeline shaderir.Program.
type PipelineSource struct {
	Source             string
	VertexEntry        string
	FragmentEntry      string
	ComputeEntry       string
	WorkgroupSize      [3]uint32
	Slots              []BindingSlot
	BufferSizesSlot    uint32
	BufferSizeBindings []BindingSlot
}

// CompilePipeline emits Metal Shading Language for a 3D GPU pipeline program with @vertex, @fragment, and/or @compute entry points and explicit @group/@binding resources.
func CompilePipeline(p *shaderir.Program) (PipelineSource, error) {
	if p == nil {
		return PipelineSource{}, fmt.Errorf("msl: nil program")
	}
	p = p.WithoutDeadCode()
	w := &pipeWriter{
		p:           p,
		bindingSlot: make([]uint32, len(p.Bindings)),
	}
	if len(p.Funcs) > 0 {
		w.wgHelpers = p.ComputeOnlyHelpers()
		w.discardHelpers = computeDiscardHelpers(p)
		w.funcsByIndex = make(map[int]*shaderir.Func, len(p.Funcs))
		for i := range p.Funcs {
			w.funcsByIndex[p.Funcs[i].Index] = &p.Funcs[i]
		}
	}
	var bufSlot, texSlot, sampSlot uint32
	// Reserve low buffer slots for vertex buffers (0..7) in render pipelines; compute-only pipelines start buffer slots at 0.
	if p.VertexFunc.Block != nil || p.FragmentFunc.Block != nil {
		bufSlot = 8
	}
	for i, b := range p.Bindings {
		w.registerStructs(b.Type)
		switch b.Kind {
		case shaderir.BindingUniformBuffer, shaderir.BindingStorageBufferRead, shaderir.BindingStorageBufferReadWrite:
			w.markBufferStructs(b.Type)
			w.bindingSlot[i] = bufSlot
			w.slots = append(w.slots, BindingSlot{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Slot: bufSlot})
			bufSlot++
		case shaderir.BindingTexture, shaderir.BindingStorageTexture:
			w.bindingSlot[i] = texSlot
			w.slots = append(w.slots, BindingSlot{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Slot: texSlot})
			texSlot++
		case shaderir.BindingSampler:
			w.bindingSlot[i] = sampSlot
			w.slots = append(w.slots, BindingSlot{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Slot: sampSlot})
			sampSlot++
		case shaderir.BindingAccelerationStructure:
			// Metal binds an acceleration structure at a buffer index.
			w.bindingSlot[i] = bufSlot
			w.slots = append(w.slots, BindingSlot{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Slot: bufSlot})
			bufSlot++
		}
	}
	w.rayQuery = p.UsesRayQuery()
	if w.rayQuery {
		w.registerStructs(shaderir.RayDescType())
		w.registerStructs(shaderir.RayIntersectionType())
	}
	for _, wt := range p.Workgroups {
		w.registerStructs(wt)
	}
	for _, pv := range p.Privates {
		w.registerStructs(pv)
	}

	w.collectArrayLengthBindings(&bufSlot)

	var body strings.Builder
	body.Grow(2048)
	// Helper functions, each after its callees.
	if len(p.Funcs) > 0 {
		for _, f := range p.FuncsInCallOrder() {
			w.writeHelper(&body, f)
		}
	}

	vEntry, fEntry, cEntry := resolveEntryNames(p)

	if p.VertexFunc.Block != nil {
		w.writeVertex(&body, vEntry)
	}
	if p.FragmentFunc.Block != nil {
		w.writeFragment(&body, fEntry)
	}
	if p.ComputeFunc.Block != nil {
		w.writeCompute(&body, cEntry)
	}

	var out strings.Builder
	prelude := Prelude()
	out.Grow(len(prelude) + body.Len() + 512)
	out.WriteString(prelude)
	out.WriteString("\n\n")
	if w.rayQuery {
		out.WriteString(rayQueryPrelude)
		out.WriteString("\n\n")
	}
	for i, st := range w.structTypes {
		name := mslStructNameByIdx(i)
		w.writeStructDecl(&out, name, i, st)
		if w.needStructCtor[name] {
			w.writeStructCtor(&out, name, st)
		}
	}
	if w.rayQuery {
		for _, l := range w.rayQueryHelpers() {
			out.WriteString(l)
			out.WriteByte('\n')
		}
	}
	if len(p.Privates) > 0 {
		out.WriteString("struct Privates {\n")
		for i, pv := range p.Privates {
			out.WriteByte('\t')
			w.writeDeclVarPrefix(&out, pv, "P", i)
			out.WriteString(";\n")
		}
		out.WriteString("};\n\n")
	}
	out.WriteString(body.String())

	return PipelineSource{
		Source:             strings.TrimSpace(out.String()) + "\n",
		VertexEntry:        vEntry,
		FragmentEntry:      fEntry,
		ComputeEntry:       cEntry,
		WorkgroupSize:      p.ComputeFunc.WorkgroupSize,
		Slots:              w.slots,
		BufferSizesSlot:    w.bufferSizesSlot,
		BufferSizeBindings: w.bufferSizeBindings,
	}, nil
}

type pipeWriter struct {
	p                  *shaderir.Program
	structNames        map[string]string
	structTypes        []shaderir.Type
	bufferStructIdx    []bool
	needStructCtor     map[string]bool
	bindingSlot        []uint32
	slots              []BindingSlot
	bufferSizesSlot    uint32
	bufferSizeBindings []BindingSlot
	bufferSizeIndex    map[int]int
	wgHelpers          map[int]bool
	// rayQuery is whether the program binds an acceleration structure or casts rays.
	rayQuery bool
	// loops are the loops being written.
	loops loops
	// discardHelpers are the helper functions that discard, which take the entry point's __discarded flag.
	discardHelpers map[int]bool
	// fragmentDiscards is whether the fragment entry point discards, itself or through a helper.
	fragmentDiscards bool
	funcsByIndex     map[int]*shaderir.Func
	cachedBParams    []string
	cachedBArgs      []string
	cachedBReady     bool
}

func (w *pipeWriter) resolveArrayLength(e shaderir.Expr) (bindingIdx, baseOffset, elemStride int, ok bool) {
	bIdx, off, typ, found := w.resolveStorageField(e)
	if !found || typ.Main != shaderir.Array || typ.Length != 0 || len(typ.Sub) == 0 {
		return 0, 0, 0, false
	}
	stride := typ.Sub[0].StorageStride()
	if stride <= 0 {
		return 0, 0, 0, false
	}
	return bIdx, off, stride, true
}

func (w *pipeWriter) resolveStorageField(e shaderir.Expr) (bindingIdx, offset int, typ shaderir.Type, ok bool) {
	switch e.Type {
	case shaderir.BindingVariable:
		if e.Index >= 0 && e.Index < len(w.p.Bindings) {
			b := w.p.Bindings[e.Index]
			if b.Kind == shaderir.BindingStorageBufferRead || b.Kind == shaderir.BindingStorageBufferReadWrite {
				return e.Index, 0, b.Type, true
			}
		}
	case shaderir.FieldSelector:
		if len(e.Exprs) >= 2 && e.Exprs[1].Type == shaderir.StructMember {
			bIdx, off, baseT, found := w.resolveStorageField(e.Exprs[0])
			if found && baseT.Main == shaderir.Struct && e.Exprs[1].Index >= 0 && e.Exprs[1].Index < len(baseT.Sub) {
				return bIdx, off + baseT.StorageStructFieldOffset(e.Exprs[1].Index), baseT.Sub[e.Exprs[1].Index], true
			}
		}
	}
	return 0, 0, shaderir.Type{}, false
}

func (w *pipeWriter) collectArrayLengthBindings(bufSlot *uint32) {
	hasStorage := false
	for _, b := range w.p.Bindings {
		if b.Kind == shaderir.BindingStorageBufferRead || b.Kind == shaderir.BindingStorageBufferReadWrite {
			hasStorage = true
			break
		}
	}
	if !hasStorage {
		return
	}
	var used map[int]bool
	var walkExpr func(e *shaderir.Expr)
	walkExpr = func(e *shaderir.Expr) {
		if e.Type == shaderir.Call && len(e.Exprs) > 1 && e.Exprs[0].Type == shaderir.BuiltinFuncExpr && e.Exprs[0].BuiltinFunc == shaderir.ArrayLength {
			if bIdx, _, _, ok := w.resolveArrayLength(e.Exprs[1]); ok {
				if used == nil {
					used = map[int]bool{}
				}
				used[bIdx] = true
			}
		}
		for i := range e.Exprs {
			walkExpr(&e.Exprs[i])
		}
	}
	var walkBlock func(b *shaderir.Block)
	walkBlock = func(b *shaderir.Block) {
		if b == nil {
			return
		}
		for si := range b.Stmts {
			s := &b.Stmts[si]
			for ei := range s.Exprs {
				walkExpr(&s.Exprs[ei])
			}
			for _, sub := range s.Blocks {
				walkBlock(sub)
			}
		}
	}
	for i := range w.p.Funcs {
		walkBlock(w.p.Funcs[i].Block)
	}
	walkBlock(w.p.VertexFunc.Block)
	walkBlock(w.p.FragmentFunc.Block)
	walkBlock(w.p.ComputeFunc.Block)
	if len(used) == 0 {
		return
	}

	w.bufferSizeIndex = make(map[int]int, len(used))
	for i, b := range w.p.Bindings {
		if !used[i] {
			continue
		}
		w.bufferSizeIndex[i] = len(w.bufferSizeBindings)
		w.bufferSizeBindings = append(w.bufferSizeBindings, BindingSlot{
			Group:   b.Group,
			Binding: b.Binding,
			Kind:    b.Kind,
			Slot:    w.bindingSlot[i],
		})
	}
	if len(w.bufferSizeBindings) > 0 {
		w.bufferSizesSlot = *bufSlot
		*bufSlot++
	}
}

var mslStructNames = [16]string{
	"S0", "S1", "S2", "S3", "S4", "S5", "S6", "S7",
	"S8", "S9", "S10", "S11", "S12", "S13", "S14", "S15",
}

func mslStructNameByIdx(i int) string {
	if i >= 0 && i < len(mslStructNames) {
		return mslStructNames[i]
	}
	return "S" + strconv.Itoa(i)
}

func (w *pipeWriter) markBufferStructs(t shaderir.Type) {
	switch t.Main {
	case shaderir.Struct:
		idx := w.structIndex(t)
		if idx < len(w.bufferStructIdx) && w.bufferStructIdx[idx] {
			return
		}
		if idx >= len(w.bufferStructIdx) {
			grown := make([]bool, len(w.structTypes))
			copy(grown, w.bufferStructIdx)
			w.bufferStructIdx = grown
		}
		w.bufferStructIdx[idx] = true
		for _, f := range t.Sub {
			w.markBufferStructs(f)
		}
	case shaderir.Array:
		if len(t.Sub) > 0 {
			w.markBufferStructs(t.Sub[0])
		}
	}
}

func (w *pipeWriter) isBufferStructIdx(idx int) bool {
	return idx >= 0 && idx < len(w.bufferStructIdx) && w.bufferStructIdx[idx]
}

func (w *pipeWriter) isBufferStruct(t shaderir.Type) bool {
	if t.Main != shaderir.Struct || len(w.bufferStructIdx) == 0 {
		return false
	}
	if len(w.structTypes) <= 16 && w.structNames == nil {
		for i := range w.structTypes {
			if t.Equal(&w.structTypes[i]) {
				return w.isBufferStructIdx(i)
			}
		}
		return false
	}
	if n, ok := w.structNames[t.String()]; ok {
		if idx, err := strconv.Atoi(n[1:]); err == nil {
			return w.isBufferStructIdx(idx)
		}
	}
	return false
}

func packedVec3TypeName(bt shaderir.BasicType) (packed, unpacked string, ok bool) {
	switch bt {
	case shaderir.Vec3:
		return "packed_float3", "float3", true
	case shaderir.IVec3:
		return "packed_int3", "int3", true
	case shaderir.UVec3:
		return "packed_uint3", "uint3", true
	}
	return "", "", false
}

// mslBufferMemberLayout describes the emitted Metal type. Direct vec3 members
// use packed_*3; array elements use the unpacked type to keep a 16-byte stride.
func mslBufferMemberLayout(t shaderir.Type) (size, align int, runtimeArr bool) {
	switch t.Main {
	case shaderir.Bool:
		return 1, 1, false
	case shaderir.Vec3, shaderir.IVec3, shaderir.UVec3:
		return 12, 4, false
	case shaderir.Array:
		if len(t.Sub) == 0 {
			return 0, 4, t.Length == 0
		}
		elem := t.Sub[0]
		if _, _, packed := packedVec3TypeName(elem.Main); packed {
			return 16 * t.Length, 16, t.Length == 0
		}
		size, align, _ := mslBufferMemberLayout(elem)
		return t.Length * roundUp(size, align), align, t.Length == 0
	default:
		return t.StorageSizeBytes(), t.StorageAlignBytes(), false
	}
}

func (w *pipeWriter) writeStructDecl(out *strings.Builder, name string, idx int, st shaderir.Type) {
	if !w.isBufferStructIdx(idx) {
		out.WriteString("struct ")
		out.WriteString(name)
		out.WriteString(" {\n")
		for j, m := range st.Sub {
			out.WriteByte('\t')
			w.writeDeclVarPrefix(out, m, "M", j)
			out.WriteString(";\n")
		}
		out.WriteString("};\n\n")
		return
	}

	wgslAlign := st.StorageAlignBytes()
	wgslSize := st.StorageSizeBytes()

	var members strings.Builder
	curOff := 0
	maxNaturalAlign := 1
	padIdx := 0
	endsWithRuntimeArr := false
	for j, m := range st.Sub {
		wgslOff := st.StorageStructFieldOffset(j)
		mslSize, mslAlign, runtimeArr := mslBufferMemberLayout(m)
		alignedOff := roundUp(curOff, max(mslAlign, 1))
		if alignedOff < wgslOff {
			members.WriteString("\tuchar __pad")
			writeInt(&members, padIdx)
			members.WriteByte('[')
			writeInt(&members, wgslOff-curOff)
			members.WriteString("];\n")
			padIdx++
			curOff = wgslOff
		} else {
			curOff = alignedOff
		}
		maxNaturalAlign = max(maxNaturalAlign, mslAlign)
		if packed, _, ok := packedVec3TypeName(m.Main); ok {
			members.WriteByte('\t')
			members.WriteString(packed)
			members.WriteString(" M")
			writeInt(&members, j)
			members.WriteString(";\n")
		} else {
			members.WriteByte('\t')
			w.writeDeclVarPrefix(&members, m, "M", j)
			members.WriteString(";\n")
		}
		if runtimeArr {
			endsWithRuntimeArr = true
		} else {
			curOff += mslSize
		}
	}
	if !endsWithRuntimeArr {
		naturalEnd := roundUp(curOff, maxNaturalAlign)
		if naturalEnd < wgslSize {
			members.WriteString("\tuchar __pad")
			writeInt(&members, padIdx)
			members.WriteByte('[')
			writeInt(&members, wgslSize-curOff)
			members.WriteString("];\n")
		}
	}

	if wgslAlign > maxNaturalAlign {
		out.WriteString("struct alignas(")
		writeInt(out, wgslAlign)
		out.WriteString(") ")
	} else {
		out.WriteString("struct ")
	}
	out.WriteString(name)
	out.WriteString(" {\n")
	out.WriteString(members.String())
	out.WriteString("};\n\n")
}

func (w *pipeWriter) writeStructCtor(out *strings.Builder, name string, st shaderir.Type) {
	out.WriteString(name)
	out.WriteString(" __make_")
	out.WriteString(name)
	out.WriteByte('(')
	for j, m := range st.Sub {
		if j > 0 {
			out.WriteString(", ")
		}
		w.writeDeclVarPrefix(out, m, "a", j)
	}
	out.WriteString(") {\n\t")
	out.WriteString(name)
	out.WriteString(" r = {};\n")
	for j, m := range st.Sub {
		out.WriteString("\tr.M")
		writeInt(out, j)
		out.WriteString(" = ")
		if packed, _, ok := packedVec3TypeName(m.Main); ok {
			out.WriteString(packed)
			out.WriteString("(a")
			writeInt(out, j)
			out.WriteString(");\n")
		} else {
			out.WriteByte('a')
			writeInt(out, j)
			out.WriteString(";\n")
		}
	}
	out.WriteString("\treturn r;\n}\n\n")
}

func (w *pipeWriter) registerStructs(t shaderir.Type) {
	switch t.Main {
	case shaderir.Struct:
		w.structIndex(t)
	case shaderir.Array, shaderir.PtrFunction, shaderir.PtrPrivate:
		if len(t.Sub) > 0 {
			w.registerStructs(t.Sub[0])
		}
	}
}

func (w *pipeWriter) structIndex(t shaderir.Type) int {
	if len(w.structTypes) <= 16 && w.structNames == nil {
		for i := range w.structTypes {
			if t.Equal(&w.structTypes[i]) {
				return i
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
				w.structNames[w.structTypes[i].String()] = mslStructNameByIdx(i)
			}
		}
		return idx
	}
	key := t.String()
	if n, ok := w.structNames[key]; ok {
		if idx, err := strconv.Atoi(n[1:]); err == nil {
			return idx
		}
	}
	for _, f := range t.Sub {
		w.registerStructs(f)
	}
	idx := len(w.structTypes)
	if w.structNames == nil {
		w.structNames = map[string]string{}
	}
	w.structNames[key] = mslStructNameByIdx(idx)
	w.structTypes = append(w.structTypes, t)
	return idx
}

func (w *pipeWriter) structName(t shaderir.Type) string {
	return mslStructNameByIdx(w.structIndex(t))
}

func (w *pipeWriter) markNeedStructCtor(name string) {
	if w.needStructCtor == nil {
		w.needStructCtor = map[string]bool{}
	}
	w.needStructCtor[name] = true
}

func (w *pipeWriter) typeStr(t shaderir.Type) string {
	switch t.Main {
	case shaderir.Struct:
		return w.structName(t)
	case shaderir.Array:
		if t.Length == 0 {
			return fmt.Sprintf("%s*", w.typeStr(t.Sub[0]))
		}
		return fmt.Sprintf("array<%s, %d>", w.typeStr(t.Sub[0]), t.Length)
	case shaderir.Texture2D, shaderir.Texture:
		return "texture2d<float>"
	case shaderir.Texture3D:
		return "texture3d<float>"
	case shaderir.TextureCube:
		return "texturecube<float>"
	case shaderir.Texture2DArray:
		return "texture2d_array<float>"
	case shaderir.TextureDepth2D:
		return "depth2d<float>"
	case shaderir.TextureMultisampled2D:
		return "texture2d_ms<float>"
	case shaderir.TextureStorage2D:
		return "texture2d<float, access::write>"
	case shaderir.TextureStorage3D:
		return "texture3d<float, access::write>"
	case shaderir.Sampler, shaderir.SamplerComparison:
		return "sampler"
	case shaderir.AccelerationStructure:
		return "raytracing::instance_acceleration_structure"
	case shaderir.RayQuery:
		return "__nsgo_ray_query"
	default:
		return basicTypeString(t.Main)
	}
}

func (w *pipeWriter) declVar(t shaderir.Type, name string) string {
	if t.Main == shaderir.Array && t.Length == 0 {
		return w.typeStr(t.Sub[0]) + " " + name + "[1]"
	}
	return w.typeStr(t) + " " + name
}

func (w *pipeWriter) writeDeclVar(out *strings.Builder, t shaderir.Type, name string) {
	if t.Main == shaderir.Array && t.Length == 0 {
		out.WriteString(w.typeStr(t.Sub[0]))
		out.WriteByte(' ')
		out.WriteString(name)
		out.WriteString("[1]")
		return
	}
	out.WriteString(w.typeStr(t))
	out.WriteByte(' ')
	out.WriteString(name)
}

func (w *pipeWriter) writeDeclVarPrefix(out *strings.Builder, t shaderir.Type, prefix string, idx int) {
	if t.Main == shaderir.Array && t.Length == 0 {
		out.WriteString(w.typeStr(t.Sub[0]))
		out.WriteByte(' ')
		out.WriteString(prefix)
		writeInt(out, idx)
		out.WriteString("[1]")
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
			out.WriteString("__in.a")
			writeInt(out, idx)
			return
		case idx == na:
			out.WriteString("__out.position")
			return
		case idx < na+nv+1:
			out.WriteString("__out.v")
			writeInt(out, idx-na-1)
			return
		}
	case "fragment":
		nv := len(w.p.Varyings)
		no := len(w.p.FragmentOutputs)
		switch {
		case idx == 0:
			out.WriteString("__in.position")
			return
		case idx < nv+1:
			out.WriteString("__in.v")
			writeInt(out, idx-1)
			return
		case idx < nv+1+no:
			out.WriteString("__fout.c")
			writeInt(out, idx-nv-1)
			return
		}
	}
	out.WriteByte('l')
	writeInt(out, idx)
}

func mslStorageAccess(a shaderir.StorageAccess) string {
	switch a {
	case shaderir.StorageAccessRead:
		return "access::read"
	case shaderir.StorageAccessReadWrite:
		return "access::read_write"
	default:
		return "access::write"
	}
}

// mslStorageTextureType is the Metal texture type of the storage texture binding b.
func mslStorageTextureType(b shaderir.Binding) string {
	if b.Type.Main == shaderir.TextureStorage3D {
		return "texture3d"
	}
	return "texture2d"
}

func mslStorageTexelType(f shaderir.StorageTextureFormat) string {
	switch f {
	case shaderir.StorageFormatR32Uint:
		return "uint"
	case shaderir.StorageFormatR32Sint:
		return "int"
	default:
		return "float"
	}
}

func (w *pipeWriter) writeBindingParam(out *strings.Builder, i int, b shaderir.Binding) {
	slot := uint64(w.bindingSlot[i])
	switch b.Kind {
	case shaderir.BindingUniformBuffer:
		out.WriteString("constant ")
		out.WriteString(w.typeStr(b.Type))
		out.WriteString("& B")
		writeInt(out, i)
		out.WriteString(" [[buffer(")
		writeUint(out, slot)
		out.WriteString(")]]")
	case shaderir.BindingStorageBufferRead:
		out.WriteString("device const ")
		if b.Type.Main == shaderir.Array && b.Type.Length == 0 {
			out.WriteString(w.typeStr(b.Type.Sub[0]))
			out.WriteString("* B")
		} else {
			out.WriteString(w.typeStr(b.Type))
			out.WriteString("& B")
		}
		writeInt(out, i)
		out.WriteString(" [[buffer(")
		writeUint(out, slot)
		out.WriteString(")]]")
	case shaderir.BindingStorageBufferReadWrite:
		out.WriteString("device ")
		if b.Type.Main == shaderir.Array && b.Type.Length == 0 {
			out.WriteString(w.typeStr(b.Type.Sub[0]))
			out.WriteString("* B")
		} else {
			out.WriteString(w.typeStr(b.Type))
			out.WriteString("& B")
		}
		writeInt(out, i)
		out.WriteString(" [[buffer(")
		writeUint(out, slot)
		out.WriteString(")]]")
	case shaderir.BindingTexture:
		out.WriteString(w.typeStr(b.Type))
		out.WriteString(" B")
		writeInt(out, i)
		out.WriteString(" [[texture(")
		writeUint(out, slot)
		out.WriteString(")]]")
	case shaderir.BindingStorageTexture:
		out.WriteString(mslStorageTextureType(b))
		out.WriteByte('<')
		out.WriteString(mslStorageTexelType(b.StorageFormat))
		out.WriteString(", ")
		out.WriteString(mslStorageAccess(b.StorageAccess))
		out.WriteString("> B")
		writeInt(out, i)
		out.WriteString(" [[texture(")
		writeUint(out, slot)
		out.WriteString(")]]")
	case shaderir.BindingSampler:
		out.WriteString("sampler B")
		writeInt(out, i)
		out.WriteString(" [[sampler(")
		writeUint(out, slot)
		out.WriteString(")]]")
	case shaderir.BindingAccelerationStructure:
		out.WriteString(w.typeStr(b.Type))
		out.WriteString(" B")
		writeInt(out, i)
		out.WriteString(" [[buffer(")
		writeUint(out, slot)
		out.WriteString(")]]")
	}
}

func (w *pipeWriter) helperBindingParams() ([]string, []string) {
	if w.cachedBReady {
		return w.cachedBParams, w.cachedBArgs
	}
	params := make([]string, 0, len(w.p.Bindings)+1)
	args := make([]string, 0, len(w.p.Bindings)+1)
	for i, b := range w.p.Bindings {
		idx := strconv.Itoa(i)
		switch b.Kind {
		case shaderir.BindingUniformBuffer:
			params = append(params, "constant "+w.typeStr(b.Type)+"& B"+idx)
		case shaderir.BindingStorageBufferRead:
			if b.Type.Main == shaderir.Array && b.Type.Length == 0 {
				params = append(params, "device const "+w.typeStr(b.Type.Sub[0])+"* B"+idx)
			} else {
				params = append(params, "device const "+w.typeStr(b.Type)+"& B"+idx)
			}
		case shaderir.BindingStorageBufferReadWrite:
			if b.Type.Main == shaderir.Array && b.Type.Length == 0 {
				params = append(params, "device "+w.typeStr(b.Type.Sub[0])+"* B"+idx)
			} else {
				params = append(params, "device "+w.typeStr(b.Type)+"& B"+idx)
			}
		case shaderir.BindingTexture:
			params = append(params, w.typeStr(b.Type)+" B"+idx)
		case shaderir.BindingStorageTexture:
			params = append(params, mslStorageTextureType(b)+"<"+mslStorageTexelType(b.StorageFormat)+", "+mslStorageAccess(b.StorageAccess)+"> B"+idx)
		case shaderir.BindingSampler:
			params = append(params, "sampler B"+idx)
		case shaderir.BindingAccelerationStructure:
			params = append(params, w.typeStr(b.Type)+" B"+idx)
		}
		args = append(args, "B"+idx)
	}
	if len(w.bufferSizeBindings) > 0 {
		params = append(params, "constant uint* __nsgo_buffer_sizes")
		args = append(args, "__nsgo_buffer_sizes")
	}
	w.cachedBParams = params
	w.cachedBArgs = args
	w.cachedBReady = true
	return params, args
}

func (w *pipeWriter) writeHelper(out *strings.Builder, f shaderir.Func) {
	ret := "void"
	if f.Return.Main != shaderir.None {
		ret = w.typeStr(f.Return)
	}
	out.WriteString(ret)
	out.WriteString(" F")
	writeInt(out, f.Index)
	out.WriteByte('(')
	bParams, _ := w.helperBindingParams()
	first := true
	for _, bp := range bParams {
		if !first {
			out.WriteString(", ")
		}
		first = false
		out.WriteString(bp)
	}
	if w.wgHelpers[f.Index] {
		for i, wt := range w.p.Workgroups {
			if !first {
				out.WriteString(", ")
			}
			first = false
			out.WriteString("threadgroup ")
			out.WriteString(w.typeStr(wt))
			out.WriteString("& W")
			writeInt(out, i)
		}
	}
	if len(w.p.Privates) > 0 {
		if !first {
			out.WriteString(", ")
		}
		first = false
		out.WriteString("thread Privates& privates")
	}
	if w.discardHelpers[f.Index] {
		if !first {
			out.WriteString(", ")
		}
		first = false
		out.WriteString("thread volatile bool& __discarded")
	}
	for i, pt := range f.InParams {
		if !first {
			out.WriteString(", ")
		}
		first = false
		if pt.IsPtr() {
			out.WriteString("thread ")
			out.WriteString(w.typeStr(pt.Deref()))
			out.WriteString("& l")
			writeInt(out, i)
		} else {
			w.writeDeclVarPrefix(out, pt, "l", i)
		}
	}
	out.WriteString(") {\n")
	w.writeBlock(out, f.Block, f.Block, 1, "helper", &f)
	out.WriteString("}\n\n")
}

func (w *pipeWriter) writeVertex(out *strings.Builder, entry string) {
	if len(w.p.Attributes) > 0 {
		out.WriteString("struct VertexIn {\n")
		for i, a := range w.p.Attributes {
			loc := uint32(i)
			if i < len(w.p.AttributeMeta) {
				loc = w.p.AttributeMeta[i].Location
			}
			out.WriteByte('\t')
			w.writeDeclVarPrefix(out, a, "a", i)
			out.WriteString(" [[attribute(")
			writeUint(out, uint64(loc))
			out.WriteString(")]];\n")
		}
		out.WriteString("};\n\n")
	}

	out.WriteString("struct StageOut {\n\tfloat4 position [[position]];\n")
	for i, v := range w.p.Varyings {
		loc := uint32(i)
		interp := ""
		if i < len(w.p.VaryingMeta) {
			loc = w.p.VaryingMeta[i].Location
			if w.p.VaryingMeta[i].Interpolation == shaderir.InterpFlat {
				interp = " [[flat]]"
			}
		}
		out.WriteByte('\t')
		w.writeDeclVarPrefix(out, v, "v", i)
		out.WriteString(" [[user(locn")
		writeUint(out, uint64(loc))
		out.WriteString(")]]")
		out.WriteString(interp)
		out.WriteString(";\n")
	}
	out.WriteString("};\n\nvertex StageOut ")
	out.WriteString(entry)
	out.WriteByte('(')
	if len(w.p.Attributes) > 0 {
		out.WriteString("VertexIn __in [[stage_in]], ")
	}
	out.WriteString("uint __vertex_id [[vertex_id]], uint __instance_id [[instance_id]]")
	for i, b := range w.p.Bindings {
		out.WriteString(", ")
		w.writeBindingParam(out, i, b)
	}
	if len(w.bufferSizeBindings) > 0 {
		out.WriteString(", constant uint* __nsgo_buffer_sizes [[buffer(")
		writeUint(out, uint64(w.bufferSizesSlot))
		out.WriteString(")]]")
	}
	out.WriteString(") {\n\tStageOut __out = {};\n")
	if len(w.p.Privates) > 0 {
		out.WriteString("\tPrivates privates = {};\n")
	}
	if blockDiscards(w.p.VertexFunc.Block, w.discardHelpers) {
		out.WriteString("\tvolatile bool __discarded = false;\n")
	}
	w.writeBlock(out, w.p.VertexFunc.Block, w.p.VertexFunc.Block, 1, "vertex", nil)
	out.WriteString("\treturn __out;\n}\n\n")
}

// computeDiscardHelpers returns the helper functions that discard the fragment, themselves or through a function they call.
func computeDiscardHelpers(p *shaderir.Program) map[int]bool {
	var helpers map[int]bool
	for changed := true; changed; {
		changed = false
		for i := range p.Funcs {
			f := &p.Funcs[i]
			if !helpers[f.Index] && blockDiscards(f.Block, helpers) {
				if helpers == nil {
					helpers = map[int]bool{}
				}
				helpers[f.Index] = true
				changed = true
			}
		}
	}
	return helpers
}

// blockDiscards reports whether b, a block inside it, or one of the helpers it calls discards the fragment.
func blockDiscards(b *shaderir.Block, helpers map[int]bool) bool {
	if b == nil {
		return false
	}
	var calls func(e shaderir.Expr) bool
	calls = func(e shaderir.Expr) bool {
		return e.Type == shaderir.FunctionExpr && helpers[e.Index] || slices.ContainsFunc(e.Exprs, calls)
	}
	return slices.ContainsFunc(b.Stmts, func(s shaderir.Stmt) bool {
		return s.Type == shaderir.Discard || slices.ContainsFunc(s.Exprs, calls) || slices.ContainsFunc(s.Blocks, func(b *shaderir.Block) bool { return blockDiscards(b, helpers) })
	})
}

func (w *pipeWriter) writeFinishDiscard(out *strings.Builder, indent string) {
	if !w.fragmentDiscards {
		return
	}
	out.WriteString(indent)
	out.WriteString("if (__discarded) {\n")
	out.WriteString(indent)
	out.WriteString("\tdiscard_fragment();\n")
	out.WriteString(indent)
	out.WriteString("}\n")
}

func (w *pipeWriter) writeFragment(out *strings.Builder, entry string) {
	if w.p.VertexFunc.Block == nil {
		out.WriteString("struct StageOut {\n\tfloat4 position [[position]];\n")
		for i, v := range w.p.Varyings {
			loc := uint32(i)
			interp := ""
			if i < len(w.p.VaryingMeta) {
				loc = w.p.VaryingMeta[i].Location
				if w.p.VaryingMeta[i].Interpolation == shaderir.InterpFlat {
					interp = " [[flat]]"
				}
			}
			out.WriteByte('\t')
			w.writeDeclVarPrefix(out, v, "v", i)
			out.WriteString(" [[user(locn")
			writeUint(out, uint64(loc))
			out.WriteString(")]]")
			out.WriteString(interp)
			out.WriteString(";\n")
		}
		out.WriteString("};\n\n")
	}
	writeFragParams := func() {
		out.WriteString("StageOut __in [[stage_in]], bool __front_facing [[front_facing]]")
		for i, b := range w.p.Bindings {
			out.WriteString(", ")
			w.writeBindingParam(out, i, b)
		}
		if len(w.bufferSizeBindings) > 0 {
			out.WriteString(", constant uint* __nsgo_buffer_sizes [[buffer(")
			writeUint(out, uint64(w.bufferSizesSlot))
			out.WriteString(")]]")
		}
	}
	w.fragmentDiscards = blockDiscards(w.p.FragmentFunc.Block, w.discardHelpers)
	if w.p.FragmentVoid {
		out.WriteString("fragment void ")
		out.WriteString(entry)
		out.WriteByte('(')
		writeFragParams()
		out.WriteString(") {\n")
		if len(w.p.Privates) > 0 {
			out.WriteString("\tPrivates privates = {};\n")
		}
		if w.fragmentDiscards {
			out.WriteString("\tvolatile bool __discarded = false;\n")
		}
		w.writeBlock(out, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
		w.writeFinishDiscard(out, "\t")
		out.WriteString("}\n\n")
		return
	}
	if len(w.p.FragmentOutputs) > 0 {
		out.WriteString("struct FragOut {\n")
		depth := w.p.FragDepthOutput()
		for i, ot := range w.p.FragmentOutputs {
			out.WriteByte('\t')
			w.writeDeclVarPrefix(out, ot, "c", i)
			if i == depth {
				out.WriteString(" [[depth(any)]];\n")
				continue
			}
			loc := uint32(i)
			if i < len(w.p.FragmentOutputMeta) {
				loc = w.p.FragmentOutputMeta[i].Location
			}
			out.WriteString(" [[color(")
			writeUint(out, uint64(loc))
			out.WriteString(")]];\n")
		}
		out.WriteString("};\n\nfragment FragOut ")
		out.WriteString(entry)
		out.WriteByte('(')
		writeFragParams()
		out.WriteString(") {\n\tFragOut __fout = {};\n")
		if len(w.p.Privates) > 0 {
			out.WriteString("\tPrivates privates = {};\n")
		}
		if w.fragmentDiscards {
			out.WriteString("\tvolatile bool __discarded = false;\n")
		}
		w.writeBlock(out, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
		w.writeFinishDiscard(out, "\t")
		out.WriteString("\treturn __fout;\n}\n\n")
		return
	}
	out.WriteString("fragment float4 ")
	out.WriteString(entry)
	out.WriteByte('(')
	writeFragParams()
	out.WriteString(") {\n")
	if len(w.p.Privates) > 0 {
		out.WriteString("\tPrivates privates = {};\n")
	}
	if w.fragmentDiscards {
		out.WriteString("\tvolatile bool __discarded = false;\n")
	}
	w.writeBlock(out, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
	out.WriteString("}\n\n")
}

func (w *pipeWriter) writeCompute(out *strings.Builder, entry string) {
	out.WriteString("kernel void ")
	out.WriteString(entry)
	out.WriteString("(uint3 __global_invocation_id [[thread_position_in_grid]], uint3 __local_invocation_id [[thread_position_in_threadgroup]], uint3 __workgroup_id [[threadgroup_position_in_grid]], uint3 __num_workgroups [[threadgroups_per_grid]], uint __local_invocation_index [[thread_index_in_threadgroup]]")
	for i, b := range w.p.Bindings {
		out.WriteString(", ")
		w.writeBindingParam(out, i, b)
	}
	if len(w.bufferSizeBindings) > 0 {
		out.WriteString(", constant uint* __nsgo_buffer_sizes [[buffer(")
		writeUint(out, uint64(w.bufferSizesSlot))
		out.WriteString(")]]")
	}
	out.WriteString(") {\n")
	for i, wt := range w.p.Workgroups {
		out.WriteString("\tthreadgroup ")
		w.writeDeclVarPrefix(out, wt, "W", i)
		out.WriteString(";\n")
	}
	for _, l := range w.zeroWorkgroups() {
		out.WriteString(l)
		out.WriteByte('\n')
	}
	if len(w.p.Privates) > 0 {
		out.WriteString("\tPrivates privates = {};\n")
	}
	if blockDiscards(w.p.ComputeFunc.Block, w.discardHelpers) {
		out.WriteString("\tvolatile bool __discarded = false;\n")
	}
	w.writeBlock(out, w.p.ComputeFunc.Block, w.p.ComputeFunc.Block, 1, "compute", nil)
	out.WriteString("}\n\n")
}

// mslWorkgroupAlign returns the Metal alignment in bytes of a threadgroup
// variable type. Types with alignment < 4 (such as bool, array<bool, N>, or a
// struct of only bools) cannot be zeroed via threadgroup uint* without
// misaligned 4-byte stores.
func mslWorkgroupAlign(t shaderir.Type) int {
	switch t.Main {
	case shaderir.Bool:
		return 1
	case shaderir.Int, shaderir.Uint, shaderir.Float, shaderir.AtomicInt, shaderir.AtomicUint:
		return 4
	case shaderir.Vec2, shaderir.IVec2, shaderir.UVec2, shaderir.Mat2, shaderir.Mat3x2, shaderir.Mat4x2:
		return 8
	case shaderir.Vec3, shaderir.Vec4, shaderir.IVec3, shaderir.IVec4, shaderir.UVec3, shaderir.UVec4,
		shaderir.Mat2x3, shaderir.Mat2x4, shaderir.Mat3, shaderir.Mat3x4, shaderir.Mat4x3, shaderir.Mat4:
		return 16
	case shaderir.Array:
		if len(t.Sub) == 0 {
			return 1
		}
		return mslWorkgroupAlign(t.Sub[0])
	case shaderir.Struct:
		align := 1
		for _, f := range t.Sub {
			align = max(align, mslWorkgroupAlign(f))
		}
		return align
	default:
		return 1
	}
}

// zeroWorkgroups zeroes the workgroup variables before the body runs, as WGSL requires and Metal's threadgroup memory does not do: 4-byte-aligned variables are zeroed by 4-byte words across the workgroup's invocations, variables with smaller alignment are zeroed by bytes to avoid misaligned stores, and a barrier makes the zeros visible to all.
func (w *pipeWriter) zeroWorkgroups() []string {
	if len(w.p.Workgroups) == 0 {
		return nil
	}
	ws := w.p.ComputeFunc.WorkgroupSize
	threads := max(ws[0], 1) * max(ws[1], 1) * max(ws[2], 1)
	var lines []string
	for i, wt := range w.p.Workgroups {
		if mslWorkgroupAlign(wt) >= 4 {
			lines = append(lines,
				fmt.Sprintf("\tfor (uint __i = __local_invocation_index; __i < sizeof(W%d) / 4; __i += %du) { reinterpret_cast<threadgroup uint*>(&W%d)[__i] = 0u; }", i, threads, i),
			)
		} else {
			lines = append(lines,
				fmt.Sprintf("\tfor (uint __i = __local_invocation_index; __i < sizeof(W%d); __i += %du) { reinterpret_cast<threadgroup uchar*>(&W%d)[__i] = 0; }", i, threads, i),
			)
		}
	}
	return append(lines, "\tthreadgroup_barrier(mem_flags::mem_threadgroup);")
}

func (w *pipeWriter) localName(stage string, idx int) string {
	switch stage {
	case "vertex":
		na := len(w.p.Attributes)
		nv := len(w.p.Varyings)
		switch {
		case idx < na:
			return "__in.a" + strconv.Itoa(idx)
		case idx == na:
			return "__out.position"
		case idx < na+nv+1:
			return "__out.v" + strconv.Itoa(idx-na-1)
		}
	case "fragment":
		nv := len(w.p.Varyings)
		no := len(w.p.FragmentOutputs)
		switch {
		case idx == 0:
			return "__in.position"
		case idx < nv+1:
			return "__in.v" + strconv.Itoa(idx-1)
		case idx < nv+1+no:
			return "__fout.c" + strconv.Itoa(idx-nv-1)
		}
	}
	return "l" + strconv.Itoa(idx)
}

type blockEnv struct {
	w     *pipeWriter
	top   *shaderir.Block
	b     *shaderir.Block
	stage string
	fn    *shaderir.Func
}

func (e *blockEnv) LocalType(idx int) shaderir.Type {
	p := e.w.p
	switch e.stage {
	case "vertex":
		na := len(p.Attributes)
		nv := len(p.Varyings)
		switch {
		case idx < na:
			return p.Attributes[idx]
		case idx == na:
			return shaderir.Type{Main: shaderir.Vec4}
		case idx < na+nv+1:
			return p.Varyings[idx-na-1]
		}
	case "fragment":
		nv := len(p.Varyings)
		no := len(p.FragmentOutputs)
		switch {
		case idx == 0:
			return shaderir.Type{Main: shaderir.Vec4}
		case idx < nv+1:
			return p.Varyings[idx-1]
		case idx < nv+1+no:
			return p.FragmentOutputs[idx-nv-1]
		}
	case "helper":
		if e.fn != nil {
			ni := len(e.fn.InParams)
			no := len(e.fn.OutParams)
			if idx < ni {
				return e.fn.InParams[idx]
			}
			if idx < ni+no {
				return e.fn.OutParams[idx-ni]
			}
		}
	}
	if t, ok := findBlockLocalType(e.top, e.b, idx); ok {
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

func (e *blockEnv) UniformType(idx int) shaderir.Type {
	if idx >= 0 && idx < len(e.w.p.Uniforms) {
		return e.w.p.Uniforms[idx]
	}
	return shaderir.Type{}
}

func (e *blockEnv) PrivateType(idx int) shaderir.Type {
	if idx >= 0 && idx < len(e.w.p.Privates) {
		return e.w.p.Privates[idx]
	}
	return shaderir.Type{}
}

func (e *blockEnv) FuncReturn(idx int) shaderir.Type {
	if fn := e.w.funcsByIndex[idx]; fn != nil {
		return fn.Return
	}
	return shaderir.Type{}
}

func (e *blockEnv) BindingType(idx int) shaderir.Type {
	if idx >= 0 && idx < len(e.w.p.Bindings) {
		return e.w.p.Bindings[idx].Type
	}
	return shaderir.Type{}
}

func (e *blockEnv) WorkgroupType(idx int) shaderir.Type {
	if idx >= 0 && idx < len(e.w.p.Workgroups) {
		return e.w.p.Workgroups[idx]
	}
	return shaderir.Type{}
}

func (w *pipeWriter) funcByIndex(idx int) *shaderir.Func {
	return w.funcsByIndex[idx]
}

// emitPackedPtrCall lowers a helper call that passes a packed_float3/int3/uint3
// buffer-struct field to a thread T& parameter via copy-in/copy-out temporaries,
// because Metal forbids binding a non-const unpacked vector reference directly to
// a packed vector member.
func (w *pipeWriter) emitPackedPtrCall(indent string, lhsExpr *shaderir.Expr, call shaderir.Expr, env *blockEnv) ([]string, bool) {
	if call.Type != shaderir.Call || len(call.Exprs) < 2 || call.Exprs[0].Type != shaderir.FunctionExpr {
		return nil, false
	}
	fn := w.funcByIndex(call.Exprs[0].Index)
	if fn == nil {
		return nil, false
	}
	type packedArg struct {
		argIdx   int
		lval     string
		packed   string
		unpacked string
		tmp      string
	}
	var pArgs []packedArg
	for i, a := range call.Exprs[1:] {
		if i >= len(fn.InParams) || !fn.InParams[i].IsPtr() {
			continue
		}
		if packed, unpacked, ok := w.packedVec3Field(a, env); ok {
			pArgs = append(pArgs, packedArg{
				argIdx:   i,
				lval:     w.emitLValue(a, env),
				packed:   packed,
				unpacked: unpacked,
				tmp:      fmt.Sprintf("__ptr%d", i),
			})
		}
	}
	if len(pArgs) == 0 {
		return nil, false
	}
	overrides := map[int]string{}
	lines := []string{indent + "{"}
	for _, pa := range pArgs {
		lines = append(lines, fmt.Sprintf("%s\t%s %s = %s(%s);", indent, pa.unpacked, pa.tmp, pa.unpacked, pa.lval))
		overrides[pa.argIdx] = pa.tmp
	}
	_, bArgs := w.helperBindingParams()
	if w.wgHelpers[fn.Index] {
		for i := range w.p.Workgroups {
			bArgs = append(bArgs, fmt.Sprintf("W%d", i))
		}
	}
	if len(w.p.Privates) > 0 {
		bArgs = append(bArgs, "privates")
	}
	if w.discardHelpers[fn.Index] {
		bArgs = append(bArgs, "__discarded")
	}
	callArgs := make([]string, len(call.Exprs)-1)
	for i, a := range call.Exprs[1:] {
		if tmp, ok := overrides[i]; ok {
			callArgs[i] = tmp
		} else if i < len(fn.InParams) && fn.InParams[i].IsPtr() {
			callArgs[i] = w.emitLValue(a, env)
		} else {
			callArgs[i] = w.emitExpr(a, env)
		}
	}
	callStr := fmt.Sprintf("F%d(%s)", fn.Index, strings.Join(append(bArgs, callArgs...), ", "))
	if lhsExpr != nil {
		lhs := w.emitLValue(*lhsExpr, env)
		if packed, _, ok := w.packedVec3Field(*lhsExpr, env); ok {
			callStr = fmt.Sprintf("%s(%s)", packed, callStr)
		}
		lines = append(lines, fmt.Sprintf("%s\t%s = %s;", indent, lhs, callStr))
	} else {
		lines = append(lines, fmt.Sprintf("%s\t%s;", indent, callStr))
	}
	for _, pa := range pArgs {
		lines = append(lines, fmt.Sprintf("%s\t%s = %s(%s);", indent, pa.lval, pa.packed, pa.tmp))
	}
	lines = append(lines, indent+"}")
	return lines, true
}

func (w *pipeWriter) packedVec3Field(e shaderir.Expr, env *blockEnv) (packed, unpacked string, ok bool) {
	if len(w.bufferStructIdx) == 0 || e.Type != shaderir.FieldSelector || len(e.Exprs) < 2 || e.Exprs[1].Type != shaderir.StructMember {
		return "", "", false
	}
	baseType := shaderir.TypeOf(&e.Exprs[0], env)
	if baseType.Main != shaderir.Struct {
		return "", "", false
	}
	idx := e.Exprs[1].Index
	if idx < 0 || idx >= len(baseType.Sub) {
		return "", "", false
	}
	packed, unpacked, ok = packedVec3TypeName(baseType.Sub[idx].Main)
	if !ok || !w.isBufferStruct(baseType) {
		return "", "", false
	}
	return packed, unpacked, true
}

func writeConstLit(out *strings.Builder, c shaderir.Const, unsigned bool) {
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
		out.WriteByte('f')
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

func (w *pipeWriter) writeBlock(out *strings.Builder, top, b *shaderir.Block, level int, stage string, fn *shaderir.Func) {
	if b == nil {
		return
	}
	env := &blockEnv{w: w, top: top, b: b, stage: stage, fn: fn}
	indent := indentTabs(level)
	for i, lt := range b.LocalVars {
		switch lt.Main {
		case shaderir.None:
		case shaderir.RayQuery:
			out.WriteString(indent)
			w.writeDeclVarPrefix(out, lt, "l", b.LocalVarIndexOffset+i)
			out.WriteString(";\n")
		default:
			out.WriteString(indent)
			w.writeDeclVarPrefix(out, lt, "l", b.LocalVarIndexOffset+i)
			out.WriteString(" = {};\n")
		}
	}
	for si := range b.Stmts {
		s := &b.Stmts[si]
		switch s.Type {
		case shaderir.ExprStmt:
			if s.Exprs[0].Type == shaderir.Call && len(s.Exprs[0].Exprs) >= 4 && s.Exprs[0].Exprs[0].BuiltinFunc == shaderir.AtomicCompareExchangeWeak {
				call := &s.Exprs[0]
				scalarStr := "int"
				if call.Unsigned || shaderir.TypeOf(&call.Exprs[1], env).Main == shaderir.AtomicUint {
					scalarStr = "uint"
				}
				out.WriteString(indent)
				out.WriteString("{\n")
				out.WriteString(indent)
				out.WriteByte('\t')
				out.WriteString(scalarStr)
				out.WriteString(" __expected = ")
				w.writeExpr(out, &call.Exprs[2], env)
				out.WriteString(";\n")
				out.WriteString(indent)
				out.WriteString("\tatomic_compare_exchange_weak_explicit(&(")
				w.writeLValue(out, &call.Exprs[1], env)
				out.WriteString("), &__expected, ")
				w.writeExpr(out, &call.Exprs[3], env)
				out.WriteString(", memory_order_relaxed, memory_order_relaxed);\n")
				out.WriteString(indent)
				out.WriteString("}\n")
				break
			}
			if len(w.bufferStructIdx) > 0 {
				if packedLines, ok := w.emitPackedPtrCall(indent, nil, s.Exprs[0], env); ok {
					writeLines(out, packedLines)
					break
				}
			}
			out.WriteString(indent)
			w.writeExpr(out, &s.Exprs[0], env)
			out.WriteString(";\n")
		case shaderir.BlockStmt:
			out.WriteString(indent)
			out.WriteString("{\n")
			w.writeBlock(out, top, s.Blocks[0], level+1, stage, fn)
			out.WriteString(indent)
			out.WriteString("}\n")
		case shaderir.Assign:
			if s.Exprs[1].Type == shaderir.Call && len(s.Exprs[1].Exprs) >= 4 && s.Exprs[1].Exprs[0].BuiltinFunc == shaderir.AtomicCompareExchangeWeak {
				call := &s.Exprs[1]
				scalar := shaderir.Int
				scalarStr := "int"
				if call.Unsigned || shaderir.TypeOf(&call.Exprs[1], env).Main == shaderir.AtomicUint {
					scalar = shaderir.Uint
					scalarStr = "uint"
				}
				resName := w.typeStr(shaderir.AtomicCompareExchangeResultType(scalar))
				out.WriteString(indent)
				out.WriteString("{\n")
				out.WriteString(indent)
				out.WriteByte('\t')
				out.WriteString(scalarStr)
				out.WriteString(" __expected = ")
				w.writeExpr(out, &call.Exprs[2], env)
				out.WriteString(";\n")
				out.WriteString(indent)
				out.WriteString("\tbool __exchanged = atomic_compare_exchange_weak_explicit(&(")
				w.writeLValue(out, &call.Exprs[1], env)
				out.WriteString("), &__expected, ")
				w.writeExpr(out, &call.Exprs[3], env)
				out.WriteString(", memory_order_relaxed, memory_order_relaxed);\n")
				out.WriteString(indent)
				out.WriteByte('\t')
				w.writeLValue(out, &s.Exprs[0], env)
				out.WriteString(" = ")
				out.WriteString(resName)
				out.WriteString("{__expected, __exchanged};\n")
				out.WriteString(indent)
				out.WriteString("}\n")
				break
			}
			if len(w.bufferStructIdx) > 0 {
				if packedLines, ok := w.emitPackedPtrCall(indent, &s.Exprs[0], s.Exprs[1], env); ok {
					writeLines(out, packedLines)
					break
				}
			}
			out.WriteString(indent)
			w.writeLValue(out, &s.Exprs[0], env)
			out.WriteString(" = ")
			if packed, _, ok := w.packedVec3Field(s.Exprs[0], env); ok {
				out.WriteString(packed)
				out.WriteByte('(')
				w.writeExpr(out, &s.Exprs[1], env)
				out.WriteString(");\n")
			} else {
				w.writeExpr(out, &s.Exprs[1], env)
				out.WriteString(";\n")
			}
		case shaderir.Init:
			if env.LocalType(s.InitIndex).Main == shaderir.RayQuery {
				break
			}
			out.WriteString(indent)
			w.writeLocalName(out, stage, s.InitIndex)
			out.WriteString(" = {};\n")
		case shaderir.If:
			out.WriteString(indent)
			out.WriteString("if (")
			w.writeExpr(out, &s.Exprs[0], env)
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
			out.WriteString(indent)
			if s.IsForeverLoop() {
				out.WriteString("for (;;) {\n")
			} else {
				out.WriteString("for (")
				out.WriteString(w.typeStr(s.ForVarType))
				out.WriteByte(' ')
				w.writeLocalName(out, stage, s.ForVarIndex)
				out.WriteString(" = ")
				if len(s.Exprs) >= 2 {
					w.writeExpr(out, &s.Exprs[0], env)
				} else {
					writeConstLit(out, s.ForInit, s.ForVarType.Main == shaderir.Uint)
				}
				out.WriteString("; ")
				w.writeLocalName(out, stage, s.ForVarIndex)
				out.WriteByte(' ')
				out.WriteString(opString(s.ForOp))
				out.WriteByte(' ')
				if len(s.Exprs) >= 2 {
					w.writeExpr(out, &s.Exprs[1], env)
				} else {
					writeConstLit(out, s.ForEnd, s.ForVarType.Main == shaderir.Uint)
				}
				out.WriteString("; ")
				w.writeLocalName(out, stage, s.ForVarIndex)
				out.WriteString(" += ")
				writeConstLit(out, s.ForDelta, s.ForVarType.Main == shaderir.Uint)
				out.WriteString(") {\n")
			}
			head, tail, deeper := w.loops.enter(s.Blocks[0], indentTabs(level+1))
			writeLines(out, head)
			w.writeBlock(out, top, s.Blocks[0], level+1+deeper, stage, fn)
			writeLines(out, tail)
			w.loops.leave()
			out.WriteString(indent)
			out.WriteString("}\n")
		case shaderir.Continue:
			writeLines(out, w.loops.continueLines(indent))
		case shaderir.Break:
			writeLines(out, w.loops.breakLines(indent))
		case shaderir.Return:
			if stage == "vertex" {
				out.WriteString(indent)
				out.WriteString("return __out;\n")
			} else if stage == "fragment" && len(w.p.FragmentOutputs) > 0 {
				w.writeFinishDiscard(out, indent)
				out.WriteString(indent)
				out.WriteString("return __fout;\n")
			} else if len(s.Exprs) == 0 {
				if stage == "fragment" {
					w.writeFinishDiscard(out, indent)
				}
				out.WriteString(indent)
				out.WriteString("return;\n")
			} else if stage == "fragment" && w.fragmentDiscards {
				out.WriteString(indent)
				out.WriteString("{\n")
				out.WriteString(indent)
				out.WriteString("\tfloat4 __color = ")
				w.writeExpr(out, &s.Exprs[0], env)
				out.WriteString(";\n")
				w.writeFinishDiscard(out, indent+"\t")
				out.WriteString(indent)
				out.WriteString("\treturn __color;\n")
				out.WriteString(indent)
				out.WriteString("}\n")
			} else {
				out.WriteString(indent)
				out.WriteString("return ")
				w.writeExpr(out, &s.Exprs[0], env)
				out.WriteString(";\n")
			}
		case shaderir.Discard:
			out.WriteString(indent)
			out.WriteString("__discarded = true;\n")
			out.WriteString(indent)
			out.WriteString("discard_fragment();\n")
		}
	}
}

func (w *pipeWriter) emitLValue(e shaderir.Expr, env *blockEnv) string {
	var sb strings.Builder
	w.writeLValue(&sb, &e, env)
	return sb.String()
}

func (w *pipeWriter) writeLValue(out *strings.Builder, e *shaderir.Expr, env *blockEnv) {
	switch e.Type {
	case shaderir.FieldSelector:
		out.WriteByte('(')
		w.writeLValue(out, &e.Exprs[0], env)
		switch m := &e.Exprs[1]; m.Type {
		case shaderir.SwizzlingExpr:
			out.WriteString(").")
			out.WriteString(m.Swizzling)
			return
		case shaderir.StructMember:
			out.WriteString(").M")
			writeInt(out, m.Index)
			return
		}
		out.WriteByte(')')
		return
	case shaderir.Index:
		out.WriteByte('(')
		w.writeLValue(out, &e.Exprs[0], env)
		out.WriteString(")[")
		w.writeExpr(out, &e.Exprs[1], env)
		out.WriteByte(']')
		return
	}
	w.writeExpr(out, e, env)
}

func (w *pipeWriter) emitExpr(e shaderir.Expr, env *blockEnv) string {
	var sb strings.Builder
	w.writeExpr(&sb, &e, env)
	return sb.String()
}

func (w *pipeWriter) writeExpr(out *strings.Builder, e *shaderir.Expr, env *blockEnv) {
	switch e.Type {
	case shaderir.NumberExpr:
		writeConstLit(out, e.Const, e.Unsigned)
	case shaderir.LocalVariable:
		w.writeLocalName(out, env.stage, e.Index)
	case shaderir.BindingVariable:
		out.WriteByte('B')
		writeInt(out, e.Index)
	case shaderir.PrivateVariable:
		out.WriteString("privates.P")
		writeInt(out, e.Index)
	case shaderir.WorkgroupVariable:
		out.WriteByte('W')
		writeInt(out, e.Index)
	case shaderir.BuiltinInput:
		switch shaderir.StageBuiltin(e.Index) {
		case shaderir.BuiltinVertexIndex:
			out.WriteString("__vertex_id")
		case shaderir.BuiltinInstanceIndex:
			out.WriteString("__instance_id")
		case shaderir.BuiltinFrontFacing:
			out.WriteString("__front_facing")
		case shaderir.BuiltinPosition:
			out.WriteString("__in.position")
		case shaderir.BuiltinGlobalInvocationID:
			out.WriteString("__global_invocation_id")
		case shaderir.BuiltinLocalInvocationID:
			out.WriteString("__local_invocation_id")
		case shaderir.BuiltinWorkgroupID:
			out.WriteString("__workgroup_id")
		case shaderir.BuiltinNumWorkgroups:
			out.WriteString("__num_workgroups")
		case shaderir.BuiltinLocalInvocationIndex:
			out.WriteString("__local_invocation_index")
		}
	case shaderir.StructConstruct:
		name := w.typeStr(*e.StructType)
		if len(e.Exprs) == 0 {
			out.WriteString(name)
			out.WriteString("{}")
			return
		}
		if w.isBufferStruct(*e.StructType) {
			w.markNeedStructCtor(name)
			out.WriteString("__make_")
			out.WriteString(name)
			out.WriteByte('(')
			for i := range e.Exprs {
				if i > 0 {
					out.WriteString(", ")
				}
				w.writeExpr(out, &e.Exprs[i], env)
			}
			out.WriteByte(')')
			return
		}
		out.WriteString(name)
		out.WriteByte('{')
		for i := range e.Exprs {
			if i > 0 {
				out.WriteString(", ")
			}
			w.writeExpr(out, &e.Exprs[i], env)
		}
		out.WriteByte('}')
	case shaderir.Unary:
		out.WriteByte('(')
		out.WriteString(opString(e.Op))
		w.writeExpr(out, &e.Exprs[0], env)
		out.WriteByte(')')
	case shaderir.Binary:
		out.WriteByte('(')
		w.writeExpr(out, &e.Exprs[0], env)
		out.WriteByte(' ')
		out.WriteString(opString(e.Op))
		out.WriteByte(' ')
		w.writeExpr(out, &e.Exprs[1], env)
		out.WriteByte(')')
	case shaderir.Selection:
		out.WriteString("((")
		w.writeExpr(out, &e.Exprs[0], env)
		out.WriteString(") ? (")
		w.writeExpr(out, &e.Exprs[1], env)
		out.WriteString(") : (")
		w.writeExpr(out, &e.Exprs[2], env)
		out.WriteString("))")
	case shaderir.FieldSelector:
		switch m := &e.Exprs[1]; m.Type {
		case shaderir.SwizzlingExpr:
			out.WriteByte('(')
			w.writeExpr(out, &e.Exprs[0], env)
			out.WriteString(").")
			out.WriteString(m.Swizzling)
		case shaderir.StructMember:
			if _, unpacked, ok := w.packedVec3Field(*e, env); ok {
				out.WriteString(unpacked)
				out.WriteString("((")
				w.writeExpr(out, &e.Exprs[0], env)
				out.WriteString(").M")
				writeInt(out, m.Index)
				out.WriteByte(')')
				return
			}
			out.WriteByte('(')
			w.writeExpr(out, &e.Exprs[0], env)
			out.WriteString(").M")
			writeInt(out, m.Index)
		}
	case shaderir.Index:
		out.WriteByte('(')
		w.writeExpr(out, &e.Exprs[0], env)
		out.WriteString(")[")
		w.writeExpr(out, &e.Exprs[1], env)
		out.WriteByte(']')
	case shaderir.Call:
		callee := &e.Exprs[0]
		if callee.Type == shaderir.FunctionExpr {
			fn := w.funcByIndex(callee.Index)
			_, cachedArgs := w.helperBindingParams()
			out.WriteByte('F')
			writeInt(out, callee.Index)
			out.WriteByte('(')
			first := true
			for _, a := range cachedArgs {
				if !first {
					out.WriteString(", ")
				}
				first = false
				out.WriteString(a)
			}
			if w.wgHelpers[callee.Index] {
				for i := range w.p.Workgroups {
					if !first {
						out.WriteString(", ")
					}
					first = false
					out.WriteByte('W')
					writeInt(out, i)
				}
			}
			if len(w.p.Privates) > 0 {
				if !first {
					out.WriteString(", ")
				}
				first = false
				out.WriteString("privates")
			}
			if w.discardHelpers[callee.Index] {
				if !first {
					out.WriteString(", ")
				}
				first = false
				out.WriteString("__discarded")
			}
			for i := 1; i < len(e.Exprs); i++ {
				if !first {
					out.WriteString(", ")
				}
				first = false
				argIdx := i - 1
				if fn != nil && argIdx < len(fn.InParams) && fn.InParams[argIdx].IsPtr() {
					w.writeLValue(out, &e.Exprs[i], env)
				} else {
					w.writeExpr(out, &e.Exprs[i], env)
				}
			}
			out.WriteByte(')')
			return
		}
		nArgs := len(e.Exprs) - 1
		var texKind shaderir.BasicType
		if nArgs > 0 {
			texKind = w.texType(e.Exprs[1])
		}
		writeArgs := func(from int) {
			for i := from; i < len(e.Exprs); i++ {
				if i > from {
					out.WriteString(", ")
				}
				w.writeExpr(out, &e.Exprs[i], env)
			}
		}
		switch callee.BuiltinFunc {
		case shaderir.RayQueryInitialize:
			out.WriteString("__nsgo_rq_init(")
			writeArgs(1)
			out.WriteByte(')')
		case shaderir.RayQueryProceed:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".next()")
		case shaderir.RayQueryConfirmIntersection:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".commit_triangle_intersection()")
		case shaderir.RayQueryTerminate:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".abort()")
		case shaderir.RayQueryGetCommittedIntersection:
			out.WriteString("__nsgo_rq_committed(")
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteByte(')')
		case shaderir.RayQueryGetCandidateIntersection:
			out.WriteString("__nsgo_rq_candidate(")
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteByte(')')
		case shaderir.TextureSample:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".sample(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			if texKind == shaderir.Texture2DArray && nArgs >= 4 {
				w.writeExpr(out, &e.Exprs[3], env)
				out.WriteString(", uint(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString("))")
				return
			}
			writeArgs(3)
			out.WriteByte(')')
		case shaderir.TextureSampleLevel:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".sample(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], env)
			if texKind == shaderir.Texture2DArray && nArgs >= 5 {
				out.WriteString(", uint(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString("), level(")
				w.writeExpr(out, &e.Exprs[5], env)
				out.WriteString("))")
				return
			}
			out.WriteString(", level(")
			w.writeExpr(out, &e.Exprs[4], env)
			out.WriteByte(')')
			if nArgs >= 5 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], env)
			}
			out.WriteByte(')')
		case shaderir.TextureSampleBias:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".sample(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], env)
			if texKind == shaderir.Texture2DArray && nArgs >= 5 {
				out.WriteString(", uint(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString("), bias(")
				w.writeExpr(out, &e.Exprs[5], env)
				out.WriteString("))")
				return
			}
			out.WriteString(", bias(")
			w.writeExpr(out, &e.Exprs[4], env)
			out.WriteByte(')')
			if nArgs >= 5 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], env)
			}
			out.WriteByte(')')
		case shaderir.TextureSampleGrad:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".sample(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], env)
			if texKind == shaderir.Texture2DArray && nArgs >= 6 {
				out.WriteString(", uint(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString("), gradient2d(")
				w.writeExpr(out, &e.Exprs[5], env)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[6], env)
				out.WriteString("))")
				return
			}
			if texKind == shaderir.TextureCube && nArgs >= 5 {
				out.WriteString(", gradientcube(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], env)
				out.WriteString("))")
				return
			}
			if texKind == shaderir.Texture3D && nArgs >= 5 {
				out.WriteString(", gradient3d(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], env)
				out.WriteByte(')')
				if nArgs >= 6 {
					out.WriteString(", ")
					w.writeExpr(out, &e.Exprs[6], env)
				}
				out.WriteByte(')')
				return
			}
			out.WriteString(", gradient2d(")
			w.writeExpr(out, &e.Exprs[4], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[5], env)
			out.WriteByte(')')
			if nArgs >= 6 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[6], env)
			}
			out.WriteByte(')')
		case shaderir.TextureSampleCompare:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".sample_compare(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[4], env)
			if nArgs >= 5 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], env)
			}
			out.WriteByte(')')
		case shaderir.TextureSampleCompareLevel:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".sample_compare(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[4], env)
			out.WriteString(", level(0)")
			if nArgs >= 5 {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[5], env)
			}
			out.WriteByte(')')
		case shaderir.TextureLoad:
			w.writeExpr(out, &e.Exprs[1], env)
			if e.Exprs[1].Type == shaderir.BindingVariable && e.Exprs[1].Index >= 0 && e.Exprs[1].Index < len(w.p.Bindings) && w.p.Bindings[e.Exprs[1].Index].Kind == shaderir.BindingStorageTexture {
				if texKind == shaderir.TextureStorage3D {
					out.WriteString(".read(uint3(")
				} else {
					out.WriteString(".read(uint2(")
				}
				w.writeExpr(out, &e.Exprs[2], env)
				out.WriteString("))")
				return
			}
			if texKind == shaderir.Texture2DArray && nArgs >= 4 {
				out.WriteString(".read(uint2(")
				w.writeExpr(out, &e.Exprs[2], env)
				out.WriteString("), uint(")
				w.writeExpr(out, &e.Exprs[3], env)
				out.WriteString("), uint(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString("))")
				return
			}
			if texKind == shaderir.Texture3D {
				out.WriteString(".read(uint3(")
			} else {
				out.WriteString(".read(uint2(")
			}
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString("), uint(")
			w.writeExpr(out, &e.Exprs[3], env)
			out.WriteString("))")
		case shaderir.TextureDimensions:
			t0 := w.emitExpr(e.Exprs[1], env)
			if texKind == shaderir.TextureStorage3D {
				fmt.Fprintf(out, "uint3(%s.get_width(), %s.get_height(), %s.get_depth())", t0, t0, t0)
				return
			}
			if texKind == shaderir.Texture3D {
				if nArgs >= 2 {
					lod := w.emitExpr(e.Exprs[2], env)
					fmt.Fprintf(out, "uint3(%s.get_width(uint(%s)), %s.get_height(uint(%s)), %s.get_depth(uint(%s)))", t0, lod, t0, lod, t0, lod)
					return
				}
				fmt.Fprintf(out, "uint3(%s.get_width(), %s.get_height(), %s.get_depth())", t0, t0, t0)
				return
			}
			if nArgs >= 2 {
				lod := w.emitExpr(e.Exprs[2], env)
				fmt.Fprintf(out, "uint2(%s.get_width(uint(%s)), %s.get_height(uint(%s)))", t0, lod, t0, lod)
				return
			}
			fmt.Fprintf(out, "uint2(%s.get_width(), %s.get_height())", t0, t0)
		case shaderir.TextureStore:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".write(")
			w.writeExpr(out, &e.Exprs[3], env)
			if texKind == shaderir.TextureStorage3D {
				out.WriteString(", uint3(")
			} else {
				out.WriteString(", uint2(")
			}
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString("))")
		case shaderir.ArrayLength:
			if nArgs > 0 {
				if bIdx, baseOff, stride, ok := w.resolveArrayLength(e.Exprs[1]); ok {
					if sizeIdx, exists := w.bufferSizeIndex[bIdx]; exists {
						if baseOff == 0 {
							out.WriteString("(__nsgo_buffer_sizes[")
							writeInt(out, sizeIdx)
							out.WriteString("] / ")
							writeInt(out, stride)
							out.WriteString("u)")
							return
						}
						out.WriteString("((max(__nsgo_buffer_sizes[")
						writeInt(out, sizeIdx)
						out.WriteString("], ")
						writeInt(out, baseOff)
						out.WriteString("u) - ")
						writeInt(out, baseOff)
						out.WriteString("u) / ")
						writeInt(out, stride)
						out.WriteString("u)")
						return
					}
				}
			}
			out.WriteString("0u")
		case shaderir.WorkgroupBarrier:
			out.WriteString("threadgroup_barrier(mem_flags::mem_threadgroup)")
		case shaderir.StorageBarrier:
			out.WriteString("threadgroup_barrier(mem_flags::mem_device)")
		case shaderir.AtomicLoad:
			out.WriteString("atomic_load_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), memory_order_relaxed)")
		case shaderir.AtomicStore:
			out.WriteString("atomic_store_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.AtomicAdd:
			out.WriteString("atomic_fetch_add_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.AtomicSub:
			out.WriteString("atomic_fetch_sub_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.AtomicMax:
			out.WriteString("atomic_fetch_max_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.AtomicMin:
			out.WriteString("atomic_fetch_min_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.AtomicAnd:
			out.WriteString("atomic_fetch_and_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.AtomicOr:
			out.WriteString("atomic_fetch_or_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.AtomicXor:
			out.WriteString("atomic_fetch_xor_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.AtomicExchange:
			out.WriteString("atomic_exchange_explicit(&(")
			w.writeLValue(out, &e.Exprs[1], env)
			out.WriteString("), ")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", memory_order_relaxed)")
		case shaderir.Atan2:
			out.WriteString("atan2(")
			writeArgs(1)
			out.WriteByte(')')
		default:
			out.WriteString(builtinFuncString(callee.BuiltinFunc))
			out.WriteByte('(')
			writeArgs(1)
			out.WriteByte(')')
		}
	default:
		out.WriteByte('0')
	}
}

func (w *pipeWriter) texType(e shaderir.Expr) shaderir.BasicType {
	if e.Type == shaderir.BindingVariable && e.Index >= 0 && e.Index < len(w.p.Bindings) {
		return w.p.Bindings[e.Index].Type.Main
	}
	return shaderir.Texture2D
}

func constLit(c shaderir.Const, unsigned bool) string {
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
		return s + "f"
	}
	return "0"
}
