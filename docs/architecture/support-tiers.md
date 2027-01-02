# Platform and feature support tiers

NSGo spans 12 platform targets and a broad set of UI, media, platform-service, and toolchain capabilities ([ARCHITECTURE.md](../../ARCHITECTURE.md)). To keep core stability and release readiness decoupled from peripheral or rapidly evolving surfaces, NSGo assigns every target and major feature area to one of three explicit support tiers: **Tier 1**, **Tier 2**, and **Experimental**.

The single source of truth is [`support-tiers.yaml`](../../support-tiers.yaml) at the repository root, cross-checked automatically against [`platform-capabilities.yaml`](../../platform-capabilities.yaml), [`api-stability.yaml`](../../api-stability.yaml), [`accessibility-capabilities.yaml`](../../accessibility-capabilities.yaml), and [`perf-budgets.yaml`](../../perf-budgets.yaml) by `internal/moduletest/support_tiers_test.go`.

## Tier definitions and quality gates

| Dimension | Tier 1 (`tier1`) | Tier 2 (`tier2`) | Experimental (`experimental`) |
| --- | --- | --- | --- |
| **Release blocking** | **Yes** (`blocks_release: true`) | **No** (`blocks_release: false`) | **Never** (`blocks_release: false`) |
| **CI gate** | Required build, vet, formatting, API diff, and automated runtime tests in `check.yml`, `test.yml`, `quality.yml`, and `release.yml`. | Cross-target vet in `check.yml` and `test.yml` plus headless unit tests and simulator/mock smoke checks where runners exist. | Best-effort vet and pure-Go or host-independent Wasm/unit smoke checks; must never require proprietary vendor IDEs, closed emulators, or physical hardware. |
| **Test gate** | Headless suites + automated native, simulator, emulator, or headless-browser suites + `nsgotest.RunBackendContract`. | Headless unit/contract-model suites + available simulator or mock-host tests; physical-device or live-account acceptance tracked in [GitHub issues](https://github.com/nsgo-dev/nsgo/issues). | Pure-Go logic, wire-protocol, or stand-in host tests; real vendor DevTools, emulator, or hardware runs remain advisory. |
| **Performance gate** | Tracked against NSH baselines and `perf-budgets.yaml` via `tools/perfcheck` and gallery scenarios; unapproved regressions block releases. | Best-effort efficiency aligned with core engine optimizations; standalone hardware `perf-budgets.yaml` profiles are optional. | No release-blocking performance budget; profiling proceeds opportunistically. |
| **Compatibility / API gate** | Public packages are `stable` in `api-stability.yaml`, enforced by `tools/apidiff` (`### Breaking` notes pre-1.0, SemVer post-1.0). | Public packages are `stable` in `api-stability.yaml`; non-participating targets return deterministic `ErrUnsupported` or no-op fallbacks. | Public packages carry `Experimental:` doc markers in `api-stability.yaml` and may iterate freely; backends declare `maturity: experimental`. |
| **Accessibility gate** | Standard views and `CanvasNode` semantic trees supported (or explicitly scoped `partial` for OS limits) in `accessibility-capabilities.yaml` with automated tests and screen-reader checklist tracking. | Standard host semantics where exposed; unsupported surfaces (such as `CanvasNode` on watchOS) declare deterministic degraded behavior. | Best-effort mapping or explicit `fallback`/`unsupported` declarations in `accessibility-capabilities.yaml`; never panics or corrupts sibling semantics. |
| **Maintenance ownership** | Owned by `core-maintainers` with release-blocking bug triage, security fixes, and Go-floor maintenance. | Owned by `core-maintainers` or designated area maintainers; regressions land in follow-up patch/minor releases rather than holding core releases. | Best-effort community or feature-owner maintenance (`platform-experimental` or area owner); broken jobs are quarantined instead of stalling releases. |

## Platform support levels

All 12 canonical targets from [`platform-capabilities.yaml`](../../platform-capabilities.yaml):

| Target | Tier | Release gate | Backend package | Platform maturity | Perf budget profiles | Primary CI verification |
| --- | --- | --- | --- | --- | --- | --- |
| `macos` | **Tier 1** | Blocking | `internal/platform/macos` | `production` | Gallery 120 Hz baselines | `check.yml`, `apple-tests.yml` (`apple`, `apple-native`), `test.yml` (`apple-window`, `apple-stress`), `release.yml` |
| `ios` | **Tier 1** | Blocking | `internal/platform/ios` | `production` | Gallery simulator/device baselines | `check.yml` (`apple`), `test.yml` (`apple-simulator-*`), `release.yml` |
| `android` | **Tier 1** | Blocking | `internal/platform/android` | `production` | `android-emulator-60hz`, `android-device-60hz`, `android-device-120hz` | `check.yml`, `test.yml` (`android-runtime`, `android-emulator-*`), `release.yml`, `android-runtime.yml` |
| `windows` | **Tier 1** | Blocking | `internal/platform/windows` | `production` | `windows-dwm-60hz`, `windows-dwm-high-hz` | `check.yml`, `test.yml` (`windows`: `windows-tests`, `windows-ime`), `release.yml` |
| `linux` | **Tier 1** | Blocking | `internal/platform/linux` | `production` | `linux-gtk-60hz` | `check.yml`, `test.yml` (`test`: `test-packages`, `test-native`; `linux-gstreamer-128`), `release.yml` |
| `web` | **Tier 1** | Blocking | `internal/platform/web` | `production` | Headless Chrome baselines | `check.yml`, `test.yml` (`gallery-web`), `release.yml` |
| `tvos` | **Tier 2** | Non-blocking | `internal/platform/ios` | `production` | — | `check.yml` (`apple` vet) |
| `watchos` | **Tier 2** | Non-blocking | `internal/platform/watchos` | `production` | — | `check.yml` (`apple` vet), `test.yml` (`apple-simulator-ipad-watch`) |
| `tui` | **Experimental** | Non-blocking | `internal/platform/tui` | `experimental` | — | Best-effort `check.yml` vet and `examples/tui` PTY smoke in `test.yml` |
| `miniprogram` | **Experimental** | Non-blocking | `internal/platform/miniprogram` | `experimental` | — | Best-effort Node.js `js/wasm` bridge tests in `test.yml` |
| `minigame` | **Experimental** | Non-blocking | `internal/platform/miniprogram` | `experimental` | — | Best-effort Node.js `js/wasm` (`nsgominigame`) tests in `test.yml` |
| `harmonyos` | **Experimental** | Non-blocking | `internal/platform/harmonyos` | `experimental` | — | Best-effort `check.yml` vet and Node.js `js/wasm` bridge tests in `test.yml` |

## Feature area support levels

Every public library package in [`api-stability.yaml`](../../api-stability.yaml) belongs to exactly one feature area in [`support-tiers.yaml`](../../support-tiers.yaml):

| Feature area | Tier | Release gate | API stability | Module boundary | Owned public packages / scope |
| --- | --- | --- | --- | --- | --- |
| `core_engine` | **Tier 1** | Blocking | `stable` | `core-repo` | `.`, `core`, `apple`, `desktop`, `desktop/locales`, `mobile`, `mobile/locales`, `web`, `i18n`, `icons/lucide`, `image/svg`, `nsgotest` (+ engine, layout, 2D shaders, Canvas, Video, WebView) |
| `base_and_ui_components` | **Tier 1** | Blocking | `stable` | `core-repo` | `base`, `base/locales`, `base/datatable`, `base/dock`, `base/dragdrop`, `base/plot`, `base/toast`, `base/textview`, `base/textview/highlight`, `base/textview/locales`, `ui`, `ui/chat`, `ui/chat/locales`, `ui/filepicker` |
| `toolchain_and_packaging` | **Tier 1** | Blocking | `stable` | `core-repo` | `project`, `targets`, `toolplugin` (+ `cmd/nsgo` build/dev/check/test, installers, signing) |
| `editors_and_workspace_views` | **Tier 2** | Non-blocking | `stable` | `extraction-candidate` | `base/editor`, `ui/editor`, `base/diff`, `ui/diff`, `base/richeditor`, `ui/richeditor`, `base/terminal`, `base/terminal/locales`, `ui/terminal`, `base/camera`, `base/flow`, `ui/flow`, `base/commitgraph`, `ui/commitgraph` |
| `media_and_input_devices` | **Tier 2** | Non-blocking | `stable` | `core-repo` | `audio`, `audio/sequence`, `audio/stream`, `microphone`, `gamepad` (+ video PiP, Now Playing, camera/code scan) |
| `platform_services_and_updates` | **Tier 2** | Non-blocking | `stable` | `extraction-candidate` | `cloud`, `gameservices`, `gameservices/verify`, `systemproxy`, `attest`, `attest/appattest`, `updater`, `updater/locales`, `updater/updatekey` |
| `apple_extensions_and_monetization` | **Tier 2** | Non-blocking | `stable` | `core-repo` | `widget` (+ `cmd/nsgo/{widgets,watch,storekit}`, App Clips) |
| `store_publishing_and_distribution` | **Tier 2** | Non-blocking | `stable` | `extraction-candidate` | CLI only (`cmd/nsgo` `publish`, store listings, asset packs) |
| `gpu_and_3d_surfaces` | **Experimental** | Non-blocking | `experimental` | `core-repo` | `gpu`, `gpu/headless` |
| `native_extensions` | **Experimental** | Non-blocking | `experimental` | `extraction-candidate` | `nativeext` |
| `keyboard_extensions` | **Experimental** | Non-blocking | `experimental` | `extraction-candidate` | `keyboard` |
| `bluetooth` | **Experimental** | Non-blocking | `experimental` | `extraction-candidate` | `ble` |
| `screen_capture` | **Experimental** | Non-blocking | `experimental` | `extraction-candidate` | `screencapture` |
| `camera_streaming` | **Experimental** | Non-blocking | `experimental` | `extraction-candidate` | `camera` |
| `full_duplex_voice` | **Experimental** | Non-blocking | `experimental` | `core-repo` | `audio/voice` |
| `app_automation_mcp` | **Experimental** | Non-blocking | `experimental` | `core-repo` | `automation` |
| `miniprogram_host_apis` | **Experimental** | Non-blocking | `experimental` | `extraction-candidate` | `miniprogram` |

## Release-blocking vs. non-blocking policy

1. **Core releases are gated strictly on Tier 1.** Tagging and publishing a stable release (`release.yml`) requires all Tier 1 platform builds, tests, Android runtime parity, `tools/apidiff` stability checks, and Tier 1 regression guards to pass.
2. **Experimental targets and features NEVER block core releases.**
   - Experimental targets (`tui`, `miniprogram`, `minigame`, `harmonyos`) and experimental features (`gpu`, `nativeext`, `keyboard`, `screencapture`, `camera`, `audio/voice`, `automation`, `miniprogram`) always declare `blocks_release: false` in `support-tiers.yaml`.
   - Their CI checks must rely only on standard Go/Node toolchains available on GitHub runners — never on proprietary vendor DevTools (WeChat/Douyin/QQ/Alipay), HarmonyOS/OpenHarmony SDKs, or manual hardware access.
   - If an experimental target or feature regresses or flakes due to host/environment drift, maintainers quarantine or mark its check non-blocking and file a tracking issue rather than delaying a core release.
3. **Tier 2 targets and features keep compilation healthy without holding releases on host-specific gaps.**
   - Tier 2 targets (`tvos`, `watchos`) compile and vet in `check.yml` so they do not silently rot, and run available simulator smoke tests.
   - Hardware-only acceptance (for example, physical StoreKit sandbox purchases, live Google Play uploads, physical watchOS/tvOS devices, or physical audio/camera endpoints) is tracked in [GitHub issues](https://github.com/nsgo-dev/nsgo/issues) and does not block stable core releases.

## Promotion and demotion criteria

### Promoting Experimental → Tier 2

A target or feature moves from **Experimental** to **Tier 2** when all of the following hold:

1. **Reproducible CI build and smoke tests**: compiles and passes `go tool nsgo check` and automated unit or simulator/host tests in CI with no proprietary manual steps.
2. **Stabilized public API**: any public library packages drop their `Experimental:` package doc markers and move from `experimental` to `stable` in `api-stability.yaml` (recorded under `### Changed` in `changelog.d/`).
3. **Documented capability boundaries**: for platform targets, all 14 domains in `platform-capabilities.yaml` and all accessibility surfaces in `accessibility-capabilities.yaml` declare accurate statuses and deterministic fallbacks, and target `maturity` updates from `experimental` to `production`.
4. **Named maintainer owner**: an owner in `support-tiers.yaml` commits to triaging regressions.

### Promoting Tier 2 → Tier 1

A target or feature moves from **Tier 2** to **Tier 1** when all of the following hold:

1. **Sustained CI reliability**: automated runtime tests (native, simulator, emulator, or browser) and `nsgotest.RunBackendContract` pass consistently on `main` and release workflows.
2. **Performance baseline coverage**: hot-path workloads are measured against baselines (and, for desktop/mobile native backends, tracked in `perf-budgets.yaml` and `tools/perfcheck`).
3. **Accessibility parity**: standard views and `CanvasNode` semantics are implemented and covered by automated tests in `accessibility-capabilities.yaml` (where host OS accessibility APIs exist).
4. **Core maintainer commitment**: `core-maintainers` accept release-blocking triage and Go-floor maintenance responsibility.

### Demotion and archival

- **Tier 1 → Tier 2**: repeated unfixed CI breakage across a minor release cycle, loss of runner/toolchain availability, or loss of `core-maintainers` ownership. Recorded under `### Changed` in `changelog.d/`.
- **Tier 2 → Experimental**: unmaintained build breakage or API instability across two minor releases. Note that downgrading a `stable` public package to `experimental` is a breaking API change under [API stability](api-stability.md) and requires a `### Breaking` migration note.
- **Experimental → External module or archive**: stale experimental work with no active maintainer or viable path to Tier 2 may be extracted to a companion repository or archived after a release note notice.

## Module-extraction guidelines

Keeping the core repository (`github.com/nsgo-dev/nsgo`) focused prevents peripheral feature churn from multiplying CI time and dependency surface. Each feature area in `support-tiers.yaml` declares one of three `module_boundary` values:

- **`core-repo`**: Tightly coupled to the reactive graph, layout, mount protocol, platform backends, or `cmd/nsgo` core packaging. Stays in `github.com/nsgo-dev/nsgo`.
- **`extraction-candidate`**: Self-contained higher-level components, optional platform bridges, or vendor-specific tooling that depend only on public NSGo contracts (`core`, `base`, `toolplugin`, `project`). Extract to a separate module/repository when any of these triggers apply:
  1. It introduces heavy third-party or non-Go runtime dependencies that bloat core `go.mod` or CI times.
  2. Its release cadence or breaking-change velocity needs to move faster than NSGo's core releases.
  3. It targets a vendor-specific ecosystem (such as a specific store API or mini-program platform) with separate maintainer ownership.
- **`external-module`**: Already developed outside the core repository against NSGo's public APIs and `toolplugin` contract:
  - [`github.com/nsgo-dev/game`](https://github.com/nsgo-dev/game) — 2D/3D Go game framework built on `core`, `gpu`, `audio`, and `gamepad`.
  - [`github.com/nsgo-dev/nsgo-tsx`](https://github.com/nsgo-dev/nsgo-tsx) — TSX compiler, signed package distribution, capability sandbox, and `nsgo` tool plugin.

## Maintenance ownership

- **`core-maintainers`**: Own all Tier 1 targets and features plus shared core infrastructure (`core`, `base`, `ui`, `cmd/nsgo`, release engineering). Responsible for merge-queue health, Go version floor bumps, security updates, and release sign-off.
- **Area / feature owners**: Designated maintainers for Tier 2 domains (editors, media, cloud/updates, store publishing) who review changes and fix regressions in follow-up releases.
- **`platform-experimental`**: Best-effort maintainers and contributors driving Experimental targets (`tui`, `miniprogram`, `minigame`, `harmonyos`) and experimental packages (`nativeext`, `keyboard`, `screencapture`, `camera`).

## Automated enforcement

`internal/moduletest/support_tiers_test.go` (`TestSupportTiersManifest`) parses `support-tiers.yaml` strictly (`KnownFields(true)`) and enforces:

1. All 12 canonical targets from `platform-capabilities.yaml` are classified, with matching backend `package` directories and no contradiction between tier (`tier1`/`tier2` vs `experimental`) and `platform-capabilities.yaml` `maturity` (`production` vs `experimental`).
2. All Tier 1 targets declare `blocks_release: true`, explicit CI/test/performance/compatibility/accessibility/ownership gates, required CI workflows, and non-`unsupported` `CanvasNode` accessibility with automated tests in `accessibility-capabilities.yaml`.
3. Every `experimental` target and feature declares `blocks_release: false`.
4. Every public library package in `api-stability.yaml` belongs to exactly one feature area in `support-tiers.yaml`, with `tier1`/`tier2` owning only `stable` packages and `experimental` owning only `experimental` packages.
5. Every `perf-budgets.yaml` profile is referenced by its owning target in `support-tiers.yaml` (and vice versa).
6. Every referenced manifest, workflow, documentation file, and backend package directory exists on disk.
