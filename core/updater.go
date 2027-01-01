package core

import (
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// UpdaterManaged is the core's part of updater.Managed, which apps use.
type UpdaterManaged uint8

const (
	// UpdaterUnavailable is the core's part of updater.ManagedUnavailable.
	UpdaterUnavailable UpdaterManaged = UpdaterManaged(driver.UpdateManagedUnavailable)
	// UpdaterSelf is the core's part of updater.ManagedSelf.
	UpdaterSelf UpdaterManaged = UpdaterManaged(driver.UpdateManagedSelf)
	// UpdaterPage is the core's part of updater.ManagedPage.
	UpdaterPage UpdaterManaged = UpdaterManaged(driver.UpdateManagedPage)
	// UpdaterDevelopment is the core's part of updater.ManagedDevelopment.
	UpdaterDevelopment UpdaterManaged = UpdaterManaged(driver.UpdateManagedDevelopment)
	// UpdaterChannel is the core's part of updater.ManagedChannel.
	UpdaterChannel UpdaterManaged = UpdaterManaged(driver.UpdateManagedChannel)
	// UpdaterStore is the core's part of updater.ManagedStore.
	UpdaterStore UpdaterManaged = UpdaterManaged(driver.UpdateManagedStore)
)

// UpdaterState is the core's part of updater.State. NativePreferences identifies a platform updater that owns its preferences and schedule, a browser's or a mini program's host, and Channel is the release channel it keeps. Legacy are the choices the updater of the app's earlier builds kept, Sparkle on macOS and WinSparkle on Windows, which package updater moves into its own partition once. ReadsManifest says a direct macOS build reads the release manifest and installs its package itself, as Linux and Android always do. CheckInterval is how long updater.CheckDaily leaves between its checks, nsgo.yaml's updates.interval, 0 for a day. Phase, Loaded and Total follow an in-app update's download, staging and install on Linux, macOS and Android (DownloadUpdateInBackground and InstallStagedUpdate), which the core tracks itself, as it does Checking, true while a check of updater's runs (CheckForUpdates).
type UpdaterState struct {
	Managed                             UpdaterManaged
	Store                               string
	NativePreferences                   bool
	ReadsManifest                       bool
	AutomaticChecks, AutomaticDownloads bool
	Channel                             string
	// Releases are those the last check found since the running version, newest first, the one it offers first; none when it found none.
	Releases      []UpdateRelease
	LastCheck     time.Time
	CheckInterval time.Duration
	Checking      bool
	Phase         UpdatePhase
	Loaded, Total int64
	Origin        UpdaterOrigin
	Legacy        *UpdaterPreferences
}

// UpdaterPreferences are the choices an earlier build's updater kept (UpdaterState.Legacy): each nil when it kept none. Its fields match driver.UpdatePreference's, which a backend reports them in.
type UpdaterPreferences struct {
	AutomaticChecks, AutomaticDownloads *bool
	Channel                             *string
}

// Fraction is the download's progress from 0 to 1, or 0 when Total is unknown or no bytes have arrived yet.
func (s UpdaterState) Fraction() float64 {
	if s.Total <= 0 || s.Loaded <= 0 {
		return 0
	}
	if s.Loaded >= s.Total {
		return 1
	}
	return float64(s.Loaded) / float64(s.Total)
}

// sameUpdaterState reports whether a and b say the same, releases included.
func sameUpdaterState(a, b UpdaterState) bool { return reflect.DeepEqual(a, b) }

// UpdaterStatus is the core's tracked read for updater.Status.
func UpdaterStatus(cx *Scope) UpdaterState { return cx.rt.updater.Get() }

func updaterState(s driver.UpdaterState) UpdaterState {
	return UpdaterState{Managed: UpdaterManaged(s.Managed), Store: s.Store, NativePreferences: s.NativePreferences, ReadsManifest: s.ReadsManifest,
		AutomaticChecks: s.AutomaticChecks, AutomaticDownloads: s.AutomaticDownloads, Channel: s.Channel,
		Releases: updateReleasesOf(s.Releases), LastCheck: s.LastCheck, CheckInterval: s.CheckInterval, Origin: s.Origin, Legacy: (*UpdaterPreferences)(s.Legacy)}
}

// reportedUpdaterState is the state after the platform's report s, which leaves cur's running check and download progress, which the core tracks itself, as they are, and the copy's origin and an earlier updater's choices, found as the app started, when it names none.
func reportedUpdaterState(s driver.UpdaterState, cur UpdaterState) UpdaterState {
	next := updaterState(s)
	next.Checking, next.Phase, next.Loaded, next.Total = cur.Checking, cur.Phase, cur.Loaded, cur.Total
	if next.Origin == (UpdaterOrigin{}) {
		next.Origin = cur.Origin
	}
	if next.Legacy == nil {
		next.Legacy = cur.Legacy
	}
	return next
}

// UpdaterOrigin is the core's part of updater.Origin.
type UpdaterOrigin = driver.UpdateOrigin

// UpdaterOriginKind is the core's part of updater.OriginKind.
type UpdaterOriginKind = driver.UpdateOriginKind

const (
	// UpdaterOriginUnknown is the core's part of updater.OriginUnknown.
	UpdaterOriginUnknown = driver.UpdateOriginUnknown
	// UpdaterOriginAppImage is the core's part of updater.OriginAppImage.
	UpdaterOriginAppImage = driver.UpdateOriginAppImage
	// UpdaterOriginBinary is the core's part of updater.OriginBinary.
	UpdaterOriginBinary = driver.UpdateOriginBinary
	// UpdaterOriginPackage is the core's part of updater.OriginPackage.
	UpdaterOriginPackage = driver.UpdateOriginPackage
	// UpdaterOriginPortable is the core's part of updater.OriginPortable.
	UpdaterOriginPortable = driver.UpdateOriginPortable
	// UpdaterOriginBundle is the core's part of updater.OriginBundle.
	UpdaterOriginBundle = driver.UpdateOriginBundle
)

// UpdaterAction is the core's part of updater.Action.
type UpdaterAction = driver.UpdateAction

const (
	// UpdaterActionNone is the core's part of updater.ActionNone.
	UpdaterActionNone = driver.UpdateActionNone
	// UpdaterActionPackage is the core's part of updater.ActionPackage.
	UpdaterActionPackage = driver.UpdateActionPackage
	// UpdaterActionReplace is the core's part of updater.ActionReplace.
	UpdaterActionReplace = driver.UpdateActionReplace
	// UpdaterActionPage is the core's part of updater.ActionPage.
	UpdaterActionPage = driver.UpdateActionPage
)

var (
	updaterPolicyMu sync.Mutex
	updaterPolicy   func(UpdaterOrigin) UpdaterAction
)

// SetUpdaterPolicy is the core's part of updater.Config's Policy, which updater.Configure sets.
func SetUpdaterPolicy(policy func(UpdaterOrigin) UpdaterAction) {
	updaterPolicyMu.Lock()
	updaterPolicy = policy
	updaterPolicyMu.Unlock()
}

// UpdaterActionFor is the action a copy from o takes, which the backends and nsgotest ask as the app starts: the one the app's policy (SetUpdaterPolicy) chooses, else DefaultUpdaterPolicy's.
func UpdaterActionFor(o UpdaterOrigin) UpdaterAction {
	updaterPolicyMu.Lock()
	policy := updaterPolicy
	updaterPolicyMu.Unlock()
	if policy == nil {
		return DefaultUpdaterPolicy(o)
	}
	return policy(o)
}

// DefaultUpdaterPolicy is the core's part of updater.DefaultPolicy.
func DefaultUpdaterPolicy(o UpdaterOrigin) UpdaterAction {
	switch {
	case (o.Kind == UpdaterOriginAppImage || o.Kind == UpdaterOriginPortable || o.Kind == UpdaterOriginBundle) && o.Writable:
		return UpdaterActionReplace
	case o.Kind == UpdaterOriginAppImage, o.Kind == UpdaterOriginPortable, o.Kind == UpdaterOriginBundle, o.Kind == UpdaterOriginBinary:
		return UpdaterActionPage
	case o.Kind == UpdaterOriginPackage && o.Direct && o.Can(UpdaterActionPackage):
		return UpdaterActionPackage
	case o.Kind == UpdaterOriginPackage && o.Manager == driver.SetupManager:
		// NSGo's setup installed it where the app may not write, which the setup cannot update.
		return UpdaterActionPage
	default:
		return UpdaterActionNone
	}
}

// SetUpdaterAutomaticChecks is the core's part of updater.SetAutomaticChecks.
func SetUpdaterAutomaticChecks(cx *Scope, on bool) {
	setUpdaterPreference(cx, &driver.UpdatePreference{AutomaticChecks: &on})
}

// ClearUpdaterAvailable is the core's part of updater.SetChannel where the
// updater keeps its own schedule (Linux, Windows and Android): it clears the
// releases found, so switching channels does not keep showing the previous
// channel's pending update.
func ClearUpdaterAvailable(cx *Scope) {
	state := cx.rt.updater.GetUntracked()
	if state.Releases == nil {
		return
	}
	state.Releases = nil
	cx.rt.updater.Set(state)
}

func setUpdaterPreference(cx *Scope, preference *driver.UpdatePreference) {
	if t := cx.tree(); t != nil {
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemCheckForUpdates, Payload: preference})
		t.changed = true
	}
}

// UpdaterMirrors is the core's part of updater.Mirrors: nsgo.yaml's updates.mirrors, the https URL prefixes the build reads its release manifest and packages through before their origin.
func UpdaterMirrors(cx *Scope) []string { return slices.Clone(cx.rt.updaterMirrors) }

// UpdaterConfig is the core's part of updater.Config: how the app updates, as it set before it runs, over what nsgo build built in, which the backends read as the app starts. Keys are the public keys in updatekey's text form; Schedule, nil for the build's, the automatic checks and downloads the app has by default and how long checks leave between them.
type UpdaterConfig struct {
	Version, Build string
	Feed           string
	Feeds          map[string]string
	Keys           []string
	Mirrors        []string
	Channels       map[string][]string
	Target         string
	Schedule       *UpdaterSchedule
}

// UpdaterSchedule is the core's part of updater.Schedule.
type UpdaterSchedule struct {
	Checks, Downloads bool
	Interval          time.Duration
}

var (
	updaterConfigMu  sync.Mutex
	updaterConfig    UpdaterConfig
	updaterConfigSet bool
)

// SetUpdaterConfig is the core's part of updater.Configure. The zero UpdaterConfig restores the build's.
func SetUpdaterConfig(c UpdaterConfig) {
	c.Feeds, c.Channels = maps.Clone(c.Feeds), maps.Clone(c.Channels)
	c.Keys, c.Mirrors = slices.Clone(c.Keys), slices.Clone(c.Mirrors)
	if c.Schedule != nil {
		s := *c.Schedule
		c.Schedule = &s
	}
	updaterConfigMu.Lock()
	updaterConfig, updaterConfigSet = c, c.Version != "" || c.Build != "" || c.Feed != "" || c.Feeds != nil || c.Keys != nil ||
		c.Mirrors != nil || c.Channels != nil || c.Target != "" || c.Schedule != nil
	updaterConfigMu.Unlock()
}

// UpdaterConfigured is what SetUpdaterConfig set, and whether it set anything, which the backends and nsgotest read as the app starts.
func UpdaterConfigured() (UpdaterConfig, bool) {
	updaterConfigMu.Lock()
	defer updaterConfigMu.Unlock()
	return updaterConfig, updaterConfigSet
}
