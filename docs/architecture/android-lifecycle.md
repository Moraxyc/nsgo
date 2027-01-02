# Android engine and view lifetime

This document is the design for issue #12. It is a dependency for Android recording, floating windows and push delivery. `NsgoEngine` owns the Go process, pipes, startup protocol handshake, per-surface text caches, opt-in native state checkpoint store, and releasable surface registry without retaining any detached `NsgoView` or `Activity`. Multiple independent `NsgoView` surfaces can attach to one running engine via `SurfaceAttach`, and a recreated Activity's fresh `NsgoView` can take over a detached surface with a monotonically increasing 64-bit generation fence.

## Ownership

The Android face has two independent owners:

```text
Application or foreground service
                │
          NsgoEngine
       process, pipes, host
          │            │
     NsgoView A    NsgoView B
   Activity surface  another surface
```

`NsgoEngine` owns the Go process, its standard-input and standard-output pipes, the reader and writer threads, the startup protocol handshake and negotiated feature bitmap, the process data and cache directories, the per-surface text caches, the opt-in native state checkpoint store (`NativeStateStore`), the process-wide message handler (`ProcessHandler`), the system services the app uses with a view or without one (`ProcessServices`, [below](#services-without-a-view)), and the releasable registry of attached surfaces. It is created with an application context and keeps no `Activity`, `Window`, `View` or other UI object once a view detaches. An application or service calls `destroy` explicitly; an Activity being recreated or finished does not destroy the engine.

`NsgoView` owns one Android surface: its mounted nodes and their drawn text, image decoders, embedded native components, input listeners, insets and window callbacks. It attaches to an engine while its Activity is visible and detaches before the Activity releases it, checkpointing any opted-in native view state into `NsgoEngine`, releasing its native children and UI callbacks, and removing itself from `NsgoEngine`'s surface registry so the destroyed Activity can be garbage-collected while the engine and app graph keep running.

When `NsgoView.attachToEngine(engine)` is called on a running engine: if surface `0` is currently detached, the new view takes over surface `0` with a strictly higher 64-bit generation assigned by `NsgoEngine` and receives a full remount of the live Go graph; if surface `0` is already occupied by another live view, `NsgoEngine` allocates a disjoint client surface ID (`>= 0x40000000`) and opens an independent `SurfaceScene` tree sharing Go signals and storage. `attachToEngine(engine, surfaceId)` targets a specific surface ID explicitly (for example, reattaching a recreated Activity's view to its prior surface, whose ID the host saved from `surfaceId()` with the engine's `engineId()`, as IDs are each engine's own), and `destroySurface()` permanently ends a secondary surface without affecting sibling surfaces or the engine. Components do not run again on remount: signals, node IDs, input values, focus, scroll offsets, zoom, drawings and native component props survive. Embedded `core.WebView` and `core.Video` nodes default to recreating from their app configuration, and may opt in via `PreserveState: true` to checkpoint/restore non-sensitive navigation history (excluding `Incognito` views and form data) or playback position, rate and play state across detach/reattach with clean fallback to `Source` if restoration is declined or fails. Hosts can also disable checkpointing process-wide with `NsgoEngine.setStateCheckpointingEnabled(false)`. A standalone Activity still reuses its view if an overlay, background location stream or [active recording](android-recording.md#android-runtime) kept it running through the previous Activity's destruction, or if the system relaunched the Activity for a change its manifest cannot take, as new dynamic colors from a wallpaper are (`CONFIG_ASSETS_PATHS`).

## State machines

The engine has these transitions:

```text
New ──start──▶ Running ──last detach──▶ Background
                 │                         │
                 └────destroy──────────────┘
                 │                         │
                 └────process exit──────▶ Failed
```

`Background` means that no surface is attached. It does not promise that Android will keep the process alive. A host that needs work while no Activity is visible must own a foreground service, declare the matching service type and keep its `NsgoEngine` there. The engine does not silently create a service. Detaching removes all strong references to the detached `NsgoView` and its `Activity` (including from the reader and stderr logger threads) so destroyed Activities are garbage-collected while the engine continues running. What the system keeps a callback for, and through it all the callback reaches, belongs to the engine with the application context when the app needs it without a view, as the default network's state and DNS servers (`NetworkWatch`), the time zone and memory warnings do; a view registers only what ends as it detaches.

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

### Services without a view

`ProcessServices` holds the state of notifications, Now Playing, the microphone, cameras, PCM output, audio players and sounds, local discovery, sensors, speech recognition, speaking, permissions, biometrics, video frames and Play Games once per engine, with the application context, so a service a view started goes on without it ([#7754](https://github.com/nsgo-dev/nsgo/issues/7754), [#7796](https://github.com/nsgo-dev/nsgo/issues/7796)). It ends with the engine, not with a view.

- Each request is answered once. An answer that belongs to a surface names no attachment generation, which the fence lets through, so it reaches the surface whichever view came or went since; a surface that ended has no app left to hear it.
- Notifications go in messages of their own (`EXT_NOTIFICATION`, `EXT_NOTIFICATION_COMMAND`) to a runtime with `FEAT_PROCESS_SERVICES`, and audio, sensors, speech recognition, speaking, permissions, biometrics, pickers, saving, sharing, opening URLs/files, package installs, overlay permission and auth sessions go in `EXT_SERVICE_ITEM` to a runtime with `FEAT_PROCESS_REQUESTS`, as a batch without a view is lost. Recreating the activity cannot drop them with a batch either.
- `EXT_DISCOVERY`, `EXT_AUDIO_OBSERVE` and `EXT_AUDIO_FILE` route straight to `ProcessServices` without looking up a surface view.
- `PermissionPrompts` asks from an attached activity, and fails at once without one. An activity recreated for a configuration change hears the answer in the old one's stead; one that goes for good settles its asks as unanswered, since Android then reports to none.
- Activity-dependent one-time requests (biometric authentication, pickers, SAF file saving, sharing, opening a URL or file, package installation, auth sessions and permission settings) fail at once with an error when no usable activity is attached. Haptics (`PlayHaptic`, `PlayHapticPattern`) remain view-scoped and fire-and-forget by design.
- Android starts a microphone service only from a visible app, so `microphone.RecordWAV` still needs a visible activity, while a live capture needs only the permission. Play Games' API takes an activity, so both of its packages answer `unavailable` without one.
- The engine reports the network in `NETWORK`, which Go puts into every surface's environment. Views send it in theirs too, as one may have been written just before the change.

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

Two Activities may attach different surface IDs to the same engine. Their trees share Go signals and storage but have independent size, focus, insets, navigation and embedded native children. If an app needs two Activities to show one logical tree, it chooses one surface and hands the other Activity a new view attached to that surface; the engine never guesses which Activity is current.

## Delivery stages

1. Move process, pipe and text cache ownership into `NsgoEngine`, add attach and detach for one view, and keep the old single-view API working. Implemented.
2. Add protocol version/feature handshake (`ENGINE_HANDSHAKE` / `EXT_ENGINE_HANDSHAKE`), surface IDs, `SURFACE_ATTACH` / `SURFACE_DETACH` / `SURFACE_RESYNC` / `EXT_SURFACE_RESET`, 64-bit generation fencing, decoupled releasable surface registry (zero retained Activity/View references on detach), process-wide handler separation, multi-surface routing, and opt-in WebView/Video checkpoint/restore (`PreserveState`). Implemented and covered by Go race tests and JVM lifecycle/GC/checkpoint checks.
3. Add an embedding example whose recreated Activity and foreground service share one engine, and verify it with several Activities on an emulator. Implemented: `SharedEngineActivity` and `EngineService` in `examples/embed-android`.
4. Measure the pipe against an in-process transport. Measured below; the pipe stays until a decision says otherwise.

`TestAndroidNativePackagedView/shared_engine` drives the example on CI's emulator. It recreates the Activity through a configuration change and expects the same Go process, the signals as they were, and the destroyed Activity gone from the heap; shows two views in one Activity and then two Activities, each view with a tree of its own over shared signals; finishes every Activity and expects the process to run on with no Activity or view in the heap; and ends the service, which calls `destroy` once. `TestAndroidNativePackagedView/process_services` has an app use each service while no Activity or view is left, before and after its permissions are granted and offline. `MultiSurfaceLifecycleCheck` covers the prompts across recreation and the engine's end on the JVM. No physical device has run it.

The native regression `TestDetachedViewReleasesWidgetsAndResyncsItsLiveGraph` covers one view's widgets, input, focus, drawings and wake requests through three cycles of detaching.

## Transport

`benchmark/android-ipc` compares the pipe with a prototype that loads the same Go server into the Java process and passes each message through JNI ([how to run it](../../benchmark/README.md#android-transport)). The prototype is no part of the runtime, and no change of transport follows from these numbers.

Medians of seven rounds, a fresh process each, on CI's x86_64 emulator (Android 15, 2 cores) on 2027-01-01. An emulator shares its cores with the host's other work and has no efficiency cores, so a phone's numbers will differ; none has been measured.

| Case | Metric | Pipe | In process | Change |
| --- | --- | ---: | ---: | ---: |
| Start until the first answer | ms | 6.5 | 5.6 | -14% |
| Added memory | PSS, MiB | 9.8 | 9.7 | -1% |
| | RSS, MiB | 15.0 | 12.5 | -17% |
| Echo, 16 B | p50, µs | 64 | 81 | +25% |
| | p95, µs | 145 | 115 | -20% |
| Echo, 16 KiB | p50, µs | 49 | 62 | +26% |
| | p95, µs | 261 | 272 | +4% |
| Echo, 256 KiB | p50, µs | 325 | 323 | -1% |
| | p95, µs | 1,501 | 1,397 | -7% |
| Echo, 4 MiB | p50, µs | 10,123 | 5,430 | -46% |
| | p95, µs | 14,981 | 9,462 | -37% |
| Call from Go answered by Java, 256 B | p50, µs | 71 | 79 | +12% |
| | p95, µs | 161 | 118 | -27% |
| 16 KiB frames at 60 Hz | CPU, % of a core | 2.6 | 1.9 | -27% |
| 16 KiB frames at 120 Hz | CPU, % of a core | 3.7 | 2.7 | -27% |
| 1 MiB messages without a pause | MiB/s | 844 | 1,156 | +37% |

Rounds vary most in the pipe's small messages, whose p50 ran from 14 to 79 µs, likely as the scheduler woke the two processes on one core or on two.

What the two cost to build and run:

| | Pipe | In process |
| --- | --- | --- |
| Toolchain for arm64 | Go alone | The NDK's linker, for a cgo shared library |
| Toolchain for x86_64 | The NDK | The NDK |
| Go's crash or `os.Exit` | Ends the app's process, which the host hears of | Ends the host's process |
| `destroy` | Ends the process and frees its memory | Cannot unload Go's runtime: its threads and heap stay until the host's process ends |
| Engines in one host | A process each | One Go runtime, which engines would have to share |
