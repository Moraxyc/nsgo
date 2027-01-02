# Break pre-1.0 APIs for simplicity and forward pure renames with go:fix inline

Decided by: ONEO

## Problem

While NSGo is pre-1.0 (`v0.x.y`), keeping legacy fields or duplicate ways to configure components accumulates permanent API debt. At the same time, breaking every symbol rename immediately forces mechanical edits across downstream apps.

## Decision

Prioritize one clean, concise API over backwards compatibility in `v0.x.y`. Break `stable` public APIs in minor releases whenever that simplifies the design, recording each break with `Breaking:` under `### Changed` or `### Removed` in `changelog.d/` (`tools/apidiff` enforces this gate).

For pure renames or moves that `//go:fix inline` can forward—a single-call function or method passing its receiver and arguments unchanged, a constant, or a type alias—keep the old symbol for one minor release with `Deprecated:` and `//go:fix inline` under `### Deprecated`, then remove it as a `Breaking:` change in the next minor release. Struct fields, signature or behavior changes, and removals without a replacement break directly ([API stability](../architecture/api-stability.md#renames-and-moves)).

## Alternatives considered

- **Guarantee strict compatibility during `v0.x.y`.** Prevents upgrade edits for early adopters, but freezes early design mistakes and forces parallel fields for every cleanup before `v1.0.0`.
- **Break pure renames immediately without forwarding.** Simplifies release cleanup by one minor cycle, but imposes avoidable manual edits on callers when Go's built-in `go fix` can migrate them automatically.
- **Maintain custom AST migration tools.** Could rewrite struct fields too, but adds a separate tool to build, test, and distribute instead of using standard `go fix`.

## Consequences

- Public APIs stay minimal without parallel legacy fields, while pure renames migrate with a single `go fix` command.
- Maintainers track one-minor removal windows and `internal/moduletest/gofix_test.go` verifies that every exported `//go:fix inline` declaration stays inlineable.
- Reopen at `v1.0.0`, when `stable` packages switch to strict SemVer 2.0.0 with a minimum two-minor and 90-day deprecation window.
