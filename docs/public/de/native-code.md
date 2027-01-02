---
title: Nativer Code
description: System-APIs aufrufen, Bibliotheken ausliefern und native Views auf jeder Plattform zeigen.
group: Toolchain
order: 58
---

Bevor du Plattformcode schreibst, prüfe die [Plattformdienste](services.md) von NSGo und suche nach einer reinen Go-Bibliothek. Was bleibt, kommt in Dateien, die für jedes Ziel gebaut werden:

| Ziel | Systemaufrufe | Eine eigene Bibliothek | Eine eigene View (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego und sein Paket `objc` | Eine dylib oder ein Framework in [`nsgo-natives.yaml`](native-libraries.md) | Eine `NSView` oder `UIView` |
| Windows | `syscall`, COM | Eine DLL in `nsgo-natives.yaml` | Ein Kindfenster |
| Linux | purego | Eine `.so` in `nsgo-natives.yaml` | Ein `GtkWidget` |
| Android | Über eine Java-Klasse | Java in [`android.classes`](building/configuration.md#native-android-klassen) | Eine `View`-Klasse |
| Web | `syscall/js`; das Host-Modul der Seite | JavaScript, das das Host-Modul importiert | Ein DOM-Element |
| Terminal | Reines Go | — | Ein `core.TerminalRenderer` |
| HarmonyOS, watchOS, Miniprogramme | Nur reines Go | — | — |

Für das, was keines davon kann, etwa einen ungewöhnlichen Manifest-Eintrag, setze die App in ein [eigenes natives Projekt](#ein-natives-projekt-um-die-app).

## Reines Go

Eine Go-Bibliothek, die nur reine Go-Pakete nutzt, baut für jedes Ziel; bevorzuge also eine für Protokolle, Dateiformate und Codecs. Plattformregeln gelten trotzdem: Zugriff aufs lokale Netzwerk braucht auf iOS und macOS eine [Berechtigung](permissions.md#das-lokale-netzwerk), und Android braucht eine Java-Klasse für einen WLAN-Multicast-Lock.

## Plattformcode

Lege den Code jeder Plattform in Dateien, die ihre Build-Tags auswählen, etwa `cast_darwin.go` und `cast_windows.go`, hinter einer Go-API. App-Code wird standardmäßig ohne cgo gebaut; braucht eine C-Bibliothek oder ein Binding es, aktiviere es pro Ziel mit [`build.cgo`](building/configuration.md#flags-tags-und-linker-flags) in `nsgo.yaml`.

APIs nur für den Hauptthread kommen in eine native Komponente: Registriere sie mit `nsgo.Run(root, nsgo.Component(name, factory))` und zeige sie mit `core.Native`. `Props` erreichen `SetProp`, `Ref.Command` erreicht `Command`, und `NativeContext.Emit` erreicht `OnEvent`. Die [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) der Galerie bauen auf jeder Plattform einen Schieberegler.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Eine Komponente, deren eigene Steuerelemente den Tastaturfokus nehmen, etwa ein Textfeld, implementiert `core.NativeFocuser`. Mit gesetztem `Focusable` erreicht Tab das Element, und `Focus` erhält `core.NativeFocusForward`, `NativeFocusBackward` oder `NativeFocusProgrammatic` und meldet, ob es ein eigenes Steuerelement fokussiert hat. Das Element behält `OnFocus`, bis der Fokus die Views der Komponente verlässt; dann läuft `Blur`. Ihr erstes und letztes Steuerelement geben den Fokus mit `NativeContext.FocusNext` und `FocusPrevious` weiter. macOS, Windows, Linux, iOS, Android, das Web und Terminals leiten ihn so. tvOS überlässt die Fokusbewegung UIKits Fernbedienungs-Fokus-Engine (`UIFocusSystem`) statt einer Tab-Reihenfolge, sodass `NativeFocuser` und `FocusNext`/`FocusPrevious` dort nicht laufen: Setze `Focusable`, damit die Fernbedienung das Element selbst fokussiert, oder lasse es weg, wenn eigene UIKit-Unteransichten der Komponente direkt den Fernbedienungsfokus erhalten sollen. HarmonyOS, watchOS und Miniprogramme hosten keine eigenen nativen Komponenten und leiten `NativeFocuser` nicht weiter.

### Das Handle eines Fensters

`desktop.NativeWindow(cx)` liefert das System-Handle des Fensters, sobald es existiert: ein `NSWindow` und seine Fensternummer auf macOS, ein `HWND` unter Windows, eine XID unter X11. Wayland, Telefone und das Web haben keines.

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

### macOS, iOS und tvOS

Erreiche Objective-C mit dem Paket `objc` von purego:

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

Das Paket `apple` hilft:

- `apple.NewBlock` erzeugt Objective-C-Blöcke sicher; nutze es statt `objc.NewBlock`.
- `apple.OnMain` führt eine Funktion auf dem Hauptthread aus.
- `apple.WithAutoreleasePool` umschließt Objective-C-Aufrufe aus einer Goroutine.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Für APIs, die es nur in Swift gibt, baue ein Framework, das C-Funktionen mit `@_cdecl` exportiert, deklariere es in [`nsgo-natives.yaml`](native-libraries.md) und lade es mit `purego.Dlopen`.

### Windows

Rufe Win32 über `syscall.NewLazyDLL` auf und COM über vtables. Eine native View ist ein Kindfenster.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Lade Bibliotheken mit `purego.Dlopen`. Eine native View ist ein `GtkWidget`.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go kann Java nicht direkt aufrufen. Schreibe eine Unterklasse von `View`; die Laufzeit baut sie, und die Go-Komponente benennt sie:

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

- Eine Prop ruft den passenden Setter auf: `renderer` ruft `setRenderer`.
- `ref.Command("search", []any{5.0})` ruft `search`.
- Jeder `setOn…Listener` liefert seine Callbacks an `OnEvent`.
- Mit gesetztem `Focusable` kann die Go-Komponente `core.NativeFocuser` implementieren und `NativeContext.FocusNext` / `FocusPrevious` aufrufen, oder die Java-View selbst implementiert `dev.oneo.nsgo.NsgoFocusable`: `focus(int)` erhält `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` oder 0 und gibt zurück, ob ein eigenes Steuerelement den Fokus nahm, `blur()` läuft, wenn der Fokus ihre Views verlässt, und ihr erstes und letztes Steuerelement geben den Fokus mit `NsgoView.focusPrevious(this)` und `NsgoView.focusNext(this)` weiter.

Kompiliere die Klasse mit D8 zu einer `.dex` oder einem DEX-JAR und liste sie in `nsgo.yaml`:

```yaml
android:
  classes: [java/cast.jar]
```

Siehe das [native Android-Beispiel](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` erreicht den Browser, und eine native View ist ein DOM-Element. Dein eigenes JavaScript gehört in das Modul, das `web.host` nennt ([Einbetten](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminal

Registriere eine Terminal-Komponente unter dem Build-Tag `nsgotui` mit `nsgo.Component`. Implementiere `core.TerminalRenderer` auf der Komponente (oder gib einen aus `View` zurück), um Zellen mit `Set` und `Write` in `*core.TerminalGrid` zu zeichnen; Namen unter `nsgo/` sind reserviert. Implementiere `core.NativeFocuser` und setze `Focusable`, um am Tab-Fokus teilzunehmen und den Fokus mit `NativeContext.FocusNext` und `FocusPrevious` weiterzugeben.

### HarmonyOS, watchOS und Miniprogramme

Nur reines Go: Diese Ziele nehmen keine eigenen nativen Komponenten oder Bibliotheken, sodass `core.NativeFocuser` und `NativeContext.FocusNext`/`FocusPrevious` dort nicht gelten (Miniprogramme melden `errors.ErrUnsupported` über `Native.OnError`, und der vorgebaute ArkTS-Host von HarmonyOS rendert nur das eingebaute `core.TabBar`).

## Ein natives Projekt um die App

Braucht die App, was ein eigenständiger Build nicht deklarieren kann, baue sie mit `-embed` und setze sie in ein Xcode-, Gradle- oder Go-Projekt oder eine Webseite. Host und App sprechen über den [Host-Kanal](embedding.md#der-host-kanal): `cx.CallHost`, `cx.PostHost` und `cx.OnHostEvent`. Siehe [Einbetten](embedding.md).
