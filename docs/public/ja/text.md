---
title: テキスト
description: スパン、フォント、選択、ドキュメントでテキストを表示する。
group: コアコンセプト
order: 23
---

## テキスト

`core.Text` は 1 つの段落で、プラットフォームのテキストエンジンが組版します。ボックスの中で折り返します。

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` は固定、`ContentFunc` はシグナルに従います。
- `MaxLines` は行数を制限し、`EllipsizeMode` は「…」の位置を決めます。
- `AdjustsFontSizeToFit` は収まるまで文字を縮めます（下限は `MinimumFontScale`）。
- テキストは CSS と同じく、周りのビューから `FontSize`、`Color`、`LineHeight` などを継承します。

## スパンとリンク

`Spans` はそれぞれスタイルを持つ連なりからテキストを作ります。`OnPress` のあるスパンはリンクです。

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` はシグナルに合わせてスパンを作り直し、変わった部分だけを更新します。
- スパンの `Background` と `CornerRadius` は文字の背後に箱を描きます。
- `Attachment` はアイコンなどのビューを行の中に置きます。

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## フォント

`FontFamily` はファミリー名か CSS 風のリストを取り、後のファミリーが前のものにない文字を補います。`core.FontMonospace` はシステムの等幅フォントです。`FontAxes` と `FontFeatures` は可変軸と OpenType 機能を設定します。

フォントは `resources/` に置いて起動時に登録するか、あとからバイト列を登録します。

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType、OpenType、コレクション、WOFF 1.0、WOFF2
```

返された名前は `Style.FontFamily` にそのまま指定できます。名前はファイル名ではなくフォントの内容から読み取ります。WOFF2 は単一のフォントのみ対応し、コレクションは対象外です。圧縮ストリーム、展開後のテーブル、復元後のフォントの上限はそれぞれ 64 MiB です。不正なストリームではエラーを返し、登録済みのフォントは置き換えません。Web ではブラウザーがフォントを読み込むとテキストが更新されます。

`Language` はテキストの言語を設定し、日本語の漢字のような地域ごとの字形を選びます。

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

テキストはユーザーの文字サイズに従います（`NoFontScaling` を除く）。`MaxFontSizeMultiplier` で上限を設けます。

`FontSmoothing: core.FontSmoothingAntialiased` または `antialiased` クラスは、CSS の `-webkit-font-smoothing: antialiased` と同じく、macOS（入力欄を含む）と Web でグレースケールのアンチエイリアスによる細めのグリフを描きます。テキストと入力欄はこれを継承し、`FontSmoothingAuto`（`subpixel-antialiased`）でプラットフォームの描画に戻ります。

## 選択

`SelectableOn` でテキストを選択・コピーできるようにします。`Selectable` を付けた `View` は、Web ページのように中のテキストをまとめて選択します。`OnTextSelection` は選択範囲をテキスト、Markdown、HTML で報告します。

`cx.MeasureText` はフォントでの文字列の大きさを測ります。

## ドキュメント

`base/textview` は Markdown や HTML を表示します。見出し、リスト、表、コード、画像、数式、リンクに対応します。

```go
textview.TextView{
	Markdown: "## NSGo\n\nNative views from **Go**.",
	Styles:   ui.TextViewStyles(cx),
	OnLinkPress: func(e textview.LinkPressEvent) {
		if strings.HasPrefix(e.URL, "#") {
			return
		}
		cx.OpenURL(e.URL, nil)
	},
}
```

- **数式と図**：[NSGo Rich](https://github.com/nsgo-dev/nsgo-rich)（両方使う場合は `rich.Plugins()`、リンクサイズを分離したい場合は `nsgo-rich/formula` や `nsgo-rich/diagram` を個別に）を `Plugins` に加えると、TeX と Mermaid を描きます。どの `textview.Plugin` もコード言語を描けます。
- **ストリーミング**：`Options.Streaming` は、チャットの返答のように少しずつ届くドキュメントを、書きかけの Markdown をちらつかせずに表示します。`FadeIn` は新しい文字をフェードインさせます。
- **検索**：`textview.Search` は複数のビューにまたがって文字を検索し強調します。

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## リッチテキスト編集

`ui/richeditor.View` はテーマの見た目でリッチテキストを編集し、`base/richeditor` はスタイルなしの形です。スマートフォンでは長押しで選択し、システムの編集メニューがコピー、カット、ペーストを提供します。

独自のテキストコントロールでは、`Ref.OpenEditMenu` でフォーカスされた `core.Input` の上にシステムの編集メニューを開けます。
