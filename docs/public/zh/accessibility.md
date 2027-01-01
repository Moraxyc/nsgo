---
title: 无障碍
description: 为屏幕阅读器和键盘提供标签、角色、值、操作和焦点。
group: 核心概念
order: 32
---

`ui` 的组件本身已经支持无障碍。本页针对你自己构建的视图。

## 屏幕阅读器读什么

- `Label`：读出的内容。没有标签的文本读出它的内容。
- `Role`：它是什么，比如 `core.RoleButton`、`RoleHeader`、`RoleCheckbox` 或 `RoleAdjustable`。
- `Hint`：激活它会做什么。
- `LabelFunc` 和 `HintFunc` 跟随 signal，比如语言切换。
- `KeyShortcuts`（`KeyShortcutsFunc`）告诉屏幕阅读器哪些按键会激活控件，写法与 `cx.OnKey` 相同，多个可选快捷键用空格隔开，比如 `"mod+k"` 或 `"3 f5"`。它不绑定按键，仍需调用 `cx.OnKey`。`base.Button`、`base.Toggle`、`base.Checkbox` 和 `base.MenuItem` 都有它，`ui` 中带 `Shortcut` 的控件会报告该快捷键。macOS、Windows、Linux（GTK 4.18 及以上）和网页会报告它；iOS、Android 和其他平台没有对应的属性。

```go
core.View{
	Role:  core.RoleButton,
	Label: "加入购物车",
	Hint:  "加入商品并打开购物车",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` 把一组内容作为一个元素读出，让卡片的名称和价格一起读：

```go
core.View{Accessible: true, Label: "苹果，每公斤 12 元", Children: []core.Node{
	core.Text{Content: "苹果"},
	core.Text{Content: "每公斤 12 元"},
}}
```

- `AccessibilityElementsHidden` 隐藏装饰，比如箭头。
- `AccessibilityValue` 给出值，比如滑块的数字。
- `AccessibilityOrientation` 说明控件的方向，比如竖直的滑块；`base.Slider` 会设置它。
- `Checked`、`Selected`、`Expanded`、`Busy` 和 `Invalid` 报告控件的状态。
- `AccessibilityCurrent` 标记一组项目中的当前项，比如分页的页码或向导的步骤；`base.Pagination`、`base.Link`、`ui.Breadcrumbs` 和 `ui.Stepper` 会设置它。

## 可见标签

`LabelFor` 把文本和控件关联起来：点击文本会聚焦控件，文本也成为控件的名称。

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "邮箱", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` 用多个元素为控件命名。

## 列表和标签页面板

`RoleList` 包含若干 `RoleListItem`，屏幕阅读器会连同项目数一起读出，比如排行榜或商店的各行。标签页在 `Controls` 中列出的 `RoleTabPanel` 视图以该标签页命名；多个标签页共用一个面板时，以选中的那个命名：

```go
panel := new(core.Ref)
base.Tabs{Children: []core.Node{base.Tab{Label: "糖果", Controls: []*core.Ref{panel}, Selected: candy}}}
core.View{Ref: panel, Role: core.RoleTabPanel, Children: []core.Node{
	core.View{Role: core.RoleList, Children: rows}, // 每行是一个 RoleListItem 的 core.View
}}
```

测试中用 `role:list`、`role:listitem` 和 `role:tabpanel` 找到它们。

## 操作

[右键菜单](ui/menu.md#右键菜单)和你自己的 `OnContextMenu` 不用另外声明操作：屏幕阅读器用自己的命令就能在它读到的元素或画布节点上打开菜单（macOS 上是旁白的 VO-Shift-M，Windows 上是 UI Automation 的 `ShowContextMenu`，Linux 上是 `menu.popup` 操作、多行文本框上是 `context.menu`，Android 上是上下文点击和长按操作）。TalkBack 里双击并按住就是手指长按，同样会打开 `ContextMenu`。Linux 的画布节点和单行文本框没有这个操作，单行文本框的菜单可以用菜单键打开。

`AccessibilityActions` 列出屏幕阅读器可以对元素执行的操作，比如增加和减少；`OnAccessibilityAction` 处理它们。

```go
core.View{
	Role:  core.RoleAdjustable,
	Label: "数量",
	AccessibilityValue: func() core.AccessibilityValue {
		return core.AccessibilityValue{Max: 10, Now: float32(n.Get()), Text: fmt.Sprintf("%d 件", n.Get())}
	},
	AccessibilityActions: []core.AccessibilityAction{{Name: core.ActionIncrement}, {Name: core.ActionDecrement}},
	OnAccessibilityAction: func(name string) {
		if name == core.ActionIncrement {
			n.Update(func(v int) int { return v + 1 })
		} else {
			n.Update(func(v int) int { return v - 1 })
		}
	},
	Children: quantityControls,
}
```

## 实时变化

`LiveRegion` 在视图文字变化时播报。`core.LiveRegionPolite` 等用户空闲时播报；`LiveRegionAssertive` 立即打断。`cx.Announce` 播报一条消息。

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("购物车里有 %d 件商品", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

倒计时或时钟用 `RoleTimer`：屏幕阅读器走到它时读出时间，不会每跳一次就播报一次。测试中用 `role:timer` 找到它。

## 焦点与键盘

在桌面、Web 和 Apple TV 上，能按的视图都是 Tab 停靠点。回车和空格按下聚焦的视图，方向键在标签、单选组和菜单中移动。

- `NoFocus` 去掉停靠点；`Focusable` 添加停靠点。
- `Style.FocusVisible` 只在键盘聚焦时画焦点环。
- 代码编辑器默认保留 Tab 用于缩进，按 Ctrl+M（Apple 平台为 Ctrl+Shift+M）后改由 Tab 移动焦点（[代码编辑](text.md#代码编辑)）。
- `Ref.Focus()` 移动焦点；`core.FocusedRef(cx)` 记住焦点所在，以便之后恢复。
- 接了硬件键盘的手机也能聚焦可按的视图。

## 用户的设置

`cx.Env()` 报告 `ScreenReader()`、`ReduceMotion()`、`IncreaseContrast()`、`Captions()`、`MonoAudio()`、`DifferentiateWithoutColor()`、`DimFlashingLights()`、`SwitchControl()`、`FontScale()` 和 `RTL()`。每一项都是随系统变化更新的 signal，在没有对应系统 API 的目标上返回 `false`：

- `Captions()`：iOS、tvOS、macOS 和 Android。
- `MonoAudio()`：iOS、tvOS、Android 和 Windows。
- `DifferentiateWithoutColor()`：iOS、tvOS、macOS 和 watchOS。
- `DimFlashingLights()`：iOS、tvOS（16.4+）和 macOS（13.3+）。
- `SwitchControl()`：iOS、tvOS、macOS、watchOS 和 Android（开关控制）。

文本按应用设置的字号绘制，在所有设备上都一样，并跟随用户的文字大小，除非设置了 `NoFontScaling`。

## 画布无障碍

自绘的 `core.Canvas` 控件通过 `Drawing.Node(core.CanvasNode{...})` 向屏幕阅读器和 `nsgotest` 暴露语义子节点。每个节点可携带 `ID`、`Bounds`、`Role`、`Label`、`Hint`、数值范围（`Value`、`Min`、`Max`、`Step`）和 `ValueText`、状态（`Selected`、`Disabled`、`Expanded`、三态 `Checked`、`Busy`）、与视图的 `AccessibilityOrientation` 相同的 `Orientation`、`Live` 区域以及 `Actions`。在 `core.Canvas.OnAccessibilityAction` 中处理屏幕阅读器操作，并用 `Ref.SetAccessibilityFocusNode(id)` 以编程方式移动焦点。

画布对辅助技术而言是一张图片，由它的 `Label` 命名；没有标签的画布是一张无标签图片，无障碍审查会报告它。只做装饰、或绘制的场景含义由其他视图表达的画布，设置 `ElementsHidden` 即可在所有平台上隐藏它及其节点（在 Web 上为 `aria-hidden`）。

## 目标平台支持

| 目标 | 辅助技术 | 标准视图 | `CanvasNode` |
| --- | --- | --- | --- |
| macOS | 旁白（`NSAccessibility`） | 支持 | 支持 |
| iOS | 旁白（`UIAccessibility`） | 支持 | 支持 |
| tvOS | 旁白（`UIAccessibility` + Focus Engine） | 支持 | 支持 |
| Android | TalkBack（`AccessibilityNodeInfo` / `AccessibilityNodeProvider`） | 支持 | 支持 |
| Windows | 讲述人 / NVDA（UI Automation） | 支持（标准 UIA 模式；无自定义操作菜单） | 部分支持（`Invoke`、`RangeValue`、`Toggle`、`ExpandCollapse`、`SelectionItem`、实时区域和焦点；`CanvasActionScroll` / `CanvasActionDismiss` 降级为键盘或指针交互） |
| Linux | Orca（GTK 4 `GtkAccessible` / AT-SPI） | 部分支持（GTK 无分组与自定义操作菜单） | 支持 |
| Web | VoiceOver / NVDA / JAWS（WAI-ARIA DOM） | 支持（标准键盘操作；无自定义操作菜单） | 支持 |
| watchOS | 旁白（SwiftUI 修饰符） | 部分支持（标签、提示、值、特征、数码表冠；无实时区域与编程焦点） | 不支持（安全空操作；画布正常绘制并保留视图级标签/提示） |
| HarmonyOS | 鸿蒙屏幕朗读（ArkUI） | 部分支持（标签、提示、禁用/无效、`Announce`；暂未接入角色、焦点与操作） | 不支持（安全空操作；画布正常绘制并保留视图级标签/提示） |
| 小程序 | 宿主 ARIA 属性 | 部分支持（角色、标签、状态、`aria-live`；无范围值、焦点与操作） | 不支持（安全空操作；画布正常绘制并保留视图级 ARIA） |
| 小游戏 | 无（纯画布运行时） | 降级（保留在引擎与 `nsgotest` 中；无宿主无障碍树） | 不支持（安全空操作；可在 `nsgotest` 中检查） |
| TUI | 终端模拟器屏幕阅读器 | 降级（支持键盘 Tab 焦点；无系统无障碍树） | 不支持（空白单元格容器；可在 `nsgotest` 中检查） |
