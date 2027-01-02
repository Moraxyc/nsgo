---
title: Background refresh
description: Check for news while the app is in the background, then notify the user or update its widgets.
group: Platform features
order: 74
---

Background refresh runs a function of the app now and then while it is in the background, such as a check of the user's servers, which can show a notification or update widgets. It runs on iPhone, iPad and Apple TV through `BGTaskScheduler` (including embedded `NSGoView` hosts calling `NSGoStart` at launch), on Apple Watch through `WKApplicationRefreshBackgroundTask`, on Android through `JobScheduler`, and on the Mac while the app runs; `cx.Env().CanBackgroundRefresh()` says whether it does here. For longer maintenance runs that wait for external power or a network, `core.OnBackgroundProcessing` and `core.ScheduleBackgroundProcessing` run through `BGProcessingTask` on iOS/tvOS and a constrained `JobScheduler` job on Android (`cx.Env().CanBackgroundProcessing()`). To let work already under way end after the app leaves the screen, [hold background time](#finishing-work-under-way).

## Declaring it

iOS, tvOS and Android run background tasks only for an app that declares them in `nsgo.yaml`:

```yaml
background:
  refresh: true
  processing: true
```

`nsgo build` then permits the app's refresh (`<id>.refresh`) and/or processing (`<id>.processing`) tasks and `fetch` / `processing` background modes in its iOS and tvOS `Info.plist`, and declares the runtime's job service (with its capability meta-data) in its Android manifest. Mac and Apple Watch refreshes need no declaration.

On Android a run that finds the app closed starts it without its views. Opening the app during that run shows the same process, so two copies of the app never write its data at once. An app that embeds NSGo with its own launch, such as `setParams` or `setStorageDirectory`, ends that process before it starts its own, and the system retries the run. The job lives in JobScheduler's `dev.oneo.nsgo` namespace on Android 14 and later; before Android 14 it shares the app's namespace, where an embedding app must not use job ID 1853056882, nor 1853056885 with [push messages](push.md).

## The handler

Set the handler in `main`, before `nsgo.Run`, as the system may start the app just to run it, without its views:

```go
func main() {
	core.OnBackgroundRefresh(func(r *core.BackgroundRefresh) error {
		endpoint, ok := r.Storage().GetItem("cluster.endpoint")
		if !ok {
			return nil
		}
		token, ok, err := r.Secrets().Get("cluster.token")
		if err != nil || !ok {
			return err
		}
		broken, err := checkClusters(r.Context(), endpoint, token)
		if err != nil {
			return err
		}
		for _, c := range broken {
			r.Notify(core.Notification{ID: "cluster:" + c.Name, Title: c.Name, Body: c.Problem})
		}
		return widget.Update("health", healthEntry(broken))
	})
	nsgo.Run(Root)
}
```

- It runs on a goroutine of its own, one run at a time, also while the app's views show; reach them through `cx.Post`.
- `r.Context()` ends as the system takes the time back: pass it to network calls and return soon after.
- `r.Storage()`, `r.DataDir()` and `r.Secrets()` reach the app's key-value store, data directory and secure store without a view, backed by the same files and keychain or keystore the views use. Writes through `r.Storage()` persist and update any views running in the same process.
- `r.Notify` shows a notification as `cx.ShowNotification` does. Ask for the permission from the app's views first, as the handler cannot.
- An error tells iOS the run failed, and has Android try again sooner. On Android, a run in an app that set no handler cancels the schedule.

### Reading secrets while the device is locked

On iOS and tvOS (and macOS's data protection keychain when `AccessGroup` is set), background refresh tasks often run while the device is locked. Store credentials the handler needs with `core.SecretAfterFirstUnlock` or `core.SecretAfterFirstUnlockThisDeviceOnly` so the keychain allows reads while locked after the first unlock since boot:

```go
s := cx.Secrets()
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("cluster.token", token)
```

| `core.SecretAccessible` level | Readable while locked (after first unlock)? |
| --- | --- |
| `core.SecretAccessibleDefault` (zero value), `core.SecretWhenUnlocked`, `core.SecretWhenUnlockedThisDeviceOnly`, `core.SecretWhenPasscodeSetThisDeviceOnly` | No — iOS returns a keychain interaction-not-allowed error while locked |
| `core.SecretAfterFirstUnlock`, `core.SecretAfterFirstUnlockThisDeviceOnly` | Yes — readable in background refresh runs once unlocked once after boot |

No keychain item is readable before the first unlock after a reboot (`AfterFirstUnlock` becomes readable once the user unlocks the device the first time). Android's keystore and macOS's login keychain ignore `Accessible`.

## The schedule

Ask for runs once the app has started, from its views or the handler:

```go
if cx.Env().CanBackgroundRefresh() {
	core.ScheduleBackgroundRefresh(30 * time.Minute)
}
```

The interval is the shortest wait between runs, 15 minutes at least. The system picks the times, often later, and less often while the battery is low or the user rarely opens the app; Android also waits for a network. The schedule stays after the app ends on iOS, tvOS and Android, also across restarts on Android, until `core.CancelBackgroundRefresh`. The Mac runs it only while the app runs, so schedule as the app starts. Calling it again with the same interval keeps the schedule. It returns `core.ErrBackgroundRefreshUnavailable` where the app did not declare `background.refresh`, and an error when the system refuses the schedule.

The iOS simulator does not run refreshes. On a device, pause the app in Xcode's debugger and run `e -l objc -- (void)[[BGTaskScheduler sharedScheduler] _simulateLaunchForTaskWithIdentifier:@"<id>.refresh"]` (or `<id>.processing`), with the app's `id`. On Android, `adb shell cmd jobscheduler run -f -n dev.oneo.nsgo <id> 1853056882` (or `1853056880` for processing) runs the job, without `-n dev.oneo.nsgo` before Android 14.

## Background processing

For longer work such as indexing, compacting or syncing large files while charging, set `background.processing: true`, register a handler with `core.OnBackgroundProcessing` in `main`, and schedule one-shot runs with `core.ScheduleBackgroundProcessing(core.BackgroundProcessingOptions{Earliest, NeedsNetwork, NeedsPower})` (cancelled with `core.CancelBackgroundProcessing`). The handler receives `*core.BackgroundRefresh` with the same `Context`, `Storage`, `DataDir`, `Secrets` and `Notify` access.

## Finishing work under way

iOS, tvOS and watchOS may suspend an app within a second of it leaving the screen. `cx.HoldBackgroundTime` asks for more time, so work that is about to end, such as an upload or a job the app follows on a server, can still end and notify the user. It needs no declaration in `nsgo.yaml`. Take the hold where the app sees itself go to the background:

```go
cx.Effect(func() {
	if jobs.Get() > 0 && cx.Env().Lifecycle() == core.LifecycleBackground {
		cx.HoldBackgroundTime("jobs under way", nil)
	}
})
```

A hold lasts until its scope ends, which is this effect's next run: when the last job ends or the app is back on the screen. Elsewhere, call the function `HoldBackgroundTime` returns; calling it twice is harmless.

- While the app holds time, its goroutines, timers, connections, signals and notifications go on. Show the notification before, or in the same handler as, what ends the hold.
- Take the hold as the work starts, or in an effect like this one at the latest: one taken later from a goroutine may come after the system suspended the app.
- iOS, tvOS and watchOS grant about 30 seconds in all for each stay in the background, however many holds the app takes, and may grant less. It is not for work of unknown length: use background processing, or have the server send a push notification.
- The second argument runs once when the system takes the time back or refuses it. The hold is over by then, and the app has about a second to save state or show a notification. Take a new hold the next time the app leaves the screen.

It works on iPhone, iPad, Apple TV and Apple Watch, embedded `NSGoView`s included, though Apple TV shows no notifications. Elsewhere it does nothing: desktops keep apps running, and browsers and mini programs have no such time to grant. Android and HarmonyOS may freeze an app in the background, and the hold does not prevent that there yet; on Android, [`mobile.StartDataSync`](networking.md#android-datasync-keep-alive) keeps a transfer running.

## Testing

`nsgotest.BackgroundRefresh` and `nsgotest.BackgroundProcessing` let a test schedule and run background tasks, with `r.Storage()`, `r.DataDir()` and `r.Secrets()` sharing the test app's storage, data directory and `app.Secrets`, and notifications shown in `app.Notifications`:

```go
app := nsgotest.Start(t, Root, nsgotest.BackgroundRefresh(), nsgotest.BackgroundProcessing())
app.NotificationPermission = core.NotificationsGranted
if err := app.RunBackgroundRefresh(t.Context()); err != nil {
	t.Fatal(err)
}
if app.BackgroundRefreshInterval() != 30*time.Minute || len(app.Notifications) != 1 {
	t.Errorf("schedule %v, notifications %v", app.BackgroundRefreshInterval(), app.Notifications)
}
```

Inspect pending processing requests with `app.BackgroundProcessingRequest()` and run them with `app.RunBackgroundProcessing(ctx)`. Cancel the context passed to `RunBackgroundRefresh` or `RunBackgroundProcessing` to test a run whose time runs out.

`app.BackgroundTimeHolds` lists the background time the app holds, and `app.ExpireBackgroundTime()` takes it back as iOS does:

```go
app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleBackground})
if len(app.BackgroundTimeHolds) != 1 {
	t.Errorf("holds %v, want one while a job runs", app.BackgroundTimeHolds)
}
app.ExpireBackgroundTime()
```
