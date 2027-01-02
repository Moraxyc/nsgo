---
title: Installers
description: Disk images, Windows setups and Linux packages, and command-line programs shipped beside the app.
group: Build and release
order: 83
---

## What build writes

For desktop targets, `build` writes installers into `dist/releases`:

| System | Installer |
| --- | --- |
| macOS | A `.dmg` to drag the app into Applications, signed and [notarized](signing.md#notarize) |
| Windows | A `-setup.exe` that installs for the user, with a Start menu shortcut and an uninstaller, [signed](signing.md#sign-windows-packages) when configured |
| Linux | A `.deb`, an Arch `.pkg.tar.gz` that install in `/opt/<slug>`, and an `.AppImage` that runs anywhere |

- `build.installers: false` (or `-installers=false`) skips installers; `build.skip_installers: [macos]` skips one system.
- `linux.packages: [deb, appimage]` writes only those Linux installers; without it the Debian package, the Arch package and the AppImage are all written. `install.sh` installs the `.deb` and Arch package, so a build that writes neither warns and points Linux users at the AppImage.
- The macOS disk image and Windows setup build with Go alone, without mounting or Xcode. The Windows setup speaks the app's languages, and takes `/S` for silent installs and `/D=<folder>` for the folder. It installs in the user's own programs folder, and asks for an administrator only when the user picks a folder their account may not write to, such as one in `Program Files`; a silent install into one fails. With `SOURCE_DATE_EPOCH` set, the same inputs build the same installer.
- The Windows setup neither checks for nor installs the WebView2 Runtime, which web views need and Windows 11 includes. Without it the app starts, and [its web views report `core.ErrWebEngineMissing`](../web-views.md#web-views).
- `nsgo package -from DIR [dir]` builds a macOS `.dmg` or Windows `-setup.exe` from an already-built application directory, such as one built by Nix or plain `go build`, without rebuilding it: `-target` is `macos_arm64`, `macos_x64`, `macos_universal`, `windows_x64` or `windows_arm64` (by default the one `GOOS` and `GOARCH` name), `-o` writes the installer elsewhere than the current directory, and the app's name, ID, version, publisher, background and icons come from `nsgo.yaml` and `-name`, `-id`, `-version` and `-build-number`. For macOS targets, `-from` names an existing `.app` bundle and runs identically on macOS, Linux and Windows with the same Finder window layout, `macos.dmg_background` and `macos.dmg_icon` as `nsgo build`, leaving the bundle and its code signature untouched. For Windows targets, `-exe` names the executable when it is not `<name>.exe`, configured [signing](signing.md#sign-windows-packages) signs a copy of the programs and libraries leaving `DIR` as it was, and a setup written into `DIR` stays out of the next one. `nsgo licenses` writes the notices such a build embeds.
- `nsgo package -target android_arm64 -from DIR [dir]` writes the APK of an Android app built that way (or `android_x64`'s): `DIR` holds the executable, `<name>` unless `-exe` names it, the `lib*.so` libraries it loads and the `THIRD_PARTY_NOTICES.txt` that `nsgo licenses -target android_arm64` writes, and nothing else; the app's resources come from its directory. Build the executable with `GOOS=android` and, when it uses Go's `net`, `-tags nsgo_android_dns`, which `nsgo build` adds itself. `-build-number` is the `versionCode`. The APK is [signed](signing.md) with `sign.keystore`, and unsigned without it, for `apksigner` to sign elsewhere; the same inputs write the same unsigned APK.
- The AppImage needs FUSE and embeds an update locator for AppImageUpdate; upload its `.zsync` beside it. `linux.appimage_update` points it elsewhere.
- When your own packages install one binary under several desktop entries, pass `nsgo.DesktopEntry("name")` (the entry's file name without `.desktop`) so docks, notifications and portals show each run with its own name and icon. The app's ID, storage and single-instance lock stay the same.
- `linux.desktop` adds keys to the desktop entry of every Linux package. With `DBusActivatable: "true"`, desktops start the app through a D-Bus service, which the `.deb` and Arch package install when `linux.share` holds `dbus-1/services/<id>.service`. Nothing installs one for an AppImage, so its entry leaves out `DBusActivatable` and `Implements`, menus start it with `Exec`, and `nsgo build` says so. A store build's Flatpak exports the service when its `Exec` starts `/usr/bin/<slug>`, running the app in the sandbox with the same arguments, and otherwise leaves the keys out too.

## Pictures and metadata

```yaml
macos:
  dmg_background: assets/DMGBackground.png  # the disk image's window, which takes its size in points
  dmg_icon: assets/DMGIcon.png              # the disk image's icon: an .icns or a square PNG
windows:
  installer_icon: assets/Setup.png          # the setup program's icon: an .ico or a square PNG
  uninstaller_icon: assets/Uninstall.png    # the uninstaller's
```

- A `@2x` twin keeps the disk image's background sharp. Leave room for the app's icon a quarter in from the left and Applications a quarter in from the right.
- Linux packages write AppStream metadata from `linux.summary` and `linux.license`, so software centers list the app. Files in `linux.share` install under `/usr/share`, such as shell completions. The `.deb` and Arch package of an app that [authenticates its user](../accounts.md#biometrics) also install a polkit policy. Extra freedesktop Desktop Entry keys in `linux.desktop` are written to every generated `.desktop` file.

## Quit and uninstall on Windows

The setup and the uninstaller ask a running app to quit, as a logout does, so its `OnQuit` and `Cleanup` functions run; one still running after a few seconds is ended. An app that changes the system, such as by hiding the taskbar, can also name the arguments the uninstaller runs it with to put things back:

```yaml
windows:
  before_uninstall: [--restore]  # the uninstaller runs <name>.exe --restore before it removes the app
  remove_on_uninstall: [cache/pages, session.json]
  remove_cache_on_uninstall: [games, WebView2]
```

- The command runs after the app has quit, also when it was not running and with `/S`. Handle the argument in `main` before `nsgo.Run`, then exit.
- The uninstall goes on when the command fails, or ends it after 10 seconds.
- Uninstalling removes the login entry `desktop.SetLaunchAtLogin` made; installing a new version keeps it.
- Uninstalling keeps app data under `%APPDATA%\<id>` and the cache directory under `%LOCALAPPDATA%\<id>`, including the WebView2 folder web views use, by default. To delete specific files or whole directories, list paths relative to `%APPDATA%\<id>` in `windows.remove_on_uninstall` and paths relative to `%LOCALAPPDATA%\<id>` in `windows.remove_cache_on_uninstall`. Use forward slashes, without wildcards, drive letters or `..`. The registered uninstaller removes these entries after `before_uninstall`, even with `/S`, waiting briefly for WebView2's processes to exit before removing its folder. Upgrades and uninstallers left in a previous install folder leave them alone.

Windows builds and `nsgo dev` embed a manifest for Common Controls 6 and PerMonitorV2 DPI awareness. If your app provides a Windows resource table in a `.syso`, include the manifest in that table yourself.

## Commands

Ship command-line programs beside the app, each from a Go main package:

```yaml
commands:
  - name: hello-cli             # the file's name, hello-cli.exe on Windows
    package: ./cmd/hello-cli    # a main package, built for each desktop target with CGO_ENABLED=0 and build.tags
    ldflags: [-X main.channel=beta]  # its own linker flags, after build.ldflags
    # link: false               # for a command only the app starts: no link on PATH from the Linux packages and the Homebrew cask, so another app can ship the same one
windows:
  path: true                    # the installer puts the app's folder on the user's Path
```

| System | Where they go |
| --- | --- |
| macOS | In `Contents/MacOS`, signed; the Homebrew cask links them onto `PATH` |
| Windows | Beside the `.exe`; `windows.path` puts the folder on the user's `Path` |
| Linux | In `/opt/<slug>`, linked from `/usr/bin` by the `.deb` and Arch package |

`core.App()` gives commands the app's name and version. Updates replace them with the app. Store packages leave them out.
