### Fixed

- Report a shader loop's step that overflows its counter's type when the shader compiles, not in the driver. (#7671 by @houko)
- Compile WGSL pipelines whose loop counts a `u32` down or uses the least `i32`. (#7671 by @houko)
