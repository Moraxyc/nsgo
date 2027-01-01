package android

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/glgpu"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
)

// GPU view protocol encoding and decoding (docs/architecture/gpu.md, #1109). This file builds on every OS so unit tests can verify GLSL ES 3.00 pipeline compilation, binary GPU frame serialization, upload chunking, and GPU event decoding without an Android device.

// maxGPUChunk bounds a single buffer upload op so large static meshes split cleanly into sequential pipe messages under maxMessage (64 MiB).
const maxGPUChunk = 16 << 20

// gpuStepInstanceRate is the step mode of a vertex buffer whose elements more than one instance shares; how many follows (GpuView.STEP_INSTANCE_RATE). Only a runtime whose ready event says it reads one gets any: gpu.Device refuses such a pipeline without Features.InstanceStepRate.
const gpuStepInstanceRate byte = 2

// maxGPUFrameBudget bounds the raw payload bytes accumulated in one GPUFrame message before flushing a preceding non-presenting batch.
const maxGPUFrameBudget = maxMessage / 2

// writeGPUViewConfig writes an ItemGPU payload as NsgoView.apply reads it.
func writeGPUViewConfig(w *writer, c *driver.GPUViewConfig) {
	var cfg driver.GPUViewConfig
	if c != nil {
		cfg = *c
	}
	w.byte(byte(cfg.ColorFormat))
	w.byte(byte(cfg.DepthFormat))
	w.u32(uint32(max(cfg.SampleCount, 1)))
}

// glslCompilePipeline wraps glsl.CompilePipeline so unit tests can count IR translations and assert zero calls on warm CachedArtifacts hits.
var glslCompilePipeline = glsl.CompilePipeline

// compiledGLESFromArtifacts reconstructs glsl.PipelineSource directly from desc.CachedArtifacts without invoking glsl.CompilePipeline.
func compiledGLESFromArtifacts(desc *driver.GPUPipelineDesc, version glsl.GLSLVersion) (glsl.PipelineSource, bool) {
	if desc == nil || desc.CachedArtifacts == nil {
		return glsl.PipelineSource{}, false
	}
	wantHeader := "#version 300 es"
	if version == glsl.GLSLVersionES310 {
		wantHeader = "#version 310 es"
	} else if version != glsl.GLSLVersionES300 {
		return glsl.PipelineSource{}, false
	}
	art := desc.CachedArtifacts
	if art.GLESVertexSource == "" || !strings.HasPrefix(art.GLESVertexSource, wantHeader) {
		return glsl.PipelineSource{}, false
	}
	wantFrag := desc.Fragment.IR != nil || (desc.Vertex.IR == nil && art.GLESFragmentSource != "")
	if wantFrag && (art.GLESFragmentSource == "" || !strings.HasPrefix(art.GLESFragmentSource, wantHeader)) {
		return glsl.PipelineSource{}, false
	}
	if (programUsesStorage(desc.Vertex.IR) || programUsesStorage(desc.Fragment.IR)) && len(art.GLESStorageBuffers) == 0 && len(art.GLESStorageImages) == 0 {
		return glsl.PipelineSource{}, false
	}
	out := glsl.PipelineSource{
		VertexSource: art.GLESVertexSource,
	}
	if wantFrag {
		out.FragmentSource = art.GLESFragmentSource
	}
	if len(art.GLESUniformBlocks) > 0 {
		out.UniformBlocks = make([]glsl.UniformBlockSlot, len(art.GLESUniformBlocks))
		for i, u := range art.GLESUniformBlocks {
			out.UniformBlocks[i] = glsl.UniformBlockSlot{
				Group:     u.Group,
				Binding:   u.Binding,
				BlockName: u.BlockName,
				Slot:      u.Slot,
			}
		}
	}
	if len(art.GLESStorageBuffers) > 0 {
		out.StorageBuffers = make([]glsl.StorageBufferSlot, len(art.GLESStorageBuffers))
		for i, sb := range art.GLESStorageBuffers {
			out.StorageBuffers[i] = glsl.StorageBufferSlot{
				Group:     sb.Group,
				Binding:   sb.Binding,
				BlockName: sb.BlockName,
				Slot:      sb.Slot,
				ReadOnly:  sb.ReadOnly,
			}
		}
	}
	if len(art.GLESStorageImages) > 0 {
		out.StorageImages = make([]glsl.StorageImageSlot, len(art.GLESStorageImages))
		for i, si := range art.GLESStorageImages {
			out.StorageImages[i] = glsl.StorageImageSlot{
				Group:   si.Group,
				Binding: si.Binding,
				Name:    si.Name,
				Slot:    si.Slot,
				Access:  shaderir.StorageAccess(si.Access),
			}
		}
	}
	if len(art.GLESSamplerPairs) > 0 {
		out.SamplerPairs = make([]glsl.SamplerPair, len(art.GLESSamplerPairs))
		for i, sp := range art.GLESSamplerPairs {
			out.SamplerPairs[i] = glsl.SamplerPair{
				Name:           sp.Name,
				Unit:           sp.Unit,
				TextureGroup:   sp.TextureGroup,
				TextureBinding: sp.TextureBinding,
				SamplerGroup:   sp.SamplerGroup,
				SamplerBinding: sp.SamplerBinding,
				HasSampler:     sp.HasSampler,
				TextureType:    shaderir.BasicType(sp.TextureType),
				Comparison:     sp.Comparison,
			}
		}
	}
	return out, true
}

func programUsesStorage(p *shaderir.Program) bool {
	if p == nil {
		return false
	}
	for _, b := range p.Bindings {
		switch b.Kind {
		case shaderir.BindingStorageBufferRead, shaderir.BindingStorageBufferReadWrite, shaderir.BindingStorageTexture:
			return true
		}
	}
	return false
}

// compileGPUPipeline compiles a GPUPipelineDesc's shaderir stages into GLSL ES 3.00 (or ES 3.10 when storage bindings are used) vertex and fragment sources plus flattened resource binding tables for Android's GpuView.java, bypassing IR translation whenever desc.CachedArtifacts carries valid sources for the required GLSL ES version.
func compileGPUPipeline(desc *driver.GPUPipelineDesc) (glsl.PipelineSource, error) {
	if desc == nil {
		return glsl.PipelineSource{}, fmt.Errorf("android gpu: nil pipeline descriptor")
	}
	needsES31 := programUsesStorage(desc.Vertex.IR) || programUsesStorage(desc.Fragment.IR)
	ver := glsl.GLSLVersionES300
	verName := "GLSL ES 3.00"
	if needsES31 {
		ver = glsl.GLSLVersionES310
		verName = "GLSL ES 3.10"
	}
	if compiled, ok := compiledGLESFromArtifacts(desc, ver); ok {
		return compiled, nil
	}
	if desc.Vertex.IR == nil {
		return glsl.PipelineSource{}, fmt.Errorf("android gpu: pipeline missing vertex shader IR")
	}
	// Common case: single WGSL module containing both @vertex and @fragment.
	if desc.Fragment.IR == nil || desc.Fragment.IR == desc.Vertex.IR {
		src, err := glslCompilePipeline(desc.Vertex.IR, ver)
		if err != nil {
			return glsl.PipelineSource{}, fmt.Errorf("android gpu: compile %s: %w", verName, err)
		}
		if desc.Fragment.IR == nil {
			src.FragmentSource = ""
		}
		return src, nil
	}

	// Separate vertex and fragment shaderir programs: compile each and merge their binding tables deterministically.
	vs, err := glslCompilePipeline(desc.Vertex.IR, ver)
	if err != nil {
		return glsl.PipelineSource{}, fmt.Errorf("android gpu: compile vertex %s: %w", verName, err)
	}
	fs, err := glslCompilePipeline(desc.Fragment.IR, ver)
	if err != nil {
		return glsl.PipelineSource{}, fmt.Errorf("android gpu: compile fragment %s: %w", verName, err)
	}
	merged := glsl.PipelineSource{
		VertexSource:   vs.VertexSource,
		FragmentSource: fs.FragmentSource,
	}
	seenUB := map[string]bool{}
	var nextSlot uint32
	for _, ub := range append(vs.UniformBlocks, fs.UniformBlocks...) {
		key := fmt.Sprintf("%d:%d:%s", ub.Group, ub.Binding, ub.BlockName)
		if seenUB[key] {
			continue
		}
		seenUB[key] = true
		ub.Slot = nextSlot
		nextSlot++
		merged.UniformBlocks = append(merged.UniformBlocks, ub)
	}
	seenSP := map[string]bool{}
	var nextUnit uint32
	for _, sp := range append(vs.SamplerPairs, fs.SamplerPairs...) {
		if seenSP[sp.Name] {
			continue
		}
		seenSP[sp.Name] = true
		sp.Unit = nextUnit
		nextUnit++
		merged.SamplerPairs = append(merged.SamplerPairs, sp)
	}
	seenSB := map[string]bool{}
	for _, sb := range append(vs.StorageBuffers, fs.StorageBuffers...) {
		key := fmt.Sprintf("%d:%d:%s", sb.Group, sb.Binding, sb.BlockName)
		if seenSB[key] {
			continue
		}
		seenSB[key] = true
		merged.StorageBuffers = append(merged.StorageBuffers, sb)
	}
	seenSI := map[string]bool{}
	for _, si := range append(vs.StorageImages, fs.StorageImages...) {
		key := fmt.Sprintf("%d:%d:%s", si.Group, si.Binding, si.Name)
		if seenSI[key] {
			continue
		}
		seenSI[key] = true
		merged.StorageImages = append(merged.StorageImages, si)
	}
	return merged, nil
}

// compileGPUComputePipeline compiles a GPUComputePipelineDesc's shaderir stage into GLSL ES 3.10 compute source and resource binding tables for Android's GpuView.java.
func compileGPUComputePipeline(desc *driver.GPUComputePipelineDesc) (glsl.PipelineSource, error) {
	if desc == nil || desc.Compute.IR == nil || desc.Compute.IR.ComputeFunc.Block == nil {
		return glsl.PipelineSource{}, fmt.Errorf("android gpu: compute pipeline missing compute shader IR")
	}
	src, err := glslCompilePipeline(desc.Compute.IR, glsl.GLSLVersionES310)
	if err != nil {
		return glsl.PipelineSource{}, fmt.Errorf("android gpu: compile compute GLSL ES 3.10: %w", err)
	}
	if src.ComputeSource == "" {
		return glsl.PipelineSource{}, fmt.Errorf("android gpu: empty compute shader source")
	}
	return src, nil
}

// splitGPUFrames expands oversized buffer uploads into chunks <= maxGPUChunk and splits multi-op frames so every encoded extGPUFrame stays safely below maxMessage. Only the final frame preserves f.Copies, f.Passes, and f.Present.
func splitGPUFrames(f driver.GPUFrame) []driver.GPUFrame {
	var expanded []driver.GPUResourceOp
	for _, op := range f.Ops {
		switch op.Kind {
		case driver.GPUOpCreateBuffer:
			if op.Buffer != nil && len(op.Buffer.Data) > maxGPUChunk {
				desc := *op.Buffer
				data := desc.Data
				desc.Data = nil
				expanded = append(expanded, driver.GPUResourceOp{
					Kind:   driver.GPUOpCreateBuffer,
					ID:     op.ID,
					Buffer: &desc,
				})
				for off := 0; off < len(data); off += maxGPUChunk {
					end := min(off+maxGPUChunk, len(data))
					expanded = append(expanded, driver.GPUResourceOp{
						Kind:   driver.GPUOpWriteBuffer,
						ID:     op.ID,
						Offset: uint64(off),
						Data:   data[off:end],
					})
				}
				continue
			}
		case driver.GPUOpWriteBuffer:
			if len(op.Data) > maxGPUChunk {
				for off := 0; off < len(op.Data); off += maxGPUChunk {
					end := min(off+maxGPUChunk, len(op.Data))
					expanded = append(expanded, driver.GPUResourceOp{
						Kind:   driver.GPUOpWriteBuffer,
						ID:     op.ID,
						Offset: op.Offset + uint64(off),
						Data:   op.Data[off:end],
					})
				}
				continue
			}
		case driver.GPUOpWriteTexture:
			if len(op.Data) > maxGPUChunk && op.DataLayout.BytesPerRow > 0 && op.DataLayout.Offset < uint64(len(op.Data)) {
				data := op.Data[op.DataLayout.Offset:]
				bpr := int(op.DataLayout.BytesPerRow)
				sliceRows := int(op.DataLayout.RowsPerImage)
				totalRows := len(data) / bpr
				if sliceRows > 0 && sliceRows < totalRows && len(data) > sliceRows*bpr {
					// Multi-slice 3D write: chunk along Z slices so rows per slice stay intact.
					sliceBytes := sliceRows * bpr
					totalSlices := len(data) / sliceBytes
					slicesPerChunk := max(maxGPUChunk/sliceBytes, 1)
					if totalSlices > slicesPerChunk {
						for s := 0; s < totalSlices; s += slicesPerChunk {
							nSlices := min(slicesPerChunk, totalSlices-s)
							dst := op.TextureDst
							dst.OriginZ += uint32(s)
							expanded = append(expanded, driver.GPUResourceOp{
								Kind:       driver.GPUOpWriteTexture,
								ID:         op.ID,
								TextureDst: dst,
								DataLayout: driver.GPUDataLayout{
									Offset:       0,
									BytesPerRow:  op.DataLayout.BytesPerRow,
									RowsPerImage: op.DataLayout.RowsPerImage,
								},
								Data: data[s*sliceBytes : (s+nSlices)*sliceBytes],
							})
						}
						continue
					}
					break
				}
				if sliceRows > 0 && sliceRows < totalRows {
					totalRows = sliceRows
				}
				rowsPerChunk := max(maxGPUChunk/bpr, 1)
				if totalRows > rowsPerChunk {
					for row := 0; row < totalRows; row += rowsPerChunk {
						nRows := min(rowsPerChunk, totalRows-row)
						dst := op.TextureDst
						dst.OriginY += uint32(row)
						expanded = append(expanded, driver.GPUResourceOp{
							Kind:       driver.GPUOpWriteTexture,
							ID:         op.ID,
							TextureDst: dst,
							DataLayout: driver.GPUDataLayout{
								Offset:       0,
								BytesPerRow:  op.DataLayout.BytesPerRow,
								RowsPerImage: uint32(nRows),
							},
							Data: data[row*bpr : (row+nRows)*bpr],
						})
					}
					continue
				}
			}
		}
		expanded = append(expanded, op)
	}

	if len(expanded) == 0 {
		return []driver.GPUFrame{f}
	}

	var out []driver.GPUFrame
	var cur []driver.GPUResourceOp
	curBytes := 0
	for _, op := range expanded {
		n := opPayloadSize(op)
		if len(cur) > 0 && curBytes+n > maxGPUFrameBudget {
			out = append(out, driver.GPUFrame{
				SurfaceID:  f.SurfaceID,
				ViewID:     f.ViewID,
				Generation: f.Generation,
				Ops:        cur,
			})
			cur = nil
			curBytes = 0
		}
		cur = append(cur, op)
		curBytes += n
	}
	final := f
	final.Ops = cur
	out = append(out, final)
	return out
}

func opPayloadSize(op driver.GPUResourceOp) int {
	n := 64
	switch op.Kind {
	case driver.GPUOpCreateBuffer:
		if op.Buffer != nil {
			n += len(op.Buffer.Data)
		}
	case driver.GPUOpWriteBuffer, driver.GPUOpWriteTexture:
		n += len(op.Data)
	case driver.GPUOpCreateTextureFromSource:
		if op.TextureSource != nil {
			n += len(op.TextureSource.Source.Data) + len(op.TextureSource.Source.URI)
		}
	}
	return n
}

// errGPUSubresource refuses a bind group whose mip level or array layer the runtime would not read.
var errGPUSubresource = errors.New("android gpu: this Android runtime binds only mip level 0 and array layer 0 of a storage texture")

// gpuEncodeErrorCode classifies an error of encodeGPUFrame.
func gpuEncodeErrorCode(err error) driver.GPUErrorCode {
	if errors.Is(err, errGPUSubresource) {
		return driver.GPUErrorUnsupported
	}
	return driver.GPUErrorShaderCompile
}

// encodeGPUFrame writes one driver.GPUFrame in the binary format GpuView.java executes on the shared GL thread, with the bind group entries a runtime that negotiated features reads. Pipelines are compiled to GLSL ES 3.00 here. A nonzero done follows the flags, whose second bit marks it, for a runtime that negotiated featGPUFrameDone: the runtime answers it in msgGPUFrameDone once the GPU has finished the frame or the frame was dropped.
func encodeGPUFrame(w *writer, f driver.GPUFrame, done, features uint64) error {
	w.u32(f.SurfaceID)
	w.u32(uint32(f.ViewID))
	w.u32(f.Generation)
	w.flags(f.Present, done != 0)
	if done != 0 {
		w.u64(done)
	}

	// 1. Resource ops.
	w.u32(uint32(len(f.Ops)))
	for i := range f.Ops {
		if err := writeGPUResourceOp(w, &f.Ops[i], features); err != nil {
			return err
		}
	}

	// 2. Copy ops.
	w.u32(uint32(len(f.Copies)))
	for i := range f.Copies {
		writeGPUCopyOp(w, &f.Copies[i])
	}

	// 3. Render passes.
	w.u32(uint32(len(f.Passes)))
	for i := range f.Passes {
		writeGPUPass(w, &f.Passes[i])
	}
	return nil
}

func writeGPUResourceOp(w *writer, op *driver.GPUResourceOp, features uint64) error {
	w.byte(byte(op.Kind))
	w.u64(uint64(op.ID))
	switch op.Kind {
	case driver.GPUOpCreateBuffer:
		var b driver.GPUBufferDesc
		if op.Buffer != nil {
			b = *op.Buffer
		}
		w.u64(b.Size)
		w.u32(uint32(b.Usage))
		w.u32(uint32(len(b.Data)))
		w.buf = append(w.buf, b.Data...)
	case driver.GPUOpWriteBuffer:
		w.u64(op.Offset)
		w.u32(uint32(len(op.Data)))
		w.buf = append(w.buf, op.Data...)
	case driver.GPUOpDestroyBuffer:
	case driver.GPUOpCreateTexture:
		var t driver.GPUTextureDesc
		if op.Texture != nil {
			t = *op.Texture
		}
		depthOrLayers := max(t.Layers, 1)
		if t.Dimension == driver.GPUDim3D {
			depthOrLayers = max(t.Depth, 1)
		}
		w.byte(byte(t.Dimension))
		w.u32(t.Width)
		w.u32(t.Height)
		w.u32(depthOrLayers)
		w.u32(max(t.MipLevels, 1))
		w.u32(uint32(max(t.SampleCount, 1)))
		w.byte(byte(t.Format))
		w.u32(uint32(t.Usage))
	case driver.GPUOpWriteTexture:
		zOrLayer := op.TextureDst.ArrayLayer
		if op.TextureDst.OriginZ > 0 && zOrLayer == 0 {
			zOrLayer = op.TextureDst.OriginZ
		}
		w.u32(op.TextureDst.MipLevel)
		w.u32(zOrLayer)
		w.u32(op.TextureDst.OriginX)
		w.u32(op.TextureDst.OriginY)
		// The bytes before the offset stay here: OpenGL's Java calls on Android 9 end the app when a buffer starts past its array's first byte (#7054).
		data := op.Data[min(op.DataLayout.Offset, uint64(len(op.Data))):]
		w.u64(0)
		w.u32(op.DataLayout.BytesPerRow)
		w.u32(op.DataLayout.RowsPerImage)
		w.u32(uint32(len(data)))
		w.buf = append(w.buf, data...)
	case driver.GPUOpDestroyTexture:
	case driver.GPUOpCreateSampler:
		var s driver.GPUSamplerDesc
		if op.Sampler != nil {
			s = *op.Sampler
		}
		w.byte(byte(s.MinFilter))
		w.byte(byte(s.MagFilter))
		w.byte(byte(s.MipmapFilter))
		w.byte(byte(s.AddressU))
		w.byte(byte(s.AddressV))
		w.byte(byte(s.AddressW))
		w.byte(byte(s.Compare))
		w.u16(s.MaxAnisotropy)
	case driver.GPUOpDestroySampler:
	case driver.GPUOpCreateBindGroupLayout:
		var entries []driver.GPUBindGroupLayoutEntry
		if op.BindGroupLayout != nil {
			entries = op.BindGroupLayout.Entries
		}
		w.u32(uint32(len(entries)))
		for _, e := range entries {
			w.u32(e.Binding)
			w.byte(byte(e.Visibility))
			w.byte(byte(e.Type))
			w.flags(e.HasDynamicOffset)
		}
	case driver.GPUOpDestroyBindGroupLayout:
	case driver.GPUOpCreateBindGroup:
		var bg driver.GPUBindGroupDesc
		if op.BindGroup != nil {
			bg = *op.BindGroup
		}
		w.u64(uint64(bg.Layout))
		w.u32(uint32(len(bg.Entries)))
		for _, e := range bg.Entries {
			w.u32(e.Binding)
			w.u64(uint64(e.Buffer))
			w.u64(e.Offset)
			w.u64(e.Size)
			w.u64(uint64(e.Texture))
			if features&featGPUBindGroupSubresource != 0 {
				w.u32(e.MipLevel)
				w.u32(e.ArrayLayer)
			} else if e.MipLevel != 0 || e.ArrayLayer != 0 {
				return fmt.Errorf("%w: binding %d asks for level %d, layer %d", errGPUSubresource, e.Binding, e.MipLevel, e.ArrayLayer)
			}
			w.u64(uint64(e.Sampler))
		}
	case driver.GPUOpDestroyBindGroup:
	case driver.GPUOpCreatePipeline:
		src, err := compileGPUPipeline(op.Pipeline)
		if err != nil {
			return err
		}
		p := op.Pipeline
		w.str(src.VertexSource)
		w.str(src.FragmentSource)
		w.u32(uint32(len(src.UniformBlocks)))
		for _, ub := range src.UniformBlocks {
			w.u32(ub.Group)
			w.u32(ub.Binding)
			w.str(ub.BlockName)
			w.u32(ub.Slot)
		}
		w.u32(uint32(len(src.SamplerPairs)))
		for _, sp := range src.SamplerPairs {
			w.str(sp.Name)
			w.u32(sp.Unit)
			w.u32(sp.TextureGroup)
			w.u32(sp.TextureBinding)
			w.u32(sp.SamplerGroup)
			w.u32(sp.SamplerBinding)
		}
		w.u32(uint32(len(p.VertexBuffers)))
		for _, vb := range p.VertexBuffers {
			w.u64(vb.Stride)
			if vb.StepRate > 1 {
				w.byte(gpuStepInstanceRate)
				w.u32(vb.StepRate)
			} else {
				w.byte(byte(vb.StepMode))
			}
			w.u32(uint32(len(vb.Attributes)))
			for _, a := range vb.Attributes {
				w.byte(byte(a.Format))
				w.u64(a.Offset)
				w.u32(a.Location)
			}
		}
		w.byte(byte(p.Primitive.Topology))
		w.byte(byte(p.Primitive.FrontFace))
		w.byte(byte(p.Primitive.CullMode))
		w.flags(p.DepthStencil != nil, p.DepthStencil != nil && p.DepthStencil.DepthWrite)
		if p.DepthStencil != nil {
			w.byte(byte(p.DepthStencil.Format))
			w.byte(byte(p.DepthStencil.DepthCompare))
			w.u32(uint32(p.DepthStencil.DepthBias))
			w.float(p.DepthStencil.DepthBiasSlopeScale)
		}
		w.u32(uint32(len(p.Targets)))
		for _, t := range p.Targets {
			w.byte(byte(t.Format))
			mask := t.WriteMask
			if mask == 0 {
				mask = driver.GPUColorWriteAll
			}
			w.byte(byte(mask))
			w.flags(t.Blend != nil)
			if t.Blend != nil {
				w.byte(byte(t.Blend.Color.SrcFactor))
				w.byte(byte(t.Blend.Color.DstFactor))
				w.byte(byte(t.Blend.Color.Operation))
				w.byte(byte(t.Blend.Alpha.SrcFactor))
				w.byte(byte(t.Blend.Alpha.DstFactor))
				w.byte(byte(t.Blend.Alpha.Operation))
			}
		}
		sampleWord := uint32(max(p.SampleCount, 1))
		if len(src.StorageBuffers) > 0 || len(src.StorageImages) > 0 {
			sampleWord |= 0x80000000
		}
		w.u32(sampleWord)
		if len(src.StorageBuffers) > 0 || len(src.StorageImages) > 0 {
			w.u32(uint32(len(src.StorageBuffers)))
			for _, sb := range src.StorageBuffers {
				w.u32(sb.Group)
				w.u32(sb.Binding)
				w.u32(sb.Slot)
			}
			w.u32(uint32(len(src.StorageImages)))
			for _, si := range src.StorageImages {
				w.u32(si.Group)
				w.u32(si.Binding)
				w.u32(si.Slot)
				w.byte(byte(si.Access))
			}
		}
	case driver.GPUOpDestroyPipeline:
	case driver.GPUOpCreateComputePipeline:
		src, err := compileGPUComputePipeline(op.ComputePipeline)
		if err != nil {
			return err
		}
		w.str(src.ComputeSource)
		w.u32(uint32(len(src.UniformBlocks)))
		for _, ub := range src.UniformBlocks {
			w.u32(ub.Group)
			w.u32(ub.Binding)
			w.str(ub.BlockName)
			w.u32(ub.Slot)
		}
		w.u32(uint32(len(src.StorageBuffers)))
		for _, sb := range src.StorageBuffers {
			w.u32(sb.Group)
			w.u32(sb.Binding)
			w.u32(sb.Slot)
		}
		w.u32(uint32(len(src.StorageImages)))
		for _, si := range src.StorageImages {
			w.u32(si.Group)
			w.u32(si.Binding)
			w.u32(si.Slot)
			w.byte(byte(si.Access))
		}
		w.u32(uint32(len(src.SamplerPairs)))
		for _, sp := range src.SamplerPairs {
			w.str(sp.Name)
			w.u32(sp.Unit)
			w.u32(sp.TextureGroup)
			w.u32(sp.TextureBinding)
			w.u32(sp.SamplerGroup)
			w.u32(sp.SamplerBinding)
			w.flags(sp.HasSampler)
		}
	case driver.GPUOpDestroyComputePipeline:
	case driver.GPUOpReadBuffer:
		w.u64(op.ReadbackID)
		w.u64(op.Offset)
		w.u64(op.ReadbackSize)
	case driver.GPUOpReadTexture:
		zOrLayer := op.ReadbackRegion.ArrayLayer
		if op.ReadbackRegion.Z > 0 && zOrLayer == 0 {
			zOrLayer = op.ReadbackRegion.Z
		}
		w.u64(op.ReadbackID)
		w.flags(op.ReadbackSurface)
		w.u32(op.ReadbackRegion.MipLevel)
		w.u32(zOrLayer)
		w.u32(op.ReadbackRegion.X)
		w.u32(op.ReadbackRegion.Y)
		w.u32(op.ReadbackRegion.Width)
		w.u32(op.ReadbackRegion.Height)
	case driver.GPUOpCreateTextureFromSource:
		var ts driver.GPUTextureSourceDesc
		if op.TextureSource != nil {
			ts = *op.TextureSource
		}
		assetPath := ""
		if len(ts.Source.Data) == 0 && driver.HasSchemePrefix(ts.Source.URI, "asset") {
			if p, err := driver.ParseAssetURI(ts.Source.URI); err == nil {
				assetPath = p
			}
		}
		w.u64(ts.RequestID)
		w.byte(byte(ts.Format))
		w.u32(uint32(ts.Usage))
		w.u32(ts.MipLevels)
		w.flags(ts.GenerateMipmaps, ts.AlphaMode == driver.GPUAlphaStraight)
		w.str(assetPath)
		w.u32(uint32(len(ts.Source.Data)))
		w.buf = append(w.buf, ts.Source.Data...)
	default:
		return fmt.Errorf("android gpu: unknown resource op %d", op.Kind)
	}
	return nil
}

func writeGPUCopyOp(w *writer, cp *driver.GPUCopyOp) {
	w.byte(byte(cp.Kind))
	w.u32(uint32(max(cp.PassIndex, 0)))
	w.u64(uint64(cp.SrcID))
	w.u64(uint64(cp.DstID))
	switch cp.Kind {
	case driver.GPUCopyBufferToBuffer:
		w.u64(cp.SrcOffset)
		w.u64(cp.DstOffset)
		w.u64(cp.Size)
	case driver.GPUCopyBufferToTexture:
		dstZ := cp.DstTex.ArrayLayer
		if cp.DstTex.OriginZ > 0 && dstZ == 0 {
			dstZ = cp.DstTex.OriginZ
		}
		w.u64(cp.SrcLayout.Offset)
		w.u32(cp.SrcLayout.BytesPerRow)
		w.u32(cp.SrcLayout.RowsPerImage)
		w.u32(cp.DstTex.MipLevel)
		w.u32(dstZ)
		w.u32(cp.DstTex.OriginX)
		w.u32(cp.DstTex.OriginY)
		w.u32(cp.Width)
		w.u32(cp.Height)
		w.u32(max(cp.Layers, 1))
	case driver.GPUCopyTextureToTexture:
		srcZ := cp.SrcTex.ArrayLayer
		if cp.SrcTex.OriginZ > 0 && srcZ == 0 {
			srcZ = cp.SrcTex.OriginZ
		}
		dstZ := cp.DstTex.ArrayLayer
		if cp.DstTex.OriginZ > 0 && dstZ == 0 {
			dstZ = cp.DstTex.OriginZ
		}
		w.u32(cp.SrcTex.MipLevel)
		w.u32(srcZ)
		w.u32(cp.SrcTex.OriginX)
		w.u32(cp.SrcTex.OriginY)
		w.u32(cp.DstTex.MipLevel)
		w.u32(dstZ)
		w.u32(cp.DstTex.OriginX)
		w.u32(cp.DstTex.OriginY)
		w.u32(cp.Width)
		w.u32(cp.Height)
		w.u32(max(cp.Layers, 1))
	}
}

func writeGPUPass(w *writer, pass *driver.GPUPass) {
	if pass.IsCompute {
		// Sentinel colorCount == 0xffffffff marks a compute pass on the wire without changing render pass encoding.
		w.u32(0xffffffff)
		w.u32(uint32(len(pass.Commands)))
		for i := range pass.Commands {
			c := &pass.Commands[i]
			w.byte(byte(c.Kind))
			switch c.Kind {
			case driver.GPUCmdSetComputePipeline:
				w.u64(uint64(c.ID))
			case driver.GPUCmdSetBindGroup:
				w.u32(c.Slot)
				w.u64(uint64(c.ID))
				w.u32(uint32(len(c.DynamicOffsets)))
				for _, off := range c.DynamicOffsets {
					w.u32(off)
				}
			case driver.GPUCmdDispatch:
				w.u32(c.U0)
				w.u32(c.U1)
				w.u32(c.U2)
			case driver.GPUCmdDispatchIndirect:
				w.u64(uint64(c.ID))
				w.u64(c.Offset)
			}
		}
		return
	}
	w.u32(uint32(len(pass.ColorAttachments)))
	for _, ca := range pass.ColorAttachments {
		w.u64(uint64(ca.Texture))
		w.u64(uint64(ca.ResolveTarget))
		w.u32(ca.MipLevel)
		w.u32(ca.ArrayLayer)
		w.byte(byte(ca.LoadOp))
		w.byte(byte(ca.StoreOp))
		w.u32(uint32(ca.ClearColor))
	}
	w.flags(pass.DepthStencil != nil)
	if ds := pass.DepthStencil; ds != nil {
		w.u64(uint64(ds.Texture))
		w.byte(byte(ds.DepthLoadOp))
		w.byte(byte(ds.DepthStoreOp))
		w.float(ds.ClearDepth)
		w.byte(byte(ds.StencilLoadOp))
		w.byte(byte(ds.StencilStoreOp))
		w.u32(ds.ClearStencil)
	}
	w.u32(uint32(len(pass.Commands)))
	for i := range pass.Commands {
		c := &pass.Commands[i]
		w.byte(byte(c.Kind))
		switch c.Kind {
		case driver.GPUCmdSetViewport:
			w.floats(c.F0, c.F1, c.F2, c.F3, c.F4, c.F5)
		case driver.GPUCmdSetScissor:
			w.u32(uint32(c.I0))
			w.u32(uint32(c.I1))
			w.u32(uint32(c.I2))
			w.u32(uint32(c.I3))
		case driver.GPUCmdSetPipeline:
			w.u64(uint64(c.ID))
		case driver.GPUCmdSetBindGroup:
			w.u32(c.Slot)
			w.u64(uint64(c.ID))
			w.u32(uint32(len(c.DynamicOffsets)))
			for _, off := range c.DynamicOffsets {
				w.u32(off)
			}
		case driver.GPUCmdSetVertexBuffer:
			w.u32(c.Slot)
			w.u64(uint64(c.ID))
			w.u64(c.Offset)
		case driver.GPUCmdSetIndexBuffer:
			w.u64(uint64(c.ID))
			w.byte(byte(c.IndexFormat))
			w.u64(c.Offset)
		case driver.GPUCmdSetStencilReference:
			w.u32(c.U0)
		case driver.GPUCmdSetBlendConstant:
			w.floats(c.F0, c.F1, c.F2, c.F3)
		case driver.GPUCmdDraw:
			w.u32(c.U0)
			w.u32(c.U1)
		case driver.GPUCmdDrawIndexed:
			w.u32(c.U0)
			w.u32(c.U1)
			w.u32(uint32(c.I0))
		case driver.GPUCmdDrawInstanced:
			w.u32(c.U0)
			w.u32(c.U1)
			w.u32(c.U2)
			w.u32(c.U3)
		case driver.GPUCmdDrawIndexedInstanced:
			w.u32(c.U0)
			w.u32(c.U1)
			w.u32(c.U2)
			w.u32(c.U3)
			w.u32(uint32(c.I0))
		case driver.GPUCmdDrawIndirect, driver.GPUCmdDrawIndexedIndirect:
			w.u64(uint64(c.ID))
			w.u64(c.Offset)
		}
	}
}

// glFormatUsages is what the view's context does with the extended formats, from the capabilities GpuView.java found. A runtime from before bit 3 maps no half-float formats of one or two channels.
func glFormatUsages(caps byte) map[driver.GPUTextureFormat]driver.GPUFormatUsage {
	usages := glgpu.FormatUsages(map[string]bool{
		"GL_OES_texture_float_linear": caps&1 != 0,
		"GL_EXT_color_buffer_float":   caps&2 != 0,
		"GL_EXT_float_blend":          caps&4 != 0,
		"GL_EXT_texture_norm16":       caps&16 != 0,
	}, 3, 0, true)
	if caps&8 == 0 {
		delete(usages, driver.GPUFormatR16Float)
		delete(usages, driver.GPUFormatRG16Float)
	}
	return usages
}

// readCompressedFormats sets the BC formats f supports from feats2, and leaves out the one- and two-channel formats the device or the runtime lacks: bit 0 is S3TC and BPTC, bit 3 RGTC (BC4 and BC5), and bit 4 a runtime that maps EAC R11 and RG11, which every device with ETC2 has.
func readCompressedFormats(f *driver.GPUFeatures, feats2 byte) {
	bc, rgtc, eac11 := feats2&1 != 0, feats2&8 != 0, feats2&16 != 0
	f.TextureCompressionBC = bc || rgtc
	if bc == rgtc && (eac11 || !f.TextureCompressionETC2) {
		return // the flags say it all
	}
	for _, format := range f.SupportedCompressedFormats() {
		has := true
		switch format {
		case driver.GPUFormatBC4RUnorm, driver.GPUFormatBC5RGUnorm:
			has = rgtc
		case driver.GPUFormatEACR11Unorm, driver.GPUFormatEACRG11Unorm:
			has = eac11
		default:
			// SupportedCompressedFormats lists by flag, so what is left of BC here needs S3TC and BPTC.
			has = bc || !(driver.GPUFeatures{TextureCompressionBC: true}).SupportsCompressedFormat(format)
		}
		if has {
			f.CompressedFormats = append(f.CompressedFormats, format)
		}
	}
	f.TextureCompressionBC = bc
}

// readGPUEvent decodes a msgGPUEvent sent by GpuView.java, in a runtime that negotiated features, into a surface ID and a driver.Event carrying *driver.GPUEvent.
func readGPUEvent(r *reader, features uint64) (uint32, driver.Event) {
	surfID := r.u32()
	viewID := driver.NodeID(r.u32())
	ge := driver.GPUEvent{
		Kind:       driver.GPUEventKind(r.byte()),
		Generation: r.u32(),
	}
	switch ge.Kind {
	case driver.GPUEventDeviceReady:
		// GpuView.java renders with OpenGL ES.
		ge.Adapter.API = driver.GPUAPIOpenGLES
		ge.Width = int(r.u32())
		ge.Height = int(r.u32())
		ge.SurfaceFormat = driver.GPUTextureFormat(r.byte())
		ge.Limits = driver.GPULimits{
			MaxTextureDimension2D:     r.u32(),
			MaxBufferSize:             r.u64(),
			MaxUniformBufferSize:      r.u64(),
			MaxBindGroups:             r.u32(),
			MaxVertexBuffers:          r.u32(),
			MaxVertexAttributes:       r.u32(),
			MinUniformBufferAlignment: r.u32(),
		}
		feats := r.byte()
		ge.Features = driver.GPUFeatures{
			StorageBuffers:         feats&1 != 0,
			Compute:                feats&2 != 0,
			MSAA4x:                 feats&4 != 0,
			Depth32Float:           feats&8 != 0,
			Anisotropy:             feats&16 != 0,
			Texture3D:              feats&32 != 0,
			TextureCompressionETC2: feats&64 != 0,
			TextureCompressionASTC: feats&128 != 0,
		}
		if len(r.buf) >= 4 {
			ge.Limits.MaxTextureDimension3D = r.u32()
		} else if ge.Features.Texture3D {
			ge.Limits.MaxTextureDimension3D = 256
		}
		if len(r.buf) > 0 {
			ge.Adapter.Vendor = r.str()
			ge.Adapter.Description = r.str()
			ge.Adapter.Software = driver.IsSoftwareGPU(ge.Adapter.Description)
		}
		if len(r.buf) >= 1 {
			feats2 := r.byte()
			readCompressedFormats(&ge.Features, feats2)
			ge.Features.StorageTextures = feats2&2 != 0
			// The negotiated feature answers for the batch and feats2 for the device's OpenGL driver (GpuView.bindsImageLevels).
			ge.Features.StorageSubresources = feats2&4 != 0 && features&featGPUBindGroupSubresource != 0
		}
		if len(r.buf) >= 28 {
			ge.Limits.MaxStorageBufferBindingSize = r.u64()
			if ge.Limits.MaxStorageBufferBindingSize > ge.Limits.MaxBufferSize {
				ge.Limits.MaxBufferSize = ge.Limits.MaxStorageBufferBindingSize
			}
			ge.Limits.MaxComputeWorkgroupSizeX = r.u32()
			ge.Limits.MaxComputeWorkgroupSizeY = r.u32()
			ge.Limits.MaxComputeWorkgroupSizeZ = r.u32()
			ge.Limits.MaxComputeInvocationsPerGroup = r.u32()
			ge.Limits.MaxComputeWorkgroupsPerDim = r.u32()
		}
		if len(r.buf) >= 4 {
			ge.Limits.MaxColorAttachments = r.u32()
		}
		if len(r.buf) >= 1 {
			ge.Features.FormatUsages = glFormatUsages(r.byte())
		}
		if len(r.buf) >= 1 {
			ge.Features.InstanceStepRate = r.byte()&1 != 0
		}
		// A runtime that does not say how many samples its surface has draws one, whatever the view asks for (#5285).
		ge.SurfaceSamples = 1
		if len(r.buf) >= 1 {
			ge.SurfaceSamples = int(r.byte())
		}
	case driver.GPUEventResize:
		ge.Width = int(r.u32())
		ge.Height = int(r.u32())
	case driver.GPUEventDeviceLost:
		ge.LostReason = driver.GPUDeviceLostReason(r.byte())
		ge.Message = r.str()
	case driver.GPUEventError:
		ge.ErrorCode = driver.GPUErrorCode(r.byte())
		ge.Message = r.str()
	case driver.GPUEventReadback:
		ge.ReadbackID = r.u64()
		ge.Message = r.str()
		pix := r.bytes()
		if len(pix) > 0 {
			ge.Pixels = bytes.Clone(pix)
		}
		if len(r.buf) >= 1 {
			if format := driver.GPUTextureFormat(r.byte()); format.IsFloat() || format.IsUnorm16() {
				ge.Pixels = driver.PackGPUReadback(format, pix)
			}
		}
	case driver.GPUEventTextureSource:
		ge.RequestID = r.u64()
		ge.TextureID = driver.GPUID(r.u64())
		ge.Width = int(r.u32())
		ge.Height = int(r.u32())
		ge.MipLevels = r.u32()
		ge.ErrorCode = driver.GPUErrorCode(r.byte())
		ge.ImageError = r.str()
		ge.Message = r.str()
	}
	return surfID, driver.Event{
		Kind: driver.EventGPU,
		ID:   viewID,
		Data: &ge,
	}
}
