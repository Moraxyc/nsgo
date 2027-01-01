---
title: Bibliotecas nativas
description: Distribuye bibliotecas compartidas precompiladas y frameworks de Apple con un paquete Go.
group: Herramientas
order: 59
---

Un paquete Go que carga una biblioteca nativa mediante purego la distribuye con un `nsgo-natives.yaml` en su directorio. Cuando una app importa el paquete, NSGo verifica los archivos, los firma y los empaqueta. El autor de la app no hace nada más.

Las compilaciones para macOS, Windows, Linux y Android arm64 desactivan cgo por defecto. Cuando cgo está desactivado para un destino, `nsgo build` y `nsgo check` rechazan cgo en los paquetes de la app, incluidos los paquetes importados de su módulo, avisan si una dependencia se compila sin sus archivos cgo y rechazan los stubs que se sabe que no funcionan; `nsgo add` aplica las mismas comprobaciones a los paquetes que va a añadir y sus dependencias. Para SQLite sin cgo, usa `github.com/ncruces/go-sqlite3` o su dialector `gormlite` para GORM en lugar de `github.com/mattn/go-sqlite3`. Si una app necesita cgo de verdad (por ejemplo SQLCipher o bindings de C/Objective-C), actívalo por destino con [`build.cgo`](building/configuration.md#opciones-etiquetas-y-opciones-del-enlazador) en `nsgo.yaml`. NSGo no empaqueta por sí solo las bibliotecas compartidas de C que enlaza una compilación con cgo, y `nsgo build` y `nsgo package` fallan cuando un binario enlaza bibliotecas compartidas no del sistema sin declarar: enlázalas de forma estática o decláralas en un `nsgo-natives.yaml`, con sus paquetes de Linux en `linux`.

## Declarar bibliotecas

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

- Lista cada objetivo en el que se compila el paquete; `[]` significa que no necesita nada ahí.
- Cada biblioteca tiene un `name`, un `path` en el paquete o una `url` https, su `sha256`, y sus `licenses`, que se incluyen en los avisos de la app.
- `macos_universal` combina las dos entradas de macOS con `lipo`.
- Android, HarmonyOS, watchOS, la web y los miniprogramas no empaquetan nada de este archivo.

## Empaquetar y cargar

| Objetivo | Dónde va la biblioteca |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, terminal | Junto al ejecutable |
| iOS y tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Carga la biblioteca desde esa carpeta, de forma relativa al ejecutable. Declara también cada biblioteca de la que dependa.

## Frameworks de iOS y tvOS

Un framework debe ser una biblioteca dinámica arm64 para la plataforma correcta, con un sistema mínimo no más nuevo que el de la app, y con el nombre de instalación `@rpath/<Name>.framework/<Name>`. NSGo escribe su `Info.plist` y lo firma con la app. `nsgo build -embed` aún no puede llevar frameworks.

## Paquetes de Linux

`linux` nombra los paquetes del sistema de los que deben depender o que deben recomendar el `.deb` y el paquete de Arch de la app:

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

## Conservar archivos al hacer vendor

Incrusta el manifiesto y las licencias para que `go mod vendor` los conserve:

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
