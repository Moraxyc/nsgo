### Fixed

- End a read of an `asset:` file with `fs.ErrClosed` whenever closing the file interrupts it. (#7471 by @houko)
