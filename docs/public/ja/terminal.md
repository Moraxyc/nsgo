---
title: ターミナル
description: ターミナルでプログラムを動かすか、リモートのセッションを表示する。
group: コアコンセプト
order: 35
---

## セッション

`base/terminal` はターミナルのセッションを動かして表示し、`ui/terminal` は `ui` の見た目、コンテキストメニュー、タッチ用キーバーを加えます。セッションはアプリが作って閉じます。

```go
t, err := terminal.New(terminal.Options{CursorBlink: true})
if err != nil {
	return core.Text{Content: err.Error()}
}
cx.Cleanup(func() { t.Close() })
return terminal.View{
	Terminal: t, AutoFocus: true,
	MinimumContrast: 4.5, PaddingColor: terminal.PaddingExtend,
	Style: core.Style{FlexGrow: 1},
}
```

- デスクトップではローカルのプログラムを動かします。`Command` で選びます。
- スマートフォンとブラウザは `Options.Conn`（WebSocket アダプタなどの `io.ReadWriteCloser`）でリモートのプログラムにつなぎます。
- ブラウザ版は libghostty-vt を WebAssembly として内蔵し、何もインストールしません。

## 見た目

- `Font`、`Theme`、`DarkTheme` でフォントと色を設定します。
- `MinimumContrast: 4.5` でどの背景でも文字を読みやすく保ちます。
- `Padding` と `PaddingColor` でグリッドの周りの余白を設定します。
- `Options.Cursor` と `CursorBlink` でカーソルを設定します。

## 検索

`Search(text)` は一致を強調し、`SearchNext` と `SearchPrevious` で移動し、`EndSearch` で消します。

## キーとズーム

`Keybinds` でショートカットを変えます。既定では `mod+=` と `mod+-` で拡大縮小、`mod+0` で元に戻します。

```go
ref := &terminal.Ref{}
view := terminal.View{
	Terminal: session, Ref: ref,
	Keybinds: []terminal.Keybind{
		{Key: "ctrl+shift+k", Action: terminal.ClearScreen},
		{Key: "mod+=", Action: terminal.IncreaseFontSize, Amount: 2},
	},
}
```

`Ref.SetFontSize` と `Ref.Perform` でアプリ自身のコントロールから操作できます。

## マウスとメニュー

- マウスを求めるプログラムはクリックとドラッグを受け取り、プログラムが Shift を要求しない限り、Shift を押せば選択できます。この動作は `MouseShiftCapture` で変えられます。`MouseReporting` が false を返すとマウスは選択に使われます。
- `ReadOnly: true` はプログラムの出力を表示しつつ、キー、貼り付け、マウス、フォーカスを送りません。選択、コピー、検索、スクロールはそのまま使えます。
- 右クリックでコピー、ペースト、すべて選択、消去を開きます。`RightClickAction` で変えられます。
- プログラムは Kitty プロトコルで画像を表示でき、`Options.ImageLimit` でメモリを制限します。

## リンクとクリップボード

- Command クリック（Windows と Linux では Control クリック）で URL とローカルのファイルパスを開きます。
- `AllowClipboardRead` と `AllowClipboardWrite` で許可しない限り、プログラムはクリップボードを読み書きできません。
