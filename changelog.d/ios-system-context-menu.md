### Added

- Take iOS's own context menu for any trigger with `IOS` on `base.ContextMenu`. (#7493 by @houko)
- Tell where iOS's context menu opens with `core.SystemContextMenuAvailable`. (#7493 by @houko)
- Say in `nsgotest.MenuItem` whether a system menu's item is `Destructive`. (#7493 by @houko)

### Changed

- Open iOS's own context menu for `ui.ContextMenu` under `ui.Adapt.System`. (#7493 by @houko)

### Fixed

- Open menus with icons on iOS in an app that has drawn nothing yet instead of crashing. (#7493 by @houko)
- Run what is chosen from an open iOS menu after its view reads the same items again. (#7493 by @houko)
- Lift a rounded view with a context menu on iOS without square corners. (#7493 by @houko)
