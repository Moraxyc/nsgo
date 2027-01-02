---
title: 表单
description: 文本框、焦点、键盘、选项和校验。
group: 核心概念
order: 28
---

## 文本框

`ui.Input` 是平台的文本框。用 `Value` 和 `OnChange` 时，文本由应用保存：

```go
name, email := core.NewSignal(cx, ""), &core.Ref{}

ui.Input{
	Value:         name.Get,
	OnChange:      name.Set,
	Placeholder:   "你的名字",
	ReturnKeyType: core.ReturnKeyNext,
	OnSubmit:      func(string) { email.Focus() },
}
```

- `OnSubmit` 在按下回车时运行，收到的是你的 `Value`（即 `OnChange` 处理后的值）；没有设置 `Value` 时收到输入框里的文字。
- `Masked`（`MaskedFunc`）隐藏字符；`Multiline` 换行并随内容增高。
- `Readonly`（`ReadonlyFunc`）允许选择但不能编辑；`Disabled` 禁用。
- `KeyboardType`（`KeyboardTypeFunc`）选择手机键盘，比如 `core.KeyboardEmail`；`ReturnKeyType`（`ReturnKeyTypeFunc`）和 `SubmitBehavior`（`SubmitBehaviorFunc`）原地更新回车键外观与提交行为，保留焦点与选区。
- `ContinueLists` 让多行输入框在换行时续写 Markdown 列表，在空的列表项里换行则结束列表；`chat.Composer` 也有这个选项。
- `AutoComplete` 告诉系统要自动填充什么。
- `MaxLength` 限制长度。
- `OnKeyPress` 和 `OnPaste` 接收按键和粘贴；设 `PasteBehavior: core.PasteReport` 时可调用 `Ref.InsertText` 作为一次编辑替换选区或在光标处插入。
- `OnContextMenu` 用自定义菜单替代系统的编辑菜单（`ContextMenuEvent.Anchor` 给出所选行或文本框的纵向范围，便于在文字旁而非遮挡文字处弹出菜单）；选区保持原生，`Ref.EditActions` 报告可执行的编辑动作并由 `Ref` 的 `Cut`、`Copy`、`Paste`、`SelectAll`、`Undo`、`Redo` 执行。位于 `ContextMenu` 触发器中的文本框会改为打开该菜单。
- iOS 上的自定义编辑器可通过 `Input.IOS.HistoryActions` 返回可用的 `EditUndo` 和 `EditRedo` 标志，在 `OnEditAction` 中执行。历史为空时返回零，函数留空则沿用 UIKit 的撤销历史。
- macOS 输入法显式回改时，`Composition.Replacement` 记录组字开始前原文中的 UTF-16 范围。富文本编辑器以隐藏输入框的局部文本为准。范围失效或组字结束时该字段为 nil。
- `Suggest` 配合 `ui.SuggestList`，在 `@` 或其他触发字符后提供补全。

`chat.Composer` 设 `Variant: chat.ComposerInline` 时整个输入框排成一行，草稿只有一行时高 40 点，依次为 `Accessory`、文字、`Trailing` 和发送或停止按钮。草稿增高时按钮留在最后一行旁边，到 `MaxLines` 行（默认十行）后开始滚动。默认的 `chat.ComposerStacked` 把控件放在文字下方单独一行。

## 焦点与键盘

`Ref.Focus()` 聚焦文本框；`cx.DismissKeyboard()` 收起手机键盘。`OnFocus` 和 `OnBlur` 跟踪焦点。

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

用 `core.EnvKeyboard` 让内容停在手机键盘上方，并随键盘动画移动；它与 `core.EnvSafeArea` 组合使用时不会在键盘上方重复叠加底部安全区空隙：

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

滚动视图可以在拖动时收起键盘：

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## 选项

- `ui.Switch`：立即生效的设置。
- `ui.Checkbox`：选中、未选中或部分选中。
- `ui.RadioGroup` 和 `ui.Radio`：几项中选一项。
- `ui.Select`：多项中选一项，用下拉菜单或底部面板。
- `ui.NumberInput`：数字，带 `Min`、`Max`、`Step` 和 `Precision`；`Live` 会在输入范围内的数字时立即上报，不必等离开输入框，`OnSubmit` 在按下回车时上报当前值。
- `ui.DatePicker`（`DefaultMonth` 是为空时打开的月份）、`ui.TimeField`、`ui.ColorPicker`、`ui.TagInput` 和 `ui.OtpInput`（`Validation: base.OtpInputAlphanumeric` 除数字外也接受字母）。
- `ui.ShortcutInput`：为设置页录制键盘快捷键。获得焦点后，下一次按下的按键连同修饰键就是它的值，写法与键位映射绑定的按键相同（`"ctrl+shift+t"`），此时应用的快捷键不会触发；按 Escape 结束录制，按 Backspace 清除。

```go
notifications := core.NewSignal(cx, true)
ui.Switch{Checked: notifications.Get, OnChange: notifications.Set, Label: "通知"}

size := core.NewSignal(cx, "m")
ui.Select[string]{
	Options:  []ui.Option[string]{{Value: "s", Label: "小"}, {Value: "m", Label: "中"}, {Value: "l", Label: "大"}},
	Value:    size.Get,
	OnChange: size.Set,
	Label:    "尺寸",
}
```

```go
gravity := core.NewSignal(cx, 9.81)
ui.NumberInput{Value: gravity.Get, OnChange: gravity.Set, Min: 0, Max: 100, Step: 0.1, Precision: 0.01, Label: "重力"}
```

## 分组行

`ui.FormSection` 把行放在卡片上，上方有标题，下方有脚注，行之间有分隔线。`ui.FormRow` 是一行：标题、详情、图标或控件。它的 `Style` 合并到行的样式上，例如默认没有的 `Hover` 底色。

- `CardStyle` 修改卡片；`DividerInset` 调整分隔线。
- `LeadingWidth`、`TileSize` 和 `MinHeight` 调整行的尺寸。
- `TileColor` 和 `IconColor` 设置图标及其底块的颜色，`SymbolFunc` 和 `IconColorFunc` 让图标跟随状态变化，`TitleMaxLines` 和 `DetailMaxLines` 限制行数，`ValueStyle` 设置值的样式，`Accessory: ui.FormRowAccessoryExternal` 在会离开应用的行末显示箭头。
- `IconVariant: ui.FormRowIconPlain` 只用图标自己的颜色显示它，不带底块，适合表示状态的图标。
- `Menu` 是行的右键菜单；`SwipeLeading` 和 `SwipeTrailing` 是滑动后露出的操作，屏幕阅读器也会提供它们。第一个操作是 `ui.SwipeActionDanger` 时，滑到底会直接运行它。
- 单选时，用 `base.RadioGroup` 包住分组，并给行设置 `Role: core.RoleRadio` 和 `Accessory: ui.FormRowAccessoryCheck`，后者在 `Checked` 的行上显示勾选标记。在 `ui.FormList` 里不需要包这一层。

## 整页的行

`ui.FormList` 是由分组组成、可以滚动的页面：设置、表单，或按天分组的几千行。设置 `ui.Adapt{System: ui.SystemAuto}` 后，它在 iOS 上就是系统自己的表格 `UITableView`，单元格、滑动操作、菜单和大号文字都是系统的。在其他平台上它是 `ui` 的外观，较长的 `core.Each` 里的行在滚动进入视野时才构建。

```go
ui.FormList{
	OnRefresh: reload, Refreshing: refreshing.Get,
	OnLoadMore: nextPage, LoadingMore: loading.Get,
	Children: []core.Node{
		core.Each(days.Get, func(d Day) string { return d.Name }, func(cx *core.Scope, day func() Day, _ func() int) core.Node {
			return ui.FormSection{TitleFunc: func() string { return day().Name }, Children: []core.Node{
				core.Each(func() []Build { return day().Builds }, func(b Build) int { return b.ID }, func(cx *core.Scope, build func() Build, _ func() int) core.Node {
					return ui.FormRow{
						Icon: lucide.CircleCheck, Symbol: "checkmark.circle.fill", IconVariant: ui.FormRowIconPlain, IconColor: core.ColorSuccess,
						TitleFunc: func() string { return build().Title }, DetailFunc: func() string { return build().Branch },
						Value:         func() string { return build().Took },
						OnPress:       func() { open(build().ID) },
						Menu:          []core.Node{ui.MenuItem{Text: "复制链接", Symbol: "link", OnSelect: func() { copyLink(build()) }}},
						SwipeTrailing: []ui.SwipeAction{{Label: "删除", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: func() { remove(build().ID) }}},
					}
				}),
			}}
		}),
	},
}
```

- 它的子元素可以是 `ui.FormSection`、`ui.FormRow`、任何其他视图，以及增删它们的区域，例如 `core.Each` 和 `core.Show`。不是 `ui.FormRow` 的视图，例如 `ui.FormField` 或一段日志摘录，在 iOS 上显示在单元格里，与卡片同宽，高度由它自己决定。自己写的行用 `ui.FormRowMargin(cx)` 作左右内边距，文字的起止位置就和其他行对齐。
- 把 `Ref` 交给 `ui.NavHeader` 的 `Scroll`，就有大标题。`Ref.RevealKey(id, core.RevealOptions{})` 按键滚动到 `core.Each` 的某一行。
- `OnLoadMore` 在接近末尾时运行；`LoadingMore` 返回 true 期间不运行，末尾显示加载指示。
- 它的末尾会避开安全区、`ui.TabShell` 的悬浮标签栏和键盘：不要再为它们加内边距。
- 用到系统单元格没有的功能的行，例如 `Leading`、`Below` 或 `Style`，在单元格里保持 `ui` 的外观。

## 校验

规则由应用决定：把错误放在 signal 里，在 `OnSubmit` 或 `OnBlur` 中设置，用 `core.Show` 显示：

```go
address := core.NewSignal(cx, "")
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{
		Value:    address.Get,
		OnChange: func(v string) { address.Set(v); err.Set("") },
		Label:    "邮箱",
		OnSubmit: func(string) {
			if !strings.Contains(address.Get(), "@") {
				err.Set("请输入邮箱地址。")
			}
		},
	},
	core.Show{
		When: func() bool { return err.Get() != "" },
		Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: err.Get, Style: core.Style{FontSize: 12, Color: core.ColorDanger}}
		},
	},
)
```

在外层视图的 `Ref` 上调用 `AnimateLayout`，提示就会以动画出现。
