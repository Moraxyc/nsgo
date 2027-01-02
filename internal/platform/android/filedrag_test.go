package android

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestFileDrag checks what other apps' reads of dragged files wait for: the view's LoadDragFile, a read given up and the app's end.
func TestFileDrag(t *testing.T) {
	runJavaAlgorithm(t, "filedrag", "FileDragCheck", nil, "Protocol", "FileDrag")
}

// TestLoadDragFileOutlivesItsView checks that a drag keeps the LoadDragFile of the view it was lifted from, for the files another app reads once the view is gone, until nothing takes them.
func TestLoadDragFileOutlivesItsView(t *testing.T) {
	dir := t.TempDir()
	cancelled := make(chan error, 1)
	load := func(ctx context.Context, path string) error {
		switch filepath.Base(path) {
		case "asleep":
			return errors.New("the computer is asleep")
		case "slow":
			<-ctx.Done()
			cancelled <- ctx.Err()
			return ctx.Err()
		case "forgotten":
			return nil
		}
		return os.WriteFile(path, []byte("x"), 0o600)
	}
	type answer struct {
		request uint32
		failure string
	}
	answers := make(chan answer, 1)
	var d fileDrags
	send := func(write func(w *writer)) {
		var w writer
		write(&w)
		d.receive(&reader{buf: w.buf}, func(request uint32, failure string) { answers <- answer{request, failure} })
	}
	begin := func(token string, surface, view uint32) {
		send(func(w *writer) { w.byte(dragFileBegin); w.str(token); w.u32(surface); w.u32(view) })
	}
	read := func(request uint32, token, name string) {
		send(func(w *writer) {
			w.byte(dragFileLoad)
			w.u32(request)
			w.str(token)
			w.str(filepath.Join(dir, name))
		})
	}
	want := func(name string, request uint32, failed bool) {
		t.Helper()
		select {
		case got := <-answers:
			if got.request != request || (got.failure != "") != failed {
				t.Errorf("%s: answered %+v", name, got)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: no answer", name)
		}
	}

	d.track(1, &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemViewProps, ID: 5, ViewProps: &driver.ViewProps{LoadDragFile: &load}},
		{Kind: driver.ItemViewProps, ID: 6, ViewProps: &driver.ViewProps{}},
	}})
	begin("a", 1, 5)
	d.track(1, &driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemDelete, ID: 5}}})
	read(1, "a", "written")
	want("a file the app writes", 1, false)
	if _, err := os.Stat(filepath.Join(dir, "written")); err != nil {
		t.Error(err)
	}
	read(2, "a", "asleep")
	want("a file it fails to write", 2, true)
	read(3, "a", "forgotten")
	want("a file it says is there and is not", 3, true)
	read(4, "a", "slow")
	send(func(w *writer) { w.byte(dragFileCancel); w.u32(4) })
	want("a read given up", 4, true)
	if err := <-cancelled; !errors.Is(err, context.Canceled) {
		t.Errorf("the load ended with %v", err)
	}
	send(func(w *writer) { w.byte(dragFileForget); w.str("a") })
	read(5, "a", "written")
	want("a drag nothing took", 5, true)
	for request, from := range map[uint32][2]uint32{6: {1, 5}, 7: {1, 6}, 8: {2, 5}} {
		begin("b", from[0], from[1])
		read(request, "b", "written")
		want("a view that offers no file to write", request, true)
	}
	if len(d.loads) != 0 {
		t.Errorf("%d loads left", len(d.loads))
	}
}

// TestDragFilesProps checks how the runtime reads the files a drag carries.
func TestDragFilesProps(t *testing.T) {
	load := func(context.Context, string) error { return nil }
	for _, loads := range []bool{false, true} {
		p := driver.ViewProps{DragFiles: &[]string{"/data/a b.png", "/data/x"}}
		if loads {
			p.LoadDragFile = &load
		}
		var w writer
		writeDragFiles(&w, &p)
		r := reader{buf: w.buf}
		if n := r.u32(); n != 2 {
			t.Fatalf("%d files", n)
		}
		for _, want := range [][3]string{{"/data/a b.png", "a b.png", "image/png"}, {"/data/x", "x", "application/octet-stream"}} {
			if got := [3]string{r.str(), r.str(), r.str()}; got != want {
				t.Errorf("read %q, want %q", got, want)
			}
		}
		if got := r.byte() != 0; got != loads {
			t.Errorf("loads %v, want %v", got, loads)
		}
	}
	var w writer
	writeDragFiles(&w, &driver.ViewProps{})
	if r := (reader{buf: w.buf}); r.u32() != 0 || len(w.buf) != 4 {
		t.Errorf("no files take %d bytes", len(w.buf))
	}
}
