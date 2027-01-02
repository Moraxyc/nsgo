---
title: Permissions
description: Check and ask for the system's permissions, and open their settings.
group: Platform features
order: 76
---

## Checking and asking

`cx.PermissionStatus` checks a permission without asking; `cx.RequestPermission` shows the system's prompt the first time. Ask when the user does something that needs it:

```go
cx.RequestPermission(core.PermissionCamera, func(s core.PermissionStatus) {
	if s.Allowed() {
		startScanner()
	}
})
```

`core.Permissions()` lists them: microphone, camera, contacts, calendars, reminders, photos, Bluetooth, media library, local network, tracking, location, motion and notifications, plus macOS's Accessibility, Screen Recording (used by package `screencapture`), Input Monitoring, Full Disk Access and Automation. Face ID and Touch ID are [biometrics](accounts.md#biometrics).

| Status | Meaning |
| --- | --- |
| `PermissionNotAsked` | A request will show the prompt |
| `PermissionGranted` | Allowed |
| `PermissionLimited` | Partly allowed, such as selected photos |
| `PermissionDenied` | Refused; only the settings change it |
| `PermissionUnknown` | The system does not tell |
| `PermissionNotGated` | Nothing restricts it, as on Linux |
| `PermissionUnavailable` | The platform has no such thing |

`Allowed()` is true for granted, limited and not gated.

## Usage descriptions

Apple platforms need a reason for each permission in `apple.info`, and Android needs each in `android.permissions`. Without them, a request answers unavailable:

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

A catalog message with the same key, such as `NSCameraUsageDescription`, translates the reason ([localization](localization.md)).

Under `nsgo dev`, macOS asks on behalf of your terminal; build the app to test its own permissions.

## Bluetooth on Linux

The experimental `github.com/nsgo-dev/nsgo/ble` package uses BlueZ on Linux. Check `ble.Supported(cx)` for an adapter and read `ble.State(cx)` to track its radio state. Other targets return `ble.ErrUnsupported` for Bluetooth operations. Scanning, connecting, advertising and serving check `core.AccessBluetooth` and request `core.PermissionBluetooth`. Handle both an immediate error and later errors from the callback.

Use `ble.StartScan` for Low Energy or set `ScanOptions.Transport` to `ble.TransportClassic` for Classic Bluetooth. A second scan returns `ble.ErrBusy`. Stop the first with `Scan.Stop` or replace it with `ble.ReplaceScan`. Pass the result's opaque `DeviceID` to `ble.Connect` and set `ConnectionOptions.Transport` to the result's transport. Classic supports discovery and connection only.

For Low Energy, discover services and characteristics on the connection, then read, write or subscribe. Check `Connection.MaxWriteLength` before writing. Oversized writes return `ble.ErrPayloadTooLarge`. To act as a peripheral, register local characteristics with `ble.StartServer` and advertise with `ble.StartAdvertising`. Wait for the server's ready callback before calling `LocalCharacteristic.Notify`.

Use these handles on the engine goroutine. Disposing the owning scope closes them. Scans, connections and subscriptions have no background or restoration guarantees.

## The local network

On iOS and macOS 15+, local network connections fail until the user allows them, and the system does not say whether it asked. Ask for `core.PermissionLocalNetwork` before the first connection:

```go
cx.RequestPermission(core.PermissionLocalNetwork, func(s core.PermissionStatus) {
	if s.Allowed() {
		pair()
	} else if s == core.PermissionDenied {
		showLocalNetworkOff()
	}
})
```

It needs `NSLocalNetworkUsageDescription`.

## App Tracking Transparency

On iOS 14+, tvOS 14+ and macOS 11+, `core.PermissionTracking` wraps `ATTrackingManager`:

```go
cx.RequestPermission(core.PermissionTracking, func(s core.PermissionStatus) {
	if s.Allowed() {
		enableAttribution()
	}
})
```

It needs `NSUserTrackingUsageDescription` in `apple.info` (translatable through the app's catalogs). On iOS and tvOS, a request made before the app is active waits until the app becomes active before showing the system prompt, and concurrent requests share one prompt. Other platforms report `PermissionUnavailable`.

## Opening the settings

`cx.OpenPermissionSettings` opens the settings page for a permission, so a user who refused can change their mind.

## Guiding the user

On macOS, `desktop.GuidePermission` opens System Settings and shows a small panel beside it, holding the app for the user to drag into the list; from macOS 27.3 the panel instead says what to click to add the app with the pane's + button. It ends when the permission is granted or the user closes it:

```go
stop := desktop.GuidePermission(cx, core.PermissionAccessibility, desktop.GuideOptions{}, func(s core.PermissionStatus) {
	trusted.Set(s == core.PermissionGranted)
})
```

## Platforms

Each platform reports what it can. Windows reports the microphone, camera and notifications; Linux reports most as not gated; the web reports the microphone, camera, notifications and location; Android reports what `android.permissions` declares.

## Testing

Tests answer from a model: set `app.PermissionAnswers`, or grant with `app.GrantPermission`:

```go
app.PermissionAnswers[core.PermissionMicrophone] = core.PermissionDenied
app.Press("id:record")
app.Find("text:The microphone is off")
```

On a real target, the platform answers until the test sets an answer itself.
