---
title: 系統權限
description: 檢查和請求系統權限，並開啟權限設定。
group: 平台功能
order: 76
---

## 檢查與請求

`cx.PermissionStatus` 不詢問就檢查權限；`cx.RequestPermission` 第一次會顯示系統的提示。請在使用者做需要它的事時請求：

```go
cx.RequestPermission(core.PermissionCamera, func(s core.PermissionStatus) {
	if s.Allowed() {
		startScanner()
	}
})
```

`core.Permissions()` 列出全部權限：麥克風、相機、通訊錄、日曆、提醒事項、照片、藍芽、媒體程式庫、本地網路、位置、動作和通知，以及 macOS 的輔助功能、螢幕錄製、輸入監控、完全磁碟訪問和自動化。面容 ID 和觸控 ID 屬於[生物識別](accounts.md#生物識別)。

| 狀態 | 含義 |
| --- | --- |
| `PermissionNotAsked` | 請求時會顯示提示 |
| `PermissionGranted` | 已允許 |
| `PermissionLimited` | 部分允許，比如選中的照片 |
| `PermissionDenied` | 已拒絕；只能在設定中修改 |
| `PermissionUnknown` | 系統不告知 |
| `PermissionNotGated` | 沒有限制，比如 Linux |
| `PermissionUnavailable` | 平台沒有這項能力 |

`Allowed()` 在已允許、部分允許和沒有限制時為 true。

## 使用說明

Apple 平台要求在 `apple.info` 中寫明每項權限的用途，Android 要求在 `android.permissions` 中宣告。缺少時請求會返回不可用：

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

與鍵同名的文字（比如 `NSCameraUsageDescription`）會翻譯用途說明（[在地化](localization.md)）。

在 `nsgo dev` 下，macOS 會以終端機的身份請求權限；要測試應用程式自己的權限，請建置應用程式。

## 本地網路

在 iOS 和 macOS 15 及以上，本地網路連線在使用者允許前會失敗，而且系統不會告訴應用程式是否詢問過。請在第一次連線前請求 `core.PermissionLocalNetwork`：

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

## 開啟設定

`cx.OpenPermissionSettings` 開啟某項權限的設定頁，讓拒絕過的使用者可以改變主意。

## 引導使用者

在 macOS 上，`desktop.GuidePermission` 開啟系統設定，並在旁邊顯示一個小面板，裡面放著應用程式，供使用者拖進清單；從 macOS 27.3 起，面板改為說明如何按清單的 + 加入應用程式。授權完成或使用者關閉時結束：

```go
stop := desktop.GuidePermission(cx, core.PermissionAccessibility, desktop.GuideOptions{}, func(s core.PermissionStatus) {
	trusted.Set(s == core.PermissionGranted)
})
```

## 各平台

每個平台報告自己能報告的。Windows 報告麥克風、相機和通知；Linux 大多報告為沒有限制；Web 報告麥克風、相機、通知和位置；Android 報告 `android.permissions` 中宣告的權限。

## 測試

測試用模型應答：設定 `app.PermissionAnswers`，或用 `app.GrantPermission` 授權：

```go
app.PermissionAnswers[core.PermissionMicrophone] = core.PermissionDenied
app.Press("id:record")
app.Find("text:The microphone is off")
```

在真實目標上，測試自己設定答案之前由平台應答。
