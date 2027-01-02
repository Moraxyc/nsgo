### Added

- Let the pointer through transparent pixels of images and videos on Linux with `HitTestAlpha`. (#5660 by @oneo-me)
- Support `HitTestAlpha` on Windows videos and on turned videos on macOS. (#5660 by @oneo-me)

### Fixed

- Show videos opened paused on Linux without the GTK 4 GStreamer plug-in. (#7726 by @oneo-me)
- Keep the pointer passing through a decorated window on Linux after its title changes. (#7726 by @oneo-me)
- End a view's hover on macOS when a pass-through window lets the pointer go. (#7726 by @oneo-me)
