# Keep internal/driver unexported and separate from nativeext

Decided by: ONEO

## Problem

External Go modules ask to implement custom rendering or platform backends, and desktop apps also load compiled native plugins through `nativeext`. Exposing the mount protocol prematurely or combining custom backends with `nativeext` would lock down an unstable internal surface or distort the plugin ABI.

## Decision

Keep `internal/driver`, `internal/engine`, `internal/backend`, and `internal/testhost` module-private under `internal/` until the mount protocol stabilizes, and keep `nativeext` strictly separate from any future Backend SDK (`nativeext` imports only `core`, verified by `TestLayering` and `TestBackendSDKBoundaryDecoupledFromNativeExt`).

Opening a public `experimental` Backend SDK package requires all five prerequisites in [Backend SDK](../architecture/backend-sdk.md): two minor releases of stable `ProtocolDomain` boundaries with capability-profile negotiation, zero `internal/` type leakage, a minimal Go interface blueprint, an external headless reference module passing all six `nsgotest.RunBackendContract` suites, and zero binary-size regression in `TestMinimalAppLinks`.

## Alternatives considered

- **Export `internal/driver` directly now.** Unblocks third-party backends immediately, but freezes over 130 `MountItem` kinds, feature-enabler interfaces, and engine scheduling details across 12 first-party targets while they are still evolving.
- **Route custom backends through `nativeext`'s C ABI.** Reuses an existing public `experimental` boundary, but forces pure-Go backends through opaque byte buffers and desktop-only dynamic loading, and couples app plugins to view-tree churn.

## Consequences

- First-party backends and the mount protocol can refactor freely, while `nativeext` remains a small, language-independent desktop C ABI.
- External modules cannot register custom rendering backends until the five prerequisites are met.
- Reopen once all five prerequisites in [Backend SDK](../architecture/backend-sdk.md) hold.
