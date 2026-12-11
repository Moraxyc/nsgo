//go:build linux && !android

package linux

import (
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

// A bitmap decoded larger than its view shows it is shrunk once, off the
// main thread, to the pixels the view shows, with Cairo's good filter,
// which averages every pixel it covers, as Cairo drew pictures before
// GSK did and as ImageIO's thumbnails are made on macOS. GSK then draws
// it at its own size with a linear filter, sharp; filtering a larger
// texture on the GPU either aliases fine detail such as text (linear, as
// GSK samples a texture shrunk to no less than half) or blurs it
// (mipmaps). Glycin's raster loaders ignore the size a frame request
// asks for, so its callers shrink what it decodes, as its thumbnailer
// does.

var (
	cairoImageSurfaceCreateForData func(data unsafe.Pointer, format, w, h, stride int32) uintptr
	resamplePatternSetExtend       func(pattern uintptr, extend int32)
	gBytesNewWithFreeFunc          func(data, size, free, user uintptr) uintptr
	cairoSurfaceDestroySym         uintptr
	resampleOnce                   sync.Once
	resampleOK                     bool
)

const (
	cairoFormatARGB32 = 0
	cairoFilterGood   = 1
	cairoExtendPad    = 3
	cairoOperatorSrc  = 1
)

func bindResample() bool {
	resampleOnce.Do(func() {
		if openCanvasLibs() != nil {
			return
		}
		bindNativeBytes()
		reg := purego.RegisterLibFunc
		reg(&cairoImageSurfaceCreateForData, cairoLib, "cairo_image_surface_create_for_data")
		reg(&resamplePatternSetExtend, cairoLib, "cairo_pattern_set_extend")
		reg(&gBytesNewWithFreeFunc, glibLib, "g_bytes_new_with_free_func")
		sym, err := purego.Dlsym(cairoLib, "cairo_surface_destroy")
		cairoSurfaceDestroySym, resampleOK = sym, err == nil
	})
	return resampleOK
}

// shrink returns frame pix, w×h premultiplied BGRA rows without padding,
// shrunk to tw×th in Cairo's memory, and the GBytes that holds it and
// frees it with its surface; ok is false where Cairo cannot.
func shrink(pix []byte, w, h, tw, th int) (out []byte, bytes uintptr, ok bool) {
	if len(pix) < 4*w*h || tw <= 0 || th <= 0 || !bindResample() {
		return nil, 0, false
	}
	src := cairoImageSurfaceCreateForData(unsafe.Pointer(&pix[0]), cairoFormatARGB32, int32(w), int32(h), int32(4*w))
	if src == 0 {
		return nil, 0, false
	}
	dst := cairoImageSurfaceCreate(cairoFormatARGB32, int32(tw), int32(th))
	if dst == 0 || int(cairoImageSurfaceGetStride(dst)) != 4*tw || cairoImageSurfaceGetData(dst) == 0 {
		cairoSurfaceDestroy(src)
		if dst != 0 {
			cairoSurfaceDestroy(dst)
		}
		return nil, 0, false
	}
	cr := cairoCreate(dst)
	cairoScale(cr, float64(tw)/float64(w), float64(th)/float64(h))
	cairoSetSourceSurface(cr, src, 0, 0)
	pattern := cairoGetSource(cr)
	cairoPatternSetFilter(pattern, cairoFilterGood)
	// Edges keep their own pixels rather than fading to transparent.
	resamplePatternSetExtend(pattern, cairoExtendPad)
	cairoSetOperator(cr, cairoOperatorSrc)
	cairoPaint(cr)
	cairoDestroy(cr)
	cairoSurfaceDestroy(src)
	runtime.KeepAlive(pix)
	cairoSurfaceFlush(dst)
	data, n := cairoImageSurfaceGetData(dst), 4*tw*th
	bytes = gBytesNewWithFreeFunc(data, uintptr(n), cairoSurfaceDestroySym, dst)
	return unsafe.Slice((*byte)(cPointer(data)), n), bytes, true
}

// fitPicture shrinks pic's frames to the size r asks for its source, when
// that is smaller than pic, into native memory it then owns, and frees the
// pixels it had. It leaves pic as it is where it cannot.
func fitPicture(pic *picture, r decodeRequest) {
	if pic == nil || pic.vector || pic.rgba {
		return
	}
	sw, sh := pic.sourceSize()
	tw, th := r.decodeSize(sw, sh)
	if tw >= pic.width || th >= pic.height {
		return
	}
	frames := pic.frames
	if frames == nil {
		frames = []imagedecode.Frame{{Pix: pic.pix}}
	}
	native := &nativePixels{}
	shrunk := make([]imagedecode.Frame, len(frames))
	for i, f := range frames {
		out, b, ok := shrink(f.Pix, pic.width, pic.height, tw, th)
		if !ok {
			native.free()
			return
		}
		native.bytes = append(native.bytes, b)
		shrunk[i] = imagedecode.Frame{Pix: out, Delay: f.Delay}
	}
	old := pic.nat()
	pic.srcW, pic.srcH = sw, sh
	pic.width, pic.height = tw, th
	pic.pix = shrunk[0].Pix
	if pic.frames != nil {
		pic.frames = shrunk
	}
	pic.own(native)
	old.free()
}
