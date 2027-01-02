//go:build darwin && !ios

package macos

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// Files dragged out of the app: a mouse drag on a view whose props carry DragFiles becomes an AppKit dragging session, where its pan would activate, with one NSDraggingItem per file, shown by its Finder icon. Without LoadDragFile, each item writes an NSURL file URL (NSPasteboardTypeFileURL) and offers Copy and Link, and Move and Generic when DragFilesMove. With LoadDragFile, each item writes an NSFilePromiseProvider whose delegate runs LoadDragFile on a goroutine of its own only once a destination asks for the file, offering Copy, and Move and Generic when DragFilesMove. The view's native NSView is the session's NSDraggingSource and reports the operation the destination took when the session ends.

// NSDragOperation's bits (nsDragOperationCopy is in permissionguide.go).
const (
	nsDragOperationLink    = 2
	nsDragOperationGeneric = 4
	nsDragOperationMove    = 16
	nsDragOperationDelete  = 32
)

// fileDragIconSize is the side of each file's icon under the pointer, in points.
const fileDragIconSize = 32

type macFilePromise struct {
	path string
	load func(context.Context, string) error
}

type macFileDragSession struct {
	paths []string
	load  func(context.Context, string) error
}

var (
	filePromiseDelegateOnce  sync.Once
	filePromiseDelegateClass objc.Class
	filePromiseQueueOnce     sync.Once
	filePromiseQueue         objc.ID

	macFilePromisesMu sync.Mutex
	macFilePromises   = map[objc.ID]*macFilePromise{}

	// Main-thread-only map from draggingSource NSView to its active LoadDragFile session.
	activeMacFileDrags = map[objc.ID]*macFileDragSession{}
)

func macFilePromiseOperationQueue() objc.ID {
	filePromiseQueueOnce.Do(func() {
		filePromiseQueue = objc.ID(apple.Class("NSOperationQueue")).Send(selNew)
	})
	return filePromiseQueue
}

func nsFilePromiseDelegateClass() objc.Class {
	filePromiseDelegateOnce.Do(func() {
		var protocols []*objc.Protocol
		if proto := objc.GetProtocol("NSFilePromiseProviderDelegate"); proto != nil {
			protocols = append(protocols, proto)
		}
		filePromiseDelegateClass = register("NsgoFilePromiseDelegate", apple.Class("NSObject"), protocols, []objc.MethodDef{
			{Cmd: sel("filePromiseProvider:fileNameForType:"), Fn: filePromiseFileName},
			{Cmd: sel("filePromiseProvider:writePromiseToURL:completionHandler:"), Fn: filePromiseWriteToURL},
			{Cmd: sel("operationQueueForFilePromiseProvider:"), Fn: filePromiseOperationQueue},
			{Cmd: sel("dealloc"), Fn: filePromiseDelegateDealloc},
		})
	})
	return filePromiseDelegateClass
}

func lookupMacFilePromise(delegate objc.ID) *macFilePromise {
	macFilePromisesMu.Lock()
	p := macFilePromises[delegate]
	macFilePromisesMu.Unlock()
	return p
}

func filePromiseFileName(self objc.ID, _ objc.SEL, _ objc.ID, _ objc.ID) objc.ID {
	p := lookupMacFilePromise(self)
	if p == nil {
		return apple.NSString("")
	}
	return apple.NSString(filepath.Base(p.path))
}

func filePromiseOperationQueue(_ objc.ID, _ objc.SEL, _ objc.ID) objc.ID {
	return macFilePromiseOperationQueue()
}

func filePromiseDelegateDealloc(self objc.ID, cmd objc.SEL) {
	macFilePromisesMu.Lock()
	delete(macFilePromises, self)
	macFilePromisesMu.Unlock()
	apple.Super(self, cmd)
}

func filePromiseWriteToURL(self objc.ID, _ objc.SEL, _ objc.ID, url, handler objc.ID) {
	if handler == 0 {
		return
	}
	handler = handler.Send(sel("copy"))
	if url != 0 {
		url = url.Send(sel("retain"))
	}
	p := lookupMacFilePromise(self)
	ctx, cancel := context.WithCancel(context.Background())
	if progress := objc.ID(apple.Class("NSProgress")).Send(sel("currentProgress")); progress != 0 && progress.Send(sel("cancellationHandler")) == 0 {
		cancelled := objcblock.New(func(objc.Block) { cancel() })
		progress.Send(sel("setCancellationHandler:"), cancelled)
		cancelled.Release()
	}
	go func() {
		defer cancel()
		var err error
		if p == nil {
			err = errors.New("file promise no longer available")
		} else if url == 0 {
			err = errors.New("file promise has no destination URL")
		} else {
			var destPath string
			apple.WithPool(func() {
				destPath = apple.GoString(url.Send(sel("path")))
			})
			if destPath == "" {
				err = errors.New("file promise destination has no path")
			} else {
				err = fulfillPromisedFile(ctx, p.path, destPath, p.load)
			}
		}
		apple.WithPool(func() {
			var failure objc.ID
			if err != nil {
				details := objc.ID(apple.Class("NSDictionary")).Send(sel("dictionaryWithObject:forKey:"),
					apple.NSString(err.Error()), apple.NSString("NSLocalizedDescription"))
				failure = objc.ID(apple.Class("NSError")).Send(sel("errorWithDomain:code:userInfo:"),
					apple.NSString("NSGoDragFile"), 1, details)
			}
			apple.CallBlock(handler, uintptr(failure))
			handler.Send(selRelease)
			if url != 0 {
				url.Send(selRelease)
			}
		})
	}()
}

// fulfillPromisedFile runs load to write src, checks that src exists, and copies it to dst.
func fulfillPromisedFile(ctx context.Context, src, dst string, load func(context.Context, string) error) error {
	if load != nil {
		if err := load(ctx, src); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if filepath.Clean(src) == filepath.Clean(dst) {
		return nil
	}
	return copyPromisedPath(ctx, src, dst, info)
}

func copyPromisedPath(ctx context.Context, src, dst string, info os.FileInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if info.IsDir() {
		if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			childSrc := filepath.Join(src, entry.Name())
			childDst := filepath.Join(dst, entry.Name())
			childInfo, err := os.Stat(childSrc)
			if err != nil {
				return err
			}
			if err := copyPromisedPath(ctx, childSrc, childDst, childInfo); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	buf := make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			out.Close()
			_ = os.Remove(dst)
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				_ = os.Remove(dst)
				return werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			_ = os.Remove(dst)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

// dragFileType returns the Uniform Type Identifier for the file at path:
// public.folder for an existing directory, the concrete type named by its
// extension when known, or public.data.
func dragFileType(path string) string {
	const data = "public.data"
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return "public.folder"
	}
	if t := apple.SaveType(filepath.Base(path)); t != 0 && !objc.Send[bool](t, sel("isDynamic")) {
		if id := apple.GoString(t.Send(sel("identifier"))); id != "" {
			return id
		}
	}
	return data
}

// newFilePromiseProvider returns a retained NSFilePromiseProvider for path whose
// delegate loads the file on demand using load. The caller releases it.
func newFilePromiseProvider(path string, load func(context.Context, string) error) objc.ID {
	delegate := objc.ID(nsFilePromiseDelegateClass()).Send(selAlloc).Send(selInit)
	macFilePromisesMu.Lock()
	macFilePromises[delegate] = &macFilePromise{path: path, load: load}
	macFilePromisesMu.Unlock()
	provider := objc.ID(apple.Class("NSFilePromiseProvider")).Send(selAlloc).Send(
		sel("initWithFileType:delegate:"), apple.NSString(dragFileType(path)), delegate)
	// NSFilePromiseProvider holds delegate weakly; userInfo retains it for the provider's life.
	provider.Send(sel("setUserInfo:"), delegate)
	delegate.Send(selRelease)
	return provider
}

func fileDragIcon(workspace objc.ID, path string, promised bool) objc.ID {
	if promised {
		if _, err := os.Stat(path); err != nil {
			if ut := apple.UTType().Send(sel("typeWithIdentifier:"), apple.NSString(dragFileType(path))); ut != 0 {
				if icon := workspace.Send(sel("iconForContentType:"), ut); icon != 0 {
					return icon
				}
			}
		}
	}
	return workspace.Send(sel("iconForFile:"), apple.NSString(path))
}

// panView returns the nearest view from native up that follows pans or drags files out.
func panView(native objc.ID) *view {
	for n := native; n != 0; n = n.Send(selSuperview) {
		if v := views[n]; v != nil && v.native == n && (v.events.Has(driver.EventPan) || v.dragsFiles()) {
			return v
		}
	}
	return nil
}

// dragsFiles reports whether a drag on v carries files out of the app now.
func (v *view) dragsFiles() bool { return driver.DragsFiles(v.events, v.viewProps()) }

// dragFilesOut starts a dragging session carrying v's files from the mouse drag event.
func (v *view) dragFilesOut(event objc.ID) {
	props := v.viewProps()
	files := props.DragFileList()
	load := props.LoadDragFile
	at := fromWindow(v.native, eventLocation(event))
	items := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
	workspace := objc.ID(apple.Class("NSWorkspace")).Send(sel("sharedWorkspace"))
	for i, path := range files {
		var item objc.ID
		if load != nil {
			provider := newFilePromiseProvider(path, *load)
			item = objc.ID(apple.Class("NSDraggingItem")).Send(selAlloc).Send(sel("initWithPasteboardWriter:"), provider)
			provider.Send(selRelease)
		} else {
			url := objc.ID(apple.Class("NSURL")).Send(sel("fileURLWithPath:"), apple.NSString(path))
			item = objc.ID(apple.Class("NSDraggingItem")).Send(selAlloc).Send(sel("initWithPasteboardWriter:"), url)
		}
		icon := fileDragIcon(workspace, path, load != nil)
		icon.Send(sel("setSize:"), apple.CGSize{Width: fileDragIconSize, Height: fileDragIconSize})
		// A few points apart, so several files show as a stack the session then gathers.
		off := float64(min(i, 4) * 4)
		item.Send(sel("setDraggingFrame:contents:"), apple.Rect(at.X-fileDragIconSize/2+off, at.Y-fileDragIconSize/2+off, fileDragIconSize, fileDragIconSize), icon)
		items.Send(sel("addObject:"), item)
		item.Send(selRelease)
	}
	if load != nil {
		activeMacFileDrags[v.native] = &macFileDragSession{paths: append([]string(nil), files...), load: *load}
	} else {
		delete(activeMacFileDrags, v.native)
	}
	session := v.native.Send(sel("beginDraggingSessionWithItems:event:source:"), items, event, v.native)
	if session == 0 {
		delete(activeMacFileDrags, v.native)
		return
	}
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
	v := views[self]
	mask := uint(nsDragOperationCopy)
	if v == nil || v.viewProps().LoadDragFile == nil {
		mask |= nsDragOperationLink
	}
	if v != nil && v.viewProps().DragFilesMove {
		mask |= nsDragOperationMove | nsDragOperationGeneric
	}
	return mask
}

func fileDragEnded(self objc.ID, _ objc.SEL, _ objc.ID, point apple.CGPoint, op uint) {
	delete(activeMacFileDrags, self)
	v := views[self]
	if v == nil || v.native != self || v.surface == nil {
		return
	}
	s := v.surface
	// The session took the mouse's release, which ends the touch the press began and the left button the press reported.
	const leftMouseUp = 2 // NSEventTypeLeftMouseUp
	nsApp := objc.ID(apple.Class("NSApplication")).Send(sel("sharedApplication"))
	up := nsApp.Send(sel("currentEvent"))
	loc := apple.CGPoint{}
	var mods driver.Modifiers
	if up != 0 {
		mods = apple.Modifiers(objc.Send[uint](up, sel("modifierFlags")))
	}
	if up != 0 && objc.Send[int](up, sel("type")) == leftMouseUp {
		loc = eventLocation(up)
		s.touch(up, func(s *surface, p driver.Point) (driver.Event, bool) { return s.fingerUp(p) })
	} else {
		// The drag ended at point, in screen coordinates, as a cancelled drag does before the button's release.
		w := s.window
		if w == 0 {
			w = self.Send(selWindow)
		}
		if w != 0 {
			loc = objc.Send[apple.CGPoint](w, sel("convertPointFromScreen:"), point)
		}
	}
	prevDevice := s.device
	s.device = released(eventDevice(up))
	s.releaseMouseButtonAfterDrag(loc, mods)
	s.device = prevDevice
	s.engine.Dispatch(driver.Event{Kind: driver.EventDragFilesEnd, ID: v.id, Index: dragOperation(op)})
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
