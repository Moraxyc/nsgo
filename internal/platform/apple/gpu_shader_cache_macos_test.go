//go:build darwin && !ios

package apple

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

const shaderCacheMark = "shader cache: "

func mainBundleID() string {
	return GoString(objc.ID(Class("NSBundle")).Send(sel("mainBundle")).Send(sel("bundleIdentifier")))
}

// TestShaderCacheChild is the program that the tests below run.
func TestShaderCacheChild(t *testing.T) {
	if os.Getenv("NSGO_SHADER_CACHE_CHILD") == "" {
		t.Skip("runs for TestHeadlessShaderCache")
	}
	say := func(what, value string) { fmt.Printf("%s%s=%s\n", shaderCacheMark, what, value) }
	withPool(func() { say("before", mainBundleID()) })
	onShaderCacheIdentifier = func() { say("during", mainBundleID()) }
	h, err := newGPUHeadless(driver.GPUViewConfig{}, 1, 1, func(*driver.GPUEvent) {})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	withPool(func() { say("after", mainBundleID()) })
	say("claimed", shaderCacheIdentifier())
	dev, gen := retainMetalDevice()
	defer dev.Send(selRelease)
	// The directory is kept for what is compiled once the identifier is gone.
	lib, err := gpuGetMetalLibrary(dev, gen, strings.Replace(shaderCacheProbe, "nsgo_shader_cache", "nsgo_shader_later", 1), false)
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Send(selRelease)
	// Only what is mapped is this process's own: Metal opens its cache without close-on-exec, so the files of the process that started this one are open here too.
	files, err := exec.CommandContext(t.Context(), "/usr/sbin/lsof", "-a", "-d", "txt", "-Fn", "-p", fmt.Sprint(os.Getpid())).Output()
	if len(files) == 0 {
		t.Fatalf("lsof: %v", err)
	}
	for line := range strings.Lines(string(files)) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "n"); ok && strings.Contains(path, "/com.apple.metal/") {
			say("file", path)
		}
	}
}

func runShaderCacheChild(t *testing.T, exe string) map[string]string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestShaderCacheChild$")
	cmd.Env = append(os.Environ(), "NSGO_SHADER_CACHE_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	said := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if rest, ok := strings.CutPrefix(line, shaderCacheMark); ok {
			what, value, _ := strings.Cut(strings.TrimSpace(rest), "=")
			said[what] += value + "\n"
		}
	}
	for what := range said {
		said[what] = strings.TrimSpace(said[what])
	}
	t.Logf("%v", said)
	return said
}

func copyTestBinary(t *testing.T, to string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestHeadlessShaderCache(t *testing.T) {
	if !loadMetal() {
		t.Skip("no Metal device")
	}
	// The children inherit the shader cache that this compile opens.
	dev, gen := retainMetalDevice()
	defer dev.Send(selRelease)
	lib, err := gpuGetMetalLibrary(dev, gen, strings.Replace(shaderCacheProbe, "nsgo_shader_cache", "nsgo_shader_parent", 1), false)
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Send(selRelease)
	t.Run("bare", func(t *testing.T) {
		exe := filepath.Join(t.TempDir(), "tool")
		copyTestBinary(t, exe)
		got := runShaderCacheChild(t, exe)
		if got["before"] != "" || got["after"] != "" {
			t.Errorf("identifier before %q and after %q, want none", got["before"], got["after"])
		}
		if got["claimed"] == "" || got["during"] != got["claimed"] {
			t.Errorf("identifier during the first compile %q, want %q", got["during"], got["claimed"])
		}
		if got["file"] == "" {
			t.Skip("this machine keeps no shader cache")
		}
		for file := range strings.Lines(got["file"]) {
			if !strings.Contains(file, "/"+got["claimed"]+"/") {
				t.Errorf("shader cache %s, want it under %s", strings.TrimSpace(file), got["claimed"])
			}
		}
	})
	t.Run("bundled", func(t *testing.T) {
		const id = "dev.nsgo.test.shadercache"
		contents := filepath.Join(t.TempDir(), "Tool.app", "Contents")
		exe := filepath.Join(contents, "MacOS", "tool")
		copyTestBinary(t, exe)
		plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + id + `</string><key>CFBundleExecutable</key><string>tool</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>`
		if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
			t.Fatal(err)
		}
		got := runShaderCacheChild(t, exe)
		if got["before"] != id || got["after"] != id || got["during"] != "" {
			t.Errorf("identifier before %q and after %q, want %s, and none taken (%q)", got["before"], got["after"], id, got["during"])
		}
		if strings.Contains(got["file"], got["claimed"]) {
			t.Errorf("shader cache of a bundled program moved to %s", got["file"])
		}
	})
}
