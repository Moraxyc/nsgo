//go:build darwin && !ios && !nsgo_steam && !nsgo_noupdates

package macos

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
	"github.com/nsgo-dev/nsgo/internal/platform/updatefeed"
	"github.com/nsgo-dev/nsgo/internal/platform/updates"
)

const updatesEnabled = true

// updateConfig is how the app updates, which startUpdater keeps.
var updateConfig updates.Config

// legacyPreferences are the choices Sparkle, which direct builds before NSGo's own updater updated with, kept in the app's user defaults, which package updater moves into its own partition once.
var legacyPreferences *driver.UpdatePreference

// ownUpdates is set when the app checks the release manifest and installs from it itself (updates.Config.ReadsManifest), as every direct build nsgo build makes does; checkUpdates runs its check from the default menu, and updateStaged hands a staged update on to be applied as the app exits.
var (
	ownUpdates   bool
	checkUpdates func()
	updateStaged func(bundle, staged string)
)

// stageTimeout bounds staging an update: attaching its disk image, copying and verifying the app.
const stageTimeout = 10 * time.Minute

// ResolveUpdates finds out, once as the app starts, where the running copy came from, its app bundle, and, for a direct build that reads the release manifest, how it updates, which decide, the app's update policy, chooses (updates.ResolveMac).
func ResolveUpdates(c updates.Config, decide func(driver.UpdateOrigin) driver.UpdateAction) updates.Config {
	exe, _ := os.Executable()
	return updates.ResolveMac(c, exe, decide)
}

// startUpdater prepares the app's updater before the engine's first view: for a build that reads the release manifest the HTTP client its checks and downloads use, and the choices Sparkle kept for the build it replaced.
func startUpdater(opts Options) {
	c := opts.Updates
	updateConfig, legacyPreferences = c, nil
	ownUpdates, checkUpdates, updateStaged = c.ReadsManifest(), opts.CheckForUpdates, opts.UpdateStaged
	driver.PackagedIcon = func() []byte {
		return bundleIcon(apple.GoString(objc.ID(apple.Class("NSBundle")).Send(sel("mainBundle")).Send(sel("bundlePath"))))
	}
	if !ownUpdates {
		return
	}
	legacyPreferences = readLegacyPreferences(objc.ID(apple.Class("NSUserDefaults")).Send(sel("standardUserDefaults")))
	if c.Checks(false) {
		apple.EnableUpdateHTTP()
		updatedownload.Enable()
	}
}

// The user defaults keys Sparkle kept the user's choices under, and NSGo the release channel beside them.
const (
	sparkleAutomaticChecks    = "SUEnableAutomaticChecks"
	sparkleAutomaticDownloads = "SUAutomaticallyUpdate"
	sparkleChannel            = "NSGoReleaseChannel"
)

// readLegacyPreferences reads the choices Sparkle kept in defaults, an NSUserDefaults: whether it checks on its own and downloads what it finds, and the release channel NSGo kept beside them. It is nil when defaults holds none of them. Info.plist's defaults, which the build set, are no choice of the user's and are not read.
func readLegacyPreferences(defaults objc.ID) *driver.UpdatePreference {
	if defaults == 0 {
		return nil
	}
	has := func(key string) bool { return defaults.Send(sel("objectForKey:"), apple.NSString(key)) != 0 }
	flag := func(key string) *bool {
		if !has(key) {
			return nil
		}
		on := objc.Send[bool](defaults, sel("boolForKey:"), apple.NSString(key))
		return &on
	}
	var p driver.UpdatePreference
	p.AutomaticChecks, p.AutomaticDownloads = flag(sparkleAutomaticChecks), flag(sparkleAutomaticDownloads)
	if has(sparkleChannel) {
		name := apple.GoString(defaults.Send(sel("stringForKey:"), apple.NSString(sparkleChannel)))
		p.Channel = &name
	}
	if p.AutomaticChecks == nil && p.AutomaticDownloads == nil && p.Channel == nil {
		return nil
	}
	return &p
}

// updatesMenu reports whether the default menu offers Check for Updates…: where the app checks the release manifest itself and gave the check to run.
func updatesMenu() bool {
	return ownUpdates && checkUpdates != nil && updateConfig.Checks(false)
}

var updatesTarget objc.ID

// updatesMenuTarget is what Check for Updates… sends checkForUpdates: to: an object of NSGo's that runs the app's check.
func updatesMenuTarget() objc.ID {
	if updatesTarget == 0 {
		cls := register("NsgoUpdatesMenuTarget", apple.Class("NSObject"), nil, []objc.MethodDef{
			{Cmd: sel("checkForUpdates:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
				if checkUpdates != nil {
					checkUpdates()
				}
			}},
		})
		updatesTarget = objc.ID(cls).Send(selAlloc).Send(sel("init"))
	}
	return updatesTarget
}

// updaterStatus is the updater's state as the app starts; package updater keeps the preferences and the schedule, as on Linux.
func updaterStatus() driver.UpdaterState {
	appStore := updateConfig.Channel == "store"
	state := updateConfig.State(appStore)
	if !appStore && ownUpdates {
		state.ReadsManifest, state.Legacy = true, legacyPreferences
	}
	return state
}

// setUpdatePreference does nothing: package updater keeps the preferences.
func (s *surface) setUpdatePreference(*driver.UpdatePreference) {}

// checkForUpdates answers a check: the Mac App Store's for a store build, else the release manifest's, read off the main thread, choosing the disk image or zip the update policy has the copy install.
func (s *surface) checkForUpdates(_ bool, id uint32, r driver.UpdateRequest) {
	c := updateConfig
	if c.Channel == "store" {
		apple.CheckAppStore(c, true, id, s.engine.Dispatch)
		return
	}
	if !ownUpdates {
		state := c.State(false)
		u := driver.Update{App: c.App, Current: c.Version, Managed: state.Managed, Store: state.Store}
		s.engine.Dispatch(driver.Event{Kind: driver.EventUpdate, Count: id, Data: &u})
		return
	}
	updates.Answer(id, func(ctx context.Context) driver.Update {
		return updatefeed.Find(ctx, c, r, updatefeed.Mac(c))
	}, s.engine.Dispatch)
}

// installPackage stages the update in the verified package at path off the main thread (installUpdate) and answers request id once it is staged, to be applied as the app exits.
func (s *surface) installPackage(id uint32, path string) {
	if !ownUpdates {
		s.engine.Dispatch(driver.NoPackageInstaller(id))
		return
	}
	dispatch, c, staged := s.engine.Dispatch, updateConfig, updateStaged
	go func() {
		err := installUpdate(c, path, staged)
		ev := driver.Event{Kind: driver.EventFiles, Count: id, Finished: err == nil}
		if err != nil {
			ev.Text = err.Error()
		}
		dispatch(ev)
	}()
}

// installUpdate stages the disk image or zip at path, which updatedownload verified against the release manifest's SHA-256, beside the running app's bundle (updates.StageMacUpdate), when the update policy has the copy replace its bundle, and hands the staged bundle to staged, which swaps it in once the app has exited.
func installUpdate(c updates.Config, path string, staged func(bundle, staged string)) error {
	if _, ok := updatedownload.LookupVerified(path); !ok {
		return errors.New("updater: package was not verified by the updater")
	}
	defer updatedownload.ForgetVerified(path)
	if c.Action != driver.UpdateActionReplace || c.Origin.Kind != driver.UpdateOriginBundle || !c.Origin.Writable {
		return errors.New("updater: the update policy does not replace this copy")
	}
	if staged == nil {
		return errors.New("updater: this app cannot apply an update as it quits")
	}
	ctx, cancel := context.WithTimeout(context.Background(), stageTimeout)
	defer cancel()
	running, err := updates.MacIdentityOf(ctx, c.Origin.Path)
	if err != nil {
		return err
	}
	next, err := updates.StageMacUpdate(ctx, path, c.Origin.Path, running, c.CurrentBuild())
	if err != nil {
		return err
	}
	staged(c.Origin.Path, next)
	return nil
}
