//go:build windows && !nsgo_steam && !nsgo_noupdates

package windows

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"golang.org/x/sys/windows/registry"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
	"github.com/nsgo-dev/nsgo/internal/platform/updatefeed"
	"github.com/nsgo-dev/nsgo/internal/platform/updates"
)

// winUpdateConfig is how the app updates, which prepareUpdates keeps: a check reads the release manifest through the app's mirrors (updatefeed), package updater downloads and verifies the package it lists, and installPackage runs the release's setup once the app quits or replaces a portable executable.
var winUpdateConfig updates.Config

// winLegacyPreferences are the choices WinSparkle, which direct builds before NSGo's own updater updated with, kept in the registry, which package updater moves into its own partition once.
var winLegacyPreferences *driver.UpdatePreference

// ResolveUpdates finds out, once as the app starts, where the running copy came from and how it updates, which decide, the app's update policy, chooses (updates.ResolveWindows). A build that reads no release manifest, as a store's, looks only for the MSIX package it runs from.
func ResolveUpdates(c updates.Config, decide func(driver.UpdateOrigin) driver.UpdateAction) updates.Config {
	exe, _ := os.Executable()
	found := windowsCopy(c, exe)
	if !c.ReadsManifest() && found.MSIX == "" {
		return c
	}
	return updates.ResolveWindows(c, found, updates.DirWritable, decide)
}

func prepareUpdates(c updates.Config, _ uintptr) {
	winUpdateConfig, winLegacyPreferences = c, nil
	driver.PackagedIcon = func() []byte { return moduleIcon(0) }
	if !c.ReadsManifest() {
		return
	}
	winLegacyPreferences = readLegacyPreferences(winSparkleKey(c.ID))
	// An update that replaced this portable executable moved the one it replaced aside; the process that ran it has exited by now (restart.Await).
	if err := updates.RemoveOldExecutable(c.Origin.Path); err != nil {
		logging.Warnf("nsgo: updates: %v", err)
	}
	if c.Checks(false) {
		enableHTTP()
		enableHTTPToFile()
		if !c.PageOnly {
			updatedownload.PatchBase = windowsPatchBase
			updatedownload.Enable()
		}
	}
}

// windowsPatchBase is the portable executable the update replaces, which a patch from its version's executable applies to; "" for a copy the setup installed, whose files are no package.
func windowsPatchBase(driver.Update) string {
	c := winUpdateConfig
	if c.PageOnly || c.Action != driver.UpdateActionReplace || c.Origin.Kind != driver.UpdateOriginPortable {
		return ""
	}
	return c.Origin.Path
}

func updaterStatus() driver.UpdaterState {
	state := winUpdateConfig.State(false)
	state.Legacy = winLegacyPreferences
	return state
}

// setUpdatePreference does nothing: package updater keeps the preferences.
func (w *window) setUpdatePreference(*driver.UpdatePreference) {}

func (w *window) checkForUpdates(_ bool, id uint32, r driver.UpdateRequest) {
	c := winUpdateConfig
	updates.Answer(id, func(ctx context.Context) driver.Update {
		return updatefeed.Find(ctx, c, r, updatefeed.Windows(c))
	}, w.engine.Dispatch)
}

func (w *window) installPackage(id uint32, path string) {
	if !winUpdateConfig.ReadsManifest() {
		w.engine.Dispatch(driver.NoPackageInstaller(id))
		return
	}
	c, dispatch := winUpdateConfig, w.engine.Dispatch
	go func() {
		err := installUpdate(c, path)
		ev := driver.Event{Kind: driver.EventFiles, Count: id, Finished: err == nil}
		if err != nil {
			ev.Text = err.Error()
		}
		dispatch(ev)
	}()
}

// installUpdate installs the package at path, which package updater downloaded and verified against the release manifest, as the update policy chose for c's copy: the release's setup becomes what restarting the app runs, so it runs once the app's quit request handlers approve the restart package updater asks for next, or as the app exits without restarting (RunStagedSetup), and a portable executable takes the running one's place now, to start at the next launch. A package the updater did not verify, or one the policy did not choose, fails closed.
func installUpdate(c updates.Config, path string) error {
	verified, ok := updatedownload.LookupVerified(path)
	if !ok {
		return errors.New("updater: package was not verified by the updater")
	}
	defer updatedownload.ForgetVerified(path)
	switch {
	case c.PageOnly:
	case c.Action == driver.UpdateActionPackage && driver.SetupInstalled(c.Origin):
		restarter := setupRestarter{setup: path}
		switch prev := driver.AppRestarter.(type) {
		case setupRestarter:
			restarter.then = prev.then
		case driver.Restarter:
			restarter.then = prev
		}
		driver.AppRestarter = restarter
		stagedSetup.Store(&path)
		return nil
	case c.Action == driver.UpdateActionReplace && c.Origin.Kind == driver.UpdateOriginPortable:
		if err := updates.ReplaceExecutable(path, c.Origin.Path, verified.SHA256); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			logging.Warnf("nsgo: updates: %v", err)
		}
		return nil
	}
	return errors.New("updater: the update policy does not install this package over this copy")
}

// restartAfter is the variable internal/restart names the exiting process in, which NSGo's setup waits for before it closes the app's processes.
const restartAfter = "NSGO_RESTART_AFTER"

// setupRestarter restarts an app whose update is the release's setup by running that setup quietly, /S, which replaces the installed files once this process exits and starts the app again, /RELAUNCH. If the setup cannot start, then restarts the app as it was.
type setupRestarter struct {
	setup string
	then  driver.Restarter
}

func (r setupRestarter) RestartApp(args []string) error {
	stagedSetup.Store(nil)
	err := startSetup(r.setup, "/S", "/RELAUNCH")
	if err == nil {
		return nil
	}
	if r.then == nil {
		return err
	}
	logging.Errorf("nsgo: %v", err)
	return r.then.RestartApp(args)
}

// stagedSetup is the release's setup installUpdate staged, until a restart runs it.
var stagedSetup atomic.Pointer[string]

// RunStagedSetup runs the release's setup installUpdate staged quietly, /S, once the app exits without restarting, as when a quit request handler cancelled the restart package updater asked for and the app later quits, or the app installs the update as it quits (updater.InstallOnQuit); it does not start the app again. It runs none as the session ends, which could stop the setup half done.
func RunStagedSetup() {
	setup := stagedSetup.Swap(nil)
	if setup == nil || sessionEnded.Load() {
		return
	}
	if err := startSetup(*setup, "/S"); err != nil {
		logging.Errorf("nsgo: %v", err)
	}
}

// startSetup starts setup with args, telling it this process, which it waits for before it closes the app's processes.
func startSetup(setup string, args ...string) error {
	cmd := exec.Command(setup, args...)
	cmd.Dir = filepath.Dir(setup)
	cmd.Env = append(os.Environ(), restartAfter+"="+strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("updates: start the release's setup: %w", err)
	}
	return cmd.Process.Release()
}

// winSparkleKey is the current user's key WinSparkle kept the settings of the app with id under, in direct builds before NSGo's own updater.
func winSparkleKey(id string) string { return `Software\` + id + `\WinSparkle` }

// readLegacyPreferences reads the choices WinSparkle kept under the current user's key path: whether it checks on its own (CheckForUpdates, "1" or "0") and the release channel NSGo kept beside it (NSGoReleaseChannel). It is nil when WinSparkle kept neither.
func readLegacyPreferences(path string) *driver.UpdatePreference {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	var p driver.UpdatePreference
	if text, _, err := key.GetStringValue("CheckForUpdates"); err == nil {
		if on, err := strconv.ParseBool(strings.TrimSpace(text)); err == nil {
			p.AutomaticChecks = &on
		}
	} else if n, _, err := key.GetIntegerValue("CheckForUpdates"); err == nil {
		on := n != 0
		p.AutomaticChecks = &on
	}
	if name, _, err := key.GetStringValue("NSGoReleaseChannel"); err == nil {
		p.Channel = &name
	}
	if p.AutomaticChecks == nil && p.Channel == nil {
		return nil
	}
	return &p
}
