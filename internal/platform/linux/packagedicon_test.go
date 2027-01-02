//go:build linux && !android && !nsgo_steam && !nsgo_noupdates

package linux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindIconReadsEachPackagesIcon(t *testing.T) {
	const id = "com.example.hello"
	pngOf := func(name string) string { return "\x89PNG\r\n\x1a\n" + name }
	for name, c := range map[string]struct {
		files map[string]string
		exe   string
		env   map[string]string
		want  string
	}{
		"a Linux package": {
			files: map[string]string{"usr/share/icons/hicolor/512x512/apps/" + id + ".png": pngOf("512"), "usr/share/icons/hicolor/256x256/apps/" + id + ".png": pngOf("256")},
			exe:   "opt/hello/hello", env: map[string]string{"XDG_DATA_DIRS": "relative:ROOT/usr/share"}, want: pngOf("256"),
		},
		"a Flatpak": {
			files: map[string]string{"app/share/icons/hicolor/512x512/apps/" + id + ".png": pngOf("flatpak")},
			exe:   "app/bin/hello", want: pngOf("flatpak"),
		},
		"an AppImage": {
			files: map[string]string{"mount/.DirIcon": pngOf("AppImage")},
			exe:   "mount/hello", env: map[string]string{"APPDIR": "ROOT/mount"}, want: pngOf("AppImage"),
		},
		"beside the executable": {
			files: map[string]string{"hello/" + id + ".png": pngOf("beside")},
			exe:   "hello/hello", want: pngOf("beside"),
		},
		"another app's AppImage": {
			files: map[string]string{"mount/.DirIcon": pngOf("other")},
			exe:   "opt/hello/hello", env: map[string]string{"APPDIR": "ROOT/mount"},
		},
		"another format": {
			files: map[string]string{"hello/" + id + ".png": "<svg/>"},
			exe:   "hello/hello",
		},
		"none": {exe: "opt/hello/hello"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for file, data := range c.files {
				file = filepath.Join(root, file)
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			getenv := func(key string) string {
				value := c.env[key]
				if value == "" && key == "XDG_DATA_DIRS" {
					value = "ROOT/empty"
				}
				return strings.ReplaceAll(value, "ROOT", root)
			}
			if got := string(findIcon(id, filepath.Join(root, c.exe), getenv)); got != c.want {
				t.Errorf("icon = %q, want %q", got, c.want)
			}
		})
	}
	if got := packagedIcon("../" + id); got != nil {
		t.Errorf("an ID with a path gave %q", got)
	}
}
