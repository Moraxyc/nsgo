### Added

- Play animated PNG, GIF and WebP cursors of `Style.CursorImage` on desktops and the web (#5126 by @oneo-me)
- Add `core.CustomCursor.Image3x` for 3x displays (#5126 by @oneo-me)

### Changed

- Breaking: Replace `nsgotest.ActiveCursor.Is2x` with `Density`, 1 to 3 (#5126 by @oneo-me)

### Fixed

- Show `Image2x` and `@2x` custom cursors at their size on Wayland, not at twice it (#7658 by @oneo-me)
