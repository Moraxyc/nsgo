//go:build linux && !android

package linux

import (
	"context"
	"fmt"
	"image"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/customcursor"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// cursorCache is the window's custom cursors, as GdkCursors it owns, and the animated one playing.
func (w *window) cursorCache() *customcursor.Cursors[uintptr] {
	if w.customCursors == nil {
		w.customCursors = &customcursor.Cursors[uintptr]{
			Free: func(cursor uintptr) { gObjectUnref(cursor) },
			Post: func(fn func()) { w.post(fn) },
			Step: func(cursor, _ uintptr) bool {
				if w.closing.Load() || w.surface == 0 {
					return false
				}
				w.setSurfaceCursor(cursor)
				return true
			},
		}
	}
	return w.customCursors
}

// setSurfaceCursor shows cursor on the surface, and on the view holding the pointer's grab.
func (w *window) setSurfaceCursor(cursor uintptr) {
	gtkWidgetSetCursor(w.surface, cursor)
	if w.grabCursorWidget != 0 {
		gtkWidgetSetCursor(w.grabCursorWidget, cursor)
	}
}

// leaveCustomCursor stops an animated cursor as the pointer shows another than a view's custom one, or leaves.
func (w *window) leaveCustomCursor() {
	if w.customCursors != nil {
		w.customCursors.Stop()
	}
}

// playsCursors reports whether an animated cursor plays under the pointer: in the active app, unless a lock hides the pointer.
func (w *window) playsCursors() bool {
	return w.pointerIn && w.env.Lifecycle == driver.LifecycleActive && lockedPointer.owner == nil
}

// followCursorPlay stops the animated cursor showing as the app is no longer active or a lock hides the pointer, and plays it again under a still pointer after.
func (w *window) followCursorPlay() {
	switch {
	case w.customCursors == nil || w.closing.Load():
	case w.playsCursors():
		w.updatePointerCursor()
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

func (w *window) displayScale() float32 {
	if w.env.PixelRatio > 0 {
		return w.env.PixelRatio
	}
	return 1
}

// customGdkCursor returns the GdkCursor to show for cc at the window's HiDPI
// scale, an animated one's frame, which it plays, together with its key.
// Returns 0 while loading or if cc is empty/invalid.
func (w *window) customGdkCursor(cc *driver.CustomCursor, named driver.Cursor) (uintptr, string) {
	if cc.Empty() {
		return 0, ""
	}
	scale := w.displayScale()
	src, images := cc.SelectSource(scale)
	if src.Empty() {
		return 0, ""
	}
	density := float32(images)
	if images == 1 {
		if d := src.Density(); d > 0 {
			density = d
		}
	}
	fb := cc.EffectiveFallback(named)
	key := fmt.Sprintf("%s|%dx|d:%g|s:%g|hot:%g,%g|fb:%d", src.Key(), images, density, scale, cc.Hotspot.X, cc.Hotspot.Y, fb)
	cache := w.cursorCache()
	cursor, ok := cache.Get(key)
	if !ok {
		hotspot := cc.Hotspot
		if isRemoteCursorURI(src.URI) {
			if !cache.Loading(key) {
				go func() {
					img, frames := loadLinuxCursor(src, scale)
					w.post(func() {
						if w.closing.Load() || w.surface == 0 {
							return
						}
						cache.Put(key, makeGdkCursor(img, frames, hotspot, density, scale, fb))
						// Invalidate surface cursor tracking so the newly loaded cursor applies.
						w.surfaceCursorSet = false
						w.updatePointerCursor()
					})
				}()
			}
			return 0, ""
		}
		img, frames := loadLinuxCursor(src, scale)
		cursor = makeGdkCursor(img, frames, hotspot, density, scale, fb)
		cache.Put(key, cursor)
	}
	shown, began := cache.Show(cursor, w.playsCursors())
	if began {
		// The surface may still show the frame an earlier play stopped at.
		w.surfaceCursorSet = false
	}
	return shown, key
}

// decodeLinuxCursorSource decodes src, an animation's first frame. What is no cursor, such as a drag's image, uses it, which links no reader of animations.
func decodeLinuxCursorSource(src driver.ImageSource, scale float32) *imagedecode.Image {
	img, data := readLinuxCursorSource(src)
	if data == nil {
		return img
	}
	return decodeLinuxCursorData(data, scale)
}

// loadLinuxCursor loads src: an animation's frames, not decoded yet, or a still image.
func loadLinuxCursor(src driver.ImageSource, scale float32) (*imagedecode.Image, *customcursor.Frames) {
	img, data := readLinuxCursorSource(src)
	if data == nil {
		return img, nil
	}
	if frames := customcursor.Open(data); frames != nil {
		return nil, frames
	}
	return decodeLinuxCursorData(data, scale), nil
}

// readLinuxCursorSource returns src's pixels as an image, or its file's data.
func readLinuxCursorSource(src driver.ImageSource) (*imagedecode.Image, []byte) {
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

func decodeLinuxCursorData(data []byte, scale float32) *imagedecode.Image {
	img, err := imagedecode.Decode(data, imagedecode.Options{Layout: imagedecode.BGRA, Scale: scale, Still: true})
	if err != nil || img == nil || len(img.Frames) == 0 || img.Width <= 0 || img.Height <= 0 {
		return nil
	}
	return img
}

func makeGdkCursor(img *imagedecode.Image, frames *customcursor.Frames, hotspot driver.Point, density, scale float32, fallback driver.Cursor) *customcursor.Cursor[uintptr] {
	if frames == nil {
		return customcursor.Still(createGdkCursor(img, hotspot, density, scale, fallback))
	}
	return customcursor.Animated(frames, func(pix []byte) uintptr {
		frame := &image.RGBA{Pix: pix, Stride: frames.Width * 4, Rect: image.Rect(0, 0, frames.Width, frames.Height)}
		return createGdkCursor(imagedecode.FromPixels(frame, imagedecode.BGRA), hotspot, density, scale, fallback)
	})
}

// cursorDisplayServer is displayServer, which tests replace.
var cursorDisplayServer = displayServer

// createGdkCursor builds a GdkCursor with a clamped hotspot from img, of
// density pixels a point, which on Wayland too shows at its size in points
// (scaledGdkCursor).
func createGdkCursor(img *imagedecode.Image, hotspot driver.Point, density, scale float32, fallback driver.Cursor) uintptr {
	if img == nil || len(img.Frames) == 0 || img.Width <= 0 || img.Height <= 0 {
		return 0
	}
	pix := img.Frames[0].Pix
	if len(pix) < img.Width*img.Height*4 {
		return 0
	}
	var fb uintptr
	if fallback != driver.CursorAuto {
		fb = gdkCursorNewFromName(cstr(fallback.Name()), 0)
		if fb != 0 {
			defer gObjectUnref(fb)
		}
	}
	if cursorDisplayServer() == "wayland" {
		if img.Format == imagedecode.SVG && img.Size.Width > 0 {
			// An SVG is drawn for the display's scale, whichever image it is.
			density = float32(img.Width) / float32(img.Size.Width)
		}
		if density > 1 {
			return scaledGdkCursor(img, hotspot, density, fb)
		}
	}
	w, h := img.Width, img.Height
	if cursorDisplayServer() != "wayland" {
		if img.Format == imagedecode.SVG {
			if img.Size.Width > 0 {
				if eff := float32(w) / float32(img.Size.Width); eff > 0 {
					density = eff
				}
			} else if scale > 0 {
				density = scale
			}
		} else {
			pix, w, h, density = customcursor.ScalePixels(pix, w, h, density, scale)
		}
	}
	tex := memoryTexture(pix, w, h)
	if tex == 0 {
		return 0
	}
	defer gObjectUnref(tex)
	hx, hy := driver.ClampHotspotPixels(hotspot, w, h, density)
	return gdkCursorNewFromTexture(tex, int32(hx), int32(hy), fb)
}
