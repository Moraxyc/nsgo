# Expose reactive props as X and XFunc twins

Decided by: ONEO

## Problem

Component properties in Go must accept both static values and reactive signal readers. Because Go has neither implicit conversions nor sum types, unifying static and dynamic values into one field type forces wrapper syntax or heap allocations onto callers.

## Decision

Keep the twin-field convention (`X T` beside `XFunc func() T`) across `core`, `base`, `ui`, `mobile`, `desktop`, and `web`. Composable pairs (`Style`, `*Class`, `Uniforms`) merge `XFunc` over `X`; replacing pairs reject setting both at mount via `Tree.checkTwins`, and `TestFuncFieldsBindTheirValue` enforces complete text twins ([reactive props](../architecture/reactive-props.md)).

## Alternatives considered

- **`Value[T]` wrapper struct.** Prevents conflicts at compile time, but 78.0% of call sites in `examples/` (70.5–71.0% in `ui/` and `base/`) are static and would need `core.Const(...)`, while 52.7% of twins compose both halves. Static mounts slowed from 14.2 µs to 23.7 µs.
- **`Prop[T]` interface.** Passes `*Signal[T]` directly without `.Get`, but still requires `Const(...)` for static literals and adds 3 heap boxes per element (401 vs 101 allocs per 100 static `Text` nodes; 105.2 µs / 301 allocs vs 14.2 µs / 1 alloc on bind).
- **Functional options or fluent builders.** Drops Go struct literals and multiplies symbols across 170 types. Options took 130.1 µs / 360.2 KB / 201 allocs per 100 static nodes (vs 58.6 µs / 181.0 KB / 101 allocs); value builders copy 1,720 B per call.
- **Code-generated setters or wrappers.** Adds build tooling without removing Go's lack of implicit conversions, yielding the same ergonomic penalty.

## Consequences

- Static call sites stay plain Go values with minimal allocations and 0 B/op steady-state signal ticks, and `Style` + `StyleFunc` compose naturally.
- Struct definitions carry two fields per reactive prop, and setting both halves of a replacing pair is caught at mount time rather than compile time.
- Reopen if Go introduces sum types or implicit conversions that eliminate wrapper boilerplate without adding heap allocations.
