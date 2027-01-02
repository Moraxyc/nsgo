---
title: The codebase
description: Where each part of NSGo lives, and the documents that explain why.
group: Contributing
order: 111
---

NSGo is one Go module. Apps import its packages from the top; each platform's backend sits at the bottom and turns changes into native views.

## Packages

| Package | What it holds |
| --- | --- |
| `nsgo` (the root) | `nsgo.Run` and `nsgo.NewView` |
| `core` | The app's API: elements, styles, signals and services; layout and text |
| `base` | Unstyled components |
| `ui` | `base`'s components with a look |
| `mobile`, `desktop` | What only phones or only desktops have |
| `nsgotest` | Tests that act as a user |
| `internal/engine`, `internal/driver`, `internal/layout` | The engine, the mount protocol and layout |
| `internal/platform/<target>` | One target's backend |
| `cmd/nsgo` | The `nsgo` tool |
| `examples/` | The gallery and other apps |

Packages import only downward; `internal/moduletest/layering_test.go` checks it. Every public library package's stability tier (`stable` or `experimental`) is declared in [`api-stability.yaml`](https://github.com/nsgo-dev/nsgo/blob/main/api-stability.yaml) ([API stability](https://github.com/nsgo-dev/nsgo/blob/main/docs/architecture/api-stability.md)).

## Design documents

[ARCHITECTURE.md](https://github.com/nsgo-dev/nsgo/blob/main/ARCHITECTURE.md) maps the packages, threads and data flow, and lists the subjects in `docs/architecture/`. Costly settled choices and rejected alternatives live in `docs/decisions/`. Read the relevant subject and decisions before changing code.

[AGENTS.md](https://github.com/nsgo-dev/nsgo/blob/main/AGENTS.md) holds the rules every change follows. The main ones:

- Each API has one home: `core`, `base`, `ui`, `mobile` or `desktop`.
- `base` has no look; a `ui` component is its `base` form with one.
- Nothing changes by device on its own in `core` or `base`.
- Native views, the same on every platform: what one has, others imitate.
- No hand-written C, and only macOS, Xcode and Go to build.

What is missing is tracked in [GitHub issues](https://github.com/nsgo-dev/nsgo/issues).
