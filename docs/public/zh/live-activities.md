---
title: 实时活动
description: 在锁定屏幕、灵动岛和 Android 的实时动态中跟踪正在发生的事。
group: 平台功能
order: 75
---

实时活动跟踪正在发生的事，比如外卖或计时器：显示在 iPhone 的锁定屏幕和灵动岛上（iOS 16.1+），在 Android 16 上作为实时动态，旧版 Android 上作为常驻通知。

## 开启

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS：在用户允许时，可超出系统的更新额度
  # push: false              # iOS：活动只由应用自己更新、不由服务器推送时设置，这样 nsgo sign 不申请推送能力
```

## 开始、更新与结束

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

- `Update` 修改显示的内容；`Alert` 同时提醒用户。
- `End` 结束它；`Dismissal` 决定它何时离开锁定屏幕，最长四小时。
- `widget.Activities` 列出运行中的活动；`widget.ActivitiesEnabled` 说明用户是否允许。
- 内容最多 4 KB，系统会在八小时后结束活动。
- 在 Android 上，请先请求通知权限。

## 显示什么

两个平台都显示标题、正文、状态或计时器、进度、最多三个操作和强调色。Android 显示应用图标而不是 `Symbol`，操作上也没有图标。在 iOS 上，`widget` 的视图可以替换锁定屏幕和灵动岛的各个部分：

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

在 iOS 17 及以上，活动变化时可使用[小组件效果与过渡](widgets.md#视图)，例如用 `widget.Text{Content: steps, Transition: widget.NumericText}` 显示步数。在 iOS 16.1 及以上，`widget.Gauge{Start: departure, End: arrival}` 会随时间推移自动填充，无需调用 `Update`。在 Android 上，请通过活动的 `Progress` 和 `ShowProgress` 显示通知进度。

`URL` 在点按时打开应用。

## 点按

`widget.OnAction` 处理操作的点按，不打开应用。请在 `main` 中、`nsgo.Run` 之前注册，因为系统可能在后台启动应用：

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

活动视图中的 `widget.Button{Action: "pause"}` 在 iOS 17 及以上效果相同。

## 推送更新

要从服务器更新，用 `widget.ActivityOptions{Push: true}` 开始，把 `widget.OnPushToken` 给出的令牌发给服务器，再推送 APNs `liveactivity` 更新，其中的 `content-state` 来自：

```go
state, err := widget.ActivityState(content)  // 推送的 content-state
```

推送需要推送通知权限。可运行的应用见 `examples/widgets`。
