### Added

- Add `desktop.CanWatchIdle`, and have `desktop.WatchIdle` work on sway, Hyprland and other Wayland compositors. (#5666 by @oneo-me)
- Read a Flatpak's launch at login from the system where its permissions show the autostart folder. (#5666 by @oneo-me)

### Changed

- Run `OnQuitRequest` as a forced quit and `OnQuit` when Linux sends the app SIGTERM. (#5666 by @oneo-me)

### Fixed

- Let the user choose another destination when `SaveOptions.Accept` refuses one in Linux's portal dialog. (#5666 by @oneo-me)
- Run `OnQuitRequest` at logout and shutdown on Linux desktops whose portal does not report them. (#5666 by @oneo-me)
