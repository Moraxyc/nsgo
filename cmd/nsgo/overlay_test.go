package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// checkOverlayImports checks that go reads want[i] as the app's imports under overlays[i], one after the other, with every file as old as the others.
// go indexes a package's imports under its files' names, sizes and modification times alone, once they are two seconds old.
func checkOverlayImports(t *testing.T, p *project, overlays []map[string]string, want []string) {
	t.Helper()
	var paths []string
	for _, files := range overlays {
		path, err := p.overlay(files)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := filepath.WalkDir(p.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return os.Chtimes(path, old, old)
	}); err != nil {
		t.Fatal(err)
	}
	for i, path := range paths {
		cmd := exec.CommandContext(t.Context(), "go", "list", "-e", "-overlay", path, "-f", "{{.Imports}}", ".")
		cmd.Dir = p.Dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go list: %v\n%s", err, out)
		}
		if got := strings.TrimSpace(string(out)); got != want[i] {
			t.Errorf("overlay %d: go reads the imports %s, want %s", i, got, want[i])
		}
	}
}
