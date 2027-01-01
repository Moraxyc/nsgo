---
title: 웹 뷰, 비디오, 카메라
description: 앱 안에서 웹 페이지를 보여 주고, 비디오를 재생하고, 카메라를 미리 봅니다.
group: 핵심 개념
order: 25
---

## 웹 뷰

`core.WebView`는 웹 페이지나 HTML을 보여 줍니다.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- `core.Ref`를 붙이면 `Load`, `Reload`, `GoBack`, `GoForward`, `Evaluate`를 호출할 수 있습니다.
- `OnNavigationStateChange`는 URL, 제목, 기록을 보고합니다.
- `UserAgent`는 사용자 에이전트를 바꾸고, `UserAgentSuffix`는 뒤에 덧붙입니다.
- `InjectedJavaScriptBeforeContent`는 페이지 자체 스크립트보다 먼저 스크립트를 실행합니다.
- 첫 프레임부터 `DisplayNone` 아래에 있는 뷰는 만들어지지 않고 처음 표시될 때까지 아무것도 로드하지 않으므로, 열지 않은 탭은 웹 프로세스를 쓰지 않습니다. 미리 로드하려면 해당 `Ref`의 `Reload`를 호출하세요. 나중에 숨긴 뷰는 계속 실행됩니다. Linux에서는 페이지가 항상 표시될 때까지 기다립니다.
- `RunInBackground`는 숨긴 창 안처럼 뷰가 보이지 않는 동안에도 페이지를 계속 실행합니다(macOS 14, iOS 17 이상). 설정하지 않으면 WebKit은 마지막으로 표시된 지 몇 분 뒤, 한 번도 표시되지 않았다면 로드 몇 초 뒤에 타이머를 포함해 페이지를 멈춥니다. 설정해도 타이머는 브라우저의 백그라운드 탭처럼 느려지고, iOS는 백그라운드에서 앱 전체를 멈춥니다. Windows, Linux, Android와 웹은 보이지 않는다는 이유로 페이지를 멈추지 않습니다.

tvOS와 미니 프로그램에는 웹 뷰가 없습니다. 거기서는 `cx.Env().HasWebView()`가 false이고 뷰는 `OnError`로 오류를 보고하므로, 다른 것을 보여 주세요.

### 권한과 제한

- **카메라와 마이크**: `Media`를 `core.WebCamera`, `core.WebMicrophone` 또는 둘 다로 하고 `nsgo.yaml`에 권한을 선언합니다([권한](permissions.md)). 웹에서는 다른 사이트의 페이지만 캡처할 수 있으며, 출처 없이 로드되는 HTML은 캡처할 수 없습니다.
- **포인터 잠금**: macOS, Windows, Linux와 웹에서는 게임이나 3D 뷰어를 위해 페이지가 브라우저에서처럼 클릭 후 포인터를 잠글 수 있고, Escape로 풀립니다. Mac App Store 빌드(`nsgo build -channel store`)와 iOS는 거부합니다. WebKit은 비공개 API로만 허용할 수 있어 App Review에서 거절될 수 있기 때문입니다. Android의 웹 뷰도 거부합니다.
- **페이지가 불러올 수 있는 것**: `Subresources`는 스크립트, 이미지, 요청을 제한합니다. 직접 쓰지 않은 HTML에는 `&core.WebSubresources{Schemes: []string{"data"}}` 등.
- **페이지가 갈 수 있는 곳**: `AllowNavigation`은 뷰 하나를 `[]string{"example.com", "*.example.com"}` 같은 호스트로 제한합니다. 대상은 소스, `Ref.Load`, 최상위에서 이동하는 페이지입니다. `Access`가 있는 범위에서는 범위가 허용하는 호스트를 좁힐 뿐 넓히지 않으며, 빈 목록은 모든 웹 페이지를 거부합니다. 목록에 없는 기본 URL은 HTML에서 빠지고, `WebViewCapabilities().FilterNavigation`이 false인 대상(웹)에서는 목록이 `"*"`가 아니면 URL 소스가 `core.ErrWebRestrictionUnsupported`로 안전하게 실패합니다.
- **팝업**: `OnOpenWindow`가 새 창 요청을 받습니다. URL을 직접 열거나 무시합니다.
- **전체 화면**: 페이지와 `allow="fullscreen"`이 있는 프레임은 브라우저에서처럼 요소를 전체 화면으로 표시할 수 있고, `OnFullScreenChange`가 시작과 종료를 앱에 알립니다. macOS와 iOS는 요소를 별도의 창에 표시합니다. Windows와 Linux에서는 앱의 창이 전체 화면이 되지만 요소는 뷰만 채우므로, 종료될 때까지 뷰가 창을 채우게 하세요. Android에서는 시스템 표시줄이 숨겨진 채 요소가 액티비티의 창을 덮고, 뒤로 가기나 뷰를 숨기면 종료됩니다. 앱을 임베드하는 호스트 앱에는 따로 코드가 필요 없습니다.
- **다운로드**: `OnDownload`는 앱 데이터 폴더에 파일을 저장하며, 없으면 다운로드가 취소됩니다.
- **소리**: `Muted`는 페이지를 음소거합니다.
- **휴대폰 레이아웃**: `Mobile`은 데스크톱에서 페이지를 휴대폰처럼 보여 줍니다.
- **개발자 도구**: `nsgo build`의 릴리스 빌드가 아니면 엔진의 개발자 도구로 페이지를 열 수 있습니다. macOS 13.3, iOS 16.4 이상은 Safari의 개발자용 메뉴, Windows와 Linux는 페이지의 컨텍스트 메뉴에 있는 검사, Android는 `chrome://inspect`입니다. 테스터용처럼 릴리스 빌드에서도 허용하려면 `Inspectable`을 설정하세요.

## 비디오

`core.Video`는 플랫폼의 플레이어로 파일이나 URL을 재생합니다.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate`, `Muted`로 재생을 제어하고, `Func` 형태는 시그널을 따릅니다. `OnPlay`와 `OnPause`는 기본 컨트롤 조작을 보고하므로 상태를 맞춰 주세요.
- `OnLoad`는 재생 속도를 바꿀 수 있는지 등의 `VideoInfo`를 줍니다.
- `Headers`는 Android, Apple 플랫폼, Linux에서 `Referer` 같은 HTTP 헤더를 보냅니다.
- `AudioSource`는 Apple 플랫폼에서 별도 파일의 소리를 재생합니다.
- 투명 비디오: Apple 플랫폼은 알파가 있는 HEVC, Linux와 지원 브라우저는 알파가 있는 VP9 WebM. 알파를 유지할 수 없으면 `OnError`에 `core.MediaErrorAlphaUnsupported`인 `*core.MediaError`가 옵니다.

Linux에서 비디오에는 GStreamer 플러그인이 필요하며, 속도 변경에 `scaletempo`, HTTP에 `souphttpsrc`가 필요합니다.

## 카메라 미리보기

`core.CameraPreview`는 macOS에서 실시간 카메라 화면을 레이아웃 안에 보여 줍니다.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device`는 `cx.Env().Cameras()`에서 하나를 고르며, 비우면 기본 카메라입니다.
- 처음 보일 때 카메라 권한을 요청하므로 `apple.info`에 `NSCameraUsageDescription`이 필요합니다. 거부되면 `OnError`에 `core.CodeDenied`가 옵니다.
- `cx.Env().CanPreviewCamera()`로 플랫폼 지원 여부를 압니다.
