### Added

- Report winget, Scoop, MSIX and Homebrew cask installs in `updater.Origin`. (#5680 by @oneo-me)

### Changed

- Leave copies installed by Scoop, MSIX or winget portable packages to their package manager by default. (#5680 by @oneo-me)
- Pass `/WINGET` in generated winget manifests so the updater can name winget. (#5680 by @oneo-me)
