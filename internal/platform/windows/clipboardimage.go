//go:build windows

package windows

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"sync"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/exif"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

const (
	wmRenderFormat     = 0x0305
	wmRenderAllFormats = 0x0306
	wmDestroyClipboard = 0x0307
)

var getClipboardOwner = user32.NewProc("GetClipboardOwner")

// clipboardImageOwner is the message-only window that owns the images the app copies, on the UI thread. It is no window of the app's, so that closing one of those need not encode a PNG nobody asked for: only closeClipboardImageOwner does, as the app quits or an embedded view goes.
var clipboardImageOwner clipboardOwner

type clipboardOwner struct {
	hwnd uintptr
	// source is the encoded image whose PNG the clipboard has been promised, until it is rendered or replaced.
	source []byte
}

var clipboardImageClass = sync.OnceValue(func() *uint16 {
	name := wide("NsgoClipboardImage")
	instance, _, _ := getModuleHandleW.Call(0)
	wc := wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   syscall.NewCallback(clipboardImageProc),
		Instance:  instance,
		ClassName: name,
	}
	registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	return name
})

func clipboardImageProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	o := &clipboardImageOwner
	switch message {
	case wmRenderFormat:
		// The reader has the clipboard open.
		if wParam == pngFormat() {
			o.render()
		}
		return 0
	case wmRenderAllFormats:
		if (&window{hwnd: hwnd}).openClipboard() != nil {
			return 0
		}
		defer closeClipboard.Call()
		if owner, _, _ := getClipboardOwner.Call(); owner == hwnd {
			o.render()
		}
		return 0
	case wmDestroyClipboard:
		o.source = nil
		return 0
	}
	r, _, _ := defWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}

// render puts the promised PNG on the clipboard, which is open.
func (o *clipboardOwner) render() {
	source := o.source
	o.source = nil
	if source == nil {
		return
	}
	img := decodeClipboardImage(source)
	if img == nil {
		return
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		logging.Errorf("nsgo: the copied image's PNG: %v", err)
		return
	}
	putClipboardFormat(pngFormat(), encoded.Bytes())
}

// decodeClipboardImage returns an image's first frame, or nil.
func decodeClipboardImage(data []byte) *image.RGBA {
	img, err := imagedecode.Decode(data, imagedecode.Options{Layout: imagedecode.RGBA, Still: true})
	if err != nil || len(img.Frames) == 0 {
		return nil
	}
	return &image.RGBA{Pix: img.Frames[0].Pix, Stride: img.Width * 4, Rect: image.Rect(0, 0, img.Width, img.Height)}
}

// setClipboardImage puts the image data encodes on the clipboard as a
// PNG, which keeps its transparency, and a device-independent bitmap
// over white, which every app reads. Encoding a large PNG takes about a
// second, so one that data is not already is only promised, and rendered
// when an app asks for it.
func (w *window) setClipboardImage(data []byte) {
	img := decodeClipboardImage(data)
	if img == nil {
		return
	}
	dib := clipboardDIB(img)
	o := &clipboardImageOwner
	if o.hwnd == 0 {
		const messageOnly = ^uintptr(2) // HWND_MESSAGE
		instance, _, _ := getModuleHandleW.Call(0)
		o.hwnd, _, _ = createWindowExW.Call(0, uintptr(unsafe.Pointer(clipboardImageClass())), 0, 0, 0, 0, 0, 0, messageOnly, 0, instance, 0)
		if o.hwnd == 0 {
			return
		}
	}
	if (&window{hwnd: o.hwnd}).openClipboard() != nil {
		return
	}
	defer closeClipboard.Call()
	emptyClipboard.Call() // drops an earlier promise through wmDestroyClipboard
	if f := pngFormat(); f != 0 {
		if imagedecode.Sniff(data) == imagedecode.PNG && exif.Orientation(bytes.NewReader(data)) == 1 {
			putClipboardFormat(f, data)
		} else {
			o.source = bytes.Clone(data)
			setClipboardData.Call(f, 0)
		}
	}
	putClipboardFormat(cfDIB, dib)
}

// clipboardDIB returns premultiplied img over white: a BITMAPINFOHEADER, then rows bottom up of blue, green, red and an unused byte.
func clipboardDIB(img *image.RGBA) []byte {
	width, height := img.Rect.Dx(), img.Rect.Dy()
	dib := make([]byte, 40+len(img.Pix))
	binary.LittleEndian.PutUint32(dib[0:], 40)
	binary.LittleEndian.PutUint32(dib[4:], uint32(width))
	binary.LittleEndian.PutUint32(dib[8:], uint32(height))
	binary.LittleEndian.PutUint16(dib[12:], 1)
	binary.LittleEndian.PutUint16(dib[14:], 32)
	binary.LittleEndian.PutUint32(dib[20:], uint32(len(img.Pix)))
	row := width * 4
	for y := range height {
		src := img.Pix[y*row : (y+1)*row]
		dst := dib[40+(height-1-y)*row:]
		for x := 0; x < row; x += 4 {
			white := 255 - src[x+3] // premultiplied over white
			dst[x], dst[x+1], dst[x+2], dst[x+3] = src[x+2]+white, src[x+1]+white, src[x]+white, 255
		}
	}
	return dib
}

// putClipboardFormat puts b on the clipboard, which is open, as format.
func putClipboardFormat(format uintptr, b []byte) {
	h, _, _ := globalAlloc.Call(gmemMoveable, uintptr(len(b)))
	if h == 0 {
		return
	}
	p, _, _ := globalLock.Call(h)
	if p == 0 {
		globalFree.Call(h)
		return
	}
	rtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	globalUnlock.Call(h)
	if r, _, _ := setClipboardData.Call(format, h); r == 0 {
		globalFree.Call(h)
	}
}

// closeClipboardImageOwner destroys the window, on which Windows has it render a PNG still promised, so that the image outlives the app.
func closeClipboardImageOwner() {
	if hwnd := clipboardImageOwner.hwnd; hwnd != 0 {
		destroyWindow.Call(hwnd)
		clipboardImageOwner.hwnd, clipboardImageOwner.source = 0, nil
	}
}
