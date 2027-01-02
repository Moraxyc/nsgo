### Added

- Show settings, forms and long lists as iOS's own table with `ui.FormList` and `ui.Adapt.System`. (#7494 by @houko)
- Give form rows swipe actions, a context menu and a checkmark, and take their icons off the tile. (#7494 by @houko)
- Have a form row's icon follow a state with `SymbolFunc` and `IconColorFunc`. (#7494 by @houko)
- Limit the lines of a form row's detail with `DetailMaxLines`. (#7494 by @houko)
- Show UIKit's activity indicator for `ui.Spinner` on iOS with `ui.Adapt.System`. (#7494 by @houko)
- Build lists of iOS's own rows with `core.SystemList`, and its spinner with `core.SystemSpinner`. (#7494 by @houko)
- Load more as the end of a `core.Scroll` comes near with `OnLoadMore`. (#7494 by @houko)
- Scroll to the row of a `core.Each` by its key with `Ref.RevealKey`. (#7494 by @houko)
- Press the buttons iOS shows for a header's symbols in `nsgotest` and automation. (#7494 by @houko)

### Fixed

- Give a `ui.FormField`'s input a line of its own beside a long title rather than squeeze it. (#7494 by @houko)
