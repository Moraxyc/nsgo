---
title: メニュー
description: メニュー、コンテキストメニュー、その項目。
group: コンポーネント
order: 52
---

`ui.Menu` はボタンから項目を開きます。[`ui.SetAdapt`](../ui.md) を使うと小さなウィンドウでは下からのシートになります。

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

メニューは自分で開閉し、`Open` と `OnOpenChange` でアプリが制御できます。

## 項目

- `ui.MenuItem`：`Text`、`Icon`、`Shortcut`、`OnSelect`。`Checked` でチェック、`Disabled` で無効、`ui.MenuItemDanger` で破壊的な操作を示します。
- `ui.MenuLabel` はグループの見出し、`ui.MenuSeparator` はグループの区切りです。
- `ui.Submenu` はさらに項目を持ちます。`TextFunc` はテキストをその場で変え、`Key` は行が再描画されても開いたままにします。

```go preview=menu/checked height=320
ui.Menu{Trigger: ui.Button{Text: "View", Variant: ui.ButtonGhost}, Children: []core.Node{
	ui.MenuLabel{Text: "Sort by"},
	ui.MenuItem{Text: "Name", Checked: func() bool { return sort.Get() == "name" }, OnSelect: func() { sort.Set("name") }},
	ui.MenuItem{Text: "Date", Checked: func() bool { return sort.Get() == "date" }, OnSelect: func() { sort.Set("date") }},
	ui.MenuSeparator{},
	ui.Submenu{Text: "Share", Children: []core.Node{
		ui.MenuItem{Text: "Copy link", OnSelect: copyLink},
		ui.MenuItem{Text: "Email", OnSelect: emailLink},
	}},
}}
```

## コンテキストメニュー

`ui.ContextMenu` は右クリックか、タッチスクリーンでは長押しで項目を開きます。

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

[`ui.SetAdapt`](../ui.md) で `System` を設定すると、iOS ではシステムのコンテキストメニューになります。トリガーがメニューの `Style.CornerRadius` の角丸で浮き上がり、その横に項目とサブメニューが並びます。システムは開閉を通知しないため、`Open`、`OnOpenChange`、`OnCancel`、`NoLongPress` を設定したものや、iOS が描けない項目を含むものは ui の見た目のままです。

## キーボード

Esc か外側のタップで閉じます。矢印キーで項目を移動し、右矢印でサブメニューを開き、Return で選びます。

独自の見た目が必要なら [`base.Menu`](../authoring/base.md#menu) を使ってください。
