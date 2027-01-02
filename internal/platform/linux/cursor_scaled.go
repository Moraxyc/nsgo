//go:build linux && !android

package linux

import (
	"image"
	"math"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	xdraw "golang.org/x/image/draw"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

// On Wayland GTK shows a texture cursor a point for each pixel, which would make one of 2 pixels a point twice its size. From GTK 4.16 a cursor made by a callback gives the texture for the scale GTK shows it at instead; before, the image is scaled down to its size in points. X11 shows any cursor a pixel for a pixel.

// scaledCursor is the image a cursor's callback draws from.
type scaledCursor struct {
	img        *image.RGBA // BGRA, which the scaling does not tell apart
	w, h       int         // in points
	hotX, hotY int
	scale      float64 // what texture is for
	texture    uintptr
}

var (
	// scaledCursors are the images of the cursors GTK holds, by the data their callback takes, on the GTK thread.
	scaledCursors    = map[uintptr]*scaledCursor{}
	nextScaledCursor uintptr

	gdkCursorNewFromCallback func(callback, data, destroy, fallback uintptr) uintptr
	cbScaledCursorTexture    uintptr
	cbScaledCursorFree       uintptr
	bindScaledCursorOnce     sync.Once
)

// bindScaledCursor loads GTK's callback cursors, where it has them.
func bindScaledCursor() {
	bindScaledCursorOnce.Do(func() {
		if sym, err := purego.Dlsym(gtkLib, "gdk_cursor_new_from_callback"); err == nil {
			purego.RegisterFunc(&gdkCursorNewFromCallback, sym)
			cbScaledCursorTexture = newCallback(scaledCursorTexture)
			cbScaledCursorFree = newCallback(scaledCursorFree)
		}
	})
}

// scaledGdkCursor is createGdkCursor for a bitmap of density pixels a point that must show at its size in points.
func scaledGdkCursor(img *imagedecode.Image, hotspot driver.Point, density float32, fallback uintptr) uintptr {
	bindScaledCursor()
	points := func(pixels int) int { return max(1, int(math.Round(float64(pixels)/float64(density)))) }
	c := &scaledCursor{w: points(img.Width), h: points(img.Height),
		img: &image.RGBA{Pix: img.Frames[0].Pix, Stride: img.Width * 4, Rect: image.Rect(0, 0, img.Width, img.Height)}}
	c.hotX, c.hotY = driver.ClampHotspotPixels(hotspot, c.w, c.h, 1)
	if gdkCursorNewFromCallback == nil {
		texture := c.at(1)
		if texture == 0 {
			return 0
		}
		defer gObjectUnref(texture)
		return gdkCursorNewFromTexture(texture, int32(c.hotX), int32(c.hotY), fallback)
	}
	nextScaledCursor++
	scaledCursors[nextScaledCursor] = c
	return gdkCursorNewFromCallback(cbScaledCursorTexture, nextScaledCursor, cbScaledCursorFree, fallback)
}

// at returns a texture of c's image for a display of scale, which c owns: GTK reads exactly its size in points times scale.
func (c *scaledCursor) at(scale float64) uintptr {
	if c.texture != 0 && c.scale == scale {
		return c.texture
	}
	if c.texture != 0 {
		gObjectUnref(c.texture)
	}
	img := c.img
	if size := image.Rect(0, 0, int(math.Ceil(float64(c.w)*scale)), int(math.Ceil(float64(c.h)*scale))); size != img.Rect {
		img = image.NewRGBA(size)
		xdraw.CatmullRom.Scale(img, size, c.img, c.img.Rect, xdraw.Src, nil)
	}
	c.scale, c.texture = scale, memoryTexture(img.Pix, img.Rect.Dx(), img.Rect.Dy())
	return c.texture
}

// scaledCursorTexture implements GdkCursorGetTextureCallback, whose caller takes the texture.
func scaledCursorTexture(_ uintptr, _ int32, scale float64, width, height, hotX, hotY, data uintptr) uintptr {
	c := scaledCursors[data]
	if c == nil {
		return 0
	}
	texture := c.at(scale)
	if texture == 0 {
		return 0
	}
	for out, v := range map[uintptr]int{width: c.w, height: c.h, hotX: c.hotX, hotY: c.hotY} {
		*(*int32)(cPointer(out)) = int32(v)
	}
	return gObjectRef(texture)
}

func scaledCursorFree(data uintptr) {
	if c := scaledCursors[data]; c != nil && c.texture != 0 {
		gObjectUnref(c.texture)
	}
	delete(scaledCursors, data)
}

// memoryTexture is a GdkTexture of w×h premultiplied BGRA pixels, or 0.
func memoryTexture(pix []byte, w, h int) uintptr {
	bytes := gBytesNew(unsafe.Pointer(&pix[0]), uintptr(w*h*4))
	if bytes == 0 {
		return 0
	}
	defer gBytesUnref(bytes)
	const bgraPremultiplied = 0
	return gdkMemoryTextureNew(int32(w), int32(h), bgraPremultiplied, bytes, uintptr(w*4))
}
