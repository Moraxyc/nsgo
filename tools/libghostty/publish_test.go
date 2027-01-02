package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/prebuilt"
)

// fakeReleases is a GitHub's releases: the assets' SHA-256 by tag and name.
type fakeReleases map[string]map[string]string

func (f fakeReleases) Assets(tag string) (map[string]string, bool, error) {
	assets, ok := f[tag]
	return assets, ok, nil
}

func (f fakeReleases) Create(tag, _, _, _ string, files []string) error {
	f[tag] = map[string]string{}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		f[tag][filepath.Base(path)] = hex.EncodeToString(sum[:])
	}
	return nil
}

func TestPublishLibraries(t *testing.T) {
	root := t.TempDir()
	write := func(name, data string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Dir(libDir)+"/LICENSE", "notices")
	write(prebuilt.GhosttyPath, "old")
	for _, target := range targets[1:] {
		write(libDir+"/"+target.goos+"-"+target.goarch+"/"+target.name, target.zig)
	}
	gh := fakeReleases{}
	if err := publishLibraries(root, gh); err == nil || !strings.Contains(err.Error(), "-target js-wasm") || len(gh) != 0 {
		t.Fatalf("published without a target: %v, %v", gh, err)
	}
	write(libDir+"/js-wasm/ghostty-vt.wasm", "wasm")
	if err := publishLibraries(root, gh); err != nil {
		t.Fatal(err)
	}
	if assets := gh["prebuilt-ghostty-"+commit[:12]]; len(assets) != len(targets)+1 || assets["LICENSE"] == "" {
		t.Errorf("published %v", gh)
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(prebuilt.GhosttyPath)))
	if err != nil {
		t.Fatal(err)
	}
	// It writes the manifest the repository holds but for the files' sizes and hashes.
	shape := func(manifest string) string {
		var lines []string
		for line := range strings.Lines(manifest) {
			if f := strings.Fields(line); f[0] == "file" {
				line = strings.Join(f[:3], " ") + "\n"
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "")
	}
	if got, want := shape(string(data)), shape(prebuilt.Ghostty); got != want {
		t.Errorf("wrote\n%s\nwant the shape of internal/prebuilt/ghostty.txt\n%s", got, want)
	}
}

// TestManifestPinsTheCommit keeps the commit the binding names and the pinned builds together: changing it needs a build published with -publish.
func TestManifestPinsTheCommit(t *testing.T) {
	version, err := prebuilt.Version(prebuilt.Ghostty)
	if err != nil {
		t.Fatal(err)
	}
	if built, _, _ := strings.Cut(version, "-"); built != commit[:12] {
		t.Errorf("internal/prebuilt/ghostty.txt pins builds of Ghostty %s, and this tool builds %s: run go run ./tools/libghostty, then with -publish", version, commit[:12])
	}
	files, err := prebuilt.Parse(prebuilt.Ghostty)
	if err != nil {
		t.Fatal(err)
	}
	var pinned, built []string
	for _, f := range files {
		pinned = append(pinned, f.Key)
	}
	for _, target := range targets {
		built = append(built, target.goos+"-"+target.goarch)
	}
	slices.Sort(built)
	if !slices.Equal(pinned, built) {
		t.Errorf("the manifest pins %v, and this tool builds %v", pinned, built)
	}
}
