---
title: 시스템 통합
description: 로그인 시 실행, 문서와 링크 열기, 공유 받기, QuickLook 미리보기, App Clips.
group: 빌드와 배포
order: 82
---

## 로그인 시 실행

`desktop.SetLaunchAtLogin(cx, on)`은 로그인할 때 앱을 시작하고, `desktop.LaunchAtLogin(cx, done)`은 설정을 읽습니다. `desktop.LaunchedAtLogin(cx)`는 이번 실행이 로그인에서 왔는지 알려 주어 숨긴 채 시작할 수 있습니다. Flatpak은 포털로 사용자에게 묻습니다. Snap은 자동 시작 파일을 직접 선언합니다.

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Flatpak은 기본적으로 이 설정을 읽을 수 없습니다. `desktop.LaunchAtLogin`은 이번 실행에서 포털이 마지막으로 준 응답을 돌려주고, 다시 시작한 뒤에는 앱이 다시 설정할 때까지 false를 돌려줍니다. 앱 밖에서 바뀐 경우까지 시스템의 상태를 읽으려면, 빌드할 때마다 파일이 새로 쓰이므로 따로 복사해 둔 `flatpak/<id>.yml`의 `finish-args`에 자동 시작 폴더를 추가하세요.

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

`nsgo build`가 만드는 `.flatpak`에는 이 권한이 없습니다. 사용자는 `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`로 허용할 수 있습니다.

## 파일 형식

`file_types`는 macOS, Windows, Linux, iOS, Android, HarmonyOS에서 앱이 여는 문서를 등록합니다.

```yaml
file_types:
  - name: Flow File
    extensions: [flow]
    # id: dev.example.hello.flow   # <id>.<first extension> by default; another's ID imports its type
    # icon: assets/Flow.icns       # macOS document icon; or a square PNG
    # role: viewer                 # editor by default
    # conforms: [public.json]      # public.data by default
    # mime: [application/json]     # existing MIME types; otherwise inferred on Linux
```

앱은 이미 실행 중일 때도 `desktop.OnOpenFiles`로 받습니다.

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- Windows와 Linux에서는 실행 인자의 파일 경로가 열립니다. `nsgo.LaunchFiles(parse)`로 명령줄 앱은 어떤 인자가 파일인지 직접 정합니다.
- iOS, Android, HarmonyOS는 문서를 임시 파일로 복사합니다. 남기려면 `cx.DataDir()`로 옮기세요.
- Android는 확장자가 아니라 미디어 유형으로 앱을 고르므로, 자체 확장자를 등록한 앱은 유형을 알 수 없는 모든 파일에 후보로 표시됩니다. 이를 피하려면 `platforms`를 `android` 없이 지정하세요.
- `desktop.AddRecentFile`은 최근 항목과 점프 목록에 더합니다.
- `desktop.SetDockMenu`는 Dock이나 작업 표시줄 아이콘에 동작을 둡니다.
- `desktop.SetAppIcon`은 실행 중인 앱의 아이콘을 Dock이나 창의 작업 표시줄 버튼에서 바꾸고, `nil`은 패키지의 아이콘으로 되돌립니다. 앱이 끝날 때까지만 유지되니 실행할 때 다시 설정하세요. Linux에서는 `desktop.CanSetAppIcon`이 false입니다.

## 링크

`url_schemes`는 `myapp://settings` 같은 앱의 링크를 줍니다.

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- 휴대폰에서는 `mobile.OnOpenLinks`를 씁니다.
- 이런 링크는 누구나 만들 수 있습니다. 확인하고, 무언가를 바꾸기 전에 사용자에게 물으세요.
- `xcrun simctl openurl booted myapp://settings`나 `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, 테스트에서는 `app.OpenLinks`로 시험합니다.
- `app_links`는 iOS 유니버설 링크의 HTTPS 호스트를 나열합니다. 각 호스트는 앱을 가리키는 `apple-app-site-association` 파일을 제공해야 합니다([Apple 안내](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)`는 앱을 연 링크를 읽습니다.

## Android App Links

같은 `app_links`로 HTTPS 링크를 Android 앱에서 엽니다.

```yaml
app_links: [example.com, shop.example.com]
```

경로가 있는 항목은 그 경로만, 끝에 `*`를 붙이면 그것으로 시작하는 모든 경로를 받습니다: `example.com/invite`, `example.com/orders/*`. iOS에서는 호스트의 `apple-app-site-association` 파일이 경로를 정합니다.

각 호스트는 앱 ID와 인증서 지문이 담긴 `/.well-known/assetlinks.json`을 제공합니다([Android 안내](https://developer.android.com/training/app-links/verify-applinks)).

## Android에서 공유 받기

공유 시트에서 받을 형식을 나열하고 [`mobile.OnShared`](../services.md#링크와-파일-열기)로 받습니다.

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## iOS에서 공유 받기

`build`는 공유된 것을 저장하는 공유 확장을 더하고, 앱은 다음에 열릴 때 `mobile.OnShared`로 받습니다.

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- IPA에서는 프로필에서 `<id>`와 `<id>.share`에 같은 App Group을 줍니다.
- iOS는 공유 확장이 앱을 여는 것을 허용하지 않습니다. `share_open_app: true`는 공개되지 않은 방법으로 그렇게 하며, App Review가 거절할 수 있습니다.
- 확장의 문구는 [번역](../localization.md#nsgo-자체의-문구)할 수 있습니다.

## QuickLook 미리보기

macOS에서 Finder는 앱의 문서를 NSGo 뷰로 미리 보고 썸네일을 만들 수 있습니다.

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

미리보기 패키지는 `nsgo.RunQuickLook(Preview)`를 호출해 파일 경로를 받고, 썸네일 패키지는 `nsgo.RunQuickLookThumbnail(Thumbnail)`을 호출해 경로와 크기를 받습니다. 둘 다 샌드박스에서 실행되며 그 파일만 읽을 수 있습니다. 썸네일은 GPU 뷰, 비디오, 웹 페이지를 그리지 못합니다.

## App Clips

App Clip은 iOS 앱의 작은 일부로, 설치 없이 링크, 코드, NFC 태그에서 실행됩니다.

```yaml
app_clip:
  main: ./clip              # the clip's main package, the app's own by default
  domains: [example.com]    # whose links open it
  # name: Hello Clip        # "<name> Clip" by default
  # id: dev.example.hello.Clip  # <id>.Clip by default
  # minimum: "17.0"         # 16.0 by default; 17.0 allows 100 MB when only links open it
  # notifications: true     # ask for notifications for a day
  # location: true          # let the clip confirm where it was opened
```

- `mobile.OpenedURL`은 연 링크를 읽고, `mobile.IsAppClip`은 코드가 App Clip으로 실행 중인지 알려 줍니다.
- App Clip은 최대 15 MB(iOS 17부터 링크로만 열면 100 MB)이며, `ui`를 쓰면 약 11 MB입니다.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12`로 단독 실행합니다.
- App Clips에는 유료 Apple Developer 팀이 필요합니다. App Store에는 `sign.clip_profile`로 서명합니다.
- `mobile.ShowAppClipOverlay`는 전체 앱을 추천합니다.

전체 앱에 데이터를 넘기려면 App Group을 공유합니다. 둘은 같은 `cx.DataDir()`과 `cx.Storage()`를 씁니다.

```yaml
apple:
  app_group: group.dev.example.hello
```

`examples/appclip`을 보세요.

## 위젯과 라이브 액티비티

`build`와 `dev`는 Xcode의 Swift 컴파일러로 위젯 확장을 컴파일합니다. IPA에서는 `<id>`와 `<id>.widgets`에 같은 App Group을 주고, 확장을 `sign.widgets_profile`로 서명합니다. Android는 추가로 할 일이 없습니다. [위젯](../widgets.md)과 [라이브 액티비티](../live-activities.md)를 보세요.
