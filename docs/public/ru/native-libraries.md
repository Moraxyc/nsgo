---
title: Нативные библиотеки
description: Поставляйте собранные разделяемые библиотеки и фреймворки Apple вместе с пакетом Go.
group: Инструменты
order: 59
---

Пакет Go, загружающий нативную библиотеку через purego, поставляет её вместе с `nsgo-natives.yaml` в своей папке. Когда приложение импортирует пакет, NSGo проверяет файлы, подписывает и упаковывает их. Автору приложения ничего делать не нужно.

При сборке для macOS, Windows, Linux и Android arm64 cgo по умолчанию отключён. Если cgo для цели отключён, `nsgo build` и `nsgo check` запрещают cgo в пакетах приложения, в том числе в импортируемых пакетах его модуля, предупреждают, если зависимость собирается без своих cgo-файлов, и отклоняют заведомо нерабочие заглушки; `nsgo add` применяет те же проверки к добавляемым пакетам и их зависимостям. Для SQLite без cgo используйте `github.com/ncruces/go-sqlite3` или его диалект `gormlite` для GORM вместо `github.com/mattn/go-sqlite3`. Если приложению действительно нужен cgo (например, для SQLCipher или привязок C/Objective-C), включите его для нужных целей через [`build.cgo`](building/configuration.md#флаги-теги-и-флаги-линковщика) в `nsgo.yaml`. Разделяемые C-библиотеки, с которыми линкуется сборка с cgo, NSGo сам не упаковывает, а `nsgo build` и `nsgo package` завершаются ошибкой, если бинарный файл динамически ссылается на необъявленные несистемные разделяемые библиотеки: линкуйте их статически или объявите в `nsgo-natives.yaml`, а их пакеты Linux — в `linux`.

## Объявление библиотек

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

- Перечислите все цели, для которых собирается пакет; `[]` означает, что там ничего не нужно.
- У каждой библиотеки есть `name`, `path` в пакете или https-адрес `url`, её `sha256` и `licenses`, которые попадают в уведомления приложения.
- `macos_universal` объединяет две записи macOS через `lipo`.
- Android, HarmonyOS, watchOS, веб и мини-программы ничего не упаковывают из этого файла.

## Упаковка и загрузка

| Цель | Куда попадает библиотека |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows, Linux, терминал | Рядом с исполняемым файлом |
| iOS и tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

Загружайте библиотеку из этой папки относительно исполняемого файла. Объявите и все библиотеки, от которых она зависит.

## Фреймворки iOS и tvOS

Фреймворк должен быть динамической библиотекой arm64 для нужной платформы, не новее минимальной ОС приложения, с именем установки `@rpath/<Name>.framework/<Name>`. NSGo пишет его `Info.plist` и подписывает вместе с приложением. `nsgo build -embed` пока не умеет переносить фреймворки.

## Пакеты Linux

`linux` называет системные пакеты, от которых должны зависеть или которые должны рекомендовать `.deb` и пакет Arch приложения:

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

## Сохранение файлов при вендоринге

Встройте манифест и лицензии, чтобы `go mod vendor` их сохранил:

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
