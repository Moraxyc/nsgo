---
title: 命令面板
description: 命令面板及其对话框。
group: 组件
order: 54
---

`ui.Command` 在搜索框下方按匹配度分组列出命令。`ui.CommandDialog` 将它放进模态对话框中，配合 [`ui.SetAdapt`](../ui.md#适配设备和窗口) 在小窗口中以底部面板显示。

```go
open := core.NewSignal(cx, false)
ui.CommandDialog{
	Open:         open.Get,
	OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
	Command: ui.Command{
		Items: func() []base.CommandItem {
			return []base.CommandItem{
				{ID: "new", Label: "新建文件", Group: "文件", Shortcut: "mod+n"},
				{ID: "open", Label: "打开文件", Group: "文件", Shortcut: "mod+o"},
			}
		},
		OnSelect: func(id string) {
			open.Set(false)
			run(id)
		},
	},
}
```

## 条目与筛选

- 每个 `base.CommandItem` 有 `ID` 和 `Label`，还可以设置 `Description`、`Keywords`、`Group`、`Shortcut`、`Icon`、`Leading`、`Trailing`、`Disabled` 和 `Checked`。
- `Query`、`DefaultQuery` 和 `OnQueryChange` 控制或监听搜索词；`Filter` 替换 `base.FilterCommands`，`NoFilter` 将筛选完全交给 `Items`。
- `ExpandOnSearch` 在输入非空白字符前只显示搜索框。
- `Header`、`Footer`、`SearchSuffix`、`Row`、`RenderItem`（可配合 `ui.CommandRow`）和 `RenderGroup` 用于自定义面板各区域。自定义条目行优先使用 `Row` 而非 `RenderItem`，以在筛选复用列表单元时原地更新视图。

## 文案与状态

- `Placeholder`、`SearchLabel`、`EmptyText` 和 `LoadingText` 分别设置搜索框占位文字、无障碍标签、无匹配提示和加载提示；留空时四者都有内置本地化默认值。
- `PlaceholderFunc`、`SearchLabelFunc`、`EmptyTextFunc` 和 `LoadingTextFunc` 替换对应字符串，并在面板打开期间跟随所读取的 signal 原地更新，不会重新挂载面板，也不会丢失输入、高亮或焦点。返回空字符串时回退到内置本地化默认值。
- `ui.CommandDialog` 的 `Style` 和 `StyleFunc` 修改界面样式；`StyleFunc` 在面板打开期间跟随所读取的 signal，例如随外观变化的背景。
- `Empty` 用自定义节点替代 `EmptyText` 和 `EmptyTextFunc`。
- `Loading` 返回 true 时用加载提示替代列表；`Error` 返回非空字符串时显示该错误信息。

```go
filesOnly := core.NewSignal(cx, false)
ui.Command{
	Items: items,
	PlaceholderFunc: func() string {
		if filesOnly.Get() {
			return "搜索文件…"
		}
		return "搜索命令…"
	},
	SearchLabelFunc: func() string {
		if filesOnly.Get() {
			return "搜索文件"
		}
		return "搜索命令"
	},
	EmptyTextFunc: func() string {
		if filesOnly.Get() {
			return "没有匹配的文件"
		}
		return "没有匹配的命令"
	},
	LoadingTextFunc: func() string {
		if filesOnly.Get() {
			return "正在搜索文件…"
		}
		return "正在搜索命令…"
	},
	Loading:  loading.Get,
	OnSelect: run,
}
```

## 键盘

搜索框保持焦点时，方向键和翻页键移动高亮，回车执行高亮项。按 Esc 先清空非空搜索词，再次按 Esc 调用 `OnCancel`（在 `ui.CommandDialog` 中关闭对话框）。

需要自己的外观？使用 `base.Command`（见[无样式控件](../authoring/base.md)）。
