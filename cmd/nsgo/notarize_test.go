package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func testNotaryProject(t *testing.T) *project {
	t.Helper()
	for _, k := range notaryKeyEnv {
		t.Setenv(k, "")
	}
	p := &project{Name: "Fixture", ID: "dev.example.fixture", Release: true}
	p.Sign.Identity = "Developer ID Application: Example Inc (ABCDE12345)"
	p.Sign.Notarize = "fixture-notary"
	return p
}

// TestNotarizingNeedsAnIdentityOnlyForMacOS builds with an ended context, which stops a build that passes the check before it writes anything.
func TestNotarizingNeedsAnIdentityOnlyForMacOS(t *testing.T) {
	const refusal = "notarizing needs sign.identity"
	for _, credentials := range []struct{ name, key, yaml string }{
		{"key", "key.p8", ""},
		{"profile", "", "sign:\n  notarize: nsgo\n"},
	} {
		for _, c := range []struct {
			name, build string
			embed       bool
			refused     bool
		}{
			{"web and Linux", "targets: [web, linux]", false, false},
			{"Windows and Android", "targets: [windows, android]", false, false},
			{"terminal", "targets: [tui_macos_arm64]", false, false},
			{"embedded", "targets: [macos, android]", true, false},
			{"macOS", "targets: [macos]", false, true},
			{"universal", "targets: [macos_universal]", false, true},
			{"macOS among others", "targets: [web, macos_x64, linux_x64]", false, true},
			{"all", "targets: [all]", false, true},
			// Without build.targets, a build is for macOS on every host.
			{"default", "", false, true},
		} {
			t.Run(credentials.name+"/"+c.name, func(t *testing.T) {
				for _, k := range notaryKeyEnv {
					t.Setenv(k, "")
				}
				t.Setenv(notaryKeyEnv[0], credentials.key)
				yaml := "name: App\nid: dev.example.app\n" + credentials.yaml
				if c.build != "" {
					yaml += "build:\n  " + c.build + "\n"
				}
				dir := t.TempDir()
				writeFiles(t, dir, map[string]string{"nsgo.yaml": yaml, "go.mod": "module example.com/app\n", "main.go": "package main\n\nfunc main() {}\n"})
				p, err := load(dir)
				if err != nil {
					t.Fatal(err)
				}
				p.buildEmbed = c.embed
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				err = buildAll(ctx, p)
				if err == nil {
					t.Fatal("a build with an ended context succeeded")
				}
				if refused := strings.Contains(err.Error(), refusal); refused != c.refused {
					t.Errorf("buildAll = %v, want refused for notarizing: %v", err, c.refused)
				}
				if _, err := os.Stat(p.Build.Output); !os.IsNotExist(err) {
					t.Errorf("the build wrote its output: %v", err)
				}
			})
		}
	}
}

func mountpointArg(args []string) string {
	if i := slices.Index(args, "-mountpoint"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func TestNotarizeMacDMGValidatesMountedApp(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Fixture.app")
	dmg := filepath.Join(dir, "fixture-1.0.0-macos-arm64.dmg")
	p := testNotaryProject(t)

	var calls []processCommand
	var mountedDir string
	ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		calls = append(calls, cmd)
		switch {
		case cmd.name == "xcrun" && len(cmd.args) >= 2 && cmd.args[0] == "notarytool" && cmd.args[1] == "submit":
			return []byte(`{"id":"sub-1","status":"Accepted","message":"Processing complete"}`), nil
		case cmd.name == "hdiutil" && len(cmd.args) > 0 && cmd.args[0] == "attach":
			mountedDir = mountpointArg(cmd.args)
			if mountedDir == "" {
				t.Fatalf("hdiutil attach missing -mountpoint: %q", cmd.args)
			}
			if err := os.MkdirAll(filepath.Join(mountedDir, "Fixture.app"), 0o755); err != nil {
				t.Fatalf("staging mounted app: %v", err)
			}
			return nil, nil
		case cmd.name == "hdiutil" && len(cmd.args) > 0 && cmd.args[0] == "detach":
			if mountedDir != "" {
				_ = os.RemoveAll(filepath.Join(mountedDir, "Fixture.app"))
			}
			return nil, nil
		}
		return nil, nil
	})

	if err := notarizeMac(ctx, p, app, dmg); err != nil {
		t.Fatalf("notarizeMac returned %v", err)
	}
	if mountedDir == "" {
		t.Fatal("expected hdiutil attach to mount a temporary directory")
	}
	if _, err := os.Stat(mountedDir); !os.IsNotExist(err) {
		t.Errorf("temporary mountpoint %s still exists after validation: %v", mountedDir, err)
	}

	want := []struct {
		name string
		args []string
	}{
		{"xcrun", []string{"notarytool", "submit", dmg, "--wait", "--output-format", "json", "--keychain-profile", "fixture-notary"}},
		{"xcrun", []string{"stapler", "staple", app}},
		{"xcrun", []string{"stapler", "staple", dmg}},
		{"xcrun", []string{"stapler", "validate", dmg}},
		{"hdiutil", []string{"attach", "-nobrowse", "-readonly", "-mountpoint", mountedDir, dmg}},
		{"codesign", []string{"--verify", "--deep", "--strict", filepath.Join(mountedDir, "Fixture.app")}},
		{"hdiutil", []string{"detach", mountedDir}},
	}
	if len(calls) != len(want) {
		t.Fatalf("got %d commands, want %d:\n%#v", len(calls), len(want), calls)
	}
	for i, w := range want {
		if calls[i].name != w.name || !slices.Equal(calls[i].args, w.args) {
			t.Errorf("command %d = %s %q, want %s %q", i, calls[i].name, calls[i].args, w.name, w.args)
		}
	}
}

func TestNotarizeMacStandaloneAppValidatesDirectly(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Fixture.app")
	p := testNotaryProject(t)

	var calls []processCommand
	var zipPath string
	ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		calls = append(calls, cmd)
		switch {
		case cmd.name == "ditto":
			zipPath = cmd.args[len(cmd.args)-1]
			return nil, nil
		case cmd.name == "xcrun" && len(cmd.args) >= 2 && cmd.args[0] == "notarytool" && cmd.args[1] == "submit":
			return []byte(`{"id":"sub-2","status":"Accepted","message":"Processing complete"}`), nil
		}
		return nil, nil
	})

	if err := notarizeMac(ctx, p, app, ""); err != nil {
		t.Fatalf("notarizeMac returned %v", err)
	}
	if zipPath == "" {
		t.Fatal("expected ditto to zip the standalone app")
	}

	want := []struct {
		name string
		args []string
	}{
		{"ditto", []string{"-c", "-k", "--keepParent", app, zipPath}},
		{"xcrun", []string{"notarytool", "submit", zipPath, "--wait", "--output-format", "json", "--keychain-profile", "fixture-notary"}},
		{"xcrun", []string{"stapler", "staple", app}},
		{"xcrun", []string{"stapler", "validate", app}},
		{"codesign", []string{"--verify", "--deep", "--strict", app}},
	}
	if len(calls) != len(want) {
		t.Fatalf("got %d commands, want %d:\n%#v", len(calls), len(want), calls)
	}
	for i, w := range want {
		if calls[i].name != w.name || !slices.Equal(calls[i].args, w.args) {
			t.Errorf("command %d = %s %q, want %s %q", i, calls[i].name, calls[i].args, w.name, w.args)
		}
	}
}

func TestValidateNotarizedMacErrorsAndDetach(t *testing.T) {
	t.Run("dmg stapler validate failure stops before mount", func(t *testing.T) {
		boom := errors.New("ticket missing")
		var calls []processCommand
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			calls = append(calls, cmd)
			if cmd.name == "xcrun" && slices.Equal(cmd.args[:2], []string{"stapler", "validate"}) {
				return []byte("no ticket"), boom
			}
			return nil, nil
		})
		err := validateNotarizedMac(ctx, "/tmp/Fixture.app", "/tmp/Fixture.dmg")
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
		if len(calls) != 1 {
			t.Fatalf("expected only stapler validate to run, got %d calls: %#v", len(calls), calls)
		}
	})

	t.Run("hdiutil attach failure does not detach", func(t *testing.T) {
		boom := errors.New("attach denied")
		var calls []processCommand
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			calls = append(calls, cmd)
			if cmd.name == "hdiutil" && len(cmd.args) > 0 && cmd.args[0] == "attach" {
				return []byte("attach failed"), boom
			}
			return nil, nil
		})
		err := validateNotarizedMac(ctx, "/tmp/Fixture.app", "/tmp/Fixture.dmg")
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
		for _, c := range calls {
			if c.name == "hdiutil" && len(c.args) > 0 && c.args[0] == "detach" {
				t.Fatalf("unexpected detach after failed attach: %q", c.args)
			}
		}
	})

	t.Run("missing mounted app still detaches", func(t *testing.T) {
		var mountedDir string
		var detached bool
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			if cmd.name == "hdiutil" && len(cmd.args) > 0 {
				switch cmd.args[0] {
				case "attach":
					mountedDir = mountpointArg(cmd.args)
				case "detach":
					if slices.Equal(cmd.args, []string{"detach", mountedDir}) {
						detached = true
					}
				}
			}
			return nil, nil
		})
		err := validateNotarizedMac(ctx, "/tmp/Fixture.app", "/tmp/Fixture.dmg")
		if err == nil || !strings.Contains(err.Error(), "missing Fixture.app") {
			t.Fatalf("err = %v, want missing Fixture.app", err)
		}
		if !detached {
			t.Fatal("expected hdiutil detach to run when mounted app is missing")
		}
		if _, statErr := os.Stat(mountedDir); !os.IsNotExist(statErr) {
			t.Errorf("mountpoint %s still exists: %v", mountedDir, statErr)
		}
	})

	t.Run("codesign failure detaches with force fallback", func(t *testing.T) {
		verifyErr := errors.New("invalid signature")
		detachErr := errors.New("busy volume")
		var mountedDir string
		var detachCalls [][]string
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			switch cmd.name {
			case "hdiutil":
				switch cmd.args[0] {
				case "attach":
					mountedDir = mountpointArg(cmd.args)
					if err := os.MkdirAll(filepath.Join(mountedDir, "Fixture.app"), 0o755); err != nil {
						t.Fatal(err)
					}
				case "detach":
					detachCalls = append(detachCalls, slices.Clone(cmd.args))
					if !slices.Contains(cmd.args, "-force") {
						return []byte("cannot unmount"), detachErr
					}
					_ = os.RemoveAll(filepath.Join(mountedDir, "Fixture.app"))
				}
			case "codesign":
				return []byte("sealed resource is missing or invalid"), verifyErr
			}
			return nil, nil
		})
		err := validateNotarizedMac(ctx, "/tmp/Fixture.app", "/tmp/Fixture.dmg")
		if !errors.Is(err, verifyErr) {
			t.Fatalf("err = %v, want %v", err, verifyErr)
		}
		if len(detachCalls) != 2 ||
			!slices.Equal(detachCalls[0], []string{"detach", mountedDir}) ||
			!slices.Equal(detachCalls[1], []string{"detach", "-force", mountedDir}) {
			t.Fatalf("detach calls = %q, want normal then -force detach of %s", detachCalls, mountedDir)
		}
		if _, statErr := os.Stat(mountedDir); !os.IsNotExist(statErr) {
			t.Errorf("mountpoint %s still exists: %v", mountedDir, statErr)
		}
	})

	t.Run("detach force fallback succeeds after valid verification", func(t *testing.T) {
		detachErr := errors.New("busy volume")
		var mountedDir string
		var forceCalled bool
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			if cmd.name == "hdiutil" && len(cmd.args) > 0 {
				switch cmd.args[0] {
				case "attach":
					mountedDir = mountpointArg(cmd.args)
					if err := os.MkdirAll(filepath.Join(mountedDir, "Fixture.app"), 0o755); err != nil {
						t.Fatal(err)
					}
				case "detach":
					if !slices.Contains(cmd.args, "-force") {
						return []byte("cannot unmount"), detachErr
					}
					forceCalled = true
					_ = os.RemoveAll(filepath.Join(mountedDir, "Fixture.app"))
				}
			}
			return nil, nil
		})
		if err := validateNotarizedMac(ctx, "/tmp/Fixture.app", "/tmp/Fixture.dmg"); err != nil {
			t.Fatalf("unexpected error when -force detach succeeds: %v", err)
		}
		if !forceCalled {
			t.Fatal("expected -force detach fallback")
		}
	})

	t.Run("failed force detach reports error", func(t *testing.T) {
		detachErr := errors.New("detach failed")
		forceErr := errors.New("force detach failed")
		var mountedDir string
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			if cmd.name == "hdiutil" && len(cmd.args) > 0 {
				switch cmd.args[0] {
				case "attach":
					mountedDir = mountpointArg(cmd.args)
					if err := os.MkdirAll(filepath.Join(mountedDir, "Fixture.app"), 0o755); err != nil {
						t.Fatal(err)
					}
				case "detach":
					if slices.Contains(cmd.args, "-force") {
						_ = os.RemoveAll(filepath.Join(mountedDir, "Fixture.app"))
						return []byte("still busy"), forceErr
					}
					return []byte("busy"), detachErr
				}
			}
			return nil, nil
		})
		err := validateNotarizedMac(ctx, "/tmp/Fixture.app", "/tmp/Fixture.dmg")
		if !errors.Is(err, detachErr) || !errors.Is(err, forceErr) {
			t.Fatalf("err = %v, want both %v and %v", err, detachErr, forceErr)
		}
	})

	t.Run("standalone stapler validate failure skips codesign", func(t *testing.T) {
		boom := errors.New("stapler failed")
		var calls []processCommand
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			calls = append(calls, cmd)
			return []byte("bad ticket"), boom
		})
		err := validateNotarizedMac(ctx, "/tmp/Fixture.app", "")
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
		if len(calls) != 1 || calls[0].name != "xcrun" {
			t.Fatalf("calls = %#v, want only xcrun stapler validate", calls)
		}
	})

	t.Run("standalone codesign failure propagates", func(t *testing.T) {
		boom := errors.New("bad signature")
		ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
			if cmd.name == "codesign" {
				return []byte("invalid"), boom
			}
			return nil, nil
		})
		err := validateNotarizedMac(ctx, "/tmp/Fixture.app", "")
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
	})
}

func TestValidateNotarizedDMGRealMount(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	if _, err := exec.LookPath("hdiutil"); err != nil {
		t.Skip("hdiutil not available")
	}
	if _, err := exec.LookPath("codesign"); err != nil {
		t.Skip("codesign not available")
	}

	buildFixtureDMG := func(t *testing.T, tamper bool) (string, string) {
		t.Helper()
		dir := t.TempDir()
		src := filepath.Join(dir, "src")
		app := filepath.Join(src, "Fixture.app")
		exeBytes, err := os.ReadFile("/usr/bin/true")
		if err != nil {
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			exeBytes, err = os.ReadFile(exe)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(app, "Contents", "Resources"), 0o755); err != nil {
			t.Fatal(err)
		}
		const plist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>Fixture</string>
<key>CFBundleIdentifier</key><string>dev.example.fixture</string>
<key>CFBundleName</key><string>Fixture</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>1.0.0</string>
<key>CFBundleVersion</key><string>1</string>
</dict></plist>`
		if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", "Fixture"), exeBytes, 0o755); err != nil {
			t.Fatal(err)
		}
		resFile := filepath.Join(app, "Contents", "Resources", "data.txt")
		if err := os.WriteFile(resFile, []byte("original"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := run(t.Context(), "codesign", "--force", "--sign", "-", app); err != nil {
			t.Fatalf("ad-hoc signing fixture app: %v", err)
		}
		if tamper {
			if err := os.WriteFile(resFile, []byte("tampered"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		dmg := filepath.Join(dir, "fixture.dmg")
		if err := hdiutil(t.Context(), "create", "-ov", "-volname", "Fixture", "-srcfolder", src, "-format", "UDZO", dmg); err != nil {
			t.Fatalf("creating fixture dmg: %v", err)
		}
		return app, dmg
	}

	realRunner := func(t *testing.T, mountedDir *string) context.Context {
		t.Helper()
		return withProcessRunner(t, func(ctx context.Context, cmd processCommand) ([]byte, error) {
			if cmd.name == "xcrun" && len(cmd.args) >= 2 && cmd.args[0] == "stapler" && cmd.args[1] == "validate" {
				return nil, nil
			}
			if cmd.name == "hdiutil" && len(cmd.args) > 0 && cmd.args[0] == "attach" {
				*mountedDir = mountpointArg(cmd.args)
			}
			return execute(context.Background(), cmd)
		})
	}

	t.Run("valid signed app inside DMG passes", func(t *testing.T) {
		app, dmg := buildFixtureDMG(t, false)
		var mountedDir string
		if err := validateNotarizedDMG(realRunner(t, &mountedDir), app, dmg); err != nil {
			t.Fatalf("validateNotarizedDMG returned %v", err)
		}
		if mountedDir == "" {
			t.Fatal("expected hdiutil attach to run")
		}
		if _, err := os.Stat(mountedDir); !os.IsNotExist(err) {
			t.Errorf("mountpoint %s still exists after detach: %v", mountedDir, err)
		}
	})

	t.Run("tampered app inside DMG fails and still detaches", func(t *testing.T) {
		app, dmg := buildFixtureDMG(t, true)
		var mountedDir string
		err := validateNotarizedDMG(realRunner(t, &mountedDir), app, dmg)
		if err == nil {
			t.Fatal("expected codesign --verify to reject tampered app inside DMG")
		}
		if mountedDir == "" {
			t.Fatal("expected hdiutil attach to run")
		}
		if _, statErr := os.Stat(mountedDir); !os.IsNotExist(statErr) {
			t.Errorf("mountpoint %s still exists after failed verification: %v", mountedDir, statErr)
		}
	})
}
