//go:build ios

package ios

import (
	"context"
	"os"
	"path/filepath"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// Files dragged out of the app: a view whose props carry DragFiles holds the UIDragInteraction of viewdrag.go, whose session then carries one UIDragItem per file and may leave the app. Each item's NSItemProvider only promises the file: UIKit asks for it once a destination takes the drop, which is when LoadDragFile writes it, and hands the other app a copy. EventDragFilesEnd reports the operation the destination took as the session ends, which is before the files are loaded.

// UIDropOperation values.
const (
	dropOperationCancel    = 0
	dropOperationForbidden = 1
	dropOperationCopy      = 2
	dropOperationMove      = 3
)

// dragsFiles reports whether a drag on v carries files out of the app now.
func (v *view) dragsFiles() bool { return driver.DragsFiles(v.events, v.viewProps()) }

// dragFileItems returns the UIDragItems of v's files.
func (v *view) dragFileItems() objc.ID {
	items := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
	for _, path := range v.viewProps().DragFileList() {
		provider := fileDragProvider(path, v.viewProps().LoadDragFile)
		item := objc.ID(apple.Class("UIDragItem")).Send(selAlloc).Send(sel("initWithItemProvider:"), provider)
		provider.Send(selRelease)
		items.Send(sel("addObject:"), item)
		item.Send(selRelease)
	}
	return items
}

// fileDragProvider returns a new NSItemProvider for the file at path, which load, when not nil, writes before each destination reads it. The caller releases it.
func fileDragProvider(path string, load *func(context.Context, string) error) objc.ID {
	provider := objc.ID(apple.Class("NSItemProvider")).Send(selNew)
	provider.Send(sel("setSuggestedName:"), apple.NSString(filepath.Base(path)))
	handler := objcblock.New(func(_ objc.Block, completion objc.ID) objc.ID {
		completion = completion.Send(sel("copy"))
		ctx, cancel := context.WithCancel(context.Background())
		progress := objc.ID(apple.Class("NSProgress")).Send(sel("progressWithTotalUnitCount:"), int64(1))
		cancelled := objcblock.New(func(objc.Block) { cancel() })
		progress.Send(sel("setCancellationHandler:"), cancelled)
		cancelled.Release()
		progress.Send(sel("retain"))
		go func() {
			defer cancel()
			err := loadDragFile(ctx, path, load)
			apple.WithPool(func() {
				var url, failure objc.ID
				if err == nil {
					url = objc.ID(apple.Class("NSURL")).Send(sel("fileURLWithPath:"), apple.NSString(path))
				} else {
					details := objc.ID(apple.Class("NSDictionary")).Send(sel("dictionaryWithObject:forKey:"), apple.NSString(err.Error()), apple.NSString("NSLocalizedDescription"))
					failure = objc.ID(apple.Class("NSError")).Send(sel("errorWithDomain:code:userInfo:"), apple.NSString("NSGoDragFile"), 1, details)
				}
				progress.Send(sel("setCompletedUnitCount:"), int64(1))
				progress.Send(selRelease)
				apple.CallBlock(completion, uintptr(url), 0, uintptr(failure))
				completion.Send(selRelease)
			})
		}()
		return progress
	})
	const everyApp = 0 // NSItemProviderRepresentationVisibilityAll
	for _, t := range dragFileTypes(path) {
		provider.Send(sel("registerFileRepresentationForTypeIdentifier:fileOptions:visibility:loadHandler:"), apple.NSString(t), 0, everyApp, handler)
	}
	handler.Release()
	return provider
}

// loadDragFile has the file at path written, when load is not nil, and reports whether it is there.
func loadDragFile(ctx context.Context, path string, load *func(context.Context, string) error) error {
	if load != nil {
		if err := (*load)(ctx, path); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := os.Stat(path)
	return err
}

// dragFileTypes are the Uniform Type Identifiers of the file at path, the best first: a folder's, or the one its extension names, when the system knows it, and public.data, which tells a text file from dragged text.
func dragFileTypes(path string) []string {
	const data = "public.data"
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return []string{"public.folder"}
	}
	if t := apple.SaveType(filepath.Base(path)); t != 0 && !objc.Send[bool](t, sel("isDynamic")) {
		if id := apple.GoString(t.Send(sel("identifier"))); id != data {
			return []string{id, data}
		}
	}
	return []string{data}
}

// dragOperation is the driver's DragOperation for the UIDropOperation a destination took.
func dragOperation(op uint) int {
	switch op {
	case dropOperationCopy:
		return driver.DragOperationCopy
	case dropOperationMove:
		return driver.DragOperationMove
	}
	return driver.DragOperationNone
}
