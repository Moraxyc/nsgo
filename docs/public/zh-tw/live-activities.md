---
title: 即時動態
description: 在鎖定螢幕、靈動島和 Android 的即時動態中跟蹤正在發生的事。
group: 平台功能
order: 75
---

即時動態跟蹤正在發生的事，比如外賣或計時器：顯示在 iPhone 的鎖定螢幕和靈動島上（iOS 16.1+），在 Android 16 上作為即時動態，舊版 Android 上作為常駐通知。

## 開啟

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS：在使用者允許時，可超出系統的更新額度
  # push: false              # iOS：活動只由應用程式自己更新、不由伺服器推播時設定，這樣 nsgo sign 不申請推播能力
```

## 開始、更新與結束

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

- `Update` 修改顯示的內容；`Alert` 同時提醒使用者。
- `End` 結束它；`Dismissal` 決定它何時離開鎖定螢幕，最長四小時。
- `widget.Activities` 列出執行中的活動；`widget.ActivitiesEnabled` 說明使用者是否允許。
- 內容最多 4 KB，系統會在八小時後結束活動。
- 在 Android 上，請先請求通知權限。

## 顯示什麼

兩個平台都顯示標題、正文、狀態或計時器、進度、最多三個操作和強調色。Android 顯示應用程式圖示而不是 `Symbol`，操作上也沒有圖示。在 iOS 上，`widget` 的檢視可以替換鎖定螢幕和靈動島的各個部分：

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` 在點按時開啟應用程式。

## 點按

`widget.OnAction` 處理操作的點按，不開啟應用程式。請在 `main` 中、`nsgo.Run` 之前註冊，因為系統可能在後臺啟動應用程式：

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

活動檢視中的 `widget.Button{Action: "pause"}` 在 iOS 17 及以上效果相同。

## 推送更新

要從伺服器更新，用 `widget.ActivityOptions{Push: true}` 開始，把 `widget.OnPushToken` 給出的令牌發給伺服器，再推送 APNs `liveactivity` 更新，其中的 `content-state` 來自：

```go
state, err := widget.ActivityState(content)  // 推送的 content-state
```

推送需要推送通知權限。可執行的應用程式見 `examples/widgets`。
