### Changed

- Speed up canvas shadow blur/dithering and gradient rendering with lower allocations in canvasdither.
- Speed up WAV frame decoding/resampling and stereo mixer rendering in audio/sequence.
- Speed up HCT gamut bisection, animated WebP/APNG decoding, and pixel unpremultiply/tint/mipmap passes.
- Reduce allocations and CPU time in fontfile, textruns, viewtree, icumsg, and i18n hot paths.
