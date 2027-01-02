---
title: 原生函式庫
description: 隨 Go 包附帶預編譯的共享程式庫和 Apple framework。
group: 工具鏈
order: 59
---

透過 purego 載入原生函式庫的 Go 套件，在自己的目錄裡放一個 `nsgo-natives.yaml` 來附帶它。應用程式匯入這個套件時，NSGo 會校驗、簽署並打包這些檔案，應用程式作者無需任何額外步驟。

macOS、Windows、Linux 和 Android arm64 的建置預設停用 cgo。對停用 cgo 的目標，`nsgo build` 和 `nsgo check` 不允許應用程式套件使用 cgo，包括從應用程式模組匯入的套件；如果相依套件在不使用其 cgo 檔案的情況下建置，工具會發出警告；對於已知無法運作的樁程式則會拒絕。`nsgo add` 也會對預計加入的套件及其相依套件執行同樣檢查。不使用 cgo 時，SQLite 請用 `github.com/ncruces/go-sqlite3`，GORM 則用它的 `gormlite` 方言，取代 `github.com/mattn/go-sqlite3`。若應用程式確實需要 cgo（例如 SQLCipher 或 C/Objective-C 繫結），可在 `nsgo.yaml` 中透過 [`build.cgo`](building/configuration.md#參數標籤與連結器參數) 按目標啟用。NSGo 不會自動打包 cgo 建置所連結的 C 共享函式庫，且當二進位檔動態連結了未宣告的非系統共享函式庫時，`nsgo build` 與 `nsgo package` 會報錯中止：請靜態連結，或在 `nsgo-natives.yaml` 中宣告，Linux 套件寫在 `linux` 下。

## 宣告程式庫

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

- 列出這個套件能建置的每個目標；`[]` 表示該目標不需要程式庫。
- 每個程式庫有 `name`、包內的 `path` 或 https 的 `url`（二選一）、`sha256` 和 `licenses`，許可證會寫入應用程式的宣告檔案。
- `macos_universal` 用 `lipo` 合併兩個 macOS 條目。
- Android、鴻蒙、watchOS、Web 和小程式不會從這個檔案打包任何內容。

## 打包與載入

| 目標 | 程式庫的位置 |
| --- | --- |
| macOS | `<app>.app/Contents/Frameworks` |
| Windows、Linux、終端機 | 可執行檔案旁邊 |
| iOS 和 tvOS | `<app>.app/Frameworks/<Name>.framework/<Name>` |

從這個目錄載入程式庫，路徑相對於可執行檔案。它依賴的其他程式庫也要一併宣告。

## iOS 與 tvOS framework

framework 必須是對應平台的 arm64 動態程式庫，最低系統版本不高於應用程式的，install name 為 `@rpath/<Name>.framework/<Name>`。NSGo 會寫出它的 `Info.plist`，並與應用程式一起簽署。`nsgo build -embed` 暫時不能攜帶 framework。

## Linux 軟體套件

`linux` 指定應用程式的 `.deb` 和 Arch 包應依賴或推薦的系統軟體套件：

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

## vendor 時保留檔案

嵌入清單和許可證，讓 `go mod vendor` 保留它們：

```go
import "embed"

//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS
```
