# Expose APNs under mobile.RegisterPush without bundling Firebase

Decided by: ONEO

## Problem

Supporting remote push notifications across Android and iOS requires choosing whether Apple's APNs gets its own platform API or joins NSGo's existing distributor model (`mobile.RegisterPush` / `mobile.OnPush`), and whether standalone Android APKs should bundle Google's Firebase SDK.

## Decision

Model Apple's APNs as another distributor (`mobile.PushDistributorAPNs`) under the existing `mobile.RegisterPush` and `mobile.OnPush` API, using the service's device-token URL as its endpoint. Do not add a separate push capability gate beyond the `nsgo.yaml` declaration (`android.push`, `apple.push`) and `AccessNotifications`, and expose only `apns-collapse-id` to `OnNotificationPress` rather than provider-specific metadata.

Keep Firebase SDK adapters strictly in embedding Gradle hosts (`nsgo build -embed`); standalone APKs ship no prebuilt Firebase adapter and use UnifiedPush distributors (including Google Play services FCM Web Push) instead ([Remote push](../architecture/remote-push.md)).

## Alternatives considered

- **Add an Apple-specific push API beside `mobile.RegisterPush`.** Mirrors UIKit delegate callbacks directly, but splits cross-platform app code into separate Android and iOS registration paths.
- **Bundle Firebase Messaging bytecode in standalone APKs.** Lets standalone APKs use native `FirebaseMessagingService`, but adds proprietary SDK dependencies, increases APK size for every app, and ties standalone builds to Google-specific configuration.
- **Expose full provider payload metadata on notification presses.** Gives direct access to APNs headers, but leaks vendor-specific schemas into portable app callbacks.

## Consequences

- Apps share one push registration and press-handling path across Android and iOS, and standalone APKs remain free of proprietary Firebase dependencies.
- Standalone Android apps cannot use native `FirebaseMessagingService` without an `-embed` Gradle host, and apps cannot inspect arbitrary APNs headers through NSGo.
- Reopen when settling the open questions on iOS background push handlers and macOS push support ([Remote push](../architecture/remote-push.md#open-decisions)), or if cross-platform apps require metadata that `apns-collapse-id` cannot represent.
