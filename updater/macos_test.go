//go:build !nsgo_steam

package updater_test

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
)

// macManifest is a direct macOS build that reads the release manifest and installs from it itself.
var macManifest = core.UpdaterState{Managed: core.UpdaterSelf, ReadsManifest: true, AutomaticChecks: true,
	Origin: core.UpdaterOrigin{Kind: core.UpdaterOriginBundle, Path: "/Applications/Hello.app", Writable: true}}

// signedNewerDMG is signedNewer's macOS disk image.
var signedNewerDMG = func() core.UpdateCheck {
	c := signedNewer
	c.Download = "https://example.com/hello-1.1-macos-universal.dmg"
	return c
}()

// A direct macOS build that reads the release manifest takes release channels, phased rollouts and the sources the last check kept, as Linux does.
func TestChannelsOnMacOSReadingTheManifest(t *testing.T) {
	app, seen, storage := channelApp(t, macManifest, nsgotest.Environment(core.Environment{OS: core.OSMacOS}))
	if !seen.Capability.Channels || seen.Capability.Origin.Kind != updater.OriginBundle {
		t.Fatalf("capability %+v, want channels and a bundle origin", seen.Capability)
	}
	app.Press("text:beta")
	if v, _ := storage.GetItem("channel"); v != "beta" || seen.Channel != "beta" {
		t.Fatalf("kept channel %q, status %q", v, seen.Channel)
	}
	app.Press("text:daily")
	if len(app.UpdateRequests) != 1 || app.UpdateRequests[0].Channel != "beta" || !app.UpdateRequests[0].Background {
		t.Fatalf("requests %+v, want a background check of beta", app.UpdateRequests)
	}
}

// Update stages the disk image on macOS, removes the downloaded image once the platform copied the app from it, and restarts, whose helper swaps the bundles.
func TestUpdateStagesAndRestartsOnMacOS(t *testing.T) {
	in := fakeDownload(t)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Button{OnPress: func(core.PressEvent) { updater.Check(cx) }, Children: []core.Node{core.Text{Content: "Check"}}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.UpdaterState(macManifest))
	app.Update = func(bool) core.UpdateCheck { return signedNewerDMG }
	app.Press("text:Check")
	win := app.Surface("title:Software Update")
	win.Press("id:updater.button.install")
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
	if app.Restarts != 0 {
		t.Fatalf("installing restarted %d times before Relaunch", app.Restarts)
	}
	win.Press("id:updater.button.relaunch")
	app.WaitUntil(5*time.Second, func() bool { return app.Restarts == 1 })
	if len(in.downloaded) != 1 || len(app.Installs) != 1 || app.Installs[0].Path != in.downloaded[0] {
		t.Fatalf("downloaded %v, installed %+v", in.downloaded, app.Installs)
	}
	if _, err := os.Stat(in.downloaded[0]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the disk image stayed: %v", err)
	}
	if len(app.OpenedURLs) != 0 {
		t.Errorf("an install opened %v", app.OpenedURLs)
	}
}

// A macOS build that does not read the manifest, Sparkle's or the Mac App Store's, downloads nothing: Update opens the page.
func TestUpdateOpensThePageOnMacOSWithoutTheManifest(t *testing.T) {
	in := fakeDownload(t)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Button{OnPress: func(core.PressEvent) { updater.Check(cx) }, Children: []core.Node{core.Text{Content: "Check"}}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterPage}))
	app.Update = func(bool) core.UpdateCheck { return signedNewerDMG }
	app.Press("text:Check")
	app.Surface("title:Software Update").Press("id:updater.button.install")
	app.WaitUntil(5*time.Second, func() bool { return len(app.OpenedURLs) == 1 })
	if !slices.Equal(app.OpenedURLs, []string{signedNewerDMG.URL}) || len(in.downloaded) != 0 || len(app.Installs) != 0 {
		t.Fatalf("opened %v, downloaded %v, installed %+v", app.OpenedURLs, in.downloaded, app.Installs)
	}
}

// A failed staging, such as a code signature by another team, installs nothing, restarts nothing and offers the page.
func TestUpdateStagingFailureOffersThePageOnMacOS(t *testing.T) {
	fakeDownload(t)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.Button{OnPress: func(core.PressEvent) { updater.Check(cx) }, Children: []core.Node{core.Text{Content: "Check"}}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.UpdaterState(macManifest))
	app.InstallPackage = func(string) error {
		return errors.New("updates: the update is signed by team \"OTHER\", not the app's \"TEAM\"")
	}
	app.Update = func(bool) core.UpdateCheck { return signedNewerDMG }
	app.Press("text:Check")
	win := app.Surface("title:Software Update")
	win.Press("id:updater.button.install")
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.open") })
	win.Press("id:updater.button.open")
	app.WaitUntil(5*time.Second, func() bool { return len(app.OpenedURLs) == 1 })
	if app.Restarts != 0 || !slices.Equal(app.OpenedURLs, []string{signedNewerDMG.URL}) {
		t.Fatalf("restarts %d, opened %v", app.Restarts, app.OpenedURLs)
	}
}
