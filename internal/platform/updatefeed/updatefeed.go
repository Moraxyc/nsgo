//go:build !nsgo_noupdates

// Package updatefeed finds a newer version of the app for Linux, Android, Windows and direct macOS builds, which install its packages themselves: it reads the release manifest (nsgo-update.yaml) through the app's mirrors, verifies it against the key built into the app, refuses one older than it accepted before, and selects the newest release the installation takes. A package of its own, so other targets link neither the manifest's reader nor its keys.
package updatefeed

import (
	"context"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
	"github.com/nsgo-dev/nsgo/internal/platform/updates"
	"github.com/nsgo-dev/nsgo/internal/updatemanifest"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

// now is the time phased rollouts are measured at, which tests set.
var now = time.Now

// Match reports whether a package of kind at url, which the release lists for the installation's target, is one this copy installs.
type Match func(kind updatemanifest.Kind, url string) bool

// Find reads c's release manifest and answers r with the newest release the installation takes, when that is newer than the running build, and the releases since the running build it supersedes: on r's channel and those it takes as c.Channels says (updatemanifest.Channels), read from the manifest c.Feeds names for each, else c.Manifest, rolled out to its group for a background check, listing packages for c.Target. The manifest and its packages are read through r's mirrors, or c's when r names none, before their origin, starting with the source that served last (r.Source), and a manifest of another app than c.ID, or listing an older newest build on those channels than r accepted before, is passed over. The answer names the first package match accepts, with its size, SHA-256 and sources, unless c offers only the page; and the source that served and what was accepted, for the next check.
func Find(ctx context.Context, c updates.Config, r driver.UpdateRequest, match Match) driver.Update {
	u := c.Reply(false)
	if !c.Checks(false) {
		return u
	}
	u.Source, u.Accepted = r.Source, r.Accepted
	var keys []updatekey.PublicKey
	for text := range strings.FieldsSeq(c.ManifestKey) {
		key, err := updatekey.ParsePublic(text)
		if err != nil {
			u.Err = "updates: the app's update key: " + err.Error()
			return u
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		u.Err = "updates: the app has no update key"
		return u
	}
	mirrors := r.Mirrors
	if mirrors == nil {
		mirrors = c.Mirrors
	}
	reader := updatemanifest.Reader{
		Feed: updatemanifest.Feed{URL: c.Manifest, Channels: c.Feeds}, Mirrors: Mirrors(mirrors), Source: r.Source,
		Get: func(ctx context.Context, url string) ([]byte, error) {
			return updatedownload.Get(ctx, url, updatemanifest.MaxSize)
		},
		Keys: keys, App: c.ID, Accepted: maps.Clone(r.Accepted),
	}
	q := updatemanifest.Query{Target: c.Target, Build: c.CurrentBuild(), Channels: updatemanifest.Channels(c.Channels).Allowed(r.Channel), Now: now()}
	if r.Phased {
		q.Group = int(r.RolloutID % updatemanifest.RolloutGroups)
	}
	found, err := reader.Find(ctx, q)
	u.Source, u.Accepted = reader.Source, reader.Accepted
	if found == nil {
		if err != nil {
			u.Err = "updates: " + err.Error()
		}
		return u
	}
	u.Version, u.URL = found.Version, webURL(found.Page)
	base, err := url.Parse(found.Manifest)
	if err != nil {
		return u
	}
	for _, r := range found.Since {
		u.Releases = append(u.Releases, driver.UpdateRelease{Version: r.Version, Build: r.Build, Channel: r.Channel, Published: r.Published, Page: webURL(r.Page),
			Notes: notes(r.Notes, base, reader.Sources)})
	}
	for _, pkg := range found.Targets[c.Target] {
		ref, err := pkg.Resolve(base)
		if err != nil || webURL(ref.String()) == "" {
			continue
		}
		link := ref.String()
		if u.URL == "" {
			// A release without a page offers its package's download instead.
			u.URL = link
		}
		if u.Download != "" || c.PageOnly || match == nil || !match(pkg.Kind, link) {
			continue
		}
		u.Download, u.SHA256, u.Size = link, pkg.SHA256, pkg.Size
		u.Sources = reader.Sources(link)
		for _, p := range pkg.Patches {
			ref, err := p.Resolve(base)
			if err != nil || webURL(ref.String()) == "" {
				continue
			}
			u.Patches = append(u.Patches, driver.UpdatePatch{URL: ref.String(), Sources: reader.Sources(ref.String()), Size: p.Size, SHA256: p.SHA256, BaseSize: p.BaseSize, BaseSHA256: p.BaseSHA256})
		}
	}
	return u
}

// notes are a release's notes by language, the default first and then the others by tag, each file's URL resolved against base, the URL of the manifest that listed the release, and read from the sources the reader gives for it. A file whose URL is not https is left out.
func notes(byLang map[string]updatemanifest.Notes, base *url.URL, sources func(string) []string) []driver.UpdateNotes {
	var out []driver.UpdateNotes
	for _, lang := range slices.Sorted(maps.Keys(byLang)) {
		n := byLang[lang]
		if n.File.URL == "" {
			out = append(out, driver.UpdateNotes{Language: lang, Text: n.Text})
			continue
		}
		ref, err := n.File.Resolve(base)
		if err != nil || webURL(ref.String()) == "" {
			continue
		}
		link := ref.String()
		out = append(out, driver.UpdateNotes{Language: lang, URL: link, Sources: sources(link), Size: n.File.Size, SHA256: n.File.SHA256})
	}
	return out
}

// Mirrors is mirrors without the prefixes that are not https URLs, which a mirror must be so that reading through it keeps the transport's protection.
func Mirrors(mirrors []string) []string {
	var kept []string
	for _, m := range mirrors {
		if ValidMirror(m) {
			kept = append(kept, m)
		}
	}
	return kept
}

// ValidMirror reports whether mirror is an https URL with a host, which a mirror's prefix must be.
func ValidMirror(mirror string) bool {
	u, err := url.Parse(mirror)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && !strings.ContainsAny(mirror, " \t\r\n")
}

// webURL returns link when it is an https URL with a host, else "".
func webURL(link string) string {
	u, err := imageload.ParseHTTPSURL(strings.TrimSpace(link), false)
	if err != nil {
		return ""
	}
	return u.String()
}

// Linux matches the packages c's copy installs as the update policy chose (updates.LinuxOffers): a Debian package for dpkg's, an Arch package for pacman's, an AppImage to replace the running one, each named with the suffix of its kind.
func Linux(c updates.Config) Match {
	return func(kind updatemanifest.Kind, link string) bool {
		want := map[updatemanifest.Kind]updates.LinuxPackageKind{
			updatemanifest.Deb: updates.LinuxPackageDeb, updatemanifest.Pacman: updates.LinuxPackageArch, updatemanifest.AppImage: updates.LinuxPackageAppImage,
		}[kind]
		return want != updates.LinuxPackageNone && updates.LinuxPackageFormat(link) == want && updates.LinuxOffers(c, link)
	}
}

// Windows matches the package c's copy installs as the update policy chose: the release's setup for a copy NSGo's setup installed (driver.UpdateActionPackage), its portable executable to replace a portable one (driver.UpdateActionReplace), each a .exe.
func Windows(c updates.Config) Match {
	return func(kind updatemanifest.Kind, link string) bool {
		u, err := url.Parse(link)
		if err != nil || !strings.HasSuffix(strings.ToLower(path.Base(u.Path)), ".exe") {
			return false
		}
		switch kind {
		case updatemanifest.Setup:
			return c.Action == driver.UpdateActionPackage && driver.SetupInstalled(c.Origin)
		case updatemanifest.Exe:
			return c.Action == driver.UpdateActionReplace && c.Origin.Kind == driver.UpdateOriginPortable
		}
		return false
	}
}

// Android matches an APK, named with its suffix, which Android's package installer installs.
func Android(kind updatemanifest.Kind, link string) bool {
	u, err := url.Parse(link)
	return err == nil && kind == updatemanifest.APK && strings.HasSuffix(path.Base(u.Path), ".apk")
}

// Mac matches a disk image or a zip of the app, each named with its suffix, when the update policy has c's macOS copy replace its bundle (updates.ResolveMac), which installs either: the first of them the release lists, in its order of preference.
func Mac(c updates.Config) Match {
	return func(kind updatemanifest.Kind, link string) bool {
		u, err := url.Parse(link)
		if err != nil || c.Action != driver.UpdateActionReplace {
			return false
		}
		name := strings.ToLower(path.Base(u.Path))
		return kind == updatemanifest.DMG && strings.HasSuffix(name, ".dmg") || kind == updatemanifest.Zip && strings.HasSuffix(name, ".zip")
	}
}
