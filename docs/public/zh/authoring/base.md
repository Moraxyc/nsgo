---
title: 无样式组件
description: NSGo 自己的无外观控件，可以逐个部件设置样式，或在其上构建带样式的组件库。
group: 编写组件
order: 103
---

`base` 包含 `ui` 的每个控件，有行为、状态和无障碍，但没有外观。每个部件接受 `Class`、`Style` 和 `StyleFunc`（[部件与状态](parts.md)），所以你可以给它自己的设计，或像 `ui` 那样包装它（[外观与主题](looks.md)）。在线体验中，每个控件都与它的 `ui` 形式并列展示。

控件接受 `Invalid` 来跟随校验 signal，用 `aria-invalid:` 设置样式。

## Button

`base.Button` 的外观来自 `Style`，内容来自 `Children`：

```go
base.Button{
	Label:   "保存",
	OnPress: func(core.PressEvent) { save() },
	Style: core.Style{Background: core.ColorAccent, Padding: core.Symmetric(8, 14), CornerRadius: 8, AlignSelf: core.AlignStart,
		Active: &core.Style{Opacity: core.Alpha(0.85)}},
	Children: []core.Node{core.Text{Content: "保存", Style: core.Style{Color: core.ColorAccentText}}},
}
```

`Disabled`、`Busy`、`Selected` 和 `Expanded` 把状态告诉样式和屏幕阅读器。`OnPressDown` 和 `OnPressUp` 用于按下反馈。

## Checkbox

方框一个样式，指示器一个样式，再加上你的标记：

```go
base.Checkbox{
	Checked:        done.Get,
	OnChange:       done.Set,
	Label:          "记住我",
	Style:          core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
	IndicatorStyle: core.Style{Width: core.Pt(18), Height: core.Pt(18), BorderWidth: 1, CornerRadius: 5},
	Indicator:      core.Icon{SVGFunc: lucide.Check, Style: core.Style{FontSize: 14}},
	Children:       []core.Node{core.Text{Content: "记住我"}},
}
```

`checked:` 类名能作用到指示器。`OnChangeEvent` 还能拿到按下时的修饰键，用于 Shift 范围选择。

## Switch

一个轨道和一个滑块，然后是标签：

```go
base.Switch{
	Checked:    dark.Get,
	OnChange:   dark.Set,
	Label:      "深色外观",
	Style:      core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
	TrackStyle: core.Style{Width: core.Pt(38), Height: core.Pt(22), CornerRadius: 11},
	ThumbStyle: core.Style{Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 9},
}
```

## Slider

`base.Slider` 接受 `base.SingleValue(v)` 或 `base.RangeValue(low, high)`，轨道、指示器和滑块分别设置样式：

```go
level := core.NewSignal(cx, 3.0)
base.Slider{
	Value:      func() base.SliderValue { return base.SingleValue(level.Get()) },
	OnChange:   func(v base.SliderValue) { level.Set(v.End) },
	Min:        func() float64 { return 0 },
	Max:        func() float64 { return 10 },
	Step:       func() float64 { return 1 },
	Label:      "等级",
	Style:      core.Style{Height: core.Pt(28)},
	TrackStyle: core.Style{Height: core.Pt(4), CornerRadius: 2},
	ThumbStyle: core.Style{Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 9},
}
```

`Axis` 让它竖直，`Marks` 添加刻度，`OnChangeEnd` 在拖动结束或松开按住的按键时报告。

## Rating

`base.Rating` 根据每颗星的填充程度（0 到 1）绘制它：

```go
base.Rating{
	Value:    score.Get,
	OnChange: score.Set,
	Half:     true,
	Label:    "评分",
	Star: func(i int, fill func() float64) core.Node {
		return core.Icon{SVGFunc: func() *core.SVG { return starOf(fill()) }}
	},
}
```

`Half` 允许半星。它是一个可调节的 Tab 停靠点。

## Select

`base.Select` 接受条目和一个 `*string` 值，`nil` 表示未选。触发器、弹出框和行分别设置样式：

```go
choice := core.NewSignal[*string](cx, nil)
base.Select{
	Items: func() []base.SelectItem {
		return []base.SelectItem{{Value: "s", Title: "小"}, {Value: "m", Title: "中"}}
	},
	Value:      choice.Get,
	OnChange:   choice.Set,
	Label:      "尺寸",
	Style:      core.Style{Height: core.Pt(28), Padding: core.Symmetric(4, 10), BorderWidth: 1, CornerRadius: 6},
	PopupStyle: core.Style{Padding: core.All(4), CornerRadius: 8},
	ItemStyle:  core.Style{Padding: core.Symmetric(4, 8), CornerRadius: 4},
}
```

同一 `Group` 的条目共用一个标题；`Searchable` 添加搜索框，`OnQueryChange` 报告其中的文字，`Query` 让应用掌管它；`Cleanable` 添加清除按钮。

## Tabs

`base.Tabs` 包含 `base.Tab`，用 `IndicatorStyle` 绘制指示器：

```go
base.Tabs{Label: "分区", IndicatorStyle: core.Style{Height: core.Pt(2), Background: core.ColorAccent}, Children: []core.Node{
	base.Tab{Label: "概览", Selected: func() bool { return section.Get() == "overview" },
		OnPress: func(core.PressEvent) { section.Set("overview") }, Children: []core.Node{core.Text{Content: "概览"}}},
	base.Tab{Label: "动态", Selected: func() bool { return section.Get() == "activity" },
		OnPress: func(core.PressEvent) { section.Set("activity") }, Children: []core.Node{core.Text{Content: "动态"}}},
}}
```

标签的 `Controls` 列出显示其内容的视图；该视图设为 `core.RoleTabPanel` 时以这个标签命名（见[无障碍](../accessibility.md)）。

方向键在标签之间移动。`Axis` 只取其中一对：横排用左右键，竖排用上下键，另一对留给页面，比如包着标签列表的滚动视图：`Axis: new(base.Horizontal)`。

## Dialog

`base.Dialog` 接受背景、层和弹出框的样式，`Animation` 或 `TransitionShader`，以及你的子元素。`OnConfirm` 在按回车时运行。`Presentation` 选择 iOS 的呈现方式。`base.Sheet` 从任意边滑出（底部面板会在 `Env.KeyboardHeight` 大于 0 时自动抬升、扣减底部安全区避免重复叠加、按剩余高度约束最大高度，并在关闭时调用 `DismissKeyboard`）。给底部面板设 `Detents`（`DetentMedium`、`DetentLarge`、`DetentHeight`、`DetentFraction`），它就停在这些高度，拖动在它们之间移动；`Detent` 或 `DefaultDetent` 选定其一，`OnDetentChange` 收到用户的改动（`Height` 和 `Fraction` 读出它的值，便于保存），`Grabber` 加一个逐级切换的把手；`base.Popover` 锚定在触发器上。`base.ShowAlertDialog` 显示系统的提醒框：

```go
base.ShowAlertDialog(cx, base.AlertDialog{
	Title: "删除这条笔记？",
	Actions: []core.AlertAction{
		{Label: "取消", Role: core.AlertCancel},
		{Label: "删除", Role: core.AlertDestructive},
	},
}, func(label string) {
	if label == "删除" {
		remove()
	}
})
```

它的 `Input` 和 `cx.ShowAlert` 的一样，用来请用户输入文字（[服务](../services.md#提醒框与剪贴板)）。

## Menu

`base.Menu` 从你的触发器打开菜单项，`base.ContextMenu` 在指针处打开，[由按键打开](../ui/menu.md#右键菜单)时在有焦点的视图旁，通过 `Open` 打开时在 `AnchorAt` 处（每个环境只保持一个绘制的右键菜单打开；`NoLongPress` 关闭 `ContextMenu` 内置的触屏长按触发）。在 `Menu`、`ContextMenu` 或 `Popover` 上设置 `NoCloseOnPressOutside` 可在点击外部时保持弹层打开（桌面端仍报告 `OnCancel`），或在 `Menu`、`ContextMenu` 上设置 `ConsumeOutsidePress` 让点击外部仅关闭弹层而不穿透到底下内容。`Checked` 让菜单项可勾选，`Indicator` 绘制它的标记：

```go
base.Menu{Trigger: core.Text{Content: "操作"}, Children: []core.Node{
	base.MenuItem{Label: "显示侧边栏", Checked: sidebar.Get, OnSelect: func() { sidebar.Set(!sidebar.Get()) }},
	base.Submenu{Label: "分享", Children: []core.Node{
		base.MenuItem{Label: "复制链接", OnSelect: copyLink},
		base.MenuItem{Label: "邮件", OnSelect: emailLink},
	}},
}}
```

## EmojiPicker

`base.EmojiPicker` 按应用语言中的名称搜索所有表情，带分类、最近使用和肤色：

```go
base.EmojiPicker{
	Recent:   recent.Get,
	OnSelect: func(e base.Emoji) { insert(e.Emoji) },
	Style:    core.Style{Width: core.Pt(320), Height: core.Pt(360)},
}
```

`ui.EmojiPicker` 是带主题的形式。`base.EmojiByShortcode` 可将精确的英文短代码（如 `:wave:` 或 `:wave_tone3:`）解析为本地化的 `base.Emoji`。

## 停靠工作区与可调整面板

`dock.Area`（`base/dock`，带主题形式为 `ui.DockArea`）组织标签页组、分割区域以及可选的左、右、底停靠栏，`base.ResizablePanelGroup` 沿单轴调整面板尺寸：

```go
dock.Area{
	Layout:         layout.Get,
	OnLayoutChange: layout.Set,
	HandleStyle:    core.Style{Background: core.ColorBorder},
	HandleStyleOf: func(h dock.Handle) core.Style {
		if h.State.Active() {
			return core.Style{Background: core.ColorAccent}
		}
		return core.Style{}
	},
	RenderPanel: renderPanel,
}
```

`HandleStyleOf`、`HandleThumbStyleOf`、`RenderHandle` 和 `OnHandleStateChange` 跟踪每条分隔条的 `base.ResizeHandleState`（`HandleIdle`、`HandleHovered`、`HandlePressed`、`HandleDragging`），在指针移出 3 pt 热区后仍保持被拖拽分隔条的高亮；`OnDividerDrag` 报告实时尺寸。
