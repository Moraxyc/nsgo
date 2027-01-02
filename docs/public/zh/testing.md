---
title: 测试
description: 像用户一样测试应用，可无窗口运行，也可在原生窗口中运行。
group: 工具链
order: 56
---

## 一个测试

`nsgotest` 在没有窗口的情况下启动应用。测试按文字、角色或测试 ID 找到控件，像人一样使用它们：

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

`TestMain` 必须调用 `nsgotest.Main`，这样同样的测试才能在真实平台上运行。测试前后需要初始化和清理时，用 `MainFunc`：

```go
func TestMain(m *testing.M) {
	nsgotest.MainFunc(func() int {
		setup()
		defer teardown()
		return m.Run()
	})
}
```

用函数启动的应用 `nsgo.Run(func(app *core.Scope) {...})` 用 `nsgotest.StartApp` 测试。智能体也能为你[录制测试](debugging.md#录制测试)。

## 查找视图

| 选择器 | 找到 |
| --- | --- |
| `text:Save` | 显示这段文字的视图 |
| `id:save` | 视图的 `TestID` |
| `role:header Inbox` | 某个角色，带名称 |
| `label:Delete` | 无障碍标签 |
| `id:list >> text:Milk` | 在另一个匹配项内部查找 |

`app.Find` 返回唯一的匹配项，`app.Exists` 检查是否存在，`app.Texts` 列出文字。

## 步骤

- **按下与输入**：`Press`、`DoublePress`、`LongPress`、`Type`、`Clear`、`Key("mod+a")`。
- **指针**：`Hover`、`RightClick`、`Drag`、`DragTo`、`Touch`、`TouchWith`（带压力和倾斜的笔）、`Pan`、`Pinch`、`Wheel`、`Scroll`、`ScrollIntoView`。
- **焦点**：`Focus`，然后 `Key("Return")`。
- 在 iOS 环境的无窗口测试里，`Ref.Undo` 和 `Ref.Redo` 可验证当前聚焦编辑器的 `IOS.HistoryActions`。UIKit 自带的撤销历史需在目标平台上测试。
- **菜单与提醒框**：`ChooseMenu`、`ChoosePopup`；在 iOS 的 `Environment` 下，`Press` 一个 `base.MenuButton` 会把它的菜单（`View.Menu`）作为 `app.PopupMenu` 打开，供 `ChoosePopup` 选择，`LongPress` 和 `RightClick` 也会这样打开 `ui.ContextMenu` 在 `ui.Adapt.System` 下的系统右键菜单（`View.ContextMenu`）；`Alerts()` 列出提醒框，`Answer` 选择操作，`AnswerInput` 先往提醒框的文本框里输入；手表的环境不显示文本框。未回答的提醒框会得到它的取消操作。
- **窗口**：`Surfaces()` 列出窗口、面板和托盘图标；`Surface("title:Settings")` 操作其中一个。`CloseWindow`、`RequestQuit` 和 `RequestRestart` 测试关闭和重启。
- **系统**：`OpenLinks`、`ReceiveShare`、`DropFiles`、`DragFilesOut`，以及应用发出的请求，比如 `app.Shares`。
- **保存文件**：在无窗口测试和 macOS、Windows、Linux 原生测试中，让 `app.SaveFile` 返回 `t.TempDir()` 下的路径。回调为 `nil` 或返回空路径时取消保存。即使应用拒绝了保存位置，`app.Saves` 也会记录请求。等操作完成后再检查写入的字节。
- **更新**：无窗口模式下，`app.Update` 应答更新检查，`app.DownloadUpdate` 以进度和错误应答下载，`app.InstallPackage` 应答安装（[测试更新](#测试更新)）。
- **游戏手柄**：`ConnectGamepad`、`SetGamepadButton` 和 `SetGamepadAxis`。
- **在应用一侧执行**：`app.Post(fn)` 在应用的 goroutine 上运行代码。

每一步都会等应用稳定、动画结束。

### 模拟

- `nsgotest.NewHTTPTransport` 在进程内应答 HTTP 请求，无窗口模式和 Web 上都能用。
- `nsgotest.SystemProxy` 代替 `systemproxy.ForRequest` 读取的系统代理设置。
- `nsgotest.Storage` 带着已保存的数据启动；`nsgotest.Environment` 设置平台、外观、设备形态等；`nsgotest.Locale` 和 `nsgotest.Idiom` 单独设置一项。
- 无窗口运行默认是手机形态；测试桌面布局请传 `nsgotest.Idiom(core.IdiomDesktop)`。

### 测试更新

展示[自定义更新界面](building/publishing.md#自定义更新界面)的应用可在无窗口模式下逐一测试更新的各个步骤：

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
finish <- nil // 或返回错误，如取消下载时返回 context.Canceled
app.WaitFor("text:Restart to update", 5*time.Second)
```

- `app.HoldUpdates = true` 让每次检查保持进行中（`updater.Status(cx).Checking` 为 true），直到 `app.AnswerUpdate(core.UpdateCheck{...})` 应答它，用来查看按钮的忙碌状态。
- 未设置 `DownloadUpdate` 时，每次下载都会立即成功。
- `app.InstallPackage` 返回安装的错误，`app.Installs` 列出已安装的包，`app.Restarts` 统计 `updater.Install` 请求重启的次数。
- `app.RequestQuit(false)` 模拟用户退出应用，会安装由 `updater.InstallOnQuit` 就绪的更新。
- 每个应用实例拥有各自的应答钩子，测试可以并行运行。

## 时间

应用运行在测试时钟上，从 2026-01-01 开始，只有测试推动时才前进。`app.Advance(d)` 在计时器到期时运行它们。`app.FastForward(d)` 直接跳过一段时间。

- 应用计时请用 `cx.Now()` 和 `cx.WallTime()`，不要用 `time.Now()`，这样测试才能推动它。
- 用 `app.WaitFor`、`WaitForGone` 或 `WaitUntil` 等待来自其他 goroutine 的工作；它们的超时是真实时间，无窗口模式下会按 1:1 真实时间推进待定计时器与无限动画，即便应用持续请求帧耗尽了虚拟时间预算，期间通过 `Post` 送达的后台结果仍会随真实时间继续推动时钟直至超时。
- `nsgotest.WallTime(t0)` 设置今天的日期，用于依赖日期的界面。
- `nsgotest.ManualFrames()` 停住动画，用 `Advance` 检查中途的状态。

## 运行测试

```sh
nsgo test
```

- `-run` 选择测试；`-failfast` 在第一个失败时停止。
- `-junit report.xml` 写出报告；`-trace` 打印每一步的更新。
- `-bench` 运行基准测试；路径前的 `-json` 透传 `go test -json` 的输出。
- `nsgo test . ./cmd/...` 接受包路径模式；不给时测试当前目录下的全部包。
- `-race`、`-count` 和 `-cover` 也可以写在路径前；其他参数写在 `--` 之后交给 `go test`：`nsgo test -race ./pkg -- -shuffle=on`。headless 下，`-args` 之后的内容都交给测试程序。
- 路径前的 `-tags a,b` 把构建标签加到 `GOFLAGS` 和 `nsgo.yaml` 的标签上，headless 和目标平台都生效。之后的 `-- -tags=x` 在 headless 下会像 `go test` 一样替换它们，但保留 `-tags` 加的标签。
- 在路径前加上 `-timeout 20m` 可设置 Go 每个包的时限；`-timeout 0` 会关闭时限。省略时使用 Go 的默认值，路径后的 `-- -timeout=30m` 则优先。
- 模糊测试：`nsgo test ./pkg -fuzz FuzzX -fuzztime 3s`。

只在应用的 goroutine 上访问 signal 和 scope；在工作 goroutine 中用 `cx.Post`。测试会发现违规。

## 在平台上运行

同样的测试可以在真实窗口中运行，使用平台自己的输入：

```sh
nsgo test -target macos
```

macOS 默认显示测试窗口。用 `nsgo test -target macos -offscreen` 可以隐藏单个原生窗口，测试鼠标主键点击、拖动、滚动和视图截图；按住 `WindowDrag` 区域（如 `ui.SidebarShell` 的标题栏）不会移动窗口。截图由 AppKit 重新绘制。要检查窗口焦点或桌面上的最终合成效果，请使用显示窗口的模式。

`-offscreen` 要求测试通过 `nsgotest.Main` 或 `nsgotest.MainFunc` 启动，不能与 `-activate` 或 `-fps` 同时使用。遇到文本输入框、锚定浮层（设置了 `Anchor` 的 `core.Overlay`）、键盘操作、面板或系统对话框时，测试会失败。此后窗口不再绘制，所以下一个步骤、查询或截图会结束测试，并指出是哪个操作。这个选项只控制 NSGo 的测试宿主。测试代码直接调用系统 API 仍可能影响桌面。

目标：`macos`、`windows`、`linux`、`tui`、`web`、`ios`、`ios_simulator`、`tvos_simulator`、`watchos_simulator`、`android` 或 `harmonyos`。

- `app.Screenshot("en/library")` 把 PNG 保存到 `.nsgo/test/screenshots/<target>/` 下。`app.Capture()` 返回图像。
- 在 macOS 上，`-activate` 允许可见的测试应用取得键盘焦点。
- 在手机上，测试安装在你的应用旁边，结束后移除。
- `-timeout` 设置每个测试的时限，默认三分钟。
- `-env KEY=VALUE` 向测试传递环境变量，手机上也可以。
- `NSGO_TEST_TIMEOUT_SCALE=4 nsgo test` 把 `WaitFor`、`WaitForGone`、`WaitUntil` 和 `nsgotest` 其他真实时间的上限延长到四倍，适合 CI 等较慢的机器，无窗口运行和所有目标都支持。条件一满足，等待仍会立即返回，应用的时钟也不受影响。`go test` 和 `-timeout` 各自的时限不变，等待较长时请一并调大。
- `nsgotest.Measure()` 使用真实时钟以测量性能；`app.Mark` 标注读数，`nsgotest.ProcessMemory()` 读取内存。
- 在网页视图中，`page.SendInput(core.WebClick(...))` 发送真实的点击和按键；`Env.CanSendWebInput` 说明平台支持哪些。
- 在 Web 上，测试浏览器有假的麦克风和摄像头，并且不询问就允许。

NSGo 的参数要放在目录之前：`nsgo test -target web ./app`。

### 与 Web 测试一起运行服务器

浏览器中的测试无法监听端口，测试页面每次运行也使用不同的空闲端口。如果测试需要一个会检查页面来源（origin）的服务器，让 `nsgo test` 来启动它：

```sh
nsgo test -target web -server 'go run ./cmd/testserver' ./app
```

命令在当前目录中运行，在加载任何测试之前启动，在最后一个测试结束后停止。命令从环境变量中读取以下两项，测试也可以用 `os.Getenv` 读取：

- `NSGO_TEST_PAGE_ORIGIN`：测试页面的来源，如 `http://127.0.0.1:38343`；不用 `-server` 时，Web 测试也能读取
- `NSGO_TEST_SERVER_ADDR`：要监听的地址，如 `127.0.0.1:40165`，每次运行都是空闲的，因此并行运行不会冲突

```go
origin := os.Getenv("NSGO_TEST_PAGE_ORIGIN")
http.ListenAndServe(os.Getenv("NSGO_TEST_SERVER_ADDR"), game.Handler(game.AllowOrigins(origin)))
```

服务器接受连接后，测试才会开始。如果命令提前退出，或两分钟内没有开始监听，运行就会失败。

## 无窗口绘制

`nsgotest.Render` 不需要窗口就把画布记录的绘制转成图像，用于比较像素：

```go
img, err := nsgotest.Render(app.Find("id:score").Drawing, core.Size{Width: 600, Height: 800}, 2)
```

- `nsgotest.PlatformTextEngine()` 在桌面上使用系统真实的文字度量。
- `GPUReadPixels` 读取 GPU 视图的像素；软件 GPU 在同一架构上结果完全一致，跨机器比较时请留出少量容差。
- `nsgotest.NoGPU()` 测试没有 GPU 时的回退。
- `nsgotest.NoGPUCompute()` 让 GPU 视图只有 WebGL 2 和 OpenGL ES 3.0 在没有扩展时共有的能力和限制：没有计算着色器、压缩纹理和 16 位归一化纹理，只有一个颜色目标，32 位浮点纹理只能用 `textureLoad` 读取（用 `Device.SupportsFormatUsage` 查询）。
- `nsgotest.EditGPUFeatures` 单独关闭某项能力并保留计算着色器，也能修改 `NoGPUCompute` 留下的能力：

  ```go
  nsgotest.EditGPUFeatures(func(f *nsgotest.GPUFeatures) { f.ExtendedFormats = false })
  ```
- `nsgotest.GPUSDRWhiteScale(2.5)` 让使用 `gpu.ColorSpaceExtendedLinearSRGB` 的 GPU 视图如同处于 SDR 白为该值的显示器上，`app.SetGPUSDRWhiteScale(selector, 6)` 则像 SDR 亮度滑块一样改变其中一个（[显示器](windows.md#显示器)）。
- `nsgotest.TranslateShader` 检查着色器能为每个后端编译。

## 小组件与实时活动

`nsgotest.Widgets(true)` 记录应用发布的内容；`app.Widgets()` 读取时间线，`app.WidgetTimeline(kind, config)` 读取某个配置的小组件显示的内容，`app.WidgetOptions(kind, parameter)` 读取它提供的选项。`nsgotest.PlacedWidgets(...)` 设置应用启动时 `widget.Placements` 报告的小组件，`app.SetPlacedWidgets(...)` 在运行中更改它们。`nsgotest.LiveActivities(true)` 记录实时活动；`app.LiveActivities()` 读取它们。传入 `false` 测试不可用的情况。

## 媒体报告

`app.Play(selector, core.VideoInfo{Duration: time.Second})` 报告视频已加载。`app.NowPlaying()` 读取应用发布到系统媒体控件的内容，`app.MediaCommand` 向它发送命令。

## TSX 测试

NSGo TSX 应用的 `*.test.tsx` 文件与 Go 测试一起运行；见 [NSGo TSX](https://github.com/nsgo-dev/nsgo-tsx)。
