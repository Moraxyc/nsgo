---
title: 버튼
description: 버튼과 그 변형과 크기, 아이콘 버튼, 링크.
group: 컴포넌트
order: 41
---

`ui.Button`은 눌리면 `OnPress`를 실행합니다.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## 변형과 크기

- `Variant`: `ButtonPrimary`(기본), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted`, `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall`, `SizeLarge`. [`ui.SetAdapt`](../ui.md)의 터치 크기에서는 버튼이 더 높습니다.
- `Icon`은 앞에 아이콘을 달고, `Flex`는 행의 너비를 나눕니다.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style`은 버튼의 레이아웃을 정합니다. 예를 들어 컨테이너를 채웁니다.

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## 아이콘 버튼

`ui.IconButton`은 아이콘만 있는 버튼입니다. `Label`을 주세요. 스크린 리더가 읽고, 데스크톱에서는 툴팁으로 보입니다.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## 상태

`Disabled`는 함수를 받으므로 시그널을 따릅니다.

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy`는 작업 중에 스피너를 보여 주고 누름을 무시하며, `BusyLabel`은 옆에 메시지를 보여 줍니다.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut`은 텍스트 뒤에 `⌘↩` 같은 키를 보여 줍니다. 키 연결은 앱이 직접 합니다.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## 링크

`ui.Link{Text: "Docs", Href: "/docs"}`는 강조색의 링크입니다.

## 접근성

버튼은 텍스트를 이름으로 하는 버튼으로 읽히며, `Label`로 이름을 바꿉니다. Return과 Space가 포커스된 버튼을 누릅니다.

자신만의 외형이 필요하면 [`base.Button`](../authoring/base.md#button)을 쓰세요.
