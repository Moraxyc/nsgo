---
title: 網頁檢視、影片與相機
description: 在應用程式內顯示網頁、播放影片和預覽相機畫面。
group: 核心概念
order: 25
---

## 網頁檢視

`core.WebView` 顯示網頁或 HTML。

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- 繫結 `core.Ref` 後可以呼叫 `Load`、`Reload`、`GoBack`、`GoForward` 和 `Evaluate`。
- `OnNavigationStateChange` 報告 URL、標題和歷史記錄。
- `UserAgent` 替換使用者代理；`UserAgentSuffix` 在後面追加。
- `InjectedJavaScriptBeforeContent` 在頁面自己的指令碼之前執行指令碼。
- 從第一幀起就處於 `DisplayNone` 下的檢視不會建立，首次顯示前什麼也不載入，使用者從未開啟的分頁因此不佔用網頁行程；要提前載入頁面，對它的 `Ref` 呼叫 `Reload`。之後再隱藏的檢視會繼續執行。Linux 上頁面總要等到顯示才載入。
- `RunInBackground` 讓頁面在檢視看不見時（例如視窗隱藏時）繼續執行，適用於 macOS 14、iOS 17 及以上。不設定時，WebKit 會在頁面最後一次顯示的幾分鐘後，或從未顯示過的頁面載入幾秒後，把它連同計時器一起暫停。設定後計時器仍會像瀏覽器的背景分頁那樣變慢，iOS 也仍會在背景暫停整個應用。Windows、Linux、Android 和 Web 不會因為頁面看不見而暫停它。

tvOS 和小程式沒有網頁檢視：那裡 `cx.Env().HasWebView()` 為 false，檢視會透過 `OnError` 報錯。在這些目標上請顯示別的內容。

### 權限與限制

- **相機和麥克風**：把 `Media` 設為 `core.WebCamera`、`core.WebMicrophone` 或兩者，並在 `nsgo.yaml` 中宣告權限（[系統權限](permissions.md)）。在 Web 上只有其他網站的頁面能擷取，HTML 沒有來源，不能擷取。
- **指標鎖定**：在 macOS、Windows、Linux 和 Web 上，頁面可以像在瀏覽器裡一樣在點擊後鎖定指標，供遊戲或 3D 檢視器使用，按 Escape 釋放。Mac App Store 建置（`nsgo build -channel store`）和 iOS 會拒絕：WebKit 只能透過私有 API 允許，App 審查可能不通過。Android 的網頁檢視也會拒絕。
- **頁面能載入什麼**：`Subresources` 限制指令碼、圖片和請求，比如對不是你寫的 HTML 用 `&core.WebSubresources{Schemes: []string{"data"}}`。
- **頁面能去哪裡**：`AllowNavigation` 把一個視圖限制在 `[]string{"example.com", "*.example.com"}` 這樣的主機上：它的來源、`Ref.Load` 以及頂層導覽到的頁面。在有 `Access` 的作用域中，它收窄作用域授予的主機，從不放寬；空清單拒絕所有網頁。清單未包含的基礎 URL 會從 HTML 中去掉；在 `WebViewCapabilities().FilterNavigation` 為 false 的目標（Web）上，除非清單是 `"*"`，URL 來源會以 `core.ErrWebRestrictionUnsupported` 失敗關閉。
- **彈窗**：`OnOpenWindow` 接收新視窗請求，由你開啟 URL 或忽略。
- **全螢幕**：頁面和帶有 `allow="fullscreen"` 的框架可以像在瀏覽器中一樣讓元素全螢幕顯示，`OnFullScreenChange` 會告知應用程式何時進入與離開。macOS 和 iOS 以獨立的視窗顯示該元素。Windows 和 Linux 上應用程式的視窗會進入全螢幕，但元素只填滿檢視，因此在它離開之前要讓檢視填滿視窗。Android 上該元素會覆蓋 activity 的視窗並隱藏系統列，按返回或隱藏檢視都會讓它離開；嵌入你的應用程式的宿主無須為此編寫程式碼。
- **下載**：`OnDownload` 把檔案儲存到應用程式的資料目錄；沒有它時下載會被取消。
- **聲音**：`Muted` 讓頁面靜音。
- **手機版面配置**：`Mobile` 在桌面上以手機的方式顯示頁面。
- **開發者工具**：除 `nsgo build` 的發布建置外，都可以用引擎的開發者工具開啟頁面：macOS 13.3、iOS 16.4 及以上用 Safari 的「開發」選單，Windows 和 Linux 用頁面右鍵選單裡的「檢查」，Android 用 `chrome://inspect`。要在發布建置裡也允許，例如給測試人員的版本，設定 `Inspectable`。

## 影片

`core.Video` 用平台的播放器播放檔案或 URL。

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`、`Rate` 和 `Muted` 控制播放，它們的 `Func` 形式跟隨 訊號。`OnPlay` 和 `OnPause` 報告內建控制項的操作，請據此同步你的狀態。
- `OnLoad` 給出 `VideoInfo`，比如能否調節倍速。
- `Headers` 在 Android、Apple 平台和 Linux 上傳送 HTTP 請求頭，比如 `Referer`。
- `AudioSource` 在 Apple 平台上從單獨的檔案播放聲音。
- 透明影片：Apple 平台用帶 alpha 的 HEVC，Linux 和支援的瀏覽器用帶 alpha 的 VP9 WebM。保不住 alpha 時，`OnError` 收到 `Reason` 為 `core.MediaErrorAlphaUnsupported` 的 `*core.MediaError`。

在 Linux 上，影片需要 GStreamer 外掛，倍速需要 `scaletempo`，HTTP 需要 `souphttpsrc`。

## 相機預覽

`core.CameraPreview` 在 macOS 上把即時相機畫面放進你的版面配置。

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` 從 `cx.Env().Cameras()` 中選擇相機；留空表示預設相機。
- 首次顯示時會請求相機權限，需要 `apple.info` 中的 `NSCameraUsageDescription`。被拒絕時 `OnError` 收到 `core.CodeDenied`。
- `cx.Env().CanPreviewCamera()` 說明平台是否支援。
