---
title: 原生程式碼
description: 在各平台上呼叫系統 API、附帶程式庫和顯示原生檢視。
group: 工具鏈
order: 58
---

寫平台程式碼之前，先看看 NSGo 的[平台服務](services.md)，再找找純 Go 的程式庫。剩下的放進按目標建置的檔案裡：

| 平台 | 系統呼叫 | 你自己的程式庫 | 你自己的檢視（`core.Native`） |
| --- | --- | --- | --- |
| macOS、iOS、tvOS | purego 及其 `objc` 包 | 在 [`nsgo-natives.yaml`](native-libraries.md) 中宣告的 dylib 或框架 | `NSView` 或 `UIView` |
| Windows | `syscall`、COM | 在 `nsgo-natives.yaml` 中宣告的 DLL | 子視窗 |
| Linux | purego | 在 `nsgo-natives.yaml` 中宣告的 `.so` | `GtkWidget` |
| Android | 經由 Java 類 | [`android.classes`](building/configuration.md#android-原生類) 中的 Java | `View` 類 |
| Web | `syscall/js`；頁面的宿主模組 | 宿主模組匯入的 JavaScript | DOM 元素 |
| 終端機 | 純 Go | — | `core.TerminalRenderer` |
| HarmonyOS、watchOS、小程式 | 只有純 Go | — | — |

這些都做不到的事，比如特殊的清單條目，就把應用程式放進[你自己的原生專案](#應用程式外層的原生專案)。

## 純 Go

只用純 Go 包的程式庫能為每個目標建置，所以協議、檔案格式和編解碼器請優先用純 Go 程式庫。平台規則仍然適用：在 iOS 和 macOS 上訪問本地網路需要[權限](permissions.md#本地網路)，Android 上獲取 Wi-Fi 組播鎖需要 Java 類。

## 平台程式碼

把各平台的程式碼放在由建置標籤選擇的檔案中，比如 `cast_darwin.go` 和 `cast_windows.go`，對外提供同一個 Go API。應用程式碼預設不啟用 cgo；如 C 函式庫或原生繫結確實需要，可在 `nsgo.yaml` 中用 [`build.cgo`](building/configuration.md#參數標籤與連結器參數) 按目標啟用。

只能在主執行緒呼叫的 API 放進原生元件：用 `nsgo.Run(root, nsgo.Component(name, factory))` 註冊，用 `core.Native` 顯示。`Props` 傳給 `SetProp`，`Ref.Command` 傳給 `Command`，`NativeContext.Emit` 傳給 `OnEvent`。線上體驗的 [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) 在每個平台上實現了同一個滑桿。

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

自身控制項會取得鍵盤焦點的元件（如文字欄位）實作 `core.NativeFocuser`。設定 `Focusable` 後，Tab 會到達該元素，`Focus` 收到 `core.NativeFocusForward`、`NativeFocusBackward` 或 `NativeFocusProgrammatic`，並回傳是否把焦點交給了自己的控制項。焦點離開元件的視圖前，元素一直保持 `OnFocus`，離開時執行 `Blur`；首尾控制項用 `NativeContext.FocusNext` 和 `FocusPrevious` 把焦點交出去。macOS、Windows、Linux、iOS、Android、Web 和終端機支援此路由。tvOS 由 UIKit 的遙控器焦點引擎（`UIFocusSystem`）而非 Tab 順序移動焦點，因此 `NativeFocuser` 和 `FocusNext`/`FocusPrevious` 不會在 tvOS 上執行：設定 `Focusable` 可讓遙控器直接聚焦元素本身，若要讓元件自己的 UIKit 子視圖直接接收遙控器焦點則不要設定 `Focusable`。HarmonyOS、watchOS 和小程式不託管自訂原生元件，也不路由 `NativeFocuser`。

### 視窗控制代碼

`desktop.NativeWindow(cx)` 在視窗建立後給出它的系統控制代碼：macOS 上是 `NSWindow` 和視窗編號，Windows 上是 `HWND`，X11 上是 XID。Wayland、手機和 Web 沒有控制代碼。

```go
cx.Effect(func() {
	h, ok := desktop.NativeWindow(cx) // or w.NativeHandle() for a window the app opened
	if !ok {
		return // not created yet, closed, or no handle on this platform
	}
	switch h.Kind {
	case desktop.NativeHandleAppKit:
		excluded = append(excluded, uint32(h.Handle)) // a CGWindowID for SCContentFilter
	case desktop.NativeHandleWin32:
		hwnd = h.Handle // for IGraphicsCaptureItemInterop.CreateForWindow
	case desktop.NativeHandleX11:
		parent = fmt.Sprintf("x11:%x", h.Handle) // an XDG portal's parent_window
	}
})
```

### macOS、iOS 與 tvOS

用 purego 的 `objc` 包呼叫 Objective-C：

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

`apple` 包提供幫助：

- `apple.NewBlock` 安全地建立 Objective-C block；請用它，不要用 `objc.NewBlock`。
- `apple.OnMain` 在主執行緒上執行函式。
- `apple.WithAutoreleasePool` 包住 goroutine 中的 Objective-C 呼叫。

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

對於只有 Swift 能用的 API，建置一個用 `@_cdecl` 匯出 C 函式的 framework，在 [`nsgo-natives.yaml`](native-libraries.md) 中宣告，再用 `purego.Dlopen` 載入。

### Windows

透過 `syscall.NewLazyDLL` 呼叫 Win32，透過 vtable 呼叫 COM。原生檢視是一個子視窗。

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

用 `purego.Dlopen` 載入程式庫。原生檢視是一個 `GtkWidget`。

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go 不能直接呼叫 Java。編寫一個 `View` 子類，由執行時建立，Go 元件給出它的類名：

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

- 屬性呼叫對應的 setter：`renderer` 呼叫 `setRenderer`。
- `ref.Command("search", []any{5.0})` 呼叫 `search`。
- 每個 `setOn…Listener` 把回呼送到 `OnEvent`。
- 設定了 `Focusable` 時，Go 元件可以實作 `core.NativeFocuser` 並呼叫 `NativeContext.FocusNext` / `FocusPrevious`，或者 Java 視圖本身也可以實作 `dev.oneo.nsgo.NsgoFocusable`：`focus(int)` 收到 `View.FOCUS_FORWARD`、`FOCUS_BACKWARD` 或 0，回傳是否由自身控制項取得了焦點；焦點離開它的視圖時執行 `blur()`；首尾控制項用 `NsgoView.focusPrevious(this)` 和 `NsgoView.focusNext(this)` 把焦點交出去。

用 D8 把類編譯成 `.dex` 或 DEX JAR，並在 `nsgo.yaml` 中列出：

```yaml
android:
  classes: [java/cast.jar]
```

見 [Android 原生範例](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native)。

### Web

`syscall/js` 呼叫瀏覽器，原生檢視是一個 DOM 元素。你自己的 JavaScript 放在 `web.host` 指定的模組中（[嵌入](embedding.md#web)）。

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### 終端機

在 `nsgotui` 建置標籤下以 `nsgo.Component` 註冊終端機元件。在元件上實作 `core.TerminalRenderer`（或由 `View` 回傳），以 `Set` 和 `Write` 向 `*core.TerminalGrid` 繪製儲存格；`nsgo/` 下的名稱為保留名稱。實作 `core.NativeFocuser` 並設定 `Focusable` 即可參與 Tab 焦點並透過 `NativeContext.FocusNext` 和 `FocusPrevious` 交出焦點。

### 鴻蒙、watchOS 和小程式

只能用純 Go：這些目標不接受自訂原生元件或程式庫，因此不適用 `core.NativeFocuser` 和 `NativeContext.FocusNext`/`FocusPrevious`（小程式會透過 `Native.OnError` 回報 `errors.ErrUnsupported`，HarmonyOS 的預建 ArkTS 宿主僅繪製內建 `core.TabBar`）。

## 應用程式外層的原生專案

應用程式需要獨立建置無法宣告的東西時，用 `-embed` 建置，放進 Xcode、Gradle 或 Go 專案，或網頁中。宿主和應用程式透過[宿主通道](embedding.md#宿主通道)通訊：`cx.CallHost`、`cx.PostHost` 和 `cx.OnHostEvent`。見[嵌入](embedding.md)。
