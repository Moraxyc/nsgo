# Platform capabilities and backend contracts

NSGo shares the Go reactive graph, shadow tree, layout engine, and text preparation across all 12 targets while each backend mounts native views and bridges platform input independently ([ARCHITECTURE.md](../../ARCHITECTURE.md)). Keeping behavior predictable across independent backends requires two things: a single machine-checked capability matrix and a shared contract suite runnable against every test host.

## Capability matrix

The source of truth is [`platform-capabilities.yaml`](../../platform-capabilities.yaml) at the repository root. It classifies all 12 targets (`macos`, `ios`, `tvos`, `watchos`, `android`, `windows`, `linux`, `web`, `tui`, `miniprogram`, `minigame`, `harmonyos`) across 14 capability domains covering every `driver.ViewKind` and `driver.ItemKind` in `internal/driver/mount.go`:

- `mount_lifecycle` — views, frames, styles, images, modals, screens, native host views, animations, appearance, direction, and navigation chrome
- `clipping_and_scroll` — overflow clipping, hit-test bounds, scroll views, zoom, sticky cells, and anchored scroll offsets
- `focus` — keyboard focus traversal, programmatic focus/blur, focus clearing on unmount, and keyboard dismissal
- `gestures_and_input` — pointer, mouse, touch, pan/pinch/rotate/wheel gestures, keymaps, global hotkeys, pointer lock/watch, idle time, and haptics
- `text_and_ime` — prepared text, inputs, controlled edit ordering, IME composition, selection, input sources, touch edit menus, and lookup
- `canvas` — retained 2D drawings, offscreen drawing rasterization, and view/surface PNG capture
- `accessibility` — roles, labels, hints, values, states, live regions, custom actions, announcements, and accessibility focus
- `webview` — embedded web views, messaging, script evaluation, and cookie/website data management
- `gpu_and_shaders` — fragment/effect/transition/screen shaders (`KindShader`) and 3D GPU surfaces (`KindGPU`)
- `video_and_audio` — video playback, Picture in Picture, sound/player audio, Now Playing, speech recognition, and speech synthesis
- `files_clipboard_and_drag` — clipboard transfer, file/directory/photo pickers, save dialogs and preflight, persisted directory grants, file actions, camera/code scan, color sampling, and share sheets
- `desktop_windows_and_menus` — multi-window/panel surfaces, window commands, application/popup/dock/tray menus, tray icons, Dock, launch at login, task progress, and quit negotiation
- `system_services` — alerts, URLs, permissions, notifications/badges, biometrics, sensors, keep-awake, background time, disk space, LAN discovery, updates, auth sessions, sign-in providers, purchases, age signals, store reviews, and package installation
- `resource_disposal` — detachment, deletion with `NodeID` reuse, image/offscreen/memory cache release, and hold/grant cleanup

## Status values and fallback rules

Each `(domain, target)` cell carries one of four statuses:

| Status | Meaning | Required fields |
| --- | --- | --- |
| `supported` | Core contract is implemented natively for the target (target-irrelevant items in the domain, such as desktop menus on mobile, remain intentional no-ops gated by `Env`). | `status` (optional `notes`) |
| `partial` | Core subset works natively, while specific sub-features differ intentionally or remain tracked in [GitHub issues](https://github.com/nsgo-dev/nsgo/issues). | `status`, `notes` (optional `fallback`) |
| `fallback` | No native equivalent exists on the target; NSGo provides a deterministic in-process or degraded substitute (for example, `driver.MemoryClipboard` in TUI or model-only semantics on canvas-only runtimes). | `status`, `notes`, `fallback` |
| `unsupported` | Target platform cannot host the capability (for example, `WebView` on tvOS/watchOS/TUI/mini programs or `KindGPU` on TUI). | `status`, `notes`, `fallback` |

### Intentional platform differences vs. contract violations

Independent native backends intentionally preserve platform ergonomics where host conventions differ:

- **Input modality and focus**: desktops, web, and TUI support Tab/Shift+Tab focus traversal across inputs and pressable/focusable controls; tvOS uses the UIKit Focus Engine; iOS and Android focus text fields by touch and support explicit `Ref.Focus` on pressable/focusable views for hardware keyboards; watchOS and mini programs restrict focus to text inputs.
- **Windowing and desktop chrome**: macOS, Windows, and Linux manage multi-window surfaces, menus, trays, and quit negotiation, with Wayland sessions reporting exact placement/level/workspace limits via `Env.WindowCapabilities`. Mobile, watch, TV, web, TUI, mini-program, and HarmonyOS targets treat desktop-only window/menu/tray items as safe no-ops.
- **Scrolling physics**: rubber-band overscroll on Apple targets, stretch overscroll on Android, stop/scrollbars on desktop touchpads, browser scroll on web, and cell-stepped scroll in TUI.

By contrast, **silent failure is never acceptable**:

- Every asynchronous service request carrying a `Count` must either be gated upfront by `core.Env` (returning a typed error such as `errors.ErrUnsupported` or `core.ErrDiskSpaceUnavailable`) or answered deterministically by the backend (using helpers such as `driver.NoBiometric` and `driver.NoNotification`) so callers never hang or panic.
- Deleting a view (`ItemDelete`) must clear focus/hover/pressed pointers and release native resources before its `NodeID` is reused, including reuse within the same `MountBatch`.

## Shared backend contract suite

`nsgotest.RunBackendContract(t *testing.T, opts ...nsgotest.Option)` (`nsgotest/contract.go`) executes the shared contract suite against whichever test host drives `nsgotest`:

1. **Lifecycle and disposal (`LifecycleAndDisposal`)**: initial mount, reactive updates, keyed insertion/reordering/removal (`core.Each`, `core.Show`), deterministic `Scope.Cleanup` ordering on unmount and app teardown, and `NodeID` reuse with no stale mounts or handlers.
2. **Clipping and hit-testing (`ClippingAndHitTesting`)**: `Style.Clip` bounds excluding clipped descendants from `PressAt` hit-testing, z-order occlusion, and `PointerEventsNone` passthrough.
3. **Focus and unmount clearing (`FocusAndUnmountClearing`)**: programmatic `Ref.Focus` / `Ref.Blur`, desktop/web Tab/Shift+Tab traversal skipping `Disabled` and `NoFocus`, and focus clearing when a focused input or view unmounts.
4. **Gestures and input (`GesturesAndInput`)**: press lifecycle (`OnPressDown`/`OnPressUp`/`OnPress`), multi-touch cancellation (`Touch`/`Move`/`Cancel`), focused `OnKeyDown` consumption ahead of keymap bindings, and held-key `KeyDown`/`KeyUp` release semantics.
5. **Accessibility tree parity (`AccessibilityTreeParity`)**: roles, reactive labels, hints, numeric/text values, disabled/selected/expanded/checked/busy states, live regions, and custom `AccessibilityActions` dispatch.
6. **Deterministic fallbacks (`DeterministicFallbacks`)**: clean `core.Env` capability probes, unsupported `WebView` error reporting (`*core.WebError` wrapping `errors.ErrUnsupported`), `core.ErrDiskSpaceUnavailable`, disabled `RenderDrawing`, and `NoGPU` gating without panicking or hanging.

Running the contract suite:

- **Headless**: `go tool nsgo test ./nsgotest -run '^TestBackendContract$'` (`nsgotest/contract_test.go`).
- **Any native, web, or TUI target**: `go tool nsgo test -target <target> ./internal/testhost/testdata/contract` (`internal/testhost/testdata/contract/contract_test.go`).

## Automated enforcement

`internal/moduletest/capabilities_test.go` (`TestPlatformCapabilitiesMatrix`, `TestPlatformCapabilitySymbolsMatchPackages`) parses `platform-capabilities.yaml` strictly (`KnownFields(true)`) and cross-checks it against `internal/driver/mount.go`, the public packages (`core`, `base`, `ui`, `desktop`, `mobile`), and `cmd/nsgo/platform-capabilities.yaml`:

- Adding a new `driver.ItemKind` or `driver.ViewKind` without classifying it in `platform-capabilities.yaml` fails CI.
- Leaving any target out of a domain, using an unknown status, or omitting `notes` (for `partial`/`fallback`/`unsupported`) or `fallback` (for `fallback`/`unsupported`) fails CI.
- Every target's declared `package` directory must exist in the repository.
- Every entry in `symbols` must name a real exported type, function, method, or struct field in its package, own a valid domain (and optional `item`/`view_kind`), remain consistent with its domain's target matrix, and declare valid runtime guard probes (`Env.*`, `desktop.*`, `mobile.*`).
- `cmd/nsgo/platform-capabilities.yaml`, which `nsgo check` embeds for static capability warnings (`cmd/nsgo/check_capabilities.go`), must stay byte-for-byte identical to `platform-capabilities.yaml`.

When adding a new core or driver capability, update `platform-capabilities.yaml` (and copy it to `cmd/nsgo/platform-capabilities.yaml`), add or extend its shared contract test in `nsgotest/contract.go`, and verify both `internal/moduletest` and `nsgotest`.
