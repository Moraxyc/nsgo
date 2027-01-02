---
title: 通知
description: 显示、定时和关闭通知，添加按钮和回复，以及给应用图标加角标。
group: 平台功能
order: 71
---

## 权限

在用户做需要通知的事时请求；手机只会询问一次：

```go
cx.RequestNotificationPermission(func(p core.NotificationPermission) {
	if p == core.NotificationsGranted {
		cx.ShowNotification(core.Notification{ID: "chat:42", Title: "Ada", Body: "一起吃午饭？"}, nil)
	}
})
```

`cx.NotificationPermission` 不询问就读取结果。Android 13 及以上需要在 `android.permissions` 中声明 `android.permission.POST_NOTIFICATIONS`。

## 显示通知

`cx.ShowNotification` 显示一条通知，相同 `ID` 的会被替换。`cx.CloseNotification` 移除它。

```go
err := cx.ShowNotification(core.Notification{ID: "sync", Title: "已同步", Body: "12 条笔记"}, func(shown bool) {})
cx.CloseNotification("sync")
```

- `Icon` 表示来自谁（例如发送者头像），在 `cx.Env().CanNotificationIcon()` 为真时显示在应用图标的位置；`Image` 是通知分享的图片（例如照片），在 `cx.Env().CanNotificationImage()` 为真时以大图显示。Linux 没有显示 `Image` 的位置；macOS、iOS 和 watchOS 附带 `Image`，没有时附带 `Icon`。两者都支持任意 `core.ImageSource`（打包的 `asset:`、本地文件、URL、编码字节或 `Pixels`）：

```go
cx.ShowNotification(core.Notification{ID: "chat:42", Title: "Ada", Body: "一起吃午饭？",
	Icon: core.Src("asset:/avatars/ada.png"), Image: core.Src(photoPath)}, nil)
```

- `Silent` 不播放声音。
- `Conversation` 在 Android 上显示聊天消息并为通知分组，其他平台显示 `Title` 和 `Body`。
- `Channel` 选择一个有名称的 Android 通知渠道，`High` 让通知弹出显示，其他平台忽略它。
- `Sound` 播放 `resources/` 中的声音文件，或平台提供的声音（在支持的平台上）：

```go
cx.ShowNotification(core.Notification{ID: "approval:42", Title: "需要批准",
	Sound: core.NotificationSound{File: "sounds/approval.caf", Name: "Notification.Reminder"}}, nil)
```

`cx.CloseNotifications` 清除全部通知，比如应用回到前台时：

```go
cx.Effect(func() {
	if cx.Env().Lifecycle() == core.LifecycleActive {
		cx.CloseNotifications()
		cx.SetBadge(0)
	}
})
```

## 定时通知

`At` 在未来的通知会定时发出；`Repeat` 让它每天或每周重复：

```go
cx.ShowNotification(core.Notification{ID: "review", Title: "有卡片要复习", At: due}, nil)
cx.ShowNotification(core.Notification{ID: "habit", Title: "练习",
	At: time.Date(2026, 1, 1, 9, 0, 0, 0, time.Local), Repeat: core.NotificationDaily}, nil)
```

Apple 平台、Android 和 Windows 即使应用没在运行也会显示；Linux 和 Web 只在应用运行时显示。Android 的精确闹钟需要 `SCHEDULE_EXACT_ALARM`。

## 点按

`cx.OnNotificationPress` 接收用户点按了哪条通知。把要打开的内容放在 `ID` 里，因为点按可能会重新启动应用：

```go
cx.OnNotificationPress(func(id string) { openChat(strings.TrimPrefix(id, "chat:")) })
```

## 按钮与回复

`Actions` 添加按钮和回复框；`cx.OnNotificationAction` 接收选择，不需要打开应用：

```go
cx.OnNotificationAction(func(r core.NotificationResponse) {
	switch r.ActionID {
	case "allow", "deny":
		answerTool(r.NotificationID, r.ActionID == "allow")
	case "reply":
		sendMessage(r.NotificationID, r.Text)
	}
})
cx.ShowNotification(core.Notification{ID: "tool:42", Title: "运行 `make test`？", Actions: []core.NotificationAction{
	{ID: "allow", Title: "允许一次"},
	{ID: "deny", Title: "拒绝", Destructive: true},
	{ID: "reply", Title: "回复", Reply: true, ReplyPlaceholder: "告诉智能体"},
}}, nil)
```

按钮支持 Apple 平台、Android、Windows、部分 Linux 桌面和 Chromium 系浏览器（没有回复框）；请在应用内也提供同样的选择。测试用 `app.PressNotification` 和 `app.ChooseNotificationAction` 操作。

## 角标

`cx.SetBadge` 在应用图标上显示数字，支持 macOS、iOS、Windows、部分 Linux 启动器和已安装的 Web 应用；0 清除。

```go
cx.SetBadge(len(unread.Get()))
```

## 任务进度

`cx.SetTaskProgress` 在程序坞或任务栏图标上显示长任务的进度：

```go
cx.SetTaskProgress(core.TaskProgress{State: core.TaskProgressIndeterminate}) // 还没有完成比例
cx.SetTaskProgress(core.TaskProgress{State: core.TaskProgressNormal, Value: .43})
cx.SetTaskProgress(core.TaskProgress{}) // 完成
```
