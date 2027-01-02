---
title: Signing and notarizing
description: Sign packages for every platform, sign Windows downloads and notarize Mac apps.
group: Build and release
order: 84
---

## Signing

Name your signing files in `nsgo.yaml`:

```yaml
sign:
  identity: "Apple Development: you@example.com (ABCDE12345)"  # signs the macOS app; omit to leave unsigned, or pass -sign - for ad hoc
  profile: assets/AppStore.mobileprovision  # signs the iOS, tvOS or watchOS stub IPA
  keystore: assets/release.p12              # signs APKs, with key_alias
  certificate: assets/codesign.pfx          # signs the Windows app and its installer
  # watch_profile: assets/Watch.mobileprovision      # signs <id>.watchkitapp inside a watch-only IPA (optional with a wildcard profile)
  # widgets_profile: assets/Widgets.mobileprovision  # the iOS extension's profile; use a macOS profile for a Mac App Store build
  # share_profile: assets/Share.mobileprovision      # signs the IPA's share extension
  # clip_profile: assets/Clip.mobileprovision        # signs the IPA's App Clip
  # quicklook_profile: assets/QuickLook.provisionprofile  # signs the Mac App Store QuickLook preview extension
  # quicklook_thumbnail_profile: assets/Thumbnail.provisionprofile  # signs the Mac App Store QuickLook thumbnail extension
```

- Passwords come from the environment: `NSGO_KEYSTORE_PASSWORD`, `NSGO_KEY_PASSWORD` and `NSGO_CERTIFICATE_PASSWORD`.
- `-team` signs an iPhone build; `-profile`, `-macos-profile` and the other `-…-profile` flags override the profiles. Provisioning profiles are decoded in Go without invoking `security cms` or importing signer certificates, so locked CI keychains do not block profile reads.
- Non-store macOS `nsgo build` packages stay unsigned when `sign.identity` and `-sign` are unset (writing `<App>.entitlements` beside the `.app` for external signing); pass `-sign -` for ad hoc signing.
- iOS, tvOS, watchOS and their extensions sign with explicit `keychain-access-groups` (`<TEAM>.<bundle id>` by default, plus any entries in `apple.keychain_access_groups`), never copying a provisioning profile's `<TEAM>.*` wildcard; development builds signed through Xcode and distribution IPAs signed with a profile claim the same groups, validated against the profile.
- An Apple Watch app builds as a watch-only IPA; give the watch app its own profile with `sign.watch_profile`, or use a wildcard profile.

## App Store Connect signing

`nsgo sign` registers missing Apple bundle IDs for the app and its extensions, enables the capabilities `nsgo.yaml` asks for, selects or creates App Store distribution (and, for macOS, installer) certificates, and downloads or regenerates App Store provisioning profiles into the tool's cache:

```sh
nsgo sign -target ios -dry-run    # preview changes without touching App Store Connect
nsgo sign -target ios             # register bundle IDs, capabilities and fetch profiles
nsgo build -target ios -channel store
```

- Uses the same App Store Connect API key as `nsgo publish`: `NSGO_APP_STORE_KEY`, `NSGO_APP_STORE_KEY_ID` and `NSGO_APP_STORE_ISSUER` (falling back to `NSGO_NOTARY_*`).
- Matches an existing distribution certificate from `NSGO_APPLE_CERTIFICATE` (a `.p12` path or base64, password in `NSGO_APPLE_CERTIFICATE_PASSWORD`), else an active certificate in App Store Connect (preferring one in the local keychain), or creates one from a generated CSR and prints where to keep the private key. macOS builds also check `NSGO_APPLE_INSTALLER_CERTIFICATE` / `NSGO_APPLE_INSTALLER_CERTIFICATE_PASSWORD` for the Mac Installer Distribution certificate.
- `nsgo build` uses the cached profiles automatically when the matching `sign.*` fields are unset; explicit `sign.*` settings and flags still take precedence.
- A capability `nsgo.yaml` asks for that an existing profile lacks regenerates that profile alone. App Group and iCloud container identifiers still have to exist and be assigned in the Apple Developer Portal.

## Sign Windows packages

`sign.certificate`, a `.pfx`, signs the executable, its libraries, the installer and the MSIX. Signing runs in Go, so a Mac signs Windows builds without the Windows SDK:

```yaml
sign:
  certificate: assets/codesign.pfx
  timestamp_url: http://timestamp.digicert.com  # the RFC 3161 server that timestamps them
```

A certificate on a hardware token or cloud service signs through your own command, where `%1` is the file:

```yaml
sign:
  sign_command: "signtool sign /fd sha256 /tr http://timestamp.digicert.com /td sha256 /a %1"
```

Signing proves the publisher; [SmartScreen reputation](https://learn.microsoft.com/windows/apps/package-and-deploy/smartscreen-reputation) builds separately.

## Notarize

Notarized Mac apps open without Gatekeeper's warning. Store your credentials once:

```sh
xcrun notarytool store-credentials hello --apple-id you@example.com --team-id ABCDE12345
```

Then sign with a Developer ID and name them:

```yaml
sign:
  identity: "Developer ID Application: Example Inc (ABCDE12345)"
  notarize: hello   # the keychain profile above; or -notarize hello
```

`build` signs with the hardened runtime, submits the disk image (or the zipped app when built without a DMG), waits a few minutes, staples the ticket, and validates the final artifact before release signing. For a DMG build, `build` follows Apple's single-stage distribution flow: the ticket is stapled to the outer `.dmg` and to the standalone `.app` beside it in the build output, while the read-only `.app` copy inside the `.dmg` carries no separate stapled ticket; `build` validates the stapled `.dmg`, mounts it read-only, and verifies the mounted `.app` copy's code signature (or validates the standalone `.app`'s ticket and code signature when built without a DMG). In CI, set `NSGO_NOTARY_KEY`, `NSGO_NOTARY_KEY_ID` and `NSGO_NOTARY_ISSUER` from an App Store Connect API key instead. Builds without a macOS target ignore these credentials and need no `sign.identity`. Usage descriptions in `apple.info`, such as the microphone's, add the entitlements the hardened runtime needs.

## macOS entitlements

Declare extra macOS entitlements under `macos.entitlements` in `nsgo.yaml`, such as `com.apple.security.hypervisor` or hardened-runtime exceptions:

```yaml
macos:
  entitlements:
    com.apple.security.hypervisor: true
```

| Build | Signing | Entitlements applied |
| --- | --- | --- |
| `nsgo dev`, `nsgo test -target macos` | Ad hoc | `macos.entitlements` (retained across hot reloads) |
| `nsgo build` without `sign.identity` or `-sign` | Unsigned | Written to `<App>.entitlements` (and extension `.entitlements`) beside `.app` for external signing |
| `nsgo build -sign -` | Ad hoc | `macos.entitlements` |
| `nsgo build` with `sign.identity` (Developer ID / Apple Development) | Configured identity | `macos.entitlements` (including `keychain-access-groups`), merged on top of hardened-runtime entitlements from `apple.info` when notarizing |
| `nsgo build -channel store` | Mac App Store (`sign.macos_profile`, else ad hoc) | App Sandbox, network, user-selected files, `apple.info` permissions, and `macos.entitlements` |

- Entitlements that macOS only permits with an embedded provisioning profile — such as `com.apple.developer.*`, `aps-environment`, `application-identifier`, `com.apple.application-identifier`, `com.apple.vm.networking`, `com.apple.vm.device-access`, `inter-app-audio`, `com.apple.external-accessory.wireless-configuration`, and `com.apple.private.*` — are omitted with a warning outside store builds (`sign.macos_profile`), so AMFI does not kill the app at launch.
- `keychain-access-groups` requires a signing identity (`sign.identity`) or provisioning profile; unsigned and ad hoc builds omit it with a warning.
