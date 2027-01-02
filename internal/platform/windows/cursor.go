//go:build windows

package windows

import (
	"context"
	"fmt"
	"image"
	"strings"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/customcursor"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

var (
	destroyCursor = user32.NewProc("DestroyCursor")
	getCursor     = user32.NewProc("GetCursor")
)

// cursorCache is the window's custom cursors and the animated one playing. A cursor it frees gives way to the arrow while it shows.
func (w *window) cursorCache() *customcursor.Cursors[uintptr] {
	if w.customCursors == nil {
		w.customCursors = &customcursor.Cursors[uintptr]{
			Free: func(h uintptr) {
				if w.shownCustomCursor == h {
					arrow, _, _ := loadCursorW.Call(0, idcArrow)
					setCursor.Call(arrow)
					w.shownCustomCursor = 0
				}
				destroyCursor.Call(h)
			},
			Post: w.post,
			Step: func(h, was uintptr) bool {
				// A system drag and other modal loops show cursors of their own.
				if now, _, _ := getCursor.Call(); now != was {
					return false
				}
				w.shownCustomCursor = h
				setCursor.Call(h)
				return true
			},
		}
	}
	return w.customCursors
}

// leaveCustomCursor stops an animated cursor as the pointer shows another than a view's custom one, or leaves.
func (w *window) leaveCustomCursor() {
	w.shownCustomCursor = 0
	if w.customCursors != nil {
		w.customCursors.Stop()
	}
}

// playsCursors reports whether an animated cursor plays under the pointer: in the active app, unless a lock hides the pointer.
func (w *window) playsCursors() bool {
	return w.env.Lifecycle == driver.LifecycleActive && lockedPointer.owner == nil
}

// followCursorPlay stops the animated cursor showing as the app is no longer active or a lock hides the pointer, and plays it again under a still pointer after.
func (w *window) followCursorPlay() {
	switch {
	case w.customCursors == nil || w.destroying:
	case w.playsCursors():
		w.refreshCursor()
	default:
		w.customCursors.Stop()
	}
}

func (w *window) closeCustomCursors() {
	if w.customCursors != nil {
		w.customCursors.Close()
	}
}

func isRemoteCursorURI(uri string) bool {
	return strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://")
}

// customHCURSOR returns the HCURSOR to show for cc at the window's DPI scale,
// an animated one's frame, which it plays; 0 while loading or on error.
func (w *window) customHCURSOR(cc *driver.CustomCursor) uintptr {
	if cc.Empty() {
		return 0
	}
	scale := float32(w.scale)
	if scale <= 0 {
		scale = 1
	}
	src, images := cc.SelectSource(scale)
	if src.Empty() {
		return 0
	}
	density := float32(images)
	if images == 1 {
		if d := src.Density(); d > 0 {
			density = d
		}
	}
	key := fmt.Sprintf("%s|%dx|d:%g|s:%g|hot:%g,%g", src.Key(), images, density, scale, cc.Hotspot.X, cc.Hotspot.Y)
	cache := w.cursorCache()
	cursor, ok := cache.Get(key)
	if !ok {
		hotspot := cc.Hotspot
		if isRemoteCursorURI(src.URI) {
			if !cache.Loading(key) {
				go func() {
					img, frames := loadWindowsCursor(src, scale)
					w.post(func() {
						if w.destroying {
							return
						}
						cache.Put(key, makeWindowsCursor(img, frames, hotspot, density, scale))
						w.refreshCursor()
					})
				}()
			}
			return 0
		}
		img, frames := loadWindowsCursor(src, scale)
		cursor = makeWindowsCursor(img, frames, hotspot, density, scale)
		cache.Put(key, cursor)
	}
	h, _ := cache.Show(cursor, w.playsCursors())
	return h
}

// decodeWindowsCursorSource decodes src, an animation's first frame. What is no cursor, such as a drag's image, uses it, which links no reader of animations.
func decodeWindowsCursorSource(src driver.ImageSource, scale float32) *imagedecode.Image {
	img, data := readWindowsCursorSource(src)
	if data == nil {
		return img
	}
	return decodeWindowsCursorData(data, scale)
}

// loadWindowsCursor loads src: an animation's frames, not decoded yet, or a still image.
func loadWindowsCursor(src driver.ImageSource, scale float32) (*imagedecode.Image, *customcursor.Frames) {
	img, data := readWindowsCursorSource(src)
	if data == nil {
		return img, nil
	}
	if frames := customcursor.Open(data); frames != nil {
		return nil, frames
	}
	return decodeWindowsCursorData(data, scale), nil
}

// readWindowsCursorSource returns src's pixels as an image, or its file's data.
func readWindowsCursorSource(src driver.ImageSource) (*imagedecode.Image, []byte) {
	if src.Empty() {
		return nil, nil
	}
	if src.Pixels != nil && !src.Pixels.Rect.Empty() {
		return imagedecode.FromPixels(src.Pixels, imagedecode.BGRA), nil
	}
	data, err := imageload.Load(context.Background(), src, nil)
	if err != nil || len(data) == 0 {
		return nil, nil
	}
	return nil, data
}

func decodeWindowsCursorData(data []byte, scale float32) *imagedecode.Image {
	img, err := imagedecode.Decode(data, imagedecode.Options{Layout: imagedecode.BGRA, Scale: scale, Still: true})
	if err != nil || img == nil || len(img.Frames) == 0 || img.Width <= 0 || img.Height <= 0 {
		return nil
	}
	return img
}

func makeWindowsCursor(img *imagedecode.Image, frames *customcursor.Frames, hotspot driver.Point, density, scale float32) *customcursor.Cursor[uintptr] {
	if frames == nil {
		return customcursor.Still(createWindowsCursor(img, hotspot, density, scale))
	}
	return customcursor.Animated(frames, func(pix []byte) uintptr {
		frame := &image.RGBA{Pix: pix, Stride: frames.Width * 4, Rect: image.Rect(0, 0, frames.Width, frames.Height)}
		return createWindowsCursor(imagedecode.FromPixels(frame, imagedecode.BGRA), hotspot, density, scale)
	})
}

// createWindowsCursor builds a 32-bit BGRA DIB + 1bpp mask HCURSOR via
// CreateDIBSection and CreateIconIndirect with Icon=0 and clamped hotspot.
func createWindowsCursor(img *imagedecode.Image, hotspot driver.Point, density, scale float32) uintptr {
	if img == nil || len(img.Frames) == 0 || img.Width <= 0 || img.Height <= 0 {
		return 0
	}
	w, h := img.Width, img.Height
	srcPix := img.Frames[0].Pix
	if len(srcPix) < w*h*4 {
		return 0
	}
	if img.Format == imagedecode.SVG {
		if img.Size.Width > 0 {
			if eff := float32(w) / float32(img.Size.Width); eff > 0 {
				density = eff
			}
		} else if scale > 0 {
			density = scale
		}
	} else {
		srcPix, w, h, density = customcursor.ScalePixels(srcPix, w, h, density, scale)
	}
	bi := bitmapInfo{
		Width:    int32(w),
		Height:   -int32(h), // top-down DIB
		Planes:   1,
		BitCount: 32,
	}
	bi.Size = uint32(unsafe.Sizeof(bi)) - 4
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		return 0
	}
	defer deleteDC.Call(dc)

	var bits unsafe.Pointer
	dib, _, _ := createDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return 0
	}
	defer deleteObject.Call(dib)

	dstPix := unsafe.Slice((*byte)(bits), w*h*4)
	copy(dstPix, srcPix[:w*h*4])

	mask, _, _ := createBitmap.Call(uintptr(w), uintptr(h), 1, 1, 0)
	if mask == 0 {
		return 0
	}
	defer deleteObject.Call(mask)

	hx, hy := driver.ClampHotspotPixels(hotspot, w, h, density)
	info := iconInfo{
		Icon:  0, // cursor, not icon
		HotX:  uint32(hx),
		HotY:  uint32(hy),
		Mask:  mask,
		Color: dib,
	}
	hcur, _, _ := createIconIndirect.Call(uintptr(unsafe.Pointer(&info)))
	return hcur
}
