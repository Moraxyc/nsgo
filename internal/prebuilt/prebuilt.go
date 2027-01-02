// Package prebuilt reads the manifests that pin the native files NSGo cannot build with Go, which its GitHub releases hold, and names the folder nsgo keeps them in.
//
// A manifest's lines are `version V`, `url URL`, the release the files are in, and one `file KEY NAME SIZE SHA256` for each. A file has the same name in the release, in the folder and on a mirror, and the version in the name, so files of several NSGo versions share a folder.
package prebuilt

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Ghostty is the manifest of libghostty-vt's builds, whose keys are GOOS-GOARCH, with iossimulator, ioscatalyst, tvos and tvossimulator for the other Apple systems.
//
//go:embed ghostty.txt
var Ghostty string

// GhosttyPath is Ghostty's manifest in NSGo's module, for the tool to read the one of the module an app builds with.
const GhosttyPath = "internal/prebuilt/ghostty.txt"

// DirEnv names the folder the files are in, in place of the user's cache.
const DirEnv = "NSGO_DOWNLOADS_DIR"

// File is a file a manifest pins.
type File struct {
	Key, Name, URL string
	Size           int64
	SHA256         string
}

// Parse reads a manifest.
func Parse(manifest string) ([]File, error) {
	var files []File
	base := ""
	n := 0
	for line := range strings.Lines(manifest) {
		n++
		f := strings.Fields(line)
		switch {
		case len(f) == 0 || strings.HasPrefix(f[0], "#"):
		case f[0] == "version" && len(f) == 2:
		case f[0] == "url" && len(f) == 2:
			base = strings.TrimSuffix(f[1], "/")
		case f[0] == "file" && len(f) == 5 && base != "":
			size, err := strconv.ParseInt(f[3], 10, 64)
			if err != nil || size <= 0 || len(f[4]) != 64 || f[2] != filepath.Base(f[2]) {
				return nil, fmt.Errorf("prebuilt files: invalid line %d", n)
			}
			files = append(files, File{Key: f[1], Name: f[2], URL: base + "/" + f[2], Size: size, SHA256: f[4]})
		default:
			return nil, fmt.Errorf("prebuilt files: invalid line %d", n)
		}
	}
	return files, nil
}

// Version returns the version manifest names.
func Version(manifest string) (string, error) {
	for line := range strings.Lines(manifest) {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "version" {
			return f[1], nil
		}
	}
	return "", errors.New("prebuilt files: no version")
}

// Find returns the file manifest pins under key.
func Find(manifest, key string) (File, bool, error) {
	files, err := Parse(manifest)
	for _, f := range files {
		if f.Key == key {
			return f, true, err
		}
	}
	return File{}, false, err
}

// Dir is the folder the files are kept in: $NSGO_DOWNLOADS_DIR, or nsgo/downloads in the user's cache.
func Dir() (string, error) {
	if dir := os.Getenv(DirEnv); dir != "" {
		return dir, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "nsgo", "downloads"), nil
}
