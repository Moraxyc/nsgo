---
title: 메뉴
description: 메뉴, 컨텍스트 메뉴, 그 항목.
group: 컴포넌트
order: 52
---

`ui.Menu`는 버튼에서 항목을 엽니다. [`ui.SetAdapt`](../ui.md)를 쓰면 작은 창에서는 아래에서 올라오는 시트로 엽니다.

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

메뉴는 스스로 열고 닫으며, `Open`과 `OnOpenChange`로 앱이 제어할 수 있습니다.

## 항목

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut`, `OnSelect`. `Checked`는 체크 표시, `Disabled`는 끄기, `ui.MenuItemDanger`는 파괴적 동작 표시.
- `ui.MenuLabel`은 그룹 제목, `ui.MenuSeparator`는 그룹 구분선입니다.
- `ui.Submenu`는 더 많은 항목을 담습니다. `TextFunc`는 텍스트를 그 자리에서 바꾸고, `Key`는 행이 다시 렌더링되어도 열린 상태를 유지합니다.

```go preview=menu/checked height=320
ui.Menu{Trigger: ui.Button{Text: "View", Variant: ui.ButtonGhost}, Children: []core.Node{
	ui.MenuLabel{Text: "Sort by"},
	ui.MenuItem{Text: "Name", Checked: func() bool { return sort.Get() == "name" }, OnSelect: func() { sort.Set("name") }},
	ui.MenuItem{Text: "Date", Checked: func() bool { return sort.Get() == "date" }, OnSelect: func() { sort.Set("date") }},
	ui.MenuSeparator{},
	ui.Submenu{Text: "Share", Children: []core.Node{
		ui.MenuItem{Text: "Copy link", OnSelect: copyLink},
		ui.MenuItem{Text: "Email", OnSelect: emailLink},
	}},
}}
```

## 컨텍스트 메뉴

`ui.ContextMenu`는 오른쪽 클릭이나 터치스크린의 길게 누르기로 항목을 엽니다.

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

[`ui.SetAdapt`](../ui.md)에서 `System`을 설정하면 iOS는 시스템의 컨텍스트 메뉴를 보여 줍니다. 트리거가 메뉴의 `Style.CornerRadius`만큼 둥글게 떠오르고, 그 옆에 하위 메뉴를 포함한 항목이 나옵니다. 시스템은 열림과 닫힘을 알리지 않으므로 `Open`, `OnOpenChange`, `OnCancel`, `NoLongPress`를 설정하거나 iOS가 그릴 수 없는 항목이 있는 메뉴는 ui의 외형을 유지합니다.

## 키보드

Esc나 바깥 탭으로 닫힙니다. 화살표 키로 항목을 이동하고, 오른쪽 화살표로 하위 메뉴를 열고, Return으로 고릅니다.

자신만의 외형이 필요하면 [`base.Menu`](../authoring/base.md#menu)를 쓰세요.
