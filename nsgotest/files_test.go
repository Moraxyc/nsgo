package nsgotest_test

import (
	"errors"
	"os"
	"path/filepath"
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
