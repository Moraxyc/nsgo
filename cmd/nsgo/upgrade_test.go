//go:build !nsgo_noupdates

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
	"github.com/nsgo-dev/nsgo/internal/platform/updatefeed"
	"github.com/nsgo-dev/nsgo/internal/platform/updates"
	"github.com/nsgo-dev/nsgo/updater/updatehttp"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

// upgradeTargets are the targets whose v0.6 installs update through a legacy appcast and whose later ones through the release manifest.
var upgradeTargets = []string{"linux_x64", "android_arm64", "windows_x64", "macos_universal"}

// TestUpgradeFromV060 checks the path every installed copy of an app built with v0.6 takes to the current release and on: v0.6.0's own updater code, compiled from that release (testdata/v060updater), reads the legacy appcasts this tool writes for 1.1.0 over HTTPS, verifies its package's EdDSA signature and SHA-256 and replaces its AppImage; then the current updater, configured as this tool configures 1.1.0's build, reads 1.2.0's signed release manifest, downloads and verifies its packages, replaces the AppImage in place and on macOS stages the app from the disk image. A v0.6 copy that missed 1.1.0 takes 1.2.0 through its appcasts too.
//
// It runs with NSGO_TEST_UPGRADE=1, as building v0.6.0's updater fetches that release's module.
func TestUpgradeFromV060(t *testing.T) {
	if os.Getenv("NSGO_TEST_UPGRADE") != "1" {
		t.Skip("set NSGO_TEST_UPGRADE=1 to build v0.6.0's updater and upgrade from it")
	}
	legacy := buildV060Updater(t)
	for _, c := range []struct {
		name    string
		alg     updatekey.Algorithm
		channel string
	}{
		// An app that kept its v0.6 updates.key, its users on the default stream.
		{"ed25519", updatekey.Ed25519, ""},
		// An app whose updates.key became a hybrid one, its users on a channel of their choice.
		{"hybrid-beta", updatekey.MLDSA65Ed25519, "beta"},
	} {
		t.Run(c.name, func(t *testing.T) { testUpgrade(t, legacy, c.alg, c.channel) })
	}
}

// buildV060Updater builds testdata/v060updater, NSGo v0.6.0's updater, and returns the executable.
func buildV060Updater(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Fatal("needs the go command")
	}
	exe := filepath.Join(t.TempDir(), "v060updater")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", exe, ".")
	cmd.Dir = filepath.Join("testdata", "v060updater")
	// The module is its own: no workspace, and v0.6.0 from the module proxy rather than this checkout.
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS="+goFlagsWith("-mod=readonly"), "CGO_ENABLED=0")
	if _, err := fullmatrix.Inputs(cmd.Dir, cmd.Env, "."); err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building v0.6.0's updater: %v\n%s", err, out)
	}
	return exe
}

// v060Answer is what v0.6.0's updater printed.
type v060Answer struct {
	Version, Notes, Download, SHA256, Path string
	Size                                   int64
	Err                                    string
}

// upgradeSuffix ends the name of the package an install of target updates with in this test: an AppImage on Linux, which replaces itself, and the only package elsewhere.
func upgradeSuffix(target string) string {
	return map[string]string{"linux": ".AppImage", "android": ".apk", "windows": "-setup.exe", "macos": ".dmg"}[strings.Split(target, "_")[0]]
}

// upgradePackage is the name of the package an install of target updates with, of p's release.
func upgradePackage(p *project, target string) string {
	for _, name := range p.appcastInstallers(target) {
		if strings.HasSuffix(name, upgradeSuffix(target)) {
			return name
		}
	}
	return ""
}

// v060Check runs v0.6.0's updater as a copy of target on build 100 would, on the release channel channel, reading the appcast at feed with the public key key, and replacing the AppImage at replace, if any.
func v060Check(t *testing.T, exe, roots, feed, key, target, channel, replace string) v060Answer {
	t.Helper()
	args := []string{"-feed", feed + appcastName(target), "-key", key, "-version", "1.0.0", "-build", "100", "-channel", channel,
		"-suffix", upgradeSuffix(target), "-roots", roots, "-dir", filepath.Join(t.TempDir(), "downloads")}
	if strings.HasPrefix(target, "windows_") {
		// WinSparkle reads no sparkle:channel but the channel's own appcast.
		args = append(args, "-winsparkle")
	}
	if replace != "" {
		args = append(args, "-replace", replace)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	var a v060Answer
	if err := json.Unmarshal(stdout.Bytes(), &a); err != nil {
		t.Fatalf("v0.6.0's updater for %s: %v, %v\n%s%s", target, runErr, err, stdout.Bytes(), stderr.Bytes())
	}
	return a
}

func testUpgrade(t *testing.T, legacy string, alg updatekey.Algorithm, channel string) {
	secret, err := updatekey.Generate(alg)
	if err != nil {
		t.Fatal(err)
	}
	// v0.6 knew only Ed25519 keys: its builds hold the Ed25519 key, or the Ed25519 half of the hybrid key the app moved to.
	oldKey := base64.StdEncoding.EncodeToString(secret.Public().Ed25519())

	dir := t.TempDir()
	mux := http.NewServeMux()
	mux.Handle("/download/", http.StripPrefix("/download/", http.FileServer(http.Dir(filepath.Join(dir, "build", "releases")))))
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	feed := server.URL + "/download/"
	roots := filepath.Join(t.TempDir(), "roots.pem")
	if err := os.WriteFile(roots, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o644); err != nil {
		t.Fatal(err)
	}
	updatehttp.Use(server.Client())
	t.Cleanup(func() { updatehttp.Use(nil) })
	t.Setenv("NSGO_UPDATES_KEY", secret.String())

	release := func(version, build string) (*project, map[string][]byte) {
		t.Helper()
		writeFiles(t, dir, map[string]string{"nsgo.yaml": "name: Hello\nid: dev.example.hello\nversion: " + version + "\nbuild_number: " + build +
			"\nbuild: {output: build}\nupdates: {key: '" + secret.Public().String() + "', feed: '" + feed + "'}\n"})
		p, err := load(dir)
		if err != nil {
			t.Fatal(err)
		}
		p.releaseChannel = channel
		if got, want := p.sparkleKeyPlist(), "<key>SUPublicEDKey</key><string>"+oldKey+"</string>"; !strings.Contains(got, want) {
			// Sparkle installs only a bundle that keeps the running one's EdDSA key.
			t.Fatalf("%s's Info.plist gets %q, want %q", version, got, want)
		}
		packages := map[string][]byte{}
		for _, target := range upgradeTargets {
			stage := t.TempDir()
			var paths []string
			for _, name := range p.appcastInstallers(target) {
				path := filepath.Join(stage, name)
				if strings.HasSuffix(name, ".dmg") && runtime.GOOS == "darwin" {
					macDiskImage(t, p, path)
				} else if err := os.WriteFile(path, []byte(name+" holds Hello "+version), 0o644); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				packages[name] = data
				paths = append(paths, path)
			}
			if err := p.releaseInstaller(target, paths...); err != nil {
				t.Fatal(err)
			}
		}
		if err := p.writeUpdateManifest(upgradeTargets); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		args := []string{"-target", strings.Join(upgradeTargets, ","), "-release-channel", channel, p.Dir}
		if err := preflightUpdates(args, &out); err != nil {
			t.Fatalf("preflight of %s: %v\n%s", version, err, out.String())
		}
		return p, packages
	}

	// 1.0.0, built by v0.6.0, takes 1.1.0 through the legacy appcasts.
	p, packages := release("1.1.0", "110")
	appImage := filepath.Join(t.TempDir(), "Hello.AppImage")
	if err := os.WriteFile(appImage, []byte("Hello 1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	// v0.6.0's LinuxPackageFormat reads a Windows path's drive letter as a URL scheme, so on a Windows host it finds no AppImage to replace; real Linux paths have none.
	v060Replaces := runtime.GOOS != "windows"
	for _, target := range upgradeTargets {
		replace := ""
		if strings.HasPrefix(target, "linux_") && v060Replaces {
			replace = appImage
		}
		a := v060Check(t, legacy, roots, feed, oldKey, target, channel, replace)
		name := upgradePackage(p, target)
		if a.Err != "" || a.Version != "1.1.0" || a.Download != p.downloadURL(name) {
			t.Fatalf("v0.6.0 on %s found %+v, want %s", target, a, p.downloadURL(name))
		}
		if got, err := os.ReadFile(a.Path); err != nil || !bytes.Equal(got, packages[name]) {
			t.Errorf("v0.6.0 on %s downloaded %d bytes of %s, %v", target, len(got), name, err)
		}
	}
	if got, _ := os.ReadFile(appImage); v060Replaces && !bytes.Equal(got, packages[p.releaseName("linux_x64", ".AppImage")]) {
		t.Fatalf("v0.6.0 left the AppImage holding %q", got)
	}
	// v0.6.0 installs nothing another key signed.
	other, err := updatekey.Generate(updatekey.Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	if a := v060Check(t, legacy, roots, feed, base64.StdEncoding.EncodeToString(other.Public().Ed25519()), "linux_x64", channel, ""); a.Err == "" || a.Path != "" {
		t.Errorf("v0.6.0 took a package another key signed: %+v", a)
	}
	var mac *macInstall
	if runtime.GOOS == "darwin" {
		// Sparkle copies the app out of the disk image it verified; the test copies the same app.
		mac = installMac(t, filepath.Join(p.releaseDir(), dmgName(p, "universal")))
	}

	// 1.1.0, built by this tool, takes 1.2.0 through the signed release manifest.
	current := p
	p, packages = release("1.2.0", "120")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, target := range upgradeTargets {
		c := builtConfig(t, current, target)
		var match updatefeed.Match
		switch strings.Split(target, "_")[0] {
		case "linux":
			c = c.Decide(driver.UpdateOrigin{Kind: driver.UpdateOriginAppImage, Writable: true, Path: appImage}, core.DefaultUpdaterPolicy)
			match = updatefeed.Linux(c)
		case "android":
			match = updatefeed.Android
		case "windows":
			c = c.Decide(driver.UpdateOrigin{Kind: driver.UpdateOriginPackage, Manager: driver.SetupManager, Package: "dev.example.hello", Direct: true, Writable: true}, core.DefaultUpdaterPolicy)
			match = updatefeed.Windows(c)
		case "macos":
			c = c.Decide(driver.UpdateOrigin{Kind: driver.UpdateOriginBundle, Writable: true}, core.DefaultUpdaterPolicy)
			match = updatefeed.Mac(c)
		}
		u := updatefeed.Find(ctx, c, driver.UpdateRequest{Channel: channel}, match)
		name := upgradePackage(p, target)
		if u.Err != "" || u.Version != "1.2.0" || u.Download != feed+name {
			t.Fatalf("1.1.0 on %s found %+v, want %s", target, u, feed+name)
		}
		path, err := updatedownload.Download(ctx, u, filepath.Join(t.TempDir(), "downloads"), nil)
		if err != nil {
			t.Fatalf("1.1.0 on %s downloading %s: %v", target, name, err)
		}
		t.Cleanup(func() { updatedownload.ForgetVerified(path) })
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, packages[name]) {
			t.Errorf("1.1.0 on %s downloaded %d bytes of %s, %v", target, len(got), name, err)
		}
		switch {
		case strings.HasPrefix(target, "linux_"):
			if err := updates.ReplaceAppImage(path, appImage, u.SHA256); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(appImage)
			if got, _ := os.ReadFile(appImage); err != nil || !bytes.Equal(got, packages[name]) || runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
				t.Errorf("1.1.0 left the AppImage holding %q, %v", got, err)
			}
		case strings.HasPrefix(target, "macos_") && mac != nil:
			mac.stage(t, ctx, path, current.BundleVersion(), p.BundleVersion())
		}
	}

	// A v0.6 copy that never took 1.1.0 takes 1.2.0 the same way.
	for _, target := range upgradeTargets {
		if a := v060Check(t, legacy, roots, feed, oldKey, target, channel, ""); a.Err != "" || a.Version != "1.2.0" {
			t.Errorf("v0.6.0 on %s found %+v after 1.2.0", target, a)
		}
	}
}

// builtConfig is how the updater of p's build for target is configured: what the tool stamps into it (updateLdflags), as the backend reads it, with p's version.
func builtConfig(t *testing.T, p *project, target string) updates.Config {
	t.Helper()
	p.updateTarget = target
	defer func() { p.updateTarget = "" }()
	c := updates.Config{App: "Hello", ID: "dev.example.hello", Version: p.Version, Build: p.BundleVersion()}
	for _, flag := range p.updateLdflags(nil) {
		name, value, _ := strings.Cut(strings.Trim(strings.TrimPrefix(flag, "-X "), `'"`), "=")
		switch name[strings.LastIndex(name, ".")+1:] {
		case "updateChannel":
			c.Channel = value
		case "updateManifest":
			c.Manifest = value
		case "updateManifestKey":
			c.ManifestKey = value
		case "updateTarget":
			c.Target = value
		case "updateMirrors":
			c.Mirrors = strings.Fields(value)
		}
	}
	if c.Channel != "direct" || c.Manifest == "" || c.ManifestKey == "" || c.Target != target {
		t.Fatalf("%s's build is stamped %q, read as %+v", target, p.updateLdflags(nil), c)
	}
	return c
}
