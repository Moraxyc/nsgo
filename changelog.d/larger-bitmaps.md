### Changed

- Decode still images of up to 12032 × 9024 pixels, which a 108-megapixel photo fits, in place of `1 << 26`, in image views and through `core.DecodeImage` and `core.DecodeImageFile` (by @Moraxyc).
