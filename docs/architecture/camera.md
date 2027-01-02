# Camera frame streaming

Package `camera` (`Experimental` in [`api-stability.yaml`](../../api-stability.yaml) and [`support-tiers.yaml`](../../support-tiers.yaml)) lists video capture devices and streams real-time raw camera frames (`NV12`, `I420`, `BGRA`, `RGBA`) across Tier 1 targets without hand-written C or cgo.

## Package boundary

`camera` stands beside `microphone` and `screencapture` ([package layers](layers.md)): it imports `core` (for `Scope.Post`, `Scope.Cleanup` and `Scope.Disposed`), `internal/driver` (for Android's binary camera bridge and `nsgotest`'s per-app fake), `internal/platform/objcblock` and `internal/platform/privacy` (for Apple TCC usage declarations and camera authorization).

Device IDs (`camera.DeviceID`) match `core.CameraDevice.ID` on platforms that expose both (for example, `AVCaptureDevice.uniqueID` on macOS and iOS) so `core.CameraPreview` and `camera.Frames` address the same hardware cleanly.

## Platform backends

| Target | Mechanism | Permissions & shutdown |
| --- | --- | --- |
| macOS, iOS (`darwin && !(ios && nsgowatch)`) | `AVCaptureSession` + `AVCaptureVideoDataOutput` via `purego`/ObjC, serial GCD queue, `alwaysDiscardsLateVideoFrames = true` | Checks `NSCameraUsageDescription` via `privacy.DeclaresUsage` and `driver.PermissionCamera` via `privacy.Status`/`Request`; observes session runtime errors, interruptions and device disconnect; returns `ErrUnsupported` at runtime on tvOS |
| Windows (`windows`) | Media Foundation `MFEnumDeviceSources` + `IMFSourceReader` (`MF_SOURCE_READER_ENABLE_VIDEO_PROCESSING`) via `syscall`/COM | Checks Windows Camera consent store (`ConsentStore\webcam`); maps `E_ACCESSDENIED` to `ErrDenied` and device invalidation/EOS to `ErrInterrupted` |
| Linux (`linux && !android`) | XDG `org.freedesktop.portal.Camera` (`IsCameraPresent`, `AccessCamera`, `OpenPipeWireRemote`) + GStreamer `pipewiresrc`, or V4L2 (`VIDIOC_QUERYCAP`) + `v4l2src` via `purego` | Maps portal refusal to `ErrDenied`, GStreamer bus error/EOS to `ErrInterrupted`, and tears down pipeline and PipeWire fd on stop |
| Android (`android || nsgoandroidhost`) | `Camera2` (`CameraManager`, `CameraDevice`, `CameraCaptureSession`) + `ImageReader` (`YUV_420_888`) in `CameraStream.java` over `EXT_CAMERA` (26) / `CAMERA_REPORT` (52) | Checks manifest `CAMERA` permission and runtime permission request (`0x6e80`, `PermissionPrompts.java`), refused at once without an activity; streams belong to the engine and go on without a view; uses `acquireLatestImage()` plus a bounded 2-frame in-flight credit window (`BoundedFrameGate`) and latest-frame overwrite slot on Java and a bounded 2-frame drop-oldest queue on Go so slow callbacks never stall the pipe |
| Web (`js && wasm && !nsgominiprogram && !nsgoharmony`) | `navigator.mediaDevices.getUserMedia` + `MediaStreamTrackProcessor` (`VideoFrame.copyTo`), falling back to offscreen `<video>` + `OffscreenCanvas`/`<canvas>` | Maps `NotAllowedError`/`SecurityError` to `ErrDenied`, `NotFoundError` to `ErrNotFound`, track `"ended"` to `ErrInterrupted`, and releases all `js.Func` callbacks and tracks on stop |
| tvOS, watchOS, TUI, mini programs, mini games, HarmonyOS | Stub (`camera_other.go`, plus runtime tvOS check in `camera_apple.go`) | `Supported() == false`, `ErrUnsupported` |

## Headless testing

`nsgotest` binds a per-app fake camera host to each app's root scope via `driver.BindCamera`, keeping parallel tests isolated. Tests drive it with `SetCameraSupported`, `SetCameraDenied` (or `app.Permissions[core.PermissionCamera]`), `SetCameraDevices`, `EmitCameraFrame`, `InterruptCamera`, `CameraStreaming`, `CameraOptions`, and `CameraSelectedDevice`.
