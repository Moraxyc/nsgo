//go:build linux && !android && !nsgo_steam && !nsgo_noupdates

package linux

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// packagedIcon is the PNG icon that the package of the app id put beside its executable, as an AppImage does, or in the hicolor theme, as Linux packages and Flatpaks do, nil without one.
func packagedIcon(id string) []byte {
	if id == "" || strings.ContainsRune(id, filepath.Separator) {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return findIcon(id, exe, os.Getenv)
}

func findIcon(id, exe string, getenv func(string) string) []byte {
	dir := filepath.Dir(exe)
	files := []string{filepath.Join(dir, id+".png")}
	// A child of another app's AppImage has its APPDIR.
	if appDir := getenv("APPDIR"); filepath.IsAbs(appDir) && strings.HasPrefix(exe, filepath.Clean(appDir)+string(filepath.Separator)) {
		files = append(files, filepath.Join(appDir, ".DirIcon"))
	}
	shares := getenv("XDG_DATA_DIRS")
	if shares == "" {
		shares = "/usr/local/share:/usr/share"
	}
	home := getenv("XDG_DATA_HOME")
	if home == "" {
		home = filepath.Join(getenv("HOME"), ".local", "share")
	}
	for _, share := range append([]string{filepath.Join(filepath.Dir(dir), "share"), home}, filepath.SplitList(shares)...) {
		if !filepath.IsAbs(share) {
			continue
		}
		for _, size := range []int{256, 512, 128} {
			side := strconv.Itoa(size)
			files = append(files, filepath.Join(share, "icons", "hicolor", side+"x"+side, "apps", id+".png"))
		}
	}
	for _, file := range files {
		if data, err := os.ReadFile(file); err == nil && bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
			return data
		}
	}
	return nil
}
