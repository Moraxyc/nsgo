---
title: フォーム
description: テキストフィールド、フォーカス、キーボード、選択肢、検証。
group: コアコンセプト
order: 28
---

## テキストフィールド

`ui.Input` はプラットフォームのテキストフィールドです。`Value` と `OnChange` を使うと、テキストはアプリが持ちます。

```go
name, email := core.NewSignal(cx, ""), &core.Ref{}

ui.Input{
	Value:         name.Get,
	OnChange:      name.Set,
	Placeholder:   "Your name",
	ReturnKeyType: core.ReturnKeyNext,
	OnSubmit:      func(string) { email.Focus() },
}
```

- `Masked` は文字を隠し、`Multiline` は折り返して伸びます。
- `Readonly` は選択できるが編集できず、`Disabled` は無効にします。
- `KeyboardType` はスマートフォンのキーボードを選びます（`core.KeyboardEmail` など）。
- `AutoComplete` は自動入力の内容をシステムに伝えます。
- `MaxLength` は長さを制限します。
- `OnKeyPress` と `OnPaste` はキーとペーストを受け取ります。
- `Suggest` と `ui.SuggestList` で `@` などのあとに候補を出します。

## フォーカスとキーボード

`Ref.Focus()` はフィールドにフォーカスし、`cx.DismissKeyboard()` はスマートフォンのキーボードを閉じます。`OnFocus` と `OnBlur` でフォーカスを追跡します。

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

`core.EnvKeyboard` で内容をスマートフォンのキーボードの上に保ち、キーボードのアニメーションに合わせて動かします。

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

スクロールビューはドラッグでキーボードを閉じられます。

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## 選択肢

- `ui.Switch`：すぐに反映される設定。
- `ui.Checkbox`：オン、オフ、または中間。
- `ui.RadioGroup` と `ui.Radio`：いくつかから 1 つ。
- `ui.Select`：多くから 1 つ、ドロップダウンかシートで。
- `ui.NumberInput`：`Min`、`Max`、`Step`、`Precision` つきの数値。
- `ui.DatePicker`（`DefaultMonth` は空のときに開く月）、`ui.TimeField`、`ui.ColorPicker`、`ui.TagInput`、`ui.OtpInput`（`Validation: base.OtpInputAlphanumeric` で数字に加えて英字も受け付けます）。

```go
notifications := core.NewSignal(cx, true)
ui.Switch{Checked: notifications.Get, OnChange: notifications.Set, Label: "Notifications"}

size := core.NewSignal(cx, "m")
ui.Select[string]{
	Options:  []ui.Option[string]{{Value: "s", Label: "Small"}, {Value: "m", Label: "Medium"}, {Value: "l", Label: "Large"}},
	Value:    size.Get,
	OnChange: size.Set,
	Label:    "Size",
}
```

```go
gravity := core.NewSignal(cx, 9.81)
ui.NumberInput{Value: gravity.Get, OnChange: gravity.Set, Min: 0, Max: 100, Step: 0.1, Precision: 0.01, Label: "Gravity"}
```

## グループ化された行

`ui.FormSection` は行をカードに載せ、上にタイトル、下にフッター、行の間に区切り線を付けます。`ui.FormRow` は 1 行で、タイトル、詳細、アイコン、コントロールを持ちます。

- `CardStyle` でカードを変え、`DividerInset` で区切り線を調整します。
- `LeadingWidth`、`TileSize`、`MinHeight` で行のサイズを決めます。
- `TileColor` と `IconColor` はアイコンとそのタイルの色を決め、`SymbolFunc` と `IconColorFunc` はアイコンを状態に追従させます。`TitleMaxLines` と `DetailMaxLines` は行数を制限し、`ValueStyle` は値のスタイルを決めます。`Accessory: ui.FormRowAccessoryExternal` はアプリの外へ出る行の末尾に矢印を付けます。
- `IconVariant: ui.FormRowIconPlain` は、状態を示すアイコンのように、タイルなしでアイコンをその色で表示します。
- `Menu` は行のコンテキストメニューです。`SwipeLeading` と `SwipeTrailing` はスワイプで現れるアクションで、スクリーンリーダーからも使えます。端までスワイプすると、最初のアクションが `ui.SwipeActionDanger` の場合はそれを実行します。
- 単一選択では、セクションを `base.RadioGroup` で包み、行に `Role: core.RoleRadio` と、`Checked` の行にチェックマークを付ける `Accessory: ui.FormRowAccessoryCheck` を付けます。`ui.FormList` の中ではグループを省きます。

## 行のページ

`ui.FormList` はセクションが並ぶスクロール可能なページで、設定、フォーム、日ごとにまとめた数千の行などに使います。`ui.Adapt{System: ui.SystemAuto}` を設定すると、iOS ではシステム自身のテーブルである `UITableView` になり、セル、スワイプ、メニュー、大きな文字もシステムのものになります。ほかでは `ui` の見た目になり、長い `core.Each` の行はスクロールで見えてくるときに作ります。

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
						Menu:          []core.Node{ui.MenuItem{Text: "Copy link", Symbol: "link", OnSelect: func() { copyLink(build()) }}},
						SwipeTrailing: []ui.SwipeAction{{Label: "Delete", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: func() { remove(build().ID) }}},
					}
				}),
			}}
		}),
	},
}
```

- 子は `ui.FormSection`、`ui.FormRow`、その他の任意のビュー、そしてそれらを追加・削除する `core.Each` や `core.Show` などの領域です。`ui.FormField` やログの抜粋のように `ui.FormRow` でないビューは、iOS ではセルの中に、カードと同じ幅、ビュー自身の高さで表示します。独自の行は、左右のパディングに `ui.FormRowMargin(cx)` を使うと、テキストの始まりと終わりがほかの行とそろいます。
- 大きなタイトルにするには、`Ref` を `ui.NavHeader` の `Scroll` に渡します。`Ref.RevealKey(id, core.RevealOptions{})` は `core.Each` の行までキーを指定してスクロールします。
- `OnLoadMore` は末尾に近づくと実行されます。`LoadingMore` が true を返す間は実行されず、末尾にスピナーを表示します。
- 末尾がセーフエリア、`ui.TabShell` のフローティングバー、キーボードに隠れないようにするので、そのためのパディングは足さないでください。
- `Leading`、`Below`、`Style` など、システムのセルにないものを使う行は、セルの中で `ui` の見た目のままです。

## 検証

ルールはアプリが決めます。エラーをシグナルに置き、`OnSubmit` か `OnBlur` で設定し、`core.Show` で表示します。

```go
address := core.NewSignal(cx, "")
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{
		Value:    address.Get,
		OnChange: func(v string) { address.Set(v); err.Set("") },
		Label:    "Email",
		OnSubmit: func(string) {
			if !strings.Contains(address.Get(), "@") {
				err.Set("Enter an email address.")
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

外側のビューの `Ref` で `AnimateLayout` を呼ぶと、メッセージをアニメーション付きで表示します。
