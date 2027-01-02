# Replace Sparkle and WinSparkle with a Go self-updater

Decided by: ONEO

## Problem

Direct-channel desktop apps need signed self-updates. NSGo initially delegated macOS and Windows updates to Sparkle and WinSparkle, but they bypassed the app's HTTP transport and proxy, verified Ed25519 only, owned the update UI, and tied releases to `nsgo build`. At the same time, desktop copies installed by package managers (dpkg, pacman, Homebrew, Nix, Scoop, winget) require app-specific update policies rather than unconditional self-replacement.

## Decision

Provide a pure-Go self-updater across direct macOS, Windows, Linux, and Android builds backed by signed `nsgo-update.yaml` manifests, the app's HTTP client and mirrors, SHA-256 verification, and platform-native installs (DMG swap on macOS, setup/portable replacement on Windows, dpkg/pacman/AppImage on Linux, package installer on Android). Store builds continue to update through their stores.

Keep the updater strictly mechanism rather than policy: NSGo detects installation origin and offers install mechanisms, while the app's `Policy` (with a conservative `DefaultPolicy` that never overwrites unowned package-manager copies) and channel configuration decide what updates and from where ([Updates](../architecture/updates.md)). Direct macOS releases ship DMG only rather than duplicating a `.zip` archive unless a manifest explicitly lists one first.

## Alternatives considered

- **Keep Sparkle on macOS and WinSparkle on Windows.** Reuses mature native updaters, but breaks app HTTP/proxy/mirror routing, splits UI look and localization across three updaters, and requires external native frameworks.
- **Ship both `.dmg` and `.zip` for direct macOS updates.** Avoids disk-image mounting, but adds build time and release artifacts; read-only `-nobrowse` DMG mounting updates ad hoc and notarized apps end to end without prompts or quarantine translocation.
- **Hardcode fixed channel names or auto-overwrite owned Linux packages.** Reduces setup for simple apps, but overwrites distribution or AUR packages and constrains app-specific release streams.

## Consequences

- Every direct target shares one manifest format, mirror/proxy path, phased rollout model, and UI, while legacy appcasts remain generated for older clients during transition.
- NSGo owns cross-platform origin detection, polkit checks, and atomic replacement code on desktop targets.
- Reopen if macOS Gatekeeper or sandbox changes prevent silent DMG mounting and replacement (manifests can then list `.zip` first).
