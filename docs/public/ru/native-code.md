---
title: Нативный код
description: Вызывайте системные API, поставляйте библиотеки и показывайте нативные представления на каждой платформе.
group: Инструменты
order: 58
---

Прежде чем писать платформенный код, загляните в [сервисы платформы](services.md) NSGo и поищите библиотеку на чистом Go. Остальное идёт в файлы, собираемые для каждой цели:

| Цель | Системные вызовы | Своя библиотека | Своё представление (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego и его пакет `objc` | dylib или framework в [`nsgo-natives.yaml`](native-libraries.md) | `NSView` или `UIView` |
| Windows | `syscall`, COM | DLL в `nsgo-natives.yaml` | Дочернее окно |
| Linux | purego | `.so` в `nsgo-natives.yaml` | `GtkWidget` |
| Android | Через класс Java | Java в [`android.classes`](building/configuration.md#нативные-классы-android) | Класс `View` |
| Web | `syscall/js`; хост-модуль страницы | JavaScript, который импортирует хост-модуль | Элемент DOM |
| Терминал | Чистый Go | — | `core.TerminalRenderer` |
| HarmonyOS, watchOS, мини-программы | Только чистый Go | — | — |

Для того, что не умеет ничего из этого, например необычной записи в манифесте, поместите приложение в [свой нативный проект](#нативный-проект-вокруг-приложения).

## Чистый Go

Библиотека Go, использующая только чистые пакеты Go, собирается для любой цели, поэтому выбирайте такие для протоколов, форматов файлов и кодеков. Правила платформ всё равно действуют: доступ к локальной сети требует [разрешения](permissions.md#локальная-сеть) на iOS и macOS, а Android нужен класс Java для блокировки Wi-Fi multicast.

## Платформенный код

Кладите код каждой платформы в файлы, которые выбирают её теги сборки, например `cast_darwin.go` и `cast_windows.go`, за одним API на Go. По умолчанию код приложения собирается без cgo; если он нужен C-библиотеке или привязке, включите его для нужных целей через [`build.cgo`](building/configuration.md#флаги-теги-и-флаги-линковщика) в `nsgo.yaml`.

API только для главного потока помещайте в нативный компонент: зарегистрируйте его через `nsgo.Run(root, nsgo.Component(name, factory))` и показывайте через `core.Native`. `Props` попадают в `SetProp`, `Ref.Command` — в `Command`, а `NativeContext.Emit` — в `OnEvent`. Файлы [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) галереи строят ползунок на каждой платформе.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Компонент, собственные элементы управления которого принимают фокус клавиатуры, например текстовое поле, реализует `core.NativeFocuser`. С `Focusable` Tab доходит до элемента, а `Focus` получает `core.NativeFocusForward`, `NativeFocusBackward` или `NativeFocusProgrammatic` и сообщает, передал ли он фокус своему элементу управления. Элемент сохраняет `OnFocus`, пока фокус не покинет представления компонента; тогда вызывается `Blur`. Первый и последний элементы управления передают фокус дальше через `NativeContext.FocusNext` и `FocusPrevious`. Это поддерживают macOS, Windows, Linux, iOS, Android, веб и терминалы. На tvOS перемещением фокуса управляет движок фокуса пульта UIKit (`UIFocusSystem`), а не порядок Tab, поэтому `NativeFocuser` и `FocusNext`/`FocusPrevious` там не выполняются: задайте `Focusable`, чтобы пульт фокусировал сам элемент, или не задавайте его, если фокус пульта должны напрямую получать собственные подпредставления UIKit компонента. HarmonyOS, watchOS и мини-программы не размещают пользовательские нативные компоненты и не маршрутизируют `NativeFocuser`.

### Дескриптор окна

`desktop.NativeWindow(cx)` даёт системный дескриптор окна, когда оно существует: `NSWindow` и номер окна на macOS, `HWND` на Windows, XID на X11. У Wayland, телефонов и веба его нет.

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

### macOS, iOS и tvOS

Обращайтесь к Objective-C через пакет `objc` из purego:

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

Пакет `apple` помогает:

- `apple.NewBlock` безопасно создаёт блоки Objective-C; используйте его вместо `objc.NewBlock`.
- `apple.OnMain` выполняет функцию в главном потоке.
- `apple.WithAutoreleasePool` оборачивает вызовы Objective-C из горутины.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Для API, доступных только из Swift, соберите framework, экспортирующий функции C через `@_cdecl`, объявите его в [`nsgo-natives.yaml`](native-libraries.md) и загрузите через `purego.Dlopen`.

### Windows

Вызывайте Win32 через `syscall.NewLazyDLL`, а COM — через vtable. Нативное представление — дочернее окно.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Загружайте библиотеки через `purego.Dlopen`. Нативное представление — `GtkWidget`.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go не может вызывать Java напрямую. Напишите подкласс `View`; рантайм создаёт его, а компонент Go указывает его имя:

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

- Свойство вызывает соответствующий сеттер: `renderer` вызывает `setRenderer`.
- `ref.Command("search", []any{5.0})` вызывает `search`.
- Каждый `setOn…Listener` передаёт свои колбэки в `OnEvent`.
- Если задан `Focusable`, Go-компонент может реализовать `core.NativeFocuser` и вызывать `NativeContext.FocusNext` / `FocusPrevious`, либо сама Java-view может реализовать `dev.oneo.nsgo.NsgoFocusable`: `focus(int)` получает `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` или 0 и возвращает, взял ли фокус её собственный элемент, `blur()` вызывается, когда фокус покидает её view, а первый и последний элементы передают фокус через `NsgoView.focusPrevious(this)` и `NsgoView.focusNext(this)`.

Скомпилируйте класс в `.dex` или DEX JAR через D8 и укажите его в `nsgo.yaml`:

```yaml
android:
  classes: [java/cast.jar]
```

См. [нативный пример для Android](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` даёт доступ к браузеру, а нативное представление — элемент DOM. Свой JavaScript кладите в модуль, который указывает `web.host` ([Встраивание](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Терминал

Регистрируйте терминальный компонент через `nsgo.Component` под тегом сборки `nsgotui`. Реализуйте `core.TerminalRenderer` на компоненте (или верните его из `View`), чтобы рисовать ячейки в `*core.TerminalGrid` через `Set` и `Write`; имена под `nsgo/` зарезервированы. Реализуйте `core.NativeFocuser` и задайте `Focusable`, чтобы участвовать в обходе по Tab и передавать фокус через `NativeContext.FocusNext` и `FocusPrevious`.

### HarmonyOS, watchOS и мини-программы

Только чистый Go: эти цели не принимают пользовательских нативных компонентов и библиотек, поэтому `core.NativeFocuser` и `NativeContext.FocusNext`/`FocusPrevious` к ним не применяются (мини-программы возвращают `errors.ErrUnsupported` в `Native.OnError`, а предсобранный ArkTS-хост HarmonyOS рисует только встроенный `core.TabBar`).

## Нативный проект вокруг приложения

Когда приложению нужно то, что автономная сборка не может объявить, соберите его с `-embed` и поместите в проект Xcode, Gradle или Go либо на веб-страницу. Хост и приложение общаются через [канал хоста](embedding.md#канал-хоста): `cx.CallHost`, `cx.PostHost` и `cx.OnHostEvent`. См. [Встраивание](embedding.md).
