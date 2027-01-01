---
title: 表單
description: 文字欄位、焦點、鍵盤、選項和校驗。
group: 核心概念
order: 28
---

## 文字欄位

`ui.Input` 是平台的文字欄位。用 `Value` 和 `OnChange` 時，文字由應用程式儲存：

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

- `Masked` 隱藏字元；`Multiline` 換行並隨內容增高。
- `Readonly` 允許選擇但不能編輯；`Disabled` 禁用。
- `KeyboardType` 選擇手機鍵盤，比如 `core.KeyboardEmail`。
- `AutoComplete` 告訴系統要自動填充什麼。
- `MaxLength` 限制長度。
- `OnKeyPress` 和 `OnPaste` 接收按鍵和貼上。
- `Suggest` 配合 `ui.SuggestList`，在 `@` 或其他觸發字元後提供補全。

## 焦點與鍵盤

`Ref.Focus()` 聚焦文字欄位；`cx.DismissKeyboard()` 收起手機鍵盤。`OnFocus` 和 `OnBlur` 跟蹤焦點。

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

用 `core.EnvKeyboard` 讓內容停在手機鍵盤上方，並隨鍵盤動畫移動：

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

捲動檢視可以在拖動時收起鍵盤：

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## 選項

- `ui.Switch`：立即生效的設定。
- `ui.Checkbox`：選中、未選中或部分選中。
- `ui.RadioGroup` 和 `ui.Radio`：幾項中選一項。
- `ui.Select`：多項中選一項，用下拉選單或底部面板。
- `ui.NumberInput`：數字，帶 `Min`、`Max`、`Step` 和 `Precision`。
- `ui.DatePicker`（`DefaultMonth` 是為空時開啟的月份）、`ui.TimeField`、`ui.ColorPicker`、`ui.TagInput` 和 `ui.OtpInput`（`Validation: base.OtpInputAlphanumeric` 除數字外也接受字母）。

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

## 分組行

`ui.FormSection` 把行放在卡片上，上方有標題，下方有腳註，行之間有分隔線。`ui.FormRow` 是一行：標題、詳情、圖示或控制項。

- `CardStyle` 修改卡片；`DividerInset` 調整分隔線。
- `LeadingWidth`、`TileSize` 和 `MinHeight` 調整行的尺寸。
- `TileColor` 和 `IconColor` 設定圖示及其底塊的顏色，`SymbolFunc` 和 `IconColorFunc` 讓圖示跟隨狀態變化，`TitleMaxLines` 和 `DetailMaxLines` 限制行數，`ValueStyle` 設定值的樣式，`Accessory: ui.FormRowAccessoryExternal` 在會離開應用程式的行末顯示箭頭。
- `IconVariant: ui.FormRowIconPlain` 只用圖示自己的顏色顯示它，不帶底塊，適合表示狀態的圖示。
- `Menu` 是行的右鍵選單；`SwipeLeading` 和 `SwipeTrailing` 是滑動後露出的操作，螢幕閱讀器也會提供它們。第一個操作是 `ui.SwipeActionDanger` 時，滑到底會直接執行它。
- 單選時，用 `base.RadioGroup` 包住分組，並給行設定 `Role: core.RoleRadio` 和 `Accessory: ui.FormRowAccessoryCheck`，後者在 `Checked` 的行上顯示勾選標記。在 `ui.FormList` 裡不需要包這一層。

## 整頁的行

`ui.FormList` 是由分組組成、可以捲動的頁面：設定、表單，或按天分組的幾千行。設定 `ui.Adapt{System: ui.SystemAuto}` 後，它在 iOS 上就是系統自己的表格 `UITableView`，儲存格、滑動操作、選單和大號文字都是系統的。在其他平台上它是 `ui` 的外觀，較長的 `core.Each` 裡的行在捲動進入視野時才建置。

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
						Menu:          []core.Node{ui.MenuItem{Text: "複製連結", Symbol: "link", OnSelect: func() { copyLink(build()) }}},
						SwipeTrailing: []ui.SwipeAction{{Label: "刪除", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: func() { remove(build().ID) }}},
					}
				}),
			}}
		}),
	},
}
```

- 它的子元素可以是 `ui.FormSection`、`ui.FormRow`、任何其他視圖，以及增刪它們的區域，例如 `core.Each` 和 `core.Show`。不是 `ui.FormRow` 的視圖，例如 `ui.FormField` 或一段日誌摘錄，在 iOS 上顯示在儲存格裡，與卡片同寬，高度由它自己決定。自己寫的列用 `ui.FormRowMargin(cx)` 作左右內邊距，文字的起訖位置就和其他列對齊。
- 把 `Ref` 交給 `ui.NavHeader` 的 `Scroll`，就有大標題。`Ref.RevealKey(id, core.RevealOptions{})` 按鍵捲動到 `core.Each` 的某一行。
- `OnLoadMore` 在接近末尾時執行；`LoadingMore` 返回 true 期間不執行，末尾顯示載入指示。
- 它的末尾會避開安全區、`ui.TabShell` 的懸浮標籤欄和鍵盤：不要再為它們加內邊距。
- 用到系統儲存格沒有的功能的行，例如 `Leading`、`Below` 或 `Style`，在儲存格裡保持 `ui` 的外觀。

## 校驗

規則由應用程式決定：把錯誤放在 訊號 裡，在 `OnSubmit` 或 `OnBlur` 中設定，用 `core.Show` 顯示：

```go
address := core.NewSignal(cx, "")
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{
		Value:    address.Get,
		OnChange: func(v string) { address.Set(v); err.Set("") },
		Label:    "郵箱",
		OnSubmit: func(string) {
			if !strings.Contains(address.Get(), "@") {
				err.Set("請輸入郵箱地址。")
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

在外層視圖的 `Ref` 上呼叫 `AnimateLayout`，提示就會以動畫出現。
