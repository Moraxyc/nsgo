//go:build linux && !android

package linux

import (
	"os"
	"path/filepath"
	"testing"
)

// A Flatpak's own permissions say whether it sees the host's autostart folder:
// without them a folder of that name is the sandbox's own (#5666).
func TestFlatpakLoginEntryNeedsPermission(t *testing.T) {
	const entry = "/home/a/.config/autostart/dev.nsgo.app.desktop"
	for _, c := range []struct {
		grants     []string
		hostConfig string
		want       string
	}{
		{nil, "", ""},
		{[]string{"xdg-download", "xdg-config/fontconfig:ro", "/home/a/.conf", "!home", "!xdg-config/autostart:reset"}, "", ""},
		{[]string{"xdg-config/autostart:ro"}, "", entry},
		{[]string{"xdg-config:ro"}, "", entry},
		{[]string{"home:ro"}, "", entry},
		{[]string{"host"}, "", entry},
		{[]string{"~/.config/autostart:ro"}, "", entry},
		{[]string{"/home/a/.config"}, "", entry},
		{[]string{"xdg-config/autostart:ro"}, "/home/a/conf", "/home/a/conf/autostart/dev.nsgo.app.desktop"},
	} {
		if got := flatpakLoginEntry(flatpakInfo{appID: "dev.nsgo.app", filesystems: c.grants}, c.hostConfig, "/home/a"); got != c.want {
			t.Errorf("%q with host config %q: got %q, want %q", c.grants, c.hostConfig, got, c.want)
		}
	}
}

func TestReadLoginEntryFollowsOutsideChanges(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "autostart")
	path := filepath.Join(dir, "dev.nsgo.app.desktop")
	check := func(what string, enabled, visible bool) {
		t.Helper()
		if e, v := readLoginEntry(path); e != enabled || v != visible {
			t.Errorf("%s: enabled %v visible %v, want %v %v", what, e, v, enabled, visible)
		}
	}
	check("no folder", false, false)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	check("no entry", false, true)
	// As xdg-desktop-portal writes it.
	const entry = "[Desktop Entry]\nType=Application\nName=App\nX-XDP-Autostart=dev.nsgo.app\nExec=flatpak run --command=app dev.nsgo.app --nsgo-launched-at-login\nX-Flatpak=dev.nsgo.app\n"
	for _, c := range []struct {
		what, data string
		enabled    bool
	}{
		{"the portal's entry", entry, true},
		{"hidden", entry + "Hidden=true\n", false},
		{"turned off in GNOME", entry + "X-GNOME-Autostart-enabled=false\n", false},
		{"another group's key", entry + "[Desktop Action x]\nHidden=true\n", true},
		{"no entry in it", "", false},
	} {
		if err := os.WriteFile(path, []byte(c.data), 0o600); err != nil {
			t.Fatal(err)
		}
		check(c.what, c.enabled, true)
	}
}
