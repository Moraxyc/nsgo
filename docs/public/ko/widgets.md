---
title: 위젯
description: 홈 화면, 잠금 화면, Mac 데스크톱, Android 런처에 앱의 뷰를 보여 줍니다.
group: 플랫폼 기능
order: 74
---

위젯은 앱이 실행 중이든 아니든 iPhone, iPad, Mac, Android에서 앱을 한눈에 보여 줍니다.

## 위젯 종류

`nsgo.yaml`에 종류마다 선언합니다.

```yaml
widgets:
  - kind: counter
    name: Counter                 # shown in the system's gallery of widgets
    description: Shows the count.
    families: [small, medium, circular]  # also large, extra_large, rectangular and inline
    # platforms: [ios, android]   # the platforms that have the kind, of ios, macos and android; all by default
# apple: { app_group: group.dev.example.hello }  # the shared App Group, group.<id> by default
```

`build`는 Apple 위젯 확장을 Xcode의 Swift 컴파일러로 컴파일하고, Android는 같은 내용을 앱 위젯으로 보여 줍니다. `name`과 `description`은 번역을 위해 카탈로그 키로 쓸 수 있습니다. iOS `-embed` 빌드의 확장은 호스트의 Xcode 프로젝트가 서명합니다 ([임베드](embedding.md#ios와-tvos)).

Mac App Store 빌드에는 `apple.app_group`과 `sign.macos_profile`, `sign.widgets_profile` 프로필이 필요합니다([스토어](building/stores.md)).

## 타임라인

`widget.Update`는 종류가 보여 줄 내용을, 날짜가 되면 시스템이 바꾸는 항목들로 정합니다. 앱이 필요 없습니다.

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- `Date`가 0이면 지금입니다.
- `Entry.Families`는 크기마다 다른 뷰를 주고, `Entry.URL`은 탭하면 앱을 엽니다.
- 백그라운드에서 iOS는 하루 수십 번만 업데이트를 허용합니다.
- `widget.Available`로 위젯 사용 가능 여부를 알며, `nsgo.Run` 전에도 부를 수 있습니다.

## 뷰

위젯 뷰는 SwiftUI처럼 배치됩니다. `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge`, `Date`이며, `Date`의 `Timer`와 `Relative` 형식은 스스로 시간을 셉니다.

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary`, `Accent`는 외형을 따릅니다.

## 버튼

`widget.Button`은 Android와 iOS 17, macOS 14 이상에서 앱을 열지 않고 `widget.OnAction`을 실행합니다. `main` 안, `nsgo.Run` 전에 핸들러를 등록하고, 반환하기 전에 `widget.Update`를 호출하세요.

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

런처는 위젯 크기로 크기를 고릅니다. 링크는 `url_schemes`의 스킴으로 앱을 엽니다. 미래 항목은 백그라운드에서 늦을 수 있습니다. `Timer`는 글꼴의 굵기, 디자인, 기울임꼴을 유지하지만, Android에는 둥근 디자인이 없고 Android 12 이전에는 굵기 200, 600, 800이 시스템 글꼴의 가장 가까운 굵기로 표시됩니다. Apple은 자사 플랫폼에서만 심볼 사용을 허가하므로, 여기서 그릴 `SVG`를 `lucide.Droplet()`처럼 각 `Symbol`에 지정하세요. `currentColor`는 스타일의 색을 따르고 고유한 색은 그대로입니다. `SVG`가 없으면 `plus` 같은 몇몇 단순한 이름은 문자로 표시되고, 그 밖의 이름은 아무것도 그리지 않고 경고를 남깁니다. `-embed` AAR에도 위젯이 들어가므로 Gradle 호스트는 Play Billing과 함께 위젯을 씁니다([임베드](embedding.md#android)). 앱이 실행 중이 아닐 때 버튼을 누르면 뷰 없이 백그라운드에서 앱이 시작됩니다. 핸들러가 반환된 뒤 Android가 곧 앱을 종료할 수 있으므로, 핸들러가 바꾼 내용은 `core.AppDirs(id).Data` 아래 같은 곳에 파일로 저장하세요. 사용자가 앱의 배터리 사용을 제한하면 누름이 늦게 도착할 수 있고, 강제 종료 후에는 앱을 열 때까지 버튼이 동작하지 않습니다.
