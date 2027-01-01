package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlatpakBundleAndBuilderManifest(t *testing.T) {
	dir := t.TempDir()
	if out := os.Getenv("NSGO_FLATPAK_APP_FIXTURE_DIR"); out != "" {
		dir = out
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p := &project{Dir: dir, Name: "fixture", ID: "dev.nsgo.BundleFixture", Version: "1.0.0"}
	p.Build.Output = filepath.Join(dir, "out")
	p.Updates.Channel = channelStore
	stage := filepath.Join(dir, "stage")
	if err := os.MkdirAll(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"fixture":  "#!/bin/sh\nprintf 'NSGo bundle payload\\n'\n",
		"data.txt": "independent payload",
	} {
		if err := os.WriteFile(filepath.Join(stage, name), []byte(data), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeLinuxIcon(p, stage); err != nil {
		t.Fatal(err)
	}
	archive, err := buildLinuxArchive(t.Context(), p, stage, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile(filepath.Join(stage, p.ID+".desktop"))
	if err != nil || !strings.Contains(string(entry), "Categories=Utility;\n") {
		t.Fatalf("store category fallback: %q %v", entry, err)
	}
	bundle, err := buildFlatpakBundle(t.Context(), p, stage, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"flatpak\x00", "org.gnome.Platform/x86_64/51", "app/dev.nsgo.BundleFixture/x86_64/stable", "independent payload",
		"Exec=\"fixture\"\n"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("bundle lacks %q", want)
		}
	}
	// Flatpak puts flatpak run before Exec on installing, so one that has it already would start flatpak in the sandbox.
	if strings.Contains(string(data), "flatpak run") {
		t.Error("the bundle's exports start flatpak run themselves")
	}
	if err := p.releaseAssets(archive, bundle); err != nil {
		t.Fatal(err)
	}
	if err := p.writeFlatpakManifest([]string{"linux_x64"}); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".flatpak", ".flatpak.sha256", ".tar.gz", ".tar.gz.sha256"} {
		if _, err := os.Stat(filepath.Join(p.releaseDir(), p.releaseName("linux_x64", suffix))); err != nil {
			t.Error(err)
		}
	}
	entries, err := linuxDirEntries(p, stage)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if isLinuxPackage(entry.name) {
			t.Errorf("nested package %s", entry.name)
		}
	}
}

// TestFlatpakBusActivation checks what a Flatpak of an activatable app exports: linux.share's D-Bus service, starting the app's command, beside an entry with its keys, or, without a service that starts the app, neither.
func TestFlatpakBusActivation(t *testing.T) {
	const exported = "[D-BUS Service]\nName=dev.example.termapp\nExec=\"TermApp\" --dbus-activated\n"
	for _, tt := range []struct{ name, service, want string }{
		{"the link in /usr/bin", "[D-BUS Service]\nName=dev.example.termapp\nExec=/usr/bin/termapp --dbus-activated\nSystemdService=termapp.service\n", exported},
		{"the file in /opt", "# starts the app\n[D-BUS Service]\nExec = \"/opt/termapp/TermApp\" --dbus-activated\nName = dev.example.termapp\n", exported},
		{"no service", "", ""},
		{"another program", "[D-BUS Service]\nName=dev.example.termapp\nExec=/usr/bin/termapp-daemon\n", ""},
		{"another name", "[D-BUS Service]\nName=dev.example.other\nExec=/usr/bin/termapp\n", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			p := busActivatedProject(dir)
			p.Build.Output = filepath.Join(dir, "out")
			p.Updates.Channel = channelStore
			if tt.service != "" {
				p.Linux.Share = filepath.Join(dir, "share")
				writeFiles(t, p.Linux.Share, map[string]string{"dbus-1/services/" + p.ID + ".service": tt.service})
			}
			stage := filepath.Join(dir, "stage")
			writeFiles(t, stage, map[string]string{p.Name: "#!/bin/sh\n"})
			if err := writeLinuxIcon(p, stage); err != nil {
				t.Fatal(err)
			}
			archive, err := buildLinuxArchive(t.Context(), p, stage, "amd64")
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(archive)
			if err != nil {
				t.Fatal(err)
			}
			files := tarFiles(t, data)
			if got := files["termapp/"+p.ID+".service"]; got != tt.want {
				t.Errorf("the archive's service is %q, want %q", got, tt.want)
			}
			bundle, err := buildFlatpakBundle(t.Context(), p, stage, "amd64")
			if err != nil {
				t.Fatal(err)
			}
			if data, err = os.ReadFile(bundle); err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(data), exported); got != (tt.want != "") {
				t.Errorf("the bundle holds the service: %v", got)
			}
			for _, key := range []string{"DBusActivatable=true", "Implements=org.freedesktop.Terminal1;"} {
				for name, entry := range map[string]string{"archive": files["termapp/"+p.ID+".desktop"], "bundle": string(data)} {
					if got := strings.Contains(entry, "\n"+key+"\n"); got != (tt.want != "") {
						t.Errorf("the %s's entry has %s: %v", name, key, got)
					}
				}
			}
			installFlatpak(t, p, bundle, tt.want != "")
			if err := p.releaseAssets(archive, bundle); err != nil {
				t.Fatal(err)
			}
			if err := p.writeFlatpakManifest([]string{"linux_x64"}); err != nil {
				t.Fatal(err)
			}
			manifest, err := os.ReadFile(filepath.Join(p.releaseDir(), "flatpak", p.ID+".yml"))
			if err != nil {
				t.Fatal(err)
			}
			if want := "install -Dm644 dev.example.termapp.service /app/share/dbus-1/services/dev.example.termapp.service"; !strings.Contains(string(manifest), want) {
				t.Errorf("the manifest lacks %q", want)
			}
		})
	}
}

// installFlatpak installs a bundle with the Flatpak NSGO_FLATPAK names, in an installation of the test's own, and checks the commands Flatpak has the host run: the entry's, and the service's when there is one.
func installFlatpak(t *testing.T, p *project, bundle string, service bool) {
	t.Helper()
	tool := os.Getenv("NSGO_FLATPAK")
	if tool == "" {
		return
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), tool, args...)
		cmd.Env = append(os.Environ(), "FLATPAK_USER_DIR="+dir, "XDG_DATA_HOME="+filepath.Join(dir, "data"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("flatpak %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("install", "--user", "--bundle", "--no-deps", "--noninteractive", bundle)
	exports := filepath.Join(run("info", "--user", "--show-location", p.ID), "export", "share")
	command := "\nExec=/usr/bin/flatpak run --branch=stable --arch=x86_64 --command=TermApp " + p.ID
	want := map[string]string{"applications/" + p.ID + ".desktop": command + "\n"}
	if service {
		want[p.busServicePath()] = command + " --dbus-activated\n"
	}
	for name, line := range want {
		data, err := os.ReadFile(filepath.Join(exports, filepath.FromSlash(name)))
		if err != nil {
			t.Error(err)
		} else if !strings.Contains(string(data), line) {
			t.Errorf("%s lacks %q:\n%s", name, line, data)
		}
	}
}
