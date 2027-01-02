---
title: Publishing and updates
description: Publish on GitHub and itch.io, and let apps update themselves through channels and phased rollouts.
group: Build and release
order: 86
---

## Publish on GitHub

A desktop build writes `install.sh` and `install.ps1` into `dist/releases`, which install from the GitHub repository in `release.github`, or the Git remote `origin`. Upload the release's files:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Users then install or update with one line, which the build prints:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

The scripts check checksums, then use the disk image, the Linux package manager or the silent Windows installer. `HELLO_VERSION=1.1.0` (your app's name in capitals) picks a release. The scripts cover every desktop system in `build.targets`, so when several machines each build some of them with `-target`, upload the scripts from any one.

## Publish on itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

With `BUTLER_API_KEY` set, build and upload:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

After the first web upload, set the game type to HTML on itch.io ([Butler](https://itch.io/docs/butler/pushing.html)).

## Updates

`updates` makes the app update itself, in each platform's way:

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # the public key nsgo keygen prints
  # channel: store                    # direct, store, steam or none; direct by default with a key, none without
  # feed: https://example.com/hello/  # where the release manifest and installers are; by default the latest GitHub release
  # mirrors: [https://mirror.example/]  # tried before the feed on Linux, Windows, macOS and Android
  # automatic: false                  # check only when asked; true by default
  # automatic_downloads: true          # download updates on their own; false by default
  # interval: 6h                      # how long automatic checks leave between them, 5m at least; a day by default
  # legacy_appcasts: false            # stop writing the appcasts apps built with NSGo 0.6 update through; true by default
```

1. Run `nsgo keygen`, or `nsgo keygen -hybrid` for a post-quantum ML-DSA-65 and Ed25519 pair. Commit the public key as `updates.key`; keep the secret one in `NSGO_UPDATES_KEY` where releases build, such as a CI secret.
2. With `NSGO_UPDATES_KEY`, each direct build signs its installers and writes `nsgo-update.yaml`, one signed manifest of every target's packages, which Linux, Windows, macOS and Android read, and `appcast-<target>.xml`, the feed copies built with NSGo 0.6 update through; set `legacy_appcasts: false` once your users have moved. Upload them with the installers. Replacing an installer or APK removes that target's old feeds and checksums. Windows channels share a setup file, so build separate streams in separate output directories.
3. `-release-notes notes.md` adds [release notes](#release-notes), which the update prompt shows.

| Platform | How it updates |
| --- | --- |
| macOS | The app downloads and verifies the new disk image, checks that the app in it is signed by the same team, and replaces itself as it quits; the app menu gets Check for Updates…. An app it cannot replace, such as one in a folder the user cannot write, opens the release's page |
| Windows | The app downloads and verifies the new setup, then runs it silently as it restarts; a portable copy replaces its executable |
| Linux, Android | The app downloads and verifies the package, then installs it with the user's consent |
| iOS | The App Store updates it |
| Web | `updater.Check` offers to reload a new version |

### Check a direct release

Before merging feeds or uploading files, verify one `direct` release offline. The check uses `updates.key` to verify installer signatures and the signature of `nsgo-update.yaml`, and checks URLs, sizes and SHA-256 checksums. Missing or unsigned updates fail the check.

With `-json`, even invalid flags or project settings produce a report on stdout with `passed: false` and `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Use the same overrides as `nsgo build`, including `-name`, `-id`, `-output` and `-release-channel` if set. By default the check covers the appcast targets in `build.targets`. Every explicit `-target` is required unless the same command excludes its system with `-skip-installers`. The report lists skipped targets under `skipped`. An empty selection fails. `-previous-build` requires a newer build number or, for unnumbered builds, a newer version.

Pass the build's `-phased-rollout` to check the interval. Use `-phased-rollout 0` to require an immediate release to everyone. `-manifest feed/nsgo-update.yaml` checks the release in a [feed](#feeds-of-several-release-channels) instead of its own manifest.

### Sign packages built elsewhere

`nsgo sign updates` writes and signs `nsgo-update.yaml` for packages `nsgo build` did not make, such as a Nix build's, with the keys in `NSGO_UPDATES_KEY`:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -app dev.example.hello -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Keep the packages in the manifest's folder: it lists them by relative paths, so a mirror of the folder serves everything.
- The file name gives each package's kind; name it after the target when it does not: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` or `apk`.
- A manifest already at `-o` is the base: a listed target replaces its packages, and another manifest given as an argument adds its targets, as machines that built different targets need.
- `-patch-from previous/nsgo-update.yaml` names an earlier release's manifest, beside its packages: for each AppImage, portable executable and APK it writes a patch from that release's package beside this one's (`PACKAGE.from-VERSION.patch`) and lists it. Upload the patches with the packages: a copy installed from that package downloads only the patch, and any other copy the whole package.
- `NSGO_UPDATES_KEY` may hold several secret keys separated by spaces, and each signs. Running the command again with another key adds its signature, for rotating keys or moving to a hybrid one.
- `-app` names the app's `id`, which `nsgo build` writes on its own: the app refuses a manifest naming another app, so one key can sign several apps' releases. Manifests of different apps neither merge nor join one feed.

For an executable your desktop app manages, sign a separate manifest with a distinct component ID. Give the kind explicitly, even for a Windows executable.

```sh
nsgo sign updates -o helper.yaml -app dev.example.helper -version 1.2.0 macos_arm64:binary=helper-mac linux_x64:binary=helper-linux windows_x64:binary=helper.exe
```

Fetch the manifest from a trusted HTTPS location. In `github.com/nsgo-dev/nsgo/updater/component`, set `Request.App`, `Version` and `Target` to the exact component, release and platform you expect, and `ManifestURL` to that location. Call `request.Verify(data, key)` with a trusted `updatekey.PublicKey`, then `binary.Download(ctx, dir)` with a private component directory. The returned file has passed size and SHA-256 checks. Your app sets permissions, tests compatibility, switches executables and handles rollback. This leaves the desktop installer alone.

To offer another app of yours, such as a companion, read that app's own update manifest. Set `component.App`'s `ID` to its `id`, `Target` to this computer's, `Kinds` to the installers you can open, the preferred first, such as `deb` and `appimage`, and `ManifestURL` to its feed. `app.Newest(data, key)` selects the newest release's installer, `installer.Download(ctx, dir, progress)` stages and checks it, and `cx.OpenFile` hands it to the system.

### Feeds of several release channels

Release channels are building blocks: NSGo names none but the default stream and does not decide where they are hosted. `nsgo sign feed` merges release manifests into one signed feed that lists each channel's newest release, so you can keep one feed for every channel, or one per channel, on any host:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- A release of the same channel and build replaces the feed's. Each channel keeps its newest release, or its N newest with `-keep N`, and drops older ones. Users are offered only the newest.
- A feed already at `-o` is the base. Every manifest must be signed by a key in `NSGO_UPDATES_KEY`, which signs the result.
- `MANIFEST=URL` says where that manifest is served, so its packages download from there when they are not beside the feed.

Linux, Windows, macOS and Android read the feed at `nsgo-update.yaml` under `updates.feed`, taking the newest release on the user's channel or the default stream. Which channels exist, and which include which, is the app's to [configure](#configuring-at-run-time).

One layout on GitHub, as an example: keep the feed beside the latest stable release, which `releases/latest/download/` serves, and point to prerelease packages by absolute URL.

```sh
# A beta, published as a prerelease: add it to the latest stable release's feed.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# A stable release: carry the previous feed into the new release's manifest before uploading it.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Release notes

Release notes are Markdown. Give the default notes, which every language without its own shows, then each translation with its [language tag](../localization.md), such as `zh-Hans`:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Notes up to 4 KB stay in `nsgo-update.yaml`. Longer ones go into `nsgo-update-notes-<version>.<language>.md` beside it, which the signed manifest pins: upload them with it. Each language's notes may be up to 64 KB.
- `nsgo sign updates` takes the same `-release-notes`.
- A feed that keeps earlier releases (`nsgo sign feed -keep N`) keeps their notes, so a user several releases behind sees what changed in each.
- The update window shows each release's notes since the user's version, as scrollable Markdown in the language the app shows (falling back one subtag at a time, such as `zh-Hant-TW` → `zh-Hant` → `zh`, before using the default notes); where no window can open, the alert shows them as plain text.

### Release channels and phased rollouts

- `-release-channel beta` offers a release only to users who opted in with `updater.SetChannel(cx, "beta")`. Maintain a `feed` that merges the channels' items.
- `-phased-rollout 24h` reaches a seventh more of users each day; a manual check gets it at once.

### Mirrors

Linux, Windows, macOS and Android read `nsgo-update.yaml` and its packages through `updates.mirrors` first, each an https prefix put before the full URL, such as `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, then from the feed itself.

- The source that worked last time goes first. A check gives each source a share of its time, and a download that stops on one resumes from the next.
- The manifest's signature and each package's SHA-256 decide what installs, so a mirror can fail but cannot change an update. A manifest older than one the app accepted is refused.
- `updater.SetMirrors(cx, list)` replaces the list, such as with sources the user chose; `nil` restores `nsgo.yaml`'s. `updater.Mirrors(cx)` reports it.
- `updatehttp.Use(client)`, from `github.com/nsgo-dev/nsgo/updater/updatehttp`, sends these requests through the app's own `*http.Client`, such as one with the user's proxy. Only then does the app link `net/http`.

### Channels

The channel decides who updates the app. `-channel` overrides `updates.channel`:

| Channel | For | Updates |
| --- | --- | --- |
| `direct` | GitHub, your website, Homebrew and winget | The app updates itself |
| `store` | App stores and Flathub | The store does ([store packages](stores.md)) |
| `steam` | Steam | Steam does ([depots](stores.md#steam-depots)) |
| `none` | Linux distributions and repackagers | Nothing |

Never upload a direct build to a store. Direct releases also write a Homebrew cask and a winget manifest into `dist/releases`. An app installed by a store, Flatpak, Nix, Scoop or TestFlight leaves updates to it.

### Linux copies

On Linux the app looks at where its copy came from as it starts, and by default updates only what NSGo shipped:

| Copy | By default |
| --- | --- |
| An AppImage in a folder the user can write | Replaces itself |
| A `.deb` or Arch package `nsgo build` made for `direct` | Installs the next one through apt (else dpkg) or pacman, or offers the page where no polkit agent can ask for the password |
| An executable nothing installed, or a read-only AppImage | Offers the release's page |
| Any other package: a distribution's, a PPA's or the AUR's, rpm, Nix, Guix, Homebrew, Flatpak or Snap | Leaves it to its package manager |

`nsgo build` marks its direct packages in their metadata (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), which a package rebuilt from the release's files does not carry, so packagers change nothing. To decide yourself, set a policy before `nsgo.Run`:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // update AUR builds too
	}
	return updater.DefaultPolicy(o)
}})
```

It returns `ActionPackage`, `ActionReplace`, `ActionPage` or `ActionNone`: install the package, replace the AppImage, offer the page, or leave the copy alone.

### Windows copies

On Windows, a copy in the folder the setup installed it in runs the next release's setup, which installs quietly and starts the app again once the app's `OnQuitRequest` handlers let it quit; one that cancels keeps the app running, and the setup installs when the app next quits. `windows.portable: true` also releases the app's executable alone, `<name>-<version>-windows-<arch>.exe`, for users who run it where they put it:

| Copy | By default |
| --- | --- |
| Installed by the setup, run by the user or by winget | Runs the next setup |
| The portable executable, in a folder the user can write | Replaces itself, keeping the old one as `<name>.exe.old` until the next launch |
| Either, in a folder the user cannot write | Offers the release's page |
| Installed by Scoop or an MSIX package, or by winget as a portable package | Leaves it to them |

The portable executable carries its license notices inside, so its package must hold nothing else: no resources, libraries, commands or `windows.command_line`. `updater.Origin` reports the setup as `Manager: "setup"` and a portable copy as `OriginPortable`, and the same `Policy` decides. `Manager` is `"winget"` where the manifest NSGo writes ran the setup, or winget installed a portable package, and `"Scoop"` or `"MSIX"` for theirs. On macOS, the app a Homebrew cask installed is an `OriginBundle` with `Manager: "Homebrew"`, which replaces itself as any other does, since the cask says `auto_updates true`.

### Checking from the app

- `updater.Check(cx)` checks now, as the menu item does; `updater.CheckInBackground(cx)` speaks only when there is something new; `updater.CheckDaily(cx)` at most once a day.
- `updater.Status(cx)` follows the state, including download progress on Linux, Windows, macOS and Android. `Checking` is true while a check runs, so a button can show it: `ui.Button{Busy: func() bool { return updater.Status(cx).Checking }}`.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` and `updater.SetChannel` keep the user's choices.
- With automatic downloads, `updates.automatic_downloads`, a check in the background downloads a new version without asking: Linux, Windows and macOS install it when the app quits, and Android offers it once it is downloaded. Turning automatic downloads off before quitting leaves the downloaded update staged instead of installing it on quit.
- `updater.CapabilityOf(cx)` says how this copy updates, and on Linux, Windows and macOS where it came from (`Origin`), without a network request.

Development builds never update.

### Your own update UI

`updater.Check` shows NSGo's update window (an alert where no window can open). To show your own, use the same steps it does:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// Show u.Version, and u.Releases' notes: every release since the running one.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // this copy cannot install it itself
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // or updater.Install(cx, nil) to restart now
		}
	})
})
```

- `Find`'s `true` checks as automatic checks do, phased rollouts included. It also finds a version the user skipped in NSGo's window: say nothing about `updater.Status(cx).Skipped`.
- Each release's `Notes` are Markdown in the language the app shows, else the default ones. Notes kept in a file beside the manifest have an empty `Markdown` until `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` reads them. Show them with `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` follows the download (`Phase`, `Loaded`, `Total`) until the update is ready (`PhaseReady`). `Download` fails with `updater.ErrGone` when every source answers 404 or 410, as when a newer release replaced the package: call `Find` again.
- `Install` installs now and restarts. `InstallOnQuit` installs once the app quits, on Linux, Windows and macOS; Android's installer asks the user, so use `Install` there.

### Configuring at run time

`updater.Configure`, before `nsgo.Run`, replaces what `nsgo build` takes from `nsgo.yaml`'s `updates`, for apps built another way, such as with `go build` or Nix, or that decide as they start:

```go
updater.Configure(updater.Config{
	Version:  version, // as your build sets it
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Each field set replaces `nsgo.yaml`'s; a zero field keeps it. `Mirrors`, `Target` and `Policy` are there too.
- A build `nsgo build` did not make updates itself once it names a feed; `nsgo dev` never checks.
- `Feeds` gives a channel its own manifest, and `Channels` says which channels a channel also takes. A channel it does not name takes its own and the default stream's.
- Linux, Windows, macOS and Android read it.
