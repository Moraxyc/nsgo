package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLinuxDesktopExtraKeysAcrossAllFormats(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": `name: TermApp
id: dev.example.termapp
version: 1.0.0
url_schemes: [termapp]
file_types:
  - name: Session
    extensions: [tsess]
linux:
  categories: [System, TerminalEmulator]
  desktop:
    X-TerminalArgExec: "-e"
    X-TerminalArgDir: "--working-directory="
    Implements: org.freedesktop.Terminal1
    Keywords: "terminal;shell;"
    DBusActivatable: true
    GenericName: Terminal Emulator
    GenericName[zh_CN]: 终端模拟器
    X-Escaped: 'a\b'
`,
		"locales/en.yaml":      "appName: TermApp\n",
		"locales/zh-Hans.yaml": "appName: 终端应用\n",
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}

	stage := t.TempDir()
	writeFiles(t, stage, map[string]string{p.Name: "binary"})
	if err := writeLinuxIcon(p, stage); err != nil {
		t.Fatal(err)
	}
	stagedBytes, err := os.ReadFile(filepath.Join(stage, p.ID+".desktop"))
	if err != nil {
		t.Fatal(err)
	}
	staged := string(stagedBytes)

	// Extra keys must appear in deterministic sorted order and preserve existing
	// NSGo-managed fields (localized Name, MimeType with URL schemes, Categories).
	wantExtraBlock := strings.Join([]string{
		"DBusActivatable=true",
		"GenericName=Terminal Emulator",
		"GenericName[zh_CN]=终端模拟器",
		"Implements=org.freedesktop.Terminal1",
		"Keywords=terminal;shell;",
		`X-Escaped=a\\b`,
		"X-TerminalArgDir=--working-directory=",
		"X-TerminalArgExec=-e",
	}, "\n") + "\n"

	checkDesktop := func(label, content, wantExecLine string) {
		t.Helper()
		for _, want := range []string{
			"Type=Application\n",
			"Name=TermApp\n",
			"Name[zh_CN]=终端应用\n",
			wantExecLine + "\n",
			"Icon=dev.example.termapp\n",
			"Terminal=false\n",
			"MimeType=application/x-dev.example.termapp.tsess;x-scheme-handler/termapp;\n",
			"StartupWMClass=dev.example.termapp\n",
			"Categories=System;TerminalEmulator;\n",
			wantExtraBlock,
		} {
			if !strings.Contains(content, want) {
				t.Errorf("%s desktop entry missing %q:\n%s", label, want, content)
			}
		}
	}

	// 1. Staged directory (.desktop beside executable)
	checkDesktop("staged", staged, `Exec="TermApp" %U`)

	// Repeat rendering to verify deterministic output across builds.
	again, err := p.linuxDesktopEntry(p.Name, []string{"application/x-dev.example.termapp.tsess"})
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != staged {
		t.Errorf("repeated render differed:\ngot:\n%s\nwant:\n%s", again, staged)
	}

	// 2. Debian (.deb) and 3. Arch (.pkg.tar.gz)
	files, err := linuxPackageFiles(p, stage)
	if err != nil {
		t.Fatal(err)
	}
	deb, err := debPackage(p, files, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	debData := tarFiles(t, arMembers(t, deb)["data.tar.gz"])
	debDesktop := debData["./usr/share/applications/"+p.ID+".desktop"]
	checkDesktop("deb", debDesktop, `Exec="/opt/termapp/TermApp" %U`)

	arch, err := archPackage(p, files, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	archData := tarFiles(t, arch)
	archDesktop := archData["usr/share/applications/"+p.ID+".desktop"]
	checkDesktop("arch", archDesktop, `Exec="/opt/termapp/TermApp" %U`)
	if debDesktop != archDesktop {
		t.Errorf("deb and arch desktop entries differ:\ndeb:\n%s\narch:\n%s", debDesktop, archDesktop)
	}

	// 4. AppImage AppDir
	appEntries, err := appDirEntries(p, stage)
	if err != nil {
		t.Fatal(err)
	}
	var appDesktop string
	var appDesktopLink string
	for _, e := range appEntries {
		if e.name == p.ID+".desktop" {
			appDesktop = string(e.data)
		}
		if e.name == "usr/share/applications/"+p.ID+".desktop" {
			appDesktopLink = e.link
		}
	}
	// An AppImage, and a Flatpak of an app that ships none, has no D-Bus service, so its entry is the staged one without the keys that ask for one.
	withoutBus := strings.NewReplacer("DBusActivatable=true\n", "", "Implements=org.freedesktop.Terminal1\n", "").Replace(staged)
	if appDesktop != withoutBus {
		t.Errorf("appimage desktop entry:\n%s\nwant:\n%s", appDesktop, withoutBus)
	}
	if appDesktopLink != "../../../"+p.ID+".desktop" {
		t.Errorf("appimage desktop symlink = %q, want ../../../%s.desktop", appDesktopLink, p.ID)
	}

	// 5. Flatpak archive and 6. Flatpak bundle
	archive, err := buildLinuxArchive(t.Context(), p, stage, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	archiveBytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	archiveFiles := tarFiles(t, archiveBytes)
	if got := archiveFiles["termapp/"+p.ID+".desktop"]; got != withoutBus {
		t.Errorf("flatpak archive desktop entry:\n%s\nwant:\n%s", got, withoutBus)
	}

	bundle, err := buildFlatpakBundle(t.Context(), p, stage, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	bundleBytes, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bundleBytes), withoutBus) || strings.Contains(string(bundleBytes), "DBusActivatable") {
		t.Errorf("flatpak bundle does not hold the archive's desktop entry")
	}

	// Validate with desktop-file-validate when installed on the host.
	if validate, err := exec.LookPath("desktop-file-validate"); err == nil {
		for _, tc := range []struct {
			name    string
			content string
		}{
			{"staged", staged},
			{"deb", debDesktop},
			{"without-bus-activation", withoutBus},
		} {
			path := filepath.Join(t.TempDir(), p.ID+".desktop")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.CommandContext(t.Context(), validate, path).CombinedOutput(); err != nil || len(out) > 0 {
				t.Errorf("%s desktop-file-validate: %v\n%s\n%s", tc.name, err, out, tc.content)
			}
		}
	}
}

func TestLinuxDesktopFlatpakCategoryFallbackWithExtraKeys(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": `name: Plain
id: dev.example.plain
version: 1.0.0
linux:
  desktop:
    X-TerminalArgExec: "-e"
shortcuts:
  - { id: new, title: New, link: "plain://new" }
`,
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	writeFiles(t, stage, map[string]string{p.Name: "binary"})
	if err := writeLinuxIcon(p, stage); err != nil {
		t.Fatal(err)
	}
	if _, err := buildLinuxArchive(t.Context(), p, stage, "amd64"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(stage, p.ID+".desktop"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"X-TerminalArgExec=-e\n",
		"Categories=Utility;\n",
	} {
		// In the entry's own group, before the shortcut's.
		if entry, _, _ := strings.Cut(string(got), "\n[Desktop Action "); !strings.Contains(entry, want) {
			t.Errorf("Flatpak desktop entry missing %q:\n%s", want, got)
		}
	}
}

func TestLinuxDesktopWriteRefusesInvalidConfigWithoutWritingFile(t *testing.T) {
	stage := t.TempDir()
	p := &project{Name: "App", ID: "dev.example.broken", Version: "1.0.0"}
	p.Linux.Desktop = map[string]string{"Exec": "evil"}

	if err := writeLinuxIcon(p, stage); err == nil || !strings.Contains(err.Error(), "managed by NSGo") {
		t.Fatalf("writeLinuxIcon() = %v, want managed by NSGo", err)
	}
	if _, err := os.Stat(filepath.Join(stage, p.ID+".desktop")); !os.IsNotExist(err) {
		t.Errorf("writeLinuxIcon wrote a broken .desktop file on validation failure")
	}

	writeFiles(t, stage, map[string]string{p.Name: "binary"})
	if _, err := linuxPackageFiles(p, stage); err == nil || !strings.Contains(err.Error(), "managed by NSGo") {
		t.Fatalf("linuxPackageFiles() = %v, want managed by NSGo", err)
	}
}

// busActivatedProject is an app that its Debian and Arch packages let the session bus start.
func busActivatedProject(dir string) *project {
	p := &project{Dir: dir, Name: "TermApp", ID: "dev.example.termapp", Version: "1.0.0"}
	p.Linux.Desktop = map[string]string{
		"DBusActivatable":  "true",
		"Implements":       "org.freedesktop.Terminal1;",
		"X-TerminalArgDir": "--working-directory=",
	}
	return p
}

// appImageDesktop is the desktop entry of the AppImage of the Linux package in dir.
func appImageDesktop(t *testing.T, p *project, dir string) string {
	t.Helper()
	entries, err := appDirEntries(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.name == p.ID+".desktop" {
			return string(e.data)
		}
	}
	t.Fatal("the AppImage has no desktop entry")
	return ""
}

// TestAppImageLeavesOutBusActivation checks that an AppImage, for which no desktop installs a D-Bus service, asks for no activation, while the packages that install one keep linux.desktop whole.
func TestAppImageLeavesOutBusActivation(t *testing.T) {
	for _, tt := range []struct {
		name, activatable string
		leftOut           []string
	}{
		{"activatable", "true", []string{"DBusActivatable", "Implements"}},
		{"activatable as GLib also reads it", "1", []string{"DBusActivatable", "Implements"}},
		{"not activatable", "false", nil},
		{"unset", "", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			p := busActivatedProject(dir)
			p.Linux.Desktop["DBusActivatable"] = tt.activatable
			if tt.activatable == "" {
				delete(p.Linux.Desktop, "DBusActivatable")
			}
			writeFiles(t, dir, map[string]string{p.Name: "binary"})
			if err := writeLinuxIcon(p, dir); err != nil {
				t.Fatal(err)
			}
			staged, err := os.ReadFile(filepath.Join(dir, p.ID+".desktop"))
			if err != nil {
				t.Fatal(err)
			}
			want := string(staged)
			for _, key := range tt.leftOut {
				want = strings.Replace(want, key+"="+p.Linux.Desktop[key]+"\n", "", 1)
			}
			if got := appImageDesktop(t, p, dir); got != want {
				t.Errorf("the AppImage's entry is:\n%s\nwant:\n%s", got, want)
			}
			if got := p.busActivationKeys(); !slices.Equal(got, tt.leftOut) {
				t.Errorf("the build names %q as left out, want %q", got, tt.leftOut)
			}

			files, err := linuxPackageFiles(p, dir)
			if err != nil {
				t.Fatal(err)
			}
			deb, err := debPackage(p, files, "amd64")
			if err != nil {
				t.Fatal(err)
			}
			arch, err := archPackage(p, files, "amd64")
			if err != nil {
				t.Fatal(err)
			}
			for name, entry := range map[string]string{
				"deb":  tarFiles(t, arMembers(t, deb)["data.tar.gz"])["./usr/share/applications/"+p.ID+".desktop"],
				"Arch": tarFiles(t, arch)["usr/share/applications/"+p.ID+".desktop"],
			} {
				for key, value := range p.Linux.Desktop {
					if !strings.Contains(entry, "\n"+key+"="+value+"\n") {
						t.Errorf("the %s package's entry lacks %s:\n%s", name, key, entry)
					}
				}
			}
		})
	}
}
