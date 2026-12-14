### Added

- `single_instance: strict` in `nsgo.yaml`, for an app whose data two of its processes must never share: on macOS, Windows and Linux its dev builds also claim the single-instance lock and quit beside a running copy instead of handing it their launch, a lock the app cannot take keeps it from starting, and `nsgo dev` stops the old process before a reload starts the new one (#4648 by @Moraxyc).
