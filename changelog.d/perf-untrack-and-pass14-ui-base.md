### Changed

- Avoid per-read `runtime.Stack` ownership checks inside `Scope.Untrack` under instrumented builds. (#7369)
- Double-buffer decoration and diagnostic stores and cache rope lookups in `base/editor` `setMarks`.
- Reuse inline scratch buffers and stream output in `base/richeditor` `WriteMarkdown`.
- Optimize barycenter ordering, crossing counts, and track assignment in `base/flow`.
- Reuse inline tokenization and delimiter buffers in `base/textview` and pool `ui.Tree` walk items.
