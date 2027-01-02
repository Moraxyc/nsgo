package updater

import "github.com/nsgo-dev/nsgo/core"

// Origin is what NSGo found out, as the app started, about where the running copy came from: its Kind, the Manager and Package that own it, whether that package carries NSGo's direct-release marker (Direct), whether the app may write the directory holding the copy (Writable), and its Path. A probe that failed or ran out of time reports OriginUnknown, naming the Manager and Package it found if any, rather than a guess. Linux, Windows and macOS report one; elsewhere it is the zero Origin, and the build's channel decides how the app updates. On macOS, a copy in Nix's store, or in the folders nix-darwin and Home Manager copy apps to, is Nix's; Path is the app's bundle, and Writable says the app may replace it: its folder and the bundle are writable, and it is neither translocated by Gatekeeper nor on a read-only volume such as the disk image it came on. A bundle a Homebrew cask installed is an OriginBundle whose Manager is Homebrew and Package the cask's token.
//
// Manager is dpkg, pacman, rpm, Nix, Guix, Homebrew, Flatpak, Snap, Scoop, winget or MSIX, as each spells itself, setup for a Windows copy NSGo's setup installed, whose Package is the app's ID and which is Direct, or "". A winget copy is Direct when winget ran NSGo's setup, as the manifest nsgo build writes tells it, and the next setup updates it; otherwise it is a portable package, which winget refuses to upgrade once its file changed. winget leaves no other trace of running a setup, so a copy installed through a manifest without NSGo's /WINGET switch is the setup's. nsgo build marks the direct channel's Debian and Arch packages in their metadata, with the control field NSGo-Channel: direct and the .PKGINFO entry xdata = nsgo-channel=direct, rather than with a file they install, so a package a distribution, a PPA or an AUR PKGBUILD builds, from source or from the release's files, is not Direct.
type Origin = core.UpdaterOrigin

// OriginKind is the form an installed copy takes.
type OriginKind = core.UpdaterOriginKind

const (
	// OriginUnknown says a probe failed or ran out of time, or the platform reports nothing.
	OriginUnknown = core.UpdaterOriginUnknown
	// OriginAppImage is an AppImage the app runs from.
	OriginAppImage = core.UpdaterOriginAppImage
	// OriginBinary is an executable no package manager owns.
	OriginBinary = core.UpdaterOriginBinary
	// OriginPackage is a copy Origin.Manager owns.
	OriginPackage = core.UpdaterOriginPackage
	// OriginPortable is a Windows executable no setup or package manager installed, run where the user put it.
	OriginPortable = core.UpdaterOriginPortable
	// OriginBundle is a macOS app bundle, which a Homebrew cask may have installed.
	OriginBundle = core.UpdaterOriginBundle
)

// Action is how an installed copy updates, which the app's update policy chooses (Config.Policy).
type Action = core.UpdaterAction

const (
	// ActionNone leaves the copy to its Manager: it reports ManagedStore with Store naming the Manager, or ManagedChannel when none is known, and checks no feed and keeps no schedule.
	ActionNone = core.UpdaterActionNone
	// ActionPackage installs the release's package through the Manager: dpkg or pacman, which asks the user for administrator rights through pkexec, or for a Windows copy NSGo's setup installed, run by the user or by winget, the release's setup, which runs quietly once the app quits and starts it again: ManagedSelf.
	ActionPackage = core.UpdaterActionPackage
	// ActionReplace replaces the AppImage or portable Windows executable the app runs from, or the macOS app bundle, in place: ManagedSelf.
	ActionReplace = core.UpdaterActionReplace
	// ActionPage offers the release's page, which installs nothing: ManagedPage.
	ActionPage = core.UpdaterActionPage
)

// DefaultPolicy is the conservative update policy an app has unless it sets its own: an AppImage or a portable Windows executable whose directory is writable, or a macOS bundle the app may replace, a Homebrew cask's included, replaces itself, a read-only one or an executable no package manager owns offers the release's page, a package carrying NSGo's direct-release marker installs the next one through dpkg or pacman, a copy NSGo's Windows setup installed, run by the user or by winget, runs the next setup, or offers the page where the app may not write its directory, and every other copy, owned without the marker or unknown, is left to its package manager (ActionNone), so pkexec never runs for a package NSGo did not build for the direct channel.
func DefaultPolicy(o Origin) Action { return core.DefaultUpdaterPolicy(o) }
