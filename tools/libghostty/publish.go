package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/prebuilt"
	"github.com/nsgo-dev/nsgo/tools/internal/prebuiltrelease"
)

// publishLibraries publishes the libraries in root's libDir, unless a release holds them already, and pins them.
func publishLibraries(root string, gh prebuiltrelease.GitHub) error {
	r := prebuiltrelease.Release{
		Name:    "ghostty",
		Title:   "libghostty-vt",
		Version: commit[:12],
		Notes:   fmt.Sprintf("These are the builds of libghostty-vt that `base/terminal` loads, built by `go run ./tools/libghostty` from [Ghostty](https://github.com/ghostty-org/ghostty) at %s. `LICENSE` holds their notices.", commit),
		Comment: "The builds of libghostty-vt that base/terminal loads, by lib/'s directory. Their release's files never change: a new build gets a new version.",
	}
	for _, t := range targets {
		key := t.goos + "-" + t.goarch
		path := filepath.Join(root, filepath.FromSlash(libDir), key, t.name)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s is missing: a release holds every target, so build it first with -target %s", path, key)
		}
		r.Files = append(r.Files, prebuiltrelease.File{Key: key, Path: path, Asset: func(version string) string {
			return "libghostty-vt-" + version + "-" + key + filepath.Ext(t.name)
		}})
	}
	// The manifest lists its files by key.
	slices.SortFunc(r.Files, func(a, b prebuiltrelease.File) int { return strings.Compare(a.Key, b.Key) })
	r.Files = append(r.Files, prebuiltrelease.File{Path: filepath.Join(root, filepath.Dir(filepath.FromSlash(libDir)), "LICENSE"), Asset: func(string) string { return "LICENSE" }})
	manifest, err := r.Publish(gh)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, filepath.FromSlash(prebuilt.GhosttyPath)), []byte(manifest), 0o644)
}
