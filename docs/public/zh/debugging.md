---
title: 运行与调试
description: 带热重载在任何目标上运行应用，并检查它的错误、更新、布局和性能。
group: 工具链
order: 55
---

## 运行

```sh
nsgo dev
```

`dev` 构建并打开应用，每次保存后重新构建并重启。同一次会话中，窗口保持大小、全屏状态和位置（Wayland 上位置除外），导航栈保留页面；`core.DevKeep` 可以在重启之间保留其他状态。

用 `-target` 在别处运行，用 `-device` 选择设备：

```sh
nsgo dev -target tui                # terminal cells; diagnostics in .nsgo/tui.log
nsgo dev -target web                # 在浏览器中，打开它打印的地址，端口为 -port（默认 8080）
nsgo dev -target ios_simulator      # 在 iOS 模拟器中
nsgo dev -target ios                # 在连接的 iPhone 上，由 Xcode 签名
nsgo dev -target tvos_simulator     # 在 Apple TV 模拟器中
nsgo dev -target watchos_simulator  # 在 Apple Watch 模拟器中
nsgo dev -target android            # 通过 adb 在连接的设备或模拟器上
nsgo dev -target miniprogram_wechat # 在微信开发者工具中（也支持 _qq、_alipay、_douyin）
```

`-h` 列出所有参数。`-host 127.0.0.1` 让开发服务器不对网络开放。`-port` 被占用时，开发服务器改用下一个空闲端口；`-strict-port` 或 `nsgo.yaml` 的 `dev.strict_port: true` 让 `nsgo dev` 直接退出，并说出端口和占用它的进程，适合从另一个站点登记过的源嵌入应用的页面。`--` 之后的参数在桌面或终端应用每次启动时传给它，排在引擎参数之后：`nsgo dev -- notes.md --port 42`。

更快的迭代：iOS 模拟器重新构建时只替换可执行文件；`-target android -android-host` 让 Go 在你的电脑上运行，界面在手机上显示。

### 服务

`dev.services` 在应用旁启动进程，比如数据库和你的服务器，等每个都就绪，`dev` 结束时停止它们：

```yaml
dev:
  services:
    - name: db
      run: docker compose up db              # sh -c, or cmd /C on Windows, in the project's directory
      ready: 127.0.0.1:5432                  # a host:port that accepts TCP, or an http(s) URL answering below 400
    - name: server
      run: go run ./cmd/server
      ready: http://127.0.0.1:8080/healthz
      watch: [api, server, cmd/server]       # restarts this service alone when their Go or YAML files change
  env:
    SERVER_URL: http://localhost:8080
```

- `watch` 在文件变化时重启服务。
- `dev.env` 加入本机上应用的环境变量。
- `-services=false` 跳过它们。

## Go 调试器

把 [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) 以 `dlv` 放到 `PATH` 上，然后：

```sh
nsgo dev -target native -debug
```

让编辑器连接 Delve 打印的端口。VS Code 中：

```json
{
  "name": "Attach to NSGo",
  "type": "go",
  "request": "attach",
  "mode": "remote",
  "debugAdapter": "dlv-dap",
  "host": "127.0.0.1",
  "port": 40000
}
```

GoLand 中使用 **Go Remote** 配置。每次重新构建后重新连接。适用于桌面。

## 组件预览

在 `nsgopreview` 构建标签下编写 `PreviewXxx` 函数：

```go
//go:build nsgopreview

package components

import "github.com/nsgo-dev/nsgo/core"

func PreviewEmpty(cx *core.Scope) core.Node {
    return core.Text{Content: "No items"}
}
```

```sh
nsgo dev -preview ./components
nsgo dev -target web -preview ./components
```

选择要显示的预览、语言、浅色或深色、尺寸和方向。保存时保留你的选择。这个标签让预览不进入发布构建。

## 错误

构建失败或渲染时 panic 会显示在应用上方，带复制和重新构建按钮。Command+R（其他平台是 Control+R）随时重新构建。`log.Print` 的输出显示在终端中。

`nsgo check` 检查应用、校验语言目录、对未知静态 Tailwind 类发出警告，并在代码未加保护就使用 `nsgo.yaml` 声明（或通过 `-target` 指定）的目标上标记为不支持或部分支持的 NSGo API 时发出警告；如有意使用，请通过 Go 构建标签、运行时检查（如 `cx.Env().HasWebView()`、`desktop.IsAvailable(cx)`、`cx.Env().OS()`、`runtime.GOOS` 或 `core.Show`）或 `// nsgo:allow-capability` 注释进行保护。在标志前传入多个路径（各自为目录或 `dir/...` 目录树）时，同属一个模块的会合并检查，否则依次检查。`-target all` 在 Mac 上检查所有平台，`-format json` 会将所有错误和警告作为单个 JSON 文档输出到 stdout（`version`、`ok`、`root`、`errors`、`warnings`、`diagnostics`），同时将进度行保留在 stderr。

### Apple 应用包的日志

在 Apple 平台上，Go 日志写入统一日志。在"控制台"中按 bundle ID 筛选，或：

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

不要在日志中写入机密：日志是公开的。

### Linux 网页视图

在 Ubuntu 24.04 及更新版本上，AppArmor 可能阻止 WebKitGTK 的沙盒，网页视图显示占位。请使用发行版提供的 bubblewrap 配置（比如 `bwrap-userns-restrict`），或由管理员加载一个（[示例](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)）。仅在本地开发且页面可信时，可以用 `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` 关闭沙盒。

## DevTools

```sh
nsgo dev -devtools
```

DevTools 在浏览器中打开，适用于任何目标，包括手机：

- **Elements**：视图树，显示每个视图的组件、源码行、测试选择器、样式和盒子。**Pick** 通过点按找到视图。
- **State**：你的 signal 和它们的值，可以编辑。
- **Profiler**：每次更新的耗时，以及引起更新的代码行。
- **Causal**：哪些写入运行了哪些计算。
- **Recorder**：把你的操作变成 `nsgotest` 测试。在 `Masked` 输入框中输入的内容会留成占位符，由你填写。
- **Highlight updates** 和 **Layout**：与下面的 `-highlight` 和 `-layout` 相同。

DevTools 的元素、`-trace` 和自动化把 `Masked` 输入框的文本显示为八个圆点，与长度无关。**State** 按原样显示你的 signal，包括保存密码的。

DevTools 需要 `nsgo dev` 打印的地址中的令牌，所以网络上的其他人无法访问。

### 应用内调试面板

`devtools` 包在运行中的应用里直接内嵌了一个插件式调试面板，不依赖 `nsgo dev` 服务：

```sh
nsgo dev -panel              # 不修改应用代码，自动注入应用内调试面板
nsgo build -panel            # 在独立测试包或内测包中内嵌调试面板
```

也可以在 `nsgo.yaml` 里为每次 `nsgo dev` 默认启用：

```yaml
dev:
  panel: true
```

若要在 Go 代码里自定义配置或注册插件，直接导入 `github.com/nsgo-dev/nsgo/devtools`：

```go
import _ "github.com/nsgo-dev/nsgo/devtools"
```

应用底部会出现一个悬浮 Dock 胶囊（传 `devtools.WithVisibility(devtools.VisibilityHidden)` 给 `devtools.Install` 时默认隐藏，打开后显示）；按 `Cmd+Option+Shift+D`（`Ctrl+Alt+Shift+D`）开关面板，按 `Cmd+Option+Shift+K`（`Ctrl+Alt+Shift+K`）打开命令面板。内置 **Elements**（含 **Pick** 点选与盒模型检查）、**State**（实时编辑 signal）、**Profiler**（提交耗时与热点计算）、**Causal** 和 **Logs**（自动捕获 NSGo 诊断日志和 `devtools.Log`）。应用和第三方包可以通过 `devtools.Use`（配合带命名空间的 `*devtools.Context`）注册自定义面板 Dock、嵌套命令、消息通知和共享状态。

普通 `nsgo build` 正式发布包会自动剔除面板 UI 并把所有 `devtools` 调用编译为空操作，防止误发给最终用户；打包测试包时加 `-panel`（或 `-tags nsgodevtools`）即可包含面板。

## 更新

```sh
nsgo dev -highlight
```

`-highlight` 给每次更新改动的视图画框，让范围过大的重绘一目了然。

```sh
nsgo dev -trace
```

`-trace` 打印每次更新：改动了哪些视图，以及引起更新的代码行。

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

一行代码写入多次？用 `cx.Batch` 合并。`nsgo test -trace` 在测试中打印同样的信息。

## 运行时性能分析

从运行中的应用采集 CPU、堆或执行跟踪：

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` 和 `-profile trace` 用法相同；用 `go tool pprof` 或 `go tool trace` 打开文件。

## 布局

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` 画出每个视图的边框、内边距和外边距，`grid` 画网格。读数显示窗口尺寸，标尺测量两点间距离。`Cmd+Option+Shift+L`（`Ctrl+Alt+Shift+L`）切换显示。

## 性能

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` 显示帧和更新的耗时。请用 `-release` 测量，它与 `nsgo build` 的构建方式相同。

测量启动时间：用首帧显示的时刻减去 `core.ProcessStart()`。

## 语言与外观

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # 加重音并拉长，找出未翻译和被截断的文字
nsgo dev -lang ar-XB   # 从右到左
```

见[本地化](localization.md)。

## 智能体

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` 让 AI 智能体像人一样使用运行中的应用：列出窗口、读取显示的内容、按下、输入、滚动、拖动和截图。智能体通过 `nsgo mcp` 以 MCP 连接：

```sh
claude mcp add nsgo -- nsgo mcp
```

视图用[测试选择器](testing.md#一个测试)命名。只有本机上持有 `.nsgo/automation.yaml` 中令牌的工具才能连接。

### 录制测试

智能体可以把它的操作变成测试：在第一个界面 `record`，执行步骤，然后 `export` 到 `_test.go` 文件。`nsgo test` 不需要智能体就能重放：

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

在 `Masked` 输入框中输入的文本会导出为 `<masked text>`，由你替换。

### 应用定义的 MCP 工具

`automation.Register` 给智能体提供应用自己的工具：

```go
import (
    "context"
    "encoding/json"

    "github.com/nsgo-dev/nsgo/automation"
    "github.com/nsgo-dev/nsgo/core"
)

func registerSceneTool(cx *core.Scope, sceneID *core.Signal[string]) error {
    return automation.Register(cx, automation.Tool{
        Name:        "current_scene",
        Description: "Read the ID of the active scene",
        InputSchema: json.RawMessage(`{"type":"object"}`),
        Handler: func(_ context.Context, _ json.RawMessage) (any, error) {
            return map[string]string{"id": sceneID.Get()}, nil
        },
    })
}
```

结果稍后才有时，用 `Start` 并调用一次 `reply`：

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

工具只在 `dev -automation` 和测试中存在。测试中用 `automation.Call` 调用。

## 所有构建都接受的参数

每个构建（包括打包后的应用）都接受这些参数：

| 参数 | 作用 |
| --- | --- |
| `--nsgo-fps` | 显示性能监视器 |
| `--nsgo-lang=zh-Hans` | 以某种语言启动 |
| `--nsgo-appearance=dark` | 以 `light`、`dark` 或 `system` 启动 |
| `--nsgo-os=ios` | 让 Web 构建以另一个平台运行，预览它的布局 |

```sh
./Hello --nsgo-fps                                   # Windows 和 Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

在 Web 上把它们放在查询参数中：`?nsgo-fps&nsgo-lang=de`。
