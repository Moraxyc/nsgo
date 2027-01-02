package nsgotest_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A pick without a limit hands the app everything the user chose, as a drop does.
func TestPicksHaveNoLimitOfTheirOwn(t *testing.T) {
	const chosen = 150
	dir := t.TempDir()
	files, dirs, uris := make([]core.File, chosen), make([]core.Directory, chosen), make([]string, chosen)
	for i := range chosen {
		p := filepath.Join(dir, fmt.Sprintf("%03d.txt", i))
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		files[i], dirs[i], uris[i] = core.File{Path: p}, core.Directory{Path: filepath.Join(dir, fmt.Sprint(i))}, "file://"+filepath.ToSlash(p)
	}
	got := map[string]int{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		button := func(name string, press func()) core.Node {
			return core.View{TestID: name, OnPress: func(core.PressEvent) { press() }, Children: []core.Node{core.Text{Content: name}}}
		}
		count := func(name string) func([]core.File, error) {
			return func(files []core.File, err error) {
				if err != nil {
					t.Errorf("%s: %v", name, err)
				}
				got[name] = len(files)
			}
		}
		return core.View{TestID: "drop", OnFileDrop: func(uris []string) { got["drop"] = len(uris) }, Children: []core.Node{
			button("files", func() { cx.PickFiles(core.PickFilesOptions{Multiple: true}, count("files")) }),
			button("media", func() { cx.PickMedia(core.PickMediaOptions{Multiple: true}, count("media")) }),
			button("directories", func() {
				cx.PickDirectories(core.PickDirectoriesOptions{Multiple: true}, func(dirs []core.Directory, err error) {
					if err != nil {
						t.Error(err)
					}
					got["directories"] = len(dirs)
				})
			}),
		}}
	})
	app.PickFiles = func(nsgotest.FilePick) []core.File { return files }
	app.PickMedia = func(nsgotest.MediaPick) []core.File { return files }
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return dirs }
	for _, name := range []string{"files", "media", "directories"} {
		app.Press("id:" + name)
	}
	app.DropFiles("id:drop", uris...)
	for _, name := range []string{"files", "media", "directories", "drop"} {
		if got[name] != chosen {
			t.Errorf("%s: the app got %d of the %d chosen", name, got[name], chosen)
		}
	}
}
