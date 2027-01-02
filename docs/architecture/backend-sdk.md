# Backend SDK boundary

All platform backends, the mount protocol (`internal/driver`), the engine (`internal/engine`), and backend selection (`internal/backend`) currently live under `internal/` ([package layers](layers.md)). This document records the near-term maintenance boundary for third-party rendering backends, explains why the backend boundary stays strictly separate from `nativeext`, and defines the concrete prerequisites and interface blueprint required before opening a public `experimental` Backend SDK package ([#3769](https://github.com/nsgo-dev/nsgo/issues/3769)).

## Decision: near-term maintenance boundary

**Third-party rendering backends remain out of scope for direct `internal/driver` exposure while the internal mount protocol stabilizes** ([decision note](../decisions/2026-12-11-internal-backend-sdk-boundary.md)).

- External Go modules cannot import `internal/driver`, `internal/engine`, `internal/backend`, or `internal/testhost` (enforced by Go's `internal/` rules and `internal/moduletest/layering_test.go`).
- Exposing `internal/driver` now would freeze an evolving surface of 130+ `MountItem` kinds, enabler interfaces, and scheduling details across 12 first-party targets.
- Instead, NSGo stabilizes the internal contract in three stages:
  1. **Capability matrix and contract suite** ([`platform-capabilities.yaml`](../../platform-capabilities.yaml), [platform capabilities](platform-capabilities.md), `nsgotest.RunBackendContract`, [#3760](https://github.com/nsgo-dev/nsgo/issues/3760)): 14 domains and reusable cross-backend tests.
  2. **Protocol domains and validation** (`driver.ProtocolDomain`, `ValidateBatch`/`ValidateItem`, [#3763](https://github.com/nsgo-dev/nsgo/issues/3763)): partitions `MountItem` into `DomainRender`, `DomainInput`, `DomainSurface`, and `DomainService`.
  3. **API stability tiers and diff gating** ([`api-stability.yaml`](../../api-stability.yaml), [API stability](api-stability.md), `tools/apidiff`, [#3761](https://github.com/nsgo-dev/nsgo/issues/3761)): defines the `experimental` tier required for any future Backend SDK.

## Strict separation from `nativeext`

Desktop native extensions (`nativeext`, [native extensions](native-extensions.md)) and a Backend SDK solve fundamentally different problems and must remain strictly separate contracts:

| Dimension | `nativeext` (app-level native extensions) | Backend SDK (rendering & platform backends) |
| --- | --- | --- |
| Purpose | Load compiled app plugins (C, C++, Rust, Zig, Swift, Go `c-shared`) into a desktop NSGo app | Implement a custom windowing, embedded rendering, or headless platform backend for `core` |
| Boundary & ABI | Versioned `CGO_ENABLED=0` C ABI (`nsgo_nativeext_entry_v1`, `nativeext/include/nsgo_nativeext.h`) | Go package interfaces (no C ABI required for pure-Go backends) |
| Stability tier | `experimental` (`api-stability.yaml`) | Not yet exported; future `experimental` Go package once prerequisites pass |
| Allowed NSGo imports | `core` only (`Scope.Post`, `Scope.Cleanup`, `Scope.Disposed`) | Dedicated public SDK types only; zero `internal/` imports for external modules |
| Target scope | Desktop only (`macos`, `windows`, `linux`); returns `ErrUnsupported` elsewhere | Portable across any Go target (headless, embedded, custom OS, terminal, or renderer) |
| Relationship to view tree | Schedules host services and engine tasks; never mounts views or owns layout/text/frames | Owns the main thread, native view tree or framebuffer, text metrics, frame clock, and input dispatch |

Keeping `nativeext` decoupled from `internal/driver`, `internal/engine`, and `internal/backend` guarantees that:

- `nativeext`'s C ABI stays small, language-independent, and insulated from view-tree and protocol churn.
- Backend SDK interfaces can evolve idiomatically in Go with typed domain commands, `TextEngine` hooks, and frame-pacing semantics without being forced through opaque byte buffers or desktop-only dynamic loading.

This separation is verified continuously by `internal/moduletest/layering_test.go` (`nativeext` may import only `core`) and `nsgotest/backend_sdk_boundary_test.go` (`TestBackendSDKBoundaryDecoupledFromNativeExt`).

## Prerequisites for opening an `experimental` Backend SDK

Before exposing a public `experimental` Backend SDK package (candidate import path: `github.com/nsgo-dev/nsgo/backend` or `github.com/nsgo-dev/nsgo/driver`, classified `experimental` in `api-stability.yaml` with an `Experimental:` package doc marker), all five prerequisites below must hold:

1. **P1 — Protocol domain stabilization.**
   The four `driver.ProtocolDomain` boundaries settle across at least two minor releases without core structural breaks, and optional domains negotiate via capability profiles.
2. **P2 — Narrow public contract without `internal/` leakage.**
   The exported SDK defines public command, event, capability, and text types with no `internal/` types in exported signatures; `TestPublicAPINamesNoInternalType` and `TestLayering` stay green.
3. **P3 — Minimal interface blueprint.**
   A custom backend implements only the core runtime responsibilities currently represented by `engine.Platform`, `driver.TextEngine`, and `driver.Event`:
   - **Capabilities**: declares supported domains and `core.Environment` flags aligned with `platform-capabilities.yaml` so `core` gates unsupported services deterministically upfront.
   - **Surface & Batch Mounter**: receives ordered, validated batches for the domains the backend opted into (`Mount(batch)` on the engine goroutine, applied non-blockingly on the backend's UI/render thread), respecting `NodeID` lifecycle and reuse rules.
   - **Event Sink**: delivers ordered pointer, touch, keyboard, focus, scroll, resize, and accessibility action events back to the engine (`Dispatch(event)`).
   - **Text Engine**: prepares and measures attributed text layouts on the engine goroutine, or delegates explicitly to `core.ApproxTextEngine` for headless/fixed-grid backends.
   - **Frame Clock**: services `RequestFrame()` without blocking the engine goroutine and delivers monotonic frame timestamps back to the engine.
   - **Registration Hook**: an explicit entry-point option (for example `nsgo.RunWithBackend(...)` or an `experimental` runner in the SDK package) that binds a custom backend without touching `nativeext.Host` or global build-tag backend selection.
4. **P4 — External reference backend conformance.**
   A standalone external Go module (its own `go.mod`, zero `internal/` imports) implements a minimal headless reference backend against the SDK package and passes all six suites of `nsgotest.RunBackendContract`:
   - `LifecycleAndDisposal`
   - `ClippingAndHitTesting`
   - `FocusAndUnmount`
   - `GesturesAndInput`
   - `AccessibilityParity`
   - `DeterministicFallbacks`
5. **P5 — Zero link-size regression for first-party apps.**
   Built-in-backend apps pay no binary-size or init cost when the experimental SDK is not imported (`TestMinimalAppLinks` stays green across all targets).

## Current boundary verification

While the SDK remains unexported, two automated test suites guard the boundary and keep the future contract exercisable through public APIs:

- `nsgotest/backend_sdk_boundary_test.go`:
  - `TestBackendSDKMinimalReferencePassesContract` exercises a restricted headless profile (`ManualClock`, `core.Host`, `NoGPU`) through `nsgotest.RunBackendContract` using only public packages.
  - `TestBackendSDKBoundaryDecoupledFromNativeExt` verifies that `nativeext` never imports `internal/driver`, `internal/engine`, `internal/backend`, `internal/testhost`, or `internal/platform/...`.
- `internal/moduletest` (`TestLayering`, `TestPublicAPINamesNoInternalType`, `TestPlatformCapabilitiesMatrix`) enforces package isolation and capability completeness on every target.
