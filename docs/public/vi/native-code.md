---
title: Mã native
description: Gọi API hệ thống, cung cấp thư viện và hiển thị view native trên từng nền tảng.
group: Bộ công cụ
order: 58
---

Trước khi viết mã nền tảng, hãy xem [dịch vụ nền tảng](services.md) của NSGo và tìm thư viện Go thuần. Phần còn lại vào các tệp build cho từng target:

| Target | Gọi hệ thống | Thư viện của riêng bạn | View của riêng bạn (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego và package `objc` của nó | dylib hoặc framework trong [`nsgo-natives.yaml`](native-libraries.md) | `NSView` hoặc `UIView` |
| Windows | `syscall`, COM | DLL trong `nsgo-natives.yaml` | Cửa sổ con |
| Linux | purego | `.so` trong `nsgo-natives.yaml` | `GtkWidget` |
| Android | Qua một lớp Java | Java trong [`android.classes`](building/configuration.md#lớp-native-của-android) | Lớp `View` |
| Web | `syscall/js`; module host của trang | JavaScript mà module host import | Phần tử DOM |
| Terminal | Go thuần | — | Một `core.TerminalRenderer` |
| HarmonyOS, watchOS, mini program | Chỉ Go thuần | — | — |

Với những gì không cách nào ở trên làm được, như một mục manifest bất thường, hãy đặt ứng dụng vào một [dự án native của riêng bạn](#dự-án-native-bao-quanh-ứng-dụng).

## Go thuần

Thư viện Go chỉ dùng package Go thuần build được cho mọi target, nên hãy ưu tiên loại này cho giao thức, định dạng tệp và codec. Quy tắc nền tảng vẫn áp dụng: truy cập mạng cục bộ cần [quyền](permissions.md#mạng-cục-bộ) trên iOS và macOS, và Android cần một lớp Java cho khóa multicast Wi-Fi.

## Mã nền tảng

Đặt mã của từng nền tảng vào tệp mà build tag của nó chọn, như `cast_darwin.go` và `cast_windows.go`, sau một API Go. Mã ứng dụng mặc định được build không có cgo; khi một thư viện hoặc binding C cần đến, hãy bật theo từng mục tiêu bằng [`build.cgo`](building/configuration.md#cờ-tag-và-cờ-linker) trong `nsgo.yaml`.

API chỉ chạy trên luồng chính đặt trong một thành phần native: đăng ký bằng `nsgo.Run(root, nsgo.Component(name, factory))` và hiển thị bằng `core.Native`. `Props` tới `SetProp`, `Ref.Command` tới `Command`, và `NativeContext.Emit` tới `OnEvent`. Các tệp [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) của gallery dựng một thanh trượt trên mỗi nền tảng.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Một component có các control riêng nhận tiêu điểm bàn phím, như ô nhập văn bản, triển khai `core.NativeFocuser`. Khi đặt `Focusable`, Tab đến được phần tử, và `Focus` nhận `core.NativeFocusForward`, `NativeFocusBackward` hoặc `NativeFocusProgrammatic` rồi báo liệu nó đã đặt tiêu điểm vào control của mình chưa. Phần tử giữ `OnFocus` cho đến khi tiêu điểm rời các view của component, lúc đó `Blur` chạy; control đầu và cuối chuyển tiêu điểm đi bằng `NativeContext.FocusNext` và `FocusPrevious`. macOS, Windows, Linux, iOS, Android, web và terminal đều định tuyến cơ chế này. tvOS giao việc di chuyển tiêu điểm cho bộ máy tiêu điểm điều khiển từ xa của UIKit (`UIFocusSystem`) thay vì thứ tự Tab, nên `NativeFocuser` và `FocusNext`/`FocusPrevious` không chạy ở đó: đặt `Focusable` để điều khiển từ xa lấy tiêu điểm vào chính phần tử, hoặc bỏ qua nếu các subview UIKit riêng của component cần nhận tiêu điểm trực tiếp. HarmonyOS, watchOS và mini program không lưu trữ thành phần native tùy chỉnh và không định tuyến `NativeFocuser`.

### Handle của cửa sổ

`desktop.NativeWindow(cx)` cho handle hệ thống của cửa sổ khi nó tồn tại: `NSWindow` và số cửa sổ trên macOS, `HWND` trên Windows, XID trên X11. Wayland, điện thoại và web không có.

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

### macOS, iOS và tvOS

Gọi Objective-C bằng package `objc` của purego:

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

Package `apple` hỗ trợ:

- `apple.NewBlock` tạo block Objective-C an toàn; dùng nó thay cho `objc.NewBlock`.
- `apple.OnMain` chạy hàm trên luồng chính.
- `apple.WithAutoreleasePool` bọc các lời gọi Objective-C từ goroutine.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Với API chỉ có ở Swift, hãy build một framework xuất hàm C bằng `@_cdecl`, khai báo nó trong [`nsgo-natives.yaml`](native-libraries.md) và nạp bằng `purego.Dlopen`.

### Windows

Gọi Win32 qua `syscall.NewLazyDLL`, và COM qua vtable. View native là một cửa sổ con.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Nạp thư viện bằng `purego.Dlopen`. View native là một `GtkWidget`.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go không gọi trực tiếp Java được. Hãy viết một lớp con của `View`; runtime dựng nó và thành phần Go đặt tên cho nó:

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

- Một prop gọi setter tương ứng: `renderer` gọi `setRenderer`.
- `ref.Command("search", []any{5.0})` gọi `search`.
- Mỗi `setOn…Listener` chuyển callback của nó tới `OnEvent`.
- Khi đặt `Focusable`, thành phần Go có thể triển khai `core.NativeFocuser` và gọi `NativeContext.FocusNext` / `FocusPrevious`, hoặc chính view Java có thể triển khai `dev.oneo.nsgo.NsgoFocusable`: `focus(int)` nhận `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` hoặc 0 và trả về việc một điều khiển của nó có nhận tiêu điểm hay không, `blur()` chạy khi tiêu điểm rời các view của nó, còn điều khiển đầu và cuối chuyển tiêu điểm đi bằng `NsgoView.focusPrevious(this)` và `NsgoView.focusNext(this)`.

Biên dịch lớp thành `.dex` hoặc JAR DEX bằng D8 và liệt kê nó trong `nsgo.yaml`:

```yaml
android:
  classes: [java/cast.jar]
```

Xem [ví dụ native cho Android](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` truy cập trình duyệt, và view native là một phần tử DOM. JavaScript của bạn đặt trong module mà `web.host` chỉ định ([Nhúng](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminal

Đăng ký một thành phần terminal bằng `nsgo.Component` dưới thẻ build `nsgotui`. Triển khai `core.TerminalRenderer` trên thành phần (hoặc trả về từ `View`) để vẽ ô vào `*core.TerminalGrid` bằng `Set` và `Write`; các tên dưới `nsgo/` được dành riêng. Triển khai `core.NativeFocuser` và đặt `Focusable` để tham gia tiêu điểm Tab và chuyển tiêu điểm bằng `NativeContext.FocusNext` và `FocusPrevious`.

### HarmonyOS, watchOS và mini program

Chỉ Go thuần: các target này không nhận thành phần native tùy chỉnh hay thư viện, nên `core.NativeFocuser` và `NativeContext.FocusNext`/`FocusPrevious` không áp dụng (mini program báo `errors.ErrUnsupported` qua `Native.OnError`, còn host ArkTS dựng sẵn của HarmonyOS chỉ vẽ `core.TabBar` tích hợp sẵn).

## Dự án native bao quanh ứng dụng

Khi ứng dụng cần những gì bản build độc lập không khai báo được, hãy build nó với `-embed` và đặt vào dự án Xcode, Gradle hoặc Go, hoặc một trang web. Host và ứng dụng trao đổi qua [kênh host](embedding.md#kênh-host): `cx.CallHost`, `cx.PostHost` và `cx.OnHostEvent`. Xem [Nhúng](embedding.md).
