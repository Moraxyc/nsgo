# Run Android apps as a Go process over pipes

Decided by: ONEO

## Problem

Android's UI toolkit, IME, WebView, media players, and lifecycle callbacks live in Java/Kotlin inside the app process. The conventional bridge for a native engine—used by NSH—is a JNI shared library (`lib*.so`) loaded directly into the JVM process.

## Decision

Package Android apps as a prebuilt Java host runtime that launches a `CGO_ENABLED=0` `android/arm64` Go executable and communicates with it over pipes. Do not support 32-bit `armeabi-v7a` Android targets.

The Java runtime's `classes.dex` and `classes.jar` are prebuilt from `internal/platform/android/runtime/`, published to `prebuilt-*` releases, and pinned by SHA-256 so app builds never need a JDK or Android SDK ([Pure Go FFI](../architecture/pure-go-ffi.md), [Android lifetime](../architecture/android-lifecycle.md)).

## Alternatives considered

- **Build a JNI shared library (`-buildmode=c-shared`).** Eliminates cross-process pipes and enables direct JNI calls, but Go requires cgo and the Android NDK to build Android shared libraries, breaking the Go-and-Xcode-only build model on macOS.
- **Support 32-bit `armeabi-v7a` alongside `arm64`.** Covers legacy 32-bit devices, but Go links `android/arm` only with cgo and an NDK, reintroducing the NDK requirement for standard builds.

## Consequences

- `android_arm64` APKs and AABs build from macOS with only Go, requiring no NDK, Android SDK, or JDK.
- The Android backend owns a versioned binary pipe protocol and explicit process/view lifecycle coordination (`NsgoEngine` and `NsgoView`).
- Reopen if Go adds `CGO_ENABLED=0` shared-library support for Android, or if measured pipe IPC overhead becomes an unavoidable bottleneck on Android frame budgets.
