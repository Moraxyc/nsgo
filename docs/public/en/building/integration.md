---
title: System integration
description: Launch at login, open documents and links, receive shares, preview files in QuickLook and ship App Clips.
group: Build and release
order: 82
---

## Launch at login

`desktop.SetLaunchAtLogin(cx, on)` starts the app at login, and `desktop.LaunchAtLogin(cx, done)` reads the setting. `desktop.LaunchedAtLogin(cx)` says whether this launch came from login, to start hidden. Flatpak asks the user through a portal. A Snap declares the autostart file itself:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

A Flatpak cannot read the setting by default: `desktop.LaunchAtLogin` answers the portal's last reply in this run, and false after a restart until the app sets it again. To read what the system has, also after a change outside the app, add the autostart folder to `finish-args` in your copy of `flatpak/<id>.yml`, as each build writes that file anew:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

The `.flatpak` that `nsgo build` writes has no such permission. Its user can grant it with `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`.

## File types

`file_types` registers the documents the app opens, on macOS, Windows, Linux, iOS, Android and HarmonyOS:

```yaml
file_types:
  - name: Flow File
    extensions: [flow]
    # id: dev.example.hello.flow   # <id>.<first extension> by default; another's ID imports its type
    # icon: assets/Flow.icns       # macOS document icon; or a square PNG
    # role: viewer                 # editor by default
    # conforms: [public.json]      # public.data by default
    # mime: [application/json]     # existing MIME types; otherwise inferred on Linux
    # platforms: [macos]           # the platforms that register it, of macos, ios, windows, linux, android and harmonyos; all by default
  # - name: Project Folder
  #   folders: true                # opens folders (macOS public.folder with Alternate rank; Linux inode/directory; a Windows installer's "Open with" on folders)
```

The app hears them with `desktop.OnOpenFiles`, also when it is already running:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- On macOS, Windows and Linux, existing file and folder paths (and local `file://` URLs) among the launch arguments open (including direct executable starts on macOS, which hand off to an already-running instance); `nsgo.LaunchFiles(parse)` lets a command-line app decide which arguments are files.
- If the app is already running, a login item with nothing to open leaves its windows as they are. A normal second launch still triggers `desktop.OnReopen`.
- To forward custom CLI flags or actions (such as `--new-tab --working-directory=/path`) to the running desktop instance as well as on first launch, pass `nsgo.LaunchData(parse)` to `nsgo.Run` and receive the bytes with `desktop.OnLaunchData(cx, fn)`. Returning an error from `parse` prints it to stderr and exits non-zero without handing off; returning non-empty bytes delivers them before `desktop.OnOpenFiles` and `desktop.OnOpenLinks` and suppresses the default `desktop.OnReopen`. In headless tests, `app.Launch` simulates a desktop handoff.
- iOS, Android and HarmonyOS copy documents into temporary files; move them to `cx.DataDir()` to keep them.
- Android picks apps by media type, not extension: with an extension of its own, the app is offered for every file of an unknown type. List `platforms` without `android` to avoid that.
- `desktop.AddRecentFile` adds to Open Recent and the Jump List. For project folders, declare an entry with `folders: true` so macOS records them in File › Open Recent and the Dock menu (`LSHandlerRank: Alternate` keeps Finder from claiming folders) Linux adds `inode/directory` to the desktop entry, and the Windows installer adds "Open with" the app to Explorer's menu of every folder, which upgrades and the uninstaller remove, so folders opened from the file manager or passed as launch arguments reach `desktop.OnOpenFiles`; Linux `GtkRecentManager` already records folders, while Windows Jump Lists show folders only for apps registered as folder handlers.
- `desktop.SetDockMenu` sets actions on the app's Dock or taskbar icon.
- `desktop.SetAppIcon` changes the running app's icon in the Dock or on its windows' taskbar buttons, and `nil` restores the packaged one; it lasts until the app quits, so set it again at launch, and `desktop.CanSetAppIcon` is false on Linux.

## Links

`url_schemes` gives the app links such as `myapp://settings`:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- On phones, use `mobile.OnOpenLinks`.
- Anyone can write such a link: check it and ask before it changes anything.
- Try one with `xcrun simctl openurl booted myapp://settings` or `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, or in a test with `app.OpenLinks`, and with `nsgotest.LaunchedWith` for an app a link starts.
- `app_links` lists HTTPS hosts for iOS universal links. Each host must serve an `apple-app-site-association` file naming the app ([Apple's guide](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` reads the link that opened the app.

## Android App Links

The same `app_links` opens HTTPS links in the Android app:

```yaml
app_links: [example.com, shop.example.com]
```

An entry with a path takes only that path, or with `*` at its end every path starting so: `example.com/invite`, `example.com/orders/*`. On iOS the host's `apple-app-site-association` file chooses the paths.

Each host serves `/.well-known/assetlinks.json` with the app's ID and certificate fingerprint ([Android's guide](https://developer.android.com/training/app-links/verify-applinks)).

## Incoming shares on Android

List the types the app accepts from the share sheet, then receive them with [`mobile.OnShared`](../services.md#opening-links-and-files):

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Incoming shares on iOS

`build` adds a share extension that saves what is shared for the app to receive with `mobile.OnShared` when it next opens:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # share_open_app: true  # open the app once a share is saved; needs url_schemes
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- For an IPA, give `<id>` and `<id>.share` the same App Group in their profiles.
- iOS does not let a share extension open its app. `share_open_app: true` does anyway, through an undocumented path App Review may reject.
- The extension's words can be [translated](../localization.md#nsgos-own-words).

## QuickLook previews

On macOS, Finder can preview and thumbnail the app's documents with NSGo views:

```yaml
quicklook:
  main: ./cmd/quicklook      # Go main package calling nsgo.RunQuickLook
  # id: dev.example.app.quicklook  # <id>.quicklook by default
  # types: [dev.example.app.doc]   # defaults to the UTIs file_types registers on macOS
  # resources: [fonts/**]          # globs under resources/ to copy; omit for all, [] for none
quicklook_thumbnail:
  main: ./cmd/thumbnail      # Go main package calling nsgo.RunQuickLookThumbnail
  # id: dev.example.app.thumbnail  # <id>.thumbnail by default
  # types: [dev.example.app.doc]   # defaults to the UTIs file_types registers on macOS
  # resources: []                  # copy no app resources into the thumbnail extension
```

The preview's package calls `nsgo.RunQuickLook(Preview)`, which gets the file's path; the thumbnail's calls `nsgo.RunQuickLookThumbnail(Thumbnail)`, which gets the path and size. Both run sandboxed, with read access to that file only. Thumbnails cannot draw GPU views, video or web pages.

- By default each extension gets a copy of the app's `resources/` folder. Set `resources` on `quicklook` or `quicklook_thumbnail` to a list of forward-slash globs relative to `resources/` (such as `fonts/**` or `icons/*.png`) to copy only what that extension reads, or `resources: []` to copy no app resources (NSGo still writes the extension's privacy manifest). The app's own `Contents/Resources` is unchanged.

## App Clips

An App Clip is a small part of an iOS app that runs from a link, code or NFC tag without installing:

```yaml
app_clip:
  main: ./clip              # the clip's main package, the app's own by default
  domains: [example.com]    # whose links open it
  # name: Hello Clip        # "<name> Clip" by default
  # id: dev.example.hello.Clip  # <id>.Clip by default
  # minimum: "17.0"         # 16.0 by default; 17.0 allows 100 MB when only links open it
  # notifications: true     # ask for notifications for a day
  # location: true          # let the clip confirm where it was opened
```

- `mobile.OpenedURL` reads the link that opened it; `mobile.IsAppClip` says whether code runs as one.
- The clip may be up to 15 MB (100 MB from iOS 17 when only links open it); a clip with `ui` is about 11 MB.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` runs it alone.
- App Clips need a paid Apple Developer team. For the App Store, sign the clip with `sign.clip_profile` and publish its default experience from [`store/` listings](stores.md#app-clip-experiences).
- `mobile.ShowAppClipOverlay` recommends the full app.

To hand data to the full app, share an App Group; both then use the same `cx.DataDir()` and `cx.Storage()`:

```yaml
apple:
  app_group: group.dev.example.hello
```

See `examples/appclip`.

## Widgets and Live Activities

`build` and `dev` compile the widget extension with Xcode's Swift compiler. For an IPA, give `<id>` and `<id>.widgets` the same App Group and sign the extension with `sign.widgets_profile`. Android needs nothing extra. See [Widgets](../widgets.md) and [Live Activities](../live-activities.md).
