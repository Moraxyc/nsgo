---
title: Code natif
description: Appeler les API système, livrer des bibliothèques et afficher des vues natives sur chaque plateforme.
group: Chaîne d’outils
order: 58
---

Avant d'écrire du code de plateforme, consultez les [services de la plateforme](services.md) de NSGo et cherchez une bibliothèque en Go pur. Ce qui reste va dans des fichiers compilés pour chaque cible :

| Cible | Appels système | Une bibliothèque à vous | Une vue à vous (`core.Native`) |
| --- | --- | --- | --- |
| macOS, iOS, tvOS | purego et son package `objc` | Une dylib ou un framework dans [`nsgo-natives.yaml`](native-libraries.md) | Une `NSView` ou `UIView` |
| Windows | `syscall`, COM | Une DLL dans `nsgo-natives.yaml` | Une fenêtre enfant |
| Linux | purego | Un `.so` dans `nsgo-natives.yaml` | Un `GtkWidget` |
| Android | Via une classe Java | Du Java dans [`android.classes`](building/configuration.md#classes-natives-android) | Une classe `View` |
| Web | `syscall/js` ; le module hôte de la page | Du JavaScript qu'importe le module hôte | Un élément DOM |
| Terminal | Go pur | — | Un `core.TerminalRenderer` |
| HarmonyOS, watchOS, mini-programmes | Go pur seulement | — | — |

Pour ce qu'aucun de ces moyens ne permet, comme une entrée de manifeste inhabituelle, placez l'application dans un [projet natif à vous](#un-projet-natif-autour-de-lapplication).

## Go pur

Une bibliothèque Go qui n'utilise que des packages Go purs se compile pour chaque cible, préférez-en donc une pour les protocoles, formats de fichiers et codecs. Les règles des plateformes s'appliquent toujours : l'accès au réseau local demande une [autorisation](permissions.md#le-réseau-local) sur iOS et macOS, et Android demande une classe Java pour un verrou multicast Wi-Fi.

## Code de plateforme

Placez le code de chaque plateforme dans des fichiers que sélectionnent ses tags de compilation, comme `cast_darwin.go` et `cast_windows.go`, derrière une seule API Go. Le code d'application se compile sans cgo par défaut ; si une bibliothèque ou un binding C l'exige, activez-le par cible avec [`build.cgo`](building/configuration.md#options-tags-et-options-de-léditeur-de-liens) dans `nsgo.yaml`.

Les API réservées au thread principal vont dans un composant natif : enregistrez-le avec `nsgo.Run(root, nsgo.Component(name, factory))` et affichez-le avec `core.Native`. Les `Props` arrivent à `SetProp`, `Ref.Command` à `Command`, et `NativeContext.Emit` à `OnEvent`. Les [`components_*.go`](https://github.com/nsgo-dev/nsgo/tree/main/examples/gallery) de la galerie construisent un curseur sur chaque plateforme.

```go
core.Native{
	Component: "cast",
	Ref:       ref, // ref.Command("search", nil)
	Props:     map[string]any{"renderer": url},
	OnEvent:   func(name string, data any) { /* "found", … */ },
	Style:     core.Style{Width: core.Pt(0), Height: core.Pt(0)},
}
```

Un composant dont les propres contrôles prennent le focus du clavier, comme un champ de texte, implémente `core.NativeFocuser`. Avec `Focusable`, Tab atteint l'élément, et `Focus` reçoit `core.NativeFocusForward`, `NativeFocusBackward` ou `NativeFocusProgrammatic` et indique s'il a donné le focus à un contrôle à lui. L'élément garde `OnFocus` jusqu'à ce que le focus quitte les vues du composant, où `Blur` s'exécute ; ses premier et dernier contrôles passent le focus avec `NativeContext.FocusNext` et `FocusPrevious`. macOS, Windows, Linux, iOS, Android, le web et les terminaux l'acheminent. tvOS laisse le déplacement du focus au moteur de focus de la télécommande d'UIKit (`UIFocusSystem`) plutôt qu'à un ordre Tab, donc `NativeFocuser` et `FocusNext`/`FocusPrevious` n'y tournent pas : activez `Focusable` pour que la télécommande cible l'élément lui-même, ou laissez-le désactivé lorsque les sous-vues UIKit du composant doivent prendre directement le focus. HarmonyOS, watchOS et les mini-programmes n'hébergent pas de composants natifs personnalisés et n'acheminent pas `NativeFocuser`.

### Le handle d'une fenêtre

`desktop.NativeWindow(cx)` donne le handle système de la fenêtre une fois qu'elle existe : une `NSWindow` et son numéro de fenêtre sur macOS, un `HWND` sur Windows, un XID sur X11. Wayland, les téléphones et le web n'en ont pas.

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

### macOS, iOS et tvOS

Atteignez Objective-C avec le package `objc` de purego :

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

Le package `apple` aide :

- `apple.NewBlock` crée des blocs Objective-C en toute sécurité ; utilisez-le plutôt que `objc.NewBlock`.
- `apple.OnMain` exécute une fonction sur le thread principal.
- `apple.WithAutoreleasePool` enveloppe les appels Objective-C depuis une goroutine.

```go
//go:build darwin

handler := apple.NewBlock(func(_ objc.Block, content, err objc.ID) { /* … */ })
objc.ID(objc.GetClass("SCShareableContent")).Send(sel("getShareableContentWithCompletionHandler:"), handler)
handler.Release() // the framework copied it
apple.OnMain(func() { /* present SCContentSharingPicker */ })
```

Pour les API propres à Swift, compilez un framework qui exporte des fonctions C avec `@_cdecl`, déclarez-le dans [`nsgo-natives.yaml`](native-libraries.md) et chargez-le avec `purego.Dlopen`.

### Windows

Appelez Win32 via `syscall.NewLazyDLL`, et COM via les vtables. Une vue native est une fenêtre enfant.

```go
//go:build windows

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	createWindowEx = user32.NewProc("CreateWindowExW")
)
```

### Linux

Chargez les bibliothèques avec `purego.Dlopen`. Une vue native est un `GtkWidget`.

```go
//go:build linux && !android

gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
purego.RegisterLibFunc(&gtkScaleNewWithRange, gtk, "gtk_scale_new_with_range")
```

### Android

Go ne peut pas appeler Java directement. Écrivez une sous-classe de `View` ; le runtime la construit et le composant Go la nomme :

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

- Une prop appelle le setter correspondant : `renderer` appelle `setRenderer`.
- `ref.Command("search", []any{5.0})` appelle `search`.
- Chaque `setOn…Listener` transmet ses callbacks à `OnEvent`.
- Avec `Focusable`, le composant Go peut implémenter `core.NativeFocuser` et appeler `NativeContext.FocusNext` / `FocusPrevious`, ou la vue Java elle-même peut implémenter `dev.oneo.nsgo.NsgoFocusable` : `focus(int)` reçoit `View.FOCUS_FORWARD`, `FOCUS_BACKWARD` ou 0 et indique si l’un de ses contrôles a pris le focus, `blur()` s’exécute quand le focus quitte ses vues, et ses premier et dernier contrôles passent le focus avec `NsgoView.focusPrevious(this)` et `NsgoView.focusNext(this)`.

Compilez la classe en `.dex` ou en JAR DEX avec D8 et listez-la dans `nsgo.yaml` :

```yaml
android:
  classes: [java/cast.jar]
```

Voir l'[exemple natif Android](https://github.com/nsgo-dev/nsgo/tree/main/examples/android-native).

### Web

`syscall/js` atteint le navigateur, et une vue native est un élément DOM. Votre propre JavaScript va dans le module que nomme `web.host` ([Intégration](embedding.md#web)).

```go
//go:build js && wasm && !nsgoharmony && !nsgominiprogram

el := js.Global().Get("document").Call("createElement", "input")
```

### Terminal

Enregistrez un composant terminal avec `nsgo.Component` sous le tag de compilation `nsgotui`. Implémentez `core.TerminalRenderer` sur le composant (ou renvoyez-en un depuis `View`) pour dessiner des cellules dans `*core.TerminalGrid` avec `Set` et `Write` ; les noms sous `nsgo/` sont réservés. Implémentez `core.NativeFocuser` et activez `Focusable` pour participer au focus Tab et passer le focus avec `NativeContext.FocusNext` et `FocusPrevious`.

### HarmonyOS, watchOS et mini-programmes

Go pur seulement : ces cibles n'acceptent ni composants natifs personnalisés ni bibliothèques, donc `core.NativeFocuser` et `NativeContext.FocusNext`/`FocusPrevious` ne s'appliquent pas (les mini-programmes signalent `errors.ErrUnsupported` via `Native.OnError`, et l'hôte ArkTS précompilé d'HarmonyOS ne rend que le `core.TabBar` intégré).

## Un projet natif autour de l'application

Quand l'application a besoin de ce qu'une compilation autonome ne peut pas déclarer, compilez-la avec `-embed` et placez-la dans un projet Xcode, Gradle ou Go, ou une page web. L'hôte et l'application communiquent par le [canal de l'hôte](embedding.md#le-canal-de-lhôte) : `cx.CallHost`, `cx.PostHost` et `cx.OnHostEvent`. Voir [Intégration](embedding.md).
