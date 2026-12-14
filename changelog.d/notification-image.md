### Breaking

- `core.Notification.Image` now shows a shared picture large and is ignored where the platform has no big-picture slot, Linux included; move a sender's avatar to the new `core.Notification.Icon` (#4645 by @Moraxyc).

### Added

- Add `core.Notification.Image` (`core.ImageSource`) and `core.Env.CanNotificationImage` with Tier 1 backend support across macOS, iOS, watchOS, Linux, Windows, Android, the web and `nsgotest` (#4346, #4557 by @oneo-me).
- Add `core.Notification.Icon` and `core.Env.CanNotificationIcon` for a sender's avatar in the app icon's place, leaving `Image` for a large picture: inline on Windows, Android's big picture and the web's image (#4645 by @Moraxyc).
