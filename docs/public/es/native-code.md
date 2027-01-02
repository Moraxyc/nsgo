---
title: Código nativo
description: Llama a APIs del sistema, distribuye bibliotecas y muestra vistas nativas en cada plataforma.
group: Herramientas
order: 58
---

Antes de escribir código de plataforma, revisa los [servicios de plataforma](services.md) de NSGo y busca una biblioteca en Go puro. Lo que queda va en archivos compilados para cada objetivo:

| Destino | Llamadas al sistema | Una biblioteca propia | Una vista propia (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego y su paquete `objc` | Una dylib o un framework en [`nsgo-natives.yaml`](native-libraries.md) | Un `NSView` o `UIView` |
| Windows | `syscall`, COM | Una DLL en `nsgo-natives.yaml` | Una ventana hija |
| Linux | purego | Un `.so` en `nsgo-natives.yaml` | Un `GtkWidget` |
| Android | A través de una clase Java | Java en [`android.classes`](building/configuration.md#clases-nativas-de-android) | Una clase `View` |
| Web | `syscall/js`; el módulo host de la página | JavaScript que importa el módulo host | Un elemento del DOM |
| Terminal | Go puro | — | Un `core.TerminalRenderer` |
| HarmonyOS, watchOS, miniprogramas | Solo Go puro | — | — |

Para lo que nada de esto puede hacer, como una entrada de manifiesto especial, pon la app en un [proyecto nativo propio](#un-proyecto-nativo-alrededor-de-la-app).

## Go puro

Una biblioteca que solo usa paquetes de Go puro se compila para todos los objetivos, así que prefiérela para protocolos, formatos de archivo y códecs. Las reglas de plataforma siguen aplicándose: el acceso a la red local necesita [permiso](permissions.md#la-red-local) en iOS y macOS, y Android necesita una clase Java para un bloqueo multicast de Wi-Fi.

## Código de plataforma

Pon el código de cada plataforma en archivos que eligen sus etiquetas de compilación, como `cast_darwin.go` y `cast_windows.go`, detrás de una sola API Go. El código de la app se compila sin cgo por defecto; si una biblioteca o un binding de C lo necesita, actívalo por destino con [`build.cgo`](building/configuration.md#opciones-etiquetas-y-opciones-del-enlazador) en `nsgo.yaml`.

Las APIs que solo admiten el hilo principal van en un componente nativo: regístralo con `nsgo.Run(root, nsgo.Component(name, factory))` y muéstralo con `core.Native`. `Props` llega a `SetProp`, `Ref.Command` a `Command`, y `NativeContext.Emit` a `OnEvent`. Los [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) de la galería construyen el mismo deslizador en cada plataforma.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Un componente cuyos propios controles toman el foco del teclado, como un campo de texto, implementa `core.NativeFocuser`. Con `Focusable` activado, Tab llega al elemento, y `Focus` recibe `core.NativeFocusForward`, `NativeFocusBackward` o `NativeFocusProgrammatic` e informa de si enfocó un control propio. El elemento conserva `OnFocus` hasta que el foco sale de las vistas del componente, cuando se ejecuta `Blur`; sus controles primero y último pasan el foco con `NativeContext.FocusNext` y `FocusPrevious`. Lo enrutan macOS, Windows, Linux, iOS, Android, la web y terminales. tvOS deja el movimiento del foco al motor de foco del mando de UIKit (`UIFocusSystem`) en lugar de un orden de Tab, así que `NativeFocuser` y `FocusNext`/`FocusPrevious` no se ejecutan allí: activa `Focusable` para que el mando enfoque el propio elemento, o déjalo sin activar si las subvistas UIKit del componente deben recibir el foco directamente. HarmonyOS, watchOS y los miniprogramas no alojan componentes nativos propios ni enrutan `NativeFocuser`.

### El handle de una ventana

`desktop.NativeWindow(cx)` da el handle del sistema de la ventana una vez creada: un `NSWindow` y su número en macOS, un `HWND` en Windows, un XID en X11. Wayland, los teléfonos y la web no tienen.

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

### macOS, iOS y tvOS

Llega a Objective-C con el paquete `objc` de purego:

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

El paquete `apple` ayuda:

- `apple.NewBlock` crea bloques de Objective-C de forma segura; úsalo, no `objc.NewBlock`.
- `apple.OnMain` ejecuta una función en el hilo principal.
- `apple.WithAutoreleasePool` envuelve llamadas a Objective-C desde una goroutine.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Para APIs solo de Swift, crea un framework que exporte funciones C con `@_cdecl`, declaralo en [`nsgo-natives.yaml`](native-libraries.md) y cárgalo con `purego.Dlopen`.

### Windows

Llama a Win32 con `syscall.NewLazyDLL`, y a COM mediante vtables. Una vista nativa es una ventana hija.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Carga bibliotecas con `purego.Dlopen`. Una vista nativa es un `GtkWidget`.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go no puede llamar a Java directamente. Escribe una subclase de `View`; el runtime la construye y el componente Go la nombra:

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

- Una propiedad llama al setter correspondiente: `renderer` llama a `setRenderer`.
- `ref.Command("search", []any{5.0})` llama a `search`.
- Cada `setOn…Listener` entrega sus callbacks a `OnEvent`.
- Con `Focusable` activado, el componente Go puede implementar `core.NativeFocuser` y llamar a `NativeContext.FocusNext` / `FocusPrevious`, o la propia vista Java puede implementar `dev.oneo.nsgo.NsgoFocusable`: `focus(int)` recibe `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` o 0 y devuelve si un control propio tomó el foco, `blur()` se ejecuta cuando el foco sale de sus vistas, y su primer y último control pasan el foco con `NsgoView.focusPrevious(this)` y `NsgoView.focusNext(this)`.

Compila la clase a un `.dex` o un JAR DEX con D8 y añádela en `nsgo.yaml`:

```yaml
android:
  classes: [java/cast.jar]
```

Consulta el [ejemplo nativo de Android](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` llega al navegador, y una vista nativa es un elemento DOM. Tu propio JavaScript va en el módulo que indica `web.host` ([Integración](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminal

Registra un componente de terminal con `nsgo.Component` bajo la etiqueta de compilación `nsgotui`. Implementa `core.TerminalRenderer` en el componente (o devuélvelo desde `View`) para dibujar celdas en `*core.TerminalGrid` con `Set` y `Write`; los nombres bajo `nsgo/` están reservados. Implementa `core.NativeFocuser` y activa `Focusable` para participar en el foco de Tab y pasar el foco con `NativeContext.FocusNext` y `FocusPrevious`.

### HarmonyOS, watchOS y miniprogramas

Solo Go puro: estos objetivos no aceptan componentes nativos propios ni bibliotecas, así que `core.NativeFocuser` y `NativeContext.FocusNext`/`FocusPrevious` no se aplican (los miniprogramas informan `errors.ErrUnsupported` mediante `Native.OnError`, y el host ArkTS precompilado de HarmonyOS solo dibuja el `core.TabBar` integrado).

## Un proyecto nativo alrededor de la app

Cuando la app necesita algo que una compilación independiente no puede declarar, compílala con `-embed` y ponla en un proyecto Xcode, Gradle o Go, o en una página web. El anfitrión y la app hablan por el [canal del anfitrión](embedding.md#el-canal-del-anfitrión): `cx.CallHost`, `cx.PostHost` y `cx.OnHostEvent`. Consulta [Integración](embedding.md).
