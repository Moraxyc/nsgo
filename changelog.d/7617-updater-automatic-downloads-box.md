### Fixed

- Show the update window's automatic downloads checkbox only while automatic checks are on. (#7617 by @houko)
- Link no `core` into programs that use `updater/updatehttp` with `updater/component`. (#7618 by @houko)

### Removed

- Breaking: Remove `core.SetUpdaterHTTP` in favor of `updater/updatehttp.Use`. (#7618 by @houko)
