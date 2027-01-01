package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An AppImage, <slug>-<version>-linux-<arch>.AppImage, runs on any Linux
// with FUSE without installing: AppImage's type 2 runtime, a static
// executable nsgo downloads once, followed by a SquashFS image of the
// Linux package (squashfs.go) as an AppDir, with AppRun, a link to the
// app, and the desktop entry and icon at its top. GTK 4 comes from the
// system, as for the Debian and Arch packages.

// appImageRuntimes are AppImage's runtime for each architecture, Go's,
// under its MIT license.
var appImageRuntimes = map[string]pinned{
	"amd64": {
		name:     "appimage-runtime-20251108-x86_64",
		url:      "https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-x86_64",
		sha256:   "2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d",
		maxBytes: 16 << 20,
	},
	"arm64": {
		name:     "appimage-runtime-20251108-aarch64",
		url:      "https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-aarch64",
		sha256:   "00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444",
		maxBytes: 16 << 20,
	},
}

// linuxPackageSuffixes name the packages written beside the Linux
// package, which none of them holds.
var linuxPackageSuffixes = []string{".deb", ".pkg.tar.gz", ".AppImage", ".AppImage.zsync", ".tar.gz", ".flatpak"}

// isLinuxPackage reports whether a file at the top of the Linux package
// is one of the packages written from it.
func isLinuxPackage(rel string) bool {
	for _, s := range linuxPackageSuffixes {
		if strings.HasSuffix(rel, s) {
			return true
		}
	}
	return false
}

// buildAppImage writes the AppImage of the Linux package in dir, built for arch, Go's, beside it, and returns its path and zsync control file.
func buildAppImage(ctx context.Context, p *project, dir, arch string) (string, string, error) {
	update, err := p.appImageUpdate(ctx, arch)
	if err != nil {
		return "", "", err
	}
	runtimePath, err := appImageRuntimes[arch].fetch(ctx)
	if err != nil {
		return "", "", fmt.Errorf("AppImage's runtime: %w", err)
	}
	stage(ctx, "writing the AppImage")
	if keys := p.busActivationKeys(); len(keys) > 0 {
		detailIn(ctx, "the AppImage's desktop entry leaves out linux.desktop's %s: nothing installs a D-Bus service for an AppImage, so menus start it with Exec", strings.Join(keys, " and "))
	}
	entries, err := appDirEntries(p, dir)
	if err != nil {
		return "", "", err
	}
	root, err := sqfsTree(entries)
	if err != nil {
		return "", "", err
	}
	now := time.Now()
	image, err := squashfs(root, uint32(now.Unix()))
	if err != nil {
		return "", "", err
	}
	runtime, err := os.ReadFile(runtimePath)
	if err != nil {
		return "", "", err
	}
	if err := setAppImageUpdate(runtime, update); err != nil {
		return "", "", err
	}
	path := filepath.Join(dir, p.releaseName("linux_"+goArchName(arch), ".AppImage"))
	data := append(runtime, image...)
	if err := os.WriteFile(path, data, 0o755); err != nil {
		return "", "", err
	}
	control, err := zsyncControl(data, filepath.Base(path), now)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(path+".zsync", control, 0o644); err != nil {
		return "", "", err
	}
	return path, path + ".zsync", nil
}

// appDirEntries are the AppImage's files: the Linux package in dir, with
// AppRun starting the app, .DirIcon its icon, and usr/share holding the
// desktop entry, linked to the one at the top, the AppStream metadata,
// whose launchable names it there, and linux.share's files, as the Linux
// packages' /usr/share does. The desktop entry asks for no D-Bus activation
// (busActivationKeys).
func appDirEntries(p *project, dir string) ([]linuxPackageEntry, error) {
	entries, err := linuxDirEntries(p, dir)
	if err != nil {
		return nil, err
	}
	if keys := p.busActivationKeys(); len(keys) > 0 {
		for i, e := range entries {
			if e.name == p.ID+".desktop" {
				entries[i].data = withoutDesktopKeys(e.data, keys)
			}
		}
	}
	entries = append(entries, linuxPackageEntry{name: "AppRun", link: p.outputStem(), mode: 0o777})
	_, definitions, err := p.linuxFileTypes()
	if err != nil {
		return nil, err
	}
	if len(definitions) > 0 {
		entries = append(entries, linuxPackageEntry{name: "usr/share/mime/packages/" + p.ID + ".xml", data: definitions, mode: 0o644})
	}
	if _, err := os.Stat(filepath.Join(dir, p.ID+".png")); err == nil {
		entries = append(entries, linuxPackageEntry{name: ".DirIcon", link: p.ID + ".png", mode: 0o777})
	}
	share, err := p.linuxShareFiles()
	if err != nil {
		return nil, err
	}
	link := linuxPackageEntry{name: "usr/share/applications/" + p.ID + ".desktop", link: "../../../" + p.ID + ".desktop", mode: 0o777}
	err = p.addLinuxShare(append([]linuxPackageEntry{link}, share...), entries, func(e linuxPackageEntry) { entries = append(entries, e) })
	return entries, err
}

// linuxDirEntries are the files of the Linux package in dir, by their
// paths in it, without the packages written beside them.
func linuxDirEntries(p *project, dir string) ([]linuxPackageEntry, error) {
	var entries []linuxPackageEntry
	err := filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || file == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, file)
		rel = filepath.ToSlash(rel)
		if !strings.Contains(rel, "/") && isLinuxPackage(rel) {
			return nil
		}
		if d.IsDir() {
			entries = append(entries, linuxPackageEntry{name: rel, mode: 0o755, dir: true})
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(file)
			if err != nil {
				return err
			}
			entries = append(entries, linuxPackageEntry{name: rel, link: link, mode: 0o777})
			return nil
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		mode := int64(0o644)
		if rel == p.outputStem() || info.Mode()&0o111 != 0 {
			mode = 0o755
		}
		entries = append(entries, linuxPackageEntry{name: rel, data: data, mode: mode})
		return nil
	})
	return entries, err
}
