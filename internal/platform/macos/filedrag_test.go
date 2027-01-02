//go:build darwin && !ios

package macos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// The operation a destination took maps to the view's DragOperation, a copy winning over a move when a destination reports both, as Finder's Option-drag does.
func TestDragOperationMapsTheSessionsEnd(t *testing.T) {
	for op, want := range map[uint]int{
		0:                      driver.DragOperationNone,
		nsDragOperationCopy:    driver.DragOperationCopy,
		nsDragOperationLink:    driver.DragOperationLink,
		nsDragOperationMove:    driver.DragOperationMove,
		nsDragOperationGeneric: driver.DragOperationMove,
		nsDragOperationDelete:  driver.DragOperationMove,
		nsDragOperationCopy | nsDragOperationMove:    driver.DragOperationCopy,
		nsDragOperationMove | nsDragOperationLink:    driver.DragOperationMove,
		nsDragOperationGeneric | nsDragOperationLink: driver.DragOperationMove,
	} {
		if got := dragOperation(op); got != want {
			t.Errorf("dragOperation(%b) = %d, want %d", op, got, want)
		}
	}
}

// The source offers Copy and Link, and Move and Generic only when the view lets the files move.
func TestFileDragMaskFollowsDragFilesMove(t *testing.T) {
	const id = objc.ID(0x7f00_0000_2829)
	v := &view{native: id}
	views[id] = v
	defer delete(views, id)
	if got := fileDragMask(id, 0, 0, 0); got != nsDragOperationCopy|nsDragOperationLink {
		t.Errorf("mask %b without DragFilesMove", got)
	}
	v.props = &driver.ViewProps{DragFilesMove: true}
	if got := fileDragMask(id, 0, 0, 0); got != nsDragOperationCopy|nsDragOperationLink|nsDragOperationMove|nsDragOperationGeneric {
		t.Errorf("mask %b with DragFilesMove", got)
	}
	load := func(context.Context, string) error { return nil }
	v.props = &driver.ViewProps{LoadDragFile: &load}
	if got := fileDragMask(id, 0, 0, 0); got != nsDragOperationCopy {
		t.Errorf("mask %b with LoadDragFile", got)
	}
	v.props = &driver.ViewProps{DragFilesMove: true, LoadDragFile: &load}
	if got := fileDragMask(id, 0, 0, 0); got != nsDragOperationCopy|nsDragOperationMove|nsDragOperationGeneric {
		t.Errorf("mask %b with LoadDragFile and DragFilesMove", got)
	}
}

// A file drag takes the mouse's release from the window: when it ends, the view hears the button come up once and the button is no longer held, whether the drag was dropped or cancelled, and a mouse-up the window also delivers for the same press is not reported twice.
func TestFileDragEndReleasesLeftButtonOnce(t *testing.T) {
	onMain(func() {
		loadAppKit()
		for _, tc := range []struct {
			name string
			op   uint
		}{{"dropped", nsDragOperationCopy}, {"cancelled", 0}} {
			pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
			var heard []driver.Event
			eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
				switch e.Kind {
				case driver.EventMouseDown, driver.EventMouseUp, driver.EventDragFilesEnd:
					heard = append(heard, e)
				}
			}})
			window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 300, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			s := newSurface(Options{Width: 300, Height: 200}, false)
			s.engine = eng
			s.views = make([]*view, 2)
			s.animator = driver.NewAnimator(func(driver.Event) {})
			s.window = window
			window.Send(sel("setContentView:"), s.native)
			button := s.create(driver.KindView, 1)
			s.views[1] = button
			button.native.Send(selSetFrame, apple.Rect(0, 0, 120, 200))
			button.frame, button.framed = driver.Bounds{Size: driver.Size{Width: 120, Height: 200}}, true
			s.native.Send(selAddSubview, button.native)
			button.props = &driver.ViewProps{DragFiles: &[]string{"/tmp/a"}}
			button.setEvents(1<<driver.EventMouseDown | 1<<driver.EventDragFilesEnd)

			on := objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), apple.CGPoint{X: 60, Y: 100}, objc.ID(0))
			if !s.mouseButtonDownAt(driver.MouseButtonLeft, on, driver.Modifiers{}, 1) {
				t.Fatalf("%s: mouse down missed the view", tc.name)
			}
			if _, ok := s.mouseHeld[driver.MouseButtonLeft]; !ok {
				t.Fatalf("%s: mouseHeld did not record the left button", tc.name)
			}
			s.mouseButtonDownAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			if _, ok := s.mouseHeld[driver.MouseButtonRight]; !ok {
				t.Fatalf("%s: mouseHeld did not record the right button", tc.name)
			}
			heard = nil

			// The drag ended at a screen point, with no left mouse-up event from the window.
			screen := objc.Send[apple.CGPoint](window, sel("convertPointToScreen:"), on)
			fileDragEnded(button.native, 0, 0, screen, tc.op)
			eng.Sync()

			if len(heard) != 2 || heard[0].Kind != driver.EventMouseUp || heard[0].ID != button.id ||
				heard[0].Button != driver.MouseButtonLeft || heard[0].Count != 1 ||
				heard[1].Kind != driver.EventDragFilesEnd || heard[1].ID != button.id || heard[1].Index != dragOperation(tc.op) {
				t.Fatalf("%s: heard %+v, want left mouse up then drag end", tc.name, heard)
			}
			if _, ok := s.mouseHeld[driver.MouseButtonLeft]; ok {
				t.Fatalf("%s: the left button stayed held after the drag ended", tc.name)
			}
			if _, ok := s.mouseHeld[driver.MouseButtonRight]; !ok {
				t.Fatalf("%s: ending the drag released the right button too", tc.name)
			}

			// A mouse-up the window also delivers for the same press is not reported again.
			s.mouseButtonUpAt(driver.MouseButtonLeft, on, driver.Modifiers{}, 1)
			eng.Sync()
			if len(heard) != 2 {
				t.Fatalf("%s: the window's mouse-up reported a second time: %+v", tc.name, heard)
			}

			// The right button is still released on its own.
			s.mouseButtonUpAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			eng.Sync()
			if len(heard) != 3 || heard[2].Kind != driver.EventMouseUp || heard[2].Button != driver.MouseButtonRight {
				t.Fatalf("%s: after the drag heard %+v, want the right button up", tc.name, heard)
			}

			// Nor is a mouse-up that comes after the window lost the focus, which reported the button up (#7751).
			heard = nil
			s.mouseButtonDownAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			s.releaseMouseButtons()
			s.mouseButtonUpAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			s.mouseButtonDownAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			s.mouseButtonUpAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			eng.Sync()
			if len(heard) != 4 || heard[1].Kind != driver.EventMouseUp || heard[2].Kind != driver.EventMouseDown || heard[3].Kind != driver.EventMouseUp {
				t.Fatalf("%s: a press across a focus loss and one after heard %+v, want each down and up once", tc.name, heard)
			}

			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
			window.Send(sel("close"))
			window.Send(selRelease)
			eng.Close()
			pool.Send(sel("drain"))
		}
	})
}

// TestFilePromiseProviderLoadsOnDemandAndDropsOnFileDrop verifies that
// NSFilePromiseProvider defers LoadDragFile until a destination asks for the
// file (both via its NSFilePromiseProviderDelegate as Finder invokes it, and
// via an in-process drop onto an OnFileDrop view), omits failed files, and
// cleans up its delegate on release.
func TestFilePromiseProviderLoadsOnDemandAndDropsOnFileDrop(t *testing.T) {
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	if err := os.WriteFile(path("there.png"), []byte("a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := []string{path("notes.txt"), path("there.png"), path("main.zzunknown"), path("gone.pdf")}

	var (
		mu       sync.Mutex
		asked    []string
		dropped  = make(chan []string, 2)
		loadFunc = func(_ context.Context, file string) error {
			mu.Lock()
			asked = append(asked, filepath.Base(file))
			mu.Unlock()
			switch filepath.Base(file) {
			case "there.png":
				return nil
			case "gone.pdf":
				return errors.New("offline")
			default:
				return os.WriteFile(file, []byte("written for "+filepath.Base(file)), 0o600)
			}
		}
	)

	// 1. Verify NSFilePromiseProvider metadata, delegate fulfillment (Finder path), and dealloc cleanup.
	destDir := t.TempDir()
	wantTypes := []string{"public.plain-text", "public.png", "public.data", "com.adobe.pdf"}
	var delegates []objc.ID
	var providers []objc.ID
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		workspace := objc.ID(apple.Class("NSWorkspace")).Send(sel("sharedWorkspace"))
		if icon := fileDragIcon(workspace, path("notes.txt"), true); icon == 0 {
			t.Error("fileDragIcon returned nil for a promised file not yet on disk")
		}

		for i, p := range paths {
			prov := newFilePromiseProvider(p, loadFunc)
			providers = append(providers, prov)
			if gotType := apple.GoString(prov.Send(sel("fileType"))); gotType != wantTypes[i] {
				t.Errorf("provider %d fileType = %q, want %q", i, gotType, wantTypes[i])
			}
			del := prov.Send(sel("delegate"))
			if del == 0 {
				t.Fatalf("provider %d delegate is nil", i)
			}
			delegates = append(delegates, del)
			if gotName := apple.GoString(del.Send(sel("filePromiseProvider:fileNameForType:"), prov, apple.NSString(wantTypes[i]))); gotName != filepath.Base(p) {
				t.Errorf("provider %d fileNameForType = %q, want %q", i, gotName, filepath.Base(p))
			}
			if q := del.Send(sel("operationQueueForFilePromiseProvider:"), prov); q == 0 {
				t.Errorf("provider %d operationQueue is nil", i)
			}
		}
	})

	if _, err := os.Stat(path("notes.txt")); err == nil {
		t.Fatal("LoadDragFile ran before writePromiseToURL:")
	}
	mu.Lock()
	if len(asked) != 0 {
		t.Fatalf("LoadDragFile called before writePromiseToURL: %v", asked)
	}
	mu.Unlock()

	for i, p := range paths {
		done := make(chan string, 1)
		dst := filepath.Join(destDir, filepath.Base(p))
		onMain(func() {
			pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
			defer pool.Send(sel("drain"))
			dstURL := objc.ID(apple.Class("NSURL")).Send(sel("fileURLWithPath:"), apple.NSString(dst))
			blk := objcblock.New(func(_ objc.Block, nsErr objc.ID) {
				if nsErr != 0 {
					apple.WithPool(func() {
						done <- apple.GoString(nsErr.Send(sel("localizedDescription")))
					})
					return
				}
				done <- ""
			})
			delegates[i].Send(sel("filePromiseProvider:writePromiseToURL:completionHandler:"), providers[i], dstURL, blk)
			blk.Release()
		})
		select {
		case errMsg := <-done:
			if filepath.Base(p) == "gone.pdf" {
				if !strings.Contains(errMsg, "offline") {
					t.Errorf("gone.pdf completion error = %q, want containing offline", errMsg)
				}
			} else {
				if errMsg != "" {
					t.Errorf("%s completion error = %q, want none", filepath.Base(p), errMsg)
				}
				got, err := os.ReadFile(dst)
				if err != nil {
					t.Fatalf("ReadFile(%q): %v", dst, err)
				}
				wantBody := "written for " + filepath.Base(p)
				if filepath.Base(p) == "there.png" {
					wantBody = "a picture"
				}
				if string(got) != wantBody {
					t.Errorf("%s copied body = %q, want %q", filepath.Base(p), string(got), wantBody)
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for writePromiseToURL for %s", filepath.Base(p))
		}
	}

	onMain(func() {
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		for _, prov := range providers {
			prov.Send(selRelease)
		}
	})
	macFilePromisesMu.Lock()
	for _, del := range delegates {
		if _, alive := macFilePromises[del]; alive {
			t.Errorf("delegate %#x leaked in macFilePromises after provider release", del)
		}
	}
	macFilePromisesMu.Unlock()

	// 2. Verify dropping onto an OnFileDrop view in the same app triggers LoadDragFile on drop (never on hover).
	_ = os.Remove(path("notes.txt"))
	_ = os.Remove(path("main.zzunknown"))
	mu.Lock()
	asked = nil
	mu.Unlock()

	var (
		eng    *engine.Engine
		window objc.ID
		s      *surface
		pb     objc.ID
		info   objc.ID
		srcID  objc.ID
	)
	onMain(func() {
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		eng = engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventFileDrop {
				dropped <- e.URIs
			}
		}})
		window = objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 300, 200), uint(0), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s = newSurface(Options{Width: 300, Height: 200}, false)
		s.engine = eng
		s.views = make([]*view, 3)
		s.animator = driver.NewAnimator(func(driver.Event) {})
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		target := s.create(driver.KindView, 1)
		s.views[1] = target
		target.native.Send(selSetFrame, apple.Rect(0, 0, 300, 200))
		target.frame, target.framed = driver.Bounds{Size: driver.Size{Width: 300, Height: 200}}, true
		s.native.Send(selAddSubview, target.native)
		target.setEvents(1<<driver.EventFileDrop | 1<<driver.EventFileDragEnter | 1<<driver.EventFileDragLeave)

		src := s.create(driver.KindView, 2)
		s.views[2] = src
		srcID = src.native
		activeMacFileDrags[srcID] = &macFileDragSession{paths: paths, load: loadFunc}

		pb = objc.ID(apple.Class("NSPasteboard")).Send(sel("pasteboardWithUniqueName"))
		pb.Send(sel("clearContents"))
		pbItems := objc.ID(apple.Class("NSMutableArray")).Send(selAlloc).Send(selInit)
		for _, p := range paths {
			prov := newFilePromiseProvider(p, loadFunc)
			pbItems.Send(sel("addObject:"), prov)
			prov.Send(selRelease)
		}
		pb.Send(sel("writeObjects:"), pbItems)
		pbItems.Send(selRelease)

		info = objc.ID(testDragInfoClass()).Send(selAlloc).Send(selInit)
		loc := objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), apple.CGPoint{X: 100, Y: 100}, objc.ID(0))
		activeDragInfo = testDragState{pasteboard: pb, location: loc, mask: nsDragOperationCopy, window: window, source: srcID}

		if op := objc.Send[uint](s.native, sel("draggingEntered:"), info); op != dragCopy {
			t.Fatalf("draggingEntered returned %d, want %d", op, dragCopy)
		}
		if _, err := os.Stat(path("notes.txt")); err == nil {
			t.Fatal("LoadDragFile ran during draggingEntered before drop")
		}
		mu.Lock()
		if len(asked) != 0 {
			t.Fatalf("LoadDragFile called %v during hover, want none", asked)
		}
		mu.Unlock()

		if !objc.Send[bool](s.native, sel("prepareForDragOperation:"), info) {
			t.Fatal("prepareForDragOperation returned false")
		}
		if !objc.Send[bool](s.native, sel("performDragOperation:"), info) {
			t.Fatal("performDragOperation returned false")
		}
		delete(activeMacFileDrags, srcID)
	})

	defer onMain(func() {
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		delete(activeMacFileDrags, srcID)
		activeDragInfo = testDragState{}
		if info != 0 {
			info.Send(selRelease)
		}
		if pb != 0 {
			pb.Send(sel("releaseGlobally"))
		}
		s.close()
		delete(views, s.native)
		s.native.Send(selRelease)
		window.Send(sel("close"))
		window.Send(selRelease)
		eng.Close()
	})

	var uris []string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		select {
		case uris = <-dropped:
		default:
			onMain(func() {
				pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
				defer pool.Send(sel("drain"))
				until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
				objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(sel("runUntilDate:"), until)
			})
			continue
		}
		break
	}
	if uris == nil {
		t.Fatal("timed out waiting for promised files drop")
	}
	if len(uris) != 3 {
		t.Fatalf("dropped %d files (%v), want 3", len(uris), uris)
	}
	want := []struct{ name, body string }{
		{"notes.txt", "written for notes.txt"},
		{"there.png", "a picture"},
		{"main.zzunknown", "written for main.zzunknown"},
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

	mu.Lock()
	gotAsked := slices.Clone(asked)
	mu.Unlock()
	for _, wantName := range []string{"notes.txt", "there.png", "main.zzunknown", "gone.pdf"} {
		if !slices.Contains(gotAsked, wantName) {
			t.Errorf("LoadDragFile was not called for %q (asked=%v)", wantName, gotAsked)
		}
	}
}
