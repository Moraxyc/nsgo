# NSGo architecture

NSGo ports [Native Shell (NSH)](https://github.com/longbridge/nsh) to Go. A Go engine owns the reactive graph, tree, styles, layout and text, emitting one `MountBatch` per commit for a thin backend to mount as native views. [GitHub issues](https://github.com/nsgo-dev/nsgo/issues) track gaps.

## Reference implementation

NSH sits beside the repo at its latest release ([contributing](docs/public/en/contributing.md#nsh)) as a reference ([NSGo and NSH](docs/architecture/nsh.md)).

## Code map

Apps import public packages; `internal/` is module-private ([boundaries](#boundaries)).

| Package | Responsibility |
| --- | --- |
| `nsgo`, `core`, `geometry` | `Run`/`NewView`, elements, styles, Tailwind, themes, reactive graph, services, tree, layout, text and runtime-free geometry/colors |
| `base`, `base/*` | Unstyled controls, `datatable`, `dock`, `plot`, `toast`, `dragdrop`, `commitgraph`, `camera`, `flow`, `textview`, `editor`, `diff`, `richeditor`, `terminal` |
| `ui`, `ui/*` | Styled components on `base`, `chat`, `filepicker` and styled editor/diff/graph/flow/richeditor/terminal packages |
| `mobile`, `desktop`, `web` | Mobile tab bar, desktop windows/menus/drags and browser `Head` metadata |
| `gpu`, `gpu/headless` | 3D rendering, WGSL compute and ray queries on native GPUs, WebGPU/WebGL 2 and software |
| `i18n`, `icons/lucide`, `image/svg` | Locale catalogs, CLDR formatting/collation, Lucide icons and static SVG rasterizer |
| `audio/*`, `microphone`, `camera`, `screencapture` | Sounds, players, `stream`, `sequence`, experimental `voice` 3A, input recording, camera frames and display/window capture |
| `cloud`, `ble`, `gamepad`, `gameservices`, `attest` | Cloud KV/files, BlueZ LE/Classic, W3C gamepads, Game Center / Play Games (`verify`) and App Attest / Play Integrity (`appattest`) |
| `updater`, `updater/*` | Signed `nsgo-update.yaml` self-updater, `updatekey`, `updatehttp` and `component` staging |
| `systemproxy` | The proxy of the system's settings for an app's `net/http` transports |
| `widget`, `keyboard`, `miniprogram`, `apple`, `nativeext` | Widgets/Live Activities, custom keyboards, mini-program host APIs, GC-safe ObjC blocks/pools and desktop C-ABI extensions |
| `nsgotest`, `automation`, `devtools` | Headless/target tests, app MCP tools and release-stripped in-app DevTools |
| `targets`, `project`, `toolplugin`, `cmd/nsgo` | Target matrix, `nsgo.yaml` loader, plugin contract and the `nsgo` CLI/packagers |
| `internal/*` | `driver` protocol, `engine`, Taffy `layout`, `colorspace`, `shader*` IR, per-target `platform/*` backends and `testhost` |
| `examples/*` | `gallery`, `previews`, `embedded`/`embed-*`, `hello`, `orbit`, `feed`, `widgets`, `keyboard`, `appclip`, `minigame`, `nativeext`, `a11ycanvas` |

Companion modules: [nsgo-dev/game](https://github.com/nsgo-dev/game) (2D/3D Go games) and [nsgo-dev/nsgo-tsx](https://github.com/nsgo-dev/nsgo-tsx) (signed, sandboxed TSX plugins).

## Platforms

Every target builds on macOS with Go (plus Xcode for Apple mobile and NDK clang for `android_x64`), classified into **Tier 1** (release-blocking), **Tier 2** and **Experimental** in [`support-tiers.yaml`](support-tiers.yaml).

| Target | Tier | Package | Bridge |
| --- | --- | --- | --- |
| macOS | Tier 1 | `internal/platform/macos` | `purego` + ObjC runtime (`CGO_ENABLED=0`) |
| iOS | Tier 1 | `internal/platform/ios` | `purego` + Xcode linker (App Clips included) |
| Android | Tier 1 | `internal/platform/android` | Go process started by prebuilt Java runtime over pipes |
| Windows | Tier 1 | `internal/platform/windows` | `syscall`/COM: Direct2D, DirectWrite, WebView2, MF |
| Linux | Tier 1 | `internal/platform/linux` | GTK 4, Pango, Cairo, WebKitGTK, GStreamer via `purego` |
| Web | Tier 1 | `internal/platform/web` | `js/wasm` mounting DOM elements |
| tvOS | Tier 2 | `internal/platform/ios` | iOS backend on tvOS SDK with focus navigation |
| watchOS | Tier 2 | `internal/platform/watchos` | SwiftUI host (`cmd/nsgo/watch`) + Core Graphics |
| Terminal | Experimental | `internal/platform/tui` | Pure-Go `tcell` grid under `nsgotui` |
| Mini programs | Experimental | `internal/platform/miniprogram` | Logic-layer Wasm driving WeChat/QQ/Alipay/Douyin |
| Mini games | Experimental | `internal/platform/miniprogram` | `nsgominigame` Wasm painting canvas / WebGL 2 |
| HarmonyOS | Experimental | `internal/platform/harmonyos` | `js/wasm` in ArkWeb driving ArkUI `FrameNode`s |

## Boundaries

Packages import strictly downward (`internal/moduletest/layering_test.go`).

- Each API has one home; `base` is unstyled and `ui` supplies NSGo's look ([principles](AGENTS.md#principles)).
- Main-thread engine waits are bounded (≤16 ms macOS/Windows resize, ≤5 s save preflight; Linux resizes asynchronously). The engine never touches main-thread UI objects.
- Animations run on the platform frame clock and stop when idle without per-frame commits.
- The reactive graph runs single-threaded on the engine goroutine; other goroutines use `Scope.Post`.
- Text prepares and lays out on the engine via `TextEngine`; the main thread only draws layouts.
- Engines hold zero global state so hosts can embed several engines, one `Tree` per window.
- Go code is trusted native code; only TSX in `nsgo-tsx` is signed and sandboxed.

## Tool

`nsgo` is the only build entry point, pairing OS and architecture (`macos_arm64`, `windows_x64`), running pinned Go plugins, compiling catalogs to Go, and building desktop installers in Go.

## Core flows

- **Render.** Components run once and bind signals; regions (`Show`, `Each`, `Dynamic`, `Catch`) rebuild their span, and `Commit` emits one `MountBatch`.
- **Mount.** The backend hops once to its main thread, applies items in order, and answers services via events.
- **Input.** Native gestures queue non-blocking events whose handlers drive the next commit.

## Open questions

Confirm with the user before choosing an answer to any open question below.

- **Implicit presentations in `ui`.** Control `ui.Dialog`, `ui.NumberInput` and `ui/commitgraph.View` presentation explicitly ([device differences](docs/architecture/device-differences.md#presentation))?
- **Single-layer text batching on Apple.** Drawing changing cells into one layer reaches 135+ fps vs ~90 fps at +30 MB without per-view transforms (#51). Offer it, and when?
- **Sizes on a TV.** Adopt larger `ui` sizes on TVs or leave scaling to apps ([#5564](https://github.com/nsgo-dev/nsgo/issues/5564), [#5565](https://github.com/nsgo-dev/nsgo/issues/5565))?
- **Remote push.** Running code for a message on iOS, and macOS, remain open ([remote push](docs/architecture/remote-push.md#open-decisions), [#5787](https://github.com/nsgo-dev/nsgo/issues/5787)).
- **App-opened iOS scenes.** Extend `desktop.OpenWindow` or add a `mobile` scene API for iPad multi-window creation and restoration ([application](docs/architecture/application.md#ios))?
- **Contacts and calendar.** Write scope, capability split, recurrence fields, change notifications and ID lifetimes remain open ([contacts and calendar](docs/architecture/contacts-calendar.md#open-decisions), [#5562](https://github.com/nsgo-dev/nsgo/issues/5562)).

## Verification

Unit suites cover `core`, `internal/driver` and `internal/engine`; `nsgotest` runs apps headlessly or on targets (`nsgo test -target`), and [`platform-capabilities.yaml`](platform-capabilities.yaml) checks cross-backend contracts.

## Subjects

| Document | When to read |
| --- | --- |
| [Layers](docs/architecture/layers.md) | Import rules and `core` subsystems |
| [Support tiers](docs/architecture/support-tiers.md) | Tier gates and `support-tiers.yaml` |
| [API stability](docs/architecture/api-stability.md) | Stability tiers and breaking changes |
| [Backend SDK](docs/architecture/backend-sdk.md) | Driver boundary vs `nativeext` |
| [Pure Go FFI](docs/architecture/pure-go-ffi.md) | Pure-Go exceptions and FFI safety |
| [Capabilities](docs/architecture/platform-capabilities.md) | 12-target capability contracts |
| [Accessibility](docs/architecture/accessibility.md) | A11y matrix and `CanvasNode` |
| [Core](docs/architecture/core.md) | Graph, elements, commit and protocol |
| [Reactive props](docs/architecture/reactive-props.md) | `X`/`XFunc` twin-field design |
| [Styles](docs/architecture/styles.md) | `Style`, Tailwind and drawing |
| [Themes](docs/architecture/themes.md) | Themes, tokens and `ui` sizes |
| [Text](docs/architecture/text.md) | `TextEngine`, `Input` and selection |
| [Scrolling](docs/architecture/scrolling.md) | `Scroll`, `List` and physics |
| [Interaction](docs/architecture/interaction.md) | Pointers, focus, gestures and drops |
| [Services](docs/architecture/services.md) | Services, menus and lifecycle |
| [Linux compositors](docs/architecture/linux-compositors.md) | Wayland/X11 capability probing |
| [Cloud](docs/architecture/cloud.md) | `cloud` KV and snapshot files |
| [Remote push](docs/architecture/remote-push.md) | Decisions about push messages and what is not built yet |
| [Contacts/calendar](docs/architecture/contacts-calendar.md) | Planned contacts/calendar design |
| [Location/motion](docs/architecture/location-motion.md) | Location fixes and motion streams |
| [PiP](docs/architecture/picture-in-picture.md) | Video and custom PiP |
| [Android overlays](docs/architecture/android-floating-windows.md) | System overlays and services |
| [Foldables](docs/architecture/foldable.md) | Hinge geometry and postures |
| [Mentions](docs/architecture/mention-completion.md) | `Suggest` and composer mentions |
| [Android recording](docs/architecture/android-recording.md) | Foreground microphone capture |
| [Bluetooth](docs/architecture/bluetooth.md) | Experimental BlueZ LE/Classic |
| [Updates](docs/architecture/updates.md) | Built-in signed self-updater |
| [Application](docs/architecture/application.md) | `Run`, windows, panels and trays |
| [Hosted views](docs/architecture/native-views.md) | `WebView`, `Video` and `Native` |
| [Audio](docs/architecture/audio.md) | `audio`, `stream`, `sequence`, `voice` |
| [Camera](docs/architecture/camera.md) | `camera` raw frame streaming |
| [Game services](docs/architecture/gameservices.md) | `gameservices` and `verify` |
| [Attestation](docs/architecture/attest.md) | `attest` and `appattest` |
| [Images](docs/architecture/images.md) | Native decode and caching |
| [Canvas](docs/architecture/canvas.md) | `Canvas` and `Drawing` players |
| [Animation](docs/architecture/animation.md) | Animated values and frame clocks |
| [Shaders](docs/architecture/shaders.md) | `Shader` views and WGSL/Kage IR |
| [GPU](docs/architecture/gpu.md) | `gpu` and `gpu/headless` backends |
| [Components](docs/architecture/components.md) | Unstyled `base` controls and dock |
| [Devices](docs/architecture/device-differences.md) | `ui.SetAdapt` vs input capabilities |
| [Text view](docs/architecture/textview.md) | `TextView` Markdown/HTML and code |
| [Text search](docs/architecture/text-search.md) | Document search and highlights |
| [Editor](docs/architecture/editor.md) | `Editor` and `DiffView` layout |
| [Rich editor](docs/architecture/richeditor.md) | `RichEditor` schema and extensions |
| [Terminal](docs/architecture/terminal.md) | `base/terminal`, PTYs and TUI |
| [Languages](docs/architecture/languages.md) | `i18n`, catalogs and CLDR |
| [Icons](docs/architecture/icons.md) | SVG, `Icon`, SF Symbols and Lucide |
| [Performance](docs/architecture/performance.md) | `PerfMonitor` and frame budgets |
| [Embedding](docs/architecture/embedding.md) | `NewView` and `-embed` archives |
| [Android lifetime](docs/architecture/android-lifecycle.md) | `NsgoEngine` and `NsgoView` |
| [Mini programs](docs/architecture/miniprogram.md) | Mini-program and mini-game runtime |
| [HarmonyOS](docs/architecture/harmonyos.md) | ArkTS/ArkUI host and HAP builds |
| [Testing](docs/architecture/testing.md) | `nsgotest` and target test hosts |
| [Tool](docs/architecture/tool.md) | `nsgo` CLI, packaging and signing |
| [Native extensions](docs/architecture/native-extensions.md) | `nativeext` C ABI and residency |
| [Keyboards](docs/architecture/keyboard.md) | iOS, macOS and IBus keyboards |
| [TSX](docs/architecture/tsx.md) | External `nsgo-tsx` boundary |
| [NSGo and NSH](docs/architecture/nsh.md) | Correspondence and departures |
