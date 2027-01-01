---
title: 清單與捲動
description: 原生捲動檢視，以及只建置螢幕上的行的清單。
group: 核心概念
order: 26
---

## 捲動檢視

`core.Scroll` 是平台自己的捲動檢視：慣性、回彈和捲軸都是原生的。子元素縱向排列，設定 `Horizontal` 後橫向排列。

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

把內邊距放在內容上，而不是捲動檢視外面，這樣捲軸貼著邊緣。

- `Behavior` 設定分頁、吸附、回彈，以及何時收起鍵盤。
- `OnRefresh` 和 `Refreshing` 實現下拉重新整理。
- `OnLoadMore` 在接近末尾時執行，用於載入下一頁；`LoadingMore` 返回 true 期間不執行。
- `MinZoomScale` 和 `MaxZoomScale` 允許雙指縮放。
- `OnScroll` 報告偏移；`Ref` 用 `ScrollTo`、`ScrollToEnd` 和 `ScrollBy` 在程式碼中捲動，用 `RevealKey` 捲動到 `core.Each` 的某一行。

```go
page := core.Scroll{
	OnScroll: func(e core.ScrollEvent) { y.Set(e.Offset.Y) },
	Behavior: core.ScrollBehavior{
		Paging:                    true,
		KeyboardDismissMode:       core.KeyboardDismissOnDrag,
		KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
	},
	Children: []core.Node{...},
}
```

## 清單

`core.List` 顯示任意數量的行，只建置靠近螢幕的行。`Count` 給出行數，`Row` 建置一行，`Key` 讓每行始終對應自己的條目。

```go
core.List{
	Count:         func() int { return len(items.Get()) },
	Key:           func(i int) any { return items.Get()[i].ID },
	EstimatedSize: 56,
	Row: func(cx *core.Scope, r core.ListRow) core.Node {
		return core.VStack(core.Style{Padding: core.All(12)},
			core.Text{ContentFunc: func() string { return items.Get()[r.Index()].Title }},
		)
	},
}
```

行會被複用：在 `ContentFunc` 等函式里讀取 `r.Index()`，不要在建置行時只讀一次。

- `Header`、`Footer`、`Empty` 和 `Separator` 填充行的前後和之間。
- `NumColumns` 排成網格；`Horizontal` 橫向捲動。
- `StickyHeaderIndices` 固定某些行，比如分組標題。
- `OnLoadMore` 在接近末尾時執行，用於載入下一頁。
- `Alignment: core.ListAlignEnd` 從末尾開始並跟隨新行，就像聊天那樣。
- `Ref.ScrollToIndex` 捲動到某一行。

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## 分組清單

`ui.FormList` 把行顯示在卡片上，分成帶標題的分組，例如設定或按天分組的條目；開啟 `ui.Adapt.System` 後，在 iOS 上就是系統自己的表格：[整頁的行](forms.md#整頁的行)。

## 表格

`base/datatable` 能顯示百萬行，帶固定表頭、固定列、排序、選擇，以及調整和移動列。`base.Table` 是適合少量資料的普通表格，`base/plot` 繪製圖表。
