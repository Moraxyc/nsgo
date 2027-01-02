---
title: 导航
description: 导航栈、标题栏、模态框、菜单、分栏和标签栏。
group: 核心概念
order: 27
---

## 导航栈

`base.NewNav` 保存一个页面栈：`Push` 打开页面，`Pop` 返回，`PopToRoot` 回到第一页，`Replace` 替换顶部页面。下面的页面保持挂载并保留状态。`ui.NavPage` 给页面加上背景和 `ui.NavHeader`。

```go
nav := base.NewNav(cx, "inbox")

return nav.Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, route string, depth func() int) base.NavPage {
	if route == "inbox" {
		return ui.NavPage(cx, base.NavPage{Title: "收件箱", Children: []core.Node{
			ui.Button{Text: "打开一条消息", OnPress: func() { nav.Push("message") }},
		}}, ui.NavHeader{})
	}
	return ui.NavPage(cx, base.NavPage{Title: "消息"}, ui.NavHeader{
		OnBack: func() { nav.Pop(1) }, BackLabel: "收件箱",
		Trailing: []core.Node{ui.IconButton{Icon: lucide.Archive, Label: "归档", Variant: ui.IconButtonGhost, OnPress: archive}},
	})
})
```

在 iOS 和 Android 上，标题栏、返回按钮和转场由系统绘制；其他平台由 `ui` 绘制。

键盘焦点跟随页面移动。当下层页面持有焦点时，推入的新页面会接过焦点：优先聚焦带 `AutoFocus` 的输入框，在桌面端则聚焦第一个可用控件。弹出返回时，焦点会回到原先持有它的视图（例如打开该页面的按钮）。在未接硬件键盘的触屏设备上，返回时不会重新聚焦文本框，以免弹出软键盘。

- 页面自己的 `Header` 替换标题，比如放一个搜索框。
- `HeaderLargeTitle` 显示大标题，页面滚动时收起。
- `HeaderTitleStyle` 设置标题字体。
- `cx.OnBackPress` 在返回前运行，用于处理未保存的修改。历史导航处理器可通过 `cx.OnBackPressWith` 设置 `core.BackOptions.IgnoreEscape` 以忽略 Esc 键而仍响应返回按钮、触控板滑动和 `Cmd-[` / `Alt+Left`，用 `cx.OnForwardPress` 响应前进导航，并用 `cx.OnSwipeNav`（`core.SwipeNavEvent`）读取 macOS 触控板双指水平滑动的实时进度。在 Android 14+ 上用 `cx.OnBackPressWith` 搭配 `core.BackOptions.OnProgress` 可从 `core.BackProgress`（`Edge`、`[0, 1]` 内的 `Progress` 以及 `BackGestureStart`/`Move`/`Cancel`/`Finish` 阶段）驱动自定义预测式返回手势；最顶层模态框内的处理器在关闭模态框前优先生效，而模态框背后的处理器在模态框打开期间暂停响应。在 iOS 26+ 上，除屏幕边缘外，在页面内容区向右（RTL 下向左）滑动也可触发原生交互式返回，并自动让步给横向滚动视图、`OnPan`、非被动 `OnTouch`/触控响应器、滑块、行侧滑操作、文本选区手柄、WebView 与地图。`NoPopOnSwipe` 会同时关闭 iOS 的边缘和全屏内容滑动返回。

## 全屏

`mobile.Immersive(cx, true)` 在手机上隐藏系统栏，`false` 恢复。页面或对话框可以在显示期间用 `StatusBar: core.StatusBarSetting{Immersive: core.ToggleOn}` 请求全屏。

## 模态框

`ui.Dialog` 在应用上方显示一个界面；`ui.Sheet` 从底部滑出一个面板。两者都在按 Esc 或点击外部时关闭。

```go
ui.Dialog{
	Open:         dialog.Get,
	OnOpenChange: func(open bool, _ base.Reason) { dialog.Set(open) },
	Title:        "重命名",
	Description:  "新名称会显示在所有地方。",
	Children:     []core.Node{ui.Input{Value: name.Get, OnChange: name.Set}},
	Footer: []core.Node{
		ui.Button{Text: "取消", Variant: ui.ButtonSecondary, OnPress: func() { dialog.Set(false) }},
		ui.Button{Text: "保存", OnPress: save},
	},
}
```

`ui.AlertDialog` 请用户确认，`cx.ShowAlert` 显示系统的提醒框（[对话框](ui/dialog.md)）。

## 菜单

`ui.Menu` 从按钮打开菜单项。`ui.ContextMenu` 在右键或长按时打开。`ui.Popover`、`ui.HoverCard` 和 `ui.Tooltip` 在控件旁显示其他内容。在 `ui.Popover` 和 `base.Popover` 上，`Label`/`LabelFunc` 为触发器命名，`PopupLabel`/`PopupLabelFunc` 为屏幕阅读器命名弹层对话框。

```go
ui.Menu{Trigger: ui.Button{Text: "操作", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "重命名", OnSelect: rename},
	ui.MenuItem{Text: "复制一份", OnSelect: duplicate},
	ui.MenuItem{Text: "删除", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

弹出框的 `OnPress` 返回 false 时保持关闭，适合只在某些情况下先询问的操作：

```go
ui.Popover{Trigger: ui.Button{Text: "发布", Disabled: nothingToShip}, OnPress: func() bool {
	if !protected() {
		ship()
	}
	return protected()
}, Children: []core.Node{confirmShip}}
```

## 分栏

`base.SplitView` 并排显示侧栏、可选的内容栏和详情栏，每栏各有自己的导航栈。用户可在你设定的范围内通过分隔条拖动调整栏宽；屏幕阅读器默认称其为“调整大小”，除非由 `HandleLabel` 命名。`Visibility` 决定显示哪些栏：`base.AllColumns`、`base.DoubleColumn`（不含侧栏）或 `base.DetailOnly`。窗口窄于 `CompactWidth` 时，只有它显示的第一栏铺满视图，各栏的导航栈都保留页面。`Visibility` 留空时由分栏自己保存，`OnVisibilityChange` 告诉你用户显示了哪些栏。`ui.SplitView` 用同样的字段，带 NSGo 的外观。

在 iOS 上，分栏就是系统的 `UISplitViewController`：Liquid Glass 浮动侧栏，带系统的侧栏按钮和边缘轻扫；窄于 `CompactWidth` 时收拢成一个导航栈，在某栏的第一页返回会显示上一栏。那里请让侧栏页面背景透明，以显出玻璃效果。

```go
return base.SplitView{
	Sidebar:      folders.Stack(core.Style{FlexGrow: 1}, folderPage),
	Detail:       messages.Stack(core.Style{FlexGrow: 1}, messagePage),
	Visibility:   visibility.Get, // 窄窗口下设为 base.DetailOnly 以打开邮件
	CompactWidth: 600,
	SidebarWidth: base.SplitColumnWidth{Min: 180, Ideal: 240, Max: 320},
	HandleStyle:  core.Style{Background: core.RGB(0xdddddd)},
}
```

## 标签

- `ui.Tabs` 是分段控件或标签列表。
- `ui.Sidebar` 放桌面侧栏的分区，可通过 `Label`/`LabelFunc` 为屏幕阅读器命名。`SidebarItem` 支持紧凑双行项（`Subtitle`/`SubtitleFunc`、与 `Icon` 对齐的 `SubtitleIcon`、`Trailing`、`SubtitleTrailing` 和 `Dimmed`），且 `SectionsFunc` 按 `ID` 保留行视图，重排时原地移动而不重建。`RowStyle` 调整行的样式：选中行的底色和字重写在它的 `Selected` 里；同时设了 `Hover` 时写在 `AriaSelected` 里，指针移上去也不会变。
- `ui.TabShell` 把应用的顶层分区放在标签栏旁边。当所有标签都是带 `SystemIcon` 或 `Icon` 的分区时，在 iOS 和 Android 上用系统标签栏，其他平台自己绘制。`BarHidden` 在详情页隐藏它。
  - `ShellTab.TestID` 命名绘制栏里的标签或操作按钮（以及系统栏项的标识符），方便测试按 ID 点击和断言选中态；需要命名分区容器视图时用 `ShellTab.SectionTestID`。
  - 设置 `ShellTab.OnPress`（可搭配 `Variant: ui.ShellTabAccent`，纯图标操作搭配 `Label`/`LabelFunc`）可在栏里放一个操作按钮（例如打开面板的 `+`）：点击时只执行回调、不改变 `Selected`，无障碍角色为按钮而非标签。包含操作项的 `TabShell` 在所有平台都会回退到绘制栏。
  - 设置 `Form: ui.TabShellSidebar` 显示为侧边栏，或用 `Widths` 按窗口宽度选择形态和边，例如手机上底部标签栏、平板上导航栏（`Edge: mobile.TabBarLeading`）、宽窗口上侧边栏（[标签栏](ui/tabs.md#标签栏)）。形态切换时分区保留状态。
- `mobile.TabBar` 是 iOS 和 Android 的系统标签栏，带液态玻璃或 Material 外观。`Badge` 显示数字或小红点，`TabBarItem.IconColor` 给某一项的图标单独设色（选中与否都不变），`TabBarItem.TestID` 设置各项标识符。

```go
mobile.TabBar{
	Items: []mobile.TabBarItem{{Title: "首页", Icon: "house"}, {Title: "搜索", Icon: "magnifyingglass"}},
	Selected: func() int { return tab.Get() },
	OnChange: func(i int) { tab.Set(i) },
}
```

`mobile.IsAvailable(cx)` 说明系统标签栏是否显示；其他平台请用 `ui.Tabs`。
