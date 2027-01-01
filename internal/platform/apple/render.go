//go:build darwin

package apple

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// RenderDrawingAsync renders req off the calling thread and dispatches the result.
func RenderDrawingAsync(req *driver.RenderDrawingRequest, count uint32, dispatch func(driver.Event)) {
	if req == nil {
		dispatch(driver.RenderDrawingResult(count, nil, errors.New("apple: no drawing")))
		return
	}
	go func() {
		img, err := RenderDrawing(req.Drawing, req.Size, req.Scale)
		dispatch(driver.RenderDrawingResult(count, img, err))
	}()
}

type renderCanvasEnabler struct{}

func (renderCanvasEnabler) EnableCanvasImages()   { EnableCanvasImages() }
func (renderCanvasEnabler) EnableCanvasVertices() { EnableCanvasVertices() }

// RenderDrawing plays a recording into owned RGBA pixels without a window.
// Its synchronous image resolver has no access to the view caches or main queue.
func RenderDrawing(d *driver.Drawing, size driver.Size, scale float64) (out *image.RGBA, err error) {
	WithPool(func() {
		driver.MaybeEnableCanvasImages(renderCanvasEnabler{})
		driver.MaybeEnableCanvasVertices(renderCanvasEnabler{})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r := &drawingRenderer{ctx: ctx, images: map[renderImageKey]*loadedImage{}, visiting: map[*driver.OffscreenCanvas]bool{}}
		defer r.release()
		bitmap, width, height, berr := r.bitmap(d, size, scale)
		if berr != nil {
			err = berr
			return
		}
		defer Release(bitmap)
		pixels := cgOffscreenBitmapData(bitmap)
		if pixels == nil {
			err = errors.New("apple: bitmap has no pixels")
			return
		}
		out = image.NewRGBA(image.Rect(0, 0, width, height))
		copy(out.Pix, unsafe.Slice((*byte)(pixels), len(out.Pix)))
	})
	return out, err
}

type drawingRenderer struct {
	ctx      context.Context
	images   map[renderImageKey]*loadedImage
	visiting map[*driver.OffscreenCanvas]bool
	err      error
}

// renderImageKey names one image of a render: a source at a ratio, and at the size in points it is drawn at when it names one, so each size has a *loadedImage of its own and per-image state, such as tints and atlas crops, is never shared between sizes or copied (#2807).
type renderImageKey struct {
	source string
	ratio  float64
	size   driver.Size
}

// release gives back every image of the render and the tints and atlas crops cached on them.
func (r *drawingRenderer) release() {
	for _, img := range r.images {
		img.release()
	}
	clear(r.images)
}

func (r *drawingRenderer) bitmap(d *driver.Drawing, size driver.Size, scale float64) (uintptr, int, int, error) {
	ensureCanvas()
	width, height, err := driver.RenderPixelSize(d, size, scale)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("apple: %w", err)
	}
	w, h := float64(width), float64(height)
	const premultipliedLast = 1
	bitmap := cgOffscreenBitmapCreate(0, uintptr(width), uintptr(height), 8, uintptr(width*4), srgb, premultipliedLast)
	if bitmap == 0 {
		return 0, 0, 0, errors.New("apple: cannot create the render bitmap")
	}
	cgContextClearRect(bitmap, Rect(0, 0, w, h))
	cgContextTranslateCTM(bitmap, 0, h)
	cgContextScaleCTM(bitmap, scale, -scale)
	Play(bitmap, d, d.Ops, CanvasHost{Ratio: scale, BaseUp: true, shadowScale: scale, image: r.image})
	if r.err != nil {
		Release(bitmap)
		return 0, 0, 0, r.err
	}
	return bitmap, width, height, nil
}

func (r *drawingRenderer) image(src driver.ImageSource, ratio float64) *loadedImage {
	if r.err != nil {
		return nil
	}
	key := renderImageKey{source: src.Key(), ratio: max(ratio, 1)}
	if driver.ValidImageSize(src.Size) {
		key.size = src.Size
	}
	if img := r.images[key]; img != nil {
		return img
	}
	if key.size != (driver.Size{}) {
		// The same resource drawn at another logical size shares its decoded pixels.
		natural := src
		natural.Size = driver.Size{}
		base := r.image(natural, ratio)
		if base == nil {
			return nil
		}
		img := &loadedImage{
			image:            Retain(base.image),
			width:            base.width,
			height:           base.height,
			points:           key.size,
			compressedFormat: base.compressedFormat,
			premultiplied:    base.premultiplied,
		}
		if base.metal != 0 {
			base.metal.Send(sel("retain"))
			img.metal = base.metal
		}
		r.images[key] = img
		return img
	}
	if src.Compressed != nil {
		img := &loadedImage{}
		if err := loadCompressedCanvas(img, src.Compressed, 1); err != nil {
			r.err = fmt.Errorf("apple: render compressed image: %w", err)
			return nil
		}
		r.images[key] = img
		return img
	}
	var d decoded
	if off := src.Offscreen; off != nil {
		if r.visiting[off] {
			r.err = errors.New("apple: offscreen drawing contains a cycle")
			return nil
		}
		r.visiting[off] = true
		bitmap, width, height, err := r.bitmap(off.Drawing, off.Size, float64(off.EffectiveScale()))
		delete(r.visiting, off)
		if err != nil {
			r.err = err
			return nil
		}
		d = decoded{image: cgBitmapContextCreateImage(bitmap), width: float64(width), height: float64(height), points: off.Size}
		Release(bitmap)
	} else if src.Pixels != nil {
		d = pixelsImage(src, request{})
	} else {
		data, err := imageload.Load(r.ctx, src, nil)
		if err == nil && driver.IsKTX2(data) {
			comp, cerr := driver.ParseKTX2(data)
			if cerr != nil {
				r.err = fmt.Errorf("apple: render image: %w", cerr)
				return nil
			}
			img := &loadedImage{}
			if lerr := loadCompressedCanvas(img, comp, uriScale(src.URI)); lerr != nil {
				r.err = fmt.Errorf("apple: render image: %w", lerr)
				return nil
			}
			r.images[key] = img
			return img
		}
		if err == nil {
			d, err = decode(r.ctx, data, request{mode: driver.Stretch, ratio: key.ratio, scale: uriScale(src.URI)})
			if err == nil && d.image != 0 && src.ColorSpace != driver.ImageColorSpaceSRGB {
				d.image = retagColorSpace(d.image, src.ColorSpace)
			}
		}
		if err != nil {
			d.release()
			r.err = fmt.Errorf("apple: render image: %w", err)
			return nil
		}
	}
	if d.image == 0 {
		r.err = errors.New("apple: cannot render image")
		return nil
	}
	for _, frame := range d.frames[min(len(d.frames), 1):] {
		Release(frame)
	}
	img := &loadedImage{image: d.image, width: d.width, height: d.height, points: d.points}
	r.images[key] = img
	return img
}
