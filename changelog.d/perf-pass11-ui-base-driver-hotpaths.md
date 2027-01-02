### Changed

- Reuse find match buffers and pool highlight views in `base/editor` to cut live-find churn. (#7360)
- Avoid per-byte heap escapes in terminal VT stream scanning in `base/terminal/internal/vt`.
- Use a single-pass greedy line wrapper in `internal/driver` `WrapText` when tabs are absent.
- Reduce allocations and CPU time in `base/diff` pairing, `base/plot` dot hits, and `ui` controls.
