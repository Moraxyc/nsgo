# Keep native input feel and render the web as a desktop app

Decided by: ONEO

## Problem

Cross-platform UI engines often invent synthetic input smoothing (such as easing mouse-wheel ticks everywhere) or let the web backend inherit browser webpage conventions (such as pointer cursors on buttons and custom page scrolling). Those choices fight platform muscle memory on native desktops and make web builds look and behave like websites rather than native apps.

## Decision

Preserve each platform's native input feel and never invent interaction behavior the platform itself lacks—for example, macOS mouse wheels move directly without synthetic easing, and edge overscroll follows each platform (rubber band on macOS/iOS, stretch on Android, stop for touchpads on Windows/Linux, browser behavior on web).

Keep the web target looking and behaving like NSGo's desktop targets, not a webpage:

- Leave the pointer as the platform arrow on pressables across every backend including web; reserve `Style.Cursor` for non-arrow meanings (text, resize, scrub) and `Ref.LockPointer` for pointer capture.
- Scroll smoothly with native touchpad/touchscreen inertia through `Scroll`, `List`, or platform scrolling rather than stepping offsets from wheel or pointer events ([Scrolling](../architecture/scrolling.md)).
- Present native views consistently across platforms at MyGo quality: imitate platform-native effects such as iOS Liquid Glass on other targets rather than dropping them.

## Alternatives considered

- **Port NSH's smoothed mouse-wheel scrolling across desktops.** Unifies notch motion across mice, but feels sluggish on macOS where AppKit moves wheel turns directly.
- **Follow browser webpage defaults on the web backend.** Shows pointing hands over buttons and browser scrollbars with less web code, but breaks visual and behavioral parity with desktop NSGo apps.
- **Drop single-platform visual effects on other targets.** Simplifies non-Apple backends, but turns cross-platform apps into lowest-common-denominator UI.

## Consequences

- Apps match platform input expectations on macOS, Windows, Linux, mobile, and web while sharing one consistent look.
- The web backend suppresses webpage cursor/scrollbar defaults and delegates touchpad scrolling to the browser, and non-Apple backends maintain imitations of platform effects like Liquid Glass.
- Reopen if a target OS changes its native scroll or pointer conventions, or if NSGo introduces a separate document/website web mode.
