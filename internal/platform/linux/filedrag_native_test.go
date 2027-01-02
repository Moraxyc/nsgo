//go:build linux && !android

package linux

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// writePicture writes a PNG of one color, width by height pixels.
func writePicture(t *testing.T, path string, width, height int, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := range width * height {
		img.SetRGBA(i%width, i/width, c)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// TestFileDragStartsWhereAPanWould drags files with the X server's pointer: a press short of the view's PanActivation stays a press, one that moves across its fail offset drags nothing, and one past it drags the files, shown by their thumbnails, onto a view that takes them, twice in a row, then nowhere.
func TestFileDragStartsWhereAPanWould(t *testing.T) {
	dir := t.TempDir()
	photo, notes := filepath.Join(dir, "photo.png"), filepath.Join(dir, "notes.txt")
	writePicture(t, photo, 400, 200, color.RGBA{R: 0xff, A: 0xff})
	if err := os.WriteFile(notes, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	var log heard
	w, m := startPointerWindow(t, func(*core.Scope) core.Node {
		return page(
			core.View{Style: abs(20, 20, 120, 120, core.RGB(0x3366cc)),
				PanActivation: core.PanActivation{ActiveOffsetX: 40, FailOffsetY: 20},
				OnPress:       func(core.PressEvent) { log.add("press") },
				Desktop: core.DesktopViewProps{DragFiles: func() []string { return []string{photo, notes} },
					OnDragFilesEnd: func(op core.DragOperation) { log.add(op.String()) }}},
			core.View{Style: abs(240, 20, 140, 120, core.RGB(0x66cc33)), OnFileDrop: func(urls []string) {
				for _, u := range urls {
					f, err := core.FileFromURL(u)
					if err != nil {
						t.Error(err)
					}
					log.add(f.Name)
				}
			}},
			core.View{Selectable: true, Style: abs(20, 200, 200, 40, core.RGB(0xffffff)), Children: []core.Node{core.Text{Content: "Select me", Style: core.Style{FontSize: 16}}}})
	})
	dragging := func() (drag uintptr) {
		w.onLoop(t, func() {
			for _, d := range activeFileDrags {
				drag = d.drag
			}
		})
		return drag
	}

	m.drag(40, 80, 75)
	if dragging() != 0 {
		t.Error("a press 35 points from where it went down dragged files, though the pan needs 40")
	}
	m.button(1, false)
	log.expect(t, "a press short of the pan's offset", "press")

	m.move(40, 40)
	m.button(1, true)
	m.move(40, 65)
	m.move(100, 65)
	if dragging() != 0 {
		t.Error("a press that crossed the pan's fail offset dragged files")
	}
	m.button(1, false)
	log.expect(t, "a press past the pan's fail offset", "press")

	m.drag(30, 210, 120)
	if dragging() != 0 {
		t.Error("a press that selects text dragged files")
	}
	m.button(1, false)
	log.expect(t, "a text selection")

	for range 2 {
		m.drag(40, 80, 95)
		drag := dragging()
		if drag == 0 {
			t.Fatal("a press past the pan's offset dragged nothing")
		}
		pointerWait(t, "the thumbnail under the pointer", func() bool {
			var size [2]int32
			w.onLoop(t, func() { size = fileDragIconPicture(drag) })
			return size == [2]int32{96, 48}
		})
		m.move(200, 80)
		m.move(300, 80)
		m.move(310, 90)
		m.button(1, false)
		log.expect(t, "files dropped on the app's own view", "photo.png", "notes.txt", "copied")
	}

	m.drag(40, 80, 180)
	m.move(190, 260)
	m.button(1, false)
	log.expect(t, "files dropped where nothing takes them", "cancelled")
	if dragging() != 0 {
		t.Error("the ended drag left its state")
	}
	m.move(60, 60)
	m.click(1)
	log.expect(t, "a press after the drags", "press")
}

// fileDragIconPicture is the size in pixels of the picture on top of drag's icon, 0 when an icon is.
func fileDragIconPicture(drag uintptr) (size [2]int32) {
	var (
		child, last, paintable func(uintptr) uintptr
		width, height          func(uintptr) int32
		name                   func(uintptr) uintptr
	)
	purego.RegisterLibFunc(&child, gtkLib, "gtk_drag_icon_get_child")
	purego.RegisterLibFunc(&last, gtkLib, "gtk_widget_get_last_child")
	purego.RegisterLibFunc(&paintable, gtkLib, "gtk_picture_get_paintable")
	purego.RegisterLibFunc(&width, gtkLib, "gdk_paintable_get_intrinsic_width")
	purego.RegisterLibFunc(&height, gtkLib, "gdk_paintable_get_intrinsic_height")
	purego.RegisterLibFunc(&name, gtkLib, "gtk_widget_get_css_name")
	top := last(child(gtkDragIconGetForDrag(drag)))
	if goString(name(top)) != "picture" {
		return size
	}
	p := paintable(top)
	return [2]int32{width(p), height(p)}
}

// TestFileDragPictures reads what shows dragged files: a picture shrunk to the thumbnail's size, or its type's icon for any other file, and nothing for one that is gone.
func TestFileDragPictures(t *testing.T) {
	if testing.Short() {
		t.Skip("needs GTK")
	}
	startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: t.Name(), Width: 100, Height: 100})
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	writePicture(t, path("tall.png"), 20, 300, color.RGBA{B: 0xff, A: 0xff})
	writePicture(t, path("small.png"), 10, 12, color.RGBA{G: 0xff, A: 0xff})
	if err := os.WriteFile(path("notes.txt"), []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := readFileDragPicture(path("tall.png"), 96); p.width != 7 || p.height != 96 || p.pix[(48*7+3)*4] != 0xff {
		t.Errorf("a tall picture is shown %dx%d", p.width, p.height)
	}
	if p := readFileDragPicture(path("small.png"), 96); p.width != 10 || p.height != 12 || p.pix[1] != 0xff {
		t.Errorf("a small picture is shown %dx%d", p.width, p.height)
	}
	p := readFileDragPicture(path("notes.txt"), 96)
	if p.pix != nil || p.icon == 0 {
		t.Errorf("a text file has pixels %v and icon %v", p.pix != nil, p.icon != 0)
	}
	if p.icon != 0 {
		gObjectUnref(p.icon)
	}
	if p := readFileDragPicture(path("gone.png"), 96); p.pix != nil || p.icon != 0 {
		t.Error("a file that is gone has a picture")
	}
}

// TestFileDragActionsFollowDragFilesMove offers a move only to a view that lets its files go.
func TestFileDragActionsFollowDragFilesMove(t *testing.T) {
	v := &view{props: &driver.ViewProps{}}
	if got := v.fileDragActions(); got != gdkActionCopy|gdkActionLink {
		t.Errorf("actions %b without DragFilesMove", got)
	}
	v.props = &driver.ViewProps{DragFilesMove: true}
	if got := v.fileDragActions(); got != gdkActionCopy|gdkActionLink|gdkActionMove {
		t.Errorf("actions %b with DragFilesMove", got)
	}
	load := func(context.Context, string) error { return nil }
	v.props = &driver.ViewProps{LoadDragFile: &load}
	if got := v.fileDragActions(); got != gdkActionCopy {
		t.Errorf("actions %b with LoadDragFile", got)
	}
	v.props = &driver.ViewProps{DragFilesMove: true, LoadDragFile: &load}
	if got := v.fileDragActions(); got != gdkActionCopy|gdkActionMove {
		t.Errorf("actions %b with LoadDragFile and DragFilesMove", got)
	}
}

// TestFileDragLoadOnDemand defers LoadDragFile until a destination actually
// reads text/uri-list, delivers valid files to OnFileDrop while omitting errors,
// and reports the drag's outcome via OnDragFilesEnd.
func TestFileDragLoadOnDemand(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	there := filepath.Join(dir, "there.png")
	gone := filepath.Join(dir, "gone.pdf")
	if err := os.WriteFile(there, []byte("a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	var (
		mu    sync.Mutex
		asked []string
		log   heard
	)
	w, m := startPointerWindow(t, func(*core.Scope) core.Node {
		return page(
			core.View{
				Style:         abs(20, 20, 120, 120, core.RGB(0x3366cc)),
				PanActivation: core.PanActivation{ActiveOffsetX: 20},
				Desktop: core.DesktopViewProps{
					DragFiles: func() []string { return []string{notes, there, gone} },
					LoadDragFile: func(_ context.Context, path string) error {
						mu.Lock()
						asked = append(asked, filepath.Base(path))
						mu.Unlock()
						switch filepath.Base(path) {
						case "there.png":
							return nil
						case "gone.pdf":
							return errors.New("offline")
						default:
							return os.WriteFile(path, []byte("written for "+filepath.Base(path)), 0o600)
						}
					},
					OnDragFilesEnd: func(op core.DragOperation) { log.add(op.String()) },
				},
			},
			core.View{
				Style: abs(240, 20, 140, 120, core.RGB(0x66cc33)),
				OnFileDrop: func(urls []string) {
					for _, u := range urls {
						f, err := core.FileFromURL(u)
						if err != nil {
							t.Error(err)
							continue
						}
						data, err := os.ReadFile(f.Path)
						if err != nil {
							t.Error(err)
							continue
						}
						log.add(f.Name + ":" + string(data))
					}
				},
			},
		)
	})
	_ = w

	// Dropping where nothing accepts the drag must not invoke LoadDragFile.
	m.drag(40, 80, 180)
	m.move(190, 220)
	m.button(1, false)
	log.expect(t, "cancelled drag", "cancelled")
	if _, err := os.Stat(notes); err == nil {
		t.Fatal("LoadDragFile wrote notes.txt on a cancelled drag")
	}
	mu.Lock()
	if len(asked) != 0 {
		t.Fatalf("LoadDragFile called on cancelled drag: %v", asked)
	}
	mu.Unlock()

	// Dropping onto an OnFileDrop view runs LoadDragFile on demand and omits gone.pdf.
	m.drag(40, 80, 95)
	m.move(200, 80)
	m.move(300, 80)
	m.move(310, 90)
	m.button(1, false)
	log.expect(t, "promised drop", "notes.txt:written for notes.txt", "there.png:a picture", "copied")

	mu.Lock()
	gotAsked := slices.Clone(asked)
	mu.Unlock()
	for _, wantName := range []string{"notes.txt", "there.png", "gone.pdf"} {
		if !slices.Contains(gotAsked, wantName) {
			t.Errorf("LoadDragFile was not called for %q (asked=%v)", wantName, gotAsked)
		}
	}
}

// TestFileDragProviderCancelsContext checks that cancelling GCancellable on
// write_mime_type_async cancels the context passed to LoadDragFile.
func TestFileDragProviderCancelsContext(t *testing.T) {
	if testing.Short() {
		t.Skip("needs GTK")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: t.Name(), Width: 100, Height: 100})

	var (
		writeAsync        func(provider uintptr, mime *byte, stream uintptr, prio int32, cancellable, cb, data uintptr)
		writeFinish       func(provider, result, errPtr uintptr) int32
		newMemOutStream   func() uintptr
		newCancellable    func() uintptr
		cancelCancellable func(uintptr)
	)
	purego.RegisterLibFunc(&writeAsync, gtkLib, "gdk_content_provider_write_mime_type_async")
	purego.RegisterLibFunc(&writeFinish, gtkLib, "gdk_content_provider_write_mime_type_finish")
	purego.RegisterLibFunc(&newMemOutStream, gioLib, "g_memory_output_stream_new_resizable")
	purego.RegisterLibFunc(&newCancellable, gioLib, "g_cancellable_new")
	purego.RegisterLibFunc(&cancelCancellable, gioLib, "g_cancellable_cancel")

	started := make(chan struct{})
	cancelled := make(chan struct{})
	finished := make(chan int32, 1)
	cbDone := newCallback(func(source, result, _ uintptr) {
		var gerr uintptr
		ok := writeFinish(source, result, uintptr(unsafe.Pointer(&gerr)))
		if gerr != 0 {
			gErrorFree(gerr)
		}
		finished <- ok
	})

	var provider, stream, canc uintptr
	w.onLoop(t, func() {
		provider = newFileDragProvider([]string{filepath.Join(t.TempDir(), "slow.bin")}, func(ctx context.Context, _ string) error {
			close(started)
			<-ctx.Done()
			close(cancelled)
			return ctx.Err()
		})
		stream = newMemOutStream()
		canc = newCancellable()
		writeAsync(provider, cstr("text/uri-list"), stream, 0, canc, cbDone, 0)
	})
	defer w.onLoop(t, func() {
		gObjectUnref(canc)
		gObjectUnref(stream)
		gObjectUnref(provider)
	})

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("LoadDragFile did not start")
	}
	cancelCancellable(canc)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("GCancellable cancellation did not cancel LoadDragFile ctx")
	}
	select {
	case ok := <-finished:
		if ok != 0 {
			t.Fatalf("write_mime_type_finish returned %d after cancel, want 0", ok)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("write_mime_type_async callback did not run")
	}
}
