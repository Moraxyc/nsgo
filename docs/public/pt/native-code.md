---
title: Código nativo
description: Chame APIs do sistema, entregue bibliotecas e mostre views nativas em cada plataforma.
group: Ferramentas
order: 58
---

Antes de escrever código de plataforma, confira os [serviços da plataforma](services.md) do NSGo e procure uma biblioteca em Go puro. O que sobrar vai em arquivos compilados para cada alvo:

| Alvo | Chamadas ao sistema | Uma biblioteca sua | Uma view sua (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego e seu pacote `objc` | Uma dylib ou framework em [`nsgo-natives.yaml`](native-libraries.md) | Uma `NSView` ou `UIView` |
| Windows | `syscall`, COM | Uma DLL em `nsgo-natives.yaml` | Uma janela filha |
| Linux | purego | Uma `.so` em `nsgo-natives.yaml` | Um `GtkWidget` |
| Android | Por uma classe Java | Java em [`android.classes`](building/configuration.md#classes-nativas-do-android) | Uma classe `View` |
| Web | `syscall/js`; o módulo host da página | JavaScript que o módulo host importa | Um elemento DOM |
| Terminal | Go puro | — | Um `core.TerminalRenderer` |
| HarmonyOS, watchOS, miniprogramas | Só Go puro | — | — |

Para o que nada disso consegue, como uma entrada incomum de manifesto, coloque o app em um [projeto nativo seu](#um-projeto-nativo-em-volta-do-app).

## Go puro

Uma biblioteca Go que só usa pacotes Go puros compila para todo alvo, então prefira uma para protocolos, formatos de arquivo e codecs. As regras das plataformas continuam valendo: acesso à rede local precisa de [permissão](permissions.md#a-rede-local) no iOS e macOS, e o Android precisa de uma classe Java para um bloqueio de multicast Wi-Fi.

## Código de plataforma

Coloque o código de cada plataforma em arquivos que suas build tags selecionam, como `cast_darwin.go` e `cast_windows.go`, atrás de uma API Go. Código de app compila sem cgo por padrão; quando uma biblioteca ou binding C exige, ative por alvo com [`build.cgo`](building/configuration.md#flags-tags-e-flags-do-linker) no `nsgo.yaml`.

APIs só da thread principal vão em um componente nativo: registre-o com `nsgo.Run(root, nsgo.Component(name, factory))` e mostre-o com `core.Native`. `Props` chegam a `SetProp`, `Ref.Command` chega a `Command`, e `NativeContext.Emit` chega a `OnEvent`. Os [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) da galeria constroem um controle deslizante em cada plataforma.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Um componente cujos próprios controles recebem o foco do teclado, como um campo de texto, implementa `core.NativeFocuser`. Com `Focusable`, o Tab chega ao elemento, e `Focus` recebe `core.NativeFocusForward`, `NativeFocusBackward` ou `NativeFocusProgrammatic` e informa se focou um controle próprio. O elemento mantém `OnFocus` até o foco sair das views do componente, quando `Blur` é executado; o primeiro e o último controles passam o foco com `NativeContext.FocusNext` e `FocusPrevious`. macOS, Windows, Linux, iOS, Android, a web e terminais fazem esse roteamento. O tvOS deixa a movimentação do foco para o motor de foco do controle remoto do UIKit (`UIFocusSystem`) em vez de uma ordem de Tab, portanto `NativeFocuser` e `FocusNext`/`FocusPrevious` não executam lá: defina `Focusable` para que o controle remoto foque o próprio elemento, ou deixe sem definir quando as subviews UIKit do componente precisarem receber o foco remoto diretamente. HarmonyOS, watchOS e miniprogramas não hospedam componentes nativos personalizados e não roteiam `NativeFocuser`.

### O handle de uma janela

`desktop.NativeWindow(cx)` dá o handle de sistema da janela quando ela existe: uma `NSWindow` e seu número de janela no macOS, um `HWND` no Windows, um XID no X11. Wayland, celulares e a web não têm.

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

### macOS, iOS e tvOS

Alcance o Objective-C com o pacote `objc` do purego:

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

O pacote `apple` ajuda:

- `apple.NewBlock` cria blocos Objective-C com segurança; use-o em vez de `objc.NewBlock`.
- `apple.OnMain` executa uma função na thread principal.
- `apple.WithAutoreleasePool` envolve chamadas Objective-C feitas de uma goroutine.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Para APIs exclusivas do Swift, compile um framework que exporte funções C com `@_cdecl`, declare-o em [`nsgo-natives.yaml`](native-libraries.md) e carregue-o com `purego.Dlopen`.

### Windows

Chame o Win32 por `syscall.NewLazyDLL`, e COM por vtables. Uma view nativa é uma janela filha.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Carregue bibliotecas com `purego.Dlopen`. Uma view nativa é um `GtkWidget`.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

O Go não consegue chamar Java diretamente. Escreva uma subclasse de `View`; o runtime a constrói e o componente Go a nomeia:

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

- Uma prop chama o setter correspondente: `renderer` chama `setRenderer`.
- `ref.Command("search", []any{5.0})` chama `search`.
- Cada `setOn…Listener` entrega seus callbacks a `OnEvent`.
- Com `Focusable` definido, o componente Go pode implementar `core.NativeFocuser` e chamar `NativeContext.FocusNext` / `FocusPrevious`, ou a própria view Java pode implementar `dev.oneo.nsgo.NsgoFocusable`: `focus(int)` recebe `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` ou 0 e retorna se um controle próprio recebeu o foco, `blur()` é executado quando o foco sai das suas views, e o primeiro e o último controle passam o foco com `NsgoView.focusPrevious(this)` e `NsgoView.focusNext(this)`.

Compile a classe para um `.dex` ou JAR DEX com o D8 e liste-a no `nsgo.yaml`:

```yaml
android:
  classes: [java/cast.jar]
```

Veja o [exemplo nativo de Android](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` alcança o navegador, e uma view nativa é um elemento DOM. Seu próprio JavaScript vai no módulo que `web.host` nomeia ([Incorporação](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminal

Registre um componente de terminal com `nsgo.Component` sob a tag de build `nsgotui`. Implemente `core.TerminalRenderer` no componente (ou retorne um em `View`) para desenhar células em `*core.TerminalGrid` com `Set` e `Write`; nomes sob `nsgo/` são reservados. Implemente `core.NativeFocuser` e defina `Focusable` para participar do foco por Tab e passar o foco com `NativeContext.FocusNext` e `FocusPrevious`.

### HarmonyOS, watchOS e miniprogramas

Só Go puro: esses alvos não aceitam componentes nativos personalizados nem bibliotecas, logo `core.NativeFocuser` e `NativeContext.FocusNext`/`FocusPrevious` não se aplicam (miniprogramas relatam `errors.ErrUnsupported` em `Native.OnError`, e o host ArkTS pré-compilado do HarmonyOS renderiza apenas o `core.TabBar` integrado).

## Um projeto nativo em volta do app

Quando o app precisa do que um build independente não consegue declarar, compile-o com `-embed` e coloque-o em um projeto Xcode, Gradle ou Go, ou em uma página web. O host e o app conversam pelo [canal do host](embedding.md#o-canal-do-host): `cx.CallHost`, `cx.PostHost` e `cx.OnHostEvent`. Veja [Incorporação](embedding.md).
