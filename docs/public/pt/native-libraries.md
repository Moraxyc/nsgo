---
title: Bibliotecas nativas
description: Entregue bibliotecas compartilhadas pré-compiladas e frameworks Apple com um pacote Go.
group: Ferramentas
order: 59
---

Um pacote Go que carrega uma biblioteca nativa pelo purego a entrega com um `nsgo-natives.yaml` no seu diretório. Quando um app importa o pacote, o NSGo verifica os arquivos, os assina e os empacota. O autor do app não faz nada a mais.

As compilações para macOS, Windows, Linux e Android arm64 desativam cgo por padrão. Quando cgo está desativado para um alvo, `nsgo build` e `nsgo check` rejeitam cgo nos pacotes do app, incluindo os pacotes importados do seu módulo, emitem um aviso quando uma dependência é compilada sem seus arquivos cgo e rejeitam stubs que sabidamente não funcionam; `nsgo add` aplica as mesmas verificações aos pacotes a adicionar e suas dependências. Para SQLite sem cgo, use `github.com/ncruces/go-sqlite3` ou seu dialector `gormlite` para GORM em vez de `github.com/mattn/go-sqlite3`. Quando um app realmente precisa de cgo (como SQLCipher ou bindings C/Objective-C), ative por alvo com [`build.cgo`](building/configuration.md#flags-tags-e-flags-do-linker) no `nsgo.yaml`. O NSGo não empacota sozinho as bibliotecas C compartilhadas que uma compilação com cgo vincula, e `nsgo build` e `nsgo package` falham quando um binário vincula bibliotecas compartilhadas fora do sistema sem declaração: vincule-as estaticamente ou declare-as num `nsgo-natives.yaml`, com seus pacotes Linux em `linux`.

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

- Liste cada alvo em que o pacote compila; `[]` significa que não precisa de nada lá.
- Cada biblioteca tem um `name`, um `path` no pacote ou uma `url` https, seu `sha256` e suas `licenses`, que vão nos avisos do app.
- `macos_universal` combina as duas entradas de macOS com `lipo`.
- Android, HarmonyOS, watchOS, a web e miniprogramas não empacotam nada deste arquivo.

## Empacotar e carregar

| Alvo | Onde a biblioteca vai |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, terminal | Ao lado do executável |
| iOS e tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Carregue a biblioteca dessa pasta, relativa ao executável. Declare também cada biblioteca da qual ela depende.

## Frameworks para iOS e tvOS

Um framework precisa ser uma biblioteca dinâmica arm64 para a plataforma certa, não mais nova que o SO mínimo do app, com o nome de instalação `@rpath/<Name>.framework/<Name>`. O NSGo escreve seu `Info.plist` e o assina com o app. `nsgo build -embed` ainda não consegue levar frameworks.

## Pacotes Linux

`linux` nomeia os pacotes do sistema dos quais o `.deb` e o pacote Arch do app devem depender ou que devem recomendar:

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

## Manter os arquivos no vendoring

Embuta o manifesto e as licenças para o `go mod vendor` mantê-los:

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
