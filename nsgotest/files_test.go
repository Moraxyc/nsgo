package nsgotest_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/mobile"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSaveFilePreflight(t *testing.T) {
	refusal := errors.New("the app owns this file")
	for _, test := range []struct {
		name  string
		err   error
		bytes string
	}{
		{name: "approved", bytes: "new file"},
		{name: "refused", err: refusal, bytes: "old file"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.txt")
			if err := os.WriteFile(path, []byte("old file"), 0o600); err != nil {
				t.Fatal(err)
			}
			var scope *core.Scope
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				scope = cx
				return core.View{}
			})
			app.SaveFile = func(r nsgotest.FileSave) string {
				if !r.Preflight {
					t.Error("the save request did not ask for a preflight check")
				}
				return path
			}
			checks, completions := 0, 0
			app.Post(func() {
				scope.SaveFile(core.SaveOptions{
					Name: "report.txt", Data: []byte("new file"),
					Accept: func(chosen string) error {
						checks++
						if b, err := os.ReadFile(chosen); chosen != path || err != nil || string(b) != "old file" {
							t.Errorf("preflight target %q holds %q, %v", chosen, b, err)
						}
						return test.err
					},
				}, func(saved bool, chosen string, err error) {
					completions++
					if saved != (test.err == nil) || chosen != path || err != test.err {
						t.Errorf("save answered %v, %q, %v", saved, chosen, err)
					}
				})
			})
			app.Settle()
			if checks != 1 || completions != 1 {
				t.Errorf("ran %d checks and answered %d times", checks, completions)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != test.bytes {
				t.Errorf("saved file holds %q, %v", b, err)
			}
		})
	}
}

func TestSaveFilePreflightCancellationAndWriteFailure(t *testing.T) {
	for _, test := range []struct {
		name      string
		choose    func(*testing.T) string
		checks    int
		wantError bool
	}{
		{name: "cancelled", choose: func(*testing.T) string { return "" }},
		{
			name: "write failure",
			choose: func(t *testing.T) string {
				return filepath.Join(t.TempDir(), "missing", "report.txt")
			},
			checks: 1, wantError: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := test.choose(t)
			var scope *core.Scope
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				scope = cx
				return core.View{}
			})
			app.SaveFile = func(nsgotest.FileSave) string { return path }
			checks, completions := 0, 0
			app.Post(func() {
				scope.SaveFile(core.SaveOptions{
					Name: "report.txt", Data: []byte("new file"),
					Accept: func(chosen string) error {
						checks++
						if chosen != path {
							t.Errorf("preflight target %q, want %q", chosen, path)
						}
						return nil
					},
				}, func(saved bool, chosen string, err error) {
					completions++
					if saved || chosen != "" || (err != nil) != test.wantError {
						t.Errorf("save answered %v, %q, %v", saved, chosen, err)
					}
				})
			})
			app.Settle()
			if checks != test.checks || completions != 1 {
				t.Errorf("ran %d checks and answered %d times, want %d checks and one answer", checks, completions, test.checks)
			}
		})
	}
}

func TestSaveFileRecordsStart(t *testing.T) {
	start := t.TempDir()
	out := filepath.Join(start, "report.txt")
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	var seen []string
	app.SaveFile = func(r nsgotest.FileSave) string {
		seen = append(seen, r.Start)
		return out
	}
	app.Post(func() {
		scope.SaveFile(core.SaveOptions{Name: "report.txt", Start: start, Data: []byte("ok")}, nil)
		scope.SaveFile(core.SaveOptions{Name: "relative.txt", Start: "relative/dir", Data: []byte("ok")}, nil)
	})
	app.Settle()
	if len(seen) != 2 || seen[0] != start || seen[1] != "" {
		t.Fatalf("SaveFile callback starts = %q, want [%q \"\"]", seen, start)
	}
	if len(app.Saves) != 2 || app.Saves[0].Start != start || app.Saves[1].Start != "" {
		t.Fatalf("app.Saves starts = [%q %q], want [%q \"\"]", app.Saves[0].Start, app.Saves[1].Start, start)
	}
}

func TestSaveFilePreflightWithoutAccept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.txt")
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	app.SaveFile = func(r nsgotest.FileSave) string {
		if !r.Preflight {
			t.Error("the save request did not ask for a preflight check")
		}
		return path
	}
	var saved bool
	var gotPath string
	var gotErr error
	app.Post(func() {
		scope.SaveFile(core.SaveOptions{
			Name:      "report.txt",
			Data:      []byte("approved"),
			Preflight: true,
		}, func(ok bool, chosen string, err error) {
			saved, gotPath, gotErr = ok, chosen, err
		})
	})
	app.Settle()
	if !saved || gotPath != path || gotErr != nil {
		t.Fatalf("save answered %v, %q, %v", saved, gotPath, gotErr)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "approved" {
		t.Fatalf("saved file holds %q, %v", b, err)
	}
}

func TestSavePhotoRecordsPhotoSave(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, nsgotest.Environment(core.Environment{OS: core.OSAndroid}))
	const uri = "content://media/external/images/media/7"
	app.SaveFile = func(r nsgotest.FileSave) string {
		if !r.Photo || r.Name != "pic.png" || r.MIME != "image/png" {
			t.Errorf("unexpected photo save: %+v", r)
		}
		return uri
	}
	var saved bool
	var gotPath string
	var gotErr error
	app.Post(func() {
		mobile.SavePhoto(scope, mobile.PhotoSaveOptions{Name: "pic.png", Data: []byte("PNG")}, func(ok bool, path string, err error) {
			saved, gotPath, gotErr = ok, path, err
		})
	})
	app.Settle()
	if !saved || gotPath != uri || gotErr != nil {
		t.Fatalf("SavePhoto answered %v, %q, %v", saved, gotPath, gotErr)
	}
	if len(app.Saves) != 1 || !app.Saves[0].Photo {
		t.Fatalf("app.Saves = %+v, want one photo save", app.Saves)
	}
}

func TestSaveVideoRecordsVideoSave(t *testing.T) {
	t.Run("android source uri", func(t *testing.T) {
		var scope *core.Scope
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			scope = cx
			return core.View{}
		}, nsgotest.Environment(core.Environment{OS: core.OSAndroid}))
		const sourceURI = "content://com.android.externalstorage.documents/tree/primary%3AMovies/document/primary%3AMovies%2Ftake.mp4"
		const savedURI = "content://media/external/video/media/7"
		app.SaveFile = func(r nsgotest.FileSave) string {
			if !r.Video || r.Photo || r.Name != "take.mp4" || r.MIME != "video/mp4" || r.SourceURI != sourceURI || r.Path != "" || len(r.Data) != 0 {
				t.Errorf("unexpected video save: %+v", r)
			}
			return savedURI
		}
		var saved bool
		var gotPath string
		var gotErr error
		app.Post(func() {
			mobile.SaveVideo(scope, mobile.VideoSaveOptions{Name: "take.mp4", SourceURI: sourceURI}, func(ok bool, path string, err error) {
				saved, gotPath, gotErr = ok, path, err
			})
		})
		app.Settle()
		if !saved || gotPath != savedURI || gotErr != nil {
			t.Fatalf("SaveVideo answered %v, %q, %v", saved, gotPath, gotErr)
		}
		if len(app.Saves) != 1 || !app.Saves[0].Video || app.Saves[0].SourceURI != sourceURI {
			t.Fatalf("app.Saves = %+v, want one video save", app.Saves)
		}
	})

	t.Run("ios path", func(t *testing.T) {
		clip := filepath.Join(t.TempDir(), "take.mov")
		if err := os.WriteFile(clip, []byte("moov"), 0o600); err != nil {
			t.Fatal(err)
		}
		var scope *core.Scope
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			scope = cx
			return core.View{}
		}, nsgotest.Environment(core.Environment{OS: core.OSIOS}))
		const assetID = "A1B2C3D4-E5F6/L0/002"
		app.SaveFile = func(r nsgotest.FileSave) string {
			if !r.Video || r.Photo || r.Name != "take.mov" || r.MIME != "video/quicktime" || r.Path != clip {
				t.Errorf("unexpected iOS video save: %+v", r)
			}
			return assetID
		}
		var saved bool
		var gotPath string
		var gotErr error
		app.Post(func() {
			mobile.SaveVideo(scope, mobile.VideoSaveOptions{Path: clip}, func(ok bool, path string, err error) {
				saved, gotPath, gotErr = ok, path, err
			})
		})
		app.Settle()
		if !saved || gotPath != assetID || gotErr != nil {
			t.Fatalf("SaveVideo answered %v, %q, %v", saved, gotPath, gotErr)
		}
		if len(app.Saves) != 1 || !app.Saves[0].Video || app.Saves[0].Path != clip {
			t.Fatalf("app.Saves = %+v, want one iOS video save", app.Saves)
		}
	})
}

func TestChooseSaveDestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(path, []byte("old file"), 0o600); err != nil {
		t.Fatal(err)
	}
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux}))
	app.SaveFile = func(r nsgotest.FileSave) string {
		if !r.ChooseOnly || r.Path != "" || r.Data != nil || r.Name != "report.txt" {
			t.Errorf("destination request = %+v", r)
		}
		return path
	}
	var chosen []string
	app.Post(func() {
		scope.ChooseSaveDestination(core.SaveOptions{Name: "report.txt", Data: []byte("ignored")}, func(p string, err error) {
			if err != nil {
				t.Errorf("ChooseSaveDestination: %v", err)
			}
			chosen = append(chosen, p)
		})
	})
	app.Settle()
	if len(chosen) != 1 || chosen[0] != path {
		t.Fatalf("chose %q, want [%q]", chosen, path)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "old file" {
		t.Errorf("destination holds %q, %v; want it untouched", b, err)
	}

	app.SaveFile = func(nsgotest.FileSave) string { return "" }
	app.Post(func() {
		scope.ChooseSaveDestination(core.SaveOptions{Name: "report.txt"}, func(p string, err error) {
			if p != "" || err != nil {
				t.Errorf("cancelled choice answered %q, %v", p, err)
			}
		})
	})
	app.Settle()

	refused := errors.New("destination is reserved")
	app.SaveFile = func(nsgotest.FileSave) string { return path }
	var refusedPath string
	var refusedErr error
	app.Post(func() {
		scope.ChooseSaveDestination(core.SaveOptions{
			Name:   "report.txt",
			Accept: func(string) error { return refused },
		}, func(p string, err error) {
			refusedPath, refusedErr = p, err
		})
	})
	app.Settle()
	if refusedPath != "" || !errors.Is(refusedErr, refused) {
		t.Fatalf("refused choice answered %q, %v; want \"\", %v", refusedPath, refusedErr, refused)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "old file" {
		t.Errorf("destination holds %q, %v after refusal; want it untouched", b, err)
	}
}

func TestChooseSaveDestinationWithoutPaths(t *testing.T) {
	for _, env := range []core.Environment{
		{OS: core.OSAndroid},
		{OS: core.OSIOS},
		{OS: core.OSWeb},
		{OS: core.OSLinux, Simulated: true},
	} {
		var scope *core.Scope
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			scope = cx
			return core.View{}
		}, nsgotest.Environment(env))
		app.SaveFile = func(nsgotest.FileSave) string {
			t.Errorf("asked for a destination on %+v", env)
			return ""
		}
		var got error
		app.Post(func() {
			scope.ChooseSaveDestination(core.SaveOptions{Name: "report.txt"}, func(_ string, err error) { got = err })
		})
		app.Settle()
		if !errors.Is(got, errors.ErrUnsupported) {
			t.Fatalf("ChooseSaveDestination on %+v = %v, want Unavailable", env, got)
		}
	}
}

// TestSetPickErrorFailsEveryPicker checks that each picker hands the app the error with nothing picked, still records the request, and answers as before once the error is gone (#6760).
func TestSetPickErrorFailsEveryPicker(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.txt")
	file := []core.File{{Path: path}}
	save := core.SaveOptions{Name: "report.txt", Data: []byte("new")}
	for _, test := range []struct {
		name     string
		pick     func(cx *core.Scope, done func(got int, err error))
		requests func(app *nsgotest.App) int
	}{
		{"files", func(cx *core.Scope, done func(int, error)) {
			cx.PickFiles(core.PickFilesOptions{}, func(files []core.File, err error) { done(len(files), err) })
		}, func(app *nsgotest.App) int { return len(app.FilePicks) }},
		{"media", func(cx *core.Scope, done func(int, error)) {
			cx.PickMedia(core.PickMediaOptions{}, func(files []core.File, err error) { done(len(files), err) })
		}, func(app *nsgotest.App) int { return len(app.MediaPicks) }},
		{"folders", func(cx *core.Scope, done func(int, error)) {
			cx.PickDirectories(core.PickDirectoriesOptions{Persist: true}, func(dirs []core.Directory, err error) { done(len(dirs), err) })
		}, func(app *nsgotest.App) int { return len(app.DirectoryPicks) }},
		{"save", func(cx *core.Scope, done func(int, error)) {
			cx.SaveFile(save, func(saved bool, path string, err error) {
				if saved != (path != "") {
					t.Errorf("saved %v at %q", saved, path)
				}
				done(len(path), err)
			})
		}, func(app *nsgotest.App) int { return len(app.Saves) }},
		{"save destination", func(cx *core.Scope, done func(int, error)) {
			cx.ChooseSaveDestination(save, func(path string, err error) { done(len(path), err) })
		}, func(app *nsgotest.App) int { return len(app.Saves) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			var scope *core.Scope
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				scope = cx
				return core.View{}
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}))
			asked := 0
			app.PickFiles = func(nsgotest.FilePick) []core.File { asked++; return file }
			app.PickMedia = func(nsgotest.MediaPick) []core.File { asked++; return file }
			app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory {
				asked++
				return []core.Directory{{Path: dir}}
			}
			app.SaveFile = func(nsgotest.FileSave) string { asked++; return path }
			answers, got, failure := 0, 0, error(nil)
			pick := func() {
				app.Post(func() {
					test.pick(scope, func(n int, err error) { answers, got, failure = answers+1, n, err })
				})
				app.Settle()
			}

			app.SetPickError(errors.New("the picker failed"))
			pick()
			if answers != 1 || got != 0 || failure == nil || failure.Error() != "the picker failed" {
				t.Errorf("answered %d times with %d picked and %v, want once with nothing and the error", answers, got, failure)
			}
			if asked != 0 || len(app.PersistedDirectories) != 0 {
				t.Errorf("a failed pick asked the hook %d times and kept %d folders", asked, len(app.PersistedDirectories))
			}
			app.SetPickError(core.ErrNoFileChooser)
			pick()
			if !errors.Is(failure, core.ErrNoFileChooser) {
				t.Errorf("answered %v, want core.ErrNoFileChooser", failure)
			}
			app.SetPickError(nil)
			pick()
			if answers != 3 || got == 0 || failure != nil || asked != 1 {
				t.Errorf("without an error answered %d times with %d picked and %v after %d hook calls", answers, got, failure, asked)
			}
			if n := test.requests(app); n != 3 {
				t.Errorf("recorded %d requests, want 3", n)
			}
		})
	}
}

type testStreamCloser struct {
	r      io.Reader
	closed *atomic.Int32
}

func (c *testStreamCloser) Read(p []byte) (int, error) { return c.r.Read(p) }
func (c *testStreamCloser) Close() error               { c.closed.Add(1); return nil }

func TestSaveFileStreamingOpen(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks headless SaveFile streaming")
	}
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}))

	dir := t.TempDir()
	dest := filepath.Join(dir, "streamed.mp4")
	payload := bytes.Repeat([]byte("video-chunk-"), 2048)

	var opens, closes atomic.Int32
	app.SaveFile = func(r nsgotest.FileSave) string {
		if r.Open == nil || r.Name != "streamed.mp4" || r.MIME != "video/mp4" {
			t.Errorf("unexpected streaming save: %+v", r)
		}
		return dest
	}
	var saved bool
	var savedPath string
	var saveErr error
	app.Post(func() {
		scope.SaveFile(core.SaveOptions{
			Name: "streamed.mp4",
			Open: func() (io.ReadCloser, error) {
				opens.Add(1)
				return &testStreamCloser{r: bytes.NewReader(payload), closed: &closes}, nil
			},
		}, func(ok bool, path string, err error) {
			saved, savedPath, saveErr = ok, path, err
		})
	})
	app.Settle()
	if !saved || savedPath != dest || saveErr != nil {
		t.Fatalf("SaveFile = %v, %q, %v", saved, savedPath, saveErr)
	}
	if opens.Load() != 1 || closes.Load() != 1 {
		t.Fatalf("opens=%d closes=%d, want 1 and 1", opens.Load(), closes.Load())
	}
	if got, err := os.ReadFile(dest); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("saved bytes len=%d err=%v, want %d", len(got), err, len(payload))
	}

	// Cancelling the dialog or refusing preflight must not call Open.
	app.SaveFile = func(nsgotest.FileSave) string { return "" }
	app.Post(func() {
		scope.SaveFile(core.SaveOptions{
			Name: "cancelled.mp4",
			Open: func() (io.ReadCloser, error) {
				opens.Add(1)
				return io.NopCloser(strings.NewReader("never")), nil
			},
		}, func(ok bool, path string, err error) {
			saved, savedPath, saveErr = ok, path, err
		})
	})
	app.Settle()
	if saved || savedPath != "" || saveErr != nil || opens.Load() != 1 {
		t.Fatalf("cancel: saved=%v path=%q err=%v opens=%d", saved, savedPath, saveErr, opens.Load())
	}

	refused := errors.New("no overwrite")
	app.SaveFile = func(nsgotest.FileSave) string { return dest }
	app.Post(func() {
		scope.SaveFile(core.SaveOptions{
			Name: "streamed.mp4",
			Accept: func(string) error {
				return refused
			},
			Open: func() (io.ReadCloser, error) {
				opens.Add(1)
				return io.NopCloser(strings.NewReader("never")), nil
			},
		}, func(ok bool, path string, err error) {
			saved, savedPath, saveErr = ok, path, err
		})
	})
	app.Settle()
	if saved || savedPath != dest || !errors.Is(saveErr, refused) || opens.Load() != 1 {
		t.Fatalf("preflight refuse: saved=%v path=%q err=%v opens=%d", saved, savedPath, saveErr, opens.Load())
	}

	// Stream from a picked Directory via Directory.Open.
	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "front.mp4"), []byte("from-dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	picked := core.Directory{Path: srcDir}
	dirDest := filepath.Join(dir, "from-dir.mp4")
	app.SaveFile = func(nsgotest.FileSave) string { return dirDest }
	app.Post(func() {
		scope.SaveFile(core.SaveOptions{
			Name: "front.mp4",
			Open: func() (io.ReadCloser, error) { return picked.Open("front.mp4") },
		}, func(ok bool, path string, err error) {
			saved, savedPath, saveErr = ok, path, err
		})
	})
	app.Settle()
	if !saved || savedPath != dirDest || saveErr != nil {
		t.Fatalf("directory stream: saved=%v path=%q err=%v", saved, savedPath, saveErr)
	}
	if got, err := os.ReadFile(dirDest); err != nil || string(got) != "from-dir" {
		t.Fatalf("directory stream file = %q, %v", got, err)
	}
}

func TestSaveFileSourceURI(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks headless Android SourceURI save")
	}
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, nsgotest.Environment(core.Environment{OS: core.OSAndroid}))

	const srcURI = "content://com.android.externalstorage.documents/tree/primary%3ADashcam/document/primary%3ADashcam%2Fclip.mp4"
	const dstURI = "content://com.android.externalstorage.documents/document/primary%3AMovies%2Fclip.mp4"
	app.SaveFile = func(r nsgotest.FileSave) string {
		if r.SourceURI != srcURI || r.Path != "" || r.Name != "clip.mp4" || r.MIME != "video/mp4" {
			t.Errorf("unexpected SourceURI save: %+v", r)
		}
		return dstURI
	}

	var saved bool
	var savedPath string
	var saveErr error
	var accepted string
	app.Post(func() {
		scope.SaveFile(core.SaveOptions{
			Name:      "clip.mp4",
			SourceURI: srcURI,
			Accept: func(path string) error {
				accepted = path
				return nil
			},
		}, func(ok bool, path string, err error) {
			saved, savedPath, saveErr = ok, path, err
		})
	})
	app.Settle()
	if !saved || savedPath != dstURI || saveErr != nil || accepted != dstURI {
		t.Fatalf("SourceURI save = saved:%v path:%q err:%v accepted:%q", saved, savedPath, saveErr, accepted)
	}
	if len(app.Saves) != 1 || app.Saves[0].SourceURI != srcURI {
		t.Fatalf("app.Saves = %+v", app.Saves)
	}
}
