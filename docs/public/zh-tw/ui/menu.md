---
title: 選單
description: 選單、右鍵選單和選單項。
group: 元件
order: 52
---

`ui.Menu` 從按鈕開啟選單項，搭配 [`ui.SetAdapt`](../ui.md) 在小視窗中從底部彈出面板。

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "操作", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "重新命名", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "複製一份", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "刪除", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

選單自己開啟和關閉；`Open` 和 `OnOpenChange` 讓應用程式控制它。

## 選單項

- `ui.MenuItem`：`Text`、`Icon`、`Shortcut` 和 `OnSelect`。`Checked` 顯示勾選；`Disabled` 禁用；`ui.MenuItemDanger` 標記為危險操作。
- `ui.MenuLabel` 是分組標題；`ui.MenuSeparator` 分隔分組。
- `ui.Submenu` 包含更多選單項。`TextFunc` 就地更新文字；`Key` 讓所在的列重新渲染時它仍保持開啟。

```go preview=menu/checked height=320
ui.Menu{Trigger: ui.Button{Text: "顯示", Variant: ui.ButtonGhost}, Children: []core.Node{
	ui.MenuLabel{Text: "排序方式"},
	ui.MenuItem{Text: "名稱", Checked: func() bool { return sort.Get() == "name" }, OnSelect: func() { sort.Set("name") }},
	ui.MenuItem{Text: "日期", Checked: func() bool { return sort.Get() == "date" }, OnSelect: func() { sort.Set("date") }},
	ui.MenuSeparator{},
	ui.Submenu{Text: "分享", Children: []core.Node{
		ui.MenuItem{Text: "複製連結", OnSelect: copyLink},
		ui.MenuItem{Text: "郵件", OnSelect: emailLink},
	}},
}}
```

## 右鍵選單

`ui.ContextMenu` 在右鍵或觸屏長按時開啟選單項：

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "開啟", OnSelect: open},
	ui.MenuItem{Text: "刪除", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

[`ui.SetAdapt`](../ui.md#適配裝置和視窗) 設了 `System` 時，iOS 顯示系統自己的右鍵選單：觸發器按選單的 `Style.CornerRadius` 圓角浮起，選單項（包括子選單）列在旁邊。系統不回報選單的開啟和關閉，所以設了 `Open`、`OnOpenChange`、`OnCancel` 或 `NoLongPress`，或者含有 iOS 畫不出的選單項時，保持 ui 的外觀。

## 鍵盤

按 Esc 或點選外部關閉選單。方向鍵在選單項間移動，右方向鍵開啟子選單，回車選擇。

需要自己的外觀？用 [`base.Menu`](../authoring/base.md#menu)。
