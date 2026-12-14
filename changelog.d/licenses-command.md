### Added

- `nsgo licenses [-target T] [-o FILE] [-overlay DIR] [dir]` writes the app's third-party license notices without building, defaulting to the desktop target `GOOS` and `GOARCH` name for plain `go build` packages (such as Nix): `-o` writes the notices text (standard output by default) and `-overlay` writes `zz_nsgo_notices.go` and `overlay.json` into a directory outside the app package, so `go build -overlay DIR/overlay.json` embeds them in `core.ThirdPartyNotices()` (#4635 by @Moraxyc).
- `nsgo-vendor.yaml` in a directory of hand-copied Go code gives it its own section in the license notices, labeled with the module, version and optional source it was copied from, and applies the license policy to it as to a dependency (#4635 by @Moraxyc).
