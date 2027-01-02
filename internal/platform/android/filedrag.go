package android

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Files dragged out of the app: a view whose props carry DragFiles is lifted by a long press, as Android's own drags are, and its drag offers other apps a content: URI of each file (NsgoView.liftViewDrag, FileProvider). A view with LoadDragFile writes a file only once another app opens its URI: the runtime names the drag as it begins, and FileProvider then asks here for each file and waits (FileDrag.java).

// The commands of msgDragFile, as Protocol.java's DRAG_FILE_*.
const (
	dragFileBegin  = 0 // token, surface and view: the view's files are lifted
	dragFileLoad   = 1 // request, token and path: another app opens a file
	dragFileCancel = 2 // request: it wants the file no more
	dragFileForget = 3 // token: nothing took the drag's files
)

type loadDragFile = func(context.Context, string) error

// dragSource is a view of a surface.
type dragSource struct {
	surface uint32
	view    driver.NodeID
}

// fileDrags holds the LoadDragFile of the mounted views, and of the drags begun from them for as long as other apps may read their files.
type fileDrags struct {
	mu      sync.Mutex
	offered map[dragSource]loadDragFile
	drags   map[string]loadDragFile
	loads   map[uint32]context.CancelFunc
}

// track follows the views of surface that offer files as b mounts them.
func (d *fileDrags) track(surface uint32, b *driver.MountBatch) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range b.Items {
		it := &b.Items[i]
		from := dragSource{surface, it.ID}
		switch {
		case it.Kind == driver.ItemViewProps && it.ViewProps.LoadDragFile != nil:
			if d.offered == nil {
				d.offered = map[dragSource]loadDragFile{}
			}
			d.offered[from] = *it.ViewProps.LoadDragFile
		case it.Kind == driver.ItemViewProps || it.Kind == driver.ItemDelete:
			delete(d.offered, from)
		}
	}
}

// receive takes a msgDragFile and answers a load with reply, on a goroutine of its own, once the file is there or failed.
func (d *fileDrags) receive(r *reader, reply func(request uint32, failure string)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch r.byte() {
	case dragFileBegin:
		token := r.str()
		if load := d.offered[dragSource{r.u32(), driver.NodeID(r.u32())}]; load != nil {
			if d.drags == nil {
				d.drags = map[string]loadDragFile{}
			}
			d.drags[token] = load
		}
	case dragFileForget:
		delete(d.drags, r.str())
	case dragFileCancel:
		if cancel := d.loads[r.u32()]; cancel != nil {
			cancel()
		}
	case dragFileLoad:
		request := r.u32()
		load, path := d.drags[r.str()], r.str()
		ctx, cancel := context.WithCancel(context.Background())
		if d.loads == nil {
			d.loads = map[uint32]context.CancelFunc{}
		}
		d.loads[request] = cancel
		go func() {
			failure := ""
			if err := writeDragFile(ctx, load, path); err != nil {
				failure = err.Error()
			}
			d.mu.Lock()
			delete(d.loads, request)
			d.mu.Unlock()
			cancel()
			reply(request, failure)
		}()
	}
}

// writeDragFile has load write the file at path, and reports whether it is there.
func writeDragFile(ctx context.Context, load loadDragFile, path string) error {
	if load == nil {
		return errors.New("no view drags " + path)
	}
	if err := load(ctx, path); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := os.Stat(path)
	return err
}

// writeDragFiles writes the files a drag on the view carries out at the end of its props, for a runtime with featDragFiles: how many, the path, name and MIME type of each, and whether the app writes them once they are read.
func writeDragFiles(w *writer, p *driver.ViewProps) {
	files := p.DragFileList()
	w.u32(uint32(len(files)))
	if len(files) == 0 {
		return
	}
	for _, path := range files {
		name := filepath.Base(path)
		w.str(path)
		w.str(name)
		w.str(driver.MIMEForFile(name))
	}
	w.flags(p.LoadDragFile != nil)
}
