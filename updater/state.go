package updater

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// Managed identifies who updates an installed copy, without checking a feed.
type Managed = core.UpdaterManaged

const (
	ManagedUnavailable = core.UpdaterUnavailable
	ManagedSelf        = core.UpdaterSelf
	ManagedPage        = core.UpdaterPage
	ManagedDevelopment = core.UpdaterDevelopment
	ManagedChannel     = core.UpdaterChannel
	ManagedStore       = core.UpdaterStore
)

// Capability describes how this copy updates. Store names its installer when ManagedStore. Channels reports whether SetChannel applies: this copy reads the release manifest, where release channels and phased rollouts apply, as direct Linux, Windows, Android and macOS builds do, so an app offers a channel choice only then. Origin is what NSGo found out about where the copy came from, from which the app's update policy chose Managed (Config.Policy).
type Capability struct {
	Managed  Managed
	Store    string
	Channels bool
	Origin   Origin
}

// State is the updater's latest knowledge. Reading Status in a binding tracks changes. AutomaticChecks and AutomaticDownloads are the user's choices (SetAutomaticChecks, SetAutomaticDownloads), else the app's defaults (Config.Schedule, nsgo.yaml's updates). Channel is the release channel the user opted into (SetChannel), "" for the default stream. Skipped is the version the user chose in the update window not to be offered again, "" for none: checks in the background say nothing about it, and neither should an app that shows what they find itself. Available is the newer release the last check found, its Version "" for none, and Releases those since the running version, newest first, Available first, as Update has them, their notes in the language the app shows, and Markdown once LoadNotes read a file of them. Checking is true while a check runs, from the call of Check, CheckInBackground, CheckDaily or Find until its answer, for a button to show as busy. Phase, Loaded and Total follow an in-app update that downloads and installs on Linux, Windows, macOS and Android (Download, Install).
type State struct {
	Capability                          Capability
	AutomaticChecks, AutomaticDownloads bool
	Channel                             string
	Skipped                             string
	Available                           Release
	Releases                            []Release
	LastCheck                           time.Time
	Checking                            bool
	Phase                               Phase
	Loaded, Total                       int64
}

// Fraction is the download's progress from 0 to 1, or 0 when Total is unknown or no bytes have arrived yet.
func (s State) Fraction() float64 {
	return core.UpdaterState{Loaded: s.Loaded, Total: s.Total}.Fraction()
}

// CapabilityOf reports how this copy updates, synchronously and without network I/O.
func CapabilityOf(cx *core.Scope) Capability {
	s := core.UpdaterStatus(cx)
	return Capability{Managed: s.Managed, Store: s.Store, Channels: releaseChannels(cx, s), Origin: s.Origin}
}

const schedulePartition = "nsgo.updater"
const checkedKey = "checked"
const automaticKey = "automatic"
const automaticDownloadsKey = "automatic-downloads"
const lastCheckKey = "last-check"
const channelKey = "channel"
const rolloutKey = "rollout-id"
const migratedKey = "migrated"
const skippedKey = "skipped-version"

// Status returns tracked state and preferences, without checking for updates.
func Status(cx *core.Scope) State {
	s := core.UpdaterStatus(cx)
	result := State{Capability: CapabilityOf(cx), AutomaticChecks: s.AutomaticChecks,
		AutomaticDownloads: s.AutomaticDownloads, Channel: s.Channel, Releases: releasesOf(cx, s.Releases), LastCheck: s.LastCheck,
		Checking: s.Checking, Phase: s.Phase, Loaded: s.Loaded, Total: s.Total}
	if len(result.Releases) > 0 {
		result.Available = result.Releases[0]
	}
	if !s.NativePreferences {
		storage := scheduleStorage(cx)
		if value, ok := storage.GetItem(automaticKey); ok {
			result.AutomaticChecks = value == "true"
		}
		if value, ok := storage.GetItem(automaticDownloadsKey); ok {
			result.AutomaticDownloads = value == "true"
		}
		if releaseChannels(cx, s) {
			result.Channel, _ = storage.GetItem(channelKey)
		}
		result.Skipped, _ = storage.GetItem(skippedKey)
		if value, ok := storage.GetItem(lastCheckKey); ok {
			if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
				result.LastCheck = time.Unix(seconds, 0)
			}
		} else if value, ok := storage.GetItem(checkedKey); ok {
			// Keep displaying checks made by releases predating last-check.
			if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
				result.LastCheck = time.Unix(seconds, 0)
			}
		}
	}
	if s.Managed != ManagedSelf && s.Managed != ManagedPage {
		result.AutomaticChecks = false
		result.Channel = ""
	}
	if s.Managed != ManagedSelf || (!s.NativePreferences && !installs(cx)) {
		// Nothing to download: the copy offers a page, or another updates it.
		result.AutomaticDownloads = false
	}
	return result
}

// skipVersion remembers version as the one background checks skip, so they
// keep quiet about it while a check the user asks for still offers it.
func skipVersion(cx *core.Scope, version string) {
	if version == "" {
		return
	}
	if err := scheduleStorage(cx).SetItem(skippedKey, version); err != nil {
		logging.Errorf("updater: %v", err)
	}
}

// SetAutomaticChecks persists the user's choice in the updater's private partition, which the daily schedule reads; a browser or a mini program's host, which keeps its own preferences, takes it itself.
func SetAutomaticChecks(cx *core.Scope, on bool) {
	s := core.UpdaterStatus(cx)
	if s.Managed != ManagedSelf && s.Managed != ManagedPage {
		return
	}
	if s.NativePreferences {
		core.SetUpdaterAutomaticChecks(cx, on)
		return
	}
	if err := scheduleStorage(cx).SetItem(automaticKey, strconv.FormatBool(on)); err != nil {
		logging.Errorf("updater: %v", err)
	}
}

// SetChannel persists the release channel the user opts into, such as "beta", or "" for the default stream. Checks then offer the release manifest's releases on channel name besides the default stream's, and those of the channels it takes (Config's Channels). The choice is kept in the updater's private partition. name takes the letters, digits, periods, hyphens and underscores nsgo build's -release-channel accepts; SetChannel logs and ignores any other name. Store, development and disabled builds, Apple App Store builds and platforms without a release manifest have no release channels: they ignore it and report "".
func SetChannel(cx *core.Scope, name string) {
	name = strings.TrimSpace(name)
	if name != "" && !validChannel(name) {
		logging.Warnf("updater: release channel %q: use letters, digits, periods, hyphens and underscores", name)
		return
	}
	if !releaseChannels(cx, core.UpdaterStatus(cx)) {
		return
	}
	storage := scheduleStorage(cx)
	prev, _ := storage.GetItem(channelKey)
	if name == prev {
		return
	}
	var err error
	if name == "" {
		storage.RemoveItem(channelKey)
		err = storage.Err()
	} else {
		err = storage.SetItem(channelKey, name)
	}
	if err != nil {
		logging.Errorf("updater: %v", err)
		return
	}
	core.ClearUpdaterAvailable(cx)
}

// validChannel reports whether name is a channel nsgo build's -release-channel accepts: a letter or digit, then letters, digits, periods, hyphens and underscores, since a Windows channel names its legacy appcast's file. SetChannel refuses other names, which no release could be published on.
func validChannel(name string) bool {
	for i := range len(name) {
		c := name[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		case i > 0 && (c == '.' || c == '-' || c == '_'):
		default:
			return false
		}
	}
	return true
}

// releaseChannels reports whether s's updater reads a feed where release channels and phased rollouts apply: the release manifest's reader on direct Linux, Windows, Android and macOS builds. The web, mini programs and Apple App Store builds, which report ManagedPage and keep their preferences in the partition, look the app up in the store instead.
func releaseChannels(cx *core.Scope, s core.UpdaterState) bool {
	if s.Managed != ManagedSelf && s.Managed != ManagedPage || s.NativePreferences {
		// A browser and a mini program's host keep no release channels.
		return false
	}
	switch cx.Env().OS() {
	case core.OSIOS:
		return false
	case core.OSMacOS:
		// A direct build reads the release manifest; an App Store build looks the app up in the store.
		return s.ReadsManifest
	}
	return true
}

// rolloutID is the installation's random identifier, kept in the updater's partition, whose group decides when a phased rollout reaches it.
func rolloutID(cx *core.Scope) uint32 {
	storage := scheduleStorage(cx)
	if value, ok := storage.GetItem(rolloutKey); ok {
		if id, err := strconv.ParseUint(value, 10, 32); err == nil {
			return uint32(id)
		}
	}
	id := rand.Uint32()
	if err := storage.SetItem(rolloutKey, strconv.FormatUint(uint64(id), 10)); err != nil {
		logging.Errorf("updater: %v", err)
	}
	return id
}

// SetAutomaticDownloads persists the user's choice of whether a check in the background downloads what it finds without asking: Linux, Windows and macOS then install it as the app quits (InstallOnQuit), and Android, whose installer the user confirms, offers to install it. Turning it off skips an install on quit that a background download registered and leaves the staged package for Download and Install; an explicit InstallOnQuit stays. Copies that download nothing, which report it false, ignore it.
func SetAutomaticDownloads(cx *core.Scope, on bool) {
	s := core.UpdaterStatus(cx)
	switch {
	case s.Managed != ManagedSelf, s.NativePreferences:
	case installs(cx):
		if err := scheduleStorage(cx).SetItem(automaticDownloadsKey, strconv.FormatBool(on)); err != nil {
			logging.Errorf("updater: %v", err)
		}
	}
}

// scheduleStorage gets the private partition without moving a caller's bindings under a new owner: GetItem below this call still tracks that caller. The choices an earlier build's updater kept are moved into it first (migrate).
func scheduleStorage(cx *core.Scope) core.Storage {
	part := cx.Child()
	var storage core.Storage
	part.Run(func() { part.ProvideStorage(schedulePartition, 0); storage = part.Storage() })
	part.Dispose()
	migrate(storage, core.UpdaterStatus(cx).Legacy)
	return storage
}

// migrate moves the choices the updater of the app's earlier builds kept, legacy, Sparkle's on macOS and WinSparkle's on Windows, into storage, the partition, once: at the first launch of a build that updates itself, each the user had made and has not made again here, then a mark that it ran, so a choice changed here later, such as the default stream chosen again, stays.
func migrate(storage core.Storage, legacy *core.UpdaterPreferences) {
	if legacy == nil {
		return
	}
	if _, ok := storage.GetItem(migratedKey); ok {
		return
	}
	keep := func(key, value string) {
		if _, ok := storage.GetItem(key); ok {
			return
		}
		if err := storage.SetItem(key, value); err != nil {
			logging.Errorf("updater: %v", err)
		}
	}
	if on := legacy.AutomaticChecks; on != nil {
		keep(automaticKey, strconv.FormatBool(*on))
	}
	if on := legacy.AutomaticDownloads; on != nil {
		keep(automaticDownloadsKey, strconv.FormatBool(*on))
	}
	if name := legacy.Channel; name != nil {
		if channel := strings.TrimSpace(*name); channel != "" && validChannel(channel) {
			keep(channelKey, channel)
		}
	}
	if err := storage.SetItem(migratedKey, "1"); err != nil {
		logging.Errorf("updater: %v", err)
	}
}

// installs reports whether the app downloads and installs packages itself: on Linux, Windows and Android, and in direct macOS builds that read the release manifest, not a web build that runs as them (core.Env.Simulated).
func installs(cx *core.Scope) bool {
	if cx.Env().Simulated() {
		return false
	}
	switch cx.Env().OS() {
	case core.OSLinux, core.OSAndroid, core.OSWindows:
		return true
	case core.OSMacOS:
		return core.UpdaterStatus(cx).ReadsManifest
	}
	return false
}
