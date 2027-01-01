### Changed

- Optimize WGSL AST parsing, local scope lookup, lazy builtin instantiation, and uniformity analysis.
- Stream struct, binding, and storage helpers directly in `internal/shaderir/{hlsl,msl,glsl}` without `fmt.Sprintf`.
