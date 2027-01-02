### Fixed

- Step a WGSL loop by its own counter, as in `i += i`, when a constant outside it has the counter's name. (by @houko)
