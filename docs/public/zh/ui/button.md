---
title: 按钮
description: 按钮、它的变体和尺寸、图标按钮和链接。
group: 组件
order: 41
---

`ui.Button` 被按下时运行 `OnPress`。

```go preview=button/basic
ui.Button{Text: "保存", OnPress: save}
ui.Button{Text: "取消", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## 变体与尺寸

- `Variant`：`ButtonPrimary`（默认）、`ButtonSecondary`、`ButtonOutline`、`ButtonGhost`、`ButtonTinted`、`ButtonDanger`、`ButtonGhostTinted` 或 `ButtonGhostDanger`。
- `Size`：`SizeDefault`、`SizeSmall` 或 `SizeLarge`。[`ui.SetAdapt`](../ui.md) 的触控尺寸下按钮更高。
- `Icon` 添加前置图标；`Flex` 分享一行的宽度。

```go preview=button/variants
ui.Button{Text: "删除", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "继续", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "保存", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` 控制按钮的布局，比如填满容器：

```go
ui.Button{Text: "继续", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## 图标按钮

`ui.IconButton` 只有图标。请给它 `Label`：屏幕阅读器会读出它，桌面上它还会作为提示显示。设置 `Shortcut`（如 `"mod+="`）会在桌面提示文字旁显示对应平台格式的快捷键；按键由应用自己绑定。

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "删除", Variant: ui.IconButtonGhost, OnPress: remove}
```

## 状态

`Disabled` 接受函数，所以能跟随 signal：

```go
ui.Button{Text: "正在保存…", Disabled: saving.Get, OnPress: save}
```

`Busy` 在操作进行时显示加载指示并忽略按下。`BusyLabel` 在旁边显示一条消息。

```go preview=button/busy
ui.Button{Text: "保存", Busy: saving.Get, BusyLabel: "正在保存…", OnPress: save}
```

`Shortcut` 在文字后显示快捷键，比如 `⌘↩`。按键由应用自己绑定。

```go
ui.Button{Text: "发送给 " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## 链接

`ui.Link{Text: "Docs", Href: "/docs"}` 是强调色的链接。指针停在上面时会显示它指向哪里：主机完整显示，过长的路径从中间省略，设了 `Title` 时标题显示在上方。`OnPress` 收到这次按下，其 `Modifiers` 可区分 Command 点按和普通点按。

## 无障碍

按钮被读作按钮，名称是它的文字；`Label` 可以替换名称。回车和空格按下聚焦的按钮。

需要自己的外观？用 [`base.Button`](../authoring/base.md#button)。
