package main

import (
	"fmt"
	"slices"
	"strings"
)

// apparmorProfilePath is where the Debian package installs the app's AppArmor profile, named after the app ID as the profile is, so it meets no other package's.
func (p *project) apparmorProfilePath() string { return "etc/apparmor.d/" + p.ID }

// apparmorProfile is the profile the Debian package of an app with web views, or an unscanned one, which it cannot know of, installs; "" for any other. Ubuntu 24.04 and later refuse unprivileged programs the user namespaces WebKitGTK's bubblewrap sandbox needs, and a profile granting userns to the app's own path lifts that for the app and what it starts, confining nothing. The package needs GTK 4.14, whose systems all have an AppArmor that reads abi/4.0 and userns.
func (p *project) apparmorProfile() string {
	if p.coreFeatures != nil && !p.coreFeatures.webView {
		return ""
	}
	path := apparmorPath.Replace("/opt/" + p.packageSlug() + "/" + p.outputStem())
	return fmt.Sprintf(`# WebKitGTK's sandbox, which shows the app's web views, needs user namespaces.
abi <abi/4.0>,
include <tunables/global>

profile %[1]s "%[2]s" flags=(unconfined) {
  userns,

  include if exists <local/%[1]s>
}
`, p.ID, path)
}

// apparmorPath escapes what a quoted path of a profile reads as a pattern or a quote.
var apparmorPath = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `*`, `\*`, `?`, `\?`, `[`, `\[`, `]`, `\]`, `{`, `\{`, `}`, `\}`, `^`, `\^`, `@`, `\@`)

// debApparmor adds the app's AppArmor profile, if it has one, to the files of its Debian package, and returns the lines that load it as the package is installed and unload it before the package goes. Neither fails the package: where AppArmor is off, or the profile does not load, only the web views are missing.
func (p *project) debApparmor(files []linuxPackageEntry) (all []linuxPackageEntry, load, unload string) {
	profile := p.apparmorProfile()
	if profile == "" {
		return files, "", ""
	}
	all = append(slices.Clone(files),
		linuxPackageEntry{name: "etc", mode: 0o755, dir: true},
		linuxPackageEntry{name: "etc/apparmor.d", mode: 0o755, dir: true},
		linuxPackageEntry{name: p.apparmorProfilePath(), data: []byte(profile), mode: 0o644})
	const script = `if %saa-enabled --quiet 2>/dev/null; then
  apparmor_parser %s /%s || true
fi
`
	return all, fmt.Sprintf(script, "", "--replace --skip-read-cache --write-cache", p.apparmorProfilePath()),
		fmt.Sprintf(script, `[ "$1" = remove ] && `, "--remove", p.apparmorProfilePath())
}
