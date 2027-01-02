# Windows installer fixture

Build from the repository root on a Mac with Go and Xcode:

```sh
go tool nsgo build -target windows_x64 internal/testhost/testdata/windowsinstaller
```

The normal build must produce the `*-windows-x64-setup.exe` release asset with no makensis on `PATH`. The Windows machine running it needs neither Go nor an NSIS installation. Use an isolated desktop and a copied fixture with a unique ID, extensions and schemes for each run.

Install silently into an owned directory using `/S /D=<directory>` with `/D` last. Keep an unrelated sentinel file there, start the app with `--stay`, build version 1.0.1 after changing `resources/version.txt` and dropping one extension/scheme, then upgrade with `/S` alone. Check the previous install location, owned process shutdown, PATH, shortcuts, dropped declarations and the preservation of a reassigned open command. Open an owned document and scheme through the shell and inspect the fixture's argument log. Uninstall with `Uninstall.exe /S`, retaining the sentinel and any deliberately reassigned declarations. Remove only the test's remaining files and unique keys afterward.

`TestWindowsInstallerNative` (`cmd/nsgo/windowsinstaller`) does all of this, with a user profile of its own, when `NSGO_INSTALLER_NATIVE` names a folder that holds:

- `setup-v1.exe` and `setup-v2.exe`, the two builds' setups. Give the copies' ID a suffix of a dot and eight characters, and their `resources/version.txt` `v1` and `v2`; v2 drops the old extension and scheme. Where the copies lie elsewhere, point `go.mod`'s `replace` at the repository.
- `native-meta.json`, whose `name` is the display name, `appName` in `locales/en.yaml`, not the executable's:

```json
{
  "id": "dev.nsgo.test.installer1408.0a1b2c3d",
  "name": "NSGo Installer Fixture 1408",
  "exe": "NSGoInstaller1408.exe",
  "extension": "nsgo1408fixture",
  "old_extension": "nsgo1408old",
  "other_extension": "nsgo1408other",
  "scheme": "com.nsgo.installer1408",
  "old_scheme": "com.nsgo.installer1408-old",
  "taken_scheme": "com.nsgo.installer1408-taken"
}
```

Cross-compile the test with `GOOS=windows go test -c ./cmd/nsgo/windowsinstaller` and run it in the desktop's session with `-test.run TestWindowsInstallerNative`.

For visible acceptance, invoke the same installer without `/S`; `/LANG=2052` selects its bundled Simplified Chinese UI without changing Windows' language settings. Check folder selection, progress, desktop-shortcut choice and the finish page's app launch. The fixture records toast-hook invocations; it does not implement or verify the notification service itself. Self-signed test certificates can check signatures and payload integrity, but do not prove publisher trust or SmartScreen reputation.
