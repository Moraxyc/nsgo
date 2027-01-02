---
title: Integración
description: Pon una app NSGo dentro de una app propia de iOS, tvOS, Android, escritorio o web.
group: Compilación y publicación
order: 88
---

La integración permite que una app existente pase a NSGo pantalla a pantalla. Cada vista ejecuta su propia copia de la app, con su propio estado.

## Compilar una app integrable

Una app integrable es una app normal, compilada con `-embed`:

```sh
nsgo build -embed -target ios examples/embedded
nsgo build -embed -target tvos examples/embedded
nsgo build -embed -target android_arm64 examples/embedded
nsgo build -target web examples/embedded
```

iOS y tvOS obtienen `<Name>.xcframework` y `<Name>Resources`, Android un `<Name>.aar` y la web una carpeta con `nsgo.json`. `examples/embed-ios`, `embed-android`, `embed-desktop` y `embed-web` muestran cada anfitrión.

## iOS y tvOS

1. Añade el framework como biblioteca estática (sin incrustar) y la carpeta de recursos como referencia de carpeta.
2. Llama a `NSGoStart()` una vez al arrancar.
3. Muestra un `NSGoView`:

```swift
import Embedded
import UIKit

@main
final class AppDelegate: UIResponder, UIApplicationDelegate {
	func application(_ app: UIApplication, didFinishLaunchingWithOptions: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
		NSGoStart()
		return true
	}
}

let view = NSGoView(frame: .zero)
view.params = ["user": "Ada"]              // cx.HostParams()
view.dataDirectory = documents.path        // where storage lives
view.localeIdentifier = "de-CH"            // in place of the system's
view.setFontScale(1.3)
view.overrideUserInterfaceStyle = .dark
view.tokens = ["accent": "#cf222e"]        // over the app's theme
view.handle("time") { _, reply in reply(Date().description, nil) }
view.send("message", ["text": "Hello"])    // cx.OnHostEvent("message", …)
view.onOpenURL = { url in router.open(url) }
view.onError = { message in log(message) }
view.register(component: "host.badge") { context in Badge(context) }
```

- Fija los valores de inicio, como `params` y `dataDirectory`, antes de que la vista esté en una ventana.
- El manifiesto de privacidad del anfitrión declara las APIs que usa NSGo: `CA92.1`, `C617.1` y `35F9.1` (un framework `-dynamic` lleva el suyo).
- Una app que usa `base/terminal` también necesita `GhosttyVT.xcframework`, con **Embed & Sign**.

### Widgets

Para una app con `widgets` o Actividades en Vivo, una compilación de iOS también escribe `<Name>Widgets`. Un target tuyo firma la extensión que contiene, con tu bundle ID, tu equipo y tu App Group:

1. Añade un target **Widget Extension** y borra los archivos que Xcode pone en él.
2. Dale una sola fase **Run Script**, `"$SRCROOT/EmbeddedWidgets/copy-extension.sh"`.
3. Define estos ajustes de compilación:

   ```
   // The project
   NSGO_APP_GROUP = group.com.example.host
   NSGO_APP_GROUP[sdk=macosx*] = $(DEVELOPMENT_TEAM).com.example.host  // Mac Catalyst

   // The widget extension target
   INFOPLIST_FILE = EmbeddedWidgets/Widgets-Info.plist
   CODE_SIGN_ENTITLEMENTS = EmbeddedWidgets/Widgets.entitlements
   ENABLE_APP_SANDBOX = YES
   ENTITLEMENTS_DESTINATION = Signature
   CODE_SIGN_INJECT_BASE_ENTITLEMENTS[sdk=iphonesimulator*] = NO
   ENABLE_USER_SCRIPT_SANDBOXING = NO
   ```

4. Da también el App Group al target de la app, y a su Info.plist las entradas de `App-Info.plist`.
5. Añade `NSGoWidgetKit.xcframework` al target de la app, con **Embed & Sign**.
6. Para los botones de widgets y Actividades en Vivo, incluye sus intents en la app; si ya tiene un `AppIntentsPackage`, añádelos a él:

   ```swift
   import AppIntents
   import NSGoWidgetKit

   @available(iOS 17.0, *)
   struct HostIntents: AppIntentsPackage {
   	static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
   }
   ```

- Un toque abre tu app con el enlace de la entrada, en un esquema de URL tuyo; pásalo con `view.send`.
- Para Mac Catalyst, activa **Mac Catalyst** y **App Sandbox** (`ENABLE_APP_SANDBOX = YES`) en los targets de la app y la extensión de widgets, y define `NSGO_APP_GROUP[sdk=macosx*]` con un App Group prefijado con el equipo como `$(DEVELOPMENT_TEAM).com.example.host` (no uses `$(TeamIdentifierPrefix)`, que Xcode deja vacío en `Info.plist`). Las Actividades en Vivo son solo para iOS.

## Android

Añade el AAR y mantén las bibliotecas nativas extraídas:

```kotlin
implementation(files("libs/Embedded.aar"))

android { packaging { jniLibs { useLegacyPackaging = true } } }
```

Crea `NsgoView` en código o en layouts. Cada una arranca la app cuando recibe un tamaño por primera vez; `stop()` la termina.

```java
NsgoView app = new NsgoView(context);
app.setParams(Map.of("user", "Ada"));
app.setStorageDirectory(dir);
app.setLocale(Locale.forLanguageTag("de-CH"));
app.setFontScale(1.3f);
app.setAppearance(NsgoView.APPEARANCE_DARK);
app.setTokens(Map.of("accent", "#cf222e"), null);
app.handle("time", (data, reply) -> reply.resolve(now()));
app.handle("tapped", (data, reply) -> status.setText("tapped " + ((Map<?, ?>) data).get("count")));
app.setOpenUrlHandler(url -> router.open(url));
app.setErrorListener(message -> log(message));
app.registerComponent("host.badge", Badge::new);
```

Reenvía los resultados de la actividad a cada vista, y gestiona los cambios de configuración en la actividad para que las apps no se reinicien:

```java
@Override
protected void onActivityResult(int request, int result, Intent data) {
	super.onActivityResult(request, result, data);
	for (NsgoView app : apps) app.activityResult(request, result, data);
}
```

- Para quitar la vista de pantalla manteniendo la app en marcha, conéctala a un `NsgoEngine`:

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
app.attachToEngine(engine);
// Before taking the view off screen:
app.detachFromEngine();
// Reuse the same view later:
app.attachToEngine(engine);
// When the host ends the app:
engine.destroy();
```

- Para que la app siga en marcha mientras se recrea su actividad, guarda el motor en un servicio en primer plano. Una vista nueva continúa donde se desconectó la anterior; una conectada junto a otra abre su propia superficie, que `destroySurface()` termina. Guarda el `surfaceId()` de cada vista junto con el `engineId()` del motor: una actividad recreada devuelve así a cada vista su superficie con `attachToEngine(engine, surfaceId)`. Al recrearse, desconecta las vistas antiguas con `detachFromEngine()`. Las vistas comparten las señales que la función de la app crea antes de `nsgo.SetMainView` ([ejemplo](https://github.com/nsgo-dev/nsgo/tree/main/examples/embed-android)).
- Sin ninguna vista conectada siguen funcionando las notificaciones, Now Playing, la salida PCM, los fotogramas de vídeo, los cambios de red y las cámaras y el micrófono que el usuario ya permitió. Lo que solo puede hacer una actividad, como pedir un permiso o iniciar `microphone.RecordWAV`, falla de inmediato.
- `setBackgroundVideoPlaybackEnabled(true)` mantiene `core.Video` reproduciéndose en segundo plano, con tu propio servicio `mediaPlayback`.
- Para comprobar actualizaciones de Google Play, añade `com.google.android.play:app-update:2.1.0` y conserva sus clases ([reglas](https://github.com/nsgo-dev/nsgo/blob/main/internal/platform/android/runtime/play-review.pro)).
- Para `mobile.asset_packs`, incluye en los settings de Gradle cada módulo que la compilación escribe en `asset-packs/`, enuméralos en los `assetPacks` de la app y añade `com.google.android.play:asset-delivery` para que los paquetes `fast-follow` se lean en cuanto Play los descargue ([paquetes de recursos de tienda](building/stores.md#paquetes-de-recursos-de-tienda)).
- Para sesiones de inicio de sesión, declara el esquema de callback en la actividad y reenvía sus enlaces a `view.openLink`.
- El AAR no registra `file_types`: declara tu propio filtro `VIEW` en la actividad y abre los documentos en el host.
- Los `widgets` de la app vienen en el AAR, que el build del anfitrión fusiona: no escribe ningún provider. Un toque en un widget abre la actividad de inicio del anfitrión con el enlace de la entrada como datos del intent; pásalo a `view.openLink` en `onCreate` y `onNewIntent`. Para abrir otra actividad, nómbrala con su nombre completo en `<meta-data android:name="dev.oneo.nsgo.widget.activity" android:value="…" />` de la aplicación; un toque la lleva a la cima de su tarea y cierra las actividades que tiene encima. Un NSGo cuyo runtime de Android incluido es anterior a los widgets en anfitriones embebidos los deja fuera del AAR con un aviso.

## Escritorio

Un anfitrión Go pone el `Handle` de cada vista en su propia ventana:

```go
channel := core.NewHost()
channel.SetParams(map[string]any{"user": "Ada"})
channel.Handle("time", func(c *core.HostCall) { c.Resolve(time.Now().Format("15:04:05")) })
channel.HandleOpenURL(func(url string, answer func(bool)) {
	answer(strings.HasPrefix(url, "https://example.com/orders/"))
})

view := nsgo.NewView(app.Root, nsgo.HostChannel(channel), nsgo.DataDir(dataDir))
defer view.Close()

view.SetTokens(core.Tokens{Values: map[string]string{"accent": "#cf222e"}})
view.SetLocale("de-CH")
view.SetFontScale(1.3)
view.SetAppearance(core.AppearanceDark)
handle := view.Handle() // an NSView, GtkWidget or child window
```

Si el host se ejecuta con `nsgo dev`, sus vistas muestran los errores de compilación y de renderizado de la app y se recargan con Command o Control+R, como las ventanas de una app.

## Web

Una página monta la app en un elemento y actúa como su anfitrión:

```html
<div id="app"></div>
<script type="module">
const url = new URL("./Embedded-0.1.0-web/nsgo.json", location.href);
const config = await (await fetch(url)).json();
const { mount } = await import(new URL(config.loader, url));

const player = await mount(document.getElementById("app"), url.href, {
	config,
	params: { user: "Ada" },
	host: {
		call(name) {
			if (name === "time") return new Date().toLocaleTimeString();
			throw new Error(`no host function ${name}`);
		},
		post(name, data) { console.log(name, data); },
		openURL(url) { return url.startsWith("https://example.com/orders/"); },
	},
});
player.hostEvent("message", { text: "Hello from the page" });
</script>
```

- Sin opción `host`, el cargador usa el módulo que indica `web.host`:

```yaml
web:
  host: host.js
```

- `appearance`, `locale` y `fontScale` sustituyen a los del navegador; los setters del reproductor los cambian después.
- `onProgress` sustituye a la barra de carga.
- `onPanic({ message, stack, code })` se entera del pánico de la aplicación, con la línea `panic:` o `fatal error:` del runtime y la traza de las goroutines, y `onExit(code)` de la salida de su programa Go, después de `onPanic`. El módulo de `web.host` puede exportar cualquiera de los dos.
- El almacenamiento pertenece al origen de la página. La app no toca el historial ni el título de la página.

## El canal del anfitrión

`core.Host` es el contrato que implementa cada anfitrión. Los valores viajan como JSON.

- `cx.HostParams()` lee los parámetros de inicio.
- `cx.OnHostEvent` oye los eventos que envía el anfitrión.
- `cx.CallHost` llama a un manejador del anfitrión y obtiene su respuesta; `cx.PostHost` llama sin respuesta.
- `Host.HandleOpenURL` ve `cx.OpenURL` primero y decide si lo abre el sistema.

## Componentes nativos

`core.Native` muestra una vista que crea el anfitrión:

```go
core.Native{
	Component: "host.badge",
	PropsFunc: func() map[string]any { return map[string]any{"count": count.Get()} },
	OnEvent:   func(name string, data any) { if name == "tap" { count.Set(0) } },
	Style:     core.Style{MinWidth: core.Pt(120), MinHeight: core.Pt(28)},
}
```

Regístrala con `register(component:)` en iOS, `registerComponent` en Android o `nsgo.Component` en escritorio. La web no tiene.

## Ajustes

`tokens` sustituye colores del tema por rol, como `accent`. El anfitrión también fija el idioma, el tamaño de texto, la apariencia y la carpeta de datos, y oye los errores. Un pánico solo detiene la app de esa vista; crea una vista nueva para reiniciarla. `-embed` no crea ventanas, menús ni iconos de bandeja: son del anfitrión.
