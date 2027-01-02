//go:build linux && !android

package linux

import (
	"bytes"
	"context"
	"os"
	"runtime"
	"slices"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// On-demand file drags on Linux: when a view sets Desktop.LoadDragFile,
// dragFilesOut offers a custom GdkContentProvider subclass (NsgoFileDragProvider)
// advertising text/uri-list. Neither X11 nor Wayland has a portable multi-file
// file-promise protocol for file managers (XdndDirectSave0 is X11-only,
// single-file, and dropped by GTK 4/Nautilus; org.freedesktop.portal.FileTransfer
// requires pre-opened file descriptors rather than pull-on-read callbacks).
// Deferring LoadDragFile to write_mime_type_async works on both X11 and Wayland:
// our own OnFileDrop views (GtkDropTarget without preload) and external targets
// that read text/uri-list on drop trigger LoadDragFile only once dropped, on a
// goroutine of its own, with GCancellable wired to ctx. Targets that preload
// text/uri-list during hover trigger it as soon as they request the MIME stream.

const (
	// GdkContentProviderClass has 1 signal, 7 vfuncs, and 8 padding pointers
	// following GObjectClass.
	gdkContentProviderClassSize   = objectClassSize + 16*8
	offContentProviderRefFormats  = objectClassSize + 3*8
	offContentProviderWriteAsync  = objectClassSize + 5*8
	offContentProviderWriteFinish = objectClassSize + 6*8

	gIOFailed       = 0  // G_IO_ERROR_FAILED
	gIONotSupported = 15 // G_IO_ERROR_NOT_SUPPORTED
)

type fileDragPromise struct {
	paths []string
	load  func(context.Context, string) error
}

var (
	fileDragProviderTypeOnce      sync.Once
	fileDragProviderType          uintptr
	parentFileDragProviderDispose uintptr

	fileDragProvidersMu sync.Mutex
	fileDragProviders   = map[uintptr]*fileDragPromise{}

	fileDragCancelsMu sync.Mutex
	fileDragCancels   = map[uintptr]context.CancelFunc{}
	lastFileDragCan   uintptr
)

func registerFileDragProviderType() uintptr {
	fileDragProviderTypeOnce.Do(func() {
		if gdkContentProviderGetType == nil || gTypeQueryFn == nil || gTypeRegisterStaticSimple == nil {
			return
		}
		base := gdkContentProviderGetType()
		if base == 0 {
			return
		}
		var layout gTypeQuery
		gTypeQueryFn(base, &layout)
		if layout.classSize != gdkContentProviderClassSize {
			return
		}
		fileDragProviderType = gTypeRegisterStaticSimple(
			base,
			cstr("NsgoFileDragProvider"),
			layout.classSize,
			cbFileDragProviderClassInit,
			layout.instanceSize,
			0,
			0,
		)
	})
	return fileDragProviderType
}

// newFileDragProvider returns a new GdkContentProvider that runs load for each
// path only when text/uri-list is requested. Falls back to fileListContent if
// GdkContentProviderClass has an unexpected layout.
func newFileDragProvider(paths []string, load func(context.Context, string) error) uintptr {
	typ := registerFileDragProviderType()
	if typ == 0 {
		return fileListContent(paths)
	}
	obj := gObjectNew(typ, nil)
	if obj == 0 {
		return fileListContent(paths)
	}
	fileDragProvidersMu.Lock()
	fileDragProviders[obj] = &fileDragPromise{
		paths: slices.Clone(paths),
		load:  load,
	}
	fileDragProvidersMu.Unlock()
	return obj
}

func fileDragProviderClassInit(class, _ uintptr) {
	parent := gTypeClassPeekParent(class)
	parentFileDragProviderDispose = *(*uintptr)(cPointer(parent + offDispose))
	setSlot(class, offDispose, cbFileDragProviderDispose)
	setSlot(class, offContentProviderRefFormats, cbFileDragProviderRefFormats)
	setSlot(class, offContentProviderWriteAsync, cbFileDragProviderWriteAsync)
	setSlot(class, offContentProviderWriteFinish, cbFileDragProviderWriteFinish)
}

func fileDragProviderDispose(obj uintptr) {
	fileDragProvidersMu.Lock()
	delete(fileDragProviders, obj)
	fileDragProvidersMu.Unlock()
	if parentFileDragProviderDispose != 0 {
		purego.SyscallN(parentFileDragProviderDispose, obj)
	}
}

func fileDragProviderRefFormats(_ uintptr) uintptr {
	mime := cstr("text/uri-list")
	formats := gdkContentFormatsNew(&mime, 1)
	runtime.KeepAlive(mime)
	return formats
}

func fileDragCancellableCallback(_, key uintptr) {
	fileDragCancelsMu.Lock()
	cancel := fileDragCancels[key]
	fileDragCancelsMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func loadDragFileLinux(ctx context.Context, path string, load func(context.Context, string) error) error {
	if load != nil {
		if err := load(ctx, path); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := os.Stat(path)
	return err
}

func fileDragProviderWriteAsync(provider, mimePtr, stream, _ uintptr, cancellable, callback, userData uintptr) {
	task := gTaskNew(provider, cancellable, callback, userData)
	fileDragProvidersMu.Lock()
	p := fileDragProviders[provider]
	fileDragProvidersMu.Unlock()
	if p == nil || goString(mimePtr) != "text/uri-list" {
		gTaskReturnNewErrorLiteral(task, gIOErrorQuark(), gIONotSupported, cstr("unsupported MIME type"))
		gObjectUnref(task)
		return
	}
	gObjectRef(stream)
	if cancellable != 0 {
		gObjectRef(cancellable)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var cancelKey, handlerID uintptr
	if cancellable != 0 {
		fileDragCancelsMu.Lock()
		lastFileDragCan++
		cancelKey = lastFileDragCan
		fileDragCancels[cancelKey] = cancel
		fileDragCancelsMu.Unlock()
		handlerID = gCancellableConnect(cancellable, cbFileDragCancellable, cancelKey, 0)
	}
	paths := p.paths
	load := p.load
	go func() {
		defer func() {
			if cancellable != 0 {
				if handlerID != 0 {
					gCancellableDisconnect(cancellable, handlerID)
				}
				fileDragCancelsMu.Lock()
				delete(fileDragCancels, cancelKey)
				fileDragCancelsMu.Unlock()
				gObjectUnref(cancellable)
			}
			cancel()
			gObjectUnref(stream)
			gObjectUnref(task)
		}()
		var buf bytes.Buffer
		for _, path := range paths {
			if ctx.Err() != nil {
				break
			}
			if err := loadDragFileLinux(ctx, path, load); err != nil {
				continue
			}
			if u := fileURL(path); u != "" {
				buf.WriteString(u)
				buf.WriteString("\r\n")
			}
		}
		if ctx.Err() != nil || (cancellable != 0 && gCancellableIsCancelled(cancellable) != 0) {
			if gTaskReturnErrorIfCancelled(task) == 0 {
				gTaskReturnNewErrorLiteral(task, gIOErrorQuark(), gIOCancelled, cstr("file drag cancelled"))
			}
			return
		}
		if buf.Len() == 0 {
			gTaskReturnNewErrorLiteral(task, gIOErrorQuark(), gIOFailed, cstr("no dragged files available"))
			return
		}
		data := buf.Bytes()
		var written uintptr
		var gerr uintptr
		ok := gOutputStreamWriteAll(stream, unsafe.Pointer(&data[0]), uintptr(len(data)), &written, cancellable, &gerr)
		runtime.KeepAlive(data)
		if ok == 0 {
			if gerr != 0 {
				gTaskReturnError(task, gerr)
			} else {
				gTaskReturnNewErrorLiteral(task, gIOErrorQuark(), gIOFailed, cstr("writing file list failed"))
			}
			return
		}
		gTaskReturnBoolean(task, 1)
	}()
}

func fileDragProviderWriteFinish(_, result, errPtr uintptr) int32 {
	return gTaskPropagateBoolean(result, errPtr)
}

var (
	gdkContentProviderGetType   func() uintptr
	gdkContentFormatsNew        func(**byte, uint32) uintptr
	gTaskNew                    func(source, cancellable, callback, userData uintptr) uintptr
	gTaskReturnBoolean          func(task uintptr, result int32)
	gTaskReturnError            func(task, gerr uintptr)
	gTaskReturnErrorIfCancelled func(task uintptr) int32
	gTaskReturnNewErrorLiteral  func(task uintptr, domain uint32, code int32, msg *byte)
	gTaskPropagateBoolean       func(task, errPtr uintptr) int32
	gOutputStreamWriteAll       func(stream uintptr, buf unsafe.Pointer, count uintptr, written *uintptr, cancellable uintptr, errPtr *uintptr) int32
	gCancellableConnect         func(cancellable, callback, data, destroy uintptr) uintptr
	gCancellableDisconnect      func(cancellable, handlerID uintptr)
	gCancellableIsCancelled     func(cancellable uintptr) int32

	cbFileDragProviderClassInit   uintptr
	cbFileDragProviderDispose     uintptr
	cbFileDragProviderRefFormats  uintptr
	cbFileDragProviderWriteAsync  uintptr
	cbFileDragProviderWriteFinish uintptr
	cbFileDragCancellable         uintptr
)

func bindFileDragPromise() {
	purego.RegisterLibFunc(&gdkContentProviderGetType, gtkLib, "gdk_content_provider_get_type")
	purego.RegisterLibFunc(&gdkContentFormatsNew, gtkLib, "gdk_content_formats_new")
	purego.RegisterLibFunc(&gTaskNew, gioLib, "g_task_new")
	purego.RegisterLibFunc(&gTaskReturnBoolean, gioLib, "g_task_return_boolean")
	purego.RegisterLibFunc(&gTaskReturnError, gioLib, "g_task_return_error")
	purego.RegisterLibFunc(&gTaskReturnErrorIfCancelled, gioLib, "g_task_return_error_if_cancelled")
	purego.RegisterLibFunc(&gTaskReturnNewErrorLiteral, gioLib, "g_task_return_new_error_literal")
	purego.RegisterLibFunc(&gTaskPropagateBoolean, gioLib, "g_task_propagate_boolean")
	purego.RegisterLibFunc(&gOutputStreamWriteAll, gioLib, "g_output_stream_write_all")
	purego.RegisterLibFunc(&gCancellableConnect, gioLib, "g_cancellable_connect")
	purego.RegisterLibFunc(&gCancellableDisconnect, gioLib, "g_cancellable_disconnect")
	purego.RegisterLibFunc(&gCancellableIsCancelled, gioLib, "g_cancellable_is_cancelled")

	cbFileDragProviderClassInit = newCallback(fileDragProviderClassInit)
	cbFileDragProviderDispose = newCallback(fileDragProviderDispose)
	cbFileDragProviderRefFormats = newCallback(fileDragProviderRefFormats)
	cbFileDragProviderWriteAsync = newCallback(fileDragProviderWriteAsync)
	cbFileDragProviderWriteFinish = newCallback(fileDragProviderWriteFinish)
	cbFileDragCancellable = newCallback(fileDragCancellableCallback)
}
