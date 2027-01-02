//go:build linux && !android

package linux

import (
	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// fileDragOut is a drag of files out of the window: a press on a view offering DragFiles that moves as far as the view's PanActivation asks, where a pan would begin, starts a GdkDrag carrying a GdkFileList (or an on-demand text/uri-list GdkContentProvider when LoadDragFile is set) under the files' thumbnails (filedragicon.go). Once the drag ends, the view receives EventDragFilesEnd with the operation the destination took. It is kept in activeFileDrags rather than on the window, which may close while the drag runs.
type fileDragOut struct {
	w    *window // nil once the window closed
	v    *view
	drag uintptr // the GdkDrag, with a reference of its own
	done bool    // GTK was told that the drop is over
}

// activeFileDrags are the drags of files in progress by the key their signals carry, on the main thread.
var (
	activeFileDrags = map[uintptr]*fileDragOut{}
	lastFileDrag    uintptr
)

// dragsFiles reports whether a drag on v carries files out of the app now.
func (v *view) dragsFiles() bool { return driver.DragsFiles(v.events, v.viewProps()) }

// fileDragActions are the GDK actions a drag of v's files offers.
func (v *view) fileDragActions() uint32 {
	props := v.viewProps()
	actions := uint32(gdkActionCopy)
	if props.LoadDragFile == nil {
		actions |= gdkActionLink
	}
	if props.DragFilesMove {
		actions |= gdkActionMove
	}
	return actions
}

// fileListContent returns a new GdkContentProvider for the files at paths.
func fileListContent(paths []string) uintptr {
	files := make([]uintptr, len(paths))
	for i, path := range paths {
		files[i] = gFileNewForPath(cstr(path))
	}
	defer func() {
		for _, f := range files {
			gObjectUnref(f)
		}
	}()
	var value gValue
	gValueInit(&value, gdkFileListGetType())
	gValueTakeBoxed(&value, gdkFileListNewFromArray(&files[0], uintptr(len(files))))
	defer gValueUnset(&value)
	return gdkContentProviderNewForValue(&value)
}

// dragFilesOut drags v's files out of the app with the press gesture follows, which went down at from and is at at. A drag GDK cannot start ends at once.
func (w *window) dragFilesOut(v *view, gesture uintptr, from, at driver.Point) {
	w.endPress(at)
	w.touch(w.fingers.Up(at))
	w.mouseTouchUp(at)

	paths := v.viewProps().DragFileList()
	var surface, device uintptr
	if native := gtkWidgetGetNative(w.surface); native != 0 {
		surface = gtkNativeGetSurface(native)
	}
	if surface != 0 {
		if device = gtkGestureGetDevice(gesture); device == 0 {
			device = w.dragPointerDevice(surface)
		}
	}
	var drag uintptr
	if device != 0 {
		var content uintptr
		if load := v.viewProps().LoadDragFile; load != nil {
			content = newFileDragProvider(paths, *load)
		} else {
			content = fileListContent(paths)
		}
		drag = gdkDragBegin(surface, device, content, v.fileDragActions(), float64(from.X-at.X), float64(from.Y-at.Y))
		gObjectUnref(content)
	}
	d := &fileDragOut{w: w, v: v, drag: drag}
	if drag == 0 {
		d.finish(driver.DragOperationNone)

		return
	}
	lastFileDrag++
	key := lastFileDrag
	activeFileDrags[key] = d
	gSignalConnect(drag, "drop-performed", cbFileDragDropped, key)
	gSignalConnect(drag, "dnd-finished", cbFileDragFinished, key)
	gSignalConnect(drag, "cancel", cbFileDragCancel, key)
	w.showFileDragIcon(key, paths)
}

// clearDragOut forgets the window in the drags it started, which GTK ends by itself.
func (w *window) clearDragOut() {
	for _, d := range activeFileDrags {
		if d.w == w {
			d.w, d.v = nil, nil
		}
	}
}

// dropDone tells GTK that the drop is over, whose icon then vanishes, or returns to where the drag began when nothing took it.
func (d *fileDragOut) dropDone(taken bool) {
	if !d.done && d.drag != 0 {
		d.done = true
		gdkDragDropDone(d.drag, boolInt(taken))
	}
}

// finish tells the view whose files were dragged that the destination did op with them.
func (d *fileDragOut) finish(op int) {
	w, v := d.w, d.v
	d.w, d.v = nil, nil
	if w == nil {
		return
	}
	w.releaseTaken(w.lastPointer) // the drag kept the button's release from the window
	if v.deleted {
		return
	}
	w.engine.Dispatch(driver.Event{Kind: driver.EventDragFilesEnd, ID: v.id, Index: op})
}

// endFileDrag ends the drag key names with op.
func endFileDrag(key uintptr, op int) {
	d := activeFileDrags[key]
	if d == nil {
		return
	}
	delete(activeFileDrags, key)
	d.dropDone(op != driver.DragOperationNone)
	d.finish(op)
	gObjectUnref(d.drag)
}

func fileDragDroppedCallback(drag, key uintptr) {
	if d := activeFileDrags[key]; d != nil {
		d.dropDone(true)
	}
}

func fileDragFinishedCallback(drag, key uintptr) {
	endFileDrag(key, gdkActionToDriverOp(gdkDragGetSelectedAction(drag)))
}

func fileDragCancelCallback(drag uintptr, reason int32, key uintptr) {
	endFileDrag(key, driver.DragOperationNone)
}

// GDK's drag action flags.
const (
	gdkActionMove = 2 // GDK_ACTION_MOVE
	gdkActionLink = 4 // GDK_ACTION_LINK
)

// The bindings of drags out of the app.
var (
	gdkDragGetSelectedAction              func(uintptr) uint32
	gdkContentProviderNewForValue         func(*gValue) uintptr
	cbFileDragDropped, cbFileDragFinished uintptr
	cbFileDragCancel                      uintptr
)

// bindFileDrag registers the bindings of drags out of the app; bind calls it.
func bindFileDrag() {
	gtk := func(fn any, name string) { purego.RegisterLibFunc(fn, gtkLib, name) }
	gtk(&gdkDragGetSelectedAction, "gdk_drag_get_selected_action")
	bindSyscall(&gdkContentProviderNewForValue, gtkLib, "gdk_content_provider_new_for_value")
	bindFileDragIcon()
	bindFileDragPromise()
	cbFileDragDropped = newCallback(fileDragDroppedCallback)
	cbFileDragFinished = newCallback(fileDragFinishedCallback)
	cbFileDragCancel = newCallback(fileDragCancelCallback)
}
