### Added

- Add `OnOverLimit` to the pickers' options to hear how many items the user chose past the limit. (#7686 by @oneo-me)

### Changed

- Let `PickImages` take a `Limit` above 100, which stays its default. (#7686 by @oneo-me)

### Fixed

- Give apps every file, media item and folder the user picks instead of dropping those past 100. (#7686 by @oneo-me)
- Answer large image picks on Windows, which came back empty when the file names were too long together. (#7686 by @oneo-me)
