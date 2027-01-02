---
title: 系統整合
description: 登入時啟動、開啟文件和連結、接收分享、QuickLook 預覽和輕 App。
group: 建置與發佈
order: 82
---

## 登入時啟動

`desktop.SetLaunchAtLogin(cx, on)` 讓應用程式在登入時啟動，`desktop.LaunchAtLogin(cx, done)` 讀取這個設定。`desktop.LaunchedAtLogin(cx)` 說明這次啟動是否來自登入，便於隱藏啟動。Flatpak 會透過 portal 詢問使用者。Snap 需要自己宣告自啟動檔案：

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Flatpak 預設讀不到這個設定：`desktop.LaunchAtLogin` 回傳本次執行中 portal 的最後一次答覆，重新啟動後在應用程式重新設定之前回傳 false。要讀取系統裡的實際狀態（包括在應用程式外所做的變更），請在你自己保存的 `flatpak/<id>.yml` 副本的 `finish-args` 中加上自動啟動資料夾，因為每次建置都會重寫該檔案：

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

`nsgo build` 產生的 `.flatpak` 沒有這項權限，使用者可以用 `flatpak override --user --filesystem=xdg-config/autostart:ro <id>` 授予。

## 檔案型別

`file_types` 註冊應用程式能開啟的文件，支援 macOS、Windows、Linux、iOS、Android 和 HarmonyOS：

```yaml
file_types:
  - name: Flow File
    extensions: [flow]
    # id: dev.example.hello.flow   # 預設為 <id>.<第一個副檔名>；用別人的 ID 則匯入該型別
    # icon: assets/Flow.icns       # macOS 文件圖示；也可用正方形 PNG
    # role: viewer                 # 預設為 editor
    # conforms: [public.json]      # 預設為 public.data
    # mime: [application/json]     # 已有的 MIME 型別；省略時 Linux 自行推斷
```

應用程式透過 `desktop.OnOpenFiles` 接收它們，應用程式已在執行時也一樣：

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- 在 Windows 和 Linux 上，啟動參數中的檔案路徑會被開啟；`nsgo.LaunchFiles(parse)` 讓命令列應用程式自己決定哪些參數是檔案。
- iOS、Android 和 HarmonyOS 會把文件複製成臨時檔案；要保留請移到 `cx.DataDir()`。
- Android 依媒體類型而不是副檔名挑選應用程式：登記了自訂副檔名的應用程式，會出現在所有類型不明的檔案的開啟方式裡。若不想這樣，就在 `platforms` 裡不列 `android`。
- `desktop.AddRecentFile` 加入"最近開啟"和跳轉清單。
- `desktop.SetDockMenu` 設定程式塢或工作列圖示上的操作。
- `desktop.SetAppIcon` 在執行時更換程式塢或視窗工作列按鈕上的 App 圖示，傳 `nil` 恢復打包的圖示；更換只維持到 App 結束，要保留就在啟動時再設一次，Linux 上 `desktop.CanSetAppIcon` 為 false。

## 連結

`url_schemes` 給應用程式自己的連結，比如 `myapp://settings`：

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # 完整應用的 HTTPS 主機
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- 在手機上用 `mobile.OnOpenLinks`。
- 任何人都能構造這樣的連結：請檢查它，並在它改變任何東西之前詢問使用者。
- 用 `xcrun simctl openurl booted myapp://settings` 或 `adb shell am start -a android.intent.action.VIEW -d myapp://settings` 試一試，測試中用 `app.OpenLinks`。
- `app_links` 列出 iOS 通用連結的 HTTPS 主機。每個主機必須提供指明該應用程式的 `apple-app-site-association` 檔案（[Apple 的指南](https://developer.apple.com/documentation/xcode/supporting-associated-domains)）。
- `mobile.OpenedURL(cx)` 讀取開啟應用程式的連結。

## Android App Links

同樣的 `app_links` 讓 HTTPS 連結在 Android 應用程式中開啟：

```yaml
app_links: [example.com, shop.example.com]
```

帶路徑的項目只認領該路徑，結尾加 `*` 則認領以它開頭的所有路徑：`example.com/invite`、`example.com/orders/*`。在 iOS 上由主機的 `apple-app-site-association` 檔案決定路徑。

每個主機需要提供 `/.well-known/assetlinks.json`，寫明應用程式 ID 和證書指紋（[Android 的指南](https://developer.android.com/training/app-links/verify-applinks)）。

## 接收 Android 分享

列出應用程式從分享面板接受的型別，再用 [`mobile.OnShared`](../services.md#開啟連結與檔案) 接收：

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## 接收 iOS 分享

`build` 會新增一個分享擴充，儲存分享的內容，應用程式下次開啟時用 `mobile.OnShared` 接收：

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # share_open_app: true  # 儲存分享後開啟應用；需要 url_schemes
  # app_group: group.com.example.app  # 預設為 group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- 打套件 IPA 時，在描述檔案中給 `<id>` 和 `<id>.share` 同一個 App Group。
- iOS 不允許分享擴充開啟它的應用程式。`share_open_app: true` 透過一條未公開的途徑做到，App Review 可能拒絕。
- 擴充的文字可以[翻譯](../localization.md#nsgo-自己的文字)。

## QuickLook 預覽

在 macOS 上，訪達可以用 NSGo 檢視預覽應用程式的文件並生成縮圖：

```yaml
quicklook:
  main: ./cmd/quicklook      # Go main package calling nsgo.RunQuickLook
  # id: dev.example.app.quicklook  # <id>.quicklook by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
quicklook_thumbnail:
  main: ./cmd/thumbnail      # Go main package calling nsgo.RunQuickLookThumbnail
  # id: dev.example.app.thumbnail  # <id>.thumbnail by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
```

預覽的套件呼叫 `nsgo.RunQuickLook(Preview)`，得到檔案路徑；縮圖的套件呼叫 `nsgo.RunQuickLookThumbnail(Thumbnail)`，得到路徑和尺寸。兩者都在沙盒中執行，只能讀取那個檔案。縮圖不能繪製 GPU 檢視、影片或網頁。

## 輕 App（App Clip）

輕 App 是 iOS 應用程式的一小部分，從連結、二維碼或 NFC 標籤執行，無需安裝：

```yaml
app_clip:
  main: ./clip              # 輕 App 的 main 包，預設為應用自己的
  domains: [example.com]    # 哪些域名的連結開啟它
  # name: Hello Clip        # 預設為 "<name> Clip"
  # id: dev.example.hello.Clip  # 預設為 <id>.Clip
  # minimum: "17.0"         # 預設 16.0；17.0 在只從連結開啟時允許 100 MB
  # notifications: true     # 請求一天內的通知
  # location: true          # 讓輕 App 確認開啟它的位置
```

- `mobile.OpenedURL` 讀取開啟它的連結；`mobile.IsAppClip` 說明程式碼是否作為輕 App 執行。
- 輕 App 最大 15 MB（iOS 17 起只由連結開啟時為 100 MB）；使用 `ui` 的輕 App 約 11 MB。
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` 單獨執行它。
- 輕 App 需要付費的 Apple 開發者團隊。上架 App Store 時用 `sign.clip_profile` 簽署。
- `mobile.ShowAppClipOverlay` 推薦完整應用程式。

要把資料交給完整應用程式，共用一個 App Group；兩者會使用同樣的 `cx.DataDir()` 和 `cx.Storage()`：

```yaml
apple:
  app_group: group.dev.example.hello
```

見 `examples/appclip`。

## 小工具與即時動態

`build` 和 `dev` 用 Xcode 的 Swift 編譯器編譯小工具擴充。打套件 IPA 時，給 `<id>` 和 `<id>.widgets` 同一個 App Group，並用 `sign.widgets_profile` 為擴充簽署。Android 無需額外設定。見[小工具](../widgets.md)和[即時動態](../live-activities.md)。
