package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
	"github.com/nsgo-dev/nsgo/internal/prebuilt"
)

// The prebuilt files of NSGo's own that builds need and Go cannot build, libghostty-vt and the Android runtime: one in NSGo's module, as tools/libghostty and the runtime's build.sh write them, or else the one its manifest pins, downloaded as the other pinned files are (pinned.go).

// prebuiltPin is the download of a file a manifest pins.
func prebuiltPin(f prebuilt.File) pinned {
	return pinned{name: f.Name, url: f.URL, sha256: f.SHA256, maxBytes: f.Size}
}

// matches reports whether data is the pinned file.
func (r pinned) matches(data []byte) bool {
	return fmt.Sprintf("%x", sha256.Sum256(data)) == r.sha256
}

// ghosttyName is the file name of libghostty-vt for platform, a directory of the library package's lib/.
func ghosttyName(platform string) string {
	system, _, _ := strings.Cut(platform, "-")
	switch system {
	case "js":
		return "ghostty-vt.wasm"
	case "windows":
		return "ghostty-vt.dll"
	case "linux", "android":
		return "libghostty-vt.so"
	}
	return "libghostty-vt.dylib"
}

// errNoGhostty reports a platform libghostty-vt has no build for.
var errNoGhostty = errors.New("libghostty-vt has no build")

// ghosttyPin returns platform's pin in the manifest of the module that holds the library package's directory dir, which the app's terminal binds, not the tool's own.
func ghosttyPin(dir, platform string) (pinned, error) {
	data, err := os.ReadFile(filepath.Join(dir, "..", "..", "..", "..", filepath.FromSlash(prebuilt.GhosttyPath)))
	if errors.Is(err, fs.ErrNotExist) {
		// A module from before the manifest has every build in lib/.
		return pinned{}, fmt.Errorf("%w for %s", errNoGhostty, platform)
	}
	if err != nil {
		return pinned{}, err
	}
	f, ok, err := prebuilt.Find(string(data), platform)
	if err != nil {
		return pinned{}, err
	}
	if !ok {
		return pinned{}, fmt.Errorf("%w for %s", errNoGhostty, platform)
	}
	return prebuiltPin(f), nil
}

// ghosttyLibrary returns the path of platform's libghostty-vt for the library package in dir.
func ghosttyLibrary(ctx context.Context, dir, platform string) (string, error) {
	local := filepath.Join(dir, "lib", platform, ghosttyName(platform))
	if info, err := os.Stat(local); err == nil && info.Mode().IsRegular() {
		return local, nil
	}
	pin, err := ghosttyPin(dir, platform)
	if err != nil {
		return "", err
	}
	path, err := pin.fetch(ctx)
	if err != nil {
		return "", fmt.Errorf("libghostty-vt: %w", err)
	}
	return path, nil
}

// ghosttyInput fingerprints platform's libghostty-vt without downloading it.
func ghosttyInput(dir, platform string) string {
	local := filepath.Join(dir, "lib", platform, ghosttyName(platform))
	if info, err := os.Stat(local); err == nil {
		return fmt.Sprintf("ghostty %q %d %d\n", local, info.Size(), info.ModTime().UnixNano())
	}
	pin, err := ghosttyPin(dir, platform)
	if err != nil {
		return fmt.Sprintf("ghostty %q missing\n", local)
	}
	return fmt.Sprintf("ghostty pinned %s\n", pin.sha256)
}

// ghosttyOverlay returns the files go's -overlay adds so that a build embeds libghostty-vt, given the library package's directory and the files it embeds: none when it embeds none, as iOS's, or has the library already.
func ghosttyOverlay(ctx context.Context, dir string, embeds []string) (map[string]string, error) {
	platform := ""
	for _, file := range embeds {
		if strings.HasPrefix(file, "lib/") {
			platform = path.Base(path.Dir(file))
		}
		if path.Base(file) == ghosttyName(platform) {
			return nil, nil
		}
	}
	if platform == "" {
		return nil, nil
	}
	library, err := ghosttyLibrary(ctx, dir, platform)
	if err != nil {
		return nil, err
	}
	return map[string]string{filepath.Join(dir, "lib", platform, ghosttyName(platform)): library}, nil
}

// testedGhosttyOverlay is ghosttyOverlay for the packages nsgo test runs, whose dependencies it lists.
func testedGhosttyOverlay(ctx context.Context, p *project, env, tags, patterns []string) (map[string]string, error) {
	args := append([]string{"list", "-e", "-deps", "-test", "-f",
		fmt.Sprintf(`{{if eq .ImportPath %q}}{{.Dir}}{{range .EmbedFiles}}{{"\t"}}{{.}}{{end}}{{end}}`, ghosttyPackage)}, tagsArgs(tags)...)
	cmd := exec.CommandContext(ctx, "go", append(args, patterns...)...)
	cmd.Dir = p.Dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	if err != nil {
		// go test reports what does not load.
		return nil, nil
	}
	dir, embeds, _ := strings.Cut(string(bytes.TrimSpace(out)), "\t")
	if dir == "" {
		return nil, nil
	}
	return ghosttyOverlay(ctx, dir, strings.Split(embeds, "\t"))
}

// androidRuntime is the Java runtime's compiled classes: dex for apps, jar for the libraries host apps build with.
type androidRuntime struct{ dex, jar []byte }

// loadAndroidRuntime returns the runtime for the project in projectDir: the one in its NSGo module, if it is the pinned one or build.sh built it from the module's Java as it is now, or else the pinned one.
func loadAndroidRuntime(ctx context.Context, projectDir string) (androidRuntime, error) {
	files, err := prebuilt.Parse(androidruntime.Prebuilt)
	if err != nil {
		return androidRuntime{}, err
	}
	pins := map[string]pinned{}
	for _, f := range files {
		pins[f.Key] = prebuiltPin(f)
	}
	if dir := findNSGoModuleDir(ctx, projectDir); dir != "" {
		if rt, ok := builtAndroidRuntime(dir, pins); ok {
			return rt, nil
		}
	}
	var rt androidRuntime
	for name, data := range map[string]*[]byte{"classes.dex": &rt.dex, "classes.jar": &rt.jar} {
		path, err := pins[name].fetch(ctx)
		if err == nil {
			*data, err = os.ReadFile(path)
		}
		if err != nil {
			return androidRuntime{}, fmt.Errorf("the Android runtime's %s: %w", name, err)
		}
	}
	return rt, nil
}

// builtAndroidRuntime reads the runtime in NSGo's module at root and reports whether loadAndroidRuntime takes it.
func builtAndroidRuntime(root string, pins map[string]pinned) (androidRuntime, bool) {
	android := filepath.Join(root, "internal", "platform", "android")
	dex, err := os.ReadFile(filepath.Join(android, "runtime", "classes.dex"))
	if err != nil {
		return androidRuntime{}, false
	}
	jar, err := os.ReadFile(filepath.Join(android, "runtime", "classes.jar"))
	if err != nil {
		return androidRuntime{}, false
	}
	rt := androidRuntime{dex, jar}
	if pins["classes.dex"].matches(dex) && pins["classes.jar"].matches(jar) {
		return rt, true
	}
	built, err := androidruntime.JarSourceHash(jar)
	if err != nil || built == "" {
		return androidRuntime{}, false
	}
	source, err := androidruntime.SourceHash(filepath.Join(android, "java"))
	return rt, err == nil && source == built
}
