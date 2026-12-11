### Changed

- Decode images on Linux with the system's glycin where it is installed, keeping their pixels outside Go's heap, upright by their EXIF orientation and in sRGB, reading AVIF, HEIF, JPEG XL and TIFF too, and fall back to the built-in decoders without it or with `NSGO_GLYCIN=0`; draw image views as textures GSK scales, tints and keeps on the GPU
- Show a picture at once on Linux when its view mounts again, as a list's rows do while it scrolls, or when another view shows the same picture, from decodes kept within the image cache's budget (`SetImageCacheLimit`), which only decodes no view shows count against
