---
title: 라이브 액티비티
description: 잠금 화면, Dynamic Island, Android의 라이브 업데이트에서 진행 중인 일을 따라갑니다.
group: 플랫폼 기능
order: 75
---

라이브 액티비티는 배달이나 타이머 같은 진행 중인 일을 따라갑니다. iPhone의 잠금 화면과 Dynamic Island(iOS 16.1 이상), Android 16에서는 라이브 업데이트, 그 이전 Android에서는 지속 알림으로 보입니다.

## 켜기

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## 시작, 업데이트, 종료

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

- `Update`는 보이는 것을 바꾸고, `Alert`는 사용자에게도 알립니다.
- `End`로 끝내고, `Dismissal`로 잠금 화면에서 사라질 시점을 정합니다(최대 4시간).
- `widget.Activities`는 실행 중인 것을 나열하고, `widget.ActivitiesEnabled`는 사용자가 허용했는지 알려 줍니다.
- 내용은 최대 4 KB이며, 시스템은 8시간 뒤 액티비티를 끝냅니다.
- Android에서는 먼저 알림 권한을 요청하세요.

## 보이는 것

두 플랫폼 모두 제목, 본문, 상태나 타이머, 진행률, 최대 세 개의 동작, 색조를 보여 줍니다. Android는 `Symbol` 대신 앱 아이콘을 보여 주며, 동작에는 아이콘을 표시하지 않습니다. iOS에서는 `widget`의 뷰로 잠금 화면과 Dynamic Island의 각 부분을 바꿀 수 있습니다.

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL`은 탭하면 앱을 엽니다.

## 탭

`widget.OnAction`은 앱을 열지 않고 동작 탭을 처리합니다. 시스템이 백그라운드에서 앱을 시작할 수 있으니 `main` 안, `nsgo.Run` 전에 등록하세요.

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

액티비티 뷰 안의 `widget.Button{Action: "pause"}`는 iOS 17 이상에서 같은 일을 합니다.

## 푸시 업데이트

서버에서 업데이트하려면 `widget.ActivityOptions{Push: true}`로 시작하고, `widget.OnPushToken`의 토큰을 서버로 보내고, APNs `liveactivity` 업데이트를 푸시합니다. `content-state`는 다음에서 얻습니다.

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

푸시에는 푸시 알림 권한이 필요합니다. 동작하는 예제는 `examples/widgets`에 있습니다.
