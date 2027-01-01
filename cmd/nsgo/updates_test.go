package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

// updatingProject loads an app whose nsgo.yaml adds yaml to updates with
// a key nsgo keygen would print, and returns its secret key.
func updatingProject(t *testing.T, yaml string) (*project, updatekey.SecretKey) {
	t.Helper()
	dir := t.TempDir()
	key, err := updatekey.Generate(updatekey.Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": "name: Hello\nid: dev.example.hello\nversion: 1.2.0\nbuild_number: 12\nrelease: {github: example/hello}\nupdates: {key: '" +
			key.Public().String() + "'" + yaml + "}\n",
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p, key
}

func TestUpdatesConfig(t *testing.T) {
	for _, c := range []struct {
		yaml, err string
	}{
		{"updates: {feed: https://example.com/hello}", "key holds no public key"},
		{"updates: {automatic: false}", "key holds no public key"},
		{"updates: {key: updates.pub}", "updates: key"},
		{"updates: {channel: brew}", "is not direct, store, steam or none"},
		{"updates: {interval: 4m, channel: store}", "at least 5m"},
		{"updates: {interval: daily, channel: store}", "at least 5m"},
		{"updates: {interval: 6h}", "key holds no public key"},
		{"updates: {interval: 5m}", "key holds no public key"},
	} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"nsgo.yaml": "name: app\nid: dev.example.app\n" + c.yaml + "\n"})
		if _, err := load(dir); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, want %q", c.yaml, err, c.err)
		}
	}
	p, _ := updatingProject(t, "")
	if got := p.feedBase(); got != "https://github.com/example/hello/releases/latest/download/" {
		t.Errorf("feed %s", got)
	}
	if flags := strings.Join(p.updateLdflags([]string{"GOOS=ios", "GOARCH=arm64"}), " "); strings.Contains(flags, "updateManifest") {
		t.Errorf("iOS, which the App Store updates, reads the release manifest: %s", flags)
	}
	if got := p.downloadURL("hello-1.2.0-macos-arm64.dmg"); got != "https://github.com/example/hello/releases/download/v1.2.0/hello-1.2.0-macos-arm64.dmg" {
		t.Errorf("download %s", got)
	}
	if !p.updatesAutomatic() {
		t.Error("updates are not automatic by default")
	}
	// Each architecture of a universal app installs the universal app's packages.
	if flags := strings.Join(p.updateLdflags([]string{"GOOS=darwin", "GOARCH=amd64"}), " "); !strings.Contains(flags, "updateTarget=macos_x64'") {
		t.Errorf("an Intel Mac build's flags %s", flags)
	}
	universal := *p
	universal.updateTarget = "macos_universal"
	if flags := strings.Join(universal.updateLdflags([]string{"GOOS=darwin", "GOARCH=amd64"}), " "); !strings.Contains(flags, "updateTarget=macos_universal'") {
		t.Errorf("a universal app's Intel flags %s", flags)
	}
	p, _ = updatingProject(t, ", feed: 'https://example.com/hello', automatic: false")
	if flags := strings.Join(p.updateLdflags([]string{"GOOS=windows", "GOARCH=amd64"}), " "); !strings.Contains(flags, "updateManifest=https://example.com/hello/nsgo-update.yaml'") {
		t.Errorf("manifest under a feed of its own %s", flags)
	}
	if got := p.releasePage(); got != "" {
		t.Errorf("a feed of its own has the release page %s", got)
	}
	if p.updatesAutomatic() {
		t.Error("automatic: false checks on its own")
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": "name: app\nid: dev.example.app\nupdates: {key: '" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" + "', feed: 'http://example.com'}\n"})
	if _, err := load(dir); err == nil || !strings.Contains(err.Error(), "not an https URL") {
		t.Errorf("an http feed: %v", err)
	}
}

// The channel the builds are handed out through decides what they carry
// and check.
func TestUpdateChannels(t *testing.T) {
	// A store's builds need no key: iOS asks the App Store, and the
	// others carry no updater and read no release manifest.
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.yaml": "name: app\nid: dev.example.app\nversion: 1.2.0\nupdates: {channel: store}\n"})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !p.updatesOn() || p.updates() {
		t.Errorf("store: checks %v, updates itself %v", p.updatesOn(), p.updates())
	}
	ios := strings.Join(p.updateLdflags([]string{"GOOS=ios", "GOARCH=arm64"}), " ")
	if !strings.Contains(ios, "updateAutomatic=1") {
		t.Errorf("a store's iOS flags %s do not check the App Store", ios)
	}
	if flags := strings.Join(p.updateLdflags([]string{"GOOS=linux", "GOARCH=amd64"}), " "); strings.Contains(flags, "updateManifest") {
		t.Errorf("a store's Linux flags %s name a release manifest", flags)
	}
	if p.legacyAppcasts() {
		t.Error("a store's release writes legacy appcasts")
	}
	if err := p.checkUpdateFeed("windows_x64"); err != nil {
		t.Errorf("a store's build: %v", err)
	}
	// Stores review REQUEST_INSTALL_PACKAGES, which only the direct channel's installs need.
	const install = "android.permission.REQUEST_INSTALL_PACKAGES"
	if slices.Contains(p.androidPermissions(), install) {
		t.Errorf("a store's Android app asks for %v", p.androidPermissions())
	}
	// None, as from -channel none, checks nothing, a key or not.
	p, _ = updatingProject(t, "")
	if perms := p.androidPermissions(); !slices.Equal(perms, []string{install}) {
		t.Errorf("a direct Android app asks for %v, want the installer's permission", perms)
	}
	p.Updates.Channel = channelNone
	if p.updatesOn() || !strings.Contains(strings.Join(p.updateLdflags([]string{"GOOS=ios", "GOARCH=arm64"}), " "), "updateChannel=none") || p.legacyAppcasts() {
		t.Error("channel none checks for updates")
	}
	if slices.Contains(p.androidPermissions(), install) {
		t.Errorf("channel none's Android app asks for %v", p.androidPermissions())
	}
	// The direct channel signs its installers, so it needs the key.
	p.Updates.Channel, p.updatesPublic = channelDirect, nil
	if err := p.checkUpdateFeed("macos_arm64"); err == nil || !strings.Contains(err.Error(), "updates.key") {
		t.Errorf("the direct channel without a key: %v", err)
	}
	p.Updates.Channel = "brew"
	if err := p.checkUpdateFeed("macos_arm64"); err == nil {
		t.Error("-channel brew built")
	}
}

func TestGithubFromRemoteRejectsBreakoutChars(t *testing.T) {
	for _, u := range []string{
		"https://github.com/o/p' -X main.pwned=INJECTED -X 'q.z=",
		"git@github.com:o/p name.git",
		"https://github.com/o/p\"x",
		"https://github.com/o/p?foo=bar",
		"https://github.com/o/p#frag",
		"https://github.com/o/p%2fq",
		"https://github.com/o/p\\q",
		"https://github.com/o/p|latest|evil",
		"https://github.com/o@evil/p",
		"https://github.com/o/p\nbar",
		"https://github.com/o/..",
		"https://github.com/o/...git",
		"https://github.com/o/..git",
		"https://github.com/../p",
		"https://github.com/-o/p",
		"https://github.com/o/.git",
	} {
		if got := githubFromRemote(u); got != "" {
			t.Errorf("githubFromRemote(%q) = %q, want refused", u, got)
		}
	}
	for _, tc := range []struct {
		url, want string
	}{
		{"https://github.com/o/p.git", "o/p"},
		{"git@github.com:my_org-1/my.repo_2.git", "my_org-1/my.repo_2"},
		{"ssh://git@github.com/nsgo-dev/.github.git", "nsgo-dev/.github"},
	} {
		if got := githubFromRemote(tc.url); got != tc.want {
			t.Errorf("githubFromRemote(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestUpdateBuildSettings(t *testing.T) {
	p, key := updatingProject(t, ", automatic: false")
	pub := key.Public().String()
	flags := strings.Join(p.updateLdflags([]string{"GOOS=windows", "GOARCH=amd64"}), " ")
	for _, want := range []string{"internal/backend.updateManifest=https://github.com/example/hello/releases/latest/download/nsgo-update.yaml'", "internal/backend.updateManifestKey=" + pub + "'"} {
		if !strings.Contains(flags, want) {
			t.Errorf("ldflags %s lack %s", flags, want)
		}
	}
	if strings.Contains(flags, "updateFeed") || strings.Contains(flags, "updateKey=") {
		t.Errorf("ldflags %s name an appcast", flags)
	}
	if strings.Contains(flags, "updateAutomatic") || strings.Contains(flags, "updateMirrors") {
		t.Errorf("automatic: false and no mirrors set %s", flags)
	}
	// The release manifest is read with the key, the build's target and the mirrors.
	mirrored, mirroredKey := updatingProject(t, ", mirrors: ['https://m1.example/', 'https://m2.example/p/']")
	for _, want := range []string{
		"internal/backend.updateManifest=https://github.com/example/hello/releases/latest/download/nsgo-update.yaml'",
		"internal/backend.updateManifestKey=" + mirroredKey.Public().String() + "'",
		"internal/backend.updateTarget=linux_arm64'",
		"internal/backend.updateMirrors=https://m1.example/ https://m2.example/p/'",
	} {
		if flags := strings.Join(mirrored.updateLdflags([]string{"GOOS=linux", "GOARCH=arm64"}), " "); !strings.Contains(flags, want) {
			t.Errorf("ldflags %s lack %s", flags, want)
		}
	}
	if flags := strings.Join(p.updateLdflags([]string{"GOOS=ios", "GOARCH=arm64"}), " "); strings.Contains(flags, "updateManifest") {
		t.Errorf("iOS's flags %s name a release manifest", flags)
	}
	// Development builds never update.
	p.devClient = true
	if p.updateLdflags(nil) != nil || p.legacyAppcasts() || p.sparkleKeyPlist() != "" {
		t.Error("a development build updates")
	}
}

func TestWriteAppcast(t *testing.T) {
	t.Setenv("NSGO_UPDATES_KEY", "")
	p, key := updatingProject(t, "")
	if err := p.cleanReleaseDir(); err != nil {
		t.Fatal(err)
	}
	setup := filepath.Join(t.TempDir(), "hello-1.2.0-windows-x64-setup.exe")
	writeFiles(t, filepath.Dir(setup), map[string]string{filepath.Base(setup): "installer"})
	// Without the secret key, Windows gets no appcast it would refuse.
	if err := p.releaseInstaller("windows_x64", setup); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.releaseDir(), "appcast-windows_x64.xml")); err == nil {
		t.Fatal("an appcast of an unsigned installer")
	}
	t.Setenv("NSGO_UPDATES_KEY", key.String())
	if err := p.writeAppcast("windows_x64", filepath.Join(p.releaseDir(), filepath.Base(setup))); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(p.releaseDir(), "appcast-windows_x64.xml"))
	if err != nil {
		t.Fatal(err)
	}
	// The backends' reader takes it.
	item, err := parseAppcast(data)
	want := legacyItem{Version: "1.2.0", Build: "12", Link: "https://github.com/example/hello/releases/tag/v1.2.0", Download: "https://github.com/example/hello/releases/download/v1.2.0/hello-1.2.0-windows-x64-setup.exe", Size: int64(len("installer")), SHA256: "9c0d294c05fc1d88d698034609bb81c0c69196327594e4c69d2915c80fd9850c"}
	if err != nil || item.Version != want.Version || item.Build != want.Build || item.Link != want.Link || item.Download != want.Download || item.Size != want.Size || item.SHA256 != want.SHA256 || item.Signature == "" {
		t.Fatalf("ParseAppcast = %+v, %v; want %+v", item, err, want)
	}
	var feed struct {
		Enclosure struct {
			URL       string `xml:"url,attr"`
			Length    int    `xml:"length,attr"`
			OS        string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle os,attr"`
			Signature string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle edSignature,attr"`
			Arguments string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle installerArguments,attr"`
			SHA256    string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle sha256,attr"`
		} `xml:"channel>item>enclosure"`
	}
	if err := xml.Unmarshal(data, &feed); err != nil {
		t.Fatal(err)
	}
	e := feed.Enclosure
	if e.URL != "https://github.com/example/hello/releases/download/v1.2.0/hello-1.2.0-windows-x64-setup.exe" || e.Length != len("installer") ||
		e.OS != "windows" || e.Arguments != "/S /RELAUNCH" || e.SHA256 != "9c0d294c05fc1d88d698034609bb81c0c69196327594e4c69d2915c80fd9850c" {
		t.Errorf("enclosure %+v", e)
	}
	sig, err := base64.StdEncoding.DecodeString(e.Signature)
	if err != nil || !ed25519.Verify(key.Public().Ed25519(), []byte("installer"), sig) {
		t.Errorf("the signature %q does not verify the installer", e.Signature)
	}
	if !slices.Contains(p.released, filepath.Join(p.releaseDir(), "appcast-windows_x64.xml")) {
		t.Errorf("released %v", p.released)
	}
	// Another key's secret is refused.
	other, _ := updatekey.Generate(updatekey.Ed25519)
	t.Setenv("NSGO_UPDATES_KEY", other.String())
	if err := p.writeAppcast("windows_x64", filepath.Join(p.releaseDir(), filepath.Base(setup))); err == nil {
		t.Error("another key signed the installer")
	}
}

func TestWriteAppcastReleaseNotes(t *testing.T) {
	p, key := updatingProject(t, "")
	t.Setenv("NSGO_UPDATES_KEY", key.String())
	if err := p.cleanReleaseDir(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"hello-1.2.0-windows-x64-setup.exe": "installer",
		"notes.md": "Faster `sync`, and:\n\n- A dark theme\n- No more ]]> in feeds\n\n<script>alert(1)</script>\n"})
	p.updatesNotes = []string{filepath.Join(dir, "notes.md")}
	if err := p.readReleaseNotes(); err != nil {
		t.Fatal(err)
	}
	if err := p.releaseInstaller("windows_x64", filepath.Join(dir, "hello-1.2.0-windows-x64-setup.exe")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(p.releaseDir(), "appcast-windows_x64.xml"))
	if err != nil {
		t.Fatal(err)
	}
	// Earlier versions read the description as HTML, which leaves the notes' raw HTML out.
	var feed struct {
		Description string `xml:"channel>item>description"`
	}
	if err := xml.Unmarshal(data, &feed); err != nil {
		t.Fatal(err)
	}
	want := "<p>Faster <code>sync</code>, and:</p>\n<ul>\n<li>A dark theme</li>\n<li>No more ]]&gt; in feeds</li>\n</ul>\n<!-- raw HTML omitted -->"
	if feed.Description != want {
		t.Errorf("description %q, want %q", feed.Description, want)
	}
	item, err := parseAppcast(data)
	if err != nil || item.Notes != "Faster sync, and:\n• A dark theme\n• No more ]]> in feeds" {
		t.Errorf("ParseAppcast's notes %q, %v", item.Notes, err)
	}
	p.updatesNotes = []string{filepath.Join(dir, "missing.md")}
	if err := p.readReleaseNotes(); err == nil {
		t.Error("missing release notes read")
	}
}

func TestUpdateAutomaticDownloadsDefault(t *testing.T) {
	for _, automatic := range []string{"false", "true"} {
		p, _ := updatingProject(t, ", automatic_downloads: "+automatic)
		flags := strings.Join(p.updateLdflags([]string{"GOOS=linux", "GOARCH=amd64"}), " ")
		if got := strings.Contains(flags, "updateAutomaticDownloads=1"); got != (automatic == "true") {
			t.Errorf("automatic_downloads=%s: Linux flags %s", automatic, flags)
		}
	}
}

func TestWriteLinuxAppcastListsAllPackages(t *testing.T) {
	p, key := updatingProject(t, "")
	t.Setenv("NSGO_UPDATES_KEY", key.String())
	if err := p.cleanReleaseDir(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string]string{
		"hello-1.2.0-linux-x64.deb":            "deb-bytes",
		"hello-1.2.0-linux-x64.pkg.tar.gz":     "arch-bytes",
		"hello-1.2.0-linux-x64.AppImage":       "appimage-bytes",
		"hello-1.2.0-linux-x64.AppImage.zsync": "delta-control",
	}
	writeFiles(t, dir, files)
	if err := p.releaseInstaller("linux_x64",
		filepath.Join(dir, "hello-1.2.0-linux-x64.deb"),
		filepath.Join(dir, "hello-1.2.0-linux-x64.pkg.tar.gz"),
		filepath.Join(dir, "hello-1.2.0-linux-x64.AppImage"),
		filepath.Join(dir, "hello-1.2.0-linux-x64.AppImage.zsync"),
	); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(p.releaseDir(), "appcast-linux_x64.xml"))
	if err != nil {
		t.Fatal(err)
	}
	items, err := parseAppcastItems(data, driver.UpdateRequest{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("Linux appcast has %d items, want 3", len(items))
	}
	control := filepath.Join(p.releaseDir(), "hello-1.2.0-linux-x64.AppImage.zsync")
	if data, err := os.ReadFile(control); err != nil || string(data) != "delta-control" {
		t.Fatalf("released AppImage control = %q, %v", data, err)
	}
	if data, err := os.ReadFile(control + ".sha256"); err != nil || !strings.HasSuffix(string(data), "  hello-1.2.0-linux-x64.AppImage.zsync\n") {
		t.Fatalf("released control checksum = %q, %v", data, err)
	}
	// First item stays .deb for backwards compatibility with older Linux builds.
	first, err := parseAppcast(data)
	if err != nil || first != items[0] || !strings.HasSuffix(first.Download, ".deb") {
		t.Fatalf("ParseAppcast = %+v, %v; want .deb first", first, err)
	}
	pub := key.Public().Ed25519()
	wantOrder := []struct{ name, body string }{
		{"hello-1.2.0-linux-x64.deb", "deb-bytes"},
		{"hello-1.2.0-linux-x64.pkg.tar.gz", "arch-bytes"},
		{"hello-1.2.0-linux-x64.AppImage", "appimage-bytes"},
	}
	for i, w := range wantOrder {
		if !strings.HasSuffix(items[i].Download, "/"+w.name) || items[i].Size != int64(len(w.body)) {
			t.Errorf("item[%d] = %+v, want %s", i, items[i], w.name)
		}
		sig, err := base64.StdEncoding.DecodeString(items[i].Signature)
		if err != nil || !ed25519.Verify(pub, []byte(w.body), sig) {
			t.Errorf("item[%d] signature invalid for %s", i, w.name)
		}
	}
}

// keygen prints a key pair, Ed25519 or hybrid, and writes nothing.
func TestKeygenPrintsAKeyPair(t *testing.T) {
	for _, hybrid := range []bool{false, true} {
		dir := t.TempDir()
		t.Chdir(dir)
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdout
		os.Stdout = w
		err = keygen(hybrid)
		w.Close()
		os.Stdout = old
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(r)
		var public, secret string
		if _, err := fmt.Sscanf(string(out), "public: %s\nsecret: %s\n", &public, &secret); err != nil {
			t.Fatalf("keygen printed %q: %v", out, err)
		}
		pub, err := updatekey.ParsePublic(public)
		if err != nil {
			t.Fatal(err)
		}
		key, err := updatekey.ParseSecret(secret)
		if err != nil || !key.Public().Equal(pub) {
			t.Fatalf("the secret key %q is not the public one's: %v", secret, err)
		}
		if want := map[bool]updatekey.Algorithm{false: updatekey.Ed25519, true: updatekey.MLDSA65Ed25519}[hybrid]; pub.Algorithm() != want {
			t.Errorf("-hybrid=%v printed a %s key", hybrid, pub.Algorithm())
		}
		if files, _ := os.ReadDir(dir); len(files) != 0 {
			t.Errorf("keygen wrote %v", files)
		}
	}
}

// Same-version builds share a release directory. An installer replacement
// must not leave a feed (or its checksum) for the previous bytes.
func TestRebuildUpdateFeeds(t *testing.T) {
	for _, tc := range []struct{ target, suffix, channel string }{
		{"macos_arm64", ".dmg", ""},
		{"macos_universal", ".dmg", channelNone},
		{"windows_x64", "-setup.exe", ""},
		{"linux_x64", ".deb", channelNone},
		{"android_arm64", ".apk", channelNone},
	} {
		t.Run(tc.target, func(t *testing.T) {
			p, key := updatingProject(t, ", feed: https://example.com/hello/")
			build := func(body string) {
				t.Helper()
				if err := p.cleanReleaseDir(); err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				name := p.releaseName(tc.target, tc.suffix)
				writeFiles(t, dir, map[string]string{name: body})
				path := filepath.Join(dir, name)
				if tc.suffix == ".apk" {
					if err := p.releaseAPK(tc.target, path); err != nil {
						t.Fatal(err)
					}
					if _, err := os.Stat(path); err != nil {
						t.Fatal("lost the original APK for -run")
					}
				} else if err := p.releaseInstaller(tc.target, path); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("NSGO_UPDATES_KEY", key.String())
			build("first")
			names := []string{p.releaseAppcastName(tc.target)}
			if tc.target == "windows_x64" {
				p.releaseChannel = "beta.1"
				beta := p.releaseAppcastName(tc.target)
				writeFiles(t, p.releaseDir(), map[string]string{beta: "old", beta + ".sha256": "checksum"})
				names = append(names, beta)
			}
			keep := map[string]string{"appcast-windows_arm64.xml": "other", "appcast-windows_arm64.xml.sha256": "checksum"}
			writeFiles(t, p.releaseDir(), keep)
			t.Setenv("NSGO_UPDATES_KEY", "")
			p.Updates.Channel = tc.channel
			build("second")
			for _, name := range names {
				for _, suffix := range []string{"", ".sha256"} {
					if _, err := os.Stat(filepath.Join(p.releaseDir(), name+suffix)); !os.IsNotExist(err) {
						t.Errorf("stale %s%s: %v", name, suffix, err)
					}
				}
			}
			for name, want := range keep {
				if data, err := os.ReadFile(filepath.Join(p.releaseDir(), name)); err != nil || string(data) != want {
					t.Errorf("%s: %q, %v", name, data, err)
				}
			}
			p.Updates.Channel = channelDirect
			t.Setenv("NSGO_UPDATES_KEY", key.String())
			build("retry")
			data, err := os.ReadFile(filepath.Join(p.releaseDir(), p.releaseAppcastName(tc.target)))
			if err != nil {
				t.Fatal(err)
			}
			items, err := parseAppcastItems(data, driver.UpdateRequest{Channel: p.releaseChannel}, time.Now())
			if err != nil || len(items) != 1 {
				t.Fatalf("retry: %v, %v", items, err)
			}
			sig, err := base64.StdEncoding.DecodeString(items[0].Signature)
			if err != nil || !ed25519.Verify(p.updatesPublic, []byte("retry"), sig) {
				t.Error("retry did not sign the replacement")
			}
		})
	}
}

func TestRebuildUpdateFailure(t *testing.T) {
	p, _ := updatingProject(t, "")
	feed := appcastName("linux_arm64")
	writeFiles(t, p.releaseDir(), map[string]string{feed: "old", feed + ".sha256": "checksum"})
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if err := p.releaseInstaller("linux_arm64", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.releaseInstaller("linux_arm64", missing); err == nil {
		t.Fatal("missing input accepted")
	}
	if _, err := os.Stat(filepath.Join(p.releaseDir(), feed)); err != nil {
		t.Fatal("lost the old feed before any replacement")
	}
	writeFiles(t, dir, map[string]string{"app.deb": "new"})
	if err := p.releaseInstaller("linux_arm64", filepath.Join(dir, "app.deb"), missing); err == nil {
		t.Fatal("missing second input accepted")
	}
	if _, err := os.Stat(filepath.Join(p.releaseDir(), feed)); !os.IsNotExist(err) {
		t.Errorf("stale feed after partial rebuild: %v", err)
	}
}

// The legacy appcasts are on by default and read as v0.6 reads them; updates.legacy_appcasts: false writes none, removes an earlier build's, and preflight checks the release manifest alone.
func TestLegacyAppcasts(t *testing.T) {
	p := stagedUpdate(t, "macos_universal", "", "hello-1.2.0-macos-universal.dmg")
	data, err := os.ReadFile(filepath.Join(p.releaseDir(), "appcast-macos_universal.xml"))
	if err != nil {
		t.Fatalf("no appcast by default: %v", err)
	}
	if item, err := parseAppcast(data); err != nil || item.Version != "1.2.0" || item.Download != "https://example.com/downloads/hello-1.2.0-macos-universal.dmg" || item.Signature == "" {
		t.Errorf("v0.6 reads the appcast as %+v, %v", item, err)
	}
	// v0.6's Sparkle installs only a bundle that keeps its EdDSA key.
	if got, want := p.sparkleKeyPlist(), "<key>SUPublicEDKey</key><string>"+base64.StdEncoding.EncodeToString(p.updatesPublic)+"</string>"; len(p.updatesPublic) != ed25519.PublicKeySize || !strings.Contains(got, want) {
		t.Errorf("Info.plist gets %q, want %q", got, want)
	}

	p, key := updatingProject(t, ", feed: https://example.com/downloads/, legacy_appcasts: false")
	if p.legacyAppcasts() || !p.updates() {
		t.Fatal("legacy_appcasts: false still writes appcasts")
	}
	if got := p.sparkleKeyPlist(); got != "" {
		t.Errorf("legacy_appcasts: false still keeps Sparkle's key: %q", got)
	}
	t.Setenv("NSGO_UPDATES_KEY", key.String())
	writeFiles(t, p.releaseDir(), map[string]string{"appcast-macos_universal.xml": "<rss/>", "appcast-macos_universal.xml.sha256": "stale"})
	dmg := stagePackages(t, map[string]string{"hello-1.2.0-macos-universal.dmg": "installer"})
	releaseUpdate(t, p, "macos_universal", dmg...)
	t.Setenv("NSGO_UPDATES_KEY", "")
	for _, name := range []string{"appcast-macos_universal.xml", "appcast-macos_universal.xml.sha256"} {
		if _, err := os.Stat(filepath.Join(p.releaseDir(), name)); !os.IsNotExist(err) {
			t.Errorf("%s left in the release: %v", name, err)
		}
	}
	if f := readReleaseManifest(t, p); len(f.Targets["macos_universal"]) != 1 {
		t.Errorf("the manifest lists %+v", f.Targets)
	}
	var out bytes.Buffer
	if err := preflightUpdates([]string{"-target", "macos_universal", p.Dir}, &out); err != nil {
		t.Errorf("preflight without legacy appcasts: %v, %s", err, out.String())
	}

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.yaml": "name: app\nid: dev.example.app\nupdates: {legacy_appcasts: false}\n"})
	if _, err := load(dir); err == nil || !strings.Contains(err.Error(), "key holds no public key") {
		t.Errorf("legacy_appcasts without a key: %v", err)
	}
}
