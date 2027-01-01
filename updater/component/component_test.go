package component

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
	"github.com/nsgo-dev/nsgo/internal/updatemanifest"
	"github.com/nsgo-dev/nsgo/updater/updatehttp"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

func TestStandaloneBinary(t *testing.T) {
	key, err := updatekey.Generate(updatekey.Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	const content = "helper"
	pkg := updatemanifest.Package{Kind: updatemanifest.Binary, URL: "cli", Size: int64(len(content)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}
	req := Request{App: "dev.example.helper", Version: "1.0", Target: "linux_x64", ManifestURL: "https://example.org/v1/helper.yaml"}
	m := updatemanifest.Manifest{App: req.App, Releases: []updatemanifest.Release{{Version: req.Version, Build: "1", Published: time.Now(), Targets: map[string][]updatemanifest.Package{req.Target: {pkg}}}}}
	sign := func() []byte {
		t.Helper()
		data, err := m.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		signed, err := updatemanifest.Sign(data, nil, key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	data := sign()
	bin, err := req.Verify(data, key.Public())
	if err != nil {
		t.Fatal(err)
	}
	if bin.Size() != pkg.Size || bin.SHA256() != pkg.SHA256 {
		t.Fatal("wrong package")
	}
	for _, change := range []func(*Request){
		func(q *Request) { q.App = "dev.example.other" },
		func(q *Request) { q.Target = "windows_x64" },
		func(q *Request) { q.Version = "0.9" },
		func(q *Request) { q.ManifestURL = "http://example.org/helper.yaml" },
	} {
		q := req
		change(&q)
		if _, err := q.Verify(data, key.Public()); err == nil {
			t.Errorf("accepted %+v", q)
		}
	}
	if _, err := req.Verify(data); err == nil {
		t.Fatal("accepted an untrusted key")
	}
	if _, err := req.Verify(bytes.Replace(data, []byte(pkg.SHA256), []byte(fmt.Sprintf("%x", sha256.Sum256(nil))), 1), key.Public()); err == nil {
		t.Fatal("accepted modified metadata")
	}
	m.Releases[0].Targets[req.Target] = []updatemanifest.Package{pkg, pkg}
	if _, err := req.Verify(sign(), key.Public()); err == nil {
		t.Fatal("accepted an ambiguous release")
	}
	pkg.Kind = updatemanifest.AppImage
	m.Releases[0].Targets[req.Target] = []updatemanifest.Package{pkg}
	if _, err := req.Verify(sign(), key.Public()); err == nil {
		t.Fatal("selected an application installer")
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cli" {
			t.Errorf("unexpected URL %v", r.URL)
		}
		io.WriteString(w, content)
	}))
	defer server.Close()
	req.ManifestURL = server.URL + "/v1/helper.yaml"
	bin, err = req.Verify(data, key.Public())
	if err != nil {
		t.Fatal(err)
	}
	old, verify := driver.UpdateHTTP(), updatedownload.VerifyPackage
	t.Cleanup(func() {
		driver.SetUpdateHTTP(old)
		updatedownload.VerifyPackage = verify
	})
	updatehttp.Use(server.Client())
	updatedownload.VerifyPackage = func(*os.File, driver.Update) error {
		t.Error("called the app installer verifier")
		return nil
	}
	privateDir := func() string {
		t.Helper()
		dir := t.TempDir()
		if runtime.GOOS != "windows" {
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	path, err := bin.Download(t.Context(), privateDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != content {
		t.Fatalf("staged %q: %v", got, err)
	}
	if _, ok := updatedownload.LookupVerified(path); ok {
		t.Fatal("registered component as a staged installer")
	}
	pkg.Kind = updatemanifest.Binary
	pkg.SHA256 = fmt.Sprintf("%x", sha256.Sum256(nil))
	m.Releases[0].Targets[req.Target] = []updatemanifest.Package{pkg}
	bad, err := req.Verify(sign(), key.Public())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Download(t.Context(), privateDir()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("bad download err = %v, want SHA-256 mismatch", err)
	}
}

func TestInstallerOfAnotherApp(t *testing.T) {
	key, err := updatekey.Generate(updatekey.Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	const content = "studio"
	pkg := func(kind updatemanifest.Kind, name string) updatemanifest.Package {
		return updatemanifest.Package{Kind: kind, URL: name, Size: int64(len(content)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}
	}
	release := func(version, build, channel string, packages ...updatemanifest.Package) updatemanifest.Release {
		return updatemanifest.Release{Version: version, Build: build, Channel: channel, Published: time.Now(), Targets: map[string][]updatemanifest.Package{"linux_x64": packages}}
	}
	m := updatemanifest.Manifest{App: "dev.example.studio", Releases: []updatemanifest.Release{
		release("1.9", "9", "", pkg(updatemanifest.Deb, "studio-9.deb"), pkg(updatemanifest.AppImage, "studio-9.AppImage")),
		release("1.10", "10", "", pkg(updatemanifest.AppImage, "studio-10.AppImage"), pkg(updatemanifest.Deb, "studio-10.deb"), pkg(updatemanifest.Binary, "studio-10")),
		release("2.0", "11", "beta", pkg(updatemanifest.Deb, "studio-11.deb")),
	}}
	data, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if data, err = updatemanifest.Sign(data, nil, key); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed/studio-10.deb" {
			t.Errorf("unexpected URL %v", r.URL)
		}
		io.WriteString(w, content)
	}))
	defer server.Close()
	app := App{ID: m.App, Target: "linux_x64", Kinds: []string{"deb", "appimage"}, ManifestURL: server.URL + "/feed/nsgo-update.yaml"}
	in, err := app.Newest(data, key.Public())
	if err != nil {
		t.Fatal(err)
	}
	if in.Version() != "1.10" || in.Build() != "10" || in.Kind() != "deb" || in.Size() != int64(len(content)) {
		t.Fatalf("selected %s (build %s) %s of %d bytes", in.Version(), in.Build(), in.Kind(), in.Size())
	}
	for name, change := range map[string]func(*App){
		"another app":        func(a *App) { a.ID = "dev.example.other" },
		"another system":     func(a *App) { a.Target = "macos_arm64" },
		"a phone":            func(a *App) { a.Target = "android_arm64" },
		"no kind":            func(a *App) { a.Kinds = nil },
		"a kind it lacks":    func(a *App) { a.Kinds = []string{"pacman"} },
		"a bare executable":  func(a *App) { a.Kinds = []string{"binary"} },
		"an unsafe location": func(a *App) { a.ManifestURL = "http://example.org/nsgo-update.yaml" },
	} {
		a := app
		change(&a)
		if _, err := a.Newest(data, key.Public()); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	none := app
	none.Target = "linux_arm64"
	if _, err := none.Newest(data, key.Public()); !errors.Is(err, ErrNoInstaller) {
		t.Errorf("a target without a release answers %v", err)
	}
	other, err := updatekey.Generate(updatekey.Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Newest(data, other.Public()); err == nil {
		t.Error("accepted another key")
	}

	old := driver.UpdateHTTP()
	t.Cleanup(func() { driver.SetUpdateHTTP(old) })
	updatehttp.Use(server.Client())
	dir := t.TempDir()
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var loaded, total int64
	path, err := in.Download(t.Context(), dir, func(l, of int64) { loaded, total = l, of })
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != content || !strings.HasSuffix(path, ".deb") {
		t.Fatalf("staged %q at %s: %v", got, path, err)
	}
	if loaded != in.Size() || total != in.Size() {
		t.Errorf("progress ended at %d of %d", loaded, total)
	}
	if _, ok := updatedownload.LookupVerified(path); ok {
		t.Error("registered the installer as an update of the running app")
	}
}
