# Remote push notifications

Push messages from an app's server go through one API, `mobile.OnPush` and `mobile.RegisterPush`: Android's UnifiedPush distributors, Google Play services among them, and Apple's service on iOS are its distributors, as [services](services.md#push-messages) describes. This document records what was decided for [#5787](https://github.com/nsgo-dev/nsgo/issues/5787) and the design of what is not built yet.

The server, its credentials, where it keeps the endpoints and message encryption are the app's responsibility. NSGo sends no endpoint to a service of its own and does not interpret application data.

## Decisions

Settled policy ([unified remote push API](../decisions/2027-01-01-unified-remote-push-api.md)):

- Apple's service is one more distributor of the existing API, not an API of its own. Its endpoint is the service's URL for the device's token.
- Firebase stays with embedding Gradle hosts (`nsgo build -embed`); standalone APKs ship no prebuilt adapter of it.
- On iOS the system shows the notification and no code of the app runs for it. Running code can be added later.
- Push takes no capability of its own: the declaration in `nsgo.yaml` (`android.push`, `apple.push`) is the grant, and showing a notification still needs `AccessNotifications`.
- The server names the notification by `apns-collapse-id`, which a press gives to `OnNotificationPress`. No other metadata of the provider is exposed.

## Running code for a message on iOS

Not built. A message with `content-available` reaches `application:didReceiveRemoteNotification:fetchCompletionHandler:` when the package lists `remote-notification` in `UIBackgroundModes`. It would arrive as `PushMessage` in the handler `mobile.OnPush` sets, which needs no engine: a background push launches an iOS app with no scene, as a Live Activity's intent does, and `main` has set the handler by then.

- Apple provides the parsed payload as an `NSDictionary`, so `Message` serializes via `NSJSONSerialization` without preserving key order or number spelling; servers needing exact bytes must send a string value.
- The completion handler ends the run, with `UIBackgroundFetchResultFailed` for the handler's error, within the 30 seconds iOS gives.
- iOS delivers such messages when it sees fit, a few an hour, and none after the user swiped the app away. An app that must decrypt or change each notification needs a notification service extension instead, a target of its own.

## macOS

Not built. `NSApplication` registers as `UIApplication` does, and its delegate's `application:didReceiveRemoteNotification:` has no completion handler and no background modes. The entitlement is `com.apple.developer.aps-environment`, which only a provisioning profile grants. The tool embeds one only in a Mac App Store package (`sign.macos_profile`), so a Developer ID disk image needs a Developer ID profile embedded as well, and `nsgo dev`'s and ad hoc builds must claim no push entitlement, since macOS refuses to launch an app claiming it without a profile.

## Embedding hosts

Not built on iOS, where the host owns the application delegate: it registers and hands tokens to the app through an entry point of the embedding API that does not exist yet. `core.Host`'s JSON channel ([embedding](embedding.md#the-host-channel)) carries the app's own names, not driver events, so it is not that entry point.

## Firebase in embedding hosts

Not built. FCM Web Push through Google Play services needs no Firebase library and is a distributor today; this is for a host that already uses `firebase-messaging`.

The Android adapter owns `FirebaseMessagingService` (or a compatible provider), token refresh, notification-channel policy, and service process lifetime. Because FCM hands `com.google.firebase.MESSAGING_EVENT` to one service, this adapter also serves [Live Updates by push](https://github.com/nsgo-dev/nsgo/issues/5598) and routes tokens to `widget.OnPushToken`.

Each message is handed to `BackgroundRefreshService`, which starts the app process without a view.

The adapter must distinguish notification-only, data-only, and mixed FCM messages. Notification-only messages may be shown by FCM while backgrounded or stopped without reaching the app, and force-stopped apps receive nothing until reopened.

A notification displayed by FCM opens the launcher activity with message data as intent extras rather than `Notifications.EXTRA` (`NsgoActivity.java`), so presses currently emit no event; assigning a press ID remains open.

Android 13 notification permission remains the existing `POST_NOTIFICATIONS` manifest and runtime permission. A provider token can exist while that permission is denied; registration and permission are therefore separate results. The adapter reports a token even when the app cannot show a notification, while `ShowNotification` keeps its current permission behavior.

## Secrets

Configuration is YAML and names intent, not secrets. Provider credentials, server keys, `google-services.json`, APNs keys and access tokens never enter `core`, generated Go, a committed runtime artifact or an issue report.

## Open decisions

These are an [open question](../../ARCHITECTURE.md#open-questions), whose answers need the user's confirmation before an implementation chooses them:

1. When does a message on iOS run the app's handler: whenever the server asks for it, or only when `nsgo.yaml` declares it, which adds `remote-notification` to the background modes?
2. Does macOS receive messages, and does a Developer ID package embed a profile for it?
