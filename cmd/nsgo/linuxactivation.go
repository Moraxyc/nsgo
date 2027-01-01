package main

import (
	"slices"
	"strings"
)

// D-Bus activation: with DBusActivatable=true in its desktop entry, a
// desktop starts an app through a D-Bus service named after its ID and
// ignores Exec, so an entry without that service starts nothing. The Debian
// and Arch packages install linux.share's. Nothing that integrates an
// AppImage installs one, whose Exec would have to name wherever the user
// keeps the file. A Flatpak exports linux.share's where it starts the app
// (flatpakBusService).

// busActivationKeys are the keys of linux.desktop that ask for the app's
// D-Bus service, which the desktop entry of a package without one goes
// without. Implements names interfaces to call on that same service, as the
// Desktop Entry Specification has an interface require DBusActivatable; an
// app that is not activatable means something of its own by it and keeps it.
func (p *project) busActivationKeys() []string {
	// GLib reads 1 as true too.
	if v := strings.TrimSpace(p.Linux.Desktop["DBusActivatable"]); v != "true" && v != "1" {
		return nil
	}
	keys := []string{"DBusActivatable"}
	if _, ok := p.Linux.Desktop["Implements"]; ok {
		keys = append(keys, "Implements")
	}
	return keys
}

// withoutDesktopKeys is a desktop entry without keys in its main group.
func withoutDesktopKeys(entry []byte, keys []string) []byte {
	var out strings.Builder
	inEntry := true
	for line := range strings.Lines(string(entry)) {
		if strings.HasPrefix(line, "[") {
			inEntry = line == "[Desktop Entry]\n"
		}
		if key, _, ok := strings.Cut(line, "="); inEntry && ok && slices.Contains(keys, key) {
			continue
		}
		out.WriteString(line)
	}
	return []byte(out.String())
}

// flatpakBusService is the D-Bus service a Flatpak exports: linux.share's
// dbus-1/services/<id>.service, with Exec starting the app's command in the
// sandbox in place of the path the Debian and Arch packages install. Flatpak
// puts flatpak run before it on installing, as it does for the desktop
// entry, but would keep a SystemdService naming a unit no Flatpak has, so
// the service holds its name and Exec alone. found reports whether
// linux.share has the file; service is nil when it does not, or when the
// file has another name in it or starts something else than the app, which
// the sandbox does not have.
func (p *project) flatpakBusService() (service []byte, found bool, err error) {
	share, err := p.linuxShareFiles()
	if err != nil {
		return nil, false, err
	}
	i := slices.IndexFunc(share, func(e linuxPackageEntry) bool { return e.name == "usr/share/"+p.busServicePath() })
	if i < 0 {
		return nil, false, nil
	}
	var name, command string
	inService := false
	for line := range strings.Lines(string(share[i].data)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inService = line == "[D-BUS Service]"
		}
		if key, value, ok := strings.Cut(line, "="); inService && ok {
			switch strings.TrimSpace(key) {
			case "Name":
				name = strings.TrimSpace(value)
			case "Exec":
				command = strings.TrimSpace(value)
			}
		}
	}
	if name != p.ID {
		return nil, true, nil
	}
	slug, stem := p.packageSlug(), p.outputStem()
	for _, program := range []string{"/usr/bin/" + slug, "/opt/" + slug + "/" + stem, slug, stem} {
		for _, quote := range []string{"", `"`, "'"} {
			args, ok := strings.CutPrefix(command, quote+program+quote)
			if !ok || args != "" && args[0] != ' ' {
				continue
			}
			quoted := desktopString(`"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`).Replace(stem) + `"`)
			return []byte("[D-BUS Service]\nName=" + p.ID + "\nExec=" + quoted + args + "\n"), true, nil
		}
	}
	return nil, true, nil
}

// busServicePath is the app's D-Bus service in linux.share.
func (p *project) busServicePath() string { return "dbus-1/services/" + p.ID + ".service" }
