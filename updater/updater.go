//go:build !nsgo_steam

// Package updater keeps an app up to date the way its platform does. On
// direct Linux, Windows, Android and macOS builds, the app reads the
// release's signed manifest, nsgo-update.yaml, through the app's mirrors
// (Mirrors), and installs its package, verified by the SHA-256 the manifest
// lists, after confirmation: on Windows the release's setup, run once
// OnQuitRequest's handlers approve the restart, or its portable executable;
// on macOS the app copied from the release's disk image beside the running
// one, whose code signature it checks, swapped in once the app quits. Apple
// App Store builds offer their store page; Google Play handles a manual
// check with its native update flow.
package updater

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// Check checks for a newer version now, as a Check for Updates… item
// does, and shows what it finds in NSGo's update window (or an alert where
// the app has no windows): on Linux, Windows and direct Android and macOS
// the window installs the signed package after confirmation, on Google Play
// its native update flow runs, elsewhere it offers to open the newer
// version's page, says the app is up to date, or says the check failed. A
// download, install or an installed update waiting for Relaunch keeps its
// window, which Check brings forward instead of checking again. An app that
// presents updates itself uses Find and UpdaterStatus instead.
func Check(cx *core.Scope) {
	// The app's, as the window that asked may close before the update ends.
	cx = core.UpdaterApp(cx)
	if p := busyPrompt(cx); p != nil {
		p.show(true)
		return
	}
	if p := openCheckingPrompt(cx); p != nil {
		Find(cx, false, func(u Update) { presentWith(cx, false, u, p) })
		return
	}
	check(cx, false, nil)
}

// CheckInBackground checks without showing anything unless it finds a
// newer version, as the platforms' scheduled checks do.
func CheckInBackground(cx *core.Scope) { check(cx, true, nil) }

// CheckDaily's schedule: day is how long it leaves between its checks unless nsgo.yaml's updates.interval says otherwise, and retry how long after a check that failed, unless that interval is shorter.
const (
	day   = 24 * time.Hour
	retry = time.Hour
)

// CheckDaily keeps the time of its last check, in seconds since 1970, in
// a partition of the app's storage, which the app's own Storage neither
// lists nor clears.

// CheckDaily checks in the background, as CheckInBackground does, unless it has within the last day, or nsgo.yaml's updates.interval, so a newer version is offered once a day rather than at every start. On Linux, direct Windows, macOS and Android, and Apple App Store builds nsgo.Run calls CheckDaily as the app starts and as the user comes back to it when nsgo.yaml's updates.automatic is on. A check that failed, as one offline does, is tried again an hour later, or after the interval when that is shorter.
func CheckDaily(cx *core.Scope) {
	if !Status(cx).AutomaticChecks {
		return
	}
	interval := core.UpdaterStatus(cx).CheckInterval
	if interval <= 0 {
		interval = day
	}
	now := cx.WallTime()
	var kept core.Storage
	due := true
	// The partition is a scope's of its own, so the app's storage stays
	// whole, and is read untracked.
	part := cx.Child()
	part.Run(func() {
		part.ProvideStorage(schedulePartition, 0)
		kept = part.Storage()
		if text, ok := kept.GetItem(checkedKey); ok {
			if sec, err := strconv.ParseInt(text, 10, 64); err == nil {
				// A time ahead of now is a clock set back since: check.
				since := now.Sub(time.Unix(sec, 0))
				due = since < 0 || since >= interval
			}
		}
	})
	part.Dispose()
	if !due {
		return
	}
	keep := func(checked time.Time) {
		if err := kept.SetItem(checkedKey, strconv.FormatInt(checked.Unix(), 10)); err != nil {
			logging.Errorf("updater: %v", err)
		}
	}
	// Kept before the answer, so a call meanwhile does not check too.
	keep(now)
	if err := kept.SetItem(lastCheckKey, strconv.FormatInt(now.Unix(), 10)); err != nil {
		logging.Errorf("updater: %v", err)
	}
	check(cx, true, func(u Update) {
		if u.Err != nil {
			// Due again after retry rather than a day. A time ahead of now would count as a clock set back, and be due at once.
			keep(now.Add(min(retry, interval) - interval))
		}
	})
}

// Find checks for a newer release without showing anything, and done hears what it found on the app's graph goroutine, for an app that presents updates itself; Check is Find with NSGo's alerts. background checks as the scheduled checks do, applying phased rollouts to the installation's group, where a check the user asked for takes a phased release at once. Status reports that it runs (Checking) and what it found (Available, Releases, LastCheck). Where the platform's own updater shows what it finds in its windows, as Google Play's does, the answer says Shown; a web or mini program build answers Restart for an update the platform prepared.
func Find(cx *core.Scope, background bool, done func(Update)) {
	r := core.UpdateRequest{Background: background}
	manifest := false
	// Untracked, as a binding that checks would otherwise run again, and check again, as Checking changes.
	cx.Untrack(func() {
		r.Channel = Status(cx).Channel
		if releaseChannels(cx, core.UpdaterStatus(cx)) {
			// Linux, Windows, Android and direct macOS builds read the release manifest themselves, through the mirrors and with what the last check accepted.
			manifest = true
			r = withSources(cx, r)
			if background {
				r.RolloutID = rolloutID(cx)
			}
		}
	})
	cx.CheckForUpdates(r, func(c core.UpdateCheck) {
		if !c.Shown {
			if manifest {
				keepSources(cx, c)
			}
			if s := core.UpdaterStatus(cx); !s.NativePreferences && (s.Managed == ManagedSelf || s.Managed == ManagedPage) {
				if err := scheduleStorage(cx).SetItem(lastCheckKey, strconv.FormatInt(cx.WallTime().Unix(), 10)); err != nil {
					logging.Errorf("updater: %v", err)
				}
			}
			if c.Err == nil && c.Version == "" && !c.Restart && c.Managed != ManagedDevelopment && c.Managed != ManagedChannel && c.Managed != ManagedStore && !cx.UpdateActive() && busyPrompt(cx) == nil {
				// The running version is the newest, so a package staged for an earlier update has been installed or is out of date. One still downloading, installing or waiting for Relaunch stays.
				discardStaged(cx)
			}
		}
		if done != nil {
			done(updateOf(cx, c, installs(cx)))
		}
	})
}

// errNoPackage says Download was given an update this copy cannot install itself.
var errNoPackage = errors.New("updater: this copy cannot install the update itself; open its page")

// Download downloads u's package off the app's graph and main threads and verifies its size and SHA-256 against the signed release manifest, from the mirrors and then its origin, and done hears what failed, nil once it is ready to install (Install, InstallOnQuit). Status reports its Phase, PhaseDownloading then PhaseReady, and its Loaded and Total bytes, as does the platform's task progress bar. The work outlives the scope that asked, and done runs under the app's root scope. u must be one this copy installs itself (Size above 0), on Linux, Windows and Android; an update the platform prepared (Restart) is ready at once. Downloading while another update downloads or installs fails; downloading the one already ready succeeds at once, and another replaces it.
func Download(cx *core.Scope, u Update, done func(error)) {
	download(cx, u, func(_ *core.Scope, err error) {
		if done != nil {
			done(err)
		}
	})
}

// download is Download whose done also hears the scope it runs under: the app's root scope once the download started, else cx.
func download(cx *core.Scope, u Update, done func(app *core.Scope, err error)) {
	finish := func(app *core.Scope, err error) {
		if err != nil && !errors.Is(err, context.Canceled) {
			logging.Errorf("updater: %v", err)
		}
		done(app, err)
	}
	if !u.Restart && (u.Size <= 0 || u.check.Download == "" || !installs(cx)) {
		finish(cx, errNoPackage)
		return
	}
	if cx.UpdateActive() {
		finish(cx, errors.New("updater: an update is already downloading or installing"))
		return
	}
	if staged, path, ok := core.StagedUpdate(cx); ok && sameUpdate(staged, u.check) {
		if _, err := os.Stat(path); path == "" || err == nil {
			finish(cx, nil)
			return
		}
	}
	dir, isTemp := "", false
	if !u.Restart {
		discardCommittedStaged(cx)
		var err error
		if dir, isTemp, err = prepareStaging(cx); err != nil {
			finish(cx, err)
			return
		}
	}
	core.DownloadUpdateInBackground(cx, u.check, dir, func(app *core.Scope, _ string, err error) {
		if err != nil && isTemp {
			removeTempStaging(dir)
		}
		finish(app, err)
		goOn(app)
	})
}

// goOn runs what the user chose in the update window while an update downloaded or installed (core.ChooseUpdate), once nothing does any more, unless whoever started it took it.
func goOn(app *core.Scope) {
	if app.UpdateActive() {
		return
	}
	if chosen := core.TakeChosenUpdate(app); chosen != nil {
		chosen(app)
	}
}

// sameUpdate reports whether a and b name the same package of the same version.
func sameUpdate(a, b core.UpdateCheck) bool {
	return a.Version == b.Version && a.Restart == b.Restart && a.Download == b.Download && a.SHA256 == b.SHA256
}

// Install installs the update Download readied now, and done hears what failed: on Linux it hands the package to dpkg or pacman, which ask for administrator rights through pkexec, or replaces the AppImage, then restarts into the new version once the app's OnQuitRequest handlers agree; on Windows it replaces a portable executable, or for a copy NSGo's setup installed has the restart run the release's setup quietly, and restarts the same way, and a handler that cancels leaves the setup to run as the app next quits; on macOS it stages the new bundle from the disk image or zip beside the app's and restarts the same way, swapping the bundles as the app quits, even when a handler cancels the restart; on Android it opens the system's package installer, which asks the user and restarts the app itself; an update the platform prepared restarts. done runs under the app's root scope. A failed install keeps the update ready, so the app can try again or offer Release.Page.
func Install(cx *core.Scope, done func(error)) {
	install(cx, func(_ *core.Scope, err error) {
		if done != nil {
			done(err)
		}
	})
}

// install is Install whose done also hears the app's root scope, which it runs under.
func install(cx *core.Scope, done func(app *core.Scope, err error)) {
	installStaged(cx, func(app *core.Scope, staged core.UpdateCheck, path string, err error) {
		if err == nil && restartAfterInstall(app, staged) {
			defer app.RequestRestart()
		}
		done(app, err)
	})
}

// installStaged installs a staged update and hands each outcome to done
// without asking the app to restart: the update window shows its Ready
// view, whose Relaunch asks for the restart, while Install restarts once
// done returns.
func installStaged(cx *core.Scope, done func(app *core.Scope, staged core.UpdateCheck, path string, err error)) {
	core.InstallStagedUpdate(cx, func(app *core.Scope, staged core.UpdateCheck, path string, err error) {
		if err != nil {
			logging.Errorf("updater: %v", err)
		} else if sys := app.Env().OS(); staged.Restart || sys == core.OSLinux || sys == core.OSMacOS {
			installed(path)
		}
		done(app, staged, path, err)
		if err != nil {
			goOn(app)
		}
	})
}

// restartAfterInstall reports whether installing staged restarts the app
// once done returns: Android opens its installer, which restarts the app
// itself, and every other platform restarts or runs the release's setup as
// the app quits.
func restartAfterInstall(app *core.Scope, staged core.UpdateCheck) bool {
	sys := app.Env().OS()
	return staged.Restart || sys == core.OSLinux || sys == core.OSMacOS || sys == core.OSWindows
}

// InstallOnQuit has the update Download readied install as the app next quits, on Linux, Windows and macOS: once the app's OnQuitRequest handlers agreed to a quit the user or the system asked for, or to RequestQuit or RequestRestart, the app installs it before it quits, and the next launch runs the new version: Windows' setup installs it as the app exits, and starts it again only for a restart, and macOS stages the bundle and swaps it in once the app exits; a failure is logged and the app quits anyway. A forced quit, as at logout, and Quit, which asks no handler, leave it for the next time. Android, whose installer the user confirms with the app in front, installs only through Install. Downloading another update or finding the app up to date cancels it. A background check with AutomaticDownloads installs on quit only while AutomaticDownloads stays on; turning it off leaves the package staged.
func InstallOnQuit(cx *core.Scope) {
	installOnQuit(cx, false)
}

// installOnQuit registers the install on quit. automatic follows AutomaticDownloads at quit time, so turning automatic downloads off cancels a background download's install on quit while an app's own InstallOnQuit stays.
func installOnQuit(cx *core.Scope, automatic bool) {
	if sys := cx.Env().OS(); sys != core.OSLinux && sys != core.OSWindows && sys != core.OSMacOS || !installs(cx) {
		return
	}
	done := func(app *core.Scope, _ core.UpdateCheck, path string, err error) {
		if err != nil {
			logging.Errorf("updater: %v", err)
			return
		}
		// Windows' setup runs from where it was staged as the app exits.
		if app.Env().OS() == core.OSLinux {
			installed(path)
		}
	}
	if automatic {
		core.InstallStagedUpdateOnQuitWhen(cx, func(app *core.Scope) bool {
			return core.Untracked(app, func() bool { return Status(app).AutomaticDownloads })
		}, done)
		return
	}
	core.InstallStagedUpdateOnQuit(cx, done)
}

// installed removes a package its installer put into place, or macOS staged the bundle it holds beside the app's, and the temporary directory holding it.
func installed(path string) {
	if path == "" {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		logging.Errorf("updater: %v", err)
	}
	dir := filepath.Dir(path)
	tempStagingMu.Lock()
	temp := slices.Contains(tempStagingDirs, dir)
	tempStagingMu.Unlock()
	if temp {
		removeTempStaging(dir)
	}
}

// check finds an update and shows what it found, which answered, if any, hears first.
func check(cx *core.Scope, background bool, answered func(Update)) {
	if background && busyPrompt(cx) != nil {
		return
	}
	Find(cx, background, func(u Update) {
		if answered != nil {
			answered(u)
		}
		present(cx, background, u)
	})
}

// stagingDir is the directory under the app's cache that holds the packages Download stages, which only it writes.
const stagingDir = "nsgo.updater"

var (
	tempStagingMu   sync.Mutex
	tempStagingDirs []string
)

// prepareStaging returns where Download stages packages: under the
// app's private cache directory when set, or a unique 0700 temporary directory
// from os.MkdirTemp when CacheDir is empty (never a predictable path under
// os.TempDir).
func prepareStaging(cx *core.Scope) (dir string, isTemp bool, err error) {
	if cacheDir := cx.CacheDir(); cacheDir != "" {
		return filepath.Join(cacheDir, stagingDir), false, nil
	}
	dir, err = os.MkdirTemp("", "nsgo-updater-*")
	if err != nil {
		return "", false, err
	}
	tempStagingMu.Lock()
	tempStagingDirs = append(tempStagingDirs, dir)
	tempStagingMu.Unlock()
	return dir, true, nil
}

func removeTempStaging(dir string) {
	tempStagingMu.Lock()
	kept := tempStagingDirs[:0]
	for _, d := range tempStagingDirs {
		if d != dir {
			kept = append(kept, d)
		}
	}
	tempStagingDirs = kept
	tempStagingMu.Unlock()
	if err := os.RemoveAll(dir); err != nil {
		logging.Errorf("updater: %v", err)
	}
}

// discardStaged forgets the update Download readied and removes the packages it staged on Linux, Windows, macOS and Android. Android's installer reads one through a content URI after it starts, and Windows' setup runs from it as the app exits, so a package stays until the next download or a check that finds the app up to date.
func discardStaged(cx *core.Scope) {
	core.DiscardStagedUpdate(cx)
	if !installs(cx) {
		return
	}
	if cacheDir := cx.CacheDir(); cacheDir != "" {
		if err := os.RemoveAll(filepath.Join(cacheDir, stagingDir)); err != nil {
			logging.Errorf("updater: %v", err)
		}
	}
	tempStagingMu.Lock()
	dirs := tempStagingDirs
	tempStagingDirs = nil
	tempStagingMu.Unlock()
	for _, d := range dirs {
		if err := os.RemoveAll(d); err != nil {
			logging.Errorf("updater: %v", err)
		}
	}
}

// discardCommittedStaged removes previously committed update packages and any
// fallback temp directories while preserving resumable .part/.meta files in the
// cache staging directory so an interrupted update retry can resume via Range.
func discardCommittedStaged(cx *core.Scope) {
	if !installs(cx) {
		return
	}
	if cacheDir := cx.CacheDir(); cacheDir != "" {
		dir := filepath.Join(cacheDir, stagingDir)
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				name := e.Name()
				if strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".meta") || strings.HasSuffix(name, ".part.lock") {
					continue
				}
				if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
					logging.Errorf("updater: %v", err)
				}
			}
		}
	}
	tempStagingMu.Lock()
	dirs := tempStagingDirs
	tempStagingDirs = nil
	tempStagingMu.Unlock()
	for _, d := range dirs {
		if err := os.RemoveAll(d); err != nil {
			logging.Errorf("updater: %v", err)
		}
	}
}
