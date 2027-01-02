//go:build linux && !android && !nsgo_steam && !nsgo_noupdates

package linux

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/appimage"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
	"github.com/nsgo-dev/nsgo/internal/platform/updatefeed"
	"github.com/nsgo-dev/nsgo/internal/platform/updates"
)

func (w *window) installPackage(id uint32, path string) {
	dispatch := w.engine.Dispatch
	installUpdate(path, func(err error) {
		ev := driver.Event{Kind: driver.EventFiles, Count: id, Finished: err == nil}
		if err != nil {
			ev.Text = err.Error()
		}
		dispatch(ev)
	})
}

// installUpdate installs a verified Debian or Arch package through a hardened
// pkexec wrapper that stages into a root-owned 0700 directory and re-verifies
// SHA-256 before invoking dpkg/pacman, or atomically replaces the running
// AppImage while re-verifying SHA-256. Unverified paths, and packages the
// update policy did not choose for this copy (updates.LinuxOffers), fail
// closed, so pkexec never runs for a copy the policy left to its package
// manager, and a session where pkexec could not ask for administrator
// rights (elevationReady) fails before pkexec runs, saying why.
func installUpdate(path string, done func(error)) {
	c := updateConfig
	go func() {
		verified, ok := updatedownload.LookupVerified(path)
		if !ok {
			done(errors.New("updater: package was not verified by the updater"))
			return
		}
		defer updatedownload.ForgetVerified(path)
		if !updates.LinuxOffers(c, path) {
			done(errors.New("updater: the update policy does not install this package over this copy"))
			return
		}

		if updates.LinuxPackageFormat(path) == updates.LinuxPackageAppImage {
			done(updates.ReplaceAppImage(path, c.Origin.Path, verified.SHA256))
			return
		}
		args, err := updates.LinuxInstallCommand(path, verified.SHA256, verified.Size)
		if err != nil {
			done(err)
			return
		}
		if err := elevationReady(); err != nil {
			done(err)
			return
		}
		done(exec.Command(args[0], args[1:]...).Run())
	}()
}

// linuxPatchBase is the running AppImage when the update replaces it, which a patch from its version's package applies to; "" for a package dpkg or pacman installs, as the installed files are no package.
func linuxPatchBase(update driver.Update) string {
	if updates.LinuxPackageFormat(update.Download) != updates.LinuxPackageAppImage || !updates.LinuxOffers(updateConfig, update.Download) {
		return ""
	}
	return updateConfig.Origin.Path
}

// verifyLinuxDownloadedPackage checks embedded Debian, Arch, or AppImage
// metadata from the digest-verified open file descriptor before the
// download is committed, preventing downgrade and cross-package swap attacks.
func verifyLinuxDownloadedPackage(f *os.File, update driver.Update) error {
	kind := updates.LinuxPackageFormat(update.Download)
	if kind == updates.LinuxPackageNone {
		return errors.New("updater: unsupported Linux package format")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	currentVersion := updateConfig.Version
	if currentVersion == "" {
		currentVersion = update.Current
	}
	expect := updates.LinuxPackageExpectation{
		AppID:          updateConfig.ID,
		CurrentVersion: currentVersion,
		Arch:           runtime.GOARCH,
	}
	switch kind {
	case updates.LinuxPackageAppImage:
		if appimage.Path(exe) == "" {
			return errors.New("updater: app is not running from an AppImage")
		}
		if !updates.LinuxOffers(updateConfig, update.Download) {
			return errors.New("updater: the update policy does not install this package over this copy")
		}
	case updates.LinuxPackageDeb, updates.LinuxPackageArch:
		if appimage.Path(exe) != "" {
			return errors.New("updater: AppImage installation cannot install system packages")
		}
		if !updates.LinuxOffers(updateConfig, update.Download) || updateConfig.Origin.Package == "" {
			return errors.New("updater: the update policy does not install this package over this copy")
		}
		expect.PackageName = updateConfig.Origin.Package
	}
	return updates.VerifyLinuxPackage(f, kind, expect)
}

// configureUpdates readies the HTTP client the release manifest and packages are read with, unless the app hands the updater its own (updater/updatehttp), and the package downloader, once ResolveUpdates has found out how the copy updates.
func configureUpdates(c updates.Config) updates.Config {
	enableHTTP()
	driver.PackagedIcon = func() []byte { return packagedIcon(c.ID) }
	// Set once, before any check, as a download running in the background reads them.
	if c.ManifestKey != "" && !c.PageOnly {
		updatedownload.VerifyPackage = verifyLinuxDownloadedPackage
		updatedownload.PatchBase = linuxPatchBase
		updatedownload.Enable()
	}
	return c
}

// checkForUpdates reads the release manifest off the main thread and selects the package the update policy chose for this installation, or falls back to the release's page, as it does for a package pkexec could not get administrator rights to install (elevationReady).
func (w *window) checkForUpdates(id uint32, r driver.UpdateRequest) {
	c := updateConfig
	updates.Answer(id, func(ctx context.Context) driver.Update {
		c := elevatedConfig(c)
		return updatefeed.Find(ctx, c, r, updatefeed.Linux(c))
	}, w.engine.Dispatch)
}

// elevatedConfig is c offering the release's page instead of a package pkexec could not get administrator rights to install (elevationReady), as for a check, since an agent the session lacked as the app started may run since.
func elevatedConfig(c updates.Config) updates.Config {
	if c.Action == driver.UpdateActionPackage && !c.PageOnly && elevationReady() != nil {
		c.PageOnly = true
	}
	return c
}
