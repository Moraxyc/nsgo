//go:build linux && !android

package linux

import (
	"os"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

const (
	// fileDragThumbSize is the longest side of a file's thumbnail under the pointer and fileDragIconSize the side of the icon of a file without one, in points.
	fileDragThumbSize = 96
	fileDragIconSize  = 48
	// fileDragStack is the most files shown, each fileDragOffset points right of and below the one over it.
	fileDragStack  = 5
	fileDragOffset = 4

	// maxFileDragBytes and maxFileDragPixels bound the pictures decoded for a thumbnail when the desktop made none.
	maxFileDragBytes  = 32 << 20
	maxFileDragPixels = 64 << 20
)

// fileDragPicture is what shows a dragged file: its thumbnail's premultiplied BGRA pixels, or else its type's GIcon, which the receiver unreferences.
type fileDragPicture struct {
	pix           []byte
	width, height int // in pixels
	icon          uintptr
}

// showFileDragIcon shows the files at paths under the pointer of the drag key names: a plain file until their thumbnails, read on a goroutine, are there.
func (w *window) showFileDragIcon(key uintptr, paths []string) {
	scale := float64(w.displayScale())
	setFileDragIcon(activeFileDrags[key].drag, []fileDragPicture{{}}, scale)
	shown := paths[:min(len(paths), fileDragStack)]
	go func() {
		pictures := make([]fileDragPicture, len(shown))
		for i, path := range shown {
			pictures[i] = readFileDragPicture(path, int(fileDragThumbSize*scale+0.5))
		}
		release := func() {
			for _, p := range pictures {
				if p.icon != 0 {
					gObjectUnref(p.icon)
				}
			}
		}
		if !w.post(func() {
			defer release()
			if d := activeFileDrags[key]; d != nil && !d.done {
				setFileDragIcon(d.drag, pictures, scale)
			}
		}) {
			release()
		}
	}()
}

// readFileDragPicture returns what shows the file at path, its thumbnail at most edge pixels long: the one the desktop keeps of it, or for a picture one of its own. Any goroutine may call it.
func readFileDragPicture(path string, edge int) fileDragPicture {
	file := gFileNewForPath(cstr(path))
	defer gObjectUnref(file)
	info := gFileQueryInfo(file, cstr("standard::icon,thumbnail::path,thumbnail::is-valid"), 0, 0, 0)
	if info != 0 {
		defer gObjectUnref(info)
		if gFileInfoGetAttributeBoolean(info, cstr("thumbnail::is-valid")) != 0 {
			if p, ok := decodeFileDragPicture(goString(gFileInfoGetAttributeByteString(info, cstr("thumbnail::path"))), edge); ok {
				return p
			}
		}
	}
	if p, ok := decodeFileDragPicture(path, edge); ok {
		return p
	}
	if info == 0 {
		return fileDragPicture{}
	}
	icon := gFileInfoGetAttributeObject(info, cstr("standard::icon"))
	if icon != 0 {
		gObjectRef(icon)
	}
	return fileDragPicture{icon: icon}
}

// decodeFileDragPicture reads the picture at path, shrunk to at most edge pixels a side. It fails for a file that is no picture, or a huge one.
func decodeFileDragPicture(path string, edge int) (fileDragPicture, bool) {
	stat, err := os.Stat(path)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxFileDragBytes {
		return fileDragPicture{}, false
	}
	size, err := imagedecode.SizeFile(path)
	if err != nil || float64(size.Width)*float64(size.Height) > maxFileDragPixels {
		return fileDragPicture{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fileDragPicture{}, false
	}
	img, err := imagedecode.Decode(data, imagedecode.Options{Layout: imagedecode.BGRA, Still: true})
	if err != nil || len(img.Frames) == 0 || img.Width <= 0 || img.Height <= 0 {
		return fileDragPicture{}, false
	}
	p := fileDragPicture{pix: img.Frames[0].Pix, width: img.Width, height: img.Height}
	if long := max(p.width, p.height); long > edge {
		width, height := (p.width*edge+long-1)/long, (p.height*edge+long-1)/long
		p.pix = imagedecode.FitPremultiplied(p.pix, p.width, p.height, width, height)
		p.width, p.height = width, height
	}
	return p, len(p.pix) >= p.width*p.height*4
}

// widget returns a floating widget showing p on a screen of scale, and its size in points.
func (p *fileDragPicture) widget(scale float64) (widget uintptr, width, height int32) {
	if len(p.pix) > 0 {
		bytes := gBytesNew(unsafe.Pointer(&p.pix[0]), uintptr(len(p.pix)))
		runtime.KeepAlive(p.pix)
		const bgraPremultiplied = 0
		texture := gdkMemoryTextureNew(int32(p.width), int32(p.height), bgraPremultiplied, bytes, uintptr(p.width*4))
		gBytesUnref(bytes)
		widget = gtkPictureNew()
		gtkPictureSetCanShrink(widget, 1)
		gtkPictureSetPaintable(widget, texture)
		gObjectUnref(texture)
		return widget, max(int32(float64(p.width)/scale+0.5), 1), max(int32(float64(p.height)/scale+0.5), 1)
	}
	if p.icon != 0 {
		widget = gtkImageNewFromGicon(p.icon)
	} else {
		widget = gtkImageNewFromIconName(cstr("text-x-generic"))
	}
	gtkImageSetPixelSize(widget, fileDragIconSize)
	return widget, fileDragIconSize, fileDragIconSize
}

// setFileDragIcon shows pictures as a stack under the pointer of drag, which holds the first, on top, by its center.
func setFileDragIcon(drag uintptr, pictures []fileDragPicture, scale float64) {
	stack := gtkFixedNew()
	var width, height int32
	for i := len(pictures) - 1; i >= 0; i-- { // a later child is drawn over an earlier one
		var child uintptr
		child, width, height = pictures[i].widget(scale)
		gtkWidgetSetSizeRequest(child, width, height)
		gtkFixedPut(stack, child, float64(i*fileDragOffset), float64(i*fileDragOffset))
	}
	gtkDragIconSetChild(gtkDragIconGetForDrag(drag), stack)
	gdkDragSetHotspot(drag, width/2, height/2)
}

// The bindings of a file drag's icon.
var (
	gFileQueryInfo                  func(file uintptr, attributes *byte, flags uint32, cancellable, err uintptr) uintptr
	gFileInfoGetAttributeBoolean    func(info uintptr, name *byte) int32
	gFileInfoGetAttributeByteString func(info uintptr, name *byte) uintptr
	gFileInfoGetAttributeObject     func(info uintptr, name *byte) uintptr
	gtkImageNewFromGicon            func(icon uintptr) uintptr
	gtkImageNewFromIconName         func(name *byte) uintptr
	gtkImageSetPixelSize            func(image uintptr, size int32)
	gtkFixedNew                     func() uintptr
	gtkFixedPut                     func(fixed, child uintptr, x, y float64)
	gtkDragIconGetForDrag           func(drag uintptr) uintptr
	gtkDragIconSetChild             func(icon, child uintptr)
	gdkDragSetHotspot               func(drag uintptr, x, y int32)
)

func bindFileDragIcon() {
	gtk := func(fn any, name string) { purego.RegisterLibFunc(fn, gtkLib, name) }
	gtk(&gFileQueryInfo, "g_file_query_info")
	gtk(&gFileInfoGetAttributeBoolean, "g_file_info_get_attribute_boolean")
	gtk(&gFileInfoGetAttributeByteString, "g_file_info_get_attribute_byte_string")
	gtk(&gFileInfoGetAttributeObject, "g_file_info_get_attribute_object")
	gtk(&gtkImageNewFromGicon, "gtk_image_new_from_gicon")
	gtk(&gtkImageNewFromIconName, "gtk_image_new_from_icon_name")
	gtk(&gtkImageSetPixelSize, "gtk_image_set_pixel_size")
	gtk(&gtkFixedNew, "gtk_fixed_new")
	gtk(&gtkFixedPut, "gtk_fixed_put")
	gtk(&gtkDragIconGetForDrag, "gtk_drag_icon_get_for_drag")
	gtk(&gtkDragIconSetChild, "gtk_drag_icon_set_child")
	gtk(&gdkDragSetHotspot, "gdk_drag_set_hotspot")
}
