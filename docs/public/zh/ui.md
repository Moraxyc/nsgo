---
title: 组件参考
description: 最常用的组件，以及它们的变体、状态和无障碍。
group: 组件
order: 40
---

这些是 `ui` 的组件：带样式、跟随主题、支持无障碍。每页都从最短的示例开始。[在线体验](https://nsgo.dev/gallery/)可以在浏览器中查看每个组件的演示。

## 适配设备和窗口

组件在所有设备上都是同一尺寸、形态和外观。在根上调用 `ui.SetAdapt`，可以分别开启各项适配：

```go
func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	// ...
}
```

- `Touch`：按钮高 40、44 和 48 点，输入框与默认按钮等高，表单行至少 48 点。`ui.TouchAuto` 在触摸屏上（包括手机浏览器）开启。
- `Compact`：对话框、菜单和选择器从底部弹出面板。`ui.CompactAuto` 在窗口窄于 600 点时开启。
- `System`：使用平台自己的开关。`ui.SystemAuto` 在 macOS 和 iOS 上开启；`ui.SystemOn` 再加上 Android。在 iOS 上，按钮、菜单、选择框、分段标签、进度条、计量条和加载指示也使用 UIKit 自己的控件，iOS 26 起为液态玻璃，`ui.FormList` 就是它的表格（[整页的行](forms.md#整页的行)），其他地方的表单分组采用系统的尺寸；UIKit 控件做不到的用法（例如可搜索的选择框）保持 ui 的外观。在 `Icon` 之外设置 `Symbol`，这些控件在 iOS 上就改用对应的 SF Symbol，例如 `ui.Button{Icon: lucide.Share, Symbol: "square.and.arrow.up"}`。
- 每项默认关闭；`ui.TouchOn` 和 `ui.CompactOn` 在所有设备上开启。更深处的 `SetAdapt` 只作用于它自己的子树；只改一项时，修改 `ui.AdaptOf(cx)` 再设回去。

## 操作

- [按钮](ui/button.md)：按钮、图标按钮和链接。

## 文本与输入

- [文本](ui/text.md)：段落、span 和链接。
- [输入框](ui/input.md)：文本框。
- [复选框](ui/checkbox.md)、[开关](ui/switch.md)、[选择器](ui/select.md)和[滑块](ui/slider.md)。

## 集合

- [列表](ui/list.md)：任意数量的行，支持选择。
- [滚动](ui/scroll.md)：支持分页、吸附、缩放和刷新的滚动视图。

## 导航

- [标签页](ui/tabs.md)：标签列表、分段控件和系统标签栏。

## 浮层

- [对话框](ui/dialog.md)：模态框、底部面板和提醒框。
- [菜单](ui/menu.md)：菜单和右键菜单。
- [命令面板](ui/command.md)：命令面板和命令对话框。

## 提示条

`ui.Toaster` 显示会自动消失的简短消息。`Limit` 让它们排队，`ToastContent.Action` 添加按钮，`Toasts.Style` 统一修改样式。

## 在线体验中的更多组件

表格、图表、代码编辑器、富文本、终端、停靠面板，以及颜色、日期和表情选择器。

一些较大的组件可以复制到你的应用里修改：聊天、代码编辑器、提交图、差异视图、文件选择器、流程图、富文本编辑器和终端。见[复制组件](copying-components.md)。
