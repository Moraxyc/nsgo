---
title: nsgo.yaml
description: "The project file every build reads: targets, flags and tags, minimum versions, icons and the launch screen."
group: Build and release
order: 81
---

## A minimal file

```yaml
name: Hello
id: dev.example.hello
version: 0.1.0
icon:
  png: assets/Icon.png
build:
  targets: [macos, windows, linux, ios, android_arm64, web]
```

`nsgo` refuses unknown keys, so typos fail. Free-form maps such as `apple.info` stay open. Go tools can read the file with `project.Load(dir)` from `github.com/nsgo-dev/nsgo/project`.

## Targets

A bare system name means all its architectures: `windows` is `windows_arm64` and `windows_x64`; `android` is `android_arm64`, as x86_64 needs an NDK. `macos_universal` joins both macOS architectures into one app. `targets.Names()` and `targets.Expand` in package `targets` give tools the same table.

## Flags, tags and linker flags

- `build.tags`: Go build tags for every build, test and check.
- `build.release_tags`: extra tags for `nsgo build -release` and store builds.
- `build.ldflags`: your linker flags, such as `-X main.releaseDate=2026-11-17`. `-ldflags` on the command line adds to them.

`-h` lists every command-line flag. Every build also takes NSGo's [runtime flags](../debugging.md#flags-of-every-build).

## Minimum system versions

The floors are macOS 13.0, iOS 15.0, tvOS 17.0 and watchOS 26.0. Raise them with `apple.info.LSMinimumSystemVersion` (macOS) or `apple.info.MinimumOSVersion` (iOS, tvOS, watchOS), as quoted strings such as `"18.0"`.

## Icons

- `icon.png` covers every target without its own.
- An iPhone or iPad icon taken from `icon.png` is made full bleed, since iOS draws transparent pixels black: a tile inset on transparent corners, as macOS draws it, is cropped to the tile, and artwork on a transparent background is laid on white. For other artwork, give `icon.apple` an `.icon`.
- `icon.apple` takes an Icon Composer `.icon` (Xcode 26) or `.icns`.
- `icon.windows` and `icon.linux` take square PNGs.
- `icon.tvos` takes a `.brandassets` or a wide image; `icon.watchos` a circle-ready `.icon` or square PNG.
- `icon.android.foreground` and `background` make an adaptive icon: a 432 px layer with the logo in the center 264 px. `monochrome` is the shape Android 13 tints.

Files named `assets/IconWindows.png`, `assets/AppIconTV.*` and so on are picked up by default. `dev.icon` sets a separate icon for development builds.

## Launch screen

A background, a centered PNG, or both, on iOS, Android 12+ and the web:

```yaml
launch_screen:
  background: "#F5F1EA"
  image: assets/Launch.png
  progress: "#C2410C"
  dark:
    background: "#201C26"
    image: assets/LaunchDark.png
    progress: "#F2C14E"
```

On the web it shows while the app downloads, with a progress bar in `progress`.

## Plain HTTP on Android

`android.uses_cleartext_traffic: true` allows plain HTTP to any host; `android.loopback_cleartext: true` only to `localhost`, such as for video the app serves itself.

## Android native classes

List precompiled classes, built with D8 `--min-api 28`, to use a custom Android View from `core.Native` ([native code](../native-code.md#android)):

```yaml
android:
  classes: [java/BadgeView.jar, java/Helpers.dex]
```

## Every key

```yaml
name: Hello
id: dev.example.hello   # the bundle ID; without it, dev.nsgo. and the name's letters and digits
# package: hello        # overrides the package slug used for installers, Linux packages, /opt/<slug> and /usr/bin/<slug>
version: 0.1.0
build_number: 1         # CFBundleVersion and Android's versionCode; else from version
# copyright: © 2026 Example  # the Windows executable's details and installer, and the macOS About panel
# licenses: { unknown: error, copyleft: warn, allow: [example.org/reviewed-module], notices: [{ path: THIRD_PARTY_NOTICES.md }, { name: Fox model, license: CC-BY-4.0, author: Example Studio, source: https://example.com/fox }] }  # license checks and extra non-Go asset notices bundled into THIRD_PARTY_NOTICES.txt and core.ThirdPartyNotices()
# appearance: dark      # light or dark whatever the system's
# single_instance: strict  # for data two processes must never share: dev builds also take the one-copy lock, quitting beside a running copy, the app does not start without the lock, and nsgo dev stops the old process before a reload starts the new one
# i18n: { dir: locales, source: en, coverage: warn }  # coverage: off allows dependency translations to fall back without a warning
icon:
  apple: assets/AppIcon.icon  # macOS, iOS and watchOS, or an .icns for macOS
  windows: assets/IconWindows.png  # optional Windows artwork
  linux: assets/IconLinux.png      # optional Linux artwork
  png: assets/Icon.png        # every other target
  tvos: assets/AppIconTV.brandassets  # the Apple TV's layered icon and top shelf art, or a wide PNG
  watchos: assets/AppIconWatch.icon   # the Apple Watch's own, drawn in circles, or a square PNG
  android:
    png: assets/IconAndroid.png  # optional bitmap; valid without adaptive layers
    foreground: assets/IconForeground.png  # Android's adaptive icon: 432 px, the logo within the center 264 px
    background: "#1F1F1F"                 # a color or a square PNG
    monochrome: assets/IconMonochrome.png  # optional: the shape Android 13's themed icons tint
dev:
  target: native        # native, web, ios, ios_simulator, tvos, tvos_simulator, watchos, watchos_simulator, android, harmonyos, miniprogram_<platform> or minigame_<platform>
  hot_reload: true      # false builds once, watching no files
  # services: [{name: db, run: docker compose up db, ready: 127.0.0.1:5432}]  # processes dev runs beside the app (debugging.md#services)
  # env: { SERVER_URL: http://localhost:8080 }  # what the app gets in its environment under dev, built into phone and web dev builds (debugging.md#services)
  # icon: { png: assets/Icon-dev.png }  # replaces icon's files in dev's builds; defaults to assets/*-dev.*
build:
  output: dist
  tags: []              # Go build tags every build, test and check of the app takes, such as timetzdata
  release_tags: [release]  # additional Go build tags for release builds
  # allow_resources: [resources/.well-known/]  # exact exceptions to the bundled asset checks
  ldflags: []           # the app's own linker flags, such as -X main.releaseDate=2026-11-17
  open: false           # true opens the output directory after building
  installers: true      # false leaves out the disk image, the Windows installer and the Linux packages
  # skip_installers: [macos]  # omit installers for the listed desktop systems
  jobs: 0               # how many targets build at once; 0 is half the CPUs, 1 one after another
  targets: [macos_arm64, macos_x64, windows_arm64, windows_x64, linux_arm64, linux_x64, ios, ios_simulator, tvos, tvos_simulator, watchos, watchos_simulator, android_arm64, web]
# apple: { sign_in_with_apple: true }  # the Sign in with Apple entitlement, for iOS, tvOS and Mac App Store builds
# apple: { keychain_access_groups: [dev.example.shared] }  # extra Apple keychain access groups alongside <TEAM>.<id> (validated against signing profiles)
# apple: { app_attest: production }    # the App Attest entitlement ("development" or "production"), for iOS, tvOS and Mac App Store builds
# apple: { services_id: com.example.hello.web }  # Services ID for Sign in with Apple on the web and non-Apple platforms
# apple: { purchases: true }  # StoreKit's library, which in-app purchases go through, in macOS, iOS and tvOS packages
# ios: { declared_age_range: true }  # Apple Declared Age Range helper framework and com.apple.developer.declared-age-range entitlement on iOS 26+
# apple: { privacy: { accessed_apis: { NSPrivacyAccessedAPICategoryDiskSpace: [E174.1] }, tracking: false } }  # add required-reason APIs and tracking declarations to PrivacyInfo.xcprivacy
# apple: { requires_full_screen: false }  # let an iPad run the app in Split View, Slide Over and Stage Manager, in all four orientations
# apple: { orientations: [portrait, landscape_left] }  # the orientations a full-screen app takes on an iPad
# apple: { multiple_scenes: true }  # let an iPad open more than one window of the app, each showing the main view with its own state
# apple: { info: { UIBackgroundModes: [audio] } }  # background playback for iOS Picture in Picture
# background: { refresh: true, processing: true }  # core.OnBackgroundRefresh and core.OnBackgroundProcessing on iOS, tvOS and Android: BGTaskScheduler tasks/modes in Info.plist, BackgroundRefreshService in the Android manifest (background.md)
# shortcuts: [{ id: new, title: New Note, subtitle: Blank note, icon: square.and.pencil, link: myapp://notes/new }]  # static home-screen quick actions on iOS (UIApplicationShortcutItems) and Android (res/xml/shortcuts.xml)
# android: { permissions: [REQUEST_INSTALL_PACKAGES] }  # manifest permissions beyond the runtime's
# android: { recording: true }  # the microphone service microphone.RecordWAV records in, with RECORD_AUDIO, the foreground-service permissions and POST_NOTIFICATIONS, which RecordWAV asks for so its notification shows from Android 13; a refusal still records
# android: { uses_cleartext_traffic: true }  # allow plain HTTP to any host in the APK and App Bundle
# android: { background_downloads: true }  # dataSync foreground service for cx.Download
# android: { data_sync: true }  # generic dataSync foreground service for mobile.StartDataSync
# android: { media_playback: true }  # mediaPlayback foreground service for cx.SetNowPlaying and background playback
# android: { background_motion: true }  # explicit finite motion shortService; streams also need a notification title
# android: { loopback_cleartext: true }  # allow plain HTTP to loopback in the APK and App Bundle
# android: { play_integrity_project: 123456789012 }  # Google Cloud project number for attest.IntegrityToken (Play Integrity Standard API)
# android: { play_games: { server_client_id: 1234567890-abc.apps.googleusercontent.com } }  # OAuth 2.0 web client ID for gameservices.IdentityProof on Android
# android: { channels: { appgallery: { app_id: "100123456" }, xiaomi: { min_sdk: 29, exclude_resources: [play-only/] }, oppo: {}, vivo: {}, taptap: {} } }  # per-store Android APK channels for -android-channel and mobile.InstallChannel
# commands: [{ name: hello-cli, package: ./cmd/hello-cli }]  # command-line programs the desktop packages ship beside the app: see Commands
# windows: { command_line: true }  # add <name>.com, a console companion that forwards arguments and streams to <name>.exe; not in store builds
# windows: { path: true }  # the installer puts the app's folder on the user's Path, so consoles find its commands
# windows: { publisher: Example Ltd }  # the company the Windows executable's details, its installer and the uninstall entry name; else windows.store.publisher_name
# windows: { before_uninstall: [--restore] }  # the uninstaller runs <name>.exe --restore before it removes the app
# linux: { maintainer: "Jane Doe <jane@example.com>" }  # the Linux packages' maintainer, else the app's name
# linux: { categories: [Office, Dictionary] }  # the freedesktop menu categories of the app's desktop entry, at least one a main category such as Office, Utility or Game, else menus file it under Other; your own start with X-
# linux: { share: packaging/share }  # files the .deb and Arch package install under /usr/share and the AppImage in its usr/share, such as metainfo/<id>.metainfo.xml or bash-completion/completions/<command>
# linux: { depends: { deb: [gstreamer1.0-plugins-good], arch: [gst-plugins-good] }, recommends: { deb: [gstreamer1.0-libav], arch: ["gst-libav: H.264 and AAC video"] } }  # packages the .deb and Arch package also depend on and recommend, after GTK 4 and WebKitGTK 6, each as dpkg or pacman writes it
# linux: { packages: [deb, appimage] }  # the Linux installers to write: deb, arch and appimage; all when omitted
# release: { github: me/hello }  # the GitHub repository the install scripts and updates install from, else the Git remote origin's; tag_prefix: v by default
# updates: { key: <public key> }  # how the app updates, by platform and channel: see Updates
# store: { dir: store, data_safety: store/data_safety.csv }  # store listings directory and optional Google Play Data safety CSV
# steam: { app_id: 480, depots: { macos_universal: 481, windows_x64: 482, linux_x64: 483 } }  # Steamworks App ID (for native dev) and target-to-depot IDs for nsgo publish -store steam
# registries: { "@acme": https://nsgo.acme.example/registry.yaml, "@team": tools/registry.yaml }  # custom registries for nsgo add @name/item
# plugins: { github.com/nsgo-dev/nsgo-tsx/cmd/nsgo-tsx: { limits: default } }  # tools go.mod declares that join build, dev, check and test, with their settings: see Plugins
# web: { url: https://example.com/, description: One or two sentences, image: assets/share.jpg, locale: en_US }  # static index.html description, canonical link, Open Graph and Twitter card metadata
# web: { base: /app/, storage: indexeddb, head: [{ script: { src: https://game-cdn.poki.com/scripts/v2/poki-sdk.js } }], offline: { precache: [resources/level1/**], runtime: cache-first } }  # the web target's (web.md)
# miniprogram: { appid: { wechat: wx0123456789abcdef, alipay: "2021000000000000" }, custom_navigation: false, subpackages: [{ name: art, resources: [art], preload: false }] }  # the mini programs'
# minigame: { appid: { wechat: wx0123456789abcdef }, orientation: landscape, ios_high_performance: false, webgl: false, subpackages: [{ name: levels, resources: [levels], preload: false }] }  # the mini games'
# web: { orientation: landscape, storage: indexeddb, offline: true }  # the web build's manifest orientation (any, portrait or landscape), storage and offline worker
```
