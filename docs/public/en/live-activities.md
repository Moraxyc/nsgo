---
title: Live Activities
description: Follow something as it happens on the Lock Screen, in the Dynamic Island and as Android's Live Updates.
group: Platform features
order: 75
---

A Live Activity follows something as it happens, such as a delivery or a timer: on the iPhone's Lock Screen and Dynamic Island (iOS 16.1+), and as a Live Update on Android 16, or an ongoing notification on older Androids.

## Turn them on

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Start, update and end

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

- `Update` changes what it shows; `Alert` also alerts the user.
- `End` ends it; `Dismissal` says when it leaves the Lock Screen, within four hours.
- `widget.Activities` lists running ones; `widget.ActivitiesEnabled` says whether the user allows them.
- Content is at most 4 KB, and the system ends an activity after eight hours.
- On Android, ask for notification permission first.

## What it shows

Both platforms show the title, body, status or timer, progress, up to three actions and a tint. Android shows the app's icon instead of `Symbol`, and no icons on actions. On iOS, views of `widget`'s can replace parts of the Lock Screen and the Dynamic Island:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

On iOS 17 and later, use [widget effects and transitions](widgets.md#views) when the activity changes, such as `widget.Text{Content: steps, Transition: widget.NumericText}` for a step count. From iOS 16.1, `widget.Gauge{Start: departure, End: arrival}` fills as time passes without calls to `Update`. On Android, set the activity's `Progress` and `ShowProgress` for the notification.

`URL` opens the app on a tap.

## Presses

`widget.OnAction` handles action presses without opening the app. Register it in `main`, before `nsgo.Run`, as the system may start the app in the background:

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

`widget.Button{Action: "pause"}` inside the activity's views does the same on iOS 17 and later.

## Push updates

To update from your server, start with `widget.ActivityOptions{Push: true}`, send the token from `widget.OnPushToken` to the server, and push APNs `liveactivity` updates whose `content-state` comes from:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

Pushes need the push notifications entitlement. See `examples/widgets` for a working app.
