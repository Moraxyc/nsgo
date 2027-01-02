//go:build linux && !android

package linux

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// flatpakLoginEntry is the host's file the Background portal keeps a Flatpak's
// autostart in, "" unless the app's own filesystem permissions, such as
// --filesystem=xdg-config/autostart:ro, show it. hostConfig is the host's
// XDG_CONFIG_HOME, which Flatpak passes on where the user set one.
func flatpakLoginEntry(info flatpakInfo, hostConfig, home string) string {
	if info.appID == "" {
		return ""
	}
	config := hostConfig
	if !filepath.IsAbs(config) {
		if !filepath.IsAbs(home) {
			return ""
		}
		config = filepath.Join(home, ".config")
	}
	dir := filepath.Join(config, "autostart")
	for _, grant := range info.filesystems {
		// Flatpak writes a permission the user took back as "!home".
		name, _, _ := strings.Cut(grant, ":")
		switch name = path.Clean(name); {
		case name == "home" || name == "host" || name == "~":
			// The home directory and all of the host's leave nothing of it out.
		case name == "xdg-config" || name == "xdg-config/autostart":
		case strings.HasPrefix(name, "~/") && within(dir, filepath.Join(home, name[2:])):
		case filepath.IsAbs(name) && within(dir, name):
		default:
			continue
		}
		return filepath.Join(dir, info.appID+".desktop")
	}
	return ""
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// readLoginEntry reports whether the autostart entry at path starts the app.
// visible is false where its folder is not there: Flatpak shows no folder that
// was missing as the app started, though the portal may have made one since.
func readLoginEntry(path string) (enabled, visible bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		info, statErr := os.Stat(filepath.Dir(path))
		return false, os.IsNotExist(err) && statErr == nil && info.IsDir()
	}
	return desktopEntryStarts(data), true
}

// desktopEntryStarts reports whether a session starts the autostart entry data
// holds: desktops' settings turn one off with Hidden or GNOME's key rather than
// delete it.
func desktopEntryStarts(data []byte) bool {
	group, found := "", false
	for line := range bytes.Lines(data) {
		text := strings.TrimSpace(string(line))
		if strings.HasPrefix(text, "[") {
			group = text
			found = found || group == "[Desktop Entry]"
			continue
		}
		key, value, ok := strings.Cut(text, "=")
		if !ok || group != "[Desktop Entry]" {
			continue
		}
		switch key, value = strings.TrimSpace(key), strings.TrimSpace(value); {
		case key == "Hidden" && value == "true", key == "X-GNOME-Autostart-enabled" && value == "false":
			return false
		}
	}
	return found
}
