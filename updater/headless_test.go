//go:build !nsgo_steam

package updater_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

// headless is an app on os that presents updates itself: its buttons find one, download what was found, install it now or as the app quits, and it keeps what they heard.
type headless struct {
	*nsgotest.App
	found    updater.Update
	finds    int
	errs     []error
	status   updater.State
	quitting func(*core.QuitRequest)
}

func startHeadless(t *testing.T, os core.OS, found core.UpdateCheck, opts ...nsgotest.Option) *headless {
	t.Helper()
	h := &headless{}
	h.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() { h.status = updater.Status(cx) })
		cx.OnQuitRequest(func(q *core.QuitRequest) {
			if h.quitting != nil {
				h.quitting(q)
			}
		})
		heard := func(err error) { h.errs = append(h.errs, err) }
		button := func(label string, press func()) core.Node {
			return base.Button{OnPress: func(core.PressEvent) { press() }, Children: []core.Node{core.Text{Content: label}}}
		}
		return core.View{Children: []core.Node{
			button("find", func() { updater.Find(cx, false, func(u updater.Update) { h.found = u; h.finds++ }) }),
			button("download", func() { updater.Download(cx, h.found, heard) }),
			button("install", func() { updater.Install(cx, heard) }),
			button("on quit", func() { updater.InstallOnQuit(cx) }),
			button("check", func() { updater.Check(cx) }),
			button("quietly", func() { updater.CheckInBackground(cx) }),
			button("auto on", func() { updater.SetAutomaticDownloads(cx, true) }),
			button("auto off", func() { updater.SetAutomaticDownloads(cx, false) }),
		}}
	}, append([]nsgotest.Option{nsgotest.Environment(core.Environment{OS: os})}, opts...)...)
	h.Update = func(bool) core.UpdateCheck { return found }
	return h
}

// withReleases is c listing the releases since 1.0 a release manifest gives, newest first.
func withReleases(c core.UpdateCheck) core.UpdateCheck {
	published := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	c.Releases = []core.UpdateRelease{
		{Version: "1.1", Build: "11", Published: published, Page: c.URL, Notes: []core.UpdateNotes{{Text: "- Faster"}}},
		{Version: "1.0.1", Build: "10.1", Channel: "beta", Published: published.AddDate(0, 0, -7), Page: "https://example.com/hello/1.0.1", Notes: []core.UpdateNotes{{Text: "- Fixed"}}},
	}
	return c
}

func TestFindAnswersWithoutShowingAnything(t *testing.T) {
	h := startHeadless(t, core.OSLinux, withReleases(signedNewer))
	h.Press("text:find")
	u := h.found
	if h.finds != 1 || !u.Found() || u.Err != nil || len(h.Alerts()) != 0 {
		t.Fatalf("found %+v after %d finds, alerts %+v", u, h.finds, h.Alerts())
	}
	if u.App != "Hello" || u.Current != "1.0" || u.Version != "1.1" || u.Build != "11" || u.Page != signedNewer.URL || u.Notes.Markdown != "- Faster" || u.Size != signedNewer.Size {
		t.Errorf("found %+v", u)
	}
	if len(u.Releases) != 2 || u.Releases[0] != u.Release || u.Releases[1].Version != "1.0.1" || u.Releases[1].Channel != "beta" || u.Releases[1].Notes.Markdown != "- Fixed" {
		t.Errorf("releases since 1.0 %+v", u.Releases)
	}
	if h.status.Available != u.Release || len(h.status.Releases) != 2 || h.status.LastCheck.IsZero() {
		t.Errorf("status %+v after finding 1.1", h.status)
	}
	if !slices.Equal(h.UpdateChecks, []bool{false}) {
		t.Errorf("checks %v, want one the user asked for", h.UpdateChecks)
	}
	// A feed that lists no releases, as an appcast or the App Store, still lists the one found.
	h.Update = func(bool) core.UpdateCheck { return newer }
	h.Press("text:find")
	if r := h.found.Releases; len(r) != 1 || r[0].Version != "1.1" || r[0].Page != newer.URL || h.found.Size != 0 {
		t.Errorf("found %+v", h.found)
	}
	// Up to date, and managed elsewhere, are no update and no error.
	h.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{App: "Hello", Current: "1.1"} }
	h.Press("text:find")
	if h.found.Found() || h.found.Err != nil || h.found.Releases != nil {
		t.Errorf("up to date found %+v", h.found)
	}
	h.Update = func(bool) core.UpdateCheck {
		return core.UpdateCheck{App: "Hello", Managed: updater.ManagedStore, Store: "dpkg"}
	}
	h.Press("text:find")
	if h.found.Found() || h.found.Managed != updater.ManagedStore || h.found.Store != "dpkg" {
		t.Errorf("a store install found %+v", h.found)
	}
	if len(h.Alerts()) != 0 {
		t.Errorf("Find showed %+v", h.Alerts())
	}
}

func TestDownloadThenInstallOnLinux(t *testing.T) {
	in := fakeDownload(t)
	in.release = make(chan struct{})
	in.onDownload = func(progress func(driver.UpdateDownloadProgress)) {
		progress(driver.UpdateDownloadProgress{Loaded: 1, Total: 3})
	}
	h := startHeadless(t, core.OSLinux, signedNewer)
	h.Press("text:find")
	h.Press("text:download")
	h.WaitUntil(5*time.Second, func() bool { return h.status.Loaded == 1 })
	if h.status.Phase != updater.PhaseDownloading || h.status.Total != 3 {
		t.Errorf("downloading status %+v", h.status)
	}
	close(in.release)
	h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 1 })
	if h.errs[0] != nil || h.status.Phase != updater.PhaseReady || len(h.Installs) != 0 || h.Restarts != 0 {
		t.Fatalf("download heard %v, status %+v, installs %+v", h.errs, h.status, h.Installs)
	}
	// Downloading what is ready already finishes at once.
	h.Press("text:download")
	if len(h.errs) != 2 || h.errs[1] != nil || len(in.downloaded) != 1 {
		t.Fatalf("second download heard %v, downloaded %v", h.errs, in.downloaded)
	}
	h.Press("text:install")
	h.WaitUntil(5*time.Second, func() bool { return h.Restarts == 1 })
	if len(h.errs) != 3 || h.errs[2] != nil || len(h.Installs) != 1 || h.Installs[0].Path != in.downloaded[0] || h.status.Phase != updater.PhaseIdle {
		t.Fatalf("install heard %v, installs %+v, status %+v", h.errs, h.Installs, h.status)
	}
	if _, err := os.Stat(in.downloaded[0]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the installed package stayed: %v", err)
	}
	if len(h.Alerts()) != 0 {
		t.Errorf("headless updates showed %+v", h.Alerts())
	}
	// Nothing is ready now.
	h.Press("text:install")
	if len(h.errs) != 4 || h.errs[3] == nil || len(h.Installs) != 1 {
		t.Errorf("installing nothing heard %v", h.errs)
	}
}

func TestInstallOnAndroidHandsTheAPKToItsInstaller(t *testing.T) {
	in := fakeDownload(t)
	apk := signedNewer
	apk.Download = "https://example.com/hello-1.1-android-arm64.apk"
	h := startHeadless(t, core.OSAndroid, apk)
	h.Press("text:find")
	h.Press("text:download")
	h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 1 })
	h.Press("text:install")
	h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 2 })
	if h.errs[1] != nil || len(h.Installs) != 1 || h.Installs[0].Path != in.downloaded[0] || h.Restarts != 0 {
		t.Fatalf("heard %v, installs %+v, restarts %d", h.errs, h.Installs, h.Restarts)
	}
	// Android has no quit to install at.
	h.Press("text:download")
	h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 3 })
	h.Press("text:on quit")
	h.RequestQuit(false)
	if len(h.Installs) != 1 {
		t.Errorf("an Android quit installed %+v", h.Installs)
	}
}

func TestFailedInstallStaysReady(t *testing.T) {
	fakeDownload(t)
	h := startHeadless(t, core.OSLinux, signedNewer)
	failing := true
	h.InstallPackage = func(string) error {
		if failing {
			return errors.New("authentication cancelled")
		}
		return nil
	}
	h.Press("text:find")
	h.Press("text:download")
	h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 1 })
	h.Press("text:install")
	h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 2 })
	if h.errs[1] == nil || h.status.Phase != updater.PhaseReady || h.Restarts != 0 {
		t.Fatalf("failed install heard %v, status %+v, restarts %d", h.errs, h.status, h.Restarts)
	}
	failing = false
	h.Press("text:install")
	h.WaitUntil(5*time.Second, func() bool { return h.Restarts == 1 })
}

func TestDownloadRefusesWhatTheCopyCannotInstall(t *testing.T) {
	in := fakeDownload(t)
	for _, c := range []struct {
		name  string
		os    core.OS
		found core.UpdateCheck
	}{
		{"a page", core.OSLinux, newer},
		{"macOS", core.OSMacOS, signedNewer},
		{"up to date", core.OSLinux, core.UpdateCheck{App: "Hello", Current: "1.1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := startHeadless(t, c.os, c.found)
			h.Press("text:find")
			h.Press("text:download")
			if len(h.errs) != 1 || h.errs[0] == nil || h.status.Phase != updater.PhaseIdle {
				t.Errorf("heard %v, status %+v", h.errs, h.status)
			}
		})
	}
	if len(in.downloaded) != 0 {
		t.Errorf("downloaded %v", in.downloaded)
	}
}

func TestInstallOnQuit(t *testing.T) {
	for _, c := range []struct {
		name      string
		forced    bool
		cancel    bool
		installed bool
	}{
		{"approved", false, false, true},
		{"cancelled", false, true, false},
		{"forced", true, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := fakeDownload(t)
			h := startHeadless(t, core.OSLinux, signedNewer)
			h.Press("text:find")
			h.Press("text:download")
			h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 1 })
			h.Press("text:on quit")
			if len(h.Installs) != 0 {
				t.Fatalf("installed %+v before quitting", h.Installs)
			}
			h.quitting = func(q *core.QuitRequest) {
				if c.cancel {
					q.Cancel()
				}
			}
			h.RequestQuit(c.forced)
			if c.installed {
				h.WaitUntil(5*time.Second, func() bool { return h.Quits == 1 })
			}
			if got := len(h.Installs) == 1; got != c.installed {
				t.Fatalf("installs %+v, quits %d", h.Installs, h.Quits)
			}
			if c.installed {
				if h.Restarts != 0 || h.Installs[0].Path != in.downloaded[0] || h.status.Phase != updater.PhaseIdle {
					t.Errorf("restarts %d, installs %+v, status %+v", h.Restarts, h.Installs, h.status)
				}
				if _, err := os.Stat(in.downloaded[0]); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the installed package stayed: %v", err)
				}
				return
			}
			if h.status.Phase != updater.PhaseReady {
				t.Errorf("status %+v after a quit that installed nothing", h.status)
			}
			// A quit the user asks for next installs it.
			h.quitting = nil
			quits := h.Quits
			h.RequestQuit(false)
			h.WaitUntil(5*time.Second, func() bool { return len(h.Installs) == 1 && h.Quits == quits+1 })
		})
	}
}

// A check finding the app up to date cancels the install on quit.
func TestUpToDateCancelsTheInstallOnQuit(t *testing.T) {
	fakeDownload(t)
	h := startHeadless(t, core.OSLinux, signedNewer)
	h.Press("text:find")
	h.Press("text:download")
	h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 1 })
	h.Press("text:on quit")
	h.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{App: "Hello", Current: "1.1"} }
	h.Press("text:find")
	h.RequestQuit(false)
	if len(h.Installs) != 0 || h.Quits != 1 || h.status.Phase != updater.PhaseIdle {
		t.Errorf("installs %+v, quits %d, status %+v", h.Installs, h.Quits, h.status)
	}
}

func TestAutomaticDownloadsInstallOnQuitOnLinux(t *testing.T) {
	in := fakeDownload(t)
	h := startHeadless(t, core.OSLinux, signedNewer)
	if h.status.AutomaticDownloads {
		t.Fatal("automatic downloads are on by default")
	}
	h.Press("text:auto on")
	if !h.status.AutomaticDownloads {
		t.Fatal("SetAutomaticDownloads did not turn them on")
	}
	h.Press("text:quietly")
	h.WaitUntil(5*time.Second, func() bool { return h.status.Phase == updater.PhaseReady })
	if len(h.Alerts()) != 0 || len(in.downloaded) != 1 {
		t.Fatalf("alerts %+v, downloaded %v", h.Alerts(), in.downloaded)
	}
	h.RequestQuit(false)
	h.WaitUntil(5*time.Second, func() bool { return h.Quits == 1 })
	if len(h.Installs) != 1 || h.Restarts != 0 {
		t.Fatalf("installs %+v, restarts %d", h.Installs, h.Restarts)
	}
	// A check the user asks for still asks.
	h.Press("text:auto off")
	h.Press("text:quietly")
	if a := h.Alerts(); len(a) != 1 || a[0].Title != "A new version of Hello is available" || len(in.downloaded) != 1 {
		t.Errorf("alerts %+v, downloaded %v", a, in.downloaded)
	}
}

// Update chosen while the package downloads without asking installs it once it is here, and does not leave it to the next quit.
func TestUpdateChosenDuringAnAutomaticDownload(t *testing.T) {
	in := fakeDownload(t)
	in.release = make(chan struct{})
	h := startHeadless(t, core.OSLinux, signedNewer)
	h.Press("text:auto on")
	h.Press("text:quietly")
	h.Press("text:check")
	h.Answer(0)
	if h.status.Phase != updater.PhaseDownloading || len(h.Installs) != 0 {
		t.Fatalf("status %+v, installs %+v before the package is here", h.status, h.Installs)
	}
	close(in.release)
	h.WaitUntil(5*time.Second, func() bool { return h.Restarts == 1 })
	if len(in.downloaded) != 1 || len(h.Installs) != 1 || h.Installs[0].Path != in.downloaded[0] || len(h.Alerts()) != 0 {
		t.Fatalf("downloaded %v, installs %+v, alerts %+v", in.downloaded, h.Installs, h.Alerts())
	}
}

// The user who chose Update hears that it failed, and is not offered it as if nobody had asked.
func TestUpdateChosenDuringAnAutomaticDownloadThatFails(t *testing.T) {
	in := fakeDownload(t)
	in.release, in.err = make(chan struct{}), errors.New("the connection broke")
	h := startHeadless(t, core.OSLinux, signedNewer)
	h.Press("text:auto on")
	h.Press("text:quietly")
	h.Press("text:check")
	h.Answer(0)
	close(in.release)
	h.WaitUntil(5*time.Second, func() bool { return len(h.Alerts()) == 1 })
	if len(h.Installs) != 0 || h.Restarts != 0 {
		t.Fatalf("installs %+v, restarts %d", h.Installs, h.Restarts)
	}
	h.Answer(0)
	if !slices.Equal(h.OpenedURLs, []string{signedNewer.URL}) {
		t.Errorf("opened %v, want the page of the release", h.OpenedURLs)
	}
}

func TestAutomaticDownloadInstallOnQuitFollowsAutomaticDownloads(t *testing.T) {
	for _, c := range []struct {
		name      string
		onAgain   bool
		installed bool
	}{
		{"off before quit", false, false},
		{"on again before quit", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := fakeDownload(t)
			h := startHeadless(t, core.OSLinux, signedNewer)
			h.Press("text:auto on")
			h.Press("text:quietly")
			h.WaitUntil(5*time.Second, func() bool { return h.status.Phase == updater.PhaseReady })
			h.Press("text:auto off")
			if h.status.AutomaticDownloads {
				t.Fatal("SetAutomaticDownloads did not turn automatic downloads off")
			}
			if c.onAgain {
				h.Press("text:auto on")
				if !h.status.AutomaticDownloads {
					t.Fatal("SetAutomaticDownloads did not turn automatic downloads on again")
				}
			}
			h.RequestQuit(false)
			h.WaitUntil(5*time.Second, func() bool { return h.Quits == 1 })
			if got := len(h.Installs) == 1; got != c.installed {
				t.Fatalf("installed %v, want %v; installs %+v", got, c.installed, h.Installs)
			}
			if !c.installed {
				if h.status.Phase != updater.PhaseReady || len(in.downloaded) != 1 {
					t.Fatalf("staged update after quit: status %+v, downloaded %v", h.status, in.downloaded)
				}
				return
			}
			if h.Restarts != 0 || h.Installs[0].Path != in.downloaded[0] || h.status.Phase != updater.PhaseIdle {
				t.Errorf("restarts %d, installs %+v, status %+v", h.Restarts, h.Installs, h.status)
			}
		})
	}
}

func TestInstallOnQuitStaysWhenAutomaticDownloadsTurnOff(t *testing.T) {
	in := fakeDownload(t)
	h := startHeadless(t, core.OSLinux, signedNewer)
	h.Press("text:find")
	h.Press("text:download")
	h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 1 })
	h.Press("text:on quit")
	h.Press("text:auto on")
	h.Press("text:quietly")
	h.Press("text:auto off")
	h.RequestQuit(false)
	h.WaitUntil(5*time.Second, func() bool { return h.Quits == 1 })
	if len(h.Installs) != 1 || h.Installs[0].Path != in.downloaded[0] || h.Restarts != 0 {
		t.Fatalf("installs %+v, restarts %d", h.Installs, h.Restarts)
	}
}

func TestAutomaticDownloadsCheckAgainWhenThePackageIsGone(t *testing.T) {
	in := fakeDownload(t)
	in.err = updater.ErrGone
	h := startHeadless(t, core.OSLinux, signedNewer)
	checks := 0
	h.Update = func(bool) core.UpdateCheck {
		if checks++; checks == 1 {
			return signedNewer
		}
		in.err = nil
		return newest
	}
	h.Press("text:auto on")
	h.Press("text:quietly")
	h.WaitUntil(5*time.Second, func() bool { return h.status.Phase == updater.PhaseReady })
	if len(h.Alerts()) != 0 || len(in.downloaded) != 1 || !strings.HasSuffix(in.downloaded[0], "hello-1.2-linux-x64.deb") || h.status.Available.Version != "1.2" {
		t.Errorf("alerts %+v, downloaded %v, status %+v", h.Alerts(), in.downloaded, h.status)
	}
}

func TestAutomaticDownloadsOfferTheReadyAPKOnAndroid(t *testing.T) {
	in := fakeDownload(t)
	apk := signedNewer
	apk.Download = "https://example.com/hello-1.1-android-arm64.apk"
	h := startHeadless(t, core.OSAndroid, apk, nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true, AutomaticDownloads: true}))
	if !h.status.AutomaticDownloads {
		t.Fatal("the build's automatic downloads are off")
	}
	h.Press("text:quietly")
	h.WaitUntil(5*time.Second, func() bool { return len(h.Alerts()) == 1 })
	if len(in.downloaded) != 1 || h.status.Phase != updater.PhaseReady {
		t.Fatalf("offered before the download: downloaded %v, status %+v", in.downloaded, h.status)
	}
	h.Answer(0)
	h.WaitUntil(5*time.Second, func() bool { return len(h.Installs) == 1 })
	if len(in.downloaded) != 1 || h.Installs[0].Path != in.downloaded[0] {
		t.Errorf("downloaded %v, installs %+v", in.downloaded, h.Installs)
	}
}

// Copies that download nothing report automatic downloads off and keep no choice.
func TestAutomaticDownloadsNeedASelfUpdatingCopy(t *testing.T) {
	for _, c := range []struct {
		name  string
		os    core.OS
		state core.UpdaterState
	}{
		{"a page", core.OSLinux, core.UpdaterState{Managed: core.UpdaterPage, AutomaticDownloads: true}},
		{"a store", core.OSAndroid, core.UpdaterState{Managed: core.UpdaterStore, Store: "com.android.vending", AutomaticDownloads: true}},
		{"iOS", core.OSIOS, core.UpdaterState{Managed: core.UpdaterSelf, AutomaticDownloads: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := startHeadless(t, c.os, newer, nsgotest.UpdaterState(c.state))
			h.Press("text:auto on")
			if h.status.AutomaticDownloads {
				t.Errorf("status %+v", h.status)
			}
		})
	}
}

func TestConfigureRefusesWhatItCannotUse(t *testing.T) {
	key, _ := updatekey.Generate(updatekey.Ed25519)
	for _, c := range []updater.Config{
		{Feed: "http://example.com/nsgo-update.yaml"},
		{Feeds: map[string]string{"beta": "ftp://example.com/beta.yaml"}},
		{Feeds: map[string]string{"../beta": "https://example.com/beta.yaml"}},
		{Mirrors: []string{"https://mirror.example/", "mirror.example"}},
		{Channels: map[string][]string{"nightly": {"be ta"}}},
		{Keys: []string{key.Public().String(), "two keys"}},
		{Schedule: &updater.Schedule{Checks: true, Interval: -time.Hour}},
	} {
		if err := updater.Configure(c); err == nil {
			t.Errorf("Configure(%+v) accepted", c)
		}
	}
	if _, set := core.UpdaterConfigured(); set {
		t.Error("a refused configuration was kept")
	}
	configure(t, updater.Config{Version: " 2.0 ", Feed: "https://example.com/nsgo-update.yaml", Keys: []string{key.Public().String()},
		Channels: map[string][]string{"nightly": {"beta"}}, Schedule: &updater.Schedule{Downloads: true, Interval: 6 * time.Hour}})
	got, set := core.UpdaterConfigured()
	if !set || got.Version != "2.0" || got.Feed != "https://example.com/nsgo-update.yaml" || !slices.Equal(got.Keys, []string{key.Public().String()}) ||
		!slices.Equal(got.Channels["nightly"], []string{"beta"}) || got.Schedule == nil || !got.Schedule.Downloads || got.Schedule.Checks || got.Schedule.Interval != 6*time.Hour {
		t.Errorf("configured %+v", got)
	}
	if strings.Contains(got.Keys[0], " ") {
		t.Errorf("key %q", got.Keys[0])
	}
}

// nsgotest starts an app as a backend does, with the schedule and mirrors the app's runtime configuration sets in place of the build's.
func TestTestsStartWithTheRuntimeConfiguration(t *testing.T) {
	configure(t, updater.Config{Mirrors: []string{"https://mirror.example/"}, Schedule: &updater.Schedule{Downloads: true, Interval: 6 * time.Hour}})
	var mirrors []string
	h := startHeadless(t, core.OSLinux, newer)
	h.App.Find("text:find")
	nsgotest.Start(t, func(cx *core.Scope) core.Node { mirrors = updater.Mirrors(cx); return core.View{} })
	if h.status.AutomaticChecks || !h.status.AutomaticDownloads || !slices.Equal(mirrors, []string{"https://mirror.example/"}) {
		t.Errorf("status %+v, mirrors %q", h.status, mirrors)
	}
}

// On Windows the setup installs as the process exits, from where it was staged, so InstallOnQuit and automatic downloads keep the package, and Install restarts without removing it.
func TestWindowsInstallsOnQuitAndKeepsTheSetup(t *testing.T) {
	setup := signedNewer
	setup.Download = "https://example.com/hello-1.1-windows-x64-setup.exe"
	t.Run("on quit", func(t *testing.T) {
		in := fakeDownload(t)
		h := startHeadless(t, core.OSWindows, setup)
		h.Press("text:find")
		h.Press("text:download")
		h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 1 })
		h.Press("text:on quit")
		h.RequestQuit(false)
		h.WaitUntil(5*time.Second, func() bool { return h.Quits == 1 })
		if len(h.Installs) != 1 || h.Installs[0].Path != in.downloaded[0] || h.Restarts != 0 {
			t.Fatalf("installs %+v, restarts %d", h.Installs, h.Restarts)
		}
		if _, err := os.Stat(in.downloaded[0]); err != nil {
			t.Errorf("the staged setup is gone: %v", err)
		}
	})
	t.Run("install", func(t *testing.T) {
		in := fakeDownload(t)
		h := startHeadless(t, core.OSWindows, setup)
		h.Press("text:find")
		h.Press("text:download")
		h.WaitUntil(5*time.Second, func() bool { return len(h.errs) == 1 })
		h.Press("text:install")
		h.WaitUntil(5*time.Second, func() bool { return h.Restarts == 1 })
		if len(h.Installs) != 1 || h.errs[1] != nil {
			t.Fatalf("installs %+v, errs %v", h.Installs, h.errs)
		}
		if _, err := os.Stat(in.downloaded[0]); err != nil {
			t.Errorf("the staged setup is gone: %v", err)
		}
	})
	t.Run("automatic downloads", func(t *testing.T) {
		in := fakeDownload(t)
		h := startHeadless(t, core.OSWindows, setup)
		h.Press("text:auto on")
		h.Press("text:quietly")
		h.WaitUntil(5*time.Second, func() bool { return h.status.Phase == updater.PhaseReady })
		if len(h.Alerts()) != 0 || len(in.downloaded) != 1 {
			t.Fatalf("alerts %+v, downloaded %v", h.Alerts(), in.downloaded)
		}
		h.RequestQuit(false)
		h.WaitUntil(5*time.Second, func() bool { return h.Quits == 1 })
		if len(h.Installs) != 1 || h.Restarts != 0 {
			t.Fatalf("installs %+v, restarts %d", h.Installs, h.Restarts)
		}
	})
}
