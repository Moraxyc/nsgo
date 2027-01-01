---
title: 系统权限
description: 检查和请求系统权限，并打开权限设置。
group: 平台功能
order: 76
---

## 检查与请求

`cx.PermissionStatus` 不询问就检查权限；`cx.RequestPermission` 第一次会显示系统的提示。请在用户做需要它的事时请求：

```go
cx.RequestPermission(core.PermissionCamera, func(s core.PermissionStatus) {
	if s.Allowed() {
		startScanner()
	}
})
```

`core.Permissions()` 列出全部权限：麦克风、摄像头、通讯录、日历、提醒事项、照片、蓝牙、媒体库、本地网络、跟踪、位置、运动和通知，以及 macOS 的辅助功能、屏幕录制、输入监控、完全磁盘访问和自动化。面容 ID 和触控 ID 属于[生物识别](accounts.md#生物识别)。

| 状态 | 含义 |
| --- | --- |
| `PermissionNotAsked` | 请求时会显示提示 |
| `PermissionGranted` | 已允许 |
| `PermissionLimited` | 部分允许，比如选中的照片 |
| `PermissionDenied` | 已拒绝；只能在设置中修改 |
| `PermissionUnknown` | 系统不告知 |
| `PermissionNotGated` | 没有限制，比如 Linux |
| `PermissionUnavailable` | 平台没有这项能力 |

`Allowed()` 在已允许、部分允许和没有限制时为 true。

## 使用说明

Apple 平台要求在 `apple.info` 中写明每项权限的用途，Android 要求在 `android.permissions` 中声明。缺少时请求会返回不可用：

```yaml
apple:
  info:
    NSMicrophoneUsageDescription: Records your voice notes.
    NSCameraUsageDescription: Scans the codes you point it at.
    NSContactsUsageDescription: Finds friends who already use the app.
    NSCalendarsFullAccessUsageDescription: Adds your bookings to your calendar.  # macOS 14 and iOS 17; NSCalendarsUsageDescription before
    NSRemindersFullAccessUsageDescription: Turns tasks into reminders.            # NSRemindersUsageDescription before
    NSPhotoLibraryUsageDescription: Imports photos from your library.
    NSBluetoothAlwaysUsageDescription: Finds your headphones.
    NSAppleMusicUsageDescription: Plays your library.                            # iOS
    NSLocalNetworkUsageDescription: Finds your computer to sync with.            # iOS, macOS 15
    NSUserTrackingUsageDescription: Measures ad campaigns across apps.           # iOS 14+, tvOS 14+, macOS 11+
    NSAppleEventsUsageDescription: Reveals files in Finder.                      # macOS Automation
android:
  permissions:
    - RECORD_AUDIO
    - CAMERA
    - READ_CALENDAR
    - WRITE_CALENDAR
    - BLUETOOTH_CONNECT      # Android 12+; BLUETOOTH on Android 9–11
    - READ_MEDIA_AUDIO       # Android 13+; READ_EXTERNAL_STORAGE on Android 9–12
windows:
  device_capabilities: [microphone, webcam]  # what a store build's MSIX declares
```

与键同名的文案（比如 `NSCameraUsageDescription`）会翻译用途说明（[本地化](localization.md)）。

在 `nsgo dev` 下，macOS 会以终端的身份请求权限；要测试应用自己的权限，请构建应用。

## 本地网络

在 iOS 和 macOS 15 及以上，本地网络连接在用户允许前会失败，而且系统不会告诉应用是否询问过。请在第一次连接前请求 `core.PermissionLocalNetwork`：

```go
cx.RequestPermission(core.PermissionLocalNetwork, func(s core.PermissionStatus) {
	if s.Allowed() {
		pair()
	} else if s == core.PermissionDenied {
		showLocalNetworkOff()
	}
})
```

它需要 `NSLocalNetworkUsageDescription`。

## 应用跟踪透明度

在 iOS 14+、tvOS 14+ 和 macOS 11+ 上，`core.PermissionTracking` 封装了 `ATTrackingManager`：

```go
cx.RequestPermission(core.PermissionTracking, func(s core.PermissionStatus) {
	if s.Allowed() {
		enableAttribution()
	}
})
```

它需要在 `apple.info` 中声明 `NSUserTrackingUsageDescription`（可通过应用文案目录翻译）。在 iOS 和 tvOS 上，应用尚未激活时发出的请求会等到应用变为活跃状态后再显示系统提示，并发请求共享同一次提示。其他平台返回 `PermissionUnavailable`。

## 打开设置

`cx.OpenPermissionSettings` 打开某项权限的设置页，让拒绝过的用户可以改变主意。

## 引导用户

在 macOS 上，`desktop.GuidePermission` 打开系统设置，并在旁边显示一个小面板，里面放着应用，供用户拖进列表；从 macOS 27.3 起，面板改为说明如何点按列表的 + 添加应用。授权完成或用户关闭时结束：

```go
stop := desktop.GuidePermission(cx, core.PermissionAccessibility, desktop.GuideOptions{}, func(s core.PermissionStatus) {
	trusted.Set(s == core.PermissionGranted)
})
```

## 各平台

每个平台报告自己能报告的。Windows 报告麦克风、摄像头和通知；Linux 大多报告为没有限制；Web 报告麦克风、摄像头、通知和位置；Android 报告 `android.permissions` 中声明的权限。

## 测试

测试用模型应答：设置 `app.PermissionAnswers`，或用 `app.GrantPermission` 授权：

```go
app.PermissionAnswers[core.PermissionMicrophone] = core.PermissionDenied
app.Press("id:record")
app.Find("text:The microphone is off")
```

在真实目标上，测试自己设置答案之前由平台应答。
