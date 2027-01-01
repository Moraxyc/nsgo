---
title: 無障礙
description: 為螢幕閱讀器和鍵盤提供標籤、角色、值、操作和焦點。
group: 核心概念
order: 32
---

`ui` 的元件本身已經支援無障礙。本頁針對你自己建置的檢視。

## 螢幕閱讀器讀什麼

- `Label`：讀出的內容。沒有標籤的文字讀出它的內容。
- `Role`：它是什麼，比如 `core.RoleButton`、`RoleHeader`、`RoleCheckbox` 或 `RoleAdjustable`。
- `Hint`：啟用它會做什麼。
- `LabelFunc` 和 `HintFunc` 跟隨 訊號，比如語言切換。
- `KeyShortcuts`（`KeyShortcutsFunc`）告訴螢幕閱讀器哪些按鍵會啟用控制項，寫法與 `cx.OnKey` 相同，多個可選快速鍵以空格隔開，比如 `"mod+k"` 或 `"3 f5"`。它不綁定按鍵，仍需呼叫 `cx.OnKey`。`base.Button`、`base.Toggle`、`base.Checkbox` 和 `base.MenuItem` 都有它，`ui` 中帶 `Shortcut` 的控制項會回報該快速鍵。macOS、Windows、Linux（GTK 4.18 以上）和網頁會回報它；iOS、Android 和其他平台沒有對應的屬性。

```go
core.View{
	Role:  core.RoleButton,
	Label: "加入購物車",
	Hint:  "加入商品並開啟購物車",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` 把一組內容作為一個元素讀出，讓卡片的名稱和價格一起讀：

```go
core.View{Accessible: true, Label: "蘋果，每公斤 12 元", Children: []core.Node{
	core.Text{Content: "蘋果"},
	core.Text{Content: "每公斤 12 元"},
}}
```

- `AccessibilityElementsHidden` 隱藏裝飾，比如箭頭。
- `AccessibilityValue` 給出值，比如滑桿的數字。
- `AccessibilityOrientation` 說明控制項的方向，比如垂直的滑桿；`base.Slider` 會設定它。
- `Checked`、`Selected`、`Expanded`、`Busy` 和 `Invalid` 報告控制項的狀態。
- `AccessibilityCurrent` 標記一組項目中的目前項目，比如分頁的頁碼或精靈的步驟；`base.Pagination`、`base.Link`、`ui.Breadcrumbs` 和 `ui.Stepper` 會設定它。

## 可見標籤

`LabelFor` 把文字和控制項關聯起來：點選文字會聚焦控制項，文字也成為控制項的名稱。

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "郵箱", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` 用多個元素為控制項命名。

## 操作

`AccessibilityActions` 列出螢幕閱讀器可以對元素執行的操作，比如增加和減少；`OnAccessibilityAction` 處理它們。

```go
core.View{
	Role:  core.RoleAdjustable,
	Label: "數量",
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

## 即時變化

`LiveRegion` 在檢視文字變化時播報。`core.LiveRegionPolite` 等使用者空閒時播報；`LiveRegionAssertive` 立即打斷。`cx.Announce` 播報一條訊息。

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("購物車裡有 %d 件商品", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## 焦點與鍵盤

在桌面、Web 和 Apple TV 上，能按的檢視都是 Tab 停靠點。回車和空格按下聚焦的檢視，方向鍵在標籤、單選組和選單中移動。

- `NoFocus` 去掉停靠點；`Focusable` 新增停靠點。
- `Style.FocusVisible` 只在鍵盤聚焦時畫焦點環。
- `Ref.Focus()` 移動焦點；`core.FocusedRef(cx)` 記住焦點所在，以便之後恢復。
- 接了硬體鍵盤的手機也能聚焦可按的檢視。

## 使用者的設定

`cx.Env()` 報告 `ScreenReader()`、`ReduceMotion()`、`IncreaseContrast()`、`FontScale()` 和 `RTL()`。文字跟隨使用者的文字大小，除非設定了 `NoFontScaling`。
