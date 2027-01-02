### Added

- Download the pinned files of chosen targets for offline builds with `nsgo fetch -download` (#5122 by @oneo-me)
- List the pinned files of embedded frameworks and libraries with `nsgo fetch -embed` (#5122 by @oneo-me)
- Download the tool's pinned files from a mirror set in `NSGO_DOWNLOADS_URL` (#5122 by @oneo-me)

### Changed

- Download the terminal's library and the Android runtime on first use, for the targets being built only (#5122 by @oneo-me)
- Breaking: Build apps that use the terminal with `nsgo`, as `go build` no longer embeds its library (#5122 by @oneo-me)
