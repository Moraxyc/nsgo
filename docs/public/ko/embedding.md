---
title: 임베딩
description: 직접 만든 iOS, tvOS, Android, 데스크톱, 웹 앱 안에 NSGo 앱을 넣습니다.
group: 빌드와 배포
order: 88
---

임베딩으로 기존 앱을 한 화면씩 NSGo로 옮길 수 있습니다. 각 뷰는 독립된 앱을 실행하며 상태도 따로입니다.

## 임베드할 앱 빌드

임베드할 앱은 평범한 앱이며 `-embed`로 빌드합니다.

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS와 tvOS는 `<Name>.xcframework`와 `<Name>Resources`를, Android는 `<Name>.aar`를, 웹은 `nsgo.json`이 있는 폴더를 얻습니다. `examples/embed-ios`, `embed-android`, `embed-desktop`, `embed-web`이 각 호스트의 예입니다.

## iOS와 tvOS

1. 프레임워크를 정적 라이브러리로(임베드하지 않고) 추가하고, 리소스 폴더를 폴더 참조로 추가합니다.
2. 시작할 때 `NSGoStart()`를 한 번 호출합니다.
3. `NSGoView`를 보여 줍니다.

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

- `params`나 `dataDirectory` 같은 시작 값은 뷰가 창에 들어가기 전에 정합니다.
- 호스트의 개인정보 매니페스트에 NSGo가 쓰는 API `CA92.1`, `C617.1`, `35F9.1`을 선언합니다(`-dynamic` 프레임워크는 자체적으로 가짐).
- `base/terminal`을 쓰는 앱에는 `GhosttyVT.xcframework`도 **Embed & Sign**으로 필요합니다.

### 위젯

앱에 `widgets`나 실시간 현황이 있으면 iOS 빌드는 `<Name>Widgets`도 만듭니다. 그 안의 확장은 여러분의 타깃이 여러분의 번들 ID, 팀, App Group으로 서명합니다.

1. **Widget Extension** 타깃을 추가하고 Xcode가 넣은 파일을 지웁니다.
2. **Run Script** 단계를 하나만 둡니다: `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. 다음 빌드 설정을 넣습니다.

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

4. 앱 타깃에도 같은 App Group을 주고, `App-Info.plist`의 항목을 앱의 Info.plist에 넣습니다.
5. `NSGoWidgetKit.xcframework`를 앱 타깃에 **Embed & Sign**으로 추가합니다.
6. 위젯과 실시간 현황에 버튼이 있으면 그 인텐트를 앱에 포함합니다. 이미 `AppIntentsPackage`가 있으면 거기에 추가합니다.

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- 위젯을 탭하면 항목의 링크로 앱이 열립니다. 링크에는 여러분의 URL 스킴을 쓰고 `view.send`로 뷰에 넘기세요.
- Mac Catalyst에서는 앱과 위젯 확장 타깃에서 **Mac Catalyst**와 **App Sandbox**(`ENABLE_APP_SANDBOX = YES`)를 켜고, `NSGO_APP_GROUP[sdk=macosx*]`를 `$(DEVELOPMENT_TEAM).com.example.host` 같은 팀 접두사 App Group으로 설정합니다(`$(TeamIdentifierPrefix)`는 Xcode가 `Info.plist`에서 확장하지 않으므로 사용하지 마세요). 실시간 현황은 iOS 전용입니다.

## Android

AAR를 추가하고 네이티브 라이브러리를 풀린 채로 둡니다.

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

코드나 레이아웃에서 `NsgoView`를 만듭니다. 각 뷰는 처음 크기를 얻을 때 앱을 시작하고, `stop()`으로 끝납니다.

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

액티비티 결과를 모든 뷰에 전달하고, 앱이 재시작하지 않도록 액티비티에서 구성 변경을 처리합니다.

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- 뷰를 화면에서 빼도 앱을 계속 돌리려면 `NsgoEngine`에 붙입니다.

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

- 액티비티가 다시 만들어지는 동안에도 앱을 계속 돌리려면 엔진을 포그라운드 서비스에 두세요. 새 뷰는 이전 뷰가 분리된 상태를 이어받고, 다른 뷰와 함께 붙인 뷰는 자신의 서피스를 열며 `destroySurface()`로 끝냅니다. 각 뷰의 `surfaceId()`를 엔진의 `engineId()`와 함께 저장해 두면 다시 만들어진 액티비티가 `attachToEngine(engine, surfaceId)`로 각 뷰에 원래 서피스를 돌려줄 수 있습니다. 다시 만들어질 때 이전 뷰는 `detachFromEngine()`으로 분리하세요. 뷰들은 앱 함수가 `nsgo.SetMainView` 전에 만든 시그널을 공유합니다([예제](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- 연결된 뷰가 없는 동안에도 알림, Now Playing, PCM 출력, 비디오 프레임, 네트워크 변경, 이미 허용된 카메라와 마이크는 동작합니다. 권한 요청이나 `microphone.RecordWAV` 시작처럼 액티비티가 필요한 일은 바로 실패합니다.
- `setBackgroundVideoPlaybackEnabled(true)`는 자신의 `mediaPlayback` 서비스와 함께 `core.Video`를 백그라운드에서 계속 재생합니다.
- Google Play 업데이트 확인에는 `com.google.android.play:app-update:2.1.0`을 추가하고 그 클래스를 유지합니다([규칙](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- `mobile.asset_packs`를 쓸 때는 빌드가 `asset-packs/`에 쓰는 각 모듈을 Gradle settings에 include하고, 앱의 `assetPacks`에 나열하고, `com.google.android.play:asset-delivery`를 추가합니다. 그러면 Play가 내려받은 `fast-follow` 팩을 읽을 수 있습니다([스토어 에셋 팩](building/stores.md#스토어-에셋-팩)).
- 로그인 세션에는 액티비티에 콜백 스킴을 선언하고, 그 링크를 `view.openLink`로 전달합니다.
- AAR은 `file_types`를 등록하지 않습니다. 액티비티에 자체 `VIEW` 필터를 선언하고 문서는 호스트에서 여세요.
- 앱의 `widgets`는 AAR에 들어 있고 호스트 빌드가 병합하므로 프로바이더를 쓰지 않습니다. 위젯을 탭하면 항목의 링크를 인텐트 데이터로 담아 호스트의 런처 액티비티가 열립니다. `onCreate`와 `onNewIntent`에서 `view.openLink`로 넘기세요. 다른 액티비티를 열려면 application의 `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />`에 전체 이름으로 지정하세요. 탭하면 그 액티비티가 태스크 맨 위로 오고 그 위의 액티비티는 닫힙니다. 번들된 Android 런타임이 임베디드 호스트의 위젯보다 오래된 NSGo는 경고와 함께 위젯을 AAR에서 뺍니다.

## 데스크톱

Go 호스트는 각 뷰의 `Handle`을 자신의 창에 넣습니다.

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

호스트를 `nsgo dev`로 실행하면 각 뷰가 앱의 창처럼 빌드와 렌더링 실패를 보여 주고 Command 또는 Control+R로 다시 불러옵니다.

## Web

페이지는 요소에 앱을 마운트하고 그 호스트가 됩니다.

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

- `host` 옵션이 없으면 로더는 `web.host`가 지정한 모듈을 씁니다.

```yaml
web:
  host: host.js
```

- `appearance`, `locale`, `fontScale`은 브라우저의 설정을 대신하며, 플레이어의 setter로 나중에 바꿉니다.
- `onProgress`는 로딩 막대를 대신합니다.
- `onPanic({ message, stack, code })`는 런타임의 `panic:` 또는 `fatal error:` 줄과 고루틴 트레이스와 함께 앱의 패닉을 받고, `onExit(code)`는 `onPanic` 다음에 Go 프로그램의 종료를 받습니다. `web.host` 모듈도 둘 다 내보낼 수 있습니다.
- 저장소는 페이지의 출처에 속하며, 앱은 페이지의 기록과 제목을 건드리지 않습니다.

## 호스트 채널

`core.Host`는 모든 호스트가 구현하는 약속이며, 값은 JSON으로 오갑니다.

- `cx.HostParams()`는 시작 매개변수를 읽습니다.
- `cx.OnHostEvent`는 호스트가 보내는 이벤트를 받습니다.
- `cx.CallHost`는 호스트의 핸들러를 호출해 답을 받고, `cx.PostHost`는 답 없이 호출합니다.
- `Host.HandleOpenURL`은 `cx.OpenURL`을 먼저 보고 시스템이 열지 정합니다.

## 네이티브 컴포넌트

`core.Native`는 호스트가 만든 뷰를 보여 줍니다.

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

iOS는 `register(component:)`, Android는 `registerComponent`, 데스크톱은 `nsgo.Component`로 등록합니다. 웹에는 없습니다.

## 설정

`tokens`는 `accent` 같은 역할로 테마 색을 덮어씁니다. 호스트는 언어, 글자 크기, 외형, 데이터 폴더도 정하고 오류를 받습니다. 패닉은 그 뷰의 앱만 멈추며, 새 뷰를 만들면 다시 시작합니다. `-embed`는 창, 메뉴, 트레이 아이콘을 만들지 않습니다. 그것들은 호스트의 몫입니다.
