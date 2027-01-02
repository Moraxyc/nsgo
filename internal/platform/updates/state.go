package updates

import (
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Config is how the app updates, as the nsgo tool sets it from
// nsgo.yaml's updates; nsgo.Run gives it to the backend.
type Config struct {
	// App and ID are the app's name and identifier.
	App, ID string
	// Version is the running version as users see it, and Build the one
	// a release manifest's builds are compared with: the build number,
	// else Version.
	Version, Build string
	// Manifest is the release manifest (nsgo-update.yaml) Linux, Windows, macOS and Android read (ReadsManifest on macOS and Windows) for the default stream and each release channel Feeds does not name, ManifestKey nsgo.yaml's updates.key it must be signed with, as updatekey.ParsePublic reads it, or several such keys separated by spaces, Target the target whose packages it lists for this build, such as linux_x64, and Mirrors nsgo.yaml's updates.mirrors, the https URL prefixes put before the manifest's and packages' URLs and tried in order before their origin.
	Manifest, ManifestKey, Target string
	Mirrors                       []string
	// Feeds maps a release channel to its own manifest's URL, and Channels a release channel to those whose releases it takes besides its own (updatemanifest.Channels), both from the app's runtime configuration (updater.Configure).
	Feeds    map[string]string
	Channels map[string][]string
	// Automatic has the app check on its own: nsgo.Run checks once a day
	// as the app starts and as the user comes back to it. AutomaticDownloads, nsgo.yaml's updates.automatic_downloads, has a check in the background download what it finds and install it as the app quits, until the user chooses otherwise.
	Automatic, AutomaticDownloads bool
	// Interval is how long automatic checks leave between them, nsgo.yaml's updates.interval, 0 for a day.
	Interval time.Duration
	// Channel and Development distinguish intentionally disabled builds.
	Channel     string
	Development bool
	// PageOnly means this installation cannot install the release's package.
	PageOnly bool
	// Store is what installed the app and updates it in nsgo.yaml's
	// place, as the backend finds as the app starts: Google Play or
	// another store on Android, on Linux, Windows and macOS the package manager, sandbox or setup the
	// update policy leaves the copy to (ResolveLinux, ResolveWindows, ResolveMac), TestFlight on
	// iOS. Store installs read no release manifest; Google Play supports manual native checks.
	Store string
	// Origin is what Linux, Windows and macOS found out about where the copy came from, and
	// Action what the app's update policy chose for it (ResolveLinux, ResolveWindows, ResolveMac).
	Origin driver.UpdateOrigin
	Action driver.UpdateAction
	// Declined means the update policy left the copy to no known
	// package manager (UpdateActionNone), which reports the distribution
	// channel.
	Declined bool
}

// Decide keeps in as c's Origin and has decide, the app's update policy, choose its Action, taking the release's page for one the copy cannot take (driver.UpdateOrigin.Can), and turns it into c's Store, PageOnly or Declined.
func (c Config) Decide(in driver.UpdateOrigin, decide func(driver.UpdateOrigin) driver.UpdateAction) Config {
	c.Origin, c.Action = in, decide(in)
	if !in.Can(c.Action) {
		c.Action = driver.UpdateActionPage
	}
	switch managed, store := driver.UpdateManagedFor(in, c.Action); managed {
	case driver.UpdateManagedStore:
		c.Store = store
	case driver.UpdateManagedChannel:
		c.Declined = true
	case driver.UpdateManagedPage:
		c.PageOnly = true
	}
	return c
}

// ReadsManifest reports whether a macOS or Windows build checks the release manifest and installs from it: one whose manifest, or the runtime configuration's feeds, are named, as nsgo build names them in every direct build, never a store build or one built with nsgo_noupdates. A build without the key to verify the manifest with fails its checks.
func (c Config) ReadsManifest() bool {
	return built && (c.Manifest != "" || len(c.Feeds) > 0) && c.Channel != "store"
}

// CurrentBuild is the running build a manifest's releases are compared with: Build, else Version.
func (c Config) CurrentBuild() string {
	if c.Build != "" {
		return c.Build
	}
	return c.Version
}

// Checks reports whether the app has anything to check, appStore for iOS,
// which asks the App Store, and elsewhere its release manifest. It is constant false in a build of the none channel (built), where the callers' updaters and schedules compile away.
func (c Config) Checks(appStore bool) bool {
	return built && c.checks(appStore)
}

func (c Config) checks(appStore bool) bool {
	managed := c.State(appStore).Managed
	return managed == driver.UpdateManagedSelf || managed == driver.UpdateManagedPage
}

// PlayUpdates reports whether a manual check may enter Google's native update
// flow. Play keeps its own automatic schedule; other stores and disabled or
// development builds never enter this SDK or fall back to a release manifest.
func (c Config) PlayUpdates() bool {
	return c.Store == "com.android.vending" && !c.Development && c.Channel != "none" && c.Channel != "steam"
}

// AndroidStore names the store that installed an Android app, which
// updates it, from installer, the installing package: com.android.vending
// for Google Play. It is "" for an APK the user installed through the
// system's package installer, or adb did, and for none known. An
// installer it does not know is a store, so an app never sends a store's
// users to its own downloads, which stores forbid.
func AndroidStore(installer string) string {
	if installer == "" || installer == "com.android.shell" || strings.HasSuffix(installer, ".packageinstaller") {
		return ""
	}
	return installer
}

// RequestOf is what check it asks of a feed: its Update, else the default stream's releases without phased rollouts.
func RequestOf(it *driver.MountItem) driver.UpdateRequest {
	if it.Update() == nil {
		return driver.UpdateRequest{}
	}
	return *it.Update()
}

// State resolves build and installation facts without network I/O.
func (c Config) State(appStore bool) driver.UpdaterState {
	managed := driver.UpdateManagedSelf
	switch {
	case c.Store != "":
		managed = driver.UpdateManagedStore
	case c.Development:
		managed = driver.UpdateManagedDevelopment
	case c.Channel == "none" || c.Channel == "steam":
		managed = driver.UpdateManagedChannel
	case appStore:
		managed = driver.UpdateManagedPage
	case c.Channel == "store":
		managed = driver.UpdateManagedChannel
	case c.Manifest == "" && len(c.Feeds) == 0, c.Declined:
		managed = driver.UpdateManagedChannel
	case c.PageOnly:
		managed = driver.UpdateManagedPage
	}
	checks := managed == driver.UpdateManagedSelf || managed == driver.UpdateManagedPage
	return driver.UpdaterState{Managed: managed, Store: c.Store, AutomaticChecks: c.Automatic && checks, AutomaticDownloads: c.AutomaticDownloads && managed == driver.UpdateManagedSelf,
		CheckInterval: c.Interval, Origin: c.Origin, Mirrors: c.Mirrors}
}

// Reply is the answer to a check before it reads anything: the app, its running version and who updates it.
func (c Config) Reply(appStore bool) driver.Update {
	s := c.State(appStore)
	return driver.Update{App: c.App, Current: c.Version, Managed: s.Managed, Store: s.Store}
}
