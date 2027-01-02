//go:build (linux || darwin) && !nsgo_noupdates

package updates

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// macApp makes dir/Hello.app with its executable and returns the executable's path.
func macApp(t *testing.T, dir string) string {
	t.Helper()
	exe := filepath.Join(dir, "Hello.app", "Contents", "MacOS", "Hello")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestMacOriginReportsTheBundleAndWhetherItMayBeReplaced(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := macApp(t, dir)
	bundle := filepath.Join(dir, "Hello.app")
	if got := MacOrigin(exe); got.Kind != driver.UpdateOriginBundle || got.Path != bundle || !got.Writable {
		t.Fatalf("writable bundle: %+v", got)
	}
	// A link to the executable names the bundle it lies in, which is what is replaced.
	link := filepath.Join(dir, "hello")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	if got := MacOrigin(link); got.Path != bundle {
		t.Fatalf("through a link: %+v", got)
	}
	if got := MacOrigin(filepath.Join(dir, "hello-cli")); got.Kind != driver.UpdateOriginBinary {
		t.Fatalf("an executable in no bundle: %+v", got)
	}
	if os.Geteuid() != 0 {
		// A folder the user may not write, as /Applications is for a standard user's admin-installed app, keeps the bundle in place.
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
		if got := MacOrigin(exe); got.Writable {
			t.Fatalf("a bundle in a read-only folder is writable: %+v", got)
		}
		os.Chmod(dir, 0o755)
		if err := os.Chmod(bundle, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(bundle, 0o755) })
		if got := MacOrigin(exe); got.Writable {
			t.Fatalf("a read-only bundle is writable: %+v", got)
		}
		os.Chmod(bundle, 0o755)
	}
	// Gatekeeper's App Translocation runs a quarantined app from a read-only mount.
	translocated := filepath.Join(dir, "AppTranslocation", "1234")
	if got := MacOrigin(macApp(t, translocated)); got.Kind != driver.UpdateOriginBundle || got.Writable {
		t.Fatalf("a translocated bundle: %+v", got)
	}
}

func TestMacOriginNamesNix(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := "/nix/store/0c8x1m-hello-1.0/Applications/Hello.app"
	for exe, path := range map[string]string{
		app + "/Contents/MacOS/Hello":           app,
		"/nix/store/0c8x1m-hello-1.0/bin/hello": "/nix/store/0c8x1m-hello-1.0/bin/hello",
	} {
		want := driver.UpdateOrigin{Kind: driver.UpdateOriginPackage, Manager: "Nix", Package: "hello-1.0", Path: path}
		if got := MacOrigin(exe); got != want {
			t.Errorf("MacOrigin(%q) = %+v, want %+v", exe, got, want)
		}
	}
	// nix-darwin and Home Manager copy apps out of the store, Home Manager into a folder the user can write.
	for _, folder := range []string{"Nix Apps", "Home Manager Apps"} {
		exe := macApp(t, filepath.Join(dir, "Applications", folder))
		want := driver.UpdateOrigin{Kind: driver.UpdateOriginPackage, Manager: "Nix", Writable: true, Path: filepath.Join(dir, "Applications", folder, "Hello.app")}
		if got := MacOrigin(exe); got != want {
			t.Errorf("%s: MacOrigin = %+v, want %+v", folder, got, want)
		}
	}
	// Another folder of the user's stays a bundle the app replaces.
	if got := MacOrigin(macApp(t, filepath.Join(dir, "Applications", "Tools"))); got.Kind != driver.UpdateOriginBundle || !got.Writable {
		t.Errorf("a bundle in the user's folder: %+v", got)
	}
}

func TestResolveMacLeavesNixCopiesToNix(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := macApp(t, filepath.Join(dir, "Applications", "Home Manager Apps"))
	direct := Config{Channel: "direct", Manifest: "https://example.com/nsgo-update.yaml", ManifestKey: "key", Target: "macos_universal"}
	none := func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionNone }
	for _, c := range []Config{direct, {Channel: "none"}} {
		c = ResolveMac(c, exe, none)
		if s := c.State(false); s.Managed != driver.UpdateManagedStore || s.Store != "Nix" || c.Checks(false) {
			t.Errorf("%s channel: %+v, checks %v", c.Channel, s, c.Checks(false))
		}
	}
	// A policy cannot have the app replace a bundle Nix owns, writable or not.
	c := ResolveMac(direct, exe, func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionReplace })
	if c.Action != driver.UpdateActionPage || !c.PageOnly {
		t.Errorf("replacing Nix's copy: %+v", c)
	}
}

func TestResolveMacAsksThePolicyOnlyForBuildsReadingTheManifest(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := macApp(t, dir)
	direct := Config{Channel: "direct", Manifest: "https://example.com/nsgo-update.yaml", ManifestKey: "key", Target: "macos_universal"}
	replace := func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionReplace }
	asked := 0
	counting := func(o driver.UpdateOrigin) driver.UpdateAction { asked++; return replace(o) }

	c := ResolveMac(direct, exe, counting)
	if asked != 1 || c.Action != driver.UpdateActionReplace || c.PageOnly || c.State(false).Managed != driver.UpdateManagedSelf {
		t.Fatalf("writable bundle: asked %d, %+v", asked, c)
	}
	// An action the bundle cannot take offers the page.
	c = ResolveMac(direct, exe, func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionPackage })
	if c.Action != driver.UpdateActionPage || !c.PageOnly || c.State(false).Managed != driver.UpdateManagedPage {
		t.Fatalf("a package for a bundle: %+v", c)
	}
	// A policy leaving the copy alone checks nothing.
	c = ResolveMac(direct, exe, func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionNone })
	if !c.Declined || c.Checks(false) {
		t.Fatalf("declined: %+v", c)
	}
	if os.Geteuid() != 0 {
		// A bundle the app may not replace offers the release's page, even when the policy asks to replace it.
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		c = ResolveMac(direct, exe, replace)
		os.Chmod(dir, 0o755)
		if c.Origin.Writable || c.Action != driver.UpdateActionPage || !c.PageOnly || c.State(false).Managed != driver.UpdateManagedPage {
			t.Fatalf("unwritable folder: %+v", c)
		}
	}
	// Builds without a manifest, the Mac App Store's and development builds report the bundle without asking.
	for _, other := range []Config{
		{Channel: "direct"},
		{Channel: "store", Manifest: direct.Manifest, ManifestKey: "key"},
		{Channel: "direct", Manifest: direct.Manifest, ManifestKey: "key", Development: true},
	} {
		asked = 0
		c = ResolveMac(other, exe, counting)
		if asked != 0 || c.Origin.Kind != driver.UpdateOriginBundle || c.Action != driver.UpdateActionNone || c.PageOnly || c.Declined {
			t.Fatalf("%+v: asked %d, %+v", other, asked, c)
		}
	}
}

func TestCaskOfFollowsTheLinkHomebrewLeaves(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	prefixes := []string{filepath.Join(dir, "opt"), filepath.Join(dir, "usr")}
	// cask has Homebrew's record of the app it put at target: its metadata and a link named as in the disk image.
	cask := func(prefix, token, name, target string) {
		t.Helper()
		room := filepath.Join(prefix, "Caskroom", token)
		for _, d := range []string{filepath.Join(room, ".metadata", "1.0"), filepath.Join(room, "1.0")} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(target, filepath.Join(room, "1.0", name)); err != nil {
			t.Fatal(err)
		}
	}
	applications := filepath.Join(dir, "Applications")
	custom := filepath.Join(dir, "My Apps") // --appdir
	linked := filepath.Join(dir, "linked")  // an appdir that is a link
	var bundles []string
	for _, folder := range []string{applications, custom, filepath.Join(dir, "real"), filepath.Join(dir, "elsewhere")} {
		bundles = append(bundles, MacBundle(macApp(t, folder)))
	}
	if err := os.Symlink(filepath.Join(dir, "real"), linked); err != nil {
		t.Fatal(err)
	}
	for _, bundle := range bundles {
		if got := caskOf(bundle, prefixes); got != "" {
			t.Fatalf("%s with no Homebrew is cask %q", bundle, got)
		}
	}
	cask(prefixes[0], "hello", "Hello.app", bundles[0])
	cask(prefixes[0], "gone", "Hello.app", filepath.Join(dir, "deleted", "Hello.app"))
	cask(prefixes[1], "hello-renamed", "Hello Beta.app", bundles[1]) // app "Hello Beta.app", target: "Hello.app"
	cask(prefixes[1], "hello-linked", "Hello.app", filepath.Join(linked, "Hello.app"))
	for i, want := range []string{"hello", "hello-renamed", "hello-linked", ""} {
		if got := caskOf(bundles[i], prefixes); got != want {
			t.Errorf("caskOf(%s) = %q, want %q", bundles[i], got, want)
		}
	}

	defer func(p []string) { homebrewPrefixes = p }(homebrewPrefixes)
	homebrewPrefixes = prefixes
	direct := Config{Channel: "direct", Manifest: "https://example.com/nsgo-update.yaml", ManifestKey: "key", Target: "macos_universal"}
	exe := filepath.Join(bundles[0], "Contents", "MacOS", "Hello")
	want := driver.UpdateOrigin{Kind: driver.UpdateOriginBundle, Manager: "Homebrew", Package: "hello", Writable: true, Path: bundles[0]}
	c := ResolveMac(direct, exe, func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionReplace })
	if c.Origin != want || c.Action != driver.UpdateActionReplace || c.State(false).Managed != driver.UpdateManagedSelf {
		t.Errorf("a cask's copy replacing itself: %+v", c)
	}
	c = ResolveMac(direct, exe, func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionNone })
	if s := c.State(false); s.Managed != driver.UpdateManagedStore || s.Store != "Homebrew" {
		t.Errorf("a cask's copy left to Homebrew: %+v", s)
	}
}

func TestMacOriginNamesHomebrewsCellar(t *testing.T) {
	for exe, path := range map[string]string{
		"/opt/homebrew/Cellar/hello/1.0/bin/hello":                   "/opt/homebrew/Cellar/hello/1.0/bin/hello",
		"/usr/local/Cellar/hello/1.0/Hello.app/Contents/MacOS/Hello": "/usr/local/Cellar/hello/1.0/Hello.app",
	} {
		want := driver.UpdateOrigin{Kind: driver.UpdateOriginPackage, Manager: "Homebrew", Package: "hello", Path: path}
		if got := MacOrigin(exe); got != want {
			t.Errorf("MacOrigin(%q) = %+v, want %+v", exe, got, want)
		}
	}
}
