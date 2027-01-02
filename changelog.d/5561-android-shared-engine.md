### Added

- Show an Activity and a foreground service sharing one engine in `examples/embed-android`. (#5561 by @oneo-me)

### Fixed

- Release a destroyed Android Activity at once while its `NsgoEngine` runs on. (#5561 by @oneo-me)
- Follow Android's network and DNS changes once another view, or none, shows a running engine. (#5561 by @oneo-me)
