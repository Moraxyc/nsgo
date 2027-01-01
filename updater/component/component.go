// Package component verifies and stages what an application gets besides its own updates, signed with nsgo sign updates: standalone desktop executables (Request) and the installers of other apps (App). It is independent of the application's updater, and the caller starts what it staged and handles rollback.
package component

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/appcast"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
	"github.com/nsgo-dev/nsgo/internal/updatemanifest"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

// Request identifies the exact release the caller expects. Give each component its own App ID, distinct from the application's and from other components signed by the same keys.
type Request struct {
	App, Version string
	// Target is a desktop target as written to the manifest, such as linux_x64.
	Target string
	// ManifestURL is the HTTPS location against which relative package URLs resolve.
	ManifestURL string
}

// Binary is a standalone executable selected from a verified manifest.
type Binary struct {
	update driver.Update
}

// Verify checks the signed manifest and selects exactly one binary matching the request. It does not make network requests or select a newer version.
func (r Request) Verify(data []byte, keys ...updatekey.PublicKey) (Binary, error) {
	if r.App == "" || r.Version == "" || !desktop(r.Target) {
		return Binary{}, errors.New("component: expected an app ID, version and desktop target")
	}
	f, base, err := verify(data, r.App, r.ManifestURL, keys)
	if err != nil {
		return Binary{}, err
	}
	var selected Binary
	for _, release := range f.Releases {
		if release.Version != r.Version {
			continue
		}
		for _, p := range release.Targets[r.Target] {
			if p.Kind != updatemanifest.Binary {
				continue
			}
			if selected.update.Download != "" {
				return Binary{}, fmt.Errorf("component: multiple binaries for %s %s", r.Version, r.Target)
			}
			if selected.update, err = download(r.App, release, p, base); err != nil {
				return Binary{}, err
			}
		}
	}
	if selected.update.Download == "" {
		return Binary{}, fmt.Errorf("component: no binary for %s %s", r.Version, r.Target)
	}
	return selected, nil
}

// Size returns the signed size in bytes.
func (b Binary) Size() int64 { return b.update.Size }

// SHA256 returns the signed SHA-256 digest in lowercase hex.
func (b Binary) SHA256() string { return b.update.SHA256 }

// Download stages a file in the component's private directory and checks its size and SHA-256. The caller owns the returned file, including its permissions and removal. Nothing is run or scheduled for installation.
func (b Binary) Download(ctx context.Context, dir string) (string, error) {
	if dir == "" {
		return "", errors.New("component: expected a staging directory")
	}
	return updatedownload.DownloadUnregistered(ctx, b.update, dir, nil)
}

// App is another app whose installer the application offers, such as a companion of its own.
type App struct {
	// ID is the other app's nsgo.yaml id, which its manifest names.
	ID string
	// Target is a desktop target as written to the manifest, such as linux_x64.
	Target string
	// Kinds are the kinds of installer the caller can open, as nsgo sign updates names them, such as deb and appimage, the preferred first.
	Kinds []string
	// ManifestURL is the HTTPS location against which relative package URLs resolve.
	ManifestURL string
}

// Installer is an app's installer selected from a verified manifest.
type Installer struct {
	update driver.Update
	kind   string
	build  string
}

// ErrNoInstaller is what App.Newest fails with when a verified manifest lists no installer the caller can open, as before the other app's first release for a target.
var ErrNoInstaller = errors.New("component: no installer")

// Newest checks the signed manifest and selects the installer of the newest release that has one of a.Kinds for a.Target, or answers ErrNoInstaller. It looks at the default stream alone and passes over a phased rollout, which paces updates of installed copies. It does not make network requests.
func (a App) Newest(data []byte, keys ...updatekey.PublicKey) (Installer, error) {
	if a.ID == "" || !desktop(a.Target) || len(a.Kinds) == 0 {
		return Installer{}, errors.New("component: expected an app ID, desktop target and kinds of installer")
	}
	f, base, err := verify(data, a.ID, a.ManifestURL, keys)
	if err != nil {
		return Installer{}, err
	}
	var newest updatemanifest.Release
	var pkg updatemanifest.Package
	for _, release := range f.Releases {
		if release.Channel != "" || newest.Build != "" && appcast.Compare(release.Build, newest.Build) <= 0 {
			continue
		}
		if p, ok := a.installer(release.Targets[a.Target]); ok {
			newest, pkg = release, p
		}
	}
	if newest.Build == "" {
		return Installer{}, fmt.Errorf("%w of %s for %s", ErrNoInstaller, a.ID, a.Target)
	}
	u, err := download(a.ID, newest, pkg, base)
	return Installer{update: u, kind: string(pkg.Kind), build: newest.Build}, err
}

// installer is the package of the first of a.Kinds that packages has.
func (a App) installer(packages []updatemanifest.Package) (updatemanifest.Package, bool) {
	for _, kind := range a.Kinds {
		if updatemanifest.Kind(kind) == updatemanifest.Binary {
			continue
		}
		if i := slices.IndexFunc(packages, func(p updatemanifest.Package) bool { return string(p.Kind) == kind }); i >= 0 {
			return packages[i], true
		}
	}
	return updatemanifest.Package{}, false
}

// Version returns the version of the release the installer belongs to.
func (i Installer) Version() string { return i.update.Version }

// Build returns the build number of the release the installer belongs to, which orders releases: a caller that already has the app installed compares it with the installed build, as two releases can share a version.
func (i Installer) Build() string { return i.build }

// Kind returns the kind of the installer, one of App.Kinds.
func (i Installer) Kind() string { return i.kind }

// Size returns the signed size in bytes.
func (i Installer) Size() int64 { return i.update.Size }

// Download stages the installer in a private directory of the caller's and checks its size and SHA-256. progress, when not nil, hears how many bytes of the signed size have arrived, on a goroutine of the download's. The file keeps the extension its installer is known by, and the caller owns it, including its permissions and removal. Nothing is run, and the application's own update is left alone.
func (i Installer) Download(ctx context.Context, dir string, progress func(loaded, total int64)) (string, error) {
	if dir == "" {
		return "", errors.New("component: expected a staging directory")
	}
	return updatedownload.DownloadUnregistered(ctx, i.update, dir, func(p driver.UpdateDownloadProgress) {
		if progress != nil {
			progress(p.Loaded, p.Total)
		}
	})
}

// verify reads the manifest at manifestURL, signed by keys, of the app id.
func verify(data []byte, id, manifestURL string, keys []updatekey.PublicKey) (*updatemanifest.File, *url.URL, error) {
	base, err := url.Parse(manifestURL)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil {
		return nil, nil, errors.New("component: expected an HTTPS manifest URL")
	}
	f, err := updatemanifest.Parse(data)
	if err != nil {
		return nil, nil, fmt.Errorf("component: %w", err)
	}
	if err := f.Verify(keys...); err != nil {
		return nil, nil, fmt.Errorf("component: %w", err)
	}
	if f.App != id {
		return nil, nil, fmt.Errorf("component: expected %q, got %q", id, f.App)
	}
	return f, base, nil
}

// desktop reports whether target is one of a desktop system.
func desktop(target string) bool {
	system, _, _ := strings.Cut(target, "_")
	return system == "macos" || system == "windows" || system == "linux"
}

// download is what the downloader takes for package p of release.
func download(id string, release updatemanifest.Release, p updatemanifest.Package, base *url.URL) (driver.Update, error) {
	u, err := p.Resolve(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return driver.Update{}, errors.New("component: invalid package URL")
	}
	return driver.Update{App: id, Version: release.Version, Download: u.String(), Size: p.Size, SHA256: p.SHA256}, nil
}
