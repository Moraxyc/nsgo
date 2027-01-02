# Pure Go First policy, exception gates, and FFI lifecycle safety

NSGo defaults to a **Pure Go First** build model: assume only macOS, Xcode, and Go on a user's machine; build every target except the Android x86_64 emulator without NDK, Android SDK, JDK, GTK, or Windows toolchains; reach system APIs via `purego` or `syscall`; and keep hand-written C out of the repository ([principles](../../AGENTS.md#principles)).

Avoiding cgo preserves simple cross-compilation and fast builds, but it does **not** eliminate FFI hazards. ABI struct alignment, GC pinning, memory ownership, callback table lifetimes, and OS thread affinity still apply across every `purego` and `syscall` boundary. This document formalizes the exception approval process and the FFI safety contract for NSGo's native boundaries ([#3770](https://github.com/nsgo-dev/nsgo/issues/3770)).

## Default policy (no regression)

1. **Pure Go First remains the default.** New platform features reach OS APIs through `purego`, `syscall`, `syscall/js`, or Go standard library primitives unless an approved exception applies.
2. **No hand-written C in Go packages.** `internal/moduletest/layering_test.go` (`TestLayering`) fails if any Go package in the module contains cgo files (`import "C"`).
3. **Default build path protection.** No approved exception may require users to install NDK, JDK, Android SDK, Zig, Rust, GTK, or MSVC to build, vet, or test standard targets on macOS with Xcode and Go.

## Approved exceptions inventory

Every current departure from `CGO_ENABLED=0` pure Go is explicitly scoped, documented, and isolated so apps that do not opt into a feature pay zero toolchain or binary-size cost:

| Exception | Location | Why required | Build & release containment |
| --- | --- | --- | --- |
| iOS & tvOS cgo linking | `cmd/nsgo` (`GOOS=ios`, `CGO_ENABLED=1`) | Go's `ios` target requires Xcode's external linker to link Apple mobile frameworks. | Uses Xcode already assumed on macOS; repository packages still contain zero cgo files. |
| Android x86_64 emulator cgo linking | `cmd/nsgo` (`android/amd64`) | Go's `android/amd64` build requires NDK external linking for the x86_64 emulator. | Scoped strictly to `android_x64`; `android_arm64` builds with `CGO_ENABLED=0`. |
| Generated iOS/tvOS embed export (`NSGoStart`) | Generated overlay in `cmd/nsgo` ([embedding](embedding.md)) | `-buildmode=c-archive` static/dynamic XCFrameworks need one cgo-exported C symbol (`NSGoStart`) to initialize the Go runtime on a background thread. | Generated only during `nsgo build -embed`; no cgo files are committed in the repository. |
| Swift bridges (`widgets`, `watch`, `storekit`) | `cmd/nsgo/widgets`, `cmd/nsgo/watch`, `cmd/nsgo/storekit` | WidgetKit/ActivityKit, watchOS SwiftUI (no public UIKit), and StoreKit 2 have Swift-only Apple APIs with no C or Objective-C interface. | Compiled with Xcode's `swiftc` only for apps using those features; apps never write Swift. |
| Prebuilt Android Java runtime | `prebuilt-android-*` releases, pinned in `internal/platform/android/runtime/prebuilt.txt` | Android views, IME, WebView, ExoPlayer, and OpenGL ES run in the Android Java host process over pipes. | Rebuilt via `internal/platform/android/runtime/build.sh` and `android-runtime.yml` on `main`; PRs edit Java source only. |
| Prebuilt `libghostty-vt` | `prebuilt-ghostty-*` releases, pinned in `internal/prebuilt/ghostty.txt`, `tools/libghostty` | Ghostty's VT emulator is written in Zig; users do not install Zig or Android NDK. | Rebuilt from a pinned Ghostty commit and SHA-256-verified Zig/NDK archives via `go run ./tools/libghostty`; linked only when an app imports `base/terminal`. |
| Android arm64 `internal/purego` subset | `internal/purego/` | Upstream `ebitengine/purego` v0.11.3 still requires cgo on Android (`ebitengine/purego#572`). | Vendored Apache-2.0 subset importing bionic `libdl.so`/`libc.so` with `CGO_ENABLED=0` (Android API 29+); scoped to `base/terminal/internal/vt`. |

## Measurement-driven exception gate

Any proposal introducing a new cgo dependency, native bridge language (Swift, C/C++, Rust, Zig), IPC daemon, or prebuilt binary **must** include an architectural evaluation satisfying all four gates before approval:

### Gate 1 — Comparative benchmarks and capability evidence

- Provide an apples-to-apples comparison between the Pure Go / `purego` / `syscall` implementation and the proposed native alternative (or document the OS API evidence showing no C, Objective-C, COM, or syscall interface exists).
- Measure at minimum: hot-path latency and allocations (`go tool nsgo test -bench`), steady-state memory overhead, startup impact, and binary-size delta (including verification against `TestMinimalAppLinks`).
- State the concrete threshold that justifies the exception (for example, why runtime IPC complexity, hand-maintained FFI surface area, or missing OS interfaces outweigh the Pure Go default).

### Gate 2 — Safety, compatibility, and supply-chain analysis

- Document memory ownership, pointer/handle lifetimes, thread affinity, signal/panic isolation, and unloading/residency rules (as in [native extensions](native-extensions.md)).
- Specify exact minimum OS/runtime requirements (macOS/iOS version, glibc floor, Windows build, Android API level) and deterministic fallback behavior on targets where the native component is absent (`platform-capabilities.yaml`).
- For prebuilt or third-party binaries: pin exact upstream commit/release tags, verify download archives with SHA-256, include third-party `LICENSE` notices, and prohibit runtime network downloads.

### Gate 3 — Build, cross-compile, and release cost evaluation

- Prove **zero regression** on the default macOS + Xcode + Go build path for apps that do not use the feature.
- Provide a repeatable build command (like `tools/libghostty` or `internal/platform/android/runtime/build.sh`) and specify how CI/release workflows (`check.yml`, `test.yml`, `release-assets.yml`) keep artifacts reproducible and up to date.
- Ensure Go's linker eliminates the native dependency completely for apps that do not import it (`TestMinimalAppLinks`, `internal/moduletest/linked_test.go`).

### Gate 4 — Automated FFI verification

- Ship automated tests covering ABI struct layout, callback table lifetime, GC pinning / `KeepAlive`, and cross-thread stress under `-race` before merging.

## FFI safety checklist for `purego` and `syscall` bindings

Every `purego` or `syscall` binding in NSGo must satisfy these invariants:

1. **Explicit ABI layouts and static assertions.**
   - Mark C-facing Go structs with `_ structs.HostLayout` (for Apple/native structs such as `apple.CGPoint`, `apple.CGSize`, `apple.CGRect`, `apple.NSRange`) or fixed-width integer fields (`uint32`, `uint64`, `int32`, `uintptr`) with zero implicit padding (as in `nativeext`'s `cBytesV1`, `cBufferV1`, `cInvokeV1`, `cHandshakeV1`, `cHostV1`, `cDescriptorV1`).
   - Assert exact `unsafe.Sizeof`, `unsafe.Alignof`, and `unsafe.Offsetof` in automated tests; where a canonical C header exists, cross-check Go offsets against `sizeof`/`offsetof` compiled by the system C compiler (`nativeext/nativeext_desktop_test.go`).
2. **GC pinning and `runtime.KeepAlive`.**
   - Converting a Go pointer (`unsafe.StringData`, `unsafe.SliceData`, `&x`) to `uintptr` for `purego.SyscallN` or `syscall.SyscallN` hides the reference from Go's garbage collector.
   - Always call `runtime.KeepAlive(v)` **after** the foreign call returns for non-reentrant calls (for example `apple.CFString`), and use `runtime.Pinner` whenever foreign code may retain the address across a re-entrant C-to-Go callback or stack growth (for example `nativeext`'s `pinBytes` and `cHostV1` pinner, and `objcblock.New`).
   - Never pass a Go stack pointer converted to `uintptr` into native code that copies or retains it asynchronously (the exact bug `internal/platform/objcblock` prevents vs. `purego`'s temporary stack block).
3. **Bounded callback trampolines and deterministic invalidation.**
   - `purego.NewCallback` and `syscall.NewCallback` draw from finite process-wide trampoline tables. Never allocate a fresh callback per request or per dynamic library load.
   - Use either one fixed process-wide set of static trampolines dispatched through monotonic opaque `uint64` handles (`nativeext.ensureTrampolines`), or ref-counted native block copies keyed in a synchronized map (`internal/platform/objcblock`) whose entries are deleted on last native release.
   - Recover panics at every C-to-Go callback boundary (`recoverCallbackStatus`) so a Go panic never unwinds across foreign frames; reject stale handles deterministically (`StatusInvalidHandle`).
4. **OS thread affinity for thread-local FFI state.**
   - Pair every thread-local native scope with `runtime.LockOSThread()` and `defer runtime.UnlockOSThread()` before entering native code and until teardown finishes.
   - Required for Objective-C autorelease pools (`apple.WithPool` around `objc_autoreleasePoolPush`/`Pop`), main-thread UI/run-loop operations, Windows COM apartments, and OS thread-ID re-entrancy guards (`nativeext.Host.runOnEngineCall`).
5. **Explicit buffer ownership and bounds checks.**
   - Borrowed slices across FFI must be copied before returning if retained on either side (`nativeext.copyForeignBytes`, `apple.GoString`).
   - Bound foreign lengths before constructing `unsafe.Slice` (`maxInvokeBufSize` in `nativeext`) and handle caller-owned output retries (`StatusBufferTooSmall`) deterministically.

## Automated FFI test coverage

Critical `purego` / `syscall` boundaries are covered by automated ABI, callback, GC, and cross-thread lifecycle tests:

| Boundary | Test file | Invariants verified |
| --- | --- | --- |
| Apple `purego` / Objective-C / CoreFoundation | `internal/platform/apple/ffi_lifecycle_test.go` | `CGPoint`/`CGSize`/`CGRect`/`NSRange`/`cfRange` ABI sizes, alignments, offsets, and live ObjC struct-by-value marshaling; `WithPool` OS thread affinity under goroutine churn and panic unwinding; `CFString`/`NSString`/`GoString`/`Retain`/`Release` under aggressive GC; concurrent `objcblock` callbacks inside `WithPool`. |
| Apple Objective-C blocks | `internal/platform/objcblock/block_darwin_test.go` | Native `_Block_copy` heap ownership across `runtime.GC()` + `debug.FreeOSMemory()`, closure release on last native release, Foundation callback invocation, and 8-worker concurrent creation under `SetGCPercent(1)`. |
| `nativeext` desktop C ABI (`purego` / `syscall`) | `nativeext/ffi_abi_test.go`, `nativeext/nativeext_desktop_test.go` | Exact 64-bit struct sizes, alignments, zero implicit padding, and field offsets vs. `nsgo_nativeext.h`; static 6-trampoline stability, panic recovery, and stale-handle rejection; `runtime.Pinner` buffer ownership and retry semantics under `SetGCPercent(1)`; concurrent cross-thread `post_engine`/`invoke_host`/`big_response`/resource-handle lifecycle stress under `-race`. |
