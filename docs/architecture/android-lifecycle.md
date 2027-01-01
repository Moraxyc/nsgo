# Android engine and view lifetime

This document is the design for issue #12. It is a dependency for Android recording, floating windows and push delivery. `NsgoEngine` owns the Go process, pipes, startup protocol handshake, per-surface text caches, opt-in native state checkpoint store, and releasable surface registry without retaining any detached `NsgoView` or `Activity`. Multiple independent `NsgoView` surfaces can attach to one running engine via `SurfaceAttach`, and a recreated Activity's fresh `NsgoView` can take over a detached surface with a monotonically increasing 64-bit generation fence. Remaining follow-up work ([#5561](https://github.com/nsgo-dev/nsgo/issues/5561)) includes a dedicated standalone multi-Activity embedding example app, physical-device foreground-service verification, and empirical IPC vs optional JNI/in-process transport benchmarks.

## Ownership

The completed design will give the Android face two independent owners:

```text
Application or foreground service
                │
          NsgoEngine
       process, pipes, host
          │            │
     NsgoView A    NsgoView B
   Activity surface  another surface
```

`NsgoEngine` owns the Go process, its standard-input and standard-output pipes, the reader and writer threads, the startup protocol handshake and negotiated feature bitmap, the process data and cache directories, the per-surface text caches, the opt-in native state checkpoint store (`NativeStateStore`), the process-wide message handler (`ProcessHandler`), and the releasable registry of attached surfaces. It is created with an application context and keeps no `Activity`, `Window`, `View` or other UI object once a view detaches. An application or service calls `destroy` explicitly; an Activity being recreated or finished does not destroy the engine.

`NsgoView` owns one Android surface: its mounted nodes and their drawn text, image decoders, embedded native components, input listeners, insets and window callbacks. It attaches to an engine while its Activity is visible and detaches before the Activity releases it, checkpointing any opted-in native view state into `NsgoEngine`, releasing its native children and UI callbacks, and removing itself from `NsgoEngine`'s surface registry so the destroyed Activity can be garbage-collected while the engine and app graph keep running.

When `NsgoView.attachToEngine(engine)` is called on a running engine: if surface `0` is currently detached, the new view takes over surface `0` with a strictly higher 64-bit generation assigned by `NsgoEngine` and receives a full remount of the live Go graph; if surface `0` is already occupied by another live view, `NsgoEngine` allocates a disjoint client surface ID (`>= 0x40000000`) and opens an independent `SurfaceScene` tree sharing Go signals and storage. `attachToEngine(engine, surfaceId)` targets a specific surface ID explicitly (for example, reattaching a recreated Activity's view to its prior surface), and `destroySurface()` permanently ends a secondary surface without affecting sibling surfaces or the engine. Components do not run again on remount: signals, node IDs, input values, focus, scroll offsets, zoom, drawings and native component props survive. Embedded `core.WebView` and `core.Video` nodes default to recreating from their app configuration, and may opt in via `PreserveState: true` to checkpoint/restore non-sensitive navigation history (excluding `Incognito` views and form data) or playback position, rate and play state across detach/reattach with clean fallback to `Source` if restoration is declined or fails. Hosts can also disable checkpointing process-wide with `NsgoEngine.setStateCheckpointingEnabled(false)`. A standalone Activity still reuses its view if an overlay, background location stream or [active recording](android-recording.md#android-runtime) kept it running through the previous Activity's destruction, or if the system relaunched the Activity for a change its manifest cannot take, as new dynamic colors from a wallpaper are (`CONFIG_ASSETS_PATHS`).

## State machines

The engine has these transitions:

```text
New ──start──▶ Running ──last detach──▶ Background
                 │                         │
                 └────destroy──────────────┘
                 │                         │
                 └────process exit──────▶ Failed
```

`Background` means that no surface is attached. It does not promise that Android will keep the process alive. A host that needs work while no Activity is visible must own a foreground service, declare the matching service type and keep its `NsgoEngine` there. The engine does not silently create a service. Detaching removes all strong references to the detached `NsgoView` and its `Activity` (including from the stderr logger thread) so destroyed Activities are garbage-collected while the engine continues running.

Each view has an attach token and these transitions:

```text
Detached ──attach──▶ Attached ──detach──▶ Detached
```

Attach sends the surface's size, density, insets, appearance, locale and font scale before the first batch. Detach sends a surface-detach command, cancels pending UI work and destroys only that surface's native children. Reattach sends a fresh environment and resize; the Go engine rebuilds or reconciles that tree without resetting process-wide signals, storage or host state.

`destroy` is idempotent. It marks the engine closed, rejects new writes, detaches every surface, closes the pipes, waits (with a bounded timeout, escalating to `destroyForcibly`) for the child process to exit, and releases the reader and writer resources. Standalone `NsgoActivity` uses `launchMode="singleTask"` and serializes startup and teardown per `NSGO_DATA_DIR` with `BackgroundRefreshService` so a replaced process exits before another starts on the same data directory, while embedded hosts may still run multiple `NsgoEngine` instances concurrently. `singleTask` costs what Android does on any re-entry into the task, the launcher icon's included: it finishes every activity above `NsgoActivity`, so a permission dialog, document picker, camera capture or sign-in Custom Tab left open returns a cancelled result. Under `single_instance: strict` the new process retries the lock for up to 3 seconds, outlasting a forcibly killed predecessor the system has not yet reaped. A process that exits by itself marks the engine failed and notifies each attached view; it is never restarted implicitly, because a service must decide whether and when to recover it.

In the first stage an engine starts its process once. When the process ends, by `destroy` or by itself, the reader tells the view after the last message, and the view gives back to the system and releases its native children, network callback and decoders. A host learns of a failure from `isAlive`; `attachToEngine` refuses an ended engine, and the host makes a new engine and a new view.

## Protocol changes

The pipe protocol (v2, with backward-compatible v1 degradation) implements:

- a startup `ENGINE_HANDSHAKE` / `EXT_ENGINE_HANDSHAKE` exchange carrying protocol version, minimum supported version, unique engine ID and 64-bit feature bitmap (`FEAT_EXTENDED_MESSAGES`, `FEAT_BULK_TRANSFER`, `FEAT_MULTI_SURFACE`, `FEAT_GENERATION_FENCING`, `FEAT_PROCESS_CHANNEL`, `FEAT_NATIVE_CHECKPOINT`), with deterministic rejection diagnostics on incompatible versions and graceful v1 degradation when `minSupportedVersion <= 1`;
- `SURFACE_ATTACH`, `SURFACE_DETACH` and `SURFACE_RESYNC` on any surface ID (`0` for the primary surface, `>= 0x40000000` for independent client-attached surfaces, `1..0x3fffffff` for Go-opened overlays), paired with `EXT_SURFACE_RESET` and per-surface monotonic 64-bit generations owned by `NsgoEngine`;
- 64-bit generation tagging on surface `EVENT` frames so Go's `surfaceFence` drops late events from superseded generations or detached views;
- event numbers and view subscription masks translated at the pipe boundary for pre-handshake runtimes whose environment ends before the fifth capability byte (0.5). Both 0.5 and 0.6 speak v1, but 0.5 sends `18` for back where 0.6 sends it for an error. The byte's presence distinguishes the two releases without guessing from a particular event;
- surface-scoped frame routing in `NsgoEngine` (pairing `PIXEL_FRAME`s with their immediately following `BATCH`'s target surface) separated from process-wide control traffic (`TEXT_REQUEST`, `RELEASE`, `EXT_BULK`, `EXT_DOWNLOAD`, `EXT_DATA_SYNC`, `EXT_ENGINE_HANDSHAKE`, `SECRET`, `EXT_ASSET_READ`, `EXT_AGE_SIGNALS`, `EXT_ATTEST`, `SHADER_RELEASE`).

Other targets retain their native trees while hidden and do not need this Android teardown; the core remount path is available to a backend that loses its native views while keeping its process resources.

Messages from Java are serialized by the engine writer. A surface callback never writes to the process directly while holding an Android view lock. Go serializes commits by surface. Changing the attach token drops queued widget updates. While the primary view is detached but still alive, it receives its own control-only batches (root zero) through a weak reference, so display holds and releases take effect on reattach without rebuilding widgets or keeping the screen on while detached.

Process-wide host calls keep their current ordering and timeout. Surface host events carry the surface ID; an application may still choose to route them to one process-wide handler. A service can therefore receive a background event without manufacturing a hidden `NsgoView`.

## Configuration and compatibility

The Java API is deliberately small:

```java
NsgoEngine engine = new NsgoEngine(applicationContext);
NsgoView view = new NsgoView(activity);
view.attachToEngine(engine);
// The view leaves its window, or the host takes it off screen:
view.detachFromEngine();
// Later, the same view or a brand-new NsgoView (e.g. after Activity recreation):
NsgoView nextView = new NsgoView(recreatedActivity);
nextView.attachToEngine(engine);
// Or attach a second independent surface simultaneously:
NsgoView secondary = new NsgoView(otherActivity);
secondary.attachToEngine(engine);
// Close the secondary surface without affecting the primary surface or engine:
secondary.destroySurface();
// Application or service shutdown:
engine.destroy();
```

The existing `new NsgoView(activity)` behavior remains a compatibility convenience: it lazily creates a private engine and owns it until `stop` is called. An embedding host that wants a process to outlive an Activity must construct and retain `NsgoEngine`, then use `attachToEngine` and `detachFromEngine`; on a view showing that engine `NsgoView.stop` only detaches it, and `NsgoEngine.destroy` is the shutdown operation for the shared engine.

The first stage takes the launch flags, data directory, host parameters and test configuration from the view that starts the process, as it first gets a size. The planned engine options carry the native library path, launch flags, data and cache directories, host parameters and test configuration. Paths are copied as immutable strings before start. The engine always uses the application context for those directories, while a view uses its current Activity context only for windows, permission results and UI services.

## Foreground services and multiple Activities

An embedding app places the engine in an `Application` or a foreground service, not in an Activity field. The service owns the notification and its Android lifecycle. For API 34 and later, recording adds `FOREGROUND_SERVICE_MICROPHONE` and `foregroundServiceType="microphone"` to the host manifest; playback and other work use the service type their host declares. The runtime does not request permissions or start a service as a side effect of attaching a view.

An embedding host that retains its engine and view for media playback can opt in with `NsgoView.setBackgroundVideoPlaybackEnabled(true)`. Hiding the view skips the video's visibility pause. Removing it from its Android window keeps the surface attached to the Go engine, so the native tree continues to take commits and deliver node events. The player drops its texture surface when Android destroys it and keeps its audio track. A UI-thread handler polls progress independently of a window. Only a thread of the video's own touches its `MediaPlayer` (`VideoPlayer.java`), as the media service holds calls up while a connection stalls; the UI thread reads the state it last commanded or heard. Explicit `detachFromEngine` still releases the native tree, and the player is released when its node or engine ends.

The host can also enable `NsgoView.setBackgroundAudioPlaybackEnabled(true)` for `audio.Player`. The same surface keeps receiving player commands and events while the view is out of its window, so an end callback can start a new source. Turning off the opt-in while hidden pauses those players. Explicit `detachFromEngine` still pauses them, and destroying the engine releases them. The embedding host supplies the media playback foreground service and retains the view and engine.

The planned runtime will let two Activities attach different surface IDs to the same engine. Their trees share Go signals and storage but have independent size, focus, insets, navigation and embedded native children. If an app needs two Activities to show one logical tree, it chooses one surface and hands the other Activity a new view attached to that surface; the engine never guesses which Activity is current.

## Delivery stages

1. Move process, pipe and text cache ownership into `NsgoEngine`, add attach and detach for one view, and keep the old single-view API working. Implemented.
2. Add protocol version/feature handshake (`ENGINE_HANDSHAKE` / `EXT_ENGINE_HANDSHAKE`), surface IDs, `SURFACE_ATTACH` / `SURFACE_DETACH` / `SURFACE_RESYNC` / `EXT_SURFACE_RESET`, 64-bit generation fencing, decoupled releasable surface registry (zero retained Activity/View references on detach), process-wide handler separation, multi-surface routing, and opt-in WebView/Video checkpoint/restore (`PreserveState`). Implemented and covered by Go race tests and JVM lifecycle/GC/checkpoint checks.
3. Add a standalone Android embedding example with a recreated Activity and foreground service, and run physical-device/emulator multi-Activity verification.
4. Benchmark pipe IPC vs an optional JNI/in-process backend (CPU, RSS, latency, build/packaging complexity) before making any transport decision, and complete remaining process-level service migrations.

The acceptance gate for this design is a test that destroys and recreates an Activity without losing a signal, a second test that attaches two surfaces to one process, and a service test that calls `destroy` exactly once. Device verification must also show that a detached view releases its native children while the Go process remains alive.

The native regression `TestDetachedViewReleasesWidgetsAndResyncsItsLiveGraph` runs in Android CI. On a Pixel, the original runtime retained five widgets after detach; the revised runtime released all widgets, restored current input, focus, drawings and wake requests through three cycles, and kept one root render and the same Go PID. This does not satisfy the Activity recreation or two-surface gates above.
