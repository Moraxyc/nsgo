---
title: 埋め込み
description: 自分の iOS、tvOS、Android、デスクトップ、Web のアプリに NSGo アプリを入れる。
group: ビルドとリリース
order: 88
---

埋め込みを使うと、既存のアプリを 1 画面ずつ NSGo に移せます。各ビューはそれぞれ独立したアプリを動かし、状態も別々です。

## 埋め込めるアプリをビルドする

埋め込めるアプリは普通のアプリで、`-embed` でビルドします。

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS と tvOS は `<Name>.xcframework` と `<Name>Resources`、Android は `<Name>.aar`、Web は `nsgo.json` のあるフォルダになります。`examples/embed-ios`、`embed-android`、`embed-desktop`、`embed-web` が各ホストの例です。

## iOS と tvOS

1. フレームワークを静的ライブラリとして（埋め込まずに）加え、リソースのフォルダをフォルダ参照として加えます。
2. 起動時に `NSGoStart()` を一度呼びます。
3. `NSGoView` を表示します。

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
view.dataDirectory = documents.path        // where storage lives
view.localeIdentifier = "de-CH"            // in place of the system's
view.setFontScale(1.3)
view.overrideUserInterfaceStyle = .dark
view.tokens = ["accent": "#cf222e"]        // over the app's theme
view.handle("time") { _, reply in reply(Date().description, nil) }
view.send("message", ["text": "Hello"])    // cx.OnHostEvent("message", …)
view.onOpenURL = { url in router.open(url) }
view.onError = { message in log(message) }
view.register(component: "host.badge") { context in Badge(context) }
```

- `params` や `dataDirectory` などの起動時の値は、ビューがウィンドウに入る前に設定します。
- ホストのプライバシーマニフェストに NSGo が使う API `CA92.1`、`C617.1`、`35F9.1` を宣言します（`-dynamic` のフレームワークは自分で持ちます）。
- `base/terminal` を使うアプリには `GhosttyVT.xcframework` も **Embed & Sign** で必要です。

### ウィジェット

アプリに `widgets` かライブアクティビティがあると、iOS のビルドは `<Name>Widgets` も書き出します。中の拡張は、あなたのターゲットがあなたのバンドル ID、チーム、App Group で署名します。

1. **Widget Extension** ターゲットを加え、Xcode が入れたファイルを削除します。
2. **Run Script** フェーズを一つだけ加えます：`"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`。
3. 次のビルド設定を入れます。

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

4. アプリのターゲットにも同じ App Group を加え、`App-Info.plist` の項目をその Info.plist に入れます。
5. `NSGoWidgetKit.xcframework` をアプリのターゲットに **Embed & Sign** で加えます。
6. ウィジェットやライブアクティビティにボタンがある場合は、そのインテントをアプリに含めます。`AppIntentsPackage` がすでにあれば、そこに加えます。

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- タップすると、エントリーのリンクでアプリが開きます。リンクにはあなたの URL スキームを使い、`view.send` でビューに渡します。
- Mac Catalyst では、アプリとウィジェット拡張ターゲットで **Mac Catalyst** と **App Sandbox**（`ENABLE_APP_SANDBOX = YES`）を有効にし、`NSGO_APP_GROUP[sdk=macosx*]` に `$(DEVELOPMENT_TEAM).com.example.host` のようなチームプレフィックス付きの App Group を設定します（`$(TeamIdentifierPrefix)` は Xcode が `Info.plist` で展開しないため使わないでください）。ライブアクティビティは iOS 専用です。

## Android

AAR を加え、ネイティブライブラリを展開したままにします。

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

コードかレイアウトで `NsgoView` を作ります。各ビューは最初にサイズを得るとアプリを起動し、`stop()` で終わります。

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

アクティビティの結果をすべてのビューに転送し、アプリが再起動しないようにアクティビティで構成変更を処理します。

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- ビューを画面から外してもアプリを動かし続けるには、`NsgoEngine` につなぎます。

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
app.attachToEngine(engine);
// Before taking the view off screen:
app.detachFromEngine();
// Reuse the same view later:
app.attachToEngine(engine);
// When the host ends the app:
engine.destroy();
```

- アクティビティが再作成される間もアプリを動かし続けるには、エンジンをフォアグラウンドサービスに持たせます。新しいビューは、前のビューが切り離された状態を引き継ぎます。別のビューと同時につないだビューは自分のサーフェスを開き、`destroySurface()` で終わります。各ビューの `surfaceId()` をエンジンの `engineId()` とともに保存しておけば、再作成されたアクティビティは `attachToEngine(engine, surfaceId)` で各ビューに元のサーフェスを引き継がせられます。再作成の際、古いビューは `detachFromEngine()` で切り離します。ビューは、アプリの関数が `nsgo.SetMainView` の前に作るシグナルを共有します（[例](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)）。
- ビューが 1 つもつながっていない間も、通知、Now Playing、PCM 出力、動画のフレーム取得、ネットワークの変化、許可済みのカメラとマイクは使えます。権限の要求や `microphone.RecordWAV` の開始など、アクティビティが必要なものはすぐに失敗します。
- `setBackgroundVideoPlaybackEnabled(true)` は、自分の `mediaPlayback` サービスと組み合わせて `core.Video` をバックグラウンドで再生し続けます。
- Google Play の更新確認には `com.google.android.play:app-update:2.1.0` を加え、そのクラスを残します（[ルール](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)）。
- `mobile.asset_packs` を使うときは、ビルドが `asset-packs/` に書く各モジュールを Gradle の settings で include し、アプリの `assetPacks` に並べ、`com.google.android.play:asset-delivery` を加えます。これで Play がダウンロードし終えた `fast-follow` パックを読めます（[ストアのアセットパック](building/stores.md#ストアのアセットパック)）。
- サインインのセッションには、アクティビティにコールバックのスキームを宣言し、そのリンクを `view.openLink` に転送します。
- AAR は `file_types` を登録しません。Activity に独自の `VIEW` フィルターを宣言し、書類はホスト側で開いてください。
- アプリの `widgets` は AAR に入り、ホストのビルドがマージするので、プロバイダーは書きません。ウィジェットをタップするとホストのランチャーアクティビティが開き、エントリーのリンクがインテントのデータに入ります。`onCreate` と `onNewIntent` でそれを `view.openLink` に渡します。別のアクティビティを開くには、application の `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` に完全修飾名で指定します。タップでそのアクティビティがタスクの最前面に来て、上にあるアクティビティは閉じます。同梱の Android ランタイムが埋め込みホストのウィジェットより古い NSGo は、警告を出してウィジェットを AAR から外します。

## デスクトップ

Go のホストは各ビューの `Handle` を自分のウィンドウに入れます。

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
handle := view.Handle() // an NSView, GtkWidget or child window
```

ホストを `nsgo dev` で実行すると、各ビューはアプリのウインドウと同じく、ビルドや描画の失敗を表示し、Command または Control+R で再読み込みします。

## Web

ページは要素にアプリをマウントし、そのホストになります。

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
player.hostEvent("message", { text: "Hello from the page" });
</script>
```

- `host` オプションがなければ、ローダーは `web.host` で指定したモジュールを使います。

```yaml
web:
  host: host.js
```

- `appearance`、`locale`、`fontScale` はブラウザの設定の代わりになり、プレーヤーの setter であとから変えられます。
- `onProgress` は読み込みのバーを置き換えます。
- `onPanic({ message, stack, code })` はアプリのパニックを、ランタイムの `panic:` または `fatal error:` の行とゴルーチンのトレースとともに受け取り、`onExit(code)` は `onPanic` の後に Go プログラムの終了を受け取ります。`web.host` のモジュールもどちらもエクスポートできます。
- ストレージはページのオリジンに属し、アプリはページの履歴とタイトルに触れません。

## ホストチャネル

`core.Host` はすべてのホストが実装する約束で、値は JSON として渡ります。

- `cx.HostParams()` は起動パラメータを読みます。
- `cx.OnHostEvent` はホストが送るイベントを受け取ります。
- `cx.CallHost` はホストのハンドラを呼んで答えを受け取り、`cx.PostHost` は答えなしで呼びます。
- `Host.HandleOpenURL` は `cx.OpenURL` を先に見て、システムが開くかを決めます。

## ネイティブコンポーネント

`core.Native` はホストが作ったビューを表示します。

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

iOS では `register(component:)`、Android では `registerComponent`、デスクトップでは `nsgo.Component` で登録します。Web にはありません。

## 設定

`tokens` は `accent` などのロールでテーマの色を上書きします。ホストは言語、文字サイズ、外観、データフォルダも設定し、エラーを受け取ります。パニックで止まるのはそのビューのアプリだけで、新しいビューを作れば再起動できます。`-embed` はウィンドウ、メニュー、トレイアイコンを作りません。それらはホストのものです。
