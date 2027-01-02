---
title: リストとスクロール
description: ネイティブのスクロールビューと、画面上の行だけを作るリスト。
group: コアコンセプト
order: 26
---

## スクロールビュー

`core.Scroll` はプラットフォームのスクロールビューで、慣性、バウンス、スクロールバーはネイティブです。子は縦に並び、`Horizontal` で横に並びます。

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

パディングはスクロールビューの外ではなく内容に付け、スクロールバーを端に保ちます。

- `Behavior` はページング、スナップ、バウンス、キーボードを閉じるタイミングを設定します。
- `OnRefresh` と `Refreshing` で引っ張って更新します。
- `OnLoadMore` は末尾に近づくと実行され、次のページの読み込みに使います。`LoadingMore` が true を返す間は実行されません。
- `MinZoomScale` と `MaxZoomScale` でピンチズームを許可します。
- `OnScroll` はオフセットを報告し、`Ref` の `ScrollTo`、`ScrollToEnd`、`ScrollBy` でコードからスクロールし、`RevealKey` で `core.Each` の行までスクロールします。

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

## リスト

`core.List` は任意の数の行を表示し、画面に近い行だけを作ります。`Count` が行数、`Row` が 1 行を作り、`Key` が各行を項目に結び付けます。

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

行は再利用されるので、`r.Index()` は行を作るときに一度読むのではなく、`ContentFunc` などの関数の中で読みます。

- `Header`、`Footer`、`Empty`、`Separator` で行の前後と間を埋めます。
- `NumColumns` でグリッドに、`Horizontal` で横スクロールにします。
- `StickyHeaderIndices` はセクション見出しなどの行を固定します。
- `OnLoadMore` は末尾に近づくと実行され、次のページの読み込みに使います。
- `Alignment: core.ListAlignEnd` はチャットのように末尾から始まり、新しい行についていきます。
- `Ref.ScrollToIndex` で行までスクロールします。

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## グループ化したリスト

`ui.FormList` は設定や日ごとの項目などの行を、タイトル付きのセクションに分けてカードに表示します。`ui.Adapt.System` がオンなら、iOS ではシステム自身のテーブルになります。[行のページ](forms.md#行のページ)を参照してください。

## テーブル

`base/datatable` は 100 万行を、固定ヘッダー、固定列、並べ替え、選択、列のサイズ変更と移動つきで表示します。`base.Table` は少量のデータ向けの普通の表、`base/plot` はグラフを描きます。
