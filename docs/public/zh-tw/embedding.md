---
title: 嵌入
description: 把 NSGo 應用程式放進你自己的 iOS、tvOS、Android、桌面或 Web 應用程式中。
group: 建置與發佈
order: 88
---

嵌入讓現有應用程式一次遷移一個介面到 NSGo。每個檢視執行一份獨立的應用程式，有自己的狀態。

## 建置可嵌入的應用程式

可嵌入的應用程式就是普通應用程式，用 `-embed` 建置：

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS 和 tvOS 得到 `<Name>.xcframework` 和 `<Name>Resources`，Android 得到 `<Name>.aar`，Web 得到帶 `nsgo.json` 的目錄。`examples/embed-ios`、`embed-android`、`embed-desktop` 和 `embed-web` 展示了各種宿主。

## iOS 與 tvOS

1. 把 framework 作為靜態程式庫新增（不嵌入），把資源目錄作為資料夾引用新增。
2. 啟動時呼叫一次 `NSGoStart()`。
3. 顯示一個 `NSGoView`：

```swift
import Embedded
import UIKit

@main
final class AppDelegate: UIResponder, UIApplicationDelegate {
	func application(_ app: UIApplication, didFinishLaunchingWithOptions: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
		NSGoStart()
		return true
	}
}

let view = NSGoView(frame: .zero)
view.params = ["user": "Ada"]              // cx.HostParams()
view.dataDirectory = documents.path        // 儲存所在的位置
view.localeIdentifier = "de-CH"            // 替換系統語言
view.setFontScale(1.3)
view.overrideUserInterfaceStyle = .dark
view.tokens = ["accent": "#cf222e"]        // 覆蓋應用主題
view.handle("time") { _, reply in reply(Date().description, nil) }
view.send("message", ["text": "Hello"])    // cx.OnHostEvent("message", …)
view.onOpenURL = { url in router.open(url) }
view.onError = { message in log(message) }
view.register(component: "host.badge") { context in Badge(context) }
```

- `params`、`dataDirectory` 等啟動參數要在檢視加入視窗前設定。
- 宿主的隱私清單需要宣告 NSGo 使用的 API：`CA92.1`、`C617.1` 和 `35F9.1`（`-dynamic` framework 自帶宣告）。
- Go 程式碼要連結 C 函式庫時，照 cgo 的方式傳：`CGO_LDFLAGS="-L<目錄> -l<函式庫>"`。`-slices` 只建置該函式庫具備的切片：`device`、`simulator` 或 `catalyst`，可以帶架構（`-slices device,simulator/arm64`）。
- 一個行程只能有一份 Go 執行階段。宿主如果已經連結了一個 Go 靜態函式庫，改為在應用程式的 main 套件裡引入那個函式庫的匯出套件，讓 `NSGoStart` 和宿主自己的匯出都來自這一個 framework。
- 使用 `base/terminal` 的應用程式還需要 `GhosttyVT.xcframework`，選擇 **Embed & Sign**。

### 小工具

應用程式有 `widgets` 或即時動態時，iOS 建置還會寫出 `<Name>Widgets`。其中的擴充功能由你自己的 target 簽署，用你的 Bundle ID、團隊和 App Group：

1. 加入一個 **Widget Extension** target，刪掉 Xcode 在其中產生的檔案。
2. 只給它一個 **Run Script** 階段：`"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`。
3. 設定這些建置設定：

   ```
   // The project
   NSGO_APP_GROUP = group.com.example.host
   NSGO_APP_GROUP[sdk=macosx*] = $(DEVELOPMENT_TEAM).com.example.host  // Mac Catalyst

   // The widget extension target
   INFOPLIST_FILE = EmbeddedWidgets/Widgets-Info.plist
   CODE_SIGN_ENTITLEMENTS = EmbeddedWidgets/Widgets.entitlements
   ENABLE_APP_SANDBOX = YES
   ENTITLEMENTS_DESTINATION = Signature
   CODE_SIGN_INJECT_BASE_ENTITLEMENTS[sdk=iphonesimulator*] = NO
   ENABLE_USER_SCRIPT_SANDBOXING = NO
   ```

4. 給應用程式 target 也加上該 App Group，並把 `App-Info.plist` 的條目放進它的 Info.plist。
5. 把 `NSGoWidgetKit.xcframework` 加到應用程式 target，選擇 **Embed & Sign**。
6. 小工具和即時動態裡有按鈕時，把它們的 intent 包含進應用程式；應用程式已有 `AppIntentsPackage` 就加到其中：

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- 點按小工具會用條目的連結開啟你的應用程式，連結要用你自己的 URL scheme；用 `view.send` 轉給視圖。
- 用於 Mac Catalyst 時，在應用程式和小工具擴充功能 target 上開啟 **Mac Catalyst** 與 **App Sandbox**（`ENABLE_APP_SANDBOX = YES`），並將 `NSGO_APP_GROUP[sdk=macosx*]` 設為帶團隊前綴的 App Group，例如 `$(DEVELOPMENT_TEAM).com.example.host`（不要使用 `$(TeamIdentifierPrefix)`，Xcode 不會在 `Info.plist` 中展開它）。即時動態僅支援 iOS。

## Android

新增 AAR，並保持原生函式庫解壓：

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

在程式碼或版面配置中建立 `NsgoView`。每個檢視在第一次獲得尺寸時啟動應用程式；`stop()` 結束它。

```java
NsgoView app = new NsgoView(context);
app.setParams(Map.of("user", "Ada"));
app.setStorageDirectory(dir);
app.setLocale(Locale.forLanguageTag("de-CH"));
app.setFontScale(1.3f);
app.setAppearance(NsgoView.APPEARANCE_DARK);
app.setTokens(Map.of("accent", "#cf222e"), null);
app.handle("time", (data, reply) -> reply.resolve(now()));
app.handle("tapped", (data, reply) -> status.setText("tapped " + ((Map<?, ?>) data).get("count")));
app.setOpenUrlHandler(url -> router.open(url));
app.setErrorListener(message -> log(message));
app.registerComponent("host.badge", Badge::new);
```

把 Activity 的結果轉發給每個檢視，並在 Activity 中處理配置變化，避免應用程式重啟：

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- 要讓檢視離開螢幕而應用程式繼續執行，把它連線到 `NsgoEngine`：

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
app.attachToEngine(engine);
// 移走檢視前：
app.detachFromEngine();
// 稍後複用同一個檢視：
app.attachToEngine(engine);
// 宿主結束應用時：
engine.destroy();
```

- 要讓應用程式在 activity 重建期間繼續執行，由前景服務持有引擎。新檢視從舊檢視分離處接著顯示；在另一個檢視仍連線時連線的檢視會開啟自己的 surface，用 `destroySurface()` 結束。將各檢視的 `surfaceId()` 與引擎的 `engineId()` 一起儲存，重建後的 activity 就能用 `attachToEngine(engine, surfaceId)` 讓每個檢視接回自己的 surface；重建時舊檢視要用 `detachFromEngine()` 分離。各檢視共用應用程式函式在 `nsgo.SetMainView` 之前建立的訊號（[範例](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)）。
- 沒有檢視連線時，通知、Now Playing、PCM 輸出、影片取格、網路變化，以及使用者已授權的相機和麥克風照常可用。只有 activity 才能做的事，例如請求權限或開始 `microphone.RecordWAV`，會立即失敗。
- `setBackgroundVideoPlaybackEnabled(true)` 配合你自己的 `mediaPlayback` 服務，讓 `core.Video` 在後臺繼續播放。
- 要檢查 Google Play 更新，新增 `com.google.android.play:app-update:2.1.0` 並保留它的類（[規則](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)）。
- 使用 `mobile.asset_packs` 時，在 Gradle 的 settings 裡 include 建置寫在 `asset-packs/` 下的每個模組，把它們列進應用的 `assetPacks`，並新增 `com.google.android.play:asset-delivery`，Play 下載完 `fast-follow` 套件後即可讀取（[商店資源套件](building/stores.md#商店資源套件)）。
- 要使用登入會話，在 Activity 上宣告回呼 scheme，並把它的連結轉發給 `view.openLink`。
- AAR 不會註冊 `file_types`：請在 Activity 上宣告自己的 `VIEW` 篩選器，並由宿主開啟文件。
- 應用程式的 `widgets` 隨 AAR 一起提供，由宿主的建置合併，宿主無需撰寫 provider。點按小工具會開啟宿主的啟動 Activity，條目的連結作為 intent 的資料；在 `onCreate` 和 `onNewIntent` 中把它傳給 `view.openLink`。要開啟其他 Activity，在 application 的 `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` 中寫明它的完整類別名稱；點按會把它帶到所在任務的最上層，並關閉其上的 Activity。內建 Android 執行階段早於嵌入宿主小工具支援的 NSGo 會發出警告，並把小工具排除在 AAR 之外。

## 桌面

Go 宿主把每個檢視的 `Handle` 放進自己的視窗：

```go
channel := core.NewHost()
channel.SetParams(map[string]any{"user": "Ada"})
channel.Handle("time", func(c *core.HostCall) { c.Resolve(time.Now().Format("15:04:05")) })
channel.HandleOpenURL(func(url string, answer func(bool)) {
	answer(strings.HasPrefix(url, "https://example.com/orders/"))
})

view := nsgo.NewView(app.Root, nsgo.HostChannel(channel), nsgo.DataDir(dataDir))
defer view.Close()

view.SetTokens(core.Tokens{Values: map[string]string{"accent": "#cf222e"}})
view.SetLocale("de-CH")
view.SetFontScale(1.3)
view.SetAppearance(core.AppearanceDark)
handle := view.Handle() // NSView、GtkWidget 或子視窗
```

用 `nsgo dev` 執行宿主時，它的視圖會像應用程式的視窗一樣顯示建置和繪製失敗，並可用 Command 或 Control+R 重新載入。

## Web

頁面把應用程式掛載到一個元素中，並充當它的宿主：

```html
<div id="app"></div>
<script type="module">
const url = new URL("./Embedded-0.1.0-web/nsgo.json", location.href);
const config = await (await fetch(url)).json();
const { mount } = await import(new URL(config.loader, url));

const player = await mount(document.getElementById("app"), url.href, {
	config,
	params: { user: "Ada" },
	host: {
		call(name) {
			if (name === "time") return new Date().toLocaleTimeString();
			throw new Error(`no host function ${name}`);
		},
		post(name, data) { console.log(name, data); },
		openURL(url) { return url.startsWith("https://example.com/orders/"); },
	},
});
player.hostEvent("message", { text: "來自頁面的問候" });
</script>
```

- 沒有 `host` 選項時，載入器使用 `web.host` 指定的模組：

```yaml
web:
  host: host.js
```

- `appearance`、`locale` 和 `fontScale` 替代瀏覽器的設定；播放器的 setter 之後可以修改它們。
- `onProgress` 替換載入進度條。
- `onPanic({ message, stack, code })` 接收應用的 panic，附上執行時的 `panic:` 或 `fatal error:` 那一行和 goroutine 追蹤；`onExit(code)` 在 `onPanic` 之後接收其 Go 程式的結束。`web.host` 模組也可以匯出兩者。
- 儲存屬於頁面所在的源。應用程式不會變更頁面的歷史記錄和標題。

## 宿主通道

`core.Host` 是每個宿主都實現的約定。值以 JSON 的方式傳遞。

- `cx.HostParams()` 讀取啟動參數。
- `cx.OnHostEvent` 接收宿主傳送的事件。
- `cx.CallHost` 呼叫宿主的處理函式並得到答覆；`cx.PostHost` 呼叫但不需要答覆。
- `Host.HandleOpenURL` 先看到 `cx.OpenURL`，並決定系統是否開啟它。

## 原生元件

`core.Native` 顯示由宿主建立的檢視：

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

在 iOS 上用 `register(component:)` 註冊，Android 上用 `registerComponent`，桌面上用 `nsgo.Component`。Web 沒有原生元件。

## 設定

`tokens` 按角色覆蓋主題顏色，比如 `accent`。宿主還設定語言、文字大小、外觀和資料目錄，並接收錯誤。panic 只會停止那個檢視的應用程式；新建一個檢視即可重啟。`-embed` 不生成視窗、選單或托盤圖示：這些屬於宿主。
