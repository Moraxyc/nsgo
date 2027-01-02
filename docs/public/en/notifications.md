---
title: Notifications
description: Show, schedule and close notifications, add buttons and replies, and badge the app's icon.
group: Platform features
order: 71
---

## Permission

Ask when the user does something that needs notifications; phones ask only once:

```go
cx.RequestNotificationPermission(func(p core.NotificationPermission) {
	if p == core.NotificationsGranted {
		cx.ShowNotification(core.Notification{ID: "chat:42", Title: "Ada", Body: "Lunch?"}, nil)
	}
})
```

`cx.NotificationPermission` reads the answer without asking. Android 13 and later need `android.permission.POST_NOTIFICATIONS` in `android.permissions`.

## Showing one

`cx.ShowNotification` shows a notification, replacing one with the same `ID`. `cx.CloseNotification` removes it.

```go
err := cx.ShowNotification(core.Notification{ID: "sync", Title: "Synced", Body: "12 notes"}, func(shown bool) {})
cx.CloseNotification("sync")
```

- `Icon` shows who it is from, such as a sender's avatar, in the place of the app's icon where `cx.Env().CanNotificationIcon()` is true, and `Image` a picture it shares, such as a photo, shown large where `cx.Env().CanNotificationImage()` is true; Linux has no place for `Image`, and macOS, iOS and watchOS attach `Image`, else `Icon`. Both take any `core.ImageSource`: bundled `asset:`, local file, URL, encoded bytes or `Pixels`:

```go
cx.ShowNotification(core.Notification{ID: "chat:42", Title: "Ada", Body: "Lunch?",
	Icon: core.Src("asset:/avatars/ada.png"), Image: core.Src(photoPath)}, nil)
```

- `Silent` skips the sound.
- `Conversation` shows a chat's messages and groups its notifications on Android. Other platforms show `Title` and `Body`.
- `Channel` picks a named Android notification channel, `High` for one that pops up. Other platforms ignore it.
- `Sound` plays a sound file from `resources/`, or a sound the platform names, where supported:

```go
cx.ShowNotification(core.Notification{ID: "approval:42", Title: "Approval needed",
	Sound: core.NotificationSound{File: "sounds/approval.caf", Name: "Notification.Reminder"}}, nil)
```

`cx.CloseNotifications` clears them all, such as when the app comes to the front:

```go
cx.Effect(func() {
	if cx.Env().Lifecycle() == core.LifecycleActive {
		cx.CloseNotifications()
		cx.SetBadge(0)
	}
})
```

## Scheduling one

A notification whose `At` is in the future is scheduled; `Repeat` repeats it daily or weekly:

```go
cx.ShowNotification(core.Notification{ID: "review", Title: "Cards to review", At: due}, nil)
cx.ShowNotification(core.Notification{ID: "habit", Title: "Practice",
	At: time.Date(2026, 1, 1, 9, 0, 0, 0, time.Local), Repeat: core.NotificationDaily}, nil)
```

Apple platforms, Android and Windows show it even if the app is not running; Linux and the web only while it runs. An exact alarm on Android needs `SCHEDULE_EXACT_ALARM`.

A notification whose content is not known in advance, such as news from a server, comes from [background refresh](background.md).

## Presses

`cx.OnNotificationPress` hears which notification the user pressed. Put what it opens in the `ID`, as a press may start the app:

```go
cx.OnNotificationPress(func(id string) { openChat(strings.TrimPrefix(id, "chat:")) })
```

## Actions and replies

`Actions` adds buttons and reply fields; `cx.OnNotificationAction` hears the choice, without opening the app:

```go
cx.OnNotificationAction(func(r core.NotificationResponse) {
	switch r.ActionID {
	case "allow", "deny":
		answerTool(r.NotificationID, r.ActionID == "allow")
	case "reply":
		sendMessage(r.NotificationID, r.Text)
	}
})
cx.ShowNotification(core.Notification{ID: "tool:42", Title: "Run `make test`?", Actions: []core.NotificationAction{
	{ID: "allow", Title: "Allow once"},
	{ID: "deny", Title: "Deny", Destructive: true},
	{ID: "reply", Title: "Reply", Reply: true, ReplyPlaceholder: "Tell the agent"},
}}, nil)
```

Buttons work on Apple platforms, Android, Windows, some Linux desktops and Chromium browsers, which show no reply field; offer the same choices inside the app too. Tests press with `app.PressNotification` and `app.ChooseNotificationAction`.

## Badge

`cx.SetBadge` puts a count on the app's icon, on macOS, iOS, Windows, some Linux launchers and installed web apps; 0 clears it.

```go
cx.SetBadge(len(unread.Get()))
```

## Task progress

`cx.SetTaskProgress` shows a long task's progress on the Dock or taskbar icon:

```go
cx.SetTaskProgress(core.TaskProgress{State: core.TaskProgressIndeterminate}) // no fraction yet
cx.SetTaskProgress(core.TaskProgress{State: core.TaskProgressNormal, Value: .43})
cx.SetTaskProgress(core.TaskProgress{}) // done
```
