### Changed

- Use precomputed lookup tables for software-GPU sRGB conversions to remove per-pixel math.Pow overhead.
- Serialize rich-editor documents with stdlib encoding/json instead of a custom JSON encoder.
- Reduce CPU and memory overhead across reactive styles, Tailwind classes, canvas damage, UI widgets, and DevTools.
