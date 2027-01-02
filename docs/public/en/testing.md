---
title: Testing
description: Test an app the way a user uses it, headless or in a native window.
group: Toolchain
order: 56
---

## A test

`nsgotest` starts the app without a window. A test finds controls by their text, role or test ID and uses them as a person would:

```go
func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestPress(t *testing.T) {
	app := nsgotest.Start(t, Root)
	count := func() int {
		t.Helper()
		text := app.Find("id:presses").Text
		var n int
		if _, err := fmt.Sscanf(text, "Pressed %d", &n); err != nil {
			t.Fatalf("reading the count from %q: %v", text, err)
		}
		return n
	}
	before := count()
	app.Press("role:button Press me")
	if after := count(); after != before+1 {
		t.Fatalf("after one press got %d, want %d", after, before+1)
	}
}
```

Read the starting count because someone may have pressed the button in the target window. Checking the increment catches a button that counts one press twice.

`TestMain` must call `nsgotest.Main`, which lets the same tests run on real platforms. For setup and teardown around the tests, use `MainFunc`:

```go
func TestMain(m *testing.M) {
	nsgotest.MainFunc(func() int {
		setup()
		defer teardown()
		return m.Run()
	})
}
```

An app started with a function, `nsgo.Run(func(app *core.Scope) {...})`, is tested with `nsgotest.StartApp`. An agent can also [record a test](debugging.md#record-a-test) for you.

## Finding views

| Selector | Finds |
| --- | --- |
| `text:Save` | A view showing that text |
| `id:save` | A view's `TestID` |
| `role:header Inbox` | A role, with a name |
| `label:Delete` | An accessible label |
| `id:list >> text:Milk` | A match inside another |

`app.Find` returns the one match, `app.Exists` checks, and `app.Texts` lists text. `app.LayoutTree` returns every view as a tree, with its frame and whether it is hidden or clipped, and `app.SpanStyle("id:price")` reads the span whose `TestID` is `price`.

## Steps

- **Press and type**: `Press`, `DoublePress`, `LongPress`, `Type`, `Clear`, `Key("mod+a")`, `DragCaret`. `Type` gives the field the text as written, without the keyboard's corrections or capitals.
- **Pointer**: `Hover`, `RightClick`, `RightClickAt`, `Drag`, `DragTo`, `LongPressDrag`, `Touch`, `TouchWith` (a pen with its pressure and tilt), `Pan`, `SwipeAction`, `Pinch`, `Wheel`, `Scroll`, `Fling`, `ScrollIntoView`.
- **Input methods**: `Compose` composes text in a field, `Commit` commits it and `Compose` with `""` cancels it. Headless, `OnChange` hears only what is committed, as on Windows and Linux. Pass `nsgotest.InlineComposition()` to `Start` or `StartApp` to have the text hold what is composed and `OnChange` hear it, as on macOS, iOS, Android and the web ([values set while composing](forms.md#values-set-while-composing)). Test both when a component combines `Value` with `OnCompositionChange`.
- **Focus**: `Focus`, then `Key("Return")`. A closed modal gives the focus back to what had it.
- With an iOS environment, `Ref.Undo` and `Ref.Redo` exercise a focused editor's `IOS.HistoryActions` headless. Test UIKit's own undo history on a target.
- **Menus and alerts**: `ChooseMenu`, `ChoosePopup`; under an iOS `Environment`, `Press` on a `base.MenuButton` opens its menu (`View.Menu`) as `app.PopupMenu` for `ChoosePopup`, as `LongPress` and `RightClick` do the system's context menu of a `ui.ContextMenu` under `ui.Adapt.System` (`View.ContextMenu`); `Alerts()` lists alerts, `Answer` picks an action and `AnswerInput` types into an alert's field first, which a watch's environment does not show. An unanswered alert gets its cancel action.
- **Navigation and back gestures**: `Back`, `HeaderBack`, `SwipeClose`, and headless predictive back `StartBack(edge, progress)` (`Progress`, `Cancel`, `Finish`, and `BackPreview()`).
- **Windows and tray**: `Surfaces()` lists windows, panels and tray views; `Surface("title:Settings")` acts on one, and `Surface.Window()` reads the window commands it sent. `Trays()` and `Tray("index:0")` inspect live tray icons (`Title`, `Tooltip`, `Icon`, `Template`, `HasView`, `Visible`, `Surface`), and `ClickTray` invokes primary or secondary tray clicks headless and on macOS, Windows and Linux targets. `CloseWindow`, `RequestQuit` and `RequestRestart` test closing and restarting.
- **System**: `HotKey("mod+shift+6")` presses a registered global shortcut (`HotKeyTaken` and `HotKeyUnsupported` simulate failures), `OpenLinks`, `ReceiveShare`, `DropFiles`, `DragFilesOut`, and the requests the app made, such as `app.Shares`, `app.RecentFiles` (`RecentFilesCleared`), `app.FilePicks` and `app.DirectoryPicks` (`PickImages`, `PickFiles` and `PickDirectories` answer headless and on macOS, Windows and Linux targets without opening a system panel).
- **Saving files**: Headless and on macOS, Windows and Linux, set `app.SaveFile` to return a path in `t.TempDir()`. A nil hook or an empty path cancels. `app.Saves` records requests even if the app refuses the destination. Wait for completion before checking the saved bytes.
- **Picker errors**: `app.SetPickError(err)` makes the file, media, folder and save pickers fail with `err` until it is set to nil, wherever their hooks answer. The requests are still recorded.
- **Updates**: `app.Update` answers a check, `app.DownloadUpdate` a download with its progress and error, and `app.InstallPackage` an install, all headless ([Test an update](#test-an-update)).
- **Game controllers**: `ConnectGamepad`, `SetGamepadButton` and `SetGamepadAxis`.
- **From the app's side**: `app.Post(fn)` runs code on the app's goroutine.

Headless steps turn view pacing off so they reach every view. Pass `nsgotest.ViewPacing()` to `Start` or `StartApp` to keep lazy `Each` row placeholders and native view culling active; under `-target`, tests with `ViewPacing()` skip because test hosts disable view pacing while observing batches.

Each step waits until the app settles and its finite animations end; endless animations and periodic video or audio playback progress updates do not hold a step (the model still applies them). A transition that starts between steps, as when a goroutine closes a dialog, ends before the next step acts. On a target, other continuous commits within 100 ms still wait up to 5 seconds unless you start with `nsgotest.Measure()`. There a step scrolls its view into sight first, as a user would, and fails when the scroll view stops short of it.

### Fakes

- `nsgotest.NewHTTPTransport` answers HTTP requests in the process, headless and on the web.
- `nsgotest.SystemProxy` stands for the system's proxy settings that `systemproxy.ForRequest` reads.
- `nsgotest.AssetReader` replaces the bundled asset reader in headless tests (skips under `-target`), allowing tests to simulate chunked progress for `Scope.ReadAssetWith`.
- `nsgotest.Storage` starts with saved data; `nsgotest.Environment` sets the platform, appearance, idiom and more; `nsgotest.Locale` and `nsgotest.Idiom` set one thing. Headless runs leave primary selection off by default; opt in with `core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, PrimarySelection: true, PrimaryPaste: true}` and inspect `App.PrimarySelection`; targets pin both fields.
- `nsgotest.LaunchedWith(nsgotest.Launch{Links: []string{"myapp://settings"}})` starts the app as the system does for a link, a file (`Files`) or `nsgo.LaunchData` (`Data`), so a test can check which page a cold start ends on. `app.Launch` hands the same to an app already running. Both run headless.
- `nsgotest.VerticalBarEdge` sets the initial vertical bar edge. On a target, `app.SetVerticalBarEdge` changes just that edge without replacing other settings; pass `core.VerticalBarUnspecified` to use the platform's edge.
- `nsgotest.InterfaceOrientation` sets the initial interface orientation. On a target, `app.SetInterfaceOrientation` changes just the orientation without replacing other settings; pass `0` to use the platform's orientation.
- Headless runs use the phone idiom; pass `nsgotest.Idiom(core.IdiomDesktop)` for desktop layouts.

### Test an update

An app that shows [its own update UI](building/publishing.md#your-own-update-ui) can be tested headless through every step:

```go
app := nsgotest.Start(t, Root, nsgotest.Environment(core.Environment{OS: core.OSLinux}))
app.Update = func(bool) core.UpdateCheck {
	return core.UpdateCheck{App: "Hello", Current: "1.0", Version: "1.1", Download: "https://example.com/hello-1.1.deb", Size: 1000}
}
finish := make(chan error)
app.DownloadUpdate = func(_ context.Context, _ core.UpdateCheck, progress func(loaded, total int64)) error {
	progress(400, 1000)
	return <-finish
}
app.Press("text:Update")
app.WaitFor("text:40%", 5*time.Second)
finish <- nil // or an error, such as context.Canceled for a cancelled download
app.WaitFor("text:Restart to update", 5*time.Second)
```

- `app.HoldUpdates = true` keeps each check running, with `updater.Status(cx).Checking` true, until `app.AnswerUpdate(core.UpdateCheck{...})` answers it, to look at a busy button.
- Without `DownloadUpdate`, each download succeeds at once.
- `app.InstallPackage` returns an install's error, and `app.Installs` lists the packages installed. `app.Restarts` counts the restarts `updater.Install` asks for.
- `app.RequestQuit(false)` quits as the user does, which installs what `updater.InstallOnQuit` readied.
- Each app has its own answers, so the tests can run in parallel.

## Time

The app runs on a test clock that starts at 2026-01-01 and moves only when the test moves it. `app.Advance(d)` runs timers as they come due. `app.FastForward(d)` jumps ahead.

- Time the app with `cx.Now()` and `cx.WallTime()`, not `time.Now()`, so tests can move it.
- Wait for work from other goroutines with `app.WaitFor`, `WaitForGone` or `WaitUntil`; their timeouts are real time, and headless they pace pending future timers and endless animations 1:1 with real time while waiting so background results land before the virtual budget runs out. When an app asks for frames without end and uses it up, a result that is posted still moves the clock on with real time until the timeout.
- `nsgotest.WallTime(t0)` sets today's date, for screens that depend on it.
- `nsgotest.ManualFrames()` stops animations so you can inspect them midway with `Advance`.
- `nsgotest.DisplayRate(120)` sets the simulated headless display refresh rate in Hz (60 Hz by default). `app.PreferredFrameRate()` and `Surface.PreferredFrameRate()` return the `core.FrameRateRange` the app last requested for that surface.

## Run the tests

```sh
nsgo test
```

- `-v` (or `-- -v` headless) prints each test's log output (`t.Log`, `t.Logf`, stdout) under its line, for passing and skipped tests as well as failures.
- `-run` picks tests; `-failfast` stops at the first failure.
- `-junit report.xml` writes a report; `-trace` prints each step's updates.
- `-bench REGEXP` runs benchmarks and prints each result line (with `-v`, any `b.Log` output under it); pass `-- -benchmem` for allocations, or `-json` before the path to stream `go test -json` to stdout for tools such as `benchstat`.
- `nsgo test . ./cmd/...` takes package patterns; with none, it tests everything below.
- `-race`, `-count` and `-cover` go before the path too; other flags after `--` go to `go test`: `nsgo test -race ./pkg -- -shuffle=on`. Headless, everything after `-args` goes to the test binary.
- `-tags a,b` before the path adds build tags to those of `GOFLAGS` and `nsgo.yaml`, headless and on a target. A later `-- -tags=x` replaces them headless, as `go test`'s does, but keeps those of `-tags`.
- `-timeout 20m` before the path sets Go's timeout for each package; `-timeout 0` disables it. If omitted, Go's default applies. A later `-- -timeout=30m` overrides it.
- Fuzz with `nsgo test ./pkg -fuzz FuzzX -fuzztime 3s`.

Touch signals and scopes only from the app's goroutine; use `cx.Post` from workers. Tests catch violations.

## Run on a platform

The same tests run in a real window, with the platform's own input:

```sh
nsgo test -target macos
```

On macOS, the window appears on screen by default. Use `nsgo test -target macos -offscreen` to exercise a single hidden native window while working in another app. Primary clicks, drags, scrolling and view captures work offscreen; a press on a `WindowDrag` area, such as `ui.SidebarShell`'s header, leaves the window where it is. AppKit redraws the view for captures, so use a visible run to check the desktop composite or window focus.

`-offscreen` requires `nsgotest.Main` or `nsgotest.MainFunc` and cannot be combined with `-activate` or `-fps`. Unsupported operations, including text fields, anchored overlays (`core.Overlay` with an `Anchor`), key steps, panels and system dialogs, fail the test. The window is not drawn after such an operation, so the next step, query or screenshot ends the test and names it. The flag controls NSGo's test host only. Code that calls system APIs directly can still affect the desktop.

Targets include `macos`, `windows`, `linux`, `tui`, `web`, `ios`, `ios_simulator`, `tvos_simulator`, `watchos_simulator`, `android` and `harmonyos`.

- Tests outside the app's main package need `_ "github.com/nsgo-dev/nsgo"` in a test file to link the platform host; without it, desktop, web and simulator targets warn and run headless.
- On `macos`, `windows`, `linux` and `tui`, tests run in the package's directory, as `go test` runs them, so `os.ReadFile("testdata/golden.json")` works. On `web`, simulators, phones and `harmonyos` they run elsewhere: embed fixtures with `//go:embed testdata`, or ship them under `resources/` and read them with `cx.ReadAsset`.
- As each test ends, the app and its surfaces run their scope `Cleanup` functions before the next test starts. This does not simulate a window close or an app quit.
- `app.Screenshot("en/library")` saves a PNG under `.nsgo/test/screenshots/<target>/`. `app.Capture()` returns the image. Both also capture windows and panels opened with `ExcludeFromCapture` on target runs, while `Scope.Capture` still refuses excluded surfaces as in shipped apps.
- On macOS, `-activate` lets a visible test app take keyboard focus when a test needs it. When a native macOS test fails, `nsgotest` includes the GUI session lock state (`locked`, `unlocked`, or `unknown`) without logging user identifiers so locked-screen input delivery failures stand out from app regressions.
- On phones, tests install beside your app and are removed afterwards.
- Each test on `ios_simulator` starts without a hardware keyboard, so a focused field shows the software keyboard. A test's `Key` connects one, as on a device, and fields focused after it in that test show none.
- When a simulator app crashes in a test, the failure shows why and the crashed thread's native frames, from the crash report macOS writes.
- `-timeout` sets each test's deadline, three minutes by default.
- `-env KEY=VALUE` passes a variable to the tests, even on a phone.
- `NSGO_TEST_TIMEOUT_SCALE=4 nsgo test` gives `WaitFor`, `WaitForGone`, `WaitUntil` and the other real-time limits of `nsgotest` four times as long, for a slow machine such as a CI runner. It works headless and on every target. A wait still returns as soon as its condition holds, and the app's clock behaves the same. `go test` and `-timeout` keep their own deadlines, so raise those too when waits are long.
- `nsgotest.Measure()` runs on the real clock, to measure speed; `app.Mark` labels readings and `nsgotest.ProcessMemory()` reads memory.
- Inside a web view, `page.SendInput(core.WebClick(...))` sends real clicks and keys; `Env.CanSendWebInput` says what the platform supports.
- On the web, the test browser has fake microphones and cameras and allows them without asking.
- On the web, each test runs in a browser context of its own, two at once by default. `-- -parallel=N` sets how many (and still limits `t.Parallel` inside each test), and `-failfast`, `-fps` and `-trace` run them one at a time.
- For tests that need only the test server's origin, `NSGO_WEB_TEST_POOL=1 go tool nsgo test -target web` reuses one browser context and compiled WebAssembly module per worker. Each test gets a fresh tab. The runner clears the test origin's storage, cookies and permissions between tests. Other origins' storage and the HTTP cache can persist.
- `nsgotest.RunBackendContract` runs the shared cross-backend contract suite (lifecycle/disposal, clipping/hit-testing, focus/unmount, gestures/input, accessibility parity, and deterministic fallbacks); single-app targets can invoke each `Contract*` helper in its own test function.
- `nsgotest.RunTextIMECorpus` runs the shared Unicode, selection, and IME composition corpus (CJK preedit/commit/cancel, multi-codepoint Emoji ZWJ & skin tones, RTL/BiDi selection, focus loss, external value updates, what a value set mid-composition becomes, and window teardown mid-composition); pass `-env NSGO_REQUIRE_IME=1` on CI runners with IMEs installed to fail instead of skipping when no host IME can compose.

Put NSGo's flags before the directory: `nsgo test -target web ./app`.

### A server beside web tests

A test in a browser cannot listen on a port, and its page gets a free one in each run. When your tests need a server that checks the page's origin, let `nsgo test` start it:

```sh
nsgo test -target web -server 'go run ./cmd/testserver' ./app
```

The command runs in the current directory, before any test loads, and stops after the last. It finds these variables in its environment, and the tests read the same ones with `os.Getenv`:

- `NSGO_TEST_PAGE_ORIGIN`: the test page's origin, such as `http://127.0.0.1:38343`, which web tests get without `-server` too
- `NSGO_TEST_SERVER_ADDR`: the address to listen on, such as `127.0.0.1:40165`, free in each run, so parallel runs do not clash

```go
origin := os.Getenv("NSGO_TEST_PAGE_ORIGIN")
http.ListenAndServe(os.Getenv("NSGO_TEST_SERVER_ADDR"), game.Handler(game.AllowOrigins(origin)))
```

The tests start once the server accepts connections. The run fails when the command exits first or does not listen within two minutes.

## Drawings without a window

`View.Drawing` is a read-only snapshot of a canvas's recorded drawing. `View.Ops` has the operations with animated arguments applied. Save either field (or `Drawing.Ops`) before a step to compare it with the latest frame afterward; saved values stay valid after redraws or when the canvas unmounts.

`nsgotest.Render` turns a recorded drawing into an image without a window, to compare pixels:

```go
img, err := nsgotest.Render(app.Find("id:score").Drawing, core.Size{Width: 600, Height: 800}, 2)
```

- `nsgotest.PlatformTextEngine()` uses the system's real text metrics on desktops.
- `GPUReadPixels` reads a GPU view's pixels; the software GPU is exact on one architecture, so allow a small tolerance across machines.
- `nsgotest.NoGPU()` tests the fallback without a GPU, and `nsgotest.NoCanvasShaders()` the one for canvases that cannot shade (`Env.SupportsCanvasShaders`).
- `nsgotest.NoGPUCompute()` gives GPU views only the features and limits that WebGL 2 and OpenGL ES 3.0 both have without extensions: no compute, no compressed textures, no 16-bit normalized textures, one color target, and 32-bit float textures that shaders read with `textureLoad` alone, which `Device.SupportsFormatUsage` tells.
- `nsgotest.EditGPUFeatures` turns single features off, compute left on, and changes what `NoGPUCompute` leaves:

  ```go
  nsgotest.EditGPUFeatures(func(f *nsgotest.GPUFeatures) { f.ExtendedFormats = false })
  ```
- `nsgotest.GPUSDRWhiteScale(2.5)` starts the GPU views in `gpu.ColorSpaceExtendedLinearSRGB` as on a display whose SDR white has that value, and `app.SetGPUSDRWhiteScale(selector, 6)` changes one as the SDR brightness slider does ([displays](windows.md#displays)).
- `nsgotest.TranslateShader` checks a shader compiles for every backend.

`gpu.NewHardwareRenderer` draws on the GPU without a window. For compute passes and ray queries alone, `gpu.NewComputeRenderer` picks the API that computes best: Metal on macOS and iOS, and Vulkan on Windows, Linux and Android. Its device may not draw: `Device.SupportsRenderPasses()` is then false, and `CreatePipeline` returns a `gpu.ErrUnsupported` error.

Both refuse drivers that draw on the CPU, so on a machine without a GPU, such as most CI runners, they return `gpu.ErrUnsupported`. To run the real backend and your translated shaders there, let the renderer take one:

```go
r, err := gpu.NewHardwareRendererFromConfig(256, 256, gpu.HardwareRendererConfig{
	DepthFormat: gpu.FormatDepth24Plus,
	Adapter:     gpu.AdapterHardwareFirst,
})
```

| `Adapter` | Takes |
| --- | --- |
| `gpu.AdapterHardware` (default) | A GPU alone |
| `gpu.AdapterHardwareFirst` | A GPU, or a software driver where there is none |
| `gpu.AdapterSoftware` | A software driver, even beside a GPU, to draw on your machine what CI draws |

The software drivers are Mesa's llvmpipe (OpenGL) on Linux, which needs Mesa's EGL installed, and WARP (Direct3D 11) on Windows. `gpu.NewComputeRendererFromConfig` takes the same `Adapter` and prefers a software Vulkan driver, such as Mesa's lavapipe. macOS and iOS have none. `Device.Adapter().Software` tells which kind you got, such as to allow a wider tolerance.

Compute passes and `Device.ReadBuffer` run on the software renderer, on a `gpu.NewComputeRenderer`, and on a `gpu.NewHardwareRenderer` on macOS and iOS (Metal), Windows (OpenGL 4.3+ via WGL, falling back to Direct3D 11 feature level 11_0+), and Linux (OpenGL 4.3+ / OpenGL ES 3.1+), whose devices report `SupportsCompute()`; elsewhere a hardware renderer reports it false, so check it and fall back to the software renderer. Set `PreciseMath: true` on `gpu.ComputePipelineDesc` or `gpu.PipelineDesc` when a shader relies on IEEE-754 NaN/infinity comparisons or non-contracted multiply-add (Metal compiles with safe math and `#pragma STDC FP_CONTRACT OFF`, Direct3D 11 with `D3DCOMPILE_IEEE_STRICTNESS`, and the software renderer always follows IEEE-754). Vulkan stops contraction everywhere but keeps NaN and infinity only on devices that support it, desktop OpenGL 4.3+ only stops contraction, and earlier OpenGL, OpenGL ES, WebGL 2 and WebGPU ignore the field.

Ray queries run in compute, vertex and fragment shaders on the software renderer and on Metal with Apple silicon, and in compute shaders on `gpu.NewComputeRenderer`'s Vulkan device where the GPU traces rays, where `Device.SupportsRayQuery()` reports true; `Device.SupportsHardwareRayQuery()` (`Features.RayQueryHardware`) further distinguishes dedicated ray-tracing hardware (Metal Apple9+, A17 Pro and M3+, and Vulkan) from shader-core traversal (Apple7/Apple8 and the software renderer). Build a `gpu.BLAS` from triangle buffers and a `gpu.TLAS` from its instances with the encoder's `BuildBLAS` and `BuildTLAS` (`RefitBLAS` and `RefitTLAS` after moving vertices or instances), bind the TLAS as a `BindingAccelerationStructure`, and trace it in WGSL after `enable wgpu_ray_query;` with `ray_query`, `rayQueryInitialize`, `rayQueryProceed` and `rayQueryGetCommittedIntersection`. Elsewhere `SupportsRayQuery()` is false and creating a BLAS or TLAS, or a render or compute pipeline that uses ray queries, returns a `gpu.ErrUnsupported` error.

`gpu.NewSoftwareRenderer` draws in pure Go, without a GPU. To test how your code does on a lesser device, `gpu.NewSoftwareRendererFromConfig` takes the swapchain's color and depth formats, its sample count, the device's features and the frames in flight together:

```go
r := gpu.NewSoftwareRendererFromConfig(256, 256, gpu.SoftwareRendererConfig{
	ColorFormat: gpu.FormatRGBA16Float,
	SampleCount: 4,
	Features:    &gpu.Features{MSAA4x: true}, // no compute, no extended formats
})
defer r.Close()
```

A `SampleCount` of 4 needs `MSAA4x` in `Features`; without it the swapchain has one sample. `Device.SurfaceSampleCount` reports what it got.

On a standalone `gpu.SoftwareRenderer`, readbacks and decoded texture sources arrive inline by default. With `SetPipelined(true)`, call the renderer's `WaitIdle` to receive them on your goroutine, as with `gpu.HardwareRenderer`. Closing the renderer or switching pipelining off also delivers pending results. A frame fence alone does not run callbacks.

## Widgets and Live Activities

`nsgotest.Widgets(true)` records what the app publishes; `app.Widgets()` reads the timelines, `app.WidgetTimeline(kind, config)` what a configured widget shows and `app.WidgetOptions(kind, parameter)` the options it offers. `nsgotest.PlacedWidgets(...)` sets the widgets `widget.Placements` reports as the app starts, and `app.SetPlacedWidgets(...)` while it runs. `nsgotest.LiveActivities(true)` records Live Activities; `app.LiveActivities()` reads them. Passing `false` tests the unavailable case.

## Media reports

`app.Play(selector, core.VideoInfo{Duration: time.Second})` reports a video loaded, `app.FirstFrame(selector)` reports that its first video frame is ready to display (`OnFirstFrame`), and `app.VideoError(selector, message, reason)` reports a mounted video failing (`core.Video.OnError` receives a `*core.MediaError`). `app.NowPlaying()` reads what the app published to the system's media controls, and `app.MediaCommand` sends it a command.

## TSX tests

An NSGo TSX app's `*.test.tsx` files run with its Go tests; see [NSGo TSX](https://github.com/nsgo-dev/nsgo-tsx).
