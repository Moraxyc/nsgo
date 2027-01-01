---
title: 컴포넌트 레퍼런스
description: 자주 쓰는 컴포넌트와 그 변형, 상태, 접근성.
group: 컴포넌트
order: 40
---

`ui`의 컴포넌트입니다. 스타일이 있고, 테마를 따르며, 접근성을 갖췄습니다. 각 페이지는 가장 짧은 예제로 시작합니다. [갤러리](https://nsgo.dev/gallery/)에서 모든 컴포넌트를 브라우저로 볼 수 있습니다.

## 기기와 창에 맞추기

컴포넌트는 모든 기기에서 같은 크기, 형태, 외형입니다. 루트에서 `ui.SetAdapt`를 쓰면 방식마다 따로 맞춥니다.

```go
func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	// ...
}
```

- `Touch`는 버튼 높이를 40, 44, 48포인트, 필드를 기본 버튼과 같은 높이, 폼 행을 48포인트 이상으로 만듭니다. `ui.TouchAuto`는 터치스크린에서, 휴대폰 브라우저에서도 적용합니다.
- `Compact`는 대화상자, 메뉴, 피커를 아래에서 올라오는 시트로 엽니다. `ui.CompactAuto`는 창 너비가 600포인트보다 좁은 동안 적용합니다.
- `System`은 플랫폼 자체 스위치를 보여 줍니다. `ui.SystemAuto`는 macOS와 iOS에서, `ui.SystemOn`은 Android에서도 적용합니다. iOS에서는 버튼, 메뉴, 셀렉트, 세그먼트 탭, 진행률 막대, 미터, 스피너도 UIKit의 컨트롤이 되고(iOS 26부터 Liquid Glass), `ui.FormList`는 UIKit의 테이블이 되며([행으로 된 페이지](forms.md#행으로-된-페이지)), 그 밖의 폼 섹션은 시스템의 치수를 따릅니다. 검색 가능한 셀렉트처럼 UIKit에 없는 기능을 쓰는 컨트롤은 ui의 외형을 유지합니다. `Icon`과 함께 `Symbol`을 지정하면 그 자리에 SF Symbol을 보여 줍니다. 예: `ui.Button{Icon: lucide.Share, Symbol: "square.and.arrow.up"}`.
- 각 방식은 설정하지 않으면 꺼져 있습니다. `ui.TouchOn`과 `ui.CompactOn`은 모든 기기에서 적용합니다. 더 깊은 `SetAdapt`는 자신의 하위 트리에만 적용되며, 한 방식만 바꾸려면 `ui.AdaptOf(cx)`를 바꿉니다.

## 동작

- [버튼](ui/button.md): 버튼, 아이콘 버튼, 링크.

## 텍스트와 입력

- [텍스트](ui/text.md): 문단, 스팬, 링크.
- [입력](ui/input.md): 텍스트 필드.
- [체크박스](ui/checkbox.md), [스위치](ui/switch.md), [선택](ui/select.md), [슬라이더](ui/slider.md).

## 컬렉션

- [리스트](ui/list.md): 원하는 수의 행과 선택.
- [스크롤](ui/scroll.md): 페이징, 스냅, 확대, 새로고침이 있는 스크롤 뷰.

## 내비게이션

- [탭](ui/tabs.md): 탭 목록, 세그먼트 컨트롤, 시스템 탭 바.

## 오버레이

- [대화상자](ui/dialog.md): 모달, 시트, 알림.
- [메뉴](ui/menu.md): 메뉴와 컨텍스트 메뉴.

## 토스트

`ui.Toaster`는 저절로 사라지는 짧은 메시지를 보여 줍니다. `Limit`으로 대기열을 만들고, `ToastContent.Action`으로 버튼을 달고, `Toasts.Style`로 한꺼번에 스타일을 바꿉니다.

## 갤러리에 있는 더 많은 것

표, 차트, 코드 에디터, 리치 텍스트, 터미널, 도크, 명령 팔레트, 색·날짜·이모지 선택기.

몇몇 큰 컴포넌트는 앱에 복사해 편집할 수 있습니다. 채팅, 코드 에디터, 커밋 그래프, diff 뷰, 파일 선택기, 흐름도, 리치 에디터, 터미널입니다. [컴포넌트 복사](copying-components.md)를 보세요.
