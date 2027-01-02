---
title: 네이티브 코드
description: 각 플랫폼에서 시스템 API를 호출하고, 라이브러리를 함께 배포하고, 네이티브 뷰를 보여 줍니다.
group: 툴체인
order: 58
---

플랫폼 코드를 쓰기 전에 NSGo의 [플랫폼 서비스](services.md)와 순수 Go 라이브러리를 찾아보세요. 남은 것은 타깃별로 빌드되는 파일에 씁니다.

| 대상 | 시스템 호출 | 자신의 라이브러리 | 자신의 뷰(`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego와 그 `objc` 패키지 | [`nsgo-natives.yaml`](native-libraries.md)에 선언한 dylib 또는 프레임워크 | `NSView` 또는 `UIView` |
| Windows | `syscall`, COM | `nsgo-natives.yaml`에 선언한 DLL | 자식 창 |
| Linux | purego | `nsgo-natives.yaml`에 선언한 `.so` | `GtkWidget` |
| Android | Java 클래스를 통해 | [`android.classes`](building/configuration.md#android-네이티브-클래스)의 Java | `View` 클래스 |
| 웹 | `syscall/js`, 페이지의 호스트 모듈 | 호스트 모듈이 가져오는 JavaScript | DOM 요소 |
| 터미널 | 순수 Go | — | `core.TerminalRenderer` |
| HarmonyOS, watchOS, 미니 프로그램 | 순수 Go만 | — | — |

이것들로 안 되는 것(특수한 매니페스트 항목 등)은 앱을 [직접 만든 네이티브 프로젝트](#앱을-감싸는-네이티브-프로젝트)에 넣습니다.

## 순수 Go

순수 Go 패키지만 쓰는 라이브러리는 모든 타깃에서 빌드되므로, 프로토콜, 파일 형식, 코덱에는 순수 Go 라이브러리를 고르세요. 플랫폼 규칙은 남습니다. iOS와 macOS에서 로컬 네트워크에는 [권한](permissions.md#로컬-네트워크)이, Android의 Wi-Fi 멀티캐스트 잠금에는 Java 클래스가 필요합니다.

## 플랫폼 코드

각 플랫폼의 코드는 `cast_darwin.go`, `cast_windows.go`처럼 빌드 태그가 고르는 파일에 두고, 하나의 Go API 뒤에 감춥니다. 앱 코드는 기본적으로 cgo 없이 빌드됩니다. C 라이브러리나 바인딩이 필요하면 `nsgo.yaml`의 [`build.cgo`](building/configuration.md#플래그-태그-링커-플래그)로 타깃별로 켭니다.

메인 스레드 전용 API는 네이티브 컴포넌트에 넣습니다. `nsgo.Run(root, nsgo.Component(name, factory))`로 등록하고 `core.Native`로 보여 줍니다. `Props`는 `SetProp`으로, `Ref.Command`는 `Command`로, `NativeContext.Emit`은 `OnEvent`로 갑니다. 갤러리의 [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery)는 플랫폼마다 같은 슬라이더를 만듭니다.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

텍스트 필드처럼 자체 컨트롤이 키보드 포커스를 받는 컴포넌트는 `core.NativeFocuser`를 구현합니다. `Focusable`을 설정하면 Tab이 요소에 도달하고, `Focus`는 `core.NativeFocusForward`, `NativeFocusBackward`, `NativeFocusProgrammatic` 중 하나를 받아 자체 컨트롤에 포커스를 주었는지 반환합니다. 포커스가 컴포넌트의 뷰를 떠날 때까지 요소는 `OnFocus` 상태를 유지하고, 떠나면 `Blur`가 실행됩니다. 첫 번째와 마지막 컨트롤은 `NativeContext.FocusNext`와 `FocusPrevious`로 포커스를 넘깁니다. macOS, Windows, Linux, iOS, Android, 웹, 터미널이 이를 라우팅합니다. tvOS는 Tab 순서 대신 UIKit의 리모컨 포커스 엔진(`UIFocusSystem`)이 포커스를 이동하므로 `NativeFocuser`와 `FocusNext`/`FocusPrevious`가 실행되지 않습니다. 리모컨이 요소 자체에 포커스를 두게 하려면 `Focusable`을 설정하고, 컴포넌트의 UIKit 하위 뷰가 직접 리모컨 포커스를 받아야 한다면 설정하지 마세요. HarmonyOS, watchOS, 미니 프로그램은 사용자 정의 네이티브 컴포넌트를 호스팅하지 않으며 `NativeFocuser`를 라우팅하지 않습니다.

### 창 핸들

`desktop.NativeWindow(cx)`는 창이 만들어지면 그 시스템 핸들을 줍니다. macOS는 `NSWindow`와 창 번호, Windows는 `HWND`, X11은 XID입니다. Wayland, 휴대폰, 웹에는 없습니다.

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

### macOS, iOS, tvOS

purego의 `objc` 패키지로 Objective-C를 호출합니다.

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

`apple` 패키지가 돕습니다.

- `apple.NewBlock`은 Objective-C 블록을 안전하게 만듭니다. `objc.NewBlock` 대신 이것을 쓰세요.
- `apple.OnMain`은 메인 스레드에서 함수를 실행합니다.
- `apple.WithAutoreleasePool`은 고루틴의 Objective-C 호출을 감쌉니다.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Swift에서만 쓸 수 있는 API에는 `@_cdecl`로 C 함수를 내보내는 프레임워크를 만들어 [`nsgo-natives.yaml`](native-libraries.md)에 선언하고 `purego.Dlopen`으로 불러옵니다.

### Windows

Win32는 `syscall.NewLazyDLL`로, COM은 vtable로 호출합니다. 네이티브 뷰는 자식 창입니다.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

`purego.Dlopen`으로 라이브러리를 불러옵니다. 네이티브 뷰는 `GtkWidget`입니다.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go는 Java를 직접 호출할 수 없습니다. `View` 하위 클래스를 쓰면 런타임이 그것을 만들고, Go 컴포넌트가 클래스 이름을 반환합니다.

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

- 속성은 대응하는 setter를 호출합니다: `renderer`는 `setRenderer`를 호출합니다.
- `ref.Command("search", []any{5.0})`은 `search`를 호출합니다.
- 각 `setOn…Listener`는 콜백을 `OnEvent`로 보냅니다.
- `Focusable`을 설정하면 Go 컴포넌트가 `core.NativeFocuser`를 구현하고 `NativeContext.FocusNext` / `FocusPrevious`를 호출할 수 있으며, Java 뷰 자체가 `dev.oneo.nsgo.NsgoFocusable`을 구현할 수도 있습니다. `focus(int)`는 `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` 또는 0을 받고 자체 컨트롤이 포커스를 받았는지 반환하며, 포커스가 뷰를 떠나면 `blur()`가 실행되고, 첫 컨트롤과 마지막 컨트롤은 `NsgoView.focusPrevious(this)`와 `NsgoView.focusNext(this)`로 포커스를 넘깁니다.

클래스를 D8로 `.dex`나 DEX JAR로 컴파일하고 `nsgo.yaml`에 적습니다.

```yaml
android:
  classes: [java/cast.jar]
```

[Android 네이티브 예제](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native)를 보세요.

### Web

`syscall/js`로 브라우저를 호출하며, 네이티브 뷰는 DOM 요소입니다. 직접 쓴 JavaScript는 `web.host`가 지정하는 모듈에 둡니다([임베딩](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### 터미널

`nsgotui` 빌드 태그 아래에서 `nsgo.Component`로 터미널 컴포넌트를 등록합니다. 컴포넌트에 `core.TerminalRenderer`를 구현하거나 `View`에서 반환해 `Set`과 `Write`로 `*core.TerminalGrid`에 셀을 그립니다. `nsgo/` 아래 이름은 예약되어 있습니다. `core.NativeFocuser`를 구현하고 `Focusable`을 설정하면 Tab 포커스에 참여하고 `NativeContext.FocusNext`와 `FocusPrevious`로 포커스를 넘길 수 있습니다.

### HarmonyOS, watchOS, 미니 프로그램

순수 Go만 됩니다. 이 타깃들은 사용자 정의 네이티브 컴포넌트나 라이브러리를 받지 않으므로 `core.NativeFocuser`와 `NativeContext.FocusNext`/`FocusPrevious`가 적용되지 않습니다(미니 프로그램은 `Native.OnError`로 `errors.ErrUnsupported`를 보고하며, HarmonyOS의 사전 빌드된 ArkTS 호스트는 기본 제공 `core.TabBar`만 렌더링합니다).

## 앱을 감싸는 네이티브 프로젝트

독립 빌드로는 선언할 수 없는 것이 필요하면 `-embed`로 빌드해 Xcode, Gradle, Go 프로젝트나 웹 페이지에 넣습니다. 호스트와 앱은 [호스트 채널](embedding.md#호스트-채널), 즉 `cx.CallHost`, `cx.PostHost`, `cx.OnHostEvent`로 대화합니다. [임베딩](embedding.md)을 보세요.
