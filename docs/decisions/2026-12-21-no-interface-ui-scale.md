# Do not add global UI scaling

Decided by: ONEO

## Problem

NSH and some embedding hosts expose a global interface zoom (`set_ui_scale`, `uiScale`, scaling the whole view tree and insets by 0.5–3×). Apps and host integrations periodically ask for a matching global UI scale API in NSGo.

## Decision

Do not add global UI scaling to apps or embedding hosts. Every app lays out in its own logical points so native controls and window chrome stay true to platform metrics; text scales independently through the system's or host's `SetFontScale` ([Embedding](../architecture/embedding.md)).

## Alternatives considered

- **Port NSH's `set_ui_scale` across all backends and embedding hosts.** Enables arbitrary whole-UI zoom in hosts, but distorts native system controls and chrome, complicates hit-testing and pixel alignment across 12 backends, and duplicates OS display scaling.

## Consequences

- Layout coordinates, native controls, and window chrome stay in one consistent logical-point space on every target and embedded host.
- Hosts or apps that want to magnify non-text UI geometry must scale their own layout dimensions or rely on OS display scaling rather than a single zoom multiplier.
- Reopen if OS accessibility guidelines or major embedding hosts introduce requirements that `SetFontScale` and system display scaling cannot satisfy.
