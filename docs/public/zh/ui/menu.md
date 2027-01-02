---
title: 菜单
description: 菜单、右键菜单和菜单项。
group: 组件
order: 52
---

`ui.Menu` 从按钮打开菜单项，配合 [`ui.SetAdapt`](../ui.md) 在小窗口中从底部弹出面板。

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "操作", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "重命名", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "复制一份", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "删除", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

菜单自己打开和关闭；`Open` 和 `OnOpenChange` 让应用控制它。

## 菜单项

- `ui.MenuItem`：`Text`、`Icon`、`Shortcut` 和 `OnSelect`。`Checked` 显示勾选；`Disabled` 禁用；`ui.MenuItemDanger` 标记为危险操作。
- `ui.MenuLabel` 是分组标题；`ui.MenuSeparator` 分隔分组。
- `ui.Submenu` 包含更多菜单项。`TextFunc` 就地更新文字；`Key` 让所在的行重新渲染时它仍保持打开。

```go preview=menu/checked height=320
ui.Menu{Trigger: ui.Button{Text: "显示", Variant: ui.ButtonGhost}, Children: []core.Node{
	ui.MenuLabel{Text: "排序方式"},
	ui.MenuItem{Text: "名称", Checked: func() bool { return sort.Get() == "name" }, OnSelect: func() { sort.Set("name") }},
	ui.MenuItem{Text: "日期", Checked: func() bool { return sort.Get() == "date" }, OnSelect: func() { sort.Set("date") }},
	ui.MenuSeparator{},
	ui.Submenu{Text: "分享", Children: []core.Node{
		ui.MenuItem{Text: "复制链接", OnSelect: copyLink},
		ui.MenuItem{Text: "邮件", OnSelect: emailLink},
	}},
}}
```

## 右键菜单

`ui.ContextMenu` 在右键或触屏长按时打开菜单项（`NoLongPress` 可关闭触屏长按触发，`AnchorAt` 为通过 `Open` 打开的菜单提供锚点位置）：

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "打开", OnSelect: open},
	ui.MenuItem{Text: "删除", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

[`ui.SetAdapt`](../ui.md#适配设备和窗口) 设了 `System` 时，iOS 显示系统自己的右键菜单：触发器按菜单的 `Style.CornerRadius` 圆角浮起，菜单项（包括子菜单）列在旁边。系统不报告菜单的打开和关闭，所以设了 `Open`、`OnOpenChange`、`OnCancel` 或 `NoLongPress`，或者含有 iOS 画不出的菜单项时，保持 ui 的外观。

在 Windows、Linux 和网页上可按菜单键或 Shift+F10，在终端里可按 Shift+F10，在 macOS 15 及以上可按 Control+Return 打开菜单，前提是没有别处用到该按键；视图设有 `OnPress` 时，Control+Return 会按下它。菜单取自有焦点的视图或其外层最近一个设有菜单的视图，在该视图旁（列表、树和表格则在选中行旁）打开，并聚焦第一项。屏幕阅读器的菜单命令以同样的方式在它读到的元素上打开菜单（[无障碍](../accessibility.md#操作)）。

触发器中的文本框会打开这些菜单项来替代系统的编辑菜单（[文本框](input.md)）。

## 系统菜单

`base.MenuButton` 从它的内容打开系统自己的菜单：iOS 以及 tvOS 17.4 及以上是 UIKit 的菜单（tvOS 上由遥控器的选择键打开），Android 上是弹出菜单，HarmonyOS 上是 ArkUI 的菜单，macOS、Windows 和 Linux 上是右键菜单，Web 上和终端里是 NSGo 自己画的菜单。它和 `desktop.PopupMenu` 一样接受 `core.MenuItem`，无论菜单朝哪边打开，都按给定顺序排列。菜单项的 `Icon` 在 macOS、Windows、Linux、iOS 以及 Android 10 及以上显示在文字旁；Web 和 HarmonyOS 的菜单不显示图标、副标题和快捷键。其他目标打不开菜单：系统没有这种菜单的 watchOS、tvOS 17.0 至 17.3 和小程序。在这些目标上用 `ui.Menu`，它由 NSGo 绘制，每个目标都能用。样式设了 `GlassEffect` 时，在 iOS 26 及以上，按钮的玻璃会连同内容一起变形成菜单，和系统按钮一样；内容（例如角标）超出按钮时除外。

```go
base.MenuButton{Label: "排序", Children: []core.Node{sortLabel}, Items: func() []core.MenuItem {
	return []core.MenuItem{
		{Label: "名称", Checked: sort.Get() == "name", OnSelect: func() { sort.Set("name") }},
		{Label: "日期", Checked: sort.Get() == "date", OnSelect: func() { sort.Set("date") }},
	}
}}
```

在 iOS 上，任何视图都可以有系统的右键菜单，长按或辅助点击打开：`core.View` 的 `IOS.ContextMenu` 返回菜单项，菜单随它们读取的内容更新。`base.ContextMenu` 也接受同样的 `IOS`，在其他平台上打开自己的 `Children`：

```go
base.ContextMenu{Trigger: photo, Children: menuItems, IOS: core.IOSViewProps{ContextMenu: func() []core.MenuItem {
	return []core.MenuItem{{Label: "分享", Symbol: "square.and.arrow.up", OnSelect: share}}
}}}
```

## 键盘

按 Esc 或点击外部关闭菜单，除非设置了 `NoCloseOnPressOutside`（桌面端仍报告 `OnCancel`）；`ConsumeOutsidePress` 可让点击外部在关闭弹出菜单时不穿透到底下内容。方向键在菜单项间移动，右方向键打开子菜单，回车选择。

需要自己的外观？用 [`base.Menu`](../authoring/base.md#menu)。
