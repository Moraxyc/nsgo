---
title: Push messages
description: Receive messages from the app's server on Android, also while the app is closed.
group: Platform features
order: 71
---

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
| `mobile.PushRegistered` | Give `Endpoint` to the server, which sends messages to it with an HTTP `POST`. It replaces the instance's last one. |
| `mobile.PushMessage` | Read `Message`, the bytes the server sent. |
| `mobile.PushUnregistered` | Stop the server from using the endpoint. Register again or do without. |
| `mobile.PushFailed` | Read `Failure`: `PushFailureNetwork` asks to register again once online, `PushFailureAction` needs the user to act in the distributor, and `PushFailureVAPID` needs another distributor. |

- The handler runs on a goroutine of its own, one run at a time, also while the app's views show.
- `r` reaches the app's storage, secrets and notifications as in a [background refresh](background.md#the-handler). `r.CloseNotification` removes a notification, such as that of a message read elsewhere.
- After an error Android gives the events to a later run, five times in all, so an event can come again.
- A run waits for a network. An idle device may put it off before Android 12, or after many messages in a short time.

Messages pass through the distributor's push server. NSGo hands them over as they were sent, so encrypt what is private or send only what tells the app to ask its server.

## Test it

`nsgotest.Push` stands in for the distributors, and `app.DeliverPush` runs the handler:

```go
app := nsgotest.Start(t, Root, nsgotest.Push(mobile.PushDistributor{ID: "io.heckel.ntfy", Name: "ntfy"}))
err := app.DeliverPush(t.Context(), mobile.PushEvent{Kind: mobile.PushMessage, Instance: "alice", Message: []byte("hello")})
```

`app.PushRegistrations` holds what the app registered. On a device with a distributor, `curl -d hello <endpoint>` sends a message.

## Where it works

Android, in APKs, App Bundles and the libraries of `nsgo build -embed`. Elsewhere `mobile.PushSupported` is false and the calls return `mobile.ErrPushUnavailable`.
