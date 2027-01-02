### Added

- Run `widget.OnAction` for `widget.Button` in Android widgets, starting the app in the background. (#5596 by @oneo-me)

### Fixed

- Stack a `widget.Button`'s children in a column in Android widgets instead of over each other. (#5596 by @oneo-me)
- Keep an Android app started in the background from hanging, and opening blank, after memory pressure. (#5596 by @oneo-me)
