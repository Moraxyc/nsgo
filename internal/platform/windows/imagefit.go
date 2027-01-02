//go:build windows

package windows

import (
	"context"
	"image"
	"image/draw"
	"math"
	"runtime"

	xdraw "golang.org/x/image/draw"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/exif"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

type imageDecodeRequest struct {
	mode           driver.ResizeMode
	view           driver.Size
	natural        driver.Size
	density, scale float64
	limit          int
	nearest, still bool
}

// asStored returns r for a picture decoded before it is turned upright from
// EXIF orientation turn, whose sides a quarter turn swaps.
func (r imageDecodeRequest) asStored(turn int) imageDecodeRequest {
	if turn >= 5 {
		r.view.Width, r.view.Height = r.view.Height, r.view.Width
		r.natural.Width, r.natural.Height = r.natural.Height, r.natural.Width
	}
	return r
}

func (r imageDecodeRequest) size(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	longest := float64(max(width, height))
	target := longest
	if !r.nearest && r.view.Width > 0 && r.view.Height > 0 && r.scale > 0 {
		natural := r.natural
		if !driver.ValidImageSize(natural) {
			d := r.density
			if !driver.ValidImageDensity(float32(d)) {
				d = 1
			}
			natural = driver.Size{Width: driver.Points(float64(width) / d), Height: driver.Points(float64(height) / d)}
		}
		fit := r.mode.Fit(natural, r.view, driver.ObjectPosition{}).Size
		if factor := max(float64(fit.Width)/float64(width), float64(fit.Height)/float64(height)) * r.scale; factor > 0 {
			// Round the longest side up to preserve fractional-DPI sharpness.
			target = min(target, math.Ceil(longest*factor))
		}
	}
	if r.limit > 0 {
		target = min(target, float64(r.limit))
	}
	if target >= longest {
		return width, height
	}
	factor := target / longest
	outW := max(int(math.Round(float64(width)*factor)), 1)
	outH := max(int(math.Round(float64(height)*factor)), 1)
	if r.limit > 0 {
		outW = min(outW, r.limit)
		outH = min(outH, r.limit)
	}
	return outW, outH
}

func (p *picture) sourceSize() (int, int) {
	if p.size.Width > 0 && p.size.Height > 0 {
		return int(math.Round(float64(p.size.Width))), int(math.Round(float64(p.size.Height)))
	}
	return p.width, p.height
}

// upright returns p turned from EXIF orientation turn, freeing p when it makes
// another.
func (p *picture) upright(turn int) (*picture, error) {
	if turn == 1 {
		return p, nil
	}
	defer p.free()
	w, h := exif.UprightSize(p.width, p.height, turn)
	size := p.size
	if turn >= 5 {
		size.Width, size.Height = size.Height, size.Width
	}
	out, err := newWICPicture(w, h, len(p.frames), size)
	if err != nil {
		return nil, err
	}
	out.plays = p.plays
	for i, f := range p.frames {
		exif.OrientPixels(out.frames[i].Pix, f.Pix, p.width, p.height, p.width*4, turn)
		out.frames[i].Delay = f.Delay
	}
	runtime.KeepAlive(p)
	return out, nil
}

func (p *picture) reduced() bool {
	sw, sh := p.sourceSize()
	return p.width < sw || p.height < sh
}

// scalePicture shrinks a bitmap decoded through imagedecode to request's
// target size when smaller than its decoded pixels, keeping its intrinsic
// source size intact.
func scalePicture(pic *picture, request imageDecodeRequest) {
	if pic == nil || pic.svg || len(pic.frames) == 0 {
		return
	}
	sw, sh := pic.sourceSize()
	tw, th := request.size(sw, sh)
	if len(pic.frames) > 1 {
		tw, th = imagedecode.AnimationOutputSize(tw, th, len(pic.frames))
	}
	if tw <= 0 || th <= 0 || (tw >= pic.width && th >= pic.height) {
		return
	}
	scaled := make([]imagedecode.Frame, len(pic.frames))
	for i, f := range pic.frames {
		src := &image.RGBA{Pix: f.Pix, Stride: pic.width * 4, Rect: image.Rect(0, 0, pic.width, pic.height)}
		dst := image.NewRGBA(image.Rect(0, 0, tw, th))
		xdraw.BiLinear.Scale(dst, dst.Rect, src, src.Rect, draw.Src, nil)
		scaled[i] = imagedecode.Frame{Pix: dst.Pix, Delay: f.Delay}
	}
	pic.width, pic.height = tw, th
	pic.frames = scaled
}

func (w *window) imageDecodeRequest(v *view, s *imageSlot) imageDecodeRequest {
	return imageDecodeRequest{mode: v.imageConfig().ResizeMode,
		view:    v.frame.Size,
		natural: s.src.Size, density: density(s.src.URI), scale: w.scale, limit: v.imageConfig().MaxPixels,
		nearest: v.imageConfig().Sampling == driver.ImageSamplingNearest, still: v.imageConfig().Still}
}

// refitPicture keeps the displayed picture while a size change of over a
// quarter decodes its replacement. Only image views request reduced pixels,
// leaving canvas source rectangles and shader sampling in source pixels.
func (w *window) refitPicture(v *view, s *imageSlot) {
	if w == nil || v == nil {
		return
	}
	pic := s.pic
	if pic == nil || pic.svg || s.empty() || s.load != nil || s.redecode != nil ||
		s.src.Compressed != nil || s.src.Pixels != nil || s.src.Offscreen != nil {
		return
	}
	request := w.imageDecodeRequest(v, s)
	sw, sh := pic.sourceSize()
	tw, th := request.size(sw, sh)
	if pic.animated() {
		tw, th = imagedecode.AnimationOutputSize(tw, th, len(pic.frames))
	}
	need, have := max(tw, th), max(pic.width, pic.height)
	near := func(a, b int) bool {
		return a == b || (!request.nearest && a*4 >= b*3 && a*4 <= b*5)
	}
	if near(need, have) || (need > have && !pic.reduced()) || (s.asked > 0 && near(need, s.asked)) {
		return
	}
	s.asked = need
	src := s.src
	ctx, cancel := context.WithCancel(context.Background())
	load := &imageLoad{cancel: cancel}
	s.redecode = load
	go func() {
		var replacement *picture
		var err error
		if lf, isLocal, rerr := imageload.ResolveLocalFile(ctx, src); rerr != nil {
			err = rerr
		} else if isLocal {
			replacement, err = decodeImageFileRequest(ctx, lf, request, nil)
		} else {
			var data []byte
			data, err = imageload.Load(ctx, src, nil)
			if err == nil {
				replacement, err = decodeImageRequest(ctx, data, request)
			}
		}
		if ctx.Err() != nil {
			replacement.free()
			return
		}
		w.post(func() {
			cancel()
			if s.redecode != load {
				replacement.free()
				return
			}
			s.redecode = nil
			if err != nil || s.pic == nil {
				replacement.free()
				return
			}
			if request != w.imageDecodeRequest(v, s) {
				replacement.free()
				s.asked = 0
				w.redrawView(v)
				return
			}
			s.refit(replacement)
			w.redrawView(v)
		})
	}()
}

// refit replaces decoded pixels while keeping the frame clock's playback state.
func (s *imageSlot) refit(replacement *picture) {
	s.releaseAnimationBitmaps()
	s.animationFailed = nil
	releaseAll(&s.bitmap, &s.blur, &s.canvasTint)
	s.releaseShade()
	s.pic.free()
	s.pic = replacement
	s.frame = min(s.frame, len(s.pic.frames)-1)
}
