### Changed

- Draw 3D scenes several times faster in headless tests and on the software GPU, with the same pixels (#7466 by @houko)

### Fixed

- Add and subtract every entry of a matrix in shaders on the software GPU, not only the first (#7466 by @houko)
- Shift an `i32` by a `u32`, and take `abs` and `sign` of integers, in shaders on the software GPU (#7466 by @houko)
