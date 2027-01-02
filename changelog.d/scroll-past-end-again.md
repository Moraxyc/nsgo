### Fixed

- Keep a scroll view's content on screen when `Ref.ScrollTo` asks for a position past its end, or its start, again. (#7526 by @houko)
- Report where a scroll view is after every `Ref.ScrollTo` on every platform, also when it did not move. (#7526 by @houko)
