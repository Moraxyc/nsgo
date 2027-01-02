---
title: Files and storage
description: Pick and save files and photos, read bundled assets, store data, sync through the cloud and keep secrets.
group: Platform features
order: 65
---

## Photos and files

`cx.PickImages` shows the system's photo picker:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.PickMedia` opens a disk-backed picker for images, videos, or both (using `PHPickerViewController` on iOS, the Photo Picker on Android, and the filtered file picker on desktop and web), returning `[]core.File` handles that avoid loading large videos into RAM and can be passed directly to `core.Video`.
- `cx.TakePhoto` opens the camera; `cx.Env().CanTakePhoto` says whether there is one.
- `cx.ScanCode` scans a QR code or barcode (`ScannedCode.Text`, plus `ScannedCode.Bytes` for a QR code's byte-mode data outside the web); treat what it reads as untrusted. It needs `NSCameraUsageDescription` and Android's `CAMERA` permission.
- `cx.PickFiles` picks files, `cx.PickDirectories` picks folders, and `cx.SaveFile` shows a save dialog. `SaveOptions.SourceURI` streams directly from an Android `content://` URI (such as from `Directory.MediaURI`) without staging a cache copy, or resolves a local `file://` URL on desktops and iOS; `SaveOptions.Open` opens an `io.ReadCloser` lazily off the engine goroutine and closes it when writing finishes. `SaveOptions.Accept` can refuse a destination before writing, upon which desktops let the user choose another, and `SaveOptions.Types` and `TypesName` set the save dialog's file-type filter menu on Windows and Linux (defaulting to `Name`'s extension when `Types` is empty); macOS adds concrete `UTType`s from `Types` to `NSSavePanel`'s allowed content types alongside `Name`'s extension (with other file types allowed, ignoring `TypesName`), while iOS, Android and the web ignore both. `SaveOptions.Filters` gives that menu several entries, for a file saved in one of several formats, and `Title` and `Button` set the dialog's title and the label of its save button on macOS, Windows and Linux.
- With `Multiple`, `PickFiles`, `PickMedia` and `PickDirectories` answer with everything the user chose unless you set a `Limit`. `PickImages` holds every image in memory, so it stops at `core.MaxPicked` (100) unless `Limit` says otherwise. Most system dialogs let the user choose more than the limit: `OnOverLimit` then tells you how many they chose, before `done` gets the first ones. Some systems' pickers stop at a number of their own, such as 500 on HarmonyOS and 100 in mini programs.
- `cx.ChooseSaveDestination` shows the save dialog as `cx.SaveFile` does but answers the chosen path without writing, for an app that writes the file itself, such as a download; macOS, Windows and Linux answer one, and elsewhere it answers an unavailable error.
- `PickDirectoriesOptions.Persist` keeps access to a folder across launches: save its `Token`, then reopen it with `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` lets the app write into the folder with the `Directory`'s `Create`, `Mkdir`, `Rename` and `Remove`, which work on Android too, where the folder has no `Path`; there, call them off the app's goroutine and rename only within one folder. Without `Write` they fail with `fs.ErrPermission`, and the web cannot write into a folder.
- On Android a folder may hold files whose provider does not say how large they are, such as some in the cloud: `Size()` of their `fs.FileInfo` is -1, and 0 only for an empty file. Leave such a file out of a total, or show its progress without one.
- `cx.PickScreenColor` picks a color from anywhere on screen.

Tests answer pickers in place of the system UI, through `app.PickImages`, `app.PickMedia`, `app.PickFiles` and the like, and `app.SetPickError` makes the file, media, folder and save pickers fail.

### Saving photos

`mobile.SavePhoto` adds an image to the photo library on iOS and Android. iOS needs `NSPhotoLibraryAddUsageDescription`. On desktops, use `cx.SaveFile`.

### Saving videos

`mobile.SaveVideo` adds a video (such as MP4 or MOV) to Photos on iOS or `MediaStore.Video` (`Movies`) on Android. Pass a local file in `Path`, an Android `content://` URI (such as from `Directory.MediaURI`) in `SourceURI` to stream without copying it to disk, or encoded bytes in `Data`. iOS needs `NSPhotoLibraryAddUsageDescription`; Android 28 needs `WRITE_EXTERNAL_STORAGE`, and Android 29+ needs no storage permission. On desktops, use `cx.SaveFile`.

### Bundled assets

Files under `resources/` ship with the app. Read one with `cx.ReadAsset("asset:maps/level.bin", done)`; a missing file gives `core.ErrAssetNotFound`. Use `cx.ReadAssetWith` with `core.ReadAssetOptions{OnProgress: ...}` to receive loaded and total bytes (`0` when unknown) on the engine goroutine as large assets arrive, with a completion update before `done`. In headless tests, `nsgotest.AssetReader` simulates bundled asset reads and chunked progress.

Read a large file in parts, such as music your app decodes, with `cx.OpenAsset`. It returns a `core.AssetFile` that reads, seeks and knows its `Size`, holding only a small block in memory:

```go
open := func(ctx context.Context) (io.ReadSeekCloser, error) {
	return cx.OpenAsset(ctx, "asset:music/level1.wav")
}
source, err := sequence.WAV(ctx, open, 48000)
```

- Call it, and read the file, off the engine goroutine: both can block. Any goroutine may call it.
- Cancelling the context, or closing the file, ends a read in progress.
- It fails as `cx.ReadAsset` does, with `core.ErrAssetNotFound` for a missing file.
- On Android, sound and video files are packaged uncompressed. Other types are compressed, so seeking back in one unpacks it again from the start.
- On the web, reads use HTTP ranges. A server without them has the whole file read into memory, as HarmonyOS and mini programs always do.

Dotfiles and files that look like credentials, such as `*.pem` or `credentials.json`, are refused when packaging. List a safe one explicitly:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

Projects beside each other can share files. List the directories to ship under `resources` in `nsgo.yaml`, relative to it:

```yaml
resources:
  - resources
  - ../shared/resources
```

- The list replaces the default, so name `resources` too while the project has files of its own.
- A file's `asset:` path is its path inside the listed directory: `../shared/resources/sounds/chime.wav` is `asset:sounds/chime.wav`. Settings that take a path under `resources/`, such as `mobile.exclude_resources`, mean that path for shared files as well.
- A file in two of the directories is an error naming both.
- `build.allow_resources` applies only inside the project, so shared directories can hold no exceptions, and symbolic links are always refused.
- An App Clip ships the `resources/` of its own package.

## Storage

`cx.Storage()` keeps strings by key, on the device:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Reads follow changes. `SetItem` fails when a value would grow storage past the quota, 5 MiB by default.
- A damaged `storage.json` or `storage.log` is set aside as a numbered `.corrupt` copy instead of failing the load, and `Storage.Damaged()` reports each `*core.StorageDamagedError` with where its copy is.
- `cx.DataDir()` and `cx.CacheDir()` hold larger files; `cx.LogsDir()` holds logs; `cx.ConfigDir()` holds settings, in `$XDG_CONFIG_HOME` on Linux and the data directory elsewhere.
- Before `nsgo.Run` (such as in a CLI subcommand), `core.AppDirs(id)` returns those standard per-OS paths (`Data`, `Cache`, `Logs`, `Config`) without a `Scope`. It reads only the OS environment and does not see runtime overrides such as `nsgo.DataDir`, iOS App Groups or `nsgotest` isolation; prefer `Scope.*Dir()` inside a running app.
- On the web, storage is `localStorage`; set [`web.storage: indexeddb`](web.md#web-storage) for more.
- Processes sharing a data directory on native targets, and tabs of an app on the web, share storage, and reads follow what other instances write shortly after they write it. Reading a value, merging and saving it is not atomic across processes or tabs: a change still on its way is overwritten. Give what each instance adds a key of its own when none may be lost.
- Storage is not encrypted: keep tokens in [secrets](#secrets).

### Local SQLite with GORM

For local relational data (offline caches, drafts or sync queues), import `gorm.io/gorm` with `github.com/ncruces/go-sqlite3/gormlite` and require `github.com/ncruces/go-sqlite3@v0.38.2` directly so the app uses the pure-Go driver with no cgo and no JIT. Do not use `gorm.io/driver/sqlite` (`github.com/mattn/go-sqlite3`): NSGo builds desktop and `android_arm64` targets with `CGO_ENABLED=0`, where `mattn/go-sqlite3` compiles a stub that fails at runtime.

Open durable databases inside `cx.DataDir()` in WAL mode with a busy timeout (keep regenerable caches in `cx.CacheDir()`), and run queries off the engine goroutine. Build the SQLite URI with `"file:" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()` rather than `url.URL{Scheme: "file", Path: ...}`: on Windows, `url.URL` turns `C:/...` into `file://C:/...` (a UNC path), and `ncruces/go-sqlite3`'s POSIX Wasm SQLite build does not strip a leading `/` from `file:///C:/...`:

```go
if err := os.MkdirAll(cx.DataDir(), 0o755); err != nil {
	return nil, err
}
p := (&url.URL{Path: filepath.ToSlash(filepath.Join(cx.DataDir(), "app.db"))}).EscapedPath()
dsn := "file:" + p + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
db, err := gorm.Open(gormlite.Open(dsn), &gorm.Config{})
```

- For in-memory databases (including the web, which has no local filesystem or `cx.DataDir()`), import `github.com/ncruces/go-sqlite3/vfs/memdb` and open `file:/app.db?vfs=memdb` with `sqlDB.SetMaxOpenConns(1)` instead of `:memory:` (which creates a separate empty database per pooled connection). If the app closes all connections and reopens the database in the same process, call `memdb.Create("app.db", nil)` once (without a leading `/`) so SQLite does not drop the database when its last connection closes.
- Keep `sqlDB.SetMaxOpenConns(1)` for local app databases: on 64-bit targets each `ncruces/go-sqlite3` connection reserves 256 MB of virtual address space (`mmap(..., PROT_NONE)`, committing 320 KB initially and growing on demand); on tight-memory targets such as watchOS, lower that cap with `sqlite3.WithMaxMemory`.
- On `web`, bundling SQLite and GORM increases the Wasm module significantly (a minimal NSGo app measures ~39 MB raw, ~7.3 MB brotli / ~9.0 MB gzip). Apps that want SQLite natively without that web cost can isolate database code under `//go:build !js` with a `//go:build js` fallback backed by `cx.Storage()` or memory.
- Verified across macOS (arm64 and x86_64), Windows x64, Linux x86_64, iOS 27 simulator, Android 35 arm64 emulator (including WAL crash recovery after hard process kill on macOS, Linux, Windows and Android) and web Chrome (`vfs=memdb`); remaining target checks (live tvOS/watchOS simulators, physical devices, Windows arm64, HarmonyOS and mini programs) are tracked in [GitHub issues](https://github.com/nsgo-dev/nsgo/issues).

### The user's folders

`desktop.UserDir` returns the Documents, Downloads, Desktop, Pictures, Music or Videos folder on desktops. Elsewhere it fails, and the app asks with a picker instead:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Crash reports

Release builds keep crash traces. `cx.CrashReports()` lists them on the next launch; `Open()` reads one and `Acknowledge()` deletes it.

## Disk space

`cx.DiskSpace` reports total and available space. Apple builds must declare a reason in `apple.privacy.accessed_apis` ([Apple's reasons](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Removable storage

`cx.Env().RemovableStorage()` reports currently attached removable storage volumes and USB mass-storage devices (`Supported`, `Present()`, and `Volumes` with `ID`, `Name`, `Path`, and `ReadOnly`), and `cx.OnRemovableStorageChange` calls a handler on the engine goroutine with `core.RemovableStorageChange` (`Storage`, `Attached`, `Detached`) whenever volumes attach or detach for the life of the scope:

```go
st := cx.Env().RemovableStorage()
if st.Supported && st.Present() {
	log.Printf("removable volumes: %d", len(st.Volumes))
}

cx.OnRemovableStorageChange(func(ch core.RemovableStorageChange) {
	for _, v := range ch.Attached {
		log.Printf("attached %s (%s)", v.Name, v.Path)
	}
	for _, v := range ch.Detached {
		log.Printf("detached %s", v.ID)
	}
})
```

Supported on macOS (`NSFileManager` and `NSWorkspace` mount/unmount notifications), Android (`StorageManager` / `UsbManager` mass-storage and media/USB broadcasts), Linux (`/proc/self/mountinfo` and `/sys/block`), and Windows (`GetDriveTypeW` and `WM_DEVICECHANGE`). iOS, iPadOS, tvOS, watchOS, the web, terminal, mini programs, and HarmonyOS report `Supported: false` with empty `Volumes`. So does code held to a `core.Access` that refuses `core.AccessRemovableStorage`, and its handlers are never called. Drive headless and target tests with `nsgotest.RemovableStorage`, `app.SetRemovableStorage`, `app.AttachRemovableStorage`, and `app.DetachRemovableStorage`.

## Cloud storage

Package `cloud` syncs small entries and files across devices, with iCloud on Apple platforms and Play Games Saved Games on Android:

```go
if cx.Env().CanUseCloudStorage() {
	cloud.WriteFile(cx, "saves/slot1.sav", saveBytes, func(err error) {
		if err != nil {
			status.Set(err.Error())
		}
	})
}

cloud.WatchChanges(cx, func(ev cloud.ChangeEvent) {
	reload(ev.Keys, ev.Files)
})

cloud.OnConflict(cx, func(c cloud.Conflict) {
	_ = c.Resolve(mergeSaves(c.Local, c.Remote))
})
```

Enable iCloud in `nsgo.yaml`; the signing profile must allow it:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Without a backend, as on Windows, Linux and the web, calls return `cloud.ErrUnavailable`. On Apple platforms, `cloud.ListFiles` includes files that exist in iCloud even when evicted locally, and `cloud.ReadFile` starts downloading them and returns `cloud.ErrDownloading` rather than `cloud.ErrNotFound`; retry later (or after `cloud.WatchChanges`) instead of treating the file as missing and overwriting it. On Steam, Auto-Cloud syncs `cx.DataDir()` with no code.

## Secrets

`cx.Secrets()` keeps tokens and passwords in the system's secure store. Calls may wait, so run them on a goroutine:

```go
secrets := cx.Secrets()
go func() {
	token, ok, err := secrets.Get("refresh-token")
	cx.Post(func() {
		if err == nil && ok {
			login(token)
		}
	})
}()
```

| Platform | Where a secret is kept |
| --- | --- |
| macOS | A generic password of the login keychain: `kSecAttrService` is the service, `kSecAttrAccount` the account; setting `AccessGroup` moves the item to the data protection keychain |
| iOS, tvOS, watchOS | A generic password of the data protection keychain under an explicit `kSecAttrAccessGroup` (`<TEAM>.<bundle id>` on devices, `<bundle id>` on simulators, unless `AccessGroup` is set) |
| Windows | A generic credential of the Credential Manager whose target is `service/account`, at most 2560 bytes |
| Linux | Inside Flatpak or Snap sandboxes (or when no Secret Service keyring is available), an AES-256-GCM encrypted file in the app's config directory keyed via `org.freedesktop.portal.Secret`; in unsandboxed sessions with a keyring, an item of the Secret Service (GNOME Keyring, KDE KWallet, KeePassXC, oo7) with `service` and `account` attributes |
| Android | Encrypted with an AES key of the Android Keystore, in the app's private files, outside backups; reads also fall back to values `expo-secure-store` encrypted into its `SecureStore` `SharedPreferences` |
| WeChat mini programs | Platform-encrypted storage (`wx.setStorage` / `wx.getStorage` with `encrypt: true`, base library 2.21.3+); unavailable on older base libraries |
| Web, other mini programs | Unavailable (`core.ErrSecretsUnavailable`): browsers have no OS-protected client secret store (keep web sessions in server-set `HttpOnly` cookies), and QQ, Alipay and Douyin mini programs lack encrypted storage |

`secrets.Backend()` returns a `core.SecretBackend` (`Kind`, `Name`, `Detail`, `Available`) identifying which platform store backs `secrets` without reading any secret or prompting the user.

Moving from another framework? Set `Service`, and on Apple `AccessGroup`, to read the items it wrote:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

On iOS, tvOS and watchOS, both development builds (`nsgo dev` / `nsgo build -run`) and signed store IPAs claim the same explicit `keychain-access-groups` (`<TEAM>.<bundle id>` by default, plus any groups declared in `apple.keychain_access_groups`), so installing a development build over a TestFlight or App Store build keeps stored secrets readable. Apps already shipped with an earlier NSGo IPA that copied the profile's `<TEAM>.*` wildcard can include `"*"` in `apple.keychain_access_groups` for a transition release; `cx.Secrets()` moves existing items from `<TEAM>.*` into `<TEAM>.<bundle id>` on first access and removes the wildcard copies so `"*"` can be dropped in a later release.

Tests keep secrets in memory, in `app.Secrets`. To test how your app copes without a secure store, call `app.Secrets.Fail(core.ErrSecretsUnavailable)`; `Fail(nil)` brings the store back.
