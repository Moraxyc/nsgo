package driver

import "time"

// UpdateManaged identifies who updates this installed copy, without a feed request.
type UpdateManaged uint8

const (
	UpdateManagedUnavailable UpdateManaged = iota
	UpdateManagedSelf
	UpdateManagedPage
	UpdateManagedDevelopment
	UpdateManagedChannel
	UpdateManagedStore
)

// UpdaterState is the updater's latest snapshot. NativePreferences means the platform updater owns persistence and the schedule, as a browser's or a mini program's host does; otherwise package updater does. Channel is the release channel the user opted into, "" for the default stream, where the platform updater keeps it. CheckInterval is how long the app's own scheduler leaves between background checks, 0 for a day.
type UpdaterState struct {
	Managed           UpdateManaged
	Store             string
	NativePreferences bool
	// ReadsManifest says the backend reads the release manifest and installs its package itself where its platform has a store or a native updater too: a direct macOS build, which reports it, unlike an App Store build.
	ReadsManifest                       bool
	AutomaticChecks, AutomaticDownloads bool
	Channel                             string
	// Releases are those the platform's updater last found since the running version, newest first, the one it offers first; none when it found none.
	Releases      []UpdateRelease
	LastCheck     time.Time
	CheckInterval time.Duration
	Origin        UpdateOrigin
	// Legacy are the choices the updater of the app's earlier builds kept, Sparkle on macOS and WinSparkle on Windows, which package updater moves into its own partition once; nil for none.
	Legacy *UpdatePreference
	// Mirrors are the https URL prefixes nsgo.yaml's updates.mirrors lists, which a check reads the manifest and its packages through before their origin unless the app replaced them (updater.SetMirrors).
	Mirrors []string
}

// UpdateOrigin is what a backend found out, as the app started, about where the running copy came from (updater.Origin). Linux, Windows and macOS report one.
type UpdateOrigin struct {
	// Kind is the form the copy takes.
	Kind UpdateOriginKind
	// Manager names what owns the copy: dpkg, pacman, rpm, Nix, Guix, Homebrew, Flatpak, Snap, Scoop, winget or MSIX, as each spells itself, or setup, NSGo's Windows setup; "" when nothing does, or nothing is known.
	Manager string
	// Package is the owning package's name, "" with no Manager or for a macOS app copied out of Nix's store: the app's ID for NSGo's Windows setup, the name of the key it registers the installation under, the package's identifier for winget, its family name for MSIX and the cask's token for a Homebrew cask.
	Package string
	// Direct reports that the owning package carries NSGo's direct-release marker, which nsgo build writes into the metadata of the direct channel's Debian and Arch packages and which a package rebuilt from their files does not inherit, and that NSGo's Windows setup, the direct channel's installer, installed the copy, run by the user or by winget.
	Direct bool
	// Writable reports whether the app may write the directory holding Path, where replacing the copy in place puts the new one, and for a macOS bundle the bundle itself, which is neither translocated nor on a read-only volume.
	Writable bool
	// Path is the AppImage the app runs from, the macOS app bundle, else its executable.
	Path string
}

// UpdateOriginKind is the form an installed copy takes (updater.OriginKind).
type UpdateOriginKind uint8

const (
	// UpdateOriginUnknown says a probe failed or timed out, or the platform reports nothing.
	UpdateOriginUnknown UpdateOriginKind = iota
	// UpdateOriginAppImage is an AppImage the app runs from.
	UpdateOriginAppImage
	// UpdateOriginBinary is an executable nothing owns.
	UpdateOriginBinary
	// UpdateOriginPackage is a copy that Manager owns.
	UpdateOriginPackage
	// UpdateOriginPortable is a Windows executable no setup or package manager installed, run where the user put it.
	UpdateOriginPortable
	// UpdateOriginBundle is a macOS app bundle.
	UpdateOriginBundle
)

// SetupManager is the Manager of a Windows copy NSGo's setup installed.
const SetupManager = "setup"

// The Managers of Windows copies other than NSGo's setup alone. WingetManager is one of two: a copy winget ran NSGo's setup for, which is Direct and the setup updates (SetupInstalled), or a portable one winget put in place itself.
const (
	WingetManager = "winget"
	ScoopManager  = "Scoop"
	MSIXManager   = "MSIX"
)

// SetupInstalled reports whether NSGo's Windows setup installed the copy from o, run by the user or by winget, so the release's setup updates it.
func SetupInstalled(o UpdateOrigin) bool {
	return o.Kind == UpdateOriginPackage && (o.Manager == SetupManager || o.Manager == WingetManager && o.Direct)
}

// UpdateAction is how an installed copy updates (updater.Action).
type UpdateAction uint8

const (
	// UpdateActionNone leaves the copy to its Manager.
	UpdateActionNone UpdateAction = iota
	// UpdateActionPackage installs the release's package through Manager.
	UpdateActionPackage
	// UpdateActionReplace replaces the AppImage, the portable executable or the macOS app bundle in place.
	UpdateActionReplace
	// UpdateActionPage offers the release's page.
	UpdateActionPage
)

// Can reports whether the copy can take a: a package only where dpkg or pacman owns it, or NSGo's Windows setup does in a directory the app may write, as the setup never asks for administrator rights and releases carry no other package, and a replacement only of an AppImage or a portable Windows executable whose directory is writable, or a macOS app bundle the app may replace (Writable), as releases carry no other bare executable. Offering the page or nothing is always possible.
func (in UpdateOrigin) Can(a UpdateAction) bool {
	switch a {
	case UpdateActionPackage:
		return in.Kind == UpdateOriginPackage && in.Package != "" && (in.Manager == "dpkg" || in.Manager == "pacman" || SetupInstalled(in) && in.Writable)
	case UpdateActionReplace:
		return (in.Kind == UpdateOriginAppImage || in.Kind == UpdateOriginPortable || in.Kind == UpdateOriginBundle) && in.Writable
	case UpdateActionNone, UpdateActionPage:
		return true
	default:
		return false
	}
}

// UpdateManagedFor is who updates a copy from o once it takes a, and the store that names: the copy itself for a package or replacement it can take, the release's page for UpdateActionPage or one it cannot take, and for UpdateActionNone its Manager as a store, or its distribution channel when no Manager is known.
func UpdateManagedFor(o UpdateOrigin, a UpdateAction) (UpdateManaged, string) {
	switch {
	case a == UpdateActionNone && o.Manager != "":
		return UpdateManagedStore, o.Manager
	case a == UpdateActionNone:
		return UpdateManagedChannel, ""
	case a == UpdateActionPage || !o.Can(a):
		return UpdateManagedPage, ""
	default:
		return UpdateManagedSelf, ""
	}
}

// UpdatePreference changes one preference through ItemCheckForUpdates instead of checking the feed. Nil leaves that preference alone.
type UpdatePreference struct {
	AutomaticChecks, AutomaticDownloads *bool
	Channel                             *string
}

// UpdateRequest narrows the releases an ItemCheckForUpdates may offer, for a backend that reads the release manifest itself (Linux, Windows and Android): Channel is the release channel the user opted into, "" for the default stream only, and Phased applies phased rollouts to the installation RolloutID identifies, as a background check does and a manual one does not.
//
// Mirrors are the https URL prefixes the manifest and its packages are read through before their origin, nil for the build's own (UpdaterState.Mirrors); Source is the one that served the last check, a mirror's prefix or "origin", tried first; and Accepted holds the newest build each manifest listed on the installation's channels when last accepted, keyed by its URL and those channels (updatemanifest.Reader.Accepted), so an older one is refused. The answer carries the new Source and Accepted for the updater to keep.
type UpdateRequest struct {
	Channel   string
	Phased    bool
	RolloutID uint32
	Mirrors   []string
	Source    string
	Accepted  map[string]string
}

// UpdateRelease is one release a feed lists (updater.Release): its version as users see it and the build compared, the release channel it is on, "" for the default stream, when it was published, its page and its notes in each language the feed has them in, the default first.
type UpdateRelease struct {
	Version, Build, Channel string
	Published               time.Time
	Page                    string
	Notes                   []UpdateNotes
}

// Found is the releases an updater that names only the version it offers and that version's notes, as plain text, reports: none for no version.
func Found(version, notes string) []UpdateRelease {
	if version == "" {
		return nil
	}
	r := UpdateRelease{Version: version}
	if notes != "" {
		r.Notes = []UpdateNotes{{Text: notes}}
	}
	return []UpdateRelease{r}
}

// UpdateNotes are a release's notes in one language (updater.Notes): Language is a BCP 47 tag, "" for the release's default language, and Text the Markdown, or "" for notes in a file beside the release manifest, at URL at its origin, read from Sources in order, its mirrors then URL, whose Size and SHA256 the verified manifest pins.
type UpdateNotes struct {
	Language, Text string
	URL            string
	Sources        []string
	Size           int64
	SHA256         string
}
