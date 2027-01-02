//go:build js && wasm

package web

import (
	"net/url"
	"path"
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Files dragged out of the page: a view whose props carry DragFiles, here URLs, is draggable, and the browser's own drag of it carries the first as DownloadURL, which Chromium on Windows and macOS saves where it is dropped. Chromium elsewhere, Firefox and Safari have nothing of the kind, so there the drag only reaches the page's own views, which take the blob: URLs among its files as they would dropped files.

// fileDrag is the drag of a view's files now under way.
type fileDrag struct {
	source *view
	// blobs are the blob: URLs it carries, for the page's own views.
	blobs []string
}

// draggable reports whether the browser may drag v.
func (v *view) draggable() bool {
	return v.events.Has(driver.EventViewDrag) || v.events.Has(driver.EventDragFilesEnd)
}

// dragsFiles reports whether a drag on v carries files out of the page now.
func (v *view) dragsFiles() bool { return driver.DragsFiles(v.events, v.viewProps()) }

// beginFileDrag has the drag dt belongs to carry v's files.
func (s *surface) beginFileDrag(v *view, dt js.Value) {
	files := v.viewProps().DragFileList()
	d := &fileDrag{source: v}
	for _, file := range files {
		if strings.HasPrefix(file, "blob:") {
			d.blobs = append(d.blobs, file)
		}
	}
	dt.Call("setData", "DownloadURL", downloadURL(files[0], s.doc.Get("baseURI").String()))
	s.fileDrag = d
}

// endFileDrag tells the view whose files were dragged what became of them: effect is the drag's dropEffect as it ended.
func (s *surface) endFileDrag(effect string) {
	d := s.fileDrag
	if d == nil {
		return
	}
	s.fileDrag = nil
	if s.view(d.source.id) != d.source {
		return
	}
	op := driver.DragOperationNone
	if effect == "copy" {
		op = driver.DragOperationCopy
	}
	s.send(d.source, driver.Event{Kind: driver.EventDragFilesEnd, Index: op})
}

// carriesFiles reports whether the drag of e holds files the page's views can take, from outside or from the page itself.
func (s *surface) carriesFiles(e js.Value) bool {
	return hasFiles(e) || s.fileDrag != nil && len(s.fileDrag.blobs) > 0
}

// downloadURL returns the DownloadURL item of the file at raw, an address relative to base, "asset:" or a blob: URL with its name as the fragment: its type, its name and where the browser reads it, between colons.
func downloadURL(raw, base string) string {
	if p, ok := strings.CutPrefix(raw, "asset:"); ok {
		name := path.Base(p)
		return downloadItem(driver.MIMEForFile(name), name, absoluteURL(resourceURL(p), base))
	}
	if strings.HasPrefix(raw, "blob:") {
		address, fragment, _ := strings.Cut(raw, "#")
		name, err := url.PathUnescape(fragment)
		if err != nil {
			name = fragment
		}
		mime := driver.MIMEForFile(name)
		if f, ok := dropped.Load(address); ok {
			if t := f.(js.Value).Get("type").String(); t != "" {
				mime = t
			}
		}
		return downloadItem(mime, name, address)
	}
	address := absoluteURL(raw, base)
	name := ""
	if u, err := url.Parse(address); err == nil {
		name = path.Base(u.Path)
	}
	return downloadItem(driver.MIMEForFile(name), name, address)
}

// downloadItem joins what DownloadURL holds: a colon would end the name.
func downloadItem(mime, name, address string) string {
	if name == "" || name == "." || name == "/" {
		name = "download"
	}
	return mime + ":" + strings.NewReplacer(":", "_", "/", "_").Replace(name) + ":" + address
}

// absoluteURL resolves raw against base, and returns it unchanged when either is no URL.
func absoluteURL(raw, base string) string {
	b, err := url.Parse(base)
	if err != nil {
		return raw
	}
	u, err := b.Parse(raw)
	if err != nil {
		return raw
	}
	return u.String()
}
