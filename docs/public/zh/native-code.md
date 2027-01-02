---
title: 原生代码
description: 在各平台上调用系统 API、附带库和显示原生视图。
group: 工具链
order: 58
---

写平台代码之前，先看看 NSGo 的[平台服务](services.md)，再找找纯 Go 的库。剩下的放进按目标构建的文件里：

| 平台 | 系统调用 | 你自己的库 | 你自己的视图（`core.Native`） |
| --- | --- | --- | --- |
| macOS、iOS、tvOS | purego 及其 `objc` 包 | 在 [`nsgo-natives.yaml`](native-libraries.md) 中声明的 dylib 或框架 | `NSView` 或 `UIView` |
| Windows | `syscall`、COM | 在 `nsgo-natives.yaml` 中声明的 DLL | 子窗口 |
| Linux | purego | 在 `nsgo-natives.yaml` 中声明的 `.so` | `GtkWidget` |
| Android | 经由 Java 类 | [`android.classes`](building/configuration.md#android-原生类) 中的 Java | `View` 类 |
| Web | `syscall/js`；页面的宿主模块 | 宿主模块导入的 JavaScript | DOM 元素 |
| 终端 | 纯 Go | — | `core.TerminalRenderer` |
| HarmonyOS、watchOS、小程序 | 只有纯 Go | — | — |

这些都做不到的事，比如特殊的清单条目，就把应用放进[你自己的原生项目](#应用外层的原生项目)。如果桌面应用需要在 macOS、Windows 和 Linux 上于运行时加载编译好的原生插件，请参阅[原生扩展](native-extensions.md)。

## 纯 Go

只用纯 Go 包的库能为每个目标构建，所以协议、文件格式和编解码器请优先用纯 Go 库。平台规则仍然适用：在 iOS 和 macOS 上访问本地网络需要[权限](permissions.md#本地网络)，Android 上获取 Wi-Fi 组播锁需要 Java 类。

## 平台代码

把各平台的代码放在由构建标签选择的文件中，比如 `cast_darwin.go` 和 `cast_windows.go`，对外提供同一个 Go API。应用代码默认关闭 cgo；如 C 库或原生绑定确实需要，可在 `nsgo.yaml` 中用 [`build.cgo`](building/configuration.md#参数标签与链接器参数) 按目标启用。

只能在主线程调用的 API 放进原生组件：用 `nsgo.Run(root, nsgo.Component(name, factory))` 注册，用 `core.Native` 显示。`Props` 传给 `SetProp`，`Ref.Command` 传给 `Command`，`NativeContext.Emit` 传给 `OnEvent`。在线体验的 [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) 在每个平台上实现了同一个滑块。

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

自身控件会获得键盘焦点的组件（如文本框）实现 `core.NativeFocuser`。设置 `Focusable` 后，Tab 会到达该元素，`Focus` 收到 `core.NativeFocusForward`、`NativeFocusBackward` 或 `NativeFocusProgrammatic`，并返回是否把焦点交给了自己的控件。焦点离开组件的视图前，元素一直保持 `OnFocus`，离开时运行 `Blur`；首尾控件用 `NativeContext.FocusNext` 和 `FocusPrevious` 把焦点交出去。macOS、Windows、Linux、iOS、Android、Web 和终端支持这一路由。tvOS 由 UIKit 的遥控器焦点引擎（`UIFocusSystem`）而不是 Tab 顺序管理焦点，因此 `NativeFocuser` 和 `FocusNext`/`FocusPrevious` 不会在 tvOS 上运行：设置 `Focusable` 可让遥控器直接聚焦元素本身，若需让组件自身的 UIKit 子视图直接接收遥控器焦点则不要设置 `Focusable`。HarmonyOS、watchOS 和小程序不托管自定义原生组件，也不路由 `NativeFocuser`。

### 窗口句柄

`desktop.NativeWindow(cx)` 在窗口创建后给出它的系统句柄：macOS 上是 `NSWindow` 和窗口编号，Windows 上是 `HWND`，X11 上是 XID。Wayland、手机和 Web 没有句柄。在 Linux 上发起 XDG 桌面门户请求时，`desktop.PortalParent(cx)`（或 `w.PortalParent()`）在 X11 上返回 `x11:<xid>`，在 Wayland 上于窗口映射后通过 xdg-foreign 返回 `wayland:<handle>`，其他场景返回 `""`。

```go
cx.Effect(func() {
	if parent := desktop.PortalParent(cx); parent != "" {
		portalParent = parent // "x11:<xid>" or "wayland:<handle>" for XDG portals
	}
	h, ok := desktop.NativeWindow(cx) // or w.NativeHandle() for a window the app opened
	if !ok {
		return // not created yet, closed, or no handle on this platform
	}
	switch h.Kind {
	case desktop.NativeHandleAppKit:
		excluded = append(excluded, uint32(h.Handle)) // a CGWindowID for SCContentFilter
	case desktop.NativeHandleWin32:
		hwnd = h.Handle // for IGraphicsCaptureItemInterop.CreateForWindow
	}
})
```

### macOS、iOS 与 tvOS

用 purego 的 `objc` 包调用 Objective-C：

```go
//go:build darwin

import "github.com/ebitengine/purego/objc"

var sel = objc.RegisterName

func newLabel(cx *core.NativeContext) core.NativeComponent {
	view := objc.ID(objc.GetClass("UILabel")).Send(sel("new")) // NSTextField on macOS
	cx.SetSize(core.Size{Width: 220, Height: 28})
	return &label{view: view, cx: cx} // View returns view
}
```

`apple` 包提供帮助：

- `apple.NewBlock` 安全地创建 Objective-C block；请用它，不要用 `objc.NewBlock`。
- `apple.OnMain` 在主线程上运行函数。
- `apple.WithAutoreleasePool` 包住 goroutine 中的 Objective-C 调用。

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

对于只有 Swift 能用的 API，构建一个用 `@_cdecl` 导出 C 函数的 framework，在 [`nsgo-natives.yaml`](native-libraries.md) 中声明，再用 `purego.Dlopen` 加载。

### Windows

通过 `syscall.NewLazyDLL` 调用 Win32，通过 vtable 调用 COM。原生视图是一个子窗口。

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

用 `purego.Dlopen` 加载库。原生视图是一个 `GtkWidget`。`cx.Env().DisplayServer()` 返回 GDK 实际绘制的显示服务器：`"x11"`（包含 `GDK_BACKEND=x11` 下的 Xwayland）或 `"wayland"`，在非 Linux 平台上为空。

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go 不能直接调用 Java。编写一个 `View` 子类，由运行时创建，Go 组件给出它的类名：

```java
package com.example.cast;

public final class CastView extends android.view.View {
	public interface OnFoundListener { void onFound(String location); }

	public CastView(android.content.Context context) { super(context); }

	public void setOnFoundListener(OnFoundListener l) { /* keep it, call it */ }
	public void setRenderer(String location) { /* a prop */ }
	public void search(double seconds) { /* a command */ }
}
```

```go
//go:build android

type castView struct{}

func (castView) View() any           { return "com.example.cast.CastView" }
func (castView) SetProp(string, any) {}
func (castView) Command(string, any) {}
func (castView) Close()              {}
```

- 属性调用对应的 setter：`renderer` 调用 `setRenderer`。
- `ref.Command("search", []any{5.0})` 调用 `search`。
- 每个 `setOn…Listener` 把回调送到 `OnEvent`。
- 设置了 `Focusable` 时，Go 组件可以实现 `core.NativeFocuser` 并调用 `NativeContext.FocusNext` / `FocusPrevious`，或者 Java 视图本身也可以实现 `dev.oneo.nsgo.NsgoFocusable`：`focus(int)` 收到 `View.FOCUS_FORWARD`、`FOCUS_BACKWARD` 或 0，返回是否由自身控件取得了焦点；焦点离开它的视图时运行 `blur()`；首尾控件用 `NsgoView.focusPrevious(this)` 和 `NsgoView.focusNext(this)` 把焦点交出去。

用 D8 把类编译成 `.dex` 或 DEX JAR，并在 `nsgo.yaml` 中列出：

```yaml
android:
  classes: [java/cast.jar]
```

见 [Android 原生示例](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native)。

### Web

`syscall/js` 调用浏览器，原生视图是一个 DOM 元素。你自己的 JavaScript 放在 `web.host` 指定的模块中（[嵌入](embedding.md#web)）。

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### 终端

在 `nsgotui` 构建标签下用 `nsgo.Component` 注册终端组件。在组件上实现 `core.TerminalRenderer`（或由 `View` 返回），通过 `Set` 和 `Write` 向 `*core.TerminalGrid` 绘制单元格；`nsgo/` 下的名称保留。实现 `core.NativeFocuser` 并设置 `Focusable` 即可参与 Tab 焦点并通过 `NativeContext.FocusNext` 和 `FocusPrevious` 交出焦点。

### 鸿蒙、watchOS 和小程序

只能用纯 Go：这些目标不接受自定义原生组件或库，因此不适用 `core.NativeFocuser` 和 `NativeContext.FocusNext`/`FocusPrevious`（小程序会通过 `Native.OnError` 返回 `errors.ErrUnsupported`，HarmonyOS 的预构建 ArkTS 宿主仅渲染内置 `core.TabBar`）。

## 应用外层的原生项目

应用需要独立构建无法声明的东西时，用 `-embed` 构建，放进 Xcode、Gradle 或 Go 项目，或网页中。宿主和应用通过[宿主通道](embedding.md#宿主通道)通信：`cx.CallHost`、`cx.PostHost` 和 `cx.OnHostEvent`。见[嵌入](embedding.md)。
