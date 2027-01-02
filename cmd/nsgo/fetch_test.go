package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
	"github.com/nsgo-dev/nsgo/internal/prebuilt"
)

func TestFetchPackagingPins(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pin := func(manifest, key string) pinned {
		t.Helper()
		f, ok, err := prebuilt.Find(manifest, key)
		if err != nil || !ok {
			t.Fatalf("no pin for %s: %v", key, err)
		}
		return prebuiltPin(f)
	}
	ghostty := func(key string) pinned { return pin(prebuilt.Ghostty, key) }
	dex, jar := pin(androidruntime.Prebuilt, "classes.dex"), pin(androidruntime.Prebuilt, "classes.jar")
	for _, tc := range []struct {
		target string
		flags  []string
		pins   []pinned
	}{
		{"linux_x64", nil, []pinned{appImageRuntimes["amd64"], ghostty("linux-amd64")}},
		{"linux", nil, []pinned{appImageRuntimes["arm64"], ghostty("linux-arm64"), appImageRuntimes["amd64"], ghostty("linux-amd64")}},
		{"tui_linux_x64,linux_x64", nil, []pinned{ghostty("linux-amd64"), appImageRuntimes["amd64"]}},
		{"macos_universal,macos_arm64", nil, []pinned{ghostty("darwin-arm64"), ghostty("darwin-amd64")}},
		{"windows_x64,web", nil, []pinned{ghostty("windows-amd64"), ghostty("js-wasm")}},
		{"ios,tvos_simulator", nil, []pinned{ghostty("ios-arm64"), ghostty("tvossimulator-arm64")}},
		{"ios", []string{"-embed"}, []pinned{ghostty("ios-arm64"), ghostty("iossimulator-arm64"), ghostty("iossimulator-amd64"), ghostty("ioscatalyst-arm64"), ghostty("ioscatalyst-amd64")}},
		{"android_arm64", nil, []pinned{dex, jar, ghostty("android-arm64")}},
		{"android_x64", nil, []pinned{dex, jar}},
		{"watchos,miniprogram", nil, nil},
	} {
		t.Run(strings.Join(append([]string{tc.target}, tc.flags...), " "), func(t *testing.T) {
			args := append([]string{"-test.run=^TestCLIProcess$", "--", "fetch", "-target", tc.target}, tc.flags...)
			cmd := exec.CommandContext(t.Context(), exe, args...)
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "NSGO_CLI_PROCESS=1", "NSGO_DELEGATED=1", downloadsURLEnv+"=")
			out, err := cmd.CombinedOutput()
			var want strings.Builder
			for _, pin := range tc.pins {
				want.WriteString(pin.name + "\t" + pin.url + "\t" + pin.sha256 + "\n")
			}
			if err != nil || string(out) != want.String() {
				t.Fatalf("fetch output = %q, %v; want %q", out, err, want.String())
			}
		})
	}
}

// TestFetchDownloads takes the files from a mirror and lists them there, as a list another tool downloads from must.
func TestFetchDownloads(t *testing.T) {
	pin, _, err := prebuilt.Find(prebuilt.Ghostty, "js-wasm")
	if err != nil {
		t.Fatal(err)
	}
	dir, asked := prebuiltMirror(t, map[string][]byte{pin.Name: repoGhostty(t, "js-wasm")})
	var out strings.Builder
	if err := fetchPins(t.Context(), &out, "web", false, false); err != nil {
		t.Fatal(err)
	}
	if want := os.Getenv(downloadsURLEnv) + pin.Name; !strings.Contains(out.String(), "\t"+want+"\t") || len(asked()) != 0 {
		t.Fatalf("fetch printed %q and asked for %v; want %s listed alone", out.String(), asked(), want)
	}
	if err := fetchPins(t.Context(), &out, "web", false, true); err != nil {
		t.Fatal(err)
	}
	if entries, err := filepath.Glob(filepath.Join(dir, "libghostty-vt-*.wasm")); err != nil || len(entries) != 1 || filepath.Base(entries[0]) != pin.Name {
		t.Fatalf("downloaded %v, %v", entries, err)
	}
}
