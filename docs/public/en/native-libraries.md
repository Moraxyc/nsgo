---
title: Native libraries
description: Ship prebuilt shared libraries and Apple frameworks with a Go package.
group: Toolchain
order: 59
---

A Go package that loads a native library through purego ships it with an `nsgo-natives.yaml` in its directory. When an app imports the package, NSGo verifies the files, signs them and packages them. The app author does nothing extra.

macOS, Windows, Linux and Android arm64 builds disable cgo by default. When cgo is disabled for a target, `nsgo build` and `nsgo check` reject cgo in app packages, including imported packages in the app's module, warn when a dependency builds without its cgo files and reject known nonfunctional stubs; `nsgo add` applies the same checks to planned packages and their dependencies. For SQLite without cgo, use `github.com/ncruces/go-sqlite3` or its `gormlite` dialector for GORM instead of `github.com/mattn/go-sqlite3`. When an app genuinely needs cgo (such as SQLCipher or C/Objective-C bindings), opt in per target with [`build.cgo`](building/configuration.md#flags-tags-and-linker-flags) in `nsgo.yaml`. NSGo does not package the shared C libraries a cgo build links, and `nsgo build` and `nsgo package` fail when a binary links undeclared non-system shared libraries: link them statically, or declare them in an `nsgo-natives.yaml`, with their Linux packages under `linux`.

## Declare libraries

```yaml
version: 2
libraries:
  macos_arm64:
    - name: libexample.dylib
      path: lib/macos-arm64/libexample.dylib
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  macos_x64:
    - name: libexample.dylib
      url: https://downloads.example.org/v1.0/macos-x64/libexample.dylib
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  windows_arm64: []
  windows_x64: []
  linux_arm64: []
  linux_x64: []
  ios:
    - name: Example.framework
      url: https://downloads.example.org/v1.0/ios/Example
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  ios_simulator:
    - name: Example.framework
      path: lib/ios-simulator/Example
      sha256: "<64 hexadecimal digits for this file>"
      licenses: [licenses/LICENSE, licenses/NOTICE]
  tvos: []
  tvos_simulator: []
```

- List every target where the package builds; `[]` means it needs nothing there.
- Each library has a `name`, either a `path` in the package or an https `url`, its `sha256`, and its `licenses`, which ship in the app's notices.
- `macos_universal` combines the two macOS entries with `lipo`.
- Android, HarmonyOS, watchOS, the web and mini programs package nothing from this file.

## Package and load

| Target | Where the library goes |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, terminal | Beside the executable |
| iOS and tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Load the library from that folder, relative to the executable. Declare every peer library it needs too.

## iOS and tvOS frameworks

A framework must be an arm64 dynamic library for the right platform, no newer than the app's minimum OS, with the install name `@rpath/<Name>.framework/<Name>`. NSGo writes its `Info.plist` and signs it with the app. `nsgo build -embed` cannot carry frameworks yet.

## Linux packages

`linux` names the system packages the app's `.deb` and Arch package should depend on or recommend:

```yaml
version: 2
libraries:
  # ...
linux:
  linux_x64:
    depends:
      deb: [libva2, libva-drm2, libpulse0]
      arch: [libva, libpulse]
    recommends:
      deb: [va-driver-all]
      arch: ["intel-media-driver: hardware decoding on Intel GPUs"]
  linux_arm64:
    depends:
      deb: [libavcodec61, libavformat61, libpulse0]
      arch: [ffmpeg, libpulse]
```

## Preserve files when vendoring

Embed the manifest and licenses so `go mod vendor` keeps them:

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
