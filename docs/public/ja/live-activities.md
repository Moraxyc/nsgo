---
title: ライブアクティビティ
description: ロック画面、Dynamic Island、Android のライブアップデートで、進行中のことを追う。
group: プラットフォーム機能
order: 75
---

ライブアクティビティは配達やタイマーのような進行中のことを追います。iPhone のロック画面と Dynamic Island（iOS 16.1 以降）、Android 16 ではライブアップデート、それより古い Android では常駐の通知として表示されます。

## 有効にする

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: ユーザーが許可した範囲で、システムの更新予算より多くの更新を行う
  # push: false              # iOS: アクティビティをアプリだけが更新し、サーバーからプッシュしない場合。nsgo sign がプッシュ通知の機能を求めなくなる
```

## 開始、更新、終了

```go
a, err := widget.StartActivity("delivery", widget.ActivityContent{
	Title: "Your order", Body: "On its way", Symbol: "box.truck.fill",
	Timer: arrival, ShowProgress: true, Progress: 0.4,
	Actions: []widget.ActivityAction{{ID: "pause", Title: "Pause", Symbol: "pause.fill"}},
})
if err != nil {
	return
}
a.Update(widget.ActivityContent{Title: "Your order", Body: "Arrived", Status: "Now"})
a.End(nil, widget.DismissAt(time.Now().Add(2*time.Hour)))
```

- `Update` は表示を変え、`Alert` はさらにユーザーに知らせます。
- `End` で終え、`Dismissal` でロック画面から消える時期を決めます（最長 4 時間）。
- `widget.Activities` は実行中のものを一覧し、`widget.ActivitiesEnabled` はユーザーが許可しているかを返します。
- 内容は最大 4 KB で、システムは 8 時間でアクティビティを終えます。
- Android では先に通知の権限を求めてください。

## 表示されるもの

どちらのプラットフォームも、タイトル、本文、状態かタイマー、進捗、最大 3 つのアクション、色合いを表示します。Android は `Symbol` の代わりにアプリのアイコンを表示し、アクションにはアイコンを付けません。iOS では `widget` のビューでロック画面と Dynamic Island の各部分を置き換えられます。

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` はタップでアプリを開きます。

## タップ

`widget.OnAction` はアプリを開かずにアクションのタップを処理します。システムがバックグラウンドでアプリを起動することがあるので、`main` の中、`nsgo.Run` の前に登録してください。

```go
func main() {
	widget.OnAction(func(p widget.ActivityPress) {
		if p.Action == "pause" {
			p.Activity.Update(paused)
		}
	})
	nsgo.Run(Root)
}
```

アクティビティのビューの `widget.Button{Action: "pause"}` は iOS 17 以降で同じことをします。

## プッシュによる更新

サーバーから更新するには、`widget.ActivityOptions{Push: true}` で開始し、`widget.OnPushToken` のトークンをサーバーに送り、APNs の `liveactivity` 更新をプッシュします。`content-state` は次から得ます。

```go
state, err := widget.ActivityState(content)  // プッシュの content-state
```

プッシュには通知のエンタイトルメントが必要です。動く例は `examples/widgets` にあります。
