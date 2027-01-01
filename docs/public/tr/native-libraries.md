---
title: Yerel kitaplıklar
description: Önceden derlenmiş paylaşılan kitaplıkları ve Apple framework'lerini bir Go paketiyle dağıtın.
group: Araç zinciri
order: 59
---

Yerel bir kitaplığı purego ile yükleyen bir Go paketi, onu dizinindeki bir `nsgo-natives.yaml` ile dağıtır. Bir uygulama paketi içe aktardığında NSGo dosyaları doğrular, imzalar ve paketler. Uygulama yazarının başka bir şey yapması gerekmez.

macOS, Windows, Linux ve Android arm64 derlemelerinde cgo varsayılan olarak kapalıdır. Bir hedefte cgo kapalıyken `nsgo build` ve `nsgo check`, uygulamanın modülünden içe aktarılanlar dahil olmak üzere uygulama paketlerinde cgo'yu reddeder, bir bağımlılık cgo dosyaları olmadan derlenirse uyarır ve çalışmadığı bilinen yer tutucu uygulamaları reddeder; `nsgo add` eklenecek paketleri ve bağımlılıklarını aynı şekilde denetler. cgo olmadan SQLite için `github.com/mattn/go-sqlite3` yerine `github.com/ncruces/go-sqlite3`'ü, GORM için onun `gormlite` lehçesini kullanın. Bir uygulama gerçekten cgo'ya ihtiyaç duyuyorsa (SQLCipher ya da C/Objective-C bağlamaları gibi), `nsgo.yaml` içindeki [`build.cgo`](building/configuration.md#bayraklar-etiketler-ve-bağlayıcı-bayrakları) ile hedef başına açın. NSGo, bir cgo derlemesinin bağladığı paylaşımlı C kitaplıklarını kendiliğinden paketlemez ve ikili dosya bildirilmemiş sistem dışı paylaşımlı kitaplıklara bağlandığında `nsgo build` ile `nsgo package` hata vererek durur: onları statik bağlayın ya da bir `nsgo-natives.yaml` içinde, Linux paketlerini `linux` altında bildirin.

## Kitaplıkları bildirmek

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

- Paketin derlendiği her hedefi listeleyin; `[]` orada hiçbir şey gerekmediği anlamına gelir.
- Her kitaplığın bir `name`'i, pakette bir `path`'i veya bir https `url`'si, `sha256`'sı ve uygulamanın bildirimlerinde yer alan `licenses`'ı vardır.
- `macos_universal`, iki macOS girdisini `lipo` ile birleştirir.
- Android, HarmonyOS, watchOS, web ve mini programlar bu dosyadan hiçbir şey paketlemez.

## Paketlemek ve yüklemek

| Hedef | Kitaplığın gittiği yer |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, terminal | Yürütülebilir dosyanın yanı |
| iOS ve tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Kitaplığı, yürütülebilir dosyaya göre o klasörden yükleyin. İhtiyaç duyduğu her eş kitaplığı da bildirin.

## iOS ve tvOS framework'leri

Bir framework, doğru platform için, uygulamanın en düşük işletim sisteminden yeni olmayan, kurulum adı `@rpath/<Name>.framework/<Name>` olan bir arm64 dinamik kitaplık olmalıdır. NSGo onun `Info.plist`'ini yazar ve uygulamayla birlikte imzalar. `nsgo build -embed` henüz framework taşıyamaz.

## Linux paketleri

`linux`, uygulamanın `.deb` ve Arch paketinin bağımlı olması veya önermesi gereken sistem paketlerini adlandırır:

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

## Vendoring sırasında dosyaları korumak

`go mod vendor`'ın onları tutması için manifesti ve lisansları gömün:

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
