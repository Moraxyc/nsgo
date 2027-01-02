//go:build !nsgo_steam

package updater_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
)

var (
	markedDeb   = updater.Origin{Kind: updater.OriginPackage, Manager: "dpkg", Package: "hello", Direct: true, Path: "/opt/hello/hello"}
	unmarkedDeb = updater.Origin{Kind: updater.OriginPackage, Manager: "dpkg", Package: "hello", Path: "/opt/hello/hello"}
	aurBuild    = updater.Origin{Kind: updater.OriginPackage, Manager: "pacman", Package: "hello-bin", Path: "/opt/hello/hello"}
	rpmBuild    = updater.Origin{Kind: updater.OriginPackage, Manager: "rpm", Package: "hello", Path: "/usr/bin/hello"}
	nixBuild    = updater.Origin{Kind: updater.OriginPackage, Manager: "Nix", Package: "hello-1.0", Path: "/nix/store/0c8x1m-hello-1.0/bin/hello"}
	appImage    = updater.Origin{Kind: updater.OriginAppImage, Writable: true, Path: "/home/u/Hello.AppImage"}
	readOnlyImg = updater.Origin{Kind: updater.OriginAppImage, Path: "/opt/Hello.AppImage"}
	binary      = updater.Origin{Kind: updater.OriginBinary, Writable: true, Path: "/home/u/hello"}
	unknown     = updater.Origin{Path: "/usr/bin/hello"}
	setupCopy   = updater.Origin{Kind: updater.OriginPackage, Manager: "setup", Package: "dev.nsgo.hello", Direct: true, Writable: true, Path: `C:\Users\u\AppData\Local\Programs\Hello\Hello.exe`}
	portable    = updater.Origin{Kind: updater.OriginPortable, Writable: true, Path: `C:\Users\u\Tools\Hello.exe`}
	roPortable  = updater.Origin{Kind: updater.OriginPortable, Path: `C:\Program Files\Hello\Hello.exe`}
)

func TestDefaultPolicyLeavesUnmarkedPackagesToTheirManager(t *testing.T) {
	for _, tc := range []struct {
		name   string
		origin updater.Origin
		want   updater.Action
	}{
		{"marked deb", markedDeb, updater.ActionPackage},
		{"unmarked deb", unmarkedDeb, updater.ActionNone},
		{"AUR build", aurBuild, updater.ActionNone},
		{"rpm", rpmBuild, updater.ActionNone},
		{"marked rpm", updater.Origin{Kind: updater.OriginPackage, Manager: "rpm", Package: "hello", Direct: true}, updater.ActionNone},
		{"Nix", nixBuild, updater.ActionNone},
		{"writable AppImage", appImage, updater.ActionReplace},
		{"read-only AppImage", readOnlyImg, updater.ActionPage},
		{"binary", binary, updater.ActionPage},
		{"writable Mac bundle", updater.Origin{Kind: updater.OriginBundle, Writable: true, Path: "/Applications/Hello.app"}, updater.ActionReplace},
		{"read-only Mac bundle", updater.Origin{Kind: updater.OriginBundle, Path: "/Volumes/Hello/Hello.app"}, updater.ActionPage},
		{"unknown", unknown, updater.ActionNone},
		{"unknown owned by dpkg", updater.Origin{Manager: "dpkg", Package: "hello", Direct: true}, updater.ActionNone},
		{"Windows setup", setupCopy, updater.ActionPackage},
		{"Windows setup, read-only", updater.Origin{Kind: updater.OriginPackage, Manager: "setup", Package: "dev.nsgo.hello", Direct: true}, updater.ActionPage},
		{"winget's setup", updater.Origin{Kind: updater.OriginPackage, Manager: "winget", Package: "Example.Hello", Direct: true, Writable: true}, updater.ActionPackage},
		{"winget's setup, read-only", updater.Origin{Kind: updater.OriginPackage, Manager: "winget", Package: "Example.Hello", Direct: true}, updater.ActionPage},
		{"winget's portable package", updater.Origin{Kind: updater.OriginPackage, Manager: "winget", Package: "Example.Hello", Writable: true}, updater.ActionNone},
		{"Scoop", updater.Origin{Kind: updater.OriginPackage, Manager: "Scoop", Package: "hello", Writable: true}, updater.ActionNone},
		{"MSIX", updater.Origin{Kind: updater.OriginPackage, Manager: "MSIX", Package: "Example.Hello_8wekyb3d8bbwe"}, updater.ActionNone},
		{"Homebrew cask", updater.Origin{Kind: updater.OriginBundle, Manager: "Homebrew", Package: "hello", Writable: true, Path: "/Applications/Hello.app"}, updater.ActionReplace},
		{"writable portable", portable, updater.ActionReplace},
		{"read-only portable", roPortable, updater.ActionPage},
	} {
		if got := updater.DefaultPolicy(tc.origin); got != tc.want {
			t.Errorf("%s: DefaultPolicy = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// startAs starts an app reporting the updater's capability, which runs CheckDaily and Check on its buttons, as a copy from origin.
func startAs(t *testing.T, origin updater.Origin) (*nsgotest.App, *updater.State) {
	t.Helper()
	var seen updater.State
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			seen = updater.Status(cx)
			if c := updater.CapabilityOf(cx); c != seen.Capability {
				t.Errorf("CapabilityOf %+v, Status %+v", c, seen.Capability)
			}
		})
		return core.View{Children: []core.Node{
			base.Button{OnPress: func(core.PressEvent) { updater.CheckDaily(cx) }, Children: []core.Node{core.Text{Content: "daily"}}},
			base.Button{OnPress: func(core.PressEvent) { updater.Check(cx) }, Children: []core.Node{core.Text{Content: "check"}}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux}), nsgotest.UpdaterOrigin(origin))
	return app, &seen
}

func TestUpdaterLeavesAnUnmarkedPackageToItsManager(t *testing.T) {
	app, seen := startAs(t, unmarkedDeb)
	if c := seen.Capability; c.Managed != updater.ManagedStore || c.Store != "dpkg" || c.Origin != unmarkedDeb || seen.AutomaticChecks {
		t.Fatalf("status %+v", *seen)
	}
	app.Press("text:daily")
	if len(app.UpdateChecks) != 0 {
		t.Fatal("the schedule checked a copy dpkg manages")
	}
}

func TestUpdatePolicyChoosesEachAction(t *testing.T) {
	for _, tc := range []struct {
		name    string
		origin  updater.Origin
		action  updater.Action
		managed updater.Managed
		store   string
	}{
		{"self-update an AUR build", aurBuild, updater.ActionPackage, updater.ManagedSelf, ""},
		{"replace an AppImage", appImage, updater.ActionReplace, updater.ManagedSelf, ""},
		{"page for a marked deb", markedDeb, updater.ActionPage, updater.ManagedPage, ""},
		{"leave a marked deb to dpkg", markedDeb, updater.ActionNone, updater.ManagedStore, "dpkg"},
		{"leave a binary alone", binary, updater.ActionNone, updater.ManagedChannel, ""},
		{"a package rpm cannot take", rpmBuild, updater.ActionPackage, updater.ManagedPage, ""},
		{"a package Nix cannot take", nixBuild, updater.ActionPackage, updater.ManagedPage, ""},
		{"a read-only AppImage", readOnlyImg, updater.ActionReplace, updater.ManagedPage, ""},
		{"a binary cannot be replaced", binary, updater.ActionReplace, updater.ManagedPage, ""},
		{"an unknown action falls back to the page", markedDeb, updater.Action(99), updater.ManagedPage, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var asked []updater.Origin
			configure(t, updater.Config{Policy: func(o updater.Origin) updater.Action { asked = append(asked, o); return tc.action }})
			_, seen := startAs(t, tc.origin)
			if len(asked) != 1 || asked[0] != tc.origin {
				t.Fatalf("policy asked about %+v", asked)
			}
			c := seen.Capability
			if c.Managed != tc.managed || c.Store != tc.store || c.Origin != tc.origin {
				t.Fatalf("capability %+v", c)
			}
			if auto := tc.managed == updater.ManagedSelf || tc.managed == updater.ManagedPage; seen.AutomaticChecks != auto {
				t.Fatalf("automatic checks %v", seen.AutomaticChecks)
			}
		})
	}
}

func TestUpdatePolicyNilIsTheDefault(t *testing.T) {
	configure(t, updater.Config{Policy: func(updater.Origin) updater.Action { return updater.ActionPackage }})
	configure(t, updater.Config{})
	_, seen := startAs(t, unmarkedDeb)
	if seen.Capability.Managed != updater.ManagedStore {
		t.Fatalf("capability %+v", seen.Capability)
	}
}

// configure sets the app's runtime configuration for a test, restoring the build's after it.
func configure(t *testing.T, c updater.Config) {
	t.Helper()
	if err := updater.Configure(c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { updater.Configure(updater.Config{}) })
}
