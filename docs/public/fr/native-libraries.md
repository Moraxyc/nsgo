---
title: Bibliothèques natives
description: Livrer des bibliothèques partagées précompilées et des frameworks Apple avec un package Go.
group: Chaîne d’outils
order: 59
---

Un package Go qui charge une bibliothèque native via purego la livre avec un `nsgo-natives.yaml` dans son dossier. Quand une application importe le package, NSGo vérifie les fichiers, les signe et les empaquette. L'auteur de l'application n'a rien à faire de plus.

Les builds pour macOS, Windows, Linux et Android arm64 désactivent cgo par défaut. Lorsque cgo est désactivé pour une cible, `nsgo build` et `nsgo check` refusent cgo dans les packages de l'application, y compris dans les packages importés de son module, signalent les dépendances compilées sans leurs fichiers cgo et refusent les stubs connus pour ne pas fonctionner ; `nsgo add` applique les mêmes contrôles aux packages à ajouter et à leurs dépendances. Pour SQLite sans cgo, utilisez `github.com/ncruces/go-sqlite3` ou son dialecte `gormlite` pour GORM au lieu de `github.com/mattn/go-sqlite3`. Si une application a vraiment besoin de cgo (par exemple SQLCipher ou des bindings C/Objective-C), activez-le par cible avec [`build.cgo`](building/configuration.md#options-tags-et-options-de-léditeur-de-liens) dans `nsgo.yaml`. NSGo n'empaquette pas de lui-même les bibliothèques C partagées qu'un build cgo lie, et `nsgo build` ainsi que `nsgo package` échouent lorsqu'un binaire lie des bibliothèques partagées non système non déclarées : liez-les statiquement ou déclarez-les dans un `nsgo-natives.yaml`, avec leurs paquets Linux sous `linux`.

## Déclarer les bibliothèques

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

- Listez chaque cible où le package se compile ; `[]` signifie qu'il n'y a besoin de rien.
- Chaque bibliothèque a un `name`, soit un `path` dans le package, soit une `url` https, son `sha256` et ses `licenses`, livrées dans les mentions de l'application.
- `macos_universal` combine les deux entrées macOS avec `lipo`.
- Android, HarmonyOS, watchOS, le web et les mini-programmes n'empaquettent rien de ce fichier.

## Empaqueter et charger

| Cible | Où va la bibliothèque |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, terminal | À côté de l'exécutable |
| iOS et tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Chargez la bibliothèque depuis ce dossier, relativement à l'exécutable. Déclarez aussi chaque bibliothèque dont elle dépend.

## Frameworks iOS et tvOS

Un framework doit être une bibliothèque dynamique arm64 pour la bonne plateforme, pas plus récente que l'OS minimal de l'application, avec le nom d'installation `@rpath/<Name>.framework/<Name>`. NSGo écrit son `Info.plist` et le signe avec l'application. `nsgo build -embed` ne peut pas encore embarquer de frameworks.

## Paquets Linux

`linux` nomme les paquets système dont le `.deb` et le paquet Arch de l'application doivent dépendre ou qu'ils recommandent :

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

## Garder les fichiers avec le vendoring

Embarquez le manifeste et les licences pour que `go mod vendor` les garde :

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
