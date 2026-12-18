### Added

- `nsgo package [-target T] -from DIR [-o FILE] [-exe NAME] [-icon FILE] [-uninstaller-icon FILE] [-publisher P] [dir]` packages an already-built application directory into a Windows per-user setup installer without rebuilding the app, and honors `SOURCE_DATE_EPOCH` for deterministic ZIP payloads (@Moraxyc).
