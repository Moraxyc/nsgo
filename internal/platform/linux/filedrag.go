//go:build linux && !android

package linux

import (
	"bytes"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type dragOutKind uint8

const (
	dragOutNone dragOutKind = iota
	dragOutFiles
	dragOutValue
)

// activeValueDrags maps an in-process GdkDrag handle to the DragValue snapshot
// it carries (main thread only), so a target window in the same process can
// deliver drops synchronously without waiting for an async stream round-trip
// while still advertising the real MIME bytes through GdkContentProvider for
// X11 XDND and Wayland wl_data_device.
var activeValueDrags = map[uintptr]driver.DragValue{}

// fileDragOut follows files and application values dragged out of the window:
// the surface's GtkDragSource starts a drag where a press on a view offering
// DragFiles or DragValue moves past GTK's drag threshold. Files carry a
// GdkFileList (Copy, Link, and Move when DragFilesMove); application values
// carry raw bytes under driver.EncodeDragValueMIME(Type) (Copy, and Move when
// DragValueMove). Once the drag ends, the view receives EventDragFilesEnd or
// EventDragValueEnd with the operation the destination took.
type fileDragOut struct {
	from      *view            // the view a press would drag files or a value out of, set as it goes down
	dragging  *view            // the view whose files or value are being dragged
	kind      dragOutKind      // files or value
	value     driver.DragValue // snapshot of the value being dragged
	drag      uintptr          // active GdkDrag handle registered in activeValueDrags
	cancelled bool             // the drag in progress was cancelled
}

// dragsFiles reports whether a drag on v carries files out of the app now.
func (v *view) dragsFiles() bool { return driver.DragsFiles(v.events, &v.props) }

// dragsValue reports whether a drag on v carries an application value now.
func (v *view) dragsValue() bool { return driver.DragsValue(&v.props) }

// setupFileDrag adds the surface's drag source, which prepares a drag only from
// a view offering files or an application value.
func (w *window) setupFileDrag() {
	source := gtkDragSourceNew()
	gtkGestureSingleSetButton(source, 1)
	gSignalConnect(source, "prepare", cbFileDragPrepare, w.handle)
	gSignalConnect(source, "drag-begin", cbFileDragBegin, w.handle)
	gSignalConnect(source, "drag-cancel", cbFileDragCancel, w.handle)
	gSignalConnect(source, "drag-end", cbFileDragEnd, w.handle)
	gtkWidgetAddController(w.surface, source)
}

// prepareFileDrag returns the content a drag from the press's view carries, 0
// when it drags neither files nor a value: the press then stays a press or a
// pan.
func (w *window) prepareFileDrag(source uintptr, at driver.Point) uintptr {
	v := w.dragOut.from
	w.dragOut.from = nil
	if v == nil || v.deleted {
		return 0
	}
	switch {
	case v.dragsFiles():
		return w.prepareFilesContent(source, v, at)
	case v.dragsValue():
		return w.prepareValueContent(source, v, at)
	default:
		return 0
	}
}

func (w *window) prepareFilesContent(source uintptr, v *view, at driver.Point) uintptr {
	var files []uintptr
	for _, path := range v.props.DragFileList() {
		files = append(files, gFileNewForPath(cstr(path)))
	}
	defer func() {
		for _, f := range files {
			gObjectUnref(f)
		}
	}()
	var value gValue
	gValueInit(&value, gdkFileListGetType())
	gValueTakeBoxed(&value, gdkFileListNewFromArray(&files[0], uintptr(len(files))))
	content := gdkContentProviderNewForValue(&value)
	gValueUnset(&value)
	actions := uint32(gdkActionCopy | gdkActionLink)
	if v.props.DragFilesMove {
		actions |= gdkActionMove
	}
	gtkDragSourceSetActions(source, actions)
	w.takeDragPress(at)
	w.dragOut.dragging = v
	w.dragOut.kind = dragOutFiles
	w.dragOut.value = driver.DragValue{}
	w.dragOut.drag = 0
	w.dragOut.cancelled = false
	return content
}

func (w *window) prepareValueContent(source uintptr, v *view, at driver.Point) uintptr {
	val := driver.DragValue{
		Type: v.props.DragValue.Type,
		Data: bytes.Clone(v.props.DragValue.Data),
	}
	mime := driver.EncodeDragValueMIME(val.Type)
	if mime == "" {
		return 0
	}
	var ptr unsafe.Pointer
	if len(val.Data) > 0 {
		ptr = unsafe.Pointer(&val.Data[0])
	}
	gb := gBytesNew(ptr, uintptr(len(val.Data)))
	runtime.KeepAlive(val.Data)
	content := gdkContentProviderNewForBytes(cstr(mime), gb)
	gBytesUnref(gb)
	if content == 0 {
		return 0
	}
	actions := uint32(gdkActionCopy)
	if v.props.DragValueMove {
		actions |= gdkActionMove
	}
	gtkDragSourceSetActions(source, actions)
	w.takeDragPress(at)
	w.dragOut.dragging = v
	w.dragOut.kind = dragOutValue
	w.dragOut.value = val
	w.dragOut.drag = 0
	w.dragOut.cancelled = false
	return content
}

// takeDragPress ends any press, long press, touch or held mouse button state
// on the source window when a native drag claims the pointer.
func (w *window) takeDragPress(at driver.Point) {
	w.cancelLongPress()
	if w.pressedDown {
		w.pressedDown = false
		w.pressEdge(driver.EventPressUp, at)
	}
	w.pressConsumed = true
	w.touch(w.fingers.Up(at))
	w.mouseTouchUp(at)
	w.releaseMouseButtons()
}

func (w *window) beginFileDrag(drag uintptr) {
	if w.dragOut.kind == dragOutValue && drag != 0 {
		w.dragOut.drag = drag
		activeValueDrags[drag] = w.dragOut.value
	}
}

// clearDragOut removes any in-process drag snapshot owned by w during shutdown
// so closing the source window mid-drag never leaks an activeValueDrags entry.
func (w *window) clearDragOut() {
	if w.dragOut.drag != 0 {
		delete(activeValueDrags, w.dragOut.drag)
	}
	w.dragOut = fileDragOut{}
}

// endFileDrag tells the view whose files or value were dragged what the
// destination did with them.
func (w *window) endFileDrag(drag uintptr) {
	v := w.dragOut.dragging
	kind := w.dragOut.kind
	cancelled := w.dragOut.cancelled
	if drag != 0 {
		delete(activeValueDrags, drag)
	}
	if w.dragOut.drag != 0 {
		delete(activeValueDrags, w.dragOut.drag)
	}
	w.dragOut.dragging = nil
	w.dragOut.kind = dragOutNone
	w.dragOut.value = driver.DragValue{}
	w.dragOut.drag = 0
	w.dragOut.cancelled = false
	if v == nil || v.deleted {
		return
	}
	op := driver.DragOperationNone
	if !cancelled && drag != 0 {
		switch action := gdkDragGetSelectedAction(drag); {
		case action&gdkActionMove != 0:
			op = driver.DragOperationMove
		case action&gdkActionCopy != 0:
			op = driver.DragOperationCopy
		case action&gdkActionLink != 0:
			op = driver.DragOperationLink
		}
	}
	switch kind {
	case dragOutFiles:
		w.engine.Dispatch(driver.Event{Kind: driver.EventDragFilesEnd, ID: v.id, Index: op})
	case dragOutValue:
		w.engine.Dispatch(driver.Event{Kind: driver.EventDragValueEnd, ID: v.id, Index: op})
	}
}

func fileDragPrepareCallback(source uintptr, x, y float64, data uintptr) uintptr {
	w := windowOf(data)
	if w == nil || w.closing.Load() || w.ignoreTestInput() {
		return 0
	}
	return w.prepareFileDrag(source, driver.Point{X: driver.Points(x), Y: driver.Points(y)})
}

func fileDragBeginCallback(source, drag uintptr, data uintptr) {
	if w := windowOf(data); w != nil && !w.closing.Load() {
		w.beginFileDrag(drag)
	}
}

func fileDragCancelCallback(source, drag uintptr, reason int32, data uintptr) int32 {
	if w := windowOf(data); w != nil {
		w.dragOut.cancelled = true
	}
	return 0
}

func fileDragEndCallback(source, drag uintptr, deleteData int32, data uintptr) {
	if w := windowOf(data); w != nil {
		w.endFileDrag(drag)
		return
	}
	if drag != 0 {
		delete(activeValueDrags, drag)
	}
}

// GDK's other drag actions.
const (
	gdkActionMove = 2 // GDK_ACTION_MOVE
	gdkActionLink = 4 // GDK_ACTION_LINK
)

// The bindings of drags out of the app.
var (
	gtkDragSourceNew                                                    func() uintptr
	gtkDragSourceSetActions                                             func(uintptr, uint32)
	gdkDragGetSelectedAction                                            func(uintptr) uint32
	gdkContentProviderNewForValue                                       func(*gValue) uintptr
	cbFileDragPrepare, cbFileDragBegin, cbFileDragCancel, cbFileDragEnd uintptr
)

// bindFileDrag registers the bindings of drags out of the app; bind calls it.
func bindFileDrag() {
	gtk := func(fn any, name string) { purego.RegisterLibFunc(fn, gtkLib, name) }
	gtk(&gtkDragSourceNew, "gtk_drag_source_new")
	gtk(&gtkDragSourceSetActions, "gtk_drag_source_set_actions")
	gtk(&gdkDragGetSelectedAction, "gdk_drag_get_selected_action")
	bindSyscall(&gdkContentProviderNewForValue, gtkLib, "gdk_content_provider_new_for_value")
	cbFileDragPrepare = newCallback(fileDragPrepareCallback)
	cbFileDragBegin = newCallback(fileDragBeginCallback)
	cbFileDragCancel = newCallback(fileDragCancelCallback)
	cbFileDragEnd = newCallback(fileDragEndCallback)
}
