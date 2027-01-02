//go:build windows

package windows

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

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// writeDragFixtures writes a red 200 by 100 picture, which the shell makes a thumbnail of, and a text file, which has only its icon.
func writeDragFixtures(t *testing.T) (picture, text string) {
	t.Helper()
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for i := range 200 * 100 {
		img.Set(i%200, i/200, color.RGBA{R: 255, A: 255})
	}
	picture, text = filepath.Join(dir, "red.png"), filepath.Join(dir, "a b.nsgotext")
	f, err := os.Create(picture)
	if err == nil {
		err = png.Encode(f, img)
	}
	if err == nil {
		err = f.Close()
	}
	if err == nil {
		err = os.WriteFile(text, []byte("text"), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	return picture, text
}

// shellPictureSoon waits for the shell, whose first thumbnail on a cold machine takes longer than a drag waits.
func shellPictureSoon(t *testing.T, paths []string, scale float64, ready func(*fileDragImage) bool) *fileDragImage {
	t.Helper()
	var img *fileDragImage
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if img = readFileDragImage(paths, scale); img != nil && ready(img) {
			return img
		}
	}
	t.Fatalf("the shell never had the pictures of %q: %+v", paths, img)
	return nil
}

// TestFileDragImageAnswersTheShell checks that a drag shows a picture's thumbnail and another file's icon, and that the shell gets that picture from the window as SHDoDragDrop asks it: into the files' data object, where every drop target reads it.
func TestFileDragImageAnswersTheShell(t *testing.T) {
	picture, text := writeDragFixtures(t)
	shellPictureSoon(t, []string{text}, 2, func(img *fileDragImage) bool {
		return img.width > 0 && img.width <= 2*fileDragIconSize && slices.Max(img.pix) > 0
	})
	img := shellPictureSoon(t, []string{picture, text}, 1, func(img *fileDragImage) bool { return img.hotX == fileDragThumbSize/2 })
	if img.hotY != fileDragThumbSize/4 {
		t.Errorf("the thumbnail of a 2:1 picture is held at %d,%d", img.hotX, img.hotY)
	}
	if at := (img.hotY*img.width + img.hotX) * 4; img.pix[at] > 8 || img.pix[at+1] > 8 || img.pix[at+2] < 247 || img.pix[at+3] != 255 {
		t.Errorf("the thumbnail's middle is %v, want red", img.pix[at:at+4])
	}

	hwnd := startApp(t, "nsgo-filedrag-image", func(*core.Scope) core.Node { return core.View{} }, 120, 80)
	format, err := clipboardFormatID("DragImageBits")
	if err != nil {
		t.Fatal(err)
	}
	const initializeFromWindow = 4 // IDragSourceHelper::InitializeFromWindow
	fill := func(w *window, out *comObject) bool {
		var helper *comObject
		if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidDragDropHelper)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidDragSourceHelper)), uintptr(unsafe.Pointer(&helper))); failed(hr) {
			t.Errorf("no drag helper: %#x", hr)
			return false
		}
		defer helper.release()
		return !failed(helper.call(initializeFromWindow, w.hwnd, 0, out.ptr()))
	}
	onMain(t, hwnd, func(w *window) {
		if !w.ensureOLE() {
			t.Error("the window's thread has no single-threaded apartment")
			return
		}
		data := shellDataObject([]string{picture, text})
		if data == nil {
			t.Error("no data object")
			return
		}
		defer data.release()
		w.fileDragImage = img
		defer func() { w.fileDragImage = nil }()
		if !fill(w, data) {
			t.Error("the shell took no picture from the window")
			return
		}
		raw, ok := readDataObjectHGlobal(data, uint16(format), 0)
		if !ok || len(raw) < len(img.pix) {
			t.Errorf("the drag carries %d bytes of picture, want %d", len(raw), len(img.pix))
			return
		}
		size := *(*size32)(unsafe.Pointer(&raw[0]))
		if int(size.CX) != img.width || int(size.CY) != img.height {
			t.Errorf("the drag shows %+v, want %d by %d", size, img.width, img.height)
		}
	})
}

// TestFileDragOutLive drags with the real mouse, on an interactive desktop with NSGO_LIVE_DRAG=1: the files' picture follows the pointer, a view of the app's own takes the files, and the source hears how each drag ended.
func TestFileDragOutLive(t *testing.T) {
	if os.Getenv("NSGO_LIVE_DRAG") != "1" {
		t.Skip("set NSGO_LIVE_DRAG=1 in an interactive Windows desktop session")
	}
	const leftDown, leftUp = 0x0002, 0x0004
	picture, text := writeDragFixtures(t)
	shellPictureSoon(t, []string{picture, text}, 1, func(img *fileDragImage) bool { return img.hotX == fileDragThumbSize/2 })
	var mu sync.Mutex
	var ended []core.DragOperation
	var dropped [][]string
	presses := 0
	hwnd := startApp(t, "nsgo-filedrag-live", func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(400), Background: core.RGB(0xffffff)}, Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(100), Background: core.RGB(0x3366cc)},
				OnPress: func(core.PressEvent) { mu.Lock(); presses++; mu.Unlock() },
				Desktop: core.DesktopViewProps{DragFiles: func() []string { return []string{picture, text} },
					OnDragFilesEnd: func(op core.DragOperation) { mu.Lock(); ended = append(ended, op); mu.Unlock() }}},
			core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}},
			core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(100), Background: core.RGB(0x44aa66)},
				OnFileDrop: func(uris []string) { mu.Lock(); dropped = append(dropped, uris); mu.Unlock() }},
		}}
	}, 300, 400)
	if _, ok := waitForPixel(t, hwnd, 30, 30, 0x3366cc, 5*time.Second); !ok {
		t.Skip("the window is not visible on screen: run in an interactive desktop session")
	}
	waitForDropTarget(t, hwnd)
	var scale float64
	onMain(t, hwnd, func(w *window) { scale = w.scale })
	move := func(x, y float64) {
		pt := point{X: int32(x * scale), Y: int32(y * scale)}
		clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
		setCursorPos.Call(uintptr(pt.X), uintptr(pt.Y))
		time.Sleep(40 * time.Millisecond)
	}
	path := func(from, to float64) {
		for i := 1; i <= 10; i++ {
			move(150, from+(to-from)*float64(i)/10)
		}
	}
	waitEnded := func(n int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			mu.Lock()
			got := len(ended)
			mu.Unlock()
			if got == n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d drags ended, want %d", got, n)
			}
		}
	}
	defer mouseEvent.Call(leftUp, 0, 0, 0, 0)

	// A press that hardly moves stays a press.
	move(150, 50)
	mouseEvent.Call(leftDown, 0, 0, 0, 0)
	move(150, 51)
	mouseEvent.Call(leftUp, 0, 0, 0, 0)
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	if presses != 1 || len(ended) != 0 {
		t.Errorf("a press still in place: %d presses, %d drags", presses, len(ended))
	}
	mu.Unlock()

	// Over the plain middle the picture shows, then the files drop on the app's own view.
	move(150, 50)
	mouseEvent.Call(leftDown, 0, 0, 0, 0)
	path(50, 200)
	time.Sleep(500 * time.Millisecond)
	red := 0
	if pix, w, h, ok := screenPixels(hwnd); ok {
		for y := int(150 * scale); y < min(int(250*scale), int(h)); y++ {
			for x := range int(w) {
				if p := pix[(y*int(w)+x)*4:]; p[2] > 200 && p[1] < 190 && p[0] < 190 {
					red++
				}
			}
		}
	}
	t.Logf("%d pixels of the red thumbnail show under the pointer at scale %g", red, scale)
	if red < int(fileDragThumbSize*fileDragThumbSize/4*scale*scale) {
		t.Errorf("the thumbnail does not follow the pointer: %d red pixels", red)
	}
	path(200, 350)
	mouseEvent.Call(leftUp, 0, 0, 0, 0)
	waitEnded(1)
	// Where nothing takes them the drag is cancelled.
	move(150, 50)
	mouseEvent.Call(leftDown, 0, 0, 0, 0)
	path(50, 200)
	mouseEvent.Call(leftUp, 0, 0, 0, 0)
	waitEnded(2)
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if want := []core.DragOperation{core.DragCopied, core.DragCancelled}; !slices.Equal(ended, want) {
		t.Errorf("the drags ended %v, want %v", ended, want)
	}
	if want := []string{fileURL(picture), fileURL(text)}; len(dropped) != 1 || !slices.Equal(dropped[0], want) {
		t.Errorf("dropped %q, want %q once", dropped, want)
	}
	if presses != 1 {
		t.Errorf("the drags pressed the view: %d presses", presses)
	}
}

// TestPromisedFileDropOntoAppView drops a promisedFileDataObject onto an
// OnFileDrop view through IDropTarget and verifies that Drop returns on the UI
// thread without waiting for LoadDragFile, that LoadDragFile runs on demand
// only after Drop, that valid files arrive in order while errors are omitted,
// and that EndOperation reports DragCopied.
func TestPromisedFileDropOntoAppView(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "notes.txt")
	there := filepath.Join(dir, "there.png")
	gone := filepath.Join(dir, "gone.pdf")
	if err := os.WriteFile(there, []byte("a picture"), 0o600); err != nil {
		t.Fatal(err)
	}

	gate := make(chan struct{})
	dropped := make(chan []string, 2)
	ended := make(chan int, 2)
	var mu sync.Mutex
	var asked []string

	hwnd := startApp(t, "nsgo-promised-drop", func(*core.Scope) core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(200), Height: core.Pt(200)},
			OnFileDrop: func(uris []string) {
				dropped <- uris
			},
		}
	}, 200, 200)
	waitForDropTarget(t, hwnd)

	load := func(ctx context.Context, path string) error {
		mu.Lock()
		asked = append(asked, filepath.Base(path))
		mu.Unlock()
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
		switch filepath.Base(path) {
		case "there.png":
			return nil
		case "gone.pdf":
			return errors.New("offline")
		default:
			return os.WriteFile(path, []byte("written for "+filepath.Base(path)), 0o600)
		}
	}

	var dataObj *promisedFileDataObject
	onMain(t, hwnd, func(w *window) {
		if !w.ensureOLE() {
			t.Fatal("ensureOLE failed")
		}
		dataObj = newPromisedFileDataObject([]string{note, there, gone}, load, func(op int) {
			ended <- op
		})
		comData := (*comObject)(unsafe.Pointer(dataObj))
		pt := point{X: 50, Y: 50}
		clientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&pt)))

		effect := uint32(dropEffectCopy)
		w.drop.enter(comData, pt, &effect)
		if effect != dropEffectCopy {
			t.Fatalf("DragEnter effect = %d, want dropEffectCopy", effect)
		}
		mu.Lock()
		if len(asked) != 0 {
			t.Fatalf("LoadDragFile called during DragEnter: %v", asked)
		}
		mu.Unlock()

		effect = uint32(dropEffectCopy)
		w.drop.drop(comData, pt, &effect)
		if effect != dropEffectCopy {
			t.Fatalf("Drop effect = %d, want dropEffectCopy", effect)
		}
		// Mimic SHDoDragDrop returning right after async Drop.
		dataObj.finishDrag(dragdropSDrop, effect)
		dataObj.release()
	})

	// Drop returned on the UI thread even though gate is still closed.
	select {
	case op := <-ended:
		t.Fatalf("onEnd fired with %d while async LoadDragFile was still gated", op)
	default:
	}

	close(gate)

	select {
	case uris := <-dropped:
		if len(uris) != 2 {
			t.Fatalf("dropped %d files (%v), want 2", len(uris), uris)
		}
		want := []struct{ name, body string }{
			{"notes.txt", "written for notes.txt"},
			{"there.png", "a picture"},
		}
		for i, w := range want {
			f, err := core.FileFromURL(uris[i])
			if err != nil {
				t.Fatalf("FileFromURL(%q): %v", uris[i], err)
			}
			if f.Name != w.name {
				t.Errorf("file %d name = %q, want %q", i, f.Name, w.name)
			}
			got, err := os.ReadFile(f.Path)
			if err != nil {
				t.Fatalf("ReadFile(%q): %v", f.Path, err)
			}
			if string(got) != w.body {
				t.Errorf("file %d body = %q, want %q", i, string(got), w.body)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for virtual file drop")
	}

	select {
	case op := <-ended:
		if op != driver.DragOperationCopy {
			t.Fatalf("onEnd op = %d, want DragOperationCopy (%d)", op, driver.DragOperationCopy)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for EndOperation")
	}
}
