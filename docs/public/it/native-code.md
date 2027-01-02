---
title: Codice nativo
description: Chiama le API di sistema, distribuisci librerie e mostra viste native su ogni piattaforma.
group: Strumenti
order: 58
---

Prima di scrivere codice di piattaforma, guarda i [servizi della piattaforma](services.md) di NSGo e cerca una libreria in Go puro. Ciò che resta va in file compilati per ogni target:

| Target | Chiamate di sistema | Una tua libreria | Una tua vista (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego e il suo package `objc` | Una dylib o un framework in [`nsgo-natives.yaml`](native-libraries.md) | Una `NSView` o `UIView` |
| Windows | `syscall`, COM | Una DLL in `nsgo-natives.yaml` | Una finestra figlia |
| Linux | purego | Una `.so` in `nsgo-natives.yaml` | Un `GtkWidget` |
| Android | Tramite una classe Java | Java in [`android.classes`](building/configuration.md#classi-native-android) | Una classe `View` |
| Web | `syscall/js`; il modulo host della pagina | JavaScript che il modulo host importa | Un elemento DOM |
| Terminale | Go puro | — | Un `core.TerminalRenderer` |
| HarmonyOS, watchOS, miniprogrammi | Solo Go puro | — | — |

Per ciò che nessuno di questi può fare, come una voce insolita del manifest, metti l'app in un [tuo progetto nativo](#un-progetto-nativo-attorno-allapp).

## Go puro

Una libreria Go che usa solo package Go puri si compila per ogni target, quindi preferiscine una per protocolli, formati di file e codec. Le regole delle piattaforme valgono comunque: l'accesso alla rete locale richiede un [permesso](permissions.md#la-rete-locale) su iOS e macOS, e Android richiede una classe Java per un lock multicast Wi-Fi.

## Codice di piattaforma

Metti il codice di ogni piattaforma in file selezionati dai suoi build tag, come `cast_darwin.go` e `cast_windows.go`, dietro un'unica API Go. Il codice dell'app si compila senza cgo per impostazione predefinita; se una libreria o un binding C lo richiede, attivalo per target con [`build.cgo`](building/configuration.md#opzioni-tag-e-opzioni-del-linker) in `nsgo.yaml`.

Le API solo per il thread principale vanno in un componente nativo: registralo con `nsgo.Run(root, nsgo.Component(name, factory))` e mostralo con `core.Native`. Le `Props` arrivano a `SetProp`, `Ref.Command` a `Command`, e `NativeContext.Emit` a `OnEvent`. I [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) della galleria costruiscono un cursore su ogni piattaforma.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Un componente i cui controlli prendono il focus della tastiera, come un campo di testo, implementa `core.NativeFocuser`. Con `Focusable`, Tab raggiunge l'elemento, e `Focus` riceve `core.NativeFocusForward`, `NativeFocusBackward` o `NativeFocusProgrammatic` e indica se ha dato il focus a un controllo suo. L'elemento mantiene `OnFocus` finché il focus non lascia le viste del componente, quando viene eseguito `Blur`; il primo e l'ultimo controllo passano il focus con `NativeContext.FocusNext` e `FocusPrevious`. Lo instradano macOS, Windows, Linux, iOS, Android, il web e i terminali. tvOS affida lo spostamento del focus al motore del telecomando di UIKit (`UIFocusSystem`) anziché a un ordine di Tab, quindi `NativeFocuser` e `FocusNext`/`FocusPrevious` non vengono eseguiti lì: imposta `Focusable` per far focalizzare l'elemento dal telecomando, oppure lascialo disattivato quando le sottoviste UIKit del componente devono prendere direttamente il focus del telecomando. HarmonyOS, watchOS e i miniprogrammi non ospitano componenti nativi personalizzati e non instradano `NativeFocuser`.

### L'handle di una finestra

`desktop.NativeWindow(cx)` dà l'handle di sistema della finestra quando esiste: una `NSWindow` e il suo numero di finestra su macOS, un `HWND` su Windows, un XID su X11. Wayland, telefoni e web non ne hanno.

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

Raggiungi Objective-C con il package `objc` di purego:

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

Il package `apple` aiuta:

- `apple.NewBlock` crea blocchi Objective-C in sicurezza; usalo al posto di `objc.NewBlock`.
- `apple.OnMain` esegue una funzione sul thread principale.
- `apple.WithAutoreleasePool` avvolge le chiamate Objective-C da una goroutine.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Per le API solo Swift, compila un framework che esporta funzioni C con `@_cdecl`, dichiaralo in [`nsgo-natives.yaml`](native-libraries.md) e caricalo con `purego.Dlopen`.

### Windows

Chiama Win32 tramite `syscall.NewLazyDLL`, e COM tramite le vtable. Una vista nativa è una finestra figlia.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Carica le librerie con `purego.Dlopen`. Una vista nativa è un `GtkWidget`.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go non può chiamare Java direttamente. Scrivi una sottoclasse di `View`; il runtime la costruisce e il componente Go la nomina:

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

- Una prop chiama il setter corrispondente: `renderer` chiama `setRenderer`.
- `ref.Command("search", []any{5.0})` chiama `search`.
- Ogni `setOn…Listener` consegna i suoi callback a `OnEvent`.
- Con `Focusable` impostato, il componente Go può implementare `core.NativeFocuser` e chiamare `NativeContext.FocusNext` / `FocusPrevious`, oppure la view Java stessa può implementare `dev.oneo.nsgo.NsgoFocusable`: `focus(int)` riceve `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` o 0 e restituisce se un suo controllo ha preso il focus, `blur()` viene eseguito quando il focus lascia le sue view, e il primo e l’ultimo controllo passano il focus con `NsgoView.focusPrevious(this)` e `NsgoView.focusNext(this)`.

Compila la classe in un `.dex` o JAR DEX con D8 ed elencala in `nsgo.yaml`:

```yaml
android:
  classes: [java/cast.jar]
```

Vedi l'[esempio nativo per Android](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` raggiunge il browser, e una vista nativa è un elemento DOM. Il tuo JavaScript va nel modulo che indica `web.host` ([Incorporamento](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminale

Registra un componente terminale con `nsgo.Component` sotto il tag di build `nsgotui`. Implementa `core.TerminalRenderer` sul componente (o restituiscilo da `View`) per disegnare celle in `*core.TerminalGrid` con `Set` e `Write`; i nomi sotto `nsgo/` sono riservati. Implementa `core.NativeFocuser` e imposta `Focusable` per partecipare al focus con Tab e passare il focus con `NativeContext.FocusNext` e `FocusPrevious`.

### HarmonyOS, watchOS e miniprogrammi

Solo Go puro: questi target non accettano componenti nativi personalizzati né librerie, quindi `core.NativeFocuser` e `NativeContext.FocusNext`/`FocusPrevious` non si applicano (i miniprogrammi segnalano `errors.ErrUnsupported` tramite `Native.OnError`, e l'host ArkTS precompilato di HarmonyOS disegna solo il `core.TabBar` integrato).

## Un progetto nativo attorno all'app

Quando all'app serve ciò che una build autonoma non può dichiarare, compilala con `-embed` e mettila in un progetto Xcode, Gradle o Go, o in una pagina web. Host e app comunicano tramite il [canale dell'host](embedding.md#il-canale-dellhost): `cx.CallHost`, `cx.PostHost` e `cx.OnHostEvent`. Vedi [Incorporamento](embedding.md).
