package gputest

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// CheckCopies holds r's device to filling every layer, cube face and slice a copy asks for, from a buffer with room between its rows and images and between textures of each two shapes, into a smaller level and a later layer, and to leaving the rest alone (#6699). Depth textures and, where the device has them, block-compressed and multisampled ones are copied too.
func CheckCopies(t *testing.T, r Renderer) {
	shapes := []copyShape{
		{"2D array", gpu.TextureDesc{Dimension: gpu.Dim2DArray, Layers: 5}},
		{"cube", gpu.TextureDesc{Dimension: gpu.DimCube, Layers: 6}},
	}
	if r.Device().SupportsTexture3D() {
		shapes = append(shapes, copyShape{"3D", gpu.TextureDesc{Dimension: gpu.Dim3D, Depth: 10}})
	}
	for _, format := range []gpu.TextureFormat{gpu.FormatRGBA8Unorm, gpu.FormatBGRA8Unorm} {
		if !r.Device().SupportsFormatUsage(format, gpu.FormatUsageSampled) {
			continue
		}
		for _, dst := range shapes {
			t.Run(fmt.Sprintf("%s/buffer to %s", format, dst.name), func(t *testing.T) { copyFromBuffer(t, r, format, dst) })
			for _, src := range shapes {
				t.Run(fmt.Sprintf("%s/%s to %s", format, src.name, dst.name), func(t *testing.T) { copyFromTexture(t, r, format, src, dst) })
			}
		}
	}
	if r.Device().SupportsRenderPasses() {
		t.Run("depth", func(t *testing.T) { copyDepth(t, r, gpu.TextureDesc{}) })
		t.Run("depth array", func(t *testing.T) { copyDepth(t, r, gpu.TextureDesc{Dimension: gpu.Dim2DArray, Layers: 2}) })
	}
	// Last, as a device that cannot copy between compressed or multisampled textures leaves its error behind.
	u := &unsupportedCopies{Renderer: r}
	t.Run("compressed", func(t *testing.T) { copyCompressed(t, u) })
	if r.Device().SupportsRenderPasses() && r.Device().Capabilities().Features.MSAA4x {
		t.Run("multisampled", func(t *testing.T) { copyMultisampled(t, u) })
	}
}

// unsupportedCopies is a renderer whose LastError leaves out the ErrUnsupported errors that refused has seen.
type unsupportedCopies struct {
	Renderer
	seen string
}

func (u *unsupportedCopies) LastError() error {
	if err := u.Renderer.LastError(); err != nil && err.Error() != u.seen {
		return err
	}
	return nil
}

// refused reports whether the device has just answered a copy of what textures with ErrUnsupported, the only other thing it may do than to copy them.
func (u *unsupportedCopies) refused(t *testing.T, what string) bool {
	u.WaitIdle()
	err := u.LastError()
	if err == nil {
		return false
	}
	said := strings.TrimPrefix(err.Error(), u.seen)
	if !errors.Is(err, gpu.ErrUnsupported) || !strings.Contains(said, what) {
		t.Fatal(err)
	}
	u.seen = err.Error()
	t.Logf("%s copies no %s textures: %s", u.Device().Adapter().API, what, strings.TrimSpace(said))
	return true
}

// copyMultisampled holds a copy between multisampled textures to keeping every sample: the copy resolves to what the texture copied does. Where that works, it holds depth textures to the same.
func copyMultisampled(t *testing.T, u *unsupportedCopies) {
	s := newAttachmentScene(t, u)
	var msaa, out [2]*gpu.Texture
	for i := range msaa {
		var err error
		msaa[i], err = s.dev.CreateTexture(nil, gpu.TextureDesc{
			Width: attachmentSize, Height: attachmentSize, SampleCount: 4, Format: gpu.FormatRGBA8Unorm,
			Usage: gpu.TextureRenderAttachment | gpu.TextureCopySrc | gpu.TextureCopyDst,
		})
		s.check(err)
		out[i] = s.texture(gpu.TextureDesc{Width: attachmentSize, Height: attachmentSize}, gpu.FormatRGBA8Unorm)
	}
	// Half of corner, whose slanted edge covers some of its pixels' samples.
	s.pass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: msaa[0], ClearColor: core.RGB(0xffffff)}}}, s.pipeline("corner", "paint", 4, nil))
	s.pass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: msaa[1]}}}, nil)
	s.enc.CopyTextureToTexture(gpu.TextureCopy{Texture: msaa[0]}, gpu.TextureCopy{Texture: msaa[1]}, attachmentSize, attachmentSize, 1)
	for i := range msaa {
		s.enc.ResolveTexture(gpu.TextureCopy{Texture: msaa[i]}, gpu.TextureCopy{Texture: out[i]})
	}
	s.dev.Submit(s.enc.Finish())
	if u.refused(t, "multisampled") {
		return
	}
	s.enc = s.dev.BeginEncoder()
	want := s.readAll(out[0], gpu.TextureDesc{})[0]
	s.enc = s.dev.BeginEncoder()
	compare(t, s.readAll(out[1], gpu.TextureDesc{})[0], want)
	// paint's blue is 0 in the corner, so between that and the white around it only an edge resolved from both lies.
	if edge := want.pixels[(3*attachmentSize)*4+2]; edge == 0 || edge == 255 {
		t.Errorf("the edge's blue is %d, so no pixel mixes samples", edge)
	}
	copyDepth(t, u, gpu.TextureDesc{SampleCount: 4})
}

// copyDepth holds a depth buffer of shape copied from another over what a pass cleared, and its stencil, to what the software device draws with it.
func copyDepth(t *testing.T, r Renderer, shape gpu.TextureDesc) {
	sr := gpu.NewSoftwareRenderer(Width, Height, gpu.FormatUndefined)
	defer sr.Close()
	for _, format := range []gpu.TextureFormat{gpu.FormatDepth32Float, gpu.FormatDepth24PlusStencil8} {
		t.Run(format.String(), func(t *testing.T) {
			stencil := format == gpu.FormatDepth24PlusStencil8 && r.Device().Capabilities().Features.StencilTest
			got, want := drawnWithCopiedDepth(t, r, format, shape, stencil), drawnWithCopiedDepth(t, sr, format, shape, stencil)
			for i := range want {
				compare(t, got[i], want[i])
			}
		})
	}
}

// drawnWithCopiedDepth draws where a copied depth buffer lets it, then, if asked, where its stencil does.
func drawnWithCopiedDepth(t *testing.T, r Renderer, format gpu.TextureFormat, desc gpu.TextureDesc, stencil bool) []picture {
	s := newAttachmentScene(t, r)
	samples := max(desc.SampleCount, 1)
	desc.Width, desc.Height, desc.Format = attachmentSize, attachmentSize, format
	desc.Usage = gpu.TextureRenderAttachment | gpu.TextureCopySrc | gpu.TextureCopyDst
	var depth [2]*gpu.Texture
	for i := range depth {
		var err error
		depth[i], err = s.dev.CreateTexture(nil, desc)
		s.check(err)
	}
	write := gpu.DepthStencilState{Format: format, DepthWrite: true, DepthCompare: gpu.CompareAlways}
	tests := []gpu.DepthStencilState{{Format: format, DepthCompare: gpu.CompareGreater}}
	if stencil {
		write.StencilFront.PassOp, write.StencilBack.PassOp = gpu.StencilReplace, gpu.StencilReplace
		equal := gpu.StencilFaceState{Compare: gpu.CompareEqual}
		tests = append(tests, gpu.DepthStencilState{Format: format, DepthCompare: gpu.CompareAlways, StencilFront: equal, StencilBack: equal})
	}
	pass := func(desc gpu.RenderPassDesc, p *gpu.Pipeline, vertices uint32) {
		pass := s.enc.BeginRenderPass(desc)
		pass.SetPipeline(p)
		pass.SetStencilReference(1)
		pass.Draw(vertices, 0)
		pass.End()
	}
	pass(gpu.RenderPassDesc{DepthStencil: &gpu.DepthStencilAttachment{Texture: depth[0]}}, s.pipeline("corner", "", samples, &write), 6)
	s.pass(gpu.RenderPassDesc{DepthStencil: &gpu.DepthStencilAttachment{Texture: depth[1]}}, nil)
	s.enc.CopyTextureToTexture(gpu.TextureCopy{Texture: depth[0]}, gpu.TextureCopy{Texture: depth[1]}, attachmentSize, attachmentSize, max(desc.Layers, 1))
	var pictures []picture
	for i := range tests {
		out := s.texture(gpu.TextureDesc{Width: attachmentSize, Height: attachmentSize}, gpu.FormatRGBA8Unorm)
		color := gpu.ColorAttachment{Texture: out, ClearColor: core.RGB(0x405060)}
		if samples > 1 {
			msaa, err := s.dev.CreateTexture(nil, gpu.TextureDesc{
				Width: attachmentSize, Height: attachmentSize, SampleCount: samples, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureRenderAttachment,
			})
			s.check(err)
			color.Texture, color.ResolveTarget = msaa, out
		}
		pass(gpu.RenderPassDesc{
			ColorAttachments: []gpu.ColorAttachment{color},
			DepthStencil:     &gpu.DepthStencilAttachment{Texture: depth[1], DepthLoadOp: gpu.LoadLoad, StencilLoadOp: gpu.LoadLoad},
		}, s.pipeline("full", "paint", samples, &tests[i]), 3)
		pictures = append(pictures, s.readAll(out, gpu.TextureDesc{})...)
		s.enc = s.dev.BeginEncoder()
	}
	return pictures
}

type copyShape struct {
	name string
	desc gpu.TextureDesc
}

// at is image i of tex, a layer, face or slice, from x, y on.
func (s copyShape) at(tex *gpu.Texture, mip, i, x, y uint32) gpu.TextureCopy {
	c := gpu.TextureCopy{Texture: tex, MipLevel: mip, OriginX: x, OriginY: y}
	if s.desc.Dimension == gpu.Dim3D {
		c.OriginZ = i
	} else {
		c.ArrayLayer = i
	}
	return c
}

func (s copyShape) images(mip uint32) uint32 {
	if s.desc.Dimension == gpu.Dim3D {
		return max(s.desc.Depth>>mip, 1)
	}
	return s.desc.Layers
}

// copySize is the width and height of the first of the two levels of the textures CheckCopies copies.
const copySize = 16

// copyLevel holds what the second level of a texture, copySize/2 pixels square, has to hold.
type copyLevel struct {
	channelCheck
	shape copyShape
	tex   *gpu.Texture
	want  []*image.RGBA
}

// newCopyLevel makes a texture whose images all differ, by seed too.
func newCopyLevel(t *testing.T, r Renderer, format gpu.TextureFormat, shape copyShape, seed int) *copyLevel {
	t.Helper()
	desc := shape.desc
	desc.Width, desc.Height, desc.MipLevels, desc.Format = copySize, copySize, 2, format
	desc.Usage = gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst
	if r.Device().SupportsRenderPasses() {
		desc.Usage |= gpu.TextureRenderAttachment
	}
	l := &copyLevel{t: t, r: r, dev: r.Device(), desc: desc, shape: shape}
	l.tex = l.texture(desc)
	for i := range shape.images(1) {
		img := channelPixels(copySize/2, copySize/2, seed+int(i)*7)
		l.want = append(l.want, img)
		at := shape.at(l.tex, 1, i, 0, 0)
		l.dev.WriteTextureRegion(gpu.TextureWrite{Texture: l.tex, MipLevel: 1, ArrayLayer: at.ArrayLayer, OriginZ: at.OriginZ, Depth: 1},
			l.stored(img, copySize*2), gpu.DataLayout{BytesPerRow: copySize * 2, RowsPerImage: copySize / 2})
	}
	return l
}

// read holds every image of the level to what is wanted.
func (l *copyLevel) read(what string) {
	l.t.Helper()
	for i, want := range l.want {
		at := l.shape.at(l.tex, 1, uint32(i), 0, 0)
		l.channelCheck.read(fmt.Sprintf("%s: image %d", what, i), l.tex, subresource{mip: 1, layer: at.ArrayLayer, z: at.OriginZ}, 0, 0, copySize/2, copySize/2, want)
		if l.t.Failed() {
			return
		}
	}
}

func copyFromBuffer(t *testing.T, r Renderer, format gpu.TextureFormat, shape copyShape) {
	l := newCopyLevel(t, r, format, shape, 0)
	const (
		w, h          = 5, 3
		offset, pitch = 512, 2 * rowPitch
		rows          = h + 2
	)
	images := shape.images(1)
	for _, c := range []struct {
		name            string
		first, n, x, y  uint32
		rowsPerImage, k int
	}{
		{"every image", 0, images, 0, 0, rows, 60},
		{"later images", 2, images - 2, 2, 4, rows, 120},
		{"rows without a gap", 1, 2, 3, 1, 0, 180},
	} {
		stride := pitch * max(c.rowsPerImage, h)
		// The buffer ends with the last pixel copied, as WebGPU, Vulkan and OpenGL allow.
		data := bytes.Repeat([]byte{0xee}, offset+stride*int(c.n-1)+pitch*(h-1)+w*4)
		for i := range c.n {
			img := channelPixels(w, h, c.k+int(i)*7)
			copy(data[offset+stride*int(i):], l.stored(img, pitch))
			put(l.want[c.first+i], img, int(c.x), int(c.y))
		}
		buf, err := l.dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageCopySrc | gpu.UsageCopyDst, Data: data})
		l.check("CreateBuffer", err)
		defer buf.Close()
		enc := l.dev.BeginEncoder()
		enc.CopyBufferToTexture(gpu.BufferCopy{Buffer: buf, Layout: gpu.DataLayout{Offset: offset, BytesPerRow: pitch, RowsPerImage: uint32(c.rowsPerImage)}},
			shape.at(l.tex, 1, c.first, c.x, c.y), w, h, c.n)
		l.dev.Submit(enc.Finish())
		l.read(c.name)
	}
}

func copyFromTexture(t *testing.T, r Renderer, format gpu.TextureFormat, from, to copyShape) {
	src, dst := newCopyLevel(t, r, format, from, 100), newCopyLevel(t, r, format, to, 0)
	const w, h, n = 5, 3, 3
	enc := src.dev.BeginEncoder()
	enc.CopyTextureToTexture(from.at(src.tex, 1, 1, 1, 2), to.at(dst.tex, 1, 2, 3, 4), w, h, n)
	src.dev.Submit(enc.Finish())
	for i := range n {
		part := src.want[1+i].SubImage(image.Rect(1, 2, 1+w, 2+h)).(*image.RGBA)
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			copy(img.Pix[y*img.Stride:(y+1)*img.Stride], part.Pix[y*part.Stride:])
		}
		put(dst.want[2+i], img, 3, 4)
	}
	dst.read("copied")
	src.read("the source")
}

// layersWGSL shows the layers of an array's level beside each other.
const layersWGSL = `
@group(0) @binding(0) var src: texture_2d_array<f32>;
%s
fn shown(at: vec2<i32>) -> vec4<f32> {
	return textureLoad(src, vec2<i32>(at.x %% %d, at.y), at.x / %[2]d, %d);
}
%s`

const layersRender = `
@vertex fn full(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	return vec4<f32>(f32((i << 1u) & 2u) * 2.0 - 1.0, 1.0 - f32(i & 2u) * 2.0, 0.5, 1.0);
}
@fragment fn show(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> { return shown(vec2<i32>(pos.xy)); }
`

const layersCompute = `
@compute @workgroup_size(1) fn show(@builtin(global_invocation_id) id: vec3<u32>) { textureStore(dst, vec2<i32>(id.xy), shown(vec2<i32>(id.xy))); }
`

// showLayers reads what a shader sees of tex, an array of n layers, in its level mip of w by h pixels, as compressed textures are not read back.
func (c channelCheck) showLayers(tex *gpu.Texture, mip, w, h, n uint32) []byte {
	c.t.Helper()
	desc := gpu.TextureDesc{Width: w * n, Height: h, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureCopySrc}
	enc := c.dev.BeginEncoder()
	var out *gpu.Texture
	if c.dev.SupportsRenderPasses() {
		desc.Usage |= gpu.TextureRenderAttachment
		out = c.texture(desc)
		mod, err := gpu.CompileWGSL(fmt.Sprintf(layersWGSL, "", w, mip, layersRender))
		c.check("CompileWGSL", err)
		layout, err := c.dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingTexture}})
		c.check("CreateBindGroupLayout", err)
		pipe, err := c.dev.CreatePipeline(nil, gpu.PipelineDesc{
			Vertex: gpu.ShaderStage{Module: mod, EntryPoint: "full"}, Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "show"},
			Layouts: []*gpu.BindGroupLayout{layout}, Targets: []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}},
		})
		c.check("CreatePipeline", err)
		group, err := c.dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}})
		c.check("CreateBindGroup", err)
		pass := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{Texture: out, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}}})
		pass.SetPipeline(pipe)
		pass.SetBindGroup(0, group)
		pass.Draw(3, 0)
		pass.End()
	} else {
		desc.Usage |= gpu.TextureStorageBinding
		out = c.texture(desc)
		mod, err := gpu.CompileWGSL(fmt.Sprintf(layersWGSL, "@group(0) @binding(1) var dst: texture_storage_2d<rgba8unorm, write>;", w, mip, layersCompute))
		c.check("CompileWGSL", err)
		layout, err := c.dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTexture}, {Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture},
		})
		c.check("CreateBindGroupLayout", err)
		pipe, err := c.dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{Compute: gpu.ShaderStage{Module: mod, EntryPoint: "show"}, Layouts: []*gpu.BindGroupLayout{layout}})
		c.check("CreateComputePipeline", err)
		group, err := c.dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Texture: out}})
		c.check("CreateBindGroup", err)
		pass := enc.BeginComputePass()
		pass.SetPipeline(pipe)
		pass.SetBindGroup(0, group)
		c.check("Dispatch", pass.Dispatch(w*n, h, 1))
		pass.End()
	}
	c.dev.Submit(enc.Finish())
	var got []byte
	var err error
	c.dev.ReadTexture(out, gpu.TextureRegion{Width: w * n, Height: h}, func(rgba []byte, e error) { got, err = append([]byte(nil), rgba...), e })
	c.r.WaitIdle()
	c.check("ReadTexture", err)
	return got
}

// compressedBlocks is a w by h block image, 8 bytes a block, that differs by seed. Any bytes are a BC1 or ETC2 RGB block.
func compressedBlocks(w, h, seed int) []byte {
	out := make([]byte, w*h*8)
	for i := range out {
		out[i] = byte(seed*37 + i*29 + i/8*53)
	}
	return out
}

// copyCompressed holds copies of blocks to what single-layer writes of the same blocks show.
func copyCompressed(t *testing.T, r *unsupportedCopies) {
	c := channelCheck{t: t, r: r, dev: r.Device()}
	for _, f := range []gpu.TextureFormat{gpu.FormatBC1RGBAUnorm, gpu.FormatETC2RGB8Unorm} {
		if c.dev.SupportsCompressedFormat(f) {
			c.desc.Format = f
			break
		}
	}
	if c.desc.Format == gpu.FormatUndefined {
		t.Skip("the device has neither BC1 nor ETC2 textures")
	}
	array := func(dim gpu.TextureDimension, size, mips, layers uint32) *gpu.Texture {
		return c.texture(gpu.TextureDesc{
			Dimension: dim, Width: size, Height: size, Layers: layers, MipLevels: mips, Format: c.desc.Format,
			Usage: gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
		})
	}
	write := func(tex *gpu.Texture, mip, layer, x, y uint32, w, h, seed int) {
		c.dev.WriteTextureRegion(gpu.TextureWrite{Texture: tex, MipLevel: mip, ArrayLayer: layer, OriginX: x, OriginY: y, Width: uint32(w * 4), Height: uint32(h * 4)},
			compressedBlocks(w, h, seed), gpu.DataLayout{BytesPerRow: uint32(w * 8), RowsPerImage: uint32(h)})
	}
	same := func(what string, got, want *gpu.Texture, mip, size, layers uint32) {
		t.Helper()
		g, w := c.showLayers(got, mip, size, size, layers), c.showLayers(want, mip, size, size, layers)
		if !bytes.Equal(g, w) {
			for i := range g {
				if g[i] != w[i] {
					x := i / 4 % int(size*layers)
					t.Errorf("%s: layer %d pixel (%d, %d) = %v, want %v", what, x/int(size), x%int(size), i/4/int(size*layers), g[i/4*4:i/4*4+4], w[i/4*4:i/4*4+4])
					return
				}
			}
		}
	}
	buffer := func(data []byte) *gpu.Buffer {
		buf, err := c.dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageCopySrc | gpu.UsageCopyDst, Data: data})
		c.check("CreateBuffer", err)
		t.Cleanup(func() { _ = buf.Close() })
		return buf
	}

	// One block wide and two high, into the right half of a level of two by two blocks, from images three rows of blocks apart.
	fromBuffer := func(tex *gpu.Texture, first, n uint32) {
		const offset, stride = 512, 3 * rowPitch
		data := bytes.Repeat([]byte{0xee}, offset+stride*int(n-1)+rowPitch+8)
		for i := range int(n) {
			blocks := compressedBlocks(1, 2, 50+i)
			copy(data[offset+stride*i:], blocks[:8])
			copy(data[offset+stride*i+rowPitch:], blocks[8:])
		}
		enc := c.dev.BeginEncoder()
		enc.CopyBufferToTexture(gpu.BufferCopy{Buffer: buffer(data), Layout: gpu.DataLayout{Offset: offset, BytesPerRow: rowPitch, RowsPerImage: 3}},
			gpu.TextureCopy{Texture: tex, MipLevel: 1, ArrayLayer: first, OriginX: 4}, 4, 8, n)
		c.dev.Submit(enc.Finish())
	}
	filled := func(dim gpu.TextureDimension, layers uint32, seed int) *gpu.Texture {
		tex := array(dim, copySize, 2, layers)
		for i := range layers {
			write(tex, 1, i, 0, 0, 2, 2, seed+int(i))
		}
		return tex
	}
	got, want := filled(gpu.Dim2DArray, 4, 0), filled(gpu.Dim2DArray, 4, 0)
	fromBuffer(got, 1, 3)
	for i := range uint32(3) {
		write(want, 1, 1+i, 4, 0, 1, 2, 50+int(i))
	}
	same("copied from a buffer", got, want, 1, copySize/2, 4)

	// Rows and images without a gap, which BytesPerRow and RowsPerImage of 0 mean.
	got, want = array(gpu.Dim2DArray, 128, 1, 2), array(gpu.Dim2DArray, 128, 1, 2)
	write(want, 0, 0, 0, 0, 32, 32, 1)
	write(want, 0, 1, 0, 0, 32, 32, 2)
	enc := c.dev.BeginEncoder()
	enc.CopyBufferToTexture(gpu.BufferCopy{Buffer: buffer(append(compressedBlocks(32, 32, 1), compressedBlocks(32, 32, 2)...))}, gpu.TextureCopy{Texture: got}, 128, 128, 2)
	c.dev.Submit(enc.Finish())
	same("copied from a tight buffer", got, want, 0, 128, 2)

	cube := filled(gpu.DimCube, 6, 20)
	fromBuffer(cube, 0, 6)
	c.check("copy into a compressed cube", nil)
	got, want = filled(gpu.Dim2DArray, 6, 0), filled(gpu.Dim2DArray, 6, 0)
	enc = c.dev.BeginEncoder()
	enc.CopyTextureToTexture(gpu.TextureCopy{Texture: cube, MipLevel: 1, ArrayLayer: 1, OriginX: 4}, gpu.TextureCopy{Texture: got, MipLevel: 1, ArrayLayer: 1}, 4, 8, 5)
	c.dev.Submit(enc.Finish())
	if r.refused(t, "compressed") {
		return
	}
	for i := range uint32(5) {
		write(want, 1, 1+i, 0, 0, 1, 2, 51+int(i))
	}
	same("copied from a cube", got, want, 1, copySize/2, 6)
}
