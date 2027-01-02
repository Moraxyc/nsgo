---
title: ウィジェット
description: ホーム画面、ロック画面、Mac のデスクトップ、Android のランチャーにアプリのビューを表示する。
group: プラットフォーム機能
order: 74
---

ウィジェットはアプリが動いていてもいなくても、iPhone、iPad、Mac、Android でアプリの概要を表示します。

## ウィジェットの種類

`nsgo.yaml` で種類ごとに宣言します。

```yaml
widgets:
  - kind: counter
    name: Counter                 # システムのウィジェットギャラリーに表示される名前
    description: Shows the count.
    families: [small, medium, circular]  # large、extra_large、rectangular、inline も指定可能
    # platforms: [ios, android]   # この種類を含めるプラットフォーム（ios、macos、android）。省略時はすべて
# apple: { app_group: group.dev.example.hello }  # 共有 App Group（デフォルトは group.<id>）
```

`build` は Apple のウィジェット拡張を Xcode の Swift コンパイラでコンパイルし、Android は同じ内容をアプリウィジェットとして表示します。`name` と `description` は翻訳のためにカタログのキーにできます。iOS の `-embed` ビルドでは、拡張の署名はホストの Xcode プロジェクトが行います（[埋め込み](embedding.md#ios-と-tvos)）。

Mac App Store のビルドには `apple.app_group` と、`sign.macos_profile` と `sign.widgets_profile` のプロファイルが必要です（[ストア](building/stores.md)）。

## タイムライン

`widget.Update` はある種類が表示する内容を、日時になるとシステムが切り替えるエントリーの並びとして設定します。アプリは不要です。

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- `Date` がゼロ値なら今です。
- `Entry.Families` はサイズごとに別のビューを与え、`Entry.URL` はタップでアプリを開きます。
- バックグラウンドでは、iOS が許す更新は 1 日に数十回です。
- `widget.Available` でウィジェットが使えるかがわかり、`nsgo.Run` の前でも呼べます。

## ビュー

ウィジェットのビューは SwiftUI と同じように並びます。`Text`、`Symbol`、`Image`、`Column`、`Row`、`Stack`、`Spacer`、`Divider`、`Rectangle`、`Progress`、`Gauge`、`Date` で、`Date` の `Timer` と `Relative` の形式は自分で時を刻みます。

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`、`Secondary`、`Accent` は外観に従います。

## ボタン

`widget.Button` は Android と、iOS 17、macOS 14 以降で、アプリを開かずに `widget.OnAction` を実行します。`main` の中、`nsgo.Run` の前にハンドラを登録し、戻る前に `widget.Update` を呼んでください。

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

ランチャーはウィジェットの大きさからサイズを選びます。リンクは `url_schemes` のスキームでアプリを開きます。未来のエントリーはバックグラウンドでは遅れることがあります。`Timer` はフォントの太さ、デザイン、斜体を保ちます。ただし Android に丸ゴシックのデザインはなく、Android 12 より前では太さ 200、600、800 はシステムフォントにある最も近い太さで表示されます。Apple のシンボルは Apple のプラットフォームでしか使えないので、ここで描く `SVG` を `lucide.Droplet()` のように各 `Symbol` に指定してください。`currentColor` はスタイルの色になり、固有の色はそのままです。`SVG` がないと、`plus` などいくつかの単純な名前は文字で表示され、それ以外は何も描かれず警告が記録されます。`-embed` の AAR にもウィジェットが入るので、Gradle のホストは Play Billing と一緒に使えます（[埋め込み](embedding.md#android)）。アプリが動いていないときにボタンを押すと、ビューを表示せずにバックグラウンドで起動します。ハンドラが戻るとすぐに Android がアプリを終了することがあるので、ハンドラが変えた内容は `core.AppDirs(id).Data` の下などのファイルに保存してください。ユーザーがアプリのバッテリー使用を制限していると押下が遅れて届くことがあり、強制停止の後はアプリを開くまでボタンは何もしません。
