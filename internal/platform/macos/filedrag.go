//go:build darwin && !ios

package macos

import (
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// Files dragged out of the app: a mouse drag on a view whose props carry DragFiles becomes an AppKit dragging session, where its pan would activate, with one NSDraggingItem per file, each an NSURL file URL (NSPasteboardTypeFileURL) shown by its Finder icon. The view's native NSView is the session's NSDraggingSource: it offers Copy and Link, and Move and Generic when DragFilesMove, and reports the operation the destination took when the session ends.

// NSDragOperation's bits.
const (
	nsDragOperationLink    = 2
	nsDragOperationGeneric = 4
	nsDragOperationMove    = 16
	nsDragOperationDelete  = 32
)

// fileDragIconSize is the side of each file's icon under the pointer, in points.
const fileDragIconSize = 32

// panView returns the nearest view from native up that follows pans or drags files or values out.
func panView(native objc.ID) *view {
	for n := native; n != 0; n = n.Send(selSuperview) {
		if v := views[n]; v != nil && v.native == n && (v.events.Has(driver.EventPan) || v.dragsFiles() || v.dragsValue()) {
			return v
		}
	}
	return nil
}

// dragsFiles reports whether a drag on v carries files out of the app now.
func (v *view) dragsFiles() bool { return driver.DragsFiles(v.events, v.viewProps()) }

// dragsValue reports whether a drag on v carries an application value now.
func (v *view) dragsValue() bool { return driver.DragsValue(v.viewProps()) }

// dragValueOut starts a dragging session carrying v's DragValue payload from
// the mouse drag event.
func (v *view) dragValueOut(event objc.ID) {
	props := v.viewProps()
	if props == nil || props.DragValue == nil || props.DragValue.Type == "" {
		return
	}
	raw := driver.EncodeDragValuePayload(*props.DragValue)
	if len(raw) == 0 {
		return
	}
	at := fromWindow(v.native, eventLocation(event))
	pbItem := objc.ID(apple.Class("NSPasteboardItem")).Send(selAlloc).Send(selInit)
	pbItem.Send(sel("setData:forType:"), apple.NSData(raw), apple.NSString(driver.DragValuePasteboardType))
	item := objc.ID(apple.Class("NSDraggingItem")).Send(selAlloc).Send(sel("initWithPasteboardWriter:"), pbItem)
	pbItem.Send(selRelease)
	// AppKit requires a non-nil image for a dragging item; use a 1x1 empty image.
	img := objc.ID(apple.Class("NSImage")).Send(selAlloc).Send(sel("initWithSize:"), apple.CGSize{Width: 1, Height: 1})
	item.Send(sel("setDraggingFrame:contents:"), apple.Rect(at.X, at.Y, 1, 1), img)
	img.Send(selRelease)
	items := objc.ID(apple.Class("NSArray")).Send(sel("arrayWithObject:"), item)
	item.Send(selRelease)
	v.draggingValue = true
	session := v.native.Send(sel("beginDraggingSessionWithItems:event:source:"), items, event, v.native)
	if session == 0 {
		v.draggingValue = false
		return
	}
	session.Send(sel("setAnimatesToStartingPositionsOnCancelOrFail:"), false)
}

// dragFilesOut starts a dragging session carrying v's files from the mouse drag event.
func (v *view) dragFilesOut(event objc.ID) {
	files := v.viewProps().DragFileList()
	at := fromWindow(v.native, eventLocation(event))
	items := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
	workspace := objc.ID(apple.Class("NSWorkspace")).Send(sel("sharedWorkspace"))
	for i, path := range files {
		url := objc.ID(apple.Class("NSURL")).Send(sel("fileURLWithPath:"), apple.NSString(path))
		item := objc.ID(apple.Class("NSDraggingItem")).Send(selAlloc).Send(sel("initWithPasteboardWriter:"), url)
		icon := workspace.Send(sel("iconForFile:"), apple.NSString(path))
		icon.Send(sel("setSize:"), apple.CGSize{Width: fileDragIconSize, Height: fileDragIconSize})
		// A few points apart, so several files show as a stack the session then gathers.
		off := float64(min(i, 4) * 4)
		item.Send(sel("setDraggingFrame:contents:"), apple.Rect(at.X-fileDragIconSize/2+off, at.Y-fileDragIconSize/2+off, fileDragIconSize, fileDragIconSize), icon)
		items.Send(sel("addObject:"), item)
		item.Send(selRelease)
	}
	v.draggingValue = false
	session := v.native.Send(sel("beginDraggingSessionWithItems:event:source:"), items, event, v.native)
	session.Send(sel("setAnimatesToStartingPositionsOnCancelOrFail:"), true)
}

// fileDragMethods are the NSDraggingSource methods of NSGo's views, for the sessions dragFilesOut starts.
func fileDragMethods() []objc.MethodDef {
	return []objc.MethodDef{
		{Cmd: sel("draggingSession:sourceOperationMaskForDraggingContext:"), Fn: fileDragMask},
		{Cmd: sel("draggingSession:endedAtPoint:operation:"), Fn: fileDragEnded},
	}
}

func fileDragMask(self objc.ID, _ objc.SEL, _ objc.ID, _ int) uint {
	if v := views[self]; v != nil && v.draggingValue {
		mask := uint(nsDragOperationCopy)
		if v.viewProps().DragValueMove {
			mask |= nsDragOperationMove | nsDragOperationGeneric
		}
		return mask
	}
	mask := uint(nsDragOperationCopy | nsDragOperationLink)
	if v := views[self]; v != nil && v.viewProps().DragFilesMove {
		mask |= nsDragOperationMove | nsDragOperationGeneric
	}
	return mask
}

func fileDragEnded(self objc.ID, _ objc.SEL, _ objc.ID, _ apple.CGPoint, op uint) {
	v := views[self]
	if v == nil || v.native != self || v.surface == nil {
		return
	}
	isValue := v.draggingValue
	v.draggingValue = false
	// The session took the mouse's release, which ends the touch the press began.
	const leftMouseUp = 2 // NSEventTypeLeftMouseUp
	nsApp := objc.ID(apple.Class("NSApplication")).Send(sel("sharedApplication"))
	if up := nsApp.Send(sel("currentEvent")); up != 0 && objc.Send[int](up, sel("type")) == leftMouseUp {
		v.surface.touch(up, func(s *surface, p driver.Point) (driver.Event, bool) { return s.fingerUp(p) })
	}
	kind := driver.EventDragFilesEnd
	if isValue {
		kind = driver.EventDragValueEnd
	}
	v.surface.engine.Dispatch(driver.Event{Kind: kind, ID: v.id, Index: dragOperation(op)})
}

// dragOperation is the driver's DragOperation for the NSDragOperation a destination took.
func dragOperation(op uint) int {
	switch {
	case op&nsDragOperationCopy != 0:
		return driver.DragOperationCopy
	case op&(nsDragOperationMove|nsDragOperationGeneric|nsDragOperationDelete) != 0:
		return driver.DragOperationMove
	case op&nsDragOperationLink != 0:
		return driver.DragOperationLink
	}
	return driver.DragOperationNone
}
