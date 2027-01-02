//go:build windows

package windows

import (
	"runtime"
	"slices"
	"time"
	"unsafe"
)

// The picture under the pointer as files are dragged out: the thumbnails Explorer keeps of them, or their types' icons, as a stack. SHDoDragDrop asks the window for it with the registered message ShellGetDragImage, and shows a picture of its own where the window has none.

const (
	// fileDragThumbSize is the longest side of a file's thumbnail under the pointer and fileDragIconSize the side of the icon of a file without one, in points.
	fileDragThumbSize = 96
	fileDragIconSize  = 48
	// fileDragStack is the most files shown, each fileDragOffset points right of and below the one over it.
	fileDragStack  = 5
	fileDragOffset = 4
	// fileDragImageWait bounds how long the drag waits for thumbnails the shell has yet to make: it starts with the icons of the files still missing then.
	fileDragImageWait = 150 * time.Millisecond

	shellItemImageFactoryGetImage = 3 // IShellItemImageFactory::GetImage
	siigbfIconOnly                = 0x4
	siigbfThumbnailOnly           = 0x8
)

var iidShellItemImageFactory = parseGUID("bcc18b79-ba16-442f-80c4-8a59c30c463b")

// shellGetDragImage is the message the shell asks a drag's window for its picture with (DI_GETDRAGIMAGE), lParam pointing to a SHDRAGIMAGE to fill.
var shellGetDragImage = func() uint32 {
	m, _, _ := registerWindowMessageW.Call(uintptr(unsafe.Pointer(wide("ShellGetDragImage"))))
	return uint32(m)
}()

// dragPicture is premultiplied BGRA pixels, top row first; the zero value is none.
type dragPicture struct {
	pix           []byte
	width, height int
}

// fileDragImage is the picture of a drag and the pixel of it under the pointer.
type fileDragImage struct {
	dragPicture
	hotX, hotY int
}

// readFileDragImage returns what shows the files at paths on a screen of scale, nil when the shell has no picture of the first in time.
func readFileDragImage(paths []string, scale float64) *fileDragImage {
	shown := paths[:min(len(paths), fileDragStack)]
	type read struct {
		file    int
		picture dragPicture
	}
	// The channel holds all a goroutine sends, so one the drag no longer waits for ends too.
	reads := make(chan read, 2*len(shown))
	go func() {
		defer close(reads)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		const apartmentThreaded = 2
		if hr, _, _ := coInitializeEx.Call(0, apartmentThreaded); failed(hr) {
			return
		}
		defer coUninitialize.Call()
		for _, kind := range []struct {
			flags uintptr
			size  float64
		}{{siigbfIconOnly, fileDragIconSize}, {siigbfThumbnailOnly, fileDragThumbSize}} {
			for i, path := range shown {
				if p := shellPicture(path, int(kind.size*scale+0.5), kind.flags); len(p.pix) > 0 {
					reads <- read{i, p}
				}
			}
		}
	}()
	pictures := make([]dragPicture, len(shown))
	late := time.NewTimer(fileDragImageWait)
	defer late.Stop()
	for {
		select {
		case r, ok := <-reads:
			if ok {
				pictures[r.file] = r.picture
				continue
			}
		case <-late.C:
		}
		return stackDragPictures(pictures, int(fileDragOffset*scale+0.5))
	}
}

// shellPicture returns the shell's picture of the file at path, at most edge pixels a side: its thumbnail or its icon, as flags (SIIGBF) ask.
func shellPicture(path string, edge int, flags uintptr) dragPicture {
	var factory *comObject
	if hr, _, _ := shCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(wide(path))), 0,
		uintptr(unsafe.Pointer(&iidShellItemImageFactory)), uintptr(unsafe.Pointer(&factory))); failed(hr) || factory == nil {
		return dragPicture{}
	}
	defer factory.release()
	var bitmap uintptr
	if hr := factory.callSize(shellItemImageFactoryGetImage, uint32(edge), uint32(edge), flags, uintptr(unsafe.Pointer(&bitmap))); failed(hr) || bitmap == 0 {
		return dragPicture{}
	}
	defer deleteObject.Call(bitmap)
	return bitmapPicture(bitmap)
}

// bitmapPicture reads a bitmap of the shell's, premultiplied where it has alpha and opaque where it has none.
func bitmapPicture(bitmap uintptr) dragPicture {
	var bm gdiBitmap
	if r, _, _ := getObjectW.Call(bitmap, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 || bm.Width <= 0 || bm.Height <= 0 {
		return dragPicture{}
	}
	p := dragPicture{pix: make([]byte, int(bm.Width)*int(bm.Height)*4), width: int(bm.Width), height: int(bm.Height)}
	bi := bitmapInfo{Width: bm.Width, Height: -bm.Height, Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi)) - 4
	dc, _, _ := createCompatibleDC.Call(0)
	defer deleteDC.Call(dc)
	if n, _, _ := getDIBits.Call(dc, bitmap, 0, uintptr(bm.Height), uintptr(unsafe.Pointer(&p.pix[0])), uintptr(unsafe.Pointer(&bi)), 0); n == 0 {
		return dragPicture{}
	}
	for i := 3; i < len(p.pix); i += 4 {
		if p.pix[i] != 0 {
			return p
		}
	}
	for i := 3; i < len(p.pix); i += 4 {
		p.pix[i] = 255
	}
	return p
}

// stackDragPictures lays pictures over each other, the first on top with the pointer at its center and each next one offset pixels further right and down, leaving out the empty ones. It returns nil without a first.
func stackDragPictures(pictures []dragPicture, offset int) *fileDragImage {
	if len(pictures) == 0 || len(pictures[0].pix) == 0 {
		return nil
	}
	img := &fileDragImage{hotX: pictures[0].width / 2, hotY: pictures[0].height / 2}
	for i, p := range pictures {
		if len(p.pix) > 0 {
			img.width, img.height = max(img.width, p.width+i*offset), max(img.height, p.height+i*offset)
		}
	}
	img.pix = make([]byte, img.width*img.height*4)
	for i, p := range slices.Backward(pictures) {
		for y := range p.height {
			from := p.pix[y*p.width*4:][:p.width*4]
			to := img.pix[((y+i*offset)*img.width+i*offset)*4:][:p.width*4]
			for x := 0; x < len(from); x += 4 {
				under := 255 - int(from[x+3])
				for c := range 4 {
					to[x+c] = byte(min(int(from[x+c])+(int(to[x+c])*under+127)/255, 255))
				}
			}
		}
	}
	return img
}

// dragImageBitmap makes the 32-bit bitmap the shell's drag helper takes p as, whose colors it premultiplies itself: premultiplied ones would come out too dark. It returns 0 on failure.
func (p dragPicture) dragImageBitmap() uintptr {
	if p.width <= 0 || p.height <= 0 || len(p.pix) < p.width*p.height*4 {
		return 0
	}
	bi := bitmapInfo{
		Width:    int32(p.width),
		Height:   -int32(p.height), // top-down 32-bit BGRA DIB
		Planes:   1,
		BitCount: 32,
	}
	bi.Size = uint32(unsafe.Sizeof(bi)) - 4
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		return 0
	}
	var bits unsafe.Pointer
	dib, _, _ := createDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	deleteDC.Call(dc)
	if dib == 0 || bits == nil {
		if dib != 0 {
			deleteObject.Call(dib)
		}
		return 0
	}
	pix := unsafe.Slice((*byte)(bits), p.width*p.height*4)
	for i := 0; i < len(pix); i += 4 {
		if a := int(p.pix[i+3]); a > 0 {
			for c := range 3 {
				pix[i+c] = byte(min((int(p.pix[i+c])*255+a/2)/a, 255))
			}
			pix[i+3] = byte(a)
		}
	}
	return dib
}

// answerDragImage fills the SHDRAGIMAGE at out with the picture of the files being dragged, whose bitmap the shell then owns, and reports whether there is one.
func (w *window) answerDragImage(out uintptr) bool {
	img := w.fileDragImage
	if img == nil || out == 0 {
		return false
	}
	dib := img.dragImageBitmap()
	if dib == 0 {
		return false
	}
	answer := shDragImage{
		SizeDragImage: size32{CX: int32(img.width), CY: int32(img.height)},
		PtOffset:      point{X: int32(img.hotX), Y: int32(img.hotY)},
		HBmpDragImage: dib,
		CrColorKey:    oleClrNone,
	}
	rtlMoveMemory.Call(out, uintptr(unsafe.Pointer(&answer)), unsafe.Sizeof(answer))
	return true
}
