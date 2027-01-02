---
title: Native code
description: Call system APIs, ship libraries and show native views on each platform.
group: Toolchain
order: 58
---

Before writing platform code, check NSGo's [platform services](services.md) and look for a pure-Go library. What remains goes in files built for each target:

| Target | System calls | A library of your own | A view of your own (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego and its `objc` package | A dylib or framework in [`nsgo-natives.yaml`](native-libraries.md) | An `NSView` or `UIView` |
| Windows | `syscall`, COM | A DLL in `nsgo-natives.yaml` | A child window |
| Linux | purego | A `.so` in `nsgo-natives.yaml` | A `GtkWidget` |
| Android | Through a Java class | Java in [`android.classes`](building/configuration.md#android-native-classes) | A `View` class |
| Web | `syscall/js`; the page's host module | JavaScript the host module imports | A DOM element |
| Terminal | Pure Go | — | A `core.TerminalRenderer` |
| HarmonyOS, watchOS, mini programs | Pure Go only | — | — |

For what none of these can do, such as an unusual manifest entry, put the app in a [native project of your own](#a-native-project-around-the-app). For runtime-loaded desktop plugins in macOS, Windows, and Linux apps, see [Native extensions](native-extensions.md).

## Pure Go

A Go library that uses only pure-Go packages builds for every target, so prefer one for protocols, file formats and codecs. Platform rules still apply: local network access needs [permission](permissions.md#the-local-network) on iOS and macOS, and Android needs a Java class for a Wi-Fi multicast lock.

## Platform code

Put each platform's code in files its build tags select, such as `cast_darwin.go` and `cast_windows.go`, behind one Go API. App code builds without cgo by default; opt in per target with [`build.cgo`](building/configuration.md#flags-tags-and-linker-flags) in `nsgo.yaml` when a C library or binding requires it.

Main-thread-only APIs go in a native component: register it with `nsgo.Run(root, nsgo.Component(name, factory))` and show it with `core.Native`. `Props` reach `SetProp`, `Ref.Command` reaches `Command`, and `NativeContext.Emit` reaches `OnEvent`. The gallery's [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) build one slider on each platform.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

A component whose own controls take the keyboard focus, such as a text field, implements `core.NativeFocuser`. With `Focusable` set, Tab reaches the element, and `Focus` hears `core.NativeFocusForward`, `NativeFocusBackward` or `NativeFocusProgrammatic` and reports whether it focused a control of its own. The element keeps `OnFocus` until the focus leaves the component's views, when `Blur` runs; its first and last controls hand the focus on with `NativeContext.FocusNext` and `FocusPrevious`. macOS, Windows, Linux, iOS, Android, the web and terminals route it. tvOS leaves focus movement to UIKit's remote focus engine (`UIFocusSystem`) instead of a Tab order, so `NativeFocuser` and `FocusNext`/`FocusPrevious` do not run there: set `Focusable` to let the remote focus the element itself, or leave it unset when the component's own UIKit subviews should take remote focus directly. HarmonyOS, watchOS and mini programs do not host custom native components and do not route `NativeFocuser`.

### A window's handle

`desktop.NativeWindow(cx)` gives the window's system handle once it exists: an `NSWindow` and its window number on macOS, an `HWND` on Windows, an XID on X11. Wayland, phones and the web have none. For XDG desktop portal requests on Linux, `desktop.PortalParent(cx)` (or `w.PortalParent()`) returns `x11:<xid>` on X11 and `wayland:<handle>` on Wayland once the window maps, and `""` elsewhere.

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

### macOS, iOS and tvOS

Reach Objective-C with purego's `objc` package:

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

The `apple` package helps:

- `apple.NewBlock` makes Objective-C blocks safely; use it, not `objc.NewBlock`.
- `apple.OnMain` runs a function on the main thread.
- `apple.WithAutoreleasePool` wraps Objective-C calls from a goroutine.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

For Swift-only APIs, build a framework that exports C functions with `@_cdecl`, declare it in [`nsgo-natives.yaml`](native-libraries.md) and load it with `purego.Dlopen`.

### Windows

Call Win32 through `syscall.NewLazyDLL`, and COM through vtables. A native view is a child window.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Load libraries with `purego.Dlopen`. A native view is a `GtkWidget`. `cx.Env().DisplayServer()` reports whether GDK draws on `"x11"` (including Xwayland under `GDK_BACKEND=x11`) or `"wayland"`, and is empty off Linux.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go cannot call Java directly. Write a `View` subclass; the runtime builds it and the Go component names it:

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

- A prop calls the matching setter: `renderer` calls `setRenderer`.
- `ref.Command("search", []any{5.0})` calls `search`.
- Each `setOn…Listener` delivers its callbacks to `OnEvent`.
- With `Focusable` set, the Go component can implement `core.NativeFocuser` and call `NativeContext.FocusNext` / `FocusPrevious`, or the Java view itself can implement `dev.oneo.nsgo.NsgoFocusable`: `focus(int)` hears `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` or 0 and returns whether a control of its own took the focus, `blur()` runs when the focus leaves its views, and its first and last controls hand the focus on with `NsgoView.focusPrevious(this)` and `NsgoView.focusNext(this)`.

Compile the class to a `.dex` or DEX JAR with D8 and list it in `nsgo.yaml`:

```yaml
android:
  classes: [java/cast.jar]
```

See the [Android native example](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` reaches the browser, and a native view is a DOM element. Your own JavaScript goes in the module `web.host` names ([Embedding](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminal

Register a terminal component with `nsgo.Component` under the `nsgotui` build tag. Implement `core.TerminalRenderer` on the component (or return one from `View`) to draw cells into `*core.TerminalGrid` with `Set` and `Write`; names under `nsgo/` are reserved. Implement `core.NativeFocuser` and set `Focusable` to take part in Tab focus and hand focus on with `NativeContext.FocusNext` and `FocusPrevious`.

```go
//go:build nsgotui

type badge struct{ label string }

func (b *badge) View() any                       { return b }
func (b *badge) SetProp(name string, value any)  { if name == "label" { b.label, _ = value.(string) } }
func (b *badge) Command(string, any)             {}
func (b *badge) Close()                          {}
func (b *badge) Render(g *core.TerminalGrid)     { g.Write(0, 0, b.label, core.TerminalCell{Bold: true}) }
```

### HarmonyOS, watchOS and mini programs

Only pure Go: these targets take no custom native components or libraries, so `core.NativeFocuser` and `NativeContext.FocusNext`/`FocusPrevious` do not apply (mini programs report `errors.ErrUnsupported` through `Native.OnError`, and HarmonyOS's prebuilt ArkTS host renders only built-in `core.TabBar`).

## A native project around the app

When the app needs what a standalone build cannot declare, build it with `-embed` and put it in an Xcode, Gradle or Go project, or a web page. The host and app talk over the [host channel](embedding.md#the-host-channel): `cx.CallHost`, `cx.PostHost` and `cx.OnHostEvent`. See [Embedding](embedding.md).
