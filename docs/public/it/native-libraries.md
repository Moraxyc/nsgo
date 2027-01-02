---
title: Librerie native
description: Distribuisci librerie condivise precompilate e framework Apple con un package Go.
group: Strumenti
order: 59
---

Un package Go che carica una libreria nativa tramite purego la distribuisce con un `nsgo-natives.yaml` nella sua cartella. Quando un'app importa il package, NSGo verifica i file, li firma e li impacchetta. L'autore dell'app non deve fare altro.

Le build per macOS, Windows, Linux e Android arm64 disabilitano cgo per impostazione predefinita. Quando cgo è disabilitato per un target, `nsgo build` e `nsgo check` rifiutano cgo nei package dell'app, compresi quelli importati dal suo modulo, avvisano se una dipendenza viene compilata senza i suoi file cgo e rifiutano gli stub noti per non funzionare; `nsgo add` esegue gli stessi controlli sui package da aggiungere e sulle loro dipendenze. Per SQLite senza cgo usa `github.com/ncruces/go-sqlite3` o il suo dialector `gormlite` per GORM invece di `github.com/mattn/go-sqlite3`. Se un'app ha davvero bisogno di cgo (ad esempio SQLCipher o binding C/Objective-C), attivalo per target con [`build.cgo`](building/configuration.md#opzioni-tag-e-opzioni-del-linker) in `nsgo.yaml`. NSGo non impacchetta da sé le librerie C condivise che una build cgo collega, e `nsgo build` e `nsgo package` falliscono quando un binario collega librerie condivise non di sistema non dichiarate: collegale staticamente o dichiarale in un `nsgo-natives.yaml`, con i loro pacchetti Linux sotto `linux`.

## Dichiarare le librerie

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

- Elenca ogni target in cui il package si compila; `[]` significa che lì non serve nulla.
- Ogni libreria ha un `name`, un `path` nel package o un `url` https, il suo `sha256` e le sue `licenses`, che finiscono nelle note dell'app.
- `macos_universal` combina le due voci macOS con `lipo`.
- Android, HarmonyOS, watchOS, il web e i miniprogrammi non impacchettano nulla da questo file.

## Impacchettare e caricare

| Target | Dove va la libreria |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, terminale | Accanto all'eseguibile |
| iOS e tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Carica la libreria da quella cartella, relativa all'eseguibile. Dichiara anche ogni libreria da cui dipende.

## Framework per iOS e tvOS

Un framework deve essere una libreria dinamica arm64 per la piattaforma giusta, non più recente dell'OS minimo dell'app, con il nome di installazione `@rpath/<Name>.framework/<Name>`. NSGo scrive il suo `Info.plist` e lo firma con l'app. `nsgo build -embed` non può ancora portare framework.

## Pacchetti Linux

`linux` indica i pacchetti di sistema da cui il `.deb` e il pacchetto Arch dell'app devono dipendere o che devono raccomandare:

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

## Conservare i file nel vendoring

Incorpora manifest e licenze così `go mod vendor` li conserva:

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
