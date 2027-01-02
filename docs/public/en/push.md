---
title: Push messages
description: Receive messages from the app's server on Android and iOS, also while the app is closed.
group: Platform features
order: 71
---

An app registers with a distributor, which gives it an endpoint, the URL its server sends messages to. On Android the distributor hands each message to the app's handler. On iOS Apple's push service is the distributor, and [the system shows the notifications itself](#apple-push-notification-service).

## UnifiedPush on Android

An Android app receives messages from its server through [UnifiedPush](https://unifiedpush.org), without Google's services. The user installs a distributor, an app such as [ntfy](https://ntfy.sh) that keeps one connection to a push server and hands each app its messages. Declare it in `nsgo.yaml`:

```yaml
android:
  push: unifiedpush
```

Then set the handler in `main`, before `nsgo.Run`, as Android starts the app without its views for a message that finds it closed:

```go
func main() {
	mobile.OnPush(func(r *mobile.PushRun) error {
		for _, e := range r.Events {
			switch e.Kind {
			case mobile.PushRegistered:
				if err := sendEndpoint(r.Context(), e.Instance, e.Endpoint); err != nil {
					return err
				}
			case mobile.PushMessage:
				if _, err := r.Notify(core.Notification{ID: e.Instance, Title: string(e.Message)}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	nsgo.Run(Root)
}
```

## Register

Register an instance, the app's own name for what the messages are for, such as an account's ID, with one of the installed distributors:

```go
go func() {
	found, err := mobile.PushDistributors()
	if err != nil || len(found) == 0 {
		return
	}
	if err := mobile.RegisterPush(found[0].ID, "alice", "Alice's messages"); err != nil {
		log.Print(err)
	}
}()
```

- Let the user choose when there are several distributors. Without one, a [background refresh](background.md) can check the server now and then.
- `mobile.PushDistributors` waits for the system, so call it off the engine's goroutine.
- Register every instance again each time the app starts, as a distributor may have lost it.
- Registering an instance with another distributor ends its registration with the last one.
- `mobile.UnregisterPush` ends a registration, such as when the user signs out.

## Apple Push Notification service

Declare it in `nsgo.yaml`:

```yaml
apple:
  push: true
```

`mobile.PushDistributors` then lists `mobile.PushDistributorAPNs`. Ask for the [notification permission](notifications.md), as iOS shows nothing without it, and register as on Android:

```go
err := mobile.RegisterPush(mobile.PushDistributorAPNs, "alice", "")
```

The endpoint is the URL of Apple's service for this device, such as `https://api.push.apple.com/3/device/<token>`. The server posts to it over HTTP/2 with an [authentication token](https://developer.apple.com/documentation/usernotifications/establishing-a-token-based-connection-to-apns) signed with the APNs key of your developer account:

```http
POST /3/device/<token>
authorization: bearer <token signed with the APNs key>
apns-topic: dev.example.hello
apns-push-type: alert
apns-collapse-id: message:42

{"aps": {"alert": {"title": "Bob", "body": "Lunch?"}, "sound": "default"}}
```

- iOS shows the notification, in the foreground too. The handler hears no `mobile.PushMessage`, and no code of the app runs while it is closed.
- `apns-collapse-id` is the notification's ID: a press reaches [`cx.OnNotificationPress`](notifications.md) with it, another message with the same one replaces the notification, and `cx.CloseNotification` removes it.
- A build signed for development, and one in the simulator, gets an endpoint at `api.sandbox.push.apple.com`. TestFlight, App Store and ad hoc builds get one at `api.push.apple.com`. The APNs key works for both unless you limited it to one.
- Every instance gets the same endpoint, as Apple's service knows only the app. After `mobile.UnregisterPush`, tell the server to stop too.
- Apple answers 410 once the app was removed from the device. Forget the endpoint then.
- Apple reads the notification on its way, so leave out what is private.
- The App ID needs the Push Notifications capability. Xcode adds it for `-team` builds and [`nsgo sign`](building/signing.md) for App Store ones; after adding it by hand, download the profile again.
- iOS may answer a registration only once the device is online. `mobile.PushFailed` says that it refused.

## Google Play services

An app that sends Web Push messages signed with a VAPID key can offer Google Play services or microG (GMS) as one more distributor, for users who install none:

```yaml
android:
  push: unifiedpush
  fcm:
    vapid: <uncompressed P-256 public key in unpadded base64url>
    endpoint: https://fcm.googleapis.com/fcm/send/
```

- `mobile.PushDistributors` then lists `mobile.PushDistributorGMS` on devices that have GMS.
- Each registered instance gets its own Web Push channel from GMS and receives the endpoint `<endpoint><token>`.
- When your server signs VAPID JWTs itself, set `endpoint` to `https://fcm.googleapis.com/fcm/send/` and post Web Push messages straight to the registered endpoint. When an upstream server does not sign VAPID JWTs, set `endpoint` to a push gateway of your own (such as `https://push.example.com/webpush/`) that signs each `POST` with your VAPID key and forwards it to `https://fcm.googleapis.com/fcm/send/<token>`.
- The runtime registers channels with GMS through Messenger IPC itself, so the app links no Firebase library and needs no Firebase project or `google-services.json`.

## Handle events

| Event | What to do |
| --- | --- |
| `mobile.PushRegistered` | Give `Endpoint` to the server, which sends messages to it with an HTTP `POST`. It replaces the instance's last one. iOS can give a new one at any time. |
| `mobile.PushMessage` | Read `Message`, the bytes the server sent. Android only. |
| `mobile.PushUnregistered` | Stop the server from using the endpoint. Register again or do without. |
| `mobile.PushFailed` | Read `Failure`: `PushFailureNetwork` asks to register again once online, `PushFailureAction` needs the user to act in the distributor, and `PushFailureVAPID` needs another distributor. |

- The handler runs on a goroutine of its own, one run at a time, also while the app's views show.
- `r` reaches the app's storage, secrets and notifications as in a [background refresh](background.md#the-handler). `r.CloseNotification` removes a notification, such as that of a message read elsewhere.
- After an error Android gives the events to a later run, five times in all, so an event can come again. iOS gives the endpoint again when the app next registers.
- A run waits for a network. An idle device may put it off before Android 12, or after many messages in a short time.

On Android messages pass through the distributor's push server. NSGo hands them over as they were sent, so encrypt what is private or send only what tells the app to ask its server.

## Test it

`nsgotest.Push` stands in for the distributors, and `app.DeliverPush` runs the handler:

```go
app := nsgotest.Start(t, Root, nsgotest.Push(mobile.PushDistributor{ID: "io.heckel.ntfy", Name: "ntfy"}))
err := app.DeliverPush(t.Context(), mobile.PushEvent{Kind: mobile.PushMessage, Instance: "alice", Message: []byte("hello")})
```

`app.PushRegistrations` holds what the app registered. On a device with a distributor, `curl -d hello <endpoint>` sends a message.

## Where it works

Android, in APKs, App Bundles and the libraries of `nsgo build -embed`, and iOS, in apps but not in frameworks of `nsgo build -embed` or App Clips. Elsewhere `mobile.PushSupported` is false and the calls return `mobile.ErrPushUnavailable`.
