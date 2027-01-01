//go:build darwin

package apple

import (
	"encoding/binary"
	"errors"
	"image"
	"math"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasshade"
)

// forceAppleCompressedCPUFallback forces compressed images through the one-time
// CPU RGBA fallback path even on Metal GPUs that support the format natively.
// Used by unit tests to verify both native GPU and CPU fallback paths on Apple Silicon.
var forceAppleCompressedCPUFallback bool

// uploadCompressedMetal uploads c directly into a private block-compressed MTLTexture
// without expanding its blocks to RGBA. Returns 0 when Metal is unavailable or the
// device does not natively support c.Format.
func uploadCompressedMetal(c *driver.CompressedImage) objc.ID {
	if c == nil || forceAppleCompressedCPUFallback || !c.Format.Valid() || c.Width == 0 || c.Height == 0 || c.LevelCount() == 0 {
		return 0
	}
	gpuFmt := driver.CompressedGPUFormat(c.Format)
	if !appleSupportsCompressedFormat(gpuFmt) {
		return 0
	}
	mtlFmt := gpuPixelFormat(gpuFmt)
	if mtlFmt == 0 {
		return 0
	}
	dev, queue, _ := retainMetalDeviceAndQueue()
	if dev == 0 || queue == 0 {
		if queue != 0 {
			queue.Send(selRelease)
		}
		if dev != 0 {
			dev.Send(selRelease)
		}
		return 0
	}
	defer dev.Send(selRelease)
	defer queue.Send(selRelease)
	var tex objc.ID
	withPool(func() {
		nLevels := c.LevelCount()
		desc := objc.ID(Class("MTLTextureDescriptor")).Send(selNew)
		defer desc.Send(selRelease)
		desc.Send(sel("setTextureType:"), uint(mtlTextureType2D))
		desc.Send(sel("setPixelFormat:"), mtlFmt)
		desc.Send(sel("setWidth:"), uint(c.Width))
		desc.Send(sel("setHeight:"), uint(c.Height))
		desc.Send(sel("setMipmapLevelCount:"), uint(nLevels))
		desc.Send(sel("setUsage:"), uint(mtlTextureUsageShaderRead))
		desc.Send(sel("setStorageMode:"), uint(mtlStorageModePrivate))
		t := dev.Send(sel("newTextureWithDescriptor:"), desc)
		if t == 0 {
			return
		}
		cb := queue.Send(sel("commandBuffer"))
		blit := cb.Send(sel("blitCommandEncoder"))
		bw, bh := gpuFmt.BlockSize()
		bpb := gpuFmt.BytesPerBlock()
		var staged []objc.ID
		okAll := true
		for i := range nLevels {
			lv, ok := c.Level(i)
			if !ok {
				okAll = false
				break
			}
			packed, err := driver.PackCompressedBlocks(gpuFmt, lv.Width, lv.Height, driver.GPUDataLayout{BytesPerRow: lv.BytesPerRow}, lv.Data)
			if err != nil || len(packed) == 0 {
				okAll = false
				break
			}
			blocksX := (lv.Width + bw - 1) / bw
			blocksY := (lv.Height + bh - 1) / bh
			stride := blocksX * bpb
			buf := dev.Send(sel("newBufferWithBytes:length:options:"), unsafe.Pointer(&packed[0]), uint(len(packed)), uint(0))
			if buf == 0 {
				okAll = false
				break
			}
			staged = append(staged, buf)
			blit.Send(sel("copyFromBuffer:sourceOffset:sourceBytesPerRow:sourceBytesPerImage:sourceSize:toTexture:destinationSlice:destinationLevel:destinationOrigin:"),
				buf, uint(0), uint(stride), uint(stride*blocksY), mtlSize{W: uint(lv.Width), H: uint(lv.Height), D: 1},
				t, uint(0), uint(i), mtlOrigin{})
		}
		blit.Send(sel("endEncoding"))
		cb.Send(sel("commit"))
		cb.Send(sel("waitUntilCompleted"))
		for _, buf := range staged {
			buf.Send(selRelease)
		}
		if !okAll {
			t.Send(selRelease)
			return
		}
		tex = t
	})
	return tex
}

// decodeCompressed decodes c into a CGImage (used for Image views and as the
// one-time CPU fallback when the GPU does not support c.Format).
func decodeCompressed(c *driver.CompressedImage, r request) (decoded, error) {
	if c == nil || !c.Format.Valid() || c.Width == 0 || c.Height == 0 {
		return decoded{}, errors.New("apple: invalid compressed image")
	}
	scale := max(r.scale, 1)
	w, h := float64(c.Width), float64(c.Height)
	rgba, err := driver.DecodeCompressedImageToRGBA(c)
	if err != nil {
		return decoded{}, err
	}
	cg := rgbaImage(rgba.Pix, rgba.Rect.Dx(), rgba.Rect.Dy())
	if cg == 0 {
		return decoded{}, errors.New("apple: cannot create compressed fallback image")
	}
	if r.blur > 0 {
		radius := r.blur * max(r.ratio, 1)
		if out := blur(cg, radius); out != 0 {
			Release(cg)
			cg = out
		}
	}
	return decoded{
		image:  cg,
		width:  w,
		height: h,
		scale:  scale,
		points: pointsOf(w, h, scale),
	}, nil
}

// canvasCompressed loads a CompressedImage for canvas drawing: uploads directly to
// a compressed Metal texture when supported (zero RGBA expansion), or decodes once
// to a CGImage otherwise.
func loadCompressedCanvas(im *loadedImage, c *driver.CompressedImage, scale float64) error {
	if c == nil || !c.Format.Valid() || c.Width == 0 || c.Height == 0 || c.LevelCount() == 0 {
		return errors.New("apple: invalid compressed image")
	}
	if scale <= 0 {
		scale = 1
	}
	pts := pointsOf(float64(c.Width), float64(c.Height), scale)
	if tex := uploadCompressedMetal(c); tex != 0 {
		im.metal = tex
		im.width = float64(c.Width)
		im.height = float64(c.Height)
		im.points = pts
		im.bytes = c.ByteSize()
		im.compressedFormat = driver.CompressedGPUFormat(c.Format)
		im.premultiplied = c.Premultiplied
		return nil
	}
	d, err := decodeCompressed(c, request{scale: scale})
	if err != nil {
		return err
	}
	im.image = d.image
	im.width = d.width
	im.height = d.height
	im.points = pts
	im.bytes = c.ByteSize()
	return nil
}

// Built-in Metal pipeline for rendering compressed textures (DrawImage*, DrawAtlas,
// DrawVertices) directly into the canvas without expanding the atlas to RGBA.
const metalCompressedCanvasSrc = `
#include <metal_stdlib>
using namespace metal;

struct NsgoCompUniforms {
	float2 texSize;
	uint flags; // bit 0: premultiply RGB by alpha; bit 1: linear->sRGB; bit 2: nearest
	uint pad;
};

struct NsgoCompOut {
	float4 position [[position]];
	float2 uv;
	float4 color;
};

static float nsgoLinearToSRGB1(float c) {
	c = clamp(c, 0.0f, 1.0f);
	return c <= 0.0031308f ? c * 12.92f : 1.055f * pow(c, 1.0f / 2.4f) - 0.055f;
}

vertex NsgoCompOut nsgoCompVertex(uint vid [[vertex_id]], constant float *v [[buffer(1)]], constant NsgoCompUniforms &u [[buffer(0)]]) {
	constant float *p = v + vid * 10;
	NsgoCompOut out;
	out.position = float4(p[0], p[1], 0.0f, 1.0f);
	out.uv = float2(p[2], p[3]) / max(u.texSize, float2(1.0f));
	out.color = float4(p[6], p[7], p[8], p[9]);
	return out;
}

fragment float4 nsgoCompFragment(NsgoCompOut in [[stage_in]], constant NsgoCompUniforms &u [[buffer(0)]], texture2d<float> tex [[texture(0)]]) {
	constexpr sampler sLinear(address::clamp_to_edge, filter::linear, mip_filter::linear);
	constexpr sampler sNearest(address::clamp_to_edge, filter::nearest, mip_filter::nearest);
	float4 c = (u.flags & 4u) != 0u ? tex.sample(sNearest, in.uv) : tex.sample(sLinear, in.uv);
	if ((u.flags & 2u) != 0u) {
		c.rgb = float3(nsgoLinearToSRGB1(c.r), nsgoLinearToSRGB1(c.g), nsgoLinearToSRGB1(c.b));
	}
	if ((u.flags & 1u) != 0u) {
		c.rgb *= c.a;
	}
	return c * in.color;
}
`

var (
	compCanvasPipeMu    sync.Mutex
	compCanvasPipeGen   uint64
	compCanvasPipeTried bool
	compCanvasPipe      objc.ID
)

func resetCompressedCanvasPipeline() {
	compCanvasPipeMu.Lock()
	old := compCanvasPipe
	compCanvasPipe = 0
	compCanvasPipeGen = 0
	compCanvasPipeTried = false
	compCanvasPipeMu.Unlock()
	if old != 0 {
		old.Send(selRelease)
	}
}

func compressedCanvasPipeline() objc.ID {
	dev, gen := retainMetalDevice()
	if dev == 0 {
		return 0
	}
	defer dev.Send(selRelease)
	compCanvasPipeMu.Lock()
	if compCanvasPipeTried && compCanvasPipeGen == gen {
		state := compCanvasPipe
		if state != 0 {
			state.Send(selRetain)
		}
		compCanvasPipeMu.Unlock()
		return state
	}
	compCanvasPipeMu.Unlock()

	var built objc.ID
	withPool(func() {
		var errObj objc.ID
		lib := dev.Send(sel("newLibraryWithSource:options:error:"), NSString(metalCompressedCanvasSrc), objc.ID(0), unsafe.Pointer(&errObj))
		if lib == 0 {
			logging.Errorf("nsgo: compressed canvas: Metal compile: %s", errorText(errObj))
			return
		}
		defer lib.Send(selRelease)
		vertex := lib.Send(sel("newFunctionWithName:"), NSString("nsgoCompVertex"))
		fragment := lib.Send(sel("newFunctionWithName:"), NSString("nsgoCompFragment"))
		defer vertex.Send(selRelease)
		defer fragment.Send(selRelease)
		desc := objc.ID(Class("MTLRenderPipelineDescriptor")).Send(selNew)
		defer desc.Send(selRelease)
		desc.Send(sel("setVertexFunction:"), vertex)
		desc.Send(sel("setFragmentFunction:"), fragment)
		att := desc.Send(selColorAttachments).Send(selObjectAtIndexedSubscript, uint(0))
		att.Send(sel("setPixelFormat:"), uint(mtlPixelFormatBGRA8Unorm))
		const one, oneMinusSourceAlpha = 1, 5
		att.Send(sel("setBlendingEnabled:"), true)
		att.Send(sel("setSourceRGBBlendFactor:"), uint(one))
		att.Send(sel("setSourceAlphaBlendFactor:"), uint(one))
		att.Send(sel("setDestinationRGBBlendFactor:"), uint(oneMinusSourceAlpha))
		att.Send(sel("setDestinationAlphaBlendFactor:"), uint(oneMinusSourceAlpha))
		errObj = 0
		state := dev.Send(sel("newRenderPipelineStateWithDescriptor:error:"), desc, unsafe.Pointer(&errObj))
		if state == 0 {
			logging.Errorf("nsgo: compressed canvas: Metal pipeline: %s", errorText(errObj))
			return
		}
		built = state
	})

	compCanvasPipeMu.Lock()
	if compCanvasPipeTried && compCanvasPipeGen == gen {
		state := compCanvasPipe
		if state != 0 {
			state.Send(selRetain)
		}
		compCanvasPipeMu.Unlock()
		if built != 0 {
			built.Send(selRelease)
		}
		return state
	}
	old := compCanvasPipe
	compCanvasPipe = built
	compCanvasPipeGen = gen
	compCanvasPipeTried = true
	if built != 0 {
		built.Send(selRetain)
	}
	compCanvasPipeMu.Unlock()
	if old != 0 {
		old.Send(selRelease)
	}
	return built
}

// drawCompressedMetal renders op directly from im's compressed Metal texture into
// a tight-bounds BGRA target and composites it into p.ctx under the current clip,
// alpha, blend mode, and shadow.
func (p *player) drawCompressedMetal(op *driver.DrawOp, src driver.ImageSource, im *loadedImage) bool {
	if im == nil || im.metal == 0 {
		return false
	}
	state := compressedCanvasPipeline()
	if state == 0 {
		return false
	}
	defer state.Send(selRelease)
	ctm := cgContextGetCTM(p.ctx)
	m := canvasshade.Affine{A: ctm.A, B: ctm.B, C: ctm.C, D: ctm.D, E: ctm.X, F: ctm.Y}
	clip := cgContextGetClipBoundingBox(p.ctx)
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		x, y := m.Apply(clip.Origin.X+c[0]*clip.Size.Width, clip.Origin.Y+c[1]*clip.Size.Height)
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	bounds := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1)))
	points := im.pointsAs(src)
	size := canvasshade.Image{
		W:       float64(points.Width),
		H:       float64(points.Height),
		PixelsW: im.width,
		PixelsH: im.height,
	}
	pass, ok := canvasshade.PlanImage(p.drawing, op, m, bounds, size)
	if !ok {
		return true
	}
	var flags uint32
	if !im.premultiplied {
		flags |= 1
	}
	if im.compressedFormat.IsSRGB() {
		flags |= 2
	}
	if op.Sampling() == driver.ImageSamplingNearest {
		flags |= 4
	}
	var ubuf [16]byte
	binary.LittleEndian.PutUint32(ubuf[0:4], math.Float32bits(float32(im.width)))
	binary.LittleEndian.PutUint32(ubuf[4:8], math.Float32bits(float32(im.height)))
	binary.LittleEndian.PutUint32(ubuf[8:12], flags)

	st := p.st()
	alpha := st.alpha
	if op.Kind == driver.DrawAtlas && st.composite.Unbounded() && !st.shadow {
		pass.FadeEach(alpha) // as composed does
		alpha = 1
	}
	w, h := pass.Bounds.Dx(), pass.Bounds.Dy()
	img := renderCompressedCanvasPass(state, w, h, pass.Pack(nil, false), len(pass.Vertices), ubuf[:], im.metal)
	if img == 0 {
		return true
	}
	defer Release(img)
	cgContextSaveGState(p.ctx)
	cgContextSetAlpha(p.ctx, alpha)
	cgContextConcatCTM(p.ctx, ctm.invert())
	p.drawImage(img, float64(pass.Bounds.Min.X), float64(pass.Bounds.Min.Y), float64(w), float64(h), driver.ImageSamplingNearest)
	cgContextRestoreGState(p.ctx)
	return true
}

func renderCompressedCanvasPass(state objc.ID, w, h int, vertices []float32, count int, uniforms []byte, tex objc.ID) (img uintptr) {
	dev, queue, _ := retainMetalDeviceAndQueue()
	if dev == 0 || queue == 0 {
		if queue != 0 {
			queue.Send(selRelease)
		}
		if dev != 0 {
			dev.Send(selRelease)
		}
		return 0
	}
	defer dev.Send(selRelease)
	defer queue.Send(selRelease)
	withPool(func() {
		desc := objc.ID(Class("MTLTextureDescriptor")).Send(
			sel("texture2DDescriptorWithPixelFormat:width:height:mipmapped:"), uint(mtlPixelFormatBGRA8Unorm), uint(w), uint(h), false)
		const usageShaderRead, usageRenderTarget, storagePrivate = 1, 4, 2
		desc.Send(sel("setUsage:"), uint(usageShaderRead|usageRenderTarget))
		desc.Send(sel("setStorageMode:"), uint(storagePrivate))
		target := dev.Send(sel("newTextureWithDescriptor:"), desc)
		if target == 0 {
			return
		}
		defer target.Send(selRelease)
		row := w * 4
		out := dev.Send(sel("newBufferWithLength:options:"), uint(row*h), uint(0))
		if out == 0 {
			return
		}
		defer out.Send(selRelease)
		pass := objc.ID(Class("MTLRenderPassDescriptor")).Send(sel("renderPassDescriptor"))
		att := pass.Send(selColorAttachments).Send(selObjectAtIndexedSubscript, uint(0))
		att.Send(sel("setTexture:"), target)
		att.Send(sel("setLoadAction:"), uint(mtlLoadActionClear))
		att.Send(sel("setStoreAction:"), uint(mtlStoreActionStore))
		att.Send(sel("setClearColor:"), mtlClearColor{})
		cb := queue.Send(sel("commandBuffer"))
		enc := cb.Send(sel("renderCommandEncoderWithDescriptor:"), pass)
		enc.Send(sel("setRenderPipelineState:"), state)
		vbytes := len(vertices) * 4
		var vbuf objc.ID
		if vbytes <= mtlMaxBytes {
			enc.Send(sel("setVertexBytes:length:atIndex:"), unsafe.Pointer(&vertices[0]), uint(vbytes), uint(1))
		} else {
			vbuf = dev.Send(sel("newBufferWithBytes:length:options:"), unsafe.Pointer(&vertices[0]), uint(vbytes), uint(0))
			enc.Send(sel("setVertexBuffer:offset:atIndex:"), vbuf, uint(0), uint(1))
			defer vbuf.Send(selRelease)
		}
		enc.Send(sel("setVertexBytes:length:atIndex:"), unsafe.Pointer(&uniforms[0]), uint(len(uniforms)), uint(0))
		enc.Send(sel("setFragmentBytes:length:atIndex:"), unsafe.Pointer(&uniforms[0]), uint(len(uniforms)), uint(0))
		enc.Send(sel("setFragmentTexture:atIndex:"), tex, uint(0))
		enc.Send(sel("drawPrimitives:vertexStart:vertexCount:"), uint(mtlPrimitiveTypeTriangle), uint(0), uint(count))
		enc.Send(sel("endEncoding"))
		blit := cb.Send(sel("blitCommandEncoder"))
		blit.Send(sel("copyFromTexture:sourceSlice:sourceLevel:sourceOrigin:sourceSize:toBuffer:destinationOffset:destinationBytesPerRow:destinationBytesPerImage:"),
			target, uint(0), uint(0), mtlOrigin{}, mtlSize{W: uint(w), H: uint(h), D: 1}, out, uint(0), uint(row), uint(row*h))
		blit.Send(sel("endEncoding"))
		cb.Send(sel("commit"))
		cb.Send(sel("waitUntilCompleted"))
		data := objc.Send[unsafe.Pointer](out, sel("contents"))
		if data == nil {
			return
		}
		img = bgraImage(unsafe.Slice((*byte)(data), row*h), w, h)
	})
	return img
}
