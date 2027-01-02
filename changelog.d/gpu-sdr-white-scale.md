### Added

- Add `gpu.Device.SurfaceSDRWhiteScale` and `OnSDRWhiteScaleChange` for SDR white in extended linear surfaces. (#5459 by @oneo-me)
- Simulate SDR white with `nsgotest.GPUSDRWhiteScale` and `SoftwareRendererConfig.SDRWhiteScale`. (#5459 by @oneo-me)

### Fixed

- Keep GPU views on Wayland in sRGB, as an HDR color space recolored the whole window. (#5459, #7663 by @oneo-me)
- Stop reporting sRGB Wayland displays as HDR. (#5459 by @oneo-me)
