---
title: Native Bibliotheken
description: Vorgebaute Shared Libraries und Apple-Frameworks mit einem Go-Paket ausliefern.
group: Toolchain
order: 59
---

Ein Go-Paket, das eine native Bibliothek über purego lädt, liefert sie mit einer `nsgo-natives.yaml` in seinem Verzeichnis aus. Importiert eine App das Paket, prüft NSGo die Dateien, signiert sie und paketiert sie. Der App-Autor muss nichts weiter tun.

Builds für macOS, Windows, Linux und Android arm64 deaktivieren cgo standardmäßig. Ist cgo für ein Ziel deaktiviert, lehnen `nsgo build` und `nsgo check` cgo in App-Paketen ab, auch in importierten Paketen des App-Moduls, warnen, wenn eine Abhängigkeit ohne ihre cgo-Dateien gebaut wird, und lehnen bekannte funktionslose Stubs ab; `nsgo add` prüft die vorgesehenen Pakete und ihre Abhängigkeiten genauso. Für SQLite ohne cgo nutze `github.com/ncruces/go-sqlite3` oder dessen `gormlite`-Dialektor für GORM statt `github.com/mattn/go-sqlite3`. Braucht eine App wirklich cgo (etwa für SQLCipher oder C-/Objective-C-Bindings), aktiviere es pro Ziel mit [`build.cgo`](building/configuration.md#flags-tags-und-linker-flags) in `nsgo.yaml`. Die gemeinsam genutzten C-Bibliotheken, die ein cgo-Build linkt, packt NSGo nicht von selbst, und `nsgo build` sowie `nsgo package` schlagen fehl, wenn eine Binärdatei nicht deklarierte Nicht-System-Bibliotheken dynamisch linkt: Linke sie statisch oder deklariere sie in einer `nsgo-natives.yaml`, ihre Linux-Pakete unter `linux`.

## Bibliotheken deklarieren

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

- Liste jedes Ziel, auf dem das Paket baut; `[]` bedeutet, dort wird nichts gebraucht.
- Jede Bibliothek hat einen `name`, entweder einen `path` im Paket oder eine https-`url`, ihren `sha256` und ihre `licenses`, die in den Hinweisen der App ausgeliefert werden.
- `macos_universal` kombiniert die beiden macOS-Einträge mit `lipo`.
- Android, HarmonyOS, watchOS, das Web und Miniprogramme paketieren nichts aus dieser Datei.

## Paketieren und laden

| Ziel | Wohin die Bibliothek kommt |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, Terminal | Neben die ausführbare Datei |
| iOS und tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Lade die Bibliothek aus diesem Ordner, relativ zur ausführbaren Datei. Deklariere auch jede Bibliothek, die sie braucht.

## iOS- und tvOS-Frameworks

Ein Framework muss eine dynamische arm64-Bibliothek für die richtige Plattform sein, nicht neuer als das Mindest-OS der App, mit dem Installationsnamen `@rpath/<Name>.framework/<Name>`. NSGo schreibt seine `Info.plist` und signiert es mit der App. `nsgo build -embed` kann noch keine Frameworks mitführen.

## Linux-Pakete

`linux` nennt die Systempakete, von denen das `.deb` und das Arch-Paket der App abhängen oder die sie empfehlen sollen:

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

## Dateien beim Vendoring erhalten

Bette Manifest und Lizenzen ein, damit `go mod vendor` sie behält:

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
