package hlsl

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// RegisterBinding records the HLSL register (bN, tN, or sN) assigned to a
// WGSL @group(G) @binding(B) resource.
type RegisterBinding struct {
	Group    uint32
	Binding  uint32
	Kind     shaderir.BindingKind
	Register uint32
}

// PipelineSource holds HLSL Shader Model 5.0 vertex, pixel, and/or compute shader sources and register bindings compiled from a GPU pipeline shaderir.Program.
type PipelineSource struct {
	VertexSource  string
	PixelSource   string
	ComputeSource string
	VertexEntry   string
	PixelEntry    string
	ComputeEntry  string
	WorkgroupSize [3]uint32
	// Registers are the bindings' registers in ComputeSource. Uniform buffers, textures, read-only storage buffers and samplers have the same ones in every stage.
	Registers []RegisterBinding
	// VertexRegisters and PixelRegisters are the registers in VertexSource and PixelSource. Of the read-write storage buffers and storage textures they hold only those the stage uses.
	//
	// VertexRegisters lists a constant buffer of shaderir.DrawBaseGroup when VertexSource reads vertex_index or instance_index, laid out as the last 16 bytes of an indirect draw's arguments, indexed or not: two unused words, the first or base vertex, which SV_VertexID leaves out, and the first instance, which SV_InstanceID does.
	VertexRegisters       []RegisterBinding
	PixelRegisters        []RegisterBinding
	HasNumWorkgroups      bool
	NumWorkgroupsRegister uint32
}

// maxUAVSlots is how many unordered access view slots Direct3D 11.1 has (D3D11_1_UAV_SLOT_COUNT).
const maxUAVSlots = 64

func isUAVBinding(k shaderir.BindingKind) bool {
	return k == shaderir.BindingStorageBufferReadWrite || k == shaderir.BindingStorageTexture
}

// graphicsUAVRegisters gives p's read-write storage buffers and storage textures their registers in the vertex and pixel shaders, whose UAVs share one row of slots with the pass's render targets, which take the first ones. The fragment stage's count down from u7, the last slot of feature level 11_0, so they stay clear of the targets, and those past the eighth go on from u8. The ones only the vertex stage uses count down from u63, as that stage needs feature level 11_1 and may come from a program that does not know the fragment's. What neither stage uses takes the slots left, which no source reads.
func graphicsUAVRegisters(p *shaderir.Program, vertexUses, fragmentUses []bool) ([]uint32, error) {
	regs := make([]uint32, len(p.Bindings))
	var fragment, vertex, unused []int
	for i, b := range p.Bindings {
		switch {
		case !isUAVBinding(b.Kind):
		case fragmentUses[i]:
			fragment = append(fragment, i)
		case vertexUses[i]:
			vertex = append(vertex, i)
		default:
			unused = append(unused, i)
		}
	}
	next := uint32(max(len(fragment), 8))
	if int(next)+len(vertex)+len(unused) > maxUAVSlots {
		return nil, fmt.Errorf("hlsl: Direct3D 11 has no slots for %d read-write storage buffers and storage textures", len(fragment)+len(vertex)+len(unused))
	}
	for n, i := range fragment {
		if n < 8 {
			regs[i] = uint32(7 - n)
		} else {
			regs[i] = uint32(n)
		}
	}
	for n, i := range vertex {
		regs[i] = uint32(maxUAVSlots - 1 - n)
	}
	for _, i := range unused {
		regs[i] = next
		next++
	}
	return regs, nil
}

// CompilePipeline emits HLSL SM 5.0 vertex, pixel, and/or compute shaders for a 3D GPU pipeline program.
func CompilePipeline(p *shaderir.Program) (PipelineSource, error) {
	if p == nil {
		return PipelineSource{}, fmt.Errorf("hlsl: nil program")
	}
	if p.UsesRayQuery() {
		// DXR 1.1's RayQuery needs Direct3D 12; Direct3D 11's HLSL has none.
		return PipelineSource{}, fmt.Errorf("hlsl: ray queries are not supported on Direct3D 11")
	}
	p = p.WithoutDeadCode()
	// Every storage buffer uses a raw byte-address view (ByteAddressBuffer / RWByteAddressBuffer)
	// so one D3D11 buffer can be bound as storage, vertex, index, and indirect-argument buffer
	// across shaders with different WGSL element types and exact WGSL byte offsets.
	rawBindings := make([]bool, len(p.Bindings))
	hasRawBindings := false
	for i, b := range p.Bindings {
		switch b.Kind {
		case shaderir.BindingStorageBufferRead, shaderir.BindingStorageBufferReadWrite:
			rawBindings[i] = true
			hasRawBindings = true
		}
	}
	w := &pipeWriter{
		p:              p,
		bindingReg:     make([]uint32, len(p.Bindings)),
		rawBindings:    rawBindings,
		hasRawBindings: hasRawBindings,
	}
	if len(p.Funcs) > 0 {
		w.funcsByIndex = make(map[int]*shaderir.Func, len(p.Funcs))
		for i := range p.Funcs {
			w.funcsByIndex[p.Funcs[i].Index] = &p.Funcs[i]
		}
	}
	var bReg, tReg, uReg, sReg uint32
	for i, b := range p.Bindings {
		switch b.Kind {
		case shaderir.BindingUniformBuffer:
			w.typeStr(b.Type)
			w.bindingReg[i] = bReg
			w.regs = append(w.regs, RegisterBinding{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Register: bReg})
			bReg++
		case shaderir.BindingStorageBufferRead, shaderir.BindingTexture:
			w.bindingReg[i] = tReg
			w.regs = append(w.regs, RegisterBinding{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Register: tReg})
			tReg++
		case shaderir.BindingStorageBufferReadWrite, shaderir.BindingStorageTexture:
			w.bindingReg[i] = uReg
			w.regs = append(w.regs, RegisterBinding{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Register: uReg})
			uReg++
		case shaderir.BindingSampler:
			w.bindingReg[i] = sReg
			w.regs = append(w.regs, RegisterBinding{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Register: sReg})
			sReg++
		}
	}
	vertexUses, fragmentUses := p.UsedBindings(p.VertexFunc.Block), p.UsedBindings(p.FragmentFunc.Block)
	uavRegs, err := graphicsUAVRegisters(p, vertexUses, fragmentUses)
	if err != nil {
		return PipelineSource{}, err
	}
	graphicsReg := slices.Clone(w.bindingReg)
	var vertexRegs, pixelRegs []RegisterBinding
	for i, b := range p.Bindings {
		uav := isUAVBinding(b.Kind)
		if uav {
			graphicsReg[i] = uavRegs[i]
		}
		rb := RegisterBinding{Group: b.Group, Binding: b.Binding, Kind: b.Kind, Register: graphicsReg[i]}
		if !uav || vertexUses[i] {
			vertexRegs = append(vertexRegs, rb)
		}
		if !uav || fragmentUses[i] {
			pixelRegs = append(pixelRegs, rb)
		}
	}
	for _, wt := range p.Workgroups {
		elem := wt
		for elem.Main == shaderir.Array && len(elem.Sub) > 0 {
			elem = elem.Sub[0]
		}
		w.typeStr(elem)
	}
	for i, pv := range p.Privates {
		var leaves []flatPrivLeaf
		collectFlatPrivLeaves(fmt.Sprintf("P%d", i), pv, &leaves)
		for _, leaf := range leaves {
			w.typeStr(leaf.typ)
		}
	}

	vEntry, pEntry, cEntry := resolveEntryNames(p)

	var vsHelpers, psHelpers, csHelpers strings.Builder
	if len(p.Funcs) > 0 {
		wgHelpers := p.ComputeOnlyHelpers()
		fragHelpers := p.FragmentOnlyHelpers()
		var fBuf strings.Builder
		for _, f := range p.FuncsInCallOrder() {
			fBuf.Reset()
			w.writeHelper(&fBuf, f)
			fs := fBuf.String()
			if !wgHelpers[f.Index] && !fragHelpers[f.Index] {
				vsHelpers.WriteString(fs)
			}
			if !wgHelpers[f.Index] {
				psHelpers.WriteString(fs)
			}
			if !fragHelpers[f.Index] {
				csHelpers.WriteString(fs)
			}
		}
	}

	var vsBody, psBody, csBody strings.Builder
	if p.VertexFunc.Block != nil {
		vsBody.Grow(1024)
		w.writeVertex(&vsBody, vEntry)
	}
	if p.FragmentFunc.Block != nil {
		psBody.Grow(1024)
		w.writePixel(&psBody, pEntry)
	}
	if p.ComputeFunc.Block != nil {
		csBody.Grow(1024)
		w.writeCompute(&csBody, cEntry)
	}
	if w.storageErr != nil {
		return PipelineSource{}, w.storageErr
	}
	var varyings strings.Builder
	if p.VertexFunc.Block != nil || p.FragmentFunc.Block != nil {
		w.writeVaryingsStruct(&varyings)
	}

	var typesBuf strings.Builder
	typesBuf.Grow(1024)
	typesBuf.WriteString(utilFuncs)
	typesBuf.WriteString("\n\n")
	for i, st := range w.valueTypes {
		if st.Main == shaderir.Array {
			typesBuf.WriteString("typedef ")
			typesBuf.WriteString(w.typeStr(st.Sub[0]))
			typesBuf.WriteString(" A")
			writeInt(&typesBuf, i)
			typesBuf.WriteByte('[')
			writeInt(&typesBuf, st.Length)
			typesBuf.WriteString("];\n")
			continue
		}
		name := indexedName("S", i)
		typesBuf.WriteString("struct ")
		typesBuf.WriteString(name)
		typesBuf.WriteString(" {\n")
		w.writePaddedStructFields(&typesBuf, st)
		typesBuf.WriteString("};\n\n")
		if w.needStructCtor[name] {
			typesBuf.WriteString(name)
			typesBuf.WriteString(" __make_")
			typesBuf.WriteString(name)
			typesBuf.WriteByte('(')
			for j, m := range st.Sub {
				if j > 0 {
					typesBuf.WriteString(", ")
				}
				w.writeDeclVarPrefix(&typesBuf, m, "a", j)
			}
			typesBuf.WriteString(") {\n\t")
			typesBuf.WriteString(name)
			typesBuf.WriteString(" r = (")
			typesBuf.WriteString(name)
			typesBuf.WriteString(")0;\n")
			for j := range st.Sub {
				typesBuf.WriteString("\tr.M")
				writeInt(&typesBuf, j)
				typesBuf.WriteString(" = a")
				writeInt(&typesBuf, j)
				typesBuf.WriteString(";\n")
			}
			typesBuf.WriteString("\treturn r;\n}\n\n")
		}
	}
	for i, rt := range w.arrayReturnTypes {
		typesBuf.WriteString("struct R")
		writeInt(&typesBuf, i)
		typesBuf.WriteString(" {\n\t")
		w.writeDeclVar(&typesBuf, rt, "v")
		typesBuf.WriteString(";\n};\n\n")
	}

	var headerBuf strings.Builder
	var numWorkgroupsReg uint32
	if w.usesNumWorkgroups {
		if bReg >= 14 {
			return PipelineSource{}, fmt.Errorf("hlsl: no constant buffer register left for __num_workgroups (all 14 b0..b13 slots used)")
		}
		numWorkgroupsReg = bReg
		bReg++
		fmt.Fprintf(&headerBuf, "cbuffer __NSGoComputeMeta : register(b%d) {\n\tuint3 __num_workgroups;\n};\n", numWorkgroupsReg)
	}
	if w.usesDrawBase {
		if bReg >= 14 {
			return PipelineSource{}, fmt.Errorf("hlsl: no constant buffer register left for vertex_index and instance_index (all 14 b0..b13 slots used)")
		}
		fmt.Fprintf(&headerBuf, "cbuffer __NSGoDrawBase : register(b%d) {\n\tuint2 __draw_args;\n\tuint __base_vertex;\n\tuint __first_instance;\n};\n", bReg)
		vertexRegs = append(vertexRegs, RegisterBinding{Group: shaderir.DrawBaseGroup, Kind: shaderir.BindingUniformBuffer, Register: bReg})
	}
	if w.usesDim2Helper {
		headerBuf.WriteString("uint2 __dim2(Texture2D t, uint lod) { uint __w = 0u, __h = 0u, __n = 0u; t.GetDimensions(lod, __w, __h, __n); return uint2(__w, __h); }\n")
	}
	if w.usesDim2ArrayHelper {
		headerBuf.WriteString("uint2 __dim2Array(Texture2DArray t, uint lod) { uint __w = 0u, __h = 0u, __e = 0u, __n = 0u; t.GetDimensions(lod, __w, __h, __e, __n); return uint2(__w, __h); }\n")
	}
	if w.usesDimCubeHelper {
		headerBuf.WriteString("uint2 __dimCube(TextureCube t, uint lod) { uint __w = 0u, __h = 0u, __n = 0u; t.GetDimensions(lod, __w, __h, __n); return uint2(__w, __h); }\n")
	}
	if w.usesDim3Helper {
		headerBuf.WriteString("uint3 __dim3(Texture3D t, uint lod) { uint __w = 0u, __h = 0u, __d = 0u, __n = 0u; t.GetDimensions(lod, __w, __h, __d, __n); return uint3(__w, __h, __d); }\n")
	}
	if w.usesDim2MSHelper {
		headerBuf.WriteString("uint2 __dim2MS(Texture2DMS<float4> t) { uint __w = 0u, __h = 0u, __s = 0u; t.GetDimensions(__w, __h, __s); return uint2(__w, __h); }\n")
	}
	if len(w.usesDimStorage) > 0 || len(w.usesDimStorage3D) > 0 {
		for _, elem := range []string{"float4", "float", "uint", "int"} {
			if w.usesDimStorage[elem] {
				fmt.Fprintf(&headerBuf, "uint2 __dimStorage2D_%s(RWTexture2D<%s> t) { uint __w = 0u, __h = 0u; t.GetDimensions(__w, __h); return uint2(__w, __h); }\n", elem, elem)
			}
			if w.usesDimStorage3D[elem] {
				fmt.Fprintf(&headerBuf, "uint3 __dimStorage3D_%s(RWTexture3D<%s> t) { uint __w = 0u, __h = 0u, __d = 0u; t.GetDimensions(__w, __h, __d); return uint3(__w, __h, __d); }\n", elem, elem)
			}
		}
	}
	if len(w.lenHelpers) > 0 {
		for i := range p.Bindings {
			if !w.lenHelpers[i] {
				continue
			}
			fmt.Fprintf(&headerBuf, "uint __len_B%d(uint base, uint stride) { uint size; B%d.GetDimensions(size); return (max(size, base) - base) / stride; }\n", i, i)
		}
	}
	if w.storageFuncsBuf.Len() > 0 {
		headerBuf.WriteString(w.storageFuncsBuf.String())
	}
	for i, pv := range p.Privates {
		var leaves []flatPrivLeaf
		collectFlatPrivLeaves("P"+strconv.Itoa(i), pv, &leaves)
		for _, leaf := range leaves {
			headerBuf.WriteString("static ")
			w.writeDeclVar(&headerBuf, leaf.typ, leaf.name)
			headerBuf.WriteString(";\n")
		}
	}
	if len(w.flatPrivFuncs) > 0 {
		headerBuf.WriteByte('\n')
		for _, l := range w.flatPrivFuncs {
			headerBuf.WriteString(l)
			headerBuf.WriteByte('\n')
		}
	}
	headerBuf.WriteByte('\n')

	var wgDecls strings.Builder
	for i, wt := range p.Workgroups {
		elem := wt
		var dims strings.Builder
		for elem.Main == shaderir.Array && len(elem.Sub) > 0 {
			dims.WriteByte('[')
			writeInt(&dims, elem.Length)
			dims.WriteByte(']')
			elem = elem.Sub[0]
		}
		wgDecls.WriteString("groupshared ")
		wgDecls.WriteString(w.typeStr(elem))
		wgDecls.WriteString(" W")
		writeInt(&wgDecls, i)
		wgDecls.WriteString(dims.String())
		wgDecls.WriteString(";\n")
	}

	typesStr := typesBuf.String()
	headerStr := headerBuf.String()
	varyingsStr := varyings.String()

	var graphicsBindings string
	if vsBody.Len() > 0 || psBody.Len() > 0 {
		var gb strings.Builder
		w.writeDeclareBindings(&gb, graphicsReg)
		graphicsBindings = gb.String()
	}

	var vsSrc, psSrc, csSrc string
	if vsBody.Len() > 0 {
		var out strings.Builder
		out.Grow(len(typesStr) + len(graphicsBindings) + len(headerStr) + len(varyingsStr) + vsHelpers.Len() + vsBody.Len())
		out.WriteString(typesStr)
		out.WriteString(graphicsBindings)
		out.WriteString(headerStr)
		out.WriteString(varyingsStr)
		out.WriteString(vsHelpers.String())
		out.WriteString(vsBody.String())
		vsSrc = strings.TrimSpace(out.String()) + "\n"
	}
	if psBody.Len() > 0 {
		var out strings.Builder
		out.Grow(len(typesStr) + len(graphicsBindings) + len(headerStr) + len(varyingsStr) + psHelpers.Len() + psBody.Len())
		out.WriteString(typesStr)
		out.WriteString(graphicsBindings)
		out.WriteString(headerStr)
		out.WriteString(varyingsStr)
		out.WriteString(psHelpers.String())
		out.WriteString(psBody.String())
		psSrc = strings.TrimSpace(out.String()) + "\n"
	}
	if csBody.Len() > 0 {
		var cb strings.Builder
		w.writeDeclareBindings(&cb, w.bindingReg)
		var out strings.Builder
		out.Grow(len(typesStr) + cb.Len() + len(headerStr) + wgDecls.Len() + len(varyingsStr) + csHelpers.Len() + csBody.Len() + 4)
		out.WriteString(typesStr)
		out.WriteString(cb.String())
		out.WriteString(headerStr)
		out.WriteString(wgDecls.String())
		if wgDecls.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(varyingsStr)
		out.WriteString(csHelpers.String())
		out.WriteString(csBody.String())
		csSrc = strings.TrimSpace(out.String()) + "\n"
	}
	return PipelineSource{
		VertexSource:          vsSrc,
		PixelSource:           psSrc,
		ComputeSource:         csSrc,
		VertexEntry:           vEntry,
		PixelEntry:            pEntry,
		ComputeEntry:          cEntry,
		WorkgroupSize:         p.ComputeFunc.WorkgroupSize,
		Registers:             w.regs,
		VertexRegisters:       vertexRegs,
		PixelRegisters:        pixelRegs,
		HasNumWorkgroups:      w.usesNumWorkgroups,
		NumWorkgroupsRegister: numWorkgroupsReg,
	}, nil
}

func (w *pipeWriter) writeDeclareBindings(out *strings.Builder, regs []uint32) {
	for i, b := range w.p.Bindings {
		reg := regs[i]
		switch b.Kind {
		case shaderir.BindingUniformBuffer:
			out.WriteString("cbuffer CB")
			writeInt(out, i)
			out.WriteString(" : register(b")
			writeUint(out, uint64(reg))
			out.WriteString(") {\n\t")
			w.writeDeclVarPrefix(out, b.Type, "B", i)
			out.WriteString(";\n};\n")
		case shaderir.BindingStorageBufferRead:
			out.WriteString("ByteAddressBuffer B")
			writeInt(out, i)
			out.WriteString(" : register(t")
			writeUint(out, uint64(reg))
			out.WriteString(");\n")
		case shaderir.BindingStorageBufferReadWrite:
			out.WriteString("RWByteAddressBuffer B")
			writeInt(out, i)
			out.WriteString(" : register(u")
			writeUint(out, uint64(reg))
			out.WriteString(");\n")
		case shaderir.BindingTexture:
			out.WriteString(w.typeStr(b.Type))
			out.WriteString(" B")
			writeInt(out, i)
			out.WriteString(" : register(t")
			writeUint(out, uint64(reg))
			out.WriteString(");\n")
		case shaderir.BindingStorageTexture:
			if b.Type.Main == shaderir.TextureStorage3D {
				out.WriteString("RWTexture3D<")
			} else {
				out.WriteString("RWTexture2D<")
			}
			out.WriteString(hlslStorageTexelType(b.StorageFormat))
			out.WriteString("> B")
			writeInt(out, i)
			out.WriteString(" : register(u")
			writeUint(out, uint64(reg))
			out.WriteString(");\n")
		case shaderir.BindingSampler:
			if b.Type.Main == shaderir.SamplerComparison {
				out.WriteString("SamplerComparisonState B")
			} else {
				out.WriteString("SamplerState B")
			}
			writeInt(out, i)
			out.WriteString(" : register(s")
			writeUint(out, uint64(reg))
			out.WriteString(");\n")
		}
	}
}

// writePaddedStructFields writes HLSL struct fields with the offsets and stride
// used by WGSL storage and uniform buffers directly to out.
func (w *pipeWriter) writePaddedStructFields(out *strings.Builder, t shaderir.Type) {
	cursor := 0
	pad := 0
	for i, field := range t.Sub {
		offset := t.StorageStructFieldOffset(i)
		for cursor < offset {
			out.WriteString("\tuint __pad")
			writeInt(out, pad)
			out.WriteString(";\n")
			pad++
			cursor += 4
		}
		out.WriteByte('\t')
		w.writeDeclVarPrefix(out, field, "M", i)
		out.WriteString(";\n")
		cursor = offset + hlslCbufferFieldSizeBytes(field)
	}
	totalSize := t.StorageSizeBytes()
	for cursor < totalSize {
		out.WriteString("\tuint __pad")
		writeInt(out, pad)
		out.WriteString(";\n")
		pad++
		cursor += 4
	}
}

func hlslCbufferFieldSizeBytes(t shaderir.Type) int {
	switch t.Main {
	case shaderir.Mat2x3, shaderir.Mat3, shaderir.Mat4x3:
		// In HLSL column_major cbuffer packing, each float3 column starts on a 16-byte boundary
		// except the final column only occupies 12 bytes, leaving 4 bytes in its register.
		return t.StorageSizeBytes() - 4
	default:
		return t.StorageSizeBytes()
	}
}

type pipeWriter struct {
	p                    *shaderir.Program
	valueNames           map[string]string
	valueTypes           []shaderir.Type
	arrayReturnNames     map[string]string
	arrayReturnTypes     []shaderir.Type
	needStructCtor       map[string]bool
	bindingReg           []uint32
	regs                 []RegisterBinding
	usesNumWorkgroups    bool
	usesDrawBase         bool
	usesDim2Helper       bool
	usesDim2ArrayHelper  bool
	usesDimCubeHelper    bool
	usesDim3Helper       bool
	usesDim2MSHelper     bool
	usesDimStorage       map[string]bool
	usesDimStorage3D     map[string]bool
	lenHelpers           map[int]bool
	rawBindings          []bool
	hasRawBindings       bool
	storageHelpers       map[storageHelperKey]string
	storageFuncsBuf      strings.Builder
	storageErr           error
	flatPrivReadHelpers  map[string]string
	flatPrivWriteHelpers map[string]string
	flatPrivFuncs        []string
	funcsByIndex         map[int]*shaderir.Func
}

func (w *pipeWriter) flatPrivReadHelper(ref flatPrivRef) string {
	if name, ok := w.flatPrivReadHelpers[ref.prefix]; ok {
		return name
	}
	if w.flatPrivReadHelpers == nil {
		w.flatPrivReadHelpers = map[string]string{}
	}
	name := "__read_" + ref.prefix
	w.flatPrivReadHelpers[ref.prefix] = name
	typ := w.typeStr(ref.typ)
	lines := []string{
		fmt.Sprintf("%s %s() {", typ, name),
		fmt.Sprintf("\t%s r = (%s)0;", typ, typ),
	}
	for i, field := range ref.typ.Sub {
		childPrefix := fmt.Sprintf("%s_M%d", ref.prefix, i)
		if structContainsArray(field) {
			childFn := w.flatPrivReadHelper(flatPrivRef{prefix: childPrefix, typ: field, virtual: true})
			lines = append(lines, fmt.Sprintf("\tr.M%d = %s();", i, childFn))
		} else {
			lines = append(lines, fmt.Sprintf("\tr.M%d = %s;", i, childPrefix))
		}
	}
	lines = append(lines, "\treturn r;", "}", "")
	w.flatPrivFuncs = append(w.flatPrivFuncs, lines...)
	return name
}

func (w *pipeWriter) flatPrivWriteHelper(ref flatPrivRef) string {
	if name, ok := w.flatPrivWriteHelpers[ref.prefix]; ok {
		return name
	}
	if w.flatPrivWriteHelpers == nil {
		w.flatPrivWriteHelpers = map[string]string{}
	}
	name := "__write_" + ref.prefix
	w.flatPrivWriteHelpers[ref.prefix] = name
	typ := w.typeStr(ref.typ)
	lines := []string{fmt.Sprintf("void %s(%s v) {", name, typ)}
	for i, field := range ref.typ.Sub {
		childPrefix := fmt.Sprintf("%s_M%d", ref.prefix, i)
		if structContainsArray(field) {
			childFn := w.flatPrivWriteHelper(flatPrivRef{prefix: childPrefix, typ: field, virtual: true})
			lines = append(lines, fmt.Sprintf("\t%s(v.M%d);", childFn, i))
		} else {
			lines = append(lines, fmt.Sprintf("\t%s = v.M%d;", childPrefix, i))
		}
	}
	lines = append(lines, "}", "")
	w.flatPrivFuncs = append(w.flatPrivFuncs, lines...)
	return name
}

func (w *pipeWriter) emitFlatPrivAssign(indent string, lhs, rhs shaderir.Expr, env *blockEnv) ([]string, bool) {
	ref, ok := resolveFlatPriv(w.p, lhs)
	if !ok || !ref.virtual {
		return nil, false
	}
	return []string{fmt.Sprintf("%s%s(%s);", indent, w.flatPrivWriteHelper(ref), w.emitExpr(rhs, env))}, true
}

func (w *pipeWriter) emitFlatPrivAssignExpr(indent string, lhs shaderir.Expr, rhsExpr string) ([]string, bool) {
	ref, ok := resolveFlatPriv(w.p, lhs)
	if !ok || !ref.virtual {
		return nil, false
	}
	return []string{fmt.Sprintf("%s%s(%s);", indent, w.flatPrivWriteHelper(ref), rhsExpr)}, true
}

var (
	hlslStructNames = [16]string{
		"S0", "S1", "S2", "S3", "S4", "S5", "S6", "S7",
		"S8", "S9", "S10", "S11", "S12", "S13", "S14", "S15",
	}
	hlslArrayNames = [16]string{
		"A0", "A1", "A2", "A3", "A4", "A5", "A6", "A7",
		"A8", "A9", "A10", "A11", "A12", "A13", "A14", "A15",
	}
	hlslArrayRetNames = [16]string{
		"R0", "R1", "R2", "R3", "R4", "R5", "R6", "R7",
		"R8", "R9", "R10", "R11", "R12", "R13", "R14", "R15",
	}
)

func indexedName(prefix string, i int) string {
	if i >= 0 && i < 16 {
		switch prefix {
		case "S":
			return hlslStructNames[i]
		case "A":
			return hlslArrayNames[i]
		case "R":
			return hlslArrayRetNames[i]
		}
	}
	return prefix + strconv.Itoa(i)
}

func (w *pipeWriter) valueTypeName(t shaderir.Type) string {
	if len(w.valueTypes) <= 16 && w.valueNames == nil {
		for i := range w.valueTypes {
			if t.Equal(&w.valueTypes[i]) {
				if t.Main == shaderir.Array {
					return indexedName("A", i)
				}
				return indexedName("S", i)
			}
		}
		for _, f := range t.Sub {
			w.typeStr(f)
		}
		idx := len(w.valueTypes)
		w.valueTypes = append(w.valueTypes, t)
		prefix := "S"
		if t.Main == shaderir.Array {
			prefix = "A"
		}
		if len(w.valueTypes) > 16 {
			w.valueNames = make(map[string]string, len(w.valueTypes)*2)
			for i := range w.valueTypes {
				p := "S"
				if w.valueTypes[i].Main == shaderir.Array {
					p = "A"
				}
				w.valueNames[w.valueTypes[i].String()] = indexedName(p, i)
			}
		}
		return indexedName(prefix, idx)
	}
	key := t.String()
	if n, ok := w.valueNames[key]; ok {
		return n
	}
	for _, f := range t.Sub {
		w.typeStr(f)
	}
	prefix := "S"
	if t.Main == shaderir.Array {
		prefix = "A"
	}
	n := indexedName(prefix, len(w.valueTypes))
	if w.valueNames == nil {
		w.valueNames = map[string]string{}
	}
	w.valueNames[key] = n
	w.valueTypes = append(w.valueTypes, t)
	return n
}

func (w *pipeWriter) arrayReturnStruct(t shaderir.Type) string {
	if len(w.arrayReturnTypes) <= 16 && w.arrayReturnNames == nil {
		for i := range w.arrayReturnTypes {
			if t.Equal(&w.arrayReturnTypes[i]) {
				return indexedName("R", i)
			}
		}
		w.typeStr(t)
		idx := len(w.arrayReturnTypes)
		w.arrayReturnTypes = append(w.arrayReturnTypes, t)
		if len(w.arrayReturnTypes) > 16 {
			w.arrayReturnNames = make(map[string]string, len(w.arrayReturnTypes)*2)
			for i := range w.arrayReturnTypes {
				w.arrayReturnNames[w.arrayReturnTypes[i].String()] = indexedName("R", i)
			}
		}
		return indexedName("R", idx)
	}
	key := t.String()
	if n, ok := w.arrayReturnNames[key]; ok {
		return n
	}
	w.typeStr(t)
	n := indexedName("R", len(w.arrayReturnTypes))
	if w.arrayReturnNames == nil {
		w.arrayReturnNames = map[string]string{}
	}
	w.arrayReturnNames[key] = n
	w.arrayReturnTypes = append(w.arrayReturnTypes, t)
	return n
}

func (w *pipeWriter) markNeedStructCtor(name string) {
	if w.needStructCtor == nil {
		w.needStructCtor = map[string]bool{}
	}
	w.needStructCtor[name] = true
}

func (w *pipeWriter) markLenHelper(binding int) {
	if w.lenHelpers == nil {
		w.lenHelpers = map[int]bool{}
	}
	w.lenHelpers[binding] = true
}

func (w *pipeWriter) markDimStorage(elem string, is3D bool) {
	if is3D {
		if w.usesDimStorage3D == nil {
			w.usesDimStorage3D = map[string]bool{}
		}
		w.usesDimStorage3D[elem] = true
	} else {
		if w.usesDimStorage == nil {
			w.usesDimStorage = map[string]bool{}
		}
		w.usesDimStorage[elem] = true
	}
}

func hlslStorageTexelType(f shaderir.StorageTextureFormat) string {
	switch f {
	case shaderir.StorageFormatR32Uint:
		return "uint"
	case shaderir.StorageFormatR32Sint:
		return "int"
	case shaderir.StorageFormatR32Float:
		return "float"
	default:
		return "float4"
	}
}

func (w *pipeWriter) typeStr(t shaderir.Type) string {
	switch t.Main {
	case shaderir.Struct, shaderir.Array:
		return w.valueTypeName(t)
	case shaderir.Texture2D, shaderir.Texture, shaderir.TextureDepth2D:
		return "Texture2D"
	case shaderir.Texture3D:
		return "Texture3D"
	case shaderir.TextureCube:
		return "TextureCube"
	case shaderir.Texture2DArray:
		return "Texture2DArray"
	case shaderir.TextureMultisampled2D:
		return "Texture2DMS<float4>"
	case shaderir.Mat2x3:
		return "float3x2"
	case shaderir.Mat2x4:
		return "float4x2"
	case shaderir.Mat3x2:
		return "float2x3"
	case shaderir.Mat3x4:
		return "float4x3"
	case shaderir.Mat4x2:
		return "float2x4"
	case shaderir.Mat4x3:
		return "float3x4"
	default:
		return basicTypeString(t.Main)
	}
}

func (w *pipeWriter) declVar(t shaderir.Type, name string) string {
	return w.typeStr(t) + " " + name
}

func (w *pipeWriter) writeDeclVar(out *strings.Builder, t shaderir.Type, name string) {
	out.WriteString(w.typeStr(t))
	out.WriteByte(' ')
	out.WriteString(name)
}

func (w *pipeWriter) writeDeclVarPrefix(out *strings.Builder, t shaderir.Type, prefix string, idx int) {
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

func (w *pipeWriter) writeVaryingsStruct(out *strings.Builder) {
	out.WriteString("struct StageOut {\n\tfloat4 position : SV_POSITION;\n")
	for i, v := range w.p.Varyings {
		loc := uint32(i)
		interp := ""
		if i < len(w.p.VaryingMeta) {
			loc = w.p.VaryingMeta[i].Location
			switch w.p.VaryingMeta[i].Interpolation {
			case shaderir.InterpFlat:
				interp = "nointerpolation "
			case shaderir.InterpLinear:
				interp = "noperspective "
			}
		}
		out.WriteByte('\t')
		out.WriteString(interp)
		w.writeDeclVarPrefix(out, v, "v", i)
		out.WriteString(" : TEXCOORD")
		writeUint(out, uint64(loc))
		out.WriteString(";\n")
	}
	out.WriteString("};\n\n")
}

func (w *pipeWriter) writeHelper(out *strings.Builder, f shaderir.Func) {
	ret := "void"
	if f.Return.Main != shaderir.None {
		if f.Return.Main == shaderir.Array {
			ret = w.arrayReturnStruct(f.Return)
		} else {
			ret = w.typeStr(f.Return)
		}
	}
	out.WriteString(ret)
	out.WriteString(" F")
	writeInt(out, f.Index)
	out.WriteByte('(')
	for i, pt := range f.InParams {
		if i > 0 {
			out.WriteString(", ")
		}
		if pt.IsPtr() {
			out.WriteString("inout ")
			w.writeDeclVarPrefix(out, pt.Deref(), "l", i)
		} else {
			w.writeDeclVarPrefix(out, pt, "l", i)
		}
	}
	out.WriteString(") {\n")
	w.writeBlock(out, f.Block, f.Block, 1, "helper", &f)
	if f.Return.Main != shaderir.None && !blockEndsWithReturn(f.Block, false) {
		out.WriteString("\treturn (")
		out.WriteString(ret)
		out.WriteString(")0;\n")
	}
	out.WriteString("}\n\n")
}

func (w *pipeWriter) writeVertex(out *strings.Builder, entry string) {
	out.WriteString("struct VertexIn {\n")
	for i, a := range w.p.Attributes {
		loc := uint32(i)
		if i < len(w.p.AttributeMeta) {
			loc = w.p.AttributeMeta[i].Location
		}
		out.WriteByte('\t')
		w.writeDeclVarPrefix(out, a, "a", i)
		out.WriteString(" : TEXCOORD")
		writeUint(out, uint64(loc))
		out.WriteString(";\n")
	}
	out.WriteString("\tuint __vertex_id : SV_VertexID;\n\tuint __instance_id : SV_InstanceID;\n};\n\n")
	out.WriteString("StageOut ")
	out.WriteString(entry)
	out.WriteString("(VertexIn __in) {\n\tStageOut __out = (StageOut)0;\n")
	w.writeBlock(out, w.p.VertexFunc.Block, w.p.VertexFunc.Block, 1, "vertex", nil)
	out.WriteString("\treturn __out;\n}\n\n")
}

func (w *pipeWriter) writePixel(out *strings.Builder, entry string) {
	if w.p.FragmentVoid {
		out.WriteString("void ")
		out.WriteString(entry)
		out.WriteString("(StageOut __in, bool __front_facing : SV_IsFrontFace) {\n")
		w.writeBlock(out, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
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
				out.WriteString(" : SV_Depth;\n")
				continue
			}
			loc := uint32(i)
			if i < len(w.p.FragmentOutputMeta) {
				loc = w.p.FragmentOutputMeta[i].Location
			}
			out.WriteString(" : SV_TARGET")
			writeUint(out, uint64(loc))
			out.WriteString(";\n")
		}
		out.WriteString("};\n\nFragOut ")
		out.WriteString(entry)
		out.WriteString("(StageOut __in, bool __front_facing : SV_IsFrontFace) {\n\tFragOut __fout = (FragOut)0;\n")
		w.writeBlock(out, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
		out.WriteString("\treturn __fout;\n}\n\n")
		return
	}
	out.WriteString("float4 ")
	out.WriteString(entry)
	out.WriteString("(StageOut __in, bool __front_facing : SV_IsFrontFace) : SV_TARGET {\n")
	w.writeBlock(out, w.p.FragmentFunc.Block, w.p.FragmentFunc.Block, 1, "fragment", nil)
	if !blockEndsWithReturn(w.p.FragmentFunc.Block, true) {
		out.WriteString("\treturn (float4)0;\n")
	}
	out.WriteString("}\n\n")
}

func (w *pipeWriter) writeCompute(out *strings.Builder, entry string) {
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
	out.WriteString("[numthreads(")
	writeUint(out, uint64(ws[0]))
	out.WriteString(", ")
	writeUint(out, uint64(ws[1]))
	out.WriteString(", ")
	writeUint(out, uint64(ws[2]))
	out.WriteString(")]\nvoid ")
	out.WriteString(entry)
	out.WriteString("(uint3 __global_invocation_id : SV_DispatchThreadID, uint3 __local_invocation_id : SV_GroupThreadID, uint3 __workgroup_id : SV_GroupID, uint __local_invocation_index : SV_GroupIndex) {\n")
	for _, l := range w.zeroWorkgroups(ws) {
		out.WriteString(l)
		out.WriteByte('\n')
	}
	w.writeBlock(out, w.p.ComputeFunc.Block, w.p.ComputeFunc.Block, 1, "compute", nil)
	out.WriteString("}\n\n")
}

// zeroWorkgroups emits statements that clear every groupshared variable before
// the kernel body runs, followed by a workgroup barrier. WGSL guarantees
// workgroup memory starts zero-initialized, whereas Direct3D 11 leaves
// groupshared memory undefined.
func (w *pipeWriter) zeroWorkgroups(ws [3]uint32) []string {
	if len(w.p.Workgroups) == 0 {
		return nil
	}
	threads := uint64(ws[0]) * uint64(ws[1]) * uint64(ws[2])
	var lines []string
	var scalarInits []string
	for i, wt := range w.p.Workgroups {
		var dims []int
		elem := wt
		for elem.Main == shaderir.Array && len(elem.Sub) > 0 {
			dims = append(dims, elem.Length)
			elem = elem.Sub[0]
		}
		elemType := w.typeStr(elem)
		if len(dims) == 0 {
			scalarInits = append(scalarInits, fmt.Sprintf("\t\tW%d = (%s)0;", i, elemType))
			continue
		}
		total := uint64(1)
		for _, d := range dims {
			total *= uint64(d)
		}
		if total == 0 {
			continue
		}
		var idxExpr strings.Builder
		stride := total
		for dIdx, d := range dims {
			stride /= uint64(d)
			switch {
			case dIdx == 0 && stride == 1:
				idxExpr.WriteString("[__wg_i]")
			case dIdx == 0:
				fmt.Fprintf(&idxExpr, "[__wg_i / %du]", stride)
			case stride == 1:
				fmt.Fprintf(&idxExpr, "[__wg_i %% %du]", d)
			default:
				fmt.Fprintf(&idxExpr, "[(__wg_i / %du) %% %du]", stride, d)
			}
		}
		lines = append(lines,
			fmt.Sprintf("\tfor (uint __wg_i = __local_invocation_index; __wg_i < %du; __wg_i += %du) {", total, threads),
			fmt.Sprintf("\t\tW%d%s = (%s)0;", i, idxExpr.String(), elemType),
			"\t}",
		)
	}
	if len(scalarInits) > 0 {
		block := make([]string, 0, len(scalarInits)+2)
		block = append(block, "\tif (__local_invocation_index == 0u) {")
		block = append(block, scalarInits...)
		block = append(block, "\t}")
		lines = append(block, lines...)
	}
	lines = append(lines, "\tGroupMemoryBarrierWithGroupSync();")
	return lines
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

func (w *pipeWriter) emitZeroAssign(indent, target string, t shaderir.Type, depth int) []string {
	switch t.Main {
	case shaderir.None:
		return nil
	case shaderir.Array:
		if len(t.Sub) == 0 || t.Length == 0 {
			return nil
		}
		if t.Length > 16 {
			idxVar := fmt.Sprintf("__i%d", depth)
			lines := []string{fmt.Sprintf("%sfor (uint %s = 0u; %s < %du; ++%s) {", indent, idxVar, idxVar, t.Length, idxVar)}
			lines = append(lines, w.emitZeroAssign(indent+"\t", fmt.Sprintf("%s[%s]", target, idxVar), t.Sub[0], depth+1)...)
			lines = append(lines, indent+"}")
			return lines
		}
		var lines []string
		for i := range t.Length {
			lines = append(lines, w.emitZeroAssign(indent, fmt.Sprintf("%s[%d]", target, i), t.Sub[0], depth+1)...)
		}
		return lines
	default:
		return []string{fmt.Sprintf("%s%s = (%s)0;", indent, target, w.typeStr(t))}
	}
}

func (w *pipeWriter) funcByIndex(idx int) *shaderir.Func {
	return w.funcsByIndex[idx]
}

// emitPtrCopyCall lowers a helper call that passes a non-lvalue inout
// argument — either a matrix column (m[col], read through transpose(m)[col])
// or a flattened var<private> struct — via copy-in/copy-out temporaries.
func (w *pipeWriter) emitPtrCopyCall(indent string, lhsExpr *shaderir.Expr, call shaderir.Expr, env *blockEnv) ([]string, bool) {
	if call.Type != shaderir.Call || len(call.Exprs) < 2 || call.Exprs[0].Type != shaderir.FunctionExpr {
		return nil, false
	}
	fn := w.funcByIndex(call.Exprs[0].Index)
	if fn == nil {
		return nil, false
	}
	type ptrArg struct {
		argIdx     int
		tmp        string
		isFlatPriv bool
		flatRef    flatPrivRef
		matExpr    string
		colExpr    string
		colConst   bool
		colVar     string
		rows       int
	}
	var pArgs []ptrArg
	for i, a := range call.Exprs[1:] {
		if i >= len(fn.InParams) || !fn.InParams[i].IsPtr() {
			continue
		}
		if ref, ok := resolveFlatPriv(w.p, a); ok && ref.virtual {
			pArgs = append(pArgs, ptrArg{
				argIdx:     i,
				tmp:        fmt.Sprintf("__ptr%d", i),
				isFlatPriv: true,
				flatRef:    ref,
			})
			continue
		}
		if a.Type == shaderir.Index && len(a.Exprs) >= 2 {
			if matT := shaderir.TypeOf(&a.Exprs[0], env); matT.IsMatrix() {
				colStr := w.emitExpr(a.Exprs[1], env)
				colVar := colStr
				if a.Exprs[1].Type != shaderir.NumberExpr {
					colVar = fmt.Sprintf("__ci%d", i)
				}
				pArgs = append(pArgs, ptrArg{
					argIdx:   i,
					tmp:      fmt.Sprintf("__ptr%d", i),
					matExpr:  w.emitExpr(a.Exprs[0], env),
					colExpr:  colStr,
					colConst: a.Exprs[1].Type == shaderir.NumberExpr,
					colVar:   colVar,
					rows:     matT.MatrixRows(),
				})
			}
		}
	}
	if len(pArgs) == 0 {
		return nil, false
	}
	overrides := map[int]string{}
	lines := []string{indent + "{"}
	for _, pa := range pArgs {
		if pa.isFlatPriv {
			lines = append(lines, fmt.Sprintf("%s\t%s = %s();", indent, w.declVar(pa.flatRef.typ, pa.tmp), w.flatPrivReadHelper(pa.flatRef)))
		} else {
			if !pa.colConst {
				lines = append(lines, fmt.Sprintf("%s\tuint %s = uint(%s);", indent, pa.colVar, pa.colExpr))
			}
			lines = append(lines, fmt.Sprintf("%s\tfloat%d %s = transpose(%s)[%s];", indent, pa.rows, pa.tmp, pa.matExpr, pa.colVar))
		}
		overrides[pa.argIdx] = pa.tmp
	}
	args := make([]string, len(call.Exprs)-1)
	for i, a := range call.Exprs[1:] {
		if tmp, ok := overrides[i]; ok {
			args[i] = tmp
		} else {
			args[i] = w.emitExpr(a, env)
		}
	}
	callStr := fmt.Sprintf("F%d(%s)", fn.Index, strings.Join(args, ", "))
	var retExpr string
	if lhsExpr != nil {
		if fn.Return.Main == shaderir.Array {
			retName := w.arrayReturnStruct(fn.Return)
			lines = append(lines, fmt.Sprintf("%s\t%s __ret = %s;", indent, retName, callStr))
			retExpr = "(__ret).v"
		} else {
			lines = append(lines, fmt.Sprintf("%s\t%s = %s;", indent, w.declVar(fn.Return, "__ret"), callStr))
			retExpr = "__ret"
		}
	} else {
		lines = append(lines, fmt.Sprintf("%s\t%s;", indent, callStr))
	}
	const comps = "xyzw"
	for _, pa := range pArgs {
		if pa.isFlatPriv {
			lines = append(lines, fmt.Sprintf("%s\t%s(%s);", indent, w.flatPrivWriteHelper(pa.flatRef), pa.tmp))
		} else {
			for r := range pa.rows {
				lines = append(lines, fmt.Sprintf("%s\t(%s)[%d][%s] = %s.%c;", indent, pa.matExpr, r, pa.colVar, pa.tmp, comps[r]))
			}
		}
	}
	if lhsExpr != nil {
		if storeLines, ok := w.emitStorageAssignExpr(indent+"\t", *lhsExpr, retExpr, env); ok {
			lines = append(lines, storeLines...)
		} else if flatLines, ok := w.emitFlatPrivAssignExpr(indent+"\t", *lhsExpr, retExpr); ok {
			lines = append(lines, flatLines...)
		} else if matLines, ok := w.emitMatrixAssignExpr(indent+"\t", *lhsExpr, retExpr, env); ok {
			lines = append(lines, matLines...)
		} else {
			lines = append(lines, fmt.Sprintf("%s\t%s = %s;", indent, w.emitExpr(*lhsExpr, env), retExpr))
		}
	}
	lines = append(lines, indent+"}")
	return lines, true
}

func (w *pipeWriter) isMatrixAssignLHS(lhs shaderir.Expr, env *blockEnv) bool {
	if lhs.Type == shaderir.Index && len(lhs.Exprs) >= 2 {
		if shaderir.TypeOf(&lhs.Exprs[0], env).IsMatrix() {
			return true
		}
		if base := lhs.Exprs[0]; base.Type == shaderir.Index && len(base.Exprs) >= 2 {
			if shaderir.TypeOf(&base.Exprs[0], env).IsMatrix() {
				return true
			}
		}
		return false
	}
	if lhs.Type == shaderir.FieldSelector && len(lhs.Exprs) >= 2 && lhs.Exprs[1].Type == shaderir.SwizzlingExpr && len(lhs.Exprs[1].Swizzling) == 1 {
		if base := lhs.Exprs[0]; base.Type == shaderir.Index && len(base.Exprs) >= 2 {
			return shaderir.TypeOf(&base.Exprs[0], env).IsMatrix()
		}
	}
	return false
}

func (w *pipeWriter) emitMatrixAssign(indent string, lhs, rhs shaderir.Expr, env *blockEnv) ([]string, bool) {
	if !w.isMatrixAssignLHS(lhs, env) {
		return nil, false
	}
	return w.emitMatrixAssignExpr(indent, lhs, w.emitExpr(rhs, env), env)
}

func (w *pipeWriter) emitMatrixAssignExpr(indent string, lhs shaderir.Expr, rhsExpr string, env *blockEnv) ([]string, bool) {
	// m[col] = vec
	if lhs.Type == shaderir.Index && len(lhs.Exprs) >= 2 {
		if matT := shaderir.TypeOf(&lhs.Exprs[0], env); matT.IsMatrix() {
			rows := matT.MatrixRows()
			matExpr := w.emitExpr(lhs.Exprs[0], env)
			colExpr := w.emitExpr(lhs.Exprs[1], env)
			lines := []string{
				indent + "{",
				fmt.Sprintf("%s\tfloat%d __col = %s;", indent, rows, rhsExpr),
			}
			colIdx := colExpr
			if lhs.Exprs[1].Type != shaderir.NumberExpr {
				lines = append(lines, fmt.Sprintf("%s\tuint __ci = uint(%s);", indent, colExpr))
				colIdx = "__ci"
			}
			const comps = "xyzw"
			for r := range rows {
				lines = append(lines, fmt.Sprintf("%s\t(%s)[%d][%s] = __col.%c;", indent, matExpr, r, colIdx, comps[r]))
			}
			lines = append(lines, indent+"}")
			return lines, true
		}
		// m[col][row] = scalar
		if base := lhs.Exprs[0]; base.Type == shaderir.Index && len(base.Exprs) >= 2 {
			if shaderir.TypeOf(&base.Exprs[0], env).IsMatrix() {
				return []string{fmt.Sprintf("%s(%s)[%s][%s] = %s;", indent, w.emitExpr(base.Exprs[0], env), w.emitExpr(lhs.Exprs[1], env), w.emitExpr(base.Exprs[1], env), rhsExpr)}, true
			}
		}
	}
	// m[col].x = scalar
	if lhs.Type == shaderir.FieldSelector && len(lhs.Exprs) >= 2 && lhs.Exprs[1].Type == shaderir.SwizzlingExpr && len(lhs.Exprs[1].Swizzling) == 1 {
		if base := lhs.Exprs[0]; base.Type == shaderir.Index && len(base.Exprs) >= 2 {
			if shaderir.TypeOf(&base.Exprs[0], env).IsMatrix() {
				row := strings.IndexByte("xyzw", lhs.Exprs[1].Swizzling[0])
				if row >= 0 {
					return []string{fmt.Sprintf("%s(%s)[%d][%s] = %s;", indent, w.emitExpr(base.Exprs[0], env), row, w.emitExpr(base.Exprs[1], env), rhsExpr)}, true
				}
			}
		}
	}
	return nil, false
}

func writeHLSLConstLit(out *strings.Builder, c shaderir.Const, unsigned bool) {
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

func (w *pipeWriter) writeBlock(out *strings.Builder, top, b *shaderir.Block, level int, stage string, fn *shaderir.Func) {
	if b == nil {
		return
	}
	env := &blockEnv{w: w, top: top, b: b, stage: stage, fn: fn}
	indent := indentTabs(level)
	for i, lt := range b.LocalVars {
		if lt.Main != shaderir.None {
			if lt.Main == shaderir.Array {
				name := "l" + strconv.Itoa(b.LocalVarIndexOffset+i)
				out.WriteString(indent)
				w.writeDeclVar(out, lt, name)
				out.WriteString(";\n")
				writeLines(out, w.emitZeroAssign(indent, name, lt, 0))
			} else {
				ts := w.typeStr(lt)
				out.WriteString(indent)
				out.WriteString(ts)
				out.WriteString(" l")
				writeInt(out, b.LocalVarIndexOffset+i)
				out.WriteString(" = (")
				out.WriteString(ts)
				out.WriteString(")0;\n")
			}
		}
	}
	for si := range b.Stmts {
		s := &b.Stmts[si]
		switch s.Type {
		case shaderir.ExprStmt:
			if s.Exprs[0].Type == shaderir.Call && len(s.Exprs[0].Exprs) > 0 && isAtomicBuiltin(s.Exprs[0].Exprs[0].BuiltinFunc) {
				writeLines(out, w.emitAtomicStmt(indent, "", s.Exprs[0], env))
				break
			}
			if ptrCallLines, ok := w.emitPtrCopyCall(indent, nil, s.Exprs[0], env); ok {
				writeLines(out, ptrCallLines)
				break
			}
			if s.Exprs[0].Type == shaderir.Call && len(s.Exprs[0].Exprs) > 0 && s.Exprs[0].Exprs[0].Type == shaderir.FunctionExpr {
				call := &s.Exprs[0]
				out.WriteString(indent)
				out.WriteByte('F')
				writeInt(out, call.Exprs[0].Index)
				out.WriteByte('(')
				for i := 1; i < len(call.Exprs); i++ {
					if i > 1 {
						out.WriteString(", ")
					}
					w.writeExpr(out, &call.Exprs[i], env)
				}
				out.WriteString(");\n")
				break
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
			if s.Exprs[1].Type == shaderir.Call && len(s.Exprs[1].Exprs) > 0 && isAtomicBuiltin(s.Exprs[1].Exprs[0].BuiltinFunc) {
				if w.isRawStorageLHS(s.Exprs[0], env) {
					writeLines(out, w.emitAtomicToRawStorage(indent, s.Exprs[0], s.Exprs[1], env))
					break
				}
				writeLines(out, w.emitAtomicStmt(indent, w.emitExpr(s.Exprs[0], env), s.Exprs[1], env))
				break
			}
			if ptrCallLines, ok := w.emitPtrCopyCall(indent, &s.Exprs[0], s.Exprs[1], env); ok {
				writeLines(out, ptrCallLines)
				break
			}
			if w.hasRawBindings {
				if storeLines, ok := w.emitStorageAssign(indent, s.Exprs[0], s.Exprs[1], env); ok {
					writeLines(out, storeLines)
					break
				}
			}
			if len(w.p.Privates) > 0 {
				if flatLines, ok := w.emitFlatPrivAssign(indent, s.Exprs[0], s.Exprs[1], env); ok {
					writeLines(out, flatLines)
					break
				}
			}
			if s.Exprs[0].Type == shaderir.Index || s.Exprs[0].Type == shaderir.FieldSelector {
				if matLines, ok := w.emitMatrixAssign(indent, s.Exprs[0], s.Exprs[1], env); ok {
					writeLines(out, matLines)
					break
				}
			}
			out.WriteString(indent)
			w.writeExpr(out, &s.Exprs[0], env)
			out.WriteString(" = ")
			w.writeExpr(out, &s.Exprs[1], env)
			out.WriteString(";\n")
		case shaderir.Init:
			if t := env.LocalType(s.InitIndex); t.Main != shaderir.None {
				if t.Main == shaderir.Array {
					writeLines(out, w.emitZeroAssign(indent, w.localName(stage, s.InitIndex), t, 0))
				} else {
					out.WriteString(indent)
					w.writeLocalName(out, stage, s.InitIndex)
					out.WriteString(" = (")
					out.WriteString(w.typeStr(t))
					out.WriteString(")0;\n")
				}
			}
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
				w.writeExpr(out, &s.Exprs[0], env)
			} else {
				writeHLSLConstLit(out, s.ForInit, s.ForVarType.Main == shaderir.Uint)
			}
			out.WriteString("; ")
			w.writeLocalName(out, stage, s.ForVarIndex)
			out.WriteByte(' ')
			out.WriteString(opString(s.ForOp))
			out.WriteByte(' ')
			if len(s.Exprs) >= 2 {
				w.writeExpr(out, &s.Exprs[1], env)
			} else {
				writeHLSLConstLit(out, s.ForEnd, s.ForVarType.Main == shaderir.Uint)
			}
			out.WriteString("; ")
			w.writeLocalName(out, stage, s.ForVarIndex)
			out.WriteString(" += ")
			writeHLSLConstLit(out, s.ForDelta, s.ForVarType.Main == shaderir.Uint)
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
			if stage == "vertex" {
				out.WriteString(indent)
				out.WriteString("return __out;\n")
			} else if stage == "fragment" && len(w.p.FragmentOutputs) > 0 {
				out.WriteString(indent)
				out.WriteString("return __fout;\n")
			} else if len(s.Exprs) == 0 {
				out.WriteString(indent)
				out.WriteString("return;\n")
			} else if stage == "helper" && fn != nil && fn.Return.Main == shaderir.Array {
				retName := w.arrayReturnStruct(fn.Return)
				out.WriteString(indent)
				out.WriteString("{\n")
				out.WriteString(indent)
				out.WriteByte('\t')
				out.WriteString(retName)
				out.WriteString(" __ret = (")
				out.WriteString(retName)
				out.WriteString(")0;\n")
				out.WriteString(indent)
				out.WriteString("\t__ret.v = ")
				w.writeExpr(out, &s.Exprs[0], env)
				out.WriteString(";\n")
				out.WriteString(indent)
				out.WriteString("\treturn __ret;\n")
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
			out.WriteString("discard;\n")
			if stage == "fragment" {
				out.WriteString(indent)
				switch {
				case w.p.FragmentVoid:
					out.WriteString("return;\n")
				case len(w.p.FragmentOutputs) > 0:
					out.WriteString("return (FragOut)0;\n")
				default:
					out.WriteString("return (float4)0;\n")
				}
			}
		}
	}
}

func (w *pipeWriter) emitExpr(e shaderir.Expr, env *blockEnv) string {
	var sb strings.Builder
	w.writeExpr(&sb, &e, env)
	return sb.String()
}

func (w *pipeWriter) writeExpr(out *strings.Builder, e *shaderir.Expr, env *blockEnv) {
	if w.hasRawBindings && (e.Type == shaderir.BindingVariable || e.Type == shaderir.FieldSelector || e.Type == shaderir.Index) {
		if ref, ok := w.storageRef(*e, env); ok {
			w.writeStorageLoad(out, ref)
			return
		}
	}
	if len(w.p.Privates) > 0 {
		if ref, ok := resolveFlatPriv(w.p, *e); ok {
			if ref.virtual {
				out.WriteString(w.flatPrivReadHelper(ref))
				out.WriteString("()")
			} else {
				out.WriteString(ref.prefix)
			}
			return
		}
	}
	switch e.Type {
	case shaderir.NumberExpr:
		writeHLSLConstLit(out, e.Const, e.Unsigned)
	case shaderir.LocalVariable:
		w.writeLocalName(out, env.stage, e.Index)
	case shaderir.BindingVariable:
		out.WriteByte('B')
		writeInt(out, e.Index)
		if e.Index >= 0 && e.Index < len(w.p.Bindings) {
			b := w.p.Bindings[e.Index]
			if (b.Kind == shaderir.BindingStorageBufferRead || b.Kind == shaderir.BindingStorageBufferReadWrite) && b.Type.Main != shaderir.Array && b.Type.Main != shaderir.None {
				out.WriteString("[0]")
			}
		}
	case shaderir.PrivateVariable:
		out.WriteByte('P')
		writeInt(out, e.Index)
	case shaderir.WorkgroupVariable:
		out.WriteByte('W')
		writeInt(out, e.Index)
	case shaderir.BuiltinInput:
		switch shaderir.StageBuiltin(e.Index) {
		case shaderir.BuiltinVertexIndex:
			w.usesDrawBase = true
			out.WriteString("(__in.__vertex_id + __base_vertex)")
		case shaderir.BuiltinInstanceIndex:
			w.usesDrawBase = true
			out.WriteString("(__in.__instance_id + __first_instance)")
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
			w.usesNumWorkgroups = true
			out.WriteString("__num_workgroups")
		case shaderir.BuiltinLocalInvocationIndex:
			out.WriteString("__local_invocation_index")
		}
	case shaderir.StructConstruct:
		name := w.typeStr(*e.StructType)
		if len(e.Exprs) == 0 {
			out.WriteByte('(')
			out.WriteString(name)
			out.WriteString(")0")
			return
		}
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
	case shaderir.Unary:
		out.WriteByte('(')
		out.WriteString(opString(e.Op))
		w.writeExpr(out, &e.Exprs[0], env)
		out.WriteByte(')')
	case shaderir.Binary:
		switch e.Op {
		case shaderir.MatrixMul:
			out.WriteString("mul(")
			w.writeExpr(out, &e.Exprs[0], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteByte(')')
			return
		case shaderir.VectorEqualOp:
			out.WriteString("all((")
			w.writeExpr(out, &e.Exprs[0], env)
			out.WriteString(") == (")
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString("))")
			return
		case shaderir.VectorNotEqualOp:
			out.WriteString("!all((")
			w.writeExpr(out, &e.Exprs[0], env)
			out.WriteString(") == (")
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString("))")
			return
		case shaderir.AndNot:
			out.WriteString("((")
			w.writeExpr(out, &e.Exprs[0], env)
			out.WriteString(") & ~(")
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString("))")
			return
		}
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
		out.WriteByte('(')
		w.writeExpr(out, &e.Exprs[0], env)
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
		if shaderir.TypeOf(&e.Exprs[0], env).IsMatrix() {
			out.WriteString("transpose(")
			w.writeExpr(out, &e.Exprs[0], env)
			out.WriteString(")[")
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteByte(']')
			return
		}
		out.WriteByte('(')
		w.writeExpr(out, &e.Exprs[0], env)
		out.WriteString(")[")
		w.writeExpr(out, &e.Exprs[1], env)
		out.WriteByte(']')
	case shaderir.Call:
		callee := &e.Exprs[0]
		if callee.BuiltinFunc == shaderir.ArrayLength && len(e.Exprs) > 1 {
			array := e.Exprs[1]
			if ref, ok := w.storageRef(array, env); ok && ref.typ.Main == shaderir.Array && len(ref.typ.Sub) > 0 {
				w.markLenHelper(ref.binding)
				out.WriteString("__len_B")
				writeInt(out, ref.binding)
				out.WriteByte('(')
				out.WriteString(ref.address())
				out.WriteString(", ")
				writeInt(out, ref.typ.Sub[0].StorageStride())
				out.WriteString("u)")
				return
			}
			if array.Type == shaderir.BindingVariable {
				w.markLenHelper(array.Index)
				out.WriteString("__len_B")
				writeInt(out, array.Index)
				out.WriteString("()")
				return
			}
			out.WriteString("0u")
			return
		}
		if callee.Type == shaderir.FunctionExpr {
			isArr := env.FuncReturn(callee.Index).Main == shaderir.Array
			if isArr {
				out.WriteByte('(')
			}
			out.WriteByte('F')
			writeInt(out, callee.Index)
			out.WriteByte('(')
			for i := 1; i < len(e.Exprs); i++ {
				if i > 1 {
					out.WriteString(", ")
				}
				w.writeExpr(out, &e.Exprs[i], env)
			}
			out.WriteByte(')')
			if isArr {
				out.WriteString(").v")
			}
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
		case shaderir.TextureSample:
			texIdx := e.Exprs[1].Index
			suffix := ""
			if texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Type.Main == shaderir.TextureDepth2D {
				suffix = ".x"
			}
			if texKind == shaderir.Texture2DArray && nArgs >= 4 {
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(".Sample(")
				w.writeExpr(out, &e.Exprs[2], env)
				out.WriteString(", float3(")
				w.writeExpr(out, &e.Exprs[3], env)
				out.WriteString(", float(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString(")))")
				return
			}
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".Sample(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			writeArgs(3)
			out.WriteByte(')')
			out.WriteString(suffix)
		case shaderir.TextureSampleLevel:
			texIdx := e.Exprs[1].Index
			suffix := ""
			if texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Type.Main == shaderir.TextureDepth2D {
				suffix = ".x"
			}
			if texKind == shaderir.Texture2DArray && nArgs >= 5 {
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(".SampleLevel(")
				w.writeExpr(out, &e.Exprs[2], env)
				out.WriteString(", float3(")
				w.writeExpr(out, &e.Exprs[3], env)
				out.WriteString(", float(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString(")), ")
				w.writeExpr(out, &e.Exprs[5], env)
				out.WriteByte(')')
				return
			}
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".SampleLevel(")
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
			out.WriteString(suffix)
		case shaderir.TextureSampleBias:
			if texKind == shaderir.Texture2DArray && nArgs >= 5 {
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(".SampleBias(")
				w.writeExpr(out, &e.Exprs[2], env)
				out.WriteString(", float3(")
				w.writeExpr(out, &e.Exprs[3], env)
				out.WriteString(", float(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString(")), ")
				w.writeExpr(out, &e.Exprs[5], env)
				out.WriteByte(')')
				return
			}
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".SampleBias(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			writeArgs(3)
			out.WriteByte(')')
		case shaderir.TextureSampleGrad:
			if texKind == shaderir.Texture2DArray && nArgs >= 6 {
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(".SampleGrad(")
				w.writeExpr(out, &e.Exprs[2], env)
				out.WriteString(", float3(")
				w.writeExpr(out, &e.Exprs[3], env)
				out.WriteString(", float(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString(")), ")
				w.writeExpr(out, &e.Exprs[5], env)
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[6], env)
				out.WriteByte(')')
				return
			}
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".SampleGrad(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			writeArgs(3)
			out.WriteByte(')')
		case shaderir.TextureSampleCompare:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".SampleCmp(")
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
			out.WriteString(".SampleCmpLevelZero(")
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
		case shaderir.TextureLoad:
			if e.Exprs[1].Type == shaderir.BindingVariable && e.Exprs[1].Index >= 0 && e.Exprs[1].Index < len(w.p.Bindings) && w.p.Bindings[e.Exprs[1].Index].Kind == shaderir.BindingStorageTexture {
				switch w.p.Bindings[e.Exprs[1].Index].StorageFormat {
				case shaderir.StorageFormatR32Uint:
					out.WriteString("uint4(")
					w.writeExpr(out, &e.Exprs[1], env)
					out.WriteByte('[')
					w.writeExpr(out, &e.Exprs[2], env)
					out.WriteString("], 0u, 0u, 1u)")
				case shaderir.StorageFormatR32Sint:
					out.WriteString("int4(")
					w.writeExpr(out, &e.Exprs[1], env)
					out.WriteByte('[')
					w.writeExpr(out, &e.Exprs[2], env)
					out.WriteString("], 0, 0, 1)")
				case shaderir.StorageFormatR32Float:
					out.WriteString("float4(")
					w.writeExpr(out, &e.Exprs[1], env)
					out.WriteByte('[')
					w.writeExpr(out, &e.Exprs[2], env)
					out.WriteString("], 0.0, 0.0, 1.0)")
				default:
					w.writeExpr(out, &e.Exprs[1], env)
					out.WriteByte('[')
					w.writeExpr(out, &e.Exprs[2], env)
					out.WriteByte(']')
				}
				return
			}
			if texKind == shaderir.Texture2DArray && nArgs >= 4 {
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(".Load(int4(")
				w.writeExpr(out, &e.Exprs[2], env)
				out.WriteString(", int(")
				w.writeExpr(out, &e.Exprs[3], env)
				out.WriteString("), int(")
				w.writeExpr(out, &e.Exprs[4], env)
				out.WriteString(")))")
				return
			}
			if texKind == shaderir.Texture3D && nArgs >= 3 {
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(".Load(int4(")
				w.writeExpr(out, &e.Exprs[2], env)
				out.WriteString(", int(")
				w.writeExpr(out, &e.Exprs[3], env)
				out.WriteString(")))")
				return
			}
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteString(".Load(int3(")
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString(", ")
			w.writeExpr(out, &e.Exprs[3], env)
			out.WriteString("))")
			texIdx := e.Exprs[1].Index
			if texIdx >= 0 && texIdx < len(w.p.Bindings) && w.p.Bindings[texIdx].Type.Main == shaderir.TextureDepth2D {
				out.WriteString(".x")
			}
		case shaderir.TextureDimensions:
			if e.Exprs[1].Type == shaderir.BindingVariable && e.Exprs[1].Index >= 0 && e.Exprs[1].Index < len(w.p.Bindings) && w.p.Bindings[e.Exprs[1].Index].Kind == shaderir.BindingStorageTexture {
				elem := hlslStorageTexelType(w.p.Bindings[e.Exprs[1].Index].StorageFormat)
				if texKind == shaderir.TextureStorage3D {
					w.markDimStorage(elem, true)
					out.WriteString("__dimStorage3D_")
				} else {
					w.markDimStorage(elem, false)
					out.WriteString("__dimStorage2D_")
				}
				out.WriteString(elem)
				out.WriteByte('(')
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteByte(')')
				return
			}
			writeLod := func() {
				if nArgs >= 2 {
					out.WriteString("uint(")
					w.writeExpr(out, &e.Exprs[2], env)
					out.WriteByte(')')
				} else {
					out.WriteString("0u")
				}
			}
			switch texKind {
			case shaderir.Texture3D:
				w.usesDim3Helper = true
				out.WriteString("__dim3(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(", ")
				writeLod()
				out.WriteByte(')')
			case shaderir.Texture2DArray:
				w.usesDim2ArrayHelper = true
				out.WriteString("__dim2Array(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(", ")
				writeLod()
				out.WriteByte(')')
			case shaderir.TextureCube:
				w.usesDimCubeHelper = true
				out.WriteString("__dimCube(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(", ")
				writeLod()
				out.WriteByte(')')
			case shaderir.TextureMultisampled2D:
				w.usesDim2MSHelper = true
				out.WriteString("__dim2MS(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteByte(')')
			default:
				w.usesDim2Helper = true
				out.WriteString("__dim2(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteString(", ")
				writeLod()
				out.WriteByte(')')
			}
		case shaderir.TextureStore:
			w.writeExpr(out, &e.Exprs[1], env)
			out.WriteByte('[')
			w.writeExpr(out, &e.Exprs[2], env)
			out.WriteString("] = ")
			if e.Exprs[1].Type == shaderir.BindingVariable && e.Exprs[1].Index >= 0 && e.Exprs[1].Index < len(w.p.Bindings) {
				switch w.p.Bindings[e.Exprs[1].Index].StorageFormat {
				case shaderir.StorageFormatR32Uint, shaderir.StorageFormatR32Sint, shaderir.StorageFormatR32Float:
					out.WriteByte('(')
					w.writeExpr(out, &e.Exprs[3], env)
					out.WriteString(").x")
					return
				}
			}
			w.writeExpr(out, &e.Exprs[3], env)
		case shaderir.WorkgroupBarrier:
			out.WriteString("GroupMemoryBarrierWithGroupSync()")
		case shaderir.StorageBarrier:
			out.WriteString("DeviceMemoryBarrierWithGroupSync()")
		case shaderir.Atan2:
			out.WriteString("atan2(")
			writeArgs(1)
			out.WriteByte(')')
		case shaderir.Vec2F, shaderir.Vec3F, shaderir.Vec4F,
			shaderir.IVec2F, shaderir.IVec3F, shaderir.IVec4F,
			shaderir.UVec2F, shaderir.UVec3F, shaderir.UVec4F:
			var cc compileContext
			fn := cc.builtinFuncString(callee.BuiltinFunc)
			if nArgs == 1 {
				out.WriteByte('(')
				out.WriteString(fn)
				out.WriteString(")(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteByte(')')
				return
			}
			out.WriteString(fn)
			out.WriteByte('(')
			writeArgs(1)
			out.WriteByte(')')
		case shaderir.Mat2F:
			if nArgs == 1 {
				out.WriteString("float2x2FromScalar(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteByte(')')
				return
			}
			out.WriteString("transpose(float2x2(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Mat3F:
			if nArgs == 1 {
				out.WriteString("float3x3FromScalar(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteByte(')')
				return
			}
			out.WriteString("transpose(float3x3(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Mat4F:
			if nArgs == 1 {
				out.WriteString("float4x4FromScalar(")
				w.writeExpr(out, &e.Exprs[1], env)
				out.WriteByte(')')
				return
			}
			out.WriteString("transpose(float4x4(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Mat2x3F:
			out.WriteString("transpose(float2x3(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Mat2x4F:
			out.WriteString("transpose(float2x4(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Mat3x2F:
			out.WriteString("transpose(float3x2(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Mat3x4F:
			out.WriteString("transpose(float3x4(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Mat4x2F:
			out.WriteString("transpose(float4x2(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Mat4x3F:
			out.WriteString("transpose(float4x3(")
			writeArgs(1)
			out.WriteString("))")
		case shaderir.Min, shaderir.Max:
			var cc compileContext
			fn := cc.builtinFuncString(callee.BuiltinFunc)
			for i := 1; i < nArgs; i++ {
				out.WriteString(fn)
				out.WriteByte('(')
			}
			w.writeExpr(out, &e.Exprs[1], env)
			for i := 2; i < len(e.Exprs); i++ {
				out.WriteString(", ")
				w.writeExpr(out, &e.Exprs[i], env)
				out.WriteByte(')')
			}
		default:
			var cc compileContext
			out.WriteString(cc.builtinFuncString(callee.BuiltinFunc))
			out.WriteByte('(')
			writeArgs(1)
			out.WriteByte(')')
		}
	default:
		out.WriteByte('0')
	}
}

func isAtomicBuiltin(f shaderir.BuiltinFunc) bool {
	switch f {
	case shaderir.AtomicLoad, shaderir.AtomicStore, shaderir.AtomicAdd, shaderir.AtomicSub,
		shaderir.AtomicMax, shaderir.AtomicMin, shaderir.AtomicAnd, shaderir.AtomicOr,
		shaderir.AtomicXor, shaderir.AtomicExchange, shaderir.AtomicCompareExchangeWeak:
		return true
	}
	return false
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

func (w *pipeWriter) emitAtomicToRawStorage(indent string, lhsExpr, call shaderir.Expr, env *blockEnv) []string {
	unsigned := w.isAtomicUint(call)
	var decl string
	if call.Exprs[0].BuiltinFunc == shaderir.AtomicCompareExchangeWeak {
		scalar := shaderir.Int
		if unsigned {
			scalar = shaderir.Uint
		}
		resName := w.typeStr(shaderir.AtomicCompareExchangeResultType(scalar))
		decl = fmt.Sprintf("%s __ares = (%s)0;", resName, resName)
	} else if unsigned {
		decl = "uint __ares = 0u;"
	} else {
		decl = "int __ares = 0;"
	}
	lines := []string{indent + "{", indent + "\t" + decl}
	lines = append(lines, w.emitAtomicStmt(indent+"\t", "__ares", call, env)...)
	storeLines, _ := w.emitStorageAssignExpr(indent+"\t", lhsExpr, "__ares", env)
	lines = append(lines, storeLines...)
	lines = append(lines, indent+"}")
	return lines
}

func (w *pipeWriter) emitAtomicStmt(indent, lhs string, call shaderir.Expr, env *blockEnv) []string {
	if ref, ok := w.storageRef(call.Exprs[1], env); ok {
		return w.emitRawAtomicStmt(indent, lhs, ref, call, env)
	}
	fn := call.Exprs[0].BuiltinFunc
	dst := w.emitExpr(call.Exprs[1], env)
	unsigned := w.isAtomicUint(call)
	scalarStr, zeroLit := "int", "0"
	if unsigned {
		scalarStr, zeroLit = "uint", "0u"
	}
	emitInterlocked := func(intrinsic, val string) []string {
		if lhs != "" {
			return []string{fmt.Sprintf("%s%s(%s, %s, %s);", indent, intrinsic, dst, val, lhs)}
		}
		return []string{fmt.Sprintf("%s%s(%s, %s);", indent, intrinsic, dst, val)}
	}
	switch fn {
	case shaderir.AtomicLoad:
		if lhs != "" {
			return []string{fmt.Sprintf("%sInterlockedAdd(%s, %s, %s);", indent, dst, zeroLit, lhs)}
		}
		return []string{
			indent + "{",
			fmt.Sprintf("%s\t%s __orig = %s;", indent, scalarStr, zeroLit),
			fmt.Sprintf("%s\tInterlockedAdd(%s, %s, __orig);", indent, dst, zeroLit),
			indent + "}",
		}
	case shaderir.AtomicStore:
		val := w.emitExpr(call.Exprs[2], env)
		return []string{
			indent + "{",
			fmt.Sprintf("%s\t%s __orig = %s;", indent, scalarStr, zeroLit),
			fmt.Sprintf("%s\tInterlockedExchange(%s, %s, __orig);", indent, dst, val),
			indent + "}",
		}
	case shaderir.AtomicAdd:
		return emitInterlocked("InterlockedAdd", w.emitExpr(call.Exprs[2], env))
	case shaderir.AtomicSub:
		val := w.emitExpr(call.Exprs[2], env)
		neg := fmt.Sprintf("-(%s)", val)
		if unsigned {
			neg = fmt.Sprintf("(0u - (%s))", val)
		}
		return emitInterlocked("InterlockedAdd", neg)
	case shaderir.AtomicMax:
		return emitInterlocked("InterlockedMax", w.emitExpr(call.Exprs[2], env))
	case shaderir.AtomicMin:
		return emitInterlocked("InterlockedMin", w.emitExpr(call.Exprs[2], env))
	case shaderir.AtomicAnd:
		return emitInterlocked("InterlockedAnd", w.emitExpr(call.Exprs[2], env))
	case shaderir.AtomicOr:
		return emitInterlocked("InterlockedOr", w.emitExpr(call.Exprs[2], env))
	case shaderir.AtomicXor:
		return emitInterlocked("InterlockedXor", w.emitExpr(call.Exprs[2], env))
	case shaderir.AtomicExchange:
		val := w.emitExpr(call.Exprs[2], env)
		if lhs != "" {
			return []string{fmt.Sprintf("%sInterlockedExchange(%s, %s, %s);", indent, dst, val, lhs)}
		}
		return []string{
			indent + "{",
			fmt.Sprintf("%s\t%s __orig = %s;", indent, scalarStr, zeroLit),
			fmt.Sprintf("%s\tInterlockedExchange(%s, %s, __orig);", indent, dst, val),
			indent + "}",
		}
	case shaderir.AtomicCompareExchangeWeak:
		cmp := w.emitExpr(call.Exprs[2], env)
		val := w.emitExpr(call.Exprs[3], env)
		if lhs == "" {
			return []string{
				indent + "{",
				fmt.Sprintf("%s\t%s __orig = %s;", indent, scalarStr, zeroLit),
				fmt.Sprintf("%s\tInterlockedCompareExchange(%s, %s, %s, __orig);", indent, dst, cmp, val),
				indent + "}",
			}
		}
		scalar := shaderir.Int
		if unsigned {
			scalar = shaderir.Uint
		}
		resName := w.typeStr(shaderir.AtomicCompareExchangeResultType(scalar))
		w.markNeedStructCtor(resName)
		return []string{
			indent + "{",
			fmt.Sprintf("%s\t%s __cmp = %s;", indent, scalarStr, cmp),
			fmt.Sprintf("%s\t%s __orig = %s;", indent, scalarStr, zeroLit),
			fmt.Sprintf("%s\tInterlockedCompareExchange(%s, __cmp, %s, __orig);", indent, dst, val),
			fmt.Sprintf("%s\t%s = __make_%s(__orig, __orig == __cmp);", indent, lhs, resName),
			indent + "}",
		}
	}
	return nil
}

func (w *pipeWriter) emitRawAtomicStmt(indent, lhs string, ref storageRef, call shaderir.Expr, env *blockEnv) []string {
	fn := call.Exprs[0].BuiltinFunc
	buf := fmt.Sprintf("B%d", ref.binding)
	addr := ref.address()
	unsigned := w.isAtomicUint(call)
	toUint := func(expr string) string {
		if unsigned {
			return expr
		}
		return fmt.Sprintf("asuint(%s)", expr)
	}
	fromUint := func(expr string) string {
		if unsigned {
			return expr
		}
		return fmt.Sprintf("asint(%s)", expr)
	}
	emitMethod := func(method, uval string) []string {
		if lhs == "" {
			return []string{fmt.Sprintf("%s%s.%s(%s, %s);", indent, buf, method, addr, uval)}
		}
		if unsigned {
			return []string{fmt.Sprintf("%s%s.%s(%s, %s, %s);", indent, buf, method, addr, uval, lhs)}
		}
		return []string{
			indent + "{",
			fmt.Sprintf("%s\tuint __orig = 0u;", indent),
			fmt.Sprintf("%s\t%s.%s(%s, %s, __orig);", indent, buf, method, addr, uval),
			fmt.Sprintf("%s\t%s = asint(__orig);", indent, lhs),
			indent + "}",
		}
	}
	switch fn {
	case shaderir.AtomicLoad:
		if lhs == "" {
			return []string{
				indent + "{",
				fmt.Sprintf("%s\tuint __orig = 0u;", indent),
				fmt.Sprintf("%s\t%s.InterlockedAdd(%s, 0u, __orig);", indent, buf, addr),
				indent + "}",
			}
		}
		return emitMethod("InterlockedAdd", "0u")
	case shaderir.AtomicStore:
		uval := toUint(w.emitExpr(call.Exprs[2], env))
		return []string{
			indent + "{",
			fmt.Sprintf("%s\tuint __orig = 0u;", indent),
			fmt.Sprintf("%s\t%s.InterlockedExchange(%s, %s, __orig);", indent, buf, addr, uval),
			indent + "}",
		}
	case shaderir.AtomicAdd:
		return emitMethod("InterlockedAdd", toUint(w.emitExpr(call.Exprs[2], env)))
	case shaderir.AtomicSub:
		uval := toUint(w.emitExpr(call.Exprs[2], env))
		return emitMethod("InterlockedAdd", fmt.Sprintf("(0u - (%s))", uval))
	case shaderir.AtomicMax, shaderir.AtomicMin:
		if unsigned {
			method := "InterlockedMax"
			if fn == shaderir.AtomicMin {
				method = "InterlockedMin"
			}
			return emitMethod(method, w.emitExpr(call.Exprs[2], env))
		}
		cmpFn := "max"
		if fn == shaderir.AtomicMin {
			cmpFn = "min"
		}
		val := w.emitExpr(call.Exprs[2], env)
		lines := []string{
			indent + "{",
			fmt.Sprintf("%s\tuint __addr = %s;", indent, addr),
			fmt.Sprintf("%s\tint __val = %s;", indent, val),
			fmt.Sprintf("%s\tuint __cur = %s.Load(__addr);", indent, buf),
			fmt.Sprintf("%s\tuint __prev = 0u;", indent),
			fmt.Sprintf("%s\twhile (true) {", indent),
			fmt.Sprintf("%s\t\tint __next = %s(asint(__cur), __val);", indent, cmpFn),
			fmt.Sprintf("%s\t\t%s.InterlockedCompareExchange(__addr, __cur, asuint(__next), __prev);", indent, buf),
			fmt.Sprintf("%s\t\tif (__prev == __cur) {", indent),
			fmt.Sprintf("%s\t\t\tbreak;", indent),
			fmt.Sprintf("%s\t\t}", indent),
			fmt.Sprintf("%s\t\t__cur = __prev;", indent),
			fmt.Sprintf("%s\t}", indent),
		}
		if lhs != "" {
			lines = append(lines, fmt.Sprintf("%s\t%s = asint(__prev);", indent, lhs))
		}
		lines = append(lines, indent+"}")
		return lines
	case shaderir.AtomicAnd:
		return emitMethod("InterlockedAnd", toUint(w.emitExpr(call.Exprs[2], env)))
	case shaderir.AtomicOr:
		return emitMethod("InterlockedOr", toUint(w.emitExpr(call.Exprs[2], env)))
	case shaderir.AtomicXor:
		return emitMethod("InterlockedXor", toUint(w.emitExpr(call.Exprs[2], env)))
	case shaderir.AtomicExchange:
		uval := toUint(w.emitExpr(call.Exprs[2], env))
		if lhs == "" {
			return []string{
				indent + "{",
				fmt.Sprintf("%s\tuint __orig = 0u;", indent),
				fmt.Sprintf("%s\t%s.InterlockedExchange(%s, %s, __orig);", indent, buf, addr, uval),
				indent + "}",
			}
		}
		return emitMethod("InterlockedExchange", uval)
	case shaderir.AtomicCompareExchangeWeak:
		ucmp := toUint(w.emitExpr(call.Exprs[2], env))
		uval := toUint(w.emitExpr(call.Exprs[3], env))
		if lhs == "" {
			return []string{
				indent + "{",
				fmt.Sprintf("%s\tuint __orig = 0u;", indent),
				fmt.Sprintf("%s\t%s.InterlockedCompareExchange(%s, %s, %s, __orig);", indent, buf, addr, ucmp, uval),
				indent + "}",
			}
		}
		scalar := shaderir.Int
		if unsigned {
			scalar = shaderir.Uint
		}
		resName := w.typeStr(shaderir.AtomicCompareExchangeResultType(scalar))
		w.markNeedStructCtor(resName)
		return []string{
			indent + "{",
			fmt.Sprintf("%s\tuint __cmp = %s;", indent, ucmp),
			fmt.Sprintf("%s\tuint __orig = 0u;", indent),
			fmt.Sprintf("%s\t%s.InterlockedCompareExchange(%s, __cmp, %s, __orig);", indent, buf, addr, uval),
			fmt.Sprintf("%s\t%s = __make_%s(%s, __orig == __cmp);", indent, lhs, resName, fromUint("__orig")),
			indent + "}",
		}
	}
	return nil
}

func (w *pipeWriter) texType(e shaderir.Expr) shaderir.BasicType {
	if e.Type == shaderir.BindingVariable && e.Index >= 0 && e.Index < len(w.p.Bindings) {
		return w.p.Bindings[e.Index].Type.Main
	}
	return shaderir.Texture2D
}

func hlslConstLit(c shaderir.Const, unsigned bool) string {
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
