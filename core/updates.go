package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// UpdateCheck is what the platform's updater answers CheckForUpdates
// with.
type UpdateCheck struct {
	// Shown says the platform's own updater showed what it found in its
	// windows, as Google Play's in-app update flow does: it offers the
	// newer version, installs it and restarts the app. Capability is still set.
	Shown bool
	// Restart is updater's signal that the platform has an update ready to apply by restarting. Version may be empty when the platform hides it.
	Restart bool
	// Managed and Store are updater.CapabilityOf's synchronous capability.
	Managed UpdaterManaged
	Store   string
	// App and Current are the app's name and running version.
	App, Current string
	// Version is the newer version found, "" when Current is the newest or Restart is true and the platform exposes no version label, and URL the page that gets it: the App Store's on iOS, the release's elsewhere.
	Version, URL string
	// Download is the package for Version at its origin, when this target can install it itself, and Sources where it is read from, in order: the mirrors, then Download. SHA256 and Size, which the verified release manifest lists, decide whether the bytes read are the package.
	Download string
	Sources  []string
	SHA256   string
	Size     int64
	// Patches make the package from earlier versions' packages, which a download applies to the installed copy when it is one of them.
	Patches []UpdatePatch
	// Source and Accepted are what package updater keeps for its next check (UpdateRequest).
	Source   string
	Accepted map[string]string
	// Releases lists the releases since Current, newest first: Version's own first, then, where the platform's feed says, those it supersedes; none when Version is "".
	Releases []UpdateRelease
	// Err says why the updater could not check.
	Err error
}

// UpdateRelease is the core's part of updater.Release: its notes in each language its feed has them in, the release's default first.
type UpdateRelease struct {
	Version, Build, Channel string
	Published               time.Time
	Page                    string
	Notes                   []UpdateNotes
}

// UpdatePatch is a patch that makes an update's package from an earlier version's.
type UpdatePatch = driver.UpdatePatch

// UpdateNotes is the core's part of updater.Notes: a release's notes in one language, Text or a file at URL the release manifest pins (LoadUpdateNotes).
type UpdateNotes = driver.UpdateNotes

// updateReleases are the releases u found, newest first: the one it offers first, as its feed lists it, else as u names it, with the notes it gives as plain text; none when it offers none.
func updateReleases(u *driver.Update) []UpdateRelease {
	if u.Version == "" {
		return nil
	}
	releases := updateReleasesOf(u.Releases)
	if len(releases) == 0 || releases[0].Version != u.Version {
		found := UpdateRelease{Version: u.Version, Page: u.URL}
		if u.Notes != "" {
			found.Notes = []UpdateNotes{{Text: u.Notes}}
		}
		releases = append([]UpdateRelease{found}, releases...)
	} else if releases[0].Page == "" {
		releases[0].Page = u.URL
	}
	return releases
}

// updateReleasesOf is the core's form of releases a platform reported.
func updateReleasesOf(releases []driver.UpdateRelease) []UpdateRelease {
	if releases == nil {
		return nil
	}
	out := make([]UpdateRelease, len(releases))
	for i, r := range releases {
		out[i] = UpdateRelease(r)
	}
	return out
}

// notesTimeout bounds reading a release's notes file from its sources, which share it as a manifest's share a check's deadline.
var notesTimeout = 30 * time.Second

// LoadUpdateNotes is the core's part of updater.LoadNotes: done hears n's Markdown on the app's graph goroutine. Notes the manifest carries answer at once; a file is read from its sources in turn off the graph, through the platform's HTTP client or the app's (updatehttp.Use), within notesTimeout, checked against the size and SHA-256 the manifest pins, and kept: in the updater's state, whose releases then carry its text (UpdaterStatus), and for later loads.
func LoadUpdateNotes(cx *Scope, n UpdateNotes, done func(text string, err error)) {
	rt := cx.rt
	if n.Text != "" || n.URL == "" {
		done(n.Text, nil)
		return
	}
	if text, ok := rt.updateNotes[n.SHA256]; ok {
		done(text, nil)
		return
	}
	if driver.UpdateDownload == nil {
		done("", errors.New("core: update notes cannot be read here"))
		return
	}
	app := rt.root
	go func() {
		text, err := readUpdateNotes(n)
		app.Post(func() {
			if err == nil {
				keepUpdateNotes(app, n.SHA256, text)
			}
			done(text, err)
		})
	}()
}

// LoadUpdaterIcon is part of package updater. It hands done the running app's packaged icon, nil for none, on the graph's goroutine: at once when it is known, as where the platform has none or it was read before, else after reading it on another goroutine.
func LoadUpdaterIcon(cx *Scope, done func(png []byte)) {
	rt := cx.rt
	if driver.PackagedIcon == nil || rt.updateIconRead {
		done(rt.updateIcon)
		return
	}
	app := rt.root
	go func() {
		icon := driver.PackagedIcon()
		app.Post(func() {
			rt.updateIcon, rt.updateIconRead = icon, true
			done(icon)
		})
	}()
}

// readUpdateNotes reads n's file through driver.UpdateDownload into a directory of its own, which it removes.
func readUpdateNotes(n UpdateNotes) (string, error) {
	dir, err := os.MkdirTemp("", "nsgo-update-notes-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), notesTimeout)
	defer cancel()
	path, err := driver.UpdateDownload(ctx, driver.Update{Version: "notes", Download: n.URL, Sources: n.Sources, SHA256: n.SHA256, Size: n.Size}, dir, func(driver.UpdateDownloadProgress) {})
	if err != nil {
		return "", fmt.Errorf("core: update notes: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if int64(len(data)) != n.Size || !utf8.Valid(data) {
		return "", fmt.Errorf("core: update notes %s are not %d bytes of UTF-8", n.URL, n.Size)
	}
	return strings.TrimRight(string(data), " \t\r\n"), nil
}

// keepUpdateNotes keeps the text of the notes file whose digest is sum, for later loads and in the releases of the updater's state.
func keepUpdateNotes(app *Scope, sum, text string) {
	rt := app.rt
	if rt.updateNotes == nil {
		rt.updateNotes = map[string]string{}
	}
	rt.updateNotes[sum] = text
	state := rt.updater.GetUntracked()
	changed := false
	releases := slices.Clone(state.Releases)
	for i, r := range releases {
		for j, n := range r.Notes {
			if n.Text == "" && n.SHA256 == sum {
				if !changed {
					changed = true
				}
				notes := slices.Clone(releases[i].Notes)
				notes[j].Text = text
				releases[i].Notes = notes
			}
		}
	}
	if changed {
		state.Releases = releases
		rt.updater.Set(state)
	}
}

// UpdateDownloadProgress reports bytes received by DownloadUpdate.
type UpdateDownloadProgress struct{ Loaded, Total int64 }

// UpdatePhase is what an in-app update is doing on Linux, Windows and Android
// (package updater).
type UpdatePhase uint8

const (
	// UpdateIdle says no update is downloading or installing.
	UpdateIdle UpdatePhase = iota
	// UpdateDownloading says an update package is streaming to disk.
	UpdateDownloading
	// UpdateInstalling says the verified package has been handed to the
	// platform installer.
	UpdateInstalling
	// UpdateReady says a verified package is staged and waits to be installed (InstallStagedUpdate).
	UpdateReady
)

// UpdateActive reports whether an in-app update download or install is
// currently running for this app (package updater), without subscribing.
func (cx *Scope) UpdateActive() bool {
	return cx.rt.updateActive.Load()
}

// setUpdaterProgress records an in-app update's phase and bytes in the updater's tracked state (UpdaterStatus), keeping what the platform reported.
func (cx *Scope) setUpdaterProgress(phase UpdatePhase, loaded, total int64) {
	state := cx.rt.updater.GetUntracked()
	state.Phase, state.Loaded, state.Total = phase, loaded, total
	cx.rt.updater.Set(state)
}

// ErrUpdateGone is package updater's ErrGone.
var ErrUpdateGone = driver.ErrUpdateGone

// DownloadUpdate stages an update through the platform's HTTP client.
func DownloadUpdate(ctx context.Context, update UpdateCheck, dir string, progress func(UpdateDownloadProgress)) (string, error) {
	if driver.UpdateDownload == nil {
		return "", errors.New("core: update download is unavailable")
	}
	d := driver.Update{App: update.App, Current: update.Current, Version: update.Version, URL: update.URL,
		Download: update.Download, Sources: update.Sources, SHA256: update.SHA256, Size: update.Size, Patches: update.Patches}
	path, err := driver.UpdateDownload(ctx, d, dir, func(p driver.UpdateDownloadProgress) {
		if progress != nil {
			progress(UpdateDownloadProgress(p))
		}
	})
	return path, err
}

// InstallUpdate is the core's part of updater.Install. It hands a verified
// package to the platform's installer and reports completion or handoff.
func InstallUpdate(cx *Scope, path string, done func(error)) {
	cx.installPackage(SharedFile{Path: path}, func(installed bool, err error) {
		if err == nil && !installed {
			err = errors.New("core: update installer did not start")
		}
		if done != nil {
			done(err)
		}
	})
}

// updateDownloadStallTimeout cancels DownloadUpdateInBackground's download when no bytes arrive for this duration. A slow download that keeps making progress is never cancelled. It backs up the platform's downloader, which reconnects a stalled source and retries transient failures itself (updatedownload.SourceStall, Retries) until updatedownload.Quiet passes without a byte, for a patch and then the whole package less than this together. Tests may override it.
var (
	updateDownloadStallMu      sync.RWMutex
	updateDownloadStallTimeout = 10 * time.Minute
)

func getUpdateDownloadStallTimeout() time.Duration {
	updateDownloadStallMu.RLock()
	d := updateDownloadStallTimeout
	updateDownloadStallMu.RUnlock()
	if d <= 0 {
		return 10 * time.Minute
	}
	return d
}

// stagedUpdate is the update DownloadUpdateInBackground staged, which waits to be installed: its package's path, "" for one the platform prepared itself (UpdateCheck.Restart).
type stagedUpdate struct {
	update UpdateCheck
	path   string
}

// StagedUpdate is the update DownloadUpdateInBackground staged and its package's path, if one waits to be installed (package updater).
func StagedUpdate(cx *Scope) (UpdateCheck, string, bool) {
	s := cx.rt.updateStaged
	if s == nil {
		return UpdateCheck{}, "", false
	}
	return s.update, s.path, true
}

// DiscardStagedUpdate forgets the staged update, if any, and any install on quit, as when a check finds the app up to date (package updater); it leaves its file to the caller.
func DiscardStagedUpdate(cx *Scope) {
	rt := cx.rt
	rt.updateOnQuit, rt.updateOnQuitWhen = nil, nil
	if rt.updateStaged == nil {
		return
	}
	rt.updateStaged = nil
	if rt.updater.GetUntracked().Phase == UpdateReady {
		rt.root.setUpdaterProgress(UpdateIdle, 0, 0)
	}
}

// ChooseUpdate is part of package updater. It keeps what the user chose while an update downloads, for whoever started the download to run once it ended (TakeChosenUpdate). A new download forgets it.
func ChooseUpdate(cx *Scope, chosen func(app *Scope)) { cx.rt.updateChosen = chosen }

// TakeChosenUpdate is part of package updater. It returns what ChooseUpdate kept, or nil, and forgets it.
func TakeChosenUpdate(cx *Scope) func(app *Scope) {
	chosen := cx.rt.updateChosen
	cx.rt.updateChosen = nil
	return chosen
}

// UpdaterApp is part of package updater. It returns the app's root scope, which the update window belongs to: the window a check was asked from may close before the update ends.
func UpdaterApp(cx *Scope) *Scope { return cx.rt.root }

// UpdaterWindow is part of package updater. It returns what SetUpdaterWindow kept, nil at first.
func UpdaterWindow(cx *Scope) any { return cx.rt.updateWindow }

// SetUpdaterWindow is part of package updater. It keeps w, the window the app shows its updates in, in the runtime, so apps in one process, as in parallel tests, have one each.
func SetUpdaterWindow(cx *Scope, w any) { cx.rt.updateWindow = w }

// CancelUpdateDownload is part of package updater. It ends the download that runs, whose done hears context.Canceled, and does nothing without one.
func CancelUpdateDownload(cx *Scope) {
	if cancel := cx.rt.updateCancel; cancel != nil {
		cancel()
	}
}

// SetInstalledUpdate is part of package updater. It keeps u, which the update window installed, until the app restarts.
func SetInstalledUpdate(cx *Scope, u UpdateCheck) { cx.rt.updateInstalled = &u }

// InstalledUpdate is part of package updater. It returns what SetInstalledUpdate kept, if anything.
func InstalledUpdate(cx *Scope) (UpdateCheck, bool) {
	if u := cx.rt.updateInstalled; u != nil {
		return *u, true
	}
	return UpdateCheck{}, false
}

// DownloadUpdateInBackground is the core's part of updater.Download: off the graph's goroutine it streams and verifies update's package into dir (DownloadUpdate, or what RootOptions.UpdateDownload answers), cancelling only if no bytes arrive for updateDownloadStallTimeout, reporting download progress to UpdaterStatus and SetTaskProgress, and stages it, replacing any staged before, for InstallStagedUpdate, with UpdaterStatus's Phase UpdateReady. An update the platform prepared itself (UpdateCheck.Restart) stages at once, with no package. The work belongs to the app's root scope rather than cx, so it finishes though the scope that asked is disposed meanwhile; done runs on the graph's goroutine under the root scope, which it is given, with the package's path and what failed.
func DownloadUpdateInBackground(cx *Scope, update UpdateCheck, dir string, done func(app *Scope, path string, err error)) {
	app := cx.rt.root
	rt := app.rt
	if update.Restart {
		rt.updateStaged = &stagedUpdate{update: update}
		app.setUpdaterProgress(UpdateReady, 0, 0)
		done(app, "", nil)
		return
	}
	rt.updateActive.Store(true)
	rt.updateStaged, rt.updateOnQuit, rt.updateOnQuitWhen, rt.updateChosen = nil, nil, nil, nil
	initialTotal := max(update.Size, 0)
	app.setUpdaterProgress(UpdateDownloading, 0, initialTotal)
	app.SetTaskProgress(TaskProgress{State: TaskProgressIndeterminate})
	stallTimeout := getUpdateDownloadStallTimeout()
	download := DownloadUpdate
	if rt.updateDownload != nil {
		if d := rt.updateDownload(); d != nil {
			download = d
		}
	}

	ctx, cancel := context.WithCancelCause(context.Background())
	rt.updateCancel = func() { cancel(context.Canceled) }
	go func() {
		var (
			mu         sync.Mutex
			latest     UpdateDownloadProgress
			lastLoaded int64
			posted     bool
			finished   bool
			stalled    bool
		)
		timer := time.AfterFunc(stallTimeout, func() {
			mu.Lock()
			if finished {
				mu.Unlock()
				return
			}
			stalled = true
			mu.Unlock()
			cancel(fmt.Errorf("core: update download stalled for %s", stallTimeout))
		})
		onProgress := func(p UpdateDownloadProgress) {
			mu.Lock()
			if finished || stalled {
				mu.Unlock()
				return
			}
			if p.Loaded > 0 && p.Loaded != lastLoaded {
				lastLoaded = p.Loaded
				timer.Reset(stallTimeout)
			}
			latest = p
			if posted {
				mu.Unlock()
				return
			}
			posted = true
			mu.Unlock()
			app.Post(func() {
				mu.Lock()
				doneNow := finished
				cur := latest
				posted = false
				mu.Unlock()
				if doneNow {
					return
				}
				loaded := max(cur.Loaded, 0)
				total := cur.Total
				if total <= 0 {
					total = initialTotal
				}
				app.setUpdaterProgress(UpdateDownloading, loaded, max(total, 0))
				if state := rt.updater.GetUntracked(); state.Total > 0 {
					app.SetTaskProgress(TaskProgress{State: TaskProgressNormal, Value: state.Fraction()})
				} else {
					app.SetTaskProgress(TaskProgress{State: TaskProgressIndeterminate})
				}
			})
		}

		path, err := download(ctx, update, dir, onProgress)
		timer.Stop()

		mu.Lock()
		finished = true
		didStall := stalled
		cur := latest
		mu.Unlock()

		if err != nil && (didStall || ctx.Err() != nil) {
			if cause := context.Cause(ctx); cause != nil {
				err = cause
			}
		}
		cancel(nil)

		app.Post(func() {
			rt.updateActive.Store(false)
			rt.updateCancel = nil
			app.SetTaskProgress(TaskProgress{State: TaskProgressNone})
			if err != nil {
				app.setUpdaterProgress(UpdateIdle, 0, 0)
				done(app, path, err)
				return
			}
			total := max(cur.Total, initialTotal)
			rt.updateStaged = &stagedUpdate{update: update, path: path}
			app.setUpdaterProgress(UpdateReady, max(cur.Loaded, total), total)
			done(app, path, nil)
		})
	}()
}

// InstallStagedUpdate is the core's part of updater.Install: it hands the package DownloadUpdateInBackground staged to the platform's installer (InstallUpdate), with UpdaterStatus's Phase UpdateInstalling meanwhile. done runs on the graph's goroutine under the root scope, which it is given, with the update and its package's path and what failed, nil once Linux's installer finished, Windows replaced its portable executable or staged its setup for the restart, or Android's installer started, which forgets the staged update; a failed install keeps it staged. An update the platform prepared itself has nothing to install, and done hears it at once for the caller to restart.
func InstallStagedUpdate(cx *Scope, done func(app *Scope, update UpdateCheck, path string, err error)) {
	app := cx.rt.root
	rt := app.rt
	s := rt.updateStaged
	switch {
	case rt.updateActive.Load():
		done(app, UpdateCheck{}, "", errors.New("core: an update is already downloading or installing"))
		return
	case s == nil:
		done(app, UpdateCheck{}, "", errors.New("core: no update is ready to install"))
		return
	case s.path == "":
		rt.updateStaged, rt.updateOnQuit, rt.updateOnQuitWhen = nil, nil, nil
		app.setUpdaterProgress(UpdateIdle, 0, 0)
		done(app, s.update, "", nil)
		return
	}
	rt.updateActive.Store(true)
	state := rt.updater.GetUntracked()
	app.setUpdaterProgress(UpdateInstalling, state.Loaded, state.Total)
	app.SetTaskProgress(TaskProgress{State: TaskProgressIndeterminate})
	InstallUpdate(app, s.path, func(err error) {
		rt.updateActive.Store(false)
		app.SetTaskProgress(TaskProgress{State: TaskProgressNone})
		if err != nil {
			app.setUpdaterProgress(UpdateReady, state.Loaded, state.Total)
		} else {
			if rt.updateStaged == s {
				rt.updateStaged, rt.updateOnQuit, rt.updateOnQuitWhen = nil, nil, nil
			}
			app.setUpdaterProgress(UpdateIdle, 0, 0)
		}
		done(app, s.update, s.path, err)
	})
}

// InstallStagedUpdateOnQuit is the core's part of updater.InstallOnQuit: once every OnQuitRequest handler approved a quit the user or the system asks for, or RequestQuit or RequestRestart, but before the app quits, it installs the staged update (InstallStagedUpdate) and done hears the result; the app quits either way. A forced quit, as at logout, and Quit, which asks no handler, leave it staged. A new download or DiscardStagedUpdate cancels it, as does nil done.
func InstallStagedUpdateOnQuit(cx *Scope, done func(app *Scope, update UpdateCheck, path string, err error)) {
	cx.rt.updateOnQuit = done
	cx.rt.updateOnQuitWhen = nil
}

// InstallStagedUpdateOnQuitWhen is InstallStagedUpdateOnQuit, but before an approved quit installs the staged update it asks when on the app's graph whether the request still applies; when false, the app quits without installing and leaves the update staged. An earlier InstallStagedUpdateOnQuit stays.
func InstallStagedUpdateOnQuitWhen(cx *Scope, when func(app *Scope) bool, done func(app *Scope, update UpdateCheck, path string, err error)) {
	if cx.rt.updateOnQuit != nil && cx.rt.updateOnQuitWhen == nil {
		return
	}
	cx.rt.updateOnQuit = done
	cx.rt.updateOnQuitWhen = when
}

// installOnQuit installs the staged update for an approved quit, then replies; without one it replies at once.
func (rt *runtime) installOnQuit(reply func(bool)) {
	done := rt.updateOnQuit
	when := rt.updateOnQuitWhen
	if done == nil || rt.updateStaged == nil || rt.root == nil || when != nil && !when(rt.root) {
		reply(true)
		return
	}
	rt.updateOnQuit, rt.updateOnQuitWhen = nil, nil
	InstallStagedUpdate(rt.root, func(app *Scope, update UpdateCheck, path string, err error) {
		done(app, update, path, err)
		reply(true)
	})
}

// UpdateRequest is what CheckForUpdates asks the platform's updater: Background checks quietly and applies phased rollouts to the installation RolloutID identifies; Channel is the release channel the user opted into, "" for the default stream only.
//
// Where the backend reads the release manifest itself (Linux, Windows and Android), Mirrors are the https URL prefixes it reads the manifest and packages through before their origin, nil for nsgo.yaml's updates.mirrors; Source is the source that served the last check, tried first, and Accepted the newest build each manifest listed on the installation's channels when last accepted, so an older one is refused, both as the last UpdateCheck carried them.
type UpdateRequest struct {
	Background bool
	Channel    string
	RolloutID  uint32
	Mirrors    []string
	Source     string
	Accepted   map[string]string
}

// CheckForUpdates is the core's part of updater.Check and updater.CheckInBackground, which apps use: it asks the platform's updater for a newer version of the app as r says, and done hears its answer. UpdaterStatus's Checking is true until it does, or until the window it was asked from closes, which takes the answer with it.
func (cx *Scope) CheckForUpdates(r UpdateRequest, done func(UpdateCheck)) {
	t := cx.tree()
	if t == nil || t.root.closing() {
		return
	}
	rt := t.rt
	rt.countUpdateChecks(1)
	ended := false
	end := func() {
		if !ended {
			ended = true
			rt.countUpdateChecks(-1)
		}
	}
	closed := t.root.addCleanup(end)
	item := driver.MountItem{Kind: driver.ItemCheckForUpdates, On: r.Background,
		Payload: &driver.UpdateRequest{Channel: r.Channel, Phased: r.Background, RolloutID: r.RolloutID, Mirrors: r.Mirrors, Source: r.Source, Accepted: r.Accepted}}
	t.request(cx, item, func(ev driver.Event) {
		closed.remove()
		end()
		c := UpdateCheck{Shown: ev.Finished}
		if u, ok := ev.Data.(*driver.Update); ok && u != nil {
			c.Restart = u.Restart
			c.Managed, c.Store = UpdaterManaged(u.Managed), u.Store
			c.App, c.Current, c.Version, c.URL = u.App, u.Current, u.Version, u.URL
			c.Download, c.Sources, c.SHA256, c.Size, c.Patches = u.Download, u.Sources, u.SHA256, u.Size, u.Patches
			c.Source, c.Accepted = u.Source, u.Accepted
			c.Releases = updateReleases(u)
			if u.Err != "" {
				c.Err = errors.New(u.Err)
			}
		}
		done(c)
	})
}

// countUpdateChecks adds n to the checks that wait for their answer, and records whether any does in the updater's tracked state (UpdaterStatus).
func (rt *runtime) countUpdateChecks(n int) {
	rt.updateChecks += n
	state := rt.updater.GetUntracked()
	state.Checking = rt.updateChecks > 0
	rt.updater.Set(state)
}
