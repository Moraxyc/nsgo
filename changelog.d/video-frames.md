### Added

- `core.ExtractVideoFrame`, which decodes a still frame of a local video with the platform's own decoder (AVFoundation, GStreamer, Media Foundation or MediaMetadataRetriever), upright, sized by `VideoFrameOptions.MaxEdge` and with the video's display size and length; other targets return `core.ErrVideoFrameUnsupported`
