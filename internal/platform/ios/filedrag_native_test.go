//go:build ios && !tvos && nsgotest

package ios_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestFileDragLeavesTheApp drags files the app writes only once the other app reads them.
func TestFileDragLeavesTheApp(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS has no drag interactions")
	}
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	if err := os.WriteFile(path("there.png"), []byte("a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	var files *core.Signal[[]string]
	var disabled *core.Signal[bool]
	ended := make(chan core.DragOperation, 4)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		files, disabled = core.NewSignalFunc(cx, []string{path("notes.txt"), path("there.png"), path("main.zzunknown"), path("gone.pdf")}, slices.Equal[[]string]), core.NewSignal(cx, false)
		return core.View{TestID: "source", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}, Disabled: disabled.Get,
			Desktop: core.DesktopViewProps{DragFiles: files.Get, OnDragFilesEnd: func(op core.DragOperation) { ended <- op },
				LoadDragFile: func(_ context.Context, file string) error {
					switch filepath.Base(file) {
					case "there.png":
						return nil
					case "gone.pdf":
						return errors.New("the computer is asleep")
					}
					return os.WriteFile(file, []byte("written for "+filepath.Base(file)), 0o600)
				}}}
	})
	id := app.Find("id:source").ID
	drag, ok := ios.BeginFileDragForTest(id)
	if !ok {
		t.Fatal("the view has no drag interaction")
	}
	if drag.Items != 4 || drag.StaysInApp {
		t.Fatalf("%d items, stays in the app %v; want 4 that may leave it", drag.Items, drag.StaysInApp)
	}
	for i, want := range [][]string{{"public.plain-text", "public.data"}, {"public.png", "public.data"}, {"public.data"}, {"com.adobe.pdf", "public.data"}} {
		if !slices.Equal(drag.Types[i], want) {
			t.Errorf("item %d has types %v, want %v", i, drag.Types[i], want)
		}
		if drag.Drops[i] == "" {
			t.Errorf("OnFileDrop refuses item %d, of types %v", i, drag.Types[i])
		}
	}
	if _, err := os.Stat(path("notes.txt")); err == nil {
		t.Error("the file was written before anything asked for it")
	}
	for i, want := range []struct{ name, content string }{{"notes.txt", "written for notes.txt"}, {"there.png", "a picture"}, {"main.zzunknown", "written for main.zzunknown"}} {
		if name, content, err := drag.Load(i); err != nil || name != want.name || content != want.content {
			t.Errorf("item %d arrived as %q holding %q (%v), want %q holding %q", i, name, content, err, want.name, want.content)
		}
	}
	if _, _, err := drag.Load(3); err == nil || !strings.Contains(err.Error(), "asleep") {
		t.Errorf("a file the app could not write arrived with error %v", err)
	}
	drag.End(2) // UIDropOperationCopy
	if op := <-ended; op != core.DragCopied {
		t.Errorf("the drag ended %v, want copied", op)
	}

	app.Post(func() { disabled.Set(true) })
	app.Settle()
	if drag, _ := ios.BeginFileDragForTest(id); drag != nil && drag.Items != 0 {
		t.Errorf("a disabled view drags %d files out", drag.Items)
	}
	app.Post(func() { disabled.Set(false); files.Set(nil) })
	app.Settle()
	if _, ok := ios.BeginFileDragForTest(id); ok {
		t.Error("a view that offers no files still has a drag interaction")
	}
}

// TestValueDragStaysInTheApp keeps a view's DragValue from other apps.
func TestValueDragStaysInTheApp(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS has no drag interactions")
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{TestID: "source", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}, DragValue: "film"}
	})
	drag, ok := ios.BeginFileDragForTest(app.Find("id:source").ID)
	if !ok {
		t.Fatal("the view has no drag interaction")
	}
	defer drag.End(0)
	if drag.Items != 1 || !drag.StaysInApp || !slices.Equal(drag.Drops, []string{""}) {
		t.Errorf("%d items, stays in the app %v, dropped as %v; want one that stays and is no file", drag.Items, drag.StaysInApp, drag.Drops)
	}
}
