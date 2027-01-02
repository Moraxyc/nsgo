# Use pure Go and purego by default

Decided by: ONEO

## Problem

Cross-platform UI engines normally bind OS frameworks through cgo, C/C++ shims, or platform toolchains such as the Android NDK, JDK, GTK headers, and MSVC. Requiring those toolchains turns multi-target builds from a single machine into a fragile setup and slows every compile.

## Decision

Assume only macOS, Xcode, and Go on a user's machine. Reach system APIs through `purego`, `syscall`, or `syscall/js`, and keep hand-written C out of the repository (`TestLayering` rejects `import "C"` in module packages).

Departures from `CGO_ENABLED=0` pure Go are limited to explicit, isolated exceptions:

- Go-mandated external linking for `ios`/`tvos` (via Xcode), `android_x64` emulator builds (via NDK), and the single generated `NSGoStart` export for `-embed` Apple frameworks.
- Swift bridges strictly where Apple exposes no C or Objective-C API (`cmd/nsgo/widgets`, `cmd/nsgo/watch`, `cmd/nsgo/storekit`), compiled with Xcode's `swiftc` only when an app enables the feature.
- Prebuilt binaries for components Go and Xcode cannot build (`libghostty-vt` and Android's Java runtime), published in immutable `prebuilt-*` GitHub prereleases and pinned by SHA-256 manifests for on-demand download instead of committed to Git.

Any new exception must pass the four measurement, safety, build-cost, and FFI test gates in [Pure Go FFI](../architecture/pure-go-ffi.md).

## Alternatives considered

- **Use cgo and native toolchains directly.** Gives direct access to C headers and Swift/ObjC compilers, but forces users to install NDK, JDK, GTK, and Windows toolchains and breaks single-machine cross-compilation from macOS.
- **Commit prebuilt native binaries into the repository.** Avoids download infrastructure, but bloats Git history across architectures and complicates reproducible rebuild auditing.
- **Write Apple platform backends in Swift.** Simplifies modern Apple framework usage, but adds a second primary language, breaks `CGO_ENABLED=0` macOS builds, and duplicates runtime marshaling.

## Consequences

- Every target except `android_x64` builds on macOS with only Go and Xcode, and apps that omit optional features pay zero toolchain or binary-size cost.
- Platform bindings must maintain explicit ABI layouts, GC pinning, bounded callback trampolines, and OS thread affinity ([Pure Go FFI](../architecture/pure-go-ffi.md)), and maintainers must keep prebuilt rebuild commands working.
- Reopen if upstream `purego` removes the Android cgo requirement, Apple exposes C/ObjC interfaces for Swift-only frameworks, or benchmarks on a hot path show pure Go FFI exceeding acceptable latency or allocation thresholds.
