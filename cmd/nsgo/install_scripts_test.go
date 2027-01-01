package main

import (
	"flag"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestInstallScriptsOnlyForBuiltSystems(t *testing.T) {
	for _, c := range []struct {
		name    string
		targets []string
		sh, ps  bool
	}{
		{"macOS", []string{"macos_arm64"}, true, false},
		{"Linux", []string{"linux_x64"}, true, false},
		{"Windows", []string{"windows_x64"}, false, true},
		{"macOS and Windows", []string{"macos_arm64", "windows_x64"}, true, true},
		{"all desktop", []string{"macos_arm64", "linux_x64", "windows_x64"}, true, true},
		{"no desktop", []string{"web", "android_arm64"}, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := &project{Dir: dir, Name: "Fixture", ID: "dev.nsgo.install", Version: "1.2.3"}
			p.Build.Output = filepath.Join(dir, "dist")
			p.Releases.GitHub = "fixture/example"
			if err := p.writeInstallScripts(t.Context(), c.targets); err != nil {
				t.Fatal(err)
			}
			for _, f := range []struct {
				name string
				want bool
			}{{"install.sh", c.sh}, {"install.ps1", c.ps}} {
				_, err := os.Stat(filepath.Join(p.releaseDir(), f.name))
				if f.want && err != nil {
					t.Errorf("%s for %v: %v", f.name, c.targets, err)
				}
				if !f.want && !os.IsNotExist(err) {
					t.Errorf("%s written for %v: %v", f.name, c.targets, err)
				}
			}
			if c.sh {
				data, err := os.ReadFile(filepath.Join(p.releaseDir(), "install.sh"))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "@@") {
					t.Error("install.sh keeps a placeholder")
				}
			}
		})
	}
}

func TestInstallScriptsUnbuiltSystemDoesNotDownload(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("install.sh runs on macOS and Linux")
	}
	for _, c := range []struct {
		name    string
		targets []string
		system  string
		want    string
	}{
		{"Linux without a Linux target", []string{"macos_arm64", "windows_x64"}, "Linux", "no package for Linux"},
		{"macOS without a macOS target", []string{"linux_x64"}, "Darwin", "no package for macOS"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := &project{Dir: dir, Name: "Fixture", ID: "dev.nsgo.install", Version: "1.2.3"}
			p.Build.Output = filepath.Join(dir, "dist")
			p.Releases.GitHub = "fixture/example"
			if err := p.writeInstallScripts(t.Context(), c.targets); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(dir, "requests.log")
			bin := writeFakeInstallTools(t, dir, `#!/bin/sh
case "$1" in
 -s) printf '%s\n' "$NSGO_TEST_UNAME" ;;
 -m) printf 'x86_64\n' ;;
 *) exit 1 ;;
esac
`, `#!/bin/sh
printf '%s\n' "$*" >> "$NSGO_TEST_CURL_LOG"
exit 22
`)
			cmd := exec.Command("sh", filepath.Join(p.releaseDir(), "install.sh"))
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"NSGO_TEST_UNAME="+c.system, "NSGO_TEST_CURL_LOG="+log, "FIXTURE_VERSION=", "FIXTURE_DOWNLOAD_URL=")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("install.sh succeeded on %s: %s", c.system, out)
			}
			if !strings.Contains(string(out), c.want) || !strings.Contains(string(out), "https://github.com/fixture/example/releases") {
				t.Errorf("install.sh on %s said %q, want %q and the releases page", c.system, out, c.want)
			}
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				requests, _ := os.ReadFile(log)
				t.Errorf("install.sh downloaded on %s: %s", c.system, requests)
			}
		})
	}
}

func TestInstallScriptsLinuxOnlyDownloads(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("install.sh runs on macOS and Linux")
	}
	dir := t.TempDir()
	p := &project{Dir: dir, Name: "Fixture", ID: "dev.nsgo.install", Version: "1.2.3"}
	p.Build.Output = filepath.Join(dir, "dist")
	p.Releases.GitHub = "fixture/example"
	if err := p.writeInstallScripts(t.Context(), []string{"linux_x64"}); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "requests.log")
	bin := writeFakeInstallTools(t, dir, `#!/bin/sh
case "$1" in
 -s) printf 'Linux\n' ;;
 -m) printf 'x86_64\n' ;;
 *) exit 1 ;;
esac
`, `#!/bin/sh
for arg do
 case "$arg" in https://*) printf '%s\n' "$arg" >> "$NSGO_TEST_CURL_LOG" ;; esac
done
exit 22
`)
	for name, script := range map[string]string{
		"pacman": "#!/bin/sh\nexit 97\n",
		"sudo":   "#!/bin/sh\nexit 97\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", filepath.Join(p.releaseDir(), "install.sh"))
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"NSGO_TEST_CURL_LOG="+log, "FIXTURE_VERSION=", "FIXTURE_DOWNLOAD_URL=")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "could not download") {
		t.Fatalf("the stopped download returned %v: %s", err, out)
	}
	requests, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(requests), "/fixture/example/releases/download/v1.2.3/fixture-1.2.3-linux-x64.pkg.tar.gz") {
		t.Errorf("download requests = %s, want the Linux package", requests)
	}
}

func writeFakeInstallTools(t *testing.T, dir, uname, curl string) string {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{"uname": uname, "curl": curl} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

func TestInstallScriptsEscapeTagPrefix(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("install.sh runs on macOS and Linux")
	}
	dir := t.TempDir()
	p := &project{Dir: dir, Name: "Fixture", ID: "dev.nsgo.install1411", Version: "1.2.3"}
	p.Build.Output = filepath.Join(dir, "dist")
	p.Releases.GitHub = "fixture/example"
	prefix := "releases/#v"
	p.Releases.TagPrefix = &prefix
	if err := p.writeInstallScripts(t.Context(), []string{"macos_arm64", "linux_x64", "windows_x64"}); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	// Use an owned package-manager route on every host; no system package
	// manager is called even if download failure handling regresses.
	for name, script := range map[string]string{
		"uname":  "#!/bin/sh\ncase \"$1\" in -s) echo Linux;; -m) echo x86_64;; *) exit 1;; esac\n",
		"pacman": "#!/bin/sh\nexit 97\n",
		"sudo":   "#!/bin/sh\nexit 97\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Record the downloader's actual arguments and stop before installation.
	curl := "#!/bin/sh\nfor arg do\n case \"$arg\" in https://*) printf '%s\\n' \"$arg\" >> \"$NSGO_TEST_CURL_LOG\";; esac\ndone\nexit 22\n"
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(curl), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "requests.log")
	cmd := exec.Command("sh", filepath.Join(p.releaseDir(), "install.sh"))
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "NSGO_TEST_CURL_LOG="+log,
		"FIXTURE_VERSION=", "FIXTURE_DOWNLOAD_URL=")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "could not download") {
		t.Fatalf("the stopped download returned %v: %s", err, out)
	}
	requests, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for raw := range strings.FieldsSeq(string(requests)) {
		u, err := url.Parse(raw)
		if err != nil || u.Fragment != "" || !strings.HasPrefix(u.EscapedPath(), "/fixture/example/releases/download/releases%2F%23v1.2.3/") {
			t.Errorf("download URL lost part of its release tag: %q (%v)", raw, err)
		}
	}
	ps, err := os.ReadFile(filepath.Join(p.releaseDir(), "install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ps), "'releases%2F%23v'") {
		t.Error("PowerShell download URL does not escape the release tag prefix")
	}
}

// A release built on several machines, each building one system with -target, gets the same scripts from every one of them, for all the systems nsgo.yaml names.
func TestInstallScriptsNameDeclaredSystems(t *testing.T) {
	const everySystem = "targets: [macos_arm64, windows_x64, linux_x64]"
	for _, c := range []struct {
		name, build, target   string
		macOS, linux, windows bool
	}{
		{"macOS's part", everySystem, "macos_arm64", true, true, true},
		{"Windows' part", everySystem, "windows_x64", true, true, true},
		{"Linux's part", everySystem, "linux_x64", true, true, true},
		{"one declared system", "targets: [macos_arm64]", "macos_arm64", true, false, false},
		{"a built system nsgo.yaml does not name", "targets: [macos_arm64]", "windows_x64", true, false, true},
		{"no declared targets", "output: dist", "linux_x64", false, true, false},
		{"a skipped system", everySystem + "\n  skip_installers: [linux]", "macos_arm64", true, false, true},
		{"no desktop system in the part", everySystem, "web", false, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			config := "name: Fixture\nid: dev.nsgo.install\nversion: 1.2.3\nrelease: { github: fixture/example }\nbuild:\n  " + c.build + "\n"
			if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte(config), 0o644); err != nil {
				t.Fatal(err)
			}
			p, err := load(dir)
			if err != nil {
				t.Fatal(err)
			}
			fs := flag.NewFlagSet("build", flag.ContinueOnError)
			release := bindReleaseFlags(fs)
			if err := fs.Parse([]string{"-target", c.target}); err != nil {
				t.Fatal(err)
			}
			release.apply(p)
			targets, err := expandTargets(p.Build.Targets)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.writeInstallScripts(t.Context(), targets); err != nil {
				t.Fatal(err)
			}
			sh, err := os.ReadFile(filepath.Join(p.releaseDir(), "install.sh"))
			if want := c.macOS || c.linux; want != (err == nil) {
				t.Fatalf("install.sh: %v, want it written: %v", err, want)
			}
			if _, err := os.Stat(filepath.Join(p.releaseDir(), "install.ps1")); c.windows != (err == nil) {
				t.Errorf("install.ps1: %v, want it written: %v", err, c.windows)
			}
			if sh == nil {
				return
			}
			// install.sh tests whether the release has a macOS, a Linux and a Windows package, in this order.
			var got []bool
			for _, flag := range regexp.MustCompile(`\[ "([01])" !?= 1 \]`).FindAllStringSubmatch(string(sh), -1) {
				got = append(got, flag[1] == "1")
			}
			if want := []bool{c.macOS, c.linux, c.windows}; !slices.Equal(got, want) {
				t.Errorf("install.sh has macOS, Linux and Windows packages: %v, want %v", got, want)
			}
		})
	}
}
