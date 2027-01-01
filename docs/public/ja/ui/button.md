---
title: ボタン
description: ボタンとそのバリアントとサイズ、アイコンボタン、リンク。
group: コンポーネント
order: 41
---

`ui.Button` は押されると `OnPress` を実行します。

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## バリアントとサイズ

- `Variant`：`ButtonPrimary`（既定）、`ButtonSecondary`、`ButtonOutline`、`ButtonGhost`、`ButtonTinted`、`ButtonDanger`、`ButtonGhostTinted`、`ButtonGhostDanger`。
- `Size`：`SizeDefault`、`SizeSmall`、`SizeLarge`。[`ui.SetAdapt`](../ui.md) のタッチサイズではボタンが高くなります。
- `Icon` で先頭にアイコンを付け、`Flex` で行の幅を分け合います。

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` はボタンのレイアウトを決めます。たとえばコンテナいっぱいに広げます。

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## アイコンボタン

`ui.IconButton` はアイコンだけのボタンです。`Label` を付けてください。スクリーンリーダーが読み、デスクトップではツールチップになります。

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## 状態

`Disabled` は関数を取るのでシグナルに従います。

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` は処理中にスピナーを表示して押下を無視し、`BusyLabel` は横にメッセージを出します。

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` はテキストのあとに `⌘↩` などのキーを表示します。キーの割り当てはアプリが行います。

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## リンク

`ui.Link{Text: "Docs", Href: "/docs"}` はアクセントカラーのリンクです。

## アクセシビリティ

ボタンはテキストを名前とするボタンとして読まれ、`Label` で名前を置き換えられます。Return と Space でフォーカスされたボタンを押します。

独自の見た目が必要なら [`base.Button`](../authoring/base.md#button) を使ってください。
